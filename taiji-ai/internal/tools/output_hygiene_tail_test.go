package tools

import (
	"os"
	"strings"
	"testing"
)

func TestSanitizeToolOutputTailOnlyKeepsBottomErrors(t *testing.T) {
	var lines []string
	for i := 1; i <= 250; i++ {
		lines = append(lines, "output line "+itoaTest(i))
	}
	lines[248] = "FATAL: undefined symbol foo"
	lines[249] = "exit status 1"
	raw := strings.Join(lines, "\n")
	dir := t.TempDir()

	cleaned, overflow := SanitizeToolOutput(raw, OutputHygieneOptions{
		TailOnly:    true,
		TailLines:   40,
		MaxBytes:    50 * 1024,
		OverflowDir: dir,
	})
	if overflow == "" {
		t.Fatal("expected overflow file path for tail-only truncation")
	}
	if strings.Contains(cleaned, "output line 1\n") {
		t.Fatalf("tail-only truncation should drop early lines, got head=%q", cleaned[:120])
	}
	if !strings.Contains(cleaned, "FATAL: undefined symbol foo") || !strings.Contains(cleaned, "exit status 1") {
		t.Fatalf("tail-only truncation dropped bottom errors: %q", cleaned)
	}
	if !strings.Contains(cleaned, overflow) {
		t.Fatalf("tail-only notice missing overflow path %q: %q", overflow, cleaned)
	}
	saved, err := os.ReadFile(overflow)
	if err != nil {
		t.Fatalf("read overflow file: %v", err)
	}
	if !strings.Contains(string(saved), "output line 1\n") {
		t.Fatalf("overflow file should preserve full output including head")
	}
}
