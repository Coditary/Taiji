#pragma once

#include <tuinator/tuinator.hpp>

#include <memory>
#include <string>
#include <vector>

/// Collapsible right-sidebar section that nests Tools, MCP, Decisions, Skills, and LSP.
class SidebarCapabilitiesSection : public tuinator::Widget {
  public:
    explicit SidebarCapabilitiesSection(tuinator::Theme theme);

    void set_title(std::string title);
    void set_count_pattern(std::string pattern);
    void add_subsection(std::unique_ptr<tuinator::Widget> child);

    bool collapsed() const { return collapsed_; }
    void set_collapsed(bool collapsed);
    int total_count() const;
    int full_total_count() const;
    std::string heading() const;

    std::string_view widget_type_name() const override { return "SidebarCapabilitiesSection"; }

    tuinator::Size preferred_size() const override;
    void layout(tuinator::Rect bounds) override;
    void paint(tuinator::PaintContext& ctx) const override;
    bool handle_event(const tuinator::Event& event) override;
    tuinator::Widget* hit_test(tuinator::Point point) override;
    tuinator::Widget* hit_test_focusable(tuinator::Point point) override;
    void collect_focusable(std::vector<tuinator::Widget*>& out) override;
    void for_each_child(const std::function<void(tuinator::Widget*)>& visitor) override;
    void for_each_child(const std::function<void(const tuinator::Widget*)>& visitor) const override;
    void for_each_descendant(const std::function<void(tuinator::Widget*)>& visitor) override;
    void for_each_descendant(const std::function<void(const tuinator::Widget*)>& visitor) const override;

  private:
    tuinator::Theme theme_;
    std::string title_ = "CAPABILITIES";
    std::string count_pattern_ = "CAPABILITIES ({count})";
    bool collapsed_ = true;
    std::vector<std::unique_ptr<tuinator::Widget>> children_;
};
