package agent

import (
	"encoding/json"
	"strings"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/decisions"
	"github.com/coditary/taiji/internal/memory"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/rag"
	"github.com/coditary/taiji/internal/router"
	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/skills"
	"github.com/coditary/taiji/internal/tools"
	"github.com/coditary/taiji/internal/tools/mcp"
)

type promptParts struct {
	system        string
	rules         string
	rag           string
	memory        string
	router        string
	decisions     string
	decisionCount int
	skills        string
	skillCount    int
	mcp           string
}

func isMCPToolName(name string) bool {
	if _, _, ok := tools.SplitNamespaced(name); ok {
		return true
	}
	return strings.HasPrefix(name, "mcp__")
}

func estimateMessageSplit(messages []provider.Message) (chatTokens int, toolOutputsTokens int) {
	for _, m := range messages {
		if m.Role == provider.RoleTool {
			t := session.EstimateTokens(m.Content) + session.EstimateTokens(string(m.Role)) + 4
			if m.Name != "" {
				t += session.EstimateTokens(m.Name)
			}
			if m.ToolCallID != "" {
				t += session.EstimateTokens(m.ToolCallID)
			}
			toolOutputsTokens += t
			continue
		}
		ct := session.EstimateTokens(m.Content) + session.EstimateTokens(string(m.Role)) + 4
		if m.Name != "" {
			ct += session.EstimateTokens(m.Name)
		}
		chatTokens += ct
		for _, tc := range m.ToolCalls {
			toolOutputsTokens += session.EstimateTokens(tc.Name) + session.EstimateTokens(tc.Args) + 4
		}
	}
	return chatTokens, toolOutputsTokens
}

// EstimateContextUsage approximates per-category context usage for the UI breakdown.
func EstimateContextUsage(req RunRequest, activeSkillNames []string) session.ContextUsageBreakdown {
	agentRT := session.AgentRuntime{}
	if req.Session != nil {
		agentRT = req.Session.AgentRuntimeForRun(req.Config)
	} else if req.Config != nil {
		agentRT = (&session.Session{}).AgentRuntimeForRun(req.Config)
	}

	parts := collectPromptParts(req, agentRT, activeSkillNames)

	chatTokens := 0
	toolOutputsTokens := 0
	if req.Session != nil {
		chatTokens, toolOutputsTokens = estimateMessageSplit(req.Session.State.Messages)
	}

	toolsTokens := 0
	builtinCount := 0
	mcpTokens := session.EstimateTokens(parts.mcp)
	mcpCount := 0
	if req.Tools != nil {
		defs := filterProviderTools(req.Tools, agentRT)
		var builtinDefs []provider.ToolDef
		var mcpDefs []provider.ToolDef
		for _, d := range defs {
			if isMCPToolName(d.Name) {
				mcpDefs = append(mcpDefs, d)
			} else {
				builtinDefs = append(builtinDefs, d)
			}
		}
		builtinCount = len(builtinDefs)
		mcpCount = len(mcpDefs)
		if len(builtinDefs) > 0 {
			if raw, err := json.Marshal(builtinDefs); err == nil {
				toolsTokens = session.EstimateTokens(string(raw)) + len(builtinDefs)*12
			}
		}
		if len(mcpDefs) > 0 {
			if raw, err := json.Marshal(mcpDefs); err == nil {
				mcpTokens += session.EstimateTokens(string(raw)) + len(mcpDefs)*12
			}
		}
	}

	systemTokens := session.EstimateTokens(parts.system)
	if systemTokens > 0 {
		systemTokens += 4
	}

	return session.ContextUsageBreakdown{
		SystemTokens:       systemTokens,
		RulesTokens:        session.EstimateTokens(parts.rules),
		RAGTokens:          session.EstimateTokens(parts.rag),
		MemoryTokens:       session.EstimateTokens(parts.memory),
		RouterTokens:       session.EstimateTokens(parts.router),
		DecisionsTokens:    session.EstimateTokens(parts.decisions),
		SkillsTokens:       session.EstimateTokens(parts.skills),
		MCPTokens:          mcpTokens,
		ToolsTokens:        toolsTokens,
		ConversationTokens: chatTokens,
		ToolOutputsTokens:  toolOutputsTokens,
		BuiltinToolCount:   builtinCount,
		MCPToolCount:       mcpCount,
		SkillCount:         parts.skillCount,
		DecisionCount:      parts.decisionCount,
	}
}

// EstimateSubAgentContextUsage estimates context breakdown for a single sub-agent.
// Sub-agents run with SubRun.Enabled=true, so root prompt appendices (rules, RAG,
// memory, router, decisions, skills, MCP appendix) are excluded to match loop.go.
func EstimateSubAgentContextUsage(req RunRequest, sub session.SubAgent) session.ContextUsageBreakdown {
	sysPrompt := strings.TrimSpace(sub.SystemPrompt)
	if sysPrompt == "" {
		sysPrompt = defaultSubAgentSystemPrompt
	}
	systemTokens := session.EstimateTokens(sysPrompt)
	if systemTokens > 0 {
		systemTokens += 4
	}
	chatTokens, toolOutputsTokens := estimateMessageSplit(sub.Messages)

	toolsTokens := 0
	builtinCount := 0
	mcpTokens := 0
	mcpCount := 0
	if req.Tools != nil {
		filtered := dropDelegateTool(req.Tools)
		if len(sub.ToolsAllow) > 0 {
			filtered = dropDelegateTool(tools.FilterRegistry(req.Tools, sub.ToolsAllow))
		}
		defs := filterProviderTools(filtered, session.AgentRuntime{})
		var builtinDefs []provider.ToolDef
		var mcpDefs []provider.ToolDef
		for _, d := range defs {
			if isMCPToolName(d.Name) {
				mcpDefs = append(mcpDefs, d)
			} else {
				builtinDefs = append(builtinDefs, d)
			}
		}
		builtinCount = len(builtinDefs)
		mcpCount = len(mcpDefs)
		if len(builtinDefs) > 0 {
			if raw, err := json.Marshal(builtinDefs); err == nil {
				toolsTokens = session.EstimateTokens(string(raw)) + len(builtinDefs)*12
			}
		}
		if len(mcpDefs) > 0 {
			if raw, err := json.Marshal(mcpDefs); err == nil {
				mcpTokens = session.EstimateTokens(string(raw)) + len(mcpDefs)*12
			}
		}
	}

	return session.ContextUsageBreakdown{
		SystemTokens:       systemTokens,
		MCPTokens:          mcpTokens,
		ToolsTokens:        toolsTokens,
		ConversationTokens: chatTokens,
		ToolOutputsTokens:  toolOutputsTokens,
		BuiltinToolCount:   builtinCount,
		MCPToolCount:       mcpCount,
	}
}

func collectPromptParts(req RunRequest, agentRT session.AgentRuntime, activeSkillNames []string) promptParts {
	var p promptParts
	cotMode := agentRT.ChainOfThought
	var sysParts []string
	systemPrompt := taijicfg.DefaultSystemPrompt()
	if req.Config != nil {
		if sp := strings.TrimSpace(req.Config.Agent.SystemPrompt); sp != "" {
			systemPrompt = sp
		} else if usesTaggedCoT(cotMode) {
			systemPrompt = taijicfg.DefaultTaggedCoTSystemPrompt()
		}
		if appendix := cotMode.SystemPromptAppendix(); appendix != "" {
			systemPrompt += appendix
		}
	}
	sysParts = append(sysParts, systemPrompt)
	sysParts = append(sysParts, taijicfg.MultiPersonaPromptAppendix())
	if extra := strings.TrimSpace(agentRT.SystemPromptExtra); extra != "" {
		sysParts = append(sysParts, extra)
	}
	if preset := strings.TrimSpace(sessionPresentationPreset(req.Session)); preset != "" {
		if appendix := presentationPromptAppendix(preset); appendix != "" {
			sysParts = append(sysParts, appendix)
		}
	}
	p.system = strings.Join(sysParts, "\n\n")

	if appendix, err := loadAgentsAppendix(projectWorkspaceRoot(req)); err == nil && appendix != "" {
		p.rules = appendix
	}
	if appendix := rag.SystemPromptAppendix(req.RAG); appendix != "" {
		p.rag = appendix
	}
	if agentRT.MemoryEnabled {
		if appendix := memory.SystemPromptAppendix(req.Memory); appendix != "" {
			p.memory = appendix
		}
	}
	if appendix := router.SystemPromptAppendix(); appendix != "" {
		p.router = appendix
	}
	if agentRT.DecisionsEnabled && req.DecisionProfiles != nil {
		if all, err := req.DecisionProfiles.LoadAll(); err == nil {
			p.decisionCount = len(all)
		}
		if appendix, err := decisions.SystemPromptAppendix(req.DecisionProfiles); err == nil && appendix != "" {
			p.decisions = appendix
		}
	}
	if appendix := mcp.SystemPromptAppendix(req.MCP); appendix != "" {
		p.mcp = appendix
	}
	if req.Skills != nil {
		var skillParts []string
		if appendix, err := skills.SystemPromptAppendixFiltered(req.Skills, agentRT.SkillAllowed); err == nil && appendix != "" {
			skillParts = append(skillParts, appendix)
		}
		names := mergeAllowedSkillNames(agentRT.SkillsPinned, activeSkillNames, agentRT.SkillAllowed)
		if len(names) == 0 {
			names = mergeAllowedSkillNames(agentRT.SkillsPinned, req.SkillNames, agentRT.SkillAllowed)
		}
		if all, err := req.Skills.LoadAll(); err == nil {
			if len(names) > 0 {
				p.skillCount = len(names)
				if appendix := skills.BuildSystemAppendix(all, names); appendix != "" {
					skillParts = append(skillParts, appendix)
				}
			} else {
				p.skillCount = len(all)
			}
		}
		p.skills = strings.Join(skillParts, "\n\n")
	}
	return p
}

func systemPromptSections(req RunRequest, agentRT session.AgentRuntime, activeSkillNames []string) (core string, mcpExtra string, skillsExtra string) {
	parts := collectPromptParts(req, agentRT, activeSkillNames)
	var coreParts []string
	for _, s := range []string{parts.system, parts.rules, parts.rag, parts.memory, parts.router, parts.decisions} {
		if s != "" {
			coreParts = append(coreParts, s)
		}
	}
	return strings.Join(coreParts, "\n\n"), parts.mcp, parts.skills
}
