package session

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/coditary/taiji/internal/config"
)

func TestRemoveProjectDeletesSessionsAndRegistry(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	root := filepath.Join(t.TempDir(), "proj")
	if err := config.RegisterProject(root, false); err != nil {
		t.Fatal(err)
	}

	sess, err := New(root, "chat-one", "", "tui")
	if err != nil {
		t.Fatal(err)
	}
	workDir := filepath.Join(root, "src")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := SaveDirBinding(root, workDir, sess.State.ID); err != nil {
		t.Fatal(err)
	}

	if err := RemoveProject(root); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(sess.Dir); !os.IsNotExist(err) {
		t.Fatalf("session dir still exists: %v", err)
	}
	if _, ok, err := LoadDirBinding(root, workDir); err != nil || ok {
		t.Fatalf("binding still present: ok=%v err=%v", ok, err)
	}

	projects, err := config.VisibleProjects(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range projects {
		if entry.Root == root {
			t.Fatalf("project still visible after remove: %#v", entry)
		}
	}
}
