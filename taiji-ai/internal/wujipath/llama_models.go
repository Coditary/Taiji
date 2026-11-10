package wujipath

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// LlamaModelsDir returns the local Ollama GGUF tree when discoverable.
func LlamaModelsDir() string {
	return discoverLlamaModelsDir()
}

// LlamaOllamaModelRefs lists model refs from manifest.json under models/ollama.
func LlamaOllamaModelRefs() []string {
	dir := LlamaModelsDir()
	if dir == "" {
		return nil
	}
	path := filepath.Join(dir, "ollama", "manifest.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var manifest map[string]string
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil
	}
	out := make([]string, 0, len(manifest))
	for ref := range manifest {
		ref = strings.TrimSpace(ref)
		if ref != "" {
			out = append(out, ref)
		}
	}
	sort.Strings(out)
	return out
}
