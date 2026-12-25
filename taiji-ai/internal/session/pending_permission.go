package session

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/coditary/taiji/internal/events"
	"github.com/coditary/taiji/internal/provider"
)

// HighRiskPermissionTTL is how long high-risk (EXEC, DELETE) pending permissions stay valid.
const HighRiskPermissionTTL = 24 * time.Hour

// PendingQuestionOption mirrors question.Option for session persistence without import cycles.
type PendingQuestionOption struct {
	ID          string `json:"id,omitempty"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// PendingQuestion mirrors question.Info for persisting unanswered ask_user prompts.
type PendingQuestion struct {
	ID       string                  `json:"id,omitempty"`
	Header   string                  `json:"header,omitempty"`
	Question string                  `json:"question"`
	Action   string                  `json:"action,omitempty"`
	Resource string                  `json:"resource,omitempty"`
	Target   string                  `json:"target,omitempty"`
	Options  []PendingQuestionOption `json:"options"`
	Multiple bool                    `json:"multiple,omitempty"`
	Custom   *bool                   `json:"custom,omitempty"`
}

// AllowsCustom reports whether free-text answers are allowed (default true).
func (q PendingQuestion) AllowsCustom() bool {
	if q.Custom == nil {
		return true
	}
	return *q.Custom
}

// PendingPermission stores an unanswered permission or ask_user prompt so it survives restarts.
type PendingPermission struct {
	RequestID  string            `json:"request_id"`
	Kind       string            `json:"kind,omitempty"`
	ToolName   string            `json:"tool_name,omitempty"`
	Action     string            `json:"action"`
	Resource   string            `json:"resource"`
	Target     string            `json:"target,omitempty"`
	Question   string            `json:"question,omitempty"`
	Questions  []PendingQuestion `json:"questions,omitempty"`
	CreatedAt  time.Time         `json:"created_at"`
	SubagentID string            `json:"subagent_id,omitempty"`
}

// IsPendingQuestion reports whether p represents a persisted ask_user prompt rather than a permission ask.
func IsPendingQuestion(p *PendingPermission) bool {
	return p != nil && strings.EqualFold(strings.TrimSpace(p.Kind), "question")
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
	if IsPendingQuestion(p) {
		return false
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

// ApplyPendingPermissionToTurns clears the synthetic "⊘ Canceled before response" note and any
// shutdown-canceled ask_user failure events from the trailing unanswered user turn while a valid
// pending permission or question is waiting for a user decision.
func (s *Session) ApplyPendingPermissionToTurns(turns []ChatTurn, now time.Time) {
	if s == nil || len(turns) == 0 || s.EffectivePendingPermission(now) == nil {
		return
	}
	last := &turns[len(turns)-1]
	if strings.TrimSpace(last.Assistant) == "" && last.TerminalNote == "⊘ Canceled before response" {
		last.TerminalNote = ""
		last.TerminalSeverity = ""
	}
	if len(last.Activity) == 0 {
		return
	}
	canceledAskIDs := make(map[string]bool)
	for _, ev := range last.Activity {
		if ev.Type != events.TypeObservation {
			continue
		}
		if !ev.IsAskUser && strings.TrimSpace(ev.ToolName) != "ask_user" {
			continue
		}
		if strings.Contains(strings.ToLower(ev.Text), "context canceled") {
			if id := strings.TrimSpace(ev.ToolID); id != "" {
				canceledAskIDs[id] = true
			}
		}
	}
	filtered := make([]events.Event, 0, len(last.Activity))
	for i := 0; i < len(last.Activity); i++ {
		ev := last.Activity[i]
		isAsk := ev.IsAskUser || strings.TrimSpace(ev.ToolName) == "ask_user"
		if isAsk && ev.Type == events.TypeObservation && strings.Contains(strings.ToLower(ev.Text), "context canceled") {
			continue
		}
		if isAsk && ev.Type == events.TypeToolCall {
			if id := strings.TrimSpace(ev.ToolID); id != "" && canceledAskIDs[id] {
				continue
			}
			// Also drop unpaired/no-ID call immediately preceding a canceled ask_user observation.
			if id := strings.TrimSpace(ev.ToolID); id == "" && i+1 < len(last.Activity) {
				next := last.Activity[i+1]
				if next.Type == events.TypeObservation && (next.IsAskUser || strings.TrimSpace(next.ToolName) == "ask_user") &&
					strings.Contains(strings.ToLower(next.Text), "context canceled") {
					continue
				}
			}
		}
		filtered = append(filtered, ev)
	}
	last.Activity = filtered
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

// RecordSkippedQuestionTurn closes a trailing unanswered paused-question user turn with a clean
// "⊘ Question skipped" status-only note while hiding both messages from future LLM prompts.
func (s *Session) RecordSkippedQuestionTurn() {
	if s == nil || len(s.State.Messages) == 0 {
		return
	}
	last := &s.State.Messages[len(s.State.Messages)-1]
	if last.Role != provider.RoleUser || last.IsError {
		return
	}
	last.Interrupted = false
	last.HiddenFromLLM = true
	s.State.Messages = append(s.State.Messages, provider.Message{
		Role:          provider.RoleAssistant,
		Content:       "⊘ Question skipped",
		HiddenFromLLM: true,
		Interrupted:   true,
		Timestamp:     time.Now().UTC(),
		Provider:      last.Provider,
		Model:         last.Model,
		ThinkingLevel: last.ThinkingLevel,
	})
}

// FormatPendingQuestionResumePrompt builds the resumed user prompt containing the original paused
// goal and the user's answers to the restored ask_user question(s).
func FormatPendingQuestionResumePrompt(p *PendingPermission, goal string, answers [][]string) string {
	var b strings.Builder
	goal = strings.TrimSpace(goal)
	if goal != "" {
		b.WriteString(goal)
		b.WriteString("\n\n")
	}
	b.WriteString("[Answer to previous question]")
	wroteLine := false
	for i, vals := range answers {
		var clean []string
		for _, v := range vals {
			if t := strings.TrimSpace(v); t != "" {
				clean = append(clean, t)
			}
		}
		if len(clean) == 0 {
			continue
		}
		label := "Question"
		if p != nil && i < len(p.Questions) {
			if h := strings.TrimSpace(p.Questions[i].Header); h != "" {
				label = h
			} else if q := strings.TrimSpace(p.Questions[i].Question); q != "" {
				label = q
			}
		}
		b.WriteString("\n- ")
		b.WriteString(label)
		b.WriteString(": ")
		b.WriteString(strings.Join(clean, ", "))
		wroteLine = true
	}
	if !wroteLine {
		b.WriteString("\n- (answered)")
	}
	return b.String()
}

// SplitPendingQuestionResumePrompt separates the internal "[Answer to previous question]" LLM
// marker from a user message so UI history displays the clean prompt and shows the Q&A inside the
// assistant tree instead of raw prompt-injection text.
func SplitPendingQuestionResumePrompt(content string) (userPrompt string, qaSummary string, ok bool) {
	const marker = "[Answer to previous question]"
	trimmed := strings.TrimSpace(content)
	idx := strings.Index(trimmed, "\n\n"+marker)
	var after string
	if idx >= 0 {
		userPrompt = strings.TrimSpace(trimmed[:idx])
		after = trimmed[idx+2+len(marker):]
	} else if strings.HasPrefix(trimmed, marker) {
		userPrompt = ""
		after = trimmed[len(marker):]
	} else {
		return content, "", false
	}

	var parts []string
	for _, rawLine := range strings.Split(after, "\n") {
		line := strings.TrimSpace(rawLine)
		if !strings.HasPrefix(line, "- ") {
			continue
		}
		item := strings.TrimSpace(strings.TrimPrefix(line, "- "))
		if item == "" || item == "(answered)" {
			continue
		}
		if colon := strings.Index(item, ":"); colon > 0 {
			label := strings.TrimSpace(item[:colon])
			ans := strings.TrimSpace(item[colon+1:])
			if label != "" && ans != "" {
				parts = append(parts, label+" → "+ans)
				continue
			}
		}
		parts = append(parts, item)
	}
	var lines []string
	for _, part := range parts {
		lines = append(lines, "Question "+part)
	}
	if len(lines) > 0 {
		qaSummary = strings.Join(lines, "\n")
	} else {
		qaSummary = "Question (answered)"
	}
	return userPrompt, qaSummary, true
}

// UnwrapAskUserToolCall recognizes direct ask_user calls and tool_search proxy calls
// wrapping ask_user (via args_json or legacy args object) and returns the inner ask_user JSON args.
func UnwrapAskUserToolCall(name, args string) (string, bool) {
	trimmedName := strings.TrimSpace(name)
	if trimmedName == "ask_user" {
		return args, true
	}
	if trimmedName != "tool_search" {
		return "", false
	}
	trimmedArgs := strings.TrimSpace(args)
	if trimmedArgs == "" {
		return "", false
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(trimmedArgs), &raw); err != nil {
		return "", false
	}
	target, _ := raw["name"].(string)
	if strings.TrimSpace(target) != "ask_user" {
		return "", false
	}
	if argsStr, ok := raw["args_json"].(string); ok && strings.TrimSpace(argsStr) != "" {
		return strings.TrimSpace(argsStr), true
	}
	if callArgs, hasArgs := raw["args"]; hasArgs && callArgs != nil {
		if encoded, err := json.Marshal(callArgs); err == nil {
			return string(encoded), true
		}
	}
	return "{}", true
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
