#include "agent_transcript_view.hpp"

#include "ui_theme.hpp"

#include <tuinator/render/text.hpp>

#include <algorithm>
#include <sstream>
#include <vector>

namespace {

std::vector<std::string> wrap_line(const std::string& line, int width) {
    std::vector<std::string> out;
    if (width < 1) {
        out.push_back(line);
        return out;
    }
    std::string rest = line;
    while (tuinator::text_display_width(rest) > width) {
        int cut = std::min(width, static_cast<int>(rest.size()));
        while (cut > 1 && tuinator::text_display_width(rest.substr(0, static_cast<std::size_t>(cut))) > width) {
            --cut;
        }
        while (cut > 1 && (static_cast<unsigned char>(rest[static_cast<std::size_t>(cut)]) & 0xC0) == 0x80) {
            --cut;
        }
        out.push_back(rest.substr(0, static_cast<std::size_t>(cut)));
        rest.erase(0, static_cast<std::size_t>(cut));
    }
    out.push_back(rest);
    return out;
}

} // namespace

AgentTranscriptView::AgentTranscriptView(tuinator::Theme theme) : theme_(std::move(theme)) {}

void AgentTranscriptView::open(std::string title, std::string body, tuinator::Rect viewport) {
    title_ = std::move(title);
    body_ = std::move(body);
    viewport_ = viewport;
    open_ = true;
    scroll_ = 0;
    rebuild_lines();
    mark_layout_dirty();
    mark_dirty();
}

void AgentTranscriptView::close() {
    if (!open_) {
        return;
    }
    open_ = false;
    title_.clear();
    body_.clear();
    lines_.clear();
    scroll_ = 0;
    viewport_ = {};
    mark_dirty();
}

tuinator::Size AgentTranscriptView::preferred_size() const {
    if (bounds_.width > 0 && bounds_.height > 0) {
        return bounds_.size();
    }
    return {80, 24};
}

tuinator::Rect AgentTranscriptView::panel_bounds() const {
    if (viewport_.width > 0 && viewport_.height > 0) {
        return viewport_;
    }
    return bounds_;
}

void AgentTranscriptView::rebuild_lines() {
    lines_.clear();
    const int width = std::max(1, panel_bounds().width - 2);
    std::istringstream in(body_);
    std::string line;
    while (std::getline(in, line)) {
        if (!line.empty() && line.back() == '\r') {
            line.pop_back();
        }
        const std::vector<std::string> wrapped = wrap_line(line, width);
        lines_.insert(lines_.end(), wrapped.begin(), wrapped.end());
    }
}

void AgentTranscriptView::layout(tuinator::Rect bounds) {
    bounds_ = bounds;
    if (open_) {
        rebuild_lines();
    }
}

void AgentTranscriptView::paint(tuinator::PaintContext& ctx) const {
    if (!open_ || bounds_.width <= 0 || bounds_.height <= 0) {
        return;
    }
    const tuinator::Rect panel = panel_bounds();
    if (panel.width <= 0 || panel.height <= 0) {
        return;
    }

    tuinator::Style fill = theme_.label;
    fill.foreground_rgb = ui_secondary_text();
    fill.background_rgb = ui_main_bg();
    ctx.canvas.fill_rect(panel, ' ', fill);

    tuinator::Style title = fill;
    title.bold = true;
    const std::string heading = " " + title_ + " ";
    ctx.canvas.draw_text({panel.x, panel.y}, heading, title);

    const int body_rows = std::max(0, panel.height - 2);
    const int max_scroll = std::max(0, static_cast<int>(lines_.size()) - body_rows);
    const int scroll = std::clamp(scroll_, 0, max_scroll);
    for (int row = 0; row < body_rows; ++row) {
        const int index = scroll + row;
        if (index < 0 || index >= static_cast<int>(lines_.size())) {
            break;
        }
        ctx.canvas.draw_text({panel.x + 1, panel.y + 1 + row}, lines_[static_cast<std::size_t>(index)], fill);
    }

    tuinator::Style hint = fill;
    hint.dim = true;
    ctx.canvas.draw_text({panel.x + 1, panel.y + panel.height - 1}, "Esc", hint);
}

bool AgentTranscriptView::handle_event(const tuinator::Event& event) {
    if (!open_) {
        return false;
    }
    if (const auto* key = std::get_if<tuinator::KeyPress>(&event)) {
        if (key->key == tuinator::Key::Escape) {
            close();
            return true;
        }
        const int body_rows = std::max(1, panel_bounds().height - 2);
        const int max_scroll = std::max(0, static_cast<int>(lines_.size()) - body_rows);
        if (key->key == tuinator::Key::Up) {
            scroll_ = std::max(0, scroll_ - 1);
            mark_dirty();
        } else if (key->key == tuinator::Key::Down) {
            scroll_ = std::min(max_scroll, scroll_ + 1);
            mark_dirty();
        } else if (key->key == tuinator::Key::PageUp) {
            scroll_ = std::max(0, scroll_ - body_rows);
            mark_dirty();
        } else if (key->key == tuinator::Key::PageDown) {
            scroll_ = std::min(max_scroll, scroll_ + body_rows);
            mark_dirty();
        }
        return true;
    }
    if (const auto* mouse = std::get_if<tuinator::MouseEvent>(&event)) {
        if (mouse->action == tuinator::MouseAction::WheelUp) {
            scroll_ = std::max(0, scroll_ - 1);
            mark_dirty();
        } else if (mouse->action == tuinator::MouseAction::WheelDown) {
            const int body_rows = std::max(1, panel_bounds().height - 2);
            const int max_scroll = std::max(0, static_cast<int>(lines_.size()) - body_rows);
            scroll_ = std::min(max_scroll, scroll_ + 1);
            mark_dirty();
        }
        return panel_bounds().contains(mouse->position);
    }
    return true;
}

tuinator::Widget* AgentTranscriptView::hit_test(tuinator::Point point) {
    if (!open_ || !panel_bounds().contains(point)) {
        return nullptr;
    }
    return this;
}

tuinator::Widget* AgentTranscriptView::hit_test_focusable(tuinator::Point point) {
    return hit_test(point);
}
