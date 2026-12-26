package rag

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	taijicfg "github.com/coditary/taiji/internal/config"
)

var autoIndexSkipDirParts = []string{
	".wuji",
	".taiji",
	".git",
	".cache",
	"node_modules",
	"vendor",
	"__pycache__",
}

var autoIndexExtensions = map[string]struct{}{
	".md": {}, ".txt": {}, ".rst": {}, ".adoc": {},
	".go": {}, ".py": {}, ".rs": {}, ".js": {}, ".ts": {},
	".jsx": {}, ".tsx": {}, ".yaml": {}, ".yml": {}, ".json": {},
	".html": {}, ".htm": {}, ".css": {}, ".scss": {}, ".sql": {},
	".sh": {}, ".bash": {}, ".zsh": {}, ".toml": {}, ".xml": {},
	".csv": {}, ".proto": {}, ".vue": {}, ".svelte": {},
}

// SystemPromptAppendix tells the agent how Taiji handles RAG scope automatically.
func SystemPromptAppendix(s *Service) string {
	if s == nil {
		return ""
	}
	writeRoot := s.Scope.WriteRoot()
	return strings.TrimSpace(fmt.Sprintf(`## Knowledge base (RAG)

Taiji chooses where indexed content is stored. Do not set store_root or run the wuji CLI for indexing.

Active scope: %s
Write store: %s
Default collection: %s

Tools:
- rag_search — search indexed knowledge before reading many large files
- rag_index — ingest files or directories when docs change or search misses content

Indexing via rag_index (and after write_file for text files) writes to the active scope automatically. Prefer rag_search for project-specific questions; index new or updated documentation so later turns can retrieve it.`,
		s.DescribeScope(), writeRoot, s.DefaultCollection))
}

// ShouldAutoIndexPath reports whether a written file should be indexed automatically.
func ShouldAutoIndexPath(path string) bool {
	path = strings.TrimSpace(path)
	if path == "" {
		return false
	}
	if isPackMarkdownPath(path) {
		return true
	}
	clean := filepath.ToSlash(filepath.Clean(path))
	for _, part := range autoIndexSkipDirParts {
		if strings.Contains(clean, "/"+part+"/") || strings.HasPrefix(clean, part+"/") {
			return false
		}
	}
	ext := strings.ToLower(filepath.Ext(clean))
	if ext == "" {
		return false
	}
	_, ok := autoIndexExtensions[ext]
	return ok
}

// AutoIndexFile indexes one file into the default collection (or the matching namespaced
// packs collection) at the active write scope.
func AutoIndexFile(ctx context.Context, s *Service, path string) (*IndexResult, error) {
	if s == nil {
		return nil, fmt.Errorf("rag service is not configured")
	}
	if !ShouldAutoIndexPath(path) {
		return nil, nil
	}
	req := IndexRequest{SourcePaths: []string{path}}
	if coll, ok := packCollectionForPath(path); ok && coll != "" {
		req.Collection = coll
	}
	return s.Index(ctx, req)
}

func packCollectionForPath(path string) (string, bool) {
	raw := strings.TrimSpace(path)
	if raw == "" {
		return "", false
	}
	canon := CanonicalPath(raw)
	if !strings.HasSuffix(strings.ToLower(canon), ".md") {
		return "", false
	}
	slash := filepath.ToSlash(canon)

	// 1. Project/folder .taiji/packs/<pack>/...
	for _, marker := range []string{"/.taiji/packs/"} {
		if idx := strings.Index(slash, marker); idx >= 0 {
			packsDir := filepath.FromSlash(slash[:idx+len("/.taiji/packs")])
			return ProjectPacksCollection(packsDir), true
		}
	}
	if strings.HasPrefix(slash, ".taiji/packs/") {
		return ProjectPacksCollection(".taiji/packs"), true
	}

	// 2. Notebook ~/.config/taiji/notebooks/<slug>/packs/<pack>/...
	if nbDir := CanonicalPath(taijicfg.NotebooksDir()); nbDir != "" {
		nbSlash := filepath.ToSlash(nbDir) + "/"
		if strings.HasPrefix(slash, nbSlash) {
			rest := strings.TrimPrefix(slash, nbSlash)
			parts := strings.Split(rest, "/")
			if len(parts) >= 3 && parts[1] == "packs" {
				packsDir := filepath.Join(nbDir, parts[0], "packs")
				return ProjectPacksCollection(packsDir), true
			}
		}
	}

	// 3. Global $XDG_CONFIG_HOME/taiji/packs/<pack>/...
	if globalDir := CanonicalPath(taijicfg.GlobalPacksDir()); globalDir != "" {
		globalSlash := filepath.ToSlash(globalDir) + "/"
		if strings.HasPrefix(slash, globalSlash) {
			return GlobalPacksCollection, true
		}
	}
	if strings.Contains(slash, "/.config/taiji/packs/") {
		return GlobalPacksCollection, true
	}
	return "", false
}

func isPackMarkdownPath(path string) bool {
	_, ok := packCollectionForPath(path)
	return ok
}

// FormatAutoIndexNote returns a short observation suffix for tool output.
func FormatAutoIndexNote(res *IndexResult, err error) string {
	if err != nil {
		return fmt.Sprintf("[rag] auto-index skipped: %v", err)
	}
	if res == nil {
		return ""
	}
	return fmt.Sprintf("[rag] auto-indexed into %q (%s, +%d chunks)",
		res.Collection, res.Scope, res.ChunksAdded)
}
