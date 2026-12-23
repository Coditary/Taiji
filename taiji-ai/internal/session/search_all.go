package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
)

// SearchRoot describes one workspace root scanned by SearchAll.
type SearchRoot struct {
	DiskRoot       string
	DisplayRoot    string
	GroupName      string
	Domain         string // "chats" | "folders" | "projects"
	ProviderModels map[string]string
}

// GlobalSearchHit is a single ranked match across CHATS, FOLDERS, and PROJECTS.
type GlobalSearchHit struct {
	ProjectRoot string    `json:"project_root"`
	GroupName   string    `json:"group_name"`
	Domain      string    `json:"domain"`
	SessionID   string    `json:"session_id"`
	SessionName string    `json:"session_name"`
	Provider    string    `json:"provider,omitempty"`
	Model       string    `json:"model,omitempty"`
	Role        string    `json:"role,omitempty"`
	Snippet     string    `json:"snippet,omitempty"`
	MatchKind   string    `json:"match_kind"` // "recent" | "title" | "group" | "content"
	UpdatedAt   time.Time `json:"updated_at,omitempty"`
	Active      bool      `json:"active,omitempty"`
	Score       int       `json:"score"`
}

type parsedSearchQuery struct {
	domainFilter string // "" | "chats" | "folders" | "projects"
	groupFilter  string
	modelFilter  string
	activeOnly   bool
	maxAge       time.Duration
	hasMaxAge    bool
	text         string
	keywords     []string
}

func parseSearchQuery(raw string) parsedSearchQuery {
	var q parsedSearchQuery
	var free []string
	for _, tok := range strings.Fields(raw) {
		lower := strings.ToLower(tok)
		switch {
		case strings.HasPrefix(lower, "p:"):
			q.domainFilter = "projects"
			q.groupFilter = strings.TrimSpace(lower[2:])
		case strings.HasPrefix(lower, "f:"):
			q.domainFilter = "folders"
			q.groupFilter = strings.TrimSpace(lower[2:])
		case strings.HasPrefix(lower, "c:") || lower == "is:chat" || lower == "is:chats":
			q.domainFilter = "chats"
			if strings.HasPrefix(lower, "c:") && len(lower) > 2 {
				free = append(free, tok[2:])
			}
		case lower == "is:active":
			q.activeOnly = true
		case strings.HasPrefix(lower, "m:"):
			q.modelFilter = strings.TrimSpace(lower[2:])
		case strings.HasPrefix(lower, "t:"):
			if d, ok := parseRecencyFilter(lower[2:]); ok {
				q.maxAge = d
				q.hasMaxAge = true
			}
		default:
			free = append(free, tok)
		}
	}
	q.text = strings.TrimSpace(strings.Join(free, " "))
	for _, kw := range strings.Fields(strings.ToLower(q.text)) {
		q.keywords = append(q.keywords, kw)
	}
	return q
}

func parseRecencyFilter(val string) (time.Duration, bool) {
	val = strings.TrimSpace(strings.ToLower(val))
	if val == "" {
		return 0, false
	}
	if val == "today" || val == "1d" {
		return 24 * time.Hour, true
	}
	if strings.HasSuffix(val, "d") {
		if n, err := strconv.Atoi(val[:len(val)-1]); err == nil && n > 0 {
			return time.Duration(n) * 24 * time.Hour, true
		}
	}
	if strings.HasSuffix(val, "h") {
		if n, err := strconv.Atoi(val[:len(val)-1]); err == nil && n > 0 {
			return time.Duration(n) * time.Hour, true
		}
	}
	if strings.HasSuffix(val, "w") {
		if n, err := strconv.Atoi(val[:len(val)-1]); err == nil && n > 0 {
			return time.Duration(n) * 7 * 24 * time.Hour, true
		}
	}
	return 0, false
}

// fuzzyMatchScore returns (matched, score) for a case-insensitive subsequence match.
// Higher scores represent tighter / earlier matches.
func fuzzyMatchScore(target, query string) (bool, int) {
	t := strings.ToLower(target)
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return true, 0
	}
	if t == q {
		return true, 1000
	}
	if strings.HasPrefix(t, q) {
		return true, 850 - len(t)
	}
	if idx := strings.Index(t, q); idx >= 0 {
		return true, 700 - idx*2 - len(t)/4
	}
	// Subsequence match ignoring spaces in query.
	qCompact := strings.ReplaceAll(q, " ", "")
	tr := []rune(t)
	qr := []rune(qCompact)
	if len(qr) == 0 {
		return true, 0
	}
	ti := 0
	score := 250
	prevMatch := -2
	for _, want := range qr {
		found := -1
		for ; ti < len(tr); ti++ {
			if tr[ti] == want {
				found = ti
				ti++
				break
			}
		}
		if found < 0 {
			return false, 0
		}
		if found == prevMatch+1 {
			score += 20
		} else {
			score -= (found - prevMatch)
		}
		if found == 0 || tr[found-1] == ' ' || tr[found-1] == '-' || tr[found-1] == '_' || tr[found-1] == '/' {
			score += 15
		}
		prevMatch = found
	}
	return true, score
}

func newestSessionTime(state State) time.Time {
	updated := state.UpdatedAt
	if state.Stats.UpdatedAt.After(updated) {
		updated = state.Stats.UpdatedAt
	}
	if updated.IsZero() {
		updated = state.CreatedAt
	}
	return updated
}

func sessionDisplayModel(sessDir string, state State, providerModels map[string]string) (providerID string, model string) {
	providerID = strings.TrimSpace(state.Provider)
	if m := strings.TrimSpace(state.Settings.Model); m != "" {
		return providerID, m
	}
	if evProv, evModel := latestTurnIdentityFromEvents(filepath.Join(sessDir, "events.jsonl")); evModel != "" || evProv != "" {
		if evProv != "" {
			providerID = evProv
		}
		if evModel != "" {
			return providerID, evModel
		}
	}
	if providerModels != nil && providerID != "" {
		if m := strings.TrimSpace(providerModels[providerID]); m != "" {
			return providerID, m
		}
	}
	return providerID, ""
}

func latestTurnIdentityFromEvents(path string) (providerID string, model string) {
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return "", ""
	}
	lines := strings.Split(string(raw), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" || !strings.Contains(line, "turn_metrics") {
			continue
		}
		var ev struct {
			Type string         `json:"type"`
			Data map[string]any `json:"data"`
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil || ev.Type != "turn_metrics" || len(ev.Data) == 0 {
			continue
		}
		if v, ok := ev.Data["provider"].(string); ok {
			providerID = strings.TrimSpace(v)
		}
		if v, ok := ev.Data["model"].(string); ok {
			model = strings.TrimSpace(v)
		}
		if model != "" || providerID != "" {
			return providerID, model
		}
	}
	return "", ""
}

func centeredSnippet(content string, keywords []string, maxRunes int) string {
	flat := strings.Join(strings.Fields(content), " ")
	if maxRunes <= 0 {
		maxRunes = 160
	}
	runes := []rune(flat)
	if len(runes) <= maxRunes {
		return flat
	}
	lower := strings.ToLower(flat)
	byteIdx := -1
	for _, kw := range keywords {
		if kw == "" {
			continue
		}
		if idx := strings.Index(lower, kw); idx >= 0 {
			byteIdx = idx
			break
		}
	}
	if byteIdx < 0 {
		return string(runes[:maxRunes]) + "…"
	}
	runeIdx := utf8.RuneCountInString(flat[:byteIdx])
	start := runeIdx - maxRunes/3
	if start < 0 {
		start = 0
	}
	end := start + maxRunes
	if end > len(runes) {
		end = len(runes)
		start = end - maxRunes
		if start < 0 {
			start = 0
		}
	}
	prefix := ""
	suffix := ""
	if start > 0 {
		prefix = "…"
	}
	if end < len(runes) {
		suffix = "…"
	}
	return prefix + strings.TrimSpace(string(runes[start:end])) + suffix
}

// SearchAll searches titles, group names, and message contents across all given roots
// with support for lightweight filter prefixes (p:, f:, c:, is:chat, is:active, m:, t:today/7d).
func SearchAll(roots []SearchRoot, rawQuery, currentSessionID string, runningIDs map[string]bool, limit int) ([]GlobalSearchHit, error) {
	if limit <= 0 {
		limit = 40
	}
	q := parseSearchQuery(rawQuery)
	now := time.Now().UTC()
	seenSessions := make(map[string]struct{})
	var hits []GlobalSearchHit

	for _, root := range roots {
		if strings.TrimSpace(root.DiskRoot) == "" {
			continue
		}
		if q.domainFilter != "" && root.Domain != q.domainFilter {
			continue
		}
		groupName := strings.TrimSpace(root.GroupName)
		if groupName == "" {
			groupName = filepath.Base(root.DiskRoot)
		}
		if q.groupFilter != "" {
			if ok, _ := fuzzyMatchScore(groupName, q.groupFilter); !ok {
				if ok2, _ := fuzzyMatchScore(root.DisplayRoot, q.groupFilter); !ok2 {
					continue
				}
			}
		}

		dir := config.SessionsDir(root.DiskRoot)
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(dir, entry.Name(), "state.json"))
			if err != nil {
				continue
			}
			var state State
			if err := json.Unmarshal(raw, &state); err != nil {
				continue
			}
			if strings.TrimSpace(state.ID) == "" || VisibleTurnCount(state.Messages) == 0 {
				continue
			}
			dedupKey := root.DisplayRoot + "\x00" + state.ID
			if _, dup := seenSessions[dedupKey]; dup {
				continue
			}
			seenSessions[dedupKey] = struct{}{}

			updated := newestSessionTime(state)
			if q.hasMaxAge && !updated.IsZero() && now.Sub(updated) > q.maxAge {
				continue
			}
			isActive := (currentSessionID != "" && state.ID == currentSessionID) || runningIDs[state.ID]
			if q.activeOnly && !isActive {
				continue
			}
			sessDir := filepath.Join(dir, entry.Name())
			providerID, model := sessionDisplayModel(sessDir, state, root.ProviderModels)
			if q.modelFilter != "" {
				if !strings.Contains(strings.ToLower(model), q.modelFilter) &&
					!strings.Contains(strings.ToLower(providerID), q.modelFilter) {
					continue
				}
			}

			name := strings.TrimSpace(state.Name)
			if name == "" {
				if g := strings.TrimSpace(state.Goal); g != "" && g != "chat" && g != "tui-chat" {
					name = g
				} else {
					name = "New Session"
				}
			}

			if q.text == "" {
				hits = append(hits, GlobalSearchHit{
					ProjectRoot: root.DisplayRoot,
					GroupName:   groupName,
					Domain:      root.Domain,
					SessionID:   state.ID,
					SessionName: name,
					Provider:    providerID,
					Model:       model,
					MatchKind:   "recent",
					UpdatedAt:   updated,
					Active:      isActive,
					Score:       0,
				})
				continue
			}

			// 1. Check title fuzzy match.
			titleMatched, titleScore := fuzzyMatchScore(name, q.text)
			// 2. Check group name fuzzy match.
			groupMatched, groupScore := fuzzyMatchScore(groupName, q.text)
			// 3. Check message content keyword match.
			var contentRole, contentSnippet string
			contentMatched := false
			messages := SanitizeStoredMessages(state.Messages, state.Settings)
			for _, m := range messages {
				if m.Role != provider.RoleUser && m.Role != provider.RoleAssistant {
					continue
				}
				content := strings.TrimSpace(m.Content)
				if content == "" || !messageMatchesKeywords(content, q.keywords) {
					continue
				}
				contentMatched = true
				contentRole = string(m.Role)
				contentSnippet = centeredSnippet(content, q.keywords, 160)
				break
			}

			if !titleMatched && !groupMatched && !contentMatched {
				continue
			}

			hit := GlobalSearchHit{
				ProjectRoot: root.DisplayRoot,
				GroupName:   groupName,
				Domain:      root.Domain,
				SessionID:   state.ID,
				SessionName: name,
				Provider:    providerID,
				Model:       model,
				Role:        contentRole,
				Snippet:     contentSnippet,
				UpdatedAt:   updated,
				Active:      isActive,
			}
			switch {
			case titleMatched:
				hit.MatchKind = "title"
				hit.Score = 2000 + titleScore
				if contentMatched {
					hit.Score += 100
				}
			case contentMatched:
				hit.MatchKind = "content"
				hit.Score = 1000
			default:
				hit.MatchKind = "group"
				hit.Score = 500 + groupScore
			}
			hits = append(hits, hit)
		}
	}

	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		if !hits[i].UpdatedAt.Equal(hits[j].UpdatedAt) {
			return hits[i].UpdatedAt.After(hits[j].UpdatedAt)
		}
		return hits[i].SessionID > hits[j].SessionID
	})

	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits, nil
}
