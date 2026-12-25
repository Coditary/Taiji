package builtin

import (
	"testing"
)

func TestPermissionResourcesAndTargetsForAllTools(t *testing.T) {
	t.Run("memory_remember prefers content over kind and exposes kind as target", func(t *testing.T) {
		got := (MemoryRemember{}).PermissionResources(map[string]any{
			"kind":        "insight",
			"recall_text": "User wants to test permission prompts with memory",
		})
		if len(got) != 1 || got[0] != "User wants to test permission prompts with memory" {
			t.Fatalf("resources = %#v", got)
		}
		target := (MemoryRemember{}).PermissionTarget(map[string]any{"kind": "insight"})
		if target != "insight" {
			t.Fatalf("target = %q, want insight", target)
		}
	})

	t.Run("memory_recall uses query and kind", func(t *testing.T) {
		got := (MemoryRecall{}).PermissionResources(map[string]any{"kind": "preference", "query": "editor font"})
		if len(got) != 1 || got[0] != "editor font" {
			t.Fatalf("resources = %#v", got)
		}
		if target := (MemoryRecall{}).PermissionTarget(map[string]any{"kind": "preference"}); target != "preference" {
			t.Fatalf("target = %q", target)
		}
	})

	t.Run("memory_revise uses note/content and id", func(t *testing.T) {
		got := (MemoryRevise{}).PermissionResources(map[string]any{"id": "mem-1", "revision_note": "updated fix"})
		if len(got) != 1 || got[0] != "updated fix" {
			t.Fatalf("resources = %#v", got)
		}
		if target := (MemoryRevise{}).PermissionTarget(map[string]any{"id": "mem-1"}); target != "mem-1" {
			t.Fatalf("target = %q", target)
		}
	})

	t.Run("remember_in_pack uses content and pack/node target", func(t *testing.T) {
		got := (RememberInPack{}).PermissionResources(map[string]any{
			"pack_name": "world", "node_name": "lore/tavern", "content": "The tavern closes at midnight.",
		})
		if len(got) != 1 || got[0] != "The tavern closes at midnight." {
			t.Fatalf("resources = %#v", got)
		}
		target := (RememberInPack{}).PermissionTarget(map[string]any{"pack_name": "world", "node_name": "lore/tavern"})
		if target != "world/lore/tavern" {
			t.Fatalf("target = %q", target)
		}
	})

	t.Run("update_actor_state shows key=value and optional agent_id", func(t *testing.T) {
		got := (UpdateActorState{}).PermissionResources(map[string]any{"agent_id": "Researcher:1", "key": "mode", "value": "deep"})
		if len(got) != 1 || got[0] != "mode = deep" {
			t.Fatalf("resources = %#v", got)
		}
		if target := (UpdateActorState{}).PermissionTarget(map[string]any{"agent_id": "Researcher:1"}); target != "Researcher:1" {
			t.Fatalf("target = %q", target)
		}
	})

	t.Run("batch_edit lists file paths", func(t *testing.T) {
		got := (BatchEdit{}).PermissionResources(map[string]any{
			"files": []any{
				map[string]any{"path": "a.go"},
				map[string]any{"path": "b.go"},
			},
		})
		if len(got) != 1 || got[0] != "a.go, b.go" {
			t.Fatalf("resources = %#v", got)
		}
	})

	t.Run("rag_index joins paths", func(t *testing.T) {
		got := (RAGIndex{}).PermissionResources(map[string]any{"paths": []any{"docs/", "README.md"}, "collection": "main"})
		if len(got) != 1 || got[0] != "docs/, README.md" {
			t.Fatalf("resources = %#v", got)
		}
		if target := (RAGIndex{}).PermissionTarget(map[string]any{"collection": "main"}); target != "main" {
			t.Fatalf("target = %q", target)
		}
	})

	t.Run("bg_process shows command or action+job_id and cwd", func(t *testing.T) {
		start := (BgProcess{}).PermissionResources(map[string]any{"action": "start", "command": "npm run dev", "cwd": "/app"})
		if len(start) != 1 || start[0] != "npm run dev" {
			t.Fatalf("start = %#v", start)
		}
		if target := (BgProcess{}).PermissionTarget(map[string]any{"cwd": "/app"}); target != "/app" {
			t.Fatalf("target = %q", target)
		}
		kill := (BgProcess{}).PermissionResources(map[string]any{"action": "kill", "job_id": "job-42"})
		if len(kill) != 1 || kill[0] != "kill job-42" {
			t.Fatalf("kill = %#v", kill)
		}
	})

	t.Run("other builtin tools expose specific payloads", func(t *testing.T) {
		cases := []struct {
			name string
			got  []string
			want string
		}{
			{"edit_notebook", (EditNotebook{}).PermissionResources(map[string]any{"target_notebook": "nb.ipynb"}), "nb.ipynb"},
			{"invoke_skill", (InvokeSkill{}).PermissionResources(map[string]any{"names": []any{"review", "hallo"}}), "review, hallo"},
			{"decision_remember", (DecisionRemember{}).PermissionResources(map[string]any{"name": "route", "description": "Classify ticket"}), "Classify ticket"},
			{"decide", (Decide{}).PermissionResources(map[string]any{"profile": "route", "state": "user is angry"}), "user is angry"},
			{"generate_image", (GenerateImage{}).PermissionResources(map[string]any{"prompt": "a neon fox"}), "a neon fox"},
			{"create_chat_tool", (CreateChatTool{}).PermissionResources(map[string]any{"name": "calc", "description": "Math helper"}), "Math helper"},
			{"run_tests", (RunTests{}).PermissionResources(map[string]any{"pkg": "./internal/agent"}), "./internal/agent"},
			{"create_goal", (CreateGoal{}).PermissionResources(map[string]any{"objective": "ship v2"}), "ship v2"},
			{"update_goal", (UpdateGoal{}).PermissionResources(map[string]any{"status": "complete"}), "complete"},
			{"manage_file", (ManageFile{}).PermissionResources(map[string]any{"action": "move", "path": "a.txt", "dest": "b.txt"}), "move a.txt → b.txt"},
			{"symbol_lookup", (SymbolLookup{}).PermissionResources(map[string]any{"action": "def", "symbol": "ChatApp"}), "ChatApp"},
			{"git_inspect", (GitInspect{}).PermissionResources(map[string]any{"action": "blame", "path": "main.go"}), "blame main.go"},
			{"workspace_checkpoint", (WorkspaceCheckpoint{}).PermissionResources(map[string]any{"action": "create", "label": "before-refactor"}), "before-refactor"},
			{"todo_plan", (TodoPlanTool{}).PermissionResources(map[string]any{"action": "set", "items": []any{map[string]any{"id": "1"}}}), "set (1 items)"},
			{"await", (Await{}).PermissionResources(map[string]any{"job_id": "job-7"}), "job-7"},
			{"switch_agent_mode", (SwitchAgentMode{}).PermissionResources(map[string]any{"mode": "plan"}), "plan"},
			{"set_active_branch", (SetActiveBranch{}).PermissionResources(map[string]any{"branch": "feat/ui"}), "feat/ui"},
		}
		for _, tc := range cases {
			if len(tc.got) != 1 || tc.got[0] != tc.want {
				t.Errorf("%s: got %#v, want %q", tc.name, tc.got, tc.want)
			}
		}
	})
}
