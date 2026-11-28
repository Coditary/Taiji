package session

import (
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
)

func TestAgentRuntimeForRunSessionOverrides(t *testing.T) {
	cfg, err := taijicfg.LoadAt(t.TempDir(), taijicfg.LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	cfg.Agent.MaxSteps = 10
	cfg.Agent.ChainOfThought = taijicfg.ChainOfThoughtOff

	s := &Session{
		State: State{
			Provider: "local",
			Settings: Settings{
				MaxSteps:       intPtr(40),
				ChainOfThought: "full",
				Model:          "custom-model",
			},
		},
	}
	rt := s.AgentRuntimeForRun(cfg)
	if rt.MaxSteps != 40 {
		t.Fatalf("max_steps = %d", rt.MaxSteps)
	}
	if rt.ChainOfThought != taijicfg.ChainOfThoughtFull {
		t.Fatalf("cot = %q", rt.ChainOfThought)
	}
	if rt.Model != "custom-model" {
		t.Fatalf("model = %q", rt.Model)
	}
}

func TestBuiltinToolAllowed(t *testing.T) {
	rt := AgentRuntime{BuiltinToolsAllow: []string{"read_file"}, BuiltinToolsDeny: []string{"bash"}}
	if !rt.BuiltinToolAllowed("read_file") || rt.BuiltinToolAllowed("bash") || rt.BuiltinToolAllowed("write_file") {
		t.Fatalf("builtin allow/deny mismatch")
	}
	if !rt.BuiltinToolAllowed("delegate_task") {
		t.Fatal("a tool allow list must still offer delegate_task")
	}
	denied := AgentRuntime{BuiltinToolsDeny: []string{"delegate_task"}}
	if denied.BuiltinToolAllowed("delegate_task") {
		t.Fatal("an explicit deny must hide delegate_task")
	}
}

func TestSkillAllowed(t *testing.T) {
	rt := AgentRuntime{SkillsAllow: []string{"a"}, SkillsDeny: []string{"b"}}
	if !rt.SkillAllowed("a") || rt.SkillAllowed("b") || rt.SkillAllowed("c") {
		t.Fatalf("allowlist mismatch")
	}
}

func intPtr(v int) *int { return &v }
