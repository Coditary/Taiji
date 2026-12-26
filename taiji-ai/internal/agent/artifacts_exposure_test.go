package agent

import (
	"path/filepath"
	"testing"

	"github.com/coditary/taiji/internal/artifacts"
	"github.com/coditary/taiji/internal/provider"
)

func TestFilterArtifactTools(t *testing.T) {
	defs := []provider.ToolDef{
		{Name: "read_file"},
		{Name: "artifact_create"},
		{Name: "artifact_list"},
		{Name: "artifact_read"},
	}

	// Nil service -> list/read hidden, create stays discoverable.
	got := filterArtifactTools(defs, nil)
	if !hasToolDefNamed(got, "read_file") || !hasToolDefNamed(got, "artifact_create") {
		t.Fatalf("expected read_file and artifact_create kept, got %+v", got)
	}
	if hasToolDefNamed(got, "artifact_list") || hasToolDefNamed(got, "artifact_read") {
		t.Fatalf("expected artifact_list and artifact_read hidden when nil, got %+v", got)
	}

	// Empty service -> list/read hidden, create stays discoverable.
	svc := artifacts.NewService(filepath.Join(t.TempDir(), "artifacts"))
	got = filterArtifactTools(defs, svc)
	if len(got) != 2 || !hasToolDefNamed(got, "artifact_create") {
		t.Fatalf("expected only read_file + artifact_create with 0 artifacts, got %+v", got)
	}

	// After creating 1 artifact -> list/read unlock automatically.
	art, err := svc.CreateTextArtifact(artifacts.CreateTextRequest{
		Kind:    artifacts.KindDocument,
		Title:   "Notes",
		Content: "Hello artifact",
	})
	if err != nil {
		t.Fatal(err)
	}
	got = filterArtifactTools(defs, svc)
	if len(got) != 4 {
		t.Fatalf("expected all 4 tools after artifact creation, got %+v", got)
	}

	// After removing the only artifact -> list/read hidden again.
	if err := svc.Remove(art.ID); err != nil {
		t.Fatal(err)
	}
	got = filterArtifactTools(defs, svc)
	if len(got) != 2 || hasToolDefNamed(got, "artifact_list") || hasToolDefNamed(got, "artifact_read") {
		t.Fatalf("expected list/read hidden again after removal, got %+v", got)
	}
}
