package provider

import (
	"context"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
)

func TestListProviderModelsResolvesTaijiProviderAlias(t *testing.T) {
	root := t.TempDir()
	cfg := &taijicfg.Config{
		Root: root,
		Providers: map[string]taijicfg.ProviderConfig{
			"gemma4": {
				Type:       "wuji",
				ProviderID: "llama",
				Model:      "ollama/gemma4_26b-128k-nothink.gguf",
			},
			"gemma4e2b": {
				Type:       "wuji",
				ProviderID: "llama",
				Model:      "ollama/gemma4_e2b.gguf",
			},
		},
	}
	models, err := ListProviderModels(context.Background(), cfg, "gemma4")
	if err != nil {
		t.Fatalf("ListProviderModels: %v", err)
	}
	ids := map[string]bool{}
	for _, m := range models {
		ids[m.ID] = true
	}
	if !ids["ollama/gemma4_26b-128k-nothink.gguf"] {
		t.Fatalf("missing 26b model: %v", models)
	}
	if !ids["ollama/gemma4_e2b.gguf"] {
		t.Fatalf("missing e2b model from sibling provider: %v", models)
	}
}
