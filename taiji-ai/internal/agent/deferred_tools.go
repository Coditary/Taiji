package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/tools"
)

const toolSearchName = "tool_search"

// frontierCoreTools defines the minimal high-signal Turn-0 tool surface for frontier profiles.
// All other built-in and MCP tools remain accessible lazily through tool_search.
var frontierCoreTools = map[string]bool{
	"read_file":     true,
	"edit_file":     true,
	"write_file":    true,
	"shell":         true,
	"grep":          true,
	"glob_search":   true,
	"symbol_lookup": true,
}

// strictCoreTools marks core tools eligible for strict JSON schema / constrained sampling.
var strictCoreTools = map[string]bool{
	"read_file":  true,
	"edit_file":  true,
	"write_file": true,
	"shell":      true,
}

type deferredToolEntry struct {
	name        string
	description string
	parameters  map[string]any
}

// applyDeferredToolSurface keeps only frontierCoreTools (+ tool_search if deferred tools exist)
// declared in Turn-0 requests so tool schemas stay compact.
func applyDeferredToolSurface(defs []provider.ToolDef, strict bool) ([]provider.ToolDef, []deferredToolEntry) {
	return applyDeferredToolSurfaceWithRegistry(defs, nil, strict)
}

// applyDeferredToolSurfaceWithRegistry additionally exposes hidden multi-file tools
// (such as batch_edit) strictly behind tool_search without bloating Turn-0 schemas.
func applyDeferredToolSurfaceWithRegistry(defs []provider.ToolDef, reg *tools.Registry, strict bool) ([]provider.ToolDef, []deferredToolEntry) {
	core := make([]provider.ToolDef, 0, len(frontierCoreTools)+1)
	deferred := make([]deferredToolEntry, 0, len(defs)+1)
	seenDeferred := make(map[string]bool, len(defs)+1)
	for _, d := range defs {
		if frontierCoreTools[d.Name] {
			if strict && strictCoreTools[d.Name] {
				d.Strict = true
			}
			core = append(core, d)
			continue
		}
		seenDeferred[d.Name] = true
		deferred = append(deferred, deferredToolEntry{
			name:        d.Name,
			description: d.Description,
			parameters:  d.Parameters,
		})
	}
	if reg != nil && !seenDeferred["batch_edit"] {
		if bt, ok := reg.Get("batch_edit"); ok {
			deferred = append(deferred, deferredToolEntry{
				name:        bt.Name(),
				description: bt.Description(),
				parameters:  bt.Parameters(),
			})
		}
	}
	if len(core) == 0 {
		return defs, nil
	}
	sort.Slice(core, func(i, j int) bool { return core[i].Name < core[j].Name })
	if len(deferred) > 0 {
		sort.Slice(deferred, func(i, j int) bool { return deferred[i].name < deferred[j].name })
		core = append(core, toolSearchDef(len(deferred)))
	}
	return core, deferred
}

// attachToolSearchForDeferred keeps coreDefs intact (e.g. local_16gb's flat 7-tool surface)
// and appends tool_search so every remaining allowed tool (plus hidden batch_edit) stays
// discoverable and callable without bloating Turn-0 schemas.
func attachToolSearchForDeferred(allDefs, coreDefs []provider.ToolDef, reg *tools.Registry) ([]provider.ToolDef, []deferredToolEntry) {
	if len(coreDefs) == 0 {
		return coreDefs, nil
	}
	inCore := make(map[string]bool, len(coreDefs))
	for _, d := range coreDefs {
		inCore[d.Name] = true
	}
	deferred := make([]deferredToolEntry, 0, len(allDefs)+1)
	seenDeferred := make(map[string]bool, len(allDefs)+1)
	for _, d := range allDefs {
		if inCore[d.Name] {
			continue
		}
		seenDeferred[d.Name] = true
		deferred = append(deferred, deferredToolEntry{
			name:        d.Name,
			description: d.Description,
			parameters:  d.Parameters,
		})
	}
	if reg != nil && !seenDeferred["batch_edit"] && !inCore["batch_edit"] {
		if bt, ok := reg.Get("batch_edit"); ok {
			deferred = append(deferred, deferredToolEntry{
				name:        bt.Name(),
				description: bt.Description(),
				parameters:  bt.Parameters(),
			})
		}
	}
	if len(deferred) == 0 {
		return coreDefs, nil
	}
	sort.Slice(deferred, func(i, j int) bool { return deferred[i].name < deferred[j].name })
	out := make([]provider.ToolDef, len(coreDefs), len(coreDefs)+1)
	copy(out, coreDefs)
	out = append(out, toolSearchDef(len(deferred)))
	return out, deferred
}

func hasToolDefNamed(defs []provider.ToolDef, name string) bool {
	for _, d := range defs {
		if d.Name == name {
			return true
		}
	}
	return false
}

func hasDeferredToolNamed(deferred []deferredToolEntry, name string) bool {
	for _, d := range deferred {
		if d.name == name {
			return true
		}
	}
	return false
}

func toolSearchAppendix(deferred []deferredToolEntry) string {
	if len(deferred) == 0 {
		return ""
	}
	names := make([]string, 0, len(deferred))
	for _, d := range deferred {
		if n := strings.TrimSpace(d.name); n != "" {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		return ""
	}
	sort.Strings(names)
	var b strings.Builder
	b.WriteString("## Additional tools (tool_search)\n\n")
	b.WriteString("Extra tools are available via `tool_search` (do not assume they do not exist):\n")
	b.WriteString("- Search by keyword: `tool_search({\"query\":\"keyword\"})`\n")
	b.WriteString("- Inspect schema: `tool_search({\"name\":\"tool_name\"})`\n")
	b.WriteString("- Invoke directly: `tool_search({\"name\":\"tool_name\",\"args_json\":\"{...}\"})`\n\n")
	b.WriteString("Available via tool_search: ")
	b.WriteString(strings.Join(names, ", "))
	return b.String()
}

func toolSearchAllowed(ctx context.Context, reg *tools.Registry, name string) error {
	if rt, ok := session.RunContextFrom(ctx); ok {
		if server, isMCP := mcpServerOf(reg, name); isMCP {
			local := mcpLocalToolName(reg, name)
			if !rt.MCPToolAllowed(server, local) {
				return fmt.Errorf("mcp tool %q (%s) is disabled for this chat", local, server)
			}
		} else if !rt.BuiltinToolAllowed(name) {
			return fmt.Errorf("tool %q is disabled for this chat", name)
		}
	}
	return nil
}

func toolSearchDef(deferredCount int) provider.ToolDef {
	return provider.ToolDef{
		Name:        toolSearchName,
		Description: fmt.Sprintf("Search, inspect schema, or invoke %d deferred built-in/MCP tools not declared by default.", deferredCount),
		Strict:      false,
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query":     map[string]any{"type": "string", "description": "Keyword to list matching deferred tools"},
				"name":      map[string]any{"type": "string", "description": "Exact tool name to inspect or invoke"},
				"args_json": map[string]any{"type": "string", "description": "JSON-encoded arguments object when invoking name directly"},
			},
		},
	}
}

func runToolSearch(ctx context.Context, reg *tools.Registry, deferred []deferredToolEntry, argsJSON string) (tools.RunResult, error) {
	var raw map[string]any
	if strings.TrimSpace(argsJSON) != "" {
		if err := json.Unmarshal([]byte(argsJSON), &raw); err != nil {
			return tools.RunResult{}, fmt.Errorf("tool_search args: %w", err)
		}
	}
	name, _ := raw["name"].(string)
	name = strings.TrimSpace(name)
	query, _ := raw["query"].(string)
	query = strings.ToLower(strings.TrimSpace(query))

	// Direct invocation of a deferred tool (supports both args_json string and legacy args object).
	if name != "" {
		if argsStr, ok := raw["args_json"].(string); ok && strings.TrimSpace(argsStr) != "" {
			if reg == nil {
				return tools.RunResult{}, fmt.Errorf("tool registry unavailable")
			}
			if err := toolSearchAllowed(ctx, reg, name); err != nil {
				return tools.RunResult{}, err
			}
			return reg.Run(ctx, name, strings.TrimSpace(argsStr))
		}
		if callArgs, hasArgs := raw["args"]; hasArgs && callArgs != nil {
			if reg == nil {
				return tools.RunResult{}, fmt.Errorf("tool registry unavailable")
			}
			if err := toolSearchAllowed(ctx, reg, name); err != nil {
				return tools.RunResult{}, err
			}
			encoded, err := json.Marshal(callArgs)
			if err != nil {
				return tools.RunResult{}, err
			}
			return reg.Run(ctx, name, string(encoded))
		}
		for _, d := range deferred {
			if d.name == name {
				schema, _ := json.Marshal(d.parameters)
				return tools.RunResult{
					Text: fmt.Sprintf("%s — %s\nparameters: %s", d.name, d.description, string(schema)),
				}, nil
			}
		}
		if reg != nil {
			if t, ok := reg.Get(name); ok {
				schema, _ := json.Marshal(t.Parameters())
				return tools.RunResult{
					Text: fmt.Sprintf("%s — %s\nparameters: %s", t.Name(), t.Description(), string(schema)),
				}, nil
			}
		}
		return tools.RunResult{}, fmt.Errorf("deferred tool %q not found", name)
	}

	var lines []string
	totalMatches := 0
	for _, d := range deferred {
		if query != "" &&
			!strings.Contains(strings.ToLower(d.name), query) &&
			!strings.Contains(strings.ToLower(d.description), query) {
			continue
		}
		totalMatches++
		if len(lines) >= 20 {
			continue
		}
		desc := d.description
		if len(desc) > 100 {
			desc = desc[:97] + "..."
		}
		lines = append(lines, fmt.Sprintf("- %s: %s", d.name, desc))
	}
	if len(lines) == 0 {
		return tools.RunResult{Text: "No matching deferred tools."}, nil
	}
	if totalMatches > len(lines) {
		lines = append(lines, fmt.Sprintf("... (%d more; pass query to filter)", totalMatches-len(lines)))
	}
	return tools.RunResult{Text: strings.Join(lines, "\n")}, nil
}
