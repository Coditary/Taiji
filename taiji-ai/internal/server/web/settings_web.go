package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/modelref"
	"github.com/coditary/taiji/internal/modelthink"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/runtime"
	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/settings"
	"github.com/coditary/taiji/internal/stt"
	"github.com/coditary/taiji/internal/tools"
	"github.com/coditary/taiji/internal/tts"
)

// PermissionRule is one persisted permission rule (JSON shape for web clients).
type PermissionRule = settings.PermissionRule

// WebSettings is the settings modal payload for the web UI.
type WebSettings struct {
	Scope           string           `json:"scope"`
	EffectivePolicy *EffectivePolicy `json:"effective_policy,omitempty"`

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
	STTBackend       string   `json:"stt_backend"`
	STTDriver        string   `json:"stt_driver"`
	STTDriverOptions []string `json:"stt_driver_options"`
	STTModelOptions  []string `json:"stt_model_options"`
	STTDriversError  string   `json:"stt_drivers_error,omitempty"`
	STTActiveBackend string   `json:"stt_active_backend"`
	STTModel         string   `json:"stt_model"`
	STTBaseURL       string   `json:"stt_base_url"`
	STTAPIKeyEnv     string   `json:"stt_api_key_env"`
	STTCommand       string   `json:"stt_command"`
	STTLanguage      string   `json:"stt_language"`
	STTIndicatorMode string   `json:"stt_indicator_mode"`
	STTQuality       string   `json:"stt_quality"`
	STTTrimSilence   bool     `json:"stt_trim_silence"`
	STTSilenceLevel  float32  `json:"stt_silence_level"`
	STTCaptureDevice string   `json:"stt_capture_device"`
	STTSampleRate    int      `json:"stt_sample_rate"`

	TTSEnabled       bool     `json:"tts_enabled"`
	TTSBackend       string   `json:"tts_backend"`
	TTSDriver        string   `json:"tts_driver"`
	TTSDriverOptions []string `json:"tts_driver_options"`
	TTSModelOptions  []string `json:"tts_model_options"`
	TTSVoiceOptions  []string `json:"tts_voice_options"`
	TTSDriversError  string   `json:"tts_drivers_error,omitempty"`
	TTSActiveBackend string   `json:"tts_active_backend"`
	TTSModel         string   `json:"tts_model"`
	TTSVoice         string   `json:"tts_voice"`
	TTSLanguage      string   `json:"tts_language"`
	TTSSpeed         float32  `json:"tts_speed"`
	TTSBaseURL       string   `json:"tts_base_url"`
	TTSAPIKeyEnv     string   `json:"tts_api_key_env"`
	TTSCommand       string   `json:"tts_command"`

	KeybindingStyle           string `json:"keybinding_style"`
	VimEscapeSequence         string `json:"vim_escape_sequence"`
	LeaderKey                 string `json:"leader_key"`
	KeyOpenThemePicker        string `json:"key_open_theme_picker"`
	AllowProjectThemeOverride bool   `json:"allow_project_theme_override"`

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
	STTBackend       string  `json:"stt_backend"`
	STTDriver        string  `json:"stt_driver"`
	STTModel         string  `json:"stt_model"`
	STTBaseURL       string  `json:"stt_base_url"`
	STTAPIKeyEnv     string  `json:"stt_api_key_env"`
	STTCommand       string  `json:"stt_command"`
	STTLanguage      string  `json:"stt_language"`
	STTIndicatorMode string  `json:"stt_indicator_mode"`
	STTQuality       string  `json:"stt_quality"`
	STTTrimSilence   *bool   `json:"stt_trim_silence"`
	STTSilenceLevel  float32 `json:"stt_silence_level"`
	STTCaptureDevice string  `json:"stt_capture_device"`
	STTSampleRate    int     `json:"stt_sample_rate"`

	TTSEnabled   *bool   `json:"tts_enabled"`
	TTSBackend   string  `json:"tts_backend"`
	TTSDriver    string  `json:"tts_driver"`
	TTSModel     string  `json:"tts_model"`
	TTSVoice     string  `json:"tts_voice"`
	TTSLanguage  string  `json:"tts_language"`
	TTSSpeed     float32 `json:"tts_speed"`
	TTSBaseURL   string  `json:"tts_base_url"`
	TTSAPIKeyEnv string  `json:"tts_api_key_env"`
	TTSCommand   string  `json:"tts_command"`

	KeybindingStyle           string `json:"keybinding_style"`
	VimEscapeSequence         string `json:"vim_escape_sequence"`
	LeaderKey                 string `json:"leader_key"`
	KeyOpenThemePicker        string `json:"key_open_theme_picker"`
	AllowProjectThemeOverride *bool  `json:"allow_project_theme_override"`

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
		STTDriverOptions:      []string{},
		STTModelOptions:       []string{},
		STTBackend:            "auto",
		STTActiveBackend:      "none",
		TTSDriverOptions:      []string{},
		TTSModelOptions:       []string{},
		TTSVoiceOptions:       []string{},
		TTSBackend:            "auto",
		TTSActiveBackend:      "none",
		TTSEnabled:            true,
		TTSSpeed:              1.0,
		TTSLanguage:           "auto",
	}
}

func fillWebSTTSettings(cfg *taijicfg.Config, out *WebSettings) {
	if cfg == nil || out == nil {
		return
	}
	sttCfg := cfg.ResolvedSTT()
	out.STTEnabled = sttCfg.EnabledOrDefault()
	out.STTBackend = sttCfg.BackendOrDefault()
	out.STTDriver = sttCfg.Driver
	out.STTModel = sttCfg.Model
	out.STTBaseURL = sttCfg.BaseURL
	out.STTAPIKeyEnv = sttCfg.APIKeyEnv
	out.STTCommand = sttCfg.Command
	out.STTLanguage = sttCfg.Language
	out.STTIndicatorMode = sttCfg.IndicatorModeOrDefault()
	out.STTQuality = sttCfg.Quality
	out.STTTrimSilence = sttCfg.TrimSilenceOrDefault()
	out.STTSilenceLevel = sttCfg.SilenceLevel
	out.STTCaptureDevice = sttCfg.CaptureDevice
	out.STTSampleRate = sttCfg.SampleRate
	out.STTDriverOptions = []string{}
	out.STTModelOptions = []string{}

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	status, _ := stt.Status(ctx, cfg)
	out.STTActiveBackend = status.ActiveBackend
	if out.STTActiveBackend == "" {
		out.STTActiveBackend = "none"
	}
	out.STTDriversError = status.DriversError
	if status.Error != "" && out.STTDriversError == "" {
		out.STTDriversError = status.Error
	}
	for _, d := range status.Drivers {
		if id := strings.TrimSpace(d.ID); id != "" {
			out.STTDriverOptions = append(out.STTDriverOptions, id)
		}
	}
	if len(status.Models) > 0 {
		out.STTModelOptions = append([]string{""}, status.Models...)
	}
	if out.STTDriver != "" {
		found := false
		for _, id := range out.STTDriverOptions {
			if id == out.STTDriver {
				found = true
				break
			}
		}
		if !found {
			out.STTDriverOptions = append(out.STTDriverOptions, out.STTDriver)
		}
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
		fillWebSTTSettings(cfg, &out)
		fillWebTTSSettings(cfg, &out)
		out.KeybindingStyle = cfg.UI.KeybindingStyleOrDefault()
		out.VimEscapeSequence = cfg.UI.VimEscapeSequenceOrDefault()
		out.LeaderKey = cfg.UI.LeaderKeyOrDefault()
		out.KeyOpenThemePicker = cfg.UI.KeybindingsOrDefault().OpenThemePicker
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

func applyWebSettings(rt *runtime.Runtime, hub *Hub, req ApplyWebSettingsRequest, rawKeys map[string]json.RawMessage) error {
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
		applyWebSTTAndKeys(cfg, req, rawKeys)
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

func applyWebSTTAndKeys(cfg *taijicfg.Config, req ApplyWebSettingsRequest, rawKeys map[string]json.RawMessage) {
	if cfg == nil {
		return
	}
	hasKey := func(k string) bool {
		if rawKeys == nil {
			return false
		}
		_, ok := rawKeys[k]
		return ok
	}
	if req.STTEnabled != nil {
		cfg.STT.Enabled = req.STTEnabled
	}
	if hasKey("stt_driver") {
		cfg.STT.Driver = strings.TrimSpace(req.STTDriver)
	}
	if hasKey("stt_model") {
		cfg.STT.Model = strings.TrimSpace(req.STTModel)
	}
	if hasKey("stt_quality") {
		cfg.STT.Quality = strings.TrimSpace(req.STTQuality)
	}
	if hasKey("stt_backend") {
		cfg.STT.Backend = strings.TrimSpace(req.STTBackend)
	}
	if hasKey("stt_base_url") {
		cfg.STT.BaseURL = strings.TrimSpace(req.STTBaseURL)
	}
	if hasKey("stt_api_key_env") {
		cfg.STT.APIKeyEnv = strings.TrimSpace(req.STTAPIKeyEnv)
	}
	if hasKey("stt_command") {
		cfg.STT.Command = strings.TrimSpace(req.STTCommand)
	}
	if hasKey("stt_language") {
		cfg.STT.Language = strings.TrimSpace(req.STTLanguage)
	}
	if hasKey("stt_indicator_mode") {
		if mode := strings.ToLower(strings.TrimSpace(req.STTIndicatorMode)); mode == "visual" || mode == "text" {
			cfg.STT.IndicatorMode = mode
		}
	}
	if req.STTTrimSilence != nil {
		cfg.STT.TrimSilence = req.STTTrimSilence
	}
	if req.STTSilenceLevel > 0 {
		cfg.STT.SilenceLevel = req.STTSilenceLevel
	}
	if hasKey("stt_capture_device") {
		cfg.STT.CaptureDevice = strings.TrimSpace(req.STTCaptureDevice)
	}
	if req.STTSampleRate > 0 {
		cfg.STT.SampleRate = req.STTSampleRate
	}
	if req.TTSEnabled != nil {
		cfg.TTS.Enabled = req.TTSEnabled
	}
	if hasKey("tts_backend") {
		cfg.TTS.Backend = strings.TrimSpace(req.TTSBackend)
	}
	if hasKey("tts_driver") {
		cfg.TTS.Driver = strings.TrimSpace(req.TTSDriver)
	}
	if hasKey("tts_model") {
		cfg.TTS.Model = strings.TrimSpace(req.TTSModel)
	}
	if hasKey("tts_voice") {
		cfg.TTS.Voice = strings.TrimSpace(req.TTSVoice)
	}
	if hasKey("tts_language") {
		cfg.TTS.Language = strings.TrimSpace(req.TTSLanguage)
	}
	if req.TTSSpeed > 0 {
		cfg.TTS.Speed = req.TTSSpeed
	}
	if hasKey("tts_base_url") {
		cfg.TTS.BaseURL = strings.TrimSpace(req.TTSBaseURL)
	}
	if hasKey("tts_api_key_env") {
		cfg.TTS.APIKeyEnv = strings.TrimSpace(req.TTSAPIKeyEnv)
	}
	if hasKey("tts_command") {
		cfg.TTS.Command = strings.TrimSpace(req.TTSCommand)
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

type setToolPermissionRequest struct {
	ProjectRoot string `json:"project_root"`
	ToolName    string `json:"tool_name"`
	Effect      string `json:"effect"`
}

func (s *Server) handleSetToolPermission(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	sessionID := r.PathValue("sessionId")
	var req setToolPermissionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, APIError{Error: "invalid json body", Code: "bad_request"})
		return
	}
	toolName := strings.TrimSpace(req.ToolName)
	effect := strings.ToLower(strings.TrimSpace(req.Effect))
	if toolName == "" || (effect != "allow" && effect != "ask" && effect != "deny") {
		writeJSON(w, http.StatusBadRequest, APIError{Error: "tool_name and effect (allow|ask|deny) are required", Code: "bad_request"})
		return
	}
	diskRoot, _, err := s.resolveWorkspaceRoot(principalFromContext(r.Context()), req.ProjectRoot, false)
	if err != nil {
		writeJSON(w, http.StatusForbidden, APIError{Error: err.Error(), Code: "forbidden"})
		return
	}
	sess, err := session.Load(diskRoot, sessionID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, APIError{Error: err.Error(), Code: "not_found"})
		return
	}
	var cfg *taijicfg.Config
	var toolReg *tools.Registry
	if s.rt != nil {
		cfg = s.rt.Config
		toolReg = s.rt.Tools
	}
	if err := settings.SetToolPermission(cfg, toolReg, &sess.State.Settings, toolName, effect); err != nil {
		writeJSON(w, http.StatusInternalServerError, APIError{Error: err.Error(), Code: "save_failed"})
		return
	}
	if cfg != nil {
		if err := cfg.Save(); err != nil {
			writeJSON(w, http.StatusInternalServerError, APIError{Error: err.Error(), Code: "save_failed"})
			return
		}
	}
	if err := sess.Save(); err != nil {
		writeJSON(w, http.StatusInternalServerError, APIError{Error: err.Error(), Code: "save_failed"})
		return
	}
	writeJSON(w, http.StatusOK, BuildContextPanelSnapshot(s.rt, diskRoot, sess))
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
		var prefs UserPreferences
		if s.userPrefs != nil {
			prefs, _ = s.userPrefs.Get(p.UserID)
		}
		out, err := buildChatOnlyWebSettings(s.rt, diskRoot, sessionID, scope, p.Policy, prefs)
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
	pol := p.Policy
	out.EffectivePolicy = &pol
	if p.UserID != "" && s.userPrefs != nil && scope == "user" {
		if prefs, ok := s.userPrefs.Get(p.UserID); ok {
			mergePersonalPrefsIntoWebSettings(&out, prefs)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handlePersonalSettingsGet(w http.ResponseWriter, r *http.Request) {
	p := principalFromContext(r.Context())
	out := emptyWebSettings("user")
	if s.rt != nil && s.rt.Config != nil {
		out.Appearance = settings.FillAppearance(s.rt.Config.UI)
		out.Appearance.AutoCompactContextPct = 0
		out.KeybindingStyle = s.rt.Config.UI.KeybindingStyleOrDefault()
		out.VimEscapeSequence = s.rt.Config.UI.VimEscapeSequenceOrDefault()
		out.LeaderKey = s.rt.Config.UI.LeaderKeyOrDefault()
		out.KeyOpenThemePicker = s.rt.Config.UI.KeybindingsOrDefault().OpenThemePicker
		sttCfg := s.rt.Config.ResolvedSTT()
		out.STTEnabled = sttCfg.EnabledOrDefault()
		out.STTLanguage = sttCfg.Language
		out.STTIndicatorMode = sttCfg.IndicatorModeOrDefault()
		out.STTTrimSilence = sttCfg.TrimSilenceOrDefault()
		out.STTSilenceLevel = sttCfg.SilenceLevel
		out.STTQuality = sttCfg.Quality
		out.STTSampleRate = sttCfg.SampleRate
		ttsCfg := s.rt.Config.ResolvedTTS()
		out.TTSEnabled = ttsCfg.EnabledOrDefault()
		out.TTSVoice = ttsCfg.Voice
		out.TTSLanguage = ttsCfg.Language
		out.TTSSpeed = ttsCfg.SpeedOrDefault()
		if p.IsAdmin() {
			ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
			status, _ := stt.Status(ctx, s.rt.Config)
			out.STTActiveBackend = status.ActiveBackend
			if out.STTActiveBackend == "" {
				out.STTActiveBackend = "none"
			}
			ttsStatus, _ := tts.Status(ctx, s.rt.Config)
			cancel()
			out.TTSActiveBackend = ttsStatus.ActiveBackend
			if out.TTSActiveBackend == "" {
				out.TTSActiveBackend = "none"
			}
		}
	}
	if p.UserID != "" && s.userPrefs != nil {
		if prefs, ok := s.userPrefs.Get(p.UserID); ok {
			mergePersonalPrefsIntoWebSettings(&out, prefs)
		}
	}
	if !p.IsAdmin() {
		out.STTDriver = ""
		out.STTModel = ""
		out.STTCaptureDevice = ""
		out.STTDriverOptions = []string{}
		out.STTModelOptions = []string{}
		out.STTBackend = ""
		out.STTBaseURL = ""
		out.STTAPIKeyEnv = ""
		out.STTCommand = ""
		out.STTDriversError = ""
		out.STTActiveBackend = ""
		clearWebTTSAdminFields(&out)
	}
	pol := p.Policy
	out.EffectivePolicy = &pol
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handlePersonalSettingsPatch(w http.ResponseWriter, r *http.Request) {
	p := principalFromContext(r.Context())
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, APIError{Error: "invalid body", Code: "bad_request"})
		return
	}
	_ = r.Body.Close()

	var rawKeys map[string]json.RawMessage
	if err := json.Unmarshal(rawBody, &rawKeys); err != nil {
		writeJSON(w, http.StatusBadRequest, APIError{Error: "invalid json", Code: "bad_request"})
		return
	}
	var body ApplyWebSettingsRequest
	if err := json.Unmarshal(rawBody, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, APIError{Error: "invalid json", Code: "bad_request"})
		return
	}
	body.Scope = "user"
	if !p.IsAdmin() {
		if err := validateNonAdminSettingsUpdate(body, rawKeys, p.Policy); err != nil {
			var forbidden policyForbiddenError
			if errors.As(err, &forbidden) {
				writeJSON(w, http.StatusForbidden, APIError{Error: err.Error(), Code: "forbidden"})
				return
			}
			writeJSON(w, http.StatusBadRequest, APIError{Error: err.Error(), Code: "bad_request"})
			return
		}
	}
	userKey := strings.TrimSpace(p.UserID)
	if userKey == "" {
		userKey = "admin"
	}
	existing, _ := s.userPrefs.Get(userKey)
	next := buildUserPrefsFromRawJSON(existing, rawBody)
	if err := s.userPrefs.Set(userKey, next); err != nil {
		writeJSON(w, http.StatusInternalServerError, APIError{Error: err.Error(), Code: "internal"})
		return
	}
	writeJSON(w, http.StatusOK, OKResponse{OK: true})
}

func (s *Server) handleSettingsPost(w http.ResponseWriter, r *http.Request) {
	p := principalFromContext(r.Context())
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, APIError{Error: "invalid body", Code: "bad_request"})
		return
	}
	_ = r.Body.Close()

	var rawKeys map[string]json.RawMessage
	if err := json.Unmarshal(rawBody, &rawKeys); err != nil {
		writeJSON(w, http.StatusBadRequest, APIError{Error: "invalid json", Code: "bad_request"})
		return
	}
	var body ApplyWebSettingsRequest
	if err := json.Unmarshal(rawBody, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, APIError{Error: "invalid json", Code: "bad_request"})
		return
	}

	diskRoot, _, err := s.resolveWorkspaceRoot(p, body.ProjectRoot, false)
	if err != nil {
		writeJSON(w, http.StatusForbidden, APIError{Error: err.Error(), Code: "forbidden"})
		return
	}
	body.ProjectRoot = diskRoot

	if p.IsChatOnlyUser() {
		if err := validateNonAdminSettingsUpdate(body, rawKeys, p.Policy); err != nil {
			var forbidden policyForbiddenError
			if errors.As(err, &forbidden) {
				writeJSON(w, http.StatusForbidden, APIError{Error: err.Error(), Code: "forbidden"})
				return
			}
			writeJSON(w, http.StatusBadRequest, APIError{Error: err.Error(), Code: "bad_request"})
			return
		}
		if err := applyNonAdminWebSettings(s.rt, s.hub, s.userPrefs, p, body, rawKeys, rawBody); err != nil {
			writeJSON(w, http.StatusBadRequest, APIError{Error: err.Error(), Code: "bad_request"})
			return
		}
		writeJSON(w, http.StatusOK, OKResponse{OK: true})
		return
	}
	if strings.TrimSpace(body.Scope) == "user" && p.UserID != "" && s.userPrefs != nil {
		existing, _ := s.userPrefs.Get(p.UserID)
		if err := s.userPrefs.Set(p.UserID, buildUserPrefsFromRawJSON(existing, rawBody)); err != nil {
			writeJSON(w, http.StatusInternalServerError, APIError{Error: err.Error(), Code: "internal"})
			return
		}
		writeJSON(w, http.StatusOK, OKResponse{OK: true})
		return
	}
	if err := applyWebSettings(s.rt, s.hub, body, rawKeys); err != nil {
		writeJSON(w, http.StatusBadRequest, APIError{Error: err.Error(), Code: "bad_request"})
		return
	}
	writeJSON(w, http.StatusOK, OKResponse{OK: true})
}

func buildChatOnlyWebSettings(rt *runtime.Runtime, diskRoot, sessionID, scope string, policy EffectivePolicy, prefs UserPreferences) (WebSettings, error) {
	if strings.TrimSpace(scope) != "user" {
		scope = "chat"
	}
	out := emptyWebSettings(scope)
	pol := policy
	out.EffectivePolicy = &pol
	if rt == nil || rt.Config == nil {
		mergePersonalPrefsIntoWebSettings(&out, prefs)
		return out, nil
	}
	cfg := rt.Config

	// Filter providers according to group allowlist (empty = read-only current provider).
	allProviders := make([]string, 0, len(cfg.Providers))
	for id := range cfg.Providers {
		if len(policy.SettingsPolicy.ProviderAllow) == 0 || matchesAllowlist(policy.SettingsPolicy.ProviderAllow, id) {
			allProviders = append(allProviders, id)
		}
	}
	sort.Strings(allProviders)
	out.ProviderOptions = allProviders

	// Filter templates according to group allowlist.
	if len(policy.SettingsPolicy.TemplateAllow) > 0 {
		for _, t := range session.ListChatTemplates(diskRoot) {
			if containsFold(policy.SettingsPolicy.TemplateAllow, t.ID) {
				out.Templates = append(out.Templates, t)
			}
		}
	}

	// Host audio hardware & raw permissions are NEVER exposed to non-admins.
	out.STTDriver = ""
	out.STTModel = ""
	out.STTCaptureDevice = ""
	out.STTDriverOptions = []string{}
	out.STTModelOptions = []string{}
	out.STTBackend = ""
	out.STTBaseURL = ""
	out.STTAPIKeyEnv = ""
	out.STTCommand = ""
	out.STTDriversError = ""
	out.STTActiveBackend = ""
	clearWebTTSAdminFields(&out)
	out.Permissions = []PermissionRule{}

	// Narrow-only resource lists filtered to group allowed resources.
	out.MCPAvailable = subtractStrings(policy.Resources.MCPServers.Allow, policy.Resources.MCPServers.Deny)
	out.SkillsAvailable = append([]string{}, policy.Resources.SkillsAllow...)
	out.BuiltinToolsAvailable = unionStrings(policy.Resources.BuiltinTools.Allow, policy.Resources.BuiltinTools.Ask)

	sess, err := session.Load(diskRoot, sessionID)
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
	out.ChainOfThought = strings.TrimSpace(st.ChainOfThought)
	out.ThinkingLevel = out.ChainOfThought
	out.ThinkingLevels = modelthink.ThinkingValues("", out.Model, nil)
	if out.ThinkingLevels == nil {
		out.ThinkingLevels = []string{}
	}
	if models, err := listProviderModelOptions(context.Background(), cfg, out.Provider); err == nil && len(models) > 0 {
		for _, m := range models {
			if len(policy.SettingsPolicy.ModelAllow) > 0 && !matchesAllowlist(policy.SettingsPolicy.ModelAllow, m.ID) && !matchesAllowlist(policy.SettingsPolicy.ModelAllow, m.Name) {
				continue
			}
			out.ModelOptions = append(out.ModelOptions, m)
			out.ProviderModels = append(out.ProviderModels, m.ID)
		}
	}
	ui := sess.UISettingsForDisplay(cfg)
	out.Appearance = settings.FillAppearance(ui)
	if st.AutoCompactContextPct != nil {
		out.Appearance.AutoCompactContextPct = *st.AutoCompactContextPct
	} else {
		out.Appearance.AutoCompactContextPct = 0
	}
	if st.MaxSteps != nil {
		out.MaxSteps = *st.MaxSteps
	}
	if st.Temperature != nil {
		out.Temperature = *st.Temperature
		out.TemperatureSet = true
	}
	if st.MaxTokens != nil {
		out.MaxTokens = *st.MaxTokens
		out.MaxTokensSet = true
	}
	if st.ContextWindow != nil {
		out.ContextWindow = *st.ContextWindow
		out.ContextWindowSet = true
	}
	if st.DecisionsEnabled != nil {
		out.DecisionsEnabled = *st.DecisionsEnabled
	}
	if st.MemoryEnabled != nil {
		out.MemoryEnabled = *st.MemoryEnabled
	}
	out.CouncilEnabled = st.CouncilEnabled
	out.CouncilActors = append([]string{}, st.CouncilActors...)
	out.SystemPromptExtra = st.SystemPromptExtra
	out.MCPEnabled = append([]string{}, st.MCPServers...)
	out.SkillsAllow = append([]string{}, st.SkillsAllow...)
	out.SkillsDeny = append([]string{}, st.SkillsDeny...)
	out.BuiltinToolsAllow = append([]string{}, st.BuiltinToolsAllow...)
	out.BuiltinToolsDeny = append([]string{}, st.BuiltinToolsDeny...)

	out.KeybindingStyle = cfg.UI.KeybindingStyleOrDefault()
	out.VimEscapeSequence = cfg.UI.VimEscapeSequenceOrDefault()
	out.LeaderKey = cfg.UI.LeaderKeyOrDefault()
	out.KeyOpenThemePicker = cfg.UI.KeybindingsOrDefault().OpenThemePicker

	stt := cfg.ResolvedSTT()
	out.STTEnabled = stt.EnabledOrDefault()
	out.STTLanguage = stt.Language
	out.STTIndicatorMode = stt.IndicatorModeOrDefault()
	out.STTQuality = stt.Quality
	out.STTTrimSilence = stt.TrimSilenceOrDefault()
	out.STTSilenceLevel = stt.SilenceLevel
	out.STTSampleRate = stt.SampleRate

	ttsCfg := cfg.ResolvedTTS()
	out.TTSEnabled = ttsCfg.EnabledOrDefault()
	out.TTSVoice = ttsCfg.Voice
	out.TTSLanguage = ttsCfg.Language
	out.TTSSpeed = ttsCfg.SpeedOrDefault()

	// Overlay this user's personal Tier 1 preferences on top.
	mergePersonalPrefsIntoWebSettings(&out, prefs)
	return out, nil
}

func applyNonAdminWebSettings(rt *runtime.Runtime, hub *Hub, prefsStore *userPrefsStore, p Principal, req ApplyWebSettingsRequest, rawKeys map[string]json.RawMessage, rawBody []byte) error {
	// Always store Tier 1 personal UX settings via pointer patch (never zeroes untouched fields
	// and never mutates global host config).
	if prefsStore != nil && strings.TrimSpace(p.UserID) != "" {
		existing, _ := prefsStore.Get(p.UserID)
		next := buildUserPrefsFromRawJSON(existing, rawBody)
		if err := prefsStore.Set(p.UserID, next); err != nil {
			return err
		}
	}

	if strings.TrimSpace(req.Scope) == "user" || strings.TrimSpace(req.SessionID) == "" {
		return nil
	}

	sess, err := session.Load(req.ProjectRoot, req.SessionID)
	if err != nil {
		return err
	}
	st := &sess.State.Settings
	hasKey := func(k string) bool {
		_, ok := rawKeys[k]
		return ok
	}

	if name := strings.TrimSpace(req.SessionName); name != "" && name != strings.TrimSpace(sess.State.Name) {
		_ = sess.SetName(name, true)
	}
	if hasKey("template_id") {
		st.TemplateID = strings.TrimSpace(req.TemplateID)
	}
	if hasKey("provider") && strings.TrimSpace(req.Provider) != "" && rt != nil && rt.Config != nil {
		if _, ok := rt.Config.Providers[strings.TrimSpace(req.Provider)]; ok {
			sess.State.Provider = strings.TrimSpace(req.Provider)
			st.Provider = strings.TrimSpace(req.Provider)
		}
	}
	if hasKey("model") && strings.TrimSpace(req.Model) != "" {
		st.Model = strings.TrimSpace(req.Model)
	}
	if hasKey("temperature") && req.TemperatureSet {
		v := req.Temperature
		st.Temperature = &v
	}
	if hasKey("max_tokens") && req.MaxTokensSet {
		v := req.MaxTokens
		st.MaxTokens = &v
	}
	if hasKey("context_window") && req.ContextWindowSet && req.ContextWindow > 0 {
		v := req.ContextWindow
		st.ContextWindow = &v
	}
	if hasKey("auto_compact_context_pct") {
		v := req.AutoCompactContextPct
		st.AutoCompactContextPct = &v
	}
	if hasKey("max_steps") && req.MaxSteps > 0 {
		v := req.MaxSteps
		st.MaxSteps = &v
	}
	if hasKey("memory_enabled") && req.MemoryEnabled != nil {
		v := *req.MemoryEnabled
		st.MemoryEnabled = &v
	}
	if hasKey("decisions_enabled") && req.DecisionsEnabled != nil {
		v := *req.DecisionsEnabled
		st.DecisionsEnabled = &v
	}
	if hasKey("council_enabled") && req.CouncilEnabled != nil {
		st.CouncilEnabled = *req.CouncilEnabled
	}
	if hasKey("council_actors") && req.CouncilActors != nil {
		st.CouncilActors = append([]string{}, req.CouncilActors...)
	}
	if hasKey("system_prompt_extra") {
		st.SystemPromptExtra = req.SystemPromptExtra
	}
	if hasKey("mcp_enabled") && req.MCPEnabled != nil {
		st.MCPServers = settings.NormalizeStringList(req.MCPEnabled)
	}
	if hasKey("builtin_tools_allow") && req.BuiltinToolsAllow != nil {
		st.BuiltinToolsAllow = settings.NormalizeStringList(req.BuiltinToolsAllow)
	}
	if hasKey("builtin_tools_deny") && req.BuiltinToolsDeny != nil {
		st.BuiltinToolsDeny = settings.NormalizeStringList(req.BuiltinToolsDeny)
	}
	if hasKey("skills_allow") && req.SkillsAllow != nil {
		st.SkillsAllow = settings.NormalizeStringList(req.SkillsAllow)
	}
	if hasKey("skills_deny") && req.SkillsDeny != nil {
		st.SkillsDeny = settings.NormalizeStringList(req.SkillsDeny)
	}
	if sp := strings.TrimSpace(req.StreamPacing); sp != "" {
		st.StreamPacing = sp
	}
	if req.ThoughtMaxChars > 0 {
		v := req.ThoughtMaxChars
		st.ThoughtMaxChars = &v
	}
	cot := strings.TrimSpace(req.ChainOfThought)
	if cot == "" && hasKey("thinking_level") {
		cot = strings.TrimSpace(req.ThinkingLevel)
	}
	if cot != "" {
		st.ChainOfThought = cot
	}

	if err := sess.Save(); err != nil {
		return err
	}
	if hub != nil {
		hub.BroadcastForOwner(p.OwnerKey(), req.SessionID, "sidebar_updated", map[string]any{})
		hub.BroadcastContextUpdatedForOwner(p.OwnerKey(), req.SessionID)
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
