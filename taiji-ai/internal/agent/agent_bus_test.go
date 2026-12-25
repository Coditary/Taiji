package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/events"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/tools"
)

func TestAgentBusSendDrainResolveAndHopLimit(t *testing.T) {
	bus := NewAgentBus()
	if err := bus.Send("Taiji", "Researcher:1", "hello", 0); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if err := bus.Send("Researcher:1", "Taiji", "reply", 1); err != nil {
		t.Fatalf("Send reply: %v", err)
	}
	if got := ResolveAgentTarget("parent", "Researcher:1", "Taiji", "Taiji"); got != "Taiji" {
		t.Fatalf("resolve parent=%q want Taiji", got)
	}
	msgs := bus.Drain("Researcher:1")
	if len(msgs) != 1 || msgs[0].From != "Taiji" || msgs[0].Text != "hello" {
		t.Fatalf("unexpected drained msgs: %+v", msgs)
	}
	if err := bus.Send("A", "B", "too deep", MaxAgentHops); err == nil {
		t.Fatal("expected hop limit error when hop >= MaxAgentHops")
	}
}

func TestSendMessageToolQueuesAndEmitsEvent(t *testing.T) {
	bus := NewAgentBus()
	reg := tools.NewRegistry()
	EnableSendMessage(reg)

	tool, ok := reg.Get(sendMessageToolName)
	if !ok {
		t.Fatal("missing send_message tool")
	}
	var seen []events.Event
	ctx := WithAgentBus(context.Background(), bus)
	ctx = WithAgentID(ctx, "Researcher:1")
	ctx = WithEventEmitter(ctx, func(ev events.Event) { seen = append(seen, ev) })

	out, err := tool.Run(ctx, map[string]any{"to": "Taiji", "message": "Found the bug"})
	if err != nil {
		t.Fatalf("send_message failed: %v", err)
	}
	if !strings.Contains(out, "Taiji") {
		t.Fatalf("unexpected output: %q", out)
	}
	drained := bus.Drain("Taiji")
	if len(drained) != 1 || drained[0].From != "Researcher:1" || drained[0].Text != "Found the bug" {
		t.Fatalf("unexpected bus messages: %+v", drained)
	}
	sawEvent := false
	for _, ev := range seen {
		if ev.Type == events.TypeAgentMessage && ev.Data != nil {
			if ev.Data["from"] == "Researcher:1" && ev.Data["to"] == "Taiji" && ev.Text == "Found the bug" {
				sawEvent = true
			}
		}
	}
	if !sawEvent {
		t.Fatalf("expected TypeAgentMessage event, got %+v", seen)
	}
}

type slowProvider struct {
	id    string
	delay time.Duration
	reply string
}

func (p *slowProvider) ID() string   { return p.id }
func (p *slowProvider) Type() string { return "mock" }
func (p *slowProvider) Complete(_ context.Context, _ provider.CompletionRequest) (*provider.CompletionResponse, error) {
	time.Sleep(p.delay)
	return &provider.CompletionResponse{Content: p.reply, FinishReason: "stop"}, nil
}

func TestDelegateTaskAsyncReturnsImmediatelyAndDeliversResultToBus(t *testing.T) {
	dir := t.TempDir()
	sess, err := session.New(dir, "chat", "s", "goal")
	if err != nil {
		t.Fatal(err)
	}
	bus := NewAgentBus()
	prov := &slowProvider{id: "s", delay: 120 * time.Millisecond, reply: "async finished"}
	providers := provider.NewStaticRegistry("s", map[string]provider.Provider{"s": prov})
	reg := tools.NewRegistry()
	EnableDelegateTask(reg, DelegateTaskConfig{
		Providers: providers,
		MainTools: reg,
		Config:    &taijicfg.Config{Root: dir},
		WorkDir:   dir,
	})
	tool, _ := reg.Get(delegateTaskToolName)

	ctx := session.WithActiveSession(context.Background(), sess)
	ctx = WithAgentBus(ctx, bus)
	ctx = WithAgentID(ctx, "Taiji")

	start := time.Now()
	out, err := tool.Run(ctx, map[string]any{
		"prompt":         "do background work",
		"agent":          "Worker",
		"execution_mode": "async",
		"persistent":     true,
		"context_mode":   "clean",
	})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("async delegate_task failed: %v", err)
	}
	if elapsed >= 100*time.Millisecond {
		t.Fatalf("async delegate_task blocked for %v; expected immediate return", elapsed)
	}
	if !strings.HasPrefix(out, "Worker:1") {
		t.Fatalf("unexpected async result: %q", out)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		msgs := bus.Drain("Taiji")
		if len(msgs) > 0 {
			if msgs[0].From != "Worker:1" || !strings.Contains(msgs[0].Text, "async finished") {
				t.Fatalf("unexpected completion message: %+v", msgs[0])
			}
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("timed out waiting for async sub-agent completion message on bus")
}

func TestSendMessageValidatesTargetAgentWhenSessionPresent(t *testing.T) {
	dir := t.TempDir()
	sess, err := session.New(dir, "chat", "s", "goal")
	if err != nil {
		t.Fatal(err)
	}
	sub := sess.State.Settings.OpenSubAgentWithOptions(session.SubAgentOpenOptions{
		Persona:       "Researcher",
		ParentID:      "Taiji",
		Persistent:    true,
		ExecutionMode: session.SubAgentModeAsync,
		ContextMode:   session.SubAgentContextClean,
	})
	bus := NewAgentBus()
	reg := tools.NewRegistry()
	EnableSendMessage(reg)
	tool, _ := reg.Get(sendMessageToolName)

	ctx := session.WithActiveSession(context.Background(), sess)
	ctx = WithAgentBus(ctx, bus)
	ctx = WithAgentID(ctx, "Taiji")

	if _, err := tool.Run(ctx, map[string]any{"to": "Ghost:9", "message": "hello"}); err == nil || !strings.Contains(err.Error(), "unknown agent") {
		t.Fatalf("expected unknown agent error for Ghost:9, got %v", err)
	}
	if _, err := tool.Run(ctx, map[string]any{"to": strings.ToLower(sub.ID), "message": "hi researcher"}); err != nil {
		t.Fatalf("expected case-insensitive match for %s, got %v", sub.ID, err)
	}
	msgs := bus.Drain(sub.ID)
	if len(msgs) != 1 || msgs[0].To != sub.ID || msgs[0].Text != "hi researcher" {
		t.Fatalf("expected delivered message under canonical id %s, got %+v", sub.ID, msgs)
	}
}

func TestSendMessageExpectReplyDefaultsTrueAndSupportsFalse(t *testing.T) {
	bus := NewAgentBus()
	reg := tools.NewRegistry()
	EnableSendMessage(reg)
	tool, _ := reg.Get(sendMessageToolName)

	var seen []events.Event
	tracker := NewSentTargetsTracker()
	ctx := WithAgentBus(context.Background(), bus)
	ctx = WithAgentID(ctx, "Taiji")
	ctx = WithSentTargetsTracker(ctx, tracker)
	ctx = WithEventEmitter(ctx, func(ev events.Event) { seen = append(seen, ev) })

	if _, err := tool.Run(ctx, map[string]any{"to": "Worker:1", "message": "status?"}); err != nil {
		t.Fatalf("send_message default expect_reply failed: %v", err)
	}
	if !tracker.SentTo("worker:1") {
		t.Fatal("expected tracker to record canonical sent target Worker:1")
	}
	if _, err := tool.Run(ctx, map[string]any{"to": "Worker:2", "message": "fyi only", "expect_reply": false}); err != nil {
		t.Fatalf("send_message expect_reply=false failed: %v", err)
	}

	m1 := bus.Drain("Worker:1")
	if len(m1) != 1 || !m1[0].ExpectReply || m1[0].IsReply {
		t.Fatalf("expected default ExpectReply=true IsReply=false, got %+v", m1)
	}
	m2 := bus.Drain("Worker:2")
	if len(m2) != 1 || m2[0].ExpectReply || m2[0].IsReply {
		t.Fatalf("expected explicit ExpectReply=false IsReply=false, got %+v", m2)
	}
	if got := FormatIncomingAgentMessage(m1[0]); !strings.Contains(got, "reply expected") {
		t.Fatalf("expected reply hint in formatted message, got %q", got)
	}
	reply := AgentMessage{From: "Worker:1", To: "Taiji", Text: "all good", IsReply: true, ExpectReply: false}
	if got := FormatIncomingAgentMessage(reply); !strings.HasPrefix(got, "[Reply from Worker:1]:") {
		t.Fatalf("expected [Reply from ...] prefix, got %q", got)
	}

	var sawDefaultEvent, sawFalseEvent bool
	for _, ev := range seen {
		if ev.Type != events.TypeAgentMessage || ev.Data == nil {
			continue
		}
		if ev.Data["to"] == "Worker:1" && ev.Data["expect_reply"] == true {
			sawDefaultEvent = true
		}
		if ev.Data["to"] == "Worker:2" && ev.Data["expect_reply"] == false {
			sawFalseEvent = true
		}
	}
	if !sawDefaultEvent || !sawFalseEvent {
		t.Fatalf("expected expect_reply flags in events, got %+v", seen)
	}
}

func TestCollectAutoReplyTargetsDeduplicatesAndSkipsRepliesAndSent(t *testing.T) {
	tracker := NewSentTargetsTracker()
	tracker.Record("AlreadyReplied:1")
	msgs := []AgentMessage{
		{From: "Taiji", To: "Worker:1", Text: "q1", ExpectReply: true},
		{From: "taiji", To: "Worker:1", Text: "q2", ExpectReply: true},
		{From: "Observer:1", To: "Worker:1", Text: "fyi", ExpectReply: false},
		{From: "Other:1", To: "Worker:1", Text: "reply", ExpectReply: true, IsReply: true},
		{From: "AlreadyReplied:1", To: "Worker:1", Text: "q3", ExpectReply: true},
		{From: "Worker:1", To: "Worker:1", Text: "self", ExpectReply: true},
		{From: "Reviewer:1", To: "Worker:1", Text: "q4", ExpectReply: true},
	}
	targets := CollectAutoReplyTargets(msgs, "Worker:1", tracker)
	if len(targets) != 2 || targets[0] != "Taiji" || targets[1] != "Reviewer:1" {
		t.Fatalf("unexpected auto-reply targets: %+v", targets)
	}
}

func TestDelegateTaskAsyncDeliversAsReplyWithoutExpectReply(t *testing.T) {
	dir := t.TempDir()
	sess, err := session.New(dir, "chat", "s", "goal")
	if err != nil {
		t.Fatal(err)
	}
	bus := NewAgentBus()
	prov := &slowProvider{id: "s", delay: 30 * time.Millisecond, reply: "async done"}
	providers := provider.NewStaticRegistry("s", map[string]provider.Provider{"s": prov})
	reg := tools.NewRegistry()
	EnableDelegateTask(reg, DelegateTaskConfig{
		Providers: providers,
		MainTools: reg,
		Config:    &taijicfg.Config{Root: dir},
		WorkDir:   dir,
	})
	tool, _ := reg.Get(delegateTaskToolName)

	ctx := session.WithActiveSession(context.Background(), sess)
	ctx = WithAgentBus(ctx, bus)
	ctx = WithAgentID(ctx, "Taiji")

	if _, err := tool.Run(ctx, map[string]any{
		"prompt":         "finish quietly",
		"agent":          "Worker",
		"execution_mode": "async",
		"persistent":     true,
		"context_mode":   "clean",
	}); err != nil {
		t.Fatalf("async delegate_task failed: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		msgs := bus.Drain("Taiji")
		if len(msgs) > 0 {
			if !msgs[0].IsReply || msgs[0].ExpectReply {
				t.Fatalf("expected async completion to be IsReply=true ExpectReply=false, got %+v", msgs[0])
			}
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("timed out waiting for async completion")
}
