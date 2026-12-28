package main

import (
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/session"
)

func TestBranchSessionForHandleRejectsEmptyAndNil(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	if _, err := branchSessionForHandle(nil, -1); err == nil {
		t.Fatalf("expected error for nil handle")
	}

	root := t.TempDir()
	work := t.TempDir()
	sess, err := session.New(root, "", "", "tui-chat")
	if err != nil {
		t.Fatalf("session.New: %v", err)
	}
	h := &runtimeHandle{
		cfg:     &taijicfg.Config{Root: root},
		workDir: work,
		session: sess,
	}

	if _, err := branchSessionForHandle(h, -1); err == nil {
		t.Fatalf("expected error when branching empty session with throughTurn=-1")
	}
	if _, err := branchSessionForHandle(h, 0); err == nil {
		t.Fatalf("expected error when branching empty session with throughTurn=0")
	}
}

func TestBranchSessionForHandleCopiesLatestTurnAndKeepsSourceIntact(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	root := t.TempDir()
	work := t.TempDir()
	if err := taijicfg.RegisterProject(root, true); err != nil {
		t.Fatalf("RegisterProject: %v", err)
	}
	src, err := session.New(root, "src-session", "p", "tui-chat")
	if err != nil {
		t.Fatalf("session.New: %v", err)
	}
	src.State.Name = "main-thread"
	src.State.NameManual = true
	src.State.Messages = []provider.Message{
		{Role: provider.RoleUser, Content: "first"},
		{Role: provider.RoleAssistant, Content: "answer-1"},
		{Role: provider.RoleUser, Content: "second"},
		{Role: provider.RoleAssistant, Content: "answer-2"},
	}
	if err := src.Save(); err != nil {
		t.Fatalf("src.Save: %v", err)
	}

	h := &runtimeHandle{
		cfg:       &taijicfg.Config{Root: root},
		workDir:   work,
		localMode: true,
		session:   src,
	}

	br, err := branchSessionForHandle(h, -1)
	if err != nil {
		t.Fatalf("branchSessionForHandle: %v", err)
	}
	if br.State.ID == src.State.ID {
		t.Fatalf("expected new session id")
	}
	if h.session.State.ID != br.State.ID {
		t.Fatalf("handle session = %q, want %q", h.session.State.ID, br.State.ID)
	}
	if br.State.Name != "main-thread (branch)" || !br.State.NameManual {
		t.Fatalf("branch name = (%q, manual=%v), want (main-thread (branch), true)",
			br.State.Name, br.State.NameManual)
	}
	if got := session.VisibleTurnCount(br.State.Messages); got != 2 {
		t.Fatalf("branch turns = %d, want 2", got)
	}

	if err := setSessionNameForHandle(h, "risky-idea"); err != nil {
		t.Fatalf("setSessionNameForHandle: %v", err)
	}
	reloadedBranch, err := session.Load(root, br.State.ID)
	if err != nil {
		t.Fatalf("reload branch: %v", err)
	}
	if reloadedBranch.State.Name != "risky-idea" || !reloadedBranch.State.NameManual {
		t.Fatalf("reloaded branch = (%q, manual=%v), want (risky-idea, true)",
			reloadedBranch.State.Name, reloadedBranch.State.NameManual)
	}

	reloadedSrc, err := session.Load(root, src.State.ID)
	if err != nil {
		t.Fatalf("reload src: %v", err)
	}
	if reloadedSrc.State.Name != "main-thread" {
		t.Fatalf("source name mutated = %q, want main-thread", reloadedSrc.State.Name)
	}
	if got := session.VisibleTurnCount(reloadedSrc.State.Messages); got != 2 {
		t.Fatalf("source turns = %d, want 2", got)
	}
}
