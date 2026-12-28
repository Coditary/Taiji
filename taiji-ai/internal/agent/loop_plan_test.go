package agent

import (
	"context"
	"strings"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/tools"
	"github.com/coditary/taiji/internal/tools/builtin"
)

func TestRunPlanPassFullChainOfThought(t *testing.T) {
	seq := &sequenceProvider{
		id: "seq",
		responses: []provider.CompletionResponse{
			{Content: "Internal plan: step A, step B."},
			{Content: "Shipped answer."},
		},
	}
	providers := provider.NewStaticRegistry("seq", map[string]provider.Provider{"seq": seq})
	cfg := &taijicfg.Config{Agent: taijicfg.AgentConfig{ChainOfThought: taijicfg.ChainOfThoughtFull}}

	result, err := Run(context.Background(), RunRequest{
		Goal:      "How would you implement a distributed cache?",
		Providers: providers,
		Tools:     tools.NewRegistry(),
		Config:    cfg,
		SubRun:    SubRunConfig{SkipTurnRouter: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if seq.calls < 2 {
		t.Fatalf("expected plan pass + answer, calls=%d", seq.calls)
	}
	if !strings.Contains(result.Answer, "Shipped answer") {
		t.Fatalf("answer=%q", result.Answer)
	}
}

func TestRunInteractionModePlan(t *testing.T) {
	seq := &sequenceProvider{
		id:        "seq",
		responses: []provider.CompletionResponse{{Content: "Plan only: step 1, step 2."}},
	}
	providers := provider.NewStaticRegistry("seq", map[string]provider.Provider{"seq": seq})
	s := &session.Session{State: session.State{Settings: session.Settings{InteractionMode: "plan"}}}

	result, err := Run(context.Background(), RunRequest{
		Goal:      "refactor the module",
		Providers: providers,
		Tools:     tools.NewRegistry(),
		Config:    &taijicfg.Config{},
		Session:   s,
		SubRun:    SubRunConfig{SkipTurnRouter: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Answer, "Plan only") {
		t.Fatalf("answer=%q", result.Answer)
	}
}

type capturingPlanProvider struct {
	id       string
	response provider.CompletionResponse
	last     provider.CompletionRequest
	calls    int
}

func (p *capturingPlanProvider) ID() string   { return p.id }
func (p *capturingPlanProvider) Type() string { return "capture" }
func (p *capturingPlanProvider) Complete(ctx context.Context, req provider.CompletionRequest) (*provider.CompletionResponse, error) {
	p.calls++
	p.last = req
	resp := p.response
	return &resp, nil
}

func TestRunPlanCommandExploresAndDraftsReviewablePlan(t *testing.T) {
	cap := &capturingPlanProvider{
		id:       "seq",
		response: provider.CompletionResponse{Content: "Reviewable plan: inspect auth, then add oauth."},
	}
	providers := provider.NewStaticRegistry("seq", map[string]provider.Provider{"seq": cap})
	reg := tools.NewRegistry()
	reg.Register(builtin.Grep{})
	reg.Register(builtin.ReadFile{})
	reg.Register(builtin.WriteFile{})
	reg.Register(builtin.SwitchAgentMode{})
	s := &session.Session{
		Dir: t.TempDir(),
		State: session.State{
			ID:       "plan-cmd",
			Settings: session.Settings{InteractionMode: "agent"},
		},
	}

	result, err := Run(context.Background(), RunRequest{
		Goal:        "/plan add oauth login",
		DisplayGoal: "/plan add oauth login",
		Providers:   providers,
		Tools:       reg,
		Config:      &taijicfg.Config{},
		Session:     s,
		SubRun:      SubRunConfig{SkipTurnRouter: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if s.State.Settings.InteractionMode != "plan" {
		t.Fatalf("mode=%q", s.State.Settings.InteractionMode)
	}
	if !strings.Contains(result.Answer, "Reviewable plan") {
		t.Fatalf("answer=%q", result.Answer)
	}
	joined := ""
	for _, msg := range cap.last.Messages {
		joined += msg.Content + "\n"
	}
	if !strings.Contains(joined, "add oauth login") {
		t.Fatalf("plan prompt missing task:\n%s", joined)
	}
	if !strings.Contains(strings.ToLower(joined), "explore") {
		t.Fatalf("plan prompt missing explore instruction:\n%s", joined)
	}
	got := map[string]bool{}
	for _, tool := range cap.last.Tools {
		got[tool.Name] = true
	}
	if !got["grep"] || !got["read_file"] {
		t.Fatalf("plan run missing exploration tools: %#v", cap.last.Tools)
	}
	if got["write_file"] {
		t.Fatalf("plan run must not expose write_file: %#v", cap.last.Tools)
	}
}

func TestRunPlanCommandKeepsADifferentTaskAndBlocksEdits(t *testing.T) {
	cap := &capturingPlanProvider{
		id:       "seq",
		response: provider.CompletionResponse{Content: "Plan for billing retry."},
	}
	providers := provider.NewStaticRegistry("seq", map[string]provider.Provider{"seq": cap})
	reg := tools.NewRegistry()
	reg.Register(builtin.ListDir{})
	reg.Register(builtin.EditFile{})
	reg.Register(builtin.AskUser{})
	s := &session.Session{
		Dir:   t.TempDir(),
		State: session.State{ID: "plan-cmd-2"},
	}

	_, err := Run(context.Background(), RunRequest{
		Goal:      "/plan retry failed invoices",
		Providers: providers,
		Tools:     reg,
		Config:    &taijicfg.Config{},
		Session:   s,
		SubRun:    SubRunConfig{SkipTurnRouter: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	joined := ""
	for _, msg := range cap.last.Messages {
		joined += msg.Content + "\n"
	}
	if !strings.Contains(joined, "retry failed invoices") {
		t.Fatalf("plan prompt missing second task:\n%s", joined)
	}
	got := map[string]bool{}
	for _, tool := range cap.last.Tools {
		got[tool.Name] = true
	}
	if !got["list_dir"] || !got["ask_user"] {
		t.Fatalf("plan run missing clarify/explore tools: %#v", cap.last.Tools)
	}
	if got["edit_file"] {
		t.Fatalf("plan run must not expose edit_file: %#v", cap.last.Tools)
	}
}
