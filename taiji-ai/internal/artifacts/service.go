package artifacts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"github.com/coditary/taiji/internal/sources"
)

// Service manages an artifacts directory and its atomic artifacts.json manifest.
type Service struct {
	dir          string
	maxReadLines int

	mu       sync.Mutex
	manifest Manifest
	loaded   bool
}

// NewService creates an artifacts service rooted at artifactsDir.
func NewService(artifactsDir string) *Service {
	return &Service{
		dir:          strings.TrimSpace(artifactsDir),
		maxReadLines: defaultMaxReadLines,
	}
}

// Dir returns the configured artifacts directory path.
func (s *Service) Dir() string {
	if s == nil {
		return ""
	}
	return s.dir
}

// HasArtifacts reports whether at least one artifact exists in the manifest.
func (s *Service) HasArtifacts() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(); err != nil {
		return false
	}
	return len(s.manifest.Artifacts) > 0
}

// Reload forces rereading artifacts.json from disk.
func (s *Service) Reload() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loaded = false
	return s.ensureLoadedLocked()
}

func (s *Service) manifestPath() string {
	return filepath.Join(s.dir, manifestFileName)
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
		return fmt.Errorf("artifacts directory is not configured")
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

// AbsPath returns the validated absolute path for an artifact inside the service directory.
func (s *Service) AbsPath(a Artifact) (string, error) {
	if s == nil || s.dir == "" {
		return "", fmt.Errorf("artifacts directory is not configured")
	}
	rel := strings.TrimSpace(a.FilePath)
	if rel == "" {
		return "", fmt.Errorf("artifact %q has empty file_path", a.ID)
	}
	base, err := filepath.Abs(s.dir)
	if err != nil {
		return "", err
	}
	full, err := filepath.Abs(filepath.Join(base, rel))
	if err != nil {
		return "", err
	}
	check, err := filepath.Rel(base, full)
	if err != nil || check == ".." || strings.HasPrefix(check, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("artifact path %q escapes artifacts directory", rel)
	}
	return full, nil
}

// CreateTextArtifact writes text/Markdown/code/SVG/HTML content to <id>_v<n>.<ext>
// and records metadata atomically in artifacts.json.
func (s *Service) CreateTextArtifact(req CreateTextRequest) (Artifact, error) {
	if s == nil || s.dir == "" {
		return Artifact{}, fmt.Errorf("artifacts service is not configured")
	}
	kind, err := normalizeKind(req.Kind)
	if err != nil {
		return Artifact{}, err
	}
	if !IsTextKind(kind) {
		return Artifact{}, fmt.Errorf("kind %q is not a text artifact kind (expected document, code, svg, or html)", kind)
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		return Artifact{}, fmt.Errorf("title is required")
	}
	ext := normalizeExt(req.Ext, kind)
	mime := strings.TrimSpace(req.MimeType)
	if mime == "" {
		mime = defaultMimeForKind(kind, ext)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(); err != nil {
		return Artifact{}, err
	}

	parentID := strings.TrimSpace(req.ParentID)
	version, baseSlug, err := s.resolveVersionLocked(parentID, title)
	if err != nil {
		return Artifact{}, err
	}
	id := s.uniqueIDLocked(baseSlug, version)
	relPath := fmt.Sprintf("%s_v%d%s", id, version, ext)
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return Artifact{}, err
	}
	dest := filepath.Join(s.dir, relPath)
	raw := []byte(req.Content)
	if err := writeFileAtomic(dest, raw); err != nil {
		return Artifact{}, err
	}

	art := Artifact{
		ID:        id,
		Kind:      kind,
		Title:     title,
		FilePath:  relPath,
		MimeType:  mime,
		Version:   version,
		ParentID:  parentID,
		ChatID:    strings.TrimSpace(req.ChatID),
		Prompt:    strings.TrimSpace(req.Prompt),
		Model:     strings.TrimSpace(req.Model),
		SizeBytes: int64(len(raw)),
		CreatedAt: time.Now().UTC(),
	}
	s.manifest.Artifacts = append(s.manifest.Artifacts, art)
	if err := s.saveLocked(); err != nil {
		_ = os.Remove(dest)
		return Artifact{}, err
	}
	return art, nil
}

// RegisterMediaArtifact ingests a generated binary file (image, audio, video) into
// <artifacts_dir>/<id>_v<n>.<ext>, computes size_bytes, and persists metadata.
func (s *Service) RegisterMediaArtifact(req RegisterMediaRequest) (Artifact, error) {
	if s == nil || s.dir == "" {
		return Artifact{}, fmt.Errorf("artifacts service is not configured")
	}
	kind, err := normalizeKind(req.Kind)
	if err != nil {
		return Artifact{}, err
	}
	srcPath := strings.TrimSpace(req.SourcePath)
	if srcPath == "" {
		return Artifact{}, fmt.Errorf("source_path is required")
	}
	absSrc, err := filepath.Abs(srcPath)
	if err != nil {
		return Artifact{}, err
	}
	info, err := os.Stat(absSrc)
	if err != nil {
		return Artifact{}, err
	}
	if info.IsDir() {
		return Artifact{}, fmt.Errorf("source_path must be a file, not a directory")
	}

	title := strings.TrimSpace(req.Title)
	if title == "" {
		base := filepath.Base(absSrc)
		title = strings.TrimSuffix(base, filepath.Ext(base))
	}
	if title == "" {
		title = kind
	}
	ext := strings.ToLower(filepath.Ext(absSrc))
	if ext == "" {
		ext = defaultExtForKind(kind)
	}
	mime := strings.TrimSpace(req.MimeType)
	if mime == "" {
		mime = defaultMimeForKind(kind, ext)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(); err != nil {
		return Artifact{}, err
	}

	parentID := strings.TrimSpace(req.ParentID)
	version, baseSlug, err := s.resolveVersionLocked(parentID, title)
	if err != nil {
		return Artifact{}, err
	}
	id := s.uniqueIDLocked(baseSlug, version)
	relPath := fmt.Sprintf("%s_v%d%s", id, version, ext)
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return Artifact{}, err
	}
	dest := filepath.Join(s.dir, relPath)
	if err := ingestFile(absSrc, dest, req.Move); err != nil {
		return Artifact{}, err
	}
	destInfo, err := os.Stat(dest)
	if err != nil {
		return Artifact{}, err
	}

	art := Artifact{
		ID:        id,
		Kind:      kind,
		Title:     title,
		FilePath:  relPath,
		MimeType:  mime,
		Version:   version,
		ParentID:  parentID,
		ChatID:    strings.TrimSpace(req.ChatID),
		Prompt:    strings.TrimSpace(req.Prompt),
		Model:     strings.TrimSpace(req.Model),
		SizeBytes: destInfo.Size(),
		CreatedAt: time.Now().UTC(),
	}
	s.manifest.Artifacts = append(s.manifest.Artifacts, art)
	if err := s.saveLocked(); err != nil {
		_ = os.Remove(dest)
		return Artifact{}, err
	}
	return art, nil
}

// List returns artifacts matching kindFilter (or all artifacts when empty).
func (s *Service) List(kindFilter string) []Artifact {
	if s == nil {
		return nil
	}
	filter := strings.ToLower(strings.TrimSpace(kindFilter))
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(); err != nil {
		return nil
	}
	out := make([]Artifact, 0, len(s.manifest.Artifacts))
	for _, a := range s.manifest.Artifacts {
		if filter != "" && a.Kind != filter {
			continue
		}
		out = append(out, a)
	}
	return out
}

// Get returns a single artifact by id.
func (s *Service) Get(id string) (Artifact, bool) {
	if s == nil {
		return Artifact{}, false
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return Artifact{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(); err != nil {
		return Artifact{}, false
	}
	idx := s.findIndexLocked(id)
	if idx < 0 {
		return Artifact{}, false
	}
	return s.manifest.Artifacts[idx], true
}

// ReadText reads a 1-based paginated slice of lines (capped at 250 lines) for text
// artifacts, or returns metadata + file path without dumping binary bytes for media.
func (s *Service) ReadText(id string, startLine, endLine int) (ReadResult, error) {
	art, ok := s.Get(id)
	if !ok {
		return ReadResult{}, fmt.Errorf("artifact %q not found", id)
	}
	absPath, err := s.AbsPath(art)
	if err != nil {
		return ReadResult{}, err
	}
	if !isTextArtifact(art) {
		return ReadResult{
			Artifact: art,
			AbsPath:  absPath,
			IsBinary: true,
		}, nil
	}
	raw, err := os.ReadFile(absPath)
	if err != nil {
		return ReadResult{}, err
	}
	lines := splitLinesNormalized(string(raw))
	total := len(lines)
	if total == 0 {
		return ReadResult{
			Artifact:   art,
			AbsPath:    absPath,
			IsBinary:   false,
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
		return ReadResult{
			Artifact:   art,
			AbsPath:    absPath,
			IsBinary:   false,
			StartLine:  startLine,
			EndLine:    total,
			TotalLines: total,
			Content:    "",
		}, nil
	}
	maxLines := s.maxReadLines
	if maxLines <= 0 {
		maxLines = defaultMaxReadLines
	}
	if endLine <= 0 {
		endLine = startLine + maxLines - 1
	}
	if endLine-startLine+1 > maxLines {
		endLine = startLine + maxLines - 1
	}
	if endLine > total {
		endLine = total
	}
	var b strings.Builder
	for i := startLine; i <= endLine; i++ {
		if i > startLine {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "%d: %s", i, lines[i-1])
	}
	return ReadResult{
		Artifact:   art,
		AbsPath:    absPath,
		IsBinary:   false,
		StartLine:  startLine,
		EndLine:    endLine,
		TotalLines: total,
		Content:    b.String(),
	}, nil
}

// Remove deletes an artifact file and removes its entry from artifacts.json.
func (s *Service) Remove(id string) error {
	if s == nil || s.dir == "" {
		return fmt.Errorf("artifacts service is not configured")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(); err != nil {
		return err
	}
	idx := s.findIndexLocked(id)
	if idx < 0 {
		return fmt.Errorf("artifact %q not found", id)
	}
	art := s.manifest.Artifacts[idx]
	if absPath, err := s.AbsPath(art); err == nil {
		if rmErr := os.Remove(absPath); rmErr != nil && !os.IsNotExist(rmErr) {
			return rmErr
		}
	}
	s.manifest.Artifacts = append(s.manifest.Artifacts[:idx], s.manifest.Artifacts[idx+1:]...)
	return s.saveLocked()
}

// PromoteToSource promotes a text-based artifact into the provided sources.Service
// (default mode: idx), rejecting binary media artifacts cleanly.
func (s *Service) PromoteToSource(ctx context.Context, id string, sourcesSvc *sources.Service, mode string) (sources.Source, error) {
	if sourcesSvc == nil {
		return sources.Source{}, fmt.Errorf("sources service is not configured")
	}
	art, ok := s.Get(id)
	if !ok {
		return sources.Source{}, fmt.Errorf("artifact %q not found", id)
	}
	if !isTextArtifact(art) {
		return sources.Source{}, fmt.Errorf("cannot promote %s artifact %q to a source (only text artifacts are supported)", art.Kind, art.ID)
	}
	absPath, err := s.AbsPath(art)
	if err != nil {
		return sources.Source{}, err
	}
	cleanTarget := filepath.Clean(absPath)
	for _, existing := range sourcesSvc.ListAll() {
		if orig := strings.TrimSpace(existing.OriginPath); orig != "" && filepath.Clean(orig) == cleanTarget {
			return existing, nil
		}
	}
	m := strings.TrimSpace(mode)
	if m == "" {
		m = sources.ModeIdx
	}
	return sourcesSvc.AddSource(ctx, absPath, art.Title, m)
}

func (s *Service) findIndexLocked(id string) int {
	id = strings.TrimSpace(id)
	for i, a := range s.manifest.Artifacts {
		if a.ID == id {
			return i
		}
	}
	return -1
}

func (s *Service) rootAncestorLocked(id string) string {
	visited := map[string]bool{}
	cur := strings.TrimSpace(id)
	for cur != "" && !visited[cur] {
		visited[cur] = true
		idx := s.findIndexLocked(cur)
		if idx < 0 {
			return cur
		}
		parent := strings.TrimSpace(s.manifest.Artifacts[idx].ParentID)
		if parent == "" {
			return cur
		}
		cur = parent
	}
	return cur
}

func (s *Service) resolveVersionLocked(parentID, title string) (int, string, error) {
	if parentID == "" {
		return 1, slugify(title), nil
	}
	if s.findIndexLocked(parentID) < 0 {
		return 0, "", fmt.Errorf("parent artifact %q not found", parentID)
	}
	rootID := s.rootAncestorLocked(parentID)
	maxVer := 0
	for _, a := range s.manifest.Artifacts {
		if s.rootAncestorLocked(a.ID) == rootID && a.Version > maxVer {
			maxVer = a.Version
		}
	}
	if maxVer <= 0 {
		maxVer = 1
	}
	return maxVer + 1, rootID, nil
}

func (s *Service) uniqueIDLocked(baseSlug string, version int) string {
	base := slugify(baseSlug)
	if version > 1 {
		base = fmt.Sprintf("%s-v%d", base, version)
	}
	if s.findIndexLocked(base) < 0 {
		return base
	}
	for i := 2; ; i++ {
		cand := fmt.Sprintf("%s-%d", base, i)
		if s.findIndexLocked(cand) < 0 {
			return cand
		}
	}
}

func isTextArtifact(a Artifact) bool {
	if IsTextKind(a.Kind) {
		return true
	}
	if IsBinaryMediaKind(a.Kind) {
		return false
	}
	switch strings.ToLower(filepath.Ext(a.FilePath)) {
	case ".md", ".txt", ".svg", ".html", ".htm", ".json", ".csv", ".yaml", ".yml":
		return true
	default:
		return false
	}
}

func normalizeKind(kind string) (string, error) {
	k := strings.ToLower(strings.TrimSpace(kind))
	switch k {
	case KindImage, KindAudio, KindVideo, KindDocument, KindCode, KindSVG, KindHTML:
		return k, nil
	case "markdown", "md", "text", "doc":
		return KindDocument, nil
	default:
		return "", fmt.Errorf("invalid artifact kind %q (expected image, audio, video, document, code, svg, or html)", kind)
	}
}

func normalizeExt(ext, kind string) string {
	e := strings.ToLower(strings.TrimSpace(ext))
	if e != "" {
		if !strings.HasPrefix(e, ".") {
			e = "." + e
		}
		return e
	}
	return defaultExtForKind(kind)
}

func defaultExtForKind(kind string) string {
	switch kind {
	case KindDocument:
		return ".md"
	case KindCode:
		return ".txt"
	case KindSVG:
		return ".svg"
	case KindHTML:
		return ".html"
	case KindImage:
		return ".png"
	case KindAudio:
		return ".mp3"
	case KindVideo:
		return ".mp4"
	default:
		return ".bin"
	}
}

func defaultMimeForKind(kind, ext string) string {
	switch ext {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".svg":
		return "image/svg+xml"
	case ".html", ".htm":
		return "text/html; charset=utf-8"
	case ".md":
		return "text/markdown; charset=utf-8"
	case ".txt":
		return "text/plain; charset=utf-8"
	case ".json":
		return "application/json"
	case ".mp3":
		return "audio/mpeg"
	case ".wav":
		return "audio/wav"
	case ".ogg":
		return "audio/ogg"
	case ".mp4":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	}
	switch kind {
	case KindImage:
		return "application/octet-stream"
	case KindAudio:
		return "audio/mpeg"
	case KindVideo:
		return "video/mp4"
	case KindSVG:
		return "image/svg+xml"
	case KindHTML:
		return "text/html; charset=utf-8"
	default:
		return "text/plain; charset=utf-8"
	}
}

func splitLinesNormalized(text string) []string {
	if text == "" {
		return nil
	}
	norm := strings.ReplaceAll(text, "\r\n", "\n")
	norm = strings.TrimSuffix(norm, "\n")
	if norm == "" {
		return nil
	}
	return strings.Split(norm, "\n")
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
		return "artifact"
	}
	if len(out) > 48 {
		out = strings.Trim(out[:48], "-")
	}
	return out
}

func writeFileAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func ingestFile(src, dst string, move bool) error {
	if move {
		err := os.Rename(src, dst)
		if err == nil {
			return nil
		}
		// Cross-device rename fallback: copy then remove.
		var linkErr *os.LinkError
		if !errors.As(err, &linkErr) || !errors.Is(linkErr.Err, syscall.EXDEV) {
			return err
		}
		if err := copyFile(src, dst); err != nil {
			return err
		}
		return os.Remove(src)
	}
	return copyFile(src, dst)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}
