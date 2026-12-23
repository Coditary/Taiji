package config

import "strings"

// TTSConfig configures text-to-speech backends (Wuji, OpenAI-compatible HTTP, local command, browser).
type TTSConfig struct {
	Enabled   *bool   `yaml:"enabled,omitempty"`
	Backend   string  `yaml:"backend,omitempty"` // "auto" | "wuji" | "openai_compat" | "command" | "browser"
	Driver    string  `yaml:"driver,omitempty"`
	Model     string  `yaml:"model,omitempty"`
	Voice     string  `yaml:"voice,omitempty"`
	Language  string  `yaml:"language,omitempty"`
	Speed     float32 `yaml:"speed,omitempty"`
	BaseURL   string  `yaml:"base_url,omitempty"`
	APIKeyEnv string  `yaml:"api_key_env,omitempty"`
	Command   string  `yaml:"command,omitempty"`
}

// DefaultTTSConfig returns built-in TTS defaults.
func DefaultTTSConfig() TTSConfig {
	enabled := true
	return TTSConfig{
		Enabled:  &enabled,
		Backend:  "auto",
		Language: "auto",
		Speed:    1.0,
	}
}

// ResolvedTTS merges file config with defaults.
func (c *Config) ResolvedTTS() TTSConfig {
	out := DefaultTTSConfig()
	if c == nil {
		return out
	}
	mergeTTS(&out, c.TTS)
	return out
}

func mergeTTS(dst *TTSConfig, src TTSConfig) {
	if src.Enabled != nil {
		dst.Enabled = src.Enabled
	}
	if strings.TrimSpace(src.Backend) != "" {
		dst.Backend = strings.TrimSpace(src.Backend)
	}
	if strings.TrimSpace(src.Driver) != "" {
		dst.Driver = strings.TrimSpace(src.Driver)
	}
	if strings.TrimSpace(src.Model) != "" {
		dst.Model = strings.TrimSpace(src.Model)
	}
	if strings.TrimSpace(src.Voice) != "" {
		dst.Voice = strings.TrimSpace(src.Voice)
	}
	if strings.TrimSpace(src.Language) != "" {
		dst.Language = strings.TrimSpace(src.Language)
	}
	if src.Speed > 0 {
		dst.Speed = src.Speed
	}
	if strings.TrimSpace(src.BaseURL) != "" {
		dst.BaseURL = strings.TrimSpace(src.BaseURL)
	}
	if strings.TrimSpace(src.APIKeyEnv) != "" {
		dst.APIKeyEnv = strings.TrimSpace(src.APIKeyEnv)
	}
	if strings.TrimSpace(src.Command) != "" {
		dst.Command = strings.TrimSpace(src.Command)
	}
}

// BackendOrDefault returns the configured TTS backend, defaulting to auto.
func (t TTSConfig) BackendOrDefault() string {
	if b := strings.TrimSpace(t.Backend); b != "" {
		return b
	}
	return "auto"
}

func (t TTSConfig) EnabledOrDefault() bool {
	if t.Enabled == nil {
		return true
	}
	return *t.Enabled
}

func (t TTSConfig) SpeedOrDefault() float32 {
	if t.Speed <= 0 {
		return 1.0
	}
	if t.Speed < 0.5 {
		return 0.5
	}
	if t.Speed > 2.5 {
		return 2.5
	}
	return t.Speed
}
