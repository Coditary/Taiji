package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/skills"
	"github.com/coditary/taiji/internal/tools/builtin"
)

const defaultKeepRecentMessages = 6

var (
	// ErrNoConversation indicates a session has no active turns to compact.
	ErrNoConversation = errors.New("no conversation to compact")
	// ErrNotEnoughHistory indicates fewer turns exist than the kept-recent window.
	ErrNotEnoughHistory = errors.New("not enough history to compact")
	// ErrNothingToCompact indicates no new non-compact turns exist before the kept-recent window.
	ErrNothingToCompact = errors.New("nothing new to compact")
)

// CompactResult describes the outcome of compacting a session's LLM context.
type CompactResult struct {
	Summary         string `json:"summary"`
	CompactedTurns  int    `json:"compacted_turns"`
	KeptRecentTurns int    `json:"kept_recent_turns"`
	TokensBefore    int    `json:"tokens_before"`
	TokensAfter     int    `json:"tokens_after"`
	DurationMs      int64  `json:"duration_ms"`
	Focus           string `json:"focus,omitempty"`
	Label           string `json:"label"`
}

// CompactSessionHistory compacts older conversation turns while preserving todos and checkpoints.
func CompactSessionHistory(ctx context.Context, sess *session.Session, providers *provider.Registry, providerID string, cfg *taijicfg.Config) (string, error) {
	res, err := CompactSessionHistoryWithOptions(ctx, sess, providers, providerID, cfg, "")
	if err != nil {
		return "", err
	}
	return res.Summary, nil
}

// CompactSessionHistoryWithOptions archives older active messages as HiddenFromLLM (preserving the
// visual chat transcript), inserts a compact summary divider between archived and recent turns,
// and honors optional user focus instructions.
func CompactSessionHistoryWithOptions(ctx context.Context, sess *session.Session, providers *provider.Registry, providerID string, cfg *taijicfg.Config, focus string) (CompactResult, error) {
	if sess == nil {
		return CompactResult{}, fmt.Errorf("session is required")
	}
	startedAt := time.Now()
	focus = strings.TrimSpace(focus)
	turnStarts := activeTurnStartIndices(sess.State.Messages)
	if len(turnStarts) == 0 {
		return CompactResult{}, ErrNoConversation
	}
	keepTurns := keepRecentTurnsFromMessages(defaultKeepRecentMessages)
	splitTurn := len(turnStarts) - keepTurns
	if splitTurn <= 0 {
		return CompactResult{}, ErrNotEnoughHistory
	}
	splitMsgIdx := turnStarts[splitTurn]

	var oldActive []provider.Message
	for _, m := range sess.State.Messages[:splitMsgIdx] {
		if !m.HiddenFromLLM {
			oldActive = append(oldActive, m)
		}
	}
	oldTurns := session.TurnsFromMessages(oldActive)
	if len(oldTurns) == 0 {
		return CompactResult{}, ErrNotEnoughHistory
	}

	compactedTurns := 0
	for _, t := range oldTurns {
		if t.UserKind != "compact" {
			compactedTurns++
		}
	}
	if compactedTurns == 0 {
		return CompactResult{}, ErrNothingToCompact
	}

	tokensBefore := session.EstimateActiveMessagesTokens(sess.State.Messages)
	preserve := builtin.PreservationBlockForSession(sess.State.ID)
	transcript := session.FormatTurnsTranscript(oldTurns)
	if preserve != "" {
		transcript += "\n\n" + preserve
	}

	summary, err := session.GenerateCompactSummaryWithFocus(ctx, providers, providerID, transcript, focus)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
			return CompactResult{}, context.Canceled
		}
		summary = deterministicCompactSummaryWithFocus(oldTurns, preserve, focus)
	}
	if strings.TrimSpace(summary) == "" {
		return CompactResult{}, fmt.Errorf("empty compaction summary")
	}
	if preserve != "" && !strings.Contains(summary, "todo_plan") {
		summary += "\n\n" + preserve
	}

	// Preserve visual transcript: keep archived messages in place, marked HiddenFromLLM.
	updated := make([]provider.Message, 0, len(sess.State.Messages)+1)
	for i := 0; i < splitMsgIdx; i++ {
		archived := sess.State.Messages[i]
		archived.HiddenFromLLM = true
		updated = append(updated, archived)
	}

	placeholder := provider.Message{
		Role:      provider.RoleUser,
		Content:   session.FormatCompactUserMessage(summary),
		Timestamp: time.Now().UTC(),
	}
	afterMsgs := make([]provider.Message, 0, len(sess.State.Messages)-splitMsgIdx+1)
	afterMsgs = append(afterMsgs, placeholder)
	afterMsgs = append(afterMsgs, sess.State.Messages[splitMsgIdx:]...)
	tokensAfter := session.EstimateActiveMessagesTokens(afterMsgs)

	keptRecentTurns := len(turnStarts) - splitTurn
	stats := session.CompactStats{
		Turns:           compactedTurns,
		TokensBefore:    tokensBefore,
		TokensAfter:     tokensAfter,
		DurationMs:      time.Since(startedAt).Milliseconds(),
		KeptRecentTurns: keptRecentTurns,
		Focus:           focus,
	}
	compactMsg := provider.Message{
		Role:      provider.RoleUser,
		Content:   session.FormatCompactUserMessageWithStats(summary, stats),
		Timestamp: placeholder.Timestamp,
	}

	updated = append(updated, compactMsg)
	updated = append(updated, sess.State.Messages[splitMsgIdx:]...)
	sess.State.Messages = updated
	// Clear cached LastInputTokens so ContextSnapshot recomputes from active messages immediately.
	sess.State.Stats.LastInputTokens = 0

	if err := sess.Save(); err != nil {
		return CompactResult{}, err
	}
	return CompactResult{
		Summary:         summary,
		CompactedTurns:  stats.Turns,
		KeptRecentTurns: stats.KeptRecentTurns,
		TokensBefore:    stats.TokensBefore,
		TokensAfter:     stats.TokensAfter,
		DurationMs:      stats.DurationMs,
		Focus:           stats.Focus,
		Label:           stats.FormatDividerLabel(),
	}, nil
}

// activeTurnStartIndices returns message indices starting each active (non-HiddenFromLLM) user/compact turn.
func activeTurnStartIndices(messages []provider.Message) []int {
	var starts []int
	for i, msg := range messages {
		if msg.HiddenFromLLM || msg.Role != provider.RoleUser {
			continue
		}
		content := strings.TrimSpace(msg.Content)
		if skills.IsContinuationUserMessage(content) || session.IsHiddenUserMessage(content) {
			continue
		}
		if session.IsCompactUserMessage(content) {
			starts = append(starts, i)
			continue
		}
		starts = append(starts, i)
	}
	return starts
}

// HistoryCharCount estimates active (non-HiddenFromLLM) history size for compaction triggers.
func HistoryCharCount(messages []provider.Message) int {
	n := 0
	for _, m := range messages {
		if m.HiddenFromLLM {
			continue
		}
		n += len(m.Content)
		for _, tc := range m.ToolCalls {
			n += len(tc.Args) + len(tc.Name)
		}
	}
	return n
}

// ShouldAutoCompactHistory reports whether char-based compaction should run.
func ShouldAutoCompactHistory(messages []provider.Message, cfg *taijicfg.Config) bool {
	if cfg == nil {
		return false
	}
	limit := cfg.Agent.MaxContextCharsOrDefault()
	if limit <= 0 {
		return false
	}
	return HistoryCharCount(messages) > limit
}

func keepRecentTurnsFromMessages(keepMessages int) int {
	if keepMessages <= 0 {
		keepMessages = defaultKeepRecentMessages
	}
	// Each turn is roughly one user + one assistant message.
	if keepMessages < 2 {
		return 1
	}
	return (keepMessages + 1) / 2
}

func deterministicCompactSummary(turns []session.ChatTurn, preserve string) string {
	return deterministicCompactSummaryWithFocus(turns, preserve, "")
}

func deterministicCompactSummaryWithFocus(turns []session.ChatTurn, preserve, focus string) string {
	var b strings.Builder
	b.WriteString("[Offline compaction summary]\n")
	if f := strings.TrimSpace(focus); f != "" {
		b.WriteString("Focus: ")
		b.WriteString(f)
		b.WriteString("\n")
	}
	for _, t := range turns {
		if t.UserKind == "compact" {
			if body := strings.TrimSpace(t.User); body != "" {
				b.WriteString("- Prior summary retained\n")
			}
			continue
		}
		if u := strings.TrimSpace(t.User); u != "" {
			b.WriteString("- User: ")
			b.WriteString(truncateLine(u, 200))
			b.WriteString("\n")
		}
		if a := strings.TrimSpace(t.Assistant); a != "" {
			b.WriteString("- Assistant: ")
			b.WriteString(truncateLine(a, 200))
			b.WriteString("\n")
		}
	}
	if preserve != "" {
		b.WriteString("\n")
		b.WriteString(preserve)
	}
	return strings.TrimSpace(b.String())
}

func truncateLine(s string, max int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}
