package tools

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	// DefaultOutputHeadLines is the number of leading lines kept when capping massive tool output.
	DefaultOutputHeadLines = 50
	// DefaultOutputTailLines is the number of trailing lines kept when capping massive tool output.
	DefaultOutputTailLines = 50
	// DefaultOutputMaxBytes is the maximum byte budget for a single tool observation before spilling to disk.
	DefaultOutputMaxBytes = 24 * 1024
)

// OutputHygieneOptions configures ANSI stripping and massive-output capping.
type OutputHygieneOptions struct {
	HeadLines   int
	TailLines   int
	MaxBytes    int
	OverflowDir string
	SkipCap     bool
	TailOnly    bool
}

// OutputCapOptOut may be implemented by tools that manage their own pagination (e.g., read_file).
type OutputCapOptOut interface {
	SkipOutputCap() bool
}

// TailOutputTool may be implemented by command-running tools (shell, verify, run_tests)
// whose actionable errors live at the end of stdout/stderr.
type TailOutputTool interface {
	UseTailTruncation() bool
}

var (
	ansiCSIRegex = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)
	ansiOSCRegex = regexp.MustCompile(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)
	ansiTwoRegex = regexp.MustCompile(`\x1b[@-Z\\-_]`)
)

// StripANSI removes terminal color/cursor escape codes and collapses CR progress overwrites.
func StripANSI(s string) string {
	if s == "" {
		return ""
	}
	cleaned := ansiOSCRegex.ReplaceAllString(s, "")
	cleaned = ansiCSIRegex.ReplaceAllString(cleaned, "")
	cleaned = ansiTwoRegex.ReplaceAllString(cleaned, "")
	cleaned = strings.ReplaceAll(cleaned, "\r\n", "\n")
	if strings.Contains(cleaned, "\r") {
		lines := strings.Split(cleaned, "\n")
		for i, line := range lines {
			if idx := strings.LastIndex(line, "\r"); idx >= 0 {
				lines[i] = line[idx+1:]
			}
		}
		cleaned = strings.Join(lines, "\n")
	}
	return cleaned
}

// SanitizeToolOutput strips ANSI codes and caps massive outputs to head+tail lines,
// saving the full cleaned output to a temp file when truncated.
func SanitizeToolOutput(text string, opts OutputHygieneOptions) (string, string) {
	cleaned := StripANSI(text)
	if opts.SkipCap {
		return cleaned, ""
	}
	head := opts.HeadLines
	if head <= 0 {
		head = DefaultOutputHeadLines
	}
	tail := opts.TailLines
	if tail <= 0 {
		tail = DefaultOutputTailLines
	}
	maxBytes := opts.MaxBytes
	if maxBytes <= 0 {
		maxBytes = DefaultOutputMaxBytes
	}

	lines := strings.Split(cleaned, "\n")
	if opts.TailOnly {
		return sanitizeTailOnly(cleaned, lines, tail, maxBytes, opts.OverflowDir)
	}

	needsLineCap := len(lines) > head+tail
	needsByteCap := len(cleaned) > maxBytes
	if !needsLineCap && !needsByteCap {
		return cleaned, ""
	}

	overflowPath := writeOverflowFile(cleaned, opts.OverflowDir)

	if needsLineCap {
		omitted := len(lines) - (head + tail)
		headText := strings.Join(lines[:head], "\n")
		tailText := strings.Join(lines[len(lines)-tail:], "\n")
		notice := formatOverflowNotice(omitted, overflowPath)
		capped := headText + "\n" + notice + "\n" + tailText
		if len(capped) > maxBytes {
			capped = capByBytes(capped, maxBytes, overflowPath)
		}
		return capped, overflowPath
	}

	return capByBytes(cleaned, maxBytes, overflowPath), overflowPath
}

func sanitizeTailOnly(cleaned string, lines []string, tail, maxBytes int, overflowDir string) (string, string) {
	if tail <= 0 {
		tail = DefaultOutputTailLines
	}
	if maxBytes <= 0 {
		maxBytes = DefaultOutputMaxBytes
	}
	needsLineCap := len(lines) > tail
	needsByteCap := len(cleaned) > maxBytes
	if !needsLineCap && !needsByteCap {
		return cleaned, ""
	}
	overflowPath := writeOverflowFile(cleaned, overflowDir)
	omitted := 0
	kept := lines
	if needsLineCap {
		omitted = len(lines) - tail
		kept = lines[omitted:]
	}
	body := strings.Join(kept, "\n")
	if len(body) > maxBytes {
		// Trim from the front so bottom errors stay intact.
		start := len(body) - maxBytes
		if nl := strings.IndexByte(body[start:], '\n'); nl >= 0 && start+nl+1 < len(body) {
			start += nl + 1
		}
		body = body[start:]
	}
	notice := formatOverflowNotice(omitted, overflowPath)
	if omitted == 0 {
		notice = formatOverflowNotice(0, overflowPath)
		if overflowPath != "" {
			notice = fmt.Sprintf("[... earlier output truncated to stay within %dB budget; full output saved to %s — use read_file to inspect ...]", maxBytes, overflowPath)
		} else {
			notice = fmt.Sprintf("[... earlier output truncated to stay within %dB budget ...]", maxBytes)
		}
	}
	return notice + "\n" + body, overflowPath
}

func formatOverflowNotice(omittedLines int, overflowPath string) string {
	if overflowPath != "" {
		return fmt.Sprintf("[... %d lines omitted; full output saved to %s — use read_file with start_line/end_line to inspect ...]", omittedLines, overflowPath)
	}
	return fmt.Sprintf("[... %d lines omitted ...]", omittedLines)
}

func capByBytes(text string, maxBytes int, overflowPath string) string {
	if len(text) <= maxBytes {
		return text
	}
	notice := "\n[... output truncated to stay within context budget"
	if overflowPath != "" {
		notice += "; full output saved to " + overflowPath + " — use read_file to inspect"
	}
	notice += " ...]\n"
	avail := maxBytes - len(notice)
	if avail < 256 {
		avail = 256
	}
	half := avail / 2
	if half*2 >= len(text) {
		return text
	}
	return text[:half] + notice + text[len(text)-half:]
}

func writeOverflowFile(content, dir string) string {
	if strings.TrimSpace(dir) == "" {
		dir = filepath.Join(os.TempDir(), "taiji-tool-outputs")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ""
	}
	sum := sha256.Sum256([]byte(content))
	name := "out-" + hex.EncodeToString(sum[:8]) + ".txt"
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return ""
	}
	return path
}
