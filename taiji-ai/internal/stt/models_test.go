package stt

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
)

func TestListDriverModelsScansModelsDirAndIncludesDefaults(t *testing.T) {
	wujiRoot := t.TempDir()
	modelsDir := filepath.Join(wujiRoot, "models")
	if err := os.MkdirAll(modelsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ggml-small-q5_1.bin", "ggml-base.bin", "ggml-tiny.bin", "README.md", ".hidden.bin"} {
		if err := os.WriteFile(filepath.Join(modelsDir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(modelsDir, "subdir.bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(wujiRoot, ".wuji"), 0o755); err != nil {
		t.Fatal(err)
	}
	wujiYAML := "drivers:\n  whisper:\n    models_dir: " + modelsDir + "\n    default_model: ggml-base.bin\n"
	if err := os.WriteFile(filepath.Join(wujiRoot, ".wuji", "config.yaml"), []byte(wujiYAML), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := &taijicfg.Config{
		Root: t.TempDir(),
		Wuji: taijicfg.WujiConfig{WujiRoot: wujiRoot},
		STT:  taijicfg.STTConfig{Driver: "whisper", Model: "custom.bin"},
	}
	got := ListModels(cfg, "whisper")
	want := []string{"custom.bin", "ggml-base.bin", "ggml-small-q5_1.bin", "ggml-tiny.bin"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ListModels=%v want %v", got, want)
	}
}

func TestListDriverModelsEmptyWhenDriverMissing(t *testing.T) {
	cfg := &taijicfg.Config{
		Root: t.TempDir(),
		Wuji: taijicfg.WujiConfig{WujiRoot: t.TempDir()},
	}
	got := ListModels(cfg, "unknown")
	if len(got) != 0 {
		t.Fatalf("expected empty, got %v", got)
	}
}
