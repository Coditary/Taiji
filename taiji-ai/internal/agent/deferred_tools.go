package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/tools"
)

const (
	toolSearchName   = "tool_search"
	unlockedToolsKey = "unlocked_tools"
)

var (
	unlockedToolsMu      sync.RWMutex
	sessionUnlockedByID  = map[string]map[string]bool{}
	toolSearchSynonymsDE = map[string][]string{
		"artifakt":   {"artifact", "document"},
		"artefakt":   {"artifact", "document"},
		"dokument":   {"document", "artifact"},
		"doc":        {"document", "artifact"},
		"bericht":    {"document", "report", "artifact"},
		"notiz":      {"note", "document", "memory", "pack"},
		"quelle":     {"source"},
		"quellen":    {"source"},
		"gedachtnis": {"memory"},
		"erinner":    {"memory"},
		"bild":       {"image"},
		"entscheid":  {"decide", "decision"},
		"subagent":   {"delegate_task"},
		"datei":      {"file"},
	}
)

func sessionUnlockedTools(sessionID string) []string {
	id := strings.TrimSpace(sessionID)
	if id == "" {
		return nil
	}
	unlockedToolsMu.RLock()
	set := sessionUnlockedByID[id]
	if len(set) == 0 {
		unlockedToolsMu.RUnlock()
		return nil
	}
	out := make([]string, 0, len(set))
	for name := range set {
		out = append(out, name)
	}
	unlockedToolsMu.RUnlock()
	sort.Strings(out)
	return out
}

func recordSessionUnlockedTools(sessionID string, names []string) {
	id := strings.TrimSpace(sessionID)
	if id == "" || len(names) == 0 {
		return
	}
	unlockedToolsMu.Lock()
	defer unlockedToolsMu.Unlock()
	set := sessionUnlockedByID[id]
	if set == nil {
		set = make(map[string]bool, len(names))
		sessionUnlockedByID[id] = set
	}
	for _, n := range names {
		if trimmed := strings.TrimSpace(n); trimmed != "" {
			set[trimmed] = true
		}
	}
}

func clearSessionUnlockedTools(sessionID string) {
	id := strings.TrimSpace(sessionID)
	if id == "" {
		return
	}
	unlockedToolsMu.Lock()
	delete(sessionUnlockedByID, id)
	unlockedToolsMu.Unlock()
}

// promoteUnlockedTools appends matching full definitions from allToolDefs to toolDefs
// without disturbing the existing Turn-0 prefix order. Dynamically unlocked tools use
// Strict=false so optional parameters never break constrained grammar compilation.
func promoteUnlockedTools(toolDefs, allToolDefs []provider.ToolDef, names []string) []provider.ToolDef {
	if len(names) == 0 || len(allToolDefs) == 0 {
		return toolDefs
	}
	present := make(map[string]bool, len(toolDefs))
	for _, d := range toolDefs {
		present[d.Name] = true
	}
	byName := make(map[string]provider.ToolDef, len(allToolDefs))
	for _, d := range allToolDefs {
		byName[d.Name] = d
	}
	var add []provider.ToolDef
	for _, rawName := range names {
		name := strings.TrimSpace(rawName)
		if name == "" || present[name] {
			continue
		}
		def, ok := byName[name]
		if !ok {
			continue
		}
		def.Strict = false
		present[name] = true
		add = append(add, def)
	}
	if len(add) == 0 {
		return toolDefs
	}
	sort.Slice(add, func(i, j int) bool { return add[i].Name < add[j].Name })
	out := make([]provider.ToolDef, len(toolDefs), len(toolDefs)+len(add))
	copy(out, toolDefs)
	out = append(out, add...)
	return out
}

func normalizeToolSearchText(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	repl := strings.NewReplacer("ä", "a", "ö", "o", "ü", "u", "ß", "ss")
	return repl.Replace(s)
}

func toolSearchQueryMatches(d deferredToolEntry, query string) bool {
	q := normalizeToolSearchText(query)
	if q == "" {
		return true
	}
	hay := normalizeToolSearchText(d.name + " " + d.description)
	if strings.Contains(hay, q) {
		return true
	}
	// Tolerate simple German/English spelling variance (e.g. k <-> c).
	if qAlt := strings.ReplaceAll(q, "k", "c"); qAlt != q && strings.Contains(hay, qAlt) {
		return true
	}
	for prefix, syns := range toolSearchSynonymsDE {
		if strings.Contains(q, prefix) {
			for _, syn := range syns {
				if strings.Contains(hay, syn) {
					return true
				}
			}
		}
	}
	return false
}

func attachUnlockedTools(res tools.RunResult, names []string) tools.RunResult {
	if len(names) == 0 {
		return res
	}
	seen := make(map[string]bool, len(names))
	out := make([]string, 0, len(names))
	for _, n := range names {
		t := strings.TrimSpace(n)
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	if len(out) == 0 {
		return res
	}
	sort.Strings(out)
	if res.Data == nil {
		res.Data = map[string]any{}
	}
	res.Data[unlockedToolsKey] = out
	return res
}

func unlockedToolsFromData(data map[string]any) []string {
	if data == nil {
		return nil
	}
	switch v := data[unlockedToolsKey].(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	default:
		return nil
	}
}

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
	b.WriteString("- Search by keyword (unlocks matching tools for direct calls): `tool_search({\"query\":\"keyword\"})`\n")
	b.WriteString("- Inspect & unlock schema: `tool_search({\"name\":\"tool_name\"})`\n")
	b.WriteString("- Invoke directly (pass `name` at top level — never wrap `name` inside `args_json`): `tool_search({\"name\":\"tool_name\",\"args_json\":\"{...}\"})`\n\n")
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
	if sess, ok := session.ActiveSessionFrom(ctx); ok && sess != nil && strings.EqualFold(strings.TrimSpace(sess.State.Settings.InteractionMode), "plan") {
		if !planModeToolAllowed(name) {
			return fmt.Errorf("tool %q is blocked in plan mode", name)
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
				"query":     map[string]any{"type": "string", "description": "Keyword to search and unlock matching deferred tools (supports English and German terms like Artifakt, Dokument, Bericht)"},
				"name":      map[string]any{"type": "string", "description": "Exact top-level tool name to inspect/unlock or invoke (never wrap name inside args_json)"},
				"args_json": map[string]any{"type": "string", "description": "JSON-encoded arguments object for the tool specified in top-level name (NOT another tool_search wrapper)"},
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

	// Reject malformed calls that pass args_json/args without top-level name
	// (e.g. double-wrapped {"args_json":"{\"name\":\"artifact_create\",...}"})
	// instead of silently dumping the unfiltered tool catalog.
	argsJSONStr, hasArgsJSONStr := raw["args_json"].(string)
	callArgsObj, hasCallArgsObj := raw["args"]
	if name == "" && ((hasArgsJSONStr && strings.TrimSpace(argsJSONStr) != "") || (hasCallArgsObj && callArgsObj != nil)) {
		var wrapped map[string]any
		if hasArgsJSONStr && strings.TrimSpace(argsJSONStr) != "" {
			_ = json.Unmarshal([]byte(argsJSONStr), &wrapped)
		} else if m, ok := callArgsObj.(map[string]any); ok {
			wrapped = m
		}
		targetName, _ := wrapped["name"].(string)
		targetName = strings.TrimSpace(targetName)
		if targetName != "" {
			if err := toolSearchAllowed(ctx, reg, targetName); err == nil {
				if desc, params, found := lookupDeferredOrRegTool(deferred, reg, targetName); found {
					schema, _ := json.Marshal(params)
					errMsg := fmt.Sprintf(
						"invalid tool_search call: args_json was passed without top-level \"name\". Tool %q was NOT executed yet. It is now active for direct calls — call %s directly on the next step with the required parameters below.\n%s — %s\nparameters: %s",
						targetName, targetName, targetName, desc, string(schema),
					)
					return attachUnlockedTools(tools.RunResult{Text: errMsg, IsError: true}, []string{targetName}), fmt.Errorf("%s", errMsg)
				}
			}
			errMsg := fmt.Sprintf("invalid tool_search call: args_json was passed without top-level \"name\" (found nested name=%q). Nothing was executed; pass \"name\" at top level or call the tool directly after unlocking it.", targetName)
			return tools.RunResult{Text: errMsg, IsError: true}, fmt.Errorf("%s", errMsg)
		}
		errMsg := `invalid tool_search call: "args_json" requires top-level "name". Nothing was executed.`
		return tools.RunResult{Text: errMsg, IsError: true}, fmt.Errorf("%s", errMsg)
	}

	// Direct invocation of a deferred tool (supports both args_json string and legacy args object).
	if name != "" {
		if hasArgsJSONStr && strings.TrimSpace(argsJSONStr) != "" {
			if reg == nil {
				return tools.RunResult{}, fmt.Errorf("tool registry unavailable")
			}
			if err := toolSearchAllowed(ctx, reg, name); err != nil {
				return tools.RunResult{}, err
			}
			res, err := reg.Run(ctx, name, strings.TrimSpace(argsJSONStr))
			if err != nil {
				res = attachUnlockedTools(res, []string{name})
			}
			return res, err
		}
		if hasCallArgsObj && callArgsObj != nil {
			if reg == nil {
				return tools.RunResult{}, fmt.Errorf("tool registry unavailable")
			}
			if err := toolSearchAllowed(ctx, reg, name); err != nil {
				return tools.RunResult{}, err
			}
			encoded, err := json.Marshal(callArgsObj)
			if err != nil {
				return tools.RunResult{}, err
			}
			res, err := reg.Run(ctx, name, string(encoded))
			if err != nil {
				res = attachUnlockedTools(res, []string{name})
			}
			return res, err
		}
		if err := toolSearchAllowed(ctx, reg, name); err != nil {
			return tools.RunResult{}, err
		}
		if desc, params, found := lookupDeferredOrRegTool(deferred, reg, name); found {
			schema, _ := json.Marshal(params)
			res := tools.RunResult{
				Text: fmt.Sprintf("Tool %q is now active for direct calls (NOT executed yet). Call %s directly on the next step with the parameters below.\n%s — %s\nparameters: %s", name, name, name, desc, string(schema)),
			}
			return attachUnlockedTools(res, []string{name}), nil
		}
		return tools.RunResult{}, fmt.Errorf("deferred tool %q not found", name)
	}

	var lines []string
	var matchedNames []string
	totalMatches := 0
	for _, d := range deferred {
		if !toolSearchQueryMatches(d, query) {
			continue
		}
		totalMatches++
		if query != "" && len(matchedNames) < 5 {
			if err := toolSearchAllowed(ctx, reg, d.name); err == nil {
				matchedNames = append(matchedNames, d.name)
			}
		}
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
	res := tools.RunResult{Text: strings.Join(lines, "\n")}
	if query != "" && len(matchedNames) > 0 && totalMatches <= 5 {
		res.Text += "\n\nMatching tool(s) are now active for direct calls (NOT executed yet). Call the needed tool directly on your next step."
		res = attachUnlockedTools(res, matchedNames)
	}
	return res, nil
}

func lookupDeferredOrRegTool(deferred []deferredToolEntry, reg *tools.Registry, name string) (string, map[string]any, bool) {
	for _, d := range deferred {
		if d.name == name {
			return d.description, d.parameters, true
		}
	}
	if reg != nil {
		if t, ok := reg.Get(name); ok {
			return t.Description(), t.Parameters(), true
		}
	}
	return "", nil, false
}
