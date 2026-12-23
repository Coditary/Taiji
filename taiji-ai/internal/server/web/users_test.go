package web

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/session"
)

type captureToolsProvider struct {
	mu       sync.Mutex
	toolLens []int
}

func (p *captureToolsProvider) ID() string   { return "capture" }
func (p *captureToolsProvider) Type() string { return "dummy" }

func (p *captureToolsProvider) Complete(_ context.Context, req provider.CompletionRequest) (*provider.CompletionResponse, error) {
	p.mu.Lock()
	p.toolLens = append(p.toolLens, len(req.Tools))
	p.mu.Unlock()
	return &provider.CompletionResponse{
		Content: "hello isolated user",
	}, nil
}

func newUserTestServer(t *testing.T) (*Server, string, *captureToolsProvider) {
	t.Helper()
	rt, root := testWebRuntime(t)
	capProv := &captureToolsProvider{}
	rt.Providers = provider.NewStaticRegistry("capture", map[string]provider.Provider{
		"capture": capProv,
	})
	rt.Config.Providers["capture"] = rt.Config.Providers["dummy"]
	rt.Config.DefaultProvider = "capture"

	tmp := t.TempDir()
	srv := NewServer(rt, Options{
		Addr:        "0.0.0.0:0",
		LAN:         true,
		PairingCode: "PAIR1234",
		StatePath:   filepath.Join(tmp, "lan_state.json"),
		UsersPath:   filepath.Join(tmp, "users.json"),
	})
	return srv, root, capProv
}

func doReq(t *testing.T, h http.Handler, method, target, remoteAddr string, body any, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, target, &buf)
	req.RemoteAddr = remoteAddr
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func sessionCookieFromRecorder(rr *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range rr.Result().Cookies() {
		if c.Name == sessionCookieName {
			return c
		}
	}
	return nil
}

func TestLocalLoopbackIsAdminAndRemoteRequiresAuth(t *testing.T) {
	srv, _, _ := newUserTestServer(t)
	h := srv.Handler()

	// Local loopback is automatically admin without login
	rr := doReq(t, h, http.MethodGet, "/api/v1/auth/me", "127.0.0.1:4444", nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("local /auth/me status=%d body=%s", rr.Code, rr.Body.String())
	}
	var me AuthMeResponse
	if err := json.NewDecoder(rr.Body).Decode(&me); err != nil {
		t.Fatal(err)
	}
	if !me.Authenticated || me.Role != RoleAdmin || !me.Local {
		t.Fatalf("expected local admin, got %+v", me)
	}

	// Remote LAN client without cookie is not authenticated
	rr = doReq(t, h, http.MethodGet, "/api/v1/auth/me", "192.168.1.50:4444", nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("remote /auth/me status=%d body=%s", rr.Code, rr.Body.String())
	}
	me = AuthMeResponse{}
	if err := json.NewDecoder(rr.Body).Decode(&me); err != nil {
		t.Fatal(err)
	}
	if me.Authenticated || me.Local {
		t.Fatalf("expected unauthenticated remote client, got %+v", me)
	}

	// Remote client cannot access admin user management
	rr = doReq(t, h, http.MethodGet, "/api/v1/admin/users", "192.168.1.50:4444", nil, nil)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("remote /admin/users status=%d want 401", rr.Code)
	}
}

func TestUserManagementAndChatOnlyIsolation(t *testing.T) {
	srv, adminRoot, capProv := newUserTestServer(t)
	h := srv.Handler()
	localAddr := "127.0.0.1:5000"
	aliceAddr := "192.168.1.21:5000"
	bobAddr := "192.168.1.22:5000"
	remoteAdminAddr := "192.168.1.23:5000"

	// Create an admin chat session locally
	adminSess, err := session.New(adminRoot, "", "capture", "")
	if err != nil {
		t.Fatal(err)
	}

	// 1. Local admin creates alice (user), bob (user), and remoteadmin (admin)
	createUser := func(username, password, role string) UserSummary {
		t.Helper()
		rr := doReq(t, h, http.MethodPost, "/api/v1/admin/users", localAddr, CreateUserRequest{
			Username: username,
			Password: password,
			Role:     role,
		}, nil)
		if rr.Code != http.StatusCreated {
			t.Fatalf("create user %s status=%d body=%s", username, rr.Code, rr.Body.String())
		}
		var u UserSummary
		if err := json.NewDecoder(rr.Body).Decode(&u); err != nil {
			t.Fatal(err)
		}
		return u
	}

	alice := createUser("alice", "alice-secret", RoleUser)
	bob := createUser("bob", "bob-secret", RoleUser)
	_ = createUser("leo", "leo-admin-pw", RoleAdmin)

	// Duplicate username (case-insensitive) must be rejected
	rr := doReq(t, h, http.MethodPost, "/api/v1/admin/users", localAddr, CreateUserRequest{
		Username: "Alice",
		Password: "another-password",
		Role:     RoleUser,
	}, nil)
	if rr.Code != http.StatusConflict {
		t.Fatalf("duplicate username status=%d want 409", rr.Code)
	}

	// 2. Alice logs in from remote LAN IP
	login := func(username, password, addr string) *http.Cookie {
		t.Helper()
		rr := doReq(t, h, http.MethodPost, "/api/v1/auth/login", addr, LoginRequest{
			Username: username,
			Password: password,
		}, nil)
		if rr.Code != http.StatusOK {
			t.Fatalf("login %s status=%d body=%s", username, rr.Code, rr.Body.String())
		}
		c := sessionCookieFromRecorder(rr)
		if c == nil || c.Value == "" {
			t.Fatalf("missing session cookie for %s", username)
		}
		return c
	}

	// Bad password fails
	rr = doReq(t, h, http.MethodPost, "/api/v1/auth/login", aliceAddr, LoginRequest{
		Username: "alice",
		Password: "wrong",
	}, nil)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("bad login status=%d want 401", rr.Code)
	}

	aliceCookie := login("alice", "alice-secret", aliceAddr)
	bobCookie := login("bob", "bob-secret", bobAddr)
	remoteAdminCookie := login("leo", "leo-admin-pw", remoteAdminAddr)

	// 3. Alice's /auth/me reports role=user
	rr = doReq(t, h, http.MethodGet, "/api/v1/auth/me", aliceAddr, nil, aliceCookie)
	var me AuthMeResponse
	_ = json.NewDecoder(rr.Body).Decode(&me)
	if !me.Authenticated || me.Role != RoleUser || me.Username != "alice" || me.UserID != alice.ID {
		t.Fatalf("unexpected alice /auth/me: %+v", me)
	}

	// 4. Alice's health & sidebar hide local filesystem paths and admin projects
	rr = doReq(t, h, http.MethodGet, "/api/v1/health", aliceAddr, nil, aliceCookie)
	var health HealthResponse
	_ = json.NewDecoder(rr.Body).Decode(&health)
	if health.WorkDir != userWorkspaceAlias || strings.Contains(health.WorkDir, adminRoot) {
		t.Fatalf("alice health.work_dir leaked host path: %q", health.WorkDir)
	}

	rr = doReq(t, h, http.MethodGet, "/api/v1/sidebar", aliceAddr, nil, aliceCookie)
	if rr.Code != http.StatusOK {
		t.Fatalf("alice sidebar status=%d body=%s", rr.Code, rr.Body.String())
	}
	var aliceSB ProjectsSidebar
	_ = json.NewDecoder(rr.Body).Decode(&aliceSB)
	if len(aliceSB.Folders) != 0 {
		t.Fatalf("alice should have no folders, got %+v", aliceSB.Folders)
	}
	if aliceSB.CurrentProject != userWorkspaceAlias {
		t.Fatalf("alice current_project=%q want %q", aliceSB.CurrentProject, userWorkspaceAlias)
	}

	// 5. Alice CANNOT access admin workspaces, admin sessions, or admin user endpoints
	if rr := doReq(t, h, http.MethodPost, "/api/v1/workspaces/open", aliceAddr, OpenWorkspaceRequest{Path: adminRoot}, aliceCookie); rr.Code != http.StatusForbidden {
		t.Fatalf("alice open workspace status=%d want 403", rr.Code)
	}
	if rr := doReq(t, h, http.MethodPost, "/api/v1/workspaces/remove", aliceAddr, OpenWorkspaceRequest{Path: adminRoot}, aliceCookie); rr.Code != http.StatusForbidden {
		t.Fatalf("alice remove workspace status=%d want 403", rr.Code)
	}
	if rr := doReq(t, h, http.MethodGet, "/api/v1/admin/users", aliceAddr, nil, aliceCookie); rr.Code != http.StatusForbidden {
		t.Fatalf("alice list users status=%d want 403", rr.Code)
	}
	if rr := doReq(t, h, http.MethodGet, "/api/v1/sessions/"+adminSess.State.ID+"?project_root="+url.QueryEscape(adminRoot), aliceAddr, nil, aliceCookie); rr.Code != http.StatusForbidden {
		t.Fatalf("alice read admin session status=%d want 403", rr.Code)
	}
	if rr := doReq(t, h, http.MethodDelete, "/api/v1/sessions/"+adminSess.State.ID+"?project_root="+url.QueryEscape(adminRoot), aliceAddr, nil, aliceCookie); rr.Code != http.StatusForbidden {
		t.Fatalf("alice delete admin session status=%d want 403", rr.Code)
	}

	// 6. Alice creates her own chat session and sends a chat message
	rr = doReq(t, h, http.MethodPost, "/api/v1/sessions", aliceAddr, CreateSessionRequest{
		ProjectRoot: userWorkspaceAlias,
		Provider:    "capture",
	}, aliceCookie)
	if rr.Code != http.StatusCreated {
		t.Fatalf("alice create session status=%d body=%s", rr.Code, rr.Body.String())
	}
	var aliceCreated CreateSessionResponse
	_ = json.NewDecoder(rr.Body).Decode(&aliceCreated)
	if aliceCreated.ProjectRoot != userWorkspaceAlias || aliceCreated.SessionID == "" {
		t.Fatalf("unexpected alice create response: %+v", aliceCreated)
	}

	// Alice chats — must run chat-only with ZERO tools exposed to the model
	rr = doReq(t, h, http.MethodPost, "/api/v1/sessions/"+aliceCreated.SessionID+"/chat", aliceAddr, ChatRequest{
		ProjectRoot: userWorkspaceAlias,
		Goal:        "hi there",
		Provider:    "capture",
	}, aliceCookie)
	if rr.Code != http.StatusAccepted {
		t.Fatalf("alice chat status=%d body=%s", rr.Code, rr.Body.String())
	}

	// Wait for run completion
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		capProv.mu.Lock()
		n := len(capProv.toolLens)
		capProv.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	capProv.mu.Lock()
	if len(capProv.toolLens) == 0 {
		capProv.mu.Unlock()
		t.Fatal("capture provider was not called for alice's chat")
	}
	if capProv.toolLens[0] != 0 {
		got := capProv.toolLens[0]
		capProv.mu.Unlock()
		t.Fatalf("alice chat exposed %d tools to LLM, want 0 (chat-only)", got)
	}
	capProv.mu.Unlock()

	// 7. Bob CANNOT see or load Alice's session
	rr = doReq(t, h, http.MethodGet, "/api/v1/sidebar", bobAddr, nil, bobCookie)
	var bobSB ProjectsSidebar
	_ = json.NewDecoder(rr.Body).Decode(&bobSB)
	for _, p := range bobSB.Projects {
		for _, s := range p.Sessions {
			if s.ID == aliceCreated.SessionID {
				t.Fatalf("bob sidebar leaked alice's session %s", s.ID)
			}
		}
	}
	rr = doReq(t, h, http.MethodGet, "/api/v1/sessions/"+aliceCreated.SessionID+"?project_root="+url.QueryEscape(userWorkspaceAlias), bobAddr, nil, bobCookie)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("bob get alice session status=%d want 404", rr.Code)
	}

	// 8. Admin (both local and remote admin login) sees admin sessions, NOT Alice's chats
	for _, tc := range []struct {
		name   string
		addr   string
		cookie *http.Cookie
	}{
		{"local-admin", localAddr, nil},
		{"remote-admin", remoteAdminAddr, remoteAdminCookie},
	} {
		rr = doReq(t, h, http.MethodGet, "/api/v1/sidebar", tc.addr, nil, tc.cookie)
		if rr.Code != http.StatusOK {
			t.Fatalf("%s sidebar status=%d body=%s", tc.name, rr.Code, rr.Body.String())
		}
		var adminSB ProjectsSidebar
		_ = json.NewDecoder(rr.Body).Decode(&adminSB)
		for _, g := range append(adminSB.Folders, adminSB.Projects...) {
			for _, s := range g.Sessions {
				if s.ID == aliceCreated.SessionID {
					t.Fatalf("%s sidebar should not include alice's session", tc.name)
				}
			}
		}
		for _, s := range adminSB.Chats {
			if s.ID == aliceCreated.SessionID {
				t.Fatalf("%s sidebar chats should not include alice's session", tc.name)
			}
		}
	}

	// 8b. Admin can create/read independent chats under user:chats without seeing users' chats.
	rr = doReq(t, h, http.MethodPost, "/api/v1/sessions", remoteAdminAddr, CreateSessionRequest{
		ProjectRoot: userWorkspaceAlias,
		Provider:    "capture",
	}, remoteAdminCookie)
	if rr.Code != http.StatusCreated {
		t.Fatalf("admin create independent chat status=%d body=%s", rr.Code, rr.Body.String())
	}
	var adminChat CreateSessionResponse
	_ = json.NewDecoder(rr.Body).Decode(&adminChat)
	if adminChat.ProjectRoot != userWorkspaceAlias || adminChat.SessionID == "" {
		t.Fatalf("unexpected admin chat create response: %+v", adminChat)
	}
	capProv.mu.Lock()
	beforeLen := len(capProv.toolLens)
	capProv.mu.Unlock()
	// Seed a turn so listSessionsForRoot lists it in admin sidebar.Chats.
	rr = doReq(t, h, http.MethodPost, "/api/v1/sessions/"+adminChat.SessionID+"/chat", remoteAdminAddr, ChatRequest{
		ProjectRoot: userWorkspaceAlias,
		Goal:        "Admin standalone note",
		Provider:    "capture",
	}, remoteAdminCookie)
	if rr.Code != http.StatusAccepted {
		t.Fatalf("admin standalone chat run status=%d body=%s", rr.Code, rr.Body.String())
	}
	adminDeadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(adminDeadline) {
		capProv.mu.Lock()
		n := len(capProv.toolLens)
		capProv.mu.Unlock()
		if n > beforeLen {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	capProv.mu.Lock()
	if len(capProv.toolLens) <= beforeLen {
		capProv.mu.Unlock()
		t.Fatal("capture provider was not called for admin standalone chat")
	}
	if capProv.toolLens[len(capProv.toolLens)-1] != 0 {
		got := capProv.toolLens[len(capProv.toolLens)-1]
		capProv.mu.Unlock()
		t.Fatalf("admin standalone chat exposed %d tools, want 0 (chat-only)", got)
	}
	capProv.mu.Unlock()
	// Give session persistence a moment to flush summary.
	var adminAfterChat ProjectsSidebar
	foundAdminChat := false
	sbDeadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(sbDeadline) {
		rr = doReq(t, h, http.MethodGet, "/api/v1/sidebar", remoteAdminAddr, nil, remoteAdminCookie)
		adminAfterChat = ProjectsSidebar{}
		_ = json.NewDecoder(rr.Body).Decode(&adminAfterChat)
		for _, entry := range adminAfterChat.Chats {
			if entry.ID == adminChat.SessionID {
				foundAdminChat = true
				break
			}
		}
		if foundAdminChat {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !foundAdminChat {
		t.Fatalf("expected admin sidebar.Chats to include %q, got %+v", adminChat.SessionID, adminAfterChat.Chats)
	}
	// Alice must NOT see or access admin's standalone chat.
	rr = doReq(t, h, http.MethodGet, "/api/v1/sessions/"+adminChat.SessionID+"?project_root="+url.QueryEscape(userWorkspaceAlias), aliceAddr, nil, aliceCookie)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("alice reading admin standalone chat status=%d want 404", rr.Code)
	}
	// Admin still cannot pass raw path inside user-workspaces.
	uBase := srv.usersWorkspaceBaseDir()
	rr = doReq(t, h, http.MethodGet, "/api/v1/sidebar?project_root="+url.QueryEscape(uBase), remoteAdminAddr, nil, remoteAdminCookie)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("admin raw user-workspaces path status=%d want 403", rr.Code)
	}

	// 9. Remote admin can manage users (reset Bob's password -> revokes Bob's existing cookie)
	rr = doReq(t, h, http.MethodPatch, "/api/v1/admin/users/"+bob.ID, remoteAdminAddr, UpdateUserRequest{
		Password: "bob-new-password",
	}, remoteAdminCookie)
	if rr.Code != http.StatusOK {
		t.Fatalf("remote admin reset password status=%d body=%s", rr.Code, rr.Body.String())
	}
	rr = doReq(t, h, http.MethodGet, "/api/v1/sidebar", bobAddr, nil, bobCookie)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("bob old cookie after password reset status=%d want 401", rr.Code)
	}

	// 10. Logout invalidates Alice's cookie
	rr = doReq(t, h, http.MethodPost, "/api/v1/auth/logout", aliceAddr, nil, aliceCookie)
	if rr.Code != http.StatusOK {
		t.Fatalf("alice logout status=%d", rr.Code)
	}
	rr = doReq(t, h, http.MethodGet, "/api/v1/sidebar", aliceAddr, nil, aliceCookie)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("alice after logout status=%d want 401", rr.Code)
	}

	// 11. Deleting a user revokes access and removes user from list
	rr = doReq(t, h, http.MethodDelete, "/api/v1/admin/users/"+alice.ID, localAddr, nil, nil)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("delete alice status=%d body=%s", rr.Code, rr.Body.String())
	}
	rr = doReq(t, h, http.MethodPost, "/api/v1/auth/login", aliceAddr, LoginRequest{
		Username: "alice",
		Password: "alice-secret",
	}, nil)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("deleted alice login status=%d want 401", rr.Code)
	}
}

func TestUserSettingsAndContextPanelAreSanitized(t *testing.T) {
	srv, adminRoot, _ := newUserTestServer(t)
	h := srv.Handler()
	localAddr := "127.0.0.1:5000"
	userAddr := "192.168.1.30:5000"

	rr := doReq(t, h, http.MethodPost, "/api/v1/admin/users", localAddr, CreateUserRequest{
		Username: "carol",
		Password: "carol-password",
		Role:     RoleUser,
	}, nil)
	if rr.Code != http.StatusCreated {
		t.Fatalf("create carol status=%d body=%s", rr.Code, rr.Body.String())
	}
	var carol UserSummary
	_ = json.NewDecoder(rr.Body).Decode(&carol)
	rr = doReq(t, h, http.MethodPost, "/api/v1/auth/login", userAddr, LoginRequest{
		Username: "carol",
		Password: "carol-password",
	}, nil)
	cookie := sessionCookieFromRecorder(rr)

	rr = doReq(t, h, http.MethodPost, "/api/v1/sessions", userAddr, CreateSessionRequest{
		ProjectRoot: userWorkspaceAlias,
		Provider:    "capture",
	}, cookie)
	var created CreateSessionResponse
	_ = json.NewDecoder(rr.Body).Decode(&created)

	// GET settings for carol must not expose admin permissions/tools/MCP/skills
	rr = doReq(t, h, http.MethodGet, "/api/v1/settings?project_root="+url.QueryEscape(userWorkspaceAlias)+"&session_id="+created.SessionID, userAddr, nil, cookie)
	if rr.Code != http.StatusOK {
		t.Fatalf("carol settings get status=%d body=%s", rr.Code, rr.Body.String())
	}
	var st WebSettings
	_ = json.NewDecoder(rr.Body).Decode(&st)
	if len(st.BuiltinToolsAvailable) != 0 || len(st.MCPAvailable) != 0 || len(st.Permissions) != 0 {
		t.Fatalf("carol settings leaked admin capabilities: tools=%v mcp=%v perms=%v", st.BuiltinToolsAvailable, st.MCPAvailable, st.Permissions)
	}

	// POST settings with scope=project must fail with 403 Forbidden for chat-only user
	rr = doReq(t, h, http.MethodPost, "/api/v1/settings", userAddr, ApplyWebSettingsRequest{
		Scope:       "project",
		ProjectRoot: userWorkspaceAlias,
		SessionID:   created.SessionID,
		Provider:    "capture",
	}, cookie)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("carol project-scope settings status=%d want 403", rr.Code)
	}

	// Default group does NOT allow switching model/provider -> 403 Forbidden
	rr = doReq(t, h, http.MethodPost, "/api/v1/settings", userAddr, ApplyWebSettingsRequest{
		Scope:       "chat",
		ProjectRoot: userWorkspaceAlias,
		SessionID:   created.SessionID,
		Provider:    "capture",
		Model:       "alpha",
	}, cookie)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("carol ungranted model switch status=%d want 403 body=%s", rr.Code, rr.Body.String())
	}

	// Grant carol a group allowing provider=capture & model=alpha
	rr = doReq(t, h, http.MethodPost, "/api/v1/admin/groups", "127.0.0.1:4444", UpsertGroupRequest{
		ID:   "grp_model_users",
		Name: "Model Users",
		SettingsPolicy: GroupSettingsPolicy{
			ProviderAllow: []string{"capture"},
			ModelAllow:    []string{"alpha"},
		},
	}, nil)
	if rr.Code != http.StatusCreated {
		t.Fatalf("create group status=%d body=%s", rr.Code, rr.Body.String())
	}
	rr = doReq(t, h, http.MethodPatch, "/api/v1/admin/users/"+carol.ID, "127.0.0.1:4444", UpdateUserRequest{
		GroupIDs: []string{DefaultGroupID, "grp_model_users"},
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("assign group status=%d body=%s", rr.Code, rr.Body.String())
	}

	// Now POST settings with chat scope can switch to allowed provider/model
	rr = doReq(t, h, http.MethodPost, "/api/v1/settings", userAddr, map[string]any{
		"scope":        "chat",
		"project_root": userWorkspaceAlias,
		"session_id":   created.SessionID,
		"provider":     "capture",
		"model":        "alpha",
	}, cookie)
	if rr.Code != http.StatusOK {
		t.Fatalf("carol chat-scope model switch status=%d body=%s", rr.Code, rr.Body.String())
	}

	// GET context panel works for carol and never leaks admin MCP/skills/decisions
	rr = doReq(t, h, http.MethodGet, "/api/v1/sessions/"+created.SessionID+"/context?project_root="+url.QueryEscape(userWorkspaceAlias), userAddr, nil, cookie)
	if rr.Code != http.StatusOK {
		t.Fatalf("carol context status=%d body=%s", rr.Code, rr.Body.String())
	}
	var ctxSnap ContextPanelSnapshot
	_ = json.NewDecoder(rr.Body).Decode(&ctxSnap)
	if len(ctxSnap.MCPServers) != 0 || len(ctxSnap.AvailableSkills) != 0 || len(ctxSnap.Decisions) != 0 {
		t.Fatalf("carol context leaked admin metadata: %+v", ctxSnap)
	}
	if ctxSnap.ModelLabel != "alpha" {
		t.Fatalf("carol model_label=%q want alpha", ctxSnap.ModelLabel)
	}

	// GET context panel for admin root must be forbidden
	rr = doReq(t, h, http.MethodGet, "/api/v1/sessions/"+created.SessionID+"/context?project_root="+url.QueryEscape(adminRoot), userAddr, nil, cookie)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("carol adminRoot context status=%d want 403", rr.Code)
	}

	// Pending questions returns empty list and reply/reject are forbidden
	rr = doReq(t, h, http.MethodGet, "/api/v1/questions/pending", userAddr, nil, cookie)
	if rr.Code != http.StatusOK {
		t.Fatalf("carol pending questions status=%d", rr.Code)
	}
	rr = doReq(t, h, http.MethodPost, "/api/v1/questions/q1/reply", userAddr, QuestionReplyRequest{Answers: [][]string{{"yes"}}}, cookie)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("carol reply question status=%d want 403", rr.Code)
	}
}

func TestHubBroadcastIsolatedByOwner(t *testing.T) {
	h := NewHub(nil)
	defer h.Close()

	adminClient := &Client{hub: h, send: make(chan []byte, 16), ownerKey: ownerAdmin, sessionID: "shared-id"}
	aliceClient := &Client{hub: h, send: make(chan []byte, 16), ownerKey: "user:alice", sessionID: "shared-id"}
	bobClient := &Client{hub: h, send: make(chan []byte, 16), ownerKey: "user:bob", sessionID: "shared-id"}
	h.register(adminClient)
	h.register(aliceClient)
	h.register(bobClient)
	defer h.unregister(adminClient)
	defer h.unregister(aliceClient)
	defer h.unregister(bobClient)

	h.BroadcastForOwner("user:alice", "shared-id", "delta", map[string]string{"text": "secret-for-alice"})

	msg := drainOne(t, aliceClient, time.Second)
	if msg["type"] != "delta" {
		t.Fatalf("alice got %v", msg)
	}
	select {
	case leaked := <-adminClient.send:
		t.Fatalf("admin client received alice's message: %s", string(leaked))
	default:
	}
	select {
	case leaked := <-bobClient.send:
		t.Fatalf("bob client received alice's message: %s", string(leaked))
	default:
	}
}

func TestLoginPersistsAcrossServerRestartWithLongLivedCookie(t *testing.T) {
	rt, _ := testWebRuntime(t)
	tmp := t.TempDir()
	opts := Options{
		Addr:        "0.0.0.0:0",
		LAN:         true,
		PairingCode: "PAIR1234",
		StatePath:   filepath.Join(tmp, "lan_state.json"),
		UsersPath:   filepath.Join(tmp, "users.json"),
	}

	srv1 := NewServer(rt, opts)
	h1 := srv1.Handler()

	// Admin creates user locally
	rr := doReq(t, h1, http.MethodPost, "/api/v1/admin/users", "127.0.0.1:5000", CreateUserRequest{
		Username: "kumpel",
		Password: "kumpel-password",
		Role:     RoleUser,
	}, nil)
	if rr.Code != http.StatusCreated {
		t.Fatalf("create user status=%d body=%s", rr.Code, rr.Body.String())
	}

	// Remote user signs in
	rr = doReq(t, h1, http.MethodPost, "/api/v1/auth/login", "192.168.1.88:5000", LoginRequest{
		Username: "kumpel",
		Password: "kumpel-password",
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("login status=%d body=%s", rr.Code, rr.Body.String())
	}
	cookie := sessionCookieFromRecorder(rr)
	if cookie == nil {
		t.Fatal("expected session cookie after login")
	}
	const wantMinMaxAge = 365 * 24 * 60 * 60
	if cookie.MaxAge < wantMinMaxAge {
		t.Fatalf("expected long-lived cookie MaxAge >= %d, got %d", wantMinMaxAge, cookie.MaxAge)
	}
	if !cookie.HttpOnly {
		t.Fatal("expected HttpOnly session cookie")
	}

	// Restart server with the same persisted StatePath + UsersPath
	srv2 := NewServer(rt, opts)
	h2 := srv2.Handler()

	rr = doReq(t, h2, http.MethodGet, "/api/v1/auth/me", "192.168.1.88:5000", nil, cookie)
	if rr.Code != http.StatusOK {
		t.Fatalf("post-restart /auth/me status=%d body=%s", rr.Code, rr.Body.String())
	}
	var me AuthMeResponse
	if err := json.NewDecoder(rr.Body).Decode(&me); err != nil {
		t.Fatal(err)
	}
	if !me.Authenticated || me.Username != "kumpel" || me.Role != RoleUser {
		t.Fatalf("expected persisted user login after server restart, got %+v", me)
	}
}

func TestProfileRequestAndAdminApprovalFlow(t *testing.T) {
	srv, _, _ := newUserTestServer(t)
	h := srv.Handler()
	localAddr := "127.0.0.1:5000"
	guestAddr := "192.168.1.90:5000"

	// 1. /auth/me advertises signup_enabled = true by default
	rr := doReq(t, h, http.MethodGet, "/api/v1/auth/me", guestAddr, nil, nil)
	var me AuthMeResponse
	if err := json.NewDecoder(rr.Body).Decode(&me); err != nil {
		t.Fatal(err)
	}
	if !me.SignupEnabled {
		t.Fatalf("expected signup_enabled=true by default, got %+v", me)
	}

	// 2. Guest submits a profile request
	rr = doReq(t, h, http.MethodPost, "/api/v1/auth/register", guestAddr, LoginRequest{
		Username: "gast",
		Password: "gast-password",
	}, nil)
	if rr.Code != http.StatusAccepted {
		t.Fatalf("register status=%d body=%s", rr.Code, rr.Body.String())
	}

	// 3. Guest cannot log in while still pending
	rr = doReq(t, h, http.MethodPost, "/api/v1/auth/login", guestAddr, LoginRequest{
		Username: "gast",
		Password: "gast-password",
	}, nil)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("pending login status=%d want 403 body=%s", rr.Code, rr.Body.String())
	}

	// 4. Local admin sees pending user in /api/v1/admin/users
	rr = doReq(t, h, http.MethodGet, "/api/v1/admin/users", localAddr, nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("admin users list status=%d body=%s", rr.Code, rr.Body.String())
	}
	var list UsersListResponse
	if err := json.NewDecoder(rr.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	if len(list.Users) != 1 || list.Users[0].Username != "gast" || list.Users[0].Status != StatusPending {
		t.Fatalf("expected 1 pending user gast, got %+v", list.Users)
	}
	if !list.AllowSignup {
		t.Fatal("expected AllowSignup=true")
	}

	// 5. External TUI manager approves gast directly on disk -> server sees it immediately!
	mgr := NewAdminManager(srv.opts.UsersPath, srv.opts.StatePath, "")
	if _, err := mgr.ApproveUser(list.Users[0].ID, RoleUser); err != nil {
		t.Fatalf("external approve failed: %v", err)
	}

	// 6. Now guest can log in immediately without restarting server
	rr = doReq(t, h, http.MethodPost, "/api/v1/auth/login", guestAddr, LoginRequest{
		Username: "gast",
		Password: "gast-password",
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("approved login status=%d body=%s", rr.Code, rr.Body.String())
	}

	// 7. Admin disables self-registration
	allowFalse := false
	rr = doReq(t, h, http.MethodPatch, "/api/v1/admin/settings", localAddr, UpdateAdminSettingsRequest{
		AllowSignup: &allowFalse,
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("update admin settings status=%d body=%s", rr.Code, rr.Body.String())
	}
	rr = doReq(t, h, http.MethodPost, "/api/v1/auth/register", guestAddr, LoginRequest{
		Username: "blocked",
		Password: "blocked-password",
	}, nil)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("disabled register status=%d want 403", rr.Code)
	}
}

func TestRevokePairedDevicesKicksAdminPairedDeviceOnly(t *testing.T) {
	srv, _, _ := newUserTestServer(t)
	h := srv.Handler()
	localAddr := "127.0.0.1:5000"
	friendAddr := "192.168.1.40:5000"
	userAddr := "192.168.1.41:5000"

	// Create normal user & log in
	rr := doReq(t, h, http.MethodPost, "/api/v1/admin/users", localAddr, CreateUserRequest{
		Username: "alice",
		Password: "alice-password",
		Role:     RoleUser,
	}, nil)
	if rr.Code != http.StatusCreated {
		t.Fatalf("create user status=%d", rr.Code)
	}
	rr = doReq(t, h, http.MethodPost, "/api/v1/auth/login", userAddr, LoginRequest{
		Username: "alice",
		Password: "alice-password",
	}, nil)
	aliceCookie := sessionCookieFromRecorder(rr)

	// Friend pairs with admin code
	rr = doReq(t, h, http.MethodPost, "/api/v1/pair", friendAddr, map[string]string{"code": "PAIR1234"}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("pair status=%d", rr.Code)
	}
	friendCookie := sessionCookieFromRecorder(rr)

	// Admin revokes all paired devices
	rr = doReq(t, h, http.MethodPost, "/api/v1/admin/paired-devices/revoke", localAddr, nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("revoke paired status=%d body=%s", rr.Code, rr.Body.String())
	}

	// Friend's paired admin cookie is now rejected
	rr = doReq(t, h, http.MethodGet, "/api/v1/health", friendAddr, nil, friendCookie)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("revoked paired device got status=%d want 401", rr.Code)
	}

	// Alice's normal user session still works!
	rr = doReq(t, h, http.MethodGet, "/api/v1/health", userAddr, nil, aliceCookie)
	if rr.Code != http.StatusOK {
		t.Fatalf("alice user session should still work, got %d", rr.Code)
	}
}

func TestLANRuntimeFileAndQRRender(t *testing.T) {
	path := filepath.Join(t.TempDir(), "web_lan_runtime.json")
	info := LANRuntimeInfo{
		PID:          os.Getpid(),
		Addr:         "0.0.0.0:7331",
		LoginURL:     "http://192.168.1.10:7331/",
		AdminPairURL: "http://192.168.1.10:7331/pair?code=TEST1234",
		PairingCode:  "TEST1234",
	}
	if err := WriteLANRuntime(path, info); err != nil {
		t.Fatalf("WriteLANRuntime: %v", err)
	}
	got, ok := ReadActiveLANRuntime(path)
	if !ok {
		t.Fatal("expected active LAN runtime")
	}
	if got.LoginURL != info.LoginURL || got.AdminPairURL != info.AdminPairURL || got.PairingCode != info.PairingCode {
		t.Fatalf("unexpected runtime info: %+v", got)
	}
	qr := RenderQRHalfBlock(info.LoginURL)
	if !strings.Contains(qr, "\n") || len(qr) < 40 {
		t.Fatalf("expected multi-line QR string, got %q", qr)
	}
	ClearLANRuntime(path)
	if _, ok := ReadActiveLANRuntime(path); ok {
		t.Fatal("expected cleared LAN runtime to return false")
	}
}

func TestUserSelfUpdateAndAdminRenamePreventsDuplicates(t *testing.T) {
	srv, _, _ := newUserTestServer(t)
	h := srv.Handler()
	localAddr := "127.0.0.1:5000"
	aliceAddr := "192.168.1.51:5000"

	createUser := func(username, password, role string) UserSummary {
		t.Helper()
		rr := doReq(t, h, http.MethodPost, "/api/v1/admin/users", localAddr, CreateUserRequest{
			Username: username,
			Password: password,
			Role:     role,
		}, nil)
		if rr.Code != http.StatusCreated {
			t.Fatalf("create user %s status=%d body=%s", username, rr.Code, rr.Body.String())
		}
		var u UserSummary
		if err := json.NewDecoder(rr.Body).Decode(&u); err != nil {
			t.Fatal(err)
		}
		return u
	}

	alice := createUser("alice", "alice-pw1", RoleUser)
	_ = createUser("bob", "bob-pw1", RoleUser)

	// Alice logs in
	rr := doReq(t, h, http.MethodPost, "/api/v1/auth/login", aliceAddr, LoginRequest{
		Username: "alice",
		Password: "alice-pw1",
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("alice login status=%d body=%s", rr.Code, rr.Body.String())
	}
	aliceCookie := sessionCookieFromRecorder(rr)

	// 1. Alice cannot rename herself to an existing username ("Bob" case-insensitive)
	rr = doReq(t, h, http.MethodPatch, "/api/v1/auth/me", aliceAddr, UpdateSelfRequest{
		Username: "Bob",
	}, aliceCookie)
	if rr.Code != http.StatusConflict {
		t.Fatalf("self rename to duplicate status=%d want 409 body=%s", rr.Code, rr.Body.String())
	}

	// 2. Alice cannot change password with wrong current_password
	rr = doReq(t, h, http.MethodPatch, "/api/v1/auth/me", aliceAddr, UpdateSelfRequest{
		CurrentPassword: "wrong-password",
		NewPassword:     "alice-pw2",
	}, aliceCookie)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("self password change with wrong current status=%d want 401 body=%s", rr.Code, rr.Body.String())
	}

	// 3. Alice successfully renames herself and keeps her session active
	rr = doReq(t, h, http.MethodPatch, "/api/v1/auth/me", aliceAddr, UpdateSelfRequest{
		Username: "alicia",
	}, aliceCookie)
	if rr.Code != http.StatusOK {
		t.Fatalf("self rename status=%d body=%s", rr.Code, rr.Body.String())
	}
	var updated UserSummary
	if err := json.NewDecoder(rr.Body).Decode(&updated); err != nil {
		t.Fatal(err)
	}
	if updated.Username != "alicia" || updated.Role != RoleUser {
		t.Fatalf("unexpected updated user: %+v", updated)
	}

	// /auth/me immediately reflects new username without re-login
	rr = doReq(t, h, http.MethodGet, "/api/v1/auth/me", aliceAddr, nil, aliceCookie)
	var me AuthMeResponse
	_ = json.NewDecoder(rr.Body).Decode(&me)
	if me.Username != "alicia" || me.Role != RoleUser {
		t.Fatalf("expected /auth/me username=alicia role=user, got %+v", me)
	}

	// 4. Alice successfully changes her own password with valid current_password
	rr = doReq(t, h, http.MethodPatch, "/api/v1/auth/me", aliceAddr, UpdateSelfRequest{
		CurrentPassword: "alice-pw1",
		NewPassword:     "alice-pw2",
	}, aliceCookie)
	if rr.Code != http.StatusOK {
		t.Fatalf("self password change status=%d body=%s", rr.Code, rr.Body.String())
	}

	// Can log in with new username and new password
	rr = doReq(t, h, http.MethodPost, "/api/v1/auth/login", aliceAddr, LoginRequest{
		Username: "alicia",
		Password: "alice-pw2",
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("login with new username+password status=%d body=%s", rr.Code, rr.Body.String())
	}

	// 5. Admin cannot rename alice to "bob" (duplicate)
	rr = doReq(t, h, http.MethodPatch, "/api/v1/admin/users/"+alice.ID, localAddr, UpdateUserRequest{
		Username: "BOB",
	}, nil)
	if rr.Code != http.StatusConflict {
		t.Fatalf("admin rename to duplicate status=%d want 409 body=%s", rr.Code, rr.Body.String())
	}

	// 6. Admin can rename alice to a unique name
	rr = doReq(t, h, http.MethodPatch, "/api/v1/admin/users/"+alice.ID, localAddr, UpdateUserRequest{
		Username: "alicia_admin",
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("admin rename status=%d body=%s", rr.Code, rr.Body.String())
	}
}

func TestDeleteUserPurgesChatsAndBothRuntimeDirs(t *testing.T) {
	srv, _, _ := newUserTestServer(t)
	h := srv.Handler()
	localAddr := "127.0.0.1:5000"

	rr := doReq(t, h, http.MethodPost, "/api/v1/admin/users", localAddr, CreateUserRequest{
		Username: "charlie",
		Password: "charlie-password",
		Role:     RoleUser,
	}, nil)
	if rr.Code != http.StatusCreated {
		t.Fatalf("create charlie status=%d body=%s", rr.Code, rr.Body.String())
	}
	var charlie UserSummary
	_ = json.NewDecoder(rr.Body).Decode(&charlie)

	uRoot, err := srv.userWorkspaceRoot(charlie.ID)
	if err != nil {
		t.Fatalf("userWorkspaceRoot: %v", err)
	}
	localSessDir := filepath.Join(taijicfg.RuntimeDirForRoot(uRoot, true), "sessions")
	managedSessDir := filepath.Join(taijicfg.ManagedRuntimeDir(uRoot), "sessions")
	if err := os.MkdirAll(localSessDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(managedSessDir, 0o700); err != nil {
		t.Fatal(err)
	}
	localChat := filepath.Join(localSessDir, "chat_local.json")
	managedChat := filepath.Join(managedSessDir, "chat_managed.json")
	if err := os.WriteFile(localChat, []byte(`{"id":"chat_local"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(managedChat, []byte(`{"id":"chat_managed"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	rr = doReq(t, h, http.MethodDelete, "/api/v1/admin/users/"+charlie.ID, localAddr, nil, nil)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("delete charlie status=%d body=%s", rr.Code, rr.Body.String())
	}

	for _, p := range []string{localChat, managedChat, uRoot, taijicfg.ManagedRuntimeDir(uRoot)} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("expected %s to be deleted after user removal, stat err=%v", p, err)
		}
	}
}
