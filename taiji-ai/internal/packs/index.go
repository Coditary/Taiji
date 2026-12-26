package packs

import (
	"context"
	"strings"
	"sync"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/rag"
)

// Index holds in-memory pack nodes and optional Wuji RAG indexing for semantic nodes.
type Index struct {
	loader             *Loader
	rag                *rag.Service
	cfg                taijicfg.PacksConfig
	enabledGlobalPacks *[]string
	workDir            string

	mu    sync.RWMutex
	nodes []PackNode
}

// NewIndex builds a pack index.
func NewIndex(loader *Loader, ragSvc *rag.Service, cfg *taijicfg.Config, workDir string) *Index {
	if loader == nil || cfg == nil || !cfg.ResolvedPacks().EnabledOrDefault() {
		return nil
	}
	packCfg := cfg.ResolvedPacks()
	var globalOptIn *[]string
	if cfg.Project.EnabledGlobalPacks != nil {
		copied := append([]string(nil), *cfg.Project.EnabledGlobalPacks...)
		globalOptIn = &copied
	}
	return &Index{
		loader:             loader,
		rag:                ragSvc,
		cfg:                packCfg,
		enabledGlobalPacks: globalOptIn,
		workDir:            workDir,
	}
}

// Enabled reports whether pack assembly is active.
func (idx *Index) Enabled() bool {
	return idx != nil
}

// SetEnabledGlobalPacks updates the project's global pack opt-in filter at runtime.
// nil restores legacy behavior (all global packs enabled); non-nil empty disables all global packs.
func (idx *Index) SetEnabledGlobalPacks(allow *[]string) {
	if idx == nil {
		return
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	if allow == nil {
		idx.enabledGlobalPacks = nil
		return
	}
	copied := append([]string(nil), *allow...)
	idx.enabledGlobalPacks = &copied
}

// Reload scans pack directories and legacy AGENTS.md for the index work dir.
func (idx *Index) Reload() error {
	if idx == nil {
		return nil
	}
	return idx.ReloadAt(idx.workDir)
}

// ReloadAt rescans packs and AGENTS.md for the given project/workspace root.
func (idx *Index) ReloadAt(workDir string) error {
	if idx == nil {
		return nil
	}
	workDir = strings.TrimSpace(workDir)
	if workDir != "" {
		idx.workDir = workDir
	}
	if legacy := taijicfg.ProjectPacksLegacyDir(idx.workDir); legacy != "" {
		_ = MigrateProjectPacks(legacy, taijicfg.ProjectPacksDir(idx.workDir))
	}
	packs, legacy, err := idx.loader.LoadAll(idx.workDir)
	if err != nil {
		return err
	}
	nodes := FlattenNodes(packs, legacy)
	idx.mu.Lock()
	idx.nodes = nodes
	idx.mu.Unlock()
	return nil
}

// Nodes returns a snapshot of indexed nodes.
func (idx *Index) Nodes() []PackNode {
	if idx == nil {
		return nil
	}
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return append([]PackNode(nil), idx.nodes...)
}

// Collection returns the Wuji RAG collection name for the primary (project or global) packs scope.
// Explicit custom overrides (other than the legacy default "context-packs") are preserved.
func (idx *Index) Collection() string {
	if idx == nil {
		return legacyDefaultRAGCollection
	}
	if custom := idx.customRAGCollection(); custom != "" {
		return custom
	}
	if primary := idx.primaryPacksDir(); primary != "" {
		return ProjectRAGCollection(primary)
	}
	return GlobalRAGCollection
}

// EnsureSemanticIndexed indexes writable semantic-mode pack files into their
// namespaced Wuji collections. Read-only repo packs are strictly skipped.
func (idx *Index) EnsureSemanticIndexed(ctx context.Context) error {
	if idx == nil || idx.rag == nil {
		return nil
	}
	byColl := map[string][]string{}
	order := make([]string, 0)
	for _, n := range idx.Nodes() {
		if n.ReadOnly || n.EffectiveInjection() != ModeSemantic {
			continue
		}
		path := canonicalPath(n.Path)
		if path == "" {
			continue
		}
		coll := idx.collectionForDir(n.RootDir)
		if coll == "" {
			continue
		}
		if _, exists := byColl[coll]; !exists {
			order = append(order, coll)
		}
		byColl[coll] = append(byColl[coll], path)
	}
	for _, coll := range order {
		if _, err := idx.rag.Index(ctx, rag.IndexRequest{
			Collection:  coll,
			SourcePaths: byColl[coll],
		}); err != nil {
			return err
		}
	}
	return nil
}

// ReindexNode indexes a single writable semantic-mode pack file after an update
// (e.g. remember_in_pack). Non-semantic and read-only nodes are skipped.
func (idx *Index) ReindexNode(ctx context.Context, path string) error {
	if idx == nil || idx.rag == nil {
		return nil
	}
	target := canonicalPath(path)
	if target == "" {
		return nil
	}
	for _, n := range idx.Nodes() {
		if canonicalPath(n.Path) != target {
			continue
		}
		if n.ReadOnly || n.EffectiveInjection() != ModeSemantic {
			return nil
		}
		coll := idx.collectionForDir(n.RootDir)
		if coll == "" {
			return nil
		}
		_, err := idx.rag.Index(ctx, rag.IndexRequest{
			Collection:  coll,
			SourcePaths: []string{target},
		})
		return err
	}
	return nil
}

