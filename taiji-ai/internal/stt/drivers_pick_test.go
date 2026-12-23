package stt

import (
	"testing"

	"github.com/coditary/wuji-core/pkg/capability"
	wujicfg "github.com/coditary/wuji-core/pkg/config"
	wujidriver "github.com/coditary/wuji-core/pkg/driver"
)

func TestPickPreferredDriver(t *testing.T) {
	drivers := []DriverOption{
		{ID: "ffmpeg", Name: "FFmpeg"},
		{ID: "llama", Name: "Llama"},
		{ID: "dummy", Name: "Dummy"},
	}
	if got := pickPreferredDriver(drivers); got != "llama" {
		t.Fatalf("pickPreferredDriver = %q, want llama", got)
	}
}

func TestMergeConfiguredDriversAddsLlama(t *testing.T) {
	wcfg := &wujicfg.Config{
		Drivers: wujicfg.DriversConfig{
			Registry: map[string]wujicfg.DriverSection{
				"llama": {DriverBin: "/usr/bin/wuji-driver-llama"},
			},
		},
	}
	merged := mergeConfiguredDrivers(nil, wcfg)
	if len(merged) != 1 || merged[0].ID != "llama" {
		t.Fatalf("mergeConfiguredDrivers = %+v", merged)
	}
}

func TestPickPreferredDriverPrefersDedicatedSTT(t *testing.T) {
	got := pickPreferredDriver([]DriverOption{
		{ID: "llama", Name: "Llama"},
		{ID: "whisper", Name: "Whisper"},
		{ID: "vllm", Name: "vLLM"},
	})
	if got != "whisper" {
		t.Fatalf("pickPreferredDriver = %q, want whisper", got)
	}

	got = pickPreferredDriver([]DriverOption{
		{ID: "llama", Name: "Llama"},
		{ID: "faster-whisper", Name: "Faster Whisper"},
	})
	if got != "faster-whisper" {
		t.Fatalf("pickPreferredDriver = %q, want faster-whisper", got)
	}
}

func TestPickPreferredDriverFallsBackToLlama(t *testing.T) {
	got := pickPreferredDriver([]DriverOption{
		{ID: "vllm", Name: "vLLM"},
		{ID: "llama", Name: "Llama"},
	})
	if got != "llama" {
		t.Fatalf("pickPreferredDriver = %q, want llama", got)
	}
}

func TestMergeConfiguredDriversAddsReservedLlama(t *testing.T) {
	wcfg := &wujicfg.Config{
		Drivers: wujicfg.DriversConfig{
			Llama: &wujicfg.LlamaConfig{DriverBin: "/usr/bin/wuji-driver-llama"},
		},
	}
	merged := mergeConfiguredDrivers(nil, wcfg)
	if len(merged) != 1 || merged[0].ID != "llama" || merged[0].Name != "Llama (local STT)" {
		t.Fatalf("reserved llama merge = %+v", merged)
	}

	wcfg.Drivers.Registry = map[string]wujicfg.DriverSection{
		"whisper": {DriverBin: "/opt/wuji-driver-whisper"},
	}
	merged = mergeConfiguredDrivers([]DriverOption{{ID: "whisper", Name: "Whisper"}}, wcfg)
	byID := map[string]string{}
	for _, d := range merged {
		byID[d.ID] = d.Name
	}
	if byID["llama"] != "Llama (local STT)" {
		t.Fatalf("reserved llama missing beside whisper: %+v", merged)
	}
	if _, ok := byID["whisper"]; !ok {
		t.Fatalf("whisper missing: %+v", merged)
	}
}

func TestMergeConfiguredDriversAddsDedicatedSTT(t *testing.T) {
	wcfg := &wujicfg.Config{
		Drivers: wujicfg.DriversConfig{
			Registry: map[string]wujicfg.DriverSection{
				"whisper":        {DriverBin: "/opt/wuji-driver-whisper"},
				"faster-whisper": {DriverBin: "/opt/wuji-driver-faster-whisper"},
				"speaches":       {DriverBin: "/opt/wuji-driver-speaches"},
				"whisper-cpp":    {DriverBin: "/opt/wuji-driver-whisper-cpp"},
				"colibri":        {DriverBin: "/opt/wuji-driver-colibri"},
			},
		},
	}
	merged := mergeConfiguredDrivers(nil, wcfg)
	byID := map[string]string{}
	for _, d := range merged {
		byID[d.ID] = d.Name
	}
	if byID["whisper"] != "Whisper (local STT)" {
		t.Fatalf("whisper label = %q in %+v", byID["whisper"], merged)
	}
	if byID["faster-whisper"] != "Faster-Whisper (local STT)" {
		t.Fatalf("faster-whisper label = %q in %+v", byID["faster-whisper"], merged)
	}
	if _, ok := byID["speaches"]; !ok {
		t.Fatalf("speaches missing from %+v", merged)
	}
	if _, ok := byID["whisper-cpp"]; !ok {
		t.Fatalf("whisper-cpp missing from %+v", merged)
	}
	if _, ok := byID["colibri"]; ok {
		t.Fatalf("non-STT driver colibri was merged: %+v", merged)
	}
}

func TestDriverUsableForSTTRequiresAudioInput(t *testing.T) {
	if !driverUsableForSTT(wujidriver.Info{
		ID:             "whisper",
		Capabilities:   []capability.Type{capability.TextGeneration},
		TextInputModes: []wujidriver.TextInputMode{wujidriver.TextInputAudio},
	}) {
		t.Fatal("whisper with audio input should be usable")
	}
	if !driverUsableForSTT(wujidriver.Info{
		ID:             "llama",
		Capabilities:   []capability.Type{capability.TextGeneration},
		TextInputModes: []wujidriver.TextInputMode{wujidriver.TextInputPrompt, wujidriver.TextInputAudio},
	}) {
		t.Fatal("llama with audio input should stay usable as fallback")
	}
	if driverUsableForSTT(wujidriver.Info{
		ID:             "colibri",
		Capabilities:   []capability.Type{capability.TextGeneration},
		TextInputModes: []wujidriver.TextInputMode{wujidriver.TextInputPrompt},
	}) {
		t.Fatal("prompt-only text driver must not be listed as STT")
	}
}
