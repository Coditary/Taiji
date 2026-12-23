#include "speech_mic_button.hpp"

#include "ui_test_ids.hpp"
#include "ui_theme.hpp"

#include <tuinator/render/text.hpp>

#include <algorithm>
#include <cmath>
#include <cstdio>

namespace {

constexpr const char* kBarGlyphs[] = {"▁", "▂", "▃", "▄", "▅", "▆", "▇", "█"};
constexpr std::size_t kBarGlyphCount = sizeof(kBarGlyphs) / sizeof(kBarGlyphs[0]);

const char* bar_glyph_for(float level) {
    const float clamped = std::clamp(level, 0.0f, 1.0f);
    const std::size_t idx = static_cast<std::size_t>(std::lround(clamped * static_cast<float>(kBarGlyphCount - 1)));
    return kBarGlyphs[std::min(idx, kBarGlyphCount - 1)];
}

} // namespace

SpeechMicButton::SpeechMicButton(tuinator::Style normal_style, tuinator::Style recording_style,
                                 tuinator::Style hover_style, std::function<void()> on_click)
    : normal_style_(std::move(normal_style)), recording_style_(std::move(recording_style)),
      hover_style_(std::move(hover_style)), on_click_(std::move(on_click)) {
    set_test_id(taiji::ui::test_id::kSpeechMic);
}

void SpeechMicButton::set_recording(bool recording) {
    if (recording_ == recording) {
        return;
    }
    recording_ = recording;
    if (!recording_) {
        speaking_ = false;
        level_ = 0.0f;
        elapsed_seconds_ = 0;
        bars_.fill(0.0f);
    }
    mark_dirty();
    mark_layout_dirty();
}

void SpeechMicButton::set_compact_recording(bool compact) {
    if (compact_recording_ == compact) {
        return;
    }
    compact_recording_ = compact;
    if (recording_) {
        mark_dirty();
        mark_layout_dirty();
    }
}

void SpeechMicButton::set_enabled(bool enabled) {
    if (enabled_ == enabled) {
        return;
    }
    enabled_ = enabled;
    mark_dirty();
    mark_layout_dirty();
}

void SpeechMicButton::set_level(float level, bool speaking) {
    const float clamped = std::clamp(level, 0.0f, 1.0f);
    level_ = clamped;
    speaking_ = recording_ && speaking;
    for (std::size_t i = 0; i + 1 < kMeterBars; ++i) {
        bars_[i] = bars_[i + 1];
    }
    bars_[kMeterBars - 1] = clamped;
    mark_dirty();
}

void SpeechMicButton::set_elapsed_seconds(int seconds) {
    const int clamped = std::max(0, seconds);
    if (elapsed_seconds_ == clamped) {
        return;
    }
    elapsed_seconds_ = clamped;
    mark_dirty();
    if (recording_) {
        mark_layout_dirty();
    }
}

std::string SpeechMicButton::timer_text() const {
    const int secs = std::max(0, elapsed_seconds_);
    char buf[16];
    std::snprintf(buf, sizeof(buf), "%d:%02d", secs / 60, secs % 60);
    return std::string(buf);
}

std::string SpeechMicButton::meter_text() const {
    std::string out;
    out.reserve(kMeterBars * 3);
    for (float v : bars_) {
        out += bar_glyph_for(v);
    }
    return out;
}

std::string SpeechMicButton::label_text() const {
    if (!recording_ || compact_recording_) {
        return std::string(" ") + kNfMicrophone + " ";
    }
    return std::string(" ") + timer_text() + " " + meter_text() + " " + kNfMicrophone + " ";
}

tuinator::Size SpeechMicButton::preferred_size() const {
    const int w = tuinator::text_display_width(label_text());
    return {w, 1};
}

void SpeechMicButton::layout(tuinator::Rect bounds) {
    bounds_ = bounds;
}

void SpeechMicButton::paint(tuinator::PaintContext& ctx) const {
    if (bounds_.width <= 0 || bounds_.height <= 0) {
        return;
    }

    const tuinator::Rgb surface_bg = ui_corners_rounded() ? ui_main_bg() : ui_input_chrome_fill();
    tuinator::Style base = normal_style_;
    base.background_rgb = ui_badge_bg();
    if (!enabled_) {
        base.foreground_rgb = ui_secondary_text();
    } else if (recording_) {
        base = recording_style_;
        base.background_rgb = ui_badge_bg();
        base.foreground_rgb = ui_danger();
        base.bold = true;
    } else if (hover_) {
        base = hover_style_;
        base.background_rgb = ui_accent();
        base.foreground_rgb = surface_bg;
        base.bold = true;
    } else {
        base.foreground_rgb = ui_accent();
    }

    ctx.canvas.fill_rect({0, 0, bounds_.width, 1}, ' ', base);

    if (!recording_ || compact_recording_) {
        const tuinator::Style style = ctx.styles().text(*this, base);
        ctx.canvas.draw_text({0, 0}, label_text(), style);
        return;
    }

    int x = 1;
    tuinator::Style timer_style = base;
    timer_style.foreground_rgb = ui_text();
    timer_style.bold = false;
    const std::string t = timer_text();
    ctx.canvas.draw_text({x, 0}, t, timer_style);
    x += tuinator::text_display_width(t) + 1;

    for (float v : bars_) {
        tuinator::Style bar_style = base;
        bar_style.bold = false;
        if (v >= 0.25f || speaking_) {
            bar_style.foreground_rgb = v >= 0.35f ? ui_danger() : ui_accent();
        } else {
            bar_style.foreground_rgb = ui_secondary_text();
        }
        const char* glyph = bar_glyph_for(v);
        ctx.canvas.draw_text({x, 0}, glyph, bar_style);
        x += 1;
    }
    x += 1;
    const tuinator::Style icon_style = ctx.styles().text(*this, base);
    ctx.canvas.draw_text({x, 0}, kNfMicrophone, icon_style);
}

bool SpeechMicButton::handle_event(const tuinator::Event& event) {
    if (const auto* mouse = std::get_if<tuinator::MouseEvent>(&event)) {
        if (mouse->action == tuinator::MouseAction::Move) {
            const bool inside = bounds_.contains(mouse->position);
            if (enabled_ && inside != hover_) {
                hover_ = inside;
                mark_dirty();
            }
            return inside;
        }
        if (mouse->button != tuinator::MouseButton::Left) {
            return bounds_.contains(mouse->position);
        }
        if ((mouse->action == tuinator::MouseAction::Press || mouse->action == tuinator::MouseAction::Click ||
             mouse->action == tuinator::MouseAction::Release) &&
            bounds_.contains(mouse->position)) {
            if (mouse->action == tuinator::MouseAction::Release && on_click_) {
                on_click_();
            }
            return true;
        }
    }
    return false;
}

tuinator::Widget* SpeechMicButton::hit_test(tuinator::Point point) {
    if (!bounds_.contains(point)) {
        return nullptr;
    }
    return this;
}

CallToggleButton::CallToggleButton(tuinator::Style normal_style, tuinator::Style active_style,
                                   tuinator::Style hover_style, std::function<void()> on_click)
    : normal_style_(std::move(normal_style)), active_style_(std::move(active_style)),
      hover_style_(std::move(hover_style)), on_click_(std::move(on_click)) {
    set_test_id(taiji::ui::test_id::kCallToggle);
}

void CallToggleButton::set_active(bool active) {
    if (active_ == active) {
        return;
    }
    active_ = active;
    mark_dirty();
}

void CallToggleButton::set_enabled(bool enabled) {
    if (enabled_ == enabled) {
        return;
    }
    enabled_ = enabled;
    mark_dirty();
}

tuinator::Size CallToggleButton::preferred_size() const {
    const std::string label = std::string(" ") + kNfPhone + " ";
    return {tuinator::text_display_width(label), 1};
}

void CallToggleButton::layout(tuinator::Rect bounds) {
    bounds_ = bounds;
}

void CallToggleButton::paint(tuinator::PaintContext& ctx) const {
    if (bounds_.width <= 0 || bounds_.height <= 0) {
        return;
    }
    const tuinator::Rgb surface_bg = ui_corners_rounded() ? ui_main_bg() : ui_input_chrome_fill();
    tuinator::Style base = normal_style_;
    base.background_rgb = ui_badge_bg();
    if (!enabled_) {
        base.foreground_rgb = ui_secondary_text();
    } else if (active_) {
        base = active_style_;
        base.background_rgb = ui_badge_bg();
        base.foreground_rgb = ui_status_ok();
        base.bold = true;
    } else if (hover_) {
        base = hover_style_;
        base.background_rgb = ui_accent();
        base.foreground_rgb = surface_bg;
        base.bold = true;
    } else {
        base.foreground_rgb = ui_accent();
    }
    ctx.canvas.fill_rect({0, 0, bounds_.width, 1}, ' ', base);
    const std::string label = std::string(" ") + kNfPhone + " ";
    const tuinator::Style style = ctx.styles().text(*this, base);
    ctx.canvas.draw_text({0, 0}, label, style);
}

bool CallToggleButton::handle_event(const tuinator::Event& event) {
    if (const auto* mouse = std::get_if<tuinator::MouseEvent>(&event)) {
        if (mouse->action == tuinator::MouseAction::Move) {
            const bool inside = bounds_.contains(mouse->position);
            if (enabled_ && inside != hover_) {
                hover_ = inside;
                mark_dirty();
            }
            return inside;
        }
        if (mouse->button != tuinator::MouseButton::Left) {
            return bounds_.contains(mouse->position);
        }
        if ((mouse->action == tuinator::MouseAction::Press || mouse->action == tuinator::MouseAction::Click ||
             mouse->action == tuinator::MouseAction::Release) &&
            bounds_.contains(mouse->position)) {
            if (mouse->action == tuinator::MouseAction::Release && on_click_) {
                on_click_();
            }
            return true;
        }
    }
    return false;
}

tuinator::Widget* CallToggleButton::hit_test(tuinator::Point point) {
    if (!bounds_.contains(point)) {
        return nullptr;
    }
    return this;
}
