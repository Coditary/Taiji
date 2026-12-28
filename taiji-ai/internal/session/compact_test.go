package session

import (
	"context"
	"strings"
	"testing"

	"github.com/coditary/taiji/internal/events"
	"github.com/coditary/taiji/internal/provider"
)

func TestCompactUserMessageRoundTrip(t *testing.T) {
	raw := FormatCompactUserMessage("did things\nand stuff")
	if !IsCompactUserMessage(raw) {
		t.Fatal("expected compact marker")
	}
	body, ok := ParseCompactUserMessage(raw)
	if !ok || body != "did things\nand stuff" {
		t.Fatalf("body = %q ok=%v", body, ok)
	}
}

func TestCompactUserMessageWithStatsRoundTrip(t *testing.T) {
	meta := CompactStats{
		Turns:        18,
		TokensBefore: 42100,
		TokensAfter:  6400,
		Focus:        "keep file paths",
	}
	raw := FormatCompactUserMessageWithStats("did things\nand stuff", meta)
	if !IsCompactUserMessage(raw) {
		t.Fatal("expected compact marker")
	}
	body, got, ok := ParseCompactUserMessageWithStats(raw)
	if !ok || body != "did things\nand stuff" {
		t.Fatalf("body=%q ok=%v", body, ok)
	}
	if got == nil || got.Turns != 18 || got.TokensBefore != 42100 || got.TokensAfter != 6400 || got.Focus != "keep file paths" {
		t.Fatalf("got stats=%+v want=%+v", got, meta)
	}
	if label := got.FormatLabel(); label != "Compacted 18 turns: 42.1k → 6.4k tok" {
		t.Fatalf("label=%q", label)
	}
	single := CompactStats{Turns: 1, TokensBefore: 900, TokensAfter: 400}
	if label := single.FormatLabel(); label != "Compacted 1 turn: 900 → 400 tok" {
		t.Fatalf("single label=%q", label)
	}
}

func TestCompactDividerLabelIncludesPctAndDuration(t *testing.T) {
	s := CompactStats{
		Turns:        12,
		TokensBefore: 5500,
		TokensAfter:  940,
		DurationMs:   3820,
	}
	want := "✦ Compacted · saved 4.6k tok (-83%) · 3.8s"
	if got := s.FormatDividerLabel(); got != want {
		t.Fatalf("got=%q want=%q", got, want)
	}
	noDur := CompactStats{Turns: 4, TokensBefore: 4000, TokensAfter: 1000}
	if got := noDur.FormatDividerLabel(); got != "✦ Compacted · saved 3.0k tok (-75%)" {
		t.Fatalf("noDur=%q", got)
	}
	zeroSaved := CompactStats{Turns: 1, TokensBefore: 500, TokensAfter: 500, DurationMs: 2000}
	if got := zeroSaved.FormatDividerLabel(); got != "✦ Compacted · saved 0 tok (0%) · 2.0s" {
		t.Fatalf("zeroSaved=%q", got)
	}
}

func TestTurnsFromMessagesDefersCompactDividerByKeptRecentTurns(t *testing.T) {
	meta := CompactStats{Turns: 3, TokensBefore: 5500, TokensAfter: 940, KeptRecentTurns: 3}
	msgs := []provider.Message{
		{Role: provider.RoleUser, Content: "u0"}, {Role: provider.RoleAssistant, Content: "a0"},
		{Role: provider.RoleUser, Content: "u1"}, {Role: provider.RoleAssistant, Content: "a1"},
		{Role: provider.RoleUser, Content: "u2"}, {Role: provider.RoleAssistant, Content: "a2"},
		{Role: provider.RoleUser, Content: FormatCompactUserMessageWithStats("sum1", meta)},
		{Role: provider.RoleUser, Content: "u3"}, {Role: provider.RoleAssistant, Content: "a3"},
		{Role: provider.RoleUser, Content: "u4"}, {Role: provider.RoleAssistant, Content: "a4"},
		{Role: provider.RoleUser, Content: "u5"}, {Role: provider.RoleAssistant, Content: "a5"},
		{Role: provider.RoleUser, Content: "u6"}, {Role: provider.RoleAssistant, Content: "a6"},
	}
	turns := TurnsFromMessages(msgs)
	if len(turns) != 8 {
		t.Fatalf("turns=%d want=8", len(turns))
	}
	if turns[6].UserKind != "compact" || turns[6].User != "sum1" {
		t.Fatalf("expected compact divider right after u5 (index 6), got index 6=%#v", turns[6])
	}
	if turns[7].User != "u6" {
		t.Fatalf("expected u6 after compact divider, got %#v", turns[7])
	}
}

func TestEstimateActiveMessagesTokensSkipsHidden(t *testing.T) {
	msgs := []provider.Message{
		{Role: provider.RoleUser, Content: strings.Repeat("old ", 100), HiddenFromLLM: true},
		{Role: provider.RoleUser, Content: "new"},
	}
	allTok := EstimateMessagesTokens(msgs)
	activeTok := EstimateActiveMessagesTokens(msgs)
	if activeTok >= allTok {
		t.Fatalf("expected activeTok (%d) < allTok (%d)", activeTok, allTok)
	}
	if activeTok != EstimateMessagesTokens(msgs[1:]) {
		t.Fatalf("activeTok=%d want=%d", activeTok, EstimateMessagesTokens(msgs[1:]))
	}
}

func TestTurnsFromMessagesCompactWithStats(t *testing.T) {
	meta := CompactStats{Turns: 4, TokensBefore: 12000, TokensAfter: 2500}
	turns := TurnsFromMessages([]provider.Message{
		{Role: provider.RoleUser, Content: FormatCompactUserMessageWithStats("earlier", meta)},
		{Role: provider.RoleUser, Content: "hello"},
		{Role: provider.RoleAssistant, Content: "hi"},
	})
	if len(turns) != 2 {
		t.Fatalf("turns = %d", len(turns))
	}
	if turns[0].UserKind != "compact" || turns[0].User != "earlier" {
		t.Fatalf("first = %#v", turns[0])
	}
	if turns[0].CompactStats == nil || turns[0].CompactStats.Turns != 4 || turns[0].CompactStats.TokensBefore != 12000 {
		t.Fatalf("expected compact stats on turn, got %+v", turns[0].CompactStats)
	}
}

func TestAlignEventGroupsSkipsCompactTurn(t *testing.T) {
	turns := []ChatTurn{
		{User: "summary", UserKind: "compact"},
		{User: "q", Assistant: "a"},
	}
	groups := [][]events.Event{
		{{Type: events.TypeDone, Text: ""}},
	}
	aligned := alignEventGroupsToTurns(turns, groups)
	if len(aligned[0]) != 0 {
		t.Fatalf("compact turn must not consume event group, got %+v", aligned[0])
	}
	if len(aligned[1]) != 1 {
		t.Fatalf("expected reply turn to receive event group, got %+v", aligned[1])
	}
}

type capturePromptProvider struct {
	lastReq provider.CompletionRequest
}

func (c *capturePromptProvider) ID() string   { return "capture" }
func (c *capturePromptProvider) Type() string { return "capture" }
func (c *capturePromptProvider) Complete(_ context.Context, req provider.CompletionRequest) (*provider.CompletionResponse, error) {
	c.lastReq = req
	return &provider.CompletionResponse{Content: "Focused summary"}, nil
}

func TestGenerateCompactSummaryWithFocusIncludesInstructions(t *testing.T) {
	capProv := &capturePromptProvider{}
	reg := provider.NewStaticRegistry("capture", map[string]provider.Provider{
		"capture": capProv,
	})

	summary, err := GenerateCompactSummaryWithFocus(context.Background(), reg, "capture", "User: hi\nAssistant: hello", "focus on Wayland bug and keep file paths")
	if err != nil {
		t.Fatal(err)
	}
	if summary != "Focused summary" {
		t.Fatalf("summary=%q", summary)
	}
	if len(capProv.lastReq.Messages) < 2 {
		t.Fatalf("expected system+user messages, got %d", len(capProv.lastReq.Messages))
	}
	prompt := capProv.lastReq.Messages[1].Content
	if !strings.Contains(prompt, "focus on Wayland bug and keep file paths") {
		t.Fatalf("expected focus instructions in prompt, got %q", prompt)
	}
}

func TestTurnsFromMessagesCompact(t *testing.T) {
	turns := TurnsFromMessages([]provider.Message{
		{Role: provider.RoleUser, Content: FormatCompactUserMessage("earlier")},
		{Role: provider.RoleUser, Content: "hello"},
		{Role: provider.RoleAssistant, Content: "hi"},
	})
	if len(turns) != 2 {
		t.Fatalf("turns = %d", len(turns))
	}
	if turns[0].UserKind != "compact" || turns[0].User != "earlier" {
		t.Fatalf("first = %#v", turns[0])
	}
	if turns[1].User != "hello" || turns[1].Assistant != "hi" {
		t.Fatalf("second = %#v", turns[1])
	}
}

func TestChatTurnsToMessagesCompact(t *testing.T) {
	msgs := ChatTurnsToMessages([]ChatTurn{
		{User: "summary text", UserKind: "compact"},
		{User: "q", Assistant: "a"},
	})
	if len(msgs) != 3 {
		t.Fatalf("msgs = %d", len(msgs))
	}
	if !IsCompactUserMessage(msgs[0].Content) {
		t.Fatalf("first content = %q", msgs[0].Content)
	}
	if !strings.Contains(msgs[0].Content, "summary text") {
		t.Fatalf("missing summary: %q", msgs[0].Content)
	}
}
