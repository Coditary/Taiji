package config

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// BuiltInUIThemeIDs are shipped with taiji-tui (stylesheet stems without .theme).
var BuiltInUIThemeIDs = []string{
	"catppuccin_latte",
	"catppuccin_mocha",
	"dark",
	"dracula",
	"everforest_dark",
	"gruvbox_dark",
	"gruvbox_light",
	"high_contrast",
	"nord",
	"one_dark",
	"rose_pine",
	"solarized_dark",
}

// ListUIThemeIDs returns built-in theme ids plus valid *.theme stems from the user themes dir.
func ListUIThemeIDs() []string {
	seen := map[string]struct{}{}
	var out []string
	add := func(id string) {
		id = strings.TrimSpace(id)
		if !ValidThemeID(id) {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	for _, id := range BuiltInUIThemeIDs {
		add(id)
	}
	dir := GlobalUIThemesDir()
	if dir != "" {
		entries, err := os.ReadDir(dir)
		if err == nil {
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				name := e.Name()
				if !strings.HasSuffix(strings.ToLower(name), ".theme") {
					continue
				}
				add(strings.TrimSuffix(name, filepath.Ext(name)))
			}
		}
	}
	sort.Strings(out)
	return out
}