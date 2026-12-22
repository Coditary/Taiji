package agent

import (
	"sort"
	"strings"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/session"
)

// coreToolOrder defines the lean 7-tool core surface for constrained 16GB local models.
var coreToolOrder = []string{
	"read_file",
	"edit_file",
	"write_file",
	"grep",
	"glob_search",
	"shell",
	"verify",
}

// resolveRunProfile selects the active cognitive ModelProfile for this run.
// Returns (profile, true) when an explicit profile is configured or auto-resolved for a
// real local/frontier provider; returns (defaultFrontier, false) for unconfigured test mocks.
func resolveRunProfile(req RunRequest, p provider.Provider, providerID string, agentRT session.AgentRuntime) (taijicfg.ModelProfile, bool) {
	hint := strings.TrimSpace(req.ModelProfile)
	if hint == "" {
		hint = strings.TrimSpace(agentRT.ModelProfile)
	}
	var pc taijicfg.ProviderConfig
	hasPC := false
	if req.Config != nil && providerID != "" {
		pc, hasPC = req.Config.Providers[providerID]
		if hint == "" {
			hint = strings.TrimSpace(pc.ModelProfile)
		}
	}

	providerType := ""
	if p != nil {
		providerType = strings.TrimSpace(p.Type())
	}
	if providerType == "" && hasPC {
		providerType = strings.TrimSpace(pc.Type)
	}

	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = strings.TrimSpace(agentRT.Model)
	}
	if model == "" && hasPC {
		model = strings.TrimSpace(pc.Model)
	}
	baseURL := ""
	if hasPC {
		baseURL = strings.TrimSpace(pc.BaseURL)
	}
	ctxWindow := 0
	if req.Config != nil {
		ctxWindow = session.ResolveContextWindow(req.Config, providerID)
	}

	if parsed := taijicfg.ParseModelProfileTier(hint); parsed != "" && parsed != taijicfg.ModelProfileAuto {
		return taijicfg.ModelProfileForTier(parsed), true
	}

	driver := ""
	if hasPC {
		driver = strings.TrimSpace(pc.ProviderID)
	}
	// Auto-activate for real local/frontier providers or whenever "auto" is explicitly set.
	isRealProvider := providerType == "wuji" || providerType == "openai" || providerType == "anthropic" ||
		providerType == "ollama" || providerType == "llamacpp" || providerType == "vllm"
	if strings.EqualFold(hint, string(taijicfg.ModelProfileAuto)) || isRealProvider {
		return taijicfg.ResolveModelProfileWithDriver(hint, providerType, driver, model, baseURL, ctxWindow), true
	}

	// Unconfigured dummy/mock provider in legacy tests: keep backwards-compatible defaults.
	return taijicfg.ModelProfile{
		Tier:                 taijicfg.ModelProfileFrontierChat,
		ParallelToolCalls:    true,
		SingleToolPerTurn:    false,
		Toolset:              taijicfg.ToolsetFull,
		FlattenToolSchemas:   false,
		MaxSchemaRetries:     0,
		ContextCeilingTokens: 128_000,
		CompactionTokens:     100_000,
		StuckLoopThreshold:   3,
		AbortOnStuckLoop:     false,
		ThrashingThreshold:   3,
		ForceToolChoiceStep1: true,
		EnableToolProseNudge: true,
		StaticSystemPrefix:   false,
		AutoVerifyAfterEdit:  false,
		PruneStepAge:         4,
		PruneSizeThreshold:   4000,
		PruneHeadTailLines:   15,
	}, false
}

// applyProfileTools filters and optionally flattens tool schemas according to the active ModelProfile.
// The output order is always deterministic for KV-cache stability.
func applyProfileTools(defs []provider.ToolDef, profile taijicfg.ModelProfile) []provider.ToolDef {
	if len(defs) == 0 {
		return defs
	}
	byName := make(map[string]provider.ToolDef, len(defs))
	for _, d := range defs {
		byName[d.Name] = d
	}

	var selected []provider.ToolDef
	if profile.Toolset == taijicfg.ToolsetCore {
		for _, name := range coreToolOrder {
			if d, ok := byName[name]; ok {
				selected = append(selected, d)
			} else if name == "glob_search" {
				if fallback, ok := byName["list_dir"]; ok {
					selected = append(selected, fallback)
				}
			} else if name == "verify" {
				if fallback, ok := byName["run_tests"]; ok {
					selected = append(selected, fallback)
				}
			}
		}
		// If a test registry only registered non-core tools, keep them rather than stripping everything.
		if len(selected) == 0 {
			selected = append(selected, defs...)
		}
	} else {
		selected = append(selected, defs...)
		sort.Slice(selected, func(i, j int) bool {
			return selected[i].Name < selected[j].Name
		})
	}

	if !profile.FlattenToolSchemas {
		return selected
	}
	flattened := make([]provider.ToolDef, 0, len(selected))
	for _, d := range selected {
		flattened = append(flattened, flattenToolDef(d))
	}
	return flattened
}

// flattenToolDef replaces deeply nested schemas with dead-simple flat schemas for local 16GB models.
func flattenToolDef(d provider.ToolDef) provider.ToolDef {
	switch d.Name {
	case "edit_file":
		return provider.ToolDef{
			Name:        d.Name,
			Namespace:   d.Namespace,
			Description: "Replace an exact substring in an existing file. Keep old_text short (3-10 lines) copied verbatim from read_file. To rewrite a stub/small file (<120 lines) or create a new file, use write_file instead.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path":     map[string]any{"type": "string", "description": "File path to edit"},
					"old_text": map[string]any{"type": "string", "description": "Exact existing text to replace (keep short and unique)"},
					"new_text": map[string]any{"type": "string", "description": "Replacement text"},
				},
				"required": []string{"path", "old_text", "new_text"},
			},
		}
	case "write_file":
		return provider.ToolDef{
			Name:        d.Name,
			Namespace:   d.Namespace,
			Description: "Write the complete content of a file (creating or overwriting it). Use for new files, stub files, full rewrites of small files (<120 lines), or when edit_file fails twice.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path":    map[string]any{"type": "string", "description": "File path to write"},
					"content": map[string]any{"type": "string", "description": "Complete file content"},
				},
				"required": []string{"path", "content"},
			},
		}
	case "read_file":
		return provider.ToolDef{
			Name:        d.Name,
			Namespace:   d.Namespace,
			Description: "Read numbered lines from a file. Use start_line and end_line for large files.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path":       map[string]any{"type": "string", "description": "File path"},
					"start_line": map[string]any{"type": "integer", "description": "Start line (1-based)"},
					"end_line":   map[string]any{"type": "integer", "description": "End line (1-based)"},
				},
				"required": []string{"path"},
			},
		}
	case "grep":
		return provider.ToolDef{
			Name:        d.Name,
			Namespace:   d.Namespace,
			Description: "Search code with ripgrep. Returns file paths and line numbers.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"pattern": map[string]any{"type": "string", "description": "Text or regex pattern"},
					"path":    map[string]any{"type": "string", "description": "Directory or file (default .)"},
					"glob":    map[string]any{"type": "string", "description": "Optional file filter like *.go"},
				},
				"required": []string{"pattern"},
			},
		}
	case "glob_search":
		return provider.ToolDef{
			Name:        d.Name,
			Namespace:   d.Namespace,
			Description: "List files matching a glob pattern (e.g. **/*.go).",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"pattern": map[string]any{"type": "string", "description": "Glob pattern"},
					"path":    map[string]any{"type": "string", "description": "Root directory (default .)"},
				},
				"required": []string{"pattern"},
			},
		}
	case "shell":
		return provider.ToolDef{
			Name:        d.Name,
			Namespace:   d.Namespace,
			Description: "Run a shell command with a strict timeout.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"command":         map[string]any{"type": "string", "description": "Shell command"},
					"cwd":             map[string]any{"type": "string", "description": "Working directory"},
					"timeout_seconds": map[string]any{"type": "integer", "description": "Timeout in seconds (default 45)"},
				},
				"required": []string{"command"},
			},
		}
	case "verify":
		return provider.ToolDef{
			Name:        d.Name,
			Namespace:   d.Namespace,
			Description: "Run build, lint, and unit tests for a directory or explicit command.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path":         map[string]any{"type": "string", "description": "Directory or file path"},
					"command":      map[string]any{"type": "string", "description": "Optional custom check command"},
					"test_pattern": map[string]any{"type": "string", "description": "Optional test regex filter"},
				},
			},
		}
	default:
		return d
	}
}

func activeModelNameForPrompt(req RunRequest, p provider.Provider, providerID string, agentRT session.AgentRuntime) string {
	if m := strings.TrimSpace(req.Model); m != "" {
		return m
	}
	if m := strings.TrimSpace(agentRT.Model); m != "" {
		return m
	}
	if req.Config != nil && providerID != "" {
		if pc, ok := req.Config.Providers[providerID]; ok {
			if m := strings.TrimSpace(pc.Model); m != "" {
				return m
			}
		}
	}
	return ""
}
