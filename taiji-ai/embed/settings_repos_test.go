package main

import (
	"os"
	"path/filepath"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
)

func TestProjectSettingsReposSaveAndLoadRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	projRoot := filepath.Join(tmp, "proj")
	repoA := filepath.Join(tmp, "alpha-repo")
	repoB := filepath.Join(tmp, "beta-repo")
	for _, d := range []string{projRoot, repoA, repoB} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(repoA, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}

	cfg, err := taijicfg.LoadAt(projRoot, taijicfg.LoadOptions{Local: true})
	if err != nil {
		t.Fatal(err)
	}
	h := &runtimeHandle{cfg: cfg, workDir: projRoot}

	if err := addRepoToProject(h, projRoot, repoA, ""); err != nil {
		t.Fatal(err)
	}
	loaded := buildSettingsPayload(h, "project")
	if len(loaded.Repos) != 1 || loaded.Repos[0].Name != "alpha-repo" || loaded.Repos[0].Path != repoA {
		t.Fatalf("unexpected loaded repos after add: %+v", loaded.Repos)
	}
	if !loaded.Repos[0].IsGit || !loaded.Repos[0].Exists || !loaded.Repos[0].Enabled {
		t.Fatalf("expected git+exists+enabled on alpha-repo: %+v", loaded.Repos[0])
	}
	if loaded.Repos[0].Preset != taijicfg.RepoPresetReadEdit {
		t.Fatalf("expected default preset read_edit, got %q", loaded.Repos[0].Preset)
	}

	missingPath := filepath.Join(tmp, "missing-repo")
	repos := []repoPayload{
		{
			Name:        "backend",
			Path:        repoA,
			Description: "Main API",
			Preset:      taijicfg.RepoPresetFull,
			Enabled:     true,
		},
		{
			Name:        "frontend",
			Path:        missingPath,
			Description: "UI app",
			Preset:      taijicfg.RepoPresetReadOnly,
			Enabled:     false,
		},
	}
	if err := applySettingsPayload(h, settingsPayload{
		Scope: "project",
		Repos: repos,
	}); err != nil {
		t.Fatal(err)
	}

	after := buildSettingsPayload(h, "project")
	if len(after.Repos) != 2 {
		t.Fatalf("expected 2 repos, got %+v", after.Repos)
	}
	if after.Repos[0].Name != "backend" || after.Repos[0].Preset != taijicfg.RepoPresetFull ||
		after.Repos[0].Description != "Main API" || !after.Repos[0].IsGit || !after.Repos[0].Exists {
		t.Fatalf("unexpected repo[0]: %+v", after.Repos[0])
	}
	if after.Repos[1].Name != "frontend" || after.Repos[1].Preset != taijicfg.RepoPresetReadOnly ||
		after.Repos[1].Enabled || after.Repos[1].Exists || after.Repos[1].IsGit {
		t.Fatalf("unexpected repo[1]: %+v", after.Repos[1])
	}

	// Omitting Repos (nil) on a project save must NOT wipe existing repos.
	if err := applySettingsPayload(h, settingsPayload{
		Scope:           "project",
		ProjectMaxSteps: 30,
	}); err != nil {
		t.Fatal(err)
	}
	if len(h.cfg.Repos) != 2 {
		t.Fatalf("expected nil Repos payload to preserve existing repos, got %+v", h.cfg.Repos)
	}
}
