#include "sidebar_section_list.hpp"

#include "ui_anim.hpp"
#include "ui_layout.hpp"
#include "ui_navigation.hpp"
#include "ui_locale.hpp"
#include "ui_theme.hpp"

#include <tuinator/render/text.hpp>

#include <algorithm>
#include <chrono>
#include <unordered_map>
#include <unordered_set>
#include <variant>

namespace {

tuinator::Style section_row_fill() {
    tuinator::Style style;
    style.background_rgb = ui_sidebar_bg();
    return style;
}

tuinator::Rgb active_row_bg() {
    return ui_lerp_rgb(ui_sidebar_bg(), ui_text(), 0.08);
}

tuinator::Rgb active_row_fg() {
    return ui_lerp_rgb(ui_list_active_fg(), ui_session_active_bar(), 0.45);
}

std::vector<SidebarListItem> build_tree_order(std::vector<SidebarListItem> input) {
    if (input.empty()) {
        return {};
    }
    bool any_parent = false;
    std::unordered_set<std::string> ids;
    ids.reserve(input.size());
    for (const SidebarListItem& item : input) {
        ids.insert(item.id);
        if (!item.parent_id.empty()) {
            any_parent = true;
        }
    }
    if (!any_parent) {
        for (SidebarListItem& item : input) {
            item.depth = 0;
            item.tree_prefix.clear();
        }
        return input;
    }

    std::unordered_map<std::string, std::vector<std::size_t>> children_of;
    std::vector<std::size_t> roots;
    std::vector<std::size_t> orphans;
    for (std::size_t i = 0; i < input.size(); ++i) {
        const std::string& pid = input[i].parent_id;
        if (!pid.empty() && pid != input[i].id && ids.count(pid) > 0) {
            children_of[pid].push_back(i);
        } else if (pid.empty()) {
            roots.push_back(i);
        } else {
            orphans.push_back(i);
        }
    }
    roots.insert(roots.end(), orphans.begin(), orphans.end());

    std::vector<SidebarListItem> ordered;
    ordered.reserve(input.size());
    std::unordered_set<std::string> visited;

    std::function<void(std::size_t, int, const std::string&, bool)> visit =
        [&](std::size_t idx, int depth, const std::string& ancestor_prefix, bool is_last) {
            SidebarListItem item = input[idx];
            if (!visited.insert(item.id).second) {
                return;
            }
            item.depth = depth;
            if (depth == 0) {
                item.tree_prefix.clear();
            } else {
                item.tree_prefix = ancestor_prefix + (is_last ? "└─ " : "├─ ");
            }
            ordered.push_back(item);

            auto it = children_of.find(item.id);
            if (it == children_of.end()) {
                return;
            }
            const std::string next_prefix = depth == 0 ? std::string{} : (ancestor_prefix + (is_last ? "   " : "│  "));
            const auto& kids = it->second;
            for (std::size_t k = 0; k < kids.size(); ++k) {
                visit(kids[k], depth + 1, next_prefix, k + 1 == kids.size());
            }
        };

    for (std::size_t i = 0; i < roots.size(); ++i) {
        visit(roots[i], 0, "", i + 1 == roots.size());
    }
    for (std::size_t i = 0; i < input.size(); ++i) {
        if (visited.count(input[i].id) == 0) {
            visit(i, 0, "", true);
        }
    }
    return ordered;
}

std::string status_glyph_for(const SidebarListItem& item, int anim_ms) {
    if (item.status_kind == "running") {
        return ui_braille_spinner_frame(anim_ms, 0);
    }
    if (item.status_kind == "waiting") {
        return "◐";
    }
    if (item.status_kind == "done") {
        return "✓";
    }
    if (item.status_kind == "error") {
        return "×";
    }
    return "●";
}

tuinator::Rgb badge_color_for_kind(const std::string& kind) {
    if (kind == "ok" || kind == "done") {
        return ui_status_ok();
    }
    if (kind == "warn" || kind == "waiting") {
        return ui_status_warn();
    }
    if (kind == "error" || kind == "deny") {
        return ui_danger();
    }
    if (kind == "running") {
        return ui_git_branch_accent();
    }
    if (kind == "idle" || kind == "dim") {
        return ui_status_idle();
    }
    if (kind == "ro") {
        return ui_lerp_rgb(ui_git_branch_accent(), ui_secondary_text(), 0.30);
    }
    if (kind == "rw") {
        return ui_status_warn();
    }
    if (kind == "sh") {
        return ui_lerp_rgb(ui_quick_action_git(), ui_danger(), 0.25);
    }
    return ui_secondary_text();
}

std::vector<std::string> split_sub_lines(const SidebarListItem& item) {
    std::vector<std::string> lines;
    if (!item.expanded || item.sub_text.empty()) {
        return lines;
    }
    std::size_t pos = 0;
    while (pos <= item.sub_text.size() && lines.size() < 2) {
        const std::size_t nl = item.sub_text.find('\n', pos);
        const std::string line =
            item.sub_text.substr(pos, nl == std::string::npos ? std::string::npos : nl - pos);
        if (!line.empty()) {
            lines.push_back(line);
        }
        if (nl == std::string::npos) {
            break;
        }
        pos = nl + 1;
    }
    return lines;
}

std::string format_fixed_badge(const std::string& badge) {
    if (badge.empty()) {
        return {};
    }
    const int w = tuinator::text_display_width(badge);
    if (w == 1) {
        return "  " + badge + " ";
    }
    if (w == 2) {
        return " " + badge + " ";
    }
    return " " + badge + " ";
}

tuinator::Rgb status_color_for(const SidebarListItem& item) {
    if (item.status_kind == "running") {
        return ui_git_branch_accent();
    }
    if (item.status_kind == "waiting" || item.status_kind == "warn") {
        return ui_status_warn();
    }
    if (item.status_kind == "pinned") {
        return ui_accent();
    }
    if (item.status_kind == "done" || item.status_kind == "ok") {
        return ui_status_ok();
    }
    if (item.status_kind == "error" || item.status_kind == "deny") {
        return ui_danger();
    }
    if (item.status_kind == "idle") {
        return ui_status_idle();
    }
    return ui_status_ok();
}

std::string truncate_to_width(const std::string& text, int max_cols) {
    if (max_cols <= 0 || text.empty()) {
        return {};
    }
    if (tuinator::text_display_width(text) <= max_cols) {
        return text;
    }
    if (max_cols == 1) {
        return "…";
    }
    const std::size_t bytes = tuinator::text_byte_length_for_width(text, max_cols - 1);
    return text.substr(0, bytes) + "…";
}

} // namespace

SidebarSectionList::SidebarSectionList(tuinator::Theme theme) : theme_(std::move(theme)) {}

void SidebarSectionList::set_title(std::string title) {
    if (title_ == title) {
        return;
    }
    title_ = std::move(title);
    mark_dirty();
}

void SidebarSectionList::set_count_pattern(std::string pattern) {
    if (count_pattern_ == pattern) {
        return;
    }
    count_pattern_ = std::move(pattern);
    mark_dirty();
}

void SidebarSectionList::set_empty_text(std::string text) {
    if (empty_text_ == text) {
        return;
    }
    empty_text_ = std::move(text);
    mark_dirty();
    mark_layout_dirty();
}

void SidebarSectionList::set_items(std::vector<std::string> items) {
    if (!use_rich_items_ && items_ == items) {
        return;
    }
    use_rich_items_ = false;
    rich_items_.clear();
    items_ = std::move(items);
    if (selected_ >= static_cast<int>(items_.size())) {
        selected_ = items_.empty() ? -1 : 0;
    }
    const int max_scroll =
        (max_visible_rows_ > 0 && static_cast<int>(items_.size()) > max_visible_rows_)
            ? static_cast<int>(items_.size()) - max_visible_rows_
            : 0;
    scroll_offset_ = std::clamp(scroll_offset_, 0, max_scroll);
    mark_dirty();
    mark_layout_dirty();
}

void SidebarSectionList::set_rich_items(std::vector<SidebarListItem> items) {
    std::vector<SidebarListItem> ordered = build_tree_order(std::move(items));
    if (use_rich_items_ && rich_items_ == ordered) {
        return;
    }
    use_rich_items_ = true;
    rich_items_ = std::move(ordered);
    items_.clear();
    items_.reserve(rich_items_.size());
    for (const SidebarListItem& item : rich_items_) {
        items_.push_back(item.id);
    }
    if (selected_ >= static_cast<int>(items_.size())) {
        selected_ = items_.empty() ? -1 : 0;
    }
    const int max_scroll =
        (max_visible_rows_ > 0 && static_cast<int>(items_.size()) > max_visible_rows_)
            ? static_cast<int>(items_.size()) - max_visible_rows_
            : 0;
    scroll_offset_ = std::clamp(scroll_offset_, 0, max_scroll);
    mark_dirty();
    mark_layout_dirty();
}

void SidebarSectionList::set_selected_accent_bar(bool enabled) {
    if (selected_accent_bar_ == enabled) {
        return;
    }
    selected_accent_bar_ = enabled;
    mark_dirty();
}

void SidebarSectionList::set_hide_item_glyph(bool hide) {
    if (hide_item_glyph_ == hide) {
        return;
    }
    hide_item_glyph_ = hide;
    mark_dirty();
}

void SidebarSectionList::set_header_badge(std::string badge, std::string kind) {
    if (header_badge_ == badge && header_badge_kind_ == kind) {
        return;
    }
    header_badge_ = std::move(badge);
    header_badge_kind_ = std::move(kind);
    mark_dirty();
}

void SidebarSectionList::set_heading_override(std::string text) {
    if (heading_override_ == text) {
        return;
    }
    heading_override_ = std::move(text);
    mark_dirty();
}

void SidebarSectionList::set_active_count_override(int count) {
    if (active_count_override_ == count) {
        return;
    }
    active_count_override_ = count;
    mark_dirty();
}

int SidebarSectionList::active_count() const {
    if (active_count_override_ >= 0) {
        return active_count_override_;
    }
    return static_cast<int>(items_.size());
}

void SidebarSectionList::set_total_count_override(int count) {
    if (total_count_override_ == count) {
        return;
    }
    total_count_override_ = count;
    mark_dirty();
}

int SidebarSectionList::total_count() const {
    if (total_count_override_ >= 0) {
        return total_count_override_;
    }
    return static_cast<int>(items_.size());
}

void SidebarSectionList::set_default_collapsed(bool collapsed) {
    if (collapsed_ == collapsed) {
        return;
    }
    collapsed_ = collapsed;
    mark_dirty();
    mark_layout_dirty();
}

void SidebarSectionList::set_hide_when_empty(bool hide) {
    if (hide_when_empty_ == hide) {
        return;
    }
    hide_when_empty_ = hide;
    mark_dirty();
    mark_layout_dirty();
}

void SidebarSectionList::set_max_visible_rows(int rows) {
    rows = std::max(0, rows);
    if (max_visible_rows_ == rows) {
        return;
    }
    max_visible_rows_ = rows;
    const int max_scroll =
        (max_visible_rows_ > 0 && static_cast<int>(items_.size()) > max_visible_rows_)
            ? static_cast<int>(items_.size()) - max_visible_rows_
            : 0;
    scroll_offset_ = std::clamp(scroll_offset_, 0, max_scroll);
    mark_dirty();
    mark_layout_dirty();
}

bool SidebarSectionList::has_running_item() const {
    if (!use_rich_items_) {
        return false;
    }
    for (const SidebarListItem& item : rich_items_) {
        if (item.status_kind == "running") {
            return true;
        }
    }
    return false;
}

void SidebarSectionList::tick(int dt_ms) {
    if (dt_ms <= 0 || !has_running_item()) {
        return;
    }
    anim_ms_ = (anim_ms_ + dt_ms) % 60000;
    mark_dirty();
}

void SidebarSectionList::set_selected_index(int index) {
    if (index < 0 || index >= static_cast<int>(items_.size())) {
        index = -1;
    }
    if (selected_ == index) {
        ensure_index_visible(selected_);
        return;
    }
    selected_ = index;
    ensure_index_visible(selected_);
    mark_dirty();
}

void SidebarSectionList::ensure_index_visible(int index) {
    if (index < 0 || max_visible_rows_ <= 0 || static_cast<int>(items_.size()) <= max_visible_rows_) {
        return;
    }
    const int total = static_cast<int>(items_.size());
    const int max_scroll = std::max(0, total - max_visible_rows_);
    if (index < scroll_offset_) {
        scroll_offset_ = index;
    } else if (index >= scroll_offset_ + max_visible_rows_) {
        scroll_offset_ = index - max_visible_rows_ + 1;
    }
    scroll_offset_ = std::clamp(scroll_offset_, 0, max_scroll);
}

void SidebarSectionList::set_on_item_selected(std::function<void(int)> callback) {
    on_item_selected_ = std::move(callback);
}

void SidebarSectionList::set_on_item_double_clicked(std::function<void(int)> callback) {
    on_item_double_clicked_ = std::move(callback);
}

void SidebarSectionList::set_on_item_cycle(std::function<void(int, int)> callback) {
    on_item_cycle_ = std::move(callback);
}

void SidebarSectionList::set_on_item_toggle(std::function<void(int)> callback) {
    on_item_toggle_ = std::move(callback);
}

void SidebarSectionList::set_on_item_activate(std::function<void(int)> callback) {
    on_item_activate_ = std::move(callback);
}

void SidebarSectionList::set_on_item_key(std::function<bool(int, const tuinator::KeyPress&)> callback) {
    on_item_key_ = std::move(callback);
}

std::string SidebarSectionList::heading() const {
    if (!heading_override_.empty()) {
        return heading_override_;
    }
    if (items_.empty() || count_pattern_.empty()) {
        return title_;
    }
    return ui_format(count_pattern_, "count", std::to_string(items_.size()));
}

tuinator::Size SidebarSectionList::preferred_size() const {
    if (items_.empty() || collapsed_) {
        return {12, 1};
    }
    const int total = static_cast<int>(items_.size());
    const int visible_items = (max_visible_rows_ > 0) ? std::min(total, max_visible_rows_) : total;
    int rows = 1 + visible_items;
    if (use_rich_items_) {
        const int max_scroll = std::max(0, total - visible_items);
        const int start_idx = std::clamp(scroll_offset_, 0, max_scroll);
        const int end_idx = std::min(total, start_idx + visible_items);
        for (int i = start_idx; i < end_idx && static_cast<std::size_t>(i) < rich_items_.size(); ++i) {
            rows += static_cast<int>(split_sub_lines(rich_items_[static_cast<std::size_t>(i)]).size());
        }
    }
    return {12, rows};
}

void SidebarSectionList::layout(tuinator::Rect bounds) {
    bounds_ = bounds;
}

void SidebarSectionList::paint(tuinator::PaintContext& ctx) const {
    if (bounds_.width <= 0 || bounds_.height <= 0) {
        return;
    }

    ui_fill_widget_bounds(ctx, *this, ui_sidebar_bg());

    const int pad = kUiPadX;
    tuinator::Style heading_style;
    heading_style.bold = true;
    heading_style.foreground_rgb = ui_section_heading();
    heading_style = ui_resolve_sidebar_text(ctx, *this, heading_style);
    tuinator::Style muted = ui_resolve_sidebar_text(ctx, *this, ui_secondary_style(theme_));
    tuinator::Style label = ui_resolve_sidebar_text(ctx, *this, theme_.label);

    ctx.canvas.fill_rect({0, 0, bounds_.width, 1}, ' ', section_row_fill());
    const int right_edge = bounds_.width - pad;
    int badge_reserve = 0;
    if (!header_badge_.empty()) {
        const int bw = tuinator::text_display_width(header_badge_);
        const int bx = std::max(pad, right_edge - bw);
        tuinator::Style bstyle;
        bstyle.foreground_rgb = badge_color_for_kind(header_badge_kind_);
        bstyle.background_rgb = ui_sidebar_bg();
        bstyle = ui_resolve_panel_text(bstyle, ui_sidebar_bg());
        ctx.canvas.draw_text({bx, 0}, header_badge_, bstyle);
        badge_reserve = bw + 1;
    }
    if (items_.empty()) {
        const std::string empty_heading = heading_override_.empty() ? title_ : heading_override_;
        const int max_w = std::max(0, bounds_.width - pad * 2 - badge_reserve);
        ctx.canvas.draw_text({pad, 0}, truncate_to_width(empty_heading, max_w), heading_style);
        if (bounds_.height > 1) {
            ctx.canvas.fill_rect({0, 1, bounds_.width, bounds_.height - 1}, ' ', section_row_fill());
        }
        return;
    }
    const char* chevron = collapsed_ ? "▸" : "▾";
    ctx.canvas.draw_text({pad, 0}, chevron, muted);
    const int title_x = pad + tuinator::text_display_width(chevron) + 1;
    const std::string shown = (!heading_override_.empty() || !collapsed_) ? heading() : title_;
    if (collapsed_ && header_badge_.empty()) {
        const std::string count = std::to_string(items_.size());
        const int count_w = tuinator::text_display_width(count);
        const int count_x = std::max(title_x, right_edge - count_w);
        const int title_max = std::max(0, count_x - title_x - 1);
        ctx.canvas.draw_text({title_x, 0}, truncate_to_width(shown, title_max), heading_style);
        ctx.canvas.draw_text({count_x, 0}, count, muted);
        if (bounds_.height > 1) {
            ctx.canvas.fill_rect({0, 1, bounds_.width, bounds_.height - 1}, ' ', section_row_fill());
        }
        return;
    }
    const int title_max = std::max(0, right_edge - title_x - badge_reserve);
    const std::string heading_draw = badge_reserve > 0 ? truncate_to_width(shown, title_max) : shown;
    ctx.canvas.draw_text({title_x, 0}, heading_draw, heading_style);
    if (collapsed_) {
        if (bounds_.height > 1) {
            ctx.canvas.fill_rect({0, 1, bounds_.width, bounds_.height - 1}, ' ', section_row_fill());
        }
        return;
    }

    const int total_items = static_cast<int>(items_.size());
    const bool scrollable = max_visible_rows_ > 0 && total_items > max_visible_rows_;
    const int visible_rows = std::min(std::max(0, bounds_.height - 1),
                                      max_visible_rows_ > 0 ? max_visible_rows_ : total_items);
    const int max_scroll = scrollable ? (total_items - visible_rows) : 0;
    const int start_idx = std::clamp(scroll_offset_, 0, max_scroll);
    const int end_idx = std::min(total_items, start_idx + visible_rows);

    int y = 1;
    for (int idx = start_idx; idx < end_idx && y < bounds_.height; ++idx, ++y) {
        const std::size_t i = static_cast<std::size_t>(idx);
        const bool chosen = selected_ == idx;
        const tuinator::Rgb row_bg = chosen ? active_row_bg() : ui_sidebar_bg();
        tuinator::Style row_fill = section_row_fill();
        row_fill.background_rgb = row_bg;
        ctx.canvas.fill_rect({0, y, bounds_.width, 1}, ' ', row_fill);

        if (chosen && (selected_accent_bar_ || is_focused())) {
            tuinator::Style bar;
            bar.foreground_rgb = ui_session_active_bar();
            bar.background_rgb = row_bg;
            bar.bold = true;
            ctx.canvas.draw_text({0, y}, "▎", bar);
        }

        const int content_right = scrollable ? std::max(pad, bounds_.width - 1) : bounds_.width;

        if (!use_rich_items_ || i >= rich_items_.size()) {
            tuinator::Style row_label = label;
            if (chosen) {
                row_label.background_rgb = row_bg;
                row_label.foreground_rgb = active_row_fg();
                row_label.bold = true;
            }
            tuinator::Style dot = muted;
            dot.foreground_rgb = chosen ? active_row_fg() : ui_status_ok();
            if (chosen) {
                dot.background_rgb = row_bg;
                dot.bold = true;
            }
            dot = ui_resolve_sidebar_text(ctx, *this, dot);
            ctx.canvas.draw_text({pad, y}, "●", dot);
            const int name_x = pad + tuinator::text_display_width("●") + 1;
            const int max_cols = std::max(0, content_right - name_x - pad);
            const std::size_t bytes = tuinator::text_byte_length_for_width(items_[i], max_cols);
            if (bytes > 0) {
                ctx.canvas.draw_text({name_x, y}, items_[i].substr(0, bytes), row_label);
            }
        } else {
            const SidebarListItem& item = rich_items_[i];
            const int item_right = content_right - pad;
            int status_x = item_right;
            if (!item.status_text.empty()) {
                const int status_w = tuinator::text_display_width(item.status_text);
                status_x = std::max(pad, item_right - status_w);
                tuinator::Style status_style;
                status_style.foreground_rgb = status_color_for(item);
                status_style.background_rgb = row_bg;
                if (item.status_kind == "running" || item.status_kind == "waiting") {
                    status_style.bold = true;
                }
                status_style = ui_resolve_panel_text(status_style, row_bg);
                ctx.canvas.draw_text({status_x, y}, item.status_text, status_style);
            }

            int right_content_x = status_x;
            if (!item.badge_text.empty()) {
                const std::string chip = format_fixed_badge(item.badge_text);
                const int chip_w = tuinator::text_display_width(chip);
                const int chip_x = std::max(pad, status_x - 1 - chip_w);
                if (chip_x > pad + 1) {
                    const tuinator::Rgb badge_fg =
                        badge_color_for_kind(item.badge_kind.empty() ? (item.dimmed ? "dim" : item.status_kind)
                                                                     : item.badge_kind);
                    const double tint = item.dimmed ? 0.10 : 0.14;
                    const tuinator::Rgb chip_bg = ui_lerp_rgb(row_bg, badge_fg, tint);
                    tuinator::Style chip_style;
                    chip_style.foreground_rgb = badge_fg;
                    chip_style.background_rgb = chip_bg;
                    if (!item.dimmed && (item.badge_kind == "deny" || item.badge_kind == "warn")) {
                        chip_style.bold = true;
                    }
                    chip_style = ui_resolve_panel_text(chip_style, chip_bg);
                    ctx.canvas.draw_text({chip_x, y}, chip, chip_style);
                    right_content_x = chip_x;
                }
            }

            int cursor_x = pad;
            if (!item.tree_prefix.empty()) {
                tuinator::Style tree_style;
                tree_style.foreground_rgb = ui_secondary_text();
                tree_style.background_rgb = row_bg;
                tree_style = ui_resolve_panel_text(tree_style, row_bg);
                ctx.canvas.draw_text({cursor_x, y}, item.tree_prefix, tree_style);
                cursor_x += tuinator::text_display_width(item.tree_prefix);
            }

            if (!hide_item_glyph_) {
                const std::string glyph = status_glyph_for(item, anim_ms_);
                tuinator::Style glyph_style;
                glyph_style.foreground_rgb = status_color_for(item);
                glyph_style.background_rgb = row_bg;
                if (item.status_kind == "idle" && !chosen) {
                    glyph_style.foreground_rgb = ui_status_ok();
                }
                glyph_style = ui_resolve_panel_text(glyph_style, row_bg);
                if (cursor_x < right_content_x) {
                    ctx.canvas.draw_text({cursor_x, y}, glyph, glyph_style);
                    cursor_x += tuinator::text_display_width(glyph) + 1;
                }
            } else {
                cursor_x += 2;
            }

            const std::string& display_name = item.label.empty() ? item.id : item.label;
            const int gap = (right_content_x < item_right) ? 1 : 0;
            const int name_max = std::max(0, right_content_x - gap - cursor_x);
            const std::string clipped = truncate_to_width(display_name, name_max);
            if (!clipped.empty()) {
                tuinator::Style row_label = theme_.label;
                row_label.background_rgb = row_bg;
                if (item.dimmed) {
                    row_label.foreground_rgb = ui_status_idle();
                } else if (item.status_kind == "pinned") {
                    row_label.foreground_rgb = ui_accent();
                } else if (item.status_kind == "deny") {
                    row_label.foreground_rgb = ui_lerp_rgb(ui_text(), ui_danger(), 0.45);
                } else {
                    row_label.foreground_rgb = chosen ? active_row_fg() : ui_text();
                }
                if (chosen) {
                    row_label.bold = true;
                }
                row_label = ui_resolve_panel_text(row_label, row_bg);
                ctx.canvas.draw_text({cursor_x, y}, clipped, row_label);
            }

            const std::vector<std::string> sub_lines = split_sub_lines(item);
            for (const std::string& sub : sub_lines) {
                if (y + 1 >= bounds_.height) {
                    break;
                }
                ++y;
                ctx.canvas.fill_rect({0, y, bounds_.width, 1}, ' ', row_fill);
                if (chosen && (selected_accent_bar_ || is_focused())) {
                    tuinator::Style bar;
                    bar.foreground_rgb = ui_session_active_bar();
                    bar.background_rgb = row_bg;
                    bar.bold = true;
                    ctx.canvas.draw_text({0, y}, "▎", bar);
                }
                tuinator::Style sub_style;
                sub_style.foreground_rgb = ui_secondary_text();
                sub_style.background_rgb = row_bg;
                sub_style = ui_resolve_panel_text(sub_style, row_bg);
                const int sub_max = std::max(0, content_right - pad - cursor_x);
                ctx.canvas.draw_text({cursor_x, y}, truncate_to_width(sub, sub_max), sub_style);
            }
        }

        if (scrollable && bounds_.width >= 2) {
            const int bar_x = bounds_.width - 1;
            const int track_len = std::max(1, visible_rows);
            const int thumb_len = std::max(1, (visible_rows * visible_rows + total_items - 1) / total_items);
            const int thumb_max = std::max(0, track_len - thumb_len);
            const int thumb_pos = (max_scroll > 0) ? (start_idx * thumb_max) / max_scroll : 0;
            const int rel = y - 1;
            const bool is_thumb = rel >= thumb_pos && rel < thumb_pos + thumb_len;
            tuinator::Style sb;
            sb.background_rgb = row_bg;
            sb.foreground_rgb = is_thumb ? ui_secondary_text() : ui_border_chrome();
            ctx.canvas.draw_text({bar_x, y}, is_thumb ? "┃" : "│", sb);
        }
    }
}

bool SidebarSectionList::handle_event(const tuinator::Event& event) {
    if (const auto* key = std::get_if<tuinator::KeyPress>(&event)) {
        if (items_.empty() || collapsed_) {
            return false;
        }
        const int total = static_cast<int>(items_.size());
        const int page = (max_visible_rows_ > 0) ? max_visible_rows_ : std::max(1, bounds_.height - 1);
        auto move_to = [&](int next) {
            next = std::clamp(next, 0, total - 1);
            set_selected_index(next);
            if (on_item_selected_) {
                on_item_selected_(selected_);
            }
            mark_dirty();
            return true;
        };
        const int cur = selected_ >= 0 ? selected_ : 0;
        if (key->key == tuinator::Key::Down || ui_key_plain_char(*key, 'j')) {
            return move_to(selected_ < 0 ? 0 : cur + 1);
        }
        if (key->key == tuinator::Key::Up || ui_key_plain_char(*key, 'k')) {
            return move_to(selected_ < 0 ? total - 1 : cur - 1);
        }
        if (key->key == tuinator::Key::PageDown || ui_key_ctrl_char(*key, 'd')) {
            return move_to(cur + page);
        }
        if (key->key == tuinator::Key::PageUp || ui_key_ctrl_char(*key, 'u')) {
            return move_to(cur - page);
        }
        if (key->key == tuinator::Key::Home || ui_key_plain_char(*key, 'g')) {
            return move_to(0);
        }
        if (key->key == tuinator::Key::End || ui_key_plain_char(*key, 'G')) {
            return move_to(total - 1);
        }
        if (key->key == tuinator::Key::Enter) {
            if (selected_ >= 0 && on_item_activate_) {
                on_item_activate_(selected_);
                return true;
            }
            if (selected_ >= 0 && on_item_cycle_) {
                on_item_cycle_(selected_, key->shift ? -1 : 1);
                return true;
            }
            if (selected_ >= 0 && on_item_double_clicked_) {
                on_item_double_clicked_(selected_);
                return true;
            }
            return false;
        }
        if (on_item_toggle_ && selected_ >= 0 && ui_key_plain_char(*key, ' ')) {
            on_item_toggle_(selected_);
            return true;
        }
        if (on_item_cycle_ && selected_ >= 0) {
            if (key->key == tuinator::Key::Right || ui_key_plain_char(*key, 'l')) {
                on_item_cycle_(selected_, 1);
                return true;
            }
            if (key->key == tuinator::Key::Left || ui_key_plain_char(*key, 'h')) {
                on_item_cycle_(selected_, -1);
                return true;
            }
        }
        if (on_item_key_ && selected_ >= 0 && on_item_key_(selected_, *key)) {
            return true;
        }
        return false;
    }

    const auto* mouse = std::get_if<tuinator::MouseEvent>(&event);
    if (mouse == nullptr || !bounds_.contains(mouse->position)) {
        return false;
    }
    if (!collapsed_ && max_visible_rows_ > 0 && static_cast<int>(items_.size()) > max_visible_rows_ &&
        (mouse->action == tuinator::MouseAction::WheelUp || mouse->action == tuinator::MouseAction::WheelDown)) {
        const int max_scroll = static_cast<int>(items_.size()) - max_visible_rows_;
        const int delta = mouse->action == tuinator::MouseAction::WheelUp ? -3 : 3;
        const int next = std::clamp(scroll_offset_ + delta, 0, max_scroll);
        if (next != scroll_offset_) {
            scroll_offset_ = next;
            mark_dirty();
        }
        return true;
    }
    if (mouse->button != tuinator::MouseButton::Left) {
        return false;
    }
    const int local_y = mouse->position.y - bounds_.y;
    if (items_.empty()) {
        return true;
    }
    const bool activation = mouse->action == tuinator::MouseAction::Release || mouse->action == tuinator::MouseAction::Click;
    if (activation && local_y == 0) {
        const auto now = std::chrono::steady_clock::now();
        const bool twice = last_click_index_ == -1 && now - last_click_at_ < std::chrono::milliseconds(600);
        last_click_index_ = -1;
        last_click_at_ = now;
        collapsed_ = !collapsed_;
        mark_dirty();
        mark_layout_dirty();
        if (twice && on_item_double_clicked_ && !items_.empty()) {
            const int index = selected_ >= 0 ? selected_ : 0;
            on_item_double_clicked_(index);
        }
        return true;
    }
    const int total_items = static_cast<int>(items_.size());
    const bool scrollable = max_visible_rows_ > 0 && total_items > max_visible_rows_;
    const int visible_rows = (max_visible_rows_ > 0) ? std::min(total_items, max_visible_rows_) : total_items;
    const int max_scroll = scrollable ? (total_items - visible_rows) : 0;
    const int start_idx = std::clamp(scroll_offset_, 0, max_scroll);
    const int end_idx = std::min(total_items, start_idx + visible_rows);
    if (activation && !collapsed_ && local_y >= 1) {
        int cur_y = 1;
        int hit_index = -1;
        bool on_header_row = false;
        for (int idx = start_idx; idx < end_idx; ++idx) {
            const int sub_count =
                (use_rich_items_ && static_cast<std::size_t>(idx) < rich_items_.size())
                    ? static_cast<int>(split_sub_lines(rich_items_[static_cast<std::size_t>(idx)]).size())
                    : 0;
            if (local_y == cur_y) {
                hit_index = idx;
                on_header_row = true;
                break;
            }
            if (local_y > cur_y && local_y <= cur_y + sub_count) {
                hit_index = idx;
                on_header_row = false;
                break;
            }
            cur_y += 1 + sub_count;
        }
        if (hit_index >= 0 && hit_index < total_items) {
            const int content_right = scrollable ? std::max(kUiPadX, bounds_.width - 1) : bounds_.width;
            const int local_x = mouse->position.x - bounds_.x;
            const bool clicked_dot =
                on_header_row && on_item_toggle_ &&
                local_x >= content_right - kUiPadX - 2 && local_x < content_right;
            const auto now = std::chrono::steady_clock::now();
            const bool twice = hit_index == last_click_index_ && now - last_click_at_ < std::chrono::milliseconds(600);
            last_click_index_ = hit_index;
            last_click_at_ = now;
            set_selected_index(hit_index);
            if (on_item_selected_) {
                on_item_selected_(selected_);
            }
            if (clicked_dot) {
                on_item_toggle_(hit_index);
                return true;
            }
            if (twice && on_item_double_clicked_) {
                on_item_double_clicked_(hit_index);
            }
        }
    }
    return true;
}
