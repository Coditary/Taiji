package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/permissions"
	"github.com/coditary/taiji/internal/tools"
	"github.com/coditary/taiji/internal/tools/builtin"
)

func boolPtrTest(v bool) *bool { return &v }

func setupMultiRepoDirs(t *testing.T) (apiDir, webDir string) {
	t.Helper()
	base := t.TempDir()
	apiDir = filepath.Join(base, "api")
	webDir = filepath.Join(base, "web")
	if err := os.MkdirAll(apiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(webDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(apiDir, "main.go"), []byte("package api\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(webDir, "index.ts"), []byte("export const ok = true;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return apiDir, webDir
}

func TestMultiRepoRequiresRepoName(t *testing.T) {
	apiDir, webDir := setupMultiRepoDirs(t)
	repos := taijicfg.NormalizeRepos([]taijicfg.ProjectRepo{
		{Name: "api", Path: apiDir, Preset: taijicfg.RepoPresetFull},
		{Name: "web", Path: webDir, Preset: taijicfg.RepoPresetFull},
	})
	reg := tools.NewRegistry()
	builtin.Register(reg)
	scoped := wrapRegistryForRepos(reg, repos)

	if _, err := scoped.Run(context.Background(), "read_file", `{"path":"main.go"}`); err == nil {
		t.Fatal("expected error when repo is omitted in multi-repo project")
	} else if !strings.Contains(err.Error(), "api") || !strings.Contains(err.Error(), "web") {
		t.Fatalf("expected available repo names in error, got: %v", err)
	}

	if _, err := scoped.Run(context.Background(), "read_file", `{"repo":"missing","path":"main.go"}`); err == nil {
		t.Fatal("expected error for unknown repo")
	} else if !strings.Contains(err.Error(), "unknown repository") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestMultiRepoResolvesPathsBlocksEscapeAndPrefixesOutput(t *testing.T) {
	apiDir, webDir := setupMultiRepoDirs(t)
	repos := taijicfg.NormalizeRepos([]taijicfg.ProjectRepo{
		{Name: "api", Path: apiDir, Preset: taijicfg.RepoPresetFull},
		{Name: "web", Path: webDir, Preset: taijicfg.RepoPresetFull},
	})
	reg := tools.NewRegistry()
	builtin.Register(reg)
	scoped := wrapRegistryForRepos(reg, repos)

	res, err := scoped.Run(context.Background(), "read_file", `{"repo":"api","path":"main.go"}`)
	if err != nil {
		t.Fatalf("read_file in api failed: %v", err)
	}
	if !strings.HasPrefix(res.Text, "[api] ") {
		t.Fatalf("expected output prefixed with [api], got: %q", res.Text)
	}
	if !strings.Contains(res.Text, "package api") {
		t.Fatalf("expected api/main.go content, got: %q", res.Text)
	}
	if res.Data["repo"] != "api" {
		t.Fatalf("expected res.Data[repo] == api, got %#v", res.Data)
	}

	if _, err := scoped.Run(context.Background(), "read_file", `{"repo":"api","path":"../web/index.ts"}`); err == nil {
		t.Fatal("expected path traversal escape error")
	} else if !strings.Contains(strings.ToLower(err.Error()), "escapes repository") {
		t.Fatalf("unexpected escape error: %v", err)
	}

	shRes, err := scoped.Run(context.Background(), "shell", `{"repo":"web","command":"pwd"}`)
	if err != nil {
		t.Fatalf("shell in web failed: %v", err)
	}
	if !strings.HasPrefix(shRes.Text, "[web] ") || !strings.Contains(shRes.Text, webDir) {
		t.Fatalf("expected [web] prefixed shell cwd %s, got %q", webDir, shRes.Text)
	}
}

func TestMultiRepoPresetPermissionsBlockShellAndEdits(t *testing.T) {
	apiDir, webDir := setupMultiRepoDirs(t)
	repos := taijicfg.NormalizeRepos([]taijicfg.ProjectRepo{
		{Name: "docs", Path: apiDir, Preset: taijicfg.RepoPresetReadOnly},
		{Name: "web", Path: webDir, Preset: taijicfg.RepoPresetReadEdit},
		{Name: "off", Path: webDir, Preset: taijicfg.RepoPresetFull, Enabled: boolPtrTest(false)},
	})
	reg := tools.NewRegistry()
	builtin.Register(reg)
	permissions.Bind(reg, nil)
	scoped := wrapRegistryForRepos(reg, repos)

	if _, err := scoped.Run(context.Background(), "read_file", `{"repo":"docs","path":"main.go"}`); err != nil {
		t.Fatalf("read_only repo should allow read_file: %v", err)
	}
	if _, err := scoped.Run(context.Background(), "write_file", `{"repo":"docs","path":"x.txt","content":"no"}`); err == nil {
		t.Fatal("read_only repo must block write_file")
	}
	if _, err := scoped.Run(context.Background(), "shell", `{"repo":"docs","command":"echo hi"}`); err == nil {
		t.Fatal("read_only repo must block shell")
	}
	if _, err := scoped.Run(context.Background(), "write_file", `{"repo":"web","path":"ok.txt","content":"yes"}`); err != nil {
		t.Fatalf("read_edit repo should allow write_file: %v", err)
	}
	if _, err := scoped.Run(context.Background(), "shell", `{"repo":"web","command":"echo hi"}`); err == nil {
		t.Fatal("read_edit repo must block shell")
	}
	if _, err := scoped.Run(context.Background(), "read_file", `{"repo":"off","path":"index.ts"}`); err == nil {
		t.Fatal("disabled repo must be rejected")
	}
}

func TestMultiRepoSchemaEnumFilteredByEnabledExistsAndPreset(t *testing.T) {
	apiDir, webDir := setupMultiRepoDirs(t)
	missingDir := filepath.Join(t.TempDir(), "does-not-exist")
	repos := taijicfg.NormalizeRepos([]taijicfg.ProjectRepo{
		{Name: "api", Path: apiDir, Preset: taijicfg.RepoPresetFull},
		{Name: "docs", Path: webDir, Preset: taijicfg.RepoPresetReadOnly},
		{Name: "off", Path: webDir, Preset: taijicfg.RepoPresetFull, Enabled: boolPtrTest(false)},
		{Name: "ghost", Path: missingDir, Preset: taijicfg.RepoPresetFull},
	})
	reg := tools.NewRegistry()
	builtin.Register(reg)
	scoped := wrapRegistryForRepos(reg, repos)

	enumFor := func(toolName string) []string {
		for _, d := range scoped.Definitions() {
			if d.Name == toolName {
				props, _ := d.Parameters["properties"].(map[string]any)
				repoProp, _ := props["repo"].(map[string]any)
				enum, _ := repoProp["enum"].([]string)
				return enum
			}
		}
		t.Fatalf("missing tool def %s", toolName)
		return nil
	}
	readEnum := enumFor("read_file")
	editEnum := enumFor("edit_file")
	shellEnum := enumFor("shell")

	readJSON, _ := json.Marshal(readEnum)
	editJSON, _ := json.Marshal(editEnum)
	shellJSON, _ := json.Marshal(shellEnum)
	if string(readJSON) != `["api","docs"]` {
		t.Fatalf("read_file enum = %s, want [\"api\",\"docs\"]", string(readJSON))
	}
	if string(editJSON) != `["api"]` {
		t.Fatalf("edit_file enum = %s, want [\"api\"]", string(editJSON))
	}
	if string(shellJSON) != `["api"]` {
		t.Fatalf("shell enum = %s, want [\"api\"]", string(shellJSON))
	}
}

func TestMultiRepoWorksViaToolSearchProxy(t *testing.T) {
	apiDir, webDir := setupMultiRepoDirs(t)
	repos := taijicfg.NormalizeRepos([]taijicfg.ProjectRepo{
		{Name: "api", Path: apiDir, Preset: taijicfg.RepoPresetFull},
		{Name: "web", Path: webDir, Preset: taijicfg.RepoPresetFull},
	})
	reg := tools.NewRegistry()
	builtin.Register(reg)
	scoped := wrapRegistryForRepos(reg, repos)

	_, err := runToolSearch(context.Background(), scoped, nil, `{"name":"read_file","args_json":"{\"path\":\"main.go\"}"}`)
	if err == nil || !strings.Contains(err.Error(), "repo") {
		t.Fatalf("expected repo required error via tool_search, got: %v", err)
	}

	res, err := runToolSearch(context.Background(), scoped, nil, `{"name":"read_file","args_json":"{\"repo\":\"api\",\"path\":\"main.go\"}"}`)
	if err != nil {
		t.Fatalf("expected success via tool_search with repo, got: %v", err)
	}
	if !strings.HasPrefix(res.Text, "[api] ") || !strings.Contains(res.Text, "package api") {
		t.Fatalf("unexpected content: %q", res.Text)
	}
}

func TestMultiRepoGlobalToolsDenyOverridesPreset(t *testing.T) {
	apiDir, webDir := setupMultiRepoDirs(t)
	repos := taijicfg.NormalizeRepos([]taijicfg.ProjectRepo{
		{Name: "api", Path: apiDir, Preset: taijicfg.RepoPresetReadEdit},
		{Name: "docs", Path: webDir, Preset: taijicfg.RepoPresetReadOnly},
	})
	reg := tools.NewRegistry()
	builtin.Register(reg)
	permissions.Bind(reg, nil)
	globalDenied := map[string]bool{
		"edit_file":  true,
		"write_file": true,
	}
	scoped := wrapRegistryForReposWithDenied(reg, repos, globalDenied)

	if _, err := scoped.Run(context.Background(), "read_file", `{"repo":"api","path":"main.go"}`); err != nil {
		t.Fatalf("read_file should still succeed when only edit tools are globally denied: %v", err)
	}
	if _, err := scoped.Run(context.Background(), "write_file", `{"repo":"api","path":"x.txt","content":"nope"}`); err == nil {
		t.Fatal("global deny on write_file must override repo read_edit preset")
	}
	if _, err := scoped.Run(context.Background(), "edit_file", `{"repo":"api","path":"main.go","target":"api","replacement":"x"}`); err == nil {
		t.Fatal("global deny on edit_file must override repo read_edit preset")
	}
	if _, err := scoped.Run(context.Background(), "write_file", `{"repo":"docs","path":"x.txt","content":"nope"}`); err == nil {
		t.Fatal("read_only repo must also block write_file")
	}
	// When edit tools are denied globally, allowed repo enum for edit_file should be empty.
	for _, d := range scoped.Definitions() {
		if d.Name == "edit_file" {
			props, _ := d.Parameters["properties"].(map[string]any)
			repoProp, _ := props["repo"].(map[string]any)
			enum, _ := repoProp["enum"].([]string)
			if len(enum) != 0 {
				t.Fatalf("expected empty edit_file repo enum when globally denied, got %v", enum)
			}
		}
	}
}
