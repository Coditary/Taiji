package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/settings"
	"github.com/coditary/taiji/internal/tools"
)

const (
	// DefaultGroupID is the built-in baseline group assigned to every non-admin user.
	DefaultGroupID = "default_users"
	// minAutoCompactPct prevents non-admins from setting ultra-low values (e.g. 1%)
	// that force an LLM summarization call after every message.
	minAutoCompactPct = 50
)

var (
	errGroupNotFound    = errors.New("group not found")
	errGroupExists      = errors.New("group already exists")
	errGroupBuiltin     = errors.New("built-in default group cannot be deleted")
	errInvalidGroupName = errors.New("group name must be 2-64 characters")
	groupSlugRe         = regexp.MustCompile(`[^a-z0-9_-]+`)
)

// ProjectCapabilities controls project/workspace actions for a group.
type ProjectCapabilities struct {
	Create       bool `json:"create"`
	DeleteOwn    bool `json:"delete_own"`
	ManageShared bool `json:"manage_shared"`
}

// ChatCapabilities controls chat features for a group.
type ChatCapabilities struct {
	UseCouncil       bool `json:"use_council"`
	MaxCouncilActors int  `json:"max_council_actors"`
}

// GroupCapabilities defines what a group can do in the app.
type GroupCapabilities struct {
	Projects ProjectCapabilities `json:"projects"`
	Chats    ChatCapabilities    `json:"chats"`
}

// ResourceRule defines allow/deny lists for a resource category.
type ResourceRule struct {
	Allow []string `json:"allow"`
	Deny  []string `json:"deny"`
}

// ToolResourceRule defines allow/ask/deny lists for built-in tools.
type ToolResourceRule struct {
	Allow []string `json:"allow"`
	Ask   []string `json:"ask"`
	Deny  []string `json:"deny"`
}

// GroupResources defines tool, folder, MCP, skill, and pack permissions.
type GroupResources struct {
	Folders      ResourceRule     `json:"folders"`
	BuiltinTools ToolResourceRule `json:"builtin_tools"`
	MCPServers   ResourceRule     `json:"mcp_servers"`
	SkillsAllow  []string         `json:"skills_allow"`
	PacksAllow   []string         `json:"packs_allow"`
}

// GroupSettingsPolicy defines which Tier 2 settings a group may edit and within what bounds.
type GroupSettingsPolicy struct {
	ProviderAllow           []string `json:"provider_allow"`
	ModelAllow              []string `json:"model_allow"`
	TemplateAllow           []string `json:"template_allow"`
	TemperatureMin          *float64 `json:"temperature_min,omitempty"`
	TemperatureMax          *float64 `json:"temperature_max,omitempty"`
	MaxSteps                int      `json:"max_steps"`
	MaxTokens               int      `json:"max_tokens"`
	MaxContextWindow        int      `json:"max_context_window"`
	MaxAutoCompactPct       int      `json:"max_auto_compact_pct"`
	AllowDisableAutoCompact bool     `json:"allow_disable_auto_compact"`
	MaxSTTSampleRate        int      `json:"max_stt_sample_rate"`
	AllowThinkingLevel      bool     `json:"allow_thinking_level"`
	AllowSystemPromptExtra  bool     `json:"allow_system_prompt_extra"`
	AllowMemoryToggle       bool     `json:"allow_memory_toggle"`
	AllowDecisionsToggle    bool     `json:"allow_decisions_toggle"`
	AllowCouncilToggle      bool     `json:"allow_council_toggle"`
	AllowSTTQuality         bool     `json:"allow_stt_quality"`
}

// GroupRecord is a persisted permission group in web_groups.json.
type GroupRecord struct {
	ID             string              `json:"id"`
	Name           string              `json:"name"`
	Description    string              `json:"description,omitempty"`
	Builtin        bool                `json:"builtin,omitempty"`
	Capabilities   GroupCapabilities   `json:"capabilities"`
	Resources      GroupResources      `json:"resources"`
	SettingsPolicy GroupSettingsPolicy `json:"settings_policy"`
	CreatedAt      time.Time           `json:"created_at"`
	UpdatedAt      time.Time           `json:"updated_at"`
}

// EffectivePolicy is the resolved policy envelope sent to clients and enforced by the backend.
type EffectivePolicy struct {
	IsAdmin        bool                `json:"is_admin"`
	GroupIDs       []string            `json:"group_ids"`
	Capabilities   GroupCapabilities   `json:"capabilities"`
	Resources      GroupResources      `json:"resources"`
	SettingsPolicy GroupSettingsPolicy `json:"settings_policy"`
}

// defaultUsersGroup returns the built-in safe baseline group for non-admin users.
func defaultUsersGroup() GroupRecord {
	now := time.Now().UTC()
	return GroupRecord{
		ID:          DefaultGroupID,
		Name:        "Default Users",
		Description: "Baseline group for standard users: personal UX settings, llama provider models, isolated private chats.",
		Builtin:     true,
		Capabilities: GroupCapabilities{
			Projects: ProjectCapabilities{
				Create:       false,
				DeleteOwn:    false,
				ManageShared: false,
			},
			Chats: ChatCapabilities{
				UseCouncil:       false,
				MaxCouncilActors: 0,
			},
		},
		Resources: GroupResources{
			Folders:      ResourceRule{Allow: []string{}, Deny: []string{}},
			BuiltinTools: ToolResourceRule{Allow: []string{}, Ask: []string{}, Deny: []string{}},
			MCPServers:   ResourceRule{Allow: []string{}, Deny: []string{}},
			SkillsAllow:  []string{},
			PacksAllow:   []string{},
		},
		SettingsPolicy: GroupSettingsPolicy{
			ProviderAllow: []string{"llama"},
			ModelAllow:    []string{"*"},
			TemplateAllow: []string{},
		},
		CreatedAt: now,
		UpdatedAt: now,
	}
}

func normalizeGroupRecord(g *GroupRecord) {
	if g == nil {
		return
	}
	g.Name = strings.TrimSpace(g.Name)
	g.Description = strings.TrimSpace(g.Description)
	g.Resources.Folders.Allow = settings.NormalizeStringList(g.Resources.Folders.Allow)
	g.Resources.Folders.Deny = settings.NormalizeStringList(g.Resources.Folders.Deny)
	g.Resources.BuiltinTools.Allow = settings.NormalizeStringList(g.Resources.BuiltinTools.Allow)
	g.Resources.BuiltinTools.Ask = settings.NormalizeStringList(g.Resources.BuiltinTools.Ask)
	g.Resources.BuiltinTools.Deny = settings.NormalizeStringList(g.Resources.BuiltinTools.Deny)
	g.Resources.MCPServers.Allow = settings.NormalizeStringList(g.Resources.MCPServers.Allow)
	g.Resources.MCPServers.Deny = settings.NormalizeStringList(g.Resources.MCPServers.Deny)
	g.Resources.SkillsAllow = settings.NormalizeStringList(g.Resources.SkillsAllow)
	g.Resources.PacksAllow = settings.NormalizeStringList(g.Resources.PacksAllow)
	g.SettingsPolicy.ProviderAllow = settings.NormalizeStringList(g.SettingsPolicy.ProviderAllow)
	g.SettingsPolicy.ModelAllow = settings.NormalizeStringList(g.SettingsPolicy.ModelAllow)
	g.SettingsPolicy.TemplateAllow = settings.NormalizeStringList(g.SettingsPolicy.TemplateAllow)
	if g.Resources.Folders.Allow == nil {
		g.Resources.Folders.Allow = []string{}
	}
	if g.Resources.Folders.Deny == nil {
		g.Resources.Folders.Deny = []string{}
	}
	if g.Resources.BuiltinTools.Allow == nil {
		g.Resources.BuiltinTools.Allow = []string{}
	}
	if g.Resources.BuiltinTools.Ask == nil {
		g.Resources.BuiltinTools.Ask = []string{}
	}
	if g.Resources.BuiltinTools.Deny == nil {
		g.Resources.BuiltinTools.Deny = []string{}
	}
	if g.Resources.MCPServers.Allow == nil {
		g.Resources.MCPServers.Allow = []string{}
	}
	if g.Resources.MCPServers.Deny == nil {
		g.Resources.MCPServers.Deny = []string{}
	}
	if g.Resources.SkillsAllow == nil {
		g.Resources.SkillsAllow = []string{}
	}
	if g.Resources.PacksAllow == nil {
		g.Resources.PacksAllow = []string{}
	}
	if g.SettingsPolicy.ProviderAllow == nil {
		g.SettingsPolicy.ProviderAllow = []string{}
	}
	if g.SettingsPolicy.ModelAllow == nil {
		g.SettingsPolicy.ModelAllow = []string{}
	}
	if g.SettingsPolicy.TemplateAllow == nil {
		g.SettingsPolicy.TemplateAllow = []string{}
	}
}

func unionStrings(a, b []string) []string {
	seen := make(map[string]struct{}, len(a)+len(b))
	out := make([]string, 0, len(a)+len(b))
	for _, list := range [][]string{a, b} {
		for _, raw := range list {
			item := strings.TrimSpace(raw)
			if item == "" {
				continue
			}
			key := strings.ToLower(item)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, item)
		}
	}
	sort.Strings(out)
	return out
}

func subtractStrings(allow, deny []string) []string {
	if len(allow) == 0 {
		return []string{}
	}
	denySet := make(map[string]struct{}, len(deny))
	for _, d := range deny {
		denySet[strings.ToLower(strings.TrimSpace(d))] = struct{}{}
	}
	out := make([]string, 0, len(allow))
	for _, a := range allow {
		if _, blocked := denySet[strings.ToLower(strings.TrimSpace(a))]; !blocked {
			out = append(out, a)
		}
	}
	return out
}

func containsFold(list []string, target string) bool {
	target = strings.ToLower(strings.TrimSpace(target))
	if target == "" {
		return false
	}
	for _, item := range list {
		if strings.ToLower(strings.TrimSpace(item)) == target {
			return true
		}
	}
	return false
}

// matchesAllowlist checks whether target matches any entry in list (case-insensitive),
// supporting "*" to allow all values and trailing "*" prefix wildcards (e.g. "gemma4:*").
func matchesAllowlist(list []string, target string) bool {
	target = strings.ToLower(strings.TrimSpace(target))
	if target == "" {
		return false
	}
	for _, item := range list {
		pat := strings.ToLower(strings.TrimSpace(item))
		if pat == "" {
			continue
		}
		if pat == "*" || pat == target {
			return true
		}
		if strings.HasSuffix(pat, "*") && strings.HasPrefix(target, strings.TrimSuffix(pat, "*")) {
			return true
		}
	}
	return false
}

// ResolveEffectivePolicy deterministically merges all groups a user belongs to.
// Rules:
// - Admins always get full access.
// - Capabilities & allowlists: union across all groups.
// - Explicit denies: deny always wins over allow, regardless of group order.
// - Numeric caps: highest cap across the user's groups wins.
func ResolveEffectivePolicy(isAdmin bool, groups []GroupRecord) EffectivePolicy {
	if isAdmin {
		return EffectivePolicy{
			IsAdmin:  true,
			GroupIDs: []string{},
			Capabilities: GroupCapabilities{
				Projects: ProjectCapabilities{Create: true, DeleteOwn: true, ManageShared: true},
				Chats:    ChatCapabilities{UseCouncil: true, MaxCouncilActors: 0},
			},
			Resources: GroupResources{
				Folders:      ResourceRule{Allow: []string{}, Deny: []string{}},
				BuiltinTools: ToolResourceRule{Allow: []string{}, Ask: []string{}, Deny: []string{}},
				MCPServers:   ResourceRule{Allow: []string{}, Deny: []string{}},
				SkillsAllow:  []string{},
				PacksAllow:   []string{},
			},
			SettingsPolicy: GroupSettingsPolicy{
				ProviderAllow:           []string{},
				ModelAllow:              []string{},
				TemplateAllow:           []string{},
				AllowThinkingLevel:      true,
				AllowSystemPromptExtra:  true,
				AllowMemoryToggle:       true,
				AllowDecisionsToggle:    true,
				AllowCouncilToggle:      true,
				AllowSTTQuality:         true,
				AllowDisableAutoCompact: true,
			},
		}
	}

	ep := EffectivePolicy{
		IsAdmin:  false,
		GroupIDs: make([]string, 0, len(groups)),
		Resources: GroupResources{
			Folders:      ResourceRule{Allow: []string{}, Deny: []string{}},
			BuiltinTools: ToolResourceRule{Allow: []string{}, Ask: []string{}, Deny: []string{}},
			MCPServers:   ResourceRule{Allow: []string{}, Deny: []string{}},
			SkillsAllow:  []string{},
			PacksAllow:   []string{},
		},
		SettingsPolicy: GroupSettingsPolicy{
			ProviderAllow: []string{"llama"},
			ModelAllow:    []string{"*"},
			TemplateAllow: []string{},
		},
	}

	for _, g := range groups {
		ep.GroupIDs = append(ep.GroupIDs, g.ID)
		// Capabilities: union (OR)
		ep.Capabilities.Projects.Create = ep.Capabilities.Projects.Create || g.Capabilities.Projects.Create
		ep.Capabilities.Projects.DeleteOwn = ep.Capabilities.Projects.DeleteOwn || g.Capabilities.Projects.DeleteOwn
		ep.Capabilities.Projects.ManageShared = ep.Capabilities.Projects.ManageShared || g.Capabilities.Projects.ManageShared
		ep.Capabilities.Chats.UseCouncil = ep.Capabilities.Chats.UseCouncil || g.Capabilities.Chats.UseCouncil
		if g.Capabilities.Chats.MaxCouncilActors > ep.Capabilities.Chats.MaxCouncilActors {
			ep.Capabilities.Chats.MaxCouncilActors = g.Capabilities.Chats.MaxCouncilActors
		}

		// Resources: union allowlists & denylists
		ep.Resources.Folders.Allow = unionStrings(ep.Resources.Folders.Allow, g.Resources.Folders.Allow)
		ep.Resources.Folders.Deny = unionStrings(ep.Resources.Folders.Deny, g.Resources.Folders.Deny)
		ep.Resources.BuiltinTools.Allow = unionStrings(ep.Resources.BuiltinTools.Allow, g.Resources.BuiltinTools.Allow)
		ep.Resources.BuiltinTools.Ask = unionStrings(ep.Resources.BuiltinTools.Ask, g.Resources.BuiltinTools.Ask)
		ep.Resources.BuiltinTools.Deny = unionStrings(ep.Resources.BuiltinTools.Deny, g.Resources.BuiltinTools.Deny)
		ep.Resources.MCPServers.Allow = unionStrings(ep.Resources.MCPServers.Allow, g.Resources.MCPServers.Allow)
		ep.Resources.MCPServers.Deny = unionStrings(ep.Resources.MCPServers.Deny, g.Resources.MCPServers.Deny)
		ep.Resources.SkillsAllow = unionStrings(ep.Resources.SkillsAllow, g.Resources.SkillsAllow)
		ep.Resources.PacksAllow = unionStrings(ep.Resources.PacksAllow, g.Resources.PacksAllow)

		// Settings policy: union allowlists, booleans (OR), highest numeric cap
		sp := g.SettingsPolicy
		ep.SettingsPolicy.ProviderAllow = unionStrings(ep.SettingsPolicy.ProviderAllow, sp.ProviderAllow)
		ep.SettingsPolicy.ModelAllow = unionStrings(ep.SettingsPolicy.ModelAllow, sp.ModelAllow)
		ep.SettingsPolicy.TemplateAllow = unionStrings(ep.SettingsPolicy.TemplateAllow, sp.TemplateAllow)
		ep.SettingsPolicy.AllowThinkingLevel = ep.SettingsPolicy.AllowThinkingLevel || sp.AllowThinkingLevel
		ep.SettingsPolicy.AllowSystemPromptExtra = ep.SettingsPolicy.AllowSystemPromptExtra || sp.AllowSystemPromptExtra
		ep.SettingsPolicy.AllowMemoryToggle = ep.SettingsPolicy.AllowMemoryToggle || sp.AllowMemoryToggle
		ep.SettingsPolicy.AllowDecisionsToggle = ep.SettingsPolicy.AllowDecisionsToggle || sp.AllowDecisionsToggle
		ep.SettingsPolicy.AllowCouncilToggle = ep.SettingsPolicy.AllowCouncilToggle || sp.AllowCouncilToggle
		ep.SettingsPolicy.AllowSTTQuality = ep.SettingsPolicy.AllowSTTQuality || sp.AllowSTTQuality
		ep.SettingsPolicy.AllowDisableAutoCompact = ep.SettingsPolicy.AllowDisableAutoCompact || sp.AllowDisableAutoCompact

		if sp.MaxSteps > ep.SettingsPolicy.MaxSteps {
			ep.SettingsPolicy.MaxSteps = sp.MaxSteps
		}
		if sp.MaxTokens > ep.SettingsPolicy.MaxTokens {
			ep.SettingsPolicy.MaxTokens = sp.MaxTokens
		}
		if sp.MaxContextWindow > ep.SettingsPolicy.MaxContextWindow {
			ep.SettingsPolicy.MaxContextWindow = sp.MaxContextWindow
		}
		if sp.MaxAutoCompactPct > ep.SettingsPolicy.MaxAutoCompactPct {
			ep.SettingsPolicy.MaxAutoCompactPct = sp.MaxAutoCompactPct
		}
		if sp.MaxSTTSampleRate > ep.SettingsPolicy.MaxSTTSampleRate {
			ep.SettingsPolicy.MaxSTTSampleRate = sp.MaxSTTSampleRate
		}
		if sp.TemperatureMin != nil {
			if ep.SettingsPolicy.TemperatureMin == nil || *sp.TemperatureMin < *ep.SettingsPolicy.TemperatureMin {
				v := *sp.TemperatureMin
				ep.SettingsPolicy.TemperatureMin = &v
			}
		}
		if sp.TemperatureMax != nil {
			if ep.SettingsPolicy.TemperatureMax == nil || *sp.TemperatureMax > *ep.SettingsPolicy.TemperatureMax {
				v := *sp.TemperatureMax
				ep.SettingsPolicy.TemperatureMax = &v
			}
		}
	}

	// Enforce: Deny ALWAYS wins over Ask and Allow.
	ep.Resources.Folders.Allow = subtractStrings(ep.Resources.Folders.Allow, ep.Resources.Folders.Deny)
	ep.Resources.MCPServers.Allow = subtractStrings(ep.Resources.MCPServers.Allow, ep.Resources.MCPServers.Deny)
	ep.Resources.BuiltinTools.Ask = subtractStrings(ep.Resources.BuiltinTools.Ask, ep.Resources.BuiltinTools.Deny)
	ep.Resources.BuiltinTools.Allow = subtractStrings(ep.Resources.BuiltinTools.Allow, ep.Resources.BuiltinTools.Deny)
	ep.Resources.BuiltinTools.Allow = subtractStrings(ep.Resources.BuiltinTools.Allow, ep.Resources.BuiltinTools.Ask)

	sort.Strings(ep.GroupIDs)
	return ep
}

// canonicalizePath resolves symlinks (falling back to the nearest existing ancestor
// for paths that don't exist yet) so traversal and symlink escapes cannot bypass folder checks.
func canonicalizePath(raw string) (string, error) {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		return "", errors.New("empty path")
	}
	abs, err := filepath.Abs(filepath.Clean(cleaned))
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err == nil {
		return filepath.Clean(resolved), nil
	}
	// Walk upward until we find an existing ancestor to resolve symlinks on.
	var tail []string
	cur := abs
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(abs), nil
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		if r, err := filepath.EvalSymlinks(parent); err == nil {
			parts := append([]string{r}, tail...)
			return filepath.Clean(filepath.Join(parts...)), nil
		}
		cur = parent
	}
}

func isWithinDir(target, base string) bool {
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// IsFolderAllowed checks whether targetPath is permitted under folders using canonical paths.
// Deny always wins over Allow.
func IsFolderAllowed(targetPath string, folders ResourceRule) bool {
	target, err := canonicalizePath(targetPath)
	if err != nil {
		return false
	}
	for _, d := range folders.Deny {
		if base, err := canonicalizePath(d); err == nil && isWithinDir(target, base) {
			return false
		}
	}
	for _, a := range folders.Allow {
		if base, err := canonicalizePath(a); err == nil && isWithinDir(target, base) {
			return true
		}
	}
	return false
}

// HasAnyHostResources reports whether the policy grants any host tool/MCP/folder access.
func (ep EffectivePolicy) HasAnyHostResources() bool {
	if ep.IsAdmin {
		return true
	}
	return len(ep.Resources.Folders.Allow) > 0 ||
		len(ep.Resources.BuiltinTools.Allow) > 0 ||
		len(ep.Resources.BuiltinTools.Ask) > 0 ||
		len(ep.Resources.MCPServers.Allow) > 0 ||
		len(ep.Resources.SkillsAllow) > 0 ||
		len(ep.Resources.PacksAllow) > 0
}

// --- groupStore (persisted in web_groups.json) ---

type persistedGroupsFile struct {
	Groups []GroupRecord `json:"groups"`
}

type groupStore struct {
	mu       sync.Mutex
	path     string
	groups   map[string]GroupRecord
	lastMod  time.Time
	lastSize int64
}

func defaultGroupsPath(usersPath string) string {
	if strings.TrimSpace(usersPath) != "" {
		return filepath.Join(filepath.Dir(usersPath), "web_groups.json")
	}
	if dir := strings.TrimSpace(taijicfg.GlobalStateDir()); dir != "" {
		return filepath.Join(dir, "web_groups.json")
	}
	return ""
}

func newGroupStore(path string) *groupStore {
	gs := &groupStore{
		path:   strings.TrimSpace(path),
		groups: map[string]GroupRecord{},
	}
	if gs.path != "" {
		gs.loadLocked()
	}
	if _, ok := gs.groups[DefaultGroupID]; !ok {
		gs.groups[DefaultGroupID] = defaultUsersGroup()
	}
	return gs
}

func (gs *groupStore) syncFromDiskLocked() {
	if gs.path == "" {
		return
	}
	st, err := os.Stat(gs.path)
	if err != nil {
		return
	}
	if st.ModTime().Equal(gs.lastMod) && st.Size() == gs.lastSize {
		return
	}
	gs.loadLocked()
}

func (gs *groupStore) loadLocked() {
	st, err := os.Stat(gs.path)
	if err != nil {
		return
	}
	raw, err := os.ReadFile(gs.path)
	if err != nil {
		return
	}
	var f persistedGroupsFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return
	}
	next := make(map[string]GroupRecord, len(f.Groups)+1)
	for _, g := range f.Groups {
		g.ID = strings.TrimSpace(g.ID)
		if g.ID == "" {
			continue
		}
		normalizeGroupRecord(&g)
		if g.ID == DefaultGroupID {
			g.Builtin = true
		}
		next[g.ID] = g
	}
	if _, ok := next[DefaultGroupID]; !ok {
		next[DefaultGroupID] = defaultUsersGroup()
	}
	gs.groups = next
	gs.lastMod = st.ModTime()
	gs.lastSize = st.Size()
}

func (gs *groupStore) saveLocked() error {
	if gs.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(gs.path), 0o700); err != nil {
		return err
	}
	list := make([]GroupRecord, 0, len(gs.groups))
	for _, g := range gs.groups {
		list = append(list, g)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Builtin != list[j].Builtin {
			return list[i].Builtin
		}
		return list[i].ID < list[j].ID
	})
	raw, err := json.MarshalIndent(persistedGroupsFile{Groups: list}, "", "  ")
	if err != nil {
		return err
	}
	tmp := gs.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, gs.path); err != nil {
		return err
	}
	if st, err := os.Stat(gs.path); err == nil {
		gs.lastMod = st.ModTime()
		gs.lastSize = st.Size()
	}
	return nil
}

func (gs *groupStore) List() []GroupRecord {
	gs.mu.Lock()
	defer gs.mu.Unlock()
	gs.syncFromDiskLocked()
	out := make([]GroupRecord, 0, len(gs.groups))
	for _, g := range gs.groups {
		out = append(out, g)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Builtin != out[j].Builtin {
			return out[i].Builtin
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

func (gs *groupStore) Get(id string) (GroupRecord, bool) {
	gs.mu.Lock()
	defer gs.mu.Unlock()
	gs.syncFromDiskLocked()
	g, ok := gs.groups[strings.TrimSpace(id)]
	return g, ok
}

func (gs *groupStore) ResolveByIDs(ids []string) []GroupRecord {
	gs.mu.Lock()
	defer gs.mu.Unlock()
	gs.syncFromDiskLocked()
	if len(ids) == 0 {
		if def, ok := gs.groups[DefaultGroupID]; ok {
			return []GroupRecord{def}
		}
		return nil
	}
	out := make([]GroupRecord, 0, len(ids))
	seen := map[string]struct{}{}
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		if g, ok := gs.groups[id]; ok {
			out = append(out, g)
		}
	}
	if len(out) == 0 {
		if def, ok := gs.groups[DefaultGroupID]; ok {
			return []GroupRecord{def}
		}
	}
	return out
}

func makeGroupID(requestedID, name string) string {
	id := strings.ToLower(strings.TrimSpace(requestedID))
	if id == "" {
		slug := groupSlugRe.ReplaceAllString(strings.ToLower(strings.TrimSpace(name)), "_")
		slug = strings.Trim(slug, "_-")
		if slug == "" {
			slug = randomHex(4)
		}
		id = "grp_" + slug
	}
	return id
}

func (gs *groupStore) Create(rec GroupRecord) (GroupRecord, error) {
	normalizeGroupRecord(&rec)
	if len(rec.Name) < 2 || len(rec.Name) > 64 {
		return GroupRecord{}, errInvalidGroupName
	}
	rec.ID = makeGroupID(rec.ID, rec.Name)
	rec.Builtin = false

	gs.mu.Lock()
	defer gs.mu.Unlock()
	gs.syncFromDiskLocked()
	if _, exists := gs.groups[rec.ID]; exists {
		return GroupRecord{}, errGroupExists
	}
	now := time.Now().UTC()
	rec.CreatedAt = now
	rec.UpdatedAt = now
	gs.groups[rec.ID] = rec
	if err := gs.saveLocked(); err != nil {
		delete(gs.groups, rec.ID)
		return GroupRecord{}, err
	}
	return rec, nil
}

func (gs *groupStore) Update(id string, next GroupRecord) (GroupRecord, error) {
	id = strings.TrimSpace(id)
	normalizeGroupRecord(&next)
	if next.Name != "" && (len(next.Name) < 2 || len(next.Name) > 64) {
		return GroupRecord{}, errInvalidGroupName
	}

	gs.mu.Lock()
	defer gs.mu.Unlock()
	gs.syncFromDiskLocked()
	existing, ok := gs.groups[id]
	if !ok {
		return GroupRecord{}, errGroupNotFound
	}
	prev := existing
	if next.Name != "" {
		existing.Name = next.Name
	}
	existing.Description = next.Description
	existing.Capabilities = next.Capabilities
	existing.Resources = next.Resources
	existing.SettingsPolicy = next.SettingsPolicy
	existing.UpdatedAt = time.Now().UTC()
	gs.groups[id] = existing
	if err := gs.saveLocked(); err != nil {
		gs.groups[id] = prev
		return GroupRecord{}, err
	}
	return existing, nil
}

func (gs *groupStore) Delete(id string) error {
	id = strings.TrimSpace(id)
	if id == DefaultGroupID {
		return errGroupBuiltin
	}
	gs.mu.Lock()
	defer gs.mu.Unlock()
	gs.syncFromDiskLocked()
	prev, ok := gs.groups[id]
	if !ok {
		return errGroupNotFound
	}
	delete(gs.groups, id)
	if err := gs.saveLocked(); err != nil {
		gs.groups[id] = prev
		return err
	}
	return nil
}

// --- Per-User Personal Preferences (Tier 1, stored per user_id) ---

// UserPreferences holds safe Tier 1 UX preferences belonging solely to one user.
// Host hardware (stt_driver, stt_model, stt_capture_device), raw permissions,
// chain_of_thought (Tier 2), and auto_compact_context_pct (Tier 2) are excluded.
type UserPreferences struct {
	Appearance settings.Appearance `json:"appearance"`

	KeybindingStyle    string `json:"keybinding_style,omitempty"`
	VimEscapeSequence  string `json:"vim_escape_sequence,omitempty"`
	LeaderKey          string `json:"leader_key,omitempty"`
	KeyOpenThemePicker string `json:"key_open_theme_picker,omitempty"`

	STTEnabled       *bool    `json:"stt_enabled,omitempty"`
	STTLanguage      string   `json:"stt_language,omitempty"`
	STTIndicatorMode string   `json:"stt_indicator_mode,omitempty"`
	STTTrimSilence   *bool    `json:"stt_trim_silence,omitempty"`
	STTSilenceLevel *float32 `json:"stt_silence_level,omitempty"`
	TTSEnabled      *bool    `json:"tts_enabled,omitempty"`
	TTSVoice        string   `json:"tts_voice,omitempty"`
	TTSLanguage     string   `json:"tts_language,omitempty"`
	TTSSpeed        *float32 `json:"tts_speed,omitempty"`

	StreamPacing              string `json:"stream_pacing,omitempty"`
	ThoughtMaxChars           *int   `json:"thought_max_chars,omitempty"`
	AllowProjectThemeOverride *bool  `json:"allow_project_theme_override,omitempty"`

	UpdatedAt time.Time `json:"updated_at,omitempty"`
}

// AppearancePatch uses pointer fields so partial updates (nested or flat) never
// zero out untouched booleans, ints, or strings.
type AppearancePatch struct {
	UILocale                       *string `json:"ui_locale,omitempty"`
	UITheme                        *string `json:"ui_theme,omitempty"`
	UICorners                      *string `json:"ui_corners,omitempty"`
	ToolCallDensity                *string `json:"tool_call_density,omitempty"`
	FileDiffLayout                 *string `json:"file_diff_layout,omitempty"`
	ActivitySpacingLines           *int    `json:"activity_spacing_lines,omitempty"`
	MessageSpacingLines            *int    `json:"message_spacing_lines,omitempty"`
	ActivityShowPipelineTitle      *bool   `json:"activity_show_pipeline_title,omitempty"`
	ToolExpandShowParameters       *bool   `json:"tool_expand_show_parameters,omitempty"`
	ToolExpandShowResult           *bool   `json:"tool_expand_show_result,omitempty"`
	ToolExpandArgsFormat           *string `json:"tool_expand_args_format,omitempty"`
	ToolExpandResultFormat         *string `json:"tool_expand_result_format,omitempty"`
	TurnMetricsShowActions         *bool   `json:"turn_metrics_show_actions,omitempty"`
	CodeBlockWrap                  *bool   `json:"code_block_wrap,omitempty"`
	ChatWidth                      *string `json:"chat_width,omitempty"`
	ReduceMotion                   *bool   `json:"reduce_motion,omitempty"`
	MessageTimestamps              *bool   `json:"message_timestamps,omitempty"`
	MessageTimeClock               *string `json:"message_time_clock,omitempty"`
	StickyUserMessage              *bool   `json:"sticky_user_message,omitempty"`
	MessageFillBackground          *bool   `json:"message_fill_background,omitempty"`
	UserMessageFillBackground      *bool   `json:"user_message_fill_background,omitempty"`
	AssistantMessageFillBackground *bool   `json:"assistant_message_fill_background,omitempty"`
	UserMessageStyle               *string `json:"user_message_style,omitempty"`
	UserMessageAlign               *string `json:"user_message_align,omitempty"`
	UserMessageMaxWidthPct         *int    `json:"user_message_max_width_pct,omitempty"`
	AssistantMessageStyle          *string `json:"assistant_message_style,omitempty"`
	AssistantMessageAlign          *string `json:"assistant_message_align,omitempty"`
	AssistantMessageMaxWidthPct    *int    `json:"assistant_message_max_width_pct,omitempty"`
}

// UserPrefsPatch accepts either flat top-level Tier-1 fields or a nested "appearance" object.
type UserPrefsPatch struct {
	AppearancePatch
	Appearance                *AppearancePatch `json:"appearance,omitempty"`
	KeybindingStyle           *string          `json:"keybinding_style,omitempty"`
	VimEscapeSequence         *string          `json:"vim_escape_sequence,omitempty"`
	LeaderKey                 *string          `json:"leader_key,omitempty"`
	KeyOpenThemePicker        *string          `json:"key_open_theme_picker,omitempty"`
	STTEnabled                *bool            `json:"stt_enabled,omitempty"`
	STTLanguage               *string          `json:"stt_language,omitempty"`
	STTIndicatorMode          *string          `json:"stt_indicator_mode,omitempty"`
	STTTrimSilence            *bool            `json:"stt_trim_silence,omitempty"`
	STTSilenceLevel           *float32         `json:"stt_silence_level,omitempty"`
	TTSEnabled                *bool            `json:"tts_enabled,omitempty"`
	TTSVoice                  *string          `json:"tts_voice,omitempty"`
	TTSLanguage               *string          `json:"tts_language,omitempty"`
	TTSSpeed                  *float32         `json:"tts_speed,omitempty"`
	StreamPacing              *string          `json:"stream_pacing,omitempty"`
	ThoughtMaxChars           *int             `json:"thought_max_chars,omitempty"`
	AllowProjectThemeOverride *bool            `json:"allow_project_theme_override,omitempty"`
}

func applyAppearancePatch(dst *settings.Appearance, patch *AppearancePatch) {
	if dst == nil || patch == nil {
		return
	}
	if patch.UILocale != nil && strings.TrimSpace(*patch.UILocale) != "" {
		dst.UILocale = strings.TrimSpace(*patch.UILocale)
	}
	if patch.UITheme != nil && strings.TrimSpace(*patch.UITheme) != "" {
		dst.UITheme = strings.TrimSpace(*patch.UITheme)
	}
	if patch.UICorners != nil && strings.TrimSpace(*patch.UICorners) != "" {
		dst.UICorners = strings.TrimSpace(*patch.UICorners)
	}
	if patch.ToolCallDensity != nil && strings.TrimSpace(*patch.ToolCallDensity) != "" {
		dst.ToolCallDensity = strings.TrimSpace(*patch.ToolCallDensity)
	}
	if patch.FileDiffLayout != nil && strings.TrimSpace(*patch.FileDiffLayout) != "" {
		dst.FileDiffLayout = strings.TrimSpace(*patch.FileDiffLayout)
	}
	if patch.ActivitySpacingLines != nil {
		dst.ActivitySpacingLines = *patch.ActivitySpacingLines
	}
	if patch.MessageSpacingLines != nil {
		dst.MessageSpacingLines = *patch.MessageSpacingLines
	}
	if patch.ActivityShowPipelineTitle != nil {
		dst.ActivityShowPipelineTitle = *patch.ActivityShowPipelineTitle
	}
	if patch.ToolExpandShowParameters != nil {
		dst.ToolExpandShowParameters = *patch.ToolExpandShowParameters
	}
	if patch.ToolExpandShowResult != nil {
		dst.ToolExpandShowResult = *patch.ToolExpandShowResult
	}
	if patch.ToolExpandArgsFormat != nil && strings.TrimSpace(*patch.ToolExpandArgsFormat) != "" {
		dst.ToolExpandArgsFormat = strings.TrimSpace(*patch.ToolExpandArgsFormat)
	}
	if patch.ToolExpandResultFormat != nil && strings.TrimSpace(*patch.ToolExpandResultFormat) != "" {
		dst.ToolExpandResultFormat = strings.TrimSpace(*patch.ToolExpandResultFormat)
	}
	if patch.TurnMetricsShowActions != nil {
		dst.TurnMetricsShowActions = *patch.TurnMetricsShowActions
	}
	if patch.CodeBlockWrap != nil {
		dst.CodeBlockWrap = *patch.CodeBlockWrap
	}
	if patch.ChatWidth != nil && strings.TrimSpace(*patch.ChatWidth) != "" {
		dst.ChatWidth = strings.TrimSpace(*patch.ChatWidth)
	}
	if patch.ReduceMotion != nil {
		dst.ReduceMotion = *patch.ReduceMotion
	}
	if patch.MessageTimestamps != nil {
		dst.MessageTimestamps = *patch.MessageTimestamps
	}
	if patch.MessageTimeClock != nil && strings.TrimSpace(*patch.MessageTimeClock) != "" {
		dst.MessageTimeClock = strings.TrimSpace(*patch.MessageTimeClock)
	}
	if patch.StickyUserMessage != nil {
		dst.StickyUserMessage = *patch.StickyUserMessage
	}
	if patch.MessageFillBackground != nil {
		dst.MessageFillBackground = *patch.MessageFillBackground
	}
	if patch.UserMessageFillBackground != nil {
		dst.UserMessageFillBackground = *patch.UserMessageFillBackground
	}
	if patch.AssistantMessageFillBackground != nil {
		dst.AssistantMessageFillBackground = *patch.AssistantMessageFillBackground
	}
	if patch.UserMessageStyle != nil && strings.TrimSpace(*patch.UserMessageStyle) != "" {
		dst.UserMessageStyle = strings.TrimSpace(*patch.UserMessageStyle)
	}
	if patch.UserMessageAlign != nil && strings.TrimSpace(*patch.UserMessageAlign) != "" {
		dst.UserMessageAlign = strings.TrimSpace(*patch.UserMessageAlign)
	}
	if patch.UserMessageMaxWidthPct != nil {
		dst.UserMessageMaxWidthPct = *patch.UserMessageMaxWidthPct
	}
	if patch.AssistantMessageStyle != nil && strings.TrimSpace(*patch.AssistantMessageStyle) != "" {
		dst.AssistantMessageStyle = strings.TrimSpace(*patch.AssistantMessageStyle)
	}
	if patch.AssistantMessageAlign != nil && strings.TrimSpace(*patch.AssistantMessageAlign) != "" {
		dst.AssistantMessageAlign = strings.TrimSpace(*patch.AssistantMessageAlign)
	}
	if patch.AssistantMessageMaxWidthPct != nil {
		dst.AssistantMessageMaxWidthPct = *patch.AssistantMessageMaxWidthPct
	}
}

func applyUserPrefsPatch(existing UserPreferences, patch UserPrefsPatch) UserPreferences {
	prefs := existing
	applyAppearancePatch(&prefs.Appearance, &patch.AppearancePatch)
	applyAppearancePatch(&prefs.Appearance, patch.Appearance)
	// Always keep AutoCompactContextPct out of personal prefs (it is Tier 2).
	prefs.Appearance.AutoCompactContextPct = 0

	if patch.KeybindingStyle != nil && strings.TrimSpace(*patch.KeybindingStyle) != "" {
		prefs.KeybindingStyle = taijicfg.NormalizeKeybindingStyle(*patch.KeybindingStyle)
	}
	if patch.VimEscapeSequence != nil && strings.TrimSpace(*patch.VimEscapeSequence) != "" {
		prefs.VimEscapeSequence = taijicfg.NormalizeVimEscapeSequence(*patch.VimEscapeSequence)
	}
	if patch.LeaderKey != nil && strings.TrimSpace(*patch.LeaderKey) != "" {
		prefs.LeaderKey = taijicfg.NormalizeLeaderKey(*patch.LeaderKey)
	}
	if patch.KeyOpenThemePicker != nil && strings.TrimSpace(*patch.KeyOpenThemePicker) != "" {
		prefs.KeyOpenThemePicker = strings.TrimSpace(*patch.KeyOpenThemePicker)
	}
	if patch.STTEnabled != nil {
		v := *patch.STTEnabled
		prefs.STTEnabled = &v
	}
	if patch.STTLanguage != nil && strings.TrimSpace(*patch.STTLanguage) != "" {
		prefs.STTLanguage = strings.TrimSpace(*patch.STTLanguage)
	}
	if patch.STTIndicatorMode != nil {
		if mode := strings.ToLower(strings.TrimSpace(*patch.STTIndicatorMode)); mode == "visual" || mode == "text" {
			prefs.STTIndicatorMode = mode
		}
	}
	if patch.STTTrimSilence != nil {
		v := *patch.STTTrimSilence
		prefs.STTTrimSilence = &v
	}
	if patch.STTSilenceLevel != nil && *patch.STTSilenceLevel >= 0 {
		v := *patch.STTSilenceLevel
		prefs.STTSilenceLevel = &v
	}
	if patch.TTSEnabled != nil {
		v := *patch.TTSEnabled
		prefs.TTSEnabled = &v
	}
	if patch.TTSVoice != nil {
		prefs.TTSVoice = strings.TrimSpace(*patch.TTSVoice)
	}
	if patch.TTSLanguage != nil && strings.TrimSpace(*patch.TTSLanguage) != "" {
		prefs.TTSLanguage = strings.TrimSpace(*patch.TTSLanguage)
	}
	if patch.TTSSpeed != nil && *patch.TTSSpeed >= 0.5 && *patch.TTSSpeed <= 2.5 {
		v := *patch.TTSSpeed
		prefs.TTSSpeed = &v
	}
	if patch.StreamPacing != nil && strings.TrimSpace(*patch.StreamPacing) != "" {
		prefs.StreamPacing = strings.TrimSpace(*patch.StreamPacing)
	}
	if patch.ThoughtMaxChars != nil && *patch.ThoughtMaxChars >= 0 {
		v := *patch.ThoughtMaxChars
		prefs.ThoughtMaxChars = &v
	}
	if patch.AllowProjectThemeOverride != nil {
		v := *patch.AllowProjectThemeOverride
		prefs.AllowProjectThemeOverride = &v
	}
	return prefs
}

type persistedUserPrefsFile struct {
	Users map[string]UserPreferences `json:"users"`
}

type userPrefsStore struct {
	mu       sync.Mutex
	path     string
	prefs    map[string]UserPreferences
	lastMod  time.Time
	lastSize int64
}

func defaultUserPrefsPath(usersPath string) string {
	if strings.TrimSpace(usersPath) != "" {
		return filepath.Join(filepath.Dir(usersPath), "user_preferences.json")
	}
	if dir := strings.TrimSpace(taijicfg.GlobalStateDir()); dir != "" {
		return filepath.Join(dir, "user_preferences.json")
	}
	return ""
}

func newUserPrefsStore(path string) *userPrefsStore {
	ps := &userPrefsStore{
		path:  strings.TrimSpace(path),
		prefs: map[string]UserPreferences{},
	}
	if ps.path != "" {
		ps.loadLocked()
	}
	return ps
}

func (ps *userPrefsStore) syncFromDiskLocked() {
	if ps.path == "" {
		return
	}
	st, err := os.Stat(ps.path)
	if err != nil {
		return
	}
	if st.ModTime().Equal(ps.lastMod) && st.Size() == ps.lastSize {
		return
	}
	ps.loadLocked()
}

func (ps *userPrefsStore) loadLocked() {
	st, err := os.Stat(ps.path)
	if err != nil {
		return
	}
	raw, err := os.ReadFile(ps.path)
	if err != nil {
		return
	}
	var f persistedUserPrefsFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return
	}
	if f.Users == nil {
		f.Users = map[string]UserPreferences{}
	}
	ps.prefs = f.Users
	ps.lastMod = st.ModTime()
	ps.lastSize = st.Size()
}

func (ps *userPrefsStore) saveLocked() error {
	if ps.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(ps.path), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(persistedUserPrefsFile{Users: ps.prefs}, "", "  ")
	if err != nil {
		return err
	}
	tmp := ps.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, ps.path); err != nil {
		return err
	}
	if st, err := os.Stat(ps.path); err == nil {
		ps.lastMod = st.ModTime()
		ps.lastSize = st.Size()
	}
	return nil
}

func (ps *userPrefsStore) Get(userID string) (UserPreferences, bool) {
	id := strings.TrimSpace(userID)
	if id == "" {
		return UserPreferences{}, false
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()
	ps.syncFromDiskLocked()
	p, ok := ps.prefs[id]
	return p, ok
}

func (ps *userPrefsStore) Set(userID string, prefs UserPreferences) error {
	id := strings.TrimSpace(userID)
	if id == "" {
		return errors.New("user id is required")
	}
	prefs.UpdatedAt = time.Now().UTC()
	ps.mu.Lock()
	defer ps.mu.Unlock()
	ps.syncFromDiskLocked()
	prev, had := ps.prefs[id]
	ps.prefs[id] = prefs
	if err := ps.saveLocked(); err != nil {
		if had {
			ps.prefs[id] = prev
		} else {
			delete(ps.prefs, id)
		}
		return err
	}
	return nil
}

func (ps *userPrefsStore) Delete(userID string) {
	id := strings.TrimSpace(userID)
	if id == "" {
		return
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()
	ps.syncFromDiskLocked()
	if _, ok := ps.prefs[id]; !ok {
		return
	}
	delete(ps.prefs, id)
	_ = ps.saveLocked()
}

// mergePersonalPrefsIntoWebSettings overlays a user's Tier 1 personal preferences onto WebSettings.
// auto_compact_context_pct is intentionally NOT overlaid from personal preferences.
func mergePersonalPrefsIntoWebSettings(out *WebSettings, prefs UserPreferences) {
	if out == nil {
		return
	}
	a := prefs.Appearance
	if v := strings.TrimSpace(a.UILocale); v != "" {
		out.UILocale = v
	}
	if v := strings.TrimSpace(a.UITheme); v != "" {
		out.UITheme = v
	}
	if v := strings.TrimSpace(a.UICorners); v != "" {
		out.UICorners = v
	}
	if v := strings.TrimSpace(a.ToolCallDensity); v != "" {
		out.ToolCallDensity = v
	}
	if v := strings.TrimSpace(a.FileDiffLayout); v != "" {
		out.FileDiffLayout = v
	}
	if a.ActivitySpacingLines > 0 {
		out.ActivitySpacingLines = a.ActivitySpacingLines
	}
	if a.MessageSpacingLines > 0 {
		out.MessageSpacingLines = a.MessageSpacingLines
	}
	if a.ChatWidth != "" {
		out.ChatWidth = a.ChatWidth
	}
	if a.MessageTimeClock != "" {
		out.MessageTimeClock = a.MessageTimeClock
	}
	if a.ToolExpandArgsFormat != "" {
		out.ToolExpandArgsFormat = a.ToolExpandArgsFormat
	}
	if a.ToolExpandResultFormat != "" {
		out.ToolExpandResultFormat = a.ToolExpandResultFormat
	}
	if a.UserMessageStyle != "" {
		out.UserMessageStyle = a.UserMessageStyle
	}
	if a.UserMessageAlign != "" {
		out.UserMessageAlign = a.UserMessageAlign
	}
	if a.UserMessageMaxWidthPct > 0 {
		out.UserMessageMaxWidthPct = a.UserMessageMaxWidthPct
	}
	if a.AssistantMessageStyle != "" {
		out.AssistantMessageStyle = a.AssistantMessageStyle
	}
	if a.AssistantMessageAlign != "" {
		out.AssistantMessageAlign = a.AssistantMessageAlign
	}
	if a.AssistantMessageMaxWidthPct > 0 {
		out.AssistantMessageMaxWidthPct = a.AssistantMessageMaxWidthPct
	}
	if !prefs.UpdatedAt.IsZero() {
		out.ActivityShowPipelineTitle = a.ActivityShowPipelineTitle
		out.ToolExpandShowParameters = a.ToolExpandShowParameters
		out.ToolExpandShowResult = a.ToolExpandShowResult
		out.TurnMetricsShowActions = a.TurnMetricsShowActions
		out.CodeBlockWrap = a.CodeBlockWrap
		out.ReduceMotion = a.ReduceMotion
		out.MessageTimestamps = a.MessageTimestamps
		out.StickyUserMessage = a.StickyUserMessage
		out.MessageFillBackground = a.MessageFillBackground
		out.UserMessageFillBackground = a.UserMessageFillBackground
		out.AssistantMessageFillBackground = a.AssistantMessageFillBackground
	}

	if v := strings.TrimSpace(prefs.KeybindingStyle); v != "" {
		out.KeybindingStyle = v
	}
	if v := strings.TrimSpace(prefs.VimEscapeSequence); v != "" {
		out.VimEscapeSequence = v
	}
	if v := strings.TrimSpace(prefs.LeaderKey); v != "" {
		out.LeaderKey = v
	}
	if v := strings.TrimSpace(prefs.KeyOpenThemePicker); v != "" {
		out.KeyOpenThemePicker = v
	}
	if prefs.STTEnabled != nil {
		out.STTEnabled = *prefs.STTEnabled
	}
	if v := strings.TrimSpace(prefs.STTLanguage); v != "" {
		out.STTLanguage = v
	}
	if v := strings.TrimSpace(prefs.STTIndicatorMode); v == "visual" || v == "text" {
		out.STTIndicatorMode = v
	}
	if prefs.STTTrimSilence != nil {
		out.STTTrimSilence = *prefs.STTTrimSilence
	}
	if prefs.STTSilenceLevel != nil {
		out.STTSilenceLevel = *prefs.STTSilenceLevel
	}
	if prefs.TTSEnabled != nil {
		out.TTSEnabled = *prefs.TTSEnabled
	}
	if v := strings.TrimSpace(prefs.TTSVoice); v != "" {
		out.TTSVoice = v
	}
	if v := strings.TrimSpace(prefs.TTSLanguage); v != "" {
		out.TTSLanguage = v
	}
	if prefs.TTSSpeed != nil && *prefs.TTSSpeed > 0 {
		out.TTSSpeed = *prefs.TTSSpeed
	}
	if v := strings.TrimSpace(prefs.StreamPacing); v != "" {
		out.StreamPacing = v
	}
	if prefs.ThoughtMaxChars != nil {
		out.ThoughtMaxChars = *prefs.ThoughtMaxChars
	}
	if prefs.AllowProjectThemeOverride != nil {
		out.AllowProjectThemeOverride = *prefs.AllowProjectThemeOverride
	}
}

// buildUserPrefsFromRawJSON unmarshals only explicitly provided Tier 1 fields via pointer patches.
func buildUserPrefsFromRawJSON(existing UserPreferences, rawBody []byte) UserPreferences {
	var patch UserPrefsPatch
	if err := json.Unmarshal(rawBody, &patch); err != nil {
		return existing
	}
	return applyUserPrefsPatch(existing, patch)
}

// errPolicyForbidden wraps policy enforcement violations so handlers return HTTP 403.
type policyForbiddenError struct {
	msg string
}

func (e policyForbiddenError) Error() string { return e.msg }

func forbiddenErr(format string, args ...any) error {
	return policyForbiddenError{msg: fmt.Sprintf(format, args...)}
}

// validateNonAdminSettingsUpdate enforces Tier 1 / Tier 2 / Tier 2b / Tier 3 rules at save time.
// Returns a policyForbiddenError (mapped to HTTP 403) if the caller tries to modify any disallowed key.
func validateNonAdminSettingsUpdate(req ApplyWebSettingsRequest, rawKeys map[string]json.RawMessage, policy EffectivePolicy) error {
	if policy.IsAdmin {
		return nil
	}
	hasKey := func(k string) bool {
		_, ok := rawKeys[k]
		return ok
	}

	// Tier 3: Admin-only keys are ALWAYS forbidden for non-admins when populated.
	if hasKey("stt_driver") {
		return forbiddenErr("setting %q is admin-only", "stt_driver")
	}
	if hasKey("stt_model") {
		return forbiddenErr("setting %q is admin-only", "stt_model")
	}
	if hasKey("stt_capture_device") {
		return forbiddenErr("setting %q is admin-only", "stt_capture_device")
	}
	if hasKey("stt_backend") {
		return forbiddenErr("setting %q is admin-only", "stt_backend")
	}
	if hasKey("stt_base_url") {
		return forbiddenErr("setting %q is admin-only", "stt_base_url")
	}
	if hasKey("stt_api_key_env") {
		return forbiddenErr("setting %q is admin-only", "stt_api_key_env")
	}
	if hasKey("stt_command") {
		return forbiddenErr("setting %q is admin-only", "stt_command")
	}
	for _, key := range []string{"tts_driver", "tts_model", "tts_backend", "tts_base_url", "tts_api_key_env", "tts_command"} {
		if hasKey(key) {
			return forbiddenErr("setting %q is admin-only", key)
		}
	}
	if hasKey("permissions") && len(req.Permissions) > 0 {
		return forbiddenErr("setting %q is admin-only", "permissions")
	}
	if strings.TrimSpace(req.Scope) == "project" && !policy.Capabilities.Projects.ManageShared {
		return forbiddenErr("project scope requires admin privileges")
	}

	sp := policy.SettingsPolicy

	// Tier 2: Group-delegatable settings with allowlists or caps.
	if hasKey("provider") && strings.TrimSpace(req.Provider) != "" {
		if !matchesAllowlist(sp.ProviderAllow, req.Provider) {
			return forbiddenErr("provider %q is not allowed by your group policy", req.Provider)
		}
	}
	if hasKey("model") && strings.TrimSpace(req.Model) != "" {
		if !matchesAllowlist(sp.ModelAllow, req.Model) {
			return forbiddenErr("model %q is not allowed by your group policy", req.Model)
		}
	}
	if hasKey("template_id") && strings.TrimSpace(req.TemplateID) != "" {
		if !containsFold(sp.TemplateAllow, req.TemplateID) {
			return forbiddenErr("template %q is not allowed by your group policy", req.TemplateID)
		}
	}
	if hasKey("temperature") && req.TemperatureSet {
		if sp.TemperatureMin == nil && sp.TemperatureMax == nil {
			return forbiddenErr("setting \"temperature\" is not allowed by your group policy")
		}
		if sp.TemperatureMin != nil && req.Temperature < *sp.TemperatureMin {
			return forbiddenErr("temperature %.2f is below group minimum %.2f", req.Temperature, *sp.TemperatureMin)
		}
		if sp.TemperatureMax != nil && req.Temperature > *sp.TemperatureMax {
			return forbiddenErr("temperature %.2f exceeds group maximum %.2f", req.Temperature, *sp.TemperatureMax)
		}
	}
	if hasKey("max_steps") && req.MaxSteps > 0 {
		if sp.MaxSteps <= 0 {
			return forbiddenErr("setting \"max_steps\" is not allowed by your group policy")
		}
		if req.MaxSteps > sp.MaxSteps {
			return forbiddenErr("max_steps %d exceeds group limit %d", req.MaxSteps, sp.MaxSteps)
		}
	}
	if hasKey("max_tokens") && req.MaxTokensSet {
		if sp.MaxTokens <= 0 {
			return forbiddenErr("setting \"max_tokens\" is not allowed by your group policy")
		}
		if req.MaxTokens > sp.MaxTokens {
			return forbiddenErr("max_tokens %d exceeds group limit %d", req.MaxTokens, sp.MaxTokens)
		}
	}
	if hasKey("context_window") && req.ContextWindowSet {
		if sp.MaxContextWindow <= 0 {
			return forbiddenErr("setting \"context_window\" is not allowed by your group policy")
		}
		if req.ContextWindow > sp.MaxContextWindow {
			return forbiddenErr("context_window %d exceeds group limit %d", req.ContextWindow, sp.MaxContextWindow)
		}
	}
	if hasKey("auto_compact_context_pct") {
		val := req.AutoCompactContextPct
		if val == 0 {
			if !sp.AllowDisableAutoCompact {
				return forbiddenErr("disabling auto_compact_context_pct (0) is not allowed by your group policy")
			}
		} else {
			if sp.MaxAutoCompactPct <= 0 {
				return forbiddenErr("setting \"auto_compact_context_pct\" is not allowed by your group policy")
			}
			if val < minAutoCompactPct {
				return forbiddenErr("auto_compact_context_pct %d is below minimum %d", val, minAutoCompactPct)
			}
			if val > sp.MaxAutoCompactPct {
				return forbiddenErr("auto_compact_context_pct %d exceeds group limit %d", val, sp.MaxAutoCompactPct)
			}
		}
	}
	if hasKey("stt_sample_rate") && req.STTSampleRate > 0 {
		if sp.MaxSTTSampleRate <= 0 {
			return forbiddenErr("setting \"stt_sample_rate\" is not allowed by your group policy")
		}
		if req.STTSampleRate > sp.MaxSTTSampleRate {
			return forbiddenErr("stt_sample_rate %d exceeds group limit %d", req.STTSampleRate, sp.MaxSTTSampleRate)
		}
	}
	if hasKey("stt_quality") && strings.TrimSpace(req.STTQuality) != "" && !sp.AllowSTTQuality {
		return forbiddenErr("setting \"stt_quality\" is not allowed by your group policy")
	}
	if (hasKey("thinking_level") && strings.TrimSpace(req.ThinkingLevel) != "") && !sp.AllowThinkingLevel {
		return forbiddenErr("setting \"thinking_level\" is not allowed by your group policy")
	}
	if (hasKey("chain_of_thought") && strings.TrimSpace(req.ChainOfThought) != "") && !sp.AllowThinkingLevel {
		return forbiddenErr("setting \"chain_of_thought\" is not allowed by your group policy")
	}
	if hasKey("system_prompt_extra") && req.SystemPromptExtra != "" && !sp.AllowSystemPromptExtra {
		return forbiddenErr("setting \"system_prompt_extra\" is not allowed by your group policy")
	}
	if hasKey("memory_enabled") && req.MemoryEnabled != nil && !sp.AllowMemoryToggle {
		return forbiddenErr("setting \"memory_enabled\" is not allowed by your group policy")
	}
	if hasKey("decisions_enabled") && req.DecisionsEnabled != nil && !sp.AllowDecisionsToggle {
		return forbiddenErr("setting \"decisions_enabled\" is not allowed by your group policy")
	}
	if hasKey("council_enabled") && req.CouncilEnabled != nil && !sp.AllowCouncilToggle && !policy.Capabilities.Chats.UseCouncil {
		return forbiddenErr("setting \"council_enabled\" is not allowed by your group policy")
	}
	if hasKey("council_actors") && len(req.CouncilActors) > 0 {
		if !policy.Capabilities.Chats.UseCouncil {
			return forbiddenErr("council mode is not allowed by your group policy")
		}
		if policy.Capabilities.Chats.MaxCouncilActors > 0 && len(req.CouncilActors) > policy.Capabilities.Chats.MaxCouncilActors {
			return forbiddenErr("council_actors count %d exceeds group limit %d", len(req.CouncilActors), policy.Capabilities.Chats.MaxCouncilActors)
		}
	}

	// Tier 2b: Narrow-only (cannot enable tools/MCP/skills that the group denies or does not allow).
	if hasKey("mcp_enabled") {
		for _, srv := range req.MCPEnabled {
			if containsFold(policy.Resources.MCPServers.Deny, srv) || !containsFold(policy.Resources.MCPServers.Allow, srv) {
				return forbiddenErr("MCP server %q is not allowed by your group policy", srv)
			}
		}
	}
	if hasKey("builtin_tools_allow") {
		for _, tool := range req.BuiltinToolsAllow {
			if containsFold(policy.Resources.BuiltinTools.Deny, tool) ||
				(!containsFold(policy.Resources.BuiltinTools.Allow, tool) && !containsFold(policy.Resources.BuiltinTools.Ask, tool)) {
				return forbiddenErr("built-in tool %q is not allowed by your group policy", tool)
			}
		}
	}
	if hasKey("skills_allow") {
		for _, sk := range req.SkillsAllow {
			if !containsFold(policy.Resources.SkillsAllow, sk) {
				return forbiddenErr("skill %q is not allowed by your group policy", sk)
			}
		}
	}

	return nil
}

// clampSessionForExecution enforces the user's current EffectivePolicy right before
// an LLM run, so revoked group permissions cannot persist via previously saved chat settings.
func clampSessionForExecution(cfg *taijicfg.Config, sess *session.Session, policy EffectivePolicy) *taijicfg.Config {
	if policy.IsAdmin || sess == nil {
		return cfg
	}
	st := &sess.State.Settings
	sp := policy.SettingsPolicy

	if sp.MaxSteps > 0 {
		if st.MaxSteps == nil || *st.MaxSteps > sp.MaxSteps {
			v := sp.MaxSteps
			st.MaxSteps = &v
		}
	}
	if sp.MaxTokens > 0 && st.MaxTokens != nil && *st.MaxTokens > sp.MaxTokens {
		v := sp.MaxTokens
		st.MaxTokens = &v
	}
	if sp.MaxContextWindow > 0 && st.ContextWindow != nil && *st.ContextWindow > sp.MaxContextWindow {
		v := sp.MaxContextWindow
		st.ContextWindow = &v
	}
	if !policy.Capabilities.Chats.UseCouncil {
		st.CouncilEnabled = false
		st.CouncilActors = nil
	} else if policy.Capabilities.Chats.MaxCouncilActors > 0 && len(st.CouncilActors) > policy.Capabilities.Chats.MaxCouncilActors {
		st.CouncilActors = st.CouncilActors[:policy.Capabilities.Chats.MaxCouncilActors]
	}
	if !sp.AllowMemoryToggle {
		f := false
		st.MemoryEnabled = &f
	}
	if !sp.AllowDecisionsToggle {
		f := false
		st.DecisionsEnabled = &f
	}
	if !sp.AllowSystemPromptExtra {
		st.SystemPromptExtra = ""
	}
	if !sp.AllowThinkingLevel {
		st.ChainOfThought = ""
	}
	if sp.MaxAutoCompactPct > 0 {
		if st.AutoCompactContextPct != nil && *st.AutoCompactContextPct > sp.MaxAutoCompactPct {
			v := sp.MaxAutoCompactPct
			st.AutoCompactContextPct = &v
		}
	}
	if len(st.MCPServers) > 0 {
		st.MCPServers = subtractStrings(st.MCPServers, policy.Resources.MCPServers.Deny)
		if len(policy.Resources.MCPServers.Allow) > 0 {
			filtered := st.MCPServers[:0]
			for _, m := range st.MCPServers {
				if containsFold(policy.Resources.MCPServers.Allow, m) {
					filtered = append(filtered, m)
				}
			}
			st.MCPServers = filtered
		} else {
			st.MCPServers = nil
		}
	}
	if len(st.BuiltinToolsAllow) > 0 {
		var filtered []string
		for _, t := range st.BuiltinToolsAllow {
			if !containsFold(policy.Resources.BuiltinTools.Deny, t) &&
				(containsFold(policy.Resources.BuiltinTools.Allow, t) || containsFold(policy.Resources.BuiltinTools.Ask, t)) {
				filtered = append(filtered, t)
			}
		}
		st.BuiltinToolsAllow = filtered
	}

	if cfg == nil {
		return nil
	}
	clone := *cfg
	if sp.MaxSteps > 0 && (clone.Agent.MaxSteps <= 0 || clone.Agent.MaxSteps > sp.MaxSteps) {
		clone.Agent.MaxSteps = sp.MaxSteps
	}
	if !sp.AllowMemoryToggle {
		f := false
		clone.Memory.Enabled = &f
	}
	if !sp.AllowDecisionsToggle {
		f := false
		clone.Decisions.Enabled = &f
	}
	if st.AutoCompactContextPct != nil && *st.AutoCompactContextPct >= minAutoCompactPct {
		clone.UI.AutoCompactContextPct = *st.AutoCompactContextPct
	}
	return &clone
}

// isHardBlockedNonAdminTool blocks host command-execution tools for non-admins
// regardless of group config, until an OS/container sandbox (e.g. bwrap) is active.
func isHardBlockedNonAdminTool(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "shell", "bg_process", "run_tests", "verify", "git_inspect", "read_lints", "create_chat_tool":
		return true
	default:
		return false
	}
}

var pathArgKeys = []string{
	"path", "file", "file_path", "dir", "directory", "root",
	"source", "destination", "target", "src", "dst", "old_path", "new_path",
}

func extractToolPaths(args map[string]any, workDir string) []string {
	var paths []string
	add := func(raw string) {
		p := strings.TrimSpace(raw)
		if p == "" {
			return
		}
		if !filepath.IsAbs(p) && workDir != "" {
			p = filepath.Join(workDir, p)
		}
		paths = append(paths, p)
	}
	for _, k := range pathArgKeys {
		if v, ok := args[k].(string); ok {
			add(v)
		}
	}
	if files, ok := args["files"].([]any); ok {
		for _, item := range files {
			if m, ok := item.(map[string]any); ok {
				if p, ok := m["path"].(string); ok {
					add(p)
				}
			}
		}
	}
	return paths
}

// buildPolicyFilteredRegistry constructs a tool registry containing ONLY built-in tools
// permitted by policy (Allow or Ask, never Deny, never chat-disabled, and never
// hard-blocked subprocess/shell tools), with a canonical folder path guard installed.
func buildPolicyFilteredRegistry(base *tools.Registry, sess *session.Session, policy EffectivePolicy, workDir string) *tools.Registry {
	reg := tools.NewRegistry()
	if policy.IsAdmin || base == nil {
		return reg
	}
	var chatDeny []string
	if sess != nil {
		chatDeny = sess.State.Settings.BuiltinToolsDeny
	}
	for _, t := range base.List() {
		name := t.Name()
		if isHardBlockedNonAdminTool(name) {
			continue
		}
		if containsFold(policy.Resources.BuiltinTools.Deny, name) || containsFold(chatDeny, name) {
			continue
		}
		allowed := containsFold(policy.Resources.BuiltinTools.Allow, name) ||
			containsFold(policy.Resources.BuiltinTools.Ask, name)
		if !allowed {
			continue
		}
		reg.Register(t)
	}
	folders := policy.Resources.Folders
	reg.SetPermission(func(_ context.Context, toolName string, args map[string]any) error {
		if isHardBlockedNonAdminTool(toolName) {
			return fmt.Errorf("tool %q is blocked for non-admin users (sandbox required)", toolName)
		}
		if len(folders.Allow) == 0 && len(folders.Deny) == 0 {
			return nil
		}
		for _, p := range extractToolPaths(args, workDir) {
			if !IsFolderAllowed(p, folders) {
				return fmt.Errorf("path %q is outside allowed folders", p)
			}
		}
		return nil
	})
	return reg
}
