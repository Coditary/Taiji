package main

import (
	"os"
	"path/filepath"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/session"
)

func TestProjectSettingsOverridesCascadeWithoutMutatingGlobals(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	projRoot := filepath.Join(tmp, "alpha-proj")
	if err := os.MkdirAll(projRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg, err := taijicfg.LoadAt(projRoot, taijicfg.LoadOptions{Local: true})
	if err != nil {
		t.Fatal(err)
	}
	cfg.DefaultProvider = "global-prov"
	cfg.Providers = map[string]taijicfg.ProviderConfig{
		"global-prov": {Model: "qwen3.8_27b", Temperature: 0.7, MaxTokens: 4096, ContextWindow: 65536},
		"coder-prov":  {Model: "gemma4_26b", Temperature: 0.2, MaxTokens: 8192, ContextWindow: 131072},
	}
	cfg.Agent.MaxSteps = 25
	cfg.Agent.ChainOfThought = taijicfg.ChainOfThoughtPrompt
	h := &runtimeHandle{cfg: cfg, workDir: projRoot}

	// Initially everything inherits from global.
	initial := buildSettingsPayload(h, "project")
	if initial.ProjectProvider != "" || initial.ProjectModel != "" || initial.ProjectTemperature != nil ||
		initial.ProjectMaxTokens != nil || initial.ProjectContextWindow != nil ||
		initial.ProjectMaxStepsOverride != nil || initial.ProjectDecisionsEnabled != nil ||
		initial.ProjectMemoryEnabled != nil || initial.ProjectCouncilEnabled != nil ||
		initial.ProjectChainOfThoughtOverride != "" {
		t.Fatalf("expected unset project overrides initially, got %+v", initial)
	}
	if initial.ProjectInstructionsPath == "" || filepath.Base(initial.ProjectInstructionsPath) != "instructions.md" {
		t.Fatalf("expected project_instructions_path ending in instructions.md, got %q", initial.ProjectInstructionsPath)
	}

	temp := 0.3
	maxTok := 2048
	ctxWin := 32768
	maxSteps := 12
	decOff := false
	memOff := false
	councilOn := true
	if err := applySettingsPayload(h, settingsPayload{
		Scope:                         "project",
		ProjectOverridesSet:           true,
		ProjectProvider:               "coder-prov",
		ProjectModel:                  "gemma4_26b",
		ProjectTemperature:            &temp,
		ProjectMaxTokens:              &maxTok,
		ProjectContextWindow:          &ctxWin,
		ProjectMaxStepsOverride:       &maxSteps,
		ProjectDecisionsEnabled:       &decOff,
		ProjectMemoryEnabled:          &memOff,
		ProjectCouncilEnabled:         &councilOn,
		ProjectCouncilActors:          []string{"taiji", "reviewer"},
		ProjectCouncilActorsSet:       true,
		ProjectChainOfThoughtOverride: "full",
		ProjectMCPPolicy:              map[string]bool{"work": false},
		ProjectSkillsPolicy:           map[string]string{"debug": "pinned"},
		ProjectBuiltinToolPolicy:      map[string]string{"edit_file": "allow", "delete_file": "deny"},
	}); err != nil {
		t.Fatal(err)
	}

	// Global defaults must NOT be mutated by project overrides.
	if cfg.DefaultProvider != "global-prov" || cfg.Agent.MaxSteps != 25 || cfg.Agent.ChainOfThought != taijicfg.ChainOfThoughtPrompt {
		t.Fatalf("project overrides mutated global config: default=%q steps=%d cot=%q",
			cfg.DefaultProvider, cfg.Agent.MaxSteps, cfg.Agent.ChainOfThought)
	}

	// Runtime for a chat without chat overrides resolves Project overrides over Global defaults.
	s, err := session.New(projRoot, "s1", "", "chat")
	if err != nil {
		t.Fatal(err)
	}
	if got := s.ResolveProviderID(cfg); got != "coder-prov" {
		t.Fatalf("ResolveProviderID=%q want coder-prov", got)
	}
	rt := s.AgentRuntimeForRun(cfg)
	if rt.Model != "gemma4_26b" || rt.MaxSteps != 12 || rt.ChainOfThought != taijicfg.ChainOfThoughtFull ||
		rt.MaxTokens != 2048 || rt.Temperature != 0.3 || rt.DecisionsEnabled || rt.MemoryEnabled {
		t.Fatalf("unexpected AgentRuntime from project overrides: %+v", rt)
	}
	if rt.BuiltinToolAllowed("delete_file") {
		t.Fatalf("expected delete_file denied by project builtin tool policy")
	}
	if rt.MCPServerAllowed("work") {
		t.Fatalf("expected work MCP server disabled by project MCP policy")
	}

	// Clearing overrides snaps back to global inherit.
	if err := applySettingsPayload(h, settingsPayload{
		Scope:               "project",
		ProjectOverridesSet: true,
	}); err != nil {
		t.Fatal(err)
	}
	afterClear := buildSettingsPayload(h, "project")
	if afterClear.ProjectProvider != "" || afterClear.ProjectModel != "" || afterClear.ProjectMaxStepsOverride != nil ||
		afterClear.ProjectMemoryEnabled != nil || len(afterClear.ProjectBuiltinToolPolicy) != 0 {
		t.Fatalf("expected cleared project overrides, got %+v", afterClear)
	}
	if got := s.ResolveProviderID(cfg); got != "global-prov" {
		t.Fatalf("after clear ResolveProviderID=%q want global-prov", got)
	}
}

func TestNewSessionInProjectWithOverridesUsesProjectModelInsteadOfGlobalChat(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	projRoot := filepath.Join(tmp, "override-proj")
	if err := os.MkdirAll(projRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	// Seed GlobalChat with a global provider/model/settings (simulating an earlier Global Settings save).
	if err := taijicfg.SaveGlobalChat(map[string]any{
		"provider":         "global-prov",
		"model":            "qwen3.8_27b",
		"max_steps":        25,
		"chain_of_thought": "prompt",
		"memory_enabled":   true,
	}); err != nil {
		t.Fatal(err)
	}

	cfg, err := taijicfg.LoadAt(projRoot, taijicfg.LoadOptions{Local: true})
	if err != nil {
		t.Fatal(err)
	}
	steps := 12
	memOff := false
	cfg.DefaultProvider = "global-prov"
	cfg.Providers = map[string]taijicfg.ProviderConfig{
		"global-prov": {ProviderID: "llama", Model: "ollama/qwen3.8_27b.gguf"},
		"coder-prov":  {ProviderID: "coder", Model: "ollama/gemma4_26b.gguf"},
	}
	cfg.Agent.MaxSteps = 25
	cfg.Agent.ChainOfThought = taijicfg.ChainOfThoughtPrompt
	cfg.Project = taijicfg.ProjectOverrides{
		Provider:       "coder-prov",
		Model:          "gemma4_26b-custom",
		MaxSteps:       &steps,
		ChainOfThought: "full",
		MemoryEnabled:  &memOff,
	}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}

	h := &runtimeHandle{cfg: cfg, workDir: projRoot}
	// Simulate taiji_session_new creating a chat and calling h.setSession(sess).
	sess, err := session.New(projRoot, "", effectiveProjectProvider(cfg), "tui-chat")
	if err != nil {
		t.Fatal(err)
	}
	h.setSession(sess)

	if got := activeProviderID(h); got != "coder-prov" {
		t.Fatalf("activeProviderID=%q want coder-prov", got)
	}
	if got := formatModelName(h); got != "gemma4_26b-custom" {
		t.Fatalf("formatModelName=%q want gemma4_26b-custom", got)
	}
	if got := sess.ResolveProviderID(cfg); got != "coder-prov" {
		t.Fatalf("ResolveProviderID=%q want coder-prov", got)
	}
	rt := sess.AgentRuntimeForRun(cfg)
	if rt.Model != "gemma4_26b-custom" || rt.MaxSteps != 12 || rt.ChainOfThought != taijicfg.ChainOfThoughtFull || rt.MemoryEnabled {
		t.Fatalf("AgentRuntime=%+v, expected project overrides to beat GlobalChat", rt)
	}
	if cfg.DefaultProvider != "global-prov" {
		t.Fatalf("applyGlobalChatSettings clobbered cfg.DefaultProvider=%q", cfg.DefaultProvider)
	}
}

func TestModelsAreStrictlySessionSpecificAndGlobalSettingsStick(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	projA := filepath.Join(tmp, "proj-a")
	projB := filepath.Join(tmp, "proj-b")
	for _, d := range []string{projA, projB} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	cfgA, err := taijicfg.LoadAt(projA, taijicfg.LoadOptions{Local: true})
	if err != nil {
		t.Fatal(err)
	}
	cfgA.DefaultProvider = "local"
	cfgA.Providers = map[string]taijicfg.ProviderConfig{
		"local": {ProviderID: "llama", Model: "model-default"},
		"alt":   {ProviderID: "alt", Model: "alt-default"},
	}
	if err := cfgA.Save(); err != nil {
		t.Fatal(err)
	}

	// 1. User saves a new global default model in Standard Settings (scope="user").
	hA := &runtimeHandle{cfg: cfgA, workDir: projA}
	if err := applySettingsPayload(hA, settingsPayload{
		Scope:        "user",
		Provider:     "local",
		Model:        "model-global-new",
		ModelDefault: "model-default",
	}); err != nil {
		t.Fatal(err)
	}
	gotUser := buildSettingsPayload(hA, "user")
	if gotUser.Provider != "local" || gotUser.Model != "model-global-new" {
		t.Fatalf("expected user settings to keep saved global model, got provider=%q model=%q",
			gotUser.Provider, gotUser.Model)
	}

	// 2. Chat 1 switches to model-chat-1 via setActiveSessionModel -> must NOT touch global or Chat 2.
	s1, err := session.New(projA, "chat-1", "local", "tui-chat")
	if err != nil {
		t.Fatal(err)
	}
	hA.setSession(s1)
	if err := setActiveSessionModel(hA, "model-chat-1"); err != nil {
		t.Fatal(err)
	}

	// 3. Chat 2 switches to model-chat-2 -> Chat 1 stays on model-chat-1!
	s2, err := session.New(projA, "chat-2", "local", "tui-chat")
	if err != nil {
		t.Fatal(err)
	}
	hA.setSession(s2)
	if err := setActiveSessionModel(hA, "model-chat-2"); err != nil {
		t.Fatal(err)
	}

	// Reload Chat 1 and verify it still has model-chat-1.
	s1Reload, err := session.Load(projA, "chat-1")
	if err != nil {
		t.Fatal(err)
	}
	hA.setSession(s1Reload)
	if got := formatModelName(hA); got != "model-chat-1" {
		t.Fatalf("chat-1 lost its session model after switching: got %q want model-chat-1", got)
	}

	// Reload Chat 2 and verify it still has model-chat-2.
	s2Reload, err := session.Load(projA, "chat-2")
	if err != nil {
		t.Fatal(err)
	}
	hA.setSession(s2Reload)
	if got := formatModelName(hA); got != "model-chat-2" {
		t.Fatalf("chat-2 lost its session model after switching: got %q want model-chat-2", got)
	}

	// 4. Global default in Standard Settings must STILL be model-global-new (not overwritten by Chat 1/2).
	gotUserAfter := buildSettingsPayload(hA, "user")
	if gotUserAfter.Model != "model-global-new" {
		t.Fatalf("session model change clobbered global default: got %q want model-global-new", gotUserAfter.Model)
	}

	// 5. A brand-new chat in another project WITHOUT overrides inherits model-global-new.
	cfgB, err := taijicfg.LoadAt(projB, taijicfg.LoadOptions{Local: true})
	if err != nil {
		t.Fatal(err)
	}
	cfgB.DefaultProvider = "local"
	cfgB.Providers = map[string]taijicfg.ProviderConfig{
		"local": {ProviderID: "llama", Model: "model-default"},
	}
	hB := &runtimeHandle{cfg: cfgB, workDir: projB}
	s3, err := session.New(projB, "chat-3", effectiveProjectProvider(cfgB), "tui-chat")
	if err != nil {
		t.Fatal(err)
	}
	hB.setSession(s3)
	if got := formatModelName(hB); got != "model-global-new" {
		t.Fatalf("new chat in non-overridden project got %q want global model-global-new", got)
	}

	// 6. Standard Settings can STILL switch the global default to a completely different model later.
	if err := applySettingsPayload(hA, settingsPayload{
		Scope:        "user",
		Provider:     "alt",
		Model:        "model-global-v2",
		ModelDefault: "alt-default",
	}); err != nil {
		t.Fatal(err)
	}
	gotUserV2 := buildSettingsPayload(hA, "user")
	if gotUserV2.Provider != "alt" || gotUserV2.Model != "model-global-v2" {
		t.Fatalf("failed to update global default to alt/model-global-v2: got %q/%q",
			gotUserV2.Provider, gotUserV2.Model)
	}
}
