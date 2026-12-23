package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/modelref"
	"github.com/coditary/taiji/internal/wujipath"
	"github.com/coditary/wuji-core/chatformat"
)

type wujiProvider struct {
	id          string
	driverID    string
	endpoint    string
	wujiRoot    string
	model       string
	maxTokens   int
	temperature float64
	cfg         *taijicfg.Config
	client      *WujiCoreClient
	dial        func(context.Context) (*WujiCoreClient, error)
	restartCore func(context.Context) error
	after       func(time.Duration) <-chan time.Time
}

func newWujiProvider(id string, pc taijicfg.ProviderConfig, cfg *taijicfg.Config) (Provider, error) {
	driverID := strings.TrimSpace(pc.ProviderID)
	if driverID == "" {
		driverID = id
	}
	cfgRoot := ""
	wujiRoot := strings.TrimSpace(pc.WujiRoot)
	if cfg != nil {
		cfgRoot = cfg.Root
		if wujiRoot == "" {
			wujiRoot = strings.TrimSpace(cfg.Wuji.WujiRoot)
		}
	}
	return &wujiProvider{
		id:          id,
		driverID:    driverID,
		endpoint:    resolveWujiEndpoint(pc, cfg),
		wujiRoot:    resolveWujiRoot(wujiRoot, cfgRoot),
		model:       strings.TrimSpace(pc.Model),
		maxTokens:   pc.MaxTokens,
		temperature: pc.Temperature,
		cfg:         cfg,
	}, nil
}

func (p *wujiProvider) ensureClient(ctx context.Context) error {
	if p.client != nil {
		return nil
	}
	var client *WujiCoreClient
	var err error
	if p.dial != nil {
		client, err = p.dial(ctx)
	} else {
		client, err = DialWujiCore(ctx, p.endpoint, p.wujiRoot)
	}
	if err != nil {
		return fmt.Errorf("connect wuji core at %s: %w", p.endpoint, err)
	}
	p.client = client
	return nil
}

func resolveWujiEndpoint(pc taijicfg.ProviderConfig, cfg *taijicfg.Config) string {
	cfgRoot := ""
	if cfg != nil {
		cfgRoot = cfg.Root
	}
	ep := strings.TrimSpace(pc.Endpoint)
	if ep != "" && ep != "auto" {
		return normalizeWujiEndpoint(ep, cfgRoot)
	}
	wujiRoot := strings.TrimSpace(pc.WujiRoot)
	if wujiRoot == "" && cfg != nil {
		wujiRoot = strings.TrimSpace(cfg.Wuji.WujiRoot)
	}
	return defaultWujiCoreEndpoint(resolveWujiRoot(wujiRoot, cfgRoot))
}

func (p *wujiProvider) ID() string   { return p.id }
func (p *wujiProvider) Type() string { return "wuji" }

const wujiCompleteAttempts = 4

func isTransientWujiErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "context canceled") || strings.Contains(msg, "permission denied") {
		return false
	}
	needles := []string{
		"connection refused",
		"connection reset",
		"connection is closing",
		"unavailable",
		"transport",
		"eof",
		"broken pipe",
		"closed network connection",
		"goaway",
		"rst_stream",
		"i/o timeout",
		"temporarily unavailable",
		"server shutdown",
		"process has terminated",
		"runner exited",
		"model is loading",
		"loading model",
		"driver is not running",
		"driver not running",
		"502 bad gateway",
		"503 service unavailable",
		"504 gateway timeout",
		"overloaded",
		"stream truncated",
	}
	for _, n := range needles {
		if strings.Contains(msg, n) {
			return true
		}
	}
	return false
}

// wujiRetryAction decides how to recover after a failed attempt.
// The first blip only reconnects the client. Later failures restart wuji-core,
// which drops stale driver links after an idle shutdown.
func wujiRetryAction(attempt int) (reconnect, restartDaemon bool, wait time.Duration) {
	if attempt < 0 || attempt >= wujiCompleteAttempts-1 {
		return false, false, 0
	}
	wait = time.Duration(attempt+1) * 250 * time.Millisecond
	return true, attempt >= 1, wait
}

func (p *wujiProvider) textRequestBody(req CompletionRequest) map[string]any {
	messages := req.Messages
	if len(req.Tools) > 0 {
		messages = fromChatformatMessages(chatformat.SanitizeMessages(toChatformatMessages(messages)))
	}
	model := firstNonEmpty(req.Model, p.model)
	model = modelref.Expand(model, modelref.Candidates(p.cfg, p.id, p.model, model))
	temperature := firstPositiveFloat(req.Temperature, p.temperature)
	if temperature == 0 {
		temperature = 0.7
	}
	reqBody := map[string]any{
		"messages":    messages,
		"tools":       req.Tools,
		"model":       model,
		"max_tokens":  firstPositive(req.MaxTokens, p.maxTokens),
		"temperature": temperature,
		"stream":      req.OnDelta != nil,
	}
	if think := strings.TrimSpace(req.Think); think != "" {
		reqBody["think"] = think
	}
	if req.ContextWindow > 0 {
		reqBody["context_window"] = req.ContextWindow
	}
	if tc := strings.TrimSpace(req.ToolChoice); tc != "" {
		reqBody["tool_choice"] = tc
	}
	if req.TopP != 0 {
		reqBody["top_p"] = req.TopP
	}
	if req.TopK != 0 {
		reqBody["top_k"] = req.TopK
	}
	if req.MinP != 0 {
		reqBody["min_p"] = req.MinP
	}
	if req.FrequencyPenalty != 0 {
		reqBody["frequency_penalty"] = req.FrequencyPenalty
	}
	if req.PresencePenalty != 0 {
		reqBody["presence_penalty"] = req.PresencePenalty
	}
	if req.RepetitionPenalty != 0 {
		reqBody["repetition_penalty"] = req.RepetitionPenalty
	}
	if len(req.Stop) > 0 {
		reqBody["stop_sequences"] = req.Stop
	}
	if req.Seed != nil {
		reqBody["seed"] = *req.Seed
	}
	if len(req.LoRAs) > 0 {
		loras := make([]map[string]any, 0, len(req.LoRAs))
		for _, lora := range req.LoRAs {
			loras = append(loras, map[string]any{"Path": lora.Path, "Weight": lora.Weight})
		}
		reqBody["loras"] = loras
	}
	return reqBody
}

func (p *wujiProvider) Complete(ctx context.Context, req CompletionRequest) (*CompletionResponse, error) {
	reqBody := p.textRequestBody(req)
	payload := map[string]any{
		"driver_id": p.driverID,
		"request":   reqBody,
	}
	var out []byte
	var err error
	for attempt := 0; attempt < wujiCompleteAttempts; attempt++ {
		if err = p.ensureClient(ctx); err != nil {
			if !isTransientWujiErr(err) || attempt == wujiCompleteAttempts-1 {
				return nil, err
			}
		} else if req.OnDelta != nil {
			out, err = p.client.generateTextStream(ctx, payload, req.OnDelta, req.OnThinkDelta)
		} else {
			out, err = p.client.call(ctx, "GenerateText", payload)
		}
		if err == nil {
			break
		}
		reconnect, restart, wait := wujiRetryAction(attempt)
		if !isTransientWujiErr(err) || !reconnect {
			return nil, err
		}
		if p.client != nil {
			_ = p.client.Close()
			p.client = nil
		}
		if restart {
			restartCore := p.restartCore
			if restartCore == nil {
				restartCore = func(ctx context.Context) error {
					return wujipath.RestartCoreDaemon(ctx, p.wujiRoot, p.endpoint)
				}
			}
			_ = restartCore(ctx)
		}
		after := p.after
		if after == nil {
			after = time.After
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-after(wait):
		}
	}
	if err != nil {
		return nil, err
	}
	var wujiResp struct {
		Text                 string          `json:"text"`
		ThinkingBlocks       []ThinkingBlock `json:"thinking_blocks"`
		Thinking             string          `json:"thinking"`
		TokensUsed           int             `json:"tokens_used"`
		InputTokens          int             `json:"input_tokens"`
		CachedInputTokens    int             `json:"cached_input_tokens"`
		CachedTokens         int             `json:"cached_tokens"`
		PromptCacheHitTokens int             `json:"prompt_cache_hit_tokens"`
		LatencyMs            int64           `json:"latency_ms"`
		TTFTMs               int64           `json:"ttft_ms"`
		TokensPerSec         float64         `json:"tokens_per_sec"`
		EstimatedCostUSD     float64         `json:"estimated_cost_usd"`
		FinishReason         string          `json:"finish_reason"`
		ToolCalls            []ToolCall      `json:"tool_calls"`
	}
	if err := json.Unmarshal(out, &wujiResp); err != nil {
		return nil, fmt.Errorf("decode wuji GenerateText response: %w", err)
	}
	blocks := wujiResp.ThinkingBlocks
	if len(blocks) == 0 && strings.TrimSpace(wujiResp.Thinking) != "" {
		blocks = []ThinkingBlock{{Index: 0, Text: wujiResp.Thinking}}
	}
	cached := firstPositive(wujiResp.CachedInputTokens, firstPositive(wujiResp.CachedTokens, wujiResp.PromptCacheHitTokens))
	return &CompletionResponse{
		Content:        wujiResp.Text,
		ThinkingBlocks: blocks,
		ToolCalls:      wujiResp.ToolCalls,
		FinishReason:   wujiResp.FinishReason,
		Usage: Usage{
			InputTokens:       wujiResp.InputTokens,
			CachedInputTokens: cached,
			OutputTokens:      wujiResp.TokensUsed,
			LatencyMs:         wujiResp.LatencyMs,
			TTFTMs:            wujiResp.TTFTMs,
			TokensPerSec:      wujiResp.TokensPerSec,
			EstimatedCostUSD:  wujiResp.EstimatedCostUSD,
		},
	}, nil
}

func firstPositive(a, b int) int {
	if a > 0 {
		return a
	}
	return b
}

func firstPositiveFloat(a, b float64) float64 {
	if a > 0 {
		return a
	}
	return b
}

func firstNonEmpty(parts ...string) string {
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			return p
		}
	}
	return ""
}
