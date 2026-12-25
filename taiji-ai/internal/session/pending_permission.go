package session

import (
	"strings"
	"time"

	"github.com/coditary/taiji/internal/provider"
)

// HighRiskPermissionTTL is how long high-risk (EXEC, DELETE) pending permissions stay valid.
const HighRiskPermissionTTL = 24 * time.Hour

// PendingPermission stores an unanswered permission request so it survives restarts.
type PendingPermission struct {
	RequestID  string    `json:"request_id"`
	ToolName   string    `json:"tool_name,omitempty"`
	Action     string    `json:"action"`
	Resource   string    `json:"resource"`
	Target     string    `json:"target,omitempty"`
	Question   string    `json:"question,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	SubagentID string    `json:"subagent_id,omitempty"`
}

// IsHighRiskPermission reports whether an action auto-expires after HighRiskPermissionTTL.
func IsHighRiskPermission(action string) bool {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "shell", "run_tests", "bg_process", "verify", "exec", "bash", "sh",
		"delete_file", "remove_file", "delete", "rm":
		return true
	default:
		return false
	}
}

// IsPendingPermissionExpired reports whether p should be dropped at time now.
// Low/medium-risk permissions persist indefinitely.
func IsPendingPermissionExpired(p *PendingPermission, now time.Time) bool {
	if p == nil {
		return true
	}
	if !IsHighRiskPermission(p.Action) && !IsHighRiskPermission(p.ToolName) {
		return false
	}
	if p.CreatedAt.IsZero() {
		return false
	}
	return now.Sub(p.CreatedAt) >= HighRiskPermissionTTL
}

// EffectivePendingPermission returns the active non-expired pending permission, or nil.
func (s *Session) EffectivePendingPermission(now time.Time) *PendingPermission {
	if s == nil || s.State.PendingPermission == nil {
		return nil
	}
	if IsPendingPermissionExpired(s.State.PendingPermission, now) {
		return nil
	}
	return s.State.PendingPermission
}

// ClearTrailingCanceledMarker clears Interrupted/HiddenFromLLM/IsError on the last user message
// if it was left canceled while waiting for a permission prompt.
func (s *Session) ClearTrailingCanceledMarker() bool {
	if s == nil || len(s.State.Messages) == 0 {
		return false
	}
	last := &s.State.Messages[len(s.State.Messages)-1]
	if last.Role != provider.RoleUser || (!last.Interrupted && !last.HiddenFromLLM && !last.IsError) {
		return false
	}
	last.Interrupted = false
	last.HiddenFromLLM = false
	last.IsError = false
	return true
}

// ApplyPendingPermissionToTurns clears the synthetic "⊘ Canceled before response" note from the
// trailing unanswered user turn while a valid pending permission is waiting for a user decision.
func (s *Session) ApplyPendingPermissionToTurns(turns []ChatTurn, now time.Time) {
	if s == nil || len(turns) == 0 || s.EffectivePendingPermission(now) == nil {
		return
	}
	last := &turns[len(turns)-1]
	if strings.TrimSpace(last.Assistant) == "" && last.TerminalNote == "⊘ Canceled before response" {
		last.TerminalNote = ""
		last.TerminalSeverity = ""
	}
}

// PopTrailingPausedPermissionUser removes a trailing unanswered user message left behind by a
// paused permission turn (clean or legacy interrupted) and returns its text so resuming does not
// leave an orphaned "⊘ Canceled before response" turn or duplicate user messages.
func (s *Session) PopTrailingPausedPermissionUser() string {
	if s == nil || len(s.State.Messages) == 0 {
		return ""
	}
	last := s.State.Messages[len(s.State.Messages)-1]
	if last.Role != provider.RoleUser || last.IsError {
		return ""
	}
	goal := strings.TrimSpace(last.Content)
	s.State.Messages = s.State.Messages[:len(s.State.Messages)-1]
	return goal
}

// RecordDeniedPermissionTurn closes a trailing unanswered paused-permission user turn with a clean
// "⊘ Permission denied" status-only note while hiding both messages from future LLM prompts.
func (s *Session) RecordDeniedPermissionTurn(action string) {
	if s == nil || len(s.State.Messages) == 0 {
		return
	}
	last := &s.State.Messages[len(s.State.Messages)-1]
	if last.Role != provider.RoleUser || last.IsError {
		return
	}
	last.Interrupted = false
	last.HiddenFromLLM = true
	note := "⊘ Permission denied"
	if act := strings.TrimSpace(action); act != "" {
		note = "⊘ Permission denied (" + act + ")"
	}
	s.State.Messages = append(s.State.Messages, provider.Message{
		Role:          provider.RoleAssistant,
		Content:       note,
		HiddenFromLLM: true,
		Interrupted:   true,
		Timestamp:     time.Now().UTC(),
		Provider:      last.Provider,
		Model:         last.Model,
		ThinkingLevel: last.ThinkingLevel,
	})
}

// RecordPausedPermissionTurn persists the active user prompt cleanly when the app exits
// while waiting for a permission decision (without marking it canceled/errored).
func (s *Session) RecordPausedPermissionTurn(goalText, providerID, model, thinkingLevel string) {
	if s == nil {
		return
	}
	goalText = strings.TrimSpace(goalText)
	if goalText == "" {
		return
	}
	if len(s.State.Messages) > 0 {
		last := &s.State.Messages[len(s.State.Messages)-1]
		if last.Role == provider.RoleUser && strings.TrimSpace(last.Content) == goalText {
			last.Interrupted = false
			last.HiddenFromLLM = false
			last.IsError = false
			return
		}
	}
	s.State.Messages = append(s.State.Messages, provider.Message{
		Role:          provider.RoleUser,
		Content:       goalText,
		Timestamp:     time.Now().UTC(),
		Provider:      strings.TrimSpace(providerID),
		Model:         strings.TrimSpace(model),
		ThinkingLevel: strings.TrimSpace(thinkingLevel),
	})
}
