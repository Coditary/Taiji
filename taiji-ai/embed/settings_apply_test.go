package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/session"
)

func TestApplySessionModelOverrideKeepsNonDefaultModel(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	root := t.TempDir()
	cfg := &taijicfg.Config{
		Root: root,
		Providers: map[string]taijicfg.ProviderConfig{
			"gemma4": {
				Type:       "wuji",
				ProviderID: "llama",
				Model:      "ollama/gemma4_26b-128k-nothink.gguf",
			},
			"gemma4e2b": {
				Type:       "wuji",
				ProviderID: "llama",
				Model:      "ollama/gemma4_e2b.gguf",
			},
		},
	}
	s, err := session.New(root, "m1", "gemma4", "chat")
	if err != nil {
		t.Fatal(err)
	}
	h := &runtimeHandle{cfg: cfg, session: s, workDir: root}

	payload := settingsPayload{
		Scope:        "chat",
		Provider:     "gemma4",
		Model:        "gemma4_e2b",
		ModelDefault: "gemma4_26b-128k-nothink",
	}
	if err := applySettingsPayload(h, payload); err != nil {
		t.Fatal(err)
	}
	if got := s.State.Settings.Model; got != "gemma4_e2b" {
		t.Fatalf("model=%q want gemma4_e2b", got)
	}

	payload2 := buildSettingsPayload(h, "chat")
	if payload2.Model != "gemma4_e2b" {
		t.Fatalf("reload model=%q want gemma4_e2b", payload2.Model)
	}
	if payload2.ModelDefault != "gemma4_26b-128k-nothink" {
		t.Fatalf("model_default=%q want provider default untouched", payload2.ModelDefault)
	}

	path := filepath.Join(root, ".taiji", "sessions", "m1.json")
	s2, err := session.Load(root, "m1")
	if err != nil {
		t.Fatal(err)
	}
	if s2.State.Settings.Model != "gemma4_e2b" {
		t.Fatalf("persisted model=%q path=%s", s2.State.Settings.Model, path)
	}
	if cfg.Providers["gemma4"].Model != "ollama/gemma4_26b-128k-nothink.gguf" {
		t.Fatalf("chat override must not mutate provider default model=%q", cfg.Providers["gemma4"].Model)
	}
}

func TestApplySessionModelOverrideClearsWhenMatchesDefault(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	root := t.TempDir()
	cfg := &taijicfg.Config{
		Root: root,
		Providers: map[string]taijicfg.ProviderConfig{
			"gemma4": {Model: "ollama/gemma4_26b-128k-nothink.gguf"},
		},
	}
	s, err := session.New(root, "m2", "gemma4", "chat")
	if err != nil {
		t.Fatal(err)
	}
	s.State.Settings.Model = "gemma4_e2b"
	h := &runtimeHandle{cfg: cfg, session: s, workDir: root}
	payload := settingsPayload{
		Scope:        "chat",
		Provider:     "gemma4",
		Model:        "gemma4_26b-128k-nothink",
		ModelDefault: "gemma4_26b-128k-nothink",
	}
	if err := applySettingsPayload(h, payload); err != nil {
		t.Fatal(err)
	}
	if s.State.Settings.Model != "" {
		t.Fatalf("model=%q want empty override", s.State.Settings.Model)
	}
}

func TestSetActiveSessionModelPinsChoiceAndKeepsOtherSettings(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	root := t.TempDir()
	cfg := &taijicfg.Config{
		Root: root,
		Providers: map[string]taijicfg.ProviderConfig{
			"local": {Model: "ollama/alpha.gguf"},
		},
	}
	s, err := session.New(root, "m3", "local", "chat")
	if err != nil {
		t.Fatal(err)
	}
	s.State.Settings.SkillsAllow = []string{"keep-me"}
	h := &runtimeHandle{cfg: cfg, session: s, workDir: root}
	if err := setActiveSessionModel(h, "beta-model"); err != nil {
		t.Fatal(err)
	}
	if got := s.State.Settings.Model; got != "beta-model" {
		t.Fatalf("model=%q", got)
	}
	if len(s.State.Settings.SkillsAllow) != 1 || s.State.Settings.SkillsAllow[0] != "keep-me" {
		t.Fatalf("skills=%v", s.State.Settings.SkillsAllow)
	}
	if !strings.Contains(cfg.Providers["local"].Model, "alpha") {
		t.Fatalf("session model change must not mutate provider default=%q", cfg.Providers["local"].Model)
	}

	s2, err := session.New(root, "m4", "local", "chat")
	if err != nil {
		t.Fatal(err)
	}
	h.session = s2
	if err := setActiveSessionModel(h, "gamma"); err != nil {
		t.Fatal(err)
	}
	if s2.State.Settings.Model != "gamma" {
		t.Fatalf("second model=%q", s2.State.Settings.Model)
	}
	if s.State.Settings.Model != "beta-model" {
		t.Fatalf("first session model should remain beta-model, got %q", s.State.Settings.Model)
	}
}

func TestSetActiveSessionModelRejectsEmptyAndMissingRuntime(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	root := t.TempDir()
	cfg := &taijicfg.Config{
		Root:      root,
		Providers: map[string]taijicfg.ProviderConfig{"local": {Model: "alpha"}},
	}
	s, err := session.New(root, "m5", "local", "chat")
	if err != nil {
		t.Fatal(err)
	}
	h := &runtimeHandle{cfg: cfg, session: s, workDir: root}
	if err := setActiveSessionModel(h, "  "); err == nil {
		t.Fatal("empty model should fail")
	}
	if err := setActiveSessionModel(nil, "alpha"); err == nil {
		t.Fatal("nil runtime should fail")
	}
	h.session = nil
	if err := setActiveSessionModel(h, "alpha"); err == nil {
		t.Fatal("missing session should fail")
	}
}

func TestApplySettingsFollowTheNextFolder(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	rootA := t.TempDir()
	cfgA := &taijicfg.Config{
		Root:         rootA,
		StorageLocal: true,
		Providers: map[string]taijicfg.ProviderConfig{
			"gemma4": {Model: "alpha"},
		},
	}
	sessA, err := session.New(rootA, "a", "other", "chat")
	if err != nil {
		t.Fatal(err)
	}
	sessA.State.Name = "Chat A"
	h := &runtimeHandle{cfg: cfgA, session: sessA, workDir: rootA}
	steps := 12
	if err := applySettingsPayload(h, settingsPayload{
		Scope:          "chat",
		Provider:       "gemma4",
		Presentation:   "whatsapp",
		MaxSteps:       steps,
		ChainOfThought: "full",
		SessionName:    "Chat A",
	}); err != nil {
		t.Fatal(err)
	}

	rootB := t.TempDir()
	cfgB := &taijicfg.Config{
		Root:         rootB,
		StorageLocal: true,
		Providers: map[string]taijicfg.ProviderConfig{
			"gemma4": {Model: "beta"},
		},
	}
	sessB, err := session.New(rootB, "b", "other", "chat")
	if err != nil {
		t.Fatal(err)
	}
	sessB.State.Name = "Chat B"
	next := &runtimeHandle{cfg: cfgB, workDir: rootB}
	next.setSession(sessB)

	if sessB.State.Name != "Chat B" {
		t.Fatalf("session name = %q", sessB.State.Name)
	}
	// Chat-scoped save in Folder A must NOT bleed into Folder B's session.
	if sessB.State.Provider != "other" {
		t.Fatalf("provider = %q, want session-specific 'other'", sessB.State.Provider)
	}
	if sessB.State.Settings.Presentation != "" {
		t.Fatalf("presentation = %q, want empty", sessB.State.Settings.Presentation)
	}
	if sessB.State.Settings.MaxSteps != nil {
		t.Fatalf("max_steps = %v, want nil", sessB.State.Settings.MaxSteps)
	}
	got := buildSettingsPayload(next, "chat")
	if got.Provider != "other" {
		t.Fatalf("settings in other folder = %+v", got)
	}
}

func TestApplyUserScopeDefaultsWithoutSessionInheritInNewProjectAndChat(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	rootA := t.TempDir()
	cfgA := &taijicfg.Config{
		Root:         rootA,
		StorageLocal: true,
		Providers: map[string]taijicfg.ProviderConfig{
			"gemma4": {Model: "alpha"},
		},
	}
	h := &runtimeHandle{cfg: cfgA, session: nil, workDir: rootA}
	if err := applySettingsPayload(h, settingsPayload{
		Scope:          "user",
		Provider:       "gemma4",
		Model:          "alpha-custom",
		Presentation:   "story",
		MaxSteps:       18,
		ChainOfThought: "prompt",
		UITheme:        "gruvbox_dark",
	}); err != nil {
		t.Fatalf("apply user scope without session: %v", err)
	}

	rootB := t.TempDir()
	cfgB, err := taijicfg.LoadAt(rootB, taijicfg.LoadOptions{Local: true})
	if err != nil {
		t.Fatal(err)
	}
	sessB, err := session.New(rootB, "new-chat", "", "chat")
	if err != nil {
		t.Fatal(err)
	}
	next := &runtimeHandle{cfg: cfgB, workDir: rootB}
	next.setSession(sessB)

	if cfgB.UI.Theme != "gruvbox_dark" {
		t.Fatalf("cfgB.UI.Theme = %q, want gruvbox_dark", cfgB.UI.Theme)
	}
	if sessB.State.Provider != "gemma4" {
		t.Fatalf("sessB.State.Provider = %q, want gemma4", sessB.State.Provider)
	}
	if sessB.State.Settings.Model != "alpha-custom" {
		t.Fatalf("sessB.State.Settings.Model = %q, want alpha-custom", sessB.State.Settings.Model)
	}
	if sessB.State.Settings.Presentation != "story" {
		t.Fatalf("sessB.State.Settings.Presentation = %q, want story", sessB.State.Settings.Presentation)
	}
	if sessB.State.Settings.MaxSteps == nil || *sessB.State.Settings.MaxSteps != 18 {
		t.Fatalf("sessB.State.Settings.MaxSteps = %v, want 18", sessB.State.Settings.MaxSteps)
	}
	if sessB.State.Settings.ChainOfThought != "prompt" {
		t.Fatalf("sessB.State.Settings.ChainOfThought = %q, want prompt", sessB.State.Settings.ChainOfThought)
	}
}

func TestSetActiveSessionModelFollowsTheNextFolder(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	rootA := t.TempDir()
	cfgA := &taijicfg.Config{
		Root: rootA,
		Providers: map[string]taijicfg.ProviderConfig{
			"local": {Model: "alpha"},
		},
	}
	sessA, err := session.New(rootA, "a", "local", "chat")
	if err != nil {
		t.Fatal(err)
	}
	h := &runtimeHandle{cfg: cfgA, session: sessA, workDir: rootA}
	if err := setActiveSessionModel(h, "beta-model"); err != nil {
		t.Fatal(err)
	}

	rootB := t.TempDir()
	cfgB := &taijicfg.Config{
		Root: rootB,
		Providers: map[string]taijicfg.ProviderConfig{
			"local": {Model: "alpha"},
		},
	}
	sessB, err := session.New(rootB, "b", "local", "chat")
	if err != nil {
		t.Fatal(err)
	}
	next := &runtimeHandle{cfg: cfgB, workDir: rootB}
	next.setSession(sessB)
	if sessB.State.Settings.Model != "" {
		t.Fatalf("session model change in folder A must not bleed into folder B: %q", sessB.State.Settings.Model)
	}
	if !strings.Contains(cfgB.Providers["local"].Model, "alpha") {
		t.Fatalf("next folder provider model=%q want unchanged alpha", cfgB.Providers["local"].Model)
	}
}

func TestSetActiveSessionModelSecondChoiceReplacesTheFirst(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	root := t.TempDir()
	cfg := &taijicfg.Config{
		Root: root,
		Providers: map[string]taijicfg.ProviderConfig{
			"local": {Model: "alpha"},
		},
	}
	sess, err := session.New(root, "c", "local", "chat")
	if err != nil {
		t.Fatal(err)
	}
	h := &runtimeHandle{cfg: cfg, session: sess, workDir: root}
	if err := setActiveSessionModel(h, "beta-model"); err != nil {
		t.Fatal(err)
	}
	if err := setActiveSessionModel(h, "gamma-model"); err != nil {
		t.Fatal(err)
	}
	other, err := session.New(root, "d", "local", "chat")
	if err != nil {
		t.Fatal(err)
	}
	h.setSession(other)
	if other.State.Settings.Model != "" {
		t.Fatalf("other session must not inherit first session's model=%q", other.State.Settings.Model)
	}
	if sess.State.Settings.Model != "gamma-model" {
		t.Fatalf("original session model=%q want gamma-model", sess.State.Settings.Model)
	}
}

func TestSetActiveSessionModelKeepsOtherGlobalChatFields(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	if err := taijicfg.SaveGlobalChat(map[string]any{"presentation": "whatsapp"}); err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	cfg := &taijicfg.Config{
		Root: root,
		Providers: map[string]taijicfg.ProviderConfig{
			"local": {Model: "alpha"},
		},
	}
	sess, err := session.New(root, "e", "local", "chat")
	if err != nil {
		t.Fatal(err)
	}
	h := &runtimeHandle{cfg: cfg, session: sess, workDir: root}
	if err := setActiveSessionModel(h, "beta-model"); err != nil {
		t.Fatal(err)
	}
	chat, ok := taijicfg.LoadGlobalChat()
	if !ok {
		t.Fatal("global chat missing")
	}
	if chat["presentation"] != "whatsapp" {
		t.Fatalf("presentation=%v", chat["presentation"])
	}
	if chat["model"] != nil {
		t.Fatalf("session model change must not overwrite GlobalChat model=%v", chat["model"])
	}
}

func TestBuildSettingsToolLabelsLocaleFollowsUILocale(t *testing.T) {
	root := t.TempDir()
	cfg := &taijicfg.Config{
		Root: root,
		UI:   taijicfg.UIConfig{Locale: "de"},
		Providers: map[string]taijicfg.ProviderConfig{
			"local": {Model: "alpha"},
		},
	}
	sess, err := session.New(root, "loc", "local", "chat")
	if err != nil {
		t.Fatal(err)
	}
	sess.State.Settings.ToolLabelsLocale = "fr"
	h := &runtimeHandle{cfg: cfg, session: sess, workDir: root}
	got := buildSettingsPayload(h, "chat")
	if got.ToolLabelsLocale != "de" {
		t.Fatalf("tool_labels_locale=%q", got.ToolLabelsLocale)
	}
	if got.UILocale != "de" {
		t.Fatalf("ui_locale=%q", got.UILocale)
	}
}

func TestBuildSettingsToolLabelsLocaleJapanese(t *testing.T) {
	root := t.TempDir()
	cfg := &taijicfg.Config{
		Root: root,
		UI:   taijicfg.UIConfig{Locale: "ja"},
		Providers: map[string]taijicfg.ProviderConfig{
			"local": {Model: "alpha"},
		},
	}
	sess, err := session.New(root, "loc2", "local", "chat")
	if err != nil {
		t.Fatal(err)
	}
	h := &runtimeHandle{cfg: cfg, session: sess, workDir: root}
	got := buildSettingsPayload(h, "chat")
	if got.ToolLabelsLocale != "ja" {
		t.Fatalf("tool_labels_locale=%q", got.ToolLabelsLocale)
	}
}

func TestBuildSettingsToolLabelsLocaleDefaultsToEnglish(t *testing.T) {
	root := t.TempDir()
	cfg := &taijicfg.Config{
		Root: root,
		Providers: map[string]taijicfg.ProviderConfig{
			"local": {Model: "alpha"},
		},
	}
	sess, err := session.New(root, "loc3", "local", "chat")
	if err != nil {
		t.Fatal(err)
	}
	h := &runtimeHandle{cfg: cfg, session: sess, workDir: root}
	got := buildSettingsPayload(h, "chat")
	if got.ToolLabelsLocale != "en" {
		t.Fatalf("tool_labels_locale=%q", got.ToolLabelsLocale)
	}
}

func TestApplyCatalogLimitsKeepsMaxTokensWithoutTemperature(t *testing.T) {
	maxTokens := 2048
	temp := 0.4
	st := session.Settings{Temperature: &temp, MaxTokens: &maxTokens}
	applyCatalogCapabilityLimits(settingsPayload{
		ModelCatalogKnown:       true,
		ModelCatalogTemperature: false,
		ModelCatalogOutput:      8192,
	}, &st)
	if st.Temperature != nil {
		t.Fatal("temperature should be cleared")
	}
	if st.MaxTokens == nil || *st.MaxTokens != 2048 {
		t.Fatalf("max_tokens=%v", st.MaxTokens)
	}
}

func TestApplyCatalogLimitsClearsMaxTokensWhenOutputUnsupported(t *testing.T) {
	maxTokens := 1024
	st := session.Settings{MaxTokens: &maxTokens}
	applyCatalogCapabilityLimits(settingsPayload{
		ModelCatalogKnown:  true,
		ModelCatalogOutput: 0,
	}, &st)
	if st.MaxTokens != nil {
		t.Fatalf("max_tokens=%v", st.MaxTokens)
	}
}

func TestApplyCatalogLimitsLeavesSettingsWhenCatalogUnknown(t *testing.T) {
	maxTokens := 512
	temp := 0.2
	st := session.Settings{Temperature: &temp, MaxTokens: &maxTokens}
	applyCatalogCapabilityLimits(settingsPayload{ModelCatalogKnown: false}, &st)
	if st.Temperature == nil || *st.Temperature != 0.2 {
		t.Fatalf("temperature=%v", st.Temperature)
	}
	if st.MaxTokens == nil || *st.MaxTokens != 512 {
		t.Fatalf("max_tokens=%v", st.MaxTokens)
	}
}

func TestApplySettingsStoresPermissionRules(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	root := t.TempDir()
	cfg := &taijicfg.Config{Root: root, StorageLocal: true}
	s, err := session.New(root, "perm", "local", "chat")
	if err != nil {
		t.Fatal(err)
	}
	h := &runtimeHandle{cfg: cfg, session: s, workDir: root}
	err = applySettingsPayload(h, settingsPayload{
		Scope:         "chat",
		PermActions:   []string{"shell", "future_tool"},
		PermResources: []string{"git push *", "*"},
		PermEffects:   []string{"deny", "allow"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Permissions) != 2 || cfg.Permissions[0].Action != "shell" || cfg.Permissions[0].Effect != "deny" {
		t.Fatalf("rules=%+v", cfg.Permissions)
	}
	if cfg.Permissions[1].Resource != "*" || cfg.Permissions[1].Effect != "allow" {
		t.Fatalf("second=%+v", cfg.Permissions[1])
	}
	got := buildSettingsPayload(h, "chat")
	if len(got.PermActions) != 2 || got.PermActions[1] != "future_tool" || got.PermEffects[0] != "deny" {
		t.Fatalf("payload=%+v %+v %+v", got.PermActions, got.PermResources, got.PermEffects)
	}
	if err := applySettingsPayload(h, settingsPayload{
		Scope:         "project",
		PermActions:   []string{"read_file"},
		PermResources: []string{"*.env"},
		PermEffects:   []string{"ask"},
	}); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Permissions) != 1 || cfg.Permissions[0].Resource != "*.env" {
		t.Fatalf("project rules=%+v", cfg.Permissions)
	}

	other := t.TempDir()
	loaded, err := taijicfg.LoadAt(other, taijicfg.LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Permissions) != 1 || loaded.Permissions[0].Action != "read_file" {
		t.Fatalf("global rules=%+v", loaded.Permissions)
	}
}

func TestApplySTTSettingsPersistsManualBackendWithoutTouchingWujiTextDriver(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	root := t.TempDir()
	wujiRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(wujiRoot, ".wuji"), 0o755); err != nil {
		t.Fatal(err)
	}
	wujiCfg := filepath.Join(wujiRoot, ".wuji", "config.yaml")
	if err := os.WriteFile(wujiCfg, []byte("capability_drivers:\n  text: llama\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := &taijicfg.Config{
		Root:         root,
		StorageLocal: true,
		Wuji:         taijicfg.WujiConfig{WujiRoot: wujiRoot},
	}
	s, err := session.New(root, "stt1", "dummy", "chat")
	if err != nil {
		t.Fatal(err)
	}
	h := &runtimeHandle{cfg: cfg, session: s, workDir: root}
	if err := applySettingsPayload(h, settingsPayload{
		Scope:        "chat",
		STTEnabled:   true,
		STTBackend:   "openai_compat",
		STTBaseURL:   "http://127.0.0.1:8080/v1",
		STTAPIKeyEnv: "OPENAI_API_KEY",
		STTCommand:   "whisper-cli -f {audio}",
		STTDriver:    "whisper-local",
		STTLanguage:  "de",
	}); err != nil {
		t.Fatal(err)
	}
	if cfg.STT.Backend != "openai_compat" || cfg.STT.BaseURL != "http://127.0.0.1:8080/v1" {
		t.Fatalf("stt backend=%q url=%q", cfg.STT.Backend, cfg.STT.BaseURL)
	}
	if cfg.STT.APIKeyEnv != "OPENAI_API_KEY" || cfg.STT.Command != "whisper-cli -f {audio}" {
		t.Fatalf("stt env=%q command=%q", cfg.STT.APIKeyEnv, cfg.STT.Command)
	}
	raw, err := os.ReadFile(wujiCfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "text: llama") {
		t.Fatalf("wuji text driver was overwritten: %s", raw)
	}
	if strings.Contains(string(raw), "whisper-local") {
		t.Fatalf("STT apply wrote capability_drivers.text: %s", raw)
	}

	out := settingsPayload{}
	fillSTTSettings(h, &out)
	if out.STTBackend != "openai_compat" || out.STTBaseURL != "http://127.0.0.1:8080/v1" {
		t.Fatalf("filled backend=%q url=%q", out.STTBackend, out.STTBaseURL)
	}
}

func TestApplySettingsDenyListFollowsStarEffect(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	root := t.TempDir()
	cfg := &taijicfg.Config{Root: root, StorageLocal: true}
	s, err := session.New(root, "perm-deny", "local", "chat")
	if err != nil {
		t.Fatal(err)
	}
	s.State.Settings.BuiltinToolsDeny = []string{"shell", "read_file"}
	h := &runtimeHandle{cfg: cfg, session: s, workDir: root}
	if err := applySettingsPayload(h, settingsPayload{
		Scope:            "chat",
		PermActions:      []string{"shell", "write_file"},
		PermResources:    []string{"*", "*"},
		PermEffects:      []string{"allow", "deny"},
		BuiltinToolsDeny: []string{"shell", "read_file"},
	}); err != nil {
		t.Fatal(err)
	}
	deny := s.State.Settings.BuiltinToolsDeny
	for _, name := range deny {
		if name == "shell" {
			t.Fatalf("shell still denied: %v", deny)
		}
	}
	foundRead := false
	for _, name := range deny {
		if name == "read_file" {
			foundRead = true
		}
	}
	if !foundRead {
		t.Fatalf("read_file deny lost: %v", deny)
	}
	foundWrite := false
	for _, name := range deny {
		if name == "write_file" {
			foundWrite = true
		}
	}
	if !foundWrite {
		t.Fatalf("write_file not denied: %v", deny)
	}
}
