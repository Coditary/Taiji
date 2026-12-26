package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/sources"
)

func TestFilterSourceToolsAndPromptAssembly(t *testing.T) {
	tmp := t.TempDir()
	defs := []provider.ToolDef{
		{Name: "read_file"},
		{Name: "source_list"},
		{Name: "source_search"},
		{Name: "source_read"},
	}

	// Nil service -> all source tools hidden.
	if got := filterSourceTools(defs, nil); len(got) != 1 || got[0].Name != "read_file" {
		t.Fatalf("expected only read_file when sources nil, got %+v", got)
	}

	svc := sources.NewService(filepath.Join(tmp, "sources"), nil, sources.Options{})
	// Empty service -> hidden.
	if got := filterSourceTools(defs, svc); len(got) != 1 {
		t.Fatalf("expected source tools hidden with 0 sources, got %+v", got)
	}
	if got := runSourcesAssembly(svc); got != "" {
		t.Fatalf("expected empty appendix with 0 sources, got %q", got)
	}

	f := filepath.Join(tmp, "doc.md")
	_ = os.WriteFile(f, []byte("# Title\nIndexed content."), 0o644)
	src, err := svc.AddSource(context.Background(), f, "My Doc", sources.ModeIdx)
	if err != nil {
		t.Fatal(err)
	}
	// Active source -> tools exposed and catalog emitted.
	if got := filterSourceTools(defs, svc); len(got) != 4 {
		t.Fatalf("expected all 4 tools with active source, got %+v", got)
	}
	appendix := runSourcesAssembly(svc)
	if !strings.Contains(appendix, src.ID) || !strings.Contains(appendix, "My Doc") {
		t.Fatalf("expected source catalog in appendix, got %q", appendix)
	}

	// Disable source -> hidden again.
	if _, err := svc.SetSourceMode(context.Background(), src.ID, sources.ModeOff); err != nil {
		t.Fatal(err)
	}
	if got := filterSourceTools(defs, svc); len(got) != 1 {
		t.Fatalf("expected source tools hidden after turning off, got %+v", got)
	}
}
