package agent

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/provider"
)

type scriptedRetryProvider struct {
	id       string
	outcomes []struct {
		resp *provider.CompletionResponse
		err  error
	}
	requests []provider.CompletionRequest
}

func (p *scriptedRetryProvider) ID() string   { return p.id }
func (p *scriptedRetryProvider) Type() string { return "mock" }
func (p *scriptedRetryProvider) Complete(ctx context.Context, req provider.CompletionRequest) (*provider.CompletionResponse, error) {
	idx := len(p.requests)
	p.requests = append(p.requests, req)
	if idx >= len(p.outcomes) {
		return &provider.CompletionResponse{Content: "done"}, nil
	}
	return p.outcomes[idx].resp, p.outcomes[idx].err
}

func withNoRetrySleep(t *testing.T) {
	t.Helper()
	orig := retrySleep
	retrySleep = func(ctx context.Context, d time.Duration) error {
		return ctx.Err()
	}
	t.Cleanup(func() { retrySleep = orig })
}

func TestCompleteWithRetryHandlesTransientErrorsAndPreservesTools(t *testing.T) {
	withNoRetrySleep(t)
	cases := []struct {
		name string
		err  error
	}{
		{"empty_model_response", errors.New("remote generate text: rpc error: code = Unknown desc = empty response from model")},
		{"truncated_stream_eof", errors.New("stream recv: unexpected EOF")},
		{"http_502", errors.New("openai api 502 Bad Gateway: upstream crashed")},
		{"http_503", errors.New("anthropic api 503 Service Unavailable: overloaded")},
		{"http_504", errors.New("openai api 504 Gateway Timeout")},
		{"rpc_unavailable", errors.New("rpc error: code = Unavailable desc = transport is closing")},
	}

	tools := []provider.ToolDef{{Name: "edit_file", Description: "edit"}}
	msgs := []provider.Message{
		{Role: provider.RoleSystem, Content: "sys"},
		{Role: provider.RoleUser, Content: "fix bug"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := &scriptedRetryProvider{
				id: "p",
				outcomes: []struct {
					resp *provider.CompletionResponse
					err  error
				}{
					{err: tc.err},
					{err: tc.err},
					{resp: &provider.CompletionResponse{
						ToolCalls: []provider.ToolCall{{ID: "tc1", Name: "edit_file", Args: `{"path":"a.go"}`}},
					}},
				},
			}
			working := append([]provider.Message(nil), msgs...)
			resp, err := completeWithRetryOpts(
				context.Background(),
				p,
				RunRequest{Goal: "fix bug"},
				working,
				tools,
				2,
				false,
				completeOptions{profile: taijicfg.ModelProfileForTier(taijicfg.ModelProfileLocal16GB), profileActive: true},
				nil,
				nil,
				newRunMetricsCollector(),
			)
			if err != nil {
				t.Fatalf("expected retry recovery, got err=%v", err)
			}
			if resp == nil || len(resp.ToolCalls) != 1 || resp.ToolCalls[0].Name != "edit_file" {
				t.Fatalf("expected tool call response, got %+v", resp)
			}
			if len(p.requests) != 3 {
				t.Fatalf("expected 3 attempts, got %d", len(p.requests))
			}
			// Must NOT strip tools or append broken turns to working history.
			for i, r := range p.requests {
				if len(r.Tools) != 1 {
					t.Fatalf("attempt %d stripped tools: %+v", i, r.Tools)
				}
				if len(r.Messages) != len(msgs) {
					t.Fatalf("attempt %d mutated message history: got %d want %d", i, len(r.Messages), len(msgs))
				}
			}
		})
	}
}

func TestCompleteWithRetryRetriesEmptyPayloadResponse(t *testing.T) {
	withNoRetrySleep(t)
	tools := []provider.ToolDef{{Name: "read_file", Description: "read"}}
	msgs := []provider.Message{
		{Role: provider.RoleSystem, Content: "sys"},
		{Role: provider.RoleUser, Content: "read file"},
	}
	p := &scriptedRetryProvider{
		id: "p",
		outcomes: []struct {
			resp *provider.CompletionResponse
			err  error
		}{
			// Provider returned nil error but completely empty response.
			{resp: &provider.CompletionResponse{Content: "   "}},
			{resp: &provider.CompletionResponse{Content: ""}},
			{resp: &provider.CompletionResponse{
				ToolCalls: []provider.ToolCall{{ID: "1", Name: "read_file", Args: `{"path":"a.go"}`}},
			}},
		},
	}

	resp, err := completeWithRetryOpts(
		context.Background(),
		p,
		RunRequest{Goal: "read file"},
		msgs,
		tools,
		1,
		false,
		completeOptions{},
		nil,
		nil,
		newRunMetricsCollector(),
	)
	if err != nil {
		t.Fatalf("expected empty payload retry to succeed, got %v", err)
	}
	if len(resp.ToolCalls) != 1 {
		t.Fatalf("expected tool call on 3rd attempt, got %+v", resp)
	}
	if len(p.requests) != 3 {
		t.Fatalf("expected 3 attempts, got %d", len(p.requests))
	}
}

func TestCompleteWithRetryDoesNotRetryNonTransientErrors(t *testing.T) {
	withNoRetrySleep(t)
	for _, msg := range []string{
		"openai api 400 Bad Request: invalid schema",
		"anthropic api 401 Unauthorized: invalid api key",
		"openai api 403 Forbidden",
	} {
		p := &scriptedRetryProvider{
			id: "p",
			outcomes: []struct {
				resp *provider.CompletionResponse
				err  error
			}{
				{err: errors.New(msg)},
				{resp: &provider.CompletionResponse{Content: "should not be reached"}},
			},
		}
		_, err := completeWithRetryOpts(
			context.Background(),
			p,
			RunRequest{Goal: "hi"},
			[]provider.Message{{Role: provider.RoleUser, Content: "hi"}},
			nil,
			1,
			false,
			completeOptions{},
			nil,
			nil,
			newRunMetricsCollector(),
		)
		if err == nil || !strings.Contains(err.Error(), msg) {
			t.Fatalf("expected immediate error %q, got %v", msg, err)
		}
		if len(p.requests) != 1 {
			t.Fatalf("expected 1 attempt for non-transient %q, got %d", msg, len(p.requests))
		}
	}
}

func TestCompleteWithRetryKeepsToolsOnFinalAttempt(t *testing.T) {
	withNoRetrySleep(t)
	tools := []provider.ToolDef{{Name: "verify", Description: "verify"}}
	p := &scriptedRetryProvider{
		id: "p",
		outcomes: []struct {
			resp *provider.CompletionResponse
			err  error
		}{
			{err: errors.New("empty response from model")},
			{err: errors.New("empty response from model")},
			{err: errors.New("empty response from model")},
			{resp: &provider.CompletionResponse{
				ToolCalls: []provider.ToolCall{{ID: "v1", Name: "verify", Args: `{}`}},
			}},
		},
	}
	resp, err := completeWithRetryOpts(
		context.Background(),
		p,
		RunRequest{Goal: "verify"},
		[]provider.Message{{Role: provider.RoleUser, Content: "verify"}},
		tools,
		2,
		false,
		completeOptions{},
		nil,
		nil,
		newRunMetricsCollector(),
	)
	if err != nil {
		t.Fatalf("expected recovery on final attempt, got %v", err)
	}
	if len(resp.ToolCalls) != 1 {
		t.Fatalf("expected tool call on final attempt, got %+v", resp)
	}
	if len(p.requests) != 4 || len(p.requests[3].Tools) != 1 || p.requests[3].ToolChoice == "none" {
		t.Fatalf("final attempt must preserve tools, got req=%+v", p.requests[len(p.requests)-1])
	}
}

func TestCompleteWithRetryFallsBackToTextTurnAfterAllEmptyRetriesFail(t *testing.T) {
	withNoRetrySleep(t)
	tools := []provider.ToolDef{{Name: "write_file", Description: "write"}}
	msgs := []provider.Message{
		{Role: provider.RoleSystem, Content: "sys"},
		{Role: provider.RoleUser, Content: "implement scheduler.go"},
	}
	p := &scriptedRetryProvider{
		id: "p",
		outcomes: []struct {
			resp *provider.CompletionResponse
			err  error
		}{
			{resp: &provider.CompletionResponse{FinishReason: "stop"}},
			{resp: &provider.CompletionResponse{FinishReason: "stop"}},
			{resp: &provider.CompletionResponse{FinishReason: "stop"}},
			{resp: &provider.CompletionResponse{FinishReason: "length"}},
			{resp: &provider.CompletionResponse{Content: "Next I will write scheduler.go cleanly."}},
		},
	}
	recovered := false
	resp, err := completeWithRetryOpts(
		context.Background(),
		p,
		RunRequest{Goal: "implement scheduler.go"},
		append([]provider.Message(nil), msgs...),
		tools,
		8,
		false,
		completeOptions{recoveredFromEmpty: &recovered},
		nil,
		nil,
		newRunMetricsCollector(),
	)
	if err != nil {
		t.Fatalf("expected text-only recovery turn to succeed, got err=%v", err)
	}
	if resp == nil || !strings.Contains(resp.Content, "scheduler.go") {
		t.Fatalf("unexpected fallback response: %+v", resp)
	}
	if !recovered {
		t.Fatal("expected recoveredFromEmpty flag to be true")
	}
	if len(p.requests) != 5 {
		t.Fatalf("expected 5 requests (4 tool retries + 1 text fallback), got %d", len(p.requests))
	}
	lastReq := p.requests[4]
	if lastReq.ToolChoice != "none" || lastReq.MaxTokens != 400 {
		t.Fatalf("expected fallback to use tool_choice=none & max_tokens=400, got tool_choice=%q max_tokens=%d",
			lastReq.ToolChoice, lastReq.MaxTokens)
	}
}

func TestCompleteWithRetryBumpsTemperatureOnRepeatLimitError(t *testing.T) {
	withNoRetrySleep(t)
	p := &scriptedRetryProvider{
		id: "p",
		outcomes: []struct {
			resp *provider.CompletionResponse
			err  error
		}{
			{err: errors.New(`openai api 500 Internal Server Error: {"error":{"message":"prediction aborted, token repeat limit reached"}}`)},
			{resp: &provider.CompletionResponse{Content: "recovered"}},
		},
	}
	resp, err := completeWithRetryOpts(
		context.Background(),
		p,
		RunRequest{Goal: "fix apply.go"},
		[]provider.Message{{Role: provider.RoleUser, Content: "fix apply.go"}},
		[]provider.ToolDef{{Name: "write_file"}},
		8,
		false,
		completeOptions{},
		nil,
		nil,
		newRunMetricsCollector(),
	)
	if err != nil {
		t.Fatalf("expected retry recovery on repeat limit error, got %v", err)
	}
	if resp == nil || resp.Content != "recovered" {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if len(p.requests) != 2 || p.requests[1].Temperature <= 0.1 {
		t.Fatalf("expected retry temperature bump on repeat limit error, got reqs=%+v", p.requests)
	}
}

func TestCompleteWithRetryShortCircuitsRepeatedLargeDroppedResponses(t *testing.T) {
	withNoRetrySleep(t)
	tools := []provider.ToolDef{{Name: "edit_file", Description: "edit"}}
	p := &scriptedRetryProvider{
		id: "p",
		outcomes: []struct {
			resp *provider.CompletionResponse
			err  error
		}{
			// Attempt 0: large response dropped (no content, no tool calls).
			{resp: &provider.CompletionResponse{FinishReason: "stop", Usage: provider.Usage{OutputTokens: 665}}},
			// Attempt 1 (temp bumped): still large dropped response -> must bail straight to text fallback!
			{resp: &provider.CompletionResponse{FinishReason: "stop", Usage: provider.Usage{OutputTokens: 657}}},
			// Fallback text-only turn:
			{resp: &provider.CompletionResponse{Content: "Proceeding with edit_file."}},
		},
	}
	recovered := false
	resp, err := completeWithRetryOpts(
		context.Background(),
		p,
		RunRequest{Goal: "fix wal.go"},
		[]provider.Message{{Role: provider.RoleUser, Content: "fix wal.go"}},
		tools,
		7,
		false,
		completeOptions{recoveredFromEmpty: &recovered},
		nil,
		nil,
		newRunMetricsCollector(),
	)
	if err != nil {
		t.Fatalf("expected short-circuit fallback to succeed, got err=%v", err)
	}
	if !recovered || resp == nil || !strings.Contains(resp.Content, "edit_file") {
		t.Fatalf("unexpected fallback result recovered=%v resp=%+v", recovered, resp)
	}
	// Must be 3 requests total: attempt 0, attempt 1 (temp bump), then tc="none" fallback (NOT 5).
	if len(p.requests) != 3 {
		t.Fatalf("expected 3 requests (2 tool attempts + 1 text fallback), got %d", len(p.requests))
	}
	if p.requests[2].ToolChoice != "none" || p.requests[2].MaxTokens != 400 {
		t.Fatalf("expected request 2 to be text-only fallback, got tc=%q mt=%d", p.requests[2].ToolChoice, p.requests[2].MaxTokens)
	}
}
