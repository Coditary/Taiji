package settings

import (
	"strings"

	taijicfg "github.com/coditary/taiji/internal/config"
)

// Appearance is the subset of TUI settings-modal appearance fields exposed to the web UI.
type Appearance struct {
	UILocale                       string `json:"ui_locale"`
	UITheme                        string `json:"ui_theme"`
	UICorners                      string `json:"ui_corners"`
	ContextBarStyle                string `json:"context_bar_style"`
	ToolCallDensity                string `json:"tool_call_density"`
	FileDiffLayout                 string `json:"file_diff_layout"`
	ActivitySpacingLines           int    `json:"activity_spacing_lines"`
	MessageSpacingLines            int    `json:"message_spacing_lines"`
	ActivityShowPipelineTitle      bool   `json:"activity_show_pipeline_title"`
	ToolExpandShowParameters       bool   `json:"tool_expand_show_parameters"`
	ToolExpandShowResult           bool   `json:"tool_expand_show_result"`
	ToolExpandArgsFormat           string `json:"tool_expand_args_format"`
	ToolExpandResultFormat         string `json:"tool_expand_result_format"`
	TurnMetricsShowActions         bool   `json:"turn_metrics_show_actions"`
	CodeBlockWrap                  bool   `json:"code_block_wrap"`
	ChatWidth                      string `json:"chat_width"`
	ReduceMotion                   bool   `json:"reduce_motion"`
	MessageTimestamps              bool   `json:"message_timestamps"`
	MessageTimeClock               string `json:"message_time_clock"`
	StickyUserMessage              bool   `json:"sticky_user_message"`
	MessageFillBackground          bool   `json:"message_fill_background"`
	UserMessageFillBackground      bool   `json:"user_message_fill_background"`
	AssistantMessageFillBackground bool   `json:"assistant_message_fill_background"`
	UserMessageStyle               string `json:"user_message_style"`
	UserMessageAlign               string `json:"user_message_align"`
	UserMessageMaxWidthPct         int    `json:"user_message_max_width_pct"`
	AssistantMessageStyle          string `json:"assistant_message_style"`
	AssistantMessageAlign          string `json:"assistant_message_align"`
	AssistantMessageMaxWidthPct    int    `json:"assistant_message_max_width_pct"`
	AutoCompactContextPct          int    `json:"auto_compact_context_pct"`
}

// FillAppearance copies effective UI config into Appearance.
func FillAppearance(ui taijicfg.UIConfig) Appearance {
	theme := strings.TrimSpace(ui.Theme)
	if theme == "" {
		theme = "dark"
	}
	corners := strings.TrimSpace(ui.CornerStyle)
	if corners == "" {
		corners = "square"
	}
	out := Appearance{
		UILocale:                       ui.LocaleOrDefault(),
		UITheme:                        theme,
		UICorners:                      corners,
		ContextBarStyle:                ui.ContextBarStyleOrDefault(),
		ToolCallDensity:                ui.ToolCallDensityOrDefault(),
		FileDiffLayout:                 ui.FileDiffLayoutOrDefault(),
		ActivitySpacingLines:           ui.ActivitySpacingLinesOrDefault(),
		MessageSpacingLines:            ui.MessageSpacingLinesOrDefault(),
		ActivityShowPipelineTitle:      ui.ActivityShowPipelineTitleOrDefault(),
		ToolExpandShowParameters:       ui.ToolExpandShowParametersOrDefault(),
		ToolExpandShowResult:           ui.ToolExpandShowResultOrDefault(),
		ToolExpandArgsFormat:           ui.ToolExpandArgsFormatOrDefault(),
		ToolExpandResultFormat:         ui.ToolExpandResultFormatOrDefault(),
		TurnMetricsShowActions:         ui.TurnMetrics.ShowActionsOrDefault(),
		MessageTimestamps:              ui.MessageTimestampsOrDefault(),
		MessageTimeClock:               ui.MessageTimeClockOrDefault(),
		StickyUserMessage:              ui.StickyUserMessageOrDefault(),
		MessageFillBackground:          ui.MessageFillBackgroundOrDefault(),
		UserMessageFillBackground:      ui.UserMessageFillBackgroundOrDefault(),
		AssistantMessageFillBackground: ui.AssistantMessageFillBackgroundOrDefault(),
		UserMessageStyle:               ui.UserMessageStyleOrDefault(),
		UserMessageAlign:               ui.UserMessageAlignOrDefault(),
		UserMessageMaxWidthPct:         ui.UserMessageMaxWidthPctOrDefault(),
		AssistantMessageStyle:          ui.AssistantMessageStyleOrDefault(),
		AssistantMessageAlign:          ui.AssistantMessageAlignOrDefault(),
		AssistantMessageMaxWidthPct:    ui.AssistantMessageMaxWidthPctOrDefault(),
		AutoCompactContextPct:          ui.AutoCompactContextPct,
	}
	if ui.CodeBlockWrap != nil {
		out.CodeBlockWrap = *ui.CodeBlockWrap
	} else {
		out.CodeBlockWrap = true
	}
	if ui.ReduceMotion != nil {
		out.ReduceMotion = *ui.ReduceMotion
	}
	switch ui.ChatMaxWidth {
	case 0:
		out.ChatWidth = "auto"
	case 88:
		out.ChatWidth = "narrow"
	case 120:
		out.ChatWidth = "medium"
	default:
		if ui.ChatMaxWidth > 0 {
			out.ChatWidth = "wide"
		} else {
			out.ChatWidth = "auto"
		}
	}
	return out
}

// ApplyAppearance persists appearance fields onto project config (mirrors embed applyAppearancePrefs).
func ApplyAppearance(cfg *taijicfg.Config, p Appearance) {
	if cfg == nil {
		return
	}
	theme := strings.TrimSpace(p.UITheme)
	if theme == "" {
		theme = "dark"
	}
	cfg.UI.Theme = theme
	cfg.UI.Locale = taijicfg.NormalizeUILocale(p.UILocale)
	cfg.UI.ToolLabels.Locale = taijicfg.NormalizeUILocale(p.UILocale)
	corners := strings.TrimSpace(p.UICorners)
	if corners == "" {
		corners = "square"
	}
	switch strings.ToLower(corners) {
	case "rounded":
		corners = "rounded"
	case "flat", "filled", "minimal":
		corners = "flat"
	default:
		corners = "square"
	}
	cfg.UI.CornerStyle = corners
	cfg.UI.ContextBarStyle = taijicfg.NormalizeContextBarStyle(p.ContextBarStyle)
	show := p.TurnMetricsShowActions
	cfg.UI.TurnMetrics.ShowActions = &show
	cfg.UI.ToolCallDensity = taijicfg.NormalizeToolCallDensity(p.ToolCallDensity)
	cfg.UI.FileDiffLayout = taijicfg.NormalizeFileDiffLayout(p.FileDiffLayout)
	cfg.UI.ActivitySpacingLines = taijicfg.ClampSpacingLines(p.ActivitySpacingLines)
	cfg.UI.MessageSpacingLines = taijicfg.ClampSpacingLines(p.MessageSpacingLines)
	showPipeline := p.ActivityShowPipelineTitle
	cfg.UI.ActivityShowPipelineTitle = &showPipeline
	showToolParams := p.ToolExpandShowParameters
	cfg.UI.ToolExpandShowParameters = &showToolParams
	showToolResult := p.ToolExpandShowResult
	cfg.UI.ToolExpandShowResult = &showToolResult
	cfg.UI.ToolExpandArgsFormat = taijicfg.NormalizeToolExpandArgsFormat(p.ToolExpandArgsFormat)
	cfg.UI.ToolExpandResultFormat = taijicfg.NormalizeToolExpandResultFormat(p.ToolExpandResultFormat)
	wrap := p.CodeBlockWrap
	cfg.UI.CodeBlockWrap = &wrap
	switch strings.TrimSpace(p.ChatWidth) {
	case "narrow":
		cfg.UI.ChatMaxWidth = 88
	case "medium":
		cfg.UI.ChatMaxWidth = 120
	case "wide":
		cfg.UI.ChatMaxWidth = 160
	default:
		cfg.UI.ChatMaxWidth = 0
	}
	motion := p.ReduceMotion
	cfg.UI.ReduceMotion = &motion
	ts := p.MessageTimestamps
	cfg.UI.MessageTimestamps = &ts
	cfg.UI.MessageTimeClock = taijicfg.UIConfig{MessageTimeClock: p.MessageTimeClock}.MessageTimeClockOrDefault()
	sticky := p.StickyUserMessage
	cfg.UI.StickyUserMessage = &sticky
	msgFill := p.MessageFillBackground
	cfg.UI.MessageFillBackground = &msgFill
	userFill := p.UserMessageFillBackground
	cfg.UI.UserMessageFillBackground = &userFill
	asstFill := p.AssistantMessageFillBackground
	cfg.UI.AssistantMessageFillBackground = &asstFill
	cfg.UI.UserMessageStyle = taijicfg.NormalizeUserMessageStyle(p.UserMessageStyle)
	cfg.UI.UserMessageAlign = taijicfg.NormalizeMessageAlign(p.UserMessageAlign)
	cfg.UI.UserMessageMaxWidthPct = taijicfg.UIConfig{UserMessageMaxWidthPct: p.UserMessageMaxWidthPct}.UserMessageMaxWidthPctOrDefault()
	cfg.UI.AssistantMessageStyle = taijicfg.NormalizeUserMessageStyle(p.AssistantMessageStyle)
	cfg.UI.AssistantMessageAlign = taijicfg.NormalizeMessageAlign(p.AssistantMessageAlign)
	cfg.UI.AssistantMessageMaxWidthPct =
		taijicfg.UIConfig{AssistantMessageMaxWidthPct: p.AssistantMessageMaxWidthPct}.AssistantMessageMaxWidthPctOrDefault()
	if p.AutoCompactContextPct < 0 {
		cfg.UI.AutoCompactContextPct = 0
	} else if p.AutoCompactContextPct > 100 {
		cfg.UI.AutoCompactContextPct = 100
	} else {
		cfg.UI.AutoCompactContextPct = p.AutoCompactContextPct
	}
}