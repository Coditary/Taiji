package agent

import (
	"context"
	"strings"

	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/tools"
)

func filterProviderTools(reg *tools.Registry, rt session.AgentRuntime) []provider.ToolDef {
	if reg == nil {
		return nil
	}
	defs := reg.Definitions()
	out := make([]tools.Definition, 0, len(defs))
	for _, d := range defs {
		if server, ok := mcpServerOf(reg, d.Name); ok {
			local := mcpLocalToolName(reg, d.Name)
			if !rt.MCPToolAllowed(server, local) {
				continue
			}
		} else if !rt.BuiltinToolAllowed(d.Name) {
			continue
		}
		if t, ok := reg.Get(d.Name); ok && t != nil {
			if scoped, ok := t.(*repoScopedTool); ok && len(scoped.allowedRepoNames()) == 0 {
				continue
			}
		}
		out = append(out, d)
	}
	return toProviderTools(out)
}

func sessionInteractionMode(s *session.Session, rt session.AgentRuntime) string {
	if s != nil {
		if m := strings.TrimSpace(s.State.Settings.InteractionMode); m != "" {
			return m
		}
	}
	return strings.TrimSpace(rt.InteractionMode)
}

func interactionModeFromContext(ctx context.Context, s *session.Session, rt session.AgentRuntime) string {
	if mode := sessionInteractionMode(s, rt); mode != "" {
		return mode
	}
	if sess, ok := session.ActiveSessionFrom(ctx); ok && sess != nil {
		return strings.TrimSpace(sess.State.Settings.InteractionMode)
	}
	return ""
}

func filterDeferredPlanTools(deferred []deferredToolEntry) []deferredToolEntry {
	if len(deferred) == 0 {
		return deferred
	}
	out := make([]deferredToolEntry, 0, len(deferred))
	for _, entry := range deferred {
		if planModeToolAllowed(entry.name) {
			out = append(out, entry)
		}
	}
	return out
}

func applyInteractionModeTools(defs []provider.ToolDef, mode string) []provider.ToolDef {
	if !strings.EqualFold(strings.TrimSpace(mode), "plan") {
		return defs
	}
	var out []provider.ToolDef
	for _, d := range defs {
		if planModeToolAllowed(d.Name) {
			out = append(out, d)
		}
	}
	return out
}

func planModeToolAllowed(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	if i := strings.LastIndex(n, "__"); i >= 0 && i+2 < len(n) {
		n = n[i+2:]
	}
	switch n {
	case "read_file", "list_dir", "grep", "glob_search", "file_outline",
		"git_inspect", "read_lints", "workspace_find", "symbol_lookup",
		"go_symbol_intel", "rag_search", "artifact_list", "artifact_read",
		"source_list", "source_search", "source_read", "memory_recall",
		"search_conversations", "web_search", "web_fetch", "ask_user",
		"todo_plan", "tool_search", "decide",
		"write_plan", "delegate_task":
		return true
	default:
		return false
	}
}

func planModeStepInstruction() string {
	return "Plan mode: explore the codebase with read-only tools, clarify requirements with ask_user, and save a reviewable implementation plan with write_plan (goal, target files, ordered steps, risks). Do not edit repository files, run shell commands, or implement the change. After the plan is saved, stop and wait for the user to approve, refine, or exit."
}
