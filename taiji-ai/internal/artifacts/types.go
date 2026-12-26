package artifacts

import "time"

const (
	KindImage    = "image"
	KindAudio    = "audio"
	KindVideo    = "video"
	KindDocument = "document"
	KindCode     = "code"
	KindSVG      = "svg"
	KindHTML     = "html"

	manifestFileName    = "artifacts.json"
	manifestVersion     = 1
	defaultMaxReadLines = 250
)

// Artifact describes a single versioned artifact persisted in artifacts.json.
type Artifact struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	Title     string    `json:"title"`
	FilePath  string    `json:"file_path"`
	MimeType  string    `json:"mime_type"`
	Version   int       `json:"version"`
	ParentID  string    `json:"parent_id,omitempty"`
	ChatID    string    `json:"chat_id,omitempty"`
	Prompt    string    `json:"prompt,omitempty"`
	Model     string    `json:"model,omitempty"`
	SizeBytes int64     `json:"size_bytes"`
	CreatedAt time.Time `json:"created_at"`
}

// IsTextKind reports whether the artifact kind holds UTF-8 text content.
func IsTextKind(kind string) bool {
	switch kind {
	case KindDocument, KindCode, KindSVG, KindHTML:
		return true
	default:
		return false
	}
}

// IsBinaryMediaKind reports whether the artifact kind holds binary media bytes.
func IsBinaryMediaKind(kind string) bool {
	switch kind {
	case KindImage, KindAudio, KindVideo:
		return true
	default:
		return false
	}
}

// Manifest is persisted atomically as <artifactsDir>/artifacts.json.
type Manifest struct {
	Version   int        `json:"version"`
	Artifacts []Artifact `json:"artifacts"`
}

// CreateTextRequest specifies a text-based artifact to persist.
type CreateTextRequest struct {
	Kind     string
	Title    string
	Content  string
	Ext      string
	MimeType string
	ParentID string
	ChatID   string
	Prompt   string
	Model    string
}

// RegisterMediaRequest specifies a binary media file to ingest into artifacts storage.
type RegisterMediaRequest struct {
	Kind       string
	Title      string
	SourcePath string
	MimeType   string
	ParentID   string
	ChatID     string
	Prompt     string
	Model      string
	Move       bool
}

// ReadResult is returned by ReadText for both text slices and binary media metadata guards.
type ReadResult struct {
	Artifact   Artifact `json:"artifact"`
	AbsPath    string   `json:"abs_path"`
	IsBinary   bool     `json:"is_binary"`
	StartLine  int      `json:"start_line,omitempty"`
	EndLine    int      `json:"end_line,omitempty"`
	TotalLines int      `json:"total_lines,omitempty"`
	Content    string   `json:"content,omitempty"`
}
