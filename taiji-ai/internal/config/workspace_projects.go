package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	// ErrWorkspaceProjectNotFound is returned when a project ID does not exist.
	ErrWorkspaceProjectNotFound = errors.New("project not found")
	// ErrInvalidWorkspaceProjectName is returned when a project name is empty or too long.
	ErrInvalidWorkspaceProjectName = errors.New("project name must be 1-80 characters")
)

// WorkspaceProjectSettings stores independent, project-scoped default settings.
// Fields left nil/empty inherit from the user's personal defaults or system defaults.
type WorkspaceProjectSettings struct {
	Provider          string   `json:"provider,omitempty"`
	Model             string   `json:"model,omitempty"`
	Temperature       *float64 `json:"temperature,omitempty"`
	MaxTokens         *int     `json:"max_tokens,omitempty"`
	ContextWindow     *int     `json:"context_window,omitempty"`
	MaxSteps          *int     `json:"max_steps,omitempty"`
	ChainOfThought    string   `json:"chain_of_thought,omitempty"`
	DecisionsEnabled  *bool    `json:"decisions_enabled,omitempty"`
	MemoryEnabled     *bool    `json:"memory_enabled,omitempty"`
	SystemPromptExtra string   `json:"system_prompt_extra,omitempty"`
	UITheme           string   `json:"ui_theme,omitempty"`
	LookPreset        string   `json:"look_preset,omitempty"`
	MCPEnabled        []string `json:"mcp_enabled,omitempty"`
	SkillsAllow       []string `json:"skills_allow,omitempty"`
	PacksAllow        []string `json:"packs_allow,omitempty"`
}

// WorkspaceProject is a standalone project entity independent of any single folder.
// It is owned by one user (OwnerID) and can attach 0, 1, or many filesystem Folders.
type WorkspaceProject struct {
	ID          string                   `json:"id"`
	Name        string                   `json:"name"`
	Description string                   `json:"description,omitempty"`
	OwnerID     string                   `json:"owner_id"`
	Folders     []string                 `json:"folders"`
	Settings    WorkspaceProjectSettings `json:"settings"`
	CreatedAt   time.Time                `json:"created_at"`
	UpdatedAt   time.Time                `json:"updated_at"`
}

type workspaceProjectsFile struct {
	Projects []WorkspaceProject `json:"projects"`
}

// WorkspaceProjectStore persists standalone per-user projects in workspace_projects.json.
type WorkspaceProjectStore struct {
	mu       sync.Mutex
	path     string
	projects []WorkspaceProject
	loaded   bool
}

// DefaultWorkspaceProjectsPath returns the default storage path for standalone projects.
func DefaultWorkspaceProjectsPath(fallbackDir string) string {
	if strings.TrimSpace(fallbackDir) != "" {
		return filepath.Join(fallbackDir, "workspace_projects.json")
	}
	dir := GlobalConfigDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "workspace_projects.json")
}

// NewWorkspaceProjectStore constructs a store backed by path.
func NewWorkspaceProjectStore(path string) *WorkspaceProjectStore {
	return &WorkspaceProjectStore{
		path:     strings.TrimSpace(path),
		projects: []WorkspaceProject{},
	}
}

func generateProjectID() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "proj_" + strings.ReplaceAll(time.Now().UTC().Format("20060102150405.000"), ".", "")
	}
	return "proj_" + hex.EncodeToString(b[:])
}

func normalizeFolders(raw []string) []string {
	out := make([]string, 0, len(raw))
	seen := map[string]struct{}{}
	for _, f := range raw {
		cleaned := cleanProjectRoot(f)
		if cleaned == "" {
			continue
		}
		if _, ok := seen[cleaned]; ok {
			continue
		}
		seen[cleaned] = struct{}{}
		out = append(out, cleaned)
	}
	return out
}

func (s *WorkspaceProjectStore) loadLocked() error {
	if s.loaded {
		return nil
	}
	s.loaded = true
	if s.path == "" {
		return nil
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var file workspaceProjectsFile
	if err := json.Unmarshal(data, &file); err != nil {
		return err
	}
	s.projects = file.Projects
	if s.projects == nil {
		s.projects = []WorkspaceProject{}
	}
	for i := range s.projects {
		s.projects[i].Folders = normalizeFolders(s.projects[i].Folders)
	}
	return nil
}

func (s *WorkspaceProjectStore) saveLocked() error {
	if s.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(workspaceProjectsFile{Projects: s.projects}, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func (s *WorkspaceProjectStore) indexByIDLocked(id string) int {
	for i := range s.projects {
		if s.projects[i].ID == id {
			return i
		}
	}
	return -1
}

// Create stores a new standalone project with 0, 1, or many folders.
func (s *WorkspaceProjectStore) Create(p WorkspaceProject) (WorkspaceProject, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadLocked(); err != nil {
		return WorkspaceProject{}, err
	}
	name := strings.TrimSpace(p.Name)
	if name == "" || len(name) > 80 {
		return WorkspaceProject{}, ErrInvalidWorkspaceProjectName
	}
	now := time.Now().UTC()
	if strings.TrimSpace(p.ID) == "" {
		p.ID = generateProjectID()
	}
	p.Name = name
	p.Description = strings.TrimSpace(p.Description)
	p.OwnerID = strings.TrimSpace(p.OwnerID)
	p.Folders = normalizeFolders(p.Folders)
	p.CreatedAt = now
	p.UpdatedAt = now
	s.projects = append(s.projects, p)
	if err := s.saveLocked(); err != nil {
		return WorkspaceProject{}, err
	}
	return p, nil
}

// Get returns a project by ID.
func (s *WorkspaceProjectStore) Get(id string) (WorkspaceProject, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadLocked(); err != nil {
		return WorkspaceProject{}, false
	}
	idx := s.indexByIDLocked(strings.TrimSpace(id))
	if idx < 0 {
		return WorkspaceProject{}, false
	}
	p := s.projects[idx]
	p.Folders = append([]string{}, p.Folders...)
	return p, true
}

// ListForUser returns projects owned by userID (or all projects for admins).
func (s *WorkspaceProjectStore) ListForUser(userID string, isAdmin bool) []WorkspaceProject {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadLocked(); err != nil {
		return []WorkspaceProject{}
	}
	owner := strings.TrimSpace(userID)
	out := []WorkspaceProject{}
	for _, p := range s.projects {
		if !isAdmin && p.OwnerID != owner {
			continue
		}
		cp := p
		cp.Folders = append([]string{}, p.Folders...)
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out
}

// Update modifies a project's name, description, folders, and/or independent settings.
func (s *WorkspaceProjectStore) Update(id string, fn func(*WorkspaceProject) error) (WorkspaceProject, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadLocked(); err != nil {
		return WorkspaceProject{}, err
	}
	idx := s.indexByIDLocked(strings.TrimSpace(id))
	if idx < 0 {
		return WorkspaceProject{}, ErrWorkspaceProjectNotFound
	}
	cp := s.projects[idx]
	cp.Folders = append([]string{}, cp.Folders...)
	if err := fn(&cp); err != nil {
		return WorkspaceProject{}, err
	}
	cp.Name = strings.TrimSpace(cp.Name)
	if cp.Name == "" || len(cp.Name) > 80 {
		return WorkspaceProject{}, ErrInvalidWorkspaceProjectName
	}
	cp.Folders = normalizeFolders(cp.Folders)
	cp.UpdatedAt = time.Now().UTC()
	s.projects[idx] = cp
	if err := s.saveLocked(); err != nil {
		return WorkspaceProject{}, err
	}
	return cp, nil
}

// Delete removes a standalone project from the store.
func (s *WorkspaceProjectStore) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadLocked(); err != nil {
		return err
	}
	idx := s.indexByIDLocked(strings.TrimSpace(id))
	if idx < 0 {
		return ErrWorkspaceProjectNotFound
	}
	s.projects = append(s.projects[:idx], s.projects[idx+1:]...)
	return s.saveLocked()
}

// AddFolder attaches a folder path to a project (idempotent).
func (s *WorkspaceProjectStore) AddFolder(id, folder string) (WorkspaceProject, error) {
	return s.Update(id, func(p *WorkspaceProject) error {
		p.Folders = append(p.Folders, folder)
		return nil
	})
}

// RemoveFolder detaches a folder path from a project.
func (s *WorkspaceProjectStore) RemoveFolder(id, folder string) (WorkspaceProject, error) {
	target := cleanProjectRoot(folder)
	return s.Update(id, func(p *WorkspaceProject) error {
		filtered := make([]string, 0, len(p.Folders))
		for _, f := range p.Folders {
			if cleanProjectRoot(f) == target {
				continue
			}
			filtered = append(filtered, f)
		}
		p.Folders = filtered
		return nil
	})
}
