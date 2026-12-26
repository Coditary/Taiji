#pragma once

#include "ui_theme.hpp"

#include <tuinator/render/canvas.hpp>
#include <tuinator/render/text.hpp>

#include <algorithm>
#include <string>

namespace settings_ui {

inline constexpr const char* kPillLeftCap = "\xEE\x82\xB6";  // U+E0B6 (Nerd Font rounded left)
inline constexpr const char* kPillRightCap = "\xEE\x82\xB4"; // U+E0B4 (Nerd Font rounded right)

inline tuinator::Rgb blend_rgb(tuinator::Rgb a, tuinator::Rgb b, float t) {
    t = std::clamp(t, 0.f, 1.f);
    return {
        static_cast<uint8_t>(a.r + (b.r - a.r) * t),
        static_cast<uint8_t>(a.g + (b.g - a.g) * t),
        static_cast<uint8_t>(a.b + (b.b - a.b) * t),
    };
}

struct Palette {
    tuinator::Rgb bg_panel;
    tuinator::Rgb bg_row_focus;
    tuinator::Rgb bg_row_focus_dim;
    tuinator::Rgb bg_well;
    tuinator::Rgb bg_chip;
    tuinator::Rgb border_default;
    tuinator::Rgb border_dim;
    tuinator::Rgb text_primary;
    tuinator::Rgb text_label;
    tuinator::Rgb text_muted;
    tuinator::Rgb accent_primary;
    tuinator::Rgb accent_primary_tint;
    tuinator::Rgb accent_on_fill;
    tuinator::Rgb semantic_on;
    tuinator::Rgb semantic_half;
    tuinator::Rgb semantic_off;
    tuinator::Rgb semantic_danger_idle;
    tuinator::Rgb semantic_danger_fill;
};

inline Palette palette(bool dim_backdrop = false) {
    Palette p;
    const tuinator::Rgb overlay = ui_overlay_panel_style().background_rgb.value_or(tuinator::Rgb{24, 26, 27});
    const bool is_dark = (static_cast<int>(overlay.r) + overlay.g + overlay.b) < 384;

    if (is_dark) {
        p.bg_panel = overlay;
        p.bg_row_focus = blend_rgb(p.bg_panel, tuinator::Rgb{255, 255, 255}, 0.055f);
        p.bg_row_focus_dim = blend_rgb(p.bg_panel, tuinator::Rgb{255, 255, 255}, 0.025f);
        p.bg_well = blend_rgb(p.bg_panel, tuinator::Rgb{0, 0, 0}, 0.25f);
        p.bg_chip = blend_rgb(p.bg_panel, tuinator::Rgb{255, 255, 255}, 0.075f);
        p.border_default = ui_border_chrome();
        p.border_dim = blend_rgb(p.bg_panel, p.border_default, 0.35f);
        p.text_primary = ui_text();
        p.text_label = blend_rgb(p.text_primary, p.bg_panel, 0.32f);
        p.text_muted = blend_rgb(p.text_primary, p.bg_panel, 0.56f);
        p.accent_primary = ui_accent();
        p.accent_primary_tint = blend_rgb(p.accent_primary, p.bg_panel, 0.28f);
        p.accent_on_fill = tuinator::Rgb{20, 21, 23};
        p.semantic_on = ui_status_ok();
        p.semantic_half = ui_status_warn();
        p.semantic_off = ui_toggle_off();
        p.semantic_danger_fill = ui_danger();
        p.semantic_danger_idle = blend_rgb(ui_danger(), p.bg_panel, 0.14f);
    } else {
        p.bg_panel = overlay;
        p.bg_row_focus = blend_rgb(p.bg_panel, tuinator::Rgb{0, 0, 0}, 0.06f);
        p.bg_row_focus_dim = blend_rgb(p.bg_panel, tuinator::Rgb{0, 0, 0}, 0.03f);
        p.bg_well = blend_rgb(p.bg_panel, tuinator::Rgb{0, 0, 0}, 0.10f);
        p.bg_chip = blend_rgb(p.bg_panel, tuinator::Rgb{0, 0, 0}, 0.08f);
        p.border_default = ui_border_chrome();
        p.border_dim = blend_rgb(p.bg_panel, p.border_default, 0.35f);
        p.text_primary = ui_text();
        p.text_label = blend_rgb(p.text_primary, p.bg_panel, 0.28f);
        p.text_muted = blend_rgb(p.text_primary, p.bg_panel, 0.52f);
        p.accent_primary = ui_accent();
        p.accent_primary_tint = blend_rgb(p.accent_primary, p.bg_panel, 0.28f);
        p.accent_on_fill = tuinator::Rgb{250, 250, 250};
        p.semantic_on = ui_status_ok();
        p.semantic_half = ui_status_warn();
        p.semantic_off = ui_toggle_off();
        p.semantic_danger_fill = ui_danger();
        p.semantic_danger_idle = blend_rgb(ui_danger(), p.bg_panel, 0.10f);
    }

    if (dim_backdrop) {
        p.border_default = p.border_dim;
        p.text_primary = p.text_muted;
        p.text_label = blend_rgb(p.bg_panel, p.text_muted, 0.65f);
        p.text_muted = blend_rgb(p.bg_panel, p.text_muted, 0.50f);
        p.accent_primary = blend_rgb(p.bg_panel, p.accent_primary, 0.40f);
        p.accent_primary_tint = blend_rgb(p.bg_panel, p.accent_primary_tint, 0.40f);
        p.semantic_on = blend_rgb(p.bg_panel, p.semantic_on, 0.40f);
        p.semantic_half = blend_rgb(p.bg_panel, p.semantic_half, 0.40f);
        p.semantic_danger_idle = blend_rgb(p.bg_panel, p.semantic_danger_idle, 0.40f);
        p.semantic_danger_fill = blend_rgb(p.bg_panel, p.semantic_danger_fill, 0.40f);
    }
    return p;
}

inline tuinator::Rgb contrast_on_fill(tuinator::Rgb bg) {
    const int luma = (static_cast<int>(bg.r) * 299 + static_cast<int>(bg.g) * 587 +
                      static_cast<int>(bg.b) * 114) /
                     1000;
    return luma >= 140 ? tuinator::Rgb{20, 21, 23} : tuinator::Rgb{250, 250, 250};
}

inline int pill_width(const std::string& label) {
    // left_cap (1) + ' ' (1) + label + ' ' (1) + right_cap (1)
    return 4 + tuinator::text_display_width(label);
}

struct ActionBarSlot {
    int x = 0;
    int width = 0;
};

// Computes horizontal button positions spanning [left_x, right_x]:
// first button left-aligned, last button right-aligned, middle button centered.
inline std::vector<ActionBarSlot> layout_action_bar(int left_x, int right_x,
                                                    const std::vector<std::string>& labels) {
    const std::size_t n = labels.size();
    std::vector<ActionBarSlot> out(n);
    if (n == 0) {
        return out;
    }
    std::vector<int> widths(n);
    for (std::size_t i = 0; i < n; ++i) {
        widths[i] = pill_width(labels[i]);
    }
    if (n == 1) {
        out[0] = {left_x, widths[0]};
        return out;
    }
    const int last_x = std::max(left_x + widths[0] + 1, right_x - widths[n - 1] + 1);
    out[0] = {left_x, widths[0]};
    out[n - 1] = {last_x, widths[n - 1]};
    if (n == 3) {
        const int inner_left = left_x + widths[0] + 1;
        const int inner_right = last_x - 1;
        const int centered = inner_left + std::max(0, (inner_right - inner_left - widths[1]) / 2);
        const int clamped = std::clamp(centered, inner_left, std::max(inner_left, inner_right - widths[1]));
        out[1] = {clamped, widths[1]};
    }
    return out;
}

inline int draw_pill(tuinator::Canvas& canvas, int x, int y, const std::string& label,
                     tuinator::Rgb pill_bg, tuinator::Rgb pill_fg, tuinator::Rgb row_bg, bool bold = false) {
    tuinator::Style cap_style;
    cap_style.foreground_rgb = pill_bg;
    cap_style.background_rgb = row_bg;

    tuinator::Style body_style;
    body_style.foreground_rgb = pill_fg;
    body_style.background_rgb = pill_bg;
    body_style.bold = bold;

    const std::string body = " " + label + " ";
    canvas.draw_text({x, y}, kPillLeftCap, cap_style);
    canvas.draw_text({x + 1, y}, body, body_style);
    const int end_x = x + 1 + tuinator::text_display_width(body);
    canvas.draw_text({end_x, y}, kPillRightCap, cap_style);
    return end_x + 1 - x;
}

inline bool is_keybind_row_key(const std::string& key) {
    return key == "key_open_theme_picker" || key == "vim_escape_sequence" || key == "leader_key";
}

inline std::vector<std::string> split_keybind_tokens(const std::string& binding) {
    std::vector<std::string> tokens;
    if (binding.empty() || binding == "(unbound)") {
        return tokens;
    }
    if (binding.find('+') != std::string::npos) {
        std::size_t start = 0;
        while (start <= binding.size()) {
            const std::size_t plus = binding.find('+', start);
            std::string part = plus == std::string::npos ? binding.substr(start) : binding.substr(start, plus - start);
            while (!part.empty() && part.front() == ' ') {
                part.erase(part.begin());
            }
            while (!part.empty() && part.back() == ' ') {
                part.pop_back();
            }
            if (!part.empty()) {
                tokens.push_back(std::move(part));
            }
            if (plus == std::string::npos) {
                break;
            }
            start = plus + 1;
        }
        return tokens;
    }
    if (binding.size() == 2 && binding != "F1" && binding != "F2") {
        // Vim escape sequence like "jk" -> split into separate keycaps
        tokens.emplace_back(1, binding[0]);
        tokens.emplace_back(1, binding[1]);
        return tokens;
    }
    tokens.push_back(binding);
    return tokens;
}

inline int draw_keycaps(tuinator::Canvas& canvas, int x, int y, const std::string& binding,
                        const Palette& pal, tuinator::Rgb row_bg, bool focused, int max_w) {
    if (binding.empty() || binding == "(unbound)") {
        tuinator::Style muted;
        muted.foreground_rgb = pal.text_muted;
        muted.background_rgb = row_bg;
        canvas.draw_text({x, y}, "(unbound)", muted);
        return 9;
    }
    const std::vector<std::string> tokens = split_keybind_tokens(binding);
    const bool is_chord = binding.find('+') != std::string::npos;
    tuinator::Style chip;
    chip.background_rgb = focused ? blend_rgb(pal.bg_panel, pal.accent_primary, 0.22f) : pal.bg_chip;
    chip.foreground_rgb = focused ? pal.accent_primary : pal.text_primary;
    chip.bold = focused;
    tuinator::Style sep;
    sep.foreground_rgb = pal.text_muted;
    sep.background_rgb = row_bg;

    int cx = x;
    for (std::size_t i = 0; i < tokens.size(); ++i) {
        if (i > 0) {
            const std::string s = is_chord ? " + " : "  ";
            const int sw = tuinator::text_display_width(s);
            if (cx - x + sw > max_w) {
                break;
            }
            canvas.draw_text({cx, y}, s, sep);
            cx += sw;
        }
        const std::string cap = " " + tokens[i] + " ";
        const int cw = tuinator::text_display_width(cap);
        if (cx - x + cw > max_w) {
            break;
        }
        canvas.draw_text({cx, y}, cap, chip);
        cx += cw;
    }
    return cx - x;
}

} // namespace settings_ui
