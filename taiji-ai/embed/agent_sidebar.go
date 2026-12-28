package main

import (
	"sort"
	"strings"

	"github.com/coditary/taiji/internal/agent"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/skills"
	"github.com/coditary/taiji/internal/tools"
	"github.com/coditary/taiji/internal/tools/builtin"
	"github.com/coditary/taiji/internal/modelref"
)

type agentSidebarSnapshot struct {
	AgentID          string                     `json:"agent_id"`
	IsRoot           bool                       `json:"is_root"`
	Model            string                     `json:"model,omitempty"`
	ContextTokens    int                        `json:"context_tokens"`
	ContextWindow    int                        `json:"context_window"`
	ContextUsedPct   float64                    `json:"context_used_pct"`
	EstimatedCostUSD float64                    `json:"estimated_cost_usd"`
	Breakdown        []session.ContextUsageItem `json:"breakdown"`
	ToolsAvailable   []string                   `json:"tools_available"`
	ToolCounts       map[string]int             `json:"tool_counts"`
	MCPServers       []string                   `json:"mcp_servers"`
	SkillsActive     []string                   `json:"skills_active"`
	SkillsAvailable  []string                   `json:"skills_available"`
	SkillsPinned     []string                   `json:"skills_pinned"`
	SkillsDisabled   []string                   `json:"skills_disabled"`
	Decisions        []string                   `json:"decisions"`
	Todos            string                     `json:"todos"`
	ActorState       string                     `json:"actor_state"`
}

func countToolCallsInMessages(msgs []provider.Message) map[string]int {
	counts := map[string]int{}
	for _, m := range msgs {
		if m.Role != provider.RoleAssistant {
			continue
		}
		for _, tc := range m.ToolCalls {
			name := strings.TrimSpace(tc.Name)
			if name == "" || name == "turn_route" {
				continue
			}
			counts[name]++
		}
	}
	return counts
}

func isMCPTool(name string) bool {
	if _, _, ok := tools.SplitNamespaced(name); ok {
		return true
	}
	return strings.HasPrefix(name, "mcp__")
}

func buildAgentSidebarSnapshot(h *runtimeHandle, agentID string) agentSidebarSnapshot {
	snap := agentSidebarSnapshot{
		AgentID:         strings.TrimSpace(agentID),
		Breakdown:       []session.ContextUsageItem{},
		ToolsAvailable:  []string{},
		ToolCounts:      map[string]int{},
		MCPServers:      []string{},
		SkillsActive:    []string{},
		SkillsAvailable: []string{},
		SkillsPinned:    []string{},
		SkillsDisabled:  []string{},
		Decisions:       []string{},
	}
	if h == nil || h.session == nil {
		return snap
	}

	h.mu.Lock()
	sess := h.session
	st := sess.State.Settings
	st.EnsureAgents()
	primaryID := st.ActiveAgentID()
	sub, found := st.FindSubAgent(snap.AgentID)
	rootMessages := append([]provider.Message(nil), sess.State.Messages...)
	rootActiveSkills := append([]string(nil), h.activeSkills...)
	h.mu.Unlock()

	providerID := strings.TrimSpace(sess.State.Provider)
	if providerID == "" && h.cfg != nil {
		providerID = strings.TrimSpace(h.cfg.DefaultProvider)
	}
	window := session.ResolveContextWindow(h.cfg, providerID)
	if st.ContextWindow != nil && *st.ContextWindow > 0 {
		window = *st.ContextWindow
	}
	snap.ContextWindow = window

	rt, _ := h.getRuntime()

	// Sub-agent scoped snapshot.
	if found {
		snap.IsRoot = false
		snap.AgentID = sub.ID
		if m := strings.TrimSpace(sub.Model); m != "" {
			snap.Model = modelref.Display(m)
		} else if m := strings.TrimSpace(st.Model); m != "" {
			snap.Model = modelref.Display(m)
		}

		req := agent.RunRequest{
			Config: h.cfg,
		}
		if rt != nil {
			req.Tools = rt.Tools
		}
		br := agent.EstimateSubAgentContextUsage(req, sub)
		tokens := session.UsageBreakdownTotal(br)
		snap.ContextTokens = tokens
		if window > 0 && tokens > 0 {
			pct := float64(tokens) / float64(window) * 100
			if pct > 100 {
				pct = 100
			}
			snap.ContextUsedPct = pct
		}
		snap.Breakdown = session.BreakdownItems(br, tokens)

		// Tools & MCP servers actually available to this sub-agent.
		toolSet := map[string]bool{}
		mcpSet := map[string]bool{}
		if rt != nil && rt.Tools != nil {
			filtered := rt.Tools
			if len(sub.ToolsAllow) > 0 {
				filtered = tools.FilterRegistry(rt.Tools, sub.ToolsAllow)
			}
			for _, t := range filtered.List() {
				name := t.Name()
				if name == "delegate_task" || name == "turn_route" {
					continue
				}
				if isMCPTool(name) {
					if srv, _, ok := tools.SplitNamespaced(name); ok && srv != "" {
						mcpSet[srv] = true
					}
					continue
				}
				toolSet[name] = true
			}
		} else if len(sub.ToolsAllow) > 0 {
			for _, name := range sub.ToolsAllow {
				name = strings.TrimSpace(name)
				if name == "" || name == "delegate_task" || name == "turn_route" {
					continue
				}
				if isMCPTool(name) {
					if srv, _, ok := tools.SplitNamespaced(name); ok && srv != "" {
						mcpSet[srv] = true
					}
					continue
				}
				toolSet[name] = true
			}
		}
		for name := range toolSet {
			snap.ToolsAvailable = append(snap.ToolsAvailable, name)
		}
		sort.Strings(snap.ToolsAvailable)
		for srv := range mcpSet {
			snap.MCPServers = append(snap.MCPServers, srv)
		}
		sort.Strings(snap.MCPServers)

		snap.ToolCounts = countToolCallsInMessages(sub.Messages)
		snap.SkillsActive = skills.ActiveFromMessages(sub.Messages)
		if snap.SkillsActive == nil {
			snap.SkillsActive = []string{}
		}
		todoScope := session.AgentTodoScopeID(sess.State.ID, sub.ID)
		snap.Todos = builtin.FormatTodosSidebar(todoScope)
		snap.ActorState = session.FormatActorState(st.AgentStates[sub.ID])
		return snap
	}

	// Root / primary agent snapshot.
	snap.IsRoot = true
	if snap.AgentID == "" {
		snap.AgentID = primaryID
	}
	if m := strings.TrimSpace(st.Model); m != "" {
		snap.Model = modelref.Display(m)
	}
	ctxSnap := sess.ContextSnapshot(h.cfg, providerID)
	snap.ContextTokens = ctxSnap.ContextTokens
	snap.ContextWindow = ctxSnap.ContextWindow
	snap.ContextUsedPct = ctxSnap.ContextUsedPct
	snap.EstimatedCostUSD = ctxSnap.EstimatedCostUSD

	req := agent.RunRequest{
		Session: sess,
		Config:  h.cfg,
	}
	if rt != nil {
		req.Tools = rt.Tools
		req.MCP = rt.MCP
		req.Skills = rt.Skills
		req.DecisionProfiles = rt.DecisionProfiles
		req.RAG = rt.RAG
		req.Memory = rt.Memory
	}
	activeSkills := rootActiveSkills
	if len(activeSkills) == 0 {
		activeSkills = skills.ActiveFromMessages(rootMessages)
	}
	if activeSkills == nil {
		activeSkills = []string{}
	}
	br := agent.EstimateContextUsage(req, activeSkills)
	snap.Breakdown = session.BreakdownItems(br, ctxSnap.ContextTokens)
	snap.ToolCounts = countToolCallsInMessages(rootMessages)
	snap.SkillsActive = activeSkills
	if len(st.SkillsPinned) > 0 {
		snap.SkillsPinned = append([]string(nil), st.SkillsPinned...)
		sort.Strings(snap.SkillsPinned)
	}
	if len(st.SkillsDeny) > 0 {
		snap.SkillsDisabled = append([]string(nil), st.SkillsDeny...)
		sort.Strings(snap.SkillsDisabled)
	}
	if rt != nil && rt.Tools != nil {
		for _, t := range rt.Tools.List() {
			name := t.Name()
			if name == "turn_route" || isMCPTool(name) {
				continue
			}
			snap.ToolsAvailable = append(snap.ToolsAvailable, name)
		}
		sort.Strings(snap.ToolsAvailable)
	}
	if rt != nil && rt.MCP != nil {
		snap.MCPServers = rt.MCP.ConnectedServers()
		if snap.MCPServers == nil {
			snap.MCPServers = []string{}
		}
		sort.Strings(snap.MCPServers)
	}
	if rt != nil && rt.Skills != nil {
		if all, err := rt.Skills.LoadAll(); err == nil {
			for _, sk := range all {
				snap.SkillsAvailable = append(snap.SkillsAvailable, sk.Name)
			}
			sort.Strings(snap.SkillsAvailable)
		}
	}
	if rt != nil && rt.DecisionProfiles != nil {
		if all, err := rt.DecisionProfiles.LoadAll(); err == nil {
			for _, d := range all {
				snap.Decisions = append(snap.Decisions, d.Name)
			}
			sort.Strings(snap.Decisions)
		}
	}
	snap.Todos = builtin.FormatTodosSidebar(sess.State.ID)
	state := st.AgentStates[snap.AgentID]
	if len(state) == 0 && snap.AgentID == primaryID {
		state = st.ActorState
	}
	snap.ActorState = session.FormatActorState(state)
	return snap
}
