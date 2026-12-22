package builtin

import (
	"context"
	"fmt"
	"strings"
)

type ReadFile struct{}

func (ReadFile) Name() string { return "read_file" }

// SkipOutputCap lets read_file manage its own 200-line/windowed pagination
// and allows the agent to inspect spilled tool-output files without re-capping.
func (ReadFile) SkipOutputCap() bool { return true }

func (ReadFile) Description() string {
	return "Read a UTF-8 text file from disk. Output is truncated to 2000 lines or 50KB (200 lines on compact local profiles). Use start_line/end_line for large files."
}

func (ReadFile) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"path": map[string]any{
				"type":        "string",
				"description": "Absolute or relative file path",
			},
			"start_line": map[string]any{
				"type":        "integer",
				"description": "First line to read (1-based, inclusive)",
			},
			"end_line": map[string]any{
				"type":        "integer",
				"description": "Last line to read (1-based, inclusive)",
			},
		},
		"required": []string{"path"},
	}
}

func (ReadFile) Run(ctx context.Context, args map[string]any) (string, error) {
	path, _ := args["path"].(string)
	path = strings.TrimSpace(path)
	if path == "" {
		return "", fmt.Errorf("path is required")
	}
	data, err := readFileBytes(path)
	if err != nil {
		return "", err
	}
	NoteWorkspaceRead(ctx, path)
	start := intArg(args, "start_line")
	end := intArg(args, "end_line")
	opts := readWindowOptionsFromContext(ctx)
	out, _, _ := formatFileContentRaw(string(data), start, end, opts)
	return out, nil
}
