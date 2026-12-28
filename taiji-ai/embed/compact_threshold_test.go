package main

import (
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/session"
)

func TestEffectiveAutoCompactThresholdPct(t *testing.T) {
	cfg := &taijicfg.Config{UI: taijicfg.UIConfig{AutoCompactContextPct: 85}}
	sess := &session.Session{}
	h := &runtimeHandle{cfg: cfg, session: sess}

	if got := effectiveAutoCompactThresholdPct(h); got != 85 {
		t.Fatalf("expected global threshold 85, got %d", got)
	}

	override := 75
	sess.State.Settings.AutoCompactContextPct = &override
	if got := effectiveAutoCompactThresholdPct(h); got != 75 {
		t.Fatalf("expected per-session override 75, got %d", got)
	}

	disable := 0
	sess.State.Settings.AutoCompactContextPct = &disable
	if got := effectiveAutoCompactThresholdPct(h); got != 0 {
		t.Fatalf("expected per-session disable 0, got %d", got)
	}

	tooHigh := 150
	sess.State.Settings.AutoCompactContextPct = &tooHigh
	if got := effectiveAutoCompactThresholdPct(h); got != 100 {
		t.Fatalf("expected clamped 100, got %d", got)
	}
}
