package packs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppendToNodeCreatesAndAppends(t *testing.T) {
	root := t.TempDir()
	packRoot := filepath.Join(root, "packs")
	packName := "story"
	if err := os.MkdirAll(filepath.Join(packRoot, packName), 0o755); err != nil {
		t.Fatal(err)
	}

	path, err := AppendToNode([]string{packRoot}, packName, "lore/intro", "First fact.")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "First fact.") {
		t.Fatalf("content=%q", raw)
	}

	path2, err := AppendToNode([]string{packRoot}, packName, "lore/intro", "Second fact.")
	if err != nil {
		t.Fatal(err)
	}
	if path2 != path {
		t.Fatalf("paths differ: %q vs %q", path, path2)
	}
	raw, _ = os.ReadFile(path)
	if !strings.Contains(string(raw), "Second fact.") {
		t.Fatalf("append failed: %q", raw)
	}
}

func TestAppendToNodeRejectsInvalid(t *testing.T) {
	_, err := AppendToNode(nil, "", "node", "x")
	if err == nil {
		t.Fatal("expected validation error")
	}
	_, err = AppendToNode([]string{t.TempDir()}, "p", "../escape", "x")
	if err == nil {
		t.Fatal("expected path escape error")
	}
}

func TestAppendToNodeWithScopeRoutesGlobalAndProject(t *testing.T) {
	projDir := filepath.Join(t.TempDir(), "proj-packs")
	globalDir := filepath.Join(t.TempDir(), "global-packs")

	// Explicit scope=global writes to globalDir even when projDir is first.
	gPath, err := AppendToNodeWithScope([]string{projDir, globalDir}, globalDir, "global", "shared", "rules", "Global rule.")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(gPath, globalDir) {
		t.Fatalf("expected global path under %q, got %q", globalDir, gPath)
	}

	// Explicit scope=project writes to projDir.
	pPath, err := AppendToNodeWithScope([]string{projDir, globalDir}, globalDir, "project", "local", "notes", "Project note.")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(pPath, projDir) {
		t.Fatalf("expected project path under %q, got %q", projDir, pPath)
	}

	// When only globalDir is writable (standalone chat), scope=project still routes to globalDir.
	sPath, err := AppendToNodeWithScope([]string{globalDir}, globalDir, "project", "fallback", "notes", "Standalone note.")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(sPath, globalDir) {
		t.Fatalf("expected standalone fallback under %q, got %q", globalDir, sPath)
	}
}
