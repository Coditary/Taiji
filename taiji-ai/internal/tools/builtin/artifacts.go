package builtin

import (
	"context"
	"fmt"
	"strings"

	"github.com/coditary/taiji/internal/artifacts"
	"github.com/coditary/taiji/internal/tools"
)

// EnableArtifactTools registers artifact_create, artifact_list, and artifact_read.
// The agent loop exposes artifact_list and artifact_read dynamically only when at
// least one artifact exists, while artifact_create remains discoverable via tool_search.
func EnableArtifactTools(reg *tools.Registry, svc *artifacts.Service) {
	if reg == nil || svc == nil {
		return
	}
	reg.Register(ArtifactCreate{svc: svc})
	reg.Register(ArtifactList{svc: svc})
	reg.Register(ArtifactRead{svc: svc})
}

// ArtifactCreate saves a structured text deliverable as a versioned artifact.
type ArtifactCreate struct {
	svc *artifacts.Service
}

func (ArtifactCreate) Name() string { return "artifact_create" }

func (ArtifactCreate) Description() string {
	return "Save a structured deliverable (document, report, note, code, svg, or html; Artifakt, Dokument, Bericht) as a versioned artifact in the current workspace. Pass parent_id to create the next version (v2, v3, ...)."
}

func (ArtifactCreate) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"kind": map[string]any{
				"type":        "string",
				"enum":        []string{artifacts.KindDocument, artifacts.KindCode, artifacts.KindSVG, artifacts.KindHTML},
				"description": "Artifact kind: document, code, svg, or html",
			},
			"title": map[string]any{
				"type":        "string",
				"description": "Short human-readable title",
			},
			"content": map[string]any{
				"type":        "string",
				"description": "Full text content to store",
			},
			"parent_id": map[string]any{
				"type":        "string",
				"description": "Optional existing artifact id to version from",
			},
		},
		"required": []string{"kind", "title", "content"},
	}
}

func (t ArtifactCreate) Run(ctx context.Context, args map[string]any) (string, error) {
	res, err := t.RunWithMetadata(ctx, args)
	return res.Text, err
}

func (t ArtifactCreate) RunWithMetadata(ctx context.Context, args map[string]any) (tools.RunResult, error) {
	if t.svc == nil {
		return tools.RunResult{}, fmt.Errorf("artifacts service is not available")
	}
	content, _ := args["content"].(string)
	art, err := t.svc.CreateTextArtifact(artifacts.CreateTextRequest{
		Kind:     stringArg(args, "kind"),
		Title:    stringArg(args, "title"),
		Content:  content,
		ParentID: stringArg(args, "parent_id"),
		ChatID:   ToolSessionIDFrom(ctx),
		Model:    ToolModelFrom(ctx),
	})
	if err != nil {
		return tools.RunResult{}, err
	}
	absPath, _ := t.svc.AbsPath(art)
	var b strings.Builder
	fmt.Fprintf(&b, "artifact_id: %s\n", art.ID)
	fmt.Fprintf(&b, "kind: %s\n", art.Kind)
	fmt.Fprintf(&b, "title: %s\n", art.Title)
	fmt.Fprintf(&b, "version: %d\n", art.Version)
	if art.ParentID != "" {
		fmt.Fprintf(&b, "parent_id: %s\n", art.ParentID)
	}
	fmt.Fprintf(&b, "size_bytes: %d\n", art.SizeBytes)
	if absPath != "" {
		fmt.Fprintf(&b, "path: %s", absPath)
	}
	return tools.RunResult{
		Text: strings.TrimSpace(b.String()),
		Data: map[string]any{
			"artifact_id": art.ID,
			"kind":        art.Kind,
			"version":     art.Version,
			"path":        absPath,
		},
	}, nil
}

// ArtifactList lists artifacts in the current workspace.
type ArtifactList struct {
	svc *artifacts.Service
}

func (ArtifactList) Name() string { return "artifact_list" }

func (ArtifactList) Description() string {
	return "List artifacts in the current workspace (id, title, kind, version, size, chat_id, created_at). Optionally filter by kind."
}

func (ArtifactList) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"kind": map[string]any{
				"type":        "string",
				"enum":        []string{artifacts.KindImage, artifacts.KindAudio, artifacts.KindVideo, artifacts.KindDocument, artifacts.KindCode, artifacts.KindSVG, artifacts.KindHTML},
				"description": "Optional kind filter",
			},
		},
	}
}

func (t ArtifactList) Run(_ context.Context, args map[string]any) (string, error) {
	if t.svc == nil || !t.svc.HasArtifacts() {
		return "", fmt.Errorf("no artifacts available")
	}
	kind := stringArg(args, "kind")
	items := t.svc.List(kind)
	if len(items) == 0 {
		return fmt.Sprintf("No artifacts found for kind=%q.", kind), nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Artifacts (%d):\n", len(items))
	for _, a := range items {
		chat := a.ChatID
		if chat == "" {
			chat = "-"
		}
		fmt.Fprintf(&b, "- %s | %s | kind=%s | v%d | %d B | chat=%s | %s\n",
			a.ID, a.Title, a.Kind, a.Version, a.SizeBytes, chat, a.CreatedAt.Format("2006-01-02T15:04:05Z"))
	}
	return strings.TrimSpace(b.String()), nil
}

// ArtifactRead reads a text artifact with line pagination or returns metadata for binary media.
type ArtifactRead struct {
	svc *artifacts.Service
}

func (ArtifactRead) Name() string { return "artifact_read" }

func (ArtifactRead) Description() string {
	return "Read a text artifact with 1-based line pagination (capped at 250 lines per call), or return metadata and file path for binary media artifacts."
}

func (ArtifactRead) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"id": map[string]any{
				"type":        "string",
				"description": "Artifact id from artifact_list or artifact_create",
			},
			"start_line": map[string]any{
				"type":        "integer",
				"description": "1-based start line (default 1)",
			},
			"end_line": map[string]any{
				"type":        "integer",
				"description": "1-based inclusive end line (max 250 lines per call)",
			},
		},
		"required": []string{"id"},
	}
}

func (t ArtifactRead) Run(_ context.Context, args map[string]any) (string, error) {
	if t.svc == nil || !t.svc.HasArtifacts() {
		return "", fmt.Errorf("no artifacts available")
	}
	res, err := t.svc.ReadText(stringArg(args, "id"), intArg(args, "start_line"), intArg(args, "end_line"))
	if err != nil {
		return "", err
	}
	a := res.Artifact
	if res.IsBinary {
		var b strings.Builder
		fmt.Fprintf(&b, "Artifact: %s (%s) [binary media]\n", a.ID, a.Title)
		fmt.Fprintf(&b, "kind: %s\n", a.Kind)
		fmt.Fprintf(&b, "mime_type: %s\n", a.MimeType)
		fmt.Fprintf(&b, "version: %d\n", a.Version)
		fmt.Fprintf(&b, "size_bytes: %d\n", a.SizeBytes)
		fmt.Fprintf(&b, "file_path: %s\n", a.FilePath)
		fmt.Fprintf(&b, "path: %s", res.AbsPath)
		if a.Prompt != "" {
			fmt.Fprintf(&b, "\nprompt: %s", a.Prompt)
		}
		if a.Model != "" {
			fmt.Fprintf(&b, "\nmodel: %s", a.Model)
		}
		return b.String(), nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Artifact: %s (%s) v%d [lines %d-%d of %d]\n",
		a.ID, a.Title, a.Version, res.StartLine, res.EndLine, res.TotalLines)
	if res.Content != "" {
		b.WriteString(res.Content)
	}
	if res.EndLine < res.TotalLines {
		fmt.Fprintf(&b, "\n[more lines available: call artifact_read(%q, %d, %d)]",
			a.ID, res.EndLine+1, res.EndLine+250)
	}
	return b.String(), nil
}
