package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/events"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/skills"
)

// TurnMetrics is persisted timing/throughput for one chat turn.
type TurnMetrics = provider.MessageMetrics

// ChatTurn is a user/assistant pair for TUI history replay.
type ChatTurn struct {
	User                  string         `json:"user"`
	Assistant             string         `json:"assistant"`
	UserKind              string         `json:"user_kind,omitempty"`
	UserSentAt            time.Time      `json:"user_sent_at,omitempty"`
	AssistantAuthorLabel  string         `json:"assistant_author_label,omitempty"`
	Activity              []events.Event `json:"activity,omitempty"`
	Metrics               *TurnMetrics   `json:"metrics,omitempty"`
	TerminalNote          string         `json:"terminal_note,omitempty"`
	TerminalSeverity      string         `json:"terminal_severity,omitempty"`
	CompactStats          *CompactStats  `json:"compact_stats,omitempty"`
}

// BuildSidebar assembles the project/session tree for the TUI left sidebar.
func BuildSidebar(currentRoot string, currentSessionID string) (config.ProjectsSidebar, error) {
	currentRoot = cleanAbs(currentRoot)
	out := config.ProjectsSidebar{
		CurrentProject: currentRoot,
		CurrentSession: strings.TrimSpace(currentSessionID),
		SectionOrder:   config.LoadSidebarOrder().Sections,
	}

	appendGroup := func(dst *[]config.ProjectSessions, entries []config.ProjectEntry, allowEmpty bool) {
		for _, project := range entries {
			sessions, err := listSessionsForRoot(project.Root)
			if err != nil {
				continue
			}
			if len(sessions) == 0 && !allowEmpty {
				continue
			}
			*dst = append(*dst, config.ProjectSessions{
				Root:     project.Root,
				Name:     project.Name,
				Local:    project.Local,
				Sessions: sessions,
			})
		}
	}

	folders, err := config.VisibleFolders(currentRoot)
	if err != nil {
		return config.ProjectsSidebar{}, err
	}
	appendGroup(&out.Folders, folders, true)

	projects, err := config.VisibleProjects(currentRoot)
	if err != nil {
		return config.ProjectsSidebar{}, err
	}
	appendGroup(&out.Projects, projects, true)

	return out, nil
}

// BuildUserSidebar assembles an isolated single-group chat sidebar for a non-admin web user.
// It never touches the global projects registry or exposes host filesystem paths.
func BuildUserSidebar(userRoot, displayRoot, displayName, currentSessionID string) (config.ProjectsSidebar, error) {
	sessions, err := listSessionsForRootWithKey(userRoot, displayRoot)
	if err != nil {
		return config.ProjectsSidebar{}, err
	}
	if sessions == nil {
		sessions = []config.SessionEntry{}
	}
	if strings.TrimSpace(displayName) == "" {
		displayName = "Chats"
	}
	return config.ProjectsSidebar{
		CurrentProject: displayRoot,
		CurrentSession: strings.TrimSpace(currentSessionID),
		SectionOrder:   []string{"chats"},
		Folders:        []config.ProjectSessions{},
		Projects: []config.ProjectSessions{
			{
				Root:     displayRoot,
				Name:     displayName,
				Local:    false,
				Sessions: sessions,
			},
		},
	}, nil
}

// TurnsFromMessages extracts user/assistant pairs from persisted messages.
func TurnsFromMessages(messages []provider.Message) []ChatTurn {
	var turns []ChatTurn
	var pendingUser string
	var pendingUserAt time.Time
	var pendingHidden bool
	var pendingInterrupted bool
	var pendingError bool
	var pendingPreamble string
	var pendingSawAssistant bool
	var pendingSawAskUser bool
	var pendingQuestionNote string

	buildTurnMetrics := func(msg provider.Message) *TurnMetrics {
		if msg.Metrics != nil {
			copied := *msg.Metrics
			if copied.Provider == "" {
				copied.Provider = strings.TrimSpace(msg.Provider)
			}
			if copied.Model == "" {
				copied.Model = strings.TrimSpace(msg.Model)
			}
			if copied.ThinkingLevel == "" {
				copied.ThinkingLevel = strings.TrimSpace(msg.ThinkingLevel)
			}
			return &copied
		}
		if strings.TrimSpace(msg.Provider) != "" || strings.TrimSpace(msg.Model) != "" || strings.TrimSpace(msg.ThinkingLevel) != "" {
			return &TurnMetrics{
				Provider:      strings.TrimSpace(msg.Provider),
				Model:         strings.TrimSpace(msg.Model),
				ThinkingLevel: strings.TrimSpace(msg.ThinkingLevel),
			}
		}
		return nil
	}

	resetPending := func() {
		pendingUser = ""
		pendingUserAt = time.Time{}
		pendingHidden = false
		pendingInterrupted = false
		pendingError = false
		pendingPreamble = ""
		pendingSawAssistant = false
		pendingSawAskUser = false
		pendingQuestionNote = ""
	}

	type deferredCompact struct {
		turn      ChatTurn
		remaining int
	}
	var deferred []deferredCompact

	emitTurn := func(t ChatTurn) {
		turns = append(turns, t)
		if len(deferred) == 0 {
			return
		}
		kept := deferred[:0]
		for _, dc := range deferred {
			dc.remaining--
			if dc.remaining <= 0 {
				turns = append(turns, dc.turn)
			} else {
				kept = append(kept, dc)
			}
		}
		deferred = kept
	}

	flushPending := func() {
		if pendingUser == "" {
			return
		}
		t := ChatTurn{User: pendingUser, UserSentAt: pendingUserAt}
		if pendingPreamble != "" {
			t.Assistant = pendingPreamble
		}
		if pendingInterrupted {
			t.TerminalNote = "⊘ Canceled before response"
			t.TerminalSeverity = "info"
		} else if pendingError {
			t.TerminalNote = "⚠ Generation failed"
			t.TerminalSeverity = "error"
		} else if !pendingSawAssistant && pendingPreamble == "" {
			// Legacy orphaned unanswered RoleUser — never stack two bare "You" messages.
			t.TerminalNote = "⊘ Canceled before response"
			t.TerminalSeverity = "info"
		} else if pendingQuestionNote != "" {
			t.TerminalNote = pendingQuestionNote
			t.TerminalSeverity = "info"
		}
		emitTurn(t)
		resetPending()
	}

	for _, msg := range messages {
		switch msg.Role {
		case provider.RoleUser:
			content := strings.TrimSpace(msg.Content)
			if skills.IsContinuationUserMessage(content) || IsHiddenUserMessage(content) {
				continue
			}
			if IsCompactUserMessage(content) {
				summary, stats, _ := ParseCompactUserMessageWithStats(content)
				flushPending()
				ct := ChatTurn{User: summary, UserKind: "compact", UserSentAt: msg.Timestamp, CompactStats: stats}
				if stats != nil && stats.KeptRecentTurns > 0 {
					deferred = append(deferred, deferredCompact{turn: ct, remaining: stats.KeptRecentTurns})
				} else {
					turns = append(turns, ct)
				}
				continue
			}
			if !msg.HiddenFromLLM && !pendingHidden && !pendingSawAskUser && isRepeatUserPrompt(pendingUser, content) {
				continue
			}
			flushPending()
			cleanUser, qaNote, isResumedQuestion := SplitPendingQuestionResumePrompt(content)
			if isResumedQuestion && cleanUser == "" && len(turns) > 0 {
				prev := &turns[len(turns)-1]
				if prev.TerminalNote == "" {
					prev.TerminalNote = qaNote
					prev.TerminalSeverity = "info"
					pendingUser = ""
					pendingQuestionNote = ""
					continue
				}
				if strings.HasPrefix(prev.TerminalNote, "Question ") || strings.HasPrefix(prev.TerminalNote, "? ") {
					prev.TerminalNote += "\n" + qaNote
					prev.TerminalSeverity = "info"
					pendingUser = ""
					pendingQuestionNote = ""
					continue
				}
			}
			if isResumedQuestion {
				pendingUser = cleanUser
				pendingQuestionNote = qaNote
			} else {
				pendingUser = content
				pendingQuestionNote = ""
			}
			pendingUserAt = msg.Timestamp
			pendingHidden = msg.HiddenFromLLM
			pendingInterrupted = msg.Interrupted
			pendingError = msg.IsError
		case provider.RoleAssistant:
			content := strings.TrimSpace(msg.Content)
			if pendingUser == "" {
				continue
			}
			pendingSawAssistant = true
			if len(msg.ToolCalls) > 0 {
				// Keep waiting for the final assistant reply after tool execution.
				for _, tc := range msg.ToolCalls {
					if _, isAsk := UnwrapAskUserToolCall(tc.Name, tc.Args); isAsk {
						pendingSawAskUser = true
						break
					}
				}
				if content != "" {
					pendingPreamble = content
				}
				continue
			}
			if content == "" {
				continue
			}
			if msg.HiddenFromLLM && !msg.IsError &&
				(strings.HasPrefix(content, "⊘ Permission denied") || strings.HasPrefix(content, "⊘ Question skipped")) {
				turn := ChatTurn{
					User:             pendingUser,
					UserSentAt:       pendingUserAt,
					Metrics:          buildTurnMetrics(msg),
					TerminalNote:     content,
					TerminalSeverity: "info",
				}
				if chrome, ok := DecodeActorChromeName(msg.Name); ok {
					turn.AssistantAuthorLabel = chrome.AuthorLabel()
				}
				emitTurn(turn)
				resetPending()
				continue
			}
			turn := ChatTurn{
				User:       pendingUser,
				Assistant:  content,
				UserSentAt: pendingUserAt,
				Metrics:    buildTurnMetrics(msg),
			}
			if msg.Interrupted {
				if msg.IsError {
					turn.TerminalNote = "⚠ Generation failed"
					turn.TerminalSeverity = "error"
				} else {
					turn.TerminalNote = "⊘ Stopped by user"
					turn.TerminalSeverity = "info"
				}
			} else if pendingQuestionNote != "" {
				turn.TerminalNote = pendingQuestionNote
				turn.TerminalSeverity = "info"
			}
			if chrome, ok := DecodeActorChromeName(msg.Name); ok {
				turn.AssistantAuthorLabel = chrome.AuthorLabel()
			}
			emitTurn(turn)
			resetPending()
		}
	}
	flushPending()
	for _, dc := range deferred {
		turns = append(turns, dc.turn)
	}
	return turns
}

// ListSessionsForRoot lists persisted non-empty sessions stored under root.
func ListSessionsForRoot(root string) ([]config.SessionEntry, error) {
	return ListSessionsForRootKey(root, cleanAbs(root))
}

// ListSessionsForRootKey lists persisted non-empty sessions under root using orderKey for custom ordering.
func ListSessionsForRootKey(root, orderKey string) ([]config.SessionEntry, error) {
	sessions, err := listSessionsForRootWithKey(root, orderKey)
	if err != nil {
		return nil, err
	}
	if sessions == nil {
		return []config.SessionEntry{}, nil
	}
	return sessions, nil
}

func listSessionsForRoot(root string) ([]config.SessionEntry, error) {
	return listSessionsForRootWithKey(root, cleanAbs(root))
}

func listSessionsForRootWithKey(root, orderKey string) ([]config.SessionEntry, error) {
	dir := config.SessionsDir(root)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var out []config.SessionEntry
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		summary, err := loadSummary(filepath.Join(dir, entry.Name()))
		if err != nil {
			continue
		}
		if summary.Messages == 0 {
			continue
		}
		out = append(out, config.SessionEntry{
			ID:                   summary.ID,
			Name:                 displaySessionName(summary),
			CreatedAt:            summary.CreatedAt,
			UpdatedAt:            summary.UpdatedAt,
			Messages:             summary.Messages,
			WaitingForPermission: summary.WaitingForPermission,
		})
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID > out[j].ID
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return config.ApplySessionOrder(orderKey, out), nil
}

func displaySessionName(summary Summary) string {
	name := strings.TrimSpace(summary.Name)
	if name != "" {
		return name
	}
	if summary.Goal != "" && summary.Goal != "chat" && summary.Goal != "tui-chat" {
		return summary.Goal
	}
	return "Neue Session"
}

func cleanAbs(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	return abs
}

// MarshalSidebarJSON serializes the sidebar payload.
func MarshalSidebarJSON(sidebar config.ProjectsSidebar) (string, error) {
	raw, err := json.Marshal(sidebar)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// MarshalTurnsJSON serializes chat turns for TUI replay.
func MarshalTurnsJSON(turns []ChatTurn) (string, error) {
	raw, err := json.Marshal(turns)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
