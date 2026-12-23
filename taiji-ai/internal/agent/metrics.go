package agent

import (
	"strings"
	"time"

	"github.com/coditary/taiji/internal/provider"
)

// RunMetrics summarizes timing and throughput for one user request.
type RunMetrics struct {
	TotalDurationMs      int64
	WaitDurationMs       int64
	ThinkingDurationMs   int64
	GenerationDurationMs int64
	OutputTokens         int
	InputTokens          int
	CachedInputTokens    int
	UncachedInputTokens  int
	PromptCacheHitRate   float64
	EstimatedCostUSD     float64
	TokensPerSec         float64
	HadThinking          bool
	Turns                int
	AvgTTFTMs            int64
	MaxTTFTMs            int64
	TurnTTFTsMs          []int64
	ToolCalls            int
	ToolDurationMs       int64
	EditAttempts         int
	EditMatchFailures    int
	EditMatchFailureRate float64
	Steps                int
	ContextTokens        int
	ContextWindow        int
	ContextUsedPct       float64
	ModelProfile         string
	Provider             string
	Model                string
	ThinkingLevel        string
	FormatViolations     int
	StuckLoops           int
	Timeouts             int
	Compactions          int
}

type runMetricsCollector struct {
	start time.Time

	waitDuration time.Duration
	waitStart    time.Time
	inWait       bool

	turnStart         time.Time
	turnTTFTDone      bool
	turnTTFTsMs       []int64
	lastTurnTTFTMs    int64
	turns             int
	cachedInputTokens int

	thinkingDuration time.Duration
	thinkingStart    time.Time
	inThinking       bool

	genStart        time.Time
	genEnd          time.Time
	inGeneration    bool
	outputTokens    int
	inputTokens     int
	estimatedCost   float64
	lastProviderTPS float64

	toolCalls         int
	toolDurationMs    int64
	editAttempts      int
	editMatchFailures int
	modelProfile      string
	formatViolations  int
	stuckLoops        int
	timeouts          int
	compactions       int

	finished bool
}

func newRunMetricsCollector() *runMetricsCollector {
	return &runMetricsCollector{start: time.Now()}
}

func (c *runMetricsCollector) OnCompletionStart() {
	if c == nil || c.finished {
		return
	}
	now := time.Now()
	c.turnStart = now
	c.turnTTFTDone = false
	if c.inWait {
		return
	}
	c.inWait = true
	c.waitStart = now
}

func (c *runMetricsCollector) recordTurnTTFTIfPending() {
	if c == nil || c.turnTTFTDone || c.turnStart.IsZero() {
		return
	}
	ms := time.Since(c.turnStart).Milliseconds()
	if ms < 0 {
		ms = 0
	}
	c.turnTTFTDone = true
	c.lastTurnTTFTMs = ms
	c.turnTTFTsMs = append(c.turnTTFTsMs, ms)
}

func (c *runMetricsCollector) OnCompletionFinished() {
	if c == nil || c.finished {
		return
	}
	c.recordTurnTTFTIfPending()
	c.pauseWait()
}

func (c *runMetricsCollector) pauseWait() {
	if c == nil || !c.inWait {
		return
	}
	c.waitDuration += time.Since(c.waitStart)
	c.inWait = false
}

func (c *runMetricsCollector) OnThinkingActivity() {
	if c == nil || c.finished {
		return
	}
	c.recordTurnTTFTIfPending()
	c.pauseWait()
	if !c.inThinking {
		c.inThinking = true
		c.thinkingStart = time.Now()
	}
}

func (c *runMetricsCollector) pauseThinking() {
	if c == nil || !c.inThinking {
		return
	}
	c.thinkingDuration += time.Since(c.thinkingStart)
	c.inThinking = false
}

func (c *runMetricsCollector) OnAnswerDelta() {
	if c == nil || c.finished {
		return
	}
	c.recordTurnTTFTIfPending()
	c.pauseWait()
	c.pauseThinking()
	now := time.Now()
	if !c.inGeneration {
		c.inGeneration = true
		c.genStart = now
	}
	c.genEnd = now
}

func (c *runMetricsCollector) AddUsage(u provider.Usage) {
	if c == nil {
		return
	}
	c.turns++
	if u.InputTokens > 0 {
		c.inputTokens += u.InputTokens
	}
	if u.CachedInputTokens > 0 {
		cached := u.CachedInputTokens
		if u.InputTokens > 0 && cached > u.InputTokens {
			cached = u.InputTokens
		}
		c.cachedInputTokens += cached
	}
	if u.OutputTokens > 0 {
		c.outputTokens += u.OutputTokens
	}
	if u.EstimatedCostUSD > 0 {
		c.estimatedCost += u.EstimatedCostUSD
	}
	if u.TokensPerSec > 0 {
		c.lastProviderTPS = u.TokensPerSec
	}
	if u.TTFTMs > 0 {
		c.lastTurnTTFTMs = u.TTFTMs
		if c.turnTTFTDone && len(c.turnTTFTsMs) > 0 {
			c.turnTTFTsMs[len(c.turnTTFTsMs)-1] = u.TTFTMs
		} else {
			c.turnTTFTDone = true
			c.turnTTFTsMs = append(c.turnTTFTsMs, u.TTFTMs)
		}
	}
}

func (c *runMetricsCollector) LastTurnTTFTMs() int64 {
	if c == nil {
		return 0
	}
	return c.lastTurnTTFTMs
}

func (c *runMetricsCollector) RecordEditAttempt(matchFailed bool) {
	if c == nil || c.finished {
		return
	}
	c.editAttempts++
	if matchFailed {
		c.editMatchFailures++
	}
}

func (c *runMetricsCollector) AddToolExecution(durationMs int64) {
	if c == nil || c.finished {
		return
	}
	c.toolCalls++
	if durationMs > 0 {
		c.toolDurationMs += durationMs
	}
}

func (c *runMetricsCollector) SetModelProfile(tier string) {
	if c == nil || c.finished {
		return
	}
	c.modelProfile = strings.TrimSpace(tier)
}

func (c *runMetricsCollector) AddFormatViolation() {
	if c == nil || c.finished {
		return
	}
	c.formatViolations++
}

func (c *runMetricsCollector) AddStuckLoop() {
	if c == nil || c.finished {
		return
	}
	c.stuckLoops++
}

func (c *runMetricsCollector) AddTimeout() {
	if c == nil || c.finished {
		return
	}
	c.timeouts++
}

func (c *runMetricsCollector) AddCompaction() {
	if c == nil || c.finished {
		return
	}
	c.compactions++
}

func (c *runMetricsCollector) Finalize(finalAnswer string) RunMetrics {
	if c == nil {
		return RunMetrics{}
	}
	c.finished = true
	c.pauseWait()
	c.pauseThinking()

	total := time.Since(c.start)
	if c.outputTokens == 0 && strings.TrimSpace(finalAnswer) != "" {
		c.outputTokens = estimateTokens(finalAnswer)
	}

	genDur := time.Duration(0)
	if c.inGeneration {
		genDur = c.genEnd.Sub(c.genStart)
	}

	tps := 0.0
	if genDur >= 50*time.Millisecond && c.outputTokens > 0 {
		tps = float64(c.outputTokens) / genDur.Seconds()
	} else if c.lastProviderTPS > 0 {
		tps = c.lastProviderTPS
	} else if c.outputTokens > 0 {
		remaining := total - c.thinkingDuration
		if remaining > 0 {
			tps = float64(c.outputTokens) / remaining.Seconds()
		}
	}

	uncached := c.inputTokens - c.cachedInputTokens
	if uncached < 0 {
		uncached = 0
	}
	cacheHitRate := 0.0
	if c.inputTokens > 0 {
		cacheHitRate = float64(c.cachedInputTokens) / float64(c.inputTokens)
	}
	var avgTTFT, maxTTFT int64
	if len(c.turnTTFTsMs) > 0 {
		var sum int64
		for _, v := range c.turnTTFTsMs {
			sum += v
			if v > maxTTFT {
				maxTTFT = v
			}
		}
		avgTTFT = sum / int64(len(c.turnTTFTsMs))
	}
	editFailRate := 0.0
	if c.editAttempts > 0 {
		editFailRate = float64(c.editMatchFailures) / float64(c.editAttempts)
	}
	ttftsCopy := append([]int64(nil), c.turnTTFTsMs...)

	return RunMetrics{
		TotalDurationMs:      total.Milliseconds(),
		WaitDurationMs:       c.waitDuration.Milliseconds(),
		ThinkingDurationMs:   c.thinkingDuration.Milliseconds(),
		GenerationDurationMs: genDur.Milliseconds(),
		OutputTokens:         c.outputTokens,
		InputTokens:          c.inputTokens,
		CachedInputTokens:    c.cachedInputTokens,
		UncachedInputTokens:  uncached,
		PromptCacheHitRate:   cacheHitRate,
		EstimatedCostUSD:     c.estimatedCost,
		TokensPerSec:         tps,
		HadThinking:          c.thinkingDuration > 0,
		Turns:                c.turns,
		AvgTTFTMs:            avgTTFT,
		MaxTTFTMs:            maxTTFT,
		TurnTTFTsMs:          ttftsCopy,
		ToolCalls:            c.toolCalls,
		ToolDurationMs:       c.toolDurationMs,
		EditAttempts:         c.editAttempts,
		EditMatchFailures:    c.editMatchFailures,
		EditMatchFailureRate: editFailRate,
		ModelProfile:         c.modelProfile,
		FormatViolations:     c.formatViolations,
		StuckLoops:           c.stuckLoops,
		Timeouts:             c.timeouts,
		Compactions:          c.compactions,
	}
}

func turnMetricsEventData(m RunMetrics) map[string]any {
	data := map[string]any{
		"total_duration_ms":       m.TotalDurationMs,
		"wait_duration_ms":        m.WaitDurationMs,
		"thinking_duration_ms":    m.ThinkingDurationMs,
		"generation_duration_ms":  m.GenerationDurationMs,
		"output_tokens":           m.OutputTokens,
		"input_tokens":            m.InputTokens,
		"cached_input_tokens":     m.CachedInputTokens,
		"uncached_input_tokens":   m.UncachedInputTokens,
		"prompt_cache_hit_rate":   m.PromptCacheHitRate,
		"estimated_cost_usd":      m.EstimatedCostUSD,
		"tokens_per_sec":          m.TokensPerSec,
		"had_thinking":            m.HadThinking,
		"turns":                   m.Turns,
		"avg_ttft_ms":             m.AvgTTFTMs,
		"max_ttft_ms":             m.MaxTTFTMs,
		"tool_calls":              m.ToolCalls,
		"tool_duration_ms":        m.ToolDurationMs,
		"edit_attempts":           m.EditAttempts,
		"edit_match_failures":     m.EditMatchFailures,
		"edit_match_failure_rate": m.EditMatchFailureRate,
		"steps":                   m.Steps,
		"context_tokens":          m.ContextTokens,
		"context_window":          m.ContextWindow,
		"context_used_pct":        m.ContextUsedPct,
		"model_profile":           m.ModelProfile,
		"format_violations":       m.FormatViolations,
		"stuck_loops":             m.StuckLoops,
		"timeouts":                m.Timeouts,
		"compactions":             m.Compactions,
	}
	if v := strings.TrimSpace(m.Provider); v != "" {
		data["provider"] = v
	}
	if v := strings.TrimSpace(m.Model); v != "" {
		data["model"] = v
	}
	if v := strings.TrimSpace(m.ThinkingLevel); v != "" {
		data["thinking_level"] = v
	}
	return data
}

func estimateTokens(text string) int {
	n := len([]rune(text))
	if n == 0 {
		return 0
	}
	return (n + 3) / 4
}
