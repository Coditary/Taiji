package config

import "strings"

const (
	DefaultCallSilenceMS      = 700
	MinCallSilenceMS          = 250
	MaxCallSilenceMS          = 3000
	DefaultCallEchoCooldownMS = 550
	MinCallEchoCooldownMS     = 0
	MaxCallEchoCooldownMS     = 2000
)

// CallConfig configures live voice call mode separately from raw STT/TTS backend settings.
type CallConfig struct {
	Enabled        *bool  `yaml:"enabled,omitempty"`
	SilenceMS      int    `yaml:"silence_ms,omitempty"`
	BargeIn        string `yaml:"barge_in,omitempty"` // "auto" | "on" | "off"
	EchoCooldownMS *int   `yaml:"echo_cooldown_ms,omitempty"`
	ToolChime      *bool  `yaml:"tool_chime,omitempty"`
	VoicePrompt    *bool  `yaml:"voice_prompt,omitempty"`
}

// DefaultCallConfig returns built-in defaults for voice call mode.
func DefaultCallConfig() CallConfig {
	enabled := true
	chime := true
	prompt := true
	cooldown := DefaultCallEchoCooldownMS
	return CallConfig{
		Enabled:        &enabled,
		SilenceMS:      DefaultCallSilenceMS,
		BargeIn:        "auto",
		EchoCooldownMS: &cooldown,
		ToolChime:      &chime,
		VoicePrompt:    &prompt,
	}
}

// ResolvedCall merges file config with defaults.
func (c *Config) ResolvedCall() CallConfig {
	out := DefaultCallConfig()
	if c == nil {
		return out
	}
	mergeCall(&out, c.Call)
	return out
}

func mergeCall(dst *CallConfig, src CallConfig) {
	if src.Enabled != nil {
		dst.Enabled = src.Enabled
	}
	if src.SilenceMS > 0 {
		dst.SilenceMS = src.SilenceMS
	}
	if b := strings.ToLower(strings.TrimSpace(src.BargeIn)); b == "auto" || b == "on" || b == "off" {
		dst.BargeIn = b
	}
	if src.EchoCooldownMS != nil {
		v := *src.EchoCooldownMS
		dst.EchoCooldownMS = &v
	}
	if src.ToolChime != nil {
		dst.ToolChime = src.ToolChime
	}
	if src.VoicePrompt != nil {
		dst.VoicePrompt = src.VoicePrompt
	}
}

func (c CallConfig) EnabledOrDefault() bool {
	if c.Enabled == nil {
		return true
	}
	return *c.Enabled
}

func (c CallConfig) BargeInOrDefault() string {
	switch strings.ToLower(strings.TrimSpace(c.BargeIn)) {
	case "on":
		return "on"
	case "off":
		return "off"
	default:
		return "auto"
	}
}

func (c CallConfig) SilenceMSOrDefault() int {
	ms := c.SilenceMS
	if ms <= 0 {
		return DefaultCallSilenceMS
	}
	if ms < MinCallSilenceMS {
		return MinCallSilenceMS
	}
	if ms > MaxCallSilenceMS {
		return MaxCallSilenceMS
	}
	return ms
}

func (c CallConfig) EchoCooldownMSOrDefault() int {
	if c.EchoCooldownMS == nil {
		return DefaultCallEchoCooldownMS
	}
	ms := *c.EchoCooldownMS
	if ms < MinCallEchoCooldownMS {
		return MinCallEchoCooldownMS
	}
	if ms > MaxCallEchoCooldownMS {
		return MaxCallEchoCooldownMS
	}
	return ms
}

func (c CallConfig) ToolChimeOrDefault() bool {
	if c.ToolChime == nil {
		return true
	}
	return *c.ToolChime
}

func (c CallConfig) VoicePromptOrDefault() bool {
	if c.VoicePrompt == nil {
		return true
	}
	return *c.VoicePrompt
}
