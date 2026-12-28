package session

import (
	"sort"
	"strings"

	taijicfg "github.com/coditary/taiji/internal/config"
)

// FormatActorState renders actor state for the TUI sidebar.
func FormatActorState(state map[string]string) string {
	if len(state) == 0 {
		return ""
	}
	keys := make([]string, 0, len(state))
	for k := range state {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		parts = append(parts, k+": "+strings.TrimSpace(state[k]))
	}
	return strings.Join(parts, " · ")
}

// AgentStatePolicy is the state contract of one agent file.
// Keys come from state_schema. Dynamic allows keys beyond that list.
type AgentStatePolicy struct {
	Keys    []string `json:"keys,omitempty" yaml:"keys,omitempty"`
	Dynamic bool     `json:"dynamic,omitempty" yaml:"dynamic,omitempty"`
}

// Settings holds per-chat overrides (only non-zero / non-empty fields apply).
type Settings struct {
	Provider          string   `json:"provider,omitempty" yaml:"provider,omitempty"`
	Model             string   `json:"model,omitempty" yaml:"model,omitempty"`
	ReasoningEffort   string   `json:"reasoning_effort,omitempty" yaml:"reasoning_effort,omitempty"`
	ModelProfile      string   `json:"model_profile,omitempty" yaml:"model_profile,omitempty"`
	Temperature       *float64 `json:"temperature,omitempty" yaml:"temperature,omitempty"`
	MaxTokens         *int     `json:"max_tokens,omitempty" yaml:"max_tokens,omitempty"`
	MaxSteps          *int     `json:"max_steps,omitempty" yaml:"max_steps,omitempty"`
	ChainOfThought    string   `json:"chain_of_thought,omitempty" yaml:"chain_of_thought,omitempty"`
	ThoughtMaxChars   *int     `json:"thought_max_chars,omitempty" yaml:"thought_max_chars,omitempty"`
	SystemPromptExtra string   `json:"system_prompt_extra,omitempty" yaml:"system_prompt_extra,omitempty"`
	SkillsAllow       []string `json:"skills_allow,omitempty" yaml:"skills_allow,omitempty"`
	SkillsDeny        []string `json:"skills_deny,omitempty" yaml:"skills_deny,omitempty"`
	SkillsPinned      []string `json:"skills_pinned,omitempty" yaml:"skills_pinned,omitempty"`
	PacksAllow        []string `json:"packs_allow,omitempty" yaml:"packs_allow,omitempty"`
	DefaultPacks      []string `json:"default_packs,omitempty" yaml:"default_packs,omitempty"`
	MCPServers        []string `json:"mcp_servers,omitempty" yaml:"mcp_servers,omitempty"`
	MCPToolsDeny      []string `json:"mcp_tools_deny,omitempty" yaml:"mcp_tools_deny,omitempty"`
	Presentation      string   `json:"presentation,omitempty" yaml:"presentation,omitempty"`
	TurnMetricsPreset string   `json:"turn_metrics_preset,omitempty" yaml:"turn_metrics_preset,omitempty"`
	ToolLabelsLocale  string   `json:"tool_labels_locale,omitempty" yaml:"tool_labels_locale,omitempty"`
	TemplateID        string   `json:"template_id,omitempty" yaml:"template_id,omitempty"`
	Preset            string   `json:"preset,omitempty" yaml:"preset,omitempty"`
	DecisionsEnabled      *bool    `json:"decisions_enabled,omitempty" yaml:"decisions_enabled,omitempty"`
	MemoryEnabled         *bool    `json:"memory_enabled,omitempty" yaml:"memory_enabled,omitempty"`
	ContextWindow         *int     `json:"context_window,omitempty" yaml:"context_window,omitempty"`
	AutoCompactContextPct *int     `json:"auto_compact_context_pct,omitempty" yaml:"auto_compact_context_pct,omitempty"`

	Avatar              string                       `json:"avatar,omitempty" yaml:"avatar,omitempty"`
	ThemeColor          string                       `json:"theme_color,omitempty" yaml:"theme_color,omitempty"`
	TemplateDisplayName string                       `json:"template_display_name,omitempty" yaml:"template_display_name,omitempty"`
	BuiltinToolsAllow   []string                     `json:"builtin_tools_allow,omitempty" yaml:"builtin_tools_allow,omitempty"`
	BuiltinToolsDeny    []string                     `json:"builtin_tools_deny,omitempty" yaml:"builtin_tools_deny,omitempty"`
	FewShotExamples     []ExampleTurn                `json:"few_shot_examples,omitempty" yaml:"few_shot_examples,omitempty"`
	ActorState          map[string]string            `json:"actor_state,omitempty" yaml:"actor_state,omitempty"`
	PrimaryAgentID      string                       `json:"primary_agent_id,omitempty" yaml:"primary_agent_id,omitempty"`
	AgentStates         map[string]map[string]string `json:"agent_states,omitempty" yaml:"agent_states,omitempty"`
	AgentPolicies       map[string]AgentStatePolicy  `json:"agent_state_policies,omitempty" yaml:"agent_state_policies,omitempty"`
	SubAgents           []SubAgent                   `json:"subagents,omitempty" yaml:"subagents,omitempty"`
	SubAgentSeq         map[string]int               `json:"subagent_seq,omitempty" yaml:"subagent_seq,omitempty"`
	StreamPacing        string                       `json:"stream_pacing,omitempty" yaml:"stream_pacing,omitempty"`
	CouncilEnabled      bool                         `json:"council_enabled,omitempty" yaml:"council_enabled,omitempty"`
	CouncilActors       []string                     `json:"council_actors,omitempty" yaml:"council_actors,omitempty"`
	FollowUpActor       string                       `json:"follow_up_actor,omitempty" yaml:"follow_up_actor,omitempty"`
	ChatTools           []ChatTool                   `json:"chat_tools,omitempty" yaml:"chat_tools,omitempty"`

	InteractionMode    string `json:"interaction_mode,omitempty" yaml:"interaction_mode,omitempty"` // agent | plan
	ActiveGitBranch    string `json:"active_git_branch,omitempty" yaml:"active_git_branch,omitempty"`
	AgentGoalObjective string `json:"agent_goal_objective,omitempty" yaml:"agent_goal_objective,omitempty"`
	AgentGoalStatus    string `json:"agent_goal_status,omitempty" yaml:"agent_goal_status,omitempty"` // active | complete | cancelled
}

// AgentRuntime holds resolved agent parameters for a single run.
type AgentRuntime struct {
	MaxSteps          int
	ChainOfThought    taijicfg.ChainOfThoughtMode
	ThoughtMaxChars   int
	SystemPromptExtra string
	Model             string
	ModelProfile      string
	MaxTokens         int
	Temperature       float64
	SkillsAllow       []string
	SkillsDeny        []string
	SkillsPinned      []string
	PacksAllow        []string
	MCPServers        []string
	MCPToolsDeny      []string
	BuiltinToolsAllow []string
	BuiltinToolsDeny  []string
	ChatToolNames     []string
	DecisionsEnabled         bool
	MemoryEnabled            bool
	CouncilEnabled           *bool
	CouncilActors            []string
	ProjectMCPPolicy         map[string]bool
	ProjectSkillsPolicy      map[string]string
	ProjectBuiltinToolPolicy map[string]string
	InteractionMode          string
}

// ResolveProviderID returns the provider id for this session.
func (s *Session) ResolveProviderID(cfg *taijicfg.Config) string {
	if s == nil {
		return ""
	}
	if id := strings.TrimSpace(s.State.Settings.Provider); id != "" {
		return id
	}
	if id := strings.TrimSpace(s.State.Provider); id != "" {
		return id
	}
	if cfg != nil {
		if id := strings.TrimSpace(cfg.Project.Provider); id != "" {
			return id
		}
		return strings.TrimSpace(cfg.DefaultProvider)
	}
	return ""
}

// AgentRuntimeForRun merges project config with session overrides.
func (s *Session) AgentRuntimeForRun(cfg *taijicfg.Config) AgentRuntime {
	out := AgentRuntime{
		MaxSteps:         25,
		ChainOfThought:   taijicfg.ChainOfThoughtOff,
		DecisionsEnabled: true,
		MemoryEnabled:    true,
	}
	if cfg != nil {
		out.ChainOfThought = cfg.Agent.ChainOfThought.OrDefault()
		out.ModelProfile = strings.TrimSpace(cfg.Agent.ModelProfile)
		if cfg.Agent.MaxSteps > 0 {
			out.MaxSteps = cfg.Agent.MaxSteps
		}
		if cfg.Agent.ThoughtMaxChars > 0 {
			out.ThoughtMaxChars = cfg.Agent.ThoughtMaxChars
		}
		dec := cfg.ResolvedDecision()
		out.DecisionsEnabled = dec.EnabledOrDefault()
		mem := cfg.ResolvedMemory()
		out.MemoryEnabled = mem.EnabledOrDefault()

		// Project-level explicit overrides sit between global defaults and chat overrides.
		po := cfg.Project
		if m := strings.TrimSpace(po.Model); m != "" {
			out.Model = m
		}
		if po.Temperature != nil && *po.Temperature >= 0 {
			out.Temperature = *po.Temperature
		}
		if po.MaxTokens != nil && *po.MaxTokens > 0 {
			out.MaxTokens = *po.MaxTokens
		}
		if po.MaxSteps != nil && *po.MaxSteps > 0 {
			out.MaxSteps = *po.MaxSteps
		}
		if mode := strings.TrimSpace(po.ChainOfThought); mode != "" {
			out.ChainOfThought = taijicfg.ChainOfThoughtMode(mode).OrDefault()
		}
		if po.DecisionsEnabled != nil {
			out.DecisionsEnabled = *po.DecisionsEnabled
		}
		if po.MemoryEnabled != nil {
			out.MemoryEnabled = *po.MemoryEnabled
		}
		if po.CouncilEnabled != nil {
			v := *po.CouncilEnabled
			out.CouncilEnabled = &v
		}
		if len(po.CouncilActors) > 0 {
			out.CouncilActors = append([]string(nil), po.CouncilActors...)
		}
		if len(po.MCPPolicy) > 0 {
			out.ProjectMCPPolicy = make(map[string]bool, len(po.MCPPolicy))
			for k, v := range po.MCPPolicy {
				out.ProjectMCPPolicy[strings.ToLower(strings.TrimSpace(k))] = v
			}
		}
		if len(po.SkillsPolicy) > 0 {
			out.ProjectSkillsPolicy = make(map[string]string, len(po.SkillsPolicy))
			for k, v := range po.SkillsPolicy {
				out.ProjectSkillsPolicy[strings.ToLower(strings.TrimSpace(k))] = strings.ToLower(strings.TrimSpace(v))
			}
		}
		if len(po.BuiltinToolPolicy) > 0 {
			out.ProjectBuiltinToolPolicy = make(map[string]string, len(po.BuiltinToolPolicy))
			for k, v := range po.BuiltinToolPolicy {
				out.ProjectBuiltinToolPolicy[strings.ToLower(strings.TrimSpace(k))] = strings.ToLower(strings.TrimSpace(v))
			}
		}
	}
	if s == nil {
		return out
	}
	st := s.State.Settings
	if st.MaxSteps != nil && *st.MaxSteps > 0 {
		out.MaxSteps = *st.MaxSteps
	}
	if mode := strings.TrimSpace(st.ChainOfThought); mode != "" {
		out.ChainOfThought = taijicfg.ChainOfThoughtMode(mode).OrDefault()
	}
	if st.ThoughtMaxChars != nil && *st.ThoughtMaxChars > 0 {
		out.ThoughtMaxChars = *st.ThoughtMaxChars
	}
	out.SystemPromptExtra = strings.TrimSpace(st.SystemPromptExtra)
	if m := strings.TrimSpace(st.Model); m != "" {
		out.Model = m
	}
	if mp := strings.TrimSpace(st.ModelProfile); mp != "" {
		out.ModelProfile = mp
	}
	if st.MaxTokens != nil && *st.MaxTokens > 0 {
		out.MaxTokens = *st.MaxTokens
	}
	if st.Temperature != nil && *st.Temperature >= 0 {
		out.Temperature = *st.Temperature
	}
	if len(st.SkillsAllow) > 0 {
		out.SkillsAllow = append([]string(nil), st.SkillsAllow...)
	}
	if len(st.SkillsDeny) > 0 {
		out.SkillsDeny = append([]string(nil), st.SkillsDeny...)
	}
	if len(st.SkillsPinned) > 0 {
		out.SkillsPinned = append([]string(nil), st.SkillsPinned...)
	}
	if len(st.PacksAllow) > 0 {
		out.PacksAllow = append([]string(nil), st.PacksAllow...)
	}
	if len(st.MCPServers) > 0 {
		out.MCPServers = append([]string(nil), st.MCPServers...)
	}
	if len(st.MCPToolsDeny) > 0 {
		out.MCPToolsDeny = append([]string(nil), st.MCPToolsDeny...)
	}
	if len(st.BuiltinToolsAllow) > 0 {
		out.BuiltinToolsAllow = append([]string(nil), st.BuiltinToolsAllow...)
	}
	if len(st.BuiltinToolsDeny) > 0 {
		out.BuiltinToolsDeny = append([]string(nil), st.BuiltinToolsDeny...)
	}
	if len(st.ChatTools) > 0 {
		out.ChatToolNames = s.ChatToolNames()
	}
	if st.DecisionsEnabled != nil {
		out.DecisionsEnabled = *st.DecisionsEnabled
	}
	if st.MemoryEnabled != nil {
		out.MemoryEnabled = *st.MemoryEnabled
	}
	out.InteractionMode = strings.TrimSpace(st.InteractionMode)
	if s.GraphActive() {
		for _, name := range GraphBuiltinToolNames() {
			found := false
			for _, allow := range out.BuiltinToolsAllow {
				if strings.EqualFold(strings.TrimSpace(allow), name) {
					found = true
					break
				}
			}
			if !found {
				out.BuiltinToolsAllow = append(out.BuiltinToolsAllow, name)
			}
		}
	}
	return out
}

// UISettingsForDisplay merges UI-related session overrides onto project config.
func (s *Session) UISettingsForDisplay(cfg *taijicfg.Config) taijicfg.UIConfig {
	if cfg == nil {
		return taijicfg.DefaultUIConfig()
	}
	out := cfg.UI
	if s == nil {
		return out
	}
	st := s.State.Settings
	if preset := strings.TrimSpace(st.TurnMetricsPreset); preset != "" {
		out.TurnMetrics.Preset = preset
		out.TurnMetrics.Fields = nil
	}
	if loc := out.LocaleOrDefault(); loc != "" {
		out.ToolLabels.Locale = loc
	}
	return out
}

// PresentationMode returns the chat layout preset for the TUI.
func (s *Session) PresentationMode() string {
	if s == nil {
		return "markdown"
	}
	mode := strings.TrimSpace(s.State.Settings.Presentation)
	if mode == "" {
		mode = strings.TrimSpace(s.State.Settings.Preset)
	}
	if mode == "" {
		return "markdown"
	}
	return mode
}

// IsSkillPinned reports whether name is pinned for this session.
func (s *Session) IsSkillPinned(name string) bool {
	if s == nil {
		return false
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	for _, p := range s.State.Settings.SkillsPinned {
		if strings.EqualFold(strings.TrimSpace(p), name) {
			return true
		}
	}
	return false
}

// IsSkillDisabled reports whether name is disabled for this session.
func (s *Session) IsSkillDisabled(name string) bool {
	if s == nil {
		return false
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	for _, d := range s.State.Settings.SkillsDeny {
		if strings.EqualFold(strings.TrimSpace(d), name) {
			return true
		}
	}
	return false
}

// SetSkillPinned pins or unpins name for this session only. Returns true if changed.
func (s *Session) SetSkillPinned(name string, pinned bool) bool {
	if s == nil {
		return false
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	next, changed := toggleSkillName(s.State.Settings.SkillsPinned, name, pinned)
	if changed {
		s.State.Settings.SkillsPinned = next
	}
	return changed
}

// SetSkillDisabled disables or re-enables name for this session only. Returns true if changed.
func (s *Session) SetSkillDisabled(name string, disabled bool) bool {
	if s == nil {
		return false
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	next, changed := toggleSkillName(s.State.Settings.SkillsDeny, name, disabled)
	if changed {
		s.State.Settings.SkillsDeny = next
	}
	return changed
}

func toggleSkillName(list []string, name string, add bool) ([]string, bool) {
	idx := -1
	for i, item := range list {
		if strings.EqualFold(strings.TrimSpace(item), name) {
			idx = i
			break
		}
	}
	if add {
		if idx >= 0 {
			return list, false
		}
		out := append([]string(nil), list...)
		out = append(out, name)
		sort.Strings(out)
		return out, true
	}
	if idx < 0 {
		return list, false
	}
	out := make([]string, 0, len(list)-1)
	for i, item := range list {
		if i != idx {
			out = append(out, item)
		}
	}
	return out, true
}

// SkillAllowed reports whether a skill name may be used in this session.
func (rt AgentRuntime) SkillAllowed(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	for _, deny := range rt.SkillsDeny {
		if strings.EqualFold(strings.TrimSpace(deny), name) {
			return false
		}
	}
	if len(rt.SkillsAllow) > 0 {
		for _, allow := range rt.SkillsAllow {
			if strings.EqualFold(strings.TrimSpace(allow), name) {
				return true
			}
		}
		return false
	}
	if pol, ok := rt.ProjectSkillsPolicy[strings.ToLower(name)]; ok {
		return pol != "off"
	}
	return true
}

// BuiltinToolAllowed reports whether a built-in tool may be exposed or executed.
func (rt AgentRuntime) BuiltinToolAllowed(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	for _, allow := range rt.ChatToolNames {
		if strings.EqualFold(strings.TrimSpace(allow), name) {
			return true
		}
	}
	for _, deny := range rt.BuiltinToolsDeny {
		if strings.EqualFold(strings.TrimSpace(deny), name) {
			return false
		}
	}
	if strings.EqualFold(name, "delegate_task") {
		return true
	}
	if pol, ok := rt.ProjectBuiltinToolPolicy[strings.ToLower(name)]; ok && pol == "deny" {
		return false
	}
	if len(rt.BuiltinToolsAllow) == 0 {
		return true
	}
	for _, allow := range rt.BuiltinToolsAllow {
		if strings.EqualFold(strings.TrimSpace(allow), name) {
			return true
		}
	}
	return false
}

// MCPToolRef builds a stable session deny-list key for a server tool.
func MCPToolRef(server, tool string) string {
	return strings.TrimSpace(server) + ":" + strings.TrimSpace(tool)
}

// ParseMCPToolRef splits a server:tool deny-list entry.
func ParseMCPToolRef(ref string) (server, tool string, ok bool) {
	parts := strings.SplitN(strings.TrimSpace(ref), ":", 2)
	if len(parts) != 2 {
		return "", "", false
	}
	server = strings.TrimSpace(parts[0])
	tool = strings.TrimSpace(parts[1])
	if server == "" || tool == "" {
		return "", "", false
	}
	return server, tool, true
}

// MCPToolAllowed reports whether an MCP tool may run (server enabled and not denied).
func (rt AgentRuntime) MCPToolAllowed(server, tool string) bool {
	if !rt.MCPServerAllowed(server) {
		return false
	}
	tool = strings.TrimSpace(tool)
	if tool == "" {
		return false
	}
	server = strings.TrimSpace(server)
	for _, deny := range rt.MCPToolsDeny {
		ds, dt, ok := ParseMCPToolRef(deny)
		if !ok {
			continue
		}
		if strings.EqualFold(ds, server) && dt == tool {
			return false
		}
	}
	return true
}

// MCPServerAllowed reports whether an MCP server is enabled for this session.
func (rt AgentRuntime) MCPServerAllowed(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	if len(rt.MCPServers) > 0 {
		for _, allow := range rt.MCPServers {
			if strings.EqualFold(strings.TrimSpace(allow), name) {
				return true
			}
		}
		return false
	}
	if allowed, ok := rt.ProjectMCPPolicy[strings.ToLower(name)]; ok {
		return allowed
	}
	return true
}
