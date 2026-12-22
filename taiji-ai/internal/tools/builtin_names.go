package tools

import (
	"sort"
	"strings"
)

// ListBuiltinToolNames lists non-namespaced builtin tool names from a registry.
func ListBuiltinToolNames(reg *Registry) []string {
	if reg == nil {
		return nil
	}
	var names []string
	for _, d := range reg.Definitions() {
		name := strings.TrimSpace(d.Name)
		if name == "" {
			continue
		}
		if _, _, ok := SplitNamespaced(name); ok {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}