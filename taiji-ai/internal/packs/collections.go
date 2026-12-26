package packs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/rag"
)

const (
	// GlobalRAGCollection stores embeddings for global-scope context pack nodes.
	GlobalRAGCollection = "packs-global"
	// legacyDefaultRAGCollection is the pre-namespaced shared collection name.
	legacyDefaultRAGCollection = "context-packs"
	ragMigrationMarkerFile     = ".migrated-namespaced-v1"
)

// ProjectRAGCollection returns a deterministic, collision-resistant RAG collection
// name scoped to a canonical packs directory path.
func ProjectRAGCollection(packsDir string) string {
	canon := canonicalPath(packsDir)
	if canon == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(canon))
	return "packs-proj-" + hex.EncodeToString(sum[:])[:12]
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
	rootDir    string
	collection string
	readOnly   bool
}

func (idx *Index) customRAGCollection() string {
	if idx == nil {
		return ""
	}
	coll := strings.TrimSpace(idx.cfg.RAGCollection)
	if coll == "" || coll == legacyDefaultRAGCollection {
		return ""
	}
	return coll
}

func (idx *Index) collectionForDir(dir string) string {
	if custom := idx.customRAGCollection(); custom != "" {
		return custom
	}
	canon := canonicalPath(dir)
	if canon == "" {
		return GlobalRAGCollection
	}
	if global := canonicalPath(taijicfg.GlobalPacksDir()); global != "" && canon == global {
		return GlobalRAGCollection
	}
	return ProjectRAGCollection(canon)
}

func (idx *Index) primaryPacksDir() string {
	if idx == nil {
		return ""
	}
	if idx.loader != nil {
		for _, d := range idx.loader.Dirs() {
			canon := canonicalPath(d)
			if canon == "" || idx.loader.IsReadOnlyDir(d) {
				continue
			}
			if global := canonicalPath(taijicfg.GlobalPacksDir()); global != "" && canon == global {
				continue
			}
			return canon
		}
	}
	if strings.TrimSpace(idx.workDir) != "" {
		return canonicalPath(taijicfg.ProjectPacksDir(idx.workDir))
	}
	return ""
}

func (idx *Index) recallCollectionTargets() []ragCollectionTarget {
	if idx == nil || idx.loader == nil {
		return nil
	}
	var targets []ragCollectionTarget
	seen := map[string]struct{}{}
	for _, d := range idx.loader.Dirs() {
		canon := canonicalPath(d)
		if canon == "" {
			continue
		}
		if _, dup := seen[canon]; dup {
			continue
		}
		seen[canon] = struct{}{}
		targets = append(targets, ragCollectionTarget{
			rootDir:    canon,
			collection: idx.collectionForDir(canon),
			readOnly:   idx.loader.IsReadOnlyDir(d),
		})
	}
	return targets
}

// ensureRAGMigrated reindexes existing writable semantic pack nodes once into
// their namespaced collections. Read-only repo pack directories are never touched.
func (idx *Index) ensureRAGMigrated(ctx context.Context) {
	if idx == nil || idx.rag == nil || idx.loader == nil {
		return
	}
	for _, target := range idx.recallCollectionTargets() {
		if target.readOnly {
			continue
		}
		idx.reindexDirOnce(ctx, target.rootDir, target.collection)
	}
}

func (idx *Index) reindexDirOnce(ctx context.Context, rootDir, collection string) {
	if rootDir == "" || collection == "" {
		return
	}
	if info, err := os.Stat(rootDir); err != nil || !info.IsDir() {
		return
	}
	markerPath := filepath.Join(rootDir, ragMigrationMarkerFile)
	if _, err := os.Stat(markerPath); err == nil {
		return
	}
	var paths []string
	for _, n := range idx.Nodes() {
		if n.ReadOnly || n.EffectiveInjection() != ModeSemantic {
			continue
		}
		if canonicalPath(n.RootDir) != rootDir {
			continue
		}
		if p := canonicalPath(n.Path); p != "" {
			paths = append(paths, p)
		}
	}
	if len(paths) > 0 {
		if _, err := idx.rag.Index(ctx, rag.IndexRequest{
			Collection:  collection,
			SourcePaths: paths,
		}); err != nil {
			// Leave marker unset so the next run retries once RAG is available.
			return
		}
	}
	_ = os.WriteFile(markerPath, []byte("v1\n"), 0o644)
}

// MigrateProjectPacks performs a one-time copy from legacyDir (managed hash store)
// to destDir (notebook packs directory) when destDir does not yet exist or is empty.
// On success, legacyDir is renamed to legacyDir+".migrated" so it is not re-migrated.
func MigrateProjectPacks(legacyDir, destDir string) error {
	legacyDir = strings.TrimSpace(legacyDir)
	destDir = strings.TrimSpace(destDir)
	if legacyDir == "" || destDir == "" || filepath.Clean(legacyDir) == filepath.Clean(destDir) {
		return nil
	}
	legacyInfo, err := os.Stat(legacyDir)
	if err != nil || !legacyInfo.IsDir() {
		return nil
	}
	if entries, err := os.ReadDir(destDir); err == nil && len(entries) > 0 {
		return nil
	}
	legacyEntries, err := os.ReadDir(legacyDir)
	if err != nil || len(legacyEntries) == 0 {
		return nil
	}

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	err = filepath.WalkDir(legacyDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(legacyDir, path)
		if err != nil || rel == "." {
			return err
		}
		target := filepath.Join(destDir, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		return err
	}
	backup := legacyDir + ".migrated"
	if _, err := os.Stat(backup); os.IsNotExist(err) {
		_ = os.Rename(legacyDir, backup)
	}
	return nil
}
