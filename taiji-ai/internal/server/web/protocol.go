package web

import (
	"encoding/json"
	"time"

	"github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/events"
	"github.com/coditary/taiji/internal/question"
	"github.com/coditary/taiji/internal/session"
)

const version = "0.1.0"

// APIError is the standard REST error body.
type APIError struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

// HealthResponse matches GET /api/v1/health.
type HealthResponse struct {
	OK              bool     `json:"ok"`
	Version         string   `json:"version"`
	UIBuild         string   `json:"ui_build,omitempty"`
	WorkDir         string   `json:"work_dir"`
	DefaultProvider string   `json:"default_provider"`
	Providers       []string `json:"providers"`
}

// OpenWorkspaceRequest is POST /api/v1/workspaces/open.
type OpenWorkspaceRequest struct {
	Path  string `json:"path"`
	Local bool   `json:"local"`
}

// CreateSessionRequest is POST /api/v1/sessions.
type CreateSessionRequest struct {
	ProjectRoot string `json:"project_root"`
	Provider    string `json:"provider"`
}

// CreateSessionResponse is the 201 body for POST /api/v1/sessions.
type CreateSessionResponse struct {
	SessionID   string `json:"session_id"`
	ProjectRoot string `json:"project_root"`
	Name        string `json:"name"`
}

// ChatRequest is POST /api/v1/sessions/{id}/chat.
type ChatRequest struct {
	ProjectRoot string `json:"project_root"`
	Goal        string `json:"goal"`
	Provider    string `json:"provider"`
	Think       string `json:"think"`
}

// ChatAcceptedResponse is the 202 body for chat.
type ChatAcceptedResponse struct {
	RunID     string `json:"run_id"`
	SessionID string `json:"session_id"`
}

// PendingQuestionsResponse is GET /api/v1/questions/pending.
type PendingQuestionsResponse struct {
	Requests []question.Request `json:"requests"`
}

// QuestionReplyRequest is POST /api/v1/questions/{id}/reply.
type QuestionReplyRequest struct {
	Answers [][]string `json:"answers"`
}

// OKResponse is a simple success flag.
type OKResponse struct {
	OK bool `json:"ok"`
}

// InFlightTurn is live turn state for SessionSnapshot.
type InFlightTurn struct {
	RunID        string         `json:"run_id"`
	Goal         string         `json:"goal"`
	AnswerText   string         `json:"answer_text"`
	ThinkingText string         `json:"thinking_text"`
	Events       []events.Event `json:"events"`
	UserSentAt   time.Time      `json:"user_sent_at,omitempty"`
}

// SessionSnapshot is full session hydration for REST and WS.
type SessionSnapshot struct {
	SessionID        string             `json:"session_id"`
	ProjectRoot      string             `json:"project_root"`
	Name             string             `json:"name"`
	Provider         string             `json:"provider"`
	Running          bool               `json:"running"`
	Turns            []session.ChatTurn `json:"turns"`
	InFlight         *InFlightTurn      `json:"in_flight,omitempty"`
	PendingQuestions []question.Request `json:"pending_questions"`
}

// WsEnvelope is every WebSocket JSON frame.
type WsEnvelope struct {
	Type      string          `json:"type"`
	SessionID string          `json:"session_id,omitempty"`
	Seq       int64           `json:"seq,omitempty"`
	Ts        time.Time       `json:"ts,omitempty"`
	Payload   json.RawMessage `json:"payload"`
}

// Sidebar uses config.ProjectsSidebar directly.
type ProjectsSidebar = config.ProjectsSidebar

// AuthMeResponse is GET /api/v1/auth/me.
type AuthMeResponse struct {
	Authenticated   bool             `json:"authenticated"`
	UserID          string           `json:"user_id,omitempty"`
	Username        string           `json:"username,omitempty"`
	Role            string           `json:"role,omitempty"`
	IsAdmin         bool             `json:"is_admin"`
	GroupIDs        []string         `json:"group_ids,omitempty"`
	EffectivePolicy *EffectivePolicy `json:"effective_policy,omitempty"`
	Local           bool             `json:"local"`
	AuthMethod      string           `json:"auth_method,omitempty"`
	LAN             bool             `json:"lan"`
	HasUsers        bool             `json:"has_users"`
	SignupEnabled   bool             `json:"signup_enabled"`
}

// LoginRequest is POST /api/v1/auth/login and POST /api/v1/auth/register.
type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// RegisterResponse is the 202 body for POST /api/v1/auth/register.
type RegisterResponse struct {
	OK       bool   `json:"ok"`
	Status   string `json:"status"`
	Username string `json:"username"`
}

// LoginResponse is the 200 body for POST /api/v1/auth/login.
type LoginResponse struct {
	OK              bool             `json:"ok"`
	Token           string           `json:"token,omitempty"`
	UserID          string           `json:"user_id"`
	Username        string           `json:"username"`
	Role            string           `json:"role"`
	IsAdmin         bool             `json:"is_admin"`
	GroupIDs        []string         `json:"group_ids,omitempty"`
	EffectivePolicy *EffectivePolicy `json:"effective_policy,omitempty"`
}

// UserSummary is a sanitized user account row returned to admins.
type UserSummary struct {
	ID        string    `json:"id"`
	Username  string    `json:"username"`
	Role      string    `json:"role"`
	IsAdmin   bool      `json:"is_admin"`
	GroupIDs  []string  `json:"group_ids"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// UsersListResponse is GET /api/v1/admin/users.
type UsersListResponse struct {
	Users              []UserSummary `json:"users"`
	Groups             []GroupRecord `json:"groups,omitempty"`
	AllowSignup        bool          `json:"allow_signup"`
	LANRunning         bool          `json:"lan_running"`
	LoginURL           string        `json:"login_url,omitempty"`
	AdminPairURL       string        `json:"admin_pair_url,omitempty"`
	PairingCode        string        `json:"pairing_code,omitempty"`
	PairedDevicesCount int           `json:"paired_devices_count"`
}

// CreateUserRequest is POST /api/v1/admin/users.
type CreateUserRequest struct {
	Username string   `json:"username"`
	Password string   `json:"password"`
	Role     string   `json:"role"`
	GroupIDs []string `json:"group_ids,omitempty"`
}

// ApproveUserRequest is POST /api/v1/admin/users/{userId}/approve.
type ApproveUserRequest struct {
	Role string `json:"role,omitempty"`
}

// UpdateAdminSettingsRequest is PATCH /api/v1/admin/settings.
type UpdateAdminSettingsRequest struct {
	AllowSignup *bool `json:"allow_signup,omitempty"`
}

// RevokePairedResponse is POST /api/v1/admin/paired-devices/revoke.
type RevokePairedResponse struct {
	OK      bool `json:"ok"`
	Revoked int  `json:"revoked"`
}

// UpdateUserRequest is PATCH /api/v1/admin/users/{userId}.
type UpdateUserRequest struct {
	Username string   `json:"username,omitempty"`
	Password string   `json:"password,omitempty"`
	Role     string   `json:"role,omitempty"`
	GroupIDs []string `json:"group_ids,omitempty"`
}

// GroupsListResponse is GET /api/v1/admin/groups.
type GroupsListResponse struct {
	Groups []GroupRecord `json:"groups"`
}

// UpsertGroupRequest is POST /api/v1/admin/groups and PATCH /api/v1/admin/groups/{groupId}.
type UpsertGroupRequest struct {
	ID             string              `json:"id,omitempty"`
	Name           string              `json:"name"`
	Description    string              `json:"description,omitempty"`
	Capabilities   GroupCapabilities   `json:"capabilities"`
	Resources      GroupResources      `json:"resources"`
	SettingsPolicy GroupSettingsPolicy `json:"settings_policy"`
}

// UpdateSelfRequest is PATCH /api/v1/auth/me for a signed-in user to update
// their own username and/or password (cannot change role).
type UpdateSelfRequest struct {
	Username        string `json:"username,omitempty"`
	CurrentPassword string `json:"current_password,omitempty"`
	NewPassword     string `json:"new_password,omitempty"`
}