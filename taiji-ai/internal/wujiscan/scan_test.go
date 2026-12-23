package wujiscan

import (
	"os"
	"path/filepath"
	"testing"

	wujicfg "github.com/coditary/wuji-core/pkg/config"
)

func writeFakePlugin(t *testing.T, root, id, lua string, built bool) {
	t.Helper()
	dir := filepath.Join(root, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "reqpack.lua"), []byte(lua), 0o644); err != nil {
		t.Fatal(err)
	}
	if built {
		binDir := filepath.Join(dir, "bin")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(binDir, "wuji-driver-"+id), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func TestScanPluginsDiscoversTTSAndSTTWithoutHardcoding(t *testing.T) {
	pluginsDir := t.TempDir()
	t.Setenv("WUJI_PLUGINS_DIR", pluginsDir)

	writeFakePlugin(t, pluginsDir, "custom-tts", `return {
  driver = {
    capabilities = { "audio" },
    audio_tasks = { "text-to-speech" },
  },
}`, false)
	writeFakePlugin(t, pluginsDir, "built-tts", `return {
  driver = {
    capabilities = { "audio" },
    audio_tasks = { "text-to-speech" },
  },
}`, true)
	writeFakePlugin(t, pluginsDir, "custom-stt", `return {
  driver = {
    capabilities = { "text" },
    text_inputs = { "audio" },
  },
}`, true)
	writeFakePlugin(t, pluginsDir, "image-only", `return {
  driver = {
    capabilities = { "image" },
  },
}`, true)

	wcfg := &wujicfg.Config{}
	tts := ScanTTSPlugins("", "", wcfg)
	if len(tts) != 2 {
		t.Fatalf("tts=%+v, want 2", tts)
	}
	// Ready (built) plugin sorts first.
	if tts[0].ID != "built-tts" || !tts[0].Built {
		t.Fatalf("expected built-tts first, got %+v", tts)
	}
	if tts[1].ID != "custom-tts" || tts[1].Built {
		t.Fatalf("expected custom-tts second (not built), got %+v", tts)
	}

	stt := ScanSTTPlugins("", "", wcfg)
	if len(stt) != 1 || stt[0].ID != "custom-stt" {
		t.Fatalf("stt=%+v, want [custom-stt]", stt)
	}
}
