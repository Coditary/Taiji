package builtin

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

type GlobSearch struct{}

func (GlobSearch) Name() string { return "glob_search" }

func (GlobSearch) Description() string {
	return "Find files matching a glob pattern under a directory (e.g. *.go, **/*.md). Uses taiji-tools glob (Rust ignore + globset): respects .gitignore and standard ignore rules."
}

func (GlobSearch) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"pattern": map[string]any{
				"type":        "string",
				"description": "Glob pattern (e.g. *.go, **/*.yaml)",
			},
			"path": map[string]any{
				"type":        "string",
				"description": "Root directory to search (default: current directory)",
			},
			"max_results": map[string]any{
				"type":        "integer",
				"description": "Maximum number of paths to return (default 100)",
			},
		},
		"required": []string{"pattern"},
	}
}

func (GlobSearch) Run(ctx context.Context, args map[string]any) (string, error) {
	pattern, _ := args["pattern"].(string)
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return "", fmt.Errorf("pattern is required")
	}
	rootPath, _ := args["path"].(string)
	maxResults := 100
	if v, ok := args["max_results"].(float64); ok && v > 0 {
		maxResults = int(v)
	}

	root, err := explorePath(rootPath)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(root)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s is not a directory", root)
	}

	patterns := expandGlobBraces(pattern)
	seen := map[string]bool{}
	var matches []string
	for _, pat := range patterns {
		part, err := runGlobwalkBinary(ctx, root, pat, maxResults)
		if err != nil {
			if resolveTaijiToolsBinary() == "" || strings.Contains(err.Error(), "taiji-tools not found") {
				part, err = globWalkPureGo(root, pat, maxResults)
			}
			if err != nil {
				return "", err
			}
		}
		for _, m := range part {
			if !seen[m] {
				seen[m] = true
				matches = append(matches, m)
			}
		}
		if len(matches) >= maxResults {
			matches = matches[:maxResults]
			break
		}
	}
	if len(matches) == 0 {
		return fmt.Sprintf("no files matching %q under %s", pattern, root), nil
	}
	sort.Strings(matches)
	out := strings.Join(matches, "\n")
	if len(matches) >= maxResults {
		out += fmt.Sprintf("\n\n(truncated at %d results)", maxResults)
	}
	return out, nil
}

var globSkipDirs = map[string]bool{
	".git":         true,
	".hg":          true,
	".svn":         true,
	"node_modules": true,
	"vendor":       true,
	"target":       true,
	"__pycache__":  true,
	".venv":        true,
}

func globWalkPureGo(root, pattern string, maxResults int) ([]string, error) {
	pat := filepath.ToSlash(strings.TrimSpace(pattern))
	pat = strings.TrimPrefix(pat, "./")
	var matches []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			if p != root && globSkipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if matchGlobPattern(pat, relSlash) {
			matches = append(matches, relSlash)
			if maxResults > 0 && len(matches) >= maxResults {
				return fs.SkipAll
			}
		}
		return nil
	})
	if err != nil && err != fs.SkipAll {
		return nil, err
	}
	return matches, nil
}

func matchGlobPattern(pattern, rel string) bool {
	if !strings.Contains(pattern, "/") {
		ok, err := path.Match(pattern, path.Base(rel))
		return err == nil && ok
	}
	pSegs := strings.Split(pattern, "/")
	rSegs := strings.Split(rel, "/")
	return matchGlobSegments(pSegs, rSegs)
}

func matchGlobSegments(pSegs, rSegs []string) bool {
	if len(pSegs) == 0 {
		return len(rSegs) == 0
	}
	if pSegs[0] == "**" {
		// Match zero or more directory segments.
		if matchGlobSegments(pSegs[1:], rSegs) {
			return true
		}
		if len(rSegs) > 0 {
			return matchGlobSegments(pSegs, rSegs[1:])
		}
		return false
	}
	if len(rSegs) == 0 {
		return false
	}
	ok, err := path.Match(pSegs[0], rSegs[0])
	if err != nil || !ok {
		return false
	}
	return matchGlobSegments(pSegs[1:], rSegs[1:])
}

func expandGlobBraces(pattern string) []string {
	open := strings.IndexByte(pattern, '{')
	if open < 0 {
		return []string{pattern}
	}
	closeIdx := strings.IndexByte(pattern[open+1:], '}')
	if closeIdx < 0 {
		return []string{pattern}
	}
	closeIdx += open + 1
	prefix := pattern[:open]
	suffix := pattern[closeIdx+1:]
	alts := strings.Split(pattern[open+1:closeIdx], ",")
	var out []string
	for _, alt := range alts {
		expanded := prefix + strings.TrimSpace(alt) + suffix
		out = append(out, expandGlobBraces(expanded)...)
		if len(out) >= 16 {
			return out[:16]
		}
	}
	return out
}
