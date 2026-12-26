package agent

import (
	"os"
	"path/filepath"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/tools"
	"github.com/coditary/taiji/internal/tools/builtin"
)

func TestFilterProviderToolsPrunesEditAndShellWhenAllEnabledReposAreReadOnly(t *testing.T) {
	docsDir := filepath.Join(t.TempDir(), "docs")
	if err := os.MkdirAll(docsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	repos := taijicfg.NormalizeRepos([]taijicfg.ProjectRepo{
		{Name: "docs", Path: docsDir, Preset: taijicfg.RepoPresetReadOnly},
	})
	reg := tools.NewRegistry()
	builtin.Register(reg)
	scoped := wrapRegistryForReposWithDenied(reg, repos, nil)

	rt := session.AgentRuntime{
		BuiltinToolsAllow: []string{"read_file", "edit_file", "delete_file", "shell"},
	}
	defs := filterProviderTools(scoped, rt)
	seen := map[string]bool{}
	for _, d := range defs {
		seen[d.Name] = true
	}
	if !seen["read_file"] {
		t.Fatalf("expected read_file to stay active on read-only repo")
	}
	for _, pruned := range []string{"edit_file", "delete_file", "write_file", "shell"} {
		if seen[pruned] {
			t.Fatalf("expected %s to be pruned when all enabled repos are read-only", pruned)
		}
	}
}

func TestFilterProviderToolsPrunesToolDeniedByProjectPolicyEvenOnRWRepo(t *testing.T) {
	apiDir := filepath.Join(t.TempDir(), "api")
	if err := os.MkdirAll(apiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	repos := taijicfg.NormalizeRepos([]taijicfg.ProjectRepo{
		{Name: "api", Path: apiDir, Preset: taijicfg.RepoPresetReadEdit},
	})
	reg := tools.NewRegistry()
	builtin.Register(reg)
	globalDenied := map[string]bool{"edit_file": true}
	scoped := wrapRegistryForReposWithDenied(reg, repos, globalDenied)

	defs := filterProviderTools(scoped, session.AgentRuntime{})
	for _, d := range defs {
		if d.Name == "edit_file" {
			t.Fatalf("expected edit_file to be pruned when denied in Tools even on RW repo")
		}
	}
}
