#pragma once

#include <tuinator/tuinator.hpp>

#include <string>
#include <vector>

class McpServerList : public tuinator::Widget {
  public:
    explicit McpServerList(tuinator::Theme theme);

    void set_servers(std::vector<std::string> names);
    void set_status_line(std::string text);
    void set_header_badge(std::string badge, std::string kind = "");
    void set_tool_count(int count);
    void set_active_server(const std::string& name);
    void clear_active_server();
    void tick(int dt_ms);
    bool has_active_animation() const { return !active_server_.empty(); }
    bool collapsed() const { return collapsed_; }
    void set_default_collapsed(bool collapsed);
    int count() const { return static_cast<int>(servers_.size()); }
    const std::vector<std::string>& servers() const { return servers_; }

    std::string_view widget_type_name() const override { return "McpServerList"; }

    tuinator::Size preferred_size() const override;
    void layout(tuinator::Rect bounds) override;
    void paint(tuinator::PaintContext& ctx) const override;
    bool handle_event(const tuinator::Event& event) override;

  private:
    int row_at_y(int local_y) const;

    tuinator::Theme theme_;
    std::vector<std::string> servers_;
    std::string status_line_;
    std::string header_badge_;
    std::string header_badge_kind_;
    int tool_count_ = 0;
    int hovered_row_ = -1;
    int selected_row_ = -1;
    std::string active_server_;
    int active_pulse_ms_ = 0;
    bool collapsed_ = false;
};
