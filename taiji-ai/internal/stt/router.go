package stt

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
)

const sttProbeTimeout = 8 * time.Second

// BackendStatus is the live STT resolution snapshot for settings UIs.
type BackendStatus struct {
	ActiveBackend string         `json:"active_backend"`
	Driver        string         `json:"driver,omitempty"`
	Drivers       []DriverOption `json:"drivers,omitempty"`
	Models        []string       `json:"models,omitempty"`
	DriversError  string         `json:"drivers_error,omitempty"`
	Error         string         `json:"error,omitempty"`
	WujiReachable bool           `json:"wuji_reachable"`
}

// ResolveBackend picks the STT backend for cfg.
func ResolveBackend(ctx context.Context, cfg *taijicfg.Config) (string, error) {
	if cfg == nil {
		return "", fmt.Errorf("config not loaded")
	}
	stt := cfg.ResolvedSTT()
	backend := stt.BackendOrDefault()
	var probe wujiProbe
	if backend == "auto" || backend == "wuji" {
		probe = probeWuji(ctx, cfg)
	}
	return resolveBackendWithProbe(cfg, probe)
}

func resolveBackendWithProbe(cfg *taijicfg.Config, probe wujiProbe) (string, error) {
	if cfg == nil {
		return "", fmt.Errorf("config not loaded")
	}
	stt := cfg.ResolvedSTT()
	backend := stt.BackendOrDefault()
	switch backend {
	case "auto":
		if probe.ok {
			return "wuji", nil
		}
		if openaiCompatConfigured(stt) {
			return "openai_compat", nil
		}
		if commandConfigured(stt) {
			return "command", nil
		}
		if probe.err != "" {
			return "", fmt.Errorf("no STT backend available (wuji unavailable: %s)", probe.err)
		}
		return "", fmt.Errorf("no STT backend available")
	case "wuji":
		if !probe.ok {
			return "", fmt.Errorf("wuji unavailable at %s: %s", wujiEndpoint(cfg), probe.err)
		}
		return "wuji", nil
	case "openai_compat":
		if strings.TrimSpace(stt.BaseURL) == "" {
			return "", fmt.Errorf("stt.base_url not configured")
		}
		if env := strings.TrimSpace(stt.APIKeyEnv); env != "" && strings.TrimSpace(os.Getenv(env)) == "" {
			return "", fmt.Errorf("stt.api_key_env %s is empty", env)
		}
		return "openai_compat", nil
	case "command":
		if !commandConfigured(stt) {
			return "", fmt.Errorf("stt.command not configured")
		}
		return "command", nil
	case "browser":
		return "browser", nil
	default:
		return "", fmt.Errorf("unknown stt.backend %q", backend)
	}
}

// Status reports the resolved STT backend and driver availability.
func Status(ctx context.Context, cfg *taijicfg.Config) (BackendStatus, error) {
	out := BackendStatus{ActiveBackend: "none", Drivers: []DriverOption{}}
	if cfg == nil {
		out.Error = "config not loaded"
		return out, fmt.Errorf("config not loaded")
	}
	backendName := cfg.ResolvedSTT().BackendOrDefault()
	var probe wujiProbe
	if backendName == "auto" || backendName == "wuji" {
		probe = probeWuji(ctx, cfg)
		out.WujiReachable = probe.reachable
		out.Drivers = probe.drivers
		out.Driver = probe.driver
		if probe.driver != "" {
			out.Models = ListModels(cfg, probe.driver)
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
		if cfg.ResolvedSTT().BackendOrDefault() == "auto" {
			out.ActiveBackend = "browser"
		} else {
			out.ActiveBackend = "none"
		}
		return out, nil
	}
	out.ActiveBackend = backend
	return out, nil
}

// TranscribeFile routes audio to the resolved STT backend.
func TranscribeFile(ctx context.Context, cfg *taijicfg.Config, audioPath string) (string, error) {
	text, _, _, err := TranscribeFileDetailed(ctx, cfg, audioPath)
	return text, err
}

// TranscribeFileDetailed transcribes audio and reports the backend and driver used.
func TranscribeFileDetailed(ctx context.Context, cfg *taijicfg.Config, audioPath string) (string, string, string, error) {
	if cfg == nil {
		return "", "", "", fmt.Errorf("config not loaded")
	}
	audioPath = strings.TrimSpace(audioPath)
	if audioPath == "" {
		return "", "", "", fmt.Errorf("empty audio path")
	}
	if _, err := os.Stat(audioPath); err != nil {
		return "", "", "", fmt.Errorf("audio file: %w", err)
	}
	sttCfg := cfg.ResolvedSTT()
	if !sttCfg.EnabledOrDefault() {
		return "", "", "", fmt.Errorf("speech input is disabled in settings")
	}
	backendName := cfg.ResolvedSTT().BackendOrDefault()
	var probe wujiProbe
	if backendName == "auto" || backendName == "wuji" {
		probe = probeWuji(ctx, cfg)
	}
	backend, err := resolveBackendWithProbe(cfg, probe)
	if err != nil {
		return "", "", "", err
	}
	wavPath, cleanup, err := EnsureWAV(ctx, audioPath, sttCfg.SampleRate)
	if err != nil {
		return "", backend, "", err
	}
	defer cleanup()
	switch backend {
	case "wuji":
		text, err := transcribeWujiFile(ctx, cfg, wavPath)
		driver := probe.driver
		if driver == "" {
			driver = ResolveDriver(cfg)
		}
		return text, "wuji", driver, err
	case "openai_compat":
		text, err := transcribeOpenAICompat(ctx, cfg, wavPath)
		return text, "openai_compat", strings.TrimSpace(sttCfg.Model), err
	case "command":
		text, err := transcribeCommand(ctx, cfg, wavPath)
		return text, "command", "", err
	case "browser":
		return "", "browser", "", fmt.Errorf("browser STT is client-side")
	default:
		return "", backend, "", fmt.Errorf("no STT backend available")
	}
}

type wujiProbe struct {
	ok        bool
	reachable bool
	driver    string
	drivers   []DriverOption
	err       string
}

var sttProbeCount int

var probeWujiHook func(context.Context, *taijicfg.Config) wujiProbe

func wujiDriverUsable(driver string) bool {
	return !isUndesiredSTTDriver(driver)
}

func probeWuji(ctx context.Context, cfg *taijicfg.Config) wujiProbe {
	sttProbeCount++
	if probeWujiHook != nil {
		return probeWujiHook(ctx, cfg)
	}
	probeCtx := ctx
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		probeCtx, cancel = context.WithTimeout(ctx, sttProbeTimeout)
		defer cancel()
	}
	drivers, err := ListDrivers(probeCtx, cfg)
	if err != nil {
		return wujiProbe{err: err.Error()}
	}
	driver := resolveDriverFromList(cfg, drivers)
	ok := wujiDriverUsable(driver)
	out := wujiProbe{ok: ok, reachable: true, driver: driver, drivers: drivers}
	if !ok {
		out.err = "no speech driver found"
	}
	return out
}

func wujiEndpoint(cfg *taijicfg.Config) string {
	if cfg == nil {
		return ""
	}
	return provider.ResolveTaijiWujiEndpoint(cfg.Root, cfg.Wuji.Endpoint, cfg.Wuji.WujiRoot)
}
