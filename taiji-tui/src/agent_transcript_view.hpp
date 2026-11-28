#pragma once

#include <tuinator/tuinator.hpp>

#include <string>
#include <vector>

/// Read-only overlay of one agent's stored text. It accepts no typing.
class AgentTranscriptView : public tuinator::Widget {
  public:
    explicit AgentTranscriptView(tuinator::Theme theme);

    bool is_open() const { return open_; }
    const std::string& title() const { return title_; }
    const std::string& body() const { return body_; }

    void open(std::string title, std::string body, tuinator::Rect viewport);
    void close();

    std::string_view widget_type_name() const override { return "AgentTranscriptView"; }

    tuinator::Size preferred_size() const override;
    void layout(tuinator::Rect bounds) override;
    void paint(tuinator::PaintContext& ctx) const override;
    bool handle_event(const tuinator::Event& event) override;
    tuinator::Widget* hit_test(tuinator::Point point) override;
    tuinator::Widget* hit_test_focusable(tuinator::Point point) override;
    bool captures_keyboard() const override { return open_; }

  private:
    tuinator::Rect panel_bounds() const;
    void rebuild_lines();

    tuinator::Theme theme_;
    bool open_ = false;
    std::string title_;
    std::string body_;
    std::vector<std::string> lines_;
    int scroll_ = 0;
    tuinator::Rect viewport_{};
};
