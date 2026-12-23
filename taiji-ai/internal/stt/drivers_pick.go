package stt

import (
	"strings"

	wujicfg "github.com/coditary/wuji-core/pkg/config"
	"github.com/coditary/wuji-core/pkg/driver/dummy"
)

// Drivers suited for wuji text --audio (speech-to-text).
// Dedicated STT drivers come before general LLM drivers.
var sttDriverPreference = []string{
	"whisper",
	"faster-whisper",
	"whisper-cpp",
	"speaches",
	"openai",
	"groq",
	"mistral",
	"llama",
	"vllm",
}

func isUndesiredSTTDriver(id string) bool {
	id = strings.TrimSpace(id)
	return id == "" || strings.EqualFold(id, dummy.DriverID)
}

func pickPreferredDriver(drivers []DriverOption) string {
	if len(drivers) == 0 {
		return ""
	}
	byID := map[string]DriverOption{}
	for _, d := range drivers {
		byID[d.ID] = d
	}
	for _, pref := range sttDriverPreference {
		if _, ok := byID[pref]; ok {
			return pref
		}
	}
	return drivers[0].ID
}

func mergeConfiguredDrivers(api []DriverOption, wcfg *wujicfg.Config) []DriverOption {
	out := append([]DriverOption(nil), api...)
	seen := map[string]struct{}{}
	for _, d := range out {
		seen[d.ID] = struct{}{}
	}
	if wcfg == nil {
		return out
	}
	add := func(id, bin string) {
		id = strings.TrimSpace(id)
		if isUndesiredSTTDriver(id) || strings.TrimSpace(bin) == "" || !isSTTCandidateID(id) {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		out = append(out, DriverOption{ID: id, Name: sttDriverLabel(id)})
	}
	if wcfg.Drivers.Llama != nil {
		add("llama", wcfg.Drivers.Llama.DriverBin)
	}
	if wcfg.Drivers.VLLM != nil {
		add("vllm", wcfg.Drivers.VLLM.DriverBin)
	}
	for id, section := range wcfg.Drivers.Registry {
		add(id, section.DriverBin)
	}
	return out
}

func isSTTCandidateID(id string) bool {
	id = strings.ToLower(strings.TrimSpace(id))
	for _, pref := range sttDriverPreference {
		if id == pref {
			return true
		}
	}
	switch id {
	case "ffmpeg", "a1111", "local-rag", "raggo", "gorag", "laya", "dummy", "colibri":
		return false
	case "whisper-cpp", "speaches", "stt":
		return true
	default:
		return strings.Contains(id, "whisper") || strings.Contains(id, "llama") || strings.Contains(id, "vllm") || strings.Contains(id, "stt")
	}
}

func sttDriverLabel(id string) string {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "whisper":
		return "Whisper (local STT)"
	case "faster-whisper":
		return "Faster-Whisper (local STT)"
	case "whisper-cpp":
		return "whisper.cpp (local STT)"
	case "speaches":
		return "Speaches (local STT)"
	case "llama":
		return "Llama (local STT)"
	default:
		return id
	}
}
