#include "sidebar_capabilities_section.hpp"

#include "mcp_server_list.hpp"
#include "sidebar_section_list.hpp"
#include "ui_layout.hpp"
#include "ui_locale.hpp"
#include "ui_theme.hpp"

#include <tuinator/render/text.hpp>

#include <algorithm>
#include <variant>

namespace {

tuinator::Style row_fill_style() {
    tuinator::Style style;
    style.background_rgb = ui_sidebar_bg();
    return style;
}

constexpr int kIndentCols = 2;

bool is_child_visible(const tuinator::Widget* child) {
    if (child == nullptr) {
        return false;
    }
    if (const auto* list = dynamic_cast<const SidebarSectionList*>(child)) {
        if (list->hidden_when_empty() && list->items().empty()) {
            return false;
        }
    }
    return true;
}

} // namespace

SidebarCapabilitiesSection::SidebarCapabilitiesSection(tuinator::Theme theme) : theme_(std::move(theme)) {}

void SidebarCapabilitiesSection::set_title(std::string title) {
    if (title_ == title) {
        return;
    }
    title_ = std::move(title);
    mark_dirty();
}

void SidebarCapabilitiesSection::set_count_pattern(std::string pattern) {
    if (count_pattern_ == pattern) {
        return;
    }
    count_pattern_ = std::move(pattern);
    mark_dirty();
}

void SidebarCapabilitiesSection::add_subsection(std::unique_ptr<tuinator::Widget> child) {
    if (!child) {
        return;
    }
    children_.push_back(std::move(child));
    mark_dirty();
    mark_layout_dirty();
}

void SidebarCapabilitiesSection::set_collapsed(bool collapsed) {
    if (collapsed_ == collapsed) {
        return;
    }
    collapsed_ = collapsed;
    mark_dirty();
    mark_layout_dirty();
}

int SidebarCapabilitiesSection::total_count() const {
    int total = 0;
    for (const auto& child : children_) {
        if (const auto* list = dynamic_cast<const SidebarSectionList*>(child.get())) {
            total += list->active_count();
        } else if (const auto* mcp = dynamic_cast<const McpServerList*>(child.get())) {
            total += mcp->count();
        }
    }
    return total;
}

int SidebarCapabilitiesSection::full_total_count() const {
    int total = 0;
    for (const auto& child : children_) {
        if (const auto* list = dynamic_cast<const SidebarSectionList*>(child.get())) {
            total += list->total_count();
        } else if (const auto* mcp = dynamic_cast<const McpServerList*>(child.get())) {
            total += mcp->count();
        }
    }
    return total;
}

std::string SidebarCapabilitiesSection::heading() const {
    const int active = total_count();
    const int total = full_total_count();
    if (total <= 0 || count_pattern_.empty()) {
        return title_;
    }
    const std::string count_str =
        (active < total) ? (std::to_string(active) + "/" + std::to_string(total)) : std::to_string(active);
    return ui_format(count_pattern_, "count", count_str);
}

tuinator::Size SidebarCapabilitiesSection::preferred_size() const {
    if (collapsed_) {
        return {12, 1};
    }
    int height = 1;
    for (const auto& child : children_) {
        if (!is_child_visible(child.get())) {
            continue;
        }
        height += std::max(1, child->preferred_size().height);
    }
    return {12, height};
}

void SidebarCapabilitiesSection::layout(tuinator::Rect bounds) {
    bounds_ = bounds;
    if (collapsed_) {
        for (const auto& child : children_) {
            child->layout({bounds.x, bounds.y, 0, 0});
        }
        return;
    }
    int y = bounds.y + 1;
    const int child_x = bounds.x + std::min(kIndentCols, std::max(0, bounds.width));
    const int child_w = std::max(0, bounds.width - (child_x - bounds.x));
    for (const auto& child : children_) {
        if (!is_child_visible(child.get())) {
            child->layout({child_x, y, 0, 0});
            continue;
        }
        const int h = std::max(1, child->preferred_size().height);
        child->layout({child_x, y, child_w, h});
        y += h;
    }
}

void SidebarCapabilitiesSection::paint(tuinator::PaintContext& ctx) const {
    if (bounds_.width <= 0 || bounds_.height <= 0) {
        return;
    }

    ui_fill_widget_bounds(ctx, *this, ui_sidebar_bg());
    ctx.canvas.fill_rect({0, 0, bounds_.width, 1}, ' ', row_fill_style());

    const int pad = kUiPadX;
    tuinator::Style heading_style;
    heading_style.bold = true;
    heading_style.foreground_rgb = ui_section_heading();
    heading_style = ui_resolve_sidebar_text(ctx, *this, heading_style);
    tuinator::Style muted = ui_resolve_sidebar_text(ctx, *this, ui_secondary_style(theme_));

    const char* chevron = collapsed_ ? "▸" : "▾";
    ctx.canvas.draw_text({pad, 0}, chevron, muted);
    const int title_x = pad + tuinator::text_display_width(chevron) + 1;
    const std::string shown = collapsed_ ? title_ : heading();
    const int active = total_count();
    const int total = full_total_count();
    const std::string count_str =
        total <= 0 ? std::string{}
                   : ((active < total) ? (std::to_string(active) + "/" + std::to_string(total))
                                       : std::to_string(active));
    const int right_reserve = (collapsed_ && !count_str.empty()) ? (tuinator::text_display_width(count_str) + 1) : 0;
    const int title_max = std::max(0, bounds_.width - title_x - pad - right_reserve);
    const std::size_t bytes = tuinator::text_byte_length_for_width(shown, title_max);
    if (bytes > 0) {
        ctx.canvas.draw_text({title_x, 0}, shown.substr(0, bytes), heading_style);
    }
    if (collapsed_ && !count_str.empty()) {
        const int count_w = tuinator::text_display_width(count_str);
        ctx.canvas.draw_text({std::max(title_x, bounds_.width - pad - count_w), 0}, count_str, muted);
    }

    if (collapsed_) {
        return;
    }
    for (const auto& child : children_) {
        if (!is_child_visible(child.get())) {
            continue;
        }
        const tuinator::Rect cb = child->bounds();
        if (cb.width <= 0 || cb.height <= 0) {
            continue;
        }
        const tuinator::Rect local{cb.x - bounds_.x, cb.y - bounds_.y, cb.width, cb.height};
        ctx.with_clip(local, [&](tuinator::PaintContext& child_ctx) { child->paint(child_ctx); });
    }
}

tuinator::Widget* SidebarCapabilitiesSection::hit_test(tuinator::Point point) {
    if (!bounds_.contains(point)) {
        return nullptr;
    }
    if (point.y == bounds_.y) {
        return this;
    }
    if (!collapsed_) {
        for (const auto& child : children_) {
            if (!is_child_visible(child.get())) {
                continue;
            }
            if (tuinator::Widget* hit = child->hit_test(point)) {
                return hit;
            }
        }
    }
    return this;
}

tuinator::Widget* SidebarCapabilitiesSection::hit_test_focusable(tuinator::Point point) {
    if (collapsed_ || !bounds_.contains(point)) {
        return nullptr;
    }
    for (const auto& child : children_) {
        if (!is_child_visible(child.get())) {
            continue;
        }
        if (tuinator::Widget* hit = child->hit_test_focusable(point)) {
            return hit;
        }
    }
    return nullptr;
}

void SidebarCapabilitiesSection::collect_focusable(std::vector<tuinator::Widget*>& out) {
    if (collapsed_) {
        return;
    }
    for (const auto& child : children_) {
        if (!is_child_visible(child.get())) {
            continue;
        }
        child->collect_focusable(out);
    }
}

bool SidebarCapabilitiesSection::handle_event(const tuinator::Event& event) {
    if (std::holds_alternative<tuinator::KeyPress>(event)) {
        if (!collapsed_) {
            for (const auto& child : children_) {
                if ((child->is_focused() || child->has_focused_descendant()) && child->handle_event(event)) {
                    return true;
                }
            }
        }
        return false;
    }
    const auto* mouse = std::get_if<tuinator::MouseEvent>(&event);
    if (mouse == nullptr || !bounds_.contains(mouse->position)) {
        return false;
    }
    if (mouse->action == tuinator::MouseAction::WheelUp || mouse->action == tuinator::MouseAction::WheelDown) {
        if (!collapsed_) {
            for (const auto& child : children_) {
                if (child->bounds().contains(mouse->position) && child->handle_event(event)) {
                    return true;
                }
            }
        }
        return false;
    }
    if (mouse->button != tuinator::MouseButton::Left) {
        return false;
    }
    const bool activation =
        mouse->action == tuinator::MouseAction::Release || mouse->action == tuinator::MouseAction::Click;
    if (mouse->position.y == bounds_.y) {
        if (activation) {
            set_collapsed(!collapsed_);
        }
        return true;
    }
    if (!collapsed_) {
        for (const auto& child : children_) {
            if (child->bounds().contains(mouse->position)) {
                return child->handle_event(event);
            }
        }
    }
    return true;
}

void SidebarCapabilitiesSection::for_each_child(const std::function<void(tuinator::Widget*)>& visitor) {
    for (const auto& child : children_) {
        visitor(child.get());
    }
}

void SidebarCapabilitiesSection::for_each_child(const std::function<void(const tuinator::Widget*)>& visitor) const {
    for (const auto& child : children_) {
        visitor(child.get());
    }
}

void SidebarCapabilitiesSection::for_each_descendant(const std::function<void(tuinator::Widget*)>& visitor) {
    visitor(this);
    for (const auto& child : children_) {
        child->for_each_descendant(visitor);
    }
}

void SidebarCapabilitiesSection::for_each_descendant(
    const std::function<void(const tuinator::Widget*)>& visitor) const {
    visitor(this);
    for (const auto& child : children_) {
        static_cast<const tuinator::Widget*>(child.get())->for_each_descendant(visitor);
    }
}
