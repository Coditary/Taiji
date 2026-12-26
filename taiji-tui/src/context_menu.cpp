#include "context_menu.hpp"

#include "ui_theme.hpp"

#include <tuinator/render/text.hpp>

#include <algorithm>
#include <cctype>

namespace {

tuinator::Rgb blend_rgb(tuinator::Rgb a, tuinator::Rgb b, float t) {
    t = std::clamp(t, 0.f, 1.f);
    return {
        static_cast<uint8_t>(a.r + (b.r - a.r) * t),
        static_cast<uint8_t>(a.g + (b.g - a.g) * t),
        static_cast<uint8_t>(a.b + (b.b - a.b) * t),
    };
}

int rgb_luma(tuinator::Rgb c) {
    return (static_cast<int>(c.r) * 299 + static_cast<int>(c.g) * 587 + static_cast<int>(c.b) * 114) / 1000;
}

tuinator::Rgb default_surface_bg() {
    const tuinator::Rgb base = ui_sidebar_bg();
    if (rgb_luma(base) < 128) {
        return blend_rgb(base, tuinator::Rgb{255, 255, 255}, 0.09f);
    }
    return blend_rgb(base, tuinator::Rgb{0, 0, 0}, 0.07f);
}

tuinator::Rgb default_header_bg(tuinator::Rgb surface_bg) {
    return blend_rgb(surface_bg, ui_sidebar_bg(), 0.45f);
}

tuinator::Rgb default_selected_bg(tuinator::Rgb surface_bg) {
    if (rgb_luma(surface_bg) < 128) {
        return blend_rgb(surface_bg, tuinator::Rgb{255, 255, 255}, 0.09f);
    }
    return blend_rgb(surface_bg, tuinator::Rgb{0, 0, 0}, 0.07f);
}

std::string truncate_cols(std::string_view text, int max_cols) {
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
    if (bytes == 0) {
        return "…";
    }
    return std::string(text.substr(0, bytes)) + "…";
}

} // namespace

ContextMenu::ContextMenu(tuinator::Theme theme) : theme_(std::move(theme)) {}

void ContextMenu::set_options(Options options) {
    options_ = std::move(options);
    if (open_) {
        mark_layout_dirty();
    }
}

void ContextMenu::set_title(std::string title) {
    title_ = std::move(title);
    if (open_) {
        mark_layout_dirty();
    }
}

void ContextMenu::set_items(std::vector<Item> items) {
    items_ = std::move(items);
    close();
}

bool ContextMenu::is_destructive_item(const Item& item) const {
    return item.destructive || item.label == "Delete" || item.label == "Remove";
}

bool ContextMenu::is_selectable_item(int index) const {
    return index >= 0 && index < static_cast<int>(items_.size()) &&
           items_[static_cast<std::size_t>(index)].enabled;
}

int ContextMenu::first_enabled_index() const {
    for (int i = 0; i < static_cast<int>(items_.size()); ++i) {
        if (items_[static_cast<std::size_t>(i)].enabled) {
            return i;
        }
    }
    return -1;
}

int ContextMenu::next_enabled_index(int start, int delta) const {
    const int n = static_cast<int>(items_.size());
    if (n <= 0) {
        return -1;
    }
    int cur = (start < 0 || start >= n) ? (delta >= 0 ? -1 : 0) : start;
    for (int step = 0; step < n; ++step) {
        cur = (cur + delta + n) % n;
        if (items_[static_cast<std::size_t>(cur)].enabled) {
            return cur;
        }
    }
    return -1;
}

ContextMenu::Item ContextMenu::make_confirm_item(ContextMenu* menu, tuinator::Point position, std::string label,
                                                 std::function<void()> on_confirm,
                                                 std::function<void()> on_repaint) {
    return Item{
        label,
        [menu, position, label, on_confirm = std::move(on_confirm), on_repaint = std::move(on_repaint)]() {
            if (menu == nullptr) {
                return;
            }
            const bool had_target = menu->has_target_row_;
            const tuinator::Rect saved_target = menu->target_row_;
            menu->set_items({
                Item{"Cancel", []() {}, kNfClose, 'c', false, false, true},
                Item{"Confirm " + label, on_confirm, kNfTrash, 'd', true, true, true},
            });
            if (had_target) {
                menu->show_near(saved_target, position);
            } else {
                menu->show(position);
            }
            if (on_repaint) {
                on_repaint();
            }
        },
        kNfTrash,
        'd',
        true,
        true,
        true,
    };
}

void ContextMenu::set_on_open_changed(std::function<void(bool open)> callback) {
    on_open_changed_ = std::move(callback);
}

tuinator::Point ContextMenu::to_local(tuinator::Point point) const {
    return {point.x - bounds_.x, point.y - bounds_.y};
}

void ContextMenu::show(tuinator::Point position) {
    has_target_row_ = false;
    anchor_ = to_local(position);
    open_ = true;
    active_item_ = first_enabled_index();
    int hit = -1;
    if (hit_panel(anchor_, hit) && is_selectable_item(hit)) {
        active_item_ = hit;
    }
    if (on_open_changed_) {
        on_open_changed_(true);
    }
    mark_layout_dirty();
}

void ContextMenu::show_near(tuinator::Rect target_row, tuinator::Point click_pos) {
    has_target_row_ = true;
    target_row_ = target_row;
    anchor_ = to_local(click_pos);
    open_ = true;
    active_item_ = first_enabled_index();
    if (on_open_changed_) {
        on_open_changed_(true);
    }
    mark_layout_dirty();
}

void ContextMenu::close() {
    if (!open_) {
        return;
    }
    open_ = false;
    has_target_row_ = false;
    active_item_ = -1;
    if (on_open_changed_) {
        on_open_changed_(false);
    }
    mark_layout_dirty();
}

ContextMenu::PanelLayout ContextMenu::panel_layout() const {
    PanelLayout panel;
    if (!open_ || items_.empty()) {
        return panel;
    }

    int max_icon_w = 0;
    int separator_count = 0;
    for (std::size_t i = 0; i < items_.size(); ++i) {
        const Item& item = items_[i];
        if (options_.show_icons && !item.icon.empty()) {
            panel.has_icons = true;
            max_icon_w = std::max(max_icon_w, tuinator::text_display_width(item.icon));
        }
        if (options_.show_shortcuts && item.shortcut != '\0') {
            panel.has_shortcuts = true;
        }
        if (i > 0 && item.separator_before) {
            ++separator_count;
        }
    }

    const int accent_cols = options_.active_accent_bar ? 1 : 0;
    const int left_pad = std::max(0, options_.left_pad_cols);
    const int right_pad = std::max(0, options_.right_pad_cols);
    const int bar_pad = std::max(0, options_.bar_pad_x);
    const int icon_col_w = panel.has_icons ? (max_icon_w + 1) : 0;
    const int shortcut_col_w = panel.has_shortcuts ? 3 : 0; // "  k" right-aligned spacing.

    int width = std::max(10, options_.min_width);
    for (const Item& item : items_) {
        const int row_w = accent_cols + left_pad + bar_pad * 2 + icon_col_w +
                          tuinator::text_display_width(item.label) + shortcut_col_w + right_pad;
        width = std::max(width, row_w);
    }

    if (!title_.empty()) {
        const int max_title = std::max(4, options_.max_title_width);
        const int title_w = std::min(max_title, tuinator::text_display_width(title_));
        width = std::max(width, accent_cols + left_pad + title_w + right_pad + 1);
    }

    panel.width = width;
    // Row 0: header/top padding; items + dividers; optional bottom 1-row padding.
    const int bottom_pad = options_.bottom_padding_row ? 1 : 0;
    panel.height = 1 + static_cast<int>(items_.size()) + separator_count + bottom_pad;

    if (has_target_row_) {
        const tuinator::Point local_row{target_row_.x - bounds_.x, target_row_.y - bounds_.y};
        panel.x = options_.overhang_target_row ? (local_row.x + std::max(0, target_row_.width - 2)) : local_row.x;
        panel.y = local_row.y + std::max(1, target_row_.height);

        if (bounds_.height > 0 && panel.y + panel.height > bounds_.height) {
            const int above_y = local_row.y - panel.height;
            if (above_y >= 0) {
                panel.y = above_y;
            } else {
                panel.y = std::max(0, bounds_.height - panel.height);
            }
        }
        if (bounds_.width > 0 && panel.x + panel.width > bounds_.width) {
            panel.x = std::max(0, bounds_.width - panel.width);
        }
    } else {
        panel.x = anchor_.x;
        panel.y = anchor_.y;
        if (bounds_.width > 0 && panel.x + panel.width > bounds_.width) {
            panel.x = std::max(0, bounds_.width - panel.width);
        }
        if (bounds_.height > 0 && panel.y + panel.height > bounds_.height) {
            panel.y = std::max(0, bounds_.height - panel.height);
        }
    }

    return panel;
}

tuinator::Rect ContextMenu::panel_bounds() const {
    const PanelLayout panel = panel_layout();
    if (panel.width <= 0 || panel.height <= 0) {
        return {};
    }
    return {bounds_.x + panel.x, bounds_.y + panel.y, panel.width, panel.height};
}

int ContextMenu::item_at_visual_row(int visual_row) const {
    if (visual_row < 0) {
        return -1;
    }
    int visual = 0;
    for (int i = 0; i < static_cast<int>(items_.size()); ++i) {
        if (i > 0 && items_[static_cast<std::size_t>(i)].separator_before) {
            if (visual == visual_row) {
                return -1; // Separator row is non-interactive.
            }
            ++visual;
        }
        if (visual == visual_row) {
            return i;
        }
        ++visual;
    }
    return -1;
}

tuinator::Size ContextMenu::preferred_size() const {
    const PanelLayout panel = panel_layout();
    if (!open_) {
        return {0, 0};
    }
    return {panel.width, panel.height};
}

void ContextMenu::paint(tuinator::PaintContext& ctx) const {
    if (!open_ || items_.empty()) {
        return;
    }

    const PanelLayout panel = panel_layout();
    if (panel.width <= 0 || panel.height <= 0) {
        return;
    }

    tuinator::Canvas& canvas = ctx.canvas;
    const tuinator::Rect box{panel.x, panel.y, panel.width, panel.height};

    const tuinator::Rgb surface_bg = options_.surface_bg.value_or(default_surface_bg());
    const tuinator::Rgb hdr_bg = options_.header_bg.value_or(default_header_bg(surface_bg));
    const tuinator::Rgb active_normal_bg = options_.selected_bg.value_or(default_selected_bg(surface_bg));
    const tuinator::Rgb accent_bar_fg = options_.accent_bar_fg.value_or(ui_session_active_bar());
    const tuinator::Rgb danger_fg = options_.danger_fg.value_or(ui_danger());
    const tuinator::Rgb text_fg = options_.text_fg.value_or(ui_text());
    const tuinator::Rgb hint_fg = options_.hint_fg.value_or(ui_secondary_text());
    const tuinator::Rgb divider_fg =
        options_.divider_fg.value_or(blend_rgb(surface_bg, ui_border_chrome(), 0.45f));

    tuinator::Style panel_bg;
    panel_bg.background_rgb = surface_bg;
    panel_bg.foreground_rgb = text_fg;

    tuinator::Style header_style;
    header_style.background_rgb = hdr_bg;
    header_style.foreground_rgb = blend_rgb(hdr_bg, text_fg, 0.65f);
    header_style.bold = true;

    tuinator::Style divider_style = panel_bg;
    divider_style.foreground_rgb = divider_fg;

    const int accent_cols = options_.active_accent_bar ? 1 : 0;
    const int left_pad = std::max(0, options_.left_pad_cols);
    const int right_pad = std::max(0, options_.right_pad_cols);
    const int bar_pad = std::max(0, options_.bar_pad_x);

    int max_icon_w = 0;
    if (options_.show_icons) {
        for (const Item& item : items_) {
            if (!item.icon.empty()) {
                max_icon_w = std::max(max_icon_w, tuinator::text_display_width(item.icon));
            }
        }
    }
    const int icon_col_w = panel.has_icons ? (max_icon_w + 1) : 0;

    canvas.with_clip(box, [&](tuinator::Canvas& clipped) {
        const tuinator::Rect inner{0, 0, panel.width, panel.height};
        clipped.fill_rect(inner, ' ', panel_bg);

        const int bar_x = accent_cols + left_pad;
        const int bar_width = std::max(0, panel.width - bar_x - right_pad);

        // Top row: slightly darker header strip with dimmed target name (no accent bar).
        if (!title_.empty()) {
            clipped.fill_rect({0, 0, panel.width, 1}, ' ', header_style);
            const int max_title_w =
                std::min(std::max(4, options_.max_title_width), std::max(0, panel.width - bar_x - right_pad));
            if (max_title_w > 0) {
                clipped.draw_text({bar_x, 0}, truncate_cols(title_, max_title_w), header_style);
            }
        }

        const tuinator::Rgb active_danger_bg = blend_rgb(surface_bg, danger_fg, 0.22f);

        int visual_y = 1;
        for (int i = 0; i < static_cast<int>(items_.size()); ++i) {
            const Item& item = items_[static_cast<std::size_t>(i)];

            if (i > 0 && item.separator_before) {
                if (bar_width > 0) {
                    std::string rule;
                    rule.reserve(static_cast<std::size_t>(bar_width) * 3);
                    for (int x = 0; x < bar_width; ++x) {
                        rule += "─";
                    }
                    clipped.draw_text({bar_x, visual_y}, rule, divider_style);
                }
                ++visual_y;
            }

            const bool selected = item.enabled && i == active_item_;
            const bool destructive = is_destructive_item(item);

            tuinator::Style row_style = panel_bg;
            if (!item.enabled) {
                row_style.foreground_rgb = hint_fg;
                row_style.background_rgb = surface_bg;
                row_style.dim = true;
            } else if (destructive) {
                row_style.foreground_rgb = danger_fg;
                row_style.background_rgb = selected ? active_danger_bg : surface_bg;
                row_style.bold = selected;
            } else if (selected) {
                row_style.foreground_rgb = text_fg;
                row_style.background_rgb = active_normal_bg;
                row_style.bold = true;
            } else {
                row_style.foreground_rgb = text_fg;
                row_style.background_rgb = surface_bg;
            }

            if (selected) {
                clipped.fill_rect({0, visual_y, panel.width, 1}, ' ', row_style);
                if (options_.active_accent_bar) {
                    tuinator::Style active_bar = row_style;
                    active_bar.foreground_rgb = destructive ? danger_fg : accent_bar_fg;
                    active_bar.bold = true;
                    clipped.draw_text({0, visual_y}, "▎", active_bar);
                }
            }

            const int content_left = bar_x + bar_pad;
            const int content_right = bar_x + bar_width - bar_pad;

            int text_x = content_left;
            if (panel.has_icons) {
                if (!item.icon.empty()) {
                    tuinator::Style icon_style = row_style;
                    if (item.enabled && !destructive && !selected) {
                        icon_style.foreground_rgb = blend_rgb(surface_bg, text_fg, 0.72f);
                    }
                    clipped.draw_text({text_x, visual_y}, item.icon, icon_style);
                }
                text_x += icon_col_w;
            }

            const bool show_key = options_.show_shortcuts && item.shortcut != '\0';
            const int shortcut_reserve = show_key ? 2 : 0;
            const int max_label_w = std::max(0, content_right - text_x - shortcut_reserve);
            if (max_label_w > 0) {
                clipped.draw_text({text_x, visual_y}, truncate_cols(item.label, max_label_w), row_style);
            }

            if (show_key && content_right - 1 >= text_x) {
                tuinator::Style hint_style = row_style;
                hint_style.bold = false;
                const tuinator::Rgb row_bg = row_style.background_rgb.value_or(surface_bg);
                if (!item.enabled) {
                    hint_style.foreground_rgb = hint_fg;
                    hint_style.dim = true;
                } else if (destructive) {
                    hint_style.foreground_rgb = blend_rgb(row_bg, danger_fg, selected ? 0.75f : 0.55f);
                } else if (selected) {
                    hint_style.foreground_rgb = blend_rgb(row_bg, text_fg, 0.65f);
                } else {
                    hint_style.foreground_rgb = hint_fg;
                }
                clipped.draw_text({content_right - 1, visual_y}, std::string(1, item.shortcut), hint_style);
            }

            ++visual_y;
        }
    });
}

bool ContextMenu::hit_panel(tuinator::Point local, int& item_index) const {
    const PanelLayout panel = panel_layout();
    if (local.x >= panel.x && local.x < panel.x + panel.width && local.y >= panel.y &&
        local.y < panel.y + panel.height) {
        item_index = item_at_visual_row(local.y - panel.y - 1);
        return true;
    }
    item_index = -1;
    return false;
}

void ContextMenu::set_active_item(int index) {
    if (!is_selectable_item(index) || index == active_item_) {
        return;
    }
    active_item_ = index;
    mark_panel_dirty();
}

void ContextMenu::mark_panel_dirty() {
    const tuinator::Rect panel = panel_bounds();
    if (panel.width <= 0 || panel.height <= 0) {
        mark_dirty();
        return;
    }
    if (on_dirty_) {
        on_dirty_(panel);
        return;
    }
    mark_dirty();
}

tuinator::Widget* ContextMenu::hit_test(tuinator::Point point) {
    if (!open_ || !bounds_.contains(point)) {
        return nullptr;
    }
    return this;
}

void ContextMenu::activate_item(int index) {
    if (!is_selectable_item(index)) {
        return;
    }
    const auto action = items_[static_cast<std::size_t>(index)].action;
    const bool was_open = open_;
    open_ = false;
    active_item_ = -1;
    if (action) {
        action();
    }
    if (!open_) {
        has_target_row_ = false;
        if (was_open && on_open_changed_) {
            on_open_changed_(false);
        }
        mark_layout_dirty();
    }
}

bool ContextMenu::handle_event(const tuinator::Event& event) {
    if (!open_) {
        return false;
    }

    if (const auto* mouse = std::get_if<tuinator::MouseEvent>(&event)) {
        const tuinator::Point local = to_local(mouse->position);

        if (mouse->action == tuinator::MouseAction::Move) {
            int item_index = -1;
            if (hit_panel(local, item_index) && is_selectable_item(item_index)) {
                set_active_item(item_index);
            }
            return true;
        }

        if (mouse->action != tuinator::MouseAction::Click && mouse->action != tuinator::MouseAction::Release) {
            return true;
        }

        int item_index = -1;
        if (!hit_panel(local, item_index)) {
            close();
            return true;
        }

        if (is_selectable_item(item_index)) {
            set_active_item(item_index);
            activate_item(item_index);
        }
        return true;
    }

    const auto* key = std::get_if<tuinator::KeyPress>(&event);
    if (!key) {
        return true;
    }

    if (key->key == tuinator::Key::Escape) {
        close();
        return true;
    }
    if (key->key == tuinator::Key::Up) {
        const int next = next_enabled_index(active_item_, -1);
        if (next >= 0) {
            set_active_item(next);
        }
        return true;
    }
    if (key->key == tuinator::Key::Down) {
        const int next = next_enabled_index(active_item_, 1);
        if (next >= 0) {
            set_active_item(next);
        }
        return true;
    }
    if (key->key == tuinator::Key::Enter) {
        activate_item(active_item_);
        return true;
    }

    if (!key->ctrl && !key->alt && key->character != '\0') {
        const unsigned char pressed =
            static_cast<unsigned char>(std::tolower(static_cast<unsigned char>(key->character)));
        for (int i = 0; i < static_cast<int>(items_.size()); ++i) {
            const Item& item = items_[static_cast<std::size_t>(i)];
            if (item.enabled && item.shortcut != '\0' &&
                static_cast<unsigned char>(std::tolower(static_cast<unsigned char>(item.shortcut))) == pressed) {
                set_active_item(i);
                activate_item(i);
                return true;
            }
        }
    }

    return true;
}
