package memory

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"

	"github.com/coditary/taiji/internal/rag"
)

const (
	// GlobalRAGCollection stores embeddings for global-scope memory entries.
	GlobalRAGCollection = "memory-global"
	// legacyDefaultRAGCollection is the pre-namespaced shared collection name.
	legacyDefaultRAGCollection = "memory"
	ragMigrationMarkerFile     = ".migrated-namespaced-v1"
)

// ProjectRAGCollection returns a deterministic, collision-resistant RAG collection
// name scoped to a canonical memory directory path.
func ProjectRAGCollection(memDir string) string {
	canon := canonicalPath(memDir)
	if canon == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(canon))
	return "memory-proj-" + hex.EncodeToString(sum[:])[:12]
}

func canonicalPath(path string) string {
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

type ragCollectionTarget struct {
	scope      string
	collection string
	dir        string
	readOnly   bool
}

func (s *Service) customRAGCollection() string {
	if s == nil {
		return ""
	}
	coll := strings.TrimSpace(s.cfg.RAGCollection)
	if coll == "" || coll == legacyDefaultRAGCollection {
		return ""
	}
	return coll
}

func (s *Service) collectionForScope(scope string) string {
	if custom := s.customRAGCollection(); custom != "" {
		return custom
	}
	if s == nil {
		return legacyDefaultRAGCollection
	}
	trimmed := strings.ToLower(strings.TrimSpace(scope))
	switch {
	case trimmed == "global":
		return GlobalRAGCollection
	case trimmed == "" || trimmed == "local":
		if s.standalone || s.store == nil || s.store.projectDir == "" {
			return GlobalRAGCollection
		}
		return ProjectRAGCollection(s.store.projectDir)
	case IsRepoScope(trimmed):
		if s.store == nil {
			return ""
		}
		alias := strings.TrimPrefix(strings.TrimSpace(scope), "repo:")
		s.store.mu.Lock()
		defer s.store.mu.Unlock()
		for _, repo := range s.store.repoSources {
			if strings.EqualFold(strings.TrimSpace(repo.Alias), alias) {
				return ProjectRAGCollection(repo.Dir)
			}
		}
		return ""
	default:
		return GlobalRAGCollection
	}
}

func (s *Service) recallCollectionTargets() []ragCollectionTarget {
	if s == nil || s.store == nil {
		return nil
	}
	var targets []ragCollectionTarget
	seen := map[string]struct{}{}
	add := func(t ragCollectionTarget) {
		if t.collection == "" || t.dir == "" {
			return
		}
		key := t.scope + "\x00" + t.collection
		if _, dup := seen[key]; dup {
			return
		}
		seen[key] = struct{}{}
		targets = append(targets, t)
	}

	if !s.standalone && s.store.projectDir != "" {
		add(ragCollectionTarget{
			scope:      "local",
			collection: s.collectionForScope("local"),
			dir:        s.store.projectDir,
		})
	}
	s.store.mu.Lock()
	repos := append([]RepoSource(nil), s.store.repoSources...)
	s.store.mu.Unlock()
	for _, repo := range repos {
		alias := strings.TrimSpace(repo.Alias)
		dir := strings.TrimSpace(repo.Dir)
		if alias == "" || dir == "" {
			continue
		}
		scope := "repo:" + alias
		add(ragCollectionTarget{
			scope:      scope,
			collection: s.collectionForScope(scope),
			dir:        dir,
			readOnly:   true,
		})
	}
	if s.store.globalDir != "" {
		add(ragCollectionTarget{
			scope:      "global",
			collection: s.collectionForScope("global"),
			dir:        s.store.globalDir,
		})
	}
	return targets
}

// ensureRAGMigrated reindexes existing writable entries (project & global) once into
// the new namespaced collections. Read-only repo tiers are never touched.
func (s *Service) ensureRAGMigrated(ctx context.Context) {
	if s == nil || s.rag == nil || s.store == nil {
		return
	}
	if s.store.globalDir != "" {
		s.reindexScopeOnce(ctx, "global", s.store.globalDir)
	}
	if !s.standalone && s.store.projectDir != "" {
		s.reindexScopeOnce(ctx, "local", s.store.projectDir)
	}
}

func (s *Service) reindexScopeOnce(ctx context.Context, scope, dir string) {
	dir = strings.TrimSpace(dir)
	if dir == "" || IsRepoScope(scope) {
		return
	}
	markerPath := filepath.Join(dir, ragIndexSubdir, ragMigrationMarkerFile)
	if _, err := os.Stat(markerPath); err == nil {
		return
	}
	entries, err := s.store.listScopeEntries(scope, dir)
	if err != nil {
		return
	}
	if len(entries) > 0 {
		var sources []string
		for _, e := range entries {
			ragPath := ragIndexPathForEntry(e.Path)
			if ragPath == "" {
				continue
			}
			if _, statErr := os.Stat(ragPath); os.IsNotExist(statErr) {
				if writeErr := writeRAGIndexFile(dir, e); writeErr != nil {
					continue
				}
			}
			sources = append(sources, canonicalPath(ragPath))
		}
		if len(sources) > 0 {
			coll := s.collectionForScope(scope)
			if _, err := s.rag.Index(ctx, rag.IndexRequest{
				Collection:  coll,
				SourcePaths: sources,
			}); err != nil {
				// Leave marker unset so the next run retries once RAG is available.
				return
			}
		}
	}
	if err := os.MkdirAll(filepath.Dir(markerPath), 0o755); err == nil {
		_ = os.WriteFile(markerPath, []byte("v1\n"), 0o644)
	}
}
