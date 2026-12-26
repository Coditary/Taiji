package session

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/coditary/taiji/internal/config"
)

// RemoveProject deletes all Taiji sessions and managed state for root and unregisters it from the sidebar.
// For notebook projects (~/.config/taiji/notebooks/<slug>), it also deletes the notebook directory
// (sources, artifacts, memory, packs, instructions.md) and matching local workspace_projects.json entries.
// User files in regular local folders are never deleted.
func RemoveProject(root string) error {
	cleanRoot := strings.TrimSpace(root)
	if cleanRoot != "" {
		if abs, err := filepath.Abs(filepath.Clean(cleanRoot)); err == nil {
			cleanRoot = abs
		} else {
			cleanRoot = filepath.Clean(cleanRoot)
		}
	}

	entry, registered := config.LookupRegisteredProject(cleanRoot)
	isNotebook := config.IsProjectNotebookDir(cleanRoot)
	isLocal := registered && entry.Local

	dir := config.SessionsDir(cleanRoot)
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if err := Delete(cleanRoot, e.Name()); err != nil {
			return err
		}
	}
	if err := os.RemoveAll(dirBindingsDir(cleanRoot)); err != nil && !os.IsNotExist(err) {
		return err
	}

	// Wipe managed runtime dir (config.yaml with Repos/overrides, sessions, legacy memory/packs/RAG index)
	// for notebook projects and non-local projects. Never touch regular user folder roots.
	if isNotebook || (!isLocal && !config.IsStandaloneChatsRoot(cleanRoot)) {
		if managed := config.ManagedRuntimeDir(cleanRoot); managed != "" {
			if err := os.RemoveAll(managed); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}

	if isNotebook {
		if err := os.RemoveAll(cleanRoot); err != nil && !os.IsNotExist(err) {
			return err
		}
		matchName := strings.TrimSpace(entry.Name)
		if matchName == "" {
			matchName = filepath.Base(cleanRoot)
		}
		removeLocalWorkspaceProjectsByName(matchName)
	}

	_ = config.RemoveSidebarOrderKey(cleanRoot)
	return config.UnregisterProject(cleanRoot)
}

func removeLocalWorkspaceProjectsByName(name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	cfgDir := config.GlobalConfigDir()
	if cfgDir == "" {
		return
	}
	store := config.NewWorkspaceProjectStore(config.DefaultWorkspaceProjectsPath(cfgDir))
	for _, wp := range store.ListForUser("local", false) {
		if wp.OwnerID == "local" && strings.EqualFold(strings.TrimSpace(wp.Name), name) {
			_ = store.Delete(wp.ID)
		}
	}
}
