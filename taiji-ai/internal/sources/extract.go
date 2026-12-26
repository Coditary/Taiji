package sources

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// DefaultPDFExtractor runs Poppler's pdftotext CLI to extract UTF-8 text from a PDF.
func DefaultPDFExtractor(ctx context.Context, absPath string) (string, error) {
	bin, err := exec.LookPath("pdftotext")
	if err != nil {
		return "", errors.New("pdftotext not found (install poppler-utils to index PDFs)")
	}
	cmd := exec.CommandContext(ctx, bin, "-layout", "-enc", "UTF-8", absPath, "-")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		if strings.Contains(strings.ToLower(msg), "password") || strings.Contains(strings.ToLower(msg), "encrypted") {
			return "", fmt.Errorf("pdf is encrypted: %s", msg)
		}
		return "", fmt.Errorf("pdftotext failed: %s", msg)
	}
	return stdout.String(), nil
}

func detectKindAndMime(path string) (kind, mime string) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".markdown":
		return "md", "text/markdown"
	case ".txt", ".log", ".rst":
		return "txt", "text/plain"
	case ".pdf":
		return "pdf", "application/pdf"
	case ".json", ".jsonl":
		return "json", "application/json"
	case ".csv", ".tsv":
		return "csv", "text/csv"
	case ".go", ".py", ".js", ".ts", ".tsx", ".jsx", ".rs", ".c", ".cpp", ".h", ".hpp",
		".java", ".kt", ".swift", ".rb", ".php", ".sh", ".sql", ".yaml", ".yml", ".toml", ".xml", ".html", ".css":
		return "code", "text/plain"
	default:
		return "txt", "text/plain"
	}
}

func estimateTokens(text string) int {
	n := len(text)
	if n == 0 {
		return 0
	}
	return (n + 3) / 4
}

func splitLinesNormalized(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	if text == "" {
		return nil
	}
	lines := strings.Split(text, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

type textChunk struct {
	index     int
	startLine int
	endLine   int
	text      string
}

// buildLineChunks splits text into overlapping chunks preserving 1-based line ranges.
func buildLineChunks(text string, chunkChars, overlapChars int) []textChunk {
	if chunkChars <= 0 {
		chunkChars = defaultChunkChars
	}
	if overlapChars < 0 || overlapChars >= chunkChars {
		overlapChars = defaultChunkOverlap
		if overlapChars >= chunkChars {
			overlapChars = 0
		}
	}
	lines := splitLinesNormalized(text)
	if len(lines) == 0 {
		return nil
	}
	var chunks []textChunk
	start := 0
	for start < len(lines) {
		size := 0
		end := start
		for end < len(lines) {
			lineLen := len(lines[end]) + 1
			if end > start && size+lineLen > chunkChars {
				break
			}
			size += lineLen
			end++
		}
		chunkText := strings.Join(lines[start:end], "\n")
		chunks = append(chunks, textChunk{
			index:     len(chunks),
			startLine: start + 1,
			endLine:   end,
			text:      chunkText,
		})
		if end >= len(lines) {
			break
		}
		// Step backward to create line overlap with the previous chunk.
		nextStart := end
		if overlapChars > 0 {
			back := 0
			for nextStart > start+1 && back < overlapChars {
				nextStart--
				back += len(lines[nextStart]) + 1
			}
		}
		if nextStart <= start {
			nextStart = end
		}
		start = nextStart
	}
	return chunks
}
