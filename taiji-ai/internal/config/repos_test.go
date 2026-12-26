package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func boolPtr(v bool) *bool { return &v }

func TestProjectRepoConfigSaveLoadRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	projRoot := filepath.Join(tmp, "proj")
	apiDir := filepath.Join(tmp, "api-service")
	webDir := filepath.Join(tmp, "web-app")
	for _, d := range []string{projRoot, apiDir, webDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(apiDir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadAt(projRoot, LoadOptions{Local: true})
	if err != nil {
		t.Fatal(err)
	}
	cfg.Repos = NormalizeRepos([]ProjectRepo{
		{
			Name:        "backend",
			Path:        apiDir,
			Description: "Go REST API",
			Preset:      RepoPresetFull,
			Enabled:     boolPtr(true),
		},
		{
			Name:    "",
			Path:    webDir,
			Preset:  RepoPresetReadOnly,
			Enabled: boolPtr(false),
		},
	})
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}

	reloaded, err := LoadAt(projRoot, LoadOptions{Local: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.Repos) != 2 {
		t.Fatalf("expected 2 repos, got %d: %+v", len(reloaded.Repos), reloaded.Repos)
	}
	if reloaded.Repos[0].Name != "backend" || reloaded.Repos[0].Path != apiDir {
		t.Fatalf("unexpected repo[0]: %+v", reloaded.Repos[0])
	}
	if reloaded.Repos[0].Description != "Go REST API" || reloaded.Repos[0].Preset != RepoPresetFull || !reloaded.Repos[0].IsEnabled() {
		t.Fatalf("unexpected repo[0] metadata: %+v", reloaded.Repos[0])
	}
	if !reloaded.Repos[0].IsGitRepo() || !reloaded.Repos[0].PathExists() {
		t.Fatalf("expected apiDir to exist and be git repo")
	}
	if reloaded.Repos[1].Name != "web-app" || reloaded.Repos[1].Path != webDir {
		t.Fatalf("expected default name web-app, got %+v", reloaded.Repos[1])
	}
	if reloaded.Repos[1].Preset != RepoPresetReadOnly || reloaded.Repos[1].IsEnabled() {
		t.Fatalf("expected disabled read_only repo[1], got %+v", reloaded.Repos[1])
	}
	if reloaded.Repos[1].IsGitRepo() {
		t.Fatalf("webDir has no .git, IsGitRepo must be false")
	}
}

func TestNormalizeReposDeduplicatesAliases(t *testing.T) {
	repos := NormalizeRepos([]ProjectRepo{
		{Name: "api", Path: "/tmp/a"},
		{Name: "api", Path: "/tmp/b"},
		{Name: "API", Path: "/tmp/c"},
	})
	if len(repos) != 3 {
		t.Fatalf("expected 3 repos, got %d", len(repos))
	}
	if repos[0].Name != "api" || repos[1].Name != "api-2" || repos[2].Name != "API-3" {
		t.Fatalf("expected auto-suffixed unique aliases, got %q, %q, %q", repos[0].Name, repos[1].Name, repos[2].Name)
	}
}

func TestRepoPresetsAndToolEffect(t *testing.T) {
	ro := ProjectRepo{Name: "docs", Path: "/tmp/docs", Preset: RepoPresetReadOnly}
	if RepoToolEffect(ro, "read_file") != "allow" || RepoToolEffect(ro, "edit_file") != "deny" || RepoToolEffect(ro, "shell") != "deny" {
		t.Fatalf("unexpected read_only effects: read=%q edit=%q shell=%q",
			RepoToolEffect(ro, "read_file"), RepoToolEffect(ro, "edit_file"), RepoToolEffect(ro, "shell"))
	}

	re := ProjectRepo{Name: "web", Path: "/tmp/web", Preset: RepoPresetReadEdit}
	if RepoToolEffect(re, "read_file") != "allow" || RepoToolEffect(re, "edit_file") != "allow" || RepoToolEffect(re, "shell") != "deny" {
		t.Fatalf("unexpected read_edit effects: read=%q edit=%q shell=%q",
			RepoToolEffect(re, "read_file"), RepoToolEffect(re, "edit_file"), RepoToolEffect(re, "shell"))
	}

	full := ProjectRepo{Name: "api", Path: "/tmp/api", Preset: RepoPresetFull}
	if RepoToolEffect(full, "read_file") != "allow" || RepoToolEffect(full, "edit_file") != "allow" || RepoToolEffect(full, "shell") != "allow" {
		t.Fatalf("unexpected full effects: read=%q edit=%q shell=%q",
			RepoToolEffect(full, "read_file"), RepoToolEffect(full, "edit_file"), RepoToolEffect(full, "shell"))
	}
}

func TestFormatReposSystemPromptIncludesDescriptionsAndSkipsDisabled(t *testing.T) {
	base := t.TempDir()
	apiDir := filepath.Join(base, "api")
	webDir := filepath.Join(base, "web")
	offDir := filepath.Join(base, "off")
	for _, d := range []string{apiDir, webDir, offDir} {
		_ = os.MkdirAll(d, 0o755)
	}
	_ = os.MkdirAll(filepath.Join(apiDir, ".git"), 0o755)

	repos := NormalizeRepos([]ProjectRepo{
		{Name: "api", Path: apiDir, Description: "Core backend service", Preset: RepoPresetFull},
		{Name: "web", Path: webDir, Description: "React frontend", Preset: RepoPresetReadOnly},
		{Name: "off", Path: offDir, Description: "Disabled repo", Enabled: boolPtr(false)},
	})
	out := FormatReposSystemPrompt(repos)
	for _, want := range []string{"api", apiDir, "Core backend service", "[git]", "full", "web", webDir, "React frontend", "read_only"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in prompt:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Disabled repo") {
		t.Fatalf("disabled repo must not be listed in active prompt manifest:\n%s", out)
	}
}
