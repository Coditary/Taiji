package builtin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGlobSearchUsesGlobwalk(t *testing.T) {
	if resolveTaijiToolsBinary() == "" {
		t.Skip("taiji-tools not built; run make taiji-tools in taiji-ai")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "hello.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := (GlobSearch{}).Run(t.Context(), map[string]any{
		"pattern": "*.go",
		"path":    dir,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if strings.TrimSpace(line) == "hello.go" {
			return
		}
	}
	t.Fatalf("expected hello.go in %q", out)
}

func TestGlobSearchPureGoFallbackWorksWithoutTaijiTools(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("TAIJI_TOOLS", "")
	t.Setenv("TAIJI_GLOBWALK", "")
	t.Setenv("PATH", "")
	SetWorkspaceRootsForTest(dir, dir)
	t.Cleanup(func() { SetWorkspaceRootsForTest(".", "") })

	if err := os.MkdirAll(filepath.Join(dir, "pkg", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"main.go", "pkg/a.go", "pkg/sub/b.go", "README.md", ".git/ignored.go"} {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	out, err := (GlobSearch{}).Run(t.Context(), map[string]any{
		"pattern": "**/*.go",
		"path":    dir,
	})
	if err != nil {
		t.Fatalf("glob_search failed without taiji-tools: %v", err)
	}
	for _, want := range []string{"main.go", "pkg/a.go", "pkg/sub/b.go"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in output:\n%s", want, out)
		}
	}
	if strings.Contains(out, ".git") || strings.Contains(out, "README.md") {
		t.Fatalf("unexpected match in output:\n%s", out)
	}
}

func TestGlobSearchExpandsBracePatterns(t *testing.T) {
	dir := t.TempDir()
	SetWorkspaceRootsForTest(dir, dir)
	t.Cleanup(func() { SetWorkspaceRootsForTest(".", "") })
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"a.go", "sub/b.go", "notes.txt", "README.md"} {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out, err := (GlobSearch{}).Run(t.Context(), map[string]any{
		"pattern": "**/*{go,txt}",
		"path":    dir,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"a.go", "sub/b.go", "notes.txt"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in output:\n%s", want, out)
		}
	}
	if strings.Contains(out, "README.md") {
		t.Fatalf("did not expect README.md in output:\n%s", out)
	}
}
