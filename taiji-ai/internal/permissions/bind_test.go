package permissions

import (
	"context"
	"errors"
	"testing"

	"github.com/coditary/taiji/internal/question"
	"github.com/coditary/taiji/internal/tools"
)

type echoTool struct{}

func (echoTool) Name() string        { return "future_tool" }
func (echoTool) Description() string { return "later" }
func (echoTool) Parameters() map[string]any {
	return map[string]any{"type": "object"}
}
func (echoTool) Run(ctx context.Context, args map[string]any) (string, error) {
	return "ran", nil
}

func TestBindBlocksUnknownToolUntilAllowed(t *testing.T) {
	reg := tools.NewRegistry()
	reg.Register(echoTool{})
	Bind(reg, nil)
	if _, err := reg.Run(context.Background(), "future_tool", `{"command":"echo hi"}`); err == nil {
		t.Fatal("expected ask")
	}
	Bind(reg, []Rule{{Action: "future_tool", Resource: "echo *", Effect: Allow}})
	out, err := reg.Run(context.Background(), "future_tool", `{"command":"echo hi","cwd":"/tmp"}`)
	if err != nil {
		t.Fatal(err)
	}
	if out.Text != "ran" {
		t.Fatalf("text %q", out.Text)
	}
	_, err = reg.Run(context.Background(), "future_tool", `{"command":"rm -rf /"}`)
	var denied *Denied
	if !errors.As(err, &denied) {
		t.Fatalf("got %v", err)
	}
}

type scriptedPrompter struct {
	answer string
}

func (p scriptedPrompter) Prompt(context.Context, question.Request) ([]question.Answer, error) {
	return []question.Answer{{p.answer}}, nil
}

func TestQuestionDeciderAllowsAndDenies(t *testing.T) {
	reg := tools.NewRegistry()
	reg.Register(echoTool{})
	Bind(reg, nil)
	allowCtx := WithQuestionDecider(context.Background(), question.NewService(scriptedPrompter{answer: "Allow"}), nil)
	if _, err := reg.Run(allowCtx, "future_tool", `{}`); err != nil {
		t.Fatal(err)
	}
	denyCtx := WithQuestionDecider(context.Background(), question.NewService(scriptedPrompter{answer: "Deny"}), nil)
	if _, err := reg.Run(denyCtx, "future_tool", `{}`); err == nil {
		t.Fatal("expected deny")
	}
}

func TestQuestionDeciderAllowAlwaysRemembersThisCall(t *testing.T) {
	reg := tools.NewRegistry()
	reg.Register(echoTool{})
	Bind(reg, nil)

	var remembered []string
	always := WithQuestionDecider(context.Background(), question.NewService(scriptedPrompter{answer: "Allow always"}), func(action, resource, effect string) {
		remembered = append(remembered, effect+" "+action+" "+resource)
	})
	if _, err := reg.Run(always, "future_tool", `{"name":"hallo"}`); err != nil {
		t.Fatal(err)
	}
	if len(remembered) != 1 || remembered[0] != "allow future_tool hallo" {
		t.Fatalf("remembered %#v", remembered)
	}

	once := WithQuestionDecider(context.Background(), question.NewService(scriptedPrompter{answer: "Allow"}), func(action, resource, effect string) {
		t.Fatalf("allow once remembered %s %s %s", effect, action, resource)
	})
	if _, err := reg.Run(once, "future_tool", `{"name":"hallo"}`); err != nil {
		t.Fatal(err)
	}

	denied := WithQuestionDecider(context.Background(), question.NewService(scriptedPrompter{answer: "Deny"}), func(action, resource, effect string) {
		t.Fatalf("deny remembered %s %s %s", effect, action, resource)
	})
	if _, err := reg.Run(denied, "future_tool", `{"name":"hallo"}`); err == nil {
		t.Fatal("expected deny")
	}
}

func TestQuestionDeciderDenyAlwaysRemembers(t *testing.T) {
	reg := tools.NewRegistry()
	reg.Register(echoTool{})
	Bind(reg, nil)

	var remembered []string
	ctx := WithQuestionDecider(context.Background(), question.NewService(scriptedPrompter{answer: "Deny always"}), func(action, resource, effect string) {
		remembered = append(remembered, effect+" "+action+" "+resource)
	})
	if _, err := reg.Run(ctx, "future_tool", `{"name":"hallo"}`); err == nil {
		t.Fatal("expected deny")
	}
	if len(remembered) != 1 || remembered[0] != "deny future_tool hallo" {
		t.Fatalf("remembered %#v, want deny future_tool hallo", remembered)
	}
}

func TestResourcesIgnoreSideArguments(t *testing.T) {
	got := Resources(map[string]any{"command": "git status --short", "cwd": "/tmp"})
	if len(got) != 1 || got[0] != "git status --short" {
		t.Fatalf("got %#v", got)
	}
	other := Resources(map[string]any{"note": "alpha", "title": "beta"})
	if len(other) != 2 || other[0] != "alpha" || other[1] != "beta" {
		t.Fatalf("got %#v", other)
	}
}

type targetTool struct{}

func (targetTool) Name() string { return "send_demo" }
func (targetTool) Description() string { return "demo" }
func (targetTool) Parameters() map[string]any { return map[string]any{"type": "object"} }
func (targetTool) Run(context.Context, map[string]any) (string, error) { return "ok", nil }
func (targetTool) PermissionAction() string { return "send_message" }
func (targetTool) PermissionResources(args map[string]any) []string {
	if s, ok := args["message"].(string); ok {
		return []string{s}
	}
	return nil
}
func (targetTool) PermissionTarget(args map[string]any) string {
	if s, ok := args["to"].(string); ok && s != "" {
		return "→ " + s
	}
	return ""
}

type capturingPrompter struct {
	req question.Request
}

func (p *capturingPrompter) Prompt(_ context.Context, req question.Request) ([]question.Answer, error) {
	p.req = req
	return []question.Answer{{"Allow"}}, nil
}

func TestQuestionDeciderPopulatesStructuredPermissionFields(t *testing.T) {
	reg := tools.NewRegistry()
	reg.Register(targetTool{})
	Bind(reg, nil)

	prompter := &capturingPrompter{}
	ctx := WithQuestionDecider(context.Background(), question.NewService(prompter), nil)
	if _, err := reg.Run(ctx, "send_demo", `{"to":"Taiji:1","message":"Hallo Welt"}`); err != nil {
		t.Fatal(err)
	}
	if len(prompter.req.Questions) != 1 {
		t.Fatalf("expected 1 question, got %d", len(prompter.req.Questions))
	}
	q := prompter.req.Questions[0]
	if q.Action != "send_message" || q.Resource != "Hallo Welt" || q.Target != "→ Taiji:1" {
		t.Fatalf("got action=%q resource=%q target=%q", q.Action, q.Resource, q.Target)
	}
}
