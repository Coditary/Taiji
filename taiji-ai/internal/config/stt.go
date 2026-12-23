package config

import "strings"

// STTConfig configures speech-to-text backends (Wuji, OpenAI-compatible HTTP, local command, browser).
type STTConfig struct {
	Enabled       *bool   `yaml:"enabled,omitempty"`
	Backend       string  `yaml:"backend,omitempty"` // "auto" | "wuji" | "openai_compat" | "command" | "browser"
	Driver        string  `yaml:"driver,omitempty"`
	Model         string  `yaml:"model,omitempty"`
	Language      string  `yaml:"language,omitempty"`
	IndicatorMode string  `yaml:"indicator_mode,omitempty"` // "visual" | "text"
	Quality       string  `yaml:"quality,omitempty"`
	TrimSilence   *bool   `yaml:"trim_silence,omitempty"`
	SilenceLevel  float32 `yaml:"silence_level,omitempty"`
	CaptureDevice string  `yaml:"capture_device,omitempty"`
	SampleRate    int     `yaml:"sample_rate,omitempty"`
	BaseURL       string  `yaml:"base_url,omitempty"`
	APIKeyEnv     string  `yaml:"api_key_env,omitempty"`
	Command       string  `yaml:"command,omitempty"`
}

// DefaultSTTConfig returns built-in STT defaults.
func DefaultSTTConfig() STTConfig {
	enabled := true
	return STTConfig{
		Enabled:       &enabled,
		Backend:       "auto",
		Language:      "auto",
		IndicatorMode: "visual",
		CaptureDevice: "default",
		SampleRate:    16000,
	}
}

// ResolvedSTT merges file config with defaults.
func (c *Config) ResolvedSTT() STTConfig {
	out := DefaultSTTConfig()
	if c == nil {
		return out
	}
	mergeSTT(&out, c.STT)
	return out
}

func mergeSTT(dst *STTConfig, src STTConfig) {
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
	if strings.TrimSpace(src.Language) != "" {
		dst.Language = strings.TrimSpace(src.Language)
	}
	if strings.TrimSpace(src.IndicatorMode) != "" {
		dst.IndicatorMode = strings.TrimSpace(src.IndicatorMode)
	}
	if strings.TrimSpace(src.Quality) != "" {
		dst.Quality = strings.TrimSpace(src.Quality)
	}
	if src.TrimSilence != nil {
		dst.TrimSilence = src.TrimSilence
	}
	if src.SilenceLevel > 0 {
		dst.SilenceLevel = src.SilenceLevel
	}
	if strings.TrimSpace(src.CaptureDevice) != "" {
		dst.CaptureDevice = strings.TrimSpace(src.CaptureDevice)
	}
	if src.SampleRate > 0 {
		dst.SampleRate = src.SampleRate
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

// BackendOrDefault returns the configured STT backend, defaulting to auto.
func (s STTConfig) BackendOrDefault() string {
	if b := strings.TrimSpace(s.Backend); b != "" {
		return b
	}
	return "auto"
}

func (s STTConfig) EnabledOrDefault() bool {
	if s.Enabled == nil {
		return true
	}
	return *s.Enabled
}

func (s STTConfig) TrimSilenceOrDefault() bool {
	if s.TrimSilence == nil {
		return false
	}
	return *s.TrimSilence
}

// IndicatorModeOrDefault returns "text" or "visual" (defaulting to "visual").
func (s STTConfig) IndicatorModeOrDefault() string {
	if strings.EqualFold(strings.TrimSpace(s.IndicatorMode), "text") {
		return "text"
	}
	return "visual"
}
