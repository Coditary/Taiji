package memory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	taijicfg "github.com/coditary/taiji/internal/config"
)

func writeRawEntriesJSON(t *testing.T, dir string, entries map[string]entryRecord) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	idx := memoryIndex{Version: memoryIndexVersion, Entries: entries}
	raw, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, entriesFileName), raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

func readRawEntriesJSON(t *testing.T, dir string) memoryIndex {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, entriesFileName))
	if err != nil {
		t.Fatal(err)
	}
	var idx memoryIndex
	if err := json.Unmarshal(raw, &idx); err != nil {
		t.Fatal(err)
	}
	return idx
}

func TestStandaloneMemoryRoutesLocalToGlobal(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	chatsRoot := taijicfg.AdminChatsRoot()
	globalDir := taijicfg.GlobalMemoryDir()
	cfg := &taijicfg.Config{Root: chatsRoot}
	svc := NewService(cfg, nil)

	if !svc.IsStandalone() {
		t.Fatal("expected standalone service")
	}

	entry, err := svc.Remember(t.Context(), RememberRequest{
		Kind:       string(KindPreference),
		Title:      "Name",
		RecallText: "Der Nutzer heißt Max",
		Scope:      "local",
	})
	if err != nil {
		t.Fatalf("Remember(local) in standalone failed: %v", err)
	}
	if entry.Scope != "global" {
		t.Fatalf("entry.Scope = %q, want global", entry.Scope)
	}

	entry2, err := svc.Remember(t.Context(), RememberRequest{
		Kind:       string(KindPreference),
		Title:      "Color",
		RecallText: "Lieblingsfarbe ist grün",
		Scope:      "",
	})
	if err != nil {
		t.Fatalf("Remember('') in standalone failed: %v", err)
	}
	if entry2.Scope != "global" {
		t.Fatalf("entry2.Scope = %q, want global", entry2.Scope)
	}

	globalIdx := readRawEntriesJSON(t, globalDir)
	if len(globalIdx.Entries) != 2 {
		t.Fatalf("expected 2 global entries, got %d", len(globalIdx.Entries))
	}

	legacyFile := filepath.Join(taijicfg.ManagedRuntimeDir(chatsRoot), "memory", entriesFileName)
	if _, err := os.Stat(legacyFile); !os.IsNotExist(err) {
		t.Fatalf("standalone must not write to managed hash bucket %q", legacyFile)
	}
	localFile := filepath.Join(chatsRoot, ".taiji", "memory", entriesFileName)
	if _, err := os.Stat(localFile); !os.IsNotExist(err) {
		t.Fatalf("standalone must not write to local chats dir %q", localFile)
	}
}

func TestStandaloneMemoryMigratesLegacyHashBucketDeduped(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	chatsRoot := taijicfg.AdminChatsRoot()
	globalDir := taijicfg.GlobalMemoryDir()
	legacyDir := filepath.Join(taijicfg.ManagedRuntimeDir(chatsRoot), "memory")

	writeRawEntriesJSON(t, globalDir, map[string]entryRecord{
		"shared-id": {
			ID:         "shared-id",
			Kind:       KindPreference,
			Title:      "Global wins",
			RecallText: "global version",
		},
	})
	writeRawEntriesJSON(t, legacyDir, map[string]entryRecord{
		"shared-id": {
			ID:         "shared-id",
			Kind:       KindPreference,
			Title:      "Legacy loses",
			RecallText: "legacy version",
		},
		"only-legacy": {
			ID:         "only-legacy",
			Kind:       KindInsight,
			Title:      "Migrated standalone note",
			RecallText: "keep this fact",
		},
	})

	svc := NewService(&taijicfg.Config{Root: chatsRoot}, nil)
	if svc == nil {
		t.Fatal("nil service")
	}

	globalIdx := readRawEntriesJSON(t, globalDir)
	if len(globalIdx.Entries) != 2 {
		t.Fatalf("expected 2 merged global entries, got %d: %+v", len(globalIdx.Entries), globalIdx.Entries)
	}
	if globalIdx.Entries["shared-id"].Title != "Global wins" {
		t.Fatalf("existing global entry was overwritten: %+v", globalIdx.Entries["shared-id"])
	}
	if globalIdx.Entries["only-legacy"].Title != "Migrated standalone note" {
		t.Fatalf("legacy entry missing from global: %+v", globalIdx.Entries["only-legacy"])
	}
	if _, err := os.Stat(filepath.Join(legacyDir, entriesFileName)); !os.IsNotExist(err) {
		t.Fatal("expected legacy entries.json to be renamed after migration")
	}
	if _, err := os.Stat(filepath.Join(legacyDir, entriesFileName+".migrated")); err != nil {
		t.Fatalf("expected migrated backup file: %v", err)
	}
}

func TestProjectNotebookMemoryMigratesLegacyOnce(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	projDir := filepath.Join(taijicfg.NotebooksDir(), "alpha")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := taijicfg.RegisterProjectNamed(projDir, "Alpha", false); err != nil {
		t.Fatal(err)
	}

	legacyDir := filepath.Join(taijicfg.ManagedRuntimeDir(projDir), "memory")
	newDir := filepath.Join(projDir, "memory")

	writeRawEntriesJSON(t, legacyDir, map[string]entryRecord{
		"proj-fact": {
			ID:         "proj-fact",
			Kind:       KindInsight,
			Title:      "Alpha architecture",
			RecallText: "uses grpc",
		},
	})
	ragDir := filepath.Join(legacyDir, ragIndexSubdir)
	if err := os.MkdirAll(ragDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ragDir, "proj-fact.json"), []byte(`{"id":"proj-fact"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	svc := NewService(&taijicfg.Config{Root: projDir}, nil)
	entries, err := svc.Recall(t.Context(), RecallRequest{Query: "grpc", Kind: string(KindInsight)})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].ID != "proj-fact" || entries[0].Scope != "local" {
		t.Fatalf("unexpected recall after migration: %+v", entries)
	}
	if _, err := os.Stat(filepath.Join(newDir, entriesFileName)); err != nil {
		t.Fatalf("expected new notebook entries.json: %v", err)
	}
	if _, err := os.Stat(filepath.Join(newDir, ragIndexSubdir, "proj-fact.json")); err != nil {
		t.Fatalf("expected migrated rag index file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(legacyDir, entriesFileName)); !os.IsNotExist(err) {
		t.Fatal("expected legacy project entries.json to be renamed after migration")
	}
	if _, err := os.Stat(filepath.Join(legacyDir, entriesFileName+".migrated")); err != nil {
		t.Fatalf("expected backup file: %v", err)
	}
}

func TestProjectNotebookDoesNotOverwriteExistingMemoryOnLegacy(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	projDir := filepath.Join(taijicfg.NotebooksDir(), "beta")
	_ = os.MkdirAll(projDir, 0o755)
	_ = taijicfg.RegisterProjectNamed(projDir, "Beta", false)

	legacyDir := filepath.Join(taijicfg.ManagedRuntimeDir(projDir), "memory")
	newDir := filepath.Join(projDir, "memory")

	writeRawEntriesJSON(t, newDir, map[string]entryRecord{
		"fresh": {ID: "fresh", Kind: KindInsight, Title: "Fresh", RecallText: "new notebook data"},
	})
	writeRawEntriesJSON(t, legacyDir, map[string]entryRecord{
		"old": {ID: "old", Kind: KindInsight, Title: "Old", RecallText: "legacy hash data"},
	})

	_ = NewService(&taijicfg.Config{Root: projDir}, nil)
	idx := readRawEntriesJSON(t, newDir)
	if _, ok := idx.Entries["fresh"]; !ok {
		t.Fatal("existing notebook entry missing")
	}
	if _, ok := idx.Entries["old"]; ok {
		t.Fatal("legacy entry should not overwrite existing notebook entries.json")
	}
}

func TestRepoTierReadOnlyAndTieBreakPriority(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	projDir := filepath.Join(taijicfg.NotebooksDir(), "multi")
	repoEnabled := filepath.Join(tmp, "repos", "api")
	repoDisabled := filepath.Join(tmp, "repos", "legacy")
	repoEmpty := filepath.Join(tmp, "repos", "empty")
	globalDir := taijicfg.GlobalMemoryDir()

	_ = os.MkdirAll(projDir, 0o755)
	_ = os.MkdirAll(repoEmpty, 0o755)
	_ = taijicfg.RegisterProjectNamed(projDir, "Multi", false)

	writeRawEntriesJSON(t, globalDir, map[string]entryRecord{
		"global-note": {
			ID:          "global-note",
			Kind:        KindPattern,
			Title:       "Global style",
			Fingerprint: "style:indent:*",
			RecallText:  "indent convention",
			VerifiedFix: "global says 2 spaces",
		},
	})
	writeRawEntriesJSON(t, filepath.Join(repoEnabled, ".taiji", "memory"), map[string]entryRecord{
		"repo-note": {
			ID:          "repo-note",
			Kind:        KindPattern,
			Title:       "API style",
			Fingerprint: "style:indent:*",
			RecallText:  "indent convention",
			VerifiedFix: "repo api says 4 spaces",
		},
	})
	writeRawEntriesJSON(t, filepath.Join(repoDisabled, ".taiji", "memory"), map[string]entryRecord{
		"disabled-note": {
			ID:          "disabled-note",
			Kind:        KindPattern,
			Title:       "Disabled repo",
			Fingerprint: "style:indent:*",
			RecallText:  "indent convention",
			VerifiedFix: "must not appear",
		},
	})
	writeRawEntriesJSON(t, filepath.Join(projDir, "memory"), map[string]entryRecord{
		"proj-note": {
			ID:          "proj-note",
			Kind:        KindPattern,
			Title:       "Project style",
			Fingerprint: "style:indent:*",
			RecallText:  "indent convention",
			VerifiedFix: "project says tabs",
		},
	})

	on, off := true, false
	cfg := &taijicfg.Config{
		Root: projDir,
		Repos: []taijicfg.ProjectRepo{
			{Name: "api", Path: repoEnabled, Enabled: &on},
			{Name: "legacy", Path: repoDisabled, Enabled: &off},
			{Name: "empty", Path: repoEmpty, Enabled: &on},
		},
	}
	svc := NewService(cfg, nil)

	// Repo without .taiji/memory must never be created on disk.
	if _, err := os.Stat(filepath.Join(repoEmpty, ".taiji")); !os.IsNotExist(err) {
		t.Fatal("read-only repo tier must not create .taiji dir in empty repo")
	}

	entries, err := svc.Recall(t.Context(), RecallRequest{
		Query:       "indent convention",
		Fingerprint: "style:indent:go",
		Kind:        string(KindPattern),
		TopK:        10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 {
		t.Fatalf("expected 3 entries (project, repo:api, global), got %d: %+v", len(entries), entries)
	}
	if entries[0].Scope != "local" || entries[1].Scope != "repo:api" || entries[2].Scope != "global" {
		t.Fatalf("wrong tie-break order: %q, %q, %q (want local, repo:api, global)",
			entries[0].Scope, entries[1].Scope, entries[2].Scope)
	}

	// Remember into repo scope must fail.
	if _, err := svc.Remember(t.Context(), RememberRequest{
		Kind:        string(KindPattern),
		RecallText:  "do not write to repo",
		VerifiedFix: "nope",
		Scope:       "repo:api",
	}); err == nil {
		t.Fatal("expected error writing to repo scope")
	}

	// Revise on read-only repo entry must fail with clear hint.
	if _, err := svc.Revise(t.Context(), ReviseRequest{
		ID:           "repo-note",
		RevisionNote: "try editing repo note",
		VerifiedFix:  "mutated",
	}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "read-only") || !strings.Contains(err.Error(), "memory_remember") {
		t.Fatalf("expected read-only error with memory_remember hint, got %v", err)
	}
}

func TestRepoTierProjectOverrideAllowsRevise(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	projDir := filepath.Join(taijicfg.NotebooksDir(), "override")
	repoDir := filepath.Join(tmp, "repos", "web")
	_ = os.MkdirAll(projDir, 0o755)
	_ = taijicfg.RegisterProjectNamed(projDir, "Override", false)

	writeRawEntriesJSON(t, filepath.Join(repoDir, ".taiji", "memory"), map[string]entryRecord{
		"same-id": {ID: "same-id", Kind: KindPattern, Title: "Repo old", RecallText: "build", VerifiedFix: "old"},
	})
	writeRawEntriesJSON(t, filepath.Join(projDir, "memory"), map[string]entryRecord{
		"same-id": {ID: "same-id", Kind: KindPattern, Title: "Project new", RecallText: "build", VerifiedFix: "new"},
	})

	on := true
	svc := NewService(&taijicfg.Config{
		Root:  projDir,
		Repos: []taijicfg.ProjectRepo{{Name: "web", Path: repoDir, Enabled: &on}},
	}, nil)

	updated, err := svc.Revise(t.Context(), ReviseRequest{
		ID:           "same-id",
		RevisionNote: "updated project override",
		VerifiedFix:  "newest",
	})
	if err != nil {
		t.Fatalf("expected revise to hit writable project override, got: %v", err)
	}
	if updated.Scope != "local" || updated.VerifiedFix != "newest" {
		t.Fatalf("unexpected updated entry: %+v", updated)
	}
}

func TestStandaloneSystemPromptMentionsGlobalOnly(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))

	svc := NewService(&taijicfg.Config{Root: taijicfg.AdminChatsRoot()}, nil)
	prompt := SystemPromptAppendix(svc)
	if !strings.Contains(strings.ToLower(prompt), "global") || !strings.Contains(strings.ToLower(prompt), "standalone") {
		t.Fatalf("expected standalone global-only hint in prompt, got:\n%s", prompt)
	}
}
