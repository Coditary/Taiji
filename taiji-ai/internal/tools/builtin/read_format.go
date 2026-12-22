package builtin

import (
	"context"
	"fmt"
	"strings"
)

const (
	readFileLargeThreshold  = 300
	readFileDefaultWindow   = 200
	defaultReadMaxLines     = 2000
	defaultReadMaxBytes     = 50 * 1024
)

// ReadWindowOptions configures read_file output pagination per ModelProfile.
type ReadWindowOptions struct {
	MaxLines        int
	MaxBytes        int
	WithLineNumbers bool
}

type readWindowCtxKey struct{}

// WithReadWindowOptions attaches profile-aware read_file window settings to ctx.
func WithReadWindowOptions(ctx context.Context, opts ReadWindowOptions) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, readWindowCtxKey{}, opts)
}

func readWindowOptionsFromContext(ctx context.Context) ReadWindowOptions {
	if ctx != nil {
		if opts, ok := ctx.Value(readWindowCtxKey{}).(ReadWindowOptions); ok {
			if opts.MaxLines <= 0 {
				opts.MaxLines = defaultReadMaxLines
			}
			if opts.MaxBytes <= 0 {
				opts.MaxBytes = defaultReadMaxBytes
			}
			return opts
		}
	}
	return ReadWindowOptions{
		MaxLines:        defaultReadMaxLines,
		MaxBytes:        defaultReadMaxBytes,
		WithLineNumbers: false,
	}
}

func formatFileContentRaw(content string, startLine, endLine int, opts ReadWindowOptions) (string, int, bool) {
	lines := splitContentLines(content)
	total := len(lines)
	if total == 0 {
		return "", 0, false
	}

	maxLines := opts.MaxLines
	if maxLines <= 0 {
		maxLines = defaultReadMaxLines
	}
	maxBytes := opts.MaxBytes
	if maxBytes <= 0 {
		maxBytes = defaultReadMaxBytes
	}

	start := 1
	end := total
	truncated := false
	truncatedByBytes := false

	if startLine > 0 {
		start = startLine
	}
	if endLine > 0 {
		end = endLine
	}
	if start < 1 {
		start = 1
	}
	if end > total {
		end = total
	}
	if endLine <= 0 && end-start+1 > maxLines {
		end = start + maxLines - 1
		truncated = end < total
	}
	if start > end {
		return "", total, truncated
	}
	if start > 1 || end < total {
		truncated = true
	}

	var b strings.Builder
	actualEnd := start - 1
	for i := start; i <= end; i++ {
		line := lines[i-1]
		if opts.WithLineNumbers {
			line = fmt.Sprintf("%4d | %s", i, line)
		}
		needed := len(line)
		if actualEnd >= start {
			needed++
		}
		if b.Len() > 0 && b.Len()+needed > maxBytes {
			truncated = true
			truncatedByBytes = true
			break
		}
		if actualEnd >= start {
			b.WriteByte('\n')
		}
		b.WriteString(line)
		actualEnd = i
	}

	out := b.String()
	if truncated {
		if actualEnd < total {
			limitNote := ""
			if truncatedByBytes {
				limitNote = fmt.Sprintf(" (%dKB limit)", maxBytes/1024)
			}
			out += fmt.Sprintf("\n\n[Showing lines %d-%d of %d%s. Use start_line=%d to continue.]", start, actualEnd, total, limitNote, actualEnd+1)
		} else {
			out += fmt.Sprintf("\n\n[Showing lines %d-%d of %d.]", start, actualEnd, total)
		}
	}
	return out, total, truncated
}

func formatFileContentWithLineNumbers(content string, startLine, endLine int) (string, int, bool) {
	lines := splitContentLines(content)
	total := len(lines)
	if total == 0 {
		return "", 0, false
	}

	start := 1
	end := total
	truncated := false

	if startLine > 0 {
		start = startLine
	}
	if endLine > 0 {
		end = endLine
	}
	if startLine <= 0 && endLine <= 0 && total > readFileLargeThreshold {
		end = readFileDefaultWindow
		truncated = end < total
	}
	if start < 1 {
		start = 1
	}
	if end > total {
		end = total
	}
	if start > end {
		return "", total, truncated
	}
	if start > 1 || end < total {
		truncated = true
	}

	var b strings.Builder
	for i := start; i <= end; i++ {
		fmt.Fprintf(&b, "%4d | %s\n", i, lines[i-1])
	}
	out := strings.TrimRight(b.String(), "\n")
	if truncated {
		out += fmt.Sprintf("\n\n[Showing lines %d-%d of %d. Use start_line/end_line to read more.]", start, end, total)
	}
	return out, total, truncated
}
