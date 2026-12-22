package builtin

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoSyntaxDiagnosticsInvalid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.go")
	if err := os.WriteFile(path, []byte("package p\nfunc {\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	msg := goSyntaxDiagnostics(path)
	if msg == "" || !strings.Contains(msg, "go/parser") {
		t.Fatalf("expected parser error, got %q", msg)
	}
}

func TestEnrichResultSkipsNonGo(t *testing.T) {
	out := enrichResultWithGoDiagnostics("readme.md", "ok")
	if out != "ok" {
		t.Fatalf("unexpected: %q", out)
	}
}

func TestEditAndWriteFileReportCrossPackageGoBuildErrors(t *testing.T) {
	dir := t.TempDir()
	SetWorkspaceRootsForTest(dir, dir)
	t.Cleanup(func() { SetWorkspaceRootsForTest(".", "") })

	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/diagmod\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pkgA := filepath.Join(dir, "internal", "a")
	pkgB := filepath.Join(dir, "internal", "b")
	if err := os.MkdirAll(pkgA, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(pkgB, 0o755); err != nil {
		t.Fatal(err)
	}
	fileA := filepath.Join(pkgA, "a.go")
	fileB := filepath.Join(pkgB, "b.go")
	if err := os.WriteFile(fileA, []byte("package a\n\nfunc Foo() int { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fileB, []byte("package b\n\nimport \"example.com/diagmod/internal/a\"\n\nfunc Bar() int { return a.Foo() }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Break signature in package a; package a itself still builds, but package b breaks!
	out, err := (EditFile{}).Run(context.Background(), map[string]any{
		"path":     fileA,
		"old_text": "func Foo() int { return 1 }",
		"new_text": "func Foo(x int) int { return x }",
	})
	if err != nil {
		t.Fatalf("EditFile unexpected err: %v", err)
	}
	if !strings.Contains(out, "[DIAGNOSTICS WARNING]") || !strings.Contains(out, "b.go") {
		t.Fatalf("expected cross-package build diagnostic referencing b.go, got:\n%s", out)
	}

	// Fix via WriteFile; diagnostics must clear.
	out, err = (WriteFile{}).Run(context.Background(), map[string]any{
		"path":    fileA,
		"content": "package a\n\nfunc Foo() int { return 42 }\n",
	})
	if err != nil {
		t.Fatalf("WriteFile unexpected err: %v", err)
	}
	if strings.Contains(out, "[DIAGNOSTICS WARNING]") {
		t.Fatalf("expected clean build after fix, got:\n%s", out)
	}
}
