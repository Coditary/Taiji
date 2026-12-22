package agent

import (
	"strings"
	"testing"
)

func TestThrashingEditCircuitBreaker(t *testing.T) {
	s := newThrashingState()
	args := `{"path":"a.go"}`
	var breaker string
	for i := 0; i < 3; i++ {
		breaker = s.observeToolOutcome("edit_file", args, "[DIAGNOSTICS WARNING]\nvet failed", false, 3)
	}
	if breaker == "" || !strings.Contains(breaker, "RUNTIME CIRCUIT BREAKER") {
		t.Fatalf("expected breaker, got %q", breaker)
	}
	if !strings.Contains(breaker, "a.go") {
		t.Fatalf("expected path in breaker: %q", breaker)
	}
	s.observeToolOutcome("edit_file", args, "edited a.go", false, 3)
	breaker = s.observeToolOutcome("edit_file", args, "[DIAGNOSTICS WARNING]\n", false, 3)
	if breaker != "" {
		t.Fatalf("expected counter reset after clean edit, got %q", breaker)
	}
}

func TestThrashingRunTestsCircuitBreaker(t *testing.T) {
	s := newThrashingState()
	failOut := "❌ FAIL: 1 failed\nFAIL: TestFoo (pkg/a)"
	var breaker string
	for i := 0; i < 3; i++ {
		breaker = s.observeToolOutcome("run_tests", `{}`, failOut, true, 3)
	}
	if breaker == "" || !strings.Contains(breaker, "FAIL: TestFoo") {
		t.Fatalf("expected breaker with test sig, got %q", breaker)
	}
	pass := s.observeToolOutcome("run_tests", `{}`, "✅ PASS: 1 tests across 1 packages (0.1s)", false, 3)
	if pass != "" {
		t.Fatal("pass should not trip breaker")
	}
	breaker = s.observeToolOutcome("run_tests", `{}`, failOut, true, 3)
	if breaker != "" {
		t.Fatal("expected test failure counter reset after pass")
	}
}

func TestThrashingCircuitBreakerUsesCoreToolGuidanceOnly(t *testing.T) {
	msg := circuitBreakerMessage(2, "codec.go")
	for _, forbidden := range []string{"file_outline", "go_symbol_intel", "workspace_checkpoint", "ask_user", "start_line", "end_line"} {
		if strings.Contains(msg, forbidden) {
			t.Fatalf("circuit breaker must not reference %q: %s", forbidden, msg)
		}
	}
	if !strings.Contains(msg, "read_file") {
		t.Fatalf("circuit breaker should guide using core read_file tool: %s", msg)
	}
	if !strings.Contains(msg, "write_file") {
		t.Fatalf("circuit breaker should suggest write_file fallback: %s", msg)
	}
}

func TestThrashingWriteFileResetsFailedEditCounter(t *testing.T) {
	s := newThrashingState()
	args := `{"path":"codec.go"}`
	_ = s.observeToolOutcome("edit_file", args, "error: old_text not found", true, 2)
	// A clean write_file on the same path resets the consecutive failure counter.
	if breaker := s.observeToolOutcome("write_file", args, "wrote 120 bytes to codec.go", false, 2); breaker != "" {
		t.Fatalf("clean write_file should not trip breaker, got %q", breaker)
	}
	// Next single edit_file failure should not immediately trip threshold=2.
	if breaker := s.observeToolOutcome("edit_file", args, "error: old_text not found", true, 2); breaker != "" {
		t.Fatalf("expected counter reset after clean write_file, got %q", breaker)
	}
}

func TestThrashingRunTestsRespectsWorkspaceStateChanges(t *testing.T) {
	s := newThrashingState()
	failOut := "❌ FAIL: 1 failed\nFAIL: TestFoo (pkg/a)"

	// First failure at workspace state ws1.
	if b := s.observeToolOutcomeWithState("run_tests", `{}`, failOut, "ws1", true, 2); b != "" {
		t.Fatalf("1st fail should not trip breaker: %q", b)
	}
	// Workspace changed (file was edited) -> ws2. Must NOT falsely trip threshold=2!
	if b := s.observeToolOutcomeWithState("run_tests", `{}`, failOut, "ws2", true, 2); b != "" {
		t.Fatalf("fail after workspace edit should not falsely trip breaker: %q", b)
	}
	// Repeating run_tests again with NO workspace change (still ws2) MUST trip threshold=2.
	if b := s.observeToolOutcomeWithState("run_tests", `{}`, failOut, "ws2", true, 2); b == "" {
		t.Fatalf("expected breaker on repeated test failure with unchanged workspace state")
	}
}
