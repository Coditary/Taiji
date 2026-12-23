package provider

import (
	"os"
	"path/filepath"
	"strings"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/wuji-core/pkg/capability"
	wujicfg "github.com/coditary/wuji-core/pkg/config"
	"gopkg.in/yaml.v3"
)

// ImportConfiguredWujiDrivers adds Taiji chat providers for drivers configured in Wuji.
// Drivers assigned to a non-text capability (image, decision, video, …) are left out.
// Entries that already exist in cfg.Providers are kept, including their model.
func ImportConfiguredWujiDrivers(cfg *taijicfg.Config) int {
	if cfg == nil {
		return 0
	}
	wcfg, err := readWujiDriverCatalog(resolveWujiRoot(cfg.Wuji.WujiRoot, cfg.Root))
	if err != nil || wcfg == nil {
		return 0
	}
	if cfg.Providers == nil {
		cfg.Providers = map[string]taijicfg.ProviderConfig{}
	}
	endpoint := ResolveTaijiWujiEndpoint(cfg.Root, cfg.Wuji.Endpoint, cfg.Wuji.WujiRoot)
	wujiRoot := strings.TrimSpace(cfg.Wuji.WujiRoot)
	added := 0
	for _, id := range chatDriverIDs(wcfg) {
		if _, exists := cfg.Providers[id]; exists {
			continue
		}
		cfg.Providers[id] = taijicfg.ProviderConfig{
			Type:        "wuji",
			Endpoint:    endpoint,
			WujiRoot:    wujiRoot,
			ProviderID:  id,
			Model:       driverDefaultModel(wcfg, id),
			WujiKind:    "driver",
			DisplayName: id,
			Synced:      true,
		}
		added++
	}
	return added
}

func readWujiDriverCatalog(root string) (*wujicfg.Config, error) {
	data, err := os.ReadFile(filepath.Join(root, ".wuji", "config.yaml"))
	if err != nil {
		return nil, err
	}
	var doc struct {
		DefaultDriver     string                    `yaml:"default_driver"`
		CapabilityDrivers wujicfg.CapabilityDrivers `yaml:"capability_drivers"`
		Drivers           wujicfg.DriversConfig     `yaml:"drivers"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	return &wujicfg.Config{
		Root:              root,
		DefaultDriver:     doc.DefaultDriver,
		CapabilityDrivers: doc.CapabilityDrivers,
		Drivers:           doc.Drivers,
	}, nil
}

func chatDriverIDs(w *wujicfg.Config) []string {
	if w == nil {
		return nil
	}
	textID := ""
	nonText := map[string]struct{}{}
	if w.CapabilityDrivers != nil {
		textID = strings.TrimSpace(w.CapabilityDrivers[string(capability.TextGeneration)])
		for cap, id := range w.CapabilityDrivers {
			if cap == string(capability.TextGeneration) {
				continue
			}
			id = strings.TrimSpace(id)
			if id != "" {
				nonText[id] = struct{}{}
			}
		}
	}
	skip := map[string]struct{}{
		"dummy": {}, "ffmpeg": {}, "local": {}, "local-rag": {}, "rag": {}, "raggo": {}, "gorag": {},
	}
	seen := map[string]struct{}{}
	var ids []string
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		if _, ok := nonText[id]; ok && id != textID {
			return
		}
		if _, ok := skip[id]; ok && id != textID {
			return
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	add(textID)
	add(w.DefaultDriver)
	for _, id := range w.ConfiguredDriverIDs() {
		add(id)
	}
	return ids
}

func driverDefaultModel(w *wujicfg.Config, id string) string {
	if w == nil {
		return ""
	}
	if sec := w.Drivers.Section(id); sec != nil {
		if model := strings.TrimSpace(sec.DefaultModel); model != "" {
			return model
		}
	}
	switch id {
	case "llama":
		if w.Drivers.Llama != nil {
			return strings.TrimSpace(w.Drivers.Llama.DefaultModel)
		}
	case "vllm":
		if w.Drivers.VLLM != nil {
			return strings.TrimSpace(w.Drivers.VLLM.DefaultModel)
		}
	case "a1111":
		if w.Drivers.A1111 != nil {
			return strings.TrimSpace(w.Drivers.A1111.DefaultModel)
		}
	}
	return ""
}
