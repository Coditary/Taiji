#include "chat_input.hpp"

#include "ui_anim.hpp"
#include "ui_chat_column.hpp"
#include "ui_theme.hpp"

#include <tuinator/render/glyphs.hpp>
#include <tuinator/render/text.hpp>

#include <optional>

#include <algorithm>
#include <cmath>
#include <cstdio>

ChatTextInput::ChatTextInput(tuinator::TextInputOptions options, tuinator::Style style, tuinator::Style focused_style)
    : tuinator::TextInput(options, style, focused_style), options_(std::move(options)) {}

void ChatTextInput::set_value(std::string value) {
    const int prev_h = preferred_size().height;
    tuinator::TextInput::set_value(std::move(value));
    if (preferred_size().height != prev_h) {
        mark_layout_dirty();
    }
}

void ChatTextInput::sync_field_styles(tuinator::Style normal, tuinator::Style focused) {
    set_field_styles(std::move(normal), std::move(focused));
}

void ChatTextInput::apply_stylesheet(const tuinator::StyleResolver& styles) {
    const std::string live_placeholder = placeholder();
    tuinator::TextInput::apply_stylesheet(styles);
    // Theme stylesheets rebuild TextInputOptions from a partial field list. Omitted
    // fields fall back to bracket chrome and drop the framed prompt (model border,
    // padding, multiline), so the model label is painted on the placeholder row.
    tuinator::TextInputOptions restored = options_;
    if (!live_placeholder.empty()) {
        restored.placeholder = live_placeholder;
    }
    options_.placeholder = restored.placeholder;
    set_options(restored);
}

void ChatTextInput::sync_frame_border_style() {
    const tuinator::BorderStyle style = ui_frame_border_style();
    const bool show_border = ui_corners_framed();
    if (options_.framed_border_style == style && options_.framed_show_border == show_border &&
        !options_.framed_border_glyphs.has_value()) {
        return;
    }
    options_.framed_border_style = style;
    options_.framed_show_border = show_border;
    options_.framed_border_glyphs.reset();
    set_options(options_);
    mark_dirty();
}

void ChatTextInput::set_thinking_mode(std::string mode) {
    if (thinking_label_ == mode) {
        return;
    }
    thinking_label_ = std::move(mode);
    mark_layout_dirty();
    mark_dirty();
}

void ChatTextInput::set_model_info(std::string model, std::string provider) {
    if (model_label_ == model && provider_label_ == provider) {
        return;
    }
    model_label_ = std::move(model);
    provider_label_ = std::move(provider);

    // Model chrome is painted in paint_border_label(); avoid Tuinator's embedded border_label
    // (double paint + truncated label bleeding into the placeholder row on narrow widths).
    options_.border_label.clear();
    set_options(options_);
    mark_layout_dirty();
    mark_dirty();
}

tuinator::Size ChatTextInput::preferred_size() const {
    tuinator::Size size = TextInput::preferred_size();
    size.height += std::max(0, bottom_toolbar_rows_);
    if (!show_border_label_ || model_label_.empty() || options_.chrome != tuinator::TextInputChrome::Framed) {
        return size;
    }
    std::string border = std::string(kNfModel) + " " + model_label_;
    if (!thinking_label_.empty()) {
        border += "  ";
        border += thinking_label_;
    }
    if (!provider_label_.empty()) {
        border += "  ";
        border += provider_label_;
    }
    const int label_w = tuinator::text_display_width(border) + 6;
    size.width = std::max(size.width, label_w);
    return size;
}

void ChatTextInput::set_quick_key_handler(QuickKeyHandler handler) {
    quick_key_handler_ = std::move(handler);
}

void ChatTextInput::set_paste_intercept(PasteInterceptHandler handler) {
    paste_intercept_ = std::move(handler);
}

void ChatTextInput::insert_pasted_text(const std::string& text) {
    PasteInterceptHandler saved = std::move(paste_intercept_);
    paste_intercept_ = {};
    handle_event(tuinator::ClipboardPaste{text});
    paste_intercept_ = std::move(saved);
}

void ChatTextInput::set_composer_intercept_key(QuickKeyHandler handler) {
    composer_intercept_key_ = std::move(handler);
}

void ChatTextInput::set_chrome_busy(bool busy) {
    if (chrome_busy_ == busy) {
        return;
    }
    chrome_busy_ = busy;
    mark_dirty();
}

void ChatTextInput::set_recording_state(bool recording, bool speaking) {
    const bool eff_speaking = recording && speaking;
    if (recording_ == recording && speaking_ == eff_speaking) {
        return;
    }
    const bool was_recording = recording_;
    recording_ = recording;
    speaking_ = eff_speaking;
    if (!recording_) {
        recording_elapsed_seconds_ = 0;
        recording_levels_.fill(0.0f);
    }
    if (was_recording != recording_) {
        mark_layout_dirty();
    }
    mark_dirty();
}

void ChatTextInput::set_recording_visual_mode(bool visual) {
    if (recording_visual_ == visual) {
        return;
    }
    recording_visual_ = visual;
    mark_dirty();
}

void ChatTextInput::set_recording_elapsed_seconds(int seconds) {
    const int clamped = std::max(0, seconds);
    if (recording_elapsed_seconds_ == clamped) {
        return;
    }
    recording_elapsed_seconds_ = clamped;
    if (recording_) {
        mark_dirty();
    }
}

void ChatTextInput::push_recording_level(float level) {
    const float clamped = std::clamp(level, 0.0f, 1.0f);
    for (std::size_t i = 0; i + 1 < recording_levels_.size(); ++i) {
        recording_levels_[i] = recording_levels_[i + 1];
    }
    recording_levels_.back() = clamped;
    if (recording_ || call_active_) {
        mark_dirty();
    }
}

void ChatTextInput::set_call_state(bool active, CallState state, bool muted) {
    if (call_active_ == active && call_state_ == state && call_muted_ == muted) {
        return;
    }
    const bool was_active = call_active_;
    call_active_ = active;
    call_state_ = active ? state : CallState::Idle;
    call_muted_ = active && muted;
    if (!call_active_) {
        call_elapsed_seconds_ = 0;
        call_caption_.clear();
        recording_levels_.fill(0.0f);
    }
    if (was_active != call_active_) {
        mark_layout_dirty();
    }
    mark_dirty();
}

void ChatTextInput::set_call_elapsed_seconds(int seconds) {
    const int clamped = std::max(0, seconds);
    if (call_elapsed_seconds_ == clamped) {
        return;
    }
    call_elapsed_seconds_ = clamped;
    if (call_active_) {
        mark_dirty();
    }
}

void ChatTextInput::set_call_caption(std::string caption) {
    if (call_caption_ == caption) {
        return;
    }
    call_caption_ = std::move(caption);
    if (call_active_) {
        mark_dirty();
    }
}

tuinator::Rgb ChatTextInput::call_border_color() const {
    if (call_muted_) {
        return ui_secondary_text();
    }
    switch (call_state_) {
    case CallState::Listening:
        return ui_status_ok();
    case CallState::Transcribing:
    case CallState::Thinking:
        return ui_status_warn();
    case CallState::Speaking:
        return ui_accent();
    case CallState::Idle:
    default:
        return ui_border_chrome();
    }
}

void ChatTextInput::set_show_border_label(bool show) {
    if (show_border_label_ == show) {
        return;
    }
    show_border_label_ = show;
    mark_layout_dirty();
    mark_dirty();
}

void ChatTextInput::set_top_border_junctions(int left_col, int right_col) {
    if (top_junction_left_ == left_col && top_junction_right_ == right_col) {
        return;
    }
    top_junction_left_ = left_col;
    top_junction_right_ = right_col;
    mark_dirty();
}

void ChatTextInput::set_bottom_toolbar_rows(int rows) {
    const int clamped = std::max(0, rows);
    if (bottom_toolbar_rows_ == clamped) {
        return;
    }
    bottom_toolbar_rows_ = clamped;
    mark_layout_dirty();
    mark_dirty();
}

void ChatTextInput::set_suppress_frame_chrome(bool suppress) {
    if (suppress_frame_chrome_ == suppress) {
        return;
    }
    suppress_frame_chrome_ = suppress;
    mark_dirty();
}

void ChatTextInput::tick_chrome(int dt_ms) {
    chrome_anim_ms_ = (chrome_anim_ms_ + dt_ms) % 600000;
    if (chrome_busy_ || call_active_) {
        mark_dirty();
    }

    if (!is_focused()) {
        caret_visible_ = true;
        caret_blink_ms_ = 0;
        caret_solid_ms_ = 0;
        return;
    }

    if (caret_solid_ms_ > 0) {
        caret_solid_ms_ = std::max(0, caret_solid_ms_ - dt_ms);
        caret_visible_ = true;
        return;
    }

    caret_blink_ms_ += dt_ms;
    if (caret_blink_ms_ >= 530) {
        caret_blink_ms_ = 0;
        caret_visible_ = !caret_visible_;
        mark_dirty();
    }
}

void ChatTextInput::note_caret_activity() {
    caret_solid_ms_ = 450;
    caret_visible_ = true;
    caret_blink_ms_ = 0;
}

void ChatTextInput::layout(tuinator::Rect bounds) {
    tuinator::TextInput::layout(bounds);
}

bool ChatTextInput::handle_event(const tuinator::Event& event) {
    if (composer_intercept_key_) {
        if (const auto* key = std::get_if<tuinator::KeyPress>(&event)) {
            if (composer_intercept_key_(*key)) {
                note_caret_activity();
                return true;
            }
        }
    }
    if (quick_key_handler_) {
        if (const auto* key = std::get_if<tuinator::KeyPress>(&event)) {
            if (quick_key_handler_(*key)) {
                return true;
            }
        }
    }
    if (paste_intercept_) {
        if (const auto* paste = std::get_if<tuinator::ClipboardPaste>(&event)) {
            if (paste_intercept_(paste->text)) {
                note_caret_activity();
                return true;
            }
        }
    }
    const bool handled = tuinator::TextInput::handle_event(event);
    if (handled && is_focused()) {
        note_caret_activity();
    }
    return handled;
}

void ChatTextInput::paint_border_label(tuinator::PaintContext& ctx) const {
    if (!show_border_label_ || model_label_.empty() || options_.chrome != tuinator::TextInputChrome::Framed ||
        bounds_.width <= 4) {
        return;
    }

    tuinator::Style border_style;
    border_style.background_rgb = ui_input_chrome_fill();
    border_style.foreground_rgb = ui_border_chrome();

    int label_start = 2;
    int erase_reserve = 0;
    if (ui_corners_framed()) {
        const tuinator::BorderGlyphs glyphs = ui_frame_border_glyphs();
        const std::string prefix = glyphs.horizontal + " ";
        const int prefix_width = tuinator::text_display_width(prefix);
        const std::string suffix = " " + glyphs.horizontal;
        const int suffix_width = tuinator::text_display_width(suffix);
        label_start = 1 + prefix_width;
        const int inner_width = bounds_.width - 2;
        erase_reserve = std::max(0, inner_width - prefix_width - suffix_width);
    }

    tuinator::Style model_style = border_style;
    model_style.bold = true;
    model_style.foreground_rgb = ui_text();
    tuinator::Style icon_style = model_style;
    icon_style.foreground_rgb = ui_accent();
    tuinator::Style provider_style = border_style;
    provider_style.bold = false;
    provider_style.foreground_rgb = ui_secondary_text();
    tuinator::Style thinking_style = provider_style;
    thinking_style.foreground_rgb = ui_accent();

    const std::string icon_text = std::string(kNfModel) + " ";
    const std::string model_text = model_label_;
    const std::string thinking_text = thinking_label_;
    const std::string provider_text = provider_label_;
    const std::string rule = ui_corners_framed() ? ui_frame_border_glyphs().horizontal : std::string(1, '-');
    const int rule_w = std::max(1, tuinator::text_display_width(rule));

    const int inner_width = std::max(0, bounds_.width - 2);
    int label_budget = std::max(0, inner_width - (label_start - 1) - 1);
    if (erase_reserve > 0) {
        label_budget = std::min(label_budget, erase_reserve);
    }

    const std::string meta_gap = "  ";
    const int thinking_w =
        thinking_text.empty() ? 0 : tuinator::text_display_width(meta_gap + thinking_text);
    const int provider_w =
        provider_text.empty() ? 0 : tuinator::text_display_width(meta_gap + provider_text);
    int model_budget = std::max(0, label_budget - thinking_w - provider_w);

    if (label_budget > 0) {
        tuinator::Style erase = border_style;
        ctx.canvas.fill_rect({label_start, 0, label_budget, 1}, ' ', erase);
    }

    int x = label_start;
    int remaining = model_budget;
    if (remaining > 0) {
        const std::size_t icon_bytes = tuinator::text_byte_length_for_width(icon_text, remaining);
        const std::string icon_draw = icon_text.substr(0, icon_bytes);
        ctx.canvas.draw_text({x, 0}, icon_draw, icon_style);
        const int icon_w = tuinator::text_display_width(icon_draw);
        x += icon_w;
        remaining -= icon_w;
    }
    if (remaining > 0 && !model_text.empty()) {
        const std::size_t model_bytes = tuinator::text_byte_length_for_width(model_text, remaining);
        const std::string model_draw = model_text.substr(0, model_bytes);
        ctx.canvas.draw_text({x, 0}, model_draw, model_style);
        const int model_w = tuinator::text_display_width(model_draw);
        x += model_w;
        remaining -= model_w;
    }

    auto draw_meta = [&](const std::string& text, int reserved, const tuinator::Style& style) {
        if (text.empty() || reserved <= 0) {
            return;
        }
        const int tail = std::max(0, label_start + label_budget - x);
        if (tail < reserved) {
            return;
        }
        ctx.canvas.draw_text({x, 0}, meta_gap, style);
        x += tuinator::text_display_width(meta_gap);
        const int room = std::max(0, label_start + label_budget - x);
        const std::size_t bytes = tuinator::text_byte_length_for_width(text, room);
        const std::string draw = text.substr(0, bytes);
        ctx.canvas.draw_text({x, 0}, draw, style);
        x += tuinator::text_display_width(draw);
    };
    draw_meta(thinking_text, thinking_w, thinking_style);
    draw_meta(provider_text, provider_w, provider_style);
    const int rule_end = label_start + label_budget;
    while (x + rule_w <= rule_end) {
        ctx.canvas.draw_text({x, 0}, rule, border_style);
        x += rule_w;
    }
}

namespace {

tuinator::Style composer_caret_style(const tuinator::Style& field) {
    tuinator::Style style = field;
    style.reverse = false;
    style.bold = false;
    style.dim = false;
    style.foreground_rgb = ui_caret_fg();
    style.background_rgb = ui_caret_bg();
    if (!style.background_rgb.has_value()) {
        style.background_rgb = ui_input_chrome_fill();
    }
    return style;
}

tuinator::Style composer_field_text_style(const tuinator::PaintContext& ctx, const ChatTextInput& input, bool focused) {
    tuinator::Style base;
    base.background_rgb = ui_input_chrome_fill();
    base.foreground_rgb = ui_text();
    return focused ? ctx.styles().focused(input, base) : ctx.styles().text(input, base);
}

} // namespace

void ChatTextInput::paint_caret(tuinator::PaintContext& ctx) const {
    if (!is_focused()) {
        return;
    }

    const std::optional<tuinator::Point> cell = caret_local_cell();
    if (!cell.has_value()) {
        return;
    }

    const tuinator::Point at{cell->x, cell->y};
    const bool focused = true;
    const tuinator::Style field_style = composer_field_text_style(ctx, *this, focused);

    const bool composer_mode = bottom_toolbar_rows_ > 0 && options_.chrome == tuinator::TextInputChrome::Framed;
    const tuinator::Rgb surface_bg = (composer_mode && ui_corners_rounded()) ? ui_main_bg() : ui_input_chrome_fill();

    if (!caret_visible_) {
        if (value().empty()) {
            tuinator::Style fill = field_style;
            fill.background_rgb = surface_bg;
            ctx.canvas.fill_rect({at.x, at.y, 1, 1}, ' ', fill);
            return;
        }

        const std::size_t index = cursor_position();
        if (index < value().size()) {
            const int char_len = static_cast<int>(tuinator::utf8_char_length(value(), index));
            tuinator::Style glyph_style = field_style;
            glyph_style.background_rgb = surface_bg;
            ctx.canvas.draw_text({at.x, at.y}, value().substr(index, static_cast<std::size_t>(char_len)), glyph_style);
        } else {
            tuinator::Style fill = field_style;
            fill.background_rgb = surface_bg;
            ctx.canvas.fill_rect({at.x, at.y, 1, 1}, ' ', fill);
        }
        return;
    }

    if (value().empty()) {
        ctx.canvas.draw_char({at.x, at.y}, ' ', composer_caret_style(field_style));
    }
}

void ChatTextInput::paint_chrome_animation(tuinator::PaintContext& ctx) const {
    if (!chrome_busy_ || !ui_corners_framed() || options_.chrome != tuinator::TextInputChrome::Framed ||
        bounds_.width <= 4 || bounds_.height <= 3) {
        return;
    }
    const tuinator::Rect local{0, 0, bounds_.width, bounds_.height};
    ui_paint_rect_border_wave(ctx, local, chrome_anim_ms_, true, ui_border_chrome(), ui_border_chrome_alt(),
                              ui_main_bg());
}

void paint_composer_frame_chrome(tuinator::PaintContext& ctx, int w, int h, bool focused,
                                 bool recording, bool speaking,
                                 std::optional<tuinator::Rgb> border_override) {
    if (w < 3 || h < 3) {
        return;
    }
    const tuinator::Rgb canvas_bg = ui_main_bg();
    tuinator::Rgb border_fg = ui_border_chrome();
    if (border_override.has_value()) {
        border_fg = *border_override;
    } else if (recording && speaking) {
        border_fg = ui_danger();
    } else if (recording) {
        border_fg = ui_accent();
    }

    if (ui_corners_flat()) {
        tuinator::Style rail;
        rail.background_rgb = ui_input_chrome_fill();
        if (recording && speaking) {
            rail.foreground_rgb = ui_danger();
        } else {
            rail.foreground_rgb = (focused || recording) ? ui_accent() : ui_secondary_text();
        }
        for (int y = 0; y < h; ++y) {
            ctx.canvas.draw_text({0, y}, "▎", rail);
        }
        return;
    }

    tuinator::Style edge;
    edge.background_rgb = canvas_bg;
    edge.foreground_rgb = border_fg;

    if (ui_corners_rounded()) {
        ctx.canvas.draw_text({0, 0}, "╭", edge);
        ctx.canvas.draw_text({w - 1, 0}, "╮", edge);
        ctx.canvas.draw_text({0, h - 1}, "╰", edge);
        ctx.canvas.draw_text({w - 1, h - 1}, "╯", edge);
        for (int x = 1; x < w - 1; ++x) {
            ctx.canvas.draw_text({x, 0}, "─", edge);
            ctx.canvas.draw_text({x, h - 1}, "─", edge);
        }
        for (int y = 1; y < h - 1; ++y) {
            ctx.canvas.draw_text({0, y}, "│", edge);
            ctx.canvas.draw_text({w - 1, y}, "│", edge);
        }
        return;
    }

    // Square mode: outer eighth-block hairlines on canvas bg (zero bleed, chamfered corners).
    tuinator::Style corner;
    corner.background_rgb = canvas_bg;
    ctx.canvas.draw_char({0, 0}, ' ', corner);
    ctx.canvas.draw_char({w - 1, 0}, ' ', corner);
    ctx.canvas.draw_char({0, h - 1}, ' ', corner);
    ctx.canvas.draw_char({w - 1, h - 1}, ' ', corner);
    for (int x = 1; x < w - 1; ++x) {
        ctx.canvas.draw_text({x, 0}, "▁", edge);
        ctx.canvas.draw_text({x, h - 1}, "▔", edge);
    }
    for (int y = 1; y < h - 1; ++y) {
        ctx.canvas.draw_text({0, y}, "▕", edge);
        ctx.canvas.draw_text({w - 1, y}, "▏", edge);
    }
}

void ChatTextInput::paint_recording_border_label(tuinator::PaintContext& ctx) const {
    if (!recording_ || bounds_.width < 16 || bounds_.height < 1) {
        return;
    }
    char time_buf[16];
    const int secs = std::max(0, recording_elapsed_seconds_);
    std::snprintf(time_buf, sizeof(time_buf), "%d:%02d", secs / 60, secs % 60);

    const tuinator::Rgb canvas_bg = ui_main_bg();
    tuinator::Style rec_dot;
    rec_dot.background_rgb = canvas_bg;
    rec_dot.foreground_rgb = ui_danger();
    rec_dot.bold = true;

    tuinator::Style rec_time;
    rec_time.background_rgb = canvas_bg;
    rec_time.foreground_rgb = ui_text();
    rec_time.bold = true;

    tuinator::Style pad_style;
    pad_style.background_rgb = canvas_bg;

    const std::string badge = std::string(" ● REC ") + time_buf + " ";
    const int badge_w = tuinator::text_display_width(badge);
    const int x = 2;
    if (x + badge_w >= bounds_.width - 1) {
        return;
    }
    ctx.canvas.fill_rect({x, 0, badge_w, 1}, ' ', pad_style);
    ctx.canvas.draw_text({x, 0}, " ● REC ", rec_dot);
    const int tx = x + tuinator::text_display_width(" ● REC ");
    ctx.canvas.draw_text({tx, 0}, time_buf, rec_time);
}

void ChatTextInput::paint_recording_waveform(tuinator::PaintContext& ctx) const {
    if (bounds_.width < 6 || bounds_.height < 4) {
        return;
    }
    static constexpr const char* kBarGlyphs[] = {"▁", "▂", "▃", "▄", "▅", "▆", "▇", "█"};
    constexpr std::size_t kBarCount = sizeof(kBarGlyphs) / sizeof(kBarGlyphs[0]);

    const tuinator::Rgb surface_bg = ui_corners_rounded() ? ui_main_bg() : ui_input_chrome_fill();
    tuinator::Style fill;
    fill.background_rgb = surface_bg;
    const int body_h = std::max(1, bounds_.height - 3);
    ctx.canvas.fill_rect({1, 1, bounds_.width - 2, body_h}, ' ', fill);

    const int wave_x = 3;
    const int wave_w = std::max(0, bounds_.width - 6);
    const int wave_y = 1;
    const std::size_t total = recording_levels_.size();
    const int count = std::min(wave_w, static_cast<int>(total));
    const std::size_t start_idx = total - static_cast<std::size_t>(count);

    for (int i = 0; i < count; ++i) {
        const float v = std::clamp(recording_levels_[start_idx + static_cast<std::size_t>(i)], 0.0f, 1.0f);
        const std::size_t idx = static_cast<std::size_t>(std::lround(v * static_cast<float>(kBarCount - 1)));
        tuinator::Style st = fill;
        if (v >= 0.45f) {
            st.foreground_rgb = ui_danger();
        } else if (v >= 0.16f) {
            st.foreground_rgb = ui_accent();
        } else {
            st.foreground_rgb = ui_secondary_text();
        }
        ctx.canvas.draw_text({wave_x + i, wave_y}, kBarGlyphs[std::min(idx, kBarCount - 1)], st);
    }
}

void ChatTextInput::paint_call_border_labels(tuinator::PaintContext& ctx) const {
    if (!call_active_ || bounds_.width < 24 || bounds_.height < 1) {
        return;
    }
    char time_buf[16];
    const int secs = std::max(0, call_elapsed_seconds_);
    std::snprintf(time_buf, sizeof(time_buf), "%02d:%02d", secs / 60, secs % 60);

    const tuinator::Rgb canvas_bg = ui_main_bg();
    const tuinator::Rgb accent = call_border_color();
    tuinator::Style pad_st;
    pad_st.background_rgb = canvas_bg;
    tuinator::Style dot_st = pad_st;
    dot_st.foreground_rgb = call_muted_ ? ui_secondary_text() : accent;
    dot_st.bold = true;
    tuinator::Style time_st = pad_st;
    time_st.foreground_rgb = ui_text();
    time_st.bold = true;

    const std::string left_prefix = " ● CALL ACTIVE ";
    const std::string left_all = left_prefix + time_buf + " ";
    const int left_w = tuinator::text_display_width(left_all);
    if (2 + left_w < bounds_.width - 1) {
        ctx.canvas.fill_rect({2, 0, left_w, 1}, ' ', pad_st);
        ctx.canvas.draw_text({2, 0}, left_prefix, dot_st);
        ctx.canvas.draw_text({2 + tuinator::text_display_width(left_prefix), 0}, time_buf, time_st);
    }

    std::string badge = "[LISTENING]";
    if (call_muted_) {
        badge = "[MUTED]";
    } else {
        switch (call_state_) {
        case CallState::Listening:
            badge = "[LISTENING]";
            break;
        case CallState::Transcribing:
            badge = "[TRANSCRIBING]";
            break;
        case CallState::Thinking:
            badge = "[THINKING]";
            break;
        case CallState::Speaking:
            badge = "[AI SPEAKING]";
            break;
        case CallState::Idle:
            break;
        }
    }
    const std::string badge_padded = std::string(" ") + badge + " ";
    const int badge_w = tuinator::text_display_width(badge_padded);
    const int bx = bounds_.width - badge_w - 3;
    if (bx > 2 + left_w + 1) {
        ctx.canvas.fill_rect({bx, 0, badge_w, 1}, ' ', pad_st);
        tuinator::Style badge_st = pad_st;
        badge_st.foreground_rgb = accent;
        badge_st.bold = true;
        ctx.canvas.draw_text({bx, 0}, badge_padded, badge_st);
    }
}

void ChatTextInput::paint_call_body(tuinator::PaintContext& ctx) const {
    if (bounds_.width < 8 || bounds_.height < 4) {
        return;
    }
    static constexpr const char* kBarGlyphs[] = {"▁", "▂", "▃", "▄", "▅", "▆", "▇", "█"};
    static constexpr const char* kSpinner[] = {"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"};
    constexpr std::size_t kBarCount = sizeof(kBarGlyphs) / sizeof(kBarGlyphs[0]);
    constexpr std::size_t kSpinnerCount = sizeof(kSpinner) / sizeof(kSpinner[0]);

    const tuinator::Rgb surface_bg = ui_corners_rounded() ? ui_main_bg() : ui_input_chrome_fill();
    const tuinator::Rgb color = call_border_color();
    tuinator::Style fill;
    fill.background_rgb = surface_bg;
    const int body_h = std::max(1, bounds_.height - 3);
    ctx.canvas.fill_rect({1, 1, bounds_.width - 2, body_h}, ' ', fill);

    const int inner_x = 3;
    const int inner_w = std::max(0, bounds_.width - 6);
    const int y = 1;

    if (call_muted_) {
        tuinator::Style st = fill;
        st.foreground_rgb = ui_secondary_text();
        const int wave_w = std::min(20, inner_w);
        for (int i = 0; i < wave_w; ++i) {
            ctx.canvas.draw_text({inner_x + i, y}, "▁", st);
        }
        if (inner_w > wave_w + 4) {
            ctx.canvas.draw_text({inner_x + wave_w + 2, y}, "Microphone muted", st);
        }
        return;
    }

    if (call_state_ == CallState::Transcribing || call_state_ == CallState::Thinking) {
        const std::size_t idx = static_cast<std::size_t>((chrome_anim_ms_ / 90) % static_cast<int>(kSpinnerCount));
        tuinator::Style spin_st = fill;
        spin_st.foreground_rgb = color;
        spin_st.bold = true;
        tuinator::Style text_st = fill;
        text_st.foreground_rgb = ui_secondary_text();
        const std::string label =
            call_state_ == CallState::Transcribing ? "Transcribing..." : "Thinking...";
        ctx.canvas.draw_text({inner_x, y}, kSpinner[idx], spin_st);
        if (inner_w > 4) {
            ctx.canvas.draw_text({inner_x + 2, y}, label, text_st);
        }
        return;
    }

    // Listening or AI Speaking: show clean full-width live waveform without duplicating reply text.
    const int wave_w = inner_w;
    const std::size_t total = recording_levels_.size();
    const int count = std::min(wave_w, static_cast<int>(total));
    const std::size_t start_idx = total - static_cast<std::size_t>(count);

    for (int i = 0; i < count; ++i) {
        const float v = std::clamp(recording_levels_[start_idx + static_cast<std::size_t>(i)], 0.0f, 1.0f);
        const std::size_t idx = static_cast<std::size_t>(std::lround(v * static_cast<float>(kBarCount - 1)));
        tuinator::Style st = fill;
        st.foreground_rgb = v >= 0.14f ? color : ui_secondary_text();
        ctx.canvas.draw_text({inner_x + i, y}, kBarGlyphs[std::min(idx, kBarCount - 1)], st);
    }
}

void ChatTextInput::paint(tuinator::PaintContext& ctx) const {
    if (bounds_.width <= 0 || bounds_.height <= 0) {
        return;
    }
    const bool focused = is_focused();
    const bool composer_mode = bottom_toolbar_rows_ > 0 && options_.chrome == tuinator::TextInputChrome::Framed;
    const tuinator::Rgb surface_bg = (composer_mode && ui_corners_rounded()) ? ui_main_bg() : ui_input_chrome_fill();

    if (composer_mode && ui_corners_rounded()) {
        tuinator::Style flat_style = ui_composer_input_style();
        flat_style.background_rgb = ui_main_bg();
        flat_style.foreground_rgb = ui_text();
        const_cast<ChatTextInput*>(this)->set_field_styles(flat_style, flat_style);
    } else if (composer_mode) {
        tuinator::Style card_style = ui_composer_input_style();
        card_style.background_rgb = ui_input_chrome_fill();
        card_style.foreground_rgb = ui_text();
        const_cast<ChatTextInput*>(this)->set_field_styles(card_style, card_style);
    }

    tuinator::PaintContext input_ctx =
        (composer_mode && ui_corners_rounded()) ? tuinator::PaintContext{ctx.canvas, ctx.theme, nullptr} : ctx;
    if (composer_mode && call_active_) {
        paint_call_body(ctx);
        paint_composer_frame_chrome(ctx, bounds_.width, bounds_.height, focused, false, false, call_border_color());
        paint_call_border_labels(ctx);
        return;
    }
    if (composer_mode && recording_ && recording_visual_) {
        paint_recording_waveform(ctx);
        paint_composer_frame_chrome(ctx, bounds_.width, bounds_.height, focused, recording_, speaking_);
        paint_chrome_animation(ctx);
        if (ui_corners_rounded() && top_junction_left_ > 0 && top_junction_right_ > top_junction_left_ &&
            top_junction_right_ < bounds_.width - 1) {
            tuinator::Style tee;
            tee.background_rgb = ui_main_bg();
            tee.foreground_rgb = speaking_ ? ui_danger() : ui_accent();
            ctx.canvas.draw_text({top_junction_left_, 0}, "┴", tee);
            ctx.canvas.draw_text({top_junction_right_, 0}, "┴", tee);
        }
        paint_recording_border_label(ctx);
        return;
    }

    tuinator::TextInput::paint(input_ctx);
    paint_border_label(ctx);
    if (composer_mode && !suppress_frame_chrome_) {
        const std::optional<tuinator::Rgb> border_override =
            (plan_mode_border_ && !recording_) ? std::optional<tuinator::Rgb>(ui_accent()) : std::nullopt;
        paint_composer_frame_chrome(ctx, bounds_.width, bounds_.height, focused, recording_, speaking_, border_override);
    }
    if (composer_mode && recording_) {
        paint_recording_border_label(ctx);
    }
    if (!suppress_frame_chrome_) {
        paint_chrome_animation(ctx);
    }
    if (composer_mode && !suppress_frame_chrome_ && ui_corners_rounded() && top_junction_left_ > 0 &&
        top_junction_right_ > top_junction_left_ && top_junction_right_ < bounds_.width - 1) {
        tuinator::Style tee;
        tee.background_rgb = ui_main_bg();
        tee.foreground_rgb = (recording_ && speaking_) ? ui_danger()
                             : (recording_ || plan_mode_border_) ? ui_accent()
                                                                 : ui_border_chrome();
        ctx.canvas.draw_text({top_junction_left_, 0}, "┴", tee);
        ctx.canvas.draw_text({top_junction_right_, 0}, "┴", tee);
    }

    // Focused+empty: ghost placeholder to the right of the block caret (do not erase the caret cell).
    if (focused && value().empty() && !placeholder().empty() &&
        options_.chrome == tuinator::TextInputChrome::Framed) {
        const std::optional<tuinator::Point> caret = caret_local_cell();
        if (caret.has_value()) {
            const int prompt_w = static_cast<int>(tuinator::text_display_width(prompt()));
            const int col_start = 2 + prompt_w + std::max(0, options_.content_pad_left);
            const int inner_w = std::max(0, bounds_.width - 4 - prompt_w - std::max(0, options_.content_pad_left) -
                                                  std::max(0, options_.content_pad_right));

            tuinator::Style placeholder_base;
            placeholder_base.background_rgb = surface_bg;
            placeholder_base.foreground_rgb = ui_secondary_text();
            placeholder_base.dim = true;
            tuinator::Style placeholder_style =
                (composer_mode && ui_corners_rounded()) ? placeholder_base : ctx.styles().text(*this, placeholder_base);
            placeholder_style.background_rgb = surface_bg;

            const int placeholder_col = caret->x + 1;
            const int placeholder_w = std::max(0, col_start + inner_w - placeholder_col);
            const std::size_t bytes = tuinator::text_byte_length_for_width(placeholder(), placeholder_w);
            if (bytes > 0) {
                ctx.canvas.draw_text({placeholder_col, caret->y}, placeholder().substr(0, bytes), placeholder_style);
            }
        }
    }

    paint_caret(ctx);
}
