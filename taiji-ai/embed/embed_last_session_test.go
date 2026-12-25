package main

import (
	"testing"

	"github.com/coditary/taiji/internal/session"
)

func TestResolveStartupSessionRestoresLastOpenedAcrossProjects(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	startDir := t.TempDir()
	otherProj := t.TempDir()
	otherSess, err := session.New(otherProj, "Last Opened Chat", "", "goal")
	if err != nil {
		t.Fatalf("session.New: %v", err)
	}
	if err := otherSess.Save(); err != nil {
		t.Fatalf("otherSess.Save: %v", err)
	}
	if err := session.SaveLastSession(otherProj, otherSess.State.ID, false); err != nil {
		t.Fatalf("SaveLastSession: %v", err)
	}

	sess, resolvedRoot, resumed, err := resolveStartupSession(startDir, startDir, false)
	if err != nil {
		t.Fatalf("resolveStartupSession: %v", err)
	}
	if !resumed || sess == nil {
		t.Fatalf("expected startup to restore last opened session %s, got sess=%v resumed=%v", otherSess.State.ID, sess, resumed)
	}
	if sess.State.ID != otherSess.State.ID {
		t.Fatalf("restored session=%q, want %q", sess.State.ID, otherSess.State.ID)
	}
	if resolvedRoot != otherProj {
		t.Fatalf("restored root=%q, want %q", resolvedRoot, otherProj)
	}
}

func TestResolveStartupSessionIgnoresDeletedLastSession(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	startDir := t.TempDir()
	otherProj := t.TempDir()
	if err := session.SaveLastSession(otherProj, "does-not-exist", false); err != nil {
		t.Fatalf("SaveLastSession: %v", err)
	}

	sess, resolvedRoot, resumed, err := resolveStartupSession(startDir, startDir, false)
	if err != nil {
		t.Fatalf("resolveStartupSession: %v", err)
	}
	if sess != nil || resumed {
		t.Fatalf("expected missing last session to be ignored, got sess=%v resumed=%v", sess, resumed)
	}
	if resolvedRoot != startDir {
		t.Fatalf("resolvedRoot=%q, want %q", resolvedRoot, startDir)
	}
}
