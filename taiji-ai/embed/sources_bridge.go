package main

/*
#include <stdlib.h>
#include <stdint.h>
*/
import "C"

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/packs"
	"github.com/coditary/taiji/internal/rag"
	"github.com/coditary/taiji/internal/sources"
)

type packNodeInfo struct {
	Name          string   `json:"name"`
	RelPath       string   `json:"rel_path"`
	AbsPath       string   `json:"abs_path"`
	Injection     string   `json:"injection"`
	CharCount     int      `json:"char_count"`
	TokenEstimate int      `json:"token_estimate"`
	Description   string   `json:"description,omitempty"`
	Keywords      []string `json:"keywords,omitempty"`
	ReadOnly      bool     `json:"read_only"`
}

type packInfo struct {
	Name      string         `json:"name"`
	Dir       string         `json:"dir,omitempty"`
	NodeCount int            `json:"node_count"`
	Enabled   bool           `json:"enabled"`
	ReadOnly  bool           `json:"read_only"`
	Nodes     []packNodeInfo `json:"nodes"`
}

type sourcesListPayload struct {
	Scope                    string           `json:"scope,omitempty"`
	IsNotebook               bool             `json:"is_notebook"`
	Sources                  []sources.Source `json:"sources"`
	GlobalSources            []sources.Source `json:"global_sources"`
	PinnedChars              int              `json:"pinned_chars"`
	MaxPinnedChars           int              `json:"max_pinned_chars"`
	ProjectPacks             []packInfo       `json:"project_packs"`
	GlobalPacks              []packInfo       `json:"global_packs"`
	GlobalPacksOptInExplicit bool             `json:"global_packs_opt_in_explicit"`
	GlobalPacksDir           string           `json:"global_packs_dir"`
	GlobalSourcesDir         string           `json:"global_sources_dir,omitempty"`
}

const maxPreviewChars = 128 * 1024

func flattenOneLine(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\t", " ")
	for strings.Contains(s, "  ") {
		s = strings.ReplaceAll(s, "  ", " ")
	}
	return s
}

func estimatePackTokens(chars int) int {
	if chars <= 0 {
		return 0
	}
	return (chars + 3) / 4
}

func listPacksFromDir(rootDir string, readOnly, explicit bool, allowed []string) []packInfo {
	rootDir = strings.TrimSpace(rootDir)
	if rootDir == "" {
		return nil
	}
	loader := packs.NewLoader([]string{rootDir})
	if readOnly {
		loader.SetReadOnlyDirs([]string{rootDir})
	}
	loaded, _, err := loader.LoadAll("")
	if err != nil {
		return nil
	}
	out := make([]packInfo, 0, len(loaded))
	for _, p := range loaded {
		enabled := true
		if explicit {
			enabled = packs.PackAllowedInSet(p.Name, allowed)
		}
		nodes := make([]packNodeInfo, 0, len(p.Nodes))
		for _, n := range p.Nodes {
			rawLen := len(n.Body)
			if raw, rErr := os.ReadFile(n.Path); rErr == nil {
				rawLen = len(raw)
			}
			abs := rag.CanonicalPath(n.Path)
			if abs == "" {
				abs = n.Path
			}
			kw := n.Meta.Keywords
			if kw == nil {
				kw = []string{}
			}
			nodes = append(nodes, packNodeInfo{
				Name:          n.DisplayName(),
				RelPath:       n.RelPath,
				AbsPath:       abs,
				Injection:     string(n.EffectiveInjection()),
				CharCount:     rawLen,
				TokenEstimate: estimatePackTokens(rawLen),
				Description:   flattenOneLine(n.Meta.Description),
				Keywords:      kw,
				ReadOnly:      readOnly || n.ReadOnly,
			})
		}
		sort.Slice(nodes, func(i, j int) bool {
			return strings.ToLower(nodes[i].RelPath) < strings.ToLower(nodes[j].RelPath)
		})
		out = append(out, packInfo{
			Name:      p.Name,
			Dir:       rag.CanonicalPath(p.Dir),
			NodeCount: len(nodes),
			Enabled:   enabled,
			ReadOnly:  readOnly,
			Nodes:     nodes,
		})
	}
	// Also surface empty folders directly under rootDir so users can toggle them (global packs).
	if !readOnly {
		if entries, err := os.ReadDir(rootDir); err == nil {
			seen := map[string]bool{}
			for _, p := range out {
				seen[strings.ToLower(p.Name)] = true
			}
			for _, e := range entries {
				if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
					continue
				}
				if seen[strings.ToLower(e.Name())] {
					continue
				}
				enabled := true
				if explicit {
					enabled = packs.PackAllowedInSet(e.Name(), allowed)
				}
				out = append(out, packInfo{
					Name:      e.Name(),
					Dir:       rag.CanonicalPath(filepath.Join(rootDir, e.Name())),
					NodeCount: 0,
					Enabled:   enabled,
					ReadOnly:  false,
					Nodes:     []packNodeInfo{},
				})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

func resolveGlobalSourcesService(h *runtimeHandle) *sources.Service {
	var ragSvc *rag.Service
	if h != nil && h.rt != nil {
		if h.rt.Sources != nil {
			if g := h.rt.Sources.GlobalService(); g != nil {
				return g
			}
			if h.rt.Sources.Collection() == rag.GlobalSourcesCollection {
				return h.rt.Sources
			}
		}
		ragSvc = h.rt.RAG
	}
	dir := taijicfg.GlobalSourcesDir()
	if dir == "" {
		return nil
	}
	svc := sources.NewService(dir, ragSvc, sources.Options{
		Collection: rag.GlobalSourcesCollection,
	})
	if h != nil && h.rt != nil && h.rt.Sources != nil && h.rt.Sources.GlobalService() == nil {
		h.rt.Sources.SetGlobalLayer(svc, h.cfg.Project.GlobalSourceOverrides)
	}
	return svc
}

func resolveHandleSources(h *runtimeHandle) (*sources.Service, bool, error) {
	if h == nil || h.cfg == nil {
		return nil, false, fmt.Errorf("no active project")
	}
	if !taijicfg.IsProjectNotebookDir(h.cfg.Root) {
		return resolveGlobalSourcesService(h), false, nil
	}
	globalSvc := resolveGlobalSourcesService(h)
	if h.rt != nil && h.rt.Sources != nil && h.rt.Sources.Collection() != rag.GlobalSourcesCollection {
		h.rt.Sources.SetGlobalLayer(globalSvc, h.cfg.Project.GlobalSourceOverrides)
		return h.rt.Sources, true, nil
	}
	srcDir := taijicfg.ProjectNotebookSourcesDir(h.cfg.Root)
	if srcDir == "" {
		return nil, false, fmt.Errorf("cannot resolve project sources directory")
	}
	var ragSvc *rag.Service
	if h.rt != nil {
		ragSvc = h.rt.RAG
	}
	svc := sources.NewService(srcDir, ragSvc, sources.Options{})
	svc.SetGlobalLayer(globalSvc, h.cfg.Project.GlobalSourceOverrides)
	if h.rt != nil {
		h.rt.Sources = svc
	}
	return svc, true, nil
}

func listGlobalPacksForConfig(cfg *taijicfg.Config) ([]packInfo, bool, string) {
	globalDir := taijicfg.GlobalPacksDir()
	explicit := cfg != nil && cfg.Project.EnabledGlobalPacks != nil
	var allowed []string
	if explicit {
		allowed = *cfg.Project.EnabledGlobalPacks
	}
	if globalDir == "" {
		return nil, explicit, ""
	}
	return listPacksFromDir(globalDir, false, explicit, allowed), explicit, globalDir
}

func listProjectPacksForConfig(cfg *taijicfg.Config) []packInfo {
	if cfg == nil || strings.TrimSpace(cfg.Root) == "" {
		return nil
	}
	var out []packInfo
	if projDir := taijicfg.ProjectPacksDir(cfg.Root); projDir != "" {
		// Surface only non-empty project packs so the section stays clean.
		for _, p := range listPacksFromDir(projDir, false, false, nil) {
			if p.NodeCount > 0 {
				out = append(out, p)
			}
		}
	}
	for _, repo := range cfg.Repos {
		if !repo.IsEnabled() || strings.TrimSpace(repo.Path) == "" {
			continue
		}
		repoPacks := filepath.Join(repo.Path, ".taiji", "packs")
		for _, p := range listPacksFromDir(repoPacks, true, false, nil) {
			if p.NodeCount > 0 {
				out = append(out, p)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

func buildSourcesListPayload(h *runtimeHandle) (sourcesListPayload, error) {
	return buildSourcesListPayloadForScope(h, "project")
}

func buildSourcesListPayloadForScope(h *runtimeHandle, scope string) (sourcesListPayload, error) {
	scope = strings.ToLower(strings.TrimSpace(scope))
	if scope == "" {
		scope = "project"
	}
	globalDir := taijicfg.GlobalSourcesDir()
	if scope == "global" {
		gSvc := resolveGlobalSourcesService(h)
		payload := sourcesListPayload{
			Scope:            "global",
			IsNotebook:       false,
			Sources:          []sources.Source{},
			GlobalSources:    []sources.Source{},
			MaxPinnedChars:   12000,
			ProjectPacks:     []packInfo{},
			GlobalPacks:      []packInfo{},
			GlobalSourcesDir: globalDir,
		}
		if gSvc != nil {
			raw := gSvc.ListAll()
			for i := range raw {
				raw[i].Scope = "global"
			}
			payload.Sources = raw
			pinnedChars, maxPinned := gSvc.PinnedBudget()
			payload.PinnedChars = pinnedChars
			payload.MaxPinnedChars = maxPinned
		}
		if gp, _, gpDir := listGlobalPacksForConfig(nil); gp != nil {
			payload.GlobalPacks = gp
			payload.GlobalPacksDir = gpDir
		} else {
			payload.GlobalPacksDir = taijicfg.GlobalPacksDir()
		}
		return payload, nil
	}

	svc, isNB, err := resolveHandleSources(h)
	if err != nil {
		return sourcesListPayload{}, err
	}
	payload := sourcesListPayload{
		Scope:            "project",
		IsNotebook:       isNB,
		Sources:          []sources.Source{},
		GlobalSources:    []sources.Source{},
		MaxPinnedChars:   12000,
		ProjectPacks:     []packInfo{},
		GlobalPacks:      []packInfo{},
		GlobalSourcesDir: globalDir,
	}
	if !isNB {
		if gSvc := resolveGlobalSourcesService(h); gSvc != nil {
			raw := gSvc.ListAll()
			for i := range raw {
				raw[i].Scope = "global"
				raw[i].GlobalMode = raw[i].Mode
			}
			payload.GlobalSources = raw
			pinnedChars, maxPinned := gSvc.PinnedBudget()
			payload.PinnedChars = pinnedChars
			payload.MaxPinnedChars = maxPinned
		}
		return payload, nil
	}
	if svc != nil {
		list := svc.ListAll()
		for i := range list {
			list[i].Scope = "project"
		}
		if list != nil {
			payload.Sources = list
		}
		if gv := svc.ListGlobalWithOverrides(); gv != nil {
			payload.GlobalSources = gv
		}
		pinnedChars, maxPinned := svc.PinnedBudget()
		payload.PinnedChars = pinnedChars
		payload.MaxPinnedChars = maxPinned
	}
	if pp := listProjectPacksForConfig(h.cfg); pp != nil {
		payload.ProjectPacks = pp
	}
	gp, explicit, gpDir := listGlobalPacksForConfig(h.cfg)
	if gp != nil {
		payload.GlobalPacks = gp
	}
	payload.GlobalPacksOptInExplicit = explicit
	payload.GlobalPacksDir = gpDir
	return payload, nil
}

func countPreviewLines(text string) int {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	if text == "" {
		return 0
	}
	parts := strings.Split(text, "\n")
	if len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return len(parts)
}

func pathWithinDir(target, root string) bool {
	if target == "" || root == "" {
		return false
	}
	canonTarget := rag.CanonicalPath(target)
	canonRoot := rag.CanonicalPath(root)
	if canonTarget == "" || canonRoot == "" {
		return false
	}
	rel, err := filepath.Rel(canonRoot, canonTarget)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func readTextPreviewForHandle(h *runtimeHandle, kind, idOrPath string) (sources.SourcePreview, error) {
	if h == nil || h.cfg == nil {
		return sources.SourcePreview{}, fmt.Errorf("no active project")
	}
	kind = strings.ToLower(strings.TrimSpace(kind))
	target := strings.TrimSpace(idOrPath)
	if target == "" {
		return sources.SourcePreview{}, fmt.Errorf("target is required")
	}
	switch kind {
	case "global_source":
		gSvc := resolveGlobalSourcesService(h)
		if gSvc == nil {
			return sources.SourcePreview{}, fmt.Errorf("global sources directory unavailable")
		}
		return gSvc.PreviewSource(target, maxPreviewChars)
	case "source":
		svc, isNB, err := resolveHandleSources(h)
		if err != nil {
			return sources.SourcePreview{}, err
		}
		if svc == nil {
			return sources.SourcePreview{}, fmt.Errorf("sources service unavailable")
		}
		if !isNB {
			prev, err := svc.PreviewSource(target, maxPreviewChars)
			if err != nil {
				return sources.SourcePreview{}, err
			}
			prev.ReadOnly = true
			return prev, nil
		}
		return svc.PreviewSource(target, maxPreviewChars)
	case "pack":
		allowedRoots := []struct {
			dir      string
			readOnly bool
		}{
			{dir: taijicfg.ProjectPacksDir(h.cfg.Root), readOnly: false},
			{dir: taijicfg.GlobalPacksDir(), readOnly: false},
		}
		for _, repo := range h.cfg.Repos {
			if !repo.IsEnabled() || strings.TrimSpace(repo.Path) == "" {
				continue
			}
			allowedRoots = append(allowedRoots, struct {
				dir      string
				readOnly bool
			}{dir: filepath.Join(repo.Path, ".taiji", "packs"), readOnly: true})
		}
		matched := false
		readOnly := false
		for _, ar := range allowedRoots {
			if pathWithinDir(target, ar.dir) {
				matched = true
				readOnly = ar.readOnly
				break
			}
		}
		if !matched {
			return sources.SourcePreview{}, fmt.Errorf("path is outside configured pack directories")
		}
		abs := rag.CanonicalPath(target)
		raw, err := os.ReadFile(abs)
		if err != nil {
			return sources.SourcePreview{}, err
		}
		text := string(raw)
		totalLen := len(text)
		truncated := false
		if totalLen > maxPreviewChars {
			text = text[:maxPreviewChars] + fmt.Sprintf("\n\n[preview truncated: showing %d of %d chars]", maxPreviewChars, totalLen)
			truncated = true
		}
		lines := countPreviewLines(string(raw))
		inj := "keyword"
		title := filepath.Base(abs)
		if meta, _, pErr := packs.ParseDocument(string(raw)); pErr == nil {
			if strings.TrimSpace(meta.Name) != "" {
				title = strings.TrimSpace(meta.Name)
			}
			if meta.Injection != "" {
				inj = string(meta.Injection)
			}
		}
		return sources.SourcePreview{
			Title:     title,
			AbsPath:   abs,
			Meta:      fmt.Sprintf("%s · ~%d tok · %d lines", inj, estimatePackTokens(totalLen), lines),
			LineCount: lines,
			Truncated: truncated,
			ReadOnly:  readOnly,
			Extracted: false,
			Content:   text,
		}, nil
	case "file":
		nbDir := taijicfg.ProjectNotebookDir(h.cfg.Root)
		if !pathWithinDir(target, nbDir) {
			return sources.SourcePreview{}, fmt.Errorf("path is outside active project notebook directory")
		}
		abs := rag.CanonicalPath(target)
		raw, err := os.ReadFile(abs)
		if err != nil {
			return sources.SourcePreview{}, err
		}
		text := string(raw)
		totalLen := len(text)
		truncated := false
		if totalLen > maxPreviewChars {
			text = text[:maxPreviewChars] + fmt.Sprintf("\n\n[preview truncated: showing %d of %d chars]", maxPreviewChars, totalLen)
			truncated = true
		}
		lines := countPreviewLines(string(raw))
		return sources.SourcePreview{
			Title:     filepath.Base(abs),
			AbsPath:   abs,
			Meta:      fmt.Sprintf("%d lines · ~%d tok", lines, estimatePackTokens(totalLen)),
			LineCount: lines,
			Truncated: truncated,
			ReadOnly:  false,
			Extracted: false,
			Content:   text,
		}, nil
	default:
		return sources.SourcePreview{}, fmt.Errorf("unsupported preview kind %q", kind)
	}
}

func reloadPacksForHandle(h *runtimeHandle) error {
	if h == nil || h.rt == nil || h.rt.PackIndex == nil {
		return nil
	}
	if err := h.rt.PackIndex.Reload(); err != nil {
		return err
	}
	_ = h.rt.PackIndex.EnsureSemanticIndexed(context.Background())
	return nil
}

func resolveServiceForScope(h *runtimeHandle, scope string) (*sources.Service, bool, error) {
	if strings.EqualFold(strings.TrimSpace(scope), "global") {
		gSvc := resolveGlobalSourcesService(h)
		if gSvc == nil {
			return nil, false, fmt.Errorf("global sources directory unavailable")
		}
		return gSvc, false, nil
	}
	svc, isNB, err := resolveHandleSources(h)
	if err != nil {
		return nil, false, err
	}
	if !isNB || svc == nil {
		return nil, false, fmt.Errorf("sources are only available in notebook projects")
	}
	return svc, true, nil
}

func addSourceForHandle(h *runtimeHandle, filePath, title string) (sources.Source, error) {
	return addSourceForScope(h, "project", filePath, title)
}

func addSourceForScope(h *runtimeHandle, scope, filePath, title string) (sources.Source, error) {
	svc, isNB, err := resolveServiceForScope(h, scope)
	if err != nil {
		return sources.Source{}, err
	}
	path := strings.TrimSpace(filePath)
	if path == "" {
		return sources.Source{}, fmt.Errorf("file_path is required")
	}
	if strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			path = filepath.Join(home, strings.TrimPrefix(path, "~/"))
		}
	}
	src, err := svc.AddSource(context.Background(), path, strings.TrimSpace(title), sources.ModeIdx)
	if err != nil {
		return sources.Source{}, err
	}
	if isNB {
		src.Scope = "project"
	} else {
		src.Scope = "global"
	}
	return src, nil
}

func setSourceModeForHandle(h *runtimeHandle, id, mode string) (sources.Source, error) {
	return setSourceModeForScope(h, "project", id, mode)
}

func setSourceModeForScope(h *runtimeHandle, scope, id, mode string) (sources.Source, error) {
	svc, isNB, err := resolveServiceForScope(h, scope)
	if err != nil {
		return sources.Source{}, err
	}
	id = strings.TrimSpace(id)
	m := strings.ToLower(strings.TrimSpace(mode))
	if !isNB {
		src, err := svc.SetSourceMode(context.Background(), id, m)
		if err == nil {
			src.Scope = "global"
		}
		return src, err
	}
	// Check if ID is a project-local source first.
	for _, local := range svc.ListAll() {
		if local.ID == id {
			src, err := svc.SetSourceMode(context.Background(), id, m)
			if err == nil {
				src.Scope = "project"
			}
			return src, err
		}
	}
	// Otherwise apply/clear a per-project override on a global source.
	if h.cfg.Project.GlobalSourceOverrides == nil {
		h.cfg.Project.GlobalSourceOverrides = map[string]string{}
	}
	if m == "" || m == "inherit" {
		delete(h.cfg.Project.GlobalSourceOverrides, id)
		svc.SetGlobalOverride(id, "")
	} else if m == sources.ModePin || m == sources.ModeIdx || m == sources.ModeOff {
		h.cfg.Project.GlobalSourceOverrides[id] = m
		svc.SetGlobalOverride(id, m)
	} else {
		return sources.Source{}, fmt.Errorf("invalid mode %q (expected inherit, pin, idx, or off)", mode)
	}
	h.cfg.Project = h.cfg.Project.Normalize()
	if err := h.cfg.Save(); err != nil {
		return sources.Source{}, err
	}
	for _, gs := range svc.ListGlobalWithOverrides() {
		if gs.ID == id {
			return gs, nil
		}
	}
	return sources.Source{}, fmt.Errorf("source %q not found", id)
}

func setSourceTitleForHandle(h *runtimeHandle, id, title string) (sources.Source, error) {
	return setSourceTitleForScope(h, "project", id, title)
}

func setSourceTitleForScope(h *runtimeHandle, scope, id, title string) (sources.Source, error) {
	svc, _, err := resolveServiceForScope(h, scope)
	if err != nil {
		return sources.Source{}, err
	}
	return svc.SetSourceTitle(id, title)
}

func removeSourceForHandle(h *runtimeHandle, id string) error {
	return removeSourceForScope(h, "project", id)
}

func removeSourceForScope(h *runtimeHandle, scope, id string) error {
	svc, _, err := resolveServiceForScope(h, scope)
	if err != nil {
		return err
	}
	return svc.RemoveSource(context.Background(), id)
}

func reindexSourceForHandle(h *runtimeHandle, id string) (sources.Source, error) {
	return reindexSourceForScope(h, "project", id)
}

func reindexSourceForScope(h *runtimeHandle, scope, id string) (sources.Source, error) {
	svc, _, err := resolveServiceForScope(h, scope)
	if err != nil {
		return sources.Source{}, err
	}
	return svc.ReindexSource(context.Background(), id)
}

func setGlobalPacksOptInForHandle(h *runtimeHandle, namesJSON string) error {
	if h == nil || h.cfg == nil {
		return fmt.Errorf("no active project")
	}
	if !taijicfg.IsProjectNotebookDir(h.cfg.Root) {
		return fmt.Errorf("global pack opt-in is only available in notebook projects")
	}
	raw := strings.TrimSpace(namesJSON)
	var allow *[]string
	if raw == "" || raw == "null" {
		allow = nil
	} else {
		var list []string
		if err := json.Unmarshal([]byte(raw), &list); err != nil {
			return fmt.Errorf("invalid global packs json: %w", err)
		}
		if list == nil {
			list = []string{}
		}
		allow = &list
	}
	h.cfg.Project.EnabledGlobalPacks = allow
	h.cfg.Project = h.cfg.Project.Normalize()
	if err := h.cfg.Save(); err != nil {
		return err
	}
	if h.rt != nil && h.rt.PackIndex != nil {
		h.rt.PackIndex.SetEnabledGlobalPacks(h.cfg.Project.EnabledGlobalPacks)
	}
	return nil
}

func lookupHandle(handle C.uint64_t) *runtimeHandle {
	handlesMu.Lock()
	h := handles[uint64(handle)]
	handlesMu.Unlock()
	return h
}

func setCError(errorOut **C.char, err error) {
	if errorOut != nil && err != nil {
		*errorOut = C.CString(err.Error())
	}
}

func marshalToCString(v any, errorOut **C.char) *C.char {
	data, err := json.Marshal(v)
	if err != nil {
		setCError(errorOut, err)
		return nil
	}
	return C.CString(string(data))
}

//export taiji_sources_list
func taiji_sources_list(handle C.uint64_t) *C.char {
	h := lookupHandle(handle)
	if h == nil {
		return C.CString(`{"is_notebook":false,"sources":[],"pinned_chars":0,"max_pinned_chars":12000,"project_packs":[],"global_packs":[]}`)
	}
	payload, err := buildSourcesListPayload(h)
	if err != nil {
		return C.CString(`{"is_notebook":false,"sources":[],"pinned_chars":0,"max_pinned_chars":12000,"project_packs":[],"global_packs":[]}`)
	}
	return marshalToCString(payload, nil)
}

//export taiji_source_add
func taiji_source_add(handle C.uint64_t, filePath *C.char, title *C.char, errorOut **C.char) *C.char {
	h := lookupHandle(handle)
	if h == nil {
		setCError(errorOut, fmt.Errorf("invalid taiji handle"))
		return nil
	}
	src, err := addSourceForHandle(h, C.GoString(filePath), C.GoString(title))
	if err != nil {
		setCError(errorOut, err)
		return nil
	}
	return marshalToCString(src, errorOut)
}

//export taiji_source_set_mode
func taiji_source_set_mode(handle C.uint64_t, id *C.char, mode *C.char, errorOut **C.char) *C.char {
	h := lookupHandle(handle)
	if h == nil {
		setCError(errorOut, fmt.Errorf("invalid taiji handle"))
		return nil
	}
	src, err := setSourceModeForHandle(h, C.GoString(id), C.GoString(mode))
	if err != nil {
		setCError(errorOut, err)
		return nil
	}
	return marshalToCString(src, errorOut)
}

//export taiji_source_set_title
func taiji_source_set_title(handle C.uint64_t, id *C.char, title *C.char, errorOut **C.char) *C.char {
	h := lookupHandle(handle)
	if h == nil {
		setCError(errorOut, fmt.Errorf("invalid taiji handle"))
		return nil
	}
	src, err := setSourceTitleForHandle(h, C.GoString(id), C.GoString(title))
	if err != nil {
		setCError(errorOut, err)
		return nil
	}
	return marshalToCString(src, errorOut)
}

//export taiji_source_remove
func taiji_source_remove(handle C.uint64_t, id *C.char, errorOut **C.char) C.int {
	h := lookupHandle(handle)
	if h == nil {
		setCError(errorOut, fmt.Errorf("invalid taiji handle"))
		return 0
	}
	if err := removeSourceForHandle(h, C.GoString(id)); err != nil {
		setCError(errorOut, err)
		return 0
	}
	return 1
}

//export taiji_source_reindex
func taiji_source_reindex(handle C.uint64_t, id *C.char, errorOut **C.char) *C.char {
	h := lookupHandle(handle)
	if h == nil {
		setCError(errorOut, fmt.Errorf("invalid taiji handle"))
		return nil
	}
	src, err := reindexSourceForHandle(h, C.GoString(id))
	if err != nil {
		setCError(errorOut, err)
		return nil
	}
	return marshalToCString(src, errorOut)
}

//export taiji_project_set_global_packs
func taiji_project_set_global_packs(handle C.uint64_t, namesJSON *C.char, errorOut **C.char) C.int {
	h := lookupHandle(handle)
	if h == nil {
		setCError(errorOut, fmt.Errorf("invalid taiji handle"))
		return 0
	}
	if err := setGlobalPacksOptInForHandle(h, C.GoString(namesJSON)); err != nil {
		setCError(errorOut, err)
		return 0
	}
	return 1
}

//export taiji_read_text_preview
func taiji_read_text_preview(handle C.uint64_t, kind *C.char, idOrPath *C.char, errorOut **C.char) *C.char {
	h := lookupHandle(handle)
	if h == nil {
		setCError(errorOut, fmt.Errorf("invalid taiji handle"))
		return nil
	}
	prev, err := readTextPreviewForHandle(h, C.GoString(kind), C.GoString(idOrPath))
	if err != nil {
		setCError(errorOut, err)
		return nil
	}
	return marshalToCString(prev, errorOut)
}

//export taiji_sources_list_scope
func taiji_sources_list_scope(handle C.uint64_t, scope *C.char) *C.char {
	h := lookupHandle(handle)
	if h == nil {
		return C.CString(`{"is_notebook":false,"sources":[],"global_sources":[],"pinned_chars":0,"max_pinned_chars":12000,"project_packs":[],"global_packs":[]}`)
	}
	payload, err := buildSourcesListPayloadForScope(h, C.GoString(scope))
	if err != nil {
		return C.CString(`{"is_notebook":false,"sources":[],"global_sources":[],"pinned_chars":0,"max_pinned_chars":12000,"project_packs":[],"global_packs":[]}`)
	}
	return marshalToCString(payload, nil)
}

//export taiji_source_add_scope
func taiji_source_add_scope(handle C.uint64_t, scope *C.char, filePath *C.char, title *C.char, errorOut **C.char) *C.char {
	h := lookupHandle(handle)
	if h == nil {
		setCError(errorOut, fmt.Errorf("invalid taiji handle"))
		return nil
	}
	src, err := addSourceForScope(h, C.GoString(scope), C.GoString(filePath), C.GoString(title))
	if err != nil {
		setCError(errorOut, err)
		return nil
	}
	return marshalToCString(src, errorOut)
}

//export taiji_source_set_mode_scope
func taiji_source_set_mode_scope(handle C.uint64_t, scope *C.char, id *C.char, mode *C.char, errorOut **C.char) *C.char {
	h := lookupHandle(handle)
	if h == nil {
		setCError(errorOut, fmt.Errorf("invalid taiji handle"))
		return nil
	}
	src, err := setSourceModeForScope(h, C.GoString(scope), C.GoString(id), C.GoString(mode))
	if err != nil {
		setCError(errorOut, err)
		return nil
	}
	return marshalToCString(src, errorOut)
}

//export taiji_source_set_title_scope
func taiji_source_set_title_scope(handle C.uint64_t, scope *C.char, id *C.char, title *C.char, errorOut **C.char) *C.char {
	h := lookupHandle(handle)
	if h == nil {
		setCError(errorOut, fmt.Errorf("invalid taiji handle"))
		return nil
	}
	src, err := setSourceTitleForScope(h, C.GoString(scope), C.GoString(id), C.GoString(title))
	if err != nil {
		setCError(errorOut, err)
		return nil
	}
	return marshalToCString(src, errorOut)
}

//export taiji_source_remove_scope
func taiji_source_remove_scope(handle C.uint64_t, scope *C.char, id *C.char, errorOut **C.char) C.int {
	h := lookupHandle(handle)
	if h == nil {
		setCError(errorOut, fmt.Errorf("invalid taiji handle"))
		return 0
	}
	if err := removeSourceForScope(h, C.GoString(scope), C.GoString(id)); err != nil {
		setCError(errorOut, err)
		return 0
	}
	return 1
}

//export taiji_source_reindex_scope
func taiji_source_reindex_scope(handle C.uint64_t, scope *C.char, id *C.char, errorOut **C.char) *C.char {
	h := lookupHandle(handle)
	if h == nil {
		setCError(errorOut, fmt.Errorf("invalid taiji handle"))
		return nil
	}
	src, err := reindexSourceForScope(h, C.GoString(scope), C.GoString(id))
	if err != nil {
		setCError(errorOut, err)
		return nil
	}
	return marshalToCString(src, errorOut)
}

//export taiji_packs_reload
func taiji_packs_reload(handle C.uint64_t, errorOut **C.char) C.int {
	h := lookupHandle(handle)
	if h == nil {
		setCError(errorOut, fmt.Errorf("invalid taiji handle"))
		return 0
	}
	if err := reloadPacksForHandle(h); err != nil {
		setCError(errorOut, err)
		return 0
	}
	return 1
}
