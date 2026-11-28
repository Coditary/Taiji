package builtin

import (
	"context"
	"fmt"
	"strings"

	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/tools"
)

// UpdateActorState mutates session actor_state for the active chat.
type UpdateActorState struct{}

func (UpdateActorState) Name() string { return "update_actor_state" }

func (UpdateActorState) Description() string {
	return "Update a key in one agent's state (shown in the TUI sidebar under that agent id). Omit agent_id to update the active agent. Keys from the agent file's state_schema are always allowed. Create a new key only when that agent sets state_dynamic: true."
}

func (UpdateActorState) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"agent_id": map[string]any{"type": "string", "description": "Agent id. Defaults to the active agent."},
			"key":      map[string]any{"type": "string", "description": "State key"},
			"value":    map[string]any{"type": "string", "description": "New value"},
		},
		"required": []string{"key", "value"},
	}
}

func (t UpdateActorState) Run(ctx context.Context, args map[string]any) (string, error) {
	res, err := t.RunWithMetadata(ctx, args)
	return res.Text, err
}

func (UpdateActorState) RunWithMetadata(ctx context.Context, args map[string]any) (tools.RunResult, error) {
	sess, ok := session.ActiveSessionFrom(ctx)
	if !ok {
		return tools.RunResult{}, fmt.Errorf("no active session")
	}
	key := strings.TrimSpace(stringArg(args, "key"))
	value := strings.TrimSpace(stringArg(args, "value"))
	if key == "" {
		return tools.RunResult{}, fmt.Errorf("key is required")
	}
	if err := sess.State.Settings.SetAgentStateValue(stringArg(args, "agent_id"), key, value); err != nil {
		return tools.RunResult{}, err
	}
	if err := sess.Save(); err != nil {
		return tools.RunResult{}, err
	}
	summary := session.FormatAgentStates(sess.State.Settings)
	return tools.RunResult{
		Text: fmt.Sprintf("state[%s]=%s", key, value),
		Data: map[string]any{"actor_state_summary": summary},
	}, nil
}
