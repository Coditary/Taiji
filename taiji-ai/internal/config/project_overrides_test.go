package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectOverridesSaveOnlyExplicitFields(t *testing.T) {
	cfgHome := t.TempDir()
	dataHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	t.Setenv("XDG_DATA_HOME", dataHome)

	proj := filepath.Join(t.TempDir(), "my-project")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadAt(proj, LoadOptions{Local: true})
	if err != nil {
		t.Fatal(err)
	}
	temp := 0.2
	memOff := false
	cfg.Project = ProjectOverrides{
		Provider:          "coder",
		Model:             "qwen3.8_27b",
		Temperature:       &temp,
		MemoryEnabled:     &memOff,
		BuiltinToolPolicy: map[string]string{"edit_file": "allow", "delete_file": "deny"},
		MCPPolicy:         map[string]bool{"work-mcp": false},
		SkillsPolicy:      map[string]string{"git-workflow": "pinned"},
	}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(filepath.Join(proj, dirName, configFile))
	if err != nil {
		t.Fatal(err)
	}
	yamlText := string(raw)
	projStart := strings.Index(yamlText, "\nproject:\n")
	if projStart < 0 {
		t.Fatalf("missing project block in yaml:\n%s", yamlText)
	}
	projBlock := yamlText[projStart+1:]
	if nextTop := strings.Index(projBlock, "\nui:"); nextTop > 0 {
		projBlock = projBlock[:nextTop]
	}
	if strings.Contains(projBlock, "max_tokens:") || strings.Contains(projBlock, "context_window:") ||
		strings.Contains(projBlock, "max_steps:") || strings.Contains(projBlock, "chain_of_thought:") {
		t.Fatalf("unset project override fields should not be persisted in project block:\n%s", projBlock)
	}

	reloaded, err := LoadAt(proj, LoadOptions{Local: true})
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Project.Provider != "coder" || reloaded.Project.Model != "qwen3.8_27b" {
		t.Fatalf("unexpected model overrides: %+v", reloaded.Project)
	}
	if reloaded.Project.Temperature == nil || *reloaded.Project.Temperature != 0.2 {
		t.Fatalf("unexpected temperature override: %+v", reloaded.Project.Temperature)
	}
	if reloaded.Project.MemoryEnabled == nil || *reloaded.Project.MemoryEnabled {
		t.Fatalf("unexpected memory override: %+v", reloaded.Project.MemoryEnabled)
	}
	if reloaded.Project.DecisionsEnabled != nil || reloaded.Project.MaxSteps != nil || reloaded.Project.MaxTokens != nil {
		t.Fatalf("unset pointers must remain nil: %+v", reloaded.Project)
	}
	if reloaded.Project.BuiltinToolPolicy["edit_file"] != "allow" || reloaded.Project.BuiltinToolPolicy["delete_file"] != "deny" {
		t.Fatalf("unexpected builtin tool policy: %+v", reloaded.Project.BuiltinToolPolicy)
	}
	if v, ok := reloaded.Project.MCPPolicy["work-mcp"]; !ok || v {
		t.Fatalf("unexpected mcp policy: %+v", reloaded.Project.MCPPolicy)
	}
	if reloaded.Project.SkillsPolicy["git-workflow"] != "pinned" {
		t.Fatalf("unexpected skills policy: %+v", reloaded.Project.SkillsPolicy)
	}
}

func TestProjectInstructionsPathAndLoad(t *testing.T) {
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)

	proj := filepath.Join(t.TempDir(), "sauerteig")
	want := filepath.Join(cfgHome, "taiji", "notebooks", "sauerteig", "instructions.md")
	if got := ProjectInstructionsPath(proj); got != want {
		t.Fatalf("path=%q want %q", got, want)
	}
	if _, found, err := LoadProjectInstructions(proj); err != nil || found {
		t.Fatalf("expected missing instructions, got found=%v err=%v", found, err)
	}
	if err := os.MkdirAll(filepath.Dir(want), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(want, []byte("Always speak German.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	content, found, err := LoadProjectInstructions(proj)
	if err != nil || !found || strings.TrimSpace(content) != "Always speak German." {
		t.Fatalf("unexpected loaded instructions: found=%v err=%v content=%q", found, err, content)
	}
}
