#pragma once

#include <tuinator/tuinator.hpp>

#include <array>
#include <functional>
#include <string>

class SpeechMicButton : public tuinator::Widget {
  public:
    static constexpr std::size_t kMeterBars = 5;

    SpeechMicButton(tuinator::Style normal_style, tuinator::Style recording_style, tuinator::Style hover_style,
                    std::function<void()> on_click);

    void set_recording(bool recording);
    void set_compact_recording(bool compact);
    void set_enabled(bool enabled);
    void set_level(float level, bool speaking);
    void set_elapsed_seconds(int seconds);
    bool recording() const { return recording_; }
    bool compact_recording() const { return compact_recording_; }
    bool speaking() const { return speaking_; }
    float level() const { return level_; }
    int elapsed_seconds() const { return elapsed_seconds_; }

    std::string_view widget_type_name() const override { return "SpeechMicButton"; }
    bool wants_hover() const override { return enabled_; }

    tuinator::Size preferred_size() const override;
    void layout(tuinator::Rect bounds) override;
    void paint(tuinator::PaintContext& ctx) const override;
    bool handle_event(const tuinator::Event& event) override;
    tuinator::Widget* hit_test(tuinator::Point point) override;

  private:
    std::string label_text() const;
    std::string timer_text() const;
    std::string meter_text() const;

    tuinator::Style normal_style_;
    tuinator::Style recording_style_;
    tuinator::Style hover_style_;
    std::function<void()> on_click_;
    bool recording_ = false;
    bool compact_recording_ = false;
    bool enabled_ = true;
    bool hover_ = false;
    bool speaking_ = false;
    float level_ = 0.0f;
    int elapsed_seconds_ = 0;
    std::array<float, kMeterBars> bars_{};
};

class CallToggleButton : public tuinator::Widget {
  public:
    CallToggleButton(tuinator::Style normal_style, tuinator::Style active_style, tuinator::Style hover_style,
                     std::function<void()> on_click);

    void set_active(bool active);
    void set_enabled(bool enabled);
    bool active() const { return active_; }

    std::string_view widget_type_name() const override { return "CallToggleButton"; }
    bool wants_hover() const override { return enabled_; }

    tuinator::Size preferred_size() const override;
    void layout(tuinator::Rect bounds) override;
    void paint(tuinator::PaintContext& ctx) const override;
    bool handle_event(const tuinator::Event& event) override;
    tuinator::Widget* hit_test(tuinator::Point point) override;

  private:
    tuinator::Style normal_style_;
    tuinator::Style active_style_;
    tuinator::Style hover_style_;
    std::function<void()> on_click_;
    bool active_ = false;
    bool enabled_ = true;
    bool hover_ = false;
};
