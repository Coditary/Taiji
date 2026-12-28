package skills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeSkillFile(t *testing.T, root, dirName, content string) string {
	t.Helper()
	path := filepath.Join(root, dirName, "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoaderScopesPrecedenceAndShadowing(t *testing.T) {
	projectDir := t.TempDir()
	userDir := t.TempDir()
	globalDir := t.TempDir()

	writeSkillFile(t, projectDir, "hallo", `---
name: hallo
description: Project greeting.
tools: [read_file, bash]
decision-profile: strict-dev
---

Project body for hallo skill with several words so tokens are nonzero.`)
	if err := os.WriteFile(filepath.Join(projectDir, "hallo", "helper.sh"), []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	userPath := writeSkillFile(t, userDir, "hallo", `---
name: hallo
description: User greeting.
---

User body.`)
	globalPath := writeSkillFile(t, globalDir, "hallo", `---
name: hallo
description: Global greeting.
---

Global body.`)
	writeSkillFile(t, globalDir, "go-audit", `---
name: go-audit
description: Race, cover, and lint checks.
---

Run go test -race.`)

	loader := NewLoaderWithScopes(
		[]string{projectDir, userDir, globalDir},
		[]string{ScopeProject, ScopeUser, ScopeGlobal},
	)
	report, err := loader.LoadReport()
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Skills) != 2 {
		t.Fatalf("expected 2 skills, got %d: %+v", len(report.Skills), report.Skills)
	}
	var hallo, audit *Skill
	for i := range report.Skills {
		switch report.Skills[i].Name {
		case "hallo":
			hallo = &report.Skills[i]
		case "go-audit":
			audit = &report.Skills[i]
		}
	}
	if hallo == nil || audit == nil {
		t.Fatalf("missing expected skills: %+v", report.Skills)
	}
	if hallo.Scope != ScopeProject || hallo.Description != "Project greeting." {
		t.Fatalf("unexpected hallo scope/desc: %+v", *hallo)
	}
	if hallo.BodyTokens <= 0 {
		t.Fatalf("expected positive BodyTokens, got %d", hallo.BodyTokens)
	}
	if hallo.DefaultDecision != "strict-dev" {
		t.Fatalf("expected default decision strict-dev, got %q", hallo.DefaultDecision)
	}
	if len(hallo.RequiredTools) != 2 || hallo.RequiredTools[0] != "read_file" || hallo.RequiredTools[1] != "bash" {
		t.Fatalf("unexpected required tools: %+v", hallo.RequiredTools)
	}
	if len(hallo.BundledFiles) != 1 || hallo.BundledFiles[0] != "helper.sh" {
		t.Fatalf("unexpected bundled files: %+v", hallo.BundledFiles)
	}
	if len(hallo.Shadowed) != 2 {
		t.Fatalf("expected 2 shadowed entries, got %+v", hallo.Shadowed)
	}
	if hallo.Shadowed[0].Scope != ScopeUser || hallo.Shadowed[0].Path != userPath {
		t.Fatalf("unexpected first shadowed entry: %+v", hallo.Shadowed[0])
	}
	if hallo.Shadowed[1].Scope != ScopeGlobal || hallo.Shadowed[1].Path != globalPath {
		t.Fatalf("unexpected second shadowed entry: %+v", hallo.Shadowed[1])
	}
	if audit.Scope != ScopeGlobal {
		t.Fatalf("expected go-audit scope global, got %q", audit.Scope)
	}
}

func TestLoaderReservedNameAndParseError(t *testing.T) {
	dir := t.TempDir()
	writeSkillFile(t, dir, "reload", `---
name: reload
description: Collides with subcommand.
---

Body.`)
	writeSkillFile(t, dir, "broken", `---
name: broken
description: Missing closing frontmatter.
Body without fence.`)

	loader := NewLoaderWithScopes([]string{dir}, []string{ScopeProject})
	report, err := loader.LoadReport()
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Errors) != 1 || report.Errors[0].Name != "broken" {
		t.Fatalf("expected 1 parse error for broken, got %+v", report.Errors)
	}
	var foundReserved bool
	for _, s := range report.Skills {
		if s.Name == "reload" {
			for _, w := range s.Warnings {
				if strings.Contains(strings.ToLower(w), "reserved") {
					foundReserved = true
				}
			}
		}
	}
	if !foundReserved {
		t.Fatalf("expected reserved-name warning on reload skill, got %+v", report.Skills)
	}
}

func TestLoaderReloadTracksChanges(t *testing.T) {
	dir := t.TempDir()
	p := writeSkillFile(t, dir, "alpha", "---\nname: alpha\ndescription: v1\n---\n\nOne.")
	loader := NewLoaderWithScopes([]string{dir}, []string{ScopeProject})
	r1, err := loader.LoadReport()
	if err != nil {
		t.Fatal(err)
	}
	if len(r1.Skills) != 1 {
		t.Fatalf("expected 1 skill, got %d", len(r1.Skills))
	}

	if err := os.WriteFile(p, []byte("---\nname: alpha\ndescription: v2\n---\n\nTwo."), 0o644); err != nil {
		t.Fatal(err)
	}
	writeSkillFile(t, dir, "beta", "---\nname: beta\ndescription: new\n---\n\nBeta.")

	r2, err := loader.Reload()
	if err != nil {
		t.Fatal(err)
	}
	if r2.UpdatedCount != 1 || r2.AddedCount != 1 || r2.RemovedCount != 0 {
		t.Fatalf("unexpected reload delta: updated=%d added=%d removed=%d", r2.UpdatedCount, r2.AddedCount, r2.RemovedCount)
	}
}
