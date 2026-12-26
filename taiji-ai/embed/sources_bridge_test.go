package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/packs"
	"github.com/coditary/taiji/internal/runtime"
	"github.com/coditary/taiji/internal/sources"
)

func TestSourcesBridgeLifecycleAndGlobalPacksOptIn(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	projDir := filepath.Join(taijicfg.NotebooksDir(), "demo")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := taijicfg.RegisterProjectNamed(projDir, "Demo", false); err != nil {
		t.Fatal(err)
	}

	// Create two global packs.
	for _, name := range []string{"shared-a", "shared-b"} {
		dir := filepath.Join(taijicfg.GlobalPacksDir(), name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "rule.md"), []byte("---\nname: r\n---\nrule"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	cfg := &taijicfg.Config{Root: projDir}
	packLoader := packs.NewLoader([]string{taijicfg.GlobalPacksDir()})
	packIdx := packs.NewIndex(packLoader, nil, cfg, projDir)
	_ = packIdx.Reload()

	h := &runtimeHandle{
		cfg: cfg,
		rt: &runtime.Runtime{
			PackIndex: packIdx,
		},
	}

	// 1. Add source via bridge.
	srcFile := filepath.Join(tmp, "spec.md")
	if err := os.WriteFile(srcFile, []byte("# Spec\nImportant requirement.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	src, err := addSourceForHandle(h, srcFile, "Spec Doc")
	if err != nil {
		t.Fatal(err)
	}
	if src.Mode != sources.ModeIdx || src.Status != sources.StatusReady {
		t.Fatalf("unexpected added source: %+v", src)
	}

	// 2. Set mode pin & check pinned budget in list payload.
	pinned, err := setSourceModeForHandle(h, src.ID, sources.ModePin)
	if err != nil || pinned.Mode != sources.ModePin {
		t.Fatalf("setSourceModeForHandle(pin) = %+v, %v", pinned, err)
	}
	payload, err := buildSourcesListPayload(h)
	if err != nil {
		t.Fatal(err)
	}
	if !payload.IsNotebook || len(payload.Sources) != 1 || payload.PinnedChars <= 0 {
		t.Fatalf("unexpected payload: %+v", payload)
	}
	if len(payload.GlobalPacks) != 2 || !payload.GlobalPacks[0].Enabled || !payload.GlobalPacks[1].Enabled {
		t.Fatalf("expected 2 enabled global packs by default: %+v", payload.GlobalPacks)
	}

	// 3. Opt-in only shared-a -> persisted on config & reflected in payload.
	if err := setGlobalPacksOptInForHandle(h, `["shared-a"]`); err != nil {
		t.Fatal(err)
	}
	payload, err = buildSourcesListPayload(h)
	if err != nil {
		t.Fatal(err)
	}
	if !payload.GlobalPacksOptInExplicit {
		t.Fatal("expected GlobalPacksOptInExplicit=true")
	}
	var enabledA, enabledB bool
	for _, gp := range payload.GlobalPacks {
		if gp.Name == "shared-a" {
			enabledA = gp.Enabled
		}
		if gp.Name == "shared-b" {
			enabledB = gp.Enabled
		}
	}
	if !enabledA || enabledB {
		t.Fatalf("expected only shared-a enabled, got %+v", payload.GlobalPacks)
	}

	// 4. Title update, reindex, remove.
	renamed, err := setSourceTitleForHandle(h, src.ID, "Renamed Spec")
	if err != nil || renamed.Title != "Renamed Spec" {
		t.Fatalf("setSourceTitleForHandle = %+v, %v", renamed, err)
	}
	reindexed, err := reindexSourceForHandle(h, src.ID)
	if err != nil || reindexed.Status != sources.StatusReady {
		t.Fatalf("reindexSourceForHandle = %+v, %v", reindexed, err)
	}
	if err := removeSourceForHandle(h, src.ID); err != nil {
		t.Fatal(err)
	}
	payload, _ = buildSourcesListPayload(h)
	if len(payload.Sources) != 0 {
		t.Fatalf("expected 0 sources after remove, got %+v", payload.Sources)
	}

	// 5. Non-notebook root reports IsNotebook=false and rejects addSource.
	nonNB := &runtimeHandle{cfg: &taijicfg.Config{Root: filepath.Join(tmp, "plain-folder")}}
	plainPayload, err := buildSourcesListPayload(nonNB)
	if err != nil || plainPayload.IsNotebook {
		t.Fatalf("expected IsNotebook=false for plain folder, got %+v err=%v", plainPayload, err)
	}
	if _, err := addSourceForHandle(nonNB, srcFile, "Nope"); err == nil {
		t.Fatal("expected addSourceForHandle error outside notebook project")
	}
}

func TestPackInspectionPreviewAndReload(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	projDir := filepath.Join(taijicfg.NotebooksDir(), "notes")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := taijicfg.RegisterProjectNamed(projDir, "Notes", false); err != nil {
		t.Fatal(err)
	}

	// Global pack with frontmatter metadata.
	gpDir := filepath.Join(taijicfg.GlobalPacksDir(), "style-guide")
	if err := os.MkdirAll(gpDir, 0o755); err != nil {
		t.Fatal(err)
	}
	gpNodePath := filepath.Join(gpDir, "tone.md")
	if err := os.WriteFile(gpNodePath, []byte("---\nname: Tone Rules\ndescription: Keep prose crisp and concise\ninjection: always\nkeywords: [tone, prose]\n---\nWrite clearly.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Project pack (simulating remember_in_pack output).
	ppDir := filepath.Join(taijicfg.ProjectPacksDir(projDir), "sauerteig")
	if err := os.MkdirAll(ppDir, 0o755); err != nil {
		t.Fatal(err)
	}
	ppNodePath := filepath.Join(ppDir, "starter.md")
	if err := os.WriteFile(ppNodePath, []byte("---\nname: Starter Notes\ndescription: Feeding ratio 1:2:2\ninjection: semantic\nkeywords: [starter, feed]\n---\nFeed twice daily.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := &taijicfg.Config{Root: projDir}
	packLoader := packs.NewLoader([]string{taijicfg.ProjectPacksDir(projDir), taijicfg.GlobalPacksDir()})
	packIdx := packs.NewIndex(packLoader, nil, cfg, projDir)
	_ = packIdx.Reload()

	srcSvc := sources.NewService(taijicfg.ProjectNotebookSourcesDir(projDir), nil, sources.Options{
		PDFExtractor: func(_ context.Context, _ string) (string, error) {
			return "Extracted line 1\nExtracted line 2\n", nil
		},
	})
	h := &runtimeHandle{
		cfg: cfg,
		rt: &runtime.Runtime{
			PackIndex: packIdx,
			Sources:   srcSvc,
		},
	}

	payload, err := buildSourcesListPayload(h)
	if err != nil {
		t.Fatal(err)
	}
	if len(payload.GlobalPacks) != 1 || len(payload.GlobalPacks[0].Nodes) != 1 {
		t.Fatalf("expected 1 global pack with 1 node, got %+v", payload.GlobalPacks)
	}
	gn := payload.GlobalPacks[0].Nodes[0]
	if gn.Name != "Tone Rules" || gn.Injection != "always" || gn.Description != "Keep prose crisp and concise" {
		t.Fatalf("unexpected global node metadata: %+v", gn)
	}
	if len(gn.Keywords) != 2 || gn.CharCount <= 0 || gn.TokenEstimate <= 0 || gn.ReadOnly {
		t.Fatalf("unexpected global node details: %+v", gn)
	}

	if len(payload.ProjectPacks) != 1 || len(payload.ProjectPacks[0].Nodes) != 1 {
		t.Fatalf("expected 1 project pack with 1 node, got %+v", payload.ProjectPacks)
	}
	pn := payload.ProjectPacks[0].Nodes[0]
	if pn.Name != "Starter Notes" || pn.Injection != "semantic" || pn.ReadOnly {
		t.Fatalf("unexpected project node metadata: %+v", pn)
	}

	// Preview pack node succeeds and counts exact lines without trailing-newline off-by-one.
	packPrev, err := readTextPreviewForHandle(h, "pack", pn.AbsPath)
	if err != nil {
		t.Fatalf("readTextPreviewForHandle(pack) failed: %v", err)
	}
	if !strings.Contains(packPrev.Content, "Feed twice daily.") || packPrev.ReadOnly {
		t.Fatalf("unexpected pack preview: %+v", packPrev)
	}
	if packPrev.LineCount != 7 || !strings.Contains(packPrev.Meta, "7 lines") {
		t.Fatalf("expected exact 7 lines (trailing newline trimmed), got line_count=%d meta=%q", packPrev.LineCount, packPrev.Meta)
	}

	// Preview outside allowed pack/notebook roots is rejected.
	outside := filepath.Join(tmp, "secret.txt")
	_ = os.WriteFile(outside, []byte("top secret"), 0o644)
	if _, err := readTextPreviewForHandle(h, "pack", outside); err == nil {
		t.Fatal("expected preview outside pack dirs to fail")
	}

	// Add fake PDF source and preview its extracted cache (.extracted/<id>.txt).
	pdfFile := filepath.Join(tmp, "lecture.pdf")
	_ = os.WriteFile(pdfFile, []byte("%PDF-1.4 dummy"), 0o644)
	pdfSrc, err := addSourceForHandle(h, pdfFile, "Lecture PDF")
	if err != nil {
		t.Fatal(err)
	}
	pdfPrev, err := readTextPreviewForHandle(h, "source", pdfSrc.ID)
	if err != nil {
		t.Fatalf("readTextPreviewForHandle(source pdf) failed: %v", err)
	}
	if !pdfPrev.ReadOnly || !pdfPrev.Extracted || !strings.Contains(pdfPrev.Content, "Extracted line 1") {
		t.Fatalf("expected read-only extracted pdf preview, got %+v", pdfPrev)
	}

	// Add large text source and verify clean truncation.
	bigFile := filepath.Join(tmp, "big.md")
	_ = os.WriteFile(bigFile, []byte(strings.Repeat("0123456789abcdef\n", 15000)), 0o644)
	bigSrc, err := addSourceForHandle(h, bigFile, "Big Doc")
	if err != nil {
		t.Fatal(err)
	}
	bigPrev, err := readTextPreviewForHandle(h, "source", bigSrc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !bigPrev.Truncated || !strings.Contains(bigPrev.Content, "[preview truncated") {
		t.Fatalf("expected truncated preview notice, got truncated=%v len=%d", bigPrev.Truncated, len(bigPrev.Content))
	}

	// Edit project pack node on disk & call reloadPacksForHandle -> updated metadata reflected.
	if err := os.WriteFile(ppNodePath, []byte("---\nname: Starter Updated\ndescription: Ratio 1:3:3\ninjection: keyword\nkeywords: [starter]\n---\nUpdated note.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := reloadPacksForHandle(h); err != nil {
		t.Fatalf("reloadPacksForHandle failed: %v", err)
	}
	reloaded, err := buildSourcesListPayload(h)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.ProjectPacks[0].Nodes[0].Name != "Starter Updated" || reloaded.ProjectPacks[0].Nodes[0].Injection != "keyword" {
		t.Fatalf("expected updated node after reload, got %+v", reloaded.ProjectPacks[0].Nodes[0])
	}
}

func TestGlobalSourcesBridgeAndProjectOverrides(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	// Create a global pack so Global Settings -> Sources also lists it.
	gpDir := filepath.Join(taijicfg.GlobalPacksDir(), "house-style")
	if err := os.MkdirAll(gpDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gpDir, "tone.md"), []byte("---\nname: Tone\ninjection: always\n---\nKeep crisp.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Standalone plain folder handle.
	plainHandle := &runtimeHandle{
		cfg: &taijicfg.Config{Root: filepath.Join(tmp, "folder")},
		rt:  &runtime.Runtime{},
	}

	gFile := filepath.Join(tmp, "linux.md")
	_ = os.WriteFile(gFile, []byte("# Linux\nUseful systemd commands.\n"), 0o644)
	gSrc, err := addSourceForScope(plainHandle, "global", gFile, "Linux Manual")
	if err != nil {
		t.Fatal(err)
	}
	if gSrc.Mode != sources.ModeIdx || gSrc.Scope != "global" {
		t.Fatalf("expected global source default idx + scope=global, got %+v", gSrc)
	}

	// Global Settings payload shows master library & global packs.
	gPayload, err := buildSourcesListPayloadForScope(plainHandle, "global")
	if err != nil {
		t.Fatal(err)
	}
	if len(gPayload.Sources) != 1 || len(gPayload.GlobalPacks) != 1 {
		t.Fatalf("expected 1 global source and 1 global pack, got %+v", gPayload)
	}

	// Standalone folder sidebar payload (active scope) exposes active global sources!
	plainActive, err := buildSourcesListPayloadForScope(plainHandle, "project")
	if err != nil {
		t.Fatal(err)
	}
	if plainActive.IsNotebook {
		t.Fatal("expected IsNotebook=false for plain folder")
	}
	if len(plainActive.GlobalSources) != 1 || plainActive.GlobalSources[0].ID != gSrc.ID {
		t.Fatalf("expected plain folder to see global source, got %+v", plainActive.GlobalSources)
	}

	// Global preview is writable.
	gPrev, err := readTextPreviewForHandle(plainHandle, "global_source", gSrc.ID)
	if err != nil || gPrev.ReadOnly || !strings.Contains(gPrev.Content, "systemd") {
		t.Fatalf("expected writable global source preview, got %+v err=%v", gPrev, err)
	}

	// Now open a Notebook Project and override the global source to pin, then clear to inherit.
	projDir := filepath.Join(taijicfg.NotebooksDir(), "uni")
	_ = os.MkdirAll(projDir, 0o755)
	_ = taijicfg.RegisterProjectNamed(projDir, "Uni", false)
	projCfg := &taijicfg.Config{Root: projDir}
	projHandle := &runtimeHandle{
		cfg: projCfg,
		rt:  &runtime.Runtime{},
	}

	if _, err := setSourceModeForScope(projHandle, "project", gSrc.ID, sources.ModePin); err != nil {
		t.Fatal(err)
	}
	pPayload, err := buildSourcesListPayloadForScope(projHandle, "project")
	if err != nil {
		t.Fatal(err)
	}
	if pPayload.PinnedChars <= 0 {
		t.Fatalf("expected promoted global source to contribute to pinned budget, got %+v", pPayload)
	}
	if len(pPayload.GlobalSources) != 1 || !pPayload.GlobalSources[0].Overridden || pPayload.GlobalSources[0].Mode != sources.ModePin {
		t.Fatalf("expected overridden global source pin, got %+v", pPayload.GlobalSources)
	}

	// Clear override back to inherit (global idx).
	if _, err := setSourceModeForScope(projHandle, "project", gSrc.ID, "inherit"); err != nil {
		t.Fatal(err)
	}
	pPayload, _ = buildSourcesListPayloadForScope(projHandle, "project")
	if pPayload.GlobalSources[0].Overridden || pPayload.GlobalSources[0].Mode != sources.ModeIdx || pPayload.PinnedChars != 0 {
		t.Fatalf("expected global source reverted to inherited idx, got %+v", pPayload)
	}
}
