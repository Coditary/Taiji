package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
	"github.com/coditary/taiji/internal/tools"
)

// validateToolCallsAgainstDefs validates all tool calls against the active tool schemas
// and returns normalized JSON arguments plus any concise schema errors.
func validateToolCallsAgainstDefs(calls []provider.ToolCall, defs []provider.ToolDef) ([]provider.ToolCall, []string) {
	if len(calls) == 0 {
		return calls, nil
	}
	defMap := make(map[string]tools.Definition, len(defs))
	for _, d := range defs {
		defMap[d.Name] = tools.Definition{
			Name:        d.Name,
			Namespace:   d.Namespace,
			Description: d.Description,
			Parameters:  d.Parameters,
		}
	}

	normalized := make([]provider.ToolCall, len(calls))
	var errs []string
	for i, tc := range calls {
		normalized[i] = tc
		def, ok := defMap[tc.Name]
		if !ok {
			errs = append(errs, fmt.Sprintf("unknown tool %q", tc.Name))
			continue
		}
		parsed, verr := tools.ValidateToolArgs(def, tc.Args)
		if verr != nil {
			errs = append(errs, verr.Error())
			continue
		}
		if raw, err := json.Marshal(parsed); err == nil {
			normalized[i].Args = string(raw)
		}
	}
	return normalized, errs
}

// validateAndRepairToolCalls validates model tool calls before execution.
// When validation fails and profile.MaxSchemaRetries > 0, it performs short ephemeral retries
// without polluting the persisted conversation history with malformed turns.
func validateAndRepairToolCalls(
	ctx context.Context,
	p provider.Provider,
	req RunRequest,
	baseMessages []provider.Message,
	stepMessages []provider.Message,
	stepToolDefs []provider.ToolDef,
	step int,
	profile taijicfg.ModelProfile,
	resp *provider.CompletionResponse,
	metrics *runMetricsCollector,
) ([]provider.Message, *provider.CompletionResponse, error) {
	if resp == nil || len(resp.ToolCalls) == 0 {
		return baseMessages, resp, nil
	}
	normalized, errs := validateToolCallsAgainstDefs(resp.ToolCalls, stepToolDefs)
	if len(errs) == 0 {
		resp.ToolCalls = normalized
		syncLastAssistantToolCalls(baseMessages, normalized)
		return baseMessages, resp, nil
	}

	if metrics != nil {
		metrics.AddFormatViolation()
	}

	maxRetries := profile.MaxSchemaRetries
	if maxRetries <= 0 || strings.EqualFold(strings.TrimSpace(resp.FinishReason), "length") {
		return baseMessages, resp, nil
	}

	// Build an ephemeral retry scratchpad starting from the pre-turn stepMessages so
	// malformed attempts never pollute baseMessages when retry succeeds.
	ephemeral := append([]provider.Message(nil), stepMessages...)
	currentResp := resp
	currentErrs := errs

	for attempt := 0; attempt < maxRetries; attempt++ {
		ephemeral = append(ephemeral, provider.Message{
			Role:      provider.RoleAssistant,
			Content:   currentResp.Content,
			ToolCalls: append([]provider.ToolCall(nil), currentResp.ToolCalls...),
		})
		for _, tc := range currentResp.ToolCalls {
			ephemeral = append(ephemeral, provider.Message{
				Role:       provider.RoleTool,
				Name:       tc.Name,
				ToolCallID: tc.ID,
				Content:    "schema error: " + strings.Join(currentErrs, "; ") + ". Retry with valid flat JSON matching the tool schema.",
			})
		}

		compReq := buildCompletionRequestWithProfile(req, p, ephemeral, stepToolDefs, step, false, profile, true, nil, nil)
		retryResp, err := p.Complete(ctx, compReq)
		if err != nil {
			return baseMessages, currentResp, nil
		}
		if metrics != nil {
			metrics.AddUsage(retryResp.Usage)
		}
		if len(retryResp.ToolCalls) == 0 {
			embedded := ParseEmbeddedToolCalls(retryResp.Content)
			if len(embedded) > 0 {
				retryResp.ToolCalls = embedded
			}
		}
		if len(retryResp.ToolCalls) == 0 {
			// Model chose to answer directly instead of calling a tool.
			cleaned := dropLastAssistantToolCallMessage(baseMessages)
			return cleaned, retryResp, nil
		}
		normRetry, retryErrs := validateToolCallsAgainstDefs(retryResp.ToolCalls, stepToolDefs)
		if len(retryErrs) == 0 {
			retryResp.ToolCalls = normRetry
			cleaned := replaceLastAssistantToolCalls(baseMessages, retryResp.Content, normRetry)
			return cleaned, retryResp, nil
		}
		if metrics != nil {
			metrics.AddFormatViolation()
		}
		currentResp = retryResp
		currentErrs = retryErrs
	}

	return baseMessages, currentResp, nil
}

func syncLastAssistantToolCalls(messages []provider.Message, calls []provider.ToolCall) {
	if len(messages) == 0 {
		return
	}
	last := &messages[len(messages)-1]
	if last.Role == provider.RoleAssistant && len(last.ToolCalls) > 0 {
		last.ToolCalls = append([]provider.ToolCall(nil), calls...)
	}
}

func dropLastAssistantToolCallMessage(messages []provider.Message) []provider.Message {
	if len(messages) == 0 {
		return messages
	}
	last := messages[len(messages)-1]
	if last.Role == provider.RoleAssistant && len(last.ToolCalls) > 0 {
		return append([]provider.Message(nil), messages[:len(messages)-1]...)
	}
	return messages
}

func replaceLastAssistantToolCalls(messages []provider.Message, content string, calls []provider.ToolCall) []provider.Message {
	out := append([]provider.Message(nil), messages...)
	if len(out) > 0 && out[len(out)-1].Role == provider.RoleAssistant && len(out[len(out)-1].ToolCalls) > 0 {
		out[len(out)-1].Content = content
		out[len(out)-1].ToolCalls = append([]provider.ToolCall(nil), calls...)
		return out
	}
	return append(out, provider.Message{
		Role:      provider.RoleAssistant,
		Content:   content,
		ToolCalls: append([]provider.ToolCall(nil), calls...),
	})
}
