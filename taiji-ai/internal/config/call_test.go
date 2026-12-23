package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultCallConfig(t *testing.T) {
	c := DefaultCallConfig()
	if !c.EnabledOrDefault() {
		t.Fatal("expected call enabled by default")
	}
	if !c.ToolChimeOrDefault() {
		t.Fatal("expected tool chime enabled by default")
	}
	if !c.VoicePromptOrDefault() {
		t.Fatal("expected voice prompt enabled by default")
	}
	if got := c.BargeInOrDefault(); got != "auto" {
		t.Fatalf("expected barge_in auto, got %q", got)
	}
	if got := c.SilenceMSOrDefault(); got != 700 {
		t.Fatalf("expected silence_ms 700, got %d", got)
	}
	if got := c.EchoCooldownMSOrDefault(); got != 550 {
		t.Fatalf("expected echo_cooldown_ms 550, got %d", got)
	}
}

func TestCallConfigClampingAndMerge(t *testing.T) {
	disabled := false
	chimeOff := false
	promptOff := false
	highCooldown := 5000
	cfg := &Config{
		Call: CallConfig{
			Enabled:        &disabled,
			BargeIn:        "on",
			SilenceMS:      100, // clamps up to 250
			EchoCooldownMS: &highCooldown, // clamps down to 2000
			ToolChime:      &chimeOff,
			VoicePrompt:    &promptOff,
		},
	}
	r := cfg.ResolvedCall()
	if r.EnabledOrDefault() {
		t.Fatal("expected Enabled=false")
	}
	if r.BargeInOrDefault() != "on" {
		t.Fatalf("expected BargeIn=on, got %q", r.BargeInOrDefault())
	}
	if r.SilenceMSOrDefault() != 250 {
		t.Fatalf("expected clamped SilenceMS=250, got %d", r.SilenceMSOrDefault())
	}
	if r.EchoCooldownMSOrDefault() != 2000 {
		t.Fatalf("expected clamped EchoCooldownMS=2000, got %d", r.EchoCooldownMSOrDefault())
	}
	if r.ToolChimeOrDefault() {
		t.Fatal("expected ToolChime=false")
	}
	if r.VoicePromptOrDefault() {
		t.Fatal("expected VoicePrompt=false")
	}
}

func TestSaveGlobalUserCallRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)
	t.Setenv("HOME", tmp)

	enabled := false
	chime := false
	prompt := true
	cooldown := 900
	callCfg := CallConfig{
		Enabled:        &enabled,
		BargeIn:        "off",
		SilenceMS:      1100,
		EchoCooldownMS: &cooldown,
		ToolChime:      &chime,
		VoicePrompt:    &prompt,
	}
	if err := SaveGlobalUserCall(callCfg); err != nil {
		t.Fatalf("SaveGlobalUserCall: %v", err)
	}
	projectDir := filepath.Join(tmp, "project")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadAt(projectDir, LoadOptions{})
	if err != nil {
		t.Fatalf("LoadAt: %v", err)
	}
	got := loaded.ResolvedCall()
	if got.EnabledOrDefault() {
		t.Fatal("expected call enabled=false after reload")
	}
	if got.BargeInOrDefault() != "off" {
		t.Fatalf("expected barge_in=off, got %q", got.BargeInOrDefault())
	}
	if got.SilenceMSOrDefault() != 1100 {
		t.Fatalf("expected silence_ms=1100, got %d", got.SilenceMSOrDefault())
	}
	if got.EchoCooldownMSOrDefault() != 900 {
		t.Fatalf("expected echo_cooldown_ms=900, got %d", got.EchoCooldownMSOrDefault())
	}
	if got.ToolChimeOrDefault() {
		t.Fatal("expected tool_chime=false")
	}
	if !got.VoicePromptOrDefault() {
		t.Fatal("expected voice_prompt=true")
	}
}
