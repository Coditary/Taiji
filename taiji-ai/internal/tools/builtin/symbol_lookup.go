package builtin

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// SymbolLookup provides a single compact schema (~90 tokens) for symbol definitions,
// references, file outlines, and package summaries. Uses Go AST for Go code and
// FileOutline / ripgrep for other languages.
type SymbolLookup struct{}

func (SymbolLookup) Name() string { return "symbol_lookup" }

func (SymbolLookup) Description() string {
	return "Jump to symbol definitions/refs/outline/pkg summary without blind grep loops."
}

func (SymbolLookup) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"action": map[string]any{
				"type":        "string",
				"description": "def | refs | outline | pkg",
			},
			"symbol": map[string]any{
				"type":        "string",
				"description": "Symbol name (for def/refs)",
			},
			"path": map[string]any{
				"type":        "string",
				"description": "File or directory path",
			},
		},
		"required": []string{"action"},
	}
}

func (SymbolLookup) Run(ctx context.Context, args map[string]any) (string, error) {
	action := strings.ToLower(strings.TrimSpace(stringArg(args, "action")))
	path := strings.TrimSpace(stringArg(args, "path"))
	symbol := strings.TrimSpace(stringArg(args, "symbol"))
	if path == "" {
		path = workspaceProjectRootCtx(ctx)
	}

	switch action {
	case "outline":
		if path == "" {
			return "", fmt.Errorf("path is required for outline")
		}
		return (FileOutline{}).Run(ctx, map[string]any{"path": path})
	case "pkg", "pkg_summary":
		return goPkgSummary(path)
	case "def", "definition":
		if symbol == "" {
			return "", fmt.Errorf("symbol is required for def")
		}
		if strings.HasSuffix(strings.ToLower(path), ".go") {
			return goFindDefinition(filepath.Dir(path), symbol)
		}
		if hasGoSourceInTree(path) {
			if out, err := goFindDefinition(path, symbol); err == nil && !strings.HasPrefix(out, "no definition found") {
				return out, nil
			}
		}
		return rgSymbolFallback(ctx, path, symbol, true)
	case "refs", "usages":
		if symbol == "" {
			return "", fmt.Errorf("symbol is required for refs")
		}
		if hasGoSourceInTree(path) {
			if out, err := goFindUsages(path, symbol); err == nil && !strings.HasPrefix(out, "no usages found") {
				return out, nil
			}
		}
		return rgSymbolFallback(ctx, path, symbol, false)
	default:
		return "", fmt.Errorf("unknown action %q (want def|refs|outline|pkg)", action)
	}
}

func hasGoSourceInTree(root string) bool {
	if strings.HasSuffix(strings.ToLower(root), ".go") {
		return true
	}
	if hasGoSourceInDir(root) {
		return true
	}
	// Quick check for go.mod at root
	if hasFile(filepath.Join(root, "go.mod")) {
		return true
	}
	return false
}

func rgSymbolFallback(ctx context.Context, root, symbol string, defOnly bool) (string, error) {
	if _, err := exec.LookPath("rg"); err != nil {
		return "no matches found for " + symbol, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	pattern := `\b` + symbol + `\b`
	if defOnly {
		pattern = `(func|type|class|def|fn|const|let|interface|struct)\s+` + symbol + `\b`
	}
	cmd := exec.CommandContext(ctx, "rg", "--line-number", "--no-heading", "--color=never", "-m", "5", "--", pattern, root)
	out, err := cmd.Output()
	if err != nil {
		return "no matches found for " + symbol, nil
	}
	trimmed := capDiagnosticLines(string(out), 25)
	if trimmed == "" {
		return "no matches found for " + symbol, nil
	}
	return trimmed, nil
}
