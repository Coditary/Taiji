package packs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/rag"
)

type recordingRAGStub struct {
	indexCalls []struct {
		collection string
		paths      []string
	}
	queryCalls []struct {
		collection string
		query      string
	}
	hitsByColl map[string][]rag.Hit
	errByColl  map[string]error
}

func (r *recordingRAGStub) Index(_ context.Context, _ string, req rag.IndexRequest) (*rag.IndexResult, error) {
	paths := append([]string(nil), req.SourcePaths...)
	r.indexCalls = append(r.indexCalls, struct {
		collection string
		paths      []string
	}{collection: req.Collection, paths: paths})
	return &rag.IndexResult{}, nil
}

func (r *recordingRAGStub) Query(_ context.Context, _ string, req rag.QueryRequest) ([]rag.Hit, error) {
	r.queryCalls = append(r.queryCalls, struct {
		collection string
		query      string
	}{collection: req.Collection, query: req.Query})
	if err, ok := r.errByColl[req.Collection]; ok {
		return nil, err
	}
	return r.hitsByColl[req.Collection], nil
}

func writePackFile(t *testing.T, dir, packName, rel, content string) string {
	t.Helper()
	full := filepath.Join(dir, packName, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return full
}

func TestProjectPacksRAGCollectionUniqueAndOverride(t *testing.T) {
	tmp := t.TempDir()
	dirA := filepath.Join(tmp, "Dev", "app", "packs")
	dirB := filepath.Join(tmp, "Uni", "app", "packs")
	collA := ProjectRAGCollection(dirA)
	collB := ProjectRAGCollection(dirB)

	if !strings.HasPrefix(collA, "packs-proj-") || !strings.HasPrefix(collB, "packs-proj-") {
		t.Fatalf("unexpected prefixes: %q / %q", collA, collB)
	}
	if collA == collB {
		t.Fatalf("expected distinct collections for same basename dirs: %q", collA)
	}
	if GlobalRAGCollection != "packs-global" {
		t.Fatalf("GlobalRAGCollection = %q, want packs-global", GlobalRAGCollection)
	}

	// Legacy default "context-packs" must still resolve to namespaced project collection.
	cfgLegacy := &taijicfg.Config{Root: filepath.Join(tmp, "Dev", "app"), Packs: taijicfg.PacksConfig{Dirs: []string{dirA}, RAGCollection: "context-packs"}}
	idxLegacy := NewIndex(NewLoader(cfgLegacy.Packs.Dirs), nil, cfgLegacy, cfgLegacy.Root)
	if got := idxLegacy.Collection(); got != collA {
		t.Fatalf("legacy default collection = %q, want %q", got, collA)
	}

	// Explicit custom override must be respected.
	cfgCustom := &taijicfg.Config{Root: filepath.Join(tmp, "Dev", "app"), Packs: taijicfg.PacksConfig{Dirs: []string{dirA}, RAGCollection: "my-custom-packs"}}
	idxCustom := NewIndex(NewLoader(cfgCustom.Packs.Dirs), nil, cfgCustom, cfgCustom.Root)
	if got := idxCustom.Collection(); got != "my-custom-packs" {
		t.Fatalf("custom collection = %q, want my-custom-packs", got)
	}
}

func TestPacksRAGIsolationBetweenProjectsAndHardenedMatch(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	projA := filepath.Join(taijicfg.NotebooksDir(), "alpha")
	projB := filepath.Join(taijicfg.NotebooksDir(), "beta")
	packsA := taijicfg.ProjectPacksDir(projA)
	packsB := taijicfg.ProjectPacksDir(projB)
	globalPacks := taijicfg.GlobalPacksDir()

	fileA := writePackFile(t, packsA, "notes", "build.md", "---\nname: build\ninjection: semantic\n---\nAlpha build fix.")
	fileB := writePackFile(t, packsB, "notes", "build.md", "---\nname: build\ninjection: semantic\n---\nBeta build fix.")
	_ = os.MkdirAll(globalPacks, 0o755)

	collA := ProjectRAGCollection(packsA)
	collB := ProjectRAGCollection(packsB)

	stub := &recordingRAGStub{
		hitsByColl: map[string][]rag.Hit{
			collA: {
				{ID: "alpha-1", Text: "ALPHA SECRET", Score: 0.99, Source: fileA},
			},
			// Simulate a poisoned/wrong-path hit inside collB referencing project A's file path
			// and a bare basename "build.md" — neither must match project B's node.
			collB: {
				{ID: "poison-path", Text: "CROSS PROJECT LEAK", Score: 0.99, Source: fileA},
				{ID: "poison-base", Text: "BASENAME LEAK", Score: 0.99, Source: "build.md"},
				{ID: "beta-1", Text: "BETA VALID", Score: 0.90, Source: fileB},
			},
		},
	}

	cfgB := &taijicfg.Config{
		Root:  projB,
		Packs: taijicfg.PacksConfig{Dirs: []string{packsB, globalPacks}},
	}
	ragSvc, err := rag.NewService(cfgB, rag.Options{Local: false})
	if err != nil {
		t.Fatal(err)
	}
	ragSvc.Backend = stub

	idxB := NewIndex(NewLoader(cfgB.Packs.Dirs), ragSvc, cfgB, projB)
	if err := idxB.Reload(); err != nil {
		t.Fatal(err)
	}
	res, err := idxB.Assemble(context.Background(), AssembleRequest{Goal: "build fix"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.SystemAppendix, "ALPHA SECRET") ||
		strings.Contains(res.SystemAppendix, "CROSS PROJECT LEAK") ||
		strings.Contains(res.SystemAppendix, "BASENAME LEAK") {
		t.Fatalf("cross-project or basename leak detected:\n%s", res.SystemAppendix)
	}
	if !strings.Contains(res.SystemAppendix, "BETA VALID") {
		t.Fatalf("expected BETA VALID in system appendix, got:\n%s", res.SystemAppendix)
	}
	for _, qc := range stub.queryCalls {
		if qc.collection == collA || qc.collection == "context-packs" {
			t.Fatalf("project B queried forbidden collection %q", qc.collection)
		}
	}
}

func TestReadOnlyRepoPacksNeverIndexedAndSkipMissingCollection(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	proj := filepath.Join(taijicfg.NotebooksDir(), "proj")
	projPacks := taijicfg.ProjectPacksDir(proj)
	repoDir := filepath.Join(tmp, "repo-ro")
	repoPacks := filepath.Join(repoDir, ".taiji", "packs")
	globalPacks := taijicfg.GlobalPacksDir()

	projFile := writePackFile(t, projPacks, "p", "sem.md", "---\nname: proj-sem\ninjection: semantic\n---\nProject semantic.")
	repoSemFile := writePackFile(t, repoPacks, "r", "repo-sem.md", "---\nname: repo-sem\ninjection: semantic\n---\nRepo semantic.")
	writePackFile(t, repoPacks, "r", "repo-kw.md", "---\nname: repo-kw\ninjection: keyword\nkeywords: [pipeline]\n---\nRepo keyword rule.")
	_ = os.MkdirAll(globalPacks, 0o755)

	repoColl := ProjectRAGCollection(repoPacks)
	stub := &recordingRAGStub{
		errByColl: map[string]error{
			repoColl: errors.New("collection not found"),
		},
	}

	cfg := &taijicfg.Config{
		Root:  proj,
		Packs: taijicfg.PacksConfig{Dirs: []string{projPacks, repoPacks, globalPacks}},
	}
	ragSvc, err := rag.NewService(cfg, rag.Options{Local: false})
	if err != nil {
		t.Fatal(err)
	}
	ragSvc.Backend = stub

	loader := NewLoader(cfg.Packs.Dirs)
	loader.SetReadOnlyDirs([]string{repoPacks})
	idx := NewIndex(loader, ragSvc, cfg, proj)
	if err := idx.Reload(); err != nil {
		t.Fatal(err)
	}
	if err := idx.EnsureSemanticIndexed(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, ic := range stub.indexCalls {
		if ic.collection == repoColl {
			t.Fatalf("read-only repo collection %q must never be indexed", repoColl)
		}
		for _, p := range ic.paths {
			if filepath.Clean(p) == filepath.Clean(repoSemFile) {
				t.Fatalf("read-only repo file %q must never be indexed", p)
			}
		}
	}
	if len(stub.indexCalls) != 1 || stub.indexCalls[0].collection != ProjectRAGCollection(projPacks) {
		t.Fatalf("unexpected indexCalls: %+v (want only %s for %s)", stub.indexCalls, ProjectRAGCollection(projPacks), projFile)
	}

	// Assemble must silently skip missing repo collection and still match repo keyword pack.
	res, err := idx.Assemble(context.Background(), AssembleRequest{Goal: "pipeline help"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.SystemAppendix, "Repo keyword rule.") {
		t.Fatalf("expected repo keyword pack in appendix, got:\n%s", res.SystemAppendix)
	}
	// No migration marker must ever be created inside read-only repo packs dir.
	if _, err := os.Stat(filepath.Join(repoPacks, ragMigrationMarkerFile)); !os.IsNotExist(err) {
		t.Fatalf("read-only repo dir must not get migration marker")
	}
}

func TestAutoReindexExistingSemanticPacksOnce(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	proj := filepath.Join(taijicfg.NotebooksDir(), "proj-mig")
	projPacks := taijicfg.ProjectPacksDir(proj)
	globalPacks := taijicfg.GlobalPacksDir()
	writePackFile(t, projPacks, "lore", "a.md", "---\nname: a\ninjection: semantic\n---\nAlpha")
	writePackFile(t, globalPacks, "shared", "g.md", "---\nname: g\ninjection: semantic\n---\nGlobal")

	stub := &recordingRAGStub{}
	cfg := &taijicfg.Config{
		Root:  proj,
		Packs: taijicfg.PacksConfig{Dirs: []string{projPacks, globalPacks}},
	}
	ragSvc, err := rag.NewService(cfg, rag.Options{Local: false})
	if err != nil {
		t.Fatal(err)
	}
	ragSvc.Backend = stub

	idx := NewIndex(NewLoader(cfg.Packs.Dirs), ragSvc, cfg, proj)
	if err := idx.Reload(); err != nil {
		t.Fatal(err)
	}
	if _, err := idx.Assemble(context.Background(), AssembleRequest{Goal: "hello"}); err != nil {
		t.Fatal(err)
	}
	if len(stub.indexCalls) != 2 {
		t.Fatalf("expected 2 initial migration index calls (project + global), got %d: %+v", len(stub.indexCalls), stub.indexCalls)
	}
	// Second Assemble must not reindex because markers were written.
	if _, err := idx.Assemble(context.Background(), AssembleRequest{Goal: "hello again"}); err != nil {
		t.Fatal(err)
	}
	if len(stub.indexCalls) != 2 {
		t.Fatalf("expected migration to run once, got %d calls", len(stub.indexCalls))
	}
}

func TestMigrateProjectPacksFromLegacyManagedDir(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	proj := filepath.Join(taijicfg.NotebooksDir(), "mein-proj")
	legacyDir := taijicfg.ProjectPacksLegacyDir(proj)
	destDir := taijicfg.ProjectPacksDir(proj)
	writePackFile(t, legacyDir, "story", "intro.md", "---\nname: intro\n---\nOld content.")

	if err := MigrateProjectPacks(legacyDir, destDir); err != nil {
		t.Fatal(err)
	}
	migrated := filepath.Join(destDir, "story", "intro.md")
	raw, err := os.ReadFile(migrated)
	if err != nil {
		t.Fatalf("expected migrated file at %s: %v", migrated, err)
	}
	if !strings.Contains(string(raw), "Old content.") {
		t.Fatalf("unexpected migrated content: %q", string(raw))
	}
	if _, err := os.Stat(legacyDir + ".migrated"); err != nil {
		t.Fatalf("expected legacy backup dir %s.migrated: %v", legacyDir, err)
	}

	// Existing destination must not be overwritten by a subsequent migration run.
	writePackFile(t, legacyDir, "story", "intro.md", "---\nname: intro\n---\nShould not overwrite.")
	if err := MigrateProjectPacks(legacyDir, destDir); err != nil {
		t.Fatal(err)
	}
	rawAfter, _ := os.ReadFile(migrated)
	if !strings.Contains(string(rawAfter), "Old content.") {
		t.Fatalf("existing destination was overwritten: %q", string(rawAfter))
	}
}

func TestAppendToNodeCreatesMissingPackDirInFirstWritableRoot(t *testing.T) {
	projPacks := filepath.Join(t.TempDir(), "proj-packs")
	globalPacks := filepath.Join(t.TempDir(), "global-packs")
	_ = os.MkdirAll(projPacks, 0o755)
	_ = os.MkdirAll(globalPacks, 0o755)

	path, err := AppendToNode([]string{projPacks, globalPacks}, "new-pack", "notes/idea", "Great idea.")
	if err != nil {
		t.Fatalf("expected missing pack dir to be created, got err: %v", err)
	}
	wantPrefix := projPacks + string(os.PathSeparator) + "new-pack" + string(os.PathSeparator)
	if !strings.HasPrefix(path, wantPrefix) {
		t.Fatalf("path = %q, want under %q", path, wantPrefix)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected file to exist at %s: %v", path, err)
	}

	// Traversal in pack_name must be rejected.
	if _, err := AppendToNode([]string{projPacks}, "../escape", "note", "nope"); err == nil {
		t.Fatal("expected pack_name traversal error")
	}
}
