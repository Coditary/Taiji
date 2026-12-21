package web

import (
	"context"
	"net/http"
	"sort"
	"strings"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/modelref"
	"github.com/coditary/taiji/internal/modelthink"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/runtime"
	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/settings"
	"github.com/coditary/taiji/internal/tools"
)

// PermissionRule is one persisted permission rule (JSON shape for web clients).
type PermissionRule = settings.PermissionRule

// WebSettings is the settings modal payload for the web UI.
type WebSettings struct {
	Scope string `json:"scope"`

	SessionName string                    `json:"session_name"`
	TemplateID  string                    `json:"template_id"`
	Templates   []session.TemplateSummary `json:"templates"`

	Provider             string                         `json:"provider"`
	ProviderOptions      []string                       `json:"provider_options"`
	Model                string                         `json:"model"`
	ProviderModels       []string                       `json:"provider_models"`
	ModelOptions         []provider.ProviderModelOption `json:"model_options"`
	Temperature          float64                        `json:"temperature"`
	TemperatureSet       bool                           `json:"temperature_set"`
	MaxTokens            int                            `json:"max_tokens"`
	MaxTokensSet         bool                           `json:"max_tokens_set"`
	ContextWindow        int                            `json:"context_window"`
	ContextWindowSet     bool                           `json:"context_window_set"`
	ContextWindowDefault int                            `json:"context_window_default"`
	ThinkingLevel        string                         `json:"thinking_level"`
	ThinkingLevels       []string                       `json:"thinking_levels"`

	MaxSteps          int      `json:"max_steps"`
	ChainOfThought    string   `json:"chain_of_thought"`
	ThoughtMaxChars   int      `json:"thought_max_chars"`
	StreamPacing      string   `json:"stream_pacing"`
	DecisionsEnabled  bool     `json:"decisions_enabled"`
	MemoryEnabled     bool     `json:"memory_enabled"`
	CouncilEnabled    bool     `json:"council_enabled"`
	CouncilActors     []string `json:"council_actors"`
	SystemPromptExtra string   `json:"system_prompt_extra"`

	MCPAvailable          []string         `json:"mcp_available"`
	MCPEnabled            []string         `json:"mcp_enabled"`
	SkillsAvailable       []string         `json:"skills_available"`
	SkillsAllow           []string         `json:"skills_allow"`
	SkillsDeny            []string         `json:"skills_deny"`
	BuiltinToolsAvailable []string         `json:"builtin_tools_available"`
	BuiltinToolsAllow     []string         `json:"builtin_tools_allow"`
	BuiltinToolsDeny      []string         `json:"builtin_tools_deny"`
	Permissions           []PermissionRule `json:"permissions"`

	ThemeOptions []string `json:"theme_options"`

	STTEnabled       bool     `json:"stt_enabled"`
	STTDriver        string   `json:"stt_driver"`
	STTDriverOptions []string `json:"stt_driver_options"`
	STTModel         string   `json:"stt_model"`
	STTLanguage      string   `json:"stt_language"`
	STTQuality       string   `json:"stt_quality"`
	STTTrimSilence   bool     `json:"stt_trim_silence"`
	STTSilenceLevel  float32  `json:"stt_silence_level"`
	STTCaptureDevice string   `json:"stt_capture_device"`
	STTSampleRate    int      `json:"stt_sample_rate"`

	KeybindingStyle    string `json:"keybinding_style"`
	VimEscapeSequence  string `json:"vim_escape_sequence"`
	LeaderKey          string `json:"leader_key"`
	KeyOpenThemePicker string `json:"key_open_theme_picker"`

	settings.Appearance
}

// ApplyWebSettingsRequest is POST /api/v1/settings.
type ApplyWebSettingsRequest struct {
	Scope       string `json:"scope"`
	ProjectRoot string `json:"project_root"`
	SessionID   string `json:"session_id"`

	SessionName       string           `json:"session_name"`
	TemplateID        string           `json:"template_id"`
	Provider          string           `json:"provider"`
	Model             string           `json:"model"`
	Temperature       float64          `json:"temperature"`
	TemperatureSet    bool             `json:"temperature_set"`
	MaxTokens         int              `json:"max_tokens"`
	MaxTokensSet      bool             `json:"max_tokens_set"`
	ContextWindow     int              `json:"context_window"`
	ThinkingLevel     string           `json:"thinking_level"`
	MaxSteps          int              `json:"max_steps"`
	ChainOfThought    string           `json:"chain_of_thought"`
	DecisionsEnabled  *bool            `json:"decisions_enabled"`
	MemoryEnabled     *bool            `json:"memory_enabled"`
	CouncilEnabled    *bool            `json:"council_enabled"`
	CouncilActors     []string         `json:"council_actors"`
	SystemPromptExtra string           `json:"system_prompt_extra"`
	ThoughtMaxChars   int              `json:"thought_max_chars"`
	StreamPacing      string           `json:"stream_pacing"`
	MCPEnabled        []string         `json:"mcp_enabled"`
	SkillsAllow       []string         `json:"skills_allow"`
	SkillsDeny        []string         `json:"skills_deny"`
	BuiltinToolsAllow []string         `json:"builtin_tools_allow"`
	BuiltinToolsDeny  []string         `json:"builtin_tools_deny"`
	Permissions       []PermissionRule `json:"permissions"`
	ContextWindowSet  bool             `json:"context_window_set"`

	STTEnabled       *bool   `json:"stt_enabled"`
	STTDriver        string  `json:"stt_driver"`
	STTModel         string  `json:"stt_model"`
	STTLanguage      string  `json:"stt_language"`
	STTQuality       string  `json:"stt_quality"`
	STTTrimSilence   *bool   `json:"stt_trim_silence"`
	STTSilenceLevel  float32 `json:"stt_silence_level"`
	STTCaptureDevice string  `json:"stt_capture_device"`
	STTSampleRate    int     `json:"stt_sample_rate"`

	KeybindingStyle    string `json:"keybinding_style"`
	VimEscapeSequence  string `json:"vim_escape_sequence"`
	LeaderKey          string `json:"leader_key"`
	KeyOpenThemePicker string `json:"key_open_theme_picker"`

	settings.Appearance
}

func emptyWebSettings(scope string) WebSettings {
	return WebSettings{
		Scope:                 scope,
		ProviderOptions:       []string{},
		ProviderModels:        []string{},
		ModelOptions:          []provider.ProviderModelOption{},
		ThinkingLevels:        []string{},
		Templates:             []session.TemplateSummary{},
		CouncilActors:         []string{},
		MCPAvailable:          []string{},
		MCPEnabled:            []string{},
		SkillsAvailable:       []string{},
		SkillsAllow:           []string{},
		SkillsDeny:            []string{},
		Permissions:           []PermissionRule{},
		ThemeOptions:          taijicfg.ListUIThemeIDs(),
		BuiltinToolsAvailable: []string{},
		BuiltinToolsAllow:     []string{},
		BuiltinToolsDeny:      []string{},
	}
}

func buildWebSettings(rt *runtime.Runtime, projectRoot, sessionID, scope string) (WebSettings, error) {
	scope = strings.TrimSpace(scope)
	if scope == "" {
		scope = "chat"
	}
	out := emptyWebSettings(scope)
	if rt == nil || rt.Config == nil {
		return out, nil
	}
	cfg := rt.Config

	for id := range cfg.Providers {
		out.ProviderOptions = append(out.ProviderOptions, id)
	}
	sort.Strings(out.ProviderOptions)

	out.Templates = session.ListChatTemplates(projectRoot)
	if out.Templates == nil {
		out.Templates = []session.TemplateSummary{}
	}

	for _, rule := range cfg.Permissions {
		out.Permissions = append(out.Permissions, PermissionRule{
			Action:   rule.Action,
			Resource: rule.Resource,
			Effect:   rule.Effect,
		})
	}

	if rt.Skills != nil {
		if all, err := rt.Skills.LoadAll(); err == nil {
			for _, sk := range all {
				out.SkillsAvailable = append(out.SkillsAvailable, sk.Name)
			}
		}
	}
	if out.SkillsAvailable == nil {
		out.SkillsAvailable = []string{}
	}

	if rt.MCP != nil {
		out.MCPAvailable = rt.MCP.ConnectedServers()
		sort.Strings(out.MCPAvailable)
	}
	if out.MCPAvailable == nil {
		out.MCPAvailable = []string{}
	}

	sess, err := session.Load(projectRoot, sessionID)
	if err != nil {
		return out, err
	}

	st := sess.State.Settings
	out.SessionName = strings.TrimSpace(sess.State.Name)
	out.TemplateID = strings.TrimSpace(st.TemplateID)
	out.Provider = sess.ResolveProviderID(cfg)
	if out.Provider == "" {
		out.Provider = strings.TrimSpace(cfg.DefaultProvider)
	}
	out.Model = strings.TrimSpace(st.Model)
	if out.Model == "" {
		if pc, ok := cfg.Providers[out.Provider]; ok {
			out.Model = modelref.Display(strings.TrimSpace(pc.Model))
		}
	}
	if st.Temperature != nil {
		out.Temperature = *st.Temperature
		out.TemperatureSet = true
	}
	if st.MaxTokens != nil {
		out.MaxTokens = *st.MaxTokens
		out.MaxTokensSet = true
	}
	if st.ContextWindow != nil && *st.ContextWindow > 0 {
		out.ContextWindow = *st.ContextWindow
		out.ContextWindowSet = true
	}
	out.ContextWindowDefault = session.ResolveContextWindow(cfg, out.Provider)
	if out.ContextWindow <= 0 {
		out.ContextWindow = out.ContextWindowDefault
	}
	if st.ThoughtMaxChars != nil && *st.ThoughtMaxChars > 0 {
		out.ThoughtMaxChars = *st.ThoughtMaxChars
	} else if cfg.Agent.ThoughtMaxChars > 0 {
		out.ThoughtMaxChars = cfg.Agent.ThoughtMaxChars
	}
	out.StreamPacing = strings.TrimSpace(st.StreamPacing)
	out.BuiltinToolsAllow = append([]string{}, st.BuiltinToolsAllow...)
	out.BuiltinToolsDeny = append([]string{}, st.BuiltinToolsDeny...)
	if out.BuiltinToolsAllow == nil {
		out.BuiltinToolsAllow = []string{}
	}
	if out.BuiltinToolsDeny == nil {
		out.BuiltinToolsDeny = []string{}
	}
	if rt.Tools != nil {
		out.BuiltinToolsAvailable = tools.ListBuiltinToolNames(rt.Tools)
	}
	if out.BuiltinToolsAvailable == nil {
		out.BuiltinToolsAvailable = []string{}
	}
	out.ChainOfThought = strings.TrimSpace(st.ChainOfThought)
	out.SystemPromptExtra = strings.TrimSpace(st.SystemPromptExtra)
	out.CouncilEnabled = st.CouncilEnabled
	out.CouncilActors = append([]string{}, st.CouncilActors...)
	if out.CouncilActors == nil {
		out.CouncilActors = []string{}
	}
	out.SkillsAllow = append([]string{}, st.SkillsAllow...)
	out.SkillsDeny = append([]string{}, st.SkillsDeny...)
	if out.SkillsAllow == nil {
		out.SkillsAllow = []string{}
	}
	if out.SkillsDeny == nil {
		out.SkillsDeny = []string{}
	}
	out.MCPEnabled = append([]string{}, st.MCPServers...)
	if len(out.MCPEnabled) == 0 {
		out.MCPEnabled = append([]string{}, out.MCPAvailable...)
	}

	out.MaxSteps = rt.Config.Agent.MaxSteps
	if st.MaxSteps != nil {
		out.MaxSteps = *st.MaxSteps
	}
	if st.DecisionsEnabled != nil {
		out.DecisionsEnabled = *st.DecisionsEnabled
	} else {
		out.DecisionsEnabled = true
	}
	if st.MemoryEnabled != nil {
		out.MemoryEnabled = *st.MemoryEnabled
	} else {
		out.MemoryEnabled = true
	}

	modelName := out.Model
	if modelName == "" && cfg.Providers[out.Provider].Model != "" {
		modelName = cfg.Providers[out.Provider].Model
	}
	out.ThinkingLevels = modelthink.ThinkingValues("", modelName, nil)
	if out.ThinkingLevels == nil {
		out.ThinkingLevels = []string{}
	}
	out.ThinkingLevel = out.ChainOfThought

	ui := sess.UISettingsForDisplay(cfg)
	out.Appearance = settings.FillAppearance(ui)
	out.ThemeOptions = taijicfg.ListUIThemeIDs()
	if out.ThemeOptions == nil {
		out.ThemeOptions = []string{}
	}
	if cfg != nil {
		stt := cfg.ResolvedSTT()
		out.STTEnabled = stt.EnabledOrDefault()
		out.STTDriver = stt.Driver
		out.STTModel = stt.Model
		out.STTLanguage = stt.Language
		out.STTQuality = stt.Quality
		out.STTTrimSilence = stt.TrimSilenceOrDefault()
		out.STTSilenceLevel = stt.SilenceLevel
		out.STTCaptureDevice = stt.CaptureDevice
		out.STTSampleRate = stt.SampleRate
		out.KeybindingStyle = cfg.UI.KeybindingStyleOrDefault()
		out.VimEscapeSequence = cfg.UI.VimEscapeSequenceOrDefault()
		out.LeaderKey = cfg.UI.LeaderKeyOrDefault()
		out.KeyOpenThemePicker = cfg.UI.KeybindingsOrDefault().OpenThemePicker
	}
	out.STTDriverOptions = []string{"", "llama"}
	if out.STTDriver != "" && out.STTDriver != "llama" {
		out.STTDriverOptions = append(out.STTDriverOptions, out.STTDriver)
	}

	models, _ := listProviderModelOptions(context.Background(), cfg, out.Provider)
	out.ModelOptions = models
	for _, m := range models {
		out.ProviderModels = append(out.ProviderModels, m.ID)
	}
	if out.ProviderModels == nil {
		out.ProviderModels = []string{}
	}
	if out.ModelOptions == nil {
		out.ModelOptions = []provider.ProviderModelOption{}
	}

	return out, nil
}

func applyWebSettings(rt *runtime.Runtime, hub *Hub, req ApplyWebSettingsRequest) error {
	projectRoot := strings.TrimSpace(req.ProjectRoot)
	sessionID := strings.TrimSpace(req.SessionID)
	sess, err := session.Load(projectRoot, sessionID)
	if err != nil {
		return err
	}

	if name := strings.TrimSpace(req.SessionName); name != "" {
		sess.State.Name = name
		sess.State.NameManual = true
	}

	st := sess.State.Settings
	if id := strings.TrimSpace(req.TemplateID); id != "" {
		st.TemplateID = id
	}
	if p := strings.TrimSpace(req.Provider); p != "" {
		st.Provider = p
		sess.State.Provider = p
	}
	activeProvider := strings.TrimSpace(st.Provider)
	if activeProvider == "" && rt != nil && rt.Config != nil {
		activeProvider = sess.ResolveProviderID(rt.Config)
	}
	if m := strings.TrimSpace(req.Model); m != "" {
		if rt != nil && rt.Config != nil && activeProvider != "" {
			candidates := modelref.Candidates(rt.Config, activeProvider)
			canon := modelref.Expand(m, candidates)
			if canon == "" {
				canon = m
			}
			display := modelref.Display(canon)
			if display == "" {
				display = m
			}
			st.Model = display
			if pc, ok := rt.Config.Providers[activeProvider]; ok {
				pc.Model = canon
				pc.Pinned = true
				rt.Config.Providers[activeProvider] = pc
			}
		} else {
			st.Model = m
		}
	}
	if req.TemperatureSet {
		v := req.Temperature
		st.Temperature = &v
	}
	if req.MaxTokensSet {
		v := req.MaxTokens
		st.MaxTokens = &v
	}
	if req.ContextWindowSet {
		if req.ContextWindow > 0 {
			v := req.ContextWindow
			st.ContextWindow = &v
		} else {
			st.ContextWindow = nil
		}
	}
	if req.ThoughtMaxChars > 0 {
		v := req.ThoughtMaxChars
		st.ThoughtMaxChars = &v
	}
	if sp := strings.TrimSpace(req.StreamPacing); sp != "" {
		st.StreamPacing = sp
	}
	if req.MaxSteps > 0 {
		v := req.MaxSteps
		st.MaxSteps = &v
	}
	if cot := strings.TrimSpace(req.ChainOfThought); cot != "" {
		st.ChainOfThought = cot
	}
	if tl := strings.TrimSpace(req.ThinkingLevel); tl != "" {
		st.ChainOfThought = tl
	}
	if req.SystemPromptExtra != "" {
		st.SystemPromptExtra = req.SystemPromptExtra
	}
	if req.DecisionsEnabled != nil {
		st.DecisionsEnabled = req.DecisionsEnabled
	}
	if req.MemoryEnabled != nil {
		st.MemoryEnabled = req.MemoryEnabled
	}
	if req.CouncilEnabled != nil {
		st.CouncilEnabled = *req.CouncilEnabled
	}
	if req.CouncilActors != nil {
		st.CouncilActors = append([]string{}, req.CouncilActors...)
	}
	if req.SkillsAllow != nil {
		st.SkillsAllow = append([]string{}, req.SkillsAllow...)
	}
	if req.SkillsDeny != nil {
		st.SkillsDeny = append([]string{}, req.SkillsDeny...)
	}
	if req.MCPEnabled != nil {
		st.MCPServers = settings.NormalizeStringList(req.MCPEnabled)
	}
	if req.BuiltinToolsAllow != nil {
		st.BuiltinToolsAllow = settings.NormalizeStringList(req.BuiltinToolsAllow)
	}
	if req.BuiltinToolsDeny != nil {
		st.BuiltinToolsDeny = settings.NormalizeStringList(req.BuiltinToolsDeny)
	}

	scope := strings.TrimSpace(req.Scope)
	cfgDirty := false
	if rt != nil && rt.Config != nil {
		cfg := rt.Config
		settings.ApplyAppearance(cfg, req.Appearance)
		applyWebSTTAndKeys(cfg, req)
		cfgDirty = true
		if req.Permissions != nil {
			var toolReg *tools.Registry
			if rt.Tools != nil {
				toolReg = rt.Tools
			}
			if err := settings.ApplyPermissionRules(cfg, toolReg, req.Permissions); err != nil {
				return err
			}
			cfgDirty = true
		}
		settings.SyncBuiltinDenyFromPermissions(&st, cfg.Permissions)

		if scope == "project" {
			if req.MaxSteps > 0 {
				cfg.Agent.MaxSteps = req.MaxSteps
			}
			if cot := strings.TrimSpace(req.ChainOfThought); cot != "" {
				cfg.Agent.ChainOfThought = taijicfg.ChainOfThoughtMode(cot)
			}
			if p := strings.TrimSpace(req.Provider); p != "" {
				cfg.DefaultProvider = p
			}
		}
		if cfgDirty {
			if err := cfg.Save(); err != nil {
				return err
			}
		}
	}

	sess.State.Settings = st
	if err := sess.Save(); err != nil {
		return err
	}
	if err := settings.SaveGlobalChatSettings(st); err != nil {
		return err
	}

	if hub != nil {
		hub.Broadcast(sessionID, "sidebar_updated", map[string]any{})
		hub.BroadcastContextUpdated(sessionID)
	}
	return nil
}

func applyWebSTTAndKeys(cfg *taijicfg.Config, req ApplyWebSettingsRequest) {
	if cfg == nil {
		return
	}
	if req.STTEnabled != nil {
		cfg.STT.Enabled = req.STTEnabled
		cfg.STT.Driver = strings.TrimSpace(req.STTDriver)
		cfg.STT.Model = strings.TrimSpace(req.STTModel)
		cfg.STT.Quality = strings.TrimSpace(req.STTQuality)
	}
	if lang := strings.TrimSpace(req.STTLanguage); lang != "" {
		cfg.STT.Language = lang
	}
	if req.STTTrimSilence != nil {
		cfg.STT.TrimSilence = req.STTTrimSilence
	}
	if req.STTSilenceLevel > 0 {
		cfg.STT.SilenceLevel = req.STTSilenceLevel
	}
	if dev := strings.TrimSpace(req.STTCaptureDevice); dev != "" {
		cfg.STT.CaptureDevice = dev
	}
	if req.STTSampleRate > 0 {
		cfg.STT.SampleRate = req.STTSampleRate
	}
	if style := strings.TrimSpace(req.KeybindingStyle); style != "" {
		cfg.UI.KeybindingStyle = taijicfg.NormalizeKeybindingStyle(style)
	}
	if seq := strings.TrimSpace(req.VimEscapeSequence); seq != "" {
		cfg.UI.VimEscapeSequence = taijicfg.NormalizeVimEscapeSequence(seq)
	}
	if leader := strings.TrimSpace(req.LeaderKey); leader != "" {
		cfg.UI.LeaderKey = taijicfg.NormalizeLeaderKey(leader)
	}
	if key := strings.TrimSpace(req.KeyOpenThemePicker); key != "" {
		cfg.UI.Keybindings.OpenThemePicker = key
	}
}

func (s *Server) handleContextPanel(w http.ResponseWriter, r *http.Request) {
	p := principalFromContext(r.Context())
	sessionID := r.PathValue("sessionId")
	diskRoot, _, err := s.resolveWorkspaceRoot(p, r.URL.Query().Get("project_root"), false)
	if err != nil {
		writeJSON(w, http.StatusForbidden, APIError{Error: err.Error(), Code: "forbidden"})
		return
	}
	sess, err := session.Load(diskRoot, sessionID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, APIError{Error: err.Error(), Code: "not_found"})
		return
	}
	var snap ContextPanelSnapshot
	if p.IsChatOnlyUser() {
		snap = BuildChatOnlyContextPanelSnapshot(s.rt, sess)
	} else {
		snap = BuildContextPanelSnapshot(s.rt, diskRoot, sess)
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleAgentTranscript(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	sessionID := r.PathValue("sessionId")
	agentID := r.PathValue("agentId")
	root, err := s.validateProjectRoot(r.URL.Query().Get("project_root"))
	if err != nil {
		writeJSON(w, http.StatusForbidden, APIError{Error: err.Error(), Code: "forbidden"})
		return
	}
	sess, err := session.Load(root, sessionID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, APIError{Error: err.Error(), Code: "not_found"})
		return
	}
	text := session.FormatAgentTranscript(sess.State.Settings, sess.State.Messages, agentID)
	writeJSON(w, http.StatusOK, map[string]string{
		"agent_id":   agentID,
		"transcript": text,
	})
}

func (s *Server) importConfiguredWujiProviders() {
	if s == nil || s.rt == nil || s.rt.Config == nil {
		return
	}
	if provider.ImportConfiguredWujiDrivers(s.rt.Config) == 0 {
		return
	}
	_ = s.rt.Config.Save()
	if s.rt.Providers != nil {
		_ = s.rt.Providers.EnsureFromConfig(s.rt.Config)
	}
}

func (s *Server) handleSettingsGet(w http.ResponseWriter, r *http.Request) {
	p := principalFromContext(r.Context())
	diskRoot, _, err := s.resolveWorkspaceRoot(p, r.URL.Query().Get("project_root"), false)
	if err != nil {
		writeJSON(w, http.StatusForbidden, APIError{Error: err.Error(), Code: "forbidden"})
		return
	}
	sessionID := strings.TrimSpace(r.URL.Query().Get("session_id"))
	scope := strings.TrimSpace(r.URL.Query().Get("scope"))
	if p.IsChatOnlyUser() {
		out, err := buildChatOnlyWebSettings(s.rt, diskRoot, sessionID)
		if err != nil {
			writeJSON(w, http.StatusNotFound, APIError{Error: err.Error(), Code: "not_found"})
			return
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	s.importConfiguredWujiProviders()
	out, err := buildWebSettings(s.rt, diskRoot, sessionID, scope)
	if err != nil {
		writeJSON(w, http.StatusNotFound, APIError{Error: err.Error(), Code: "not_found"})
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleSettingsPost(w http.ResponseWriter, r *http.Request) {
	p := principalFromContext(r.Context())
	var body ApplyWebSettingsRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	diskRoot, _, err := s.resolveWorkspaceRoot(p, body.ProjectRoot, false)
	if err != nil {
		writeJSON(w, http.StatusForbidden, APIError{Error: err.Error(), Code: "forbidden"})
		return
	}
	body.ProjectRoot = diskRoot
	if p.IsChatOnlyUser() {
		if err := applyChatOnlyWebSettings(s.rt, s.hub, p.OwnerKey(), body); err != nil {
			writeJSON(w, http.StatusBadRequest, APIError{Error: err.Error(), Code: "bad_request"})
			return
		}
		writeJSON(w, http.StatusOK, OKResponse{OK: true})
		return
	}
	if err := applyWebSettings(s.rt, s.hub, body); err != nil {
		writeJSON(w, http.StatusBadRequest, APIError{Error: err.Error(), Code: "bad_request"})
		return
	}
	writeJSON(w, http.StatusOK, OKResponse{OK: true})
}

func buildChatOnlyWebSettings(rt *runtime.Runtime, diskRoot, sessionID string) (WebSettings, error) {
	out := emptyWebSettings("chat")
	if rt == nil || rt.Config == nil {
		return out, nil
	}
	cfg := rt.Config
	for id := range cfg.Providers {
		out.ProviderOptions = append(out.ProviderOptions, id)
	}
	sort.Strings(out.ProviderOptions)

	sess, err := session.Load(diskRoot, sessionID)
	if err != nil {
		return out, err
	}
	st := sess.State.Settings
	out.SessionName = strings.TrimSpace(sess.State.Name)
	out.Provider = sess.ResolveProviderID(cfg)
	if out.Provider == "" {
		out.Provider = strings.TrimSpace(cfg.DefaultProvider)
	}
	out.Model = strings.TrimSpace(st.Model)
	if out.Model == "" {
		if pc, ok := cfg.Providers[out.Provider]; ok {
			out.Model = modelref.Display(strings.TrimSpace(pc.Model))
		}
	}
	out.ChainOfThought = strings.TrimSpace(st.ChainOfThought)
	out.ThinkingLevel = out.ChainOfThought
	out.ThinkingLevels = modelthink.ThinkingValues("", out.Model, nil)
	if out.ThinkingLevels == nil {
		out.ThinkingLevels = []string{}
	}
	if models, err := listProviderModelOptions(context.Background(), cfg, out.Provider); err == nil && len(models) > 0 {
		out.ModelOptions = models
		for _, m := range models {
			out.ProviderModels = append(out.ProviderModels, m.ID)
		}
	}
	ui := sess.UISettingsForDisplay(cfg)
	out.Appearance = settings.FillAppearance(ui)
	return out, nil
}

func applyChatOnlyWebSettings(rt *runtime.Runtime, hub *Hub, ownerKey string, req ApplyWebSettingsRequest) error {
	if strings.TrimSpace(req.Scope) == "project" {
		return errInvalidRole
	}
	sess, err := session.Load(req.ProjectRoot, req.SessionID)
	if err != nil {
		return err
	}
	if name := strings.TrimSpace(req.SessionName); name != "" && name != strings.TrimSpace(sess.State.Name) {
		_ = sess.SetName(name, true)
	}
	if prov := strings.TrimSpace(req.Provider); prov != "" {
		if rt == nil || rt.Config == nil {
			return nil
		}
		if _, ok := rt.Config.Providers[prov]; ok {
			sess.State.Provider = prov
		}
	}
	if model := strings.TrimSpace(req.Model); model != "" {
		sess.State.Settings.Model = model
	}
	cot := strings.TrimSpace(req.ChainOfThought)
	if cot == "" {
		cot = strings.TrimSpace(req.ThinkingLevel)
	}
	if cot != "" {
		sess.State.Settings.ChainOfThought = cot
	}
	if err := sess.Save(); err != nil {
		return err
	}
	if hub != nil {
		hub.BroadcastForOwner(ownerKey, req.SessionID, "sidebar_updated", map[string]any{})
		hub.BroadcastContextUpdatedForOwner(ownerKey, req.SessionID)
	}
	return nil
}

// ProviderModelsResponse is GET /api/v1/providers/{providerId}/models.
type ProviderModelsResponse struct {
	ProviderID string                         `json:"provider_id"`
	Models     []provider.ProviderModelOption `json:"models"`
	Error      string                         `json:"error,omitempty"`
}

func listProviderModelOptions(ctx context.Context, cfg *taijicfg.Config, providerID string) ([]provider.ProviderModelOption, error) {
	providerID = strings.TrimSpace(providerID)
	if providerID == "" || cfg == nil {
		return []provider.ProviderModelOption{}, nil
	}
	models, err := provider.ListProviderModels(ctx, cfg, providerID)
	if len(models) > 0 {
		return models, nil
	}
	// Fallback to the configured provider model if dynamic listing failed (e.g. wuji offline).
	if pc, ok := cfg.Providers[providerID]; ok {
		if raw := strings.TrimSpace(pc.Model); raw != "" {
			name := modelref.Display(raw)
			if name == "" {
				name = raw
			}
			return []provider.ProviderModelOption{{ID: raw, Name: name}}, nil
		}
	}
	return []provider.ProviderModelOption{}, err
}

func (s *Server) handleProviderModels(w http.ResponseWriter, r *http.Request) {
	providerID := strings.TrimSpace(r.PathValue("providerId"))
	if providerID == "" {
		writeJSON(w, http.StatusBadRequest, APIError{Error: "provider id is required", Code: "bad_request"})
		return
	}
	if s.rt == nil || s.rt.Config == nil {
		writeJSON(w, http.StatusInternalServerError, APIError{Error: "config unavailable", Code: "internal"})
		return
	}
	s.importConfiguredWujiProviders()
	models, err := listProviderModelOptions(r.Context(), s.rt.Config, providerID)
	resp := ProviderModelsResponse{
		ProviderID: providerID,
		Models:     models,
	}
	if err != nil && len(models) == 0 {
		resp.Error = err.Error()
	}
	writeJSON(w, http.StatusOK, resp)
}
