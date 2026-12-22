package builtin

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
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
	return enrichResultWithPostEditDiagnosticsDiff(path, text, "", "")
}

func enrichResultWithPostEditDiagnosticsDiff(path, text, oldContent, newContent string) string {
	ext := strings.ToLower(filepath.Ext(path))
	var notes []string
	switch ext {
	case ".go":
		warn, autoNote := runGoDiagnosticsWithNote(path)
		if autoNote != "" {
			text += " " + autoNote
		}
		if warn != "" {
			contentForSnippet := newContent
			if autoNote != "" {
				if updated, err := os.ReadFile(path); err == nil {
					contentForSnippet = string(updated)
				}
			}
			notes = append(notes, annotateLocalizedErrors(path, warn, contentForSnippet))
		}
	case ".py":
		if n := runPythonDiagnostics(path); n != "" {
			notes = append(notes, n)
		}
	}
	if stub := detectPlaceholderStubs(path, oldContent, newContent); stub != "" {
		notes = append(notes, stub)
	}
	if len(notes) == 0 {
		return text
	}
	return text + "\n\n" + strings.Join(notes, "\n\n")
}

func isCodeSourceFile(path string) bool {
	base := strings.ToLower(filepath.Base(path))
	if strings.HasSuffix(base, "_test.go") || strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") {
		return false
	}
	switch strings.ToLower(filepath.Ext(base)) {
	case ".go", ".ts", ".tsx", ".js", ".jsx", ".py", ".rs":
		return true
	default:
		return false
	}
}

func detectPlaceholderStubs(path, oldContent, newContent string) string {
	if newContent == "" || !isCodeSourceFile(path) {
		return ""
	}
	oldSet := map[string]int{}
	for _, line := range splitContentLines(oldContent) {
		oldSet[strings.TrimSpace(line)]++
	}
	var hits []string
	for i, line := range splitContentLines(newContent) {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if oldSet[trimmed] > 0 {
			oldSet[trimmed]--
			continue
		}
		if isPlaceholderStubLine(trimmed) {
			hits = append(hits, "line "+itoaDiag(i+1)+": "+trimmed)
			if len(hits) >= 3 {
				break
			}
		}
	}
	if len(hits) == 0 {
		return ""
	}
	return "[DIAGNOSTICS WARNING]\nincomplete placeholder code detected:\n" +
		strings.Join(hits, "\n") +
		"\nComplete the real implementation cleanly (do not leave placeholder returns or brainstorming comments in source code)."
}

func isPlaceholderStubLine(trimmed string) bool {
	lower := strings.ToLower(trimmed)
	if idx := strings.Index(lower, "//"); idx >= 0 {
		comment := lower[idx+2:]
		if containsStubMarker(comment) {
			return true
		}
	}
	if idx := strings.Index(lower, "#"); idx >= 0 && (strings.HasPrefix(lower, "#") || strings.Contains(lower, " #")) {
		comment := lower[idx+1:]
		if containsStubMarker(comment) {
			return true
		}
	}
	if strings.Contains(lower, `panic("not implemented")`) || strings.Contains(lower, `panic("todo")`) || strings.Contains(lower, "todo!()") {
		return true
	}
	return false
}

func containsStubMarker(comment string) bool {
	markers := []string{
		"placeholder",
		"todo: implement",
		"fixme: implement",
		"let's try a different",
		"let's refine",
		"let's rewrite",
		"this is getting complicated",
		"this is getting confusing",
		"this is hard",
		"fixing below",
		"i keep doing this",
		"i'm doing it again",
		"thought process",
	}
	for _, m := range markers {
		if strings.Contains(comment, m) {
			return true
		}
	}
	return false
}

var diagFileLineRe = regexp.MustCompile(`([^\s:]+\.go):(\d+):`)

func annotateLocalizedErrors(path, diagOut, content string) string {
	if content == "" || diagOut == "" {
		return diagOut
	}
	base := filepath.Base(path)
	seen := map[int]bool{}
	var lineNums []int
	for _, m := range diagFileLineRe.FindAllStringSubmatch(diagOut, -1) {
		if filepath.Base(m[1]) != base {
			continue
		}
		ln, err := strconv.Atoi(m[2])
		if err != nil || ln <= 0 || seen[ln] {
			continue
		}
		seen[ln] = true
		lineNums = append(lineNums, ln)
	}
	if len(lineNums) == 0 || len(lineNums) > 3 {
		return diagOut
	}
	sort.Ints(lineNums)
	fileLines := splitContentLines(content)
	var snippets []string
	for _, ln := range lineNums {
		if ln >= 1 && ln <= len(fileLines) {
			snippets = append(snippets, "  "+itoaDiag(ln)+" | "+fileLines[ln-1])
		}
	}
	if len(snippets) == 0 {
		return diagOut
	}
	return diagOut + "\nOffending line(s):\n" + strings.Join(snippets, "\n") +
		"\nTip: Only " + itoaDiag(len(lineNums)) + " line(s) failed. Use edit_file to fix ONLY the reported line(s) — do NOT rewrite the whole file with write_file."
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
