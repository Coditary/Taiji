#include "sidebar_kv_row.hpp"

#include "ui_layout.hpp"
#include "ui_locale.hpp"
#include "ui_theme.hpp"

#include <tuinator/render/text.hpp>

#include <algorithm>
#include <variant>

namespace {

std::string trim_copy(const std::string& s) {
    const std::size_t start = s.find_first_not_of(" \t\r\n");
    if (start == std::string::npos) {
        return {};
    }
    const std::size_t end = s.find_last_not_of(" \t\r\n");
    return s.substr(start, end - start + 1);
}

} // namespace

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

void SidebarKvRow::set_scope_label(std::string label) {
    if (scope_label_ == label) {
        return;
    }
    scope_label_ = std::move(label);
    mark_dirty();
    mark_layout_dirty();
}

void SidebarKvRow::set_scoped_title_pattern(std::string pattern) {
    if (scoped_title_pattern_ == pattern) {
        return;
    }
    scoped_title_pattern_ = std::move(pattern);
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

std::vector<std::pair<std::string, std::string>> SidebarKvRow::parsed_entries() const {
    std::vector<std::pair<std::string, std::string>> out;
    if (detail_.empty()) {
        return out;
    }
    std::size_t start = 0;
    while (start <= detail_.size()) {
        const std::size_t end = detail_.find('\n', start);
        const std::size_t line_end = end == std::string::npos ? detail_.size() : end;
        if (line_end > start) {
            const std::string line = detail_.substr(start, line_end - start);
            std::size_t seg_start = 0;
            while (seg_start <= line.size()) {
                const std::size_t sep = line.find(" · ", seg_start);
                const std::size_t seg_end = sep == std::string::npos ? line.size() : sep;
                const std::string seg = trim_copy(line.substr(seg_start, seg_end - seg_start));
                if (!seg.empty()) {
                    const std::size_t colon = seg.find(':');
                    if (colon != std::string::npos) {
                        out.emplace_back(trim_copy(seg.substr(0, colon)), trim_copy(seg.substr(colon + 1)));
                    } else {
                        out.emplace_back(seg, std::string{});
                    }
                }
                if (sep == std::string::npos) {
                    break;
                }
                seg_start = sep + 3;
            }
        }
        if (end == std::string::npos) {
            break;
        }
        start = end + 1;
    }
    return out;
}

int SidebarKvRow::entry_count() const {
    return static_cast<int>(parsed_entries().size());
}

std::string SidebarKvRow::heading() const {
    const int count = entry_count();
    if (count == 0 || scope_label_.empty()) {
        return title_;
    }
    const std::string pattern = scoped_title_pattern_.empty() ? "STATE · {agent}" : scoped_title_pattern_;
    const std::string scoped = ui_format(pattern, "agent", scope_label_);
    if (is_folded()) {
        return scoped;
    }
    return scoped + " (" + std::to_string(count) + ")";
}

tuinator::Size SidebarKvRow::preferred_size() const {
    const auto entries = parsed_entries();
    if (entries.empty() || is_folded()) {
        return {12, 1};
    }
    if (!scope_label_.empty()) {
        return {12, 1 + static_cast<int>(entries.size())};
    }
    int detail_lines = 1;
    for (char ch : detail_) {
        if (ch == '\n') {
            ++detail_lines;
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

    const auto entries = parsed_entries();
    if (entries.empty()) {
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
    const std::string count_str = std::to_string(entries.size());
    const int right_reserve = is_folded() ? (tuinator::text_display_width(count_str) + 1) : 0;
    const int title_max = std::max(0, bounds_.width - title_x - pad - right_reserve);
    const std::string shown = heading();
    const std::size_t title_bytes = tuinator::text_byte_length_for_width(shown, title_max);
    if (title_bytes > 0) {
        ctx.canvas.draw_text({title_x, 0}, shown.substr(0, title_bytes), title_style);
    }
    if (is_folded()) {
        const int count_w = tuinator::text_display_width(count_str);
        ctx.canvas.draw_text({std::max(title_x, bounds_.width - pad - count_w), 0}, count_str, muted);
        if (bounds_.height > 1) {
            tuinator::Style fill = ui_sidebar_panel_style();
            ctx.canvas.fill_rect({0, 1, bounds_.width, bounds_.height - 1}, ' ', fill);
        }
        return;
    }

    if (!scope_label_.empty()) {
        int max_key_w = 0;
        int max_val_w = 0;
        for (const auto& kv : entries) {
            max_key_w = std::max(max_key_w, tuinator::text_display_width(kv.first));
            max_val_w = std::max(max_val_w, tuinator::text_display_width(kv.second));
        }
        const int inner_w = std::max(0, bounds_.width - pad * 2);
        const int key_col_w = std::min(max_key_w, std::max(4, inner_w / 2));
        const int val_gap = (key_col_w + max_val_w + 2 <= inner_w) ? 2 : 1;
        const int val_x = pad + key_col_w + val_gap;
        const int val_max = std::max(0, bounds_.width - pad - val_x);

        int y = 1;
        for (const auto& kv : entries) {
            if (y >= bounds_.height) {
                break;
            }
            const std::size_t key_bytes = tuinator::text_byte_length_for_width(kv.first, key_col_w);
            if (key_bytes > 0) {
                ctx.canvas.draw_text({pad, y}, kv.first.substr(0, key_bytes), muted);
            }
            if (!kv.second.empty() && val_max > 0) {
                const std::size_t val_bytes = tuinator::text_byte_length_for_width(kv.second, val_max);
                if (val_bytes > 0) {
                    ctx.canvas.draw_text({val_x, y}, kv.second.substr(0, val_bytes), label);
                }
            }
            ++y;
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
