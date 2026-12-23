package stt

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/wujiscan"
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
			for _, f := range wujiscan.ListModelFiles(modelsDir, sttModelExts) {
				add(f)
			}
		}
		// Fallback: automatically scan <pluginDir>/models even when models_dir is omitted in Wuji config.
		wcfg, _ := loadWujiConfig(cfg)
		for _, meta := range wujiscan.ScanSTTPlugins(cfg.Root, root, wcfg) {
			if meta.ID != driverID {
				continue
			}
			for _, f := range wujiscan.ListModelFiles(filepath.Join(meta.Dir, "models"), sttModelExts) {
				add(f)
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
