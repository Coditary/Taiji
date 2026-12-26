package builtin

import (
	"context"
	"fmt"

	"github.com/coditary/taiji/internal/packs"
	"github.com/coditary/taiji/internal/tools"
)

// RememberInPack appends facts to a context pack node (restricted to writable pack dirs).
type RememberInPack struct {
	PackDirs      []string
	GlobalDir     string
	OnReload      func() error
	OnNodeUpdated func(ctx context.Context, path string) error
}

func (t RememberInPack) Name() string { return "remember_in_pack" }

func (t RememberInPack) Description() string {
	return "Append a markdown fact to a context pack node under writable project or global (~/.config/taiji/packs) pack dirs (creates the pack folder if missing)."
}

func (t RememberInPack) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"pack_name": map[string]any{"type": "string", "description": "Pack folder name"},
			"node_name": map[string]any{"type": "string", "description": "Relative markdown path (e.g. lore/tavern)"},
			"content":   map[string]any{"type": "string", "description": "Markdown to append"},
			"scope":     map[string]any{"type": "string", "enum": []string{"project", "global"}, "description": "Optional target scope: 'global' writes to ~/.config/taiji/packs, 'project' writes to the active project packs (falls back to global in standalone chats)."},
		},
		"required": []string{"pack_name", "node_name", "content"},
	}
}

func (t RememberInPack) Run(ctx context.Context, args map[string]any) (string, error) {
	scope := stringArg(args, "scope")
	path, err := packs.AppendToNodeWithScope(t.PackDirs, t.GlobalDir, scope, stringArg(args, "pack_name"), stringArg(args, "node_name"), stringArg(args, "content"))
	if err != nil {
		return "", err
	}
	if t.OnReload != nil {
		if err := t.OnReload(); err != nil {
			return "", fmt.Errorf("pack reload: %w", err)
		}
	}
	if t.OnNodeUpdated != nil {
		if err := t.OnNodeUpdated(ctx, path); err != nil {
			return "", fmt.Errorf("pack reindex: %w", err)
		}
	}
	return fmt.Sprintf("appended to %s", path), nil
}

// EnableActorTools registers actor state tooling.
func EnableActorTools(reg *tools.Registry) {
	if reg == nil {
		return
	}
	reg.Register(UpdateActorState{})
}

// EnablePackRemember registers remember_in_pack when pack dirs are configured.
func EnablePackRemember(reg *tools.Registry, packDirs []string, reload func() error) {
	EnablePackRememberWithScope(reg, packDirs, "", reload, nil)
}

// EnablePackRememberWithReindex registers remember_in_pack with both reload and per-node semantic reindexing callbacks.
func EnablePackRememberWithReindex(reg *tools.Registry, packDirs []string, reload func() error, onNodeUpdated func(ctx context.Context, path string) error) {
	EnablePackRememberWithScope(reg, packDirs, "", reload, onNodeUpdated)
}

// EnablePackRememberWithScope registers remember_in_pack with explicit global dir routing.
func EnablePackRememberWithScope(reg *tools.Registry, packDirs []string, globalDir string, reload func() error, onNodeUpdated func(ctx context.Context, path string) error) {
	if reg == nil || len(packDirs) == 0 {
		return
	}
	reg.Register(RememberInPack{PackDirs: packDirs, GlobalDir: globalDir, OnReload: reload, OnNodeUpdated: onNodeUpdated})
}
