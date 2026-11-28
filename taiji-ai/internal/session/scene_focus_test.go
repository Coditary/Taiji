package session

import (
	"strings"
	"testing"
)

func TestGoalImpliesSceneChange(t *testing.T) {
	if !GoalImpliesSceneChange("ich streife durch die Wälder") {
		t.Fatal("expected movement")
	}
	if GoalImpliesSceneChange("Wie heißt du?") {
		t.Fatal("expected no movement")
	}
}

func TestBuildTurnSceneReminderStoryMention(t *testing.T) {
	root := t.TempDir()
	rem := BuildTurnSceneReminder(root, "@story Es geht weiter", Settings{Presentation: "narrative"})
	if rem == "" || !strings.Contains(rem, "Spielleiter") {
		t.Fatalf("reminder = %q", rem)
	}
}

func TestTurnReminderTellsADynamicAgentItMayAddStateKeys(t *testing.T) {
	settings := Settings{
		TemplateID:   "laya",
		Presentation: "narrative",
		ActorState:   map[string]string{"location": "tavern"},
		AgentPolicies: map[string]AgentStatePolicy{
			"laya": {Keys: []string{"location"}, Dynamic: true},
		},
	}
	rem := BuildTurnSceneReminder("", "bleib hier", settings)
	if !strings.Contains(rem, "location") || !strings.Contains(rem, "neue") {
		t.Fatalf("reminder = %q", rem)
	}
}

func TestTurnReminderKeepsAClosedAgentOnItsDefinedKeys(t *testing.T) {
	settings := Settings{
		TemplateID:   "keeper",
		Presentation: "narrative",
		ActorState:   map[string]string{"location": "gate"},
		AgentPolicies: map[string]AgentStatePolicy{
			"keeper": {Keys: []string{"location"}, Dynamic: false},
		},
	}
	rem := BuildTurnSceneReminder("", "bleib hier", settings)
	if !strings.Contains(rem, "location") || !strings.Contains(rem, "keine neuen") {
		t.Fatalf("reminder = %q", rem)
	}
}
