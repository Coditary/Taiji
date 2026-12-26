package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

const sidebarOrderFile = "sidebar_order.json"

// DefaultSidebarSections defines the default top-to-bottom order of left sidebar sections.
func DefaultSidebarSections() []string {
	return []string{"chats", "folders", "projects"}
}

// SidebarOrder persists user-arranged section order and per-group session order.
type SidebarOrder struct {
	Sections     []string            `json:"sections,omitempty"`
	SessionOrder map[string][]string `json:"session_order,omitempty"`
}

func sidebarOrderPath() string {
	dir := GlobalConfigDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, sidebarOrderFile)
}

// NormalizeSidebarSections returns a deduplicated permutation of chats, folders, projects.
func NormalizeSidebarSections(in []string) []string {
	valid := map[string]bool{
		"chats":    true,
		"folders":  true,
		"projects": true,
	}
	seen := map[string]bool{}
	out := make([]string, 0, 3)
	for _, raw := range in {
		key := strings.ToLower(strings.TrimSpace(raw))
		if !valid[key] || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, key)
	}
	for _, def := range DefaultSidebarSections() {
		if !seen[def] {
			seen[def] = true
			out = append(out, def)
		}
	}
	return out
}

// LoadSidebarOrder reads sidebar_order.json, falling back to defaults when missing or invalid.
func LoadSidebarOrder() SidebarOrder {
	order := SidebarOrder{
		Sections:     DefaultSidebarSections(),
		SessionOrder: map[string][]string{},
	}
	path := sidebarOrderPath()
	if path == "" {
		return order
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return order
	}
	var loaded SidebarOrder
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return order
	}
	order.Sections = NormalizeSidebarSections(loaded.Sections)
	if loaded.SessionOrder != nil {
		order.SessionOrder = loaded.SessionOrder
	}
	return order
}

// SaveSidebarOrder persists sidebar_order.json.
func SaveSidebarOrder(order SidebarOrder) error {
	path := sidebarOrderPath()
	if path == "" {
		return nil
	}
	order.Sections = NormalizeSidebarSections(order.Sections)
	if order.SessionOrder == nil {
		order.SessionOrder = map[string][]string{}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(order, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}

// RemoveSidebarOrderKey deletes any saved session order entry for orderKey.
func RemoveSidebarOrderKey(orderKey string) error {
	key := strings.TrimSpace(orderKey)
	if key == "" {
		return nil
	}
	order := LoadSidebarOrder()
	if len(order.SessionOrder) == 0 {
		return nil
	}
	cleanKey := cleanProjectRoot(key)
	changed := false
	if _, ok := order.SessionOrder[key]; ok {
		delete(order.SessionOrder, key)
		changed = true
	}
	if cleanKey != "" && cleanKey != key {
		if _, ok := order.SessionOrder[cleanKey]; ok {
			delete(order.SessionOrder, cleanKey)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return SaveSidebarOrder(order)
}

// ApplySessionOrder arranges entries using saved ID order for orderKey.
// Any newly created sessions not yet in saved order stay at the top in their existing order.
func ApplySessionOrder(orderKey string, entries []SessionEntry) []SessionEntry {
	if len(entries) <= 1 || strings.TrimSpace(orderKey) == "" {
		return entries
	}
	order := LoadSidebarOrder()
	saved := order.SessionOrder[orderKey]
	if len(saved) == 0 {
		return entries
	}
	byID := make(map[string]SessionEntry, len(entries))
	for _, e := range entries {
		byID[e.ID] = e
	}
	savedSet := make(map[string]struct{}, len(saved))
	for _, id := range saved {
		savedSet[id] = struct{}{}
	}

	out := make([]SessionEntry, 0, len(entries))
	for _, e := range entries {
		if _, ok := savedSet[e.ID]; !ok {
			out = append(out, e)
		}
	}
	for _, id := range saved {
		if e, ok := byID[id]; ok {
			out = append(out, e)
		}
	}
	return out
}

// SetSessionOrder stores the explicit session ID order for orderKey.
func SetSessionOrder(orderKey string, ids []string) error {
	orderKey = strings.TrimSpace(orderKey)
	if orderKey == "" {
		return nil
	}
	order := LoadSidebarOrder()
	if order.SessionOrder == nil {
		order.SessionOrder = map[string][]string{}
	}
	seen := make(map[string]struct{}, len(ids))
	clean := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		clean = append(clean, id)
	}
	if len(clean) == 0 {
		delete(order.SessionOrder, orderKey)
	} else {
		order.SessionOrder[orderKey] = clean
	}
	return SaveSidebarOrder(order)
}
