package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const projectsFile = "projects.json"

// UserWorkspaceAlias is the virtual project_root for standalone project-independent chats.
const UserWorkspaceAlias = "user:chats"

// AdminChatsRoot returns the on-disk directory holding standalone chats for the local admin.
func AdminChatsRoot() string {
	dir := strings.TrimSpace(GlobalStateDir())
	if dir == "" {
		return ""
	}
	return filepath.Clean(filepath.Join(dir, "user-workspaces", "admin"))
}

// IsStandaloneChatsRoot reports whether root refers to the standalone user-chats workspace
// (either the virtual alias or any on-disk user workspace directory).
func IsStandaloneChatsRoot(root string) bool {
	trimmed := strings.TrimSpace(root)
	if trimmed == "" {
		return false
	}
	if trimmed == UserWorkspaceAlias {
		return true
	}
	return isUserWorkspacePath(trimmed)
}

func isUserWorkspacePath(root string) bool {
	base := strings.TrimSpace(GlobalStateDir())
	if base == "" {
		return false
	}
	wsBase := filepath.Clean(filepath.Join(base, "user-workspaces"))
	clean := cleanProjectRoot(root)
	if clean == "" {
		return false
	}
	rel, err := filepath.Rel(wsBase, clean)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// ProjectEntry tracks a known Taiji project root for the session sidebar.
type ProjectEntry struct {
	Root         string    `json:"root"`
	Name         string    `json:"name"`
	Local        bool      `json:"local,omitempty"`
	LastAccessed time.Time `json:"last_accessed"`
}

// SessionEntry is a lightweight session row for the sidebar.
type SessionEntry struct {
	ID                   string    `json:"id"`
	Name                 string    `json:"name"`
	CreatedAt            time.Time `json:"created_at"`
	UpdatedAt            time.Time `json:"updated_at,omitempty"`
	Messages             int       `json:"messages"`
	WaitingForPermission bool      `json:"waiting_for_permission,omitempty"`
}

// ProjectSessions groups sessions under one project root.
type ProjectSessions struct {
	Root     string         `json:"root"`
	Name     string         `json:"name"`
	Local    bool           `json:"local,omitempty"`
	Sessions []SessionEntry `json:"sessions"`
}

// ProjectsSidebar is the JSON payload for the TUI left sidebar.
type ProjectsSidebar struct {
	CurrentProject string            `json:"current_project"`
	CurrentSession string            `json:"current_session"`
	SectionOrder   []string          `json:"section_order,omitempty"`
	Folders        []ProjectSessions `json:"folders"`
	Projects       []ProjectSessions `json:"projects"`
	Chats          []SessionEntry    `json:"chats,omitempty"`
}

func projectsRegistryPath() string {
	dir := GlobalConfigDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, projectsFile)
}

// RegisterProject records or updates a project root in the global registry.
func RegisterProject(root string, local bool) error {
	return RegisterProjectNamed(root, "", local)
}

// RegisterProjectNamed records or updates a project root with an explicit display name.
func RegisterProjectNamed(root, name string, local bool) error {
	root = cleanProjectRoot(root)
	if root == "" {
		return nil
	}
	path := projectsRegistryPath()
	if path == "" {
		return nil
	}
	displayName := strings.TrimSpace(name)

	entries, _ := loadProjectsRegistry()
	found := false
	changed := false
	now := time.Now().UTC()
	for i, entry := range entries {
		if cleanProjectRoot(entry.Root) == root {
			// Keep existing position and kind (Project vs Folder) stable.
			// Opening a Project's settings via taiji_workspace_open must not downgrade it into FOLDERS.
			if displayName != "" && entries[i].Name != displayName {
				entries[i].Name = displayName
				changed = true
			} else if strings.TrimSpace(entries[i].Name) == "" {
				entries[i].Name = projectDisplayName(root)
				changed = true
			}
			found = true
			break
		}
	}
	if !found {
		if displayName == "" {
			displayName = projectDisplayName(root)
		}
		// Newly added folders/projects appear at the top once.
		entry := ProjectEntry{
			Root:         root,
			Name:         displayName,
			Local:        local,
			LastAccessed: now,
		}
		entries = append([]ProjectEntry{entry}, entries...)
		changed = true
	}
	if !changed {
		return nil
	}
	return saveProjectsRegistry(entries)
}

// ReorderProjects updates the persisted order of folders (folders=true) or projects (folders=false)
// inside projects.json while keeping all other entries intact.
func ReorderProjects(orderedRoots []string, folders bool) error {
	entries, err := loadProjectsRegistry()
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		return nil
	}

	groupByRoot := map[string]ProjectEntry{}
	existingOrder := make([]string, 0)
	for _, e := range entries {
		if e.Local != folders {
			continue
		}
		r := cleanProjectRoot(e.Root)
		if r == "" {
			continue
		}
		if _, dup := groupByRoot[r]; !dup {
			groupByRoot[r] = e
			existingOrder = append(existingOrder, r)
		}
	}
	if len(existingOrder) == 0 {
		return nil
	}

	seen := map[string]struct{}{}
	reordered := make([]ProjectEntry, 0, len(existingOrder))
	for _, raw := range orderedRoots {
		r := cleanProjectRoot(raw)
		if _, dup := seen[r]; dup {
			continue
		}
		if entry, ok := groupByRoot[r]; ok {
			seen[r] = struct{}{}
			reordered = append(reordered, entry)
		}
	}
	for _, r := range existingOrder {
		if _, ok := seen[r]; !ok {
			reordered = append(reordered, groupByRoot[r])
		}
	}

	next := make([]ProjectEntry, 0, len(entries))
	idx := 0
	for _, e := range entries {
		if e.Local == folders {
			if idx < len(reordered) {
				next = append(next, reordered[idx])
				idx++
			}
			continue
		}
		next = append(next, e)
	}
	return saveProjectsRegistry(next)
}

// UnregisterProject removes a project root from the global registry (sidebar list only).
func UnregisterProject(root string) error {
	root = cleanProjectRoot(root)
	if root == "" {
		return nil
	}
	path := projectsRegistryPath()
	if path == "" {
		return nil
	}
	entries, err := loadProjectsRegistry()
	if err != nil {
		return err
	}
	filtered := entries[:0]
	for _, entry := range entries {
		if cleanProjectRoot(entry.Root) == root {
			continue
		}
		filtered = append(filtered, entry)
	}
	if len(filtered) == len(entries) {
		return nil
	}
	return saveProjectsRegistry(filtered)
}

func loadProjectsRegistry() ([]ProjectEntry, error) {
	path := projectsRegistryPath()
	if path == "" {
		return nil, nil
	}
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var entries []ProjectEntry
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, err
	}
	return entries, nil
}

func saveProjectsRegistry(entries []ProjectEntry) error {
	path := projectsRegistryPath()
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}

func cleanProjectRoot(root string) string {
	root = strings.TrimSpace(root)
	if root == "" {
		return ""
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return filepath.Clean(root)
	}
	return abs
}

func projectDisplayName(root string) string {
	root = cleanProjectRoot(root)
	if root == "" {
		return ""
	}
	return filepath.Base(root)
}

// VisibleProjects returns non-local (multi-root) project entries for the sidebar.
func VisibleProjects(currentRoot string) ([]ProjectEntry, error) {
	return visibleRegistryEntries(currentRoot, false)
}

// VisibleFolders returns folder-scoped (local) roots for the sidebar.
func VisibleFolders(currentRoot string) ([]ProjectEntry, error) {
	return visibleRegistryEntries(currentRoot, true)
}

func visibleRegistryEntries(currentRoot string, folders bool) ([]ProjectEntry, error) {
	currentRoot = cleanProjectRoot(currentRoot)
	entries, err := loadProjectsRegistry()
	if err != nil {
		return nil, err
	}

	var visible []ProjectEntry
	seen := map[string]struct{}{}

	add := func(entry ProjectEntry) {
		root := cleanProjectRoot(entry.Root)
		if root == "" || isUserWorkspacePath(root) {
			return
		}
		if _, ok := seen[root]; ok {
			return
		}
		wantLocal := folders
		if entry.Local != wantLocal {
			return
		}
		seen[root] = struct{}{}
		if strings.TrimSpace(entry.Name) == "" {
			entry.Name = projectDisplayName(root)
		}
		entry.Root = root
		visible = append(visible, entry)
	}

	for _, entry := range entries {
		add(entry)
	}

	if folders && currentRoot != "" && !IsProjectNotebookDir(currentRoot) {
		// Never duplicate a root that is already registered as a non-local Project.
		alreadyProject := false
		for _, entry := range entries {
			if cleanProjectRoot(entry.Root) == currentRoot && !entry.Local {
				alreadyProject = true
				break
			}
		}
		if !alreadyProject {
			add(ProjectEntry{
				Root:  currentRoot,
				Name:  projectDisplayName(currentRoot),
				Local: true,
			})
		}
	}

	return visible, nil
}

// LookupRegisteredProject returns the registry entry for root, if present in projects.json.
func LookupRegisteredProject(root string) (ProjectEntry, bool) {
	root = cleanProjectRoot(root)
	if root == "" {
		return ProjectEntry{}, false
	}
	entries, err := loadProjectsRegistry()
	if err != nil {
		return ProjectEntry{}, false
	}
	for _, entry := range entries {
		if cleanProjectRoot(entry.Root) == root {
			return entry, true
		}
	}
	return ProjectEntry{}, false
}

// IsRegisteredProject reports whether root is explicitly listed in projects.json.
func IsRegisteredProject(root string) bool {
	_, ok := LookupRegisteredProject(root)
	return ok
}

func projectHasSessions(root string) bool {
	dir := SessionsDir(root)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.IsDir() {
			return true
		}
	}
	return false
}
