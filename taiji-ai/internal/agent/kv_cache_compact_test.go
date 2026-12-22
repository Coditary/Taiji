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

type kvRecordingProvider struct {
	id        string
	responses []provider.CompletionResponse
	requests  []provider.CompletionRequest
}

func (p *kvRecordingProvider) ID() string   { return p.id }
func (p *kvRecordingProvider) Type() string { return "dummy" }
func (p *kvRecordingProvider) Complete(_ context.Context, req provider.CompletionRequest) (*provider.CompletionResponse, error) {
	p.requests = append(p.requests, req)
	idx := len(p.requests) - 1
	if idx >= len(p.responses) {
		return &provider.CompletionResponse{Content: "done"}, nil
	}
	r := p.responses[idx]
	return &r, nil
}

func TestStaticSystemPrefixPreservedAcrossSteps(t *testing.T) {
	dir := t.TempDir()
	builtin.SetWorkspaceRootsForTest(dir, dir)
	t.Cleanup(func() { builtin.SetWorkspaceRootsForTest(".", "") })
	sess, err := session.New(dir, "kv-static", "rec", "chat")
	if err != nil {
		t.Fatal(err)
	}
	// Seed a todo item that changes/exists during the run.
	_, err = (builtin.TodoPlanTool{}).Run(builtin.WithToolSessionID(context.Background(), sess.State.ID), map[string]any{
		"action": "set",
		"items":  []any{map[string]any{"id": "1", "task": "step one", "status": "in_progress"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	reg := tools.NewRegistry()
	builtin.Register(reg)

	rec := &kvRecordingProvider{
		id: "rec",
		responses: []provider.CompletionResponse{
			{ToolCalls: []provider.ToolCall{{ID: "c1", Name: "shell", Args: `{"command":"echo step1"}`}}},
			{ToolCalls: []provider.ToolCall{{ID: "c2", Name: "shell", Args: `{"command":"echo step2"}`}}},
			{Content: "All steps completed."},
		},
	}
	providers := provider.NewStaticRegistry("rec", map[string]provider.Provider{"rec": rec})
	cfg := &taijicfg.Config{
		Root: dir,
		Agent: taijicfg.AgentConfig{
			MaxSteps:     6,
			ModelProfile: string(taijicfg.ModelProfileLocal16GB),
		},
	}

	_, err = Run(context.Background(), RunRequest{
		Goal:      "Run two quick checks",
		Providers: providers,
		Tools:     reg,
		Session:   sess,
		Config:    cfg,
		WorkDir:   dir,
	})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if len(rec.requests) < 3 {
		t.Fatalf("expected 3 completion requests, got %d", len(rec.requests))
	}
	baseSys := rec.requests[0].Messages[0].Content
	for i, r := range rec.requests {
		if r.Messages[0].Content != baseSys {
			t.Fatalf("KV-cache busted at request %d: messages[0] changed!", i)
		}
		if strings.Contains(r.Messages[0].Content, "Session todo plan") {
			t.Fatalf("dynamic todo reminder leaked into static messages[0]: %q", r.Messages[0].Content)
		}
	}
}

func TestSmartCompactionPrunesStaleToolOutputsAndRespectsProfileBudget(t *testing.T) {
	local := taijicfg.ModelProfileForTier(taijicfg.ModelProfileLocal16GB)
	frontier := taijicfg.ModelProfileForTier(taijicfg.ModelProfileFrontierChat)

	bigLog := strings.Repeat("FAIL TestOld: verbose stack trace line\n", 1800) // ~70KB (~18k tokens)
	msgs := []provider.Message{
		{Role: provider.RoleSystem, Content: "static system prompt"},
		{Role: provider.RoleUser, Content: "Fix the failing auth test"},
		{Role: provider.RoleAssistant, Content: "I will run tests first.", ToolCalls: []provider.ToolCall{{ID: "t1", Name: "verify", Args: `{"path":"."}`}}},
		{Role: provider.RoleTool, Name: "verify", ToolCallID: "t1", Content: bigLog},
		{Role: provider.RoleAssistant, Content: "Now editing auth.go to fix token expiry.", ToolCalls: []provider.ToolCall{{ID: "t2", Name: "edit_file", Args: `{"path":"auth.go","old_text":"a","new_text":"b"}`}}},
		{Role: provider.RoleTool, Name: "edit_file", ToolCallID: "t2", Content: "edited auth.go (1 edit(s))"},
		{Role: provider.RoleAssistant, Content: "Re-running verify.", ToolCalls: []provider.ToolCall{{ID: "t3", Name: "verify", Args: `{"path":"."}`}}},
		{Role: provider.RoleTool, Name: "verify", ToolCallID: "t3", Content: "PASS (go vet + go test)"},
	}

	// Local 16GB budget (~16k tokens) should trigger smart compaction and prune the old verify log
	// while keeping system prompt and decision history intact.
	compactedLocal, didCompactLocal := compactMessagesForBudget(msgs, 3, local)
	if !didCompactLocal {
		t.Fatalf("expected local_16gb to compact ~18k token history")
	}
	if compactedLocal[0].Content != "static system prompt" {
		t.Fatalf("compaction must never mutate static system prompt")
	}
	if strings.Contains(compactedLocal[3].Content, "verbose stack trace") {
		t.Fatalf("expected superseded verify log to be pruned, got len=%d", len(compactedLocal[3].Content))
	}
	if compactedLocal[4].Content != "Now editing auth.go to fix token expiry." {
		t.Fatalf("decision history should remain intact")
	}

	// Frontier budget (~100k tokens) should NOT trigger budget compaction for ~18k tokens.
	_, didCompactFrontier := compactMessagesForBudget(msgs, 3, frontier)
	if didCompactFrontier {
		t.Fatalf("frontier profile (~100k budget) should not compact an 18k token history")
	}
}
