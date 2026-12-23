package config

import "testing"

func TestDefaultTTSConfigBackendAuto(t *testing.T) {
	got := DefaultTTSConfig()
	if got.BackendOrDefault() != "auto" {
		t.Fatalf("backend=%q, want auto", got.Backend)
	}
	if !got.EnabledOrDefault() {
		t.Fatal("TTS should be enabled by default")
	}
	if got.SpeedOrDefault() != 1.0 {
		t.Fatalf("speed=%v, want 1.0", got.SpeedOrDefault())
	}
}

func TestResolvedTTSMergesFields(t *testing.T) {
	enabled := false
	cfg := &Config{
		TTS: TTSConfig{
			Enabled:  &enabled,
			Backend:  "wuji",
			Driver:   "espeak",
			Voice:    "de",
			Language: "de",
			Speed:    1.25,
		},
	}
	got := cfg.ResolvedTTS()
	if got.EnabledOrDefault() {
		t.Fatal("expected TTS disabled")
	}
	if got.Backend != "wuji" || got.Driver != "espeak" || got.Voice != "de" || got.Speed != 1.25 {
		t.Fatalf("unexpected resolved tts: %+v", got)
	}
}

func TestSaveGlobalUserTTSRoundTrip(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	tts := TTSConfig{
		Backend:   "openai_compat",
		BaseURL:   "http://127.0.0.1:8880/v1",
		APIKeyEnv: "KOKORO_API_KEY",
		Voice:     "af_heart",
		Language:  "en",
		Speed:     1.1,
	}
	if err := SaveGlobalUserTTS(tts); err != nil {
		t.Fatalf("SaveGlobalUserTTS: %v", err)
	}
	loaded := &Config{}
	applyGlobalUserPrefs(loaded)
	if loaded.TTS.Backend != "openai_compat" || loaded.TTS.Voice != "af_heart" || loaded.TTS.APIKeyEnv != "KOKORO_API_KEY" {
		t.Fatalf("reloaded tts=%+v", loaded.TTS)
	}
}
