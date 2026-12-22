package config

import (
	"strings"
	"testing"
)

func TestModelProfileForTierProperties(t *testing.T) {
	local := ModelProfileForTier(ModelProfileLocal16GB)
	if local.Tier != ModelProfileLocal16GB {
		t.Fatalf("tier=%q", local.Tier)
	}
	if local.ParallelToolCalls || !local.SingleToolPerTurn {
		t.Fatalf("local_16gb must enforce single-tool-per-turn: %+v", local)
	}
	if local.Toolset != ToolsetCore || !local.FlattenToolSchemas {
		t.Fatalf("local_16gb must use core flat toolset: %+v", local)
	}
	if local.CompactionTokens < 12000 || local.CompactionTokens > 24000 {
		t.Fatalf("local_16gb compaction budget out of 12k-24k range: %d", local.CompactionTokens)
	}
	if local.StuckLoopThreshold != 2 || !local.AbortOnStuckLoop {
		t.Fatalf("local_16gb must have aggressive loop guard: %+v", local)
	}
	if !local.StaticSystemPrefix {
		t.Fatalf("local_16gb must keep static system prefix")
	}

	chat := ModelProfileForTier(ModelProfileFrontierChat)
	if !chat.ParallelToolCalls || chat.SingleToolPerTurn {
		t.Fatalf("frontier_chat must allow parallel tool calls: %+v", chat)
	}
	if chat.CompactionTokens < 80000 {
		t.Fatalf("frontier_chat compaction budget too low: %d", chat.CompactionTokens)
	}
	if chat.ForceToolChoiceStep1 {
		t.Fatalf("frontier_chat should have loose autonomy")
	}
	if len(chat.SystemPrompt) >= len(DefaultSystemPrompt()) {
		t.Fatalf("frontier_chat prompt should be minimalist (len=%d vs default=%d)", len(chat.SystemPrompt), len(DefaultSystemPrompt()))
	}

	reason := ModelProfileForTier(ModelProfileFrontierReasoning)
	if !reason.ParallelToolCalls || reason.SingleToolPerTurn {
		t.Fatalf("frontier_reasoning must allow parallel tool calls: %+v", reason)
	}
	if reason.CompactionTokens < 80000 {
		t.Fatalf("frontier_reasoning compaction budget too low: %d", reason.CompactionTokens)
	}
	if !strings.Contains(strings.ToLower(reason.SystemPrompt), "verif") {
		t.Fatalf("frontier_reasoning prompt should emphasize verification/success criteria: %q", reason.SystemPrompt)
	}
}

func TestResolveModelProfileAutoDetection(t *testing.T) {
	cases := []struct {
		name          string
		hint          string
		providerType  string
		model         string
		baseURL       string
		contextWindow int
		want          ModelProfileTier
	}{
		{"explicit local", "local_16gb", "openai", "gpt-4o", "", 128000, ModelProfileLocal16GB},
		{"explicit frontier_chat", "frontier_chat", "wuji", "qwen2.5-14b", "", 16384, ModelProfileFrontierChat},
		{"explicit frontier_reasoning", "frontier_reasoning", "openai", "gpt-4o", "", 128000, ModelProfileFrontierReasoning},
		{"auto o3 reasoning", "auto", "openai", "o3-mini", "https://api.openai.com/v1", 128000, ModelProfileFrontierReasoning},
		{"auto claude sonnet 4", "auto", "anthropic", "claude-sonnet-4-20250514", "", 200000, ModelProfileFrontierReasoning},
		{"auto deepseek r1", "auto", "openai", "deepseek-reasoner", "", 64000, ModelProfileFrontierReasoning},
		{"auto gpt-4o chat", "auto", "openai", "gpt-4o", "https://api.openai.com/v1", 128000, ModelProfileFrontierChat},
		{"auto claude 3.5 chat", "auto", "anthropic", "claude-3-5-sonnet-20241022", "", 200000, ModelProfileFrontierChat},
		{"auto local wuji 14b", "auto", "wuji", "qwen2.5-coder-14b-q4", "", 16384, ModelProfileLocal16GB},
		{"auto localhost vllm", "auto", "openai", "qwen3-8b", "http://127.0.0.1:8000/v1", 32768, ModelProfileLocal16GB},
		{"auto small context window", "auto", "openai", "custom-model", "", 16384, ModelProfileLocal16GB},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ResolveModelProfile(tc.hint, tc.providerType, tc.model, tc.baseURL, tc.contextWindow)
			if got.Tier != tc.want {
				t.Fatalf("got tier=%q want=%q", got.Tier, tc.want)
			}
		})
	}
}

func TestResolveModelProfileWithWujiDriver(t *testing.T) {
	if got := ResolveModelProfileWithDriver("auto", "wuji", "anthropic", "claude-opus-4-6", "", 200000); got.Tier != ModelProfileFrontierReasoning {
		t.Fatalf("wuji+anthropic claude-opus-4-6 = %q, want frontier_reasoning", got.Tier)
	}
	if got := ResolveModelProfileWithDriver("auto", "wuji", "openai", "gpt-5.4", "", 128000); got.Tier != ModelProfileFrontierChat {
		t.Fatalf("wuji+openai gpt-5.4 = %q, want frontier_chat", got.Tier)
	}
	if got := ResolveModelProfileWithDriver("auto", "wuji", "llama", "ollama/gemma4_26b-128k-nothink.gguf", "", 131072); got.Tier != ModelProfileLocal16GB {
		t.Fatalf("wuji+llama gemma4 = %q, want local_16gb", got.Tier)
	}
	if got := ResolveModelProfileWithDriver("auto", "wuji", "colibri", "qwen38-flash-next-iq3", "", 65536); got.Tier != ModelProfileLocal16GB {
		t.Fatalf("wuji+colibri qwen38-flash-next-iq3 = %q, want local_16gb", got.Tier)
	}
	if got := ResolveModelProfileWithDriver("auto", "openai", "", "qwen38-flash-next-iq3", "", 65536); got.Tier != ModelProfileLocal16GB {
		t.Fatalf("iq3 quantized model = %q, want local_16gb", got.Tier)
	}
}
