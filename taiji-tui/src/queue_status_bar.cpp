#include "queue_status_bar.hpp"

#include "ui_chat_column.hpp"
#include "ui_test_ids.hpp"
#include "ui_theme.hpp"

#include <tuinator/render/text.hpp>

#include <algorithm>
#include <string>

namespace {

constexpr int kMaxVisibleQueueRows = 6;
constexpr int kButtonGap = 1;
constexpr int kBorderInset = 2;

constexpr char kRowPopLabel[] = " ↑ ";
constexpr char kRowSendLabel[] = " ↵ ";
constexpr char kRowDeleteLabel[] = " × ";
constexpr char kHeaderPopFull[] = " ↑ pop ";
constexpr char kHeaderClearFull[] = " × clr ";
constexpr char kHeaderPopCompact[] = " ↑ ";
constexpr char kHeaderClearCompact[] = " × ";

std::string truncate_to_width(const std::string& text, int max_cols) {
    if (max_cols <= 0 || text.empty()) {
        return {};
    }
    if (tuinator::text_display_width(text) <= max_cols) {
        return text;
    }
    if (max_cols <= 1) {
        return "…";
    }
    const std::size_t bytes = tuinator::text_byte_length_for_width(text, max_cols - 1);
    if (bytes == 0) {
        return "…";
    }
    return text.substr(0, bytes) + "…";
}

std::string collapse_whitespace(const std::string& raw) {
    std::string out;
    out.reserve(raw.size());
    bool prev_space = false;
    for (unsigned char ch : raw) {
        if (ch == '\r' || ch == '\n' || ch == '\t') {
            if (!out.empty() && !prev_space) {
                out.push_back(' ');
                prev_space = true;
            }
            continue;
        }
        if (ch == ' ') {
            if (!out.empty() && !prev_space) {
                out.push_back(' ');
                prev_space = true;
            }
            continue;
        }
        out.push_back(static_cast<char>(ch));
        prev_space = false;
    }
    if (!out.empty() && out.back() == ' ') {
        out.pop_back();
    }
    return out;
}

void paint_mini_button(tuinator::PaintContext& ctx, const tuinator::Rect& area, const std::string& label,
                       tuinator::Rgb accent_fg, bool hovered, tuinator::Rgb surface_bg) {
    if (area.width <= 0 || area.height <= 0) {
        return;
    }
    tuinator::Style style;
    if (hovered) {
        style.background_rgb = accent_fg;
        style.foreground_rgb = surface_bg;
        style.bold = true;
    } else {
        style.background_rgb = ui_badge_bg();
        style.foreground_rgb = accent_fg;
        style.bold = true;
    }
    ctx.canvas.fill_rect(area, ' ', style);
    ctx.canvas.draw_text({area.x, area.y}, label, style);
}

void draw_repeat_h(tuinator::PaintContext& ctx, int x0, int x1_exclusive, int y, const std::string& glyph,
                   const tuinator::Style& style) {
    const int gw = std::max(1, tuinator::text_display_width(glyph));
    for (int x = x0; x + gw <= x1_exclusive; x += gw) {
        ctx.canvas.draw_text({x, y}, glyph, style);
    }
}

} // namespace

QueueStatusBar::QueueStatusBar(tuinator::Theme theme, Callbacks callbacks)
    : theme_(theme), callbacks_(std::move(callbacks)) {
    set_test_id(taiji::ui::test_id::kQueueStatusBar);
}

void QueueStatusBar::set_items(std::vector<std::string> items) {
    items_.clear();
    items_.reserve(items.size());
    for (const std::string& raw : items) {
        std::string flat = collapse_whitespace(raw);
        if (!flat.empty()) {
            items_.push_back(std::move(flat));
        }
    }
    const bool next_visible = !items_.empty();
    const bool vis_changed = (visible_ != next_visible);
    visible_ = next_visible;
    if (!visible_) {
        expanded_ = false;
        editing_index_.reset();
        scroll_offset_ = 0;
        hovered_row_ = -1;
        hover_control_ = HoverControl::None;
    } else {
        scroll_offset_ = std::clamp(scroll_offset_, 0, max_scroll_offset());
        if (editing_index_.has_value() && *editing_index_ >= items_.size()) {
            editing_index_.reset();
        }
        if (hovered_row_ >= static_cast<int>(items_.size())) {
            hovered_row_ = -1;
            hover_control_ = HoverControl::None;
        }
    }
    if (vis_changed || expanded_) {
        mark_layout_dirty();
    }
    mark_dirty();
}

void QueueStatusBar::set_editing_index(std::optional<std::size_t> index) {
    if (index.has_value() && *index >= items_.size()) {
        index.reset();
    }
    if (editing_index_ == index) {
        return;
    }
    editing_index_ = index;
    if (editing_index_.has_value() && hovered_row_ == static_cast<int>(*editing_index_) &&
        hover_control_ == HoverControl::RowPop) {
        hover_control_ = HoverControl::None;
    }
    mark_dirty();
}

void QueueStatusBar::set_expanded(bool expanded) {
    if (expanded_ == expanded) {
        return;
    }
    expanded_ = visible_ ? expanded : false;
    hovered_row_ = -1;
    hover_control_ = HoverControl::None;
    mark_layout_dirty();
    mark_dirty();
    if (callbacks_.on_toggle) {
        callbacks_.on_toggle(expanded_);
    }
}

void QueueStatusBar::set_wrap_width(int width) {
    width = std::max(0, width);
    if (wrap_width_hint_ == width) {
        return;
    }
    wrap_width_hint_ = width;
    mark_layout_dirty();
    mark_dirty();
}

int QueueStatusBar::visible_row_count() const {
    if (!visible_ || !expanded_) {
        return 0;
    }
    return std::min(static_cast<int>(items_.size()), kMaxVisibleQueueRows);
}

int QueueStatusBar::max_scroll_offset() const {
    return std::max(0, static_cast<int>(items_.size()) - kMaxVisibleQueueRows);
}

std::string QueueStatusBar::collapsed_label() const {
    return std::string(" ") + std::to_string(items_.size()) + " QUEUED ▾ ";
}

QueueStatusBar::BoxSpan QueueStatusBar::collapsed_span(int width) const {
    const ChatStreamLayout column = chat_stream_layout_in_widget(width);
    const std::string label = collapsed_label();
    const int label_w = tuinator::text_display_width(label);
    const int inset = column.content_width >= 20 ? kBorderInset : 0;
    const int left = column.offset_x + inset;
    const int max_right = column.offset_x + std::max(inset, column.content_width - 1 - inset);
    // "╭─" + label + "─╮"
    const int right = std::min(max_right, left + 2 + label_w + 1);
    return {left, std::max(left + 1, right)};
}

QueueStatusBar::BoxSpan QueueStatusBar::expanded_span(int width) const {
    const ChatStreamLayout column = chat_stream_layout_in_widget(width);
    const int inset = column.content_width >= 24 ? kBorderInset : 0;
    const int left = column.offset_x + inset;
    const int right = column.offset_x + std::max(inset + 1, column.content_width - 1 - inset);
    return {left, right};
}

std::optional<std::pair<int, int>> QueueStatusBar::top_border_junctions() const {
    if (!visible_ || !ui_corners_rounded()) {
        return std::nullopt;
    }
    const int width = bounds_.width > 0 ? bounds_.width : wrap_width_hint_;
    if (width <= 0) {
        return std::nullopt;
    }
    const ChatStreamLayout column = chat_stream_layout_in_widget(width);
    const BoxSpan span = expanded_ ? expanded_span(width) : collapsed_span(width);
    const int rel_left = span.left - column.offset_x;
    const int rel_right = span.right - column.offset_x;
    if (rel_left <= 0 || rel_right <= rel_left || rel_right >= column.content_width - 1) {
        return std::nullopt;
    }
    return std::make_pair(rel_left, rel_right);
}

QueueStatusBar::HeaderLayout QueueStatusBar::compute_header_layout(int width) const {
    HeaderLayout out;
    out.span = expanded_span(width);
    const int span_w = out.span.right - out.span.left + 1;
    const bool compact = span_w < 38;
    out.pop_label = compact ? kHeaderPopCompact : kHeaderPopFull;
    out.clear_label = compact ? kHeaderClearCompact : kHeaderClearFull;

    const int pop_w = tuinator::text_display_width(out.pop_label);
    const int clear_w = tuinator::text_display_width(out.clear_label);
    const std::string title = " " + std::to_string(items_.size()) + " QUEUED ▴ ";
    const int title_w = tuinator::text_display_width(title);

    // Leave " ─╮" (3 cols) on the right and "╭─" (2 cols) on the left.
    const int clear_x = out.span.right - 2 - clear_w;
    const int pop_x = clear_x - kButtonGap - pop_w;
    const int toggle_x = out.span.left + 2;
    const int max_toggle_w = std::max(0, pop_x - 1 - toggle_x);

    if (pop_x > toggle_x + 4 && clear_x + clear_w <= out.span.right - 1) {
        out.clear = {clear_x, 0, clear_w, 1};
        out.pop = {pop_x, 0, pop_w, 1};
    }
    out.toggle = {toggle_x, 0, std::min(title_w, std::max(1, max_toggle_w)), 1};
    return out;
}

QueueStatusBar::RowActions QueueStatusBar::compute_row_actions(int width, int local_y) const {
    RowActions out;
    const BoxSpan span = expanded_span(width);
    const int del_w = tuinator::text_display_width(kRowDeleteLabel);
    const int send_w = tuinator::text_display_width(kRowSendLabel);
    const int pop_w = tuinator::text_display_width(kRowPopLabel);

    // Leave " │" (2 cols) on the right.
    const int del_x = span.right - 1 - del_w;
    const int send_x = del_x - kButtonGap - send_w;
    const int pop_x = send_x - kButtonGap - pop_w;
    if (pop_x <= span.left + 3) {
        return out;
    }
    out.pop = {pop_x, local_y, pop_w, 1};
    out.send = {send_x, local_y, send_w, 1};
    out.del = {del_x, local_y, del_w, 1};
    return out;
}

tuinator::Rect QueueStatusBar::to_global(const tuinator::Rect& local) const {
    if (local.width <= 0 || local.height <= 0) {
        return {};
    }
    return {bounds_.x + local.x, bounds_.y + local.y, local.width, local.height};
}

tuinator::Rect QueueStatusBar::tab_bounds() const {
    if (!visible_ || expanded_ || bounds_.width <= 0) {
        return {};
    }
    const BoxSpan span = collapsed_span(bounds_.width);
    return to_global({span.left, 0, span.right - span.left + 1, 1});
}

tuinator::Rect QueueStatusBar::header_toggle_bounds() const {
    if (!visible_ || !expanded_ || bounds_.width <= 0) {
        return {};
    }
    return to_global(compute_header_layout(bounds_.width).toggle);
}

tuinator::Rect QueueStatusBar::header_pop_bounds() const {
    if (!visible_ || !expanded_ || bounds_.width <= 0) {
        return {};
    }
    return to_global(compute_header_layout(bounds_.width).pop);
}

tuinator::Rect QueueStatusBar::header_clear_bounds() const {
    if (!visible_ || !expanded_ || bounds_.width <= 0) {
        return {};
    }
    return to_global(compute_header_layout(bounds_.width).clear);
}

tuinator::Rect QueueStatusBar::row_bounds(std::size_t item_index) const {
    if (!visible_ || !expanded_ || bounds_.width <= 0) {
        return {};
    }
    const int idx = static_cast<int>(item_index);
    const int vis_idx = idx - scroll_offset_;
    if (vis_idx < 0 || vis_idx >= visible_row_count()) {
        return {};
    }
    const BoxSpan span = expanded_span(bounds_.width);
    return to_global({span.left, 1 + vis_idx, span.right - span.left + 1, 1});
}

tuinator::Rect QueueStatusBar::row_pop_bounds(std::size_t item_index) const {
    if (!visible_ || !expanded_ || hovered_row_ != static_cast<int>(item_index) || bounds_.width <= 0) {
        return {};
    }
    if (editing_index_.has_value() && *editing_index_ == item_index) {
        return {};
    }
    const int vis_idx = static_cast<int>(item_index) - scroll_offset_;
    if (vis_idx < 0 || vis_idx >= visible_row_count()) {
        return {};
    }
    return to_global(compute_row_actions(bounds_.width, 1 + vis_idx).pop);
}

tuinator::Rect QueueStatusBar::row_send_bounds(std::size_t item_index) const {
    if (!visible_ || !expanded_ || hovered_row_ != static_cast<int>(item_index) || bounds_.width <= 0) {
        return {};
    }
    const int vis_idx = static_cast<int>(item_index) - scroll_offset_;
    if (vis_idx < 0 || vis_idx >= visible_row_count()) {
        return {};
    }
    return to_global(compute_row_actions(bounds_.width, 1 + vis_idx).send);
}

tuinator::Rect QueueStatusBar::row_delete_bounds(std::size_t item_index) const {
    if (!visible_ || !expanded_ || hovered_row_ != static_cast<int>(item_index) || bounds_.width <= 0) {
        return {};
    }
    const int vis_idx = static_cast<int>(item_index) - scroll_offset_;
    if (vis_idx < 0 || vis_idx >= visible_row_count()) {
        return {};
    }
    return to_global(compute_row_actions(bounds_.width, 1 + vis_idx).del);
}

tuinator::Size QueueStatusBar::preferred_size() const {
    if (!visible_ || items_.empty()) {
        return {0, 0};
    }
    const int label_w = tuinator::text_display_width(collapsed_label());
    const int min_w = expanded_ ? 44 : (label_w + 4 + 2 * kBorderInset);
    const int width = wrap_width_hint_ > 0 ? wrap_width_hint_ : bounds_.width;
    const int height = expanded_ ? (1 + visible_row_count()) : 1;
    return {std::max(min_w, width), height};
}

void QueueStatusBar::layout(tuinator::Rect bounds) {
    bounds_ = bounds;
}

void QueueStatusBar::paint(tuinator::PaintContext& ctx) const {
    if (!visible_ || bounds_.width <= 0 || bounds_.height <= 0 || items_.empty()) {
        return;
    }

    paint_bounds_background(ctx, ui_main_panel_style());

    const tuinator::Rgb surface_bg = ui_corners_rounded() ? ui_main_bg() : ui_input_chrome_fill();
    tuinator::Style border_style;
    border_style.background_rgb = ui_main_bg();
    border_style.foreground_rgb = ui_border_chrome();

    const bool rounded = ui_corners_rounded();
    const std::string tl = rounded ? "╭" : "┌";
    const std::string tr = rounded ? "╮" : "┐";
    const std::string hz = "─";
    const std::string vt = "│";

    if (!expanded_) {
        const BoxSpan span = collapsed_span(bounds_.width);
        const bool tab_hover = hover_control_ == HoverControl::Tab;
        tuinator::Style tab_border = border_style;
        if (tab_hover) {
            tab_border.foreground_rgb = ui_accent();
        }
        ctx.canvas.draw_text({span.left, 0}, tl, tab_border);
        ctx.canvas.draw_text({span.left + 1, 0}, hz, tab_border);

        const std::string label = collapsed_label();
        const int max_label_w = std::max(0, span.right - span.left - 3);
        const std::string draw_label = truncate_to_width(label, max_label_w);
        tuinator::Style label_style;
        if (tab_hover) {
            label_style.background_rgb = ui_badge_bg();
            label_style.foreground_rgb = ui_accent();
            label_style.bold = true;
        } else {
            label_style.background_rgb = ui_main_bg();
            label_style.foreground_rgb = ui_accent();
            label_style.bold = true;
        }
        ctx.canvas.draw_text({span.left + 2, 0}, draw_label, label_style);
        const int after_x = span.left + 2 + tuinator::text_display_width(draw_label);
        draw_repeat_h(ctx, after_x, span.right, 0, hz, tab_border);
        ctx.canvas.draw_text({span.right, 0}, tr, tab_border);
        return;
    }

    // Expanded panel header.
    const HeaderLayout hdr = compute_header_layout(bounds_.width);
    ctx.canvas.draw_text({hdr.span.left, 0}, tl, border_style);
    ctx.canvas.draw_text({hdr.span.left + 1, 0}, hz, border_style);

    const std::string title = " " + std::to_string(items_.size()) + " QUEUED ▴ ";
    const std::string draw_title = truncate_to_width(title, hdr.toggle.width);
    tuinator::Style title_style;
    if (hover_control_ == HoverControl::HeaderToggle) {
        title_style.background_rgb = ui_badge_bg();
        title_style.foreground_rgb = ui_accent();
        title_style.bold = true;
    } else {
        title_style.background_rgb = ui_main_bg();
        title_style.foreground_rgb = ui_accent();
        title_style.bold = true;
    }
    ctx.canvas.draw_text({hdr.toggle.x, 0}, draw_title, title_style);

    const int rule_start = hdr.toggle.x + tuinator::text_display_width(draw_title);
    const int rule_end = hdr.pop.width > 0 ? hdr.pop.x : (hdr.span.right - 1);
    draw_repeat_h(ctx, rule_start, rule_end, 0, hz, border_style);

    if (hdr.pop.width > 0 && hdr.clear.width > 0) {
        tuinator::Style gap_style;
        gap_style.background_rgb = ui_main_bg();
        ctx.canvas.draw_char({hdr.pop.x + hdr.pop.width, 0}, ' ', gap_style);
        paint_mini_button(ctx, hdr.pop, hdr.pop_label, ui_accent(),
                          hover_control_ == HoverControl::HeaderPop, surface_bg);
        paint_mini_button(ctx, hdr.clear, hdr.clear_label, ui_danger(),
                          hover_control_ == HoverControl::HeaderClear, surface_bg);
        ctx.canvas.draw_text({hdr.clear.x + hdr.clear.width, 0}, " ", gap_style);
    }
    draw_repeat_h(ctx, hdr.span.right - 1, hdr.span.right, 0, hz, border_style);
    ctx.canvas.draw_text({hdr.span.right, 0}, tr, border_style);

    // Expanded item rows.
    const int rows = std::min(visible_row_count(), std::max(0, bounds_.height - 1));
    for (int vis = 0; vis < rows; ++vis) {
        const std::size_t idx = static_cast<std::size_t>(scroll_offset_ + vis);
        if (idx >= items_.size()) {
            break;
        }
        const int y = 1 + vis;
        const bool is_hovered = (hovered_row_ == static_cast<int>(idx));
        const bool is_editing = (editing_index_.has_value() && *editing_index_ == idx);

        tuinator::Style row_bg;
        row_bg.background_rgb = surface_bg;
        ctx.canvas.fill_rect({hdr.span.left + 1, y, std::max(0, hdr.span.right - hdr.span.left - 1), 1}, ' ', row_bg);
        ctx.canvas.draw_text({hdr.span.left, y}, vt, border_style);
        ctx.canvas.draw_text({hdr.span.right, y}, vt, border_style);

        const std::string num = std::to_string(idx + 1) + ". ";
        const int text_x = hdr.span.left + 2;
        const int num_w = tuinator::text_display_width(num);

        int right_limit = hdr.span.right - 1;
        RowActions actions{};
        if (is_hovered) {
            actions = compute_row_actions(bounds_.width, y);
            if (is_editing && actions.send.width > 0) {
                right_limit = actions.send.x - 1;
            } else if (actions.pop.width > 0) {
                right_limit = actions.pop.x - 1;
            }
        }

        const int msg_budget = std::max(0, right_limit - (text_x + num_w));
        tuinator::Style num_style = row_bg;
        num_style.foreground_rgb = (is_hovered || is_editing) ? ui_accent() : ui_secondary_text();
        tuinator::Style text_style = row_bg;
        if (is_editing) {
            text_style.foreground_rgb = ui_accent();
            text_style.italic = true;
        } else {
            text_style.foreground_rgb = ui_text();
            text_style.dim = false;
        }

        const std::string row_text = is_editing ? "[editing...]" : items_[idx];
        ctx.canvas.draw_text({text_x, y}, num, num_style);
        if (msg_budget > 0) {
            ctx.canvas.draw_text({text_x + num_w, y}, truncate_to_width(row_text, msg_budget), text_style);
        }

        if (is_hovered && actions.send.width > 0) {
            if (!is_editing && actions.pop.width > 0) {
                paint_mini_button(ctx, actions.pop, kRowPopLabel, ui_accent(),
                                  hover_control_ == HoverControl::RowPop, surface_bg);
            }
            paint_mini_button(ctx, actions.send, kRowSendLabel, ui_status_ok(),
                              hover_control_ == HoverControl::RowSend, surface_bg);
            paint_mini_button(ctx, actions.del, kRowDeleteLabel, ui_danger(),
                              hover_control_ == HoverControl::RowDelete, surface_bg);
        }
    }
}

void QueueStatusBar::update_hover(tuinator::Point global) {
    int next_row = -1;
    HoverControl next_ctrl = HoverControl::None;

    if (visible_ && bounds_.contains(global)) {
        if (!expanded_) {
            if (tab_bounds().contains(global)) {
                next_ctrl = HoverControl::Tab;
            }
        } else {
            const int local_y = global.y - bounds_.y;
            if (local_y == 0) {
                if (header_clear_bounds().contains(global)) {
                    next_ctrl = HoverControl::HeaderClear;
                } else if (header_pop_bounds().contains(global)) {
                    next_ctrl = HoverControl::HeaderPop;
                } else if (header_toggle_bounds().contains(global)) {
                    next_ctrl = HoverControl::HeaderToggle;
                }
            } else {
                const int vis = local_y - 1;
                if (vis >= 0 && vis < visible_row_count()) {
                    const std::size_t idx = static_cast<std::size_t>(scroll_offset_ + vis);
                    const BoxSpan span = expanded_span(bounds_.width);
                    const tuinator::Rect row{bounds_.x + span.left, bounds_.y + local_y,
                                             span.right - span.left + 1, 1};
                    if (row.contains(global)) {
                        next_row = static_cast<int>(idx);
                        const RowActions actions = compute_row_actions(bounds_.width, local_y);
                        if (to_global(actions.del).contains(global)) {
                            next_ctrl = HoverControl::RowDelete;
                        } else if (to_global(actions.send).contains(global)) {
                            next_ctrl = HoverControl::RowSend;
                        } else if (!(editing_index_.has_value() && *editing_index_ == idx) &&
                                   to_global(actions.pop).contains(global)) {
                            next_ctrl = HoverControl::RowPop;
                        }
                    }
                }
            }
        }
    }

    if (next_row != hovered_row_ || next_ctrl != hover_control_) {
        hovered_row_ = next_row;
        hover_control_ = next_ctrl;
        mark_dirty();
    }
}

void QueueStatusBar::toggle_expanded() {
    set_expanded(!expanded_);
}

bool QueueStatusBar::activate_at(tuinator::Point global) {
    if (!visible_ || !bounds_.contains(global)) {
        return false;
    }
    if (!expanded_) {
        if (tab_bounds().contains(global)) {
            toggle_expanded();
            return true;
        }
        return false;
    }

    const int local_y = global.y - bounds_.y;
    if (local_y == 0) {
        if (header_clear_bounds().contains(global)) {
            if (callbacks_.on_clear_all) {
                callbacks_.on_clear_all();
            }
            return true;
        }
        if (header_pop_bounds().contains(global)) {
            if (callbacks_.on_pop && !items_.empty()) {
                callbacks_.on_pop(0);
            }
            return true;
        }
        if (header_toggle_bounds().contains(global)) {
            toggle_expanded();
            return true;
        }
        return false;
    }

    const int vis = local_y - 1;
    if (vis < 0 || vis >= visible_row_count()) {
        return false;
    }
    const std::size_t idx = static_cast<std::size_t>(scroll_offset_ + vis);
    const RowActions actions = compute_row_actions(bounds_.width, local_y);
    if (to_global(actions.del).contains(global)) {
        if (callbacks_.on_delete) {
            callbacks_.on_delete(idx);
        }
        return true;
    }
    if (to_global(actions.send).contains(global)) {
        if (callbacks_.on_send_now) {
            callbacks_.on_send_now(idx);
        }
        return true;
    }
    if (to_global(actions.pop).contains(global)) {
        if (!(editing_index_.has_value() && *editing_index_ == idx)) {
            if (callbacks_.on_pop) {
                callbacks_.on_pop(idx);
            }
            return true;
        }
    }
    return false;
}

bool QueueStatusBar::handle_event(const tuinator::Event& event) {
    if (!visible_) {
        return false;
    }

    const auto* mouse = std::get_if<tuinator::MouseEvent>(&event);
    if (mouse == nullptr) {
        return false;
    }

    if (mouse->action == tuinator::MouseAction::Move) {
        update_hover(mouse->position);
        return false;
    }

    if (expanded_ && (mouse->action == tuinator::MouseAction::WheelUp ||
                      mouse->action == tuinator::MouseAction::WheelDown)) {
        if (bounds_.contains(mouse->position) && max_scroll_offset() > 0) {
            const int delta = mouse->action == tuinator::MouseAction::WheelUp ? -1 : 1;
            const int next = std::clamp(scroll_offset_ + delta, 0, max_scroll_offset());
            if (next != scroll_offset_) {
                scroll_offset_ = next;
                update_hover(mouse->position);
                mark_dirty();
            }
            return true;
        }
        return false;
    }

    const tuinator::MouseAction action = mouse->action;
    if (action != tuinator::MouseAction::Press && action != tuinator::MouseAction::Click &&
        action != tuinator::MouseAction::Release) {
        return false;
    }
    if (!bounds_.contains(mouse->position)) {
        return false;
    }

    // Check if the click lands on an interactive control without mutating state on Press.
    auto hits_control = [&](tuinator::Point global) {
        if (!expanded_) {
            return tab_bounds().contains(global);
        }
        const int local_y = global.y - bounds_.y;
        if (local_y == 0) {
            return header_clear_bounds().contains(global) || header_pop_bounds().contains(global) ||
                   header_toggle_bounds().contains(global);
        }
        const int vis = local_y - 1;
        if (vis < 0 || vis >= visible_row_count()) {
            return false;
        }
        const RowActions actions = compute_row_actions(bounds_.width, local_y);
        const std::size_t idx = static_cast<std::size_t>(scroll_offset_ + vis);
        const bool is_editing = editing_index_.has_value() && *editing_index_ == idx;
        return to_global(actions.del).contains(global) || to_global(actions.send).contains(global) ||
               (!is_editing && to_global(actions.pop).contains(global));
    };

    if (!hits_control(mouse->position)) {
        return false;
    }

    if (action == tuinator::MouseAction::Press) {
        suppress_release_ = false;
        return true;
    }
    if (action == tuinator::MouseAction::Click) {
        activate_at(mouse->position);
        suppress_release_ = true;
        return true;
    }
    if (!suppress_release_) {
        activate_at(mouse->position);
    }
    suppress_release_ = false;
    return true;
}
