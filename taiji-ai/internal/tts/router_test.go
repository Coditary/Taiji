package tts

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

func TestSynthesizeOpenAICompatCleansMarkdown(t *testing.T) {
	var received map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/speech" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Fatalf("decode: %v", err)
		}
		w.Header().Set("Content-Type", "audio/wav")
		_, _ = w.Write([]byte("RIFFFAKEWAV"))
	}))
	defer srv.Close()

	cfg := &taijicfg.Config{
		TTS: taijicfg.TTSConfig{
			Backend:  "openai_compat",
			BaseURL:  srv.URL + "/v1",
			Voice:    "de_female",
			Language: "de",
			Speed:    1.2,
		},
	}
	res, err := Synthesize(context.Background(), cfg, "**Hallo** [Welt](https://example.com)!")
	if err != nil {
		t.Fatalf("Synthesize: %v", err)
	}
	if res.Backend != "openai_compat" || string(res.Audio) != "RIFFFAKEWAV" {
		t.Fatalf("unexpected result: %+v", res)
	}
	input, _ := received["input"].(string)
	if strings.Contains(input, "**") || strings.Contains(input, "https://") {
		t.Fatalf("markdown leaked to TTS: %q", input)
	}
	if !strings.Contains(input, "Hallo Welt!") {
		t.Fatalf("unexpected spoken script: %q", input)
	}
}

func TestSynthesizeCommandWritesOutputFile(t *testing.T) {
	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "mock-tts.sh")
	if err := os.WriteFile(scriptPath, []byte("#!/bin/sh\nprintf 'RIFF%s' \"$1\" > \"$2\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := &taijicfg.Config{
		TTS: taijicfg.TTSConfig{
			Backend: "command",
			Command: scriptPath + " {text} {output}",
		},
	}
	res, err := Synthesize(context.Background(), cfg, "# Titel\nHallo Welt")
	if err != nil {
		t.Fatalf("Synthesize: %v", err)
	}
	if !strings.HasPrefix(string(res.Audio), "RIFFTitel. Hallo Welt") {
		t.Fatalf("unexpected audio payload: %q", string(res.Audio))
	}
}

func TestStatusFallsBackToBrowserWhenAutoAndNoWuji(t *testing.T) {
	prev := probeWujiHook
	probeWujiHook = func(context.Context, *taijicfg.Config) wujiProbe {
		return wujiProbe{err: "offline"}
	}
	defer func() { probeWujiHook = prev }()

	cfg := &taijicfg.Config{TTS: taijicfg.TTSConfig{Backend: "auto"}}
	st, err := Status(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if st.ActiveBackend != "browser" {
		t.Fatalf("ActiveBackend=%q, want browser", st.ActiveBackend)
	}
}
