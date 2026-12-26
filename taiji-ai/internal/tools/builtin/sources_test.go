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

func TestSourceToolsLifecycleAndOffHidden(t *testing.T) {
	tmp := t.TempDir()
	srcFile := filepath.Join(tmp, "spec.md")
	if err := os.WriteFile(srcFile, []byte("Line 1\nSourdough fermentation rule\nLine 3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	svc := sources.NewService(filepath.Join(tmp, "sources"), nil, sources.Options{})
	src, err := svc.AddSource(context.Background(), srcFile, "Bread Spec", sources.ModeIdx)
	if err != nil {
		t.Fatal(err)
	}

	reg := tools.NewRegistry()
	EnableSourceTools(reg, svc)

	listTool, ok := reg.Get("source_list")
	if !ok {
		t.Fatal("source_list not registered")
	}
	out, err := listTool.Run(context.Background(), nil)
	if err != nil || !strings.Contains(out, src.ID) || !strings.Contains(out, "Bread Spec") {
		t.Fatalf("source_list out=%q err=%v", out, err)
	}

	searchTool, ok := reg.Get("source_search")
	if !ok {
		t.Fatal("source_search not registered")
	}
	sOut, err := searchTool.Run(context.Background(), map[string]any{"query": "fermentation"})
	if err != nil || !strings.Contains(sOut, src.ID) || !strings.Contains(sOut, "L") {
		t.Fatalf("source_search out=%q err=%v", sOut, err)
	}

	readTool, ok := reg.Get("source_read")
	if !ok {
		t.Fatal("source_read not registered")
	}
	rOut, err := readTool.Run(context.Background(), map[string]any{"source_id": src.ID, "start_line": 2, "end_line": 3})
	if err != nil || !strings.Contains(rOut, "2:") || !strings.Contains(rOut, "fermentation") {
		t.Fatalf("source_read out=%q err=%v", rOut, err)
	}

	// Disable source -> tools must not expose it.
	if _, err := svc.SetSourceMode(context.Background(), src.ID, sources.ModeOff); err != nil {
		t.Fatal(err)
	}
	if _, err := listTool.Run(context.Background(), nil); err == nil {
		t.Fatal("expected source_list error when no active sources exist")
	}
	if _, err := readTool.Run(context.Background(), map[string]any{"source_id": src.ID}); err == nil {
		t.Fatal("expected source_read error for off source")
	}
	if _, err := searchTool.Run(context.Background(), map[string]any{"query": "fermentation"}); err == nil {
		t.Fatal("expected source_search error when no active sources exist")
	}
}
