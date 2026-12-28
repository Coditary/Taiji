package web

import (
	"sort"
	"strings"

	"github.com/coditary/taiji/internal/agent"
	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/decisions"
	"github.com/coditary/taiji/internal/events"
	"github.com/coditary/taiji/internal/modelref"
	"github.com/coditary/taiji/internal/runtime"
	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/skills"
	"github.com/coditary/taiji/internal/tools"
	"github.com/coditary/taiji/internal/tools/builtin"
)

// NamedItem is a name + description pair for catalogs.
type NamedItem struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// AgentEntry is one agent row in the context panel.
type AgentEntry struct {
	ID         string `json:"id"`
	Persona    string `json:"persona,omitempty"`
	ParentID   string `json:"parent_id,omitempty"`
	Persistent bool   `json:"persistent,omitempty"`
	Status     string `json:"status,omitempty"`
}

// MCPServerEntry is one MCP server row.
type MCPServerEntry struct {
	Name      string `json:"name"`
	Connected bool   `json:"connected"`
}

// ToolCallEntry summarizes how often a tool was called in the current session.
type ToolCallEntry struct {
	Name       string `json:"name"`
	Count      int    `json:"count"`
	Permission string `json:"permission,omitempty"`
}

// CapabilitiesMeta summarizes right-sidebar capability counts and policy badges.
type CapabilitiesMeta struct {
	ToolsPolicy     string `json:"tools_policy,omitempty"`
	MCPPolicy       string `json:"mcp_policy,omitempty"`
	MCPToolCount    int    `json:"mcp_tool_count,omitempty"`
	SkillsPolicy    string `json:"skills_policy,omitempty"`
	DecisionsPolicy string `json:"decisions_policy,omitempty"`
}

// ContextPanelSnapshot is the right-sidebar aggregate payload.
type ContextPanelSnapshot struct {
	ContextTokens     int                          `json:"context_tokens"`
	ContextWindow     int                          `json:"context_window"`
	ContextUsedPct    float64                      `json:"context_used_pct"`
	InputTokens       int                          `json:"input_tokens"`
	OutputTokens      int                          `json:"output_tokens"`
	EstimatedCostUSD  float64                      `json:"estimated_cost_usd"`
	TokensPerSec      float64                      `json:"tokens_per_sec"`
	IsLocalProvider   bool                         `json:"is_local_provider"`
	ModelLabel        string                       `json:"model_label"`
	ProviderLabel     string                       `json:"provider_label"`
	ThinkingMode      string                       `json:"thinking_mode"`
	ActiveSkills      []string                     `json:"active_skills"`
	AvailableSkills   []NamedItem                  `json:"available_skills"`
	Decisions         []NamedItem                  `json:"decisions"`
	LSP               []NamedItem                  `json:"lsp"`
	Agents            []AgentEntry                 `json:"agents"`
	AgentStates       map[string]string            `json:"agent_states"`
	AgentStateEntries map[string]map[string]string `json:"agent_state_entries"`
	MCPServers        []MCPServerEntry             `json:"mcp_servers"`
	ToolCalls         []ToolCallEntry              `json:"tool_calls"`
	ContextBreakdown  []session.ContextUsageItem   `json:"context_breakdown"`
	Capabilities      CapabilitiesMeta             `json:"capabilities"`
	Todos             []builtin.TodoItem           `json:"todos"`
	HUDLine           string                       `json:"hud_line"`
	Graph             *session.GraphView           `json:"graph,omitempty"`
	InteractionMode   string                       `json:"interaction_mode,omitempty"`
	PlanReady         bool                         `json:"plan_ready,omitempty"`
}

func emptyContextPanel() ContextPanelSnapshot {
	return ContextPanelSnapshot{
		ActiveSkills:      []string{},
		AvailableSkills:   []NamedItem{},
		Decisions:         []NamedItem{},
		LSP:               []NamedItem{},
		Agents:            []AgentEntry{},
		AgentStates:       map[string]string{},
		AgentStateEntries: map[string]map[string]string{},
		MCPServers:        []MCPServerEntry{},
		ToolCalls:         []ToolCallEntry{},
		ContextBreakdown:  []session.ContextUsageItem{},
		Capabilities:      CapabilitiesMeta{ToolsPolicy: "ASK", MCPPolicy: "ASK", SkillsPolicy: "AUTO", DecisionsPolicy: "ASK"},
		Todos:             []builtin.TodoItem{},
	}
}

// BuildContextPanelSnapshot assembles the context panel for a session.
func BuildContextPanelSnapshot(rt *runtime.Runtime, projectRoot string, sess *session.Session) ContextPanelSnapshot {
	out := emptyContextPanel()
	if sess == nil {
		return out
	}
	cfg := rt.Config
	providerID := sess.ResolveProviderID(cfg)
	snap := sess.ContextSnapshot(cfg, providerID)
	out.ContextTokens = snap.ContextTokens
	out.ContextWindow = snap.ContextWindow
	out.ContextUsedPct = snap.ContextUsedPct
	out.InputTokens = snap.InputTokens
	out.OutputTokens = snap.OutputTokens
	out.EstimatedCostUSD = snap.EstimatedCostUSD

	var evts []events.Event
	if sess.Events != nil {
		if loaded, err := events.ReadFile(sess.Events.Path()); err == nil {
			evts = loaded
		}
	}
	turns := session.TurnsWithActivity(sess.State.Messages, evts)
	if len(turns) > 0 {
		if m := turns[len(turns)-1].Metrics; m != nil {
			out.TokensPerSec = m.TokensPerSec
			if out.ContextTokens == 0 && m.ContextTokens > 0 {
				out.ContextTokens = m.ContextTokens
				if out.ContextWindow > 0 {
					out.ContextUsedPct = float64(out.ContextTokens) / float64(out.ContextWindow) * 100
				}
			}
		}
	}

	if m := strings.TrimSpace(sess.State.Settings.Model); m != "" {
		out.ModelLabel = modelref.Display(m)
	}
	if cfg != nil {
		if pc, ok := cfg.Providers[providerID]; ok {
			if out.ModelLabel == "" {
				out.ModelLabel = modelref.Display(strings.TrimSpace(pc.Model))
			}
			out.IsLocalProvider = strings.EqualFold(strings.TrimSpace(pc.Type), "local") ||
				strings.Contains(strings.ToLower(pc.Type), "llama")
		}
	}
	out.ProviderLabel = providerID
	out.ThinkingMode = strings.TrimSpace(sess.State.Settings.ChainOfThought)
	out.InteractionMode = strings.TrimSpace(sess.State.Settings.InteractionMode)
	if out.InteractionMode == "" {
		out.InteractionMode = "agent"
	}
	out.PlanReady = sess.State.Plan != nil && strings.TrimSpace(sess.State.Plan.Goal) != ""

	sk := skills.ActiveFromMessages(sess.State.Messages)
	if len(sk) > 0 {
		out.ActiveSkills = append([]string{}, sk...)
	}

	if rt != nil && rt.Skills != nil {
		if all, err := rt.Skills.LoadAll(); err == nil {
			for _, skill := range all {
				out.AvailableSkills = append(out.AvailableSkills, NamedItem{
					Name:        skill.Name,
					Description: skill.Description,
				})
			}
		}
	}
	if out.AvailableSkills == nil {
		out.AvailableSkills = []NamedItem{}
	}

	if rt != nil && rt.DecisionProfiles != nil {
		if all, err := rt.DecisionProfiles.LoadAll(); err == nil {
			for _, profile := range all {
				out.Decisions = append(out.Decisions, namedFromDecision(profile))
			}
		}
	}
	if out.Decisions == nil {
		out.Decisions = []NamedItem{}
	}

	connected := map[string]struct{}{}
	if rt != nil && rt.MCP != nil {
		for _, name := range rt.MCP.ConnectedServers() {
			connected[name] = struct{}{}
			out.MCPServers = append(out.MCPServers, MCPServerEntry{Name: name, Connected: true})
		}
	}
	_ = connected
	if out.MCPServers == nil {
		out.MCPServers = []MCPServerEntry{}
	}

	mcpToolCount := 0
	if rt != nil && rt.Tools != nil {
		for _, tool := range rt.Tools.List() {
			if _, _, ok := tools.SplitNamespaced(tool.Name()); ok || strings.HasPrefix(tool.Name(), "mcp__") {
				mcpToolCount++
			}
		}
	}
	out.ToolCalls = summarizeToolCalls(evts, rt.Tools, cfg, sess.State.Settings)
	br := agent.EstimateContextUsage(agent.RunRequest{
		Session:          sess,
		Config:           cfg,
		Tools:            rt.Tools,
		MCP:              rt.MCP,
		Skills:           rt.Skills,
		DecisionProfiles: rt.DecisionProfiles,
		RAG:              rt.RAG,
		Memory:           rt.Memory,
	}, out.ActiveSkills)
	out.ContextBreakdown = session.BreakdownItems(br, out.ContextTokens)
	out.Capabilities = CapabilitiesMeta{
		ToolsPolicy:     resolveDefaultToolPolicy(cfg),
		MCPPolicy:       "ASK",
		MCPToolCount:    mcpToolCount,
		SkillsPolicy:    "AUTO",
		DecisionsPolicy: "ASK",
	}
	out.Todos = builtin.ListTodos(sess.State.ID)
	out.HUDLine = builtin.FormatSessionHUDLine(builtin.GetSessionHUD(sess.State.ID))

	st := sess.State.Settings
	st.EnsureAgents()
	out.Agents = collectAgentEntries(st)
	out.AgentStates = buildAgentStatesMap(st)
	out.AgentStateEntries = buildAgentStateEntriesMap(st)

	gv := sess.BuildGraphView(projectRoot)
	if gv.Active {
		copy := gv
		out.Graph = &copy
	}

	return out
}

// BuildChatOnlyContextPanelSnapshot returns token/model stats for a chat-only user
// without leaking admin skills, decisions, MCP servers, agents, or graphs.
func BuildChatOnlyContextPanelSnapshot(rt *runtime.Runtime, sess *session.Session) ContextPanelSnapshot {
	out := emptyContextPanel()
	if sess == nil {
		return out
	}
	var cfg = rt.Config
	providerID := sess.ResolveProviderID(cfg)
	snap := sess.ContextSnapshot(cfg, providerID)
	out.ContextTokens = snap.ContextTokens
	out.ContextWindow = snap.ContextWindow
	out.ContextUsedPct = snap.ContextUsedPct
	out.InputTokens = snap.InputTokens
	out.OutputTokens = snap.OutputTokens
	out.EstimatedCostUSD = snap.EstimatedCostUSD

	var evts []events.Event
	if sess.Events != nil {
		if loaded, err := events.ReadFile(sess.Events.Path()); err == nil {
			evts = loaded
		}
	}
	turns := session.TurnsWithActivity(sess.State.Messages, evts)
	if len(turns) > 0 {
		if m := turns[len(turns)-1].Metrics; m != nil {
			out.TokensPerSec = m.TokensPerSec
			if out.ContextTokens == 0 && m.ContextTokens > 0 {
				out.ContextTokens = m.ContextTokens
				if out.ContextWindow > 0 {
					out.ContextUsedPct = float64(out.ContextTokens) / float64(out.ContextWindow) * 100
				}
			}
		}
	}
	if m := strings.TrimSpace(sess.State.Settings.Model); m != "" {
		out.ModelLabel = modelref.Display(m)
	}
	if cfg != nil {
		if pc, ok := cfg.Providers[providerID]; ok {
			if out.ModelLabel == "" {
				out.ModelLabel = modelref.Display(strings.TrimSpace(pc.Model))
			}
			out.IsLocalProvider = strings.EqualFold(strings.TrimSpace(pc.Type), "local") ||
				strings.Contains(strings.ToLower(pc.Type), "llama")
		}
	}
	out.ProviderLabel = providerID
	out.ThinkingMode = strings.TrimSpace(sess.State.Settings.ChainOfThought)
	out.InteractionMode = strings.TrimSpace(sess.State.Settings.InteractionMode)
	if out.InteractionMode == "" {
		out.InteractionMode = "agent"
	}
	out.PlanReady = sess.State.Plan != nil && strings.TrimSpace(sess.State.Plan.Goal) != ""
	br := agent.EstimateContextUsage(agent.RunRequest{
		Session: sess,
		Config:  cfg,
	}, nil)
	sanitized := session.ContextUsageBreakdown{
		SystemTokens:       br.SystemTokens,
		ConversationTokens: br.ConversationTokens,
		ToolOutputsTokens:  br.ToolOutputsTokens,
	}
	out.ContextBreakdown = session.BreakdownItems(sanitized, out.ContextTokens)
	return out
}

func resolveDefaultToolPolicy(cfg *taijicfg.Config) string {
	if cfg == nil {
		return "ASK"
	}
	policy := "ASK"
	for _, rule := range cfg.Permissions {
		if strings.TrimSpace(rule.Action) == "*" {
			switch strings.ToLower(strings.TrimSpace(rule.Effect)) {
			case "allow":
				policy = "ALW"
			case "deny":
				policy = "DNY"
			default:
				policy = "ASK"
			}
		}
	}
	return policy
}

func resolveToolPermissionBadge(cfg *taijicfg.Config, st session.Settings, toolName string) string {
	name := strings.TrimSpace(toolName)
	for _, deny := range st.BuiltinToolsDeny {
		if strings.TrimSpace(deny) == name {
			return "DNY"
		}
	}
	matched := ""
	if cfg != nil {
		for _, rule := range cfg.Permissions {
			action := strings.TrimSpace(rule.Action)
			if action == "*" || action == name {
				eff := strings.ToLower(strings.TrimSpace(rule.Effect))
				switch eff {
				case "allow":
					if strings.TrimSpace(rule.Resource) == "*" {
						matched = "ALW*"
					} else {
						matched = "ALW"
					}
				case "deny":
					matched = "DNY"
				case "ask":
					matched = "ASK"
				}
			}
		}
	}
	if matched != "" {
		return matched
	}
	for _, allow := range st.BuiltinToolsAllow {
		if strings.TrimSpace(allow) == name {
			return "ALW"
		}
	}
	switch name {
	case "read_file", "list_dir", "grep", "glob_search", "workspace_find", "file_outline", "git_inspect", "rag_search", "read_lints":
		return "ALW"
	case "delete_file":
		return "DNY"
	default:
		return "ASK"
	}
}

func summarizeToolCalls(evts []events.Event, reg *tools.Registry, cfg *taijicfg.Config, st session.Settings) []ToolCallEntry {
	available := tools.ListBuiltinToolNames(reg)
	availableSet := make(map[string]struct{}, len(available))
	for _, name := range available {
		availableSet[name] = struct{}{}
	}
	counts := map[string]int{}
	for _, ev := range evts {
		if ev.Type != events.TypeToolCall {
			continue
		}
		name := strings.TrimSpace(ev.ToolName)
		if name == "" || name == "turn_route" {
			continue
		}
		if len(availableSet) > 0 {
			if _, ok := availableSet[name]; !ok {
				continue
			}
		}
		counts[name]++
	}
	if len(available) == 0 && len(counts) == 0 {
		return []ToolCallEntry{}
	}
	seen := map[string]struct{}{}
	var out []ToolCallEntry
	add := func(name string) {
		if _, ok := seen[name]; ok {
			return
		}
		seen[name] = struct{}{}
		out = append(out, ToolCallEntry{
			Name:       name,
			Count:      counts[name],
			Permission: resolveToolPermissionBadge(cfg, st, name),
		})
	}
	for _, name := range available {
		add(name)
	}
	if len(available) == 0 {
		for name := range counts {
			add(name)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if (out[i].Count > 0) != (out[j].Count > 0) {
			return out[i].Count > 0
		}
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func namedFromDecision(p decisions.Profile) NamedItem {
	return NamedItem{Name: p.Name, Description: p.Description}
}

func collectAgentEntries(st session.Settings) []AgentEntry {
	seen := map[string]struct{}{}
	var out []AgentEntry
	add := func(id, persona, parentID string, persistent bool, status string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		status = strings.TrimSpace(status)
		if status == "" {
			status = "idle"
		}
		out = append(out, AgentEntry{
			ID:         id,
			Persona:    persona,
			ParentID:   strings.TrimSpace(parentID),
			Persistent: persistent,
			Status:     status,
		})
	}
	add(st.ActiveAgentID(), "", "", false, "idle")
	for _, actor := range st.CouncilActors {
		add(actor, actor, "", false, "idle")
	}
	for _, sa := range st.SubAgents {
		stLabel := strings.TrimSpace(sa.Status)
		if stLabel == "" {
			stLabel = "done"
		}
		add(sa.ID, sa.Persona, sa.ParentID, sa.Persistent, stLabel)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	if out == nil {
		return []AgentEntry{}
	}
	return out
}

func buildAgentStatesMap(st session.Settings) map[string]string {
	out := map[string]string{}
	for _, ag := range collectAgentEntries(st) {
		state := st.AgentStates[ag.ID]
		if len(state) == 0 && ag.ID == st.ActiveAgentID() {
			state = st.ActorState
		}
		out[ag.ID] = session.FormatActorState(state)
	}
	if out == nil {
		return map[string]string{}
	}
	return out
}

func buildAgentStateEntriesMap(st session.Settings) map[string]map[string]string {
	out := map[string]map[string]string{}
	for _, ag := range collectAgentEntries(st) {
		state := st.AgentStates[ag.ID]
		if len(state) == 0 && ag.ID == st.ActiveAgentID() {
			state = st.ActorState
		}
		if len(state) == 0 {
			continue
		}
		copied := make(map[string]string, len(state))
		for k, v := range state {
			copied[k] = v
		}
		out[ag.ID] = copied
	}
	return out
}
