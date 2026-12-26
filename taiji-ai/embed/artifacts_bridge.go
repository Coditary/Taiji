package main

/*
#include <stdlib.h>
#include <stdint.h>
*/
import "C"

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/coditary/taiji/internal/artifacts"
	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/sources"
)

type artifactBridgeItem struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	Title     string    `json:"title"`
	FilePath  string    `json:"file_path"`
	AbsPath   string    `json:"abs_path"`
	MimeType  string    `json:"mime_type"`
	Version   int       `json:"version"`
	ParentID  string    `json:"parent_id,omitempty"`
	ChatID    string    `json:"chat_id,omitempty"`
	Prompt    string    `json:"prompt,omitempty"`
	Model     string    `json:"model,omitempty"`
	SizeBytes int64     `json:"size_bytes"`
	CreatedAt time.Time `json:"created_at"`
}

type artifactsListPayload struct {
	Dir       string               `json:"dir"`
	Artifacts []artifactBridgeItem `json:"artifacts"`
}

type artifactPreviewPayload struct {
	Title      string `json:"title"`
	AbsPath    string `json:"abs_path"`
	Meta       string `json:"meta"`
	LineCount  int    `json:"line_count"`
	Truncated  bool   `json:"truncated"`
	ReadOnly   bool   `json:"read_only"`
	Extracted  bool   `json:"extracted"`
	IsBinary   bool   `json:"is_binary"`
	CanPromote bool   `json:"can_promote"`
	PromoteID  string `json:"promote_id,omitempty"`
	Content    string `json:"content"`
}

func resolveHandleArtifacts(h *runtimeHandle) *artifacts.Service {
	if h == nil {
		return nil
	}
	if h.rt != nil && h.rt.Artifacts != nil {
		return h.rt.Artifacts
	}
	if h.cfg == nil {
		return nil
	}
	dir := taijicfg.ProjectArtifactsDir(h.cfg.Root)
	if dir == "" {
		return nil
	}
	svc := artifacts.NewService(dir)
	if h.rt != nil {
		h.rt.Artifacts = svc
	}
	return svc
}

func buildArtifactsListPayload(h *runtimeHandle) (artifactsListPayload, error) {
	if h == nil {
		return artifactsListPayload{}, fmt.Errorf("runtime handle is nil")
	}
	svc := resolveHandleArtifacts(h)
	out := artifactsListPayload{
		Artifacts: []artifactBridgeItem{},
	}
	if svc == nil {
		return out, nil
	}
	out.Dir = svc.Dir()
	items := svc.List("")
	for _, a := range items {
		abs, _ := svc.AbsPath(a)
		out.Artifacts = append(out.Artifacts, artifactBridgeItem{
			ID:        a.ID,
			Kind:      a.Kind,
			Title:     a.Title,
			FilePath:  a.FilePath,
			AbsPath:   abs,
			MimeType:  a.MimeType,
			Version:   a.Version,
			ParentID:  a.ParentID,
			ChatID:    a.ChatID,
			Prompt:    a.Prompt,
			Model:     a.Model,
			SizeBytes: a.SizeBytes,
			CreatedAt: a.CreatedAt,
		})
	}
	return out, nil
}

func buildArtifactPreviewPayload(h *runtimeHandle, id string) (artifactPreviewPayload, error) {
	if h == nil {
		return artifactPreviewPayload{}, fmt.Errorf("runtime handle is nil")
	}
	svc := resolveHandleArtifacts(h)
	if svc == nil {
		return artifactPreviewPayload{}, fmt.Errorf("artifacts service is not available")
	}
	art, ok := svc.Get(id)
	if !ok {
		return artifactPreviewPayload{}, fmt.Errorf("artifact %q not found", id)
	}
	absPath, err := svc.AbsPath(art)
	if err != nil {
		return artifactPreviewPayload{}, err
	}
	if !artifacts.IsTextKind(art.Kind) {
		var b strings.Builder
		fmt.Fprintf(&b, "Binary media artifact (%s)\n", art.Kind)
		fmt.Fprintf(&b, "MIME: %s\n", art.MimeType)
		fmt.Fprintf(&b, "Size: %d bytes\n", art.SizeBytes)
		fmt.Fprintf(&b, "Path: %s\n", absPath)
		if art.ChatID != "" {
			fmt.Fprintf(&b, "Chat: %s\n", art.ChatID)
		}
		if art.Model != "" {
			fmt.Fprintf(&b, "Model: %s\n", art.Model)
		}
		if art.Prompt != "" {
			fmt.Fprintf(&b, "Prompt: %s\n", art.Prompt)
		}
		content := strings.TrimSpace(b.String())
		return artifactPreviewPayload{
			Title:      art.Title,
			AbsPath:    absPath,
			Meta:       fmt.Sprintf("%s · v%d · %d B", art.Kind, art.Version, art.SizeBytes),
			LineCount:  countPreviewLines(content),
			Truncated:  false,
			ReadOnly:   true,
			IsBinary:   true,
			CanPromote: false,
			Content:    content,
		}, nil
	}

	raw, err := os.ReadFile(absPath)
	if err != nil {
		return artifactPreviewPayload{}, err
	}
	text := string(raw)
	truncated := false
	if len(text) > maxPreviewChars {
		text = text[:maxPreviewChars] + "\n... [truncated]"
		truncated = true
	}
	lines := countPreviewLines(text)
	return artifactPreviewPayload{
		Title:      art.Title,
		AbsPath:    absPath,
		Meta:       fmt.Sprintf("%s · v%d · %d lines", art.Kind, art.Version, lines),
		LineCount:  lines,
		Truncated:  truncated,
		ReadOnly:   false,
		IsBinary:   false,
		CanPromote: true,
		PromoteID:  art.ID,
		Content:    text,
	}, nil
}

func promoteArtifactToSource(ctx context.Context, h *runtimeHandle, id, mode string) (sources.Source, error) {
	if h == nil {
		return sources.Source{}, fmt.Errorf("runtime handle is nil")
	}
	artSvc := resolveHandleArtifacts(h)
	if artSvc == nil {
		return sources.Source{}, fmt.Errorf("artifacts service is not available")
	}
	var srcSvc *sources.Service
	if h.cfg != nil && taijicfg.IsProjectNotebookDir(h.cfg.Root) {
		var err error
		srcSvc, _, err = resolveHandleSources(h)
		if err != nil {
			return sources.Source{}, err
		}
	} else {
		srcSvc = resolveGlobalSourcesService(h)
	}
	if srcSvc == nil {
		return sources.Source{}, fmt.Errorf("sources service is not available")
	}
	return artSvc.PromoteToSource(ctx, id, srcSvc, mode)
}

func removeArtifactByID(h *runtimeHandle, id string) error {
	if h == nil {
		return fmt.Errorf("runtime handle is nil")
	}
	artSvc := resolveHandleArtifacts(h)
	if artSvc == nil {
		return fmt.Errorf("artifacts service is not available")
	}
	return artSvc.Remove(id)
}

//export taiji_artifacts_list
func taiji_artifacts_list(handle C.uint64_t) *C.char {
	h := lookupHandle(handle)
	if h == nil {
		return C.CString(`{"dir":"","artifacts":[]}`)
	}
	payload, err := buildArtifactsListPayload(h)
	if err != nil {
		return C.CString(`{"dir":"","artifacts":[]}`)
	}
	return marshalToCString(payload, nil)
}

//export taiji_artifact_read_preview
func taiji_artifact_read_preview(handle C.uint64_t, id *C.char, errorOut **C.char) *C.char {
	h := lookupHandle(handle)
	if h == nil {
		setCError(errorOut, fmt.Errorf("invalid taiji handle"))
		return nil
	}
	payload, err := buildArtifactPreviewPayload(h, C.GoString(id))
	if err != nil {
		setCError(errorOut, err)
		return nil
	}
	return marshalToCString(payload, errorOut)
}

//export taiji_artifact_promote_to_source
func taiji_artifact_promote_to_source(handle C.uint64_t, id *C.char, mode *C.char, errorOut **C.char) *C.char {
	h := lookupHandle(handle)
	if h == nil {
		setCError(errorOut, fmt.Errorf("invalid taiji handle"))
		return nil
	}
	src, err := promoteArtifactToSource(context.Background(), h, C.GoString(id), C.GoString(mode))
	if err != nil {
		setCError(errorOut, err)
		return nil
	}
	return marshalToCString(src, errorOut)
}

//export taiji_artifact_remove
func taiji_artifact_remove(handle C.uint64_t, id *C.char, errorOut **C.char) C.int {
	h := lookupHandle(handle)
	if h == nil {
		setCError(errorOut, fmt.Errorf("invalid taiji handle"))
		return 1
	}
	if err := removeArtifactByID(h, C.GoString(id)); err != nil {
		setCError(errorOut, err)
		return 1
	}
	return 0
}
