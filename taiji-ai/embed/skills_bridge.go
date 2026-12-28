package main

/*
#include <stdint.h>
#include <stdlib.h>
*/
import "C"

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"unsafe"

	"github.com/coditary/taiji/internal/skills"
)

type skillCatalogEntry struct {
	Name                   string                 `json:"name"`
	Description            string                 `json:"description"`
	Scope                  string                 `json:"scope"`
	BodyTokens             int                    `json:"body_tokens"`
	Path                   string                 `json:"path"`
	Body                   string                 `json:"body"`
	RequiredTools          []string               `json:"required_tools"`
	BundledFiles           []string               `json:"bundled_files"`
	DefaultDecision        string                 `json:"default_decision,omitempty"`
	DisableModelInvocation bool                   `json:"disable_model_invocation"`
	Pinned                 bool                   `json:"pinned"`
	Disabled               bool                   `json:"disabled"`
	Active                 bool                   `json:"active"`
	Warnings               []string               `json:"warnings"`
	Shadowed               []skills.ShadowedEntry `json:"shadowed"`
}

type skillCatalogResponse struct {
	Skills        []skillCatalogEntry `json:"skills"`
	Errors        []skills.LoadError  `json:"errors"`
	LoadedCount   int                 `json:"loaded_count"`
	PinnedCount   int                 `json:"pinned_count"`
	DisabledCount int                 `json:"disabled_count"`
}

type skillReloadResponse struct {
	Loaded        int      `json:"loaded"`
	Added         int      `json:"added"`
	Updated       int      `json:"updated"`
	Removed       int      `json:"removed"`
	Errors        int      `json:"errors"`
	ErrorMessages []string `json:"error_messages"`
}

func parseManualSkillCommand(raw string) (name string, prompt string, ok bool) {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "/skills") {
		return "", "", false
	}
	if len(trimmed) == len("/skills") {
		return "", "", false
	}
	next := trimmed[len("/skills")]
	if next != ' ' && next != '\t' {
		return "", "", false
	}
	rest := strings.TrimSpace(trimmed[len("/skills"):])
	if rest == "" {
		return "", "", false
	}
	fields := strings.SplitN(rest, " ", 2)
	name = strings.TrimSpace(fields[0])
	if name == "" || skills.IsReservedName(name) {
		return "", "", false
	}
	if len(fields) > 1 {
		prompt = strings.TrimSpace(fields[1])
	}
	return name, prompt, true
}

func buildSkillsCatalogJSON(h *runtimeHandle) string {
	resp := skillCatalogResponse{
		Skills: []skillCatalogEntry{},
		Errors: []skills.LoadError{},
	}
	if h == nil {
		b, _ := json.Marshal(resp)
		return string(b)
	}
	rt, rtErr := h.getRuntime()
	if rtErr != nil || rt == nil || rt.Skills == nil {
		b, _ := json.Marshal(resp)
		return string(b)
	}
	report, err := rt.Skills.LoadReport()
	if err != nil {
		resp.Errors = append(resp.Errors, skills.LoadError{Error: err.Error()})
		b, _ := json.Marshal(resp)
		return string(b)
	}

	activeList := activeSkillsList(h)
	activeSet := map[string]bool{}
	for _, n := range activeList {
		activeSet[strings.ToLower(strings.TrimSpace(n))] = true
	}

	h.mu.Lock()
	sess := h.session
	h.mu.Unlock()

	for _, sk := range report.Skills {
		key := strings.ToLower(strings.TrimSpace(sk.Name))
		pinned := sess != nil && sess.IsSkillPinned(sk.Name)
		disabled := sess != nil && sess.IsSkillDisabled(sk.Name)
		if pinned {
			resp.PinnedCount++
		}
		if disabled {
			resp.DisabledCount++
		}
		reqTools := sk.RequiredTools
		if reqTools == nil {
			reqTools = []string{}
		}
		bundled := sk.BundledFiles
		if bundled == nil {
			bundled = []string{}
		}
		warnings := sk.Warnings
		if warnings == nil {
			warnings = []string{}
		}
		shadowed := sk.Shadowed
		if shadowed == nil {
			shadowed = []skills.ShadowedEntry{}
		}
		resp.Skills = append(resp.Skills, skillCatalogEntry{
			Name:                   sk.Name,
			Description:            sk.Description,
			Scope:                  sk.Scope,
			BodyTokens:             sk.BodyTokens,
			Path:                   sk.Path,
			Body:                   sk.Body,
			RequiredTools:          reqTools,
			BundledFiles:           bundled,
			DefaultDecision:        sk.DefaultDecision,
			DisableModelInvocation: sk.DisableModelInvocation,
			Pinned:                 pinned,
			Disabled:               disabled,
			Active:                 activeSet[key],
			Warnings:               warnings,
			Shadowed:               shadowed,
		})
	}
	scopeRank := func(scope string) int {
		switch scope {
		case skills.ScopeProject:
			return 0
		case skills.ScopeUser:
			return 1
		case skills.ScopeGlobal:
			return 2
		default:
			return 3
		}
	}
	sort.Slice(resp.Skills, func(i, j int) bool {
		if resp.Skills[i].Pinned != resp.Skills[j].Pinned {
			return resp.Skills[i].Pinned
		}
		if scopeRank(resp.Skills[i].Scope) != scopeRank(resp.Skills[j].Scope) {
			return scopeRank(resp.Skills[i].Scope) < scopeRank(resp.Skills[j].Scope)
		}
		return strings.ToLower(resp.Skills[i].Name) < strings.ToLower(resp.Skills[j].Name)
	})
	resp.LoadedCount = len(resp.Skills)
	if len(report.Errors) > 0 {
		resp.Errors = report.Errors
	}
	b, _ := json.Marshal(resp)
	return string(b)
}

func reloadSkillsJSON(h *runtimeHandle) string {
	resp := skillReloadResponse{ErrorMessages: []string{}}
	if h == nil {
		resp.ErrorMessages = append(resp.ErrorMessages, "no active handle")
		resp.Errors = 1
		b, _ := json.Marshal(resp)
		return string(b)
	}
	rt, rtErr := h.getRuntime()
	if rtErr != nil || rt == nil || rt.Skills == nil {
		msg := "skills loader unavailable"
		if rtErr != nil {
			msg = rtErr.Error()
		}
		resp.ErrorMessages = append(resp.ErrorMessages, msg)
		resp.Errors = 1
		b, _ := json.Marshal(resp)
		return string(b)
	}
	report, err := rt.Skills.Reload()
	if err != nil {
		resp.ErrorMessages = append(resp.ErrorMessages, err.Error())
		resp.Errors = 1
		b, _ := json.Marshal(resp)
		return string(b)
	}
	resp.Loaded = len(report.Skills)
	resp.Added = report.AddedCount
	resp.Updated = report.UpdatedCount
	resp.Removed = report.RemovedCount
	resp.Errors = len(report.Errors)
	for _, e := range report.Errors {
		resp.ErrorMessages = append(resp.ErrorMessages, e.Name+": "+e.Error)
	}
	b, _ := json.Marshal(resp)
	return string(b)
}

func setSkillPinned(h *runtimeHandle, name string, pinned bool) error {
	if h == nil {
		return errors.New("no active handle")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("skill name is required")
	}
	h.mu.Lock()
	sess := h.session
	if sess == nil {
		h.mu.Unlock()
		return errors.New("no active session")
	}
	changed := sess.SetSkillPinned(name, pinned)
	h.mu.Unlock()
	if changed {
		return sess.Save()
	}
	return nil
}

func setSkillDisabled(h *runtimeHandle, name string, disabled bool) error {
	if h == nil {
		return errors.New("no active handle")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("skill name is required")
	}
	h.mu.Lock()
	sess := h.session
	if sess == nil {
		h.mu.Unlock()
		return errors.New("no active session")
	}
	changed := sess.SetSkillDisabled(name, disabled)
	h.mu.Unlock()
	if changed {
		return sess.Save()
	}
	return nil
}

//export taiji_skills_catalog_json
func taiji_skills_catalog_json(handle C.uint64_t) *C.char {
	handlesMu.Lock()
	h, _ := handles[uint64(handle)]
	handlesMu.Unlock()
	return C.CString(buildSkillsCatalogJSON(h))
}

//export taiji_skills_reload_json
func taiji_skills_reload_json(handle C.uint64_t) *C.char {
	handlesMu.Lock()
	h, _ := handles[uint64(handle)]
	handlesMu.Unlock()
	return C.CString(reloadSkillsJSON(h))
}

//export taiji_skill_set_pinned
func taiji_skill_set_pinned(handle C.uint64_t, name *C.char, pinned C.int, errorOut **C.char) C.int {
	handlesMu.Lock()
	h, _ := handles[uint64(handle)]
	handlesMu.Unlock()
	if err := setSkillPinned(h, C.GoString(name), pinned != 0); err != nil {
		if errorOut != nil {
			*errorOut = C.CString(err.Error())
		}
		return 0
	}
	return 1
}

//export taiji_skill_set_disabled
func taiji_skill_set_disabled(handle C.uint64_t, name *C.char, disabled C.int, errorOut **C.char) C.int {
	handlesMu.Lock()
	h, _ := handles[uint64(handle)]
	handlesMu.Unlock()
	if err := setSkillDisabled(h, C.GoString(name), disabled != 0); err != nil {
		if errorOut != nil {
			*errorOut = C.CString(err.Error())
		}
		return 0
	}
	return 1
}

// Ensure unsafe stays unused-free if removed later.
var _ = unsafe.Pointer(nil)
