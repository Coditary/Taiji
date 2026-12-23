package config

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestRegisterProjectPrependsNewAndKeepsOrderOnRevisit(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	rootA := filepath.Join(t.TempDir(), "alpha")
	rootB := filepath.Join(t.TempDir(), "beta")
	rootC := filepath.Join(t.TempDir(), "gamma")

	if err := RegisterProject(rootA, true); err != nil {
		t.Fatal(err)
	}
	if err := RegisterProject(rootB, true); err != nil {
		t.Fatal(err)
	}
	// Newly added B appears on top once.
	got, err := VisibleFolders(rootA)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{rootB, rootA}
	if !reflect.DeepEqual(rootsOf(got), want) {
		t.Fatalf("after adding B (viewing A): got %v, want %v", rootsOf(got), want)
	}

	// Revisiting / re-registering A must NOT jump A to the top.
	if err := RegisterProject(rootA, true); err != nil {
		t.Fatal(err)
	}
	got, err = VisibleFolders(rootA)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rootsOf(got), want) {
		t.Fatalf("after revisiting A: got %v, want %v", rootsOf(got), want)
	}

	// Adding C puts C on top once while preserving B, A below.
	if err := RegisterProject(rootC, true); err != nil {
		t.Fatal(err)
	}
	got, err = VisibleFolders(rootA)
	if err != nil {
		t.Fatal(err)
	}
	want = []string{rootC, rootB, rootA}
	if !reflect.DeepEqual(rootsOf(got), want) {
		t.Fatalf("after adding C: got %v, want %v", rootsOf(got), want)
	}
}

func TestReorderProjectsAndSidebarOrderPersistence(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	rootA := filepath.Join(t.TempDir(), "alpha")
	rootB := filepath.Join(t.TempDir(), "beta")
	rootC := filepath.Join(t.TempDir(), "gamma")
	for _, r := range []string{rootA, rootB, rootC} {
		if err := RegisterProject(r, true); err != nil {
			t.Fatal(err)
		}
	}

	if err := ReorderProjects([]string{rootA, rootC, rootB}, true); err != nil {
		t.Fatalf("ReorderProjects: %v", err)
	}
	got, err := VisibleFolders(rootB)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{rootA, rootC, rootB}
	if !reflect.DeepEqual(rootsOf(got), want) {
		t.Fatalf("after reorder: got %v, want %v", rootsOf(got), want)
	}

	order := LoadSidebarOrder()
	if !reflect.DeepEqual(order.Sections, []string{"chats", "folders", "projects"}) {
		t.Fatalf("default sections = %v", order.Sections)
	}
	order.Sections = NormalizeSidebarSections([]string{"projects", "chats", "invalid", "chats"})
	if !reflect.DeepEqual(order.Sections, []string{"projects", "chats", "folders"}) {
		t.Fatalf("normalized sections = %v", order.Sections)
	}
	if err := SaveSidebarOrder(order); err != nil {
		t.Fatal(err)
	}
	reloaded := LoadSidebarOrder()
	if !reflect.DeepEqual(reloaded.Sections, []string{"projects", "chats", "folders"}) {
		t.Fatalf("reloaded sections = %v", reloaded.Sections)
	}
}

func rootsOf(entries []ProjectEntry) []string {
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.Root)
	}
	return out
}
