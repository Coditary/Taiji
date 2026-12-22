package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestBenchCmdListOutputsTenTasks(t *testing.T) {
	app := &App{}
	cmd := newBenchCmd(app)
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--list"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("bench --list failed: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 10 {
		t.Fatalf("expected 10 benchmark tasks listed, got %d:\n%s", len(lines), out.String())
	}
	if !strings.Contains(out.String(), "bugfix-off-by-one") || !strings.Contains(out.String(), "multi-file-interface-update") {
		t.Fatalf("unexpected bench --list output:\n%s", out.String())
	}
}
