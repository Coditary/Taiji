package agent

import (
	"github.com/coditary/taiji/internal/artifacts"
	"github.com/coditary/taiji/internal/provider"
)

var artifactDynamicReadToolNames = map[string]bool{
	"artifact_list": true,
	"artifact_read": true,
}

// filterArtifactTools hides artifact_list and artifact_read whenever no artifact
// exists yet, while keeping artifact_create registered and discoverable via tool_search.
func filterArtifactTools(defs []provider.ToolDef, svc *artifacts.Service) []provider.ToolDef {
	if svc != nil && svc.HasArtifacts() {
		return defs
	}
	out := make([]provider.ToolDef, 0, len(defs))
	for _, d := range defs {
		if artifactDynamicReadToolNames[d.Name] {
			continue
		}
		out = append(out, d)
	}
	return out
}
