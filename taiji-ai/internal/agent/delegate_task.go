package agent

import (
	"context"
	"fmt"
	"strings"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/events"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/question"
	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/tools"
	"github.com/coditary/taiji/internal/tools/builtin"
)

const delegateTaskToolName = "delegate_task"

var defaultDelegateToolsAllow = []string{
	"list_dir", "read_file", "file_outline", "glob_search", "workspace_find", "grep", "rag_search", "web_fetch", "git_inspect",
}

func delegateControlAppendix() string {
	return strings.TrimSpace(`## Sub-agents (delegate_task)

Call delegate_task when work should run as its own agent. The first line of the tool result is the follow id, such as Taiji:1. That id is listed under Agents while the sub-agent exists.

- Omit agent to use the active session agent. When this chat has no other agent, that agent is Taiji.
- Set agent to a name to start that agent. An agent file supplies its instructions in front of prompt. A name without a file uses prompt as its first instruction.
- Defaults: context_mode="clone" (copies this chat as context) and execution_mode="sync" (one-way, read-only sub-agent nested under its parent).
- Set context_mode="clean" for a fresh context without copying this chat.
- Set persistent=true and execution_mode="async" for a standalone interactive sub-agent at the top level of Agents that the user can message directly and bidirectionally (starts immediately in the background and reports back via send_message / mailbox).
- Use send_message to communicate with running or idle agents in both directions without blocking.
- Omit persistent, or set it false, for a temporary sub-agent. It leaves Agents when the task finishes. The answer stays in this chat.
- Set persistent true to keep the sub-agent. Ask it again with continue_id set to its follow id and prompt set to the next question.`)
}

const defaultSubAgentSystemPrompt = `You are a focused research sub-agent for Taiji.

Use the available read-only tools to gather facts from the workspace or indexed docs.
When you have enough information, reply with a concise summary for the parent agent.
Do not ask the user questions. Do not attempt file writes or shell commands.`

// DelegateTaskConfig wires delegate_task into the tool registry.
type DelegateTaskConfig struct {
	Providers *provider.Registry
	MainTools *tools.Registry
	Config    *taijicfg.Config
	WorkDir   string
}

// EnableDelegateTask registers delegate_task when dependencies are present.
func EnableDelegateTask(reg *tools.Registry, cfg DelegateTaskConfig) {
	if reg == nil || cfg.Providers == nil || cfg.MainTools == nil {
		return
	}
	reg.Register(DelegateTask{cfg: cfg})
}

// DelegateTask runs an isolated short agent loop for sub-tasks.
type DelegateTask struct {
	cfg DelegateTaskConfig
}

func (DelegateTask) Name() string { return delegateTaskToolName }

func (DelegateTask) Description() string {
	return "Start a sub-agent and return its answer. " +
		"Omit agent to use the active session agent (Taiji when none is set). " +
		"Set agent to start a named agent; its instructions go at the front of the task. " +
		"context_mode defaults to 'clone' (copies the current chat); set 'clean' for a fresh empty context. " +
		"execution_mode defaults to 'sync' (one-way, read-only sub-agent nested under its parent); " +
		"set execution_mode='async' (together with persistent=true) to create a standalone interactive agent at the top level of Agents that the user can chat with directly. " +
		"persistent=false (default) removes the agent from the Agents list when the task finishes; the answer stays in this chat. " +
		"persistent=true keeps the agent so a later call can pass continue_id and ask it more. " +
		"The follow id (for example Taiji:1) is the first line of the result and appears under Agents while the agent exists."
}

func (DelegateTask) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"prompt": map[string]any{
				"type":        "string",
				"description": "Task, or the next question for a persistent sub-agent",
			},
			"agent": map[string]any{
				"type":        "string",
				"description": "Agent to start. Empty uses the active session agent.",
			},
			"persistent": map[string]any{
				"type":        "boolean",
				"description": "Keep the sub-agent after this task so it can be asked again. Default false.",
			},
			"context_mode": map[string]any{
				"type":        "string",
				"enum":        []string{"clone", "clean"},
				"description": "Default 'clone' (copies the parent chat as context). Use 'clean' to start with a fresh empty context.",
			},
			"execution_mode": map[string]any{
				"type":        "string",
				"enum":        []string{"sync", "async"},
				"description": "Default 'sync' (one-way, read-only sub-agent nested under its parent). Use 'async' (with persistent=true) for a standalone interactive top-level agent.",
			},
			"continue_id": map[string]any{
				"type":        "string",
				"description": "Follow id of a persistent sub-agent to continue, such as Taiji:1.",
			},
			"tools_allow": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string"},
				"description": "Optional tool names. Default: the parent tools except delegate_task.",
			},
		},
		"required": []string{"prompt"},
	}
}

func (t DelegateTask) Run(ctx context.Context, args map[string]any) (string, error) {
	prompt, _ := args["prompt"].(string)
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return "", fmt.Errorf("prompt is required")
	}
	sess, _ := session.ActiveSessionFrom(ctx)
	continueID := strings.TrimSpace(stringArg(args, "continue_id"))
	persistent := boolArg(args["persistent"])
	rawExecMode := strings.ToLower(strings.TrimSpace(stringArg(args, "execution_mode")))
	explicitAsync := rawExecMode == session.SubAgentModeAsync
	execMode := rawExecMode
	if execMode != session.SubAgentModeAsync && execMode != session.SubAgentModeSync {
		if persistent {
			execMode = session.SubAgentModeAsync
		} else {
			execMode = session.SubAgentModeSync
		}
	}
	contextMode := strings.ToLower(strings.TrimSpace(stringArg(args, "context_mode")))
	if contextMode != session.SubAgentContextClean && contextMode != session.SubAgentContextClone {
		contextMode = session.SubAgentContextClone
	}
	persona := strings.TrimSpace(stringArg(args, "agent"))
	if persona == "" && sess != nil {
		persona = sess.State.Settings.ActiveAgentID()
	}
	if persona == "" {
		persona = "Taiji"
	}

	active := "Taiji"
	if sess != nil {
		active = sess.State.Settings.ActiveAgentID()
	}

	providerID, model := chatProviderAndModel(ctx, t.cfg.Config)
	system := strings.TrimSpace(systemPrefixFrom(ctx))
	if system == "" {
		system = defaultSubAgentSystemPrompt
	}
	var savedToolsAllow []string
	if _, ok := args["tools_allow"]; ok {
		savedToolsAllow = parseToolsAllow(args)
	}

	var history []provider.Message
	var agent session.SubAgent
	opened := false
	if continueID != "" {
		if sess == nil {
			return "", fmt.Errorf("no active session")
		}
		found, ok := sess.State.Settings.FindSubAgent(continueID)
		if !ok || !found.Persistent {
			return "", fmt.Errorf("sub-agent %s is not available", continueID)
		}
		agent = found
		if agent.ParentID == "" {
			agent.ParentID = active
		}
		history = append([]provider.Message(nil), found.Messages...)
		persona = found.Persona
	} else if sess != nil {
		if contextMode == session.SubAgentContextClone {
			history = append([]provider.Message(nil), sess.State.Messages...)
		}
		agent = sess.State.Settings.OpenSubAgentWithOptions(session.SubAgentOpenOptions{
			Persona:       persona,
			ParentID:      active,
			Persistent:    persistent,
			ExecutionMode: execMode,
			ContextMode:   contextMode,
			ToolsAllow:    savedToolsAllow,
			Model:         model,
			SystemPrompt:  system,
			History:       history,
		})
		opened = true
		persona = agent.Persona
	} else {
		agent = session.SubAgent{
			ID:            persona + ":1",
			Persona:       persona,
			ParentID:      active,
			Persistent:    persistent,
			ExecutionMode: execMode,
			ContextMode:   contextMode,
			ToolsAllow:    savedToolsAllow,
			Model:         model,
			SystemPrompt:  system,
		}
	}

	goal := prompt
	if continueID == "" && persona != active {
		if extra := session.PersonaPrompt(t.cfg.WorkDir, persona); extra != "" {
			goal = extra + "\n\n" + prompt
		} else {
			goal = "[Agent " + persona + "]\n" + prompt
		}
	}

	emitSubAgent(ctx, agent, "running", prompt)
	parentSession := builtin.ToolSessionIDFrom(ctx)
	bus := AgentBusFrom(ctx)
	if bus == nil && sess != nil {
		bus = SessionBus(sess.State.ID)
	}
	subCtx, _ := subSessionContext(ctx, parentSession)
	if parentSession != "" {
		subCtx = builtin.WithToolSessionID(subCtx, session.AgentTodoScopeID(parentSession, agent.ID))
	}
	subCtx = WithAgentID(subCtx, agent.ID)
	subCtx = WithAgentParentID(subCtx, agent.ParentID)
	subCtx = WithAgentBus(subCtx, bus)

	maxSteps := 8
	if rt, ok := session.RunContextFrom(ctx); ok && rt.MaxSteps > 0 {
		maxSteps = rt.MaxSteps
	}
	subID := agent.ID
	emitFn := EventEmitterFrom(ctx)
	emitSubEvent := func(ev events.Event) {
		if ev.Data == nil {
			ev.Data = map[string]any{}
		}
		ev.Data["subagent_id"] = subID
		if emitFn != nil {
			emitFn(ev)
		}
	}
	subCtx = question.AttachRun(subCtx, question.RunConfig{
		SessionID: parentSession,
		OnAsk: func(r question.Request) {
			emitSubEvent(events.Event{
				Type:      events.TypeUserPrompt,
				SessionID: parentSession,
				IsAskUser: true,
				Data: map[string]any{
					"request_id": r.ID,
					"questions":  r.Questions,
				},
			})
		},
	})
	runSub := func(runCtx context.Context) (*RunResult, error) {
		release := delegateSlots.acquire(parentSession)
		defer release()
		return Run(runCtx, RunRequest{
			Goal:       goal,
			ProviderID: providerID,
			Model:      model,
			Providers:  t.cfg.Providers,
			Tools:      subAgentTools(t.cfg.MainTools, args),
			Config:     t.cfg.Config,
			WorkDir:    t.cfg.WorkDir,
			History:    history,
			EventHandler: func(ev events.Event) {
				switch ev.Type {
				case events.TypeDone, events.TypeTurnMetrics, events.TypeMessage:
					return
				}
				emitSubEvent(ev)
			},
			StreamDelta: func(delta string) error {
				if delta == "" {
					return nil
				}
				emitSubEvent(events.Event{
					Type: events.TypeMessage,
					Text: delta,
					Data: map[string]any{"delta": true},
				})
				return nil
			},
			StreamThinkDelta: func(delta string) error {
				if delta == "" {
					return nil
				}
				emitSubEvent(events.Event{
					Type: events.TypeThinkDelta,
					Text: delta,
				})
				return nil
			},
			StreamThoughtStart: func(thoughtNum int) error {
				emitSubEvent(events.Event{
					Type: events.TypeThoughtStart,
					Data: map[string]any{"thought_num": thoughtNum},
				})
				return nil
			},
			SubRun: SubRunConfig{
				Enabled:          true,
				MaxSteps:         maxSteps,
				SkipTurnRouter:   true,
				SkipHooks:        true,
				SkipMemoryPasses: true,
				SystemPrompt:     system,
			},
		})
	}

	// Explicitly requested execution_mode="async" returns immediately and delivers its
	// completion message back to its parent via the session mailbox.
	if explicitAsync && continueID == "" && sess != nil {
		asyncCtx := context.WithoutCancel(subCtx)
		parentID := agent.ParentID
		if parentID == "" {
			parentID = active
		}
		go func() {
			res, err := runSub(asyncCtx)
			if err != nil {
				emitSubAgent(ctx, agent, "error", "")
				if bus != nil {
					_ = bus.SendEnvelope(AgentMessage{
						From:        agent.ID,
						To:          parentID,
						Text:        "Async task failed: " + err.Error(),
						Hop:         0,
						IsReply:     true,
						ExpectReply: false,
					})
				}
				return
			}
			transcript := conversationAfterSystem(res.Messages)
			sess.State.Settings.KeepSubAgent(agent.ID, transcript)
			_ = sess.Save()
			emitSubAgent(ctx, agent, "idle", "")
			answer := strings.TrimSpace(res.Answer)
			if answer == "" {
				answer = "(completed with empty answer)"
			}
			if bus != nil {
				_ = bus.SendEnvelope(AgentMessage{
					From:        agent.ID,
					To:          parentID,
					Text:        answer,
					Hop:         0,
					IsReply:     true,
					ExpectReply: false,
				})
			}
			if emitFn != nil {
				emitFn(events.Event{
					Type: events.TypeAgentMessage,
					Text: answer,
					Data: map[string]any{
						"from":         agent.ID,
						"to":           parentID,
						"is_reply":     true,
						"expect_reply": false,
						"subagent_id":  agent.ID,
					},
				})
			}
		}()
		return fmt.Sprintf("%s\nStarted async sub-agent %s. Use send_message to communicate; its result will be queued automatically.", agent.ID, agent.ID), nil
	}

	res, err := runSub(subCtx)
	if err != nil {
		if opened && sess != nil {
			sess.State.Settings.DropSubAgent(agent.ID)
		}
		emitSubAgent(ctx, agent, "gone", "")
		return "", err
	}
	transcript := conversationAfterSystem(res.Messages)
	if sess != nil {
		sess.State.Settings.KeepSubAgent(agent.ID, transcript)
		_ = sess.Save()
	}
	status := "gone"
	if persistent || continueID != "" {
		status = "idle"
	}
	emitSubAgent(ctx, agent, status, "")
	answer := strings.TrimSpace(res.Answer)
	if answer == "" {
		return agent.ID, nil
	}
	return agent.ID + "\n" + answer, nil
}

func emitSubAgent(ctx context.Context, agent session.SubAgent, status, prompt string) {
	emit := EventEmitterFrom(ctx)
	if emit == nil || agent.ID == "" {
		return
	}
	data := map[string]any{
		"id":                  agent.ID,
		"persona":             agent.Persona,
		"parent_id":           agent.ParentID,
		"status":              status,
		"persistent":          agent.Persistent || status == "idle",
		"interactive":         agent.IsInteractive(),
		"execution_mode":      agent.ExecutionMode,
		"context_mode":        agent.ContextMode,
		"display_start_index": agent.DisplayStartIndex,
	}
	if strings.TrimSpace(prompt) != "" {
		data["prompt"] = strings.TrimSpace(prompt)
	}
	emit(events.Event{
		Type: events.TypeSubAgent,
		Text: agent.ID,
		Data: data,
	})
}

func conversationAfterSystem(messages []provider.Message) []provider.Message {
	if len(messages) > 0 && messages[0].Role == provider.RoleSystem {
		messages = messages[1:]
	}
	out := make([]provider.Message, len(messages))
	copy(out, messages)
	return out
}

func subAgentTools(main *tools.Registry, args map[string]any) *tools.Registry {
	if _, ok := args["tools_allow"]; ok {
		filtered := tools.FilterRegistry(main, parseToolsAllow(args))
		return dropDelegateTool(filtered)
	}
	return dropDelegateTool(main)
}

func dropDelegateTool(main *tools.Registry) *tools.Registry {
	sub := tools.NewRegistry()
	if main == nil {
		return sub
	}
	for _, tool := range main.List() {
		if tool.Name() == delegateTaskToolName {
			continue
		}
		sub.Register(tool)
	}
	sub.SetPermission(main.Permission())
	return sub
}

func stringArg(args map[string]any, key string) string {
	v, _ := args[key].(string)
	return v
}

func boolArg(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		return strings.EqualFold(strings.TrimSpace(t), "true") || t == "1"
	default:
		return false
	}
}

func chatProviderAndModel(ctx context.Context, cfg *taijicfg.Config) (providerID, model string) {
	sess, ok := session.ActiveSessionFrom(ctx)
	if !ok || sess == nil {
		return "", ""
	}
	return sess.ResolveProviderID(cfg), sess.AgentRuntimeForRun(cfg).Model
}

func parseToolsAllow(args map[string]any) []string {
	raw, ok := args["tools_allow"]
	if !ok {
		return defaultDelegateToolsAllow
	}
	switch v := raw.(type) {
	case []string:
		if len(v) == 0 {
			return defaultDelegateToolsAllow
		}
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		if len(out) == 0 {
			return defaultDelegateToolsAllow
		}
		return out
	default:
		return defaultDelegateToolsAllow
	}
}
