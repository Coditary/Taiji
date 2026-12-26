package builtin

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/coditary/taiji/internal/artifacts"
	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/tools"
	wujidriver "github.com/coditary/wuji-core/pkg/driver"
)

const generateImageTimeout = 15 * time.Minute

// EnableImageGeneration registers generate_image when Wuji is configured.
func EnableImageGeneration(reg *tools.Registry, cfg *taijicfg.Config) {
	EnableImageGenerationWithArtifacts(reg, cfg, nil)
}

// EnableImageGenerationWithArtifacts registers generate_image with optional artifact auto-capture.
func EnableImageGenerationWithArtifacts(reg *tools.Registry, cfg *taijicfg.Config, artifactsSvc *artifacts.Service) {
	if reg == nil || cfg == nil {
		return
	}
	tool := NewGenerateImage(cfg)
	tool.artifacts = artifactsSvc
	reg.Register(tool)
}

// GenerateImage creates images via Wuji core.
type GenerateImage struct {
	endpoint   string
	wujiRoot   string
	client     *provider.WujiCoreClient
	artifacts  *artifacts.Service
	generateFn func(ctx context.Context, req wujidriver.ImageRequest) (*provider.WujiImageResponse, error)
}

// NewGenerateImage builds a Wuji-backed image generation tool.
func NewGenerateImage(cfg *taijicfg.Config) GenerateImage {
	return GenerateImage{
		endpoint: provider.ResolveTaijiWujiEndpoint(cfg.Root, cfg.Wuji.Endpoint, cfg.Wuji.WujiRoot),
		wujiRoot: provider.ResolveWujiRoot(cfg),
	}
}

func (GenerateImage) Name() string { return "generate_image" }

func (GenerateImage) Description() string {
	return "Generate an image from a text prompt using Wuji (local diffusion). Returns the saved file path; show it in chat with markdown ![alt](absolute-path)."
}

func (GenerateImage) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"prompt": map[string]any{
				"type":        "string",
				"description": "What to generate",
			},
			"negative_prompt": map[string]any{
				"type":        "string",
				"description": "What to avoid in the image (optional)",
			},
			"width": map[string]any{
				"type":        "integer",
				"description": "Image width in pixels (optional, backend default if omitted)",
			},
			"height": map[string]any{
				"type":        "integer",
				"description": "Image height in pixels (optional)",
			},
			"steps": map[string]any{
				"type":        "integer",
				"description": "Diffusion steps (optional)",
			},
			"model": map[string]any{
				"type":        "string",
				"description": "Model or checkpoint name (optional)",
			},
		},
		"required": []string{"prompt"},
	}
}

func (t GenerateImage) Run(ctx context.Context, args map[string]any) (string, error) {
	res, err := t.RunWithMetadata(ctx, args)
	return res.Text, err
}

func (t GenerateImage) RunWithMetadata(ctx context.Context, args map[string]any) (tools.RunResult, error) {
	prompt, _ := args["prompt"].(string)
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return tools.RunResult{}, fmt.Errorf("prompt is required")
	}

	req := wujidriver.ImageRequest{
		Task:           wujidriver.ImageTaskGenerate,
		Prompt:         prompt,
		NegativePrompt: stringArg(args, "negative_prompt"),
		Model:          stringArg(args, "model"),
		Width:          intArg(args, "width"),
		Height:         intArg(args, "height"),
		Steps:          intArg(args, "steps"),
	}

	runCtx, cancel := context.WithTimeout(ctx, generateImageTimeout)
	defer cancel()

	var resp *provider.WujiImageResponse
	var err error
	if t.generateFn != nil {
		resp, err = t.generateFn(runCtx, req)
	} else {
		client, cerr := t.clientFor(runCtx)
		if cerr != nil {
			return tools.RunResult{}, cerr
		}
		resp, err = client.GenerateImage(runCtx, "", req)
	}
	if err != nil {
		return tools.RunResult{}, err
	}

	rawPaths := imagePaths(resp)
	finalPaths := make([]string, 0, len(rawPaths))
	var artifactIDs []string
	var warnings []string
	modelName := strings.TrimSpace(req.Model)
	if modelName == "" {
		modelName = strings.TrimSpace(ToolModelFrom(ctx))
	}
	chatID := strings.TrimSpace(ToolSessionIDFrom(ctx))

	for _, p := range rawPaths {
		absOrig := p
		if resolved, aerr := filepath.Abs(p); aerr == nil {
			absOrig = resolved
		}
		if t.artifacts == nil {
			finalPaths = append(finalPaths, absOrig)
			continue
		}
		art, rerr := t.artifacts.RegisterMediaArtifact(artifacts.RegisterMediaRequest{
			Kind:       artifacts.KindImage,
			Title:      prompt,
			SourcePath: p,
			Prompt:     prompt,
			Model:      modelName,
			ChatID:     chatID,
		})
		if rerr != nil {
			warnings = append(warnings, fmt.Sprintf("artifact capture failed for %s: %v", filepath.Base(p), rerr))
			finalPaths = append(finalPaths, absOrig)
			continue
		}
		managedAbs, perr := t.artifacts.AbsPath(art)
		if perr != nil {
			warnings = append(warnings, fmt.Sprintf("artifact path failed for %s: %v", art.ID, perr))
			finalPaths = append(finalPaths, absOrig)
			continue
		}
		artifactIDs = append(artifactIDs, art.ID)
		finalPaths = append(finalPaths, managedAbs)
	}

	capturedResp := &provider.WujiImageResponse{
		Paths:  finalPaths,
		Format: resp.Format,
	}
	text := formatGenerateImageResult(prompt, capturedResp)
	if len(artifactIDs) > 0 {
		for i, id := range artifactIDs {
			if i == 0 {
				text += fmt.Sprintf("\nartifact_id: %s", id)
			} else {
				text += fmt.Sprintf("\nartifact_id[%d]: %s", i, id)
			}
		}
	}
	data := map[string]any{
		"paths":  finalPaths,
		"format": resp.Format,
	}
	if len(artifactIDs) > 0 {
		data["artifact_id"] = artifactIDs[0]
		data["artifact_ids"] = artifactIDs
	}
	if len(warnings) > 0 {
		joined := strings.Join(warnings, "; ")
		text += "\nwarning: " + joined
		data["warning"] = joined
	}
	return tools.RunResult{
		Text: text,
		Data: data,
	}, nil
}

func (t *GenerateImage) clientFor(ctx context.Context) (*provider.WujiCoreClient, error) {
	if t.client != nil {
		return t.client, nil
	}
	client, err := provider.DialWujiCore(ctx, t.endpoint, t.wujiRoot)
	if err != nil {
		return nil, err
	}
	t.client = client
	return t.client, nil
}

func imagePaths(resp *provider.WujiImageResponse) []string {
	if resp == nil {
		return nil
	}
	if len(resp.Paths) > 0 {
		return resp.Paths
	}
	if strings.TrimSpace(resp.Path) != "" {
		return []string{resp.Path}
	}
	return nil
}

func formatGenerateImageResult(prompt string, resp *provider.WujiImageResponse) string {
	paths := imagePaths(resp)
	if len(paths) == 0 {
		return "no image path returned"
	}

	alt := strings.TrimSpace(prompt)
	if alt == "" {
		alt = "generated image"
	}
	if len(alt) > 80 {
		alt = alt[:77] + "..."
	}

	var b strings.Builder
	fmt.Fprintf(&b, "format: %s\n", strings.TrimSpace(resp.Format))
	absPaths := make([]string, 0, len(paths))
	for _, p := range paths {
		abs := p
		if resolved, err := filepath.Abs(p); err == nil {
			abs = resolved
		}
		absPaths = append(absPaths, abs)
	}
	for i, abs := range absPaths {
		if i == 0 {
			fmt.Fprintf(&b, "path: %s\n", abs)
		} else {
			fmt.Fprintf(&b, "path[%d]: %s\n", i, abs)
		}
	}
	fmt.Fprintf(&b, "markdown: ![%s](%s)", alt, absPaths[0])
	return strings.TrimSpace(b.String())
}

func stringArg(args map[string]any, key string) string {
	v, _ := args[key].(string)
	return strings.TrimSpace(v)
}

func intArg(args map[string]any, key string) int {
	switch v := args[key].(type) {
	case float64:
		if v > 0 {
			return int(v)
		}
	case int:
		if v > 0 {
			return v
		}
	case string:
		// ignore parse errors; zero means backend default
	}
	return 0
}
