package session

import "testing"

func TestEachAgentKeepsItsOwnState(t *testing.T) {
	s := Settings{TemplateID: "laya", CouncilActors: []string{"taiji"}}
	if err := s.SetAgentStateValue("laya", "mood", "calm"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAgentStateValue("taiji", "place", "harbor"); err != nil {
		t.Fatal(err)
	}

	if got := s.AgentStates["laya"]["mood"]; got != "calm" {
		t.Fatalf("laya mood = %q", got)
	}
	if got := s.AgentStates["taiji"]["place"]; got != "harbor" {
		t.Fatalf("taiji place = %q", got)
	}
	if _, shared := s.AgentStates["laya"]["place"]; shared {
		t.Fatalf("laya state = %#v", s.AgentStates["laya"])
	}
	if s.ActorState["mood"] != "calm" || s.ActorState["place"] != "" {
		t.Fatalf("active state = %#v", s.ActorState)
	}
	const want = "laya · mood: calm\ntaiji · place: harbor"
	if got := FormatAgentStates(s); got != want {
		t.Fatalf("summary = %q", got)
	}
}

func TestChatWithoutATemplateGetsAgentOne(t *testing.T) {
	var s Settings
	s.EnsureAgents()
	if s.PrimaryAgentID != "Taiji" {
		t.Fatalf("id = %q", s.PrimaryAgentID)
	}
	if err := s.SetAgentStateValue("", "mood", "calm"); err != nil {
		t.Fatal(err)
	}
	if s.AgentStates["Taiji"]["mood"] != "calm" {
		t.Fatalf("state = %#v", s.AgentStates)
	}
	s.EnsureAgents()
	if s.PrimaryAgentID != "Taiji" {
		t.Fatalf("id changed to %q", s.PrimaryAgentID)
	}
}

func TestStoredPlaceholderIDBecomesTaiji(t *testing.T) {
	s := Settings{
		PrimaryAgentID: "agent-1",
		AgentStates:    map[string]map[string]string{"agent-1": {"status": "Aufgabe t2 in Arbeit"}},
	}
	s.EnsureAgents()
	if s.PrimaryAgentID != "Taiji" {
		t.Fatalf("id = %q", s.PrimaryAgentID)
	}
	if s.AgentStates["Taiji"]["status"] != "Aufgabe t2 in Arbeit" {
		t.Fatalf("state = %#v", s.AgentStates)
	}
	if _, leftover := s.AgentStates["agent-1"]; leftover {
		t.Fatalf("placeholder state left behind: %#v", s.AgentStates)
	}
	if got := FormatAgentStates(s); got != "Taiji · status: Aufgabe t2 in Arbeit" {
		t.Fatalf("summary = %q", got)
	}
}

func TestLegacyActorStateStaysWithThePrimaryAgent(t *testing.T) {
	s := Settings{TemplateID: "laya", ActorState: map[string]string{"mood": "ok"}}
	s.EnsureAgents()
	if s.AgentStates["laya"]["mood"] != "ok" {
		t.Fatalf("state = %#v", s.AgentStates)
	}
	if got := FormatAgentStates(s); got != "laya · mood: ok" {
		t.Fatalf("summary = %q", got)
	}
}

func TestEverySessionAgentIsListedWithItsID(t *testing.T) {
	s := Settings{TemplateID: "laya", CouncilActors: []string{"taiji", "laya"}}
	if got := FormatAgentStates(s); got != "laya\ntaiji" {
		t.Fatalf("summary = %q", got)
	}
}

func TestClosedAgentFileRejectsKeysThatAreNotDefined(t *testing.T) {
	s := Settings{
		TemplateID:  "laya",
		AgentStates: map[string]map[string]string{"laya": {"location": "tavern"}},
		AgentPolicies: map[string]AgentStatePolicy{
			"laya": {Keys: []string{"location"}, Dynamic: false},
		},
	}
	if err := s.SetAgentStateValue("laya", "mood", "calm"); err == nil {
		t.Fatal("expected undefined key to be rejected")
	}
	if _, ok := s.AgentStates["laya"]["mood"]; ok {
		t.Fatalf("state = %#v", s.AgentStates["laya"])
	}
	if err := s.SetAgentStateValue("laya", "location", "harbor"); err != nil {
		t.Fatal(err)
	}
	if s.AgentStates["laya"]["location"] != "harbor" {
		t.Fatalf("location = %#v", s.AgentStates["laya"])
	}
}

func TestDynamicAgentKeepsDefinedStateAndAddsNewKeys(t *testing.T) {
	s := Settings{
		TemplateID:  "laya",
		AgentStates: map[string]map[string]string{"laya": {"location": "tavern"}},
		AgentPolicies: map[string]AgentStatePolicy{
			"laya": {Keys: []string{"location"}, Dynamic: true},
		},
	}
	if err := s.SetAgentStateValue("", "mood", "calm"); err != nil {
		t.Fatal(err)
	}
	if s.AgentStates["laya"]["location"] != "tavern" || s.AgentStates["laya"]["mood"] != "calm" {
		t.Fatalf("state = %#v", s.AgentStates["laya"])
	}
	if err := s.SetAgentStateValue("", "mood", "tense"); err != nil {
		t.Fatal(err)
	}
	if s.AgentStates["laya"]["mood"] != "tense" || s.AgentStates["laya"]["location"] != "tavern" {
		t.Fatalf("state = %#v", s.AgentStates["laya"])
	}
}

func TestCopySettingsClonesAgentStates(t *testing.T) {
	src := Settings{AgentStates: map[string]map[string]string{"laya": {"mood": "ok"}}}
	dst := CopySettings(src)
	src.AgentStates["laya"]["mood"] = "bad"
	if dst.AgentStates["laya"]["mood"] != "ok" {
		t.Fatalf("copied state = %#v", dst.AgentStates)
	}
}
