package permissions

import (
	"context"
	"strings"

	"github.com/coditary/taiji/internal/question"
	"github.com/coditary/taiji/internal/tools"
)

type actionSource interface {
	PermissionAction() string
}

type resourceSource interface {
	PermissionResources(args map[string]any) []string
}

// Bind installs the permission gate on a tool registry.
// Every later tool, including ones registered after this call, is checked in Run.
func Bind(reg *tools.Registry, extra []Rule) {
	if reg == nil {
		return
	}
	engine := Engine{Rules: append(Baseline(), extra...)}
	reg.SetPermission(func(ctx context.Context, tool string, args map[string]any) error {
		action := tool
		resources := Resources(args)
		if t, ok := reg.Get(tool); ok && t != nil {
			if src, ok := t.(actionSource); ok {
				if name := strings.TrimSpace(src.PermissionAction()); name != "" {
					action = name
				}
			}
			if src, ok := t.(resourceSource); ok {
				if custom := src.PermissionResources(args); len(custom) > 0 {
					resources = custom
				}
			}
		}
		return Check(ctx, engine, action, resources)
	})
}

// WithQuestionDecider turns ask results into a user prompt.
// Allow permits this call. Allow always permits it and calls remember so the
// same action and resource can be stored. Any other answer, or a dismissed prompt, denies the call.
func WithQuestionDecider(ctx context.Context, svc *question.Service, remember func(action, resource string)) context.Context {
	if svc == nil {
		return ctx
	}
	return WithDecider(ctx, func(ctx context.Context, action, resource string) (bool, error) {
		custom := false
		answers, err := svc.Ask(ctx, question.AskInput{
			SessionID: question.SessionIDFrom(ctx),
			Tool:      &question.ToolRef{CallID: question.ToolCallIDFrom(ctx)},
			Questions: []question.Info{{
				Header:   "Permission",
				Question: "Allow " + action + " to use " + resource + "?",
				Options: []question.Option{
					{ID: "allow", Label: "Allow"},
					{ID: "allow_always", Label: "Allow always"},
					{ID: "deny", Label: "Deny"},
				},
				Custom: &custom,
			}},
		})
		if err != nil {
			return false, err
		}
		if len(answers) == 0 || len(answers[0]) == 0 {
			return false, nil
		}
		switch strings.ToLower(strings.TrimSpace(answers[0][0])) {
		case "allow":
			return true, nil
		case "allow always":
			if remember != nil {
				remember(action, resource)
			}
			return true, nil
		default:
			return false, nil
		}
	})
}
