package session

import (
	"strings"
	"time"

	"github.com/coditary/taiji/internal/events"
	"github.com/coditary/taiji/internal/provider"
)

// TurnsWithActivity builds chat turns and attaches persisted activity events per turn.
func TurnsWithActivity(messages []provider.Message, all []events.Event) []ChatTurn {
	turns := TurnsFromMessages(messages)
	if len(all) == 0 || len(turns) == 0 {
		return turns
	}

	groups := alignEventGroupsToTurns(turns, groupEventsByTurn(all))
	for i := range turns {
		if i >= len(groups) {
			break
		}
		turns[i].Activity = filterActivityEvents(groups[i])
		if isQuestionOnlyTerminalNote(turns[i].TerminalNote) && activityHasAskUserObservation(turns[i].Activity) {
			turns[i].TerminalNote = ""
			turns[i].TerminalSeverity = ""
		}
		if m := metricsFromEvents(groups[i]); m != nil {
			if turns[i].Metrics == nil {
				turns[i].Metrics = m
			} else {
				if turns[i].Metrics.TotalDurationMs <= 0 {
					turns[i].Metrics.TotalDurationMs = m.TotalDurationMs
					turns[i].Metrics.WaitDurationMs = m.WaitDurationMs
					turns[i].Metrics.ThinkingDurationMs = m.ThinkingDurationMs
					turns[i].Metrics.GenerationDurationMs = m.GenerationDurationMs
					turns[i].Metrics.OutputTokens = m.OutputTokens
					turns[i].Metrics.InputTokens = m.InputTokens
					turns[i].Metrics.EstimatedCostUSD = m.EstimatedCostUSD
					turns[i].Metrics.TokensPerSec = m.TokensPerSec
					turns[i].Metrics.HadThinking = m.HadThinking
					turns[i].Metrics.ToolCalls = m.ToolCalls
					turns[i].Metrics.ToolDurationMs = m.ToolDurationMs
					turns[i].Metrics.Steps = m.Steps
					turns[i].Metrics.ContextTokens = m.ContextTokens
					turns[i].Metrics.ContextWindow = m.ContextWindow
					turns[i].Metrics.ContextUsedPct = m.ContextUsedPct
				}
				if turns[i].Metrics.Provider == "" {
					turns[i].Metrics.Provider = m.Provider
				}
				if turns[i].Metrics.Model == "" {
					turns[i].Metrics.Model = m.Model
				}
				if turns[i].Metrics.ThinkingLevel == "" {
					turns[i].Metrics.ThinkingLevel = m.ThinkingLevel
				}
			}
		}
		if turns[i].UserSentAt.IsZero() {
			if sent := userSentAtFromEvents(groups[i]); !sent.IsZero() {
				turns[i].UserSentAt = sent
			}
		}
		if strings.TrimSpace(turns[i].Assistant) == "" {
			if text := assistantTextFromEvents(groups[i]); text != "" {
				turns[i].Assistant = text
			}
		}
		if strings.TrimSpace(turns[i].AssistantAuthorLabel) == "" {
			if chrome := actorChromeFromEvents(groups[i]); chrome.AuthorLabel() != "" {
				turns[i].AssistantAuthorLabel = chrome.AuthorLabel()
			}
		}
	}
	return turns
}

func actorChromeFromEvents(evts []events.Event) ActorChrome {
	for _, ev := range evts {
		if ev.Type == events.TypeActorSwitch {
			if chrome := ActorChromeFromEventData(ev.Data); chrome.AuthorLabel() != "" {
				return chrome
			}
			id := strings.TrimSpace(ev.Text)
			if id != "" {
				return ActorChrome{TemplateID: id, DisplayName: id}
			}
		}
	}
	return ActorChrome{}
}

func assistantTextFromEvents(evts []events.Event) string {
	for i := len(evts) - 1; i >= 0; i-- {
		ev := evts[i]
		if ev.Type == events.TypeDone {
			if text := strings.TrimSpace(ev.Text); text != "" {
				return text
			}
		}
		if ev.Type == events.TypeMessage {
			if text := strings.TrimSpace(ev.Text); text != "" {
				return text
			}
		}
	}
	return ""
}

func userSentAtFromEvents(evts []events.Event) time.Time {
	for _, ev := range evts {
		switch ev.Type {
		case events.TypeStep, events.TypeThoughtStart, events.TypeToolCall:
			if !ev.Timestamp.IsZero() {
				return ev.Timestamp
			}
		}
	}
	if len(evts) > 0 && !evts[0].Timestamp.IsZero() {
		return evts[0].Timestamp
	}
	return time.Time{}
}

func metricsFromEvents(evts []events.Event) *TurnMetrics {
	for i := len(evts) - 1; i >= 0; i-- {
		ev := evts[i]
		if ev.Type != events.TypeTurnMetrics && ev.Type != events.TypeDone {
			continue
		}
		if ev.Type == events.TypeTurnMetrics {
			return metricsFromData(ev.Data)
		}
		if ev.Data != nil {
			if m := metricsFromData(ev.Data); m != nil {
				return m
			}
		}
	}
	return nil
}

func metricsFromData(data map[string]any) *TurnMetrics {
	if len(data) == 0 {
		return nil
	}
	m := &TurnMetrics{}
	if v, ok := data["total_duration_ms"]; ok {
		m.TotalDurationMs = toInt64(v)
	}
	if v, ok := data["wait_duration_ms"]; ok {
		m.WaitDurationMs = toInt64(v)
	}
	if v, ok := data["thinking_duration_ms"]; ok {
		m.ThinkingDurationMs = toInt64(v)
	}
	if v, ok := data["generation_duration_ms"]; ok {
		m.GenerationDurationMs = toInt64(v)
	}
	if v, ok := data["output_tokens"]; ok {
		m.OutputTokens = int(toInt64(v))
	}
	if v, ok := data["input_tokens"]; ok {
		m.InputTokens = int(toInt64(v))
	}
	if v, ok := data["estimated_cost_usd"]; ok {
		m.EstimatedCostUSD = toFloat64(v)
	}
	if v, ok := data["tokens_per_sec"]; ok {
		m.TokensPerSec = toFloat64(v)
	}
	if v, ok := data["had_thinking"]; ok {
		m.HadThinking = toBool(v)
	}
	if v, ok := data["tool_calls"]; ok {
		m.ToolCalls = int(toInt64(v))
	}
	if v, ok := data["tool_duration_ms"]; ok {
		m.ToolDurationMs = toInt64(v)
	}
	if v, ok := data["steps"]; ok {
		m.Steps = int(toInt64(v))
	}
	if v, ok := data["context_tokens"]; ok {
		m.ContextTokens = int(toInt64(v))
	}
	if v, ok := data["context_window"]; ok {
		m.ContextWindow = int(toInt64(v))
	}
	if v, ok := data["context_used_pct"]; ok {
		m.ContextUsedPct = toFloat64(v)
	}
	if v, ok := data["provider"]; ok {
		if s, ok := v.(string); ok {
			m.Provider = strings.TrimSpace(s)
		}
	}
	if v, ok := data["model"]; ok {
		if s, ok := v.(string); ok {
			m.Model = strings.TrimSpace(s)
		}
	}
	if v, ok := data["thinking_level"]; ok {
		if s, ok := v.(string); ok {
			m.ThinkingLevel = strings.TrimSpace(s)
		}
	}
	if m.TotalDurationMs <= 0 && m.Model == "" && m.Provider == "" && m.ThinkingLevel == "" {
		return nil
	}
	return m
}

func toInt64(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	default:
		return 0
	}
}

func toFloat64(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int64:
		return float64(n)
	case int:
		return float64(n)
	default:
		return 0
	}
}

func toBool(v any) bool {
	switch b := v.(type) {
	case bool:
		return b
	default:
		return false
	}
}

func groupHasCompletion(evts []events.Event) bool {
	for _, ev := range evts {
		if ev.Type == events.TypeDone || ev.Type == events.TypeTurnMetrics {
			return true
		}
	}
	return false
}

const minPrefixMatchLen = 16

func turnMatchesGroupTextExact(turn ChatTurn, evts []events.Event) bool {
	want := strings.TrimSpace(turn.Assistant)
	if want == "" {
		return false
	}
	got := strings.TrimSpace(assistantTextFromEvents(evts))
	return got != "" && got == want
}

func turnMatchesGroupTextPrefix(turn ChatTurn, evts []events.Event) bool {
	want := strings.TrimSpace(turn.Assistant)
	if want == "" {
		return false
	}
	got := strings.TrimSpace(assistantTextFromEvents(evts))
	if got == "" {
		return false
	}
	shorter := len(want)
	if len(got) < shorter {
		shorter = len(got)
	}
	if shorter < minPrefixMatchLen {
		return false
	}
	return strings.HasPrefix(want, got) || strings.HasPrefix(got, want)
}

func isQuestionOnlyTerminalNote(note string) bool {
	trimmed := strings.TrimSpace(note)
	return strings.HasPrefix(trimmed, "Question ") || strings.HasPrefix(trimmed, "? ")
}

func activityHasAskUserObservation(evts []events.Event) bool {
	for _, ev := range evts {
		if ev.Type == events.TypeObservation && (ev.IsAskUser || strings.TrimSpace(ev.ToolName) == "ask_user") {
			return true
		}
	}
	return false
}

// alignEventGroupsToTurns pairs each ChatTurn with its own event group so canceled/orphan
// turns never shift TurnMetrics or thinking/tool trees onto neighboring turns.
func alignEventGroupsToTurns(turns []ChatTurn, groups [][]events.Event) [][]events.Event {
	out := make([][]events.Event, len(turns))
	if len(groups) == 0 || len(turns) == 0 {
		return out
	}

	gi := 0
	for ti, turn := range turns {
		if gi >= len(groups) {
			break
		}
		if turn.UserKind == "compact" {
			continue
		}
		if strings.TrimSpace(turn.TerminalNote) != "" && !isQuestionOnlyTerminalNote(turn.TerminalNote) {
			// Canceled/interrupted/errored turns (empty OR partial like "**") only consume
			// an incomplete group; never steal a completed turn's TypeDone/metrics/tree.
			if !groupHasCompletion(groups[gi]) {
				out[ti] = groups[gi]
				gi++
			}
			continue
		}

		// Prefer an exact assistant text match among upcoming groups.
		matched := -1
		for k := gi; k < len(groups); k++ {
			if turnMatchesGroupTextExact(turn, groups[k]) {
				matched = k
				break
			}
		}
		if matched < 0 {
			for k := gi; k < len(groups); k++ {
				if turnMatchesGroupTextPrefix(turn, groups[k]) {
					matched = k
					break
				}
			}
		}
		if matched >= 0 {
			out[ti] = groups[matched]
			gi = matched + 1
			continue
		}

		// Fallback when older events lack ev.Text on TypeDone: pick the next completed group.
		for k := gi; k < len(groups); k++ {
			if groupHasCompletion(groups[k]) {
				matched = k
				break
			}
		}
		if matched >= 0 {
			out[ti] = groups[matched]
			gi = matched + 1
		}
	}
	return out
}

func isPreStepTurnStartEvent(ev events.Event) bool {
	if ev.Type == events.TypeStep {
		return true
	}
	if ev.Type == events.TypeToolCall && ev.Step <= 1 {
		switch ev.ToolName {
		case "turn_route", "skill_search", "memory_recall", "memory_remember":
			return true
		case "grep":
			return ev.Text == "prefetch"
		}
	}
	return false
}

func groupEventsByTurn(all []events.Event) [][]events.Event {
	var groups [][]events.Event
	var current []events.Event
	seenEnd := false
	seenMetricsOrError := false

	flush := func() {
		if len(current) == 0 {
			return
		}
		groups = append(groups, current)
		current = nil
		seenEnd = false
		seenMetricsOrError = false
	}

	for _, ev := range all {
		if seenEnd && (ev.Type == events.TypeStep || (seenMetricsOrError && isPreStepTurnStartEvent(ev))) {
			flush()
		}
		current = append(current, ev)
		if ev.Type == events.TypeDone || ev.Type == events.TypeError {
			seenEnd = true
		}
		if ev.Type == events.TypeTurnMetrics || ev.Type == events.TypeError {
			seenMetricsOrError = true
		}
	}
	flush()
	return groups
}

// EventsBeforeTurn returns events for turns with index < turnIndex.
func EventsBeforeTurn(all []events.Event, turnIndex int) []events.Event {
	if turnIndex <= 0 {
		return nil
	}
	groups := groupEventsByTurn(all)
	var out []events.Event
	for i := 0; i < turnIndex && i < len(groups); i++ {
		out = append(out, groups[i]...)
	}
	return out
}

// EventsThroughTurn returns persisted events for turns [0, throughTurn] inclusive.
// throughTurn < 0 returns all events.
func EventsThroughTurn(all []events.Event, throughTurn int) []events.Event {
	if throughTurn < 0 {
		return append([]events.Event(nil), all...)
	}
	groups := groupEventsByTurn(all)
	var out []events.Event
	for i := 0; i <= throughTurn && i < len(groups); i++ {
		out = append(out, groups[i]...)
	}
	return out
}

func filterActivityEvents(evts []events.Event) []events.Event {
	var out []events.Event
	var thinkingSince time.Time
	wrappedAskByID := make(map[string]bool)
	wrappedAskPendingNoID := 0
	for _, ev := range evts {
		switch ev.Type {
		case events.TypeThoughtStart:
			if !ev.Timestamp.IsZero() {
				thinkingSince = ev.Timestamp
			}
		case events.TypeThought:
			text := strings.TrimSpace(ev.Text)
			if text == "" {
				thinkingSince = time.Time{}
				continue
			}
			copied := ev
			copied.Text = text
			if copied.DurationMs <= 0 && !thinkingSince.IsZero() && !ev.Timestamp.IsZero() {
				if ms := ev.Timestamp.Sub(thinkingSince).Milliseconds(); ms > 0 {
					copied.DurationMs = ms
				}
			}
			thinkingSince = time.Time{}
			out = append(out, copied)
		case events.TypeToolCall:
			copied := ev
			if unwrappedArgs, ok := UnwrapAskUserToolCall(ev.ToolName, ev.Args); ok && strings.TrimSpace(ev.ToolName) != "ask_user" {
				copied.ToolName = "ask_user"
				copied.IsAskUser = true
				copied.Args = unwrappedArgs
				if id := strings.TrimSpace(ev.ToolID); id != "" {
					wrappedAskByID[id] = true
				} else {
					wrappedAskPendingNoID++
				}
			}
			out = append(out, copied)
		case events.TypeObservation:
			copied := ev
			if strings.TrimSpace(ev.ToolName) == "tool_search" {
				id := strings.TrimSpace(ev.ToolID)
				if id != "" && wrappedAskByID[id] {
					delete(wrappedAskByID, id)
					copied.ToolName = "ask_user"
					copied.IsAskUser = true
				} else if id == "" && wrappedAskPendingNoID > 0 {
					wrappedAskPendingNoID--
					copied.ToolName = "ask_user"
					copied.IsAskUser = true
				}
			}
			out = append(out, copied)
		case events.TypeMemoryRecalled:
			if strings.TrimSpace(ev.ToolName) == "" || hasMatchingObservation(evts, ev) {
				continue
			}
			out = append(out, events.Event{
				Type:       events.TypeObservation,
				Step:       ev.Step,
				ToolName:   ev.ToolName,
				Text:       ev.Text,
				DurationMs: ev.DurationMs,
			})
		case events.TypeMemoryStored:
			if strings.TrimSpace(ev.Text) == "" {
				continue
			}
			out = append(out, events.Event{
				Type:       events.TypeObservation,
				Step:       ev.Step,
				ToolName:   "memory_remember",
				Text:       ev.Text,
				DurationMs: ev.DurationMs,
			})
		case events.TypeMemoryRevised:
			if strings.TrimSpace(ev.Text) == "" || hasMatchingObservation(evts, ev) {
				continue
			}
			out = append(out, events.Event{
				Type:       events.TypeObservation,
				Step:       ev.Step,
				ToolName:   "memory_revise",
				Text:       ev.Text,
				DurationMs: ev.DurationMs,
			})
		}
	}
	return out
}

func hasMatchingObservation(evts []events.Event, target events.Event) bool {
	targetText := strings.TrimSpace(target.Text)
	targetTool := strings.TrimSpace(target.ToolName)
	for _, ev := range evts {
		if ev.Type != events.TypeObservation {
			continue
		}
		if strings.TrimSpace(ev.ToolName) != targetTool && targetTool != "" {
			continue
		}
		if targetText != "" && strings.TrimSpace(ev.Text) == targetText {
			return true
		}
	}
	return false
}
