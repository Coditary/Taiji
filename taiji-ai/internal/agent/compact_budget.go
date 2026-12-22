package agent

import (
	"fmt"
	"strings"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/session"
)

// estimateConversationTokens approximates total tokens across messages including tool call payloads.
func estimateConversationTokens(messages []provider.Message) int {
	total := session.EstimateMessagesTokens(messages)
	for _, m := range messages {
		for _, tc := range m.ToolCalls {
			total += session.EstimateTokens(tc.Name) + session.EstimateTokens(tc.Args) + 4
		}
	}
	return total
}

// compactMessagesForBudget keeps conversation context inside the ModelProfile's token budget.
// It prioritizes pruning stale tool outputs while preserving the static system prompt (messages[0])
// and assistant/user decision history.
func compactMessagesForBudget(messages []provider.Message, currentStep int, profile taijicfg.ModelProfile) ([]provider.Message, bool) {
	budget := profile.CompactionTokens
	if budget <= 0 || len(messages) == 0 {
		return messages, false
	}
	if estimateConversationTokens(messages) <= budget {
		return messages, false
	}

	// Pass 1: aggressively prune superseded reads, superseded test/verify logs, and oversized older tool outputs.
	out := pruneStaleToolObservations(messages, currentStep, pruneOptions{
		cacheFriendly: false,
		stepAge:       maxInt(1, profile.PruneStepAge),
		sizeThreshold: maxInt(512, profile.PruneSizeThreshold),
		headTailLines: maxInt(6, profile.PruneHeadTailLines),
		aggressive:    true,
	})
	if estimateConversationTokens(out) <= budget {
		return out, true
	}

	// Pass 2: trim any tool output older than the last 2 messages down to a short head/tail stub
	// while keeping all assistant reasoning and user goals intact.
	out = trimOlderToolOutputs(out, 2, maxInt(5, profile.PruneHeadTailLines/2))
	if estimateConversationTokens(out) <= budget {
		return out, true
	}

	// Pass 3: roll up the oldest intermediate messages after messages[0] into a compact decision digest.
	out = rollupOldestHistoryPreservingSystem(out, 6)
	return out, true
}

func trimOlderToolOutputs(messages []provider.Message, keepRecentToolMsgs int, keepLines int) []provider.Message {
	out := append([]provider.Message(nil), messages...)
	if keepLines <= 0 {
		keepLines = 6
	}
	toolIndices := make([]int, 0, len(out))
	for i, m := range out {
		if m.Role == provider.RoleTool {
			toolIndices = append(toolIndices, i)
		}
	}
	cutoff := len(toolIndices) - keepRecentToolMsgs
	if cutoff <= 0 {
		return out
	}
	for _, idx := range toolIndices[:cutoff] {
		c := out[idx].Content
		if len(c) <= 600 || strings.Contains(c, "[Pruned") {
			continue
		}
		out[idx].Content = pruneOversizedObservationWithLines(c, keepLines)
	}
	return out
}

func rollupOldestHistoryPreservingSystem(messages []provider.Message, keepTail int) []provider.Message {
	if len(messages) <= keepTail+2 {
		return messages
	}
	startIdx := 0
	var prefix []provider.Message
	if messages[0].Role == provider.RoleSystem {
		prefix = append(prefix, messages[0])
		startIdx = 1
	}
	split := len(messages) - keepTail
	if split <= startIdx+1 {
		return messages
	}
	older := messages[startIdx:split]
	tail := messages[split:]

	var b strings.Builder
	b.WriteString("[Compacted earlier conversation decisions]\n")
	for _, m := range older {
		switch m.Role {
		case provider.RoleUser:
			if s := strings.TrimSpace(m.Content); s != "" {
				b.WriteString("- User: ")
				b.WriteString(truncateLine(s, 180))
				b.WriteString("\n")
			}
		case provider.RoleAssistant:
			if s := strings.TrimSpace(m.Content); s != "" {
				b.WriteString("- Assistant: ")
				b.WriteString(truncateLine(s, 180))
				b.WriteString("\n")
			} else if len(m.ToolCalls) > 0 {
				names := make([]string, 0, len(m.ToolCalls))
				for _, tc := range m.ToolCalls {
					names = append(names, tc.Name)
				}
				b.WriteString(fmt.Sprintf("- Tool calls: %s\n", strings.Join(names, ", ")))
			}
		}
	}

	rebuilt := make([]provider.Message, 0, len(prefix)+1+len(tail))
	rebuilt = append(rebuilt, prefix...)
	rebuilt = append(rebuilt, provider.Message{
		Role:    provider.RoleUser,
		Content: strings.TrimSpace(b.String()),
	})
	rebuilt = append(rebuilt, tail...)
	return rebuilt
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
