package session

import (
	"fmt"
	"strings"

	"github.com/coditary/taiji/internal/provider"
)

const (
	PlanHandoffApprove = "approve"
	PlanHandoffExit    = "exit"
	PlanHandoffRefine  = "refine"
)

// PlanHandoff is an explicit /plan approval or exit command.
type PlanHandoff struct {
	Action string
	Fresh  bool
}

// ParsePlanHandoff detects /plan approve|execute|exit|cancel|refine.
// Extra non-metadata lines prevent multiline prompts from being misclassified as a handoff.
func ParsePlanHandoff(line string) (PlanHandoff, bool) {
	var found PlanHandoff
	matched := false
	for _, raw := range strings.Split(line, "\n") {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || isPlanMetadataLine(trimmed) {
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) < 2 || !strings.EqualFold(fields[0], "/plan") {
			return PlanHandoff{}, false
		}
		verb := strings.ToLower(fields[1])
		fresh := false
		rest := fields[2:]
		if len(rest) == 1 && strings.EqualFold(rest[0], "fresh") {
			fresh = true
			rest = nil
		}
		if len(rest) > 0 {
			return PlanHandoff{}, false
		}
		if matched {
			return PlanHandoff{}, false
		}
		switch verb {
		case "approve", "execute":
			found = PlanHandoff{Action: PlanHandoffApprove, Fresh: fresh}
			matched = true
		case "exit", "cancel":
			if fresh {
				return PlanHandoff{}, false
			}
			found = PlanHandoff{Action: PlanHandoffExit}
			matched = true
		case "refine":
			if fresh {
				return PlanHandoff{}, false
			}
			found = PlanHandoff{Action: PlanHandoffRefine}
			matched = true
		default:
			return PlanHandoff{}, false
		}
	}
	return found, matched
}

// ApplyPlanHandoff applies approve/exit/refine to the session.
func ApplyPlanHandoff(sess *Session, goal, displayGoal string) (newGoal, newDisplay string, applied bool, err error) {
	handoff, ok := ParsePlanHandoff(goal)
	if !ok {
		handoff, ok = ParsePlanHandoff(displayGoal)
	}
	if !ok {
		return goal, displayGoal, false, nil
	}
	display := strings.TrimSpace(displayGoal)
	if display == "" {
		display = strings.TrimSpace(goal)
	}
	if sess == nil {
		return goal, display, true, nil
	}
	switch handoff.Action {
	case PlanHandoffRefine:
		sess.State.Settings.InteractionMode = "plan"
		saveSessionQuiet(sess)
		return "Stay in plan mode and refine the plan. Do not implement yet.", display, true, nil
	case PlanHandoffExit:
		sess.State.Settings.InteractionMode = "agent"
		sess.State.Plan = nil
		saveSessionQuiet(sess)
		return "Left plan mode without implementing.", display, true, nil
	case PlanHandoffApprove:
		execGoal := planExecutionGoal(sess)
		if handoff.Fresh {
			hidePlanDiscoveryFromLLM(sess)
		}
		sess.State.Settings.InteractionMode = "agent"
		sess.State.Plan = nil
		saveSessionQuiet(sess)
		return execGoal, display, true, nil
	default:
		return goal, display, false, fmt.Errorf("unknown plan handoff %q", handoff.Action)
	}
}

func planExecutionGoal(sess *Session) string {
	var b strings.Builder
	b.WriteString("Implement the approved plan.")
	if sess != nil && sess.State.Plan != nil {
		plan := sess.State.Plan
		if goal := strings.TrimSpace(plan.Goal); goal != "" {
			b.WriteString("\nGoal: ")
			b.WriteString(goal)
		}
		if md := strings.TrimSpace(plan.Markdown); md != "" {
			b.WriteString("\n\n")
			b.WriteString(md)
		} else {
			if len(plan.TargetFiles) > 0 {
				b.WriteString("\nTarget files: ")
				b.WriteString(strings.Join(plan.TargetFiles, ", "))
			}
			for i, step := range plan.Steps {
				b.WriteString(fmt.Sprintf("\n%d. %s", i+1, step))
			}
			if len(plan.Risks) > 0 {
				b.WriteString("\nRisks: ")
				b.WriteString(strings.Join(plan.Risks, "; "))
			}
		}
		if profile := strings.TrimSpace(plan.DecisionProfile); profile != "" {
			b.WriteString("\nDecision profile: ")
			b.WriteString(profile)
		}
	} else if sess != nil {
		if last := lastAssistantText(sess); last != "" {
			b.WriteString("\n\n")
			b.WriteString(last)
		}
	}
	return b.String()
}

func hidePlanDiscoveryFromLLM(sess *Session) {
	if sess == nil {
		return
	}
	for i := range sess.State.Messages {
		msg := &sess.State.Messages[i]
		if msg.Role == provider.RoleTool || (msg.Role == provider.RoleAssistant && len(msg.ToolCalls) > 0) {
			msg.HiddenFromLLM = true
		}
	}
}

func lastAssistantText(sess *Session) string {
	if sess == nil {
		return ""
	}
	for i := len(sess.State.Messages) - 1; i >= 0; i-- {
		msg := sess.State.Messages[i]
		if msg.Role == provider.RoleAssistant && strings.TrimSpace(msg.Content) != "" {
			return strings.TrimSpace(msg.Content)
		}
	}
	return ""
}

func saveSessionQuiet(sess *Session) {
	if sess != nil && strings.TrimSpace(sess.Dir) != "" {
		_ = sess.Save()
	}
}
