package agent

import (
	"strings"
	"testing"

	"github.com/coditary/taiji/internal/provider"
)

func TestBuildLLMContextSkipsHiddenAndEmptyCanceledUserTurns(t *testing.T) {
	in := []provider.Message{
		{Role: provider.RoleUser, Content: "failed send", HiddenFromLLM: true},
		{Role: provider.RoleUser, Content: "hello"},
		{Role: provider.RoleAssistant, Content: "hi there"},
		{Role: provider.RoleUser, Content: "canceled before reply"},
		{Role: provider.RoleUser, Content: "second valid question"},
		{Role: provider.RoleAssistant, Content: "second answer"},
		{Role: provider.RoleUser, Content: "trailing unanswered canceled"},
	}

	got := BuildLLMContext(in)

	want := []struct {
		role    provider.Role
		content string
	}{
		{provider.RoleUser, "hello"},
		{provider.RoleAssistant, "hi there"},
		{provider.RoleUser, "second valid question"},
		{provider.RoleAssistant, "second answer"},
	}
	if len(got) != len(want) {
		t.Fatalf("len=%d want=%d got=%+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i].Role != want[i].role || got[i].Content != want[i].content {
			t.Fatalf("idx=%d got=(%s,%q) want=(%s,%q)", i, got[i].Role, got[i].Content, want[i].role, want[i].content)
		}
	}
}

func TestBuildLLMContextClosesDanglingToolCalls(t *testing.T) {
	in := []provider.Message{
		{Role: provider.RoleUser, Content: "run tools"},
		{
			Role: provider.RoleAssistant,
			ToolCalls: []provider.ToolCall{
				{ID: "tc-1", Name: "read_file", Args: `{"path":"a.go"}`},
				{ID: "tc-2", Name: "bash", Args: `{"cmd":"sleep 99"}`},
			},
		},
		{Role: provider.RoleTool, Name: "read_file", ToolCallID: "tc-1", Content: "ok"},
		// tc-2 has no tool result because user hit Stop mid-tool
	}

	got := BuildLLMContext(in)
	if len(got) != 4 {
		t.Fatalf("len=%d want=4 got=%+v", len(got), got)
	}
	if got[2].Role != provider.RoleTool || got[2].ToolCallID != "tc-1" || got[2].Content != "ok" {
		t.Fatalf("unexpected existing tool result: %+v", got[2])
	}
	if got[3].Role != provider.RoleTool || got[3].ToolCallID != "tc-2" || got[3].Name != "bash" {
		t.Fatalf("unexpected synthetic tool result: %+v", got[3])
	}
	if got[3].Content != "Canceled by user" || !got[3].IsError {
		t.Fatalf("synthetic tool result should mark cancel: %+v", got[3])
	}
}

func TestBuildLLMContextMarksInterruptedPartialAssistant(t *testing.T) {
	in := []provider.Message{
		{Role: provider.RoleUser, Content: "explain sourdough"},
		{Role: provider.RoleAssistant, Content: "Sourdough starts with flour and", Interrupted: true},
		{Role: provider.RoleUser, Content: "already marked"},
		{Role: provider.RoleAssistant, Content: "Partial text [Interrupted by user]", Interrupted: true},
	}

	got := BuildLLMContext(in)
	if len(got) != 4 {
		t.Fatalf("len=%d want=4 got=%+v", len(got), got)
	}
	if !strings.HasSuffix(got[1].Content, "[Interrupted by user]") {
		t.Fatalf("expected interrupted marker on partial text, got %q", got[1].Content)
	}
	if strings.Count(got[3].Content, "[Interrupted by user]") != 1 {
		t.Fatalf("must not duplicate interrupted marker, got %q", got[3].Content)
	}
}

func TestBuildLLMContextPreservesValidCompletedTurns(t *testing.T) {
	in := []provider.Message{
		{Role: provider.RoleUser, Content: "ping"},
		{Role: provider.RoleAssistant, Content: "pong"},
	}
	got := BuildLLMContext(in)
	if len(got) != 2 || got[0].Content != "ping" || got[1].Content != "pong" {
		t.Fatalf("unexpected result: %+v", got)
	}
}

func TestBuildLLMContextMergesCompactSummaryIntoNextUserTurn(t *testing.T) {
	in := []provider.Message{
		{Role: provider.RoleUser, Content: "old q", HiddenFromLLM: true},
		{Role: provider.RoleAssistant, Content: "old a", HiddenFromLLM: true},
		{Role: provider.RoleUser, Content: "<!-- taiji:compact -->\n<!-- taiji:compact-meta {\"turns\":1,\"tokens_before\":100,\"tokens_after\":30} -->\nsummary body"},
		{Role: provider.RoleUser, Content: "recent q"},
		{Role: provider.RoleAssistant, Content: "recent a"},
	}
	got := BuildLLMContext(in)
	if len(got) != 2 {
		t.Fatalf("len=%d want=2 got=%+v", len(got), got)
	}
	if got[0].Role != provider.RoleUser || !strings.Contains(got[0].Content, "summary body") || !strings.Contains(got[0].Content, "recent q") {
		t.Fatalf("unexpected merged user turn: %+v", got[0])
	}
	if strings.Contains(got[0].Content, "<!-- taiji:compact") {
		t.Fatalf("html markers leaked: %q", got[0].Content)
	}
}

func TestBuildLLMContextKeepsStandaloneCompactSummary(t *testing.T) {
	in := []provider.Message{
		{Role: provider.RoleUser, Content: "<!-- taiji:compact -->\nstandalone summary"},
	}
	got := BuildLLMContext(in)
	if len(got) != 1 {
		t.Fatalf("len=%d want=1 got=%+v", len(got), got)
	}
	if !strings.Contains(got[0].Content, "standalone summary") {
		t.Fatalf("unexpected content: %q", got[0].Content)
	}
}
