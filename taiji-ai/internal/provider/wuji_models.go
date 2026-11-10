package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/modelref"
	"github.com/coditary/taiji/internal/wujipath"
	"github.com/coditary/wuji-core/pkg/catalog"
)

// ProviderModelOption is a selectable model for a Wuji text provider.
type ProviderModelOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type wujiProviderModelsResponse struct {
	ProviderID string                `json:"provider_id"`
	Models     []ProviderModelOption `json:"models"`
}

// ListProviderModels returns models for a Taiji provider id (config key), resolving Wuji driver ids.
func ListProviderModels(ctx context.Context, cfg *taijicfg.Config, providerID string) ([]ProviderModelOption, error) {
	providerID = strings.TrimSpace(providerID)
	if providerID == "" {
		return nil, fmt.Errorf("provider id is required")
	}
	if cfg == nil {
		return nil, fmt.Errorf("config is nil")
	}

	wujiID := wujiProviderID(cfg, providerID)
	merged := newProviderModelSet()

	endpoint := resolveTaijiWujiEndpoint(cfg)
	root := resolveWujiRoot(cfg.Wuji.WujiRoot, cfg.Root)
	client, err := DialWujiCore(ctx, endpoint, root)
	if err == nil {
		defer client.Close()
		if models, rpcErr := client.listProviderModels(ctx, wujiID); rpcErr == nil {
			merged.addAll(models)
		}
	}

	wujiRoot := ResolveWujiRoot(cfg)
	if models, err := catalog.ProviderModels(wujiRoot, wujiID); err == nil {
		for _, m := range models {
			merged.add(m.ID, m.Name)
		}
	}

	merged.addConfiguredModels(cfg, wujiID, providerID)
	if wujiID == "llama" {
		for _, ref := range wujipath.LlamaOllamaModelRefs() {
			merged.add(ref, modelref.Display(ref))
		}
	}

	out := merged.sorted()
	if len(out) == 0 {
		return nil, fmt.Errorf("no models for provider %q", providerID)
	}
	return out, nil
}

func wujiProviderID(cfg *taijicfg.Config, taijiProviderID string) string {
	if cfg == nil || cfg.Providers == nil {
		return taijiProviderID
	}
	pc, ok := cfg.Providers[taijiProviderID]
	if !ok {
		return taijiProviderID
	}
	if id := strings.TrimSpace(pc.ProviderID); id != "" {
		return id
	}
	return taijiProviderID
}

type providerModelSet struct {
	byID map[string]string
}

func newProviderModelSet() *providerModelSet {
	return &providerModelSet{byID: map[string]string{}}
}

func (s *providerModelSet) add(id, name string) {
	id = strings.TrimSpace(id)
	if id == "" {
		return
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = modelref.Display(id)
	}
	if name == "" {
		name = id
	}
	s.byID[id] = name
}

func (s *providerModelSet) addAll(models []ProviderModelOption) {
	for _, m := range models {
		s.add(m.ID, m.Name)
	}
}

func (s *providerModelSet) addConfiguredModels(cfg *taijicfg.Config, wujiID, taijiProviderID string) {
	if cfg == nil || cfg.Providers == nil {
		return
	}
	for id, pc := range cfg.Providers {
		driver := wujiProviderID(cfg, id)
		if driver != wujiID && id != taijiProviderID {
			continue
		}
		if m := strings.TrimSpace(pc.Model); m != "" {
			s.add(m, modelref.Display(m))
		}
	}
}

func (s *providerModelSet) sorted() []ProviderModelOption {
	if len(s.byID) == 0 {
		return nil
	}
	ids := make([]string, 0, len(s.byID))
	for id := range s.byID {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]ProviderModelOption, 0, len(ids))
	for _, id := range ids {
		out = append(out, ProviderModelOption{ID: id, Name: s.byID[id]})
	}
	return out
}

func (c *WujiCoreClient) listProviderModels(ctx context.Context, providerID string) ([]ProviderModelOption, error) {
	out, err := c.call(ctx, "ListProviderModels", map[string]string{"provider_id": providerID})
	if err != nil {
		return nil, err
	}
	var resp wujiProviderModelsResponse
	if err := json.Unmarshal(out, &resp); err != nil {
		return nil, fmt.Errorf("decode ListProviderModels: %w", err)
	}
	return resp.Models, nil
}
