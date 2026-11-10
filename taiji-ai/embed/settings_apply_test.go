package main

import (
	"path/filepath"
	"strings"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/session"
)

func TestApplySessionModelOverrideKeepsNonDefaultModel(t *testing.T) {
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
	s, err := session.New(root, "m1", "gemma4", "chat")
	if err != nil {
		t.Fatal(err)
	}
	h := &runtimeHandle{cfg: cfg, session: s, workDir: root}

	payload := settingsPayload{
		Scope:        "chat",
		Provider:     "gemma4",
		Model:        "gemma4_e2b",
		ModelDefault: "gemma4_26b-128k-nothink",
	}
	if err := applySettingsPayload(h, payload); err != nil {
		t.Fatal(err)
	}
	if got := s.State.Settings.Model; got != "gemma4_e2b" {
		t.Fatalf("model=%q want gemma4_e2b", got)
	}

	payload2 := buildSettingsPayload(h, "chat")
	if payload2.Model != "gemma4_e2b" {
		t.Fatalf("reload model=%q want gemma4_e2b", payload2.Model)
	}
	if payload2.ModelDefault != "gemma4_e2b" {
		t.Fatalf("model_default=%q", payload2.ModelDefault)
	}

	path := filepath.Join(root, ".taiji", "sessions", "m1.json")
	s2, err := session.Load(root, "m1")
	if err != nil {
		t.Fatal(err)
	}
	if s2.State.Settings.Model != "gemma4_e2b" {
		t.Fatalf("persisted model=%q path=%s", s2.State.Settings.Model, path)
	}
	if cfg.Providers["gemma4"].Model != "ollama/gemma4_e2b.gguf" {
		t.Fatalf("provider model=%q", cfg.Providers["gemma4"].Model)
	}
}

func TestApplySessionModelOverrideClearsWhenMatchesDefault(t *testing.T) {
	root := t.TempDir()
	cfg := &taijicfg.Config{
		Root: root,
		Providers: map[string]taijicfg.ProviderConfig{
			"gemma4": {Model: "ollama/gemma4_26b-128k-nothink.gguf"},
		},
	}
	s, err := session.New(root, "m2", "gemma4", "chat")
	if err != nil {
		t.Fatal(err)
	}
	s.State.Settings.Model = "gemma4_e2b"
	h := &runtimeHandle{cfg: cfg, session: s, workDir: root}
	payload := settingsPayload{
		Scope:        "chat",
		Provider:     "gemma4",
		Model:        "gemma4_26b-128k-nothink",
		ModelDefault: "gemma4_26b-128k-nothink",
	}
	if err := applySettingsPayload(h, payload); err != nil {
		t.Fatal(err)
	}
	if s.State.Settings.Model != "" {
		t.Fatalf("model=%q want empty override", s.State.Settings.Model)
	}
}

func TestSetActiveSessionModelPinsChoiceAndKeepsOtherSettings(t *testing.T) {
	root := t.TempDir()
	cfg := &taijicfg.Config{
		Root: root,
		Providers: map[string]taijicfg.ProviderConfig{
			"local": {Model: "ollama/alpha.gguf"},
		},
	}
	s, err := session.New(root, "m3", "local", "chat")
	if err != nil {
		t.Fatal(err)
	}
	s.State.Settings.SkillsAllow = []string{"keep-me"}
	h := &runtimeHandle{cfg: cfg, session: s, workDir: root}
	if err := setActiveSessionModel(h, "beta-model"); err != nil {
		t.Fatal(err)
	}
	if got := s.State.Settings.Model; got != "beta-model" {
		t.Fatalf("model=%q", got)
	}
	if len(s.State.Settings.SkillsAllow) != 1 || s.State.Settings.SkillsAllow[0] != "keep-me" {
		t.Fatalf("skills=%v", s.State.Settings.SkillsAllow)
	}
	if !strings.Contains(cfg.Providers["local"].Model, "beta-model") {
		t.Fatalf("provider model=%q", cfg.Providers["local"].Model)
	}

	s2, err := session.New(root, "m4", "local", "chat")
	if err != nil {
		t.Fatal(err)
	}
	h.session = s2
	if err := setActiveSessionModel(h, "gamma"); err != nil {
		t.Fatal(err)
	}
	if s2.State.Settings.Model != "gamma" {
		t.Fatalf("second model=%q", s2.State.Settings.Model)
	}
}

func TestSetActiveSessionModelRejectsEmptyAndMissingRuntime(t *testing.T) {
	root := t.TempDir()
	cfg := &taijicfg.Config{
		Root:      root,
		Providers: map[string]taijicfg.ProviderConfig{"local": {Model: "alpha"}},
	}
	s, err := session.New(root, "m5", "local", "chat")
	if err != nil {
		t.Fatal(err)
	}
	h := &runtimeHandle{cfg: cfg, session: s, workDir: root}
	if err := setActiveSessionModel(h, "  "); err == nil {
		t.Fatal("empty model should fail")
	}
	if err := setActiveSessionModel(nil, "alpha"); err == nil {
		t.Fatal("nil runtime should fail")
	}
	h.session = nil
	if err := setActiveSessionModel(h, "alpha"); err == nil {
		t.Fatal("missing session should fail")
	}
}

func TestApplySettingsFollowTheNextFolder(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	rootA := t.TempDir()
	cfgA := &taijicfg.Config{
		Root:         rootA,
		StorageLocal: true,
		Providers: map[string]taijicfg.ProviderConfig{
			"gemma4": {Model: "alpha"},
		},
	}
	sessA, err := session.New(rootA, "a", "other", "chat")
	if err != nil {
		t.Fatal(err)
	}
	sessA.State.Name = "Chat A"
	h := &runtimeHandle{cfg: cfgA, session: sessA, workDir: rootA}
	steps := 12
	if err := applySettingsPayload(h, settingsPayload{
		Scope:          "chat",
		Provider:       "gemma4",
		Presentation:   "whatsapp",
		MaxSteps:       steps,
		ChainOfThought: "full",
		SessionName:    "Chat A",
	}); err != nil {
		t.Fatal(err)
	}

	rootB := t.TempDir()
	cfgB := &taijicfg.Config{
		Root:         rootB,
		StorageLocal: true,
		Providers: map[string]taijicfg.ProviderConfig{
			"gemma4": {Model: "beta"},
		},
	}
	sessB, err := session.New(rootB, "b", "other", "chat")
	if err != nil {
		t.Fatal(err)
	}
	sessB.State.Name = "Chat B"
	next := &runtimeHandle{cfg: cfgB, workDir: rootB}
	next.setSession(sessB)

	if sessB.State.Name != "Chat B" {
		t.Fatalf("session name = %q", sessB.State.Name)
	}
	if sessB.State.Provider != "gemma4" {
		t.Fatalf("provider = %q", sessB.State.Provider)
	}
	if sessB.State.Settings.Presentation != "whatsapp" {
		t.Fatalf("presentation = %q", sessB.State.Settings.Presentation)
	}
	if sessB.State.Settings.MaxSteps == nil || *sessB.State.Settings.MaxSteps != 12 {
		t.Fatalf("max_steps = %v", sessB.State.Settings.MaxSteps)
	}
	got := buildSettingsPayload(next, "chat")
	if got.Presentation != "whatsapp" || got.Provider != "gemma4" || got.MaxSteps != 12 {
		t.Fatalf("settings in other folder = %+v", got)
	}
	if got.ChainOfThought != "full" {
		t.Fatalf("chain_of_thought = %q", got.ChainOfThought)
	}
}
