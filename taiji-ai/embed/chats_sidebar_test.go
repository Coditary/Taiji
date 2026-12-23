package main

import (
	"os"
	"path/filepath"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/session"
)

func TestEmbedSidebarListsAdminStandaloneChatsAndMapsAlias(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("TAIJI_ROOT", "")
	restoreWD(t)

	projDir := filepath.Join(t.TempDir(), "demo-proj")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := taijicfg.RegisterProject(projDir, true); err != nil {
		t.Fatal(err)
	}

	diskRoot, displayRoot, isChats, err := resolveEmbedProjectRoot(taijicfg.UserWorkspaceAlias, projDir)
	if err != nil {
		t.Fatalf("resolveEmbedProjectRoot: %v", err)
	}
	if !isChats || displayRoot != taijicfg.UserWorkspaceAlias {
		t.Fatalf("got isChats=%v displayRoot=%q, want true / %q", isChats, displayRoot, taijicfg.UserWorkspaceAlias)
	}
	if diskRoot != taijicfg.AdminChatsRoot() {
		t.Fatalf("diskRoot=%q, want %q", diskRoot, taijicfg.AdminChatsRoot())
	}

	sess, err := session.New(diskRoot, "", "", "tui-chat")
	if err != nil {
		t.Fatal(err)
	}
	sess.State.Name = "Admin Standalone Note"
	sess.State.Messages = append(sess.State.Messages, provider.Message{
		Role:    provider.RoleUser,
		Content: "hello standalone",
	})
	if err := sess.Save(); err != nil {
		t.Fatal(err)
	}

	sidebar, err := buildEmbedSidebar(diskRoot, sess.State.ID)
	if err != nil {
		t.Fatalf("buildEmbedSidebar: %v", err)
	}
	if sidebar.CurrentProject != taijicfg.UserWorkspaceAlias {
		t.Fatalf("CurrentProject=%q, want %q", sidebar.CurrentProject, taijicfg.UserWorkspaceAlias)
	}
	if len(sidebar.Chats) != 1 || sidebar.Chats[0].ID != sess.State.ID {
		t.Fatalf("Chats=%#v, want session %q", sidebar.Chats, sess.State.ID)
	}
	for _, grp := range append(sidebar.Folders, sidebar.Projects...) {
		if grp.Root == diskRoot {
			t.Fatalf("standalone chats dir %q leaked into folders/projects", diskRoot)
		}
	}
}
