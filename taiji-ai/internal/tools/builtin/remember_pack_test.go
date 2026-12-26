package builtin

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestRememberInPackCreatesMissingPackAndReindexes(t *testing.T) {
	projPacks := t.TempDir()
	reloaded := false
	var reindexedPath string

	tool := RememberInPack{
		PackDirs: []string{projPacks},
		OnReload: func() error {
			reloaded = true
			return nil
		},
		OnNodeUpdated: func(_ context.Context, path string) error {
			reindexedPath = path
			return nil
		},
	}

	out, err := tool.Run(context.Background(), map[string]any{
		"pack_name": "research",
		"node_name": "sources/note",
		"content":   "New semantic fact.",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !reloaded {
		t.Fatal("expected OnReload to be called")
	}
	want := filepath.Join(projPacks, "research", "sources", "note.md")
	if reindexedPath != want {
		t.Fatalf("OnNodeUpdated path = %q, want %q", reindexedPath, want)
	}
	if !strings.Contains(out, want) {
		t.Fatalf("output = %q, want path %q", out, want)
	}
}
