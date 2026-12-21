package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/session"
)

func TestSettingsGetImportsConfiguredWujiDrivers(t *testing.T) {
	srv, root := newTestServer(t)
	wujiRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(wujiRoot, ".wuji"), 0o755); err != nil {
		t.Fatal(err)
	}
	body := `
capability_drivers:
  text: ember
  image: a1111
  decision: laya
drivers:
  ember:
    default_model: glow
  a1111:
    default_model: sd-xl
  laya:
    default_model: decide
`
	if err := os.WriteFile(filepath.Join(wujiRoot, ".wuji", "config.yaml"), []byte(strings.TrimSpace(body)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WUJI_ROOT", wujiRoot)

	sess, err := session.New(root, "", "dummy", "")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/settings?project_root=" + filepath.Clean(root) + "&session_id=" + sess.State.ID)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d body=%s", resp.StatusCode, raw)
	}

	var settings WebSettings
	if err := json.Unmarshal(raw, &settings); err != nil {
		t.Fatal(err)
	}
	if !containsString(settings.ProviderOptions, "ember") || !containsString(settings.ProviderOptions, "dummy") {
		t.Fatalf("provider_options=%v", settings.ProviderOptions)
	}
	if containsString(settings.ProviderOptions, "a1111") || containsString(settings.ProviderOptions, "laya") {
		t.Fatalf("non-text drivers listed: %v", settings.ProviderOptions)
	}
	if settings.Provider != "dummy" {
		t.Fatalf("session provider changed to %q", settings.Provider)
	}
	pc, ok := srv.rt.Config.Providers["ember"]
	if !ok || pc.Model != "glow" || pc.ProviderID != "ember" {
		t.Fatalf("config provider = %+v ok=%v", pc, ok)
	}
	if srv.rt.Config.DefaultProvider != "dummy" {
		t.Fatalf("default provider changed to %q", srv.rt.Config.DefaultProvider)
	}
	if _, err := srv.rt.Providers.Get("ember"); err != nil {
		t.Fatalf("runtime registry missing ember: %v", err)
	}
	saved, err := os.ReadFile(filepath.Join(taijicfg.RuntimeDirForRoot(root, srv.rt.Config.StorageLocal), "config.yaml"))
	if err != nil {
		t.Fatalf("settings open did not persist providers: %v", err)
	}
	if !strings.Contains(string(saved), "ember") || !strings.Contains(string(saved), "glow") {
		t.Fatalf("saved config missing imported driver:\n%s", saved)
	}
}

func containsString(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

func TestProviderModelsEndpointImportsWujiDriverBeforeListing(t *testing.T) {
	srv, _ := newTestServer(t)
	wujiRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(wujiRoot, ".wuji"), 0o755); err != nil {
		t.Fatal(err)
	}
	body := `
capability_drivers:
  text: ember
drivers:
  ember:
    default_model: glow
`
	if err := os.WriteFile(filepath.Join(wujiRoot, ".wuji", "config.yaml"), []byte(strings.TrimSpace(body)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WUJI_ROOT", wujiRoot)

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/providers/ember/models")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d body=%s", resp.StatusCode, raw)
	}

	var out ProviderModelsResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Models) != 1 || out.Models[0].ID != "glow" {
		t.Fatalf("expected imported wuji driver model glow, got models=%+v error=%q", out.Models, out.Error)
	}
}
