#include "settings_modal.hpp"
#include "model_display.hpp"
#include "skim_fuzzy.hpp"
#include "ui_locale.hpp"
#include "ui_theme.hpp"

#include <tuinator/render/text.hpp>

#include <libtaiji.h>

#include <algorithm>
#include <cstdlib>

SettingsModal::FuzzyOverlayLayout SettingsModal::fuzzy_overlay_layout(const PanelRect& panel) const {
    FuzzyOverlayLayout layout;
    layout.w = std::min(panel.w - 4, 72);
    const int max_h = 22;
    layout.h = std::min(max_h, panel.h - 4);
    layout.x = (panel.w - layout.w) / 2;
    layout.y = (panel.h - layout.h) / 2;
    layout.list_y = layout.y + 4;
    layout.max_rows = std::max(1, layout.h - 6);
    return layout;
}

SettingsModal::ModelDetailOverlayLayout SettingsModal::model_detail_overlay_layout(const PanelRect& panel) const {
    ModelDetailOverlayLayout layout;
    layout.w = std::min(panel.w - 4, 84);
    layout.h = std::min(panel.h - 4, 26);
    layout.x = (panel.w - layout.w) / 2;
    layout.y = (panel.h - layout.h) / 2;
    layout.body_rows = std::max(1, layout.h - 4);
    return layout;
}

bool SettingsModal::fuzzy_overlay_panel_point(tuinator::Point local, const PanelRect& panel, int& panel_x,
                                              int& panel_y) const {
    panel_x = local.x - panel.x;
    panel_y = local.y - panel.y;
    return panel_x >= 0 && panel_y >= 0 && panel_x < panel.w && panel_y < panel.h;
}

void SettingsModal::sync_fuzzy_viewport_to_cursor() {
    sync_fuzzy_list_scroll(fuzzy_overlay_layout(panel_rect()).max_rows);
}

bool SettingsModal::fuzzy_models_match(const std::string& a, const std::string& b) const {
    if (a.empty() || b.empty()) {
        return false;
    }
    if (a == b) {
        return true;
    }
    const std::string ad = model_display_text(a);
    const std::string bd = model_display_text(b);
    return ad == bd || ad == b || a == bd;
}

void SettingsModal::sync_fuzzy_list_scroll(int max_visible_rows) {
    if (max_visible_rows <= 0) {
        fuzzy_list_scroll_ = 0;
        return;
    }
    const int n = static_cast<int>(fuzzy_filtered_.size());
    if (n == 0) {
        fuzzy_list_scroll_ = 0;
        fuzzy_cursor_ = 0;
        return;
    }
    if (fuzzy_cursor_ < 0) {
        fuzzy_cursor_ = 0;
    }
    if (fuzzy_cursor_ >= n) {
        fuzzy_cursor_ = n - 1;
    }
    if (fuzzy_cursor_ < fuzzy_list_scroll_) {
        fuzzy_list_scroll_ = fuzzy_cursor_;
    }
    if (fuzzy_cursor_ >= fuzzy_list_scroll_ + max_visible_rows) {
        fuzzy_list_scroll_ = fuzzy_cursor_ - max_visible_rows + 1;
    }
    const int max_scroll = std::max(0, n - max_visible_rows);
    if (fuzzy_list_scroll_ > max_scroll) {
        fuzzy_list_scroll_ = max_scroll;
    }
    if (fuzzy_list_scroll_ < 0) {
        fuzzy_list_scroll_ = 0;
    }
}

void SettingsModal::rebuild_fuzzy_filter() {
    fuzzy_filtered_.clear();
    std::vector<std::string> lines;
    std::vector<std::string> meta;
    std::vector<std::string> providers;
    lines.reserve(fuzzy_entries_.size());
    meta.reserve(fuzzy_entries_.size());
    providers.reserve(fuzzy_entries_.size());
    for (const FuzzyEntry& e : fuzzy_entries_) {
        lines.push_back(e.line);
        meta.push_back(e.meta);
        providers.push_back(e.provider_id);
    }
    fuzzy_filtered_ = skim_fuzzy_filter_indices(fuzzy_query_, lines, meta, providers);
    if (fuzzy_cursor_ >= static_cast<int>(fuzzy_filtered_.size())) {
        fuzzy_cursor_ = std::max(0, static_cast<int>(fuzzy_filtered_.size()) - 1);
    }
    sync_fuzzy_list_scroll(10);
    if (fuzzy_open_ && fuzzy_picker_mode_ == FuzzyPickerMode::Theme) {
        preview_theme_fuzzy_selection();
    }
}

bool SettingsModal::preview_needs_chat_layout(const Draft& applied, const Draft& next) {
    return applied.ui_locale != next.ui_locale || applied.tool_labels_locale != next.tool_labels_locale ||
           applied.ui_corners != next.ui_corners || applied.tool_call_density != next.tool_call_density ||
           applied.file_diff_layout != next.file_diff_layout ||
           applied.activity_spacing_lines != next.activity_spacing_lines ||
           applied.message_spacing_lines != next.message_spacing_lines ||
           applied.activity_show_pipeline_title != next.activity_show_pipeline_title ||
           applied.tool_expand_show_parameters != next.tool_expand_show_parameters ||
           applied.tool_expand_show_result != next.tool_expand_show_result ||
           applied.tool_expand_args_format != next.tool_expand_args_format ||
           applied.tool_expand_result_format != next.tool_expand_result_format ||
           applied.chat_width != next.chat_width || applied.message_timestamps != next.message_timestamps ||
           applied.message_time_clock != next.message_time_clock ||
           applied.sticky_user_message != next.sticky_user_message ||
           applied.user_message_fill_background != next.user_message_fill_background ||
           applied.assistant_message_fill_background != next.assistant_message_fill_background ||
           applied.user_message_style != next.user_message_style ||
           applied.user_message_align != next.user_message_align ||
           applied.user_message_max_width_pct != next.user_message_max_width_pct ||
           applied.assistant_message_style != next.assistant_message_style ||
           applied.assistant_message_align != next.assistant_message_align ||
           applied.assistant_message_max_width_pct != next.assistant_message_max_width_pct ||
           applied.keybinding_style != next.keybinding_style ||
           applied.vim_escape_sequence != next.vim_escape_sequence || applied.leader_key != next.leader_key;
}

void SettingsModal::preview_theme_fuzzy_selection() {
    if (fuzzy_picker_mode_ != FuzzyPickerMode::Theme || fuzzy_filtered_.empty()) {
        return;
    }
    if (fuzzy_cursor_ < 0 || fuzzy_cursor_ >= static_cast<int>(fuzzy_filtered_.size())) {
        return;
    }
    const FuzzyEntry& entry = fuzzy_entries_[static_cast<std::size_t>(fuzzy_filtered_[fuzzy_cursor_])];
    if (entry.model.empty() || entry.model == draft_.ui_theme) {
        return;
    }
    draft_.ui_theme = entry.model;
    if (on_preview_) {
        on_preview_(draft_);
    }
}

std::string SettingsModal::provider_display_label() const {
    const std::string id = provider_display_id();
    for (std::size_t i = 0; i < draft_.provider_options.size(); ++i) {
        if (draft_.provider_options[i] == id && i < draft_.provider_labels.size() &&
            !draft_.provider_labels[i].empty()) {
            return draft_.provider_labels[i];
        }
    }
    return id;
}

std::string SettingsModal::model_display_text(const std::string& model) const {
    return format_model_display_label(model);
}

std::string SettingsModal::current_model_id() const {
    std::string model = draft_.model;
    if (model.empty()) {
        model = draft_.model_default;
    }
    return model;
}

bool SettingsModal::model_setting_show_temperature() const {
    return !draft_.model_catalog_known || draft_.model_catalog_temperature;
}

bool SettingsModal::model_setting_show_max_tokens() const {
    // models.dev documents limit.output as a ceiling only; there is no "max_tokens ctrl"
    // flag. Models like Claude Opus expose fixed generation params (temperature: false);
    // gate max_tokens the same way as temperature for known catalog entries.
    return !draft_.model_catalog_known || draft_.model_catalog_temperature;
}

bool SettingsModal::model_setting_show_context_limit() const {
    return !draft_.model_catalog_known || draft_.model_catalog_context > 0;
}

bool SettingsModal::model_context_limit_fixed() const {
    return draft_.model_catalog_known && draft_.model_catalog_context > 0;
}

std::string SettingsModal::stt_driver_display() const {
    for (std::size_t i = 0; i < draft_.stt_driver_options.size(); ++i) {
        if (draft_.stt_driver_options[i] == draft_.stt_driver) {
            if (i < draft_.stt_driver_labels.size() && !draft_.stt_driver_labels[i].empty()) {
                return draft_.stt_driver_labels[i];
            }
            break;
        }
    }
    if (draft_.stt_driver.empty()) {
        return "(wuji default)";
    }
    return draft_.stt_driver;
}

void SettingsModal::sync_context_from_catalog() {
    if (model_context_limit_fixed()) {
        draft_.context_window = draft_.model_catalog_context;
        draft_.context_window_set = false;
    }
}

void SettingsModal::refresh_model_catalog_hints() {
    if (handle_ == 0) {
        return;
    }
    const std::string provider = provider_display_id();
    const std::string model = current_model_id();
    if (provider.empty() || model.empty()) {
        draft_.model_catalog_known = false;
        draft_.model_catalog_temperature = false;
        draft_.model_catalog_context = 0;
        draft_.model_catalog_output = 0;
        return;
    }
    char* raw = taiji_provider_model_details(handle_, const_cast<char*>(provider.c_str()),
                                             const_cast<char*>(model.c_str()));
    if (raw == nullptr) {
        return;
    }
    const std::string json = raw;
    std::free(raw);
    if (settings_json_has_error(json)) {
        return;
    }
    apply_model_catalog_json(json, draft_);
    sync_context_from_catalog();
}

std::string SettingsModal::format_context_window(int tokens) const {
    if (tokens >= 1'000'000) {
        return std::to_string(tokens / 1'000'000) + "M";
    }
    if (tokens >= 1000) {
        return std::to_string(tokens / 1000) + "k";
    }
    return std::to_string(tokens);
}

void SettingsModal::toggle_scope() {
    if (chat_only_) {
        return;
    }
    draft_.scope = draft_.scope == "chat" ? "project" : "chat";
    rebuild_rows();
    selected_row_ = first_interactive_row();
    note_dirty();
}

std::string SettingsModal::skill_state(const std::string& name) const {
    const bool denied =
        std::find(draft_.skills_deny.begin(), draft_.skills_deny.end(), name) != draft_.skills_deny.end();
    const bool pinned =
        std::find(draft_.skills_allow.begin(), draft_.skills_allow.end(), name) != draft_.skills_allow.end();
    if (denied) {
        return "off";
    }
    if (pinned) {
        return "pinned";
    }
    return "auto";
}

namespace {

std::string mcp_tool_ref_key(const std::string& server, const std::string& tool) {
    return server + ":" + tool;
}

} // namespace

bool SettingsModal::mcp_server_expanded(const std::string& server) const {
    return std::find(mcp_expanded_servers_.begin(), mcp_expanded_servers_.end(), server) !=
           mcp_expanded_servers_.end();
}

bool SettingsModal::mcp_server_has_tools(const std::string& server) const {
    for (const Draft::MCPToolEntry& tool : draft_.mcp_tools) {
        if (tool.server == server) {
            return true;
        }
    }
    return false;
}

void SettingsModal::toggle_mcp_server_expanded(const std::string& server) {
    auto it = std::find(mcp_expanded_servers_.begin(), mcp_expanded_servers_.end(), server);
    if (it == mcp_expanded_servers_.end()) {
        mcp_expanded_servers_.push_back(server);
        std::sort(mcp_expanded_servers_.begin(), mcp_expanded_servers_.end());
    } else {
        mcp_expanded_servers_.erase(it);
    }
}

bool SettingsModal::mcp_tool_denied(const std::string& server, const std::string& tool) const {
    const std::string ref = mcp_tool_ref_key(server, tool);
    for (const std::string& deny : draft_.mcp_tools_deny) {
        if (deny == ref) {
            return true;
        }
    }
    return false;
}

void SettingsModal::toggle_mcp_tool_denied(const std::string& server, const std::string& tool) {
    const std::string ref = mcp_tool_ref_key(server, tool);
    auto it = std::find(draft_.mcp_tools_deny.begin(), draft_.mcp_tools_deny.end(), ref);
    if (it == draft_.mcp_tools_deny.end()) {
        draft_.mcp_tools_deny.push_back(ref);
        std::sort(draft_.mcp_tools_deny.begin(), draft_.mcp_tools_deny.end());
    } else {
        draft_.mcp_tools_deny.erase(it);
    }
}

std::string SettingsModal::mcp_tool_description(const std::string& server, const std::string& tool) const {
    for (const Draft::MCPToolEntry& entry : draft_.mcp_tools) {
        if (entry.server == server && entry.name == tool) {
            return entry.description;
        }
    }
    return {};
}

bool SettingsModal::builtin_tool_denied(const std::string& tool) const {
    return std::find(draft_.builtin_tools_deny.begin(), draft_.builtin_tools_deny.end(), tool) !=
           draft_.builtin_tools_deny.end();
}

void SettingsModal::toggle_builtin_tool_denied(const std::string& tool) {
    auto it = std::find(draft_.builtin_tools_deny.begin(), draft_.builtin_tools_deny.end(), tool);
    if (it == draft_.builtin_tools_deny.end()) {
        draft_.builtin_tools_deny.push_back(tool);
        std::sort(draft_.builtin_tools_deny.begin(), draft_.builtin_tools_deny.end());
    } else {
        draft_.builtin_tools_deny.erase(it);
    }
}

bool SettingsModal::pack_enabled(const std::string& name) const {
    if (draft_.packs_allow.empty()) {
        return true;
    }
    return std::find(draft_.packs_allow.begin(), draft_.packs_allow.end(), name) != draft_.packs_allow.end();
}

void SettingsModal::toggle_pack_enabled(const std::string& name) {
    const bool enabled = pack_enabled(name);
    if (enabled) {
        if (draft_.packs_allow.empty()) {
            for (const std::string& pack : draft_.packs_available) {
                if (pack != name) {
                    draft_.packs_allow.push_back(pack);
                }
            }
            std::sort(draft_.packs_allow.begin(), draft_.packs_allow.end());
            return;
        }
        draft_.packs_allow.erase(std::remove(draft_.packs_allow.begin(), draft_.packs_allow.end(), name),
                                  draft_.packs_allow.end());
        return;
    }
    draft_.packs_allow.push_back(name);
    std::sort(draft_.packs_allow.begin(), draft_.packs_allow.end());
    if (draft_.packs_allow.size() == draft_.packs_available.size()) {
        draft_.packs_allow.clear();
    }
}

void SettingsModal::cycle_skill_state(const std::string& name) {
    const std::string state = skill_state(name);
    auto erase_name = [&](std::vector<std::string>& list) {
        list.erase(std::remove(list.begin(), list.end(), name), list.end());
    };
    erase_name(draft_.skills_allow);
    erase_name(draft_.skills_deny);
    if (state == "auto") {
        draft_.skills_allow.push_back(name);
        std::sort(draft_.skills_allow.begin(), draft_.skills_allow.end());
    } else if (state == "pinned") {
        draft_.skills_deny.push_back(name);
        std::sort(draft_.skills_deny.begin(), draft_.skills_deny.end());
    }
}

void SettingsModal::apply_fuzzy_pick(const FuzzyEntry& pick) {
    if (fuzzy_picker_mode_ == FuzzyPickerMode::Theme) {
        if (!pick.model.empty()) {
            draft_.ui_theme = pick.model;
            note_dirty();
            if (on_preview_) {
                on_preview_(draft_);
            }
        }
        return;
    }
    if (fuzzy_picker_mode_ == FuzzyPickerMode::Provider) {
        std::size_t idx = draft_.provider_options.size();
        for (std::size_t i = 0; i < draft_.provider_options.size(); ++i) {
            if (draft_.provider_options[i] == pick.provider_id) {
                idx = i;
                break;
            }
        }
        if (fuzzy_provider_project_) {
            draft_.project_default_provider = pick.provider_id;
        } else {
            draft_.provider = pick.provider_id;
            if (idx < draft_.provider_models.size()) {
                draft_.model = model_display_text(draft_.provider_models[idx]);
            }
        }
        refresh_model_catalog_hints();
        rebuild_rows();
        return;
    }
    draft_.provider = pick.provider_id;
    draft_.model = pick.model;
    refresh_model_catalog_hints();
    rebuild_rows();
}

void SettingsModal::cycle_provider_row(int row, int direction) {
    if (row < 0 || row >= static_cast<int>(rows_.size())) {
        return;
    }
    const Row& r = rows_[row];
    if (r.kind != Row::Kind::ProviderCycle || draft_.provider_options.empty()) {
        return;
    }
    const int dir = direction >= 0 ? 1 : -1;
    const std::string current =
        r.enum_key == "project_provider" ? draft_.project_default_provider : provider_display_id();
    std::size_t idx = 0;
    for (std::size_t i = 0; i < draft_.provider_options.size(); ++i) {
        if (draft_.provider_options[i] == current) {
            idx = i;
            break;
        }
    }
    const int n = static_cast<int>(draft_.provider_options.size());
    const int next = (static_cast<int>(idx) + dir + n) % n;
    const std::string picked = draft_.provider_options[static_cast<std::size_t>(next)];
    if (r.enum_key == "project_provider") {
        draft_.project_default_provider = picked;
    } else {
        draft_.provider = picked;
        if (next < static_cast<int>(draft_.provider_models.size())) {
            draft_.model = model_display_text(draft_.provider_models[static_cast<std::size_t>(next)]);
        }
    }
    refresh_model_catalog_hints();
    rebuild_rows();
    note_dirty();
}

void SettingsModal::open_provider_fuzzy(bool project_scope) {
    fuzzy_picker_mode_ = FuzzyPickerMode::Provider;
    fuzzy_provider_project_ = project_scope;
    fuzzy_entries_.clear();
    const std::string current =
        project_scope ? draft_.project_default_provider : provider_display_id();
    for (std::size_t i = 0; i < draft_.provider_options.size(); ++i) {
        const std::string& id = draft_.provider_options[i];
        std::string label = id;
        if (i < draft_.provider_labels.size() && !draft_.provider_labels[i].empty()) {
            label = draft_.provider_labels[i];
        }
        FuzzyEntry entry;
        entry.provider_id = id;
        entry.line = label;
        entry.meta = id + " " + label;
        fuzzy_entries_.push_back(std::move(entry));
    }
    fuzzy_query_.clear();
    fuzzy_list_scroll_ = 0;
    rebuild_fuzzy_filter();
    fuzzy_cursor_ = 0;
    for (int row = 0; row < static_cast<int>(fuzzy_filtered_.size()); ++row) {
        const FuzzyEntry& entry = fuzzy_entries_[static_cast<std::size_t>(fuzzy_filtered_[row])];
        if (entry.provider_id == current) {
            fuzzy_cursor_ = row;
            break;
        }
    }
    sync_fuzzy_viewport_to_cursor();
    fuzzy_open_ = true;
    mark_dirty();
}

void SettingsModal::open_model_detail(const std::string& model_id) {
    model_detail_lines_.clear();
    model_detail_scroll_ = 0;
    model_detail_open_ = false;
    if (handle_ == 0 || model_id.empty()) {
        return;
    }
    const std::string provider = provider_display_id();
    char* raw = taiji_provider_model_details(handle_, const_cast<char*>(provider.c_str()),
                                             const_cast<char*>(model_id.c_str()));
    if (raw != nullptr) {
        model_detail_lines_ = parse_taiji_model_detail_lines(raw);
        std::free(raw);
    }
    if (model_detail_lines_.empty()) {
        model_detail_lines_.push_back("No details available.");
    }
    model_detail_open_ = true;
    mark_dirty();
}

bool SettingsModal::handle_model_detail_event(const tuinator::Event& event) {
    if (!model_detail_open_) {
        return false;
    }
    const PanelRect panel = panel_rect();
    const int body_rows = model_detail_overlay_layout(panel).body_rows;

    if (const auto* key = std::get_if<tuinator::KeyPress>(&event)) {
        if (key->key == tuinator::Key::Escape) {
            model_detail_open_ = false;
            mark_dirty();
            return true;
        }
        if (key->key == tuinator::Key::Up) {
            model_detail_scroll_ = std::max(0, model_detail_scroll_ - 1);
            mark_dirty();
            return true;
        }
        if (key->key == tuinator::Key::Down) {
            const int max_scroll =
                std::max(0, static_cast<int>(model_detail_lines_.size()) - body_rows);
            model_detail_scroll_ = std::min(max_scroll, model_detail_scroll_ + 1);
            mark_dirty();
            return true;
        }
        return true;
    }
    if (const auto* mouse = std::get_if<tuinator::MouseEvent>(&event)) {
        if (mouse->action == tuinator::MouseAction::WheelUp || mouse->action == tuinator::MouseAction::WheelDown) {
            const int step = 2;
            const int delta = mouse->action == tuinator::MouseAction::WheelUp ? -step : step;
            const int max_scroll =
                std::max(0, static_cast<int>(model_detail_lines_.size()) - body_rows);
            model_detail_scroll_ = std::max(0, std::min(max_scroll, model_detail_scroll_ + delta));
            mark_dirty();
            return true;
        }
        if (mouse->action == tuinator::MouseAction::Click || mouse->action == tuinator::MouseAction::Release) {
            model_detail_open_ = false;
            mark_dirty();
            return true;
        }
        return true;
    }
    return true;
}

bool SettingsModal::hit_model_row_help(tuinator::Point local) const {
    int row = 0;
    if (!hit_content_row(local, row) || row < 0 || row >= static_cast<int>(rows_.size()) ||
        rows_[static_cast<std::size_t>(row)].enum_key != "model") {
        return false;
    }
    const PanelRect panel = panel_rect();
    return local.x >= panel.x + panel.w - 6 && local.x < panel.x + panel.w - 1;
}

void SettingsModal::paint_model_detail_overlay(tuinator::Canvas& clipped, const PanelRect& panel) const {
    if (!model_detail_open_) {
        return;
    }
    const ModelDetailOverlayLayout layout = model_detail_overlay_layout(panel);
    const int dx = layout.x;
    const int dy = layout.y;
    const int dw = layout.w;
    const int dh = layout.h;
    const tuinator::Theme& theme = ui_app_theme();
    tuinator::Style border = theme.muted;
    border.foreground_rgb = ui_border_chrome();
    border.bold = true;
    tuinator::Style bg = ui_overlay_panel_style();
    clipped.fill_rect({dx, dy, dw, dh}, ' ', bg);
    clipped.draw_box({dx, dy, dw, dh}, border, theme.glyphs);
    tuinator::Style title = theme.heading;
    title.bold = true;
    title.background_rgb = bg.background_rgb;
    clipped.draw_text({dx + 2, dy}, " Model details ", title);
    const int body_y = dy + 2;
    for (int row = 0; row < layout.body_rows; ++row) {
        const int idx = model_detail_scroll_ + row;
        if (idx >= static_cast<int>(model_detail_lines_.size())) {
            break;
        }
        std::string line = model_detail_lines_[static_cast<std::size_t>(idx)];
        if (static_cast<int>(line.size()) > dw - 4) {
            line = line.substr(0, static_cast<std::size_t>(dw - 5)) + "…";
        }
        tuinator::Style line_style = theme.label;
        line_style.background_rgb = bg.background_rgb;
        if (row == 0) {
            line_style.bold = true;
        }
        clipped.draw_text({dx + 2, body_y + row}, line, line_style);
    }
    tuinator::Style hint = theme.muted;
    hint.dim = true;
    hint.background_rgb = bg.background_rgb;
    clipped.draw_text({dx + 2, dy + dh - 2}, " Esc: close  ↑↓: scroll ", hint);
}

void SettingsModal::open_theme_fuzzy() {
    fuzzy_picker_mode_ = FuzzyPickerMode::Theme;
    fuzzy_theme_revert_id_ = draft_.ui_theme;
    fuzzy_entries_.clear();
    const std::vector<std::string> ids = ui_list_theme_ids();
    for (const std::string& id : ids) {
        FuzzyEntry entry;
        entry.model = id;
        // Same row text as Ctrl+T: the display name, not "id · name".
        entry.line = ui_is_bundled_theme(id) ? ui_theme_display_name(id) : id;
        entry.meta = id + " " + ui_theme_display_name(id) + " theme color palette stylesheet";
        fuzzy_entries_.push_back(std::move(entry));
    }
    if (std::find(ids.begin(), ids.end(), draft_.ui_theme) == ids.end() && !draft_.ui_theme.empty()) {
        FuzzyEntry entry;
        entry.model = draft_.ui_theme;
        entry.line = draft_.ui_theme;
        entry.meta = draft_.ui_theme;
        fuzzy_entries_.push_back(std::move(entry));
    }
    fuzzy_query_.clear();
    fuzzy_list_scroll_ = 0;
    rebuild_fuzzy_filter();
    fuzzy_cursor_ = 0;
    for (int row = 0; row < static_cast<int>(fuzzy_filtered_.size()); ++row) {
        const FuzzyEntry& entry = fuzzy_entries_[static_cast<std::size_t>(fuzzy_filtered_[row])];
        if (entry.model == draft_.ui_theme) {
            fuzzy_cursor_ = row;
            break;
        }
    }
    sync_fuzzy_viewport_to_cursor();
    fuzzy_open_ = true;
    mark_dirty();
}

void SettingsModal::open_model_fuzzy() {
    fuzzy_picker_mode_ = FuzzyPickerMode::Model;
    fuzzy_entries_.clear();
    const std::string active_provider = provider_display_id();

    auto push_model = [&](const std::string& model_id, const std::string& label) {
        if (model_id.empty()) {
            return;
        }
        for (const FuzzyEntry& existing : fuzzy_entries_) {
            if (existing.model == model_id) {
                return;
            }
        }
        FuzzyEntry entry;
        const std::string display = model_display_text(model_id);
        entry.provider_id = active_provider;
        entry.model = model_id;
        entry.line = label.empty() ? display : label;
        entry.meta = model_id + " " + label + " " + display;
        fuzzy_entries_.push_back(std::move(entry));
    };

    if (handle_ != 0 && !active_provider.empty()) {
        char* raw = taiji_provider_models(handle_, const_cast<char*>(active_provider.c_str()));
        if (raw != nullptr) {
            const std::vector<ProviderModelPick> picks = parse_taiji_provider_models_response(raw);
            std::free(raw);
            for (const ProviderModelPick& pick : picks) {
                std::string line = pick.name;
                if (line != pick.id && line != model_display_text(pick.id)) {
                    line = pick.name + "  ·  " + model_display_text(pick.id);
                } else {
                    line = model_display_text(pick.id);
                }
                push_model(pick.id, line);
            }
        }
    }

    if (fuzzy_entries_.empty()) {
        if (!draft_.model.empty()) {
            push_model(draft_.model, "");
        }
        for (std::size_t i = 0; i < draft_.provider_options.size(); ++i) {
            if (draft_.provider_options[i] != active_provider) {
                continue;
            }
            std::string model;
            if (i < draft_.provider_models.size()) {
                model = draft_.provider_models[i];
            }
            if (model.empty()) {
                model = draft_.model_default;
            }
            push_model(model, "");
            break;
        }
    } else if (!draft_.model.empty()) {
        push_model(draft_.model, "");
    }
    fuzzy_query_.clear();
    fuzzy_list_scroll_ = 0;
    rebuild_fuzzy_filter();
    std::string current_model = draft_.model;
    if (current_model.empty()) {
        current_model = draft_.model_default;
    }
    fuzzy_cursor_ = 0;
    for (int row = 0; row < static_cast<int>(fuzzy_filtered_.size()); ++row) {
        const FuzzyEntry& entry = fuzzy_entries_[static_cast<std::size_t>(fuzzy_filtered_[row])];
        if (fuzzy_models_match(entry.model, current_model)) {
            fuzzy_cursor_ = row;
            break;
        }
    }
    sync_fuzzy_viewport_to_cursor();
    fuzzy_open_ = true;
    mark_dirty();
}

void SettingsModal::paint_fuzzy_overlay(tuinator::Canvas& clipped, const PanelRect& panel) const {
    if (!fuzzy_open_) {
        return;
    }
    const FuzzyOverlayLayout layout = fuzzy_overlay_layout(panel);
    const int w = layout.w;
    const int h = layout.h;
    const int x = layout.x;
    const int y = layout.y;
    const tuinator::Theme& theme = ui_app_theme();
    tuinator::Style border = theme.muted;
    border.foreground_rgb = ui_border_chrome();
    tuinator::Style bg = ui_overlay_panel_style();
    clipped.fill_rect({x, y, w, h}, ' ', bg);
    clipped.draw_box({x, y, w, h}, border, theme.glyphs);
    tuinator::Style title = theme.heading;
    title.bold = true;
    std::string title_text = " Select Model ";
    if (fuzzy_picker_mode_ == FuzzyPickerMode::Provider) {
        title_text = " Select Provider ";
    } else if (fuzzy_picker_mode_ == FuzzyPickerMode::Theme) {
        title_text = " Select Color Theme ";
    } else if (fuzzy_picker_mode_ == FuzzyPickerMode::Model) {
        title_text = " Model · " + provider_display_label() + " ";
    }
    if (static_cast<int>(title_text.size()) > w - 4) {
        title_text = title_text.substr(0, static_cast<std::size_t>(w - 4));
    }
    clipped.draw_text({x + 2, y}, title_text, title);
    const std::string query_line = "> " + fuzzy_query_ + "_";
    clipped.draw_text({x + 2, y + 2}, query_line.substr(0, static_cast<std::size_t>(w - 4)), theme.label);
    const int list_y = layout.list_y;
    const int max_rows = layout.max_rows;
    if (fuzzy_filtered_.empty()) {
        tuinator::Style empty_style = theme.label;
        empty_style.dim = true;
        const char* msg = " (no matches)";
        if (fuzzy_entries_.empty()) {
            if (fuzzy_picker_mode_ == FuzzyPickerMode::Provider) {
                msg = " (no providers — run: taiji providers refresh)";
            } else if (fuzzy_picker_mode_ == FuzzyPickerMode::Theme) {
                msg = " (no themes — run: taiji theme init)";
            } else {
                msg = " (no models)";
            }
        }
        clipped.draw_text({x + 2, list_y}, msg, empty_style);
    }
    for (int row = 0; row < max_rows; ++row) {
        const int idx = fuzzy_list_scroll_ + row;
        if (idx >= static_cast<int>(fuzzy_filtered_.size())) {
            break;
        }
        const FuzzyEntry& entry = fuzzy_entries_[static_cast<std::size_t>(fuzzy_filtered_[idx])];
        tuinator::Style line_style = theme.label;
        if (idx == fuzzy_cursor_) {
            line_style = ui_list_selection_style(true);
        }
        std::string prefix = idx == fuzzy_cursor_ ? "> " : "  ";
        std::string line = prefix + entry.line;
        if (static_cast<int>(line.size()) > w - 4) {
            line = line.substr(0, static_cast<std::size_t>(w - 5)) + "…";
        }
        clipped.draw_text({x + 2, list_y + row}, line, line_style);
    }
    if (static_cast<int>(fuzzy_filtered_.size()) > max_rows) {
        tuinator::Style scroll_hint = theme.label;
        scroll_hint.dim = true;
        const std::string hint = std::to_string(fuzzy_cursor_ + 1) + "/" +
                                 std::to_string(fuzzy_filtered_.size()) + "  ↑↓";
        clipped.draw_text({x + w - static_cast<int>(hint.size()) - 2, y + h - 2}, hint, scroll_hint);
    }
}

bool SettingsModal::handle_fuzzy_event(const tuinator::Event& event) {
    if (!fuzzy_open_) {
        return false;
    }
    const PanelRect panel = panel_rect();
    const FuzzyOverlayLayout layout = fuzzy_overlay_layout(panel);
    const int fuzzy_visible_rows = layout.max_rows;

    if (const auto* mouse = std::get_if<tuinator::MouseEvent>(&event)) {
        int panel_x = 0;
        int panel_y = 0;
        if (!fuzzy_overlay_panel_point(to_local(mouse->position), panel, panel_x, panel_y)) {
            return true;
        }
        const bool in_overlay = panel_x >= layout.x && panel_x < layout.x + layout.w && panel_y >= layout.y &&
                                panel_y < layout.y + layout.h;
        if (mouse->action == tuinator::MouseAction::WheelUp || mouse->action == tuinator::MouseAction::WheelDown) {
            if (!in_overlay || fuzzy_filtered_.empty()) {
                return true;
            }
            const int step = 3;
            const int delta = mouse->action == tuinator::MouseAction::WheelUp ? -step : step;
            const int max_scroll = std::max(0, static_cast<int>(fuzzy_filtered_.size()) - fuzzy_visible_rows);
            fuzzy_list_scroll_ = std::max(0, std::min(max_scroll, fuzzy_list_scroll_ + delta));
            mark_dirty();
            return true;
        }
        if (in_overlay && panel_y >= layout.list_y && panel_y < layout.list_y + fuzzy_visible_rows &&
            (mouse->action == tuinator::MouseAction::Click || mouse->action == tuinator::MouseAction::Release)) {
            const int row = panel_y - layout.list_y;
            const int idx = fuzzy_list_scroll_ + row;
            if (idx >= 0 && idx < static_cast<int>(fuzzy_filtered_.size())) {
                fuzzy_cursor_ = idx;
                sync_fuzzy_list_scroll(fuzzy_visible_rows);
                preview_theme_fuzzy_selection();
                if (mouse->action == tuinator::MouseAction::Release &&
                    mouse->button == tuinator::MouseButton::Left) {
                    const FuzzyEntry& pick = fuzzy_entries_[static_cast<std::size_t>(fuzzy_filtered_[idx])];
                    apply_fuzzy_pick(pick);
                    note_dirty();
                    fuzzy_open_ = false;
                }
                mark_dirty();
            }
            return true;
        }
        return true;
    }

    if (const auto* paste = std::get_if<tuinator::ClipboardPaste>(&event)) {
        if (!paste->text.empty()) {
            fuzzy_query_ += paste->text;
            rebuild_fuzzy_filter();
            fuzzy_cursor_ = 0;
            fuzzy_list_scroll_ = 0;
            mark_dirty();
        }
        return true;
    }
    const auto* key = std::get_if<tuinator::KeyPress>(&event);
    if (key != nullptr) {
        if (key->key == tuinator::Key::Escape) {
            if (fuzzy_picker_mode_ == FuzzyPickerMode::Theme) {
                draft_.ui_theme = fuzzy_theme_revert_id_;
                if (on_preview_) {
                    on_preview_(draft_);
                }
            }
            fuzzy_open_ = false;
            mark_dirty();
            return true;
        }
        if (key->key == tuinator::Key::Enter) {
            if (!fuzzy_filtered_.empty() && fuzzy_cursor_ < static_cast<int>(fuzzy_filtered_.size())) {
                const FuzzyEntry& pick = fuzzy_entries_[static_cast<std::size_t>(fuzzy_filtered_[fuzzy_cursor_])];
                apply_fuzzy_pick(pick);
                note_dirty();
            }
            fuzzy_open_ = false;
            mark_dirty();
            return true;
        }
        if (key->key == tuinator::Key::Up) {
            fuzzy_cursor_ = std::max(0, fuzzy_cursor_ - 1);
            sync_fuzzy_list_scroll(fuzzy_visible_rows);
            preview_theme_fuzzy_selection();
            mark_dirty();
            return true;
        }
        if (key->key == tuinator::Key::Down) {
            if (!fuzzy_filtered_.empty()) {
                fuzzy_cursor_ = std::min(static_cast<int>(fuzzy_filtered_.size()) - 1, fuzzy_cursor_ + 1);
                sync_fuzzy_list_scroll(fuzzy_visible_rows);
                preview_theme_fuzzy_selection();
                mark_dirty();
            }
            return true;
        }
        if (key->key == tuinator::Key::PageUp) {
            fuzzy_cursor_ = std::max(0, fuzzy_cursor_ - fuzzy_visible_rows);
            sync_fuzzy_list_scroll(fuzzy_visible_rows);
            preview_theme_fuzzy_selection();
            mark_dirty();
            return true;
        }
        if (key->key == tuinator::Key::PageDown) {
            if (!fuzzy_filtered_.empty()) {
                fuzzy_cursor_ =
                    std::min(static_cast<int>(fuzzy_filtered_.size()) - 1, fuzzy_cursor_ + fuzzy_visible_rows);
                sync_fuzzy_list_scroll(fuzzy_visible_rows);
                preview_theme_fuzzy_selection();
                mark_dirty();
            }
            return true;
        }
        if (key->key == tuinator::Key::Home) {
            fuzzy_cursor_ = 0;
            sync_fuzzy_list_scroll(fuzzy_visible_rows);
            preview_theme_fuzzy_selection();
            mark_dirty();
            return true;
        }
        if (key->key == tuinator::Key::End) {
            if (!fuzzy_filtered_.empty()) {
                fuzzy_cursor_ = static_cast<int>(fuzzy_filtered_.size()) - 1;
                sync_fuzzy_list_scroll(fuzzy_visible_rows);
                preview_theme_fuzzy_selection();
                mark_dirty();
            }
            return true;
        }
        if (key->key == tuinator::Key::Backspace) {
            if (!fuzzy_query_.empty()) {
                fuzzy_query_.pop_back();
                rebuild_fuzzy_filter();
                fuzzy_cursor_ = 0;
                fuzzy_list_scroll_ = 0;
                mark_dirty();
            }
            return true;
        }
        if (tuinator::allows_text_insert_modifiers(*key)) {
            const std::string insert = tuinator::keypress_insert_text(*key);
            if (!insert.empty()) {
                fuzzy_query_ += insert;
                rebuild_fuzzy_filter();
                fuzzy_cursor_ = 0;
                fuzzy_list_scroll_ = 0;
                mark_dirty();
                return true;
            }
        }
        return true;
    }
    return true;
}

namespace {

std::string web_json_unescape(const std::string& raw) {
    std::string out;
    out.reserve(raw.size());
    for (std::size_t i = 0; i < raw.size(); ++i) {
        if (raw[i] != '\\' || i + 1 >= raw.size()) {
            out.push_back(raw[i]);
            continue;
        }
        const char next = raw[i + 1];
        switch (next) {
            case '"':
            case '\\':
            case '/':
                out.push_back(next);
                break;
            case 'n':
                out.push_back('\n');
                break;
            case 'r':
                out.push_back('\r');
                break;
            case 't':
                out.push_back('\t');
                break;
            default:
                out.push_back(next);
                break;
        }
        ++i;
    }
    return out;
}

std::string web_json_string(const std::string& json, const std::string& key) {
    const std::string needle = "\"" + key + "\":";
    const std::size_t pos = json.find(needle);
    if (pos == std::string::npos) {
        return "";
    }
    std::size_t i = pos + needle.size();
    while (i < json.size() && (json[i] == ' ' || json[i] == '\t' || json[i] == '\n' || json[i] == '\r')) {
        ++i;
    }
    if (i >= json.size() || json[i] != '"') {
        return "";
    }
    ++i;
    std::string raw;
    while (i < json.size()) {
        if (json[i] == '"') {
            return web_json_unescape(raw);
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

bool web_json_bool(const std::string& json, const std::string& key, bool fallback = false) {
    const std::string needle = "\"" + key + "\":";
    const std::size_t pos = json.find(needle);
    if (pos == std::string::npos) {
        return fallback;
    }
    std::size_t i = pos + needle.size();
    while (i < json.size() && (json[i] == ' ' || json[i] == '\t' || json[i] == '\n' || json[i] == '\r')) {
        ++i;
    }
    if (json.compare(i, 4, "true") == 0) {
        return true;
    }
    if (json.compare(i, 5, "false") == 0) {
        return false;
    }
    return fallback;
}

int web_json_int(const std::string& json, const std::string& key, int fallback = 0) {
    const std::string needle = "\"" + key + "\":";
    const std::size_t pos = json.find(needle);
    if (pos == std::string::npos) {
        return fallback;
    }
    std::size_t i = pos + needle.size();
    while (i < json.size() && (json[i] == ' ' || json[i] == '\t' || json[i] == '\n' || json[i] == '\r')) {
        ++i;
    }
    return std::atoi(json.c_str() + i);
}

std::string web_json_object_field(const std::string& json, const std::string& key) {
    const std::string needle = "\"" + key + "\":";
    const std::size_t pos = json.find(needle);
    if (pos == std::string::npos) {
        return "";
    }
    std::size_t i = pos + needle.size();
    while (i < json.size() && (json[i] == ' ' || json[i] == '\t' || json[i] == '\n' || json[i] == '\r')) {
        ++i;
    }
    if (i >= json.size() || (json[i] != '{' && json[i] != '[')) {
        return "";
    }
    const char open = json[i];
    const char close = open == '{' ? '}' : ']';
    int depth = 0;
    const std::size_t start = i;
    for (; i < json.size(); ++i) {
        if (json[i] == '"') {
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
        if (json[i] == open) {
            ++depth;
        } else if (json[i] == close) {
            --depth;
            if (depth == 0) {
                return json.substr(start, i - start + 1);
            }
        }
    }
    return "";
}

std::vector<std::string> web_json_objects_in_array(const std::string& array_json) {
    std::vector<std::string> out;
    if (array_json.empty() || array_json.front() != '[') {
        return out;
    }
    int depth = 0;
    std::size_t start = std::string::npos;
    for (std::size_t i = 0; i < array_json.size(); ++i) {
        if (array_json[i] == '"') {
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
        if (array_json[i] == '{') {
            if (depth == 0) {
                start = i;
            }
            ++depth;
        } else if (array_json[i] == '}') {
            --depth;
            if (depth == 0 && start != std::string::npos) {
                out.push_back(array_json.substr(start, i - start + 1));
                start = std::string::npos;
            }
        }
    }
    return out;
}

std::vector<std::string> split_qr_lines(const std::string& text) {
    std::vector<std::string> lines;
    std::size_t start = 0;
    while (start <= text.size()) {
        const std::size_t nl = text.find('\n', start);
        std::string line =
            nl == std::string::npos ? text.substr(start) : text.substr(start, nl - start);
        if (!line.empty() && line.back() == '\r') {
            line.pop_back();
        }
        if (!line.empty() || nl != std::string::npos) {
            lines.push_back(std::move(line));
        }
        if (nl == std::string::npos) {
            break;
        }
        start = nl + 1;
    }
    while (!lines.empty() && lines.back().empty()) {
        lines.pop_back();
    }
    return lines;
}

} // namespace

void SettingsModal::set_web_admin_state_for_test(const WebAdminState& state) {
    web_admin_test_override_ = true;
    web_admin_ = state;
    if (category_ == Category::WebUsers) {
        rebuild_rows();
    }
}

void SettingsModal::select_category_for_test(Category cat) {
    set_category(cat);
    focus_nav_ = false;
}

void SettingsModal::open_qr_overlay_for_test() {
    qr_overlay_open_ = true;
    mark_dirty();
}

void SettingsModal::open_create_user_overlay_for_test() {
    open_create_user_overlay();
}

void SettingsModal::parse_web_admin_state_json(const std::string& json) {
    if (json.empty()) {
        return;
    }
    const std::string prev_qr_mode = web_admin_.qr_mode.empty() ? "login" : web_admin_.qr_mode;
    const std::string prev_status = web_admin_.status_message;

    WebAdminState next;
    next.qr_mode = prev_qr_mode;
    next.status_message = prev_status;
    next.running = web_json_bool(json, "running", false);
    next.managed_by_tui = web_json_bool(json, "managed_by_tui", false);
    next.addr = web_json_string(json, "addr");
    next.login_url = web_json_string(json, "login_url");
    next.admin_pair_url = web_json_string(json, "admin_pair_url");
    next.pairing_code = web_json_string(json, "pairing_code");
    next.qr_login = web_json_string(json, "qr_login");
    next.qr_admin = web_json_string(json, "qr_admin");
    next.paired_devices_count = web_json_int(json, "paired_devices_count", 0);
    next.allow_signup = web_json_bool(json, "allow_signup", true);

    const std::string users_arr = web_json_object_field(json, "users");
    for (const std::string& obj : web_json_objects_in_array(users_arr)) {
        WebUserEntry u;
        u.id = web_json_string(obj, "id");
        u.username = web_json_string(obj, "username");
        u.role = web_json_string(obj, "role");
        u.status = web_json_string(obj, "status");
        if (u.role.empty()) {
            u.role = "user";
        }
        if (u.status.empty()) {
            u.status = "approved";
        }
        if (!u.id.empty() && !u.username.empty()) {
            for (const auto& old : web_admin_.users) {
                if (old.id == u.id) {
                    u.pending_action = old.pending_action;
                    u.account_action = old.account_action;
                    break;
                }
            }
            next.users.push_back(std::move(u));
        }
    }
    web_admin_ = std::move(next);
}

void SettingsModal::reload_web_admin_state() {
    if (web_admin_test_override_) {
        return;
    }
    char* raw = taiji_web_admin_state(handle_);
    if (raw == nullptr) {
        return;
    }
    const std::string json = raw;
    std::free(raw);
    last_web_admin_json_ = json;
    last_web_admin_poll_ = std::chrono::steady_clock::now();
    parse_web_admin_state_json(json);
}

void SettingsModal::apply_live_web_admin_json_for_test(const std::string& json) {
    if (json.empty() || json == last_web_admin_json_) {
        return;
    }
    last_web_admin_json_ = json;
    parse_web_admin_state_json(json);
    if (category_ == Category::WebUsers) {
        rebuild_rows();
        if (!rows_.empty()) {
            selected_row_ = std::clamp(selected_row_, 0, static_cast<int>(rows_.size()) - 1);
        }
        sync_content_scroll();
        mark_dirty();
    }
}

void SettingsModal::poll_live_updates() {
    if (!open_ || category_ != Category::WebUsers || web_admin_test_override_ || handle_ == 0) {
        return;
    }
    const auto now = std::chrono::steady_clock::now();
    if (last_web_admin_poll_.time_since_epoch().count() != 0 &&
        std::chrono::duration_cast<std::chrono::milliseconds>(now - last_web_admin_poll_).count() < 1000) {
        return;
    }
    last_web_admin_poll_ = now;
    char* raw = taiji_web_admin_state(handle_);
    if (raw == nullptr) {
        return;
    }
    const std::string json = raw;
    std::free(raw);
    if (json.empty() || json == last_web_admin_json_) {
        return;
    }
    last_web_admin_json_ = json;
    parse_web_admin_state_json(json);
    rebuild_rows();
    if (!rows_.empty()) {
        selected_row_ = std::clamp(selected_row_, 0, static_cast<int>(rows_.size()) - 1);
    }
    sync_content_scroll();
    mark_dirty();
}

void SettingsModal::toggle_web_lan_server() {
    if (web_admin_test_override_) {
        web_admin_.running = !web_admin_.running;
        web_admin_.status_message = web_admin_.running ? "LAN web server started." : "LAN web server stopped.";
        rebuild_rows();
        return;
    }
    if (web_admin_.running && !web_admin_.managed_by_tui) {
        web_admin_.status_message = "LAN server is running externally (stop it in its terminal).";
        mark_dirty();
        return;
    }
    const int want_start = web_admin_.running ? 0 : 1;
    char* raw = taiji_web_lan_set_running(handle_, want_start);
    if (raw == nullptr) {
        web_admin_.status_message = "Failed to toggle LAN server.";
        mark_dirty();
        return;
    }
    const std::string resp = raw;
    std::free(raw);
    const std::string state_json = web_json_object_field(resp, "state");
    if (!state_json.empty()) {
        parse_web_admin_state_json(state_json);
    }
    const std::string err = web_json_string(resp, "error");
    if (!err.empty()) {
        web_admin_.status_message = "Error: " + err;
    } else {
        web_admin_.status_message =
            web_admin_.running ? ("LAN web server active at " + web_admin_.login_url) : "LAN web server stopped.";
    }
    rebuild_rows();
    mark_dirty();
}

void SettingsModal::run_web_admin_action(const std::string& payload_json, const std::string& ok_message) {
    last_web_admin_action_ = payload_json;
    if (web_admin_test_override_) {
        web_admin_.status_message = ok_message;
        rebuild_rows();
        mark_dirty();
        return;
    }
    std::vector<char> buf(payload_json.begin(), payload_json.end());
    buf.push_back('\0');
    char* raw = taiji_web_admin_action(handle_, buf.data());
    if (raw == nullptr) {
        web_admin_.status_message = "Action failed.";
        mark_dirty();
        return;
    }
    const std::string resp = raw;
    std::free(raw);
    const std::string state_json = web_json_object_field(resp, "state");
    if (!state_json.empty()) {
        parse_web_admin_state_json(state_json);
    }
    const std::string err = web_json_string(resp, "error");
    if (!err.empty()) {
        web_admin_.status_message = "Error: " + err;
    } else {
        web_admin_.status_message = ok_message;
    }
    rebuild_rows();
    if (selected_row_ >= static_cast<int>(rows_.size())) {
        selected_row_ = first_interactive_row();
    }
    sync_content_scroll();
    mark_dirty();
}

void SettingsModal::cycle_web_user_action(int row, int direction) {
    if (row < 0 || row >= static_cast<int>(rows_.size())) {
        return;
    }
    const Row& r = rows_[static_cast<std::size_t>(row)];
    if (r.web_user_index < 0 || r.web_user_index >= static_cast<int>(web_admin_.users.size())) {
        return;
    }
    auto& u = web_admin_.users[static_cast<std::size_t>(r.web_user_index)];
    const int dir = direction >= 0 ? 1 : -1;
    if (r.enum_key == "web_pending_user") {
        u.pending_action = (u.pending_action == "reject") ? "approve_user" : "reject";
    } else if (r.enum_key == "web_account_user") {
        static const char* kOpts[] = {"keep", "toggle_role", "delete"};
        int idx = 0;
        for (int i = 0; i < 3; ++i) {
            if (u.account_action == kOpts[i]) {
                idx = i;
                break;
            }
        }
        u.account_action = kOpts[(idx + dir + 3) % 3];
    }
    mark_dirty();
}

void SettingsModal::execute_web_user_action(int row) {
    if (row < 0 || row >= static_cast<int>(rows_.size())) {
        return;
    }
    const Row& r = rows_[static_cast<std::size_t>(row)];
    if (r.web_user_index < 0 || r.web_user_index >= static_cast<int>(web_admin_.users.size())) {
        return;
    }
    const auto u = web_admin_.users[static_cast<std::size_t>(r.web_user_index)];
    std::string payload = "{";
    if (r.enum_key == "web_pending_user") {
        if (u.pending_action == "reject") {
            payload += "\"action\":\"reject\",\"user_id\":";
            json_escape_append(payload, u.id);
            payload += "}";
            run_web_admin_action(payload, "Rejected request \"" + u.username + "\".");
        } else {
            const std::string role = u.pending_action == "approve_admin" ? "admin" : "user";
            payload += "\"action\":\"approve\",\"user_id\":";
            json_escape_append(payload, u.id);
            payload += ",\"role\":";
            json_escape_append(payload, role);
            payload += "}";
            run_web_admin_action(payload, "Approved \"" + u.username + "\" as " + role + ".");
        }
        return;
    }
    if (r.enum_key == "web_account_user") {
        if (u.account_action == "keep") {
            cycle_web_user_action(row, 1);
            return;
        }
        if (u.account_action == "delete") {
            payload += "\"action\":\"delete\",\"user_id\":";
            json_escape_append(payload, u.id);
            payload += "}";
            run_web_admin_action(payload, "Deleted account \"" + u.username + "\".");
            return;
        }
        if (u.account_action == "toggle_role") {
            const std::string next_role = u.role == "admin" ? "user" : "admin";
            payload += "\"action\":\"set_role\",\"user_id\":";
            json_escape_append(payload, u.id);
            payload += ",\"role\":";
            json_escape_append(payload, next_role);
            payload += "}";
            run_web_admin_action(payload, "Changed \"" + u.username + "\" to " + next_role + ".");
        }
    }
}

void SettingsModal::paint_qr_overlay(tuinator::Canvas& canvas) const {
    if (!qr_overlay_open_) {
        return;
    }
    const bool is_admin = web_admin_.qr_mode == "admin_pair";
    const std::string& qr_text = is_admin ? web_admin_.qr_admin : web_admin_.qr_login;
    const std::string& url = is_admin ? web_admin_.admin_pair_url : web_admin_.login_url;
    const std::vector<std::string> qr_lines = split_qr_lines(qr_text);

    int qr_w = 0;
    for (const auto& line : qr_lines) {
        qr_w = std::max(qr_w, tuinator::text_display_width(line));
    }
    const std::string title = is_admin ? " LAN QR · ADMIN (Direct Access!) " : " LAN QR · Normal (Login) ";
    const std::string hint = "Esc: close  ·  ←/→ or Tab: Normal / Admin";

    const int min_inner_w = std::max({qr_w + 4, tuinator::text_display_width(url) + 4,
                                      tuinator::text_display_width(title) + 4,
                                      tuinator::text_display_width(hint) + 4, 44});
    const int ow = std::min(std::max(24, bounds_.width - 2), min_inner_w + 2);
    const int qr_rows = std::max(1, static_cast<int>(qr_lines.size()));
    const int oh = std::min(std::max(12, bounds_.height - 2), qr_rows + 8);
    const int ox = bounds_.x + std::max(0, (bounds_.width - ow) / 2);
    const int oy = bounds_.y + std::max(0, (bounds_.height - oh) / 2);

    const tuinator::Theme& theme = ui_app_theme();
    tuinator::Style bg = ui_overlay_panel_style();
    tuinator::Style border = theme.muted;
    border.foreground_rgb = is_admin ? ui_accent() : ui_border_chrome();
    border.bold = true;

    canvas.fill_rect({ox, oy, ow, oh}, ' ', bg);
    canvas.draw_box({ox, oy, ow, oh}, border, theme.glyphs);

    tuinator::Style title_style = is_admin ? theme.accent : theme.heading;
    title_style.bold = true;
    title_style.background_rgb = bg.background_rgb;
    canvas.draw_text({ox + 2, oy}, title, title_style);

    // High-contrast QR block (black modules on white quiet zone for reliable camera scanning).
    tuinator::Style qr_style;
    qr_style.foreground_rgb = tuinator::Rgb{0, 0, 0};
    qr_style.background_rgb = tuinator::Rgb{255, 255, 255};

    const int max_qr_rows = std::max(1, oh - 6);
    const int qr_box_w = std::min(ow - 4, qr_w + 2);
    const int qr_start_x = ox + std::max(2, (ow - qr_box_w) / 2);
    const int qr_start_y = oy + 2;

    if (qr_lines.empty()) {
        tuinator::Style msg = theme.muted;
        msg.background_rgb = bg.background_rgb;
        canvas.draw_text({ox + 3, qr_start_y + 1}, "Start LAN web server first to generate QR code.", msg);
    } else {
        const int draw_rows = std::min(static_cast<int>(qr_lines.size()), max_qr_rows);
        canvas.fill_rect({qr_start_x, qr_start_y, qr_box_w, draw_rows}, ' ', qr_style);
        for (int i = 0; i < draw_rows; ++i) {
            const std::string& line = qr_lines[static_cast<std::size_t>(i)];
            const int line_w = tuinator::text_display_width(line);
            const int lx = qr_start_x + std::max(0, (qr_box_w - line_w) / 2);
            canvas.draw_text({lx, qr_start_y + i}, line, qr_style);
        }
    }

    const int url_y = oy + oh - 3;
    tuinator::Style url_style = theme.label;
    url_style.bold = true;
    url_style.background_rgb = bg.background_rgb;
    if (!url.empty()) {
        std::string clipped_url = url;
        if (tuinator::text_display_width(clipped_url) > ow - 4) {
            const std::size_t b = tuinator::text_byte_length_for_width(clipped_url, ow - 5);
            clipped_url = clipped_url.substr(0, b) + "…";
        }
        const int ux = ox + std::max(2, (ow - tuinator::text_display_width(clipped_url)) / 2);
        canvas.draw_text({ux, url_y}, clipped_url, url_style);
    }

    tuinator::Style hint_style = theme.muted;
    hint_style.dim = true;
    hint_style.background_rgb = bg.background_rgb;
    const int hx = ox + std::max(2, (ow - tuinator::text_display_width(hint)) / 2);
    canvas.draw_text({hx, oy + oh - 2}, hint, hint_style);
}

bool SettingsModal::handle_qr_overlay_event(const tuinator::Event& event) {
    if (!qr_overlay_open_) {
        return false;
    }
    if (const auto* key = std::get_if<tuinator::KeyPress>(&event)) {
        if (key->key == tuinator::Key::Escape || key->key == tuinator::Key::Enter || key->character == ' ' ||
            key->character == 'q') {
            qr_overlay_open_ = false;
            mark_dirty();
            return true;
        }
        if (key->key == tuinator::Key::Left || key->key == tuinator::Key::Right || key->key == tuinator::Key::Tab ||
            key->character == 'h' || key->character == 'l') {
            web_admin_.qr_mode = (web_admin_.qr_mode == "admin_pair") ? "login" : "admin_pair";
            mark_dirty();
            return true;
        }
        return true;
    }
    if (const auto* mouse = std::get_if<tuinator::MouseEvent>(&event)) {
        if (mouse->action == tuinator::MouseAction::Click || mouse->action == tuinator::MouseAction::Release) {
            qr_overlay_open_ = false;
            mark_dirty();
        }
        return true;
    }
    return true;
}

namespace {

std::string create_user_tr(const std::string& translated, const char* fallback) {
    return translated.empty() ? std::string(fallback) : translated;
}

std::string trim_ascii_ws(const std::string& raw) {
    std::size_t start = 0;
    while (start < raw.size() && (raw[start] == ' ' || raw[start] == '\t' || raw[start] == '\r' || raw[start] == '\n')) {
        ++start;
    }
    std::size_t end = raw.size();
    while (end > start && (raw[end - 1] == ' ' || raw[end - 1] == '\t' || raw[end - 1] == '\r' || raw[end - 1] == '\n')) {
        --end;
    }
    return raw.substr(start, end - start);
}

std::size_t utf8_codepoint_count(const std::string& text) {
    std::size_t count = 0;
    for (unsigned char c : text) {
        if ((c & 0xC0) != 0x80) {
            ++count;
        }
    }
    return count;
}

void pop_utf8_codepoint(std::string& text) {
    while (!text.empty() && (static_cast<unsigned char>(text.back()) & 0xC0) == 0x80) {
        text.pop_back();
    }
    if (!text.empty()) {
        text.pop_back();
    }
}

struct CreateUserDialogBox {
    int x = 0;
    int y = 0;
    int w = 0;
    int h = 0;
    int label_w = 21;
    int field_x = 0;
    int field_w = 0;
    int username_y = 0;
    int password_y = 0;
    int confirm_y = 0;
    int role_y = 0;
    int error_y = 0;
    int buttons_y = 0;
    int hint_y = 0;
};

CreateUserDialogBox create_user_dialog_box(const tuinator::Rect& bounds) {
    CreateUserDialogBox box;
    box.w = std::min(std::max(44, bounds.width - 4), 64);
    box.h = std::min(std::max(13, bounds.height - 2), 15);
    box.x = bounds.x + std::max(0, (bounds.width - box.w) / 2);
    box.y = bounds.y + std::max(0, (bounds.height - box.h) / 2);
    box.label_w = std::min(22, std::max(14, box.w / 3));
    box.field_x = box.x + 2 + box.label_w;
    box.field_w = std::max(12, box.x + box.w - 2 - box.field_x);
    box.username_y = box.y + 2;
    box.password_y = box.y + 4;
    box.confirm_y = box.y + 6;
    box.role_y = box.y + 8;
    box.error_y = box.y + 10;
    box.buttons_y = box.y + 11;
    box.hint_y = box.y + box.h - 2;
    return box;
}

std::string clip_dialog_text(const std::string& text, int max_cols) {
    if (max_cols <= 0 || text.empty()) {
        return {};
    }
    if (tuinator::text_display_width(text) <= max_cols) {
        return text;
    }
    if (max_cols == 1) {
        return "…";
    }
    const std::size_t bytes = tuinator::text_byte_length_for_width(text, max_cols - 1);
    return bytes > 0 ? text.substr(0, bytes) + "…" : "…";
}

std::string format_dialog_input_value(const std::string& raw, bool masked, bool focused, int inner_w) {
    std::string shown = masked ? std::string(utf8_codepoint_count(raw), '*') : raw;
    if (focused) {
        shown.push_back('|');
    }
    if (inner_w <= 0) {
        return {};
    }
    if (tuinator::text_display_width(shown) <= inner_w) {
        return shown;
    }
    // Keep the tail visible so the user sees what they are typing.
    while (!shown.empty() && tuinator::text_display_width(shown) > inner_w) {
        std::size_t cut = 1;
        while (cut < shown.size() && (static_cast<unsigned char>(shown[cut]) & 0xC0) == 0x80) {
            ++cut;
        }
        shown.erase(0, cut);
    }
    return shown;
}

} // namespace

void SettingsModal::open_create_user_overlay() {
    create_user_open_ = true;
    create_user_field_ = 0;
    create_user_username_.clear();
    create_user_password_.clear();
    create_user_password_confirm_.clear();
    create_user_role_ = "user";
    create_user_error_.clear();
    mark_dirty();
}

void SettingsModal::close_create_user_overlay() {
    create_user_open_ = false;
    create_user_field_ = 0;
    create_user_username_.clear();
    create_user_password_.clear();
    create_user_password_confirm_.clear();
    create_user_role_ = "user";
    create_user_error_.clear();
    mark_dirty();
}

void SettingsModal::submit_create_user_overlay() {
    const std::string uname = trim_ascii_ws(create_user_username_);
    if (uname.size() < 2) {
        create_user_field_ = 0;
        create_user_error_ =
            create_user_tr(ui_tr("settings", "create_user_dialog.err_username_short"),
                           "Username must be at least 2 characters.");
        mark_dirty();
        return;
    }
    if (create_user_password_.size() < 4) {
        create_user_field_ = 1;
        create_user_error_ =
            create_user_tr(ui_tr("settings", "create_user_dialog.err_password_short"),
                           "Password must be at least 4 characters.");
        mark_dirty();
        return;
    }
    if (create_user_password_ != create_user_password_confirm_) {
        create_user_field_ = 2;
        create_user_error_ =
            create_user_tr(ui_tr("settings", "create_user_dialog.err_password_mismatch"),
                           "Passwords do not match.");
        mark_dirty();
        return;
    }

    const std::string password = create_user_password_;
    const std::string role = (create_user_role_ == "admin") ? "admin" : "user";
    std::string payload = "{\"action\":\"create\",\"username\":";
    json_escape_append(payload, uname);
    payload += ",\"password\":";
    json_escape_append(payload, password);
    payload += ",\"role\":";
    json_escape_append(payload, role);
    payload += "}";

    close_create_user_overlay();
    run_web_admin_action(payload, "Created account \"" + uname + "\" (" + role + ").");
}

void SettingsModal::paint_create_user_overlay(tuinator::Canvas& canvas) const {
    if (!create_user_open_) {
        return;
    }
    const CreateUserDialogBox box = create_user_dialog_box(bounds_);
    const tuinator::Theme& theme = ui_app_theme();
    tuinator::Style bg = ui_overlay_panel_style();
    tuinator::Style border = theme.muted;
    border.foreground_rgb = ui_accent();
    border.bold = true;

    canvas.fill_rect({box.x, box.y, box.w, box.h}, ' ', bg);
    canvas.draw_box({box.x, box.y, box.w, box.h}, border, theme.glyphs);

    const std::string title =
        " " + create_user_tr(ui_tr("settings", "create_user_dialog.title"), "Create account") + " ";
    tuinator::Style title_style = theme.heading;
    title_style.bold = true;
    title_style.background_rgb = bg.background_rgb;
    canvas.draw_text({box.x + 2, box.y}, clip_dialog_text(title, box.w - 4), title_style);

    if (manage_user_confirm_delete_) {
        const std::string prompt =
            create_user_tr(ui_tr("settings", "manage_user_dialog.confirm_delete_prompt"),
                           "Delete this account? This cannot be undone.");
        const std::string acct = manage_user_orig_username_;
        tuinator::Style warn_style = theme.heading;
        warn_style.bold = true;
        warn_style.foreground_rgb = tuinator::Rgb{235, 96, 102};
        warn_style.background_rgb = bg.background_rgb;
        canvas.draw_text({box.x + 2, box.y + 3}, clip_dialog_text(acct, box.w - 4), warn_style);

        tuinator::Style msg_style = theme.label;
        msg_style.foreground_rgb = ui_text();
        msg_style.background_rgb = bg.background_rgb;
        canvas.draw_text({box.x + 2, box.y + 5}, clip_dialog_text(prompt, box.w - 4), msg_style);

        const std::string delete_txt =
            " " + create_user_tr(ui_tr("settings", "manage_user_dialog.delete"), "Delete") + " ";
        const std::string cancel_txt =
            " " + create_user_tr(ui_tr("settings", "create_user_dialog.cancel"), "Cancel") + " ";
        tuinator::Style delete_style = theme.label;
        delete_style.bold = true;
        delete_style.background_rgb = tuinator::Rgb{208, 62, 68};
        delete_style.foreground_rgb = tuinator::Rgb{255, 255, 255};
        tuinator::Style cancel_style = theme.label;
        cancel_style.background_rgb = ui_list_active_bg();
        cancel_style.foreground_rgb = ui_text();

        const int by = box.y + 8;
        int bx = box.x + 2;
        canvas.draw_text({bx, by}, delete_txt, delete_style);
        bx += tuinator::text_display_width(delete_txt) + 2;
        canvas.draw_text({bx, by}, cancel_txt, cancel_style);

        const std::string hint =
            create_user_tr(ui_tr("settings", "manage_user_dialog.confirm_delete_hint"),
                           "Enter: delete · Esc: cancel");
        tuinator::Style hint_style = theme.muted;
        hint_style.dim = true;
        hint_style.background_rgb = bg.background_rgb;
        canvas.draw_text({box.x + 2, box.hint_y}, clip_dialog_text(hint, box.w - 4), hint_style);
        return;
    }

    auto draw_field = [&](int idx, int y, const std::string& label, const std::string& raw, bool masked) {
        const bool focused = (create_user_field_ == idx);
        tuinator::Style lbl_style = theme.label;
        lbl_style.foreground_rgb = focused ? ui_text() : ui_secondary_text();
        lbl_style.background_rgb = bg.background_rgb;
        if (focused) {
            lbl_style.bold = true;
        }
        const std::string prefix = focused ? "▸ " : "  ";
        canvas.draw_text({box.x + 2, y}, clip_dialog_text(prefix + label, box.label_w - 1), lbl_style);

        tuinator::Style input_style = theme.label;
        input_style.foreground_rgb = ui_text();
        input_style.background_rgb = focused ? ui_list_active_bg() : tuinator::Rgb{30, 34, 42};
        const int inner_w = std::max(4, box.field_w - 2);
        const std::string val = format_dialog_input_value(raw, masked, focused, inner_w);
        std::string padded = val;
        const int pad_cols = std::max(0, inner_w - tuinator::text_display_width(val));
        padded.append(static_cast<std::size_t>(pad_cols), ' ');
        canvas.draw_text({box.field_x, y}, " " + padded + " ", input_style);
    };

    draw_field(0, box.username_y,
               create_user_tr(ui_tr("settings", "create_user_dialog.username"), "Username"),
               create_user_username_, false);
    draw_field(1, box.password_y,
               create_user_tr(ui_tr("settings", "create_user_dialog.password"), "Password"),
               create_user_password_, true);
    draw_field(2, box.confirm_y,
               create_user_tr(ui_tr("settings", "create_user_dialog.password_confirm"), "Confirm password"),
               create_user_password_confirm_, true);

    // Role selector row (field 3)
    {
        const bool focused = (create_user_field_ == 3);
        tuinator::Style lbl_style = theme.label;
        lbl_style.foreground_rgb = focused ? ui_text() : ui_secondary_text();
        lbl_style.background_rgb = bg.background_rgb;
        if (focused) {
            lbl_style.bold = true;
        }
        const std::string role_lbl =
            (focused ? "▸ " : "  ") + create_user_tr(ui_tr("settings", "create_user_dialog.role"), "Role");
        canvas.draw_text({box.x + 2, box.role_y}, clip_dialog_text(role_lbl, box.label_w - 1), lbl_style);

        const std::string role_val =
            (create_user_role_ == "admin")
                ? create_user_tr(ui_tr("settings", "create_user_dialog.role_admin"), "Admin")
                : create_user_tr(ui_tr("settings", "create_user_dialog.role_user"), "Chats only");
        tuinator::Style val_style = focused ? theme.accent : theme.label;
        val_style.background_rgb = focused ? ui_list_active_bg() : bg.background_rgb;
        if (focused) {
            val_style.bold = true;
        }
        canvas.draw_text({box.field_x, box.role_y}, clip_dialog_text("◂ " + role_val + " ▸", box.field_w), val_style);
    }

    if (!create_user_error_.empty() && box.error_y < box.hint_y) {
        tuinator::Style err_style = theme.accent;
        err_style.bold = true;
        err_style.background_rgb = bg.background_rgb;
        canvas.draw_text({box.x + 2, box.error_y}, clip_dialog_text("! " + create_user_error_, box.w - 4), err_style);
    }

    if (box.buttons_y < box.hint_y) {
        const std::string submit_txt =
            " " + create_user_tr(ui_tr("settings", "create_user_dialog.submit"), "Create") + " ";
        const std::string cancel_txt =
            " " + create_user_tr(ui_tr("settings", "create_user_dialog.cancel"), "Cancel") + " ";
        tuinator::Style submit_style = theme.accent;
        submit_style.bold = true;
        submit_style.background_rgb = ui_accent();
        submit_style.foreground_rgb = tuinator::Rgb{15, 18, 24};
        tuinator::Style cancel_style = theme.label;
        cancel_style.background_rgb = ui_list_active_bg();
        cancel_style.foreground_rgb = ui_text();
        canvas.draw_text({box.field_x, box.buttons_y}, submit_txt, submit_style);
        canvas.draw_text({box.field_x + tuinator::text_display_width(submit_txt) + 2, box.buttons_y}, cancel_txt,
                         cancel_style);
    }

    const std::string hint =
        create_user_tr(ui_tr("settings", "create_user_dialog.hint"),
                       "Tab/↑↓: field · ←/→: role · Enter: next/create · Esc: cancel");
    tuinator::Style hint_style = theme.muted;
    hint_style.dim = true;
    hint_style.background_rgb = bg.background_rgb;
    canvas.draw_text({box.x + 2, box.hint_y}, clip_dialog_text(hint, box.w - 4), hint_style);
}

bool SettingsModal::handle_create_user_overlay_event(const tuinator::Event& event) {
    if (!create_user_open_) {
        return false;
    }
    if (const auto* key = std::get_if<tuinator::KeyPress>(&event)) {
        if (key->key == tuinator::Key::Escape) {
            close_create_user_overlay();
            return true;
        }
        if (key->key == tuinator::Key::Tab) {
            create_user_field_ = (create_user_field_ + (key->shift ? 3 : 1)) % 4;
            mark_dirty();
            return true;
        }
        if (key->key == tuinator::Key::Up) {
            create_user_field_ = (create_user_field_ + 3) % 4;
            mark_dirty();
            return true;
        }
        if (key->key == tuinator::Key::Down) {
            create_user_field_ = (create_user_field_ + 1) % 4;
            mark_dirty();
            return true;
        }
        if (create_user_field_ == 3) {
            if (key->key == tuinator::Key::Left || key->key == tuinator::Key::Right || key->character == ' ') {
                create_user_role_ = (create_user_role_ == "admin") ? "user" : "admin";
                mark_dirty();
                return true;
            }
            if (key->key == tuinator::Key::Enter) {
                submit_create_user_overlay();
                return true;
            }
            return true;
        }

        std::string* active = nullptr;
        std::size_t max_len = 128;
        if (create_user_field_ == 0) {
            active = &create_user_username_;
            max_len = 64;
        } else if (create_user_field_ == 1) {
            active = &create_user_password_;
        } else if (create_user_field_ == 2) {
            active = &create_user_password_confirm_;
        }

        if (key->key == tuinator::Key::Enter) {
            if (create_user_field_ == 0) {
                if (trim_ascii_ws(create_user_username_).size() < 2) {
                    create_user_error_ =
                        create_user_tr(ui_tr("settings", "create_user_dialog.err_username_short"),
                                       "Username must be at least 2 characters.");
                } else {
                    create_user_error_.clear();
                    create_user_field_ = 1;
                }
                mark_dirty();
                return true;
            }
            if (create_user_field_ == 1) {
                if (create_user_password_.size() < 4) {
                    create_user_error_ =
                        create_user_tr(ui_tr("settings", "create_user_dialog.err_password_short"),
                                       "Password must be at least 4 characters.");
                } else {
                    create_user_error_.clear();
                    create_user_field_ = 2;
                }
                mark_dirty();
                return true;
            }
            submit_create_user_overlay();
            return true;
        }

        if (key->key == tuinator::Key::Backspace && active != nullptr && !active->empty()) {
            pop_utf8_codepoint(*active);
            create_user_error_.clear();
            mark_dirty();
            return true;
        }

        if (active != nullptr && tuinator::allows_text_insert_modifiers(*key)) {
            std::string insert;
            if (!key->text.empty() && tuinator::keypress_text_is_printable(key->text)) {
                insert = key->text;
            } else if (key->character >= 32 && key->character < 127) {
                insert.push_back(key->character);
            }
            if (!insert.empty() && active->size() + insert.size() <= max_len) {
                active->append(insert);
                create_user_error_.clear();
                mark_dirty();
            }
        }
        return true;
    }

    if (const auto* mouse = std::get_if<tuinator::MouseEvent>(&event)) {
        if (mouse->action != tuinator::MouseAction::Release || mouse->button != tuinator::MouseButton::Left) {
            return true;
        }
        const CreateUserDialogBox box = create_user_dialog_box(bounds_);
        const int mx = mouse->position.x;
        const int my = mouse->position.y;
        const bool inside = mx >= box.x && mx < box.x + box.w && my >= box.y && my < box.y + box.h;
        if (!inside) {
            close_create_user_overlay();
            return true;
        }
        if (my == box.username_y) {
            create_user_field_ = 0;
        } else if (my == box.password_y) {
            create_user_field_ = 1;
        } else if (my == box.confirm_y) {
            create_user_field_ = 2;
        } else if (my == box.role_y) {
            create_user_field_ = 3;
            if (mx >= box.field_x) {
                create_user_role_ = (create_user_role_ == "admin") ? "user" : "admin";
            }
        } else if (my == box.buttons_y) {
            const std::string submit_txt =
                " " + create_user_tr(ui_tr("settings", "create_user_dialog.submit"), "Create") + " ";
            const std::string cancel_txt =
                " " + create_user_tr(ui_tr("settings", "create_user_dialog.cancel"), "Cancel") + " ";
            const int submit_w = tuinator::text_display_width(submit_txt);
            const int cancel_x = box.field_x + submit_w + 2;
            const int cancel_w = tuinator::text_display_width(cancel_txt);
            if (mx >= box.field_x && mx < box.field_x + submit_w) {
                submit_create_user_overlay();
                return true;
            }
            if (mx >= cancel_x && mx < cancel_x + cancel_w) {
                close_create_user_overlay();
                return true;
            }
        }
        mark_dirty();
        return true;
    }
    return true;
}

namespace {

std::string ascii_lower_copy(const std::string& s) {
    std::string out = s;
    for (char& ch : out) {
        if (ch >= 'A' && ch <= 'Z') {
            ch = static_cast<char>(ch - 'A' + 'a');
        }
    }
    return out;
}

bool username_taken_by_other(const std::vector<SettingsModal::WebUserEntry>& users, const std::string& self_id,
                             const std::string& candidate) {
    const std::string lower = ascii_lower_copy(candidate);
    for (const auto& u : users) {
        if (u.id != self_id && ascii_lower_copy(u.username) == lower) {
            return true;
        }
    }
    return false;
}

} // namespace

void SettingsModal::open_manage_user_overlay(int web_user_index) {
    if (web_user_index < 0 || web_user_index >= static_cast<int>(web_admin_.users.size())) {
        return;
    }
    const auto& u = web_admin_.users[static_cast<std::size_t>(web_user_index)];
    manage_user_open_ = true;
    manage_user_confirm_delete_ = false;
    manage_user_field_ = 0;
    manage_user_id_ = u.id;
    manage_user_orig_username_ = u.username;
    manage_user_username_ = u.username;
    manage_user_password_.clear();
    manage_user_password_confirm_.clear();
    manage_user_role_ = (u.role == "admin") ? "admin" : "user";
    manage_user_error_.clear();
    mark_dirty();
}

void SettingsModal::close_manage_user_overlay() {
    manage_user_open_ = false;
    manage_user_confirm_delete_ = false;
    manage_user_field_ = 0;
    manage_user_id_.clear();
    manage_user_orig_username_.clear();
    manage_user_username_.clear();
    manage_user_password_.clear();
    manage_user_password_confirm_.clear();
    manage_user_role_ = "user";
    manage_user_error_.clear();
    mark_dirty();
}

void SettingsModal::submit_manage_user_overlay() {
    const std::string uname = trim_ascii_ws(manage_user_username_);
    if (uname.size() < 2) {
        manage_user_field_ = 0;
        manage_user_error_ =
            create_user_tr(ui_tr("settings", "create_user_dialog.err_username_short"),
                           "Username must be at least 2 characters.");
        mark_dirty();
        return;
    }
    if (username_taken_by_other(web_admin_.users, manage_user_id_, uname)) {
        manage_user_field_ = 0;
        manage_user_error_ =
            create_user_tr(ui_tr("settings", "create_user_dialog.err_username_exists"),
                           "Username already exists.");
        mark_dirty();
        return;
    }
    const bool changing_pw = !manage_user_password_.empty() || !manage_user_password_confirm_.empty();
    if (changing_pw) {
        if (manage_user_password_.size() < 4) {
            manage_user_field_ = 1;
            manage_user_error_ =
                create_user_tr(ui_tr("settings", "create_user_dialog.err_password_short"),
                               "Password must be at least 4 characters.");
            mark_dirty();
            return;
        }
        if (manage_user_password_ != manage_user_password_confirm_) {
            manage_user_field_ = 2;
            manage_user_error_ =
                create_user_tr(ui_tr("settings", "create_user_dialog.err_password_mismatch"),
                               "Passwords do not match.");
            mark_dirty();
            return;
        }
    }

    const std::string id = manage_user_id_;
    const std::string pw = manage_user_password_;
    const std::string role = (manage_user_role_ == "admin") ? "admin" : "user";
    std::string payload = "{\"action\":\"update_user\",\"user_id\":";
    json_escape_append(payload, id);
    payload += ",\"username\":";
    json_escape_append(payload, uname);
    if (!pw.empty()) {
        payload += ",\"password\":";
        json_escape_append(payload, pw);
    }
    payload += ",\"role\":";
    json_escape_append(payload, role);
    payload += "}";

    close_manage_user_overlay();
    run_web_admin_action(payload, "Updated account \"" + uname + "\" (" + role + ").");
}

void SettingsModal::delete_from_manage_user_overlay() {
    const std::string id = manage_user_id_;
    const std::string uname = manage_user_orig_username_;
    std::string payload = "{\"action\":\"delete\",\"user_id\":";
    json_escape_append(payload, id);
    payload += "}";
    close_manage_user_overlay();
    run_web_admin_action(payload, "Deleted account \"" + uname + "\".");
}

void SettingsModal::paint_manage_user_overlay(tuinator::Canvas& canvas) const {
    if (!manage_user_open_) {
        return;
    }
    const CreateUserDialogBox box = create_user_dialog_box(bounds_);
    const tuinator::Theme& theme = ui_app_theme();
    tuinator::Style bg = ui_overlay_panel_style();
    tuinator::Style border = theme.muted;
    border.foreground_rgb = ui_accent();
    border.bold = true;

    canvas.fill_rect({box.x, box.y, box.w, box.h}, ' ', bg);
    canvas.draw_box({box.x, box.y, box.w, box.h}, border, theme.glyphs);

    const std::string title =
        " " + create_user_tr(ui_tr("settings", "manage_user_dialog.title"), "Manage account") +
        " · " + manage_user_orig_username_ + " ";
    tuinator::Style title_style = theme.heading;
    title_style.bold = true;
    title_style.background_rgb = bg.background_rgb;
    canvas.draw_text({box.x + 2, box.y}, clip_dialog_text(title, box.w - 4), title_style);

    if (manage_user_confirm_delete_) {
        const std::string prompt =
            create_user_tr(ui_tr("settings", "manage_user_dialog.confirm_delete_prompt"),
                           "Delete this account? This cannot be undone.");
        const std::string acct = manage_user_orig_username_;
        tuinator::Style warn_style = theme.heading;
        warn_style.bold = true;
        warn_style.foreground_rgb = tuinator::Rgb{235, 96, 102};
        warn_style.background_rgb = bg.background_rgb;
        canvas.draw_text({box.x + 2, box.y + 3}, clip_dialog_text(acct, box.w - 4), warn_style);

        tuinator::Style msg_style = theme.label;
        msg_style.foreground_rgb = ui_text();
        msg_style.background_rgb = bg.background_rgb;
        canvas.draw_text({box.x + 2, box.y + 5}, clip_dialog_text(prompt, box.w - 4), msg_style);

        const std::string delete_txt =
            " " + create_user_tr(ui_tr("settings", "manage_user_dialog.delete"), "Delete") + " ";
        const std::string cancel_txt =
            " " + create_user_tr(ui_tr("settings", "create_user_dialog.cancel"), "Cancel") + " ";
        tuinator::Style delete_style = theme.label;
        delete_style.bold = true;
        delete_style.background_rgb = tuinator::Rgb{208, 62, 68};
        delete_style.foreground_rgb = tuinator::Rgb{255, 255, 255};
        tuinator::Style cancel_style = theme.label;
        cancel_style.background_rgb = ui_list_active_bg();
        cancel_style.foreground_rgb = ui_text();

        const int by = box.y + 8;
        int bx = box.x + 2;
        canvas.draw_text({bx, by}, delete_txt, delete_style);
        bx += tuinator::text_display_width(delete_txt) + 2;
        canvas.draw_text({bx, by}, cancel_txt, cancel_style);

        const std::string hint =
            create_user_tr(ui_tr("settings", "manage_user_dialog.confirm_delete_hint"),
                           "Enter: delete · Esc: cancel");
        tuinator::Style hint_style = theme.muted;
        hint_style.dim = true;
        hint_style.background_rgb = bg.background_rgb;
        canvas.draw_text({box.x + 2, box.hint_y}, clip_dialog_text(hint, box.w - 4), hint_style);
        return;
    }

    auto draw_field = [&](int idx, int y, const std::string& label, const std::string& raw, bool masked) {
        const bool focused = (manage_user_field_ == idx);
        tuinator::Style lbl_style = theme.label;
        lbl_style.foreground_rgb = focused ? ui_text() : ui_secondary_text();
        lbl_style.background_rgb = bg.background_rgb;
        if (focused) {
            lbl_style.bold = true;
        }
        const std::string prefix = focused ? "▸ " : "  ";
        canvas.draw_text({box.x + 2, y}, clip_dialog_text(prefix + label, box.label_w - 1), lbl_style);

        tuinator::Style input_style = theme.label;
        input_style.foreground_rgb = ui_text();
        input_style.background_rgb = focused ? ui_list_active_bg() : tuinator::Rgb{30, 34, 42};
        const int inner_w = std::max(4, box.field_w - 2);
        const std::string val = format_dialog_input_value(raw, masked, focused, inner_w);
        std::string padded = val;
        const int pad_cols = std::max(0, inner_w - tuinator::text_display_width(val));
        padded.append(static_cast<std::size_t>(pad_cols), ' ');
        canvas.draw_text({box.field_x, y}, " " + padded + " ", input_style);
    };

    draw_field(0, box.username_y,
               create_user_tr(ui_tr("settings", "create_user_dialog.username"), "Username"),
               manage_user_username_, false);
    draw_field(1, box.password_y,
               create_user_tr(ui_tr("settings", "manage_user_dialog.password_optional"), "New password (opt.)"),
               manage_user_password_, true);
    draw_field(2, box.confirm_y,
               create_user_tr(ui_tr("settings", "create_user_dialog.password_confirm"), "Confirm password"),
               manage_user_password_confirm_, true);

    {
        const bool focused = (manage_user_field_ == 3);
        tuinator::Style lbl_style = theme.label;
        lbl_style.foreground_rgb = focused ? ui_text() : ui_secondary_text();
        lbl_style.background_rgb = bg.background_rgb;
        if (focused) {
            lbl_style.bold = true;
        }
        const std::string role_lbl =
            (focused ? "▸ " : "  ") + create_user_tr(ui_tr("settings", "create_user_dialog.role"), "Role");
        canvas.draw_text({box.x + 2, box.role_y}, clip_dialog_text(role_lbl, box.label_w - 1), lbl_style);

        const std::string role_val =
            (manage_user_role_ == "admin")
                ? create_user_tr(ui_tr("settings", "create_user_dialog.role_admin"), "Admin")
                : create_user_tr(ui_tr("settings", "create_user_dialog.role_user"), "Chats only");
        tuinator::Style val_style = focused ? theme.accent : theme.label;
        val_style.background_rgb = focused ? ui_list_active_bg() : bg.background_rgb;
        if (focused) {
            val_style.bold = true;
        }
        canvas.draw_text({box.field_x, box.role_y}, clip_dialog_text("◂ " + role_val + " ▸", box.field_w), val_style);
    }

    if (!manage_user_error_.empty() && box.error_y < box.hint_y) {
        tuinator::Style err_style = theme.accent;
        err_style.bold = true;
        err_style.background_rgb = bg.background_rgb;
        canvas.draw_text({box.x + 2, box.error_y}, clip_dialog_text("! " + manage_user_error_, box.w - 4), err_style);
    }

    if (box.buttons_y < box.hint_y) {
        const std::string save_txt =
            " " + create_user_tr(ui_tr("settings", "manage_user_dialog.save"), "Save") + " ";
        const std::string delete_txt =
            " " + create_user_tr(ui_tr("settings", "manage_user_dialog.delete"), "Delete") + " ";
        const std::string cancel_txt =
            " " + create_user_tr(ui_tr("settings", "create_user_dialog.cancel"), "Cancel") + " ";

        tuinator::Style save_style = theme.accent;
        save_style.bold = true;
        save_style.background_rgb = ui_accent();
        save_style.foreground_rgb = tuinator::Rgb{15, 18, 24};

        tuinator::Style delete_style = theme.label;
        delete_style.bold = true;
        delete_style.background_rgb = tuinator::Rgb{140, 46, 52};
        delete_style.foreground_rgb = tuinator::Rgb{255, 255, 255};

        tuinator::Style cancel_style = theme.label;
        cancel_style.background_rgb = ui_list_active_bg();
        cancel_style.foreground_rgb = ui_text();

        int bx = box.field_x;
        canvas.draw_text({bx, box.buttons_y}, save_txt, save_style);
        bx += tuinator::text_display_width(save_txt) + 2;
        canvas.draw_text({bx, box.buttons_y}, delete_txt, delete_style);
        bx += tuinator::text_display_width(delete_txt) + 2;
        canvas.draw_text({bx, box.buttons_y}, cancel_txt, cancel_style);
    }

    const std::string hint =
        create_user_tr(ui_tr("settings", "manage_user_dialog.hint"),
                       "Tab/↑↓: field · ←/→: role · Enter: save · Esc: cancel");
    tuinator::Style hint_style = theme.muted;
    hint_style.dim = true;
    hint_style.background_rgb = bg.background_rgb;
    canvas.draw_text({box.x + 2, box.hint_y}, clip_dialog_text(hint, box.w - 4), hint_style);
}

bool SettingsModal::handle_manage_user_overlay_event(const tuinator::Event& event) {
    if (!manage_user_open_) {
        return false;
    }
    if (manage_user_confirm_delete_) {
        if (const auto* key = std::get_if<tuinator::KeyPress>(&event)) {
            if (key->key == tuinator::Key::Escape) {
                manage_user_confirm_delete_ = false;
                mark_dirty();
                return true;
            }
            if (key->key == tuinator::Key::Enter) {
                delete_from_manage_user_overlay();
                return true;
            }
            return true;
        }
        if (const auto* mouse = std::get_if<tuinator::MouseEvent>(&event)) {
            if (mouse->action != tuinator::MouseAction::Release || mouse->button != tuinator::MouseButton::Left) {
                return true;
            }
            const CreateUserDialogBox box = create_user_dialog_box(bounds_);
            const int mx = mouse->position.x;
            const int my = mouse->position.y;
            const bool inside = mx >= box.x && mx < box.x + box.w && my >= box.y && my < box.y + box.h;
            if (!inside) {
                close_manage_user_overlay();
                return true;
            }
            const int by = box.y + 8;
            if (my == by) {
                const std::string delete_txt =
                    " " + create_user_tr(ui_tr("settings", "manage_user_dialog.delete"), "Delete") + " ";
                const std::string cancel_txt =
                    " " + create_user_tr(ui_tr("settings", "create_user_dialog.cancel"), "Cancel") + " ";
                const int del_x = box.x + 2;
                const int del_w = tuinator::text_display_width(delete_txt);
                const int cancel_x = del_x + del_w + 2;
                const int cancel_w = tuinator::text_display_width(cancel_txt);
                if (mx >= del_x && mx < del_x + del_w) {
                    delete_from_manage_user_overlay();
                    return true;
                }
                if (mx >= cancel_x && mx < cancel_x + cancel_w) {
                    manage_user_confirm_delete_ = false;
                    mark_dirty();
                    return true;
                }
            }
            return true;
        }
        return true;
    }
    if (const auto* key = std::get_if<tuinator::KeyPress>(&event)) {
        if (key->key == tuinator::Key::Escape) {
            close_manage_user_overlay();
            return true;
        }
        if (key->key == tuinator::Key::Tab) {
            manage_user_field_ = (manage_user_field_ + (key->shift ? 3 : 1)) % 4;
            mark_dirty();
            return true;
        }
        if (key->key == tuinator::Key::Up) {
            manage_user_field_ = (manage_user_field_ + 3) % 4;
            mark_dirty();
            return true;
        }
        if (key->key == tuinator::Key::Down) {
            manage_user_field_ = (manage_user_field_ + 1) % 4;
            mark_dirty();
            return true;
        }
        if (manage_user_field_ == 3) {
            if (key->key == tuinator::Key::Left || key->key == tuinator::Key::Right || key->character == ' ') {
                manage_user_role_ = (manage_user_role_ == "admin") ? "user" : "admin";
                mark_dirty();
                return true;
            }
            if (key->key == tuinator::Key::Enter) {
                submit_manage_user_overlay();
                return true;
            }
            return true;
        }

        if (key->key == tuinator::Key::Enter) {
            submit_manage_user_overlay();
            return true;
        }

        std::string* active = nullptr;
        std::size_t max_len = 128;
        if (manage_user_field_ == 0) {
            active = &manage_user_username_;
            max_len = 64;
        } else if (manage_user_field_ == 1) {
            active = &manage_user_password_;
        } else if (manage_user_field_ == 2) {
            active = &manage_user_password_confirm_;
        }

        if (key->key == tuinator::Key::Backspace && active != nullptr && !active->empty()) {
            pop_utf8_codepoint(*active);
            manage_user_error_.clear();
            mark_dirty();
            return true;
        }

        if (active != nullptr && tuinator::allows_text_insert_modifiers(*key)) {
            std::string insert;
            if (!key->text.empty() && tuinator::keypress_text_is_printable(key->text)) {
                insert = key->text;
            } else if (key->character >= 32 && key->character < 127) {
                insert.push_back(key->character);
            }
            if (!insert.empty() && active->size() + insert.size() <= max_len) {
                active->append(insert);
                manage_user_error_.clear();
                mark_dirty();
            }
        }
        return true;
    }

    if (const auto* mouse = std::get_if<tuinator::MouseEvent>(&event)) {
        if (mouse->action != tuinator::MouseAction::Release || mouse->button != tuinator::MouseButton::Left) {
            return true;
        }
        const CreateUserDialogBox box = create_user_dialog_box(bounds_);
        const int mx = mouse->position.x;
        const int my = mouse->position.y;
        const bool inside = mx >= box.x && mx < box.x + box.w && my >= box.y && my < box.y + box.h;
        if (!inside) {
            close_manage_user_overlay();
            return true;
        }
        if (my == box.username_y) {
            manage_user_field_ = 0;
        } else if (my == box.password_y) {
            manage_user_field_ = 1;
        } else if (my == box.confirm_y) {
            manage_user_field_ = 2;
        } else if (my == box.role_y) {
            manage_user_field_ = 3;
            if (mx >= box.field_x) {
                manage_user_role_ = (manage_user_role_ == "admin") ? "user" : "admin";
            }
        } else if (my == box.buttons_y) {
            const std::string save_txt =
                " " + create_user_tr(ui_tr("settings", "manage_user_dialog.save"), "Save") + " ";
            const std::string delete_txt =
                " " + create_user_tr(ui_tr("settings", "manage_user_dialog.delete"), "Delete") + " ";
            const std::string cancel_txt =
                " " + create_user_tr(ui_tr("settings", "create_user_dialog.cancel"), "Cancel") + " ";
            const int save_w = tuinator::text_display_width(save_txt);
            const int del_x = box.field_x + save_w + 2;
            const int del_w = tuinator::text_display_width(delete_txt);
            const int cancel_x = del_x + del_w + 2;
            const int cancel_w = tuinator::text_display_width(cancel_txt);
            if (mx >= box.field_x && mx < box.field_x + save_w) {
                submit_manage_user_overlay();
                return true;
            }
            if (mx >= del_x && mx < del_x + del_w) {
                manage_user_confirm_delete_ = true;
                mark_dirty();
                return true;
            }
            if (mx >= cancel_x && mx < cancel_x + cancel_w) {
                close_manage_user_overlay();
                return true;
            }
        }
        mark_dirty();
        return true;
    }
    return true;
}
