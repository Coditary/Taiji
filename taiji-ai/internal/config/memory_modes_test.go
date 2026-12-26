package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProjectMemoryDirNotebookMode(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	projDir := filepath.Join(NotebooksDir(), "mein-projekt")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := RegisterProjectNamed(projDir, "Mein Projekt", false); err != nil {
		t.Fatal(err)
	}

	got := ProjectMemoryDir(projDir)
	want := filepath.Join(projDir, "memory")
	if got != want {
		t.Fatalf("ProjectMemoryDir(notebook) = %q, want %q", got, want)
	}

	legacy := ProjectMemoryLegacyDir(projDir)
	wantLegacy := filepath.Join(ManagedRuntimeDir(projDir), "memory")
	if legacy != wantLegacy {
		t.Fatalf("ProjectMemoryLegacyDir(notebook) = %q, want %q", legacy, wantLegacy)
	}
}

func TestProjectMemoryDirFolderMode(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	folder := filepath.Join(tmp, "work", "my-folder")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := RegisterProject(folder, true); err != nil {
		t.Fatal(err)
	}

	got := ProjectMemoryDir(folder)
	want := filepath.Join(folder, ".taiji", "memory")
	if got != want {
		t.Fatalf("ProjectMemoryDir(folder) = %q, want %q", got, want)
	}
	if legacy := ProjectMemoryLegacyDir(folder); legacy != "" {
		t.Fatalf("expected no legacy dir for folder mode, got %q", legacy)
	}
}

func TestStandaloneChatsRootDetectionAndStorageLocal(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	chatsRoot := AdminChatsRoot()
	if !IsStandaloneChatsRoot(UserWorkspaceAlias) {
		t.Fatal("expected UserWorkspaceAlias to be standalone")
	}
	if !IsStandaloneChatsRoot(chatsRoot) {
		t.Fatalf("expected %q to be standalone", chatsRoot)
	}
	other := filepath.Join(tmp, "some-repo")
	if IsStandaloneChatsRoot(other) {
		t.Fatalf("expected %q not to be standalone", other)
	}

	// Even if a stray .taiji/config.yaml exists under AdminChatsRoot, it must not flip to local storage.
	strayCfg := filepath.Join(chatsRoot, ".taiji", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(strayCfg), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(strayCfg, []byte("default_provider: dummy\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if ProjectStorageLocal(chatsRoot) {
		t.Fatal("expected ProjectStorageLocal(AdminChatsRoot()) to stay false")
	}
}

func TestRepoPacksDirsEnabledOnly(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	projDir := filepath.Join(NotebooksDir(), "proj")
	repoEnabled := filepath.Join(tmp, "repo-a")
	repoDisabled := filepath.Join(tmp, "repo-b")
	repoNoPacks := filepath.Join(tmp, "repo-c")

	for _, d := range []string{
		projDir,
		filepath.Join(repoEnabled, ".taiji", "packs"),
		filepath.Join(repoDisabled, ".taiji", "packs"),
		repoNoPacks,
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	on, off := true, false
	cfg := &Config{
		Root: projDir,
		Repos: []ProjectRepo{
			{Name: "a", Path: repoEnabled, Enabled: &on},
			{Name: "b", Path: repoDisabled, Enabled: &off},
			{Name: "c", Path: repoNoPacks, Enabled: &on},
		},
	}

	repoDirs := RepoPacksDirs(cfg.Repos)
	wantRepo := filepath.Join(repoEnabled, ".taiji", "packs")
	if len(repoDirs) != 1 || repoDirs[0] != wantRepo {
		t.Fatalf("RepoPacksDirs = %v, want [%q]", repoDirs, wantRepo)
	}

	allDirs := DefaultPacksDirsForConfig(cfg)
	if len(allDirs) != 3 {
		t.Fatalf("DefaultPacksDirsForConfig = %v, want 3 entries (project, repo, global)", allDirs)
	}
	if allDirs[0] != ProjectPacksDir(projDir) || allDirs[1] != wantRepo || allDirs[2] != GlobalPacksDir() {
		t.Fatalf("unexpected order in DefaultPacksDirsForConfig = %v", allDirs)
	}
}
