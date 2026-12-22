package builtin

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEditFileSchemaOmitsBatchFilesField(t *testing.T) {
	tool := EditFile{}
	params := tool.Parameters()
	props, ok := params["properties"].(map[string]any)
	if !ok {
		t.Fatalf("expected properties map, got %#v", params)
	}
	if _, hasFiles := props["files"]; hasFiles {
		t.Fatalf("edit_file schema must NOT expose polymorphic files parameter: %#v", props)
	}
	if strings.Contains(strings.ToLower(tool.Description()), "(files)") || strings.Contains(strings.ToLower(tool.Description()), "many files") {
		t.Fatalf("edit_file description should describe single-file editing only, got: %q", tool.Description())
	}
}

func TestEditFileIgnoresEmptyOrNullFilesArg(t *testing.T) {
	dir := t.TempDir()
	SetWorkspaceRootsForTest(dir, dir)
	t.Cleanup(func() { SetWorkspaceRootsForTest(".", "") })

	p := filepath.Join(dir, "sample.txt")
	if err := os.WriteFile(p, []byte("hello world\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name string
		val  any
		from string
		to   string
	}{
		{name: "null_files", val: nil, from: "hello", to: "hi"},
		{name: "empty_files", val: []any{}, from: "hi", to: "hey"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := (EditFile{}).RunWithMetadata(context.Background(), map[string]any{
				"path":  p,
				"edits": []any{map[string]any{"old_text": tc.from, "new_text": tc.to}},
				"files": tc.val,
			})
			if err != nil {
				t.Fatalf("expected edit to succeed, got err: %v", err)
			}
			if strings.Contains(res.Text, "batch_edit") {
				t.Fatalf("expected single-file edit, got batch_edit output: %q", res.Text)
			}
			got, _ := os.ReadFile(p)
			if !strings.Contains(string(got), tc.to) {
				t.Fatalf("expected %q in file, got %q", tc.to, string(got))
			}
		})
	}
}

func TestGoDiagnosticsDurationTracking(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.go")
	if err := os.WriteFile(p, []byte("package a\n\nfunc F() int { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ResetGoDiagnosticsDuration()
	_ = runGoDiagnostics(p)
	if GoDiagnosticsDurationNs() <= 0 {
		t.Fatalf("expected positive go diagnostics duration after running check, got %d", GoDiagnosticsDurationNs())
	}
}
