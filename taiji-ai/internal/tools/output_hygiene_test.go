package tools

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestStripANSI(t *testing.T) {
	in := "\x1b[31mFAIL\x1b[0m \x1b[1;32mok\x1b[0m\n\x1b]0;window title\x07plain\nprogress\rfinal"
	got := StripANSI(in)
	if strings.Contains(got, "\x1b") {
		t.Fatalf("still contains escape sequence: %q", got)
	}
	if !strings.Contains(got, "FAIL ok") {
		t.Fatalf("expected cleaned color text, got %q", got)
	}
	if !strings.Contains(got, "plain\nfinal") {
		t.Fatalf("expected plain and final lines, got %q", got)
	}
}

func TestSanitizeToolOutputCapsAndSpillsToTempFile(t *testing.T) {
	var lines []string
	for i := 1; i <= 250; i++ {
		lines = append(lines, "\x1b[36mline "+itoaTest(i)+"\x1b[0m")
	}
	raw := strings.Join(lines, "\n")
	dir := t.TempDir()

	cleaned, overflow := SanitizeToolOutput(raw, OutputHygieneOptions{
		HeadLines:   50,
		TailLines:   50,
		MaxBytes:    32 * 1024,
		OverflowDir: dir,
	})
	if overflow == "" {
		t.Fatal("expected overflow file path for 250-line output")
	}
	if strings.Contains(cleaned, "\x1b") {
		t.Fatalf("cleaned output still contains ANSI: %q", cleaned)
	}
	if !strings.Contains(cleaned, "line 1\n") || !strings.Contains(cleaned, "line 50\n") {
		t.Fatalf("missing head lines in %q", cleaned[:200])
	}
	if !strings.Contains(cleaned, "line 201\n") || !strings.Contains(cleaned, "line 250") {
		t.Fatalf("missing tail lines in %q", cleaned[len(cleaned)-200:])
	}
	if strings.Contains(cleaned, "\nline 100\n") {
		t.Fatalf("middle line 100 should have been omitted")
	}
	if !strings.Contains(cleaned, overflow) {
		t.Fatalf("expected overflow path %q in notice: %q", overflow, cleaned)
	}
	saved, err := os.ReadFile(overflow)
	if err != nil {
		t.Fatalf("read overflow file: %v", err)
	}
	if strings.Contains(string(saved), "\x1b") {
		t.Fatalf("overflow file should also be ANSI-cleaned")
	}
	if !strings.Contains(string(saved), "line 100") {
		t.Fatalf("overflow file missing middle content")
	}
}

type noisyStubTool struct{ out string }

func (n noisyStubTool) Name() string        { return "noisy" }
func (n noisyStubTool) Description() string { return "noisy" }
func (n noisyStubTool) Parameters() map[string]any {
	return map[string]any{"type": "object"}
}
func (n noisyStubTool) Run(_ context.Context, _ map[string]any) (string, error) {
	return n.out, nil
}

func TestRegistryRunAppliesOutputHygiene(t *testing.T) {
	var lines []string
	for i := 1; i <= 180; i++ {
		lines = append(lines, "\x1b[33mitem "+itoaTest(i)+"\x1b[0m")
	}
	reg := NewRegistry()
	reg.Register(noisyStubTool{out: strings.Join(lines, "\n")})
	res, err := reg.Run(context.Background(), "noisy", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Text, "\x1b") {
		t.Fatalf("ANSI leaked through Registry.Run")
	}
	if !strings.Contains(res.Text, "omitted; full output saved to") {
		t.Fatalf("expected overflow cap notice, got len=%d", len(res.Text))
	}
	if strings.Contains(res.Text, "\nitem 90\n") {
		t.Fatalf("expected middle line 90 to be omitted")
	}
}

func itoaTest(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
