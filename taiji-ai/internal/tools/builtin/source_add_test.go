package builtin

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coditary/taiji/internal/sources"
	"github.com/coditary/taiji/internal/tools"
)

func TestSourceAddToolTextFileAndScopeRouting(t *testing.T) {
	tmp := t.TempDir()
	projSvc := sources.NewService(filepath.Join(tmp, "proj-sources"), nil, sources.Options{})
	globalSvc := sources.NewService(filepath.Join(tmp, "global-sources"), nil, sources.Options{})
	projSvc.SetGlobalLayer(globalSvc, nil)

	reg := tools.NewRegistry()
	EnableSourceTools(reg, projSvc)

	addTool, ok := reg.Get("source_add")
	if !ok {
		t.Fatal("source_add not registered")
	}

	// 1. Add inline text content -> defaults to idx and project scope.
	out, err := addTool.Run(context.Background(), map[string]any{
		"title":   "API Notes",
		"content": "# API\nEndpoint /v1/health returns 200.\n",
	})
	if err != nil {
		t.Fatalf("source_add(content): %v", err)
	}
	if !strings.Contains(out, "scope: project") || !strings.Contains(out, "mode: idx") {
		t.Fatalf("unexpected source_add output:\n%s", out)
	}
	if len(projSvc.ListAll()) != 1 {
		t.Fatalf("expected 1 project source, got %d", len(projSvc.ListAll()))
	}

	// 2. Add to global scope explicitly.
	gOut, err := addTool.Run(context.Background(), map[string]any{
		"title":   "Global Guide",
		"content": "Always write tests first.\n",
		"scope":   "global",
		"mode":    "pin",
	})
	if err != nil {
		t.Fatalf("source_add(global): %v", err)
	}
	if !strings.Contains(gOut, "scope: global") || !strings.Contains(gOut, "mode: pin") {
		t.Fatalf("unexpected global source_add output:\n%s", gOut)
	}
	if len(globalSvc.ListAll()) != 1 {
		t.Fatalf("expected 1 global source, got %d", len(globalSvc.ListAll()))
	}

	// 3. Add from existing file_path.
	f := filepath.Join(tmp, "ref.txt")
	if err := os.WriteFile(f, []byte("Reference material line 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fOut, err := addTool.Run(context.Background(), map[string]any{
		"file_path": f,
		"title":     "Ref File",
	})
	if err != nil || !strings.Contains(fOut, "Ref File") {
		t.Fatalf("source_add(file_path) out=%q err=%v", fOut, err)
	}

	// 4. Reject missing both content and file_path.
	if _, err := addTool.Run(context.Background(), map[string]any{"title": "Empty"}); err == nil {
		t.Fatal("expected error when neither content nor file_path provided")
	}

	// 5. Standalone global-only service routes scope=project cleanly to global.
	standaloneReg := tools.NewRegistry()
	EnableSourceTools(standaloneReg, globalSvc)
	stAdd, _ := standaloneReg.Get("source_add")
	sOut, err := stAdd.Run(context.Background(), map[string]any{
		"title":   "Standalone Note",
		"content": "Stored globally.\n",
		"scope":   "project",
	})
	if err != nil || !strings.Contains(sOut, "scope: global") {
		t.Fatalf("expected standalone source_add routed to global, out=%q err=%v", sOut, err)
	}
}
