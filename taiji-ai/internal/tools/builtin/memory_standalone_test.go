package builtin

import (
	"path/filepath"
	"strings"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/memory"
)

func TestMemoryRememberSchemaStandaloneOnlyGlobal(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	svc := memory.NewService(&taijicfg.Config{Root: taijicfg.AdminChatsRoot()}, nil)
	tool := MemoryRemember{svc: svc}
	params := tool.Parameters()
	props, ok := params["properties"].(map[string]any)
	if !ok {
		t.Fatalf("unexpected properties: %T", params["properties"])
	}
	scopeProp, ok := props["scope"].(map[string]any)
	if !ok {
		t.Fatalf("unexpected scope prop: %T", props["scope"])
	}
	enumVals, ok := scopeProp["enum"].([]string)
	if !ok || len(enumVals) != 1 || enumVals[0] != "global" {
		t.Fatalf("expected scope enum [global] in standalone mode, got %#v", scopeProp["enum"])
	}

	out, err := tool.Run(t.Context(), map[string]any{
		"kind":        "preference",
		"recall_text": "Nutzer bevorzugt kurze Antworten",
		"scope":       "local",
	})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if !strings.Contains(out, "scope=global") {
		t.Fatalf("expected scope=global in output, got %q", out)
	}
}
