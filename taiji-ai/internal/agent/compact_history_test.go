package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/session"
)

func TestKeepRecentTurnsFromMessages(t *testing.T) {
	if keepRecentTurnsFromMessages(0) != 3 {
		t.Fatalf("default keep turns")
	}
	if keepRecentTurnsFromMessages(1) != 1 {
		t.Fatal("single message")
	}
	if keepRecentTurnsFromMessages(4) != 2 {
		t.Fatalf("four messages -> two turns")
	}
}

func TestCompactSessionHistoryErrors(t *testing.T) {
	if _, err := CompactSessionHistory(context.Background(), nil, nil, "", nil); err == nil {
		t.Fatal("nil session")
	}
	root := t.TempDir()
	s, err := session.New(root, "s1", "dummy", "chat")
	if err != nil {
		t.Fatal(err)
	}
	reg := testDummyRegistry(t)
	if _, err := CompactSessionHistory(context.Background(), s, reg, "dummy_a", &taijicfg.Config{}); err == nil {
		t.Fatal("empty history")
	}
}

func TestCompactSessionHistoryOfflineSummary(t *testing.T) {
	root := t.TempDir()
	s, err := session.New(root, "s1", "dummy", "chat")
	if err != nil {
		t.Fatal(err)
	}
	var msgs []provider.Message
	for i := 0; i < 8; i++ {
		msgs = append(msgs,
			provider.Message{Role: provider.RoleUser, Content: "user turn"},
			provider.Message{Role: provider.RoleAssistant, Content: "assistant reply"},
		)
	}
	s.State.Messages = msgs
	reg := testDummyRegistry(t)
	summary, err := CompactSessionHistory(context.Background(), s, reg, "dummy_a", &taijicfg.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(summary, "Offline compaction") && !strings.Contains(summary, "user turn") {
		t.Fatalf("summary=%q", summary)
	}
	if len(s.State.Messages) < 2 {
		t.Fatal("expected compacted messages retained")
	}
}

type fixedSummaryProvider struct {
	summary string
	err     error
}

func (p fixedSummaryProvider) ID() string   { return "fixed" }
func (p fixedSummaryProvider) Type() string { return "fixed" }
func (p fixedSummaryProvider) Complete(_ context.Context, _ provider.CompletionRequest) (*provider.CompletionResponse, error) {
	if p.err != nil {
		return nil, p.err
	}
	return &provider.CompletionResponse{Content: p.summary}, nil
}

func TestCompactSessionHistoryPreservesVisualTranscriptAndStats(t *testing.T) {
	root := t.TempDir()
	s, err := session.New(root, "s-vis", "fixed", "chat")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 8; i++ {
		s.State.Messages = append(s.State.Messages,
			provider.Message{Role: provider.RoleUser, Content: "user turn " + strings.Repeat("alpha ", 200)},
			provider.Message{Role: provider.RoleAssistant, Content: "assistant reply " + strings.Repeat("beta ", 200)},
		)
	}
	s.State.Stats.LastInputTokens = 42000
	reg := provider.NewStaticRegistry("fixed", map[string]provider.Provider{
		"fixed": fixedSummaryProvider{summary: "Summary: kept Wayland paths."},
	})

	res, err := CompactSessionHistoryWithOptions(context.Background(), s, reg, "fixed", &taijicfg.Config{}, "keep Wayland paths")
	if err != nil {
		t.Fatal(err)
	}
	if res.CompactedTurns != 5 {
		t.Fatalf("CompactedTurns=%d want=5", res.CompactedTurns)
	}
	if res.TokensBefore <= res.TokensAfter {
		t.Fatalf("expected token reduction: before=%d after=%d", res.TokensBefore, res.TokensAfter)
	}
	if s.State.Stats.LastInputTokens != 0 {
		t.Fatalf("expected LastInputTokens reset to 0 after compact, got %d", s.State.Stats.LastInputTokens)
	}
	if res.Focus != "keep Wayland paths" {
		t.Fatalf("Focus=%q", res.Focus)
	}
	if !strings.Contains(res.Summary, "Wayland") {
		t.Fatalf("expected summary to retain focus, got %q", res.Summary)
	}

	// Visual transcript must keep all 8 original turns + 1 compact divider = 9 turns.
	// With KeptRecentTurns=3, the divider sits at the bottom (index 8) where /compact ran.
	turns := session.TurnsFromMessages(s.State.Messages)
	if len(turns) != 9 {
		t.Fatalf("expected 9 visual turns (8 original + 1 divider), got %d", len(turns))
	}
	if turns[8].UserKind != "compact" {
		t.Fatalf("expected compact divider at index 8 (bottom of feed), got %#v", turns[8])
	}
	if turns[8].CompactStats == nil || turns[8].CompactStats.Turns != 5 || turns[8].CompactStats.KeptRecentTurns != 3 {
		t.Fatalf("expected CompactStats on divider, got %+v", turns[8].CompactStats)
	}
	if res.KeptRecentTurns != 3 {
		t.Fatalf("res.KeptRecentTurns=%d want=3", res.KeptRecentTurns)
	}
	if !strings.Contains(res.Label, "✦ Compacted · saved ") {
		t.Fatalf("expected divider label format, got %q", res.Label)
	}

	// Archived messages must be HiddenFromLLM; LLM context must only carry summary + 3 recent turns.
	llm := BuildLLMContext(s.State.Messages)
	if len(llm) != 6 {
		t.Fatalf("expected 6 LLM messages (3 recent turns with summary merged into first), got %d", len(llm))
	}
	if !strings.Contains(llm[0].Content, "Earlier conversation summary") {
		t.Fatalf("expected compact summary preserved in LLM context, got %q", llm[0].Content)
	}
	if strings.Contains(llm[0].Content, "<!-- taiji:compact") {
		t.Fatalf("compact HTML markers must not leak to LLM: %q", llm[0].Content)
	}
}

func TestDeterministicCompactSummaryWithFocus(t *testing.T) {
	out := deterministicCompactSummaryWithFocus([]session.ChatTurn{{User: "u", Assistant: "a"}}, "", "Wayland bug")
	if !strings.Contains(out, "Focus: Wayland bug") {
		t.Fatalf("expected focus line in offline summary, got %q", out)
	}
}

func TestCompactSessionHistoryCancelDoesNotMutateSession(t *testing.T) {
	root := t.TempDir()
	s, err := session.New(root, "s-cancel", "fixed", "chat")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 6; i++ {
		s.State.Messages = append(s.State.Messages,
			provider.Message{Role: provider.RoleUser, Content: "msg"},
			provider.Message{Role: provider.RoleAssistant, Content: "reply"},
		)
	}
	origLen := len(s.State.Messages)
	reg := provider.NewStaticRegistry("fixed", map[string]provider.Provider{
		"fixed": fixedSummaryProvider{err: context.Canceled},
	})
	if _, err := CompactSessionHistoryWithOptions(context.Background(), s, reg, "fixed", &taijicfg.Config{}, ""); err == nil {
		t.Fatal("expected cancel error")
	}
	if len(s.State.Messages) != origLen {
		t.Fatalf("canceled compact must not mutate session: got=%d want=%d", len(s.State.Messages), origLen)
	}
}

func TestCompactSessionHistorySecondCompactionOnlyCountsActive(t *testing.T) {
	root := t.TempDir()
	s, err := session.New(root, "s-two", "dummy", "chat")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 6; i++ {
		s.State.Messages = append(s.State.Messages,
			provider.Message{Role: provider.RoleUser, Content: "first batch user " + strings.Repeat("a", 80)},
			provider.Message{Role: provider.RoleAssistant, Content: "first batch asst " + strings.Repeat("b", 80)},
		)
	}
	reg := testDummyRegistry(t)
	res1, err := CompactSessionHistoryWithOptions(context.Background(), s, reg, "dummy_a", &taijicfg.Config{}, "")
	if err != nil {
		t.Fatal(err)
	}
	if res1.CompactedTurns != 3 {
		t.Fatalf("res1.CompactedTurns=%d want=3", res1.CompactedTurns)
	}

	for i := 0; i < 4; i++ {
		s.State.Messages = append(s.State.Messages,
			provider.Message{Role: provider.RoleUser, Content: "second batch user " + strings.Repeat("c", 80)},
			provider.Message{Role: provider.RoleAssistant, Content: "second batch asst " + strings.Repeat("d", 80)},
		)
	}
	res2, err := CompactSessionHistoryWithOptions(context.Background(), s, reg, "dummy_a", &taijicfg.Config{}, "")
	if err != nil {
		t.Fatal(err)
	}
	// Active turns before 2nd compact: 1 prior summary + 7 user turns -> keeping 3 leaves 4 user turns (+ prior summary).
	if res2.CompactedTurns != 4 {
		t.Fatalf("res2.CompactedTurns=%d want=4", res2.CompactedTurns)
	}

	turns := session.TurnsFromMessages(s.State.Messages)
	if len(turns) != 12 {
		t.Fatalf("expected 12 visual turns (10 original + 2 dividers), got %d", len(turns))
	}
	llm := BuildLLMContext(s.State.Messages)
	if len(llm) != 6 {
		t.Fatalf("expected 6 active LLM messages after 2nd compact, got %d", len(llm))
	}
}

type countingSummaryProvider struct {
	calls   int
	summary string
}

func (p *countingSummaryProvider) ID() string   { return "counting" }
func (p *countingSummaryProvider) Type() string { return "counting" }
func (p *countingSummaryProvider) Complete(_ context.Context, _ provider.CompletionRequest) (*provider.CompletionResponse, error) {
	p.calls++
	return &provider.CompletionResponse{Content: p.summary}, nil
}

func TestCompactSessionHistoryGuardsImmediateRecompaction(t *testing.T) {
	root := t.TempDir()
	s, err := session.New(root, "s-guard", "counting", "chat")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 6; i++ {
		s.State.Messages = append(s.State.Messages,
			provider.Message{Role: provider.RoleUser, Content: "user turn " + strings.Repeat("a", 80)},
			provider.Message{Role: provider.RoleAssistant, Content: "assistant reply " + strings.Repeat("b", 80)},
		)
	}
	prov := &countingSummaryProvider{summary: "Summary: kept context."}
	reg := provider.NewStaticRegistry("counting", map[string]provider.Provider{
		"counting": prov,
	})
	if _, err := CompactSessionHistoryWithOptions(context.Background(), s, reg, "counting", &taijicfg.Config{}, ""); err != nil {
		t.Fatal(err)
	}
	if prov.calls != 1 {
		t.Fatalf("expected 1 provider call on first compact, got %d", prov.calls)
	}
	msgCountAfterFirst := len(s.State.Messages)

	// Immediate re-compaction with no new turns must short-circuit without calling the provider.
	if _, err := CompactSessionHistoryWithOptions(context.Background(), s, reg, "counting", &taijicfg.Config{}, ""); err == nil {
		t.Fatal("expected immediate re-compaction to short-circuit with an error")
	} else if !errors.Is(err, ErrNothingToCompact) {
		t.Fatalf("expected ErrNothingToCompact, got %q", err.Error())
	}
	if prov.calls != 1 {
		t.Fatalf("immediate re-compaction must not invoke provider again, got %d calls", prov.calls)
	}
	if len(s.State.Messages) != msgCountAfterFirst {
		t.Fatalf("immediate re-compaction must not mutate messages: got=%d want=%d", len(s.State.Messages), msgCountAfterFirst)
	}
}

func TestShouldAutoCompactHistorySkipsHiddenMessages(t *testing.T) {
	limit := 100
	cfg := &taijicfg.Config{Agent: taijicfg.AgentConfig{MaxContextChars: &limit}}
	msgs := []provider.Message{
		{Role: provider.RoleUser, Content: strings.Repeat("x", 500), HiddenFromLLM: true},
		{Role: provider.RoleUser, Content: "short"},
	}
	if ShouldAutoCompactHistory(msgs, cfg) {
		t.Fatal("HiddenFromLLM messages must not trigger auto-compact")
	}
}
