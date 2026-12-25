package session

import (
	"testing"

	"github.com/coditary/taiji/internal/events"
	"github.com/coditary/taiji/internal/provider"
)

func TestTurnsFromMessagesKeepsConsecutiveEmptyCanceledAndFailedTurns(t *testing.T) {
	msgs := []provider.Message{
		{Role: provider.RoleUser, Content: "test", HiddenFromLLM: true, Interrupted: true},
		{Role: provider.RoleUser, Content: "test", HiddenFromLLM: true, Interrupted: true},
		{Role: provider.RoleUser, Content: "boom", HiddenFromLLM: true, IsError: true},
	}
	turns := TurnsFromMessages(msgs)
	if len(turns) != 3 {
		t.Fatalf("len=%d want=3 turns=%+v", len(turns), turns)
	}
	if turns[0].TerminalNote != "⊘ Canceled before response" || turns[0].TerminalSeverity != "info" {
		t.Fatalf("turn 0 unexpected: %+v", turns[0])
	}
	if turns[1].TerminalNote != "⊘ Canceled before response" || turns[1].TerminalSeverity != "info" {
		t.Fatalf("turn 1 unexpected: %+v", turns[1])
	}
	if turns[2].TerminalNote != "⚠ Generation failed" || turns[2].TerminalSeverity != "error" {
		t.Fatalf("turn 2 unexpected: %+v", turns[2])
	}
}

func TestTurnsWithActivityKeepsTreeOnConsecutiveCanceledTurns(t *testing.T) {
	msgs := []provider.Message{
		{Role: provider.RoleUser, Content: "test", HiddenFromLLM: true, Interrupted: true},
		{Role: provider.RoleUser, Content: "test", HiddenFromLLM: true, Interrupted: true},
	}
	evts := []events.Event{
		{Type: events.TypeStep, Step: 1},
		{Type: events.TypeThought, Step: 1, Text: "first thought"},
		{Type: events.TypeError, Step: 0, Text: "context canceled"},
		{Type: events.TypeStep, Step: 1},
		{Type: events.TypeThought, Step: 1, Text: "second thought"},
		{Type: events.TypeError, Step: 0, Text: "context canceled"},
	}

	turns := TurnsWithActivity(msgs, evts)
	if len(turns) != 2 {
		t.Fatalf("len=%d want=2", len(turns))
	}
	if len(turns[0].Activity) == 0 || turns[0].TerminalNote != "⊘ Canceled before response" {
		t.Fatalf("turn 0 missing activity or note: %+v", turns[0])
	}
	if len(turns[1].Activity) == 0 || turns[1].TerminalNote != "⊘ Canceled before response" {
		t.Fatalf("turn 1 missing activity or note: %+v", turns[1])
	}
}

func TestTurnsWithActivityAlignsStatsAndLastThinkingTreeWithoutShifting(t *testing.T) {
	msgs := []provider.Message{
		{Role: provider.RoleUser, Content: "noch was"},
		{Role: provider.RoleAssistant, Content: "klar, hier ist noch was"},
		// Canceled turn persisted without its own completed event group.
		{Role: provider.RoleUser, Content: "super", HiddenFromLLM: true, Interrupted: true},
		{Role: provider.RoleUser, Content: "genau"},
		{Role: provider.RoleAssistant, Content: "genau so machen wir es"},
		{Role: provider.RoleUser, Content: "schreib wieder was"},
		{Role: provider.RoleAssistant, Content: "okay, neuer text"},
		{Role: provider.RoleUser, Content: "weiter"},
		{Role: provider.RoleAssistant, Content: "und weiter gehts"},
	}
	evts := []events.Event{
		{Type: events.TypeStep, Step: 1},
		{Type: events.TypeDone, Step: 1, Text: "klar, hier ist noch was"},
		{Type: events.TypeTurnMetrics, Data: map[string]any{"total_duration_ms": int64(842), "output_tokens": 14, "model": "ollama/qwen3.8_27b.gguf"}},
		{Type: events.TypeStep, Step: 1},
		{Type: events.TypeDone, Step: 1, Text: "genau so machen wir es"},
		{Type: events.TypeTurnMetrics, Data: map[string]any{"total_duration_ms": int64(610), "output_tokens": 9, "model": "ollama/qwen3.8_27b.gguf"}},
		{Type: events.TypeStep, Step: 1},
		{Type: events.TypeDone, Step: 1, Text: "okay, neuer text"},
		{Type: events.TypeTurnMetrics, Data: map[string]any{"total_duration_ms": int64(1200), "output_tokens": 25, "model": "ollama/qwen3.8_27b.gguf"}},
		{Type: events.TypeStep, Step: 1},
		{Type: events.TypeThought, Step: 1, Text: "think before continuing"},
		{Type: events.TypeDone, Step: 1, Text: "und weiter gehts"},
		{Type: events.TypeTurnMetrics, Data: map[string]any{"total_duration_ms": int64(420), "output_tokens": 7, "model": "ollama/qwen3.8_27b.gguf"}},
	}

	turns := TurnsWithActivity(msgs, evts)
	if len(turns) != 5 {
		t.Fatalf("len=%d want=5", len(turns))
	}
	if turns[0].Metrics == nil || turns[0].Metrics.TotalDurationMs != 842 || turns[0].Metrics.OutputTokens != 14 {
		t.Fatalf("noch was metrics shifted: %+v", turns[0].Metrics)
	}
	if turns[1].Metrics != nil || turns[1].TerminalNote != "⊘ Canceled before response" {
		t.Fatalf("super should have no stolen metrics: %+v", turns[1])
	}
	if turns[2].Metrics == nil || turns[2].Metrics.TotalDurationMs != 610 || turns[2].Metrics.OutputTokens != 9 {
		t.Fatalf("genau metrics shifted: %+v", turns[2].Metrics)
	}
	if turns[3].Metrics == nil || turns[3].Metrics.TotalDurationMs != 1200 || turns[3].Metrics.OutputTokens != 25 {
		t.Fatalf("schreib wieder was metrics shifted: %+v", turns[3].Metrics)
	}
	if turns[4].Metrics == nil || turns[4].Metrics.TotalDurationMs != 420 || len(turns[4].Activity) == 0 {
		t.Fatalf("weiter missing metrics or thinking tree: metrics=%+v activity=%+v", turns[4].Metrics, turns[4].Activity)
	}
}
