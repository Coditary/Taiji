package session

import (
	"testing"
	"time"

	"github.com/coditary/taiji/internal/events"
	"github.com/coditary/taiji/internal/provider"
)

func TestSearchAllFiltersAndFullText(t *testing.T) {
	chatsRoot := t.TempDir()
	folderRoot := t.TempDir()
	projRoot := t.TempDir()

	now := time.Now().UTC()
	old := now.Add(-10 * 24 * time.Hour)

	makeSess := func(root, id, name, model, userMsg, assistantMsg string, updated time.Time) {
		t.Helper()
		s, err := New(root, id, "llama-local", "chat")
		if err != nil {
			t.Fatalf("new session: %v", err)
		}
		s.State.Name = name
		s.State.Settings.Model = model
		s.State.CreatedAt = old
		s.State.UpdatedAt = updated
		s.State.Messages = []provider.Message{
			{Role: provider.RoleUser, Content: userMsg},
			{Role: provider.RoleAssistant, Content: assistantMsg},
		}
		if err := s.Save(); err != nil {
			t.Fatalf("save session: %v", err)
		}
	}

	makeSess(chatsRoot, "c-1", "Quick Note", "gemma4_26b", "Check docker compose logs", "Sure, here are the docker logs.", now)
	makeSess(folderRoot, "f-1", "Server Setup", "qwen3-coder", "Configure pipewire echo cancel", "Enabled module-echo-cancel.", now.Add(-2*time.Hour))
	makeSess(projRoot, "p-1", "Old Archive", "llama3-8b", "Legacy migration notes", "Migration done.", old)

	roots := []SearchRoot{
		{DiskRoot: chatsRoot, DisplayRoot: "user:chats", GroupName: "CHATS", Domain: "chats"},
		{DiskRoot: folderRoot, DisplayRoot: folderRoot, GroupName: "Leodoras", Domain: "folders"},
		{DiskRoot: projRoot, DisplayRoot: projRoot, GroupName: "TaijiCore", Domain: "projects"},
	}

	// 1. Full-text content match returns snippet centered around keyword.
	hits, err := SearchAll(roots, "docker", "f-1", nil, 20)
	if err != nil {
		t.Fatalf("SearchAll docker: %v", err)
	}
	if len(hits) != 1 || hits[0].SessionID != "c-1" || hits[0].MatchKind != "content" {
		t.Fatalf("expected 1 content hit c-1, got %+v", hits)
	}
	if hits[0].Domain != "chats" || hits[0].GroupName != "CHATS" {
		t.Fatalf("unexpected domain metadata: %+v", hits[0])
	}

	// 2. Fuzzy title match across folders.
	hits, err = SearchAll(roots, "srvset", "f-1", nil, 20)
	if err != nil {
		t.Fatalf("SearchAll fuzzy: %v", err)
	}
	if len(hits) != 1 || hits[0].SessionID != "f-1" || hits[0].MatchKind != "title" {
		t.Fatalf("expected fuzzy title hit f-1, got %+v", hits)
	}

	// 3. Domain filter f:leo matches Leodoras folder.
	hits, err = SearchAll(roots, "f:leo", "f-1", nil, 20)
	if err != nil {
		t.Fatalf("SearchAll f:leo: %v", err)
	}
	if len(hits) != 1 || hits[0].SessionID != "f-1" {
		t.Fatalf("expected f-1 for f:leo, got %+v", hits)
	}

	// 4. Domain filter p:taiji matches TaijiCore project.
	hits, err = SearchAll(roots, "p:taiji", "f-1", nil, 20)
	if err != nil {
		t.Fatalf("SearchAll p:taiji: %v", err)
	}
	if len(hits) != 1 || hits[0].SessionID != "p-1" {
		t.Fatalf("expected p-1 for p:taiji, got %+v", hits)
	}

	// 5. Model filter m:gemma matches gemma4_26b session.
	hits, err = SearchAll(roots, "m:gemma", "f-1", nil, 20)
	if err != nil {
		t.Fatalf("SearchAll m:gemma: %v", err)
	}
	if len(hits) != 1 || hits[0].SessionID != "c-1" {
		t.Fatalf("expected c-1 for m:gemma, got %+v", hits)
	}

	// 6. Active filter is:active matches currentSessionID (or runningIDs).
	hits, err = SearchAll(roots, "is:active", "f-1", map[string]bool{"c-1": true}, 20)
	if err != nil {
		t.Fatalf("SearchAll is:active: %v", err)
	}
	if len(hits) != 2 {
		t.Fatalf("expected 2 active hits (f-1, c-1), got %+v", hits)
	}

	// 7. Recency filter t:today and t:7d exclude 10d-old session.
	hits, err = SearchAll(roots, "t:today", "f-1", nil, 20)
	if err != nil {
		t.Fatalf("SearchAll t:today: %v", err)
	}
	if len(hits) != 2 {
		t.Fatalf("expected 2 hits for t:today, got %+v", hits)
	}
	hits, err = SearchAll(roots, "t:7d", "f-1", nil, 20)
	if err != nil {
		t.Fatalf("SearchAll t:7d: %v", err)
	}
	if len(hits) != 2 {
		t.Fatalf("expected 2 hits for t:7d, got %+v", hits)
	}

	// 8. Empty query lists recent sessions sorted newest first.
	hits, err = SearchAll(roots, "", "f-1", nil, 20)
	if err != nil {
		t.Fatalf("SearchAll empty: %v", err)
	}
	if len(hits) != 3 || hits[0].SessionID != "c-1" || hits[2].SessionID != "p-1" {
		t.Fatalf("expected [c-1, f-1, p-1], got %+v", hits)
	}
}

func TestSearchAllResolvesActualModelFromTurnEventsAndConfig(t *testing.T) {
	root := t.TempDir()
	now := time.Now().UTC()

	// Session with empty Settings.Model and provider "llama-local",
	// whose actual generated model is recorded in events.jsonl turn_metrics.
	s1, err := New(root, "ev-1", "llama-local", "chat")
	if err != nil {
		t.Fatalf("new s1: %v", err)
	}
	s1.State.UpdatedAt = now
	s1.State.Messages = []provider.Message{
		{Role: provider.RoleUser, Content: "hello"},
		{Role: provider.RoleAssistant, Content: "hi there"},
	}
	if err := s1.Save(); err != nil {
		t.Fatalf("save s1: %v", err)
	}
	if err := s1.Events.Emit(events.Event{
		Type:      events.TypeTurnMetrics,
		SessionID: s1.State.ID,
		Timestamp: now,
		Data: map[string]any{
			"total_duration_ms": 1200,
			"provider":          "llama-local",
			"model":             "gemma4_26b-128k",
			"thinking_level":    "high",
		},
	}); err != nil {
		t.Fatalf("write event: %v", err)
	}

	// Legacy session without turn_metrics model, resolved via root.ProviderModels map.
	s2, err := New(root, "leg-1", "llama-local", "chat")
	if err != nil {
		t.Fatalf("new s2: %v", err)
	}
	s2.State.UpdatedAt = now.Add(-time.Minute)
	s2.State.Messages = []provider.Message{
		{Role: provider.RoleUser, Content: "legacy"},
		{Role: provider.RoleAssistant, Content: "response"},
	}
	if err := s2.Save(); err != nil {
		t.Fatalf("save s2: %v", err)
	}

	roots := []SearchRoot{
		{
			DiskRoot:       root,
			DisplayRoot:    root,
			GroupName:      "Demo",
			Domain:         "folders",
			ProviderModels: map[string]string{"llama-local": "qwen3-coder-30b"},
		},
	}

	hits, err := SearchAll(roots, "m:gemma", "", nil, 20)
	if err != nil {
		t.Fatalf("SearchAll m:gemma: %v", err)
	}
	if len(hits) != 1 || hits[0].SessionID != "ev-1" || hits[0].Model != "gemma4_26b-128k" || hits[0].Provider != "llama-local" {
		t.Fatalf("expected ev-1 with model gemma4_26b-128k, got %+v", hits)
	}

	hits, err = SearchAll(roots, "m:qwen3", "", nil, 20)
	if err != nil {
		t.Fatalf("SearchAll m:qwen3: %v", err)
	}
	if len(hits) != 1 || hits[0].SessionID != "leg-1" || hits[0].Model != "qwen3-coder-30b" {
		t.Fatalf("expected leg-1 with fallback configured model qwen3-coder-30b, got %+v", hits)
	}

	// Verify metricsFromData keeps provider, model, and thinking_level.
	m := metricsFromData(map[string]any{
		"total_duration_ms": 500,
		"provider":          "llama-local",
		"model":             "gemma4_26b-128k",
		"thinking_level":    "medium",
	})
	if m == nil || m.Provider != "llama-local" || m.Model != "gemma4_26b-128k" || m.ThinkingLevel != "medium" {
		t.Fatalf("unexpected TurnMetrics metadata: %+v", m)
	}
}

func TestGroupEventsByTurnSplitsAfterErrorTurn(t *testing.T) {
	all := []events.Event{
		{Type: events.TypeStep, Step: 1, Text: "step 1"},
		{Type: events.TypeError, Step: 1, Text: "boom"},
		{Type: events.TypeStep, Step: 1, Text: "step 1"},
		{Type: events.TypeDone, Step: 1, Text: "ok"},
		{Type: events.TypeTurnMetrics, Step: 1, Data: map[string]any{
			"total_duration_ms": 500,
			"provider":          "llama",
			"model":             "gemma4_26b",
		}},
	}
	groups := groupEventsByTurn(all)
	if len(groups) != 2 {
		t.Fatalf("expected 2 turn groups after error turn, got %d", len(groups))
	}
	m := metricsFromEvents(groups[1])
	if m == nil || m.Model != "gemma4_26b" || m.Provider != "llama" {
		t.Fatalf("expected turn 2 metrics gemma4_26b, got %+v", m)
	}
}
