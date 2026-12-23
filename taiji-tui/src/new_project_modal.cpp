#include "new_project_modal.hpp"

#include "ui_theme.hpp"

#include <algorithm>
#include <cctype>

namespace {

std::string trim_copy(std::string s) {
    while (!s.empty() && std::isspace(static_cast<unsigned char>(s.front()))) {
        s.erase(s.begin());
    }
    while (!s.empty() && std::isspace(static_cast<unsigned char>(s.back()))) {
        s.pop_back();
    }
    return s;
}

} // namespace

NewProjectModal::NewProjectModal(tuinator::Theme theme) : theme_(std::move(theme)) {}

void NewProjectModal::open(std::function<void(const std::string& name)> on_submit) {
    on_submit_ = std::move(on_submit);
    buffer_.clear();
    error_.clear();
    open_ = true;
    mark_layout_dirty();
    mark_dirty();
}

void NewProjectModal::close() {
    if (!open_) {
        return;
    }
    open_ = false;
    buffer_.clear();
    error_.clear();
    on_submit_ = nullptr;
    mark_dirty();
}

tuinator::Size NewProjectModal::preferred_size() const {
    return {48, 8};
}

void NewProjectModal::layout(tuinator::Rect bounds) {
    bounds_ = bounds;
}

tuinator::Rect NewProjectModal::panel_rect() const {
    const int max_w = std::max(28, bounds_.width - 4);
    const int w = std::min(50, max_w);
    const int h = 8;
    const int x = bounds_.x + std::max(0, (bounds_.width - w) / 2);
    const int y = bounds_.y + std::max(0, (bounds_.height - h) / 2);
    return {x, y, w, h};
}

void NewProjectModal::paint(tuinator::PaintContext& ctx) const {
    if (!open_) {
        return;
    }
    const tuinator::Rect panel = panel_rect();
    const tuinator::Style panel_bg = ui_overlay_panel_style();
    tuinator::Style border_style = panel_bg;
    border_style.foreground_rgb = ui_border_chrome();

    tuinator::Style title_style = panel_bg;
    title_style.bold = true;
    title_style.foreground_rgb = ui_accent_on_main().foreground_rgb;

    tuinator::Style label_style = panel_bg;
    label_style.foreground_rgb = theme_.label.foreground_rgb;

    tuinator::Style hint_style = panel_bg;
    hint_style.foreground_rgb = ui_secondary_text();

    tuinator::Style input_style = panel_bg;
    input_style.background_rgb = ui_badge_bg();
    input_style.foreground_rgb = theme_.label.foreground_rgb;

    ctx.canvas.with_clip(panel, [&](tuinator::Canvas& clipped) {
        const tuinator::Rect inner{0, 0, panel.width, panel.height};
        clipped.fill_rect(inner, ' ', panel_bg);
        clipped.draw_box(inner, border_style, ui_frame_border_glyphs());
        clipped.draw_text({2, 0}, " New Project ", title_style);

        clipped.draw_text({2, 2}, "How should the project be named?", label_style);

        const int input_w = std::max(8, panel.width - 4);
        clipped.fill_rect({2, 3, input_w, 1}, ' ', input_style);
        const std::string visible = buffer_ + "█";
        const int skip =
            static_cast<int>(visible.size()) > input_w ? static_cast<int>(visible.size()) - input_w : 0;
        clipped.draw_text({2, 3}, visible.substr(static_cast<std::size_t>(skip)), input_style);

        if (!error_.empty()) {
            tuinator::Style err_style = panel_bg;
            err_style.foreground_rgb = ui_status_warn();
            clipped.draw_text({2, 4}, error_.substr(0, static_cast<std::size_t>(input_w)), err_style);
        }

        clipped.draw_text({2, 6}, "Enter: Create  ·  Esc: Cancel", hint_style);
    });
}

bool NewProjectModal::handle_event(const tuinator::Event& event) {
    if (!open_) {
        return false;
    }
    if (const auto* mouse = std::get_if<tuinator::MouseEvent>(&event)) {
        if (mouse->action == tuinator::MouseAction::Release &&
            !panel_rect().contains(mouse->position)) {
            close();
        }
        return true;
    }
    const auto* key = std::get_if<tuinator::KeyPress>(&event);
    if (!key) {
        return true;
    }
    if (key->key == tuinator::Key::Escape) {
        close();
        return true;
    }
    if (key->key == tuinator::Key::Enter) {
        const std::string name = trim_copy(buffer_);
        if (name.empty()) {
            error_ = "Please enter a project name.";
            mark_dirty();
            return true;
        }
        auto cb = std::move(on_submit_);
        close();
        if (cb) {
            cb(name);
        }
        return true;
    }
    if (key->key == tuinator::Key::Backspace) {
        if (!buffer_.empty()) {
            buffer_.pop_back();
            error_.clear();
            mark_dirty();
        }
        return true;
    }
    if (!key->ctrl && !key->alt && key->character >= 32 && key->character < 127) {
        if (buffer_.size() < 80) {
            buffer_.push_back(key->character);
            error_.clear();
            mark_dirty();
        }
        return true;
    }
    if (!key->text.empty() && !key->ctrl && !key->alt) {
        for (char ch : key->text) {
            if (static_cast<unsigned char>(ch) >= 32 && ch != 127 && buffer_.size() < 80) {
                buffer_.push_back(ch);
            }
        }
        error_.clear();
        mark_dirty();
        return true;
    }
    return true;
}

tuinator::Widget* NewProjectModal::hit_test(tuinator::Point point) {
    if (!open_ || !bounds_.contains(point)) {
        return nullptr;
    }
    return this;
}

tuinator::Widget* NewProjectModal::hit_test_focusable(tuinator::Point point) {
    if (!open_ || !bounds_.contains(point)) {
        return nullptr;
    }
    return this;
}
