package main

import (
	"testing"

	"github.com/coditary/taiji/internal/session"
)

func TestSetSessionNameForHandleMarksManualAndPersists(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	root := t.TempDir()
	sess, err := session.New(root, "", "", "tui-chat")
	if err != nil {
		t.Fatalf("session.New: %v", err)
	}
	h := &runtimeHandle{session: sess}

	if err := setSessionNameForHandle(h, "  fix-oom  "); err != nil {
		t.Fatalf("setSessionNameForHandle: %v", err)
	}
	if got := h.session.State.Name; got != "fix-oom" {
		t.Fatalf("State.Name = %q, want %q", got, "fix-oom")
	}
	if !h.session.State.NameManual {
		t.Fatalf("expected NameManual = true")
	}
	if h.session.NeedsAutoName() {
		t.Fatalf("expected NeedsAutoName() = false after manual name")
	}

	reloaded, err := session.Load(root, sess.State.ID)
	if err != nil {
		t.Fatalf("session.Load: %v", err)
	}
	if reloaded.State.Name != "fix-oom" || !reloaded.State.NameManual {
		t.Fatalf("reloaded = (%q, manual=%v), want (fix-oom, manual=true)",
			reloaded.State.Name, reloaded.State.NameManual)
	}
}

func TestSetSessionNameForHandleRejectsEmptyOrNil(t *testing.T) {
	if err := setSessionNameForHandle(nil, "x"); err == nil {
		t.Fatalf("expected error for nil handle")
	}
	h := &runtimeHandle{}
	if err := setSessionNameForHandle(h, "x"); err == nil {
		t.Fatalf("expected error for nil session")
	}
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	sess, err := session.New(root, "", "", "tui-chat")
	if err != nil {
		t.Fatalf("session.New: %v", err)
	}
	h.session = sess
	if err := setSessionNameForHandle(h, "   "); err == nil {
		t.Fatalf("expected error for blank name")
	}
}
