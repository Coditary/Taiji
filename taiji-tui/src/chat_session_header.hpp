#pragma once

#include <tuinator/tuinator.hpp>

#include <functional>
#include <string>

class ChatSessionHeader : public tuinator::Widget {
  public:
    explicit ChatSessionHeader(tuinator::Theme theme);

    void set_project_name(std::string name);
    void set_session_name(std::string name);
    void set_template_persona(std::string label, const std::string& theme_color_hex);
    void set_read_only_badge(bool show);
    void set_left_sidebar_collapsed(bool collapsed);
    void set_right_sidebar_collapsed(bool collapsed);
    void set_on_toggle_left_sidebar(std::function<void()> callback);
    void set_on_toggle_right_sidebar(std::function<void()> callback);
    tuinator::Rect left_toggle_bounds() const;
    tuinator::Rect right_toggle_bounds() const;
    void tick_persona_pulse(int interval_ms);
    void trigger_response_ready_pulse();
    bool needs_animation_tick() const { return persona_pulse_ms_ > 0 || ready_pulse_ms_ > 0; }

    std::string_view widget_type_name() const override { return "ChatSessionHeader"; }

    tuinator::Size preferred_size() const override;
    void layout(tuinator::Rect bounds) override;
    void paint(tuinator::PaintContext& ctx) const override;
    bool handle_event(const tuinator::Event& event) override;

  private:
    static constexpr int kToggleWidth = 3; // " ◧ " / " ◨ "

    tuinator::Theme theme_;
    std::string project_;
    std::string session_;
    std::string template_persona_;
    tuinator::Rgb template_persona_rgb_{203, 166, 247};
    bool template_persona_rgb_set_ = false;
    bool read_only_badge_ = false;
    bool left_sidebar_collapsed_ = false;
    bool right_sidebar_collapsed_ = false;
    bool left_hovered_ = false;
    bool right_hovered_ = false;
    bool suppress_release_ = false;
    int pressed_button_ = 0; // 0 none, 1 left, 2 right
    std::function<void()> on_toggle_left_sidebar_;
    std::function<void()> on_toggle_right_sidebar_;
    int persona_pulse_ms_ = 0;
    int ready_pulse_ms_ = 0;
};
