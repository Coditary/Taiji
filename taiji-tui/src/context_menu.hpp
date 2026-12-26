#pragma once

#include <tuinator/tuinator.hpp>

#include <functional>
#include <optional>
#include <string>
#include <vector>

/// Reusable borderless right-click context menu with configurable layout, theme overrides,
/// optional Nerd Font icons, right-aligned single-key shortcuts, dividers, destructive rows,
/// disabled entries, and an active-row left accent bar (`▎`).
class ContextMenu : public tuinator::Widget {
  public:
    struct Options {
        int min_width = 22;
        int max_title_width = 22;
        int left_pad_cols = 1;
        int right_pad_cols = 1;
        int bar_pad_x = 1;
        bool show_icons = true;
        bool show_shortcuts = true;
        bool bottom_padding_row = true;
        bool active_accent_bar = true;
        /// When true, `show_near()` shifts right so the menu overhangs the target container edge.
        bool overhang_target_row = true;

        // Optional RGB overrides (defaults derive dynamically from the active UI theme).
        std::optional<tuinator::Rgb> surface_bg;
        std::optional<tuinator::Rgb> header_bg;
        std::optional<tuinator::Rgb> selected_bg;
        std::optional<tuinator::Rgb> accent_bar_fg;
        std::optional<tuinator::Rgb> danger_fg;
        std::optional<tuinator::Rgb> divider_fg;
        std::optional<tuinator::Rgb> text_fg;
        std::optional<tuinator::Rgb> hint_fg;
    };

    struct Item {
        std::string label;
        std::function<void()> action;
        std::string icon;
        char shortcut = '\0';
        bool destructive = false;
        bool separator_before = false;
        bool enabled = true;
    };

    explicit ContextMenu(tuinator::Theme theme);

    void set_options(Options options);
    const Options& options() const { return options_; }

    void set_title(std::string title);
    void set_items(std::vector<Item> items);
    void set_on_open_changed(std::function<void(bool open)> callback);
    void show(tuinator::Point position);
    /// Position menu one row below `target_row` (optionally overhanging its right edge).
    void show_near(tuinator::Rect target_row, tuinator::Point click_pos);
    void close();
    bool is_open() const { return open_; }

    /// Build a menu item that prompts with Cancel / Confirm <label> before running `on_confirm`.
    static Item make_confirm_item(ContextMenu* menu, tuinator::Point position, std::string label,
                                  std::function<void()> on_confirm, std::function<void()> on_repaint = {});

    std::string_view widget_type_name() const override { return "ContextMenu"; }
    tuinator::Size preferred_size() const override;
    void paint(tuinator::PaintContext& ctx) const override;
    bool handle_event(const tuinator::Event& event) override;
    tuinator::Widget* hit_test(tuinator::Point point) override;
    bool wants_full_screen() const override { return true; }
    bool captures_pointer() const override { return open_; }
    bool captures_keyboard() const override { return open_; }
    bool wants_hover() const override { return open_; }

  private:
    struct PanelLayout {
        int x = 0;
        int y = 0;
        int width = 0;
        int height = 0;
        bool has_icons = false;
        bool has_shortcuts = false;
    };

    tuinator::Point to_local(tuinator::Point point) const;
    PanelLayout panel_layout() const;
    tuinator::Rect panel_bounds() const;
    int item_at_visual_row(int visual_row) const;
    bool hit_panel(tuinator::Point local, int& item_index) const;
    int first_enabled_index() const;
    int next_enabled_index(int start, int delta) const;
    void set_active_item(int index);
    void mark_panel_dirty();
    void activate_item(int index);
    bool is_destructive_item(const Item& item) const;
    bool is_selectable_item(int index) const;

    tuinator::Theme theme_;
    Options options_{};
    std::string title_;
    std::vector<Item> items_;
    tuinator::Point anchor_{};
    bool has_target_row_ = false;
    tuinator::Rect target_row_{};
    int active_item_ = -1;
    bool open_ = false;
    std::function<void(bool open)> on_open_changed_;
};
