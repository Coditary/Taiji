package provider

import (
	"context"
	"strings"
	"time"
)

// Role identifies a chat message author.
type Role string

const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

// MessageMetrics stores persisted timing/throughput/model metadata for a turn.
type MessageMetrics struct {
	TotalDurationMs      int64   `json:"total_duration_ms,omitempty"`
	WaitDurationMs       int64   `json:"wait_duration_ms,omitempty"`
	ThinkingDurationMs   int64   `json:"thinking_duration_ms,omitempty"`
	GenerationDurationMs int64   `json:"generation_duration_ms,omitempty"`
	OutputTokens         int     `json:"output_tokens,omitempty"`
	InputTokens          int     `json:"input_tokens,omitempty"`
	EstimatedCostUSD     float64 `json:"estimated_cost_usd,omitempty"`
	TokensPerSec         float64 `json:"tokens_per_sec,omitempty"`
	HadThinking          bool    `json:"had_thinking,omitempty"`
	ToolCalls            int     `json:"tool_calls,omitempty"`
	ToolDurationMs       int64   `json:"tool_duration_ms,omitempty"`
	Steps                int     `json:"steps,omitempty"`
	ContextTokens        int     `json:"context_tokens,omitempty"`
	ContextWindow        int     `json:"context_window,omitempty"`
	ContextUsedPct       float64 `json:"context_used_pct,omitempty"`
	Provider             string  `json:"provider,omitempty"`
	Model                string  `json:"model,omitempty"`
	ThinkingLevel        string  `json:"thinking_level,omitempty"`
}

// Message is a chat message passed to providers.
type Message struct {
	Role          Role            `json:"role"`
	Content       string          `json:"content"`
	Name          string          `json:"name,omitempty"`
	ToolCallID    string          `json:"tool_call_id,omitempty"`
	ToolCalls     []ToolCall      `json:"tool_calls,omitempty"`
	IsError       bool            `json:"is_error,omitempty"`
	HiddenFromLLM bool            `json:"hidden_from_llm,omitempty"`
	Interrupted   bool            `json:"interrupted,omitempty"`
	Timestamp     time.Time       `json:"timestamp,omitempty"`
	Provider      string          `json:"provider,omitempty"`
	Model         string          `json:"model,omitempty"`
	ThinkingLevel string          `json:"thinking_level,omitempty"`
	Metrics       *MessageMetrics `json:"metrics,omitempty"`
}

// ToolDef describes a callable tool for the model.
type ToolDef struct {
	Name        string         `json:"name"`
	Namespace   string         `json:"namespace,omitempty"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
	Strict      bool           `json:"strict,omitempty"`
}

// LoRARef attaches an adapter to a base model.
type LoRARef struct {
	Path   string
	Weight float32
}

// CompletionRequest is a provider-agnostic chat completion request.
type CompletionRequest struct {
	Messages          []Message
	Tools             []ToolDef
	Model             string
	MaxTokens         int
	Temperature       float64
	TopP              float64
	TopK              int
	MinP              float64
	FrequencyPenalty  float64
	PresencePenalty   float64
	RepetitionPenalty float64
	Stop              []string
	Seed              *int
	LoRAs             []LoRARef
	ContextWindow     int
	ToolChoice        string // "auto", "required", or "none"
	ParallelToolCalls *bool  // nil keeps provider default; false enforces single-tool-per-turn
	Think             string // selected level; empty keeps the driver default
	OnDelta           func(delta string) error
	OnThinkDelta      func(delta string) error
}

// ToolCall is a model-requested tool invocation.
type ToolCall struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Args string `json:"args"` // JSON object string
}

// Usage reports token usage when available.
type Usage struct {
	InputTokens       int     `json:"input_tokens"`
	CachedInputTokens int     `json:"cached_input_tokens,omitempty"`
	OutputTokens      int     `json:"output_tokens"`
	LatencyMs         int64   `json:"latency_ms,omitempty"`
	TTFTMs            int64   `json:"ttft_ms,omitempty"`
	TokensPerSec      float64 `json:"tokens_per_sec,omitempty"`
	EstimatedCostUSD  float64 `json:"estimated_cost_usd,omitempty"`
}

// ThinkingBlock is one reasoning segment from the model.
type ThinkingBlock struct {
	Index  int    `json:"index"`
	Text   string `json:"text"`
	Source string `json:"source,omitempty"`
}

// JoinThinkingBlocks concatenates block text.
func JoinThinkingBlocks(blocks []ThinkingBlock) string {
	if len(blocks) == 0 {
		return ""
	}
	parts := make([]string, 0, len(blocks))
	for _, b := range blocks {
		if s := strings.TrimSpace(b.Text); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, "\n\n")
}

// CompletionResponse is a provider-agnostic chat completion response.
type CompletionResponse struct {
	Content        string
	ThinkingBlocks []ThinkingBlock
	ToolCalls      []ToolCall
	FinishReason   string
	Usage          Usage
}

// Provider completes chat requests. Implementations are selected via YAML `type`.
type Provider interface {
	ID() string
	Type() string
	Complete(ctx context.Context, req CompletionRequest) (*CompletionResponse, error)
}
