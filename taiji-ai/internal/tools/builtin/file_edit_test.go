package builtin

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestApplyFileEditsSingleReplace(t *testing.T) {
	out, lines, err := applyFileEdits("alpha\nbeta\ngamma\n", []fileEdit{
		{OldText: "beta", NewText: "BETA"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "BETA") || strings.Contains(out, "beta") {
		t.Fatalf("unexpected content: %q", out)
	}
	if len(lines) != 1 || lines[0] != 2 {
		t.Fatalf("lines=%v", lines)
	}
}

func TestApplyFileEditsRejectsAmbiguous(t *testing.T) {
	_, _, err := applyFileEdits("foo\nfoo\n", []fileEdit{{OldText: "foo", NewText: "bar"}})
	if err == nil || !strings.Contains(err.Error(), "2 times") {
		t.Fatalf("expected ambiguity error, got %v", err)
	}
}

func TestApplyFileEditsWhitespaceTolerant(t *testing.T) {
	out, _, err := applyFileEdits("  hello  \nworld\n", []fileEdit{
		{OldText: "hello\nworld", NewText: "hi\nthere"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "hi") || !strings.Contains(out, "there") {
		t.Fatalf("unexpected: %q", out)
	}
}

func TestEditFileTool(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "a.txt")
	if err := os.WriteFile(path, []byte("one\ntwo\nthree\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := (EditFile{}).RunWithMetadata(t.Context(), map[string]any{
		"path": path,
		"edits": []any{
			map[string]any{"old_text": "two", "new_text": "TWO"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Text, "edited") {
		t.Fatalf("text=%q", res.Text)
	}
	raw, _ := os.ReadFile(path)
	if string(raw) != "one\nTWO\nthree\n" {
		t.Fatalf("file=%q", raw)
	}
}

func TestReadFileLineNumbersAndWindow(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "big.txt")
	var lines []string
	for i := 1; i <= 10; i++ {
		lines = append(lines, "line"+strings.Repeat("x", i))
	}
	content := strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := (ReadFile{}).Run(t.Context(), map[string]any{
		"path":       path,
		"start_line": 3,
		"end_line":   5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "linexxx\nlinexxxx\nlinexxxxx") {
		t.Fatalf("missing requested raw lines: %q", out)
	}
	if strings.Contains(out, "   3 |") {
		t.Fatalf("read_file must omit line number prefixes: %q", out)
	}
	if strings.Contains(out, "linexxxxxx") {
		t.Fatalf("should not include line 6: %q", out)
	}
	if !strings.Contains(out, "Showing lines 3-5 of 10") {
		t.Fatalf("missing continuation footer: %q", out)
	}
}

func TestReadFileLargeDefaultWindow(t *testing.T) {
	var lines []string
	for i := 1; i <= 350; i++ {
		lines = append(lines, fmt.Sprintf("L%d", i))
	}
	out, total, truncated := formatFileContentWithLineNumbers(strings.Join(lines, "\n"), 0, 0)
	if total != 350 || !truncated {
		t.Fatalf("total=%d truncated=%v", total, truncated)
	}
	if !strings.Contains(out, "   1 |") || !strings.Contains(out, " 200 |") {
		t.Fatalf("expected first 200 lines: %q", out[:200])
	}
	if strings.Contains(out, " 201 |") {
		t.Fatal("should truncate at 200")
	}
}

func TestEditFileToolFlatSingleEditArgs(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "flat.txt")
	if err := os.WriteFile(path, []byte("alpha\nbeta\ngamma\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := (EditFile{}).RunWithMetadata(t.Context(), map[string]any{
		"path":     path,
		"old_text": "beta",
		"new_text": "BETA",
	})
	if err != nil {
		t.Fatalf("flat edit failed: %v", err)
	}
	if !strings.Contains(res.Text, "edited") {
		t.Fatalf("unexpected text: %q", res.Text)
	}
	raw, _ := os.ReadFile(path)
	if string(raw) != "alpha\nBETA\ngamma\n" {
		t.Fatalf("file=%q", raw)
	}
}

func TestEditFileFailureReturnsClosestSurroundingLines(t *testing.T) {
	var lines []string
	for i := 1; i <= 25; i++ {
		lines = append(lines, fmt.Sprintf("func filler%d() int { return %d }", i, i))
	}
	lines[14] = "func calculateOrderTotal(items []int) int {"
	lines[15] = "\tsum := 0"
	lines[16] = "\treturn sum"
	lines[17] = "}"
	content := strings.Join(lines, "\n") + "\n"

	// Slight typo in first line should still surface lines around line 15, not lines 1..4.
	_, _, err := applyFileEdits(content, []fileEdit{{
		OldText: "func calclateOrderTotal(items []int) int {\n\tsum := 0",
		NewText: "func calculateOrderTotal(items []int) int {\n\tsum := 1",
	}})
	if err == nil {
		t.Fatal("expected mismatch error")
	}
	msg := err.Error()
	if !strings.Contains(msg, "15 |") || !strings.Contains(msg, "calculateOrderTotal") {
		t.Fatalf("expected closest line context around line 15, got:\n%s", msg)
	}
}

func TestEditFileFailurePinpointsExactDivergingLine(t *testing.T) {
	content := strings.Join([]string{
		"package httpmw",
		"",
		"import (",
		"\t\"net/http\"",
		")",
		"",
		"type StatusRecorder struct {",
		"\thttp.ResponseWriter",
		"\tStatus      int",
		"\twroteHeader bool",
		"}",
		"",
		"func (sr *StatusRecorder) WriteHeader(code int) {",
		"\tif sr.wroteHeader {",
		"\t\treturn",
		"\t}",
		"\tsr.Status = code",
		"\tsr.wroteHeader = true",
		"\tsr.ResponseWriter.WriteHeader(code)",
		"}",
	}, "\n") + "\n"

	// Starts with matching line 1 ("package httpmw") but diverges at line 17.
	oldText := strings.Join([]string{
		"package httpmw",
		"",
		"import (",
		"\t\"net/http\"",
		")",
		"",
		"type StatusRecorder struct {",
		"\thttp.ResponseWriter",
		"\tStatus      int",
		"\twroteHeader bool",
		"}",
		"",
		"func (sr *StatusRecorder) WriteHeader(code int) {",
		"\tif sr.wroteHeader {",
		"\t\treturn",
		"\t}",
		"\tsr.Status = 999",
		"\tsr.wroteHeader = true",
		"\tsr.ResponseWriter.WriteHeader(code)",
		"}",
	}, "\n")

	_, _, err := applyFileEdits(content, []fileEdit{{OldText: oldText, NewText: oldText}})
	if err == nil {
		t.Fatal("expected mismatch error")
	}
	msg := err.Error()
	if !strings.Contains(msg, "17") || !strings.Contains(msg, "sr.Status = code") {
		t.Fatalf("expected error to pinpoint diverging line 17, got:\n%s", msg)
	}
}

func TestApplyFileEditsCollapsedWhitespaceFallback(t *testing.T) {
	content := "type StatusRecorder struct {\n\thttp.ResponseWriter\n\tStatus      int\n\twroteHeader bool\n}\n"
	out, _, err := applyFileEdits(content, []fileEdit{{
		OldText: "type StatusRecorder struct {\n\thttp.ResponseWriter\n\tStatus int\n\twroteHeader bool\n}",
		NewText: "type StatusRecorder struct {\n\thttp.ResponseWriter\n\tStatus      int\n\twroteHeader bool\n\tBytes       int\n}",
	}})
	if err != nil {
		t.Fatalf("expected collapsed-whitespace unique match to succeed, got: %v", err)
	}
	if !strings.Contains(out, "Bytes       int") {
		t.Fatalf("unexpected output:\n%s", out)
	}
}

func TestEditFileLineRangeReplacement(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "lines.go")
	orig := "package demo\n\nfunc Broken() int {\n\tx := 1\n\treturn x + bad\n}\n\nfunc Keep() int { return 42 }\n"
	if err := os.WriteFile(path, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}

	// Flat start_line + end_line + new_text replaces lines 3..6 without needing old_text.
	res, err := (EditFile{}).RunWithMetadata(t.Context(), map[string]any{
		"path":       path,
		"start_line": 3,
		"end_line":   6,
		"new_text":   "func Fixed() int {\n\treturn 7\n}",
	})
	if err != nil {
		t.Fatalf("line-range edit failed: %v", err)
	}
	if !strings.Contains(res.Text, "Successfully edited") {
		t.Fatalf("expected compact edit confirmation, got: %s", res.Text)
	}
	if strings.Contains(res.Text, "DIAGNOSTICS WARNING") {
		t.Fatalf("clean standalone .go edit outside go.mod must not emit spurious go.mod warning, got: %s", res.Text)
	}
	if changed, _ := res.Data["changed_lines"].([]int); len(changed) != 1 || changed[0] != 3 {
		t.Fatalf("expected changed_lines=[3] in metadata, got %+v", res.Data["changed_lines"])
	}
	raw, _ := os.ReadFile(path)
	want := "package demo\n\nfunc Fixed() int {\n\treturn 7\n}\n\nfunc Keep() int { return 42 }\n"
	if string(raw) != want {
		t.Fatalf("got:\n%q\nwant:\n%q", string(raw), want)
	}

	// Out-of-bounds end_line should report file line count clearly.
	_, err = (EditFile{}).RunWithMetadata(t.Context(), map[string]any{
		"path":       path,
		"start_line": 1,
		"end_line":   99,
		"new_text":   "x",
	})
	if err == nil || !strings.Contains(err.Error(), "exceeds file length") {
		t.Fatalf("expected out-of-bounds error, got: %v", err)
	}

	// Empty new_text deletes the line range cleanly.
	_, err = (EditFile{}).RunWithMetadata(t.Context(), map[string]any{
		"path":       path,
		"start_line": 6,
		"end_line":   7,
		"new_text":   "",
	})
	if err != nil {
		t.Fatalf("line-range delete failed: %v", err)
	}
	raw, _ = os.ReadFile(path)
	wantAfterDel := "package demo\n\nfunc Fixed() int {\n\treturn 7\n}\n"
	if string(raw) != wantAfterDel {
		t.Fatalf("after delete got:\n%q\nwant:\n%q", string(raw), wantAfterDel)
	}
}

func TestApplyFileEditsEOFTrailingBlankLineTolerance(t *testing.T) {
	content := "package upatch\n\nfunc ParseDiff(s string) error {\n\treturn nil\n}\n"
	// Reproduces hard-diff-patch s08: model adds an extra trailing blank line at EOF.
	oldText := "func ParseDiff(s string) error {\n\treturn nil\n}\n\n"
	out, _, err := applyFileEdits(content, []fileEdit{{
		OldText: oldText,
		NewText: "func ParseDiff(s string) error {\n\treturn ErrInvalid\n}",
	}})
	if err != nil {
		t.Fatalf("expected EOF trailing-blank-line tolerance to succeed, got: %v", err)
	}
	if !strings.Contains(out, "return ErrInvalid") {
		t.Fatalf("unexpected output:\n%s", out)
	}
}

func TestEditFileMultilineMismatchSuggestsSmallerOldTextOrWriteFile(t *testing.T) {
	content := "a\nb\nc\nd\ne\nf\ng\nh\ni\nj\nk\n"
	_, _, err := applyFileEdits(content, []fileEdit{{
		OldText: "a\nb\nc\nd\ne\nWRONG\ng\nh\ni\nj\n",
		NewText: "a\nb\nc\nd\ne\nf\ng\nh\ni\nj\n",
	}})
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "write_file") {
		t.Fatalf("expected large multiline mismatch to suggest write_file, got:\n%s", err.Error())
	}
	if strings.Contains(err.Error(), "start_line") {
		t.Fatalf("multiline mismatch should not suggest start_line/end_line, got:\n%s", err.Error())
	}
}

func TestEditFileRejectsNoOpIdenticalReplacement(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "topic.go")
	orig := "package pubsub\n\nfunc Foo() bool {\n\treturn true\n}\n"
	if err := os.WriteFile(path, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := (EditFile{}).RunWithMetadata(t.Context(), map[string]any{
		"path":     path,
		"old_text": "return true",
		"new_text": "return true",
	})
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "no changes") {
		t.Fatalf("expected no-op edit error when old_text == new_text, got: %v", err)
	}
}

func TestReplaceOncePreservesTrailingNewlineOnFuzzyMatch(t *testing.T) {
	orig := "package demo\n\nfunc Foo() int {\n\treturn 1  \n}\n"
	out, _, err := applyFileEdits(orig, []fileEdit{{
		OldText: "func Foo() int {\n\treturn 1\n}",
		NewText: "func Foo() int {\n\treturn 2\n}",
	}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.HasSuffix(out, "\n") {
		t.Fatalf("expected trailing newline to be preserved, got %q", out)
	}

	origCollapsed := "package demo\n\nfunc Bar() int {\n\treturn   1\n}\n"
	out2, _, err := applyFileEdits(origCollapsed, []fileEdit{{
		OldText: "func Bar() int {\n\treturn 1\n}",
		NewText: "func Bar() int {\n\treturn 3\n}",
	}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.HasSuffix(out2, "\n") {
		t.Fatalf("expected trailing newline to be preserved on collapsed match, got %q", out2)
	}
}

func TestReplaceOnceIndentNormalizedReappliesRealIndent(t *testing.T) {
	orig := "func main() {\n\tif true {\n\t\tx := 1\n\t\ty := x + 1\n\t\t_ = y\n\t}\n}\n"
	out, _, err := applyFileEdits(orig, []fileEdit{{
		OldText: "x := 1\ny := x + 1\n_ = y",
		NewText: "x := 2\ny := x * 3\n_ = y",
	}})
	if err != nil {
		t.Fatalf("expected indent-normalized match to succeed, got: %v", err)
	}
	want := "func main() {\n\tif true {\n\t\tx := 2\n\t\ty := x * 3\n\t\t_ = y\n\t}\n}\n"
	if out != want {
		t.Fatalf("got:\n%q\nwant:\n%q", out, want)
	}

	// Ambiguous unindented block must NOT be applied.
	dup := "func f() {\n\tif a {\n\t\tx := 1\n\t}\n\tif b {\n\t\tx := 1\n\t}\n}\n"
	if _, _, err := applyFileEdits(dup, []fileEdit{{
		OldText: "x := 1",
		NewText: "x := 2",
	}}); err == nil {
		t.Fatal("expected ambiguous indent-normalized match to fail")
	}
}
