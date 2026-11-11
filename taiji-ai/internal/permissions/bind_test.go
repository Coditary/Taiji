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
	allowCtx := WithQuestionDecider(context.Background(), question.NewService(scriptedPrompter{answer: "Allow"}))
	if _, err := reg.Run(allowCtx, "future_tool", `{}`); err != nil {
		t.Fatal(err)
	}
	denyCtx := WithQuestionDecider(context.Background(), question.NewService(scriptedPrompter{answer: "Deny"}))
	if _, err := reg.Run(denyCtx, "future_tool", `{}`); err == nil {
		t.Fatal("expected deny")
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
