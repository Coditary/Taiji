package config

import "testing"

func TestSTTIndicatorModeDefaultsAndNormalization(t *testing.T) {
	def := DefaultSTTConfig()
	if def.IndicatorModeOrDefault() != "visual" {
		t.Fatalf("default indicator mode=%q want %q", def.IndicatorModeOrDefault(), "visual")
	}

	var cfg Config
	cfg.STT.IndicatorMode = "text"
	if got := cfg.ResolvedSTT().IndicatorModeOrDefault(); got != "text" {
		t.Fatalf("resolved text mode=%q want %q", got, "text")
	}

	cfg.STT.IndicatorMode = "unknown"
	if got := cfg.ResolvedSTT().IndicatorModeOrDefault(); got != "visual" {
		t.Fatalf("invalid mode should fall back to visual, got %q", got)
	}
}
