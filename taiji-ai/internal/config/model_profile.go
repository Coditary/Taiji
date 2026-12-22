package config

import (
	"regexp"
	"strings"
)

// ModelProfileTier selects the cognitive harness behavior for a model class.
type ModelProfileTier string

const (
	ModelProfileAuto              ModelProfileTier = "auto"
	ModelProfileLocal16GB         ModelProfileTier = "local_16gb"
	ModelProfileFrontierChat      ModelProfileTier = "frontier_chat"
	ModelProfileFrontierReasoning ModelProfileTier = "frontier_reasoning"
)

// Toolset names control which tools are exposed to a model profile.
const (
	ToolsetCore     = "core"
	ToolsetStandard = "standard"
	ToolsetFull     = "full"
)

// ModelProfile decouples model-tier cognitive settings from the deterministic agent engine.
type ModelProfile struct {
	Tier                 ModelProfileTier
	SystemPrompt         string
	ParallelToolCalls    bool
	SingleToolPerTurn    bool
	Toolset              string
	FlattenToolSchemas   bool
	MaxSchemaRetries     int
	ContextCeilingTokens int
	CompactionTokens     int
	StuckLoopThreshold   int
	AbortOnStuckLoop     bool
	ThrashingThreshold   int
	ForceToolChoiceStep1 bool
	EnableToolProseNudge bool
	StaticSystemPrefix   bool
	AutoVerifyAfterEdit  bool
	VerifyBeforeDone     bool
	PruneInPlace         bool
	DeferNonCoreTools    bool
	StrictToolSchemas    bool
	ReadDefaultLines     int
	ReadMaxBytes         int
	PruneStepAge         int
	PruneSizeThreshold   int
	PruneHeadTailLines   int
}

// ParseModelProfileTier normalizes a tier name. Empty or unknown returns "".
func ParseModelProfileTier(raw string) ModelProfileTier {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "auto":
		return ModelProfileAuto
	case "local_16gb", "local-16gb", "local16gb", "local":
		return ModelProfileLocal16GB
	case "frontier_chat", "frontier-chat", "chat":
		return ModelProfileFrontierChat
	case "frontier_reasoning", "frontier-reasoning", "reasoning":
		return ModelProfileFrontierReasoning
	default:
		return ""
	}
}

// ModelProfileForTier returns the canonical cognitive harness for a concrete tier.
func ModelProfileForTier(tier ModelProfileTier) ModelProfile {
	switch tier {
	case ModelProfileLocal16GB:
		return ModelProfile{
			Tier:                 ModelProfileLocal16GB,
			SystemPrompt:         Local16GBSystemPrompt(),
			ParallelToolCalls:    false,
			SingleToolPerTurn:    true,
			Toolset:              ToolsetCore,
			FlattenToolSchemas:   true,
			MaxSchemaRetries:     2,
			ContextCeilingTokens: 24_000,
			CompactionTokens:     16_000,
			StuckLoopThreshold:   2,
			AbortOnStuckLoop:     true,
			ThrashingThreshold:   2,
			ForceToolChoiceStep1: true,
			EnableToolProseNudge: true,
			StaticSystemPrefix:   true,
			AutoVerifyAfterEdit:  true,
			VerifyBeforeDone:     true,
			PruneInPlace:         true,
			DeferNonCoreTools:    false,
			StrictToolSchemas:    true,
			ReadDefaultLines:     200,
			ReadMaxBytes:         24 * 1024,
			PruneStepAge:         6,
			PruneSizeThreshold:   6000,
			PruneHeadTailLines:   25,
		}
	case ModelProfileFrontierReasoning:
		return ModelProfile{
			Tier:                 ModelProfileFrontierReasoning,
			SystemPrompt:         FrontierReasoningSystemPrompt(),
			ParallelToolCalls:    true,
			SingleToolPerTurn:    false,
			Toolset:              ToolsetFull,
			FlattenToolSchemas:   false,
			MaxSchemaRetries:     1,
			ContextCeilingTokens: 200_000,
			CompactionTokens:     110_000,
			StuckLoopThreshold:   3,
			AbortOnStuckLoop:     false,
			ThrashingThreshold:   3,
			ForceToolChoiceStep1: false,
			EnableToolProseNudge: false,
			StaticSystemPrefix:   true,
			AutoVerifyAfterEdit:  false,
			VerifyBeforeDone:     true,
			PruneInPlace:         false,
			DeferNonCoreTools:    true,
			StrictToolSchemas:    true,
			ReadDefaultLines:     2000,
			ReadMaxBytes:         50 * 1024,
			PruneStepAge:         4,
			PruneSizeThreshold:   4000,
			PruneHeadTailLines:   15,
		}
	default:
		return ModelProfile{
			Tier:                 ModelProfileFrontierChat,
			SystemPrompt:         FrontierChatSystemPrompt(),
			ParallelToolCalls:    true,
			SingleToolPerTurn:    false,
			Toolset:              ToolsetFull,
			FlattenToolSchemas:   false,
			MaxSchemaRetries:     1,
			ContextCeilingTokens: 128_000,
			CompactionTokens:     100_000,
			StuckLoopThreshold:   3,
			AbortOnStuckLoop:     false,
			ThrashingThreshold:   3,
			ForceToolChoiceStep1: false,
			EnableToolProseNudge: false,
			StaticSystemPrefix:   true,
			AutoVerifyAfterEdit:  false,
			VerifyBeforeDone:     true,
			PruneInPlace:         false,
			DeferNonCoreTools:    true,
			StrictToolSchemas:    true,
			ReadDefaultLines:     2000,
			ReadMaxBytes:         50 * 1024,
			PruneStepAge:         4,
			PruneSizeThreshold:   4000,
			PruneHeadTailLines:   15,
		}
	}
}

// ResolveModelProfile selects a ModelProfile from an explicit tier hint or auto-detects
// from provider type, model name, endpoint URL, and context window.
func ResolveModelProfile(tierHint, providerType, model, baseURL string, contextWindow int) ModelProfile {
	return ResolveModelProfileWithDriver(tierHint, providerType, "", model, baseURL, contextWindow)
}

// ResolveModelProfileWithDriver additionally considers the provider's driver (important for
// gateway providers like Wuji that proxy both local llama/ollama drivers and cloud frontier APIs).
func ResolveModelProfileWithDriver(tierHint, providerType, driver, model, baseURL string, contextWindow int) ModelProfile {
	tier := ParseModelProfileTier(tierHint)
	if tier != "" && tier != ModelProfileAuto {
		return ModelProfileForTier(tier)
	}
	return ModelProfileForTier(inferModelProfileTier(providerType, driver, model, baseURL, contextWindow))
}

var smallModelParamRegex = regexp.MustCompile(`(^|[-_/:.])(e?[1234]|1\.5|7|8|9|12|14|16|20|24|26|27|30|31|32)b($|[-_/:.])`)

func isLocalDriver(driver string) bool {
	switch strings.ToLower(strings.TrimSpace(driver)) {
	case "llama", "llamacpp", "llama.cpp", "ollama", "lmstudio", "vllm", "mlx", "local", "colibri":
		return true
	default:
		return false
	}
}

func inferModelProfileTier(providerType, driver, model, baseURL string, contextWindow int) ModelProfileTier {
	m := strings.ToLower(strings.TrimSpace(model))
	pt := strings.ToLower(strings.TrimSpace(providerType))
	drv := strings.ToLower(strings.TrimSpace(driver))
	url := strings.ToLower(strings.TrimSpace(baseURL))

	// Check local/16GB signals first when clearly running locally or small quantized weights.
	isLocalEndpoint := strings.Contains(url, "localhost") ||
		strings.Contains(url, "127.0.0.1") ||
		strings.Contains(url, "0.0.0.0") ||
		strings.Contains(url, "[::1]")
	isLocalProvider := pt == "ollama" || pt == "llamacpp" || pt == "llama.cpp" || pt == "vllm" ||
		isLocalDriver(drv) ||
		(pt == "wuji" && drv == "")
	isSmallQuant := strings.Contains(m, "gguf") ||
		strings.Contains(m, "-q4") || strings.Contains(m, "_q4") ||
		strings.Contains(m, "-q5") || strings.Contains(m, "_q5") ||
		strings.Contains(m, "-q6") || strings.Contains(m, "_q6") ||
		strings.Contains(m, "-q8") || strings.Contains(m, "_q8") ||
		strings.Contains(m, "-iq2") || strings.Contains(m, "_iq2") ||
		strings.Contains(m, "-iq3") || strings.Contains(m, "_iq3") ||
		strings.Contains(m, "-iq4") || strings.Contains(m, "_iq4") ||
		smallModelParamRegex.MatchString(m)

	if isLocalProvider || isLocalEndpoint || isSmallQuant {
		return ModelProfileLocal16GB
	}

	// Frontier reasoning models.
	if isFrontierReasoningModel(m) {
		return ModelProfileFrontierReasoning
	}

	// Small explicit context windows (<= 32k) indicate constrained local deployments.
	if contextWindow > 0 && contextWindow <= 32_768 {
		return ModelProfileLocal16GB
	}

	return ModelProfileFrontierChat
}

func isFrontierReasoningModel(m string) bool {
	if m == "" {
		return false
	}
	markers := []string{
		"o1", "o3", "o4",
		"deepseek-reasoner", "deepseek-r1",
		"qwq",
		"claude-3-7", "claude-3.7",
		"claude-sonnet-4", "claude-opus-4", "claude-4",
		"gemini-2.5-pro", "gemini-3", "gemini-4",
		"-thinking", ":thinking",
	}
	for _, marker := range markers {
		if strings.Contains(m, marker) {
			return true
		}
	}
	return false
}

// Local16GBSystemPrompt provides strict, step-by-step formatting rules tailored for 16GB local models.
func Local16GBSystemPrompt() string {
	return `You are a precise coding agent. Follow these rules strictly:

1. Call EXACTLY ONE tool per turn. Wait for its result before calling another tool.
2. Always pass valid flat JSON matching the tool schema. Never invent fields.
3. Follow this loop:
   - Locate files first with glob_search or grep if filenames are not already known.
   - Read small files (<200 lines) in one read_file call without start_line/end_line; only slice large files. Never re-read a file you already have in context unless it changed.
   - Apply changes cleanly: use edit_file with a short verbatim old_text + new_text (<=10 lines) for targeted edits; use write_file (complete file content) when implementing a stub/small file (<120 lines), creating a new file, or if edit_file fails twice.
   - On multi-file tasks, fix compile/vet errors immediately, then finish editing all required files before worrying about test failures in unedited files.
   - Verify with verify (or shell if specific flags like -race are requested) before giving a final answer.
4. If an edit or command fails, read the exact error line and surrounding lines carefully; never repeat the exact same failing call.
5. Once all required checks pass, stop calling tools and give a concise summary of what changed.`
}

// FrontierChatSystemPrompt is minimalist and lets capable chat models leverage parallel tool calls natively.
func FrontierChatSystemPrompt() string {
	return `You are a fast, autonomous coding agent with filesystem, search, edit, shell, and verification tools.

- Inspect the codebase with search/read tools before editing; batch independent read-only tool calls in parallel.
- Make minimal, targeted edits with edit_file and verify changes with tests/linters before concluding.
- Keep final answers concise and grounded in observed tool output.`
}

// FrontierReasoningSystemPrompt focuses on high-level goals and verifiable success criteria without micro-rules.
func FrontierReasoningSystemPrompt() string {
	return `You are a software engineering agent. Focus on solving the user's goal cleanly and verifying correctness.

Success criteria:
- Ground every change in actual code read from the workspace.
- Keep diffs minimal and idiomatic to the repository.
- Run relevant verification (build, lint, and targeted tests) and confirm they pass before reporting completion.`
}
