package agent

import (
	"strings"
	"time"
	"unicode"

	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/session"
)

const interruptedMarker = "[Interrupted by user]"

func hasAlphanumericContent(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

// CloseDanglingToolCalls ensures every assistant tool_call has a matching tool result message
// so inference servers do not crash on the next turn after a mid-tool cancellation.
func CloseDanglingToolCalls(messages []provider.Message) []provider.Message {
	if len(messages) == 0 {
		return nil
	}
	out := make([]provider.Message, 0, len(messages))
	for i := 0; i < len(messages); i++ {
		msg := messages[i]
		out = append(out, msg)
		if msg.Role != provider.RoleAssistant || len(msg.ToolCalls) == 0 {
			continue
		}

		// Collect tool_call_ids answered immediately after this assistant message.
		answered := make(map[string]bool, len(msg.ToolCalls))
		j := i + 1
		for j < len(messages) && messages[j].Role == provider.RoleTool {
			if messages[j].ToolCallID != "" {
				answered[messages[j].ToolCallID] = true
			}
			out = append(out, messages[j])
			j++
		}
		i = j - 1

		for _, tc := range msg.ToolCalls {
			if tc.ID != "" && answered[tc.ID] {
				continue
			}
			out = append(out, provider.Message{
				Role:       provider.RoleTool,
				Name:       tc.Name,
				ToolCallID: tc.ID,
				Content:    "Canceled by user",
				IsError:    true,
			})
		}
	}
	return out
}

// SanitizeLLMHistoryPreservingTail removes HiddenFromLLM entries, marks interrupted partial
// responses, and closes dangling tool_calls while preserving explicit trailing user messages
// (used for delegated subagent/clone snapshots passed via RunRequest.History).
func SanitizeLLMHistoryPreservingTail(messages []provider.Message) []provider.Message {
	if len(messages) == 0 {
		return nil
	}
	filtered := make([]provider.Message, 0, len(messages))
	for _, msg := range messages {
		if msg.HiddenFromLLM {
			continue
		}
		if msg.Role == provider.RoleAssistant && msg.Interrupted {
			trimmed := strings.TrimSpace(msg.Content)
			if len(msg.ToolCalls) == 0 && !hasAlphanumericContent(trimmed) {
				// Drop pure-markup/empty cut-off fragments (e.g. "**") so the model never
				// mimics tiny truncated prefixes from repeated cancellations.
				continue
			}
			if trimmed != "" && !strings.Contains(trimmed, interruptedMarker) {
				msg.Content = trimmed + " " + interruptedMarker
			}
		}
		filtered = append(filtered, msg)
	}
	return CloseDanglingToolCalls(filtered)
}

// BuildLLMContext sanitizes persisted session/UI messages for the next LLM prompt:
//   - Drops messages marked HiddenFromLLM (e.g. failed sends kept only for UI history).
//   - Drops empty/unanswered user turns so consecutive user roles never reach strict chat templates.
//   - Closes any dangling tool_calls with a synthetic "Canceled by user" tool result.
//   - Marks interrupted partial assistant responses with "[Interrupted by user]".
func BuildLLMContext(messages []provider.Message) []provider.Message {
	closed := SanitizeLLMHistoryPreservingTail(messages)
	if len(closed) == 0 {
		return nil
	}

	out := make([]provider.Message, 0, len(closed))
	pendingCompact := ""
	for i := 0; i < len(closed); i++ {
		msg := closed[i]
		if msg.Role == provider.RoleUser && session.IsCompactUserMessage(msg.Content) {
			body, _, _ := session.ParseCompactUserMessageWithStats(msg.Content)
			if body = strings.TrimSpace(body); body != "" {
				block := "[Earlier conversation summary]\n" + body
				if pendingCompact != "" {
					pendingCompact += "\n\n" + block
				} else {
					pendingCompact = block
				}
			}
			continue
		}
		if msg.Role == provider.RoleUser {
			// Skip a user message that has no assistant/tool response before the next user message or end of history.
			hasReply := false
			for j := i + 1; j < len(closed); j++ {
				if closed[j].Role == provider.RoleUser {
					break
				}
				if closed[j].Role == provider.RoleAssistant || closed[j].Role == provider.RoleTool {
					hasReply = true
					break
				}
			}
			if !hasReply {
				continue
			}
			if pendingCompact != "" {
				msg.Content = pendingCompact + "\n\n" + msg.Content
				pendingCompact = ""
			}
		} else if pendingCompact != "" {
			out = append(out, provider.Message{
				Role:    provider.RoleUser,
				Content: pendingCompact,
			})
			pendingCompact = ""
		}
		out = append(out, msg)
	}
	if pendingCompact != "" {
		out = append(out, provider.Message{
			Role:    provider.RoleUser,
			Content: pendingCompact,
		})
	}
	return out
}

func runMetricsToMessageMetrics(m RunMetrics) *provider.MessageMetrics {
	return &provider.MessageMetrics{
		TotalDurationMs:      m.TotalDurationMs,
		WaitDurationMs:       m.WaitDurationMs,
		ThinkingDurationMs:   m.ThinkingDurationMs,
		GenerationDurationMs: m.GenerationDurationMs,
		OutputTokens:         m.OutputTokens,
		InputTokens:          m.InputTokens,
		EstimatedCostUSD:     m.EstimatedCostUSD,
		TokensPerSec:         m.TokensPerSec,
		HadThinking:          m.HadThinking,
		ToolCalls:            m.ToolCalls,
		ToolDurationMs:       m.ToolDurationMs,
		Steps:                m.Steps,
		ContextTokens:        m.ContextTokens,
		ContextWindow:        m.ContextWindow,
		ContextUsedPct:       m.ContextUsedPct,
		Provider:             strings.TrimSpace(m.Provider),
		Model:                strings.TrimSpace(m.Model),
		ThinkingLevel:        strings.TrimSpace(m.ThinkingLevel),
	}
}

func extractTurnMessages(fullRun []provider.Message, turnStart int, compacted bool, userContent string, sess *session.Session) []provider.Message {
	var raw []provider.Message
	if !compacted && turnStart >= 0 && turnStart <= len(fullRun) {
		raw = append([]provider.Message(nil), fullRun[turnStart:]...)
	} else {
		want := strings.TrimSpace(userContent)
		found := -1
		for i := len(fullRun) - 1; i >= 0; i-- {
			if fullRun[i].Role == provider.RoleUser && strings.TrimSpace(fullRun[i].Content) == want {
				found = i
				break
			}
		}
		if found >= 0 {
			raw = append([]provider.Message(nil), fullRun[found:]...)
		} else {
			raw = append([]provider.Message(nil), fullRun...)
		}
	}
	var settings session.Settings
	if sess != nil {
		settings = sess.State.Settings
	}
	return session.SanitizeStoredMessages(raw, settings)
}

func stampTurnMessagesMetadata(turnMsgs []provider.Message, turnStartedAt time.Time, runMetrics RunMetrics) {
	now := time.Now().UTC()
	for i := range turnMsgs {
		if turnMsgs[i].Role == provider.RoleUser && turnMsgs[i].Timestamp.IsZero() {
			turnMsgs[i].Timestamp = turnStartedAt
		}
	}
	for i := len(turnMsgs) - 1; i >= 0; i-- {
		if turnMsgs[i].Role != provider.RoleAssistant {
			continue
		}
		if turnMsgs[i].Timestamp.IsZero() {
			turnMsgs[i].Timestamp = now
		}
		turnMsgs[i].Provider = strings.TrimSpace(runMetrics.Provider)
		turnMsgs[i].Model = strings.TrimSpace(runMetrics.Model)
		turnMsgs[i].ThinkingLevel = strings.TrimSpace(runMetrics.ThinkingLevel)
		turnMsgs[i].Metrics = runMetricsToMessageMetrics(runMetrics)
		break
	}
}
