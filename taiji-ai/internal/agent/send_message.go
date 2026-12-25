package agent

import (
	"context"
	"fmt"
	"strings"

	"github.com/coditary/taiji/internal/events"
	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/tools"
)

const sendMessageToolName = "send_message"

func sendMessageAppendix() string {
	return strings.TrimSpace(`## Agent messaging (send_message)

Use send_message to send a non-blocking message to another agent in this session (e.g. a standalone async sub-agent, a sibling, or "parent").
By default (expect_reply=true), the recipient's final answer is sent back to you automatically as a reply when its turn finishes. Set expect_reply=false for fire-and-forget instructions, status updates, or when you are already replying directly to a message. You can also actively call send_message at any time to reply early or send updates (calling send_message to that sender skips duplicate auto-reply for that turn).`)
}

// EnableSendMessage registers the non-blocking send_message tool.
func EnableSendMessage(reg *tools.Registry) {
	if reg == nil {
		return
	}
	reg.Register(SendMessageTool{})
}

// SendMessageTool queues a message in another agent's mailbox without blocking.
type SendMessageTool struct{}

func (SendMessageTool) Name() string { return sendMessageToolName }

func (SendMessageTool) PermissionResources(args map[string]any) []string {
	if msg := strings.TrimSpace(stringArg(args, "message")); msg != "" {
		return []string{msg}
	}
	return nil
}

func (SendMessageTool) PermissionTarget(args map[string]any) string {
	if to := strings.TrimSpace(stringArg(args, "to")); to != "" {
		return "→ " + to
	}
	return ""
}

func (SendMessageTool) Description() string {
	return "Send a non-blocking message to another agent in this session (by agent id such as Researcher:1, Taiji, or 'parent'). " +
		"The message is queued and wakes the recipient if idle. By default expect_reply=true so the recipient's final answer is automatically sent back to you; set expect_reply=false for fire-and-forget instructions or explicit replies."
}

func (SendMessageTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"to": map[string]any{
				"type":        "string",
				"description": "Recipient agent id (e.g. Researcher:1, Taiji, or 'parent').",
			},
			"message": map[string]any{
				"type":        "string",
				"description": "Message text to queue for the recipient agent.",
			},
			"expect_reply": map[string]any{
				"type":        "boolean",
				"description": "If true (default), the recipient's final answer is automatically returned to you when its turn ends (without looping). Set false for fire-and-forget instructions, status updates, or when replying directly.",
			},
		},
		"required": []string{"to", "message"},
	}
}

func (SendMessageTool) Run(ctx context.Context, args map[string]any) (string, error) {
	toRaw := strings.TrimSpace(stringArg(args, "to"))
	text := strings.TrimSpace(stringArg(args, "message"))
	if toRaw == "" {
		return "", fmt.Errorf("to is required")
	}
	if text == "" {
		return "", fmt.Errorf("message is required")
	}

	sess, _ := session.ActiveSessionFrom(ctx)
	primaryID := "Taiji"
	if sess != nil {
		primaryID = sess.State.Settings.ActiveAgentID()
	}
	senderID := AgentIDFrom(ctx)
	if senderID == "" {
		senderID = primaryID
	}
	parentID := AgentParentIDFrom(ctx)
	targetID := ResolveAgentTarget(toRaw, senderID, parentID, primaryID)
	if sess != nil {
		canonical, ok := resolveCanonicalSessionAgent(sess, primaryID, targetID)
		if !ok {
			return "", fmt.Errorf("unknown agent %q; available: %s", toRaw, strings.Join(listSessionAgentIDs(sess, primaryID), ", "))
		}
		targetID = canonical
	}
	expectReply := true
	if rawExpect, ok := args["expect_reply"]; ok {
		if b, ok := rawExpect.(bool); ok {
			expectReply = b
		}
	}
	hop := AgentHopFrom(ctx)

	bus := AgentBusFrom(ctx)
	if bus == nil && sess != nil {
		bus = SessionBus(sess.State.ID)
	}
	if bus == nil {
		return "", fmt.Errorf("agent bus unavailable")
	}
	if err := bus.SendEnvelope(AgentMessage{
		From:        senderID,
		To:          targetID,
		Text:        text,
		Hop:         hop,
		ExpectReply: expectReply,
	}); err != nil {
		return "", err
	}
	if tracker := SentTargetsTrackerFrom(ctx); tracker != nil {
		tracker.Record(targetID)
	}
	if emit := EventEmitterFrom(ctx); emit != nil {
		emit(events.Event{
			Type: events.TypeAgentMessage,
			Text: text,
			Data: map[string]any{
				"from":         senderID,
				"to":           targetID,
				"hop":          hop,
				"expect_reply": expectReply,
				"subagent_id":  senderID,
			},
		})
	}
	if expectReply {
		return fmt.Sprintf("Queued message for %s (reply expected automatically).", targetID), nil
	}
	return fmt.Sprintf("Queued message for %s.", targetID), nil
}

func resolveCanonicalSessionAgent(sess *session.Session, primaryID, raw string) (string, bool) {
	if sess == nil {
		return raw, true
	}
	needle := strings.TrimSpace(raw)
	if strings.EqualFold(needle, primaryID) || strings.EqualFold(needle, "Taiji") {
		if primaryID != "" {
			return primaryID, true
		}
		return "Taiji", true
	}
	for _, sa := range sess.State.Settings.SubAgents {
		if strings.EqualFold(sa.ID, needle) {
			return sa.ID, true
		}
	}
	// Unique persona fallback (e.g. "Worker" when only "Worker:1" exists).
	match := ""
	count := 0
	for _, sa := range sess.State.Settings.SubAgents {
		if strings.EqualFold(sa.Persona, needle) {
			match = sa.ID
			count++
		}
	}
	if count == 1 {
		return match, true
	}
	return "", false
}

func listSessionAgentIDs(sess *session.Session, primaryID string) []string {
	out := []string{}
	if primaryID != "" {
		out = append(out, primaryID)
	}
	if sess != nil {
		for _, sa := range sess.State.Settings.SubAgents {
			out = append(out, sa.ID)
		}
	}
	return out
}
