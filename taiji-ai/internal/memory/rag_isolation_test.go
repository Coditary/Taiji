package memory

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/rag"
)

type recordingRAGBackend struct {
	mu          sync.Mutex
	indexed     []rag.IndexRequest
	queried     []string
	hitsByCol   map[string][]rag.Hit
	errByCol    map[string]error
	indexErrCol map[string]error
}

func (b *recordingRAGBackend) Index(_ context.Context, _ string, req rag.IndexRequest) (*rag.IndexResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.indexErrCol != nil {
		if err, ok := b.indexErrCol[req.Collection]; ok {
			return nil, err
		}
	}
	b.indexed = append(b.indexed, req)
	return &rag.IndexResult{Collection: req.Collection}, nil
}

func (b *recordingRAGBackend) Query(_ context.Context, _ string, req rag.QueryRequest) ([]rag.Hit, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.queried = append(b.queried, req.Collection)
	if b.errByCol != nil {
		if err, ok := b.errByCol[req.Collection]; ok {
			return nil, err
		}
	}
	if b.hitsByCol == nil {
		return nil, nil
	}
	return append([]rag.Hit(nil), b.hitsByCol[req.Collection]...), nil
}

func (b *recordingRAGBackend) reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.indexed = nil
	b.queried = nil
}

func newTestRAGService(t *testing.T, cfg *taijicfg.Config, backend rag.Backend) *rag.Service {
	t.Helper()
	svc, err := rag.NewService(cfg, rag.Options{Local: true, LocalOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	svc.Backend = backend
	return svc
}

func TestProjectRAGCollectionUniqueForSameBaseName(t *testing.T) {
	tmp := t.TempDir()
	devApp := filepath.Join(tmp, "Dev", "app", ".taiji", "memory")
	uniApp := filepath.Join(tmp, "Uni", "app", ".taiji", "memory")
	cDev := ProjectRAGCollection(devApp)
	cUni := ProjectRAGCollection(uniApp)

	if !strings.HasPrefix(cDev, "memory-proj-") || !strings.HasPrefix(cUni, "memory-proj-") {
		t.Fatalf("unexpected prefixes: dev=%q uni=%q", cDev, cUni)
	}
	if len(strings.TrimPrefix(cDev, "memory-proj-")) != 12 {
		t.Fatalf("expected 12-char hash suffix, got %q", cDev)
	}
	if cDev == cUni {
		t.Fatalf("same-named dirs collided on collection %q", cDev)
	}
}

func TestRAGIsolationBetweenProjectsAndHardenedEntryFromHit(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	projA := filepath.Join(tmp, "Dev", "app")
	projB := filepath.Join(tmp, "Uni", "app")
	for _, p := range []string{projA, projB} {
		_ = os.MkdirAll(p, 0o755)
		_ = taijicfg.RegisterProject(p, true)
	}

	colA := ProjectRAGCollection(taijicfg.ProjectMemoryDir(projA))
	colB := ProjectRAGCollection(taijicfg.ProjectMemoryDir(projB))

	backend := &recordingRAGBackend{hitsByCol: map[string][]rag.Hit{}}
	cfgA := &taijicfg.Config{Root: projA, Memory: taijicfg.DefaultMemoryConfig()}
	cfgB := &taijicfg.Config{Root: projB, Memory: taijicfg.DefaultMemoryConfig()}
	svcA := NewService(cfgA, newTestRAGService(t, cfgA, backend))
	svcB := NewService(cfgB, newTestRAGService(t, cfgB, backend))

	// Save identical ID "build-fix" in both projects.
	entryA, err := svcA.Remember(t.Context(), RememberRequest{
		Kind:        string(KindError),
		Title:       "build-fix",
		RecallText:  "alpha specific linker error",
		VerifiedFix: "fix in project A",
		Scope:       "local",
	})
	if err != nil {
		t.Fatal(err)
	}
	entryB, err := svcB.Remember(t.Context(), RememberRequest{
		Kind:        string(KindError),
		Title:       "build-fix",
		RecallText:  "beta completely unrelated error",
		VerifiedFix: "fix in project B",
		Scope:       "local",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Verify writes targeted separate namespaced collections.
	if len(backend.indexed) != 2 {
		t.Fatalf("expected 2 index calls, got %d: %+v", len(backend.indexed), backend.indexed)
	}
	if backend.indexed[0].Collection != colA || backend.indexed[1].Collection != colB {
		t.Fatalf("wrong index collections: got %q and %q, want %q and %q",
			backend.indexed[0].Collection, backend.indexed[1].Collection, colA, colB)
	}

	// Poison Project B's vector results with Project A's path AND a bare basename hit.
	sourceA := ragIndexPathForEntry(entryA.Path)
	sourceB := ragIndexPathForEntry(entryB.Path)
	backend.reset()
	backend.hitsByCol[colB] = []rag.Hit{
		{Text: "from A", Score: 0.99, Source: sourceA},
		{Text: "bare basename", Score: 0.98, Source: "build-fix.json"},
	}

	// Query in Project B with a term that does not match BM25/fingerprint.
	entries, err := svcB.Recall(t.Context(), RecallRequest{
		Query: "zzzunmatchedvectorquery",
		Kind:  string(KindError),
		TopK:  5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected 0 hits (must ignore cross-project path & bare basename), got %+v", entries)
	}

	// Verify Project B queried ONLY colB and memory-global (never colA or legacy "memory").
	wantQueried := map[string]bool{colB: false, GlobalRAGCollection: false}
	for _, col := range backend.queried {
		if col == colA || col == "memory" {
			t.Fatalf("Project B must not query %q (queried=%v)", col, backend.queried)
		}
		if _, ok := wantQueried[col]; ok {
			wantQueried[col] = true
		}
	}
	for col, seen := range wantQueried {
		if !seen {
			t.Fatalf("expected Project B to query %q (queried=%v)", col, backend.queried)
		}
	}

	// Exact canonical path for Project B SHOULD match.
	backend.reset()
	backend.hitsByCol[colB] = []rag.Hit{
		{Text: "from B", Score: 0.91, Source: sourceB},
	}
	entries, err = svcB.Recall(t.Context(), RecallRequest{
		Query: "zzzunmatchedvectorquery",
		Kind:  string(KindError),
		TopK:  5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Scope != "local" || entries[0].VerifiedFix != "fix in project B" {
		t.Fatalf("expected Project B canonical RAG hit, got %+v", entries)
	}
}

func TestStandaloneRAGQueriesAndIndexesGlobalOnly(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	backend := &recordingRAGBackend{}
	cfg := &taijicfg.Config{Root: taijicfg.AdminChatsRoot(), Memory: taijicfg.DefaultMemoryConfig()}
	svc := NewService(cfg, newTestRAGService(t, cfg, backend))

	_, err := svc.Remember(t.Context(), RememberRequest{
		Kind:       string(KindPreference),
		Title:      "Tone",
		RecallText: "concise answers",
		Scope:      "local",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(backend.indexed) != 1 || backend.indexed[0].Collection != GlobalRAGCollection {
		t.Fatalf("standalone must index into %q, got %+v", GlobalRAGCollection, backend.indexed)
	}

	backend.reset()
	_, err = svc.Recall(t.Context(), RecallRequest{Query: "tone", Kind: string(KindPreference)})
	if err != nil {
		t.Fatal(err)
	}
	if len(backend.queried) != 1 || backend.queried[0] != GlobalRAGCollection {
		t.Fatalf("standalone must query only [%q], got %v", GlobalRAGCollection, backend.queried)
	}
}

func TestRepoTierRAGNeverWritesAndSkipsMissingCollection(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	projDir := filepath.Join(taijicfg.NotebooksDir(), "proj-repo-rag")
	repoDir := filepath.Join(tmp, "repos", "svc")
	_ = os.MkdirAll(projDir, 0o755)
	_ = taijicfg.RegisterProjectNamed(projDir, "Proj Repo RAG", false)

	repoMemDir := filepath.Join(repoDir, ".taiji", "memory")
	writeRawEntriesJSON(t, repoMemDir, map[string]entryRecord{
		"repo-entry": {
			ID:          "repo-entry",
			Kind:        KindPattern,
			Title:       "Repo rule",
			RecallText:  "use structured logging",
			VerifiedFix: "slog",
		},
	})
	repoCol := ProjectRAGCollection(repoMemDir)
	projCol := ProjectRAGCollection(taijicfg.ProjectMemoryDir(projDir))

	backend := &recordingRAGBackend{
		errByCol: map[string]error{
			repoCol: errors.New("collection not found"),
		},
	}
	on := true
	cfg := &taijicfg.Config{
		Root:   projDir,
		Repos:  []taijicfg.ProjectRepo{{Name: "svc", Path: repoDir, Enabled: &on}},
		Memory: taijicfg.DefaultMemoryConfig(),
	}
	svc := NewService(cfg, newTestRAGService(t, cfg, backend))

	entries, err := svc.Recall(t.Context(), RecallRequest{Query: "structured logging", Kind: string(KindPattern)})
	if err != nil {
		t.Fatalf("expected repo collection error to be silently skipped, got %v", err)
	}
	if len(entries) != 1 || entries[0].Scope != "repo:svc" {
		t.Fatalf("expected BM25 hit from repo:svc, got %+v", entries)
	}
	for _, idxReq := range backend.indexed {
		if idxReq.Collection == repoCol {
			t.Fatalf("repo tier must NEVER be reindexed: %+v", idxReq)
		}
	}
	if _, err := os.Stat(filepath.Join(repoMemDir, ragIndexSubdir)); !os.IsNotExist(err) {
		t.Fatal("repo tier must not create .rag-index directory")
	}
	sawProj := false
	for _, col := range backend.queried {
		if col == projCol {
			sawProj = true
		}
	}
	if !sawProj {
		t.Fatalf("expected project collection %q to be queried (got %v)", projCol, backend.queried)
	}
}

func TestAutoReindexExistingEntriesIntoNamespacedCollectionsOnce(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	projDir := filepath.Join(taijicfg.NotebooksDir(), "reindex-proj")
	_ = os.MkdirAll(projDir, 0o755)
	_ = taijicfg.RegisterProjectNamed(projDir, "Reindex", false)

	projMemDir := taijicfg.ProjectMemoryDir(projDir)
	globalDir := taijicfg.GlobalMemoryDir()

	writeRawEntriesJSON(t, projMemDir, map[string]entryRecord{
		"old-proj": {ID: "old-proj", Kind: KindInsight, Title: "Proj", RecallText: "existing project note"},
	})
	writeRawEntriesJSON(t, globalDir, map[string]entryRecord{
		"old-global": {ID: "old-global", Kind: KindPreference, Title: "Global", RecallText: "existing global note"},
	})

	projCol := ProjectRAGCollection(projMemDir)
	backend := &recordingRAGBackend{}
	cfg := &taijicfg.Config{Root: projDir, Memory: taijicfg.DefaultMemoryConfig()}
	svc := NewService(cfg, newTestRAGService(t, cfg, backend))

	// First Recall triggers one-time reindex for both project and global.
	if _, err := svc.Recall(t.Context(), RecallRequest{Query: "existing"}); err != nil {
		t.Fatal(err)
	}
	indexedCols := map[string]int{}
	for _, req := range backend.indexed {
		indexedCols[req.Collection] += len(req.SourcePaths)
	}
	if indexedCols[projCol] != 1 || indexedCols[GlobalRAGCollection] != 1 {
		t.Fatalf("expected 1 reindexed entry each in %q and %q, got %+v",
			projCol, GlobalRAGCollection, indexedCols)
	}

	// Second Recall must NOT reindex again (marker written).
	backend.reset()
	if _, err := svc.Recall(t.Context(), RecallRequest{Query: "existing"}); err != nil {
		t.Fatal(err)
	}
	if len(backend.indexed) != 0 {
		t.Fatalf("expected no reindex on second call, got %+v", backend.indexed)
	}
}
