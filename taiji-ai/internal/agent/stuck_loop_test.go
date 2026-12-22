package agent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/tools"
	"github.com/coditary/taiji/internal/tools/builtin"
)

func TestStuckLoopDetectorTracksToolNameAndArgsHash(t *testing.T) {
	d := newStuckLoopDetector()

	// Canonical JSON hashing: key ordering and whitespace should normalize to the same hash.
	nudge, abort := d.observe("shell", `{"command":"false","cwd":"."}`, true, 2, true)
	if nudge != "" || abort {
		t.Fatalf("first failure should not nudge or abort; got nudge=%q abort=%v", nudge, abort)
	}

	nudge, abort = d.observe("shell", `{ "cwd": ".", "command": "false" }`, true, 2, true)
	if !strings.Contains(nudge, "STUCK LOOP DETECTED") || abort {
		t.Fatalf("second identical failure should hard-nudge without abort yet; got nudge=%q abort=%v", nudge, abort)
	}

	nudge, abort = d.observe("shell", `{"command":"false","cwd":"."}`, true, 2, true)
	if !abort {
		t.Fatalf("third identical failure with abortEnabled=true should abort; got nudge=%q abort=%v", nudge, abort)
	}

	// Success resets count for that call.
	d.observe("shell", `{"command":"false","cwd":"."}`, false, 2, true)
	nudge, abort = d.observe("shell", `{"command":"false","cwd":"."}`, true, 2, true)
	if nudge != "" || abort {
		t.Fatalf("expected reset after success; got nudge=%q abort=%v", nudge, abort)
	}

	// Frontier safety net (threshold=3, abortEnabled=false) nudges at 3 and never aborts.
	f := newStuckLoopDetector()
	for i := 1; i <= 4; i++ {
		n, a := f.observe("verify", `{"path":"."}`, true, 3, false)
		if a {
			t.Fatalf("frontier should never hard-abort (call %d)", i)
		}
		if i < 3 && n != "" {
			t.Fatalf("unexpected early nudge at call %d: %q", i, n)
		}
		if i >= 3 && !strings.Contains(n, "STUCK LOOP DETECTED") {
			t.Fatalf("expected nudge at call %d, got %q", i, n)
		}
	}
}

func TestLoopAbortsCleanlyOnStuckLoopForLocal16GB(t *testing.T) {
	dir := t.TempDir()
	builtin.SetWorkspaceRootsForTest(dir, dir)
	t.Cleanup(func() { builtin.SetWorkspaceRootsForTest(".", "") })
	reg := tools.NewRegistry()
	builtin.Register(reg)

	failingCall := provider.ToolCall{ID: "c", Name: "shell", Args: `{"command":"echo broken && exit 1"}`}
	rec := &kvRecordingProvider{
		id: "rec",
		responses: []provider.CompletionResponse{
			{ToolCalls: []provider.ToolCall{{ID: "c1", Name: failingCall.Name, Args: failingCall.Args}}},
			{ToolCalls: []provider.ToolCall{{ID: "c2", Name: failingCall.Name, Args: failingCall.Args}}},
			{ToolCalls: []provider.ToolCall{{ID: "c3", Name: failingCall.Name, Args: failingCall.Args}}},
			{Content: "should not reach here"},
		},
	}
	providers := provider.NewStaticRegistry("rec", map[string]provider.Provider{"rec": rec})
	cfg := &taijicfg.Config{
		Root: dir,
		Agent: taijicfg.AgentConfig{
			MaxSteps:     8,
			ModelProfile: string(taijicfg.ModelProfileLocal16GB),
		},
	}

	res, err := Run(context.Background(), RunRequest{
		Goal:      "Run the check",
		Providers: providers,
		Tools:     reg,
		Config:    cfg,
		WorkDir:   dir,
	})
	if !errors.Is(err, ErrStuckLoop) {
		t.Fatalf("expected ErrStuckLoop, got err=%v", err)
	}
	if res == nil || res.Metrics.StuckLoops < 1 {
		t.Fatalf("expected RunResult with StuckLoops >= 1, got %+v", res)
	}
	// Verify step 2 injected the hard nudge into the tool observation seen by step 3.
	if len(rec.requests) != 3 {
		t.Fatalf("expected 3 steps before clean abort, got %d", len(rec.requests))
	}
	lastReq := rec.requests[2]
	foundNudge := false
	for _, m := range lastReq.Messages {
		if m.Role == provider.RoleTool && strings.Contains(m.Content, "STUCK LOOP DETECTED") {
			foundNudge = true
			break
		}
	}
	if !foundNudge {
		t.Fatalf("expected hard nudge in tool observation before abort")
	}
}

func TestAutoVerifyAfterEditForLocal16GB(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	builtin.SetWorkspaceRootsForTest(dir, dir)
	t.Cleanup(func() { builtin.SetWorkspaceRootsForTest(".", "") })
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/av\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "calc.go"), []byte("package av\n\nfunc Double(x int) int { return x }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "calc_test.go"), []byte("package av\n\nimport \"testing\"\n\nfunc TestDouble(t *testing.T) {\n\tif Double(3) != 6 { t.Fatalf(\"got %d\", Double(3)) }\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	reg := tools.NewRegistry()
	builtin.Register(reg)

	rec := &kvRecordingProvider{
		id: "rec",
		responses: []provider.CompletionResponse{
			// Step 1: makes a still-broken edit -> auto-verify should report FAIL immediately.
			{ToolCalls: []provider.ToolCall{{ID: "e1", Name: "edit_file", Args: `{"path":"calc.go","old_text":"return x","new_text":"return x + 1"}`}}},
			// Step 2: fixes it -> auto-verify should report PASS immediately.
			{ToolCalls: []provider.ToolCall{{ID: "e2", Name: "edit_file", Args: `{"path":"calc.go","old_text":"return x + 1","new_text":"return x * 2"}`}}},
			{Content: "Fixed Double."},
		},
	}
	providers := provider.NewStaticRegistry("rec", map[string]provider.Provider{"rec": rec})
	cfg := &taijicfg.Config{
		Root: dir,
		Agent: taijicfg.AgentConfig{
			MaxSteps:     6,
			ModelProfile: string(taijicfg.ModelProfileLocal16GB),
		},
	}

	res, err := Run(context.Background(), RunRequest{
		Goal:      "Fix Double in calc.go",
		Providers: providers,
		Tools:     reg,
		Config:    cfg,
		WorkDir:   dir,
	})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if res.Answer != "Fixed Double." {
		t.Fatalf("unexpected answer: %q", res.Answer)
	}
	if len(rec.requests) < 3 {
		t.Fatalf("expected 3 requests, got %d", len(rec.requests))
	}

	// Check observations recorded in messages.
	var toolObs []string
	for _, m := range res.Messages {
		if m.Role == provider.RoleTool && m.Name == "edit_file" {
			toolObs = append(toolObs, m.Content)
		}
	}
	if len(toolObs) != 2 {
		t.Fatalf("expected 2 edit_file observations, got %d", len(toolObs))
	}
	if !strings.Contains(toolObs[0], "[AUTO-VERIFY FAILED]") {
		t.Fatalf("expected first broken edit to include [AUTO-VERIFY FAILED], got:\n%s", toolObs[0])
	}
	if !strings.Contains(toolObs[1], "[AUTO-VERIFY PASS]") {
		t.Fatalf("expected second fixed edit to include [AUTO-VERIFY PASS], got:\n%s", toolObs[1])
	}
}

func TestIsDuplicateToolCallDoesNotCacheAfterEditOrFailure(t *testing.T) {
	verifyCall := provider.ToolCall{ID: "1", Name: "verify", Args: `{"path":"."}`}
	msgs := []provider.Message{
		{Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{verifyCall}},
		{Role: provider.RoleTool, Name: "verify", ToolCallID: "1", Content: "FAIL (go test)\nerror: go tests failed"},
		{Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{{ID: "2", Name: "edit_file", Args: `{"path":"a.go","old_text":"x","new_text":"y"}`}}},
		{Role: provider.RoleTool, Name: "edit_file", ToolCallID: "2", Content: "edited a.go"},
	}
	if isDuplicateToolCall(msgs, verifyCall) {
		t.Fatalf("verify call after edit_file must NOT be treated as cached duplicate")
	}

	readCall := provider.ToolCall{ID: "r1", Name: "read_file", Args: `{"path":"a.go"}`}
	msgs2 := []provider.Message{
		{Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{readCall}},
		{Role: provider.RoleTool, Name: "read_file", ToolCallID: "r1", Content: "package a"},
		{Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{{ID: "e1", Name: "edit_file", Args: `{"path":"a.go","old_text":"a","new_text":"b"}`}}},
		{Role: provider.RoleTool, Name: "edit_file", ToolCallID: "e1", Content: "edited a.go"},
	}
	if isDuplicateToolCall(msgs2, readCall) {
		t.Fatalf("read_file after edit_file must NOT be treated as cached duplicate")
	}
}

func TestIsDuplicateToolCallIgnoresPrunedObservation(t *testing.T) {
	readCall := provider.ToolCall{ID: "r1", Name: "read_file", Args: `{"path":"patch_test.go","start_line":1,"end_line":77}`}
	msgsStale := []provider.Message{
		{Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{readCall}},
		{Role: provider.RoleTool, Name: "read_file", ToolCallID: "r1", Content: "[Pruned stale read_file output for patch_test.go (superseded by later edit/read)]"},
	}
	if isDuplicateToolCall(msgsStale, readCall) {
		t.Fatalf("pruned stale observation must NOT be returned as cached duplicate")
	}

	msgsSizePruned := []provider.Message{
		{Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{readCall}},
		{Role: provider.RoleTool, Name: "read_file", ToolCallID: "r1", Content: "line1\n[... 60 lines pruned from older step to save context ...]\nline86"},
	}
	if isDuplicateToolCall(msgsSizePruned, readCall) {
		t.Fatalf("size-pruned observation must NOT be returned as cached duplicate")
	}
}

func TestStuckLoopDetectorNudgesOnRepeatedIdenticalReads(t *testing.T) {
	d := newStuckLoopDetector()
	args := `{"path":"parser.go"}`
	if n, a := d.observe("read_file", args, false, 2, true); n != "" || a {
		t.Fatalf("1st read should not nudge/abort: n=%q a=%v", n, a)
	}
	if n, a := d.observe("read_file", args, false, 2, true); n != "" || a {
		t.Fatalf("2nd read should not nudge/abort: n=%q a=%v", n, a)
	}
	n, a := d.observe("read_file", args, false, 2, true)
	if !strings.Contains(n, "REPEATED CALL") || a {
		t.Fatalf("3rd consecutive identical read should nudge without aborting: n=%q a=%v", n, a)
	}
}

func TestAutoVerifyDistinguishesBuildErrorFromPartialTestFailure(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/av2\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package av2\n\nfunc A() int { return 1 }\nfunc B() int { return 0 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a_test.go"), []byte("package av2\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) { if A() != 1 { t.Fatal(\"A\") } }\nfunc TestB(t *testing.T) { if B() != 2 { t.Fatal(\"B\") } }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	reg := tools.NewRegistry()
	builtin.Register(reg)

	// Build OK, partial test failure: must say build OK / continue remaining edits.
	out := runAutoVerifyAfterEdit(context.Background(), reg, "edit_file", `{"path":"a.go"}`, dir)
	if !strings.Contains(out, "[AUTO-VERIFY FAILED]") || !strings.Contains(out, "build OK") {
		t.Fatalf("expected [AUTO-VERIFY FAILED] with build OK hint, got:\n%s", out)
	}

	// Compile error: must clearly flag compile/vet error.
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package av2\n\nfunc A() int { return os.Getpid() }\nfunc B() int { return 2 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out = runAutoVerifyAfterEdit(context.Background(), reg, "edit_file", `{"path":"a.go"}`, dir)
	if !strings.Contains(out, "[AUTO-VERIFY FAILED]") || !strings.Contains(out, "compile/vet error") {
		t.Fatalf("expected [AUTO-VERIFY FAILED] with compile/vet error hint, got:\n%s", out)
	}
}

func TestLoopSkipsRedundantAutoVerifyWhenDiagnosticsAlreadyFailed(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	builtin.SetWorkspaceRootsForTest(dir, dir)
	t.Cleanup(func() { builtin.SetWorkspaceRootsForTest(".", "") })
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/nodup\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "calc.go"), []byte("package nodup\n\nfunc Double(x int) int { return x }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "calc_test.go"), []byte("package nodup\n\nimport \"testing\"\n\nfunc TestDouble(t *testing.T) {\n\tif Double(3) != 6 { t.Fatal(\"bad\") }\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	reg := tools.NewRegistry()
	builtin.Register(reg)

	rec := &kvRecordingProvider{
		id: "rec",
		responses: []provider.CompletionResponse{
			// Introduce a compile error: edit_file's Go diagnostics will catch it.
			{ToolCalls: []provider.ToolCall{{ID: "e1", Name: "edit_file", Args: `{"path":"calc.go","old_text":"return x","new_text":"return unknownVar"}`}}},
			{Content: "done"},
		},
	}
	providers := provider.NewStaticRegistry("rec", map[string]provider.Provider{"rec": rec})
	cfg := &taijicfg.Config{
		Root: dir,
		Agent: taijicfg.AgentConfig{
			MaxSteps:     4,
			ModelProfile: string(taijicfg.ModelProfileLocal16GB),
		},
	}
	res, err := Run(context.Background(), RunRequest{
		Goal:      "Fix calc.go",
		Providers: providers,
		Tools:     reg,
		Config:    cfg,
		WorkDir:   dir,
	})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	var editObs string
	for _, m := range res.Messages {
		if m.Role == provider.RoleTool && m.Name == "edit_file" {
			editObs = m.Content
		}
	}
	if !strings.Contains(editObs, "[DIAGNOSTICS WARNING]") {
		t.Fatalf("expected [DIAGNOSTICS WARNING] in edit_file output, got:\n%s", editObs)
	}
	if strings.Contains(editObs, "[AUTO-VERIFY FAILED]") {
		t.Fatalf("expected redundant [AUTO-VERIFY FAILED] to be skipped when diagnostics already failed, got:\n%s", editObs)
	}
}

func TestStuckLoopDetectorRespectsWorkspaceStateChanges(t *testing.T) {
	d := newStuckLoopDetector()
	args := `{"command":"go test ./..."}`

	// Failing go test across distinct workspace states (edits in between) must NOT nudge or abort.
	for _, ws := range []string{"ws1", "ws2", "ws3", "ws4"} {
		n, a := d.observeWithState("shell", args, ws, true, 2, true)
		if n != "" || a {
			t.Fatalf("fail at new workspace state %s must not false-trigger stuck loop (nudge=%q abort=%v)", ws, n, a)
		}
	}

	// Repeating without editing (same ws4) must nudge on 2nd and abort on 3rd.
	n, a := d.observeWithState("shell", args, "ws4", true, 2, true)
	if !strings.Contains(n, "STUCK LOOP DETECTED") || a {
		t.Fatalf("2nd identical fail at same workspace state should nudge, got n=%q a=%v", n, a)
	}
	_, a = d.observeWithState("shell", args, "ws4", true, 2, true)
	if !a {
		t.Fatalf("3rd identical fail at same workspace state should abort")
	}
}

func TestLoopDoesNotFalseAbortWhenEditingBetweenFailingShellTests(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	builtin.SetWorkspaceRootsForTest(dir, dir)
	t.Cleanup(func() { builtin.SetWorkspaceRootsForTest(".", "") })
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/wsstate\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "calc.go"), []byte("package wsstate\n\nfunc Val() int { return 0 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "calc_test.go"), []byte("package wsstate\n\nimport \"testing\"\n\nfunc TestVal(t *testing.T) {\n\tif Val() != 3 { t.Fatalf(\"got %d\", Val()) }\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	reg := tools.NewRegistry()
	builtin.Register(reg)

	// Agent runs failing `go test ./...` 3 times, editing calc.go between each run, then passes on 4th.
	rec := &kvRecordingProvider{
		id: "rec",
		responses: []provider.CompletionResponse{
			{ToolCalls: []provider.ToolCall{{ID: "s1", Name: "shell", Args: `{"command":"go test ./..."}`}}},
			{ToolCalls: []provider.ToolCall{{ID: "e1", Name: "edit_file", Args: `{"path":"calc.go","old_text":"return 0","new_text":"return 1"}`}}},
			{ToolCalls: []provider.ToolCall{{ID: "s2", Name: "shell", Args: `{"command":"go test ./..."}`}}},
			{ToolCalls: []provider.ToolCall{{ID: "e2", Name: "edit_file", Args: `{"path":"calc.go","old_text":"return 1","new_text":"return 2"}`}}},
			{ToolCalls: []provider.ToolCall{{ID: "s3", Name: "shell", Args: `{"command":"go test ./..."}`}}},
			{ToolCalls: []provider.ToolCall{{ID: "e3", Name: "edit_file", Args: `{"path":"calc.go","old_text":"return 2","new_text":"return 3"}`}}},
			{ToolCalls: []provider.ToolCall{{ID: "s4", Name: "shell", Args: `{"command":"go test ./..."}`}}},
			{Content: "All tests pass now."},
		},
	}
	providers := provider.NewStaticRegistry("rec", map[string]provider.Provider{"rec": rec})
	cfg := &taijicfg.Config{
		Root: dir,
		Agent: taijicfg.AgentConfig{
			MaxSteps:     12,
			ModelProfile: string(taijicfg.ModelProfileLocal16GB),
		},
	}
	res, err := Run(context.Background(), RunRequest{
		Goal:      "Fix Val to return 3",
		Providers: providers,
		Tools:     reg,
		Config:    cfg,
		WorkDir:   dir,
	})
	if err != nil {
		t.Fatalf("expected Run to succeed without false ErrStuckLoop, got err=%v", err)
	}
	if res.Metrics.StuckLoops != 0 {
		t.Fatalf("expected 0 stuck loops when editing between test runs, got %d", res.Metrics.StuckLoops)
	}
}
