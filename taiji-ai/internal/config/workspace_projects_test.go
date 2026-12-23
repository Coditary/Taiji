package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestVisibleFoldersDoesNotDuplicateRegisteredProject(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	projRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(SessionsDir(projRoot), "s1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(SessionsDir(projRoot), "s1", "state.json"), []byte(`{"id":"s1","messages":1}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// Register as a multi-root Project (local=false).
	if err := RegisterProject(projRoot, false); err != nil {
		t.Fatal(err)
	}

	projects, err := VisibleProjects(projRoot)
	if err != nil {
		t.Fatal(err)
	}
	if len(projects) != 1 {
		t.Fatalf("projects = %#v, want 1", projects)
	}

	// Viewing the same active root must NOT duplicate it into Folders.
	folders, err := VisibleFolders(projRoot)
	if err != nil {
		t.Fatal(err)
	}
	if len(folders) != 0 {
		t.Fatalf("folders = %#v, want 0 (project must not duplicate into folders)", folders)
	}
}

func TestWorkspaceProjectStoreStandaloneMultiFolderAndPerUser(t *testing.T) {
	dir := t.TempDir()
	store := NewWorkspaceProjectStore(filepath.Join(dir, "workspace_projects.json"))

	// Create a standalone project with 0 folders for Alice.
	proj, err := store.Create(WorkspaceProject{
		Name:    "Backend Redesign",
		OwnerID: "alice",
		Settings: WorkspaceProjectSettings{
			Provider:          "openai",
			Model:             "gpt-4o",
			SystemPromptExtra: "Focus on Go.",
		},
	})
	if err != nil {
		t.Fatalf("create failed: %v", err)
	}
	if proj.ID == "" {
		t.Fatal("expected generated project ID")
	}
	if len(proj.Folders) != 0 {
		t.Fatalf("expected 0 folders, got %#v", proj.Folders)
	}

	// Attach two distinct folders.
	f1 := t.TempDir()
	f2 := t.TempDir()
	proj, err = store.AddFolder(proj.ID, f1)
	if err != nil {
		t.Fatalf("add folder 1: %v", err)
	}
	proj, err = store.AddFolder(proj.ID, f2)
	if err != nil {
		t.Fatalf("add folder 2: %v", err)
	}
	// Adding duplicate folder should be idempotent.
	proj, err = store.AddFolder(proj.ID, f1)
	if err != nil {
		t.Fatalf("add duplicate folder: %v", err)
	}
	if len(proj.Folders) != 2 {
		t.Fatalf("expected 2 unique folders, got %#v", proj.Folders)
	}

	// Bob gets his own project.
	_, err = store.Create(WorkspaceProject{
		Name:    "Bob Notes",
		OwnerID: "bob",
	})
	if err != nil {
		t.Fatalf("create bob project: %v", err)
	}

	// Per-user isolation: Alice sees only her project, Bob only his, Admin sees both.
	aliceList := store.ListForUser("alice", false)
	if len(aliceList) != 1 || aliceList[0].Name != "Backend Redesign" {
		t.Fatalf("alice list = %#v", aliceList)
	}
	bobList := store.ListForUser("bob", false)
	if len(bobList) != 1 || bobList[0].Name != "Bob Notes" {
		t.Fatalf("bob list = %#v", bobList)
	}
	adminList := store.ListForUser("admin", true)
	if len(adminList) != 2 {
		t.Fatalf("admin list = %#v, want 2", adminList)
	}

	// Detach one folder.
	proj, err = store.RemoveFolder(proj.ID, f1)
	if err != nil {
		t.Fatalf("remove folder: %v", err)
	}
	if len(proj.Folders) != 1 || proj.Folders[0] != cleanProjectRoot(f2) {
		t.Fatalf("remaining folders = %#v", proj.Folders)
	}

	// Reload from disk verifies persistence of settings & folders.
	reloaded := NewWorkspaceProjectStore(filepath.Join(dir, "workspace_projects.json"))
	got, ok := reloaded.Get(proj.ID)
	if !ok {
		t.Fatal("expected project to persist on disk")
	}
	if got.Settings.Model != "gpt-4o" || got.Settings.SystemPromptExtra != "Focus on Go." {
		t.Fatalf("persisted settings mismatch: %#v", got.Settings)
	}
	if len(got.Folders) != 1 {
		t.Fatalf("persisted folders mismatch: %#v", got.Folders)
	}
}
