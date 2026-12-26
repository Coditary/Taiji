package sources

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coditary/taiji/internal/rag"
)

func TestGlobalSourcesLayerAndProjectOverrides(t *testing.T) {
	tmp := t.TempDir()
	globalDir := filepath.Join(tmp, "global-sources")
	projDir := filepath.Join(tmp, "proj-sources")

	globalSvc := NewService(globalDir, nil, Options{Collection: rag.GlobalSourcesCollection})
	if globalSvc.Collection() != rag.GlobalSourcesCollection {
		t.Fatalf("expected global collection %q, got %q", rag.GlobalSourcesCollection, globalSvc.Collection())
	}

	gFile1 := filepath.Join(tmp, "linux-manual.md")
	_ = os.WriteFile(gFile1, []byte("# Linux Manual\nsystemd journalctl basics and tips.\n"), 0o644)
	gSrc1, err := globalSvc.AddSource(context.Background(), gFile1, "Linux Manual", ModeIdx)
	if err != nil {
		t.Fatal(err)
	}
	if gSrc1.Mode != ModeIdx {
		t.Fatalf("expected global source default mode idx, got %q", gSrc1.Mode)
	}

	gFile2 := filepath.Join(tmp, "shared-rules.md")
	_ = os.WriteFile(gFile2, []byte("# Shared Rules\nAlways write concise bullet points.\n"), 0o644)
	gSrc2, err := globalSvc.AddSource(context.Background(), gFile2, "Shared Rules", ModeIdx)
	if err != nil {
		t.Fatal(err)
	}

	// Project with override: mute linux-manual to off, promote shared-rules to pin.
	projSvc := NewService(projDir, nil, Options{MaxPinnedChars: 2000})
	projSvc.SetGlobalLayer(globalSvc, map[string]string{
		gSrc1.ID: ModeOff,
		gSrc2.ID: ModePin,
	})

	pFile := filepath.Join(tmp, "project-spec.md")
	_ = os.WriteFile(pFile, []byte("# Project Spec\nProject specific architecture notes.\n"), 0o644)
	pSrc, err := projSvc.AddSource(context.Background(), pFile, "Project Spec", ModeIdx)
	if err != nil {
		t.Fatal(err)
	}

	// Active sources: project-spec (idx) + shared-rules (pin); linux-manual is muted (off).
	active := projSvc.ListActive()
	if len(active) != 2 {
		t.Fatalf("expected 2 active sources (project + pinned global), got %+v", active)
	}
	if !projSvc.HasActiveSources() {
		t.Fatal("expected HasActiveSources() == true")
	}

	// Muted global source must not be readable or searchable from project.
	if _, err := projSvc.ReadSource(gSrc1.ID, 1, 10); err == nil {
		t.Fatal("expected muted global source ReadSource to fail")
	}
	hits, err := projSvc.Search(context.Background(), "journalctl", "", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 0 {
		t.Fatalf("expected 0 hits for muted global source, got %+v", hits)
	}

	// Promoted global source appears in pinned prompt section!
	prompt := projSvc.AssemblePrompt(2000)
	if !strings.Contains(prompt, "Shared Rules") || !strings.Contains(prompt, "concise bullet points") {
		t.Fatalf("expected promoted global source in pinned prompt, got:\n%s", prompt)
	}
	if !strings.Contains(prompt, pSrc.ID) {
		t.Fatalf("expected project source in indexed catalog, got:\n%s", prompt)
	}
	if strings.Contains(prompt, "Linux Manual") {
		t.Fatalf("expected muted global source excluded from prompt, got:\n%s", prompt)
	}

	// Global view preserves override annotations.
	gv := projSvc.ListGlobalWithOverrides()
	if len(gv) != 2 {
		t.Fatalf("expected 2 global sources with overrides, got %+v", gv)
	}
	for _, s := range gv {
		if s.ID == gSrc1.ID {
			if s.Mode != ModeOff || s.GlobalMode != ModeIdx || !s.Overridden {
				t.Fatalf("unexpected override annotation for gSrc1: %+v", s)
			}
		}
		if s.ID == gSrc2.ID {
			if s.Mode != ModePin || s.GlobalMode != ModeIdx || !s.Overridden {
				t.Fatalf("unexpected override annotation for gSrc2: %+v", s)
			}
		}
	}

	// Preview works on global source via project service.
	prev, err := projSvc.PreviewSource(gSrc1.ID, 4096)
	if err != nil || !strings.Contains(prev.Content, "journalctl") {
		t.Fatalf("expected preview of global source to work, got %+v err=%v", prev, err)
	}
	if !prev.ReadOnly {
		t.Fatal("expected global source preview opened from project layer to be read_only=true")
	}

	// Clear override -> linux-manual inherits global IDX again.
	projSvc.SetGlobalOverride(gSrc1.ID, "")
	if _, err := projSvc.ReadSource(gSrc1.ID, 1, 10); err != nil {
		t.Fatalf("expected restored global source to be readable, got %v", err)
	}
}
