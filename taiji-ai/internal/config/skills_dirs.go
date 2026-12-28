package config

import (
	"os"
	"path/filepath"
	"strings"
)

const skillsSubdir = "skills"

// GlobalSkillsDir returns the user-level skills directory (~/.config/taiji/skills).
func GlobalSkillsDir() string {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "taiji", skillsSubdir)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "taiji", skillsSubdir)
}

// ProjectSkillsDir returns the project skills directory (managed or local runtime).
func ProjectSkillsDir(root string) string {
	return filepath.Join(RuntimeDir(root), skillsSubdir)
}

// DefaultSkillsDirs returns skill search paths: project-local first, then global, then bundled.
func DefaultSkillsDirs(root string) []string {
	dirs, _ := DefaultSkillsDirsWithScopes(root)
	return dirs
}

// DefaultSkillsDirsWithScopes returns skill search paths alongside their scope labels
// ("project", "user", "global").
func DefaultSkillsDirsWithScopes(root string) ([]string, []string) {
	var dirs []string
	var scopes []string
	if dir := ProjectSkillsDir(root); dir != "" {
		dirs = append(dirs, dir)
		scopes = append(scopes, "project")
	}
	if dir := GlobalSkillsDir(); dir != "" {
		dirs = append(dirs, dir)
		scopes = append(scopes, "user")
	}
	if dir := BundledSkillsDir(root); dir != "" {
		dirs = append(dirs, dir)
		scopes = append(scopes, "global")
	}
	return dirs, scopes
}

// InferSkillScopes returns matching scope tags for configured skill directories.
func InferSkillScopes(root string, dirs []string) []string {
	proj := filepath.Clean(ProjectSkillsDir(root))
	user := filepath.Clean(GlobalSkillsDir())
	bundled := BundledSkillsDir(root)
	if bundled != "" {
		bundled = filepath.Clean(bundled)
	}
	scopes := make([]string, len(dirs))
	for i, d := range dirs {
		clean := filepath.Clean(strings.TrimSpace(d))
		switch {
		case proj != "" && clean == proj:
			scopes[i] = "project"
		case user != "" && clean == user:
			scopes[i] = "user"
		case bundled != "" && clean == bundled:
			scopes[i] = "global"
		default:
			scopes[i] = "custom"
		}
	}
	return scopes
}

// BundledSkillsDir returns taiji-ai/global/skills when present (shipped skills).
func BundledSkillsDir(projectRoot string) string {
	projectRoot = strings.TrimSpace(projectRoot)
	candidates := []string{}
	if projectRoot != "" {
		candidates = append(candidates,
			filepath.Join(projectRoot, "taiji-ai", "global", "skills"),
			filepath.Join(projectRoot, "global", "skills"),
		)
	}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), "global", "skills"))
	}
	for _, dir := range candidates {
		if skillsDirExists(dir) {
			return dir
		}
	}
	return ""
}

func skillsDirExists(dir string) bool {
	info, err := os.Stat(dir)
	return err == nil && info.IsDir()
}

func ensureSkillsDirs(cfg *Config) {
	if cfg == nil || len(cfg.Skills.Dirs) > 0 {
		return
	}
	cfg.Skills.Dirs = DefaultSkillsDirs(cfg.Root)
}
