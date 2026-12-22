package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
)

// ErrStuckLoop is returned when a model profile with AbortOnStuckLoop enabled
// keeps repeating the exact same failing tool call past the hard-nudge threshold.
var ErrStuckLoop = errors.New("agent stuck in repeating failing tool call loop")

// stuckLoopDetector tracks consecutive failures per (tool_name, canonical_args_hash)
// as well as consecutive identical non-failing calls (such as repeating read_file loops).
type stuckLoopDetector struct {
	failures        map[string]int
	lastKey         string
	consecutiveSame int
}

func newStuckLoopDetector() *stuckLoopDetector {
	return &stuckLoopDetector{
		failures: make(map[string]int),
	}
}

func canonicalArgsHash(argsJSON string) string {
	trimmed := strings.TrimSpace(argsJSON)
	canonical := trimmed
	if trimmed != "" {
		var v any
		if err := json.Unmarshal([]byte(trimmed), &v); err == nil {
			// encoding/json sorts map keys deterministically.
			if b, err := json.Marshal(v); err == nil {
				canonical = string(b)
			}
		}
	}
	sum := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(sum[:12])
}

func (d *stuckLoopDetector) key(toolName, argsJSON, workspaceState string) string {
	base := strings.TrimSpace(toolName) + ":" + canonicalArgsHash(argsJSON)
	if strings.TrimSpace(workspaceState) == "" {
		return base
	}
	return base + ":" + strings.TrimSpace(workspaceState)
}

// observe records a tool call outcome without workspace-state scoping.
func (d *stuckLoopDetector) observe(toolName, argsJSON string, failed bool, threshold int, abortEnabled bool) (nudge string, shouldAbort bool) {
	return d.observeWithState(toolName, argsJSON, "", failed, threshold, abortEnabled)
}

// observeWithState records a tool call outcome scoped by workspaceState so re-running
// tests/builds after modifying files does not falsely trigger a stuck-loop abort.
func (d *stuckLoopDetector) observeWithState(toolName, argsJSON, workspaceState string, failed bool, threshold int, abortEnabled bool) (nudge string, shouldAbort bool) {
	if d == nil {
		return "", false
	}
	k := d.key(toolName, argsJSON, workspaceState)
	if k == d.lastKey {
		d.consecutiveSame++
	} else {
		d.lastKey = k
		d.consecutiveSame = 1
	}
	if !failed {
		delete(d.failures, k)
		if isCacheableReadOnlyTool(toolName) && d.consecutiveSame >= 3 {
			return fmt.Sprintf(
				"[REPEATED CALL: You already called %s with the same arguments %d times in a row and the output is already in context. "+
					"Do NOT repeat it; move on to edit_file or verify.]",
				toolName, d.consecutiveSame,
			), false
		}
		return "", false
	}
	if threshold <= 0 {
		threshold = 2
	}
	d.failures[k]++
	count := d.failures[k]
	if abortEnabled && count > threshold {
		return "", true
	}
	if count >= threshold {
		return fmt.Sprintf(
			"[STUCK LOOP DETECTED: You already called %s with the same arguments %d times and it failed. "+
				"Do NOT repeat the exact same call. Read the error carefully and try a different approach.]",
			toolName, count,
		), false
	}
	return "", false
}

// workspaceStateFingerprint computes a fast, bounded fingerprint of the workspace
// (combining the edit epoch with file path, size, and mtime across non-ignored files)
// so loop detectors distinguish genuine thrashing from edit->test->edit->test progress.
func workspaceStateFingerprint(workDir string, editEpoch int) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "epoch=%d\n", editEpoch)
	dir := strings.TrimSpace(workDir)
	if dir != "" {
		visited := 0
		const maxFiles = 500
		_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				name := d.Name()
				if path != dir && (name == ".git" || name == "node_modules" || name == "vendor" || name == "build" || strings.HasPrefix(name, ".")) {
					return filepath.SkipDir
				}
				return nil
			}
			visited++
			if visited > maxFiles {
				return fs.SkipAll
			}
			info, statErr := d.Info()
			if statErr != nil {
				return nil
			}
			rel, relErr := filepath.Rel(dir, path)
			if relErr != nil {
				rel = path
			}
			_, _ = fmt.Fprintf(h, "%s:%d:%d\n", filepath.ToSlash(rel), info.Size(), info.ModTime().UnixNano())
			return nil
		})
	}
	sum := h.Sum(nil)
	return hex.EncodeToString(sum[:8])
}
