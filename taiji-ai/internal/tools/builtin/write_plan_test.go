package builtin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coditary/taiji/internal/session"
)

func TestWritePlanPersistsStructuredArtifactAndTodos(t *testing.T) {
	root, ctx := useProjectWorkspace(t)
	sess, err := session.New(root, "plan-write", "dummy", "chat")
	if err != nil {
		t.Fatal(err)
	}
	sess.State.Settings.InteractionMode = "plan"
	ctx = session.WithActiveSession(ctx, sess)
	ctx = WithToolSessionID(ctx, sess.State.ID)

	out, err := (WritePlan{}).Run(ctx, map[string]any{
		"goal":         "add oauth login",
		"target_files": []any{"auth.go", "login.go"},
		"steps":        []any{"inspect auth", "add oauth handler"},
		"risks":        []any{"session fixation"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "add oauth login") {
		t.Fatalf("write_plan output=%q", out)
	}
	if sess.State.Plan == nil || sess.State.Plan.Goal != "add oauth login" {
		t.Fatalf("session plan=%+v", sess.State.Plan)
	}
	planPath := filepath.Join(root, ".taiji", "plans", sess.State.ID+".md")
	raw, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "add oauth handler") {
		t.Fatalf("plan file=%s", raw)
	}
	todos := ListTodos(sess.State.ID)
	if len(todos) < 2 {
		t.Fatalf("todos=%+v", todos)
	}
}

func TestWritePlanRejectsRepoSourceWritesAndEmptyGoal(t *testing.T) {
	root, ctx := useProjectWorkspace(t)
	sess, err := session.New(root, "plan-write-2", "dummy", "chat")
	if err != nil {
		t.Fatal(err)
	}
	ctx = session.WithActiveSession(ctx, sess)

	_, err = (WritePlan{}).Run(ctx, map[string]any{
		"goal":  "",
		"steps": []any{"noop"},
	})
	if err == nil {
		t.Fatal("empty goal must fail")
	}

	src := filepath.Join(root, "main.go")
	if err := os.WriteFile(src, []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = (WritePlan{}).Run(ctx, map[string]any{
		"goal":  "touch sources",
		"path":  src,
		"steps": []any{"overwrite main"},
	})
	if err == nil {
		t.Fatal("write_plan must not accept an arbitrary repo path")
	}
	raw, _ := os.ReadFile(src)
	if string(raw) != "package main\n" {
		t.Fatalf("source file mutated: %q", raw)
	}
}

func TestWritePlanKeepsADifferentGoalAndSteps(t *testing.T) {
	root, ctx := useProjectWorkspace(t)
	sess, err := session.New(root, "plan-write-3", "dummy", "chat")
	if err != nil {
		t.Fatal(err)
	}
	ctx = session.WithActiveSession(ctx, sess)
	ctx = WithToolSessionID(ctx, sess.State.ID)

	_, err = (WritePlan{}).Run(ctx, map[string]any{
		"goal":  "retry failed invoices",
		"steps": []any{"read billing queue", "patch retry policy"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if sess.State.Plan == nil || sess.State.Plan.Goal != "retry failed invoices" {
		t.Fatalf("plan=%+v", sess.State.Plan)
	}
	if len(sess.State.Plan.Steps) != 2 || sess.State.Plan.Steps[1] != "patch retry policy" {
		t.Fatalf("steps=%v", sess.State.Plan.Steps)
	}
}
