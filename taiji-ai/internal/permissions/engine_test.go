package permissions

import (
	"context"
	"errors"
	"testing"
)

func TestResolveLastRuleWins(t *testing.T) {
	e := Engine{Rules: []Rule{
		{Action: "shell", Resource: "*", Effect: Deny},
		{Action: "shell", Resource: "git status *", Effect: Allow},
		{Action: "shell", Resource: "git push *", Effect: Deny},
	}}
	if got := e.Resolve("shell", "git status --short"); got != Allow {
		t.Fatalf("status: got %q", got)
	}
	if got := e.Resolve("shell", "git push origin main"); got != Deny {
		t.Fatalf("push: got %q", got)
	}
}

func TestResolveDifferentActions(t *testing.T) {
	e := Engine{Rules: []Rule{
		{Action: "*", Resource: "*", Effect: Deny},
		{Action: "read_file", Resource: "*", Effect: Allow},
		{Action: "read_file", Resource: "*.env", Effect: Ask},
	}}
	if got := e.Resolve("read_file", "main.go"); got != Allow {
		t.Fatalf("main.go: got %q", got)
	}
	if got := e.Resolve("read_file", ".env"); got != Ask {
		t.Fatalf(".env: got %q", got)
	}
	if got := e.Resolve("write_file", "main.go"); got != Deny {
		t.Fatalf("write: got %q", got)
	}
}

func TestResolveNestedEnvPaths(t *testing.T) {
	e := Engine{Rules: Baseline()}
	if got := e.Resolve("read_file", "config/.env"); got != Ask {
		t.Fatalf("config/.env: got %q", got)
	}
	if got := e.Resolve("read_file", "src/app/.env.local"); got != Ask {
		t.Fatalf("nested env.local: got %q", got)
	}
	if got := e.Resolve("read_file", "src/main.go"); got != Allow {
		t.Fatalf("main.go: got %q", got)
	}
}

func TestResolveCommandStarCrossesSlashes(t *testing.T) {
	e := Engine{Rules: []Rule{
		{Action: "shell", Resource: "*", Effect: Deny},
		{Action: "shell", Resource: "git status *", Effect: Allow},
	}}
	if got := e.Resolve("shell", "git status src/main.go"); got != Allow {
		t.Fatalf("status path: got %q", got)
	}
	if got := e.Resolve("shell", "git push origin"); got != Deny {
		t.Fatalf("push: got %q", got)
	}
}

func TestResourcesPreferCommandOverPattern(t *testing.T) {
	got := Resources(map[string]any{"path": "main.go", "pattern": "foo.env"})
	if len(got) != 1 || got[0] != "main.go" {
		t.Fatalf("got %#v", got)
	}
	onlyPattern := Resources(map[string]any{"pattern": "foo.env"})
	if len(onlyPattern) != 1 || onlyPattern[0] != "foo.env" {
		t.Fatalf("pattern %#v", onlyPattern)
	}
}

func TestCheckAskWithoutDecider(t *testing.T) {
	e := Engine{}
	err := Check(context.Background(), e, "future_tool", []string{"*"})
	if err == nil {
		t.Fatal("expected ask to block without a decider")
	}
	var denied *Denied
	if !errors.As(err, &denied) || denied.Effect != Ask {
		t.Fatalf("got %#v", err)
	}
}

func TestCheckDeciderAllowsOneResource(t *testing.T) {
	e := Engine{Rules: []Rule{
		{Action: "shell", Resource: "*", Effect: Ask},
		{Action: "shell", Resource: "git push *", Effect: Deny},
	}}
	ctx := WithDecider(context.Background(), func(ctx context.Context, action, resource string) (bool, error) {
		if action == "shell" && resource == "go test ./..." {
			return true, nil
		}
		return false, nil
	})
	if err := Check(ctx, e, "shell", []string{"go test ./..."}); err != nil {
		t.Fatal(err)
	}
	err := Check(ctx, e, "shell", []string{"git push origin"})
	if err == nil {
		t.Fatal("expected deny")
	}
	var denied *Denied
	if !errors.As(err, &denied) || denied.Effect != Deny {
		t.Fatalf("got %#v", err)
	}
}

func TestBaselineAllowsStartingASubagent(t *testing.T) {
	err := Check(context.Background(), Engine{Rules: Baseline()}, "delegate_task", []string{"research the parser"})
	if err != nil {
		t.Fatal(err)
	}
}
