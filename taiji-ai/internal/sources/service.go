package sources

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/coditary/taiji/internal/rag"
)

// Service manages a project's sources directory, sources.json manifest,
// extracted PDF caches, overlapping chunks, and isolated RAG collection.
type Service struct {
	dir                string
	collectionOverride string
	rag                *rag.Service
	maxPinned          int
	maxReadLines       int
	chunkChars         int
	chunkOverlap       int
	pdfExtractor       PDFExtractor

	mu              sync.Mutex
	manifest        Manifest
	loaded          bool
	global          *Service
	globalOverrides map[string]string
}

// NewService creates a project or global sources service rooted at sourcesDir.
func NewService(sourcesDir string, ragSvc *rag.Service, opts Options) *Service {
	maxPinned := opts.MaxPinnedChars
	if maxPinned <= 0 {
		maxPinned = defaultMaxPinned
	}
	maxRead := opts.MaxReadLines
	if maxRead <= 0 {
		maxRead = defaultMaxReadLines
	}
	chunkChars := opts.ChunkChars
	if chunkChars <= 0 {
		chunkChars = defaultChunkChars
	}
	chunkOverlap := opts.ChunkOverlap
	if chunkOverlap <= 0 {
		chunkOverlap = defaultChunkOverlap
	}
	extractor := opts.PDFExtractor
	if extractor == nil {
		extractor = DefaultPDFExtractor
	}
	return &Service{
		dir:                strings.TrimSpace(sourcesDir),
		collectionOverride: strings.TrimSpace(opts.Collection),
		rag:                ragSvc,
		maxPinned:          maxPinned,
		maxReadLines:       maxRead,
		chunkChars:         chunkChars,
		chunkOverlap:       chunkOverlap,
		pdfExtractor:       extractor,
	}
}

// Dir returns the sources directory path.
func (s *Service) Dir() string {
	if s == nil {
		return ""
	}
	return s.dir
}

// Collection returns the isolated RAG collection name for this sources service.
func (s *Service) Collection() string {
	if s == nil || s.dir == "" {
		return ""
	}
	if s.collectionOverride != "" {
		return s.collectionOverride
	}
	return rag.ProjectSourcesCollection(s.dir)
}

// SetGlobalLayer attaches a global sources library and optional per-project mode overrides.
func (s *Service) SetGlobalLayer(global *Service, overrides map[string]string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.global = global
	if len(overrides) == 0 {
		s.globalOverrides = nil
		return
	}
	copied := make(map[string]string, len(overrides))
	for k, v := range overrides {
		key := strings.TrimSpace(k)
		val := strings.ToLower(strings.TrimSpace(v))
		if key == "" || (val != ModePin && val != ModeIdx && val != ModeOff) {
			continue
		}
		copied[key] = val
	}
	s.globalOverrides = copied
}

// GlobalService returns the attached global sources library, if any.
func (s *Service) GlobalService() *Service {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.global
}

// SetGlobalOverride updates a single global source mode override ("" or "inherit" clears it).
func (s *Service) SetGlobalOverride(id, mode string) {
	if s == nil {
		return
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return
	}
	m := strings.ToLower(strings.TrimSpace(mode))
	s.mu.Lock()
	defer s.mu.Unlock()
	if m == "" || m == "inherit" {
		delete(s.globalOverrides, id)
		return
	}
	if m != ModePin && m != ModeIdx && m != ModeOff {
		return
	}
	if s.globalOverrides == nil {
		s.globalOverrides = map[string]string{}
	}
	s.globalOverrides[id] = m
}

func (s *Service) globalLayerSnapshot() (*Service, map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.global
	if len(s.globalOverrides) == 0 {
		return g, nil
	}
	copied := make(map[string]string, len(s.globalOverrides))
	for k, v := range s.globalOverrides {
		copied[k] = v
	}
	return g, copied
}

func (s *Service) manifestPath() string {
	return filepath.Join(s.dir, manifestFileName)
}

func (s *Service) extractedPath(id string) string {
	return filepath.Join(s.dir, extractedSubdir, id+".txt")
}

func (s *Service) chunksDir(id string) string {
	return filepath.Join(s.dir, chunksSubdir, id)
}

func (s *Service) ensureLoadedLocked() error {
	if s.loaded {
		return nil
	}
	s.manifest = Manifest{Version: manifestVersion}
	if s.dir == "" {
		s.loaded = true
		return nil
	}
	raw, err := os.ReadFile(s.manifestPath())
	if err != nil {
		if os.IsNotExist(err) {
			s.loaded = true
			return nil
		}
		return err
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return fmt.Errorf("parse %s: %w", manifestFileName, err)
	}
	if m.Version == 0 {
		m.Version = manifestVersion
	}
	s.manifest = m
	s.loaded = true
	return nil
}

func (s *Service) saveLocked() error {
	if s.dir == "" {
		return fmt.Errorf("sources directory is not configured")
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	s.manifest.Version = manifestVersion
	data, err := json.MarshalIndent(s.manifest, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.manifestPath() + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.manifestPath())
}

// Reload forces rereading sources.json from disk.
func (s *Service) Reload() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loaded = false
	return s.ensureLoadedLocked()
}

// ListAll returns all sources in the manifest (including off/error entries).
func (s *Service) ListAll() []Source {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(); err != nil {
		return nil
	}
	out := make([]Source, len(s.manifest.Sources))
	copy(out, s.manifest.Sources)
	return out
}

// ListGlobalWithOverrides returns global sources annotated with effective mode & override status.
func (s *Service) ListGlobalWithOverrides() []Source {
	if s == nil {
		return nil
	}
	g, overrides := s.globalLayerSnapshot()
	if g == nil {
		return nil
	}
	raw := g.ListAll()
	out := make([]Source, 0, len(raw))
	for _, src := range raw {
		src.Scope = "global"
		src.GlobalMode = src.Mode
		if ov, ok := overrides[src.ID]; ok {
			src.Mode = ov
			src.Overridden = true
		}
		out = append(out, src)
	}
	return out
}

// ListActive returns only effective sources with mode != off and status == ready.
// Project-local sources come first and win on ID collisions; global sources follow.
func (s *Service) ListActive() []Source {
	all := s.ListAll()
	var out []Source
	seen := map[string]bool{}
	for _, src := range all {
		if src.IsActive() {
			if src.Scope == "" {
				src.Scope = "project"
			}
			out = append(out, src)
			seen[src.ID] = true
		}
	}
	for _, src := range s.ListGlobalWithOverrides() {
		if seen[src.ID] || !src.IsActive() {
			continue
		}
		out = append(out, src)
	}
	return out
}

// HasActiveSources reports whether at least one source is active and ready.
func (s *Service) HasActiveSources() bool {
	return len(s.ListActive()) > 0
}

// PinnedBudget returns total chars of active pinned sources and the configured budget cap.
func (s *Service) PinnedBudget() (pinnedChars, maxPinnedChars int) {
	if s == nil {
		return 0, defaultMaxPinned
	}
	maxPinnedChars = s.maxPinned
	for _, src := range s.ListActive() {
		if src.Mode != ModePin {
			continue
		}
		text, err := s.readTextForSource(src)
		if err != nil {
			continue
		}
		pinnedChars += len(strings.TrimSpace(text))
	}
	return pinnedChars, maxPinnedChars
}

// SetSourceTitle updates the display title of an existing source in sources.json.
func (s *Service) SetSourceTitle(id, title string) (Source, error) {
	if s == nil {
		return Source{}, fmt.Errorf("sources service is not configured")
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return Source{}, fmt.Errorf("title is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(); err != nil {
		return Source{}, err
	}
	idx := s.findIndexLocked(id)
	if idx < 0 {
		return Source{}, fmt.Errorf("source %q not found", id)
	}
	s.manifest.Sources[idx].Title = title
	s.manifest.Sources[idx].UpdatedAt = time.Now().UTC()
	out := s.manifest.Sources[idx]
	if err := s.saveLocked(); err != nil {
		return Source{}, err
	}
	return out, nil
}

// AddSource copies originPath into the sources directory, extracts text, records it in
// sources.json, and indexes it into the isolated RAG collection when active and ready.
func (s *Service) AddSource(ctx context.Context, originPath, title, mode string) (Source, error) {
	if s == nil || s.dir == "" {
		return Source{}, fmt.Errorf("sources service is not configured")
	}
	originPath = strings.TrimSpace(originPath)
	if originPath == "" {
		return Source{}, fmt.Errorf("origin_path is required")
	}
	absOrigin, err := filepath.Abs(originPath)
	if err != nil {
		return Source{}, err
	}
	info, err := os.Stat(absOrigin)
	if err != nil {
		return Source{}, err
	}
	if info.IsDir() {
		return Source{}, fmt.Errorf("source path must be a file, not a directory")
	}
	normMode, err := normalizeMode(mode, ModeIdx)
	if err != nil {
		return Source{}, err
	}

	title = strings.TrimSpace(title)
	if title == "" {
		base := filepath.Base(absOrigin)
		title = strings.TrimSuffix(base, filepath.Ext(base))
	}
	kind, mime := detectKindAndMime(absOrigin)
	ext := strings.ToLower(filepath.Ext(absOrigin))

	s.mu.Lock()
	if err := s.ensureLoadedLocked(); err != nil {
		s.mu.Unlock()
		return Source{}, err
	}
	id := s.uniqueIDLocked(title)
	relPath := id + ext
	destPath := filepath.Join(s.dir, relPath)
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		s.mu.Unlock()
		return Source{}, err
	}
	if err := copyFile(absOrigin, destPath); err != nil {
		s.mu.Unlock()
		return Source{}, err
	}
	now := time.Now().UTC()
	src := Source{
		ID:         id,
		Title:      title,
		FilePath:   relPath,
		OriginPath: absOrigin,
		MimeType:   mime,
		Kind:       kind,
		Mode:       normMode,
		Status:     StatusReady,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	s.manifest.Sources = append(s.manifest.Sources, src)
	idx := len(s.manifest.Sources) - 1
	s.ingestLocked(ctx, &s.manifest.Sources[idx])
	out := s.manifest.Sources[idx]
	err = s.saveLocked()
	s.mu.Unlock()
	if err != nil {
		return Source{}, err
	}
	return out, nil
}

// ReindexSource re-extracts text, refreshes chunks/stats, and reindexes into RAG.
func (s *Service) ReindexSource(ctx context.Context, id string) (Source, error) {
	if s == nil {
		return Source{}, fmt.Errorf("sources service is not configured")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(); err != nil {
		return Source{}, err
	}
	idx := s.findIndexLocked(id)
	if idx < 0 {
		return Source{}, fmt.Errorf("source %q not found", id)
	}
	s.manifest.Sources[idx].UpdatedAt = time.Now().UTC()
	s.ingestLocked(ctx, &s.manifest.Sources[idx])
	out := s.manifest.Sources[idx]
	if err := s.saveLocked(); err != nil {
		return Source{}, err
	}
	return out, nil
}

// SetSourceMode updates a source's mode (pin | idx | off).
func (s *Service) SetSourceMode(ctx context.Context, id, mode string) (Source, error) {
	if s == nil {
		return Source{}, fmt.Errorf("sources service is not configured")
	}
	normMode, err := normalizeMode(mode, "")
	if err != nil {
		return Source{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(); err != nil {
		return Source{}, err
	}
	idx := s.findIndexLocked(id)
	if idx < 0 {
		return Source{}, fmt.Errorf("source %q not found", id)
	}
	prev := s.manifest.Sources[idx].Mode
	s.manifest.Sources[idx].Mode = normMode
	s.manifest.Sources[idx].UpdatedAt = time.Now().UTC()
	if prev == ModeOff && normMode != ModeOff && s.manifest.Sources[idx].Status == StatusReady {
		s.ingestLocked(ctx, &s.manifest.Sources[idx])
	}
	out := s.manifest.Sources[idx]
	if err := s.saveLocked(); err != nil {
		return Source{}, err
	}
	return out, nil
}

// RemoveSource deletes a source entry from sources.json plus its copied file,
// extracted cache, and chunk files.
func (s *Service) RemoveSource(_ context.Context, id string) error {
	if s == nil {
		return fmt.Errorf("sources service is not configured")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(); err != nil {
		return err
	}
	idx := s.findIndexLocked(id)
	if idx < 0 {
		return fmt.Errorf("source %q not found", id)
	}
	src := s.manifest.Sources[idx]
	s.manifest.Sources = append(s.manifest.Sources[:idx], s.manifest.Sources[idx+1:]...)

	if src.FilePath != "" {
		_ = os.Remove(filepath.Join(s.dir, filepath.Clean(src.FilePath)))
	}
	_ = os.Remove(s.extractedPath(src.ID))
	_ = os.RemoveAll(s.chunksDir(src.ID))

	return s.saveLocked()
}

func (s *Service) ingestLocked(ctx context.Context, src *Source) {
	absPath := filepath.Join(s.dir, src.FilePath)
	var text string
	var err error
	if src.Kind == "pdf" {
		text, err = s.pdfExtractor(ctx, absPath)
		if err != nil {
			src.Status = StatusError
			src.ErrorMsg = err.Error()
			src.TokenEstimate = 0
			src.LineCount = 0
			return
		}
		extracted := s.extractedPath(src.ID)
		if mkErr := os.MkdirAll(filepath.Dir(extracted), 0o755); mkErr != nil {
			src.Status = StatusError
			src.ErrorMsg = mkErr.Error()
			return
		}
		if wErr := os.WriteFile(extracted, []byte(text), 0o644); wErr != nil {
			src.Status = StatusError
			src.ErrorMsg = wErr.Error()
			return
		}
	} else {
		raw, rErr := os.ReadFile(absPath)
		if rErr != nil {
			src.Status = StatusError
			src.ErrorMsg = rErr.Error()
			src.TokenEstimate = 0
			src.LineCount = 0
			return
		}
		text = string(raw)
	}

	lines := splitLinesNormalized(text)
	src.Status = StatusReady
	src.ErrorMsg = ""
	src.LineCount = len(lines)
	src.TokenEstimate = estimateTokens(text)

	if src.Mode == ModeOff {
		return
	}
	chunkPaths := s.writeChunkFiles(src.ID, text)
	if s.rag != nil && len(chunkPaths) > 0 {
		coll := s.Collection()
		if coll != "" {
			_, _ = s.rag.Index(ctx, rag.IndexRequest{
				Collection:  coll,
				SourcePaths: chunkPaths,
			})
		}
	}
}

func (s *Service) writeChunkFiles(id, text string) []string {
	cDir := s.chunksDir(id)
	_ = os.RemoveAll(cDir)
	chunks := buildLineChunks(text, s.chunkChars, s.chunkOverlap)
	if len(chunks) == 0 {
		return nil
	}
	if err := os.MkdirAll(cDir, 0o755); err != nil {
		return nil
	}
	paths := make([]string, 0, len(chunks))
	for _, ch := range chunks {
		name := fmt.Sprintf("chunk-%04d-L%d-L%d.txt", ch.index, ch.startLine, ch.endLine)
		full := filepath.Join(cDir, name)
		if err := os.WriteFile(full, []byte(ch.text), 0o644); err != nil {
			continue
		}
		paths = append(paths, rag.CanonicalPath(full))
	}
	return paths
}

func (s *Service) ownerForSource(src Source) *Service {
	if src.Scope == "global" {
		if g, _ := s.globalLayerSnapshot(); g != nil {
			return g
		}
	}
	return s
}

func (s *Service) readTextForSource(src Source) (string, error) {
	owner := s.ownerForSource(src)
	if src.Kind == "pdf" {
		raw, err := os.ReadFile(owner.extractedPath(src.ID))
		if err != nil {
			return "", err
		}
		return string(raw), nil
	}
	raw, err := os.ReadFile(filepath.Join(owner.dir, src.FilePath))
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// PreviewSource returns a bounded plain-text preview for any source in the manifest
// (including off sources). For PDFs, it returns the extracted text cache (.extracted/<id>.txt)
// marked read-only so users can inspect what pdftotext extracted.
func (s *Service) PreviewSource(id string, maxChars int) (SourcePreview, error) {
	if s == nil {
		return SourcePreview{}, fmt.Errorf("sources service is not configured")
	}
	if maxChars <= 0 {
		maxChars = 128 * 1024
	}
	s.mu.Lock()
	if err := s.ensureLoadedLocked(); err != nil {
		s.mu.Unlock()
		return SourcePreview{}, err
	}
	idx := s.findIndexLocked(id)
	var src Source
	found := false
	if idx >= 0 {
		src = s.manifest.Sources[idx]
		found = true
	}
	globalSvc := s.global
	s.mu.Unlock()

	if !found {
		if globalSvc != nil {
			prev, err := globalSvc.PreviewSource(id, maxChars)
			if err != nil {
				return SourcePreview{}, err
			}
			// Global sources previewed from inside a project layer are read-only there.
			prev.ReadOnly = true
			return prev, nil
		}
		return SourcePreview{}, fmt.Errorf("source %q not found", id)
	}

	if src.Status == StatusError {
		return SourcePreview{}, fmt.Errorf("%s", src.ErrorMsg)
	}
	var absPath string
	extracted := false
	readOnly := false
	if src.Kind == "pdf" {
		absPath = rag.CanonicalPath(s.extractedPath(src.ID))
		extracted = true
		readOnly = true
	} else {
		absPath = rag.CanonicalPath(filepath.Join(s.dir, src.FilePath))
	}
	raw, err := os.ReadFile(absPath)
	if err != nil {
		return SourcePreview{}, err
	}
	text := string(raw)
	lines := splitLinesNormalized(text)
	totalLen := len(text)
	truncated := false
	if totalLen > maxChars {
		text = text[:maxChars] + fmt.Sprintf("\n\n[preview truncated: showing %d of %d chars]", maxChars, totalLen)
		truncated = true
	}
	meta := fmt.Sprintf("%s · %d lines · ~%d tok", src.Kind, len(lines), src.TokenEstimate)
	if extracted {
		meta = fmt.Sprintf("pdf extracted · %d lines · ~%d tok", len(lines), src.TokenEstimate)
	}
	return SourcePreview{
		Title:     src.Title,
		AbsPath:   absPath,
		Meta:      meta,
		LineCount: len(lines),
		Truncated: truncated,
		ReadOnly:  readOnly,
		Extracted: extracted,
		Content:   text,
	}, nil
}

// ReadSource reads a paginated 1-based inclusive line slice from an active source.
func (s *Service) ReadSource(id string, startLine, endLine int) (ReadResult, error) {
	src, ok := s.getActiveByID(id)
	if !ok {
		return ReadResult{}, fmt.Errorf("source %q not found or disabled", id)
	}
	text, err := s.readTextForSource(src)
	if err != nil {
		return ReadResult{}, err
	}
	lines := splitLinesNormalized(text)
	total := len(lines)
	if total == 0 {
		return ReadResult{
			SourceID:   src.ID,
			Title:      src.Title,
			StartLine:  0,
			EndLine:    0,
			TotalLines: 0,
			Content:    "",
		}, nil
	}
	if startLine <= 0 {
		startLine = 1
	}
	if startLine > total {
		return ReadResult{}, fmt.Errorf("start_line %d exceeds total lines %d", startLine, total)
	}
	maxEnd := startLine + s.maxReadLines - 1
	if endLine <= 0 || endLine > maxEnd {
		endLine = maxEnd
	}
	if endLine > total {
		endLine = total
	}
	var b strings.Builder
	for i := startLine; i <= endLine; i++ {
		fmt.Fprintf(&b, "%d: %s\n", i, lines[i-1])
	}
	return ReadResult{
		SourceID:   src.ID,
		Title:      src.Title,
		StartLine:  startLine,
		EndLine:    endLine,
		TotalLines: total,
		Content:    strings.TrimRight(b.String(), "\n"),
	}, nil
}

// Search performs hybrid BM25 + RAG search across active sources (optionally filtered to sourceID).
func (s *Service) Search(ctx context.Context, query, sourceID string, topK int) ([]SearchHit, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("query is required")
	}
	if topK <= 0 {
		topK = 5
	}
	sourceID = strings.TrimSpace(sourceID)
	var active []Source
	if sourceID != "" {
		src, ok := s.getActiveByID(sourceID)
		if !ok {
			return nil, fmt.Errorf("source %q not found or disabled", sourceID)
		}
		active = []Source{src}
	} else {
		active = s.ListActive()
	}
	if len(active) == 0 {
		return nil, nil
	}

	// Build BM25 corpus over active source line chunks.
	var docs []bm25Doc
	activeByChunkDir := map[string]Source{}
	globalByChunkDir := map[string]Source{}
	for _, src := range active {
		owner := s.ownerForSource(src)
		cDir := rag.CanonicalPath(owner.chunksDir(src.ID))
		if src.Scope == "global" && owner != s {
			globalByChunkDir[cDir] = src
		} else {
			activeByChunkDir[cDir] = src
		}
		text, err := s.readTextForSource(src)
		if err != nil {
			continue
		}
		for _, ch := range buildLineChunks(text, s.chunkChars, s.chunkOverlap) {
			toks := tokenize(ch.text)
			tf := make(map[string]int, len(toks))
			for _, tok := range toks {
				tf[tok]++
			}
			docs = append(docs, bm25Doc{
				sourceID:  src.ID,
				title:     src.Title,
				startLine: ch.startLine,
				endLine:   ch.endLine,
				text:      ch.text,
				tf:        tf,
				length:    len(toks),
			})
		}
	}

	hits := scoreBM25(docs, query, topK*2)

	queryRAG := func(svc *Service, allowed map[string]Source, scoreBias float64) {
		if svc == nil || svc.rag == nil || svc.Collection() == "" || len(allowed) == 0 {
			return
		}
		ragHits, err := svc.rag.Query(ctx, rag.QueryRequest{
			Collection: svc.Collection(),
			Query:      query,
			TopK:       topK * 2,
		})
		if err != nil {
			return
		}
		for _, rh := range ragHits {
			canonSrc := rag.CanonicalPath(rh.Source)
			chunkDir := rag.CanonicalPath(filepath.Dir(canonSrc))
			src, ok := allowed[chunkDir]
			if !ok {
				// Strictly reject hits outside active sources of this scope.
				continue
			}
			startL, endL := parseChunkLineRange(filepath.Base(canonSrc))
			hits = append(hits, SearchHit{
				SourceID:  src.ID,
				Title:     src.Title,
				StartLine: startL,
				EndLine:   endL,
				Snippet:   makeSnippet(rh.Text, 280),
				Score:     float64(rh.Score) + scoreBias,
				Via:       "rag",
			})
		}
	}

	// Project hits get a tiny tie-break advantage over global hits.
	queryRAG(s, activeByChunkDir, 1e-6)
	if g, _ := s.globalLayerSnapshot(); g != nil {
		queryRAG(g, globalByChunkDir, 0)
	}

	// Deduplicate by (sourceID, startLine, endLine) keeping highest score.
	sortSearchHits(hits)
	seen := map[string]struct{}{}
	out := make([]SearchHit, 0, topK)
	for _, h := range hits {
		key := fmt.Sprintf("%s:%d:%d", h.SourceID, h.StartLine, h.EndLine)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, h)
		if len(out) >= topK {
			break
		}
	}
	return out, nil
}

// AssemblePrompt builds the prompt section for active sources:
//   - pin sources embedded up to maxPinnedChars (with explicit truncation warning)
//   - idx sources as a compact 1-line catalog
//   - off sources completely omitted
func (s *Service) AssemblePrompt(maxPinnedChars int) string {
	active := s.ListActive()
	if len(active) == 0 {
		return ""
	}
	if maxPinnedChars <= 0 {
		maxPinnedChars = s.maxPinned
	}

	var pinned []Source
	var indexed []Source
	for _, src := range active {
		if src.Mode == ModePin {
			pinned = append(pinned, src)
		} else if src.Mode == ModeIdx {
			indexed = append(indexed, src)
		}
	}

	var sections []string
	if len(pinned) > 0 {
		used := 0
		var b strings.Builder
		b.WriteString("## Project sources (pinned)\n")
		for _, src := range pinned {
			text, err := s.readTextForSource(src)
			if err != nil {
				continue
			}
			body := strings.TrimSpace(text)
			if body == "" {
				continue
			}
			remaining := maxPinnedChars - used
			if remaining <= 0 {
				fmt.Fprintf(&b, "\n### %s (`%s`)\n[truncated: pinned source budget (%d chars) exceeded; use source_read(\"%s\", 1, %d)]\n",
					src.Title, src.ID, maxPinnedChars, src.ID, s.maxReadLines)
				continue
			}
			if len(body) > remaining {
				fmt.Fprintf(&b, "\n### %s (`%s`)\n%s\n[truncated: showing %d of %d chars; use source_read(\"%s\", 1, %d) to read more]\n",
					src.Title, src.ID, body[:remaining], remaining, len(body), src.ID, s.maxReadLines)
				used = maxPinnedChars
			} else {
				fmt.Fprintf(&b, "\n### %s (`%s`)\n%s\n", src.Title, src.ID, body)
				used += len(body)
			}
		}
		sections = append(sections, strings.TrimSpace(b.String()))
	}

	if len(indexed) > 0 {
		var b strings.Builder
		b.WriteString("## Project sources (indexed catalog)\n")
		b.WriteString("Use `source_search` and `source_read` to inspect these on demand:\n")
		for _, src := range indexed {
			fmt.Fprintf(&b, "- `%s` | %s | ~%d tok\n", src.ID, src.Title, src.TokenEstimate)
		}
		sections = append(sections, strings.TrimSpace(b.String()))
	}
	return strings.Join(sections, "\n\n")
}

func (s *Service) getActiveByID(id string) (Source, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Source{}, false
	}
	for _, src := range s.ListActive() {
		if src.ID == id {
			return src, true
		}
	}
	return Source{}, false
}

func (s *Service) findIndexLocked(id string) int {
	id = strings.TrimSpace(id)
	for i, src := range s.manifest.Sources {
		if src.ID == id {
			return i
		}
	}
	return -1
}

func (s *Service) uniqueIDLocked(title string) string {
	base := slugify(title)
	exists := func(candidate string) bool {
		return s.findIndexLocked(candidate) >= 0
	}
	if !exists(base) {
		return base
	}
	for i := 2; ; i++ {
		cand := fmt.Sprintf("%s-%d", base, i)
		if !exists(cand) {
			return cand
		}
	}
}

func slugify(s string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if r <= unicode.MaxASCII {
				b.WriteRune(r)
				lastDash = false
				continue
			}
		}
		if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "source"
	}
	if len(out) > 48 {
		out = strings.Trim(out[:48], "-")
	}
	return out
}

func normalizeMode(mode, def string) (string, error) {
	m := strings.ToLower(strings.TrimSpace(mode))
	if m == "" {
		if def != "" {
			return def, nil
		}
		return "", fmt.Errorf("mode is required (pin, idx, or off)")
	}
	switch m {
	case ModePin, ModeIdx, ModeOff:
		return m, nil
	default:
		return "", fmt.Errorf("invalid mode %q (expected pin, idx, or off)", mode)
	}
}

func parseChunkLineRange(name string) (int, int) {
	// Expected format: chunk-0000-L1-L40.txt
	base := strings.TrimSuffix(name, filepath.Ext(name))
	parts := strings.Split(base, "-")
	if len(parts) < 4 {
		return 1, 1
	}
	start, err1 := strconv.Atoi(strings.TrimPrefix(parts[len(parts)-2], "L"))
	end, err2 := strconv.Atoi(strings.TrimPrefix(parts[len(parts)-1], "L"))
	if err1 != nil || err2 != nil || start <= 0 {
		return 1, 1
	}
	if end < start {
		end = start
	}
	return start, end
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
