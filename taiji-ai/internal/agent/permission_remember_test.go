package agent

import (
	"context"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/permissions"
	"github.com/coditary/taiji/internal/tools"
)

type rememberTool struct{}

func (rememberTool) Name() string        { return "invoke_skill" }
func (rememberTool) Description() string { return "skill" }
func (rememberTool) Parameters() map[string]any {
	return map[string]any{"type": "object"}
}
func (rememberTool) Run(context.Context, map[string]any) (string, error) { return "loaded", nil }

func TestRememberAllowedPermissionSkipsTheSameCallNextTime(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	reg := tools.NewRegistry()
	reg.Register(rememberTool{})
	permissions.Bind(reg, nil)
	cfg := &taijicfg.Config{}
	req := RunRequest{Config: cfg, Tools: reg}

	rememberAllowedPermission(req, "invoke_skill", "hallo")
	if _, err := reg.Run(context.Background(), "invoke_skill", `{"name":"hallo"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := reg.Run(context.Background(), "invoke_skill", `{"name":"other"}`); err == nil {
		t.Fatal("a different skill should still ask")
	}
	rememberAllowedPermission(req, "invoke_skill", "hallo")
	if len(cfg.Permissions) != 1 || cfg.Permissions[0].Effect != "allow" || cfg.Permissions[0].Resource != "hallo" {
		t.Fatalf("rules=%+v", cfg.Permissions)
	}

	rememberAllowedPermission(req, "shell", " ")
	if len(cfg.Permissions) != 2 || cfg.Permissions[1].Action != "shell" || cfg.Permissions[1].Resource != "*" {
		t.Fatalf("blank resource rules=%+v", cfg.Permissions)
	}
}
