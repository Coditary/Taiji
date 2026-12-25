package agent

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

// MaxAgentHops caps automated agent-to-agent message chains without user input
// so two agents cannot loop forever replying to each other.
const MaxAgentHops = 8

// AgentMessage is a single inter-agent message placed in an agent's mailbox queue.
type AgentMessage struct {
	From        string    `json:"from"`
	To          string    `json:"to"`
	Text        string    `json:"text"`
	Hop         int       `json:"hop,omitempty"`
	ExpectReply bool      `json:"expect_reply,omitempty"`
	IsReply     bool      `json:"is_reply,omitempty"`
	Timestamp   time.Time `json:"timestamp"`
}

// AgentBus is a thread-safe per-session mailbox shared by the root agent and its sub-agents.
type AgentBus struct {
	mu       sync.Mutex
	inboxes  map[string][]AgentMessage
	onDeliver func(AgentMessage)
}

// NewAgentBus creates an empty in-memory mailbox bus.
func NewAgentBus() *AgentBus {
	return &AgentBus{
		inboxes: map[string][]AgentMessage{},
	}
}

// SetOnDeliver registers an optional callback invoked after a message is queued (e.g. to wake an idle agent).
func (b *AgentBus) SetOnDeliver(fn func(AgentMessage)) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.onDeliver = fn
	b.mu.Unlock()
}

// Send queues a message in target's inbox and triggers the delivery callback outside the lock.
func (b *AgentBus) Send(from, to, text string, hop int) error {
	return b.SendEnvelope(AgentMessage{
		From: from,
		To:   to,
		Text: text,
		Hop:  hop,
	})
}

// SendEnvelope queues a full AgentMessage envelope in target's inbox and invokes onDeliver outside the lock.
func (b *AgentBus) SendEnvelope(msg AgentMessage) error {
	if b == nil {
		return fmt.Errorf("agent bus unavailable")
	}
	msg.From = strings.TrimSpace(msg.From)
	msg.To = strings.TrimSpace(msg.To)
	msg.Text = strings.TrimSpace(msg.Text)
	if msg.To == "" {
		return fmt.Errorf("target agent is required")
	}
	if msg.Text == "" {
		return fmt.Errorf("message text is required")
	}
	if msg.Hop >= MaxAgentHops {
		return fmt.Errorf("agent message hop limit (%d) reached", MaxAgentHops)
	}
	if msg.Timestamp.IsZero() {
		msg.Timestamp = time.Now().UTC()
	}
	b.mu.Lock()
	b.inboxes[msg.To] = append(b.inboxes[msg.To], msg)
	cb := b.onDeliver
	b.mu.Unlock()
	if cb != nil {
		cb(msg)
	}
	return nil
}

// FormatIncomingAgentMessage renders a queued mailbox message as prompt text for the recipient agent.
func FormatIncomingAgentMessage(m AgentMessage) string {
	if m.IsReply {
		return fmt.Sprintf("[Reply from %s]: %s", m.From, m.Text)
	}
	if m.ExpectReply {
		return fmt.Sprintf("[Message from %s (reply expected — your final answer will be sent back automatically)]: %s", m.From, m.Text)
	}
	return fmt.Sprintf("[Message from %s]: %s", m.From, m.Text)
}

// SentTargetsTracker records recipient IDs an agent actively messaged during a turn
// so the runtime skips duplicate automatic replies to those same targets.
type SentTargetsTracker struct {
	mu      sync.Mutex
	targets map[string]struct{}
}

// NewSentTargetsTracker creates an empty SentTargetsTracker.
func NewSentTargetsTracker() *SentTargetsTracker {
	return &SentTargetsTracker{targets: map[string]struct{}{}}
}

// Record marks target as actively messaged in the current turn.
func (t *SentTargetsTracker) Record(target string) {
	if t == nil {
		return
	}
	key := strings.ToLower(strings.TrimSpace(target))
	if key == "" {
		return
	}
	t.mu.Lock()
	if t.targets == nil {
		t.targets = map[string]struct{}{}
	}
	t.targets[key] = struct{}{}
	t.mu.Unlock()
}

// SentTo reports whether target was actively messaged in the current turn.
func (t *SentTargetsTracker) SentTo(target string) bool {
	if t == nil {
		return false
	}
	key := strings.ToLower(strings.TrimSpace(target))
	if key == "" {
		return false
	}
	t.mu.Lock()
	_, ok := t.targets[key]
	t.mu.Unlock()
	return ok
}

// CollectAutoReplyTargets returns deduplicated sender IDs from msgs that requested
// an automatic reply and were not already replied to explicitly during this turn.
func CollectAutoReplyTargets(msgs []AgentMessage, selfID string, tracker *SentTargetsTracker) []string {
	selfKey := strings.ToLower(strings.TrimSpace(selfID))
	seen := map[string]struct{}{}
	var out []string
	for _, m := range msgs {
		if !m.ExpectReply || m.IsReply {
			continue
		}
		from := strings.TrimSpace(m.From)
		key := strings.ToLower(from)
		if key == "" || key == selfKey {
			continue
		}
		if tracker != nil && tracker.SentTo(from) {
			continue
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, from)
	}
	return out
}

// Drain removes and returns all queued messages for agentID in FIFO order.
func (b *AgentBus) Drain(agentID string) []AgentMessage {
	if b == nil {
		return nil
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	q := b.inboxes[agentID]
	if len(q) == 0 {
		return nil
	}
	out := make([]AgentMessage, len(q))
	copy(out, q)
	delete(b.inboxes, agentID)
	return out
}

// PeekCount returns the number of queued messages waiting for agentID.
func (b *AgentBus) PeekCount(agentID string) int {
	if b == nil {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.inboxes[strings.TrimSpace(agentID)])
}

// ResolveAgentTarget expands the "parent" alias to parentID (or primaryID).
func ResolveAgentTarget(to, senderID, parentID, primaryID string) string {
	t := strings.TrimSpace(to)
	if strings.EqualFold(t, "parent") {
		if p := strings.TrimSpace(parentID); p != "" {
			return p
		}
		if p := strings.TrimSpace(primaryID); p != "" {
			return p
		}
		return "Taiji"
	}
	if t == "" {
		if p := strings.TrimSpace(primaryID); p != "" {
			return p
		}
		return "Taiji"
	}
	_ = senderID
	return t
}

var (
	sessionBusesMu sync.Mutex
	sessionBuses   = map[string]*AgentBus{}
)

// SessionBus returns the shared AgentBus for sessionID, creating it lazily.
func SessionBus(sessionID string) *AgentBus {
	key := strings.TrimSpace(sessionID)
	if key == "" {
		key = "_default"
	}
	sessionBusesMu.Lock()
	defer sessionBusesMu.Unlock()
	bus, ok := sessionBuses[key]
	if !ok {
		bus = NewAgentBus()
		sessionBuses[key] = bus
	}
	return bus
}

type agentBusCtxKey struct{}
type agentIDCtxKey struct{}
type agentParentIDCtxKey struct{}
type agentHopCtxKey struct{}
type sentTargetsTrackerCtxKey struct{}

// WithAgentBus attaches an AgentBus to ctx.
func WithAgentBus(ctx context.Context, bus *AgentBus) context.Context {
	if bus == nil {
		return ctx
	}
	return context.WithValue(ctx, agentBusCtxKey{}, bus)
}

// AgentBusFrom returns the AgentBus attached to ctx, if any.
func AgentBusFrom(ctx context.Context) *AgentBus {
	if ctx == nil {
		return nil
	}
	bus, _ := ctx.Value(agentBusCtxKey{}).(*AgentBus)
	return bus
}

// WithAgentID attaches the running agent's id to ctx.
func WithAgentID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, agentIDCtxKey{}, strings.TrimSpace(id))
}

// AgentIDFrom returns the running agent's id from ctx.
func AgentIDFrom(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(agentIDCtxKey{}).(string)
	return id
}

// WithAgentParentID attaches the running agent's parent id to ctx.
func WithAgentParentID(ctx context.Context, parentID string) context.Context {
	return context.WithValue(ctx, agentParentIDCtxKey{}, strings.TrimSpace(parentID))
}

// AgentParentIDFrom returns the running agent's parent id from ctx.
func AgentParentIDFrom(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(agentParentIDCtxKey{}).(string)
	return id
}

// WithAgentHop attaches the current automated message hop depth to ctx.
func WithAgentHop(ctx context.Context, hop int) context.Context {
	return context.WithValue(ctx, agentHopCtxKey{}, hop)
}

// AgentHopFrom returns the current automated message hop depth from ctx.
func AgentHopFrom(ctx context.Context) int {
	if ctx == nil {
		return 0
	}
	hop, _ := ctx.Value(agentHopCtxKey{}).(int)
	return hop
}

// WithSentTargetsTracker attaches a per-turn SentTargetsTracker to ctx.
func WithSentTargetsTracker(ctx context.Context, tracker *SentTargetsTracker) context.Context {
	if tracker == nil {
		return ctx
	}
	return context.WithValue(ctx, sentTargetsTrackerCtxKey{}, tracker)
}

// SentTargetsTrackerFrom returns the per-turn SentTargetsTracker from ctx, if any.
func SentTargetsTrackerFrom(ctx context.Context) *SentTargetsTracker {
	if ctx == nil {
		return nil
	}
	t, _ := ctx.Value(sentTargetsTrackerCtxKey{}).(*SentTargetsTracker)
	return t
}
