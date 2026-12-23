package web

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	taijicfg "github.com/coditary/taiji/internal/config"
)

const (
	ownerAdmin       = "admin"
	maxLoginFailures = 10
)

type principalContextKey struct{}

// Principal describes the authenticated caller for a web request or WebSocket.
type Principal struct {
	Authenticated bool
	UserID        string
	Username      string
	Role          string
	GroupIDs      []string
	Policy        EffectivePolicy
	Local         bool
	AuthMethod    string
}

func (s *Server) resolveUserPolicy(u UserRecord) EffectivePolicy {
	if u.Role == RoleAdmin {
		return ResolveEffectivePolicy(true, nil)
	}
	if s.groups == nil {
		return ResolveEffectivePolicy(false, []GroupRecord{defaultUsersGroup()})
	}
	return ResolveEffectivePolicy(false, s.groups.ResolveByIDs(u.EffectiveGroupIDs()))
}

func (p Principal) IsAdmin() bool {
	return p.Authenticated && p.Role == RoleAdmin
}

func (p Principal) IsChatOnlyUser() bool {
	return p.Authenticated && p.Role == RoleUser
}

func (p Principal) OwnerKey() string {
	if p.IsChatOnlyUser() && strings.TrimSpace(p.UserID) != "" {
		return "user:" + strings.TrimSpace(p.UserID)
	}
	return ownerAdmin
}

func withPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalContextKey{}, p)
}

func principalFromContext(ctx context.Context) Principal {
	if ctx == nil {
		return Principal{}
	}
	p, _ := ctx.Value(principalContextKey{}).(Principal)
	return p
}

func requestTokenCandidates(r *http.Request) []string {
	var out []string
	if c, err := r.Cookie(sessionCookieName); err == nil && strings.TrimSpace(c.Value) != "" {
		out = append(out, strings.TrimSpace(c.Value))
	}
	if tok := strings.TrimSpace(authTokenFromRequest(r)); tok != "" {
		out = append(out, tok)
	}
	return out
}

func (s *Server) resolvePrincipal(r *http.Request) Principal {
	isLocal := clientIsLoopback(r)

	// 1. Check persisted device / user session tokens (cookie, bearer, WS subprotocol).
	for _, tok := range requestTokenCandidates(r) {
		entry, ok := s.devices.LookupToken(tok)
		if !ok {
			continue
		}
		if entry.UserID != "" {
			if u, exists := s.users.Get(entry.UserID); exists && u.EffectiveStatus() == StatusApproved {
				pol := s.resolveUserPolicy(u)
				return Principal{
					Authenticated: true,
					UserID:        u.ID,
					Username:      u.Username,
					Role:          u.Role,
					GroupIDs:      u.EffectiveGroupIDs(),
					Policy:        pol,
					Local:         isLocal,
					AuthMethod:    "user",
				}
			}
			// User was deleted or is still pending; ignore stale token.
			continue
		}
		return Principal{
			Authenticated: true,
			Username:      "paired-device",
			Role:          RoleAdmin,
			Policy:        ResolveEffectivePolicy(true, nil),
			Local:         isLocal,
			AuthMethod:    "pair",
		}
	}

	// 2. Check static --token (grants admin role).
	staticToken := strings.TrimSpace(s.opts.Token)
	if staticToken != "" {
		got := authTokenFromRequest(r)
		if subtle.ConstantTimeCompare([]byte(got), []byte(staticToken)) == 1 {
			return Principal{
				Authenticated: true,
				Username:      "token-admin",
				Role:          RoleAdmin,
				Policy:        ResolveEffectivePolicy(true, nil),
				Local:         isLocal,
				AuthMethod:    "token",
			}
		}
	}

	// 3. Local loopback automatically acts as local admin.
	// In non-LAN mode without --token, ValidateListenAddr enforces loopback-only binds.
	if (isLocal && s.opts.LAN) || (!s.opts.LAN && staticToken == "") {
		return Principal{
			Authenticated: true,
			Username:      "local-admin",
			Role:          RoleAdmin,
			Policy:        ResolveEffectivePolicy(true, nil),
			Local:         true,
			AuthMethod:    "local",
		}
	}

	return Principal{
		Authenticated: false,
		Local:         isLocal,
	}
}

func isAuthPublicPath(r *http.Request) bool {
	if r.Method == http.MethodGet && r.URL.Path == "/api/v1/auth/me" {
		return true
	}
	if r.Method == http.MethodPost && (r.URL.Path == "/api/v1/auth/login" || r.URL.Path == "/api/v1/auth/logout" || r.URL.Path == "/api/v1/auth/register") {
		return true
	}
	if r.Method == http.MethodPost && r.URL.Path == "/api/v1/pair" {
		return true
	}
	if r.Method == http.MethodGet && r.URL.Path == "/api/v1/mobile/status" {
		return true
	}
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		return true
	}
	return false
}

func (s *Server) requireAdmin(w http.ResponseWriter, r *http.Request) (Principal, bool) {
	p := principalFromContext(r.Context())
	if !p.IsAdmin() {
		writeJSON(w, http.StatusForbidden, APIError{Error: "admin privileges required", Code: "forbidden"})
		return Principal{}, false
	}
	return p, true
}

func (s *Server) usersWorkspaceBaseDir() string {
	if strings.TrimSpace(s.opts.UsersPath) != "" {
		return filepath.Join(filepath.Dir(s.opts.UsersPath), "user-workspaces")
	}
	if dir := strings.TrimSpace(taijicfg.GlobalStateDir()); dir != "" {
		return filepath.Join(dir, "user-workspaces")
	}
	return filepath.Join(os.TempDir(), "taiji-user-workspaces")
}

func (s *Server) userWorkspaceRoot(userID string) (string, error) {
	id := strings.TrimSpace(userID)
	if id == "" || strings.ContainsAny(id, `/\..`) {
		return "", errors.New("invalid user id")
	}
	root := filepath.Join(s.usersWorkspaceBaseDir(), id)
	abs, err := filepath.Abs(filepath.Clean(root))
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(abs, 0o700); err != nil {
		return "", err
	}
	return abs, nil
}

func (s *Server) isInsideUsersWorkspace(absPath string) bool {
	base, err := filepath.Abs(filepath.Clean(s.usersWorkspaceBaseDir()))
	if err != nil || base == "" {
		return false
	}
	rel, err := filepath.Rel(base, filepath.Clean(absPath))
	if err != nil {
		return false
	}
	return rel == "." || (!strings.HasPrefix(rel, ".."+string(filepath.Separator)) && rel != "..")
}

func adminChatUserID(p Principal) string {
	if id := strings.TrimSpace(p.UserID); id != "" {
		return id
	}
	return ownerAdmin
}

// resolveWorkspaceRoot maps a client-supplied project_root to an on-disk root
// and a safe display root according to the caller's role.
func (s *Server) resolveWorkspaceRoot(p Principal, rawRoot string, allowEmptyAdmin bool) (diskRoot string, displayRoot string, err error) {
	if p.IsChatOnlyUser() {
		trimmed := strings.TrimSpace(rawRoot)
		if trimmed != "" && trimmed != userWorkspaceAlias {
			return "", "", fmt.Errorf("project_root not allowed")
		}
		uRoot, err := s.userWorkspaceRoot(p.UserID)
		if err != nil {
			return "", "", err
		}
		return uRoot, userWorkspaceAlias, nil
	}
	if !p.IsAdmin() {
		return "", "", fmt.Errorf("forbidden")
	}
	trimmed := strings.TrimSpace(rawRoot)
	if trimmed == userWorkspaceAlias {
		uRoot, err := s.userWorkspaceRoot(adminChatUserID(p))
		if err != nil {
			return "", "", err
		}
		return uRoot, userWorkspaceAlias, nil
	}
	if trimmed == "" && allowEmptyAdmin {
		if s.rt != nil && s.rt.Config != nil {
			root := filepath.Clean(strings.TrimSpace(s.rt.Config.Root))
			return root, root, nil
		}
		return "", "", nil
	}
	root, err := s.validateProjectRoot(trimmed)
	if err != nil {
		return "", "", err
	}
	if s.isInsideUsersWorkspace(root) {
		return "", "", fmt.Errorf("project_root not allowed")
	}
	return root, root, nil
}

func (s *Server) handleAuthMe(w http.ResponseWriter, r *http.Request) {
	p := s.resolvePrincipal(r)
	var pol *EffectivePolicy
	if p.Authenticated {
		copyPol := p.Policy
		pol = &copyPol
	}
	writeJSON(w, http.StatusOK, AuthMeResponse{
		Authenticated:   p.Authenticated,
		UserID:          p.UserID,
		Username:        p.Username,
		Role:            p.Role,
		IsAdmin:         p.IsAdmin(),
		GroupIDs:        p.GroupIDs,
		EffectivePolicy: pol,
		Local:           p.Local,
		AuthMethod:      p.AuthMethod,
		LAN:             s.opts.LAN,
		HasUsers:        s.users.HasUsers(),
		SignupEnabled:   s.users.AllowSignup(),
	})
}

func (s *Server) handleAuthRegister(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r).String()
	s.sessMu.Lock()
	if s.loginFails[ip] >= maxLoginFailures {
		s.sessMu.Unlock()
		writeJSON(w, http.StatusTooManyRequests, APIError{Error: "too many requests", Code: "forbidden"})
		return
	}
	s.sessMu.Unlock()

	var body LoginRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	rec, err := s.users.Register(body.Username, body.Password)
	if err != nil {
		switch {
		case errors.Is(err, errSignupDisabled):
			writeJSON(w, http.StatusForbidden, APIError{Error: err.Error(), Code: "forbidden"})
		case errors.Is(err, errUserExists):
			writeJSON(w, http.StatusConflict, APIError{Error: err.Error(), Code: "conflict"})
		case errors.Is(err, errTooManyPending):
			writeJSON(w, http.StatusTooManyRequests, APIError{Error: err.Error(), Code: "forbidden"})
		case errors.Is(err, errInvalidUsername), errors.Is(err, errInvalidPassword):
			writeJSON(w, http.StatusBadRequest, APIError{Error: err.Error(), Code: "bad_request"})
		default:
			writeJSON(w, http.StatusInternalServerError, APIError{Error: err.Error(), Code: "internal"})
		}
		return
	}
	writeJSON(w, http.StatusAccepted, RegisterResponse{
		OK:       true,
		Status:   rec.EffectiveStatus(),
		Username: rec.Username,
	})
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r).String()
	s.sessMu.Lock()
	if s.loginFails[ip] >= maxLoginFailures {
		s.sessMu.Unlock()
		writeJSON(w, http.StatusTooManyRequests, APIError{Error: "too many login attempts", Code: "forbidden"})
		return
	}
	s.sessMu.Unlock()

	var body LoginRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	user, err := s.users.AuthenticateWithStatus(body.Username, body.Password)
	if err != nil {
		if errors.Is(err, errUserPending) {
			writeJSON(w, http.StatusForbidden, APIError{Error: err.Error(), Code: "pending"})
			return
		}
		s.sessMu.Lock()
		s.loginFails[ip]++
		s.sessMu.Unlock()
		writeJSON(w, http.StatusUnauthorized, APIError{Error: "invalid username or password", Code: "forbidden"})
		return
	}

	s.sessMu.Lock()
	s.loginFails[ip] = 0
	s.sessMu.Unlock()

	token := s.devices.IssueTokenForUser(user.ID, user.Username, user.Role)
	const sessionCookieTTL = 365 * 24 * time.Hour
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(sessionCookieTTL / time.Second),
		Expires:  time.Now().Add(sessionCookieTTL),
	})
	pol := s.resolveUserPolicy(user)
	writeJSON(w, http.StatusOK, LoginResponse{
		OK:              true,
		Token:           token,
		UserID:          user.ID,
		Username:        user.Username,
		Role:            user.Role,
		IsAdmin:         user.Role == RoleAdmin,
		GroupIDs:        user.EffectiveGroupIDs(),
		EffectivePolicy: &pol,
	})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	for _, tok := range requestTokenCandidates(r) {
		s.devices.RevokeToken(tok)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
	})
	writeJSON(w, http.StatusOK, OKResponse{OK: true})
}

func (s *Server) handleAdminUsersList(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	loginURL, adminPairURL := "", ""
	if s.opts.LAN {
		loginURL, adminPairURL = BuildLANURLs(s.opts.Addr, s.opts.PairingCode)
	}
	var groups []GroupRecord
	if s.groups != nil {
		groups = s.groups.List()
	}
	writeJSON(w, http.StatusOK, UsersListResponse{
		Users:              s.users.List(),
		Groups:             groups,
		AllowSignup:        s.users.AllowSignup(),
		LANRunning:         s.opts.LAN,
		LoginURL:           loginURL,
		AdminPairURL:       adminPairURL,
		PairingCode:        s.opts.PairingCode,
		PairedDevicesCount: s.devices.PairedDeviceCount(),
	})
}

func (s *Server) handleAdminUsersApprove(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	userID := strings.TrimSpace(r.PathValue("userId"))
	var body ApproveUserRequest
	if r.Body != nil && r.ContentLength != 0 {
		if !decodeJSON(w, r, &body) {
			return
		}
	}
	rec, err := s.users.Approve(userID, body.Role)
	if err != nil {
		switch {
		case errors.Is(err, errUserNotFound):
			writeJSON(w, http.StatusNotFound, APIError{Error: err.Error(), Code: "not_found"})
		case errors.Is(err, errInvalidRole):
			writeJSON(w, http.StatusBadRequest, APIError{Error: err.Error(), Code: "bad_request"})
		default:
			writeJSON(w, http.StatusInternalServerError, APIError{Error: err.Error(), Code: "internal"})
		}
		return
	}
	writeJSON(w, http.StatusOK, rec.Summary())
}

func (s *Server) handleAdminSettingsUpdate(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	var body UpdateAdminSettingsRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.AllowSignup != nil {
		if err := s.users.SetAllowSignup(*body.AllowSignup); err != nil {
			writeJSON(w, http.StatusInternalServerError, APIError{Error: err.Error(), Code: "internal"})
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"allow_signup": s.users.AllowSignup(),
	})
}

func (s *Server) handleAdminRevokePaired(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	revoked := s.devices.RevokePairedDevices()
	writeJSON(w, http.StatusOK, RevokePairedResponse{
		OK:      true,
		Revoked: revoked,
	})
}

func (s *Server) handleAdminUsersCreate(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	var body CreateUserRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	rec, err := s.users.CreateWithGroups(body.Username, body.Password, body.Role, body.GroupIDs)
	if err != nil {
		switch {
		case errors.Is(err, errUserExists):
			writeJSON(w, http.StatusConflict, APIError{Error: err.Error(), Code: "conflict"})
		case errors.Is(err, errInvalidUsername), errors.Is(err, errInvalidPassword), errors.Is(err, errInvalidRole):
			writeJSON(w, http.StatusBadRequest, APIError{Error: err.Error(), Code: "bad_request"})
		default:
			writeJSON(w, http.StatusInternalServerError, APIError{Error: err.Error(), Code: "internal"})
		}
		return
	}
	writeJSON(w, http.StatusCreated, rec.Summary())
}

func (s *Server) handleAuthUpdateMe(w http.ResponseWriter, r *http.Request) {
	p := principalFromContext(r.Context())
	if !p.Authenticated || strings.TrimSpace(p.UserID) == "" {
		writeJSON(w, http.StatusForbidden, APIError{Error: "profile updates require a user account", Code: "forbidden"})
		return
	}
	var body UpdateSelfRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.NewPassword != "" {
		if body.CurrentPassword == "" || !s.users.VerifyUserPassword(p.UserID, body.CurrentPassword) {
			writeJSON(w, http.StatusUnauthorized, APIError{Error: "current password is incorrect", Code: "forbidden"})
			return
		}
	}
	rec, credChanged, err := s.users.UpdateProfile(p.UserID, body.Username, body.NewPassword, "")
	if err != nil {
		switch {
		case errors.Is(err, errUserNotFound):
			writeJSON(w, http.StatusNotFound, APIError{Error: err.Error(), Code: "not_found"})
		case errors.Is(err, errUserExists):
			writeJSON(w, http.StatusConflict, APIError{Error: err.Error(), Code: "conflict"})
		case errors.Is(err, errInvalidUsername), errors.Is(err, errInvalidPassword):
			writeJSON(w, http.StatusBadRequest, APIError{Error: err.Error(), Code: "bad_request"})
		default:
			writeJSON(w, http.StatusInternalServerError, APIError{Error: err.Error(), Code: "internal"})
		}
		return
	}
	if credChanged {
		// Revoke older tokens for this user and issue a fresh session cookie so
		// the caller stays signed in on the device they just updated.
		s.devices.RevokeUserTokens(p.UserID)
		token := s.devices.IssueTokenForUser(rec.ID, rec.Username, rec.Role)
		const sessionCookieTTL = 365 * 24 * time.Hour
		http.SetCookie(w, &http.Cookie{
			Name:     sessionCookieName,
			Value:    token,
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			MaxAge:   int(sessionCookieTTL / time.Second),
			Expires:  time.Now().Add(sessionCookieTTL),
		})
	}
	writeJSON(w, http.StatusOK, rec.Summary())
}

func (s *Server) handleAdminUsersUpdate(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	userID := strings.TrimSpace(r.PathValue("userId"))
	var body UpdateUserRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	rec, credChanged, err := s.users.UpdateProfileWithGroups(userID, body.Username, body.Password, body.Role, body.GroupIDs, body.GroupIDs != nil)
	if err != nil {
		switch {
		case errors.Is(err, errUserNotFound):
			writeJSON(w, http.StatusNotFound, APIError{Error: err.Error(), Code: "not_found"})
		case errors.Is(err, errUserExists):
			writeJSON(w, http.StatusConflict, APIError{Error: err.Error(), Code: "conflict"})
		case errors.Is(err, errInvalidUsername), errors.Is(err, errInvalidPassword), errors.Is(err, errInvalidRole):
			writeJSON(w, http.StatusBadRequest, APIError{Error: err.Error(), Code: "bad_request"})
		default:
			writeJSON(w, http.StatusInternalServerError, APIError{Error: err.Error(), Code: "internal"})
		}
		return
	}
	if credChanged {
		s.devices.RevokeUserTokens(userID)
		s.hub.DisconnectOwner("user:" + userID)
	}
	writeJSON(w, http.StatusOK, rec.Summary())
}

func purgeUserWorkspace(usersPath, userID string) {
	id := strings.TrimSpace(userID)
	if id == "" || strings.ContainsAny(id, `/\..`) {
		return
	}
	baseDir := ""
	if strings.TrimSpace(usersPath) != "" {
		baseDir = filepath.Join(filepath.Dir(usersPath), "user-workspaces")
	} else if dir := strings.TrimSpace(taijicfg.GlobalStateDir()); dir != "" {
		baseDir = filepath.Join(dir, "user-workspaces")
	} else {
		baseDir = filepath.Join(os.TempDir(), "taiji-user-workspaces")
	}
	uRoot, err := filepath.Abs(filepath.Clean(filepath.Join(baseDir, id)))
	if err != nil {
		return
	}
	_ = os.RemoveAll(taijicfg.RuntimeDir(uRoot))
	_ = os.RemoveAll(taijicfg.ManagedRuntimeDir(uRoot))
	_ = os.RemoveAll(taijicfg.RuntimeDirForRoot(uRoot, true))
	_ = os.RemoveAll(uRoot)
}

func (s *Server) handleAdminUsersDelete(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	userID := strings.TrimSpace(r.PathValue("userId"))
	if _, err := s.users.Delete(userID); err != nil {
		if errors.Is(err, errUserNotFound) {
			writeJSON(w, http.StatusNotFound, APIError{Error: err.Error(), Code: "not_found"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, APIError{Error: err.Error(), Code: "internal"})
		return
	}
	s.devices.RevokeUserTokens(userID)
	s.hub.CancelOwnerRuns("user:" + userID)
	s.hub.DisconnectOwner("user:" + userID)
	if s.userPrefs != nil {
		s.userPrefs.Delete(userID)
	}
	purgeUserWorkspace(s.opts.UsersPath, userID)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAdminGroupsList(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	groups := []GroupRecord{}
	if s.groups != nil {
		groups = s.groups.List()
	}
	writeJSON(w, http.StatusOK, GroupsListResponse{Groups: groups})
}

func (s *Server) handleAdminGroupsCreate(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	var body UpsertGroupRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	rec, err := s.groups.Create(GroupRecord{
		ID:             body.ID,
		Name:           body.Name,
		Description:    body.Description,
		Capabilities:   body.Capabilities,
		Resources:      body.Resources,
		SettingsPolicy: body.SettingsPolicy,
	})
	if err != nil {
		switch {
		case errors.Is(err, errGroupExists):
			writeJSON(w, http.StatusConflict, APIError{Error: err.Error(), Code: "conflict"})
		case errors.Is(err, errInvalidGroupName):
			writeJSON(w, http.StatusBadRequest, APIError{Error: err.Error(), Code: "bad_request"})
		default:
			writeJSON(w, http.StatusInternalServerError, APIError{Error: err.Error(), Code: "internal"})
		}
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

func (s *Server) handleAdminGroupsUpdate(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	groupID := strings.TrimSpace(r.PathValue("groupId"))
	var body UpsertGroupRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	rec, err := s.groups.Update(groupID, GroupRecord{
		Name:           body.Name,
		Description:    body.Description,
		Capabilities:   body.Capabilities,
		Resources:      body.Resources,
		SettingsPolicy: body.SettingsPolicy,
	})
	if err != nil {
		switch {
		case errors.Is(err, errGroupNotFound):
			writeJSON(w, http.StatusNotFound, APIError{Error: err.Error(), Code: "not_found"})
		case errors.Is(err, errInvalidGroupName):
			writeJSON(w, http.StatusBadRequest, APIError{Error: err.Error(), Code: "bad_request"})
		default:
			writeJSON(w, http.StatusInternalServerError, APIError{Error: err.Error(), Code: "internal"})
		}
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleAdminGroupsDelete(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	groupID := strings.TrimSpace(r.PathValue("groupId"))
	if err := s.groups.Delete(groupID); err != nil {
		switch {
		case errors.Is(err, errGroupNotFound):
			writeJSON(w, http.StatusNotFound, APIError{Error: err.Error(), Code: "not_found"})
		case errors.Is(err, errGroupBuiltin):
			writeJSON(w, http.StatusBadRequest, APIError{Error: err.Error(), Code: "bad_request"})
		default:
			writeJSON(w, http.StatusInternalServerError, APIError{Error: err.Error(), Code: "internal"})
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
