package wujiscan

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	wujicfg "github.com/coditary/wuji-core/pkg/config"
)

// PluginMeta describes a Wuji driver discovered from its reqpack.lua manifest.
type PluginMeta struct {
	ID           string
	Dir          string
	BinaryPath   string
	Built        bool
	Configured   bool
	Capabilities []string
	AudioTasks   []string
	TextInputs   []string
	ModelFormats []string
}

// SupportsTTS reports whether the plugin declares TTS audio generation support.
func (p PluginMeta) SupportsTTS() bool {
	if !containsFold(p.Capabilities, "audio") {
		return false
	}
	if len(p.AudioTasks) == 0 {
		return true
	}
	return containsFold(p.AudioTasks, "text-to-speech")
}

// SupportsSTT reports whether the plugin declares audio-input text transcription support.
func (p PluginMeta) SupportsSTT() bool {
	return containsFold(p.Capabilities, "text") && containsFold(p.TextInputs, "audio")
}

// Ready reports whether the plugin can be started/called (has a binary or is configured in Wuji).
func (p PluginMeta) Ready() bool {
	return p.Configured || p.Built
}

// DisplayLabel returns a clean human-readable label derived from discovered metadata.
func (p PluginMeta) DisplayLabel() string {
	switch {
	case p.Configured:
		return p.ID + " (configured)"
	case p.Built:
		return p.ID + " (built)"
	default:
		return p.ID + " (not built)"
	}
}

var (
	reLuaList = map[string]*regexp.Regexp{
		"capabilities": regexp.MustCompile(`capabilities\s*=\s*\{([^}]*)\}`),
		"audio_tasks":  regexp.MustCompile(`audio_tasks\s*=\s*\{([^}]*)\}`),
		"text_inputs":  regexp.MustCompile(`text_inputs\s*=\s*\{([^}]*)\}`),
		"model_formats": regexp.MustCompile(`model_formats\s*=\s*\{([^}]*)\}`),
	}
	reLuaString = regexp.MustCompile(`"([^"]+)"|'([^']+)'`)
)

// ParseReqpack extracts driver capabilities and tasks from a reqpack.lua file.
func ParseReqpack(path string) (PluginMeta, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return PluginMeta{}, false
	}
	text := string(raw)
	if !strings.Contains(text, "driver") {
		return PluginMeta{}, false
	}
	dir := filepath.Dir(path)
	id := filepath.Base(dir)
	meta := PluginMeta{
		ID:           id,
		Dir:          dir,
		Capabilities: extractLuaList(text, "capabilities"),
		AudioTasks:   extractLuaList(text, "audio_tasks"),
		TextInputs:   extractLuaList(text, "text_inputs"),
		ModelFormats: extractLuaList(text, "model_formats"),
	}
	if len(meta.Capabilities) == 0 {
		return PluginMeta{}, false
	}
	bin := filepath.Join(dir, "bin", "wuji-driver-"+id)
	if st, err := os.Stat(bin); err == nil && !st.IsDir() {
		meta.BinaryPath = bin
		meta.Built = true
	}
	return meta, true
}

func extractLuaList(text, key string) []string {
	re := reLuaList[key]
	if re == nil {
		return nil
	}
	m := re.FindStringSubmatch(text)
	if len(m) < 2 {
		return nil
	}
	matches := reLuaString.FindAllStringSubmatch(m[1], -1)
	if len(matches) == 0 {
		return nil
	}
	out := make([]string, 0, len(matches))
	for _, sm := range matches {
		val := strings.TrimSpace(sm[1])
		if val == "" {
			val = strings.TrimSpace(sm[2])
		}
		if val != "" {
			out = append(out, val)
		}
	}
	return out
}

// DiscoverPluginDirs finds Wuji plugin directories automatically from env,
// configured driver binaries, and workspace paths.
func DiscoverPluginDirs(taijiRoot, wujiRoot string, wcfg *wujicfg.Config) []string {
	seen := map[string]struct{}{}
	var out []string
	add := func(dir string) {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			return
		}
		if abs, err := filepath.Abs(dir); err == nil {
			dir = abs
		}
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			dir = resolved
		}
		st, err := os.Stat(dir)
		if err != nil || !st.IsDir() {
			return
		}
		if _, ok := seen[dir]; ok {
			return
		}
		seen[dir] = struct{}{}
		out = append(out, dir)
	}

	if env := strings.TrimSpace(os.Getenv("WUJI_PLUGINS_DIR")); env != "" {
		add(env)
		add(filepath.Join(env, "wuji"))
	}
	if wcfg != nil {
		inferFromBin := func(bin string) {
			bin = strings.TrimSpace(bin)
			if bin == "" || !filepath.IsAbs(bin) {
				return
			}
			// .../<plugins>/wuji/<driver>/bin/wuji-driver-<driver> -> .../<plugins>/wuji
			candidate := filepath.Clean(filepath.Join(filepath.Dir(bin), "..", ".."))
			add(candidate)
		}
		if wcfg.Drivers.Llama != nil {
			inferFromBin(wcfg.Drivers.Llama.DriverBin)
		}
		if wcfg.Drivers.VLLM != nil {
			inferFromBin(wcfg.Drivers.VLLM.DriverBin)
		}
		if wcfg.Drivers.A1111 != nil {
			inferFromBin(wcfg.Drivers.A1111.DriverBin)
		}
		for _, sec := range wcfg.Drivers.Registry {
			inferFromBin(sec.DriverBin)
		}
	}
	if taijiRoot != "" {
		add(filepath.Join(taijiRoot, "wuji-plugins", "wuji"))
		add(filepath.Join(taijiRoot, "plugins", "wuji"))
		add(filepath.Join(taijiRoot, "..", "plugins", "wuji"))
	}
	if wujiRoot != "" {
		add(filepath.Join(wujiRoot, ".local", "share", "wuji", "plugins", "wuji"))
		add(filepath.Join(wujiRoot, ".wuji", "plugins", "wuji"))
	}
	return out
}

// ScanPlugins discovers all Wuji plugins across pluginDirs and annotates those
// configured in wcfg.
func ScanPlugins(taijiRoot, wujiRoot string, wcfg *wujicfg.Config) []PluginMeta {
	configured := configuredDriverSet(wcfg)
	byID := map[string]PluginMeta{}

	for _, root := range DiscoverPluginDirs(taijiRoot, wujiRoot, wcfg) {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
				continue
			}
			manifest := filepath.Join(root, entry.Name(), "reqpack.lua")
			meta, ok := ParseReqpack(manifest)
			if !ok {
				continue
			}
			if strings.EqualFold(meta.ID, "dummy") {
				continue
			}
			if _, isCfg := configured[meta.ID]; isCfg {
				meta.Configured = true
			}
			if existing, exists := byID[meta.ID]; exists {
				if !existing.Built && meta.Built {
					byID[meta.ID] = meta
				}
				continue
			}
			byID[meta.ID] = meta
		}
	}

	out := make([]PluginMeta, 0, len(byID))
	for _, meta := range byID {
		out = append(out, meta)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Ready() != out[j].Ready() {
			return out[i].Ready()
		}
		if out[i].Configured != out[j].Configured {
			return out[i].Configured
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// ScanTTSPlugins returns all discovered plugins declaring TTS capability.
func ScanTTSPlugins(taijiRoot, wujiRoot string, wcfg *wujicfg.Config) []PluginMeta {
	var out []PluginMeta
	for _, p := range ScanPlugins(taijiRoot, wujiRoot, wcfg) {
		if p.SupportsTTS() {
			out = append(out, p)
		}
	}
	return out
}

// ScanSTTPlugins returns all discovered plugins declaring audio-input STT capability.
func ScanSTTPlugins(taijiRoot, wujiRoot string, wcfg *wujicfg.Config) []PluginMeta {
	var out []PluginMeta
	for _, p := range ScanPlugins(taijiRoot, wujiRoot, wcfg) {
		if p.SupportsSTT() {
			out = append(out, p)
		}
	}
	return out
}

func configuredDriverSet(wcfg *wujicfg.Config) map[string]struct{} {
	out := map[string]struct{}{}
	if wcfg == nil {
		return out
	}
	add := func(id, bin string) {
		id = strings.TrimSpace(id)
		if id != "" && strings.TrimSpace(bin) != "" {
			out[id] = struct{}{}
		}
	}
	if wcfg.Drivers.Llama != nil {
		add("llama", wcfg.Drivers.Llama.DriverBin)
	}
	if wcfg.Drivers.VLLM != nil {
		add("vllm", wcfg.Drivers.VLLM.DriverBin)
	}
	if wcfg.Drivers.A1111 != nil {
		add("a1111", wcfg.Drivers.A1111.DriverBin)
	}
	for id, sec := range wcfg.Drivers.Registry {
		add(id, sec.DriverBin)
	}
	return out
}

func containsFold(list []string, target string) bool {
	for _, item := range list {
		if strings.EqualFold(strings.TrimSpace(item), target) {
			return true
		}
	}
	return false
}

// ListModelFiles returns model filenames found inside modelsDir (up to 2 levels deep)
// matching any extension in exts, skipping hidden files.
func ListModelFiles(modelsDir string, exts map[string]struct{}) []string {
	modelsDir = strings.TrimSpace(modelsDir)
	if modelsDir == "" {
		return nil
	}
	seen := map[string]struct{}{}
	walk := func(dir string, depth int) {}
	walk = func(dir string, depth int) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, entry := range entries {
			name := entry.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			full := filepath.Join(dir, name)
			if entry.IsDir() {
				if depth < 2 {
					walk(full, depth+1)
				}
				continue
			}
			ext := strings.ToLower(filepath.Ext(name))
			if _, ok := exts[ext]; !ok {
				continue
			}
			if rel, err := filepath.Rel(modelsDir, full); err == nil {
				seen[filepath.ToSlash(rel)] = struct{}{}
			} else {
				seen[name] = struct{}{}
			}
		}
	}
	walk(modelsDir, 0)
	if len(seen) == 0 {
		return nil
	}
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}
