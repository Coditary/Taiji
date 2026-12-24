package web

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coditary/taiji/internal/events"
	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/tools"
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
		snap.LSP == nil || snap.Agents == nil || snap.MCPServers == nil || snap.Todos == nil ||
		snap.ContextBreakdown == nil {
		t.Fatalf("decoded nil slice: %+v", snap)
	}
	if snap.AgentStates == nil {
		t.Fatal("agent_states map nil")
	}
}

func TestContextPanelIncludesSubAgentParentsAndStructuredStateEntries(t *testing.T) {
	srv, root := newTestServer(t)
	sess, err := session.New(root, "", "dummy", "")
	if err != nil {
		t.Fatal(err)
	}
	sess.State.Settings.EnsureAgents()
	parentID := sess.State.Settings.ActiveAgentID()
	sa := sess.State.Settings.OpenSubAgentWithParent("Researcher", parentID, true, nil)
	sess.State.Settings.KeepSubAgent(sa.ID, nil)
	if err := sess.State.Settings.SetAgentStateValue(sa.ID, "mode", "deep_search"); err != nil {
		t.Fatal(err)
	}
	if err := sess.State.Settings.SetAgentStateValue(sa.ID, "matches", "14"); err != nil {
		t.Fatal(err)
	}
	if err := sess.Save(); err != nil {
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

	var snap ContextPanelSnapshot
	if err := json.Unmarshal(body, &snap); err != nil {
		t.Fatal(err)
	}

	var foundParent, foundChild bool
	for _, ag := range snap.Agents {
		if ag.ID == parentID {
			foundParent = true
			if ag.Status != "idle" {
				t.Fatalf("parent status=%q want idle", ag.Status)
			}
		}
		if ag.ID == sa.ID {
			foundChild = true
			if ag.ParentID != parentID {
				t.Fatalf("child parent_id=%q want %q", ag.ParentID, parentID)
			}
			if ag.Status != "done" {
				t.Fatalf("child status=%q want done", ag.Status)
			}
		}
	}
	if !foundParent || !foundChild {
		t.Fatalf("missing agents: parent=%v child=%v agents=%+v", foundParent, foundChild, snap.Agents)
	}
	if snap.AgentStateEntries[sa.ID]["mode"] != "deep_search" || snap.AgentStateEntries[sa.ID]["matches"] != "14" {
		t.Fatalf("agent_state_entries[%q]=%+v", sa.ID, snap.AgentStateEntries[sa.ID])
	}
}

func TestContextPanelIncludesToolCallSummary(t *testing.T) {
	srv, root := newTestServer(t)
	sess, err := session.New(root, "", "dummy", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := sess.Events.Emit(events.Event{Type: events.TypeToolCall, ToolName: "grep"}); err != nil {
		t.Fatal(err)
	}
	if err := sess.Events.Emit(events.Event{Type: events.TypeToolCall, ToolName: "read_file"}); err != nil {
		t.Fatal(err)
	}
	if err := sess.Events.Emit(events.Event{Type: events.TypeToolCall, ToolName: "grep"}); err != nil {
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

	var snap ContextPanelSnapshot
	if err := json.Unmarshal(body, &snap); err != nil {
		t.Fatal(err)
	}
	if len(snap.ToolCalls) < 2 {
		t.Fatalf("tool_calls=%+v want at least grep and read_file", snap.ToolCalls)
	}
	if snap.ToolCalls[0].Name != "grep" || snap.ToolCalls[0].Count != 2 || snap.ToolCalls[0].Permission != "ALW" {
		t.Fatalf("tool_calls[0]=%+v want grep x2 ALW", snap.ToolCalls[0])
	}
	if snap.ToolCalls[1].Name != "read_file" || snap.ToolCalls[1].Count != 1 || snap.ToolCalls[1].Permission != "ALW" {
		t.Fatalf("tool_calls[1]=%+v want read_file x1 ALW", snap.ToolCalls[1])
	}
	if snap.Capabilities.ToolsPolicy != "ASK" || snap.Capabilities.SkillsPolicy != "AUTO" {
		t.Fatalf("capabilities=%+v", snap.Capabilities)
	}
}

type stubPanelTool struct{ name string }

func (s stubPanelTool) Name() string                                      { return s.name }
func (s stubPanelTool) Description() string                               { return s.name }
func (s stubPanelTool) Parameters() map[string]any                        { return map[string]any{} }
func (s stubPanelTool) Run(_ context.Context, _ map[string]any) (string, error) { return "", nil }

func TestContextPanelListsAllRegisteredBuiltinToolsDynamically(t *testing.T) {
	srv, root := newTestServer(t)
	reg := tools.NewRegistry()
	reg.Register(stubPanelTool{name: "read_file"})
	reg.Register(stubPanelTool{name: "grep"})
	reg.Register(stubPanelTool{name: "shell"})
	reg.Register(stubPanelTool{name: "mcp__fs__read"})
	srv.rt.Tools = reg

	sess, err := session.New(root, "", "dummy", "")
	if err != nil {
		t.Fatal(err)
	}
	_ = sess.Events.Emit(events.Event{Type: events.TypeToolCall, ToolName: "turn_route"})
	_ = sess.Events.Emit(events.Event{Type: events.TypeToolCall, ToolName: "grep"})
	_ = sess.Events.Emit(events.Event{Type: events.TypeToolCall, ToolName: "grep"})

	snap := BuildContextPanelSnapshot(srv.rt, root, sess)
	if len(snap.ToolCalls) != 3 {
		t.Fatalf("tool_calls=%+v want 3 builtin tools (no turn_route, no mcp__)", snap.ToolCalls)
	}
	if snap.ToolCalls[0].Name != "grep" || snap.ToolCalls[0].Count != 2 {
		t.Fatalf("tool_calls[0]=%+v want grep x2", snap.ToolCalls[0])
	}
	if snap.ToolCalls[1].Name != "read_file" || snap.ToolCalls[1].Count != 0 {
		t.Fatalf("tool_calls[1]=%+v want read_file x0", snap.ToolCalls[1])
	}
	if snap.ToolCalls[2].Name != "shell" || snap.ToolCalls[2].Count != 0 {
		t.Fatalf("tool_calls[2]=%+v want shell x0", snap.ToolCalls[2])
	}
	if snap.Capabilities.MCPToolCount != 1 {
		t.Fatalf("mcp_tool_count=%d want 1", snap.Capabilities.MCPToolCount)
	}
}

func TestSetToolPermissionCyclesAndPersists(t *testing.T) {
	srv, root := newTestServer(t)
	sess, err := session.New(root, "", "dummy", "")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	for _, want := range []struct {
		effect string
		badge  string
	}{
		{"ask", "ASK"},
		{"deny", "DNY"},
		{"allow", "ALW*"},
	} {
		payload, _ := json.Marshal(map[string]any{
			"project_root": root,
			"tool_name":    "grep",
			"effect":       want.effect,
		})
		resp, err := http.Post(ts.URL+"/api/v1/sessions/"+sess.State.ID+"/tools/permission", "application/json", bytes.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("effect=%s status=%d body=%s", want.effect, resp.StatusCode, body)
		}
		var snap ContextPanelSnapshot
		if err := json.Unmarshal(body, &snap); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, tc := range snap.ToolCalls {
			if tc.Name == "grep" {
				found = true
				if tc.Permission != want.badge {
					t.Fatalf("effect=%s grep permission=%q want %q", want.effect, tc.Permission, want.badge)
				}
			}
		}
		if !found {
			t.Fatalf("effect=%s grep missing from tool_calls", want.effect)
		}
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