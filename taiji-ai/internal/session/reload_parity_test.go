package session

import (
	"testing"
	"time"

	"github.com/coditary/taiji/internal/events"
	"github.com/coditary/taiji/internal/provider"
)

func TestTurnsFromMessagesUsesPersistedMetadataAndToolCallTurns(t *testing.T) {
	t0 := time.Date(2026, 12, 25, 19, 0, 0, 0, time.UTC)
	msgs := []provider.Message{
		{Role: provider.RoleUser, Content: "check file", Timestamp: t0},
		{
			Role:      provider.RoleAssistant,
			Content:   "I will check.",
			ToolCalls: []provider.ToolCall{{ID: "tc1", Name: "read_file", Args: "{}"}},
		},
		{Role: provider.RoleTool, Name: "read_file", ToolCallID: "tc1", Content: "ok"},
		{
			Role:          provider.RoleAssistant,
			Content:       "Done reading.",
			Timestamp:     t0.Add(2 * time.Second),
			Provider:      "llama",
			Model:         "ollama/gemma4_12b.gguf",
			ThinkingLevel: "medium",
			Metrics: &provider.MessageMetrics{
				TotalDurationMs:      1500,
				WaitDurationMs:       300,
				GenerationDurationMs: 1200,
				OutputTokens:         24,
				TokensPerSec:         20.0,
				Steps:                2,
				Provider:             "llama",
				Model:                "ollama/gemma4_12b.gguf",
				ThinkingLevel:        "medium",
			},
		},
	}

	turns := TurnsFromMessages(msgs)
	if len(turns) != 1 {
		t.Fatalf("len=%d want=1 turns=%+v", len(turns), turns)
	}
	if turns[0].Assistant != "Done reading." {
		t.Fatalf("assistant=%q want=%q", turns[0].Assistant, "Done reading.")
	}
	if !turns[0].UserSentAt.Equal(t0) {
		t.Fatalf("user_sent_at=%v want=%v", turns[0].UserSentAt, t0)
	}
	if turns[0].Metrics == nil || turns[0].Metrics.TotalDurationMs != 1500 || turns[0].Metrics.Model != "ollama/gemma4_12b.gguf" {
		t.Fatalf("metrics=%+v", turns[0].Metrics)
	}
}

func TestTurnsWithActivityInterruptedShortMarkdownDoesNotStealNextTurnStats(t *testing.T) {
	msgs := []provider.Message{
		{Role: provider.RoleUser, Content: "first"},
		{Role: provider.RoleAssistant, Content: "**", Interrupted: true},
		{Role: provider.RoleUser, Content: "second"},
		{Role: provider.RoleAssistant, Content: "**Bold** real answer"},
	}
	evts := []events.Event{
		// Interrupted turn has no TypeDone or TypeTurnMetrics.
		{Type: events.TypeStep, Step: 1},
		{Type: events.TypeError, Step: 1, Text: "context canceled"},
		// Real completed turn starts with "**" too.
		{Type: events.TypeStep, Step: 1},
		{Type: events.TypeThought, Step: 1, Text: "think carefully"},
		{Type: events.TypeDone, Step: 1, Text: "**Bold** real answer"},
		{Type: events.TypeTurnMetrics, Data: map[string]any{
			"total_duration_ms": int64(980),
			"output_tokens":     18,
			"model":             "gemma4_12b-100k",
			"provider":          "llama",
		}},
	}

	turns := TurnsWithActivity(msgs, evts)
	if len(turns) != 2 {
		t.Fatalf("len=%d want=2", len(turns))
	}
	if turns[0].Metrics != nil {
		t.Fatalf("interrupted ** turn stole metrics: %+v", turns[0].Metrics)
	}
	if turns[1].Metrics == nil || turns[1].Metrics.TotalDurationMs != 980 || turns[1].Metrics.OutputTokens != 18 {
		t.Fatalf("second turn missing metrics: %+v", turns[1].Metrics)
	}
	if len(turns[1].Activity) == 0 {
		t.Fatalf("second turn missing thinking tree: %+v", turns[1])
	}
}

func TestGroupEventsByTurnSplitsPreStepRouteAfterMetrics(t *testing.T) {
	all := []events.Event{
		{Type: events.TypeStep, Step: 1},
		{Type: events.TypeDone, Step: 1, Text: "first"},
		{Type: events.TypeTurnMetrics, Data: map[string]any{"total_duration_ms": int64(500)}},
		{Type: events.TypeToolCall, Step: 1, ToolName: "turn_route"},
		{Type: events.TypeObservation, Step: 1, ToolName: "turn_route"},
		{Type: events.TypeStep, Step: 1},
		{Type: events.TypeDone, Step: 1, Text: "second"},
		{Type: events.TypeTurnMetrics, Data: map[string]any{"total_duration_ms": int64(700)}},
	}

	groups := groupEventsByTurn(all)
	if len(groups) != 2 {
		t.Fatalf("groups=%d want=2", len(groups))
	}
	if groups[1][0].ToolName != "turn_route" {
		t.Fatalf("expected turn_route in group 1, got %+v", groups[1][0])
	}
}

func TestTurnsFromMessagesNeverLeavesOrphanedBareUserTurn(t *testing.T) {
	msgs := []provider.Message{
		{Role: provider.RoleUser, Content: "first"},
		{Role: provider.RoleAssistant, Content: "reply"},
		// Orphaned canceled user turn (e.g. canceled after turn_route before any model output).
		{Role: provider.RoleUser, Content: "zu wenig"},
		{Role: provider.RoleUser, Content: "next question"},
		{Role: provider.RoleAssistant, Content: "next reply"},
	}

	turns := TurnsFromMessages(msgs)
	if len(turns) != 3 {
		t.Fatalf("len=%d want=3 turns=%+v", len(turns), turns)
	}
	if turns[1].User != "zu wenig" || turns[1].TerminalNote != "⊘ Canceled before response" {
		t.Fatalf("orphaned canceled turn missing terminal note: %+v", turns[1])
	}
}

func TestGroupEventsByTurnSplitsCodePrefetchAfterMetrics(t *testing.T) {
	all := []events.Event{
		{Type: events.TypeStep, Step: 1},
		{Type: events.TypeDone, Step: 1, Text: "first"},
		{Type: events.TypeTurnMetrics, Data: map[string]any{"total_duration_ms": int64(500)}},
		{Type: events.TypeToolCall, Step: 1, ToolName: "grep", Text: "prefetch"},
		{Type: events.TypeObservation, Step: 1, ToolName: "grep", Text: "no matches"},
		{Type: events.TypeStep, Step: 1},
		{Type: events.TypeDone, Step: 1, Text: "second"},
		{Type: events.TypeTurnMetrics, Data: map[string]any{"total_duration_ms": int64(700)}},
	}

	groups := groupEventsByTurn(all)
	if len(groups) != 2 {
		t.Fatalf("groups=%d want=2", len(groups))
	}
	if groups[1][0].ToolName != "grep" {
		t.Fatalf("expected grep prefetch in group 1, got %+v", groups[1][0])
	}
}
