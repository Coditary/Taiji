package agent

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/coditary/taiji/internal/hooks"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/question"
	"github.com/coditary/taiji/internal/session"
	"github.com/coditary/taiji/internal/tools"
)

type toolExecOutcome struct {
	result     tools.RunResult
	err        error
	durationMs int64
	duplicate  bool
	text       string
}

type toolExecOptions struct {
	singleToolPerTurn bool
	deferredTools     []deferredToolEntry
}

func executeToolCalls(ctx context.Context, hookRunner *hooks.Runner, reg *tools.Registry, env hooks.Env, calls []provider.ToolCall, messages []provider.Message) []toolExecOutcome {
	return executeToolCallsWithOptions(ctx, hookRunner, reg, env, calls, messages, toolExecOptions{})
}

func executeToolCallsWithOptions(ctx context.Context, hookRunner *hooks.Runner, reg *tools.Registry, env hooks.Env, calls []provider.ToolCall, messages []provider.Message, opts toolExecOptions) []toolExecOutcome {
	outcomes := make([]toolExecOutcome, len(calls))
	if opts.singleToolPerTurn && len(calls) > 1 {
		if isDuplicateToolCall(messages, calls[0]) {
			outcomes[0] = toolExecOutcome{
				duplicate: true,
				text:      duplicateToolObservation(messages, calls[0]),
			}
		} else {
			outcomes[0] = runToolCallWithDeferred(ctx, hookRunner, reg, env, calls[0], opts.deferredTools)
		}
		for i := 1; i < len(calls); i++ {
			outcomes[i] = toolExecOutcome{
				duplicate: true,
				text:      "skipped: this model profile executes one tool per turn; call " + calls[i].Name + " on the next step if still needed",
			}
		}
		return outcomes
	}
	var wg sync.WaitGroup
	for i, tc := range calls {
		if isDuplicateToolCall(messages, tc) {
			outcomes[i] = toolExecOutcome{
				duplicate: true,
				text:      duplicateToolObservation(messages, tc),
			}
			continue
		}
		wg.Add(1)
		go func(i int, tc provider.ToolCall) {
			defer wg.Done()
			outcomes[i] = runToolCallWithDeferred(ctx, hookRunner, reg, env, tc, opts.deferredTools)
		}(i, tc)
	}
	wg.Wait()
	return outcomes
}

func runToolCall(ctx context.Context, hookRunner *hooks.Runner, reg *tools.Registry, env hooks.Env, tc provider.ToolCall) toolExecOutcome {
	return runToolCallWithDeferred(ctx, hookRunner, reg, env, tc, nil)
}

func runToolCallWithDeferred(ctx context.Context, hookRunner *hooks.Runner, reg *tools.Registry, env hooks.Env, tc provider.ToolCall, deferred []deferredToolEntry) toolExecOutcome {
	if tc.Name == toolSearchName {
		start := time.Now()
		res, err := runToolSearch(question.WithToolCall(ctx, tc.ID), reg, deferred, tc.Args)
		return toolExecOutcome{
			result:     res,
			err:        err,
			durationMs: time.Since(start).Milliseconds(),
		}
	}
	toolData := hooks.ToolData{
		Env:    env,
		Tool:   tc.Name,
		ToolID: tc.ID,
		Args:   tc.Args,
	}
	if hookRunner != nil {
		var err error
		toolData, err = hookRunner.RunToolBefore(ctx, toolData)
		if err != nil {
			return toolExecOutcome{err: err, durationMs: 0}
		}
	}

	if rt, ok := session.RunContextFrom(ctx); ok {
		if server, isMCP := mcpServerOf(reg, toolData.Tool); isMCP {
			local := mcpLocalToolName(reg, toolData.Tool)
			if !rt.MCPToolAllowed(server, local) {
				return toolExecOutcome{err: fmt.Errorf("mcp tool %q (%s) is disabled for this chat", local, server), durationMs: 0}
			}
		} else if !rt.BuiltinToolAllowed(toolData.Tool) {
			return toolExecOutcome{err: fmt.Errorf("tool %q is disabled for this chat", toolData.Tool), durationMs: 0}
		}
	}
	if sess, ok := session.ActiveSessionFrom(ctx); ok && strings.EqualFold(strings.TrimSpace(sess.State.Settings.InteractionMode), "plan") {
		if !planModeToolAllowed(toolData.Tool) {
			return toolExecOutcome{err: fmt.Errorf("tool %q is blocked in plan mode", toolData.Tool), durationMs: 0}
		}
	}

	unlock := lockFilePaths(filePathsForToolLock(toolData.Tool, toolData.Args))
	defer unlock()

	start := time.Now()
	result, err := reg.Run(question.WithToolCall(ctx, tc.ID), toolData.Tool, toolData.Args)
	outcome := toolExecOutcome{
		result:     result,
		err:        err,
		durationMs: time.Since(start).Milliseconds(),
	}
	if err != nil {
		return outcome
	}

	toolData.Output = result.Text
	if hookRunner != nil {
		var hookErr error
		toolData, hookErr = hookRunner.RunToolAfter(ctx, toolData)
		if hookErr != nil {
			outcome.err = hookErr
			return outcome
		}
		outcome.result.Text = toolData.Output

		if files := hooks.ExtractFilesFromArgs(toolData.Tool, toolData.Args); len(files) > 0 {
			_ = hookRunner.RunFileChanged(ctx, hooks.FileChangedData{
				Env:   env,
				Tool:  toolData.Tool,
				Files: files,
			})
		}
	}
	return outcome
}
