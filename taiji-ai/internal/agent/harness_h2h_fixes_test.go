package agent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/events"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/tools"
	"github.com/coditary/taiji/internal/tools/builtin"
)

func TestDeferredBatchEditAvailableViaToolSearch(t *testing.T) {
	reg := tools.NewRegistry()
	builtin.Register(reg)

	core, deferred := applyDeferredToolSurfaceWithRegistry(toProviderTools(reg.Definitions()), reg, false)
	for _, d := range core {
		if d.Name == "batch_edit" {
			t.Fatal("batch_edit must NOT appear in core Turn-0 tools")
		}
	}
	res, err := runToolSearch(context.Background(), reg, deferred, `{"query":"batch_edit"}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Text, "batch_edit") {
		t.Fatalf("expected batch_edit in tool_search results, got:\n%s", res.Text)
	}

	dir := t.TempDir()
	builtin.SetWorkspaceRootsForTest(dir, dir)
	t.Cleanup(func() { builtin.SetWorkspaceRootsForTest(".", "") })
	f1 := filepath.Join(dir, "a.txt")
	_ = os.WriteFile(f1, []byte("old\n"), 0o644)
	inv, err := runToolSearch(context.Background(), reg, deferred, `{"name":"batch_edit","args_json":"{\"files\":[{\"path\":\"`+f1+`\",\"edits\":[{\"old_text\":\"old\",\"new_text\":\"new\"}]}]}"}`)
	if err != nil {
		t.Fatalf("deferred batch_edit invocation failed: %v", err)
	}
	if !strings.Contains(inv.Text, "batch_edit applied to 1") {
		t.Fatalf("unexpected batch_edit output: %q", inv.Text)
	}
}

func TestReasoningOnlyStopTriggersContinuationNudge(t *testing.T) {
	dir := t.TempDir()
	reg := tools.NewRegistry()
	builtin.Register(reg)

	rec := &kvRecordingProvider{
		id: "frontier-mock",
		responses: []provider.CompletionResponse{
			{
				Content:        "",
				ThinkingBlocks: []provider.ThinkingBlock{{Index: 0, Text: "The test failed. Now I will apply the fix.", Source: "reasoning"}},
				FinishReason:   "stop",
			},
			{
				Content:      "Done fixing.",
				FinishReason: "stop",
			},
		},
	}
	providers := provider.NewStaticRegistry("frontier-mock", map[string]provider.Provider{"frontier-mock": rec})
	cfg := &taijicfg.Config{
		Root:  dir,
		Agent: taijicfg.AgentConfig{MaxSteps: 6, ModelProfile: string(taijicfg.ModelProfileFrontierChat)},
	}

	res, err := Run(context.Background(), RunRequest{
		Goal:      "Fix bug",
		Providers: providers,
		Tools:     reg,
		Config:    cfg,
		WorkDir:   dir,
	})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if len(rec.requests) != 2 {
		t.Fatalf("expected reasoning-only stop to trigger continuation nudge (2 requests), got %d", len(rec.requests))
	}
	sawNudge := false
	for _, m := range rec.requests[1].Messages {
		if strings.Contains(m.Content, "Proceed with the next tool call or final answer") {
			sawNudge = true
			break
		}
	}
	if !sawNudge {
		t.Fatalf("expected continuation nudge message in retry request")
	}
	if res.Answer != "Done fixing." {
		t.Fatalf("unexpected final answer: %q", res.Answer)
	}
}

func TestCodingProfileSkipsAutoCodePrefetch(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "cache.ts"), []byte("export const TTL = 1;\n"), 0o644)
	reg := tools.NewRegistry()
	builtin.Register(reg)

	rec := &kvRecordingProvider{
		id:        "frontier-mock",
		responses: []provider.CompletionResponse{{Content: "ok"}},
	}
	providers := provider.NewStaticRegistry("frontier-mock", map[string]provider.Provider{"frontier-mock": rec})
	cfg := &taijicfg.Config{
		Root:  dir,
		Agent: taijicfg.AgentConfig{MaxSteps: 4, ModelProfile: string(taijicfg.ModelProfileFrontierChat)},
	}

	var prefetches int
	_, err := Run(context.Background(), RunRequest{
		Goal:      "Fix TTL LRU bug in `src/cache.ts` and `src/entry.ts`",
		Providers: providers,
		Tools:     reg,
		Config:    cfg,
		WorkDir:   dir,
		EventHandler: func(ev events.Event) {
			if ev.Type == events.TypeToolCall && ev.Text == "prefetch" {
				prefetches++
			}
		},
	})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if prefetches != 0 {
		t.Fatalf("expected 0 auto code prefetches on coding profile, got %d", prefetches)
	}
}

type failingOnStep2Provider struct {
	step int
}

func (f *failingOnStep2Provider) ID() string   { return "fail-mock" }
func (f *failingOnStep2Provider) Type() string { return "mock" }
func (f *failingOnStep2Provider) Complete(_ context.Context, _ provider.CompletionRequest) (*provider.CompletionResponse, error) {
	f.step++
	if f.step == 1 {
		return &provider.CompletionResponse{
			ToolCalls: []provider.ToolCall{{ID: "t1", Name: "glob_search", Args: `{"pattern":"*.go"}`}},
			Usage:     provider.Usage{InputTokens: 100, CachedInputTokens: 40, OutputTokens: 25},
		}, nil
	}
	return nil, errors.New("context deadline exceeded")
}

func TestRunPreservesPartialMetricsOnError(t *testing.T) {
	dir := t.TempDir()
	reg := tools.NewRegistry()
	builtin.Register(reg)

	prov := &failingOnStep2Provider{}
	providers := provider.NewStaticRegistry("fail-mock", map[string]provider.Provider{"fail-mock": prov})
	cfg := &taijicfg.Config{
		Root:  dir,
		Agent: taijicfg.AgentConfig{MaxSteps: 5, ModelProfile: string(taijicfg.ModelProfileFrontierChat)},
	}

	res, err := Run(context.Background(), RunRequest{
		Goal:      "Do something",
		Providers: providers,
		Tools:     reg,
		Config:    cfg,
		WorkDir:   dir,
	})
	if err == nil {
		t.Fatal("expected error from step 2")
	}
	if res == nil {
		t.Fatal("expected non-nil RunResult carrying partial metrics on error")
	}
	if res.Metrics.Turns != 1 {
		t.Fatalf("expected 1 recorded turn before failure, got %d", res.Metrics.Turns)
	}
	if res.Metrics.OutputTokens != 25 || res.Metrics.CachedInputTokens != 40 {
		t.Fatalf("expected partial token usage preserved, got %+v", res.Metrics)
	}
}
