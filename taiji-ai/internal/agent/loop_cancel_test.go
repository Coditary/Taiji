package agent

import (
	"context"
	"errors"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/tools"
)

type cancelThenResultTool struct {
	name   string
	cancel context.CancelFunc
	text   string
	err    error
}

func (t cancelThenResultTool) Name() string        { return t.name }
func (t cancelThenResultTool) Description() string { return "test tool" }
func (t cancelThenResultTool) Parameters() map[string]any {
	return map[string]any{"type": "object"}
}
func (t cancelThenResultTool) Run(context.Context, map[string]any) (string, error) {
	if t.cancel != nil {
		t.cancel()
	}
	return t.text, t.err
}

type toolErrorTool struct{ name string }

func (t toolErrorTool) Name() string        { return t.name }
func (t toolErrorTool) Description() string { return "test tool" }
func (t toolErrorTool) Parameters() map[string]any {
	return map[string]any{"type": "object"}
}
func (t toolErrorTool) Run(context.Context, map[string]any) (string, error) {
	return "", errors.New("tool failed")
}

func TestRunStopsWhenCancelledDuringTool(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	reg := tools.NewRegistry()
	reg.Register(cancelThenResultTool{name: "wait_cancel", cancel: cancel, err: context.Canceled})
	seq := &sequenceProvider{
		id: "seq",
		responses: []provider.CompletionResponse{
			{Content: `[tool call] wait_cancel {}`},
			{Content: "second turn"},
		},
	}
	providers := provider.NewStaticRegistry("seq", map[string]provider.Provider{"seq": seq})

	_, err := Run(ctx, RunRequest{
		Goal:      "keep going",
		Providers: providers,
		Tools:     reg,
		Config:    &taijicfg.Config{},
		SubRun:    SubRunConfig{SkipTurnRouter: true, SkipMemoryPasses: true},
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v, want context.Canceled", err)
	}
	if seq.calls != 1 {
		t.Fatalf("provider calls=%d, want 1", seq.calls)
	}
}

func TestRunStopsWhenCancelledAfterASuccessfulTool(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	reg := tools.NewRegistry()
	reg.Register(cancelThenResultTool{name: "stop_ok", cancel: cancel, text: "noted"})
	seq := &sequenceProvider{
		id: "seq",
		responses: []provider.CompletionResponse{
			{Content: `[tool call] stop_ok {}`},
			{Content: "second turn"},
		},
	}
	providers := provider.NewStaticRegistry("seq", map[string]provider.Provider{"seq": seq})

	_, err := Run(ctx, RunRequest{
		Goal:      "stop after the tool",
		Providers: providers,
		Tools:     reg,
		Config:    &taijicfg.Config{},
		SubRun:    SubRunConfig{SkipTurnRouter: true, SkipMemoryPasses: true},
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v, want context.Canceled", err)
	}
	if seq.calls != 1 {
		t.Fatalf("provider calls=%d, want 1", seq.calls)
	}
}

func TestRunContinuesAfterToolErrorWhenNotCancelled(t *testing.T) {
	reg := tools.NewRegistry()
	reg.Register(toolErrorTool{name: "boom"})
	seq := &sequenceProvider{
		id: "seq",
		responses: []provider.CompletionResponse{
			{Content: `[tool call] boom {}`},
			{Content: "second turn"},
		},
	}
	providers := provider.NewStaticRegistry("seq", map[string]provider.Provider{"seq": seq})

	result, err := Run(context.Background(), RunRequest{
		Goal:      "recover",
		Providers: providers,
		Tools:     reg,
		Config:    &taijicfg.Config{},
		SubRun:    SubRunConfig{SkipTurnRouter: true, SkipMemoryPasses: true},
	})
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if result == nil || result.Answer != "second turn" {
		t.Fatalf("result=%+v", result)
	}
	if seq.calls != 2 {
		t.Fatalf("provider calls=%d, want 2", seq.calls)
	}
}
