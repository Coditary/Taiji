package sources

import (
	"context"
	"time"
)

const (
	ModePin = "pin"
	ModeIdx = "idx"
	ModeOff = "off"

	StatusReady = "ready"
	StatusError = "error"

	manifestFileName    = "sources.json"
	manifestVersion     = 1
	extractedSubdir     = ".extracted"
	chunksSubdir        = ".chunks"
	defaultMaxPinned    = 12000
	defaultMaxReadLines = 250
	defaultChunkChars   = 1200
	defaultChunkOverlap = 200
)

// Source describes a single project source stored in sources.json.
type Source struct {
	ID            string    `json:"id"`
	Title         string    `json:"title"`
	FilePath      string    `json:"file_path"`
	OriginPath    string    `json:"origin_path,omitempty"`
	MimeType      string    `json:"mime_type"`
	Kind          string    `json:"kind"`
	Mode          string    `json:"mode"`
	TokenEstimate int       `json:"token_estimate"`
	LineCount     int       `json:"line_count"`
	Status        string    `json:"status"`
	ErrorMsg      string    `json:"error_msg,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// IsActive reports whether the source is visible to prompts and tools.
func (s Source) IsActive() bool {
	return s.Mode != ModeOff && s.Status == StatusReady
}

// Manifest is persisted as <sourcesDir>/sources.json.
type Manifest struct {
	Version int      `json:"version"`
	Sources []Source `json:"sources"`
}

// SearchHit is one ranked snippet returned by source_search.
type SearchHit struct {
	SourceID  string  `json:"source_id"`
	Title     string  `json:"title"`
	StartLine int     `json:"start_line"`
	EndLine   int     `json:"end_line"`
	Snippet   string  `json:"snippet"`
	Score     float64 `json:"score"`
	Via       string  `json:"via"`
}

// ReadResult is a paginated slice of a source returned by source_read.
type ReadResult struct {
	SourceID   string `json:"source_id"`
	Title      string `json:"title"`
	StartLine  int    `json:"start_line"`
	EndLine    int    `json:"end_line"`
	TotalLines int    `json:"total_lines"`
	Content    string `json:"content"`
}

// PDFExtractor extracts plain text from a PDF file path.
type PDFExtractor func(ctx context.Context, absPath string) (string, error)

// Options configures a sources Service.
type Options struct {
	MaxPinnedChars int
	MaxReadLines   int
	ChunkChars     int
	ChunkOverlap   int
	PDFExtractor   PDFExtractor
}
