#include "sidebar_kv_row.hpp"

#include "ui_layout.hpp"
#include "ui_theme.hpp"

#include <tuinator/render/text.hpp>

#include <variant>

SidebarKvRow::SidebarKvRow(tuinator::Theme theme, std::string title)
    : theme_(std::move(theme)), title_(std::move(title)) {}

void SidebarKvRow::set_title(std::string title) {
    if (title_ == title) {
        return;
    }
    title_ = std::move(title);
    mark_dirty();
    mark_layout_dirty();
}

void SidebarKvRow::set_empty_value(std::string text) {
    if (empty_value_ == text) {
        return;
    }
    empty_value_ = std::move(text);
    mark_dirty();
    mark_layout_dirty();
}

void SidebarKvRow::set_detail(std::string detail) {
    if (detail_ == detail) {
        return;
    }
    detail_ = std::move(detail);
    mark_dirty();
    mark_layout_dirty();
}

void SidebarKvRow::set_collapse_when_empty(bool collapse) {
    if (collapse_when_empty_ == collapse) {
        return;
    }
    collapse_when_empty_ = collapse;
    mark_dirty();
    mark_layout_dirty();
}

bool SidebarKvRow::is_folded() const {
    if (user_collapsed_) {
        return true;
    }
    if (opened_while_empty_) {
        return false;
    }
    return collapse_when_empty_ && detail_.empty();
}

int SidebarKvRow::entry_count() const {
    if (detail_.empty()) {
        return 0;
    }
    int count = 0;
    std::size_t start = 0;
    while (start <= detail_.size()) {
        const std::size_t end = detail_.find('\n', start);
        const std::size_t line_end = end == std::string::npos ? detail_.size() : end;
        if (line_end > start) {
            int pieces = 1;
            for (std::size_t pos = start; (pos = detail_.find(" · ", pos)) != std::string::npos && pos < line_end;) {
                ++pieces;
                pos += 3;
            }
            count += pieces;
        }
        if (end == std::string::npos) {
            break;
        }
        start = end + 1;
    }
    return count;
}

tuinator::Size SidebarKvRow::preferred_size() const {
    if (entry_count() == 0 || is_folded()) {
        return {12, 1};
    }
    int detail_lines = 0;
    if (detail_.empty()) {
        detail_lines = 1;
    } else {
        detail_lines = 1;
        for (char ch : detail_) {
            if (ch == '\n') {
                ++detail_lines;
            }
        }
    }
    return {12, 1 + detail_lines};
}

void SidebarKvRow::layout(tuinator::Rect bounds) {
    bounds_ = bounds;
}

void SidebarKvRow::paint(tuinator::PaintContext& ctx) const {
    if (bounds_.width <= 0 || bounds_.height <= 0) {
        return;
    }

    paint_bounds_background(ctx, ui_sidebar_panel_style());

    const int pad = kUiPadX;
    tuinator::Style title_style;
    title_style.bold = true;
    title_style.foreground_rgb = ui_section_heading();
    title_style = ui_resolve_sidebar_text(ctx, *this, title_style);
    tuinator::Style muted = ui_resolve_sidebar_text(ctx, *this, ui_secondary_style(theme_));
    tuinator::Style label = theme_.label;
    label.background_rgb.reset();
    label.foreground_rgb = ui_text();
    label = ui_resolve_sidebar_text(ctx, *this, label);

    if (entry_count() == 0) {
        ctx.canvas.draw_text({pad, 0}, title_, title_style);
        if (bounds_.height > 1) {
            tuinator::Style fill = ui_sidebar_panel_style();
            ctx.canvas.fill_rect({0, 1, bounds_.width, bounds_.height - 1}, ' ', fill);
        }
        return;
    }
    const char* chevron = is_folded() ? "▸" : "▾";
    ctx.canvas.draw_text({pad, 0}, chevron, muted);
    const int title_x = pad + tuinator::text_display_width(chevron) + 1;
    ctx.canvas.draw_text({title_x, 0}, title_, title_style);
    if (is_folded()) {
        const std::string count = std::to_string(entry_count());
        const int count_w = tuinator::text_display_width(count);
        ctx.canvas.draw_text({std::max(title_x, bounds_.width - pad - count_w), 0}, count, muted);
        if (bounds_.height > 1) {
            tuinator::Style fill = ui_sidebar_panel_style();
            ctx.canvas.fill_rect({0, 1, bounds_.width, bounds_.height - 1}, ' ', fill);
        }
        return;
    }

    int y = 1;
    std::size_t start = 0;
    while (start <= detail_.size() && y < bounds_.height) {
        std::size_t end = detail_.find('\n', start);
        if (end == std::string::npos) {
            end = detail_.size();
        }
        const std::string line = detail_.substr(start, end - start);
        const int max_cols = std::max(0, bounds_.width - pad * 2);
        const std::size_t bytes = tuinator::text_byte_length_for_width(line, max_cols);
        if (bytes > 0) {
            ctx.canvas.draw_text({pad, y}, line.substr(0, bytes), label);
        }
        if (end >= detail_.size()) {
            break;
        }
        ++y;
        start = end + 1;
    }
}

bool SidebarKvRow::handle_event(const tuinator::Event& event) {
    const auto* mouse = std::get_if<tuinator::MouseEvent>(&event);
    if (mouse == nullptr || mouse->button != tuinator::MouseButton::Left || !bounds_.contains(mouse->position)) {
        return false;
    }
    const int local_y = mouse->position.y - bounds_.y;
    if (entry_count() == 0) {
        return true;
    }
    if (mouse->action == tuinator::MouseAction::Release && local_y == 0) {
        if (is_folded()) {
            user_collapsed_ = false;
            opened_while_empty_ = true;
        } else {
            user_collapsed_ = true;
            opened_while_empty_ = false;
        }
        mark_dirty();
        mark_layout_dirty();
    }
    return true;
}
