package skills

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	ScopeProject = "project"
	ScopeUser    = "user"
	ScopeGlobal  = "global"
	ScopeCustom  = "custom"
)

// ReservedSubcommands lists /skills subcommand keywords that collide with skill names.
var ReservedSubcommands = []string{"list", "reload", "info"}

// IsReservedName reports whether name collides with a /skills management subcommand.
func IsReservedName(name string) bool {
	key := skillLookupKey(name)
	for _, r := range ReservedSubcommands {
		if key == r {
			return true
		}
	}
	return false
}

// ShadowedEntry records a lower-precedence skill overridden by a higher-precedence scope.
type ShadowedEntry struct {
	Scope string `json:"scope"`
	Path  string `json:"path"`
}

// LoadError records a skill file that failed to read or parse.
type LoadError struct {
	Name  string `json:"name"`
	Scope string `json:"scope"`
	Path  string `json:"path"`
	Error string `json:"error"`
}

// Report summarizes a full skill directory scan and optional reload delta.
type Report struct {
	Skills       []Skill     `json:"skills"`
	Errors       []LoadError `json:"errors"`
	ReloadedAt   time.Time   `json:"reloaded_at"`
	AddedCount   int         `json:"added_count"`
	UpdatedCount int         `json:"updated_count"`
	RemovedCount int         `json:"removed_count"`
}

// Skill is a loaded SKILL.md document.
type Skill struct {
	Name                   string
	Description            string
	Body                   string
	Path                   string
	Scope                  string
	BodyTokens             int
	RequiredTools          []string
	BundledFiles           []string
	DefaultDecision        string
	DisableModelInvocation bool
	Warnings               []string
	Shadowed               []ShadowedEntry
}

// Loader scans skill directories for SKILL.md files.
type Loader struct {
	dirs   []string
	scopes []string

	mu     sync.Mutex
	hashes map[string]string
}

// NewLoader creates a skill loader.
func NewLoader(dirs []string) *Loader {
	return &Loader{dirs: append([]string(nil), dirs...)}
}

// NewLoaderWithScopes creates a skill loader with explicit scope tags matching dirs.
func NewLoaderWithScopes(dirs []string, scopes []string) *Loader {
	return &Loader{
		dirs:   append([]string(nil), dirs...),
		scopes: append([]string(nil), scopes...),
	}
}

func (l *Loader) scopeForIndex(i int) string {
	if i >= 0 && i < len(l.scopes) {
		if s := strings.TrimSpace(l.scopes[i]); s != "" {
			return s
		}
	}
	return ScopeCustom
}

// LoadAll returns all valid active skills found in configured directories,
// ordered by directory precedence (project > user > global).
func (l *Loader) LoadAll() ([]Skill, error) {
	report, err := l.scan(false)
	if err != nil {
		return nil, err
	}
	return report.Skills, nil
}

// LoadReport scans all configured directories and returns active skills,
// shadowed metadata, warnings, and per-file parse errors.
func (l *Loader) LoadReport() (Report, error) {
	return l.scan(false)
}

// Reload rescans all configured directories and computes added/updated/removed counts
// relative to the previous scan.
func (l *Loader) Reload() (Report, error) {
	return l.scan(true)
}

func (l *Loader) scan(forceDelta bool) (Report, error) {
	var out []Skill
	var errs []LoadError
	byKey := map[string]int{}
	currHashes := map[string]string{}

	for i, dir := range l.dirs {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}
		scope := l.scopeForIndex(i)
		entries, err := os.ReadDir(dir)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return Report{}, err
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			skillDir := filepath.Join(dir, e.Name())
			path := filepath.Join(skillDir, "SKILL.md")
			raw, err := os.ReadFile(path)
			if err != nil {
				if os.IsNotExist(err) {
					continue
				}
				errs = append(errs, LoadError{
					Name:  e.Name(),
					Scope: scope,
					Path:  path,
					Error: err.Error(),
				})
				continue
			}
			sum := sha256.Sum256(raw)
			currHashes[path] = hex.EncodeToString(sum[:])

			skill, parseErr := parseSkillBytes(path, raw, scope)
			if parseErr != nil {
				errs = append(errs, LoadError{
					Name:  e.Name(),
					Scope: scope,
					Path:  path,
					Error: parseErr.Error(),
				})
				continue
			}
			skill.BundledFiles = listBundledFiles(skillDir)

			key := skillLookupKey(skill.Name)
			if idx, exists := byKey[key]; exists {
				out[idx].Shadowed = append(out[idx].Shadowed, ShadowedEntry{
					Scope: skill.Scope,
					Path:  skill.Path,
				})
				continue
			}
			byKey[key] = len(out)
			out = append(out, skill)
		}
	}

	report := Report{
		Skills:     out,
		Errors:     errs,
		ReloadedAt: time.Now().UTC(),
	}

	l.mu.Lock()
	prev := l.hashes
	l.hashes = currHashes
	l.mu.Unlock()

	if prev != nil || forceDelta {
		if prev == nil {
			report.AddedCount = len(currHashes)
		} else {
			for p, h := range currHashes {
				old, ok := prev[p]
				if !ok {
					report.AddedCount++
				} else if old != h {
					report.UpdatedCount++
				}
			}
			for p := range prev {
				if _, ok := currHashes[p]; !ok {
					report.RemovedCount++
				}
			}
		}
	}

	return report, nil
}

// LoadFile parses a SKILL.md file with optional YAML frontmatter.
func LoadFile(path string) (Skill, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Skill{}, err
	}
	skill, err := parseSkillBytes(path, raw, ScopeCustom)
	if err != nil {
		return Skill{}, err
	}
	skill.BundledFiles = listBundledFiles(filepath.Dir(path))
	return skill, nil
}

func estimateSkillTokens(body string) int {
	n := len(strings.TrimSpace(body))
	if n == 0 {
		return 0
	}
	return (n + 3) / 4
}

func listBundledFiles(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		name := e.Name()
		if name == "SKILL.md" || strings.HasPrefix(name, ".") {
			continue
		}
		if e.IsDir() {
			name += "/"
		}
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func parseSkillBytes(path string, raw []byte, scope string) (Skill, error) {
	content := strings.ReplaceAll(string(raw), "\r\n", "\n")
	name := filepath.Base(filepath.Dir(path))
	meta, err := parseFrontmatter(content)
	if err != nil {
		return Skill{}, err
	}
	if meta.name != "" {
		name = meta.name
	}
	var warnings []string
	if IsReservedName(name) {
		warnings = append(warnings, fmt.Sprintf("reserved name %q collides with /skills %s", name, skillLookupKey(name)))
	}
	body := strings.TrimSpace(meta.body)
	return Skill{
		Name:                   name,
		Description:            meta.description,
		Body:                   body,
		Path:                   path,
		Scope:                  scope,
		BodyTokens:             estimateSkillTokens(body),
		RequiredTools:          meta.requiredTools,
		DefaultDecision:        meta.defaultDecision,
		DisableModelInvocation: meta.disableModelInvocation,
		Warnings:               warnings,
	}, nil
}

type frontmatter struct {
	name                   string
	description            string
	body                   string
	disableModelInvocation bool
	requiredTools          []string
	defaultDecision        string
}

func parseFrontmatter(content string) (frontmatter, error) {
	meta := frontmatter{body: content}
	if !strings.HasPrefix(content, "---\n") {
		return meta, nil
	}
	parts := strings.SplitN(content, "\n---\n", 2)
	if len(parts) != 2 {
		return frontmatter{}, fmt.Errorf("parse error: unclosed frontmatter")
	}
	meta.body = parts[1]
	inToolsList := false
	for _, rawLine := range strings.Split(parts[0], "\n") {
		line := strings.TrimPrefix(rawLine, "---")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if inToolsList && strings.HasPrefix(trimmed, "- ") {
			item := strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))
			item = strings.Trim(item, `"'`)
			if item != "" {
				meta.requiredTools = append(meta.requiredTools, item)
			}
			continue
		}
		if !strings.HasPrefix(trimmed, "- ") {
			inToolsList = false
		}
		if strings.HasPrefix(trimmed, "name:") {
			meta.name = strings.Trim(strings.TrimSpace(strings.TrimPrefix(trimmed, "name:")), `"'`)
		}
		if strings.HasPrefix(trimmed, "description:") {
			meta.description = strings.Trim(strings.TrimSpace(strings.TrimPrefix(trimmed, "description:")), `"'`)
		}
		if strings.HasPrefix(trimmed, "decision-profile:") {
			meta.defaultDecision = strings.Trim(strings.TrimSpace(strings.TrimPrefix(trimmed, "decision-profile:")), `"'`)
		} else if strings.HasPrefix(trimmed, "decision_profile:") {
			meta.defaultDecision = strings.Trim(strings.TrimSpace(strings.TrimPrefix(trimmed, "decision_profile:")), `"'`)
		}
		for _, key := range []string{"tools:", "required-tools:", "required_tools:", "permissions:"} {
			if strings.HasPrefix(trimmed, key) {
				rest := strings.TrimSpace(strings.TrimPrefix(trimmed, key))
				if rest == "" {
					inToolsList = true
				} else {
					meta.requiredTools = append(meta.requiredTools, parseFrontmatterList(rest)...)
				}
				break
			}
		}
		if _, val, ok := frontmatterBool(trimmed, "disable-model-invocation"); ok {
			meta.disableModelInvocation = val
		} else if _, val, ok := frontmatterBool(trimmed, "disable_model_invocation"); ok {
			meta.disableModelInvocation = val
		}
	}
	return meta, nil
}

func parseFrontmatterList(raw string) []string {
	raw = strings.TrimSpace(raw)
	raw = strings.TrimPrefix(raw, "[")
	raw = strings.TrimSuffix(raw, "]")
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		item := strings.Trim(strings.TrimSpace(part), `"'`)
		if item != "" {
			out = append(out, item)
		}
	}
	return out
}

func frontmatterBool(line, key string) (string, bool, bool) {
	if !strings.HasPrefix(line, key+":") {
		return "", false, false
	}
	raw := strings.TrimSpace(strings.TrimPrefix(line, key+":"))
	switch strings.ToLower(raw) {
	case "true", "yes", "1":
		return key, true, true
	case "false", "no", "0", "":
		return key, false, true
	default:
		return key, false, true
	}
}

// BuildSystemAppendix returns skill text to append to the system prompt.
func BuildSystemAppendix(skills []Skill, names []string) string {
	if len(names) == 0 || len(skills) == 0 {
		return ""
	}
	want := map[string]bool{}
	for _, n := range names {
		want[skillLookupKey(n)] = true
	}
	var parts []string
	for _, s := range skills {
		if !want[skillLookupKey(s.Name)] {
			continue
		}
		block := "## Skill: " + s.Name + "\n\n" + s.Body
		if d := strings.TrimSpace(s.DefaultDecision); d != "" {
			block += "\n\nDefault decision profile: " + d
		}
		parts = append(parts, block)
	}
	return strings.Join(parts, "\n\n")
}
