package session

import (
	"fmt"
	"strings"

	"github.com/coditary/taiji/internal/provider"
)

// SubAgent is one delegated run. A temporary agent is removed when its task
// finishes. A persistent agent keeps its transcript and can be asked again.
type SubAgent struct {
	ID         string             `json:"id" yaml:"id"`
	Persona    string             `json:"persona" yaml:"persona"`
	ParentID   string             `json:"parent_id,omitempty" yaml:"parent_id,omitempty"`
	Persistent bool               `json:"persistent" yaml:"persistent"`
	Status     string             `json:"status,omitempty" yaml:"status,omitempty"`
	Messages   []provider.Message `json:"messages,omitempty" yaml:"messages,omitempty"`
}

// SubAgentMeta is the lightweight metadata exposed to UI clients without transcripts.
type SubAgentMeta struct {
	ID         string `json:"id"`
	Persona    string `json:"persona,omitempty"`
	ParentID   string `json:"parent_id,omitempty"`
	Persistent bool   `json:"persistent,omitempty"`
	Status     string `json:"status,omitempty"`
}

// OpenSubAgent reserves the next follow id and keeps the copied transcript.
func (s *Settings) OpenSubAgent(persona string, persistent bool, history []provider.Message) SubAgent {
	return s.OpenSubAgentWithParent(persona, "", persistent, history)
}

// OpenSubAgentWithParent reserves the next follow id with an explicit parent agent id.
func (s *Settings) OpenSubAgentWithParent(persona, parentID string, persistent bool, history []provider.Message) SubAgent {
	if s.SubAgentSeq == nil {
		s.SubAgentSeq = map[string]int{}
	}
	persona = strings.TrimSpace(persona)
	if persona == "" {
		persona = defaultAgentID
	}
	s.SubAgentSeq[persona]++
	agent := SubAgent{
		ID:         fmt.Sprintf("%s:%d", persona, s.SubAgentSeq[persona]),
		Persona:    persona,
		ParentID:   strings.TrimSpace(parentID),
		Persistent: persistent,
		Status:     "running",
		Messages:   cloneMessages(history),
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
		if !s.SubAgents[i].Persistent {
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
			ID:         agent.ID,
			Persona:    agent.Persona,
			ParentID:   agent.ParentID,
			Persistent: agent.Persistent,
			Status:     status,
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
		out[i].Messages = cloneMessages(agent.Messages)
	}
	return out
}

// FormatAgentTranscript is the stored text of one agent, for a read-only view.
// A follow id uses that sub-agent's messages. The session agent uses the open chat.
func FormatAgentTranscript(st Settings, sessionMessages []provider.Message, agentID string) string {
	agentID = strings.TrimSpace(agentID)
	var messages []provider.Message
	if agent, ok := st.FindSubAgent(agentID); ok {
		messages = agent.Messages
	} else if agentID == "" || agentID == st.ActiveAgentID() {
		messages = sessionMessages
	} else {
		return ""
	}
	var b strings.Builder
	for _, message := range messages {
		text := strings.TrimSpace(message.Content)
		if text == "" || message.Role == provider.RoleSystem {
			continue
		}
		label := "You"
		switch message.Role {
		case provider.RoleAssistant:
			label = agentID
			if label == "" {
				label = st.ActiveAgentID()
			}
		case provider.RoleTool:
			label = "Tool"
		}
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(label)
		b.WriteByte('\n')
		b.WriteString(text)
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
