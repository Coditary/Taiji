package provider

import (
	"errors"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
)

func TestIsTransientWujiErr(t *testing.T) {
	transient := []string{
		"rpc error: code = Unavailable",
		"connection refused",
		"read: connection reset by peer",
		"EOF",
		"write: broken pipe",
		"use of closed network connection",
		"transport is closing",
		"server sent GOAWAY",
		"llama runner process has terminated",
		"model is loading",
	}
	for _, msg := range transient {
		if !isTransientWujiErr(errors.New(msg)) {
			t.Fatalf("expected transient: %s", msg)
		}
	}
	permanent := []string{
		"invalid model",
		"context canceled",
		"permission denied",
	}
	for _, msg := range permanent {
		if isTransientWujiErr(errors.New(msg)) {
			t.Fatalf("expected permanent: %s", msg)
		}
	}
}

func TestWujiRetryAction(t *testing.T) {
	reconnect, restart, wait := wujiRetryAction(0)
	if !reconnect || restart || wait <= 0 {
		t.Fatalf("first blip should reconnect without restarting core: reconnect=%v restart=%v wait=%v", reconnect, restart, wait)
	}
	reconnect, restart, wait = wujiRetryAction(1)
	if !reconnect || !restart || wait <= 0 {
		t.Fatalf("second failure should restart core: reconnect=%v restart=%v wait=%v", reconnect, restart, wait)
	}
	reconnect, restart, _ = wujiRetryAction(wujiCompleteAttempts - 1)
	if reconnect || restart {
		t.Fatalf("last attempt must stop: reconnect=%v restart=%v", reconnect, restart)
	}
}

func TestResolveWujiEndpointExplicit(t *testing.T) {
	cfg := &taijicfg.Config{Root: t.TempDir()}
	ep := resolveWujiEndpoint(taijicfg.ProviderConfig{Endpoint: "unix:///tmp/wuji.sock"}, cfg)
	if ep != "unix:///tmp/wuji.sock" {
		t.Fatalf("ep=%q", ep)
	}
}

func TestDialTargetUnixPrefix(t *testing.T) {
	if got := dialTarget("unix:///run/wuji.sock"); got != "unix:/run/wuji.sock" {
		t.Fatalf("got %q", got)
	}
}

func TestNewWujiProviderDefaults(t *testing.T) {
	cfg := &taijicfg.Config{Root: t.TempDir(), Wuji: taijicfg.WujiConfig{}}
	p, err := newWujiProvider("wuji-main", taijicfg.ProviderConfig{Type: "wuji", Model: "test-model"}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	wp := p.(*wujiProvider)
	if wp.driverID != "wuji-main" || wp.model != "test-model" {
		t.Fatalf("provider=%+v", wp)
	}
}
