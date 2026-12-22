package config

import (
	"strings"
	"testing"
)

func TestDefaultSystemPromptFixesRule2AndIsCompact(t *testing.T) {
	prompt := DefaultSystemPrompt()
	if strings.Contains(prompt, "Do not call more tools unless the user asks for something new") {
		t.Fatalf("Rule 2 must not instruct the model to abort multi-step coding loops:\n%s", prompt)
	}
	if strings.Contains(prompt, "Fallback format:") {
		t.Fatalf("default prompt should not waste tokens teaching plain-text [tool call] fallback:\n%s", prompt)
	}
	if !strings.Contains(FallbackToolCallingAppendix(), "[tool call]") {
		t.Fatal("FallbackToolCallingAppendix should still exist for non-native tool callers")
	}
}

func TestModelProfileHarnessFields(t *testing.T) {
	local := ModelProfileForTier(ModelProfileLocal16GB)
	if !local.PruneInPlace {
		t.Fatal("local_16gb should allow in-place pruning for tight local context")
	}
	if local.DeferNonCoreTools {
		t.Fatal("local_16gb should keep its flat core toolset instead of deferred tool_search")
	}
	if local.ReadDefaultLines != 200 {
		t.Fatalf("local_16gb ReadDefaultLines=%d, want 200", local.ReadDefaultLines)
	}
	if !local.VerifyBeforeDone {
		t.Fatal("local_16gb should enable VerifyBeforeDone")
	}
	if !local.StrictToolSchemas {
		t.Fatal("local_16gb should enable StrictToolSchemas")
	}

	for _, tier := range []ModelProfileTier{ModelProfileFrontierChat, ModelProfileFrontierReasoning} {
		p := ModelProfileForTier(tier)
		if p.PruneInPlace {
			t.Fatalf("%s must NOT prune in-place during normal turns (breaks cloud prefix cache)", tier)
		}
		if !p.DeferNonCoreTools {
			t.Fatalf("%s should defer non-core tools behind tool_search", tier)
		}
		if p.ReadDefaultLines != 2000 {
			t.Fatalf("%s ReadDefaultLines=%d, want 2000", tier, p.ReadDefaultLines)
		}
		if p.ReadMaxBytes != 50*1024 {
			t.Fatalf("%s ReadMaxBytes=%d, want %d", tier, p.ReadMaxBytes, 50*1024)
		}
		if !p.VerifyBeforeDone {
			t.Fatalf("%s should enable VerifyBeforeDone", tier)
		}
		if !p.StrictToolSchemas {
			t.Fatalf("%s should enable StrictToolSchemas", tier)
		}
	}
}

func TestCodingPromptWithModelIsLeanUnderBudget(t *testing.T) {
	for _, tier := range []ModelProfileTier{ModelProfileLocal16GB, ModelProfileFrontierChat, ModelProfileFrontierReasoning} {
		p := ModelProfileForTier(tier)
		if tokens := (len([]rune(p.SystemPrompt)) + 3) / 4; tokens > 500 {
			t.Fatalf("%s SystemPrompt too large: %d approx tokens (want <= 500)", tier, tokens)
		}
	}
}
