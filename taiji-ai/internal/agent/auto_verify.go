package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/coditary/taiji/internal/tools"
)

func isEditToolName(name string) bool {
	switch strings.TrimSpace(name) {
	case "edit_file", "write_file", "batch_edit", "apply_patch":
		return true
	default:
		return false
	}
}

func extractEditedPath(argsJSON string) string {
	var raw map[string]any
	if err := json.Unmarshal([]byte(argsJSON), &raw); err != nil {
		return ""
	}
	if p, ok := raw["path"].(string); ok && strings.TrimSpace(p) != "" {
		return strings.TrimSpace(p)
	}
	if files, ok := raw["files"].([]any); ok && len(files) > 0 {
		if first, ok := files[0].(map[string]any); ok {
			if p, ok := first["path"].(string); ok && strings.TrimSpace(p) != "" {
				return strings.TrimSpace(p)
			}
		}
	}
	return ""
}

// runAutoVerifyAfterEdit runs the deterministic verify tool after a successful code edit
// and returns a compact formatted block to append directly to the edit tool observation.
func runAutoVerifyAfterEdit(ctx context.Context, reg *tools.Registry, toolName, argsJSON, workDir string) string {
	if !isEditToolName(toolName) || reg == nil {
		return ""
	}
	if _, ok := reg.Get("verify"); !ok {
		return ""
	}
	target := extractEditedPath(argsJSON)
	verifyPath := strings.TrimSpace(workDir)
	if verifyPath == "" {
		verifyPath = "."
	}
	if target != "" {
		full := target
		if !filepath.IsAbs(full) && strings.TrimSpace(workDir) != "" {
			full = filepath.Join(workDir, full)
		}
		dir := filepath.Dir(full)
		if dir != "" && dir != "." {
			verifyPath = dir
		}
	}
	payload, _ := json.Marshal(map[string]any{
		"path":            verifyPath,
		"timeout_seconds": 20,
	})
	res, err := reg.Run(ctx, "verify", string(payload))
	if err != nil {
		// Silently skip non-code directories where no toolchain is detected.
		if strings.Contains(err.Error(), "could not auto-detect project toolchain") {
			return ""
		}
		detail := strings.TrimSpace(res.Text)
		if detail == "" {
			detail = err.Error()
		}
		if isAutoVerifyBuildOrVetError(detail, err) {
			return fmt.Sprintf("[AUTO-VERIFY FAILED] (compile/vet error — fix before proceeding)\n%s", detail)
		}
		return fmt.Sprintf("[AUTO-VERIFY FAILED] (build OK; if other files still need edits, proceed to them before fixing remaining test failures)\n%s", detail)
	}
	detail := strings.TrimSpace(res.Text)
	if detail == "" {
		return "[AUTO-VERIFY PASS]"
	}
	return fmt.Sprintf("[AUTO-VERIFY PASS]\n%s", detail)
}

func isAutoVerifyBuildOrVetError(detail string, err error) bool {
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "vet") {
		return true
	}
	lower := strings.ToLower(detail)
	return strings.HasPrefix(lower, "fail (go vet)") ||
		strings.Contains(lower, "[build failed]") ||
		strings.Contains(lower, "fail (build)") ||
		strings.Contains(lower, "undefined:") ||
		strings.Contains(lower, "imported and not used") ||
		strings.Contains(lower, "syntax error:")
}
