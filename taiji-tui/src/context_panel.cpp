#include "context_panel.hpp"

#include "ui_anim.hpp"
#include "ui_layout.hpp"
#include "ui_locale.hpp"
#include "ui_navigation.hpp"
#include "ui_test_ids.hpp"
#include "ui_theme.hpp"

#include <tuinator/render/text.hpp>

#include <algorithm>
#include <array>
#include <cctype>
#include <cmath>
#include <cstdio>

namespace {

std::string normalize_bar_style(const std::string& raw) {
    std::string s;
    s.reserve(raw.size());
    for (unsigned char ch : raw) {
        s.push_back(static_cast<char>(std::tolower(ch)));
    }
    if (s == "line" || s == "rule" || s == "thin") {
        return "line";
    }
    if (s == "block" || s == "shade" || s == "blocks") {
        return "block";
    }
    if (s == "braille" || s == "dots") {
        return "braille";
    }
    if (s == "ascii" || s == "brackets" || s == "hash") {
        return "ascii";
    }
    return "subcell";
}

tuinator::Rgb context_item_color(const std::string& id) {
    if (id == "system") return ui_quick_action_code();
    if (id == "rules") return ui_logo_top();
    if (id == "rag") return ui_quick_action_test();
    if (id == "memory") return ui_logo_mid();
    if (id == "router") return ui_status_idle();
    if (id == "decisions") return ui_logo_bottom();
    if (id == "skills") return ui_status_ok();
    if (id == "mcp") return ui_git_branch_accent();
    if (id == "tools") return ui_status_warn();
    if (id == "chat") return ui_quick_action_git();
    if (id == "tool_outputs") return ui_accent();
    return ui_accent();
}

void append_repeat(std::string& out, const char* glyph, int count) {
    for (int i = 0; i < count; ++i) {
        out += glyph;
    }
}

void append_glyphs(std::vector<std::string>& out, const char* glyph, int count) {
    for (int i = 0; i < count; ++i) {
        out.emplace_back(glyph);
    }
}

struct BarSegments {
    std::string prefix;
    std::vector<std::string> filled_glyphs;
    std::string empty;
    std::string suffix;
};

BarSegments build_bar_segments(double pct, int width, const std::string& style) {
    BarSegments seg;
    if (width <= 0) {
        return seg;
    }
    const double clamped = std::clamp(pct, 0.0, 100.0);
    const double ratio = clamped / 100.0;

    if (style == "ascii") {
        if (width <= 2) {
            seg.prefix = "[";
            if (width == 2) {
                seg.suffix = "]";
            }
            return seg;
        }
        const int inner = width - 2;
        int filled = static_cast<int>(std::llround(ratio * static_cast<double>(inner)));
        if (clamped > 0.0 && filled == 0) {
            filled = 1;
        }
        filled = std::clamp(filled, 0, inner);
        seg.prefix = "[";
        append_glyphs(seg.filled_glyphs, "#", filled);
        append_repeat(seg.empty, "-", inner - filled);
        seg.suffix = "]";
        return seg;
    }

    if (style == "line") {
        int filled = static_cast<int>(std::llround(ratio * static_cast<double>(width)));
        if (clamped > 0.0 && filled == 0) {
            filled = 1;
        }
        filled = std::clamp(filled, 0, width);
        append_glyphs(seg.filled_glyphs, "━", filled);
        append_repeat(seg.empty, "─", width - filled);
        return seg;
    }

    if (style == "block") {
        int filled = static_cast<int>(std::llround(ratio * static_cast<double>(width)));
        if (clamped > 0.0 && filled == 0) {
            filled = 1;
        }
        filled = std::clamp(filled, 0, width);
        append_glyphs(seg.filled_glyphs, "█", filled);
        append_repeat(seg.empty, "░", width - filled);
        return seg;
    }

    if (style == "braille") {
        // 6 dot transitions per cell: ⣀ (empty) -> ⣄ -> ⣤ -> ⣦ -> ⣶ -> ⣷ -> ⣿ (full).
        static constexpr std::array<const char*, 5> kBraillePartial = {"⣄", "⣤", "⣦", "⣶", "⣷"};
        constexpr int kStepsPerCell = 6;
        const int total_steps = width * kStepsPerCell;
        int steps = static_cast<int>(std::llround(ratio * static_cast<double>(total_steps)));
        if (clamped > 0.0 && steps == 0) {
            steps = 1;
        }
        steps = std::clamp(steps, 0, total_steps);
        const int full = steps / kStepsPerCell;
        const int rem = steps % kStepsPerCell;
        append_glyphs(seg.filled_glyphs, "⣿", full);
        int used_cells = full;
        if (rem > 0) {
            seg.filled_glyphs.emplace_back(kBraillePartial[static_cast<std::size_t>(rem - 1)]);
            ++used_cells;
        }
        append_repeat(seg.empty, "⣀", std::max(0, width - used_cells));
        return seg;
    }

    // Default: "subcell" using ▏▎▍▌▋▊▉█ for 8x sub-cell smoothness.
    static constexpr std::array<const char*, 7> kEighths = {"▏", "▎", "▍", "▌", "▋", "▊", "▉"};
    constexpr int kSubSteps = 8;
    const int total_eighths = width * kSubSteps;
    int eighths = static_cast<int>(std::llround(ratio * static_cast<double>(total_eighths)));
    if (clamped > 0.0 && eighths == 0) {
        eighths = 1;
    }
    eighths = std::clamp(eighths, 0, total_eighths);
    const int full = eighths / kSubSteps;
    const int rem = eighths % kSubSteps;
    append_glyphs(seg.filled_glyphs, "█", full);
    int used_cells = full;
    if (rem > 0) {
        seg.filled_glyphs.emplace_back(kEighths[static_cast<std::size_t>(rem - 1)]);
        ++used_cells;
    }
    append_repeat(seg.empty, " ", std::max(0, width - used_cells));
    return seg;
}

struct ColoredBarRun {
    std::string text;
    tuinator::Rgb color;
};

std::vector<ColoredBarRun> build_colored_runs(const std::vector<std::string>& glyphs,
                                              const std::vector<ContextPanel::BreakdownItem>& breakdown,
                                              tuinator::Rgb fallback_color) {
    std::vector<ColoredBarRun> runs;
    if (glyphs.empty()) {
        return runs;
    }
    double total_tok = 0.0;
    for (const auto& item : breakdown) {
        if (item.tokens > 0) {
            total_tok += static_cast<double>(item.tokens);
        }
    }
    if (total_tok <= 0.0) {
        std::string all;
        for (const auto& g : glyphs) {
            all += g;
        }
        runs.push_back({std::move(all), fallback_color});
        return runs;
    }

    struct Range {
        double end;
        tuinator::Rgb color;
    };
    std::vector<Range> ranges;
    ranges.reserve(breakdown.size());
    double accum = 0.0;
    for (const auto& item : breakdown) {
        if (item.tokens <= 0) {
            continue;
        }
        accum += static_cast<double>(item.tokens) / total_tok;
        ranges.push_back({accum, context_item_color(item.id)});
    }
    if (!ranges.empty()) {
        ranges.back().end = 1.0;
    }

    const double total_glyphs = static_cast<double>(glyphs.size());
    for (std::size_t i = 0; i < glyphs.size(); ++i) {
        const double center = (static_cast<double>(i) + 0.5) / total_glyphs;
        tuinator::Rgb color = ranges.back().color;
        for (const Range& r : ranges) {
            if (center <= r.end) {
                color = r.color;
                break;
            }
        }
        if (!runs.empty() && runs.back().color == color) {
            runs.back().text += glyphs[i];
        } else {
            runs.push_back({glyphs[i], color});
        }
    }
    return runs;
}

} // namespace

ContextPanel::ContextPanel(tuinator::Theme theme) : theme_(std::move(theme)) {
    set_test_id(taiji::ui::test_id::kContextPanel);
}

void ContextPanel::set_stats(int tokens, int context_window, double used_pct, double cost_usd) {
    if (tokens_ == tokens && context_window_ == context_window && used_pct_ == used_pct && cost_usd_ == cost_usd) {
        return;
    }
    tokens_ = tokens;
    context_window_ = context_window;
    used_pct_ = used_pct;
    cost_usd_ = cost_usd;
    mark_dirty();
}

void ContextPanel::set_thinking_mode(std::string mode) {
    if (thinking_mode_ == mode) {
        return;
    }
    thinking_mode_ = std::move(mode);
    mark_dirty();
}

void ContextPanel::set_model_label(std::string model) {
    if (model_label_ == model) {
        return;
    }
    model_label_ = std::move(model);
    mark_dirty();
}

void ContextPanel::set_bar_style(std::string style) {
    std::string normalized = normalize_bar_style(style);
    if (bar_style_ == normalized) {
        return;
    }
    bar_style_ = std::move(normalized);
    mark_dirty();
}

void ContextPanel::set_breakdown(std::vector<BreakdownItem> items) {
    if (breakdown_ == items) {
        return;
    }
    const bool was_expanded = is_breakdown_expanded();
    breakdown_ = std::move(items);
    if (breakdown_.empty()) {
        breakdown_expanded_ = false;
        suppress_release_ = false;
    }
    if (was_expanded != is_breakdown_expanded() || is_breakdown_expanded()) {
        mark_layout_dirty();
    }
    mark_dirty();
}

bool ContextPanel::is_breakdown_expanded() const {
    return !breakdown_.empty() && breakdown_expanded_;
}

void ContextPanel::tick(int dt_ms) {
    const double target = used_pct_;
    const double delta = target - display_used_pct_;
    if (std::abs(delta) > 0.05) {
        display_used_pct_ += delta * 0.18;
        mark_dirty();
    } else if (display_used_pct_ != target) {
        display_used_pct_ = target;
        mark_dirty();
    }

    sample_accum_ms_ += dt_ms;
    if (use_speed_metric_ && sample_accum_ms_ >= 180) {
        sample_accum_ms_ = 0;
        speed_samples_.push_back(speed_tok_per_sec_);
        if (speed_samples_.size() > 8) {
            speed_samples_.erase(speed_samples_.begin());
        }
        mark_dirty();
    }
}

void ContextPanel::set_use_speed_metric(bool use_speed) {
    if (use_speed_metric_ == use_speed) {
        return;
    }
    use_speed_metric_ = use_speed;
    mark_dirty();
}

void ContextPanel::set_speed_tok_per_sec(double tps) {
    if (speed_tok_per_sec_ == tps) {
        return;
    }
    speed_tok_per_sec_ = tps;
    mark_dirty();
}

void ContextPanel::set_show_cost(bool show) {
    if (show_cost_ == show) {
        return;
    }
    show_cost_ = show;
    mark_dirty();
}

tuinator::Size ContextPanel::preferred_size() const {
    const int base_h = 3;
    const int extra = is_breakdown_expanded() ? static_cast<int>(breakdown_.size()) : 0;
    return {24, base_h + extra};
}

void ContextPanel::layout(tuinator::Rect bounds) {
    bounds_ = bounds;
}

void ContextPanel::paint(tuinator::PaintContext& ctx) const {
    if (bounds_.width <= 0 || bounds_.height <= 0) {
        return;
    }

    paint_bounds_background(ctx, ui_sidebar_panel_style());
    ui_paint_vim_focus_accent(ctx, UiFocusPane::Context, bounds_.height);

    const int pad = kUiPadX;
    const int inner_w = std::max(0, bounds_.width - 2 * pad);

    tuinator::Style heading;
    heading.bold = true;
    heading.foreground_rgb = ui_section_heading();
    const tuinator::Style muted = ui_resolve_sidebar_text(ctx, *this, ui_secondary_style(theme_));

    // Row 0: left-aligned CONTEXT, right-aligned percentage
    int y = 0;
    const std::string context_title = ui_shell("context.title");
    const std::string title = context_title.empty() ? "CONTEXT" : context_title;
    ctx.canvas.draw_text({pad, y}, title, ui_resolve_sidebar_text(ctx, *this, heading));

    char pct_buf[16];
    std::snprintf(pct_buf, sizeof(pct_buf), "%.0f%%", std::clamp(display_used_pct_, 0.0, 100.0));
    const std::string pct_str(pct_buf);
    const int pct_x = std::max(pad, bounds_.width - pad - tuinator::text_display_width(pct_str));
    tuinator::Style pct_style = muted;
    if (display_used_pct_ > 95.0) {
        pct_style.foreground_rgb = ui_danger();
    } else if (display_used_pct_ > 80.0) {
        pct_style.foreground_rgb = ui_status_warn();
    }
    ctx.canvas.draw_text({pct_x, y}, pct_str, pct_style);
    ++y;

    // Row 1: customizable progress bar (segmented by breakdown category colors when available)
    if (y < bounds_.height && inner_w > 0) {
        const BarSegments seg = build_bar_segments(display_used_pct_, inner_w, bar_style_);
        tuinator::Rgb fallback_rgb = ui_accent();
        if (display_used_pct_ > 95.0) {
            fallback_rgb = ui_danger();
        } else if (display_used_pct_ > 80.0) {
            fallback_rgb = ui_status_warn();
        }
        tuinator::Style track_style = muted;
        track_style.foreground_rgb = ui_border_chrome();

        int x = pad;
        if (!seg.prefix.empty()) {
            ctx.canvas.draw_text({x, y}, seg.prefix, muted);
            x += tuinator::text_display_width(seg.prefix);
        }
        const std::vector<ColoredBarRun> runs = build_colored_runs(seg.filled_glyphs, breakdown_, fallback_rgb);
        for (const ColoredBarRun& run : runs) {
            tuinator::Style fill_style = muted;
            fill_style.foreground_rgb = run.color;
            ctx.canvas.draw_text({x, y}, run.text, fill_style);
            x += tuinator::text_display_width(run.text);
        }
        if (!seg.empty.empty()) {
            ctx.canvas.draw_text({x, y}, seg.empty, track_style);
            x += tuinator::text_display_width(seg.empty);
        }
        if (!seg.suffix.empty()) {
            ctx.canvas.draw_text({x, y}, seg.suffix, muted);
        }
        ++y;
    }

    // Row 2: "<tokens> / <window> tok" left, optional "$<cost>" right
    if (y < bounds_.height) {
        const bool has_breakdown = !breakdown_.empty();
        const bool expanded = is_breakdown_expanded();
        std::string data_line;
        if (has_breakdown) {
            data_line += expanded ? "▾ " : "▸ ";
        }
        data_line += format_context_token_count(tokens_);
        if (context_window_ > 0) {
            data_line += " / " + format_context_token_count(context_window_);
        }
        data_line += " tok";
        tuinator::Style data_style = muted;
        if (expanded) {
            data_style.foreground_rgb = ui_text();
        }
        ctx.canvas.draw_text({pad, y}, data_line, data_style);

        if (show_cost_ && cost_usd_ > 0.0) {
            const std::string cost_str = format_cost_compact(cost_usd_);
            const int cost_x = bounds_.width - pad - tuinator::text_display_width(cost_str);
            const int data_end = pad + tuinator::text_display_width(data_line);
            if (cost_x > data_end) {
                tuinator::Style cost_style = muted;
                cost_style.foreground_rgb = ui_text();
                ctx.canvas.draw_text({cost_x, y}, cost_str, cost_style);
            }
        }
        ++y;

        if (expanded) {
            tuinator::Style tree_style = muted;
            tree_style.foreground_rgb = ui_border_chrome();
            tuinator::Style val_style = muted;
            val_style.foreground_rgb = ui_text();
            for (std::size_t i = 0; i < breakdown_.size() && y < bounds_.height; ++i, ++y) {
                const BreakdownItem& item = breakdown_[i];
                const bool is_last = (i + 1 == breakdown_.size());
                const std::string branch = is_last ? "  └─ " : "  ├─ ";
                const std::string dot = "● ";
                const int branch_w = tuinator::text_display_width(branch);
                const int dot_w = tuinator::text_display_width(dot);
                std::string label = item.label;
                if (item.count > 0) {
                    label += " (" + std::to_string(item.count) + ")";
                }
                const std::string tok_str = format_context_token_count(item.tokens);
                const int tok_w = tuinator::text_display_width(tok_str);
                const int label_x = pad + branch_w + dot_w;
                const int tok_x = std::max(label_x + 1, bounds_.width - pad - tok_w);
                const int max_label_w = std::max(0, tok_x - label_x - 1);
                if (max_label_w > 0 && tuinator::text_display_width(label) > max_label_w) {
                    const std::size_t fit = tuinator::text_byte_length_for_width(label, max_label_w);
                    label.resize(fit);
                }
                tuinator::Style item_style = muted;
                item_style.foreground_rgb = context_item_color(item.id);
                ctx.canvas.draw_text({pad, y}, branch, tree_style);
                ctx.canvas.draw_text({pad + branch_w, y}, dot, item_style);
                if (max_label_w > 0) {
                    ctx.canvas.draw_text({label_x, y}, label, item_style);
                }
                ctx.canvas.draw_text({tok_x, y}, tok_str, val_style);
            }
        }
    }
}

bool ContextPanel::handle_event(const tuinator::Event& event) {
    const auto* mouse = std::get_if<tuinator::MouseEvent>(&event);
    if (mouse == nullptr) {
        return false;
    }
    const bool inside = bounds_.contains(mouse->position);
    const int local_y = mouse->position.y - bounds_.y;
    if (!inside) {
        if (mouse->action == tuinator::MouseAction::Release) {
            suppress_release_ = false;
        }
        return false;
    }
    if (mouse->button != tuinator::MouseButton::Left || local_y != 2 || breakdown_.empty()) {
        return false;
    }
    if (mouse->action == tuinator::MouseAction::Press) {
        suppress_release_ = false;
        return true;
    }
    if (mouse->action == tuinator::MouseAction::Click) {
        breakdown_expanded_ = !breakdown_expanded_;
        suppress_release_ = true;
        mark_layout_dirty();
        mark_dirty();
        return true;
    }
    if (mouse->action == tuinator::MouseAction::Release) {
        if (!suppress_release_) {
            breakdown_expanded_ = !breakdown_expanded_;
            mark_layout_dirty();
            mark_dirty();
        }
        suppress_release_ = false;
        return true;
    }
    return false;
}

void ContextPanel::collect_focusable(std::vector<tuinator::Widget*>& out) {
    out.push_back(this);
}
