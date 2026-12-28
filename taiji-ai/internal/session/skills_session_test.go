package session

import "testing"

func TestSessionSkillPinAndDisableScopedPerSession(t *testing.T) {
	s1 := &Session{State: State{ID: "sess-1"}}
	s2 := &Session{State: State{ID: "sess-2"}}

	if !s1.SetSkillPinned("hallo", true) {
		t.Fatal("expected pin change")
	}
	if s1.SetSkillPinned("hallo", true) {
		t.Fatal("expected idempotent pin")
	}
	if !s1.IsSkillPinned("hallo") {
		t.Fatal("expected hallo pinned in sess-1")
	}
	if s2.IsSkillPinned("hallo") {
		t.Fatal("expected hallo NOT pinned in sess-2")
	}

	if !s1.SetSkillDisabled("go-audit", true) {
		t.Fatal("expected disable change")
	}
	if !s1.IsSkillDisabled("go-audit") {
		t.Fatal("expected go-audit disabled in sess-1")
	}
	if s2.IsSkillDisabled("go-audit") {
		t.Fatal("expected go-audit NOT disabled in sess-2")
	}

	rt1 := s1.AgentRuntimeForRun(nil)
	if rt1.SkillAllowed("go-audit") {
		t.Fatal("expected go-audit denied in sess-1 runtime")
	}
	if len(rt1.SkillsPinned) != 1 || rt1.SkillsPinned[0] != "hallo" {
		t.Fatalf("expected pinned=[hallo], got %+v", rt1.SkillsPinned)
	}

	copied := CopySettings(s1.State.Settings)
	copied.SkillsPinned[0] = "mutated"
	if s1.State.Settings.SkillsPinned[0] != "hallo" {
		t.Fatal("CopySettings did not clone SkillsPinned")
	}
}
