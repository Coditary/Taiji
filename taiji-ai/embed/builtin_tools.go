package main

import (
	"sort"
	"strings"

	"github.com/coditary/taiji/internal/tools"
)

func listBuiltinToolNames(reg *tools.Registry, mcpTools []mcpToolPayload) []string {
	if reg == nil {
		return nil
	}
	mcpNames := map[string]struct{}{}
	for _, t := range mcpTools {
		if name := strings.TrimSpace(t.RegisteredName); name != "" {
			mcpNames[name] = struct{}{}
		}
		if name := strings.TrimSpace(t.Name); name != "" {
			mcpNames[name] = struct{}{}
		}
	}
	var names []string
	for _, d := range reg.Definitions() {
		name := strings.TrimSpace(d.Name)
		if name == "" {
			continue
		}
		if _, ok := mcpNames[name]; ok {
			continue
		}
		if _, _, ok := tools.SplitNamespaced(name); ok {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

var sourceOnlyToolNames = map[string]bool{
	"source_list":   true,
	"source_search": true,
	"source_read":   true,
}

func filterInactiveSourceToolNames(names []string, hasActiveSources bool) []string {
	if hasActiveSources {
		return names
	}
	out := make([]string, 0, len(names))
	for _, n := range names {
		if sourceOnlyToolNames[n] {
			continue
		}
		out = append(out, n)
	}
	return out
}

var artifactReadOnlyToolNames = map[string]bool{
	"artifact_list": true,
	"artifact_read": true,
}

func filterInactiveArtifactToolNames(names []string, hasArtifacts bool) []string {
	if hasArtifacts {
		return names
	}
	out := make([]string, 0, len(names))
	for _, n := range names {
		if artifactReadOnlyToolNames[n] {
			continue
		}
		out = append(out, n)
	}
	return out
}
