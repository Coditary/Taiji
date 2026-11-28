package session

import (
	"fmt"
	"sort"
	"strings"
)

const defaultAgentID = "Taiji"

// ActiveAgentID is the agent whose state the current turn reads and writes.
func (s *Settings) ActiveAgentID() string {
	if s == nil {
		return defaultAgentID
	}
	if id := strings.TrimSpace(s.TemplateID); id != "" {
		return id
	}
	if id := unnamedAgentID(s.PrimaryAgentID); id != "" {
		return id
	}
	return defaultAgentID
}

// EnsureAgents gives the primary agent and every council actor a stable id.
func (s *Settings) EnsureAgents() {
	if s == nil {
		return
	}
	if s.AgentStates == nil {
		s.AgentStates = map[string]map[string]string{}
	}
	primary := strings.TrimSpace(s.TemplateID)
	if primary == "" {
		primary = unnamedAgentID(s.PrimaryAgentID)
	}
	s.PrimaryAgentID = primary
	s.renamePlaceholderAgent(primary)
	if _, ok := s.AgentStates[primary]; !ok {
		s.AgentStates[primary] = map[string]string{}
	}
	if len(s.AgentStates[primary]) == 0 && len(s.ActorState) > 0 && primary == s.ActiveAgentID() {
		s.AgentStates[primary] = cloneStringMap(s.ActorState)
	}
	for _, actor := range s.CouncilActors {
		actor = strings.TrimSpace(actor)
		if actor == "" {
			continue
		}
		if _, ok := s.AgentStates[actor]; !ok {
			s.AgentStates[actor] = map[string]string{}
		}
	}
	if active := s.ActiveAgentID(); active == primary {
		if len(s.AgentStates[primary]) > 0 {
			s.ActorState = cloneStringMap(s.AgentStates[primary])
		}
	}
}

// SetAgentStateValue stores one state field for an agent in this session.
// An empty agentID updates the active agent.
func (s *Settings) SetAgentStateValue(agentID, key, value string) error {
	if s == nil {
		return nil
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return nil
	}
	s.EnsureAgents()
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		agentID = s.ActiveAgentID()
	}
	if s.AgentStates[agentID] == nil {
		s.AgentStates[agentID] = map[string]string{}
	}
	if err := s.stateKeyAllowed(agentID, key); err != nil {
		return err
	}
	s.AgentStates[agentID][key] = value
	if agentID == s.ActiveAgentID() {
		s.ActorState = cloneStringMap(s.AgentStates[agentID])
	}
	return nil
}

func (s *Settings) stateKeyAllowed(agentID, key string) error {
	if s == nil {
		return nil
	}
	policy, ok := s.AgentPolicies[agentID]
	if !ok {
		return nil
	}
	for _, defined := range policy.Keys {
		if defined == key {
			return nil
		}
	}
	if _, exists := s.AgentStates[agentID][key]; exists {
		return nil
	}
	if policy.Dynamic {
		return nil
	}
	return fmt.Errorf("state key %q is not defined for agent %s", key, agentID)
}

// FormatAgentStates renders one sidebar line per agent id.
func FormatAgentStates(s Settings) string {
	ids := agentIDsInOrder(s)
	if len(ids) == 0 {
		return ""
	}
	lines := make([]string, 0, len(ids))
	for _, id := range ids {
		state := s.AgentStates[id]
		if len(state) == 0 && id == s.ActiveAgentID() && len(s.ActorState) > 0 {
			state = s.ActorState
		}
		formatted := FormatActorState(state)
		if formatted == "" {
			lines = append(lines, id)
		} else {
			lines = append(lines, id+" · "+formatted)
		}
	}
	return strings.Join(lines, "\n")
}

// RestoreAfterAgentTurn keeps each agent's state when a temporary actor turn ends.
func RestoreAfterAgentTurn(base Settings, live Settings, turnedAgentID string) Settings {
	out := CopySettings(base)
	out.AgentStates = mergeAgentStates(out.AgentStates, live.AgentStates)
	turnedAgentID = strings.TrimSpace(turnedAgentID)
	if turnedAgentID != "" && len(live.ActorState) > 0 {
		if out.AgentStates == nil {
			out.AgentStates = map[string]map[string]string{}
		}
		out.AgentStates[turnedAgentID] = MergeActorState(out.AgentStates[turnedAgentID], live.ActorState)
	}
	out.EnsureAgents()
	if state, ok := out.AgentStates[out.ActiveAgentID()]; ok {
		out.ActorState = cloneStringMap(state)
	}
	return out
}

func agentIDsInOrder(s Settings) []string {
	seen := map[string]bool{}
	var ids []string
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		ids = append(ids, id)
	}
	primary := strings.TrimSpace(s.TemplateID)
	if primary == "" {
		primary = unnamedAgentID(s.PrimaryAgentID)
	}
	add(primary)
	for _, actor := range s.CouncilActors {
		add(actor)
	}
	extra := make([]string, 0)
	for id := range s.AgentStates {
		if !seen[strings.TrimSpace(id)] {
			extra = append(extra, id)
		}
	}
	sort.Strings(extra)
	for _, id := range extra {
		add(id)
	}
	return ids
}

func cloneStringMap(src map[string]string) map[string]string {
	if len(src) == 0 {
		return map[string]string{}
	}
	out := make(map[string]string, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func unnamedAgentID(id string) string {
	id = strings.TrimSpace(id)
	if id == "" || id == "agent-1" {
		return defaultAgentID
	}
	return id
}

func (s *Settings) renamePlaceholderAgent(primary string) {
	if s == nil || primary == "" || primary == "agent-1" {
		return
	}
	if state, ok := s.AgentStates["agent-1"]; ok {
		if s.AgentStates[primary] == nil {
			s.AgentStates[primary] = map[string]string{}
		}
		for key, value := range state {
			if _, exists := s.AgentStates[primary][key]; !exists {
				s.AgentStates[primary][key] = value
			}
		}
		delete(s.AgentStates, "agent-1")
	}
	if policy, ok := s.AgentPolicies["agent-1"]; ok {
		if _, exists := s.AgentPolicies[primary]; !exists {
			s.AgentPolicies[primary] = policy
		}
		delete(s.AgentPolicies, "agent-1")
	}
}

func (s *Settings) recordAgentPolicy(agentID string, schema map[string]string, dynamic bool) {
	if s == nil || (len(schema) == 0 && !dynamic) {
		return
	}
	keys := make([]string, 0, len(schema))
	for key := range schema {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	if s.AgentPolicies == nil {
		s.AgentPolicies = map[string]AgentStatePolicy{}
	}
	s.AgentPolicies[agentID] = AgentStatePolicy{Keys: keys, Dynamic: dynamic}
}

func cloneAgentStates(src map[string]map[string]string) map[string]map[string]string {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]map[string]string, len(src))
	for id, state := range src {
		out[id] = cloneStringMap(state)
	}
	return out
}

func cloneAgentPolicies(src map[string]AgentStatePolicy) map[string]AgentStatePolicy {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]AgentStatePolicy, len(src))
	for id, policy := range src {
		policy.Keys = append([]string(nil), policy.Keys...)
		out[id] = policy
	}
	return out
}

func mergeAgentStates(base, overlay map[string]map[string]string) map[string]map[string]string {
	if len(base) == 0 && len(overlay) == 0 {
		return nil
	}
	out := cloneAgentStates(base)
	if out == nil {
		out = map[string]map[string]string{}
	}
	for id, state := range overlay {
		out[id] = MergeActorState(out[id], state)
	}
	return out
}
