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

func TestThrashingNoOpEditTripsEarlyWithClearGuidance(t *testing.T) {
	s := newThrashingState()
	args := `{"path":"graph.go"}`
	errOut := "error: edit produced no changes (old_text and new_text are identical)"
	if b := s.observeToolOutcome("edit_file", args, errOut, true, 3); b != "" {
		t.Fatalf("first no-op should not trip breaker, got %q", b)
	}
	b := s.observeToolOutcome("edit_file", args, errOut, true, 3)
	if b == "" {
		t.Fatal("expected second consecutive no-op edit to trip breaker")
	}
	if !strings.Contains(strings.ToLower(b), "already") || !strings.Contains(b, "graph.go") {
		t.Fatalf("expected clear no-op guidance naming file, got %q", b)
	}
}

func TestThrashingCompileErrorGivesSimplificationGuidance(t *testing.T) {
	s := newThrashingState()
	args := `{"path":"scheduler.go"}`
	var b string
	for i := 0; i < 3; i++ {
		b = s.observeToolOutcome("write_file", args, "wrote 100 bytes to scheduler.go\n\n[DIAGNOSTICS WARNING]\nincomplete placeholder code detected:\nline 10: return nil // placeholder", false, 3)
	}
	if b == "" {
		t.Fatal("expected breaker after repeated compile diagnostics")
	}
	lower := strings.ToLower(b)
	if strings.Contains(lower, "smaller 3-6 line old_text") {
		t.Fatalf("compile failure on write_file must not tell model to shrink old_text: %q", b)
	}
	if !strings.Contains(lower, "placeholder") && !strings.Contains(lower, "simplify") {
		t.Fatalf("expected simplification/no-placeholder guidance, got %q", b)
	}
}

func TestThrashingShellTestFailureRespectsWorkspaceState(t *testing.T) {
	s := newThrashingState()
	shellArgs := `{"command":"go test -race -v ./..."}`
	failOut := "--- FAIL: TestDiamondOrder (0.01s)\n    expected done\nFAIL\nexit status 1"

	if b := s.observeToolOutcomeWithState("shell", shellArgs, failOut, "ws1", true, 3); b != "" {
		t.Fatalf("1st shell fail should not trip breaker: %q", b)
	}
	if b := s.observeToolOutcomeWithState("shell", shellArgs, failOut, "ws1", true, 3); b != "" {
		t.Fatalf("2nd shell fail should not trip breaker: %q", b)
	}
	b := s.observeToolOutcomeWithState("shell", shellArgs, failOut, "ws1", true, 3)
	if b == "" || !strings.Contains(b, "TestDiamondOrder") {
		t.Fatalf("expected 3rd consecutive shell test failure to trip plan-reset breaker with test name, got %q", b)
	}
	// Passing shell test resets counter.
	if pass := s.observeToolOutcomeWithState("shell", shellArgs, "PASS\nok example.com/pkg 0.02s", "ws1", false, 3); pass != "" {
		t.Fatalf("passing shell test should not trip breaker: %q", pass)
	}
	if b := s.observeToolOutcomeWithState("shell", shellArgs, failOut, "ws1", true, 3); b != "" {
		t.Fatalf("counter should reset after passing shell test: %q", b)
	}
}

func TestShouldTriggerPlanResetClassification(t *testing.T) {
	if !shouldTriggerPlanReset(compileCircuitBreakerMessage(3, "scheduler.go")) {
		t.Fatal("compile breaker should trigger plan reset")
	}
	if !shouldTriggerPlanReset(testFailureCircuitBreakerMessage(3, "--- FAIL: TestX")) {
		t.Fatal("test failure breaker should trigger plan reset")
	}
	if shouldTriggerPlanReset(noOpCircuitBreakerMessage(2, "graph.go")) {
		t.Fatal("no-op breaker must not trigger plan reset")
	}
	if shouldTriggerPlanReset(circuitBreakerMessage(3, "codec.go")) {
		t.Fatal("match-failure breaker must not trigger plan reset")
	}
}

func TestThrashingSmallLocalizedCompileErrorPrefersEditFileNoPlanReset(t *testing.T) {
	s := newThrashingState()
	args := `{"path":"scheduler.go"}`
	diag := "wrote 3000 bytes to scheduler.go\n\n[DIAGNOSTICS WARNING]\ngo build ./...:\n# example.com/bench/dag\n./scheduler.go:139:3: undefined: final"
	var b string
	for i := 0; i < 3; i++ {
		b = s.observeToolOutcome("write_file", args, diag, false, 3)
	}
	if b == "" {
		t.Fatal("expected breaker after 3 localized compile failures")
	}
	if shouldTriggerPlanReset(b) {
		t.Fatalf("single localized compile error must NOT force blueprint plan reset: %q", b)
	}
	if !strings.Contains(strings.ToLower(b), "edit_file") {
		t.Fatalf("expected surgical edit_file guidance, got %q", b)
	}
}

func TestIsPlaceholderStubOutput(t *testing.T) {
	if !isPlaceholderStubOutput("wrote 100 bytes to apply.go\n\n[DIAGNOSTICS WARNING]\nincomplete placeholder code detected:\nline 10: return nil // placeholder") {
		t.Fatal("expected placeholder diagnostic output to be detected")
	}
	if isPlaceholderStubOutput("wrote 100 bytes to apply.go") {
		t.Fatal("clean write must not trigger immediate plan reset")
	}
}
