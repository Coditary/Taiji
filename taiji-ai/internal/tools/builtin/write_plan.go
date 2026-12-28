package builtin

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/coditary/taiji/internal/session"
)

// WritePlan persists a structured implementation plan for the current session.
type WritePlan struct{}

func (WritePlan) Name() string { return "write_plan" }

func (WritePlan) Description() string {
	return "Save a reviewable implementation plan for the current session. Writes only under .taiji/plans/ and updates session TODOS. Do not use this to edit repository source files."
}

func (WritePlan) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"goal": map[string]any{
				"type":        "string",
				"description": "Plan goal",
			},
			"target_files": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string"},
				"description": "Files the later implementation is expected to touch",
			},
			"steps": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string"},
				"description": "Ordered implementation steps",
			},
			"risks": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string"},
				"description": "Risks and edge cases",
			},
			"markdown": map[string]any{
				"type":        "string",
				"description": "Optional full plan markdown",
			},
			"decision_profile": map[string]any{
				"type":        "string",
				"description": "Active decision profile to carry into execution",
			},
		},
		"required": []string{"goal"},
	}
}

func (WritePlan) Run(ctx context.Context, args map[string]any) (string, error) {
	if path := strings.TrimSpace(stringArg(args, "path")); path != "" {
		return "", fmt.Errorf("write_plan cannot write repository path %q; plans are stored under .taiji/plans/", path)
	}
	goal := strings.TrimSpace(stringArg(args, "goal"))
	if goal == "" {
		return "", fmt.Errorf("goal is required")
	}
	sess, ok := session.ActiveSessionFrom(ctx)
	if !ok || sess == nil {
		return "", fmt.Errorf("no active session")
	}
	plan := &session.PlanArtifact{
		Goal:            goal,
		TargetFiles:     stringSliceArg(args["target_files"]),
		Steps:           stringSliceArg(args["steps"]),
		Risks:           stringSliceArg(args["risks"]),
		Markdown:        strings.TrimSpace(stringArg(args, "markdown")),
		DecisionProfile: strings.TrimSpace(stringArg(args, "decision_profile")),
	}
	if plan.Markdown == "" {
		plan.Markdown = formatPlanMarkdown(plan)
	}
	sess.State.Plan = plan
	if err := persistPlanFiles(ctx, sess, plan); err != nil {
		return "", err
	}
	if err := sess.Save(); err != nil {
		return "", err
	}
	sessionID := ToolSessionIDFrom(ctx)
	if sessionID == "" {
		sessionID = sess.State.ID
	}
	if len(plan.Steps) > 0 {
		items := make([]todoItem, 0, len(plan.Steps))
		for i, step := range plan.Steps {
			items = append(items, todoItem{
				ID:     fmt.Sprintf("plan-%d", i+1),
				Task:   step,
				Status: todoPending,
			})
		}
		if _, err := DefaultTodoManager().Set(sessionID, items); err != nil {
			return "", err
		}
	}
	return "saved plan for " + goal + "\n" + plan.Markdown, nil
}

func formatPlanMarkdown(plan *session.PlanArtifact) string {
	var b strings.Builder
	b.WriteString("# ")
	b.WriteString(plan.Goal)
	b.WriteString("\n")
	if len(plan.TargetFiles) > 0 {
		b.WriteString("\n## Target files\n")
		for _, f := range plan.TargetFiles {
			b.WriteString("- ")
			b.WriteString(f)
			b.WriteString("\n")
		}
	}
	if len(plan.Steps) > 0 {
		b.WriteString("\n## Steps\n")
		for i, step := range plan.Steps {
			b.WriteString(fmt.Sprintf("%d. %s\n", i+1, step))
		}
	}
	if len(plan.Risks) > 0 {
		b.WriteString("\n## Risks\n")
		for _, risk := range plan.Risks {
			b.WriteString("- ")
			b.WriteString(risk)
			b.WriteString("\n")
		}
	}
	return strings.TrimSpace(b.String())
}

func persistPlanFiles(ctx context.Context, sess *session.Session, plan *session.PlanArtifact) error {
	root := workspaceProjectRootCtx(ctx)
	if root == "" || root == "." {
		if sess != nil && sess.Dir != "" {
			root = filepath.Dir(filepath.Dir(sess.Dir))
		}
	}
	if root == "" {
		return fmt.Errorf("workspace root unavailable")
	}
	dir := filepath.Join(root, ".taiji", "plans")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	id := "plan"
	if sess != nil && strings.TrimSpace(sess.State.ID) != "" {
		id = sess.State.ID
	}
	if err := os.WriteFile(filepath.Join(dir, id+".md"), []byte(plan.Markdown+"\n"), 0o644); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(plan, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, id+".json"), raw, 0o644)
}
