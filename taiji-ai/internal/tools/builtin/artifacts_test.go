package builtin

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coditary/taiji/internal/artifacts"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/tools"
	wujidriver "github.com/coditary/wuji-core/pkg/driver"
)

func TestArtifactToolsLifecycle(t *testing.T) {
	tmp := t.TempDir()
	svc := artifacts.NewService(filepath.Join(tmp, "artifacts"))
	reg := tools.NewRegistry()
	EnableArtifactTools(reg, svc)

	ctx := WithToolModel(WithToolSessionID(context.Background(), "chat-42"), "qwen3-27b")

	createTool, ok := reg.Get("artifact_create")
	if !ok {
		t.Fatal("artifact_create not registered")
	}
	cOut, err := createTool.Run(ctx, map[string]any{
		"kind":    "document",
		"title":   "Weekly Report",
		"content": "# Report\nLine 2\nLine 3\n",
	})
	if err != nil {
		t.Fatalf("artifact_create: %v", err)
	}
	if !strings.Contains(cOut, "weekly-report") || !strings.Contains(cOut, "version: 1") {
		t.Fatalf("unexpected create output: %s", cOut)
	}

	// Create v2 chained via parent_id.
	v2Out, err := createTool.Run(ctx, map[string]any{
		"kind":      "document",
		"title":     "Weekly Report",
		"content":   "# Report v2\nUpdated.\n",
		"parent_id": "weekly-report",
	})
	if err != nil || !strings.Contains(v2Out, "version: 2") {
		t.Fatalf("artifact_create v2 out=%q err=%v", v2Out, err)
	}

	listTool, ok := reg.Get("artifact_list")
	if !ok {
		t.Fatal("artifact_list not registered")
	}
	lOut, err := listTool.Run(ctx, map[string]any{"kind": "document"})
	if err != nil || !strings.Contains(lOut, "weekly-report") || !strings.Contains(lOut, "chat-42") {
		t.Fatalf("artifact_list out=%q err=%v", lOut, err)
	}

	readTool, ok := reg.Get("artifact_read")
	if !ok {
		t.Fatal("artifact_read not registered")
	}
	rOut, err := readTool.Run(ctx, map[string]any{"id": "weekly-report", "start_line": 2, "end_line": 3})
	if err != nil || !strings.Contains(rOut, "2: Line 2") {
		t.Fatalf("artifact_read out=%q err=%v", rOut, err)
	}

	// Binary media returns metadata + file path instead of raw bytes.
	imgFile := filepath.Join(tmp, "pic.png")
	_ = os.WriteFile(imgFile, []byte{0x89, 'P', 'N', 'G', 0, 1, 2}, 0o644)
	img, err := svc.RegisterMediaArtifact(artifacts.RegisterMediaRequest{
		Kind:       artifacts.KindImage,
		Title:      "Sample",
		SourcePath: imgFile,
	})
	if err != nil {
		t.Fatal(err)
	}
	binOut, err := readTool.Run(ctx, map[string]any{"id": img.ID})
	if err != nil || !strings.Contains(binOut, "binary media") || !strings.Contains(binOut, img.FilePath) {
		t.Fatalf("artifact_read(binary) out=%q err=%v", binOut, err)
	}
}

func TestGenerateImageAutoCaptureAndFallback(t *testing.T) {
	tmp := t.TempDir()
	artDir := filepath.Join(tmp, "artifacts")
	artSvc := artifacts.NewService(artDir)

	srcA := filepath.Join(tmp, "wuji_a.png")
	srcB := filepath.Join(tmp, "wuji_b.png")
	_ = os.WriteFile(srcA, []byte("PNG-A"), 0o644)
	_ = os.WriteFile(srcB, []byte("PNG-B"), 0o644)

	tool := GenerateImage{
		artifacts: artSvc,
		generateFn: func(_ context.Context, _ wujidriver.ImageRequest) (*provider.WujiImageResponse, error) {
			return &provider.WujiImageResponse{
				Paths:  []string{srcA, srcB},
				Format: "png",
			}, nil
		},
	}

	ctx := WithToolModel(WithToolSessionID(context.Background(), "chat-99"), "flux-schnell")
	res, err := tool.RunWithMetadata(ctx, map[string]any{"prompt": "neon cyberpunk cat"})
	if err != nil {
		t.Fatalf("RunWithMetadata: %v", err)
	}

	all := artSvc.List(artifacts.KindImage)
	if len(all) != 2 {
		t.Fatalf("expected 2 captured image artifacts, got %d", len(all))
	}
	if all[0].Prompt != "neon cyberpunk cat" || all[0].Model != "flux-schnell" || all[0].ChatID != "chat-99" {
		t.Fatalf("unexpected captured metadata: %+v", all[0])
	}
	managed0, err := artSvc.AbsPath(all[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Text, managed0) || strings.Contains(res.Text, srcA) {
		t.Fatalf("expected markdown/path rewritten to managed copy %s, got:\n%s", managed0, res.Text)
	}
	if res.Data["artifact_id"] != all[0].ID {
		t.Fatalf("expected artifact_id=%q in Data, got %+v", all[0].ID, res.Data)
	}
	ids, _ := res.Data["artifact_ids"].([]string)
	if len(ids) != 2 {
		t.Fatalf("expected 2 artifact_ids in Data, got %+v", res.Data)
	}

	// Failure resilience: blocker file at artifacts dir triggers warning without losing original path.
	badTarget := filepath.Join(tmp, "not-a-dir")
	_ = os.WriteFile(badTarget, []byte("block"), 0o644)
	badSvc := artifacts.NewService(badTarget)
	fallbackTool := GenerateImage{
		artifacts: badSvc,
		generateFn: func(_ context.Context, _ wujidriver.ImageRequest) (*provider.WujiImageResponse, error) {
			return &provider.WujiImageResponse{Path: srcA, Format: "png"}, nil
		},
	}
	fRes, err := fallbackTool.RunWithMetadata(ctx, map[string]any{"prompt": "resilient fox"})
	if err != nil {
		t.Fatalf("expected fallback success on artifact capture failure, got err=%v", err)
	}
	if !strings.Contains(fRes.Text, srcA) || !strings.Contains(strings.ToLower(fRes.Text), "warning") {
		t.Fatalf("expected original path + warning, got:\n%s", fRes.Text)
	}
}
