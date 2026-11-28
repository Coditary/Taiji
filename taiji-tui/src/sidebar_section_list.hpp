#pragma once

#include <tuinator/tuinator.hpp>

#include <chrono>
#include <functional>
#include <string>
#include <vector>

/// Sidebar block with a section heading and one row per item, matching MCP and todos.
class SidebarSectionList : public tuinator::Widget {
  public:
    explicit SidebarSectionList(tuinator::Theme theme);

    void set_title(std::string title);
    void set_count_pattern(std::string pattern);
    void set_empty_text(std::string text);
    void set_items(std::vector<std::string> items);

    std::string heading() const;
    const std::string& empty_text() const { return empty_text_; }
    const std::vector<std::string>& items() const { return items_; }
    bool collapsed() const { return collapsed_; }
    int selected_index() const { return selected_; }
    void set_selected_index(int index);
    void set_on_item_selected(std::function<void(int)> callback);
    void set_on_item_double_clicked(std::function<void(int)> callback);

    std::string_view widget_type_name() const override { return "SidebarSectionList"; }

    tuinator::Size preferred_size() const override;
    void layout(tuinator::Rect bounds) override;
    void paint(tuinator::PaintContext& ctx) const override;
    bool handle_event(const tuinator::Event& event) override;

  private:
    tuinator::Theme theme_;
    std::string title_;
    std::string count_pattern_;
    std::string empty_text_;
    std::vector<std::string> items_;
    bool collapsed_ = false;
    int selected_ = -1;
    int last_click_index_ = -1;
    std::chrono::steady_clock::time_point last_click_at_{};
    std::function<void(int)> on_item_selected_;
    std::function<void(int)> on_item_double_clicked_;
};
