#pragma once

#include <tuinator/tuinator.hpp>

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
};
