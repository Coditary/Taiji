#include "chat_session_header.hpp"

#include "ui_test_ids.hpp"

#include "ui_anim.hpp"
#include "ui_layout.hpp"
#include "ui_theme.hpp"

#include <tuinator/render/text.hpp>

#include <algorithm>

ChatSessionHeader::ChatSessionHeader(tuinator::Theme theme) : theme_(std::move(theme)) {
    set_test_id(taiji::ui::test_id::kChatSessionHeader);
}

void ChatSessionHeader::set_project_name(std::string name) {
    if (project_ == name) {
        return;
    }
    project_ = std::move(name);
    mark_dirty();
}

void ChatSessionHeader::set_session_name(std::string name) {
    if (session_ == name) {
        return;
    }
    session_ = std::move(name);
    mark_dirty();
}

void ChatSessionHeader::set_left_sidebar_collapsed(bool collapsed) {
    if (left_sidebar_collapsed_ == collapsed) {
        return;
    }
    left_sidebar_collapsed_ = collapsed;
    mark_dirty();
}

void ChatSessionHeader::set_right_sidebar_collapsed(bool collapsed) {
    if (right_sidebar_collapsed_ == collapsed) {
        return;
    }
    right_sidebar_collapsed_ = collapsed;
    mark_dirty();
}

void ChatSessionHeader::set_on_toggle_left_sidebar(std::function<void()> callback) {
    on_toggle_left_sidebar_ = std::move(callback);
    mark_dirty();
}

void ChatSessionHeader::set_on_toggle_right_sidebar(std::function<void()> callback) {
    on_toggle_right_sidebar_ = std::move(callback);
    mark_dirty();
}

tuinator::Rect ChatSessionHeader::left_toggle_bounds() const {
    if (!on_toggle_left_sidebar_ || bounds_.width < kToggleWidth || bounds_.height <= 0) {
        return {};
    }
    return {bounds_.x, bounds_.y, kToggleWidth, 1};
}

tuinator::Rect ChatSessionHeader::right_toggle_bounds() const {
    if (!on_toggle_right_sidebar_ || bounds_.width < kToggleWidth || bounds_.height <= 0) {
        return {};
    }
    if (on_toggle_left_sidebar_ && bounds_.width < kToggleWidth * 2) {
        return {};
    }
    return {bounds_.x + bounds_.width - kToggleWidth, bounds_.y, kToggleWidth, 1};
}

void ChatSessionHeader::tick_persona_pulse(int interval_ms) {
    if (persona_pulse_ms_ <= 0 && ready_pulse_ms_ <= 0) {
        return;
    }
    if (persona_pulse_ms_ > 0) {
        persona_pulse_ms_ = std::max(0, persona_pulse_ms_ - interval_ms);
    }
    if (ready_pulse_ms_ > 0) {
        ready_pulse_ms_ = std::max(0, ready_pulse_ms_ - interval_ms);
    }
    mark_dirty();
}

void ChatSessionHeader::trigger_response_ready_pulse() {
    ready_pulse_ms_ = 1600;
    mark_dirty();
}

void ChatSessionHeader::set_read_only_badge(bool show) {
    if (read_only_badge_ == show) {
        return;
    }
    read_only_badge_ = show;
    mark_dirty();
}

void ChatSessionHeader::set_template_persona(std::string label, const std::string& theme_color_hex) {
    tuinator::Rgb rgb{};
    const bool has_rgb = ui_parse_hex_rgb(theme_color_hex, rgb);
    if (template_persona_ == label && template_persona_rgb_set_ == has_rgb &&
        (!has_rgb || (template_persona_rgb_.r == rgb.r && template_persona_rgb_.g == rgb.g &&
                      template_persona_rgb_.b == rgb.b))) {
        return;
    }
    template_persona_ = std::move(label);
    template_persona_rgb_set_ = has_rgb;
    if (has_rgb) {
        template_persona_rgb_ = rgb;
    }
    persona_pulse_ms_ = 450;
    mark_dirty();
}

tuinator::Size ChatSessionHeader::preferred_size() const {
    return {20, 1};
}

void ChatSessionHeader::layout(tuinator::Rect bounds) {
    bounds_ = bounds;
}

void ChatSessionHeader::paint(tuinator::PaintContext& ctx) const {
    if (bounds_.width <= 0 || bounds_.height <= 0) {
        return;
    }

    const bool has_toggles = static_cast<bool>(on_toggle_left_sidebar_) || static_cast<bool>(on_toggle_right_sidebar_);
    if (!has_toggles && project_.empty() && session_.empty() && template_persona_.empty()) {
        return;
    }

    paint_bounds_background(ctx, ui_main_panel_style());

    tuinator::Style project_style = ui_resolve_main_text(ui_secondary_style(theme_));
    tuinator::Style session_style = ui_resolve_main_text(theme_.heading);
    session_style.bold = true;
    session_style.foreground_rgb = ui_list_active_fg();
    if (ready_pulse_ms_ > 0) {
        session_style.foreground_rgb =
            ui_pulse_rgb(ui_status_ok(), ui_list_active_fg(), static_cast<double>(1600 - ready_pulse_ms_), 520.0);
        session_style.background_rgb =
            ui_fade_toward(ui_session_active_bg(), ui_sidebar_bg(), static_cast<double>(ready_pulse_ms_) / 1600.0);
    }

    const tuinator::Rect left_btn = left_toggle_bounds();
    const tuinator::Rect right_btn = right_toggle_bounds();

    auto paint_toggle = [&](const tuinator::Rect& btn, const char* glyph, bool collapsed, bool hovered) {
        if (btn.width <= 0) {
            return;
        }
        tuinator::Style st = ui_resolve_main_text(ui_secondary_style(theme_));
        if (collapsed) {
            st.foreground_rgb = ui_accent();
        }
        if (hovered) {
            st.background_rgb = ui_badge_bg();
            st.foreground_rgb = collapsed ? ui_accent() : ui_text();
        }
        const int lx = btn.x - bounds_.x;
        ctx.canvas.fill_rect({lx, 0, btn.width, 1}, ' ', st);
        ctx.canvas.draw_text({lx + 1, 0}, glyph, st);
    };

    paint_toggle(left_btn, u8"◧", left_sidebar_collapsed_, left_hovered_);
    paint_toggle(right_btn, u8"◨", right_sidebar_collapsed_, right_hovered_);

    int x = left_btn.width > 0 ? left_btn.width + 1 : kUiPadX;
    const int right_reserved = right_btn.width > 0 ? right_btn.width + 1 : kUiPadX;
    const int right_limit = std::max(x, bounds_.width - right_reserved);
    auto remaining = [&]() { return std::max(0, right_limit - x); };

    if (project_.empty() && !session_.empty()) {
        const std::size_t session_bytes = tuinator::text_byte_length_for_width(session_, remaining());
        if (session_bytes > 0) {
            ctx.canvas.draw_text({x, 0}, session_.substr(0, session_bytes), session_style);
        }
        return;
    }

    if (!project_.empty() && remaining() > 0) {
        const std::string icon_prefix = std::string(kNfFolder) + " ";
        const std::size_t icon_bytes = tuinator::text_byte_length_for_width(icon_prefix, remaining());
        if (icon_bytes > 0) {
            const std::string drawn = icon_prefix.substr(0, icon_bytes);
            ctx.canvas.draw_text({x, 0}, drawn, project_style);
            x += tuinator::text_display_width(drawn);
        }
        const std::size_t project_bytes = tuinator::text_byte_length_for_width(project_, remaining());
        if (project_bytes > 0) {
            const std::string drawn = project_.substr(0, project_bytes);
            ctx.canvas.draw_text({x, 0}, drawn, project_style);
            x += tuinator::text_display_width(drawn);
        }
    }

    if (!project_.empty() && !session_.empty() && remaining() > 0) {
        const std::string slash = " / ";
        const std::size_t slash_bytes = tuinator::text_byte_length_for_width(slash, remaining());
        if (slash_bytes > 0) {
            const std::string drawn = slash.substr(0, slash_bytes);
            ctx.canvas.draw_text({x, 0}, drawn, project_style);
            x += tuinator::text_display_width(drawn);
        }
    }

    if (!session_.empty() && remaining() > 0) {
        const std::size_t session_bytes = tuinator::text_byte_length_for_width(session_, remaining());
        if (session_bytes > 0) {
            const std::string drawn = session_.substr(0, session_bytes);
            ctx.canvas.draw_text({x, 0}, drawn, session_style);
            x += tuinator::text_display_width(drawn);
        }
    }

    if (!template_persona_.empty() && remaining() > 0) {
        tuinator::Style persona_style = ui_resolve_main_text(session_style);
        if (template_persona_rgb_set_) {
            persona_style.foreground_rgb = template_persona_rgb_;
        } else {
            persona_style.foreground_rgb = ui_assistant_chrome_accent_rgb();
        }
        if (persona_pulse_ms_ > 0) {
            persona_style.bold = true;
            persona_style.background_rgb = ui_session_active_bg();
        }
        const std::string chip = " · " + template_persona_;
        const std::size_t chip_bytes = tuinator::text_byte_length_for_width(chip, remaining());
        if (chip_bytes > 0) {
            const std::string drawn = chip.substr(0, chip_bytes);
            ctx.canvas.draw_text({x, 0}, drawn, persona_style);
            x += tuinator::text_display_width(drawn);
        }
    }
    if (read_only_badge_ && remaining() > 0) {
        const std::string badge = " · read-only";
        const std::size_t badge_bytes = tuinator::text_byte_length_for_width(badge, remaining());
        if (badge_bytes > 0) {
            tuinator::Style ro_style = project_style;
            ro_style.dim = true;
            ctx.canvas.draw_text({x, 0}, badge.substr(0, badge_bytes), ro_style);
        }
    }
}

bool ChatSessionHeader::handle_event(const tuinator::Event& event) {
    const auto* mouse = std::get_if<tuinator::MouseEvent>(&event);
    if (mouse == nullptr) {
        return false;
    }

    const tuinator::Rect left_btn = left_toggle_bounds();
    const tuinator::Rect right_btn = right_toggle_bounds();
    const bool over_left = left_btn.width > 0 && left_btn.contains(mouse->position);
    const bool over_right = right_btn.width > 0 && right_btn.contains(mouse->position);

    if (mouse->action == tuinator::MouseAction::Move) {
        if (over_left != left_hovered_ || over_right != right_hovered_) {
            left_hovered_ = over_left;
            right_hovered_ = over_right;
            mark_dirty();
        }
        return false;
    }

    if (mouse->button != tuinator::MouseButton::Left) {
        return false;
    }

    const int target = over_left ? 1 : (over_right ? 2 : 0);
    auto fire = [&](int which) {
        if (which == 1 && on_toggle_left_sidebar_) {
            on_toggle_left_sidebar_();
        } else if (which == 2 && on_toggle_right_sidebar_) {
            on_toggle_right_sidebar_();
        }
    };

    if (mouse->action == tuinator::MouseAction::Press) {
        if (target == 0) {
            return false;
        }
        pressed_button_ = target;
        suppress_release_ = false;
        return true;
    }
    if (mouse->action == tuinator::MouseAction::Click) {
        if (target == 0) {
            return false;
        }
        fire(target);
        suppress_release_ = true;
        pressed_button_ = 0;
        return true;
    }
    if (mouse->action == tuinator::MouseAction::Release) {
        const int prev = pressed_button_;
        pressed_button_ = 0;
        if (!suppress_release_ && target != 0 && (prev == 0 || prev == target)) {
            fire(target);
            return true;
        }
        suppress_release_ = false;
        return prev != 0;
    }
    return false;
}
