package builtin

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/coditary/taiji/internal/sources"
	"github.com/coditary/taiji/internal/tools"
)

// EnableSourceTools registers the project source tools (source_add, source_list,
// source_search, source_read). The agent loop exposes source_list/search/read
// only when at least one active source exists, while source_add stays discoverable.
func EnableSourceTools(reg *tools.Registry, svc *sources.Service) {
	if reg == nil || svc == nil {
		return
	}
	reg.Register(SourceAdd{svc: svc})
	reg.Register(SourceList{svc: svc})
	reg.Register(SourceSearch{svc: svc})
	reg.Register(SourceRead{svc: svc})
}

// SourceAdd saves inline text or an existing file into Project or Global Sources.
type SourceAdd struct {
	svc *sources.Service
}

func (SourceAdd) Name() string { return "source_add" }

func (SourceAdd) Description() string {
	return "Save an existing file (file_path) or inline text/Markdown (title + content) into Project or Global Sources. Defaults to mode=idx (on-demand search). Standalone chats route cleanly to global scope."
}

func (SourceAdd) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"title": map[string]any{
				"type":        "string",
				"description": "Short display title for the source",
			},
			"content": map[string]any{
				"type":        "string",
				"description": "Inline Markdown/text content to store (use either content or file_path)",
			},
			"file_path": map[string]any{
				"type":        "string",
				"description": "Path to an existing local file to ingest (use either file_path or content)",
			},
			"mode": map[string]any{
				"type":        "string",
				"enum":        []string{sources.ModeIdx, sources.ModePin},
				"description": "Injection mode: idx (default, on-demand search) or pin (inject in prompt)",
			},
			"scope": map[string]any{
				"type":        "string",
				"enum":        []string{"project", "global"},
				"description": "Target scope (project or global; standalone chats route to global)",
			},
		},
	}
}

func (t SourceAdd) Run(ctx context.Context, args map[string]any) (string, error) {
	if t.svc == nil {
		return "", fmt.Errorf("sources service is not available")
	}
	title := stringArg(args, "title")
	filePath := stringArg(args, "file_path")
	content, hasContent := args["content"].(string)
	if filePath == "" && (!hasContent || strings.TrimSpace(content) == "") {
		return "", fmt.Errorf("either file_path or non-empty content is required")
	}

	mode := strings.ToLower(strings.TrimSpace(stringArg(args, "mode")))
	if mode == "" {
		mode = sources.ModeIdx
	}
	if mode != sources.ModeIdx && mode != sources.ModePin {
		return "", fmt.Errorf("invalid mode %q (expected idx or pin)", mode)
	}

	reqScope := strings.ToLower(strings.TrimSpace(stringArg(args, "scope")))
	target := t.svc
	effectiveScope := "project"
	if g := t.svc.GlobalService(); g != nil {
		if reqScope == "global" {
			target = g
			effectiveScope = "global"
		}
	} else {
		effectiveScope = "global"
	}

	ingestPath := filePath
	var cleanupPath string
	if ingestPath == "" {
		tmpFile, err := os.CreateTemp("", "taiji-source-*.md")
		if err != nil {
			return "", err
		}
		cleanupPath = tmpFile.Name()
		defer os.Remove(cleanupPath)
		if _, err := tmpFile.WriteString(content); err != nil {
			_ = tmpFile.Close()
			return "", err
		}
		if err := tmpFile.Close(); err != nil {
			return "", err
		}
		ingestPath = cleanupPath
		if title == "" {
			title = "note"
		}
	}

	src, err := target.AddSource(ctx, ingestPath, title, mode)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "source_id: %s\n", src.ID)
	fmt.Fprintf(&b, "title: %s\n", src.Title)
	fmt.Fprintf(&b, "scope: %s\n", effectiveScope)
	fmt.Fprintf(&b, "mode: %s\n", src.Mode)
	fmt.Fprintf(&b, "kind: %s\n", src.Kind)
	fmt.Fprintf(&b, "lines: %d\n", src.LineCount)
	fmt.Fprintf(&b, "tokens: ~%d", src.TokenEstimate)
	return b.String(), nil
}

// SourceList lists active project sources.
type SourceList struct {
	svc *sources.Service
}

func (SourceList) Name() string { return "source_list" }

func (SourceList) Description() string {
	return "List active project sources with id, title, mode (pin/idx), kind, status, line count, and token estimate."
}

func (SourceList) Parameters() map[string]any {
	return map[string]any{
		"type":       "object",
		"properties": map[string]any{},
	}
}

func (t SourceList) Run(_ context.Context, _ map[string]any) (string, error) {
	if t.svc == nil || !t.svc.HasActiveSources() {
		return "", fmt.Errorf("no active project sources available")
	}
	active := t.svc.ListActive()
	var b strings.Builder
	fmt.Fprintf(&b, "Active sources (%d):\n", len(active))
	for _, s := range active {
		fmt.Fprintf(&b, "- %s | %s | mode=%s | kind=%s | status=%s | lines=%d | ~%d tok\n",
			s.ID, s.Title, s.Mode, s.Kind, s.Status, s.LineCount, s.TokenEstimate)
	}
	return strings.TrimSpace(b.String()), nil
}

// SourceSearch performs hybrid BM25 + RAG search across active project sources.
type SourceSearch struct {
	svc *sources.Service
}

func (SourceSearch) Name() string { return "source_search" }

func (SourceSearch) Description() string {
	return "Search active project sources using hybrid BM25 + vector search. Returns short snippets with source_id and line ranges."
}

func (SourceSearch) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"query":     map[string]any{"type": "string", "description": "Search query"},
			"source_id": map[string]any{"type": "string", "description": "Optional source id to restrict search"},
			"top_k":     map[string]any{"type": "integer", "description": "Maximum number of snippets to return (default 5)"},
		},
		"required": []string{"query"},
	}
}

func (t SourceSearch) Run(ctx context.Context, args map[string]any) (string, error) {
	if t.svc == nil || !t.svc.HasActiveSources() {
		return "", fmt.Errorf("no active project sources available")
	}
	query := stringArg(args, "query")
	sourceID := stringArg(args, "source_id")
	topK := intArg(args, "top_k")
	if topK <= 0 {
		topK = 5
	}
	hits, err := t.svc.Search(ctx, query, sourceID, topK)
	if err != nil {
		return "", err
	}
	if len(hits) == 0 {
		return "no matching source snippets found", nil
	}
	var b strings.Builder
	for i, h := range hits {
		if i > 0 {
			b.WriteString("\n\n")
		}
		fmt.Fprintf(&b, "[%d] %s (%s) L%d-L%d score=%.2f via=%s\n%s",
			i+1, h.SourceID, h.Title, h.StartLine, h.EndLine, h.Score, h.Via, h.Snippet)
	}
	return b.String(), nil
}

// SourceRead reads a paginated line range from an active project source.
type SourceRead struct {
	svc *sources.Service
}

func (SourceRead) Name() string { return "source_read" }

func (SourceRead) Description() string {
	return "Read a paginated slice of lines (1-based, capped at 250 lines per call) from an active project source."
}

func (SourceRead) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"source_id":  map[string]any{"type": "string", "description": "Source id from source_list or catalog"},
			"start_line": map[string]any{"type": "integer", "description": "1-based start line (default 1)"},
			"end_line":   map[string]any{"type": "integer", "description": "1-based inclusive end line (max 250 lines per call)"},
		},
		"required": []string{"source_id"},
	}
}

func (t SourceRead) Run(_ context.Context, args map[string]any) (string, error) {
	if t.svc == nil || !t.svc.HasActiveSources() {
		return "", fmt.Errorf("no active project sources available")
	}
	res, err := t.svc.ReadSource(stringArg(args, "source_id"), intArg(args, "start_line"), intArg(args, "end_line"))
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Source: %s (%s) [lines %d-%d of %d]\n",
		res.SourceID, res.Title, res.StartLine, res.EndLine, res.TotalLines)
	if res.Content != "" {
		b.WriteString(res.Content)
	}
	if res.EndLine < res.TotalLines {
		fmt.Fprintf(&b, "\n[more lines available: call source_read(%q, %d, %d)]",
			res.SourceID, res.EndLine+1, res.EndLine+250)
	}
	return b.String(), nil
}
