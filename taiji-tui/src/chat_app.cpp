#include "external_editor.hpp"
#include "chat_app.hpp"

#include "left_label.hpp"
#include "left_anchored_split.hpp"
#include "right_anchored_split.hpp"
#include "session_context_menu.hpp"
#include "session_sidebar.hpp"
#include "model_display.hpp"
#include "settings_modal.hpp"
#include "search_modal.hpp"
#include "skills_modal.hpp"
#include "composer_image_modal.hpp"
#include "new_project_modal.hpp"
#include "chat_input_bar.hpp"
#include "speech_mic_button.hpp"
#include "sidebar_divider.hpp"
#include "sidebar_section_column.hpp"
#include "ui_anim.hpp"
#include "ui_layout.hpp"
#include "ui_chat_column.hpp"
#include "ui_panel_box.hpp"
#include "ui_test_ids.hpp"
#include "ui_theme.hpp"
#include "ui_keybindings.hpp"
#include "ui_navigation.hpp"
#include "queue_order.hpp"
#include "ui_error.hpp"
#include "ui_locale.hpp"
#include "activity_diff_layout.hpp"
#include "ui_chat_spacing.hpp"
#include "activity_trace.hpp"
#include "chat_json.hpp"
#include "turn_author_label.hpp"

#include <tuinator/widgets/menu/menu_bar.hpp>

#include <libtaiji.h>

#include <tuinator/platform/clipboard.hpp>

#include <cctype>
#include <cstdio>
#include <cstdlib>
#include <limits>
#include "ui_message_time.hpp"

#include <ctime>
#include <filesystem>
#include <sstream>
#include <sys/wait.h>
#include <unistd.h>
#include <utility>
#include <vector>

namespace {

void sync_go_display_locales(uint64_t handle, const std::string& ui_locale, const std::string& tool_labels) {
    if (handle == 0 || ui_locale.empty()) {
        return;
    }
    const std::string tl = tool_labels.empty() ? ui_locale : tool_labels;
    taiji_ui_set_display_locales(handle, const_cast<char*>(ui_locale.c_str()), const_cast<char*>(tl.c_str()));
}

struct SplitResumeQuestion {
    std::string user_text;
    std::string qa_note;
    bool matched = false;
};

SplitResumeQuestion split_resume_question_prompt(const std::string& raw) {
    constexpr std::string_view kMarker = "[Answer to previous question]";
    const std::size_t sep = raw.find("\n\n[Answer to previous question]");
    std::string after;
    SplitResumeQuestion out;
    if (sep != std::string::npos) {
        out.user_text = raw.substr(0, sep);
        while (!out.user_text.empty() &&
               (out.user_text.back() == ' ' || out.user_text.back() == '\t' ||
                out.user_text.back() == '\r' || out.user_text.back() == '\n')) {
            out.user_text.pop_back();
        }
        after = raw.substr(sep + 2 + kMarker.size());
        out.matched = true;
    } else if (raw.rfind(kMarker, 0) == 0) {
        after = raw.substr(kMarker.size());
        out.matched = true;
    } else {
        out.user_text = raw;
        return out;
    }
    std::string summary;
    std::size_t pos = 0;
    while (pos <= after.size()) {
        const std::size_t nl = after.find('\n', pos);
        std::string line = after.substr(pos, nl == std::string::npos ? std::string::npos : nl - pos);
        const std::size_t start = line.find_first_not_of(" \t\r");
        if (start != std::string::npos) {
            line = line.substr(start);
            if (line.rfind("- ", 0) == 0) {
                std::string item = line.substr(2);
                const std::size_t end = item.find_last_not_of(" \t\r");
                if (end != std::string::npos) {
                    item = item.substr(0, end + 1);
                }
                if (!item.empty() && item != "(answered)") {
                    const std::size_t colon = item.find(':');
                    std::string formatted = item;
                    if (colon != std::string::npos && colon > 0) {
                        std::string label = item.substr(0, colon);
                        std::string ans = item.substr(colon + 1);
                        const std::size_t lend = label.find_last_not_of(" \t");
                        if (lend != std::string::npos) {
                            label = label.substr(0, lend + 1);
                        }
                        const std::size_t abeg = ans.find_first_not_of(" \t");
                        if (abeg != std::string::npos) {
                            ans = ans.substr(abeg);
                        } else {
                            ans.clear();
                        }
                        if (!label.empty() && !ans.empty()) {
                            formatted = label + " → " + ans;
                        }
                    }
                    if (!summary.empty()) {
                        summary += "\n";
                    }
                    summary += "Question " + formatted;
                }
            }
        }
        if (nl == std::string::npos) {
            break;
        }
        pos = nl + 1;
    }
    out.qa_note = summary.empty() ? std::string("Question (answered)") : summary;
    return out;
}

class AppShell : public tuinator::Widget {
  public:
    explicit AppShell(tuinator::Theme theme) {
        context_menu_ = std::make_unique<SessionContextMenu>(theme);
        settings_modal_ = std::make_unique<SettingsModal>(theme);
        search_modal_ = std::make_unique<SearchModal>(theme);
        skills_modal_ = std::make_unique<SkillsModal>(theme);
        image_modal_ = std::make_unique<ComposerImageModal>(theme);
        new_project_modal_ = std::make_unique<NewProjectModal>(theme);
    }

    SessionContextMenu* context_menu() { return context_menu_.get(); }
    SettingsModal* settings_modal() { return settings_modal_.get(); }
    SearchModal* search_modal() { return search_modal_.get(); }
    SkillsModal* skills_modal() { return skills_modal_.get(); }
    ComposerImageModal* image_modal() { return image_modal_.get(); }
    NewProjectModal* new_project_modal() { return new_project_modal_.get(); }

    void set_preprocess_event(std::function<bool(const tuinator::Event&)> handler) {
        preprocess_event_ = std::move(handler);
    }
    void set_artifact_preview_overlay(taiji::ui::TextPreviewOverlay* overlay) {
        artifact_preview_overlay_ = overlay;
    }
    void set_message_composer(MessageComposer* composer) {
        message_composer_ = composer;
    }

    bool wants_full_screen() const override { return true; }

    tuinator::Size preferred_size() const override {
        if (bounds_.width > 0 && bounds_.height > 0) {
            return bounds_.size();
        }
        if (!children_.empty()) {
            return children_.front()->preferred_size();
        }
        return {80, 24};
    }

    void layout(tuinator::Rect bounds) override {
        bounds_ = bounds;
        if (!children_.empty()) {
            children_.front()->layout(bounds_);
        }
        if (context_menu_ != nullptr) {
            context_menu_->layout(bounds_);
        }
        if (settings_modal_ != nullptr) {
            settings_modal_->layout(bounds_);
        }
        if (search_modal_ != nullptr) {
            search_modal_->layout(bounds_);
        }
        if (skills_modal_ != nullptr) {
            skills_modal_->layout(bounds_);
        }
        if (image_modal_ != nullptr) {
            image_modal_->layout(bounds_);
        }
        if (new_project_modal_ != nullptr) {
            new_project_modal_->layout(bounds_);
        }
    }

    void set_on_dirty(std::function<void(tuinator::Rect)> callback) override {
        tuinator::Widget::set_on_dirty(std::move(callback));
        if (context_menu_ != nullptr) {
            context_menu_->set_on_dirty(on_dirty_);
        }
        if (settings_modal_ != nullptr) {
            settings_modal_->set_on_dirty(on_dirty_);
        }
        if (search_modal_ != nullptr) {
            search_modal_->set_on_dirty(on_dirty_);
        }
        if (skills_modal_ != nullptr) {
            skills_modal_->set_on_dirty(on_dirty_);
        }
        if (image_modal_ != nullptr) {
            image_modal_->set_on_dirty(on_dirty_);
        }
        if (new_project_modal_ != nullptr) {
            new_project_modal_->set_on_dirty(on_dirty_);
        }
    }

    tuinator::Widget* hit_test(tuinator::Point point) override {
        if (!bounds_.contains(point)) {
            return nullptr;
        }
        if (new_project_modal_ != nullptr && new_project_modal_->is_open()) {
            if (tuinator::Widget* hit = new_project_modal_->hit_test(point)) {
                return hit;
            }
        }
        if (image_modal_ != nullptr && image_modal_->is_open()) {
            if (tuinator::Widget* hit = image_modal_->hit_test(point)) {
                return hit;
            }
        }
        if (search_modal_ != nullptr && search_modal_->is_open()) {
            if (tuinator::Widget* hit = search_modal_->hit_test(point)) {
                return hit;
            }
        }
        if (skills_modal_ != nullptr && skills_modal_->is_open()) {
            if (tuinator::Widget* hit = skills_modal_->hit_test(point)) {
                return hit;
            }
        }
        if (settings_modal_ != nullptr && settings_modal_->is_open()) {
            if (tuinator::Widget* hit = settings_modal_->hit_test(point)) {
                return hit;
            }
        }
        if (context_menu_ != nullptr && context_menu_->is_open()) {
            if (tuinator::Widget* hit = context_menu_->hit_test(point)) {
                return hit;
            }
        }
        if (message_composer_ != nullptr && message_composer_->has_floating_overlay_open()) {
            if (tuinator::Widget* hit = message_composer_->floating_overlay_hit_test(point)) {
                return hit;
            }
        }
        if (!children_.empty()) {
            return children_.front()->hit_test(point);
        }
        return this;
    }

    bool captures_keyboard() const override {
        if (artifact_preview_overlay_ != nullptr && artifact_preview_overlay_->is_open()) {
            return true;
        }
        if (new_project_modal_ != nullptr && new_project_modal_->is_open()) {
            return true;
        }
        if (image_modal_ != nullptr && image_modal_->is_open()) {
            return true;
        }
        if (search_modal_ != nullptr && search_modal_->is_open()) {
            return true;
        }
        if (skills_modal_ != nullptr && skills_modal_->is_open()) {
            return true;
        }
        if (settings_modal_ != nullptr && settings_modal_->is_open()) {
            return true;
        }
        if (context_menu_ != nullptr && context_menu_->is_open()) {
            return true;
        }
        return message_composer_ != nullptr && message_composer_->has_floating_overlay_open();
    }

    void paint(tuinator::PaintContext& ctx) const override {
        if (!children_.empty()) {
            children_.front()->paint(ctx);
        }
        if (settings_modal_ != nullptr && settings_modal_->is_open()) {
            const tuinator::Rect exclude_abs = settings_modal_->panel_bounds();
            const tuinator::Rect exclude_local{exclude_abs.x - bounds_.x, exclude_abs.y - bounds_.y, exclude_abs.width,
                                               exclude_abs.height};
            ctx.canvas.apply_dimming_scrim(bounds_, exclude_local, 0.78f);
            settings_modal_->paint(ctx);
        }
        if (search_modal_ != nullptr && search_modal_->is_open()) {
            const tuinator::Rect exclude_abs = search_modal_->panel_bounds();
            const tuinator::Rect exclude_local{exclude_abs.x - bounds_.x, exclude_abs.y - bounds_.y, exclude_abs.width,
                                               exclude_abs.height};
            ctx.canvas.apply_dimming_scrim(bounds_, exclude_local, 0.78f);
            search_modal_->paint(ctx);
        }
        if (skills_modal_ != nullptr && skills_modal_->is_open()) {
            const tuinator::Rect exclude_abs = skills_modal_->panel_bounds();
            const tuinator::Rect exclude_local{exclude_abs.x - bounds_.x, exclude_abs.y - bounds_.y, exclude_abs.width,
                                               exclude_abs.height};
            ctx.canvas.apply_dimming_scrim(bounds_, exclude_local, 0.78f);
            skills_modal_->paint(ctx);
        }
        if (new_project_modal_ != nullptr && new_project_modal_->is_open()) {
            new_project_modal_->paint(ctx);
        }
        if (image_modal_ != nullptr && image_modal_->is_open()) {
            image_modal_->paint(ctx);
        }
        if (artifact_preview_overlay_ != nullptr && artifact_preview_overlay_->is_open()) {
            const int area_h = std::max(10, bounds_.height - 7);
            const tuinator::Rect preview_area{bounds_.x, bounds_.y, bounds_.width, area_h};
            ctx.canvas.apply_dimming_scrim(bounds_, preview_area, 0.72f);
            artifact_preview_overlay_->paint(ctx.canvas, preview_area);
        }
        if (context_menu_ != nullptr && context_menu_->is_open()) {
            context_menu_->paint(ctx);
        }
        if (message_composer_ != nullptr && message_composer_->has_floating_overlay_open()) {
            message_composer_->paint_floating_overlay(ctx, bounds_);
        }
    }

    bool handle_event(const tuinator::Event& event) override {
        if (preprocess_event_ && preprocess_event_(event)) {
            mark_dirty();
            return true;
        }
        if (artifact_preview_overlay_ != nullptr && artifact_preview_overlay_->is_open()) {
            if (artifact_preview_overlay_->handle_event(event, artifact_preview_overlay_->last_visible_rows())) {
                mark_dirty();
                return true;
            }
        }
        if (new_project_modal_ != nullptr && new_project_modal_->is_open()) {
            if (new_project_modal_->handle_event(event)) {
                return true;
            }
        }
        if (image_modal_ != nullptr && image_modal_->is_open()) {
            if (image_modal_->handle_event(event)) {
                mark_dirty();
                return true;
            }
        }
        if (search_modal_ != nullptr && search_modal_->is_open()) {
            if (search_modal_->handle_event(event)) {
                mark_dirty();
                return true;
            }
        }
        if (skills_modal_ != nullptr && skills_modal_->is_open()) {
            if (skills_modal_->handle_event(event)) {
                mark_dirty();
                return true;
            }
        }
        if (settings_modal_ != nullptr && settings_modal_->is_open()) {
            if (settings_modal_->handle_event(event)) {
                mark_dirty();
                return true;
            }
        }
        if (context_menu_ != nullptr && context_menu_->is_open()) {
            if (context_menu_->handle_event(event)) {
                mark_dirty();
                return true;
            }
        }
        if (message_composer_ != nullptr && message_composer_->has_floating_overlay_open()) {
            if (message_composer_->handle_floating_overlay_event(event)) {
                mark_dirty();
                return true;
            }
        }
        if (!children_.empty() && children_.front()->handle_event(event)) {
            mark_dirty();
            return true;
        }
        return false;
    }

    void collect_focusable(std::vector<tuinator::Widget*>& out) override {
        if (!children_.empty()) {
            children_.front()->collect_focusable(out);
        }
    }

    tuinator::Widget* hit_test_focusable(tuinator::Point point) override {
        if (!bounds_.contains(point)) {
            return nullptr;
        }
        if (new_project_modal_ != nullptr && new_project_modal_->is_open()) {
            return new_project_modal_->hit_test_focusable(point);
        }
        if (image_modal_ != nullptr && image_modal_->is_open()) {
            return image_modal_->hit_test_focusable(point);
        }
        if (search_modal_ != nullptr && search_modal_->is_open()) {
            return search_modal_->hit_test_focusable(point);
        }
        if (skills_modal_ != nullptr && skills_modal_->is_open()) {
            return skills_modal_->hit_test_focusable(point);
        }
        if (settings_modal_ != nullptr && settings_modal_->is_open()) {
            return settings_modal_->hit_test_focusable(point);
        }
        if (context_menu_ != nullptr && context_menu_->is_open()) {
            return context_menu_->hit_test_focusable(point);
        }
        if (!children_.empty()) {
            return children_.front()->hit_test_focusable(point);
        }
        return nullptr;
    }

    std::string_view widget_type_name() const override { return "AppShell"; }

  private:
    std::unique_ptr<SessionContextMenu> context_menu_;
    std::unique_ptr<SettingsModal> settings_modal_;
    std::unique_ptr<SearchModal> search_modal_;
    std::unique_ptr<SkillsModal> skills_modal_;
    std::unique_ptr<ComposerImageModal> image_modal_;
    std::unique_ptr<NewProjectModal> new_project_modal_;
    taiji::ui::TextPreviewOverlay* artifact_preview_overlay_ = nullptr;
    MessageComposer* message_composer_ = nullptr;
    std::function<bool(const tuinator::Event&)> preprocess_event_;
};

std::unique_ptr<LeftLabel> make_sidebar_label(const std::string& text, const tuinator::Style& style) {
    return std::make_unique<LeftLabel>(text, style);
}

std::vector<std::pair<std::string, std::string>> fetch_tab_pairs(uint64_t handle, char* (*fetch)(uint64_t)) {
    std::vector<std::pair<std::string, std::string>> out;
    if (handle == 0 || fetch == nullptr) {
        return out;
    }
    char* raw = fetch(handle);
    if (raw == nullptr) {
        return out;
    }
    const std::string text(raw);
    std::free(raw);
    std::istringstream in(text);
    std::string line;
    while (std::getline(in, line)) {
        const std::size_t tab = line.find('\t');
        if (tab == std::string::npos) {
            continue;
        }
        out.emplace_back(line.substr(0, tab), line.substr(tab + 1));
    }
    return out;
}

std::vector<std::string> fetch_line_list(uint64_t handle, char* (*fetch)(uint64_t)) {
    std::vector<std::string> names;
    if (handle == 0 || fetch == nullptr) {
        return names;
    }
    char* raw = fetch(handle);
    if (raw == nullptr) {
        return names;
    }
    std::string text(raw);
    std::free(raw);
    std::size_t start = 0;
    while (start <= text.size()) {
        std::size_t end = text.find('\n', start);
        if (end == std::string::npos) {
            end = text.size();
        }
        std::string name = text.substr(start, end - start);
        if (!name.empty()) {
            names.push_back(std::move(name));
        }
        if (end >= text.size()) {
            break;
        }
        start = end + 1;
    }
    return names;
}

std::vector<std::string> fetch_mcp_server_names(uint64_t handle) {
    return fetch_line_list(handle, taiji_mcp_servers);
}

std::vector<std::string> fetch_active_skill_names(uint64_t handle) {
    return fetch_line_list(handle, taiji_active_skills);
}

std::string format_token_count(int tokens) {
    char buf[48];
    if (tokens >= 1'000'000) {
        std::snprintf(buf, sizeof(buf), "%.1fM tokens", static_cast<double>(tokens) / 1'000'000.0);
        return buf;
    }
    if (tokens >= 10'000) {
        std::snprintf(buf, sizeof(buf), "%.1fk tokens", static_cast<double>(tokens) / 1'000.0);
        return buf;
    }
    std::snprintf(buf, sizeof(buf), "%d tokens", tokens);
    return buf;
}

std::string format_context_used(double pct) {
    char buf[32];
    std::snprintf(buf, sizeof(buf), "%.0f%% used", pct);
    return buf;
}

std::string format_cost_spent(double usd) {
    char buf[32];
    if (usd < 0.01) {
        std::snprintf(buf, sizeof(buf), "$%.4f spent", usd);
    } else {
        std::snprintf(buf, sizeof(buf), "$%.2f spent", usd);
    }
    return buf;
}

std::string combined_assistant_text(const std::string& preamble, const std::string& followup) {
    if (preamble.empty()) {
        return followup;
    }
    if (followup.empty()) {
        return preamble;
    }
    return preamble + "\n\n" + followup;
}

struct TurnMetricsInput {
    bool valid = false;
    int64_t total_duration_ms = 0;
    int64_t wait_duration_ms = 0;
    int64_t thinking_duration_ms = 0;
    int64_t generation_duration_ms = 0;
    int output_tokens = 0;
    int input_tokens = 0;
    double estimated_cost_usd = 0.0;
    double tokens_per_sec = 0.0;
    bool had_thinking = false;
    int tool_calls = 0;
    int64_t tool_duration_ms = 0;
    int steps = 0;
    int context_tokens = 0;
    int context_window = 0;
    double context_used_pct = 0.0;
};

void fill_turn_metrics_raw(const TurnMetricsInput& metrics, taiji_turn_metrics_t& raw) {
    raw.total_duration_ms = static_cast<int32_t>(metrics.total_duration_ms);
    raw.wait_duration_ms = static_cast<int32_t>(metrics.wait_duration_ms);
    raw.thinking_duration_ms = static_cast<int32_t>(metrics.thinking_duration_ms);
    raw.generation_duration_ms = static_cast<int32_t>(metrics.generation_duration_ms);
    raw.output_tokens = metrics.output_tokens;
    raw.input_tokens = metrics.input_tokens;
    raw.estimated_cost_usd = metrics.estimated_cost_usd;
    raw.tokens_per_sec = metrics.tokens_per_sec;
    raw.had_thinking = metrics.had_thinking ? 1 : 0;
    raw.tool_calls = metrics.tool_calls;
    raw.tool_duration_ms = static_cast<int32_t>(metrics.tool_duration_ms);
    raw.steps = metrics.steps;
    raw.context_tokens = metrics.context_tokens;
    raw.context_window = metrics.context_window;
    raw.context_used_pct = metrics.context_used_pct;
}

std::string format_turn_metrics_line(uint64_t handle, const TurnMetricsInput& metrics, int max_width) {
    if (!metrics.valid || handle == 0) {
        return "";
    }
    taiji_turn_metrics_t raw{};
    fill_turn_metrics_raw(metrics, raw);
    char* text = taiji_format_turn_metrics(handle, &raw, max_width);
    if (text == nullptr) {
        return "";
    }
    std::string out = text;
    std::free(text);
    return out;
}

int chat_width_cols_from_pref(const std::string& width) {
    if (width == "narrow") {
        return 88;
    }
    if (width == "medium") {
        return 120;
    }
    if (width == "wide") {
        return 160;
    }
    return 0; // auto: use terminal width
}

constexpr int kNavSidebarCols = 26;
constexpr int kSidebarCols = 28;
constexpr int kMainMinCols = 48;
constexpr int kPollIntervalMs = 33;

constexpr int kStreamUiRefreshMs = 33;
constexpr int kQueueUiRefreshMs = 200;

std::optional<tuinator::Point> terminal_to_chat_content(tuinator::ScrollView* scroll,
                                                        const tuinator::Point& terminal) {
    if (scroll == nullptr) {
        return std::nullopt;
    }
    const tuinator::Rect viewport = scroll->bounds();
    if (!viewport.contains(terminal)) {
        return std::nullopt;
    }
    return tuinator::Point{terminal.x - viewport.x + scroll->scroll_x(),
                           terminal.y - viewport.y + scroll->scroll_y()};
}

bool content_point_over_widget(const tuinator::Widget* widget, const tuinator::Point& content) {
    if (widget == nullptr) {
        return false;
    }
    const tuinator::Rect bounds = widget->bounds();
    if (bounds.width <= 0 || bounds.height <= 0) {
        return false;
    }
    return bounds.contains(content);
}

std::string truncate_preview(const std::string& text, std::size_t max_len = 42) {
    if (text.size() <= max_len) {
        return text;
    }
    return text.substr(0, max_len - 1) + "…";
}

void append_utf8(std::string& out, unsigned long codepoint) {
    if (codepoint < 0x80) {
        out.push_back(static_cast<char>(codepoint));
    } else if (codepoint < 0x800) {
        out.push_back(static_cast<char>(0xC0 | (codepoint >> 6)));
        out.push_back(static_cast<char>(0x80 | (codepoint & 0x3F)));
    } else {
        out.push_back(static_cast<char>(0xE0 | (codepoint >> 12)));
        out.push_back(static_cast<char>(0x80 | ((codepoint >> 6) & 0x3F)));
        out.push_back(static_cast<char>(0x80 | (codepoint & 0x3F)));
    }
}

std::string json_unescape(const std::string& value) {
    std::string out;
    out.reserve(value.size());
    for (std::size_t i = 0; i < value.size(); ++i) {
        if (value[i] != '\\' || i + 1 >= value.size()) {
            out.push_back(value[i]);
            continue;
        }
        const char next = value[++i];
        switch (next) {
        case 'n':
            out.push_back('\n');
            break;
        case 'r':
            out.push_back('\r');
            break;
        case 't':
            out.push_back('\t');
            break;
        case '"':
        case '\\':
        case '/':
            out.push_back(next);
            break;
        case 'u': {
            // Go's json.Marshal HTML-escapes <, > and & as \u003c etc.
            if (i + 4 >= value.size()) {
                out.push_back(next);
                break;
            }
            unsigned long codepoint = 0;
            bool valid = true;
            for (int digit = 0; digit < 4; ++digit) {
                const char hex = value[i + 1 + digit];
                codepoint <<= 4;
                if (hex >= '0' && hex <= '9') {
                    codepoint |= static_cast<unsigned long>(hex - '0');
                } else if (hex >= 'a' && hex <= 'f') {
                    codepoint |= static_cast<unsigned long>(hex - 'a' + 10);
                } else if (hex >= 'A' && hex <= 'F') {
                    codepoint |= static_cast<unsigned long>(hex - 'A' + 10);
                } else {
                    valid = false;
                    break;
                }
            }
            if (!valid) {
                out.push_back(next);
                break;
            }
            i += 4;
            append_utf8(out, codepoint);
            break;
        }
        default:
            out.push_back(next);
            break;
        }
    }
    return out;
}

std::vector<std::string> json_string_array(const std::string& json) {
    std::vector<std::string> values;
    for (std::size_t i = 0; i < json.size(); ++i) {
        if (json[i] != '"') {
            continue;
        }
        std::string raw;
        ++i;
        while (i < json.size()) {
            if (json[i] == '\\' && i + 1 < json.size()) {
                raw.push_back('\\');
                raw.push_back(json[++i]);
                ++i;
                continue;
            }
            if (json[i] == '"') {
                break;
            }
            raw.push_back(json[i]);
            ++i;
        }
        values.push_back(json_unescape(raw));
    }
    return values;
}

std::string json_extract_string(const std::string& json, const std::string& key) {
    const std::string needle = "\"" + key + "\":";
    const std::size_t pos = json.find(needle);
    if (pos == std::string::npos) {
        return "";
    }
    std::size_t i = pos + needle.size();
    while (i < json.size() && (json[i] == ' ' || json[i] == '\t')) {
        ++i;
    }
    if (i >= json.size() || json[i] != '"') {
        return "";
    }
    ++i;
    std::string raw;
    while (i < json.size()) {
        if (json[i] == '"') {
            return json_unescape(raw);
        }
        if (json[i] == '\\' && i + 1 < json.size()) {
            raw.push_back(json[i]);
            raw.push_back(json[i + 1]);
            i += 2;
            continue;
        }
        raw.push_back(json[i]);
        ++i;
    }
    return "";
}

std::string json_extract_value(const std::string& json, const std::string& key) {
    const std::string needle = "\"" + key + "\":";
    const std::size_t pos = json.find(needle);
    if (pos == std::string::npos) {
        return "";
    }
    std::size_t i = pos + needle.size();
    while (i < json.size() && (json[i] == ' ' || json[i] == '\t')) {
        ++i;
    }
    if (i >= json.size()) {
        return "";
    }
    if (json[i] == '"') {
        return json_extract_string(json, key);
    }
    if (json[i] != '{' && json[i] != '[') {
        return "";
    }
    const char open = json[i];
    const char close = open == '{' ? '}' : ']';
    int depth = 0;
    const std::size_t start = i;
    for (; i < json.size(); ++i) {
        const char ch = json[i];
        if (ch == '"') {
            ++i;
            while (i < json.size()) {
                if (json[i] == '\\' && i + 1 < json.size()) {
                    i += 2;
                    continue;
                }
                if (json[i] == '"') {
                    break;
                }
                ++i;
            }
            continue;
        }
        if (ch == open) {
            ++depth;
        } else if (ch == close) {
            --depth;
            if (depth == 0) {
                return json.substr(start, i - start + 1);
            }
        }
    }
    return "";
}

double json_extract_double(const std::string& json, const std::string& key, double fallback = 0.0) {
    const std::string needle = "\"" + key + "\":";
    const std::size_t pos = json.find(needle);
    if (pos == std::string::npos) {
        return fallback;
    }
    std::size_t i = pos + needle.size();
    while (i < json.size() && (json[i] == ' ' || json[i] == '\t')) {
        ++i;
    }
    const std::size_t begin = i;
    if (i < json.size() && (json[i] == '-' || json[i] == '+')) {
        ++i;
    }
    while (i < json.size()) {
        const char ch = json[i];
        if (std::isdigit(static_cast<unsigned char>(ch)) || ch == '.') {
            ++i;
            continue;
        }
        break;
    }
    if (i == begin) {
        return fallback;
    }
    try {
        return std::stod(json.substr(begin, i - begin));
    } catch (...) {
        return fallback;
    }
}

int64_t json_extract_int(const std::string& json, const std::string& key, int64_t fallback = -1) {
    const std::string needle = "\"" + key + "\":";
    const std::size_t pos = json.find(needle);
    if (pos == std::string::npos) {
        return fallback;
    }
    std::size_t i = pos + needle.size();
    while (i < json.size() && (json[i] == ' ' || json[i] == '\t')) {
        ++i;
    }
    const std::size_t begin = i;
    if (i < json.size() && (json[i] == '-' || json[i] == '+')) {
        ++i;
    }
    while (i < json.size() && std::isdigit(static_cast<unsigned char>(json[i]))) {
        ++i;
    }
    if (i == begin) {
        return fallback;
    }
    try {
        return std::stoll(json.substr(begin, i - begin));
    } catch (...) {
        return fallback;
    }
}

bool json_extract_bool(const std::string& json, const std::string& key) {
    const std::string needle = "\"" + key + "\":";
    const std::size_t pos = json.find(needle);
    if (pos == std::string::npos) {
        return false;
    }
    std::size_t i = pos + needle.size();
    while (i < json.size() && (json[i] == ' ' || json[i] == '\t')) {
        ++i;
    }
    return json.compare(i, 4, "true") == 0;
}

std::vector<std::string> json_extract_object_array(const std::string& json, const std::string& key) {
    const std::string array_json = json_extract_value(json, key);
    if (array_json.empty() || array_json.front() != '[') {
        return {};
    }

    std::vector<std::string> out;
    std::size_t i = 1;
    while (i < array_json.size()) {
        while (i < array_json.size() && (array_json[i] == ' ' || array_json[i] == '\t' || array_json[i] == ',')) {
            ++i;
        }
        if (i >= array_json.size() || array_json[i] == ']') {
            break;
        }
        if (array_json[i] != '{') {
            break;
        }
        int depth = 0;
        const std::size_t start = i;
        for (; i < array_json.size(); ++i) {
            const char ch = array_json[i];
            if (ch == '"') {
                ++i;
                while (i < array_json.size()) {
                    if (array_json[i] == '\\' && i + 1 < array_json.size()) {
                        i += 2;
                        continue;
                    }
                    if (array_json[i] == '"') {
                        break;
                    }
                    ++i;
                }
                continue;
            }
            if (ch == '{') {
                ++depth;
            } else if (ch == '}') {
                --depth;
                if (depth == 0) {
                    out.push_back(array_json.substr(start, i - start + 1));
                    ++i;
                    break;
                }
            }
        }
    }
    return out;
}

} // namespace

bool ChatApp::parse_tool_event(const std::string& json, std::size_t turn_index, ToolEventUpdate& update) {
    const std::string type = json_extract_string(json, "type");
    update.turn_index = turn_index;
    update.tool_name = json_extract_string(json, "tool_name");

    if (type == "tool_call") {
        update.kind = ToolEventUpdate::Kind::ToolCall;
        update.args = json_extract_value(json, "args");
        update.is_mcp = json_extract_bool(json, "is_mcp");
        update.is_skill = json_extract_bool(json, "is_skill");
        update.is_decision = json_extract_bool(json, "is_decision");
        update.is_ask_user = json_extract_bool(json, "is_ask_user");
        if (update.tool_name == "invoke_skill") {
            update.is_skill = true;
        }
        if (update.tool_name == "decide") {
            update.is_decision = true;
        }
        if (update.tool_name == "ask_user") {
            update.is_ask_user = true;
        } else if (update.tool_name == "tool_search" && !update.args.empty()) {
            const std::string target = chat_json::extract_top_level_string(update.args, "name");
            if (target == "ask_user") {
                const std::string args_json = chat_json::extract_top_level_string(update.args, "args_json");
                const std::string raw_args = chat_json::extract_top_level_value(update.args, "args");
                update.is_ask_user = true;
                update.tool_name = "ask_user";
                if (!args_json.empty()) {
                    update.args = args_json;
                } else if (!raw_args.empty() && raw_args != "null") {
                    update.args = raw_args;
                } else {
                    update.args = "{}";
                }
            }
        }
        update.skill_name = json_extract_string(json, "skill_name");
        update.mcp_server = json_extract_string(json, "mcp_server");
        const std::string data_json = json_extract_value(json, "data");
        if (!data_json.empty()) {
            update.subagent_id = json_extract_string(data_json, "subagent_id");
            update.is_manual = json_extract_bool(data_json, "manual");
        }
        return true;
    }
    if (type == "observation") {
        update.kind = ToolEventUpdate::Kind::Observation;
        update.text = json_extract_string(json, "text");
        update.diff = json_extract_string(json, "diff");
        update.duration_ms = json_extract_int(json, "duration_ms", -1);
        update.is_mcp = json_extract_bool(json, "is_mcp");
        update.is_skill = json_extract_bool(json, "is_skill");
        update.is_decision = json_extract_bool(json, "is_decision");
        update.is_ask_user = json_extract_bool(json, "is_ask_user");
        if (update.tool_name == "invoke_skill") {
            update.is_skill = true;
        }
        if (update.tool_name == "decide") {
            update.is_decision = true;
        }
        if (update.tool_name == "ask_user") {
            update.is_ask_user = true;
        } else if (update.tool_name == "tool_search" && !update.args.empty()) {
            const std::string target = chat_json::extract_top_level_string(update.args, "name");
            if (target == "ask_user") {
                const std::string args_json = chat_json::extract_top_level_string(update.args, "args_json");
                const std::string raw_args = chat_json::extract_top_level_value(update.args, "args");
                update.is_ask_user = true;
                update.tool_name = "ask_user";
                if (!args_json.empty()) {
                    update.args = args_json;
                } else if (!raw_args.empty() && raw_args != "null") {
                    update.args = raw_args;
                } else {
                    update.args = "{}";
                }
            }
        }
        update.skill_name = json_extract_string(json, "skill_name");
        const std::string data_json = json_extract_value(json, "data");
        if (!data_json.empty() && update.diff.empty()) {
            update.diff = json_extract_string(data_json, "diff");
        }
        if (update.is_skill && update.skill_name.empty() && !data_json.empty()) {
            update.skill_name = json_extract_string(data_json, "skill");
        }
        if (update.is_decision && !data_json.empty()) {
            update.decision_driver = json_extract_string(data_json, "driver");
        }
        if (!data_json.empty()) {
            update.subagent_id = json_extract_string(data_json, "subagent_id");
        }
        update.mcp_server = json_extract_string(json, "mcp_server");
        if (update.diff.empty()) {
            const std::string data_key = "\"data\":";
            const std::size_t data_pos = json.find(data_key);
            if (data_pos != std::string::npos) {
                update.diff = json_extract_string(json.substr(data_pos), "diff");
            }
        }
        return true;
    }
    if (type == "think_delta") {
        update.kind = ToolEventUpdate::Kind::ThinkDelta;
        update.text = json_extract_string(json, "text");
        const std::string data_json = json_extract_value(json, "data");
        if (!data_json.empty()) {
            update.subagent_id = json_extract_string(data_json, "subagent_id");
        }
        return true;
    }
    if (type == "thought_start") {
        update.kind = ToolEventUpdate::Kind::ThoughtStart;
        const std::string data_json = json_extract_value(json, "data");
        if (!data_json.empty()) {
            update.subagent_id = json_extract_string(data_json, "subagent_id");
        }
        return true;
    }
    if (type == "thought") {
        update.kind = ToolEventUpdate::Kind::Thought;
        update.text = json_extract_string(json, "text");
        update.duration_ms = json_extract_int(json, "duration_ms", -1);
        const std::string data_json = json_extract_value(json, "data");
        if (!data_json.empty()) {
            update.subagent_id = json_extract_string(data_json, "subagent_id");
        }
        return true;
    }
    return false;
}

namespace {

std::string getenv_string(const char* name) {
    if (const char* value = std::getenv(name)) {
        return std::string(value);
    }
    return {};
}

bool getenv_truthy(const char* name) {
    const std::string value = getenv_string(name);
    return value == "1" || value == "true" || value == "yes";
}

void unsetenv_if_set(const char* name) {
#if defined(_WIN32)
    _putenv_s(name, "");
#else
    unsetenv(name);
#endif
}

bool is_cancellation_error(const std::string& error) {
    return is_ui_cancellation_error(error);
}

} // namespace

ChatApp::ChatApp(tuinator::Application& app)
    : app_(app), theme_(ui_apply_stylesheet(app_, "dark")) {
    thinking_style_ = ui_thinking_style();
    input_style_ = ui_composer_input_style();
    input_focused_style_ = input_style_;

    footer_text_ = ui_shell("status.starting").empty() ? "Starting…" : ui_shell("status.starting");
}

ChatApp::~ChatApp() {
    if (init_thread_.joinable()) {
        init_thread_.join();
    }
    if (worker_busy_) {
        taiji_cancel(taiji_handle_);
    }
    if (worker_.joinable()) {
        worker_.join();
    }
    for (std::thread& t : subagent_threads_) {
        if (t.joinable()) {
            t.join();
        }
    }
    subagent_threads_.clear();
    subagent_ctxs_.clear();
    for (std::thread& t : compact_threads_) {
        if (t.joinable()) {
            t.join();
        }
    }
    compact_threads_.clear();
    if (stt_thread_.joinable()) {
        stt_thread_.join();
    }
    if (call_thread_.joinable()) {
        call_thread_.join();
    }
    if (tts_thread_.joinable()) {
        tts_thread_.join();
    }
    if (taiji_handle_ != 0) {
        taiji_tts_stop(taiji_handle_);
        taiji_close(taiji_handle_);
    }
}

void ChatApp::set_root() {
    startup_project_root_ = getenv_string("TAIJI_START_PROJECT");
    startup_new_session_ = getenv_truthy("TAIJI_START_NEW_SESSION");
    startup_local_mode_ = getenv_truthy("TAIJI_LOCAL");
    unsetenv_if_set("TAIJI_START_PROJECT");
    unsetenv_if_set("TAIJI_START_NEW_SESSION");

    auto shell = std::make_unique<AppShell>(theme_);
    shell->set_widget_id("taiji-shell");
    shell->set_test_id(taiji::ui::test_id::kAppShell);
    session_context_menu_ = shell->context_menu();
    settings_modal_ = shell->settings_modal();
    search_modal_ = shell->search_modal();
    if (search_modal_ != nullptr) {
        search_modal_->set_handle(taiji_handle_);
        search_modal_->set_on_select([this](const std::string& project_root, const std::string& session_id) {
            switch_to_session(project_root, session_id);
        });
        search_modal_->set_on_close([this]() {
            app_.repaint_all();
        });
    }
    skills_modal_ = shell->skills_modal();
    if (skills_modal_ != nullptr) {
        skills_modal_->set_on_invoke([this](const std::string& name) {
            refresh_status_footer();
            submit_message("/skills " + name);
            app_.repaint_all();
        });
        skills_modal_->set_on_insert([this](const std::string& name) {
            if (input_ != nullptr) {
                input_->set_value("/skills " + name + " ");
            }
            focus_input();
            refresh_status_footer();
            app_.repaint_all();
        });
        skills_modal_->set_on_pin([this](const std::string& name, bool pinned) {
            if (taiji_handle_ != 0) {
                char* err = nullptr;
                taiji_skill_set_pinned(taiji_handle_, const_cast<char*>(name.c_str()), pinned ? 1 : 0, &err);
                if (err != nullptr) {
                    set_footer_status(std::string("Pin failed: ") + err);
                    std::free(err);
                } else {
                    set_footer_status(pinned ? ("Pinned skill · " + name) : ("Unpinned skill · " + name));
                }
            }
            refresh_skills_modal();
            refresh_skills_sidebar();
            app_.repaint_all();
        });
        skills_modal_->set_on_toggle_disabled([this](const std::string& name, bool disabled) {
            if (taiji_handle_ != 0) {
                char* err = nullptr;
                taiji_skill_set_disabled(taiji_handle_, const_cast<char*>(name.c_str()), disabled ? 1 : 0, &err);
                if (err != nullptr) {
                    set_footer_status(std::string("Toggle failed: ") + err);
                    std::free(err);
                } else {
                    set_footer_status(disabled ? ("Disabled skill · " + name) : ("Enabled skill · " + name));
                }
            }
            refresh_skills_modal();
            refresh_skills_sidebar();
            app_.repaint_all();
        });
        skills_modal_->set_on_reload([this]() {
            handle_skills_reload_command();
            refresh_skills_modal();
            refresh_skills_sidebar();
            app_.repaint_all();
        });
        skills_modal_->set_on_close([this]() {
            refresh_status_footer();
            app_.repaint_all();
        });
    }
    image_preview_modal_ = shell->image_modal();
    new_project_modal_ = shell->new_project_modal();
    shell->set_artifact_preview_overlay(&artifact_preview_overlay_);
    artifact_preview_overlay_.set_on_promote([this](const taiji::ui::TextPreviewData& data) {
        if (!data.promote_id.empty()) {
            promote_artifact_by_id(data.promote_id);
        }
    });
    artifact_preview_overlay_.set_on_edit([this](const taiji::ui::TextPreviewData& data) {
        if (!data.abs_path.empty()) {
            const auto res = taiji::external_editor::launch_with_suspend(app_, data.abs_path, false);
            if (res.mtime_changed) {
                refresh_artifacts_sidebar();
            }
        }
    });
    settings_modal_->set_handle(taiji_handle_);
    settings_modal_->set_repo_dir_picker([this]() { return pick_repo_directory(); });
    settings_modal_->set_instructions_editor_launcher([this](const std::string& path) {
        const auto res = taiji::external_editor::launch_with_suspend(app_, path, true);
        return res.ok;
    });
    settings_modal_->set_external_editor_launcher([this](const std::string& path, bool& mtime_changed) {
        const auto res = taiji::external_editor::launch_with_suspend(app_, path, false);
        mtime_changed = res.mtime_changed;
        return res.ok;
    });
    settings_modal_->set_on_sources_changed([this]() {
        refresh_sources_sidebar();
        refresh_tools_sidebar();
    });
    settings_modal_->set_on_artifacts_changed([this]() {
        refresh_artifacts_sidebar();
        refresh_sources_sidebar();
        refresh_tools_sidebar();
    });
    settings_modal_->set_workspace_folders_provider([this]() {
        std::vector<SettingsModal::FolderOption> out;
        if (session_nav_ != nullptr) {
            for (const auto& g : session_nav_->folders()) {
                if (g.root.empty()) {
                    continue;
                }
                SettingsModal::FolderOption opt;
                opt.name = g.name;
                opt.path = g.root;
                out.push_back(std::move(opt));
            }
        }
        return out;
    });
    settings_modal_->set_on_preview_baseline([this](const SettingsModal::Draft& draft) {
        preview_layout_baseline_ = draft;
    });
    settings_modal_->set_on_preview([this](const SettingsModal::Draft& draft) {
        const bool relayout = !preview_layout_baseline_.has_value() ||
                              SettingsModal::preview_needs_chat_layout(*preview_layout_baseline_, draft);
        preview_layout_baseline_ = draft;
        apply_ui_theme(draft.ui_theme);
        if (!relayout) {
            return;
        }
        // Live preview while cycling chat width in settings (before Ctrl+S).
        chat_max_width_cols_ = chat_width_cols_from_pref(draft.chat_width);
        update_chat_wrap_widths();
        apply_message_time_prefs(draft.message_timestamps, draft.message_time_clock);
        apply_sticky_user_message_pref(draft.sticky_user_message);
        ui_apply_corners_pref(draft.ui_corners);
        if (context_panel_ != nullptr) {
            context_panel_->set_bar_style(draft.context_bar_style);
        }
        ui_apply_chat_message_prefs(draft.user_message_style, draft.user_message_align, draft.user_message_max_width_pct,
                                    draft.assistant_message_style, draft.assistant_message_align,
                                    draft.assistant_message_max_width_pct);
        ui_apply_message_fill_background(draft.user_message_fill_background, draft.assistant_message_fill_background);
        apply_navigation_prefs(draft.keybinding_style, draft.vim_escape_sequence, draft.leader_key);
        ui_set_locale(draft.ui_locale);
        sync_go_display_locales(taiji_handle_, draft.ui_locale, draft.tool_labels_locale);
        refresh_shell_strings();
        if (message_composer_ != nullptr) {
            message_composer_->refresh_locale_strings();
        }
        if (settings_modal_ != nullptr && settings_modal_->is_open()) {
            settings_modal_->refresh_translated_content();
        }
        if (sidebar_footer_ != nullptr) {
            sidebar_footer_->mark_dirty();
        }
        if (input_ != nullptr) {
            input_->sync_frame_border_style();
        }
        ui_set_tool_expand_display(draft.tool_expand_show_parameters, draft.tool_expand_show_result,
                                   draft.tool_expand_args_format, draft.tool_expand_result_format);
        for (TurnView& view : turn_views_) {
            if (view.activity != nullptr) {
                view.activity->mark_dirty();
                view.activity->mark_layout_dirty();
            }
        }
        request_chat_layout_refresh();
        refresh_user_message_chrome();
        refresh_user_time_labels_on_screen();
        app_.repaint_all();
    });
    settings_modal_->set_on_closed([this](bool applied) {
        app_.set_pointer_hover_tracking(true);
        // Always restore appearance prefs from the saved settings: reverts live
        // preview changes when the modal was cancelled, and picks up new values
        // after apply.
        if (taiji_handle_ != 0) {
            refresh_appearance_prefs();
        }
        if (applied && taiji_handle_ != 0) {
            refresh_input_model_info();
            refresh_context_sidebar();
            refresh_session_sidebar();
            refresh_session_nav();
            refresh_repos_sidebar();
            refresh_tools_sidebar();
            refresh_mcp_sidebar();
            refresh_skills_sidebar();
            refresh_decisions_sidebar();
            refresh_todos_sidebar();
            refresh_status_footer();
            refresh_speech_input_prefs();
        }
        focus_input();
        app_.repaint_all();
    });
    session_context_menu_->set_on_open_changed([this](bool open) {
        if (!open && session_nav_ != nullptr) {
            session_nav_->clear_context_target();
        }
        app_.set_pointer_hover_tracking(true);
        app_.repaint_all();
    });

    auto workspace_root = std::make_unique<MainPanelVBox>(tuinator::BoxOptions{.gap = 0, .padding = 0});

    auto main_column = std::make_unique<MainPanelVBox>(tuinator::BoxOptions{.gap = 1, .padding = 0});
    main_column_ = main_column.get();
    main_column->set_flex(1);

    auto chat_header = std::make_unique<ChatSessionHeader>(theme_);
    chat_header_ = chat_header.get();
    chat_header_->set_on_toggle_left_sidebar([this]() { toggle_left_sidebar(); });
    chat_header_->set_on_toggle_right_sidebar([this]() { toggle_right_sidebar(); });
    main_column->add_child(std::move(chat_header));

    auto graph_strip = std::make_unique<GraphPanel>(theme_);
    graph_panel_ = graph_strip.get();
    graph_panel_->set_layout(GraphPanel::Layout::HorizontalStrip);
    graph_panel_->set_on_layout_changed([this]() { app_.repaint_all(); });
    main_column->add_child(std::move(graph_strip));

    auto empty_state = std::make_unique<ChatEmptyState>(theme_);
    auto chat_log = std::make_unique<MainPanelVBox>(
        tuinator::BoxOptions{.gap = ui_message_spacing_lines(), .padding = 0});
    chat_log_ = chat_log.get();

    auto live_divider = std::make_unique<ChatMessage>("", tuinator::Style{}, ChatMessage::Align::Left,
                                                      ChatMessage::Variant::UserPrompt);
    live_divider->set_compact_summary(true);
    live_divider->set_visible(false);
    compact_live_divider_ = live_divider.get();

    auto chat_scroll_content = std::make_unique<MainPanelVBox>(tuinator::BoxOptions{.gap = 0, .padding = 0});
    chat_scroll_content_ = chat_scroll_content.get();
    chat_scroll_content->add_child(std::move(chat_log));
    chat_scroll_content->add_child(std::move(live_divider));

    tuinator::ScrollViewOptions scroll_options;
    scroll_options.width = 0;
    scroll_options.height = 0;
    scroll_options.scrollbars = ui_chat_scrollbar_options();
    scroll_options.background = ui_main_panel_style();
    auto chat_scroll = std::make_unique<tuinator::ScrollView>(std::move(chat_scroll_content), scroll_options);

    auto middle_pane = std::make_unique<ChatMiddlePane>(std::move(empty_state), std::move(chat_scroll));
    middle_pane_ = middle_pane.get();
    empty_state_ = static_cast<ChatEmptyState*>(middle_pane_->empty_state());
    if (empty_state_ != nullptr) {
        empty_state_->set_on_quick_action([this](int index) { trigger_empty_quick_action(index); });
    }
    chat_scroll_ = static_cast<tuinator::ScrollView*>(middle_pane_->chat_scroll());
    middle_pane_->set_sticky_user_resolver([this]() { return resolve_sticky_user_message(); });
    middle_pane_->set_sticky_user_message_enabled(sticky_user_message_enabled_);
    middle_pane->set_flex(1);
    main_column->add_child(std::move(middle_pane));

    tuinator::TextInputOptions input_options;
    input_options.min_width = 16;
    input_options.chrome = tuinator::TextInputChrome::Framed;
    input_options.framed_border_style = ui_frame_border_style();
    input_options.max_content_lines = 5;
    input_options.soft_wrap = true;
    input_options.content_pad_left = 1;
    input_options.content_pad_right = 6;
    input_options.prompt = "› ";
    {
        const std::string ph = ui_tr("common", "composer.placeholder");
        input_options.placeholder = ph.empty() ? "Write a message…" : ph;
    }
    auto message_composer =
        std::make_unique<MessageComposer>(input_options, input_style_, input_focused_style_, theme_);
    message_composer_ = message_composer.get();
    sync_composer_agent_label();
    message_composer_->set_overlay_hosted_externally(true);
    shell->set_message_composer(message_composer_);
    message_composer_->set_theme_picker_shortcut(key_open_theme_picker_);
    input_ = message_composer_->text_input();
    input_->set_on_change([this](const std::string& value) {
        if (message_composer_ != nullptr) {
            message_composer_->notify_input_changed(value);
        }
        if (session_nav_ != nullptr && taiji_handle_ != 0 && taiji_session_is_draft(taiji_handle_) != 0 &&
            current_session_name().empty()) {
            session_nav_->set_draft_title(value);
        }
        if (input_ != nullptr) {
            input_->mark_dirty();
        }
        if (value.find('\n') != std::string::npos) {
            request_chat_layout_refresh();
        }
        app_.invalidate();
    });
    message_composer_->set_host_context([this]() { return build_message_composer_context(); });
    message_composer_->set_on_plan_handoff([this](const std::string& command) { submit_message(command); });
    bind_slash_model_think_commands();
    message_composer_->set_async_image_attach(true);
    message_composer_->set_on_request_async_pick([this](const std::string& kind) {
        launch_async_attach_picker(kind);
    });
    message_composer_->set_on_pick_attach_folder([this]() -> std::string {
        const auto picked = pick_repo_directory();
        return picked.has_value() ? *picked : std::string{};
    });
    message_composer_->set_on_pick_attach_file([]() -> std::string {
        auto run_cmd = [](const char* command, int* exit_code) -> std::string {
            FILE* pipe = popen(command, "r");
            if (pipe == nullptr) {
                if (exit_code != nullptr) {
                    *exit_code = -1;
                }
                return {};
            }
            std::string line;
            char buffer[4096];
            while (const char* chunk = std::fgets(buffer, static_cast<int>(sizeof(buffer)), pipe)) {
                line += chunk;
            }
            const int status = pclose(pipe);
            if (exit_code != nullptr) {
                *exit_code = WIFEXITED(status) ? WEXITSTATUS(status) : -1;
            }
            while (!line.empty() && (line.back() == '\n' || line.back() == '\r')) {
                line.pop_back();
            }
            return line;
        };
        int rc = 0;
        std::string path = run_cmd("zenity --file-selection </dev/null 2>/dev/null", &rc);
        if (!path.empty() || rc == 1) {
            return path;
        }
        return run_cmd("kdialog --getopenfilename . </dev/null 2>/dev/null", nullptr);
    });
    message_composer_->set_on_pick_attach_image([]() -> std::string {
        auto run_cmd = [](const char* command, int* exit_code) -> std::string {
            FILE* pipe = popen(command, "r");
            if (pipe == nullptr) {
                if (exit_code != nullptr) {
                    *exit_code = -1;
                }
                return {};
            }
            std::string line;
            char buffer[4096];
            while (const char* chunk = std::fgets(buffer, static_cast<int>(sizeof(buffer)), pipe)) {
                line += chunk;
            }
            const int status = pclose(pipe);
            if (exit_code != nullptr) {
                *exit_code = WIFEXITED(status) ? WEXITSTATUS(status) : -1;
            }
            while (!line.empty() && (line.back() == '\n' || line.back() == '\r')) {
                line.pop_back();
            }
            return line;
        };
        int rc = 0;
        std::string path = run_cmd(
            "zenity --file-selection --file-filter='Images | *.png *.jpg *.jpeg *.webp *.gif *.bmp' </dev/null 2>/dev/null",
            &rc);
        if (!path.empty() || rc == 1) {
            return path;
        }
        return run_cmd("kdialog --getopenfilename . '*.png *.jpg *.jpeg *.webp *.gif *.bmp' </dev/null 2>/dev/null",
                       nullptr);
    });
    message_composer_->set_on_attach_error([this](const std::string& msg) {
        set_footer_status(msg);
        app_.repaint_all();
    });
    message_composer_->set_on_attachments_changed([this]() {
        sync_prompt_and_chat_layout();
        app_.repaint_all();
    });
    message_composer_->set_on_palette_open_changed([this](bool /*open*/) {
        // Floating + Attach & Tools menu does NOT shift or resize the chat feed / TAIJI splash.
        if (message_composer_ != nullptr &&
            (message_composer_->is_theme_picker_open() || message_composer_->is_model_picker_open() ||
             message_composer_->is_thinking_picker_open() || message_composer_->is_actor_picker_open() ||
             message_composer_->is_slash_picker_open())) {
            sync_prompt_and_chat_layout();
        }
        if (message_composer_ != nullptr && !message_composer_->is_theme_picker_open()) {
            refresh_input_model_info();
            focus_input();
        }
        refresh_status_footer();
        app_.repaint_all();
    });
    message_composer_->set_on_theme_preview([this](const std::string& theme_id) {
        apply_ui_theme(theme_id);
    });
    message_composer_->set_on_model_picked([this](const std::string& model_id) {
        if (taiji_handle_ == 0 || model_id.empty()) {
            return;
        }
        thinking_choice_.clear();
        thinking_choice_model_.clear();
        chat_thinking_mode_.clear();
        if (ensure_active_session()) {
            taiji_session_set_model(taiji_handle_, const_cast<char*>(model_id.c_str()));
        }
        refresh_input_model_info();
        const std::string picked = format_model_display_label(model_id);
        if (!picked.empty()) {
            note_chat_model_label(picked);
            if (input_ != nullptr) {
                input_->set_model_info(chat_model_label_, input_->provider_label());
            }
        }
        if (context_panel_ != nullptr) {
            context_panel_->set_model_label(chat_model_label_);
            context_panel_->set_thinking_mode(chat_thinking_mode_);
        }
        app_.repaint_all();
    });
    message_composer_->set_on_thinking_picked([this](const std::string& level) {
        if (level.empty() || taiji_handle_ == 0) {
            return;
        }
        char* model = taiji_model_name(taiji_handle_);
        thinking_choice_model_ = model != nullptr ? model : "";
        if (model != nullptr) {
            std::free(model);
        }
        thinking_choice_ = level;
        chat_thinking_mode_ = level;
        ensure_active_session();
        sync_thinking_level();
        if (input_ != nullptr) {
            input_->set_thinking_mode(level);
        }
        if (context_panel_ != nullptr) {
            context_panel_->set_thinking_mode(level);
        }
        app_.repaint_all();
    });
    message_composer_->set_on_theme_picked([this](const std::string& theme_id) {
        apply_ui_theme(theme_id);
        if (settings_modal_ != nullptr && taiji_handle_ != 0) {
            settings_modal_->set_handle(taiji_handle_);
            settings_modal_->persist_chat_ui_theme(theme_id);
        }
        refresh_status_footer();
        sync_prompt_and_chat_layout();
        app_.repaint_all();
    });
    message_composer_->set_on_image_preview([this](const tuinator::TerminalImage& image, const std::string& caption) {
        if (image_preview_modal_ != nullptr) {
            image_preview_modal_->open(image, caption);
            app_.repaint_all();
        }
    });
    message_composer_->set_on_open_model_picker([this]() { open_model_picker(); });
    message_composer_->set_on_cancel([this]() {
        if (taiji_handle_ != 0) {
            taiji_cancel(taiji_handle_);
        }
    });
    message_composer_->set_on_submit([this](const std::string& value) {
        if (message_composer_ != nullptr) {
            apply_composer_session_prefs(*message_composer_);
        }
        submit_message(value);
        if (message_composer_ != nullptr) {
            message_composer_->clear_after_send();
        }
    });
    message_composer_->set_on_call_mute([this]() { toggle_call_mute(); });
    message_composer_->set_on_call_hangup([this]() { stop_call_mode(); });

    auto question = std::make_unique<QuestionComposer>(input_style_, input_focused_style_);
    question->set_on_submit([this](const std::string& request_id, std::vector<std::vector<std::string>> answers) {
        submit_question_answers(request_id, std::move(answers));
    });
    question->set_on_reject([this](const std::string& request_id) { reject_question_prompt(request_id); });

    auto composer_switch = std::make_unique<ComposerSwitch>(std::move(message_composer), std::move(question));
    composer_switch_ = composer_switch.get();
    if (input_ != nullptr) {
        input_->set_quick_key_handler([this](const tuinator::KeyPress& key) {
            if (message_composer_ != nullptr && message_composer_->route_plan_handoff_key(key)) {
                return true;
            }
            if (message_composer_ != nullptr && message_composer_->try_paste_shortcut(key)) {
                return true;
            }
            if (!prompt_allows_quick_actions()) {
                return false;
            }
            return empty_state_ != nullptr && empty_state_->is_visible() && empty_state_->try_quick_action(key);
        });
    }
    question_composer_ = static_cast<QuestionComposer*>(composer_switch_->question_widget());
    auto bottom_bar = std::make_unique<MainPanelVBox>(tuinator::BoxOptions{.gap = 0, .padding = 0});

    tuinator::Style mic_style = input_style_;
    tuinator::Style mic_recording = input_style_;
    mic_recording.foreground_rgb = ui_danger();
    tuinator::Style mic_hover = input_focused_style_;
    auto speech_mic = std::make_unique<SpeechMicButton>(
        mic_style, mic_recording, mic_hover, [this]() { toggle_speech_input(); });
    speech_mic_ = speech_mic.get();

    tuinator::Style call_active = input_style_;
    call_active.foreground_rgb = ui_status_ok();
    auto call_btn = std::make_unique<CallToggleButton>(
        mic_style, call_active, mic_hover, [this]() { toggle_call_mode(); });
    call_button_ = call_btn.get();

    auto input_bar = std::make_unique<ChatInputBar>();
    input_bar_ = input_bar.get();
    input_bar->set_composer(std::move(composer_switch));
    input_bar->set_mic(std::move(speech_mic));
    input_bar->set_call_button(std::move(call_btn));

    auto composer = std::make_unique<MainPanelVBox>(tuinator::BoxOptions{.gap = 0, .padding = 0});
    QueueStatusBar::Callbacks queue_cb;
    queue_cb.on_pop = [this](std::size_t idx) { pop_queued_to_input(idx); };
    queue_cb.on_send_now = [this](std::size_t idx) { send_queued_now(idx); };
    queue_cb.on_delete = [this](std::size_t idx) { drop_queued_at(idx); };
    queue_cb.on_clear_all = [this]() { clear_all_queued(); };
    queue_cb.on_toggle = [this](bool) {
        sync_queue_junctions();
        request_chat_layout_refresh();
    };
    auto queue_bar = std::make_unique<QueueStatusBar>(theme_, std::move(queue_cb));
    queue_bar_ = queue_bar.get();
    composer->add_child(std::move(queue_bar));
    composer->add_child(std::move(input_bar));

    bottom_bar->add_child(std::move(composer));

    tuinator::Style footer_path_style = ui_secondary_style(theme_);
    tuinator::Style footer_status_style = theme_.label;
    auto status_footer = std::make_unique<StatusFooter>(footer_path_style, footer_status_style);
    status_footer_ = status_footer.get();
    bottom_bar->add_child(std::move(status_footer));
    main_column->add_child(std::move(bottom_bar));

    auto sidebar = std::make_unique<SidebarPanelVBox>(tuinator::BoxOptions{.gap = 0, .padding = 0});
    auto sidebar_body = std::make_unique<SidebarPanelVBox>(tuinator::BoxOptions{.gap = 0, .padding = 0});
    sidebar_body->set_flex(1);

    auto context_panel = std::make_unique<ContextPanel>(theme_);
    context_panel_ = context_panel.get();
    shell->set_preprocess_event([this](const tuinator::Event& event) {
        const auto* key = std::get_if<tuinator::KeyPress>(&event);
        if (key == nullptr) {
            return false;
        }
        const bool settings_open = settings_modal_ != nullptr && settings_modal_->is_open();
        const bool search_open = search_modal_ != nullptr && search_modal_->is_open();
        const bool skills_open = skills_modal_ != nullptr && skills_modal_->is_open();
        const bool new_project_open = new_project_modal_ != nullptr && new_project_modal_->is_open();
        if (settings_open || search_open || skills_open || new_project_open) {
            return false;
        }
        if (ui_key_ctrl_char(*key, 'f')) {
            open_search_modal();
            return true;
        }
        if (ui_key_plain_char(*key, '/') &&
            (focus_pane_ != UiFocusPane::Prompt || (vim_modal_enabled_ && input_mode_ == UiInputMode::Normal))) {
            open_search_modal();
            return true;
        }
        if (ui_key_ctrl_char(*key, 's')) {
            toggle_settings_modal();
            return true;
        }
        if (ui_key_ctrl_char(*key, 'b')) {
            toggle_left_sidebar();
            return true;
        }
        if (ui_key_ctrl_char(*key, 'e')) {
            toggle_right_sidebar();
            return true;
        }
        if (ui_key_ctrl_char(*key, 'g')) {
            if (graph_panel_ != nullptr && graph_panel_->is_active()) {
                graph_panel_->toggle_tree_overlay();
                if (main_column_ != nullptr) {
                    main_column_->mark_layout_dirty();
                }
                app_.repaint_all();
                return true;
            }
        }
        if (try_graph_hotkey(*key)) {
            return true;
        }
        const bool model_picker_open =
            message_composer_ != nullptr && message_composer_->is_model_picker_open();
        if (model_picker_open) {
            if (message_composer_->route_model_picker_key(*key) ||
                message_composer_->insert_picker_query_key(*key)) {
                message_composer_->mark_dirty();
                app_.repaint_all();
                return true;
            }
            return false;
        }
        const bool thinking_picker_open =
            message_composer_ != nullptr && message_composer_->is_thinking_picker_open();
        if (thinking_picker_open) {
            if (message_composer_->route_thinking_picker_key(*key) ||
                message_composer_->insert_picker_query_key(*key)) {
                message_composer_->mark_dirty();
                app_.repaint_all();
                return true;
            }
            return false;
        }
        const bool theme_picker_open =
            message_composer_ != nullptr && message_composer_->is_theme_picker_open();
        if (theme_picker_open) {
            if (message_composer_->route_theme_picker_key(*key) ||
                message_composer_->insert_picker_query_key(*key)) {
                message_composer_->mark_dirty();
                app_.repaint_all();
                return true;
            }
            return false;
        }
        const bool actor_picker_open =
            message_composer_ != nullptr && message_composer_->is_actor_picker_open();
        if (actor_picker_open) {
            if (message_composer_->route_actor_picker_key(*key)) {
                message_composer_->mark_dirty();
                app_.repaint_all();
                return true;
            }
        }
        const bool slash_picker_open =
            message_composer_ != nullptr && message_composer_->is_slash_picker_open();
        if (slash_picker_open) {
            if (message_composer_->route_slash_picker_key(*key)) {
                message_composer_->mark_dirty();
                app_.repaint_all();
                return true;
            }
        }
        const bool palette_open = message_composer_ != nullptr && message_composer_->is_palette_open();
        if (palette_open) {
            if (message_composer_->route_palette_key(*key)) {
                message_composer_->mark_dirty();
                app_.repaint_all();
                return true;
            }
        }
        if (handle_global_keypress(*key)) {
            return true;
        }
        if (key->key == tuinator::Key::Escape && !key->ctrl && !key->alt) {
            if (call_active_) {
                stop_call_mode();
                return true;
            }
            if (stt_recording_) {
                cancel_speech_input();
                return true;
            }
            if (is_viewing_subagent() && !viewed_agent_interactive_) {
                close_agent_transcript();
                return true;
            }
            if (is_viewing_subagent() && viewed_agent_interactive_) {
                const auto bit = subagent_busy_.find(viewed_agent_id_);
                if (bit != subagent_busy_.end() && bit->second && taiji_handle_ != 0) {
                    taiji_cancel_agent(taiji_handle_, const_cast<char*>(viewed_agent_id_.c_str()));
                    return true;
                }
                close_agent_transcript();
                return true;
            }
            if (worker_busy_) {
                taiji_cancel(taiji_handle_);
                return true;
            }
            if (is_current_session_compacting()) {
                taiji_cancel(taiji_handle_);
                return true;
            }
            if (pending_edit_turn_.has_value() && !composer_blocks_vim_escape()) {
                cancel_edit_turn();
                return true;
            }
            if (editing_queue_turn_.has_value() && !composer_blocks_vim_escape()) {
                cancel_edit_queue();
                return true;
            }
            if (vim_modal_enabled_ && !composer_blocks_vim_escape() && !question_prompt_active_) {
                if (input_mode_ == UiInputMode::Insert && focus_pane_ == UiFocusPane::Prompt) {
                    enter_normal_mode();
                    return true;
                }
                if (input_mode_ == UiInputMode::Normal) {
                    return true;
                }
            }
            // Tuinator quits the app when Escape is not handled; keep the composer/session open.
            return true;
        }
        if (ui_key_plain_char(*key, 'd') &&
            (focus_pane_ != UiFocusPane::Prompt || (vim_modal_enabled_ && input_mode_ == UiInputMode::Normal))) {
            if (toggle_last_error_details()) {
                return true;
            }
        }
        if (call_active_ && !key->ctrl && !key->alt) {
            if (ui_key_plain_char(*key, ' ')) {
                toggle_call_mute();
                return true;
            }
            if (key->key == tuinator::Key::Enter && !key->shift) {
                force_send_call_utterance();
                return true;
            }
        }
        if (key->key == tuinator::Key::Enter && !key->ctrl && !key->alt && !key->shift &&
            stt_recording_ && stt_indicator_mode_ != "text") {
            toggle_speech_input();
            return true;
        }
        if (ui_keybinding_matches("Ctrl+P", *key)) {
            toggle_call_mode();
            return true;
        }
        if (vim_modal_enabled_ && input_mode_ == UiInputMode::Insert && handle_vim_escape_sequence(*key)) {
            return true;
        }
        if (vim_modal_enabled_ && input_mode_ == UiInputMode::Normal) {
            if (ui_key_plain_char(*key, 'i') || ui_key_plain_char(*key, 'a')) {
                enter_insert_mode();
                return true;
            }
        }
        if (ui_keybinding_matches("Ctrl+M", *key)) {
            open_model_picker();
            return true;
        }
        if (ui_keybinding_matches("Ctrl+R", *key)) {
            open_thinking_picker();
            return true;
        }
        if (ui_keybinding_matches(key_open_theme_picker_, *key)) {
            if (message_composer_ != nullptr) {
                message_composer_->open_theme_picker(current_ui_theme_);
                focus_input();
                message_composer_->mark_layout_dirty();
                if (main_column_ != nullptr) {
                    main_column_->mark_layout_dirty();
                }
                app_.repaint_all();
            }
            return true;
        }
        if (is_viewing_subagent() && !viewed_agent_interactive_ && !question_prompt_active_) {
            return true;
        }
        return false;
    });
    sidebar_body->add_child(std::move(context_panel));
    refresh_context_sidebar();

    sidebar_body->add_child(std::make_unique<SidebarDivider>(theme_));

    auto repos = std::make_unique<SidebarSectionList>(theme_);
    repos->set_test_id(taiji::ui::test_id::kSidebarRepos);
    repos->set_hide_item_glyph(true);
    repos->set_max_visible_rows(8);
    repos->set_default_collapsed(false);
    repos->set_hide_when_empty(true);
    repos->set_on_item_toggle([this](int index) { toggle_sidebar_repo(index); });
    repos->set_on_item_cycle([this](int index, int delta) { cycle_sidebar_repo_preset(index, delta); });
    repos->set_on_item_activate([this](int index) { toggle_sidebar_repo_expand(index); });
    repos_section_ = repos.get();

    auto sources = std::make_unique<SidebarSectionList>(theme_);
    sources->set_test_id(taiji::ui::test_id::kSidebarSources);
    sources->set_hide_item_glyph(true);
    sources->set_max_visible_rows(8);
    sources->set_default_collapsed(false);
    sources->set_hide_when_empty(true);
    sources->set_on_item_toggle([this](int index) { toggle_sidebar_source(index); });
    sources->set_on_item_cycle([this](int index, int delta) { cycle_sidebar_source_mode(index, delta); });
    sources->set_on_item_activate([this](int index) { toggle_sidebar_source_expand(index); });
    sources_section_ = sources.get();

    auto artifacts = std::make_unique<SidebarSectionList>(theme_);
    artifacts->set_test_id(taiji::ui::test_id::kSidebarArtifacts);
    artifacts->set_hide_item_glyph(true);
    artifacts->set_max_visible_rows(8);
    artifacts->set_default_collapsed(false);
    artifacts->set_hide_when_empty(true);
    artifacts->set_on_item_toggle([this](int index) { toggle_sidebar_artifact_expand(index); });
    artifacts->set_on_item_activate([this](int index) { activate_sidebar_artifact(index); });
    artifacts->set_on_item_key([this](int index, const tuinator::KeyPress& key) {
        return handle_sidebar_artifact_key(index, key);
    });
    artifacts_section_ = artifacts.get();

    auto tools = std::make_unique<SidebarSectionList>(theme_);
    tools->set_test_id(taiji::ui::test_id::kSidebarTools);
    tools->set_hide_item_glyph(true);
    tools->set_max_visible_rows(8);
    tools->set_default_collapsed(true);
    tools->set_on_item_cycle([this](int index, int delta) { cycle_tool_permission(index, delta); });
    tools_section_ = tools.get();

    auto mcp_list = std::make_unique<McpServerList>(theme_);
    mcp_list->set_test_id(taiji::ui::test_id::kSidebarMcp);
    mcp_list->set_header_badge("◐", "warn");
    mcp_list->set_default_collapsed(true);
    mcp_list_ = mcp_list.get();

    auto lsp = std::make_unique<SidebarSectionList>(theme_);
    lsp->set_test_id(taiji::ui::test_id::kSidebarLsp);
    lsp->set_max_visible_rows(8);
    lsp->set_default_collapsed(true);
    lsp_section_ = lsp.get();

    auto skills = std::make_unique<SidebarSectionList>(theme_);
    skills->set_test_id(taiji::ui::test_id::kSidebarSkills);
    skills->set_header_badge("●", "ok");
    skills->set_hide_item_glyph(true);
    skills->set_max_visible_rows(8);
    skills->set_default_collapsed(true);
    skills_section_ = skills.get();

    auto decisions = std::make_unique<SidebarSectionList>(theme_);
    decisions->set_test_id(taiji::ui::test_id::kSidebarDecisions);
    decisions->set_header_badge("◐", "warn");
    decisions->set_max_visible_rows(8);
    decisions->set_default_collapsed(true);
    decisions_section_ = decisions.get();

    auto capabilities = std::make_unique<SidebarCapabilitiesSection>(theme_);
    capabilities->set_test_id(taiji::ui::test_id::kSidebarCapabilities);
    capabilities_section_ = capabilities.get();
    capabilities->add_subsection(std::move(repos));
    capabilities->add_subsection(std::move(sources));
    capabilities->add_subsection(std::move(artifacts));
    capabilities->add_subsection(std::move(tools));
    capabilities->add_subsection(std::move(mcp_list));
    capabilities->add_subsection(std::move(lsp));
    capabilities->add_subsection(std::move(skills));
    capabilities->add_subsection(std::move(decisions));

    auto agents = std::make_unique<SidebarSectionList>(theme_);
    agents->set_test_id(taiji::ui::test_id::kSidebarAgents);
    agents->set_selected_accent_bar(true);
    agents->set_on_item_selected([this](int index) { select_sidebar_agent(index); });
    agents->set_on_item_double_clicked([this](int index) { show_agent_transcript(index); });
    agents_section_ = agents.get();

    auto actor_row = std::make_unique<SidebarKvRow>(theme_, "AGENT STATE");
    actor_row->set_test_id(taiji::ui::test_id::kSidebarActorState);
    actor_row->set_scoped_title_pattern(ui_shell("sidebar.agent_state_scoped").empty()
                                            ? "STATE · {agent}"
                                            : ui_shell("sidebar.agent_state_scoped"));
    actor_state_row_ = actor_row.get();
    actor_state_row_->set_empty_value(ui_shell("sidebar.empty_none").empty() ? "none" : ui_shell("sidebar.empty_none"));
    actor_state_row_->set_collapse_when_empty(true);

    apply_sidebar_section_labels();
    refresh_repos_sidebar();
    refresh_tools_sidebar();
    refresh_skills_sidebar();
    refresh_decisions_sidebar();
    refresh_mcp_sidebar();

    auto todos_panel = std::make_unique<SessionTodoPanel>(theme_);
    todos_panel->set_test_id(taiji::ui::test_id::kSessionTodoPanel);
    todos_panel_ = todos_panel.get();
    refresh_todos_sidebar();

    auto section_column = std::make_unique<SidebarSectionColumn>(theme_);
    section_column->set_flex(1);
    section_column->add_section("capabilities", std::move(capabilities));
    section_column->add_section("agents", std::move(agents));
    section_column->add_section("actor-state", std::move(actor_row));
    section_column->add_section("todos", std::move(todos_panel));
    section_column->set_order_path(sidebar_section_order_path());
    sidebar_body->add_child(std::move(section_column));

    sidebar->add_child(std::move(sidebar_body));

    auto sidebar_footer = std::make_unique<SidebarFooter>(theme_);
    sidebar_footer_ = sidebar_footer.get();
    sidebar->add_child(std::move(sidebar_footer));

    refresh_session_sidebar();
    refresh_chat_header();
    sync_empty_state();

    auto chat_split = std::make_unique<RightAnchoredSplit>(std::move(main_column), std::move(sidebar), kSidebarCols);
    chat_split_ = chat_split.get();
    chat_split->set_flex(1);

    auto session_nav = std::make_unique<SessionSidebar>(
        theme_,
        [this](const std::string& project_root, const std::string& session_id) {
            switch_to_session(project_root, session_id);
        },
        [this](const std::string& project_root) { create_new_session(project_root); },
        [this](const std::string& project_root, const std::string& session_id, tuinator::Point position) {
            show_session_context_menu(position, project_root, session_id);
        },
        [this]() { open_settings_modal(); }, [this]() { prompt_add_workspace_folder(); },
        [this]() { prompt_create_project(); });
    auto encode_json_string_array = [](const std::vector<std::string>& items) {
        std::string out = "[";
        for (std::size_t i = 0; i < items.size(); ++i) {
            if (i > 0) {
                out += ",";
            }
            out += "\"";
            for (const char ch : items[i]) {
                if (ch == '\\' || ch == '"') {
                    out.push_back('\\');
                }
                out.push_back(ch);
            }
            out += "\"";
        }
        out += "]";
        return out;
    };
    session_nav->set_open_search_handler([this]() { open_search_modal(); });
    session_nav->set_add_repo_handler([this](const std::string& project_root) {
        prompt_add_project_repo(project_root);
    });
    session_nav->set_reorder_sections_handler([this, encode_json_string_array](const std::vector<std::string>& sections) {
        if (taiji_handle_ == 0) {
            return;
        }
        const std::string json = encode_json_string_array(sections);
        char* err = nullptr;
        taiji_sidebar_reorder_sections(taiji_handle_, const_cast<char*>(json.c_str()), &err);
        if (err != nullptr) {
            std::free(err);
        }
        refresh_session_nav();
    });
    session_nav->set_reorder_groups_handler(
        [this, encode_json_string_array](const std::string& kind, const std::vector<std::string>& roots) {
            if (taiji_handle_ == 0) {
                return;
            }
            const std::string json = encode_json_string_array(roots);
            char* err = nullptr;
            taiji_sidebar_reorder_groups(taiji_handle_, const_cast<char*>(kind.c_str()),
                                         const_cast<char*>(json.c_str()), &err);
            if (err != nullptr) {
                std::free(err);
            }
            refresh_session_nav();
        });
    session_nav->set_move_session_handler([this](const std::string& from_root, const std::string& to_root,
                                                 const std::string& session_id, int to_index) {
        if (taiji_handle_ == 0) {
            return;
        }
        char* err = nullptr;
        const int ok = taiji_sidebar_move_session(
            taiji_handle_, const_cast<char*>(from_root.c_str()), const_cast<char*>(to_root.c_str()),
            const_cast<char*>(session_id.c_str()), to_index, &err);
        if (err != nullptr) {
            if (ok == 0) {
                set_footer_status(format_ui_error_inline(std::string(err)));
            }
            std::free(err);
        }
        refresh_session_nav();
        refresh_chat_header();
        refresh_status_footer();
    });
    session_nav_ = session_nav.get();
    session_nav->refresh(taiji_handle_);

    auto outer_split = std::make_unique<LeftAnchoredSplit>(std::move(session_nav), std::move(chat_split), kNavSidebarCols);
    outer_split_ = outer_split.get();
    outer_split->set_flex(1);
    workspace_root->add_child(std::move(outer_split));

    shell->add_child(std::move(workspace_root));
    refresh_appearance_prefs();
    app_.set_root(std::move(shell));
    app_.set_pointer_hover_tracking(true);
    sync_workspace_layout();
    refresh_input_model_info();
    refresh_status_footer();
    refresh_queue_ui();
    focus_input();
    refresh_session_nav();
    app_.set_interval(kPollIntervalMs, [this]() { poll_updates(); });
    load_startup_state();
}

void ChatApp::load_startup_state() {
    char* init_error = nullptr;
    std::string work_dir = startup_project_root_;
    if (work_dir.empty()) {
        if (char* buf = getcwd(nullptr, 0); buf != nullptr) {
            work_dir = buf;
            std::free(buf);
        }
    }
    const int local_mode = startup_local_mode_ ? 1 : 0;
    const uint64_t handle =
        taiji_init(work_dir.empty() ? nullptr : const_cast<char*>(work_dir.c_str()), local_mode, &init_error);
    std::string err;
    if (init_error != nullptr) {
        err = init_error;
        std::free(init_error);
    }
    init_finished_.store(true);
    init_joined_ = true;
    apply_bootstrap_handle(handle, err);
}

void ChatApp::apply_bootstrap_handle(uint64_t handle, const std::string& error) {
    if (handle == 0) {
        const char* msg = !error.empty() ? error.c_str() : taiji_init_error();
        session_label_ = ui_shell("status.init_failed_prefix") + (msg != nullptr ? msg : "unknown");
        footer_text_ = session_label_;
        refresh_status_footer();
        refresh_chat_header();
        app_.repaint_all();
        return;
    }

    taiji_handle_ = handle;
    taiji_set_event_callback(taiji_handle_, &ChatApp::on_event, this);
    sync_activity_handles();
    if (settings_modal_ != nullptr) {
        settings_modal_->set_handle(taiji_handle_);
    }
    footer_text_ = ui_shell("status.starting_agent").empty() ? "Starting agent…" : ui_shell("status.starting_agent");
    // Theme and the other saved look prefs land before the project list and the
    // resumed transcript, so the first frame is already the user's screen.
    refresh_appearance_prefs();
    refresh_session_nav();
    refresh_chat_header();
    reload_turns_from_backend();
    refresh_input_model_info();
    refresh_context_sidebar();
    refresh_session_sidebar();
    refresh_repos_sidebar();
    refresh_tools_sidebar();
    refresh_mcp_sidebar();
    refresh_skills_sidebar();
    refresh_decisions_sidebar();
    refresh_todos_sidebar();
    refresh_actor_state_from_backend();
    refresh_status_footer();
    refresh_speech_input_prefs();
    if (startup_new_session_) {
        const std::string root = normalize_project_root(startup_project_root_);
        startup_new_session_ = false;
        startup_project_root_.clear();
        create_new_session(root);
    } else {
        restore_pending_permission_from_backend();
        focus_input();
    }
    app_.repaint_all();
}

void ChatApp::apply_runtime_ready() {
    if (taiji_handle_ == 0 || runtime_ready_applied_) {
        return;
    }
    char* rt_err = taiji_runtime_error(taiji_handle_);
    if (rt_err != nullptr && rt_err[0] != '\0') {
        footer_text_ = ui_shell("status.agent_failed_prefix") + rt_err;
        std::free(rt_err);
        refresh_status_footer();
        app_.repaint_all();
        runtime_ready_applied_ = true;
        return;
    }
    if (rt_err != nullptr) {
        std::free(rt_err);
    }

    runtime_ready_applied_ = true;
    runtime_ready_at_ = std::chrono::steady_clock::now();
    footer_text_ = ui_footer_shortcuts_for_state(vim_modal_enabled_, input_mode_);
    focus_input();
    refresh_context_sidebar();
    refresh_repos_sidebar();
    refresh_tools_sidebar();
    refresh_mcp_sidebar();
    refresh_skills_sidebar();
    refresh_decisions_sidebar();
    refresh_todos_sidebar();
    refresh_speech_input_prefs();
    refresh_status_footer();
    if (!pending_permission_resume_prompt_.empty()) {
        const std::string resume = std::move(pending_permission_resume_prompt_);
        pending_permission_resume_prompt_.clear();
        submit_message(resume);
    }
    app_.repaint_all();
}

void ChatApp::poll_runtime_ready() {
    if (taiji_handle_ == 0 || runtime_ready_applied_) {
        return;
    }
    if (taiji_runtime_ready(taiji_handle_) != 0) {
        apply_runtime_ready();
        return;
    }
    char* rt_err = taiji_runtime_error(taiji_handle_);
    const bool failed = rt_err != nullptr && rt_err[0] != '\0';
    if (rt_err != nullptr) {
        std::free(rt_err);
    }
    if (failed) {
        apply_runtime_ready();
    }
}

void ChatApp::poll_mcp_after_ready() {
    if (!runtime_ready_applied_ || taiji_handle_ == 0) {
        return;
    }
    const auto elapsed = std::chrono::steady_clock::now() - runtime_ready_at_;
    if (elapsed > std::chrono::seconds(8)) {
        return;
    }
    refresh_mcp_sidebar();
}

void ChatApp::poll_background_init() {
    if (init_joined_ || !init_finished_.load()) {
        return;
    }
    if (!init_thread_.joinable()) {
        return;
    }
    init_thread_.join();
    init_joined_ = true;

    uint64_t handle = 0;
    std::string error;
    {
        std::lock_guard<std::mutex> lock(init_mu_);
        handle = init_handle_;
        error = init_error_;
    }
    apply_bootstrap_handle(handle, error);
}

void ChatApp::sync_workspace_layout() {
    if (main_column_ == nullptr) {
        return;
    }

    const tuinator::Size term = app_.terminal_size();
    if (term.width <= 0) {
        return;
    }

    const int cur_main_w = main_column_ != nullptr ? main_column_->bounds().width : 0;
    const bool size_changed =
        term.width != last_terminal_width_ || term.height != last_terminal_height_ ||
        (cur_main_w > 0 && cur_main_w != last_main_width_);
    if (!size_changed) {
        return;
    }

    last_terminal_width_ = term.width;
    last_terminal_height_ = term.height;
    if (cur_main_w > 0) {
        last_main_width_ = cur_main_w;
    }

    if (session_nav_ != nullptr) {
        session_nav_->set_width_hint(kNavSidebarCols);
    }
    request_chat_layout_refresh();
}

void ChatApp::flush_chat_layout(bool scroll_to_bottom) {
    if (chat_scroll_ == nullptr) {
        return;
    }
    update_chat_wrap_widths();
    chat_scroll_->refresh_content();
    chat_layout_dirty_ = false;
    if (scroll_to_bottom && follow_chat_bottom_ && !chat_scroll_->pointer_active()) {
        scroll_chat_to_bottom(true);
    }
}

void ChatApp::poll_updates() {
    const bool settings_open = settings_modal_ != nullptr && settings_modal_->is_open();
    if (settings_open) {
        if (const std::optional<tuinator::Point> pointer = app_.pointer_position()) {
            settings_modal_->sync_pointer_from_screen(*pointer);
        }
        settings_modal_->poll_live_updates();
    }

    poll_background_init();
    if (!model_card_poll_seen_) {
        // The first poll can run before the first paint. Leave the model card
        // for the poll after that so Ollama cannot hold the opening frame.
        model_card_poll_seen_ = true;
    } else {
        fetch_model_card_if_pending();
    }
    poll_runtime_ready();
    poll_mcp_after_ready();
    sync_workspace_layout();
    sync_scroll_follow();

    if (chat_layout_dirty_ && chat_scroll_ != nullptr) {
        update_chat_wrap_widths();
    }

    const bool had_pending_updates = apply_pending_updates();
    const bool had_typing_release = tick_natural_stream_pacing(kPollIntervalMs);
    const bool had_attach_picks = poll_async_attach_picks();
    const bool had_async_images = (message_composer_ != nullptr) && message_composer_->poll_async_image_loads();

    if (worker_busy_ && has_active_turn_) {
        refresh_turn_view(active_turn_index_);
    }

    if (chat_layout_dirty_ || worker_busy_) {
        flush_chat_layout(worker_busy_);
    }

    tick_ui_animations();

    // Widget mark_dirty() alone does not always reach the terminal backend while
    // idle. Force frames for chat updates and for continuous UI animations (logo shimmer, etc.).
    if (had_pending_updates || had_typing_release || had_attach_picks || had_async_images || worker_busy_ ||
        chat_layout_dirty_ || ui_needs_animation_frame() || settings_open) {
        app_.invalidate();
    }

    bool has_waiting = false;
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        has_waiting = !job_queue_.empty();
    }

    const auto now = std::chrono::steady_clock::now();
    if (has_waiting || worker_busy_) {
        if (last_queue_ui_refresh_ == std::chrono::steady_clock::time_point{} ||
            std::chrono::duration_cast<std::chrono::milliseconds>(now - last_queue_ui_refresh_).count() >=
                kQueueUiRefreshMs) {
            refresh_queue_ui();
            last_queue_ui_refresh_ = now;
        }
    } else if (!has_waiting) {
        refresh_queue_ui(true);
    }
}

void ChatApp::focus_input() {
    if (question_prompt_active_ && question_composer_ != nullptr) {
        app_.focus_widget(question_composer_);
        question_composer_->mark_dirty();
        return;
    }
    if (vim_modal_enabled_) {
        input_mode_ = UiInputMode::Insert;
        focus_pane_ = UiFocusPane::Prompt;
        sync_navigation_chrome();
    }
    if (input_ != nullptr) {
        app_.focus_widget(input_);
        input_->mark_dirty();
        return;
    }
    app_.refresh_focus();
}

void ChatApp::show_question_prompt(const QuestionPromptUpdate& prompt) {
    if (question_composer_ == nullptr || composer_switch_ == nullptr) {
        return;
    }
    int wrap_width = 60;
    if (main_column_ != nullptr && main_column_->bounds().width > 0) {
        wrap_width = std::max(16, main_column_->bounds().width - 2);
    }
    question_composer_->set_wrap_width(wrap_width);
    composer_switch_->show_question();
    question_composer_->begin(prompt.request_id, prompt.questions);
    question_prompt_active_ = true;
    question_request_id_ = prompt.request_id;
    set_footer_status(ui_shell("status.answer_question"));
    request_chat_layout_refresh();
    focus_input();
    app_.repaint_all();
}

void ChatApp::hide_question_prompt() {
    if (question_composer_ != nullptr) {
        question_composer_->clear();
    }
    if (composer_switch_ != nullptr) {
        composer_switch_->show_input();
    }
    question_prompt_active_ = false;
    question_is_restored_ = false;
    question_restored_is_question_ = false;
    question_restored_action_.clear();
    question_request_id_.clear();
    set_footer_status(ui_shell("status.composer_submit"));
    request_chat_layout_refresh();
    focus_input();
    app_.repaint_all();
}

bool ChatApp::has_pending_question_for_agent(const std::string& id) const {
    if (id.empty()) {
        return false;
    }
    if (pending_agent_questions_.count(id) > 0) {
        return true;
    }
    return !active_primary_agent_id_.empty() && id == active_primary_agent_id_ &&
           pending_agent_questions_.count("") > 0;
}

void ChatApp::apply_restored_permission_prompt(QuestionPromptUpdate prompt) {
    pending_agent_questions_[""] = prompt;
    question_is_restored_ = true;
    question_restored_is_question_ = false;
    question_restored_action_ = prompt.questions.empty() ? std::string{} : prompt.questions[0].action;
    show_question_prompt(prompt);
    if (!active_primary_agent_id_.empty()) {
        update_agent_live_status(active_primary_agent_id_, "waiting", "ASKING");
    }
    publish_agent_state("");
}

void ChatApp::apply_restored_permission_for_test(const std::string& request_id, const std::string& action,
                                                 const std::string& resource, const std::string& target,
                                                 const std::string& created_at) {
    QuestionComposer::QuestionInfo q;
    q.header = "Permission";
    q.action = action;
    q.resource = resource;
    q.target = target;
    q.created_at = created_at;
    q.custom = false;
    q.options = {
        {"Allow", ""},
        {"Allow always", ""},
        {"Deny", ""},
        {"Deny always", ""},
    };
    QuestionPromptUpdate prompt;
    prompt.request_id = request_id;
    prompt.questions.push_back(std::move(q));
    apply_restored_permission_prompt(std::move(prompt));
}

bool ChatApp::is_session_compacting(const std::string& session_id) const {
    return compacting_sessions_.find(session_id) != compacting_sessions_.end();
}

bool ChatApp::is_current_session_compacting() const {
    return is_session_compacting(current_session_id());
}

std::string ChatApp::format_compact_skipped_notice(const std::string& reason) const {
    if (reason.empty()) {
        return "Nothing new to compact";
    }
    std::string out = reason;
    if (out[0] >= 'a' && out[0] <= 'z') {
        out[0] = static_cast<char>(out[0] - ('a' - 'A'));
    }
    return out;
}

void ChatApp::sync_compact_live_divider() {
    if (compact_live_divider_ == nullptr) {
        return;
    }
    const std::string sid = current_session_id();
    const auto it = compacting_sessions_.find(sid);
    if (it == compacting_sessions_.end()) {
        const bool was_visible = compact_live_divider_->is_visible();
        compact_live_divider_->clear_compact_meta();
        compact_live_divider_->set_visible(false);
        if (chat_scroll_content_ != nullptr) {
            chat_scroll_content_->set_gap(0);
        }
        if (was_visible) {
            sync_empty_state();
            request_chat_layout_refresh();
        }
        return;
    }
    const int64_t elapsed_ms = std::chrono::duration_cast<std::chrono::milliseconds>(
                                   std::chrono::steady_clock::now() - it->second.started_at)
                                   .count();
    const std::string base =
        ui_shell("status.compacting").empty() ? "Compacting conversation..." : ui_shell("status.compacting");
    const bool was_visible = compact_live_divider_->is_visible();
    compact_live_divider_->set_compact_summary(true);
    compact_live_divider_->set_compact_meta(ChatMessage::CompactMeta{
        .active = true,
        .running = true,
        .phase_ms = it->second.anim_ms,
        .elapsed_ms = std::max<int64_t>(0, elapsed_ms),
        .running_label = base,
    });
    compact_live_divider_->set_visible(true);
    bool gap_changed = false;
    if (chat_scroll_content_ != nullptr) {
        const int live_gap = std::max(1, ui_message_spacing_lines());
        if (chat_scroll_content_->gap() != live_gap) {
            chat_scroll_content_->set_gap(live_gap);
            gap_changed = true;
        }
    }
    if (!was_visible || gap_changed) {
        sync_empty_state();
        request_chat_layout_refresh();
    }
}

void ChatApp::start_compact_placeholder_for_test(int64_t backdate_ms) {
    const std::string sid = current_session_id();
    compacting_sessions_[sid] = CompactSessionState{
        .started_at = std::chrono::steady_clock::now() - std::chrono::milliseconds(backdate_ms),
        .anim_ms = 0,
    };
    if (session_nav_ != nullptr && !sid.empty()) {
        session_nav_->set_session_generating(sid, true);
    }
    sync_compact_live_divider();
    sync_empty_state();
    flush_chat_layout(true);
    scroll_chat_to_bottom(true);
}

void ChatApp::advance_compact_clock_for_test(int64_t delta_ms) {
    const std::string sid = current_session_id();
    if (auto it = compacting_sessions_.find(sid); it != compacting_sessions_.end()) {
        it->second.started_at -= std::chrono::milliseconds(delta_ms);
    }
}

void ChatApp::set_worker_busy_for_test(bool busy) {
    worker_busy_ = busy;
}

void ChatApp::set_runtime_ready_for_test(bool ready) {
    runtime_ready_applied_ = ready;
}

void ChatApp::submit_message_for_test(const std::string& text) {
    submit_message(text);
}

std::vector<std::string> ChatApp::queued_items_for_test() const {
    std::vector<std::string> out;
    std::lock_guard<std::mutex> lock(const_cast<std::mutex&>(state_mu_));
    for (const std::size_t idx : job_queue_) {
        if (idx < turns_.size()) {
            out.push_back(turns_[idx].user);
        }
    }
    return out;
}

std::size_t ChatApp::turn_count_for_test() const {
    std::lock_guard<std::mutex> lock(const_cast<std::mutex&>(state_mu_));
    return turns_.size();
}

bool ChatApp::is_compact_live_divider_visible_for_test() const {
    return compact_live_divider_ != nullptr && compact_live_divider_->is_visible();
}

int ChatApp::chat_log_bottom_y_for_test() const {
    if (chat_log_ == nullptr) {
        return -1;
    }
    return chat_log_->bounds().y + chat_log_->bounds().height;
}

int ChatApp::compact_live_divider_y_for_test() const {
    if (compact_live_divider_ == nullptr) {
        return -1;
    }
    return compact_live_divider_->bounds().y;
}

int ChatApp::chat_scroll_content_gap_for_test() const {
    return chat_scroll_content_ != nullptr ? chat_scroll_content_->gap() : -1;
}

void ChatApp::set_sidebar_session_for_test(const std::string& session_id, const std::string& name, bool generating) {
    test_session_id_ = session_id;
    if (session_nav_ != nullptr) {
        const std::string list_json =
            R"({"current_project":"__user_chats__","current_session":")" + session_id +
            R"(","chats":[{"id":")" + session_id + R"(","name":")" + name +
            R"(","created_at":"2026-12-25T20:00:00Z"}],"folders":[],"projects":[]})";
        session_nav_->apply_list_json(list_json);
        session_nav_->set_session_generating(session_id, generating);
    }
}

void ChatApp::restore_pending_permission_from_backend() {
    if (taiji_handle_ == 0 || question_prompt_active_) {
        return;
    }
    char* raw = taiji_session_pending_permission(taiji_handle_);
    if (raw == nullptr) {
        return;
    }
    const std::string json(raw);
    std::free(raw);
    if (json.empty() || json.front() != '{') {
        return;
    }
    const std::string req_id = chat_json::extract_top_level_string(json, "request_id");
    if (req_id.empty()) {
        return;
    }
    const std::string kind = chat_json::extract_top_level_string(json, "kind");
    if (kind == "question") {
        const std::string wrapped = std::string(R"({"type":"user_prompt","data":)") + json + "}";
        std::string parsed_id;
        std::vector<QuestionComposer::QuestionInfo> parsed_questions;
        if (!parse_user_prompt_event(wrapped, parsed_id, parsed_questions) || parsed_questions.empty()) {
            return;
        }
        const std::string created_at = chat_json::extract_top_level_string(json, "created_at");
        for (auto& pq : parsed_questions) {
            if (pq.created_at.empty()) {
                pq.created_at = created_at;
            }
        }
        QuestionPromptUpdate prompt;
        prompt.request_id = parsed_id;
        prompt.questions = std::move(parsed_questions);
        apply_restored_permission_prompt(std::move(prompt));
        question_restored_is_question_ = true;
        if (session_nav_ != nullptr) {
            session_nav_->set_session_waiting_permission(current_session_id(), true);
        }
        return;
    }
    QuestionComposer::QuestionInfo q;
    q.header = "Permission";
    q.action = chat_json::extract_top_level_string(json, "action");
    if (q.action.empty()) {
        q.action = chat_json::extract_top_level_string(json, "tool_name");
    }
    q.resource = chat_json::extract_top_level_string(json, "resource");
    q.target = chat_json::extract_top_level_string(json, "target");
    q.question = chat_json::extract_top_level_string(json, "question");
    q.created_at = chat_json::extract_top_level_string(json, "created_at");
    q.custom = false;
    q.options = {
        {"Allow", ""},
        {"Allow always", ""},
        {"Deny", ""},
        {"Deny always", ""},
    };
    QuestionPromptUpdate prompt;
    prompt.request_id = req_id;
    prompt.questions.push_back(std::move(q));
    apply_restored_permission_prompt(std::move(prompt));
}

void ChatApp::submit_question_answers(const std::string& request_id,
                                      std::vector<std::vector<std::string>> answers) {
    const bool was_restored = question_is_restored_;
    const std::string restored_action = question_restored_action_;
    std::string owner_id;
    bool found_owner = false;
    for (auto it = pending_agent_questions_.begin(); it != pending_agent_questions_.end(); ++it) {
        if (it->second.request_id == request_id) {
            owner_id = it->first;
            found_owner = true;
            pending_agent_questions_.erase(it);
            break;
        }
    }
    if (was_restored) {
        pending_agent_questions_.erase("");
    }
    const std::string status_owner =
        (was_restored || (found_owner && owner_id.empty())) ? active_primary_agent_id_ : owner_id;
    if (!status_owner.empty()) {
        if (was_restored) {
            update_agent_live_status(status_owner, "idle", "IDLE");
        } else {
            const auto cit = agent_active_children_.find(status_owner);
            if (cit != agent_active_children_.end() && !cit->second.empty()) {
                update_agent_live_status(status_owner, "waiting", "WAITING");
            } else {
                update_agent_live_status(status_owner, "running", "THINKING");
            }
        }
        publish_agent_state("");
    }
    if (taiji_handle_ == 0 || request_id.empty()) {
        hide_question_prompt();
        refresh_viewed_agent_chrome();
        return;
    }
    if (was_restored) {
        const bool restored_is_question = question_restored_is_question_;
        const std::string answer = restored_is_question
                                       ? encode_question_answers_json(answers)
                                       : ((!answers.empty() && !answers[0].empty()) ? answers[0][0] : "Deny");
        char* resumed_goal_raw = nullptr;
        const int res = taiji_session_resolve_pending_permission_with_goal(
            taiji_handle_, const_cast<char*>(request_id.c_str()), const_cast<char*>(answer.c_str()),
            &resumed_goal_raw);
        std::string resumed_goal;
        if (resumed_goal_raw != nullptr) {
            resumed_goal = resumed_goal_raw;
            std::free(resumed_goal_raw);
        }
        if (session_nav_ != nullptr) {
            session_nav_->set_session_waiting_permission(current_session_id(), false);
        }
        hide_question_prompt();
        reload_turns_from_backend();
        refresh_session_sidebar();
        refresh_viewed_agent_chrome();
        if (res == 1) {
            const std::string fallback_note =
                restored_is_question
                    ? "User answered the previous question — please proceed."
                    : (restored_action.empty()
                           ? "Permission approved — please proceed."
                           : ("Permission approved for " + restored_action + " — please proceed."));
            const std::string note = !resumed_goal.empty() ? resumed_goal : fallback_note;
            if (runtime_ready_applied_ && taiji_runtime_ready(taiji_handle_) != 0) {
                submit_message(note);
            } else {
                pending_permission_resume_prompt_ = note;
                set_footer_status(restored_is_question ? "Answer recorded — resuming…"
                                                       : "Permission approved — resuming…");
            }
        }
        return;
    }
    const std::string payload = encode_question_answers_json(answers);
    char* request_id_buf = const_cast<char*>(request_id.c_str());
    char* answers_buf = const_cast<char*>(payload.c_str());
    if (taiji_question_reply(taiji_handle_, request_id_buf, answers_buf) == 0) {
        set_footer_status(ui_shell("status.could_not_send_answer"));
    }
    if (session_nav_ != nullptr && owner_id.empty()) {
        session_nav_->set_session_waiting_permission(current_session_id(), false);
    }
    hide_question_prompt();
    refresh_session_sidebar();
    refresh_viewed_agent_chrome();
}

void ChatApp::reject_question_prompt(const std::string& request_id) {
    const bool was_restored = question_is_restored_;
    std::string owner_id;
    bool found_owner = false;
    for (auto it = pending_agent_questions_.begin(); it != pending_agent_questions_.end(); ++it) {
        if (it->second.request_id == request_id) {
            owner_id = it->first;
            found_owner = true;
            pending_agent_questions_.erase(it);
            break;
        }
    }
    if (was_restored) {
        pending_agent_questions_.erase("");
    }
    const std::string status_owner =
        (was_restored || (found_owner && owner_id.empty())) ? active_primary_agent_id_ : owner_id;
    if (taiji_handle_ != 0 && !request_id.empty()) {
        if (was_restored) {
            taiji_session_resolve_pending_permission(
                taiji_handle_, const_cast<char*>(request_id.c_str()), const_cast<char*>("deny"));
        } else {
            char* request_id_buf = const_cast<char*>(request_id.c_str());
            taiji_question_reject(taiji_handle_, request_id_buf);
        }
    }
    if (session_nav_ != nullptr) {
        session_nav_->set_session_waiting_permission(current_session_id(), false);
    }
    if (!status_owner.empty()) {
        if (was_restored || (owner_id.empty() && !worker_busy_)) {
            update_agent_live_status(status_owner, "idle", "IDLE");
        } else {
            const auto cit = agent_active_children_.find(status_owner);
            if (cit != agent_active_children_.end() && !cit->second.empty()) {
                update_agent_live_status(status_owner, "waiting", "WAITING");
            } else {
                update_agent_live_status(status_owner, "running", "THINKING");
            }
        }
        publish_agent_state("");
    }
    hide_question_prompt();
    if (was_restored) {
        reload_turns_from_backend();
    }
    refresh_session_sidebar();
}

void ChatApp::request_chat_layout_refresh() {
    chat_layout_dirty_ = true;
}

void ChatApp::sync_prompt_and_chat_layout() {
    request_chat_layout_refresh();
    if (tuinator::Widget* root = app_.root()) {
        root->mark_layout_dirty();
    }
    if (main_column_ != nullptr) {
        main_column_->mark_layout_dirty();
    }
    app_.repaint_all();
    flush_chat_layout(false);
    if (message_composer_ != nullptr) {
        message_composer_->mark_layout_dirty();
        message_composer_->sync_field_styles(input_style_, input_focused_style_);
    }
    if (main_column_ != nullptr) {
        main_column_->mark_layout_dirty();
    }
    app_.repaint_all();
}

void ChatApp::apply_ui_theme(const std::string& theme_id) {
    const std::string id = theme_id.empty() ? "dark" : theme_id;
    current_ui_theme_ = id;
    theme_ = ui_apply_stylesheet(app_, id);
    thinking_style_ = ui_thinking_style();
    input_style_ = ui_composer_input_style();
    input_focused_style_ = input_style_;
    if (message_composer_ != nullptr) {
        message_composer_->sync_field_styles(input_style_, input_focused_style_);
    } else if (input_ != nullptr) {
        input_->sync_field_styles(input_style_, input_focused_style_);
        input_->sync_frame_border_style();
    }

    const tuinator::MarkdownStyleSet markdown_styles = ui_chat_markdown_styles(theme_);
    tuinator::Style user_bubble;
    user_bubble.foreground_rgb = ui_user_bubble();
    for (TurnView& view : turn_views_) {
        if (view.assistant != nullptr) {
            view.assistant->set_markdown_styles(markdown_styles);
        }
        if (view.assistant_lead != nullptr) {
            view.assistant_lead->set_markdown_styles(markdown_styles);
        }
        if (view.user != nullptr) {
            view.user->set_style(user_bubble);
        }
    }

    if (chat_scroll_ != nullptr) {
        tuinator::ScrollViewOptions scroll_options = chat_scroll_->options();
        scroll_options.scrollbars = ui_chat_scrollbar_options();
        scroll_options.background = ui_main_panel_style();
        chat_scroll_->set_options(std::move(scroll_options));
    }

    app_.invalidate();
}

void ChatApp::apply_message_time_prefs(bool enabled, const std::string& clock_pref) {
    message_timestamps_enabled_ = enabled;
    message_time_clock_ = message_time_clock_from_pref(clock_pref);
}

void ChatApp::apply_sticky_user_message_pref(bool enabled) {
    sticky_user_message_enabled_ = enabled;
    if (middle_pane_ != nullptr) {
        middle_pane_->set_sticky_user_message_enabled(enabled);
    }
}

int ChatApp::user_message_content_y(const ChatMessage& user) const {
    if (chat_log_ == nullptr) {
        return user.bounds().y;
    }
    return user.bounds().y - chat_log_->bounds().y;
}

int ChatApp::widget_content_y(const tuinator::Widget& widget) const {
    if (chat_log_ == nullptr) {
        return widget.bounds().y;
    }
    return widget.bounds().y - chat_log_->bounds().y;
}

const ChatMessage* ChatApp::sticky_user_message_candidate() const {
    if (!sticky_user_message_enabled_ || chat_scroll_ == nullptr || middle_pane_ == nullptr) {
        return nullptr;
    }
    if (!middle_pane_->shows_chat_log()) {
        return nullptr;
    }

    const int scroll_y = chat_scroll_->scroll_y();
    const ChatMessage* sticky = nullptr;
    int sticky_user_top = -1;

    for (const TurnView& view : turn_views_) {
        if (view.user == nullptr || view.user->is_compact_summary()) {
            continue;
        }
        const int user_top = user_message_content_y(*view.user);
        if (user_top > scroll_y) {
            continue;
        }
        if (user_top > sticky_user_top) {
            sticky_user_top = user_top;
            sticky = view.user;
        }
    }

    if (sticky == nullptr || sticky_user_top >= scroll_y) {
        return nullptr;
    }
    return sticky;
}

const ChatMessage* ChatApp::resolve_sticky_user_message() const {
    const ChatMessage* sticky = sticky_user_message_candidate();
    if (sticky == nullptr || chat_scroll_ == nullptr || middle_pane_ == nullptr) {
        return nullptr;
    }

    const int scroll_y = chat_scroll_->scroll_y();
    const int viewport_h = std::max(0, chat_scroll_->bounds().height);
    const int sticky_user_top = user_message_content_y(*sticky);
    const int user_bottom = sticky_user_top + sticky->bounds().height;
    if (viewport_h > 0 && user_bottom > scroll_y && sticky_user_top < scroll_y + viewport_h) {
        return nullptr;
    }

    // Must not call middle_pane_->sticky_overlay_height() here — that invokes this resolver again.
    constexpr int kStickyUserBodyLines = 3;
    const int overlay_h = sticky->sticky_preview_height(kStickyUserBodyLines);
    if (overlay_h > 0) {
        const int band_bottom = scroll_y + overlay_h;
        for (const TurnView& view : turn_views_) {
            if (view.user != sticky) {
                continue;
            }
            if (view.assistant != nullptr) {
                const int asst_top = widget_content_y(*view.assistant);
                const int asst_bottom = asst_top + view.assistant->bounds().height;
                if (asst_top < band_bottom && asst_bottom > scroll_y) {
                    return nullptr;
                }
            }
            if (view.assistant_lead != nullptr) {
                const int lead_top = widget_content_y(*view.assistant_lead);
                const int lead_bottom = lead_top + view.assistant_lead->bounds().height;
                if (lead_top < band_bottom && lead_bottom > scroll_y) {
                    return nullptr;
                }
            }
            break;
        }
    }
    return sticky;
}

std::string ChatApp::user_time_label_for_turn(const ChatTurn& turn) const {
    if (!message_timestamps_enabled_) {
        return "";
    }
    if (!turn.user_sent_at.empty()) {
        return format_message_time_label(turn.user_sent_at, message_time_clock_);
    }
    return turn.user_time_label;
}

std::string ChatApp::assistant_author_label() const {
    if (!template_display_name_.empty()) {
        std::string label;
        if (!template_avatar_.empty()) {
            label += template_avatar_;
            label += ' ';
        }
        label += template_display_name_;
        return label;
    }
    std::string label = std::string(kNfModel) + " Taiji";
    if (!chat_model_label_.empty()) {
        label += " (";
        label += chat_model_label_;
        label += ")";
    }
    return label;
}

std::string ChatApp::assistant_author_label_for_turn(const ChatTurn& turn) const {
    const std::string recorded =
        !turn.metrics.model.empty() ? format_model_display_label(turn.metrics.model) : "";
    const std::string default_agent =
        !template_display_name_.empty() ? template_display_name_ : "Taiji";
    return turn_author_label_for_model(turn.assistant_author_label, recorded, default_agent,
                                       assistant_author_label());
}

void ChatApp::note_chat_model_label(const std::string& next) {
    if (next == chat_model_label_) {
        return;
    }
    chat_model_label_ = next;
}

void ChatApp::apply_assistant_author_labels(TurnView& view, const ChatTurn& /*turn*/) const {
    // Agent & model now live in the colored TurnMetricsNote prefix below the reply.
    // Only [[[PERSONA]]] headers render above assistant segments.
    if (view.assistant != nullptr) {
        view.assistant->set_author_label("");
    }
    if (view.assistant_lead != nullptr) {
        view.assistant_lead->set_author_label("");
    }
}

void ChatApp::refresh_user_time_labels_on_screen() {
    std::size_t count = 0;
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        count = turns_.size();
    }
    for (std::size_t idx = 0; idx < count && idx < turn_views_.size(); ++idx) {
        ChatTurn turn;
        {
            std::lock_guard<std::mutex> lock(state_mu_);
            turn = turns_[idx];
        }
        if (turn_views_[idx].user != nullptr && turn.status != TurnStatus::Queued) {
            turn_views_[idx].user->set_time_label(user_time_label_for_turn(turn));
        }
    }
}

void ChatApp::refresh_shell_strings() {
    const auto tr = [](const char* key, const char* fallback) {
        const std::string text = ui_shell(key);
        return text.empty() ? std::string(fallback) : text;
    };
    apply_sidebar_section_labels();
    if (session_nav_ != nullptr) {
        session_nav_->mark_dirty();
    }
    if (context_panel_ != nullptr) {
        context_panel_->mark_dirty();
    }
    if (mcp_list_ != nullptr) {
        mcp_list_->mark_dirty();
    }
    if (empty_state_ != nullptr) {
        empty_state_->mark_dirty();
    }
    const std::string thinking = tr("chat.thinking", "Thinking");
    for (TurnView& view : turn_views_) {
        if (view.thinking != nullptr) {
            view.thinking->set_label(thinking);
        }
    }
    for (std::size_t i = 0; i < turn_views_.size(); ++i) {
        if (turn_views_[i].activity != nullptr) {
            turn_views_[i].activity->mark_dirty();
        }
        refresh_turn_view(i);
    }
}

void ChatApp::apply_chat_spacing_prefs() {
    const int message_gap = ui_message_spacing_lines();
    const int activity_gap = ui_activity_spacing_lines();
    if (chat_log_ != nullptr) {
        chat_log_->set_gap(message_gap);
        chat_log_->mark_layout_dirty();
    }
    if (chat_scroll_content_ != nullptr) {
        const bool live_visible = compact_live_divider_ != nullptr && compact_live_divider_->is_visible();
        chat_scroll_content_->set_gap(live_visible ? std::max(1, message_gap) : 0);
        chat_scroll_content_->mark_layout_dirty();
    }
    for (TurnView& view : turn_views_) {
        if (view.block != nullptr) {
            view.block->set_gap(message_gap);
            view.block->mark_layout_dirty();
        }
        if (view.activity != nullptr) {
            view.activity->set_layout_row_gap(activity_gap);
        }
    }
    request_chat_layout_refresh();
}

void ChatApp::refresh_appearance_prefs() {
    if (taiji_handle_ == 0) {
        return;
    }
    char scope_buf[] = "chat";
    char* raw = taiji_settings_get_local(taiji_handle_, scope_buf);
    if (raw == nullptr) {
        return;
    }
    const std::string json = raw;
    std::free(raw);
    std::string ui_locale = ui_normalize_locale_id(json_extract_string(json, "ui_locale"));
    ui_set_locale(ui_locale);
    std::string tool_labels = json_extract_string(json, "tool_labels_locale");
    if (tool_labels.empty()) {
        tool_labels = ui_locale;
    }
    sync_go_display_locales(taiji_handle_, ui_locale, tool_labels);
    refresh_shell_strings();
    if (message_composer_ != nullptr) {
        message_composer_->refresh_locale_strings();
    }
    if (sidebar_footer_ != nullptr) {
        sidebar_footer_->mark_dirty();
    }
    const std::string theme = json_extract_string(json, "ui_theme");
    if (!theme.empty()) {
        apply_ui_theme(theme);
    } else {
        current_ui_theme_ = "dark";
    }
    std::string corners = json_extract_string(json, "ui_corners");
    if (corners.empty()) {
        corners = "square";
    }
    ui_apply_corners_pref(corners);
    if (context_panel_ != nullptr) {
        std::string bar_style = json_extract_string(json, "context_bar_style");
        if (bar_style.empty()) {
            bar_style = "subcell";
        }
        context_panel_->set_bar_style(bar_style);
    }
    ui_apply_chat_message_prefs(json_extract_string(json, "user_message_style"),
                                json_extract_string(json, "user_message_align"),
                                static_cast<int>(json_extract_int(json, "user_message_max_width_pct", 80)),
                                json_extract_string(json, "assistant_message_style"),
                                json_extract_string(json, "assistant_message_align"),
                                static_cast<int>(json_extract_int(json, "assistant_message_max_width_pct", 80)));
    const std::string presentation = json_extract_string(json, "presentation");
    if (!presentation.empty()) {
        ui_apply_presentation_mode(presentation);
    }
    refresh_template_chrome_from_settings(json);
    if (input_ != nullptr) {
        input_->sync_frame_border_style();
    }
    chat_max_width_cols_ = chat_width_cols_from_pref(json_extract_string(json, "chat_width"));
    update_chat_wrap_widths();
    bool timestamps = json_extract_bool(json, "message_timestamps");
    if (json.find("\"message_timestamps\":") == std::string::npos) {
        timestamps = true;
    }
    apply_message_time_prefs(timestamps, json_extract_string(json, "message_time_clock"));
    bool sticky_user = json_extract_bool(json, "sticky_user_message");
    if (json.find("\"sticky_user_message\":") == std::string::npos) {
        sticky_user = true;
    }
    apply_sticky_user_message_pref(sticky_user);
    const bool legacy_fill = json_extract_bool(json, "message_fill_background");
    const bool has_legacy_fill = json.find("\"message_fill_background\":") != std::string::npos;
    bool user_fill = json_extract_bool(json, "user_message_fill_background");
    if (json.find("\"user_message_fill_background\":") == std::string::npos) {
        user_fill = has_legacy_fill ? legacy_fill : true;
    }
    bool assistant_fill = json_extract_bool(json, "assistant_message_fill_background");
    if (json.find("\"assistant_message_fill_background\":") == std::string::npos) {
        assistant_fill = has_legacy_fill ? legacy_fill : true;
    }
    ui_apply_message_fill_background(user_fill, assistant_fill);
    {
        const std::string pacing = json_extract_string(json, "stream_pacing");
        stream_natural_typing_ = (pacing == "natural_typing");
        bool reduce_motion = json_extract_bool(json, "reduce_motion");
        if (json.find("\"reduce_motion\":") == std::string::npos) {
            reduce_motion = false;
        }
        reduce_motion_pref_ = reduce_motion;
        if (reduce_motion_pref_) {
            flush_stream_typing_backlog();
        }
    }
    std::string theme_picker_key = json_extract_string(json, "key_open_theme_picker");
    if (theme_picker_key.empty()) {
        theme_picker_key = ui_keybinding_default_open_theme_picker();
    }
    key_open_theme_picker_ = std::move(theme_picker_key);
    if (message_composer_ != nullptr) {
        message_composer_->set_theme_picker_shortcut(key_open_theme_picker_);
    }
    apply_navigation_prefs(json_extract_string(json, "keybinding_style"), json_extract_string(json, "vim_escape_sequence"),
                           json_extract_string(json, "leader_key"));
    {
        const ActivityTraceMode trace =
            activity_trace_mode_from_pref(json_extract_string(json, "tool_call_density"));
        ui_set_activity_trace_mode(trace);
        const FileDiffLayout diff_layout =
            file_diff_layout_from_pref(json_extract_string(json, "file_diff_layout"));
        ui_set_file_diff_layout(diff_layout);
        for (TurnView& view : turn_views_) {
            if (view.activity != nullptr) {
                view.activity->set_trace_mode(trace);
                view.activity->set_file_diff_layout(diff_layout);
            }
        }
    }
    {
        const int activity_spacing =
            ui_clamp_spacing_lines(static_cast<int>(json_extract_int(json, "activity_spacing_lines", 1)));
        const int message_spacing =
            ui_clamp_spacing_lines(static_cast<int>(json_extract_int(json, "message_spacing_lines", 1)));
        ui_set_chat_spacing_lines(activity_spacing, message_spacing);
        apply_chat_spacing_prefs();
    }
    {
        bool show_pipeline = json_extract_bool(json, "activity_show_pipeline_title");
        if (json.find("\"activity_show_pipeline_title\":") == std::string::npos) {
            show_pipeline = true;
        }
        ui_set_activity_show_pipeline_title(show_pipeline);
        for (TurnView& view : turn_views_) {
            if (view.activity != nullptr) {
                view.activity->mark_dirty();
                view.activity->mark_layout_dirty();
            }
        }
    }
    {
        bool show_params = json_extract_bool(json, "tool_expand_show_parameters");
        if (json.find("\"tool_expand_show_parameters\":") == std::string::npos) {
            show_params = true;
        }
        bool show_result = json_extract_bool(json, "tool_expand_show_result");
        if (json.find("\"tool_expand_show_result\":") == std::string::npos) {
            show_result = true;
        }
        std::string args_format = json_extract_string(json, "tool_expand_args_format");
        if (args_format.empty()) {
            args_format = "pretty";
        }
        std::string result_format = json_extract_string(json, "tool_expand_result_format");
        if (result_format.empty()) {
            result_format = "text";
        }
        ui_set_tool_expand_display(show_params, show_result, args_format, result_format);
        for (TurnView& view : turn_views_) {
            if (view.activity != nullptr) {
                view.activity->mark_dirty();
                view.activity->mark_layout_dirty();
            }
        }
    }
    refresh_user_time_labels_on_screen();
    refresh_user_message_chrome();
}

void ChatApp::refresh_user_message_chrome() {
    const tuinator::MarkdownStyleSet markdown_styles = ui_chat_markdown_styles(theme_);
    for (const TurnView& view : turn_views_) {
        if (view.user != nullptr) {
            view.user->mark_dirty();
            view.user->mark_layout_dirty();
        }
        if (view.assistant != nullptr) {
            view.assistant->set_markdown_styles(markdown_styles);
            view.assistant->invalidate_for_user_style_change();
        }
        if (view.assistant_lead != nullptr) {
            view.assistant_lead->set_markdown_styles(markdown_styles);
            view.assistant_lead->invalidate_for_user_style_change();
        }
    }
    request_chat_layout_refresh();
}

void ChatApp::refresh_speech_input_prefs() {
    if (taiji_handle_ == 0) {
        return;
    }
    char scope_buf[] = "chat";
    char* raw = taiji_settings_get_local(taiji_handle_, scope_buf);
    if (raw == nullptr) {
        return;
    }
    const std::string json = raw;
    std::free(raw);
    stt_enabled_ = json_extract_bool(json, "stt_enabled");
    if (json.find("\"stt_enabled\":") == std::string::npos) {
        stt_enabled_ = true;
    }
    tts_enabled_ = json_extract_bool(json, "tts_enabled");
    if (json.find("\"tts_enabled\":") == std::string::npos) {
        tts_enabled_ = true;
    }
    call_enabled_ = json_extract_bool(json, "call_enabled");
    if (json.find("\"call_enabled\":") == std::string::npos) {
        call_enabled_ = true;
    }
    const std::string ind_mode = json_extract_string(json, "stt_indicator_mode");
    stt_indicator_mode_ = (ind_mode == "text") ? "text" : "visual";
    const bool recording = json_extract_bool(json, "stt_recording");
    stt_recording_ = recording;
    if (!recording) {
        stt_speaking_ = false;
        last_stt_elapsed_sec_ = -1;
    } else if (last_stt_elapsed_sec_ < 0) {
        stt_recording_start_ = std::chrono::steady_clock::now();
        last_stt_elapsed_sec_ = 0;
    }
    if (speech_mic_ != nullptr) {
        speech_mic_->set_enabled(stt_enabled_);
        speech_mic_->set_recording(recording);
    }
    if (call_button_ != nullptr) {
        call_button_->set_enabled(call_enabled_ && stt_enabled_);
        call_button_->set_active(call_active_);
    }
    if (input_ != nullptr) {
        input_->set_recording_visual_mode(stt_indicator_mode_ != "text");
        input_->set_recording_state(recording, stt_speaking_);
        if (recording) {
            input_->set_recording_elapsed_seconds(std::max(0, last_stt_elapsed_sec_));
        }
    }
}

void ChatApp::toggle_speech_input() {
    if (taiji_handle_ == 0) {
        set_footer_status(ui_shell("status.agent_still_starting"));
        return;
    }
    if (!runtime_ready_applied_ || taiji_runtime_ready(taiji_handle_) == 0) {
        set_footer_status(ui_shell("status.agent_still_starting"));
        return;
    }
    if (!call_enabled_) {
        set_footer_status(ui_shell("status.voice_calls_off"));
        return;
    }
    if (!stt_enabled_) {
        set_footer_status(ui_shell("status.voice_input_off"));
        return;
    }
    if (stt_busy_) {
        return;
    }
    if (input_ != nullptr && speech_mic_ != nullptr && !speech_mic_->recording()) {
        stt_input_base_ = input_->value();
    }
    if (stt_thread_.joinable()) {
        stt_thread_.join();
    }
    if (call_thread_.joinable()) {
        call_thread_.join();
    }
    stt_busy_ = true;
    if (speech_mic_ != nullptr) {
        speech_mic_->set_enabled(false);
    }
    set_footer_status(ui_shell("status.speech_input"));
    const uint64_t handle = taiji_handle_;
    stt_thread_ = std::thread([this, handle]() {
        char* raw = taiji_stt_toggle(handle);
        PendingSttUpdate update;
        if (raw != nullptr) {
            const std::string json = raw;
            std::free(raw);
            update.recording = json_extract_bool(json, "recording");
            update.text = json_extract_string(json, "text");
            update.error = json_extract_string(json, "error");
        } else {
            update.error = "speech input failed";
        }
        {
            std::lock_guard<std::mutex> lock(state_mu_);
            pending_stt_ = std::move(update);
            has_pending_stt_ = true;
        }
        stt_busy_ = false;
        app_.invalidate();
    });
}

void ChatApp::sync_call_bar_ui() {
    if (call_button_ != nullptr) {
        call_button_->set_active(call_active_);
    }
    if (input_ == nullptr) {
        return;
    }
    ChatTextInput::CallState st = ChatTextInput::CallState::Idle;
    if (call_active_) {
        if (call_state_ == "transcribing") {
            st = ChatTextInput::CallState::Transcribing;
        } else if (call_state_ == "thinking") {
            st = ChatTextInput::CallState::Thinking;
        } else if (call_state_ == "speaking") {
            st = ChatTextInput::CallState::Speaking;
        } else {
            st = ChatTextInput::CallState::Listening;
        }
    }
    input_->set_call_state(call_active_, st, call_muted_);
    if (call_active_) {
        input_->set_call_caption(call_caption_);
        input_->set_call_elapsed_seconds(std::max(0, last_call_elapsed_sec_));
    }
}

void ChatApp::toggle_call_mode() {
    if (call_active_) {
        stop_call_mode();
        return;
    }
    if (taiji_handle_ == 0 || !runtime_ready_applied_ || taiji_runtime_ready(taiji_handle_) == 0) {
        set_footer_status(ui_shell("status.agent_still_starting"));
        return;
    }
    if (!call_enabled_) {
        set_footer_status(ui_shell("status.voice_calls_off"));
        return;
    }
    if (!stt_enabled_) {
        set_footer_status(ui_shell("status.voice_input_off"));
        return;
    }
    if (call_busy_) {
        return;
    }
    if (call_thread_.joinable()) {
        call_thread_.join();
    }
    call_busy_ = true;
    const uint64_t handle = taiji_handle_;
    call_thread_ = std::thread([this, handle]() {
        char* raw = taiji_call_start(handle);
        PendingCallStateUpdate upd;
        upd.state = "idle";
        if (raw != nullptr) {
            const std::string json = raw;
            std::free(raw);
            upd.state = json_extract_string(json, "state");
            upd.muted = json_extract_bool(json, "muted");
            upd.error = json_extract_string(json, "error");
        } else {
            upd.error = "call mode failed to start";
        }
        {
            std::lock_guard<std::mutex> lock(state_mu_);
            pending_call_state_ = std::move(upd);
            has_pending_call_state_ = true;
        }
        call_busy_ = false;
        app_.invalidate();
    });
}

void ChatApp::stop_call_mode() {
    if (!call_active_ && !call_busy_) {
        return;
    }
    call_active_ = false;
    call_state_ = "idle";
    call_muted_ = false;
    call_caption_.clear();
    last_call_elapsed_sec_ = -1;
    sync_call_bar_ui();
    request_chat_layout_refresh();
    set_footer_status("Call ended");
    if (taiji_handle_ == 0) {
        return;
    }
    if (call_thread_.joinable()) {
        call_thread_.join();
    }
    call_busy_ = true;
    const uint64_t handle = taiji_handle_;
    call_thread_ = std::thread([this, handle]() {
        char* raw = taiji_call_stop(handle);
        if (raw != nullptr) {
            std::free(raw);
        }
        call_busy_ = false;
        app_.invalidate();
    });
}

void ChatApp::toggle_call_mute() {
    if (!call_active_ || taiji_handle_ == 0) {
        return;
    }
    call_muted_ = !call_muted_;
    sync_call_bar_ui();
    const bool next_muted = call_muted_;
    const uint64_t handle = taiji_handle_;
    std::thread([handle, next_muted]() {
        char* raw = taiji_call_set_muted(handle, next_muted ? 1 : 0);
        if (raw != nullptr) {
            std::free(raw);
        }
    }).detach();
}

void ChatApp::force_send_call_utterance() {
    if (!call_active_ || taiji_handle_ == 0) {
        return;
    }
    const uint64_t handle = taiji_handle_;
    std::thread([handle]() {
        char* raw = taiji_call_force_send(handle);
        if (raw != nullptr) {
            std::free(raw);
        }
    }).detach();
}

void ChatApp::cancel_speech_input() {
    if (!stt_recording_ || taiji_handle_ == 0 || stt_busy_) {
        return;
    }
    stt_discard_on_stop_ = true;
    stt_recording_ = false;
    stt_speaking_ = false;
    last_stt_elapsed_sec_ = -1;
    if (speech_mic_ != nullptr) {
        speech_mic_->set_recording(false);
        speech_mic_->set_enabled(false);
    }
    if (input_ != nullptr) {
        input_->set_recording_state(false, false);
        input_->set_value(stt_input_base_);
    }
    request_chat_layout_refresh();
    set_footer_status("Recording canceled");
    if (stt_thread_.joinable()) {
        stt_thread_.join();
    }
    if (call_thread_.joinable()) {
        call_thread_.join();
    }
    stt_busy_ = true;
    const uint64_t handle = taiji_handle_;
    stt_thread_ = std::thread([this, handle]() {
        char* raw = taiji_stt_toggle(handle);
        if (raw != nullptr) {
            std::free(raw);
        }
        PendingSttUpdate update;
        update.recording = false;
        {
            std::lock_guard<std::mutex> lock(state_mu_);
            pending_stt_ = std::move(update);
            has_pending_stt_ = true;
        }
        stt_busy_ = false;
        app_.invalidate();
    });
}

void ChatApp::update_chat_wrap_widths(int panel_width_override) {
    int panel_width = kMainMinCols;
    if (panel_width_override > 0) {
        panel_width = panel_width_override;
    } else {
        int main_width = 0;
        if (chat_scroll_ != nullptr && chat_scroll_->bounds().width > 0) {
            // Match the scroll content viewport (scrollbar sits inside the scroll widget).
            panel_width = std::max(16, chat_scroll_->bounds().width - 1);
        } else if (main_column_ != nullptr) {
            main_width = main_column_->bounds().width;
            if (main_width > 0) {
                panel_width = main_width;
            }
        } else {
            panel_width = std::max(8, expected_main_column_width());
        }
        if (main_width <= 0 && main_column_ != nullptr) {
            main_width = main_column_->bounds().width;
        }
        if (main_width > 0) {
            panel_width = std::max(panel_width, main_width);
        }
        const int prev_panel = ui_chat_stream_panel_width();
        if (panel_width <= kMainMinCols && prev_panel > panel_width + 8) {
            panel_width = prev_panel;
        }
    }
    const int prev_panel = ui_chat_stream_panel_width();
    ui_set_chat_stream_panel_width(panel_width);
    if (panel_width != prev_panel) {
        if (chat_log_ != nullptr) {
            chat_log_->mark_layout_dirty();
        }
        if (chat_scroll_ != nullptr) {
            chat_scroll_->mark_layout_dirty();
        }
        if (input_bar_ != nullptr) {
            input_bar_->mark_layout_dirty();
        }
    }
    int wrap_width = chat_stream_content_width(panel_width);
    if (chat_max_width_cols_ > 0) {
        wrap_width = std::min(wrap_width, chat_max_width_cols_);
        ui_set_chat_stream_max_cols(chat_max_width_cols_);
    } else {
        ui_set_chat_stream_max_cols(kChatStreamMaxCols);
    }
    for (const TurnView& view : turn_views_) {
        if (view.user != nullptr) {
            view.user->set_wrap_width(wrap_width);
        }
        if (view.assistant_lead != nullptr) {
            view.assistant_lead->set_wrap_width(wrap_width);
        }
        if (view.assistant != nullptr) {
            view.assistant->set_wrap_width(wrap_width);
        }
        if (view.activity != nullptr) {
            view.activity->set_wrap_width(wrap_width);
        }
        if (view.metrics != nullptr) {
            view.metrics->set_wrap_width(wrap_width);
            view.metrics->set_right_inset(0);
        }
    }
    if (compact_live_divider_ != nullptr) {
        compact_live_divider_->set_wrap_width(wrap_width);
    }
    for (std::size_t i = 0; i < turn_views_.size(); ++i) {
        refresh_turn_view(i);
    }
    if (queue_bar_ != nullptr) {
        queue_bar_->set_wrap_width(wrap_width);
        sync_queue_junctions();
    }
}

static std::optional<std::string> parse_compact_command_focus(const std::string& text) {
    if (text == "/compact") {
        return std::string{};
    }
    if (text.rfind("/compact ", 0) == 0 || text.rfind("/compact\t", 0) == 0) {
        const std::size_t start = text.find_first_not_of(" \t\r\n", 8);
        return start == std::string::npos ? std::string{} : text.substr(start);
    }
    return std::nullopt;
}

static std::optional<std::string> parse_new_command_title(const std::string& text) {
    if (text == "/new") {
        return std::string{};
    }
    if (text.rfind("/new ", 0) == 0 || text.rfind("/new\t", 0) == 0) {
        const std::size_t start = text.find_first_not_of(" \t\r\n", 4);
        return start == std::string::npos ? std::string{} : text.substr(start);
    }
    return std::nullopt;
}

static std::optional<std::string> parse_slash_command_arg(const std::string& text, const std::string& command) {
    if (text == command) {
        return std::string{};
    }
    if (text.rfind(command + " ", 0) == 0 || text.rfind(command + "\t", 0) == 0) {
        const std::size_t start = text.find_first_not_of(" \t\r\n", command.size());
        return start == std::string::npos ? std::string{} : text.substr(start);
    }
    return std::nullopt;
}

static std::optional<std::string> parse_plan_command_task(const std::string& text) {
    std::size_t start = 0;
    while (start <= text.size()) {
        const std::size_t end = text.find('\n', start);
        const std::string raw = text.substr(start, end == std::string::npos ? std::string::npos : end - start);
        const auto begin = raw.find_first_not_of(" \t\r");
        if (begin != std::string::npos) {
            const auto last = raw.find_last_not_of(" \t\r");
            const std::string line = raw.substr(begin, last - begin + 1);
            if (const auto task = parse_slash_command_arg(line, "/plan"); task.has_value()) {
                return task;
            }
        }
        if (end == std::string::npos) {
            break;
        }
        start = end + 1;
    }
    return std::nullopt;
}

static std::optional<std::string> parse_fork_command_name(const std::string& text) {
    if (const auto name = parse_slash_command_arg(text, "/fork"); name.has_value()) {
        return name;
    }
    return parse_slash_command_arg(text, "/branch");
}

static std::string ascii_lower_copy(std::string value) {
    for (char& ch : value) {
        ch = static_cast<char>(std::tolower(static_cast<unsigned char>(ch)));
    }
    return value;
}

static std::string normalize_ascii_words_lower(const std::string& value) {
    std::string out;
    bool pending_space = false;
    for (const char raw : value) {
        const unsigned char ch = static_cast<unsigned char>(raw);
        if (std::isspace(ch)) {
            if (!out.empty()) {
                pending_space = true;
            }
            continue;
        }
        if (pending_space) {
            out.push_back(' ');
            pending_space = false;
        }
        out.push_back(static_cast<char>(std::tolower(ch)));
    }
    return out;
}

static bool ascii_equal_fold(const std::string& a, const std::string& b) {
    return ascii_lower_copy(a) == ascii_lower_copy(b);
}

static std::string json_escape_minimal(const std::string& value) {
    std::string out;
    out.reserve(value.size());
    for (const char ch : value) {
        if (ch == '\\' || ch == '"') {
            out.push_back('\\');
        }
        out.push_back(ch);
    }
    return out;
}

static void upsert_json_string_field(std::string& json, const std::string& key, const std::string& value) {
    const std::string needle = "\"" + key + "\":";
    const std::string encoded = "\"" + json_escape_minimal(value) + "\"";
    const std::size_t pos = json.find(needle);
    if (pos == std::string::npos) {
        if (!json.empty() && json.back() == '}') {
            json.insert(json.size() - 1, (json.size() > 2 ? "," : "") + needle + encoded);
        }
        return;
    }
    std::size_t i = pos + needle.size();
    while (i < json.size() && (json[i] == ' ' || json[i] == '\t')) {
        ++i;
    }
    if (i < json.size() && json[i] == '"') {
        std::size_t end = i + 1;
        while (end < json.size()) {
            if (json[end] == '\\' && end + 1 < json.size()) {
                end += 2;
                continue;
            }
            if (json[end] == '"') {
                ++end;
                break;
            }
            ++end;
        }
        json.replace(i, end - i, encoded);
        return;
    }
    json.replace(i, 0, encoded);
}

void ChatApp::submit_message(const std::string& text) {
    const std::string trimmed = [&]() {
        const auto begin = text.find_first_not_of(" \t\n\r");
        if (begin == std::string::npos) {
            return std::string{};
        }
        const auto end = text.find_last_not_of(" \t\n\r");
        return text.substr(begin, end - begin + 1);
    }();

    if (trimmed == "/quit" || trimmed == "/exit") {
        if (input_ != nullptr) {
            input_->set_value("");
        }
        quit_requested_ = true;
        app_.quit();
        return;
    }

    if (const auto plan_task = parse_plan_command_task(trimmed); plan_task.has_value() && plan_task->empty()) {
        if (input_ != nullptr) {
            input_->set_value("");
        }
        transient_footer_text_ = "Usage: /plan [task]";
        transient_footer_until_ = std::chrono::steady_clock::now() + std::chrono::seconds(4);
        set_footer_status(transient_footer_text_);
        refresh_status_footer();
        return;
    }

    if (trimmed.empty() || taiji_handle_ == 0 || question_prompt_active_) {
        return;
    }
    if (!runtime_ready_applied_ || taiji_runtime_ready(taiji_handle_) == 0) {
        set_footer_status(ui_shell("status.agent_still_starting"));
        return;
    }

    if (const auto title = parse_new_command_title(trimmed);
        title.has_value() && !editing_queue_turn_.has_value()) {
        handle_new_command(*title);
        return;
    }
    if (const auto name = parse_fork_command_name(trimmed);
        name.has_value() && !editing_queue_turn_.has_value()) {
        handle_fork_command(*name);
        return;
    }
    if (const auto ref = parse_slash_command_arg(trimmed, "/model");
        ref.has_value() && !editing_queue_turn_.has_value()) {
        handle_model_command(*ref);
        return;
    }
    if (const auto id = parse_slash_command_arg(trimmed, "/provider");
        id.has_value() && !editing_queue_turn_.has_value()) {
        handle_provider_command(*id);
        return;
    }
    if (const auto level = parse_slash_command_arg(trimmed, "/think");
        level.has_value() && !editing_queue_turn_.has_value()) {
        handle_think_command(*level);
        return;
    }
    if (const auto focus = parse_compact_command_focus(trimmed);
        focus.has_value() && !editing_queue_turn_.has_value()) {
        if (input_ != nullptr) {
            input_->set_value("");
        }
        bool has_queued = false;
        {
            std::lock_guard<std::mutex> lock(state_mu_);
            has_queued = !job_queue_.empty();
        }
        const bool should_queue =
            (worker_busy_ && is_worker_session_visible()) || is_current_session_compacting() || has_queued;
        if (should_queue) {
            enqueue_message(trimmed);
            pump_worker();
        } else {
            handle_compact_command(*focus);
        }
        return;
    }
    if (trimmed == "/skills" || trimmed.rfind("/skills ", 0) == 0 || trimmed.rfind("/skills\t", 0) == 0) {
        const std::string rest = trimmed.size() > 7 ? trimmed.substr(7) : std::string{};
        const std::size_t beg = rest.find_first_not_of(" \t");
        const std::string arg = beg == std::string::npos ? std::string{} : rest.substr(beg);
        if (arg.empty() || arg == "list") {
            if (input_ != nullptr) {
                input_->set_value("");
            }
            open_skills_modal();
            return;
        }
        if (arg == "reload") {
            if (input_ != nullptr) {
                input_->set_value("");
            }
            handle_skills_reload_command();
            return;
        }
        if (arg == "info" || arg.rfind("info ", 0) == 0) {
            if (input_ != nullptr) {
                input_->set_value("");
            }
            const std::string name = arg.size() > 5 ? arg.substr(5) : std::string{};
            const std::size_t nb = name.find_first_not_of(" \t");
            open_skills_modal(nb == std::string::npos ? std::string{} : name.substr(nb));
            return;
        }
        // `/skills <name> [optional prompt]` routes through the normal AI queue.
        if (input_ != nullptr) {
            input_->set_value("");
        }
        enqueue_message(trimmed);
        pump_worker();
        return;
    }
    if (trimmed == "/decisions") {
        handle_decisions_command();
        return;
    }
    if (trimmed == "/settings" || trimmed == "/settings personal" || trimmed == "/prefs") {
        open_settings_surface(SettingsModal::Surface::Personal);
        return;
    }
    if (trimmed == "/settings project" || trimmed == "/project-settings" || trimmed == "/project settings") {
        open_settings_surface(SettingsModal::Surface::Project);
        return;
    }
    if (trimmed == "/settings chat" || trimmed == "/chat-settings" || trimmed == "/chat settings") {
        open_settings_surface(SettingsModal::Surface::Chat);
        return;
    }
    if (trimmed == "/settings admin" || trimmed == "/admin") {
        open_settings_surface(SettingsModal::Surface::Admin);
        return;
    }

    if (pending_new_project_name_) {
        pending_new_project_name_ = false;
        create_standalone_project(trimmed);
        return;
    }

    if (pending_edit_turn_.has_value()) {
        const std::size_t turn_index = *pending_edit_turn_;
        pending_edit_turn_ = std::nullopt;
        refresh_user_edit_highlights();

        if (worker_busy_) {
            pending_regenerate_turn_ = turn_index;
            pending_regenerate_goal_ = trimmed;
            taiji_cancel(taiji_handle_);
            return;
        }

        start_regenerate(turn_index, &trimmed);
        pump_worker();
        return;
    }

    if (editing_queue_turn_.has_value()) {
        const std::size_t turn_index = *editing_queue_turn_;
        editing_queue_turn_ = std::nullopt;
        bool still_queued = false;
        {
            std::lock_guard<std::mutex> lock(state_mu_);
            for (const std::size_t idx : job_queue_) {
                if (idx == turn_index) {
                    still_queued = true;
                    break;
                }
            }
            if (still_queued && turn_index < turns_.size()) {
                turns_[turn_index].user = trimmed;
            }
        }
        if (input_ != nullptr) {
            input_->set_value("");
        }
        if (still_queued) {
            refresh_turn_view(turn_index);
            refresh_queue_ui(true);
            pump_worker();
            return;
        }
    }

    if (is_viewing_subagent() && !viewed_agent_interactive_) {
        return;
    }
    if (is_viewing_subagent() && viewed_agent_interactive_) {
        if (input_ != nullptr) {
            input_->set_value("");
        }
        submit_subagent_message(viewed_agent_id_, trimmed);
        return;
    }

    if (session_nav_ != nullptr && current_session_name().empty()) {
        session_nav_->set_draft_title(trimmed);
    }
    if (input_ != nullptr) {
        input_->set_value("");
    }
    new_session_composer_drafts_.erase(normalize_project_root(""));

    if (const auto plan_task = parse_plan_command_task(trimmed); plan_task.has_value() && !plan_task->empty()) {
        const std::string task = normalize_ascii_words_lower(*plan_task);
        const bool is_enter = task == "on";
        const bool handoff = task == "approve" || task == "approve fresh" || task == "execute" ||
                             task == "execute fresh" || task == "exit" || task == "cancel" || task == "refine";
        if (message_composer_ != nullptr && !handoff) {
            if (is_enter) {
                message_composer_->activate_plan_mode();
            } else {
                plan_ready_ = false;
                message_composer_->set_plan_mode(true, false);
            }
            interaction_mode_ = "plan";
            publish_agent_state("");
        }
        if (handoff && (task == "exit" || task == "cancel" || task == "approve" || task == "approve fresh" ||
                        task == "execute" || task == "execute fresh")) {
            interaction_mode_ = "agent";
            plan_ready_ = false;
            if (message_composer_ != nullptr) {
                message_composer_->set_plan_mode(false, false);
            }
            publish_agent_state("");
        }
    }

    enqueue_message(trimmed);
    pump_worker();
}

void ChatApp::handle_skills_command(const std::string& args) {
    if (args == "reload") {
        handle_skills_reload_command();
        return;
    }
    if (args.rfind("info ", 0) == 0) {
        open_skills_modal(args.substr(5));
        return;
    }
    open_skills_modal();
}

void ChatApp::refresh_skills_modal() {
    if (skills_modal_ == nullptr || taiji_handle_ == 0) {
        return;
    }
    char* raw = taiji_skills_catalog_json(taiji_handle_);
    std::vector<SkillsModal::Entry> entries;
    std::vector<SkillsModal::LoadError> errors;
    if (raw != nullptr) {
        SkillsModal::parse_catalog_json(std::string(raw), entries, errors);
        std::free(raw);
    }
    skills_modal_->set_entries(std::move(entries), std::move(errors));
}

void ChatApp::open_skills_modal(const std::string& info_skill) {
    if (skills_modal_ == nullptr) {
        return;
    }
    refresh_skills_modal();
    if (!info_skill.empty()) {
        skills_modal_->open_info_for(info_skill);
    } else {
        skills_modal_->open();
    }
    refresh_status_footer();
    app_.repaint_all();
}

void ChatApp::handle_skills_reload_command() {
    if (taiji_handle_ == 0) {
        return;
    }
    char* raw = taiji_skills_reload_json(taiji_handle_);
    std::string json = raw != nullptr ? std::string(raw) : std::string{};
    if (raw != nullptr) {
        std::free(raw);
    }
    const int loaded = static_cast<int>(json_extract_int(json, "loaded", 0));
    const int updated = static_cast<int>(json_extract_int(json, "updated", 0));
    const int added = static_cast<int>(json_extract_int(json, "added", 0));
    const int errors = static_cast<int>(json_extract_int(json, "errors", 0));
    std::string toast = "Reloaded " + std::to_string(loaded) + " skills";
    if (updated > 0) {
        toast += " · " + std::to_string(updated) + " updated";
    }
    if (added > 0) {
        toast += " · " + std::to_string(added) + " added";
    }
    if (errors > 0) {
        toast += " · " + std::to_string(errors) + " err (press i in /skills)";
    }
    set_footer_status(toast);
    refresh_skills_sidebar();
    app_.repaint_all();
}

void ChatApp::handle_decisions_command() {
    char* raw = taiji_decisions_list(taiji_handle_);
    std::string reply = raw != nullptr ? std::string(raw) : ui_shell("status.could_not_load_decisions").empty() ? "Could not load decisions." : ui_shell("status.could_not_load_decisions");
    if (raw != nullptr) {
        std::free(raw);
    }
    append_local_reply("/decisions", reply);
}

void ChatApp::handle_new_command(const std::string& title) {
    if (input_ != nullptr) {
        input_->set_value("");
    }
    create_new_session("");
    const std::size_t beg = title.find_first_not_of(" \t\r\n");
    if (beg == std::string::npos || taiji_handle_ == 0) {
        return;
    }
    const std::size_t end = title.find_last_not_of(" \t\r\n");
    const std::string trimmed_title = title.substr(beg, end - beg + 1);
    char* error = nullptr;
    if (taiji_session_set_name(taiji_handle_, const_cast<char*>(trimmed_title.c_str()), &error) == 0) {
        if (error != nullptr) {
            set_footer_status(format_ui_error_inline(error));
            std::free(error);
        }
        return;
    }
    if (error != nullptr) {
        std::free(error);
    }
    refresh_chat_header();
    refresh_session_nav();
    if (session_nav_ != nullptr) {
        session_nav_->set_draft_title(trimmed_title);
    }
}

void ChatApp::handle_fork_command(const std::string& name) {
    if (input_ != nullptr) {
        input_->set_value("");
    }
    if (taiji_handle_ == 0) {
        return;
    }
    if (worker_busy_) {
        set_footer_status(ui_shell("status.wait_before_branch"));
        return;
    }
    std::optional<std::size_t> latest_turn;
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        for (std::size_t i = turns_.size(); i > 0; --i) {
            const ChatTurn& turn = turns_[i - 1];
            if (!turn.user.empty() && turn.status != TurnStatus::Queued) {
                latest_turn = i - 1;
                break;
            }
        }
    }
    if (!latest_turn.has_value()) {
        transient_footer_text_ = ui_shell("status.branch_failed_prefix") + "session has no turns to branch";
        transient_footer_until_ = std::chrono::steady_clock::now() + std::chrono::seconds(4);
        set_footer_status(transient_footer_text_);
        return;
    }
    branch_turn(*latest_turn, name);
}

void ChatApp::handle_compact_command(const std::string& focus) {
    if (taiji_handle_ == 0) {
        return;
    }
    if (worker_busy_ && is_worker_session_visible()) {
        set_footer_status(ui_shell("status.wait_before_compact"));
        return;
    }
    const std::string sid = current_session_id();
    if (is_session_compacting(sid)) {
        return;
    }
    compacting_sessions_[sid] = CompactSessionState{
        .started_at = std::chrono::steady_clock::now(),
        .anim_ms = 0,
    };
    transient_footer_until_ = {};
    transient_footer_text_.clear();
    if (session_nav_ != nullptr && !sid.empty()) {
        session_nav_->set_session_generating(sid, true);
    }
    set_footer_status("Compacting... │ Esc to stop");
    if (!active_primary_agent_id_.empty()) {
        update_agent_live_status(active_primary_agent_id_, "running", "COMPACTING");
        publish_agent_state("");
    }
    sync_compact_live_divider();
    sync_empty_state();
    flush_chat_layout(true);
    scroll_chat_to_bottom(true);
    const uint64_t handle = taiji_handle_;
    compact_threads_.emplace_back([this, handle, sid, focus]() {
        char* err_raw = nullptr;
        char* res_raw = taiji_session_compact_with_focus(
            handle, focus.empty() ? nullptr : const_cast<char*>(focus.c_str()), &err_raw);
        std::string err = err_raw != nullptr ? std::string(err_raw) : "";
        if (err_raw != nullptr) {
            std::free(err_raw);
        }
        if (res_raw != nullptr) {
            std::free(res_raw);
            return;
        }
        // Only synthesize a fallback event if Go returned invalid handle without emitting one.
        if (err == "invalid taiji handle") {
            std::lock_guard<std::mutex> lock(state_mu_);
            pending_compact_events_.push_back(PendingCompactEvent{
                .status = PendingCompactEvent::Status::Error,
                .session_id = sid,
                .message = err,
            });
        }
    });
}

void ChatApp::append_local_reply(const std::string& user, const std::string& assistant) {
    std::size_t turn_index = 0;
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        turn_index = turns_.size();
        const std::string sent_at = message_time_now_iso_utc();
        turns_.push_back(ChatTurn{.user = user,
                                  .user_sent_at = sent_at,
                                  .user_time_label = format_message_time_label(sent_at, message_time_clock_),
                                  .assistant = assistant,
                                  .status = TurnStatus::Done});
    }
    ensure_turn_widgets(turn_index + 1);
    refresh_turn_view(turn_index);
    sync_empty_state();
    flush_chat_layout(true);
    focus_input();
}

void ChatApp::enqueue_message(const std::string& text) {
    std::size_t turn_index = 0;
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        turn_index = turns_.size();
        const std::string sent_at = message_time_now_iso_utc();
        turns_.push_back(ChatTurn{.user = text,
                                  .user_sent_at = sent_at,
                                  .user_time_label = format_message_time_label(sent_at, message_time_clock_),
                                  .assistant = "",
                                  .status = TurnStatus::Queued});
        job_queue_.push_back(turn_index);
    }

    ensure_turn_widgets(turn_index + 1);
    refresh_turn_view(turn_index);
    sync_empty_state();
    flush_chat_layout(true);
    refresh_queue_ui(true);
    focus_input();
}

void ChatApp::pump_worker() {
    if (worker_busy_ || is_session_compacting(current_session_id())) {
        return;
    }

    std::size_t turn_index = 0;
    std::string goal;
    bool moved_turn = false;
    bool removed_compact = false;
    bool waiting_for_edit = false;
    std::optional<std::string> compact_focus;
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        if (!job_queue_.empty() && editing_queue_turn_.has_value() && job_queue_.front() == *editing_queue_turn_) {
            // Wait until the user finishes editing the front queued message.
            waiting_for_edit = true;
        } else {
            while (!job_queue_.empty()) {
                turn_index = job_queue_.front();
                job_queue_.pop_front();
                if (turn_index < turns_.size()) {
                    if (auto focus = parse_compact_command_focus(turns_[turn_index].user); focus.has_value()) {
                        compact_focus = std::move(*focus);
                        turns_.erase(turns_.begin() + static_cast<std::ptrdiff_t>(turn_index));
                        for (std::size_t& idx : job_queue_) {
                            if (idx > turn_index) {
                                --idx;
                            }
                        }
                        if (editing_queue_turn_.has_value()) {
                            if (*editing_queue_turn_ == turn_index) {
                                editing_queue_turn_.reset();
                            } else if (*editing_queue_turn_ > turn_index) {
                                --(*editing_queue_turn_);
                            }
                        }
                        removed_compact = true;
                        break;
                    }
                    turn_index = move_queued_turn_to_history_tail(
                        turns_, job_queue_, editing_queue_turn_, turn_index,
                        [](const ChatTurn& t) { return t.status == TurnStatus::Queued; }, &moved_turn);
                    goal = turns_[turn_index].user;
                    break;
                }
            }
        }
    }

    if (waiting_for_edit) {
        refresh_queue_ui(true);
        return;
    }
    if (removed_compact) {
        apply_turns_to_chat_ui();
        refresh_queue_ui(true);
        handle_compact_command(*compact_focus);
        return;
    }
    if (moved_turn) {
        refresh_chat_log();
    }
    if (goal.empty()) {
        refresh_queue_ui(true);
        return;
    }

    run_job(turn_index, goal);
}

void ChatApp::run_job(std::size_t turn_index, const std::string& goal) {
    if (worker_.joinable()) {
        worker_.join();
    }
    for (std::thread& t : subagent_threads_) {
        if (t.joinable()) {
            t.join();
        }
    }
    subagent_threads_.clear();
    subagent_ctxs_.clear();

    worker_session_id_ = current_session_id();
    worker_turn_index_ = turn_index;
    worker_session_label_.clear();
    if (taiji_handle_ != 0) {
        char* name = taiji_session_name(taiji_handle_);
        if (name != nullptr) {
            worker_session_label_ = name;
            std::free(name);
        }
    }
    if (session_nav_ != nullptr && !worker_session_id_.empty()) {
        session_nav_->set_session_generating(worker_session_id_, true);
    }

    ChatTurn running_turn;
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        if (turn_index < turns_.size()) {
            turns_[turn_index].status = TurnStatus::Running;
            if (turns_[turn_index].assistant_author_label.empty()) {
                turns_[turn_index].assistant_author_label = assistant_author_label();
            }
            if (taiji_handle_ != 0) {
                if (char* m = taiji_model_name(taiji_handle_)) {
                    turns_[turn_index].metrics.model = m;
                    std::free(m);
                }
                if (char* p = taiji_provider_label(taiji_handle_)) {
                    turns_[turn_index].metrics.provider = p;
                    std::free(p);
                }
            }
            turns_[turn_index].metrics.thinking_level = chat_thinking_mode_;
            running_turn = turns_[turn_index];
        }
    }
    sync_thinking_level();

    has_active_turn_ = true;
    active_turn_index_ = turn_index;
    worker_busy_ = true;
    if (!active_primary_agent_id_.empty()) {
        update_agent_live_status(active_primary_agent_id_, "running", "THINKING");
        publish_agent_state("");
    }
    ensure_turn_widgets(turn_index + 1);
    if (turn_index < turn_views_.size()) {
        TurnView& view = turn_views_[turn_index];
        if (view.activity != nullptr) {
            view.activity->clear();
        }
        if (view.assistant_lead != nullptr) {
            view.assistant_lead->clear();
        }
    }
    sync_turn_view(turn_index, running_turn, true, true, turn_index);
    refresh_queue_ui(true);
    flush_chat_layout(true);

    worker_ = std::thread([this, turn_index, goal]() {
        std::vector<char> goal_buf(goal.begin(), goal.end());
        goal_buf.push_back('\0');
        taiji_chat(taiji_handle_, goal_buf.data(), nullptr, &ChatApp::on_delta, &ChatApp::on_done, this);
    });
}

void ChatApp::append_assistant_delta(std::size_t turn_index, const std::string& delta) {
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        std::vector<ChatTurn>* store = &turns_;
        if (detached_worker_.has_value() && worker_session_id_ == detached_worker_->session_id) {
            store = &detached_worker_->turns;
        }
        if (turn_index >= store->size()) {
            return;
        }
        (*store)[turn_index].assistant += delta;
    }
}

void ChatApp::set_footer_status(const std::string& text) {
    if (text == last_footer_status_) {
        return;
    }
    last_footer_status_ = text;
    footer_text_ = text;
    if (status_footer_ != nullptr) {
        status_footer_->set_status(text);
    }
}

void ChatApp::open_model_picker() {
    if (message_composer_ == nullptr || taiji_handle_ == 0 || message_composer_->is_composer_overlay_open()) {
        return;
    }
    char scope_buf[] = "chat";
    char* settings_raw = taiji_settings_get(taiji_handle_, scope_buf);
    if (settings_raw == nullptr) {
        return;
    }
    const std::string settings_json = settings_raw;
    std::free(settings_raw);
    const std::string provider_id = json_extract_string(settings_json, "provider");
    std::string current_model = json_extract_string(settings_json, "model");
    if (current_model.empty()) {
        current_model = json_extract_string(settings_json, "model_default");
    }
    std::vector<ComposerFuzzyPickerItem> items;
    if (!provider_id.empty()) {
        char* raw = taiji_provider_models(taiji_handle_, const_cast<char*>(provider_id.c_str()));
        if (raw != nullptr) {
            const std::vector<ProviderModelPick> picks = parse_taiji_provider_models_response(raw);
            std::free(raw);
            items.reserve(picks.size());
            for (const ProviderModelPick& pick : picks) {
                ComposerFuzzyPickerItem item;
                item.id = pick.id;
                const std::string display = format_model_display_label(pick.id);
                item.label = !pick.name.empty() ? format_model_display_label(pick.name) : display;
                item.line = item.label;
                item.meta = pick.id + " " + pick.name + " " + display;
                items.push_back(std::move(item));
            }
        }
    }
    message_composer_->open_model_picker(std::move(items), current_model);
    message_composer_->mark_layout_dirty();
    if (main_column_ != nullptr) {
        main_column_->mark_layout_dirty();
    }
    app_.repaint_all();
    focus_input();
}

void ChatApp::open_thinking_picker() {
    if (message_composer_ == nullptr || taiji_handle_ == 0 || message_composer_->is_composer_overlay_open()) {
        return;
    }
    char* model = taiji_model_name(taiji_handle_);
    const std::string model_text = model != nullptr ? model : "";
    if (model != nullptr) {
        std::free(model);
    }
    std::vector<ComposerFuzzyPickerItem> items;
    if (!model_text.empty()) {
        char* raw = taiji_model_thinking_levels(const_cast<char*>(model_text.c_str()));
        if (raw != nullptr) {
            const std::vector<std::string> levels = json_string_array(raw);
            std::free(raw);
            items.reserve(levels.size());
            for (const std::string& level : levels) {
                if (level.empty()) {
                    continue;
                }
                ComposerFuzzyPickerItem item;
                item.id = level;
                item.label = level;
                item.line = level;
                items.push_back(std::move(item));
            }
        }
    }
    if (items.empty()) {
        const std::string note = ui_tr("common", "thinking_picker.unavailable");
        set_footer_status(note.empty() ? "This model has no thinking levels" : note);
        return;
    }
    message_composer_->open_thinking_picker(std::move(items), chat_thinking_mode_);
    message_composer_->mark_layout_dirty();
    if (main_column_ != nullptr) {
        main_column_->mark_layout_dirty();
    }
    app_.repaint_all();
    focus_input();
}

void ChatApp::refresh_slash_completion_catalog() const {
    if (taiji_handle_ == 0) {
        slash_model_entries_cache_.clear();
        slash_thinking_levels_cache_.clear();
        slash_completion_cache_key_.clear();
        return;
    }
    char scope_buf[] = "chat";
    char* settings_raw = taiji_settings_get(taiji_handle_, scope_buf);
    const std::string settings_json = settings_raw != nullptr ? settings_raw : "";
    if (settings_raw != nullptr) {
        std::free(settings_raw);
    }
    const std::string provider_id = json_extract_string(settings_json, "provider");
    char* model_raw = taiji_model_name(taiji_handle_);
    const std::string model_text = model_raw != nullptr ? model_raw : "";
    if (model_raw != nullptr) {
        std::free(model_raw);
    }
    const std::string cache_key = provider_id + "\n" + model_text;
    if (cache_key == slash_completion_cache_key_ && !slash_model_entries_cache_.empty()) {
        return;
    }
    slash_completion_cache_key_ = cache_key;
    slash_model_entries_cache_.clear();
    slash_thinking_levels_cache_.clear();

    const std::vector<std::string> provider_ids =
        json_string_array(json_extract_value(settings_json, "provider_options"));
    const std::vector<std::string> provider_labels =
        json_string_array(json_extract_value(settings_json, "provider_labels"));
    const std::vector<std::string> provider_models =
        json_string_array(json_extract_value(settings_json, "provider_models"));

    auto provider_label_for = [&](std::size_t index, const std::string& id) {
        if (index < provider_labels.size() && !provider_labels[index].empty()) {
            return provider_labels[index];
        }
        return id;
    };

    std::string current_provider_label = provider_id;
    std::size_t current_provider_index = provider_ids.size();
    for (std::size_t i = 0; i < provider_ids.size(); ++i) {
        if (provider_ids[i] == provider_id) {
            current_provider_index = i;
            current_provider_label = provider_label_for(i, provider_id);
            break;
        }
    }
    if (!provider_id.empty()) {
        bool listed_model = false;
        char* raw = taiji_provider_models(taiji_handle_, const_cast<char*>(provider_id.c_str()));
        if (raw != nullptr) {
            const std::vector<ProviderModelPick> picks = parse_taiji_provider_models_response(raw);
            std::free(raw);
            for (const ProviderModelPick& pick : picks) {
                const std::string display =
                    format_model_display_label(!pick.name.empty() ? pick.name : pick.id);
                if (display.empty()) {
                    continue;
                }
                ModelCompletionEntry entry;
                entry.id = display;
                entry.label = display;
                entry.provider_id = provider_id;
                entry.provider_label = current_provider_label;
                slash_model_entries_cache_.push_back(std::move(entry));
                listed_model = true;
            }
        }
        if (!listed_model && current_provider_index < provider_models.size() &&
            !provider_models[current_provider_index].empty()) {
            ModelCompletionEntry entry;
            entry.id = format_model_display_label(provider_models[current_provider_index]);
            entry.label = entry.id;
            entry.provider_id = provider_id;
            entry.provider_label = current_provider_label;
            slash_model_entries_cache_.push_back(std::move(entry));
        }
    }
    for (std::size_t i = 0; i < provider_ids.size(); ++i) {
        const std::string& id = provider_ids[i];
        if (id.empty()) {
            continue;
        }
        ModelCompletionEntry entry;
        entry.id = id;
        entry.label = provider_label_for(i, id);
        entry.provider_id = id;
        entry.provider_label = entry.label;
        entry.is_provider = true;
        slash_model_entries_cache_.push_back(std::move(entry));
    }

    if (!model_text.empty()) {
        char* raw = taiji_model_thinking_levels(const_cast<char*>(model_text.c_str()));
        if (raw != nullptr) {
            slash_thinking_levels_cache_ = json_string_array(raw);
            std::free(raw);
        }
    }
}

bool ChatApp::ensure_active_session() {
    if (taiji_handle_ == 0) {
        return false;
    }
    if (!current_session_id().empty()) {
        return true;
    }
    char* error = nullptr;
    if (taiji_session_new(taiji_handle_, nullptr, &error) == 0) {
        if (error != nullptr) {
            set_footer_status(ui_shell("status.failed_create_session_prefix") + format_ui_error_inline(error));
            std::free(error);
        }
        return false;
    }
    if (error != nullptr) {
        std::free(error);
    }
    return !current_session_id().empty();
}

bool ChatApp::apply_chat_provider_model(const std::string& provider_id, const std::string& model) {
    if (taiji_handle_ == 0 || provider_id.empty()) {
        return false;
    }
    if (!ensure_active_session()) {
        return false;
    }
    char scope_buf[] = "chat";
    char* settings_raw = taiji_settings_get(taiji_handle_, scope_buf);
    std::string payload = settings_raw != nullptr ? settings_raw : "{\"scope\":\"chat\"}";
    if (settings_raw != nullptr) {
        std::free(settings_raw);
    }
    upsert_json_string_field(payload, "scope", "chat");
    upsert_json_string_field(payload, "provider", provider_id);
    if (!model.empty()) {
        upsert_json_string_field(payload, "model", model);
    }
    if (taiji_settings_apply(taiji_handle_, const_cast<char*>(payload.c_str())) == 0) {
        return false;
    }
    slash_completion_cache_key_.clear();
    thinking_choice_.clear();
    thinking_choice_model_.clear();
    chat_thinking_mode_.clear();
    refresh_input_model_info();
    app_.repaint_all();
    return true;
}

void ChatApp::handle_model_command(const std::string& ref) {
    if (input_ != nullptr) {
        input_->set_value("");
    }
    if (taiji_handle_ == 0) {
        return;
    }
    if (ref.empty()) {
        open_model_picker();
        return;
    }
    refresh_slash_completion_catalog();
    char scope_buf[] = "chat";
    char* settings_raw = taiji_settings_get(taiji_handle_, scope_buf);
    const std::string settings_json = settings_raw != nullptr ? settings_raw : "";
    if (settings_raw != nullptr) {
        std::free(settings_raw);
    }
    const std::string current_provider = json_extract_string(settings_json, "provider");

    const ModelCompletionEntry* matched_model = nullptr;
    int model_matches = 0;
    for (const ModelCompletionEntry& entry : slash_model_entries_cache_) {
        if (entry.is_provider) {
            continue;
        }
        if (ascii_equal_fold(entry.id, ref) || ascii_equal_fold(entry.label, ref)) {
            ++model_matches;
            if (matched_model == nullptr || entry.provider_id == current_provider) {
                matched_model = &entry;
            }
        }
    }
    if (model_matches > 1 && (matched_model == nullptr || matched_model->provider_id != current_provider)) {
        matched_model = nullptr;
    }
    if (matched_model != nullptr) {
        const std::string provider =
            !matched_model->provider_id.empty() ? matched_model->provider_id : current_provider;
        if (provider == current_provider) {
            if (!ensure_active_session() ||
                taiji_session_set_model(taiji_handle_, const_cast<char*>(matched_model->id.c_str())) == 0) {
                set_footer_status("Could not switch model");
                return;
            }
            slash_completion_cache_key_.clear();
            thinking_choice_.clear();
            thinking_choice_model_.clear();
            chat_thinking_mode_.clear();
            refresh_input_model_info();
            app_.repaint_all();
            return;
        }
        if (!apply_chat_provider_model(provider, matched_model->id)) {
            set_footer_status("Could not switch model");
        }
        return;
    }
    if (!ensure_active_session() ||
        taiji_session_set_model(taiji_handle_, const_cast<char*>(ref.c_str())) == 0) {
        set_footer_status("Could not switch model");
        return;
    }
    slash_completion_cache_key_.clear();
    thinking_choice_.clear();
    thinking_choice_model_.clear();
    chat_thinking_mode_.clear();
    refresh_input_model_info();
    app_.repaint_all();
}

void ChatApp::handle_provider_command(const std::string& id) {
    if (input_ != nullptr) {
        input_->set_value("");
    }
    if (taiji_handle_ == 0) {
        return;
    }
    if (id.empty()) {
        set_footer_status("Specify a provider");
        return;
    }
    refresh_slash_completion_catalog();
    char scope_buf[] = "chat";
    char* settings_raw = taiji_settings_get(taiji_handle_, scope_buf);
    const std::string settings_json = settings_raw != nullptr ? settings_raw : "";
    if (settings_raw != nullptr) {
        std::free(settings_raw);
    }
    const std::string current_provider = json_extract_string(settings_json, "provider");

    const ModelCompletionEntry* matched_provider = nullptr;
    int provider_matches = 0;
    for (const ModelCompletionEntry& entry : slash_model_entries_cache_) {
        if (!entry.is_provider) {
            continue;
        }
        if (ascii_equal_fold(entry.id, id) || ascii_equal_fold(entry.label, id)) {
            ++provider_matches;
            if (matched_provider == nullptr || entry.provider_id == current_provider) {
                matched_provider = &entry;
            }
        }
    }
    if (provider_matches > 1 && (matched_provider == nullptr || matched_provider->id != current_provider) &&
        !ascii_equal_fold(id, current_provider)) {
        bool typed_id = false;
        for (const ModelCompletionEntry& entry : slash_model_entries_cache_) {
            if (entry.is_provider && ascii_equal_fold(entry.id, id)) {
                matched_provider = &entry;
                typed_id = true;
                break;
            }
        }
        if (!typed_id) {
            matched_provider = nullptr;
        }
    }
    if (matched_provider == nullptr) {
        set_footer_status("Unknown provider: " + id);
        return;
    }
    std::string provider_model;
    const std::vector<std::string> provider_ids =
        json_string_array(json_extract_value(settings_json, "provider_options"));
    const std::vector<std::string> provider_models =
        json_string_array(json_extract_value(settings_json, "provider_models"));
    for (std::size_t i = 0; i < provider_ids.size() && i < provider_models.size(); ++i) {
        if (provider_ids[i] == matched_provider->id) {
            provider_model = format_model_display_label(provider_models[i]);
            break;
        }
    }
    if (!apply_chat_provider_model(matched_provider->id, provider_model)) {
        set_footer_status("Could not switch provider");
    }
}

void ChatApp::handle_think_command(const std::string& level) {
    if (input_ != nullptr) {
        input_->set_value("");
    }
    if (taiji_handle_ == 0) {
        return;
    }
    refresh_slash_completion_catalog();
    if (level.empty()) {
        open_thinking_picker();
        if (slash_thinking_levels_cache_.empty()) {
            const std::string note = ui_tr("common", "thinking_picker.unavailable");
            transient_footer_text_ = note.empty() ? "This model has no thinking levels" : note;
            transient_footer_until_ = std::chrono::steady_clock::now() + std::chrono::seconds(4);
            set_footer_status(transient_footer_text_);
        }
        return;
    }
    std::string resolved = level;
    if (!slash_thinking_levels_cache_.empty()) {
        bool found = false;
        for (const std::string& candidate : slash_thinking_levels_cache_) {
            if (ascii_equal_fold(candidate, level)) {
                resolved = candidate;
                found = true;
                break;
            }
        }
        if (!found) {
            set_footer_status("Unknown thinking level: " + level);
            return;
        }
    }
    char* model = taiji_model_name(taiji_handle_);
    thinking_choice_model_ = model != nullptr ? model : "";
    if (model != nullptr) {
        std::free(model);
    }
    thinking_choice_ = resolved;
    chat_thinking_mode_ = resolved;
    ensure_active_session();
    sync_thinking_level();
    if (input_ != nullptr) {
        input_->set_thinking_mode(resolved);
    }
    if (context_panel_ != nullptr) {
        context_panel_->set_thinking_mode(resolved);
    }
    app_.repaint_all();
}

std::vector<SlashCommandArgOption> ChatApp::model_slash_arg_options() {
    refresh_slash_completion_catalog();
    std::vector<SlashCommandArgOption> out;
    for (const ModelCompletionEntry& entry : slash_model_entries_cache_) {
        if (entry.is_provider || (entry.id.empty() && entry.label.empty())) {
            continue;
        }
        SlashCommandArgOption opt;
        opt.value = !entry.label.empty() ? entry.label : entry.id;
        opt.description.clear();
        opt.source_tag = !entry.provider_label.empty()
                             ? entry.provider_label
                             : (!entry.provider_id.empty() ? entry.provider_id : "model");
        opt.meta = entry.id + " " + entry.label + " " + entry.provider_id + " " + entry.provider_label;
        opt.insert_value = "/model " + opt.value;
        out.push_back(std::move(opt));
    }
    return out;
}

std::vector<SlashCommandArgOption> ChatApp::provider_slash_arg_options() {
    refresh_slash_completion_catalog();
    std::vector<SlashCommandArgOption> out;
    for (const ModelCompletionEntry& entry : slash_model_entries_cache_) {
        if (!entry.is_provider || (entry.id.empty() && entry.label.empty())) {
            continue;
        }
        SlashCommandArgOption opt;
        opt.value = !entry.label.empty() ? entry.label : entry.id;
        opt.description.clear();
        opt.source_tag.clear();
        opt.meta = entry.id + " " + entry.label + " " + entry.provider_label;
        opt.insert_value = "/provider " + (!entry.id.empty() ? entry.id : opt.value);
        out.push_back(std::move(opt));
    }
    return out;
}

std::vector<SlashCommandArgOption> ChatApp::think_slash_arg_options() {
    refresh_slash_completion_catalog();
    std::vector<SlashCommandArgOption> out;
    for (const std::string& level : slash_thinking_levels_cache_) {
        if (level.empty()) {
            continue;
        }
        SlashCommandArgOption opt;
        opt.value = level;
        opt.description = "Reasoning effort";
        opt.source_tag = "think";
        opt.meta = level + " thinking reasoning";
        opt.insert_value = "/think " + level;
        out.push_back(std::move(opt));
    }
    return out;
}

void ChatApp::bind_slash_model_think_commands() {
    if (message_composer_ == nullptr) {
        return;
    }
    message_composer_->register_slash_command({"/model", "[ref]", "ref", "Switch chat model", "built-in",
                                               "model switch ref",
                                               [this]() { return model_slash_arg_options(); }});
    message_composer_->register_slash_command({"/provider", "[id]", "id", "Switch chat provider", "built-in",
                                               "provider switch id",
                                               [this]() { return provider_slash_arg_options(); }});
    message_composer_->register_slash_command({"/think", "[level]", "level", "Set reasoning level", "built-in",
                                               "think thinking reasoning level",
                                               [this]() { return think_slash_arg_options(); }});
}

void ChatApp::sync_thinking_level() {
    if (taiji_handle_ == 0) {
        return;
    }
    const std::string& effective = !thinking_choice_.empty() ? thinking_choice_ : chat_thinking_mode_;
    taiji_set_thinking_level(taiji_handle_, const_cast<char*>(effective.c_str()));
}

void ChatApp::refresh_input_model_info() {
    if (input_ == nullptr || taiji_handle_ == 0) {
        return;
    }

    char* model = taiji_model_name(taiji_handle_);
    char* provider = taiji_provider_label(taiji_handle_);
    char* effort = taiji_thinking_level(taiji_handle_);
    const std::string model_text = model != nullptr ? model : "";
    const std::string provider_text = provider != nullptr ? provider : "";
    const std::string backend_effort = effort != nullptr ? effort : "";
    if (model != nullptr) {
        std::free(model);
    }
    if (provider != nullptr) {
        std::free(provider);
    }
    if (effort != nullptr) {
        std::free(effort);
    }

    note_chat_model_label(format_model_display_label(model_text));
    if (!backend_effort.empty()) {
        thinking_choice_ = backend_effort;
        thinking_choice_model_ = model_text;
        chat_thinking_mode_ = backend_effort;
        model_card_pending_ = false;
    } else if (!thinking_choice_.empty() && thinking_choice_model_ == model_text) {
        chat_thinking_mode_ = thinking_choice_;
        model_card_pending_ = false;
    } else if (!model_text.empty()) {
        thinking_choice_.clear();
        thinking_choice_model_.clear();
        chat_thinking_mode_.clear();
        model_card_model_ = model_text;
        model_card_pending_ = true;
    } else {
        thinking_choice_.clear();
        thinking_choice_model_.clear();
        chat_thinking_mode_.clear();
        model_card_pending_ = false;
    }
    input_->set_model_info(chat_model_label_, provider_text);
    input_->set_thinking_mode(chat_thinking_mode_);
    if (context_panel_ != nullptr) {
        context_panel_->set_model_label(chat_model_label_);
        context_panel_->set_thinking_mode(chat_thinking_mode_);
    }
}

void ChatApp::fetch_model_card_if_pending() {
    if (!model_card_pending_ || taiji_handle_ == 0 || model_card_model_.empty()) {
        return;
    }
    const std::string model_text = model_card_model_;
    model_card_pending_ = false;
    char* mode = taiji_model_thinking_mode(const_cast<char*>(model_text.c_str()));
    std::string fetched_thinking;
    if (mode != nullptr) {
        fetched_thinking = mode;
        std::free(mode);
    }
    if (!thinking_choice_.empty() && thinking_choice_model_ == model_text) {
        chat_thinking_mode_ = thinking_choice_;
    } else {
        thinking_choice_.clear();
        thinking_choice_model_.clear();
        chat_thinking_mode_ = fetched_thinking;
    }
    sync_thinking_level();
    if (input_ != nullptr) {
        input_->set_thinking_mode(chat_thinking_mode_);
    }
    if (context_panel_ != nullptr) {
        context_panel_->set_thinking_mode(chat_thinking_mode_);
    }
}

void ChatApp::apply_sidebar_section_labels() {
    const auto text = [](const char* key, const char* fallback) {
        const std::string value = ui_shell(key);
        return value.empty() ? std::string(fallback) : value;
    };
    if (capabilities_section_ != nullptr) {
        capabilities_section_->set_title(text("sidebar.capabilities_section", "CAPABILITIES"));
        capabilities_section_->set_count_pattern(
            text("sidebar.capabilities_section_count", "CAPABILITIES ({count})"));
    }
    if (repos_section_ != nullptr) {
        repos_section_->set_title(text("sidebar.repos_section", "Repos"));
        repos_section_->set_count_pattern(text("sidebar.repos_section_count", "Repos ({count})"));
        repos_section_->set_empty_text(text("sidebar.empty_none", "none"));
    }
    if (sources_section_ != nullptr) {
        sources_section_->set_title("Sources");
        sources_section_->set_count_pattern("Sources ({count})");
        sources_section_->set_empty_text(text("sidebar.empty_none", "none"));
    }
    if (artifacts_section_ != nullptr) {
        artifacts_section_->set_title("Artifacts");
        artifacts_section_->set_count_pattern("Artifacts ({count})");
        artifacts_section_->set_empty_text(text("sidebar.empty_none", "none"));
    }
    if (tools_section_ != nullptr) {
        tools_section_->set_title(text("sidebar.tools_section", "Tools"));
        tools_section_->set_count_pattern(text("sidebar.tools_section_count", "Tools ({count})"));
        tools_section_->set_empty_text(text("sidebar.empty_none", "none"));
    }
    if (skills_section_ != nullptr) {
        skills_section_->set_title(text("sidebar.skills", "Skills"));
        skills_section_->set_count_pattern(text("sidebar.skills", "Skills") + " ({count})");
        skills_section_->set_empty_text(text("sidebar.empty_none", "none"));
    }
    if (decisions_section_ != nullptr) {
        decisions_section_->set_title(text("sidebar.decisions", "Decisions"));
        decisions_section_->set_count_pattern(text("sidebar.decisions", "Decisions") + " ({count})");
        decisions_section_->set_empty_text(text("sidebar.empty_none", "none"));
    }
    if (lsp_section_ != nullptr) {
        lsp_section_->set_title(text("sidebar.lsp_section", "LSP"));
        lsp_section_->set_empty_text(text("sidebar.empty_inactive", "inactive"));
    }
    if (agents_section_ != nullptr) {
        agents_section_->set_title(text("sidebar.agents_section", "AGENTS"));
        agents_section_->set_count_pattern(text("sidebar.agents_section_count", "AGENTS ({count})"));
        agents_section_->set_empty_text(text("sidebar.empty_none", "none"));
    }
    if (actor_state_row_ != nullptr) {
        actor_state_row_->set_title(text("sidebar.agent_state", "AGENT STATE"));
        actor_state_row_->set_scoped_title_pattern(text("sidebar.agent_state_scoped", "STATE · {agent}"));
    }
}

void ChatApp::apply_tools_sidebar_data(const std::vector<std::string>& available_tools,
                                       const std::unordered_map<std::string, int>& counts) {
    if (tools_section_ == nullptr) {
        return;
    }
    if (!available_tools.empty()) {
        last_available_tools_ = available_tools;
    }
    std::string default_policy = "ASK";
    std::vector<std::pair<std::string, std::string>> perm_rules;
    std::vector<std::string> allow_list;
    std::vector<std::string> deny_list;
    if (taiji_handle_ != 0) {
        char scope_buf[] = "chat";
        if (char* raw = taiji_settings_get(taiji_handle_, scope_buf)) {
            const std::string settings_json(raw);
            std::free(raw);
            allow_list = json_string_array(json_extract_value(settings_json, "builtin_tools_allow"));
            deny_list = json_string_array(json_extract_value(settings_json, "builtin_tools_deny"));
            const std::vector<std::string> perm_actions =
                json_string_array(json_extract_value(settings_json, "permissions_action"));
            const std::vector<std::string> perm_resources =
                json_string_array(json_extract_value(settings_json, "permissions_resource"));
            const std::vector<std::string> perm_effects =
                json_string_array(json_extract_value(settings_json, "permissions_effect"));
            const std::size_t perm_n =
                std::min({perm_actions.size(), perm_resources.size(), perm_effects.size()});
            for (std::size_t i = 0; i < perm_n; ++i) {
                const std::string& action = perm_actions[i];
                const std::string& resource = perm_resources[i];
                const std::string& effect = perm_effects[i];
                std::string badge = "ASK";
                if (effect == "deny") {
                    badge = "DNY";
                } else if (effect == "allow") {
                    badge = (resource == "*") ? "ALW*" : "ALW";
                }
                if (action == "*") {
                    default_policy = (effect == "deny") ? "DNY" : (effect == "allow" ? "ALW" : "ASK");
                }
                if (!action.empty() && (resource.empty() || resource == "*")) {
                    perm_rules.emplace_back(action, badge);
                }
            }
        }
    }
    const auto dot_for_policy = [](const std::string& p) -> std::pair<std::string, std::string> {
        if (p == "DNY" || p == "deny") {
            return {"○", "deny"};
        }
        if (p == "ALW" || p == "ALW*" || p == "allow" || p == "AUTO") {
            return {"●", "ok"};
        }
        return {"◐", "warn"};
    };
    const auto resolve_badge = [&](const std::string& tool_name) -> std::pair<std::string, std::string> {
        if (std::find(deny_list.begin(), deny_list.end(), tool_name) != deny_list.end()) {
            return {"○", "deny"};
        }
        std::string matched;
        for (const auto& [action, badge] : perm_rules) {
            if (action == "*" || action == tool_name) {
                matched = badge;
            }
        }
        if (!matched.empty()) {
            return dot_for_policy(matched);
        }
        if (std::find(allow_list.begin(), allow_list.end(), tool_name) != allow_list.end()) {
            return {"●", "ok"};
        }
        if (tool_name == "read_file" || tool_name == "list_dir" || tool_name == "grep" ||
            tool_name == "glob_search" || tool_name == "workspace_find" || tool_name == "file_outline" ||
            tool_name == "git_inspect" || tool_name == "rag_search" || tool_name == "read_lints") {
            return {"●", "ok"};
        }
        if (tool_name == "delete_file") {
            return {"○", "deny"};
        }
        return {"◐", "warn"};
    };

    const auto [default_glyph, default_kind] = dot_for_policy(default_policy);
    tools_section_->set_header_badge(default_glyph, default_kind);

    std::vector<std::pair<std::string, int>> entries;
    int full_tool_count = 0;
    if (!available_tools.empty()) {
        entries.reserve(available_tools.size());
        for (const std::string& name : available_tools) {
            if (name.empty() || name == "turn_route") {
                continue;
            }
            ++full_tool_count;
            if (!is_tool_allowed_by_repos(name)) {
                continue;
            }
            const auto it = counts.find(name);
            entries.emplace_back(name, it == counts.end() ? 0 : it->second);
        }
    } else {
        for (const auto& [name, count] : counts) {
            if (name.empty() || name == "turn_route") {
                continue;
            }
            ++full_tool_count;
            if (!is_tool_allowed_by_repos(name)) {
                continue;
            }
            entries.emplace_back(name, count);
        }
    }
    std::sort(entries.begin(), entries.end(), [](const auto& a, const auto& b) {
        if ((a.second > 0) != (b.second > 0)) {
            return a.second > 0;
        }
        if (a.second != b.second) {
            return a.second > b.second;
        }
        return a.first < b.first;
    });
    std::vector<SidebarListItem> rich;
    rich.reserve(entries.size());
    for (const auto& [name, count] : entries) {
        SidebarListItem item;
        item.id = name;
        const std::string short_name = (name == "grep") ? "rg" : (name == "shell" ? "bash" : name);
        item.label = (count > 0) ? (short_name + " ·" + std::to_string(count)) : short_name;
        const auto [badge, kind] = resolve_badge(name);
        item.status_text = badge;
        item.status_kind = kind;
        rich.push_back(std::move(item));
    }
    tools_section_->set_total_count_override(full_tool_count);
    tools_section_->set_rich_items(std::move(rich));
    if (capabilities_section_ != nullptr) {
        capabilities_section_->mark_dirty();
        capabilities_section_->mark_layout_dirty();
    }
}

namespace {

std::string sidebar_abbreviate_home(const std::string& path) {
    const char* home_env = std::getenv("HOME");
    if (home_env == nullptr || *home_env == '\0') {
        return path;
    }
    const std::string home(home_env);
    if (path == home) {
        return "~";
    }
    if (path.size() > home.size() && path.compare(0, home.size(), home) == 0 &&
        (path[home.size()] == '/' || path[home.size()] == '\\')) {
        return "~" + path.substr(home.size());
    }
    return path;
}

std::string sidebar_repo_preset_badge(const std::string& preset) {
    if (preset == "read_only") {
        return "RO";
    }
    if (preset == "full") {
        return "SH";
    }
    return "RW";
}

std::string sidebar_repo_preset_badge_kind(const std::string& preset) {
    if (preset == "read_only") {
        return "ro";
    }
    if (preset == "full") {
        return "sh";
    }
    return "rw";
}

bool is_repo_read_tool_name(const std::string& tool) {
    static const char* kRead[] = {
        "list_dir", "glob_search", "workspace_find", "grep", "read_file",
        "go_symbol_intel", "symbol_lookup", "file_outline", "git_inspect", "read_lints",
    };
    for (const char* name : kRead) {
        if (tool == name) {
            return true;
        }
    }
    return false;
}

bool is_repo_edit_tool_name(const std::string& tool) {
    static const char* kEdit[] = {
        "write_file", "edit_file", "batch_edit", "manage_file", "delete_file", "edit_notebook",
    };
    for (const char* name : kEdit) {
        if (tool == name) {
            return true;
        }
    }
    return false;
}

bool is_repo_shell_tool_name(const std::string& tool) {
    static const char* kShell[] = {"shell", "bg_process", "run_tests", "verify"};
    for (const char* name : kShell) {
        if (tool == name) {
            return true;
        }
    }
    return false;
}

bool repo_allows_tool_by_preset(const SettingsModal::Draft::RepoEntry& repo, const std::string& tool_name) {
    if (!repo.enabled || !repo.exists) {
        return false;
    }
    auto it = repo.tools.find(tool_name);
    if (it != repo.tools.end() && !it->second.empty()) {
        return it->second != "deny";
    }
    auto star = repo.tools.find("*");
    if (star != repo.tools.end() && !star->second.empty()) {
        return star->second != "deny";
    }
    if (repo.preset == "full") {
        return true;
    }
    if (repo.preset == "read_only") {
        return is_repo_read_tool_name(tool_name);
    }
    return is_repo_read_tool_name(tool_name) || is_repo_edit_tool_name(tool_name);
}

} // namespace

bool ChatApp::is_tool_allowed_by_repos(const std::string& tool_name) const {
    if (sidebar_repos_.empty()) {
        return true;
    }
    if (!is_repo_read_tool_name(tool_name) && !is_repo_edit_tool_name(tool_name) &&
        !is_repo_shell_tool_name(tool_name)) {
        return true;
    }
    for (const auto& repo : sidebar_repos_) {
        if (repo_allows_tool_by_preset(repo, tool_name)) {
            return true;
        }
    }
    return false;
}

void ChatApp::rebuild_repos_sidebar_view() {
    if (repos_section_ == nullptr) {
        return;
    }
    auto tool_denied = [&](const std::string& tool_name) -> bool {
        if (std::find(sidebar_repo_deny_tools_.begin(), sidebar_repo_deny_tools_.end(), tool_name) !=
            sidebar_repo_deny_tools_.end()) {
            return true;
        }
        std::string effect;
        for (const auto& rule : sidebar_repo_perm_rules_) {
            const bool res_match = rule.resource.empty() || rule.resource == "*";
            if (res_match && (rule.action == "*" || rule.action == tool_name) && !rule.effect.empty()) {
                effect = rule.effect;
            }
        }
        return effect == "deny";
    };
    auto preset_blocked_by_tools = [&](const std::string& preset) -> bool {
        if (preset == "read_only") {
            return tool_denied("read_file");
        }
        const bool edit_blocked = tool_denied("write_file") || tool_denied("edit_file") ||
                                  tool_denied("batch_edit") || tool_denied("manage_file");
        if (preset == "full") {
            const bool shell_blocked = tool_denied("shell") || tool_denied("run_tests") ||
                                       tool_denied("verify") || tool_denied("bg_process");
            return edit_blocked || shell_blocked;
        }
        return edit_blocked;
    };

    std::vector<SidebarListItem> items;
    items.reserve(sidebar_repos_.size());
    int enabled_count = 0;
    bool any_enabled_warn_or_missing = false;
    for (const auto& repo : sidebar_repos_) {
        SidebarListItem item;
        item.id = repo.name;
        item.label = repo.name;
        item.dimmed = !repo.enabled;
        item.expanded = (!expanded_sidebar_repo_.empty() && expanded_sidebar_repo_ == repo.name);
        if (!repo.path.empty()) {
            item.sub_text = sidebar_abbreviate_home(repo.path);
            if (!repo.description.empty()) {
                item.sub_text += "\n" + repo.description;
            }
        } else if (!repo.description.empty()) {
            item.sub_text = repo.description;
        }

        if (!repo.enabled) {
            item.badge_text = repo.exists ? sidebar_repo_preset_badge(repo.preset) : "!";
            item.badge_kind = repo.exists ? "dim" : "deny";
            item.status_text = "○";
            item.status_kind = repo.exists ? "idle" : "deny";
        } else {
            ++enabled_count;
            if (!repo.exists) {
                item.badge_text = "!";
                item.badge_kind = "deny";
                item.status_text = "●";
                item.status_kind = "deny";
                any_enabled_warn_or_missing = true;
            } else if (preset_blocked_by_tools(repo.preset)) {
                item.badge_text = sidebar_repo_preset_badge(repo.preset);
                item.badge_kind = "warn";
                item.status_text = "◐";
                item.status_kind = "warn";
                any_enabled_warn_or_missing = true;
            } else {
                item.badge_text = sidebar_repo_preset_badge(repo.preset);
                item.badge_kind = sidebar_repo_preset_badge_kind(repo.preset);
                item.status_text = "●";
                item.status_kind = "ok";
            }
        }
        items.push_back(std::move(item));
    }

    const int total = static_cast<int>(sidebar_repos_.size());
    const std::string base_title =
        ui_shell("sidebar.repos_section").empty() ? std::string("Repos") : ui_shell("sidebar.repos_section");
    if (total > 0) {
        repos_section_->set_heading_override(
            base_title + " (" + std::to_string(enabled_count) + "/" + std::to_string(total) + ")");
        if (enabled_count == 0) {
            repos_section_->set_header_badge("○", "idle");
        } else if (enabled_count == total && !any_enabled_warn_or_missing) {
            repos_section_->set_header_badge("●", "ok");
        } else {
            repos_section_->set_header_badge("◐", "warn");
        }
    } else {
        repos_section_->set_heading_override("");
        repos_section_->set_header_badge("", "");
    }
    repos_section_->set_active_count_override(enabled_count);
    repos_section_->set_total_count_override(total);
    repos_section_->set_rich_items(std::move(items));
    if (!last_available_tools_.empty()) {
        apply_tools_sidebar_data(last_available_tools_, session_tool_counts_);
    }
    if (capabilities_section_ != nullptr) {
        capabilities_section_->mark_dirty();
        capabilities_section_->mark_layout_dirty();
    }
}

void ChatApp::apply_repos_sidebar_from_settings_json(const std::string& settings_json) {
    if (repos_section_ == nullptr) {
        return;
    }
    SettingsModal::Draft draft;
    settings_parse_draft(settings_json, draft);
    sidebar_repos_ = std::move(draft.repos);
    sidebar_repo_deny_tools_ = std::move(draft.builtin_tools_deny);
    sidebar_repo_perm_rules_ = std::move(draft.permissions);
    if (!expanded_sidebar_repo_.empty()) {
        const bool still_exists = std::any_of(sidebar_repos_.begin(), sidebar_repos_.end(),
                                              [&](const auto& r) { return r.name == expanded_sidebar_repo_; });
        if (!still_exists) {
            expanded_sidebar_repo_.clear();
        }
    }
    rebuild_repos_sidebar_view();
}

void ChatApp::persist_sidebar_repos() {
    if (taiji_handle_ == 0) {
        return;
    }
    char scope_buf[] = "project";
    char* raw = taiji_settings_get_local(taiji_handle_, scope_buf);
    if (raw == nullptr) {
        return;
    }
    const std::string settings_json(raw);
    std::free(raw);
    SettingsModal::Draft draft;
    settings_parse_draft(settings_json, draft);
    draft.scope = "project";
    draft.repos = sidebar_repos_;
    const std::string payload = SettingsModal::build_apply_json_for_draft(draft, false);
    std::vector<char> buf(payload.begin(), payload.end());
    buf.push_back('\0');
    taiji_settings_apply(taiji_handle_, buf.data());
}

void ChatApp::toggle_sidebar_repo(int index) {
    if (index < 0 || index >= static_cast<int>(sidebar_repos_.size())) {
        return;
    }
    auto& repo = sidebar_repos_[static_cast<std::size_t>(index)];
    repo.enabled = !repo.enabled;
    persist_sidebar_repos();
    rebuild_repos_sidebar_view();
    if (repos_section_ != nullptr) {
        repos_section_->set_selected_index(index);
    }
    set_footer_status(repo.name + (repo.enabled ? " → On" : " → Off"));
    app_.repaint_all();
}

void ChatApp::cycle_sidebar_repo_preset(int index, int delta) {
    if (index < 0 || index >= static_cast<int>(sidebar_repos_.size())) {
        return;
    }
    static const char* kOrder[] = {"read_only", "read_edit", "full"};
    auto& repo = sidebar_repos_[static_cast<std::size_t>(index)];
    int cur = 1;
    if (repo.preset == "read_only") {
        cur = 0;
    } else if (repo.preset == "full") {
        cur = 2;
    }
    const int next = (cur + (delta >= 0 ? 1 : 2)) % 3;
    repo.preset = kOrder[next];
    persist_sidebar_repos();
    rebuild_repos_sidebar_view();
    if (repos_section_ != nullptr) {
        repos_section_->set_selected_index(index);
    }
    set_footer_status(repo.name + " → " + sidebar_repo_preset_badge(repo.preset));
    app_.repaint_all();
}

void ChatApp::toggle_sidebar_repo_expand(int index) {
    if (index < 0 || index >= static_cast<int>(sidebar_repos_.size())) {
        return;
    }
    const std::string& name = sidebar_repos_[static_cast<std::size_t>(index)].name;
    if (expanded_sidebar_repo_ == name) {
        expanded_sidebar_repo_.clear();
    } else {
        expanded_sidebar_repo_ = name;
    }
    rebuild_repos_sidebar_view();
    if (repos_section_ != nullptr) {
        repos_section_->set_selected_index(index);
    }
    app_.repaint_all();
}

void ChatApp::refresh_repos_sidebar() {
    if (repos_section_ == nullptr) {
        return;
    }
    if (taiji_handle_ == 0) {
        sidebar_repos_.clear();
        rebuild_repos_sidebar_view();
        return;
    }
    char scope_buf[] = "project";
    char* raw = taiji_settings_get_local(taiji_handle_, scope_buf);
    if (raw == nullptr) {
        sidebar_repos_.clear();
        rebuild_repos_sidebar_view();
        return;
    }
    const std::string settings_json(raw);
    std::free(raw);
    apply_repos_sidebar_from_settings_json(settings_json);
    refresh_sources_sidebar();
    refresh_artifacts_sidebar();
}

void ChatApp::rebuild_sources_sidebar_view() {
    if (sources_section_ == nullptr) {
        return;
    }
    const bool has_local = sidebar_sources_.is_notebook && !sidebar_sources_.sources.empty();
    const bool has_global = !sidebar_sources_.global_sources.empty();
    if (!has_local && !has_global) {
        sources_section_->set_heading_override("");
        sources_section_->set_header_badge("", "");
        sources_section_->set_active_count_override(0);
        sources_section_->set_total_count_override(0);
        sources_section_->set_rich_items({});
        if (capabilities_section_ != nullptr) {
            capabilities_section_->mark_dirty();
            capabilities_section_->mark_layout_dirty();
        }
        return;
    }

    std::vector<SidebarListItem> items;
    const std::size_t total_reserve = (has_local ? sidebar_sources_.sources.size() : 0) +
                                      sidebar_sources_.global_sources.size();
    items.reserve(total_reserve);
    int active_count = 0;
    bool any_active_error = false;
    auto push_source = [&](const taiji::sources_ui::SourceItem& src, bool mark_global) {
        SidebarListItem item;
        item.id = src.id;
        item.label = src.title.empty() ? src.id : src.title;
        if (mark_global) {
            item.label += " · G";
        }
        item.dimmed = (src.mode == "off");
        item.expanded = (!expanded_sidebar_source_.empty() && expanded_sidebar_source_ == src.id);
        if (src.is_error()) {
            item.sub_text = src.error_msg.empty() ? "error indexing source" : ("error: " + src.error_msg);
        } else {
            item.sub_text = "~" + taiji::sources_ui::format_compact_count(src.token_estimate) + " tok · " +
                            std::to_string(src.line_count) + " lines · " + src.kind;
            if (src.scope == "global") {
                item.sub_text += src.overridden ? " · global (override)" : " · global";
            }
        }
        item.badge_text = taiji::sources_ui::source_mode_badge(src);
        item.badge_kind = taiji::sources_ui::source_mode_badge_kind(src);
        if (src.is_error()) {
            item.status_text = "●";
            item.status_kind = "deny";
            if (src.mode != "off") {
                any_active_error = true;
            }
        } else if (src.mode == "off") {
            item.status_text = "○";
            item.status_kind = "idle";
        } else {
            ++active_count;
            item.status_text = "●";
            item.status_kind = "ok";
        }
        items.push_back(std::move(item));
    };

    if (has_local) {
        for (const auto& src : sidebar_sources_.sources) {
            push_source(src, false);
        }
    }
    for (const auto& src : sidebar_sources_.global_sources) {
        push_source(src, has_local);
    }

    const int total = static_cast<int>(items.size());
    sources_section_->set_heading_override(
        "Sources (" + std::to_string(active_count) + "/" + std::to_string(total) + ")");
    if (active_count == 0) {
        sources_section_->set_header_badge("○", "idle");
    } else if (active_count == total && !any_active_error) {
        sources_section_->set_header_badge("●", "ok");
    } else {
        sources_section_->set_header_badge("◐", "warn");
    }
    sources_section_->set_active_count_override(active_count);
    sources_section_->set_total_count_override(total);
    sources_section_->set_rich_items(std::move(items));
    if (capabilities_section_ != nullptr) {
        capabilities_section_->mark_dirty();
        capabilities_section_->mark_layout_dirty();
    }
}

void ChatApp::apply_sources_sidebar_from_json(const std::string& sources_json) {
    sidebar_sources_ = taiji::sources_ui::parse_sources_list_json(sources_json);
    for (const auto& src : sidebar_sources_.sources) {
        if (src.mode == "pin" || src.mode == "idx") {
            last_active_source_mode_[src.id] = src.mode;
        }
    }
    if (!expanded_sidebar_source_.empty()) {
        const bool still_exists = std::any_of(
            sidebar_sources_.sources.begin(), sidebar_sources_.sources.end(),
            [&](const auto& s) { return s.id == expanded_sidebar_source_; });
        if (!still_exists) {
            expanded_sidebar_source_.clear();
        }
    }
    rebuild_sources_sidebar_view();
}

void ChatApp::refresh_sources_sidebar() {
    if (sources_section_ == nullptr) {
        return;
    }
    if (taiji_handle_ == 0) {
        sidebar_sources_ = {};
        rebuild_sources_sidebar_view();
        return;
    }
    char* raw = taiji_sources_list(taiji_handle_);
    if (raw == nullptr) {
        sidebar_sources_ = {};
        rebuild_sources_sidebar_view();
        return;
    }
    const std::string json(raw);
    std::free(raw);
    apply_sources_sidebar_from_json(json);
}

void ChatApp::toggle_sidebar_source(int index) {
    const int local_n = sidebar_sources_.is_notebook ? static_cast<int>(sidebar_sources_.sources.size()) : 0;
    const int global_n = static_cast<int>(sidebar_sources_.global_sources.size());
    if (index < 0 || index >= local_n + global_n) {
        return;
    }
    const bool is_global_row = (index >= local_n);
    auto& src = is_global_row
                    ? sidebar_sources_.global_sources[static_cast<std::size_t>(index - local_n)]
                    : sidebar_sources_.sources[static_cast<std::size_t>(index)];
    std::string next_mode;
    if (src.mode == "off") {
        auto it = last_active_source_mode_.find(src.id);
        next_mode = (it != last_active_source_mode_.end() && (it->second == "pin" || it->second == "idx"))
                        ? it->second
                        : "idx";
    } else {
        last_active_source_mode_[src.id] = src.mode;
        next_mode = "off";
    }
    src.mode = next_mode;
    if (is_global_row && sidebar_sources_.is_notebook) {
        src.overridden = true;
    }
    if (taiji_handle_ != 0) {
        const char* scope = sidebar_sources_.is_notebook ? "project" : "global";
        char* err = nullptr;
        char* res = taiji_source_set_mode_scope(taiji_handle_, const_cast<char*>(scope),
                                                const_cast<char*>(src.id.c_str()),
                                                const_cast<char*>(next_mode.c_str()), &err);
        if (res != nullptr) {
            std::free(res);
        }
        if (err != nullptr) {
            set_footer_status(std::string("Source update failed: ") + format_ui_error_inline(err));
            std::free(err);
        }
    }
    rebuild_sources_sidebar_view();
    refresh_tools_sidebar();
    if (sources_section_ != nullptr) {
        sources_section_->set_selected_index(index);
    }
    set_footer_status(src.title + " → " + (next_mode == "pin" ? "PIN" : (next_mode == "idx" ? "IDX" : "OFF")));
    app_.repaint_all();
}

void ChatApp::cycle_sidebar_source_mode(int index, int delta) {
    const int local_n = sidebar_sources_.is_notebook ? static_cast<int>(sidebar_sources_.sources.size()) : 0;
    const int global_n = static_cast<int>(sidebar_sources_.global_sources.size());
    if (index < 0 || index >= local_n + global_n) {
        return;
    }
    static const char* kOrder[] = {"pin", "idx", "off"};
    const bool is_global_row = (index >= local_n);
    auto& src = is_global_row
                    ? sidebar_sources_.global_sources[static_cast<std::size_t>(index - local_n)]
                    : sidebar_sources_.sources[static_cast<std::size_t>(index)];
    int cur = 1;
    if (src.mode == "pin") {
        cur = 0;
    } else if (src.mode == "off") {
        cur = 2;
    }
    const int next = (cur + (delta >= 0 ? 1 : 2)) % 3;
    const std::string next_mode = kOrder[next];
    if (next_mode == "pin" || next_mode == "idx") {
        last_active_source_mode_[src.id] = next_mode;
    }
    src.mode = next_mode;
    if (is_global_row && sidebar_sources_.is_notebook) {
        src.overridden = true;
    }
    if (taiji_handle_ != 0) {
        const char* scope = sidebar_sources_.is_notebook ? "project" : "global";
        char* err = nullptr;
        char* res = taiji_source_set_mode_scope(taiji_handle_, const_cast<char*>(scope),
                                                const_cast<char*>(src.id.c_str()),
                                                const_cast<char*>(next_mode.c_str()), &err);
        if (res != nullptr) {
            std::free(res);
        }
        if (err != nullptr) {
            set_footer_status(std::string("Source update failed: ") + format_ui_error_inline(err));
            std::free(err);
        }
    }
    rebuild_sources_sidebar_view();
    refresh_tools_sidebar();
    if (sources_section_ != nullptr) {
        sources_section_->set_selected_index(index);
    }
    set_footer_status(src.title + " → " + (next_mode == "pin" ? "PIN" : (next_mode == "idx" ? "IDX" : "OFF")));
    app_.repaint_all();
}

void ChatApp::toggle_sidebar_source_expand(int index) {
    const int local_n = sidebar_sources_.is_notebook ? static_cast<int>(sidebar_sources_.sources.size()) : 0;
    const int global_n = static_cast<int>(sidebar_sources_.global_sources.size());
    if (index < 0 || index >= local_n + global_n) {
        return;
    }
    const std::string& id = (index >= local_n)
                                ? sidebar_sources_.global_sources[static_cast<std::size_t>(index - local_n)].id
                                : sidebar_sources_.sources[static_cast<std::size_t>(index)].id;
    if (expanded_sidebar_source_ == id) {
        expanded_sidebar_source_.clear();
    } else {
        expanded_sidebar_source_ = id;
    }
    rebuild_sources_sidebar_view();
    if (sources_section_ != nullptr) {
        sources_section_->set_selected_index(index);
    }
    app_.repaint_all();
}

void ChatApp::open_settings_sources_add(const std::string& project_root) {
    open_workspace_folder(project_root);
    open_settings_surface(SettingsModal::Surface::Project);
    if (settings_modal_ != nullptr) {
        settings_modal_->open_sources_add_for_project();
    }
}

void ChatApp::rebuild_artifacts_sidebar_view() {
    if (artifacts_section_ == nullptr) {
        return;
    }
    if (sidebar_artifacts_.artifacts.empty()) {
        artifacts_section_->set_heading_override("");
        artifacts_section_->set_header_badge("", "");
        artifacts_section_->set_active_count_override(0);
        artifacts_section_->set_total_count_override(0);
        artifacts_section_->set_rich_items({});
        if (capabilities_section_ != nullptr) {
            capabilities_section_->mark_dirty();
            capabilities_section_->mark_layout_dirty();
        }
        return;
    }
    std::vector<SidebarListItem> items;
    items.reserve(sidebar_artifacts_.artifacts.size());
    for (const auto& art : sidebar_artifacts_.artifacts) {
        SidebarListItem item;
        item.id = art.id;
        item.label = art.title.empty() ? art.id : art.title;
        item.badge_text = taiji::artifacts_ui::artifact_kind_badge(art.kind);
        item.badge_kind = taiji::artifacts_ui::artifact_badge_kind(art.kind);
        item.status_text = "v" + std::to_string(art.version);
        item.status_kind = "idle";
        item.expanded = (!expanded_sidebar_artifact_.empty() && expanded_sidebar_artifact_ == art.id);
        std::string sub = taiji::artifacts_ui::format_bytes_compact(art.size_bytes);
        if (!art.chat_id.empty()) {
            sub += " · " + art.chat_id;
        }
        if (!art.model.empty()) {
            sub += " · " + art.model;
        }
        sub += art.is_binary_media() ? "\nEnter open · o open · d remove"
                                     : "\nEnter preview · p promote · d remove";
        item.sub_text = std::move(sub);
        items.push_back(std::move(item));
    }
    const int count = static_cast<int>(items.size());
    artifacts_section_->set_heading_override("Artifacts (" + std::to_string(count) + ")");
    artifacts_section_->set_header_badge("●", "ok");
    artifacts_section_->set_active_count_override(count);
    artifacts_section_->set_total_count_override(count);
    artifacts_section_->set_rich_items(std::move(items));
    if (capabilities_section_ != nullptr) {
        capabilities_section_->mark_dirty();
        capabilities_section_->mark_layout_dirty();
    }
}

void ChatApp::apply_artifacts_sidebar_from_json(const std::string& artifacts_json) {
    sidebar_artifacts_ = taiji::artifacts_ui::parse_artifacts_list_json(artifacts_json);
    if (!expanded_sidebar_artifact_.empty()) {
        const bool exists = std::any_of(
            sidebar_artifacts_.artifacts.begin(), sidebar_artifacts_.artifacts.end(),
            [&](const auto& a) { return a.id == expanded_sidebar_artifact_; });
        if (!exists) {
            expanded_sidebar_artifact_.clear();
        }
    }
    rebuild_artifacts_sidebar_view();
}

void ChatApp::refresh_artifacts_sidebar() {
    if (artifacts_section_ == nullptr) {
        return;
    }
    if (taiji_handle_ == 0) {
        sidebar_artifacts_ = {};
        rebuild_artifacts_sidebar_view();
        return;
    }
    char* raw = taiji_artifacts_list(taiji_handle_);
    if (raw == nullptr) {
        sidebar_artifacts_ = {};
        rebuild_artifacts_sidebar_view();
        return;
    }
    const std::string json(raw);
    std::free(raw);
    apply_artifacts_sidebar_from_json(json);
}

void ChatApp::toggle_sidebar_artifact_expand(int index) {
    if (index < 0 || index >= static_cast<int>(sidebar_artifacts_.artifacts.size())) {
        return;
    }
    const std::string& id = sidebar_artifacts_.artifacts[static_cast<std::size_t>(index)].id;
    if (expanded_sidebar_artifact_ == id) {
        expanded_sidebar_artifact_.clear();
    } else {
        expanded_sidebar_artifact_ = id;
    }
    rebuild_artifacts_sidebar_view();
    if (artifacts_section_ != nullptr) {
        artifacts_section_->set_selected_index(index);
    }
    app_.repaint_all();
}

void ChatApp::open_sidebar_artifact_external(int index) {
    if (index < 0 || index >= static_cast<int>(sidebar_artifacts_.artifacts.size())) {
        return;
    }
    const auto& art = sidebar_artifacts_.artifacts[static_cast<std::size_t>(index)];
    if (art.abs_path.empty()) {
        set_footer_status("Artifact has no file path.");
        return;
    }
    const bool ok = external_opener_for_test_ ? external_opener_for_test_(art.abs_path)
                                              : taiji::external_editor::open_external_file(art.abs_path);
    if (ok) {
        set_footer_status("Opened " + (art.title.empty() ? art.id : art.title));
    } else {
        set_footer_status("Failed to open " + art.abs_path);
    }
    app_.repaint_all();
}

void ChatApp::activate_sidebar_artifact(int index) {
    if (index < 0 || index >= static_cast<int>(sidebar_artifacts_.artifacts.size())) {
        return;
    }
    const auto& art = sidebar_artifacts_.artifacts[static_cast<std::size_t>(index)];
    if (art.is_binary_media()) {
        open_sidebar_artifact_external(index);
        return;
    }
    if (artifact_preview_loader_for_test_) {
        artifact_preview_overlay_.open(artifact_preview_loader_for_test_(art.id));
        app_.repaint_all();
        return;
    }
    if (taiji_handle_ == 0) {
        return;
    }
    char* err = nullptr;
    char* raw = taiji_artifact_read_preview(taiji_handle_, const_cast<char*>(art.id.c_str()), &err);
    if (err != nullptr) {
        set_footer_status(std::string("Preview failed: ") + format_ui_error_inline(err));
        std::free(err);
        if (raw != nullptr) {
            std::free(raw);
        }
        return;
    }
    if (raw == nullptr) {
        return;
    }
    const std::string json(raw);
    std::free(raw);
    const auto p = taiji::sources_ui::parse_text_preview_json(json);
    taiji::ui::TextPreviewData data;
    data.title = p.title.empty() ? art.title : p.title;
    data.abs_path = p.abs_path.empty() ? art.abs_path : p.abs_path;
    data.meta = p.meta;
    data.content = p.content;
    data.read_only = p.read_only;
    data.truncated = p.truncated;
    data.can_promote = art.is_text();
    data.promote_id = art.id;
    data.reload_kind = "artifact";
    data.reload_id = art.id;
    artifact_preview_overlay_.open(std::move(data));
    app_.repaint_all();
}

void ChatApp::promote_artifact_by_id(const std::string& id) {
    if (id.empty() || taiji_handle_ == 0) {
        return;
    }
    char mode_buf[] = "idx";
    char* err = nullptr;
    char* raw = taiji_artifact_promote_to_source(taiji_handle_, const_cast<char*>(id.c_str()), mode_buf, &err);
    if (raw != nullptr) {
        std::free(raw);
    }
    if (err != nullptr) {
        set_footer_status(std::string("Promote failed: ") + format_ui_error_inline(err));
        std::free(err);
        app_.repaint_all();
        return;
    }
    refresh_sources_sidebar();
    refresh_tools_sidebar();
    set_footer_status("Promoted artifact '" + id + "' to Sources (IDX)");
    app_.repaint_all();
}

void ChatApp::promote_sidebar_artifact(int index) {
    if (index < 0 || index >= static_cast<int>(sidebar_artifacts_.artifacts.size())) {
        return;
    }
    const auto& art = sidebar_artifacts_.artifacts[static_cast<std::size_t>(index)];
    if (art.is_binary_media()) {
        set_footer_status("Only text artifacts can be promoted to Sources.");
        app_.repaint_all();
        return;
    }
    promote_artifact_by_id(art.id);
}

void ChatApp::remove_sidebar_artifact(int index) {
    if (index < 0 || index >= static_cast<int>(sidebar_artifacts_.artifacts.size())) {
        return;
    }
    const auto art = sidebar_artifacts_.artifacts[static_cast<std::size_t>(index)];
    if (taiji_handle_ == 0) {
        sidebar_artifacts_.artifacts.erase(sidebar_artifacts_.artifacts.begin() + index);
        rebuild_artifacts_sidebar_view();
        app_.repaint_all();
        return;
    }
    char* err = nullptr;
    const int rc = taiji_artifact_remove(taiji_handle_, const_cast<char*>(art.id.c_str()), &err);
    if (rc != 0 || err != nullptr) {
        const std::string msg = err != nullptr ? format_ui_error_inline(err) : "remove failed";
        if (err != nullptr) {
            std::free(err);
        }
        set_footer_status("Remove failed: " + msg);
        app_.repaint_all();
        return;
    }
    refresh_artifacts_sidebar();
    refresh_tools_sidebar();
    set_footer_status("Removed artifact '" + (art.title.empty() ? art.id : art.title) + "'");
    app_.repaint_all();
}

bool ChatApp::handle_sidebar_artifact_key(int index, const tuinator::KeyPress& key) {
    if (ui_key_plain_char(key, 'p') || ui_key_plain_char(key, 'P')) {
        promote_sidebar_artifact(index);
        return true;
    }
    if (ui_key_plain_char(key, 'o') || ui_key_plain_char(key, 'O')) {
        open_sidebar_artifact_external(index);
        return true;
    }
    if (key.key == tuinator::Key::Delete || ui_key_plain_char(key, 'd') || ui_key_plain_char(key, 'D')) {
        remove_sidebar_artifact(index);
        return true;
    }
    return false;
}

void ChatApp::refresh_tools_sidebar() {
    if (tools_section_ == nullptr) {
        return;
    }
    const std::string scope_id = active_sidebar_agent_id();
    if (!is_root_agent_id(scope_id) || agent_sidebar_json_for_test_.count(scope_id) > 0) {
        const std::string snap = fetch_agent_sidebar_json(scope_id);
        if (!snap.empty()) {
            apply_agent_sidebar_snapshot(scope_id, snap);
            return;
        }
        if (!is_root_agent_id(scope_id)) {
            return;
        }
    }
    std::vector<std::string> available_tools;
    if (taiji_handle_ != 0) {
        char scope_buf[] = "chat";
        if (char* raw = taiji_settings_get(taiji_handle_, scope_buf)) {
            const std::string settings_json(raw);
            std::free(raw);
            available_tools = json_string_array(json_extract_value(settings_json, "builtin_tools_available"));
        }
    }
    apply_tools_sidebar_data(available_tools, session_tool_counts_);
}

void ChatApp::cycle_tool_permission(int index, int delta) {
    if (tools_section_ == nullptr || taiji_handle_ == 0 || index < 0 ||
        index >= static_cast<int>(tools_section_->rich_items().size())) {
        return;
    }
    const SidebarListItem& item = tools_section_->rich_items()[static_cast<std::size_t>(index)];
    const std::string tool_name = item.id;
    int cur = 1; // ask
    if (item.status_kind == "ok") {
        cur = 0; // allow
    } else if (item.status_kind == "deny") {
        cur = 2; // deny
    }
    const int next = (cur + (delta >= 0 ? 1 : 2)) % 3;
    const char* effect = (next == 0) ? "allow" : (next == 1 ? "ask" : "deny");
    const char* label = (next == 0) ? "Allow" : (next == 1 ? "Ask" : "Deny");
    std::string name_buf = tool_name;
    std::string eff_buf = effect;
    if (taiji_set_tool_permission(taiji_handle_, name_buf.data(), eff_buf.data()) != 0) {
        refresh_tools_sidebar();
        tools_section_->set_selected_index(index);
        set_footer_status(tool_name + " → " + label);
        app_.repaint_all();
    }
}

std::vector<std::string> parse_bullet_item_names(const std::string& text) {
    std::vector<std::string> names;
    std::size_t pos = 0;
    while (pos < text.size()) {
        const std::size_t line_end = text.find('\n', pos);
        const std::string line = text.substr(pos, line_end == std::string::npos ? std::string::npos : line_end - pos);
        pos = line_end == std::string::npos ? text.size() : line_end + 1;
        if (line.rfind("- ", 0) != 0) {
            continue;
        }
        const std::size_t colon = line.find(':', 2);
        std::string name = line.substr(2, colon == std::string::npos ? std::string::npos : colon - 2);
        const std::size_t first = name.find_first_not_of(" \t\r");
        if (first == std::string::npos) {
            continue;
        }
        const std::size_t last = name.find_last_not_of(" \t\r");
        name = name.substr(first, last - first + 1);
        if (!name.empty() && std::find(names.begin(), names.end(), name) == names.end()) {
            names.push_back(std::move(name));
        }
    }
    return names;
}

void ChatApp::refresh_skills_sidebar() {
    if (skills_section_ == nullptr) {
        return;
    }
    const std::string scope_id = active_sidebar_agent_id();
    if (!is_root_agent_id(scope_id) || agent_sidebar_json_for_test_.count(scope_id) > 0) {
        const std::string snap = fetch_agent_sidebar_json(scope_id);
        if (!snap.empty()) {
            apply_agent_sidebar_snapshot(scope_id, snap);
            return;
        }
        if (!is_root_agent_id(scope_id)) {
            return;
        }
    }
    const std::vector<std::string> active = fetch_active_skill_names(taiji_handle_);
    std::vector<SkillsModal::Entry> entries;
    std::vector<SkillsModal::LoadError> errors;
    if (taiji_handle_ != 0) {
        char* raw = taiji_skills_catalog_json(taiji_handle_);
        if (raw != nullptr) {
            SkillsModal::parse_catalog_json(std::string(raw), entries, errors);
            std::free(raw);
        }
    }
    std::vector<SidebarListItem> rich;
    int enabled_count = 0;
    for (const SkillsModal::Entry& e : entries) {
        if (!e.disabled) {
            ++enabled_count;
        }
        SidebarListItem item;
        item.id = e.name;
        item.label = e.name;
        const bool is_active = e.active || std::find(active.begin(), active.end(), e.name) != active.end();
        if (e.disabled) {
            item.status_text = "○";
            item.status_kind = "idle";
            item.dimmed = true;
        } else if (e.pinned) {
            item.status_text = "●";
            item.status_kind = "pinned";
        } else if (is_active) {
            item.status_text = "●";
            item.status_kind = "ok";
        } else {
            item.status_text = "○";
            item.status_kind = "idle";
        }
        rich.push_back(std::move(item));
    }
    skills_section_->set_rich_items(std::move(rich));
    if (!entries.empty()) {
        int highlighted = 0;
        for (const SkillsModal::Entry& e : entries) {
            if (!e.disabled && (e.pinned || e.active || std::find(active.begin(), active.end(), e.name) != active.end())) {
                ++highlighted;
            }
        }
        (void)enabled_count;
        skills_section_->set_heading_override(
            (ui_shell("sidebar.skills").empty() ? "Skills" : ui_shell("sidebar.skills")) + " (" +
            std::to_string(highlighted) + "/" + std::to_string(entries.size()) + ")");
    } else {
        skills_section_->set_heading_override("");
    }
}

void ChatApp::refresh_todos_sidebar() {
    if (todos_panel_ == nullptr) {
        return;
    }
    const std::string scope_id = active_sidebar_agent_id();
    if (!is_root_agent_id(scope_id) || agent_sidebar_json_for_test_.count(scope_id) > 0) {
        const std::string snap = fetch_agent_sidebar_json(scope_id);
        if (!snap.empty()) {
            apply_agent_sidebar_snapshot(scope_id, snap);
            return;
        }
        if (!is_root_agent_id(scope_id)) {
            return;
        }
    }
    if (taiji_handle_ == 0) {
        todos_panel_->set_items({});
        return;
    }
    char* raw = taiji_session_todos(taiji_handle_);
    if (raw == nullptr) {
        todos_panel_->set_items({});
        return;
    }
    const std::string text = raw;
    std::free(raw);
    todos_panel_->set_items(parse_session_todos_text(text));
    request_chat_layout_refresh();
}

void ChatApp::refresh_decisions_sidebar() {
    if (decisions_section_ == nullptr) {
        return;
    }
    const std::string scope_id = active_sidebar_agent_id();
    if (!is_root_agent_id(scope_id) || agent_sidebar_json_for_test_.count(scope_id) > 0) {
        const std::string snap = fetch_agent_sidebar_json(scope_id);
        if (!snap.empty()) {
            apply_agent_sidebar_snapshot(scope_id, snap);
            return;
        }
        if (!is_root_agent_id(scope_id)) {
            return;
        }
    }
    std::vector<std::string> names;
    if (taiji_handle_ != 0) {
        char* raw = taiji_decisions_list(taiji_handle_);
        if (raw != nullptr) {
            names = parse_bullet_item_names(raw);
            std::free(raw);
        }
    }
    decisions_section_->set_items(std::move(names));
}

namespace {

struct AgentStateLine {
    std::string id;
    std::string state;
};

constexpr const char* kAgentStateSep = " · ";

std::vector<AgentStateLine> agent_state_lines(const std::string& summary) {
    std::vector<AgentStateLine> lines;
    const std::string sep = kAgentStateSep;
    std::size_t start = 0;
    while (start <= summary.size()) {
        const std::size_t end = summary.find('\n', start);
        const std::size_t line_end = end == std::string::npos ? summary.size() : end;
        const std::string line = summary.substr(start, line_end - start);
        const std::size_t split = line.find(sep);
        if (split != std::string::npos) {
            const std::string head = line.substr(0, split);
            if (head.find(": ") == std::string::npos) {
                lines.push_back({head, line.substr(split + sep.size())});
            }
        } else if (!line.empty() && line.find(": ") == std::string::npos) {
            lines.push_back({line, ""});
        }
        if (end == std::string::npos) {
            break;
        }
        start = end + 1;
    }
    return lines;
}

void add_unique_name(std::vector<std::string>& names, const std::string& name) {
    if (name.empty()) {
        return;
    }
    for (const std::string& existing : names) {
        if (existing == name) {
            return;
        }
    }
    names.push_back(name);
}

std::string shorten_agent_tool_name(const std::string& raw) {
    if (raw == "grep") {
        return "rg";
    }
    if (raw == "read_file") {
        return "read";
    }
    if (raw == "edit_file") {
        return "edit";
    }
    if (raw == "write_file") {
        return "write";
    }
    if (raw == "batch_edit") {
        return "bedit";
    }
    if (raw == "shell") {
        return "sh";
    }
    if (raw == "glob_search") {
        return "glob";
    }
    if (raw == "workspace_find") {
        return "find";
    }
    if (raw == "list_dir") {
        return "ls";
    }
    if (raw == "git_inspect") {
        return "git";
    }
    if (raw == "web_search") {
        return "web";
    }
    if (raw == "web_fetch") {
        return "fetch";
    }
    if (raw == "rag_search") {
        return "rag";
    }
    if (raw == "run_tests") {
        return "test";
    }
    if (raw == "delegate_task") {
        return "del";
    }
    if (raw == "file_outline") {
        return "outl";
    }
    if (raw == "ask_user") {
        return "ask";
    }
    if (raw.size() > 8) {
        return raw.substr(0, 8);
    }
    return raw;
}

std::pair<std::string, std::string> normalize_agent_status(const std::string& raw_status) {
    if (raw_status.rfind("tool:", 0) == 0) {
        return {"running", "TOOL:" + shorten_agent_tool_name(raw_status.substr(5))};
    }
    if (raw_status == "running" || raw_status == "thinking") {
        return {"running", "THINKING"};
    }
    if (raw_status == "waiting") {
        return {"waiting", "WAITING"};
    }
    if (raw_status == "asking") {
        return {"waiting", "ASKING"};
    }
    if (raw_status == "done") {
        return {"done", "DONE"};
    }
    if (raw_status == "error") {
        return {"error", "ERROR"};
    }
    return {"idle", "IDLE"};
}

} // namespace

void ChatApp::refresh_agents_sidebar(const std::string& settings_json) {
    publish_agent_state(settings_json);
}

void ChatApp::sync_activity_handles() {
    for (TurnView& view : turn_views_) {
        if (view.activity != nullptr) {
            view.activity->set_taiji_handle(taiji_handle_);
        }
    }
}

void ChatApp::refresh_mcp_sidebar() {
    if (mcp_list_ == nullptr) {
        return;
    }
    const std::string scope_id = active_sidebar_agent_id();
    if (!is_root_agent_id(scope_id) || agent_sidebar_json_for_test_.count(scope_id) > 0) {
        const std::string snap = fetch_agent_sidebar_json(scope_id);
        if (!snap.empty()) {
            apply_agent_sidebar_snapshot(scope_id, snap);
            return;
        }
        if (!is_root_agent_id(scope_id)) {
            return;
        }
    }

    if (taiji_handle_ == 0) {
        mcp_list_->set_servers({});
        mcp_list_->set_status_line("not connected");
        return;
    }

    const std::vector<std::string> servers = fetch_mcp_server_names(taiji_handle_);
    mcp_list_->set_servers(servers);
    if (servers.empty()) {
        mcp_list_->set_status_line("not connected");
    } else {
        mcp_list_->set_status_line("");
    }
}

void ChatApp::open_settings_modal() {
    open_settings_surface(SettingsModal::Surface::Personal);
}

void ChatApp::open_search_modal() {
    if (search_modal_ == nullptr || taiji_handle_ == 0) {
        return;
    }
    search_modal_->set_handle(taiji_handle_);
    search_modal_->open();
    app_.repaint_all();
}

void ChatApp::open_settings_surface(SettingsModal::Surface surface) {
    if (settings_modal_ == nullptr || taiji_handle_ == 0) {
        return;
    }
    settings_modal_->set_handle(taiji_handle_);
    app_.set_pointer_hover_tracking(true);
    settings_modal_->open_surface(surface);
    app_.repaint_all();
}

void ChatApp::toggle_settings_modal() {
    if (settings_modal_ == nullptr) {
        return;
    }
    if (settings_modal_->is_open()) {
        settings_modal_->close(false);
        return;
    }
    open_settings_modal();
}

void ChatApp::apply_navigation_prefs(const std::string& keybinding_style, const std::string& vim_escape_sequence,
                                     const std::string& leader_key) {
    const bool was_vim = vim_modal_enabled_;
    vim_modal_enabled_ = ui_parse_keybinding_style(keybinding_style) == UiKeybindingStyle::VimModal;
    vim_escape_sequence_ = vim_escape_sequence.empty() ? "jk" : vim_escape_sequence;
    leader_key_ = leader_key.empty() ? "Space" : leader_key;
    if (!vim_modal_enabled_) {
        input_mode_ = UiInputMode::Insert;
        focus_pane_ = UiFocusPane::Prompt;
    } else if (!was_vim && vim_modal_enabled_) {
        input_mode_ = UiInputMode::Insert;
        focus_pane_ = UiFocusPane::Prompt;
    }
    sync_navigation_chrome();
}

void ChatApp::sync_navigation_chrome() {
    ui_set_navigation_chrome(vim_modal_enabled_, focus_pane_, input_mode_);
    sync_vim_composer_intercept();
    if (status_footer_ != nullptr) {
        status_footer_->set_vim_mode_badge(vim_modal_enabled_, input_mode_);
    }
    if (session_nav_ != nullptr) {
        session_nav_->mark_dirty();
    }
    if (context_panel_ != nullptr) {
        context_panel_->mark_dirty();
    }
    if (middle_pane_ != nullptr) {
        middle_pane_->mark_dirty();
    }
}

void ChatApp::focus_pane(UiFocusPane pane) {
    focus_pane_ = pane;
    vim_escape_prefix_.clear();
    if (vim_modal_enabled_ && pane != UiFocusPane::Prompt) {
        input_mode_ = UiInputMode::Normal;
    }
    switch (pane) {
    case UiFocusPane::Prompt:
        focus_input();
        return;
    case UiFocusPane::Chat:
        if (chat_scroll_ != nullptr) {
            app_.focus_widget(chat_scroll_);
            chat_scroll_->mark_dirty();
        }
        break;
    case UiFocusPane::Projects:
        if (left_sidebar_collapsed()) {
            set_left_sidebar_collapsed(false);
        }
        if (session_nav_ != nullptr) {
            app_.focus_widget(session_nav_);
            session_nav_->mark_dirty();
        }
        break;
    case UiFocusPane::Context:
        if (right_sidebar_collapsed()) {
            set_right_sidebar_collapsed(false);
        }
        if (context_panel_ != nullptr) {
            app_.focus_widget(context_panel_);
            context_panel_->mark_dirty();
        }
        break;
    }
    sync_navigation_chrome();
    app_.repaint_all();
}

void ChatApp::enter_insert_mode() {
    if (!vim_modal_enabled_) {
        focus_input();
        return;
    }
    vim_escape_prefix_.clear();
    input_mode_ = UiInputMode::Insert;
    focus_pane_ = UiFocusPane::Prompt;
    focus_input();
    sync_navigation_chrome();
}

void ChatApp::enter_normal_mode() {
    if (!vim_modal_enabled_) {
        return;
    }
    vim_escape_prefix_.clear();
    input_mode_ = UiInputMode::Normal;
    if (focus_pane_ == UiFocusPane::Prompt) {
        focus_pane_ = UiFocusPane::Chat;
    }
    if (chat_scroll_ != nullptr) {
        app_.focus_widget(chat_scroll_);
        chat_scroll_->mark_dirty();
    }
    sync_navigation_chrome();
    app_.repaint_all();
}

bool ChatApp::prompt_allows_quick_actions() const {
    if (empty_state_ == nullptr || !empty_state_->is_visible()) {
        return false;
    }
    if (input_ != nullptr && input_->is_focused()) {
        return vim_modal_enabled_ && input_mode_ == UiInputMode::Normal;
    }
    return true;
}

void ChatApp::sync_vim_composer_intercept() {
    if (message_composer_ == nullptr) {
        return;
    }
    if (vim_modal_enabled_ && input_mode_ == UiInputMode::Insert && focus_pane_ == UiFocusPane::Prompt) {
        message_composer_->set_vim_key_intercept([this](const tuinator::KeyPress& key) {
            return handle_vim_escape_sequence(key);
        });
    } else {
        message_composer_->set_vim_key_intercept({});
    }
}

bool ChatApp::composer_blocks_vim_escape() const {
    if (message_composer_ == nullptr) {
        return false;
    }
    return message_composer_->is_composer_overlay_open() || message_composer_->is_palette_open() ||
           message_composer_->is_theme_picker_open() || message_composer_->is_actor_picker_open() ||
           message_composer_->is_model_picker_open();
}

bool ChatApp::handle_vim_escape_sequence(const tuinator::KeyPress& key) {
    if (!vim_modal_enabled_ || input_mode_ != UiInputMode::Insert || focus_pane_ != UiFocusPane::Prompt ||
        input_ == nullptr || composer_blocks_vim_escape()) {
        return false;
    }
    if (vim_escape_sequence_.empty()) {
        return false;
    }
    if (key.ctrl || key.alt || key.character < 32 || key.character > 126) {
        return false;
    }
    vim_escape_prefix_.push_back(static_cast<char>(key.character));
    if (vim_escape_sequence_.compare(0, vim_escape_prefix_.size(), vim_escape_prefix_) == 0) {
        if (vim_escape_prefix_ == vim_escape_sequence_) {
            vim_escape_prefix_.clear();
            enter_normal_mode();
            return true;
        }
        return true;
    }
    const std::string flush = vim_escape_prefix_;
    vim_escape_prefix_.clear();
    if (!flush.empty()) {
        input_->insert_pasted_text(flush);
    }
    return true;
}

bool ChatApp::left_sidebar_collapsed() const {
    return outer_split_ != nullptr && outer_split_->is_left_collapsed();
}

bool ChatApp::right_sidebar_collapsed() const {
    return chat_split_ != nullptr && chat_split_->is_sidebar_collapsed();
}

int ChatApp::expected_main_column_width() const {
    const tuinator::Size term = app_.terminal_size();
    if (term.width <= 0) {
        return main_column_ != nullptr ? main_column_->bounds().width : 0;
    }
    constexpr int kLeftRestMinCols = 29;
    constexpr int kRightMainAbsMin = 16;
    constexpr int kRightSidebarAbsMin = 12;
    constexpr int kDividerCols = 1;

    const bool left_collapsed = left_sidebar_collapsed();
    const bool right_collapsed = right_sidebar_collapsed();
    const int left_w =
        left_collapsed ? 0 : std::min(kNavSidebarCols, std::max(16, term.width - kLeftRestMinCols - kDividerCols));
    const int after_left_w = left_collapsed ? term.width : std::max(0, term.width - left_w - kDividerCols);
    if (right_collapsed) {
        return after_left_w;
    }
    const int right_hi = std::max(kRightSidebarAbsMin, after_left_w - kRightMainAbsMin - kDividerCols);
    const int right_w = std::clamp(kSidebarCols, kRightSidebarAbsMin, right_hi);
    return std::max(0, after_left_w - right_w - kDividerCols);
}

void ChatApp::set_left_sidebar_collapsed(bool collapsed) {
    if (outer_split_ == nullptr || outer_split_->is_left_collapsed() == collapsed) {
        return;
    }
    outer_split_->set_left_collapsed(collapsed);
    if (chat_header_ != nullptr) {
        chat_header_->set_left_sidebar_collapsed(collapsed);
    }
    if (collapsed && focus_pane_ == UiFocusPane::Projects) {
        focus_input();
    }
    const int next_main_w = expected_main_column_width();
    if (next_main_w > 0) {
        last_main_width_ = next_main_w;
        update_chat_wrap_widths(next_main_w);
    }
    if (chat_scroll_ != nullptr) {
        chat_scroll_->refresh_content();
        chat_scroll_->mark_layout_dirty();
    }
    if (chat_log_ != nullptr) {
        chat_log_->mark_layout_dirty();
    }
    if (input_bar_ != nullptr) {
        input_bar_->mark_layout_dirty();
    }
    if (tuinator::Widget* root = app_.root()) {
        root->mark_layout_dirty();
    }
    app_.repaint_all();
}

void ChatApp::set_right_sidebar_collapsed(bool collapsed) {
    if (chat_split_ == nullptr || chat_split_->is_sidebar_collapsed() == collapsed) {
        return;
    }
    chat_split_->set_sidebar_collapsed(collapsed);
    if (chat_header_ != nullptr) {
        chat_header_->set_right_sidebar_collapsed(collapsed);
    }
    if (collapsed && focus_pane_ == UiFocusPane::Context) {
        focus_input();
    }
    const int next_main_w = expected_main_column_width();
    if (next_main_w > 0) {
        last_main_width_ = next_main_w;
        update_chat_wrap_widths(next_main_w);
    }
    if (chat_scroll_ != nullptr) {
        chat_scroll_->refresh_content();
        chat_scroll_->mark_layout_dirty();
    }
    if (chat_log_ != nullptr) {
        chat_log_->mark_layout_dirty();
    }
    if (input_bar_ != nullptr) {
        input_bar_->mark_layout_dirty();
    }
    if (tuinator::Widget* root = app_.root()) {
        root->mark_layout_dirty();
    }
    app_.repaint_all();
}

void ChatApp::toggle_left_sidebar() {
    set_left_sidebar_collapsed(!left_sidebar_collapsed());
}

void ChatApp::toggle_right_sidebar() {
    set_right_sidebar_collapsed(!right_sidebar_collapsed());
}

bool ChatApp::handle_global_keypress(const tuinator::KeyPress& key) {
    if (ui_key_ctrl_char(key, 'h')) {
        focus_pane(UiFocusPane::Projects);
        return true;
    }
    if (ui_key_ctrl_char(key, 'l')) {
        focus_pane(UiFocusPane::Context);
        return true;
    }
    if (ui_key_ctrl_char(key, 'j')) {
        focus_pane(UiFocusPane::Prompt);
        return true;
    }
    if (ui_key_ctrl_char(key, 'k')) {
        focus_pane(UiFocusPane::Chat);
        return true;
    }
    return false;
}

void ChatApp::refresh_status_footer() {
    if (status_footer_ == nullptr) {
        return;
    }

    if (skills_modal_ != nullptr && skills_modal_->is_open()) {
        if (taiji_handle_ == 0) {
            status_footer_->set_path("");
        } else {
            char* work_dir = taiji_work_dir(taiji_handle_);
            status_footer_->set_path(work_dir != nullptr ? work_dir : "");
            if (work_dir != nullptr) {
                std::free(work_dir);
            }
        }
        if (skills_modal_->is_info_open()) {
            status_footer_->set_status("↑↓ scroll  ·  i back  ·  r reload  ·  Esc close");
        } else {
            status_footer_->set_status("↑↓ navigate  ·  Enter invoke  ·  Tab insert  ·  p pin  ·  Space toggle  ·  i info  ·  r reload  ·  Esc close");
        }
        return;
    }

    if (message_composer_ != nullptr && message_composer_->is_slash_picker_open()) {
        if (taiji_handle_ == 0) {
            status_footer_->set_path("");
        } else {
            char* work_dir = taiji_work_dir(taiji_handle_);
            status_footer_->set_path(work_dir != nullptr ? work_dir : "");
            if (work_dir != nullptr) {
                std::free(work_dir);
            }
        }
        status_footer_->set_status("↑↓ navigate  ·  Tab complete  ·  Enter run  ·  Esc close");
        return;
    }

    if (taiji_handle_ == 0) {
        status_footer_->set_path("");
        status_footer_->set_status(footer_text_);
        return;
    }

    char* work_dir = taiji_work_dir(taiji_handle_);
    const std::string path = work_dir != nullptr ? work_dir : "";
    status_footer_->set_path(path);
    std::string status = footer_text_;
    char* hud = taiji_session_hud_line(taiji_handle_);
    if (hud != nullptr && hud[0] != '\0') {
        if (!status.empty()) {
            status += "  ·  ";
        }
        status += hud;
        std::free(hud);
    }
    status_footer_->set_status(status);
    if (work_dir != nullptr) {
        std::free(work_dir);
    }
}

void ChatApp::sync_queue_junctions() {
    if (input_ == nullptr) {
        return;
    }
    const auto junctions = (queue_bar_ != nullptr) ? queue_bar_->top_border_junctions() : std::nullopt;
    if (junctions.has_value()) {
        input_->set_top_border_junctions(junctions->first, junctions->second);
    } else {
        input_->set_top_border_junctions(-1, -1);
    }
}

void ChatApp::refresh_queue_ui(bool force) {
    std::vector<ChatTurn> turns;
    std::deque<std::size_t> queue;
    bool reply_still_hidden = true;
    const bool worker_busy = is_worker_session_visible();

    {
        std::lock_guard<std::mutex> lock(state_mu_);
        turns = turns_;
        queue = job_queue_;
        if (has_active_turn_ && active_turn_index_ < turns_.size()) {
            const ChatTurn& active = turns_[active_turn_index_];
            std::string visible = active.assistant_preamble;
            if (!visible.empty() && !active.assistant.empty()) {
                visible.push_back('\n');
            }
            visible += active.assistant;
            reply_still_hidden = ActivityLog::show_generating_status(visible);
        }
    }

    std::vector<std::string> items;
    items.reserve(queue.size());
    std::optional<std::size_t> editing_pos;
    for (std::size_t i = 0; i < queue.size(); ++i) {
        const std::size_t turn_idx = queue[i];
        if (turn_idx < turns.size()) {
            if (editing_queue_turn_.has_value() && *editing_queue_turn_ == turn_idx) {
                editing_pos = items.size();
            }
            items.push_back(turns[turn_idx].user);
        }
    }
    if (editing_queue_turn_.has_value() && !editing_pos.has_value()) {
        editing_queue_turn_.reset();
    }

    if (queue_bar_ != nullptr && (force || items != last_queue_items_ || editing_pos != last_editing_queue_index_)) {
        last_queue_items_ = items;
        last_editing_queue_index_ = editing_pos;
        queue_bar_->set_items(std::move(items));
        queue_bar_->set_editing_index(editing_pos);
        sync_queue_junctions();
        request_chat_layout_refresh();
    } else {
        sync_queue_junctions();
    }

    if (question_prompt_active_ || is_current_session_compacting()) {
        return;
    }
    if (transient_footer_until_ != std::chrono::steady_clock::time_point{}) {
        if (std::chrono::steady_clock::now() < transient_footer_until_ && !worker_busy &&
            !editing_queue_turn_.has_value()) {
            set_footer_status(transient_footer_text_);
            return;
        }
        if (std::chrono::steady_clock::now() >= transient_footer_until_) {
            transient_footer_until_ = {};
            transient_footer_text_.clear();
        }
    }
    if (editing_queue_turn_.has_value()) {
        set_footer_status("Editing queued message — Enter to update, Esc to cancel");
        return;
    }

    const std::size_t waiting = queue.size();
    if (worker_busy && reply_still_hidden) {
        if (waiting > 0) {
            set_footer_status(ui_format(ui_shell("status.generating_with_queue"), "count", std::to_string(waiting)));
        } else {
            set_footer_status(ui_shell("status.generating_esc_stop"));
        }
    } else if (waiting > 0) {
        set_footer_status(ui_shell("status.enter_queues_message"));
    } else {
        set_footer_status(ui_footer_shortcuts_for_state(vim_modal_enabled_, input_mode_));
    }
}

void ChatApp::drop_front_queued() {
    drop_queued_at(0);
}

void ChatApp::drop_queued_at(std::size_t queue_index) {
    std::size_t turn_index = 0;
    bool dropped_editing = false;
    bool erased = false;
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        if (queue_index >= job_queue_.size()) {
            return;
        }
        auto it = job_queue_.begin() + static_cast<std::ptrdiff_t>(queue_index);
        turn_index = *it;
        job_queue_.erase(it);
        if (editing_queue_turn_.has_value() && *editing_queue_turn_ == turn_index) {
            dropped_editing = true;
        }
        erased = erase_turn_and_shift_indices(turns_, job_queue_, editing_queue_turn_, turn_index);
        if (erased) {
            if (active_turn_index_ > turn_index) {
                active_turn_index_.store(active_turn_index_.load() - 1);
            }
            if (worker_turn_index_ > turn_index) {
                --worker_turn_index_;
            }
            if (pending_regenerate_turn_.has_value()) {
                if (*pending_regenerate_turn_ == turn_index) {
                    pending_regenerate_turn_.reset();
                } else if (*pending_regenerate_turn_ > turn_index) {
                    --(*pending_regenerate_turn_);
                }
            }
        }
    }

    if (dropped_editing && input_ != nullptr) {
        input_->set_value("");
    }
    apply_turns_to_chat_ui();
    refresh_queue_ui(true);
    focus_input();
}

void ChatApp::clear_all_queued() {
    std::vector<std::size_t> removed;
    bool cleared_editing = false;
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        if (job_queue_.empty()) {
            return;
        }
        removed.assign(job_queue_.begin(), job_queue_.end());
        job_queue_.clear();
        if (editing_queue_turn_.has_value()) {
            editing_queue_turn_.reset();
            cleared_editing = true;
        }
        // Erase in descending index order so earlier erasures never shift later targets.
        std::sort(removed.begin(), removed.end(), std::greater<std::size_t>());
        removed.erase(std::unique(removed.begin(), removed.end()), removed.end());
        for (const std::size_t turn_index : removed) {
            if (erase_turn_and_shift_indices(turns_, job_queue_, editing_queue_turn_, turn_index)) {
                if (active_turn_index_ > turn_index) {
                    active_turn_index_.store(active_turn_index_.load() - 1);
                }
                if (worker_turn_index_ > turn_index) {
                    --worker_turn_index_;
                }
                if (pending_regenerate_turn_.has_value()) {
                    if (*pending_regenerate_turn_ == turn_index) {
                        pending_regenerate_turn_.reset();
                    } else if (*pending_regenerate_turn_ > turn_index) {
                        --(*pending_regenerate_turn_);
                    }
                }
            }
        }
    }

    if (cleared_editing && input_ != nullptr) {
        input_->set_value("");
    }
    apply_turns_to_chat_ui();
    refresh_queue_ui(true);
    focus_input();
}

void ChatApp::pop_queued_to_input(std::size_t queue_index) {
    std::size_t turn_index = 0;
    std::string text;
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        if (queue_index >= job_queue_.size()) {
            return;
        }
        turn_index = job_queue_[queue_index];
        if (turn_index >= turns_.size()) {
            return;
        }
        text = turns_[turn_index].user;
    }

    if (pending_edit_turn_.has_value()) {
        cancel_edit_turn();
    }
    editing_queue_turn_ = turn_index;
    if (input_ != nullptr) {
        input_->set_value(text);
    }
    refresh_queue_ui(true);
    set_footer_status("Editing queued message — Enter to update, Esc to cancel");
    focus_input();
}

void ChatApp::cancel_edit_queue() {
    if (!editing_queue_turn_.has_value()) {
        return;
    }
    editing_queue_turn_.reset();
    if (input_ != nullptr) {
        input_->set_value("");
    }
    refresh_queue_ui(true);
    pump_worker();
    focus_input();
}

void ChatApp::send_queued_now(std::size_t queue_index) {
    bool sent_editing = false;
    std::string edited_text;
    if (input_ != nullptr) {
        edited_text = input_->value();
        const auto begin = edited_text.find_first_not_of(" \t\n\r");
        if (begin == std::string::npos) {
            edited_text.clear();
        } else {
            const auto end = edited_text.find_last_not_of(" \t\n\r");
            edited_text = edited_text.substr(begin, end - begin + 1);
        }
    }
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        if (queue_index >= job_queue_.size()) {
            return;
        }
        const std::size_t turn_index = job_queue_[queue_index];
        if (editing_queue_turn_.has_value() && *editing_queue_turn_ == turn_index) {
            editing_queue_turn_.reset();
            sent_editing = true;
            if (!edited_text.empty() && turn_index < turns_.size()) {
                turns_[turn_index].user = edited_text;
            }
        }
        if (queue_index > 0) {
            auto it = job_queue_.begin() + static_cast<std::ptrdiff_t>(queue_index);
            job_queue_.erase(it);
            job_queue_.push_front(turn_index);
        }
    }

    if (sent_editing && input_ != nullptr) {
        input_->set_value("");
    }
    refresh_queue_ui(true);
    promote_front_queued();
}

void ChatApp::promote_front_queued() {
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        if (job_queue_.empty()) {
            return;
        }
    }

    // Cancel first so the blocked question returns on the run context, then
    // dismiss the prompt. The queued message starts when that run finishes.
    if ((worker_busy_ || is_current_session_compacting()) && taiji_handle_ != 0) {
        taiji_cancel(taiji_handle_);
    }
    if (question_prompt_active_) {
        const std::string request_id = question_request_id_;
        reject_question_prompt(request_id);
    }
    if (worker_busy_ || is_current_session_compacting()) {
        return;
    }

    pump_worker();
}

void ChatApp::toggle_turn_error_details(std::size_t turn_index) {
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        if (turn_index >= turns_.size() || turns_[turn_index].terminal_raw_error.empty()) {
            return;
        }
        turns_[turn_index].terminal_details_expanded = !turns_[turn_index].terminal_details_expanded;
    }
    refresh_turn_view(turn_index);
    request_chat_layout_refresh();
}

bool ChatApp::toggle_last_error_details() {
    std::optional<std::size_t> target;
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        for (std::size_t i = turns_.size(); i > 0; --i) {
            if (!turns_[i - 1].terminal_raw_error.empty()) {
                target = i - 1;
                break;
            }
        }
    }
    if (target.has_value()) {
        toggle_turn_error_details(*target);
        return true;
    }
    return false;
}

void ChatApp::copy_turn_user(std::size_t turn_index) {
    std::string text;
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        if (turn_index >= turns_.size()) {
            return;
        }
        text = turns_[turn_index].user;
    }
    if (text.empty()) {
        return;
    }
    tuinator::clipboard::set(text);
    const std::string copied = ui_shell("status.message_copied");
    set_footer_status(copied.empty() ? "Message copied" : copied);
}

void ChatApp::cancel_edit_turn() {
    if (!pending_edit_turn_.has_value()) {
        return;
    }
    pending_edit_turn_ = std::nullopt;
    if (input_ != nullptr) {
        input_->set_value("");
    }
    refresh_user_edit_highlights();
    refresh_queue_ui(false);
    app_.repaint_all();
}

void ChatApp::begin_edit_turn(std::size_t turn_index) {
    std::string user_text;
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        if (turn_index >= turns_.size()) {
            return;
        }
        const ChatTurn& turn = turns_[turn_index];
        if (turn.user.empty() || turn.status == TurnStatus::Queued || turn.user_kind == "compact") {
            return;
        }
        user_text = turn.user;
    }

    if (worker_busy_) {
        set_footer_status(ui_shell("status.wait_before_edit"));
        return;
    }

    if (pending_edit_turn_.has_value() && *pending_edit_turn_ != turn_index) {
        cancel_edit_turn();
    }

    pending_edit_turn_ = turn_index;
    if (input_ != nullptr) {
        input_->set_value(user_text);
    }
    refresh_user_edit_highlights();
    const std::string hint = ui_shell("status.editing_message");
    set_footer_status(hint.empty() ? "Editing message — Enter to resend" : hint);
    focus_input();
}

void ChatApp::refresh_user_edit_highlights() {
    const std::optional<std::size_t> editing = pending_edit_turn_;
    for (std::size_t i = 0; i < turn_views_.size(); ++i) {
        if (turn_views_[i].user == nullptr) {
            continue;
        }
        turn_views_[i].user->set_edit_highlight(editing.has_value() && *editing == i);
    }
    app_.invalidate();
}

void ChatApp::copy_turn_response(std::size_t turn_index) {
    std::string text;
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        if (turn_index >= turns_.size()) {
            return;
        }
        text = combined_assistant_text(turns_[turn_index].assistant_preamble, turns_[turn_index].assistant);
    }
    if (text.empty()) {
        return;
    }
    tuinator::clipboard::set(text);
    set_footer_status(ui_shell("status.response_copied"));
}

void ChatApp::sync_tts_speaking_indicators() {
    for (std::size_t i = 0; i < turn_views_.size(); ++i) {
        if (turn_views_[i].metrics == nullptr) {
            continue;
        }
        const std::string key = "turn:" + std::to_string(i);
        turn_views_[i].metrics->set_speaking(!tts_speaking_key_.empty() && tts_speaking_key_ == key);
    }
}

void ChatApp::speak_turn_response(std::size_t turn_index) {
    if (!tts_enabled_) {
        set_footer_status("Text-to-speech is disabled in Settings → Audio");
        return;
    }
    if (tts_busy_ || taiji_handle_ == 0) {
        return;
    }
    std::string text;
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        if (turn_index >= turns_.size()) {
            return;
        }
        text = combined_assistant_text(turns_[turn_index].assistant_preamble, turns_[turn_index].assistant);
    }
    if (text.empty()) {
        return;
    }
    const std::string key = "turn:" + std::to_string(turn_index);
    const bool stopping = (tts_speaking_key_ == key);
    if (tts_thread_.joinable()) {
        tts_thread_.join();
    }
    tts_busy_ = true;
    set_footer_status(stopping ? "Stopping speech…" : "Preparing speech…");
    const std::uint64_t handle = taiji_handle_;
    tts_thread_ = std::thread([this, handle, text, key]() {
        char* raw = taiji_tts_speak(handle, const_cast<char*>(text.c_str()), const_cast<char*>(key.c_str()));
        PendingTtsUpdate update{};
        if (raw != nullptr) {
            const std::string payload(raw);
            std::free(raw);
            update.speaking = json_extract_bool(payload, "speaking");
            update.key = json_extract_string(payload, "key");
            update.error = json_extract_string(payload, "error");
        } else {
            update.error = "text-to-speech failed";
        }
        {
            std::lock_guard<std::mutex> lock(state_mu_);
            pending_tts_ = std::move(update);
            has_pending_tts_ = true;
        }
        tts_busy_ = false;
    });
}

void ChatApp::step_turn_version(std::size_t turn_index, int delta) {
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        if (turn_index >= turns_.size()) {
            return;
        }
        ChatTurn& turn = turns_[turn_index];
        if (turn.versions.empty()) {
            return;
        }

        const std::size_t next =
            static_cast<std::size_t>(static_cast<int>(turn.active_version) + delta);
        if (next >= turn.versions.size()) {
            return;
        }
        turn.active_version = next;
        turn.assistant_preamble.clear();
        turn.assistant = turn.versions[turn.active_version];
    }

    refresh_turn_view(turn_index);
    flush_chat_layout(false);
}

void ChatApp::truncate_turns_after(std::size_t turn_index) {
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        if (turn_index >= turns_.size()) {
            return;
        }
    }

    if (taiji_handle_ != 0) {
        taiji_session_truncate_after_turn(taiji_handle_, static_cast<int32_t>(turn_index));
    }

    {
        std::lock_guard<std::mutex> lock(state_mu_);
        if (turn_index + 1 < turns_.size()) {
            turns_.resize(turn_index + 1);
        }
        std::deque<std::size_t> kept_queue;
        for (const std::size_t idx : job_queue_) {
            if (idx < turn_index) {
                kept_queue.push_back(idx);
            }
        }
        job_queue_ = std::move(kept_queue);
    }

    for (std::size_t idx = turn_index + 1; idx < turn_views_.size(); ++idx) {
        clear_turn_view(idx);
    }
    refresh_chat_log();
    refresh_queue_ui(true);
    sync_empty_state();
    refresh_context_sidebar();
    refresh_skills_sidebar();
}

void ChatApp::start_regenerate(std::size_t turn_index, const std::string* override_user) {
    std::string goal;
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        if (turn_index >= turns_.size()) {
            return;
        }
        ChatTurn& turn = turns_[turn_index];
        if (turn.user.empty()) {
            return;
        }
        goal = override_user != nullptr ? *override_user : turn.user;
    }

    truncate_turns_after(turn_index);

    {
        std::lock_guard<std::mutex> lock(state_mu_);
        if (turn_index >= turns_.size()) {
            return;
        }
        ChatTurn& turn = turns_[turn_index];
        if (override_user != nullptr) {
            turn.user = *override_user;
            turn.user_sent_at = message_time_now_iso_utc();
            turn.user_time_label = format_message_time_label(turn.user_sent_at, message_time_clock_);
        }

        if (turn.status == TurnStatus::Done) {
            const std::string full = combined_assistant_text(turn.assistant_preamble, turn.assistant);
            if (!full.empty() && turn.versions.empty()) {
                turn.versions.push_back(full);
                turn.active_version = 0;
            }
        }

        turn.assistant_preamble.clear();
        turn.assistant.clear();
        turn.assistant_author_label.clear();
        turn.metrics = {};
    }

    if (turn_index < turn_views_.size()) {
        TurnView& view = turn_views_[turn_index];
        if (view.activity != nullptr) {
            view.activity->clear();
        }
        if (view.assistant_lead != nullptr) {
            view.assistant_lead->clear();
        }
    }

    refresh_turn_view(turn_index);
    flush_chat_layout(false);

    run_job(turn_index, goal);
}

void ChatApp::branch_turn(std::size_t turn_index, const std::string& custom_name) {
    if (taiji_handle_ == 0) {
        return;
    }
    if (worker_busy_) {
        set_footer_status(ui_shell("status.wait_before_branch"));
        return;
    }
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        if (turn_index >= turns_.size()) {
            return;
        }
        const ChatTurn& turn = turns_[turn_index];
        if (turn.user.empty() || turn.status == TurnStatus::Queued) {
            return;
        }
    }

    int32_t through_turn = static_cast<int32_t>(turn_index);
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        if (!turns_.empty() && turn_index == turns_.size() - 1) {
            through_turn = -1;
        }
    }

    char* error = nullptr;
    if (taiji_session_branch(taiji_handle_, through_turn, &error) == 0) {
        const std::string msg =
            error != nullptr ? ui_shell("status.branch_failed_prefix") + error : ui_shell("status.branch_failed");
        if (error != nullptr) {
            std::free(error);
        }
        transient_footer_text_ = msg;
        transient_footer_until_ = std::chrono::steady_clock::now() + std::chrono::seconds(4);
        set_footer_status(msg);
        return;
    }
    if (error != nullptr) {
        std::free(error);
    }

    std::string rename_error;
    const std::size_t name_beg = custom_name.find_first_not_of(" \t\r\n");
    if (name_beg != std::string::npos) {
        const std::size_t name_end = custom_name.find_last_not_of(" \t\r\n");
        const std::string trimmed_name = custom_name.substr(name_beg, name_end - name_beg + 1);
        char* name_err = nullptr;
        if (taiji_session_set_name(taiji_handle_, const_cast<char*>(trimmed_name.c_str()), &name_err) == 0) {
            if (name_err != nullptr) {
                rename_error = format_ui_error_inline(name_err);
                std::free(name_err);
            }
        } else if (name_err != nullptr) {
            std::free(name_err);
        }
    }

    close_agent_transcript_for_session_switch();
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        turns_.clear();
        job_queue_.clear();
    }
    for (std::size_t idx = 0; idx < turn_views_.size(); ++idx) {
        clear_turn_view(idx);
    }

    reload_turns_from_backend();
    refresh_chat_header();
    refresh_session_sidebar();
    refresh_session_nav();
    refresh_context_sidebar();
    refresh_repos_sidebar();
    refresh_mcp_sidebar();
    refresh_skills_sidebar();
    refresh_status_footer();
    sync_empty_state();
    flush_chat_layout(true);
    transient_footer_text_ = rename_error.empty() ? ui_shell("status.branched") : rename_error;
    transient_footer_until_ = std::chrono::steady_clock::now() + std::chrono::seconds(4);
    set_footer_status(transient_footer_text_);
    focus_input();
}

void ChatApp::redo_turn(std::size_t turn_index) {
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        if (turn_index >= turns_.size()) {
            return;
        }
        const ChatTurn& turn = turns_[turn_index];
        if (turn.user.empty() || turn.status == TurnStatus::Queued) {
            return;
        }
    }

    if (worker_busy_) {
        pending_regenerate_turn_ = turn_index;
        taiji_cancel(taiji_handle_);
        return;
    }

    start_regenerate(turn_index);
}

bool ChatApp::ui_needs_animation_frame() const {
    if (empty_state_ != nullptr && empty_state_->is_visible()) {
        return true;
    }
    if (input_ != nullptr && input_->chrome_animating()) {
        return true;
    }
    if (stt_recording_ || call_active_ || !compacting_sessions_.empty()) {
        return true;
    }
    if (input_ != nullptr && input_->needs_caret_animation()) {
        return true;
    }
    if (mcp_list_ != nullptr && mcp_list_->has_active_animation()) {
        return true;
    }
    if (session_nav_ != nullptr && session_nav_->needs_animation_tick()) {
        return true;
    }
    if (chat_header_ != nullptr && chat_header_->needs_animation_tick()) {
        return true;
    }
    for (const TurnView& view : turn_views_) {
        if (view.thinking != nullptr && view.thinking->active()) {
            return true;
        }
        if (view.activity != nullptr && view.activity->needs_animation_tick()) {
            return true;
        }
        if (view.assistant != nullptr && view.assistant->has_stream_animation()) {
            return true;
        }
        if (view.assistant_lead != nullptr && view.assistant_lead->has_stream_animation()) {
            return true;
        }
    }
    return false;
}

void ChatApp::update_turn_action_hovers() {
    const std::optional<tuinator::Point> pointer = app_.pointer_position();
    const std::optional<tuinator::Point> content =
        pointer.has_value() ? terminal_to_chat_content(chat_scroll_, *pointer) : std::nullopt;

    bool hover_paint_changed = false;
    for (TurnView& view : turn_views_) {
        if (view.metrics != nullptr) {
            bool hover = false;
            if (content.has_value()) {
                hover = content_point_over_widget(view.metrics, *content) ||
                        content_point_over_widget(view.assistant, *content) ||
                        content_point_over_widget(view.assistant_lead, *content);
            }
            if (view.metrics->set_actions_hover(hover)) {
                hover_paint_changed = true;
            }
        }
        if (view.user_actions != nullptr) {
            bool hover = false;
            if (content.has_value()) {
                hover = content_point_over_widget(view.user_actions, *content) ||
                        content_point_over_widget(view.user, *content);
            }
            if (view.user_actions->set_actions_hover(hover)) {
                hover_paint_changed = true;
            }
        }
        if (view.activity != nullptr) {
            if (content.has_value() && content_point_over_widget(view.activity, *content)) {
                if (view.activity->update_header_hover_at_content_point(*content)) {
                    hover_paint_changed = true;
                }
            } else if (view.activity->clear_header_hover()) {
                hover_paint_changed = true;
            }
        }
    }
    if (hover_paint_changed) {
        app_.invalidate();
    }
}

void ChatApp::tick_ui_animations() {
    update_turn_action_hovers();
    if (message_composer_ != nullptr) {
        message_composer_->tick(kPollIntervalMs);
    }
    const bool current_compacting = is_current_session_compacting();
    if (input_ != nullptr) {
        input_->set_chrome_busy((worker_busy_.load() && has_active_turn_.load()) || current_compacting);
        if (message_composer_ == nullptr) {
            input_->tick_chrome(kPollIntervalMs);
        }
    }
    if (!compacting_sessions_.empty()) {
        for (auto& [sid, cstate] : compacting_sessions_) {
            (void)sid;
            cstate.anim_ms = (cstate.anim_ms + kPollIntervalMs) % 60000;
        }
    }
    sync_compact_live_divider();
    if (context_panel_ != nullptr) {
        context_panel_->tick(kPollIntervalMs);
    }
    if (chat_header_ != nullptr) {
        chat_header_->tick_persona_pulse(kPollIntervalMs);
    }
    if (session_nav_ != nullptr) {
        session_nav_->tick_animations(kPollIntervalMs);
    }
    if (mcp_list_ != nullptr) {
        mcp_list_->tick(kPollIntervalMs);
    }
    if (agents_section_ != nullptr && agents_section_->has_running_item()) {
        agents_section_->tick(kPollIntervalMs);
    }
    if (empty_state_ != nullptr && empty_state_->is_visible()) {
        empty_state_->tick(kPollIntervalMs);
    }
    for (auto& view : turn_views_) {
        if (view.thinking != nullptr && view.thinking->active()) {
            view.thinking->tick(kPollIntervalMs);
        }
        if (view.activity != nullptr && view.activity->needs_animation_tick()) {
            view.activity->tick(kPollIntervalMs);
        }
        if (view.assistant != nullptr) {
            view.assistant->tick_stream_glow(kPollIntervalMs);
        }
        if (view.assistant_lead != nullptr) {
            view.assistant_lead->tick_stream_glow(kPollIntervalMs);
        }
    }
}

void ChatApp::ensure_turn_widgets(std::size_t count) {
    if (chat_log_ == nullptr) {
        return;
    }

    while (turn_views_.size() < count) {
        tuinator::Style user_style;
        user_style.foreground_rgb = ui_user_bubble();
        auto user = std::make_unique<ChatMessage>("", user_style, ChatMessage::Align::Left,
                                                  ChatMessage::Variant::UserPrompt);
        user->set_on_compact_toggle([this](bool) {
            request_chat_layout_refresh();
            flush_chat_layout(false);
        });
        auto thinking = std::make_unique<ThinkingIndicator>(thinking_style_, thinking_style_);
        tuinator::MarkdownViewOptions assistant_options;
        assistant_options.styles = ui_chat_markdown_styles(theme_);
        auto assistant_lead = std::make_unique<AssistantMarkdown>(assistant_options);
        auto activity = std::make_unique<ActivityLog>(thinking_style_, theme_.muted);
        activity->set_taiji_handle(taiji_handle_);
        activity->set_trace_mode(ui_activity_trace_mode());
        activity->set_file_diff_layout(ui_file_diff_layout());
        activity->set_layout_row_gap(ui_activity_spacing_lines());
        activity->set_on_open_subagent([this](const std::string& sub_id) {
            open_agent_view(sub_id);
        });
        auto assistant = std::make_unique<AssistantMarkdown>(assistant_options);

        const std::size_t index = turn_views_.size();
        auto user_actions = std::make_unique<UserTurnActionsNote>(theme_, [this, index](UserTurnActionsNote::Action action) {
            switch (action) {
            case UserTurnActionsNote::Action::Edit:
                begin_edit_turn(index);
                break;
            case UserTurnActionsNote::Action::Copy:
                copy_turn_user(index);
                break;
            }
        });

        auto metrics = std::make_unique<TurnMetricsNote>(theme_, [this, index](TurnMetricsNote::Action action) {
            switch (action) {
            case TurnMetricsNote::Action::Speak:
                speak_turn_response(index);
                break;
            case TurnMetricsNote::Action::Redo:
                redo_turn(index);
                break;
            case TurnMetricsNote::Action::Copy:
                copy_turn_response(index);
                break;
            case TurnMetricsNote::Action::Branch:
                branch_turn(index);
                break;
            case TurnMetricsNote::Action::PrevVersion:
                step_turn_version(index, -1);
                break;
            case TurnMetricsNote::Action::NextVersion:
                step_turn_version(index, 1);
                break;
            }
        });

        auto block = std::make_unique<MainPanelVBox>(
            tuinator::BoxOptions{.gap = ui_message_spacing_lines(), .padding = 0});
        auto response = std::make_unique<MainPanelVBox>(tuinator::BoxOptions{.gap = 1, .padding = 0});

        TurnView view{
            .block = block.get(),
            .user = user.get(),
            .thinking = thinking.get(),
            .assistant_lead = assistant_lead.get(),
            .activity = activity.get(),
            .assistant = assistant.get(),
            .metrics = metrics.get(),
            .user_actions = user_actions.get(),
        };
        turn_views_.push_back(view);

        auto user_column = std::make_unique<MainPanelVBox>(tuinator::BoxOptions{.gap = 0, .padding = 0});
        user_column->add_child(std::move(user));
        user_column->add_child(std::move(user_actions));

        // Activity (route, skill search, tools) before the thinking spinner so
        // deterministic prefetch steps appear above "Thinking…" while the LLM runs.
        response->add_child(std::move(activity));
        response->add_child(std::move(thinking));
        response->add_child(std::move(assistant_lead));
        auto assistant_with_metrics =
            std::make_unique<MainPanelVBox>(tuinator::BoxOptions{.gap = 0, .padding = 0});
        assistant_with_metrics->add_child(std::move(assistant));
        assistant_with_metrics->add_child(std::move(metrics));
        response->add_child(std::move(assistant_with_metrics));
        block->add_child(std::move(user_column));
        block->add_child(std::move(response));
        chat_log_->add_child(std::move(block));
    }
}

void ChatApp::sync_turn_view(std::size_t index, const ChatTurn& turn, bool worker_busy, bool has_active_turn,
                             std::size_t active_turn) {
    if (index >= turn_views_.size()) {
        return;
    }

    TurnView& view = turn_views_[index];
    apply_assistant_author_labels(view, turn);

    if (turn.status == TurnStatus::Cancelled) {
        const SplitResumeQuestion split_cancel = split_resume_question_prompt(turn.user);
        view.user->set_compact_summary(false);
        view.user->set_author_label("");
        view.user->set_text(split_cancel.user_text);
        tuinator::Style user_style;
        user_style.foreground_rgb = ui_user_bubble();
        view.user->set_style(user_style);
        view.user->set_time_label(user_time_label_for_turn(turn));
        view.thinking->set_active(false);
        const std::string cancel_note =
            turn.terminal_note.empty() ? "⊘ Canceled before response" : turn.terminal_note;
        const bool show_in_tree =
            view.activity != nullptr && ui_activity_trace_mode() != ActivityTraceMode::Ignore;
        if (view.activity != nullptr) {
            if (show_in_tree) {
                std::string title = assistant_author_label_for_turn(turn);
                if (title.empty()) {
                    title = std::string(kNfModel) + " Taiji";
                }
                view.activity->set_pipeline_title(title);
            } else {
                view.activity->set_pipeline_title("");
            }
            view.activity->finish_all();
            view.activity->set_generating_tail(false, "");
            view.activity->set_terminal_tail(show_in_tree ? cancel_note : "", UiErrorSeverity::Info);
        }
        if (view.assistant_lead != nullptr && !turn.assistant_preamble.empty()) {
            view.assistant_lead->sync_from(turn.assistant_preamble, false);
        } else if (view.assistant_lead != nullptr) {
            view.assistant_lead->clear();
        }
        if (view.assistant != nullptr && !turn.assistant.empty()) {
            view.assistant->sync_from(turn.assistant, false);
        } else if (view.assistant != nullptr) {
            view.assistant->clear();
        }
        if (view.metrics != nullptr) {
            view.metrics->clear();
            if (!show_in_tree) {
                view.metrics->set_status_note(cancel_note, UiErrorSeverity::Info);
            }
        }
        if (view.user_actions != nullptr) {
            view.user_actions->clear();
        }
        return;
    }

    if (turn.status == TurnStatus::Queued) {
        // Queued prompts are shown only in QueueStatusBar (» preview) until they run.
        view.user->set_compact_summary(false);
        view.user->clear_compact_meta();
        view.user->set_author_label("");
        view.user->set_text("");
    } else {
        const bool compact = turn.user_kind == "compact";
        const SplitResumeQuestion split_q =
            compact ? SplitResumeQuestion{.user_text = turn.user} : split_resume_question_prompt(turn.user);
        view.user->set_compact_summary(compact);
        if (compact && turn.has_compact_stats) {
            view.user->set_compact_meta(ChatMessage::CompactMeta{
                .active = true,
                .running = false,
                .tokens_before = turn.compact_tokens_before,
                .tokens_after = turn.compact_tokens_after,
                .duration_ms = turn.compact_duration_ms,
            });
            view.user->set_author_label("");
        } else {
            view.user->clear_compact_meta();
            view.user->set_author_label(compact ? (turn.compact_label.empty() ? "✦ Context compacted" : turn.compact_label) : "");
        }
        view.user->set_text(split_q.user_text);
        tuinator::Style user_style;
        user_style.foreground_rgb = ui_user_bubble();
        view.user->set_style(user_style);
        view.user->set_time_label(compact ? "" : user_time_label_for_turn(turn));
    }

    if (view.user_actions != nullptr) {
        const bool can_act =
            turn.status == TurnStatus::Done && !turn.user.empty() && turn.user_kind != "compact";
        const bool show = can_act && taiji_turn_metrics_show_actions(taiji_handle_) != 0;
        if (!show) {
            view.user_actions->clear();
        } else {
            view.user_actions->set_actions_visible(true);
        }
    }

    const bool is_active_turn =
        turn.status == TurnStatus::Running && worker_busy && has_active_turn && active_turn == index;
    const bool waiting_for_user = question_prompt_active_ && is_active_turn;
    const bool activity_running =
        view.activity != nullptr && view.activity->has_running() && !waiting_for_user;
    const bool tools_started = view.activity != nullptr && view.activity->has_entries();
    const bool generating = is_active_turn && !activity_running && !waiting_for_user;
    std::string visible_reply = turn.assistant_preamble;
    if (!visible_reply.empty() && !turn.assistant.empty()) {
        visible_reply.push_back('\n');
    }
    visible_reply += turn.assistant;
    const bool show_generating = ActivityLog::show_generating_status(visible_reply);
    const bool waiting_for_model = generating && show_generating;
    // After tools finished, hide the spinner until answer tokens arrive — Route/List
    // already show progress; "Thinking" was misleading for nothink models.
    // Once the reply itself is on screen, drop the generating chrome too.
    const bool show_wait_spinner = waiting_for_model && !tools_started;
    const bool showing_indicator = is_active_turn && !waiting_for_user &&
                                   (activity_running || show_wait_spinner);
    const bool use_activity_tail =
        tools_started && generating && show_generating && is_active_turn && !waiting_for_user;
    view.thinking->set_active(showing_indicator && !tools_started);
    if (showing_indicator && !tools_started) {
        if (activity_running) {
            view.thinking->set_label(view.activity->running_label());
        } else if (waiting_for_model) {
            const std::string working = ui_shell("activity.working");
            view.thinking->set_label(working.empty() ? "Working…" : working);
        }
    }

    const SplitResumeQuestion split_q_for_tree =
        turn.user_kind == "compact" ? SplitResumeQuestion{} : split_resume_question_prompt(turn.user);
    std::string effective_tree_note =
        !turn.terminal_note.empty() ? turn.terminal_note : split_q_for_tree.qa_note;
    if (effective_tree_note.rfind("? ", 0) == 0) {
        effective_tree_note.replace(0, 2, "Question ");
    }
    for (std::size_t pos = effective_tree_note.find("\n? "); pos != std::string::npos;
         pos = effective_tree_note.find("\n? ", pos + 10)) {
        effective_tree_note.replace(pos, 3, "\nQuestion ");
    }
    const bool is_question_note =
        effective_tree_note.rfind("Question ", 0) == 0 && turn.terminal_raw_error.empty();
    const bool activity_has_question = view.activity != nullptr && view.activity->has_question_entry();
    const bool question_note_in_tree =
        is_question_note && !activity_has_question &&
        (turn.status == TurnStatus::Done || !use_activity_tail);
    const bool question_note_handled =
        question_note_in_tree || (is_question_note && activity_has_question);

    if (view.activity != nullptr) {
        if (tools_started || activity_running || question_note_in_tree) {
            std::string title = assistant_author_label_for_turn(turn);
            if (title.empty()) {
                title = std::string(kNfModel) + " Taiji";
            }
            view.activity->set_pipeline_title(title);
        } else {
            view.activity->set_pipeline_title("");
        }
        const std::string generating_label = ui_shell("activity.generating_response");
        const bool put_note_in_tree =
            question_note_in_tree ||
            (turn.status == TurnStatus::Done && tools_started &&
             turn.assistant.empty() && turn.assistant_preamble.empty() &&
             !turn.terminal_note.empty() && turn.terminal_raw_error.empty());
        view.activity->set_terminal_tail(put_note_in_tree ? effective_tree_note : "", turn.terminal_severity);
        view.activity->set_generating_tail(use_activity_tail && !put_note_in_tree,
                                           generating_label.empty() ? "Generating response…" : generating_label);
    }

    if (turn.status == TurnStatus::Queued) {
        if (view.activity != nullptr) {
            view.activity->clear();
        }
        if (view.assistant_lead != nullptr) {
            view.assistant_lead->clear();
        }
        view.assistant->clear();
        if (view.metrics != nullptr) {
            view.metrics->clear();
        }
        if (view.user_actions != nullptr) {
            view.user_actions->clear();
        }
        return;
    }

    const bool split_turn = !turn.assistant_preamble.empty();
    const bool inline_activity_trace = ui_activity_trace_mode() == ActivityTraceMode::Inline;
    std::string lead_text;
    std::string followup_text;
    if (inline_activity_trace && tools_started) {
        lead_text = combined_assistant_text(turn.assistant_preamble, turn.assistant);
    } else if (split_turn) {
        lead_text = turn.assistant_preamble;
        followup_text = turn.assistant;
    } else if (tools_started) {
        // Text that streamed before tool events were shown belongs below tool activity.
        followup_text = turn.assistant;
    } else {
        lead_text = turn.assistant;
    }

    if (view.assistant_lead != nullptr) {
        if (!lead_text.empty()) {
            view.assistant_lead->sync_from(lead_text, false);
        } else if (!view.assistant_lead->is_empty()) {
            view.assistant_lead->clear();
        }
    }

    if (waiting_for_model) {
        if (view.metrics != nullptr) {
            view.metrics->clear();
        }
        return;
    }

    if (view.assistant != nullptr) {
        if (!followup_text.empty()) {
            view.assistant->sync_from(followup_text, false);
        } else if (!view.assistant->is_empty()) {
            view.assistant->clear();
        }
    }
    if (view.metrics != nullptr) {
        const std::string full_text = combined_assistant_text(turn.assistant_preamble, turn.assistant);
        const std::size_t version_count =
            turn.versions.empty() ? (full_text.empty() ? 0 : 1) : turn.versions.size();
        const bool turn_actions = turn.status == TurnStatus::Done && !full_text.empty();
        const bool show_actions = turn_actions && taiji_turn_metrics_show_actions(taiji_handle_) != 0;
        std::string note;
        std::string agent_label;
        std::string model_label;
        build_turn_metrics_display(turn, show_actions, version_count, note, agent_label, model_label);
        const bool note_in_tree =
            question_note_handled ||
            (turn.status == TurnStatus::Done && tools_started &&
             turn.assistant.empty() && turn.assistant_preamble.empty() &&
             !turn.terminal_note.empty() && turn.terminal_raw_error.empty());
        if (!show_actions && note.empty() && agent_label.empty() && model_label.empty() &&
            (note_in_tree || (turn.terminal_note.empty() && turn.terminal_raw_error.empty()))) {
            view.metrics->clear();
        } else {
            view.metrics->set_content(note, show_actions, turn.active_version, version_count,
                                      std::move(agent_label), std::move(model_label));
            if (!note_in_tree && (!turn.terminal_note.empty() || !turn.terminal_raw_error.empty())) {
                std::function<void()> toggle_cb;
                if (!turn.terminal_raw_error.empty()) {
                    toggle_cb = [this, index]() { toggle_turn_error_details(index); };
                }
                view.metrics->set_status_note(turn.terminal_note, turn.terminal_severity,
                                              turn.terminal_raw_error, turn.terminal_details_expanded,
                                              std::move(toggle_cb));
            } else {
                view.metrics->set_status_note("", UiErrorSeverity::Info);
            }
        }
    }
    refresh_user_edit_highlights();
}

void ChatApp::build_turn_metrics_display(const ChatTurn& turn, bool show_actions, std::size_t version_count,
                                         std::string& out_note, std::string& out_agent,
                                         std::string& out_model) const {
    const TurnMetricsInput metrics_input{
        turn.metrics.valid,
        turn.metrics.total_duration_ms,
        turn.metrics.wait_duration_ms,
        turn.metrics.thinking_duration_ms,
        turn.metrics.generation_duration_ms,
        turn.metrics.output_tokens,
        turn.metrics.input_tokens,
        turn.metrics.estimated_cost_usd,
        turn.metrics.tokens_per_sec,
        turn.metrics.had_thinking,
        turn.metrics.tool_calls,
        turn.metrics.tool_duration_ms,
        turn.metrics.steps,
        turn.metrics.context_tokens,
        turn.metrics.context_window,
        turn.metrics.context_used_pct,
    };
    int stats_width = 48;
    if (main_column_ != nullptr && main_column_->bounds().width > 0) {
        const ChatStreamLayout column = chat_stream_layout_for_panel(main_column_->bounds().width);
        stats_width = std::max(16, column.content_width -
                                        TurnMetricsNote::reserved_right_width(show_actions, version_count));
    }
    out_note = format_turn_metrics_line(taiji_handle_, metrics_input, stats_width);
    out_agent.clear();
    out_model.clear();
    if (turn.status == TurnStatus::Done && !out_note.empty()) {
        const std::string& raw_author = turn.assistant_author_label;
        const std::size_t lp = raw_author.find(" (");
        const std::size_t rp = raw_author.rfind(')');
        if (lp != std::string::npos && rp != std::string::npos && rp > lp + 2) {
            out_agent = raw_author.substr(0, lp);
            out_model = raw_author.substr(lp + 2, rp - (lp + 2));
        } else {
            out_agent = !raw_author.empty() ? raw_author
                                            : (!template_display_name_.empty() ? template_display_name_ : "Taiji");
            // Never fall back to the currently selected live model on a finished turn.
            out_model.clear();
        }
        if (!turn.metrics.model.empty()) {
            out_model = format_model_display_label(turn.metrics.model);
        } else if (!turn.metrics.provider.empty()) {
            out_model = turn.metrics.provider;
        } else if (!out_model.empty()) {
            out_model = format_model_display_label(out_model);
        }
        if (!turn.metrics.thinking_level.empty() && turn.metrics.thinking_level != "off") {
            out_model = out_model.empty()
                            ? turn.metrics.thinking_level
                            : (out_model + " · " + turn.metrics.thinking_level);
        }
        // Strip leading nerd-font icon glyph if present so agent name reads cleanly in metrics.
        const std::string icon_prefix = std::string(kNfModel) + " ";
        if (out_agent.compare(0, icon_prefix.size(), icon_prefix) == 0) {
            out_agent.erase(0, icon_prefix.size());
        }
    }
}

void ChatApp::refresh_turn_view(std::size_t index) {
    ChatTurn turn;
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        if (index >= turns_.size()) {
            return;
        }
        turn = turns_[index];
    }

    ensure_turn_widgets(index + 1);
    sync_turn_view(index, turn, worker_busy_, has_active_turn_, active_turn_index_);
    request_chat_layout_refresh();
}

void ChatApp::refresh_active_turn_stream() {
    const auto now = std::chrono::steady_clock::now();
    if (last_stream_ui_refresh_ != std::chrono::steady_clock::time_point{} &&
        std::chrono::duration_cast<std::chrono::milliseconds>(now - last_stream_ui_refresh_).count() <
            kStreamUiRefreshMs) {
        return;
    }

    last_stream_ui_refresh_ = now;
    refresh_turn_view(active_turn_index_);
}

void ChatApp::refresh_chat_log() {
    if (chat_log_ == nullptr) {
        return;
    }

    std::vector<ChatTurn> turns;
    const bool worker_busy = worker_busy_;
    const bool has_active_turn = has_active_turn_;
    const std::size_t active_turn = active_turn_index_;

    {
        std::lock_guard<std::mutex> lock(state_mu_);
        turns = turns_;
    }

    ensure_turn_widgets(turns.size());
    for (std::size_t i = 0; i < turns.size(); ++i) {
        sync_turn_view(i, turns[i], worker_busy, has_active_turn, active_turn);
    }

    request_chat_layout_refresh();
}

void ChatApp::sync_scroll_follow() {
    if (chat_scroll_ == nullptr) {
        return;
    }

    const int scroll_y = chat_scroll_->scroll_y();
    const int max_y = chat_scroll_->max_scroll_y();
    follow_chat_bottom_ = max_y <= 0 || scroll_y >= max_y - 1;

    if (sticky_user_message_enabled_ && middle_pane_ != nullptr && scroll_y != last_chat_scroll_y_) {
        last_chat_scroll_y_ = scroll_y;
        middle_pane_->mark_dirty();
    }
}

void ChatApp::scroll_chat_to_bottom(bool force) {
    if (chat_scroll_ == nullptr) {
        return;
    }
    if (!force && !follow_chat_bottom_) {
        return;
    }

    chat_scroll_->scroll_to(0, chat_scroll_->max_scroll_y());
    if (force) {
        follow_chat_bottom_ = true;
    }
}

MessageComposerHostContext ChatApp::build_message_composer_context() const {
    MessageComposerHostContext ctx;
    ctx.taiji_handle = taiji_handle_;
    if (taiji_handle_ != 0) {
        char* work = taiji_work_dir(taiji_handle_);
        if (work != nullptr) {
            ctx.work_dir = work;
            std::free(work);
        }
        char* model = taiji_model_name(taiji_handle_);
        if (model != nullptr) {
            ctx.model = model;
            std::free(model);
        }
        char* provider = taiji_provider_label(taiji_handle_);
        if (provider != nullptr) {
            ctx.provider = provider;
            std::free(provider);
        }
    }
    if (ctx.work_dir.empty()) {
        char* cwd = std::getenv("PWD");
        if (cwd != nullptr) {
            ctx.work_dir = cwd;
        }
    }
    ctx.git = read_git_workspace_status(ctx.work_dir);
    ctx.clipboard_has_image = has_clipboard_image();
    ctx.mcp_servers = fetch_mcp_server_names(taiji_handle_);
    ctx.mcp_enabled = ctx.mcp_servers;
    if (taiji_handle_ != 0) {
        ctx.skills = fetch_line_list(taiji_handle_, taiji_skills_list);
        if (char* raw_skills = taiji_skills_catalog_json(taiji_handle_)) {
            std::vector<SkillsModal::Entry> entries;
            std::vector<SkillsModal::LoadError> errors;
            SkillsModal::parse_catalog_json(std::string(raw_skills), entries, errors);
            std::free(raw_skills);
            for (const auto& e : entries) {
                ctx.skill_entries.push_back({e.name, e.description, e.scope, e.disabled});
            }
        }
        for (const auto& entry : fetch_tab_pairs(taiji_handle_, taiji_pack_mentions)) {
            ctx.pack_mentions.push_back(entry.first + "\t" + entry.second);
        }
        if (char* raw_sources = taiji_sources_list(taiji_handle_)) {
            const auto snap = taiji::sources_ui::parse_sources_list_json(std::string(raw_sources));
            std::free(raw_sources);
            for (const auto& p : snap.project_packs) {
                if (!p.name.empty()) {
                    ctx.local_packs.push_back(p.name + "\t" + p.name);
                }
            }
            for (const auto& p : snap.global_packs) {
                if (!p.name.empty()) {
                    ctx.global_packs.push_back(p.name + "\t" + p.name);
                }
            }
        }
        for (const auto& entry : fetch_tab_pairs(taiji_handle_, taiji_template_mentions)) {
            ctx.template_mentions.push_back(entry.first + "\t" + entry.second);
        }
    }
    return ctx;
}

void ChatApp::apply_composer_session_prefs(const MessageComposer& composer) {
    if (taiji_handle_ == 0) {
        return;
    }
    const std::string& cot = composer.pending_chain_of_thought();
    const std::vector<std::string>& mcp = composer.pending_mcp_enabled();
    if (cot.empty() && mcp.empty()) {
        return;
    }
    std::ostringstream json;
    json << "{\"scope\":\"chat\"";
    if (!cot.empty()) {
        json << ",\"chain_of_thought\":\"" << cot << "\"";
    }
    if (!mcp.empty()) {
        json << ",\"mcp_enabled\":[";
        for (std::size_t i = 0; i < mcp.size(); ++i) {
            if (i > 0) {
                json << ',';
            }
            json << "\"" << mcp[i] << "\"";
        }
        json << "]";
    }
    json << "}";
    const std::string payload = json.str();
    taiji_settings_apply(taiji_handle_, const_cast<char*>(payload.c_str()));
}

void ChatApp::refresh_graph_sidebar() {
    if (graph_panel_ == nullptr) {
        return;
    }
    if (taiji_handle_ == 0) {
        graph_panel_->set_from_json("{\"active\":false}");
        return;
    }
    char* raw = taiji_session_graph_view(taiji_handle_);
    if (raw == nullptr) {
        graph_panel_->set_from_json("{\"active\":false}");
        return;
    }
    graph_panel_->set_from_json(raw);
    std::free(raw);
    if (main_column_ != nullptr) {
        main_column_->mark_layout_dirty();
    }
}

void ChatApp::graph_goto_successor(std::size_t index) {
    if (graph_panel_ == nullptr || taiji_handle_ == 0) {
        return;
    }
    const std::string id = graph_panel_->successor_id(index);
    if (id.empty()) {
        return;
    }
    if (taiji_session_graph_goto(taiji_handle_, const_cast<char*>(id.c_str())) == 0) {
        set_footer_status(ui_shell("status.graph_transition_denied").empty()
                              ? "Graph: transition not allowed"
                              : ui_shell("status.graph_transition_denied"));
        return;
    }
    refresh_graph_sidebar();
    refresh_context_sidebar();
    app_.repaint_all();
    set_footer_status("→ " + id);
}

bool ChatApp::try_graph_hotkey(const tuinator::KeyPress& key) {
    if (graph_panel_ == nullptr || !graph_panel_->is_active()) {
        return false;
    }
    const bool settings_open = settings_modal_ != nullptr && settings_modal_->is_open();
    const bool new_project_open = new_project_modal_ != nullptr && new_project_modal_->is_open();
    if (settings_open || new_project_open) {
        return false;
    }
    if (input_ != nullptr && input_->is_focused() && input_mode_ == UiInputMode::Insert) {
        return false;
    }
    for (int digit = 1; digit <= 9; ++digit) {
        if (ui_key_alt_digit(key, digit)) {
            graph_goto_successor(static_cast<std::size_t>(digit - 1));
            return true;
        }
    }
    return false;
}

namespace {

std::vector<ContextPanel::BreakdownItem> parse_context_breakdown_json(const std::string& json) {
    std::vector<ContextPanel::BreakdownItem> out;
    int depth = 0;
    std::size_t obj_start = std::string::npos;
    bool in_str = false;
    bool escaped = false;
    for (std::size_t i = 0; i < json.size(); ++i) {
        const char ch = json[i];
        if (in_str) {
            if (escaped) {
                escaped = false;
            } else if (ch == '\\') {
                escaped = true;
            } else if (ch == '"') {
                in_str = false;
            }
            continue;
        }
        if (ch == '"') {
            in_str = true;
            continue;
        }
        if (ch == '{') {
            if (depth == 0) {
                obj_start = i;
            }
            ++depth;
        } else if (ch == '}' && depth > 0) {
            --depth;
            if (depth == 0 && obj_start != std::string::npos) {
                const std::string obj = json.substr(obj_start, i - obj_start + 1);
                ContextPanel::BreakdownItem item;
                item.id = json_extract_string(obj, "id");
                item.label = json_extract_string(obj, "label");
                item.tokens = static_cast<int>(json_extract_int(obj, "tokens", 0));
                item.count = static_cast<int>(json_extract_int(obj, "count", 0));
                if (!item.label.empty() && item.tokens > 0) {
                    out.push_back(std::move(item));
                }
                obj_start = std::string::npos;
            }
        }
    }
    return out;
}

std::unordered_map<std::string, int> parse_json_int_map(const std::string& obj_json) {
    std::unordered_map<std::string, int> out;
    std::size_t i = chat_json::skip_ws(obj_json, 0);
    if (i >= obj_json.size() || obj_json[i] != '{') {
        return out;
    }
    ++i;
    while (i < obj_json.size()) {
        i = chat_json::skip_ws(obj_json, i);
        if (i >= obj_json.size() || obj_json[i] == '}') {
            break;
        }
        if (obj_json[i] == ',') {
            ++i;
            continue;
        }
        if (obj_json[i] != '"') {
            break;
        }
        const std::size_t key_start = i + 1;
        const std::size_t key_end = chat_json::skip_string(obj_json, i);
        if (key_end <= key_start) {
            break;
        }
        const std::string key =
            chat_json::unescape_string_contents(obj_json.substr(key_start, key_end - key_start - 1));
        i = chat_json::skip_ws(obj_json, key_end);
        if (i >= obj_json.size() || obj_json[i] != ':') {
            break;
        }
        const std::size_t val_start = chat_json::skip_ws(obj_json, i + 1);
        const std::size_t val_end = chat_json::skip_value(obj_json, val_start);
        const std::string val_raw = obj_json.substr(val_start, val_end - val_start);
        try {
            out[key] = std::stoi(val_raw);
        } catch (...) {
        }
        i = val_end;
    }
    return out;
}

} // namespace

std::string ChatApp::active_sidebar_agent_id() const {
    if (!selected_agent_id_.empty()) {
        return selected_agent_id_;
    }
    if (!viewed_agent_id_.empty()) {
        return viewed_agent_id_;
    }
    return active_primary_agent_id_;
}

bool ChatApp::is_sidebar_root_agent() const {
    return is_root_agent_id(active_sidebar_agent_id());
}

std::string ChatApp::fetch_agent_sidebar_json(const std::string& id) const {
    if (const auto it = agent_sidebar_json_for_test_.find(id); it != agent_sidebar_json_for_test_.end()) {
        return it->second;
    }
    if (taiji_handle_ == 0) {
        return {};
    }
    char* raw = taiji_agent_sidebar_json(taiji_handle_, const_cast<char*>(id.c_str()));
    if (raw == nullptr) {
        return {};
    }
    std::string json(raw);
    std::free(raw);
    return json;
}

void ChatApp::apply_agent_sidebar_snapshot(const std::string& id, const std::string& json) {
    const bool is_root = chat_json::extract_top_level_bool(json, "is_root");

    if (context_panel_ != nullptr) {
        const std::string model = chat_json::extract_top_level_string(json, "model");
        context_panel_->set_show_cost(context_show_cost_);
        context_panel_->set_model_label(!model.empty() ? model : (is_root ? chat_model_label_ : ""));
        context_panel_->set_thinking_mode(is_root ? chat_thinking_mode_ : "");
        const int ctx_tokens = static_cast<int>(chat_json::extract_top_level_int(json, "context_tokens", 0));
        const int ctx_window = static_cast<int>(chat_json::extract_top_level_int(json, "context_window", 0));
        const double ctx_pct = chat_json::extract_top_level_double(json, "context_used_pct", 0.0);
        const double cost_usd = chat_json::extract_top_level_double(json, "estimated_cost_usd", 0.0);
        context_panel_->set_stats(ctx_tokens, ctx_window, ctx_pct, cost_usd);
        const std::string breakdown_raw = chat_json::extract_top_level_value(json, "breakdown");
        context_panel_->set_breakdown(
            breakdown_raw.empty() ? std::vector<ContextPanel::BreakdownItem>{} : parse_context_breakdown_json(breakdown_raw));
        if (is_root) {
            refresh_graph_sidebar();
        }
    }

    if (tools_section_ != nullptr) {
        const std::vector<std::string> available_tools =
            json_string_array(chat_json::extract_top_level_value(json, "tools_available"));
        std::unordered_map<std::string, int> counts =
            parse_json_int_map(chat_json::extract_top_level_value(json, "tool_counts"));
        const bool is_test_override = agent_sidebar_json_for_test_.count(id) > 0;
        if (const auto lit = agent_tool_counts_.find(id); lit != agent_tool_counts_.end()) {
            for (const auto& [name, live_count] : lit->second) {
                if (is_test_override) {
                    counts[name] += live_count;
                } else {
                    counts[name] = std::max(counts[name], live_count);
                }
            }
        }
        apply_tools_sidebar_data(available_tools, counts);
    }

    if (mcp_list_ != nullptr) {
        const std::vector<std::string> servers =
            json_string_array(chat_json::extract_top_level_value(json, "mcp_servers"));
        mcp_list_->set_servers(servers);
        if (servers.empty()) {
            mcp_list_->set_status_line(is_root ? "not connected" : "none");
        } else {
            mcp_list_->set_status_line("");
        }
    }

    if (skills_section_ != nullptr) {
        const std::vector<std::string> active =
            json_string_array(chat_json::extract_top_level_value(json, "skills_active"));
        const std::vector<std::string> all =
            json_string_array(chat_json::extract_top_level_value(json, "skills_available"));
        const std::vector<std::string> pinned =
            json_string_array(chat_json::extract_top_level_value(json, "skills_pinned"));
        const std::vector<std::string> disabled =
            json_string_array(chat_json::extract_top_level_value(json, "skills_disabled"));
        auto has_name = [](const std::vector<std::string>& v, const std::string& n) {
            return std::find(v.begin(), v.end(), n) != v.end();
        };
        std::vector<SidebarListItem> rich;
        int highlighted = 0;
        for (const std::string& name : all) {
            SidebarListItem item;
            item.id = name;
            item.label = name;
            if (has_name(disabled, name)) {
                item.status_text = "○";
                item.status_kind = "idle";
                item.dimmed = true;
            } else if (has_name(pinned, name)) {
                item.status_text = "●";
                item.status_kind = "pinned";
                ++highlighted;
            } else if (has_name(active, name)) {
                item.status_text = "●";
                item.status_kind = "ok";
                ++highlighted;
            } else {
                item.status_text = "○";
                item.status_kind = "idle";
            }
            rich.push_back(std::move(item));
        }
        skills_section_->set_rich_items(std::move(rich));
        if (!all.empty()) {
            skills_section_->set_heading_override(
                (ui_shell("sidebar.skills").empty() ? "Skills" : ui_shell("sidebar.skills")) + " (" +
                std::to_string(highlighted) + "/" + std::to_string(all.size()) + ")");
        } else {
            skills_section_->set_heading_override("");
        }
    }

    if (decisions_section_ != nullptr) {
        decisions_section_->set_items(
            json_string_array(chat_json::extract_top_level_value(json, "decisions")));
    }

    if (todos_panel_ != nullptr) {
        const std::string todos_text = chat_json::extract_top_level_string(json, "todos");
        todos_panel_->set_items(parse_session_todos_text(todos_text));
        request_chat_layout_refresh();
    }

    if (actor_state_row_ != nullptr) {
        std::string detail = chat_json::extract_top_level_string(json, "actor_state");
        if (detail.empty()) {
            const std::vector<AgentStateLine> lines = agent_state_lines(agent_state_summary_);
            for (const AgentStateLine& line : lines) {
                if (line.id == id) {
                    detail = line.state;
                    break;
                }
            }
            if (lines.empty()) {
                detail = agent_state_summary_;
            }
        }
        actor_state_row_->set_scope_label(id);
        actor_state_row_->set_detail(detail);
        actor_state_row_->mark_dirty();
    }
}

void ChatApp::refresh_all_agent_sidebar_panels() {
    const std::string id = active_sidebar_agent_id();
    if (!is_root_agent_id(id) || agent_sidebar_json_for_test_.count(id) > 0) {
        const std::string snap = fetch_agent_sidebar_json(id);
        if (!snap.empty()) {
            apply_agent_sidebar_snapshot(id, snap);
            return;
        }
    }
    refresh_context_sidebar();
    refresh_repos_sidebar();
    refresh_tools_sidebar();
    refresh_mcp_sidebar();
    refresh_skills_sidebar();
    refresh_decisions_sidebar();
    refresh_todos_sidebar();
    if (actor_state_row_ != nullptr) {
        const std::vector<AgentStateLine> lines = agent_state_lines(agent_state_summary_);
        std::string detail;
        for (const AgentStateLine& line : lines) {
            if (line.id == id) {
                detail = line.state;
                break;
            }
        }
        if (lines.empty()) {
            detail = agent_state_summary_;
        }
        actor_state_row_->set_scope_label(id);
        actor_state_row_->set_detail(detail);
        actor_state_row_->mark_dirty();
    }
}

void ChatApp::refresh_context_sidebar() {
    if (context_panel_ == nullptr) {
        return;
    }
    const std::string scope_id = active_sidebar_agent_id();
    if (!is_root_agent_id(scope_id) || agent_sidebar_json_for_test_.count(scope_id) > 0) {
        const std::string snap = fetch_agent_sidebar_json(scope_id);
        if (!snap.empty()) {
            apply_agent_sidebar_snapshot(scope_id, snap);
            return;
        }
        if (!is_root_agent_id(scope_id)) {
            return;
        }
    }

    context_panel_->set_show_cost(context_show_cost_);
    context_panel_->set_model_label(chat_model_label_);
    context_panel_->set_thinking_mode(chat_thinking_mode_);

    if (taiji_handle_ == 0) {
        context_panel_->set_stats(0, 0, 0.0, 0.0);
        context_panel_->set_breakdown({});
        context_panel_->set_use_speed_metric(false);
        refresh_graph_sidebar();
        return;
    }

    bool local_provider = false;
    char* provider_label = taiji_provider_label(taiji_handle_);
    if (provider_label != nullptr) {
        const std::string label(provider_label);
        local_provider = label.find("Local") != std::string::npos;
        std::free(provider_label);
    }
    context_panel_->set_use_speed_metric(local_provider);
    context_panel_->set_speed_tok_per_sec(last_gen_tok_per_sec_);

    taiji_session_stats_t stats{};
    if (taiji_session_stats(taiji_handle_, &stats) == 0) {
        context_panel_->set_breakdown({});
        refresh_graph_sidebar();
        return;
    }

    context_panel_->set_stats(stats.context_tokens, stats.context_window, stats.context_used_pct,
                              stats.estimated_cost_usd);
    if (char* raw_breakdown = taiji_context_breakdown(taiji_handle_); raw_breakdown != nullptr) {
        const std::string json(raw_breakdown);
        std::free(raw_breakdown);
        context_panel_->set_breakdown(parse_context_breakdown_json(json));
    } else {
        context_panel_->set_breakdown({});
    }
    refresh_graph_sidebar();
}

void ChatApp::refresh_template_chrome_from_settings(const std::string& json) {
    template_avatar_ = json_extract_string(json, "avatar");
    template_display_name_ = json_extract_string(json, "template_display_name");
    template_theme_color_ = json_extract_string(json, "theme_color");
    ui_set_template_accent_color(template_theme_color_);
    refresh_actor_state_sidebar(json);
    refresh_agents_sidebar(json);
    refresh_chat_header();
    sync_composer_agent_label();
    for (std::size_t i = 0; i < turn_views_.size(); ++i) {
        refresh_turn_view(i);
    }
}

void ChatApp::refresh_actor_state_sidebar(const std::string& json) {
    agent_state_summary_ = json_extract_string(json, "actor_state_summary");
    publish_agent_state(json);
}

void ChatApp::publish_agent_state(const std::string& settings_json) {
    const std::vector<AgentStateLine> lines = agent_state_lines(agent_state_summary_);
    std::vector<std::string> names;
    if (!lines.empty()) {
        for (const AgentStateLine& line : lines) {
            add_unique_name(names, line.id);
        }
    }
    if (!settings_json.empty()) {
        const std::string display = json_extract_string(settings_json, "template_display_name");
        if (!display.empty()) {
            add_unique_name(names, display);
            if (active_primary_agent_id_.empty()) {
                active_primary_agent_id_ = display;
            }
        } else {
            const std::string tid = json_extract_string(settings_json, "template_id");
            add_unique_name(names, tid);
            if (!tid.empty() && active_primary_agent_id_.empty()) {
                active_primary_agent_id_ = tid;
            }
        }
        for (const std::string& actor : json_string_array(json_extract_value(settings_json, "council_actors"))) {
            add_unique_name(names, actor);
        }
    }
    if (active_primary_agent_id_.empty() && !names.empty()) {
        active_primary_agent_id_ = names.front();
    }
    for (const std::string& id : live_subagent_ids_) {
        add_unique_name(names, id);
    }
    if (agents_section_ != nullptr && (!names.empty() || !settings_json.empty())) {
        std::vector<SidebarListItem> rich;
        rich.reserve(names.size());
        for (const std::string& id : names) {
            SidebarListItem item;
            item.id = id;
            item.label = id;
            if (const auto pit = agent_parents_.find(id); pit != agent_parents_.end()) {
                const auto sit = subagent_info_.find(id);
                const bool is_peer_async = sit != subagent_info_.end() && sit->second.execution_mode == "async";
                if (!is_peer_async) {
                    item.parent_id = pit->second;
                }
            }
            if (has_pending_question_for_agent(id)) {
                item.status_kind = "waiting";
                item.status_text = "ASKING";
            } else if (const auto sit = agent_live_status_.find(id); sit != agent_live_status_.end()) {
                item.status_kind = sit->second.first;
                item.status_text = sit->second.second;
            } else {
                item.status_kind = "idle";
                item.status_text = "IDLE";
            }
            rich.push_back(std::move(item));
        }
        agents_section_->set_rich_items(std::move(rich));
        const std::vector<std::string>& ordered = agents_section_->items();
        int selected = 0;
        if (!selected_agent_id_.empty()) {
            selected = -1;
            for (int i = 0; i < static_cast<int>(ordered.size()); ++i) {
                if (ordered[static_cast<std::size_t>(i)] == selected_agent_id_) {
                    selected = i;
                    break;
                }
            }
            if (selected < 0) {
                selected = ordered.empty() ? -1 : 0;
            }
        } else if (ordered.empty()) {
            selected = -1;
        }
        agents_section_->set_selected_index(selected);
        if (selected >= 0 && selected < static_cast<int>(ordered.size())) {
            selected_agent_id_ = ordered[static_cast<std::size_t>(selected)];
        }
    }

    std::string detail = agent_state_summary_;
    if (!lines.empty()) {
        detail.clear();
        const std::string chosen = selected_agent_id_;
        for (const AgentStateLine& line : lines) {
            if (line.id == chosen) {
                detail = line.state;
                break;
            }
        }
    }
    if (actor_state_row_ != nullptr) {
        actor_state_row_->set_scope_label(selected_agent_id_);
        actor_state_row_->set_detail(detail);
        actor_state_row_->mark_dirty();
    }
}

void ChatApp::update_agent_live_status(const std::string& id, const std::string& kind, const std::string& text) {
    if (id.empty()) {
        return;
    }
    agent_live_status_[id] = {kind, text};
}

void ChatApp::refresh_parent_waiting_state(const std::string& parent_id) {
    if (parent_id.empty()) {
        return;
    }
    if (has_pending_question_for_agent(parent_id)) {
        update_agent_live_status(parent_id, "waiting", "ASKING");
        return;
    }
    const auto cit = agent_active_children_.find(parent_id);
    const bool has_running_child = cit != agent_active_children_.end() && !cit->second.empty();
    if (has_running_child) {
        update_agent_live_status(parent_id, "waiting", "WAITING");
        return;
    }
    const auto tit = agent_active_tool_.find(parent_id);
    if (tit != agent_active_tool_.end() && !tit->second.empty()) {
        update_agent_live_status(parent_id, "running", "TOOL:" + shorten_agent_tool_name(tit->second));
        return;
    }
    if (is_current_session_compacting() && parent_id == active_primary_agent_id_) {
        update_agent_live_status(parent_id, "running", "COMPACTING");
        return;
    }
    if (worker_busy_ && parent_id == active_primary_agent_id_) {
        update_agent_live_status(parent_id, "running", "THINKING");
        return;
    }
    update_agent_live_status(parent_id, "idle", "IDLE");
}

void ChatApp::note_subagent(const std::string& id, const std::string& status, const std::string& parent_id) {
    if (id.empty()) {
        return;
    }
    if (!parent_id.empty()) {
        agent_parents_[id] = parent_id;
    }
    const std::string effective_parent =
        !parent_id.empty() ? parent_id : (agent_parents_.count(id) ? agent_parents_[id] : std::string{});

    auto remove_active_child = [&](const std::string& p) {
        if (p.empty()) {
            return;
        }
        auto it = agent_active_children_.find(p);
        if (it == agent_active_children_.end()) {
            return;
        }
        auto& vec = it->second;
        vec.erase(std::remove(vec.begin(), vec.end(), id), vec.end());
        if (vec.empty()) {
            agent_active_children_.erase(it);
        }
    };

    if (status == "gone") {
        std::vector<std::string> kept;
        for (const std::string& existing : live_subagent_ids_) {
            if (existing != id) {
                kept.push_back(existing);
            }
        }
        live_subagent_ids_ = std::move(kept);
        agent_active_tool_.erase(id);
        agent_live_status_.erase(id);
        remove_active_child(effective_parent);
        agent_parents_.erase(id);
        refresh_parent_waiting_state(effective_parent);
        return;
    }
    bool exists = false;
    for (const std::string& existing : live_subagent_ids_) {
        if (existing == id) {
            exists = true;
            break;
        }
    }
    if (!exists) {
        live_subagent_ids_.push_back(id);
    }

    if (status.rfind("tool:", 0) == 0) {
        const std::string tool_name = status.substr(5);
        agent_active_tool_[id] = tool_name;
        if (has_pending_question_for_agent(id)) {
            update_agent_live_status(id, "waiting", "ASKING");
        } else {
            const auto norm = normalize_agent_status(status);
            update_agent_live_status(id, norm.first, norm.second);
        }
        if (!effective_parent.empty()) {
            auto& vec = agent_active_children_[effective_parent];
            if (std::find(vec.begin(), vec.end(), id) == vec.end()) {
                vec.push_back(id);
            }
            refresh_parent_waiting_state(effective_parent);
        }
        return;
    }
    if (status == "running" || status == "thinking") {
        if (has_pending_question_for_agent(id)) {
            update_agent_live_status(id, "waiting", "ASKING");
            return;
        }
        agent_active_tool_.erase(id);
        update_agent_live_status(id, "running", "THINKING");
        if (!effective_parent.empty()) {
            auto& vec = agent_active_children_[effective_parent];
            if (std::find(vec.begin(), vec.end(), id) == vec.end()) {
                vec.push_back(id);
            }
            refresh_parent_waiting_state(effective_parent);
        }
        return;
    }
    if (status == "idle" || status == "done") {
        agent_active_tool_.erase(id);
        update_agent_live_status(id, "done", "DONE");
        remove_active_child(effective_parent);
        refresh_parent_waiting_state(effective_parent);
        return;
    }
    const auto norm = normalize_agent_status(status);
    update_agent_live_status(id, norm.first, norm.second);
}

void ChatApp::select_sidebar_agent(int index) {
    if (agents_section_ == nullptr || index < 0 || index >= static_cast<int>(agents_section_->items().size())) {
        return;
    }
    const std::string next_id = agents_section_->items()[static_cast<std::size_t>(index)];
    const bool changed = (next_id != selected_agent_id_);
    selected_agent_id_ = next_id;
    agents_section_->set_selected_index(index);
    if (changed) {
        refresh_all_agent_sidebar_panels();
    }
}

void ChatApp::set_agent_sidebar_for_test(std::string id, std::string json) {
    agent_sidebar_json_for_test_[std::move(id)] = std::move(json);
}

void ChatApp::select_sidebar_agent_for_test(int index) {
    select_sidebar_agent(index);
}

void ChatApp::open_agent_view_for_test(const std::string& id) {
    open_agent_view(id);
}

void ChatApp::close_agent_view_for_test() {
    close_agent_transcript();
}

void ChatApp::set_agent_transcript_for_test(std::string id, std::string text) {
    agent_transcripts_for_test_[std::move(id)] = std::move(text);
}

void ChatApp::set_agent_transcript_view_for_test(std::string id, std::string view_json) {
    agent_transcript_views_for_test_[std::move(id)] = std::move(view_json);
}

void ChatApp::set_turn_metrics_for_test(std::size_t index, std::string model, std::string thinking_level,
                                        int64_t total_duration_ms, int output_tokens) {
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        if (index >= turns_.size()) {
            return;
        }
        ChatTurn& turn = turns_[index];
        turn.metrics.valid = true;
        turn.metrics.model = std::move(model);
        turn.metrics.thinking_level = std::move(thinking_level);
        turn.metrics.total_duration_ms = total_duration_ms;
        turn.metrics.output_tokens = output_tokens;
    }
    refresh_turn_view(index);
}

bool ChatApp::agent_transcript_open() const {
    return is_viewing_subagent();
}

std::string ChatApp::agent_transcript_title() const {
    return viewed_agent_id_;
}

std::string ChatApp::agent_transcript_body() const {
    return viewed_agent_raw_body_;
}

bool ChatApp::is_root_agent_id(const std::string& id) const {
    if (id.empty()) {
        return true;
    }
    return id.find(':') == std::string::npos &&
           (active_primary_agent_id_.empty() || id == active_primary_agent_id_);
}

bool ChatApp::agent_can_accept_user_input(const std::string& id) const {
    if (is_root_agent_id(id)) {
        return true;
    }
    const auto it = subagent_info_.find(id);
    if (it != subagent_info_.end()) {
        return it->second.interactive;
    }
    return false;
}

void ChatApp::sync_composer_agent_label() {
    if (message_composer_ == nullptr) {
        return;
    }
    std::string label;
    if (is_viewing_subagent()) {
        label = viewed_agent_id_;
    } else if (!template_display_name_.empty()) {
        label = template_display_name_;
    } else {
        label = "Taiji";
    }
    message_composer_->set_agent_label(std::move(label));
}

void ChatApp::refresh_viewed_agent_chrome() {
    if (middle_pane_ != nullptr) {
        if (is_viewing_subagent() && viewed_agent_context_mode_ == "clone" && viewed_agent_hidden_count_ > 0) {
            const std::string noun =
                viewed_agent_hidden_count_ == 1 ? "inherited message hidden" : "inherited messages hidden";
            middle_pane_->set_top_banner("Cloned context (" + std::to_string(viewed_agent_hidden_count_) + " " +
                                         noun + ")");
        } else {
            middle_pane_->set_top_banner("");
        }
    }
    if (input_bar_ != nullptr) {
        const bool ro = is_viewing_subagent() && !viewed_agent_interactive_ && !question_prompt_active_;
        input_bar_->set_read_only(ro, ro ? "Read-only subagent · Esc to return" : "");
        if (ro && input_ != nullptr) {
            input_->layout({0, 0, 0, 0});
        }
    }
    if (main_column_ != nullptr) {
        main_column_->mark_layout_dirty();
    }
    if (chat_header_ != nullptr) {
        if (is_viewing_subagent()) {
            chat_header_->set_template_persona(viewed_agent_id_, template_theme_color_);
            chat_header_->set_read_only_badge(!viewed_agent_interactive_);
        } else {
            chat_header_->set_read_only_badge(false);
            refresh_chat_header();
        }
    }
    sync_composer_agent_label();
}

std::string ChatApp::visible_chat_transcript(const std::string& id) const {
    std::ostringstream out;
    for (const ChatTurn& turn : turns_) {
        if (!turn.user.empty()) {
            if (out.tellp() > 0) {
                out << "\n\n";
            }
            out << "You\n" << turn.user;
        }
        const std::string answer = !turn.assistant.empty() ? turn.assistant : turn.assistant_preamble;
        if (!answer.empty()) {
            if (out.tellp() > 0) {
                out << "\n\n";
            }
            out << id << '\n' << answer;
        }
    }
    return out.str();
}

std::string ChatApp::transcript_for_agent(const std::string& id) const {
    const auto stored = agent_transcripts_for_test_.find(id);
    if (stored != agent_transcripts_for_test_.end()) {
        return stored->second;
    }
    if (taiji_handle_ == 0) {
        return {};
    }
    char* raw = taiji_agent_transcript(taiji_handle_, const_cast<char*>(id.c_str()));
    if (raw == nullptr) {
        return {};
    }
    std::string text(raw);
    std::free(raw);
    return text;
}

void ChatApp::close_agent_transcript_for_session_switch() {
    viewed_agent_id_.clear();
    viewed_agent_raw_body_.clear();
    viewed_agent_interactive_ = true;
    viewed_agent_context_mode_.clear();
    viewed_agent_hidden_count_ = 0;
    root_turns_backup_.clear();
    root_activity_backup_.clear();
    root_turns_backed_up_ = false;
    subagent_turns_.clear();
    subagent_activity_.clear();
    subagent_info_.clear();
    subagent_queues_.clear();
    agent_tool_counts_.clear();
    pending_agent_messages_.clear();
    pending_agent_questions_.clear();
    if (question_prompt_active_) {
        hide_question_prompt();
    }
    refresh_viewed_agent_chrome();
}

void ChatApp::close_agent_transcript() {
    if (!is_viewing_subagent()) {
        refresh_viewed_agent_chrome();
        return;
    }
    const std::string prev_id = viewed_agent_id_;
    if (viewed_agent_interactive_) {
        std::lock_guard<std::mutex> lock(state_mu_);
        subagent_turns_[prev_id] = turns_;
    }
    viewed_agent_id_.clear();
    viewed_agent_raw_body_.clear();
    viewed_agent_interactive_ = true;
    viewed_agent_context_mode_.clear();
    viewed_agent_hidden_count_ = 0;
    if (root_turns_backed_up_) {
        {
            std::lock_guard<std::mutex> lock(state_mu_);
            turns_ = std::move(root_turns_backup_);
            root_turns_backup_.clear();
        }
        root_turns_backed_up_ = false;
        apply_turns_to_chat_ui();
        for (std::size_t i = 0; i < turn_views_.size(); ++i) {
            if (turn_views_[i].activity == nullptr) {
                continue;
            }
            if (i < root_activity_backup_.size() && root_activity_backup_[i] != nullptr &&
                root_activity_backup_[i]->has_entries()) {
                turn_views_[i].activity->copy_entries_from(*root_activity_backup_[i]);
            } else {
                turn_views_[i].activity->clear();
            }
        }
        root_activity_backup_.clear();
        // Re-sync turn views so inline/split lead placement matches ActivityLog entries.
        apply_turns_to_chat_ui();
    }
    if (const auto qit = pending_agent_questions_.find(""); qit != pending_agent_questions_.end()) {
        show_question_prompt(qit->second);
    } else if (question_prompt_active_) {
        hide_question_prompt();
    }
    selected_agent_id_ = active_primary_agent_id_;
    if (agents_section_ != nullptr) {
        const std::vector<std::string>& ordered = agents_section_->items();
        int selected = ordered.empty() ? -1 : 0;
        for (int i = 0; i < static_cast<int>(ordered.size()); ++i) {
            if (ordered[static_cast<std::size_t>(i)] == selected_agent_id_) {
                selected = i;
                break;
            }
        }
        agents_section_->set_selected_index(selected);
        if (selected >= 0 && selected < static_cast<int>(ordered.size())) {
            selected_agent_id_ = ordered[static_cast<std::size_t>(selected)];
        }
    }
    refresh_all_agent_sidebar_panels();
    refresh_viewed_agent_chrome();
    sync_empty_state();
    request_chat_layout_refresh();
    flush_chat_layout(true);
    focus_input();
    app_.repaint_all();
}

void ChatApp::open_agent_view(const std::string& id) {
    if (is_root_agent_id(id)) {
        close_agent_transcript();
        return;
    }

    // Back up root chat turns and ActivityLog widgets on first transition away from root.
    if (!is_viewing_subagent()) {
        {
            std::lock_guard<std::mutex> lock(state_mu_);
            root_turns_backup_ = turns_;
        }
        root_activity_backup_.clear();
        root_activity_backup_.reserve(turn_views_.size());
        for (const TurnView& view : turn_views_) {
            if (view.activity != nullptr && view.activity->has_entries()) {
                auto copy = std::make_unique<ActivityLog>(thinking_style_, theme_.muted);
                copy->copy_entries_from(*view.activity);
                root_activity_backup_.push_back(std::move(copy));
            } else {
                root_activity_backup_.push_back(nullptr);
            }
        }
        root_turns_backed_up_ = true;
    } else if (viewed_agent_interactive_) {
        std::lock_guard<std::mutex> lock(state_mu_);
        subagent_turns_[viewed_agent_id_] = turns_;
    }

    bool interactive = agent_can_accept_user_input(id);
    std::string context_mode;
    int hidden_count = 0;
    std::vector<ChatTurn> parsed_turns;
    std::vector<std::vector<ToolEventUpdate>> parsed_activity;
    std::string raw_body;

    auto parse_view_json = [&](const std::string& view_json) {
        const std::vector<std::string> msgs = json_extract_object_array(view_json, "messages");
        const bool has_info = subagent_info_.count(id) > 0;
        const bool live_active = (subagent_busy_.count(id) && subagent_busy_[id]) ||
                                 pending_agent_questions_.count(id) > 0 ||
                                 (agent_live_status_.count(id) &&
                                  (agent_live_status_[id].first == "running" ||
                                   agent_live_status_[id].first == "waiting"));
        if (view_json.find("\"interactive\"") != std::string::npos &&
            (!has_info || (!live_active && !msgs.empty()))) {
            interactive = json_extract_bool(view_json, "interactive");
        }
        context_mode = json_extract_string(view_json, "context_mode");
        hidden_count = static_cast<int>(json_extract_int(view_json, "hidden_inherited_count", 0));
        for (const std::string& obj : msgs) {
            const std::string role_str = json_extract_string(obj, "role");
            const std::string author = json_extract_string(obj, "author");
            const std::string content = json_extract_string(obj, "content");
            const std::vector<std::string> tc_objs = json_extract_object_array(obj, "tool_calls");
            if (content.empty() && tc_objs.empty()) {
                continue;
            }
            if (role_str == "user") {
                ChatTurn t;
                t.user = content;
                t.status = TurnStatus::Done;
                parsed_turns.push_back(std::move(t));
                parsed_activity.emplace_back();
            } else if (role_str == "tool") {
                if (parsed_turns.empty()) {
                    parsed_turns.push_back(ChatTurn{.status = TurnStatus::Done});
                    parsed_activity.emplace_back();
                }
                ToolEventUpdate ev;
                ev.kind = ToolEventUpdate::Kind::ToolCall;
                ev.turn_index = parsed_turns.size() - 1;
                ev.tool_name = "tool";
                parsed_activity.back().push_back(ev);
                ToolEventUpdate obs;
                obs.kind = ToolEventUpdate::Kind::Observation;
                obs.turn_index = parsed_turns.size() - 1;
                obs.tool_name = "tool";
                obs.text = content;
                parsed_activity.back().push_back(obs);
            } else {
                if (parsed_turns.empty() || !parsed_turns.back().assistant.empty()) {
                    parsed_turns.push_back(ChatTurn{.status = TurnStatus::Done});
                    parsed_activity.emplace_back();
                }
                ChatTurn& cur = parsed_turns.back();
                cur.assistant_author_label = author.empty() ? id : author;
                cur.status = TurnStatus::Done;
                const std::size_t tidx = parsed_turns.size() - 1;
                for (const std::string& tc_obj : tc_objs) {
                    const std::string tc_name = json_extract_string(tc_obj, "name");
                    if (tc_name.empty()) {
                        continue;
                    }
                    ToolEventUpdate call_ev;
                    call_ev.kind = ToolEventUpdate::Kind::ToolCall;
                    call_ev.turn_index = tidx;
                    call_ev.tool_name = tc_name;
                    call_ev.args = json_extract_string(tc_obj, "args");
                    parsed_activity[tidx].push_back(std::move(call_ev));
                    ToolEventUpdate obs_ev;
                    obs_ev.kind = ToolEventUpdate::Kind::Observation;
                    obs_ev.turn_index = tidx;
                    obs_ev.tool_name = tc_name;
                    obs_ev.text = json_extract_string(tc_obj, "result");
                    parsed_activity[tidx].push_back(std::move(obs_ev));
                }
                if (!content.empty()) {
                    cur.assistant = content;
                    if (!raw_body.empty()) {
                        raw_body += "\n\n";
                    }
                    raw_body += content;
                }
            }
        }
    };

    if (const auto tv = agent_transcript_views_for_test_.find(id); tv != agent_transcript_views_for_test_.end()) {
        parse_view_json(tv->second);
    } else if (const auto stored = agent_transcripts_for_test_.find(id); stored != agent_transcripts_for_test_.end()) {
        raw_body = stored->second;
        ChatTurn t;
        t.assistant = stored->second;
        t.assistant_author_label = id;
        t.status = TurnStatus::Done;
        parsed_turns.push_back(std::move(t));
        parsed_activity.emplace_back();
    } else if (taiji_handle_ != 0) {
        if (char* raw_json = taiji_agent_transcript_view_json(taiji_handle_, const_cast<char*>(id.c_str()))) {
            const std::string json_str(raw_json);
            std::free(raw_json);
            parse_view_json(json_str);
        }
    }

    if (const auto it = subagent_info_.find(id); it != subagent_info_.end()) {
        if (context_mode.empty()) {
            context_mode = it->second.context_mode;
        }
    }

    // Prefer in-memory live turns/activity while a subagent is running/waiting/asking (sync or async)
    // or for an interactive async subagent that already has newer in-memory messages.
    {
        auto mem_it = subagent_turns_.find(id);
        const bool live_active = (subagent_busy_.count(id) && subagent_busy_[id]) ||
                                 pending_agent_questions_.count(id) > 0 ||
                                 (agent_live_status_.count(id) &&
                                  (agent_live_status_[id].first == "running" ||
                                   agent_live_status_[id].first == "waiting"));
        if (mem_it != subagent_turns_.end() && !mem_it->second.empty() &&
            (live_active || (interactive && mem_it->second.size() > parsed_turns.size()))) {
            parsed_turns = mem_it->second;
            if (auto act_it = subagent_activity_.find(id); act_it != subagent_activity_.end()) {
                parsed_activity = act_it->second;
            }
        } else if (auto act_it = subagent_activity_.find(id); act_it != subagent_activity_.end()) {
            // Preserve delivered agent_message entries even when opening an IDLE subagent
            // whose base transcript came from the backend.
            for (const auto& turn_evs : act_it->second) {
                for (const ToolEventUpdate& ev : turn_evs) {
                    if (ev.tool_name != "agent_message") {
                        continue;
                    }
                    if (parsed_turns.empty()) {
                        parsed_turns.push_back(ChatTurn{.assistant_author_label = id, .status = TurnStatus::Done});
                    }
                    if (parsed_activity.size() < parsed_turns.size()) {
                        parsed_activity.resize(parsed_turns.size());
                    }
                    ToolEventUpdate copy = ev;
                    copy.turn_index = parsed_turns.size() - 1;
                    parsed_activity.back().push_back(std::move(copy));
                }
            }
        }
    }

    viewed_agent_id_ = id;
    viewed_agent_raw_body_ = raw_body;
    viewed_agent_interactive_ = interactive;
    viewed_agent_context_mode_ = context_mode;
    viewed_agent_hidden_count_ = hidden_count;

    {
        std::lock_guard<std::mutex> lock(state_mu_);
        turns_ = std::move(parsed_turns);
    }
    const std::size_t turn_count = turns_.size();
    ensure_turn_widgets(turn_count);
    for (std::size_t i = 0; i < turn_views_.size(); ++i) {
        if (turn_views_[i].activity != nullptr) {
            turn_views_[i].activity->clear();
        }
        if (i < turn_count) {
            ChatTurn t;
            {
                std::lock_guard<std::mutex> lock(state_mu_);
                t = turns_[i];
            }
            const bool live_busy = (subagent_busy_.count(id) && subagent_busy_[id]) ||
                                   pending_agent_questions_.count(id) > 0 ||
                                   (agent_live_status_.count(id) &&
                                    (agent_live_status_[id].first == "running" ||
                                     agent_live_status_[id].first == "waiting"));
            const bool active = live_busy && t.status == TurnStatus::Running;
            sync_turn_view(i, t, active, active, i);
            if (i < parsed_activity.size()) {
                for (const ToolEventUpdate& ev : parsed_activity[i]) {
                    apply_tool_event(ev, false);
                }
                if (!parsed_activity[i].empty()) {
                    sync_turn_view(i, t, active, active, i);
                }
            }
        } else {
            clear_turn_view(i);
        }
    }

    if (const auto qit = pending_agent_questions_.find(id); qit != pending_agent_questions_.end()) {
        show_question_prompt(qit->second);
    } else if (question_prompt_active_) {
        hide_question_prompt();
    }
    selected_agent_id_ = id;
    if (agents_section_ != nullptr) {
        const std::vector<std::string>& ordered = agents_section_->items();
        for (int i = 0; i < static_cast<int>(ordered.size()); ++i) {
            if (ordered[static_cast<std::size_t>(i)] == id) {
                agents_section_->set_selected_index(i);
                break;
            }
        }
    }
    refresh_all_agent_sidebar_panels();
    refresh_viewed_agent_chrome();
    sync_empty_state();
    request_chat_layout_refresh();
    flush_chat_layout(true);
    if (viewed_agent_interactive_ || question_prompt_active_) {
        focus_input();
    }
    app_.repaint_all();
}

void ChatApp::show_agent_transcript(int index) {
    if (agents_section_ == nullptr || index < 0 || index >= static_cast<int>(agents_section_->items().size())) {
        return;
    }
    const std::string id = agents_section_->items()[static_cast<std::size_t>(index)];
    open_agent_view(id);
}

void ChatApp::on_subagent_delta(const char* delta, void* user_data) {
    if (delta == nullptr || user_data == nullptr || delta[0] == '\0') {
        return;
    }
    auto* ctx = static_cast<SubAgentCallbackCtx*>(user_data);
    if (ctx->app == nullptr) {
        return;
    }
    std::lock_guard<std::mutex> lock(ctx->app->state_mu_);
    ctx->app->pending_subagent_streams_.push_back(SubAgentStreamUpdate{
        .agent_id = ctx->agent_id,
        .turn_index = ctx->turn_index,
        .delta = delta,
    });
}

void ChatApp::on_subagent_done(int ok, const char* error, const char* answer, void* user_data) {
    if (user_data == nullptr) {
        return;
    }
    auto* ctx = static_cast<SubAgentCallbackCtx*>(user_data);
    if (ctx->app == nullptr) {
        return;
    }
    std::lock_guard<std::mutex> lock(ctx->app->state_mu_);
    ctx->app->pending_subagent_streams_.push_back(SubAgentStreamUpdate{
        .agent_id = ctx->agent_id,
        .turn_index = ctx->turn_index,
        .finished = true,
        .ok = ok != 0,
        .error = error != nullptr ? std::string(error) : std::string{},
        .answer = answer != nullptr ? std::string(answer) : std::string{},
    });
}

void ChatApp::start_subagent_turn(const std::string& agent_id, const std::string& text) {
    if (agent_id.empty() || text.empty()) {
        return;
    }
    std::size_t turn_index = 0;
    const std::string sent_at = message_time_now_iso_utc();
    ChatTurn turn{
        .user = text,
        .user_sent_at = sent_at,
        .user_time_label = format_message_time_label(sent_at, message_time_clock_),
        .assistant = "",
        .assistant_author_label = agent_id,
        .status = TurnStatus::Running,
    };
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        if (viewed_agent_id_ == agent_id) {
            turn_index = turns_.size();
            turns_.push_back(turn);
            subagent_turns_[agent_id] = turns_;
        } else {
            auto& vec = subagent_turns_[agent_id];
            turn_index = vec.size();
            vec.push_back(turn);
        }
    }
    subagent_busy_[agent_id] = true;
    update_agent_live_status(agent_id, "running", "THINKING");
    publish_agent_state("");
    if (viewed_agent_id_ == agent_id) {
        ensure_turn_widgets(turn_index + 1);
        sync_turn_view(turn_index, turn, true, true, turn_index);
        sync_empty_state();
        flush_chat_layout(true);
        focus_input();
    }

    auto ctx = std::make_unique<SubAgentCallbackCtx>(SubAgentCallbackCtx{
        .app = this,
        .agent_id = agent_id,
        .turn_index = turn_index,
    });
    SubAgentCallbackCtx* raw_ctx = ctx.get();
    subagent_ctxs_.push_back(std::move(ctx));
    const uint64_t handle = taiji_handle_;
    subagent_threads_.emplace_back([handle, agent_id, text, raw_ctx]() {
        std::vector<char> id_buf(agent_id.begin(), agent_id.end());
        id_buf.push_back('\0');
        std::vector<char> goal_buf(text.begin(), text.end());
        goal_buf.push_back('\0');
        taiji_chat_agent(handle, id_buf.data(), goal_buf.data(), nullptr, &ChatApp::on_subagent_delta,
                         &ChatApp::on_subagent_done, raw_ctx);
    });
}

void ChatApp::submit_subagent_message(const std::string& agent_id, const std::string& text) {
    if (agent_id.empty() || text.empty()) {
        return;
    }
    if (subagent_busy_.count(agent_id) && subagent_busy_[agent_id]) {
        auto& q = subagent_queues_[agent_id];
        q.push_back(text);
        set_footer_status("Queued for " + agent_id + " (" + std::to_string(q.size()) + ")");
        return;
    }
    start_subagent_turn(agent_id, text);
}

void ChatApp::record_agent_message(const std::string& from, const std::string& to, const std::string& text,
                                   bool expect_reply, bool is_reply) {
    if (text.empty() && from.empty() && to.empty()) {
        return;
    }
    const std::string root_id = active_primary_agent_id_.empty() ? std::string("Taiji") : active_primary_agent_id_;
    const std::string out_label = is_reply
        ? (to.empty() ? ("● " + from) : ("→ Reply to " + to))
        : (expect_reply ? ("→ Message to " + to + " (expects reply)") : ("→ Message to " + to));
    const std::string in_label = is_reply
        ? ("← Reply from " + from)
        : (expect_reply ? ("← Message from " + from + " (expects reply)") : ("← Message from " + from));

    auto append_to_agent = [&](const std::string& agent_id, const std::string& label) {
        if (agent_id.empty()) {
            return;
        }
        if (agent_id == root_id || agent_id == "parent") {
            if (!is_viewing_subagent()) {
                std::size_t tidx = 0;
                {
                    std::lock_guard<std::mutex> lock(state_mu_);
                    if (turns_.empty()) {
                        turns_.push_back(ChatTurn{.status = TurnStatus::Running});
                    }
                    tidx = turns_.size() - 1;
                }
                ensure_turn_widgets(tidx + 1);
                if (tidx < turn_views_.size() && turn_views_[tidx].activity != nullptr) {
                    turn_views_[tidx].activity->add_agent_message(label, text);
                    ChatTurn t;
                    {
                        std::lock_guard<std::mutex> lock(state_mu_);
                        t = turns_[tidx];
                    }
                    sync_turn_view(tidx, t, false, false, tidx);
                    sync_empty_state();
                    request_chat_layout_refresh();
                }
            } else if (root_turns_backed_up_) {
                if (root_turns_backup_.empty()) {
                    root_turns_backup_.push_back(ChatTurn{.status = TurnStatus::Done});
                }
                const std::size_t tidx = root_turns_backup_.size() - 1;
                if (root_activity_backup_.size() <= tidx) {
                    root_activity_backup_.resize(tidx + 1);
                }
                if (root_activity_backup_[tidx] == nullptr) {
                    root_activity_backup_[tidx] = std::make_unique<ActivityLog>(thinking_style_, theme_.muted);
                }
                root_activity_backup_[tidx]->add_agent_message(label, text);
            }
            return;
        }

        const std::size_t tidx = ensure_live_subagent_turn(agent_id);
        // Remember for future opens via subagent_activity_ using a Thinking/AgentMessage-compatible entry.
        ToolEventUpdate ev;
        ev.kind = ToolEventUpdate::Kind::Thought;
        ev.turn_index = tidx;
        ev.subagent_id = agent_id;
        ev.tool_name = "agent_message";
        ev.args = label;
        ev.text = text;
        subagent_activity_[agent_id][tidx].push_back(ev);
        if (viewed_agent_id_ == agent_id) {
            ensure_turn_widgets(tidx + 1);
            if (tidx < turn_views_.size() && turn_views_[tidx].activity != nullptr) {
                turn_views_[tidx].activity->add_agent_message(label, text);
                ChatTurn t;
                {
                    std::lock_guard<std::mutex> lock(state_mu_);
                    if (tidx >= turns_.size()) {
                        turns_ = subagent_turns_[agent_id];
                    }
                    t = turns_[tidx];
                }
                sync_turn_view(tidx, t, false, false, tidx);
                sync_empty_state();
                request_chat_layout_refresh();
            }
        }
    };

    auto resolve_canonical = [&](const std::string& raw) -> std::string {
        auto ieq = [](const std::string& a, const std::string& b) {
            if (a.size() != b.size()) {
                return false;
            }
            for (std::size_t i = 0; i < a.size(); ++i) {
                if (std::tolower(static_cast<unsigned char>(a[i])) !=
                    std::tolower(static_cast<unsigned char>(b[i]))) {
                    return false;
                }
            }
            return true;
        };
        if (ieq(raw, root_id) || ieq(raw, "parent")) {
            return root_id;
        }
        for (const std::string& sid : live_subagent_ids_) {
            if (ieq(sid, raw)) {
                return sid;
            }
        }
        return raw;
    };

    const std::string canon_from = resolve_canonical(from);
    const std::string canon_to = to.empty() ? std::string{} : resolve_canonical(to);
    append_to_agent(canon_from, out_label);
    if (!canon_to.empty() && canon_to != canon_from) {
        append_to_agent(canon_to, in_label);
    }
}

void ChatApp::refresh_chat_header() {
    if (chat_header_ == nullptr) {
        return;
    }

    std::string session_name = "New Session";
    std::string project_name;

    if (taiji_handle_ != 0) {
        char* name = taiji_session_name(taiji_handle_);
        if (name != nullptr && name[0] != '\0') {
            session_name = name;
        }
        if (name != nullptr) {
            std::free(name);
        }

        char* work_dir = taiji_work_dir(taiji_handle_);
        if (work_dir != nullptr && work_dir[0] != '\0') {
            const std::string path(work_dir);
            const std::size_t slash = path.find_last_of('/');
            project_name = slash == std::string::npos ? path : path.substr(slash + 1);
            if (empty_state_ != nullptr) {
                empty_state_->set_workspace_path(path);
            }
            std::free(work_dir);
        }
    } else if (!session_label_.empty()) {
        session_name = session_label_;
    }

    chat_header_->set_project_name(project_name);
    chat_header_->set_session_name(session_name);
    std::string persona_chip;
    if (!template_display_name_.empty()) {
        if (!template_avatar_.empty()) {
            persona_chip += template_avatar_;
            persona_chip += ' ';
        }
        persona_chip += template_display_name_;
    }
    chat_header_->set_template_persona(persona_chip, template_theme_color_);
}

void ChatApp::trigger_empty_quick_action(int index) {
    static constexpr const char* kPrompts[] = {
        "Bitte indexiere die Codebase dieses Projekts.",
        "Generiere Tests für die wichtigsten Module in diesem Repo.",
        "Analysiere den aktuellen Git-Diff und fasse die Änderungen zusammen.",
    };
    if (index < 0 || index >= static_cast<int>(std::size(kPrompts))) {
        return;
    }
    submit_message(kPrompts[index]);
}

void ChatApp::sync_empty_state() {
    if (empty_state_ == nullptr || chat_scroll_ == nullptr) {
        return;
    }

    bool empty = true;
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        empty = turns_.empty();
    }
    if (is_current_session_compacting()) {
        empty = false;
    }

    if (empty_state_ != nullptr) {
        empty_state_->set_visible(empty);
    }
    if (middle_pane_ != nullptr) {
        middle_pane_->set_show_empty(empty);
    }
}

void ChatApp::refresh_session_sidebar() {
    refresh_chat_header();
}

void ChatApp::refresh_session_nav() {
    if (session_nav_ == nullptr) {
        return;
    }
    session_nav_->refresh(taiji_handle_);
}

void ChatApp::clear_turn_view(std::size_t index) {
    if (index >= turn_views_.size()) {
        return;
    }
    const TurnView& view = turn_views_[index];
    if (view.user != nullptr) {
        view.user->set_compact_summary(false);
        view.user->clear_compact_meta();
        view.user->set_author_label("");
        view.user->set_time_label("");
        view.user->set_text("");
    }
    if (view.thinking != nullptr) {
        view.thinking->set_active(false);
    }
    if (view.activity != nullptr) {
        view.activity->clear();
    }
    if (view.assistant_lead != nullptr) {
        view.assistant_lead->clear();
    }
    if (view.assistant != nullptr) {
        view.assistant->clear();
    }
    if (view.metrics != nullptr) {
        view.metrics->clear();
    }
    if (view.user_actions != nullptr) {
        view.user_actions->clear();
    }
    if (view.user != nullptr) {
        view.user->set_edit_highlight(false);
    }
}

void ChatApp::reload_turns_from_backend(bool preserve_queued) {
    if (taiji_handle_ == 0) {
        return;
    }

    char* raw = taiji_session_turns(taiji_handle_);
    if (raw == nullptr) {
        return;
    }
    const std::string json(raw);
    std::free(raw);

    std::vector<ChatTurn> loaded;
    std::vector<std::vector<std::string>> activity_by_turn;
    for (const std::string& object : chat_json::split_top_level_objects(json)) {
        ChatTurn turn;
        turn.user = chat_json::extract_top_level_string(object, "user");
        turn.user_kind = chat_json::extract_top_level_string(object, "user_kind");
        if (turn.user_kind == "compact") {
            const std::string stats_json = chat_json::extract_top_level_value(object, "compact_stats");
            if (!stats_json.empty() && stats_json.front() == '{') {
                const int64_t tok_before = chat_json::extract_top_level_int(stats_json, "tokens_before", 0);
                const int64_t tok_after = chat_json::extract_top_level_int(stats_json, "tokens_after", 0);
                const int64_t duration_ms = chat_json::extract_top_level_int(stats_json, "duration_ms", 0);
                if (tok_before > 0 || tok_after > 0) {
                    turn.has_compact_stats = true;
                    turn.compact_tokens_before = tok_before;
                    turn.compact_tokens_after = tok_after;
                    turn.compact_duration_ms = duration_ms;
                    const int64_t saved = tok_before > tok_after ? (tok_before - tok_after) : 0;
                    std::string label = "✦ Compacted · saved " + ui_format_compact_tokens(saved) + " tok ";
                    if (tok_before > 0 && saved > 0) {
                        const int64_t pct = (saved * 100 + tok_before / 2) / tok_before;
                        label += "(-" + std::to_string(pct) + "%)";
                    } else {
                        label += "(0%)";
                    }
                    if (duration_ms > 0) {
                        label += " · " + ui_format_elapsed_compact(duration_ms);
                    }
                    turn.compact_label = std::move(label);
                }
            }
        }
        turn.assistant = chat_json::extract_top_level_string(object, "assistant");
        turn.assistant_author_label = chat_json::extract_top_level_string(object, "assistant_author_label");
        turn.user_sent_at = chat_json::extract_top_level_string(object, "user_sent_at");
        if (!turn.user_sent_at.empty()) {
            turn.user_time_label = format_message_time_label(turn.user_sent_at, message_time_clock_);
        }
        turn.terminal_note = chat_json::extract_top_level_string(object, "terminal_note");
        const std::string term_sev = chat_json::extract_top_level_string(object, "terminal_severity");
        if (term_sev == "warning") {
            turn.terminal_severity = UiErrorSeverity::Warning;
        } else if (term_sev == "error") {
            turn.terminal_severity = UiErrorSeverity::Error;
        } else {
            turn.terminal_severity = UiErrorSeverity::Info;
        }
        if (!turn.terminal_note.empty() && turn.assistant.empty() && turn.terminal_severity == UiErrorSeverity::Info) {
            turn.status = TurnStatus::Cancelled;
        } else {
            turn.status = TurnStatus::Done;
        }
        const std::string metrics_json = chat_json::extract_top_level_value(object, "metrics");
        if (!metrics_json.empty() && metrics_json.front() == '{') {
            const int64_t total_ms = chat_json::extract_top_level_int(metrics_json, "total_duration_ms", 0);
            const std::string m_provider = chat_json::extract_top_level_string(metrics_json, "provider");
            const std::string m_model = chat_json::extract_top_level_string(metrics_json, "model");
            const std::string m_thinking = chat_json::extract_top_level_string(metrics_json, "thinking_level");
            if (total_ms > 0 || !m_provider.empty() || !m_model.empty() || !m_thinking.empty()) {
                turn.metrics.valid = total_ms > 0;
                turn.metrics.total_duration_ms = total_ms;
                turn.metrics.provider = m_provider;
                turn.metrics.model = m_model;
                turn.metrics.thinking_level = m_thinking;
                turn.metrics.wait_duration_ms =
                    chat_json::extract_top_level_int(metrics_json, "wait_duration_ms", 0);
                turn.metrics.thinking_duration_ms =
                    chat_json::extract_top_level_int(metrics_json, "thinking_duration_ms", 0);
                turn.metrics.generation_duration_ms =
                    chat_json::extract_top_level_int(metrics_json, "generation_duration_ms", 0);
                turn.metrics.output_tokens =
                    static_cast<int>(chat_json::extract_top_level_int(metrics_json, "output_tokens", 0));
                turn.metrics.input_tokens =
                    static_cast<int>(chat_json::extract_top_level_int(metrics_json, "input_tokens", 0));
                turn.metrics.estimated_cost_usd =
                    chat_json::extract_top_level_double(metrics_json, "estimated_cost_usd", 0.0);
                turn.metrics.had_thinking = chat_json::extract_top_level_bool(metrics_json, "had_thinking");
                turn.metrics.tokens_per_sec =
                    chat_json::extract_top_level_double(metrics_json, "tokens_per_sec", 0.0);
                turn.metrics.tool_calls =
                    static_cast<int>(chat_json::extract_top_level_int(metrics_json, "tool_calls", 0));
                turn.metrics.tool_duration_ms =
                    chat_json::extract_top_level_int(metrics_json, "tool_duration_ms", 0);
                turn.metrics.steps =
                    static_cast<int>(chat_json::extract_top_level_int(metrics_json, "steps", 0));
                turn.metrics.context_tokens =
                    static_cast<int>(chat_json::extract_top_level_int(metrics_json, "context_tokens", 0));
                turn.metrics.context_window =
                    static_cast<int>(chat_json::extract_top_level_int(metrics_json, "context_window", 0));
                turn.metrics.context_used_pct =
                    chat_json::extract_top_level_double(metrics_json, "context_used_pct", 0.0);
            }
        }
        if (!turn.user.empty()) {
            loaded.push_back(std::move(turn));
            const std::string activity_json = chat_json::extract_top_level_value(object, "activity");
            activity_by_turn.push_back(chat_json::split_top_level_objects(activity_json));
        }
    }

    std::vector<ChatTurn> preserved_queued;
    std::optional<std::size_t> preserved_editing_pos;
    if (preserve_queued) {
        std::lock_guard<std::mutex> lock(state_mu_);
        for (const std::size_t qidx : job_queue_) {
            if (qidx < turns_.size() && turns_[qidx].status == TurnStatus::Queued) {
                if (editing_queue_turn_.has_value() && *editing_queue_turn_ == qidx) {
                    preserved_editing_pos = preserved_queued.size();
                }
                preserved_queued.push_back(turns_[qidx]);
            }
        }
    }

    {
        std::lock_guard<std::mutex> lock(state_mu_);
        turns_ = std::move(loaded);
        job_queue_.clear();
        if (preserve_queued) {
            editing_queue_turn_.reset();
            for (std::size_t i = 0; i < preserved_queued.size(); ++i) {
                const std::size_t new_idx = turns_.size();
                if (preserved_editing_pos.has_value() && *preserved_editing_pos == i) {
                    editing_queue_turn_ = new_idx;
                }
                turns_.push_back(std::move(preserved_queued[i]));
                job_queue_.push_back(new_idx);
            }
        }
    }
    session_tool_counts_.clear();

    std::size_t turn_count = 0;
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        turn_count = turns_.size();
    }
    ensure_turn_widgets(turn_count);
    for (std::size_t idx = 0; idx < turn_views_.size(); ++idx) {
        if (idx < turn_count) {
            ChatTurn turn;
            {
                std::lock_guard<std::mutex> lock(state_mu_);
                turn = turns_[idx];
            }
            if (turn_views_[idx].activity != nullptr) {
                turn_views_[idx].activity->clear();
            }
            sync_turn_view(idx, turn, false, false, 0);
            bool loaded_activity = false;
            if (idx < activity_by_turn.size()) {
                for (const std::string& event_json : activity_by_turn[idx]) {
                    ToolEventUpdate update;
                    if (ChatApp::parse_tool_event(event_json, idx, update)) {
                        if (update.kind == ToolEventUpdate::Kind::ToolCall && !update.tool_name.empty()) {
                            session_tool_counts_[update.tool_name]++;
                        }
                        apply_tool_event(update, false);
                        loaded_activity = true;
                    }
                }
            }
            if (loaded_activity) {
                sync_turn_view(idx, turn, false, false, 0);
            }
        } else {
            clear_turn_view(idx);
        }
    }
    refresh_repos_sidebar();
    refresh_tools_sidebar();
    request_chat_layout_refresh();
    sync_empty_state();
    flush_chat_layout(true);
}

std::string ChatApp::current_session_id() const {
    if (!test_session_id_.empty()) {
        return test_session_id_;
    }
    if (taiji_handle_ == 0) {
        return {};
    }
    char* raw = taiji_session_id(taiji_handle_);
    if (raw == nullptr) {
        return {};
    }
    std::string id(raw);
    std::free(raw);
    return id;
}

bool ChatApp::is_worker_session_visible() const {
    if (!worker_busy_) {
        return false;
    }
    if (!detached_worker_.has_value()) {
        return true;
    }
    return worker_session_id_ == current_session_id();
}

void ChatApp::detach_worker_from_view(const std::string& project_root) {
    if (!worker_busy_ || detached_worker_.has_value()) {
        return;
    }
    const std::string session_id = current_session_id();
    if (session_id.empty() || session_id != worker_session_id_) {
        return;
    }
    std::lock_guard<std::mutex> lock(state_mu_);
    DetachedWorkerState detached;
    detached.session_id = session_id;
    detached.project_root = project_root;
    detached.turns = std::move(turns_);
    detached.job_queue = std::move(job_queue_);
    detached_worker_ = std::move(detached);
    turns_.clear();
    job_queue_.clear();
    has_active_turn_ = false;
}

bool ChatApp::try_reattach_worker_for_session(const std::string& session_id) {
    if (!detached_worker_.has_value() || detached_worker_->session_id != session_id) {
        return false;
    }
    if (!worker_busy_) {
        detached_worker_.reset();
        return false;
    }
    std::lock_guard<std::mutex> lock(state_mu_);
    turns_ = std::move(detached_worker_->turns);
    job_queue_ = std::move(detached_worker_->job_queue);
    detached_worker_.reset();
    has_active_turn_ = true;
    active_turn_index_ = worker_turn_index_;
    return true;
}

void ChatApp::apply_turns_to_chat_ui() {
    std::size_t turn_count = 0;
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        turn_count = turns_.size();
    }
    const bool worker_busy = worker_busy_ && has_active_turn_;
    const bool has_active_turn = has_active_turn_;
    const std::size_t active_turn = active_turn_index_;
    ensure_turn_widgets(turn_count);
    for (std::size_t idx = 0; idx < turn_views_.size(); ++idx) {
        if (idx < turn_count) {
            ChatTurn turn;
            {
                std::lock_guard<std::mutex> lock(state_mu_);
                turn = turns_[idx];
            }
            sync_turn_view(idx, turn, worker_busy, has_active_turn, active_turn);
        } else {
            clear_turn_view(idx);
        }
    }
    request_chat_layout_refresh();
    sync_empty_state();
    flush_chat_layout(true);
}

void ChatApp::switch_to_session(const std::string& project_root, const std::string& session_id) {
    if (taiji_handle_ == 0 || session_id.empty()) {
        return;
    }
    stash_new_session_composer_draft();
    cancel_edit_turn();
    if (worker_busy_ && is_worker_session_visible()) {
        detach_worker_from_view(project_root);
    } else if (!worker_busy_ && worker_.joinable()) {
        worker_.join();
    }

    char* error = nullptr;
    if (taiji_session_switch(taiji_handle_, const_cast<char*>(project_root.c_str()),
                             const_cast<char*>(session_id.c_str()), &error) == 0) {
        if (error != nullptr) {
            set_footer_status(ui_shell("status.failed_switch_session_prefix") + format_ui_error_inline(error));
            std::free(error);
        }
        return;
    }
    if (error != nullptr) {
        std::free(error);
    }

    close_agent_transcript_for_session_switch();
    thinking_choice_.clear();
    thinking_choice_model_.clear();
    chat_thinking_mode_.clear();
    model_card_model_.clear();
    model_card_pending_ = false;
    if (!try_reattach_worker_for_session(session_id)) {
        reload_turns_from_backend();
    } else {
        apply_turns_to_chat_ui();
    }
    refresh_input_model_info();
    refresh_session_sidebar();
    refresh_session_nav();
    refresh_context_sidebar();
    refresh_repos_sidebar();
    refresh_tools_sidebar();
    refresh_mcp_sidebar();
    refresh_skills_sidebar();
    refresh_decisions_sidebar();
    refresh_todos_sidebar();
    refresh_actor_state_from_backend();
    sync_compact_live_divider();
    sync_empty_state();
    if (is_current_session_compacting()) {
        set_footer_status("Compacting... │ Esc to stop");
    } else if (!worker_busy_ || !is_worker_session_visible()) {
        footer_text_ = ui_footer_shortcuts_for_state(vim_modal_enabled_, input_mode_);
        refresh_status_footer();
    } else {
        refresh_status_footer();
    }
    apply_composer_after_session_nav(project_root);
    restore_pending_permission_from_backend();
    focus_input();
}

void ChatApp::show_session_context_menu(const tuinator::Point& position, const std::string& project_root,
                                        const std::string& session_id) {
    if (session_context_menu_ == nullptr || project_root.empty()) {
        return;
    }

    SessionContextMenu* menu = session_context_menu_;
    const std::string settings_label = ui_tr("common", "app.settings_title");
    const std::string settings_text = settings_label.empty() ? "Settings" : settings_label;
    const std::string project = project_root;

    std::string target_title;
    std::optional<tuinator::Rect> target_rect;
    if (session_nav_ != nullptr) {
        target_title = session_nav_->target_title(project_root, session_id);
        target_rect = session_nav_->row_screen_rect(project_root, session_id);
    }
    if (target_title.empty()) {
        target_title = session_id.empty() ? std::filesystem::path(project_root).filename().string() : session_id;
    }
    menu->set_title(target_title);

    auto open_menu = [&]() {
        if (session_nav_ != nullptr) {
            session_nav_->set_context_target(project_root, session_id);
        }
        if (target_rect.has_value()) {
            menu->show_near(*target_rect, position);
        } else {
            menu->show(position);
        }
        app_.repaint_all();
    };

    if (session_id.empty()) {
        const std::string open_label = ui_shell("folder_menu.open");
        const std::string new_label = ui_shell("folder_menu.new_chat");
        const std::string delete_label = ui_shell("folder_menu.delete");
        const bool is_project = session_nav_ != nullptr && session_nav_->is_project(project);
        std::vector<SessionContextMenu::Item> items;
        items.push_back(SessionContextMenu::Item{
            open_label.empty() ? "Open folder" : open_label,
            [this, project]() { open_workspace_folder(project); },
            kNfFolderOpen,
            'o',
            false,
            false,
        });
        items.push_back(SessionContextMenu::Item{
            new_label.empty() ? "New chat" : new_label,
            [this, project]() { create_new_session(project); },
            kNfAdd,
            'n',
            false,
            false,
        });
        if (is_project) {
            const std::string add_repo_label = ui_shell("folder_menu.add_repo");
            items.push_back(SessionContextMenu::Item{
                add_repo_label.empty() ? "Add Repo" : add_repo_label,
                [this, project]() { prompt_add_project_repo(project); },
                kNfGit,
                'r',
                false,
                false,
            });
            items.push_back(SessionContextMenu::Item{
                "Add Source",
                [this, project]() { open_settings_sources_add(project); },
                kNfFilePlus,
                'a',
                false,
                false,
            });
        }
        items.push_back(SessionContextMenu::Item{
            settings_text,
            [this, project]() {
                open_workspace_folder(project);
                open_settings_surface(SettingsModal::Surface::Project);
            },
            kNfSettings,
            's',
            false,
            false,
        });
        const std::string delete_text = delete_label.empty() ? "Remove" : delete_label;
        items.push_back(SessionContextMenu::make_confirm_delete_item(
            menu, position, delete_text, [this, project]() { delete_project(project); },
            [this]() { app_.repaint_all(); }));
        menu->set_items(std::move(items));
        open_menu();
        return;
    }

    const std::string id = session_id;
    const std::string delete_text =
        ui_shell("session_menu.delete").empty() ? "Delete" : ui_shell("session_menu.delete");
    menu->set_items({
        SessionContextMenu::Item{
            ui_shell("session_menu.open").empty() ? "Open" : ui_shell("session_menu.open"),
            [this, project, id]() { switch_to_session(project, id); },
            kNfChat,
            'o',
            false,
            false,
        },
        SessionContextMenu::Item{
            settings_text,
            [this, project, id]() {
                switch_to_session(project, id);
                open_settings_surface(SettingsModal::Surface::Chat);
            },
            kNfSettings,
            's',
            false,
            false,
        },
        SessionContextMenu::make_confirm_delete_item(
            menu, position, delete_text, [this, project, id]() { delete_session(project, id); },
            [this]() { app_.repaint_all(); }),
    });
    open_menu();
}

void ChatApp::delete_project(const std::string& project_root) {
    if (taiji_handle_ == 0 || project_root.empty()) {
        return;
    }

    const std::string project = normalize_project_root(project_root);
    const bool deleting_current = !project.empty() && project == normalize_project_root("");

    if (deleting_current && worker_busy_ && is_worker_session_visible()) {
        taiji_cancel(taiji_handle_);
        detached_worker_.reset();
        if (worker_.joinable()) {
            worker_.join();
        }
        worker_busy_ = false;
        has_active_turn_ = false;
    }

    char* error = nullptr;
    if (taiji_project_delete(taiji_handle_, const_cast<char*>(project_root.c_str()), &error) == 0) {
        if (error != nullptr) {
            set_footer_status(ui_shell("status.failed_delete_session_prefix") + format_ui_error_inline(error));
            std::free(error);
        }
        return;
    }
    if (error != nullptr) {
        std::free(error);
    }

    new_session_composer_drafts_.erase(project);

    if (deleting_current) {
        close_agent_transcript_for_session_switch();
        {
            std::lock_guard<std::mutex> lock(state_mu_);
            turns_.clear();
            job_queue_.clear();
        }
        for (std::size_t idx = 0; idx < turn_views_.size(); ++idx) {
            clear_turn_view(idx);
        }
        request_chat_layout_refresh();
        flush_chat_layout(true);
        reload_turns_from_backend();
        sync_empty_state();
        refresh_decisions_sidebar();
        refresh_todos_sidebar();
        refresh_actor_state_from_backend();
    }

    refresh_session_sidebar();
    refresh_session_nav();
    refresh_context_sidebar();
    refresh_status_footer();
    focus_input();
}

void ChatApp::delete_session(const std::string& project_root, const std::string& session_id) {
    if (taiji_handle_ == 0 || session_id.empty()) {
        return;
    }
    const bool worker_targets_session =
        worker_busy_ &&
        (worker_session_id_ == session_id ||
         (detached_worker_.has_value() && detached_worker_->session_id == session_id));
    if (worker_targets_session) {
        taiji_cancel(taiji_handle_);
        detached_worker_.reset();
        if (worker_.joinable()) {
            worker_.join();
        }
        worker_busy_ = false;
        has_active_turn_ = false;
    }

    char* current_id = taiji_session_id(taiji_handle_);
    const bool deleting_current = current_id != nullptr && session_id == current_id;
    if (current_id != nullptr) {
        std::free(current_id);
    }

    char* error = nullptr;
    if (taiji_session_delete(taiji_handle_, const_cast<char*>(project_root.c_str()),
                             const_cast<char*>(session_id.c_str()), &error) == 0) {
        if (error != nullptr) {
            set_footer_status(ui_shell("status.failed_delete_session_prefix") + format_ui_error_inline(error));
            std::free(error);
        }
        return;
    }
    if (error != nullptr) {
        std::free(error);
    }

    if (deleting_current) {
        close_agent_transcript_for_session_switch();
        {
            std::lock_guard<std::mutex> lock(state_mu_);
            turns_.clear();
            job_queue_.clear();
        }
        for (std::size_t idx = 0; idx < turn_views_.size(); ++idx) {
            clear_turn_view(idx);
        }
        request_chat_layout_refresh();
        flush_chat_layout(true);
        reload_turns_from_backend();
        sync_empty_state();
        refresh_decisions_sidebar();
        refresh_todos_sidebar();
        refresh_actor_state_from_backend();
    }

    refresh_session_sidebar();
    refresh_session_nav();
    refresh_context_sidebar();
    refresh_status_footer();
    focus_input();
}

namespace {

std::optional<std::string> read_picker_line(const char* command) {
    FILE* pipe = popen(command, "r");
    if (pipe == nullptr) {
        return std::nullopt;
    }
    std::string line;
    char buffer[4096];
    while (const char* chunk = std::fgets(buffer, static_cast<int>(sizeof(buffer)), pipe)) {
        line += chunk;
    }
    pclose(pipe);
    while (!line.empty() && (line.back() == '\n' || line.back() == '\r')) {
        line.pop_back();
    }
    if (line.empty()) {
        return std::nullopt;
    }
    return line;
}

std::optional<std::string> pick_directory_dialog() {
    auto run_cmd = [](const char* command, int* exit_code) -> std::string {
        FILE* pipe = popen(command, "r");
        if (pipe == nullptr) {
            if (exit_code != nullptr) {
                *exit_code = -1;
            }
            return {};
        }
        std::string line;
        char buffer[4096];
        while (const char* chunk = std::fgets(buffer, static_cast<int>(sizeof(buffer)), pipe)) {
            line += chunk;
        }
        const int status = pclose(pipe);
        if (exit_code != nullptr) {
            *exit_code = WIFEXITED(status) ? WEXITSTATUS(status) : -1;
        }
        while (!line.empty() && (line.back() == '\n' || line.back() == '\r')) {
            line.pop_back();
        }
        return line;
    };
    int rc = 0;
    std::string path = run_cmd("zenity --file-selection --directory </dev/null 2>/dev/null", &rc);
    if (!path.empty()) {
        return path;
    }
    if (rc == 1) {
        return std::nullopt;
    }
    if (auto fallback = read_picker_line("kdialog --getexistingdirectory . </dev/null 2>/dev/null")) {
        return fallback;
    }
    return std::nullopt;
}

} // namespace

void ChatApp::launch_async_attach_picker(const std::string& kind) {
    auto state = async_attach_pick_;
    bool expected = false;
    if (!state->busy.compare_exchange_strong(expected, true)) {
        return;
    }
    std::thread([state, kind]() {
        auto run_cmd = [](const char* command, int* exit_code) -> std::string {
            FILE* pipe = popen(command, "r");
            if (pipe == nullptr) {
                if (exit_code != nullptr) {
                    *exit_code = -1;
                }
                return {};
            }
            std::string line;
            char buffer[4096];
            while (const char* chunk = std::fgets(buffer, static_cast<int>(sizeof(buffer)), pipe)) {
                line += chunk;
            }
            const int status = pclose(pipe);
            if (exit_code != nullptr) {
                *exit_code = WIFEXITED(status) ? WEXITSTATUS(status) : -1;
            }
            while (!line.empty() && (line.back() == '\n' || line.back() == '\r')) {
                line.pop_back();
            }
            return line;
        };

        std::string path;
        int rc = 0;
        if (kind == "folder") {
            path = run_cmd("zenity --file-selection --directory </dev/null 2>/dev/null", &rc);
            if (path.empty() && rc != 1) {
                path = run_cmd("kdialog --getexistingdirectory . </dev/null 2>/dev/null", nullptr);
            }
        } else if (kind == "image") {
            path = run_cmd(
                "zenity --file-selection --file-filter='Images | *.png *.jpg *.jpeg *.webp *.gif *.bmp' </dev/null 2>/dev/null",
                &rc);
            if (path.empty() && rc != 1) {
                path = run_cmd(
                    "kdialog --getopenfilename . '*.png *.jpg *.jpeg *.webp *.gif *.bmp' </dev/null 2>/dev/null",
                    nullptr);
            }
        } else {
            path = run_cmd("zenity --file-selection </dev/null 2>/dev/null", &rc);
            if (path.empty() && rc != 1) {
                path = run_cmd("kdialog --getopenfilename . </dev/null 2>/dev/null", nullptr);
            }
        }

        if (!path.empty()) {
            std::lock_guard<std::mutex> lock(state->mu);
            state->completed.push_back({kind, std::move(path)});
        }
        state->busy.store(false);
    }).detach();
}

bool ChatApp::poll_async_attach_picks() {
    std::vector<PendingAttachPick> picks;
    {
        std::lock_guard<std::mutex> lock(async_attach_pick_->mu);
        if (async_attach_pick_->completed.empty()) {
            return false;
        }
        picks.swap(async_attach_pick_->completed);
    }
    if (message_composer_ == nullptr) {
        return false;
    }
    bool changed = false;
    for (const PendingAttachPick& pick : picks) {
        if (pick.path.empty()) {
            continue;
        }
        if (pick.kind == "folder") {
            if (message_composer_->attach_folder_path(pick.path)) {
                changed = true;
            }
        } else if (pick.kind == "image") {
            if (message_composer_->attach_image_path_async(pick.path)) {
                changed = true;
            }
        } else {
            if (message_composer_->attach_file_path(pick.path)) {
                changed = true;
            }
        }
    }
    if (changed) {
        sync_prompt_and_chat_layout();
        app_.repaint_all();
    }
    return changed;
}

void ChatApp::prompt_create_project() {
    if (taiji_handle_ == 0 || new_project_modal_ == nullptr) {
        return;
    }
    new_project_modal_->open([this](const std::string& name) {
        create_standalone_project(name);
    });
    app_.repaint_all();
}

void ChatApp::create_standalone_project(const std::string& name) {
    if (taiji_handle_ == 0 || name.empty()) {
        return;
    }
    cancel_edit_turn();
    if (worker_busy_) {
        taiji_cancel(taiji_handle_);
    }
    if (worker_.joinable()) {
        worker_.join();
    }
    for (std::thread& t : subagent_threads_) {
        if (t.joinable()) {
            t.join();
        }
    }
    subagent_threads_.clear();
    subagent_ctxs_.clear();
    worker_busy_ = false;
    has_active_turn_ = false;

    char* error = nullptr;
    if (taiji_project_create(taiji_handle_, const_cast<char*>(name.c_str()), &error) == 0) {
        if (error != nullptr) {
            set_footer_status(std::string("Could not create project: ") + format_ui_error_inline(error));
            std::free(error);
        }
        return;
    }
    if (error != nullptr) {
        std::free(error);
    }

    close_agent_transcript_for_session_switch();
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        turns_.clear();
        job_queue_.clear();
    }
    for (std::size_t idx = 0; idx < turn_views_.size(); ++idx) {
        clear_turn_view(idx);
    }
    request_chat_layout_refresh();
    flush_chat_layout(true);
    reload_turns_from_backend();
    refresh_session_sidebar();
    refresh_session_nav();
    refresh_context_sidebar();
    refresh_status_footer();
    set_footer_status("Created project: " + name);
    focus_input();
}

void ChatApp::prompt_add_workspace_folder() {
    if (taiji_handle_ == 0) {
        return;
    }
    const std::optional<std::string> path = pick_directory_dialog();
    if (!path.has_value() || path->empty()) {
        return;
    }
    open_workspace_folder(*path);
}

std::optional<std::string> ChatApp::pick_repo_directory() {
    return pick_directory_dialog();
}

void ChatApp::prompt_add_project_repo(const std::string& project_root) {
    if (taiji_handle_ == 0 || project_root.empty()) {
        return;
    }
    const std::optional<std::string> path = pick_directory_dialog();
    if (!path.has_value() || path->empty()) {
        return;
    }
    char* error = nullptr;
    const int ok = taiji_project_add_repo(
        taiji_handle_,
        const_cast<char*>(project_root.c_str()),
        const_cast<char*>(path->c_str()),
        const_cast<char*>(""),
        &error);
    if (ok == 0) {
        if (error != nullptr) {
            set_footer_status(std::string("Could not add repository: ") + format_ui_error_inline(error));
            std::free(error);
        }
        return;
    }
    if (error != nullptr) {
        std::free(error);
    }
    std::string label = *path;
    const std::size_t slash = label.find_last_of("/\\");
    if (slash != std::string::npos && slash + 1 < label.size()) {
        label = label.substr(slash + 1);
    }
    set_footer_status("Added repository: " + label);
    refresh_repos_sidebar();
}

void ChatApp::open_workspace_folder(const std::string& path) {
    if (taiji_handle_ == 0 || path.empty()) {
        return;
    }
    cancel_edit_turn();
    if (worker_busy_) {
        taiji_cancel(taiji_handle_);
    }
    if (worker_.joinable()) {
        worker_.join();
    }
    for (std::thread& t : subagent_threads_) {
        if (t.joinable()) {
            t.join();
        }
    }
    subagent_threads_.clear();
    subagent_ctxs_.clear();
    worker_busy_ = false;
    has_active_turn_ = false;

    char* error = nullptr;
    if (taiji_workspace_open(taiji_handle_, const_cast<char*>(path.c_str()), &error) == 0) {
        if (error != nullptr) {
            const std::string prefix = ui_shell("status.failed_open_folder_prefix");
            set_footer_status((prefix.empty() ? "Could not open folder: " : prefix) + format_ui_error_inline(error));
            std::free(error);
        }
        return;
    }
    if (error != nullptr) {
        std::free(error);
    }

    close_agent_transcript_for_session_switch();
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        turns_.clear();
        job_queue_.clear();
    }
    for (std::size_t idx = 0; idx < turn_views_.size(); ++idx) {
        clear_turn_view(idx);
    }
    request_chat_layout_refresh();
    flush_chat_layout(true);
    reload_turns_from_backend();

    thinking_choice_.clear();
    thinking_choice_model_.clear();
    chat_thinking_mode_.clear();
    model_card_model_.clear();
    model_card_pending_ = false;
    refresh_input_model_info();
    refresh_session_sidebar();
    refresh_session_nav();
    refresh_context_sidebar();
    refresh_repos_sidebar();
    refresh_tools_sidebar();
    refresh_mcp_sidebar();
    refresh_skills_sidebar();
    refresh_decisions_sidebar();
    refresh_todos_sidebar();
    refresh_actor_state_from_backend();
    refresh_status_footer();
    refresh_chat_header();
    sync_empty_state();
    focus_input();
}

bool ChatApp::session_is_draft() const {
    return taiji_handle_ != 0 && taiji_session_is_draft(taiji_handle_) != 0;
}

std::string ChatApp::current_session_name() const {
    if (taiji_handle_ == 0) {
        return {};
    }
    char* name = taiji_session_name(taiji_handle_);
    std::string out = name != nullptr ? name : "";
    if (name != nullptr) {
        std::free(name);
    }
    return out;
}

std::string ChatApp::normalize_project_root(const std::string& project_root) const {
    std::string path = project_root;
    if (path.empty() && taiji_handle_ != 0) {
        char* work = taiji_work_dir(taiji_handle_);
        path = work != nullptr ? std::string(work) : std::string();
        if (work != nullptr) {
            std::free(work);
        }
    }
    if (path.empty()) {
        return path;
    }
    std::error_code ec;
    const std::filesystem::path canon = std::filesystem::weakly_canonical(std::filesystem::path(path), ec);
    return ec ? path : canon.string();
}

void ChatApp::stash_new_session_composer_draft() {
    if (!session_is_draft() || input_ == nullptr) {
        return;
    }
    const std::string key = normalize_project_root("");
    if (key.empty()) {
        return;
    }
    new_session_composer_drafts_[key] = input_->value();
}

void ChatApp::apply_composer_after_session_nav(const std::string& project_root) {
    if (input_ == nullptr) {
        return;
    }
    if (session_is_draft()) {
        const std::string key = normalize_project_root(project_root);
        const auto it = new_session_composer_drafts_.find(key);
        input_->set_value(it != new_session_composer_drafts_.end() ? it->second : "");
    } else {
        input_->set_value("");
    }
    if (message_composer_ != nullptr) {
        message_composer_->notify_input_changed(input_->value());
    }
}

void ChatApp::create_new_session(const std::string& project_root) {
    if (taiji_handle_ == 0) {
        return;
    }
    stash_new_session_composer_draft();
    cancel_edit_turn();
    if (worker_busy_) {
        taiji_cancel(taiji_handle_);
    }
    if (worker_.joinable()) {
        worker_.join();
    }
    for (std::thread& t : subagent_threads_) {
        if (t.joinable()) {
            t.join();
        }
    }
    subagent_threads_.clear();
    subagent_ctxs_.clear();
    worker_busy_ = false;
    has_active_turn_ = false;

    char* error = nullptr;
    const char* root_arg = project_root.empty() ? nullptr : project_root.c_str();
    if (taiji_session_new(taiji_handle_, const_cast<char*>(root_arg), &error) == 0) {
        if (error != nullptr) {
            set_footer_status(ui_shell("status.failed_create_session_prefix") + format_ui_error_inline(error));
            std::free(error);
        }
        return;
    }
    if (error != nullptr) {
        std::free(error);
    }

    close_agent_transcript_for_session_switch();
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        turns_.clear();
        job_queue_.clear();
    }
    for (std::size_t idx = 0; idx < turn_views_.size(); ++idx) {
        clear_turn_view(idx);
    }
    request_chat_layout_refresh();
    flush_chat_layout(true);

    if (!project_root.empty() && session_nav_ != nullptr) {
        session_nav_->expand_project(project_root);
    }

    thinking_choice_.clear();
    thinking_choice_model_.clear();
    chat_thinking_mode_.clear();
    model_card_model_.clear();
    model_card_pending_ = false;
    refresh_input_model_info();
    refresh_session_sidebar();
    refresh_session_nav();
    refresh_context_sidebar();
    refresh_repos_sidebar();
    refresh_tools_sidebar();
    refresh_mcp_sidebar();
    refresh_skills_sidebar();
    refresh_decisions_sidebar();
    refresh_todos_sidebar();
    refresh_actor_state_from_backend();
    refresh_status_footer();
    sync_empty_state();
    apply_composer_after_session_nav(project_root);
    if (session_nav_ != nullptr) {
        const std::string explicit_name = current_session_name();
        session_nav_->set_draft_title(
            explicit_name.empty() ? (input_ != nullptr ? input_->value() : "") : explicit_name);
    }
    focus_input();
}

void ChatApp::on_job_finished(std::size_t turn_index, bool ok, const std::string& error, const std::string& answer) {
    flush_stream_typing_backlog();
    std::optional<std::size_t> pending_regen;
    const bool worker_was_detached =
        detached_worker_.has_value() && worker_session_id_ == detached_worker_->session_id;
    const bool worker_visible = is_worker_session_visible();
    // worker_visible must be captured before clearing worker_busy_/has_active_turn_.
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        pending_regen = pending_regenerate_turn_;
        std::vector<ChatTurn>* turn_store = &turns_;
        if (worker_was_detached) {
            turn_store = &detached_worker_->turns;
        }
        if (turn_index < turn_store->size()) {
            ChatTurn& turn = (*turn_store)[turn_index];
            if (ok) {
                const bool has_split = !turn.assistant_preamble.empty();
                if (!has_split && turn.assistant.empty() && !answer.empty()) {
                    turn.assistant = answer;
                } else if (has_split && turn.assistant.empty() && !answer.empty()) {
                    turn.assistant = answer;
                } else if (!has_split && turn.assistant.empty() && turn.assistant_preamble.empty()) {
                    turn.assistant = "(no response)";
                }
                turn.versions.push_back(combined_assistant_text(turn.assistant_preamble, turn.assistant));
                turn.active_version = turn.versions.size() - 1;
                turn.status = TurnStatus::Done;
                const std::string prev_provider = turn.metrics.provider;
                const std::string prev_model = turn.metrics.model;
                const std::string prev_thinking = turn.metrics.thinking_level;
                turn.metrics = {};
                turn.metrics.provider = prev_provider;
                turn.metrics.model = prev_model;
                turn.metrics.thinking_level = prev_thinking;
                if (taiji_handle_ != 0) {
                    taiji_turn_metrics_t raw{};
                    if (taiji_last_turn_metrics(taiji_handle_, &raw) != 0) {
                        turn.metrics.valid = true;
                        turn.metrics.total_duration_ms = raw.total_duration_ms;
                        turn.metrics.wait_duration_ms = raw.wait_duration_ms;
                        turn.metrics.thinking_duration_ms = raw.thinking_duration_ms;
                        turn.metrics.generation_duration_ms = raw.generation_duration_ms;
                        turn.metrics.output_tokens = raw.output_tokens;
                        turn.metrics.input_tokens = raw.input_tokens;
                        turn.metrics.estimated_cost_usd = raw.estimated_cost_usd;
                        turn.metrics.tokens_per_sec = raw.tokens_per_sec;
                        turn.metrics.had_thinking = raw.had_thinking != 0;
                        turn.metrics.tool_calls = raw.tool_calls;
                        turn.metrics.tool_duration_ms = raw.tool_duration_ms;
                        turn.metrics.steps = raw.steps;
                        turn.metrics.context_tokens = raw.context_tokens;
                        turn.metrics.context_window = raw.context_window;
                        turn.metrics.context_used_pct = raw.context_used_pct;
                    }
                }
                turn.terminal_note.clear();
                turn.terminal_raw_error.clear();
                turn.terminal_details_expanded = false;
                turn.terminal_severity = UiErrorSeverity::Info;
            } else if (is_cancellation_error(error)) {
                const bool regen_cancel =
                    pending_regen.has_value() && *pending_regen == turn_index;
                turn.terminal_raw_error.clear();
                turn.terminal_details_expanded = false;
                turn.terminal_severity = UiErrorSeverity::Info;
                if (regen_cancel) {
                    turn.status = TurnStatus::Running;
                    turn.terminal_note.clear();
                } else if (turn.assistant.empty() && turn.assistant_preamble.empty()) {
                    if (!turn.versions.empty()) {
                        turn.active_version = turn.versions.size() - 1;
                        turn.assistant = turn.versions[turn.active_version];
                        turn.status = TurnStatus::Done;
                        turn.terminal_note = "⊘ Stopped by user";
                    } else {
                        turn.status = TurnStatus::Cancelled;
                        turn.assistant.clear();
                        turn.terminal_note = "⊘ Canceled before response";
                    }
                } else {
                    turn.status = TurnStatus::Done;
                    turn.terminal_note = "⊘ Stopped by user";
                    if (turn.metrics.output_tokens > 0) {
                        turn.terminal_note += " · " + std::to_string(turn.metrics.output_tokens) + " tok";
                    }
                }
            } else {
                // Preserve any streamed partial text and thinking/tool steps!
                const FormattedUiError fe = format_ui_error(error, turn.metrics.provider);
                turn.terminal_note = fe.icon + " " + fe.summary;
                turn.terminal_severity = fe.severity;
                turn.terminal_raw_error = fe.raw_detail;
                turn.terminal_details_expanded = false;
                turn.status = TurnStatus::Done;
            }
        }
    }

    if (worker_.joinable()) {
        worker_.join();
    }
    for (std::thread& t : subagent_threads_) {
        if (t.joinable()) {
            t.join();
        }
    }
    subagent_threads_.clear();
    subagent_ctxs_.clear();

    has_active_turn_ = false;
    worker_busy_ = false;
    pending_agent_questions_.erase("");
    hide_question_prompt();
    pending_ask_user_args_.erase(turn_index);
    if (worker_visible && !active_primary_agent_id_.empty()) {
        agent_active_tool_.erase(active_primary_agent_id_);
        agent_active_children_.erase(active_primary_agent_id_);
        if (ok) {
            update_agent_live_status(active_primary_agent_id_, "done", "DONE");
        } else if (is_cancellation_error(error)) {
            update_agent_live_status(active_primary_agent_id_, "idle", "IDLE");
        } else {
            update_agent_live_status(active_primary_agent_id_, "error", "ERROR");
        }
        publish_agent_state("");
    }

    const std::string finished_session_id = worker_session_id_;
    const std::string finished_session_label = worker_session_label_;
    if (session_nav_ != nullptr && !finished_session_id.empty()) {
        session_nav_->set_session_generating(finished_session_id, false);
        if (ok) {
            session_nav_->notify_session_generation_complete(finished_session_id);
        }
    }
    if (ok && worker_visible && chat_header_ != nullptr) {
        chat_header_->trigger_response_ready_pulse();
    }
    if (ok && !worker_visible && !finished_session_label.empty()) {
        const std::string tmpl = ui_shell("status.response_ready_in_session");
        if (!tmpl.empty()) {
            set_footer_status(ui_format(tmpl, "name", finished_session_label));
        } else {
            set_footer_status(finished_session_label + " — ready");
        }
    }
    worker_session_id_.clear();
    worker_session_label_.clear();

    if (worker_visible) {
        ensure_turn_widgets(turn_index + 1);
        if (turn_index < turn_views_.size() && turn_views_[turn_index].activity != nullptr) {
            turn_views_[turn_index].activity->finish_all();
        }

        refresh_turn_view(turn_index);
        flush_chat_layout(true);
    }

    refresh_session_sidebar();
    refresh_session_nav();
    if (worker_visible) {
        {
            std::lock_guard<std::mutex> lock(state_mu_);
            if (turn_index < turns_.size() && turns_[turn_index].metrics.valid &&
                turns_[turn_index].metrics.tokens_per_sec > 0) {
                last_gen_tok_per_sec_ = turns_[turn_index].metrics.tokens_per_sec;
            }
        }
        refresh_context_sidebar();
        refresh_skills_sidebar();
        refresh_actor_state_from_backend();
        refresh_queue_ui(true);
        focus_input();
        if (!ok && !is_cancellation_error(error)) {
            const std::string formatted = format_ui_error_inline(error);
            set_footer_status(formatted.empty() ? ui_shell("status.request_failed") : formatted);
        }
    } else {
        refresh_queue_ui(true);
    }

    if (pending_regenerate_turn_.has_value()) {
        const std::size_t regenerate_index = *pending_regenerate_turn_;
        std::optional<std::string> goal = pending_regenerate_goal_;
        pending_regenerate_turn_ = std::nullopt;
        pending_regenerate_goal_.reset();
        if (goal.has_value()) {
            start_regenerate(regenerate_index, &*goal);
        } else {
            start_regenerate(regenerate_index);
        }
        return;
    }

    pump_worker();
}

std::size_t ChatApp::ensure_live_subagent_turn(const std::string& id, const std::string& prompt) {
    auto& vec = subagent_turns_[id];
    auto& act = subagent_activity_[id];
    if (!prompt.empty()) {
        if (!vec.empty() && vec.back().user == prompt && vec.back().status == TurnStatus::Running) {
            if (act.size() < vec.size()) {
                act.resize(vec.size());
            }
            return vec.size() - 1;
        }
        const std::string sent_at = message_time_now_iso_utc();
        ChatTurn turn{
            .user = prompt,
            .user_sent_at = sent_at,
            .user_time_label = format_message_time_label(sent_at, message_time_clock_),
            .assistant = "",
            .assistant_author_label = id,
            .status = TurnStatus::Running,
        };
        vec.push_back(std::move(turn));
        act.resize(vec.size());
        return vec.size() - 1;
    }
    if (vec.empty()) {
        ChatTurn turn{
            .assistant = "",
            .assistant_author_label = id,
            .status = TurnStatus::Running,
        };
        vec.push_back(std::move(turn));
        act.resize(vec.size());
    } else if (act.size() < vec.size()) {
        act.resize(vec.size());
    }
    return vec.size() - 1;
}

void ChatApp::route_subagent_tool_event(const ToolEventUpdate& update) {
    const std::string& sub_id = update.subagent_id;
    if (sub_id.empty()) {
        return;
    }
    const std::size_t tidx = ensure_live_subagent_turn(sub_id);
    ToolEventUpdate stored = update;
    stored.turn_index = tidx;
    subagent_activity_[sub_id][tidx].push_back(stored);

    // Keep AGENTS panel live status accurate even when the primary worker is idle.
    switch (update.kind) {
    case ToolEventUpdate::Kind::ToolCall:
        if (!update.tool_name.empty()) {
            agent_tool_counts_[sub_id][update.tool_name]++;
        }
        if (update.is_ask_user || update.tool_name == "ask_user") {
            update_agent_live_status(sub_id, "waiting", "ASKING");
        } else {
            agent_active_tool_[sub_id] = update.tool_name;
            if (has_pending_question_for_agent(sub_id)) {
                update_agent_live_status(sub_id, "waiting", "ASKING");
            } else if (update.tool_name == "delegate_task") {
                update_agent_live_status(sub_id, "waiting", "WAITING");
            } else {
                update_agent_live_status(sub_id, "running", "TOOL:" + shorten_agent_tool_name(update.tool_name));
            }
        }
        publish_agent_state("");
        if (active_sidebar_agent_id() == sub_id) {
            refresh_all_agent_sidebar_panels();
        }
        break;
    case ToolEventUpdate::Kind::Observation: {
        agent_active_tool_.erase(sub_id);
        if (has_pending_question_for_agent(sub_id)) {
            update_agent_live_status(sub_id, "waiting", "ASKING");
        } else {
            const auto cit = agent_active_children_.find(sub_id);
            if (cit != agent_active_children_.end() && !cit->second.empty()) {
                update_agent_live_status(sub_id, "waiting", "WAITING");
            } else {
                update_agent_live_status(sub_id, "running", "THINKING");
            }
        }
        publish_agent_state("");
        break;
    }
    default:
        break;
    }

    if (viewed_agent_id_ == sub_id) {
        ChatTurn current;
        {
            std::lock_guard<std::mutex> lock(state_mu_);
            if (tidx >= turns_.size()) {
                turns_ = subagent_turns_[sub_id];
            }
            current = turns_[tidx];
        }
        const bool live_busy = (subagent_busy_.count(sub_id) && subagent_busy_[sub_id]) ||
                               (agent_live_status_.count(sub_id) && agent_live_status_[sub_id].first == "running");
        const bool active = live_busy && current.status == TurnStatus::Running;
        ensure_turn_widgets(tidx + 1);
        sync_turn_view(tidx, current, active, active, tidx);
        apply_tool_event(stored, false);
        sync_turn_view(tidx, current, active, active, tidx);
        sync_empty_state();
        request_chat_layout_refresh();
        scroll_chat_to_bottom(false);
    }
}

void ChatApp::apply_tool_event(const ToolEventUpdate& update, bool update_live_agent_status) {
    ensure_turn_widgets(update.turn_index + 1);
    if (update.turn_index >= turn_views_.size()) {
        return;
    }
    TurnView& view = turn_views_[update.turn_index];
    if (view.activity == nullptr) {
        return;
    }
    const bool live_status = update_live_agent_status && worker_busy_ && is_worker_session_visible();
    switch (update.kind) {
    case ToolEventUpdate::Kind::ToolCall: {
        if (update_live_agent_status && update.subagent_id.empty() && !update.tool_name.empty()) {
            session_tool_counts_[update.tool_name]++;
            if (is_sidebar_root_agent()) {
                refresh_tools_sidebar();
            }
        }
        const std::string agent_id = update.subagent_id.empty() ? active_primary_agent_id_ : update.subagent_id;
        if (update.is_ask_user || update.tool_name == "ask_user") {
            pending_ask_user_args_[update.turn_index] = update.args;
            if (live_status && !agent_id.empty()) {
                update_agent_live_status(agent_id, "waiting", "ASKING");
                publish_agent_state("");
            }
            break;
        }
        if (live_status && !agent_id.empty()) {
            agent_active_tool_[agent_id] = update.tool_name;
            if (has_pending_question_for_agent(agent_id)) {
                update_agent_live_status(agent_id, "waiting", "ASKING");
            } else if (update.tool_name == "delegate_task") {
                update_agent_live_status(agent_id, "waiting", "WAITING");
            } else {
                update_agent_live_status(agent_id, "running", "TOOL:" + shorten_agent_tool_name(update.tool_name));
            }
            publish_agent_state("");
        }
        view.activity->start_tool(update.tool_name, update.args, update.is_mcp, update.is_skill,
                                  update.skill_name, update.mcp_server, update.is_decision,
                                  update.decision_driver, update.is_ask_user, update.is_manual);
        if (update.is_mcp && mcp_list_ != nullptr) {
            mcp_list_->set_active_server(update.mcp_server.empty() ? update.tool_name : update.mcp_server);
        }
        if (!update.skill_name.empty() && skills_section_ != nullptr) {
            std::vector<std::string> names = skills_section_->items();
            bool listed = false;
            for (const std::string& name : names) {
                if (name == update.skill_name) {
                    listed = true;
                    break;
                }
            }
            if (!listed) {
                names.push_back(update.skill_name);
                skills_section_->set_items(std::move(names));
            }
        }
        if (update.is_skill || update.tool_name == "skill_search") {
            refresh_skills_sidebar();
        }
        if (update.is_decision) {
            refresh_decisions_sidebar();
        }
        if (update.tool_name == "todo_plan") {
            refresh_todos_sidebar();
            refresh_status_footer();
        }
        break;
    }
    case ToolEventUpdate::Kind::Observation: {
        const std::string agent_id = update.subagent_id.empty() ? active_primary_agent_id_ : update.subagent_id;
        if (live_status && !agent_id.empty()) {
            agent_active_tool_.erase(agent_id);
            if (has_pending_question_for_agent(agent_id)) {
                update_agent_live_status(agent_id, "waiting", "ASKING");
            } else {
                const auto cit = agent_active_children_.find(agent_id);
                if (cit != agent_active_children_.end() && !cit->second.empty()) {
                    update_agent_live_status(agent_id, "waiting", "WAITING");
                } else {
                    update_agent_live_status(agent_id, "running", "THINKING");
                }
            }
            publish_agent_state("");
        }
        if (update.is_ask_user || update.tool_name == "ask_user") {
            std::string args;
            if (auto it = pending_ask_user_args_.find(update.turn_index); it != pending_ask_user_args_.end()) {
                args = it->second;
                pending_ask_user_args_.erase(it);
            }
            view.activity->finish_question(args, update.text, update.duration_ms);
            break;
        }
        view.activity->finish_tool(update.tool_name, update.text, update.diff, update.duration_ms,
                                   update.skill_name, update.is_decision, update.decision_driver,
                                   update.is_ask_user);
        if (update.is_mcp && mcp_list_ != nullptr) {
            mcp_list_->clear_active_server();
        }
        if (update.is_skill) {
            refresh_skills_sidebar();
        }
        if (update.tool_name == "todo_plan") {
            refresh_todos_sidebar();
            refresh_status_footer();
        }
        break;
    }
    case ToolEventUpdate::Kind::ThinkDelta:
        view.activity->append_thinking(update.text);
        break;
    case ToolEventUpdate::Kind::ThoughtStart:
        view.activity->end_thinking();
        view.activity->begin_thinking();
        break;
    case ToolEventUpdate::Kind::Thought:
        if (update.tool_name == "agent_message") {
            view.activity->add_agent_message(update.args, update.text);
        } else {
            view.activity->add_thought(update.text, update.duration_ms);
        }
        break;
    }
    refresh_turn_view(update.turn_index);
    request_chat_layout_refresh();
    scroll_chat_to_bottom(false);
}

bool ChatApp::apply_pending_updates() {
    std::string stream_delta;
    std::size_t stream_turn = 0;
    std::deque<ToolEventUpdate> tool_events;
    TerminalUpdate terminal{};
    bool has_terminal = false;
    std::deque<QuestionPromptUpdate> question_prompts;
    PendingSttUpdate stt_update{};
    bool has_stt = false;
    std::string stt_partial;
    bool has_stt_partial = false;
    bool has_stt_level = false;
    double stt_level = 0.0;
    bool stt_speaking = false;
    bool has_call_state = false;
    PendingCallStateUpdate call_state_upd{};
    bool has_call_level = false;
    double call_level = 0.0;
    bool has_call_utterance = false;
    std::string call_utterance;

    bool stream_reset = false;
    std::size_t stream_reset_turn = 0;
    std::string stream_reset_text;
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        stream_delta.swap(pending_stream_delta_);
        stream_turn = pending_stream_turn_;
        tool_events.swap(pending_tool_events_);
        if (has_pending_stream_reset_) {
            stream_reset = true;
            stream_reset_turn = pending_stream_reset_turn_;
            stream_reset_text = pending_stream_reset_text_;
            has_pending_stream_reset_ = false;
            pending_stream_reset_text_.clear();
        }
        if (has_pending_terminal_) {
            terminal = pending_terminal_;
            has_terminal = true;
            has_pending_terminal_ = false;
        }
        if (!pending_question_prompts_.empty()) {
            question_prompts.swap(pending_question_prompts_);
        }
        if (has_pending_question_prompt_) {
            question_prompts.push_back(std::move(pending_question_prompt_));
            has_pending_question_prompt_ = false;
        }
        if (has_pending_stt_) {
            stt_update = pending_stt_;
            has_stt = true;
            has_pending_stt_ = false;
        }
        if (has_pending_stt_partial_) {
            stt_partial = pending_stt_partial_;
            has_stt_partial = true;
            has_pending_stt_partial_ = false;
        }
        if (has_pending_stt_level_) {
            stt_level = pending_stt_level_;
            stt_speaking = pending_stt_speaking_;
            has_stt_level = true;
            has_pending_stt_level_ = false;
        }
        if (has_pending_call_state_) {
            call_state_upd = pending_call_state_;
            has_call_state = true;
            has_pending_call_state_ = false;
        }
        if (has_pending_call_level_) {
            call_level = pending_call_level_;
            has_call_level = true;
            has_pending_call_level_ = false;
        }
        if (has_pending_call_utterance_) {
            call_utterance = pending_call_utterance_;
            has_call_utterance = true;
            pending_call_utterance_.clear();
            has_pending_call_utterance_ = false;
        }
    }

    bool changed = false;

    PendingTtsUpdate tts_update{};
    bool has_tts = false;
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        if (has_pending_tts_) {
            tts_update = pending_tts_;
            has_tts = true;
            has_pending_tts_ = false;
        }
    }
    if (has_tts) {
        changed = true;
        if (!tts_update.error.empty()) {
            tts_speaking_key_.clear();
            set_footer_status("TTS: " + format_ui_error_inline(tts_update.error));
        } else if (tts_update.speaking) {
            tts_speaking_key_ = tts_update.key;
            set_footer_status("Reading aloud…");
        } else {
            tts_speaking_key_.clear();
            refresh_status_footer();
        }
        sync_tts_speaking_indicators();
    } else if (!tts_speaking_key_.empty() && taiji_handle_ != 0 && !tts_busy_) {
        char* raw = taiji_tts_status(taiji_handle_);
        if (raw != nullptr) {
            const std::string payload(raw);
            std::free(raw);
            if (!json_extract_bool(payload, "speaking")) {
                const std::string err = json_extract_string(payload, "error");
                tts_speaking_key_.clear();
                sync_tts_speaking_indicators();
                if (!err.empty()) {
                    set_footer_status("TTS: " + format_ui_error_inline(err));
                } else {
                    refresh_status_footer();
                }
                changed = true;
            }
        }
    }

    bool actor_chrome_refresh = false;
    bool artifacts_refresh = false;
    bool sources_refresh = false;
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        if (pending_actor_chrome_refresh_) {
            pending_actor_chrome_refresh_ = false;
            actor_chrome_refresh = true;
        }
        if (pending_artifacts_refresh_) {
            pending_artifacts_refresh_ = false;
            artifacts_refresh = true;
        }
        if (pending_sources_refresh_) {
            pending_sources_refresh_ = false;
            sources_refresh = true;
        }
    }
    if (artifacts_refresh) {
        refresh_artifacts_sidebar();
        refresh_tools_sidebar();
        changed = true;
    }
    if (sources_refresh) {
        refresh_sources_sidebar();
        refresh_tools_sidebar();
        changed = true;
    }
    bool has_actor_summary = false;
    std::string actor_summary;
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        if (has_pending_actor_state_summary_) {
            has_actor_summary = true;
            actor_summary = pending_actor_state_summary_;
            has_pending_actor_state_summary_ = false;
            pending_actor_state_summary_.clear();
        }
    }
    if (has_actor_summary && actor_state_row_ != nullptr) {
        changed = true;
        agent_state_summary_ = actor_summary;
        publish_agent_state("");
    }
    std::vector<ChatApp::SubAgentNote> subagent_notes;
    std::vector<ChatApp::AgentMsgNote> agent_messages;
    std::vector<ChatApp::SubAgentStreamUpdate> subagent_streams;
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        subagent_notes.swap(pending_subagent_notes_);
        agent_messages.swap(pending_agent_messages_);
        subagent_streams.swap(pending_subagent_streams_);
    }
    if (!subagent_notes.empty()) {
        changed = true;
        for (const SubAgentNote& note : subagent_notes) {
            if (!note.id.empty() && note.status != "gone") {
                SubAgentInfo& info = subagent_info_[note.id];
                info.id = note.id;
                if (!note.persona.empty()) {
                    info.persona = note.persona;
                }
                if (!note.parent_id.empty()) {
                    info.parent_id = note.parent_id;
                }
                if (!note.execution_mode.empty()) {
                    info.execution_mode = note.execution_mode;
                }
                if (!note.context_mode.empty()) {
                    info.context_mode = note.context_mode;
                }
                if (note.has_persistent) {
                    info.persistent = note.persistent;
                }
                if (note.display_start_index > 0) {
                    info.display_start_index = note.display_start_index;
                }
                if (note.has_interactive) {
                    info.interactive = note.interactive;
                } else if (note.execution_mode == "async") {
                    info.interactive = true;
                } else if (note.execution_mode == "sync") {
                    info.interactive = false;
                }
                info.status = note.status;
            }
            if (note.status == "gone") {
                subagent_info_.erase(note.id);
            }
            note_subagent(note.id, note.status, note.parent_id);
            if (!is_viewing_subagent() && !note.id.empty() && note.status != "gone" &&
                (note.status == "running" || note.status == "idle" || note.status == "done" ||
                 note.status == "error")) {
                std::size_t p_idx = 0;
                bool has_parent_turn = false;
                {
                    std::lock_guard<std::mutex> lock(state_mu_);
                    if (!turns_.empty()) {
                        p_idx = turns_.size() - 1;
                        has_parent_turn = true;
                    }
                }
                if (has_parent_turn && !note.parent_id.empty()) {
                    ensure_turn_widgets(p_idx + 1);
                    if (p_idx < turn_views_.size() && turn_views_[p_idx].activity != nullptr) {
                        const auto& st_it = agent_live_status_.find(note.id);
                        const std::string badge =
                            st_it != agent_live_status_.end() ? st_it->second.second : note.status;
                        const auto& info_it = subagent_info_.find(note.id);
                        const std::string mode =
                            !note.execution_mode.empty()
                                ? note.execution_mode
                                : (info_it != subagent_info_.end() ? info_it->second.execution_mode : std::string{});
                        turn_views_[p_idx].activity->upsert_subagent_link(note.id, badge, mode, note.prompt);
                        ChatTurn pt;
                        {
                            std::lock_guard<std::mutex> lock(state_mu_);
                            pt = turns_[p_idx];
                        }
                        sync_turn_view(p_idx, pt, false, false, p_idx);
                        request_chat_layout_refresh();
                    }
                }
            }
            if (note.status == "running" && !note.prompt.empty()) {
                const std::size_t tidx = ensure_live_subagent_turn(note.id, note.prompt);
                if (viewed_agent_id_ == note.id) {
                    {
                        std::lock_guard<std::mutex> lock(state_mu_);
                        turns_ = subagent_turns_[note.id];
                    }
                    ensure_turn_widgets(tidx + 1);
                    sync_turn_view(tidx, subagent_turns_[note.id][tidx], true, true, tidx);
                    sync_empty_state();
                    request_chat_layout_refresh();
                }
            } else if (note.status == "idle" || note.status == "done") {
                auto it = subagent_turns_.find(note.id);
                if (it != subagent_turns_.end() && !it->second.empty() &&
                    it->second.back().status == TurnStatus::Running) {
                    it->second.back().status = TurnStatus::Done;
                    const std::size_t tidx = it->second.size() - 1;
                    if (viewed_agent_id_ == note.id) {
                        {
                            std::lock_guard<std::mutex> lock(state_mu_);
                            if (tidx < turns_.size()) {
                                turns_[tidx] = it->second.back();
                            }
                        }
                        ensure_turn_widgets(tidx + 1);
                        sync_turn_view(tidx, it->second.back(), false, false, tidx);
                        request_chat_layout_refresh();
                    }
                }
                if (active_sidebar_agent_id() == note.id) {
                    refresh_all_agent_sidebar_panels();
                }
            }
        }
        publish_agent_state("");
    }
    if (!agent_messages.empty()) {
        changed = true;
        for (const AgentMsgNote& am : agent_messages) {
            record_agent_message(am.from, am.to, am.text, am.expect_reply, am.is_reply);
        }
    }
    for (const SubAgentStreamUpdate& su : subagent_streams) {
        changed = true;
        std::size_t tidx = su.turn_index;
        if (tidx == std::numeric_limits<std::size_t>::max()) {
            tidx = ensure_live_subagent_turn(su.agent_id);
        }
        auto& vec = subagent_turns_[su.agent_id];
        if (tidx >= vec.size()) {
            continue;
        }
        ChatTurn& st_turn = vec[tidx];
        if (!su.delta.empty()) {
            st_turn.assistant += su.delta;
        }
        if (su.finished) {
            subagent_busy_[su.agent_id] = false;
            if (su.ok) {
                if (st_turn.assistant.empty() && !su.answer.empty()) {
                    st_turn.assistant = su.answer;
                }
                st_turn.status = TurnStatus::Done;
                update_agent_live_status(su.agent_id, "done", "DONE");
            } else {
                if (st_turn.assistant.empty()) {
                    st_turn.assistant = su.error.empty() ? "Error" : su.error;
                }
                st_turn.status = TurnStatus::Done;
                update_agent_live_status(su.agent_id, "error", "ERROR");
            }
            publish_agent_state("");
            if (active_sidebar_agent_id() == su.agent_id) {
                refresh_all_agent_sidebar_panels();
            }
            // Drain next queued user message for this async subagent if one is waiting.
            if (auto qit = subagent_queues_.find(su.agent_id); qit != subagent_queues_.end() && !qit->second.empty()) {
                const std::string next_text = std::move(qit->second.front());
                qit->second.pop_front();
                start_subagent_turn(su.agent_id, next_text);
            }
        }
        if (viewed_agent_id_ == su.agent_id) {
            {
                std::lock_guard<std::mutex> lock(state_mu_);
                if (tidx >= turns_.size()) {
                    turns_ = vec;
                } else {
                    turns_[tidx] = st_turn;
                }
            }
            const bool live_busy = (subagent_busy_.count(su.agent_id) && subagent_busy_[su.agent_id]) ||
                                   (agent_live_status_.count(su.agent_id) &&
                                    agent_live_status_[su.agent_id].first == "running");
            const bool active = live_busy && st_turn.status == TurnStatus::Running;
            ensure_turn_widgets(tidx + 1);
            if (!su.delta.empty() && tidx < turn_views_.size() && turn_views_[tidx].activity != nullptr) {
                turn_views_[tidx].activity->end_thinking();
            }
            sync_turn_view(tidx, st_turn, active, active, tidx);
            sync_empty_state();
            request_chat_layout_refresh();
            scroll_chat_to_bottom(false);
        }
    }

    if (actor_chrome_refresh) {
        changed = true;
        refresh_appearance_prefs();
        if (context_panel_ != nullptr) {
            context_panel_->mark_dirty();
        }
    }

    if (has_stt_partial && input_ != nullptr && stt_indicator_mode_ == "text") {
        changed = true;
        std::string merged = stt_input_base_;
        if (!merged.empty() && !stt_partial.empty() && merged.back() != ' ' && merged.back() != '\n') {
            merged.push_back(' ');
        }
        merged += stt_partial;
        input_->set_value(merged);
        request_chat_layout_refresh();
    }

    if (has_stt_level && stt_recording_) {
        changed = true;
        stt_speaking_ = stt_speaking;
        if (speech_mic_ != nullptr) {
            speech_mic_->set_level(static_cast<float>(stt_level), stt_speaking);
        }
        if (input_ != nullptr) {
            input_->set_recording_visual_mode(stt_indicator_mode_ != "text");
            input_->push_recording_level(static_cast<float>(stt_level));
            input_->set_recording_state(true, stt_speaking);
        }
    }

    if (has_call_state) {
        changed = true;
        const bool was_active = call_active_;
        const std::string st = call_state_upd.state.empty() ? "idle" : call_state_upd.state;
        call_active_ = (st != "idle");
        call_state_ = st;
        call_muted_ = call_active_ && call_state_upd.muted;
        if (call_active_) {
            call_caption_ = call_state_upd.caption;
            if (!was_active) {
                call_start_ = std::chrono::steady_clock::now();
                last_call_elapsed_sec_ = 0;
            }
        } else {
            call_caption_.clear();
            last_call_elapsed_sec_ = -1;
        }
        sync_call_bar_ui();
        if (call_active_ != was_active) {
            request_chat_layout_refresh();
        }
        if (!call_state_upd.error.empty()) {
            set_footer_status(format_ui_error_inline(call_state_upd.error));
        }
    }

    if (has_call_level && call_active_ && input_ != nullptr) {
        changed = true;
        input_->push_recording_level(static_cast<float>(call_level));
    }

    if (call_active_) {
        const auto elapsed = std::chrono::duration_cast<std::chrono::seconds>(
            std::chrono::steady_clock::now() - call_start_);
        const int secs = std::max(0, static_cast<int>(elapsed.count()));
        if (secs != last_call_elapsed_sec_) {
            last_call_elapsed_sec_ = secs;
            changed = true;
            if (input_ != nullptr) {
                input_->set_call_elapsed_seconds(secs);
            }
        }
    }

    if (has_call_utterance && call_active_ && !call_utterance.empty()) {
        changed = true;
        submit_message(call_utterance);
    }

    if (stt_recording_) {
        const auto elapsed = std::chrono::duration_cast<std::chrono::seconds>(
            std::chrono::steady_clock::now() - stt_recording_start_);
        const int secs = std::max(0, static_cast<int>(elapsed.count()));
        if (secs != last_stt_elapsed_sec_) {
            last_stt_elapsed_sec_ = secs;
            changed = true;
            if (speech_mic_ != nullptr) {
                speech_mic_->set_elapsed_seconds(secs);
            }
            if (input_ != nullptr) {
                input_->set_recording_elapsed_seconds(secs);
            }
        }
    }

    if (has_stt) {
        changed = true;
        if (stt_discard_on_stop_) {
            stt_discard_on_stop_ = false;
            stt_recording_ = false;
            stt_speaking_ = false;
            last_stt_elapsed_sec_ = -1;
            if (speech_mic_ != nullptr) {
                speech_mic_->set_recording(false);
                speech_mic_->set_enabled(stt_enabled_);
            }
            if (input_ != nullptr) {
                input_->set_recording_state(false, false);
            }
            stt_input_base_.clear();
            request_chat_layout_refresh();
            refresh_status_footer();
        } else {
            const bool was_recording = stt_recording_;
            stt_recording_ = stt_update.recording && stt_update.error.empty();
            if (stt_recording_ && !was_recording) {
                stt_recording_start_ = std::chrono::steady_clock::now();
                last_stt_elapsed_sec_ = 0;
                stt_speaking_ = false;
            } else if (!stt_recording_) {
                stt_speaking_ = false;
                last_stt_elapsed_sec_ = -1;
            }
            if (speech_mic_ != nullptr) {
                speech_mic_->set_recording(stt_recording_);
                if (stt_recording_) {
                    speech_mic_->set_elapsed_seconds(std::max(0, last_stt_elapsed_sec_));
                }
                speech_mic_->set_enabled(stt_enabled_);
            }
            if (input_ != nullptr) {
                input_->set_recording_visual_mode(stt_indicator_mode_ != "text");
                input_->set_recording_state(stt_recording_, stt_speaking_);
                if (stt_recording_) {
                    input_->set_recording_elapsed_seconds(std::max(0, last_stt_elapsed_sec_));
                }
            }
            if (stt_recording_ != was_recording) {
                request_chat_layout_refresh();
            }
            if (!stt_update.error.empty()) {
                set_footer_status(format_ui_error_inline(stt_update.error));
            } else if (!stt_update.text.empty() && input_ != nullptr) {
                std::string merged = stt_input_base_;
                if (!merged.empty() && merged.back() != ' ' && merged.back() != '\n') {
                    merged.push_back(' ');
                }
                merged += stt_update.text;
                input_->set_value(merged);
                request_chat_layout_refresh();
                stt_input_base_.clear();
                focus_input();
                set_footer_status(ui_shell("status.transcription_inserted"));
            } else if (stt_recording_) {
                set_footer_status(ui_shell("status.recording_hint"));
            } else {
                refresh_status_footer();
            }
        }
    }

    if (!question_prompts.empty()) {
        changed = true;
        for (const QuestionPromptUpdate& qp : question_prompts) {
            pending_agent_questions_[qp.subagent_id] = qp;
            const std::string owner_id = qp.subagent_id.empty() ? active_primary_agent_id_ : qp.subagent_id;
            if (!owner_id.empty()) {
                update_agent_live_status(owner_id, "waiting", "ASKING");
                publish_agent_state("");
            }
            if (qp.subagent_id == viewed_agent_id_) {
                question_is_restored_ = false;
                question_restored_action_.clear();
                show_question_prompt(qp);
                refresh_viewed_agent_chrome();
            }
            if (qp.subagent_id.empty() && !qp.questions.empty() && session_nav_ != nullptr) {
                session_nav_->set_session_waiting_permission(current_session_id(), true);
            }
            refresh_session_sidebar();
        }
    }

    std::deque<PendingCompactEvent> compact_events;
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        compact_events.swap(pending_compact_events_);
    }
    if (!compact_events.empty()) {
        changed = true;
        const std::string active_sid = current_session_id();
        bool should_pump = false;
        for (const PendingCompactEvent& ev : compact_events) {
            compacting_sessions_.erase(ev.session_id);
            if (session_nav_ != nullptr && !ev.session_id.empty()) {
                const bool still_generating = worker_busy_ && worker_session_id_ == ev.session_id;
                session_nav_->set_session_generating(ev.session_id, still_generating);
            }
            if (ev.session_id == active_sid) {
                if (!active_primary_agent_id_.empty() && (!worker_busy_ || !is_worker_session_visible())) {
                    update_agent_live_status(active_primary_agent_id_, "idle", "IDLE");
                    publish_agent_state("");
                }
                if (ev.status == PendingCompactEvent::Status::Done) {
                    transient_footer_until_ = {};
                    transient_footer_text_.clear();
                    reload_turns_from_backend(true);
                    refresh_context_sidebar();
                    set_footer_status(ui_footer_shortcuts_for_state(vim_modal_enabled_, input_mode_));
                } else if (ev.status == PendingCompactEvent::Status::Skipped) {
                    transient_footer_text_ = format_compact_skipped_notice(ev.message);
                    transient_footer_until_ = std::chrono::steady_clock::now() + std::chrono::seconds(4);
                    set_footer_status(transient_footer_text_);
                } else {
                    transient_footer_text_ = ev.message.empty() ? ui_shell("status.compaction_failed")
                                                                : format_ui_error_inline(ev.message);
                    transient_footer_until_ = std::chrono::steady_clock::now() + std::chrono::seconds(5);
                    set_footer_status(transient_footer_text_);
                }
                should_pump = true;
            }
        }
        sync_compact_live_divider();
        sync_empty_state();
        request_chat_layout_refresh();
        if (should_pump) {
            refresh_queue_ui(true);
            pump_worker();
        }
    }

    const bool worker_visible = is_worker_session_visible();

    if (stream_reset && !stream_reset_text.empty() && worker_visible) {
        changed = true;
        {
            std::lock_guard<std::mutex> lock(state_mu_);
            std::vector<ChatTurn>* turn_store = &turns_;
            if (detached_worker_.has_value() && worker_session_id_ == detached_worker_->session_id) {
                turn_store = &detached_worker_->turns;
            }
            if (stream_reset_turn < turn_store->size()) {
                ChatTurn& turn = (*turn_store)[stream_reset_turn];
                const std::string existing = turn.assistant;
                turn.assistant_preamble = stream_reset_text;
                if (!existing.empty() && existing != stream_reset_text) {
                    if (existing.size() > stream_reset_text.size() &&
                        existing.compare(0, stream_reset_text.size(), stream_reset_text) == 0) {
                        std::string suffix = existing.substr(stream_reset_text.size());
                        const std::size_t start = suffix.find_first_not_of(" \t\r\n");
                        turn.assistant = start == std::string::npos ? "" : suffix.substr(start);
                    } else {
                        turn.assistant = existing;
                    }
                } else {
                    turn.assistant.clear();
                }
            }
        }
        ensure_turn_widgets(stream_reset_turn + 1);
        if (stream_reset_turn < turn_views_.size()) {
            TurnView& view = turn_views_[stream_reset_turn];
            if (view.assistant_lead != nullptr) {
                view.assistant_lead->sync_from(stream_reset_text, true);
            }
            if (view.assistant != nullptr) {
                view.assistant->clear();
            }
        }
        refresh_turn_view(stream_reset_turn);
    }

    if (!tool_events.empty()) {
        changed = true;
    }
    for (const auto& event : tool_events) {
        if (!event.subagent_id.empty()) {
            route_subagent_tool_event(event);
            continue;
        }
        if (worker_visible) {
            apply_tool_event(event);
        }
    }

    if (!stream_delta.empty()) {
        changed = true;
        append_assistant_delta(stream_turn, stream_delta);
        // Answer text ends any ongoing thinking phase.
        ensure_turn_widgets(stream_turn + 1);
        if (stream_turn < turn_views_.size() && turn_views_[stream_turn].activity != nullptr) {
            turn_views_[stream_turn].activity->end_thinking();
        }
        if (stream_turn == active_turn_index_) {
            refresh_active_turn_stream();
        }
    }

    if (!has_terminal) {
        return changed;
    }

    changed = true;
    switch (terminal.kind) {
    case TerminalUpdate::Kind::Done:
        on_job_finished(terminal.turn_index, true, "", terminal.answer);
        break;
    case TerminalUpdate::Kind::Error:
        on_job_finished(terminal.turn_index, false, terminal.text, "");
        break;
    }
    return changed;
}

void ChatApp::flush_stream_typing_backlog() {
    std::string chunk;
    std::size_t turn = 0;
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        if (stream_typing_backlog_.empty()) {
            return;
        }
        chunk = stream_typing_backlog_;
        stream_typing_backlog_.clear();
        stream_typing_carry_ = 0.0;
        turn = stream_typing_turn_;
    }
    append_assistant_delta(turn, chunk);
    ensure_turn_widgets(turn + 1);
    if (turn < turn_views_.size() && turn_views_[turn].activity != nullptr) {
        turn_views_[turn].activity->end_thinking();
    }
    if (turn == active_turn_index_) {
        refresh_active_turn_stream();
    }
}

bool ChatApp::tick_natural_stream_pacing(int interval_ms) {
    if (!worker_busy_ || !stream_natural_typing_ || reduce_motion_pref_ || interval_ms <= 0) {
        return false;
    }
    std::string chunk;
    std::size_t turn = 0;
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        if (stream_typing_backlog_.empty()) {
            return false;
        }
        constexpr double kCharsPerSecond = 48.0;
        stream_typing_carry_ += kCharsPerSecond * static_cast<double>(interval_ms) / 1000.0;
        int n = static_cast<int>(stream_typing_carry_);
        if (n < 1) {
            return false;
        }
        stream_typing_carry_ -= static_cast<double>(n);
        if (n > static_cast<int>(stream_typing_backlog_.size())) {
            n = static_cast<int>(stream_typing_backlog_.size());
        }
        chunk = stream_typing_backlog_.substr(0, static_cast<std::size_t>(n));
        stream_typing_backlog_.erase(0, static_cast<std::size_t>(n));
        turn = stream_typing_turn_;
    }
    append_assistant_delta(turn, chunk);
    ensure_turn_widgets(turn + 1);
    if (turn < turn_views_.size() && turn_views_[turn].activity != nullptr) {
        turn_views_[turn].activity->end_thinking();
    }
    if (turn == active_turn_index_) {
        refresh_active_turn_stream();
    }
    return true;
}

void ChatApp::apply_agent_event_for_test(const char* event_json) {
    on_event(event_json, this);
}

void ChatApp::apply_switched_session_settings_for_test(const std::string& settings_json) {
    close_agent_transcript_for_session_switch();
    show_actor_state_for_settings(settings_json);
}

void ChatApp::show_actor_state_for_settings(const std::string& settings_json) {
    interaction_mode_ = json_extract_string(settings_json, "interaction_mode");
    if (interaction_mode_.empty()) {
        interaction_mode_ = "agent";
    }
    plan_ready_ = json_extract_bool(settings_json, "plan_ready");
    if (message_composer_ != nullptr) {
        message_composer_->set_plan_mode(interaction_mode_ == "plan", plan_ready_);
    }
    {
        std::lock_guard<std::mutex> lock(state_mu_);
        has_pending_actor_state_summary_ = false;
        pending_actor_state_summary_.clear();
        pending_subagent_notes_.clear();
    }
    live_subagent_ids_.clear();
    agent_parents_.clear();
    agent_live_status_.clear();
    agent_active_tool_.clear();
    agent_active_children_.clear();
    subagent_info_.clear();
    active_primary_agent_id_.clear();
    const bool session_actively_running = worker_busy_ && is_worker_session_visible();
    for (const std::string& obj : json_extract_object_array(settings_json, "subagents")) {
        const std::string id = json_extract_string(obj, "id");
        const std::string parent_id = json_extract_string(obj, "parent_id");
        const std::string st = json_extract_string(obj, "status");
        if (id.empty()) {
            continue;
        }
        SubAgentInfo info;
        info.id = id;
        info.persona = json_extract_string(obj, "persona");
        info.parent_id = parent_id;
        info.persistent = json_extract_bool(obj, "persistent");
        info.execution_mode = json_extract_string(obj, "execution_mode");
        info.context_mode = json_extract_string(obj, "context_mode");
        info.display_start_index = static_cast<int>(json_extract_int(obj, "display_start_index", 0));
        info.status = st;
        if (obj.find("\"interactive\"") != std::string::npos) {
            info.interactive = json_extract_bool(obj, "interactive");
        } else if (info.execution_mode == "async") {
            info.interactive = true;
        } else if (info.execution_mode == "sync") {
            info.interactive = false;
        } else {
            info.interactive = info.persistent;
        }
        subagent_info_[id] = std::move(info);
        add_unique_name(live_subagent_ids_, id);
        if (!parent_id.empty()) {
            agent_parents_[id] = parent_id;
        }
        const std::string effective_st =
            (!session_actively_running && (st == "running" || st == "thinking")) ? std::string("idle") : st;
        agent_live_status_[id] = normalize_agent_status(effective_st);
    }
    for (const std::string& id : json_string_array(json_extract_value(settings_json, "subagent_ids"))) {
        if (std::find(live_subagent_ids_.begin(), live_subagent_ids_.end(), id) == live_subagent_ids_.end()) {
            add_unique_name(live_subagent_ids_, id);
        }
    }
    refresh_actor_state_sidebar(settings_json);
    refresh_agents_sidebar(settings_json);
}

void ChatApp::refresh_actor_state_from_backend() {
    if (taiji_handle_ == 0) {
        show_actor_state_for_settings("{}");
        return;
    }
    char scope_buf[] = "chat";
    char* raw = taiji_settings_get(taiji_handle_, scope_buf);
    if (raw == nullptr) {
        show_actor_state_for_settings("{}");
        return;
    }
    const std::string json = raw;
    std::free(raw);
    show_actor_state_for_settings(json);
}

void ChatApp::on_delta(const char* delta, void* user_data) {
    if (delta == nullptr || user_data == nullptr || delta[0] == '\0') {
        return;
    }
    auto* self = static_cast<ChatApp*>(user_data);
    if (!self->worker_busy_) {
        return;
    }
    std::lock_guard<std::mutex> lock(self->state_mu_);
    const std::size_t turn = self->worker_turn_index_;
    if (self->stream_natural_typing_ && !self->reduce_motion_pref_) {
        self->stream_typing_turn_ = turn;
        self->stream_typing_backlog_.append(delta);
        return;
    }
    self->pending_stream_turn_ = turn;
    self->pending_stream_delta_.append(delta);
}

void ChatApp::on_event(const char* event_json, void* user_data) {
    if (event_json == nullptr || user_data == nullptr) {
        return;
    }
    auto* self = static_cast<ChatApp*>(user_data);
    const std::string json = event_json;
    const std::string ev_type = json_extract_string(json, "type");
    if (ev_type == "compact.done" || ev_type == "compact.skipped" || ev_type == "compact.error") {
        PendingCompactEvent ev;
        if (ev_type == "compact.done") {
            ev.status = PendingCompactEvent::Status::Done;
            ev.label = json_extract_string(json, "text");
        } else if (ev_type == "compact.skipped") {
            ev.status = PendingCompactEvent::Status::Skipped;
            ev.message = json_extract_string(json, "text");
        } else {
            ev.status = PendingCompactEvent::Status::Error;
            ev.message = json_extract_string(json, "text");
        }
        ev.session_id = json_extract_string(json, "session_id");
        std::lock_guard<std::mutex> lock(self->state_mu_);
        self->pending_compact_events_.push_back(std::move(ev));
        return;
    }
    if (ev_type == "actor_switch") {
        const std::string data_json = json_extract_value(json, "data");
        const std::string& chrome_src = data_json.empty() ? json : data_json;
        std::string label;
        const std::string display = json_extract_string(chrome_src, "template_display_name");
        const std::string avatar = json_extract_string(chrome_src, "avatar");
        const std::string actor_id = json_extract_string(json, "text");
        if (!display.empty()) {
            if (!avatar.empty()) {
                label = avatar;
                label += ' ';
            }
            label += display;
        } else if (!actor_id.empty()) {
            label = actor_id;
        }
        std::lock_guard<std::mutex> lock(self->state_mu_);
        self->pending_actor_chrome_refresh_ = true;
        if (!label.empty() && self->worker_busy_) {
            const std::size_t turn = self->worker_turn_index_;
            std::vector<ChatTurn>* store = &self->turns_;
            if (self->detached_worker_.has_value() &&
                self->worker_session_id_ == self->detached_worker_->session_id) {
                store = &self->detached_worker_->turns;
            }
            if (turn < store->size()) {
                (*store)[turn].assistant_author_label = label;
            }
        }
        return;
    }
    if (json_extract_string(json, "type") == "observation") {
        const std::string obs_tool = json_extract_string(json, "tool_name");
        const std::string obs_text = json_extract_string(json, "text");
        const std::string obs_data = json_extract_value(json, "data");
        if (obs_tool == "generate_image" || obs_tool == "artifact_create" ||
            obs_data.find("\"artifact_id\"") != std::string::npos ||
            (obs_tool == "tool_search" && obs_text.find("artifact_id:") != std::string::npos)) {
            std::lock_guard<std::mutex> lock(self->state_mu_);
            self->pending_artifacts_refresh_ = true;
        }
        if (obs_tool == "source_add" ||
            (obs_tool == "tool_search" && obs_text.find("source_id:") != std::string::npos)) {
            std::lock_guard<std::mutex> lock(self->state_mu_);
            self->pending_sources_refresh_ = true;
        }
    }
    if (json_extract_string(json, "type") == "observation" &&
        json_extract_string(json, "tool_name") == "update_actor_state") {
        const std::string data_json = json_extract_value(json, "data");
        const bool has_summary = data_json.find("\"actor_state_summary\"") != std::string::npos;
        if (has_summary) {
            std::lock_guard<std::mutex> lock(self->state_mu_);
            self->pending_actor_state_summary_ = json_extract_string(data_json, "actor_state_summary");
            self->has_pending_actor_state_summary_ = true;
        }
    }
    if (json_extract_string(json, "type") == "agent_message") {
        const std::string data_json = json_extract_value(json, "data");
        const std::string& src = data_json.empty() ? json : data_json;
        AgentMsgNote am;
        am.from = json_extract_string(src, "from");
        am.to = json_extract_string(src, "to");
        am.text = json_extract_string(json, "text");
        if (am.text.empty()) {
            am.text = json_extract_string(src, "text");
        }
        am.expect_reply = json_extract_bool(src, "expect_reply");
        am.is_reply = json_extract_bool(src, "is_reply");
        std::lock_guard<std::mutex> lock(self->state_mu_);
        self->pending_agent_messages_.push_back(std::move(am));
        return;
    }
    if (json_extract_string(json, "type") == "subagent") {
        const std::string data_json = json_extract_value(json, "data");
        const std::string& src = data_json.empty() ? json : data_json;
        SubAgentNote note;
        note.id = json_extract_string(json, "text");
        if (note.id.empty()) {
            note.id = json_extract_string(src, "id");
        }
        note.status = json_extract_string(src, "status");
        if (note.status.empty()) {
            note.status = "running";
        }
        note.parent_id = json_extract_string(src, "parent_id");
        note.persona = json_extract_string(src, "persona");
        note.prompt = json_extract_string(src, "prompt");
        note.execution_mode = json_extract_string(src, "execution_mode");
        note.context_mode = json_extract_string(src, "context_mode");
        note.has_interactive = src.find("\"interactive\"") != std::string::npos;
        if (note.has_interactive) {
            note.interactive = json_extract_bool(src, "interactive");
        }
        note.has_persistent = src.find("\"persistent\"") != std::string::npos;
        if (note.has_persistent) {
            note.persistent = json_extract_bool(src, "persistent");
        }
        note.display_start_index = static_cast<int>(json_extract_int(src, "display_start_index", 0));
        std::lock_guard<std::mutex> lock(self->state_mu_);
        self->pending_subagent_notes_.push_back(std::move(note));
        return;
    }
    {
        const std::string ev_type = json_extract_string(json, "type");
        const std::string data_json = json_extract_value(json, "data");
        const std::string sub_id = data_json.empty() ? std::string{} : json_extract_string(data_json, "subagent_id");
        if (!sub_id.empty()) {
            if (ev_type == "message" && json_extract_bool(data_json, "delta")) {
                const std::string delta = json_extract_string(json, "text");
                if (!delta.empty()) {
                    std::lock_guard<std::mutex> lock(self->state_mu_);
                    self->pending_subagent_streams_.push_back(SubAgentStreamUpdate{
                        .agent_id = sub_id,
                        .turn_index = std::numeric_limits<std::size_t>::max(),
                        .delta = delta,
                    });
                }
                return;
            }
            if (ev_type == "tool_call" || ev_type == "observation") {
                const std::string tool_name = json_extract_string(json, "tool_name");
                const std::string next_status =
                    ev_type == "tool_call" ? ("tool:" + tool_name) : std::string("running");
                std::lock_guard<std::mutex> lock(self->state_mu_);
                SubAgentNote note;
                note.id = sub_id;
                note.status = next_status;
                self->pending_subagent_notes_.push_back(std::move(note));
            }
            ToolEventUpdate update;
            if (ChatApp::parse_tool_event(json, 0, update)) {
                std::lock_guard<std::mutex> lock(self->state_mu_);
                self->pending_tool_events_.push_back(std::move(update));
                return;
            }
        }
    }
    if (json_extract_string(json, "type") == "stt_partial") {
        const std::string partial = json_extract_string(json, "text");
        if (!partial.empty()) {
            std::lock_guard<std::mutex> lock(self->state_mu_);
            self->pending_stt_partial_ = partial;
            self->has_pending_stt_partial_ = true;
        }
        return;
    }
    if (json_extract_string(json, "type") == "stt_level") {
        const double level = json_extract_double(json, "level", 0.0);
        const bool speaking = json_extract_bool(json, "speaking");
        std::lock_guard<std::mutex> lock(self->state_mu_);
        self->pending_stt_level_ = level;
        self->pending_stt_speaking_ = speaking;
        self->has_pending_stt_level_ = true;
        return;
    }
    if (json_extract_string(json, "type") == "stt_stopped") {
        PendingSttUpdate update;
        update.recording = false;
        update.error = json_extract_string(json, "error");
        std::lock_guard<std::mutex> lock(self->state_mu_);
        self->pending_stt_ = std::move(update);
        self->has_pending_stt_ = true;
        return;
    }
    if (json_extract_string(json, "type") == "call_state") {
        PendingCallStateUpdate upd;
        upd.state = json_extract_string(json, "state");
        upd.muted = json_extract_bool(json, "muted");
        upd.caption = json_extract_string(json, "caption");
        upd.error = json_extract_string(json, "error");
        std::lock_guard<std::mutex> lock(self->state_mu_);
        self->pending_call_state_ = std::move(upd);
        self->has_pending_call_state_ = true;
        return;
    }
    if (json_extract_string(json, "type") == "call_level") {
        const double level = json_extract_double(json, "level", 0.0);
        const bool speaking = json_extract_bool(json, "speaking");
        std::lock_guard<std::mutex> lock(self->state_mu_);
        self->pending_call_level_ = level;
        self->pending_call_speaking_ = speaking;
        self->has_pending_call_level_ = true;
        return;
    }
    if (json_extract_string(json, "type") == "call_utterance") {
        const std::string text = json_extract_string(json, "text");
        if (!text.empty()) {
            std::lock_guard<std::mutex> lock(self->state_mu_);
            self->pending_call_utterance_ = text;
            self->has_pending_call_utterance_ = true;
        }
        return;
    }
    if (json_extract_string(json, "type") == "user_prompt") {
        QuestionPromptUpdate prompt;
        if (parse_user_prompt_event(json, prompt.request_id, prompt.questions)) {
            const std::string data_json = json_extract_value(json, "data");
            if (!data_json.empty()) {
                prompt.subagent_id = json_extract_string(data_json, "subagent_id");
            }
            if (!prompt.subagent_id.empty() || self->worker_busy_) {
                std::lock_guard<std::mutex> lock(self->state_mu_);
                self->pending_question_prompts_.push_back(std::move(prompt));
            }
        }
        return;
    }
    if (!self->worker_busy_) {
        return;
    }

    if (json_extract_string(json, "type") == "stream_reset") {
        std::lock_guard<std::mutex> lock(self->state_mu_);
        self->pending_stream_reset_turn_ = self->worker_turn_index_;
        self->pending_stream_reset_text_ = json_extract_string(json, "text");
        self->has_pending_stream_reset_ = true;
        return;
    }

    ToolEventUpdate update;
    if (!ChatApp::parse_tool_event(json, self->worker_turn_index_, update)) {
        return;
    }

    std::lock_guard<std::mutex> lock(self->state_mu_);
    self->pending_tool_events_.push_back(std::move(update));
}

void ChatApp::on_done(int ok, const char* error, const char* answer, void* user_data) {
    auto* self = static_cast<ChatApp*>(user_data);
    TerminalUpdate update;
    update.turn_index = self->worker_busy_ ? self->worker_turn_index_ : 0;
    if (ok) {
        update.kind = TerminalUpdate::Kind::Done;
        update.answer = answer != nullptr ? answer : "";
    } else {
        update.kind = TerminalUpdate::Kind::Error;
        update.text = error != nullptr ? error : "unknown error";
    }
    std::lock_guard<std::mutex> lock(self->state_mu_);
    self->pending_terminal_ = std::move(update);
    self->has_pending_terminal_ = true;
}
