package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/coditary/taiji/internal/events"
	"github.com/coditary/taiji/internal/hooks"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/skills"
	"github.com/coditary/taiji/internal/tools"
)

func mergeAllowedSkillNames(pinned, extra []string, allowed func(string) bool) []string {
	if len(pinned) == 0 && len(extra) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" {
			return
		}
		key := strings.ToLower(name)
		if seen[key] {
			return
		}
		if allowed != nil && !allowed(name) {
			return
		}
		seen[key] = true
		out = append(out, name)
	}
	for _, n := range pinned {
		add(n)
	}
	for _, n := range extra {
		add(n)
	}
	return out
}

// runManualSkills loads explicitly requested /skills <name> invocations directly as user
// consent (bypassing the model-facing invoke_skill permission gate while keeping tool.before
// hooks, session disable/allowlists, and permissions on subsequent tool calls intact).
// Returns (messages, failedErr). When failedErr is non-nil, the caller aborts the turn
// cleanly rather than burning tokens calling the LLM after an explicit command failed.
func runManualSkills(
	ctx context.Context,
	hookRunner *hooks.Runner,
	loader *skills.Loader,
	reg *tools.Registry,
	agentRT session.AgentRuntime,
	env hooks.Env,
	step int,
	names []string,
	emit func(events.Event),
	messages []provider.Message,
) ([]provider.Message, error) {
	if len(names) == 0 {
		return messages, nil
	}
	for i, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		argsBytes, _ := json.Marshal(map[string]any{"name": name})
		tc := provider.ToolCall{
			ID:   fmt.Sprintf("manual_skill_%d_%d", step, i+1),
			Name: skills.InvokeSkillToolName,
			Args: string(argsBytes),
		}
		start := time.Now()
		toolData := hooks.ToolData{
			Env:    env,
			Tool:   tc.Name,
			ToolID: tc.ID,
			Args:   tc.Args,
		}
		var loadErr error
		var text string
		data := map[string]any{"manual": true, "skill": name}

		if hookRunner != nil {
			var err error
			toolData, err = hookRunner.RunToolBefore(ctx, toolData)
			if err != nil {
				loadErr = err
			}
		}
		if loadErr == nil && !agentRT.SkillAllowed(name) {
			loadErr = fmt.Errorf("skill %q is disabled for this session", name)
		}
		if loadErr == nil {
			if loader == nil {
				loadErr = fmt.Errorf("skills loader unavailable")
			} else {
				all, err := loader.LoadAll()
				if err != nil {
					loadErr = err
				} else if sk, ok := skills.Find(all, name); !ok {
					loadErr = fmt.Errorf("unknown skill %q", name)
				} else {
					text = skills.FormatInvoked(sk)
					data["skill"] = sk.Name
					data["skills"] = []string{sk.Name}
					name = sk.Name
				}
			}
		}
		durationMs := time.Since(start).Milliseconds()
		out := text
		if loadErr != nil {
			out = "error: " + loadErr.Error()
		}
		emitSingleSkillActivity(emit, step, tc, out, "", false, durationMs, name, data)

		if loadErr != nil {
			return messages, loadErr
		}
		if hookRunner != nil {
			toolData.Output = out
			if updated, hookErr := hookRunner.RunToolAfter(ctx, toolData); hookErr == nil {
				out = updated.Output
			}
		}
		if strings.TrimSpace(out) != "" {
			messages = append(messages,
				provider.Message{
					Role:      provider.RoleAssistant,
					ToolCalls: []provider.ToolCall{tc},
				},
				provider.Message{
					Role:       provider.RoleTool,
					Name:       tc.Name,
					ToolCallID: tc.ID,
					Content:    out,
				},
			)
		}
	}
	return messages, nil
}
