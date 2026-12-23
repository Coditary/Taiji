package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/session"
)

func TestHandleSearchReturnsScopedHits(t *testing.T) {
	srv, root := newTestServer(t)
	sess, err := session.New(root, "srch-1", "dummy", "chat")
	if err != nil {
		t.Fatalf("new session: %v", err)
	}
	sess.State.Name = "Docker Debugging"
	sess.State.UpdatedAt = time.Now().UTC()
	sess.State.Messages = []provider.Message{
		{Role: provider.RoleUser, Content: "How do I restart nginx inside docker?"},
		{Role: provider.RoleAssistant, Content: "Use docker compose restart nginx."},
	}
	if err := sess.Save(); err != nil {
		t.Fatalf("save session: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/search?q=nginx", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp searchResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(resp.Hits) != 1 || resp.Hits[0].SessionID != "srch-1" || resp.Hits[0].MatchKind != "content" {
		t.Fatalf("unexpected search hits: %+v", resp.Hits)
	}
}
