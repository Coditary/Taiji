package session

import (
	"strings"
	"testing"

	"github.com/coditary/taiji/internal/provider"
)

func TestFormatAgentTranscriptShowsThatAgentsTextOnly(t *testing.T) {
	st := Settings{}
	opened := st.OpenSubAgent("laya", true, nil)
	st.KeepSubAgent(opened.ID, []provider.Message{
		{Role: provider.RoleUser, Content: "look here"},
		{Role: provider.RoleAssistant, Content: "only look"},
	})

	got := FormatAgentTranscript(st, []provider.Message{{Role: provider.RoleUser, Content: "parent chat"}}, opened.ID)
	if !strings.Contains(got, "look here") || !strings.Contains(got, "only look") {
		t.Fatalf("sub-agent transcript = %q", got)
	}
	if strings.Contains(got, "parent chat") {
		t.Fatalf("sub-agent transcript included the parent chat: %q", got)
	}

	main := FormatAgentTranscript(st, []provider.Message{{Role: provider.RoleUser, Content: "parent chat"}}, "Taiji")
	if !strings.Contains(main, "parent chat") {
		t.Fatalf("session agent transcript = %q", main)
	}
	if strings.Contains(main, "only look") {
		t.Fatalf("session agent transcript included the sub-agent: %q", main)
	}
}
