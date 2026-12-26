package artifacts

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/sources"
)

func TestCreateTextArtifactAndVersionChain(t *testing.T) {
	tmp := t.TempDir()
	dir := filepath.Join(tmp, "artifacts")
	svc := NewService(dir)

	if svc.HasArtifacts() {
		t.Fatal("expected empty service to report HasArtifacts=false")
	}

	// Reject unknown parent_id cleanly.
	if _, err := svc.CreateTextArtifact(CreateTextRequest{
		Kind:     KindDocument,
		Title:    "Bad",
		Content:  "x",
		ParentID: "missing-id",
	}); err == nil {
		t.Fatal("expected error for unknown parent_id")
	}

	v1, err := svc.CreateTextArtifact(CreateTextRequest{
		Kind:    KindDocument,
		Title:   "Architecture Spec",
		Content: "# Spec v1\nInitial draft.\n",
		ChatID:  "chat-1",
		Model:   "qwen3",
	})
	if err != nil {
		t.Fatalf("create v1: %v", err)
	}
	if v1.Version != 1 || v1.ParentID != "" || v1.Kind != KindDocument || v1.ChatID != "chat-1" || v1.Model != "qwen3" {
		t.Fatalf("unexpected v1: %+v", v1)
	}
	if !strings.HasSuffix(v1.FilePath, "_v1.md") {
		t.Fatalf("expected _v1.md file path, got %q", v1.FilePath)
	}
	if v1.SizeBytes <= 0 {
		t.Fatalf("expected positive size_bytes, got %d", v1.SizeBytes)
	}
	if !svc.HasArtifacts() {
		t.Fatal("expected HasArtifacts=true after create")
	}

	v2, err := svc.CreateTextArtifact(CreateTextRequest{
		Kind:     KindDocument,
		Title:    "Architecture Spec",
		Content:  "# Spec v2\nAdded details.\n",
		ParentID: v1.ID,
		ChatID:   "chat-2",
	})
	if err != nil {
		t.Fatalf("create v2: %v", err)
	}
	if v2.Version != 2 || v2.ParentID != v1.ID || !strings.HasSuffix(v2.FilePath, "_v2.md") {
		t.Fatalf("unexpected v2: %+v", v2)
	}

	// Branching from v1 should still increment from the chain max (2 -> 3).
	v3, err := svc.CreateTextArtifact(CreateTextRequest{
		Kind:     KindDocument,
		Title:    "Architecture Spec",
		Content:  "# Spec v3\nFinal.\n",
		ParentID: v1.ID,
		ChatID:   "chat-3",
	})
	if err != nil {
		t.Fatalf("create v3: %v", err)
	}
	if v3.Version != 3 || v3.ParentID != v1.ID || !strings.HasSuffix(v3.FilePath, "_v3.md") {
		t.Fatalf("unexpected v3: %+v", v3)
	}

	// Reload from disk to verify atomic manifest persistence.
	reloaded := NewService(dir)
	got := reloaded.List("")
	if len(got) != 3 {
		t.Fatalf("expected 3 artifacts after reload, got %d", len(got))
	}
	if _, ok := reloaded.Get(v2.ID); !ok {
		t.Fatalf("expected Get(%q) to succeed", v2.ID)
	}
}

func TestRegisterMediaArtifactRemoveAndKindFilter(t *testing.T) {
	tmp := t.TempDir()
	dir := filepath.Join(tmp, "artifacts")
	svc := NewService(dir)

	srcImg := filepath.Join(tmp, "fox.png")
	raw := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 1, 2, 3, 4}
	if err := os.WriteFile(srcImg, raw, 0o644); err != nil {
		t.Fatal(err)
	}

	img, err := svc.RegisterMediaArtifact(RegisterMediaRequest{
		Kind:       KindImage,
		Title:      "A red fox in snow",
		SourcePath: srcImg,
		Prompt:     "a red fox in snow",
		Model:      "flux-dev",
		ChatID:     "chat-img",
	})
	if err != nil {
		t.Fatalf("RegisterMediaArtifact: %v", err)
	}
	if img.Kind != KindImage || img.Version != 1 || img.SizeBytes != int64(len(raw)) {
		t.Fatalf("unexpected image artifact: %+v", img)
	}
	if img.MimeType != "image/png" || img.Prompt != "a red fox in snow" || img.Model != "flux-dev" || img.ChatID != "chat-img" {
		t.Fatalf("unexpected image metadata: %+v", img)
	}
	absPath, err := svc.AbsPath(img)
	if err != nil {
		t.Fatalf("AbsPath: %v", err)
	}
	if _, err := os.Stat(absPath); err != nil {
		t.Fatalf("managed image file missing at %s: %v", absPath, err)
	}

	svg, err := svc.CreateTextArtifact(CreateTextRequest{
		Kind:    KindSVG,
		Title:   "Diagram",
		Content: "<svg xmlns=\"http://www.w3.org/2000/svg\"></svg>\n",
	})
	if err != nil {
		t.Fatal(err)
	}

	if onlyImages := svc.List(KindImage); len(onlyImages) != 1 || onlyImages[0].ID != img.ID {
		t.Fatalf("List(image) = %+v", onlyImages)
	}
	if onlySVG := svc.List(KindSVG); len(onlySVG) != 1 || onlySVG[0].ID != svg.ID {
		t.Fatalf("List(svg) = %+v", onlySVG)
	}

	// ReadText on binary media must NOT dump raw bytes.
	res, err := svc.ReadText(img.ID, 1, 50)
	if err != nil {
		t.Fatalf("ReadText(image): %v", err)
	}
	if !res.IsBinary || res.AbsPath != absPath || res.Content != "" {
		t.Fatalf("expected binary metadata guard, got %+v", res)
	}

	// Remove deletes file and manifest entry.
	if err := svc.Remove(img.ID); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if _, err := os.Stat(absPath); !os.IsNotExist(err) {
		t.Fatalf("expected managed image deleted, err=%v", err)
	}
	if _, ok := svc.Get(img.ID); ok {
		t.Fatal("expected removed image absent from manifest")
	}
}

func TestReadTextPaginationAndCap(t *testing.T) {
	tmp := t.TempDir()
	svc := NewService(filepath.Join(tmp, "artifacts"))

	var b strings.Builder
	for i := 1; i <= 320; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	art, err := svc.CreateTextArtifact(CreateTextRequest{
		Kind:    KindCode,
		Title:   "Big Script",
		Content: b.String(),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Default range capped at 250 lines.
	r1, err := svc.ReadText(art.ID, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if r1.StartLine != 1 || r1.EndLine != 250 || r1.TotalLines != 320 || r1.IsBinary {
		t.Fatalf("unexpected page 1: start=%d end=%d total=%d bin=%v", r1.StartLine, r1.EndLine, r1.TotalLines, r1.IsBinary)
	}
	if !strings.Contains(r1.Content, "1: line 1") || !strings.Contains(r1.Content, "250: line 250") {
		t.Fatalf("missing expected numbered lines in page 1")
	}

	// Explicit range >250 also capped.
	rCap, err := svc.ReadText(art.ID, 10, 400)
	if err != nil {
		t.Fatal(err)
	}
	if rCap.StartLine != 10 || rCap.EndLine != 259 {
		t.Fatalf("expected capped range 10..259, got %d..%d", rCap.StartLine, rCap.EndLine)
	}

	// Tail page.
	r2, err := svc.ReadText(art.ID, 251, 350)
	if err != nil {
		t.Fatal(err)
	}
	if r2.StartLine != 251 || r2.EndLine != 320 || !strings.Contains(r2.Content, "320: line 320") {
		t.Fatalf("unexpected tail page: %d..%d", r2.StartLine, r2.EndLine)
	}
}

func TestPromoteToSourceTextVsBinary(t *testing.T) {
	tmp := t.TempDir()
	artSvc := NewService(filepath.Join(tmp, "artifacts"))
	srcSvc := sources.NewService(filepath.Join(tmp, "sources"), nil, sources.Options{})

	doc, err := artSvc.CreateTextArtifact(CreateTextRequest{
		Kind:    KindDocument,
		Title:   "Release Notes",
		Content: "# Release 1.0\nEverything works.\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	src, err := artSvc.PromoteToSource(context.Background(), doc.ID, srcSvc, "")
	if err != nil {
		t.Fatalf("PromoteToSource(doc): %v", err)
	}
	if src.Title != "Release Notes" || src.Mode != sources.ModeIdx {
		t.Fatalf("unexpected promoted source: %+v", src)
	}

	htmlArt, err := artSvc.CreateTextArtifact(CreateTextRequest{
		Kind:    KindHTML,
		Title:   "Summary Page",
		Content: "<html><body><h1>Hi</h1></body></html>\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := artSvc.PromoteToSource(context.Background(), htmlArt.ID, srcSvc, sources.ModePin); err != nil {
		t.Fatalf("PromoteToSource(html): %v", err)
	}

	// Promoting the same artifact again must be idempotent (no duplicate source).
	srcAgain, err := artSvc.PromoteToSource(context.Background(), doc.ID, srcSvc, sources.ModeIdx)
	if err != nil {
		t.Fatalf("PromoteToSource(doc again): %v", err)
	}
	if srcAgain.ID != src.ID {
		t.Fatalf("expected idempotent promote returning existing id=%q, got %q", src.ID, srcAgain.ID)
	}
	if allSources := srcSvc.ListAll(); len(allSources) != 2 {
		t.Fatalf("expected 2 sources after duplicate promote (no dupes), got %d: %+v", len(allSources), allSources)
	}

	// Removing a promoted artifact deletes it from artifacts while keeping the promoted source copy intact.
	if err := artSvc.Remove(doc.ID); err != nil {
		t.Fatalf("Remove(doc): %v", err)
	}
	if _, ok := artSvc.Get(doc.ID); ok {
		t.Fatalf("expected artifact %q removed from manifest", doc.ID)
	}
	readRes, err := srcSvc.ReadSource(src.ID, 1, 20)
	if err != nil || !strings.Contains(readRes.Content, "Everything works.") {
		t.Fatalf("expected promoted source %q to stay intact after artifact removal, got res=%+v err=%v", src.ID, readRes, err)
	}

	binPath := filepath.Join(tmp, "audio.mp3")
	if err := os.WriteFile(binPath, []byte("ID3fakeaudio"), 0o644); err != nil {
		t.Fatal(err)
	}
	aud, err := artSvc.RegisterMediaArtifact(RegisterMediaRequest{
		Kind:       KindAudio,
		Title:      "Voice Clip",
		SourcePath: binPath,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := artSvc.PromoteToSource(context.Background(), aud.ID, srcSvc, sources.ModeIdx); err == nil {
		t.Fatal("expected PromoteToSource to reject binary audio artifact")
	}
}

func TestModePathScoping(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	projRoot := filepath.Join(taijicfg.NotebooksDir(), "alpha")
	folderRoot := filepath.Join(tmp, "work", "my-folder")
	standaloneRoot := taijicfg.UserWorkspaceAlias

	pSvc := NewService(taijicfg.ProjectArtifactsDir(projRoot))
	fSvc := NewService(taijicfg.ProjectArtifactsDir(folderRoot))
	sSvc := NewService(taijicfg.ProjectArtifactsDir(standaloneRoot))

	if pSvc.Dir() == fSvc.Dir() || pSvc.Dir() == sSvc.Dir() || fSvc.Dir() == sSvc.Dir() {
		t.Fatalf("expected isolated artifact dirs: proj=%q folder=%q standalone=%q", pSvc.Dir(), fSvc.Dir(), sSvc.Dir())
	}
	if strings.HasPrefix(fSvc.Dir(), folderRoot) {
		t.Fatalf("folder artifact dir must not reside inside folder: %q", fSvc.Dir())
	}
	if _, err := pSvc.CreateTextArtifact(CreateTextRequest{Kind: KindDocument, Title: "Only Alpha", Content: "secret"}); err != nil {
		t.Fatal(err)
	}
	if len(fSvc.List("")) != 0 || len(sSvc.List("")) != 0 {
		t.Fatal("expected project artifact not to leak into folder or standalone scope")
	}
}
