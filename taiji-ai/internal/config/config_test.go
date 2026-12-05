package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigSaveAndLoad(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	cfg := defaultConfig(dir)
	cfg.DefaultProvider = "vllm"
	cfg.Providers = map[string]ProviderConfig{
		"vllm": {
			Type:       "wuji",
			ProviderID: "vllm",
			Model:      "meta-llama/Llama-3.2-1B",
			Synced:     true,
		},
	}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}

	loaded, err := Load(LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if loaded.DefaultProvider != "vllm" {
		t.Fatalf("default: %q", loaded.DefaultProvider)
	}
	if loaded.Providers["vllm"].Model != "meta-llama/Llama-3.2-1B" {
		t.Fatalf("providers: %+v", loaded.Providers)
	}
}

func TestRootLocalUsesCWDEvenWithParentTaijiConfig(t *testing.T) {
	project := t.TempDir()
	runtimeDir := filepath.Join(project, dirName)
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runtimeDir, configFile), []byte("default_provider: parent\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(project, "sub", "dir")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(nested)

	root, err := Root(LoadOptions{Local: true})
	if err != nil {
		t.Fatal(err)
	}
	absNested, err := filepath.Abs(nested)
	if err != nil {
		t.Fatal(err)
	}
	if root != absNested {
		t.Fatalf("local root = %q, want cwd %q", root, absNested)
	}

	parentRoot, ok := findProjectRoot(nested)
	if !ok || parentRoot != project {
		t.Fatalf("non-local walk-up = %q, want %q", parentRoot, project)
	}
}

func TestRootLocalUsesCWDWithoutParentConfig(t *testing.T) {
	project := t.TempDir()
	nested := filepath.Join(project, "sub", "dir")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(nested)

	root, err := Root(LoadOptions{Local: true})
	if err != nil {
		t.Fatal(err)
	}
	absNested, err := filepath.Abs(nested)
	if err != nil {
		t.Fatal(err)
	}
	if root != absNested {
		t.Fatalf("root = %q, want %q", root, absNested)
	}
}

func TestRootFindsTaijiConfigWalkingUp(t *testing.T) {
	project := t.TempDir()
	runtimeDir := filepath.Join(project, dirName)
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runtimeDir, configFile), []byte("default_provider: gemma4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(project, "sub", "dir")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}

	root, ok := findProjectRoot(nested)
	if !ok {
		t.Fatal("expected project root")
	}
	if root != project {
		t.Fatalf("root = %q, want %q", root, project)
	}
}

func TestApplyGlobalMCPDefaultsAppliesProvider(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")

	globalDir := filepath.Join(home, ".config", "taiji")
	if err := os.MkdirAll(globalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(globalDir, configFile), []byte(`default_provider: gemma4
providers:
  gemma4:
    type: wuji
    provider_id: llama
    model: test-model
`), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := defaultConfig(t.TempDir())
	applyGlobalMCPDefaults(cfg)

	if cfg.DefaultProvider != "gemma4" {
		t.Fatalf("default provider: %q", cfg.DefaultProvider)
	}
	if cfg.Providers["gemma4"].Model != "test-model" {
		t.Fatalf("providers: %+v", cfg.Providers)
	}
}

func TestLoadAtInheritsLegacyProviderWhenGlobalFileHasOnlyUI(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	writeConfigFile(t, filepath.Join(home, ".config", "taiji"), "ui:\n  theme: gruvbox_dark\n")
	writeConfigFile(t, filepath.Join(home, ".taiji"), `default_provider: llama
providers:
  llama:
    type: wuji
    provider_id: llama
    model: llama-model
`)

	folder := filepath.Join(home, "Documents", "notes")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadAt(folder, LoadOptions{Local: true})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DefaultProvider != "llama" {
		t.Fatalf("default provider = %q, want llama from ~/.taiji", cfg.DefaultProvider)
	}
	if cfg.Providers["llama"].Model != "llama-model" {
		t.Fatalf("providers = %+v", cfg.Providers)
	}
	if cfg.UI.Theme != "gruvbox_dark" {
		t.Fatalf("theme = %q, want the XDG ui prefs", cfg.UI.Theme)
	}
}

func TestLoadAtKeepsXDGProviderOverLegacy(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	writeConfigFile(t, filepath.Join(home, ".config", "taiji"), `default_provider: gemma4
providers:
  gemma4:
    type: wuji
    provider_id: gemma4
    model: gemma-model
`)
	writeConfigFile(t, filepath.Join(home, ".taiji"), `default_provider: llama
providers:
  llama:
    type: wuji
    provider_id: llama
    model: llama-model
`)

	folder := filepath.Join(home, "work", "app")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadAt(folder, LoadOptions{Local: true})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DefaultProvider != "gemma4" {
		t.Fatalf("default provider = %q, want gemma4 from XDG config", cfg.DefaultProvider)
	}
	if cfg.Providers["gemma4"].Model != "gemma-model" {
		t.Fatalf("xdg provider = %+v", cfg.Providers["gemma4"])
	}
	if cfg.Providers["llama"].Model != "llama-model" {
		t.Fatalf("providers = %+v, want llama inherited from ~/.taiji", cfg.Providers)
	}
}

func TestLoadAtLocalProviderOverridesFieldsAndKeepsGlobalCatalog(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	writeConfigFile(t, filepath.Join(home, ".config", "taiji"), `default_provider: llama
agent:
  system_prompt: "be brief"
providers:
  llama:
    type: wuji
    provider_id: llama
    endpoint: unix:///global.sock
    model: global-model
  gemma4:
    type: wuji
    provider_id: gemma4
    model: gemma-model
`)

	folder := filepath.Join(home, "proj", "app")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	writeConfigFile(t, filepath.Join(folder, ".taiji"), `default_provider: gemma4
providers:
  llama:
    model: local-model
`)

	cfg, err := LoadAt(folder, LoadOptions{Local: true})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DefaultProvider != "gemma4" {
		t.Fatalf("default provider = %q, want local override", cfg.DefaultProvider)
	}
	llama := cfg.Providers["llama"]
	if llama.Model != "local-model" || llama.Type != "wuji" || llama.Endpoint != "unix:///global.sock" || llama.ProviderID != "llama" {
		t.Fatalf("llama = %+v, want local model over global endpoint and type", llama)
	}
	if cfg.Providers["gemma4"].Model != "gemma-model" {
		t.Fatalf("providers = %+v, want gemma4 inherited", cfg.Providers)
	}
	if cfg.Agent.SystemPrompt != "be brief" {
		t.Fatalf("system prompt = %q, want global prompt", cfg.Agent.SystemPrompt)
	}
}

func TestLoadAtLeavesProviderEmptyWithoutAnyGlobalProvider(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	writeConfigFile(t, filepath.Join(home, ".config", "taiji"), "ui:\n  theme: gruvbox_dark\n")

	folder := filepath.Join(home, "empty", "folder")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadAt(folder, LoadOptions{Local: true})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DefaultProvider != "" {
		t.Fatalf("default provider = %q, want empty", cfg.DefaultProvider)
	}
}

func writeConfigFile(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, configFile), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestApplyGlobalMCPDefaultsMergesWithProject(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")

	globalDir := filepath.Join(home, ".config", "taiji")
	if err := os.MkdirAll(globalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(globalDir, configFile), []byte(`mcp:
  servers:
    - tempify
`), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := defaultConfig(t.TempDir())
	cfg.MCP.Servers = []string{"context7"}
	applyGlobalMCPDefaults(cfg)

	if len(cfg.MCP.Servers) != 2 || cfg.MCP.Servers[0] != "tempify" || cfg.MCP.Servers[1] != "context7" {
		t.Fatalf("servers: %+v", cfg.MCP.Servers)
	}
}

func TestApplyGlobalMCPDefaults(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")

	globalDir := filepath.Join(home, ".config", "taiji")
	if err := os.MkdirAll(globalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(globalDir, configFile), []byte(`mcp:
  servers:
    - tempify
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(globalDir, "mcp.json"), []byte(`{"mcpServers":{"tempify":{"command":"mcp-tempify"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := defaultConfig(t.TempDir())
	applyGlobalMCPDefaults(cfg)

	if len(cfg.MCP.Servers) != 1 || cfg.MCP.Servers[0] != "tempify" {
		t.Fatalf("servers: %+v", cfg.MCP.Servers)
	}
	wantPath := filepath.Join(globalDir, "mcp.json")
	if cfg.MCP.ConfigPath != wantPath {
		t.Fatalf("config path = %q, want %q", cfg.MCP.ConfigPath, wantPath)
	}
}

func TestConfigSavePersistsUI(t *testing.T) {
	configHome := t.TempDir()
	dataHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", configHome)
	t.Setenv("XDG_DATA_HOME", dataHome)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	cfg := defaultConfig(dir)
	cfg.UI.CornerStyle = "rounded"
	cfg.UI.Theme = "high_contrast"
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}

	loaded, err := Load(LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if loaded.UI.CornerStyle != "rounded" {
		t.Fatalf("corner_style: %q", loaded.UI.CornerStyle)
	}
	if loaded.UI.Theme != "high_contrast" {
		t.Fatalf("theme: %q", loaded.UI.Theme)
	}
	globalPath := filepath.Join(configHome, "taiji", configFile)
	raw, err := os.ReadFile(globalPath)
	if err != nil {
		t.Fatalf("global config: %v", err)
	}
	if !containsAll(string(raw), "high_contrast", "rounded") {
		t.Fatalf("global ui not saved: %s", string(raw))
	}
}

func containsAll(s string, parts ...string) bool {
	for _, p := range parts {
		if !strings.Contains(s, p) {
			return false
		}
	}
	return true
}

func TestAutoNameSessionsEnabledDefault(t *testing.T) {
	if !(AgentConfig{}).AutoNameSessionsEnabled() {
		t.Fatal("expected auto naming enabled by default")
	}
	falseVal := false
	if (AgentConfig{AutoNameSessions: &falseVal}).AutoNameSessionsEnabled() {
		t.Fatal("expected auto naming disabled when configured false")
	}
}
