package agent

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/coditary/taiji/internal/agentsdoc"
	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/decisions"
	"github.com/coditary/taiji/internal/events"
	"github.com/coditary/taiji/internal/hooks"
	"github.com/coditary/taiji/internal/memory"
	"github.com/coditary/taiji/internal/packs"
	"github.com/coditary/taiji/internal/permissions"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/question"
	"github.com/coditary/taiji/internal/rag"
	"github.com/coditary/taiji/internal/router"
	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/skills"
	"github.com/coditary/taiji/internal/tools"
	"github.com/coditary/taiji/internal/tools/builtin"
	"github.com/coditary/taiji/internal/tools/dynamic"
	"github.com/coditary/taiji/internal/tools/mcp"
)

// RunRequest configures a single agent run.
type RunRequest struct {
	Goal string
	// Think is the user-selected thinking level for this run. Empty keeps the driver default.
	Think string
	// Model overrides the provider default when the run has no session, as with a sub-agent.
	Model string
	// History is a copied transcript placed after the system prompt. The goal is appended after it.
	History []provider.Message
	// DisplayGoal is the raw composer text (may include @-mentions); persisted for the TUI.
	DisplayGoal        string
	// SystemPromptSections optionally overrides the base system prompt sections for this run (useful for tests/A-B evals).
	SystemPromptSections *taijicfg.SystemPromptSections
	ProviderID           string
	SkillNames         []string
	Session            *session.Session
	Providers          *provider.Registry
	Tools              *tools.Registry
	Skills             *skills.Loader
	SkillsCatalog      *skills.Catalog
	Config             *taijicfg.Config
	RAG                *rag.Service
	Memory             *memory.Service
	MCP                *mcp.Bridge
	DecisionProfiles   *decisions.Loader
	PackIndex          *packs.Index
	Hooks              *hooks.Runner
	Questions          *question.Service
	WorkDir            string
	EventHandler       func(events.Event)
	StreamDelta        func(delta string) error
	StreamThinkDelta   func(delta string) error
	StreamThoughtStart func(thoughtNum int) error
	StreamEnd          func() error
	SubRun             SubRunConfig
}

// RunResult is the final agent output.
type RunResult struct {
	Answer   string
	Steps    int
	Messages []provider.Message
	Metrics  RunMetrics
}

// Run executes the agent loop until completion or max steps.
func Run(ctx context.Context, req RunRequest) (*RunResult, error) {
	metrics := newRunMetricsCollector()
	if req.Providers == nil {
		return nil, fmt.Errorf("provider registry is required")
	}
	if req.Tools == nil {
		return nil, fmt.Errorf("tool registry is required")
	}
	providerID := strings.TrimSpace(req.ProviderID)
	if providerID == "" && req.Session != nil {
		providerID = req.Session.ResolveProviderID(req.Config)
	}
	p, err := req.Providers.Get(providerID)
	if err != nil {
		p, err = req.Providers.Default()
		if err != nil {
			return nil, err
		}
		providerID = p.ID()
	}

	agentRT := session.AgentRuntime{}
	if req.Session != nil {
		agentRT = req.Session.AgentRuntimeForRun(req.Config)
	} else if req.Config != nil {
		agentRT = (&session.Session{}).AgentRuntimeForRun(req.Config)
	}
	maxSteps := agentRT.MaxSteps
	if req.SubRun.Enabled && req.SubRun.MaxSteps > 0 {
		maxSteps = req.SubRun.MaxSteps
	}
	cotMode := agentRT.ChainOfThought
	systemPrompt := taijicfg.DefaultSystemPrompt()
	if req.SubRun.Enabled {
		systemPrompt = strings.TrimSpace(req.SubRun.SystemPrompt)
		if systemPrompt == "" {
			systemPrompt = defaultSubAgentSystemPrompt
		}
	} else if req.SystemPromptSections != nil {
		systemPrompt = req.SystemPromptSections.Build()
		if req.Config != nil {
			if appendix := cotMode.SystemPromptAppendix(); appendix != "" {
				systemPrompt += appendix
			}
		}
	} else if req.Config != nil {
		if sp := strings.TrimSpace(req.Config.Agent.SystemPrompt); sp != "" {
			systemPrompt = sp
		} else if usesTaggedCoT(cotMode) {
			systemPrompt = taijicfg.DefaultTaggedCoTSystemPrompt()
		}
		if appendix := cotMode.SystemPromptAppendix(); appendix != "" {
			systemPrompt += appendix
		}
	}
	if !req.SubRun.Enabled {
		if extra := strings.TrimSpace(agentRT.SystemPromptExtra); extra != "" {
			systemPrompt += "\n\n" + extra
		}
		if preset := strings.TrimSpace(sessionPresentationPreset(req.Session)); preset != "" {
			if appendix := presentationPromptAppendix(preset); appendix != "" {
				systemPrompt += "\n\n" + appendix
			}
		}
		if usesTaggedCoT(cotMode) && userRequestsThinking(req.Goal) {
			systemPrompt += "\n\n" + explicitThinkingRequestAppendix()
		}
		if shouldUseThoughtChain(req.Goal, cotMode) {
			systemPrompt += "\n\n" + chainOnePerMessageAppendix()
		}
		if appendix, err := loadAgentsAppendix(projectWorkspaceRoot(req)); err != nil {
			return nil, err
		} else if appendix != "" {
			systemPrompt += "\n\n" + appendix
		}
		if appendix := rag.SystemPromptAppendix(req.RAG); appendix != "" {
			systemPrompt += "\n\n" + appendix
		}
		if agentRT.MemoryEnabled {
			if appendix := memory.SystemPromptAppendix(req.Memory); appendix != "" {
				systemPrompt += "\n\n" + appendix
			}
		}
		systemPrompt += "\n\n" + router.SystemPromptAppendix()
		if req.Tools != nil {
			if _, ok := req.Tools.Get(delegateTaskToolName); ok && agentRT.BuiltinToolAllowed(delegateTaskToolName) {
				if note := delegateControlAppendix(); note != "" {
					systemPrompt += "\n\n" + note
				}
			}
		}
		if appendix := mcp.SystemPromptAppendix(req.MCP); appendix != "" {
			systemPrompt += "\n\n" + appendix
		}
		if agentRT.DecisionsEnabled && req.DecisionProfiles != nil {
			if appendix, err := decisions.SystemPromptAppendix(req.DecisionProfiles); err != nil {
				return nil, err
			} else if appendix != "" {
				systemPrompt += "\n\n" + appendix
			}
		}
		if req.Skills != nil {
			if appendix, err := skills.SystemPromptAppendix(req.Skills); err != nil {
				return nil, err
			} else if appendix != "" {
				systemPrompt += "\n\n" + appendix
			}
			if len(req.SkillNames) > 0 {
				all, err := req.Skills.LoadAll()
				if err != nil {
					return nil, err
				}
				appendix := skills.BuildSystemAppendix(all, req.SkillNames)
				if appendix != "" {
					systemPrompt += "\n\n" + appendix
				}
			}
		}
	}

	goal := strings.TrimSpace(req.Goal)

	messages := []provider.Message{{Role: provider.RoleSystem, Content: systemPrompt}}
	if len(req.History) > 0 {
		messages = append(messages, req.History...)
	} else if req.Session != nil && len(req.Session.State.Messages) > 0 {
		messages = append(messages, req.Session.State.Messages...)
	}

	toolReg := dynamic.ExtendRegistry(req.Tools, req.Session, req.WorkDir)
	toolDefs := filterProviderTools(toolReg, agentRT)
	memTracker := newMemoryRunTracker()
	continueCfg := resolveContinueConfig(req.Config)
	tagCoT := usesTaggedCoT(cotMode)

	emit := func(ev events.Event) {
		if req.Session != nil {
			ev.SessionID = req.Session.State.ID
		}
		if req.EventHandler != nil {
			req.EventHandler(ev)
		}
		if req.Session != nil && req.Session.Events != nil {
			_ = req.Session.Events.Emit(ev)
		}
	}

	sessionID := ""
	if req.Session != nil {
		sessionID = req.Session.State.ID
	}
	ctx = session.WithRunContext(ctx, agentRT)
	if req.Session != nil {
		ctx = session.WithActiveSession(ctx, req.Session)
	}
	ctx = builtin.WithToolSessionID(ctx, sessionID)

	if req.Questions != nil {
		ctx = permissions.WithQuestionDecider(ctx, req.Questions, func(action, resource, effect string) {
			rememberPermission(req, action, resource, effect)
		})
		ctx = question.AttachRun(ctx, question.RunConfig{
			SessionID: sessionID,
			OnAsk: func(r question.Request) {
				emit(events.Event{
					Type:      events.TypeUserPrompt,
					SessionID: sessionID,
					IsAskUser: true,
					Data: map[string]any{
						"request_id": r.ID,
						"questions":  r.Questions,
					},
				})
			},
		})
	}

	hookEnv := hookEnvFor(req, 0, goal)
	if !req.SubRun.SkipHooks && req.Hooks != nil {
		if err := req.Hooks.RunSession(ctx, hooks.EventSessionStart, hooks.SessionData{Env: hookEnv, Answer: goal}); err != nil {
			return nil, err
		}
		prompt, err := req.Hooks.RunPromptBefore(ctx, hooks.PromptData{Env: hookEnv, Text: goal})
		if err != nil {
			_ = req.Hooks.RunSession(ctx, hooks.EventSessionError, hooks.SessionData{Env: hookEnv, Error: err.Error()})
			return nil, err
		}
		goal = strings.TrimSpace(prompt.Text)
	}
	var routed turnRouterResult
	if req.SubRun.SkipTurnRouter {
		routed = turnRouterResult{goal: goal, plan: router.Plan{Action: router.ActionUnknown, Reason: "sub-agent run"}}
	} else {
		routed = runTurnRouter(ctx, req, goal, emit)
	}
	packResult := runPackAssembly(ctx, req, goal, emit)
	if packResult.systemAppendix != "" {
		systemPrompt += "\n\n" + packResult.systemAppendix
	}
	if routed.plan.Action == router.ActionStop {
		answer := routed.stopAnswer
		emit(events.Event{Type: events.TypeDone, Step: 1, Text: answer})
		if req.Session != nil {
			messages = append(messages,
				provider.Message{Role: provider.RoleUser, Content: goal},
				provider.Message{Role: provider.RoleAssistant, Content: answer},
			)
			session.StampLastAssistantActor(messages, req.Session.State.Settings)
			req.Session.State.Messages = messages
			req.Session.State.Provider = providerID
			_ = req.Session.Save()
		}
		runMetrics := metrics.Finalize(answer)
		runMetrics.Steps = 1
		emit(events.Event{Type: events.TypeTurnMetrics, Data: turnMetricsEventData(runMetrics)})
		return &RunResult{Answer: answer, Steps: 1, Messages: messages, Metrics: runMetrics}, nil
	}
	if !req.SubRun.Enabled {
		planAppendix := router.PlanAppendix(routed.plan)
		skillAppendix := skillPrefetchAppendix(routed.skillMatches)
		if planAppendix != "" {
			systemPrompt += "\n\n" + planAppendix
		}
		if skillAppendix != "" {
			systemPrompt += "\n\n" + skillAppendix
		}
		if todoAppendix := todoPlanAppendix(sessionID); todoAppendix != "" {
			systemPrompt += "\n\n" + todoAppendix
		}
	}
	messages[0].Content = systemPrompt
	ctx = withSystemPrefix(ctx, messages[0].Content)
	ctx = WithEventEmitter(ctx, emit)
	messages = injectFewShotExamples(messages, req.Session)
	if routed.prefetch.stored {
		memTracker.rememberCalls++
	}
	if routed.prefetch.recalled {
		memTracker.autoRecalls++
	}
	userContent := routed.goal
	if pre := strings.TrimSpace(packResult.userPreface); pre != "" {
		if userContent == "" {
			userContent = pre
		} else {
			userContent = pre + "\n\n" + userContent
		}
	}
	messages = append(messages, provider.Message{Role: provider.RoleUser, Content: userContent})
	if req.Session != nil && !req.SubRun.Enabled {
		if focus := session.BuildTurnSceneReminder(req.WorkDir, req.Goal, req.Session.State.Settings); focus != "" {
			messages = append(messages, provider.Message{Role: provider.RoleSystem, Content: focus})
		}
		if graphCtx := req.Session.BuildGraphContextAppendix(req.WorkDir); graphCtx != "" {
			messages = append(messages, provider.Message{Role: provider.RoleSystem, Content: graphCtx})
		}
	}

	if !req.SubRun.Enabled && shouldRunPlanPass(req.Goal, cotMode) {
		plan, err := runPlanPass(ctx, p, messages, req, 1, emit, metrics)
		if err != nil {
			emit(events.Event{Type: events.TypeError, Step: 1, Text: err.Error()})
			return nil, err
		}
		messages = append(messages,
			provider.Message{Role: provider.RoleUser, Content: withPlanContext(req.Goal, plan)},
		)
	}

	var finalAnswer string
	var resp *provider.CompletionResponse
	var lastStep int
	thrashing := newThrashingState()
	thrashingThreshold := 3
	cacheFriendlyPrune := true
	if req.Config != nil {
		thrashingThreshold = req.Config.Agent.ThrashingThresholdOrDefault()
		cacheFriendlyPrune = req.Config.Agent.CacheFriendlyPruningOrDefault()
	}
	for step := 1; step <= maxSteps; step++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		lastStep = step
		if !shouldRunPlanPass(req.Goal, cotMode) || step > 1 {
			emit(events.Event{Type: events.TypeStep, Step: step, Text: fmt.Sprintf("step %d", step)})
		}

		stepMessages := messages
		if !req.SubRun.Enabled {
			if rem := todoPlanAppendix(sessionID); rem != "" {
				stepMessages = appendHookContext(messages, rem)
			}
		}
		pruneObs := true
		if req.Config != nil {
			pruneObs = req.Config.Agent.PruneStaleObservationsOrDefault()
		}
		if pruneObs && !req.SubRun.Enabled {
			messages = pruneStaleToolObservations(messages, step, pruneOptions{cacheFriendly: cacheFriendlyPrune})
		}

		if req.Hooks != nil {
			ctxData, hookErr := req.Hooks.RunContextBefore(ctx, hooks.ContextData{Env: hookEnvFor(req, step, goal)})
			if hookErr != nil {
				emit(events.Event{Type: events.TypeError, Step: step, Text: hookErr.Error()})
				runSessionErrorHook(ctx, req, hookEnvFor(req, step, goal), hookErr)
				return nil, hookErr
			}
			stepMessages = appendHookContext(messages, ctxData.AdditionalSystem)
		}

		interactionMode := sessionInteractionMode(req.Session, agentRT)
		stepToolDefs := applyInteractionModeTools(toolDefs, interactionMode)
		if strings.EqualFold(interactionMode, "plan") {
			stepMessages = appendHookContext(stepMessages, "Plan mode: write a structured plan only. Do not call tools except switch_agent_mode to return to agent mode.")
		}
		messages, resp, err = completeWithContinues(ctx, p, stepMessages, stepToolDefs, req, step, continueCfg, completeOptions{
			useTaggedCoT:  tagCoT,
			allowContinue: shouldUseThoughtChain(req.Goal, cotMode),
		}, emit, metrics)
		if err != nil {
			emit(events.Event{Type: events.TypeError, Step: step, Text: err.Error()})
			runSessionErrorHook(ctx, req, hookEnvFor(req, step, goal), err)
			return nil, err
		}

		if len(resp.ToolCalls) == 0 {
			finalAnswer = extractAnswerText(resp, resp.Content, tagCoT)
			if req.StreamEnd != nil {
				_ = req.StreamEnd()
			}
			emit(events.Event{Type: events.TypeDone, Step: step, Text: finalAnswer})
			break
		}

		var skillObservations []string
		outcomes := executeToolCalls(ctx, req.Hooks, toolReg, hookEnvFor(req, step, goal), resp.ToolCalls, messages)
		for i, tc := range resp.ToolCalls {
			outcome := outcomes[i]
			metrics.AddToolExecution(outcome.durationMs)
			mcpServer, isMCP := mcpServerOf(toolReg, tc.Name)
			isSkill := tc.Name == skills.InvokeSkillToolName
			out := outcome.text
			if !outcome.duplicate {
				out = outcome.result.Text
				if outcome.err != nil {
					out = "error: " + outcome.err.Error()
				}
			}
			hadError := outcome.err != nil
			if !hadError && !isMemoryTool(tc.Name) {
				lower := strings.ToLower(strings.TrimSpace(out))
				hadError = strings.HasPrefix(lower, "error:") || strings.Contains(lower, "(error:")
			}
			autoRecall := false
			if req.Memory != nil && shouldAutoRecallMemory(tc.Name, out, outcome.err) {
				if hint, entryID := req.Memory.FormatErrorHintWithID(ctx, tc.Name, out); hint != "" {
					out += "\n\n" + hint
					autoRecall = true
					memTracker.setRecalledID(entryID)
					emit(events.Event{
						Type:     events.TypeMemoryRecalled,
						Step:     step,
						ToolName: tc.Name,
						Text:     hint,
					})
				}
			}
			memTracker.recordToolCall(tc.Name, tc.Args, hadError, autoRecall)
			if hadError && !req.SubRun.Enabled {
				if rem := todoPlanAppendix(sessionID); rem != "" {
					out += "\n\n" + rem
				}
			}
			if !req.SubRun.Enabled {
				if breaker := thrashing.observeToolOutcome(tc.Name, tc.Args, out, hadError, thrashingThreshold); breaker != "" {
					out += "\n\n" + breaker
				}
			}
			if isSkill {
				skillObservations = append(skillObservations, emitSkillToolActivity(emit, step, tc, outcome, mcpServer, isMCP)...)
			} else if isDecisionTool(tc.Name) {
				emitDecisionToolActivity(emit, step, tc, outcome)
			} else if isAskUserTool(tc.Name) {
				emitAskUserToolActivity(emit, step, sessionID, tc, outcome)
			} else {
				var obsData map[string]any
				var obsDiff string
				if !outcome.duplicate {
					obsData = outcome.result.Data
					if obsData != nil {
						if d, ok := obsData["diff"].(string); ok {
							obsDiff = d
						}
					}
				}
				emit(events.Event{
					Type:      events.TypeToolCall,
					Step:      step,
					ToolName:  tc.Name,
					ToolID:    tc.ID,
					Args:      tc.Args,
					IsMCP:     isMCP,
					MCPServer: mcpServer,
				})
				emit(events.Event{
					Type:       events.TypeObservation,
					Step:       step,
					ToolName:   tc.Name,
					ToolID:     tc.ID,
					Text:       out,
					DurationMs: outcome.durationMs,
					IsMCP:      isMCP,
					MCPServer:  mcpServer,
					Data:       obsData,
					Diff:       obsDiff,
				})
			}
			messages = append(messages, provider.Message{
				Role:       provider.RoleTool,
				Name:       tc.Name,
				ToolCallID: tc.ID,
				Content:    out,
			})
		}
		if len(skillObservations) > 0 {
			messages = appendSkillContinuation(messages)
		}
		if step == maxSteps {
			return nil, fmt.Errorf("max steps (%d) reached", maxSteps)
		}
	}

	if req.Memory != nil && !req.SubRun.SkipMemoryPasses {
		runDeterministicMemoryRevision(ctx, req, memTracker, finalAnswer, emit)
		if !memTracker.storedMemory() {
			messages, _ = runMemoryReflectionPass(ctx, p, req, messages, toolDefs, memTracker, emit)
		}
	}

	if req.Session != nil {
		persisted := session.SanitizeStoredMessages(messages, req.Session.State.Settings)
		displayGoal := strings.TrimSpace(req.DisplayGoal)
		if displayGoal == "" {
			displayGoal = strings.TrimSpace(req.Goal)
		}
		session.ApplyDisplayGoalToLastUser(persisted, displayGoal, strings.TrimSpace(userContent))
		session.StampLastAssistantActor(persisted, req.Session.State.Settings)
		req.Session.State.Messages = persisted
		req.Session.State.Provider = providerID
		if err := req.Session.Save(); err != nil {
			return nil, err
		}
	}

	if req.Hooks != nil {
		_ = req.Hooks.RunSession(ctx, hooks.EventSessionIdle, hooks.SessionData{
			Env:    hookEnvFor(req, 0, goal),
			Answer: finalAnswer,
		})
	}

	runMetrics := metrics.Finalize(finalAnswer)
	runMetrics.Steps = lastStep
	if req.Session != nil {
		snap := req.Session.ContextSnapshot(req.Config, providerID)
		runMetrics.ContextTokens = snap.ContextTokens
		runMetrics.ContextWindow = snap.ContextWindow
		runMetrics.ContextUsedPct = snap.ContextUsedPct
	}
	emit(events.Event{
		Type: events.TypeTurnMetrics,
		Data: turnMetricsEventData(runMetrics),
	})

	return &RunResult{
		Answer:   finalAnswer,
		Steps:    len(messages),
		Messages: messages,
		Metrics:  runMetrics,
	}, nil
}

// mcpServerOf reports whether the named tool is backed by an MCP server.
func mcpServerOf(reg *tools.Registry, name string) (string, bool) {
	if reg == nil {
		return "", false
	}
	t, ok := reg.Get(name)
	if !ok {
		return "", false
	}
	if st, ok := t.(mcp.ServerTool); ok {
		server := strings.TrimSpace(st.MCPServerName())
		if server == "" {
			return "", false
		}
		return server, true
	}
	return "", false
}

func mcpLocalToolName(reg *tools.Registry, registered string) string {
	if reg == nil {
		return registered
	}
	t, ok := reg.Get(registered)
	if !ok {
		return registered
	}
	st, ok := t.(mcp.ServerTool)
	if !ok {
		return registered
	}
	if local := strings.TrimSpace(st.MCPLocalToolName()); local != "" {
		return local
	}
	return registered
}

func toProviderTools(defs []tools.Definition) []provider.ToolDef {
	out := make([]provider.ToolDef, 0, len(defs))
	for _, d := range defs {
		out = append(out, provider.ToolDef{
			Name:        d.Name,
			Namespace:   d.Namespace,
			Description: d.Description,
			Parameters:  d.Parameters,
		})
	}
	return out
}

func projectWorkspaceRoot(req RunRequest) string {
	if wd := strings.TrimSpace(req.WorkDir); wd != "" {
		return wd
	}
	if req.Config != nil {
		if root := strings.TrimSpace(req.Config.Root); root != "" {
			return root
		}
	}
	return ""
}

func loadAgentsAppendix(projectRoot string) (string, error) {
	dir := strings.TrimSpace(projectRoot)
	if dir == "" {
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		dir = wd
	}
	content, found, err := agentsdoc.Load(dir)
	if err != nil || !found {
		return "", err
	}
	return agentsdoc.SystemAppendix(content), nil
}

func shouldAutoRecallMemory(toolName, out string, toolErr error) bool {
	if toolErr != nil {
		return true
	}
	switch toolName {
	case "memory_recall", "memory_remember", "memory_revise":
		return false
	}
	lower := strings.ToLower(strings.TrimSpace(out))
	if strings.HasPrefix(lower, "error:") {
		return true
	}
	return strings.Contains(lower, "(error:") || strings.Contains(lower, "\n(error:")
}
