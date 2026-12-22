package builtin

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestShellTimeoutReturnsPartialOutputAndKillsChildGroup(t *testing.T) {
	start := time.Now()
	out, err := (Shell{}).Run(context.Background(), map[string]any{
		"command":         "printf 'partial-line\\n'; (sleep 10) & wait",
		"timeout_seconds": 1,
	})
	elapsed := time.Since(start)
	if elapsed > 4*time.Second {
		t.Fatalf("shell did not kill child process group promptly: elapsed=%v", elapsed)
	}
	if err != nil {
		// Timeout returns an actionable observation with partial output rather than losing it.
		t.Fatalf("expected partial output + timeout message without losing stdout, got err=%v out=%q", err, out)
	}
	if !strings.Contains(out, "partial-line") {
		t.Fatalf("missing partial output: %q", out)
	}
	if !strings.Contains(out, "[TIMEOUT:") {
		t.Fatalf("missing explicit timeout notice: %q", out)
	}
}

func TestShellStripsANSIFromOutput(t *testing.T) {
	out, err := (Shell{}).Run(context.Background(), map[string]any{
		"command": "printf '\\033[32mgreen-ok\\033[0m\\n'",
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "\x1b") {
		t.Fatalf("ANSI escape leaked: %q", out)
	}
	if out != "green-ok" {
		t.Fatalf("got %q", out)
	}
}
