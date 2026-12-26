package config

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	// RepoPresetReadOnly allows read, list, search, and inspect tools only.
	RepoPresetReadOnly = "read_only"
	// RepoPresetReadEdit allows reading and editing files, while blocking shell/command execution.
	RepoPresetReadEdit = "read_edit"
	// RepoPresetFull allows all repository-scoped tools including shell and test runners.
	RepoPresetFull = "full"
)

// ProjectRepo configures a named repository attached to a project.
type ProjectRepo struct {
	Name        string            `yaml:"name" json:"name"`
	Path        string            `yaml:"path" json:"path"`
	Description string            `yaml:"description,omitempty" json:"description,omitempty"`
	Preset      string            `yaml:"preset,omitempty" json:"preset,omitempty"`
	Enabled     *bool             `yaml:"enabled,omitempty" json:"enabled,omitempty"`
	Tools       map[string]string `yaml:"tools,omitempty" json:"tools,omitempty"`
}

// IsEnabled reports whether the repository is enabled (defaults to true when unset).
func (r ProjectRepo) IsEnabled() bool {
	if r.Enabled == nil {
		return true
	}
	return *r.Enabled
}

// PathExists reports whether r.Path exists on disk and is a directory.
func (r ProjectRepo) PathExists() bool {
	p := strings.TrimSpace(r.Path)
	if p == "" {
		return false
	}
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

// IsGitRepo reports whether r.Path contains a .git directory or file (worktree/submodule).
func (r ProjectRepo) IsGitRepo() bool {
	p := strings.TrimSpace(r.Path)
	if p == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(p, ".git"))
	return err == nil
}

// NormalizeRepoPreset returns a valid preset, defaulting to read_edit.
func NormalizeRepoPreset(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case RepoPresetReadOnly, "readonly", "read-only":
		return RepoPresetReadOnly
	case RepoPresetFull, "full_shell", "full/shell", "shell":
		return RepoPresetFull
	case RepoPresetReadEdit, "read+edit", "read-edit", "":
		return RepoPresetReadEdit
	default:
		return RepoPresetReadEdit
	}
}

// DefaultRepoName returns the default display/tool alias for a repository path.
func DefaultRepoName(path string) string {
	clean := cleanProjectRoot(path)
	if clean == "" {
		return ""
	}
	return filepath.Base(clean)
}

// NormalizeRepos cleans paths, fills default aliases from folder basenames,
// enforces unique aliases (auto-suffixing duplicates as name-2, name-3, ...),
// normalizes presets, defaults Enabled to true, trims 1-line descriptions,
// and filters explicit tool overrides to valid effects (allow, ask, deny).
func NormalizeRepos(raw []ProjectRepo) []ProjectRepo {
	if len(raw) == 0 {
		return nil
	}
	out := make([]ProjectRepo, 0, len(raw))
	used := map[string]struct{}{}
	for _, r := range raw {
		p := cleanProjectRoot(r.Path)
		if p == "" {
			continue
		}
		baseName := strings.TrimSpace(r.Name)
		if baseName == "" {
			baseName = DefaultRepoName(p)
		}
		alias := baseName
		lower := strings.ToLower(alias)
		if _, dup := used[lower]; dup {
			for n := 2; ; n++ {
				cand := fmt.Sprintf("%s-%d", baseName, n)
				candLower := strings.ToLower(cand)
				if _, exists := used[candLower]; !exists {
					alias = cand
					lower = candLower
					break
				}
			}
		}
		used[lower] = struct{}{}

		desc := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(r.Description, "\r", " "), "\n", " "))
		enabled := true
		if r.Enabled != nil {
			enabled = *r.Enabled
		}
		preset := NormalizeRepoPreset(r.Preset)

		var cleanedTools map[string]string
		for k, v := range r.Tools {
			toolName := strings.TrimSpace(k)
			eff := strings.ToLower(strings.TrimSpace(v))
			if toolName == "" {
				continue
			}
			if eff != "allow" && eff != "ask" && eff != "deny" {
				continue
			}
			if cleanedTools == nil {
				cleanedTools = make(map[string]string)
			}
			cleanedTools[toolName] = eff
		}
		out = append(out, ProjectRepo{
			Name:        alias,
			Path:        p,
			Description: desc,
			Preset:      preset,
			Enabled:     &enabled,
			Tools:       cleanedTools,
		})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// FindRepo locates a repository by alias (exact match preferred, then case-insensitive).
func FindRepo(repos []ProjectRepo, name string) (ProjectRepo, bool) {
	target := strings.TrimSpace(name)
	if target == "" {
		return ProjectRepo{}, false
	}
	for _, r := range repos {
		if strings.TrimSpace(r.Name) == target {
			return r, true
		}
	}
	lower := strings.ToLower(target)
	for _, r := range repos {
		if strings.ToLower(strings.TrimSpace(r.Name)) == lower {
			return r, true
		}
	}
	return ProjectRepo{}, false
}

var repoReadTools = map[string]bool{
	"list_dir":        true,
	"glob_search":     true,
	"workspace_find":  true,
	"grep":            true,
	"read_file":       true,
	"go_symbol_intel": true,
	"symbol_lookup":   true,
	"file_outline":    true,
	"git_inspect":     true,
	"read_lints":      true,
}

var repoEditTools = map[string]bool{
	"write_file":    true,
	"edit_file":     true,
	"batch_edit":    true,
	"manage_file":   true,
	"delete_file":   true,
	"edit_notebook": true,
}

var repoShellTools = map[string]bool{
	"shell":      true,
	"bg_process": true,
	"run_tests":  true,
	"verify":     true,
}

// RepoToolEffect returns the effective permission ("allow", "ask", "deny") for
// a tool on repo. Explicit per-tool overrides (exact name, then "*") win;
// otherwise the repo Preset determines the effect.
func RepoToolEffect(repo ProjectRepo, tool string) string {
	t := strings.TrimSpace(tool)
	if len(repo.Tools) > 0 {
		if eff := strings.ToLower(strings.TrimSpace(repo.Tools[t])); eff == "allow" || eff == "ask" || eff == "deny" {
			return eff
		}
		if eff := strings.ToLower(strings.TrimSpace(repo.Tools["*"])); eff == "allow" || eff == "ask" || eff == "deny" {
			return eff
		}
	}
	switch NormalizeRepoPreset(repo.Preset) {
	case RepoPresetReadOnly:
		if repoReadTools[t] {
			return "allow"
		}
		if repoEditTools[t] || repoShellTools[t] {
			return "deny"
		}
	case RepoPresetFull:
		if repoReadTools[t] || repoEditTools[t] || repoShellTools[t] {
			return "allow"
		}
	case RepoPresetReadEdit:
		if repoReadTools[t] || repoEditTools[t] {
			return "allow"
		}
		if repoShellTools[t] {
			return "deny"
		}
	}
	return ""
}

// FormatReposSystemPrompt describes all active (enabled) project repositories,
// their preset, [git] status, optional 1-line description, and the mandatory
// `repo` parameter contract for the agent system prompt.
func FormatReposSystemPrompt(repos []ProjectRepo) string {
	norm := NormalizeRepos(repos)
	if len(norm) == 0 {
		return ""
	}
	var lines []string
	for _, r := range norm {
		if !r.IsEnabled() {
			continue
		}
		var tags []string
		tags = append(tags, r.Preset)
		if r.IsGitRepo() {
			tags = append(tags, "git")
		}
		if !r.PathExists() {
			tags = append(tags, "missing")
		}
		line := fmt.Sprintf("- `%s`: `%s`", r.Name, r.Path)
		for _, tag := range tags {
			if tag == "git" || tag == "missing" {
				line += " [" + tag + "]"
			}
		}
		line += fmt.Sprintf(" (permissions: %s)", r.Preset)
		if r.Description != "" {
			line += " — " + r.Description
		}
		if len(r.Tools) > 0 {
			keys := make([]string, 0, len(r.Tools))
			for k := range r.Tools {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			parts := make([]string, 0, len(keys))
			for _, k := range keys {
				parts = append(parts, k+"="+r.Tools[k])
			}
			line += fmt.Sprintf(" (overrides: %s)", strings.Join(parts, ", "))
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("## Project repos\n")
	b.WriteString("This project contains multiple named repos. When calling any repo, file, search, git, lint, test, or shell tool, you MUST pass the `repo` argument set to one of the active repo aliases below. Relative paths and shell `cwd` resolve inside that repo's root directory.\n")
	for _, line := range lines {
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return strings.TrimRight(b.String(), "\n")
}
