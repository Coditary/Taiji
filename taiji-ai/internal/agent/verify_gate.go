package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/coditary/taiji/internal/tools"
)

const maxVerifyGateRetries = 1

type verifyGateState struct {
	lastEditStep     int
	lastEditedPath   string
	lastPassStep     int
	gateRetriesSpent int
}

func (s *verifyGateState) recordEdit(step int, argsJSON string) {
	if step > s.lastEditStep {
		s.lastEditStep = step
	}
	if p := extractEditedPath(argsJSON); p != "" {
		s.lastEditedPath = p
	}
}

func (s *verifyGateState) recordVerifyPass(step int) {
	if step > s.lastPassStep {
		s.lastPassStep = step
	}
}

func (s *verifyGateState) needsCheck() bool {
	return s.lastEditStep > 0 && s.lastPassStep < s.lastEditStep && s.gateRetriesSpent < maxVerifyGateRetries
}

// runVerifyBeforeDoneGate runs a deterministic check when the model tries to finish
// after editing code files without a passing verification since its last edit.
// Returns "" when verification passes (or is inapplicable/unavailable) so zero extra
// tokens or turns are spent on clean code. Returns a compact failure message otherwise.
func runVerifyBeforeDoneGate(ctx context.Context, reg *tools.Registry, state *verifyGateState, workDir string) string {
	if state == nil || !state.needsCheck() || reg == nil {
		return ""
	}
	if _, ok := reg.Get("verify"); !ok {
		return ""
	}
	if !isCodeFilePath(state.lastEditedPath) {
		return ""
	}
	targetDir := strings.TrimSpace(workDir)
	if targetDir == "" {
		targetDir = "."
	}
	if state.lastEditedPath != "" {
		full := state.lastEditedPath
		if !filepath.IsAbs(full) && strings.TrimSpace(workDir) != "" {
			full = filepath.Join(workDir, full)
		}
		if d := filepath.Dir(full); d != "" && d != "." {
			targetDir = d
		}
	}
	payload, _ := json.Marshal(map[string]any{
		"path":            targetDir,
		"timeout_seconds": 25,
	})
	res, err := reg.Run(ctx, "verify", string(payload))
	if err == nil {
		state.recordVerifyPass(state.lastEditStep)
		return ""
	}
	if strings.Contains(err.Error(), "could not auto-detect project toolchain") {
		return ""
	}
	state.gateRetriesSpent++
	detail := strings.TrimSpace(res.Text)
	if detail == "" {
		detail = err.Error()
	}
	return fmt.Sprintf("[VERIFY-BEFORE-DONE FAILED] Code edits have not passed verification yet. Fix these errors before finishing:\n%s", detail)
}

func isCodeFilePath(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".go", ".ts", ".tsx", ".js", ".jsx", ".rs", ".py", ".c", ".cpp", ".cc", ".h", ".hpp", ".java", ".kt":
		return true
	default:
		return false
	}
}

func isEditMatchFailure(out string) bool {
	lower := strings.ToLower(out)
	return strings.Contains(lower, "old_text not found") ||
		strings.Contains(lower, "matched") && strings.Contains(lower, "times") ||
		strings.Contains(lower, "overlap") ||
		strings.Contains(lower, "no changes")
}

// isShellVerifyCommand recognizes shell commands that execute project builds/tests
// so verify_gate.go does not redundantly re-run tests the model already passed via shell.
// Deliberately does NOT treat standalone `go vet` as sufficient verification when tests exist.
func isShellVerifyCommand(argsJSON string) bool {
	var raw map[string]any
	if err := json.Unmarshal([]byte(argsJSON), &raw); err != nil {
		return false
	}
	cmd, _ := raw["command"].(string)
	cmd = strings.ToLower(strings.TrimSpace(cmd))
	if cmd == "" {
		return false
	}
	markers := []string{
		"go test", "go build",
		"npm test", "npm run test", "pnpm test", "yarn test", "vitest", "jest",
		"tsc --noemit", "npx tsc",
		"pytest", "python -m pytest", "python3 -m pytest",
		"cargo test", "cargo check",
		"make test",
	}
	for _, m := range markers {
		if strings.Contains(cmd, m) {
			return true
		}
	}
	return false
}
