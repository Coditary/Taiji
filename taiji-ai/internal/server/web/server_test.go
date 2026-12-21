package web

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/coditary/taiji/internal/question"
	"github.com/coditary/taiji/internal/session"
)

func newTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	rt, root := testWebRuntime(t)
	srv := NewServer(rt, Options{Addr: "127.0.0.1:0", Token: ""})
	return srv, root
}

func TestRejectsNonLoopbackWithoutToken(t *testing.T) {
	if err := ValidateListenAddr("0.0.0.0:7331", Options{AllowRemote: false, Token: ""}); err == nil {
		t.Fatal("expected error for non-loopback without remote+token")
	}
	if err := ValidateListenAddr("0.0.0.0:7331", Options{AllowRemote: true, Token: ""}); err == nil {
		t.Fatal("expected error for remote without token")
	}
	if err := ValidateListenAddr("0.0.0.0:7331", Options{AllowRemote: true, Token: "secret"}); err != nil {
		t.Fatalf("unexpected: %v", err)
	}
	if err := ValidateListenAddr("127.0.0.1:7331", Options{}); err != nil {
		t.Fatalf("loopback: %v", err)
	}
}

func TestCheckWSOrigin(t *testing.T) {
	cases := []struct {
		origin string
		ok     bool
	}{
		{"", true},
		{"http://localhost:7331", true},
		{"http://127.0.0.1:7331", true},
		{"http://[::1]:7331", true},
		{"https://mybox.tailnet-name.ts.net", true},
		{"https://evil.example.com", false},
	}
	for _, tc := range cases {
		if got := checkWSOrigin(tc.origin, false); got != tc.ok {
			t.Fatalf("origin %q: got %v want %v", tc.origin, got, tc.ok)
		}
	}
}

func TestTwoWebSocketsReceiveTheSameDelta(t *testing.T) {
	srv, root := newTestServer(t)
	sess, err := session.New(root, "", "dummy", "")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	u := strings.Replace(ts.URL, "http://", "ws://", 1) +
		"/api/v1/ws?project_root=" + filepath.Clean(root) + "&session_id=" + sess.State.ID
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	dial := func() *websocket.Conn {
		t.Helper()
		conn, _, err := websocket.Dial(ctx, u, &websocket.DialOptions{
			HTTPHeader: http.Header{"Origin": []string{"http://127.0.0.1"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close(websocket.StatusNormalClosure, "") })
		return conn
	}
	c1 := dial()
	c2 := dial()
	waitType := func(conn *websocket.Conn, want string) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			readCtx, cancelRead := context.WithTimeout(ctx, time.Until(deadline))
			_, data, err := conn.Read(readCtx)
			cancelRead()
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(data), `"type":"`+want+`"`) {
				return
			}
		}
		t.Fatalf("timed out waiting for %s", want)
	}
	waitType(c1, "snapshot")
	waitType(c2, "snapshot")
	if got := srv.hub.sessionClientCount(sess.State.ID); got != 2 {
		t.Fatalf("connected clients=%d want 2", got)
	}

	srv.hub.Broadcast(sess.State.ID, "delta", map[string]string{"text": "both"})
	for i, conn := range []*websocket.Conn{c1, c2} {
		waitType(conn, "delta")
		_ = i
	}
	if got := srv.hub.sessionClientCount(sess.State.ID); got != 2 {
		t.Fatalf("clients after delta=%d want 2", got)
	}
}

func TestWSRejectsBadOrigin(t *testing.T) {
	srv, root := newTestServer(t)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	u := strings.Replace(ts.URL, "http://", "ws://", 1) + "/api/v1/ws?project_root=" + filepath.Clean(root) + "&session_id=x"
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, resp, err := websocket.Dial(ctx, u, &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{"https://evil.example.com"}},
	})
	if err == nil {
		t.Fatal("expected dial failure")
	}
	if resp != nil && resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status=%d want 403", resp.StatusCode)
	}
}

func TestRejectUnregisteredProjectRoot(t *testing.T) {
	srv, _ := newTestServer(t)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/sidebar?project_root=" + filepath.Clean("/etc"))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status=%d want 403", resp.StatusCode)
	}
}

func TestRESTHealthSidebarSessionsCRUD(t *testing.T) {
	srv, root := newTestServer(t)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	base := ts.URL

	resp, err := http.Get(base + "/api/v1/health")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health status=%d body=%s", resp.StatusCode, body)
	}
	var health HealthResponse
	if err := json.Unmarshal(body, &health); err != nil {
		t.Fatal(err)
	}
	if !health.OK || health.Version == "" || health.WorkDir == "" {
		t.Fatalf("health: %+v", health)
	}

	sidebarURL := base + "/api/v1/sidebar?project_root=" + filepath.Clean(root)
	resp, err = http.Get(sidebarURL)
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("sidebar status=%d", resp.StatusCode)
	}

	createBody, _ := json.Marshal(map[string]string{"project_root": root, "provider": "dummy"})
	resp, err = http.Post(base+"/api/v1/sessions", "application/json", bytes.NewReader(createBody))
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create session status=%d body=%s", resp.StatusCode, body)
	}
	var created struct {
		SessionID   string `json:"session_id"`
		ProjectRoot string `json:"project_root"`
	}
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	if created.SessionID == "" {
		t.Fatal("empty session_id")
	}

	getURL := base + "/api/v1/sessions/" + created.SessionID + "?project_root=" + filepath.Clean(root)
	resp, err = http.Get(getURL)
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get session status=%d", resp.StatusCode)
	}
	var snap SessionSnapshot
	if err := json.Unmarshal(body, &snap); err != nil {
		t.Fatal(err)
	}
	if snap.SessionID != created.SessionID {
		t.Fatalf("snap session=%q", snap.SessionID)
	}

	req, _ := http.NewRequest(http.MethodDelete, getURL, nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete status=%d", resp.StatusCode)
	}
}

func TestQuestionReplyBroadcastsResolved(t *testing.T) {
	srv, root := newTestServer(t)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	sess, err := session.New(root, "", "dummy", "")
	if err != nil {
		t.Fatal(err)
	}
	sid := sess.State.ID

	wsURL := strings.Replace(ts.URL, "http://", "ws://", 1) +
		"/api/v1/ws?project_root=" + filepath.Clean(root) + "&session_id=" + sid

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "")

	// Drain initial snapshot.
	_, _, _ = conn.Read(ctx)

	var askWG sync.WaitGroup
	askWG.Add(1)
	go func() {
		defer askWG.Done()
		custom := false
		_, _ = srv.rt.Questions.Ask(ctx, question.AskInput{
			SessionID: sid,
			Questions: []question.Info{{
				Header:   "Pick",
				Question: "Choose one",
				Options:  []question.Option{{ID: "a", Label: "A"}},
				Custom:   &custom,
			}},
		})
	}()

	deadline := time.Now().Add(5 * time.Second)
	var requestID string
	for time.Now().Before(deadline) {
		snap, err := srv.hub.Snapshot(root, sid)
		if err == nil && len(snap.PendingQuestions) > 0 {
			requestID = snap.PendingQuestions[0].ID
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if requestID == "" {
		t.Fatal("pending question never appeared in snapshot")
	}

	replyBody, _ := json.Marshal(QuestionReplyRequest{Answers: [][]string{{"a"}}})
	resp, err := http.Post(ts.URL+"/api/v1/questions/"+requestID+"/reply", "application/json", bytes.NewReader(replyBody))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reply status=%d", resp.StatusCode)
	}

	askWG.Wait()

	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			t.Fatalf("read ws: %v", err)
		}
		var env WsEnvelope
		if err := json.Unmarshal(data, &env); err != nil {
			continue
		}
		if env.Type == "question_resolved" {
			return
		}
	}
}

func TestSidebarDefaultsToConfigRoot(t *testing.T) {
	srv, root := newTestServer(t)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/sidebar")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/sidebar without project_root: status=%d, want 200", resp.StatusCode)
	}
	var sb struct {
		CurrentProject string `json:"current_project"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&sb); err != nil {
		t.Fatal(err)
	}
	if filepath.Clean(sb.CurrentProject) != filepath.Clean(root) {
		t.Fatalf("current_project=%q, want %q", sb.CurrentProject, root)
	}
}

func TestProviderModelsEndpointAndModelSwitch(t *testing.T) {
	srv, root := newTestServer(t)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// Create a session first
	createBody, _ := json.Marshal(CreateSessionRequest{ProjectRoot: root})
	resp, err := http.Post(ts.URL+"/api/v1/sessions", "application/json", bytes.NewReader(createBody))
	if err != nil {
		t.Fatal(err)
	}
	var created CreateSessionResponse
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()

	// 1. GET /api/v1/providers/dummy/models should return 200 and include "alpha"
	resp, err = http.Get(ts.URL + "/api/v1/providers/dummy/models")
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		t.Fatalf("GET /api/v1/providers/dummy/models: status=%d, want 200", resp.StatusCode)
	}
	var pm struct {
		ProviderID string `json:"provider_id"`
		Models     []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&pm); err != nil {
		_ = resp.Body.Close()
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if pm.ProviderID != "dummy" {
		t.Fatalf("provider_id=%q, want dummy", pm.ProviderID)
	}
	if len(pm.Models) == 0 || pm.Models[0].ID != "alpha" {
		t.Fatalf("expected model alpha for provider dummy, got %+v", pm.Models)
	}

	// 2. POST /api/v1/settings switching model should reflect in context panel snapshot
	applyBody, _ := json.Marshal(ApplyWebSettingsRequest{
		Scope:       "chat",
		ProjectRoot: root,
		SessionID:   created.SessionID,
		Provider:    "dummy",
		Model:       "custom-switched-model",
	})
	resp, err = http.Post(ts.URL+"/api/v1/settings", "application/json", bytes.NewReader(applyBody))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/v1/settings: status=%d, want 200", resp.StatusCode)
	}

	resp, err = http.Get(ts.URL + "/api/v1/sessions/" + created.SessionID + "/context?project_root=" + url.QueryEscape(root))
	if err != nil {
		t.Fatal(err)
	}
	var ctxSnap ContextPanelSnapshot
	if err := json.NewDecoder(resp.Body).Decode(&ctxSnap); err != nil {
		_ = resp.Body.Close()
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if ctxSnap.ModelLabel != "custom-switched-model" {
		t.Fatalf("context model_label=%q, want %q", ctxSnap.ModelLabel, "custom-switched-model")
	}
}
