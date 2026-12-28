package session

import "strings"

const PlanCommandUsage = "Usage: /plan [task]"

func isPlanMetadataLine(trimmed string) bool {
	lower := strings.ToLower(trimmed)
	return strings.HasPrefix(lower, "[mode:") ||
		strings.HasPrefix(lower, "plan-only:") ||
		strings.HasPrefix(lower, "context:") ||
		strings.HasPrefix(lower, "attached images:")
}

// ParsePlanEnter reports whether line is the enter-without-task command `/plan on`.
// Extra non-metadata lines prevent multiline prompts from being swallowed as `/plan on`.
func ParsePlanEnter(line string) bool {
	matched := false
	for _, raw := range strings.Split(line, "\n") {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || isPlanMetadataLine(trimmed) {
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) == 2 && strings.EqualFold(fields[0], "/plan") && strings.EqualFold(fields[1], "on") && !matched {
			matched = true
			continue
		}
		return false
	}
	return matched
}

// ApplyPlanEnter switches the session into plan mode without starting a planning task.
func ApplyPlanEnter(sess *Session, goal, displayGoal string) (newGoal, newDisplay string, applied bool) {
	if !ParsePlanEnter(goal) && !ParsePlanEnter(displayGoal) {
		return goal, displayGoal, false
	}
	display := strings.TrimSpace(displayGoal)
	if display == "" {
		display = strings.TrimSpace(goal)
	}
	if sess != nil {
		sess.State.Settings.InteractionMode = "plan"
		if strings.TrimSpace(sess.Dir) != "" {
			_ = sess.Save()
		}
	}
	return "Entered plan mode.", display, true
}

// ParsePlanCommand detects `/plan` and `/plan [task]`.
// task is empty when the command is present without a task.
// Prefixed composer lines such as a Plan-mode chip are ignored so the command
// can still be recognized on its own line.
func ParsePlanCommand(line string) (task string, ok bool) {
	for _, raw := range strings.Split(line, "\n") {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) == 0 {
			continue
		}
		if !strings.EqualFold(fields[0], "/plan") {
			continue
		}
		if len(fields) == 1 {
			return "", true
		}
		if ParsePlanEnter(trimmed) {
			return "", false
		}
		if _, handoff := ParsePlanHandoff(trimmed); handoff {
			return "", false
		}
		rest := strings.TrimSpace(trimmed[len(fields[0]):])
		return rest, true
	}
	return "", false
}

// PlanCommandGoal rewrites a /plan task into the model-facing planning prompt.
func PlanCommandGoal(task string) string {
	task = strings.TrimSpace(task)
	return "Explore the codebase, clarify requirements, and draft a reviewable implementation plan for: " + task +
		"\n\nDo not implement the change. Use read-only exploration tools to inspect the relevant code. " +
		"Ask the user when requirements or trade-offs are unclear. Write a structured plan the user can review before any implementation."
}

// ApplyPlanCommand switches the session into plan mode and rewrites the goal.
// Empty /plan is reported via emptyTask=true and is not rewritten.
func ApplyPlanCommand(sess *Session, goal, displayGoal string) (newGoal, newDisplay string, emptyTask bool, applied bool) {
	task, ok := ParsePlanCommand(goal)
	if !ok {
		task, ok = ParsePlanCommand(displayGoal)
	}
	if !ok {
		return goal, displayGoal, false, false
	}
	if strings.TrimSpace(task) == "" {
		return goal, displayGoal, true, true
	}
	if sess != nil {
		sess.State.Settings.InteractionMode = "plan"
		if strings.TrimSpace(sess.Dir) != "" {
			_ = sess.Save()
		}
	}
	display := strings.TrimSpace(displayGoal)
	if display == "" {
		display = strings.TrimSpace(goal)
	}
	return PlanCommandGoal(task), display, false, true
}
