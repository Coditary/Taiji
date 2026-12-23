package web

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/tools"
)

func TestResolveEffectivePolicyMultiGroupMergeRules(t *testing.T) {
	tMin1, tMax1 := 0.2, 0.8
	tMin2, tMax2 := 0.0, 1.5

	grpA := GroupRecord{
		ID: "grp_a",
		Capabilities: GroupCapabilities{
			Projects: ProjectCapabilities{Create: true, DeleteOwn: false},
			Chats:    ChatCapabilities{UseCouncil: false, MaxCouncilActors: 1},
		},
		Resources: GroupResources{
			Folders:      ResourceRule{Allow: []string{"/workspace", "/shared"}, Deny: []string{"/secret"}},
			BuiltinTools: ToolResourceRule{Allow: []string{"read", "shell"}, Ask: []string{"write"}, Deny: []string{"rm"}},
			MCPServers:   ResourceRule{Allow: []string{"git", "slack"}, Deny: []string{}},
			SkillsAllow:  []string{"code-review"},
		},
		SettingsPolicy: GroupSettingsPolicy{
			ProviderAllow:  []string{"openai"},
			ModelAllow:     []string{"gpt-4o-mini"},
			TemperatureMin: &tMin1,
			TemperatureMax: &tMax1,
			MaxSteps:       10,
			MaxTokens:      2048,
		},
	}

	grpB := GroupRecord{
		ID: "grp_b",
		Capabilities: GroupCapabilities{
			Projects: ProjectCapabilities{Create: false, DeleteOwn: true},
			Chats:    ChatCapabilities{UseCouncil: true, MaxCouncilActors: 4},
		},
		Resources: GroupResources{
			Folders:      ResourceRule{Allow: []string{"/secret", "/docs"}, Deny: []string{"/shared"}},
			BuiltinTools: ToolResourceRule{Allow: []string{"write"}, Ask: []string{}, Deny: []string{"shell"}},
			MCPServers:   ResourceRule{Allow: []string{"jira"}, Deny: []string{"slack"}},
			SkillsAllow:  []string{"git-helper"},
		},
		SettingsPolicy: GroupSettingsPolicy{
			ProviderAllow:  []string{"anthropic"},
			ModelAllow:     []string{"claude-sonnet"},
			TemperatureMin: &tMin2,
			TemperatureMax: &tMax2,
			MaxSteps:       25,
			MaxTokens:      8192,
		},
	}

	ep := ResolveEffectivePolicy(false, []GroupRecord{grpA, grpB})

	// Capabilities: union (OR)
	if !ep.Capabilities.Projects.Create || !ep.Capabilities.Projects.DeleteOwn || ep.Capabilities.Projects.ManageShared {
		t.Fatalf("unexpected project caps: %+v", ep.Capabilities.Projects)
	}
	if !ep.Capabilities.Chats.UseCouncil || ep.Capabilities.Chats.MaxCouncilActors != 4 {
		t.Fatalf("unexpected chat caps: %+v", ep.Capabilities.Chats)
	}

	// Deny always wins over Allow, regardless of group order
	if containsFold(ep.Resources.Folders.Allow, "/secret") || containsFold(ep.Resources.Folders.Allow, "/shared") {
		t.Fatalf("deny should strip folders from allow: %+v", ep.Resources.Folders)
	}
	if !containsFold(ep.Resources.Folders.Allow, "/workspace") || !containsFold(ep.Resources.Folders.Allow, "/docs") {
		t.Fatalf("allow should union non-denied folders: %+v", ep.Resources.Folders)
	}
	if containsFold(ep.Resources.BuiltinTools.Allow, "shell") {
		t.Fatalf("deny should strip shell from builtin tools allow: %+v", ep.Resources.BuiltinTools)
	}
	if containsFold(ep.Resources.BuiltinTools.Allow, "write") {
		t.Fatalf("ask should take precedence over allow for write: %+v", ep.Resources.BuiltinTools)
	}
	if containsFold(ep.Resources.MCPServers.Allow, "slack") {
		t.Fatalf("deny should strip slack from mcp allow: %+v", ep.Resources.MCPServers)
	}

	// Numeric caps: highest wins
	if ep.SettingsPolicy.MaxSteps != 25 || ep.SettingsPolicy.MaxTokens != 8192 {
		t.Fatalf("expected highest caps 25/8192, got %d/%d", ep.SettingsPolicy.MaxSteps, ep.SettingsPolicy.MaxTokens)
	}
	if ep.SettingsPolicy.TemperatureMin == nil || *ep.SettingsPolicy.TemperatureMin != 0.0 ||
		ep.SettingsPolicy.TemperatureMax == nil || *ep.SettingsPolicy.TemperatureMax != 1.5 {
		t.Fatalf("expected temp range 0.0..1.5, got %v..%v", ep.SettingsPolicy.TemperatureMin, ep.SettingsPolicy.TemperatureMax)
	}
}

func TestIsFolderAllowedBlocksTraversalAndSymlinks(t *testing.T) {
	tmp := t.TempDir()
	allowed := filepath.Join(tmp, "allowed")
	outside := filepath.Join(tmp, "outside")
	if err := os.MkdirAll(allowed, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	escapeLink := filepath.Join(allowed, "escape")
	if err := os.Symlink(outside, escapeLink); err != nil {
		t.Fatal(err)
	}

	rule := ResourceRule{Allow: []string{allowed}, Deny: []string{}}
	if !IsFolderAllowed(filepath.Join(allowed, "sub", "file.txt"), rule) {
		t.Fatal("expected child inside allowed dir to be permitted")
	}
	if IsFolderAllowed(filepath.Join(allowed, "..", "outside", "secret.txt"), rule) {
		t.Fatal("expected traversal ../outside to be blocked")
	}
	if IsFolderAllowed(filepath.Join(escapeLink, "secret.txt"), rule) {
		t.Fatal("expected symlink escaping allowed dir to be blocked")
	}
}

func TestPersonalPreferencesIsolationAndTierEnforcement(t *testing.T) {
	srv, _, _ := newUserTestServer(t)
	h := srv.Handler()
	localAddr := "127.0.0.1:4444"
	userAddr := "192.168.1.55:5555"

	// Create two non-admin users: alice and bob
	doReq(t, h, http.MethodPost, "/api/v1/admin/users", localAddr, CreateUserRequest{
		Username: "alice", Password: "secret", Role: RoleUser,
	}, nil)
	doReq(t, h, http.MethodPost, "/api/v1/admin/users", localAddr, CreateUserRequest{
		Username: "bob", Password: "secret", Role: RoleUser,
	}, nil)

	aliceCookie := sessionCookieFromRecorder(doReq(t, h, http.MethodPost, "/api/v1/auth/login", userAddr, LoginRequest{
		Username: "alice", Password: "secret",
	}, nil))
	bobCookie := sessionCookieFromRecorder(doReq(t, h, http.MethodPost, "/api/v1/auth/login", userAddr, LoginRequest{
		Username: "bob", Password: "secret",
	}, nil))

	// Alice updates personal UX prefs (Tier 1)
	rr := doReq(t, h, http.MethodPatch, "/api/v1/settings/personal", userAddr, map[string]any{
		"ui_theme":         "solarized",
		"keybinding_style": "vim",
		"stt_language":     "de",
	}, aliceCookie)
	if rr.Code != http.StatusOK {
		t.Fatalf("alice personal patch status=%d body=%s", rr.Code, rr.Body.String())
	}

	// Bob must NOT see Alice's theme or vim keybindings
	rr = doReq(t, h, http.MethodGet, "/api/v1/settings/personal", userAddr, nil, bobCookie)
	if rr.Code != http.StatusOK {
		t.Fatalf("bob personal get status=%d body=%s", rr.Code, rr.Body.String())
	}
	var bobPrefs WebSettings
	_ = json.NewDecoder(rr.Body).Decode(&bobPrefs)
	if bobPrefs.UITheme == "solarized" || bobPrefs.KeybindingStyle == "vim" {
		t.Fatalf("alice prefs leaked to bob: theme=%q keys=%q", bobPrefs.UITheme, bobPrefs.KeybindingStyle)
	}

	// Host config must NOT have been mutated by Alice
	if srv.rt.Config.UI.KeybindingStyle == "vim" {
		t.Fatal("alice personal setting mutated global host config")
	}

	// Alice trying to touch Tier 3 host audio / permissions must get 403 Forbidden
	for _, payload := range []map[string]any{
		{"stt_capture_device": "/dev/dsp"},
		{"stt_driver": "llama"},
		{"stt_model": "huge-whisper"},
		{"stt_backend": "openai_compat"},
		{"stt_base_url": "https://api.openai.com/v1"},
		{"stt_api_key_env": "OPENAI_API_KEY"},
		{"stt_command": "whisper-cli -f {audio}"},
		{"permissions": []PermissionRule{{Action: "shell", Resource: "*", Effect: "allow"}}},
		{"max_steps": 50},
		{"auto_compact_context_pct": 80},
	} {
		rr = doReq(t, h, http.MethodPatch, "/api/v1/settings/personal", userAddr, payload, aliceCookie)
		if rr.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for payload %v, got %d body=%s", payload, rr.Code, rr.Body.String())
		}
	}
}

func TestClampSessionForExecutionEnforcesRevokedGroupPolicy(t *testing.T) {
	tmp := t.TempDir()
	sess, err := session.New(tmp, "s1", "dummy", "")
	if err != nil {
		t.Fatal(err)
	}
	bigSteps := 100
	bigTokens := 64000
	memOn := true
	sess.State.Settings.MaxSteps = &bigSteps
	sess.State.Settings.MaxTokens = &bigTokens
	sess.State.Settings.MemoryEnabled = &memOn
	sess.State.Settings.CouncilEnabled = true
	sess.State.Settings.CouncilActors = []string{"a", "b", "c"}
	sess.State.Settings.MCPServers = []string{"git", "blocked"}
	sess.State.Settings.BuiltinToolsAllow = []string{"read", "shell"}

	cfg := &taijicfg.Config{Root: tmp}
	cfg.Agent.MaxSteps = 50

	pol := ResolveEffectivePolicy(false, []GroupRecord{{
		ID: "grp_limited",
		Capabilities: GroupCapabilities{
			Chats: ChatCapabilities{UseCouncil: false},
		},
		Resources: GroupResources{
			MCPServers:   ResourceRule{Allow: []string{"git"}, Deny: []string{"blocked"}},
			BuiltinTools: ToolResourceRule{Allow: []string{"read"}, Deny: []string{"shell"}},
		},
		SettingsPolicy: GroupSettingsPolicy{
			MaxSteps:          5,
			MaxTokens:         1024,
			AllowMemoryToggle: false,
		},
	}})

	clampedCfg := clampSessionForExecution(cfg, sess, pol)
	if *sess.State.Settings.MaxSteps != 5 || clampedCfg.Agent.MaxSteps != 5 {
		t.Fatalf("max_steps not clamped: sess=%d cfg=%d", *sess.State.Settings.MaxSteps, clampedCfg.Agent.MaxSteps)
	}
	if *sess.State.Settings.MaxTokens != 1024 {
		t.Fatalf("max_tokens not clamped: %d", *sess.State.Settings.MaxTokens)
	}
	if sess.State.Settings.CouncilEnabled || len(sess.State.Settings.CouncilActors) != 0 {
		t.Fatal("council should be disabled when revoked")
	}
	if *sess.State.Settings.MemoryEnabled {
		t.Fatal("memory should be forced off when revoked")
	}
	if len(sess.State.Settings.MCPServers) != 1 || sess.State.Settings.MCPServers[0] != "git" {
		t.Fatalf("unexpected clamped mcp servers: %v", sess.State.Settings.MCPServers)
	}
	if len(sess.State.Settings.BuiltinToolsAllow) != 1 || sess.State.Settings.BuiltinToolsAllow[0] != "read" {
		t.Fatalf("unexpected clamped builtin tools: %v", sess.State.Settings.BuiltinToolsAllow)
	}
}

func TestPointerPatchPreservesUntouchedTier1Booleans(t *testing.T) {
	srv, _, _ := newUserTestServer(t)
	h := srv.Handler()
	localAddr := "127.0.0.1:4444"
	userAddr := "192.168.1.55:5555"

	doReq(t, h, http.MethodPost, "/api/v1/admin/users", localAddr, CreateUserRequest{
		Username: "dana", Password: "secret", Role: RoleUser,
	}, nil)
	cookie := sessionCookieFromRecorder(doReq(t, h, http.MethodPost, "/api/v1/auth/login", userAddr, LoginRequest{
		Username: "dana", Password: "secret",
	}, nil))

	// First set multiple Tier-1 booleans to true
	rr := doReq(t, h, http.MethodPatch, "/api/v1/settings/personal", userAddr, map[string]any{
		"message_timestamps": true,
		"reduce_motion":      true,
		"code_block_wrap":    false,
	}, cookie)
	if rr.Code != http.StatusOK {
		t.Fatalf("initial patch status=%d body=%s", rr.Code, rr.Body.String())
	}

	// Now send a NESTED partial update touching ONLY code_block_wrap
	rr = doReq(t, h, http.MethodPatch, "/api/v1/settings/personal", userAddr, map[string]any{
		"appearance": map[string]any{
			"code_block_wrap": true,
		},
	}, cookie)
	if rr.Code != http.StatusOK {
		t.Fatalf("nested patch status=%d body=%s", rr.Code, rr.Body.String())
	}

	// Untouched booleans MUST remain true
	rr = doReq(t, h, http.MethodGet, "/api/v1/settings/personal", userAddr, nil, cookie)
	var got WebSettings
	_ = json.NewDecoder(rr.Body).Decode(&got)
	if !got.CodeBlockWrap || !got.MessageTimestamps || !got.ReduceMotion {
		t.Fatalf("partial nested patch wiped booleans: wrap=%v ts=%v motion=%v",
			got.CodeBlockWrap, got.MessageTimestamps, got.ReduceMotion)
	}
}

func TestChainOfThoughtAndAutoCompactValidationAndPersistence(t *testing.T) {
	srv, _, _ := newUserTestServer(t)
	h := srv.Handler()
	localAddr := "127.0.0.1:4444"
	userAddr := "192.168.1.55:5555"

	rr := doReq(t, h, http.MethodPost, "/api/v1/admin/users", localAddr, CreateUserRequest{
		Username: "erin", Password: "secret", Role: RoleUser,
	}, nil)
	var erin UserSummary
	_ = json.NewDecoder(rr.Body).Decode(&erin)
	cookie := sessionCookieFromRecorder(doReq(t, h, http.MethodPost, "/api/v1/auth/login", userAddr, LoginRequest{
		Username: "erin", Password: "secret",
	}, nil))

	rr = doReq(t, h, http.MethodPost, "/api/v1/sessions", userAddr, CreateSessionRequest{
		ProjectRoot: userWorkspaceAlias,
		Provider:    "capture",
	}, cookie)
	var created CreateSessionResponse
	_ = json.NewDecoder(rr.Body).Decode(&created)

	// chain_of_thought must be rejected with 403 when allow_thinking_level is false
	rr = doReq(t, h, http.MethodPost, "/api/v1/settings", userAddr, map[string]any{
		"scope":            "chat",
		"project_root":     userWorkspaceAlias,
		"session_id":       created.SessionID,
		"chain_of_thought": "full",
	}, cookie)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for chain_of_thought without policy, got %d body=%s", rr.Code, rr.Body.String())
	}

	// Create group allowing auto_compact between 50..85 (NOT 0!)
	rr = doReq(t, h, http.MethodPost, "/api/v1/admin/groups", localAddr, UpsertGroupRequest{
		ID:   "grp_compact",
		Name: "Compact Users",
		SettingsPolicy: GroupSettingsPolicy{
			MaxAutoCompactPct:       85,
			AllowDisableAutoCompact: false,
		},
	}, nil)
	if rr.Code != http.StatusCreated {
		t.Fatalf("create grp_compact status=%d body=%s", rr.Code, rr.Body.String())
	}
	doReq(t, h, http.MethodPatch, "/api/v1/admin/users/"+erin.ID, localAddr, UpdateUserRequest{
		GroupIDs: []string{DefaultGroupID, "grp_compact"},
	}, nil)

	// 0 (disable), 1 (too low), and 95 (above cap) must all be rejected with 403
	for _, bad := range []int{0, 1, 95} {
		rr = doReq(t, h, http.MethodPost, "/api/v1/settings", userAddr, map[string]any{
			"scope":                    "chat",
			"project_root":             userWorkspaceAlias,
			"session_id":               created.SessionID,
			"auto_compact_context_pct": bad,
		}, cookie)
		if rr.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for auto_compact_context_pct=%d, got %d body=%s", bad, rr.Code, rr.Body.String())
		}
	}

	// Valid value (75) must succeed AND persist when fetched back
	rr = doReq(t, h, http.MethodPost, "/api/v1/settings", userAddr, map[string]any{
		"scope":                    "chat",
		"project_root":             userWorkspaceAlias,
		"session_id":               created.SessionID,
		"auto_compact_context_pct": 75,
	}, cookie)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 for auto_compact_context_pct=75, got %d body=%s", rr.Code, rr.Body.String())
	}
	rr = doReq(t, h, http.MethodGet, "/api/v1/settings?project_root="+userWorkspaceAlias+"&session_id="+created.SessionID, userAddr, nil, cookie)
	var st WebSettings
	_ = json.NewDecoder(rr.Body).Decode(&st)
	if st.Appearance.AutoCompactContextPct != 75 {
		t.Fatalf("expected persisted auto_compact_context_pct=75, got %d", st.Appearance.AutoCompactContextPct)
	}
}

type fakeTool struct{ name string }

func (f fakeTool) Name() string                                            { return f.name }
func (f fakeTool) Description() string                                     { return "fake" }
func (f fakeTool) Parameters() map[string]any                              { return map[string]any{} }
func (f fakeTool) Run(_ context.Context, _ map[string]any) (string, error) { return "ok", nil }

func TestBuildPolicyFilteredRegistryHardBlocksShellAndGuardsFolders(t *testing.T) {
	tmp := t.TempDir()
	allowedDir := filepath.Join(tmp, "allowed")
	secretDir := filepath.Join(tmp, "secret")
	if err := os.MkdirAll(allowedDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(secretDir, 0o700); err != nil {
		t.Fatal(err)
	}

	base := tools.NewRegistry()
	base.Register(fakeTool{name: "read_file"})
	base.Register(fakeTool{name: "shell"})
	base.Register(fakeTool{name: "bg_process"})

	// Even if an admin accidentally ticks shell in builtin_tools.allow, non-admins MUST NOT get it!
	pol := ResolveEffectivePolicy(false, []GroupRecord{{
		ID: "grp_oops",
		Resources: GroupResources{
			Folders:      ResourceRule{Allow: []string{allowedDir}},
			BuiltinTools: ToolResourceRule{Allow: []string{"read_file", "shell", "bg_process"}},
		},
	}})

	filtered := buildPolicyFilteredRegistry(base, nil, pol, allowedDir)
	if _, ok := filtered.Get("shell"); ok {
		t.Fatal("shell MUST be hard-blocked for non-admins even when listed in group allow")
	}
	if _, ok := filtered.Get("bg_process"); ok {
		t.Fatal("bg_process MUST be hard-blocked for non-admins")
	}
	if _, ok := filtered.Get("read_file"); !ok {
		t.Fatal("read_file should be available when allowed by group policy")
	}

	// Folder guard MUST allow path inside allowedDir and block traversal to secretDir
	if _, err := filtered.Run(context.Background(), "read_file", `{"path":"`+filepath.Join(allowedDir, "ok.txt")+`"}`); err != nil {
		t.Fatalf("expected allowed path to pass guard, got: %v", err)
	}
	if _, err := filtered.Run(context.Background(), "read_file", `{"path":"`+filepath.Join(allowedDir, "..", "secret", "key.txt")+`"}`); err == nil {
		t.Fatal("expected traversal path outside allowed folder to be rejected")
	}
}

func TestDefaultUsersCanUseLlamaAndModels(t *testing.T) {
	def := defaultUsersGroup()
	pol := ResolveEffectivePolicy(false, []GroupRecord{def})

	// Non-admin default user MUST be allowed to pick llama and any llama model.
	raw := map[string]json.RawMessage{
		"provider": json.RawMessage(`"llama"`),
		"model":    json.RawMessage(`"gemma4:26b-128k-nothink"`),
	}
	req := ApplyWebSettingsRequest{
		Scope:    "chat",
		Provider: "llama",
		Model:    "gemma4:26b-128k-nothink",
	}
	if err := validateNonAdminSettingsUpdate(req, raw, pol); err != nil {
		t.Fatalf("expected default user to be allowed to select llama + model, got: %v", err)
	}

	// Non-admin default user MUST still be blocked from switching to non-allowed providers (e.g. openai).
	badRaw := map[string]json.RawMessage{
		"provider": json.RawMessage(`"openai"`),
	}
	badReq := ApplyWebSettingsRequest{
		Scope:    "chat",
		Provider: "openai",
	}
	if err := validateNonAdminSettingsUpdate(badReq, badRaw, pol); err == nil {
		t.Fatal("expected default user to be forbidden from selecting openai provider")
	}
}
