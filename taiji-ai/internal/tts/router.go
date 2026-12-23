package tts

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	taijicfg "github.com/coditary/taiji/internal/config"
)

const ttsProbeTimeout = 8 * time.Second

// BackendStatus is the live TTS resolution snapshot for settings UIs.
type BackendStatus struct {
	ActiveBackend string         `json:"active_backend"`
	Driver        string         `json:"driver,omitempty"`
	Drivers       []DriverOption `json:"drivers,omitempty"`
	Models        []string       `json:"models,omitempty"`
	Voices        []string       `json:"voices,omitempty"`
	DriversError  string         `json:"drivers_error,omitempty"`
	Error         string         `json:"error,omitempty"`
	WujiReachable bool           `json:"wuji_reachable"`
}

// SynthResult holds synthesized speech audio and metadata.
type SynthResult struct {
	Audio       []byte
	ContentType string
	Format      string
	Backend     string
	Driver      string
	Script      string
}

type wujiProbe struct {
	ok        bool
	reachable bool
	driver    string
	drivers   []DriverOption
	err       string
}

var probeWujiHook func(context.Context, *taijicfg.Config) wujiProbe

func probeWuji(ctx context.Context, cfg *taijicfg.Config) wujiProbe {
	if probeWujiHook != nil {
		return probeWujiHook(ctx, cfg)
	}
	probeCtx := ctx
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		probeCtx, cancel = context.WithTimeout(ctx, ttsProbeTimeout)
		defer cancel()
	}
	drivers, err := ListDrivers(probeCtx, cfg)
	if err != nil {
		return wujiProbe{err: err.Error()}
	}
	drv := resolveDriverFromList(cfg, drivers)
	ok := !isUndesiredTTSDriver(drv)
	out := wujiProbe{ok: ok, reachable: true, driver: drv, drivers: drivers}
	if !ok {
		out.err = "no TTS driver found"
	}
	return out
}

func resolveBackendWithProbe(cfg *taijicfg.Config, probe wujiProbe) (string, error) {
	if cfg == nil {
		return "", fmt.Errorf("config not loaded")
	}
	ttsCfg := cfg.ResolvedTTS()
	backend := ttsCfg.BackendOrDefault()
	switch backend {
	case "auto":
		if probe.ok {
			return "wuji", nil
		}
		if openaiCompatConfigured(ttsCfg) {
			return "openai_compat", nil
		}
		if commandConfigured(ttsCfg) {
			return "command", nil
		}
		if probe.err != "" {
			return "", fmt.Errorf("no TTS backend available (wuji unavailable: %s)", probe.err)
		}
		return "", fmt.Errorf("no TTS backend available")
	case "wuji":
		if !probe.ok {
			return "", fmt.Errorf("wuji TTS unavailable: %s", probe.err)
		}
		return "wuji", nil
	case "openai_compat":
		if strings.TrimSpace(ttsCfg.BaseURL) == "" {
			return "", fmt.Errorf("tts.base_url not configured")
		}
		if env := strings.TrimSpace(ttsCfg.APIKeyEnv); env != "" && strings.TrimSpace(os.Getenv(env)) == "" {
			return "", fmt.Errorf("tts.api_key_env %s is empty", env)
		}
		return "openai_compat", nil
	case "command":
		if !commandConfigured(ttsCfg) {
			return "", fmt.Errorf("tts.command not configured")
		}
		return "command", nil
	case "browser":
		return "browser", nil
	default:
		return "", fmt.Errorf("unknown tts.backend %q", backend)
	}
}

// Status reports the resolved TTS backend and driver availability.
func Status(ctx context.Context, cfg *taijicfg.Config) (BackendStatus, error) {
	out := BackendStatus{ActiveBackend: "none", Drivers: []DriverOption{}}
	if cfg == nil {
		out.Error = "config not loaded"
		return out, fmt.Errorf("config not loaded")
	}
	backendName := cfg.ResolvedTTS().BackendOrDefault()
	var probe wujiProbe
	if backendName == "auto" || backendName == "wuji" {
		probe = probeWuji(ctx, cfg)
		out.WujiReachable = probe.reachable
		out.Drivers = probe.drivers
		out.Driver = probe.driver
		if probe.driver != "" {
			out.Models = ListModels(cfg, probe.driver)
			out.Voices = ListVoices(cfg, probe.driver)
		}
		if probe.err != "" {
			out.DriversError = probe.err
		}
	}
	if out.Drivers == nil {
		out.Drivers = []DriverOption{}
	}
	backend, err := resolveBackendWithProbe(cfg, probe)
	if err != nil {
		out.Error = err.Error()
		if backendName == "auto" {
			out.ActiveBackend = "browser"
		} else {
			out.ActiveBackend = "none"
		}
		return out, nil
	}
	out.ActiveBackend = backend
	return out, nil
}

// Synthesize cleans markdown into a spoken script and synthesizes speech via the resolved backend.
func Synthesize(ctx context.Context, cfg *taijicfg.Config, markdown string) (SynthResult, error) {
	if cfg == nil {
		return SynthResult{}, fmt.Errorf("config not loaded")
	}
	ttsCfg := cfg.ResolvedTTS()
	if !ttsCfg.EnabledOrDefault() {
		return SynthResult{}, fmt.Errorf("text-to-speech is disabled in settings")
	}
	script := ToSpokenScript(markdown, ttsCfg.Language)
	if script == "" {
		return SynthResult{}, fmt.Errorf("nothing to read aloud")
	}
	backendName := ttsCfg.BackendOrDefault()
	var probe wujiProbe
	if backendName == "auto" || backendName == "wuji" {
		probe = probeWuji(ctx, cfg)
	}
	backend, err := resolveBackendWithProbe(cfg, probe)
	if err != nil {
		return SynthResult{Script: script}, err
	}
	switch backend {
	case "wuji":
		audio, ct, fmtName, err := synthesizeWuji(ctx, cfg, probe.driver, script)
		return SynthResult{Audio: audio, ContentType: ct, Format: fmtName, Backend: "wuji", Driver: probe.driver, Script: script}, err
	case "openai_compat":
		audio, ct, fmtName, err := synthesizeOpenAICompat(ctx, cfg, script)
		return SynthResult{Audio: audio, ContentType: ct, Format: fmtName, Backend: "openai_compat", Driver: strings.TrimSpace(ttsCfg.Model), Script: script}, err
	case "command":
		audio, ct, fmtName, err := synthesizeCommand(ctx, cfg, script)
		return SynthResult{Audio: audio, ContentType: ct, Format: fmtName, Backend: "command", Script: script}, err
	case "browser":
		return SynthResult{Backend: "browser", Script: script}, nil
	default:
		return SynthResult{Script: script}, fmt.Errorf("no TTS backend available")
	}
}
