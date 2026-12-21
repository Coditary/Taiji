#include "settings_look_preview.hpp"

#include "activity_diff_layout.hpp"
#include "activity_log.hpp"
#include "activity_trace.hpp"
#include "assistant_markdown.hpp"
#include "chat_message.hpp"
#include "message_composer.hpp"
#include "turn_metrics_note.hpp"
#include "ui_chat_spacing.hpp"
#include "ui_theme.hpp"

#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/render/paint_context.hpp>
#include <tuinator/render/text.hpp>

#include <algorithm>
#include <string>
#include <vector>

namespace settings_look {
namespace {

ActivityTraceMode parse_trace_mode(const std::string& raw) {
    if (raw == "inline") {
        return ActivityTraceMode::Inline;
    }
    if (raw == "clustered") {
        return ActivityTraceMode::Clustered;
    }
    if (raw == "ignore") {
        return ActivityTraceMode::Ignore;
    }
    return ActivityTraceMode::Subtree;
}

FileDiffLayout parse_diff_layout(const std::string& raw) {
    if (raw == "side_by_side") {
        return FileDiffLayout::SideBySide;
    }
    return FileDiffLayout::Stacked;
}

std::string style_enum_to_string(UiUserMessageStyle s) {
    switch (s) {
        case UiUserMessageStyle::Block:
            return "block";
        case UiUserMessageStyle::Plain:
            return "plain";
        case UiUserMessageStyle::Header:
            return "header";
        case UiUserMessageStyle::Terminal:
            return "terminal";
        case UiUserMessageStyle::Log:
            return "log";
        case UiUserMessageStyle::Card:
            return "card";
        case UiUserMessageStyle::Section:
            return "section";
        case UiUserMessageStyle::Cornered:
            return "cornered";
        case UiUserMessageStyle::Messenger:
        default:
            return "messenger";
    }
}

std::string align_enum_to_string(UiMessageAlign a) {
    switch (a) {
        case UiMessageAlign::Left:
            return "left";
        case UiMessageAlign::Right:
            return "right";
        case UiMessageAlign::Center:
            return "center";
        case UiMessageAlign::Auto:
        default:
            return "auto";
    }
}

/// Temporarily applies Draft appearance globals while painting the mock preview,
/// restoring the exact previous values on scope exit.
struct ScopedLookGlobals {
    std::string prev_corners;
    bool prev_user_fill = true;
    bool prev_asst_fill = true;
    UiChatRolePrefs prev_user;
    UiChatRolePrefs prev_asst;
    int prev_activity_gap = 1;
    int prev_message_gap = 1;
    bool prev_pipeline_title = true;
    bool prev_show_params = true;
    bool prev_show_result = true;
    std::string prev_args_fmt;
    int prev_panel_width = 0;
    std::string prev_result_fmt;
    FileDiffLayout prev_diff_layout = FileDiffLayout::Stacked;
    bool prev_narrative = false;

    ScopedLookGlobals(const SettingsModal::Draft& draft, int preview_inner_w, bool apply_presentation_override) {
        prev_panel_width = ui_chat_stream_panel_width();
        prev_corners = ui_corners_rounded() ? "rounded" : (ui_corners_flat() ? "flat" : "square");
        prev_user_fill = ui_user_message_fill_background();
        prev_asst_fill = ui_assistant_message_fill_background();
        prev_user = ui_user_chat_prefs();
        prev_asst = ui_assistant_chat_prefs();
        prev_activity_gap = ui_activity_spacing_lines();
        prev_message_gap = ui_message_spacing_lines();
        prev_pipeline_title = ui_activity_show_pipeline_title();
        prev_show_params = ui_tool_expand_show_parameters();
        prev_show_result = ui_tool_expand_show_result();
        prev_args_fmt = ui_tool_expand_args_format();
        prev_result_fmt = ui_tool_expand_result_format();
        prev_diff_layout = ui_file_diff_layout();
        prev_narrative = ui_narrative_presentation();

        ui_set_chat_stream_panel_width(preview_inner_w);
        ui_apply_corners_pref(draft.ui_corners);
        ui_apply_message_fill_background(draft.user_message_fill_background, draft.assistant_message_fill_background);
        ui_apply_chat_message_prefs(draft.user_message_style, draft.user_message_align, draft.user_message_max_width_pct,
                                    draft.assistant_message_style, draft.assistant_message_align,
                                    draft.assistant_message_max_width_pct);
        if (apply_presentation_override) {
            ui_apply_presentation_mode(draft.presentation);
        }
        ui_set_chat_spacing_lines(draft.activity_spacing_lines, draft.message_spacing_lines);
        ui_set_activity_show_pipeline_title(draft.activity_show_pipeline_title);
        ui_set_tool_expand_display(draft.tool_expand_show_parameters, draft.tool_expand_show_result,
                                   draft.tool_expand_args_format, draft.tool_expand_result_format);
        ui_set_file_diff_layout(parse_diff_layout(draft.file_diff_layout));
    }

    ~ScopedLookGlobals() {
        ui_set_chat_stream_panel_width(prev_panel_width);
        ui_apply_corners_pref(prev_corners);
        ui_apply_message_fill_background(prev_user_fill, prev_asst_fill);
        ui_apply_presentation_mode(prev_narrative ? "story" : "markdown");
        ui_apply_chat_message_prefs(style_enum_to_string(prev_user.style), align_enum_to_string(prev_user.align),
                                    prev_user.max_width_pct, style_enum_to_string(prev_asst.style),
                                    align_enum_to_string(prev_asst.align), prev_asst.max_width_pct);
        ui_set_chat_spacing_lines(prev_activity_gap, prev_message_gap);
        ui_set_activity_show_pipeline_title(prev_pipeline_title);
        ui_set_tool_expand_display(prev_show_params, prev_show_result, prev_args_fmt, prev_result_fmt);
        ui_set_file_diff_layout(prev_diff_layout);
    }
};

std::string mock_metrics_line(const SettingsModal::Draft& draft) {
    if (draft.turn_metrics_preset == "off") {
        return "";
    }
    if (draft.turn_metrics_preset == "compact") {
        return "12s · 18 tok · 42.5 tok/s";
    }
    if (draft.turn_metrics_preset == "agent_model_time") {
        return "Taiji · gemma4_27b-128k · 12s total";
    }
    return "12s total · 2.1s loading · 0.4s generating · 18 tok · 42.5 tok/s";
}

constexpr const char* kMockUserText =
    "Fix the auth token check in the session middleware so expired bearer tokens are rejected with a clear error before reaching any route.";
constexpr const char* kMockAssistantText =
    "Updated **token validation** in `verify_session()` so incoming bearer tokens are checked for expiration and rejected early with a clear response:\n"
    "- Rejects missing or expired bearer tokens before route handlers run\n"
    "```rust\n"
    "if !tok.valid() { return Err(AuthError::Expired); }\n"
    "```";
constexpr const char* kMockReadArgs = R"({"path":"src/auth.rs","lines":"1-24"})";
constexpr const char* kMockReadResult = R"({"file":"src/auth.rs","lines":24,"ok":true})";
constexpr const char* kMockEditArgs = R"({"path":"src/auth.rs"})";
constexpr const char* kMockEditDiff =
    "--- a/src/auth.rs\n"
    "+++ b/src/auth.rs\n"
    "@@ -10,8 +10,8 @@\n"
    " pub fn check_auth(tok: &Token) -> Result {\n"
    "     let now = SystemTime::now();\n"
    "-    if !tok { return err }\n"
    "-    return ok(tok)\n"
    "+    if !tok.valid() { return err }\n"
    "+    return ok(tok.claims())\n"
    "     // save verified session\n"
    "     Ok(claims)\n"
    " }\n";

void draw_gutter_marker(tuinator::Canvas& canvas, int x, int y_start, int y_end, tuinator::Rgb fg,
                        tuinator::Rgb bg) {
    tuinator::Style bar;
    bar.foreground_rgb = fg;
    bar.background_rgb = bg;
    for (int y = y_start; y < y_end; ++y) {
        canvas.draw_text({x, y}, "▎", bar);
    }
}

void draw_zone_in_virtual(tuinator::Canvas&, tuinator::PaintContext& vctx, int inner_x, int inner_w, int& y,
                          PreviewZone zone, std::vector<PreviewZoneRect>& rects, tuinator::Widget& widget,
                          int extra_h = 0) {
    widget.layout({0, 0, inner_w, 1});
    const int h = std::max(1, widget.preferred_size().height) + extra_h;
    widget.layout({0, 0, inner_w, h});
    const int start = y;
    vctx.with_clip({inner_x, y, inner_w, h}, [&](tuinator::PaintContext& wctx) { widget.paint(wctx); });
    y += h;
    rects.push_back({start, y, zone});
}

} // namespace

const char* preview_zone_id(PreviewZone zone) {
    switch (zone) {
        case PreviewZone::UserMessage:
            return "chat.user_message";
        case PreviewZone::ToolActivity:
            return "chat.tool_activity";
        case PreviewZone::FileDiff:
            return "chat.file_diff";
        case PreviewZone::AssistantMessage:
            return "chat.assistant_message";
        case PreviewZone::TurnMetrics:
            return "chat.turn_metrics";
        case PreviewZone::TurnActions:
            return "chat.turn_actions";
        case PreviewZone::Prompt:
            return "chat.prompt";
        case PreviewZone::GlobalChrome:
        default:
            return "global.chrome";
    }
}

const char* preview_zone_label(PreviewZone zone) {
    switch (zone) {
        case PreviewZone::UserMessage:
            return "Your messages";
        case PreviewZone::ToolActivity:
            return "Tool activity";
        case PreviewZone::FileDiff:
            return "File diff";
        case PreviewZone::AssistantMessage:
            return "Assistant messages";
        case PreviewZone::TurnMetrics:
            return "Turn metrics";
        case PreviewZone::TurnActions:
            return "Turn actions";
        case PreviewZone::Prompt:
            return "Prompt composer";
        case PreviewZone::GlobalChrome:
        default:
            return "Theme";
    }
}

const std::vector<PreviewZone>& navigable_preview_zones() {
    static const std::vector<PreviewZone> zones = {
        PreviewZone::UserMessage,      PreviewZone::ToolActivity, PreviewZone::FileDiff,
        PreviewZone::AssistantMessage, PreviewZone::TurnMetrics,  PreviewZone::TurnActions,
        PreviewZone::Prompt,
    };
    return zones;
}

PreviewZone preview_zone_for_setting(const std::string& enum_key) {
    if (enum_key == "user_message_style" || enum_key == "user_message_align" ||
        enum_key == "user_message_max_width_pct" || enum_key == "user_message_fill_background" ||
        enum_key == "sticky_user_message") {
        return PreviewZone::UserMessage;
    }
    if (enum_key == "tool_call_density" || enum_key == "activity_spacing_lines" ||
        enum_key == "activity_show_pipeline_title" || enum_key == "tool_expand_sections" ||
        enum_key == "tool_expand_args_format" || enum_key == "tool_expand_result_format") {
        return PreviewZone::ToolActivity;
    }
    if (enum_key == "file_diff_layout") {
        return PreviewZone::FileDiff;
    }
    if (enum_key == "turn_metrics_preset") {
        return PreviewZone::TurnMetrics;
    }
    if (enum_key == "turn_metrics_show_actions") {
        return PreviewZone::TurnActions;
    }
    if (enum_key == "presentation" || enum_key == "assistant_message_style" || enum_key == "assistant_message_align" ||
        enum_key == "assistant_message_max_width_pct" || enum_key == "assistant_message_fill_background" ||
        enum_key == "message_spacing_lines" || enum_key == "message_timestamps" ||
        enum_key == "message_time_clock" || enum_key == "code_block_wrap" || enum_key == "chat_width") {
        return PreviewZone::AssistantMessage;
    }
    return PreviewZone::GlobalChrome;
}

std::vector<std::string> preview_zone_setting_keys(PreviewZone zone) {
    switch (zone) {
        case PreviewZone::ToolActivity:
            return {"tool_call_density",    "activity_spacing_lines",  "activity_show_pipeline_title",
                    "tool_expand_sections", "tool_expand_args_format", "tool_expand_result_format"};
        case PreviewZone::FileDiff:
            return {"file_diff_layout"};
        case PreviewZone::UserMessage:
            return {"user_message_style", "user_message_align", "user_message_max_width_pct",
                    "user_message_fill_background"};
        case PreviewZone::AssistantMessage:
            return {"presentation",
                    "assistant_message_style",
                    "assistant_message_align",
                    "assistant_message_max_width_pct",
                    "assistant_message_fill_background",
                    "message_spacing_lines",
                    "message_timestamps",
                    "message_time_clock",
                    "code_block_wrap",
                    "chat_width"};
        case PreviewZone::TurnMetrics:
            return {"turn_metrics_preset"};
        case PreviewZone::TurnActions:
            return {"turn_metrics_show_actions"};
        case PreviewZone::Prompt:
        case PreviewZone::GlobalChrome:
        default:
            return {"ui_theme", "ui_corners"};
    }
}

bool setting_auto_expands_tools(const std::string& enum_key) {
    return enum_key == "file_diff_layout" || enum_key == "tool_expand_sections" ||
           enum_key == "tool_expand_args_format" || enum_key == "tool_expand_result_format";
}

PreviewZone hit_test_zone(const std::vector<PreviewZoneRect>& zone_rects, int scroll_y, int local_y) {
    const int content_y = local_y + std::max(0, scroll_y);
    for (const auto& r : zone_rects) {
        if (content_y >= r.y_start && content_y < r.y_end) {
            return r.zone;
        }
    }
    return PreviewZone::GlobalChrome;
}

RenderResult paint_preview(tuinator::Canvas& canvas, int origin_x, int origin_y,
                           const SettingsModal::Draft& draft, const RenderOptions& opts) {
    RenderResult result;
    if (opts.width < 12 || opts.height < 4) {
        return result;
    }

    const int inner_x = 2; // col 0 = gutter (▎), col 1 = padding
    const int inner_w = std::max(8, opts.width - 3);
    ScopedLookGlobals guard(draft, inner_w, opts.presentation_focused);
    const tuinator::Theme& theme = ui_app_theme();
    const int virtual_h = std::max(opts.height + 24, 60);

    tuinator::MemoryTerminalBackend vbackend({opts.width, virtual_h});
    vbackend.init();
    vbackend.begin_frame();
    tuinator::Canvas vcanvas(vbackend);
    vcanvas.set_glyphs(theme.glyphs);
    tuinator::Style bg_fill;
    bg_fill.background_rgb = opts.panel_bg;
    bg_fill.foreground_rgb = ui_text();
    vcanvas.fill_rect({0, 0, opts.width, virtual_h}, ' ', bg_fill);
    tuinator::PaintContext vctx{vcanvas, theme};

    const bool show_all = !opts.single_zone_only;
    const PreviewZone oz = opts.only_zone;
    const bool show_user = show_all || oz == PreviewZone::UserMessage || opts.presentation_focused;
    const bool show_tools = show_all || oz == PreviewZone::ToolActivity || oz == PreviewZone::FileDiff;
    const bool show_assistant = show_all || oz == PreviewZone::AssistantMessage || opts.presentation_focused;
    const bool show_metrics = show_all || oz == PreviewZone::TurnMetrics || oz == PreviewZone::TurnActions;
    const bool show_prompt = show_all || oz == PreviewZone::Prompt || oz == PreviewZone::GlobalChrome;

    int y = 0;

    // 1. User message (real ChatMessage widget)
    if (show_user) {
        tuinator::Style user_style;
        user_style.foreground_rgb = ui_text();
        user_style.background_rgb = opts.panel_bg;
        ChatMessage user_msg(kMockUserText, user_style, ChatMessage::Align::Right, ChatMessage::Variant::UserPrompt);
        user_msg.set_wrap_width(inner_w);
        if (draft.message_timestamps) {
            user_msg.set_time_label(draft.message_time_clock == "12h" ? "12:04 PM" : "12:04");
        }
        draw_zone_in_virtual(vcanvas, vctx, inner_x, inner_w, y, PreviewZone::UserMessage, result.zone_rects,
                             user_msg);
        if (show_all || opts.presentation_focused) {
            y += std::max(0, std::min(2, draft.message_spacing_lines));
        }
    }

    // 2. Tool activity & File diff (real ActivityLog widget)
    if (show_tools) {
        tuinator::Style active_style;
        active_style.foreground_rgb = ui_accent();
        active_style.background_rgb = opts.panel_bg;
        tuinator::Style muted_style;
        muted_style.foreground_rgb = opts.text_muted;
        muted_style.background_rgb = opts.panel_bg;
        ActivityLog activity(active_style, muted_style);
        activity.set_wrap_width(inner_w);
        activity.set_pipeline_title("◈ Taiji (qwen3.8_27b)");
        activity.set_file_diff_layout(parse_diff_layout(draft.file_diff_layout));
        activity.set_layout_row_gap(std::max(0, std::min(2, draft.activity_spacing_lines)));
        ActivityTraceMode effective_trace = parse_trace_mode(draft.tool_call_density);
        if (opts.force_expand_tools) {
            effective_trace = ActivityTraceMode::Subtree;
        }
        activity.set_trace_mode(effective_trace);
        if (show_all || oz != PreviewZone::FileDiff) {
            activity.start_tool("read_file", kMockReadArgs, false, false, "", "");
            activity.finish_tool("read_file", kMockReadResult, "", 180);
        }
        if (show_all || !(opts.force_expand_tools && oz == PreviewZone::ToolActivity)) {
            activity.start_tool("edit_file", kMockEditArgs, false, false, "", "");
            activity.finish_tool("edit_file", "Updated src/auth.rs (+2 -2)", kMockEditDiff, 420);
        }
        if (opts.force_expand_tools) {
            activity.expand_all_tools();
            const int tool_start = y;
            activity.layout({0, 0, inner_w, 1});
            const int tool_h = std::max(1, activity.preferred_size().height);
            activity.layout({0, 0, inner_w, tool_h});
            vctx.with_clip({inner_x, y, inner_w, tool_h}, [&](tuinator::PaintContext& wctx) { activity.paint(wctx); });
            y += tool_h;
            result.zone_rects.push_back({tool_start, y, PreviewZone::ToolActivity});
            if (tool_h >= 2) {
                result.zone_rects.push_back({y - 2, y, PreviewZone::FileDiff});
            }
        } else if (effective_trace != ActivityTraceMode::Ignore) {
            const int tool_start = y;
            draw_zone_in_virtual(vcanvas, vctx, inner_x, inner_w, y, PreviewZone::ToolActivity, result.zone_rects,
                                 activity);
            if (y - tool_start >= 2) {
                result.zone_rects.push_back({y - 2, y, PreviewZone::FileDiff});
            }
        } else {
            tuinator::Style hidden;
            hidden.foreground_rgb = opts.text_muted;
            hidden.background_rgb = opts.panel_bg;
            vcanvas.draw_text({inner_x, y}, "(Tool activity hidden)", hidden);
            result.zone_rects.push_back({y, y + 1, PreviewZone::ToolActivity});
            y += 1;
        }
        if (show_all) {
            y += std::max(0, std::min(1, draft.message_spacing_lines));
        }
    }

    // 3. Assistant reply (real AssistantMarkdown widget)
    if (show_assistant) {
        tuinator::MarkdownViewOptions assistant_options;
        assistant_options.styles = ui_chat_markdown_styles(theme);
        AssistantMarkdown asst_msg(assistant_options);
        asst_msg.set_wrap_width(inner_w);
        asst_msg.set_author_label("Taiji");
        asst_msg.set_markdown(kMockAssistantText);
        draw_zone_in_virtual(vcanvas, vctx, inner_x, inner_w, y, PreviewZone::AssistantMessage, result.zone_rects,
                             asst_msg);
    }

    // 4. Turn metrics & Turn actions (real TurnMetricsNote widget)
    if (show_metrics) {
        const std::string metrics_line = mock_metrics_line(draft);
        const bool show_actions = draft.turn_metrics_show_actions;
        if (metrics_line.empty() && opts.turn_metrics_focused) {
            tuinator::Style hidden;
            hidden.foreground_rgb = opts.text_muted;
            hidden.background_rgb = opts.panel_bg;
            vcanvas.draw_text({inner_x, y}, "(Turn metrics hidden)", hidden);
            result.zone_rects.push_back({y, y + 1, PreviewZone::TurnMetrics});
            y += 1;
        } else if (!metrics_line.empty() || show_actions) {
            TurnMetricsNote metrics_note(theme, nullptr);
            metrics_note.set_wrap_width(inner_w);
            metrics_note.set_content(metrics_line, show_actions, 0, 1);
            const int m_start = y;
            metrics_note.layout({0, 0, inner_w, 1});
            const int m_h = std::max(1, metrics_note.preferred_size().height);
            metrics_note.layout({0, 0, inner_w, m_h});
            vctx.with_clip({inner_x, y, inner_w, m_h},
                           [&](tuinator::PaintContext& wctx) { metrics_note.paint(wctx); });
            y += m_h;
            result.zone_rects.push_back({m_start, y, PreviewZone::TurnMetrics});
            if (show_actions && opts.turn_actions_focused) {
                result.zone_rects.push_back({m_start, y, PreviewZone::TurnActions});
            }
        } else if (opts.turn_actions_focused) {
            tuinator::Style hidden;
            hidden.foreground_rgb = opts.text_muted;
            hidden.background_rgb = opts.panel_bg;
            vcanvas.draw_text({inner_x, y}, "(Turn actions hidden)", hidden);
            result.zone_rects.push_back({y, y + 1, PreviewZone::TurnActions});
            y += 1;
        }
    }

    if (show_all) {
        y += 1;
    }

    // 5. Mini prompt composer (real MessageComposer widget, bottom-pinned when showing all or sole widget when focused)
    int composer_h = 0;
    if (show_prompt) {
        tuinator::TextInputOptions input_opts{};
        input_opts.min_width = 16;
        input_opts.chrome = tuinator::TextInputChrome::Framed;
        input_opts.framed_border_style = ui_frame_border_style();
        input_opts.framed_show_border = ui_corners_framed();
        input_opts.placeholder = "Write a message…";
        input_opts.max_content_lines = 1;
        input_opts.soft_wrap = true;
        input_opts.content_pad_left = 1;
        input_opts.content_pad_right = 6;
        input_opts.prompt = "› ";
        tuinator::Style input_style = ui_composer_input_style();
        input_style.foreground_rgb = ui_text();
        tuinator::Style input_focus = input_style;
        MessageComposer composer(input_opts, input_style, input_focus, theme);
        composer.sync_field_styles(input_style, input_focus);
        composer.set_host_context([&]() {
            MessageComposerHostContext h{};
            h.model = draft.model.empty() ? "qwen3.8_27b" : draft.model;
            h.provider = draft.provider.empty() ? "llama" : draft.provider;
            return h;
        });
        composer_h = std::max(4, std::min(5, composer.preferred_size().height));
        const int feed_h = show_all ? std::max(1, opts.height - composer_h) : 0;
        result.total_height = show_all ? y : composer_h;

        vbackend.end_frame();

        if (show_all && feed_h > 0) {
            if (opts.has_focused_zone) {
                for (const auto& r : result.zone_rects) {
                    if (r.zone == opts.focused_zone) {
                        result.focused_y_start = r.y_start;
                        result.focused_y_end = r.y_end;
                        result.has_focused_rect = true;
                    }
                }
            }
            if (result.has_focused_rect && opts.focused_zone != PreviewZone::Prompt) {
                draw_gutter_marker(vcanvas, 0, result.focused_y_start, result.focused_y_end, opts.accent,
                                   opts.panel_bg);
            }
            const int max_scroll = std::max(0, result.total_height - feed_h);
            int scroll_y = std::clamp(opts.scroll_y, 0, max_scroll);
            const auto& vcells = vbackend.cells();
            for (int sy = 0; sy < feed_h; ++sy) {
                const int vy = scroll_y + sy;
                if (vy < 0 || vy >= static_cast<int>(vcells.size())) {
                    break;
                }
                const auto& vrow = vcells[static_cast<std::size_t>(vy)];
                for (int sx = 0; sx < opts.width && sx < static_cast<int>(vrow.size()); ++sx) {
                    const tuinator::MemoryTerminalBackend::Cell& cell = vrow[static_cast<std::size_t>(sx)];
                    if (cell.width == 0) {
                        continue;
                    }
                    canvas.draw_text({origin_x + sx, origin_y + sy}, cell.glyph.empty() ? " " : cell.glyph, cell.style);
                }
            }
        }

        const int composer_y = show_all ? (origin_y + feed_h) : (origin_y + std::max(0, (opts.height - composer_h) / 2));
        composer.layout({0, 0, inner_w, composer_h});
        tuinator::PaintContext pctx{canvas, theme};
        pctx.with_clip({origin_x + inner_x, composer_y, inner_w, composer_h},
                       [&](tuinator::PaintContext& cctx) { composer.paint(cctx); });
        const int prompt_y_start = composer_y - origin_y;
        const int prompt_y_end = prompt_y_start + composer_h;
        result.zone_rects.push_back({prompt_y_start, prompt_y_end, PreviewZone::Prompt});
        if (opts.has_focused_zone) {
            draw_gutter_marker(canvas, origin_x, composer_y, composer_y + composer_h, opts.accent, opts.panel_bg);
            result.focused_y_start = prompt_y_start;
            result.focused_y_end = prompt_y_end;
            result.has_focused_rect = true;
        }
        return result;
    }

    const int feed_h = opts.height;
    result.total_height = y;

    if (opts.has_focused_zone) {
        for (const auto& r : result.zone_rects) {
            if (r.zone == opts.focused_zone) {
                result.focused_y_start = r.y_start;
                result.focused_y_end = r.y_end;
                result.has_focused_rect = true;
            }
        }
    }
    if (result.has_focused_rect) {
        draw_gutter_marker(vcanvas, 0, result.focused_y_start, result.focused_y_end, opts.accent, opts.panel_bg);
    }

    vbackend.end_frame();

    const int pad_top = (!show_all && result.total_height < feed_h) ? ((feed_h - result.total_height) / 2) : 0;
    const int max_scroll = std::max(0, result.total_height - feed_h);
    int scroll_y = std::clamp(opts.scroll_y, 0, max_scroll);
    if (result.has_focused_rect) {
        if (result.focused_y_start < scroll_y) {
            scroll_y = result.focused_y_start;
        } else if (result.focused_y_end > scroll_y + feed_h) {
            scroll_y = result.focused_y_end - feed_h;
        }
        scroll_y = std::clamp(scroll_y, 0, max_scroll);
    }
    const auto& vcells = vbackend.cells();
    for (int sy = 0; sy < feed_h - pad_top; ++sy) {
        const int vy = scroll_y + sy;
        if (vy < 0 || vy >= static_cast<int>(vcells.size())) {
            break;
        }
        const auto& vrow = vcells[static_cast<std::size_t>(vy)];
        for (int sx = 0; sx < opts.width && sx < static_cast<int>(vrow.size()); ++sx) {
            const tuinator::MemoryTerminalBackend::Cell& cell = vrow[static_cast<std::size_t>(sx)];
            if (cell.width == 0) {
                continue;
            }
            canvas.draw_text({origin_x + sx, origin_y + pad_top + sy}, cell.glyph.empty() ? " " : cell.glyph,
                             cell.style);
        }
    }

    return result;
}

} // namespace settings_look
