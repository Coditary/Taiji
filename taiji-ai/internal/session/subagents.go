package session

import (
	"fmt"
	"strings"

	"github.com/coditary/taiji/internal/provider"
)

const (
	SubAgentModeSync  = "sync"
	SubAgentModeAsync = "async"

	SubAgentContextClean = "clean"
	SubAgentContextClone = "clone"
)

// SubAgent is one delegated run. A temporary agent is removed when its task
// finishes. A persistent agent keeps its transcript and can be asked again.
type SubAgent struct {
	ID                string             `json:"id" yaml:"id"`
	Persona           string             `json:"persona" yaml:"persona"`
	ParentID          string             `json:"parent_id,omitempty" yaml:"parent_id,omitempty"`
	Persistent        bool               `json:"persistent" yaml:"persistent"`
	ExecutionMode     string             `json:"execution_mode,omitempty" yaml:"execution_mode,omitempty"`
	ContextMode       string             `json:"context_mode,omitempty" yaml:"context_mode,omitempty"`
	DisplayStartIndex int                `json:"display_start_index,omitempty" yaml:"display_start_index,omitempty"`
	Status            string             `json:"status,omitempty" yaml:"status,omitempty"`
	ToolsAllow        []string           `json:"tools_allow,omitempty" yaml:"tools_allow,omitempty"`
	Model             string             `json:"model,omitempty" yaml:"model,omitempty"`
	SystemPrompt      string             `json:"system_prompt,omitempty" yaml:"system_prompt,omitempty"`
	Messages          []provider.Message `json:"messages,omitempty" yaml:"messages,omitempty"`
}

// AgentTodoScopeID returns a stable, filesystem-safe todo storage key for an agent within a session.
// An empty agentID returns the sessionID itself (root agent).
func AgentTodoScopeID(sessionID, agentID string) string {
	sid := strings.TrimSpace(sessionID)
	aid := strings.TrimSpace(agentID)
	if aid == "" {
		return sid
	}
	var b strings.Builder
	b.Grow(len(aid))
	for _, r := range aid {
		switch r {
		case ':', '/', '\\', ' ', '\t', '\n', '\r':
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	return sid + "__agent__" + b.String()
}

// IsInteractive reports whether the user can send messages directly to this sub-agent.
// Explicit async agents are always interactive; explicit sync agents are always read-only;
// legacy entries fall back to Persistent.
func (a SubAgent) IsInteractive() bool {
	switch strings.ToLower(strings.TrimSpace(a.ExecutionMode)) {
	case SubAgentModeAsync:
		return true
	case SubAgentModeSync:
		return false
	default:
		return a.Persistent
	}
}

// SubAgentOpenOptions configures creating a new sub-agent entry.
type SubAgentOpenOptions struct {
	Persona       string
	ParentID      string
	Persistent    bool
	ExecutionMode string
	ContextMode   string
	ToolsAllow    []string
	Model         string
	SystemPrompt  string
	History       []provider.Message
}

// SubAgentMeta is the lightweight metadata exposed to UI clients without transcripts.
type SubAgentMeta struct {
	ID                string `json:"id"`
	Persona           string `json:"persona,omitempty"`
	ParentID          string `json:"parent_id,omitempty"`
	Persistent        bool   `json:"persistent,omitempty"`
	Interactive       bool   `json:"interactive,omitempty"`
	ExecutionMode     string `json:"execution_mode,omitempty"`
	ContextMode       string `json:"context_mode,omitempty"`
	DisplayStartIndex int    `json:"display_start_index,omitempty"`
	Status            string `json:"status,omitempty"`
}

// OpenSubAgent reserves the next follow id and keeps the copied transcript.
func (s *Settings) OpenSubAgent(persona string, persistent bool, history []provider.Message) SubAgent {
	return s.OpenSubAgentWithParent(persona, "", persistent, history)
}

// OpenSubAgentWithParent reserves the next follow id with an explicit parent agent id.
func (s *Settings) OpenSubAgentWithParent(persona, parentID string, persistent bool, history []provider.Message) SubAgent {
	contextMode := SubAgentContextClean
	if len(history) > 0 {
		contextMode = SubAgentContextClone
	}
	return s.OpenSubAgentWithOptions(SubAgentOpenOptions{
		Persona:     persona,
		ParentID:    parentID,
		Persistent:  persistent,
		ContextMode: contextMode,
		History:     history,
	})
}

// OpenSubAgentWithOptions reserves the next follow id and records execution/context metadata.
func (s *Settings) OpenSubAgentWithOptions(opts SubAgentOpenOptions) SubAgent {
	if s.SubAgentSeq == nil {
		s.SubAgentSeq = map[string]int{}
	}
	persona := strings.TrimSpace(opts.Persona)
	if persona == "" {
		persona = defaultAgentID
	}
	execMode := strings.ToLower(strings.TrimSpace(opts.ExecutionMode))
	if execMode != SubAgentModeAsync && execMode != SubAgentModeSync {
		if opts.Persistent {
			execMode = SubAgentModeAsync
		} else {
			execMode = SubAgentModeSync
		}
	}
	ctxMode := strings.ToLower(strings.TrimSpace(opts.ContextMode))
	if ctxMode != SubAgentContextClone && ctxMode != SubAgentContextClean {
		if len(opts.History) > 0 {
			ctxMode = SubAgentContextClone
		} else {
			ctxMode = SubAgentContextClean
		}
	}
	var history []provider.Message
	displayStart := 0
	if ctxMode == SubAgentContextClone {
		history = cloneMessages(opts.History)
		displayStart = len(history)
	}
	var toolsAllow []string
	if len(opts.ToolsAllow) > 0 {
		toolsAllow = append([]string(nil), opts.ToolsAllow...)
	}
	s.SubAgentSeq[persona]++
	agent := SubAgent{
		ID:                fmt.Sprintf("%s:%d", persona, s.SubAgentSeq[persona]),
		Persona:           persona,
		ParentID:          strings.TrimSpace(opts.ParentID),
		Persistent:        opts.Persistent,
		ExecutionMode:     execMode,
		ContextMode:       ctxMode,
		DisplayStartIndex: displayStart,
		Status:            "running",
		ToolsAllow:        toolsAllow,
		Model:             strings.TrimSpace(opts.Model),
		SystemPrompt:      strings.TrimSpace(opts.SystemPrompt),
		Messages:          history,
	}
	s.SubAgents = append(s.SubAgents, agent)
	return agent
}

// FindSubAgent returns a stored sub-agent by its follow id.
func (s *Settings) FindSubAgent(id string) (SubAgent, bool) {
	id = strings.TrimSpace(id)
	if s == nil || id == "" {
		return SubAgent{}, false
	}
	for _, agent := range s.SubAgents {
		if agent.ID == id {
			return agent, true
		}
	}
	return SubAgent{}, false
}

// KeepSubAgent stores the transcript of a persistent agent, or drops a temporary one.
func (s *Settings) KeepSubAgent(id string, messages []provider.Message) {
	if s == nil {
		return
	}
	for i := range s.SubAgents {
		if s.SubAgents[i].ID != id {
			continue
		}
		if !s.SubAgents[i].Persistent && !s.SubAgents[i].IsInteractive() {
			s.SubAgents = append(s.SubAgents[:i], s.SubAgents[i+1:]...)
			return
		}
		s.SubAgents[i].Status = "done"
		s.SubAgents[i].Messages = cloneMessages(messages)
		return
	}
}

// PersistentSubAgentMetas lists metadata for persistent sub-agents visible in sidebars.
func (s *Settings) PersistentSubAgentMetas() []SubAgentMeta {
	if s == nil {
		return nil
	}
	var out []SubAgentMeta
	for _, agent := range s.SubAgents {
		if !agent.Persistent {
			continue
		}
		status := strings.TrimSpace(agent.Status)
		if status == "" {
			status = "done"
		}
		out = append(out, SubAgentMeta{
			ID:                agent.ID,
			Persona:           agent.Persona,
			ParentID:          agent.ParentID,
			Persistent:        agent.Persistent,
			Interactive:       agent.IsInteractive(),
			ExecutionMode:     agent.ExecutionMode,
			ContextMode:       agent.ContextMode,
			DisplayStartIndex: agent.DisplayStartIndex,
			Status:            status,
		})
	}
	return out
}

// DropSubAgent removes a follow id, for example when its run failed.
func (s *Settings) DropSubAgent(id string) {
	if s == nil {
		return
	}
	for i := range s.SubAgents {
		if s.SubAgents[i].ID != id {
			continue
		}
		s.SubAgents = append(s.SubAgents[:i], s.SubAgents[i+1:]...)
		return
	}
}

// PersistentSubAgentIDs lists agents that stay visible after their task.
func (s *Settings) PersistentSubAgentIDs() []string {
	if s == nil {
		return nil
	}
	var ids []string
	for _, agent := range s.SubAgents {
		if agent.Persistent {
			ids = append(ids, agent.ID)
		}
	}
	return ids
}

func cloneSubAgents(in []SubAgent) []SubAgent {
	if len(in) == 0 {
		return nil
	}
	out := make([]SubAgent, len(in))
	for i, agent := range in {
		out[i] = agent
		if len(agent.ToolsAllow) > 0 {
			out[i].ToolsAllow = append([]string(nil), agent.ToolsAllow...)
		}
		out[i].Messages = cloneMessages(agent.Messages)
	}
	return out
}

// FormatAgentTranscript is the stored text of one agent, for a read-only view.
// A follow id uses that sub-agent's messages. The session agent uses the open chat.
// AgentTranscriptToolCall is one tool invocation paired with its result inside an agent transcript.
type AgentTranscriptToolCall struct {
	ID      string `json:"id,omitempty"`
	Name    string `json:"name"`
	Args    string `json:"args,omitempty"`
	Result  string `json:"result,omitempty"`
	IsError bool   `json:"is_error,omitempty"`
}

// AgentTranscriptMessage is one structured non-system message in an agent's transcript.
type AgentTranscriptMessage struct {
	Role      string                    `json:"role"`
	Author    string                    `json:"author"`
	Content   string                    `json:"content"`
	ToolCalls []AgentTranscriptToolCall `json:"tool_calls,omitempty"`
}

// AgentTranscriptViewPayload carries structured transcript messages plus interactivity
// and clone-boundary slicing metadata for rendering in the canonical chat view.
type AgentTranscriptViewPayload struct {
	AgentID              string                   `json:"agent_id"`
	Interactive          bool                     `json:"interactive"`
	ExecutionMode        string                   `json:"execution_mode,omitempty"`
	ContextMode          string                   `json:"context_mode,omitempty"`
	DisplayStartIndex    int                      `json:"display_start_index,omitempty"`
	HiddenInheritedCount int                      `json:"hidden_inherited_count,omitempty"`
	Messages             []AgentTranscriptMessage `json:"messages"`
}

func buildTranscriptMessages(st Settings, messages []provider.Message, agentID string) []AgentTranscriptMessage {
	// Pre-index tool results by tool_call_id so assistant tool_calls carry their output.
	type toolRes struct {
		content string
		isError bool
	}
	toolResults := make(map[string]toolRes)
	for _, message := range messages {
		if message.Role == provider.RoleTool && message.ToolCallID != "" {
			toolResults[message.ToolCallID] = toolRes{
				content: strings.TrimSpace(message.Content),
				isError: message.IsError,
			}
		}
	}

	out := make([]AgentTranscriptMessage, 0, len(messages))
	for _, message := range messages {
		if message.Role == provider.RoleSystem {
			continue
		}
		text := strings.TrimSpace(message.Content)
		if message.Role == provider.RoleTool {
			// Skip tool messages already paired with an assistant tool_call.
			if message.ToolCallID != "" {
				continue
			}
			if text == "" {
				continue
			}
			out = append(out, AgentTranscriptMessage{
				Role:    "tool",
				Author:  "Tool",
				Content: text,
			})
			continue
		}
		var tcs []AgentTranscriptToolCall
		if message.Role == provider.RoleAssistant && len(message.ToolCalls) > 0 {
			tcs = make([]AgentTranscriptToolCall, 0, len(message.ToolCalls))
			for _, tc := range message.ToolCalls {
				item := AgentTranscriptToolCall{
					ID:   tc.ID,
					Name: tc.Name,
					Args: strings.TrimSpace(tc.Args),
				}
				if res, ok := toolResults[tc.ID]; ok {
					item.Result = res.content
					item.IsError = res.isError
				}
				tcs = append(tcs, item)
			}
		}
		if text == "" && len(tcs) == 0 {
			continue
		}
		role := "user"
		author := "You"
		if message.Role == provider.RoleAssistant {
			role = "assistant"
			author = agentID
			if author == "" {
				author = st.ActiveAgentID()
			}
		}
		out = append(out, AgentTranscriptMessage{
			Role:      role,
			Author:    author,
			Content:   text,
			ToolCalls: tcs,
		})
	}
	return out
}

// AgentTranscriptView returns the display-sliced transcript and metadata for agentID.
// Clone sub-agents keep their full inherited history on SubAgent.Messages for the LLM,
// while Messages returned here start at DisplayStartIndex.
func AgentTranscriptView(st Settings, sessionMessages []provider.Message, agentID string) AgentTranscriptViewPayload {
	agentID = strings.TrimSpace(agentID)
	payload := AgentTranscriptViewPayload{
		AgentID:  agentID,
		Messages: []AgentTranscriptMessage{},
	}
	if agent, ok := st.FindSubAgent(agentID); ok {
		payload.Interactive = agent.IsInteractive()
		payload.ExecutionMode = agent.ExecutionMode
		payload.ContextMode = agent.ContextMode
		payload.DisplayStartIndex = agent.DisplayStartIndex
		start := 0
		if agent.ContextMode == SubAgentContextClone && agent.DisplayStartIndex > 0 {
			start = agent.DisplayStartIndex
			if start > len(agent.Messages) {
				start = len(agent.Messages)
			}
			payload.HiddenInheritedCount = len(buildTranscriptMessages(st, agent.Messages[:start], agentID))
		}
		payload.Messages = buildTranscriptMessages(st, agent.Messages[start:], agentID)
		return payload
	}
	if agentID == "" || agentID == st.ActiveAgentID() {
		payload.Interactive = true
		payload.Messages = buildTranscriptMessages(st, sessionMessages, agentID)
		return payload
	}
	return payload
}

// AgentTranscriptMessages returns structured transcript messages for agentID.
func AgentTranscriptMessages(st Settings, sessionMessages []provider.Message, agentID string) []AgentTranscriptMessage {
	view := AgentTranscriptView(st, sessionMessages, agentID)
	if len(view.Messages) == 0 {
		return nil
	}
	return view.Messages
}

func FormatAgentTranscript(st Settings, sessionMessages []provider.Message, agentID string) string {
	entries := AgentTranscriptMessages(st, sessionMessages, agentID)
	var b strings.Builder
	for _, entry := range entries {
		if strings.TrimSpace(entry.Content) == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(entry.Author)
		b.WriteByte('\n')
		b.WriteString(entry.Content)
	}
	return b.String()
}

func cloneSubAgentSeq(in map[string]int) map[string]int {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]int, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
