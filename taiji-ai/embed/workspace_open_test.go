package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/session"
)

func TestOpenedFolderChatStaysOutOfHomeWhenParentHasLegacyTaijiConfig(t *testing.T) {
	home := filepath.Join(t.TempDir(), "Leodoras")
	writeLegacyHomeTaiji(t, home)
	picked := filepath.Join(home, "Documents", "notes")
	assertOpenedFolderOwnsChat(t, home, picked, "hello from notes")
}

func TestOpenedFolderChatStaysOutOfGoModuleParent(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "module")
	if err := os.MkdirAll(parent, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(parent, "go.mod"), []byte("module example.com/parent\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	picked := filepath.Join(parent, "cmd", "tool")
	assertOpenedFolderOwnsChat(t, parent, picked, "hello from tool")
}

func TestOpenedFolderRejectsFilePath(t *testing.T) {
	t.Setenv("TAIJI_ROOT", "")
	file := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := openedFolderConfig(file); err == nil {
		t.Fatal("expected error for a file path")
	}
}

func assertOpenedFolderOwnsChat(t *testing.T, ancestor, picked, message string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("TAIJI_ROOT", "")
	restoreWD(t)

	if err := os.MkdirAll(picked, 0o755); err != nil {
		t.Fatal(err)
	}

	cfg, err := openedFolderConfig(picked)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Root != picked {
		t.Fatalf("folder root = %q, want picked folder %q (ancestor %q must not absorb it)", cfg.Root, picked, ancestor)
	}
	if err := taijicfg.RegisterProject(cfg.Root, true); err != nil {
		t.Fatal(err)
	}

	sess, err := session.New(cfg.Root, "", "", "tui-chat")
	if err != nil {
		t.Fatal(err)
	}
	sess.State.Messages = append(sess.State.Messages, provider.Message{
		Role:    provider.RoleUser,
		Content: message,
	})
	if err := sess.Save(); err != nil {
		t.Fatal(err)
	}

	if got := session.ProjectRoot(sess); got != picked {
		t.Fatalf("session project = %q, want %q", got, picked)
	}
	rel, err := filepath.Rel(picked, sess.Dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		t.Fatalf("session dir %q is outside picked folder %q", sess.Dir, picked)
	}

	sidebar, err := session.BuildSidebar(cfg.Root, sess.State.ID)
	if err != nil {
		t.Fatal(err)
	}
	if sidebar.CurrentProject != picked {
		t.Fatalf("current project = %q, want %q", sidebar.CurrentProject, picked)
	}
	if !folderListsSession(sidebar.Folders, picked, sess.State.ID) {
		t.Fatalf("folders = %#v, want session %q under %q", sidebar.Folders, sess.State.ID, picked)
	}
	if folderListsSession(sidebar.Folders, ancestor, sess.State.ID) {
		t.Fatalf("session %q was stored under ancestor %q", sess.State.ID, ancestor)
	}
}

func writeLegacyHomeTaiji(t *testing.T, home string) {
	t.Helper()
	dir := filepath.Join(home, ".taiji")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("default_provider: gemma4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func folderListsSession(folders []taijicfg.ProjectSessions, root, sessionID string) bool {
	for _, folder := range folders {
		if folder.Root != root {
			continue
		}
		for _, entry := range folder.Sessions {
			if entry.ID == sessionID {
				return true
			}
		}
	}
	return false
}

func restoreWD(t *testing.T) {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chdir(wd)
	})
}
