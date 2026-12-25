package builtin

import (
	"fmt"
	"strings"
)

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

func (MemoryRecall) PermissionResources(args map[string]any) []string {
	if q := strings.TrimSpace(stringArg(args, "query")); q != "" {
		return []string{q}
	}
	return nil
}

func (MemoryRecall) PermissionTarget(args map[string]any) string {
	return strings.TrimSpace(stringArg(args, "kind"))
}

func (MemoryRemember) PermissionResources(args map[string]any) []string {
	if text := firstNonEmpty(memoryRecallTextArg(args), memoryVerifiedFixArg(args), stringArg(args, "title"), stringArg(args, "kind")); text != "" {
		return []string{text}
	}
	return nil
}

func (MemoryRemember) PermissionTarget(args map[string]any) string {
	return strings.TrimSpace(stringArg(args, "kind"))
}

func (MemoryRevise) PermissionResources(args map[string]any) []string {
	if text := firstNonEmpty(stringArg(args, "revision_note"), memoryRecallTextArg(args), memoryVerifiedFixArg(args), stringArg(args, "id")); text != "" {
		return []string{text}
	}
	return nil
}

func (MemoryRevise) PermissionTarget(args map[string]any) string {
	return strings.TrimSpace(stringArg(args, "id"))
}

func (RememberInPack) PermissionResources(args map[string]any) []string {
	if text := firstNonEmpty(stringArg(args, "content"), stringArg(args, "node_name")); text != "" {
		return []string{text}
	}
	return nil
}

func (RememberInPack) PermissionTarget(args map[string]any) string {
	pack := strings.TrimSpace(stringArg(args, "pack_name"))
	node := strings.TrimSpace(stringArg(args, "node_name"))
	if pack != "" && node != "" {
		return pack + "/" + node
	}
	return firstNonEmpty(pack, node)
}

func (UpdateActorState) PermissionResources(args map[string]any) []string {
	key := strings.TrimSpace(stringArg(args, "key"))
	value := strings.TrimSpace(stringArg(args, "value"))
	if key != "" && value != "" {
		return []string{key + " = " + value}
	}
	if text := firstNonEmpty(key, value); text != "" {
		return []string{text}
	}
	return nil
}

func (UpdateActorState) PermissionTarget(args map[string]any) string {
	return strings.TrimSpace(stringArg(args, "agent_id"))
}

func (CreateGoal) PermissionResources(args map[string]any) []string {
	if obj := strings.TrimSpace(stringArg(args, "objective")); obj != "" {
		return []string{obj}
	}
	return nil
}

func (UpdateGoal) PermissionResources(args map[string]any) []string {
	if status := strings.TrimSpace(stringArg(args, "status")); status != "" {
		return []string{status}
	}
	return nil
}

func (InvokeSkill) PermissionResources(args map[string]any) []string {
	if single := strings.TrimSpace(stringArg(args, "name")); single != "" {
		return []string{single}
	}
	if names := stringSliceArg(args["names"]); len(names) > 0 {
		return []string{strings.Join(names, ", ")}
	}
	return nil
}

func (DecisionRemember) PermissionResources(args map[string]any) []string {
	if text := firstNonEmpty(stringArg(args, "description"), stringArg(args, "name")); text != "" {
		return []string{text}
	}
	return nil
}

func (DecisionRemember) PermissionTarget(args map[string]any) string {
	return strings.TrimSpace(stringArg(args, "name"))
}

func (Decide) PermissionResources(args map[string]any) []string {
	if text := firstNonEmpty(stringArg(args, "state"), stringArg(args, "text"), stringArg(args, "profile")); text != "" {
		return []string{text}
	}
	return nil
}

func (Decide) PermissionTarget(args map[string]any) string {
	return firstNonEmpty(stringArg(args, "profile"), stringArg(args, "name"), stringArg(args, "decision"), stringArg(args, "save_as"))
}

func (GenerateImage) PermissionResources(args map[string]any) []string {
	if prompt := strings.TrimSpace(stringArg(args, "prompt")); prompt != "" {
		return []string{prompt}
	}
	return nil
}

func (CreateChatTool) PermissionResources(args map[string]any) []string {
	if text := firstNonEmpty(stringArg(args, "description"), stringArg(args, "name")); text != "" {
		return []string{text}
	}
	return nil
}

func (CreateChatTool) PermissionTarget(args map[string]any) string {
	name := strings.TrimSpace(stringArg(args, "name"))
	lang := strings.TrimSpace(stringArg(args, "language"))
	if name != "" && lang != "" {
		return name + " · " + lang
	}
	return firstNonEmpty(name, lang)
}

func (BgProcess) PermissionResources(args map[string]any) []string {
	action := strings.ToLower(strings.TrimSpace(stringArg(args, "action")))
	if cmd := strings.TrimSpace(stringArg(args, "command")); cmd != "" {
		return []string{cmd}
	}
	if jobID := strings.TrimSpace(stringArg(args, "job_id")); jobID != "" {
		if action != "" {
			return []string{action + " " + jobID}
		}
		return []string{jobID}
	}
	if action != "" {
		return []string{action}
	}
	return nil
}

func (BgProcess) PermissionTarget(args map[string]any) string {
	return strings.TrimSpace(stringArg(args, "cwd"))
}

func (RunTests) PermissionResources(args map[string]any) []string {
	pkg := firstNonEmpty(stringArg(args, "pkg"), "./...")
	if run := strings.TrimSpace(stringArg(args, "run")); run != "" {
		return []string{pkg + " -run " + run}
	}
	return []string{pkg}
}

func (BatchEdit) PermissionResources(args map[string]any) []string {
	list, ok := args["files"].([]any)
	if !ok || len(list) == 0 {
		return nil
	}
	var paths []string
	for _, item := range list {
		if m, ok := item.(map[string]any); ok {
			if p := strings.TrimSpace(stringArg(m, "path")); p != "" {
				paths = append(paths, p)
			}
		}
	}
	if len(paths) == 0 {
		return nil
	}
	return []string{strings.Join(paths, ", ")}
}

func (EditNotebook) PermissionResources(args map[string]any) []string {
	if nb := strings.TrimSpace(stringArg(args, "target_notebook")); nb != "" {
		return []string{nb}
	}
	return nil
}

func (RAGIndex) PermissionResources(args map[string]any) []string {
	if paths := stringSliceArg(args["paths"]); len(paths) > 0 {
		return []string{strings.Join(paths, ", ")}
	}
	return nil
}

func (RAGIndex) PermissionTarget(args map[string]any) string {
	return strings.TrimSpace(stringArg(args, "collection"))
}

func (ManageFile) PermissionResources(args map[string]any) []string {
	action := strings.TrimSpace(stringArg(args, "action"))
	path := strings.TrimSpace(stringArg(args, "path"))
	dest := strings.TrimSpace(stringArg(args, "dest"))
	if path == "" {
		return nil
	}
	if dest != "" {
		if action != "" {
			return []string{action + " " + path + " → " + dest}
		}
		return []string{path + " → " + dest}
	}
	if action != "" {
		return []string{action + " " + path}
	}
	return []string{path}
}

func (SymbolLookup) PermissionResources(args map[string]any) []string {
	if text := firstNonEmpty(stringArg(args, "symbol"), stringArg(args, "path")); text != "" {
		return []string{text}
	}
	return nil
}

func (SymbolLookup) PermissionTarget(args map[string]any) string {
	return strings.TrimSpace(stringArg(args, "action"))
}

func (GitInspect) PermissionResources(args map[string]any) []string {
	action := strings.TrimSpace(stringArg(args, "action"))
	detail := firstNonEmpty(stringArg(args, "path"), stringArg(args, "commit"))
	if action != "" && detail != "" {
		return []string{action + " " + detail}
	}
	if text := firstNonEmpty(action, detail); text != "" {
		return []string{text}
	}
	return nil
}

func (WorkspaceCheckpoint) PermissionResources(args map[string]any) []string {
	if text := firstNonEmpty(stringArg(args, "label"), stringArg(args, "checkpoint_id"), stringArg(args, "path"), stringArg(args, "action")); text != "" {
		return []string{text}
	}
	return nil
}

func (WorkspaceCheckpoint) PermissionTarget(args map[string]any) string {
	return strings.TrimSpace(stringArg(args, "action"))
}

func (TodoPlanTool) PermissionResources(args map[string]any) []string {
	action := strings.TrimSpace(stringArg(args, "action"))
	if items, ok := args["items"].([]any); ok && len(items) > 0 {
		if action != "" {
			return []string{fmt.Sprintf("%s (%d items)", action, len(items))}
		}
		return []string{fmt.Sprintf("%d items", len(items))}
	}
	if action != "" {
		return []string{action}
	}
	return nil
}

func (Await) PermissionResources(args map[string]any) []string {
	if id := strings.TrimSpace(stringArg(args, "job_id")); id != "" {
		return []string{id}
	}
	return nil
}

func (SwitchAgentMode) PermissionResources(args map[string]any) []string {
	if mode := strings.TrimSpace(stringArg(args, "mode")); mode != "" {
		return []string{mode}
	}
	return nil
}

func (SetActiveBranch) PermissionResources(args map[string]any) []string {
	if branch := strings.TrimSpace(stringArg(args, "branch")); branch != "" {
		return []string{branch}
	}
	return nil
}
