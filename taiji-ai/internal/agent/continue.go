package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/events"
	"github.com/coditary/taiji/internal/provider"
)

const defaultContinueTrigger = "<|continue|>"

type continueConfig struct {
	trigger string
	max     int
	prompt  string
}

type completeOptions struct {
	streamContentAsThinking bool
	allowContinue           bool
	useTaggedCoT            bool
	profile                 taijicfg.ModelProfile
	profileActive           bool
	reasoningOnly           *bool
	recoveredFromEmpty      *bool
	toolChoice              string
	maxTokens               int
}

func resolveContinueConfig(cfg *taijicfg.Config) continueConfig {
	out := continueConfig{
		trigger: defaultContinueTrigger,
		max:     8,
		prompt:  chainContinuePrompt(),
	}
	if cfg == nil {
		return out
	}
	if cfg.Agent.ContinueTrigger != "" {
		out.trigger = cfg.Agent.ContinueTrigger
	}
	if cfg.Agent.ContinueTrigger == "off" || cfg.Agent.ContinueTrigger == "false" {
		out.trigger = ""
	}
	if cfg.Agent.MaxContinues > 0 {
		out.max = cfg.Agent.MaxContinues
	}
	if strings.TrimSpace(cfg.Agent.ContinuePrompt) != "" {
		out.prompt = strings.TrimSpace(cfg.Agent.ContinuePrompt)
	}
	return out
}

func responseRequestsContinue(resp *provider.CompletionResponse, trigger string) bool {
	if trigger == "" || resp == nil {
		return false
	}
	if containsContinueTrigger(resp.Content, trigger) {
		return true
	}
	for _, block := range resp.ThinkingBlocks {
		if containsContinueTrigger(block.Text, trigger) {
			return true
		}
	}
	return false
}

func containsContinueTrigger(text, trigger string) bool {
	text = strings.TrimSpace(text)
	if text == "" {
		return false
	}
	if strings.Contains(text, "<|continue") {
		return true
	}
	if strings.HasSuffix(text, trigger) {
		return true
	}
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == trigger {
			return true
		}
	}
	return false
}

func stripContinueTrigger(text, trigger string) string {
	if trigger == "" {
		return text
	}
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if strings.TrimSpace(line) == trigger {
			continue
		}
		out = append(out, line)
	}
	return strings.TrimRight(strings.Join(out, "\n"), "\n")
}

// retrySleep waits for d or returns early if ctx is cancelled. Overridable in tests.
var retrySleep = func(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

const maxCompletionRetries = 3

func isEmptyModelResponse(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "empty response from model") ||
		strings.Contains(msg, "empty choices") ||
		strings.Contains(msg, "empty response")
}

func isRepeatLimitError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "repeat limit") || strings.Contains(msg, "token repeat")
}

func isEmptyCompletionResponse(resp *provider.CompletionResponse) bool {
	if resp == nil {
		return true
	}
	return strings.TrimSpace(resp.Content) == "" &&
		len(resp.ToolCalls) == 0 &&
		len(resp.ThinkingBlocks) == 0
}

func isRetryableCompletionErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, fatal := range []string{
		"context canceled",
		"deadline exceeded",
		"400 bad request",
		"401 unauthorized",
		"403 forbidden",
		"404 not found",
		"invalid api key",
		"permission denied",
	} {
		if strings.Contains(msg, fatal) {
			return false
		}
	}
	if isEmptyModelResponse(err) {
		return true
	}
	retryableNeedles := []string{
		"unexpected eof",
		"stream truncated",
		"truncated stream",
		"connection reset",
		"broken pipe",
		"rst_stream",
		"goaway",
		"i/o timeout",
		"temporarily unavailable",
		"unavailable",
		"transport is closing",
		"500 internal server error",
		"502 bad gateway",
		"503 service unavailable",
		"504 gateway timeout",
		"status 500",
		"status 502",
		"status 503",
		"status 504",
		"api 500",
		"api 502",
		"api 503",
		"api 504",
		"overloaded",
		"429 too many requests",
		"rate limit",
		"eof",
	}
	for _, needle := range retryableNeedles {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

func completeWithRetry(
	ctx context.Context,
	p provider.Provider,
	req RunRequest,
	working []provider.Message,
	toolDefs []provider.ToolDef,
	step int,
	toolNudged bool,
	onDelta func(string) error,
	onThink func(string) error,
	metrics *runMetricsCollector,
) (*provider.CompletionResponse, error) {
	return completeWithRetryOpts(ctx, p, req, working, toolDefs, step, toolNudged, completeOptions{}, onDelta, onThink, metrics)
}

func completeWithRetryOpts(
	ctx context.Context,
	p provider.Provider,
	req RunRequest,
	working []provider.Message,
	toolDefs []provider.ToolDef,
	step int,
	toolNudged bool,
	opts completeOptions,
	onDelta func(string) error,
	onThink func(string) error,
	metrics *runMetricsCollector,
) (*provider.CompletionResponse, error) {
	var compReq provider.CompletionRequest
	if opts.profileActive {
		compReq = buildCompletionRequestWithProfile(req, p, working, toolDefs, step, toolNudged, opts.profile, true, onDelta, onThink)
	} else {
		compReq = buildCompletionRequest(req, p, working, toolDefs, step, toolNudged, onDelta, onThink)
	}
	if tc := strings.TrimSpace(opts.toolChoice); tc != "" {
		compReq.ToolChoice = tc
	}
	if opts.maxTokens > 0 {
		compReq.MaxTokens = opts.maxTokens
	}
	var lastErr error
	lastNeedsTempBump := false
	prevLargeDropped := false
	canTextFallback := opts.recoveredFromEmpty != nil && compReq.ToolChoice != "none" && len(compReq.Tools) > 0
	for attempt := 0; attempt <= maxCompletionRetries; attempt++ {
		reqCopy := compReq
		if attempt > 0 {
			if reqCopy.ToolChoice == "required" {
				reqCopy.ToolChoice = "auto"
			}
			// Gently nudge temperature on empty-response or repeat-limit retries to break out of
			// deterministic EOS-only or token-repetition decoding loops without stripping tools.
			if lastNeedsTempBump {
				base := reqCopy.Temperature
				if base < 0.1 {
					base = 0.1
				}
				bumped := base + float64(attempt)*0.15
				if bumped > 0.7 {
					bumped = 0.7
				}
				reqCopy.Temperature = bumped
			}
			backoff := time.Duration(350<<(attempt-1)) * time.Millisecond
			if err := retrySleep(ctx, backoff); err != nil {
				return nil, err
			}
		}
		if metrics != nil {
			metrics.OnCompletionStart()
		}
		resp, err := p.Complete(ctx, reqCopy)
		if err == nil && !isEmptyCompletionResponse(resp) {
			if metrics != nil {
				metrics.OnCompletionFinished()
			}
			return resp, nil
		}
		if metrics != nil {
			metrics.OnCompletionFinished()
		}
		if err == nil {
			if resp != nil && strings.TrimSpace(resp.FinishReason) != "" {
				err = fmt.Errorf("empty response from model (finish_reason=%s)", strings.TrimSpace(resp.FinishReason))
			} else {
				err = fmt.Errorf("empty response from model")
			}
			// If a local runner drops a large generation (>= 400 output tokens) as empty
			// twice in a row (or truncates to finish=length with empty payload), stop
			// burning 15-35s per retry and drop straight to the fast tc="none" fallback.
			if canTextFallback && resp != nil && resp.Usage.OutputTokens >= 400 {
				if strings.TrimSpace(resp.FinishReason) == "length" || (attempt >= 1 && prevLargeDropped) {
					lastErr = err
					break
				}
				prevLargeDropped = true
			}
		}
		lastErr = err
		lastWasEmpty := isEmptyModelResponse(err)
		lastNeedsTempBump = lastWasEmpty || isRepeatLimitError(err)
		if !isRetryableCompletionErr(err) {
			return nil, err
		}
	}
	// If every tool-enabled attempt returned an empty response, make one bounded
	// text-only recovery turn (preserving KV cache via tool_choice="none") so a
	// stuck tool-call decoder on a local runner doesn't abort the entire run.
	if isEmptyModelResponse(lastErr) && canTextFallback {
		fbReq := compReq
		fbReq.ToolChoice = "none"
		fbReq.MaxTokens = 400
		fbMsgs := append([]provider.Message(nil), compReq.Messages...)
		fbMsgs = append(fbMsgs, provider.Message{
			Role:    provider.RoleUser,
			Content: "Briefly state your next concrete step in 1-2 sentences (no code yet).",
		})
		fbReq.Messages = fbMsgs
		if metrics != nil {
			metrics.OnCompletionStart()
		}
		resp, err := p.Complete(ctx, fbReq)
		if metrics != nil {
			metrics.OnCompletionFinished()
		}
		if err == nil && !isEmptyCompletionResponse(resp) {
			*opts.recoveredFromEmpty = true
			return resp, nil
		}
	}
	return nil, lastErr
}

func completeWithContinues(
	ctx context.Context,
	p provider.Provider,
	messages []provider.Message,
	toolDefs []provider.ToolDef,
	req RunRequest,
	step int,
	cfg continueConfig,
	opts completeOptions,
	emit func(events.Event),
	metrics *runMetricsCollector,
) ([]provider.Message, *provider.CompletionResponse, error) {
	working := append([]provider.Message{}, messages...)
	allowContinue := opts.allowContinue && cfg.trigger != ""

	var last *provider.CompletionResponse
	totalThoughts := 0
	toolNudged := false
	for cont := 0; cont <= cfg.max; cont++ {
		if cont > 0 {
			if !allowContinue {
				break
			}
			emit(events.Event{
				Type: events.TypeContinue,
				Step: step,
				Text: fmt.Sprintf("auto-continue %d", cont),
			})
		}

		var streamed strings.Builder
		var thinkBuf strings.Builder
		var tagParser *thinkingStreamParser

		streamDelta := req.StreamDelta
		if metrics != nil && streamDelta != nil {
			orig := streamDelta
			streamDelta = func(delta string) error {
				if strings.TrimSpace(delta) != "" {
					metrics.OnAnswerDelta()
				}
				return orig(delta)
			}
		}

		streamThink := req.StreamThinkDelta
		if metrics != nil {
			orig := streamThink
			streamThink = func(delta string) error {
				if strings.TrimSpace(delta) != "" {
					metrics.OnThinkingActivity()
				}
				if orig != nil {
					return orig(delta)
				}
				return nil
			}
		}

		streamThoughtStart := req.StreamThoughtStart
		if metrics != nil {
			orig := streamThoughtStart
			streamThoughtStart = func(n int) error {
				metrics.OnThinkingActivity()
				if orig != nil {
					return orig(n)
				}
				return nil
			}
		}

		useTagsThisPass := opts.useTaggedCoT
		onAnswerDelta := streamDelta
		if useTagsThisPass && streamDelta != nil {
			tagParser = newThinkingStreamParser(totalThoughts, allowContinue, streamThoughtStart, streamThink, streamDelta)
			onAnswerDelta = tagParser.Write
		}

		thoughtStarted := false
		onThinkDelta := func(delta string) error {
			thinkBuf.WriteString(delta)
			if metrics != nil && strings.TrimSpace(delta) != "" {
				metrics.OnThinkingActivity()
			}
			// Tagged chain-of-thought uses  blocks in the content stream.
			if useTagsThisPass {
				return nil
			}
			if req.StreamThinkDelta == nil && req.StreamThoughtStart == nil {
				return nil
			}
			if !thoughtStarted {
				thoughtStarted = true
				if req.StreamThoughtStart != nil {
					if err := req.StreamThoughtStart(totalThoughts + 1); err != nil {
						return err
					}
				}
			}
			if req.StreamThinkDelta != nil {
				return req.StreamThinkDelta(delta)
			}
			return nil
		}

		var streamFilter *embeddedToolStreamFilter
		if req.StreamDelta != nil {
			target := onAnswerDelta
			if target == nil {
				target = streamDelta
			}
			streamFilter = newEmbeddedToolStreamFilter(target)
		}

		stripDebris := shouldStripAnswerDebris(working)
		var debrisBuf strings.Builder
		emitContentDelta := func(delta string) error {
			if streamFilter != nil {
				return streamFilter.Write(delta)
			}
			if onAnswerDelta != nil {
				return onAnswerDelta(delta)
			}
			return nil
		}

		onContentDelta := func(delta string) error {
			streamed.WriteString(delta)
			toEmit := delta
			if stripDebris {
				debrisBuf.WriteString(delta)
				cleaned := stripLeadingToolDebris(debrisBuf.String())
				if strings.TrimSpace(cleaned) == "" {
					return nil
				}
				toEmit = cleaned
				stripDebris = false
			}
			return emitContentDelta(toEmit)
		}

		var onDelta func(string) error
		if req.StreamDelta != nil {
			onDelta = onContentDelta
		}
		var onThink func(string) error
		if req.StreamThinkDelta != nil {
			onThink = onThinkDelta
		}
		resp, err := completeWithRetryOpts(ctx, p, req, working, toolDefs, step, toolNudged, opts, onDelta, onThink, metrics)
		if err != nil {
			return working, nil, err
		}
		if req.Session != nil {
			req.Session.AddUsage(resp.Usage, step)
		}
		if metrics != nil {
			metrics.AddUsage(resp.Usage)
		}
		if tagParser != nil {
			if err := tagParser.Flush(); err != nil {
				return working, nil, err
			}
		}

		emitCompletedThinking(emit, step, resp, streamed.String(), thinkBuf.String(), useTagsThisPass, req)
		last = resp

		// Prefer streamed text for preamble extraction — providers often omit
		// assistant prose from resp.Content when native tool_calls are present.
		contentForTools := streamed.String()
		if strings.TrimSpace(contentForTools) == "" {
			contentForTools = resp.Content
		}
		if len(resp.ToolCalls) == 0 {
			embedded := ParseEmbeddedToolCalls(contentForTools)
			if len(embedded) > 0 {
				resp.ToolCalls = embedded
			}
		}
		if len(resp.ToolCalls) > 0 {
			resp.Content = StreamPreambleBeforeToolCalls(streamed.String(), resp.Content)
			if streamFilter != nil {
				streamFilter.DiscardHeldSuffix()
			}
			if emit != nil && strings.TrimSpace(resp.Content) != "" {
				emit(events.Event{Type: events.TypeStreamReset, Step: step, Text: resp.Content})
			}
		} else if streamFilter != nil {
			if err := streamFilter.FlushRemaining(); err != nil {
				return working, nil, err
			}
		}

		if strings.TrimSpace(resp.Content) != "" && req.StreamDelta == nil {
			emit(events.Event{Type: events.TypeMessage, Step: step, Text: extractAnswerText(resp, streamed.String(), useTagsThisPass)})
		}

		if len(resp.ToolCalls) > 0 {
			working = append(working, provider.Message{
				Role:      provider.RoleAssistant,
				Content:   resp.Content,
				ToolCalls: append([]provider.ToolCall(nil), resp.ToolCalls...),
			})
			return working, resp, nil
		}

		content := strings.TrimSpace(resp.Content)
		if content == "" {
			content = strings.TrimSpace(streamed.String())
		}

		allowToolNudge := !opts.profileActive || opts.profile.EnableToolProseNudge
		if allowToolNudge && len(toolDefs) > 0 && !toolNudged &&
			(goalExpectsTools(req.Goal) || goalExpectsDecisions(req.Goal) || respDescribesToolUse(content) || respDescribesDecideUse(content)) {
			toolNudged = true
			working = append(working,
				provider.Message{Role: provider.RoleAssistant, Content: content},
				provider.Message{Role: provider.RoleUser, Content: toolUseNudge},
			)
			continue
		}

		blocks := parseAllThinkingBlocks(content)
		if allowContinue {
			if len(blocks) > 0 {
				totalThoughts++
			}
		} else {
			totalThoughts += len(blocks)
		}

		if useTagsThisPass && hasUnclosedThinkingBlock(content) {
			onRepairDelta := func(delta string) error {
				if req.StreamDelta != nil {
					if err := req.StreamDelta(delta); err != nil {
						return err
					}
				}
				if metrics != nil && strings.TrimSpace(delta) != "" {
					metrics.OnAnswerDelta()
				}
				return nil
			}
			repaired, repairResp, err := repairUnclosedThinking(ctx, p, working, toolDefs, req, content, onRepairDelta)
			if err != nil {
				return working, nil, err
			}
			if repairResp != nil {
				answer := strings.TrimSpace(extractAnswerText(repairResp, repaired, false))
				if answer == "" {
					answer = strings.TrimSpace(repaired)
				}
				working = append(working,
					provider.Message{Role: provider.RoleAssistant, Content: content},
					provider.Message{Role: provider.RoleUser, Content: thinkingBlockRepairPrompt()},
					provider.Message{Role: provider.RoleAssistant, Content: answer},
				)
				repairResp.Content = answer
				if req.Session != nil {
					req.Session.AddUsage(repairResp.Usage, step)
				}
				if metrics != nil {
					metrics.AddUsage(repairResp.Usage)
				}
				if strings.TrimSpace(answer) != "" && req.StreamDelta == nil {
					emit(events.Event{Type: events.TypeMessage, Step: step, Text: answer})
				}
				return working, repairResp, nil
			}
		}

		answer := extractAnswerText(resp, streamed.String(), useTagsThisPass)
		tailAnswer := strings.TrimSpace(extractAnswerFromChained(content))
		hasContinue := containsContinueTrigger(content, cfg.trigger)
		needsMore := hasContinue ||
			len(blocks) > 1 ||
			(len(blocks) >= 1 && tailAnswer != "" && isChainNoise(tailAnswer))
		if !allowContinue || !needsMore || cont >= cfg.max {
			if opts.reasoningOnly != nil && len(resp.ToolCalls) == 0 && strings.TrimSpace(content) == "" && len(resp.ThinkingBlocks) > 0 {
				*opts.reasoningOnly = true
				return working, resp, nil
			}
			if answer == "" || isChainNoise(answer) {
				answer = extractAnswerFromChained(content)
			}
			working = append(working, provider.Message{Role: provider.RoleAssistant, Content: answer})
			resp.Content = answer
			return working, resp, nil
		}

		assistantTurn := truncateToFirstChainStep(content, cfg.trigger)
		userPrompt := cfg.prompt
		if cont+1 >= cfg.max {
			userPrompt = finalAnswerOnlyPrompt()
		}
		working = append(working,
			provider.Message{Role: provider.RoleAssistant, Content: assistantTurn},
			provider.Message{Role: provider.RoleUser, Content: userPrompt},
		)
	}

	return working, last, nil
}

func repairUnclosedThinking(
	ctx context.Context,
	p provider.Provider,
	working []provider.Message,
	toolDefs []provider.ToolDef,
	req RunRequest,
	partialContent string,
	onContentDelta func(string) error,
) (string, *provider.CompletionResponse, error) {
	repairMessages := append(append([]provider.Message{}, working...),
		provider.Message{Role: provider.RoleAssistant, Content: partialContent},
		provider.Message{Role: provider.RoleUser, Content: thinkingBlockRepairPrompt()},
	)
	var buf strings.Builder
	var onDelta func(string) error
	if req.StreamDelta != nil {
		onDelta = func(delta string) error {
			buf.WriteString(delta)
			return onContentDelta(delta)
		}
	}
	resp, err := p.Complete(ctx, buildCompletionRequest(req, p, repairMessages, toolDefs, 1, false, onDelta, nil))
	if err != nil {
		return "", nil, err
	}
	streamed := buf.String()
	if strings.TrimSpace(resp.Content) == "" {
		resp.Content = streamed
	}
	return streamed, resp, nil
}

func emitCompletedThinking(
	emit func(events.Event),
	step int,
	resp *provider.CompletionResponse,
	streamed string,
	nativeThink string,
	useTags bool,
	req RunRequest,
) {
	if len(resp.ThinkingBlocks) > 0 {
		for idx, block := range resp.ThinkingBlocks {
			text := strings.TrimSpace(block.Text)
			if text == "" {
				continue
			}
			ev := events.Event{Type: events.TypeThought, Step: step, Text: text}
			ev.Data = map[string]any{"thinking_index": idx}
			if block.Source != "" {
				ev.Data["thinking_source"] = block.Source
			}
			emit(ev)
		}
		return
	}

	content := strings.TrimSpace(resp.Content)
	if content == "" {
		content = strings.TrimSpace(streamed)
	}
	if useTags {
		blocks := parseAllThinkingBlocks(content)
		for idx, block := range blocks {
			if block == "" {
				continue
			}
			ev := events.Event{Type: events.TypeThought, Step: step, Text: block}
			ev.Data = map[string]any{"thinking_index": idx}
			emit(ev)
		}
		if len(blocks) > 0 {
			return
		}
	}
	if nativeThink != "" {
		emit(events.Event{Type: events.TypeThought, Step: step, Text: nativeThink})
	}
}
