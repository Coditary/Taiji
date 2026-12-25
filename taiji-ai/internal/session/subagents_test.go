package session

import (
	"testing"

	"github.com/coditary/taiji/internal/provider"
)

func TestAgentTranscriptMessagesPairsToolCalls(t *testing.T) {
	st := Settings{
		SubAgents: []SubAgent{
			{
				ID:      "Researcher:1",
				Persona: "Researcher",
				Messages: []provider.Message{
					{Role: provider.RoleUser, Content: "find bug"},
					{
						Role:    provider.RoleAssistant,
						Content: "",
						ToolCalls: []provider.ToolCall{
							{ID: "tc1", Name: "grep", Args: `{"query":"panic"}`},
						},
					},
					{Role: provider.RoleTool, ToolCallID: "tc1", Content: "main.go:12: panic"},
					{Role: provider.RoleAssistant, Content: "Found it in **main.go**."},
				},
			},
		},
	}

	got := AgentTranscriptMessages(st, nil, "Researcher:1")
	if len(got) != 3 {
		t.Fatalf("expected 3 messages (user, tool-calling assistant, final assistant), got %d: %+v", len(got), got)
	}
	if got[0].Role != "user" || got[0].Content != "find bug" {
		t.Fatalf("unexpected user message: %+v", got[0])
	}
	if got[1].Role != "assistant" || len(got[1].ToolCalls) != 1 {
		t.Fatalf("expected assistant message with 1 tool call, got %+v", got[1])
	}
	tc := got[1].ToolCalls[0]
	if tc.Name != "grep" || tc.Result != "main.go:12: panic" {
		t.Fatalf("expected paired tool result, got %+v", tc)
	}
	if got[2].Role != "assistant" || got[2].Content != "Found it in **main.go**." {
		t.Fatalf("unexpected final assistant message: %+v", got[2])
	}
}

func TestSubAgentCloneSlicesTranscriptButKeepsFullHistory(t *testing.T) {
	inherited := []provider.Message{
		{Role: provider.RoleUser, Content: "parent question 1"},
		{Role: provider.RoleAssistant, Content: "parent answer 1"},
	}
	st := Settings{}
	opened := st.OpenSubAgentWithOptions(SubAgentOpenOptions{
		Persona:       "Researcher",
		ParentID:      "Taiji",
		Persistent:    true,
		ExecutionMode: SubAgentModeAsync,
		ContextMode:   SubAgentContextClone,
		History:       inherited,
	})
	if opened.ContextMode != SubAgentContextClone {
		t.Fatalf("expected context_mode=clone, got %q", opened.ContextMode)
	}
	if opened.DisplayStartIndex != 2 {
		t.Fatalf("expected display_start_index=2, got %d", opened.DisplayStartIndex)
	}
	if !opened.IsInteractive() {
		t.Fatal("expected async subagent to be interactive")
	}

	full := append(append([]provider.Message(nil), inherited...),
		provider.Message{Role: provider.RoleUser, Content: "subagent task"},
		provider.Message{Role: provider.RoleAssistant, Content: "subagent result"},
	)
	st.KeepSubAgent(opened.ID, full)

	kept, ok := st.FindSubAgent(opened.ID)
	if !ok {
		t.Fatal("expected kept subagent")
	}
	// Backend LLM history MUST remain completely intact!
	if len(kept.Messages) != 4 {
		t.Fatalf("expected full 4 messages kept for LLM history, got %d", len(kept.Messages))
	}

	view := AgentTranscriptView(st, nil, opened.ID)
	if !view.Interactive {
		t.Fatal("expected view.Interactive=true for async subagent")
	}
	if view.ContextMode != SubAgentContextClone {
		t.Fatalf("expected view.ContextMode=clone, got %q", view.ContextMode)
	}
	if view.HiddenInheritedCount != 2 {
		t.Fatalf("expected HiddenInheritedCount=2, got %d", view.HiddenInheritedCount)
	}
	if len(view.Messages) != 2 {
		t.Fatalf("expected 2 visible messages after clone boundary, got %d: %+v", len(view.Messages), view.Messages)
	}
	if view.Messages[0].Content != "subagent task" || view.Messages[1].Content != "subagent result" {
		t.Fatalf("unexpected sliced messages: %+v", view.Messages)
	}

	// Clean subagent shows all its own messages with 0 hidden.
	clean := st.OpenSubAgentWithOptions(SubAgentOpenOptions{
		Persona:       "Worker",
		ParentID:      "Taiji",
		Persistent:    true,
		ExecutionMode: SubAgentModeSync,
		ContextMode:   SubAgentContextClean,
		History:       inherited,
	})
	if clean.IsInteractive() {
		t.Fatal("expected sync subagent to be read-only (non-interactive)")
	}
	st.KeepSubAgent(clean.ID, []provider.Message{
		{Role: provider.RoleUser, Content: "clean task"},
		{Role: provider.RoleAssistant, Content: "clean done"},
	})
	cleanView := AgentTranscriptView(st, nil, clean.ID)
	if cleanView.Interactive {
		t.Fatal("expected clean sync subagent view to be non-interactive")
	}
	if cleanView.HiddenInheritedCount != 0 || len(cleanView.Messages) != 2 {
		t.Fatalf("unexpected clean view: %+v", cleanView)
	}
}

func TestSubAgentModeInteractivityRules(t *testing.T) {
	syncPersistent := SubAgent{ID: "Sync:1", Persistent: true, ExecutionMode: SubAgentModeSync}
	if syncPersistent.IsInteractive() {
		t.Fatal("explicit sync subagent must be read-only even if persistent")
	}
	asyncAgent := SubAgent{ID: "Async:1", Persistent: false, ExecutionMode: SubAgentModeAsync}
	if !asyncAgent.IsInteractive() {
		t.Fatal("explicit async subagent must be interactive")
	}
	legacyPersistent := SubAgent{ID: "Legacy:1", Persistent: true}
	if !legacyPersistent.IsInteractive() {
		t.Fatal("legacy persistent subagent should remain interactive")
	}
	legacyTemp := SubAgent{ID: "Temp:1", Persistent: false}
	if legacyTemp.IsInteractive() {
		t.Fatal("legacy temporary subagent must be read-only")
	}
}

func TestAgentTodoScopeID(t *testing.T) {
	if got := AgentTodoScopeID("sess-1", ""); got != "sess-1" {
		t.Fatalf("empty agent = %q, want sess-1", got)
	}
	if got := AgentTodoScopeID("sess-1", "Taiji"); got != "sess-1__agent__Taiji" {
		t.Fatalf("named agent = %q", got)
	}
	a := AgentTodoScopeID("sess-1", "Researcher:1")
	b := AgentTodoScopeID("sess-1", "Researcher:2")
	if a == "sess-1" || a == b {
		t.Fatalf("expected distinct isolated keys, got a=%q b=%q", a, b)
	}
	if got := AgentTodoScopeID("sess-1", "a/b:c d"); got != "sess-1__agent__a_b_c_d" {
		t.Fatalf("sanitized key = %q", got)
	}
}

func TestSubAgentOpenPreservesToolsAllowModelAndSystemPrompt(t *testing.T) {
	st := Settings{}
	allow := []string{"read_file", "grep"}
	opened := st.OpenSubAgentWithOptions(SubAgentOpenOptions{
		Persona:       "Researcher",
		ParentID:      "Taiji",
		Persistent:    true,
		ExecutionMode: SubAgentModeAsync,
		ContextMode:   SubAgentContextClean,
		ToolsAllow:    allow,
		Model:         "qwen3-coder",
		SystemPrompt:  "You are a concise researcher.",
	})
	allow[0] = "mutated"
	kept, ok := st.FindSubAgent(opened.ID)
	if !ok {
		t.Fatal("expected subagent stored")
	}
	if len(kept.ToolsAllow) != 2 || kept.ToolsAllow[0] != "read_file" || kept.ToolsAllow[1] != "grep" {
		t.Fatalf("ToolsAllow = %#v", kept.ToolsAllow)
	}
	if kept.Model != "qwen3-coder" {
		t.Fatalf("Model = %q", kept.Model)
	}
	if kept.SystemPrompt != "You are a concise researcher." {
		t.Fatalf("SystemPrompt = %q", kept.SystemPrompt)
	}
	copied := CopySettings(st)
	copied.SubAgents[0].ToolsAllow[0] = "changed"
	if st.SubAgents[0].ToolsAllow[0] != "read_file" {
		t.Fatal("CopySettings must deep-copy SubAgent.ToolsAllow")
	}
}
