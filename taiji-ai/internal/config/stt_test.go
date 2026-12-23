package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultSTTConfigBackendAuto(t *testing.T) {
	got := DefaultSTTConfig()
	if got.Backend != "auto" {
		t.Fatalf("default backend=%q want auto", got.Backend)
	}
	if !got.EnabledOrDefault() {
		t.Fatal("STT should be enabled by default")
	}
}

func TestResolvedSTTDefaultsBackendWhenEmpty(t *testing.T) {
	cfg := &Config{}
	got := cfg.ResolvedSTT()
	if got.Backend != "auto" {
		t.Fatalf("resolved empty backend=%q want auto", got.Backend)
	}

	cfg.STT.Backend = "openai_compat"
	cfg.STT.BaseURL = "http://127.0.0.1:8080/v1"
	got = cfg.ResolvedSTT()
	if got.Backend != "openai_compat" {
		t.Fatalf("explicit backend=%q", got.Backend)
	}
	if got.BaseURL != "http://127.0.0.1:8080/v1" {
		t.Fatalf("base_url=%q", got.BaseURL)
	}
}

func TestMergeSTTCopiesManualBackendFields(t *testing.T) {
	dst := DefaultSTTConfig()
	mergeSTT(&dst, STTConfig{
		Backend:   "command",
		Command:   "whisper-cli -f {audio} -l {language}",
		APIKeyEnv: "OPENAI_API_KEY",
		BaseURL:   "https://api.openai.com/v1",
		Model:     "whisper-1",
	})
	if dst.Backend != "command" {
		t.Fatalf("backend=%q", dst.Backend)
	}
	if dst.Command != "whisper-cli -f {audio} -l {language}" {
		t.Fatalf("command=%q", dst.Command)
	}
	if dst.APIKeyEnv != "OPENAI_API_KEY" {
		t.Fatalf("api_key_env=%q", dst.APIKeyEnv)
	}
	if dst.BaseURL != "https://api.openai.com/v1" {
		t.Fatalf("base_url=%q", dst.BaseURL)
	}
	if dst.Model != "whisper-1" {
		t.Fatalf("model=%q", dst.Model)
	}

	mergeSTT(&dst, STTConfig{Backend: "  wuji  ", BaseURL: "  http://localhost:9000/v1  "})
	if dst.Backend != "wuji" {
		t.Fatalf("trimmed backend=%q", dst.Backend)
	}
	if dst.BaseURL != "http://localhost:9000/v1" {
		t.Fatalf("trimmed base_url=%q", dst.BaseURL)
	}
}

func TestMergeSTTIgnoresBlankBackendFields(t *testing.T) {
	dst := DefaultSTTConfig()
	dst.Backend = "openai_compat"
	dst.Command = "keep-me"
	mergeSTT(&dst, STTConfig{Backend: "   ", Command: "", BaseURL: "\t"})
	if dst.Backend != "openai_compat" {
		t.Fatalf("blank backend overwrote: %q", dst.Backend)
	}
	if dst.Command != "keep-me" {
		t.Fatalf("blank command overwrote: %q", dst.Command)
	}
}

func TestSaveGlobalUserPrefsPersistsSTTBackend(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	stt := STTConfig{
		Backend:   "openai_compat",
		BaseURL:   "http://127.0.0.1:8080/v1",
		APIKeyEnv: "GROQ_API_KEY",
		Command:   "whisper-cli -f {audio}",
		Model:     "whisper-large",
	}
	if err := SaveGlobalUserPrefs(UIConfig{Theme: "dark"}, stt); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(GlobalConfigDir(), configFile)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	body := string(raw)
	for _, want := range []string{"openai_compat", "http://127.0.0.1:8080/v1", "GROQ_API_KEY", "whisper-cli", "whisper-large"} {
		if !strings.Contains(body, want) {
			t.Fatalf("saved config missing %q: %s", want, body)
		}
	}

	loaded := loadGlobalFileConfig()
	if loaded == nil {
		t.Fatal("global config not loaded")
	}
	if loaded.STT.Backend != "openai_compat" || loaded.STT.APIKeyEnv != "GROQ_API_KEY" {
		t.Fatalf("reloaded stt=%+v", loaded.STT)
	}
}
