package stt

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
	"gopkg.in/yaml.v3"
)

var sttModelExts = map[string]struct{}{
	".bin":         {},
	".gguf":        {},
	".onnx":        {},
	".pt":          {},
	".pth":         {},
	".safetensors": {},
}

// ListModels returns selectable model filenames discovered for a Wuji STT driver,
// merged with its configured default_model and any explicit stt.model value.
func ListModels(cfg *taijicfg.Config, driverID string) []string {
	if cfg == nil {
		return nil
	}
	driverID = strings.TrimSpace(driverID)
	seen := map[string]struct{}{}
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" {
			return
		}
		if _, ok := seen[name]; ok {
			return
		}
		seen[name] = struct{}{}
	}

	add(cfg.ResolvedSTT().Model)

	if driverID != "" {
		root := provider.ResolveWujiRoot(cfg)
		modelsDir, defaultModel := readWujiDriverModelConfig(root, driverID)
		add(defaultModel)
		if modelsDir != "" {
			if entries, err := os.ReadDir(modelsDir); err == nil {
				for _, entry := range entries {
					if entry.IsDir() {
						continue
					}
					name := entry.Name()
					if strings.HasPrefix(name, ".") {
						continue
					}
					ext := strings.ToLower(filepath.Ext(name))
					if _, ok := sttModelExts[ext]; !ok {
						continue
					}
					add(name)
				}
			}
		}
	}

	if len(seen) == 0 {
		return nil
	}
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func readWujiDriverModelConfig(wujiRoot, driverID string) (modelsDir, defaultModel string) {
	if strings.TrimSpace(wujiRoot) == "" || strings.TrimSpace(driverID) == "" {
		return "", ""
	}
	path := filepath.Join(wujiRoot, ".wuji", "config.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", ""
	}
	var doc struct {
		Drivers map[string]struct {
			ModelsDir    string `yaml:"models_dir"`
			DefaultModel string `yaml:"default_model"`
		} `yaml:"drivers"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return "", ""
	}
	entry, ok := doc.Drivers[driverID]
	if !ok {
		return "", ""
	}
	modelsDir = strings.TrimSpace(entry.ModelsDir)
	if modelsDir != "" && !filepath.IsAbs(modelsDir) {
		modelsDir = filepath.Join(wujiRoot, modelsDir)
	}
	return modelsDir, strings.TrimSpace(entry.DefaultModel)
}
