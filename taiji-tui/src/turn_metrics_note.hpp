#pragma once

#include "ui_chat_column.hpp"
#include "ui_error.hpp"

#include <tuinator/tuinator.hpp>

#include <cstddef>
#include <functional>
#include <string>
#include <vector>

class TurnMetricsNote : public tuinator::Widget {
  public:
    enum class Action { Speak, Redo, Copy, Branch, PrevVersion, NextVersion };

    TurnMetricsNote(tuinator::Theme theme, std::function<void(Action)> on_action);

    void set_content(std::string metrics_text, bool actions_visible, std::size_t version_index,
                     std::size_t version_count, std::string agent_label = "", std::string model_label = "");
    void set_status_note(std::string note, UiErrorSeverity severity, std::string raw_detail = "",
                         bool details_expanded = false, std::function<void()> on_toggle_details = {});
    void clear();
    void set_wrap_width(int width);
    void set_right_inset(int columns);
    bool set_actions_hover(bool hovered);
    void set_speaking(bool speaking);
    bool is_speaking() const { return speaking_; }
    int speak_x_for_test() const { return speak_x(); }
    static int reserved_right_width(bool actions_visible, std::size_t version_count);

    std::string_view widget_type_name() const override { return "TurnMetricsNote"; }

    tuinator::Size preferred_size() const override;
    void layout(tuinator::Rect bounds) override;
    void paint(tuinator::PaintContext& ctx) const override;
    bool handle_event(const tuinator::Event& event) override;
    bool wants_hover() const override { return actions_enabled_ || !status_raw_detail_.empty(); }

  private:
    std::vector<std::string> metric_lines() const;
    int actions_cluster_width() const;
    int actions_cluster_start_x() const;
    int speak_x() const;
    int redo_x() const;
    int copy_x() const;
    int branch_x() const;
    int primary_actions_width() const;
    int prev_x() const;
    int version_label_x() const;
    int next_x() const;
    std::string version_label() const;
    ChatStreamLayout chat_stream_layout() const;
    int content_right_x() const;
    int metrics_x() const;
    int metrics_max_width() const;
    bool show_primary_actions() const;
    std::vector<std::string> wrapped_raw_detail_lines(int max_cols) const;
    int status_toggle_row() const;

    tuinator::Theme theme_;
    tuinator::Style style_;
    std::function<void(Action)> on_action_;
    std::string metrics_text_;
    std::string agent_label_;
    std::string model_label_;
    std::string status_note_;
    UiErrorSeverity status_severity_ = UiErrorSeverity::Info;
    std::string status_raw_detail_;
    bool status_details_expanded_ = false;
    std::function<void()> on_toggle_details_;
    bool actions_enabled_ = false;
    bool actions_hover_ = false;
    bool speaking_ = false;
    std::size_t version_index_ = 0;
    std::size_t version_count_ = 0;
    int wrap_width_hint_ = 0;
    int right_inset_ = 1;
};
