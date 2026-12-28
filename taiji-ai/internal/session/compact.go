package session

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/coditary/taiji/internal/provider"
)

const compactMarker = "<!-- taiji:compact -->"
const compactMetaPrefix = "<!-- taiji:compact-meta "
const compactMetaSuffix = " -->"

const compactSummaryPrompt = `Summarize the conversation below for the model's context window.
Preserve decisions, open tasks, file paths, errors, and technical details the assistant will need later.
Use the same language as the conversation when possible.
Reply with the summary only — no preamble.

`

// CompactStats records before/after metrics for a compaction divider.
type CompactStats struct {
	Turns           int    `json:"turns"`
	TokensBefore    int    `json:"tokens_before"`
	TokensAfter     int    `json:"tokens_after"`
	DurationMs      int64  `json:"duration_ms,omitempty"`
	KeptRecentTurns int    `json:"kept_recent_turns,omitempty"`
	Focus           string `json:"focus,omitempty"`
}

// FormatDurationCompact formats elapsed milliseconds compactly (e.g. 3.8s, 12s, 1m 05s).
func FormatDurationCompact(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	if ms < 10_000 {
		return fmt.Sprintf("%.1fs", float64(ms)/1000.0)
	}
	totalSec := ms / 1000
	if totalSec < 60 {
		return fmt.Sprintf("%ds", totalSec)
	}
	return fmt.Sprintf("%dm %02ds", totalSec/60, totalSec%60)
}

// FormatDividerLabel formats the persistent single-line chat divider label.
func (s CompactStats) FormatDividerLabel() string {
	var b strings.Builder
	b.WriteString("✦ Compacted · saved ")
	saved := 0
	if s.TokensBefore > s.TokensAfter {
		saved = s.TokensBefore - s.TokensAfter
	}
	b.WriteString(FormatCompactTokenCount(saved))
	b.WriteString(" tok ")
	if s.TokensBefore > 0 && saved > 0 {
		pct := int(math.Round(float64(saved) * 100.0 / float64(s.TokensBefore)))
		b.WriteString(fmt.Sprintf("(-%d%%)", pct))
	} else {
		b.WriteString("(0%)")
	}
	if s.DurationMs > 0 {
		b.WriteString(" · ")
		b.WriteString(FormatDurationCompact(s.DurationMs))
	}
	return b.String()
}

// FormatCompactTokenCount formats token counts compactly (e.g. 42.1k, 6.4k, 900).
func FormatCompactTokenCount(tokens int) string {
	if tokens < 0 {
		tokens = 0
	}
	if tokens >= 1_000_000 {
		return fmt.Sprintf("%.1fM", float64(tokens)/1_000_000.0)
	}
	if tokens >= 100_000 && tokens%1000 == 0 {
		return fmt.Sprintf("%dk", tokens/1000)
	}
	if tokens >= 1_000 {
		return fmt.Sprintf("%.1fk", float64(tokens)/1_000.0)
	}
	return fmt.Sprintf("%d", tokens)
}

// FormatLabel returns a concise human-readable before/after summary line.
func (s CompactStats) FormatLabel() string {
	turnWord := "turns"
	if s.Turns == 1 {
		turnWord = "turn"
	}
	return fmt.Sprintf("Compacted %d %s: %s → %s tok",
		s.Turns,
		turnWord,
		FormatCompactTokenCount(s.TokensBefore),
		FormatCompactTokenCount(s.TokensAfter),
	)
}

// DefaultKeepRecentTurns is how many latest user/assistant turns stay verbatim after compaction.
const DefaultKeepRecentTurns = 2

// CompactOptions configures session compaction.
type CompactOptions struct {
	KeepRecentTurns int
	Focus           string
}

// DefaultCompactOptions returns standard compaction settings.
func DefaultCompactOptions() CompactOptions {
	return CompactOptions{KeepRecentTurns: DefaultKeepRecentTurns}
}

// FormatCompactUserMessage stores a compact summary in session history.
func FormatCompactUserMessage(summary string) string {
	summary = strings.TrimSpace(summary)
	if summary == "" {
		return compactMarker
	}
	return compactMarker + "\n" + summary
}

// FormatCompactUserMessageWithStats stores a compact summary together with reduction metadata.
func FormatCompactUserMessageWithStats(summary string, stats CompactStats) string {
	summary = strings.TrimSpace(summary)
	metaJSON, err := json.Marshal(stats)
	if err != nil {
		return FormatCompactUserMessage(summary)
	}
	header := compactMarker + "\n" + compactMetaPrefix + string(metaJSON) + compactMetaSuffix
	if summary == "" {
		return header
	}
	return header + "\n" + summary
}

// IsCompactUserMessage reports persisted compaction markers.
func IsCompactUserMessage(content string) bool {
	return strings.HasPrefix(strings.TrimSpace(content), compactMarker)
}

// ParseCompactUserMessage returns the visible summary body.
func ParseCompactUserMessage(content string) (summary string, ok bool) {
	summary, _, ok = ParseCompactUserMessageWithStats(content)
	return summary, ok
}

// ParseCompactUserMessageWithStats returns the visible summary body and optional reduction stats.
func ParseCompactUserMessageWithStats(content string) (summary string, stats *CompactStats, ok bool) {
	content = strings.TrimSpace(content)
	if !strings.HasPrefix(content, compactMarker) {
		return content, nil, false
	}
	rest := strings.TrimSpace(content[len(compactMarker):])
	if strings.HasPrefix(rest, compactMetaPrefix) {
		if end := strings.Index(rest, compactMetaSuffix); end > len(compactMetaPrefix) {
			rawJSON := rest[len(compactMetaPrefix):end]
			var parsed CompactStats
			if err := json.Unmarshal([]byte(rawJSON), &parsed); err == nil {
				stats = &parsed
			}
			rest = strings.TrimSpace(rest[end+len(compactMetaSuffix):])
		}
	}
	return rest, stats, true
}

// GenerateCompactSummary asks the provider to summarize a transcript.
func GenerateCompactSummary(ctx context.Context, providers *provider.Registry, providerID, transcript string) (string, error) {
	return GenerateCompactSummaryWithFocus(ctx, providers, providerID, transcript, "")
}

// GenerateCompactSummaryWithFocus asks the provider to summarize a transcript with optional focus instructions.
func GenerateCompactSummaryWithFocus(ctx context.Context, providers *provider.Registry, providerID, transcript, focus string) (string, error) {
	if providers == nil {
		return "", fmt.Errorf("provider registry is required")
	}
	transcript = strings.TrimSpace(transcript)
	if transcript == "" {
		return "", fmt.Errorf("transcript is required")
	}

	p, err := providers.Get(strings.TrimSpace(providerID))
	if err != nil {
		p, err = providers.Default()
		if err != nil {
			return "", err
		}
	}

	var prompt strings.Builder
	prompt.WriteString(compactSummaryPrompt)
	if f := strings.TrimSpace(focus); f != "" {
		prompt.WriteString("Focus instructions from the user (prioritize keeping these details):\n")
		prompt.WriteString(f)
		prompt.WriteString("\n\n")
	}
	prompt.WriteString("Conversation:\n")
	prompt.WriteString(transcript)

	resp, err := p.Complete(ctx, provider.CompletionRequest{
		Messages: []provider.Message{
			{Role: provider.RoleSystem, Content: "You write concise, accurate conversation summaries for coding agents."},
			{Role: provider.RoleUser, Content: prompt.String()},
		},
		MaxTokens:   2048,
		Temperature: 0.2,
	})
	if err != nil {
		return "", err
	}
	summary := strings.TrimSpace(resp.Content)
	if summary == "" {
		summary = strings.TrimSpace(provider.JoinThinkingBlocks(resp.ThinkingBlocks))
	}
	if summary == "" {
		return "", fmt.Errorf("empty compaction summary")
	}
	return summary, nil
}

// CompactSession replaces older turns with one compact summary user message plus a recent tail.
func CompactSession(ctx context.Context, sess *Session, providers *provider.Registry, providerID string, opts CompactOptions) (string, error) {
	if sess == nil {
		return "", fmt.Errorf("session is required")
	}
	keep := opts.KeepRecentTurns
	if keep < 0 {
		keep = DefaultKeepRecentTurns
	}

	turns := TurnsFromMessages(sess.State.Messages)
	if len(turns) == 0 {
		return "", fmt.Errorf("no conversation to compact")
	}

	split := len(turns) - keep
	if split <= 0 {
		return "", fmt.Errorf("not enough history to compact (need more than %d recent turns)", keep)
	}
	oldTurns := turns[:split]
	recentTurns := turns[split:]

	transcript := FormatTurnsTranscript(oldTurns)
	summary, err := GenerateCompactSummary(ctx, providers, providerID, transcript)
	if err != nil {
		return "", err
	}

	var rebuilt []ChatTurn
	rebuilt = append(rebuilt, ChatTurn{User: summary, UserKind: "compact"})
	rebuilt = append(rebuilt, recentTurns...)

	sess.State.Messages = ChatTurnsToMessages(rebuilt)
	if err := sess.Save(); err != nil {
		return "", err
	}
	return summary, nil
}

// FormatTurnsTranscript renders turns for compaction summarization.
func FormatTurnsTranscript(turns []ChatTurn) string {
	var b strings.Builder
	for _, t := range turns {
		if t.UserKind == "compact" {
			if body := strings.TrimSpace(t.User); body != "" {
				b.WriteString("[Prior summary]\n")
				b.WriteString(body)
				b.WriteString("\n\n")
			}
			continue
		}
		if u := strings.TrimSpace(t.User); u != "" {
			b.WriteString("User: ")
			b.WriteString(u)
			b.WriteString("\n")
		}
		if a := strings.TrimSpace(t.Assistant); a != "" {
			b.WriteString("Assistant: ")
			b.WriteString(a)
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}
	return b.String()
}

// ChatTurnsToMessages converts chat turns back to provider messages.
func ChatTurnsToMessages(turns []ChatTurn) []provider.Message {
	var out []provider.Message
	for _, t := range turns {
		if t.UserKind == "compact" {
			out = append(out, provider.Message{
				Role:    provider.RoleUser,
				Content: FormatCompactUserMessage(t.User),
			})
			continue
		}
		user := strings.TrimSpace(t.User)
		asst := strings.TrimSpace(t.Assistant)
		if user != "" {
			out = append(out, provider.Message{Role: provider.RoleUser, Content: user})
		}
		if asst != "" {
			out = append(out, provider.Message{Role: provider.RoleAssistant, Content: asst})
		}
	}
	return out
}
