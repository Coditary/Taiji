package builtin

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEditFileReturnsCompactAckAndKeepsDiffInMetadata(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "app.txt")
	if err := os.WriteFile(path, []byte("alpha\nbeta\ngamma\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := (EditFile{}).RunWithMetadata(t.Context(), map[string]any{
		"path":     path,
		"old_text": "beta",
		"new_text": "BETA",
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Text, "@@") || strings.Contains(res.Text, "-beta") || strings.Contains(res.Text, "+BETA") {
		t.Fatalf("edit_file LLM response must NOT include unified diff spam, got:\n%s", res.Text)
	}
	if strings.Contains(res.Text, "\n") {
		t.Fatalf("expected 1-line confirmation from edit_file, got:\n%s", res.Text)
	}
	diffText, _ := res.Data["diff"].(string)
	if !strings.Contains(diffText, "-beta") || !strings.Contains(diffText, "+BETA") {
		t.Fatalf("edit_file must still store diff in Data[diff] for UI, got: %q", diffText)
	}
}

func TestReadFileCleanOutputNoLinePrefixesAndProfileWindow(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "big.txt")
	var lines []string
	for i := 1; i <= 500; i++ {
		lines = append(lines, fmt.Sprintf("code line %d", i))
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Default (frontier) read should be clean text without "   1 | " prefixes and large window.
	out, err := (ReadFile{}).Run(t.Context(), map[string]any{"path": path})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "   1 | ") {
		t.Fatalf("read_file should omit line number prefixes so models copy old_text verbatim, got:\n%s", out[:120])
	}
	if !strings.Contains(out, "code line 500") {
		t.Fatalf("default frontier read_file window should include all 500 lines")
	}

	// Local profile context should scale the default window down to 200 lines.
	ctx := WithReadWindowOptions(context.Background(), ReadWindowOptions{MaxLines: 200, MaxBytes: 50 * 1024})
	outLocal, err := (ReadFile{}).Run(ctx, map[string]any{"path": path})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(outLocal, "code line 200") {
		t.Fatalf("local window should include line 200")
	}
	if strings.Contains(outLocal, "code line 201") {
		t.Fatalf("local window should stop at line 200")
	}
	if !strings.Contains(outLocal, "start_line=201") {
		t.Fatalf("truncated read_file should give continuation hint, got tail:\n%s", outLocal[len(outLocal)-120:])
	}
}

func TestShellNonZeroExitSetsIsError(t *testing.T) {
	res, err := (Shell{}).RunWithMetadata(t.Context(), map[string]any{
		"command": "echo boom >&2; exit 7",
	})
	if err != nil {
		t.Fatalf("expected structured non-zero exit result, not hard Go error: %v", err)
	}
	if !res.IsError {
		t.Fatalf("expected IsError=true on non-zero shell exit, got res=%+v", res)
	}
	if !strings.Contains(res.Text, "boom") || !strings.Contains(res.Text, "exited with code 7") {
		t.Fatalf("unexpected shell output: %q", res.Text)
	}
}

func TestEditResilienceArgsOverlapAndCRLF(t *testing.T) {
	// 1. JSON string edits array
	edits, err := parseFileEdits(map[string]any{
		"edits": `[{"oldText":"foo","newText":"bar"}]`,
	})
	if err != nil || len(edits) != 1 || edits[0].OldText != "foo" || edits[0].NewText != "bar" {
		t.Fatalf("JSON string + camelCase normalization failed: edits=%+v err=%v", edits, err)
	}

	// 2. Single object edits
	edits2, err := parseFileEdits(map[string]any{
		"edits": map[string]any{"old_text": "a", "new_text": "b"},
	})
	if err != nil || len(edits2) != 1 || edits2[0].OldText != "a" {
		t.Fatalf("single object edits normalization failed: edits=%+v err=%v", edits2, err)
	}

	// 3. Original-buffer matching rejects overlapping edits
	_, _, err = applyFileEdits("alpha beta gamma\n", []fileEdit{
		{OldText: "alpha beta", NewText: "ALPHA BETA"},
		{OldText: "beta gamma", NewText: "BETA GAMMA"},
	})
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "overlap") {
		t.Fatalf("expected overlap error when matching edits against original buffer, got: %v", err)
	}

	// 4. BOM and CRLF preserved on untouched lines
	root := t.TempDir()
	path := filepath.Join(root, "win.txt")
	original := "\xef\xbb\xbfone\r\ntwo\r\nthree\r\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = (EditFile{}).RunWithMetadata(t.Context(), map[string]any{
		"path":     path,
		"old_text": "two",
		"new_text": "TWO",
	})
	if err != nil {
		t.Fatalf("CRLF edit failed: %v", err)
	}
	got, _ := os.ReadFile(path)
	want := "\xef\xbb\xbfone\r\nTWO\r\nthree\r\n"
	if string(got) != want {
		t.Fatalf("BOM/CRLF not preserved:\ngot:  %q\nwant: %q", string(got), want)
	}

	// 5. Advertised EditFile schema must not expose start_line/end_line
	params := (EditFile{}).Parameters()
	props := params["properties"].(map[string]any)
	editsItem := props["edits"].(map[string]any)["items"].(map[string]any)["properties"].(map[string]any)
	if _, has := editsItem["start_line"]; has {
		t.Fatalf("EditFile schema must not advertise start_line when read_file omits line numbers")
	}
	if _, has := editsItem["end_line"]; has {
		t.Fatalf("EditFile schema must not advertise end_line when read_file omits line numbers")
	}
}
