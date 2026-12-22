package builtin

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVerifyToolGoPackagePassAndFail(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/vtest\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "math.go"), []byte("package vtest\n\nfunc Add(a, b int) int { return a + b }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "math_test.go"), []byte("package vtest\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {\n\tif Add(2, 3) != 5 { t.Fatalf(\"want 5\") }\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	out, err := (Verify{}).Run(context.Background(), map[string]any{"path": dir})
	if err != nil {
		t.Fatalf("verify pass failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "PASS") {
		t.Fatalf("expected PASS summary, got %q", out)
	}

	// Break implementation and expect verify failure with actionable test output.
	if err := os.WriteFile(filepath.Join(dir, "math.go"), []byte("package vtest\n\nfunc Add(a, b int) int { return a - b }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err = (Verify{}).Run(context.Background(), map[string]any{"path": dir})
	if err == nil {
		t.Fatalf("expected verify error on failing test, got out=%q", out)
	}
	if !strings.Contains(out, "TestAdd") && !strings.Contains(err.Error(), "TestAdd") {
		t.Fatalf("expected failing test name in output: out=%q err=%v", out, err)
	}
}

func TestVerifyTimeoutDoesNotDumpRawJSON(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/vhang\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "hang_test.go"), []byte("package vhang\n\nimport (\n\t\"testing\"\n\t\"time\"\n)\n\nfunc TestHang(t *testing.T) {\n\ttime.Sleep(5 * time.Second)\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	out, err := (Verify{}).Run(context.Background(), map[string]any{
		"path":            dir,
		"timeout_seconds": 1,
	})
	if err == nil {
		t.Fatalf("expected timeout error, got out=%q", out)
	}
	if !strings.Contains(out, "[TIMEOUT:") {
		t.Fatalf("expected [TIMEOUT: marker, got:\n%s", out)
	}
	if strings.Contains(out, `"Action":"start"`) || strings.Contains(out, `{"Time":`) {
		t.Fatalf("timeout output must not dump raw go test -json NDJSON, got:\n%s", out)
	}
}
