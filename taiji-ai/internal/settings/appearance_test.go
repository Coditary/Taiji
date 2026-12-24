package settings

import (
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
)

func TestApplyAppearancePersistsThemeAndDensity(t *testing.T) {
	cfg := &taijicfg.Config{UI: taijicfg.DefaultUIConfig()}
	ApplyAppearance(cfg, Appearance{
		UITheme:           "gruvbox_dark",
		UICorners:         "rounded",
		ContextBarStyle:   "braille",
		ToolCallDensity:   "subtree",
		MessageTimestamps: true,
		ChatWidth:         "narrow",
	})
	if cfg.UI.Theme != "gruvbox_dark" {
		t.Fatalf("theme=%q", cfg.UI.Theme)
	}
	if cfg.UI.CornerStyle != "rounded" {
		t.Fatalf("corners=%q", cfg.UI.CornerStyle)
	}
	if cfg.UI.ContextBarStyle != "braille" {
		t.Fatalf("context_bar_style=%q", cfg.UI.ContextBarStyle)
	}
	filled := FillAppearance(cfg.UI)
	if filled.ContextBarStyle != "braille" {
		t.Fatalf("filled context_bar_style=%q", filled.ContextBarStyle)
	}
	if cfg.UI.ToolCallDensity != "subtree" {
		t.Fatalf("density=%q", cfg.UI.ToolCallDensity)
	}
	if !cfg.UI.MessageTimestampsOrDefault() {
		t.Fatal("expected message timestamps")
	}
	if cfg.UI.ChatMaxWidth != 88 {
		t.Fatalf("chat width=%d", cfg.UI.ChatMaxWidth)
	}
}