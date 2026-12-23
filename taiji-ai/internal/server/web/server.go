package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/coder/websocket"

	"github.com/coditary/taiji/internal/config"
	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/question"
	"github.com/coditary/taiji/internal/runtime"
	"github.com/coditary/taiji/internal/session"
)

const sessionCookieName = "taiji_web_session"

// Options configures the web server.
type Options struct {
	Addr        string
	Token       string
	AllowRemote bool
	// LAN binds the UI to the local network and requires a pairing code.
	LAN         bool
	PairingCode string
	// StatePath persists paired LAN device tokens and stable server_id across restarts.
	StatePath string
	// UsersPath persists web user accounts (username + salted PBKDF2 hash + role).
	UsersPath string
	// APKPath optionally overrides the pre-built base Android APK path.
	APKPath string
	// ServerName optionally overrides the display name announced to mobile clients.
	ServerName string
}

// Server hosts REST, WebSocket, and static assets.
type Server struct {
	rt         *runtime.Runtime
	opts       Options
	mux        *http.ServeMux
	hub        *Hub
	runner     *Runner
	devices    *deviceStore
	users      *userStore
	groups     *groupStore
	userPrefs  *userPrefsStore
	projects   *config.WorkspaceProjectStore
	sessMu     sync.Mutex
	pairFails  map[string]int
	loginFails map[string]int
}

// NewServer builds a web server.
func NewServer(rt *runtime.Runtime, opts Options) *Server {
	if strings.TrimSpace(opts.Addr) == "" {
		opts.Addr = "127.0.0.1:7331"
	}
	if rt != nil && rt.Questions != nil {
		rt.Questions.SetPrompter(nil)
	}
	hub := NewHub(rt)
	s := &Server{
		rt:         rt,
		opts:       opts,
		mux:        http.NewServeMux(),
		hub:        hub,
		runner:     &Runner{hub: hub, rt: rt},
		devices:    newDeviceStore(opts.StatePath),
		users:      newUserStore(opts.UsersPath),
		groups:     newGroupStore(defaultGroupsPath(opts.UsersPath)),
		userPrefs:  newUserPrefsStore(defaultUserPrefsPath(opts.UsersPath)),
		projects:   config.NewWorkspaceProjectStore(defaultWorkspaceProjectsPath(opts.UsersPath)),
		pairFails:  map[string]int{},
		loginFails: map[string]int{},
	}
	s.routes()
	return s
}

// Handler returns the HTTP handler.
func (s *Server) Handler() http.Handler {
	return s.chain(s.mux)
}

// ListenAndServe validates the bind address and serves HTTP.
func (s *Server) ListenAndServe() error {
	if err := ValidateListenAddr(s.opts.Addr, s.opts); err != nil {
		return err
	}
	return http.ListenAndServe(s.opts.Addr, s.Handler())
}

// Shutdown closes the hub.
func (s *Server) Shutdown() {
	if s != nil && s.hub != nil {
		s.hub.Close()
	}
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /api/v1/auth/me", s.handleAuthMe)
	s.mux.HandleFunc("PATCH /api/v1/auth/me", s.handleAuthUpdateMe)
	s.mux.HandleFunc("POST /api/v1/auth/register", s.handleAuthRegister)
	s.mux.HandleFunc("POST /api/v1/auth/login", s.handleAuthLogin)
	s.mux.HandleFunc("POST /api/v1/auth/logout", s.handleAuthLogout)
	s.mux.HandleFunc("GET /api/v1/admin/users", s.handleAdminUsersList)
	s.mux.HandleFunc("POST /api/v1/admin/users", s.handleAdminUsersCreate)
	s.mux.HandleFunc("POST /api/v1/admin/users/{userId}/approve", s.handleAdminUsersApprove)
	s.mux.HandleFunc("PATCH /api/v1/admin/users/{userId}", s.handleAdminUsersUpdate)
	s.mux.HandleFunc("DELETE /api/v1/admin/users/{userId}", s.handleAdminUsersDelete)
	s.mux.HandleFunc("GET /api/v1/admin/groups", s.handleAdminGroupsList)
	s.mux.HandleFunc("POST /api/v1/admin/groups", s.handleAdminGroupsCreate)
	s.mux.HandleFunc("PATCH /api/v1/admin/groups/{groupId}", s.handleAdminGroupsUpdate)
	s.mux.HandleFunc("DELETE /api/v1/admin/groups/{groupId}", s.handleAdminGroupsDelete)
	s.mux.HandleFunc("PATCH /api/v1/admin/settings", s.handleAdminSettingsUpdate)
	s.mux.HandleFunc("POST /api/v1/admin/paired-devices/revoke", s.handleAdminRevokePaired)
	s.mux.HandleFunc("POST /api/v1/pair", s.handlePair)
	s.mux.HandleFunc("GET /api/v1/mobile/status", s.handleMobileStatus)
	s.mux.HandleFunc("GET /api/v1/mobile/taiji.apk", s.handleDownloadAPK)
	s.mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/v1/sidebar", s.handleSidebar)
	s.mux.HandleFunc("POST /api/v1/workspaces/open", s.handleWorkspaceOpen)
	s.mux.HandleFunc("POST /api/v1/workspaces/remove", s.handleWorkspaceRemove)
	s.mux.HandleFunc("GET /api/v1/projects", s.handleWorkspaceProjectsList)
	s.mux.HandleFunc("POST /api/v1/projects", s.handleWorkspaceProjectsCreate)
	s.mux.HandleFunc("GET /api/v1/projects/{projectId}", s.handleWorkspaceProjectsGet)
	s.mux.HandleFunc("PATCH /api/v1/projects/{projectId}", s.handleWorkspaceProjectsUpdate)
	s.mux.HandleFunc("DELETE /api/v1/projects/{projectId}", s.handleWorkspaceProjectsDelete)
	s.mux.HandleFunc("POST /api/v1/projects/{projectId}/folders", s.handleWorkspaceProjectsAddFolder)
	s.mux.HandleFunc("DELETE /api/v1/projects/{projectId}/folders", s.handleWorkspaceProjectsRemoveFolder)
	s.mux.HandleFunc("POST /api/v1/sessions", s.handleCreateSession)
	s.mux.HandleFunc("GET /api/v1/sessions/{sessionId}", s.handleGetSession)
	s.mux.HandleFunc("DELETE /api/v1/sessions/{sessionId}", s.handleDeleteSession)
	s.mux.HandleFunc("POST /api/v1/sessions/{sessionId}/chat", s.handleChat)
	s.mux.HandleFunc("POST /api/v1/sessions/{sessionId}/cancel", s.handleCancel)
	s.mux.HandleFunc("GET /api/v1/questions/pending", s.handleQuestionsPending)
	s.mux.HandleFunc("POST /api/v1/questions/{requestId}/reply", s.handleQuestionReply)
	s.mux.HandleFunc("POST /api/v1/questions/{requestId}/reject", s.handleQuestionReject)
	s.mux.HandleFunc("GET /api/v1/sessions/{sessionId}/context", s.handleContextPanel)
	s.mux.HandleFunc("GET /api/v1/sessions/{sessionId}/agents/{agentId}/transcript", s.handleAgentTranscript)
	s.mux.HandleFunc("GET /api/v1/settings", s.handleSettingsGet)
	s.mux.HandleFunc("POST /api/v1/settings", s.handleSettingsPost)
	s.mux.HandleFunc("GET /api/v1/stt/status", s.handleSTTStatus)
	s.mux.HandleFunc("POST /api/v1/stt/transcribe", s.handleSTTTranscribe)
	s.mux.HandleFunc("GET /api/v1/tts/status", s.handleTTSStatus)
	s.mux.HandleFunc("POST /api/v1/tts/script", s.handleTTSScript)
	s.mux.HandleFunc("POST /api/v1/tts/speak", s.handleTTSSpeak)
	s.mux.HandleFunc("GET /api/v1/settings/personal", s.handlePersonalSettingsGet)
	s.mux.HandleFunc("PATCH /api/v1/settings/personal", s.handlePersonalSettingsPatch)
	s.mux.HandleFunc("GET /api/v1/providers/{providerId}/models", s.handleProviderModels)
	s.mux.HandleFunc("GET /api/v1/ws", s.handleWS)
	s.mux.HandleFunc("GET /pair", s.handlePairLanding)
	s.mux.Handle("/", spaHandler())
}

func (s *Server) chain(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if s.opts.LAN && !clientIsLocalNetwork(r) {
			writeJSON(w, http.StatusForbidden, APIError{Error: "LAN only", Code: "forbidden"})
			return
		}
		p := s.resolvePrincipal(r)
		if !isAuthPublicPath(r) && !p.Authenticated {
			msg := "unauthorized"
			if s.opts.LAN {
				msg = "sign in or pair this device first"
			}
			writeJSON(w, http.StatusUnauthorized, APIError{Error: msg, Code: "forbidden"})
			return
		}
		next.ServeHTTP(w, r.WithContext(withPrincipal(r.Context(), p)))
	})
}

func authTokenFromRequest(r *http.Request) string {
	if h := r.Header.Get("Authorization"); strings.HasPrefix(strings.ToLower(h), "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	if t := r.URL.Query().Get("token"); t != "" {
		return t
	}
	if proto := r.Header.Get("Sec-WebSocket-Protocol"); proto != "" {
		for _, part := range strings.Split(proto, ",") {
			part = strings.TrimSpace(part)
			if strings.HasPrefix(part, "token.") {
				return strings.TrimPrefix(part, "token.")
			}
		}
	}
	return ""
}

// ValidateListenAddr enforces loopback-only binds unless remote+token are set.
func ValidateListenAddr(addr string, opts Options) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if isLoopback(host) {
		return nil
	}
	if opts.LAN {
		return nil
	}
	if opts.AllowRemote && strings.TrimSpace(opts.Token) != "" {
		return nil
	}
	return fmt.Errorf("non-loopback bind %q requires --allow-remote and --token", addr)
}

func isLoopback(host string) bool {
	host = strings.Trim(strings.TrimSpace(host), "[]")
	if host == "localhost" || host == "127.0.0.1" || host == "::1" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (s *Server) checkWSOrigin(origin string) bool {
	lan := s != nil && s.opts.LAN
	return checkWSOrigin(origin, lan)
}

func checkWSOrigin(origin string, lan bool) bool {
	origin = strings.TrimSpace(origin)
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	host := strings.ToLower(strings.Trim(u.Hostname(), "[]"))
	if host == "localhost" || host == "127.0.0.1" || host == "::1" {
		return true
	}
	if strings.HasSuffix(host, ".ts.net") {
		return true
	}
	if !lan {
		return false
	}
	if strings.HasSuffix(host, ".local") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast())
}

func (s *Server) validateProjectRoot(raw string) (string, error) {
	root := filepath.Clean(strings.TrimSpace(raw))
	if root == "" || root == "." {
		return "", errors.New("project_root is required")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	abs = filepath.Clean(abs)

	if s.rt != nil && s.rt.Config != nil && strings.TrimSpace(s.rt.Config.Root) != "" {
		if cfgAbs, err := filepath.Abs(filepath.Clean(s.rt.Config.Root)); err == nil && filepath.Clean(cfgAbs) == abs {
			return abs, nil
		}
	}

	check := func(entries []taijicfg.ProjectEntry) bool {
		for _, e := range entries {
			if filepath.Clean(e.Root) == abs {
				return true
			}
		}
		return false
	}
	// Use empty current root so client-supplied paths are not auto-registered as visible.
	folders, _ := taijicfg.VisibleFolders("")
	if check(folders) {
		return abs, nil
	}
	projects, _ := taijicfg.VisibleProjects("")
	if check(projects) {
		return abs, nil
	}
	return "", fmt.Errorf("project_root not allowed")
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	p := principalFromContext(r.Context())
	workDir := ""
	defaultProvider := ""
	var providerIDs []string
	if s.rt != nil && s.rt.Config != nil {
		if p.IsChatOnlyUser() {
			workDir = userWorkspaceAlias
		} else {
			workDir = s.rt.Config.Root
		}
		defaultProvider = s.rt.Config.DefaultProvider
	}
	if s.rt != nil && s.rt.Providers != nil {
		for _, info := range s.rt.Providers.List() {
			providerIDs = append(providerIDs, info.ID)
		}
		sort.Strings(providerIDs)
	}
	writeJSON(w, http.StatusOK, HealthResponse{
		OK:              true,
		Version:         version,
		UIBuild:         embeddedUIBuildID(),
		WorkDir:         workDir,
		DefaultProvider: defaultProvider,
		Providers:       providerIDs,
	})
}

func (s *Server) handleSidebar(w http.ResponseWriter, r *http.Request) {
	p := principalFromContext(r.Context())
	if p.IsChatOnlyUser() {
		diskRoot, displayRoot, err := s.resolveWorkspaceRoot(p, r.URL.Query().Get("project_root"), true)
		if err != nil {
			writeJSON(w, http.StatusForbidden, APIError{Error: err.Error(), Code: "forbidden"})
			return
		}
		sidebar, err := session.BuildUserSidebar(diskRoot, displayRoot, "Chats", r.URL.Query().Get("session_id"))
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, APIError{Error: err.Error(), Code: "internal"})
			return
		}
		writeJSON(w, http.StatusOK, sidebar)
		return
	}

	root, _, err := s.resolveWorkspaceRoot(p, r.URL.Query().Get("project_root"), true)
	if err != nil {
		writeJSON(w, http.StatusForbidden, APIError{Error: err.Error(), Code: "forbidden"})
		return
	}
	sidebar, err := session.BuildSidebar(root, r.URL.Query().Get("session_id"))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, APIError{Error: err.Error(), Code: "internal"})
		return
	}
	writeJSON(w, http.StatusOK, sidebar)
}

func (s *Server) handleWorkspaceOpen(w http.ResponseWriter, r *http.Request) {
	p := principalFromContext(r.Context())
	if !p.IsAdmin() && !p.Policy.Capabilities.Projects.Create {
		writeJSON(w, http.StatusForbidden, APIError{Error: "project creation not allowed by your group policy", Code: "forbidden"})
		return
	}
	var body OpenWorkspaceRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	path := strings.TrimSpace(body.Path)
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		writeJSON(w, http.StatusBadRequest, APIError{Error: "not a directory", Code: "bad_request"})
		return
	}
	abs, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, APIError{Error: err.Error(), Code: "bad_request"})
		return
	}
	if s.isInsideUsersWorkspace(abs) {
		writeJSON(w, http.StatusForbidden, APIError{Error: "cannot open user chat storage as workspace", Code: "forbidden"})
		return
	}
	if !p.IsAdmin() && !IsFolderAllowed(abs, p.Policy.Resources.Folders) {
		writeJSON(w, http.StatusForbidden, APIError{Error: "folder not allowed by your group policy", Code: "forbidden"})
		return
	}
	if err := taijicfg.RegisterProject(abs, body.Local); err != nil {
		writeJSON(w, http.StatusInternalServerError, APIError{Error: err.Error(), Code: "internal"})
		return
	}
	sidebar, err := session.BuildSidebar(abs, "")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, APIError{Error: err.Error(), Code: "internal"})
		return
	}
	writeJSON(w, http.StatusOK, sidebar)
}

func (s *Server) handleWorkspaceRemove(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	var body OpenWorkspaceRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	root, err := s.validateProjectRoot(body.Path)
	if err != nil {
		writeJSON(w, http.StatusForbidden, APIError{Error: err.Error(), Code: "forbidden"})
		return
	}
	if err := taijicfg.UnregisterProject(root); err != nil {
		writeJSON(w, http.StatusInternalServerError, APIError{Error: err.Error(), Code: "internal"})
		return
	}
	sidebar, err := session.BuildSidebar("", "")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, APIError{Error: err.Error(), Code: "internal"})
		return
	}
	writeJSON(w, http.StatusOK, sidebar)
}

func (s *Server) handleCreateSession(w http.ResponseWriter, r *http.Request) {
	p := principalFromContext(r.Context())
	var body CreateSessionRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	diskRoot, displayRoot, err := s.resolveWorkspaceRoot(p, body.ProjectRoot, false)
	if err != nil {
		writeJSON(w, http.StatusForbidden, APIError{Error: err.Error(), Code: "forbidden"})
		return
	}
	sess, err := session.New(diskRoot, "", body.Provider, "")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, APIError{Error: err.Error(), Code: "internal"})
		return
	}
	writeJSON(w, http.StatusCreated, CreateSessionResponse{
		SessionID:   sess.State.ID,
		ProjectRoot: displayRoot,
		Name:        sess.State.Name,
	})
}

func (s *Server) handleGetSession(w http.ResponseWriter, r *http.Request) {
	p := principalFromContext(r.Context())
	sessionID := r.PathValue("sessionId")
	diskRoot, displayRoot, err := s.resolveWorkspaceRoot(p, r.URL.Query().Get("project_root"), false)
	if err != nil {
		writeJSON(w, http.StatusForbidden, APIError{Error: err.Error(), Code: "forbidden"})
		return
	}
	snap, err := s.hub.SnapshotForOwner(p.OwnerKey(), diskRoot, displayRoot, sessionID, p.IsChatOnlyUser())
	if err != nil {
		writeJSON(w, http.StatusNotFound, APIError{Error: err.Error(), Code: "not_found"})
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleDeleteSession(w http.ResponseWriter, r *http.Request) {
	p := principalFromContext(r.Context())
	sessionID := r.PathValue("sessionId")
	diskRoot, _, err := s.resolveWorkspaceRoot(p, r.URL.Query().Get("project_root"), false)
	if err != nil {
		writeJSON(w, http.StatusForbidden, APIError{Error: err.Error(), Code: "forbidden"})
		return
	}
	s.runner.CancelSessionForOwner(p.OwnerKey(), sessionID)
	if err := session.Delete(diskRoot, sessionID); err != nil {
		writeJSON(w, http.StatusNotFound, APIError{Error: err.Error(), Code: "not_found"})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	p := principalFromContext(r.Context())
	sessionID := r.PathValue("sessionId")
	var body ChatRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	diskRoot, _, err := s.resolveWorkspaceRoot(p, body.ProjectRoot, false)
	if err != nil {
		writeJSON(w, http.StatusForbidden, APIError{Error: err.Error(), Code: "forbidden"})
		return
	}
	runID, err := s.runner.StartChatForOwnerWithPolicy(r.Context(), p.OwnerKey(), diskRoot, sessionID, body.Goal, body.Provider, body.Think, p.IsChatOnlyUser(), p.Policy)
	if errors.Is(err, ErrRunAlreadyActive) {
		writeJSON(w, http.StatusConflict, APIError{Error: err.Error(), Code: "conflict"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, APIError{Error: err.Error(), Code: "bad_request"})
		return
	}
	writeJSON(w, http.StatusAccepted, ChatAcceptedResponse{RunID: runID, SessionID: sessionID})
}

func (s *Server) handleCancel(w http.ResponseWriter, r *http.Request) {
	p := principalFromContext(r.Context())
	sessionID := r.PathValue("sessionId")
	s.runner.CancelSessionForOwner(p.OwnerKey(), sessionID)
	writeJSON(w, http.StatusOK, OKResponse{OK: true})
}

func (s *Server) handleQuestionsPending(w http.ResponseWriter, r *http.Request) {
	p := principalFromContext(r.Context())
	if p.IsChatOnlyUser() {
		writeJSON(w, http.StatusOK, PendingQuestionsResponse{Requests: []question.Request{}})
		return
	}
	filter := strings.TrimSpace(r.URL.Query().Get("session_id"))
	var out []question.Request
	if s.rt != nil && s.rt.Questions != nil {
		for _, req := range s.rt.Questions.ListPending() {
			if filter == "" || req.SessionID == filter {
				out = append(out, req)
			}
		}
	}
	if out == nil {
		out = []question.Request{}
	}
	writeJSON(w, http.StatusOK, PendingQuestionsResponse{Requests: out})
}

func (s *Server) handleQuestionReply(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	requestID := r.PathValue("requestId")
	var body QuestionReplyRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	if s.rt == nil || s.rt.Questions == nil {
		writeJSON(w, http.StatusInternalServerError, APIError{Error: "questions unavailable", Code: "internal"})
		return
	}
	pending := s.rt.Questions.ListPending()
	var sessionID string
	for _, req := range pending {
		if req.ID == requestID {
			sessionID = req.SessionID
			break
		}
	}
	if err := s.rt.Questions.Reply(question.ReplyInput{RequestID: requestID, Answers: body.Answers}); err != nil {
		writeJSON(w, http.StatusNotFound, APIError{Error: err.Error(), Code: "not_found"})
		return
	}
	if sessionID != "" {
		s.hub.Broadcast(sessionID, "question_resolved", map[string]string{
			"request_id": requestID,
			"status":     "replied",
		})
	}
	writeJSON(w, http.StatusOK, OKResponse{OK: true})
}

func (s *Server) handleQuestionReject(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	requestID := r.PathValue("requestId")
	if s.rt == nil || s.rt.Questions == nil {
		writeJSON(w, http.StatusInternalServerError, APIError{Error: "questions unavailable", Code: "internal"})
		return
	}
	pending := s.rt.Questions.ListPending()
	var sessionID string
	for _, req := range pending {
		if req.ID == requestID {
			sessionID = req.SessionID
			break
		}
	}
	if err := s.rt.Questions.Reject(requestID); err != nil {
		writeJSON(w, http.StatusNotFound, APIError{Error: err.Error(), Code: "not_found"})
		return
	}
	if sessionID != "" {
		s.hub.Broadcast(sessionID, "question_resolved", map[string]string{
			"request_id": requestID,
			"status":     "rejected",
		})
	}
	writeJSON(w, http.StatusOK, OKResponse{OK: true})
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	p := principalFromContext(r.Context())
	origin := r.Header.Get("Origin")
	if !s.checkWSOrigin(origin) {
		http.Error(w, "forbidden origin", http.StatusForbidden)
		return
	}
	diskRoot, displayRoot, err := s.resolveWorkspaceRoot(p, r.URL.Query().Get("project_root"), false)
	if err != nil {
		writeJSON(w, http.StatusForbidden, APIError{Error: err.Error(), Code: "forbidden"})
		return
	}
	sessionID := strings.TrimSpace(r.URL.Query().Get("session_id"))

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
	})
	if err != nil {
		return
	}

	client := &Client{
		hub:         s.hub,
		conn:        conn,
		send:        make(chan []byte, sendQueueSize),
		ownerKey:    p.OwnerKey(),
		sessionID:   sessionID,
		projectRoot: diskRoot,
		displayRoot: displayRoot,
	}
	s.hub.register(client)

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	go client.writePump(ctx)

	if sessionID != "" {
		snap, err := s.hub.SnapshotForOwner(p.OwnerKey(), diskRoot, displayRoot, sessionID, p.IsChatOnlyUser())
		if err == nil {
			s.hub.Send(client, "snapshot", snap)
		}
	}

	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			client.drop()
			return
		}
		var msg struct {
			Type    string          `json:"type"`
			Payload json.RawMessage `json:"payload"`
		}
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		switch msg.Type {
		case "subscribe":
			var sub struct {
				ProjectRoot string `json:"project_root"`
				SessionID   string `json:"session_id"`
			}
			if json.Unmarshal(msg.Payload, &sub) == nil {
				if nextDisk, nextDisplay, err := s.resolveWorkspaceRoot(p, sub.ProjectRoot, false); err == nil {
					client.projectRoot = nextDisk
					client.displayRoot = nextDisplay
					s.hub.setClientSession(client, sub.SessionID)
					if snap, err := s.hub.SnapshotForOwner(p.OwnerKey(), nextDisk, nextDisplay, sub.SessionID, p.IsChatOnlyUser()); err == nil {
						s.hub.Send(client, "snapshot", snap)
					}
				}
			}
		case "chat":
			var chat struct {
				Goal     string `json:"goal"`
				Provider string `json:"provider"`
				Think    string `json:"think"`
			}
			if json.Unmarshal(msg.Payload, &chat) == nil && client.sessionID != "" {
				_, _ = s.runner.StartChatForOwnerWithPolicy(ctx, p.OwnerKey(), client.projectRoot, client.sessionID, chat.Goal, chat.Provider, chat.Think, p.IsChatOnlyUser(), p.Policy)
			}
		case "cancel":
			if client.sessionID != "" {
				s.runner.CancelSessionForOwner(p.OwnerKey(), client.sessionID)
			}
		case "question_reply":
			if !p.IsAdmin() {
				continue
			}
			var qr struct {
				RequestID string     `json:"request_id"`
				Answers   [][]string `json:"answers"`
			}
			if json.Unmarshal(msg.Payload, &qr) == nil && s.rt != nil && s.rt.Questions != nil {
				_ = s.rt.Questions.Reply(question.ReplyInput{RequestID: qr.RequestID, Answers: qr.Answers})
				s.hub.Broadcast(client.sessionID, "question_resolved", map[string]string{
					"request_id": qr.RequestID,
					"status":     "replied",
				})
			}
		case "question_reject":
			if !p.IsAdmin() {
				continue
			}
			var qr struct {
				RequestID string `json:"request_id"`
			}
			if json.Unmarshal(msg.Payload, &qr) == nil && s.rt != nil && s.rt.Questions != nil {
				_ = s.rt.Questions.Reject(qr.RequestID)
				s.hub.Broadcast(client.sessionID, "question_resolved", map[string]string{
					"request_id": qr.RequestID,
					"status":     "rejected",
				})
			}
		case "ping":
			s.hub.Send(client, "pong", map[string]any{})
		}
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	defer r.Body.Close()
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(dst); err != nil {
		writeJSON(w, http.StatusBadRequest, APIError{Error: "invalid json", Code: "bad_request"})
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
