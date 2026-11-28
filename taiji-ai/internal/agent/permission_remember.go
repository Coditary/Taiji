package agent

import (
	"strings"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/permissions"
)

// rememberAllowedPermission stores an allow rule for this action and resource
// with the other permission rules, then applies it to the running tool registry.
func rememberAllowedPermission(req RunRequest, action, resource string) {
	if req.Config == nil || req.Tools == nil {
		return
	}
	action = strings.TrimSpace(action)
	resource = strings.TrimSpace(resource)
	if action == "" {
		return
	}
	if resource == "" {
		resource = "*"
	}
	for _, rule := range req.Config.Permissions {
		if strings.EqualFold(strings.TrimSpace(rule.Action), action) &&
			strings.EqualFold(strings.TrimSpace(rule.Resource), resource) &&
			strings.EqualFold(strings.TrimSpace(rule.Effect), "allow") {
			return
		}
	}
	req.Config.Permissions = append(req.Config.Permissions, taijicfg.PermissionRule{
		Action:   action,
		Resource: resource,
		Effect:   "allow",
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
