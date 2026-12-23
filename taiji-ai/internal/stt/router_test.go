package stt

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
)

func unreachableWujiConfig(t *testing.T) *taijicfg.Config {
	t.Helper()
	root := t.TempDir()
	bad := filepath.Join(root, "no-wuji")
	t.Setenv("WUJI_ROOT", bad)
	return &taijicfg.Config{
		Root: root,
		Wuji: taijicfg.WujiConfig{Endpoint: "127.0.0.1:1", WujiRoot: bad},
	}
}

func TestResolveBackendAutoFallsBackToOpenAICompat(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"text": "from-http"})
	}))
	defer srv.Close()

	cfg := unreachableWujiConfig(t)
	cfg.STT.Backend = "auto"
	cfg.STT.BaseURL = srv.URL + "/v1"
	cfg.STT.Model = "whisper-1"

	got, err := ResolveBackend(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got != "openai_compat" {
		t.Fatalf("backend=%q want openai_compat", got)
	}

	audio := writeTempAudio(t, "a.wav", []byte("RIFF"))
	text, err := TranscribeFile(context.Background(), cfg, audio)
	if err != nil {
		t.Fatal(err)
	}
	if text != "from-http" {
		t.Fatalf("text=%q", text)
	}
}

func TestResolveBackendAutoFallsBackToCommand(t *testing.T) {
	helper := writeSTTHelper(t, `echo command-ok`)
	cfg := unreachableWujiConfig(t)
	cfg.STT.Backend = "auto"
	cfg.STT.Command = helper

	got, err := ResolveBackend(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got != "command" {
		t.Fatalf("backend=%q want command", got)
	}

	audio := writeTempAudio(t, "a.wav", []byte("RIFF"))
	text, err := TranscribeFile(context.Background(), cfg, audio)
	if err != nil {
		t.Fatal(err)
	}
	if text != "command-ok" {
		t.Fatalf("text=%q", text)
	}
}

func TestResolveBackendExplicitModeDoesNotFallBack(t *testing.T) {
	helper := writeSTTHelper(t, `echo should-not-run`)
	cfg := unreachableWujiConfig(t)
	cfg.STT.Backend = "wuji"
	cfg.STT.Command = helper
	cfg.STT.BaseURL = "http://127.0.0.1:9/v1"

	_, err := ResolveBackend(context.Background(), cfg)
	if err == nil {
		t.Fatal("explicit wuji should fail when unreachable")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "wuji") {
		t.Fatalf("error=%v", err)
	}

	cfg.STT.Backend = "openai_compat"
	cfg.STT.BaseURL = ""
	_, err = ResolveBackend(context.Background(), cfg)
	if err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("explicit openai_compat missing url: %v", err)
	}

	cfg.STT.Backend = "command"
	cfg.STT.Command = ""
	_, err = ResolveBackend(context.Background(), cfg)
	if err == nil || !strings.Contains(err.Error(), "command") {
		t.Fatalf("explicit command missing: %v", err)
	}
}

func TestStatusProbesWujiOnce(t *testing.T) {
	cfg := unreachableWujiConfig(t)
	cfg.STT.Backend = "auto"
	cfg.STT.Command = writeSTTHelper(t, `echo ok`)

	sttProbeCount = 0
	if _, err := Status(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if sttProbeCount != 1 {
		t.Fatalf("Status probed Wuji %d times, want 1", sttProbeCount)
	}

	cfg.STT.Backend = "wuji"
	sttProbeCount = 0
	if _, err := Status(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if sttProbeCount != 1 {
		t.Fatalf("explicit wuji Status probed %d times, want 1", sttProbeCount)
	}
}

func TestStatusSkipsWujiProbeForExplicitNonWujiBackends(t *testing.T) {
	cfg := unreachableWujiConfig(t)
	cfg.STT.BaseURL = "http://127.0.0.1:9/v1"
	cfg.STT.Command = writeSTTHelper(t, `echo ok`)

	for _, backend := range []string{"openai_compat", "command", "browser"} {
		cfg.STT.Backend = backend
		sttProbeCount = 0
		st, err := Status(context.Background(), cfg)
		if err != nil {
			t.Fatalf("%s: %v", backend, err)
		}
		if sttProbeCount != 0 {
			t.Fatalf("%s probed Wuji %d times, want 0", backend, sttProbeCount)
		}
		if st.ActiveBackend != backend {
			t.Fatalf("%s active=%q", backend, st.ActiveBackend)
		}
	}
}

func TestResolveDriverPrefersCapabilitySTTAndDedicatedDrivers(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".wuji"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfgYAML := "capability_drivers:\n    text: llama\n    stt: whisper\n"
	if err := os.WriteFile(filepath.Join(root, ".wuji", "config.yaml"), []byte(cfgYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WUJI_ROOT", root)

	cfg := &taijicfg.Config{Root: root, Wuji: taijicfg.WujiConfig{WujiRoot: root}}
	got := resolveDriverFromList(cfg, []DriverOption{
		{ID: "llama", Name: "Llama"},
		{ID: "whisper", Name: "Whisper"},
	})
	if got != "whisper" {
		t.Fatalf("capability stt driver = %q, want whisper", got)
	}

	cfgYAML = "capability_drivers:\n    text: llama\n"
	if err := os.WriteFile(filepath.Join(root, ".wuji", "config.yaml"), []byte(cfgYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	got = resolveDriverFromList(cfg, []DriverOption{
		{ID: "llama", Name: "Llama"},
		{ID: "whisper", Name: "Whisper"},
	})
	if got != "whisper" {
		t.Fatalf("dedicated driver = %q, want whisper over text capability llama", got)
	}
}

func TestWujiDriverUsableRequiresResolvedDriver(t *testing.T) {
	if !wujiDriverUsable("llama") {
		t.Fatal("llama should be usable")
	}
	if !wujiDriverUsable("whisper") {
		t.Fatal("whisper should be usable")
	}
	if wujiDriverUsable("") {
		t.Fatal("empty driver is not usable")
	}
	if wujiDriverUsable("dummy") {
		t.Fatal("dummy driver is not usable")
	}
}

func TestResolveBackendAutoFallsBackWhenWujiDriverUnusable(t *testing.T) {
	helper := writeSTTHelper(t, `echo fallback-command`)
	cfg := unreachableWujiConfig(t)
	cfg.STT.Backend = "auto"
	cfg.STT.Command = helper
	cfg.STT.Driver = "dummy"

	orig := probeWujiHook
	probeWujiHook = func(context.Context, *taijicfg.Config) wujiProbe {
		return wujiProbe{reachable: true, driver: "dummy", drivers: []DriverOption{{ID: "dummy", Name: "dummy"}}, ok: wujiDriverUsable("dummy")}
	}
	defer func() { probeWujiHook = orig }()

	got, err := ResolveBackend(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got != "command" {
		t.Fatalf("backend=%q want command", got)
	}

	cfg.STT.Command = ""
	cfg.STT.BaseURL = "http://127.0.0.1:9/v1"
	got, err = ResolveBackend(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got != "openai_compat" {
		t.Fatalf("backend=%q want openai_compat", got)
	}
}

func TestStatusReportsResolvedBackendAndDriverError(t *testing.T) {
	helper := writeSTTHelper(t, `echo ok`)
	cfg := unreachableWujiConfig(t)
	cfg.STT.Backend = "auto"
	cfg.STT.Command = helper

	st, err := Status(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if st.ActiveBackend != "command" {
		t.Fatalf("active=%q", st.ActiveBackend)
	}

	cfg.STT.Backend = "browser"
	st, err = Status(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if st.ActiveBackend != "browser" {
		t.Fatalf("browser active=%q", st.ActiveBackend)
	}

	cfg.STT.Backend = "wuji"
	st, err = Status(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if st.ActiveBackend != "none" && st.ActiveBackend != "wuji" {
		t.Fatalf("wuji status backend=%q", st.ActiveBackend)
	}
	if st.DriversError == "" && st.Error == "" {
		t.Fatal("expected wuji/driver error in status")
	}
}
