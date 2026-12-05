package config

import (
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

const globalMCPFile = "mcp.json"

// GlobalConfigDir returns the user-level Taiji config directory ($XDG_CONFIG_HOME/taiji).
func GlobalConfigDir() string {
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, "taiji")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "taiji")
}

func loadGlobalFileConfig() *fileConfig {
	var merged *fileConfig
	for _, dir := range globalConfigSearchDirs() {
		raw, err := os.ReadFile(filepath.Join(dir, configFile))
		if err != nil {
			continue
		}
		var fc fileConfig
		if err := yaml.Unmarshal(raw, &fc); err != nil {
			continue
		}
		if merged == nil {
			merged = &fc
			continue
		}
		fillMissingProviderConfig(merged, &fc)
	}
	return merged
}

// fillMissingProviderConfig lets the nearer config override the base config.
// Empty fields and missing provider ids stay with the base, so ~/.config/taiji
// can hold UI while ~/.taiji/config.yaml still supplies the provider catalog.
func fillMissingProviderConfig(nearer, base *fileConfig) {
	if nearer == nil || base == nil {
		return
	}
	if strings.TrimSpace(nearer.DefaultProvider) == "" && strings.TrimSpace(base.DefaultProvider) != "" {
		nearer.DefaultProvider = base.DefaultProvider
	}
	nearer.Providers = mergeProviderCatalog(nearer.Providers, base.Providers)
	if isDefaultWujiConfig(nearer.Wuji) && !isDefaultWujiConfig(base.Wuji) {
		nearer.Wuji = base.Wuji
	}
	if strings.TrimSpace(nearer.Agent.SystemPrompt) == "" && strings.TrimSpace(base.Agent.SystemPrompt) != "" {
		nearer.Agent.SystemPrompt = base.Agent.SystemPrompt
	}
}

// mergeProviderCatalog keeps every provider from base and lets nearer replace
// the same id. Fields the nearer entry leaves empty stay on the base entry.
func mergeProviderCatalog(nearer, base map[string]ProviderConfig) map[string]ProviderConfig {
	if len(base) == 0 {
		return nearer
	}
	out := make(map[string]ProviderConfig, len(base)+len(nearer))
	for id, pc := range base {
		out[id] = pc
	}
	for id, pc := range nearer {
		out[id] = overlayProviderConfig(out[id], pc)
	}
	return out
}

func overlayProviderConfig(base, nearer ProviderConfig) ProviderConfig {
	out := base
	if strings.TrimSpace(nearer.Type) != "" {
		out.Type = nearer.Type
	}
	if strings.TrimSpace(nearer.Endpoint) != "" {
		out.Endpoint = nearer.Endpoint
	}
	if strings.TrimSpace(nearer.WujiRoot) != "" {
		out.WujiRoot = nearer.WujiRoot
	}
	if strings.TrimSpace(nearer.ProviderID) != "" {
		out.ProviderID = nearer.ProviderID
	}
	if strings.TrimSpace(nearer.Model) != "" {
		out.Model = nearer.Model
	}
	if strings.TrimSpace(nearer.BaseURL) != "" {
		out.BaseURL = nearer.BaseURL
	}
	if strings.TrimSpace(nearer.APIKey) != "" {
		out.APIKey = nearer.APIKey
	}
	if strings.TrimSpace(nearer.APIKeyEnv) != "" {
		out.APIKeyEnv = nearer.APIKeyEnv
	}
	if strings.TrimSpace(nearer.AnthropicVersion) != "" {
		out.AnthropicVersion = nearer.AnthropicVersion
	}
	if nearer.MaxTokens != 0 {
		out.MaxTokens = nearer.MaxTokens
	}
	if nearer.ContextWindow != 0 {
		out.ContextWindow = nearer.ContextWindow
	}
	if nearer.Temperature != 0 {
		out.Temperature = nearer.Temperature
	}
	if nearer.Synced {
		out.Synced = true
	}
	if nearer.Pinned {
		out.Pinned = true
	}
	if strings.TrimSpace(nearer.WujiKind) != "" {
		out.WujiKind = nearer.WujiKind
	}
	if strings.TrimSpace(nearer.DisplayName) != "" {
		out.DisplayName = nearer.DisplayName
	}
	return out
}

// GlobalMCPServerNames returns MCP server names from the global config file.
func GlobalMCPServerNames() []string {
	global := loadGlobalFileConfig()
	if global == nil {
		return nil
	}
	return global.MCP.Servers
}

// MCPConfigSearchPaths returns MCP definition files to load, project first then global.
func MCPConfigSearchPaths(cfg *Config) []string {
	seen := map[string]struct{}{}
	var paths []string

	add := func(path string) {
		path = strings.TrimSpace(path)
		if path == "" || !fileExists(path) {
			return
		}
		if _, ok := seen[path]; ok {
			return
		}
		seen[path] = struct{}{}
		paths = append(paths, path)
	}

	if cfg != nil {
		add(cfg.MCP.ConfigPath)
	}

	globalDir := GlobalConfigDir()
	if globalDir != "" {
		for _, candidate := range globalMCPConfigCandidates(globalDir) {
			add(candidate)
		}
	}

	return paths
}

func applyGlobalMCPDefaults(cfg *Config) {
	if cfg == nil {
		return
	}

	global := loadGlobalFileConfig()
	if global != nil {
		if strings.TrimSpace(cfg.DefaultProvider) == "" && strings.TrimSpace(global.DefaultProvider) != "" {
			cfg.DefaultProvider = global.DefaultProvider
		}
		cfg.Providers = mergeProviderCatalog(cfg.Providers, global.Providers)
		if isDefaultWujiConfig(cfg.Wuji) && !isDefaultWujiConfig(global.Wuji) {
			cfg.Wuji = global.Wuji
		}
		if strings.TrimSpace(cfg.Agent.SystemPrompt) == "" && strings.TrimSpace(global.Agent.SystemPrompt) != "" {
			cfg.Agent.SystemPrompt = global.Agent.SystemPrompt
		}
		cfg.MCP.Servers = mergeUnique(global.MCP.Servers, cfg.MCP.Servers)
		applyGlobalToolLabels(cfg, global.UI.ToolLabels)
	} else {
		cfg.MCP.Servers = mergeUnique(GlobalMCPServerNames(), cfg.MCP.Servers)
	}

	if fileExists(cfg.MCP.ConfigPath) {
		return
	}

	for _, candidate := range globalMCPConfigCandidates(GlobalConfigDir()) {
		if fileExists(candidate) {
			cfg.MCP.ConfigPath = candidate
			return
		}
	}
}

func isDefaultWujiConfig(wuji WujiConfig) bool {
	return !wuji.AutoSync &&
		strings.TrimSpace(wuji.Endpoint) == "auto" &&
		strings.TrimSpace(wuji.WujiRoot) == ""
}

func globalMCPConfigCandidates(globalDir string) []string {
	if globalDir == "" {
		return nil
	}
	candidates := []string{
		filepath.Join(globalDir, globalMCPFile),
	}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, filepath.Join(home, ".cursor", globalMCPFile))
	}
	return candidates
}

func mergeUnique(primary, secondary []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(primary)+len(secondary))
	for _, name := range primary {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	for _, name := range secondary {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	return out
}

func fileExists(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	_, err := os.Stat(path)
	return err == nil
}
