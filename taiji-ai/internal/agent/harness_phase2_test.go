package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/tools"
	"github.com/coditary/taiji/internal/tools/builtin"
)

func TestDeferredToolSearchListsDescribesAndInvokes(t *testing.T) {
	reg := tools.NewRegistry()
	builtin.Register(reg)

	core, deferred := applyDeferredToolSurface(toProviderTools(reg.Definitions()), true)
	if len(core) > 8 {
		t.Fatalf("expected <= 8 core tools including tool_search, got %d", len(core))
	}
	if len(deferred) == 0 {
		t.Fatal("expected non-core built-in tools to be deferred")
	}
	hasSearch := false
	hasStrictEdit := false
	for _, d := range core {
		if d.Name == toolSearchName {
			hasSearch = true
		}
		if d.Name == "edit_file" && d.Strict {
			hasStrictEdit = true
		}
	}
	if !hasSearch {
		t.Fatal("tool_search missing from deferred core tool surface")
	}
	if !hasStrictEdit {
		t.Fatal("edit_file should be marked Strict on strict-enabled profiles")
	}

	// Search by keyword
	listRes, err := runToolSearch(context.Background(), reg, deferred, `{"query":"git"}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(listRes.Text, "git_inspect") {
		t.Fatalf("expected git_inspect in tool_search results, got:\n%s", listRes.Text)
	}

	// Describe schema
	descRes, err := runToolSearch(context.Background(), reg, deferred, `{"name":"list_dir"}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(descRes.Text, "parameters:") {
		t.Fatalf("expected schema description, got:\n%s", descRes.Text)
	}

	// Direct invocation
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("hi"), 0o644)
	invRes, err := runToolSearch(context.Background(), reg, deferred, `{"name":"list_dir","args":{"path":"`+dir+`"}}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(invRes.Text, "hello.txt") {
		t.Fatalf("expected hello.txt from deferred list_dir call, got:\n%s", invRes.Text)
	}
}

func TestVerifyBeforeDoneGateFeedsFailingTestBackToModel(t *testing.T) {
	dir := t.TempDir()
	builtin.SetWorkspaceRootsForTest(dir, dir)
	t.Cleanup(func() { builtin.SetWorkspaceRootsForTest(".", "") })

	_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/demo\n\ngo 1.22\n"), 0o644)
	srcPath := filepath.Join(dir, "calc.go")
	_ = os.WriteFile(srcPath, []byte("package demo\n\nfunc Add(a, b int) int { return a + b }\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "calc_test.go"), []byte("package demo\n\nimport \"testing\"\nfunc TestAdd(t *testing.T) {\n\tif Add(2, 3) != 5 { t.Fatal(\"bad add\") }\n}\n"), 0o644)

	reg := tools.NewRegistry()
	builtin.Register(reg)

	// Step 1: break Add()
	// Step 2: model tries to finish prematurely without running tests -> gate MUST catch it and feed failure back!
	// Step 3: model fixes Add()
	// Step 4: model finishes -> gate runs verify, PASSES silently -> final answer returned.
	rec := &kvRecordingProvider{
		id: "frontier-mock",
		responses: []provider.CompletionResponse{
			{ToolCalls: []provider.ToolCall{{ID: "e1", Name: "edit_file", Args: `{"path":"` + srcPath + `","old_text":"return a + b","new_text":"return a - b"}`}}},
			{Content: "All done!"},
			{ToolCalls: []provider.ToolCall{{ID: "e2", Name: "edit_file", Args: `{"path":"` + srcPath + `","old_text":"return a - b","new_text":"return a + b"}`}}},
			{Content: "Fixed and verified."},
		},
	}
	providers := provider.NewStaticRegistry("frontier-mock", map[string]provider.Provider{"frontier-mock": rec})
	cfg := &taijicfg.Config{
		Root: dir,
		Agent: taijicfg.AgentConfig{
			MaxSteps:     8,
			ModelProfile: string(taijicfg.ModelProfileFrontierChat),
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
	if len(rec.requests) < 4 {
		t.Fatalf("expected verify gate to bounce premature finish back to model (>=4 requests), got %d", len(rec.requests))
	}
	sawGateMsg := false
	for _, m := range rec.requests[2].Messages {
		if strings.Contains(m.Content, "VERIFY-BEFORE-DONE FAILED") {
			sawGateMsg = true
			break
		}
	}
	if !sawGateMsg {
		t.Fatalf("expected VERIFY-BEFORE-DONE FAILED feedback in request 3")
	}
	if res.Answer != "Fixed and verified." {
		t.Fatalf("unexpected final answer: %q", res.Answer)
	}
}

func TestVerifyGateRecognizesPassingShellTestsAndSkipsNonCode(t *testing.T) {
	if !isShellVerifyCommand(`{"command":"go test ./..."}`) {
		t.Fatal("expected go test ./... to be recognized as shell verify command")
	}
	if !isShellVerifyCommand(`{"command":"npx tsc --noEmit"}`) {
		t.Fatal("expected npx tsc --noEmit to be recognized as shell verify command")
	}
	if isShellVerifyCommand(`{"command":"ls -la"}`) {
		t.Fatal("ls -la must not be treated as verify command")
	}
	if isCodeFilePath("README.md") || isCodeFilePath("config.yaml") {
		t.Fatal("non-code files must not trigger verify gate")
	}

	// Simulate edit followed by passing `go test ./...` via shell; gate must NOT bounce finish.
	dir := t.TempDir()
	t.Chdir(dir)
	builtin.SetWorkspaceRootsForTest(dir, dir)
	t.Cleanup(func() { builtin.SetWorkspaceRootsForTest(".", "") })
	_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/shellgate\n\ngo 1.22\n"), 0o644)
	srcPath := filepath.Join(dir, "m.go")
	_ = os.WriteFile(srcPath, []byte("package shellgate\n\nfunc Ok() bool { return true }\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "m_test.go"), []byte("package shellgate\n\nimport \"testing\"\nfunc TestOk(t *testing.T) { if !Ok() { t.Fatal() } }\n"), 0o644)

	reg := tools.NewRegistry()
	builtin.Register(reg)
	rec := &kvRecordingProvider{
		id: "frontier-mock",
		responses: []provider.CompletionResponse{
			{ToolCalls: []provider.ToolCall{{ID: "e1", Name: "edit_file", Args: `{"path":"m.go","old_text":"return true","new_text":"return true /* ok */"}`}}},
			{ToolCalls: []provider.ToolCall{{ID: "s1", Name: "shell", Args: `{"command":"go test ./..."}`}}},
			{Content: "Verified via shell."},
		},
	}
	providers := provider.NewStaticRegistry("frontier-mock", map[string]provider.Provider{"frontier-mock": rec})
	cfg := &taijicfg.Config{
		Root:  dir,
		Agent: taijicfg.AgentConfig{MaxSteps: 6, ModelProfile: string(taijicfg.ModelProfileFrontierChat)},
	}
	res, err := Run(context.Background(), RunRequest{
		Goal:      "Update m.go and test",
		Providers: providers,
		Tools:     reg,
		Config:    cfg,
		WorkDir:   dir,
	})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if len(rec.requests) != 3 {
		t.Fatalf("expected exactly 3 requests (no redundant verify gate bounce), got %d", len(rec.requests))
	}
	if res.Answer != "Verified via shell." {
		t.Fatalf("unexpected answer: %q", res.Answer)
	}
}
