package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
)

func TestReloadRuntimeDerivesLocalFromTargetRoot(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	projDir := filepath.Join(taijicfg.NotebooksDir(), "proj-one")
	folderDir := filepath.Join(tmp, "folder-one")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(folderDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := taijicfg.RegisterProjectNamed(projDir, "Proj One", false); err != nil {
		t.Fatal(err)
	}
	if err := taijicfg.RegisterProject(folderDir, true); err != nil {
		t.Fatal(err)
	}

	h := &runtimeHandle{localMode: true}
	if err := h.reloadRuntime(context.Background(), projDir); err != nil {
		t.Fatalf("reloadRuntime(projDir): %v", err)
	}
	defer h.closeRuntime()
	if h.cfg.StorageLocal {
		t.Fatal("expected StorageLocal=false when reloading a non-local Project even with h.localMode=true")
	}

	if err := h.reloadRuntime(context.Background(), folderDir); err != nil {
		t.Fatalf("reloadRuntime(folderDir): %v", err)
	}
	if !h.cfg.StorageLocal {
		t.Fatal("expected StorageLocal=true when reloading a local Folder")
	}
}
