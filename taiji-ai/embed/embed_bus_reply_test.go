package main

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coditary/taiji/internal/agent"
	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/runtime"
	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/tools"
)

type scriptedBusProvider struct {
	mu      sync.Mutex
	id      string
	respond func(req provider.CompletionRequest) *provider.CompletionResponse
	calls   int
}

func (p *scriptedBusProvider) ID() string   { return p.id }
func (p *scriptedBusProvider) Type() string { return "mock" }
func (p *scriptedBusProvider) Complete(_ context.Context, req provider.CompletionRequest) (*provider.CompletionResponse, error) {
	p.mu.Lock()
	p.calls++
	fn := p.respond
	p.mu.Unlock()
	if fn != nil {
		return fn(req), nil
	}
	return &provider.CompletionResponse{Content: "ok", FinishReason: "stop"}, nil
}

func newTestMailboxHandle(t *testing.T, prov provider.Provider) (*runtimeHandle, *session.Session, *agent.AgentBus) {
	t.Helper()
	dir := t.TempDir()
	sess, err := session.New(dir, "chat", "m", "goal")
	if err != nil {
		t.Fatal(err)
	}
	reg := tools.NewRegistry()
	agent.EnableSendMessage(reg)
	rt := &runtime.Runtime{
		Providers: provider.NewStaticRegistry("m", map[string]provider.Provider{"m": prov}),
		Tools:     reg,
	}
	h := &runtimeHandle{
		rt:      rt,
		rtReady: true,
		cfg:     &taijicfg.Config{Root: dir},
		session: sess,
		workDir: dir,
	}
	bus := agent.NewAgentBus()
	h.ensureBusWakeup(bus)
	return h, sess, bus
}

func TestMailboxAutoRepliesWhenExpectReplyTrueAndSkipsWhenFalse(t *testing.T) {
	prov := &scriptedBusProvider{
		id: "m",
		respond: func(_ provider.CompletionRequest) *provider.CompletionResponse {
			return &provider.CompletionResponse{Content: "auto answer from worker", FinishReason: "stop"}
		},
	}
	_, sess, bus := newTestMailboxHandle(t, prov)
	sub := sess.State.Settings.OpenSubAgentWithOptions(session.SubAgentOpenOptions{
		Persona:       "Worker",
		ParentID:      "Taiji",
		Persistent:    true,
		ExecutionMode: session.SubAgentModeAsync,
		ContextMode:   session.SubAgentContextClean,
	})
	// Keep a dummy sentinel? No, we want to verify Taiji actually receives the auto-reply message (and wakes up).
	// Use a peer subagent as sender so we can inspect its inbox directly without root draining it first.
	sender := sess.State.Settings.OpenSubAgentWithOptions(session.SubAgentOpenOptions{
		Persona:       "Sender",
		ParentID:      "Taiji",
		Persistent:    false,
		ExecutionMode: session.SubAgentModeSync,
		ContextMode:   session.SubAgentContextClean,
	})

	if err := bus.SendEnvelope(agent.AgentMessage{
		From:        sender.ID,
		To:          sub.ID,
		Text:        "please report status",
		ExpectReply: true,
	}); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		msgs := bus.Drain(sender.ID)
		if len(msgs) > 0 {
			if !msgs[0].IsReply || msgs[0].ExpectReply {
				t.Fatalf("expected auto-reply IsReply=true ExpectReply=false, got %+v", msgs[0])
			}
			if !strings.Contains(msgs[0].Text, "auto answer from worker") {
				t.Fatalf("unexpected auto-reply text: %+v", msgs[0])
			}
			goto checkFalse
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("timed out waiting for automatic reply from woken subagent")

checkFalse:
	prov.mu.Lock()
	callsBefore := prov.calls
	prov.mu.Unlock()
	if err := bus.SendEnvelope(agent.AgentMessage{
		From:        sender.ID,
		To:          sub.ID,
		Text:        "fyi do not reply",
		ExpectReply: false,
	}); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		prov.mu.Lock()
		n := prov.calls
		prov.mu.Unlock()
		if n > callsBefore {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	time.Sleep(80 * time.Millisecond)
	if leaked := bus.Drain(sender.ID); len(leaked) > 0 {
		t.Fatalf("expected NO auto-reply when ExpectReply=false, got %+v", leaked)
	}
}

func TestMailboxSkipsDuplicateAutoReplyWhenAgentExplicitlySentMessage(t *testing.T) {
	var sentOnce sync.Once
	var senderID string
	prov := &scriptedBusProvider{
		id: "m",
		respond: func(_ provider.CompletionRequest) *provider.CompletionResponse {
			didSend := false
			sentOnce.Do(func() { didSend = true })
			if didSend {
				rawArgs, _ := json.Marshal(map[string]any{"to": senderID, "message": "explicit reply", "expect_reply": false})
				return &provider.CompletionResponse{
					Content: "",
					ToolCalls: []provider.ToolCall{{
						ID:   "tc1",
						Name: "send_message",
						Args: string(rawArgs),
					}},
					FinishReason: "tool_calls",
				}
			}
			return &provider.CompletionResponse{Content: "final summary only for my chat", FinishReason: "stop"}
		},
	}
	_, sess, bus := newTestMailboxHandle(t, prov)
	sub := sess.State.Settings.OpenSubAgentWithOptions(session.SubAgentOpenOptions{
		Persona:       "Worker",
		ParentID:      "Taiji",
		Persistent:    true,
		ExecutionMode: session.SubAgentModeAsync,
		ContextMode:   session.SubAgentContextClean,
	})
	sender := sess.State.Settings.OpenSubAgentWithOptions(session.SubAgentOpenOptions{
		Persona:       "Sender",
		ParentID:      "Taiji",
		Persistent:    false,
		ExecutionMode: session.SubAgentModeSync,
		ContextMode:   session.SubAgentContextClean,
	})
	senderID = sender.ID

	if err := bus.SendEnvelope(agent.AgentMessage{
		From:        sender.ID,
		To:          sub.ID,
		Text:        "send me back an answer",
		ExpectReply: true,
	}); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(2 * time.Second)
	var received []agent.AgentMessage
	for time.Now().Before(deadline) {
		msgs := bus.Drain(sender.ID)
		if len(msgs) > 0 {
			received = append(received, msgs...)
			// Wait a bit for worker turn to finish to confirm no second duplicate auto-reply arrives.
			time.Sleep(150 * time.Millisecond)
			received = append(received, bus.Drain(sender.ID)...)
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if len(received) != 1 || received[0].Text != "explicit reply" {
		t.Fatalf("expected exactly one explicit reply (no duplicate auto-reply), got %+v", received)
	}
}

func TestMailboxWakesIdleRootAgent(t *testing.T) {
	prov := &scriptedBusProvider{
		id: "m",
		respond: func(_ provider.CompletionRequest) *provider.CompletionResponse {
			return &provider.CompletionResponse{Content: "root handled the message", FinishReason: "stop"}
		},
	}
	_, sess, bus := newTestMailboxHandle(t, prov)
	if err := bus.SendEnvelope(agent.AgentMessage{
		From:        "Worker:1",
		To:          sess.State.Settings.ActiveAgentID(),
		Text:        "finished checking logs",
		IsReply:     true,
		ExpectReply: false,
	}); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		prov.mu.Lock()
		n := prov.calls
		prov.mu.Unlock()
		if n >= 1 {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("expected idle root agent to wake up on incoming mailbox message")
}
