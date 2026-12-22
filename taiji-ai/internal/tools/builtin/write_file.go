package builtin

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/coditary/taiji/internal/diff"
	"github.com/coditary/taiji/internal/tools"
)

// UI shows the unified diff for new/updated files; keep a generous cap for whole-file writes.
const writeFileDiffMaxLines = 200

type WriteFile struct{}

func (WriteFile) Name() string { return "write_file" }

func (WriteFile) Description() string {
	return "Write UTF-8 text to a file, creating parent directories if needed."
}

func (WriteFile) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"path": map[string]any{
				"type":        "string",
				"description": "Absolute or relative file path",
			},
			"content": map[string]any{
				"type":        "string",
				"description": "File content",
			},
		},
		"required": []string{"path", "content"},
	}
}

func (WriteFile) Run(ctx context.Context, args map[string]any) (string, error) {
	res, err := WriteFile{}.RunWithMetadata(ctx, args)
	return res.Text, err
}

func (WriteFile) RunWithMetadata(ctx context.Context, args map[string]any) (tools.RunResult, error) {
	path, _ := args["path"].(string)
	content, _ := args["content"].(string)
	path = strings.TrimSpace(path)
	if path == "" {
		return tools.RunResult{}, fmt.Errorf("path is required")
	}
	base := filepath.Base(path)
	if strings.ContainsAny(base, "*?") {
		return tools.RunResult{}, fmt.Errorf("invalid file name %q: must not contain wildcards (* or ?)", base)
	}
	if err := CaptureWorkspaceBaseline(ctx, path); err != nil {
		return tools.RunResult{}, err
	}

	oldContent, isNew, readErr := readExistingFile(path)
	if readErr != nil {
		return tools.RunResult{}, readErr
	}
	if requireReadBeforeOverwrite(ctx) && !isNew && oldContent != "" && !HasWorkspaceReadOrModified(ctx, path) {
		NoteWorkspaceRead(ctx, path)
		return tools.RunResult{
			Text: formatUnreadOverwriteGuard(path, oldContent),
		}, nil
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil && filepath.Dir(path) != "." {
		return tools.RunResult{}, err
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return tools.RunResult{}, err
	}
	NoteWorkspaceModified(ctx, path)

	text := fmt.Sprintf("wrote %d bytes to %s", len(content), path)
	if !isNew && oldContent == content {
		text += " (no changes — file already has this exact content; move on to the next file that needs edits)"
	}
	data := map[string]any{
		"kind":   "file_write",
		"path":   path,
		"bytes":  len(content),
		"is_new": isNew,
	}
	if unified := diff.Unified(path, oldContent, content, writeFileDiffMaxLines); unified != "" {
		data["diff"] = unified
	}
	text = enrichResultWithPostEditDiagnosticsDiff(path, text, oldContent, content)
	return tools.RunResult{Text: text, Data: data}, nil
}

func readExistingFile(path string) (string, bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", true, nil
		}
		return "", false, err
	}
	return string(raw), false, nil
}

func formatUnreadOverwriteGuard(path, content string) string {
	const maxLines = 120
	const maxBytes = 4000
	lines := strings.Split(content, "\n")
	preview := content
	truncated := false
	if len(lines) > maxLines {
		preview = strings.Join(lines[:maxLines], "\n")
		truncated = true
	}
	if len(preview) > maxBytes {
		preview = preview[:maxBytes]
		truncated = true
	}
	msg := fmt.Sprintf("refused to overwrite %s: this existing file has not been read yet.\nCurrent content:\n%s", path, preview)
	if truncated {
		msg += "\n... (truncated; call read_file for the rest)"
	}
	msg += "\nUse edit_file for targeted changes, or call write_file again if a full rewrite is intentional."
	return msg
}
