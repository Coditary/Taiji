package session

import "testing"

func TestScaleUsageBreakdownPreservesTotal(t *testing.T) {
	b := ContextUsageBreakdown{
		SystemTokens:       500,
		ToolsTokens:        6800,
		SkillsTokens:       3300,
		ConversationTokens: 15200,
	}
	out := ScaleUsageBreakdown(b, 25_800)
	sum := out.SystemTokens + out.ToolsTokens + out.SkillsTokens + out.ConversationTokens
	if sum != 25_800 {
		t.Fatalf("sum = %d, want 25800", sum)
	}
}

func TestBreakdownItemsIncludesNonZeroContributorsAndScales(t *testing.T) {
	b := ContextUsageBreakdown{
		SystemTokens:       1000,
		RulesTokens:        400,
		MemoryTokens:       200,
		ToolsTokens:        3000,
		BuiltinToolCount:   45,
		MCPTokens:          800,
		MCPToolCount:       12,
		ConversationTokens: 1600,
		ToolOutputsTokens:  1000,
	}
	raw := BreakdownItems(b, 0)
	if len(raw) != 7 {
		t.Fatalf("len(raw) = %d, want 7 (%+v)", len(raw), raw)
	}
	var foundTools, foundMCP, foundOutputs bool
	for _, item := range raw {
		switch item.ID {
		case "tools":
			foundTools = item.Count == 45
		case "mcp":
			foundMCP = item.Count == 12
		case "tool_outputs":
			foundOutputs = item.Tokens == 1000
		case "rag":
			t.Fatalf("zero-token item should be omitted: %+v", item)
		}
	}
	if !foundTools || !foundMCP || !foundOutputs {
		t.Fatalf("missing expected items: %+v", raw)
	}

	scaled := BreakdownItems(b, 4000)
	total := 0
	for _, item := range scaled {
		total += item.Tokens
	}
	if total != 4000 {
		t.Fatalf("scaled total = %d, want 4000", total)
	}
}
