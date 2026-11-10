package main

import (
	"path/filepath"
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
