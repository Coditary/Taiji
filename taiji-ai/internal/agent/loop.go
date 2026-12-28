package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/coditary/taiji/internal/agentsdoc"
	"github.com/coditary/taiji/internal/artifacts"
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
	"github.com/coditary/taiji/internal/sources"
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
	// ModelProfile optionally selects the cognitive harness tier (auto, local_16gb, frontier_chat, frontier_reasoning).
	ModelProfile string
	// History is a copied transcript placed after the system prompt. The goal is appended after it.
	History []provider.Message
	// DisplayGoal is the raw composer text (may include @-mentions); persisted for the TUI.
	DisplayGoal string
	// SystemPromptSections optionally overrides the base system prompt sections for this run (useful for tests/A-B evals).
	SystemPromptSections *taijicfg.SystemPromptSections
	// ExtraSystemPrompt appends a temporary instruction for this run only (e.g. Voice Call Mode).
	ExtraSystemPrompt  string
	ProviderID         string
	SkillNames         []string
	ManualSkills       []string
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
	Sources            *sources.Service
	Artifacts          *artifacts.Service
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
	Answer       string
	Steps        int
	Messages     []provider.Message
	TurnMessages []provider.Message
	Metrics      RunMetrics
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
	profile, profileActive := resolveRunProfile(req, p, providerID, agentRT)
	if profileActive {
		metrics.SetModelProfile(string(profile.Tier))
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
	} else {
		customPrompt := ""
		if req.Config != nil {
			customPrompt = strings.TrimSpace(req.Config.Agent.SystemPrompt)
		}
		if customPrompt != "" {
			systemPrompt = customPrompt
		} else if usesTaggedCoT(cotMode) {
			systemPrompt = taijicfg.DefaultTaggedCoTSystemPrompt()
		} else if profileActive && strings.TrimSpace(profile.SystemPrompt) != "" {
			systemPrompt = profile.SystemPrompt
		}
		if req.Config != nil {
			if appendix := cotMode.SystemPromptAppendix(); appendix != "" {
				systemPrompt += appendix
			}
		}
	}
	toolReg := dynamic.ExtendRegistry(req.Tools, req.Session, req.WorkDir)
	var projectRepos []taijicfg.ProjectRepo
	if req.Config != nil {
		projectRepos = taijicfg.NormalizeRepos(req.Config.Repos)
		if len(projectRepos) > 0 {
			globalDenied := map[string]bool{}
			for _, name := range agentRT.BuiltinToolsDeny {
				if trimmed := strings.TrimSpace(name); trimmed != "" {
					globalDenied[trimmed] = true
				}
			}
			for name, eff := range req.Config.Project.BuiltinToolPolicy {
				if strings.EqualFold(strings.TrimSpace(eff), "deny") {
					globalDenied[strings.TrimSpace(name)] = true
				}
			}
			for _, toolName := range RepoScopedTools() {
				effect := ""
				for _, rule := range req.Config.Permissions {
					res := strings.TrimSpace(rule.Resource)
					if res != "" && res != "*" {
						continue
					}
					act := strings.TrimSpace(rule.Action)
					if act == "*" || act == toolName {
						effect = strings.ToLower(strings.TrimSpace(rule.Effect))
					}
				}
				if effect == "deny" {
					globalDenied[toolName] = true
				}
			}
			toolReg = wrapRegistryForReposWithDenied(toolReg, projectRepos, globalDenied)
		}
	}
	allToolDefs := filterArtifactTools(filterSourceTools(filterProviderTools(toolReg, agentRT), req.Sources), req.Artifacts)
	toolDefs := allToolDefs
	var deferredTools []deferredToolEntry
	if profileActive {
		toolDefs = applyProfileTools(toolDefs, profile)
		if profile.DeferNonCoreTools {
			toolDefs, deferredTools = applyDeferredToolSurfaceWithRegistry(toolDefs, toolReg, profile.StrictToolSchemas)
		} else {
			if profile.StrictToolSchemas {
				for i := range toolDefs {
					if strictCoreTools[toolDefs[i].Name] {
						toolDefs[i].Strict = true
					}
				}
			}
			if profile.Toolset == taijicfg.ToolsetCore {
				toolDefs, deferredTools = attachToolSearchForDeferred(allToolDefs, toolDefs, toolReg)
			}
		}
	}
	if req.Session != nil {
		if savedUnlocked := sessionUnlockedTools(req.Session.State.ID); len(savedUnlocked) > 0 {
			toolDefs = promoteUnlockedTools(toolDefs, allToolDefs, savedUnlocked)
		}
	}

	if !req.SubRun.Enabled {
		if !profileActive {
			systemPrompt += "\n\n" + taijicfg.MultiPersonaPromptAppendix()
		}
		if modelName := activeModelNameForPrompt(req, p, providerID, agentRT); modelName != "" && profileActive {
			systemPrompt += "\n\n<model>\nYou are powered by " + modelName + ".\n</model>"
		}
		if extra := strings.TrimSpace(agentRT.SystemPromptExtra); extra != "" {
			systemPrompt += "\n\n" + extra
		}
		if callExtra := strings.TrimSpace(req.ExtraSystemPrompt); callExtra != "" {
			systemPrompt += "\n\n" + callExtra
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
		if appendix := taijicfg.FormatReposSystemPrompt(projectRepos); appendix != "" {
			systemPrompt += "\n\n" + appendix
		}
		if appendix, err := loadAgentsAppendix(projectWorkspaceRoot(req)); err != nil {
			return nil, err
		} else if appendix != "" {
			systemPrompt += "\n\n" + appendix
		}
		if instr, found, err := taijicfg.LoadProjectInstructions(projectWorkspaceRoot(req)); err == nil && found {
			systemPrompt += "\n\n## Project instructions\n\n" + instr
		}
		leanCoding := profileActive && (profile.Toolset == taijicfg.ToolsetCore || profile.DeferNonCoreTools)
		if !leanCoding {
			if appendix := rag.SystemPromptAppendix(req.RAG); appendix != "" {
				systemPrompt += "\n\n" + appendix
			}
			if agentRT.MemoryEnabled {
				if appendix := memory.SystemPromptAppendix(req.Memory); appendix != "" {
					systemPrompt += "\n\n" + appendix
				}
			}
			systemPrompt += "\n\n" + router.SystemPromptAppendix()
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
				if appendix, err := skills.SystemPromptAppendixFiltered(req.Skills, agentRT.SkillAllowed); err != nil {
					return nil, err
				} else if appendix != "" {
					systemPrompt += "\n\n" + appendix
				}
				effectiveSkills := mergeAllowedSkillNames(agentRT.SkillsPinned, req.SkillNames, agentRT.SkillAllowed)
				if len(effectiveSkills) > 0 {
					all, err := req.Skills.LoadAll()
					if err != nil {
						return nil, err
					}
					appendix := skills.BuildSystemAppendix(all, effectiveSkills)
					if appendix != "" {
						systemPrompt += "\n\n" + appendix
					}
				}
			}
		}
		if note := toolSearchAppendix(deferredTools); note != "" {
			systemPrompt += "\n\n" + note
		}
		delegateDirect := hasToolDefNamed(toolDefs, delegateTaskToolName)
		delegateDeferred := hasDeferredToolNamed(deferredTools, delegateTaskToolName)
		if (delegateDirect || delegateDeferred) && agentRT.BuiltinToolAllowed(delegateTaskToolName) {
			if note := delegateControlAppendix(); note != "" {
				systemPrompt += "\n\n" + note
				if !delegateDirect && delegateDeferred {
					systemPrompt += "\n- `delegate_task` is available via `tool_search`: call `tool_search({\"name\":\"delegate_task\",\"args_json\":\"{\\\"prompt\\\":\\\"...\\\"}\"})`."
				}
			}
		}
		sendDirect := hasToolDefNamed(toolDefs, sendMessageToolName)
		sendDeferred := hasDeferredToolNamed(deferredTools, sendMessageToolName)
		if (sendDirect || sendDeferred) && agentRT.BuiltinToolAllowed(sendMessageToolName) {
			if note := sendMessageAppendix(); note != "" {
				systemPrompt += "\n\n" + note
				if !sendDirect && sendDeferred {
					systemPrompt += "\n- `send_message` is available via `tool_search`: call `tool_search({\"name\":\"send_message\",\"args_json\":\"{\\\"to\\\":\\\"...\\\",\\\"message\\\":\\\"...\\\"}\"})`."
				}
			}
		}
	}

	finishPlanControl := func(displayGoal, answer string) *RunResult {
		now := time.Now().UTC()
		userText := strings.TrimSpace(displayGoal)
		if userText == "" {
			userText = strings.TrimSpace(req.Goal)
		}
		turnMsgs := []provider.Message{
			{Role: provider.RoleUser, Content: userText, Timestamp: now},
			{Role: provider.RoleAssistant, Content: answer, Timestamp: now, Provider: providerID},
		}
		var persisted []provider.Message
		if req.Session != nil {
			base := session.SanitizeStoredMessages(req.Session.State.Messages, req.Session.State.Settings)
			persisted = append(append([]provider.Message(nil), base...), turnMsgs...)
			req.Session.State.Messages = persisted
			if strings.TrimSpace(req.Session.Dir) != "" {
				_ = req.Session.Save()
			}
		}
		ev := events.Event{Type: events.TypeDone, Step: 0, Text: answer}
		if req.Session != nil {
			ev.SessionID = req.Session.State.ID
		}
		if req.EventHandler != nil {
			req.EventHandler(ev)
		}
		if req.Session != nil && req.Session.Events != nil {
			_ = req.Session.Events.Emit(ev)
		}
		return &RunResult{Answer: answer, Messages: persisted, TurnMessages: turnMsgs}
	}

	handoff, isHandoff := session.ParsePlanHandoff(req.Goal)
	if !isHandoff {
		handoff, isHandoff = session.ParsePlanHandoff(req.DisplayGoal)
	}
	if newGoal, newDisplay, applied, err := session.ApplyPlanHandoff(req.Session, req.Goal, req.DisplayGoal); err != nil {
		return nil, err
	} else if applied {
		req.Goal = newGoal
		req.DisplayGoal = newDisplay
		if req.Session != nil {
			agentRT = req.Session.AgentRuntimeForRun(req.Config)
		}
		if isHandoff && (handoff.Action == session.PlanHandoffExit || handoff.Action == session.PlanHandoffRefine) {
			return finishPlanControl(newDisplay, newGoal), nil
		}
	}

	if newGoal, newDisplay, applied := session.ApplyPlanEnter(req.Session, req.Goal, req.DisplayGoal); applied {
		req.Goal = newGoal
		req.DisplayGoal = newDisplay
		return finishPlanControl(newDisplay, newGoal), nil
	}

	if newGoal, newDisplay, emptyTask, applied := session.ApplyPlanCommand(req.Session, req.Goal, req.DisplayGoal); applied {
		if emptyTask {
			return finishPlanControl(newDisplay, session.PlanCommandUsage), nil
		}
		req.Goal = newGoal
		req.DisplayGoal = newDisplay
		if req.Session != nil {
			agentRT = req.Session.AgentRuntimeForRun(req.Config)
		}
	}
	if strings.EqualFold(interactionModeFromContext(ctx, req.Session, agentRT), "plan") {
		toolDefs = applyInteractionModeTools(toolDefs, "plan")
		deferredTools = filterDeferredPlanTools(deferredTools)
	}

	goal := strings.TrimSpace(req.Goal)

	turnStartedAt := time.Now().UTC()
	var uiBase []provider.Message
	messages := []provider.Message{{Role: provider.RoleSystem, Content: systemPrompt}}
	if len(req.History) > 0 {
		uiBase = append([]provider.Message(nil), req.History...)
		messages = append(messages, SanitizeLLMHistoryPreservingTail(req.History)...)
	} else if req.Session != nil && len(req.Session.State.Messages) > 0 {
		uiBase = session.SanitizeStoredMessages(req.Session.State.Messages, req.Session.State.Settings)
		messages = append(messages, BuildLLMContext(uiBase)...)
	}
	turnStartIdx := len(messages)
	anyCompacted := false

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
	if sessionID != "" {
		ctx = builtin.WithToolSessionID(ctx, sessionID)
	} else if builtin.ToolSessionIDFrom(ctx) == "" {
		ctx = builtin.WithToolSessionID(ctx, sessionID)
	}
	if activeModel := activeModelNameForPrompt(req, p, providerID, agentRT); activeModel != "" {
		ctx = builtin.WithToolModel(ctx, activeModel)
	}
	if req.Tools != nil {
		ctx = builtin.WithRequireReadBeforeOverwrite(ctx)
	}
	if profileActive {
		ctx = builtin.WithReadWindowOptions(ctx, builtin.ReadWindowOptions{
			MaxLines: profile.ReadDefaultLines,
			MaxBytes: profile.ReadMaxBytes,
		})
	}

	if req.Questions != nil {
		ctx = permissions.WithQuestionDecider(ctx, req.Questions, func(action, resource, effect string) {
			rememberPermission(req, action, resource, effect)
		})
		ctx = question.AttachRun(ctx, question.RunConfig{
			SessionID: sessionID,
			OnAsk: func(r question.Request) {
				if req.Session != nil && len(r.Questions) > 0 &&
					strings.EqualFold(strings.TrimSpace(r.Questions[0].Header), "Permission") {
					q := r.Questions[0]
					req.Session.State.PendingPermission = &session.PendingPermission{
						RequestID: r.ID,
						ToolName:  q.Action,
						Action:    q.Action,
						Resource:  q.Resource,
						Target:    q.Target,
						Question:  q.Question,
						CreatedAt: time.Now().UTC(),
					}
					_ = req.Session.Save()
				} else if req.Session != nil && len(r.Questions) > 0 {
					qs := make([]session.PendingQuestion, 0, len(r.Questions))
					for _, q := range r.Questions {
						opts := make([]session.PendingQuestionOption, 0, len(q.Options))
						for _, o := range q.Options {
							opts = append(opts, session.PendingQuestionOption{
								ID:          o.ID,
								Label:       o.Label,
								Description: o.Description,
							})
						}
						qs = append(qs, session.PendingQuestion{
							ID:       q.ID,
							Header:   q.Header,
							Question: q.Question,
							Action:   q.Action,
							Resource: q.Resource,
							Target:   q.Target,
							Options:  opts,
							Multiple: q.Multiple,
							Custom:   q.Custom,
						})
					}
					req.Session.State.PendingPermission = &session.PendingPermission{
						RequestID: r.ID,
						Kind:      "question",
						Action:    "ask_user",
						Question:  r.Questions[0].Question,
						Questions: qs,
						CreatedAt: time.Now().UTC(),
					}
					_ = req.Session.Save()
				}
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
		skipCodePrefetch := profileActive && profile.StaticSystemPrefix
		routed = runTurnRouterWithOptions(ctx, req, goal, skipCodePrefetch, emit)
	}
	keepStaticPrefix := profileActive && profile.StaticSystemPrefix
	var dynamicTurnContext []string

	packResult := runPackAssembly(ctx, req, goal, emit)
	if packResult.systemAppendix != "" {
		if keepStaticPrefix {
			dynamicTurnContext = append(dynamicTurnContext, packResult.systemAppendix)
		} else {
			systemPrompt += "\n\n" + packResult.systemAppendix
		}
	}
	if sourcesAppendix := runSourcesAssembly(req.Sources); sourcesAppendix != "" {
		if keepStaticPrefix {
			dynamicTurnContext = append(dynamicTurnContext, sourcesAppendix)
		} else {
			systemPrompt += "\n\n" + sourcesAppendix
		}
	}
	if routed.plan.Action == router.ActionStop {
		answer := routed.stopAnswer
		runMetrics := metrics.Finalize(answer)
		runMetrics.Steps = 1
		runMetrics.Provider = providerID
		runMetrics.Model = activeModelNameForPrompt(req, p, providerID, agentRT)
		runMetrics.ThinkingLevel = strings.TrimSpace(req.Think)
		if req.Session != nil {
			snap := req.Session.ContextSnapshot(req.Config, providerID)
			runMetrics.ContextTokens = snap.ContextTokens
			runMetrics.ContextWindow = snap.ContextWindow
			runMetrics.ContextUsedPct = snap.ContextUsedPct
		}
		turnMsgs := []provider.Message{
			{Role: provider.RoleUser, Content: goal, Timestamp: turnStartedAt},
			{
				Role:          provider.RoleAssistant,
				Content:       answer,
				Timestamp:     time.Now().UTC(),
				Provider:      runMetrics.Provider,
				Model:         runMetrics.Model,
				ThinkingLevel: runMetrics.ThinkingLevel,
				Metrics:       runMetricsToMessageMetrics(runMetrics),
			},
		}
		messages = append(messages, turnMsgs...)
		emit(events.Event{Type: events.TypeDone, Step: 1, Text: answer})
		if req.Session != nil {
			persisted := append(append([]provider.Message(nil), uiBase...), turnMsgs...)
			session.StampLastAssistantActor(persisted, req.Session.State.Settings)
			req.Session.State.Messages = persisted
			req.Session.State.Provider = providerID
			_ = req.Session.Save()
		}
		emit(events.Event{Type: events.TypeTurnMetrics, Data: turnMetricsEventData(runMetrics)})
		return &RunResult{Answer: answer, Steps: 1, Messages: messages, TurnMessages: turnMsgs, Metrics: runMetrics}, nil
	}
	if !req.SubRun.Enabled {
		planAppendix := router.PlanAppendix(routed.plan)
		skillAppendix := skillPrefetchAppendix(routed.skillMatches)
		todoAppendix := todoPlanAppendix(sessionID)
		if keepStaticPrefix {
			if planAppendix != "" {
				dynamicTurnContext = append(dynamicTurnContext, planAppendix)
			}
			if skillAppendix != "" {
				dynamicTurnContext = append(dynamicTurnContext, skillAppendix)
			}
			if todoAppendix != "" {
				dynamicTurnContext = append(dynamicTurnContext, todoAppendix)
			}
		} else {
			if planAppendix != "" {
				systemPrompt += "\n\n" + planAppendix
			}
			if skillAppendix != "" {
				systemPrompt += "\n\n" + skillAppendix
			}
			if todoAppendix != "" {
				systemPrompt += "\n\n" + todoAppendix
			}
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
	messages = append(messages, provider.Message{Role: provider.RoleUser, Content: userContent, Timestamp: turnStartedAt})
	if len(dynamicTurnContext) > 0 {
		messages = appendTrailingContext(messages, strings.Join(dynamicTurnContext, "\n\n"))
	}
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
	stuckLoop := newStuckLoopDetector()
	verifyGate := &verifyGateState{}
	editEpoch := 0
	reasoningContinueRetries := 0
	const maxReasoningContinueRetries = 2
	forcePlanReset := false
	planResetTarget := ""
	planResets := 0
	const maxPlanResets = 2
	thrashingThreshold := 3
	if profileActive && profile.ThrashingThreshold > 0 {
		thrashingThreshold = profile.ThrashingThreshold
	}
	cacheFriendlyPrune := true
	if req.Config != nil {
		if req.Config.Agent.ThrashingThreshold > 0 {
			thrashingThreshold = req.Config.Agent.ThrashingThreshold
		}
		cacheFriendlyPrune = req.Config.Agent.CacheFriendlyPruningOrDefault()
	}
	for step := 1; step <= maxSteps; step++ {
		if err := ctx.Err(); err != nil {
			emit(events.Event{Type: events.TypeError, Step: lastStep, Text: err.Error()})
			runMetrics := metrics.Finalize("")
			runMetrics.Steps = lastStep
			runMetrics.Provider = providerID
			runMetrics.Model = activeModelNameForPrompt(req, p, providerID, agentRT)
			runMetrics.ThinkingLevel = strings.TrimSpace(req.Think)
			tm := extractTurnMessages(messages, turnStartIdx, anyCompacted, userContent, req.Session)
			return &RunResult{Steps: lastStep, Messages: messages, TurnMessages: tm, Metrics: runMetrics}, err
		}
		lastStep = step
		if !shouldRunPlanPass(req.Goal, cotMode) || step > 1 {
			emit(events.Event{Type: events.TypeStep, Step: step, Text: fmt.Sprintf("step %d", step)})
		}
		if bus := AgentBusFrom(ctx); bus != nil {
			myID := AgentIDFrom(ctx)
			if myID == "" && req.Session != nil {
				myID = req.Session.State.Settings.ActiveAgentID()
			}
			if queued := bus.Drain(myID); len(queued) > 0 {
				maxHop := AgentHopFrom(ctx)
				for _, qm := range queued {
					if qm.Hop+1 > maxHop {
						maxHop = qm.Hop + 1
					}
					messages = append(messages, provider.Message{
						Role:    provider.RoleUser,
						Content: FormatIncomingAgentMessage(qm),
					})
				}
				ctx = WithAgentHop(ctx, maxHop)
			}
		}

		pruneObs := true
		if req.Config != nil {
			pruneObs = req.Config.Agent.PruneStaleObservationsOrDefault()
		}
		if pruneObs && !req.SubRun.Enabled && (!profileActive || profile.PruneInPlace) {
			pOpts := pruneOptions{cacheFriendly: cacheFriendlyPrune}
			if profileActive {
				pOpts.stepAge = profile.PruneStepAge
				pOpts.sizeThreshold = profile.PruneSizeThreshold
				pOpts.headTailLines = profile.PruneHeadTailLines
			}
			messages = pruneStaleToolObservations(messages, step, pOpts)
		}
		if profileActive && !req.SubRun.Enabled {
			var compacted bool
			messages, compacted = compactMessagesForBudget(messages, step, profile)
			if compacted {
				anyCompacted = true
				metrics.AddCompaction()
			}
		}

		attachStepContext := appendHookContext
		if keepStaticPrefix {
			attachStepContext = appendTrailingContext
		}
		stepMessages := messages
		if !req.SubRun.Enabled {
			if rem := todoPlanAppendix(sessionID); rem != "" {
				stepMessages = attachStepContext(stepMessages, rem)
			}
		}

		if req.Hooks != nil {
			ctxData, hookErr := req.Hooks.RunContextBefore(ctx, hooks.ContextData{Env: hookEnvFor(req, step, goal)})
			if hookErr != nil {
				emit(events.Event{Type: events.TypeError, Step: step, Text: hookErr.Error()})
				runSessionErrorHook(ctx, req, hookEnvFor(req, step, goal), hookErr)
				runMetrics := metrics.Finalize("")
				runMetrics.Steps = step
				return &RunResult{Steps: step, Messages: messages, Metrics: runMetrics}, hookErr
			}
			stepMessages = attachStepContext(stepMessages, ctxData.AdditionalSystem)
		}
		if step == 1 && len(req.ManualSkills) > 0 {
			beforeLen := len(stepMessages)
			var skillErr error
			stepMessages, skillErr = runManualSkills(ctx, req.Hooks, req.Skills, toolReg, agentRT, hookEnvFor(req, step, goal), step, req.ManualSkills, emit, stepMessages)
			if skillErr != nil {
				runMetrics := metrics.Finalize("")
				runMetrics.Steps = step
				runMetrics.Provider = providerID
				runMetrics.Model = activeModelNameForPrompt(req, p, providerID, agentRT)
				runMetrics.ThinkingLevel = strings.TrimSpace(req.Think)
				emit(events.Event{Type: events.TypeDone, Step: step, Text: ""})
				return &RunResult{Answer: "", Steps: step, Messages: messages, Metrics: runMetrics}, nil
			}
			if len(stepMessages) > beforeLen {
				messages = append(messages, stepMessages[beforeLen:]...)
			}
		}

		interactionMode := interactionModeFromContext(ctx, req.Session, agentRT)
		stepToolDefs := applyInteractionModeTools(toolDefs, interactionMode)
		if strings.EqualFold(interactionMode, "plan") {
			stepMessages = attachStepContext(stepMessages, planModeStepInstruction())
		}
		isPlanResetStep := false
		stepToolChoice := ""
		stepMaxTokens := 0
		if forcePlanReset && !req.SubRun.Enabled && !strings.EqualFold(interactionMode, "plan") {
			forcePlanReset = false
			isPlanResetStep = true
			planResets++
			stepToolChoice = "none"
			stepMaxTokens = 450
			target := planResetTarget
			if target == "" {
				target = "the failing file"
			}
			planResetTarget = ""
			stepMessages = attachStepContext(stepMessages, fmt.Sprintf(
				"STOP writing code for this turn. Write a concise 5-8 line implementation blueprint for %s: exact data structures, state transitions, edge cases, and cleanup/return path. Avoid extra goroutines or abstractions you do not need. Next turn you will implement it cleanly.",
				target))
		}
		completionStart := time.Now()
		reasoningOnly := false
		recoveredFromEmpty := false
		messages, resp, err = completeWithContinues(ctx, p, stepMessages, stepToolDefs, req, step, continueCfg, completeOptions{
			useTaggedCoT:       tagCoT,
			allowContinue:      shouldUseThoughtChain(req.Goal, cotMode),
			profile:            profile,
			profileActive:      profileActive,
			reasoningOnly:      &reasoningOnly,
			recoveredFromEmpty: &recoveredFromEmpty,
			toolChoice:         stepToolChoice,
			maxTokens:          stepMaxTokens,
		}, emit, metrics)
		completionMs := time.Since(completionStart).Milliseconds()
		if err != nil {
			emit(events.Event{Type: events.TypeError, Step: step, Text: err.Error()})
			runSessionErrorHook(ctx, req, hookEnvFor(req, step, goal), err)
			runMetrics := metrics.Finalize("")
			runMetrics.Steps = step
			runMetrics.Provider = providerID
			runMetrics.Model = activeModelNameForPrompt(req, p, providerID, agentRT)
			runMetrics.ThinkingLevel = strings.TrimSpace(req.Think)
			tm := extractTurnMessages(messages, turnStartIdx, anyCompacted, userContent, req.Session)
			return &RunResult{Steps: step, Messages: messages, TurnMessages: tm, Metrics: runMetrics}, err
		}

		if len(resp.ToolCalls) > 0 && strings.EqualFold(strings.TrimSpace(resp.FinishReason), "length") && !req.SubRun.Enabled && planResets < maxPlanResets && step < maxSteps {
			metrics.AddFormatViolation()
			for _, tc := range resp.ToolCalls {
				messages = append(messages, provider.Message{
					Role:       provider.RoleTool,
					Name:       tc.Name,
					ToolCallID: tc.ID,
					Content:    "error: tool call truncated at output token limit. Do NOT write brainstorming comments inside source code; keep implementations concise.",
				})
			}
			forcePlanReset = true
			if p := toolPath(resp.ToolCalls[0].Name, resp.ToolCalls[0].Args); p != "" {
				planResetTarget = p
			}
			continue
		}

		if profileActive && len(resp.ToolCalls) > 0 {
			messages, resp, err = validateAndRepairToolCalls(ctx, p, req, messages, stepMessages, stepToolDefs, step, profile, resp, metrics)
			if err != nil {
				emit(events.Event{Type: events.TypeError, Step: step, Text: err.Error()})
				runSessionErrorHook(ctx, req, hookEnvFor(req, step, goal), err)
				runMetrics := metrics.Finalize("")
				runMetrics.Steps = step
				return &RunResult{Steps: step, Messages: messages, Metrics: runMetrics}, err
			}
		}

		if len(resp.ToolCalls) == 0 {
			if isPlanResetStep && step < maxSteps {
				messages = append(messages, provider.Message{
					Role:    provider.RoleUser,
					Content: "Now implement that blueprint cleanly in one complete write_file or edit_file call (no placeholder returns or brainstorming comments), then run the tests.",
				})
				continue
			}
			if recoveredFromEmpty && step < maxSteps {
				messages = append(messages, provider.Message{
					Role:    provider.RoleUser,
					Content: "Proceed with the next concrete tool call.",
				})
				continue
			}
			if reasoningOnly && reasoningContinueRetries < maxReasoningContinueRetries && step < maxSteps {
				reasoningContinueRetries++
				messages = append(messages, provider.Message{Role: provider.RoleUser, Content: "Proceed with the next tool call or final answer."})
				continue
			}
			if profileActive && profile.VerifyBeforeDone && !req.SubRun.Enabled && step < maxSteps {
				if failMsg := runVerifyBeforeDoneGate(ctx, toolReg, verifyGate, req.WorkDir); failMsg != "" {
					messages = append(messages, provider.Message{Role: provider.RoleUser, Content: failMsg})
					continue
				}
			}
			finalAnswer = extractAnswerText(resp, resp.Content, tagCoT)
			if req.StreamEnd != nil {
				_ = req.StreamEnd()
			}
			emit(events.Event{Type: events.TypeDone, Step: step, Text: finalAnswer})
			break
		}

		var skillObservations []string
		var stuckAbortErr error
		outcomes := executeToolCallsWithOptions(ctx, req.Hooks, toolReg, hookEnvFor(req, step, goal), resp.ToolCalls, messages, toolExecOptions{
			singleToolPerTurn: profileActive && profile.SingleToolPerTurn,
			deferredTools:     deferredTools,
		})
		for i, tc := range resp.ToolCalls {
			outcome := outcomes[i]
			metrics.AddToolExecution(outcome.durationMs)
			outcome.durationMs = toolShownDurationMs(outcome.durationMs, completionMs, len(resp.ToolCalls), i)
			mcpServer, isMCP := mcpServerOf(toolReg, tc.Name)
			isSkill := tc.Name == skills.InvokeSkillToolName
			out := outcome.text
			if !outcome.duplicate {
				out = outcome.result.Text
				if outcome.err != nil {
					if strings.TrimSpace(out) != "" {
						out = strings.TrimSpace(out) + "\nerror: " + outcome.err.Error()
					} else {
						out = "error: " + outcome.err.Error()
					}
				}
			}
			isTimeout := strings.Contains(out, "[TIMEOUT:")
			if isTimeout {
				metrics.AddTimeout()
			}
			hadError := outcome.err != nil || outcome.result.IsError || isTimeout
			if !hadError && !isMemoryTool(tc.Name) {
				lower := strings.ToLower(strings.TrimSpace(out))
				hadError = strings.HasPrefix(lower, "error:") || strings.Contains(lower, "(error:")
			}
			if !outcome.duplicate && tc.Name == toolSearchName {
				if unlocked := unlockedToolsFromData(outcome.result.Data); len(unlocked) > 0 {
					toolDefs = promoteUnlockedTools(toolDefs, allToolDefs, unlocked)
					recordSessionUnlockedTools(sessionID, unlocked)
				}
			}
			if !outcome.duplicate && (tc.Name == "edit_file" || tc.Name == "batch_edit") {
				metrics.RecordEditAttempt(hadError && isEditMatchFailure(out))
			}
			if !hadError && !outcome.duplicate {
				if isEditToolName(tc.Name) {
					editEpoch++
					verifyGate.recordEdit(step, tc.Args)
				} else if tc.Name == "verify" || tc.Name == "run_tests" || (tc.Name == "shell" && isShellVerifyCommand(tc.Args)) {
					verifyGate.recordVerifyPass(step)
				}
			}
			if !hadError && !outcome.duplicate && !strings.Contains(out, "[DIAGNOSTICS WARNING]") && profileActive && profile.AutoVerifyAfterEdit && isEditToolName(tc.Name) {
				if av := runAutoVerifyAfterEdit(ctx, toolReg, tc.Name, tc.Args, req.WorkDir); av != "" {
					out += "\n\n" + av
				}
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
				wsState := workspaceStateFingerprint(req.WorkDir, editEpoch)
				if isEditToolName(tc.Name) && isPlaceholderStubOutput(out) && planResets < maxPlanResets {
					forcePlanReset = true
					if p := toolPath(tc.Name, tc.Args); p != "" {
						planResetTarget = p
					}
				}
				if breaker := thrashing.observeToolOutcomeWithState(tc.Name, tc.Args, out, wsState, hadError, thrashingThreshold); breaker != "" {
					out += "\n\n" + breaker
					if shouldTriggerPlanReset(breaker) && planResets < maxPlanResets {
						forcePlanReset = true
						if p := toolPath(tc.Name, tc.Args); p != "" {
							planResetTarget = p
						} else {
							planResetTarget = "the failing tests"
						}
					}
				}
				stuckThreshold := 3
				stuckAbort := false
				if profileActive {
					stuckThreshold = profile.StuckLoopThreshold
					stuckAbort = profile.AbortOnStuckLoop
				}
				nudge, shouldAbort := stuckLoop.observeWithState(tc.Name, tc.Args, wsState, hadError, stuckThreshold, stuckAbort)
				if nudge != "" {
					metrics.AddStuckLoop()
					out += "\n\n" + nudge
				}
				if shouldAbort {
					metrics.AddStuckLoop()
					if stuckAbortErr == nil {
						stuckAbortErr = fmt.Errorf("%w: tool %s failed repeatedly with identical arguments", ErrStuckLoop, tc.Name)
					}
				}
			}
			if isSkill {
				skillObservations = append(skillObservations, emitSkillToolActivity(emit, step, tc, outcome, mcpServer, isMCP)...)
			} else if isDecisionTool(tc.Name) {
				emitDecisionToolActivity(emit, step, tc, outcome)
			} else if _, isAsk := unwrapAskUserToolCall(tc.Name, tc.Args); isAsk {
				pausedOnExit := req.Session != nil && req.Session.State.PendingPermission != nil &&
					(errors.Is(outcome.err, context.Canceled) || ctx.Err() == context.Canceled)
				if !pausedOnExit {
					emitAskUserToolActivity(emit, step, sessionID, tc, outcome)
				}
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
				IsError:    hadError,
			})
		}
		if stuckAbortErr != nil {
			emit(events.Event{Type: events.TypeError, Step: step, Text: stuckAbortErr.Error()})
			runSessionErrorHook(ctx, req, hookEnvFor(req, step, goal), stuckAbortErr)
			runMetrics := metrics.Finalize("")
			runMetrics.Steps = step
			runMetrics.Provider = providerID
			runMetrics.Model = activeModelNameForPrompt(req, p, providerID, agentRT)
			runMetrics.ThinkingLevel = strings.TrimSpace(req.Think)
			emit(events.Event{Type: events.TypeTurnMetrics, Data: turnMetricsEventData(runMetrics)})
			return &RunResult{Steps: step, Messages: messages, Metrics: runMetrics}, stuckAbortErr
		}
		if len(skillObservations) > 0 {
			messages = appendSkillContinuation(messages)
		}
		if step == maxSteps {
			runMetrics := metrics.Finalize("")
			runMetrics.Steps = step
			return &RunResult{Steps: step, Messages: messages, Metrics: runMetrics}, fmt.Errorf("max steps (%d) reached", maxSteps)
		}
	}

	if req.Memory != nil && !req.SubRun.SkipMemoryPasses {
		runDeterministicMemoryRevision(ctx, req, memTracker, finalAnswer, emit)
		if !memTracker.storedMemory() {
			messages, _ = runMemoryReflectionPass(ctx, p, req, messages, toolDefs, memTracker, emit)
		}
	}

	runMetrics := metrics.Finalize(finalAnswer)
	runMetrics.Steps = lastStep
	runMetrics.Provider = providerID
	runMetrics.Model = activeModelNameForPrompt(req, p, providerID, agentRT)
	runMetrics.ThinkingLevel = strings.TrimSpace(req.Think)

	turnMsgs := extractTurnMessages(messages, turnStartIdx, anyCompacted, userContent, req.Session)
	stampTurnMessagesMetadata(turnMsgs, turnStartedAt, runMetrics)

	if req.Session != nil {
		persisted := append(append([]provider.Message(nil), uiBase...), turnMsgs...)
		displayGoal := strings.TrimSpace(req.DisplayGoal)
		if displayGoal == "" {
			displayGoal = strings.TrimSpace(req.Goal)
		}
		session.ApplyDisplayGoalToLastUser(persisted, displayGoal, strings.TrimSpace(userContent))
		session.StampLastAssistantActor(persisted, req.Session.State.Settings)
		req.Session.State.Messages = persisted
		req.Session.State.Provider = providerID
		snap := req.Session.ContextSnapshot(req.Config, providerID)
		runMetrics.ContextTokens = snap.ContextTokens
		runMetrics.ContextWindow = snap.ContextWindow
		runMetrics.ContextUsedPct = snap.ContextUsedPct
		for i := len(persisted) - 1; i >= 0; i-- {
			if persisted[i].Role == provider.RoleAssistant {
				persisted[i].Metrics = runMetricsToMessageMetrics(runMetrics)
				break
			}
		}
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

	emit(events.Event{
		Type: events.TypeTurnMetrics,
		Data: turnMetricsEventData(runMetrics),
	})

	return &RunResult{
		Answer:       finalAnswer,
		Steps:        len(messages),
		Messages:     messages,
		TurnMessages: turnMsgs,
		Metrics:      runMetrics,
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
