#include "composer_palette.hpp"

#include "skim_fuzzy.hpp"
#include "ui_theme.hpp"

#include <tuinator/core/event.hpp>
#include <tuinator/render/glyphs.hpp>
#include <tuinator/render/text.hpp>

#include <algorithm>
#include <cctype>

namespace {

constexpr int kPaletteMinWidth = 24;
constexpr int kPaletteMaxWidth = 38;
constexpr int kPaletteMaxBodyRows = 16;
constexpr int kFlyoutMaxRows = 10;

tuinator::Rgb blend_rgb(tuinator::Rgb a, tuinator::Rgb b, float t) {
    t = std::clamp(t, 0.f, 1.f);
    return {
        static_cast<uint8_t>(a.r + (b.r - a.r) * t),
        static_cast<uint8_t>(a.g + (b.g - a.g) * t),
        static_cast<uint8_t>(a.b + (b.b - a.b) * t),
    };
}

tuinator::Rgb native_popover_bg() {
    return ui_corners_rounded() ? ui_main_bg() : ui_input_chrome_fill();
}

std::string repeat_utf8(std::string_view glyph, int count) {
    std::string out;
    out.reserve(glyph.size() * static_cast<std::size_t>(std::max(0, count)));
    for (int i = 0; i < count; ++i) {
        out += glyph;
    }
    return out;
}

std::string truncate_to_width(std::string_view text, int max_cols) {
    if (max_cols <= 0 || text.empty()) {
        return {};
    }
    if (tuinator::text_display_width(text) <= max_cols) {
        return std::string(text);
    }
    if (max_cols == 1) {
        return "…";
    }
    const std::size_t bytes = tuinator::text_byte_length_for_width(text, max_cols - 1);
    return std::string(text.substr(0, bytes)) + "…";
}

void sync_list_scroll(int selected, int max_visible, int total_visible, int& list_scroll) {
    if (max_visible <= 0) {
        list_scroll = 0;
        return;
    }
    if (selected < list_scroll) {
        list_scroll = selected;
    } else if (selected >= list_scroll + max_visible) {
        list_scroll = selected - max_visible + 1;
    }
    const int max_scroll = std::max(0, total_visible - max_visible);
    list_scroll = std::clamp(list_scroll, 0, max_scroll);
}

bool is_top_level_row(const ComposerPaletteRow& row) {
    return row.section == "attach" || row.section == "tools" || row.section.empty();
}

} // namespace

ComposerPalette::ComposerPalette(tuinator::Theme theme) : theme_(std::move(theme)) {}

void ComposerPalette::set_rows(std::vector<ComposerPaletteRow> rows) {
    rows_ = std::move(rows);
    rebuild_visible();
    selected_ = 0;
    list_scroll_ = 0;
    flyout_parent_ = -1;
    flyout_selected_ = 0;
    flyout_scroll_ = 0;
    mark_dirty();
    mark_layout_dirty();
}

void ComposerPalette::set_filter(std::string query) {
    if (filter_ == query) {
        return;
    }
    filter_ = std::move(query);
    rebuild_visible();
    selected_ = 0;
    flyout_parent_ = -1;
    flyout_selected_ = 0;
    flyout_scroll_ = 0;
    mark_dirty();
}

void ComposerPalette::set_on_select(SelectHandler handler) {
    on_select_ = std::move(handler);
}

void ComposerPalette::set_on_close(std::function<void()> handler) {
    on_close_ = std::move(handler);
}

void ComposerPalette::set_anchor_x(int x) {
    const int clamped = std::max(0, x);
    if (anchor_x_ == clamped && !has_anchor_rect_) {
        return;
    }
    anchor_x_ = clamped;
    has_anchor_rect_ = false;
    mark_dirty();
}

void ComposerPalette::set_anchor_rect(tuinator::Rect target_frame) {
    anchor_rect_ = target_frame;
    has_anchor_rect_ = (target_frame.width > 0 || target_frame.height > 0);
    mark_dirty();
}

void ComposerPalette::set_viewport_bounds(tuinator::Rect viewport) {
    viewport_ = viewport;
    has_viewport_ = (viewport.width > 0 && viewport.height > 0);
    mark_dirty();
}

void ComposerPalette::open() {
    if (open_) {
        return;
    }
    open_ = true;
    open_anim_ms_ = 0;
    flyout_parent_ = -1;
    flyout_selected_ = 0;
    flyout_scroll_ = 0;
    mark_dirty();
    mark_layout_dirty();
}

void ComposerPalette::close() {
    if (!open_) {
        return;
    }
    open_ = false;
    flyout_parent_ = -1;
    flyout_selected_ = 0;
    flyout_scroll_ = 0;
    if (on_close_) {
        on_close_();
    }
    mark_dirty();
    mark_layout_dirty();
}

void ComposerPalette::tick(int dt_ms) {
    if (!open_) {
        return;
    }
    open_anim_ms_ += dt_ms;
    mark_dirty();
}

void ComposerPalette::rebuild_visible() {
    visible_.clear();
    if (filter_.empty()) {
        for (int i = 0; i < static_cast<int>(rows_.size()); ++i) {
            if (is_top_level_row(rows_[static_cast<std::size_t>(i)])) {
                visible_.push_back(i);
            }
        }
    } else {
        std::vector<std::string> lines;
        std::vector<std::string> meta;
        lines.reserve(rows_.size());
        meta.reserve(rows_.size());
        for (const ComposerPaletteRow& row : rows_) {
            lines.push_back(row.title + "  " + row.subtitle + "  " + row.id);
            meta.push_back(row.id + " " + row.title + " " + row.subtitle + " " + row.section);
        }
        const std::vector<int> hits = skim_fuzzy_filter_indices(filter_, lines, meta, meta);
        for (int i : hits) {
            if (i >= 0 && i < static_cast<int>(rows_.size())) {
                visible_.push_back(i);
            }
        }
    }
    if (selected_ >= static_cast<int>(visible_.size())) {
        selected_ = std::max(0, static_cast<int>(visible_.size()) - 1);
    }
}

std::vector<ComposerPalette::VisualRow> ComposerPalette::build_visual_rows() const {
    std::vector<VisualRow> out;
    if (!filter_.empty()) {
        for (int vi = 0; vi < static_cast<int>(visible_.size()); ++vi) {
            VisualRow vr;
            vr.kind = VisualRow::Kind::Item;
            vr.visible_index = vi;
            out.push_back(std::move(vr));
        }
        return out;
    }

    std::string prev_section;
    for (int vi = 0; vi < static_cast<int>(visible_.size()); ++vi) {
        const ComposerPaletteRow& row = rows_[static_cast<std::size_t>(visible_[static_cast<std::size_t>(vi)])];
        const bool section_changed = !row.section.empty() && row.section != prev_section;
        if ((row.separator_before || section_changed) && !out.empty()) {
            VisualRow div;
            div.kind = VisualRow::Kind::Divider;
            out.push_back(std::move(div));
        }
        if (section_changed && !row.section_title.empty()) {
            VisualRow hdr;
            hdr.kind = VisualRow::Kind::SectionHeader;
            hdr.text = row.section_title;
            out.push_back(std::move(hdr));
        }
        VisualRow vr;
        vr.kind = VisualRow::Kind::Item;
        vr.visible_index = vi;
        out.push_back(std::move(vr));
        prev_section = row.section;
    }
    return out;
}

std::vector<int> ComposerPalette::flyout_child_indices() const {
    std::vector<int> children;
    if (flyout_parent_ < 0 || flyout_parent_ >= static_cast<int>(visible_.size())) {
        return children;
    }
    const int row_index = visible_[static_cast<std::size_t>(flyout_parent_)];
    const ComposerPaletteRow& parent = rows_[static_cast<std::size_t>(row_index)];
    if (!parent.submenu) {
        return children;
    }
    for (int i = 0; i < static_cast<int>(rows_.size()); ++i) {
        if (rows_[static_cast<std::size_t>(i)].section == parent.id) {
            children.push_back(i);
        }
    }
    return children;
}

int ComposerPalette::panel_height() const {
    if (!open_) {
        return 0;
    }
    const std::vector<VisualRow> visual = build_visual_rows();
    const int body_rows = std::max(1, std::min(kPaletteMaxBodyRows, static_cast<int>(visual.size())));
    return body_rows + 2; // top border (with title) + bottom border
}

tuinator::Size ComposerPalette::preferred_size() const {
    if (!open_) {
        return {0, 0};
    }
    int width = kPaletteMinWidth;
    for (int idx : visible_) {
        const ComposerPaletteRow& row = rows_[static_cast<std::size_t>(idx)];
        int w = 6; // border (2) + left pad (2) + right pad (2)
        if (!row.icon.empty()) {
            w += tuinator::text_display_width(row.icon) + 1;
        }
        w += tuinator::text_display_width(row.title);
        if (row.submenu) {
            w += 3; // spacing (2) + chevron (1)
        }
        width = std::max(width, w);
        if (!row.section_title.empty()) {
            width = std::max(width, 6 + tuinator::text_display_width(row.section_title));
        }
    }
    width = std::min(width, kPaletteMaxWidth);
    return {width, panel_height()};
}

void ComposerPalette::layout(tuinator::Rect bounds) {
    bounds_ = bounds;
}

tuinator::Rect ComposerPalette::main_panel_rect() const {
    if (!open_) {
        return {};
    }
    const tuinator::Size pref = preferred_size();
    const tuinator::Rect host = has_viewport_ ? viewport_ : bounds_;
    const int avail_w = host.width > 0 ? host.width : pref.width;
    const int avail_h = host.height > 0 ? host.height : pref.height;
    const int w = std::min(avail_w, pref.width);
    const int h = std::min(avail_h, pref.height);

    int abs_x = host.x + std::clamp(anchor_x_, 0, std::max(0, avail_w - w));
    int abs_y = host.y + std::max(0, avail_h - h);
    if (has_anchor_rect_) {
        abs_x = anchor_rect_.x;
        abs_y = anchor_rect_.y - h; // Flush against top border of input box (zero gap!).
        if (has_viewport_) {
            abs_x = std::clamp(abs_x, host.x, host.x + std::max(0, host.width - w));
            abs_y = std::clamp(abs_y, host.y, host.y + std::max(0, host.height - h));
        }
    }
    return {abs_x - bounds_.x, abs_y - bounds_.y, w, h};
}

tuinator::Rect ComposerPalette::panel_bounds() const {
    if (!open_) {
        return {};
    }
    const tuinator::Rect local = main_panel_rect();
    return {bounds_.x + local.x, bounds_.y + local.y, local.width, local.height};
}

tuinator::Rect ComposerPalette::flyout_panel_rect() const {
    const tuinator::Rect main = main_panel_rect();
    const std::vector<int> children = flyout_child_indices();
    if (children.empty()) {
        return {};
    }
    int max_w = 24;
    for (int idx : children) {
        const ComposerPaletteRow& row = rows_[static_cast<std::size_t>(idx)];
        int w = 6; // border (2) + left pad (2) + right pad (2)
        if (!row.icon.empty()) {
            w += tuinator::text_display_width(row.icon) + 1;
        }
        w += tuinator::text_display_width(row.title);
        if (!row.hint.empty()) {
            w += tuinator::text_display_width(row.hint) + 2;
        }
        max_w = std::max(max_w, w);
    }
    const tuinator::Rect host = has_viewport_ ? viewport_ : bounds_;
    const int fw = std::min(46, max_w);
    const int fh = std::min(kFlyoutMaxRows + 2, static_cast<int>(children.size()) + 2);
    int fx = main.x + main.width; // Dock flush against the main popover (0-col gap).
    if (host.width > 0 && bounds_.x + fx + fw > host.x + host.width) {
        fx = std::max(host.x - bounds_.x, main.x - fw);
    }
    // Align flyout top item directly with its active parent row; if it would overflow below,
    // snap its bottom edge flush with the bottom of the main popover.
    const std::vector<VisualRow> visual = build_visual_rows();
    int parent_visual_y = main.y + 1;
    for (int r = 0; r < static_cast<int>(visual.size()); ++r) {
        if (visual[static_cast<std::size_t>(r)].kind == VisualRow::Kind::Item &&
            visual[static_cast<std::size_t>(r)].visible_index == flyout_parent_) {
            parent_visual_y = main.y + 1 + r;
            break;
        }
    }
    int fy = parent_visual_y - 1;
    const int bottom_limit = has_anchor_rect_ ? (anchor_rect_.y - bounds_.y) : (main.y + main.height);
    if (fy + fh > bottom_limit) {
        fy = bottom_limit - fh;
    }
    if (has_viewport_) {
        fy = std::max(host.y - bounds_.y, fy);
    }
    return {fx, fy, fw, fh};
}

void ComposerPalette::paint(tuinator::PaintContext& ctx) const {
    if (!open_) {
        return;
    }

    const tuinator::Rect panel = main_panel_rect();
    if (panel.width <= 2 || panel.height <= 2) {
        return;
    }

    const tuinator::Rgb surface_bg = native_popover_bg();
    const tuinator::Rgb accent = ui_accent();
    const tuinator::Rgb active_bg = blend_rgb(surface_bg, accent, 0.22f);
    const tuinator::Rgb divider_fg = blend_rgb(surface_bg, ui_border_chrome(), 0.70f);
    const tuinator::BorderGlyphs border = tuinator::unicode_rounded_border_glyphs();

    tuinator::Style frame = theme_.label;
    frame.background_rgb = surface_bg;
    frame.foreground_rgb = accent;
    ctx.canvas.draw_box(panel, frame, border);

    tuinator::Style fill_bg;
    fill_bg.background_rgb = surface_bg;
    fill_bg.foreground_rgb = ui_text();
    ctx.canvas.fill_rect({panel.x + 1, panel.y + 1, panel.width - 2, panel.height - 2}, ' ', fill_bg);

    tuinator::Style section_style = fill_bg;
    section_style.foreground_rgb = ui_secondary_text();
    section_style.dim = true;

    tuinator::Style divider_style = fill_bg;
    divider_style.foreground_rgb = divider_fg;
    divider_style.dim = true;

    tuinator::Style row_style = fill_bg;
    row_style.foreground_rgb = ui_text();

    tuinator::Style row_active = fill_bg;
    row_active.background_rgb = active_bg;
    row_active.foreground_rgb = ui_text();
    row_active.bold = true;

    tuinator::Style bar_style = row_active;
    bar_style.foreground_rgb = accent;

    const int inner_x = panel.x + 1;
    const int inner_w = panel.width - 2;
    const std::vector<VisualRow> visual = build_visual_rows();
    const int max_body_rows = std::max(0, panel.height - 2);

    for (int r = 0; r < max_body_rows && r < static_cast<int>(visual.size()); ++r) {
        const VisualRow& vr = visual[static_cast<std::size_t>(r)];
        const int y = panel.y + 1 + r;

        if (vr.kind == VisualRow::Kind::Divider) {
            ctx.canvas.draw_text({inner_x + 2, y}, repeat_utf8(u8"─", std::max(0, inner_w - 4)), divider_style);
            continue;
        }
        if (vr.kind == VisualRow::Kind::SectionHeader) {
            if (!vr.text.empty()) {
                ctx.canvas.draw_text({inner_x + 2, y}, truncate_to_width(vr.text, std::max(0, inner_w - 4)),
                                     section_style);
            }
            continue;
        }

        const int vi = vr.visible_index;
        const ComposerPaletteRow& palette_row = rows_[static_cast<std::size_t>(visible_[static_cast<std::size_t>(vi)])];
        const bool is_selected = (vi == selected_);
        tuinator::Style style = is_selected ? row_active : row_style;
        if (!is_selected && palette_row.active) {
            style.foreground_rgb = accent;
            style.bold = true;
        }

        ctx.canvas.fill_rect({inner_x, y, inner_w, 1}, ' ', style);
        if (is_selected) {
            ctx.canvas.draw_text({inner_x, y}, "▎", bar_style);
        }

        int x = inner_x + 2;
        const int right_pad = palette_row.submenu ? 3 : 2;
        int remain = std::max(0, inner_w - 2 - right_pad);

        if (!palette_row.icon.empty() && remain > 1) {
            tuinator::Style icon_st = style;
            if (is_selected || palette_row.active) {
                icon_st.foreground_rgb = accent;
            } else {
                icon_st.foreground_rgb = ui_secondary_text();
            }
            const std::string icon_str = palette_row.icon + " ";
            ctx.canvas.draw_text({x, y}, icon_str, icon_st);
            const int iw = tuinator::text_display_width(icon_str);
            x += iw;
            remain -= iw;
        }

        if (remain > 0) {
            ctx.canvas.draw_text({x, y}, truncate_to_width(palette_row.title, remain), style);
        }

        if (palette_row.submenu) {
            tuinator::Style arrow_st = style;
            arrow_st.foreground_rgb = is_selected ? accent : ui_secondary_text();
            ctx.canvas.draw_text({inner_x + inner_w - 3, y}, "▸", arrow_st);
        }
    }

    // Flyout submenu panel.
    const std::vector<int> children = flyout_child_indices();
    const tuinator::Rect fly = flyout_panel_rect();
    if (!children.empty() && fly.width > 2 && fly.height > 2) {
        ctx.canvas.draw_box(fly, frame, border);
        ctx.canvas.fill_rect({fly.x + 1, fly.y + 1, fly.width - 2, fly.height - 2}, ' ', fill_bg);
        const int max_fly_rows = std::max(0, fly.height - 2);
        const int fly_inner_x = fly.x + 1;
        const int fly_inner_w = fly.width - 2;
        for (int r = 0; r < max_fly_rows; ++r) {
            const int ci = flyout_scroll_ + r;
            if (ci >= static_cast<int>(children.size())) {
                break;
            }
            const ComposerPaletteRow& row = rows_[static_cast<std::size_t>(children[static_cast<std::size_t>(ci)])];
            const bool is_sel = (ci == flyout_selected_);
            tuinator::Style st = is_sel ? row_active : row_style;
            const int fy = fly.y + 1 + r;
            ctx.canvas.fill_rect({fly_inner_x, fy, fly_inner_w, 1}, ' ', st);
            if (is_sel) {
                ctx.canvas.draw_text({fly_inner_x, fy}, "▎", bar_style);
            }
            int fx = fly_inner_x + 2;
            const int hint_w = row.hint.empty() ? 0 : tuinator::text_display_width(row.hint);
            const int hint_reserve = hint_w > 0 ? (hint_w + 2) : 0;
            int fremain = std::max(0, fly_inner_w - 4 - hint_reserve);
            if (!row.icon.empty() && fremain > 1) {
                tuinator::Style ist = st;
                ist.foreground_rgb = is_sel ? accent : ui_secondary_text();
                const std::string icon_str = row.icon + " ";
                ctx.canvas.draw_text({fx, fy}, icon_str, ist);
                const int iw = tuinator::text_display_width(icon_str);
                fx += iw;
                fremain -= iw;
            }
            if (fremain > 0) {
                ctx.canvas.draw_text({fx, fy}, truncate_to_width(row.title, fremain), st);
            }
            if (hint_w > 0 && fly_inner_w >= hint_w + 4) {
                tuinator::Style hst = st;
                hst.foreground_rgb = ui_secondary_text();
                hst.dim = true;
                hst.bold = false;
                ctx.canvas.draw_text({fly_inner_x + fly_inner_w - 2 - hint_w, fy}, row.hint, hst);
            }
        }
    }
}

bool ComposerPalette::handle_keypress(const tuinator::KeyPress& key) {
    if (!open_) {
        return false;
    }

    if (key.key == tuinator::Key::Escape) {
        if (flyout_parent_ >= 0) {
            flyout_parent_ = -1;
            mark_dirty();
            return true;
        }
        close();
        return true;
    }

    const std::vector<int> children = flyout_child_indices();
    if (!children.empty()) {
        if (key.key == tuinator::Key::Left) {
            flyout_parent_ = -1;
            mark_dirty();
            return true;
        }
        if (key.key == tuinator::Key::Up) {
            flyout_selected_ = std::max(0, flyout_selected_ - 1);
            sync_list_scroll(flyout_selected_, kFlyoutMaxRows, static_cast<int>(children.size()), flyout_scroll_);
            mark_dirty();
            return true;
        }
        if (key.key == tuinator::Key::Down) {
            flyout_selected_ = std::min(static_cast<int>(children.size()) - 1, flyout_selected_ + 1);
            sync_list_scroll(flyout_selected_, kFlyoutMaxRows, static_cast<int>(children.size()), flyout_scroll_);
            mark_dirty();
            return true;
        }
        if (key.key == tuinator::Key::Enter) {
            if (flyout_selected_ >= 0 && flyout_selected_ < static_cast<int>(children.size())) {
                const ComposerPaletteRow& row =
                    rows_[static_cast<std::size_t>(children[static_cast<std::size_t>(flyout_selected_)])];
                if (on_select_) {
                    on_select_(row.id);
                }
            }
            return true;
        }
        return false;
    }

    if (key.key == tuinator::Key::Up) {
        if (!visible_.empty()) {
            selected_ = std::max(0, selected_ - 1);
            mark_dirty();
        }
        return true;
    }
    if (key.key == tuinator::Key::Down) {
        if (!visible_.empty()) {
            selected_ = std::min(static_cast<int>(visible_.size()) - 1, selected_ + 1);
            mark_dirty();
        }
        return true;
    }
    if (key.key == tuinator::Key::Right) {
        if (selected_ >= 0 && selected_ < static_cast<int>(visible_.size())) {
            const ComposerPaletteRow& row =
                rows_[static_cast<std::size_t>(visible_[static_cast<std::size_t>(selected_)])];
            if (row.submenu) {
                flyout_parent_ = selected_;
                flyout_selected_ = 0;
                flyout_scroll_ = 0;
                mark_dirty();
            }
        }
        return true;
    }
    if (key.key == tuinator::Key::Left) {
        flyout_parent_ = -1;
        mark_dirty();
        return true;
    }
    if (key.key == tuinator::Key::Enter) {
        if (selected_ >= 0 && selected_ < static_cast<int>(visible_.size())) {
            const ComposerPaletteRow& row =
                rows_[static_cast<std::size_t>(visible_[static_cast<std::size_t>(selected_)])];
            if (row.submenu) {
                flyout_parent_ = selected_;
                flyout_selected_ = 0;
                flyout_scroll_ = 0;
                mark_dirty();
                return true;
            }
            if (on_select_) {
                on_select_(row.id);
            }
            return true;
        }
        return true;
    }
    return false;
}

bool ComposerPalette::handle_event(const tuinator::Event& event) {
    if (!open_) {
        return false;
    }

    if (const auto* key = std::get_if<tuinator::KeyPress>(&event)) {
        if (handle_keypress(*key)) {
            return true;
        }
    }

    const auto* mouse = std::get_if<tuinator::MouseEvent>(&event);
    if (mouse == nullptr) {
        return false;
    }

    const tuinator::Point local{mouse->position.x - bounds_.x, mouse->position.y - bounds_.y};
    const tuinator::Rect fly = flyout_panel_rect();
    const std::vector<int> children = flyout_child_indices();
    const tuinator::Rect panel = main_panel_rect();

    if (mouse->action == tuinator::MouseAction::Move) {
        if (!children.empty() && fly.contains(local)) {
            const int row_y = local.y - (fly.y + 1);
            const int ci = flyout_scroll_ + row_y;
            if (row_y >= 0 && ci < static_cast<int>(children.size()) && ci != flyout_selected_) {
                flyout_selected_ = ci;
                mark_dirty();
            }
            return true;
        }
        if (panel.contains(local)) {
            const std::vector<VisualRow> visual = build_visual_rows();
            const int r = local.y - (panel.y + 1);
            if (r >= 0 && r < static_cast<int>(visual.size()) &&
                visual[static_cast<std::size_t>(r)].kind == VisualRow::Kind::Item) {
                const int vi = visual[static_cast<std::size_t>(r)].visible_index;
                if (vi != selected_) {
                    selected_ = vi;
                    mark_dirty();
                }
            }
            return true;
        }
        return false;
    }

    if (mouse->action == tuinator::MouseAction::WheelUp || mouse->action == tuinator::MouseAction::WheelDown) {
        if (!children.empty() && fly.contains(local)) {
            const int delta = mouse->action == tuinator::MouseAction::WheelUp ? -1 : 1;
            const int max_ci = std::max(0, static_cast<int>(children.size()) - 1);
            flyout_selected_ = std::clamp(flyout_selected_ + delta, 0, max_ci);
            sync_list_scroll(flyout_selected_, kFlyoutMaxRows, static_cast<int>(children.size()), flyout_scroll_);
            mark_dirty();
            return true;
        }
        return panel.contains(local);
    }

    if (mouse->button == tuinator::MouseButton::Left && mouse->action == tuinator::MouseAction::Release) {
        if (!children.empty() && fly.contains(local)) {
            const int row_y = local.y - (fly.y + 1);
            const int ci = flyout_scroll_ + row_y;
            if (row_y >= 0 && ci < static_cast<int>(children.size())) {
                flyout_selected_ = ci;
                const ComposerPaletteRow& row =
                    rows_[static_cast<std::size_t>(children[static_cast<std::size_t>(ci)])];
                if (on_select_) {
                    on_select_(row.id);
                }
                return true;
            }
            return true;
        }
        if (panel.contains(local)) {
            const std::vector<VisualRow> visual = build_visual_rows();
            const int r = local.y - (panel.y + 1);
            if (r >= 0 && r < static_cast<int>(visual.size()) &&
                visual[static_cast<std::size_t>(r)].kind == VisualRow::Kind::Item) {
                selected_ = visual[static_cast<std::size_t>(r)].visible_index;
                const ComposerPaletteRow& row =
                    rows_[static_cast<std::size_t>(visible_[static_cast<std::size_t>(selected_)])];
                if (row.submenu) {
                    if (flyout_parent_ == selected_) {
                        flyout_parent_ = -1;
                    } else {
                        flyout_parent_ = selected_;
                        flyout_selected_ = 0;
                        flyout_scroll_ = 0;
                    }
                } else if (on_select_) {
                    on_select_(row.id);
                }
                mark_dirty();
                return true;
            }
            return true;
        }
        close();
        return false;
    }

    if (mouse->button == tuinator::MouseButton::Left && mouse->action == tuinator::MouseAction::Press) {
        return panel.contains(local) || (!children.empty() && fly.contains(local));
    }

    return false;
}

tuinator::Widget* ComposerPalette::hit_test(tuinator::Point point) {
    if (!open_) {
        return nullptr;
    }
    const tuinator::Point local{point.x - bounds_.x, point.y - bounds_.y};
    if (main_panel_rect().contains(local)) {
        return this;
    }
    const std::vector<int> children = flyout_child_indices();
    if (!children.empty() && flyout_panel_rect().contains(local)) {
        return this;
    }
    return nullptr;
}
