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

func TestRemoveNotebookProjectCleansAllProjectData(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	proj := filepath.Join(config.NotebooksDir(), "demo")
	for _, sub := range []string{"sources", "artifacts", "memory", filepath.Join("packs", "p1")} {
		if err := os.MkdirAll(filepath.Join(proj, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(proj, "sources", "sources.json"), []byte(`{"sources":[{"id":"s1"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, "artifacts", "artifacts.json"), []byte(`{"artifacts":[{"id":"a1"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, "memory", "entries.json"), []byte(`[{"id":"m1"}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, "packs", "p1", "note.md"), []byte("note"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, "instructions.md"), []byte("rules"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := config.RegisterProjectNamed(proj, "Demo", false); err != nil {
		t.Fatal(err)
	}
	managed := config.ManagedRuntimeDir(proj)
	if err := os.MkdirAll(managed, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(managed, "config.yaml"), []byte("repos:\n  - alias: app\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	sess, err := New(proj, "chat-one", "", "tui")
	if err != nil {
		t.Fatal(err)
	}
	if err := SaveDirBinding(proj, proj, sess.State.ID); err != nil {
		t.Fatal(err)
	}

	store := config.NewWorkspaceProjectStore(config.DefaultWorkspaceProjectsPath(config.GlobalConfigDir()))
	demoWP, err := store.Create(config.WorkspaceProject{Name: "Demo", OwnerID: "local"})
	if err != nil {
		t.Fatal(err)
	}
	otherWP, err := store.Create(config.WorkspaceProject{Name: "Other", OwnerID: "local"})
	if err != nil {
		t.Fatal(err)
	}

	order := config.LoadSidebarOrder()
	order.SessionOrder[proj] = []string{sess.State.ID}
	order.SessionOrder["keep-me"] = []string{"x1"}
	if err := config.SaveSidebarOrder(order); err != nil {
		t.Fatal(err)
	}

	if err := RemoveProject(proj); err != nil {
		t.Fatalf("RemoveProject: %v", err)
	}

	if _, err := os.Stat(proj); !os.IsNotExist(err) {
		t.Fatalf("notebook dir %q still exists after RemoveProject: err=%v", proj, err)
	}
	if _, err := os.Stat(managed); !os.IsNotExist(err) {
		t.Fatalf("managed runtime dir %q still exists after RemoveProject: err=%v", managed, err)
	}

	reloadedStore := config.NewWorkspaceProjectStore(config.DefaultWorkspaceProjectsPath(config.GlobalConfigDir()))
	if _, ok := reloadedStore.Get(demoWP.ID); ok {
		t.Fatalf("workspace project %q should be removed", demoWP.ID)
	}
	if _, ok := reloadedStore.Get(otherWP.ID); !ok {
		t.Fatalf("unrelated workspace project %q must stay intact", otherWP.ID)
	}

	reloadedOrder := config.LoadSidebarOrder()
	if _, exists := reloadedOrder.SessionOrder[proj]; exists {
		t.Fatalf("sidebar order key %q should be removed", proj)
	}
	if _, exists := reloadedOrder.SessionOrder["keep-me"]; !exists {
		t.Fatalf("unrelated sidebar order key must stay intact")
	}
}

func TestRemoveLocalFolderNeverDeletesUserFiles(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	folder := filepath.Join(tmp, "my-docs")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	userFile := filepath.Join(folder, "notes.txt")
	if err := os.WriteFile(userFile, []byte("precious"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := config.RegisterProject(folder, true); err != nil {
		t.Fatal(err)
	}
	sess, err := New(folder, "chat-local", "", "tui")
	if err != nil {
		t.Fatal(err)
	}

	if err := RemoveProject(folder); err != nil {
		t.Fatalf("RemoveProject(folder): %v", err)
	}

	if _, err := os.Stat(sess.Dir); !os.IsNotExist(err) {
		t.Fatalf("local session dir still exists: %v", err)
	}
	data, err := os.ReadFile(userFile)
	if err != nil || string(data) != "precious" {
		t.Fatalf("user file in local folder must stay intact: data=%q err=%v", string(data), err)
	}
}
