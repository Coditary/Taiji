package builtin

import (
	"bytes"
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	postEditMaxErrorLines = 10
	fastDiagTimeout       = 500 * time.Millisecond
)

// enrichResultWithPostEditDiagnostics runs only fast synchronous checks after a
// file mutation (Go syntax/build/vet, Python ruff with 500ms hard cap).
// Slow whole-project checks (cold tsc --noEmit, cargo check) are intentionally
// deferred to verify_gate.go at the end of the turn to avoid stalling multi-file edits.
// Clean edits return text unchanged (0 extra tokens).
func enrichResultWithPostEditDiagnostics(path, text string) string {
	ext := strings.ToLower(filepath.Ext(path))
	var note string
	switch ext {
	case ".go":
		note = runGoDiagnostics(path)
	case ".py":
		note = runPythonDiagnostics(path)
	}
	if note == "" {
		return text
	}
	return text + "\n\n" + note
}

func capDiagnosticLines(out string, maxLines int) string {
	if maxLines <= 0 {
		maxLines = postEditMaxErrorLines
	}
	trimmed := strings.TrimSpace(out)
	if trimmed == "" {
		return ""
	}
	lines := strings.Split(trimmed, "\n")
	if len(lines) > maxLines {
		omitted := len(lines) - maxLines
		return strings.Join(lines[:maxLines], "\n") + "\n... (" + itoaDiag(omitted) + " more line(s) truncated)"
	}
	return trimmed
}

func itoaDiag(n int) string {
	if n <= 0 {
		return "0"
	}
	buf := make([]byte, 0, 12)
	for n > 0 {
		buf = append(buf, byte('0'+n%10))
		n /= 10
	}
	for i, j := 0, len(buf)-1; i < j; i, j = i+1, j-1 {
		buf[i], buf[j] = buf[j], buf[i]
	}
	return string(buf)
}

func runPythonDiagnostics(path string) string {
	if _, err := exec.LookPath("ruff"); err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), fastDiagTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ruff", "check", "--output-format=concise", "--no-fix", path)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	if err == nil || ctx.Err() != nil {
		return ""
	}
	out := capDiagnosticLines(buf.String(), postEditMaxErrorLines)
	if out == "" {
		return ""
	}
	return "[DIAGNOSTICS WARNING]\nruff:\n" + out
}
