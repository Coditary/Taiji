package sources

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

type stubRAGBackend struct {
	indexCalls []rag.IndexRequest
	queryCalls []rag.QueryRequest
	hitsByColl map[string][]rag.Hit
}

func (s *stubRAGBackend) Index(_ context.Context, _ string, req rag.IndexRequest) (*rag.IndexResult, error) {
	s.indexCalls = append(s.indexCalls, req)
	return &rag.IndexResult{Collection: req.Collection, ChunksAdded: len(req.SourcePaths)}, nil
}

func (s *stubRAGBackend) Query(_ context.Context, _ string, req rag.QueryRequest) ([]rag.Hit, error) {
	s.queryCalls = append(s.queryCalls, req)
	return s.hitsByColl[req.Collection], nil
}

func TestSourcesAddPinIdxOffRemoveLifecycle(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	sourcesDir := taijicfg.ProjectNotebookSourcesDir(filepath.Join(taijicfg.NotebooksDir(), "alpha"))
	originMD := filepath.Join(tmp, "guide.md")
	if err := os.WriteFile(originMD, []byte("# Sourdough Guide\nKeep starter warm.\nHydration 70%.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	originPDF := filepath.Join(tmp, "manual.pdf")
	if err := os.WriteFile(originPDF, []byte("%PDF-1.4 fake"), 0o644); err != nil {
		t.Fatal(err)
	}

	failPDF := true
	stub := &stubRAGBackend{}
	ragSvc, err := rag.NewService(&taijicfg.Config{Root: filepath.Dir(sourcesDir)}, rag.Options{Local: false})
	if err != nil {
		t.Fatal(err)
	}
	ragSvc.Backend = stub

	svc := NewService(sourcesDir, ragSvc, Options{
		PDFExtractor: func(_ context.Context, _ string) (string, error) {
			if failPDF {
				return "", errors.New("pdf is encrypted")
			}
			return "Manual page 1\nBaking temperature 240C\n", nil
		},
	})

	// 1. Add markdown -> default mode idx, status ready, indexed into isolated collection.
	mdSrc, err := svc.AddSource(context.Background(), originMD, "Sourdough Guide", "")
	if err != nil {
		t.Fatal(err)
	}
	if mdSrc.Mode != ModeIdx || mdSrc.Status != StatusReady || mdSrc.Kind != "md" {
		t.Fatalf("unexpected md source: %+v", mdSrc)
	}
	if mdSrc.TokenEstimate <= 0 || mdSrc.LineCount < 3 {
		t.Fatalf("unexpected stats: %+v", mdSrc)
	}
	if len(stub.indexCalls) != 1 || stub.indexCalls[0].Collection != svc.Collection() {
		t.Fatalf("expected index into %q, got %+v", svc.Collection(), stub.indexCalls)
	}

	// 2. Add PDF when extractor fails -> recorded with status error.
	pdfSrc, err := svc.AddSource(context.Background(), originPDF, "Oven Manual", ModeIdx)
	if err != nil {
		t.Fatalf("AddSource should record error status instead of failing hard: %v", err)
	}
	if pdfSrc.Status != StatusError || !strings.Contains(pdfSrc.ErrorMsg, "encrypted") {
		t.Fatalf("expected error status for encrypted PDF, got %+v", pdfSrc)
	}

	// 3. ReindexSource after PDF becomes readable -> extracted cache written and ready.
	failPDF = false
	pdfSrc, err = svc.ReindexSource(context.Background(), pdfSrc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if pdfSrc.Status != StatusReady || pdfSrc.ErrorMsg != "" {
		t.Fatalf("expected ready after reindex, got %+v", pdfSrc)
	}
	extracted := filepath.Join(sourcesDir, ".extracted", pdfSrc.ID+".txt")
	if _, err := os.Stat(extracted); err != nil {
		t.Fatalf("expected extracted PDF cache at %s: %v", extracted, err)
	}

	// 4. SetSourceMode pin / off.
	pinned, err := svc.SetSourceMode(context.Background(), mdSrc.ID, ModePin)
	if err != nil || pinned.Mode != ModePin {
		t.Fatalf("SetSourceMode(pin) = %+v, %v", pinned, err)
	}
	if !strings.Contains(svc.AssemblePrompt(0), "Keep starter warm.") {
		t.Fatalf("pinned source missing from prompt:\n%s", svc.AssemblePrompt(0))
	}

	// 5. RemoveSource cleans up copied file, extracted cache, chunks dir, and manifest.
	copiedPDF := filepath.Join(sourcesDir, pdfSrc.FilePath)
	chunksPDF := filepath.Join(sourcesDir, ".chunks", pdfSrc.ID)
	if err := svc.RemoveSource(context.Background(), pdfSrc.ID); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{copiedPDF, extracted, chunksPDF} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("expected %s to be removed after RemoveSource", p)
		}
	}
	if _, err := svc.ReadSource(pdfSrc.ID, 1, 10); err == nil {
		t.Fatal("expected ReadSource error after RemoveSource")
	}
}

func TestSourcesIsolationBetweenProjectsAndOffInvisible(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	dirA := taijicfg.ProjectNotebookSourcesDir(filepath.Join(taijicfg.NotebooksDir(), "alpha"))
	dirB := taijicfg.ProjectNotebookSourcesDir(filepath.Join(taijicfg.NotebooksDir(), "beta"))

	origin := filepath.Join(tmp, "notes.txt")
	_ = os.WriteFile(origin, []byte("Alpha secret keyword falcon.\n"), 0o644)
	originB := filepath.Join(tmp, "notes-b.txt")
	_ = os.WriteFile(originB, []byte("Beta public note about bread.\n"), 0o644)

	stub := &stubRAGBackend{hitsByColl: map[string][]rag.Hit{}}
	ragB, err := rag.NewService(&taijicfg.Config{Root: filepath.Dir(dirB)}, rag.Options{Local: false})
	if err != nil {
		t.Fatal(err)
	}
	ragB.Backend = stub

	svcA := NewService(dirA, ragB, Options{})
	svcB := NewService(dirB, ragB, Options{})

	if svcA.Collection() == svcB.Collection() || !strings.HasPrefix(svcB.Collection(), "sources-proj-") {
		t.Fatalf("expected distinct sources-proj-<hash> collections: A=%q B=%q", svcA.Collection(), svcB.Collection())
	}
	srcA, err := svcA.AddSource(context.Background(), origin, "Alpha Notes", ModeIdx)
	if err != nil {
		t.Fatal(err)
	}
	srcB, err := svcB.AddSource(context.Background(), originB, "Beta Notes", ModeIdx)
	if err != nil {
		t.Fatal(err)
	}

	// Poison collB with a hit pointing to project A's chunk path.
	stub.hitsByColl[svcB.Collection()] = []rag.Hit{
		{ID: "leak", Score: 0.99, Text: "Alpha secret keyword falcon.", Source: filepath.Join(dirA, ".chunks", srcA.ID, "chunk-000.txt")},
	}
	hits, err := svcB.Search(context.Background(), "falcon", "", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 0 {
		t.Fatalf("expected no cross-project hits, got %+v", hits)
	}

	// Turning srcB off hides it from ListActive, Search, ReadSource, and Prompt.
	if _, err := svcB.SetSourceMode(context.Background(), srcB.ID, ModeOff); err != nil {
		t.Fatal(err)
	}
	if svcB.HasActiveSources() {
		t.Fatal("expected HasActiveSources()=false when only source is off")
	}
	if len(svcB.ListActive()) != 0 {
		t.Fatalf("expected empty ListActive, got %+v", svcB.ListActive())
	}
	if _, err := svcB.ReadSource(srcB.ID, 1, 10); err == nil {
		t.Fatal("expected off source to be unreadable via ReadSource")
	}
	hitsOff, err := svcB.Search(context.Background(), "bread", "", 5)
	if err != nil || len(hitsOff) != 0 {
		t.Fatalf("expected off source hidden from Search, got hits=%+v err=%v", hitsOff, err)
	}
	if _, err := svcB.Search(context.Background(), "bread", srcB.ID, 5); err == nil {
		t.Fatal("expected error searching explicit off source_id")
	}
	if got := svcB.AssemblePrompt(0); got != "" {
		t.Fatalf("expected empty prompt when all sources off, got %q", got)
	}
}

func TestSourcesPinBudgetAndReadPagination(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	var b strings.Builder
	for i := 1; i <= 320; i++ {
		b.WriteString("Line content entry padding text number.\n")
	}
	bigFile := filepath.Join(tmp, "big.txt")
	if err := os.WriteFile(bigFile, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	idxFile := filepath.Join(tmp, "catalog.md")
	if err := os.WriteFile(idxFile, []byte("# Catalog Item\nShort indexed body.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	dir := taijicfg.ProjectNotebookSourcesDir(filepath.Join(taijicfg.NotebooksDir(), "budget"))
	svc := NewService(dir, nil, Options{MaxPinnedChars: 200, MaxReadLines: 250})

	pinSrc, err := svc.AddSource(context.Background(), bigFile, "Big Pin", ModePin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddSource(context.Background(), idxFile, "Catalog Doc", ModeIdx); err != nil {
		t.Fatal(err)
	}

	prompt := svc.AssemblePrompt(0)
	if !strings.Contains(prompt, "truncated") {
		t.Fatalf("expected truncation warning for pinned source exceeding budget:\n%s", prompt)
	}
	if !strings.Contains(prompt, "Catalog Doc") || strings.Contains(prompt, "Short indexed body.") {
		t.Fatalf("expected idx source as 1-line catalog only:\n%s", prompt)
	}

	page1, err := svc.ReadSource(pinSrc.ID, 1, 500)
	if err != nil {
		t.Fatal(err)
	}
	if page1.StartLine != 1 || page1.EndLine != 250 || page1.TotalLines != 320 {
		t.Fatalf("unexpected pagination cap: %+v", page1)
	}
	page2, err := svc.ReadSource(pinSrc.ID, 251, 500)
	if err != nil {
		t.Fatal(err)
	}
	if page2.StartLine != 251 || page2.EndLine != 320 {
		t.Fatalf("unexpected second page: %+v", page2)
	}
}
