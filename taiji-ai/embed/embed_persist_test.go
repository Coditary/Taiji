package main

import (
	"testing"

	"github.com/coditary/taiji/internal/agent"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/session"
)

func TestPersistIncompleteTurnSeparatesUIHistoryFromLLMContext(t *testing.T) {
	dir := t.TempDir()
	sess, err := session.New(dir, "chat", "m", "goal")
	if err != nil {
		t.Fatalf("new session: %v", err)
	}
	sess.State.Messages = []provider.Message{
		{Role: provider.RoleUser, Content: "first"},
		{Role: provider.RoleAssistant, Content: "ok"},
	}

	// 1. Canceled before any output or tool call: kept in UI history (HiddenFromLLM + Interrupted)
	// so it stays visible across reloads while BuildLLMContext strips it from LLM prompts.
	persistIncompleteTurn(sess, "empty cancel", "", false, true, nil, "llama")
	if len(sess.State.Messages) != 3 {
		t.Fatalf("empty cancel should persist in UI history, got len=%d", len(sess.State.Messages))
	}
	canceledMsg := sess.State.Messages[2]
	if !canceledMsg.HiddenFromLLM || !canceledMsg.Interrupted {
		t.Fatalf("unexpected empty cancel msg: %+v", canceledMsg)
	}
	if got := agent.BuildLLMContext(sess.State.Messages); len(got) != 2 {
		t.Fatalf("hidden empty cancel must not enter LLM context, got len=%d", len(got))
	}

	// 2. Real error before any output: kept in UI history, hidden from LLM context.
	persistIncompleteTurn(sess, "failed send", "", false, false, nil, "llama")
	if len(sess.State.Messages) != 4 {
		t.Fatalf("failed send should persist in UI history, got len=%d", len(sess.State.Messages))
	}
	last := sess.State.Messages[3]
	if last.Content != "failed send" || !last.HiddenFromLLM || !last.IsError {
		t.Fatalf("unexpected failed send msg: %+v", last)
	}
	llmCtx := agent.BuildLLMContext(sess.State.Messages)
	if len(llmCtx) != 2 {
		t.Fatalf("hidden failed send must not enter LLM context, got len=%d", len(llmCtx))
	}

	// 3. Canceled mid-stream with partial output: kept in UI history, marked Interrupted for LLM.
	runMsgs := append([]provider.Message(nil), sess.State.Messages...)
	runMsgs = append(runMsgs,
		provider.Message{Role: provider.RoleUser, Content: "write story"},
		provider.Message{
			Role: provider.RoleAssistant,
			ToolCalls: []provider.ToolCall{
				{ID: "tc-9", Name: "bash", Args: `{}`},
			},
		},
	)
	persistIncompleteTurn(sess, "write story", "Once upon a", true, true, &agent.RunResult{Messages: runMsgs}, "llama")
	if len(sess.State.Messages) != 8 {
		t.Fatalf("expected closed tool call + interrupted partial assistant, got %+v", sess.State.Messages)
	}
	if sess.State.Messages[6].Role != provider.RoleTool || sess.State.Messages[6].Content != "Canceled by user" {
		t.Fatalf("expected dangling tool call closed, got %+v", sess.State.Messages[6])
	}
	if sess.State.Messages[7].Role != provider.RoleAssistant || !sess.State.Messages[7].Interrupted {
		t.Fatalf("expected interrupted partial assistant, got %+v", sess.State.Messages[7])
	}

	// 4. Canceled after turn_route/prefetch tool event before any model/tool output:
	// must NOT save an orphaned bare RoleUser without HiddenFromLLM + Interrupted.
	routeOnlyTurn := []provider.Message{
		{Role: provider.RoleUser, Content: "zu wenig"},
	}
	persistIncompleteTurn(sess, "zu wenig", "", true, true, &agent.RunResult{TurnMessages: routeOnlyTurn}, "llama")
	orphanCheck := sess.State.Messages[len(sess.State.Messages)-1]
	if orphanCheck.Role != provider.RoleUser || orphanCheck.Content != "zu wenig" || !orphanCheck.HiddenFromLLM || !orphanCheck.Interrupted {
		t.Fatalf("canceled turn with no model output must persist HiddenFromLLM+Interrupted, got %+v", orphanCheck)
	}
}
