#pragma once

#include "ui_panel_box.hpp"

#include <memory>
#include <string>
#include <vector>

/// Vertical stack of sidebar sections with a divider between each one.
/// The heading of a section can be dragged to change the order.
class SidebarSectionColumn : public SidebarPanelVBox {
  public:
    explicit SidebarSectionColumn(tuinator::Theme theme);

    void add_section(std::string id, std::unique_ptr<tuinator::Widget> section);
    /// Loads a previously saved order from this file and writes back after a drag.
    void set_order_path(std::string path);
    const std::vector<std::string>& order() const { return ids_; }

    std::string_view widget_type_name() const override { return "SidebarSectionColumn"; }
    bool captures_pointer() const override { return armed_; }
    bool pointer_active() const override { return armed_; }
    tuinator::Widget* hit_test(tuinator::Point point) override;
    bool handle_event(const tuinator::Event& event) override;

  private:
    tuinator::Widget* section_widget(int index) const;
    int heading_index(tuinator::Point position) const;
    int section_index_at(int y) const;
    void move_section(int from, int to);
    void load_order();
    void save_order() const;

    tuinator::Theme theme_;
    std::vector<std::string> ids_;
    std::string order_path_;
    bool armed_ = false;
    bool dragging_ = false;
    int drag_index_ = -1;
    int press_y_ = 0;
};

/// User config file for the sidebar section order, or the TAIJI_SIDEBAR_ORDER_PATH override.
std::string sidebar_section_order_path();
