package agent

import (
	"strings"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/permissions"
)

// rememberPermission stores an allow or deny rule for this action and resource,
// then applies it to the running tool registry. A later rule overrides an earlier one.
func rememberPermission(req RunRequest, action, resource, effect string) {
	if req.Config == nil || req.Tools == nil {
		return
	}
	action = strings.TrimSpace(action)
	resource = strings.TrimSpace(resource)
	effect = strings.ToLower(strings.TrimSpace(effect))
	if action == "" || (effect != "allow" && effect != "deny") {
		return
	}
	if resource == "" {
		resource = "*"
	}
	lastMatches := false
	for _, rule := range req.Config.Permissions {
		if strings.EqualFold(strings.TrimSpace(rule.Action), action) &&
			strings.EqualFold(strings.TrimSpace(rule.Resource), resource) {
			lastMatches = strings.EqualFold(strings.TrimSpace(rule.Effect), effect)
		}
	}
	if lastMatches {
		return
	}
	req.Config.Permissions = append(req.Config.Permissions, taijicfg.PermissionRule{
		Action:   action,
		Resource: resource,
		Effect:   effect,
	})
	_ = taijicfg.SaveGlobalPermissions(req.Config.Permissions)
	extra := make([]permissions.Rule, 0, len(req.Config.Permissions))
	for _, rule := range req.Config.Permissions {
		extra = append(extra, permissions.Rule{
			Action:   rule.Action,
			Resource: rule.Resource,
			Effect:   permissions.Effect(rule.Effect),
		})
	}
	permissions.Bind(req.Tools, extra)
}

// rememberAllowedPermission stores an allow rule for this action and resource.
func rememberAllowedPermission(req RunRequest, action, resource string) {
	rememberPermission(req, action, resource, "allow")
}
