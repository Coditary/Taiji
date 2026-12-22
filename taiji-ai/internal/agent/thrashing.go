package agent

import (
	"fmt"
	"sort"
	"strings"
)

type thrashingState struct {
	failedEditsByPath      map[string]int
	noOpEditsByPath        map[string]int
	lastTestFailSignature  string
	lastTestWorkspaceState string
	consecutiveTestFails   int
}

func newThrashingState() *thrashingState {
	return &thrashingState{
		failedEditsByPath: map[string]int{},
		noOpEditsByPath:   map[string]int{},
	}
}

func (s *thrashingState) observeToolOutcome(toolName, argsJSON, out string, hadError bool, threshold int) string {
	return s.observeToolOutcomeWithState(toolName, argsJSON, out, "", hadError, threshold)
}

func (s *thrashingState) observeToolOutcomeWithState(toolName, argsJSON, out, workspaceState string, hadError bool, threshold int) string {
	if s == nil || threshold <= 0 {
		return ""
	}
	switch strings.TrimSpace(toolName) {
	case "edit_file", "batch_edit", "write_file":
		return s.observeEditOutcome(toolName, argsJSON, out, hadError, threshold)
	case "run_tests":
		return s.observeRunTestsOutcome(out, workspaceState, hadError, threshold)
	case "shell":
		if isShellVerifyCommand(argsJSON) {
			return s.observeRunTestsOutcome(out, workspaceState, hadError, threshold)
		}
		return ""
	default:
		return ""
	}
}

func (s *thrashingState) observeEditOutcome(toolName, argsJSON, out string, hadError bool, threshold int) string {
	paths := editPathsForThrashing(toolName, argsJSON)
	if len(paths) == 0 {
		return ""
	}
	isNoOp := isNoOpEditOutcome(out)
	isDiag := strings.Contains(out, "[DIAGNOSTICS WARNING]")
	failed := hadError || editOutcomeFailed(out)
	if !failed {
		for _, p := range paths {
			key := normalizePathKey(p)
			s.failedEditsByPath[key] = 0
			s.noOpEditsByPath[key] = 0
		}
		return ""
	}
	var tripped string
	for _, p := range paths {
		key := normalizePathKey(p)
		s.failedEditsByPath[key]++
		if isNoOp {
			s.noOpEditsByPath[key]++
			if s.noOpEditsByPath[key] >= 2 {
				return noOpCircuitBreakerMessage(s.noOpEditsByPath[key], p)
			}
		} else {
			s.noOpEditsByPath[key] = 0
		}
		if s.failedEditsByPath[key] >= threshold {
			tripped = p
		}
	}
	if tripped == "" {
		return ""
	}
	if isDiag {
		if isSmallLocalizedDiagnostic(out) {
			return localizedCompileBreakerMessage(threshold, tripped)
		}
		return compileCircuitBreakerMessage(threshold, tripped)
	}
	return circuitBreakerMessage(threshold, tripped)
}

func isSmallLocalizedDiagnostic(out string) bool {
	lower := strings.ToLower(out)
	if strings.Contains(lower, "incomplete placeholder code detected") || strings.Contains(lower, "syntax error") || strings.Contains(lower, "go/parser") {
		return false
	}
	errLines := 0
	for _, line := range strings.Split(out, "\n") {
		t := strings.TrimSpace(line)
		if strings.Contains(t, ".go:") || strings.Contains(t, ".ts:") || strings.Contains(t, ".py:") {
			errLines++
		}
	}
	return errLines >= 1 && errLines <= 2
}

func localizedCompileBreakerMessage(threshold int, target string) string {
	return fmt.Sprintf(
		"[RUNTIME CIRCUIT BREAKER: You have %d consecutive small compile errors on %s. Do NOT rewrite the whole file with write_file — use edit_file to fix ONLY the reported offending line(s) shown above.]",
		threshold, target)
}

func (s *thrashingState) observeRunTestsOutcome(out, workspaceState string, hadError bool, threshold int) string {
	if !hadError && isPassingTestOutcome(out) {
		s.consecutiveTestFails = 0
		s.lastTestFailSignature = ""
		s.lastTestWorkspaceState = ""
		return ""
	}
	sig := failedTestSignature(out)
	if sig == "" {
		if hadError {
			sig = "run_tests"
		} else {
			return ""
		}
	}
	ws := strings.TrimSpace(workspaceState)
	if sig == s.lastTestFailSignature && (ws == "" || ws == s.lastTestWorkspaceState) {
		s.consecutiveTestFails++
	} else {
		s.lastTestFailSignature = sig
		s.lastTestWorkspaceState = ws
		s.consecutiveTestFails = 1
	}
	if s.consecutiveTestFails < threshold {
		return ""
	}
	return testFailureCircuitBreakerMessage(threshold, sig)
}

func isPassingTestOutcome(out string) bool {
	if strings.Contains(out, "✅ PASS") {
		return true
	}
	lines := strings.Split(out, "\n")
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "PASS" || strings.HasPrefix(line, "ok ") || strings.HasPrefix(line, "ok\t") {
			return true
		}
	}
	return strings.Contains(out, "# fail 0")
}

func noOpCircuitBreakerMessage(count int, target string) string {
	return fmt.Sprintf(
		"[RUNTIME CIRCUIT BREAKER: %s already has that exact content (%d consecutive no-op edits). STOP editing %s again and move on to the file that actually needs changes.]",
		target, count, target)
}

func compileCircuitBreakerMessage(threshold int, target string) string {
	return fmt.Sprintf(
		"[RUNTIME CIRCUIT BREAKER: You have %d consecutive compile/diagnostic failures on %s. STOP repeating broken drafts or writing brainstorming comments inside source code. Simplify your approach: briefly state the exact logic/invariants in 3-5 short plain-text bullets (outside code comments), then write one complete, minimal, compiling file with zero placeholder returns.]",
		threshold, target)
}

func testFailureCircuitBreakerMessage(threshold int, sig string) string {
	return fmt.Sprintf(
		"[RUNTIME CIRCUIT BREAKER: %s failed %d consecutive times. STOP patching symptoms. Re-read the failing assertion and the root function, state your hypothesis in 2-4 plain-text bullets, then apply a clean root-cause fix.]",
		sig, threshold)
}

func isPlaceholderStubOutput(out string) bool {
	return strings.Contains(out, "incomplete placeholder code detected")
}

func shouldTriggerPlanReset(breakerMsg string) bool {
	if breakerMsg == "" {
		return false
	}
	return strings.Contains(breakerMsg, "consecutive compile/diagnostic failures on") ||
		strings.Contains(breakerMsg, "STOP patching symptoms.")
}

func circuitBreakerMessage(threshold int, target string) string {
	return fmt.Sprintf(
		"[RUNTIME CIRCUIT BREAKER: You have failed %d consecutive attempts on %s. STOP repeating the same edit. Either use edit_file with a smaller 3-6 line old_text copied verbatim from read_file, or use write_file to write the complete corrected file.]",
		threshold, target)
}

func isNoOpEditOutcome(out string) bool {
	lower := strings.ToLower(out)
	return strings.Contains(lower, "edit produced no changes") ||
		strings.Contains(lower, "old_text and new_text are identical")
}

func editOutcomeFailed(out string) bool {
	if strings.Contains(out, "[DIAGNOSTICS WARNING]") {
		return true
	}
	if isNoOpEditOutcome(out) {
		return true
	}
	lower := strings.ToLower(out)
	return strings.Contains(lower, "old_text not found") ||
		strings.Contains(lower, "old_text matched")
}

func editPathsForThrashing(toolName, argsJSON string) []string {
	if paths := batchEditPaths(argsJSON); len(paths) > 0 {
		return paths
	}
	if p := toolPath(toolName, argsJSON); p != "" {
		return []string{p}
	}
	return nil
}

func failedTestSignature(out string) string {
	var names []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "FAIL:") || strings.HasPrefix(line, "--- FAIL:") || strings.HasPrefix(line, "✖ ") || strings.HasPrefix(line, "not ok ") {
			names = append(names, line)
		}
	}
	if len(names) == 0 {
		return ""
	}
	sort.Strings(names)
	return strings.Join(names, "|")
}
