package web

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coditary/taiji/internal/session"
)

func TestContextPanelEndpointReturnsNonNullSlices(t *testing.T) {
	srv, root := newTestServer(t)
	sess, err := session.New(root, "", "dummy", "")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	url := ts.URL + "/api/v1/sessions/" + sess.State.ID + "/context?project_root=" + filepath.Clean(root)
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d body=%s", resp.StatusCode, body)
	}

	for _, field := range []string{
		"active_skills",
		"available_skills",
		"decisions",
		"lsp",
		"agents",
		"mcp_servers",
		"todos",
	} {
		if strings.Contains(string(body), `"`+field+`":null`) {
			t.Fatalf("field %q must not be JSON null, body=%s", field, body)
		}
	}
	if strings.Contains(string(body), `"agent_states":null`) {
		t.Fatal("agent_states must not be null")
	}

	var snap ContextPanelSnapshot
	if err := json.Unmarshal(body, &snap); err != nil {
		t.Fatal(err)
	}
	if snap.ActiveSkills == nil || snap.AvailableSkills == nil || snap.Decisions == nil ||
		snap.LSP == nil || snap.Agents == nil || snap.MCPServers == nil || snap.Todos == nil {
		t.Fatalf("decoded nil slice: %+v", snap)
	}
	if snap.AgentStates == nil {
		t.Fatal("agent_states map nil")
	}
}

func TestSettingsGetAndApplyUpdatesSession(t *testing.T) {
	srv, root := newTestServer(t)
	sess, err := session.New(root, "", "dummy", "")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	q := "project_root=" + filepath.Clean(root) + "&session_id=" + sess.State.ID
	getURL := ts.URL + "/api/v1/settings?" + q
	resp, err := http.Get(getURL)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get settings status=%d", resp.StatusCode)
	}

	applyBody, _ := json.Marshal(ApplyWebSettingsRequest{
		Scope:       "chat",
		ProjectRoot: root,
		SessionID:   sess.State.ID,
		SessionName: "Web parity test",
		MaxSteps:    12,
	})
	resp, err = http.Post(ts.URL+"/api/v1/settings", "application/json", bytes.NewReader(applyBody))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("apply status=%d body=%s", resp.StatusCode, body)
	}

	resp, err = http.Get(getURL)
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	var settings WebSettings
	if err := json.Unmarshal(body, &settings); err != nil {
		t.Fatal(err)
	}
	if settings.SessionName != "Web parity test" {
		t.Fatalf("session_name=%q", settings.SessionName)
	}
	if settings.MaxSteps != 12 {
		t.Fatalf("max_steps=%d want 12", settings.MaxSteps)
	}

	loaded, err := session.Load(root, sess.State.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.State.Name != "Web parity test" {
		t.Fatalf("persisted name=%q", loaded.State.Name)
	}
	if loaded.State.Settings.MaxSteps == nil || *loaded.State.Settings.MaxSteps != 12 {
		t.Fatalf("persisted max_steps=%v", loaded.State.Settings.MaxSteps)
	}
}

func TestSettingsApplyUIPrefs(t *testing.T) {
	srv, root := newTestServer(t)
	sess, err := session.New(root, "", "dummy", "")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	applyBody, _ := json.Marshal(map[string]any{
		"scope":        "chat",
		"project_root": root,
		"session_id":   sess.State.ID,
		"ui_theme":     "nord",
		"ui_corners":   "rounded",
		"tool_call_density": "subtree",
		"message_timestamps": true,
	})
	resp, err := http.Post(ts.URL+"/api/v1/settings", "application/json", bytes.NewReader(applyBody))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("apply status=%d body=%s", resp.StatusCode, body)
	}

	q := "project_root=" + filepath.Clean(root) + "&session_id=" + sess.State.ID
	resp, err = http.Get(ts.URL + "/api/v1/settings?" + q)
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	var settings WebSettings
	if err := json.Unmarshal(body, &settings); err != nil {
		t.Fatal(err)
	}
	if settings.UITheme != "nord" {
		t.Fatalf("ui_theme=%q", settings.UITheme)
	}
	if settings.UICorners != "rounded" {
		t.Fatalf("ui_corners=%q", settings.UICorners)
	}
	if settings.ToolCallDensity != "subtree" {
		t.Fatalf("tool_call_density=%q", settings.ToolCallDensity)
	}
	if !settings.MessageTimestamps {
		t.Fatal("expected message_timestamps")
	}
}

func TestSettingsApplySTTAndThemeKey(t *testing.T) {
	srv, root := newTestServer(t)
	sess, err := session.New(root, "", "dummy", "")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	applyBody, _ := json.Marshal(map[string]any{
		"scope":                 "chat",
		"project_root":          root,
		"session_id":            sess.State.ID,
		"stt_enabled":           false,
		"stt_driver":            "llama",
		"stt_language":          "de",
		"key_open_theme_picker": "Ctrl+Y",
		"keybinding_style":      "vim",
	})
	resp, err := http.Post(ts.URL+"/api/v1/settings", "application/json", bytes.NewReader(applyBody))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("apply status=%d body=%s", resp.StatusCode, body)
	}

	q := "project_root=" + filepath.Clean(root) + "&session_id=" + sess.State.ID
	resp, err = http.Get(ts.URL + "/api/v1/settings?" + q)
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	var settings WebSettings
	if err := json.Unmarshal(body, &settings); err != nil {
		t.Fatal(err)
	}
	if settings.STTEnabled {
		t.Fatal("stt_enabled stayed true")
	}
	if settings.STTDriver != "llama" || settings.STTLanguage != "de" {
		t.Fatalf("stt driver=%q lang=%q", settings.STTDriver, settings.STTLanguage)
	}
	if settings.KeyOpenThemePicker != "Ctrl+Y" || settings.KeybindingStyle != "vim" {
		t.Fatalf("keys style=%q theme=%q", settings.KeybindingStyle, settings.KeyOpenThemePicker)
	}
}