#include "text_preview_overlay.hpp"

#include "settings_visual_tokens.hpp"
#include "sources_json.hpp"

#include <tuinator/render/text.hpp>

#include <algorithm>
#include <string>
#include <variant>

namespace taiji::ui {
namespace {

std::string clip_cols(const std::string& text, int max_cols) {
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
    return text.substr(0, bytes) + "…";
}

std::string middle_ellipsize_path(const std::string& text, int max_cols) {
    if (max_cols <= 0 || text.empty()) {
        return {};
    }
    if (tuinator::text_display_width(text) <= max_cols) {
        return text;
    }
    if (max_cols <= 3) {
        return "…";
    }
    const std::size_t slash = text.find_last_of("/\\");
    if (slash != std::string::npos && slash + 1 < text.size()) {
        const std::string tail = text.substr(slash);
        const int tail_w = tuinator::text_display_width(tail);
        if (tail_w + 2 < max_cols) {
            const int head_budget = max_cols - tail_w - 1;
            const std::size_t head_bytes = tuinator::text_byte_length_for_width(text, head_budget);
            return text.substr(0, head_bytes) + "…" + tail;
        }
    }
    return clip_cols(text, max_cols);
}

std::string expand_tabs(const std::string& line) {
    std::string out;
    out.reserve(line.size());
    int col = 0;
    for (char ch : line) {
        if (ch == '\t') {
            const int spaces = 4 - (col % 4);
            out.append(static_cast<std::size_t>(spaces), ' ');
            col += spaces;
        } else {
            out.push_back(ch);
            ++col;
        }
    }
    return out;
}

int digits_for(int n) {
    int d = 1;
    while (n >= 10) {
        n /= 10;
        ++d;
    }
    return d;
}

} // namespace

void TextPreviewOverlay::open(TextPreviewData data) {
    data_ = std::move(data);
    split_content_lines();
    scroll_offset_ = 0;
    open_ = true;
}

void TextPreviewOverlay::close() {
    open_ = false;
}

void TextPreviewOverlay::split_content_lines() {
    lines_.clear();
    const std::string& s = data_.content;
    if (s.empty()) {
        return;
    }
    std::size_t start = 0;
    while (start <= s.size()) {
        const std::size_t nl = s.find('\n', start);
        const std::size_t end = (nl == std::string::npos) ? s.size() : nl;
        std::string line = s.substr(start, end - start);
        if (!line.empty() && line.back() == '\r') {
            line.pop_back();
        }
        lines_.push_back(expand_tabs(line));
        if (nl == std::string::npos) {
            break;
        }
        start = nl + 1;
        if (start == s.size()) {
            break;
        }
    }
}

int TextPreviewOverlay::max_scroll(int visible_rows) const {
    const int vis = std::max(1, visible_rows > 0 ? visible_rows : last_visible_rows_);
    return std::max(0, static_cast<int>(lines_.size()) - vis);
}

void TextPreviewOverlay::clamp_scroll(int visible_rows) {
    scroll_offset_ = std::clamp(scroll_offset_, 0, max_scroll(visible_rows));
}

void TextPreviewOverlay::set_scroll_offset_for_test(int offset) {
    scroll_offset_ = std::clamp(offset, 0, max_scroll(last_visible_rows_));
}

bool TextPreviewOverlay::handle_event(const tuinator::Event& event, int visible_rows) {
    if (!open_) {
        return false;
    }
    const int vis = std::max(1, visible_rows > 0 ? visible_rows : last_visible_rows_);

    if (const auto* mouse = std::get_if<tuinator::MouseEvent>(&event)) {
        if (mouse->action == tuinator::MouseAction::WheelUp) {
            scroll_offset_ -= 3;
            clamp_scroll(vis);
            return true;
        }
        if (mouse->action == tuinator::MouseAction::WheelDown) {
            scroll_offset_ += 3;
            clamp_scroll(vis);
            return true;
        }
        if (mouse->action == tuinator::MouseAction::Release && mouse->button == tuinator::MouseButton::Left) {
            if (last_close_btn_.width > 0 && last_close_btn_.contains(mouse->position)) {
                close();
                return true;
            }
            if (!data_.read_only && last_edit_btn_.width > 0 && last_edit_btn_.contains(mouse->position)) {
                if (on_edit_) {
                    on_edit_(data_);
                }
                return true;
            }
            if (data_.can_promote && last_promote_btn_.width > 0 && last_promote_btn_.contains(mouse->position)) {
                if (on_promote_) {
                    on_promote_(data_);
                }
                return true;
            }
            if (last_box_rect_.width > 0 && !last_box_rect_.contains(mouse->position)) {
                close();
                return true;
            }
        }
        return true;
    }

    const auto* key = std::get_if<tuinator::KeyPress>(&event);
    if (key == nullptr) {
        return false;
    }

    if (key->key == tuinator::Key::Escape ||
        (!key->ctrl && !key->alt && (key->character == 'q' || key->character == 'Q'))) {
        close();
        return true;
    }
    if (!key->ctrl && !key->alt && (key->character == 'e' || key->character == 'E')) {
        if (!data_.read_only && on_edit_) {
            on_edit_(data_);
        }
        return true;
    }
    if (!key->ctrl && !key->alt && (key->character == 'p' || key->character == 'P')) {
        if (data_.can_promote && on_promote_) {
            on_promote_(data_);
        }
        return true;
    }
    if (key->key == tuinator::Key::Down || (!key->ctrl && !key->alt && key->character == 'j')) {
        scroll_offset_ += 1;
        clamp_scroll(vis);
        return true;
    }
    if (key->key == tuinator::Key::Up || (!key->ctrl && !key->alt && key->character == 'k')) {
        scroll_offset_ -= 1;
        clamp_scroll(vis);
        return true;
    }
    if (key->key == tuinator::Key::PageDown || (key->ctrl && key->character == 'd')) {
        scroll_offset_ += vis;
        clamp_scroll(vis);
        return true;
    }
    if (key->key == tuinator::Key::PageUp || (key->ctrl && key->character == 'u')) {
        scroll_offset_ -= vis;
        clamp_scroll(vis);
        return true;
    }
    if (key->key == tuinator::Key::Home || (!key->ctrl && !key->alt && key->character == 'g')) {
        scroll_offset_ = 0;
        return true;
    }
    if (key->key == tuinator::Key::End || (!key->ctrl && !key->alt && key->character == 'G')) {
        scroll_offset_ = max_scroll(vis);
        return true;
    }
    return true;
}

void TextPreviewOverlay::paint(tuinator::Canvas& canvas, const tuinator::Rect& area) const {
    if (!open_ || area.width < 20 || area.height < 8) {
        return;
    }
    const auto pal = settings_ui::palette();
    const int box_w = std::min(std::max(44, area.width - 4), 116);
    const int max_h = std::max(10, std::min(area.height - 2, (area.height * 3) / 4));
    const int min_h = std::min(12, max_h);
    const int content_rows = std::max(1, static_cast<int>(lines_.size()));
    const int desired_h = content_rows + 7; // 4 header rows + 3 footer rows
    const int box_h = std::clamp(desired_h, min_h, max_h);
    const int bx = area.x + std::max(0, (area.width - box_w) / 2);
    const int by = area.y + std::max(0, (area.height - box_h) / 2);
    last_box_rect_ = {bx, by, box_w, box_h};
    last_edit_btn_ = {};
    last_promote_btn_ = {};
    last_close_btn_ = {};
    const int inner_x = bx + 2;
    const int inner_w = std::max(8, box_w - 4);

    tuinator::Style fill_style;
    fill_style.background_rgb = pal.bg_panel;
    fill_style.foreground_rgb = pal.text_primary;
    canvas.fill_rect({bx, by, box_w, box_h}, ' ', fill_style);

    tuinator::Style border_style;
    border_style.foreground_rgb = pal.accent_primary;
    border_style.background_rgb = pal.bg_panel;
    for (int x = bx + 1; x < bx + box_w - 1; ++x) {
        canvas.draw_text({x, by}, "─", border_style);
        canvas.draw_text({x, by + box_h - 1}, "─", border_style);
    }
    for (int y = by + 1; y < by + box_h - 1; ++y) {
        canvas.draw_text({bx, y}, "│", border_style);
        canvas.draw_text({bx + box_w - 1, y}, "│", border_style);
    }
    canvas.draw_text({bx, by}, "╭", border_style);
    canvas.draw_text({bx + box_w - 1, by}, "╮", border_style);
    canvas.draw_text({bx, by + box_h - 1}, "╰", border_style);
    canvas.draw_text({bx + box_w - 1, by + box_h - 1}, "╯", border_style);

    // Header row 1: title + optional [read-only] badge + metadata pill (right-aligned)
    const int header_y = by + 1;
    const int path_y = by + 2;
    const int sep_y = by + 3;
    const int body_y = by + 4;
    const int footer_sep_y = by + box_h - 3;
    const int footer_y = by + box_h - 2;
    const int visible_rows = std::max(1, footer_sep_y - body_y);
    last_visible_rows_ = visible_rows;

    tuinator::Style title_style;
    title_style.foreground_rgb = pal.text_primary;
    title_style.background_rgb = pal.bg_panel;
    title_style.bold = true;

    tuinator::Style meta_style;
    meta_style.foreground_rgb = pal.accent_primary_tint;
    meta_style.background_rgb = settings_ui::blend_rgb(pal.bg_panel, pal.accent_primary, 0.14f);

    std::string right_meta = data_.meta;
    if (data_.truncated) {
        right_meta = right_meta.empty() ? "[truncated]" : (right_meta + "  [truncated]");
    }
    if (data_.read_only) {
        right_meta = right_meta.empty() ? "[read-only]" : (right_meta + "  [read-only]");
    }
    const std::string meta_pill = right_meta.empty() ? "" : (" " + right_meta + " ");
    const int meta_w = meta_pill.empty() ? 0 : tuinator::text_display_width(meta_pill);
    const int title_budget = std::max(4, inner_w - (meta_w > 0 ? meta_w + 2 : 0));
    const std::string title = data_.title.empty() ? "Preview" : data_.title;
    canvas.draw_text({inner_x, header_y}, clip_cols(title, title_budget), title_style);
    if (!meta_pill.empty() && inner_w > meta_w + 4) {
        canvas.draw_text({bx + box_w - 2 - meta_w, header_y}, meta_pill, meta_style);
    }

    // Header row 2: ~-shortened path (left) + line range counter (right)
    tuinator::Style muted_style;
    muted_style.foreground_rgb = pal.text_muted;
    muted_style.background_rgb = pal.bg_panel;
    const int total = static_cast<int>(lines_.size());
    const int clamped_scroll = std::clamp(scroll_offset_, 0, std::max(0, total - visible_rows));
    const int first_line = total == 0 ? 0 : (clamped_scroll + 1);
    const int last_line = total == 0 ? 0 : std::min(total, clamped_scroll + visible_rows);
    const std::string pos_str = "L" + std::to_string(first_line) + "-" + std::to_string(last_line) +
                                "/" + std::to_string(total);
    const int pos_w = tuinator::text_display_width(pos_str);
    const std::string short_path = taiji::sources_ui::abbreviate_home_path(data_.abs_path);
    const int path_budget = std::max(4, inner_w - pos_w - 2);
    canvas.draw_text({inner_x, path_y}, middle_ellipsize_path(short_path, path_budget), muted_style);
    canvas.draw_text({bx + box_w - 2 - pos_w, path_y}, pos_str, muted_style);

    // Header & footer dividers (match outer accent border color)
    for (int x = bx + 1; x < bx + box_w - 1; ++x) {
        canvas.draw_text({x, sep_y}, "─", border_style);
        canvas.draw_text({x, footer_sep_y}, "─", border_style);
    }
    canvas.draw_text({bx, sep_y}, "├", border_style);
    canvas.draw_text({bx + box_w - 1, sep_y}, "┤", border_style);
    canvas.draw_text({bx, footer_sep_y}, "├", border_style);
    canvas.draw_text({bx + box_w - 1, footer_sep_y}, "┤", border_style);

    // Body: subtle line numbers + raw plain text
    tuinator::Style body_style;
    body_style.foreground_rgb = pal.text_primary;
    body_style.background_rgb = pal.bg_panel;
    tuinator::Style num_style;
    num_style.foreground_rgb = pal.text_muted;
    num_style.background_rgb = pal.bg_panel;

    if (lines_.empty()) {
        canvas.draw_text({inner_x, body_y}, "(empty file)", muted_style);
    } else {
        const int gutter_digits = std::max(2, digits_for(total));
        const int text_x = inner_x + gutter_digits + 2;
        const int text_w = std::max(1, bx + box_w - 2 - text_x);
        for (int row = 0; row < visible_rows; ++row) {
            const int idx = clamped_scroll + row;
            if (idx >= total) {
                break;
            }
            const int y = body_y + row;
            std::string num = std::to_string(idx + 1);
            if (static_cast<int>(num.size()) < gutter_digits) {
                num.insert(0, static_cast<std::size_t>(gutter_digits - static_cast<int>(num.size())), ' ');
            }
            canvas.draw_text({inner_x, y}, num, num_style);
            canvas.draw_text({inner_x + gutter_digits + 1, y}, " ", num_style);
            canvas.draw_text({text_x, y}, clip_cols(lines_[static_cast<std::size_t>(idx)], text_w), body_style);
        }
    }

    // Footer keybind hints (left) + clickable pill buttons (right)
    const std::string close_label = "× Close";
    const int close_w = settings_ui::pill_width(close_label);
    const int close_x = bx + box_w - 2 - close_w;
    settings_ui::draw_pill(canvas, close_x, footer_y, close_label, pal.bg_chip, pal.text_primary, pal.bg_panel, false);
    last_close_btn_ = {close_x, footer_y, close_w, 1};

    int right_buttons_left = close_x;
    if (data_.can_promote) {
        const std::string promote_label = "p Promote";
        const int promote_w = settings_ui::pill_width(promote_label);
        const int promote_x = right_buttons_left - 2 - promote_w;
        if (promote_x > inner_x + 12) {
            settings_ui::draw_pill(canvas, promote_x, footer_y, promote_label, pal.bg_chip, pal.accent_primary,
                                   pal.bg_panel, false);
            last_promote_btn_ = {promote_x, footer_y, promote_w, 1};
            right_buttons_left = promote_x;
        }
    }
    if (!data_.read_only) {
        const std::string edit_label = "e Edit";
        const int edit_w = settings_ui::pill_width(edit_label);
        const int edit_x = right_buttons_left - 2 - edit_w;
        if (edit_x > inner_x + 12) {
            settings_ui::draw_pill(canvas, edit_x, footer_y, edit_label, pal.accent_primary, pal.accent_on_fill,
                                   pal.bg_panel, true);
            last_edit_btn_ = {edit_x, footer_y, edit_w, 1};
            right_buttons_left = edit_x;
        }
    }

    const int hint_budget = std::max(0, right_buttons_left - inner_x - 2);
    const std::string footer = data_.read_only
                                   ? "j/k scroll · PgUp/PgDn page · g/G top/end · Esc close"
                                   : "j/k scroll · PgUp/PgDn page · g/G top/end · e edit in $EDITOR · Esc close";
    canvas.draw_text({inner_x, footer_y}, clip_cols(footer, hint_budget), muted_style);
}

} // namespace taiji::ui
