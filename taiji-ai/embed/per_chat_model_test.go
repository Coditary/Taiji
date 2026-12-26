package main

import (
	"os"
	"path/filepath"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/events"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/session"
)

func TestPerChatModelIsolationProjectCreateAndEffortPersistence(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	normalDir := filepath.Join(tmp, "normal")
	projDir := filepath.Join(tmp, "proj-test")
	for _, d := range []string{normalDir, projDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// Global Settings: local / model-A.
	if err := taijicfg.SaveGlobalChat(map[string]any{
		"provider": "local",
		"model":    "model-A",
	}); err != nil {
		t.Fatal(err)
	}

	// Normal folder has no project overrides.
	cfgNormal, err := taijicfg.LoadAt(normalDir, taijicfg.LoadOptions{Local: true})
	if err != nil {
		t.Fatal(err)
	}
	cfgNormal.DefaultProvider = "local"
	cfgNormal.Providers = map[string]taijicfg.ProviderConfig{
		"local": {ProviderID: "llama", Model: "model-A"},
		"cloud": {ProviderID: "openai", Model: "gpt-default"},
	}
	if err := cfgNormal.Save(); err != nil {
		t.Fatal(err)
	}

	// Project Test overrides model to model-B.
	cfgProj, err := taijicfg.LoadAt(projDir, taijicfg.LoadOptions{Local: true})
	if err != nil {
		t.Fatal(err)
	}
	cfgProj.DefaultProvider = "local"
	cfgProj.Providers = map[string]taijicfg.ProviderConfig{
		"local": {ProviderID: "llama", Model: "model-A"},
		"cloud": {ProviderID: "openai", Model: "gpt-default"},
	}
	cfgProj.Project = taijicfg.ProjectOverrides{
		Model: "model-B",
	}
	if err := cfgProj.Save(); err != nil {
		t.Fatal(err)
	}

	// 1. User creates a normal chat -> gets Global default model-A.
	h := &runtimeHandle{cfg: cfgNormal, workDir: normalDir}
	chatNormal, err := session.New(normalDir, "chat-normal", effectiveProjectProvider(cfgNormal), "tui-chat")
	if err != nil {
		t.Fatal(err)
	}
	h.setSession(chatNormal)
	if got := formatModelName(h); got != "model-A" {
		t.Fatalf("normal chat model=%q want model-A", got)
	}
	// User picks reasoning effort "low" in normal chat.
	h.setThinkingLevel("low")
	if err := h.session.Save(); err != nil {
		t.Fatal(err)
	}

	// 2. User clicks + on Project Test -> gets Project default model-B (NOT model-A).
	h.cfg = cfgProj
	h.workDir = projDir
	chatProj, err := session.New(projDir, "chat-proj", effectiveProjectProvider(cfgProj), "tui-chat")
	if err != nil {
		t.Fatal(err)
	}
	h.setSession(chatProj)
	if got := formatModelName(h); got != "model-B" {
		t.Fatalf("project new chat model=%q want model-B", got)
	}
	// Effort from normal chat must NOT bleed into new project chat!
	if got := h.thinkingLevel(); got != "" {
		t.Fatalf("effort leaked into new project chat: got %q want empty", got)
	}

	// 3. In Project chat, manually switch model B -> C and effort -> "high".
	if err := setActiveSessionModel(h, "model-C"); err != nil {
		t.Fatal(err)
	}
	h.setThinkingLevel("high")

	// 4. Switch back to normal chat -> MUST restore model-A and effort "low"!
	h.cfg = cfgNormal
	h.workDir = normalDir
	normalReload, err := session.Load(normalDir, "chat-normal")
	if err != nil {
		t.Fatal(err)
	}
	h.setSession(normalReload)
	if got := formatModelName(h); got != "model-A" {
		t.Fatalf("normal chat model after switch back=%q want model-A", got)
	}
	if got := h.thinkingLevel(); got != "low" {
		t.Fatalf("normal chat effort after switch back=%q want low", got)
	}

	// 5. Switch back to Project chat (simulating restart reload) -> MUST restore model-C and effort "high"!
	h.cfg = cfgProj
	h.workDir = projDir
	projReload, err := session.Load(projDir, "chat-proj")
	if err != nil {
		t.Fatal(err)
	}
	h.setSession(projReload)
	if got := formatModelName(h); got != "model-C" {
		t.Fatalf("project chat model after reload=%q want model-C", got)
	}
	if got := h.thinkingLevel(); got != "high" {
		t.Fatalf("project chat effort after reload=%q want high", got)
	}

	// 6. Settings (Global and Project) must stay untouched by composer switches.
	globalChat, _ := taijicfg.LoadGlobalChat()
	if globalChat["model"] != "model-A" {
		t.Fatalf("GlobalChat model mutated=%v want model-A", globalChat["model"])
	}
	projCfgReload, err := taijicfg.LoadAt(projDir, taijicfg.LoadOptions{Local: true})
	if err != nil {
		t.Fatal(err)
	}
	if projCfgReload.Project.Model != "model-B" {
		t.Fatalf("Project override mutated=%q want model-B", projCfgReload.Project.Model)
	}
}

func TestLegacyChatFallsBackToLastModelInHistoryThenProjectThenGlobal(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	projDir := filepath.Join(tmp, "legacy-proj")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := taijicfg.SaveGlobalChat(map[string]any{
		"provider": "local",
		"model":    "model-global",
	}); err != nil {
		t.Fatal(err)
	}
	cfg, err := taijicfg.LoadAt(projDir, taijicfg.LoadOptions{Local: true})
	if err != nil {
		t.Fatal(err)
	}
	cfg.DefaultProvider = "local"
	cfg.Providers = map[string]taijicfg.ProviderConfig{
		"local": {ProviderID: "llama", Model: "model-global"},
		"cloud": {ProviderID: "openai", Model: "gpt-default"},
	}
	cfg.Project = taijicfg.ProjectOverrides{
		Provider: "cloud",
	}

	// Legacy session with NO settings.model/provider and NO messages yet -> falls back to Project provider's default model.
	sEmpty, err := session.New(projDir, "legacy-empty", "", "tui-chat")
	if err != nil {
		t.Fatal(err)
	}
	h := &runtimeHandle{cfg: cfg, workDir: projDir}
	h.setSession(sEmpty)
	if got := activeProviderID(h); got != "cloud" {
		t.Fatalf("provider-only override got provider=%q want cloud", got)
	}
	if got := formatModelName(h); got != "gpt-default" {
		t.Fatalf("provider-only override got model=%q want gpt-default (not stale global model)", got)
	}

	// Legacy session with event history recording last model used -> uses that model/provider/effort!
	sHist, err := session.New(projDir, "legacy-hist", "", "tui-chat")
	if err != nil {
		t.Fatal(err)
	}
	if err := sHist.Events.Emit(events.Event{
		Type: events.TypeDone,
		Data: map[string]any{
			"provider":       "local",
			"model":          "model-history",
			"thinking_level": "medium",
		},
	}); err != nil {
		t.Fatal(err)
	}
	sHist.State.Messages = append(sHist.State.Messages, provider.Message{Role: "user", Content: "hi"})
	h.setSession(sHist)
	if got := formatModelName(h); got != "model-history" {
		t.Fatalf("legacy chat with history got model=%q want model-history", got)
	}
	if got := h.thinkingLevel(); got != "medium" {
		t.Fatalf("legacy chat with history got effort=%q want medium", got)
	}
}
