package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/tools"
	"github.com/coditary/taiji/internal/tools/builtin"
)

func TestCodingProfileOmitsMultiPersonaAndIncludesModelIdentity(t *testing.T) {
	dir := t.TempDir()
	reg := tools.NewRegistry()
	builtin.Register(reg)

	rec := &kvRecordingProvider{
		id: "frontier-mock",
		responses: []provider.CompletionResponse{
			{Content: "Ready."},
		},
	}
	providers := provider.NewStaticRegistry("frontier-mock", map[string]provider.Provider{"frontier-mock": rec})
	cfg := &taijicfg.Config{
		Root: dir,
		Agent: taijicfg.AgentConfig{
			MaxSteps:     4,
			ModelProfile: string(taijicfg.ModelProfileFrontierChat),
		},
	}

	_, err := Run(context.Background(), RunRequest{
		Goal:      "Inspect main.go and fix the bug",
		Model:     "claude-sonnet-4",
		Providers: providers,
		Tools:     reg,
		Config:    cfg,
		WorkDir:   dir,
	})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if len(rec.requests) != 1 {
		t.Fatalf("expected 1 request, got %d", len(rec.requests))
	}
	sys := rec.requests[0].Messages[0].Content
	if strings.Contains(sys, "[[[NAME]]]") || strings.Contains(sys, "Multi-persona") {
		t.Fatalf("coding profile run must NOT inject MultiPersonaPromptAppendix:\n%s", sys)
	}
	if !strings.Contains(sys, "claude-sonnet-4") {
		t.Fatalf("system prompt should identify active model name:\n%s", sys)
	}
	if strings.Contains(sys, "## Turn routing") {
		t.Fatalf("lean coding profile run must NOT inject router appendix:\n%s", sys)
	}
}

func TestFrontierTurn0OverheadUnder2000Tokens(t *testing.T) {
	dir := t.TempDir()
	reg := tools.NewRegistry()
	builtin.Register(reg)

	rec := &kvRecordingProvider{
		id:        "frontier-mock",
		responses: []provider.CompletionResponse{{Content: "ok"}},
	}
	providers := provider.NewStaticRegistry("frontier-mock", map[string]provider.Provider{"frontier-mock": rec})
	cfg := &taijicfg.Config{
		Root: dir,
		Agent: taijicfg.AgentConfig{
			MaxSteps:     4,
			ModelProfile: string(taijicfg.ModelProfileFrontierChat),
		},
	}

	_, err := Run(context.Background(), RunRequest{
		Goal:      "Fix bug",
		Model:     "gpt-5",
		Providers: providers,
		Tools:     reg,
		Config:    cfg,
		WorkDir:   dir,
	})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	req := rec.requests[0]
	sysTokens := estimateTokens(req.Messages[0].Content)
	toolsJSON, _ := json.Marshal(req.Tools)
	toolsTokens := estimateTokens(string(toolsJSON))
	total := sysTokens + toolsTokens
	if total >= 2000 {
		t.Fatalf("Turn-0 coding overhead too high: system=%d + tools=%d = %d tokens (want < 2000)", sysTokens, toolsTokens, total)
	}
	if len(req.Tools) > 8 {
		t.Fatalf("expected compact core tool surface (<=8 tools including lazy loader), got %d: %v", len(req.Tools), toolNamesOf(req.Tools))
	}
}

func TestFrontierProfileDoesNotPruneReadOutputInPlace(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, "sample.txt")
	initial := "line one\nline two\nline three\n"
	if err := os.WriteFile(filePath, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}

	reg := tools.NewRegistry()
	builtin.Register(reg)

	rec := &kvRecordingProvider{
		id: "frontier-mock",
		responses: []provider.CompletionResponse{
			{ToolCalls: []provider.ToolCall{{ID: "r1", Name: "read_file", Args: `{"path":"` + filePath + `"}`}}},
			{ToolCalls: []provider.ToolCall{{ID: "e1", Name: "edit_file", Args: `{"path":"` + filePath + `","old_text":"line two","new_text":"LINE TWO"}`}}},
			{Content: "Updated sample.txt."},
		},
	}
	providers := provider.NewStaticRegistry("frontier-mock", map[string]provider.Provider{"frontier-mock": rec})
	cfg := &taijicfg.Config{
		Root: dir,
		Agent: taijicfg.AgentConfig{
			MaxSteps:     6,
			ModelProfile: string(taijicfg.ModelProfileFrontierChat),
		},
	}

	_, err := Run(context.Background(), RunRequest{
		Goal:      "Update line two in sample.txt",
		Providers: providers,
		Tools:     reg,
		Config:    cfg,
		WorkDir:   dir,
	})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if len(rec.requests) < 3 {
		t.Fatalf("expected 3 requests, got %d", len(rec.requests))
	}
	// On request 3 (after edit), the earlier read_file observation must NOT have been mutated in-place
	// on frontier profiles, because mutating history breaks cloud prompt caching.
	lastReq := rec.requests[2]
	foundOriginal := false
	for _, m := range lastReq.Messages {
		if m.Role == provider.RoleTool && m.ToolCallID == "r1" {
			if strings.Contains(m.Content, "Pruned stale read_file") {
				t.Fatalf("frontier profile mutated prior read_file tool output in-place (breaks prompt cache): %q", m.Content)
			}
			if strings.Contains(m.Content, "line one") {
				foundOriginal = true
			}
		}
	}
	if !foundOriginal {
		t.Fatalf("did not find original read_file output in request 3: %+v", lastReq.Messages)
	}
}
