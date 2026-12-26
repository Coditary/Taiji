#pragma once

#include <tuinator/tuinator.hpp>

#include <functional>
#include <string>
#include <vector>

struct ComposerPaletteRow {
    std::string id;
    std::string section;
    std::string icon;
    std::string title;
    std::string subtitle;
    std::string hint;
    bool submenu = false;
    bool checked = false;
    std::string section_title;
    bool active = false;
    bool separator_before = false;
};

class ComposerPalette : public tuinator::Widget {
  public:
    using SelectHandler = std::function<void(const std::string& row_id)>;

    explicit ComposerPalette(tuinator::Theme theme);

    void set_rows(std::vector<ComposerPaletteRow> rows);
    void set_filter(std::string query);
    const std::string& filter() const { return filter_; }
    void set_on_select(SelectHandler handler);
    void set_on_close(std::function<void()> handler);

    bool is_open() const { return open_; }
    void open();
    void close();
    tuinator::Rect panel_bounds() const;
    void set_anchor_x(int x);
    /// Anchor palette bottom-left flush against a host rect (screen coordinates).
    void set_anchor_rect(tuinator::Rect target_frame);
    void set_viewport_bounds(tuinator::Rect viewport);

    void tick(int dt_ms);

    std::string_view widget_type_name() const override { return "ComposerPalette"; }

    tuinator::Size preferred_size() const override;
    void layout(tuinator::Rect bounds) override;
    void paint(tuinator::PaintContext& ctx) const override;
    bool handle_event(const tuinator::Event& event) override;
    /// Key handling while the composer input stays focused (arrow keys, Enter, filter typing).
    bool handle_keypress(const tuinator::KeyPress& key);
    tuinator::Widget* hit_test(tuinator::Point point) override;
    bool captures_keyboard() const override { return open_; }
    bool wants_hover() const override { return open_; }

  private:
    struct VisualRow {
        enum class Kind { SectionHeader, Divider, Item };
        Kind kind = Kind::Item;
        int visible_index = -1;
        std::string text;
    };

    void rebuild_visible();
    std::vector<VisualRow> build_visual_rows() const;
    std::vector<int> flyout_child_indices() const;
    int panel_height() const;
    tuinator::Rect main_panel_rect() const;
    tuinator::Rect flyout_panel_rect() const;

    tuinator::Theme theme_;
    std::vector<ComposerPaletteRow> rows_;
    std::vector<int> visible_;
    std::string filter_;
    int selected_ = 0;
    int list_scroll_ = 0;
    int flyout_parent_ = -1;
    int flyout_selected_ = 0;
    int flyout_scroll_ = 0;
    int anchor_x_ = 0;
    bool has_anchor_rect_ = false;
    tuinator::Rect anchor_rect_{};
    bool has_viewport_ = false;
    tuinator::Rect viewport_{};
    bool open_ = false;
    int open_anim_ms_ = 0;
    SelectHandler on_select_;
    std::function<void()> on_close_;
};
