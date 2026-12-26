package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coditary/taiji/internal/artifacts"
	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/runtime"
	"github.com/coditary/taiji/internal/sources"
	"github.com/coditary/taiji/internal/tools"
)

func TestArtifactsBridgeLifecycleAndPromote(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	projDir := filepath.Join(taijicfg.NotebooksDir(), "demo")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	artSvc := artifacts.NewService(taijicfg.ProjectArtifactsDir(projDir))
	srcSvc := sources.NewService(taijicfg.ProjectNotebookSourcesDir(projDir), nil, sources.Options{})
	h := &runtimeHandle{
		cfg: &taijicfg.Config{Root: projDir},
		rt: &runtime.Runtime{
			Artifacts: artSvc,
			Sources:   srcSvc,
		},
	}

	// Empty list.
	empty, err := buildArtifactsListPayload(h)
	if err != nil {
		t.Fatalf("buildArtifactsListPayload(empty): %v", err)
	}
	if len(empty.Artifacts) != 0 {
		t.Fatalf("expected 0 artifacts, got %d", len(empty.Artifacts))
	}

	// Create a text artifact and a binary image artifact.
	doc, err := artSvc.CreateTextArtifact(artifacts.CreateTextRequest{
		Kind:    artifacts.KindDocument,
		Title:   "Design Note",
		Content: "# Design\nLine 2\n",
		ChatID:  "chat-1",
		Model:   "qwen3",
	})
	if err != nil {
		t.Fatal(err)
	}
	imgPath := filepath.Join(tmp, "out.png")
	_ = os.WriteFile(imgPath, []byte{0x89, 'P', 'N', 'G', 1, 2, 3}, 0o644)
	img, err := artSvc.RegisterMediaArtifact(artifacts.RegisterMediaRequest{
		Kind:       artifacts.KindImage,
		Title:      "Fox",
		SourcePath: imgPath,
		Prompt:     "a red fox",
		Model:      "flux",
		ChatID:     "chat-2",
	})
	if err != nil {
		t.Fatal(err)
	}

	payload, err := buildArtifactsListPayload(h)
	if err != nil {
		t.Fatalf("buildArtifactsListPayload: %v", err)
	}
	if len(payload.Artifacts) != 2 {
		t.Fatalf("expected 2 artifacts, got %d", len(payload.Artifacts))
	}
	if payload.Artifacts[0].AbsPath == "" || !filepath.IsAbs(payload.Artifacts[0].AbsPath) {
		t.Fatalf("expected absolute path on artifact item, got %+v", payload.Artifacts[0])
	}

	// Text preview returns content + can_promote=true + exact line count (2).
	prev, err := buildArtifactPreviewPayload(h, doc.ID)
	if err != nil {
		t.Fatalf("buildArtifactPreviewPayload(doc): %v", err)
	}
	if prev.LineCount != 2 || prev.IsBinary || !prev.CanPromote || !strings.Contains(prev.Content, "Line 2") {
		t.Fatalf("unexpected doc preview: %+v", prev)
	}

	// Binary preview does not dump raw bytes and disables promote.
	bPrev, err := buildArtifactPreviewPayload(h, img.ID)
	if err != nil {
		t.Fatalf("buildArtifactPreviewPayload(img): %v", err)
	}
	if !bPrev.IsBinary || bPrev.CanPromote || !bPrev.ReadOnly {
		t.Fatalf("unexpected binary preview: %+v", bPrev)
	}

	// Promote text artifact to project Sources succeeds.
	promoted, err := promoteArtifactToSource(context.Background(), h, doc.ID, "idx")
	if err != nil {
		t.Fatalf("promoteArtifactToSource(doc): %v", err)
	}
	if promoted.Title != "Design Note" || promoted.Mode != sources.ModeIdx {
		t.Fatalf("unexpected promoted source: %+v", promoted)
	}
	if len(srcSvc.ListAll()) != 1 {
		t.Fatalf("expected 1 source after promote, got %d", len(srcSvc.ListAll()))
	}

	// Promote binary image fails cleanly.
	if _, err := promoteArtifactToSource(context.Background(), h, img.ID, "idx"); err == nil {
		t.Fatal("expected promoteArtifactToSource to reject binary image")
	}

	// Remove deletes artifact.
	if err := removeArtifactByID(h, img.ID); err != nil {
		t.Fatalf("removeArtifactByID: %v", err)
	}
	if len(artSvc.List("")) != 1 {
		t.Fatalf("expected 1 artifact after remove, got %d", len(artSvc.List("")))
	}
}

func TestFilterInactiveArtifactToolNames(t *testing.T) {
	reg := tools.NewRegistry()
	reg.Register(stubTool{name: "read_file"})
	reg.Register(stubTool{name: "artifact_create"})
	reg.Register(stubTool{name: "artifact_list"})
	reg.Register(stubTool{name: "artifact_read"})

	names := listBuiltinToolNames(reg, nil)
	hidden := filterInactiveArtifactToolNames(names, false)
	if containsStr(hidden, "artifact_list") || containsStr(hidden, "artifact_read") {
		t.Fatalf("expected artifact_list/read hidden when empty, got %v", hidden)
	}
	if !containsStr(hidden, "artifact_create") {
		t.Fatalf("expected artifact_create kept when empty, got %v", hidden)
	}
	shown := filterInactiveArtifactToolNames(names, true)
	if !containsStr(shown, "artifact_list") || !containsStr(shown, "artifact_read") {
		t.Fatalf("expected artifact_list/read shown when artifacts exist, got %v", shown)
	}
}

func containsStr(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}
