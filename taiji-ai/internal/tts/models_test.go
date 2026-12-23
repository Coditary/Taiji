package tts

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
)

func TestListModelsScansPluginModelsDirAutomatically(t *testing.T) {
	pluginsDir := t.TempDir()
	t.Setenv("WUJI_PLUGINS_DIR", pluginsDir)
	modelDir := filepath.Join(pluginsDir, "my-tts", "models")
	if err := os.MkdirAll(modelDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginsDir, "my-tts", "reqpack.lua"), []byte(`return { driver = { capabilities = { "audio" }, audio_tasks = { "text-to-speech" } } }`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modelDir, "de_DE-thorsten-high.onnx"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modelDir, "de_DE-thorsten-high.onnx.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := ListModels(&taijicfg.Config{Root: t.TempDir()}, "my-tts")
	if !slices.Contains(got, "de_DE-thorsten-high.onnx") {
		t.Fatalf("missing onnx model: %#v", got)
	}
	if slices.Contains(got, "de_DE-thorsten-high.onnx.json") {
		t.Fatalf("sidecar json should be excluded: %#v", got)
	}
}

func TestListVoicesDetectsEspeakVoices(t *testing.T) {
	if _, err := exec.LookPath("espeak-ng"); err != nil {
		t.Skip("espeak-ng not installed")
	}
	got := ListVoices(&taijicfg.Config{Root: t.TempDir()}, "espeak")
	if !slices.Contains(got, "de") || !slices.Contains(got, "en-us") {
		t.Fatalf("expected de and en-us in espeak voices, got %d voices: %v", len(got), got)
	}
}
