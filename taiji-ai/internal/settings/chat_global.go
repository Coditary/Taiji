package settings

import (
	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/session"
	"gopkg.in/yaml.v3"
)

// SaveGlobalChatSettings mirrors embed saveGlobalChatSettings: persist chat-modal prefs globally.
func SaveGlobalChatSettings(st session.Settings) error {
	st.Avatar = ""
	st.ThemeColor = ""
	st.TemplateDisplayName = ""
	st.FewShotExamples = nil
	st.ActorState = nil
	st.AgentStates = nil
	st.AgentPolicies = nil
	st.PrimaryAgentID = ""
	st.SubAgents = nil
	st.SubAgentSeq = nil
	st.FollowUpActor = ""
	st.ChatTools = nil
	st.InteractionMode = ""
	st.ActiveGitBranch = ""
	st.AgentGoalObjective = ""
	st.AgentGoalStatus = ""
	raw, err := yaml.Marshal(st)
	if err != nil {
		return err
	}
	var chat map[string]any
	if err := yaml.Unmarshal(raw, &chat); err != nil {
		return err
	}
	return taijicfg.SaveGlobalChat(chat)
}