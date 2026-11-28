#pragma once

#include <tuinator/tuinator.hpp>

#include <string>

class SidebarKvRow : public tuinator::Widget {
  public:
    explicit SidebarKvRow(tuinator::Theme theme, std::string title);

    void set_title(std::string title);
    const std::string& title() const { return title_; }
    void set_empty_value(std::string text);
    void set_detail(std::string detail);
    const std::string& detail() const { return detail_; }
    void set_collapse_when_empty(bool collapse);
    bool folded() const { return is_folded(); }

    std::string_view widget_type_name() const override { return "SidebarKvRow"; }

    tuinator::Size preferred_size() const override;
    void layout(tuinator::Rect bounds) override;
    void paint(tuinator::PaintContext& ctx) const override;
    bool handle_event(const tuinator::Event& event) override;

  private:
    bool is_folded() const;
    int entry_count() const;

    tuinator::Theme theme_;
    std::string title_;
    std::string empty_value_;
    std::string detail_;
    bool collapse_when_empty_ = true;
    bool user_collapsed_ = false;
    bool opened_while_empty_ = false;
};
