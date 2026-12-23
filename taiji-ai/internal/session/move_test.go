package session

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
)

func createNamedSession(t *testing.T, root, id, name string, created time.Time) {
	t.Helper()
	s, err := New(root, id, "dummy", "tui-chat")
	if err != nil {
		t.Fatal(err)
	}
	s.State.Name = name
	s.State.CreatedAt = created
	s.State.Messages = []provider.Message{{Role: provider.RoleUser, Content: "hi " + name}}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
}

func sessionIDs(entries []config.SessionEntry) []string {
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.ID)
	}
	return out
}

func TestMoveSessionWithinAndAcrossGroups(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	rootA := filepath.Join(t.TempDir(), "folder-a")
	rootB := filepath.Join(t.TempDir(), "folder-b")
	if err := os.MkdirAll(rootA, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(rootB, 0o755); err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	createNamedSession(t, rootA, "s1", "One", base.Add(1*time.Minute))
	createNamedSession(t, rootA, "s2", "Two", base.Add(2*time.Minute))
	createNamedSession(t, rootA, "s3", "Three", base.Add(3*time.Minute))
	createNamedSession(t, rootB, "b1", "BeeOne", base.Add(4*time.Minute))

	// Default order is newest first: s3, s2, s1.
	listA, err := ListSessionsForRoot(rootA)
	if err != nil {
		t.Fatal(err)
	}
	if got := sessionIDs(listA); !reflect.DeepEqual(got, []string{"s3", "s2", "s1"}) {
		t.Fatalf("initial A = %v", got)
	}

	// Reorder within A: move s1 to top (index 0).
	if err := MoveSession(rootA, rootA, rootA, rootA, "s1", 0); err != nil {
		t.Fatalf("reorder within A: %v", err)
	}
	listA, err = ListSessionsForRoot(rootA)
	if err != nil {
		t.Fatal(err)
	}
	if got := sessionIDs(listA); !reflect.DeepEqual(got, []string{"s1", "s3", "s2"}) {
		t.Fatalf("after reorder A = %v", got)
	}

	// Move s3 from A to B at index 1 (after b1).
	if err := MoveSession(rootA, rootA, rootB, rootB, "s3", 1); err != nil {
		t.Fatalf("move A->B: %v", err)
	}
	listA, err = ListSessionsForRoot(rootA)
	if err != nil {
		t.Fatal(err)
	}
	listB, err := ListSessionsForRoot(rootB)
	if err != nil {
		t.Fatal(err)
	}
	if got := sessionIDs(listA); !reflect.DeepEqual(got, []string{"s1", "s2"}) {
		t.Fatalf("after move A = %v", got)
	}
	if got := sessionIDs(listB); !reflect.DeepEqual(got, []string{"b1", "s3"}) {
		t.Fatalf("after move B = %v", got)
	}
	loaded, err := Load(rootB, "s3")
	if err != nil {
		t.Fatalf("moved session missing in B: %v", err)
	}
	if loaded.State.Name != "Three" {
		t.Fatalf("moved session name = %q, want Three", loaded.State.Name)
	}
}
