package agent

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/tools"
	"github.com/coditary/taiji/internal/tools/builtin"
)

func TestRunMetricsTracksTurnsCacheTTFTAndEditMatchFailureRate(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	builtin.SetWorkspaceRootsForTest(dir, dir)
	t.Cleanup(func() { builtin.SetWorkspaceRootsForTest(".", "") })
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/telem\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package telem\n\nfunc X() int { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	reg := tools.NewRegistry()
	builtin.Register(reg)

	rec := &kvRecordingProvider{
		id: "rec",
		responses: []provider.CompletionResponse{
			{
				ToolCalls: []provider.ToolCall{{ID: "e1", Name: "edit_file", Args: `{"path":"a.go","old_text":"return 999","new_text":"return 2"}`}},
				Usage:     provider.Usage{InputTokens: 1000, CachedInputTokens: 500, OutputTokens: 50, TTFTMs: 120},
			},
			{
				ToolCalls: []provider.ToolCall{{ID: "e2", Name: "edit_file", Args: `{"path":"a.go","old_text":"return 1","new_text":"return 2"}`}},
				Usage:     provider.Usage{InputTokens: 1000, CachedInputTokens: 800, OutputTokens: 50, TTFTMs: 80},
			},
			{
				Content: "Done.",
				Usage:   provider.Usage{InputTokens: 1000, CachedInputTokens: 800, OutputTokens: 20, TTFTMs: 100},
			},
		},
	}
	providers := provider.NewStaticRegistry("rec", map[string]provider.Provider{"rec": rec})
	cfg := &taijicfg.Config{
		Root: dir,
		Agent: taijicfg.AgentConfig{
			MaxSteps:     6,
			ModelProfile: string(taijicfg.ModelProfileFrontierChat),
		},
	}
	res, err := Run(context.Background(), RunRequest{
		Goal:      "Update X in a.go",
		Providers: providers,
		Tools:     reg,
		Config:    cfg,
		WorkDir:   dir,
	})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	m := res.Metrics
	if m.Turns != 3 {
		t.Fatalf("Turns = %d, want 3", m.Turns)
	}
	if m.InputTokens != 3000 {
		t.Fatalf("InputTokens = %d, want 3000", m.InputTokens)
	}
	if m.CachedInputTokens != 2100 {
		t.Fatalf("CachedInputTokens = %d, want 2100", m.CachedInputTokens)
	}
	if m.UncachedInputTokens != 900 {
		t.Fatalf("UncachedInputTokens = %d, want 900", m.UncachedInputTokens)
	}
	if math.Abs(m.PromptCacheHitRate-0.70) > 0.001 {
		t.Fatalf("PromptCacheHitRate = %.4f, want 0.70", m.PromptCacheHitRate)
	}
	if m.AvgTTFTMs != 100 || m.MaxTTFTMs != 120 {
		t.Fatalf("TTFT avg=%d max=%d, want avg=100 max=120", m.AvgTTFTMs, m.MaxTTFTMs)
	}
	if m.EditAttempts != 2 || m.EditMatchFailures != 1 {
		t.Fatalf("EditAttempts=%d EditMatchFailures=%d, want 2 and 1", m.EditAttempts, m.EditMatchFailures)
	}
	if math.Abs(m.EditMatchFailureRate-0.5) > 0.001 {
		t.Fatalf("EditMatchFailureRate = %.4f, want 0.5", m.EditMatchFailureRate)
	}
}
