package rag

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strings"
)

const (
	// GlobalPacksCollection stores embeddings for global-scope context pack nodes.
	GlobalPacksCollection = "packs-global"
	// ProjectPacksCollectionPrefix namespaces per-project/folder pack collections.
	ProjectPacksCollectionPrefix = "packs-proj-"
	// GlobalSourcesCollection stores embeddings for global-scope sources.
	GlobalSourcesCollection = "sources-global"
	// ProjectSourcesCollectionPrefix namespaces per-project sources collections.
	ProjectSourcesCollectionPrefix = "sources-proj-"
)

// CanonicalPath normalizes a path via Clean + Abs + EvalSymlinks (best-effort).
func CanonicalPath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	abs, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		abs = filepath.Clean(path)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(resolved)
	}
	return abs
}

// ScopedCollection returns prefix + sha256(CanonicalPath(dir))[:12].
func ScopedCollection(prefix, dir string) string {
	canon := CanonicalPath(dir)
	if canon == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(canon))
	return prefix + hex.EncodeToString(sum[:])[:12]
}

// ProjectPacksCollection returns the isolated RAG collection name for a packs directory.
func ProjectPacksCollection(packsDir string) string {
	return ScopedCollection(ProjectPacksCollectionPrefix, packsDir)
}

// ProjectSourcesCollection returns the isolated RAG collection name for a sources directory.
func ProjectSourcesCollection(sourcesDir string) string {
	return ScopedCollection(ProjectSourcesCollectionPrefix, sourcesDir)
}

// SourcesCollectionForDir returns GlobalSourcesCollection for the global sources directory,
// or an isolated ProjectSourcesCollection otherwise.
func SourcesCollectionForDir(sourcesDir, globalSourcesDir string) string {
	if globalSourcesDir != "" && CanonicalPath(sourcesDir) == CanonicalPath(globalSourcesDir) {
		return GlobalSourcesCollection
	}
	return ProjectSourcesCollection(sourcesDir)
}
