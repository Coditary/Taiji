package agent

import (
	"context"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/tools"
)

type stubNamedTool struct{ name string }

func (s stubNamedTool) Name() string                                             { return s.name }
func (s stubNamedTool) Description() string                                      { return "desc" }
func (s stubNamedTool) Parameters() map[string]any                               { return map[string]any{"type": "object"} }
func (s stubNamedTool) Run(_ context.Context, _ map[string]any) (string, error)  { return "", nil }

func TestEstimateSubAgentContextUsageExcludesRootAppendicesAndFiltersTools(t *testing.T) {
	reg := tools.NewRegistry()
	reg.Register(stubNamedTool{name: "read_file"})
	reg.Register(stubNamedTool{name: "grep"})
	reg.Register(stubNamedTool{name: "shell"})
	reg.Register(stubNamedTool{name: "delegate_task"})

	sub := session.SubAgent{
		ID:           "Researcher:1",
		Persona:      "Researcher",
		ToolsAllow:   []string{"read_file", "delegate_task"},
		SystemPrompt: "Research carefully.",
		Messages: []provider.Message{
			{Role: provider.RoleUser, Content: "search logs"},
			{Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{{ID: "1", Name: "read_file", Args: `{"path":"a.go"}`}}},
			{Role: provider.RoleTool, ToolCallID: "1", Content: "package main\nfunc main() {}"},
		},
	}

	br := EstimateSubAgentContextUsage(RunRequest{
		Config: &taijicfg.Config{},
		Tools:  reg,
	}, sub)

	if br.RulesTokens != 0 || br.RAGTokens != 0 || br.MemoryTokens != 0 ||
		br.RouterTokens != 0 || br.DecisionsTokens != 0 || br.SkillsTokens != 0 {
		t.Fatalf("expected no root prompt appendices in subagent breakdown, got %+v", br)
	}
	if br.BuiltinToolCount != 1 {
		t.Fatalf("expected only read_file (delegate_task excluded), got BuiltinToolCount=%d", br.BuiltinToolCount)
	}
	if br.ConversationTokens <= 0 || br.ToolOutputsTokens <= 0 || br.SystemTokens <= 0 {
		t.Fatalf("expected positive system/chat/tool_outputs tokens, got %+v", br)
	}
}
