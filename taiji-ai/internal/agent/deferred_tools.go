package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/coditary/taiji/internal/provider"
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
			return reg.Run(ctx, name, strings.TrimSpace(argsStr))
		}
		if callArgs, hasArgs := raw["args"]; hasArgs && callArgs != nil {
			if reg == nil {
				return tools.RunResult{}, fmt.Errorf("tool registry unavailable")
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
	for _, d := range deferred {
		if query != "" &&
			!strings.Contains(strings.ToLower(d.name), query) &&
			!strings.Contains(strings.ToLower(d.description), query) {
			continue
		}
		desc := d.description
		if len(desc) > 100 {
			desc = desc[:97] + "..."
		}
		lines = append(lines, fmt.Sprintf("- %s: %s", d.name, desc))
		if len(lines) >= 20 {
			break
		}
	}
	if len(lines) == 0 {
		return tools.RunResult{Text: "No matching deferred tools."}, nil
	}
	return tools.RunResult{Text: strings.Join(lines, "\n")}, nil
}
