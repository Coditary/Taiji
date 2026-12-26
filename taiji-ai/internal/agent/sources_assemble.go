package agent

import (
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/sources"
)

var sourceToolNames = map[string]bool{
	"source_list":   true,
	"source_search": true,
	"source_read":   true,
}

// filterSourceTools hides source_list, source_search, and source_read whenever
// no active project source exists.
func filterSourceTools(defs []provider.ToolDef, svc *sources.Service) []provider.ToolDef {
	if svc != nil && svc.HasActiveSources() {
		return defs
	}
	out := make([]provider.ToolDef, 0, len(defs))
	for _, d := range defs {
		if sourceToolNames[d.Name] {
			continue
		}
		out = append(out, d)
	}
	return out
}

func runSourcesAssembly(svc *sources.Service) string {
	if svc == nil || !svc.HasActiveSources() {
		return ""
	}
	return svc.AssemblePrompt(0)
}
