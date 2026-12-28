package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/coditary/taiji/internal/runtime"
	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/skills"
)

func TestSkillsCatalogReloadAndSessionState(t *testing.T) {
	dir := t.TempDir()
	skillDir := filepath.Join(dir, "hallo")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "---\nname: hallo\ndescription: Greet user.\n---\n\nHello body.\n"
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	sess := &session.Session{State: session.State{ID: "sess-a"}}
	h := newTestRuntimeHandle(&runtime.Runtime{
		Skills: skills.NewLoaderWithScopes([]string{dir}, []string{skills.ScopeProject}),
	})
	h.session = sess

	if err := setSkillPinned(h, "hallo", true); err != nil {
		t.Fatal(err)
	}
	if err := setSkillDisabled(h, "hallo", true); err != nil {
		t.Fatal(err)
	}

	raw := buildSkillsCatalogJSON(h)
	var cat struct {
		LoadedCount   int `json:"loaded_count"`
		PinnedCount   int `json:"pinned_count"`
		DisabledCount int `json:"disabled_count"`
		Skills        []struct {
			Name     string `json:"name"`
			Scope    string `json:"scope"`
			Pinned   bool   `json:"pinned"`
			Disabled bool   `json:"disabled"`
		} `json:"skills"`
	}
	if err := json.Unmarshal([]byte(raw), &cat); err != nil {
		t.Fatalf("invalid json: %v (%s)", err, raw)
	}
	if cat.LoadedCount != 1 || cat.PinnedCount != 1 || cat.DisabledCount != 1 {
		t.Fatalf("unexpected counts: %+v", cat)
	}
	if len(cat.Skills) != 1 || cat.Skills[0].Name != "hallo" || cat.Skills[0].Scope != "project" || !cat.Skills[0].Pinned || !cat.Skills[0].Disabled {
		t.Fatalf("unexpected skill entry: %+v", cat.Skills)
	}

	snap := buildAgentSidebarSnapshot(h, "")
	if len(snap.SkillsPinned) != 1 || snap.SkillsPinned[0] != "hallo" {
		t.Fatalf("expected skills_pinned=[hallo], got %+v", snap.SkillsPinned)
	}
	if len(snap.SkillsDisabled) != 1 || snap.SkillsDisabled[0] != "hallo" {
		t.Fatalf("expected skills_disabled=[hallo], got %+v", snap.SkillsDisabled)
	}

	name, rest, ok := parseManualSkillCommand("/skills hallo please greet me")
	if !ok || name != "hallo" || rest != "please greet me" {
		t.Fatalf("unexpected parse: ok=%v name=%q rest=%q", ok, name, rest)
	}
	if _, _, ok := parseManualSkillCommand("/skills reload"); ok {
		t.Fatal("reserved reload should not parse as manual skill invocation")
	}
	if _, _, ok := parseManualSkillCommand("/skills list"); ok {
		t.Fatal("reserved list should not parse as manual skill invocation")
	}
}
