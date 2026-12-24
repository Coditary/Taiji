package settings

import (
	"strings"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/permissions"
	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/tools"
)

// PermissionRule is one persisted permission rule for settings APIs.
type PermissionRule struct {
	Action   string `json:"action"`
	Resource string `json:"resource"`
	Effect   string `json:"effect"`
}

// ApplyPermissionRules updates project config, global store, and optional tool registry.
func ApplyPermissionRules(cfg *taijicfg.Config, toolReg *tools.Registry, rules []PermissionRule) error {
	if cfg == nil || rules == nil {
		return nil
	}
	out := make([]taijicfg.PermissionRule, 0, len(rules))
	for _, rule := range rules {
		action := strings.TrimSpace(rule.Action)
		resource := strings.TrimSpace(rule.Resource)
		effect := strings.ToLower(strings.TrimSpace(rule.Effect))
		if action == "" || resource == "" {
			continue
		}
		if effect != "allow" && effect != "deny" && effect != "ask" {
			continue
		}
		out = append(out, taijicfg.PermissionRule{Action: action, Resource: resource, Effect: effect})
	}
	cfg.Permissions = out
	if err := taijicfg.SaveGlobalPermissions(out); err != nil {
		return err
	}
	if toolReg != nil {
		extra := make([]permissions.Rule, 0, len(out))
		for _, rule := range out {
			extra = append(extra, permissions.Rule{
				Action:   rule.Action,
				Resource: rule.Resource,
				Effect:   permissions.Effect(rule.Effect),
			})
		}
		permissions.Bind(toolReg, extra)
	}
	return nil
}

// SyncBuiltinDenyFromPermissions merges permission deny rules into builtin_tools_deny.
func SyncBuiltinDenyFromPermissions(st *session.Settings, rules []taijicfg.PermissionRule) {
	if st == nil {
		return
	}
	deny := map[string]struct{}{}
	var order []string
	for _, name := range st.BuiltinToolsDeny {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if _, ok := deny[name]; ok {
			continue
		}
		deny[name] = struct{}{}
		order = append(order, name)
	}
	for _, rule := range rules {
		if strings.TrimSpace(rule.Resource) != "" && strings.TrimSpace(rule.Resource) != "*" {
			continue
		}
		action := strings.TrimSpace(rule.Action)
		if action == "" || strings.ContainsAny(action, "*?[") {
			continue
		}
		if rule.Effect == "deny" {
			if _, ok := deny[action]; !ok {
				order = append(order, action)
			}
			deny[action] = struct{}{}
			continue
		}
		delete(deny, action)
	}
	next := make([]string, 0, len(order))
	for _, name := range order {
		if _, ok := deny[name]; ok {
			next = append(next, name)
		}
	}
	st.BuiltinToolsDeny = next
}

// SetToolPermission sets the effective wildcard permission ("allow", "ask", or "deny")
// for a single tool, persists it globally, binds it live on the tool registry, and
// syncs session allow/deny lists.
func SetToolPermission(cfg *taijicfg.Config, toolReg *tools.Registry, st *session.Settings, toolName, effect string) error {
	name := strings.TrimSpace(toolName)
	eff := strings.ToLower(strings.TrimSpace(effect))
	if name == "" {
		return nil
	}
	if eff != "allow" && eff != "ask" && eff != "deny" {
		return nil
	}
	var rules []PermissionRule
	if cfg != nil {
		for _, r := range cfg.Permissions {
			if strings.TrimSpace(r.Action) == name && (strings.TrimSpace(r.Resource) == "" || strings.TrimSpace(r.Resource) == "*") {
				continue
			}
			rules = append(rules, PermissionRule{
				Action:   r.Action,
				Resource: r.Resource,
				Effect:   r.Effect,
			})
		}
	}
	rules = append(rules, PermissionRule{Action: name, Resource: "*", Effect: eff})
	if err := ApplyPermissionRules(cfg, toolReg, rules); err != nil {
		return err
	}
	if cfg != nil && st != nil {
		SyncBuiltinDenyFromPermissions(st, cfg.Permissions)
		var nextAllow []string
		for _, a := range st.BuiltinToolsAllow {
			if strings.TrimSpace(a) != name {
				nextAllow = append(nextAllow, a)
			}
		}
		if eff == "allow" {
			nextAllow = append(nextAllow, name)
		}
		st.BuiltinToolsAllow = nextAllow
	}
	return nil
}

func NormalizeStringList(in []string) []string {
	if in == nil {
		return []string{}
	}
	out := make([]string, 0, len(in))
	seen := map[string]struct{}{}
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}