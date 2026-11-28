#include "sidebar_section_list.hpp"

#include "ui_layout.hpp"
#include "ui_locale.hpp"
#include "ui_theme.hpp"

#include <tuinator/render/text.hpp>

#include <chrono>
#include <variant>

namespace {

tuinator::Style section_row_fill() {
    tuinator::Style style;
    style.background_rgb = ui_sidebar_bg();
    return style;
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
    if (items_ == items) {
        return;
    }
    items_ = std::move(items);
    if (selected_ >= static_cast<int>(items_.size())) {
        selected_ = items_.empty() ? -1 : 0;
    }
    mark_dirty();
    mark_layout_dirty();
}

void SidebarSectionList::set_selected_index(int index) {
    if (index < 0 || index >= static_cast<int>(items_.size())) {
        index = -1;
    }
    if (selected_ == index) {
        return;
    }
    selected_ = index;
    mark_dirty();
}

void SidebarSectionList::set_on_item_selected(std::function<void(int)> callback) {
    on_item_selected_ = std::move(callback);
}

void SidebarSectionList::set_on_item_double_clicked(std::function<void(int)> callback) {
    on_item_double_clicked_ = std::move(callback);
}

std::string SidebarSectionList::heading() const {
    if (items_.empty() || count_pattern_.empty()) {
        return title_;
    }
    return ui_format(count_pattern_, "count", std::to_string(items_.size()));
}

tuinator::Size SidebarSectionList::preferred_size() const {
    if (items_.empty() || collapsed_) {
        return {12, 1};
    }
    return {12, 1 + static_cast<int>(items_.size())};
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
    if (items_.empty()) {
        ctx.canvas.draw_text({pad, 0}, title_, heading_style);
        if (bounds_.height > 1) {
            ctx.canvas.fill_rect({0, 1, bounds_.width, bounds_.height - 1}, ' ', section_row_fill());
        }
        return;
    }
    const char* chevron = collapsed_ ? "▸" : "▾";
    tuinator::Style chevron_style = muted;
    ctx.canvas.draw_text({pad, 0}, chevron, chevron_style);
    const int title_x = pad + tuinator::text_display_width(chevron) + 1;
    const std::string shown = collapsed_ ? title_ : heading();
    ctx.canvas.draw_text({title_x, 0}, shown, heading_style);
    if (collapsed_) {
        const std::string count = std::to_string(items_.size());
        const int count_w = tuinator::text_display_width(count);
        const int count_x = std::max(title_x, bounds_.width - pad - count_w);
        ctx.canvas.draw_text({count_x, 0}, count, muted);
        if (bounds_.height > 1) {
            ctx.canvas.fill_rect({0, 1, bounds_.width, bounds_.height - 1}, ' ', section_row_fill());
        }
        return;
    }

    int y = 1;
    for (const std::string& name : items_) {
        if (y >= bounds_.height) {
            break;
        }
        const bool chosen = selected_ == y - 1;
        tuinator::Style row_fill = section_row_fill();
        tuinator::Style row_label = label;
        if (chosen) {
            row_fill.background_rgb = ui_list_active_bg();
            row_label.background_rgb = ui_list_active_bg();
            row_label.foreground_rgb = ui_list_active_fg();
        }
        ctx.canvas.fill_rect({0, y, bounds_.width, 1}, ' ', row_fill);
        tuinator::Style dot = muted;
        dot.foreground_rgb = chosen ? ui_list_active_fg() : ui_status_ok();
        if (chosen) {
            dot.background_rgb = ui_list_active_bg();
        }
        dot = ui_resolve_sidebar_text(ctx, *this, dot);
        ctx.canvas.draw_text({pad, y}, "●", dot);
        const int name_x = pad + tuinator::text_display_width("●") + 1;
        const int max_cols = std::max(0, bounds_.width - name_x - pad);
        const std::size_t bytes = tuinator::text_byte_length_for_width(name, max_cols);
        if (bytes > 0) {
            ctx.canvas.draw_text({name_x, y}, name.substr(0, bytes), row_label);
        }
        ++y;
    }
}

bool SidebarSectionList::handle_event(const tuinator::Event& event) {
    const auto* mouse = std::get_if<tuinator::MouseEvent>(&event);
    if (mouse == nullptr || mouse->button != tuinator::MouseButton::Left || !bounds_.contains(mouse->position)) {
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
    if (activation && !collapsed_ && local_y >= 1 && local_y <= static_cast<int>(items_.size())) {
        const int index = local_y - 1;
        const auto now = std::chrono::steady_clock::now();
        const bool twice = index == last_click_index_ && now - last_click_at_ < std::chrono::milliseconds(600);
        last_click_index_ = index;
        last_click_at_ = now;
        set_selected_index(index);
        if (on_item_selected_) {
            on_item_selected_(selected_);
        }
        if (twice && on_item_double_clicked_) {
            on_item_double_clicked_(index);
        }
    }
    return true;
}
