package session

// ContextUsageItem is one named contributor in the context window breakdown.
type ContextUsageItem struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Tokens int    `json:"tokens"`
	Count  int    `json:"count,omitempty"`
}

// UsageBreakdownTotal sums all category estimates.
func UsageBreakdownTotal(b ContextUsageBreakdown) int {
	return b.SystemTokens +
		b.RulesTokens +
		b.RAGTokens +
		b.MemoryTokens +
		b.RouterTokens +
		b.DecisionsTokens +
		b.SkillsTokens +
		b.MCPTokens +
		b.ToolsTokens +
		b.ConversationTokens +
		b.ToolOutputsTokens
}

// ContextUsageBreakdown estimates how context window tokens are distributed.
type ContextUsageBreakdown struct {
	SystemTokens       int
	RulesTokens        int
	RAGTokens          int
	MemoryTokens       int
	RouterTokens       int
	DecisionsTokens    int
	SkillsTokens       int
	MCPTokens          int
	ToolsTokens        int
	ConversationTokens int
	ToolOutputsTokens  int
	BuiltinToolCount   int
	MCPToolCount       int
	SkillCount         int
	DecisionCount      int
}

// BreakdownItems returns non-zero contributors in display order, optionally scaled to scaleTo.
func BreakdownItems(b ContextUsageBreakdown, scaleTo int) []ContextUsageItem {
	candidates := []ContextUsageItem{
		{ID: "system", Label: "System", Tokens: b.SystemTokens},
		{ID: "rules", Label: "Rules", Tokens: b.RulesTokens},
		{ID: "rag", Label: "RAG", Tokens: b.RAGTokens},
		{ID: "memory", Label: "Memory", Tokens: b.MemoryTokens},
		{ID: "router", Label: "Router", Tokens: b.RouterTokens},
		{ID: "decisions", Label: "Decisions", Tokens: b.DecisionsTokens, Count: b.DecisionCount},
		{ID: "skills", Label: "Skills", Tokens: b.SkillsTokens, Count: b.SkillCount},
		{ID: "mcp", Label: "MCP", Tokens: b.MCPTokens, Count: b.MCPToolCount},
		{ID: "tools", Label: "Tools", Tokens: b.ToolsTokens, Count: b.BuiltinToolCount},
		{ID: "chat", Label: "Chat", Tokens: b.ConversationTokens},
		{ID: "tool_outputs", Label: "Tool Outputs", Tokens: b.ToolOutputsTokens},
	}

	items := make([]ContextUsageItem, 0, len(candidates))
	sum := 0
	for _, c := range candidates {
		if c.Tokens <= 0 {
			continue
		}
		items = append(items, c)
		sum += c.Tokens
	}
	if len(items) == 0 {
		if scaleTo > 0 {
			return []ContextUsageItem{{ID: "chat", Label: "Chat", Tokens: scaleTo}}
		}
		return []ContextUsageItem{}
	}
	if scaleTo <= 0 || sum == scaleTo {
		return items
	}

	scale := float64(scaleTo) / float64(sum)
	scaledSum := 0
	maxIdx := 0
	for i := range items {
		items[i].Tokens = int(float64(items[i].Tokens) * scale)
		scaledSum += items[i].Tokens
		if items[i].Tokens > items[maxIdx].Tokens {
			maxIdx = i
		}
	}
	diff := scaleTo - scaledSum
	items[maxIdx].Tokens += diff
	if items[maxIdx].Tokens < 0 {
		items[maxIdx].Tokens = 0
	}
	return items
}

// ScaleUsageBreakdown scales category estimates to match a known total token count.
func ScaleUsageBreakdown(b ContextUsageBreakdown, total int) ContextUsageBreakdown {
	if total <= 0 {
		return b
	}
	sum := UsageBreakdownTotal(b)
	if sum <= 0 {
		b.ConversationTokens = total
		return b
	}
	if sum == total {
		return b
	}
	scale := float64(total) / float64(sum)
	out := ContextUsageBreakdown{
		SystemTokens:       int(float64(b.SystemTokens) * scale),
		RulesTokens:        int(float64(b.RulesTokens) * scale),
		RAGTokens:          int(float64(b.RAGTokens) * scale),
		MemoryTokens:       int(float64(b.MemoryTokens) * scale),
		RouterTokens:       int(float64(b.RouterTokens) * scale),
		DecisionsTokens:    int(float64(b.DecisionsTokens) * scale),
		SkillsTokens:       int(float64(b.SkillsTokens) * scale),
		MCPTokens:          int(float64(b.MCPTokens) * scale),
		ToolsTokens:        int(float64(b.ToolsTokens) * scale),
		ConversationTokens: int(float64(b.ConversationTokens) * scale),
		ToolOutputsTokens:  int(float64(b.ToolOutputsTokens) * scale),
		BuiltinToolCount:   b.BuiltinToolCount,
		MCPToolCount:       b.MCPToolCount,
		SkillCount:         b.SkillCount,
		DecisionCount:      b.DecisionCount,
	}
	diff := total - UsageBreakdownTotal(out)
	out.ConversationTokens += diff
	if out.ConversationTokens < 0 {
		out.ConversationTokens = 0
	}
	return out
}
