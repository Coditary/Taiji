package permissions

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// Denied is returned when a check does not allow the call.
type Denied struct {
	Action   string
	Resource string
	Effect   Effect
}

func (d *Denied) Error() string {
	if d == nil {
		return "permission denied"
	}
	return fmt.Sprintf("permission %s: %s %s", d.Effect, d.Action, d.Resource)
}

// Effect is the outcome of the last matching permission rule.
type Effect string

const (
	Allow Effect = "allow"
	Deny  Effect = "deny"
	Ask   Effect = "ask"
)

// Rule matches an action and a resource. Later rules override earlier ones.
type Rule struct {
	Action   string
	Resource string
	Effect   Effect
}

// Engine evaluates ordered rules. Unmatched checks resolve to Ask.
type Engine struct {
	Rules []Rule
}

// Resolve returns the effect for one action and resource.
func (e Engine) Resolve(action, resource string) Effect {
	effect := Ask
	for _, rule := range e.Rules {
		if !match(rule.Action, action) || !match(rule.Resource, resource) {
			continue
		}
		if rule.Effect == "" {
			continue
		}
		effect = rule.Effect
	}
	return effect
}

func match(pattern, value string) bool {
	pattern = strings.TrimSpace(pattern)
	value = strings.TrimSpace(value)
	if pattern == "" || pattern == "*" {
		return true
	}
	if globMatch(pattern, value) {
		return true
	}
	// A pattern without a slash also matches the last path segment, so ".env" covers "app/.env".
	if !strings.Contains(pattern, "/") && !strings.Contains(pattern, `\`) {
		base := filepath.Base(value)
		if base != value && globMatch(pattern, base) {
			return true
		}
	}
	return false
}

// globMatch treats * and ? as matching any character, including slashes.
func globMatch(pattern, value string) bool {
	for {
		if pattern == "" {
			return value == ""
		}
		if pattern[0] == '*' {
			pattern = pattern[1:]
			if pattern == "" {
				return true
			}
			for i := 0; i <= len(value); i++ {
				if globMatch(pattern, value[i:]) {
					return true
				}
			}
			return false
		}
		if value == "" {
			return false
		}
		if pattern[0] != '?' && pattern[0] != value[0] {
			return false
		}
		pattern = pattern[1:]
		value = value[1:]
	}
}

type deciderKey struct{}

type targetKey struct{}

type deciderFunc func(ctx context.Context, action, resource string) (bool, error)

func withTarget(ctx context.Context, target string) context.Context {
	target = strings.TrimSpace(target)
	if target == "" {
		return ctx
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, targetKey{}, target)
}

func targetFrom(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	target, _ := ctx.Value(targetKey{}).(string)
	return target
}

// WithDecider attaches a prompt callback. true means the user allowed the call.
func WithDecider(ctx context.Context, decide func(ctx context.Context, action, resource string) (bool, error)) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, deciderKey{}, deciderFunc(decide))
}

// Check reports whether every resource for an action may proceed.
// Ask calls the context decider. Without a decider, Ask is an error.
func Check(ctx context.Context, e Engine, action string, resources []string) error {
	if len(resources) == 0 {
		resources = []string{"*"}
	}
	var askFn deciderFunc
	if ctx != nil {
		askFn, _ = ctx.Value(deciderKey{}).(deciderFunc)
	}
	for _, resource := range resources {
		switch e.Resolve(action, resource) {
		case Allow:
			continue
		case Deny:
			return &Denied{Action: action, Resource: resource, Effect: Deny}
		default:
			if askFn == nil {
				return &Denied{Action: action, Resource: resource, Effect: Ask}
			}
			ok, err := askFn(ctx, action, resource)
			if err != nil {
				return err
			}
			if !ok {
				return &Denied{Action: action, Resource: resource, Effect: Deny}
			}
		}
	}
	return nil
}

// primaryArgKeys are the argument names treated as the permission resource.
// Other strings, such as a working directory, stay out of the match.
var primaryArgKeys = []string{
	"command", "path", "file", "file_path", "target_notebook", "url", "query", "pattern", "glob",
	"recall_text", "content", "text", "message", "prompt", "objective", "state", "revision_note",
	"symbol", "job_id", "pkg",
}

// Resources collects the permission resources for a tool call.
// Known argument names win. Otherwise every top-level string is used.
// Calls with no strings use "*".
func Resources(args map[string]any) []string {
	if len(args) == 0 {
		return []string{"*"}
	}
	for _, key := range primaryArgKeys {
		if s, ok := stringArg(args[key]); ok {
			return []string{s}
		}
	}
	keys := make([]string, 0, len(args))
	for key := range args {
		keys = append(keys, key)
	}
	sortStrings(keys)
	var out []string
	for _, key := range keys {
		if s, ok := stringArg(args[key]); ok {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return []string{"*"}
	}
	return out
}

func sortStrings(ss []string) { sort.Strings(ss) }

func stringArg(v any) (string, bool) {
	s, ok := v.(string)
	if !ok {
		return "", false
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return "", false
	}
	return s, true
}

// Baseline asks for every tool, then allows read-only built-ins.
// Tools that are not listed stay on ask, including tools added later.
func Baseline() []Rule {
	rules := []Rule{{Action: "*", Resource: "*", Effect: Ask}}
	for _, name := range []string{
		"list_dir", "glob_search", "workspace_find", "grep", "read_file",
		"go_symbol_intel", "file_outline", "git_inspect", "read_lints",
		"search_conversations", "await", "todo_plan", "delegate_task",
	} {
		rules = append(rules, Rule{Action: name, Resource: "*", Effect: Allow})
	}
	for _, pattern := range []string{".env", "*.env", "*.env.*", ".env.*"} {
		rules = append(rules, Rule{Action: "read_file", Resource: pattern, Effect: Ask})
	}
	return rules
}
