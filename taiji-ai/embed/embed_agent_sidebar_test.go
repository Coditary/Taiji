package main

import (
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/tools/builtin"
)

func TestBuildAgentSidebarSnapshotScopesAllPanels(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TAIJI_WORK_DIR", dir)
	sess, err := session.New(dir, "sidebar-test", "root-model", "goal")
	if err != nil {
		t.Fatalf("session.New: %v", err)
	}
	sess.State.Settings.Model = "root-model"
	sess.State.Settings.PrimaryAgentID = "Taiji"
	if err := sess.State.Settings.SetAgentStateValue("Taiji", "status", "orchestrating"); err != nil {
		t.Fatal(err)
	}
	sess.State.Messages = []provider.Message{
		{Role: provider.RoleUser, Content: "root prompt"},
		{Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{{ID: "r1", Name: "shell", Args: "{}"}}},
		{Role: provider.RoleTool, ToolCallID: "r1", Content: "ok"},
	}

	sub := sess.State.Settings.OpenSubAgentWithOptions(session.SubAgentOpenOptions{
		Persona:       "Researcher",
		ParentID:      "Taiji",
		Persistent:    true,
		ExecutionMode: session.SubAgentModeAsync,
		ContextMode:   session.SubAgentContextClean,
		ToolsAllow:    []string{"read_file", "grep"},
		Model:         "sub-model",
		SystemPrompt:  "Subagent system.",
	})
	if err := sess.State.Settings.SetAgentStateValue(sub.ID, "mode", "deep"); err != nil {
		t.Fatal(err)
	}
	sess.State.Settings.KeepSubAgent(sub.ID, []provider.Message{
		{Role: provider.RoleUser, Content: "find bug"},
		{Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{{ID: "s1", Name: "read_file", Args: `{}`}}},
		{Role: provider.RoleTool, ToolCallID: "s1", Content: "line 1"},
		{Role: provider.RoleAssistant, Content: "done"},
	})

	if _, err := (builtin.TodoPlanTool{}).Run(builtin.WithToolSessionID(t.Context(), sess.State.ID), map[string]any{
		"action": "set",
		"items":  []any{map[string]any{"id": "1", "task": "Root todo", "status": "in_progress"}},
	}); err != nil {
		t.Fatal(err)
	}
	subScope := session.AgentTodoScopeID(sess.State.ID, sub.ID)
	if _, err := (builtin.TodoPlanTool{}).Run(builtin.WithToolSessionID(t.Context(), subScope), map[string]any{
		"action": "set",
		"items":  []any{map[string]any{"id": "1", "task": "Sub todo", "status": "pending"}},
	}); err != nil {
		t.Fatal(err)
	}

	h := &runtimeHandle{
		session: sess,
		cfg:     &taijicfg.Config{Root: dir},
		workDir: dir,
		rtReady: true,
	}

	rootSnap := buildAgentSidebarSnapshot(h, "Taiji")
	if !rootSnap.IsRoot {
		t.Fatalf("expected root snap.IsRoot=true, got %+v", rootSnap)
	}
	if rootSnap.ToolCounts["shell"] != 1 || rootSnap.ToolCounts["read_file"] != 0 {
		t.Fatalf("unexpected root tool counts: %+v", rootSnap.ToolCounts)
	}
	if rootSnap.Todos != "[>] Root todo" {
		t.Fatalf("unexpected root todos: %q", rootSnap.Todos)
	}
	if rootSnap.ActorState != "status: orchestrating" {
		t.Fatalf("unexpected root actor state: %q", rootSnap.ActorState)
	}

	subSnap := buildAgentSidebarSnapshot(h, sub.ID)
	if subSnap.IsRoot {
		t.Fatalf("expected subagent snap.IsRoot=false, got %+v", subSnap)
	}
	if subSnap.Model != "sub-model" {
		t.Fatalf("expected sub-model, got %q", subSnap.Model)
	}
	if subSnap.ToolCounts["read_file"] != 1 || subSnap.ToolCounts["shell"] != 0 {
		t.Fatalf("unexpected subagent tool counts: %+v", subSnap.ToolCounts)
	}
	if subSnap.Todos != "[ ] Sub todo" {
		t.Fatalf("unexpected subagent todos: %q", subSnap.Todos)
	}
	if subSnap.ActorState != "mode: deep" {
		t.Fatalf("unexpected subagent actor state: %q", subSnap.ActorState)
	}
	if len(subSnap.ToolsAvailable) != 2 || subSnap.ToolsAvailable[0] != "grep" || subSnap.ToolsAvailable[1] != "read_file" {
		t.Fatalf("unexpected subagent tools_available: %+v", subSnap.ToolsAvailable)
	}
	if len(subSnap.Decisions) != 0 || len(subSnap.SkillsAvailable) != 0 {
		t.Fatalf("expected subagent to omit root decisions/skills_available: %+v", subSnap)
	}
}
