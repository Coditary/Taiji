package agent

import (
	"context"
	"strings"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/tools"
)

func TestRunUsesSystemPromptSectionsOverride(t *testing.T) {
	root := t.TempDir()
	var capturedSystem string
	seq := &sequenceProvider{
		id: "seq",
		responses: []provider.CompletionResponse{
			{Content: "done"},
		},
	}
	wrapped := &capturingProvider{
		id: "seq",
		complete: func(ctx context.Context, req provider.CompletionRequest) (*provider.CompletionResponse, error) {
			for _, m := range req.Messages {
				if m.Role == provider.RoleSystem {
					capturedSystem = m.Content
				}
			}
			return seq.Complete(ctx, req)
		},
	}

	providers := provider.NewStaticRegistry("seq", map[string]provider.Provider{"seq": wrapped})
	cfg := &taijicfg.Config{Root: root}

	custom := taijicfg.DefaultSystemPromptSections().WithToolCalling("## Tool calling\nUSE_CUSTOM_TOOL_CALLING_MARKER")
	_, err := Run(context.Background(), RunRequest{
		Goal:                 "say done",
		Providers:            providers,
		Tools:                tools.NewRegistry(),
		Config:               cfg,
		WorkDir:              root,
		SystemPromptSections: &custom,
		SubRun:               SubRunConfig{SkipTurnRouter: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(capturedSystem, "USE_CUSTOM_TOOL_CALLING_MARKER") {
		t.Fatalf("system prompt missing overridden ToolCalling section:\n%s", truncate(capturedSystem, 600))
	}
	if strings.Contains(capturedSystem, "Fallback format:") {
		t.Fatalf("original ToolCalling section leaked into system prompt:\n%s", truncate(capturedSystem, 600))
	}
	if !strings.Contains(capturedSystem, "## Rules\n") || !strings.Contains(capturedSystem, "## Tools\n") {
		t.Fatalf("non-overridden base sections should remain in system prompt:\n%s", truncate(capturedSystem, 600))
	}
}
