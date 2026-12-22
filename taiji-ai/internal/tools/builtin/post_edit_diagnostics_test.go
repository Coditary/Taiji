package builtin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDetectPlaceholderStubsFlagsNewCommentPlaceholders(t *testing.T) {
	oldSrc := "package dag\n\nfunc Execute() error {\n\treturn nil\n}\n"
	newSrc := "package dag\n\nfunc Execute() error {\n\t// This is getting complicated\n\treturn nil // placeholder\n}\n"
	warn := detectPlaceholderStubs("scheduler.go", oldSrc, newSrc)
	if warn == "" || !strings.Contains(warn, "placeholder") {
		t.Fatalf("expected placeholder warning, got %q", warn)
	}
	if !strings.Contains(warn, "line 5") {
		t.Fatalf("expected line number in placeholder warning, got %q", warn)
	}
}

func TestDetectPlaceholderStubsSkipsCleanDocsTestsAndUnchangedLines(t *testing.T) {
	// Clean code -> empty
	if got := detectPlaceholderStubs("scheduler.go", "", "package dag\nfunc Execute() error { return nil }\n"); got != "" {
		t.Fatalf("clean code should not warn, got %q", got)
	}
	// Markdown / test files -> empty
	if got := detectPlaceholderStubs("README.md", "", "return nil // placeholder\n"); got != "" {
		t.Fatalf("markdown should not warn, got %q", got)
	}
	if got := detectPlaceholderStubs("scheduler_test.go", "", "return nil // placeholder\n"); got != "" {
		t.Fatalf("test file should not warn, got %q", got)
	}
	// Existing untouched placeholder line -> empty
	existing := "package dag\n// placeholder kept elsewhere\nfunc A() {}\n"
	updated := "package dag\n// placeholder kept elsewhere\nfunc A() int { return 1 }\n"
	if got := detectPlaceholderStubs("a.go", existing, updated); got != "" {
		t.Fatalf("unchanged placeholder line should not warn, got %q", got)
	}
}

func TestDetectPlaceholderStubsFlagsDraftMonologueComments(t *testing.T) {
	cases := []string{
		"// This is getting complicated. Let's use a simpler approach.",
		"// Let's refine the architecture.",
		"// Let's try a different approach.",
		"// This is hard.",
		"ready <<= id // This is not valid syntax, fixing below",
	}
	for _, line := range cases {
		src := "package dag\nfunc Execute() error {\n\t" + line + "\n\treturn nil\n}\n"
		if warn := detectPlaceholderStubs("scheduler.go", "", src); warn == "" {
			t.Fatalf("expected warning for draft-monologue comment: %q", line)
		}
	}
}

func TestWriteFileRejectsWildcardFilename(t *testing.T) {
	dir := t.TempDir()
	SetWorkspaceRootsForTest(dir, dir)
	t.Cleanup(func() { SetWorkspaceRootsForTest(".", "") })

	_, err := (WriteFile{}).Run(t.Context(), map[string]any{
		"path":    dir + "/ *scheduler.go",
		"content": "package dag\n",
	})
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "wildcard") {
		t.Fatalf("expected wildcard filename error, got: %v", err)
	}
}

func TestWriteFileNotesIdenticalRewrite(t *testing.T) {
	dir := t.TempDir()
	SetWorkspaceRootsForTest(dir, dir)
	t.Cleanup(func() { SetWorkspaceRootsForTest(".", "") })
	p := dir + "/graph.go"
	src := "package dag\n"
	out1, err := (WriteFile{}).Run(t.Context(), map[string]any{"path": p, "content": src})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out1, "no changes") {
		t.Fatalf("first write should not say no changes: %q", out1)
	}
	out2, err := (WriteFile{}).Run(t.Context(), map[string]any{"path": p, "content": src})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out2, "no changes") {
		t.Fatalf("expected identical rewrite to note no changes, got: %q", out2)
	}
}

func TestAnnotateLocalizedErrorsShowsSourceLineAndEditFileTip(t *testing.T) {
	src := "package p\n\nfunc F() int {\n\treturn unknownVar\n}\n"
	diag := "[DIAGNOSTICS WARNING]\ngo build ./...:\n# example.com/p\n./a.go:4:9: undefined: unknownVar"
	got := annotateLocalizedErrors("a.go", diag, src)
	if !strings.Contains(got, "4 | \treturn unknownVar") {
		t.Fatalf("expected verbatim source line 4, got:\n%s", got)
	}
	if !strings.Contains(strings.ToLower(got), "edit_file") || !strings.Contains(strings.ToLower(got), "do not rewrite") {
		t.Fatalf("expected surgical edit_file tip, got:\n%s", got)
	}
}

func TestAnnotateLocalizedErrorsSkipsWhenTooManyErrors(t *testing.T) {
	src := "1\n2\n3\n4\n5\n"
	diag := "[DIAGNOSTICS WARNING]\n./a.go:1: err\n./a.go:2: err\n./a.go:3: err\n./a.go:4: err\n"
	got := annotateLocalizedErrors("a.go", diag, src)
	if got != diag {
		t.Fatalf("expected >3 unique error lines to leave diagnostic untouched, got:\n%s", got)
	}
}

func TestDetectPlaceholderStubsFlagsSelfCorrectionComments(t *testing.T) {
	cases := []string{
		"// Wait, I keep doing this.",
		"// Wait, I'm doing it again.",
		"// Wait, this is a typo in my thought process.",
	}
	for _, c := range cases {
		src := "package p\nfunc F() {\n\t" + c + "\n}\n"
		if warn := detectPlaceholderStubs("a.go", "", src); warn == "" {
			t.Fatalf("expected warning for self-correction comment: %q", c)
		}
	}
}

func TestAutoRemoveUnusedGoImports(t *testing.T) {
	dir := t.TempDir()
	SetWorkspaceRootsForTest(dir, dir)
	t.Cleanup(func() { SetWorkspaceRootsForTest(".", "") })
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/unused\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "a.go")
	src := "package unused\n\nimport (\n\t\"fmt\"\n\t_ \"net/http\"\n\t\"os\"\n)\n\nfunc Hello() string { return fmt.Sprintf(\"hi\") }\n"
	out, err := (WriteFile{}).Run(t.Context(), map[string]any{
		"path":    p,
		"content": src,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ToLower(out), "auto-removed unused import") {
		t.Fatalf("expected auto-removed unused import note, got:\n%s", out)
	}
	if strings.Contains(out, "[DIAGNOSTICS WARNING]") {
		t.Fatalf("expected build warning to clear after removing unused import, got:\n%s", out)
	}
	gotBytes, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	got := string(gotBytes)
	if strings.Contains(got, `"os"`) {
		t.Fatalf("expected unused import \"os\" to be removed, got:\n%s", got)
	}
	if !strings.Contains(got, `"fmt"`) || !strings.Contains(got, `_ "net/http"`) {
		t.Fatalf("expected used and blank imports to remain, got:\n%s", got)
	}
}

func TestWriteFileRefusesBlindOverwriteOfUnreadExistingFile(t *testing.T) {
	dir := t.TempDir()
	SetWorkspaceRootsForTest(dir, dir)
	t.Cleanup(func() { SetWorkspaceRootsForTest(".", "") })
	existing := filepath.Join(dir, "existing.ts")
	orig := "export const answer = 42;\n"
	if err := os.WriteFile(existing, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := WithRequireReadBeforeOverwrite(WithToolSessionID(t.Context(), "guard-sess"))

	// First write to unread existing file must NOT overwrite it and must show content.
	out1, err := (WriteFile{}).Run(ctx, map[string]any{
		"path":    existing,
		"content": "export const answer = 0;\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ToLower(out1), "not been read") || !strings.Contains(out1, "export const answer = 42;") {
		t.Fatalf("expected unread-file guard message with existing content, got:\n%s", out1)
	}
	raw, _ := os.ReadFile(existing)
	if string(raw) != orig {
		t.Fatalf("existing file must remain untouched on first blind write, got: %q", string(raw))
	}

	// Second write after guard showed content is allowed (explicit full rewrite).
	out2, err := (WriteFile{}).Run(ctx, map[string]any{
		"path":    existing,
		"content": "export const answer = 99;\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out2, "wrote") {
		t.Fatalf("expected second write to succeed, got:\n%s", out2)
	}
	raw2, _ := os.ReadFile(existing)
	if string(raw2) != "export const answer = 99;\n" {
		t.Fatalf("expected updated content, got: %q", string(raw2))
	}

	// Creating a brand-new file still succeeds on the first write.
	brandNew := filepath.Join(dir, "new.ts")
	out3, err := (WriteFile{}).Run(ctx, map[string]any{
		"path":    brandNew,
		"content": "export const x = 1;\n",
	})
	if err != nil || !strings.Contains(out3, "wrote") {
		t.Fatalf("expected brand-new file write to succeed, out=%q err=%v", out3, err)
	}
}
