package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestArtifactDirsCentralizedPerMode(t *testing.T) {
	tmp := t.TempDir()
	cfgHome := filepath.Join(tmp, "cfg")
	dataHome := filepath.Join(tmp, "data")
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	t.Setenv("XDG_DATA_HOME", dataHome)

	// Global / Standalone chats -> $XDG_CONFIG_HOME/taiji/artifacts
	wantGlobal := filepath.Join(cfgHome, "taiji", "artifacts")
	if got := GlobalArtifactsDir(); got != wantGlobal {
		t.Fatalf("GlobalArtifactsDir() = %q, want %q", got, wantGlobal)
	}
	if got := ProjectArtifactsDir(""); got != wantGlobal {
		t.Fatalf("ProjectArtifactsDir(\"\") = %q, want %q", got, wantGlobal)
	}
	if got := ProjectArtifactsDir(UserWorkspaceAlias); got != wantGlobal {
		t.Fatalf("ProjectArtifactsDir(user:chats) = %q, want %q", got, wantGlobal)
	}
	if got := ProjectArtifactsDir(AdminChatsRoot()); got != wantGlobal {
		t.Fatalf("ProjectArtifactsDir(AdminChatsRoot) = %q, want %q", got, wantGlobal)
	}

	// Project Mode -> $XDG_CONFIG_HOME/taiji/notebooks/<slug>/artifacts
	projDir := filepath.Join(NotebooksDir(), "sauerteig")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	wantProj := filepath.Join(projDir, "artifacts")
	if got := ProjectArtifactsDir(projDir); got != wantProj {
		t.Fatalf("ProjectArtifactsDir(project) = %q, want %q", got, wantProj)
	}

	// Folder Mode -> centralized under $XDG_CONFIG_HOME/taiji/artifacts/folders/<base>-<hash8>
	// (NOT inside <folder>/.taiji/artifacts and NOT colliding for identical basenames).
	folderA := filepath.Join(tmp, "dev", "app")
	folderB := filepath.Join(tmp, "uni", "app")
	gotA := ProjectArtifactsDir(folderA)
	gotB := ProjectArtifactsDir(folderB)
	if strings.HasPrefix(gotA, folderA) || strings.Contains(gotA, ".taiji") {
		t.Fatalf("Folder artifacts must not live inside folder: %q", gotA)
	}
	if !strings.HasPrefix(gotA, filepath.Join(wantGlobal, "folders")+string(filepath.Separator)) {
		t.Fatalf("Folder artifacts should be centralized under %s/folders, got %q", wantGlobal, gotA)
	}
	if gotA == gotB {
		t.Fatalf("distinct folders with same basename collided: %q", gotA)
	}
	if !strings.Contains(filepath.Base(gotA), "app-") {
		t.Fatalf("expected readable basename prefix in %q", gotA)
	}
	if strings.HasPrefix(gotA, dataHome) {
		t.Fatalf("Folder artifacts must not live in XDG_DATA_HOME: %q", gotA)
	}
}
