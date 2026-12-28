package main

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"unicode"

	"github.com/coditary/taiji/internal/agent"
	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/modelref"
	"github.com/coditary/taiji/internal/packs"
	"github.com/coditary/taiji/internal/permissions"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/tools"

	"gopkg.in/yaml.v3"
)

type mcpToolPayload struct {
	Server         string `json:"server"`
	Name           string `json:"name"`
	RegisteredName string `json:"registered_name"`
	Namespace      string `json:"namespace"`
	Description    string `json:"description"`
}

type repoPayload struct {
	Name        string            `json:"name"`
	Path        string            `json:"path"`
	Description string            `json:"description,omitempty"`
	Preset      string            `json:"preset,omitempty"`
	Enabled     bool              `json:"enabled"`
	IsGit       bool              `json:"is_git"`
	Exists      bool              `json:"exists"`
	Tools       map[string]string `json:"tools,omitempty"`
}

type settingsPayload struct {
	Scope string `json:"scope"`

	SessionName          string   `json:"session_name"`
	TemplateID           string   `json:"template_id"`
	Preset               string   `json:"preset"`
	Provider             string   `json:"provider"`
	ProviderOptions      []string `json:"provider_options"`
	Model                string   `json:"model"`
	ModelDefault         string   `json:"model_default"`
	Temperature          float64  `json:"temperature"`
	TemperatureSet       bool     `json:"temperature_set"`
	TemperatureDefault   float64  `json:"temperature_default"`
	MaxTokens            int      `json:"max_tokens"`
	MaxTokensSet         bool     `json:"max_tokens_set"`
	MaxTokensDefault     int      `json:"max_tokens_default"`
	ContextWindow        int      `json:"context_window"`
	ContextWindowSet     bool     `json:"context_window_set"`
	ContextWindowDefault int      `json:"context_window_default"`
	ProviderLabels       []string `json:"provider_labels"`
	ProviderModels       []string `json:"provider_models"`
	ProviderIsLocal      bool     `json:"provider_is_local"`
	MaxSteps             int      `json:"max_steps"`
	ChainOfThought       string   `json:"chain_of_thought"`
	ThoughtMaxChars      int      `json:"thought_max_chars"`
	SystemPromptExtra    string   `json:"system_prompt_extra"`
	Presentation         string   `json:"presentation"`
	TurnMetricsPreset    string   `json:"turn_metrics_preset"`
	ToolLabelsLocale     string   `json:"tool_labels_locale"`

	UITheme                        string `json:"ui_theme"`
	UILocale                       string `json:"ui_locale"`
	UICorners                      string `json:"ui_corners"`
	ContextBarStyle                string `json:"context_bar_style"`
	ToolCallDensity                string `json:"tool_call_density"`
	FileDiffLayout                 string `json:"file_diff_layout"`
	ActivitySpacingLines           int    `json:"activity_spacing_lines"`
	MessageSpacingLines            int    `json:"message_spacing_lines"`
	ActivityShowPipelineTitle      bool   `json:"activity_show_pipeline_title"`
	ToolExpandShowParameters       bool   `json:"tool_expand_show_parameters"`
	ToolExpandShowResult           bool   `json:"tool_expand_show_result"`
	ToolExpandArgsFormat           string `json:"tool_expand_args_format"`
	ToolExpandResultFormat         string `json:"tool_expand_result_format"`
	TurnMetricsShowActions         bool   `json:"turn_metrics_show_actions"`
	CodeBlockWrap                  bool   `json:"code_block_wrap"`
	ChatWidth                      string `json:"chat_width"`
	ReduceMotion                   bool   `json:"reduce_motion"`
	MessageTimestamps              bool   `json:"message_timestamps"`
	MessageTimeClock               string `json:"message_time_clock"`
	StickyUserMessage              bool   `json:"sticky_user_message"`
	MessageFillBackground          bool   `json:"message_fill_background"`
	UserMessageFillBackground      bool   `json:"user_message_fill_background"`
	AssistantMessageFillBackground bool   `json:"assistant_message_fill_background"`
	UserMessageStyle               string `json:"user_message_style"`
	UserMessageAlign               string `json:"user_message_align"`
	UserMessageMaxWidthPct         int    `json:"user_message_max_width_pct"`
	AssistantMessageStyle          string `json:"assistant_message_style"`
	AssistantMessageAlign          string `json:"assistant_message_align"`
	AssistantMessageMaxWidthPct    int    `json:"assistant_message_max_width_pct"`
	AutoCompactContextPct          int    `json:"auto_compact_context_pct"`
	KeyOpenThemePicker             string `json:"key_open_theme_picker"`
	KeybindingStyle                string `json:"keybinding_style"`
	VimEscapeSequence              string `json:"vim_escape_sequence"`
	LeaderKey                      string `json:"leader_key"`

	MCPAvailable    []string         `json:"mcp_available"`
	MCPEnabled      []string         `json:"mcp_enabled"`
	MCPTools        []mcpToolPayload `json:"mcp_tools"`
	MCPToolsDeny    []string         `json:"mcp_tools_deny"`
	SkillsAvail     []string         `json:"skills_available"`
	SkillsAllow     []string         `json:"skills_allow"`
	SkillsDeny      []string         `json:"skills_deny"`
	PermActions     []string         `json:"permissions_action"`
	PermResources   []string         `json:"permissions_resource"`
	PermEffects     []string         `json:"permissions_effect"`
	PacksAvail      []string         `json:"packs_available"`
	PacksNodeCounts []int            `json:"packs_node_counts"`
	PacksAllow      []string         `json:"packs_allow"`

	DecisionsEnabled bool `json:"decisions_enabled"`
	MemoryEnabled    bool `json:"memory_enabled"`

	// Project scope (read/write when scope=project)
	ProjectDefaultProvider        string            `json:"project_default_provider,omitempty"`
	ProjectMaxSteps               int               `json:"project_max_steps,omitempty"`
	ProjectChainOfThought         string            `json:"project_chain_of_thought,omitempty"`
	ProjectOverridesSet           bool              `json:"project_overrides_set,omitempty"`
	ProjectProvider               string            `json:"project_provider,omitempty"`
	ProjectModel                  string            `json:"project_model,omitempty"`
	ProjectTemperature            *float64          `json:"project_temperature,omitempty"`
	ProjectMaxTokens              *int              `json:"project_max_tokens,omitempty"`
	ProjectContextWindow          *int              `json:"project_context_window,omitempty"`
	ProjectMaxStepsOverride       *int              `json:"project_max_steps_override,omitempty"`
	ProjectDecisionsEnabled       *bool             `json:"project_decisions_enabled,omitempty"`
	ProjectMemoryEnabled          *bool             `json:"project_memory_enabled,omitempty"`
	ProjectCouncilEnabled         *bool             `json:"project_council_enabled,omitempty"`
	ProjectCouncilActors          []string          `json:"project_council_actors,omitempty"`
	ProjectCouncilActorsSet       bool              `json:"project_council_actors_set,omitempty"`
	ProjectChainOfThoughtOverride string            `json:"project_chain_of_thought_override,omitempty"`
	ProjectMCPPolicy              map[string]bool   `json:"project_mcp_policy,omitempty"`
	ProjectSkillsPolicy           map[string]string `json:"project_skills_policy,omitempty"`
	ProjectBuiltinToolPolicy      map[string]string `json:"project_builtin_tool_policy,omitempty"`
	ProjectInstructionsPath       string            `json:"project_instructions_path,omitempty"`
	Repos                         []repoPayload     `json:"repos,omitempty"`
	RepoToolsAvailable            []string          `json:"repo_tools_available,omitempty"`

	Templates       []session.TemplateSummary `json:"templates"`
	ApplyTemplateID string                    `json:"apply_template_id,omitempty"`

	Avatar              string                 `json:"avatar,omitempty"`
	ThemeColor          string                 `json:"theme_color,omitempty"`
	TemplateDisplayName string                 `json:"template_display_name,omitempty"`
	ActorState          map[string]string      `json:"actor_state,omitempty"`
	ActorStateSummary   string                 `json:"actor_state_summary,omitempty"`
	InteractionMode     string                 `json:"interaction_mode,omitempty"`
	PlanReady           bool                   `json:"plan_ready,omitempty"`
	StreamPacing        string                 `json:"stream_pacing,omitempty"`
	CouncilEnabled      bool                   `json:"council_enabled,omitempty"`
	CouncilActors       []string               `json:"council_actors,omitempty"`
	SubAgentIDs         []string               `json:"subagent_ids,omitempty"`
	SubAgents           []session.SubAgentMeta `json:"subagents,omitempty"`

	BuiltinToolsAvailable []string `json:"builtin_tools_available,omitempty"`
	BuiltinToolsAllow     []string `json:"builtin_tools_allow,omitempty"`
	BuiltinToolsDeny      []string `json:"builtin_tools_deny,omitempty"`

	// models.dev capability hints for the selected provider model (settings UI visibility).
	ModelCatalogKnown       bool `json:"model_catalog_known"`
	ModelCatalogTemperature bool `json:"model_catalog_temperature"`
	ModelCatalogContext     int  `json:"model_catalog_context"`
	ModelCatalogOutput      int  `json:"model_catalog_output"`

	STTEnabled       bool     `json:"stt_enabled"`
	STTBackend       string   `json:"stt_backend"`
	STTDriver        string   `json:"stt_driver"`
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
	STTDriverOptions []string `json:"stt_driver_options"`
	STTDriverLabels  []string `json:"stt_driver_labels"`
	STTModelOptions  []string `json:"stt_model_options"`
	STTDriversError  string   `json:"stt_drivers_error,omitempty"`
	STTActiveBackend string   `json:"stt_active_backend"`
	STTRecording     bool     `json:"stt_recording"`

	TTSEnabled       bool     `json:"tts_enabled"`
	TTSBackend       string   `json:"tts_backend"`
	TTSDriver        string   `json:"tts_driver"`
	TTSModel         string   `json:"tts_model"`
	TTSVoice         string   `json:"tts_voice"`
	TTSLanguage      string   `json:"tts_language"`
	TTSSpeed         float32  `json:"tts_speed"`
	TTSBaseURL       string   `json:"tts_base_url"`
	TTSAPIKeyEnv     string   `json:"tts_api_key_env"`
	TTSCommand       string   `json:"tts_command"`
	TTSDriverOptions []string `json:"tts_driver_options"`
	TTSDriverLabels  []string `json:"tts_driver_labels"`
	TTSModelOptions  []string `json:"tts_model_options"`
	TTSVoiceOptions  []string `json:"tts_voice_options"`
	TTSDriversError  string   `json:"tts_drivers_error,omitempty"`
	TTSActiveBackend string   `json:"tts_active_backend"`

	CallEnabled        *bool  `json:"call_enabled,omitempty"`
	CallSilenceMS      int    `json:"call_silence_ms,omitempty"`
	CallBargeIn        string `json:"call_barge_in,omitempty"`
	CallEchoCooldownMS *int   `json:"call_echo_cooldown_ms,omitempty"`
	CallToolChime      *bool  `json:"call_tool_chime,omitempty"`
	CallVoicePrompt    *bool  `json:"call_voice_prompt,omitempty"`
}

func buildSettingsPayload(h *runtimeHandle, scope string) settingsPayload {
	scope = strings.TrimSpace(scope)
	if scope == "" {
		scope = "chat"
	}
	out := settingsPayload{Scope: scope}
	if h == nil || h.cfg == nil {
		return out
	}

	providerIDs := make([]string, 0, len(h.cfg.Providers))
	for id := range h.cfg.Providers {
		providerIDs = append(providerIDs, id)
	}
	sort.Strings(providerIDs)
	out.ProviderOptions = providerIDs
	out.RepoToolsAvailable = agent.RepoScopedTools()
	for _, r := range taijicfg.NormalizeRepos(h.cfg.Repos) {
		var toolsCopy map[string]string
		if len(r.Tools) > 0 {
			toolsCopy = make(map[string]string, len(r.Tools))
			for k, v := range r.Tools {
				toolsCopy[k] = v
			}
		}
		out.Repos = append(out.Repos, repoPayload{
			Name:        r.Name,
			Path:        r.Path,
			Description: r.Description,
			Preset:      r.Preset,
			Enabled:     r.IsEnabled(),
			IsGit:       r.IsGitRepo(),
			Exists:      r.PathExists(),
			Tools:       toolsCopy,
		})
	}
	for _, rule := range h.cfg.Permissions {
		out.PermActions = append(out.PermActions, rule.Action)
		out.PermResources = append(out.PermResources, rule.Resource)
		out.PermEffects = append(out.PermEffects, rule.Effect)
	}
	for _, id := range providerIDs {
		out.ProviderLabels = append(out.ProviderLabels, providerEngineLabel(h.cfg, id))
		if pc, ok := h.cfg.Providers[id]; ok {
			out.ProviderModels = append(out.ProviderModels, modelref.Display(strings.TrimSpace(pc.Model)))
		} else {
			out.ProviderModels = append(out.ProviderModels, "")
		}
	}

	svc, _ := h.getRuntime()
	if svc != nil && svc.MCP != nil {
		out.MCPAvailable = svc.MCP.ConnectedServers()
		sort.Strings(out.MCPAvailable)
		if catalog, err := svc.MCP.ToolCatalog(context.Background()); err == nil {
			for _, entry := range catalog {
				out.MCPTools = append(out.MCPTools, mcpToolPayload{
					Server:         entry.Server,
					Name:           entry.Name,
					RegisteredName: tools.Namespaced(entry.Server, entry.Name),
					Namespace:      entry.Server,
					Description:    entry.Description,
				})
			}
		}
	}
	if svc != nil && svc.Skills != nil {
		if all, err := svc.Skills.LoadAll(); err == nil {
			for _, sk := range all {
				out.SkillsAvail = append(out.SkillsAvail, sk.Name)
			}
			sort.Strings(out.SkillsAvail)
		}
	}
	if svc != nil && svc.PackIndex != nil && svc.PackIndex.Enabled() {
		summaries := packs.Summarize(svc.PackIndex.Nodes())
		sort.Slice(summaries, func(i, j int) bool { return summaries[i].Name < summaries[j].Name })
		for _, summary := range summaries {
			out.PacksAvail = append(out.PacksAvail, summary.Name)
			out.PacksNodeCounts = append(out.PacksNodeCounts, summary.NodeCount)
		}
	}

	rt := session.AgentRuntime{}
	if scope == "user" || scope == "project" {
		if gst, ok := loadGlobalChatSettings(); ok {
			out.TemplateID = strings.TrimSpace(gst.TemplateID)
			out.Preset = strings.TrimSpace(gst.Preset)
			out.Provider = strings.TrimSpace(gst.Provider)
			out.Model = modelref.Display(strings.TrimSpace(gst.Model))
			out.SystemPromptExtra = strings.TrimSpace(gst.SystemPromptExtra)
			out.Presentation = strings.TrimSpace(gst.Presentation)
			out.TurnMetricsPreset = strings.TrimSpace(gst.TurnMetricsPreset)
			out.ToolLabelsLocale = strings.TrimSpace(gst.ToolLabelsLocale)
			out.SkillsAllow = append([]string(nil), gst.SkillsAllow...)
			out.SkillsDeny = append([]string(nil), gst.SkillsDeny...)
			out.PacksAllow = append([]string(nil), gst.PacksAllow...)
			out.MCPEnabled = append([]string(nil), gst.MCPServers...)
			out.MCPToolsDeny = append([]string(nil), gst.MCPToolsDeny...)
			out.StreamPacing = strings.TrimSpace(gst.StreamPacing)
			out.CouncilEnabled = gst.CouncilEnabled
			out.CouncilActors = append([]string(nil), gst.CouncilActors...)
			out.BuiltinToolsAllow = append([]string(nil), gst.BuiltinToolsAllow...)
			out.BuiltinToolsDeny = append([]string(nil), gst.BuiltinToolsDeny...)
			appendDenyRulesForHiddenTools(&out)
			if gst.Temperature != nil {
				out.Temperature = *gst.Temperature
				out.TemperatureSet = true
			}
			if gst.MaxTokens != nil {
				out.MaxTokens = *gst.MaxTokens
				out.MaxTokensSet = true
			}
			if gst.MaxSteps != nil && *gst.MaxSteps > 0 {
				out.MaxSteps = *gst.MaxSteps
			}
			if mode := strings.TrimSpace(gst.ChainOfThought); mode != "" {
				out.ChainOfThought = mode
			}
			if gst.ThoughtMaxChars != nil && *gst.ThoughtMaxChars > 0 {
				out.ThoughtMaxChars = *gst.ThoughtMaxChars
			}
			if gst.ContextWindow != nil && *gst.ContextWindow > 0 {
				out.ContextWindow = *gst.ContextWindow
				out.ContextWindowSet = true
			}
			if gst.DecisionsEnabled != nil {
				out.DecisionsEnabled = *gst.DecisionsEnabled
			} else {
				out.DecisionsEnabled = h.cfg.ResolvedDecision().EnabledOrDefault()
			}
			if gst.MemoryEnabled != nil {
				out.MemoryEnabled = *gst.MemoryEnabled
			} else {
				out.MemoryEnabled = h.cfg.ResolvedMemory().EnabledOrDefault()
			}
		} else {
			out.Provider = strings.TrimSpace(h.cfg.DefaultProvider)
			out.MaxSteps = h.cfg.Agent.MaxSteps
			out.ChainOfThought = string(h.cfg.Agent.ChainOfThought.OrDefault())
			out.ThoughtMaxChars = h.cfg.Agent.ThoughtMaxChars
			out.DecisionsEnabled = h.cfg.ResolvedDecision().EnabledOrDefault()
			out.MemoryEnabled = h.cfg.ResolvedMemory().EnabledOrDefault()
			out.Presentation = "markdown"
		}
		if out.Provider == "" {
			out.Provider = strings.TrimSpace(h.cfg.DefaultProvider)
		}
		if out.MaxSteps <= 0 {
			out.MaxSteps = h.cfg.Agent.MaxSteps
		}
		if out.ChainOfThought == "" {
			out.ChainOfThought = string(h.cfg.Agent.ChainOfThought.OrDefault())
		}
		if h.session != nil {
			out.SessionName = strings.TrimSpace(h.session.State.Name)
		}
	} else if h.session != nil {
		rt = h.session.AgentRuntimeForRun(h.cfg)
		out.SessionName = strings.TrimSpace(h.session.State.Name)
		st := h.session.State.Settings
		out.TemplateID = strings.TrimSpace(st.TemplateID)
		out.Preset = strings.TrimSpace(st.Preset)
		out.Provider = h.session.ResolveProviderID(h.cfg)
		out.Model = modelref.Display(strings.TrimSpace(st.Model))
		if out.Model == "" && h.cfg != nil {
			out.Model = modelref.Display(strings.TrimSpace(h.cfg.Project.Model))
		}
		out.SystemPromptExtra = strings.TrimSpace(st.SystemPromptExtra)
		out.Presentation = h.session.PresentationMode()
		out.TurnMetricsPreset = strings.TrimSpace(st.TurnMetricsPreset)
		out.ToolLabelsLocale = strings.TrimSpace(st.ToolLabelsLocale)
		out.SkillsAllow = append([]string(nil), st.SkillsAllow...)
		out.SkillsDeny = append([]string(nil), st.SkillsDeny...)
		out.PacksAllow = append([]string(nil), st.PacksAllow...)
		out.MCPEnabled = append([]string(nil), st.MCPServers...)
		out.MCPToolsDeny = append([]string(nil), st.MCPToolsDeny...)
		out.Avatar = strings.TrimSpace(st.Avatar)
		out.ThemeColor = strings.TrimSpace(st.ThemeColor)
		out.TemplateDisplayName = strings.TrimSpace(st.TemplateDisplayName)
		st.EnsureAgents()
		h.session.State.Settings = st
		if len(st.ActorState) > 0 {
			out.ActorState = map[string]string{}
			for k, v := range st.ActorState {
				out.ActorState[k] = v
			}
		}
		out.ActorStateSummary = session.FormatAgentStates(st)
		out.InteractionMode = strings.TrimSpace(st.InteractionMode)
		if out.InteractionMode == "" {
			out.InteractionMode = "agent"
		}
		out.PlanReady = h.session.State.Plan != nil && strings.TrimSpace(h.session.State.Plan.Goal) != ""
		out.StreamPacing = strings.TrimSpace(st.StreamPacing)
		out.CouncilEnabled = st.CouncilEnabled
		out.CouncilActors = append([]string(nil), st.CouncilActors...)
		out.SubAgentIDs = st.PersistentSubAgentIDs()
		out.SubAgents = st.PersistentSubAgentMetas()
		out.BuiltinToolsAllow = append([]string(nil), st.BuiltinToolsAllow...)
		out.BuiltinToolsDeny = append([]string(nil), st.BuiltinToolsDeny...)
		appendDenyRulesForHiddenTools(&out)
		if st.Temperature != nil {
			out.Temperature = *st.Temperature
			out.TemperatureSet = true
		}
		if st.MaxTokens != nil {
			out.MaxTokens = *st.MaxTokens
			out.MaxTokensSet = true
		}
		if st.DecisionsEnabled != nil {
			out.DecisionsEnabled = *st.DecisionsEnabled
		} else {
			out.DecisionsEnabled = rt.DecisionsEnabled
		}
		if st.MemoryEnabled != nil {
			out.MemoryEnabled = *st.MemoryEnabled
		} else {
			out.MemoryEnabled = rt.MemoryEnabled
		}
		out.MaxSteps = rt.MaxSteps
		out.ChainOfThought = string(rt.ChainOfThought.OrDefault())
		out.ThoughtMaxChars = rt.ThoughtMaxChars
	} else {
		out.DecisionsEnabled = rt.DecisionsEnabled
		out.MemoryEnabled = rt.MemoryEnabled
		out.Provider = effectiveProjectProvider(h.cfg)
		if h.cfg != nil {
			out.Model = modelref.Display(strings.TrimSpace(h.cfg.Project.Model))
		}
		out.Presentation = "markdown"
		out.MaxSteps = rt.MaxSteps
		out.ChainOfThought = string(rt.ChainOfThought.OrDefault())
		out.ThoughtMaxChars = rt.ThoughtMaxChars
	}

	providerID := out.Provider
	out.ProviderIsLocal = providerIsLocalEngine(h.cfg, providerID)
	if pc, ok := h.cfg.Providers[providerID]; ok {
		out.ModelDefault = modelref.Display(strings.TrimSpace(pc.Model))
		if !out.TemperatureSet && pc.Temperature > 0 {
			out.Temperature = pc.Temperature
		}
		if !out.MaxTokensSet && pc.MaxTokens > 0 {
			out.MaxTokens = pc.MaxTokens
		}
		if pc.Temperature > 0 {
			out.TemperatureDefault = pc.Temperature
		}
		if pc.MaxTokens > 0 {
			out.MaxTokensDefault = pc.MaxTokens
		}
		out.ContextWindowDefault = session.ResolveContextWindow(h.cfg, providerID)
		if h.session != nil {
			if v := h.session.State.Settings.ContextWindow; v != nil && *v > 0 {
				out.ContextWindow = *v
				out.ContextWindowSet = true
			}
		}
		if !out.ContextWindowSet {
			out.ContextWindow = out.ContextWindowDefault
		}
	}
	if out.ContextWindowDefault <= 0 {
		out.ContextWindowDefault = session.ResolveContextWindow(h.cfg, providerID)
	}
	if out.ContextWindow <= 0 {
		out.ContextWindow = out.ContextWindowDefault
	}
	if out.TemperatureDefault <= 0 {
		out.TemperatureDefault = 0.7
	}
	if out.MaxTokensDefault <= 0 {
		out.MaxTokensDefault = 4096
	}
	if out.Presentation == "" {
		out.Presentation = "markdown"
	}
	if out.TurnMetricsPreset == "" {
		out.TurnMetricsPreset = strings.TrimSpace(h.cfg.UI.TurnMetrics.Preset)
		if out.TurnMetricsPreset == "" {
			out.TurnMetricsPreset = "dev"
		}
	}
	if len(out.MCPEnabled) == 0 {
		out.MCPEnabled = append([]string(nil), out.MCPAvailable...)
	}

	out.ProjectDefaultProvider = strings.TrimSpace(h.cfg.DefaultProvider)
	out.ProjectMaxSteps = h.cfg.Agent.MaxSteps
	out.ProjectChainOfThought = string(h.cfg.Agent.ChainOfThought.OrDefault())
	out.ProjectInstructionsPath = taijicfg.ProjectInstructionsPath(h.cfg.Root)
	po := h.cfg.Project.Normalize()
	out.ProjectProvider = po.Provider
	out.ProjectModel = po.Model
	if po.Temperature != nil {
		v := *po.Temperature
		out.ProjectTemperature = &v
	}
	if po.MaxTokens != nil {
		v := *po.MaxTokens
		out.ProjectMaxTokens = &v
	}
	if po.ContextWindow != nil {
		v := *po.ContextWindow
		out.ProjectContextWindow = &v
	}
	if po.MaxSteps != nil {
		v := *po.MaxSteps
		out.ProjectMaxStepsOverride = &v
	}
	if po.DecisionsEnabled != nil {
		v := *po.DecisionsEnabled
		out.ProjectDecisionsEnabled = &v
	}
	if po.MemoryEnabled != nil {
		v := *po.MemoryEnabled
		out.ProjectMemoryEnabled = &v
	}
	if po.CouncilEnabled != nil {
		v := *po.CouncilEnabled
		out.ProjectCouncilEnabled = &v
	}
	if len(po.CouncilActors) > 0 {
		out.ProjectCouncilActors = append([]string(nil), po.CouncilActors...)
		out.ProjectCouncilActorsSet = true
	}
	out.ProjectChainOfThoughtOverride = po.ChainOfThought
	if len(po.MCPPolicy) > 0 {
		out.ProjectMCPPolicy = make(map[string]bool, len(po.MCPPolicy))
		for k, v := range po.MCPPolicy {
			out.ProjectMCPPolicy[k] = v
		}
	}
	if len(po.SkillsPolicy) > 0 {
		out.ProjectSkillsPolicy = make(map[string]string, len(po.SkillsPolicy))
		for k, v := range po.SkillsPolicy {
			out.ProjectSkillsPolicy[k] = v
		}
	}
	if len(po.BuiltinToolPolicy) > 0 {
		out.ProjectBuiltinToolPolicy = make(map[string]string, len(po.BuiltinToolPolicy))
		for k, v := range po.BuiltinToolPolicy {
			out.ProjectBuiltinToolPolicy[k] = v
		}
	}
	out.Templates = session.ListChatTemplates(h.cfg.Root)
	fillModelCatalogHints(h, providerID, out.Model, out.ModelDefault, &out)
	fillAppearancePrefs(h, &out)
	out.ToolLabelsLocale = strings.TrimSpace(out.UILocale)
	if out.ToolLabelsLocale == "" {
		out.ToolLabelsLocale = "en"
	}
	fillSTTSettings(h, &out)
	out.STTRecording = sttRecording(h)
	fillTTSSettings(h, &out)
	fillCallSettings(h, &out)
	if svc != nil && svc.Tools != nil {
		hasActiveSources := svc.Sources != nil && svc.Sources.HasActiveSources()
		hasArtifacts := svc.Artifacts != nil && svc.Artifacts.HasArtifacts()
		names := filterInactiveSourceToolNames(listBuiltinToolNames(svc.Tools, out.MCPTools), hasActiveSources)
		out.BuiltinToolsAvailable = filterInactiveArtifactToolNames(names, hasArtifacts)
	}
	return out
}

func fillAppearancePrefs(h *runtimeHandle, out *settingsPayload) {
	if h == nil || h.cfg == nil || out == nil {
		return
	}
	ui := effectiveUI(h)
	theme := strings.TrimSpace(ui.Theme)
	if theme == "" {
		theme = "dark"
	}
	out.UITheme = theme
	out.UILocale = ui.LocaleOrDefault()
	corners := strings.TrimSpace(ui.CornerStyle)
	if corners == "" {
		corners = "square"
	}
	out.UICorners = corners
	out.ContextBarStyle = ui.ContextBarStyleOrDefault()
	out.TurnMetricsShowActions = ui.TurnMetrics.ShowActionsOrDefault()
	out.ToolCallDensity = ui.ToolCallDensityOrDefault()
	out.FileDiffLayout = ui.FileDiffLayoutOrDefault()
	out.ActivitySpacingLines = ui.ActivitySpacingLinesOrDefault()
	out.MessageSpacingLines = ui.MessageSpacingLinesOrDefault()
	out.ActivityShowPipelineTitle = ui.ActivityShowPipelineTitleOrDefault()
	out.ToolExpandShowParameters = ui.ToolExpandShowParametersOrDefault()
	out.ToolExpandShowResult = ui.ToolExpandShowResultOrDefault()
	out.ToolExpandArgsFormat = ui.ToolExpandArgsFormatOrDefault()
	out.ToolExpandResultFormat = ui.ToolExpandResultFormatOrDefault()
	if ui.CodeBlockWrap != nil {
		out.CodeBlockWrap = *ui.CodeBlockWrap
	} else {
		out.CodeBlockWrap = true
	}
	switch ui.ChatMaxWidth {
	case 0:
		out.ChatWidth = "auto"
	case 88:
		out.ChatWidth = "narrow"
	case 120:
		out.ChatWidth = "medium"
	default:
		if ui.ChatMaxWidth > 0 {
			out.ChatWidth = "wide"
		} else {
			out.ChatWidth = "auto"
		}
	}
	if ui.ReduceMotion != nil {
		out.ReduceMotion = *ui.ReduceMotion
	}
	out.MessageTimestamps = ui.MessageTimestampsOrDefault()
	out.MessageTimeClock = ui.MessageTimeClockOrDefault()
	out.StickyUserMessage = ui.StickyUserMessageOrDefault()
	out.MessageFillBackground = ui.MessageFillBackgroundOrDefault()
	out.UserMessageFillBackground = ui.UserMessageFillBackgroundOrDefault()
	out.AssistantMessageFillBackground = ui.AssistantMessageFillBackgroundOrDefault()
	out.UserMessageStyle = ui.UserMessageStyleOrDefault()
	out.UserMessageAlign = ui.UserMessageAlignOrDefault()
	out.UserMessageMaxWidthPct = ui.UserMessageMaxWidthPctOrDefault()
	out.AssistantMessageStyle = ui.AssistantMessageStyleOrDefault()
	out.AssistantMessageAlign = ui.AssistantMessageAlignOrDefault()
	out.AssistantMessageMaxWidthPct = ui.AssistantMessageMaxWidthPctOrDefault()
	out.AutoCompactContextPct = ui.AutoCompactContextPct
	kb := ui.KeybindingsOrDefault()
	out.KeyOpenThemePicker = kb.OpenThemePicker
	out.KeybindingStyle = ui.KeybindingStyleOrDefault()
	out.VimEscapeSequence = ui.VimEscapeSequenceOrDefault()
	out.LeaderKey = ui.LeaderKeyOrDefault()
}

func applyAppearancePrefs(cfg *taijicfg.Config, payload settingsPayload) {
	if cfg == nil {
		return
	}
	theme := strings.TrimSpace(payload.UITheme)
	if theme == "" {
		theme = "dark"
	}
	cfg.UI.Theme = theme
	cfg.UI.Locale = taijicfg.NormalizeUILocale(payload.UILocale)
	cfg.UI.ToolLabels.Locale = taijicfg.NormalizeUILocale(payload.UILocale)
	corners := strings.TrimSpace(payload.UICorners)
	if corners == "" {
		corners = "square"
	}
	switch strings.ToLower(corners) {
	case "rounded":
		corners = "rounded"
	case "flat", "filled", "minimal":
		corners = "flat"
	default:
		corners = "square"
	}
	cfg.UI.CornerStyle = corners
	cfg.UI.ContextBarStyle = taijicfg.NormalizeContextBarStyle(payload.ContextBarStyle)
	show := payload.TurnMetricsShowActions
	cfg.UI.TurnMetrics.ShowActions = &show
	cfg.UI.ToolCallDensity = taijicfg.NormalizeToolCallDensity(payload.ToolCallDensity)
	cfg.UI.FileDiffLayout = taijicfg.NormalizeFileDiffLayout(payload.FileDiffLayout)
	cfg.UI.ActivitySpacingLines = taijicfg.ClampSpacingLines(payload.ActivitySpacingLines)
	cfg.UI.MessageSpacingLines = taijicfg.ClampSpacingLines(payload.MessageSpacingLines)
	showPipeline := payload.ActivityShowPipelineTitle
	cfg.UI.ActivityShowPipelineTitle = &showPipeline
	showToolParams := payload.ToolExpandShowParameters
	cfg.UI.ToolExpandShowParameters = &showToolParams
	showToolResult := payload.ToolExpandShowResult
	cfg.UI.ToolExpandShowResult = &showToolResult
	cfg.UI.ToolExpandArgsFormat = taijicfg.NormalizeToolExpandArgsFormat(payload.ToolExpandArgsFormat)
	cfg.UI.ToolExpandResultFormat = taijicfg.NormalizeToolExpandResultFormat(payload.ToolExpandResultFormat)
	wrap := payload.CodeBlockWrap
	cfg.UI.CodeBlockWrap = &wrap
	switch strings.TrimSpace(payload.ChatWidth) {
	case "narrow":
		cfg.UI.ChatMaxWidth = 88
	case "medium":
		cfg.UI.ChatMaxWidth = 120
	case "wide":
		cfg.UI.ChatMaxWidth = 160
	default:
		cfg.UI.ChatMaxWidth = 0
	}
	motion := payload.ReduceMotion
	cfg.UI.ReduceMotion = &motion
	ts := payload.MessageTimestamps
	cfg.UI.MessageTimestamps = &ts
	cfg.UI.MessageTimeClock = taijicfg.UIConfig{MessageTimeClock: payload.MessageTimeClock}.MessageTimeClockOrDefault()
	sticky := payload.StickyUserMessage
	cfg.UI.StickyUserMessage = &sticky
	msgFill := payload.MessageFillBackground
	cfg.UI.MessageFillBackground = &msgFill
	userFill := payload.UserMessageFillBackground
	cfg.UI.UserMessageFillBackground = &userFill
	asstFill := payload.AssistantMessageFillBackground
	cfg.UI.AssistantMessageFillBackground = &asstFill
	cfg.UI.UserMessageStyle = taijicfg.NormalizeUserMessageStyle(payload.UserMessageStyle)
	cfg.UI.UserMessageAlign = taijicfg.NormalizeMessageAlign(payload.UserMessageAlign)
	cfg.UI.UserMessageMaxWidthPct = taijicfg.UIConfig{UserMessageMaxWidthPct: payload.UserMessageMaxWidthPct}.UserMessageMaxWidthPctOrDefault()
	cfg.UI.AssistantMessageStyle = taijicfg.NormalizeUserMessageStyle(payload.AssistantMessageStyle)
	cfg.UI.AssistantMessageAlign = taijicfg.NormalizeMessageAlign(payload.AssistantMessageAlign)
	cfg.UI.AssistantMessageMaxWidthPct =
		taijicfg.UIConfig{AssistantMessageMaxWidthPct: payload.AssistantMessageMaxWidthPct}.AssistantMessageMaxWidthPctOrDefault()
	if payload.AutoCompactContextPct < 0 {
		cfg.UI.AutoCompactContextPct = 0
	} else if payload.AutoCompactContextPct > 100 {
		cfg.UI.AutoCompactContextPct = 100
	} else {
		cfg.UI.AutoCompactContextPct = payload.AutoCompactContextPct
	}
	kb := taijicfg.NormalizeUIShortcut(payload.KeyOpenThemePicker)
	if kb == "" {
		kb = "Ctrl+T"
	}
	cfg.UI.Keybindings.OpenThemePicker = kb
	cfg.UI.KeybindingStyle = taijicfg.NormalizeKeybindingStyle(payload.KeybindingStyle)
	cfg.UI.VimEscapeSequence = taijicfg.NormalizeVimEscapeSequence(payload.VimEscapeSequence)
	cfg.UI.LeaderKey = taijicfg.NormalizeLeaderKey(payload.LeaderKey)
}

func fillModelCatalogHints(h *runtimeHandle, providerID, model, modelDefault string, out *settingsPayload) {
	if h == nil || h.cfg == nil || out == nil {
		return
	}
	providerID = strings.TrimSpace(providerID)
	candidates := modelref.Candidates(h.cfg, providerID)
	modelCanon := modelref.Expand(strings.TrimSpace(model), candidates)
	if modelCanon == "" {
		modelCanon = modelref.Expand(strings.TrimSpace(modelDefault), candidates)
	}
	if modelCanon == "" {
		modelCanon = strings.TrimSpace(model)
	}
	if modelCanon == "" {
		return
	}
	details, err := provider.GetProviderModelDetails(context.Background(), h.cfg, providerID, modelCanon)
	if err != nil {
		return
	}
	out.ModelCatalogKnown = details.CatalogKnown
	out.ModelCatalogTemperature = details.Temperature
	out.ModelCatalogContext = details.Context
	out.ModelCatalogOutput = details.Output
}

func applyCatalogCapabilityLimits(hints settingsPayload, st *session.Settings) {
	if st == nil || !hints.ModelCatalogKnown {
		return
	}
	if !hints.ModelCatalogTemperature {
		st.Temperature = nil
	}
	if hints.ModelCatalogOutput <= 0 {
		st.MaxTokens = nil
	}
	if hints.ModelCatalogContext > 0 {
		v := hints.ModelCatalogContext
		st.ContextWindow = &v
	} else {
		st.ContextWindow = nil
	}
}

func stripUnsupportedModelSettings(h *runtimeHandle, providerID, model, modelDefault string, st *session.Settings) {
	if h == nil || h.cfg == nil || st == nil {
		return
	}
	var hints settingsPayload
	fillModelCatalogHints(h, providerID, model, modelDefault, &hints)
	applyCatalogCapabilityLimits(hints, st)
}

func applySettingsPayload(h *runtimeHandle, payload settingsPayload) error {
	if h == nil || h.cfg == nil {
		return fmt.Errorf("runtime not ready")
	}
	scope := strings.TrimSpace(payload.Scope)
	if scope == "" {
		scope = "chat"
	}
	if scope == "project" {
		if payload.ProjectOverridesSet {
			next := taijicfg.ProjectOverrides{
				Provider:          payload.ProjectProvider,
				Model:             payload.ProjectModel,
				Temperature:       payload.ProjectTemperature,
				MaxTokens:         payload.ProjectMaxTokens,
				ContextWindow:     payload.ProjectContextWindow,
				MaxSteps:          payload.ProjectMaxStepsOverride,
				DecisionsEnabled:  payload.ProjectDecisionsEnabled,
				MemoryEnabled:     payload.ProjectMemoryEnabled,
				CouncilEnabled:    payload.ProjectCouncilEnabled,
				ChainOfThought:    payload.ProjectChainOfThoughtOverride,
				MCPPolicy:         payload.ProjectMCPPolicy,
				SkillsPolicy:      payload.ProjectSkillsPolicy,
				BuiltinToolPolicy: payload.ProjectBuiltinToolPolicy,
			}
			if payload.ProjectCouncilActorsSet {
				next.CouncilActors = append([]string(nil), payload.ProjectCouncilActors...)
			}
			h.cfg.Project = next.Normalize()
		} else {
			if id := strings.TrimSpace(payload.ProjectDefaultProvider); id != "" {
				h.cfg.DefaultProvider = id
			}
			if payload.ProjectMaxSteps > 0 {
				h.cfg.Agent.MaxSteps = payload.ProjectMaxSteps
			}
			if mode := strings.TrimSpace(payload.ProjectChainOfThought); mode != "" {
				h.cfg.Agent.ChainOfThought = taijicfg.ChainOfThoughtMode(mode)
			}
		}
		if payload.Repos != nil {
			next := make([]taijicfg.ProjectRepo, 0, len(payload.Repos))
			for _, r := range payload.Repos {
				enabled := r.Enabled
				next = append(next, taijicfg.ProjectRepo{
					Name:        r.Name,
					Path:        r.Path,
					Description: r.Description,
					Preset:      r.Preset,
					Enabled:     &enabled,
					Tools:       r.Tools,
				})
			}
			h.cfg.Repos = taijicfg.NormalizeRepos(next)
		}
		applyAppearancePrefs(h.cfg, payload)
		applySTTSettings(h.cfg, payload)
		applyTTSSettings(h.cfg, payload)
		applyCallSettings(h.cfg, payload)
		if err := applyPermissionSettings(h, payload); err != nil {
			return err
		}
		if err := h.cfg.Save(); err != nil {
			return err
		}
		if payload.ProjectOverridesSet {
			return nil
		}
		st := session.Settings{}
		if chat, ok := taijicfg.LoadGlobalChat(); ok {
			if raw, err := yaml.Marshal(chat); err == nil {
				_ = yaml.Unmarshal(raw, &st)
			}
		}
		if id := strings.TrimSpace(payload.ProjectDefaultProvider); id != "" {
			st.Provider = id
		}
		if payload.ProjectMaxSteps > 0 {
			v := payload.ProjectMaxSteps
			st.MaxSteps = &v
		}
		if mode := strings.TrimSpace(payload.ProjectChainOfThought); mode != "" {
			st.ChainOfThought = mode
		}
		return saveGlobalChatSettings(st)
	}

	if h.session == nil && scope != "user" {
		return fmt.Errorf("no active session")
	}
	if h.session != nil {
		if tid := strings.TrimSpace(payload.ApplyTemplateID); tid != "" {
			if err := session.ApplyChatTemplate(h.session, h.cfg.Root, tid); err != nil {
				return err
			}
		}
	}
	st := session.Settings{}
	if scope == "user" {
		if gst, ok := loadGlobalChatSettings(); ok {
			st = gst
		}
	} else if h.session != nil {
		st = h.session.State.Settings
	} else if gst, ok := loadGlobalChatSettings(); ok {
		st = gst
	}
	if h.session != nil && scope != "user" {
		if name := strings.TrimSpace(payload.SessionName); name != "" {
			h.session.State.Name = name
			h.session.State.NameManual = true
		}
	}
	st.TemplateID = strings.TrimSpace(payload.TemplateID)
	st.Preset = strings.TrimSpace(payload.Preset)
	st.Presentation = strings.TrimSpace(payload.Presentation)
	st.TurnMetricsPreset = strings.TrimSpace(payload.TurnMetricsPreset)
	st.ToolLabelsLocale = taijicfg.NormalizeUILocale(payload.UILocale)
	st.SystemPromptExtra = payload.SystemPromptExtra

	if id := strings.TrimSpace(payload.Provider); id != "" {
		st.Provider = id
		if scope == "user" {
			h.cfg.DefaultProvider = id
		} else if h.session != nil {
			h.session.State.Provider = id
		}
	}
	providerID := strings.TrimSpace(payload.Provider)
	if providerID == "" && scope != "user" && h.session != nil {
		providerID = h.session.ResolveProviderID(h.cfg)
	}
	if providerID == "" {
		providerID = strings.TrimSpace(h.cfg.DefaultProvider)
	}
	if scope == "user" {
		// Standard Settings stores the chosen global default model verbatim (never cleared by old default).
		trimmed := strings.TrimSpace(payload.Model)
		if trimmed != "" {
			canon := modelref.Expand(trimmed, modelref.Candidates(h.cfg, providerID))
			if canon == "" {
				canon = trimmed
			}
			st.Model = modelref.Display(canon)
		} else {
			st.Model = ""
		}
	} else {
		applySessionModelOverride(h.cfg, providerID, payload.Model, payload.ModelDefault, &st)
	}

	if payload.TemperatureSet {
		v := payload.Temperature
		st.Temperature = &v
	} else {
		st.Temperature = nil
	}
	if payload.MaxTokensSet {
		v := payload.MaxTokens
		st.MaxTokens = &v
	} else {
		st.MaxTokens = nil
	}
	if payload.MaxSteps > 0 {
		v := payload.MaxSteps
		st.MaxSteps = &v
		if scope == "user" {
			h.cfg.Agent.MaxSteps = v
		}
	}
	if mode := strings.TrimSpace(payload.ChainOfThought); mode != "" {
		st.ChainOfThought = mode
		if scope == "user" {
			h.cfg.Agent.ChainOfThought = taijicfg.ChainOfThoughtMode(mode)
		}
	}
	if payload.ThoughtMaxChars > 0 {
		v := payload.ThoughtMaxChars
		st.ThoughtMaxChars = &v
	}
	if payload.ContextWindowSet {
		v := payload.ContextWindow
		st.ContextWindow = &v
	} else {
		st.ContextWindow = nil
	}

	st.SkillsAllow = normalizeList(payload.SkillsAllow)
	st.SkillsDeny = normalizeList(payload.SkillsDeny)
	st.PacksAllow = normalizeList(payload.PacksAllow)
	st.MCPServers = normalizeList(payload.MCPEnabled)
	st.MCPToolsDeny = normalizeMCPToolsDeny(payload.MCPToolsDeny)
	st.BuiltinToolsAllow = normalizeList(payload.BuiltinToolsAllow)
	st.BuiltinToolsDeny = normalizeList(payload.BuiltinToolsDeny)
	st.StreamPacing = strings.TrimSpace(payload.StreamPacing)
	st.CouncilEnabled = payload.CouncilEnabled
	st.CouncilActors = normalizeList(payload.CouncilActors)

	dec := payload.DecisionsEnabled
	st.DecisionsEnabled = &dec
	mem := payload.MemoryEnabled
	st.MemoryEnabled = &mem

	modelDefault := ""
	if pc, ok := h.cfg.Providers[providerID]; ok {
		modelDefault = modelref.Display(strings.TrimSpace(pc.Model))
	}
	stripUnsupportedModelSettings(h, providerID, payload.Model, modelDefault, &st)

	applyAppearancePrefs(h.cfg, payload)
	applySTTSettings(h.cfg, payload)
	applyTTSSettings(h.cfg, payload)
	applyCallSettings(h.cfg, payload)
	if err := applyPermissionSettings(h, payload); err != nil {
		return err
	}
	syncBuiltinDenyFromPermissions(&st, h.cfg.Permissions)
	if err := h.cfg.Save(); err != nil {
		return err
	}
	if scope == "user" {
		// Global Settings update GlobalChat only; existing sessions keep their own model/provider.
		return saveGlobalChatSettings(st)
	}
	if h.session == nil {
		return nil
	}
	h.session.State.Settings = st
	return h.session.Save()
}

func applyPermissionSettings(h *runtimeHandle, payload settingsPayload) error {
	if h == nil || h.cfg == nil {
		return nil
	}
	if payload.PermActions == nil && payload.PermResources == nil && payload.PermEffects == nil {
		return nil
	}
	n := len(payload.PermActions)
	if len(payload.PermResources) < n {
		n = len(payload.PermResources)
	}
	if len(payload.PermEffects) < n {
		n = len(payload.PermEffects)
	}
	rules := make([]taijicfg.PermissionRule, 0, n)
	for i := 0; i < n; i++ {
		action := strings.TrimSpace(payload.PermActions[i])
		resource := strings.TrimSpace(payload.PermResources[i])
		effect := strings.ToLower(strings.TrimSpace(payload.PermEffects[i]))
		if action == "" || resource == "" {
			continue
		}
		if effect != "allow" && effect != "deny" && effect != "ask" {
			continue
		}
		rules = append(rules, taijicfg.PermissionRule{Action: action, Resource: resource, Effect: effect})
	}
	h.cfg.Permissions = rules
	if err := taijicfg.SaveGlobalPermissions(rules); err != nil {
		return err
	}
	h.rtMu.RLock()
	rt := h.rt
	h.rtMu.RUnlock()
	if rt != nil && rt.Tools != nil {
		extra := make([]permissions.Rule, 0, len(rules))
		for _, rule := range rules {
			extra = append(extra, permissions.Rule{
				Action:   rule.Action,
				Resource: rule.Resource,
				Effect:   permissions.Effect(rule.Effect),
			})
		}
		permissions.Bind(rt.Tools, extra)
	}
	return nil
}

func appendDenyRulesForHiddenTools(out *settingsPayload) {
	if out == nil {
		return
	}
	for _, name := range out.BuiltinToolsDeny {
		name = strings.TrimSpace(name)
		if name == "" || permissionStarEffect(out, name) != "" {
			continue
		}
		out.PermActions = append(out.PermActions, name)
		out.PermResources = append(out.PermResources, "*")
		out.PermEffects = append(out.PermEffects, "deny")
	}
}

func permissionStarEffect(out *settingsPayload, action string) string {
	effect := ""
	for i := range out.PermActions {
		if i >= len(out.PermResources) || i >= len(out.PermEffects) {
			break
		}
		if strings.TrimSpace(out.PermActions[i]) != action {
			continue
		}
		resource := strings.TrimSpace(out.PermResources[i])
		if resource != "" && resource != "*" {
			continue
		}
		effect = out.PermEffects[i]
	}
	return effect
}

func syncBuiltinDenyFromPermissions(st *session.Settings, rules []taijicfg.PermissionRule) {
	if st == nil {
		return
	}
	deny := map[string]struct{}{}
	var order []string
	for _, name := range st.BuiltinToolsDeny {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if _, ok := deny[name]; ok {
			continue
		}
		deny[name] = struct{}{}
		order = append(order, name)
	}
	for _, rule := range rules {
		if strings.TrimSpace(rule.Resource) != "" && strings.TrimSpace(rule.Resource) != "*" {
			continue
		}
		action := strings.TrimSpace(rule.Action)
		if action == "" || strings.ContainsAny(action, "*?[") {
			continue
		}
		if rule.Effect == "deny" {
			if _, ok := deny[action]; !ok {
				order = append(order, action)
			}
			deny[action] = struct{}{}
			continue
		}
		delete(deny, action)
	}
	next := make([]string, 0, len(order))
	for _, name := range order {
		if _, ok := deny[name]; ok {
			next = append(next, name)
		}
	}
	st.BuiltinToolsDeny = next
}

func saveGlobalChatSettings(st session.Settings) error {
	st.Avatar = ""
	st.ThemeColor = ""
	st.TemplateDisplayName = ""
	st.FewShotExamples = nil
	st.ActorState = nil
	st.AgentStates = nil
	st.AgentPolicies = nil
	st.PrimaryAgentID = ""
	st.SubAgents = nil
	st.SubAgentSeq = nil
	st.FollowUpActor = ""
	st.ChatTools = nil
	st.InteractionMode = ""
	st.ActiveGitBranch = ""
	st.AgentGoalObjective = ""
	st.AgentGoalStatus = ""
	raw, err := yaml.Marshal(st)
	if err != nil {
		return err
	}
	var chat map[string]any
	if err := yaml.Unmarshal(raw, &chat); err != nil {
		return err
	}
	return taijicfg.SaveGlobalChat(chat)
}

func loadGlobalChatSettings() (session.Settings, bool) {
	chat, ok := taijicfg.LoadGlobalChat()
	if !ok {
		return session.Settings{}, false
	}
	raw, err := yaml.Marshal(chat)
	if err != nil {
		return session.Settings{}, false
	}
	var st session.Settings
	if err := yaml.Unmarshal(raw, &st); err != nil {
		return session.Settings{}, false
	}
	return st, true
}

func applyGlobalChatSettings(cfg *taijicfg.Config, sess *session.Session) {
	if sess == nil {
		return
	}
	// Never overwrite an existing session that already has messages or its own saved model/provider.
	if len(sess.State.Messages) > 0 ||
		strings.TrimSpace(sess.State.Settings.Model) != "" ||
		strings.TrimSpace(sess.State.Settings.Provider) != "" {
		return
	}
	st, ok := loadGlobalChatSettings()
	if !ok {
		if cfg != nil && strings.TrimSpace(cfg.Project.Provider) != "" {
			sess.State.Provider = strings.TrimSpace(cfg.Project.Provider)
		}
		return
	}
	prev := sess.State.Settings
	st.Avatar = prev.Avatar
	st.ThemeColor = prev.ThemeColor
	st.TemplateDisplayName = prev.TemplateDisplayName
	st.FewShotExamples = prev.FewShotExamples
	st.ActorState = prev.ActorState
	st.AgentStates = prev.AgentStates
	st.AgentPolicies = prev.AgentPolicies
	st.PrimaryAgentID = prev.PrimaryAgentID
	st.SubAgents = prev.SubAgents
	st.SubAgentSeq = prev.SubAgentSeq
	st.FollowUpActor = prev.FollowUpActor
	st.ChatTools = prev.ChatTools
	st.InteractionMode = prev.InteractionMode
	st.ActiveGitBranch = prev.ActiveGitBranch
	st.AgentGoalObjective = prev.AgentGoalObjective
	st.AgentGoalStatus = prev.AgentGoalStatus
	sess.State.Settings = st
	hasProjectProvider := cfg != nil && strings.TrimSpace(cfg.Project.Provider) != ""
	hasProjectModel := cfg != nil && strings.TrimSpace(cfg.Project.Model) != ""
	if cfg != nil {
		po := cfg.Project
		if hasProjectProvider {
			sess.State.Settings.Provider = ""
			sess.State.Provider = strings.TrimSpace(po.Provider)
			// Avoid leaking the global provider's model onto the project's overridden provider.
			sess.State.Settings.Model = ""
		} else if id := strings.TrimSpace(st.Provider); id != "" {
			sess.State.Provider = id
		}
		if hasProjectModel {
			sess.State.Settings.Model = ""
		}
		if po.Temperature != nil {
			sess.State.Settings.Temperature = nil
		}
		if po.MaxTokens != nil {
			sess.State.Settings.MaxTokens = nil
		}
		if po.ContextWindow != nil {
			sess.State.Settings.ContextWindow = nil
		}
		if po.MaxSteps != nil && *po.MaxSteps > 0 {
			sess.State.Settings.MaxSteps = nil
		}
		if strings.TrimSpace(po.ChainOfThought) != "" {
			sess.State.Settings.ChainOfThought = ""
		}
		if po.DecisionsEnabled != nil {
			sess.State.Settings.DecisionsEnabled = nil
		}
		if po.MemoryEnabled != nil {
			sess.State.Settings.MemoryEnabled = nil
		}
		if po.CouncilEnabled != nil {
			sess.State.Settings.CouncilEnabled = *po.CouncilEnabled
		}
		if len(po.CouncilActors) > 0 {
			sess.State.Settings.CouncilActors = append([]string(nil), po.CouncilActors...)
		}
		if len(po.MCPPolicy) > 0 {
			sess.State.Settings.MCPServers = nil
		}
		if len(po.SkillsPolicy) > 0 {
			sess.State.Settings.SkillsAllow = nil
			sess.State.Settings.SkillsDeny = nil
		}
	} else if id := strings.TrimSpace(st.Provider); id != "" {
		sess.State.Provider = id
	}
}

// syncProviderModelFromSessionSettings persists the chosen model on the provider entry so
// restarts and new sessions pick it up even when the session override is empty.
func syncProviderModelFromSessionSettings(cfg *taijicfg.Config, providerID string, st *session.Settings) {
	if cfg == nil || st == nil || cfg.Providers == nil {
		return
	}
	providerID = strings.TrimSpace(providerID)
	display := strings.TrimSpace(st.Model)
	if providerID == "" || display == "" {
		return
	}
	pc, ok := cfg.Providers[providerID]
	if !ok {
		return
	}
	canon := modelref.Expand(display, modelref.Candidates(cfg, providerID))
	if canon == "" {
		canon = display
	}
	pc.Model = canon
	pc.Pinned = true
	cfg.Providers[providerID] = pc
}

// setActiveSessionModel pins model on the active provider and session without rewriting other settings.
func setActiveSessionModel(h *runtimeHandle, model string) error {
	if h == nil || h.cfg == nil || h.session == nil {
		return fmt.Errorf("runtime not ready")
	}
	model = strings.TrimSpace(model)
	if model == "" {
		return fmt.Errorf("empty model")
	}
	providerID := activeProviderID(h)
	if providerID == "" {
		return fmt.Errorf("no provider")
	}
	if _, ok := h.cfg.Providers[providerID]; !ok {
		return fmt.Errorf("unknown provider")
	}
	candidates := modelref.Candidates(h.cfg, providerID)
	display := modelref.Display(modelref.Expand(model, candidates))
	if display == "" {
		display = modelref.Display(model)
	}
	if display == "" {
		return fmt.Errorf("unknown model")
	}
	previous := strings.TrimSpace(h.session.State.Settings.Model)
	st := h.session.State.Settings
	st.Model = display
	h.session.State.Settings = st
	if previous != display {
		h.setThinkingLevel("")
	}
	modelDefault := ""
	if pc, ok := h.cfg.Providers[providerID]; ok {
		modelDefault = modelref.Display(strings.TrimSpace(pc.Model))
	}
	stripUnsupportedModelSettings(h, providerID, display, modelDefault, &h.session.State.Settings)
	// Session model selection is strictly session-specific: never mutate global defaults or other chats.
	return h.session.Save()
}

func persistActiveModelGlobally(providerID, model string) error {
	chat, ok := taijicfg.LoadGlobalChat()
	if !ok || chat == nil {
		chat = map[string]any{}
	}
	model = strings.TrimSpace(model)
	if model == "" {
		delete(chat, "model")
	} else {
		chat["model"] = model
	}
	providerID = strings.TrimSpace(providerID)
	if providerID != "" {
		chat["provider"] = providerID
	}
	return taijicfg.SaveGlobalChat(chat)
}

func applySessionModelOverride(cfg *taijicfg.Config, providerID, model, modelDefault string, st *session.Settings) {
	if st == nil {
		return
	}
	providerID = strings.TrimSpace(providerID)
	candidates := modelref.Candidates(cfg, providerID)
	defaultDisplay := strings.TrimSpace(modelDefault)
	if defaultDisplay == "" {
		if pc, ok := cfg.Providers[providerID]; ok {
			defaultDisplay = modelref.Display(strings.TrimSpace(pc.Model))
		}
	}
	userDisplay := modelref.Display(modelref.Expand(strings.TrimSpace(model), candidates))
	if userDisplay == "" {
		userDisplay = modelref.Display(strings.TrimSpace(model))
	}
	if userDisplay == "" || userDisplay == defaultDisplay {
		st.Model = ""
		return
	}
	st.Model = userDisplay
}

func normalizeMCPToolsDeny(items []string) []string {
	seen := map[string]struct{}{}
	var out []string
	for _, raw := range items {
		server, tool, ok := session.ParseMCPToolRef(raw)
		if !ok {
			continue
		}
		ref := session.MCPToolRef(server, tool)
		key := strings.ToLower(ref)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, ref)
	}
	sort.Strings(out)
	return out
}

func normalizeList(items []string) []string {
	seen := map[string]struct{}{}
	var out []string
	for _, raw := range items {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		key := strings.ToLower(v)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}

func providerEngineLabel(cfg *taijicfg.Config, providerKey string) string {
	if cfg == nil {
		return providerKey
	}
	pc, ok := cfg.Providers[providerKey]
	if !ok {
		return humanizeProviderID(providerKey)
	}
	if name := strings.TrimSpace(pc.DisplayName); name != "" {
		if providerIsLocalEngine(cfg, providerKey) {
			return name + " (Local)"
		}
		return name
	}
	driver := strings.TrimSpace(pc.ProviderID)
	if driver == "" {
		driver = strings.TrimSpace(pc.Type)
	}
	if driver == "" {
		driver = providerKey
	}
	label := humanizeProviderID(driver)
	if providerIsLocalEngine(cfg, providerKey) {
		return label + " (Local)"
	}
	return label
}

func providerIsLocalEngine(cfg *taijicfg.Config, providerKey string) bool {
	if cfg == nil {
		return false
	}
	pc, ok := cfg.Providers[providerKey]
	if !ok {
		return strings.Contains(strings.ToLower(providerKey), "local") ||
			strings.Contains(strings.ToLower(providerKey), "ollama")
	}
	switch strings.ToLower(strings.TrimSpace(pc.WujiKind)) {
	case "driver":
		return true
	case "api", "catalog", "provider":
		return false
	}
	driver := strings.ToLower(strings.TrimSpace(pc.ProviderID))
	switch driver {
	case "llama", "vllm", "ollama", "mlx", "koboldcpp", "localai":
		return true
	}
	t := strings.ToLower(strings.TrimSpace(pc.Type))
	switch t {
	case "wuji", "ollama", "llama", "local":
		return true
	default:
		return strings.Contains(t, "ollama") || strings.Contains(t, "llama")
	}
}

func humanizeProviderID(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return "Unknown"
	}
	if strings.EqualFold(id, "openrouter") {
		return "OpenRouter"
	}
	if strings.EqualFold(id, "anthropic") {
		return "Anthropic"
	}
	if strings.EqualFold(id, "ollama") {
		return "Ollama"
	}
	runes := []rune(id)
	if len(runes) == 0 {
		return id
	}
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}

func effectiveUI(h *runtimeHandle) taijicfg.UIConfig {
	if h == nil || h.cfg == nil {
		return taijicfg.DefaultUIConfig()
	}
	if h.session != nil {
		return h.session.UISettingsForDisplay(h.cfg)
	}
	return h.cfg.UI
}
