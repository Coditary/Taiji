package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/tools"
)

type fixedReplyProvider struct {
	id    string
	reply string
}

func (f *fixedReplyProvider) ID() string   { return f.id }
func (f *fixedReplyProvider) Type() string { return "mock" }
func (f *fixedReplyProvider) Complete(_ context.Context, _ provider.CompletionRequest) (*provider.CompletionResponse, error) {
	return &provider.CompletionResponse{
		Content: f.reply,
		Usage:   provider.Usage{InputTokens: 12, OutputTokens: 6, LatencyMs: 120, TokensPerSec: 50},
	}, nil
}

func TestBuildLLMContextDropsPunctuationOnlyInterruptedAssistantTurn(t *testing.T) {
	in := []provider.Message{
		{Role: provider.RoleUser, Content: "hello"},
		{Role: provider.RoleAssistant, Content: "hi there"},
		{Role: provider.RoleUser, Content: "try again"},
		{Role: provider.RoleAssistant, Content: "**", Interrupted: true},
		{Role: provider.RoleUser, Content: "real partial"},
		{Role: provider.RoleAssistant, Content: "Here is the start of", Interrupted: true},
	}

	got := BuildLLMContext(in)
	if len(got) != 4 {
		t.Fatalf("len=%d want=4 got=%+v", len(got), got)
	}
	if got[0].Content != "hello" || got[1].Content != "hi there" {
		t.Fatalf("first turn changed: %+v", got[:2])
	}
	if got[2].Content != "real partial" || !strings.HasSuffix(got[3].Content, "[Interrupted by user]") {
		t.Fatalf("partial turn unexpected: %+v", got[2:])
	}
}

func TestAgentRunPreservesHiddenUIHistoryAndPersistsMessageMetadata(t *testing.T) {
	dir := t.TempDir()
	sess, err := session.New(dir, "persist-meta", "mock", "chat")
	if err != nil {
		t.Fatalf("session.New: %v", err)
	}
	sess.State.Messages = []provider.Message{
		{Role: provider.RoleUser, Content: "canceled turn", HiddenFromLLM: true, Interrupted: true},
		{Role: provider.RoleUser, Content: "cut off"},
		{Role: provider.RoleAssistant, Content: "partial answer", Interrupted: true},
	}

	reg := provider.NewStaticRegistry("mock", map[string]provider.Provider{
		"mock": &fixedReplyProvider{id: "mock", reply: "fresh reply"},
	})

	res, err := Run(context.Background(), RunRequest{
		Goal:       "next question",
		DisplayGoal: "next question",
		Think:      "medium",
		ProviderID: "mock",
		Session:    sess,
		Providers:  reg,
		Tools:      tools.NewRegistry(),
		WorkDir:    dir,
		SubRun:     SubRunConfig{SkipTurnRouter: true, SkipHooks: true, SkipMemoryPasses: true},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res == nil || res.Answer != "fresh reply" {
		t.Fatalf("unexpected result: %+v", res)
	}

	reloaded, err := session.Load(dir, "persist-meta")
	if err != nil {
		t.Fatalf("session.Load: %v", err)
	}
	if len(reloaded.State.Messages) != 5 {
		t.Fatalf("expected 5 messages (hidden + partial + new turn), got %d: %+v", len(reloaded.State.Messages), reloaded.State.Messages)
	}
	if !reloaded.State.Messages[0].HiddenFromLLM || !reloaded.State.Messages[0].Interrupted {
		t.Fatalf("hidden canceled turn was wiped or altered: %+v", reloaded.State.Messages[0])
	}
	if strings.Contains(reloaded.State.Messages[2].Content, "[Interrupted by user]") {
		t.Fatalf("LLM marker leaked into persisted UI history: %+v", reloaded.State.Messages[2])
	}
	newUser := reloaded.State.Messages[3]
	newAsst := reloaded.State.Messages[4]
	if newUser.Timestamp.IsZero() {
		t.Fatalf("expected persisted user timestamp, got zero: %+v", newUser)
	}
	if newAsst.Timestamp.IsZero() || newAsst.Provider != "mock" || newAsst.ThinkingLevel != "medium" {
		t.Fatalf("expected persisted assistant metadata, got: %+v", newAsst)
	}
	if newAsst.Metrics == nil || newAsst.Metrics.OutputTokens != 6 || newAsst.Metrics.Steps != 1 {
		t.Fatalf("expected persisted assistant metrics, got: %+v", newAsst.Metrics)
	}
}
