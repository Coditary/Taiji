package session

import (
	"strings"
	"testing"
	"time"

	"github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/events"
	"github.com/coditary/taiji/internal/provider"
)

func TestPendingPermissionPersistenceAndExpiry(t *testing.T) {
	root := t.TempDir()
	sess, err := New(root, "s-perm", "local", "test")
	if err != nil {
		t.Fatal(err)
	}
	sess.State.Messages = append(sess.State.Messages, provider.Message{Role: "user", Content: "hello"})
	now := time.Now().UTC().Truncate(time.Second)

	// Medium-risk permission persists indefinitely (even after 48h).
	sess.State.PendingPermission = &PendingPermission{
		RequestID: "req-mem",
		ToolName:  "memory_remember",
		Action:    "memory_remember",
		Resource:  "Remember this fact",
		Target:    "insight",
		CreatedAt: now.Add(-48 * time.Hour),
	}
	if err := sess.Save(); err != nil {
		t.Fatal(err)
	}

	reloaded, err := Load(root, "s-perm")
	if err != nil {
		t.Fatal(err)
	}
	eff := reloaded.EffectivePendingPermission(now)
	if eff == nil || eff.RequestID != "req-mem" || eff.Target != "insight" {
		t.Fatalf("expected medium-risk permission to persist, got %#v", eff)
	}

	summary, err := loadSummary(sess.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if !summary.WaitingForPermission {
		t.Fatal("expected summary.WaitingForPermission = true")
	}

	entries, err := listSessionsForRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || !entries[0].WaitingForPermission {
		t.Fatalf("expected WaitingForPermission on entry, got %#v", entries)
	}

	sidebar := config.ProjectsSidebar{
		CurrentProject: root,
		CurrentSession: "s-perm",
		Folders: []config.ProjectSessions{{
			Root:     root,
			Name:     "test",
			Sessions: entries,
		}},
	}
	raw, err := MarshalSidebarJSON(sidebar)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(raw, `"waiting_for_permission":true`) {
		t.Fatalf("expected waiting_for_permission in sidebar JSON, got %s", raw)
	}

	// High-risk permission (EXEC/DELETE) expires after 24h.
	reloaded.State.PendingPermission = &PendingPermission{
		RequestID: "req-exec",
		ToolName:  "shell",
		Action:    "shell",
		Resource:  "rm -rf ./tmp",
		CreatedAt: now.Add(-25 * time.Hour),
	}
	if err := reloaded.Save(); err != nil {
		t.Fatal(err)
	}
	if got := reloaded.EffectivePendingPermission(now); got != nil {
		t.Fatalf("expected expired high-risk permission to be nil, got %#v", got)
	}
	expSummary, err := loadSummary(sess.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if expSummary.WaitingForPermission {
		t.Fatal("expected expired high-risk summary.WaitingForPermission = false")
	}

	// High-risk permission younger than 24h stays active.
	reloaded.State.PendingPermission.CreatedAt = now.Add(-23 * time.Hour)
	if err := reloaded.Save(); err != nil {
		t.Fatal(err)
	}
	if got := reloaded.EffectivePendingPermission(now); got == nil || got.RequestID != "req-exec" {
		t.Fatalf("expected fresh high-risk permission to stay active, got %#v", got)
	}

	if !IsHighRiskPermission("delete_file") || !IsHighRiskPermission("shell") || IsHighRiskPermission("memory_remember") {
		t.Fatal("unexpected IsHighRiskPermission classification")
	}

	// Clearing interrupted state on a paused permission turn restores a clean user message without "Canceled before response".
	reloaded.State.Messages = append(reloaded.State.Messages, provider.Message{
		Role:          provider.RoleUser,
		Content:       "Please save this memory",
		HiddenFromLLM: true,
		Interrupted:   true,
	})
	if !reloaded.ClearTrailingCanceledMarker() {
		t.Fatal("expected ClearTrailingCanceledMarker to return true")
	}
	last := reloaded.State.Messages[len(reloaded.State.Messages)-1]
	if last.HiddenFromLLM || last.Interrupted || last.IsError {
		t.Fatalf("expected clean resumed user message, got %#v", last)
	}
	// Ensure trailing user turn saved while paused on a pending permission has no Interrupted/IsError flag.
	reloaded.RecordPausedPermissionTurn("Save another memory", "local", "qwen", "medium")
	paused := reloaded.State.Messages[len(reloaded.State.Messages)-1]
	if paused.Role != provider.RoleUser || paused.Content != "Save another memory" || paused.Interrupted || paused.IsError || paused.HiddenFromLLM {
		t.Fatalf("expected clean paused user turn, got %#v", paused)
	}

	// While PendingPermission is active, hydrated turns must NOT show "⊘ Canceled before response" on the paused prompt.
	turns := TurnsWithActivity(reloaded.State.Messages, nil)
	if len(turns) == 0 || turns[len(turns)-1].TerminalNote != "⊘ Canceled before response" {
		t.Fatalf("expected base TurnsWithActivity to synthesize canceled note on unanswered user message, got %#v", turns)
	}
	reloaded.ApplyPendingPermissionToTurns(turns, now)
	if turns[len(turns)-1].TerminalNote != "" || turns[len(turns)-1].TerminalSeverity != "" {
		t.Fatalf("expected active pending permission to clear canceled note, got %#v", turns[len(turns)-1])
	}

	// On approve, PopTrailingPausedPermissionUser removes the unanswered user prompt and returns it
	// so the resumed run replaces it cleanly with zero "⊘ Canceled before response" orphan.
	popped := reloaded.PopTrailingPausedPermissionUser()
	if popped != "Save another memory" {
		t.Fatalf("expected popped paused prompt, got %q", popped)
	}
	afterPop := TurnsWithActivity(reloaded.State.Messages, nil)
	if len(afterPop) > 0 && afterPop[len(afterPop)-1].User == "Save another memory" {
		t.Fatalf("expected paused user turn to be popped before resume, got %#v", afterPop)
	}

	// Legacy interrupted paused turn is also popped cleanly on approve.
	reloaded.State.Messages = append(reloaded.State.Messages, provider.Message{
		Role:          provider.RoleUser,
		Content:       "Legacy paused prompt",
		HiddenFromLLM: true,
		Interrupted:   true,
	})
	if got := reloaded.PopTrailingPausedPermissionUser(); got != "Legacy paused prompt" {
		t.Fatalf("expected legacy paused prompt to pop cleanly, got %q", got)
	}

}

func TestDeniedPermissionTurnRendersAsStatusOnlyTreeLeaf(t *testing.T) {
	root := t.TempDir()
	sess, err := New(root, "s-denied", "local", "test")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	sess.State.Messages = append(sess.State.Messages,
		provider.Message{Role: provider.RoleUser, Content: "hello"},
		provider.Message{Role: provider.RoleAssistant, Content: "hi there"},
	)

	// On deny, RecordDeniedPermissionTurn keeps the prompt visible as a status-only tree leaf
	// (empty Assistant, TerminalNote "⊘ Permission denied (...)", severity "info") with preserved model
	// metadata and attached incomplete activity events, and hides both messages from future LLM context.
	sess.RecordPausedPermissionTurn("Delete tmp file", "local", "qwen", "medium")
	sess.RecordDeniedPermissionTurn("delete_file")
	deniedUser := sess.State.Messages[len(sess.State.Messages)-2]
	deniedReply := sess.State.Messages[len(sess.State.Messages)-1]
	if !deniedUser.HiddenFromLLM || !deniedReply.HiddenFromLLM || !deniedReply.Interrupted {
		t.Fatalf("expected denied turn pair to be HiddenFromLLM and reply Interrupted, got user=%#v reply=%#v", deniedUser, deniedReply)
	}
	if deniedReply.Provider != "local" || deniedReply.Model != "qwen" || deniedReply.ThinkingLevel != "medium" {
		t.Fatalf("expected denied reply to preserve model metadata, got %#v", deniedReply)
	}
	deniedEvents := []events.Event{
		{Type: events.TypeStep, Step: 1, Timestamp: now},
		{Type: events.TypeDone, Step: 1, Text: "hi there", Timestamp: now.Add(500 * time.Millisecond)},
		{Type: events.TypeStep, Step: 1, Timestamp: now.Add(time.Second)},
		{Type: events.TypeThought, Step: 1, Text: "Preparing delete", Timestamp: now.Add(2 * time.Second)},
	}
	deniedTurns := TurnsWithActivity(sess.State.Messages, deniedEvents)
	lastDenied := deniedTurns[len(deniedTurns)-1]
	if lastDenied.User != "Delete tmp file" || lastDenied.Assistant != "" ||
		lastDenied.TerminalNote != "⊘ Permission denied (delete_file)" || lastDenied.TerminalSeverity != "info" {
		t.Fatalf("expected status-only denied turn with terminal note, got %#v", lastDenied)
	}
	if lastDenied.Metrics == nil || lastDenied.Metrics.Model != "qwen" || lastDenied.Metrics.Provider != "local" {
		t.Fatalf("expected denied turn to preserve model metrics for tree header, got %#v", lastDenied.Metrics)
	}
	if len(lastDenied.Activity) == 0 {
		t.Fatalf("expected denied turn to keep incomplete activity tree events, got %#v", lastDenied)
	}

	// Legacy denied message persisted without Interrupted=true also renders as a status-only tree leaf.
	sess.State.Messages = append(sess.State.Messages,
		provider.Message{Role: provider.RoleUser, Content: "Remember fact", HiddenFromLLM: true},
		provider.Message{Role: provider.RoleAssistant, Content: "⊘ Permission denied (memory_remember)", HiddenFromLLM: true},
	)
	legacyTurns := TurnsWithActivity(sess.State.Messages, nil)
	lastLegacy := legacyTurns[len(legacyTurns)-1]
	if lastLegacy.Assistant != "" || lastLegacy.TerminalNote != "⊘ Permission denied (memory_remember)" || lastLegacy.TerminalSeverity != "info" {
		t.Fatalf("expected legacy denied message to render as status-only terminal note, got %#v", lastLegacy)
	}
}

func TestPendingQuestionPersistenceResumeAndSkip(t *testing.T) {
	root := t.TempDir()
	sess, err := New(root, "s-question", "local", "test")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	customTrue := true
	sess.State.PendingPermission = &PendingPermission{
		RequestID: "req-q-1",
		Kind:      "question",
		Action:    "ask_user",
		Question:  "Welches Risiko?",
		CreatedAt: now.Add(-72 * time.Hour),
		Questions: []PendingQuestion{{
			ID:       "q1",
			Header:   "Risiko",
			Question: "Welches Risiko?",
			Custom:   &customTrue,
			Options: []PendingQuestionOption{
				{Label: "Sauerteig nicht aktiv (Recommended)"},
				{Label: "Gärzeiten"},
			},
		}},
	}
	sess.RecordPausedPermissionTurn("Hilf mir beim Brot", "local", "qwen", "medium")
	if err := sess.Save(); err != nil {
		t.Fatal(err)
	}

	reloaded, err := Load(root, "s-question")
	if err != nil {
		t.Fatal(err)
	}
	eff := reloaded.EffectivePendingPermission(now)
	if eff == nil || !IsPendingQuestion(eff) || len(eff.Questions) != 1 || eff.Questions[0].Header != "Risiko" {
		t.Fatalf("expected pending question to persist indefinitely, got %#v", eff)
	}
	if len(eff.Questions[0].Options) != 2 || !eff.Questions[0].AllowsCustom() {
		t.Fatalf("expected options and custom=true to survive reload, got %#v", eff.Questions[0])
	}

	summary, err := loadSummary(sess.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if !summary.WaitingForPermission {
		t.Fatal("expected pending question to set summary.WaitingForPermission = true")
	}

	turns := TurnsWithActivity(reloaded.State.Messages, nil)
	reloaded.ApplyPendingPermissionToTurns(turns, now)
	if turns[len(turns)-1].TerminalNote != "" {
		t.Fatalf("expected active pending question to hide canceled marker, got %#v", turns[len(turns)-1])
	}

	resumed := FormatPendingQuestionResumePrompt(eff, "Hilf mir beim Brot", [][]string{{"Gärzeiten"}})
	if !strings.Contains(resumed, "Hilf mir beim Brot") || !strings.Contains(resumed, "Risiko") || !strings.Contains(resumed, "Gärzeiten") {
		t.Fatalf("unexpected resume prompt: %q", resumed)
	}

	// Skipping a restored question produces a status-only leaf hidden from LLM context.
	reloaded.RecordSkippedQuestionTurn()
	skippedTurns := TurnsWithActivity(reloaded.State.Messages, nil)
	last := skippedTurns[len(skippedTurns)-1]
	if last.User != "Hilf mir beim Brot" || last.Assistant != "" ||
		last.TerminalNote != "⊘ Question skipped" || last.TerminalSeverity != "info" {
		t.Fatalf("expected skipped question status-only leaf, got %#v", last)
	}
	lastMsg := reloaded.State.Messages[len(reloaded.State.Messages)-1]
	if !lastMsg.HiddenFromLLM || !lastMsg.Interrupted {
		t.Fatalf("expected skipped question marker hidden from LLM, got %#v", lastMsg)
	}
}

func TestResumedQuestionAnswerSplitsOutOfUserMessageIntoTreeNote(t *testing.T) {
	raw := "mach nochmal, diesmal nur eine\n\n[Answer to previous question]\n- Größtes Risiko: Ich verplane die Gärzeiten"
	userText, qaNote, ok := SplitPendingQuestionResumePrompt(raw)
	if !ok {
		t.Fatal("expected SplitPendingQuestionResumePrompt to match")
	}
	if userText != "mach nochmal, diesmal nur eine" {
		t.Fatalf("unexpected userText: %q", userText)
	}
	if qaNote != "Question Größtes Risiko → Ich verplane die Gärzeiten" {
		t.Fatalf("unexpected qaNote: %q", qaNote)
	}

	// Multiple answers become separate chronological "Question ..." lines.
	multiRaw := "hilf weiter\n\n[Answer to previous question]\n- Nächster Schritt: Einkaufsliste\n- Back-Zeit: Nächste Woche"
	_, multiNote, ok := SplitPendingQuestionResumePrompt(multiRaw)
	if !ok {
		t.Fatal("expected multi-answer prompt to match")
	}
	wantMulti := "Question Nächster Schritt → Einkaufsliste\nQuestion Back-Zeit → Nächste Woche"
	if multiNote != wantMulti {
		t.Fatalf("unexpected multiNote:\ngot:  %q\nwant: %q", multiNote, wantMulti)
	}

	msgs := []provider.Message{
		{Role: provider.RoleUser, Content: raw},
		{Role: provider.RoleAssistant, Content: "Perfekt, danke!"},
	}
	turns := TurnsWithActivity(msgs, nil)
	if len(turns) != 1 {
		t.Fatalf("expected 1 turn, got %d: %#v", len(turns), turns)
	}
	if turns[0].User != "mach nochmal, diesmal nur eine" {
		t.Fatalf("expected clean user prompt without marker, got %q", turns[0].User)
	}
	if strings.Contains(turns[0].User, "Answer to previous question") {
		t.Fatalf("raw marker leaked into user message: %q", turns[0].User)
	}
	if turns[0].TerminalNote != "Question Größtes Risiko → Ich verplane die Gärzeiten" {
		t.Fatalf("expected Q&A note on turn, got %#v", turns[0])
	}
	if turns[0].Assistant != "Perfekt, danke!" {
		t.Fatalf("expected assistant reply preserved, got %#v", turns[0])
	}

	// Never merge two identical user messages if an assistant/tool message occurred in between.
	interleaved := []provider.Message{
		{Role: provider.RoleUser, Content: "nochmal"},
		{Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{{ID: "c1", Name: "ask_user", Args: "{}"}}},
		{Role: provider.RoleUser, Content: "nochmal"},
		{Role: provider.RoleAssistant, Content: "erledigt"},
	}
	splitTurns := TurnsWithActivity(interleaved, nil)
	if len(splitTurns) != 2 {
		t.Fatalf("expected intermediate tool call to prevent merging user messages, got %d: %#v", len(splitTurns), splitTurns)
	}

	// Proxy tool_search wrapping ask_user also prevents merging AND unwraps in hydrated activity.
	wrappedArgs := `{"name":"ask_user","args_json":"{\"questions\":[{\"header\":\"Nächster Schritt\",\"question\":\"Was nun?\"}]}"}`
	proxyInterleaved := []provider.Message{
		{Role: provider.RoleUser, Content: "nochmal"},
		{Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{{ID: "c2", Name: "tool_search", Args: wrappedArgs}}},
		{Role: provider.RoleUser, Content: "nochmal"},
		{Role: provider.RoleAssistant, Content: "erledigt"},
	}
	proxyTurns := TurnsWithActivity(proxyInterleaved, nil)
	if len(proxyTurns) != 2 {
		t.Fatalf("expected tool_search(ask_user) to prevent merging user messages, got %d: %#v", len(proxyTurns), proxyTurns)
	}

	proxyMsgs := []provider.Message{
		{Role: provider.RoleUser, Content: "plan das brot"},
		{Role: provider.RoleAssistant, Content: "Alles klar!"},
	}
	now := time.Now().UTC()
	proxyEvents := []events.Event{
		{Type: events.TypeStep, Step: 1, Timestamp: now},
		{Type: events.TypeToolCall, Step: 1, ToolID: "t1", ToolName: "tool_search", Args: wrappedArgs, Timestamp: now},
		{Type: events.TypeObservation, Step: 1, ToolID: "t1", ToolName: "tool_search", Text: `User has answered your questions: "Was nun?"="Einkaufsliste". Continue with these answers in mind.`, Timestamp: now},
		{Type: events.TypeDone, Step: 1, Text: "Alles klar!", Timestamp: now},
	}
	hydrated := TurnsWithActivity(proxyMsgs, proxyEvents)
	if len(hydrated) != 1 || len(hydrated[0].Activity) != 2 {
		t.Fatalf("expected 2 unwrapped activity events, got %#v", hydrated)
	}
	for _, ev := range hydrated[0].Activity {
		if ev.ToolName != "ask_user" || !ev.IsAskUser {
			t.Fatalf("expected unwrapped ask_user event, got %#v", ev)
		}
	}
	if strings.Contains(hydrated[0].Activity[0].Args, `"tool_search"`) || strings.Contains(hydrated[0].Activity[0].Args, `"args_json"`) {
		t.Fatalf("expected unwrapped inner args JSON, got %q", hydrated[0].Activity[0].Args)
	}
}

func TestResumedQuestionTurnKeepsActivityStepsAndDeduplicatesQuestionNote(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	resumedUser := "Back-Test\n\n[Answer to previous question]\n- Back-Test: Welche Fehler machen Anfänger am häufigsten?"
	msgs := []provider.Message{
		{Role: provider.RoleUser, Content: resumedUser, Timestamp: now},
		{Role: provider.RoleAssistant, Content: "Hier sind die Tipps.", Timestamp: now.Add(10 * time.Second)},
	}
	wrappedArgs := `{"name":"ask_user","args_json":"{\"questions\":[{\"header\":\"Anfänger-Fehler\",\"question\":\"Welche Fehler?\"}]}"}`
	evts := []events.Event{
		{Type: events.TypeStep, Step: 1, Timestamp: now},
		{Type: events.TypeToolCall, Step: 1, ToolID: "r1", ToolName: "read_file", Args: `{"path":"guide.md"}`, Timestamp: now},
		{Type: events.TypeObservation, Step: 1, ToolID: "r1", ToolName: "read_file", Text: "ok", DurationMs: 50, Timestamp: now},
		{Type: events.TypeToolCall, Step: 1, ToolID: "q1", ToolName: "tool_search", Args: wrappedArgs, Timestamp: now},
		{Type: events.TypeObservation, Step: 1, ToolID: "q1", ToolName: "tool_search", Text: `User has answered your questions: "Welche Fehler?"="Sauerteig ist nicht aktiv genug". Continue with these answers in mind.`, DurationMs: 9500, Timestamp: now.Add(9500 * time.Millisecond)},
		{Type: events.TypeDone, Step: 1, Text: "Hier sind die Tipps.", Timestamp: now.Add(10 * time.Second)},
		{Type: events.TypeTurnMetrics, Step: 1, Data: map[string]any{"total_duration_ms": int64(10000), "steps": 1}, Timestamp: now.Add(10 * time.Second)},
	}

	turns := TurnsWithActivity(msgs, evts)
	if len(turns) != 1 {
		t.Fatalf("expected 1 turn, got %d: %#v", len(turns), turns)
	}
	turn := turns[0]
	if turn.User != "Back-Test" {
		t.Fatalf("expected clean user text, got %q", turn.User)
	}
	if len(turn.Activity) != 4 {
		t.Fatalf("expected completed resumed turn to keep all 4 activity events (read_file + unwrapped ask_user), got %d: %#v", len(turn.Activity), turn.Activity)
	}
	if turn.Metrics == nil || turn.Metrics.Steps != 1 {
		t.Fatalf("expected turn metrics with Steps=1 preserved, got %#v", turn.Metrics)
	}
	if turn.TerminalNote != "" {
		t.Fatalf("expected duplicate Question terminal note cleared when activity already has ask_user observation, got %q", turn.TerminalNote)
	}
}

func TestApplyPendingPermissionStripsCanceledAskUserActivity(t *testing.T) {
	root := t.TempDir()
	sess, err := New(root, "s-paused-q", "local", "test")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	sess.State.PendingPermission = &PendingPermission{
		RequestID: "req-paused-1",
		Kind:      "question",
		Action:    "ask_user",
		Question:  "Was nun?",
		CreatedAt: now,
		Questions: []PendingQuestion{{Header: "Nächster Schritt", Question: "Was nun?"}},
	}
	sess.RecordPausedPermissionTurn("Hilf mir", "local", "qwen", "medium")
	evts := []events.Event{
		{Type: events.TypeStep, Step: 1, Timestamp: now},
		{Type: events.TypeToolCall, Step: 1, ToolID: "r1", ToolName: "read_file", Args: `{"path":"a.md"}`, Timestamp: now},
		{Type: events.TypeObservation, Step: 1, ToolID: "r1", ToolName: "read_file", Text: "ok", DurationMs: 20, Timestamp: now},
		{Type: events.TypeToolCall, Step: 1, ToolID: "q1", ToolName: "ask_user", Args: `{"questions":[{"header":"Nächster Schritt","question":"Was nun?"}]}`, Timestamp: now},
		{Type: events.TypeObservation, Step: 1, ToolID: "q1", ToolName: "ask_user", Text: "error: context canceled", DurationMs: 5000, IsAskUser: true, Timestamp: now.Add(5 * time.Second)},
	}
	turns := TurnsWithActivity(sess.State.Messages, evts)
	sess.ApplyPendingPermissionToTurns(turns, now)

	last := turns[len(turns)-1]
	if last.TerminalNote != "" {
		t.Fatalf("expected canceled note cleared, got %q", last.TerminalNote)
	}
	for _, ev := range last.Activity {
		if ev.IsAskUser || ev.ToolName == "ask_user" {
			t.Fatalf("expected shutdown-canceled ask_user event stripped while question is pending, got %#v", last.Activity)
		}
	}
	if len(last.Activity) != 2 {
		t.Fatalf("expected non-ask_user read_file call+obs kept (2 events), got %#v", last.Activity)
	}
}
