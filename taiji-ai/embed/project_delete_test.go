package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
)

func TestDeleteCurrentProjectSwitchesToStandaloneAndDoesNotAppearInFolders(t *testing.T) {
	origWD, err := os.Getwd()
	if err == nil {
		t.Cleanup(func() { _ = os.Chdir(origWD) })
	}

	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	projDir := filepath.Join(taijicfg.NotebooksDir(), "demo-proj")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := taijicfg.RegisterProjectNamed(projDir, "Demo Proj", false); err != nil {
		t.Fatal(err)
	}

	h := &runtimeHandle{workDir: projDir}
	if err := h.reloadRuntime(context.Background(), projDir); err != nil {
		t.Fatalf("reloadRuntime(projDir): %v", err)
	}
	defer h.closeRuntime()

	if err := deleteProjectForHandle(h, projDir); err != nil {
		t.Fatalf("deleteProjectForHandle: %v", err)
	}

	wantChats := taijicfg.AdminChatsRoot()
	if filepath.Clean(h.cfg.Root) != filepath.Clean(wantChats) {
		t.Fatalf("h.cfg.Root = %q, want standalone chats root %q", h.cfg.Root, wantChats)
	}

	sidebar, err := buildEmbedSidebar(h.cfg.Root, h.currentSessionID())
	if err != nil {
		t.Fatalf("buildEmbedSidebar: %v", err)
	}
	if sidebar.CurrentProject != taijicfg.UserWorkspaceAlias {
		t.Fatalf("sidebar.CurrentProject = %q, want %q", sidebar.CurrentProject, taijicfg.UserWorkspaceAlias)
	}
	if len(sidebar.Projects) != 0 {
		t.Fatalf("sidebar.Projects = %#v, want empty", sidebar.Projects)
	}
	if len(sidebar.Folders) != 0 {
		t.Fatalf("sidebar.Folders = %#v, want empty (deleted project must not appear in FOLDERS)", sidebar.Folders)
	}
}

func TestDeleteCurrentProjectThenEnsureSessionDoesNotReRegister(t *testing.T) {
	origWD, err := os.Getwd()
	if err == nil {
		t.Cleanup(func() { _ = os.Chdir(origWD) })
	}

	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	projDir := filepath.Join(taijicfg.NotebooksDir(), "temp-proj")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := taijicfg.RegisterProjectNamed(projDir, "Temp Proj", false); err != nil {
		t.Fatal(err)
	}

	// Simulate a handle that originally started with localMode=true.
	h := &runtimeHandle{workDir: projDir, localMode: true}
	if err := h.reloadRuntime(context.Background(), projDir); err != nil {
		t.Fatalf("reloadRuntime(projDir): %v", err)
	}
	defer h.closeRuntime()

	if err := deleteProjectForHandle(h, projDir); err != nil {
		t.Fatalf("deleteProjectForHandle: %v", err)
	}
	if _, err := h.ensureSession(); err != nil {
		t.Fatalf("ensureSession: %v", err)
	}

	sidebar, err := buildEmbedSidebar(h.cfg.Root, h.currentSessionID())
	if err != nil {
		t.Fatalf("buildEmbedSidebar: %v", err)
	}
	if len(sidebar.Projects) != 0 {
		t.Fatalf("sidebar.Projects = %#v, want empty after ensureSession", sidebar.Projects)
	}
	if len(sidebar.Folders) != 0 {
		t.Fatalf("sidebar.Folders = %#v, want empty after ensureSession (must not re-register deleted project or admin chats)", sidebar.Folders)
	}
}

func TestDeleteCurrentFolderSwitchesToStandaloneAndDoesNotAppearInFolders(t *testing.T) {
	origWD, err := os.Getwd()
	if err == nil {
		t.Cleanup(func() { _ = os.Chdir(origWD) })
	}

	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	folderDir := filepath.Join(tmp, "my-folder")
	if err := os.MkdirAll(folderDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := taijicfg.RegisterProject(folderDir, true); err != nil {
		t.Fatal(err)
	}

	h := &runtimeHandle{workDir: folderDir, localMode: true}
	if err := h.reloadRuntime(context.Background(), folderDir); err != nil {
		t.Fatalf("reloadRuntime(folderDir): %v", err)
	}
	defer h.closeRuntime()

	if err := deleteProjectForHandle(h, folderDir); err != nil {
		t.Fatalf("deleteProjectForHandle: %v", err)
	}

	wantChats := taijicfg.AdminChatsRoot()
	if filepath.Clean(h.cfg.Root) != filepath.Clean(wantChats) {
		t.Fatalf("h.cfg.Root = %q, want standalone chats root %q", h.cfg.Root, wantChats)
	}

	sidebar, err := buildEmbedSidebar(h.cfg.Root, h.currentSessionID())
	if err != nil {
		t.Fatalf("buildEmbedSidebar: %v", err)
	}
	if len(sidebar.Folders) != 0 {
		t.Fatalf("sidebar.Folders = %#v, want empty (deleted folder must not stay in FOLDERS)", sidebar.Folders)
	}
}

func TestStartupDoesNotReRegisterDeletedProjectCWD(t *testing.T) {
	origWD, err := os.Getwd()
	if err == nil {
		t.Cleanup(func() { _ = os.Chdir(origWD) })
	}

	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	repoDir := filepath.Join(tmp, "Taiji")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Simulate user restarting taiji-tui from repoDir after deleting that project.
	h, err := initRuntimeHandle(repoDir, false)
	if err != nil {
		t.Fatalf("initRuntimeHandle: %v", err)
	}
	defer h.closeRuntime()

	if taijicfg.IsRegisteredProject(repoDir) {
		t.Fatalf("startup must not re-register deleted/unregistered launch cwd %q in projects.json", repoDir)
	}
	wantChats := taijicfg.AdminChatsRoot()
	if filepath.Clean(h.cfg.Root) != filepath.Clean(wantChats) {
		t.Fatalf("h.cfg.Root = %q, want standalone chats root %q", h.cfg.Root, wantChats)
	}

	sidebar, err := buildEmbedSidebar(h.cfg.Root, h.currentSessionID())
	if err != nil {
		t.Fatalf("buildEmbedSidebar: %v", err)
	}
	if len(sidebar.Projects) != 0 {
		t.Fatalf("sidebar.Projects = %#v, want empty", sidebar.Projects)
	}
	if len(sidebar.Folders) != 0 {
		t.Fatalf("sidebar.Folders = %#v, want empty", sidebar.Folders)
	}
}

func TestStartupLocalModeRegistersCWD(t *testing.T) {
	origWD, err := os.Getwd()
	if err == nil {
		t.Cleanup(func() { _ = os.Chdir(origWD) })
	}

	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	folderDir := filepath.Join(tmp, "local-proj")
	if err := os.MkdirAll(folderDir, 0o755); err != nil {
		t.Fatal(err)
	}
	h, err := initRuntimeHandle(folderDir, true)
	if err != nil {
		t.Fatalf("initRuntimeHandle(local): %v", err)
	}
	defer h.closeRuntime()

	if !taijicfg.IsRegisteredProject(folderDir) {
		t.Fatalf("localMode=true startup should register %q", folderDir)
	}
	if filepath.Clean(h.cfg.Root) != filepath.Clean(folderDir) {
		t.Fatalf("h.cfg.Root = %q, want %q", h.cfg.Root, folderDir)
	}
}
