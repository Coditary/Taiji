package session

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/coditary/taiji/internal/events"
)

// LastUsedModel inspects the session's events.jsonl to recover the last
// (provider, model, thinking_level) recorded for a turn. Used as a backward-
// compatible fallback for legacy chats that lack session.Settings fields.
func LastUsedModel(s *Session) (provider, model, thinkingLevel string) {
	if s == nil || strings.TrimSpace(s.Dir) == "" {
		return "", "", ""
	}
	path := filepath.Join(s.Dir, "events.jsonl")
	f, err := os.Open(path)
	if err != nil {
		return "", "", ""
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var ev events.Event
		if err := json.Unmarshal(line, &ev); err != nil {
			continue
		}
		if len(ev.Data) == 0 {
			continue
		}
		if v, ok := ev.Data["provider"].(string); ok && strings.TrimSpace(v) != "" {
			provider = strings.TrimSpace(v)
		}
		if v, ok := ev.Data["model"].(string); ok && strings.TrimSpace(v) != "" {
			model = strings.TrimSpace(v)
		}
		if v, ok := ev.Data["thinking_level"].(string); ok && strings.TrimSpace(v) != "" {
			thinkingLevel = strings.TrimSpace(v)
		}
	}
	return provider, model, thinkingLevel
}
