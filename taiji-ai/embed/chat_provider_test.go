package main

import (
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/session"
)

func TestChatProviderIDUsesSessionOverProjectDefault(t *testing.T) {
	cfg := &taijicfg.Config{DefaultProvider: "llama"}
	sess := &session.Session{}
	sess.State.Settings.Provider = "colibri"
	sess.State.Provider = "llama"

	if got := chatProviderID("", sess, cfg); got != "colibri" {
		t.Fatalf("settings provider = %q, want colibri", got)
	}
}

func TestChatProviderIDUsesSessionProviderField(t *testing.T) {
	cfg := &taijicfg.Config{DefaultProvider: "llama"}
	sess := &session.Session{}
	sess.State.Provider = "ember"

	if got := chatProviderID("  ", sess, cfg); got != "ember" {
		t.Fatalf("session provider = %q, want ember", got)
	}
}

func TestChatProviderIDExplicitWinsAndDefaultIsLast(t *testing.T) {
	cfg := &taijicfg.Config{DefaultProvider: "llama"}
	sess := &session.Session{}
	sess.State.Settings.Provider = "colibri"
	sess.State.Provider = "ember"

	if got := chatProviderID("openai", sess, cfg); got != "openai" {
		t.Fatalf("explicit provider = %q, want openai", got)
	}
	if got := chatProviderID("", &session.Session{}, cfg); got != "llama" {
		t.Fatalf("empty session = %q, want llama", got)
	}
	if got := chatProviderID("", nil, nil); got != "" {
		t.Fatalf("nothing configured = %q", got)
	}
}
