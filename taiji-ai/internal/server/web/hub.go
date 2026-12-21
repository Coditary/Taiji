package web

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/coditary/taiji/internal/events"
	"github.com/coditary/taiji/internal/question"
	"github.com/coditary/taiji/internal/runtime"
	"github.com/coditary/taiji/internal/session"
)

// ErrRunAlreadyActive is returned when a chat turn is already running for the session.
var ErrRunAlreadyActive = errors.New("run already active")

type activeRun struct {
	runID      string
	goal       string
	cancel     context.CancelFunc
	answerBuf  strings.Builder
	thinkBuf   strings.Builder
	events     []events.Event
	seq        int64
	userSentAt time.Time
}

// Hub coordinates WebSocket clients and per-session agent runs.
type Hub struct {
	rt *runtime.Runtime

	mu        sync.RWMutex
	clients   map[*Client]struct{}
	bySession map[string]map[*Client]struct{}
	runs      map[string]*activeRun

	closed chan struct{}
}

// NewHub creates a session hub.
func NewHub(rt *runtime.Runtime) *Hub {
	return &Hub{
		rt:        rt,
		clients:   map[*Client]struct{}{},
		bySession: map[string]map[*Client]struct{}{},
		runs:      map[string]*activeRun{},
		closed:    make(chan struct{}),
	}
}

// Close shuts down the hub.
func (h *Hub) Close() {
	select {
	case <-h.closed:
	default:
		close(h.closed)
	}
	h.mu.Lock()
	for c := range h.clients {
		h.removeLocked(c)
	}
	h.mu.Unlock()
}

func normalizeOwnerKey(ownerKey string) string {
	ownerKey = strings.TrimSpace(ownerKey)
	if ownerKey == "" {
		return ownerAdmin
	}
	return ownerKey
}

func hubSessionKey(ownerKey, sessionID string) string {
	return normalizeOwnerKey(ownerKey) + "\x00" + strings.TrimSpace(sessionID)
}

func (h *Hub) register(c *Client) {
	if c == nil || h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	c.ownerKey = normalizeOwnerKey(c.ownerKey)
	h.clients[c] = struct{}{}
	if c.sessionID != "" {
		key := hubSessionKey(c.ownerKey, c.sessionID)
		if h.bySession[key] == nil {
			h.bySession[key] = map[*Client]struct{}{}
		}
		h.bySession[key][c] = struct{}{}
	}
}

func (h *Hub) unregister(c *Client) {
	if c == nil || h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.removeLocked(c)
}

func (h *Hub) removeLocked(c *Client) {
	delete(h.clients, c)
	if c.sessionID != "" {
		key := hubSessionKey(c.ownerKey, c.sessionID)
		if set := h.bySession[key]; set != nil {
			delete(set, c)
			if len(set) == 0 {
				delete(h.bySession, key)
			}
		}
	}
	c.closeOnce.Do(func() { close(c.send) })
}

// DisconnectOwner drops all active WebSocket clients belonging to ownerKey.
func (h *Hub) DisconnectOwner(ownerKey string) {
	if h == nil {
		return
	}
	ownerKey = normalizeOwnerKey(ownerKey)
	h.mu.Lock()
	var toDrop []*Client
	for c := range h.clients {
		if normalizeOwnerKey(c.ownerKey) == ownerKey {
			toDrop = append(toDrop, c)
		}
	}
	h.mu.Unlock()
	for _, c := range toDrop {
		c.drop()
	}
}

// CancelOwnerRuns cancels all active streaming runs belonging to ownerKey.
func (h *Hub) CancelOwnerRuns(ownerKey string) {
	if h == nil {
		return
	}
	prefix := normalizeOwnerKey(ownerKey) + "\x00"
	h.mu.Lock()
	var cancels []context.CancelFunc
	for key, run := range h.runs {
		if strings.HasPrefix(key, prefix) && run != nil && run.cancel != nil {
			cancels = append(cancels, run.cancel)
		}
	}
	h.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}

func (h *Hub) setClientSession(c *Client, sessionID string) {
	if c == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	c.ownerKey = normalizeOwnerKey(c.ownerKey)
	if c.sessionID != "" {
		oldKey := hubSessionKey(c.ownerKey, c.sessionID)
		if set := h.bySession[oldKey]; set != nil {
			delete(set, c)
			if len(set) == 0 {
				delete(h.bySession, oldKey)
			}
		}
	}
	c.sessionID = sessionID
	if sessionID == "" {
		return
	}
	key := hubSessionKey(c.ownerKey, sessionID)
	if h.bySession[key] == nil {
		h.bySession[key] = map[*Client]struct{}{}
	}
	h.bySession[key][c] = struct{}{}
}

func (h *Hub) nextSeq(ownerKey, sessionID string) int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	run, ok := h.runs[hubSessionKey(ownerKey, sessionID)]
	if !ok || run == nil {
		return 0
	}
	run.seq++
	return run.seq
}

// BroadcastContextUpdated notifies admin clients to refetch the context panel.
func (h *Hub) BroadcastContextUpdated(sessionID string) {
	h.BroadcastForOwner(ownerAdmin, sessionID, "context_updated", map[string]any{})
}

// BroadcastContextUpdatedForOwner notifies ownerKey's clients to refetch the context panel.
func (h *Hub) BroadcastContextUpdatedForOwner(ownerKey, sessionID string) {
	h.BroadcastForOwner(ownerKey, sessionID, "context_updated", map[string]any{})
}

func (h *Hub) sessionClientCount(sessionID string) int {
	return h.sessionClientCountForOwner(ownerAdmin, sessionID)
}

func (h *Hub) sessionClientCountForOwner(ownerKey, sessionID string) int {
	if h == nil {
		return 0
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.bySession[hubSessionKey(ownerKey, sessionID)])
}

// Send delivers one message to a single client. A full buffer drops only that client.
func (h *Hub) Send(c *Client, msgType string, payload any) {
	if h == nil || c == nil {
		return
	}
	data, err := h.envelope(c.ownerKey, c.sessionID, msgType, payload)
	if err != nil {
		return
	}
	select {
	case c.send <- data:
	default:
		c.drop()
	}
}

// Broadcast sends a message to all admin clients subscribed to sessionID.
func (h *Hub) Broadcast(sessionID, msgType string, payload any) {
	h.BroadcastForOwner(ownerAdmin, sessionID, msgType, payload)
}

// BroadcastForOwner sends a message only to clients belonging to ownerKey (and subscribed to sessionID if non-empty).
func (h *Hub) BroadcastForOwner(ownerKey, sessionID, msgType string, payload any) {
	if h == nil {
		return
	}
	ownerKey = normalizeOwnerKey(ownerKey)
	data, err := h.envelope(ownerKey, sessionID, msgType, payload)
	if err != nil {
		return
	}

	h.mu.RLock()
	var targets []*Client
	if sessionID != "" {
		for c := range h.bySession[hubSessionKey(ownerKey, sessionID)] {
			targets = append(targets, c)
		}
	} else {
		for c := range h.clients {
			if normalizeOwnerKey(c.ownerKey) == ownerKey {
				targets = append(targets, c)
			}
		}
	}
	h.mu.RUnlock()

	for _, c := range targets {
		select {
		case c.send <- data:
		default:
			c.drop()
		}
	}
}

func (h *Hub) envelope(ownerKey, sessionID, msgType string, payload any) ([]byte, error) {
	payloadJSON, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	seq := h.nextSeq(ownerKey, sessionID)
	env := WsEnvelope{
		Type:      msgType,
		SessionID: sessionID,
		Seq:       seq,
		Ts:        time.Now().UTC(),
		Payload:   payloadJSON,
	}
	return json.Marshal(env)
}

// Snapshot builds SessionSnapshot from disk and active runs (admin scope).
func (h *Hub) Snapshot(projectRoot, sessionID string) (SessionSnapshot, error) {
	return h.SnapshotForOwner(ownerAdmin, projectRoot, projectRoot, sessionID, false)
}

// SnapshotForOwner builds SessionSnapshot scoped to ownerKey, hiding real disk paths when displayRoot differs.
func (h *Hub) SnapshotForOwner(ownerKey, diskRoot, displayRoot, sessionID string, chatOnly bool) (SessionSnapshot, error) {
	sess, err := session.Load(diskRoot, sessionID)
	if err != nil {
		return SessionSnapshot{}, err
	}
	var evts []events.Event
	if sess.Events != nil {
		if loaded, err := events.ReadFile(sess.Events.Path()); err == nil {
			evts = loaded
		}
	}
	turns := session.TurnsWithActivity(sess.State.Messages, evts)
	if strings.TrimSpace(displayRoot) == "" {
		displayRoot = diskRoot
	}
	snap := SessionSnapshot{
		SessionID:   sessionID,
		ProjectRoot: displayRoot,
		Name:        strings.TrimSpace(sess.State.Name),
		Provider:    sess.State.Provider,
		Turns:       turns,
	}

	key := hubSessionKey(ownerKey, sessionID)
	h.mu.RLock()
	run := h.runs[key]
	h.mu.RUnlock()
	if run != nil {
		snap.Running = true
		snap.InFlight = &InFlightTurn{
			RunID:        run.runID,
			Goal:         run.goal,
			AnswerText:   run.answerBuf.String(),
			ThinkingText: run.thinkBuf.String(),
			Events:       append([]events.Event(nil), run.events...),
			UserSentAt:   run.userSentAt,
		}
	}

	if !chatOnly && h.rt != nil && h.rt.Questions != nil {
		for _, req := range h.rt.Questions.ListPending() {
			if req.SessionID == sessionID {
				snap.PendingQuestions = append(snap.PendingQuestions, req)
			}
		}
	}
	if snap.PendingQuestions == nil {
		snap.PendingQuestions = []question.Request{}
	}
	return snap, nil
}

func (h *Hub) beginRun(sessionID, runID, goal string, cancel context.CancelFunc) error {
	return h.beginRunForOwner(ownerAdmin, sessionID, runID, goal, cancel)
}

func (h *Hub) beginRunForOwner(ownerKey, sessionID, runID, goal string, cancel context.CancelFunc) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	key := hubSessionKey(ownerKey, sessionID)
	if h.runs[key] != nil {
		return ErrRunAlreadyActive
	}
	h.runs[key] = &activeRun{
		runID:      runID,
		goal:       goal,
		cancel:     cancel,
		userSentAt: time.Now().UTC(),
	}
	return nil
}

func (h *Hub) activeRun(ownerKey, sessionID string) *activeRun {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.runs[hubSessionKey(ownerKey, sessionID)]
}

func (h *Hub) endRun(ownerKey, sessionID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.runs, hubSessionKey(ownerKey, sessionID))
}

func (h *Hub) cancelRun(ownerKey, sessionID string) bool {
	h.mu.Lock()
	run := h.runs[hubSessionKey(ownerKey, sessionID)]
	h.mu.Unlock()
	if run == nil || run.cancel == nil {
		return false
	}
	run.cancel()
	return true
}

func (h *Hub) appendDelta(ownerKey, sessionID, text string) {
	h.mu.Lock()
	run := h.runs[hubSessionKey(ownerKey, sessionID)]
	if run != nil {
		run.answerBuf.WriteString(text)
	}
	h.mu.Unlock()
}

func (h *Hub) appendThink(ownerKey, sessionID, text string) {
	h.mu.Lock()
	run := h.runs[hubSessionKey(ownerKey, sessionID)]
	if run != nil {
		run.thinkBuf.WriteString(text)
	}
	h.mu.Unlock()
}

func (h *Hub) appendEvent(ownerKey, sessionID string, ev events.Event) {
	h.mu.Lock()
	run := h.runs[hubSessionKey(ownerKey, sessionID)]
	if run != nil {
		run.events = append(run.events, ev)
	}
	h.mu.Unlock()
}
