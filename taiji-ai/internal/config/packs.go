package config

import (
	"os"
	"path/filepath"
)

const packsSubdir = "packs"

// PacksConfig controls context pack folders and assembly.
type PacksConfig struct {
	Enabled        *bool    `yaml:"enabled,omitempty"`
	Dirs           []string `yaml:"dirs,omitempty"`
	MaxChars       int      `yaml:"max_chars,omitempty"`
	KeywordBM25    *bool    `yaml:"keyword_bm25,omitempty"`
	Semantic       *bool    `yaml:"semantic,omitempty"`
	SemanticTopK   int      `yaml:"semantic_top_k,omitempty"`
	MinBM25Score   float32  `yaml:"min_bm25_score,omitempty"`
	MinSemanticScore float32 `yaml:"min_semantic_score,omitempty"`
	RAGCollection  string   `yaml:"rag_collection,omitempty"`
}

func defaultPacksConfig() PacksConfig {
	enabled := true
	keywordBM25 := true
	semantic := true
	return PacksConfig{
		Enabled:     &enabled,
		KeywordBM25: &keywordBM25,
		Semantic:    &semantic,
	}
}

// ResolvedPacks returns packs config with defaults.
func (c *Config) ResolvedPacks() PacksConfig {
	if c == nil {
		return defaultPacksConfig()
	}
	out := c.Packs
	if out.Enabled == nil {
		def := defaultPacksConfig()
		out.Enabled = def.Enabled
	}
	if out.KeywordBM25 == nil {
		out.KeywordBM25 = defaultPacksConfig().KeywordBM25
	}
	if out.Semantic == nil {
		out.Semantic = defaultPacksConfig().Semantic
	}
	return out
}

func (p PacksConfig) EnabledOrDefault() bool {
	if p.Enabled == nil {
		return true
	}
	return *p.Enabled
}

func (p PacksConfig) MaxCharsOrDefault() int {
	if p.MaxChars <= 0 {
		return 16000
	}
	return p.MaxChars
}

func (p PacksConfig) KeywordBM25OrDefault() bool {
	if p.KeywordBM25 == nil {
		return true
	}
	return *p.KeywordBM25
}

func (p PacksConfig) SemanticOrDefault() bool {
	if p.Semantic == nil {
		return true
	}
	return *p.Semantic
}

func (p PacksConfig) SemanticTopKOrDefault() int {
	if p.SemanticTopK <= 0 {
		return 4
	}
	return p.SemanticTopK
}

func (p PacksConfig) MinBM25ScoreOrDefault() float32 {
	if p.MinBM25Score <= 0 {
		return 0.45
	}
	return p.MinBM25Score
}

func (p PacksConfig) MinSemanticScoreOrDefault() float32 {
	if p.MinSemanticScore <= 0 {
		return 0.55
	}
	return p.MinSemanticScore
}

// GlobalPacksDir returns $XDG_CONFIG_HOME/taiji/packs (default ~/.config/taiji/packs).
func GlobalPacksDir() string {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "taiji", packsSubdir)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "taiji", packsSubdir)
}

// ProjectPacksDir returns the project packs directory:
//   - Project Mode (notebooks/<slug>): <notebook>/packs
//   - Folder Mode (local: true):       <folder>/.taiji/packs
//   - Other roots:                     <RuntimeDir(root)>/packs
func ProjectPacksDir(root string) string {
	if IsProjectNotebookDir(root) {
		return ProjectNotebookPacksDir(root)
	}
	return filepath.Join(RuntimeDir(root), packsSubdir)
}

// ProjectPacksLegacyDir returns the old managed-hash packs directory for notebook projects
// so existing packs can be migrated once to <notebook>/packs.
func ProjectPacksLegacyDir(root string) string {
	if !IsProjectNotebookDir(root) {
		return ""
	}
	managed := ManagedRuntimeDir(root)
	if managed == "" {
		return ""
	}
	return filepath.Join(managed, packsSubdir)
}

// RepoPacksDirs returns existing .taiji/packs directories from enabled project repos (read-only tier).
func RepoPacksDirs(repos []ProjectRepo) []string {
	var out []string
	seen := map[string]struct{}{}
	for _, repo := range NormalizeRepos(repos) {
		if !repo.IsEnabled() || repo.Path == "" {
			continue
		}
		dir := filepath.Join(filepath.Clean(repo.Path), dirName, packsSubdir)
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			continue
		}
		if _, dup := seen[dir]; dup {
			continue
		}
		seen[dir] = struct{}{}
		out = append(out, dir)
	}
	return out
}

// DefaultPacksDirs returns pack search paths (project, global).
// Standalone chats omit the project bucket and use GlobalPacksDir only.
func DefaultPacksDirs(root string) []string {
	var out []string
	if root != "" && !IsStandaloneChatsRoot(root) {
		if dir := ProjectPacksDir(root); dir != "" {
			out = append(out, dir)
		}
	}
	if dir := GlobalPacksDir(); dir != "" {
		out = append(out, dir)
	}
	return out
}

// DefaultPacksDirsForConfig returns pack search paths in priority order:
// project -> enabled repo .taiji/packs (read-only) -> global.
func DefaultPacksDirsForConfig(cfg *Config) []string {
	if cfg == nil {
		return DefaultPacksDirs("")
	}
	var out []string
	seen := map[string]struct{}{}
	add := func(dir string) {
		if dir == "" {
			return
		}
		clean := filepath.Clean(dir)
		if _, dup := seen[clean]; dup {
			return
		}
		seen[clean] = struct{}{}
		out = append(out, clean)
	}
	if cfg.Root != "" && !IsStandaloneChatsRoot(cfg.Root) {
		add(ProjectPacksDir(cfg.Root))
	}
	for _, repoDir := range RepoPacksDirs(cfg.Repos) {
		add(repoDir)
	}
	add(GlobalPacksDir())
	return out
}

func ensurePacksDirs(cfg *Config) {
	if cfg == nil || len(cfg.Packs.Dirs) > 0 {
		return
	}
	cfg.Packs.Dirs = DefaultPacksDirsForConfig(cfg)
}
