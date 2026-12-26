package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProjectNotebookDirHelpers(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	projDir := filepath.Join(NotebooksDir(), "mein-projekt")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}

	if got := ProjectNotebookDir(projDir); got != projDir {
		t.Fatalf("ProjectNotebookDir(notebook) = %q, want %q", got, projDir)
	}
	if got := ProjectInstructionsPath(projDir); got != filepath.Join(projDir, "instructions.md") {
		t.Fatalf("ProjectInstructionsPath(notebook) = %q", got)
	}
	if got := ProjectNotebookMemoryDir(projDir); got != filepath.Join(projDir, "memory") {
		t.Fatalf("ProjectNotebookMemoryDir(notebook) = %q", got)
	}
	if got := ProjectNotebookPacksDir(projDir); got != filepath.Join(projDir, "packs") {
		t.Fatalf("ProjectNotebookPacksDir(notebook) = %q", got)
	}
	if got := ProjectNotebookArtifactsDir(projDir); got != filepath.Join(projDir, "artifacts") {
		t.Fatalf("ProjectNotebookArtifactsDir(notebook) = %q", got)
	}

	// Non-notebook roots derive <NotebooksDir>/<base> consistently.
	other := filepath.Join(tmp, "work", "alpha")
	wantOtherNB := filepath.Join(NotebooksDir(), "alpha")
	if got := ProjectNotebookDir(other); got != wantOtherNB {
		t.Fatalf("ProjectNotebookDir(other) = %q, want %q", got, wantOtherNB)
	}
	if got := ProjectInstructionsPath(other); got != filepath.Join(wantOtherNB, "instructions.md") {
		t.Fatalf("ProjectInstructionsPath(other) = %q", got)
	}
}

func TestProjectPacksDirNotebookAndLegacy(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	projDir := filepath.Join(NotebooksDir(), "sauerteig")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := RegisterProjectNamed(projDir, "Sauerteig", false); err != nil {
		t.Fatal(err)
	}

	if got, want := ProjectPacksDir(projDir), filepath.Join(projDir, "packs"); got != want {
		t.Fatalf("ProjectPacksDir(notebook) = %q, want %q", got, want)
	}
	if got, want := ProjectPacksLegacyDir(projDir), filepath.Join(ManagedRuntimeDir(projDir), "packs"); got != want {
		t.Fatalf("ProjectPacksLegacyDir(notebook) = %q, want %q", got, want)
	}

	folder := filepath.Join(tmp, "repos", "demo")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := RegisterProject(folder, true); err != nil {
		t.Fatal(err)
	}
	if got, want := ProjectPacksDir(folder), filepath.Join(folder, ".taiji", "packs"); got != want {
		t.Fatalf("ProjectPacksDir(folder) = %q, want %q", got, want)
	}
	if got := ProjectPacksLegacyDir(folder); got != "" {
		t.Fatalf("ProjectPacksLegacyDir(folder) = %q, want empty", got)
	}
}
