package packs

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
)

func TestGlobalPacksOptInPerProject(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	proj := filepath.Join(taijicfg.NotebooksDir(), "proj-optin")
	projPacks := taijicfg.ProjectPacksDir(proj)
	globalPacks := taijicfg.GlobalPacksDir()

	writePackFile(t, projPacks, "local-pack", "local.md", "---\nname: local-node\ninjection: always\n---\nLOCAL CONTENT")
	writePackFile(t, globalPacks, "global-a", "a.md", "---\nname: global-a-node\ninjection: always\n---\nGLOBAL A CONTENT")
	writePackFile(t, globalPacks, "global-b", "b.md", "---\nname: global-b-node\ninjection: always\n---\nGLOBAL B CONTENT")

	// 1. Nil EnabledGlobalPacks -> legacy behavior (all global packs included).
	cfgLegacy := &taijicfg.Config{
		Root:  proj,
		Packs: taijicfg.PacksConfig{Dirs: []string{projPacks, globalPacks}},
	}
	idxLegacy := NewIndex(NewLoader(cfgLegacy.Packs.Dirs), nil, cfgLegacy, proj)
	_ = idxLegacy.Reload()
	resLegacy, err := idxLegacy.Assemble(context.Background(), AssembleRequest{Goal: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(resLegacy.SystemAppendix, "LOCAL CONTENT") ||
		!strings.Contains(resLegacy.SystemAppendix, "GLOBAL A CONTENT") ||
		!strings.Contains(resLegacy.SystemAppendix, "GLOBAL B CONTENT") {
		t.Fatalf("legacy expected all packs, got:\n%s", resLegacy.SystemAppendix)
	}

	// 2. Explicit empty slice -> no global packs, project packs stay.
	empty := []string{}
	cfgNone := &taijicfg.Config{
		Root:    proj,
		Packs:   taijicfg.PacksConfig{Dirs: []string{projPacks, globalPacks}},
		Project: taijicfg.ProjectOverrides{EnabledGlobalPacks: &empty},
	}
	idxNone := NewIndex(NewLoader(cfgNone.Packs.Dirs), nil, cfgNone, proj)
	_ = idxNone.Reload()
	resNone, err := idxNone.Assemble(context.Background(), AssembleRequest{Goal: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(resNone.SystemAppendix, "LOCAL CONTENT") {
		t.Fatalf("expected LOCAL CONTENT, got:\n%s", resNone.SystemAppendix)
	}
	if strings.Contains(resNone.SystemAppendix, "GLOBAL A CONTENT") ||
		strings.Contains(resNone.SystemAppendix, "GLOBAL B CONTENT") {
		t.Fatalf("expected no global packs when empty slice configured, got:\n%s", resNone.SystemAppendix)
	}

	// 3. Explicit allowlist -> only selected global pack included.
	onlyA := []string{"global-a"}
	cfgOnlyA := &taijicfg.Config{
		Root:    proj,
		Packs:   taijicfg.PacksConfig{Dirs: []string{projPacks, globalPacks}},
		Project: taijicfg.ProjectOverrides{EnabledGlobalPacks: &onlyA},
	}
	idxOnlyA := NewIndex(NewLoader(cfgOnlyA.Packs.Dirs), nil, cfgOnlyA, proj)
	_ = idxOnlyA.Reload()
	resOnlyA, err := idxOnlyA.Assemble(context.Background(), AssembleRequest{Goal: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(resOnlyA.SystemAppendix, "GLOBAL A CONTENT") ||
		!strings.Contains(resOnlyA.SystemAppendix, "LOCAL CONTENT") {
		t.Fatalf("expected LOCAL + GLOBAL A, got:\n%s", resOnlyA.SystemAppendix)
	}
	if strings.Contains(resOnlyA.SystemAppendix, "GLOBAL B CONTENT") {
		t.Fatalf("expected GLOBAL B to be excluded, got:\n%s", resOnlyA.SystemAppendix)
	}
}
