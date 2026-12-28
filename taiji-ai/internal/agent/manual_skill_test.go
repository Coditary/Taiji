package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/events"
	"github.com/coditary/taiji/internal/hooks"
	"github.com/coditary/taiji/internal/permissions"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/skills"
	"github.com/coditary/taiji/internal/tools"
	"github.com/coditary/taiji/internal/tools/builtin"
)

func TestRunManualSkillRespectsPolicyAndEmitsManualFlag(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hallo", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`---
name: hallo
description: Greeting playbook.
---

Always say servus.`), 0o644); err != nil {
		t.Fatal(err)
	}

	loader := skills.NewLoaderWithScopes([]string{dir}, []string{skills.ScopeProject})
	reg := tools.NewRegistry()
	builtin.EnableSkillOrchestration(reg, loader)
	// Simulate production permission gate with default Ask (and even a deny rule for model-triggered invoke_skill).
	permissions.Bind(reg, []permissions.Rule{{Action: skills.InvokeSkillToolName, Resource: "hallo", Effect: permissions.Deny}})

	var seenPromptBefore, seenContextBefore, seenToolBefore bool
	hooks.RegisterPlugin("skillTestPrompt", func(ctx context.Context, input hooks.ShellInput) (hooks.Result, error) {
		seenPromptBefore = true
		return hooks.Result{}, nil
	})
	hooks.RegisterPlugin("skillTestCtx", func(ctx context.Context, input hooks.ShellInput) (hooks.Result, error) {
		seenContextBefore = true
		return hooks.Result{}, nil
	})
	hooks.RegisterPlugin("skillTestTool", func(ctx context.Context, input hooks.ShellInput) (hooks.Result, error) {
		seenToolBefore = true
		return hooks.Result{}, nil
	})
	hr := hooks.NewRunner([]hooks.Entry{
		{ID: "pb", Event: hooks.EventPromptBefore, Actions: []hooks.ActionSpec{{Plugin: "skillTestPrompt"}}},
		{ID: "cb", Event: hooks.EventContextBefore, Actions: []hooks.ActionSpec{{Plugin: "skillTestCtx"}}},
		{ID: "tb", Event: hooks.EventToolBefore, Actions: []hooks.ActionSpec{{Plugin: "skillTestTool"}}},
	})

	seq := &sequenceProvider{
		id:        "seq",
		responses: []provider.CompletionResponse{{Content: "Servus!"}},
	}
	providers := provider.NewStaticRegistry("seq", map[string]provider.Provider{"seq": seq})

	var gotManualObs bool
	var gotManualErr bool
	res, err := Run(context.Background(), RunRequest{
		Goal:         "greet me",
		ManualSkills: []string{"hallo"},
		Providers:    providers,
		Tools:        reg,
		Skills:       loader,
		Hooks:        hr,
		Config:       &taijicfg.Config{},
		EventHandler: func(ev events.Event) {
			if ev.Type == events.TypeObservation && ev.IsSkill && ev.SkillName == "hallo" {
				if strings.HasPrefix(strings.ToLower(ev.Text), "error:") {
					gotManualErr = true
				}
				if manual, ok := ev.Data["manual"].(bool); ok && manual {
					gotManualObs = true
				}
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !seenPromptBefore || !seenContextBefore || !seenToolBefore {
		t.Fatalf("expected all hooks to run: prompt=%v ctx=%v tool=%v", seenPromptBefore, seenContextBefore, seenToolBefore)
	}
	if gotManualErr || !gotManualObs {
		t.Fatalf("expected explicit /skills hallo to load as direct user consent (err=%v manual=%v)", gotManualErr, gotManualObs)
	}
	if !strings.Contains(res.Answer, "Servus") {
		t.Fatalf("unexpected answer: %q", res.Answer)
	}

	// Disabled skill in session must be blocked AND abort the turn without burning an LLM call.
	sess := &session.Session{State: session.State{ID: "s-deny"}}
	sess.SetSkillDisabled("hallo", true)
	var gotDenied bool
	seq2 := &sequenceProvider{
		id:        "seq",
		responses: []provider.CompletionResponse{{Content: "Should never run."}},
	}
	providers2 := provider.NewStaticRegistry("seq", map[string]provider.Provider{"seq": seq2})
	_, err = Run(context.Background(), RunRequest{
		Goal:         "greet me",
		ManualSkills: []string{"hallo"},
		Session:      sess,
		Providers:    providers2,
		Tools:        reg,
		Skills:       loader,
		Config:       &taijicfg.Config{},
		EventHandler: func(ev events.Event) {
			if ev.Type == events.TypeObservation && ev.IsSkill && strings.HasPrefix(strings.ToLower(ev.Text), "error:") {
				gotDenied = true
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !gotDenied {
		t.Fatal("expected disabled manual skill to emit error observation")
	}
	if seq2.calls != 0 {
		t.Fatalf("expected turn to abort without LLM call when manual skill fails, got %d calls", seq2.calls)
	}

	// Unknown manual skill must also abort the turn without calling the LLM.
	var gotMissing bool
	seq3 := &sequenceProvider{
		id:        "seq",
		responses: []provider.CompletionResponse{{Content: "Should never run."}},
	}
	providers3 := provider.NewStaticRegistry("seq", map[string]provider.Provider{"seq": seq3})
	_, err = Run(context.Background(), RunRequest{
		Goal:         "greet me",
		ManualSkills: []string{"missing-skill"},
		Providers:    providers3,
		Tools:        reg,
		Skills:       loader,
		Config:       &taijicfg.Config{},
		EventHandler: func(ev events.Event) {
			if ev.Type == events.TypeObservation && ev.IsSkill && strings.HasPrefix(strings.ToLower(ev.Text), "error:") {
				gotMissing = true
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !gotMissing {
		t.Fatal("expected unknown manual skill to emit error observation")
	}
	if seq3.calls != 0 {
		t.Fatalf("expected turn to abort without LLM call on unknown manual skill, got %d calls", seq3.calls)
	}
}
