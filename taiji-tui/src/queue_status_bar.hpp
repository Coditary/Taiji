#pragma once

#include <tuinator/tuinator.hpp>

#include <cstddef>
#include <functional>
#include <optional>
#include <string>
#include <utility>
#include <vector>

class QueueStatusBar : public tuinator::Widget {
  public:
    struct Callbacks {
        std::function<void(std::size_t index)> on_pop;
        std::function<void(std::size_t index)> on_send_now;
        std::function<void(std::size_t index)> on_delete;
        std::function<void()> on_clear_all;
        std::function<void(bool expanded)> on_toggle;
    };

    QueueStatusBar(tuinator::Theme theme, Callbacks callbacks);

    void set_items(std::vector<std::string> items);
    void set_editing_index(std::optional<std::size_t> index);
    std::optional<std::size_t> editing_index() const { return editing_index_; }
    void set_expanded(bool expanded);
    bool is_expanded() const { return expanded_; }
    void set_wrap_width(int width);

    /// Local x columns inside the framed composer input where vertical borders join with '┴'.
    std::optional<std::pair<int, int>> top_border_junctions() const;

    /// Global hit-test rectangles for interactive controls (empty when hidden/inactive).
    tuinator::Rect tab_bounds() const;
    tuinator::Rect header_toggle_bounds() const;
    tuinator::Rect header_pop_bounds() const;
    tuinator::Rect header_clear_bounds() const;
    tuinator::Rect row_bounds(std::size_t item_index) const;
    tuinator::Rect row_pop_bounds(std::size_t item_index) const;
    tuinator::Rect row_send_bounds(std::size_t item_index) const;
    tuinator::Rect row_delete_bounds(std::size_t item_index) const;

    std::string_view widget_type_name() const override { return "QueueStatusBar"; }

    tuinator::Size preferred_size() const override;
    void layout(tuinator::Rect bounds) override;
    void paint(tuinator::PaintContext& ctx) const override;
    bool handle_event(const tuinator::Event& event) override;
    bool wants_hover() const override { return visible_; }

  private:
    enum class HoverControl {
        None,
        Tab,
        HeaderToggle,
        HeaderPop,
        HeaderClear,
        RowPop,
        RowSend,
        RowDelete,
    };

    struct BoxSpan {
        int left = 0;  // local to widget bounds
        int right = 0; // inclusive, local to widget bounds
    };

    struct HeaderLayout {
        BoxSpan span;
        tuinator::Rect toggle; // local to widget
        tuinator::Rect pop;    // local to widget
        tuinator::Rect clear;  // local to widget
        std::string pop_label;
        std::string clear_label;
    };

    struct RowActions {
        tuinator::Rect pop;    // local to widget
        tuinator::Rect send;   // local to widget
        tuinator::Rect del;    // local to widget
    };

    int visible_row_count() const;
    int max_scroll_offset() const;
    BoxSpan collapsed_span(int width) const;
    BoxSpan expanded_span(int width) const;
    std::string collapsed_label() const;
    HeaderLayout compute_header_layout(int width) const;
    RowActions compute_row_actions(int width, int local_y) const;
    tuinator::Rect to_global(const tuinator::Rect& local) const;
    void update_hover(tuinator::Point global);
    bool activate_at(tuinator::Point global);
    void toggle_expanded();

    tuinator::Theme theme_;
    Callbacks callbacks_;
    std::vector<std::string> items_;
    std::optional<std::size_t> editing_index_;
    bool expanded_ = false;
    int scroll_offset_ = 0;
    int wrap_width_hint_ = 0;
    bool visible_ = false;
    int hovered_row_ = -1;
    HoverControl hover_control_ = HoverControl::None;
    bool suppress_release_ = false;
};
