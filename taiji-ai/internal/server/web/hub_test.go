package web

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/events"
	"github.com/coditary/taiji/internal/runtime"
	"github.com/coditary/taiji/internal/session"
)

func testWebRuntime(t *testing.T) (*runtime.Runtime, string) {
	t.Helper()
	root := t.TempDir()
	cfg := &taijicfg.Config{
		Root:            root,
		DefaultProvider: "dummy",
		Providers: map[string]taijicfg.ProviderConfig{
			"dummy": {Type: "dummy", Model: "alpha"},
		},
		Wuji:   taijicfg.WujiConfig{AutoSync: false},
		Skills: taijicfg.SkillsConfig{Dirs: []string{filepath.Join(root, ".taiji", "skills")}},
		MCP:    taijicfg.MCPConfig{ConfigPath: filepath.Join(root, ".wuji", "mcp.json")},
	}
	rt, err := runtime.New(context.Background(), cfg, runtime.Options{Quiet: false, Local: true, LocalOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	_ = taijicfg.RegisterProject(root, true)
	t.Cleanup(func() { _ = rt.Close() })
	return rt, root
}

func testClient(t *testing.T, h *Hub, sessionID string) *Client {
	t.Helper()
	c := &Client{
		hub:       h,
		send:      make(chan []byte, 256),
		sessionID: sessionID,
	}
	h.register(c)
	t.Cleanup(func() { h.unregister(c) })
	return c
}

func drainOne(t *testing.T, c *Client, timeout time.Duration) map[string]any {
	t.Helper()
	select {
	case b := <-c.send:
		var msg map[string]any
		if err := json.Unmarshal(b, &msg); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		return msg
	case <-time.After(timeout):
		t.Fatal("timeout waiting for message")
		return nil
	}
}

func TestBroadcastFanOutDeltaAndEvent(t *testing.T) {
	h := NewHub(nil)
	defer h.Close()

	c1 := testClient(t, h, "sess_a")
	c2 := testClient(t, h, "sess_a")

	h.Broadcast("sess_a", "delta", map[string]string{"text": "hi"})
	h.Broadcast("sess_a", "event", events.Event{Type: events.TypeStep, Text: "step"})

	for i, c := range []*Client{c1, c2} {
		msg := drainOne(t, c, time.Second)
		if msg["type"] != "delta" {
			t.Fatalf("client %d: type=%v", i, msg["type"])
		}
		msg = drainOne(t, c, time.Second)
		if msg["type"] != "event" {
			t.Fatalf("client %d: type=%v", i, msg["type"])
		}
	}
}

func TestSlowClientDropDoesNotBlockOthers(t *testing.T) {
	h := NewHub(nil)
	defer h.Close()

	slow := &Client{
		hub:       h,
		send:      make(chan []byte, 256),
		sessionID: "sess_slow",
	}
	h.register(slow)

	for i := 0; i < 300; i++ {
		h.Broadcast("sess_slow", "delta", map[string]string{"text": "x"})
	}

	fast := testClient(t, h, "sess_slow")
	h.Broadcast("sess_slow", "delta", map[string]string{"text": "delivered"})

	select {
	case b := <-fast.send:
		var msg map[string]any
		if err := json.Unmarshal(b, &msg); err != nil {
			t.Fatal(err)
		}
		if msg["type"] != "delta" {
			t.Fatalf("type=%v", msg["type"])
		}
	case <-time.After(2 * time.Second):
		t.Fatal("fast client never received delivered delta")
	}
}

func TestSendSnapshotDoesNotDropOtherClients(t *testing.T) {
	h := NewHub(nil)
	defer h.Close()

	existing := &Client{
		hub:       h,
		send:      make(chan []byte, 1),
		sessionID: "shared",
	}
	h.register(existing)
	existing.send <- []byte("busy")

	joiner := testClient(t, h, "shared")
	h.Send(joiner, "snapshot", map[string]string{"name": "late"})

	if got := h.sessionClientCount("shared"); got != 2 {
		t.Fatalf("clients=%d want 2 (joiner must not evict the existing client)", got)
	}
	msg := drainOne(t, joiner, time.Second)
	if msg["type"] != "snapshot" {
		t.Fatalf("joiner type=%v", msg["type"])
	}
}

func TestConcurrentStartChatReturnsConflict(t *testing.T) {
	rt, root := testWebRuntime(t)
	h := NewHub(rt)
	defer h.Close()

	sess, err := session.New(root, "", "dummy", "")
	if err != nil {
		t.Fatal(err)
	}
	sid := sess.State.ID

	runner := &Runner{hub: h, rt: rt}
	_, holdCancel := context.WithCancel(context.Background())
	defer holdCancel()
	if err := h.beginRun(sid, "run_hold", "hold", holdCancel); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err = runner.StartChat(ctx, root, sid, "second goal", "dummy", "")
	if !errors.Is(err, ErrRunAlreadyActive) {
		t.Fatalf("second start: got %v want ErrRunAlreadyActive", err)
	}
	holdCancel()
	_ = runner.CancelSession(sid)
}
