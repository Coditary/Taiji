package config

import (
	"path/filepath"
	"testing"
)

func TestUnregisterProjectRemovesRegistryEntry(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	root := filepath.Join(t.TempDir(), "demo")
	if err := RegisterProject(root, true); err != nil {
		t.Fatal(err)
	}
	if err := UnregisterProject(root); err != nil {
		t.Fatal(err)
	}

	folders, err := VisibleFolders("")
	if err != nil {
		t.Fatal(err)
	}
	if len(folders) != 0 {
		t.Fatalf("folders = %#v, want empty after unregister", folders)
	}
}

func TestUnregisterProjectUnknownRootIsNoOp(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	if err := UnregisterProject(filepath.Join(t.TempDir(), "missing")); err != nil {
		t.Fatal(err)
	}
}
