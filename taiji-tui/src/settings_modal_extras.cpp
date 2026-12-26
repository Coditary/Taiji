#include "settings_modal.hpp"
#include "settings_visual_tokens.hpp"
#include "model_display.hpp"
#include "skim_fuzzy.hpp"
#include "ui_error.hpp"
#include "ui_locale.hpp"
#include "ui_theme.hpp"

#include <tuinator/render/text.hpp>

#include <libtaiji.h>

#include <algorithm>
#include <cstdlib>
#include <filesystem>
#include <fstream>
#include <sstream>

SettingsModal::FuzzyOverlayLayout SettingsModal::fuzzy_overlay_layout(const PanelRect& panel) const {
    FuzzyOverlayLayout layout;
    const int filter_rows = (fuzzy_show_filter_ || !fuzzy_query_.empty()) ? 2 : 0;
    const int item_rows = std::max(1, std::min(10, static_cast<int>(fuzzy_filtered_.size())));
    const int desired_h = std::max(7, item_rows + 4 + filter_rows);
    layout.h = std::min(desired_h, panel.h - 4);
    if (is_look_studio_three_col()) {
        // Anchor over the bottom settings area so the Preview ABOVE stays 100% unobstructed.
        const int area_top = 1 + look_preview_height(panel) + 1;
        const int area_h = std::max(5, footer_sep_y(panel) - area_top);
        layout.w = std::min(panel.w - 4, 62);
        layout.x = (panel.w - layout.w) / 2;
        layout.h = std::min(desired_h, area_h);
        layout.y = area_top + std::max(0, (area_h - layout.h) / 2);
    } else {
        layout.w = std::min(panel.w - 4, 72);
        layout.x = (panel.w - layout.w) / 2;
        layout.y = (panel.h - layout.h) / 2;
    }
    layout.list_y = layout.y + 1 + filter_rows;
    layout.max_rows = std::max(1, layout.h - 3 - filter_rows);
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
    if (fuzzy_picker_mode_ == FuzzyPickerMode::SourceAdd) {
        rebuild_source_add_entries();
        fuzzy_filtered_.clear();
        fuzzy_filtered_.reserve(fuzzy_entries_.size());
        for (int i = 0; i < static_cast<int>(fuzzy_entries_.size()); ++i) {
            fuzzy_filtered_.push_back(i);
        }
        if (fuzzy_cursor_ >= static_cast<int>(fuzzy_filtered_.size())) {
            fuzzy_cursor_ = std::max(0, static_cast<int>(fuzzy_filtered_.size()) - 1);
        }
        sync_fuzzy_list_scroll(10);
        return;
    }
    if (fuzzy_picker_mode_ == FuzzyPickerMode::RepoAdd) {
        rebuild_repo_add_entries();
        fuzzy_filtered_.clear();
        const std::string q = fuzzy_query_;
        const bool is_path = !q.empty() && (q[0] == '/' || q[0] == '~' || q[0] == '.');
        if (is_path) {
            fuzzy_filtered_.reserve(fuzzy_entries_.size());
            for (int i = 0; i < static_cast<int>(fuzzy_entries_.size()); ++i) {
                fuzzy_filtered_.push_back(i);
            }
        } else {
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
        }
        if (fuzzy_cursor_ >= static_cast<int>(fuzzy_filtered_.size())) {
            fuzzy_cursor_ = std::max(0, static_cast<int>(fuzzy_filtered_.size()) - 1);
        }
        sync_fuzzy_list_scroll(10);
        return;
    }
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
           applied.ui_corners != next.ui_corners || applied.context_bar_style != next.context_bar_style ||
           applied.tool_call_density != next.tool_call_density ||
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

std::string SettingsModal::tts_driver_display() const {
    for (std::size_t i = 0; i < draft_.tts_driver_options.size(); ++i) {
        if (draft_.tts_driver_options[i] == draft_.tts_driver) {
            if (i < draft_.tts_driver_labels.size() && !draft_.tts_driver_labels[i].empty()) {
                return draft_.tts_driver_labels[i];
            }
            break;
        }
    }
    if (draft_.tts_driver.empty()) {
        return "(wuji default)";
    }
    return draft_.tts_driver;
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
        set_surface(surface_ == Surface::Personal ? Surface::Chat : Surface::Personal);
        note_dirty();
        return;
    }
    const Surface next = static_cast<Surface>((static_cast<int>(surface_) + 1) % 4);
    set_surface(next);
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
    if (fuzzy_picker_mode_ == FuzzyPickerMode::EnumOption) {
        if (fuzzy_target_enum_key_ == "web_qr_mode") {
            web_admin_.qr_mode = pick.model;
            web_admin_.status_message.clear();
            mark_dirty();
            return;
        }
        if (fuzzy_target_enum_key_ == "tool_expand_sections") {
            if (pick.model == "parameters_only") {
                draft_.tool_expand_show_parameters = true;
                draft_.tool_expand_show_result = false;
            } else if (pick.model == "response_only") {
                draft_.tool_expand_show_parameters = false;
                draft_.tool_expand_show_result = true;
            } else if (pick.model == "none") {
                draft_.tool_expand_show_parameters = false;
                draft_.tool_expand_show_result = false;
            } else {
                draft_.tool_expand_show_parameters = true;
                draft_.tool_expand_show_result = true;
            }
            note_dirty();
            return;
        }
        if (fuzzy_target_enum_key_ == "auto_compact_context_pct") {
            draft_.auto_compact_context_pct = (pick.model == "off") ? 0 : std::atoi(pick.model.c_str());
            note_dirty();
            return;
        }
        if (fuzzy_target_enum_key_ == "activity_spacing_lines") {
            draft_.activity_spacing_lines = std::clamp(std::atoi(pick.model.c_str()), 0, 4);
            note_dirty();
            if (on_preview_) {
                on_preview_(draft_);
            }
            return;
        }
        if (fuzzy_target_enum_key_ == "message_spacing_lines") {
            draft_.message_spacing_lines = std::clamp(std::atoi(pick.model.c_str()), 0, 4);
            note_dirty();
            if (on_preview_) {
                on_preview_(draft_);
            }
            return;
        }
        if (fuzzy_target_enum_key_ == "preset_combo") {
            if (pick.model.rfind("template:", 0) == 0) {
                const std::string id = pick.model.substr(9);
                if (handle_ != 0) {
                    std::vector<char> buf(id.begin(), id.end());
                    buf.push_back('\0');
                    taiji_template_apply(handle_, buf.data());
                    reload_from_backend();
                    note_dirty();
                    return;
                }
                draft_.template_id = id;
                draft_.preset.clear();
            } else if (pick.model.rfind("preset:", 0) == 0) {
                draft_.preset = pick.model.substr(7);
                draft_.template_id.clear();
                if (!draft_.preset.empty()) {
                    draft_.presentation = draft_.preset;
                }
            } else if (pick.model.rfind("presentation:", 0) == 0) {
                draft_.presentation = pick.model.substr(13);
                draft_.preset.clear();
                draft_.template_id.clear();
            }
            note_dirty();
            return;
        }
        if (fuzzy_target_enum_key_ == "chain_of_thought") {
            draft_.chain_of_thought = pick.model;
            rebuild_rows();
        } else if (fuzzy_target_enum_key_ == "stream_pacing") {
            draft_.stream_pacing = pick.model;
        } else if (fuzzy_target_enum_key_ == "turn_metrics_preset") {
            draft_.turn_metrics_preset = pick.model;
        } else if (fuzzy_target_enum_key_ == "ui_locale") {
            draft_.ui_locale = pick.model;
            draft_.tool_labels_locale = pick.model;
            ui_set_locale(draft_.ui_locale);
            refresh_translated_content();
        } else if (fuzzy_target_enum_key_ == "ui_corners") {
            draft_.ui_corners = pick.model;
        } else if (fuzzy_target_enum_key_ == "context_bar_style") {
            draft_.context_bar_style = pick.model;
        } else if (fuzzy_target_enum_key_ == "tool_call_density") {
            draft_.tool_call_density = pick.model;
        } else if (fuzzy_target_enum_key_ == "file_diff_layout") {
            draft_.file_diff_layout = pick.model;
        } else if (fuzzy_target_enum_key_ == "tool_expand_args_format") {
            draft_.tool_expand_args_format = pick.model;
        } else if (fuzzy_target_enum_key_ == "tool_expand_result_format") {
            draft_.tool_expand_result_format = pick.model;
        } else if (fuzzy_target_enum_key_ == "presentation") {
            draft_.presentation = pick.model;
        } else if (fuzzy_target_enum_key_ == "user_message_style") {
            draft_.user_message_style = (pick.model == "chat") ? "messenger" : pick.model;
        } else if (fuzzy_target_enum_key_ == "assistant_message_style") {
            draft_.assistant_message_style = (pick.model == "chat") ? "messenger" : pick.model;
        } else if (fuzzy_target_enum_key_ == "user_message_align") {
            draft_.user_message_align = pick.model;
        } else if (fuzzy_target_enum_key_ == "assistant_message_align") {
            draft_.assistant_message_align = pick.model;
        } else if (fuzzy_target_enum_key_ == "chat_width") {
            draft_.chat_width = pick.model;
        } else if (fuzzy_target_enum_key_ == "keybinding_style") {
            draft_.keybinding_style = pick.model;
        } else if (fuzzy_target_enum_key_ == "message_time_clock") {
            draft_.message_time_clock = pick.model;
        } else if (fuzzy_target_enum_key_ == "stt_backend") {
            draft_.stt_backend = pick.model;
            rebuild_rows();
        } else if (fuzzy_target_enum_key_ == "stt_driver") {
            draft_.stt_driver = pick.model;
        } else if (fuzzy_target_enum_key_ == "stt_model") {
            draft_.stt_model = pick.model;
        } else if (fuzzy_target_enum_key_ == "stt_language") {
            draft_.stt_language = pick.model;
        } else if (fuzzy_target_enum_key_ == "tts_backend") {
            draft_.tts_backend = pick.model;
            rebuild_rows();
        } else if (fuzzy_target_enum_key_ == "tts_driver") {
            draft_.tts_driver = pick.model;
        } else if (fuzzy_target_enum_key_ == "tts_model") {
            draft_.tts_model = pick.model;
        } else if (fuzzy_target_enum_key_ == "tts_voice") {
            draft_.tts_voice = pick.model;
        } else if (fuzzy_target_enum_key_ == "tts_language") {
            draft_.tts_language = pick.model;
        } else if (fuzzy_target_enum_key_ == "stt_quality") {
            draft_.stt_quality = pick.model;
        }
        note_dirty();
        if (on_preview_) {
            on_preview_(draft_);
        }
        return;
    }
    if (fuzzy_picker_mode_ == FuzzyPickerMode::SourceAdd) {
        if (pick.provider_id == "__dir__") {
            fuzzy_query_ = taiji::sources_ui::abbreviate_home_path(pick.model);
            if (!fuzzy_query_.empty() && fuzzy_query_.back() != '/') {
                fuzzy_query_.push_back('/');
            }
            rebuild_fuzzy_filter();
            fuzzy_cursor_ = 0;
            fuzzy_list_scroll_ = 0;
            return;
        }
        if (pick.model.empty()) {
            return;
        }
        if (handle_ != 0) {
            char* err = nullptr;
            const char* scope = (surface_ == Surface::Personal) ? "global" : "project";
            char* res = taiji_source_add_scope(handle_, const_cast<char*>(scope),
                                               const_cast<char*>(pick.model.c_str()),
                                               const_cast<char*>(""), &err);
            if (res != nullptr) {
                std::free(res);
            }
            if (err != nullptr) {
                inline_error_ = err;
                std::free(err);
            } else {
                inline_error_.clear();
            }
            reload_sources_from_backend();
            if (on_sources_changed_) {
                on_sources_changed_();
            }
        }
        fuzzy_open_ = false;
        rebuild_rows();
        mark_dirty();
        return;
    }
    if (fuzzy_picker_mode_ == FuzzyPickerMode::RepoAdd) {
        std::string path;
        std::string preferred_name;
        if (pick.provider_id == "__browse__") {
            if (!repo_dir_picker_) {
                return;
            }
            const std::optional<std::string> picked = repo_dir_picker_();
            if (!picked.has_value() || picked->empty()) {
                return;
            }
            path = *picked;
        } else {
            path = pick.model;
            if (pick.provider_id == "__folder__") {
                const std::size_t sep = pick.line.find("  ·  ");
                preferred_name = (sep == std::string::npos) ? pick.line : pick.line.substr(0, sep);
            }
        }
        if (path.empty()) {
            return;
        }
        // Strip trailing slash (except root "/").
        while (path.size() > 1 && (path.back() == '/' || path.back() == '\\')) {
            path.pop_back();
        }
        std::string base = preferred_name;
        if (base.empty()) {
            base = path;
            const std::size_t slash = base.find_last_of("/\\");
            if (slash != std::string::npos && slash + 1 < base.size()) {
                base = base.substr(slash + 1);
            }
        }
        if (base.empty()) {
            base = "repo";
        }
        std::string alias = base;
        auto alias_taken = [&](const std::string& cand) {
            for (const auto& r : draft_.repos) {
                if (r.name == cand) {
                    return true;
                }
            }
            return false;
        };
        if (alias_taken(alias)) {
            for (int n = 2;; ++n) {
                const std::string cand = base + "-" + std::to_string(n);
                if (!alias_taken(cand)) {
                    alias = cand;
                    break;
                }
            }
        }
        Draft::RepoEntry entry;
        entry.name = std::move(alias);
        entry.path = std::move(path);
        entry.preset = "read_edit";
        entry.enabled = true;
        std::error_code ec;
        const std::filesystem::path fs_path(entry.path);
        entry.exists = std::filesystem::exists(fs_path, ec) && !ec && std::filesystem::is_directory(fs_path, ec) && !ec;
        if (entry.exists) {
            std::error_code git_ec;
            entry.is_git = std::filesystem::exists(fs_path / ".git", git_ec) && !git_ec;
        }
        draft_.repos.push_back(std::move(entry));
        rebuild_rows();
        note_dirty();
        return;
    }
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
            draft_.project_provider = pick.provider_id;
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
    if (fuzzy_model_project_) {
        draft_.project_model = pick.model;
        note_dirty();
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
        r.enum_key == "project_provider" ? project_effective_provider() : provider_display_id();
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
        draft_.project_provider = picked;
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

std::string SettingsModal::project_effective_provider() const {
    if (!draft_.project_provider.empty()) {
        return draft_.project_provider;
    }
    if (!draft_.project_default_provider.empty()) {
        return draft_.project_default_provider;
    }
    return provider_display_id();
}

bool SettingsModal::row_is_project_overridden(const Row& row) const {
    if (row.enum_key == "global_source_override" && row.source_index >= 0 &&
        row.source_index < static_cast<int>(sources_.global_sources.size())) {
        return sources_.global_sources[static_cast<std::size_t>(row.source_index)].overridden;
    }
    if (row.enum_key == "project_provider") {
        return !draft_.project_provider.empty();
    }
    if (row.enum_key == "project_model") {
        return !draft_.project_model.empty();
    }
    if (row.enum_key == "project_temperature") {
        return draft_.project_temperature.has_value();
    }
    if (row.enum_key == "project_max_tokens") {
        return draft_.project_max_tokens.has_value();
    }
    if (row.enum_key == "project_context_window") {
        return draft_.project_context_window.has_value();
    }
    if (row.enum_key == "project_max_steps") {
        return draft_.project_max_steps_override.has_value();
    }
    if (row.enum_key == "project_decisions_enabled") {
        return draft_.project_decisions_enabled.has_value();
    }
    if (row.enum_key == "project_memory_enabled") {
        return draft_.project_memory_enabled.has_value();
    }
    if (row.enum_key == "project_council_enabled") {
        return draft_.project_council_enabled.has_value();
    }
    if (row.enum_key == "project_council_actors") {
        return draft_.project_council_actors_set;
    }
    if (row.enum_key == "project_chain_of_thought") {
        return !draft_.project_chain_of_thought_override.empty();
    }
    if (row.enum_key == "project_mcp" && row.mcp_index >= 0 &&
        row.mcp_index < static_cast<int>(draft_.mcp_available.size())) {
        return draft_.project_mcp_policy.count(draft_.mcp_available[static_cast<std::size_t>(row.mcp_index)]) > 0;
    }
    if (row.enum_key == "project_skill" && row.skill_index >= 0 &&
        row.skill_index < static_cast<int>(draft_.skills_available.size())) {
        return draft_.project_skills_policy.count(
                   draft_.skills_available[static_cast<std::size_t>(row.skill_index)]) > 0;
    }
    if (row.enum_key == "project_builtin_tool") {
        return draft_.project_builtin_tool_policy.count(row.builtin_tool_name) > 0;
    }
    return false;
}

void SettingsModal::reset_project_row_override(int row) {
    if (row < 0 || row >= static_cast<int>(rows_.size())) {
        return;
    }
    const Row& r = rows_[static_cast<std::size_t>(row)];
    if (r.enum_key == "global_source_override" && r.source_index >= 0 &&
        r.source_index < static_cast<int>(sources_.global_sources.size())) {
        auto& gs = sources_.global_sources[static_cast<std::size_t>(r.source_index)];
        gs.overridden = false;
        gs.mode = gs.global_mode.empty() ? "idx" : gs.global_mode;
        if (handle_ != 0) {
            char* err = nullptr;
            char* res = taiji_source_set_mode_scope(handle_, const_cast<char*>("project"),
                                                    const_cast<char*>(gs.id.c_str()),
                                                    const_cast<char*>("inherit"), &err);
            if (res != nullptr) {
                std::free(res);
            }
            if (err != nullptr) {
                inline_error_ = err;
                std::free(err);
            }
            reload_sources_from_backend();
        }
        if (on_sources_changed_) {
            on_sources_changed_();
        }
        rebuild_rows();
        mark_dirty();
        return;
    }
    if (r.enum_key == "project_provider") {
        draft_.project_provider.clear();
    } else if (r.enum_key == "project_model") {
        draft_.project_model.clear();
    } else if (r.enum_key == "project_temperature") {
        draft_.project_temperature.reset();
    } else if (r.enum_key == "project_max_tokens") {
        draft_.project_max_tokens.reset();
    } else if (r.enum_key == "project_context_window") {
        draft_.project_context_window.reset();
    } else if (r.enum_key == "project_max_steps") {
        draft_.project_max_steps_override.reset();
    } else if (r.enum_key == "project_decisions_enabled") {
        draft_.project_decisions_enabled.reset();
    } else if (r.enum_key == "project_memory_enabled") {
        draft_.project_memory_enabled.reset();
    } else if (r.enum_key == "project_council_enabled") {
        draft_.project_council_enabled.reset();
    } else if (r.enum_key == "project_council_actors") {
        draft_.project_council_actors.clear();
        draft_.project_council_actors_set = false;
    } else if (r.enum_key == "project_chain_of_thought") {
        draft_.project_chain_of_thought_override.clear();
    } else if (r.enum_key == "project_mcp" && r.mcp_index >= 0 &&
               r.mcp_index < static_cast<int>(draft_.mcp_available.size())) {
        draft_.project_mcp_policy.erase(draft_.mcp_available[static_cast<std::size_t>(r.mcp_index)]);
    } else if (r.enum_key == "project_skill" && r.skill_index >= 0 &&
               r.skill_index < static_cast<int>(draft_.skills_available.size())) {
        draft_.project_skills_policy.erase(draft_.skills_available[static_cast<std::size_t>(r.skill_index)]);
    } else if (r.enum_key == "project_builtin_tool") {
        draft_.project_builtin_tool_policy.erase(r.builtin_tool_name);
    }
    rebuild_rows();
    note_dirty();
}

std::string SettingsModal::project_builtin_tool_effect(const std::string& tool) const {
    const auto it = draft_.project_builtin_tool_policy.find(tool);
    return it == draft_.project_builtin_tool_policy.end() ? std::string{} : it->second;
}

void SettingsModal::cycle_project_builtin_tool_effect(const std::string& tool, int direction) {
    static const char* kCycle[] = {"", "allow", "ask", "deny"};
    const std::string cur = project_builtin_tool_effect(tool);
    int idx = 0;
    for (int i = 0; i < 4; ++i) {
        if (cur == kCycle[i]) {
            idx = i;
            break;
        }
    }
    const int dir = direction < 0 ? -1 : 1;
    const int next = (idx + dir + 4) % 4;
    if (next == 0) {
        draft_.project_builtin_tool_policy.erase(tool);
    } else {
        draft_.project_builtin_tool_policy[tool] = kCycle[next];
    }
    rebuild_rows();
    note_dirty();
}

void SettingsModal::cycle_project_mcp_policy(const std::string& server, int direction) {
    const auto it = draft_.project_mcp_policy.find(server);
    const int cur = (it == draft_.project_mcp_policy.end()) ? 0 : (it->second ? 1 : 2);
    const int dir = direction < 0 ? -1 : 1;
    const int next = (cur + dir + 3) % 3;
    if (next == 0) {
        draft_.project_mcp_policy.erase(server);
    } else {
        draft_.project_mcp_policy[server] = (next == 1);
    }
    note_dirty();
}

void SettingsModal::cycle_project_skill_policy(const std::string& skill, int direction) {
    static const char* kCycle[] = {"", "auto", "pinned", "off"};
    const auto it = draft_.project_skills_policy.find(skill);
    const std::string cur = it == draft_.project_skills_policy.end() ? std::string{} : it->second;
    int idx = 0;
    for (int i = 0; i < 4; ++i) {
        if (cur == kCycle[i]) {
            idx = i;
            break;
        }
    }
    const int dir = direction < 0 ? -1 : 1;
    const int next = (idx + dir + 4) % 4;
    if (next == 0) {
        draft_.project_skills_policy.erase(skill);
    } else {
        draft_.project_skills_policy[skill] = kCycle[next];
    }
    note_dirty();
}

bool SettingsModal::open_project_instructions_editor() {
    const std::string path = draft_.project_instructions_path;
    if (path.empty()) {
        inline_error_ = "No instructions path available for this project.";
        mark_dirty();
        return false;
    }
    if (instructions_editor_launcher_) {
        const bool ok = instructions_editor_launcher_(path);
        if (!ok) {
            inline_error_ = "Failed to launch editor for instructions.md.";
        } else {
            inline_error_.clear();
        }
        mark_dirty();
        return ok;
    }
    std::error_code ec;
    std::filesystem::create_directories(std::filesystem::path(path).parent_path(), ec);
    if (!std::filesystem::exists(path, ec)) {
        std::ofstream out(path);
        out << "# Project instructions\n";
    }
    const char* editor_env = std::getenv("VISUAL");
    if (editor_env == nullptr || *editor_env == '\0') {
        editor_env = std::getenv("EDITOR");
    }
    const std::string editor = (editor_env != nullptr && *editor_env != '\0') ? std::string(editor_env) : "vi";
    std::string quoted;
    quoted.reserve(path.size() + 4);
    for (const char ch : path) {
        if (ch == '\'') {
            quoted += "'\\''";
        } else {
            quoted.push_back(ch);
        }
    }
    const std::string cmd = editor + " '" + quoted + "'";
    const int rc = std::system(cmd.c_str());
    if (rc != 0) {
        inline_error_ = "Editor exited with status " + std::to_string(rc) + ".";
        mark_dirty();
        return false;
    }
    inline_error_.clear();
    mark_dirty();
    return true;
}

namespace {

struct InstructionsOverlayBox {
    int x = 0;
    int y = 0;
    int w = 0;
    int h = 0;
    int editor_x = 0;
    int editor_y = 0;
    int gutter_w = 0;
    int text_x = 0;
    int text_w = 0;
    int view_h = 0;
    int sep_y = 0;
    int action_y = 0;
    int hint_y = 0;
    int btn_editor_x = 0;
    int btn_editor_w = 0;
    int btn_save_x = 0;
    int btn_save_w = 0;
    int btn_close_x = 0;
    int btn_close_w = 0;
};

struct InstructionsWrappedSlice {
    int line_idx = 0;
    std::size_t start_byte = 0;
    std::size_t end_byte = 0;
};

std::string instr_abbreviate_home(const std::string& path) {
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

std::string instr_middle_ellipsize(const std::string& text, int max_cols) {
    if (max_cols <= 0 || text.empty()) {
        return {};
    }
    if (tuinator::text_display_width(text) <= max_cols) {
        return text;
    }
    if (max_cols <= 3) {
        return "…";
    }
    const int head_cols = std::max(1, (max_cols - 1) / 2);
    const int tail_cols = std::max(1, max_cols - 1 - head_cols);
    const std::size_t head_bytes = tuinator::text_byte_length_for_width(text, head_cols);
    std::size_t start = text.size();
    int w = 0;
    while (start > head_bytes && w < tail_cols) {
        --start;
        while (start > head_bytes && (static_cast<unsigned char>(text[start]) & 0xC0) == 0x80) {
            --start;
        }
        ++w;
    }
    return text.substr(0, head_bytes) + "…" + text.substr(start);
}

std::string instr_clip_width(const std::string& text, int max_cols) {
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
    return text.substr(0, bytes) + "…";
}

std::size_t instr_prev_utf8(const std::string& s, std::size_t pos) {
    if (pos == 0) {
        return 0;
    }
    --pos;
    while (pos > 0 && (static_cast<unsigned char>(s[pos]) & 0xC0) == 0x80) {
        --pos;
    }
    return pos;
}

std::size_t instr_next_utf8(const std::string& s, std::size_t pos) {
    if (pos >= s.size()) {
        return s.size();
    }
    ++pos;
    while (pos < s.size() && (static_cast<unsigned char>(s[pos]) & 0xC0) == 0x80) {
        ++pos;
    }
    return pos;
}

InstructionsOverlayBox compute_instructions_box(const tuinator::Rect& bounds, std::size_t line_count) {
    InstructionsOverlayBox box;
    const int avail_w = std::max(24, bounds.width);
    const int avail_h = std::max(10, bounds.height);
    box.w = std::min(avail_w - 2, std::max(72, (avail_w * 86) / 100));
    box.w = std::max(24, std::min(box.w, avail_w));
    box.h = std::min(avail_h - 2, std::max(16, (avail_h * 84) / 100));
    box.h = std::max(10, std::min(box.h, avail_h));
    box.x = bounds.x + std::max(0, (avail_w - box.w) / 2);
    box.y = bounds.y + std::max(0, (avail_h - box.h) / 2);

    const int digits = std::max(2, static_cast<int>(std::to_string(std::max<std::size_t>(1, line_count)).size()));
    box.gutter_w = digits + 3; // " 12 │"
    box.editor_x = box.x + 1;
    box.editor_y = box.y + 1;
    box.text_x = box.editor_x + box.gutter_w + 1;
    // Reserve 1 col for right scrollbar inside border
    box.text_w = std::max(8, (box.x + box.w - 2) - box.text_x);
    box.sep_y = box.y + box.h - 4;
    box.action_y = box.y + box.h - 3;
    box.hint_y = box.y + box.h - 2;
    box.view_h = std::max(1, box.sep_y - box.editor_y);

    box.btn_close_w = settings_ui::pill_width("Close");
    box.btn_save_w = settings_ui::pill_width("Save");
    box.btn_editor_w = settings_ui::pill_width("Open in $EDITOR");
    box.btn_close_x = box.x + box.w - 2 - box.btn_close_w;
    box.btn_save_x = box.btn_close_x - 1 - box.btn_save_w;
    box.btn_editor_x = box.btn_save_x - 1 - box.btn_editor_w;
    return box;
}

std::vector<InstructionsWrappedSlice> wrap_instructions_lines(const std::vector<std::string>& lines, int text_w) {
    std::vector<InstructionsWrappedSlice> out;
    const int width = std::max(1, text_w);
    for (int li = 0; li < static_cast<int>(lines.size()); ++li) {
        const std::string& line = lines[static_cast<std::size_t>(li)];
        if (line.empty()) {
            out.push_back({li, 0, 0});
            continue;
        }
        std::size_t start = 0;
        while (start < line.size()) {
            const std::string rest = line.substr(start);
            if (tuinator::text_display_width(rest) <= width) {
                out.push_back({li, start, line.size()});
                break;
            }
            std::size_t chunk = tuinator::text_byte_length_for_width(rest, width);
            if (chunk == 0) {
                chunk = instr_next_utf8(rest, 0);
            }
            // Prefer breaking on whitespace when possible so words stay intact.
            std::size_t break_at = std::string::npos;
            for (std::size_t k = chunk; k > 0; --k) {
                if (rest[k - 1] == ' ' || rest[k - 1] == '\t') {
                    break_at = k;
                    break;
                }
            }
            if (break_at != std::string::npos && break_at > 0) {
                out.push_back({li, start, start + break_at});
                start += break_at;
            } else {
                out.push_back({li, start, start + chunk});
                start += chunk;
            }
        }
    }
    if (out.empty()) {
        out.push_back({0, 0, 0});
    }
    return out;
}

int instructions_cursor_visual_row(const std::vector<InstructionsWrappedSlice>& wrapped,
                                   const std::vector<std::string>& lines, int cursor_line, std::size_t cursor_col,
                                   int& out_visual_col) {
    out_visual_col = 0;
    for (int vi = 0; vi < static_cast<int>(wrapped.size()); ++vi) {
        const auto& sl = wrapped[static_cast<std::size_t>(vi)];
        if (sl.line_idx != cursor_line) {
            continue;
        }
        const bool is_last_slice_of_line =
            (vi + 1 >= static_cast<int>(wrapped.size())) ||
            (wrapped[static_cast<std::size_t>(vi + 1)].line_idx != cursor_line);
        if (cursor_col < sl.end_byte || is_last_slice_of_line) {
            const std::size_t clamped = std::clamp(cursor_col, sl.start_byte, sl.end_byte);
            const std::string& line = lines[static_cast<std::size_t>(cursor_line)];
            out_visual_col = tuinator::text_display_width(line.substr(sl.start_byte, clamped - sl.start_byte));
            return vi;
        }
    }
    return 0;
}

std::string instructions_join_lines(const std::vector<std::string>& lines) {
    std::string out;
    for (std::size_t i = 0; i < lines.size(); ++i) {
        if (i > 0) {
            out.push_back('\n');
        }
        out += lines[i];
    }
    return out;
}

std::vector<std::string> instructions_split_lines(const std::string& raw) {
    std::vector<std::string> lines;
    std::string cur;
    for (std::size_t i = 0; i < raw.size(); ++i) {
        if (raw[i] == '\r') {
            if (i + 1 < raw.size() && raw[i + 1] == '\n') {
                ++i;
            }
            lines.push_back(std::move(cur));
            cur.clear();
            continue;
        }
        if (raw[i] == '\n') {
            lines.push_back(std::move(cur));
            cur.clear();
            continue;
        }
        cur.push_back(raw[i]);
    }
    lines.push_back(std::move(cur));
    if (lines.empty()) {
        lines.push_back("");
    }
    return lines;
}

} // namespace

std::string SettingsModal::editor_active_path() const {
    return editor_overlay_path_.empty() ? draft_.project_instructions_path : editor_overlay_path_;
}

void SettingsModal::run_editor_reload_hook() {
    if (handle_ == 0 || editor_overlay_reload_kind_.empty()) {
        return;
    }
    char* err = nullptr;
    if (editor_overlay_reload_kind_ == "pack") {
        taiji_packs_reload(handle_, &err);
    } else if (editor_overlay_reload_kind_ == "source" && !editor_overlay_reload_id_.empty()) {
        const char* scope = (surface_ == Surface::Personal) ? "global" : "project";
        char* res = taiji_source_reindex_scope(handle_, const_cast<char*>(scope),
                                               const_cast<char*>(editor_overlay_reload_id_.c_str()), &err);
        if (res != nullptr) {
            std::free(res);
        }
    }
    if (err != nullptr) {
        instructions_status_ = err;
        instructions_status_error_ = true;
        std::free(err);
    }
    reload_sources_from_backend();
    rebuild_rows();
    if (on_sources_changed_) {
        on_sources_changed_();
    }
}

bool SettingsModal::load_instructions_from_disk() {
    instructions_lines_ = {""};
    instructions_file_exists_ = false;
    instructions_cursor_line_ = 0;
    instructions_cursor_col_ = 0;
    instructions_scroll_ = 0;
    const std::string path = editor_active_path();
    if (path.empty()) {
        instructions_status_ = "No file path configured.";
        instructions_status_error_ = true;
        return false;
    }
    std::error_code ec;
    if (!std::filesystem::exists(path, ec) || ec) {
        instructions_status_.clear();
        instructions_status_error_ = false;
        return true;
    }
    std::ifstream in(path, std::ios::binary);
    if (!in) {
        instructions_status_ = "Failed to read file.";
        instructions_status_error_ = true;
        return false;
    }
    std::ostringstream ss;
    ss << in.rdbuf();
    std::string content = ss.str();
    // Strip a single trailing newline so opening/saving doesn't accumulate blank lines.
    if (!content.empty() && content.back() == '\n') {
        content.pop_back();
        if (!content.empty() && content.back() == '\r') {
            content.pop_back();
        }
    }
    instructions_lines_ = instructions_split_lines(content);
    instructions_file_exists_ = true;
    instructions_status_.clear();
    instructions_status_error_ = false;
    return true;
}

bool SettingsModal::save_instructions_to_disk() {
    const std::string path = editor_active_path();
    if (path.empty()) {
        instructions_status_ = "No file path configured.";
        instructions_status_error_ = true;
        mark_dirty();
        return false;
    }
    std::error_code ec;
    const std::filesystem::path fs_path(path);
    if (fs_path.has_parent_path()) {
        std::filesystem::create_directories(fs_path.parent_path(), ec);
    }
    std::ofstream out(path, std::ios::binary | std::ios::trunc);
    if (!out) {
        instructions_status_ = "Failed to save file.";
        instructions_status_error_ = true;
        mark_dirty();
        return false;
    }
    const std::string content = instructions_join_lines(instructions_lines_);
    out << content;
    if (!content.empty()) {
        out << '\n';
    }
    out.flush();
    if (!out) {
        instructions_status_ = "Failed to write file.";
        instructions_status_error_ = true;
        mark_dirty();
        return false;
    }
    instructions_file_exists_ = true;
    instructions_dirty_ = false;
    instructions_confirm_discard_ = false;
    instructions_status_ = "Saved";
    instructions_status_error_ = false;
    run_editor_reload_hook();
    mark_dirty();
    return true;
}

void SettingsModal::launch_external_instructions_editor() {
    if (instructions_dirty_) {
        if (!save_instructions_to_disk()) {
            return;
        }
    }
    const std::string path = editor_active_path();
    bool ok = false;
    if (!editor_overlay_path_.empty() && external_editor_launcher_) {
        bool mtime_changed = false;
        ok = external_editor_launcher_(path, mtime_changed) || mtime_changed;
    } else if (!editor_overlay_path_.empty() && instructions_editor_launcher_) {
        ok = instructions_editor_launcher_(path);
    } else {
        ok = open_project_instructions_editor();
    }
    if (!ok) {
        instructions_status_ = inline_error_.empty() ? "Failed to open $EDITOR." : inline_error_;
        instructions_status_error_ = true;
        mark_dirty();
        return;
    }
    load_instructions_from_disk();
    run_editor_reload_hook();
    instructions_dirty_ = false;
    instructions_confirm_discard_ = false;
    instructions_status_ = "Reloaded from $EDITOR";
    instructions_status_error_ = false;
    mark_dirty();
}

void SettingsModal::open_instructions_overlay() {
    editor_overlay_path_.clear();
    editor_overlay_title_.clear();
    editor_overlay_reload_kind_.clear();
    editor_overlay_reload_id_.clear();
    instructions_overlay_open_ = true;
    instructions_dirty_ = false;
    instructions_confirm_discard_ = false;
    load_instructions_from_disk();
    mark_dirty();
}

void SettingsModal::open_in_tui_editor(const std::string& path, const std::string& title,
                                       const std::string& reload_kind, const std::string& reload_id) {
    editor_overlay_path_ = path;
    editor_overlay_title_ = title;
    editor_overlay_reload_kind_ = reload_kind;
    editor_overlay_reload_id_ = reload_id;
    instructions_overlay_open_ = true;
    instructions_dirty_ = false;
    instructions_confirm_discard_ = false;
    load_instructions_from_disk();
    mark_dirty();
}

void SettingsModal::close_instructions_overlay(bool force) {
    if (!force && instructions_dirty_ && !instructions_confirm_discard_) {
        instructions_confirm_discard_ = true;
        instructions_status_ = "Unsaved changes — Esc again to discard, Ctrl+S to save";
        instructions_status_error_ = true;
        mark_dirty();
        return;
    }
    instructions_overlay_open_ = false;
    instructions_dirty_ = false;
    instructions_confirm_discard_ = false;
    instructions_status_.clear();
    instructions_status_error_ = false;
    editor_overlay_path_.clear();
    editor_overlay_title_.clear();
    editor_overlay_reload_kind_.clear();
    editor_overlay_reload_id_.clear();
    mark_dirty();
}

void SettingsModal::paint_instructions_overlay(tuinator::Canvas& canvas) const {
    if (!instructions_overlay_open_) {
        return;
    }
    const InstructionsOverlayBox box = compute_instructions_box(bounds_, instructions_lines_.size());
    const settings_ui::Palette pal = settings_ui::palette(false);
    tuinator::Style bg;
    bg.background_rgb = pal.bg_panel;
    bg.foreground_rgb = pal.text_primary;
    tuinator::Style border;
    border.foreground_rgb = pal.border_default;
    border.background_rgb = pal.bg_panel;

    canvas.fill_rect({box.x, box.y, box.w, box.h}, ' ', bg);
    canvas.draw_box({box.x, box.y, box.w, box.h}, border, ui_app_theme().glyphs);

    // Top border: title + dirty marker on left, abbreviated path on right.
    const std::string base_title = editor_overlay_title_.empty() ? "Project Instructions" : editor_overlay_title_;
    const std::string title = instructions_dirty_ ? (" " + base_title + " * ") : (" " + base_title + " ");
    tuinator::Style title_style;
    title_style.foreground_rgb = instructions_dirty_ ? pal.accent_primary : pal.text_primary;
    title_style.background_rgb = pal.bg_panel;
    title_style.bold = true;
    canvas.draw_text({box.x + 2, box.y}, title, title_style);

    const std::string active_path = editor_active_path();
    if (!active_path.empty()) {
        const int max_path_w = std::max(8, box.w - tuinator::text_display_width(title) - 8);
        const std::string path_label =
            " " + instr_middle_ellipsize(instr_abbreviate_home(active_path), max_path_w) + " ";
        const int path_w = tuinator::text_display_width(path_label);
        tuinator::Style path_style;
        path_style.foreground_rgb = pal.text_muted;
        path_style.background_rgb = pal.bg_panel;
        canvas.draw_text({box.x + box.w - 2 - path_w, box.y}, path_label, path_style);
    }

    // Editor well background
    tuinator::Style well;
    well.background_rgb = pal.bg_well;
    well.foreground_rgb = pal.text_primary;
    canvas.fill_rect({box.editor_x, box.editor_y, box.w - 2, box.view_h}, ' ', well);

    const std::vector<InstructionsWrappedSlice> wrapped = wrap_instructions_lines(instructions_lines_, box.text_w);
    int cur_vcol = 0;
    const int cur_vrow = instructions_cursor_visual_row(wrapped, instructions_lines_, instructions_cursor_line_,
                                                        instructions_cursor_col_, cur_vcol);
    const int max_scroll = std::max(0, static_cast<int>(wrapped.size()) - box.view_h);
    const int scroll = std::clamp(instructions_scroll_, 0, max_scroll);

    const bool buffer_empty = (instructions_lines_.size() == 1 && instructions_lines_[0].empty());

    tuinator::Style gutter_style;
    gutter_style.foreground_rgb = pal.text_muted;
    gutter_style.background_rgb = pal.bg_well;
    tuinator::Style gutter_cur_style = gutter_style;
    gutter_cur_style.foreground_rgb = pal.accent_primary;

    tuinator::Style cursor_style;
    cursor_style.background_rgb = pal.accent_primary;
    cursor_style.foreground_rgb = pal.accent_on_fill;
    cursor_style.bold = true;

    const int digits = box.gutter_w - 3;
    for (int row = 0; row < box.view_h; ++row) {
        const int vidx = scroll + row;
        const int sy = box.editor_y + row;
        if (vidx >= static_cast<int>(wrapped.size())) {
            break;
        }
        const auto& sl = wrapped[static_cast<std::size_t>(vidx)];
        const bool is_first_slice =
            (vidx == 0) || (wrapped[static_cast<std::size_t>(vidx - 1)].line_idx != sl.line_idx);
        const bool is_cur_line = (sl.line_idx == instructions_cursor_line_);

        if (is_first_slice) {
            std::string num = std::to_string(sl.line_idx + 1);
            if (static_cast<int>(num.size()) < digits) {
                num.insert(0, static_cast<std::size_t>(digits - static_cast<int>(num.size())), ' ');
            }
            canvas.draw_text({box.editor_x + 1, sy}, num, is_cur_line ? gutter_cur_style : gutter_style);
        }
        canvas.draw_text({box.editor_x + box.gutter_w - 1, sy}, "│", gutter_style);

        const std::string& line = instructions_lines_[static_cast<std::size_t>(sl.line_idx)];
        const std::string slice_text = line.substr(sl.start_byte, sl.end_byte - sl.start_byte);

        if (buffer_empty && row == 0) {
            tuinator::Style ph;
            ph.foreground_rgb = pal.text_muted;
            ph.background_rgb = pal.bg_well;
            canvas.draw_text({box.text_x, sy},
                             instr_clip_width("Write project instructions here (Markdown)...", box.text_w), ph);
            canvas.draw_text({box.text_x, sy}, "W", cursor_style);
            continue;
        }

        tuinator::Style line_style = well;
        if (!slice_text.empty() && slice_text[0] == '#' && is_first_slice) {
            line_style.foreground_rgb = pal.accent_primary_tint;
            line_style.bold = true;
        }
        canvas.draw_text({box.text_x, sy}, slice_text, line_style);

        if (vidx == cur_vrow) {
            const int cx = box.text_x + std::min(cur_vcol, std::max(0, box.text_w - 1));
            std::string glyph = " ";
            if (instructions_cursor_col_ < sl.end_byte) {
                const std::size_t next = instr_next_utf8(line, instructions_cursor_col_);
                glyph = line.substr(instructions_cursor_col_, next - instructions_cursor_col_);
                if (glyph.empty()) {
                    glyph = " ";
                }
            }
            canvas.draw_text({cx, sy}, glyph, cursor_style);
        }
    }

    // Subtle right scrollbar when content exceeds viewport height.
    if (static_cast<int>(wrapped.size()) > box.view_h) {
        const int sb_x = box.x + box.w - 2;
        const int total = static_cast<int>(wrapped.size());
        const int thumb_h = std::max(1, (box.view_h * box.view_h) / total);
        const int thumb_y = box.editor_y + ((scroll * std::max(1, box.view_h - thumb_h)) / std::max(1, max_scroll));
        tuinator::Style track;
        track.foreground_rgb = pal.border_dim;
        track.background_rgb = pal.bg_well;
        tuinator::Style thumb;
        thumb.foreground_rgb = pal.text_muted;
        thumb.background_rgb = pal.bg_well;
        for (int row = 0; row < box.view_h; ++row) {
            const int sy = box.editor_y + row;
            const bool in_thumb = (sy >= thumb_y && sy < thumb_y + thumb_h);
            canvas.draw_text({sb_x, sy}, in_thumb ? "█" : "│", in_thumb ? thumb : track);
        }
    }

    // Divider
    for (int cx = box.x + 1; cx < box.x + box.w - 1; ++cx) {
        canvas.draw_text({cx, box.sep_y}, "─", border);
    }
    canvas.draw_text({box.x, box.sep_y}, "├", border);
    canvas.draw_text({box.x + box.w - 1, box.sep_y}, "┤", border);

    // Status (left) + pill buttons (right)
    std::string status = instructions_status_;
    if (status.empty()) {
        std::size_t chars = 0;
        for (const auto& l : instructions_lines_) {
            chars += l.size();
        }
        const std::string& cur_line = instructions_lines_[static_cast<std::size_t>(instructions_cursor_line_)];
        const int col_num =
            tuinator::text_display_width(cur_line.substr(0, std::min(instructions_cursor_col_, cur_line.size()))) + 1;
        status = "Ln " + std::to_string(instructions_cursor_line_ + 1) + ", Col " + std::to_string(col_num) + " · " +
                 std::to_string(instructions_lines_.size()) +
                 (instructions_lines_.size() == 1 ? " line" : " lines") + " · " + std::to_string(chars) + " chars";
    }
    const int status_budget = std::max(0, box.btn_editor_x - (box.x + 3));
    tuinator::Style status_style;
    status_style.foreground_rgb = instructions_status_error_ ? pal.semantic_danger_idle
                                  : (instructions_status_ == "Saved" || instructions_status_ == "Reloaded from $EDITOR")
                                      ? pal.semantic_on
                                      : pal.text_muted;
    status_style.background_rgb = pal.bg_panel;
    canvas.draw_text({box.x + 2, box.action_y}, instr_clip_width(status, status_budget), status_style);

    settings_ui::draw_pill(canvas, box.btn_editor_x, box.action_y, "Open in $EDITOR", pal.bg_chip,
                           pal.accent_primary_tint, pal.bg_panel, false);
    settings_ui::draw_pill(canvas, box.btn_save_x, box.action_y, "Save",
                           instructions_dirty_ ? pal.accent_primary : pal.bg_chip,
                           instructions_dirty_ ? pal.accent_on_fill : pal.text_label, pal.bg_panel,
                           instructions_dirty_);
    settings_ui::draw_pill(canvas, box.btn_close_x, box.action_y, "Close", pal.bg_chip, pal.text_label, pal.bg_panel,
                           false);

    // Hints row
    tuinator::Style hint_style;
    hint_style.foreground_rgb = pal.text_muted;
    hint_style.background_rgb = pal.bg_panel;
    canvas.draw_text({box.x + 2, box.hint_y},
                     instr_clip_width("Ctrl+S: save · Ctrl+E: open in $EDITOR · ↑↓←→: move · PgUp/PgDn: scroll · Esc: close",
                                      box.w - 4),
                     hint_style);
}

bool SettingsModal::handle_instructions_overlay_event(const tuinator::Event& event) {
    if (!instructions_overlay_open_) {
        return false;
    }
    if (instructions_lines_.empty()) {
        instructions_lines_.push_back("");
    }
    instructions_cursor_line_ =
        std::clamp(instructions_cursor_line_, 0, static_cast<int>(instructions_lines_.size()) - 1);
    instructions_cursor_col_ =
        std::min(instructions_cursor_col_, instructions_lines_[static_cast<std::size_t>(instructions_cursor_line_)].size());

    const InstructionsOverlayBox box = compute_instructions_box(bounds_, instructions_lines_.size());
    const auto ensure_cursor_visible = [&]() {
        const auto wrapped = wrap_instructions_lines(instructions_lines_, box.text_w);
        int vcol = 0;
        const int vrow = instructions_cursor_visual_row(wrapped, instructions_lines_, instructions_cursor_line_,
                                                        instructions_cursor_col_, vcol);
        const int max_scroll = std::max(0, static_cast<int>(wrapped.size()) - box.view_h);
        if (vrow < instructions_scroll_) {
            instructions_scroll_ = vrow;
        } else if (vrow >= instructions_scroll_ + box.view_h) {
            instructions_scroll_ = vrow - box.view_h + 1;
        }
        instructions_scroll_ = std::clamp(instructions_scroll_, 0, max_scroll);
    };
    const auto mark_modified = [&]() {
        instructions_dirty_ = true;
        instructions_confirm_discard_ = false;
        instructions_status_.clear();
        instructions_status_error_ = false;
        ensure_cursor_visible();
        mark_dirty();
    };
    const auto insert_text = [&](const std::string& raw) {
        if (raw.empty()) {
            return;
        }
        const auto parts = instructions_split_lines(raw);
        std::string& line = instructions_lines_[static_cast<std::size_t>(instructions_cursor_line_)];
        const std::string tail = line.substr(instructions_cursor_col_);
        line.erase(instructions_cursor_col_);
        if (parts.size() == 1) {
            line += parts[0];
            instructions_cursor_col_ = line.size();
            line += tail;
        } else {
            line += parts[0];
            for (std::size_t i = 1; i + 1 < parts.size(); ++i) {
                instructions_lines_.insert(instructions_lines_.begin() + instructions_cursor_line_ +
                                               static_cast<std::ptrdiff_t>(i),
                                           parts[i]);
            }
            const std::string last = parts.back() + tail;
            instructions_cursor_line_ += static_cast<int>(parts.size()) - 1;
            instructions_cursor_col_ = parts.back().size();
            instructions_lines_.insert(instructions_lines_.begin() + instructions_cursor_line_, last);
        }
        mark_modified();
    };

    if (const auto* paste = std::get_if<tuinator::ClipboardPaste>(&event)) {
        insert_text(paste->text);
        return true;
    }

    if (const auto* key = std::get_if<tuinator::KeyPress>(&event)) {
        if (key->key == tuinator::Key::Escape) {
            close_instructions_overlay(false);
            return true;
        }
        if (key->ctrl && (key->character == 's' || key->character == 'S')) {
            save_instructions_to_disk();
            return true;
        }
        if (key->ctrl && (key->character == 'e' || key->character == 'E')) {
            launch_external_instructions_editor();
            return true;
        }

        // Clear discard confirmation on any non-Esc edit/navigation action.
        instructions_confirm_discard_ = false;
        std::string& cur = instructions_lines_[static_cast<std::size_t>(instructions_cursor_line_)];

        if (key->key == tuinator::Key::Left) {
            if (instructions_cursor_col_ > 0) {
                instructions_cursor_col_ = instr_prev_utf8(cur, instructions_cursor_col_);
            } else if (instructions_cursor_line_ > 0) {
                --instructions_cursor_line_;
                instructions_cursor_col_ = instructions_lines_[static_cast<std::size_t>(instructions_cursor_line_)].size();
            }
            ensure_cursor_visible();
            mark_dirty();
            return true;
        }
        if (key->key == tuinator::Key::Right) {
            if (instructions_cursor_col_ < cur.size()) {
                instructions_cursor_col_ = instr_next_utf8(cur, instructions_cursor_col_);
            } else if (instructions_cursor_line_ + 1 < static_cast<int>(instructions_lines_.size())) {
                ++instructions_cursor_line_;
                instructions_cursor_col_ = 0;
            }
            ensure_cursor_visible();
            mark_dirty();
            return true;
        }
        if (key->key == tuinator::Key::Home) {
            instructions_cursor_col_ = 0;
            ensure_cursor_visible();
            mark_dirty();
            return true;
        }
        if (key->key == tuinator::Key::End) {
            instructions_cursor_col_ = cur.size();
            ensure_cursor_visible();
            mark_dirty();
            return true;
        }
        if (key->key == tuinator::Key::Up || key->key == tuinator::Key::Down ||
            key->key == tuinator::Key::PageUp || key->key == tuinator::Key::PageDown) {
            const auto wrapped = wrap_instructions_lines(instructions_lines_, box.text_w);
            int vcol = 0;
            const int vrow = instructions_cursor_visual_row(wrapped, instructions_lines_, instructions_cursor_line_,
                                                            instructions_cursor_col_, vcol);
            const int delta = (key->key == tuinator::Key::Up)     ? -1
                              : (key->key == tuinator::Key::Down) ? 1
                              : (key->key == tuinator::Key::PageUp) ? -std::max(1, box.view_h - 1)
                                                                    : std::max(1, box.view_h - 1);
            const int next_vrow = std::clamp(vrow + delta, 0, static_cast<int>(wrapped.size()) - 1);
            const auto& target = wrapped[static_cast<std::size_t>(next_vrow)];
            const std::string& tline = instructions_lines_[static_cast<std::size_t>(target.line_idx)];
            const std::string tslice = tline.substr(target.start_byte, target.end_byte - target.start_byte);
            instructions_cursor_line_ = target.line_idx;
            instructions_cursor_col_ = target.start_byte + tuinator::text_byte_length_for_width(tslice, vcol);
            ensure_cursor_visible();
            mark_dirty();
            return true;
        }
        if (key->key == tuinator::Key::Enter) {
            const std::string tail = cur.substr(instructions_cursor_col_);
            cur.erase(instructions_cursor_col_);
            instructions_lines_.insert(instructions_lines_.begin() + instructions_cursor_line_ + 1, tail);
            ++instructions_cursor_line_;
            instructions_cursor_col_ = 0;
            mark_modified();
            return true;
        }
        if (key->key == tuinator::Key::Tab) {
            insert_text("  ");
            return true;
        }
        if (key->key == tuinator::Key::Backspace) {
            if (instructions_cursor_col_ > 0) {
                const std::size_t prev = instr_prev_utf8(cur, instructions_cursor_col_);
                cur.erase(prev, instructions_cursor_col_ - prev);
                instructions_cursor_col_ = prev;
                mark_modified();
            } else if (instructions_cursor_line_ > 0) {
                const std::string moving = cur;
                instructions_lines_.erase(instructions_lines_.begin() + instructions_cursor_line_);
                --instructions_cursor_line_;
                instructions_cursor_col_ = instructions_lines_[static_cast<std::size_t>(instructions_cursor_line_)].size();
                instructions_lines_[static_cast<std::size_t>(instructions_cursor_line_)] += moving;
                mark_modified();
            }
            return true;
        }
        if (key->key == tuinator::Key::Delete) {
            if (instructions_cursor_col_ < cur.size()) {
                const std::size_t next = instr_next_utf8(cur, instructions_cursor_col_);
                cur.erase(instructions_cursor_col_, next - instructions_cursor_col_);
                mark_modified();
            } else if (instructions_cursor_line_ + 1 < static_cast<int>(instructions_lines_.size())) {
                cur += instructions_lines_[static_cast<std::size_t>(instructions_cursor_line_ + 1)];
                instructions_lines_.erase(instructions_lines_.begin() + instructions_cursor_line_ + 1);
                mark_modified();
            }
            return true;
        }
        if (tuinator::allows_text_insert_modifiers(*key)) {
            std::string insert;
            if (!key->text.empty() && tuinator::keypress_text_is_printable(key->text)) {
                insert = key->text;
            } else if (key->character >= 32 && key->character < 127) {
                insert.push_back(key->character);
            }
            if (!insert.empty()) {
                insert_text(insert);
            }
        }
        return true;
    }

    if (const auto* mouse = std::get_if<tuinator::MouseEvent>(&event)) {
        const auto wrapped = wrap_instructions_lines(instructions_lines_, box.text_w);
        const int max_scroll = std::max(0, static_cast<int>(wrapped.size()) - box.view_h);
        if (mouse->action == tuinator::MouseAction::WheelUp || mouse->action == tuinator::MouseAction::WheelDown) {
            const int delta = (mouse->action == tuinator::MouseAction::WheelUp) ? -3 : 3;
            instructions_scroll_ = std::clamp(instructions_scroll_ + delta, 0, max_scroll);
            mark_dirty();
            return true;
        }
        if (mouse->action != tuinator::MouseAction::Release || mouse->button != tuinator::MouseButton::Left) {
            return true;
        }
        const int mx = mouse->position.x;
        const int my = mouse->position.y;
        const bool inside = mx >= box.x && mx < box.x + box.w && my >= box.y && my < box.y + box.h;
        if (!inside) {
            close_instructions_overlay(false);
            return true;
        }
        if (my == box.action_y) {
            if (mx >= box.btn_editor_x && mx < box.btn_editor_x + box.btn_editor_w) {
                launch_external_instructions_editor();
                return true;
            }
            if (mx >= box.btn_save_x && mx < box.btn_save_x + box.btn_save_w) {
                save_instructions_to_disk();
                return true;
            }
            if (mx >= box.btn_close_x && mx < box.btn_close_x + box.btn_close_w) {
                close_instructions_overlay(false);
                return true;
            }
        }
        if (my >= box.editor_y && my < box.editor_y + box.view_h && mx >= box.editor_x && mx < box.x + box.w - 1) {
            const int vidx = std::clamp(instructions_scroll_ + (my - box.editor_y), 0,
                                        static_cast<int>(wrapped.size()) - 1);
            const auto& sl = wrapped[static_cast<std::size_t>(vidx)];
            const std::string& line = instructions_lines_[static_cast<std::size_t>(sl.line_idx)];
            const std::string slice_text = line.substr(sl.start_byte, sl.end_byte - sl.start_byte);
            const int click_col = std::max(0, mx - box.text_x);
            instructions_cursor_line_ = sl.line_idx;
            instructions_cursor_col_ = sl.start_byte + tuinator::text_byte_length_for_width(slice_text, click_col);
            instructions_confirm_discard_ = false;
            mark_dirty();
        }
        return true;
    }
    return true;
}

void SettingsModal::open_provider_fuzzy(bool project_scope) {
    fuzzy_picker_mode_ = FuzzyPickerMode::Provider;
    fuzzy_provider_project_ = project_scope;
    fuzzy_entries_.clear();
    const std::string current =
        project_scope ? project_effective_provider() : provider_display_id();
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
    fuzzy_show_filter_ = fuzzy_entries_.size() >= 6;
    fuzzy_title_ = "Select Provider";
    fuzzy_open_ = true;
    mark_dirty();
}

bool SettingsModal::enum_option_index_and_count(const Row& row, int& out_index, int& out_count) const {
    out_index = 0;
    out_count = 0;
    if (row.kind == Row::Kind::ProviderCycle) {
        out_count = static_cast<int>(draft_.provider_options.size());
        const std::string cur =
            row.enum_key == "project_provider" ? draft_.project_default_provider : provider_display_id();
        for (int i = 0; i < out_count; ++i) {
            if (draft_.provider_options[static_cast<std::size_t>(i)] == cur) {
                out_index = i;
                break;
            }
        }
        return out_count > 0;
    }
    if (row.kind == Row::Kind::Text && row.enum_key == "model") {
        return false;
    }
    if (row.kind == Row::Kind::EnumCycle) {
        out_count = static_cast<int>(row.enum_values.size());
        if (out_count == 0) {
            return false;
        }
        std::string cur;
        if (row.enum_key == "web_qr_mode") {
            cur = web_admin_.qr_mode == "admin_pair" ? "admin_pair" : "login";
        } else if (row.enum_key == "chain_of_thought") {
            cur = draft_.chain_of_thought;
        } else if (row.enum_key == "stream_pacing") {
            cur = draft_.stream_pacing;
        } else if (row.enum_key == "turn_metrics_preset") {
            cur = draft_.turn_metrics_preset;
        } else if (row.enum_key == "ui_theme") {
            cur = draft_.ui_theme;
        } else if (row.enum_key == "ui_locale") {
            cur = draft_.ui_locale;
        } else if (row.enum_key == "ui_corners") {
            cur = draft_.ui_corners;
        } else if (row.enum_key == "context_bar_style") {
            cur = draft_.context_bar_style;
        } else if (row.enum_key == "tool_call_density") {
            cur = draft_.tool_call_density;
        } else if (row.enum_key == "file_diff_layout") {
            cur = draft_.file_diff_layout;
        } else if (row.enum_key == "tool_expand_sections") {
            if (draft_.tool_expand_show_parameters && draft_.tool_expand_show_result) {
                cur = "both";
            } else if (draft_.tool_expand_show_parameters) {
                cur = "parameters_only";
            } else if (draft_.tool_expand_show_result) {
                cur = "response_only";
            } else {
                cur = "none";
            }
        } else if (row.enum_key == "tool_expand_args_format") {
            cur = draft_.tool_expand_args_format;
        } else if (row.enum_key == "tool_expand_result_format") {
            cur = draft_.tool_expand_result_format;
        } else if (row.enum_key == "activity_spacing_lines") {
            cur = std::to_string(draft_.activity_spacing_lines);
        } else if (row.enum_key == "message_spacing_lines") {
            cur = std::to_string(draft_.message_spacing_lines);
        } else if (row.enum_key == "presentation") {
            cur = draft_.presentation;
        } else if (row.enum_key == "user_message_style") {
            cur = draft_.user_message_style == "messenger" ? "chat" : draft_.user_message_style;
        } else if (row.enum_key == "assistant_message_style") {
            cur = draft_.assistant_message_style == "messenger" ? "chat" : draft_.assistant_message_style;
        } else if (row.enum_key == "user_message_align") {
            cur = draft_.user_message_align;
        } else if (row.enum_key == "assistant_message_align") {
            cur = draft_.assistant_message_align;
        } else if (row.enum_key == "auto_compact_context_pct") {
            cur = draft_.auto_compact_context_pct <= 0 ? "off" : std::to_string(draft_.auto_compact_context_pct);
        } else if (row.enum_key == "chat_width") {
            cur = draft_.chat_width;
        } else if (row.enum_key == "keybinding_style") {
            cur = draft_.keybinding_style;
        } else if (row.enum_key == "message_time_clock") {
            cur = draft_.message_time_clock;
        } else if (row.enum_key == "stt_backend") {
            cur = draft_.stt_backend.empty() ? "auto" : draft_.stt_backend;
        } else if (row.enum_key == "stt_driver") {
            cur = draft_.stt_driver;
        } else if (row.enum_key == "stt_model") {
            cur = draft_.stt_model;
        } else if (row.enum_key == "stt_language") {
            cur = draft_.stt_language;
        } else if (row.enum_key == "stt_quality") {
            cur = draft_.stt_quality;
        } else if (row.enum_key == "tts_backend") {
            cur = draft_.tts_backend.empty() ? "auto" : draft_.tts_backend;
        } else if (row.enum_key == "tts_driver") {
            cur = draft_.tts_driver;
        } else if (row.enum_key == "tts_model") {
            cur = draft_.tts_model;
        } else if (row.enum_key == "tts_voice") {
            cur = draft_.tts_voice;
        } else if (row.enum_key == "tts_language") {
            cur = draft_.tts_language;
        }
        for (int i = 0; i < out_count; ++i) {
            if (row.enum_values[static_cast<std::size_t>(i)] == cur) {
                out_index = i;
                break;
            }
        }
        return true;
    }
    if (row.kind == Row::Kind::PresetCombo) {
        out_count = static_cast<int>(row.enum_values.size());
        std::string cur;
        if (!draft_.preset.empty()) {
            cur = "preset:" + draft_.preset;
        } else if (!draft_.template_id.empty()) {
            cur = "template:" + draft_.template_id;
        } else {
            cur = "presentation:" + draft_.presentation;
        }
        for (int i = 0; i < out_count; ++i) {
            if (row.enum_values[static_cast<std::size_t>(i)] == cur) {
                out_index = i;
                break;
            }
        }
        return out_count > 0;
    }
    return false;
}

bool SettingsModal::numeric_at_min(const Row& row) const {
    if (row.enum_key == "max_steps") return draft_.max_steps <= row.int_min;
    if (row.enum_key == "max_tokens") return draft_.max_tokens <= 0;
    if (row.enum_key == "context_window") return draft_.context_window <= row.int_min;
    if (row.enum_key == "thought_max_chars") return draft_.thought_max_chars <= 0;
    if (row.enum_key == "stt_sample_rate") return draft_.stt_sample_rate <= row.int_min;
    if (row.enum_key == "stt_silence_level") return draft_.stt_silence_level <= 0.f;
    if (row.enum_key == "tts_speed") return draft_.tts_speed <= 0.5f;
    if (row.enum_key == "temperature") return draft_.temperature <= 0.0;
    return false;
}

bool SettingsModal::numeric_at_max(const Row& row) const {
    if (row.enum_key == "max_steps") return draft_.max_steps >= row.int_max;
    if (row.enum_key == "max_tokens") return draft_.max_tokens >= row.int_max;
    if (row.enum_key == "context_window") return draft_.context_window >= row.int_max;
    if (row.enum_key == "thought_max_chars") return draft_.thought_max_chars >= row.int_max;
    if (row.enum_key == "stt_sample_rate") return draft_.stt_sample_rate >= row.int_max;
    if (row.enum_key == "stt_silence_level") return draft_.stt_silence_level >= 1.f;
    if (row.enum_key == "tts_speed") return draft_.tts_speed >= 2.5f;
    if (row.enum_key == "temperature") return draft_.temperature >= 2.0;
    return false;
}

void SettingsModal::begin_keybind_record(int row) {
    if (!row_is_interactive(row)) {
        return;
    }
    recording_keybind_ = true;
    recording_keybind_target_ = rows_[static_cast<std::size_t>(row)].enum_key;
    inline_error_.clear();
    mark_dirty();
}

void SettingsModal::apply_keybind_record_key(const tuinator::KeyPress& key) {
    if (key.key == tuinator::Key::Escape) {
        recording_keybind_ = false;
        recording_keybind_target_.clear();
        mark_dirty();
        return;
    }
    std::string binding;
    if (key.ctrl) binding += "Ctrl+";
    if (key.alt) binding += "Alt+";
    if (key.shift && key.character == 0) binding += "Shift+";
    if (key.key == tuinator::Key::Enter) {
        binding += "Enter";
    } else if (key.key == tuinator::Key::Tab) {
        binding += "Tab";
    } else if (key.key == tuinator::Key::Backspace) {
        binding += "Backspace";
    } else if (key.character == ' ') {
        binding += "Space";
    } else if (key.character >= 33 && key.character < 127) {
        char c = key.character;
        if (key.ctrl && c >= 'a' && c <= 'z') {
            c = static_cast<char>(c - 'a' + 'A');
        }
        binding.push_back(c);
    }
    if (binding.empty()) {
        return;
    }
    if (recording_keybind_target_ == "key_open_theme_picker") {
        draft_.key_open_theme_picker = binding;
    } else if (recording_keybind_target_ == "vim_escape_sequence") {
        draft_.vim_escape_sequence = binding;
    } else if (recording_keybind_target_ == "leader_key") {
        draft_.leader_key = binding;
    }
    recording_keybind_ = false;
    recording_keybind_target_.clear();
    note_dirty();
}

void SettingsModal::clear_keybind_row(int row) {
    if (!row_is_interactive(row)) {
        return;
    }
    const std::string& key = rows_[static_cast<std::size_t>(row)].enum_key;
    if (key == "key_open_theme_picker") {
        draft_.key_open_theme_picker = "(unbound)";
    } else if (key == "vim_escape_sequence") {
        draft_.vim_escape_sequence = "(unbound)";
    } else if (key == "leader_key") {
        draft_.leader_key = "(unbound)";
    }
    note_dirty();
}

void SettingsModal::preview_look_fuzzy_selection() {
    if (!fuzzy_open_ || category_ != Category::Appearance) {
        return;
    }
    if (fuzzy_picker_mode_ == FuzzyPickerMode::Theme) {
        preview_theme_fuzzy_selection();
        return;
    }
    if (fuzzy_picker_mode_ != FuzzyPickerMode::EnumOption || fuzzy_filtered_.empty() ||
        fuzzy_cursor_ < 0 || fuzzy_cursor_ >= static_cast<int>(fuzzy_filtered_.size())) {
        return;
    }
    const FuzzyEntry& pick = fuzzy_entries_[static_cast<std::size_t>(fuzzy_filtered_[fuzzy_cursor_])];
    apply_fuzzy_pick(pick);
    if (on_preview_) {
        on_preview_(draft_);
    }
}

void SettingsModal::revert_look_fuzzy_selection() {
    if (fuzzy_picker_mode_ == FuzzyPickerMode::Theme) {
        draft_.ui_theme = fuzzy_theme_revert_id_;
        if (on_preview_) {
            on_preview_(draft_);
        }
    } else if (look_popup_has_revert_) {
        draft_ = look_popup_revert_draft_;
        if (on_preview_) {
            on_preview_(draft_);
        }
    }
    look_popup_has_revert_ = false;
}

namespace {

std::string repo_expand_home(const std::string& raw) {
    if (raw.empty() || raw[0] != '~') {
        return raw;
    }
    const char* home = std::getenv("HOME");
    if (home == nullptr || *home == '\0') {
        return raw;
    }
    if (raw.size() == 1) {
        return std::string(home);
    }
    if (raw[1] == '/' || raw[1] == '\\') {
        return std::string(home) + raw.substr(1);
    }
    return raw;
}

std::string repo_abbreviate_home(const std::string& path) {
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

std::vector<std::string> list_matching_subdirs(const std::string& raw_query) {
    std::vector<std::string> matches;
    const std::string expanded = repo_expand_home(raw_query);
    if (expanded.empty()) {
        return matches;
    }
    std::filesystem::path dir;
    std::string prefix;
    if (expanded.back() == '/' || expanded.back() == '\\') {
        dir = std::filesystem::path(expanded);
        prefix.clear();
    } else {
        const std::filesystem::path p(expanded);
        dir = p.parent_path();
        if (dir.empty()) {
            dir = ".";
        }
        prefix = p.filename().string();
    }
    std::error_code ec;
    if (!std::filesystem::is_directory(dir, ec) || ec) {
        return matches;
    }
    for (const auto& entry : std::filesystem::directory_iterator(dir, ec)) {
        if (ec) {
            break;
        }
        std::error_code dec;
        if (!entry.is_directory(dec) || dec) {
            continue;
        }
        const std::string name = entry.path().filename().string();
        if (name.empty()) {
            continue;
        }
        if (name[0] == '.' && (prefix.empty() || prefix[0] != '.')) {
            continue;
        }
        if (prefix.empty() || name.rfind(prefix, 0) == 0) {
            matches.push_back(entry.path().string());
        }
    }
    std::sort(matches.begin(), matches.end());
    return matches;
}

} // namespace

void SettingsModal::rebuild_repo_add_entries() {
    fuzzy_entries_.clear();
    const bool is_path_query =
        !fuzzy_query_.empty() && (fuzzy_query_[0] == '/' || fuzzy_query_[0] == '~' || fuzzy_query_[0] == '.');
    auto already_added = [&](const std::string& p) {
        for (const auto& r : draft_.repos) {
            if (r.path == p) {
                return true;
            }
        }
        return false;
    };

    if (is_path_query) {
        const std::vector<std::string> dirs = list_matching_subdirs(fuzzy_query_);
        for (const std::string& d : dirs) {
            FuzzyEntry e;
            e.model = d;
            e.provider_id = "__dir__";
            std::filesystem::path p(d);
            e.line = p.filename().string() + "  ·  " + repo_abbreviate_home(d);
            e.meta = d;
            e.is_active = already_added(d);
            fuzzy_entries_.push_back(std::move(e));
        }
        return;
    }

    if (workspace_folders_provider_) {
        for (const FolderOption& folder : workspace_folders_provider_()) {
            if (folder.path.empty()) {
                continue;
            }
            FuzzyEntry e;
            e.model = folder.path;
            e.provider_id = "__folder__";
            const std::string label = folder.name.empty() ? std::filesystem::path(folder.path).filename().string()
                                                          : folder.name;
            e.line = label + "  ·  " + repo_abbreviate_home(folder.path);
            e.meta = label + " " + folder.path + " folders";
            e.is_active = already_added(folder.path);
            fuzzy_entries_.push_back(std::move(e));
        }
    }

    if (repo_dir_picker_) {
        FuzzyEntry browse;
        browse.model = "";
        browse.provider_id = "__browse__";
        browse.line = "Browse system folder picker…";
        browse.meta = "browse system folder dialog picker";
        fuzzy_entries_.push_back(std::move(browse));
    }
}

bool SettingsModal::complete_repo_add_path_tab() {
    const std::string seed = fuzzy_query_.empty() ? "~/" : fuzzy_query_;
    const bool use_tilde = !seed.empty() && seed[0] == '~';
    const std::vector<std::string> matches = list_matching_subdirs(seed);
    if (matches.empty()) {
        // Fallback: if a directory entry is highlighted, fill its path.
        if (!fuzzy_filtered_.empty() && fuzzy_cursor_ >= 0 &&
            fuzzy_cursor_ < static_cast<int>(fuzzy_filtered_.size())) {
            const FuzzyEntry& cur = fuzzy_entries_[static_cast<std::size_t>(fuzzy_filtered_[fuzzy_cursor_])];
            if (!cur.model.empty()) {
                fuzzy_query_ = use_tilde ? repo_abbreviate_home(cur.model) : cur.model;
                if (fuzzy_query_.back() != '/') {
                    fuzzy_query_.push_back('/');
                }
                rebuild_fuzzy_filter();
                fuzzy_cursor_ = 0;
                fuzzy_list_scroll_ = 0;
                return true;
            }
        }
        return false;
    }

    std::string completed;
    if (matches.size() == 1) {
        completed = matches[0] + "/";
    } else {
        completed = matches[0];
        for (std::size_t i = 1; i < matches.size(); ++i) {
            std::size_t n = 0;
            while (n < completed.size() && n < matches[i].size() && completed[n] == matches[i][n]) {
                ++n;
            }
            completed.resize(n);
        }
    }
    fuzzy_query_ = use_tilde ? repo_abbreviate_home(completed) : completed;
    rebuild_fuzzy_filter();
    fuzzy_cursor_ = 0;
    fuzzy_list_scroll_ = 0;
    return true;
}

void SettingsModal::rebuild_source_add_entries() {
    fuzzy_entries_.clear();
    std::string seed = fuzzy_query_.empty() ? "~/" : fuzzy_query_;
    if (!seed.empty() && seed[0] == '~') {
        if (const char* home = std::getenv("HOME"); home != nullptr && *home != '\0') {
            seed = std::string(home) + seed.substr(1);
        }
    }
    std::filesystem::path p(seed);
    std::filesystem::path parent;
    std::string prefix;
    std::error_code ec;
    if (!seed.empty() && (seed.back() == '/' || seed.back() == '\\')) {
        parent = p;
        prefix.clear();
    } else if (std::filesystem::is_directory(p, ec) && !ec) {
        parent = p;
        prefix.clear();
    } else {
        parent = p.parent_path();
        prefix = p.filename().string();
    }
    if (parent.empty()) {
        parent = ".";
    }
    auto is_supported_ext = [](const std::filesystem::path& entry) -> bool {
        std::string ext = entry.extension().string();
        for (char& c : ext) {
            c = static_cast<char>(std::tolower(static_cast<unsigned char>(c)));
        }
        static const char* kExts[] = {
            ".md", ".markdown", ".txt", ".log", ".rst", ".pdf", ".json", ".jsonl", ".csv", ".tsv",
            ".go", ".py", ".js", ".ts", ".tsx", ".jsx", ".rs", ".c", ".cpp", ".h", ".hpp",
            ".java", ".kt", ".swift", ".rb", ".php", ".sh", ".sql", ".yaml", ".yml", ".toml",
            ".xml", ".html", ".css"
        };
        for (const char* k : kExts) {
            if (ext == k) {
                return true;
            }
        }
        return false;
    };

    std::vector<FuzzyEntry> dirs;
    std::vector<FuzzyEntry> files;
    for (const auto& entry : std::filesystem::directory_iterator(parent, ec)) {
        if (ec) {
            break;
        }
        const std::string name = entry.path().filename().string();
        if (name.empty() || (prefix.empty() && name[0] == '.')) {
            continue;
        }
        if (!prefix.empty() && name.rfind(prefix, 0) != 0) {
            continue;
        }
        std::error_code entry_ec;
        if (entry.is_directory(entry_ec) && !entry_ec) {
            FuzzyEntry e;
            e.model = entry.path().string();
            e.provider_id = "__dir__";
            e.line = "📁 " + name + "/";
            e.meta = e.model;
            dirs.push_back(std::move(e));
        } else if (entry.is_regular_file(entry_ec) && !entry_ec && is_supported_ext(entry.path())) {
            FuzzyEntry e;
            e.model = entry.path().string();
            e.provider_id = "__file__";
            e.line = name + "  ·  " + repo_abbreviate_home(e.model);
            e.meta = e.model;
            files.push_back(std::move(e));
        }
    }
    auto by_line = [](const FuzzyEntry& a, const FuzzyEntry& b) { return a.line < b.line; };
    std::sort(dirs.begin(), dirs.end(), by_line);
    std::sort(files.begin(), files.end(), by_line);
    for (auto& e : dirs) {
        fuzzy_entries_.push_back(std::move(e));
    }
    for (auto& e : files) {
        fuzzy_entries_.push_back(std::move(e));
    }
}

bool SettingsModal::complete_source_add_path_tab() {
    if (fuzzy_filtered_.empty() || fuzzy_cursor_ < 0 ||
        fuzzy_cursor_ >= static_cast<int>(fuzzy_filtered_.size())) {
        return false;
    }
    const bool use_tilde = fuzzy_query_.empty() || fuzzy_query_[0] == '~';
    const FuzzyEntry& cur = fuzzy_entries_[static_cast<std::size_t>(fuzzy_filtered_[fuzzy_cursor_])];
    if (cur.model.empty()) {
        return false;
    }
    fuzzy_query_ = use_tilde ? repo_abbreviate_home(cur.model) : cur.model;
    if (cur.provider_id == "__dir__" && !fuzzy_query_.empty() && fuzzy_query_.back() != '/') {
        fuzzy_query_.push_back('/');
    }
    rebuild_fuzzy_filter();
    fuzzy_cursor_ = 0;
    fuzzy_list_scroll_ = 0;
    return true;
}

void SettingsModal::open_source_add_fuzzy() {
    fuzzy_picker_mode_ = FuzzyPickerMode::SourceAdd;
    fuzzy_target_row_ = -1;
    fuzzy_target_enum_key_ = "source_add";
    fuzzy_title_ = "Add Source";
    look_popup_has_revert_ = false;
    fuzzy_query_ = "~/";
    fuzzy_cursor_ = 0;
    fuzzy_list_scroll_ = 0;
    fuzzy_show_filter_ = true;
    rebuild_fuzzy_filter();
    fuzzy_open_ = true;
    mark_dirty();
}

void SettingsModal::open_repo_add_fuzzy() {
    fuzzy_picker_mode_ = FuzzyPickerMode::RepoAdd;
    fuzzy_target_row_ = -1;
    fuzzy_target_enum_key_ = "repo_add";
    fuzzy_title_ = "Add Repo";
    look_popup_has_revert_ = false;
    fuzzy_query_.clear();
    fuzzy_cursor_ = 0;
    fuzzy_list_scroll_ = 0;
    fuzzy_show_filter_ = true;
    rebuild_fuzzy_filter();
    fuzzy_open_ = true;
    mark_dirty();
}

void SettingsModal::open_enum_fuzzy(int row) {
    if (row < 0 || row >= static_cast<int>(rows_.size())) {
        return;
    }
    const Row& r = rows_[static_cast<std::size_t>(row)];
    if (r.enum_values.empty()) {
        return;
    }
    fuzzy_picker_mode_ = FuzzyPickerMode::EnumOption;
    fuzzy_target_row_ = row;
    fuzzy_target_enum_key_ = r.enum_key;
    fuzzy_title_ = "Select " + r.label;
    if (category_ == Category::Appearance) {
        look_popup_has_revert_ = true;
        look_popup_revert_draft_ = draft_;
    } else {
        look_popup_has_revert_ = false;
    }
    fuzzy_entries_.clear();

    int cur_idx = 0;
    int total = 0;
    enum_option_index_and_count(r, cur_idx, total);

    for (int i = 0; i < static_cast<int>(r.enum_values.size()); ++i) {
        const std::string& raw = r.enum_values[static_cast<std::size_t>(i)];
        FuzzyEntry entry;
        entry.model = raw;
        entry.is_active = (i == cur_idx);
        entry.line = enum_option_display_label(r, raw);
        entry.meta = raw + " " + entry.line;
        fuzzy_entries_.push_back(std::move(entry));
    }

    fuzzy_query_.clear();
    fuzzy_list_scroll_ = 0;
    fuzzy_show_filter_ = fuzzy_entries_.size() >= 6;
    rebuild_fuzzy_filter();
    fuzzy_cursor_ = std::clamp(cur_idx, 0, std::max(0, static_cast<int>(fuzzy_filtered_.size()) - 1));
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
    fuzzy_show_filter_ = fuzzy_entries_.size() >= 6;
    fuzzy_title_ = "Select Provider";
    fuzzy_open_ = true;
    mark_dirty();
}


void SettingsModal::open_model_fuzzy() {
    fuzzy_picker_mode_ = FuzzyPickerMode::Model;
    fuzzy_model_project_ = is_project_surface();
    fuzzy_entries_.clear();
    const std::string active_provider =
        fuzzy_model_project_ ? project_effective_provider() : provider_display_id();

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
    fuzzy_show_filter_ = fuzzy_entries_.size() >= 6;
    fuzzy_title_ = "Select Provider";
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
    const settings_ui::Palette pal = settings_ui::palette(false);

    tuinator::Style bg;
    bg.background_rgb = pal.bg_panel;
    bg.foreground_rgb = pal.text_primary;
    tuinator::Style border;
    border.foreground_rgb = pal.border_default;
    border.background_rgb = pal.bg_panel;

    clipped.fill_rect({x, y, w, h}, ' ', bg);
    // Rounded border: ╭─ ... ─╮ │ ╰─ ... ─╯
    clipped.draw_text({x, y}, "╭", border);
    clipped.draw_text({x + w - 1, y}, "╮", border);
    clipped.draw_text({x, y + h - 1}, "╰", border);
    clipped.draw_text({x + w - 1, y + h - 1}, "╯", border);
    for (int cx = x + 1; cx < x + w - 1; ++cx) {
        clipped.draw_text({cx, y}, "─", border);
        clipped.draw_text({cx, y + h - 1}, "─", border);
    }
    for (int cy = y + 1; cy < y + h - 1; ++cy) {
        clipped.draw_text({x, cy}, "│", border);
        clipped.draw_text({x + w - 1, cy}, "│", border);
    }

    tuinator::Style title;
    title.foreground_rgb = pal.text_primary;
    title.background_rgb = pal.bg_panel;
    title.bold = true;
    std::string title_text = " " + (fuzzy_title_.empty() ? std::string("Select") : fuzzy_title_) + " ";
    if (fuzzy_picker_mode_ == FuzzyPickerMode::Provider) {
        title_text = " Select Provider ";
    } else if (fuzzy_picker_mode_ == FuzzyPickerMode::Theme) {
        title_text = " Select Color Theme ";
    } else if (fuzzy_picker_mode_ == FuzzyPickerMode::Model) {
        title_text = " Select Model · " + provider_display_label() + " ";
    } else if (fuzzy_picker_mode_ == FuzzyPickerMode::RepoAdd) {
        title_text = " Add Repo ";
    } else if (fuzzy_picker_mode_ == FuzzyPickerMode::SourceAdd) {
        title_text = " Add Source ";
    }
    if (tuinator::text_display_width(title_text) > w - 12) {
        title_text = title_text.substr(0, static_cast<std::size_t>(std::max(1, w - 12)));
    }
    clipped.draw_text({x + 2, y}, title_text, title);

    const std::string count_txt =
        " " + std::to_string(fuzzy_filtered_.empty() ? 0 : (fuzzy_cursor_ + 1)) + "/" +
        std::to_string(fuzzy_entries_.size()) + " ";
    tuinator::Style cnt_style;
    cnt_style.foreground_rgb = pal.text_muted;
    cnt_style.background_rgb = pal.bg_panel;
    clipped.draw_text({x + w - 2 - tuinator::text_display_width(count_txt), y}, count_txt, cnt_style);

    const bool show_filter = fuzzy_show_filter_ || !fuzzy_query_.empty();
    if (show_filter) {
        tuinator::Style well;
        well.background_rgb = pal.bg_well;
        well.foreground_rgb = pal.text_primary;
        clipped.fill_rect({x + 1, y + 1, w - 2, 1}, ' ', well);
        tuinator::Style prompt;
        prompt.foreground_rgb = pal.accent_primary;
        prompt.background_rgb = pal.bg_well;
        clipped.draw_text({x + 2, y + 1}, "› ", prompt);
        clipped.draw_text({x + 4, y + 1}, fuzzy_query_ + "█", well);
        clipped.draw_text({x, y + 2}, "├", border);
        clipped.draw_text({x + w - 1, y + 2}, "┤", border);
        for (int cx = x + 1; cx < x + w - 1; ++cx) {
            clipped.draw_text({cx, y + 2}, "─", border);
        }
    }

    const int list_y = layout.list_y;
    const int max_rows = layout.max_rows;
    const bool need_scrollbar = static_cast<int>(fuzzy_filtered_.size()) > max_rows;
    const int inner_w = w - 2 - (need_scrollbar ? 1 : 0);

    if (fuzzy_filtered_.empty()) {
        tuinator::Style empty_style;
        empty_style.foreground_rgb = pal.text_muted;
        empty_style.background_rgb = pal.bg_panel;
        clipped.draw_text({x + 3, list_y}, "(no matches)", empty_style);
    }
    for (int row = 0; row < max_rows; ++row) {
        const int idx = fuzzy_list_scroll_ + row;
        if (idx >= static_cast<int>(fuzzy_filtered_.size())) {
            break;
        }
        const FuzzyEntry& entry = fuzzy_entries_[static_cast<std::size_t>(fuzzy_filtered_[idx])];
        const bool is_cur = (idx == fuzzy_cursor_);
        const tuinator::Rgb row_bg = is_cur ? pal.bg_row_focus : pal.bg_panel;
        if (is_cur) {
            tuinator::Style fill;
            fill.background_rgb = row_bg;
            clipped.fill_rect({x + 1, list_y + row, inner_w, 1}, ' ', fill);
            tuinator::Style bar;
            bar.foreground_rgb = pal.accent_primary;
            bar.background_rgb = row_bg;
            clipped.draw_text({x + 1, list_y + row}, "▎", bar);
        }
        tuinator::Style dot;
        dot.foreground_rgb = entry.is_active ? pal.semantic_on : pal.text_muted;
        dot.background_rgb = row_bg;
        clipped.draw_text({x + 3, list_y + row}, entry.is_active ? "● " : "○ ", dot);

        tuinator::Style line_style;
        line_style.foreground_rgb = is_cur ? pal.text_primary : (entry.is_active ? pal.text_primary : pal.text_label);
        line_style.background_rgb = row_bg;
        const std::string active_tag = entry.is_active ? "(active)" : "";
        const int tag_w = active_tag.empty() ? 0 : tuinator::text_display_width(active_tag) + 2;
        const int text_budget = std::max(1, inner_w - 5 - tag_w);
        std::string line = entry.line;
        if (tuinator::text_display_width(line) > text_budget) {
            const std::size_t b = tuinator::text_byte_length_for_width(line, std::max(1, text_budget - 1));
            line = line.substr(0, b) + "…";
        }
        clipped.draw_text({x + 5, list_y + row}, line, line_style);
        if (!active_tag.empty()) {
            tuinator::Style tag_style;
            tag_style.foreground_rgb = pal.text_muted;
            tag_style.background_rgb = row_bg;
            clipped.draw_text({x + 1 + inner_w - tuinator::text_display_width(active_tag) - 1, list_y + row},
                              active_tag, tag_style);
        }
    }

    if (need_scrollbar && max_rows > 0) {
        const int total = static_cast<int>(fuzzy_filtered_.size());
        const int thumb_h = std::max(1, max_rows * max_rows / total);
        const int max_scroll = std::max(1, total - max_rows);
        const int thumb_pos = (max_rows - thumb_h) * fuzzy_list_scroll_ / max_scroll;
        tuinator::Style track;
        track.foreground_rgb = pal.border_dim;
        track.background_rgb = pal.bg_panel;
        tuinator::Style thumb;
        thumb.foreground_rgb = pal.text_muted;
        thumb.background_rgb = pal.bg_panel;
        for (int r = 0; r < max_rows; ++r) {
            const bool is_thumb = (r >= thumb_pos && r < thumb_pos + thumb_h);
            clipped.draw_text({x + w - 2, list_y + r}, is_thumb ? "█" : "│", is_thumb ? thumb : track);
        }
    }

    const int sep_y = y + h - 2;
    clipped.draw_text({x, sep_y}, "├", border);
    clipped.draw_text({x + w - 1, sep_y}, "┤", border);
    for (int cx = x + 1; cx < x + w - 1; ++cx) {
        clipped.draw_text({cx, sep_y}, "─", border);
    }
    tuinator::Style hint;
    hint.foreground_rgb = pal.text_muted;
    hint.background_rgb = pal.bg_panel;
    const std::string footer_hint =
        (fuzzy_picker_mode_ == FuzzyPickerMode::RepoAdd)
            ? " Tab: complete dir · Enter: add repo · Esc: cancel "
            : (fuzzy_picker_mode_ == FuzzyPickerMode::SourceAdd)
                  ? " Tab: complete path · Enter: open dir / add source · Esc: cancel "
                  : (is_look_studio_three_col()
                         ? " ↑/↓ live preview · Enter apply · Esc cancel "
                         : " Type to filter · ↑/↓ move · Enter select · Esc cancel ");
    const int hint_max = std::max(4, w - 4);
    clipped.draw_text({x + 2, y + h - 1},
                      tuinator::text_display_width(footer_hint) > hint_max
                          ? footer_hint.substr(0, static_cast<std::size_t>(hint_max))
                          : footer_hint,
                      hint);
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
            revert_look_fuzzy_selection();
            fuzzy_open_ = false;
            mark_dirty();
            return true;
        }
        if (key->key == tuinator::Key::Tab && fuzzy_picker_mode_ == FuzzyPickerMode::RepoAdd) {
            if (complete_repo_add_path_tab()) {
                mark_dirty();
            }
            return true;
        }
        if (key->key == tuinator::Key::Tab && fuzzy_picker_mode_ == FuzzyPickerMode::SourceAdd) {
            if (complete_source_add_path_tab()) {
                mark_dirty();
            }
            return true;
        }
        if (key->key == tuinator::Key::Enter) {
            if (!fuzzy_filtered_.empty() && fuzzy_cursor_ < static_cast<int>(fuzzy_filtered_.size())) {
                const FuzzyEntry& pick = fuzzy_entries_[static_cast<std::size_t>(fuzzy_filtered_[fuzzy_cursor_])];
                const bool stay_open = (fuzzy_picker_mode_ == FuzzyPickerMode::SourceAdd && pick.provider_id == "__dir__");
                apply_fuzzy_pick(pick);
                if (!stay_open) {
                    note_dirty();
                    look_popup_has_revert_ = false;
                    fuzzy_open_ = false;
                }
                mark_dirty();
                return true;
            }
            if (fuzzy_picker_mode_ == FuzzyPickerMode::SourceAdd && !fuzzy_query_.empty()) {
                std::string raw = fuzzy_query_;
                if (raw[0] == '~') {
                    if (const char* home = std::getenv("HOME"); home != nullptr && *home != '\0') {
                        raw = std::string(home) + raw.substr(1);
                    }
                }
                std::error_code ec;
                if (std::filesystem::is_regular_file(raw, ec) && !ec) {
                    FuzzyEntry direct;
                    direct.model = raw;
                    direct.provider_id = "__file__";
                    apply_fuzzy_pick(direct);
                    return true;
                }
            }
            if (fuzzy_picker_mode_ == FuzzyPickerMode::RepoAdd && !fuzzy_query_.empty()) {
                std::string raw = fuzzy_query_;
                if (raw[0] == '~') {
                    if (const char* home = std::getenv("HOME"); home != nullptr && *home != '\0') {
                        raw = std::string(home) + raw.substr(1);
                    }
                }
                std::error_code ec;
                if (std::filesystem::is_directory(raw, ec) && !ec) {
                    FuzzyEntry direct;
                    direct.model = raw;
                    direct.provider_id = "__dir__";
                    apply_fuzzy_pick(direct);
                    note_dirty();
                }
            }
            look_popup_has_revert_ = false;
            fuzzy_open_ = false;
            mark_dirty();
            return true;
        }
        if (key->key == tuinator::Key::Up || (key->ctrl && (key->character == 'p' || key->character == 'P'))) {
            fuzzy_cursor_ = std::max(0, fuzzy_cursor_ - 1);
            sync_fuzzy_list_scroll(fuzzy_visible_rows);
            preview_look_fuzzy_selection();
            mark_dirty();
            return true;
        }
        if (key->key == tuinator::Key::Down || (key->ctrl && (key->character == 'n' || key->character == 'N'))) {
            if (!fuzzy_filtered_.empty()) {
                fuzzy_cursor_ = std::min(static_cast<int>(fuzzy_filtered_.size()) - 1, fuzzy_cursor_ + 1);
                sync_fuzzy_list_scroll(fuzzy_visible_rows);
                preview_look_fuzzy_selection();
                mark_dirty();
            }
            return true;
        }
        if (key->ctrl && (key->character == 'u' || key->character == 'U')) {
            fuzzy_query_.clear();
            rebuild_fuzzy_filter();
            fuzzy_cursor_ = 0;
            fuzzy_list_scroll_ = 0;
            mark_dirty();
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
    if (!category_visible_on_surface(cat)) {
        if (cat == Category::WebUsers) {
            surface_ = Surface::Admin;
        } else if (cat == Category::Repositories) {
            surface_ = Surface::Project;
        } else if (cat == Category::General || cat == Category::Model || cat == Category::AgentBehaviour ||
                   cat == Category::ToolsSkills) {
            surface_ = Surface::Chat;
        } else {
            surface_ = Surface::Personal;
        }
    }
    set_category(cat);
    focus_nav_ = false;
    focus_preview_ = false;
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
        web_admin_.status_message = format_ui_error_inline(err);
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
        web_admin_.status_message = format_ui_error_inline(err);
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
    std::string shown;
    if (masked) {
        const std::size_t n = utf8_codepoint_count(raw);
        for (std::size_t i = 0; i < n; ++i) {
            shown += "\xE2\x80\xA2"; // U+2022 •
        }
    } else {
        shown = raw;
    }
    if (focused) {
        shown += "█";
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
    const settings_ui::Palette pal = settings_ui::palette(false);
    tuinator::Style bg;
    bg.background_rgb = pal.bg_panel;
    bg.foreground_rgb = pal.text_primary;
    tuinator::Style border;
    border.foreground_rgb = pal.border_default;
    border.background_rgb = pal.bg_panel;

    canvas.fill_rect({box.x, box.y, box.w, box.h}, ' ', bg);
    canvas.draw_box({box.x, box.y, box.w, box.h}, border, ui_app_theme().glyphs);

    const std::string title =
        " " + create_user_tr(ui_tr("settings", "create_user_dialog.title"), "Create account") + " ";
    tuinator::Style title_style;
    title_style.foreground_rgb = pal.text_primary;
    title_style.background_rgb = pal.bg_panel;
    title_style.bold = true;
    canvas.draw_text({box.x + 2, box.y}, clip_dialog_text(title, box.w - 4), title_style);

    auto draw_field = [&](int idx, int y, const std::string& label, const std::string& raw, bool masked) {
        const bool focused = (create_user_field_ == idx);
        tuinator::Style lbl_style;
        lbl_style.foreground_rgb = focused ? pal.text_primary : pal.text_label;
        lbl_style.background_rgb = pal.bg_panel;
        if (focused) {
            tuinator::Style bar;
            bar.foreground_rgb = pal.accent_primary;
            bar.background_rgb = pal.bg_panel;
            canvas.draw_text({box.x + 1, y}, "▎", bar);
        }
        canvas.draw_text({box.x + 3, y}, clip_dialog_text(label, box.label_w - 2), lbl_style);

        tuinator::Style well;
        well.foreground_rgb = pal.text_primary;
        well.background_rgb = pal.bg_well;
        const int inner_w = std::max(4, box.field_w - 2);
        const std::string val = format_dialog_input_value(raw, masked, focused, inner_w);
        std::string padded = val;
        const int pad_cols = std::max(0, inner_w - tuinator::text_display_width(val));
        padded.append(static_cast<std::size_t>(pad_cols), ' ');
        canvas.fill_rect({box.field_x, y, box.field_w, 1}, ' ', well);
        if (focused) {
            tuinator::Style bar;
            bar.foreground_rgb = pal.accent_primary;
            bar.background_rgb = pal.bg_well;
            canvas.draw_text({box.field_x, y}, "▎", bar);
        }
        canvas.draw_text({box.field_x + 2, y}, padded, well);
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
        tuinator::Style lbl_style;
        lbl_style.foreground_rgb = focused ? pal.text_primary : pal.text_label;
        lbl_style.background_rgb = pal.bg_panel;
        if (focused) {
            tuinator::Style bar;
            bar.foreground_rgb = pal.accent_primary;
            bar.background_rgb = pal.bg_panel;
            canvas.draw_text({box.x + 1, box.role_y}, "▎", bar);
        }
        canvas.draw_text({box.x + 3, box.role_y},
                         clip_dialog_text(create_user_tr(ui_tr("settings", "create_user_dialog.role"), "Role"),
                                          box.label_w - 2),
                         lbl_style);

        const std::string role_val =
            (create_user_role_ == "admin")
                ? create_user_tr(ui_tr("settings", "create_user_dialog.role_admin"), "Admin")
                : create_user_tr(ui_tr("settings", "create_user_dialog.role_user"), "Chats only");
        tuinator::Style val_style;
        val_style.foreground_rgb = pal.text_primary;
        val_style.background_rgb = focused ? pal.bg_row_focus : pal.bg_panel;
        tuinator::Style chev;
        chev.foreground_rgb = focused ? pal.accent_primary : pal.text_muted;
        chev.background_rgb = val_style.background_rgb;
        if (focused) {
            canvas.draw_text({box.field_x, box.role_y}, "‹ ", chev);
            canvas.draw_text({box.field_x + 2, box.role_y}, role_val, val_style);
            canvas.draw_text({box.field_x + 2 + tuinator::text_display_width(role_val), box.role_y}, " ›", chev);
        } else {
            canvas.draw_text({box.field_x + 2, box.role_y}, role_val, val_style);
        }
    }

    if (!create_user_error_.empty() && box.error_y < box.hint_y) {
        tuinator::Style err_style;
        err_style.foreground_rgb = pal.semantic_danger_fill;
        err_style.background_rgb = pal.bg_panel;
        canvas.draw_text({box.x + 3, box.error_y}, clip_dialog_text("! " + create_user_error_, box.w - 6), err_style);
    }

    // Spatial footer buttons: right-aligned Cancel + Create (fields 4 & 5)
    if (box.buttons_y < box.hint_y) {
        const std::string submit_lbl = create_user_tr(ui_tr("settings", "create_user_dialog.submit"), "Create");
        const std::string cancel_lbl = create_user_tr(ui_tr("settings", "create_user_dialog.cancel"), "Cancel");
        const int submit_w = settings_ui::pill_width(submit_lbl);
        const int cancel_w = settings_ui::pill_width(cancel_lbl);
        const int submit_x = box.x + box.w - 2 - submit_w;
        const int cancel_x = submit_x - 2 - cancel_w;

        const bool cancel_focus = (create_user_field_ == 4);
        const bool submit_focus = (create_user_field_ == 5);
        settings_ui::draw_pill(canvas, cancel_x, box.buttons_y, cancel_lbl,
                               cancel_focus ? pal.text_primary : pal.bg_chip,
                               cancel_focus ? pal.accent_on_fill : pal.text_label, pal.bg_panel, cancel_focus);
        settings_ui::draw_pill(canvas, submit_x, box.buttons_y, submit_lbl,
                               submit_focus ? pal.accent_primary : pal.bg_chip,
                               submit_focus ? pal.accent_on_fill : pal.accent_primary_tint, pal.bg_panel, submit_focus);
    }

    for (int cx = box.x + 1; cx < box.x + box.w - 1; ++cx) {
        canvas.draw_text({cx, box.hint_y - 1}, "─", border);
    }
    canvas.draw_text({box.x, box.hint_y - 1}, "├", border);
    canvas.draw_text({box.x + box.w - 1, box.hint_y - 1}, "┤", border);
    const std::string hint =
        create_user_tr(ui_tr("settings", "create_user_dialog.hint"),
                       "Tab/↑↓ field · ←/→ role/button · Enter confirm · Esc cancel");
    tuinator::Style hint_style;
    hint_style.foreground_rgb = pal.text_muted;
    hint_style.background_rgb = pal.bg_panel;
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
        if (key->key == tuinator::Key::Tab || key->key == tuinator::Key::BackTab) {
            const bool back = (key->key == tuinator::Key::BackTab) || key->shift;
            if (back) {
                create_user_field_ = (create_user_field_ == 0) ? 5 : (create_user_field_ - 1);
            } else if (create_user_field_ == 3) {
                create_user_field_ = 5; // default button = Create (5)
            } else {
                create_user_field_ = (create_user_field_ + 1) % 6;
            }
            mark_dirty();
            return true;
        }
        const bool is_vim_up = (key->ctrl && (key->character == 'k' || key->character == 'p')) ||
                               (create_user_field_ >= 3 && !key->ctrl && !key->alt && key->character == 'k');
        const bool is_vim_down = (key->ctrl && (key->character == 'j' || key->character == 'n')) ||
                                 (create_user_field_ >= 3 && !key->ctrl && !key->alt && key->character == 'j');
        if (key->key == tuinator::Key::Up || is_vim_up) {
            create_user_field_ = (create_user_field_ >= 4) ? 3 : ((create_user_field_ + 3) % 4);
            mark_dirty();
            return true;
        }
        if (key->key == tuinator::Key::Down || is_vim_down) {
            create_user_field_ = (create_user_field_ == 3) ? 5 : ((create_user_field_ >= 4) ? 0 : create_user_field_ + 1);
            mark_dirty();
            return true;
        }
        if (create_user_field_ >= 4) {
            if (key->key == tuinator::Key::Left || key->key == tuinator::Key::Right ||
                (!key->ctrl && !key->alt && (key->character == 'h' || key->character == 'l'))) {
                create_user_field_ = (create_user_field_ == 4) ? 5 : 4;
                mark_dirty();
                return true;
            }
            if (key->key == tuinator::Key::Enter || key->character == ' ') {
                if (create_user_field_ == 4) {
                    close_create_user_overlay();
                } else {
                    submit_create_user_overlay();
                }
                return true;
            }
            return true;
        }
        if (create_user_field_ == 3) {
            if (key->key == tuinator::Key::Left || key->key == tuinator::Key::Right || key->character == ' ' ||
                (!key->ctrl && !key->alt && (key->character == 'h' || key->character == 'l'))) {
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
            const std::string submit_lbl = create_user_tr(ui_tr("settings", "create_user_dialog.submit"), "Create");
            const std::string cancel_lbl = create_user_tr(ui_tr("settings", "create_user_dialog.cancel"), "Cancel");
            const int submit_w = settings_ui::pill_width(submit_lbl);
            const int cancel_w = settings_ui::pill_width(cancel_lbl);
            const int submit_x = box.x + box.w - 2 - submit_w;
            const int cancel_x = submit_x - 2 - cancel_w;
            if (mx >= submit_x && mx < submit_x + submit_w) {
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
    const settings_ui::Palette pal = settings_ui::palette(false);
    tuinator::Style bg;
    bg.background_rgb = pal.bg_panel;
    bg.foreground_rgb = pal.text_primary;
    tuinator::Style border;
    border.foreground_rgb = pal.border_default;
    border.background_rgb = pal.bg_panel;

    canvas.fill_rect({box.x, box.y, box.w, box.h}, ' ', bg);
    canvas.draw_box({box.x, box.y, box.w, box.h}, border, ui_app_theme().glyphs);

    const std::string title =
        " " + create_user_tr(ui_tr("settings", "manage_user_dialog.title"), "Manage account") +
        " · " + manage_user_orig_username_ + " ";
    tuinator::Style title_style;
    title_style.foreground_rgb = pal.text_primary;
    title_style.background_rgb = pal.bg_panel;
    title_style.bold = true;
    canvas.draw_text({box.x + 2, box.y}, clip_dialog_text(title, box.w - 4), title_style);

    auto draw_field = [&](int idx, int y, const std::string& label, const std::string& raw, bool masked,
                          const char* placeholder = "") {
        const bool focused = (manage_user_field_ == idx);
        tuinator::Style lbl_style;
        lbl_style.foreground_rgb = focused ? pal.text_primary : pal.text_label;
        lbl_style.background_rgb = pal.bg_panel;
        if (focused) {
            tuinator::Style bar;
            bar.foreground_rgb = pal.accent_primary;
            bar.background_rgb = pal.bg_panel;
            canvas.draw_text({box.x + 1, y}, "▎", bar);
        }
        canvas.draw_text({box.x + 3, y}, clip_dialog_text(label, box.label_w - 2), lbl_style);

        tuinator::Style well;
        well.background_rgb = pal.bg_well;
        well.foreground_rgb = (!focused && raw.empty() && placeholder[0] != '\0') ? pal.text_muted : pal.text_primary;
        const int inner_w = std::max(4, box.field_w - 2);
        const std::string val =
            (!focused && raw.empty() && placeholder[0] != '\0')
                ? std::string(placeholder)
                : format_dialog_input_value(raw, masked, focused, inner_w);
        std::string padded = val;
        const int pad_cols = std::max(0, inner_w - tuinator::text_display_width(val));
        padded.append(static_cast<std::size_t>(pad_cols), ' ');
        canvas.fill_rect({box.field_x, y, box.field_w, 1}, ' ', well);
        if (focused) {
            tuinator::Style bar;
            bar.foreground_rgb = pal.accent_primary;
            bar.background_rgb = pal.bg_well;
            canvas.draw_text({box.field_x, y}, "▎", bar);
        }
        canvas.draw_text({box.field_x + 2, y}, padded, well);
    };

    draw_field(0, box.username_y,
               create_user_tr(ui_tr("settings", "create_user_dialog.username"), "Username"),
               manage_user_username_, false);
    draw_field(1, box.password_y,
               create_user_tr(ui_tr("settings", "manage_user_dialog.password_optional"), "New password"),
               manage_user_password_, true, "(optional)");
    draw_field(2, box.confirm_y,
               create_user_tr(ui_tr("settings", "create_user_dialog.password_confirm"), "Confirm password"),
               manage_user_password_confirm_, true);

    // Role selector row (field 3)
    {
        const bool focused = (manage_user_field_ == 3);
        tuinator::Style lbl_style;
        lbl_style.foreground_rgb = focused ? pal.text_primary : pal.text_label;
        lbl_style.background_rgb = pal.bg_panel;
        if (focused) {
            tuinator::Style bar;
            bar.foreground_rgb = pal.accent_primary;
            bar.background_rgb = pal.bg_panel;
            canvas.draw_text({box.x + 1, box.role_y}, "▎", bar);
        }
        canvas.draw_text({box.x + 3, box.role_y},
                         clip_dialog_text(create_user_tr(ui_tr("settings", "create_user_dialog.role"), "Role"),
                                          box.label_w - 2),
                         lbl_style);

        const std::string role_val =
            (manage_user_role_ == "admin")
                ? create_user_tr(ui_tr("settings", "create_user_dialog.role_admin"), "Admin")
                : create_user_tr(ui_tr("settings", "create_user_dialog.role_user"), "Chats only");
        tuinator::Style val_style;
        val_style.foreground_rgb = pal.text_primary;
        val_style.background_rgb = focused ? pal.bg_row_focus : pal.bg_panel;
        tuinator::Style chev;
        chev.foreground_rgb = focused ? pal.accent_primary : pal.text_muted;
        chev.background_rgb = val_style.background_rgb;
        if (focused) {
            canvas.draw_text({box.field_x, box.role_y}, "‹ ", chev);
            canvas.draw_text({box.field_x + 2, box.role_y}, role_val, val_style);
            canvas.draw_text({box.field_x + 2 + tuinator::text_display_width(role_val), box.role_y}, " ›", chev);
        } else {
            canvas.draw_text({box.field_x + 2, box.role_y}, role_val, val_style);
        }
    }

    if (!manage_user_error_.empty() && box.error_y < box.hint_y) {
        tuinator::Style err_style;
        err_style.foreground_rgb = pal.semantic_danger_fill;
        err_style.background_rgb = pal.bg_panel;
        canvas.draw_text({box.x + 3, box.error_y}, clip_dialog_text("! " + manage_user_error_, box.w - 6), err_style);
    }

    // 3.4 Spatial Hierarchy: Delete left-aligned; Cancel + Save right-aligned with 2-space gap
    if (box.buttons_y < box.hint_y) {
        const std::string delete_lbl =
            manage_user_confirm_delete_
                ? std::string("Confirm Delete?")
                : create_user_tr(ui_tr("settings", "manage_user_dialog.delete"), "Delete");
        const std::string cancel_lbl = create_user_tr(ui_tr("settings", "create_user_dialog.cancel"), "Cancel");
        const std::string save_lbl = create_user_tr(ui_tr("settings", "manage_user_dialog.save"), "Save");

        const int del_x = box.x + 2;
        const int save_w = settings_ui::pill_width(save_lbl);
        const int cancel_w = settings_ui::pill_width(cancel_lbl);
        const int save_x = box.x + box.w - 2 - save_w;
        const int cancel_x = save_x - 2 - cancel_w;

        const bool del_focus = (manage_user_field_ == 4);
        const bool cancel_focus = (manage_user_field_ == 5);
        const bool save_focus = (manage_user_field_ == 6);

        settings_ui::draw_pill(canvas, del_x, box.buttons_y, delete_lbl,
                               (del_focus || manage_user_confirm_delete_) ? pal.semantic_danger_fill : pal.bg_chip,
                               (del_focus || manage_user_confirm_delete_) ? pal.accent_on_fill : pal.semantic_danger_idle,
                               pal.bg_panel, del_focus || manage_user_confirm_delete_);
        settings_ui::draw_pill(canvas, cancel_x, box.buttons_y, cancel_lbl,
                               cancel_focus ? pal.text_primary : pal.bg_chip,
                               cancel_focus ? pal.accent_on_fill : pal.text_label,
                               pal.bg_panel, cancel_focus);
        settings_ui::draw_pill(canvas, save_x, box.buttons_y, save_lbl,
                               save_focus ? pal.accent_primary : pal.bg_chip,
                               save_focus ? pal.accent_on_fill : pal.accent_primary_tint,
                               pal.bg_panel, save_focus);
    }

    for (int cx = box.x + 1; cx < box.x + box.w - 1; ++cx) {
        canvas.draw_text({cx, box.hint_y - 1}, "─", border);
    }
    canvas.draw_text({box.x, box.hint_y - 1}, "├", border);
    canvas.draw_text({box.x + box.w - 1, box.hint_y - 1}, "┤", border);
    const std::string hint =
        manage_user_confirm_delete_
            ? std::string("Press Enter again to permanently delete · ←/→ or Esc cancel")
            : create_user_tr(ui_tr("settings", "manage_user_dialog.hint"),
                             "Tab/↑↓ field · ←/→ cycle · Enter confirm · Esc cancel");
    tuinator::Style hint_style;
    hint_style.foreground_rgb = manage_user_confirm_delete_ ? pal.semantic_danger_idle : pal.text_muted;
    hint_style.background_rgb = pal.bg_panel;
    canvas.draw_text({box.x + 2, box.hint_y}, clip_dialog_text(hint, box.w - 4), hint_style);
}

bool SettingsModal::handle_manage_user_overlay_event(const tuinator::Event& event) {
    if (!manage_user_open_) {
        return false;
    }
    if (const auto* key = std::get_if<tuinator::KeyPress>(&event)) {
        if (key->key == tuinator::Key::Escape) {
            if (manage_user_confirm_delete_) {
                manage_user_confirm_delete_ = false;
                mark_dirty();
                return true;
            }
            close_manage_user_overlay();
            return true;
        }
        if (key->key == tuinator::Key::Tab || key->key == tuinator::Key::BackTab) {
            manage_user_confirm_delete_ = false;
            const bool back = (key->key == tuinator::Key::BackTab) || key->shift;
            if (back) {
                manage_user_field_ = (manage_user_field_ == 0) ? 6 : (manage_user_field_ - 1);
            } else if (manage_user_field_ == 3) {
                manage_user_field_ = 6; // default button = Save (6)
            } else {
                manage_user_field_ = (manage_user_field_ + 1) % 7;
            }
            mark_dirty();
            return true;
        }
        const bool is_vim_up = (key->ctrl && (key->character == 'k' || key->character == 'p')) ||
                               (manage_user_field_ >= 3 && !key->ctrl && !key->alt && key->character == 'k');
        const bool is_vim_down = (key->ctrl && (key->character == 'j' || key->character == 'n')) ||
                                 (manage_user_field_ >= 3 && !key->ctrl && !key->alt && key->character == 'j');
        if (key->key == tuinator::Key::Up || is_vim_up) {
            manage_user_confirm_delete_ = false;
            manage_user_field_ = (manage_user_field_ >= 4) ? 3 : ((manage_user_field_ + 3) % 4);
            mark_dirty();
            return true;
        }
        if (key->key == tuinator::Key::Down || is_vim_down) {
            manage_user_confirm_delete_ = false;
            manage_user_field_ = (manage_user_field_ == 3) ? 6 : ((manage_user_field_ >= 4) ? 0 : manage_user_field_ + 1);
            mark_dirty();
            return true;
        }
        if (manage_user_field_ >= 4) {
            if (key->key == tuinator::Key::Left || (!key->ctrl && !key->alt && key->character == 'h')) {
                manage_user_confirm_delete_ = false;
                manage_user_field_ = std::max(4, manage_user_field_ - 1);
                mark_dirty();
                return true;
            }
            if (key->key == tuinator::Key::Right || (!key->ctrl && !key->alt && key->character == 'l')) {
                manage_user_confirm_delete_ = false;
                manage_user_field_ = std::min(6, manage_user_field_ + 1);
                mark_dirty();
                return true;
            }
            if (key->key == tuinator::Key::Enter || key->character == ' ') {
                if (manage_user_field_ == 4) {
                    if (!manage_user_confirm_delete_) {
                        manage_user_confirm_delete_ = true;
                        mark_dirty();
                    } else {
                        delete_from_manage_user_overlay();
                    }
                } else if (manage_user_field_ == 5) {
                    manage_user_confirm_delete_ = false;
                    close_manage_user_overlay();
                } else {
                    manage_user_confirm_delete_ = false;
                    submit_manage_user_overlay();
                }
                return true;
            }
            return true;
        }
        if (manage_user_field_ == 3) {
            if (key->key == tuinator::Key::Left || key->key == tuinator::Key::Right || key->character == ' ' ||
                (!key->ctrl && !key->alt && (key->character == 'h' || key->character == 'l'))) {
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
            manage_user_confirm_delete_ = false;
            manage_user_field_ = 0;
        } else if (my == box.password_y) {
            manage_user_confirm_delete_ = false;
            manage_user_field_ = 1;
        } else if (my == box.confirm_y) {
            manage_user_confirm_delete_ = false;
            manage_user_field_ = 2;
        } else if (my == box.role_y) {
            manage_user_confirm_delete_ = false;
            manage_user_field_ = 3;
            if (mx >= box.field_x) {
                manage_user_role_ = (manage_user_role_ == "admin") ? "user" : "admin";
            }
        } else if (my == box.buttons_y) {
            const std::string delete_lbl =
                manage_user_confirm_delete_
                    ? std::string("Confirm Delete?")
                    : create_user_tr(ui_tr("settings", "manage_user_dialog.delete"), "Delete");
            const std::string cancel_lbl = create_user_tr(ui_tr("settings", "create_user_dialog.cancel"), "Cancel");
            const std::string save_lbl = create_user_tr(ui_tr("settings", "manage_user_dialog.save"), "Save");

            const int del_x = box.x + 2;
            const int del_w = settings_ui::pill_width(delete_lbl);
            const int save_w = settings_ui::pill_width(save_lbl);
            const int cancel_w = settings_ui::pill_width(cancel_lbl);
            const int save_x = box.x + box.w - 2 - save_w;
            const int cancel_x = save_x - 2 - cancel_w;

            if (mx >= save_x && mx < save_x + save_w) {
                manage_user_confirm_delete_ = false;
                submit_manage_user_overlay();
                return true;
            }
            if (mx >= del_x && mx < del_x + del_w) {
                if (!manage_user_confirm_delete_) {
                    manage_user_field_ = 4;
                    manage_user_confirm_delete_ = true;
                    mark_dirty();
                } else {
                    delete_from_manage_user_overlay();
                }
                return true;
            }
            if (mx >= cancel_x && mx < cancel_x + cancel_w) {
                manage_user_confirm_delete_ = false;
                close_manage_user_overlay();
                return true;
            }
        }
        mark_dirty();
        return true;
    }
    return true;
}
