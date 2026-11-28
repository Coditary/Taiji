package modelref

import "testing"

func TestDisplay(t *testing.T) {
	if got := Display("ollama/gemma4_26b-128k-nothink.gguf"); got != "gemma4_26b-128k-nothink" {
		t.Fatalf("Display: %q", got)
	}
	if got := Display("claude-sonnet-4"); got != "claude-sonnet-4" {
		t.Fatalf("Display cloud: %q", got)
	}
}

func TestExpand(t *testing.T) {
	candidates := []string{"ollama/gemma4_26b-128k-nothink.gguf"}
	if got := Expand("gemma4_26b-128k-nothink", candidates); got != candidates[0] {
		t.Fatalf("Expand: %q", got)
	}
	if got := Expand("ollama/gemma4_26b-128k-nothink.gguf", candidates); got != candidates[0] {
		t.Fatalf("Expand canonical: %q", got)
	}
}

func TestExpandPrefersOllamaFileOverBareDisplayName(t *testing.T) {
	// The session stores the picker label, and that label is also passed in as a candidate.
	// The driver only resolves the storage ref.
	candidates := []string{
		"gemma4_26b-128k",
		"ollama/gemma4_26b-128k.gguf",
		"ollama/qwen3.8_27b.gguf",
	}
	if got := Expand("gemma4_26b-128k", candidates); got != "ollama/gemma4_26b-128k.gguf" {
		t.Fatalf("Expand: got %q want ollama storage ref", got)
	}
	if got := Expand("cerebras-llama-4-maverick", []string{
		"cerebras-llama-4-maverick",
		"ollama/gemma4_26b-128k.gguf",
	}); got != "cerebras-llama-4-maverick" {
		t.Fatalf("Expand cloud: got %q", got)
	}
}

func TestExpandShortLlamaNameNotInConfiguredCandidates(t *testing.T) {
	// Picker can list manifest models while config still points at another default.
	candidates := []string{"ollama/gemma4_26b-128k-nothink.gguf"}
	want := "ollama/gemma4_e2b.gguf"
	if got := Expand("gemma4_e2b", candidates); got != want {
		t.Fatalf("Expand: got %q want %q", got, want)
	}
}
