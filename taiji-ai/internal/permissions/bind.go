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

type targetSource interface {
	PermissionTarget(args map[string]any) string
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
			if src, ok := t.(targetSource); ok {
				ctx = withTarget(ctx, src.PermissionTarget(args))
			}
		}
		return Check(ctx, engine, action, resources)
	})
}

// WithQuestionDecider turns ask results into a user prompt.
// Allow permits this call. Allow always permits it and remembers an allow rule.
// Deny refuses this call. Deny always refuses it and remembers a deny rule.
// Any other answer, or a dismissed prompt, denies the call.
func WithQuestionDecider(ctx context.Context, svc *question.Service, remember func(action, resource, effect string)) context.Context {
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
				Action:   action,
				Resource: resource,
				Target:   targetFrom(ctx),
				Options: []question.Option{
					{ID: "allow", Label: "Allow"},
					{ID: "allow_always", Label: "Allow always"},
					{ID: "deny", Label: "Deny"},
					{ID: "deny_always", Label: "Deny always"},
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
		case "allow always", "allow_always":
			if remember != nil {
				remember(action, resource, "allow")
			}
			return true, nil
		case "deny always", "deny_always":
			if remember != nil {
				remember(action, resource, "deny")
			}
			return false, nil
		default:
			return false, nil
		}
	})
}
