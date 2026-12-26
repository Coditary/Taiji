package config

import (
	"os"
	"path/filepath"
	"strings"
)

// ProjectOverrides stores explicit project-scoped overrides over global settings.
// Nil pointers, empty strings, and nil slices/maps mean "inherit from global settings".
type ProjectOverrides struct {
	// Model overrides
	Provider      string   `yaml:"provider,omitempty" json:"provider,omitempty"`
	Model         string   `yaml:"model,omitempty" json:"model,omitempty"`
	Temperature   *float64 `yaml:"temperature,omitempty" json:"temperature,omitempty"`
	MaxTokens     *int     `yaml:"max_tokens,omitempty" json:"max_tokens,omitempty"`
	ContextWindow *int     `yaml:"context_window,omitempty" json:"context_window,omitempty"`

	// Agent & Behaviour overrides
	MaxSteps         *int     `yaml:"max_steps,omitempty" json:"max_steps,omitempty"`
	DecisionsEnabled *bool    `yaml:"decisions_enabled,omitempty" json:"decisions_enabled,omitempty"`
	MemoryEnabled    *bool    `yaml:"memory_enabled,omitempty" json:"memory_enabled,omitempty"`
	CouncilEnabled   *bool    `yaml:"council_enabled,omitempty" json:"council_enabled,omitempty"`
	CouncilActors    []string `yaml:"council_actors,omitempty" json:"council_actors,omitempty"`
	ChainOfThought   string   `yaml:"chain_of_thought,omitempty" json:"chain_of_thought,omitempty"`

	// Tools & Skills overrides (only explicitly overridden entries are stored).
	MCPPolicy         map[string]bool   `yaml:"mcp_policy,omitempty" json:"mcp_policy,omitempty"`
	SkillsPolicy      map[string]string `yaml:"skills_policy,omitempty" json:"skills_policy,omitempty"`
	BuiltinToolPolicy map[string]string `yaml:"builtin_tool_policy,omitempty" json:"builtin_tool_policy,omitempty"`

	// Global Packs opt-in:
	// nil  -> unset (legacy default: all global packs enabled)
	// &[]  -> explicitly no global packs enabled for this project
	// &[.] -> only the listed global pack folder names are enabled
	EnabledGlobalPacks *[]string `yaml:"enabled_global_packs,omitempty" json:"enabled_global_packs,omitempty"`

	// Global Sources mode overrides (global source ID -> "pin" | "idx" | "off").
	// Absent entries inherit the global source's default mode.
	GlobalSourceOverrides map[string]string `yaml:"global_source_overrides,omitempty" json:"global_source_overrides,omitempty"`
}

// Normalize trims strings, validates enum values, and strips empty maps so YAML stays minimal.
func (p ProjectOverrides) Normalize() ProjectOverrides {
	out := ProjectOverrides{
		Provider:         strings.TrimSpace(p.Provider),
		Model:            strings.TrimSpace(p.Model),
		Temperature:      p.Temperature,
		MaxTokens:        p.MaxTokens,
		ContextWindow:    p.ContextWindow,
		MaxSteps:         p.MaxSteps,
		DecisionsEnabled: p.DecisionsEnabled,
		MemoryEnabled:    p.MemoryEnabled,
		CouncilEnabled:   p.CouncilEnabled,
		ChainOfThought:   strings.TrimSpace(p.ChainOfThought),
	}
	if len(p.CouncilActors) > 0 {
		for _, a := range p.CouncilActors {
			if trimmed := strings.TrimSpace(a); trimmed != "" {
				out.CouncilActors = append(out.CouncilActors, trimmed)
			}
		}
	}
	if len(p.MCPPolicy) > 0 {
		for k, v := range p.MCPPolicy {
			key := strings.TrimSpace(k)
			if key == "" {
				continue
			}
			if out.MCPPolicy == nil {
				out.MCPPolicy = map[string]bool{}
			}
			out.MCPPolicy[key] = v
		}
	}
	if len(p.SkillsPolicy) > 0 {
		for k, v := range p.SkillsPolicy {
			key := strings.TrimSpace(k)
			val := strings.ToLower(strings.TrimSpace(v))
			if key == "" || (val != "auto" && val != "pinned" && val != "off") {
				continue
			}
			if out.SkillsPolicy == nil {
				out.SkillsPolicy = map[string]string{}
			}
			out.SkillsPolicy[key] = val
		}
	}
	if len(p.BuiltinToolPolicy) > 0 {
		for k, v := range p.BuiltinToolPolicy {
			key := strings.TrimSpace(k)
			val := strings.ToLower(strings.TrimSpace(v))
			if key == "" || (val != "allow" && val != "ask" && val != "deny") {
				continue
			}
			if out.BuiltinToolPolicy == nil {
				out.BuiltinToolPolicy = map[string]string{}
			}
			out.BuiltinToolPolicy[key] = val
		}
	}
	if p.EnabledGlobalPacks != nil {
		cleaned := make([]string, 0, len(*p.EnabledGlobalPacks))
		seen := map[string]struct{}{}
		for _, name := range *p.EnabledGlobalPacks {
			trimmed := strings.TrimSpace(name)
			if trimmed == "" {
				continue
			}
			low := strings.ToLower(trimmed)
			if _, dup := seen[low]; dup {
				continue
			}
			seen[low] = struct{}{}
			cleaned = append(cleaned, trimmed)
		}
		out.EnabledGlobalPacks = &cleaned
	}
	if len(p.GlobalSourceOverrides) > 0 {
		for k, v := range p.GlobalSourceOverrides {
			key := strings.TrimSpace(k)
			val := strings.ToLower(strings.TrimSpace(v))
			if key == "" || (val != "pin" && val != "idx" && val != "off") {
				continue
			}
			if out.GlobalSourceOverrides == nil {
				out.GlobalSourceOverrides = map[string]string{}
			}
			out.GlobalSourceOverrides[key] = val
		}
	}
	return out
}

// GlobalSourcesDir returns $XDG_CONFIG_HOME/taiji/sources (default ~/.config/taiji/sources).
func GlobalSourcesDir() string {
	dir := GlobalConfigDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "sources")
}

// GlobalArtifactsDir returns $XDG_CONFIG_HOME/taiji/artifacts (default ~/.config/taiji/artifacts).
func GlobalArtifactsDir() string {
	dir := GlobalConfigDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "artifacts")
}

// ProjectArtifactsDir returns the centralized artifacts directory for a workspace mode:
//   - Standalone Chats / empty root: $XDG_CONFIG_HOME/taiji/artifacts
//   - Project Mode (notebooks/<slug>): $XDG_CONFIG_HOME/taiji/notebooks/<slug>/artifacts
//   - Folder Mode (other roots):     $XDG_CONFIG_HOME/taiji/artifacts/folders/<base>-<hash8>
func ProjectArtifactsDir(root string) string {
	trimmed := strings.TrimSpace(root)
	if trimmed == "" || IsStandaloneChatsRoot(trimmed) {
		return GlobalArtifactsDir()
	}
	if IsProjectNotebookDir(trimmed) {
		return ProjectNotebookArtifactsDir(trimmed)
	}
	base := GlobalArtifactsDir()
	if base == "" {
		return ""
	}
	clean := cleanProjectRoot(trimmed)
	slug := strings.TrimSpace(filepath.Base(clean))
	if slug == "" || slug == "." || slug == string(filepath.Separator) {
		slug = "folder"
	}
	key := ProjectKey(clean)
	if len(key) > 8 {
		key = key[:8]
	}
	if key == "" {
		return filepath.Join(base, "folders", slug)
	}
	return filepath.Join(base, "folders", slug+"-"+key)
}

// NotebooksDir returns ~/.config/taiji/notebooks (honoring XDG_CONFIG_HOME).
func NotebooksDir() string {
	dir := GlobalConfigDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "notebooks")
}

// IsProjectNotebookDir reports whether root is a project directory directly under NotebooksDir().
func IsProjectNotebookDir(root string) bool {
	nb := NotebooksDir()
	if nb == "" {
		return false
	}
	clean := cleanProjectRoot(root)
	if clean == "" {
		return false
	}
	cleanNB := filepath.Clean(nb)
	return filepath.Dir(clean) == cleanNB && clean != cleanNB
}

// ProjectNotebookDir returns ~/.config/taiji/notebooks/<slug> (honoring XDG_CONFIG_HOME).
// If root is already directly under NotebooksDir(), it is returned cleaned.
func ProjectNotebookDir(root string) string {
	nb := NotebooksDir()
	if nb == "" {
		return ""
	}
	if IsProjectNotebookDir(root) {
		return cleanProjectRoot(root)
	}
	name := strings.TrimSpace(filepath.Base(cleanProjectRoot(root)))
	if name == "" || name == "." || name == string(filepath.Separator) {
		name = "default"
	}
	return filepath.Join(nb, name)
}

// ProjectNotebookSubdir returns a named subdirectory inside ProjectNotebookDir(root).
func ProjectNotebookSubdir(root, subdir string) string {
	dir := ProjectNotebookDir(root)
	if dir == "" || strings.TrimSpace(subdir) == "" {
		return ""
	}
	return filepath.Join(dir, strings.TrimSpace(subdir))
}

// ProjectNotebookMemoryDir returns ~/.config/taiji/notebooks/<slug>/memory.
func ProjectNotebookMemoryDir(root string) string {
	return ProjectNotebookSubdir(root, memorySubdir)
}

// ProjectNotebookPacksDir returns ~/.config/taiji/notebooks/<slug>/packs.
func ProjectNotebookPacksDir(root string) string {
	return ProjectNotebookSubdir(root, packsSubdir)
}

// ProjectNotebookSourcesDir returns ~/.config/taiji/notebooks/<slug>/sources.
func ProjectNotebookSourcesDir(root string) string {
	return ProjectNotebookSubdir(root, "sources")
}

// ProjectNotebookArtifactsDir returns ~/.config/taiji/notebooks/<slug>/artifacts.
func ProjectNotebookArtifactsDir(root string) string {
	return ProjectNotebookSubdir(root, "artifacts")
}

// ProjectInstructionsPath returns ~/.config/taiji/notebooks/<project>/instructions.md
// (honoring XDG_CONFIG_HOME).
func ProjectInstructionsPath(projectRoot string) string {
	dir := ProjectNotebookDir(projectRoot)
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "instructions.md")
}

// LoadProjectInstructions reads the project's multi-line instructions.md when present.
func LoadProjectInstructions(projectRoot string) (string, bool, error) {
	path := ProjectInstructionsPath(projectRoot)
	if path == "" {
		return "", false, nil
	}
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return "", false, nil
	}
	return text, true, nil
}
