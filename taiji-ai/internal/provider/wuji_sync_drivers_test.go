package provider

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	taijicfg "github.com/coditary/taiji/internal/config"
)

func TestImportConfiguredWujiDriversAddsTextDriversFromRegistryAndSections(t *testing.T) {
	root := t.TempDir()
	t.Setenv("WUJI_ROOT", root)
	writeWujiDriverConfig(t, root, `
default_driver: llama
capability_drivers:
  text: llama
  image: a1111
  decision: laya
drivers:
  llama:
    default_model: maverick
  a1111:
    default_model: sd-xl
  laya:
    default_model: decide
  colibri:
    default_model: qwen38-flash
  vllm:
    default_model: served-big
`)
	cfg := &taijicfg.Config{
		Root:            t.TempDir(),
		DefaultProvider: "dummy",
		Providers: map[string]taijicfg.ProviderConfig{
			"dummy": {Type: "dummy", Model: "alpha"},
		},
	}

	added := ImportConfiguredWujiDrivers(cfg)
	if added != 3 {
		t.Fatalf("added=%d providers=%v", added, providerIDs(cfg))
	}
	if cfg.DefaultProvider != "dummy" {
		t.Fatalf("default provider changed to %q", cfg.DefaultProvider)
	}
	assertImportedDriver(t, cfg, "colibri", "qwen38-flash")
	assertImportedDriver(t, cfg, "vllm", "served-big")
	assertImportedDriver(t, cfg, "llama", "maverick")
	if _, ok := cfg.Providers["a1111"]; ok {
		t.Fatal("image driver a1111 was imported as a chat provider")
	}
	if _, ok := cfg.Providers["laya"]; ok {
		t.Fatal("decision driver laya was imported as a chat provider")
	}
}

func TestImportConfiguredWujiDriversAddsADifferentTextPair(t *testing.T) {
	root := t.TempDir()
	t.Setenv("WUJI_ROOT", root)
	writeWujiDriverConfig(t, root, `
capability_drivers:
  text: ollama
  image: sdweb
  video: ffmpeg
drivers:
  ollama:
    default_model: llama3.1
  mlx:
    default_model: gemma-local
  sdweb:
    default_model: xl
`)
	cfg := &taijicfg.Config{Root: t.TempDir(), Providers: map[string]taijicfg.ProviderConfig{}}

	added := ImportConfiguredWujiDrivers(cfg)
	if added != 2 {
		t.Fatalf("added=%d providers=%v", added, providerIDs(cfg))
	}
	assertImportedDriver(t, cfg, "ollama", "llama3.1")
	assertImportedDriver(t, cfg, "mlx", "gemma-local")
	if _, ok := cfg.Providers["sdweb"]; ok {
		t.Fatal("image driver sdweb was imported")
	}
	if _, ok := cfg.Providers["ffmpeg"]; ok {
		t.Fatal("video driver ffmpeg was imported")
	}
	if cfg.DefaultProvider != "" {
		t.Fatalf("empty default provider became %q", cfg.DefaultProvider)
	}
}

func TestImportConfiguredWujiDriversKeepsExistingModels(t *testing.T) {
	root := t.TempDir()
	t.Setenv("WUJI_ROOT", root)
	writeWujiDriverConfig(t, root, `
capability_drivers:
  text: colibri
  image: a1111
drivers:
  colibri:
    default_model: qwen38-flash
  ember:
    default_model: glow
  a1111:
    default_model: sd-xl
`)
	cfg := &taijicfg.Config{
		Root:            t.TempDir(),
		DefaultProvider: "colibri",
		Providers: map[string]taijicfg.ProviderConfig{
			"colibri": {Type: "wuji", ProviderID: "colibri", Model: "keep-me", Pinned: true},
			"ember":   {Type: "wuji", ProviderID: "ember", Model: "custom-model"},
		},
	}

	added := ImportConfiguredWujiDrivers(cfg)
	if added != 0 {
		t.Fatalf("added=%d, want 0 (existing entries stay)", added)
	}
	if cfg.Providers["colibri"].Model != "keep-me" || !cfg.Providers["colibri"].Pinned {
		t.Fatalf("pinned provider overwritten: %+v", cfg.Providers["colibri"])
	}
	if cfg.Providers["ember"].Model != "custom-model" {
		t.Fatalf("existing model overwritten: %+v", cfg.Providers["ember"])
	}
	if _, ok := cfg.Providers["a1111"]; ok {
		t.Fatal("image driver imported")
	}
	if cfg.DefaultProvider != "colibri" {
		t.Fatalf("default provider changed to %q", cfg.DefaultProvider)
	}
}

func TestImportConfiguredWujiDriversKeepsTextAssignmentOverImage(t *testing.T) {
	root := t.TempDir()
	t.Setenv("WUJI_ROOT", root)
	writeWujiDriverConfig(t, root, `
capability_drivers:
  text: a1111
  image: a1111
drivers:
  a1111:
    default_model: sd-xl
`)
	cfg := &taijicfg.Config{Root: t.TempDir(), Providers: map[string]taijicfg.ProviderConfig{}}

	added := ImportConfiguredWujiDrivers(cfg)
	if added != 1 {
		t.Fatalf("added=%d providers=%v", added, providerIDs(cfg))
	}
	assertImportedDriver(t, cfg, "a1111", "sd-xl")
}

func TestEnsureFromConfigRegistersMissingProviders(t *testing.T) {
	var empty *Registry
	if err := empty.EnsureFromConfig(nil); err != nil {
		t.Fatal(err)
	}
	reg := NewStaticRegistry("dummy", nil)
	if err := reg.EnsureFromConfig(nil); err != nil {
		t.Fatal(err)
	}
	cfg := &taijicfg.Config{Providers: map[string]taijicfg.ProviderConfig{
		"dummy": {Type: "dummy", Model: "alpha"},
		"extra": {Type: "dummy", Model: "beta"},
		"bad":   {Type: "nope"},
	}}
	if err := reg.EnsureFromConfig(cfg); err == nil {
		t.Fatal("expected unknown provider type to fail")
	}
	cfg.Providers = map[string]taijicfg.ProviderConfig{
		"extra": {Type: "dummy", Model: "beta"},
	}
	if err := reg.EnsureFromConfig(cfg); err != nil {
		t.Fatal(err)
	}
	p, err := reg.Get("extra")
	if err != nil || p.Type() != "dummy" {
		t.Fatalf("extra = %v err=%v", p, err)
	}
	if err := reg.EnsureFromConfig(cfg); err != nil {
		t.Fatal(err)
	}
}

func TestImportConfiguredWujiDriversMissingOrBrokenConfig(t *testing.T) {
	if got := ImportConfiguredWujiDrivers(nil); got != 0 {
		t.Fatalf("nil config added %d", got)
	}

	missing := t.TempDir()
	t.Setenv("WUJI_ROOT", missing)
	cfg := &taijicfg.Config{Root: t.TempDir(), Providers: map[string]taijicfg.ProviderConfig{}}
	if got := ImportConfiguredWujiDrivers(cfg); got != 0 || len(cfg.Providers) != 0 {
		t.Fatalf("missing config: added=%d providers=%v", got, cfg.Providers)
	}

	broken := t.TempDir()
	t.Setenv("WUJI_ROOT", broken)
	writeWujiDriverConfig(t, broken, "drivers: [\n")
	cfg = &taijicfg.Config{Root: t.TempDir(), DefaultProvider: "dummy", Providers: map[string]taijicfg.ProviderConfig{}}
	if got := ImportConfiguredWujiDrivers(cfg); got != 0 || len(cfg.Providers) != 0 {
		t.Fatalf("broken config: added=%d providers=%v", got, cfg.Providers)
	}
	if cfg.DefaultProvider != "dummy" {
		t.Fatalf("default provider changed to %q", cfg.DefaultProvider)
	}
}

func TestRefreshProvidersFromWujiImportsConfiguredDriversWhenCoreDown(t *testing.T) {
	root := t.TempDir()
	t.Setenv("WUJI_ROOT", root)
	writeWujiDriverConfig(t, root, `
capability_drivers:
  text: flint
  decision: laya
drivers:
  flint:
    default_model: stone
  laya:
    default_model: decide
`)
	cfg := &taijicfg.Config{
		Root:            t.TempDir(),
		DefaultProvider: "dummy",
		Wuji:            taijicfg.WujiConfig{Endpoint: "127.0.0.1:1", WujiRoot: root},
		Providers: map[string]taijicfg.ProviderConfig{
			"dummy": {Type: "dummy", Model: "alpha"},
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	res, err := RefreshProvidersFromWuji(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if res.Connected {
		t.Fatal("core was not running")
	}
	if res.Added < 1 {
		t.Fatalf("added=%d message=%q", res.Added, res.Message)
	}
	pc, ok := cfg.Providers["flint"]
	if !ok || pc.Type != "wuji" || pc.ProviderID != "flint" || pc.Model != "stone" || !pc.Synced || pc.WujiKind != "driver" {
		t.Fatalf("flint = %+v ok=%v", pc, ok)
	}
	if pc.Endpoint != "127.0.0.1:1" {
		t.Fatalf("flint endpoint = %q", pc.Endpoint)
	}
	if _, ok := cfg.Providers["laya"]; ok {
		t.Fatal("decision driver imported during refresh")
	}
	if cfg.DefaultProvider != "dummy" {
		t.Fatalf("default provider changed to %q", cfg.DefaultProvider)
	}
}

func writeWujiDriverConfig(t *testing.T, root, body string) {
	t.Helper()
	dir := filepath.Join(root, ".wuji")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(strings.TrimSpace(body)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func assertImportedDriver(t *testing.T, cfg *taijicfg.Config, id, model string) {
	t.Helper()
	pc, ok := cfg.Providers[id]
	if !ok {
		t.Fatalf("provider %q missing in %v", id, providerIDs(cfg))
	}
	if pc.Type != "wuji" || pc.ProviderID != id || pc.Model != model || !pc.Synced || pc.WujiKind != "driver" {
		t.Fatalf("provider %s = %+v", id, pc)
	}
	if !strings.Contains(pc.Endpoint, "core.sock") {
		t.Fatalf("provider %s endpoint = %q", id, pc.Endpoint)
	}
}

func providerIDs(cfg *taijicfg.Config) []string {
	ids := make([]string, 0, len(cfg.Providers))
	for id := range cfg.Providers {
		ids = append(ids, id)
	}
	return ids
}
