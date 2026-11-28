package modelref

import (
	"strings"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/wujipath"
)

// Display strips Wuji llama storage prefixes (ollama/… and .gguf) for UI and session storage.
func Display(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	const ollamaPrefix = "ollama/"
	if strings.HasPrefix(ref, ollamaPrefix) {
		ref = ref[len(ollamaPrefix):]
	}
	if len(ref) > 5 && strings.EqualFold(ref[len(ref)-5:], ".gguf") {
		ref = ref[:len(ref)-5]
	}
	return ref
}

func isLlamaStorageRef(ref string) bool {
	ref = strings.TrimSpace(ref)
	return strings.HasPrefix(ref, "ollama/") || strings.HasSuffix(strings.ToLower(ref), ".gguf")
}

// Expand maps a user-facing model name back to a Wuji llama model ref when possible.
// A bare picker label is not a file name. When the same label also exists as
// ollama/<name>.gguf, that storage ref wins so the llama driver can resolve it.
func Expand(input string, candidates []string) string {
	input = strings.TrimSpace(input)
	if input == "" {
		return ""
	}
	var exact, byDisplay string
	for _, c := range candidates {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if c == input {
			if exact == "" || (isLlamaStorageRef(c) && !isLlamaStorageRef(exact)) {
				exact = c
			}
			continue
		}
		if Display(c) == input && (byDisplay == "" || (isLlamaStorageRef(c) && !isLlamaStorageRef(byDisplay))) {
			byDisplay = c
		}
	}
	if isLlamaStorageRef(byDisplay) {
		return byDisplay
	}
	if exact != "" {
		return exact
	}
	if byDisplay != "" {
		return byDisplay
	}
	if !strings.Contains(input, "/") && !strings.HasSuffix(strings.ToLower(input), ".gguf") {
		try := "ollama/" + input + ".gguf"
		for _, c := range candidates {
			if strings.TrimSpace(c) == try {
				return try
			}
		}
		if len(candidates) == 0 {
			return try
		}
		for _, c := range candidates {
			if strings.HasPrefix(strings.TrimSpace(c), "ollama/") {
				return try
			}
		}
	}
	return input
}

// Candidates collects canonical model refs for a provider from config.
func Candidates(cfg *taijicfg.Config, providerID string, extra ...string) []string {
	var out []string
	add := func(m string) {
		m = strings.TrimSpace(m)
		if m == "" {
			return
		}
		for _, existing := range out {
			if existing == m {
				return
			}
		}
		out = append(out, m)
	}
	for _, m := range extra {
		add(m)
	}
	if cfg == nil || cfg.Providers == nil {
		return out
	}
	wujiID := providerID
	if pc, ok := cfg.Providers[providerID]; ok {
		add(pc.Model)
		if id := strings.TrimSpace(pc.ProviderID); id != "" {
			wujiID = id
		}
	}
	for id, pc := range cfg.Providers {
		driver := strings.TrimSpace(pc.ProviderID)
		if driver == "" {
			driver = id
		}
		if driver != wujiID && id != providerID {
			continue
		}
		add(pc.Model)
	}
	if wujiID == "llama" {
		for _, ref := range wujipath.LlamaOllamaModelRefs() {
			add(ref)
		}
	}
	return out
}
