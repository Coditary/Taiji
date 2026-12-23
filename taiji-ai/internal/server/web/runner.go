package web

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/coditary/taiji/internal/agent"
	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/events"
	"github.com/coditary/taiji/internal/question"
	"github.com/coditary/taiji/internal/runtime"
	"github.com/coditary/taiji/internal/session"
)

// Runner starts agent runs bound to the hub.
type Runner struct {
	hub *Hub
	rt  *runtime.Runtime
}

// StartChat begins an asynchronous admin agent run for sessionID.
func (r *Runner) StartChat(ctx context.Context, projectRoot, sessionID, goal, providerID, think string) (string, error) {
	return r.StartChatForOwner(ctx, ownerAdmin, projectRoot, sessionID, goal, providerID, think, false)
}

// StartChatForOwner begins an asynchronous agent run scoped to ownerKey.
// When chatOnly is true, all filesystem/shell/MCP/RAG/memory/hooks/skills tools are stripped.
func (r *Runner) StartChatForOwner(ctx context.Context, ownerKey, projectRoot, sessionID, goal, providerID, think string, chatOnly bool) (string, error) {
	return r.StartChatForOwnerWithPolicy(ctx, ownerKey, projectRoot, sessionID, goal, providerID, think, chatOnly, ResolveEffectivePolicy(!chatOnly, nil))
}

// StartChatForOwnerWithPolicy begins an asynchronous agent run and enforces policy limits before execution.
func (r *Runner) StartChatForOwnerWithPolicy(ctx context.Context, ownerKey, projectRoot, sessionID, goal, providerID, think string, chatOnly bool, policy EffectivePolicy) (string, error) {
	if r == nil || r.hub == nil || r.rt == nil {
		return "", fmt.Errorf("runner not configured")
	}
	ownerKey = normalizeOwnerKey(ownerKey)
	goal = strings.TrimSpace(goal)
	if goal == "" {
		return "", fmt.Errorf("goal is required")
	}
	sess, err := session.Load(projectRoot, sessionID)
	if err != nil {
		return "", err
	}
	if providerID == "" {
		providerID = sess.State.Provider
	}
	if providerID == "" && r.rt.Config != nil {
		providerID = r.rt.Config.DefaultProvider
	}

	runID := fmt.Sprintf("run_%d", time.Now().UnixNano())
	runCtx, cancel := context.WithCancel(context.Background())
	if err := r.hub.beginRunForOwner(ownerKey, sessionID, runID, goal, cancel); err != nil {
		cancel()
		return "", err
	}

	r.hub.BroadcastForOwner(ownerKey, sessionID, "turn_start", map[string]string{
		"run_id":       runID,
		"goal":         goal,
		"user_sent_at": time.Now().UTC().Format(time.RFC3339Nano),
	})

	go func() {
		defer cancel()
		defer r.hub.endRun(ownerKey, sessionID)

		if !chatOnly && r.rt.Questions != nil {
			r.rt.Questions.SetPrompter(nil)
		}

		req := agent.RunRequest{
			Goal:       goal,
			Think:      think,
			ProviderID: providerID,
			Session:    sess,
			Providers:  r.rt.Providers,
			WorkDir:    projectRoot,
			StreamDelta: func(delta string) error {
				r.hub.appendDelta(ownerKey, sessionID, delta)
				r.hub.BroadcastForOwner(ownerKey, sessionID, "delta", map[string]string{"text": delta})
				return nil
			},
			StreamThoughtStart: func(thoughtNum int) error {
				r.hub.BroadcastForOwner(ownerKey, sessionID, "think_start", map[string]int{"thought_num": thoughtNum})
				return nil
			},
			StreamThinkDelta: func(delta string) error {
				r.hub.appendThink(ownerKey, sessionID, delta)
				r.hub.BroadcastForOwner(ownerKey, sessionID, "think_delta", map[string]string{"text": delta})
				return nil
			},
			EventHandler: func(ev events.Event) {
				r.hub.appendEvent(ownerKey, sessionID, ev)
				if !chatOnly && ev.Type == events.TypeUserPrompt && ev.IsAskUser {
					r.broadcastQuestionAsked(ownerKey, sessionID, ev)
				}
				r.hub.BroadcastForOwner(ownerKey, sessionID, "event", ev)
				if shouldRefreshContext(ev) {
					r.hub.BroadcastContextUpdatedForOwner(ownerKey, sessionID)
				}
			},
		}

		if chatOnly {
			// Policy-filtered run: naturally empty tool registry for default chat-only groups,
			// or ONLY allowed/ask non-shell tools with canonical folder guards when granted by group policy.
			req.Tools = buildPolicyFilteredRegistry(r.rt.Tools, sess, policy, projectRoot)
			req.Config = clampSessionForExecution(chatOnlyConfigClone(r.rt.Config, projectRoot), sess, policy)
		} else {
			req.Tools = r.rt.Tools
			req.Skills = r.rt.Skills
			req.SkillsCatalog = r.rt.SkillsCatalog
			req.Config = clampSessionForExecution(r.rt.Config, sess, policy)
			req.RAG = r.rt.RAG
			req.Memory = r.rt.Memory
			req.MCP = r.rt.MCP
			req.DecisionProfiles = r.rt.DecisionProfiles
			req.PackIndex = r.rt.PackIndex
			req.Hooks = r.rt.Hooks
			req.Questions = r.rt.Questions
		}

		result, runErr := agent.Run(runCtx, req)

		ok := runErr == nil
		answer := ""
		var metrics *session.TurnMetrics
		if result != nil {
			answer = result.Answer
			m := result.Metrics
			metrics = &session.TurnMetrics{
				TotalDurationMs:      m.TotalDurationMs,
				WaitDurationMs:       m.WaitDurationMs,
				ThinkingDurationMs:   m.ThinkingDurationMs,
				GenerationDurationMs: m.GenerationDurationMs,
				OutputTokens:         m.OutputTokens,
				InputTokens:          m.InputTokens,
				EstimatedCostUSD:     m.EstimatedCostUSD,
				TokensPerSec:         m.TokensPerSec,
				HadThinking:          m.HadThinking,
				ToolCalls:            m.ToolCalls,
				ToolDurationMs:       m.ToolDurationMs,
				Steps:                m.Steps,
				ContextTokens:        m.ContextTokens,
				ContextWindow:        m.ContextWindow,
				ContextUsedPct:       m.ContextUsedPct,
				Provider:             m.Provider,
				Model:                m.Model,
				ThinkingLevel:        m.ThinkingLevel,
			}
		}
		if saveErr := sess.Save(); saveErr != nil && runErr == nil {
			runErr = saveErr
			ok = false
		}

		payload := map[string]any{
			"run_id": runID,
			"ok":     ok,
			"answer": answer,
		}
		if runErr != nil {
			payload["error"] = runErr.Error()
		}
		if metrics != nil {
			payload["metrics"] = metrics
		}
		r.hub.BroadcastForOwner(ownerKey, sessionID, "turn_done", payload)
		r.hub.BroadcastForOwner(ownerKey, sessionID, "sidebar_updated", map[string]any{})
		r.hub.BroadcastContextUpdatedForOwner(ownerKey, sessionID)
	}()

	return runID, nil
}

func chatOnlyConfigClone(cfg *taijicfg.Config, userRoot string) *taijicfg.Config {
	if cfg == nil {
		return &taijicfg.Config{Root: userRoot}
	}
	f := false
	clone := *cfg
	clone.Root = userRoot
	clone.Agent.SystemPrompt = ""
	clone.Memory.Enabled = &f
	clone.RAG.Enabled = &f
	clone.Decisions.Enabled = &f
	clone.Hooks = taijicfg.HooksConfig{}
	clone.MCP = taijicfg.MCPConfig{}
	clone.Skills = taijicfg.SkillsConfig{}
	return &clone
}

func (r *Runner) broadcastQuestionAsked(ownerKey, sessionID string, ev events.Event) {
	if r.rt == nil || r.rt.Questions == nil || ev.Data == nil {
		return
	}
	id, _ := ev.Data["request_id"].(string)
	if id == "" {
		return
	}
	for _, req := range r.rt.Questions.ListPending() {
		if req.ID == id {
			r.hub.BroadcastForOwner(ownerKey, sessionID, "question_asked", req)
			return
		}
	}
	// Fallback before pending registration completes.
	req := question.Request{ID: id, SessionID: sessionID}
	if qs, ok := ev.Data["questions"].([]question.Info); ok {
		req.Questions = qs
	}
	r.hub.BroadcastForOwner(ownerKey, sessionID, "question_asked", req)
}

func shouldRefreshContext(ev events.Event) bool {
	switch ev.Type {
	case events.TypeToolCall, events.TypeObservation:
		name := strings.ToLower(strings.TrimSpace(ev.ToolName))
		return name == "todo_plan" || name == "update_actor_state" || name == "delegate_task"
	default:
		return false
	}
}

// CancelSession cancels the active admin run for sessionID (idempotent).
func (r *Runner) CancelSession(sessionID string) bool {
	return r.CancelSessionForOwner(ownerAdmin, sessionID)
}

// CancelSessionForOwner cancels the active run for ownerKey + sessionID (idempotent).
func (r *Runner) CancelSessionForOwner(ownerKey, sessionID string) bool {
	if r == nil || r.hub == nil {
		return false
	}
	return r.hub.cancelRun(ownerKey, sessionID)
}
