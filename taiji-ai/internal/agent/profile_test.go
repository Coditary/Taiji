package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/tools"
	"github.com/coditary/taiji/internal/tools/builtin"
)

func TestLocal16GBProfileExposesLeanFlatCoreToolset(t *testing.T) {
	reg := tools.NewRegistry()
	builtin.Register(reg)

	profile := taijicfg.ModelProfileForTier(taijicfg.ModelProfileLocal16GB)
	defs := applyProfileTools(toProviderTools(reg.Definitions()), profile)

	if len(defs) > 7 || len(defs) < 5 {
		t.Fatalf("expected 5-7 core tools for local_16gb, got %d: %+v", len(defs), toolNamesOf(defs))
	}
	foundEdit := false
	foundWrite := false
	for _, d := range defs {
		if d.Name == "edit_file" {
			foundEdit = true
			props, _ := d.Parameters["properties"].(map[string]any)
			if _, ok := props["old_text"]; !ok {
				t.Fatalf("local_16gb edit_file schema must be flat with old_text, got %+v", props)
			}
			if _, ok := props["start_line"]; ok {
				t.Fatalf("local_16gb edit_file schema must NOT expose start_line (causes line-counting corruption on 16GB models), got %+v", props)
			}
			if _, ok := props["end_line"]; ok {
				t.Fatalf("local_16gb edit_file schema must NOT expose end_line (causes line-counting corruption on 16GB models), got %+v", props)
			}
			if _, hasFiles := props["files"]; hasFiles {
				t.Fatalf("local_16gb edit_file schema should not expose nested files array")
			}
		}
		if d.Name == "write_file" {
			foundWrite = true
			props, _ := d.Parameters["properties"].(map[string]any)
			if _, ok := props["path"]; !ok {
				t.Fatalf("local_16gb write_file schema must expose path, got %+v", props)
			}
			if _, ok := props["content"]; !ok {
				t.Fatalf("local_16gb write_file schema must expose content, got %+v", props)
			}
		}
	}
	if !foundEdit {
		t.Fatalf("edit_file missing from core toolset: %v", toolNamesOf(defs))
	}
	if !foundWrite {
		t.Fatalf("write_file missing from core toolset: %v", toolNamesOf(defs))
	}
}

func TestSchemaValidationAutoRetriesWithoutPollutingHistory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "demo.txt")
	if err := os.WriteFile(path, []byte("hello world\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	reg := tools.NewRegistry()
	builtin.Register(reg)

	// Step 1 attempt 1: malformed/missing required field for edit_file
	// Step 1 retry: valid flat JSON for edit_file
	// Step 2: final answer
	seq := &sequenceProvider{
		id: "local-mock",
		responses: []provider.CompletionResponse{
			{
				ToolCalls: []provider.ToolCall{{
					ID:   "tc-bad",
					Name: "edit_file",
					Args: `{"path":"` + path + `"}`,
				}},
			},
			{
				ToolCalls: []provider.ToolCall{{
					ID:   "tc-good",
					Name: "edit_file",
					Args: `{"path":"` + path + `","old_text":"hello","new_text":"hi"}`,
				}},
			},
			{Content: "Done editing demo.txt."},
		},
	}
	providers := provider.NewStaticRegistry("local-mock", map[string]provider.Provider{"local-mock": seq})
	cfg := &taijicfg.Config{
		Root: dir,
		Agent: taijicfg.AgentConfig{
			MaxSteps:     6,
			ModelProfile: string(taijicfg.ModelProfileLocal16GB),
		},
	}

	res, err := Run(context.Background(), RunRequest{
		Goal:      "Replace hello with hi in demo.txt",
		Providers: providers,
		Tools:     reg,
		Config:    cfg,
		WorkDir:   dir,
	})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if !strings.Contains(res.Answer, "Done") {
		t.Fatalf("unexpected answer: %q", res.Answer)
	}
	raw, _ := os.ReadFile(path)
	if string(raw) != "hi world\n" {
		t.Fatalf("file not edited properly: %q", raw)
	}
	if res.Metrics.FormatViolations != 1 {
		t.Fatalf("expected 1 recorded format violation, got %d", res.Metrics.FormatViolations)
	}
	// Ensure malformed call was NOT persisted in clean message history.
	for _, m := range res.Messages {
		for _, tc := range m.ToolCalls {
			if tc.ID == "tc-bad" {
				t.Fatalf("malformed tool call leaked into conversation history: %+v", res.Messages)
			}
		}
	}
}

func TestLocal16GBEnforcesSingleToolPerTurn(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.txt")
	b := filepath.Join(dir, "b.txt")
	_ = os.WriteFile(a, []byte("AAA\n"), 0o644)
	_ = os.WriteFile(b, []byte("BBB\n"), 0o644)

	reg := tools.NewRegistry()
	builtin.Register(reg)

	seq := &sequenceProvider{
		id: "local-mock",
		responses: []provider.CompletionResponse{
			{
				ToolCalls: []provider.ToolCall{
					{ID: "tc1", Name: "read_file", Args: `{"path":"` + a + `"}`},
					{ID: "tc2", Name: "read_file", Args: `{"path":"` + b + `"}`},
				},
			},
			{Content: "Read file a."},
		},
	}
	providers := provider.NewStaticRegistry("local-mock", map[string]provider.Provider{"local-mock": seq})
	cfg := &taijicfg.Config{
		Root: dir,
		Agent: taijicfg.AgentConfig{
			MaxSteps:     4,
			ModelProfile: string(taijicfg.ModelProfileLocal16GB),
		},
	}

	res, err := Run(context.Background(), RunRequest{
		Goal:      "Inspect a.txt",
		Providers: providers,
		Tools:     reg,
		Config:    cfg,
		WorkDir:   dir,
	})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	sawSkipped := false
	for _, m := range res.Messages {
		if m.Role == provider.RoleTool && m.ToolCallID == "tc2" && strings.Contains(m.Content, "one tool per turn") {
			sawSkipped = true
		}
	}
	if !sawSkipped {
		t.Fatalf("expected second tool call to be deferred under local_16gb single-tool-per-turn; messages=%+v", res.Messages)
	}
}

func toolNamesOf(defs []provider.ToolDef) []string {
	out := make([]string, 0, len(defs))
	for _, d := range defs {
		out = append(out, d.Name)
	}
	return out
}
