#include "external_editor.hpp"
#include "settings_modal.hpp"
#include "settings_look_preview.hpp"
#include "settings_visual_tokens.hpp"

#include "ui_chat_spacing.hpp"
#include "ui_navigation.hpp"

#include "ui_locale.hpp"
#include "ui_theme.hpp"

#include <libtaiji.h>

#include <algorithm>
#include <cctype>
#include <cstdlib>
#include <filesystem>
#include <vector>
#include <cmath>
#include <iomanip>
#include <sstream>

namespace {

std::string settings_section_label(const char* key, const std::string& fallback) {
    const std::string translated = ui_tr("settings", std::string("sections.") + key);
    return translated.empty() ? fallback : translated;
}

std::string lower_ascii(std::string s) {
    for (char& ch : s) {
        ch = static_cast<char>(std::tolower(static_cast<unsigned char>(ch)));
    }
    return s;
}

std::string repo_preset_label(const std::string& raw) {
    if (raw == "read_only") {
        return "Read-Only";
    }
    if (raw == "full") {
        return "Full/Shell";
    }
    return "Read+Edit";
}

std::string repo_preset_short_badge(const std::string& raw) {
    if (raw == "read_only") {
        return "RO";
    }
    if (raw == "full") {
        return "SH";
    }
    return "RW";
}

std::string abbreviate_home_path(const std::string& path) {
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

std::string middle_ellipsize(const std::string& text, int max_cols) {
    if (max_cols <= 0 || text.empty()) {
        return {};
    }
    if (tuinator::text_display_width(text) <= max_cols) {
        return text;
    }
    if (max_cols <= 3) {
        return "…";
    }
    const std::size_t slash = text.find_last_of("/\\");
    if (slash != std::string::npos && slash + 1 < text.size()) {
        const std::string tail = text.substr(slash); // includes leading '/'
        const int tail_w = tuinator::text_display_width(tail);
        if (tail_w + 2 < max_cols) {
            const int head_budget = max_cols - tail_w - 1;
            const std::size_t head_bytes = tuinator::text_byte_length_for_width(text, head_budget);
            return text.substr(0, head_bytes) + "…" + tail;
        }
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

void refresh_repo_fs_flags(SettingsModal::Draft::RepoEntry& repo) {
    if (repo.path.empty()) {
        repo.exists = false;
        repo.is_git = false;
        return;
    }
    std::error_code ec;
    const std::filesystem::path p(repo.path);
    repo.exists = std::filesystem::exists(p, ec) && !ec && std::filesystem::is_directory(p, ec) && !ec;
    if (repo.exists) {
        std::error_code git_ec;
        repo.is_git = std::filesystem::exists(p / ".git", git_ec) && !git_ec;
    } else {
        repo.is_git = false;
    }
}

std::string unique_repo_alias(const std::vector<SettingsModal::Draft::RepoEntry>& repos, const std::string& raw,
                              int self_index) {
    std::string base = raw;
    while (!base.empty() && std::isspace(static_cast<unsigned char>(base.front()))) {
        base.erase(base.begin());
    }
    while (!base.empty() && std::isspace(static_cast<unsigned char>(base.back()))) {
        base.pop_back();
    }
    if (base.empty()) {
        base = "repo";
    }
    auto taken = [&](const std::string& candidate) {
        const std::string low = lower_ascii(candidate);
        for (int i = 0; i < static_cast<int>(repos.size()); ++i) {
            if (i == self_index) {
                continue;
            }
            if (lower_ascii(repos[static_cast<std::size_t>(i)].name) == low) {
                return true;
            }
        }
        return false;
    };
    if (!taken(base)) {
        return base;
    }
    for (int n = 2;; ++n) {
        const std::string cand = base + "-" + std::to_string(n);
        if (!taken(cand)) {
            return cand;
        }
    }
}

int permission_rule_index(const std::string& key) {
    const std::string prefix = "permission_rule:";
    if (key.compare(0, prefix.size(), prefix) != 0) {
        return -1;
    }
    try {
        return std::stoi(key.substr(prefix.size()));
    } catch (...) {
        return -1;
    }
}

std::string next_permission_effect(const std::string& effect, int direction) {
    const char* order[] = {"ask", "allow", "deny"};
    int index = 0;
    for (int i = 0; i < 3; ++i) {
        if (effect == order[i]) {
            index = i;
        }
    }
    index = (index + (direction < 0 ? 2 : 1)) % 3;
    return order[index];
}

bool baseline_allow_tool(const std::string& name) {
    static const char* names[] = {
        "list_dir", "glob_search", "workspace_find", "grep", "read_file", "go_symbol_intel",
        "file_outline", "git_inspect", "read_lints", "search_conversations", "await", "todo_plan",
    };
    for (const char* known : names) {
        if (name == known) {
            return true;
        }
    }
    return false;
}

std::string tool_star_effect(const SettingsModal::Draft& draft, const std::string& tool) {
    std::string effect = baseline_allow_tool(tool) ? "allow" : "ask";
    for (const auto& rule : draft.permissions) {
        const bool action_match = rule.action == tool || rule.action == "*";
        const bool resource_match = rule.resource.empty() || rule.resource == "*";
        if (action_match && resource_match && !rule.effect.empty()) {
            effect = rule.effect;
        }
    }
    return effect;
}

bool repo_tool_globally_denied(const SettingsModal::Draft& draft, const std::string& tool) {
    if (std::find(draft.builtin_tools_deny.begin(), draft.builtin_tools_deny.end(), tool) !=
        draft.builtin_tools_deny.end()) {
        return true;
    }
    const auto proj_it = draft.project_builtin_tool_policy.find(tool);
    if (proj_it != draft.project_builtin_tool_policy.end()) {
        return proj_it->second == "deny";
    }
    return tool_star_effect(draft, tool) == "deny";
}

std::vector<std::string> blocked_tools_for_repo_preset(const SettingsModal::Draft& draft,
                                                       const std::string& preset) {
    std::vector<std::string> blocked;
    auto check = [&](const char* tool) {
        if (repo_tool_globally_denied(draft, tool)) {
            blocked.emplace_back(tool);
        }
    };
    if (preset == "read_only") {
        check("read_file");
        return blocked;
    }
    check("write_file");
    check("edit_file");
    check("batch_edit");
    check("manage_file");
    if (preset == "full") {
        check("shell");
        check("run_tests");
        check("verify");
        check("bg_process");
    }
    return blocked;
}

std::string repo_preset_display_label(const SettingsModal::Draft& draft, const std::string& preset) {
    std::string label = repo_preset_label(preset);
    if (!blocked_tools_for_repo_preset(draft, preset).empty()) {
        label += " (blocked by Tools)";
    }
    return label;
}

std::string join_tool_names(const std::vector<std::string>& names) {
    std::string out;
    for (std::size_t i = 0; i < names.size(); ++i) {
        if (i > 0) {
            out += ", ";
        }
        out += names[i];
    }
    return out;
}

std::string tool_extra_rules(const SettingsModal::Draft& draft, const std::string& tool) {
    std::string out;
    for (const auto& rule : draft.permissions) {
        if (rule.action != tool || rule.resource.empty() || rule.resource == "*") {
            continue;
        }
        if (!out.empty()) {
            out += ", ";
        }
        out += rule.resource + "=" + rule.effect;
    }
    return out;
}

void set_tool_star_effect(SettingsModal::Draft& draft, const std::string& tool, const std::string& effect) {
    std::vector<SettingsModal::Draft::PermissionRule> next;
    next.reserve(draft.permissions.size() + 1);
    for (const auto& rule : draft.permissions) {
        if (rule.action == tool && (rule.resource.empty() || rule.resource == "*")) {
            continue;
        }
        next.push_back(rule);
    }
    SettingsModal::Draft::PermissionRule rule;
    rule.action = tool;
    rule.resource = "*";
    rule.effect = effect;
    next.push_back(rule);
    draft.permissions = std::move(next);
    auto& deny = draft.builtin_tools_deny;
    const auto it = std::find(deny.begin(), deny.end(), tool);
    if (effect == "deny") {
        if (it == deny.end()) {
            deny.push_back(tool);
            std::sort(deny.begin(), deny.end());
        }
    } else if (it != deny.end()) {
        deny.erase(it);
    }
}

void set_tool_extra_rules(SettingsModal::Draft& draft, const std::string& tool, const std::string& text) {
    std::vector<SettingsModal::Draft::PermissionRule> next;
    for (const auto& rule : draft.permissions) {
        if (rule.action == tool && !rule.resource.empty() && rule.resource != "*") {
            continue;
        }
        next.push_back(rule);
    }
    std::size_t i = 0;
    while (i < text.size()) {
        while (i < text.size() && (text[i] == ' ' || text[i] == ',')) {
            ++i;
        }
        if (i >= text.size()) {
            break;
        }
        const std::size_t end = text.find(',', i);
        std::string piece = text.substr(i, end == std::string::npos ? std::string::npos : end - i);
        i = end == std::string::npos ? text.size() : end + 1;
        while (!piece.empty() && piece.front() == ' ') {
            piece.erase(piece.begin());
        }
        while (!piece.empty() && piece.back() == ' ') {
            piece.pop_back();
        }
        if (piece.empty()) {
            continue;
        }
        SettingsModal::Draft::PermissionRule rule;
        rule.action = tool;
        const std::size_t eq = piece.rfind('=');
        if (eq == std::string::npos) {
            rule.resource = piece;
            rule.effect = "deny";
        } else {
            rule.resource = piece.substr(0, eq);
            while (!rule.resource.empty() && rule.resource.back() == ' ') {
                rule.resource.pop_back();
            }
            rule.effect = piece.substr(eq + 1);
            while (!rule.effect.empty() && rule.effect.front() == ' ') {
                rule.effect.erase(rule.effect.begin());
            }
            if (rule.effect != "allow" && rule.effect != "ask" && rule.effect != "deny") {
                rule.effect = "deny";
            }
        }
        if (!rule.resource.empty()) {
            next.push_back(rule);
        }
    }
    draft.permissions = std::move(next);
}

std::string settings_empty_label(const char* key, const std::string& fallback) {
    const std::string translated = ui_tr("settings", std::string("empty.") + key);
    return translated.empty() ? fallback : translated;
}

std::string settings_value_label(const char* key, const std::string& fallback) {
    const std::string translated = ui_tr("settings", std::string("values.") + key);
    return translated.empty() ? fallback : translated;
}

std::string tool_expand_sections_id(bool show_parameters, bool show_result) {
    if (show_parameters && show_result) {
        return "both";
    }
    if (show_parameters) {
        return "parameters_only";
    }
    if (show_result) {
        return "response_only";
    }
    return "none";
}

void apply_tool_expand_sections_id(const std::string& section, SettingsModal::Draft& draft) {
    if (section == "parameters_only") {
        draft.tool_expand_show_parameters = true;
        draft.tool_expand_show_result = false;
    } else if (section == "response_only") {
        draft.tool_expand_show_parameters = false;
        draft.tool_expand_show_result = true;
    } else if (section == "none") {
        draft.tool_expand_show_parameters = false;
        draft.tool_expand_show_result = false;
    } else {
        draft.tool_expand_show_parameters = true;
        draft.tool_expand_show_result = true;
    }
}

std::string clip(std::string text, int max_cols) {
    if (max_cols <= 0 || text.empty()) {
        return {};
    }
    if (tuinator::text_display_width(text) <= max_cols) {
        return text;
    }
    if (max_cols <= 1) {
        return "…";
    }
    const std::size_t bytes = tuinator::text_byte_length_for_width(text, max_cols - 1);
    if (bytes == 0) {
        return "…";
    }
    return text.substr(0, bytes) + "…";
}

std::string format_float(double value) {
    std::ostringstream out;
    out << std::fixed << std::setprecision(1) << value;
    std::string s = out.str();
    while (s.size() > 1 && s.back() == '0' && s[s.size() - 2] != '.') {
        s.pop_back();
    }
    if (!s.empty() && s.back() == '.') {
        s.pop_back();
    }
    return s;
}

std::string settings_bool_label(bool on) {
    return ui_settings_option("bool", on ? "on" : "off", on ? "on" : "off");
}

std::string settings_message_style_label(const std::string& style) {
    std::string key = style;
    if (key == "messenger") {
        key = "chat";
    }
    if (key.empty()) {
        key = "plain";
    }
    return ui_settings_option("message_style", key, style.empty() ? "plain" : style);
}

std::string settings_message_align_label(const std::string& align) {
    const std::string key = align.empty() ? "auto" : align;
    return ui_settings_option("message_align", key, key);
}

std::string settings_cot_label(const std::string& mode) {
    const std::string key = mode.empty() ? "off" : mode;
    return ui_settings_option("chain_of_thought", key, key);
}

std::string settings_stt_language_label(const std::string& code) {
    if (code == "auto" || code.empty()) {
        return ui_settings_option("stt_language", "auto", "auto");
    }
    const std::string name = ui_tr("common", "locale_names." + code);
    return name.empty() ? code : name;
}

std::string settings_presentation_label(const std::string& mode_id) {
    if (mode_id.empty()) {
        return {};
    }
    return ui_settings_option("presentation", mode_id, mode_id);
}

std::string settings_template_label(const SettingsModal::Draft& draft, const std::string& template_id) {
    for (const SettingsModal::TemplateOption& option : draft.templates) {
        if (option.id == template_id && !option.name.empty()) {
            return option.name;
        }
    }
    return template_id;
}

std::string join_settings_options(const std::string& group, const std::vector<const char*>& ids) {
    const std::string sep = settings_value_label("enum_sep", ", ");
    std::string out;
    for (const char* id : ids) {
        if (id == nullptr || *id == '\0') {
            continue;
        }
        if (!out.empty()) {
            out += sep;
        }
        out += ui_settings_option(group, id, id);
    }
    return out;
}

std::string apply_settings_hint_placeholders(std::string hint) {
    if (hint.empty()) {
        return hint;
    }
    if (hint.find("{examples}") != std::string::npos) {
        hint = ui_format(hint, "examples",
                         join_settings_options("message_style", {"chat", "cornered", "block", "header"}));
    }
    if (hint.find("{modes}") != std::string::npos) {
        hint = ui_format(hint, "modes", join_settings_options("chain_of_thought", {"off", "prompt", "full"}));
    }
    if (hint.find("{auto}") != std::string::npos) {
        hint = ui_format(hint, "auto", ui_settings_option("message_align", "auto", "auto"));
    }
    if (hint.find("{auto_lang}") != std::string::npos) {
        hint = ui_format(hint, "auto_lang", ui_settings_option("stt_language", "auto", "auto"));
    }
    if (hint.find("{on}") != std::string::npos) {
        hint = ui_format(hint, "on", ui_settings_option("bool", "on", "on"));
    }
    if (hint.find("{off}") != std::string::npos) {
        hint = ui_format(hint, "off", ui_settings_option("bool", "off", "off"));
    }
    return hint;
}

struct PercentBarLayout {
    int bar_x = 0;
    int bar_w = 0;
    int pct_x = 0;
};

PercentBarLayout percent_bar_layout(int value_x, int value_w, int pct) {
    PercentBarLayout out;
    const std::string pct_text = std::to_string(pct) + "%";
    const int pct_w = tuinator::text_display_width(pct_text);
    const int gap = 1;
    out.bar_x = value_x;
    out.bar_w = std::max(12, value_w - pct_w - gap);
    out.pct_x = value_x + out.bar_w + gap;
    return out;
}

int percent_bar_value_from_x(int click_x, const PercentBarLayout& layout, int int_min, int int_max) {
    if (layout.bar_w <= 0) {
        return int_min;
    }
    const int rel = std::clamp(click_x - layout.bar_x, 0, layout.bar_w - 1);
    const int span = std::max(1, int_max - int_min);
    const int raw = int_min + rel * span / std::max(1, layout.bar_w - 1);
    const int step = 5;
    const int snapped = int_min + ((raw - int_min + step / 2) / step) * step;
    return std::clamp(snapped, int_min, int_max);
}

std::string normalize_metrics(const std::string& preset) {
    if (preset == "minimal" || preset == "tokens") {
        return "compact";
    }
    if (preset == "verbose") {
        return "dev";
    }
    if (preset == "compact" || preset == "agent_model_time" || preset == "dev" || preset == "off") {
        return preset;
    }
    return "dev";
}

} // namespace

void SettingsModal::capture_saved_snapshot() {
    saved_snapshot_ = build_apply_json();
    dirty_ = false;
}

void SettingsModal::note_dirty() {
    dirty_ = !saved_snapshot_.empty() && build_apply_json() != saved_snapshot_;
    mark_dirty();
}

bool SettingsModal::is_dirty() const {
    return dirty_;
}

void SettingsModal::reload_from_backend() {
    if (handle_ == 0) {
        return;
    }
    std::string req_scope = "chat";
    if (!chat_only_) {
        switch (surface_) {
            case Surface::Personal:
                req_scope = "user";
                break;
            case Surface::Project:
                req_scope = "project";
                break;
            case Surface::Admin:
                req_scope = "system";
                break;
            case Surface::Chat:
            default:
                req_scope = "chat";
                break;
        }
    }
    std::vector<char> scope_buf(req_scope.begin(), req_scope.end());
    scope_buf.push_back('\0');
    char* raw = taiji_settings_get(handle_, scope_buf.data());
    if (raw == nullptr) {
        return;
    }
    const std::string json = raw;
    std::free(raw);
    settings_parse_draft(json, draft_);
    draft_.turn_metrics_preset = normalize_metrics(draft_.turn_metrics_preset);
    if (chat_only_) {
        draft_.scope = "chat";
    }
    ui_set_locale(draft_.ui_locale);
    refresh_model_catalog_hints();
    reload_sources_from_backend();
    reload_artifacts_from_backend();
    rebuild_rows();
}

void SettingsModal::reload_artifacts_from_backend() {
    if (handle_ == 0 || (surface_ != Surface::Project && surface_ != Surface::Personal)) {
        return;
    }
    char* raw = taiji_artifacts_list(handle_);
    if (raw == nullptr) {
        artifacts_ = {};
        return;
    }
    const std::string json(raw);
    std::free(raw);
    artifacts_ = taiji::artifacts_ui::parse_artifacts_list_json(json);
    if (expanded_artifact_ >= static_cast<int>(artifacts_.artifacts.size())) {
        expanded_artifact_ = -1;
    }
    confirm_remove_artifact_ = -1;
}

void SettingsModal::set_artifacts_snapshot_for_test(const std::string& json) {
    artifacts_ = taiji::artifacts_ui::parse_artifacts_list_json(json);
    expanded_artifact_ = -1;
    confirm_remove_artifact_ = -1;
    rebuild_rows();
    mark_dirty();
}

void SettingsModal::reload_sources_from_backend() {
    if (handle_ == 0 || (surface_ != Surface::Project && surface_ != Surface::Personal)) {
        return;
    }
    const char* scope = (surface_ == Surface::Personal) ? "global" : "project";
    char* raw = taiji_sources_list_scope(handle_, const_cast<char*>(scope));
    if (raw == nullptr) {
        sources_ = {};
        return;
    }
    const std::string json(raw);
    std::free(raw);
    sources_ = taiji::sources_ui::parse_sources_list_json(json);
    if (expanded_source_ >= static_cast<int>(sources_.sources.size())) {
        expanded_source_ = -1;
    }
    if (expanded_project_pack_ >= static_cast<int>(sources_.project_packs.size())) {
        expanded_project_pack_ = -1;
    }
    if (expanded_global_pack_ >= static_cast<int>(sources_.global_packs.size())) {
        expanded_global_pack_ = -1;
    }
    confirm_remove_source_ = -1;
}

void SettingsModal::set_sources_snapshot_for_test(const std::string& json) {
    sources_ = taiji::sources_ui::parse_sources_list_json(json);
    expanded_source_ = -1;
    expanded_project_pack_ = -1;
    expanded_global_pack_ = -1;
    confirm_remove_source_ = -1;
    rebuild_rows();
    mark_dirty();
}

void SettingsModal::init_text_preview_overlay_callback() {
    text_preview_overlay_.set_on_edit([this](const taiji::ui::TextPreviewData& data) {
        edit_from_text_preview(data);
    });
    text_preview_overlay_.set_on_promote([this](const taiji::ui::TextPreviewData& data) {
        if (data.promote_id.empty() || handle_ == 0) {
            return;
        }
        char mode_buf[] = "idx";
        char* err = nullptr;
        char* raw = taiji_artifact_promote_to_source(handle_, const_cast<char*>(data.promote_id.c_str()), mode_buf, &err);
        if (raw != nullptr) {
            std::free(raw);
        }
        if (err != nullptr) {
            inline_error_ = err;
            std::free(err);
        } else {
            inline_error_.clear();
            reload_sources_from_backend();
            if (on_sources_changed_) {
                on_sources_changed_();
            }
            if (on_artifacts_changed_) {
                on_artifacts_changed_();
            }
        }
        mark_dirty();
    });
}

void SettingsModal::open_text_preview_for_artifact(int artifact_index) {
    if (artifact_index < 0 || artifact_index >= static_cast<int>(artifacts_.artifacts.size())) {
        return;
    }
    const auto& art = artifacts_.artifacts[static_cast<std::size_t>(artifact_index)];
    if (art.is_binary_media()) {
        if (!taiji::external_editor::open_external_file(art.abs_path)) {
            inline_error_ = "Failed to open " + art.abs_path;
        }
        mark_dirty();
        return;
    }
    init_text_preview_overlay_callback();
    if (handle_ == 0) {
        taiji::ui::TextPreviewData data;
        data.title = art.title;
        data.abs_path = art.abs_path;
        data.meta = art.kind + " · v" + std::to_string(art.version);
        data.content = "(preview unavailable offline)";
        data.read_only = false;
        data.can_promote = true;
        data.promote_id = art.id;
        data.reload_kind = "artifact";
        data.reload_id = art.id;
        text_preview_overlay_.open(std::move(data));
        mark_dirty();
        return;
    }
    char* err = nullptr;
    char* raw = taiji_artifact_read_preview(handle_, const_cast<char*>(art.id.c_str()), &err);
    if (err != nullptr) {
        inline_error_ = err;
        std::free(err);
        if (raw != nullptr) {
            std::free(raw);
        }
        mark_dirty();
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
    data.reload_kind = "artifact";
    data.reload_id = art.id;
    data.can_promote = art.is_text();
    data.promote_id = art.id;
    text_preview_overlay_.open(std::move(data));
    mark_dirty();
}

bool SettingsModal::is_artifact_promoted(const taiji::artifacts_ui::ArtifactItem& art) const {
    if (art.abs_path.empty()) {
        return false;
    }
    const std::string target = std::filesystem::path(art.abs_path).lexically_normal().string();
    for (const auto& src : sources_.sources) {
        if (src.origin_path.empty()) {
            continue;
        }
        if (std::filesystem::path(src.origin_path).lexically_normal().string() == target) {
            return true;
        }
    }
    return false;
}

std::vector<std::string> SettingsModal::artifact_action_labels(int artifact_index) const {
    std::vector<std::string> labels;
    if (artifact_index < 0 || artifact_index >= static_cast<int>(artifacts_.artifacts.size())) {
        return labels;
    }
    const auto& art = artifacts_.artifacts[static_cast<std::size_t>(artifact_index)];
    labels.push_back(art.is_binary_media() ? "Open Externally" : "Preview");
    if (art.is_text()) {
        labels.push_back(is_artifact_promoted(art) ? "Promoted" : "Promote to Source");
    }
    labels.push_back((confirm_remove_artifact_ == artifact_index) ? "Confirm Remove?" : "Remove Artifact");
    return labels;
}

std::vector<std::string> SettingsModal::source_action_labels(int source_index) const {
    std::vector<std::string> labels;
    if (source_index < 0 || source_index >= static_cast<int>(sources_.sources.size())) {
        return labels;
    }
    const auto& src = sources_.sources[static_cast<std::size_t>(source_index)];
    if (!src.is_error()) {
        labels.push_back("Preview");
    }
    labels.push_back("Reindex");
    labels.push_back((confirm_remove_source_ == source_index) ? "Confirm Remove?" : "Remove Source");
    return labels;
}

void SettingsModal::run_artifact_action(int artifact_index, int slot_index) {
    if (artifact_index < 0 || artifact_index >= static_cast<int>(artifacts_.artifacts.size())) {
        return;
    }
    const auto& art = artifacts_.artifacts[static_cast<std::size_t>(artifact_index)];
    const int remove_slot = art.is_text() ? 2 : 1;
    if (slot_index == 0) {
        confirm_remove_artifact_ = -1;
        open_text_preview_for_artifact(artifact_index);
        return;
    }
    if (art.is_text() && slot_index == 1) {
        confirm_remove_artifact_ = -1;
        if (is_artifact_promoted(art)) {
            inline_error_ = "Artifact is already in Sources.";
            mark_dirty();
            return;
        }
        promote_artifact_from_settings(artifact_index);
        return;
    }
    if (slot_index == remove_slot) {
        if (confirm_remove_artifact_ != artifact_index) {
            confirm_remove_artifact_ = artifact_index;
            rebuild_rows();
            mark_dirty();
            return;
        }
        const int removed = artifact_index;
        const std::string remove_id = art.id;
        confirm_remove_artifact_ = -1;
        artifact_action_index_ = 0;
        if (handle_ != 0) {
            char* err = nullptr;
            taiji_artifact_remove(handle_, const_cast<char*>(remove_id.c_str()), &err);
            if (err != nullptr) {
                inline_error_ = err;
                std::free(err);
            }
            reload_artifacts_from_backend();
        } else {
            artifacts_.artifacts.erase(artifacts_.artifacts.begin() + removed);
        }
        if (expanded_artifact_ == removed) {
            expanded_artifact_ = -1;
        } else if (expanded_artifact_ > removed) {
            --expanded_artifact_;
        }
        if (on_artifacts_changed_) {
            on_artifacts_changed_();
        }
        rebuild_rows();
        selected_row_ = first_interactive_row();
        mark_dirty();
    }
}

void SettingsModal::run_source_action(int source_index, int slot_index) {
    if (source_index < 0 || source_index >= static_cast<int>(sources_.sources.size())) {
        return;
    }
    const auto& src = sources_.sources[static_cast<std::size_t>(source_index)];
    const bool has_preview = !src.is_error();
    const int reindex_slot = has_preview ? 1 : 0;
    const int remove_slot = has_preview ? 2 : 1;
    if (has_preview && slot_index == 0) {
        confirm_remove_source_ = -1;
        open_text_preview_for_source(source_index);
        return;
    }
    if (slot_index == reindex_slot) {
        confirm_remove_source_ = -1;
        if (handle_ != 0) {
            char* err = nullptr;
            const char* scope = (surface_ == Surface::Personal) ? "global" : "project";
            char* res = taiji_source_reindex_scope(handle_, const_cast<char*>(scope),
                                                   const_cast<char*>(src.id.c_str()), &err);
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
    if (slot_index == remove_slot) {
        if (confirm_remove_source_ != source_index) {
            confirm_remove_source_ = source_index;
            rebuild_rows();
            mark_dirty();
            return;
        }
        const int removed = source_index;
        const std::string remove_id = src.id;
        confirm_remove_source_ = -1;
        source_action_index_ = 0;
        if (handle_ != 0) {
            char* err = nullptr;
            const char* scope = (surface_ == Surface::Personal) ? "global" : "project";
            taiji_source_remove_scope(handle_, const_cast<char*>(scope),
                                      const_cast<char*>(remove_id.c_str()), &err);
            if (err != nullptr) {
                inline_error_ = err;
                std::free(err);
            }
            reload_sources_from_backend();
        } else {
            sources_.sources.erase(sources_.sources.begin() + removed);
        }
        if (expanded_source_ == removed) {
            expanded_source_ = -1;
        } else if (expanded_source_ > removed) {
            --expanded_source_;
        }
        if (on_sources_changed_) {
            on_sources_changed_();
        }
        rebuild_rows();
        selected_row_ = first_interactive_row();
        mark_dirty();
    }
}

void SettingsModal::promote_artifact_from_settings(int artifact_index) {
    if (artifact_index < 0 || artifact_index >= static_cast<int>(artifacts_.artifacts.size())) {
        return;
    }
    const auto& art = artifacts_.artifacts[static_cast<std::size_t>(artifact_index)];
    if (art.is_binary_media()) {
        inline_error_ = "Only text artifacts can be promoted to Sources.";
        mark_dirty();
        return;
    }
    if (is_artifact_promoted(art)) {
        inline_error_ = "Artifact is already in Sources.";
        mark_dirty();
        return;
    }
    if (handle_ == 0) {
        inline_error_.clear();
        mark_dirty();
        return;
    }
    char mode_buf[] = "idx";
    char* err = nullptr;
    char* raw = taiji_artifact_promote_to_source(handle_, const_cast<char*>(art.id.c_str()), mode_buf, &err);
    if (raw != nullptr) {
        std::free(raw);
    }
    if (err != nullptr) {
        inline_error_ = err;
        std::free(err);
    } else {
        inline_error_.clear();
        reload_sources_from_backend();
        if (on_sources_changed_) {
            on_sources_changed_();
        }
        if (on_artifacts_changed_) {
            on_artifacts_changed_();
        }
        rebuild_rows();
    }
    mark_dirty();
}

void SettingsModal::open_text_preview_for_source(int source_index) {
    if (source_index < 0 || source_index >= static_cast<int>(sources_.sources.size())) {
        return;
    }
    const auto& src = sources_.sources[static_cast<std::size_t>(source_index)];
    init_text_preview_overlay_callback();
    if (handle_ == 0) {
        taiji::ui::TextPreviewData data;
        data.title = src.title.empty() ? src.id : src.title;
        data.abs_path = src.origin_path.empty() ? src.file_path : src.origin_path;
        data.meta = src.kind + " · " + std::to_string(src.line_count) + " lines";
        data.read_only = (src.kind == "pdf");
        data.content = "(preview requires active backend handle)";
        data.reload_kind = "source";
        data.reload_id = src.id;
        text_preview_overlay_.open(std::move(data));
        mark_dirty();
        return;
    }
    char* err = nullptr;
    const char* p_kind = (surface_ == Surface::Personal) ? "global_source" : "source";
    char* raw = taiji_read_text_preview(handle_, const_cast<char*>(p_kind), const_cast<char*>(src.id.c_str()), &err);
    if (raw == nullptr) {
        inline_error_ = (err != nullptr) ? std::string(err) : "Failed to preview source.";
        if (err != nullptr) {
            std::free(err);
        }
        mark_dirty();
        return;
    }
    const std::string json(raw);
    std::free(raw);
    if (err != nullptr) {
        std::free(err);
    }
    const auto p = taiji::sources_ui::parse_text_preview_json(json);
    taiji::ui::TextPreviewData data;
    data.title = p.title.empty() ? src.title : p.title;
    data.abs_path = p.abs_path;
    data.meta = p.meta;
    data.content = p.content;
    data.read_only = p.read_only;
    data.truncated = p.truncated;
    data.reload_kind = "source";
    data.reload_id = src.id;
    text_preview_overlay_.open(std::move(data));
    inline_error_.clear();
    mark_dirty();
}

void SettingsModal::open_text_preview_for_pack_node(bool is_project, int pack_index, int node_index) {
    const auto& list = is_project ? sources_.project_packs : sources_.global_packs;
    if (pack_index < 0 || pack_index >= static_cast<int>(list.size())) {
        return;
    }
    const auto& pack = list[static_cast<std::size_t>(pack_index)];
    if (node_index < 0 || node_index >= static_cast<int>(pack.nodes.size())) {
        return;
    }
    const auto& node = pack.nodes[static_cast<std::size_t>(node_index)];
    init_text_preview_overlay_callback();
    if (handle_ == 0) {
        taiji::ui::TextPreviewData data;
        data.title = node.name;
        data.abs_path = node.abs_path;
        data.meta = taiji::sources_ui::injection_short_badge(node.injection) + " · " +
                    taiji::sources_ui::format_node_size(node.token_estimate, node.char_count);
        data.read_only = node.read_only || pack.read_only;
        data.content = "(preview requires active backend handle)";
        data.reload_kind = "pack";
        data.reload_id = node.abs_path;
        text_preview_overlay_.open(std::move(data));
        mark_dirty();
        return;
    }
    char* err = nullptr;
    char* raw = taiji_read_text_preview(handle_, const_cast<char*>("pack"), const_cast<char*>(node.abs_path.c_str()), &err);
    if (raw == nullptr) {
        inline_error_ = (err != nullptr) ? std::string(err) : "Failed to preview pack node.";
        if (err != nullptr) {
            std::free(err);
        }
        mark_dirty();
        return;
    }
    const std::string json(raw);
    std::free(raw);
    if (err != nullptr) {
        std::free(err);
    }
    const auto p = taiji::sources_ui::parse_text_preview_json(json);
    taiji::ui::TextPreviewData data;
    data.title = p.title.empty() ? node.name : p.title;
    data.abs_path = p.abs_path.empty() ? node.abs_path : p.abs_path;
    data.meta = p.meta;
    data.content = p.content;
    data.read_only = p.read_only || node.read_only || pack.read_only;
    data.truncated = p.truncated;
    data.reload_kind = "pack";
    data.reload_id = data.abs_path;
    text_preview_overlay_.open(std::move(data));
    inline_error_.clear();
    mark_dirty();
}

void SettingsModal::edit_pack_node_in_editor(bool is_project, int pack_index, int node_index) {
    const auto& list = is_project ? sources_.project_packs : sources_.global_packs;
    if (pack_index < 0 || pack_index >= static_cast<int>(list.size())) {
        return;
    }
    const auto& pack = list[static_cast<std::size_t>(pack_index)];
    if (node_index < 0 || node_index >= static_cast<int>(pack.nodes.size())) {
        return;
    }
    const auto& node = pack.nodes[static_cast<std::size_t>(node_index)];
    if (node.read_only || pack.read_only || node.abs_path.empty()) {
        inline_error_ = "Pack node is read-only.";
        mark_dirty();
        return;
    }
    open_in_tui_editor(node.abs_path, node.name, "pack", node.abs_path);
}

void SettingsModal::edit_from_text_preview(const taiji::ui::TextPreviewData& data) {
    if (data.read_only || data.abs_path.empty()) {
        return;
    }
    text_preview_overlay_.close();
    const std::string kind = data.reload_kind.empty() ? "pack" : data.reload_kind;
    const std::string id = data.reload_id.empty() ? data.abs_path : data.reload_id;
    open_in_tui_editor(data.abs_path, data.title, kind, id);
}

void SettingsModal::open_sources_add_for_project() {
    surface_ = Surface::Project;
    category_ = Category::Sources;
    focus_nav_ = false;
    reload_sources_from_backend();
    rebuild_rows();
    selected_row_ = first_interactive_row();
    open_source_add_fuzzy();
}

void SettingsModal::persist_global_packs_opt_in() {
    if (handle_ == 0) {
        return;
    }
    const std::string payload = taiji::sources_ui::build_global_packs_json(sources_.global_packs);
    char* err = nullptr;
    const int ok = taiji_project_set_global_packs(handle_, const_cast<char*>(payload.c_str()), &err);
    if (ok == 0) {
        if (err != nullptr) {
            inline_error_ = err;
            std::free(err);
        }
        return;
    }
    if (err != nullptr) {
        std::free(err);
    }
    sources_.global_packs_opt_in_explicit = true;
}

void SettingsModal::apply_draft_to_backend() {
    if (handle_ == 0) {
        return;
    }
    const std::string json = build_apply_json();
    std::vector<char> buf(json.begin(), json.end());
    buf.push_back('\0');
    taiji_settings_apply(handle_, buf.data());
    capture_saved_snapshot();
}

void SettingsModal::persist_chat_ui_theme(const std::string& theme_id) {
    if (handle_ == 0 || theme_id.empty()) {
        return;
    }
    reload_from_backend();
    draft_.ui_theme = theme_id;
    apply_draft_to_backend();
}

void SettingsModal::open() {
    open_surface(Surface::Personal);
}

void SettingsModal::open_surface(Surface surface) {
    open_ = true;
    chat_only_ = false;
    focus_nav_ = true;
    nav_selected_section_row_ = -1;
    nav_expanded_category_ = -1;
    selected_row_ = 0;
    content_scroll_ = 0;
    percent_bar_drag_row_ = -1;
    hover_row_ = -1;
    pointer_valid_ = false;
    editing_text_ = false;
    recording_keybind_ = false;
    recording_keybind_target_.clear();
    inline_error_.clear();
    expanded_repo_ = -1;
    confirm_remove_repo_ = -1;
    expanded_source_ = -1;
    confirm_remove_source_ = -1;
    confirm_discard_ = false;
    surface_ = surface;
    switch (surface_) {
        case Surface::Personal:
            draft_.scope = "user";
            category_ = Category::General;
            break;
        case Surface::Project:
            draft_.scope = "project";
            category_ = Category::Model;
            break;
        case Surface::Chat:
            draft_.scope = "chat";
            category_ = Category::General;
            break;
        case Surface::Admin:
            draft_.scope = "system";
            category_ = Category::WebUsers;
            break;
    }
    reload_from_backend();
    // Preserve surface-specific scope after reload_from_backend() parses JSON.
    switch (surface_) {
        case Surface::Personal:
            draft_.scope = "user";
            break;
        case Surface::Project:
            draft_.scope = "project";
            break;
        case Surface::Chat:
            draft_.scope = "chat";
            break;
        case Surface::Admin:
            draft_.scope = "system";
            break;
    }
    rebuild_rows();
    selected_row_ = first_interactive_row();
    sync_content_scroll();
    capture_saved_snapshot();
    mark_layout_dirty();
    if (on_preview_baseline_) {
        on_preview_baseline_(draft_);
    }
}

void SettingsModal::set_surface(Surface surface) {
    if (chat_only_ && (surface == Surface::Project || surface == Surface::Admin)) {
        return;
    }
    surface_ = surface;
    nav_selected_section_row_ = -1;
    nav_expanded_category_ = -1;
    content_scroll_ = 0;
    switch (surface_) {
        case Surface::Personal:
            draft_.scope = "user";
            if (!category_visible_on_surface(category_)) {
                category_ = Category::General;
            }
            break;
        case Surface::Project:
            draft_.scope = "project";
            if (!category_visible_on_surface(category_)) {
                category_ = Category::Model;
            }
            break;
        case Surface::Chat:
            draft_.scope = "chat";
            if (!category_visible_on_surface(category_)) {
                category_ = Category::General;
            }
            break;
        case Surface::Admin:
            draft_.scope = "system";
            if (!category_visible_on_surface(category_)) {
                category_ = Category::WebUsers;
            }
            break;
    }
    rebuild_rows();
    selected_row_ = first_interactive_row();
    sync_content_scroll();
    mark_dirty();
}

bool SettingsModal::category_visible_on_surface(Category cat) const {
    switch (surface_) {
        case Surface::Personal:
            return cat != Category::Repositories;
        case Surface::Project:
            return cat == Category::Model || cat == Category::AgentBehaviour || cat == Category::ToolsSkills ||
                   cat == Category::Repositories || cat == Category::Sources || cat == Category::Artifacts;
        case Surface::Chat:
            return cat == Category::General || cat == Category::Model || cat == Category::AgentBehaviour ||
                   cat == Category::ToolsSkills;
        case Surface::Admin:
            return cat == Category::WebUsers || cat == Category::Audio;
    }
    return true;
}

std::string SettingsModal::surface_title() const {
    switch (surface_) {
        case Surface::Personal:
            return "Settings";
        case Surface::Project:
            return "Project Settings";
        case Surface::Chat:
            return "Chat Settings";
        case Surface::Admin:
            return "Admin Console";
    }
    return "Settings";
}

void SettingsModal::close(bool applied) {
    if (!open_) {
        return;
    }
    open_ = false;
    percent_bar_drag_row_ = -1;
    hover_row_ = -1;
    pointer_valid_ = false;
    fuzzy_open_ = false;
    qr_overlay_open_ = false;
    recording_keybind_ = false;
    inline_error_.clear();
    confirm_remove_repo_ = -1;
    confirm_discard_ = false;
    close_create_user_overlay();
    close_manage_user_overlay();
    editing_text_ = false;
    dirty_ = false;
    if (on_closed_) {
        on_closed_(applied);
    }
    mark_layout_dirty();
}

void SettingsModal::set_category(Category cat) {
    category_ = cat;
    if (cat != Category::Appearance) {
        focus_preview_ = false;
        look_zone_filter_.clear();
        look_narrow_preview_open_ = false;
        look_preview_hover_zone_id_ = -1;
    }
    nav_selected_section_row_ = -1;
    if (nav_expanded_category_ != static_cast<int>(cat)) {
        nav_expanded_category_ = -1;
    }
    selected_row_ = 0;
    content_scroll_ = 0;
    hover_row_ = -1;
    editing_text_ = false;
    recording_keybind_ = false;
    inline_error_.clear();
    confirm_remove_repo_ = -1;
    confirm_discard_ = false;
    if (cat == Category::WebUsers) {
        reload_web_admin_state();
    }
    rebuild_rows();
    selected_row_ = first_interactive_row();
    sync_content_scroll();
    note_dirty();
}

std::string SettingsModal::category_title(Category cat, bool short_nav) const {
    switch (cat) {
        case Category::General:
            return short_nav ? ui_tr("settings", "categories.general_short")
                             : ui_tr("settings", "categories.general");
        case Category::Model:
            return ui_tr("settings", "categories.model");
        case Category::AgentBehaviour:
            return short_nav ? ui_tr("settings", "categories.agent_short")
                             : ui_tr("settings", "categories.agent");
        case Category::ToolsSkills:
            return short_nav ? ui_tr("settings", "categories.tools_short")
                             : ui_tr("settings", "categories.tools");
        case Category::Repositories:
            return short_nav ? ui_tr("settings", "categories.repositories_short")
                             : ui_tr("settings", "categories.repositories");
        case Category::Sources:
            return "Sources";
        case Category::Artifacts:
            return "Artifacts";
        case Category::Audio:
            return short_nav ? ui_tr("settings", "categories.audio_short")
                             : ui_tr("settings", "categories.audio");
        case Category::Appearance:
            return short_nav ? ui_tr("settings", "categories.appearance_short")
                             : ui_tr("settings", "categories.appearance");
        case Category::Shortcuts:
            return short_nav ? ui_tr("settings", "categories.shortcuts_short")
                             : ui_tr("settings", "categories.shortcuts");
        case Category::WebUsers:
            return short_nav ? ui_tr("settings", "categories.web_users_short")
                             : ui_tr("settings", "categories.web_users");
        default:
            return "";
    }
}

std::string SettingsModal::category_subtitle() const {
    return category_title(category_, false);
}

void SettingsModal::localize_settings_row(Row& row) {
    if (!row.enum_key.empty() && row.enum_key != "web_pending_user" && row.enum_key != "web_account_user" &&
        row.enum_key != "web_pending_tree" && row.enum_key != "web_accounts_tree" &&
        row.enum_key != "web_pending_empty" && row.enum_key != "web_accounts_empty" &&
        row.repo_index < 0 && row.enum_key != "repo_add" && row.enum_key != "repo_empty" &&
        row.source_index < 0 && row.global_pack_index < 0 &&
        row.enum_key.rfind("source_", 0) != 0 && row.enum_key.rfind("global_pack_", 0) != 0 &&
        row.enum_key.rfind("project_", 0) != 0) {
        row.label = ui_settings_row_label(row.enum_key, row.label);
    }
}

void SettingsModal::refresh_translated_content() {
    rebuild_rows();
    mark_layout_dirty();
    mark_dirty();
}

void SettingsModal::rebuild_rows() {
    std::string keep_enum_key;
    std::string keep_builtin_tool;
    int keep_mcp_index = -1;
    int keep_skill_index = -1;
    if (selected_row_ >= 0 && selected_row_ < static_cast<int>(rows_.size())) {
        const Row& prev = rows_[static_cast<std::size_t>(selected_row_)];
        keep_enum_key = prev.enum_key;
        keep_builtin_tool = prev.builtin_tool_name;
        keep_mcp_index = prev.mcp_index;
        keep_skill_index = prev.skill_index;
    }
    sync_context_from_catalog();
    rows_ = rows_for_category();
    if (category_ == Category::Appearance && !look_zone_filter_.empty()) {
        settings_look::PreviewZone target_zone = settings_look::PreviewZone::GlobalChrome;
        bool matched_zone = false;
        for (int z = 0; z <= static_cast<int>(settings_look::PreviewZone::Prompt); ++z) {
            const auto pz = static_cast<settings_look::PreviewZone>(z);
            if (look_zone_filter_ == settings_look::preview_zone_id(pz)) {
                target_zone = pz;
                matched_zone = true;
                break;
            }
        }
        if (matched_zone) {
            const auto allowed = settings_look::preview_zone_setting_keys(target_zone);
            std::vector<Row> filtered;
            filtered.reserve(rows_.size());
            for (const Row& r : rows_) {
                if (r.kind == Row::Kind::Section || r.kind == Row::Kind::Gap) {
                    continue;
                }
                if (std::find(allowed.begin(), allowed.end(), r.enum_key) != allowed.end()) {
                    filtered.push_back(r);
                }
            }
            if (!filtered.empty()) {
                rows_ = std::move(filtered);
            }
        }
    }
    for (Row& row : rows_) {
        localize_settings_row(row);
    }
    if (!keep_enum_key.empty()) {
        for (int i = 0; i < static_cast<int>(rows_.size()); ++i) {
            const Row& r = rows_[static_cast<std::size_t>(i)];
            if (r.enum_key == keep_enum_key && r.builtin_tool_name == keep_builtin_tool &&
                r.mcp_index == keep_mcp_index && r.skill_index == keep_skill_index) {
                selected_row_ = i;
                break;
            }
        }
    }
    if (selected_row_ >= static_cast<int>(rows_.size())) {
        selected_row_ = std::max(0, static_cast<int>(rows_.size()) - 1);
    }
    sync_content_scroll();
}

bool SettingsModal::row_is_interactive(int row) const {
    if (row < 0 || row >= static_cast<int>(rows_.size())) {
        return false;
    }
    const Row::Kind kind = rows_[row].kind;
    return kind != Row::Kind::Section && kind != Row::Kind::Gap;
}

int SettingsModal::first_interactive_row() const {
    for (int i = 0; i < static_cast<int>(rows_.size()); ++i) {
        if (row_is_interactive(i)) {
            return i;
        }
    }
    return 0;
}

int SettingsModal::content_visible_row_count() const {
    const PanelRect panel = panel_rect();
    const int sep_y = footer_sep_y(panel);
    return std::max(0, sep_y - content_row_start_y());
}

void SettingsModal::sync_content_scroll() {
    const int visible = content_visible_row_count();
    if (visible <= 0) {
        content_scroll_ = 0;
        return;
    }
    const int total = static_cast<int>(rows_.size());
    const int max_scroll = std::max(0, total - visible);
    if (selected_row_ < content_scroll_) {
        content_scroll_ = selected_row_;
    }
    if (selected_row_ >= content_scroll_ + visible) {
        content_scroll_ = selected_row_ - visible + 1;
    }
    if (content_scroll_ > max_scroll) {
        content_scroll_ = max_scroll;
    }
    if (content_scroll_ < 0) {
        content_scroll_ = 0;
    }
}

void SettingsModal::sync_pointer_from_screen(tuinator::Point root_point) {
    if (!open_) {
        return;
    }
    const tuinator::Point local{root_point.x - bounds_.x, root_point.y - bounds_.y};
    const bool moved =
        !pointer_valid_ || pointer_local_.x != local.x || pointer_local_.y != local.y;
    pointer_local_ = local;
    pointer_valid_ = true;
    int row = -1;
    const int next_hover = hit_content_row_for_hint(local, row) ? row : -1;
    if (moved || next_hover != hover_row_) {
        hover_row_ = next_hover;
        mark_dirty();
    }
}

void SettingsModal::update_percent_bar_from_local(tuinator::Point local, int row) {
    if (row < 0 || row >= static_cast<int>(rows_.size())) {
        return;
    }
    const Row& r = rows_[static_cast<std::size_t>(row)];
    if (r.kind != Row::Kind::PercentBar) {
        return;
    }
    const PanelRect panel = panel_rect();
    const int value_x = nav_width() + 2 + key_col_width();
    const int value_w = std::max(0, panel.w - value_x - 2);
    int pct = 80;
    if (r.enum_key == "user_message_max_width_pct") {
        pct = draft_.user_message_max_width_pct;
    } else if (r.enum_key == "assistant_message_max_width_pct") {
        pct = draft_.assistant_message_max_width_pct;
    }
    const PercentBarLayout layout = percent_bar_layout(value_x, value_w, pct);
    const int click_x = local.x - panel.x;
    const int next = percent_bar_value_from_x(click_x, layout, r.int_min, r.int_max);
    if (r.enum_key == "user_message_max_width_pct") {
        if (draft_.user_message_max_width_pct == next) {
            note_dirty();
            return;
        }
        draft_.user_message_max_width_pct = next;
    } else if (r.enum_key == "assistant_message_max_width_pct") {
        if (draft_.assistant_message_max_width_pct == next) {
            note_dirty();
            return;
        }
        draft_.assistant_message_max_width_pct = next;
    } else {
        return;
    }
    if (on_preview_) {
        on_preview_(draft_);
    }
    note_dirty();
}

void SettingsModal::move_selected_row(int delta) {
    if (rows_.empty()) {
        return;
    }
    int row = selected_row_;
    for (int guard = 0; guard < static_cast<int>(rows_.size()) + 2; ++guard) {
        row += delta;
        if (row < 0) {
            row = static_cast<int>(rows_.size()) - 1;
        }
        if (row >= static_cast<int>(rows_.size())) {
            row = 0;
        }
        if (row_is_interactive(row)) {
            selected_row_ = row;
            sync_content_scroll();
            return;
        }
    }
}

std::vector<SettingsModal::Row> SettingsModal::rows_for_category() const {
    std::vector<Row> rows;

    if (is_project_surface()) {
        switch (category_) {
            case Category::Model: {
                Row provider;
                provider.label = "Provider";
                provider.kind = Row::Kind::ProviderCycle;
                provider.enum_key = "project_provider";
                rows.push_back(provider);

                Row model;
                model.label = "Model";
                model.kind = Row::Kind::Text;
                model.enum_key = "project_model";
                rows.push_back(model);

                Row temp;
                temp.label = "Temperature";
                temp.kind = Row::Kind::FloatValue;
                temp.enum_key = "project_temperature";
                rows.push_back(temp);

                Row tokens;
                tokens.label = "Max Tokens";
                tokens.kind = Row::Kind::IntValue;
                tokens.enum_key = "project_max_tokens";
                tokens.int_min = 0;
                tokens.int_max = 200000;
                rows.push_back(tokens);

                Row ctx;
                ctx.label = "Context Limit";
                ctx.kind = Row::Kind::IntValue;
                ctx.enum_key = "project_context_window";
                ctx.int_min = 1024;
                ctx.int_max = 2'000'000;
                rows.push_back(ctx);
                return rows;
            }
            case Category::AgentBehaviour: {
                Row sec1;
                sec1.kind = Row::Kind::Section;
                sec1.label = settings_section_label("execution", "Execution");
                rows.push_back(sec1);

                Row steps;
                steps.label = "Max Steps";
                steps.kind = Row::Kind::IntValue;
                steps.enum_key = "project_max_steps";
                steps.int_min = 1;
                steps.int_max = 200;
                rows.push_back(steps);

                Row dec;
                dec.label = "Decisions";
                dec.kind = Row::Kind::EnumCycle;
                dec.enum_key = "project_decisions_enabled";
                dec.enum_values = {"", "on", "off"};
                rows.push_back(dec);

                Row mem;
                mem.label = "Memory";
                mem.kind = Row::Kind::EnumCycle;
                mem.enum_key = "project_memory_enabled";
                mem.enum_values = {"", "on", "off"};
                rows.push_back(mem);

                Row gap_c;
                gap_c.kind = Row::Kind::Gap;
                rows.push_back(gap_c);

                Row sec_c;
                sec_c.kind = Row::Kind::Section;
                sec_c.label = settings_section_label("council", "Council");
                rows.push_back(sec_c);

                Row council_on;
                council_on.label = "Council enabled";
                council_on.kind = Row::Kind::EnumCycle;
                council_on.enum_key = "project_council_enabled";
                council_on.enum_values = {"", "on", "off"};
                rows.push_back(council_on);

                Row council_actors;
                council_actors.label = "Council actors";
                council_actors.kind = Row::Kind::Text;
                council_actors.enum_key = "project_council_actors";
                rows.push_back(council_actors);

                Row gap_t;
                gap_t.kind = Row::Kind::Gap;
                rows.push_back(gap_t);

                Row sec_t;
                sec_t.kind = Row::Kind::Section;
                sec_t.label = settings_section_label("thinking", "Thinking");
                rows.push_back(sec_t);

                Row cot;
                cot.label = "Chain of Thought";
                cot.kind = Row::Kind::EnumCycle;
                cot.enum_key = "project_chain_of_thought";
                cot.enum_values = {"", "off", "prompt", "full"};
                rows.push_back(cot);

                Row gap_p;
                gap_p.kind = Row::Kind::Gap;
                rows.push_back(gap_p);

                Row sec_p;
                sec_p.kind = Row::Kind::Section;
                sec_p.label = settings_section_label("prompt", "Prompt");
                rows.push_back(sec_p);

                Row instr;
                instr.label = "Project instructions";
                instr.kind = Row::Kind::Action;
                instr.enum_key = "project_instructions_edit";
                rows.push_back(instr);
                return rows;
            }
            case Category::ToolsSkills: {
                Row sec_mcp;
                sec_mcp.kind = Row::Kind::Section;
                sec_mcp.label = settings_section_label("mcp_servers", "MCP Servers");
                rows.push_back(sec_mcp);
                for (std::size_t i = 0; i < draft_.mcp_available.size(); ++i) {
                    Row row;
                    row.label = draft_.mcp_available[i];
                    row.kind = Row::Kind::MCPToggle;
                    row.enum_key = "project_mcp";
                    row.mcp_index = static_cast<int>(i);
                    rows.push_back(row);
                }
                if (draft_.mcp_available.empty()) {
                    Row hint;
                    hint.label = settings_empty_label("mcp_none", "(none connected)");
                    hint.kind = Row::Kind::Text;
                    hint.enum_key = "none";
                    rows.push_back(hint);
                }

                Row gap_sk;
                gap_sk.kind = Row::Kind::Gap;
                rows.push_back(gap_sk);

                Row sec_sk;
                sec_sk.kind = Row::Kind::Section;
                sec_sk.label = settings_section_label("skills", "Skills");
                rows.push_back(sec_sk);
                for (std::size_t i = 0; i < draft_.skills_available.size(); ++i) {
                    Row row;
                    row.label = draft_.skills_available[i];
                    row.kind = Row::Kind::SkillAllowToggle;
                    row.enum_key = "project_skill";
                    row.skill_index = static_cast<int>(i);
                    rows.push_back(row);
                }
                if (draft_.skills_available.empty()) {
                    Row hint;
                    hint.label = settings_empty_label("skills_none", "(none loaded)");
                    hint.kind = Row::Kind::Text;
                    hint.enum_key = "none";
                    rows.push_back(hint);
                }

                Row gap_bt;
                gap_bt.kind = Row::Kind::Gap;
                rows.push_back(gap_bt);

                Row sec_bt;
                sec_bt.kind = Row::Kind::Section;
                sec_bt.label = settings_section_label("builtin_tools", "Built-in tools");
                rows.push_back(sec_bt);
                for (const std::string& tool : draft_.builtin_tools_available) {
                    Row tool_row;
                    tool_row.label = tool;
                    tool_row.kind = Row::Kind::BuiltinToolToggle;
                    tool_row.enum_key = "project_builtin_tool";
                    tool_row.builtin_tool_name = tool;
                    rows.push_back(tool_row);
                }
                if (draft_.builtin_tools_available.empty()) {
                    Row hint;
                    hint.label = settings_empty_label("builtin_tools_none", "(none)");
                    hint.kind = Row::Kind::Text;
                    hint.enum_key = "none";
                    rows.push_back(hint);
                }
                return rows;
            }
            default:
                break;
        }
    }

    switch (category_) {
        case Category::General: {
            if (draft_.scope == "chat") {
                Row name;
                name.label = "Chat Name";
                name.kind = Row::Kind::Text;
                name.enum_key = "session_name";
                rows.push_back(name);
            }
            Row combo;
            combo.label = "Preset / Template";
            combo.kind = Row::Kind::PresetCombo;
            combo.enum_key = "preset_combo";
            for (const TemplateOption& t : draft_.templates) {
                combo.enum_values.push_back("template:" + t.id);
            }
            combo.enum_values.push_back("preset:");
            combo.enum_values.push_back("preset:markdown");
            combo.enum_values.push_back("preset:whatsapp");
            combo.enum_values.push_back("preset:story");
            combo.enum_values.push_back("preset:minimal");
            for (const char* p : {"markdown", "whatsapp", "bubbles", "story", "narrative", "minimal"}) {
                combo.enum_values.push_back(std::string("presentation:") + p);
            }
            rows.push_back(combo);
            break;
        }
        case Category::Model: {
            Row provider;
            provider.label = "Provider";
            provider.kind = Row::Kind::ProviderCycle;
            provider.enum_key = "provider";
            rows.push_back(provider);
            Row model;
            model.label = "Model";
            model.kind = Row::Kind::Text;
            model.enum_key = "model";
            rows.push_back(model);
            if (model_setting_show_temperature()) {
                Row temp;
                temp.label = "Temperature";
                temp.kind = Row::Kind::FloatValue;
                temp.enum_key = "temperature";
                rows.push_back(temp);
            }
            if (model_setting_show_max_tokens()) {
                Row tokens;
                tokens.label = "Max Tokens";
                tokens.kind = Row::Kind::IntValue;
                tokens.enum_key = "max_tokens";
                tokens.int_min = 0;
                tokens.int_max = 200000;
                rows.push_back(tokens);
            }
            if (model_setting_show_context_limit()) {
                Row ctx;
                ctx.label = "Context Limit";
                ctx.enum_key = "context_window";
                if (model_context_limit_fixed()) {
                    ctx.kind = Row::Kind::FixedValue;
                } else {
                    ctx.kind = Row::Kind::IntValue;
                    ctx.int_min = 1024;
                    ctx.int_max = 2'000'000;
                }
                rows.push_back(ctx);
            }
            break;
        }
        case Category::AgentBehaviour: {
            Row sec1;
            sec1.kind = Row::Kind::Section;
            sec1.label = settings_section_label("execution", "Execution");
            rows.push_back(sec1);
            Row steps;
            steps.label = "Max Steps";
            steps.kind = Row::Kind::IntValue;
            steps.enum_key = "max_steps";
            steps.int_min = 1;
            steps.int_max = 200;
            rows.push_back(steps);
            Row dec;
            dec.label = "Decisions";
            dec.kind = Row::Kind::BoolToggle;
            dec.enum_key = "decisions_enabled";
            rows.push_back(dec);
            Row mem;
            mem.label = "Memory";
            mem.kind = Row::Kind::BoolToggle;
            mem.enum_key = "memory_enabled";
            rows.push_back(mem);
            Row gap_council;
            gap_council.kind = Row::Kind::Gap;
            rows.push_back(gap_council);
            Row sec_council;
            sec_council.kind = Row::Kind::Section;
            sec_council.label = settings_section_label("council", "Council");
            rows.push_back(sec_council);
            Row council_on;
            council_on.label = "Council enabled";
            council_on.kind = Row::Kind::BoolToggle;
            council_on.enum_key = "council_enabled";
            rows.push_back(council_on);
            Row council_list;
            council_list.label = "Council actors";
            council_list.kind = Row::Kind::FixedValue;
            council_list.enum_key = "council_actors_summary";
            rows.push_back(council_list);
            Row pacing;
            pacing.label = "Stream pacing";
            pacing.kind = Row::Kind::EnumCycle;
            pacing.enum_key = "stream_pacing";
            pacing.enum_values = {"", "natural_typing"};
            rows.push_back(pacing);
            Row gap1;
            gap1.kind = Row::Kind::Gap;
            rows.push_back(gap1);
            Row sec2;
            sec2.kind = Row::Kind::Section;
            sec2.label = settings_section_label("thinking", "Thinking");
            rows.push_back(sec2);
            Row cot;
            cot.label = "Chain of Thought";
            cot.kind = Row::Kind::EnumCycle;
            cot.enum_key = "chain_of_thought";
            cot.enum_values = {"off", "prompt", "full"};
            rows.push_back(cot);
            if (draft_.chain_of_thought != "off") {
                Row chars;
                chars.label = "Thought Max Chars";
                chars.kind = Row::Kind::IntValue;
                chars.enum_key = "thought_max_chars";
                chars.int_min = 0;
                chars.int_max = 50000;
                rows.push_back(chars);
            }
            Row gap2;
            gap2.kind = Row::Kind::Gap;
            rows.push_back(gap2);
            Row sec3;
            sec3.kind = Row::Kind::Section;
            sec3.label = settings_section_label("prompt", "Prompt");
            rows.push_back(sec3);
            Row extra;
            extra.label = "System Prompt Extra";
            extra.kind = Row::Kind::Text;
            extra.enum_key = "system_prompt_extra";
            rows.push_back(extra);
            break;
        }
        case Category::ToolsSkills: {
            Row sec_mcp;
            sec_mcp.kind = Row::Kind::Section;
            sec_mcp.label = settings_section_label("mcp_servers", "MCP Servers");
            rows.push_back(sec_mcp);
            for (std::size_t i = 0; i < draft_.mcp_available.size(); ++i) {
                const std::string& server = draft_.mcp_available[i];
                bool has_tools = false;
                for (const Draft::MCPToolEntry& tool : draft_.mcp_tools) {
                    if (tool.server == server) {
                        has_tools = true;
                        break;
                    }
                }
                Row row;
                row.label = server;
                row.kind = Row::Kind::MCPToggle;
                row.mcp_index = static_cast<int>(i);
                rows.push_back(row);
                if (has_tools && mcp_server_expanded(server)) {
                    for (const Draft::MCPToolEntry& tool : draft_.mcp_tools) {
                        if (tool.server != server) {
                            continue;
                        }
                        Row tool_row;
                        tool_row.label = tool.name;
                        tool_row.kind = Row::Kind::MCPToolToggle;
                        tool_row.mcp_tool_server = server;
                        tool_row.mcp_tool_name = tool.name;
                        rows.push_back(tool_row);
                    }
                }
            }
            if (draft_.mcp_available.empty()) {
                Row hint;
                hint.label = settings_empty_label("mcp_none", "(none connected)");
                hint.kind = Row::Kind::Text;
                hint.enum_key = "none";
                rows.push_back(hint);
            }
            Row gap_bt;
            gap_bt.kind = Row::Kind::Gap;
            rows.push_back(gap_bt);
            Row sec_bt;
            sec_bt.kind = Row::Kind::Section;
            sec_bt.label = settings_section_label("builtin_tools", "Built-in tools");
            rows.push_back(sec_bt);
            for (const std::string& tool : draft_.builtin_tools_available) {
                Row tool_row;
                tool_row.label = tool;
                tool_row.kind = Row::Kind::BuiltinToolToggle;
                tool_row.builtin_tool_name = tool;
                rows.push_back(tool_row);
            }
            if (draft_.builtin_tools_available.empty()) {
                Row hint;
                hint.label = settings_empty_label("builtin_tools_none", "(none)");
                hint.kind = Row::Kind::Text;
                hint.enum_key = "none";
                rows.push_back(hint);
            }
            Row gap_perm;
            gap_perm.kind = Row::Kind::Gap;
            rows.push_back(gap_perm);
            Row sec_perm;
            sec_perm.kind = Row::Kind::Section;
            sec_perm.label = settings_section_label("permissions", "Permissions");
            rows.push_back(sec_perm);
            if (draft_.permissions.empty()) {
                Row hint;
                hint.label = settings_empty_label("permissions_none", "(no extra rules)");
                hint.kind = Row::Kind::Text;
                hint.enum_key = "none";
                rows.push_back(hint);
            }
            for (std::size_t i = 0; i < draft_.permissions.size(); ++i) {
                Row rule_row;
                const std::string& action = draft_.permissions[i].action;
                rule_row.label = action.empty() ? "Rule" : action;
                rule_row.kind = Row::Kind::Text;
                rule_row.enum_key = "permission_rule:" + std::to_string(i);
                rule_row.permission_index = static_cast<int>(i);
                rows.push_back(rule_row);
            }
            Row add_rule;
            add_rule.label = "Add rule";
            add_rule.kind = Row::Kind::Text;
            add_rule.enum_key = "permission_add";
            rows.push_back(add_rule);
            Row gap_sk;
            gap_sk.kind = Row::Kind::Gap;
            rows.push_back(gap_sk);
            Row sec_sk;
            sec_sk.kind = Row::Kind::Section;
            sec_sk.label = settings_section_label("skills", "Skills");
            rows.push_back(sec_sk);
            for (std::size_t i = 0; i < draft_.skills_available.size(); ++i) {
                Row row;
                row.label = draft_.skills_available[i];
                row.kind = Row::Kind::SkillAllowToggle;
                row.skill_index = static_cast<int>(i);
                rows.push_back(row);
            }
            if (draft_.skills_available.empty()) {
                Row hint;
                hint.label = settings_empty_label("skills_none", "(none loaded)");
                hint.kind = Row::Kind::Text;
                hint.enum_key = "none";
                rows.push_back(hint);
            }
            Row gap_pk;
            gap_pk.kind = Row::Kind::Gap;
            rows.push_back(gap_pk);
            Row sec_pk;
            sec_pk.kind = Row::Kind::Section;
            sec_pk.label = settings_section_label("packs", "Context packs");
            rows.push_back(sec_pk);
            for (std::size_t i = 0; i < draft_.packs_available.size(); ++i) {
                Row row;
                const std::string& name = draft_.packs_available[i];
                int nodes = 0;
                if (i < draft_.packs_node_counts.size()) {
                    nodes = draft_.packs_node_counts[i];
                }
                if (nodes > 0) {
                    row.label = name + " (" + std::to_string(nodes) + " nodes)";
                } else {
                    row.label = name;
                }
                row.kind = Row::Kind::PackAllowToggle;
                row.pack_index = static_cast<int>(i);
                rows.push_back(row);
            }
            if (draft_.packs_available.empty()) {
                Row hint;
                hint.label = settings_empty_label("packs_none", "(none — add .taiji/packs/<name>/)");
                hint.kind = Row::Kind::Text;
                hint.enum_key = "none";
                rows.push_back(hint);
            }
            break;
        }
        case Category::Repositories: {
            if (draft_.repos.empty()) {
                Row hint;
                hint.label = settings_empty_label("repositories_none", "(no repos added yet)");
                hint.kind = Row::Kind::Text;
                hint.enum_key = "none";
                rows.push_back(hint);
            }

            for (std::size_t i = 0; i < draft_.repos.size(); ++i) {
                const auto& repo = draft_.repos[i];
                const int idx = static_cast<int>(i);
                const bool expanded = (expanded_repo_ == idx);

                Row header;
                header.kind = Row::Kind::Action;
                header.enum_key = "repo_toggle";
                header.label = (expanded ? std::string("▾ ") : std::string("▸ ")) +
                               (repo.enabled ? std::string("● ") : std::string("○ ")) +
                               (repo.name.empty() ? ("repo-" + std::to_string(i + 1)) : repo.name);
                header.repo_index = idx;
                rows.push_back(header);

                if (!expanded) {
                    continue;
                }

                Row name_row;
                name_row.label = "  Alias";
                name_row.kind = Row::Kind::Text;
                name_row.enum_key = "repo_name";
                name_row.repo_index = idx;
                rows.push_back(name_row);

                Row path_row;
                path_row.label = repo.exists ? "  Path" : "  Path [missing]";
                path_row.kind = Row::Kind::Text;
                path_row.enum_key = "repo_path";
                path_row.repo_index = idx;
                rows.push_back(path_row);

                Row desc_row;
                desc_row.label = "  Description";
                desc_row.kind = Row::Kind::Text;
                desc_row.enum_key = "repo_description";
                desc_row.repo_index = idx;
                rows.push_back(desc_row);

                Row enabled_row;
                enabled_row.label = "  Enabled";
                enabled_row.kind = Row::Kind::BoolToggle;
                enabled_row.enum_key = "repo_enabled";
                enabled_row.repo_index = idx;
                rows.push_back(enabled_row);

                Row preset_row;
                preset_row.label = "  Permissions";
                preset_row.kind = Row::Kind::EnumCycle;
                preset_row.enum_key = "repo_preset";
                preset_row.enum_values = {"read_only", "read_edit", "full"};
                preset_row.repo_index = idx;
                rows.push_back(preset_row);

                Row remove_row;
                remove_row.label = "  ";
                remove_row.kind = Row::Kind::Action;
                remove_row.enum_key = "repo_remove";
                remove_row.repo_index = idx;
                rows.push_back(remove_row);

                Row gap;
                gap.kind = Row::Kind::Gap;
                rows.push_back(gap);
            }

            if (!draft_.repos.empty()) {
                Row add_gap;
                add_gap.kind = Row::Kind::Gap;
                rows.push_back(add_gap);
            }
            Row add_row;
            add_row.label = "Add Repo";
            add_row.kind = Row::Kind::Action;
            add_row.enum_key = "repo_add";
            rows.push_back(add_row);
            break;
        }
        case Category::Sources: {
            const bool is_global_surface = (surface_ == Surface::Personal);
            if (!is_global_surface && !sources_.is_notebook) {
                Row hint;
                hint.label = "(sources are available in notebook projects)";
                hint.kind = Row::Kind::FixedValue;
                hint.enum_key = "sources_unavailable";
                rows.push_back(hint);
                break;
            }

            Row budget;
            budget.label = "Pinned Budget";
            budget.kind = Row::Kind::FixedValue;
            budget.enum_key = "sources_pinned_budget";
            rows.push_back(budget);

            Row budget_gap;
            budget_gap.kind = Row::Kind::Gap;
            rows.push_back(budget_gap);

            Row src_sec;
            src_sec.kind = Row::Kind::Section;
            src_sec.label = is_global_surface ? "Global Sources" : "Project Sources";
            rows.push_back(src_sec);

            if (sources_.sources.empty()) {
                Row hint;
                hint.label = "";
                hint.kind = Row::Kind::FixedValue;
                hint.enum_key = "sources_none";
                rows.push_back(hint);
            }

            for (std::size_t i = 0; i < sources_.sources.size(); ++i) {
                const auto& src = sources_.sources[i];
                const int idx = static_cast<int>(i);
                const bool expanded = (expanded_source_ == idx);

                Row header;
                header.kind = Row::Kind::Action;
                header.enum_key = "source_toggle";
                header.label = (expanded ? std::string("▾ ") : std::string("▸ ")) +
                               (src.is_error() ? std::string("! ") : (src.mode == "off" ? std::string("○ ") : std::string("● "))) +
                               (src.title.empty() ? src.id : src.title);
                header.source_index = idx;
                rows.push_back(header);

                if (!expanded) {
                    continue;
                }

                Row title_row;
                title_row.label = "  Title";
                title_row.kind = Row::Kind::Text;
                title_row.enum_key = "source_title";
                title_row.source_index = idx;
                rows.push_back(title_row);

                Row file_row;
                file_row.label = "  File";
                file_row.kind = Row::Kind::FixedValue;
                file_row.enum_key = "source_file";
                file_row.source_index = idx;
                rows.push_back(file_row);

                Row mode_row;
                mode_row.label = "  Mode";
                mode_row.kind = Row::Kind::EnumCycle;
                mode_row.enum_key = "source_mode";
                mode_row.enum_values = {"pin", "idx", "off"};
                mode_row.source_index = idx;
                rows.push_back(mode_row);

                Row status_row;
                status_row.label = "  Status";
                status_row.kind = Row::Kind::FixedValue;
                status_row.enum_key = "source_status";
                status_row.source_index = idx;
                rows.push_back(status_row);

                Row action_gap;
                action_gap.kind = Row::Kind::Gap;
                rows.push_back(action_gap);

                Row actions_row;
                actions_row.label = "";
                actions_row.kind = Row::Kind::Action;
                actions_row.enum_key = "source_actions";
                actions_row.source_index = idx;
                rows.push_back(actions_row);

                Row gap;
                gap.kind = Row::Kind::Gap;
                rows.push_back(gap);
            }

            Row add_gap;
            add_gap.kind = Row::Kind::Gap;
            rows.push_back(add_gap);

            Row add_row;
            add_row.label = "Add Source";
            add_row.kind = Row::Kind::Action;
            add_row.enum_key = "source_add";
            rows.push_back(add_row);

            if (!is_global_surface && !sources_.global_sources.empty()) {
                Row gs_gap;
                gs_gap.kind = Row::Kind::Gap;
                rows.push_back(gs_gap);

                Row gs_sec;
                gs_sec.kind = Row::Kind::Section;
                gs_sec.label = "Global Sources";
                rows.push_back(gs_sec);

                for (std::size_t i = 0; i < sources_.global_sources.size(); ++i) {
                    const auto& gs = sources_.global_sources[i];
                    Row gs_row;
                    gs_row.kind = Row::Kind::EnumCycle;
                    gs_row.enum_key = "global_source_override";
                    gs_row.enum_values = {"inherit", "pin", "idx", "off"};
                    gs_row.label = gs.title.empty() ? gs.id : gs.title;
                    gs_row.source_index = static_cast<int>(i);
                    rows.push_back(gs_row);
                }
            }

            if (!is_global_surface && !sources_.project_packs.empty()) {
                Row pp_gap;
                pp_gap.kind = Row::Kind::Gap;
                rows.push_back(pp_gap);

                Row pp_sec;
                pp_sec.kind = Row::Kind::Section;
                pp_sec.label = "Project Packs";
                rows.push_back(pp_sec);

                for (std::size_t i = 0; i < sources_.project_packs.size(); ++i) {
                    const int pidx = static_cast<int>(i);
                    const auto& pp = sources_.project_packs[i];
                    Row pp_row;
                    pp_row.kind = Row::Kind::Action;
                    pp_row.enum_key = "project_pack_toggle";
                    pp_row.label = pp.name;
                    pp_row.global_pack_index = pidx;
                    pp_row.pack_is_project = true;
                    rows.push_back(pp_row);

                    if (expanded_project_pack_ == pidx) {
                        for (std::size_t j = 0; j < pp.nodes.size(); ++j) {
                            Row nrow;
                            nrow.kind = Row::Kind::Action;
                            nrow.enum_key = "pack_node_row";
                            nrow.label = pp.nodes[j].name;
                            nrow.global_pack_index = pidx;
                            nrow.pack_node_index = static_cast<int>(j);
                            nrow.pack_is_project = true;
                            rows.push_back(nrow);
                        }
                    }
                }
            }

            Row gp_gap;
            gp_gap.kind = Row::Kind::Gap;
            rows.push_back(gp_gap);

            Row gp_sec;
            gp_sec.kind = Row::Kind::Section;
            gp_sec.label = is_global_surface ? "Global Packs" : "Global Packs (Opt-In)";
            rows.push_back(gp_sec);

            if (sources_.global_packs.empty()) {
                Row empty_gp;
                empty_gp.label = "";
                empty_gp.kind = Row::Kind::FixedValue;
                empty_gp.enum_key = "global_packs_none";
                rows.push_back(empty_gp);
            } else {
                for (std::size_t i = 0; i < sources_.global_packs.size(); ++i) {
                    const int gidx = static_cast<int>(i);
                    const auto& gp = sources_.global_packs[i];
                    Row gp_row;
                    gp_row.kind = is_global_surface ? Row::Kind::Action : Row::Kind::BoolToggle;
                    gp_row.enum_key = "global_pack_toggle";
                    gp_row.label = gp.name;
                    gp_row.global_pack_index = gidx;
                    gp_row.pack_is_project = false;
                    rows.push_back(gp_row);

                    if (expanded_global_pack_ == gidx) {
                        for (std::size_t j = 0; j < gp.nodes.size(); ++j) {
                            Row nrow;
                            nrow.kind = Row::Kind::Action;
                            nrow.enum_key = "pack_node_row";
                            nrow.label = gp.nodes[j].name;
                            nrow.global_pack_index = gidx;
                            nrow.pack_node_index = static_cast<int>(j);
                            nrow.pack_is_project = false;
                            rows.push_back(nrow);
                        }
                    }
                }
            }
            break;
        }
        case Category::Artifacts: {
            Row sec;
            sec.kind = Row::Kind::Section;
            sec.label = (surface_ == Surface::Personal) ? "Artifacts" : "Project Artifacts";
            rows.push_back(sec);

            if (artifacts_.artifacts.empty()) {
                Row hint;
                hint.label = "";
                hint.kind = Row::Kind::FixedValue;
                hint.enum_key = "artifacts_none";
                rows.push_back(hint);
                break;
            }

            for (std::size_t i = 0; i < artifacts_.artifacts.size(); ++i) {
                const auto& art = artifacts_.artifacts[i];
                const int idx = static_cast<int>(i);
                const bool expanded = (expanded_artifact_ == idx);

                Row header;
                header.kind = Row::Kind::Action;
                header.enum_key = "artifact_toggle";
                header.artifact_index = idx;
                header.label = (expanded ? std::string("▾ ") : std::string("▸ ")) +
                               "[" + taiji::artifacts_ui::artifact_kind_badge(art.kind) + "] " +
                               (art.title.empty() ? art.id : art.title);
                rows.push_back(header);

                if (!expanded) {
                    continue;
                }

                Row file_row;
                file_row.kind = Row::Kind::FixedValue;
                file_row.enum_key = "artifact_file";
                file_row.artifact_index = idx;
                file_row.label = "  File";
                rows.push_back(file_row);

                Row meta_row;
                meta_row.kind = Row::Kind::FixedValue;
                meta_row.enum_key = "artifact_meta";
                meta_row.artifact_index = idx;
                meta_row.label = "  Details";
                rows.push_back(meta_row);

                Row action_gap;
                action_gap.kind = Row::Kind::Gap;
                rows.push_back(action_gap);

                Row actions_row;
                actions_row.kind = Row::Kind::Action;
                actions_row.enum_key = "artifact_actions";
                actions_row.artifact_index = idx;
                actions_row.label = "";
                rows.push_back(actions_row);

                Row item_gap;
                item_gap.kind = Row::Kind::Gap;
                rows.push_back(item_gap);
            }
            break;
        }
        case Category::Audio: {
            Row sec;
            sec.kind = Row::Kind::Section;
            sec.label = settings_section_label("speech_to_text", "Speech-to-text");
            rows.push_back(sec);
            Row enabled;
            enabled.label = "Voice input enabled";
            enabled.kind = Row::Kind::BoolToggle;
            enabled.enum_key = "stt_enabled";
            rows.push_back(enabled);
            Row indicator_mode;
            indicator_mode.label = "Recording indicator";
            indicator_mode.kind = Row::Kind::EnumCycle;
            indicator_mode.enum_key = "stt_indicator_mode";
            indicator_mode.enum_values = {"visual", "text"};
            rows.push_back(indicator_mode);
            Row backend;
            backend.label = "STT backend";
            backend.kind = Row::Kind::EnumCycle;
            backend.enum_key = "stt_backend";
            backend.enum_values = {"auto", "wuji", "openai_compat", "command", "browser"};
            rows.push_back(backend);
            const std::string stt_backend = draft_.stt_backend.empty() ? "auto" : draft_.stt_backend;
            const bool is_auto_or_wuji = (stt_backend == "auto" || stt_backend == "wuji");
            const bool auto_needs_manual = (stt_backend == "auto" && draft_.stt_active_backend != "wuji");
            if (is_auto_or_wuji) {
                Row driver;
                driver.label = "STT driver";
                driver.kind = Row::Kind::EnumCycle;
                driver.enum_key = "stt_driver";
                driver.enum_values = draft_.stt_driver_options;
                if (driver.enum_values.empty() && !draft_.stt_driver.empty()) {
                    driver.enum_values.push_back(draft_.stt_driver);
                }
                rows.push_back(driver);
            }
            if (stt_backend != "browser") {
                Row model;
                model.label = "STT model";
                model.enum_key = "stt_model";
                if (draft_.stt_model_options.size() > 1) {
                    model.kind = Row::Kind::EnumCycle;
                    model.enum_values = draft_.stt_model_options;
                    bool has_cur = false;
                    for (const auto& opt : model.enum_values) {
                        if (opt == draft_.stt_model) {
                            has_cur = true;
                            break;
                        }
                    }
                    if (!has_cur) {
                        model.enum_values.push_back(draft_.stt_model);
                    }
                } else {
                    model.kind = Row::Kind::Text;
                }
                rows.push_back(model);
            }
            if (stt_backend == "openai_compat" || auto_needs_manual) {
                Row base;
                base.label = "STT base URL";
                base.kind = Row::Kind::Text;
                base.enum_key = "stt_base_url";
                rows.push_back(base);
                Row key_env;
                key_env.label = "API key env var";
                key_env.kind = Row::Kind::Text;
                key_env.enum_key = "stt_api_key_env";
                rows.push_back(key_env);
            }
            if (stt_backend == "command" || auto_needs_manual) {
                Row command;
                command.label = "STT command";
                command.kind = Row::Kind::Text;
                command.enum_key = "stt_command";
                rows.push_back(command);
            }
            Row lang;
            lang.label = "Language";
            lang.kind = Row::Kind::EnumCycle;
            lang.enum_key = "stt_language";
            lang.enum_values = {"auto", "de", "en", "fr", "es", "it", "nl", "pl", "pt", "ru", "ja", "zh"};
            rows.push_back(lang);
            if (is_auto_or_wuji) {
                Row quality;
                quality.label = "Transcription quality";
                quality.kind = Row::Kind::EnumCycle;
                quality.enum_key = "stt_quality";
                quality.enum_values = {"", "fast", "balanced", "careful"};
                rows.push_back(quality);
                Row trim;
                trim.label = "Trim silence";
                trim.kind = Row::Kind::BoolToggle;
                trim.enum_key = "stt_trim_silence";
                rows.push_back(trim);
                Row silence;
                silence.label = "Silence level";
                silence.kind = Row::Kind::FloatValue;
                silence.enum_key = "stt_silence_level";
                rows.push_back(silence);
            }
            if (stt_backend != "browser") {
                Row device;
                device.label = "Capture device";
                device.kind = Row::Kind::Text;
                device.enum_key = "stt_capture_device";
                rows.push_back(device);
                Row rate;
                rate.label = "Sample rate (Hz)";
                rate.kind = Row::Kind::IntValue;
                rate.enum_key = "stt_sample_rate";
                rate.int_min = 8000;
                rate.int_max = 48000;
                rows.push_back(rate);
            }
            if (!draft_.stt_active_backend.empty()) {
                Row active;
                active.label = "Active STT backend: " + draft_.stt_active_backend;
                active.kind = Row::Kind::Text;
                active.enum_key = "none";
                rows.push_back(active);
            }
            if (!draft_.stt_drivers_error.empty()) {
                Row err;
                err.label = draft_.stt_drivers_error;
                err.kind = Row::Kind::Text;
                err.enum_key = "none";
                rows.push_back(err);
            }
            {
                Row sec_tts;
                sec_tts.label = "Text-to-speech";
                sec_tts.kind = Row::Kind::Section;
                rows.push_back(sec_tts);
                Row tts_enabled;
                tts_enabled.label = "Read aloud enabled";
                tts_enabled.kind = Row::Kind::BoolToggle;
                tts_enabled.enum_key = "tts_enabled";
                rows.push_back(tts_enabled);
                Row tts_backend_row;
                tts_backend_row.label = "TTS backend";
                tts_backend_row.kind = Row::Kind::EnumCycle;
                tts_backend_row.enum_key = "tts_backend";
                tts_backend_row.enum_values = {"auto", "wuji", "openai_compat", "command", "browser"};
                rows.push_back(tts_backend_row);
                const std::string tts_backend = draft_.tts_backend.empty() ? "auto" : draft_.tts_backend;
                const bool tts_auto_or_wuji = (tts_backend == "auto" || tts_backend == "wuji");
                const bool tts_needs_manual = (tts_backend == "auto" && draft_.tts_active_backend != "wuji");
                if (tts_auto_or_wuji) {
                    Row drv;
                    drv.label = "TTS driver";
                    drv.kind = Row::Kind::EnumCycle;
                    drv.enum_key = "tts_driver";
                    drv.enum_values = draft_.tts_driver_options;
                    if (drv.enum_values.empty() && !draft_.tts_driver.empty()) {
                        drv.enum_values.push_back(draft_.tts_driver);
                    }
                    rows.push_back(drv);
                }
                if (tts_backend != "browser") {
                    Row mdl;
                    mdl.label = "TTS model";
                    mdl.enum_key = "tts_model";
                    if (draft_.tts_model_options.size() > 1) {
                        mdl.kind = Row::Kind::EnumCycle;
                        mdl.enum_values = draft_.tts_model_options;
                        bool has_cur = false;
                        for (const auto& opt : mdl.enum_values) {
                            if (opt == draft_.tts_model) {
                                has_cur = true;
                                break;
                            }
                        }
                        if (!has_cur) {
                            mdl.enum_values.push_back(draft_.tts_model);
                        }
                    } else {
                        mdl.kind = Row::Kind::Text;
                    }
                    rows.push_back(mdl);
                }
                Row voice;
                voice.label = "TTS voice";
                voice.enum_key = "tts_voice";
                if (draft_.tts_voice_options.size() > 1) {
                    voice.kind = Row::Kind::EnumCycle;
                    voice.enum_values = draft_.tts_voice_options;
                    bool has_cur = false;
                    for (const auto& opt : voice.enum_values) {
                        if (opt == draft_.tts_voice) {
                            has_cur = true;
                            break;
                        }
                    }
                    if (!has_cur) {
                        voice.enum_values.push_back(draft_.tts_voice);
                    }
                } else {
                    voice.kind = Row::Kind::Text;
                }
                rows.push_back(voice);
                Row tlang;
                tlang.label = "Speech language";
                tlang.kind = Row::Kind::EnumCycle;
                tlang.enum_key = "tts_language";
                tlang.enum_values = {"auto", "de", "en", "fr", "es", "it", "nl", "pl", "pt", "ru", "ja", "zh"};
                rows.push_back(tlang);
                Row spd;
                spd.label = "Speech speed";
                spd.kind = Row::Kind::FloatValue;
                spd.enum_key = "tts_speed";
                rows.push_back(spd);
                if (tts_backend == "openai_compat" || tts_needs_manual) {
                    Row base;
                    base.label = "TTS base URL";
                    base.kind = Row::Kind::Text;
                    base.enum_key = "tts_base_url";
                    rows.push_back(base);
                    Row key_env;
                    key_env.label = "TTS API key env var";
                    key_env.kind = Row::Kind::Text;
                    key_env.enum_key = "tts_api_key_env";
                    rows.push_back(key_env);
                }
                if (tts_backend == "command" || tts_needs_manual) {
                    Row cmd;
                    cmd.label = "TTS command";
                    cmd.kind = Row::Kind::Text;
                    cmd.enum_key = "tts_command";
                    rows.push_back(cmd);
                }
                if (!draft_.tts_active_backend.empty()) {
                    Row active;
                    active.label = "Active TTS backend: " + draft_.tts_active_backend;
                    active.kind = Row::Kind::Text;
                    active.enum_key = "none";
                    rows.push_back(active);
                }
                if (!draft_.tts_drivers_error.empty()) {
                    Row err;
                    err.label = draft_.tts_drivers_error;
                    err.kind = Row::Kind::Text;
                    err.enum_key = "none";
                    rows.push_back(err);
                }
            }
            {
                Row sec_call;
                sec_call.kind = Row::Kind::Section;
                sec_call.label = settings_section_label("voice_calls", "Voice calls");
                rows.push_back(sec_call);
                Row call_enabled;
                call_enabled.label = "Voice calls enabled";
                call_enabled.kind = Row::Kind::BoolToggle;
                call_enabled.enum_key = "call_enabled";
                rows.push_back(call_enabled);
                Row voice_prompt;
                voice_prompt.label = "Voice system prompt";
                voice_prompt.kind = Row::Kind::BoolToggle;
                voice_prompt.enum_key = "call_voice_prompt";
                rows.push_back(voice_prompt);
                Row tool_chime;
                tool_chime.label = "Tool activity chime";
                tool_chime.kind = Row::Kind::BoolToggle;
                tool_chime.enum_key = "call_tool_chime";
                rows.push_back(tool_chime);
                Row silence_ms;
                silence_ms.label = "End-of-speech pause (ms)";
                silence_ms.kind = Row::Kind::IntValue;
                silence_ms.enum_key = "call_silence_ms";
                silence_ms.int_min = 250;
                silence_ms.int_max = 3000;
                rows.push_back(silence_ms);
                Row barge_in;
                barge_in.label = "Barge-in (interrupt AI)";
                barge_in.kind = Row::Kind::EnumCycle;
                barge_in.enum_key = "call_barge_in";
                barge_in.enum_values = {"auto", "on", "off"};
                rows.push_back(barge_in);
                Row cooldown_ms;
                cooldown_ms.label = "Echo cooldown (ms)";
                cooldown_ms.kind = Row::Kind::IntValue;
                cooldown_ms.enum_key = "call_echo_cooldown_ms";
                cooldown_ms.int_min = 0;
                cooldown_ms.int_max = 2000;
                rows.push_back(cooldown_ms);
            }
            break;
        }
        case Category::Appearance: {
            Row sec_lang;
            sec_lang.kind = Row::Kind::Section;
            sec_lang.label = settings_section_label("language", "Language");
            rows.push_back(sec_lang);
            Row ui_locale;
            ui_locale.label = "Interface language";
            ui_locale.kind = Row::Kind::EnumCycle;
            ui_locale.enum_key = "ui_locale";
            ui_locale.enum_values = ui_locale_ids();
            rows.push_back(ui_locale);

            Row sec_theme;
            sec_theme.kind = Row::Kind::Section;
            sec_theme.label = settings_section_label("theme", "Theme");
            rows.push_back(sec_theme);
            Row theme;
            theme.label = "Color theme";
            theme.kind = Row::Kind::EnumCycle;
            theme.enum_key = "ui_theme";
            theme.enum_values = ui_list_theme_ids();
            if (!draft_.ui_theme.empty() &&
                std::find(theme.enum_values.begin(), theme.enum_values.end(), draft_.ui_theme) ==
                    theme.enum_values.end()) {
                theme.enum_values.push_back(draft_.ui_theme);
            }
            rows.push_back(theme);
            Row corners;
            corners.label = "Corner style";
            corners.kind = Row::Kind::EnumCycle;
            corners.enum_key = "ui_corners";
            corners.enum_values = {"square", "rounded", "flat"};
            rows.push_back(corners);
            Row context_bar;
            context_bar.label = "Context bar style";
            context_bar.kind = Row::Kind::EnumCycle;
            context_bar.enum_key = "context_bar_style";
            context_bar.enum_values = {"subcell", "line", "block", "braille", "ascii"};
            rows.push_back(context_bar);

            Row gap0;
            gap0.kind = Row::Kind::Gap;
            rows.push_back(gap0);
            Row sec_agent;
            sec_agent.kind = Row::Kind::Section;
            sec_agent.label = settings_section_label("agent_chat", "Agent & Chat");
            rows.push_back(sec_agent);
            Row tool_density;
            tool_density.label = "Tool call density";
            tool_density.kind = Row::Kind::EnumCycle;
            tool_density.enum_key = "tool_call_density";
            tool_density.enum_values = {"inline", "subtree", "clustered", "ignore"};
            rows.push_back(tool_density);
            Row file_diff_layout;
            file_diff_layout.label = "File diff layout";
            file_diff_layout.kind = Row::Kind::EnumCycle;
            file_diff_layout.enum_key = "file_diff_layout";
            file_diff_layout.enum_values = {"stacked", "side_by_side"};
            rows.push_back(file_diff_layout);
            Row activity_spacing;
            activity_spacing.label = "Activity spacing";
            activity_spacing.kind = Row::Kind::EnumCycle;
            activity_spacing.enum_key = "activity_spacing_lines";
            activity_spacing.enum_values = {"0", "1", "2", "3", "4"};
            rows.push_back(activity_spacing);
            Row message_spacing;
            message_spacing.label = "Message spacing";
            message_spacing.kind = Row::Kind::EnumCycle;
            message_spacing.enum_key = "message_spacing_lines";
            message_spacing.enum_values = {"0", "1", "2", "3", "4"};
            rows.push_back(message_spacing);
            Row pipeline_title;
            pipeline_title.label = "Activity model row";
            pipeline_title.kind = Row::Kind::BoolToggle;
            pipeline_title.enum_key = "activity_show_pipeline_title";
            rows.push_back(pipeline_title);
            Row tool_expand_sections;
            tool_expand_sections.label = "Tool expand content";
            tool_expand_sections.kind = Row::Kind::EnumCycle;
            tool_expand_sections.enum_key = "tool_expand_sections";
            tool_expand_sections.enum_values = {"both", "parameters_only", "response_only", "none"};
            rows.push_back(tool_expand_sections);
            Row tool_expand_args_fmt;
            tool_expand_args_fmt.label = "Tool parameter format";
            tool_expand_args_fmt.kind = Row::Kind::EnumCycle;
            tool_expand_args_fmt.enum_key = "tool_expand_args_format";
            tool_expand_args_fmt.enum_values = {"pretty", "json"};
            rows.push_back(tool_expand_args_fmt);
            Row tool_expand_result_fmt;
            tool_expand_result_fmt.label = "Tool result format";
            tool_expand_result_fmt.kind = Row::Kind::EnumCycle;
            tool_expand_result_fmt.enum_key = "tool_expand_result_format";
            tool_expand_result_fmt.enum_values = {"text", "json"};
            rows.push_back(tool_expand_result_fmt);
            Row metrics;
            metrics.label = "Turn metrics";
            metrics.kind = Row::Kind::EnumCycle;
            metrics.enum_key = "turn_metrics_preset";
            metrics.enum_values = {"off", "compact", "agent_model_time", "dev"};
            rows.push_back(metrics);
            Row turn_actions;
            turn_actions.label = "Turn actions";
            turn_actions.kind = Row::Kind::BoolToggle;
            turn_actions.enum_key = "turn_metrics_show_actions";
            rows.push_back(turn_actions);
            Row presentation;
            presentation.label = "Message style";
            presentation.kind = Row::Kind::EnumCycle;
            presentation.enum_key = "presentation";
            presentation.enum_values = {"markdown", "whatsapp", "story", "minimal", "bubbles"};
            rows.push_back(presentation);
            Row sec_you;
            sec_you.kind = Row::Kind::Section;
            sec_you.label = settings_section_label("your_messages", "Your messages");
            rows.push_back(sec_you);
            Row user_msg_style;
            user_msg_style.label = "Style";
            user_msg_style.kind = Row::Kind::EnumCycle;
            user_msg_style.enum_key = "user_message_style";
            user_msg_style.enum_values = {"chat",      "cornered", "block",   "plain",
                                          "header",    "terminal", "log",     "card",
                                          "section"};
            rows.push_back(user_msg_style);
            Row user_align;
            user_align.label = "Alignment";
            user_align.kind = Row::Kind::EnumCycle;
            user_align.enum_key = "user_message_align";
            user_align.enum_values = {"auto", "left", "right", "center"};
            rows.push_back(user_align);
            Row user_width;
            user_width.label = "Max width";
            user_width.kind = Row::Kind::PercentBar;
            user_width.enum_key = "user_message_max_width_pct";
            user_width.int_min = 40;
            user_width.int_max = 100;
            rows.push_back(user_width);
            Row user_fill;
            user_fill.label = "Background fill";
            user_fill.kind = Row::Kind::BoolToggle;
            user_fill.enum_key = "user_message_fill_background";
            rows.push_back(user_fill);
            Row sec_asst;
            sec_asst.kind = Row::Kind::Section;
            sec_asst.label = settings_section_label("assistant_messages", "Assistant messages");
            rows.push_back(sec_asst);
            Row asst_style;
            asst_style.label = "Style";
            asst_style.kind = Row::Kind::EnumCycle;
            asst_style.enum_key = "assistant_message_style";
            asst_style.enum_values = {"chat",      "cornered", "block",   "plain",
                                      "header",    "terminal", "log",     "card",
                                      "section"};
            rows.push_back(asst_style);
            Row asst_align;
            asst_align.label = "Alignment";
            asst_align.kind = Row::Kind::EnumCycle;
            asst_align.enum_key = "assistant_message_align";
            asst_align.enum_values = {"auto", "left", "right", "center"};
            rows.push_back(asst_align);
            Row asst_width;
            asst_width.label = "Max width";
            asst_width.kind = Row::Kind::PercentBar;
            asst_width.enum_key = "assistant_message_max_width_pct";
            asst_width.int_min = 40;
            asst_width.int_max = 100;
            rows.push_back(asst_width);
            Row asst_fill;
            asst_fill.label = "Background fill";
            asst_fill.kind = Row::Kind::BoolToggle;
            asst_fill.enum_key = "assistant_message_fill_background";
            rows.push_back(asst_fill);
            Row msg_ts;
            msg_ts.label = "Message timestamps";
            msg_ts.kind = Row::Kind::BoolToggle;
            msg_ts.enum_key = "message_timestamps";
            rows.push_back(msg_ts);
            Row sticky_user;
            sticky_user.label = "Sticky last prompt";
            sticky_user.kind = Row::Kind::BoolToggle;
            sticky_user.enum_key = "sticky_user_message";
            rows.push_back(sticky_user);
            Row auto_compact;
            auto_compact.label = "Auto-compact context";
            auto_compact.kind = Row::Kind::EnumCycle;
            auto_compact.enum_key = "auto_compact_context_pct";
            auto_compact.enum_values = {"off", "75", "80", "85", "90"};
            rows.push_back(auto_compact);
            if (draft_.message_timestamps) {
                Row msg_clock;
                msg_clock.label = "Time format";
                msg_clock.kind = Row::Kind::EnumCycle;
                msg_clock.enum_key = "message_time_clock";
                msg_clock.enum_values = {"24h", "12h"};
                rows.push_back(msg_clock);
            }
            Row chat_width;
            chat_width.label = "Chat width";
            chat_width.kind = Row::Kind::EnumCycle;
            chat_width.enum_key = "chat_width";
            chat_width.enum_values = {"auto", "narrow", "medium", "wide"};
            rows.push_back(chat_width);
            Row code_wrap;
            code_wrap.label = "Code block wrap";
            code_wrap.kind = Row::Kind::BoolToggle;
            code_wrap.enum_key = "code_block_wrap";
            rows.push_back(code_wrap);

            Row gap1;
            gap1.kind = Row::Kind::Gap;
            rows.push_back(gap1);
            Row sec_typo;
            sec_typo.kind = Row::Kind::Section;
            sec_typo.label = settings_section_label("labels_motion", "Labels & Motion");
            rows.push_back(sec_typo);
            Row motion;
            motion.label = "Reduce motion";
            motion.kind = Row::Kind::BoolToggle;
            motion.enum_key = "reduce_motion";
            rows.push_back(motion);
            break;
        }
        case Category::Shortcuts: {
            Row nav_sec;
            nav_sec.kind = Row::Kind::Section;
            nav_sec.label = "Navigation";
            rows.push_back(nav_sec);
            Row binding_style;
            binding_style.label = "Keybinding style";
            binding_style.kind = Row::Kind::EnumCycle;
            binding_style.enum_key = "keybinding_style";
            binding_style.enum_values = {"standard", "vim"};
            rows.push_back(binding_style);
            Row escape_seq;
            escape_seq.label = "Vim escape sequence";
            escape_seq.kind = Row::Kind::Text;
            escape_seq.enum_key = "vim_escape_sequence";
            rows.push_back(escape_seq);
            Row leader;
            leader.label = "Leader key";
            leader.kind = Row::Kind::Text;
            leader.enum_key = "leader_key";
            rows.push_back(leader);

            Row gap;
            gap.kind = Row::Kind::Gap;
            rows.push_back(gap);
            Row sec;
            sec.kind = Row::Kind::Section;
            sec.label = settings_section_label("global", "Global");
            rows.push_back(sec);
            Row theme_key;
            theme_key.label = "Open theme picker";
            theme_key.kind = Row::Kind::Text;
            theme_key.enum_key = "key_open_theme_picker";
            rows.push_back(theme_key);
            break;
        }
        case Category::WebUsers: {
            Row sec_lan;
            sec_lan.kind = Row::Kind::Section;
            sec_lan.label = settings_section_label("web_lan", "Web & QR");
            rows.push_back(sec_lan);

            Row lan_srv;
            lan_srv.label = "LAN web server";
            lan_srv.kind = Row::Kind::BoolToggle;
            lan_srv.enum_key = "web_lan_server";
            rows.push_back(lan_srv);

            Row qr_mode;
            qr_mode.label = "QR code mode";
            qr_mode.kind = Row::Kind::EnumCycle;
            qr_mode.enum_key = "web_qr_mode";
            qr_mode.enum_values = {"login", "admin_pair"};
            rows.push_back(qr_mode);

            Row show_qr;
            show_qr.label = "Show QR code";
            show_qr.kind = Row::Kind::Action;
            show_qr.enum_key = "web_show_qr";
            rows.push_back(show_qr);

            Row qr_url;
            qr_url.label = "Share URL";
            qr_url.kind = Row::Kind::FixedValue;
            qr_url.enum_key = "web_qr_url";
            rows.push_back(qr_url);

            Row revoke_paired;
            revoke_paired.label = "Paired devices";
            revoke_paired.kind = Row::Kind::Action;
            revoke_paired.enum_key = "web_revoke_paired";
            rows.push_back(revoke_paired);

            Row gap1;
            gap1.kind = Row::Kind::Gap;
            rows.push_back(gap1);

            Row sec_access;
            sec_access.kind = Row::Kind::Section;
            sec_access.label = settings_section_label("web_access", "Access");
            rows.push_back(sec_access);

            Row allow_signup;
            allow_signup.label = "Allow profile requests";
            allow_signup.kind = Row::Kind::BoolToggle;
            allow_signup.enum_key = "web_allow_signup";
            rows.push_back(allow_signup);

            std::vector<int> pending_indices;
            std::vector<int> account_indices;
            for (int i = 0; i < static_cast<int>(web_admin_.users.size()); ++i) {
                if (web_admin_.users[static_cast<std::size_t>(i)].status == "pending") {
                    pending_indices.push_back(i);
                } else {
                    account_indices.push_back(i);
                }
            }

            Row pending_tree;
            const std::string pending_title = settings_section_label("pending_requests", "Profile requests");
            pending_tree.label = (web_pending_expanded_ ? std::string("▾ ") : std::string("▸ ")) + pending_title +
                                 " (" + std::to_string(pending_indices.size()) + ")";
            pending_tree.kind = Row::Kind::Action;
            pending_tree.enum_key = "web_pending_tree";
            rows.push_back(pending_tree);

            if (web_pending_expanded_) {
                if (pending_indices.empty()) {
                    Row empty_p;
                    empty_p.label = "  └─ " + settings_empty_label("pending_none", "(no pending requests)");
                    empty_p.kind = Row::Kind::FixedValue;
                    empty_p.enum_key = "web_pending_empty";
                    rows.push_back(empty_p);
                } else {
                    for (std::size_t k = 0; k < pending_indices.size(); ++k) {
                        const int idx = pending_indices[k];
                        const auto& u = web_admin_.users[static_cast<std::size_t>(idx)];
                        const bool last = (k + 1 == pending_indices.size());
                        Row p;
                        p.label = (last ? "  └─ " : "  ├─ ") + u.username;
                        p.kind = Row::Kind::Action;
                        p.enum_key = "web_pending_user";
                        p.web_user_index = idx;
                        rows.push_back(p);
                    }
                }
            }

            Row accounts_tree;
            const std::string accounts_title = settings_section_label("web_accounts", "Accounts");
            accounts_tree.label = (web_accounts_expanded_ ? std::string("▾ ") : std::string("▸ ")) + accounts_title +
                                  " (" + std::to_string(account_indices.size()) + ")";
            accounts_tree.kind = Row::Kind::Action;
            accounts_tree.enum_key = "web_accounts_tree";
            rows.push_back(accounts_tree);

            if (web_accounts_expanded_) {
                if (account_indices.empty()) {
                    Row empty_a;
                    empty_a.label = "  └─ " + settings_empty_label("web_accounts_none", "(no accounts yet)");
                    empty_a.kind = Row::Kind::FixedValue;
                    empty_a.enum_key = "web_accounts_empty";
                    rows.push_back(empty_a);
                } else {
                    for (std::size_t k = 0; k < account_indices.size(); ++k) {
                        const int idx = account_indices[k];
                        const auto& u = web_admin_.users[static_cast<std::size_t>(idx)];
                        const bool last = (k + 1 == account_indices.size());
                        Row a;
                        a.label = (last ? "  └─ " : "  ├─ ") + u.username;
                        a.kind = Row::Kind::Action;
                        a.enum_key = "web_account_user";
                        a.web_user_index = idx;
                        rows.push_back(a);
                    }
                }
            }

            Row add_user;
            add_user.label = "New account";
            add_user.kind = Row::Kind::Action;
            add_user.enum_key = "web_create_user";
            rows.push_back(add_user);
            break;
        }
        default:
            break;
    }
    return rows;
}

std::string SettingsModal::provider_display_id() const {
    const auto in_list = [&](const std::string& id) {
        return std::find(draft_.provider_options.begin(), draft_.provider_options.end(), id) !=
               draft_.provider_options.end();
    };
    if (!draft_.provider.empty() && in_list(draft_.provider)) {
        return draft_.provider;
    }
    for (const std::string& id : draft_.provider_options) {
        if (!id.empty()) {
            return id;
        }
    }
    return draft_.provider;
}

bool SettingsModal::row_bool_toggle_on(const Row& row) const {
    if (row.kind == Row::Kind::MCPToggle) {
        if (row.mcp_index < 0 || row.mcp_index >= static_cast<int>(draft_.mcp_available.size())) {
            return false;
        }
        const std::string& name = draft_.mcp_available[static_cast<std::size_t>(row.mcp_index)];
        return std::find(draft_.mcp_enabled.begin(), draft_.mcp_enabled.end(), name) != draft_.mcp_enabled.end();
    }
    if (row.kind == Row::Kind::MCPToolToggle) {
        return !mcp_tool_denied(row.mcp_tool_server, row.mcp_tool_name);
    }
    if (row.kind == Row::Kind::BuiltinToolToggle) {
        return !builtin_tool_denied(row.builtin_tool_name);
    }
    if (row.enum_key == "repo_enabled" && row.repo_index >= 0 &&
        row.repo_index < static_cast<int>(draft_.repos.size())) {
        return draft_.repos[static_cast<std::size_t>(row.repo_index)].enabled;
    }
    if (row.enum_key == "decisions_enabled") {
        return draft_.decisions_enabled;
    }
    if (row.enum_key == "memory_enabled") {
        return draft_.memory_enabled;
    }
    if (row.enum_key == "council_enabled") {
        return draft_.council_enabled;
    }
    if (row.enum_key == "turn_metrics_show_actions") {
        return draft_.turn_metrics_show_actions;
    }
    if (row.enum_key == "activity_show_pipeline_title") {
        return draft_.activity_show_pipeline_title;
    }
    if (row.enum_key == "code_block_wrap") {
        return draft_.code_block_wrap;
    }
    if (row.enum_key == "sticky_user_message") {
        return draft_.sticky_user_message;
    }
    if (row.enum_key == "user_message_fill_background") {
        return draft_.user_message_fill_background;
    }
    if (row.enum_key == "assistant_message_fill_background") {
        return draft_.assistant_message_fill_background;
    }
    if (row.enum_key == "reduce_motion") {
        return draft_.reduce_motion;
    }
    if (row.enum_key == "message_timestamps") {
        return draft_.message_timestamps;
    }
    if (row.enum_key == "stt_enabled") {
        return draft_.stt_enabled;
    }
    if (row.enum_key == "tts_enabled") {
        return draft_.tts_enabled;
    }
    if (row.enum_key == "stt_trim_silence") {
        return draft_.stt_trim_silence;
    }
    if (row.enum_key == "call_enabled") {
        return draft_.call_enabled;
    }
    if (row.enum_key == "call_voice_prompt") {
        return draft_.call_voice_prompt;
    }
    if (row.enum_key == "call_tool_chime") {
        return draft_.call_tool_chime;
    }
    if (row.enum_key == "web_lan_server") {
        return web_admin_.running;
    }
    if (row.enum_key == "web_allow_signup") {
        return web_admin_.allow_signup;
    }
    return false;
}

std::string SettingsModal::model_value_with_thinking(const std::string& model) const {
    const std::string label = model_display_text(model);
    if (model != cached_thinking_model_) {
        cached_thinking_model_ = model;
        cached_thinking_mode_.clear();
        if (handle_ != 0 && !model.empty()) {
            char* mode = taiji_model_thinking_mode(const_cast<char*>(model.c_str()));
            if (mode != nullptr) {
                cached_thinking_mode_ = mode;
                std::free(mode);
            }
        }
    }
    if (cached_thinking_mode_.empty()) {
        return label;
    }
    return label + " · " + cached_thinking_mode_;
}

std::string SettingsModal::row_value_text(const Row& row) const {
    switch (row.kind) {
        case Row::Kind::Section:
            return "";
        case Row::Kind::ScopeToggle: {
            if (draft_.scope == "project") {
                const std::string label = ui_tr("settings", "scope.project");
                return label.empty() ? "Project" : label;
            }
            const std::string label = ui_tr("settings", "scope.chat");
            return label.empty() ? "Chat" : label;
        }
        case Row::Kind::Text:
            if (editing_text_ &&
                ((row.repo_index >= 0 && text_edit_target_ == (row.enum_key + ":" + std::to_string(row.repo_index))) ||
                 text_edit_target_ == row.enum_key)) {
                return text_edit_buffer_ + "█";
            }
            if (row.enum_key == "repo_name" || row.enum_key == "repo_path" || row.enum_key == "repo_description") {
                if (row.repo_index >= 0 && row.repo_index < static_cast<int>(draft_.repos.size())) {
                    const auto& repo = draft_.repos[static_cast<std::size_t>(row.repo_index)];
                    const std::string& val = row.enum_key == "repo_name"
                                                 ? repo.name
                                                 : (row.enum_key == "repo_path" ? repo.path : repo.description);
                    if (val.empty()) {
                        return settings_value_label("empty", "(empty)");
                    }
                    if (row.enum_key == "repo_path") {
                        const PanelRect p = panel_rect();
                        const int vw = std::max(12, content_right_x(p) - (nav_width() + 2 + key_col_width()) - 2);
                        return middle_ellipsize(abbreviate_home_path(val), vw);
                    }
                    return val;
                }
            }
            if (row.enum_key == "source_title" && row.source_index >= 0 &&
                row.source_index < static_cast<int>(sources_.sources.size())) {
                const auto& src = sources_.sources[static_cast<std::size_t>(row.source_index)];
                return src.title.empty() ? src.id : src.title;
            }
            if (row.enum_key == "session_name") {
                return draft_.session_name.empty() ? settings_value_label("empty", "(empty)") : draft_.session_name;
            }
            if (row.enum_key == "project_model") {
                const std::string global_model = draft_.model.empty() ? draft_.model_default : draft_.model;
                const std::string global_disp = global_model.empty() ? settings_value_label("empty", "(empty)")
                                                                     : model_value_with_thinking(global_model);
                if (draft_.project_model.empty()) {
                    return "inherit (" + global_disp + ")";
                }
                return model_value_with_thinking(draft_.project_model) + " (override)";
            }
            if (row.enum_key == "project_council_actors") {
                if (!draft_.project_council_actors_set) {
                    if (draft_.council_actors.empty()) {
                        return "inherit (none)";
                    }
                    std::string joined;
                    for (std::size_t i = 0; i < draft_.council_actors.size(); ++i) {
                        if (i > 0) {
                            joined += ", ";
                        }
                        joined += draft_.council_actors[i];
                    }
                    return "inherit (" + joined + ")";
                }
                if (draft_.project_council_actors.empty()) {
                    return "(none) (override)";
                }
                std::string joined;
                for (std::size_t i = 0; i < draft_.project_council_actors.size(); ++i) {
                    if (i > 0) {
                        joined += ", ";
                    }
                    joined += draft_.project_council_actors[i];
                }
                return joined + " (override)";
            }
            if (row.enum_key == "model") {
                const std::string model = draft_.model.empty() ? draft_.model_default : draft_.model;
                return model.empty() ? settings_value_label("empty", "(empty)") : model_value_with_thinking(model);
            }
            if (row.enum_key == "stt_model") {
                return draft_.stt_model.empty() ? settings_value_label("driver_default", "(driver default)")
                                                 : draft_.stt_model;
            }
            if (row.enum_key == "stt_base_url") {
                return draft_.stt_base_url.empty() ? settings_value_label("empty", "(empty)") : draft_.stt_base_url;
            }
            if (row.enum_key == "stt_api_key_env") {
                return draft_.stt_api_key_env.empty() ? settings_value_label("empty", "(empty)") : draft_.stt_api_key_env;
            }
            if (row.enum_key == "stt_command") {
                return draft_.stt_command.empty() ? settings_value_label("empty", "(empty)") : draft_.stt_command;
            }
            if (row.enum_key == "tts_model") {
                return draft_.tts_model.empty() ? settings_value_label("driver_default", "(driver default)")
                                                 : draft_.tts_model;
            }
            if (row.enum_key == "tts_voice") {
                return draft_.tts_voice.empty() ? settings_value_label("driver_default", "(driver default)")
                                                 : draft_.tts_voice;
            }
            if (row.enum_key == "tts_base_url") {
                return draft_.tts_base_url.empty() ? settings_value_label("empty", "(empty)") : draft_.tts_base_url;
            }
            if (row.enum_key == "tts_api_key_env") {
                return draft_.tts_api_key_env.empty() ? settings_value_label("empty", "(empty)") : draft_.tts_api_key_env;
            }
            if (row.enum_key == "tts_command") {
                return draft_.tts_command.empty() ? settings_value_label("empty", "(empty)") : draft_.tts_command;
            }
            if (row.enum_key == "stt_capture_device") {
                return draft_.stt_capture_device.empty()
                           ? settings_value_label("capture_device_default", "default")
                           : draft_.stt_capture_device;
            }
            if (row.enum_key == "key_open_theme_picker") {
                return draft_.key_open_theme_picker.empty() ? "Ctrl+T" : draft_.key_open_theme_picker;
            }
            if (row.enum_key == "vim_escape_sequence") {
                return draft_.vim_escape_sequence.empty() ? "jk" : draft_.vim_escape_sequence;
            }
            if (row.enum_key == "leader_key") {
                return draft_.leader_key.empty() ? "Space" : draft_.leader_key;
            }
            if (permission_rule_index(row.enum_key) >= 0) {
                const int index = row.permission_index;
                if (editing_text_ && text_edit_target_ == row.enum_key) {
                    return text_edit_buffer_ + "|";
                }
                if (index < 0 || index >= static_cast<int>(draft_.permissions.size())) {
                    return "";
                }
                const auto& rule = draft_.permissions[static_cast<std::size_t>(index)];
                return rule.resource + "  " + rule.effect;
            }
            if (row.enum_key == "system_prompt_extra") {
                if (draft_.system_prompt_extra.empty()) {
                    return settings_value_label("empty", "(empty)");
                }
                const std::size_t n = draft_.system_prompt_extra.size();
                std::string preview = draft_.system_prompt_extra;
                if (tuinator::text_display_width(preview) > 28) {
                    const std::size_t bytes = tuinator::text_byte_length_for_width(preview, 27);
                    preview = bytes > 0 ? preview.substr(0, bytes) + "…" : "…";
                }
                std::replace(preview.begin(), preview.end(), '\n', ' ');
                return preview + " (" + ui_format(settings_value_label("chars_suffix", "{count} chars"), "count",
                                                   std::to_string(n)) +
                       ")";
            }
            return "";
        case Row::Kind::ProviderCycle: {
            if (row.enum_key == "project_provider") {
                const std::string base_id = draft_.project_default_provider.empty() ? provider_display_id()
                                                                                    : draft_.project_default_provider;
                auto label_for = [&](const std::string& id) -> std::string {
                    for (std::size_t i = 0; i < draft_.provider_options.size(); ++i) {
                        if (draft_.provider_options[i] == id && i < draft_.provider_labels.size() &&
                            !draft_.provider_labels[i].empty()) {
                            return draft_.provider_labels[i];
                        }
                    }
                    return id;
                };
                if (draft_.project_provider.empty()) {
                    return "inherit (" + label_for(base_id) + ")";
                }
                return label_for(draft_.project_provider) + " (override)";
            }
            std::string id = provider_display_id();
            for (std::size_t i = 0; i < draft_.provider_options.size(); ++i) {
                if (draft_.provider_options[i] == id && i < draft_.provider_labels.size() &&
                    !draft_.provider_labels[i].empty()) {
                    return draft_.provider_labels[i];
                }
            }
            return id;
        }
        case Row::Kind::FixedValue:
            if (row.enum_key == "sources_pinned_budget") {
                std::string text = taiji::sources_ui::format_pinned_budget(sources_.pinned_chars, sources_.max_pinned_chars);
                if (sources_.max_pinned_chars > 0 && sources_.pinned_chars > sources_.max_pinned_chars) {
                    text += " (truncated)";
                }
                return text;
            }
            if (row.enum_key == "sources_none") {
                return "(no sources added yet)";
            }
            if (row.enum_key == "artifacts_none") {
                return "(no artifacts yet)";
            }
            if (row.enum_key == "artifact_file" && row.artifact_index >= 0 &&
                row.artifact_index < static_cast<int>(artifacts_.artifacts.size())) {
                return taiji::sources_ui::abbreviate_home_path(
                    artifacts_.artifacts[static_cast<std::size_t>(row.artifact_index)].abs_path);
            }
            if (row.enum_key == "artifact_meta" && row.artifact_index >= 0 &&
                row.artifact_index < static_cast<int>(artifacts_.artifacts.size())) {
                const auto& art = artifacts_.artifacts[static_cast<std::size_t>(row.artifact_index)];
                std::string meta = "v" + std::to_string(art.version) + " · " +
                                   taiji::artifacts_ui::format_bytes_compact(art.size_bytes);
                if (const std::string ts = taiji::artifacts_ui::format_artifact_timestamp(art.created_at);
                    !ts.empty()) {
                    meta += " · " + ts;
                }
                if (!art.chat_id.empty() && !taiji::artifacts_ui::is_numeric_timestamp_id(art.chat_id)) {
                    meta += " · " + art.chat_id;
                }
                if (!art.model.empty()) {
                    meta += " · " + art.model;
                }
                return meta;
            }
            if (row.enum_key == "sources_unavailable") {
                return "(notebook projects only)";
            }
            if (row.enum_key == "global_packs_none") {
                return "(none in ~/.config/taiji/packs)";
            }
            if (row.enum_key == "source_file" && row.source_index >= 0 &&
                row.source_index < static_cast<int>(sources_.sources.size())) {
                const auto& src = sources_.sources[static_cast<std::size_t>(row.source_index)];
                const std::string raw_path = src.origin_path.empty() ? src.file_path : src.origin_path;
                const PanelRect p = panel_rect();
                const int vw = std::max(12, content_right_x(p) - (nav_width() + 2 + key_col_width()) - 2);
                return middle_ellipsize(taiji::sources_ui::abbreviate_home_path(raw_path), vw);
            }
            if (row.enum_key == "source_status" && row.source_index >= 0 &&
                row.source_index < static_cast<int>(sources_.sources.size())) {
                const auto& src = sources_.sources[static_cast<std::size_t>(row.source_index)];
                if (src.is_error()) {
                    return src.error_msg.empty() ? "error" : src.error_msg;
                }
                return "ready · " + std::to_string(src.line_count) + " lines · ~" +
                       taiji::sources_ui::format_compact_count(src.token_estimate) + " tok";
            }
            if (row.enum_key == "context_window") {
                if (model_context_limit_fixed()) {
                    return format_context_window(draft_.model_catalog_context);
                }
                return format_context_window(draft_.context_window);
            }
            if (row.enum_key == "council_actors_summary") {
                if (draft_.council_actors.empty()) {
                    return settings_empty_label("council_actors_none", "(use /council add <id>)");
                }
                std::string joined;
                for (std::size_t i = 0; i < draft_.council_actors.size(); ++i) {
                    if (i > 0) {
                        joined += ", ";
                    }
                    joined += draft_.council_actors[i];
                }
                return joined;
            }
            if (row.enum_key == "web_qr_url") {
                if (!web_admin_.running) {
                    return "(server stopped)";
                }
                return web_admin_.qr_mode == "admin_pair" ? web_admin_.admin_pair_url : web_admin_.login_url;
            }
            if (row.enum_key == "web_pending_empty" || row.enum_key == "web_accounts_empty") {
                return "";
            }
            return "";
        case Row::Kind::IntValue:
            if (editing_text_ && text_edit_target_ == row.enum_key) {
                return text_edit_buffer_ + "█";
            }
            if (row.enum_key == "project_max_tokens") {
                if (!draft_.project_max_tokens.has_value()) {
                    const int base = draft_.max_tokens_set ? draft_.max_tokens : draft_.max_tokens_default;
                    return "inherit (" + std::to_string(base) + ")";
                }
                return std::to_string(*draft_.project_max_tokens) + " (override)";
            }
            if (row.enum_key == "project_context_window") {
                if (!draft_.project_context_window.has_value()) {
                    const int base = draft_.context_window_set ? draft_.context_window : draft_.context_window_default;
                    return "inherit (" + format_context_window(base) + ")";
                }
                return format_context_window(*draft_.project_context_window) + " (override)";
            }
            if (row.enum_key == "project_max_steps") {
                if (!draft_.project_max_steps_override.has_value()) {
                    const int base = draft_.project_max_steps > 0 ? draft_.project_max_steps : draft_.max_steps;
                    return "inherit (" + std::to_string(base) + ")";
                }
                return std::to_string(*draft_.project_max_steps_override) + " (override)";
            }
            if (row.enum_key == "context_window") {
                if (!draft_.context_window_set) {
                    return format_context_window(draft_.context_window_default) + " " +
                           settings_value_label("default_paren", "(default)");
                }
                return format_context_window(draft_.context_window);
            }
            if (row.enum_key == "max_steps") {
                return std::to_string(draft_.max_steps);
            }
            if (row.enum_key == "max_tokens") {
                if (!draft_.max_tokens_set) {
                    return std::to_string(draft_.max_tokens_default) + " " +
                           settings_value_label("default_paren", "(default)");
                }
                return std::to_string(draft_.max_tokens);
            }
            if (row.enum_key == "stt_sample_rate") {
                return std::to_string(draft_.stt_sample_rate) + " Hz";
            }
            if (row.enum_key == "call_silence_ms") {
                return std::to_string(draft_.call_silence_ms) + " ms";
            }
            if (row.enum_key == "call_echo_cooldown_ms") {
                return std::to_string(draft_.call_echo_cooldown_ms) + " ms";
            }
            if (row.enum_key == "thought_max_chars") {
                if (draft_.thought_max_chars <= 0) {
                    return settings_value_label("unlimited", "0 (unlimited)");
                }
                return std::to_string(draft_.thought_max_chars);
            }
            return "";
        case Row::Kind::PercentBar:
            if (row.enum_key == "user_message_max_width_pct") {
                return std::to_string(draft_.user_message_max_width_pct) + "%";
            }
            if (row.enum_key == "assistant_message_max_width_pct") {
                return std::to_string(draft_.assistant_message_max_width_pct) + "%";
            }
            return "";
        case Row::Kind::FloatValue:
            if (editing_text_ && text_edit_target_ == row.enum_key) {
                return text_edit_buffer_ + "█";
            }
            if (row.enum_key == "project_temperature") {
                if (!draft_.project_temperature.has_value()) {
                    const double base = draft_.temperature_set ? draft_.temperature : draft_.temperature_default;
                    return "inherit (" + format_float(base) + ")";
                }
                return format_float(*draft_.project_temperature) + " (override)";
            }
            if (row.enum_key == "stt_silence_level") {
                if (draft_.stt_silence_level <= 0.f) {
                    return settings_value_label("silence_off", "0 (off)");
                }
                return format_float(draft_.stt_silence_level);
            }
            if (row.enum_key == "tts_speed") {
                return format_float(draft_.tts_speed > 0.f ? draft_.tts_speed : 1.0f) + "x";
            }
            if (!draft_.temperature_set) {
                return format_float(draft_.temperature_default) + " " +
                       settings_value_label("default_paren", "(default)");
            }
            return format_float(draft_.temperature);
        case Row::Kind::EnumCycle:
            if (row.enum_key == "global_source_override" && row.source_index >= 0 &&
                row.source_index < static_cast<int>(sources_.global_sources.size())) {
                const auto& gs = sources_.global_sources[static_cast<std::size_t>(row.source_index)];
                const std::string eff = taiji::sources_ui::source_mode_badge(gs);
                if (!gs.overridden) {
                    return "inherit (" + eff + ")";
                }
                if (gs.mode == "off") {
                    return "OFF (override)";
                }
                return eff + " (override)";
            }
            if (row.enum_key == "project_decisions_enabled") {
                if (!draft_.project_decisions_enabled.has_value()) {
                    return std::string("inherit (") + settings_bool_label(draft_.decisions_enabled) + ")";
                }
                return settings_bool_label(*draft_.project_decisions_enabled) + " (override)";
            }
            if (row.enum_key == "project_memory_enabled") {
                if (!draft_.project_memory_enabled.has_value()) {
                    return std::string("inherit (") + settings_bool_label(draft_.memory_enabled) + ")";
                }
                return settings_bool_label(*draft_.project_memory_enabled) + " (override)";
            }
            if (row.enum_key == "project_council_enabled") {
                if (!draft_.project_council_enabled.has_value()) {
                    return std::string("inherit (") + settings_bool_label(draft_.council_enabled) + ")";
                }
                return settings_bool_label(*draft_.project_council_enabled) + " (override)";
            }
            if (row.enum_key == "project_chain_of_thought") {
                if (draft_.project_chain_of_thought_override.empty()) {
                    const std::string base = draft_.project_chain_of_thought.empty() ? draft_.chain_of_thought
                                                                                     : draft_.project_chain_of_thought;
                    return "inherit (" + settings_cot_label(base) + ")";
                }
                return settings_cot_label(draft_.project_chain_of_thought_override) + " (override)";
            }
            if (row.enum_key == "repo_preset" && row.repo_index >= 0 &&
                row.repo_index < static_cast<int>(draft_.repos.size())) {
                return repo_preset_display_label(draft_,
                                                 draft_.repos[static_cast<std::size_t>(row.repo_index)].preset);
            }
            if (row.enum_key == "source_mode" && row.source_index >= 0 &&
                row.source_index < static_cast<int>(sources_.sources.size())) {
                const std::string& m = sources_.sources[static_cast<std::size_t>(row.source_index)].mode;
                if (m == "pin") {
                    return "PIN";
                }
                if (m == "off") {
                    return "OFF";
                }
                return "IDX";
            }
            if (row.enum_key == "repo_tool_effect" && row.repo_index >= 0 &&
                row.repo_index < static_cast<int>(draft_.repos.size())) {
                const auto& tools = draft_.repos[static_cast<std::size_t>(row.repo_index)].tools;
                const auto it = tools.find(row.repo_tool_name);
                const std::string val = it == tools.end() ? "" : it->second;
                return val.empty() ? "inherit" : val;
            }
            if (row.enum_key == "chain_of_thought") {
                return settings_cot_label(draft_.chain_of_thought);
            }
            if (row.enum_key == "stream_pacing") {
                if (draft_.stream_pacing.empty()) {
                    return ui_settings_option("stream_pacing", "off", "off");
                }
                return ui_settings_option("stream_pacing", draft_.stream_pacing, draft_.stream_pacing);
            }
            if (row.enum_key == "turn_metrics_preset") {
                const std::string preset = normalize_metrics(draft_.turn_metrics_preset);
                return ui_settings_option("turn_metrics_preset", preset, preset);
            }
            if (row.enum_key == "tool_labels_locale") {
                const std::string name = ui_locale_display_name(draft_.tool_labels_locale);
                return name.empty() ? draft_.tool_labels_locale : name;
            }
            if (row.enum_key == "ui_theme") {
                return draft_.ui_theme;
            }
            if (row.enum_key == "ui_locale") {
                const std::string name = ui_locale_display_name(draft_.ui_locale);
                return name.empty() ? draft_.ui_locale : name;
            }
            if (row.enum_key == "ui_corners") {
                const std::string corners =
                    (draft_.ui_corners == "rounded" || draft_.ui_corners == "flat") ? draft_.ui_corners : "square";
                return ui_settings_option("ui_corners", corners, corners);
            }
            if (row.enum_key == "context_bar_style") {
                const std::string style = (draft_.context_bar_style == "line" || draft_.context_bar_style == "block" ||
                                           draft_.context_bar_style == "braille" || draft_.context_bar_style == "ascii")
                                              ? draft_.context_bar_style
                                              : "subcell";
                return ui_settings_option("context_bar_style", style, style);
            }
            if (row.enum_key == "tool_call_density") {
                return ui_settings_option("tool_call_density", draft_.tool_call_density, draft_.tool_call_density);
            }
            if (row.enum_key == "file_diff_layout") {
                return ui_settings_option("file_diff_layout", draft_.file_diff_layout, draft_.file_diff_layout);
            }
            if (row.enum_key == "tool_expand_sections") {
                const std::string section =
                    tool_expand_sections_id(draft_.tool_expand_show_parameters, draft_.tool_expand_show_result);
                return ui_settings_option("tool_expand_sections", section, section);
            }
            if (row.enum_key == "tool_expand_args_format") {
                const std::string fmt =
                    draft_.tool_expand_args_format == "json" ? "json" : "pretty";
                return ui_settings_option("tool_expand_args_format", fmt, fmt);
            }
            if (row.enum_key == "tool_expand_result_format") {
                const std::string fmt =
                    draft_.tool_expand_result_format == "json" ? "json" : "text";
                return ui_settings_option("tool_expand_result_format", fmt, fmt);
            }
            if (row.enum_key == "activity_spacing_lines") {
                const std::string value = std::to_string(ui_clamp_spacing_lines(draft_.activity_spacing_lines));
                return ui_settings_option("spacing_lines", value, value);
            }
            if (row.enum_key == "message_spacing_lines") {
                const std::string value = std::to_string(ui_clamp_spacing_lines(draft_.message_spacing_lines));
                return ui_settings_option("spacing_lines", value, value);
            }
            if (row.enum_key == "presentation") {
                return settings_presentation_label(draft_.presentation);
            }
            if (row.enum_key == "user_message_style") {
                return settings_message_style_label(draft_.user_message_style);
            }
            if (row.enum_key == "assistant_message_style") {
                return settings_message_style_label(draft_.assistant_message_style);
            }
            if (row.enum_key == "user_message_align") {
                return settings_message_align_label(draft_.user_message_align);
            }
            if (row.enum_key == "assistant_message_align") {
                return settings_message_align_label(draft_.assistant_message_align);
            }
            if (row.enum_key == "auto_compact_context_pct") {
                if (draft_.auto_compact_context_pct <= 0) {
                    return ui_settings_option("auto_compact", "off", "off");
                }
                return std::to_string(draft_.auto_compact_context_pct) + "%";
            }
            if (row.enum_key == "chat_width") {
                return ui_settings_option("chat_width", draft_.chat_width, draft_.chat_width);
            }
            if (row.enum_key == "keybinding_style") {
                return ui_keybinding_style_label(ui_parse_keybinding_style(draft_.keybinding_style));
            }
            if (row.enum_key == "message_time_clock") {
                const std::string clock = draft_.message_time_clock == "12h" ? "12h" : "24h";
                return ui_settings_option("message_time_clock", clock, clock);
            }
            if (row.enum_key == "stt_backend") {
                return draft_.stt_backend.empty() ? "auto" : draft_.stt_backend;
            }
            if (row.enum_key == "stt_driver") {
                return stt_driver_display();
            }
            if (row.enum_key == "stt_model") {
                return draft_.stt_model.empty() ? settings_value_label("driver_default", "(driver default)")
                                                 : draft_.stt_model;
            }
            if (row.enum_key == "stt_language") {
                return settings_stt_language_label(draft_.stt_language);
            }
            if (row.enum_key == "stt_indicator_mode") {
                return draft_.stt_indicator_mode == "text" ? "Text" : "Visual";
            }
            if (row.enum_key == "tts_backend") {
                return draft_.tts_backend.empty() ? "auto" : draft_.tts_backend;
            }
            if (row.enum_key == "tts_driver") {
                return tts_driver_display();
            }
            if (row.enum_key == "tts_model") {
                return draft_.tts_model.empty() ? settings_value_label("driver_default", "(driver default)")
                                                 : draft_.tts_model;
            }
            if (row.enum_key == "tts_voice") {
                return draft_.tts_voice.empty() ? settings_value_label("driver_default", "(driver default)")
                                                 : draft_.tts_voice;
            }
            if (row.enum_key == "tts_language") {
                return settings_stt_language_label(draft_.tts_language);
            }
            if (row.enum_key == "stt_quality") {
                if (draft_.stt_quality.empty()) {
                    return ui_settings_option("stt_quality", "default", "(default)");
                }
                return ui_settings_option("stt_quality", draft_.stt_quality, draft_.stt_quality);
            }
            if (row.enum_key == "call_barge_in") {
                return enum_option_display_label(row, draft_.call_barge_in);
            }
            if (row.enum_key == "web_qr_mode") {
                return web_admin_.qr_mode == "admin_pair" ? "Admin (Direct)" : "Normal (Login)";
            }
            return "";
        case Row::Kind::BoolToggle:
            if (row.enum_key == "web_lan_server") {
                if (!web_admin_.running) {
                    return settings_bool_label(false);
                }
                return web_admin_.managed_by_tui ? "on (TUI)" : "on (external)";
            }
            if (row.enum_key == "web_allow_signup") {
                return settings_bool_label(web_admin_.allow_signup);
            }
            if (row.enum_key == "decisions_enabled") {
                return settings_bool_label(draft_.decisions_enabled);
            }
            if (row.enum_key == "memory_enabled") {
                return settings_bool_label(draft_.memory_enabled);
            }
            if (row.enum_key == "council_enabled") {
                return settings_bool_label(draft_.council_enabled);
            }
            if (row.enum_key == "turn_metrics_show_actions") {
                return settings_bool_label(draft_.turn_metrics_show_actions);
            }
            if (row.enum_key == "activity_show_pipeline_title") {
                return settings_bool_label(draft_.activity_show_pipeline_title);
            }
            if (row.enum_key == "code_block_wrap") {
                return settings_bool_label(draft_.code_block_wrap);
            }
            if (row.enum_key == "sticky_user_message") {
                return settings_bool_label(draft_.sticky_user_message);
            }
            if (row.enum_key == "user_message_fill_background") {
                return settings_bool_label(draft_.user_message_fill_background);
            }
            if (row.enum_key == "assistant_message_fill_background") {
                return settings_bool_label(draft_.assistant_message_fill_background);
            }
            if (row.enum_key == "reduce_motion") {
                return settings_bool_label(draft_.reduce_motion);
            }
            if (row.enum_key == "message_timestamps") {
                return settings_bool_label(draft_.message_timestamps);
            }
            if (row.enum_key == "stt_enabled") {
                return settings_bool_label(draft_.stt_enabled);
            }
            if (row.enum_key == "tts_enabled") {
                return settings_bool_label(draft_.tts_enabled);
            }
            if (row.enum_key == "stt_trim_silence") {
                return settings_bool_label(draft_.stt_trim_silence);
            }
            if (row.enum_key == "call_enabled") {
                return settings_bool_label(draft_.call_enabled);
            }
            if (row.enum_key == "call_voice_prompt") {
                return settings_bool_label(draft_.call_voice_prompt);
            }
            if (row.enum_key == "call_tool_chime") {
                return settings_bool_label(draft_.call_tool_chime);
            }
            if (row.enum_key == "global_pack_toggle" && row.global_pack_index >= 0 &&
                row.global_pack_index < static_cast<int>(sources_.global_packs.size())) {
                const auto& gp = sources_.global_packs[static_cast<std::size_t>(row.global_pack_index)];
                const std::string nlabel = std::to_string(gp.node_count) + (gp.node_count == 1 ? " node" : " nodes");
                if (surface_ == Surface::Personal) {
                    return nlabel;
                }
                return (gp.enabled ? "● On" : "○ Off") + std::string(" · ") + nlabel;
            }
            return settings_bool_label(false);
        case Row::Kind::MCPToggle: {
            const std::string& name = draft_.mcp_available[row.mcp_index];
            const bool on =
                std::find(draft_.mcp_enabled.begin(), draft_.mcp_enabled.end(), name) != draft_.mcp_enabled.end();
            return settings_bool_label(on);
        }
        case Row::Kind::MCPToolToggle: {
            const bool allowed = !mcp_tool_denied(row.mcp_tool_server, row.mcp_tool_name);
            return ui_settings_option("mcp_tool_state", allowed ? "allowed" : "blocked",
                                      allowed ? "allowed" : "blocked");
        }
        case Row::Kind::BuiltinToolToggle: {
            const std::string target = "permtool:" + row.builtin_tool_name;
            if (editing_text_ && text_edit_target_ == target) {
                return text_edit_buffer_ + "|";
            }
            const std::string effect = tool_star_effect(draft_, row.builtin_tool_name);
            const std::string extra = tool_extra_rules(draft_, row.builtin_tool_name);
            if (extra.empty()) {
                return effect;
            }
            return effect + "  " + extra;
        }
        case Row::Kind::SkillAllowToggle: {
            const std::string& name = draft_.skills_available[row.skill_index];
            const std::string state = skill_state(name);
            return ui_settings_option("skill_state", state, state);
        }
        case Row::Kind::PackAllowToggle: {
            if (row.pack_index < 0 || row.pack_index >= static_cast<int>(draft_.packs_available.size())) {
                return "";
            }
            const std::string& name = draft_.packs_available[static_cast<std::size_t>(row.pack_index)];
            return settings_bool_label(pack_enabled(name));
        }
        case Row::Kind::PresetCombo: {
            if (!draft_.preset.empty()) {
                return settings_presentation_label(draft_.preset);
            }
            if (!draft_.template_id.empty()) {
                return settings_template_label(draft_, draft_.template_id);
            }
            return settings_presentation_label(draft_.presentation);
        }
        case Row::Kind::Action: {
                    if (row.enum_key == "web_show_qr") {
                return web_admin_.running ? "Open QR" : "Start & Open QR";
            }
            if (row.enum_key == "web_revoke_paired") {
                return "Revoke (" + std::to_string(web_admin_.paired_devices_count) + ")";
            }
            if (row.enum_key == "repo_toggle" && row.repo_index >= 0 &&
                row.repo_index < static_cast<int>(draft_.repos.size())) {
                const auto& repo = draft_.repos[static_cast<std::size_t>(row.repo_index)];
                std::string summary = repo.exists ? repo_preset_short_badge(repo.preset) : "!";
                if (repo.is_git) {
                    summary += " · [git]";
                }
                if (!repo.path.empty()) {
                    const PanelRect p = panel_rect();
                    const int vw = std::max(12, content_right_x(p) - (nav_width() + 2 + key_col_width()) - 2);
                    const int remaining = vw - tuinator::text_display_width(summary) - 6;
                    if (remaining >= 10) {
                        summary += " · " + middle_ellipsize(abbreviate_home_path(repo.path), remaining);
                    }
                }
                return summary;
            }
            if (row.enum_key == "repo_tools_toggle") {
                return "";
            }
            if (row.enum_key == "repo_remove") {
                if (confirm_remove_repo_ == row.repo_index) {
                    return "Confirm Remove (y/n)";
                }
                return "Remove Repo";
            }
            if (row.enum_key == "repo_add") {
                return "+ Add";
            }
            if (row.enum_key == "source_toggle" && row.source_index >= 0 &&
                row.source_index < static_cast<int>(sources_.sources.size())) {
                const auto& src = sources_.sources[static_cast<std::size_t>(row.source_index)];
                return taiji::sources_ui::source_mode_badge(src) + " · ~" +
                       taiji::sources_ui::format_compact_count(src.token_estimate) + " tok · " + src.kind;
            }
            if (row.enum_key == "artifact_toggle" && row.artifact_index >= 0 &&
                row.artifact_index < static_cast<int>(artifacts_.artifacts.size())) {
                const auto& art = artifacts_.artifacts[static_cast<std::size_t>(row.artifact_index)];
                return "v" + std::to_string(art.version) + " · " +
                       taiji::artifacts_ui::format_bytes_compact(art.size_bytes);
            }
            if (row.enum_key == "artifact_preview" && row.artifact_index >= 0 &&
                row.artifact_index < static_cast<int>(artifacts_.artifacts.size())) {
                const auto& art = artifacts_.artifacts[static_cast<std::size_t>(row.artifact_index)];
                return art.is_binary_media() ? "Open Externally" : "Preview";
            }
            if (row.enum_key == "artifact_promote") {
                return "Promote to Source";
            }
            if (row.enum_key == "artifact_remove") {
                if (confirm_remove_artifact_ == row.artifact_index) {
                    return "Confirm Remove (y/n)";
                }
                return "Remove Artifact";
            }
            if (row.enum_key == "source_preview") {
                return "Preview";
            }
            if (row.enum_key == "source_reindex") {
                return "Reindex";
            }
            if (row.enum_key == "project_pack_toggle" && row.global_pack_index >= 0 &&
                row.global_pack_index < static_cast<int>(sources_.project_packs.size())) {
                const auto& pp = sources_.project_packs[static_cast<std::size_t>(row.global_pack_index)];
                std::string s = std::to_string(pp.node_count) + (pp.node_count == 1 ? " node" : " nodes");
                if (pp.read_only) {
                    s += " · [RO]";
                }
                return s;
            }
            if (row.enum_key == "global_pack_toggle" && row.global_pack_index >= 0 &&
                row.global_pack_index < static_cast<int>(sources_.global_packs.size())) {
                const auto& gp = sources_.global_packs[static_cast<std::size_t>(row.global_pack_index)];
                return std::to_string(gp.node_count) + (gp.node_count == 1 ? " node" : " nodes");
            }
            if (row.enum_key == "pack_node_row") {
                const auto& list = row.pack_is_project ? sources_.project_packs : sources_.global_packs;
                if (row.global_pack_index >= 0 && row.global_pack_index < static_cast<int>(list.size())) {
                    const auto& pack = list[static_cast<std::size_t>(row.global_pack_index)];
                    if (row.pack_node_index >= 0 && row.pack_node_index < static_cast<int>(pack.nodes.size())) {
                        const auto& n = pack.nodes[static_cast<std::size_t>(row.pack_node_index)];
                        std::string v = taiji::sources_ui::injection_short_badge(n.injection) + " · " +
                                        taiji::sources_ui::format_node_size(n.token_estimate, n.char_count);
                        if (n.read_only || pack.read_only) {
                            v += " · [RO]";
                        }
                        if (!n.description.empty()) {
                            v += " · " + n.description;
                        } else if (!n.keywords.empty()) {
                            v += " · " + n.keywords[0];
                            for (std::size_t k = 1; k < n.keywords.size() && k < 3; ++k) {
                                v += ", " + n.keywords[k];
                            }
                        }
                        return v;
                    }
                }
                return "";
            }
            if (row.enum_key == "source_remove") {
                if (confirm_remove_source_ == row.source_index) {
                    return "Confirm Remove (y/n)";
                }
                return "Remove Source";
            }
            if (row.enum_key == "source_add") {
                return "+ Add Source";
            }
            if (row.enum_key == "project_instructions_edit") {
                return "View/Edit";
            }
            if (row.enum_key == "web_create_user") {
                return "+ Add";
            }
            if (row.enum_key == "web_pending_tree" || row.enum_key == "web_accounts_tree") {
                return "";
            }
            if (row.enum_key == "web_pending_user" && row.web_user_index >= 0 &&
                row.web_user_index < static_cast<int>(web_admin_.users.size())) {
                const auto& u = web_admin_.users[static_cast<std::size_t>(row.web_user_index)];
                if (u.pending_action == "approve_admin") {
                    return "Approve (Admin)";
                }
                if (u.pending_action == "reject") {
                    return "Reject";
                }
                return "Approve (Chats)";
            }
            if (row.enum_key == "web_account_user" && row.web_user_index >= 0 &&
                row.web_user_index < static_cast<int>(web_admin_.users.size())) {
                const auto& u = web_admin_.users[static_cast<std::size_t>(row.web_user_index)];
                return u.role == "admin" ? "Admin" : "Chats only";
            }
            return "";
        }
        default:
            return "";
    }
}

std::string SettingsModal::enum_option_display_label(const Row& row, const std::string& raw) const {
    if (row.enum_key == "chain_of_thought") {
        return settings_cot_label(raw);
    }
    if (row.enum_key == "stream_pacing") {
        return ui_settings_option("stream_pacing", raw.empty() ? "off" : raw, raw.empty() ? "off" : raw);
    }
    if (row.enum_key == "turn_metrics_preset") {
        const std::string preset = normalize_metrics(raw);
        return ui_settings_option("turn_metrics_preset", preset, preset);
    }
    if (row.enum_key == "tool_labels_locale" || row.enum_key == "ui_locale") {
        const std::string name = ui_locale_display_name(raw);
        return name.empty() ? raw : name;
    }
    if (row.enum_key == "ui_theme") {
        return raw;
    }
    if (row.enum_key == "ui_corners") {
        const std::string corners = (raw == "rounded" || raw == "flat") ? raw : "square";
        return ui_settings_option("ui_corners", corners, corners);
    }
    if (row.enum_key == "context_bar_style") {
        const std::string style =
            (raw == "line" || raw == "block" || raw == "braille" || raw == "ascii") ? raw : "subcell";
        return ui_settings_option("context_bar_style", style, style);
    }
    if (row.enum_key == "tool_call_density") {
        return ui_settings_option("tool_call_density", raw, raw);
    }
    if (row.enum_key == "file_diff_layout") {
        return ui_settings_option("file_diff_layout", raw, raw);
    }
    if (row.enum_key == "tool_expand_sections") {
        return ui_settings_option("tool_expand_sections", raw, raw);
    }
    if (row.enum_key == "tool_expand_args_format") {
        const std::string fmt = raw == "json" ? "json" : "pretty";
        return ui_settings_option("tool_expand_args_format", fmt, fmt);
    }
    if (row.enum_key == "tool_expand_result_format") {
        const std::string fmt = raw == "json" ? "json" : "text";
        return ui_settings_option("tool_expand_result_format", fmt, fmt);
    }
    if (row.enum_key == "activity_spacing_lines" || row.enum_key == "message_spacing_lines") {
        return ui_settings_option("spacing_lines", raw, raw);
    }
    if (row.enum_key == "presentation") {
        return settings_presentation_label(raw);
    }
    if (row.enum_key == "user_message_style" || row.enum_key == "assistant_message_style") {
        return settings_message_style_label(raw);
    }
    if (row.enum_key == "user_message_align" || row.enum_key == "assistant_message_align") {
        return settings_message_align_label(raw);
    }
    if (row.enum_key == "auto_compact_context_pct") {
        if (raw.empty() || raw == "off" || raw == "0") {
            return ui_settings_option("auto_compact", "off", "off");
        }
        return raw + "%";
    }
    if (row.enum_key == "chat_width") {
        return ui_settings_option("chat_width", raw, raw);
    }
    if (row.enum_key == "keybinding_style") {
        return ui_keybinding_style_label(ui_parse_keybinding_style(raw));
    }
    if (row.enum_key == "message_time_clock") {
        const std::string clock = raw == "12h" ? "12h" : "24h";
        return ui_settings_option("message_time_clock", clock, clock);
    }
    if (row.enum_key == "stt_driver") {
        for (std::size_t j = 0; j < draft_.stt_driver_options.size(); ++j) {
            if (draft_.stt_driver_options[j] == raw && j < draft_.stt_driver_labels.size() &&
                !draft_.stt_driver_labels[j].empty()) {
                return draft_.stt_driver_labels[j];
            }
        }
        return raw;
    }
    if (row.enum_key == "stt_model") {
        if (raw.empty()) {
            return settings_value_label("driver_default", "(driver default)");
        }
        return raw;
    }
    if (row.enum_key == "stt_language") {
        return settings_stt_language_label(raw);
    }
    if (row.enum_key == "stt_indicator_mode") {
        return raw == "text" ? "Text" : "Visual";
    }
    if (row.enum_key == "tts_driver") {
        for (std::size_t j = 0; j < draft_.tts_driver_options.size(); ++j) {
            if (draft_.tts_driver_options[j] == raw && j < draft_.tts_driver_labels.size() &&
                !draft_.tts_driver_labels[j].empty()) {
                return draft_.tts_driver_labels[j];
            }
        }
        return raw.empty() ? "(wuji default)" : raw;
    }
    if (row.enum_key == "tts_model") {
        return raw.empty() ? settings_value_label("driver_default", "(driver default)") : raw;
    }
    if (row.enum_key == "tts_voice") {
        return raw.empty() ? settings_value_label("driver_default", "(driver default)") : raw;
    }
    if (row.enum_key == "tts_language") {
        return settings_stt_language_label(raw);
    }
    if (row.enum_key == "stt_quality") {
        if (raw.empty()) {
            return ui_settings_option("stt_quality", "default", "(default)");
        }
        return ui_settings_option("stt_quality", raw, raw);
    }
    if (row.enum_key == "call_barge_in") {
        if (raw == "on") {
            return "Always on";
        }
        if (raw == "off") {
            return "Off (half-duplex)";
        }
        return "Auto (AEC only)";
    }
    if (row.enum_key == "web_qr_mode") {
        return raw == "admin_pair" ? "Admin (Direct)" : "Normal (Login)";
    }
    if (row.enum_key == "preset_combo") {
        if (raw == "preset:") {
            return settings_value_label("none_paren", "(none)");
        }
        if (raw.rfind("template:", 0) == 0) {
            return settings_template_label(draft_, raw.substr(9));
        }
        if (raw.rfind("preset:", 0) == 0) {
            return raw.substr(7);
        }
        if (raw.rfind("presentation:", 0) == 0) {
            return settings_presentation_label(raw.substr(13));
        }
    }
    return raw;
}

std::string SettingsModal::row_hint_text(const Row& row) const {
    if (!inline_error_.empty()) {
        return inline_error_;
    }
    if (recording_keybind_) {
        return "Press any key combination · Esc cancel";
    }
    if (row.enum_key == "web_revoke_paired" && web_admin_.paired_devices_count <= 0) {
        return "No paired admin devices to revoke.";
    }
    if (confirm_discard_) {
        return "Discard unsaved changes? [y] Discard  [n] Keep editing";
    }
    if (confirm_remove_source_ >= 0 && confirm_remove_source_ < static_cast<int>(sources_.sources.size())) {
        return "Remove source '" + sources_.sources[static_cast<std::size_t>(confirm_remove_source_)].title +
               "'? Press y/Enter to confirm, n/Esc to cancel";
    }
    if (confirm_remove_repo_ >= 0 && confirm_remove_repo_ < static_cast<int>(draft_.repos.size())) {
        return "Remove repo '" + draft_.repos[static_cast<std::size_t>(confirm_remove_repo_)].name +
               "'? Confirm (y/n)";
    }
    if (row.enum_key == "repo_toggle" && row.repo_index >= 0 &&
        row.repo_index < static_cast<int>(draft_.repos.size())) {
        const auto& repo = draft_.repos[static_cast<std::size_t>(row.repo_index)];
        if (repo.enabled) {
            const auto blocked = blocked_tools_for_repo_preset(draft_, repo.preset);
            if (!blocked.empty()) {
                return "Blocked by Tools: " + join_tool_names(blocked) +
                       (repo.path.empty() ? std::string{} : (" · " + repo.path));
            }
        }
        if (!repo.path.empty()) {
            return repo.path;
        }
        return "Enter/Space expands or collapses this repo. 'd'/Delete removes it.";
    }
    if (row.enum_key == "repo_name") {
        return "Enter edits the unique repo alias used by the agent (duplicates get -2, -3).";
    }
    if (row.enum_key == "repo_path" && row.repo_index >= 0 &&
        row.repo_index < static_cast<int>(draft_.repos.size())) {
        const std::string& p = draft_.repos[static_cast<std::size_t>(row.repo_index)].path;
        return p.empty() ? "Enter edits the directory path." : p;
    }
    if (row.enum_key == "repo_description") {
        return "Optional 1-line description included in the agent's repo manifest.";
    }
    if (row.enum_key == "repo_enabled") {
        return "Space/Enter enables or disables this repo for agent tools.";
    }
    if (row.enum_key == "repo_preset") {
        if (row.repo_index >= 0 && row.repo_index < static_cast<int>(draft_.repos.size())) {
            const auto blocked =
                blocked_tools_for_repo_preset(draft_, draft_.repos[static_cast<std::size_t>(row.repo_index)].preset);
            if (!blocked.empty()) {
                return "Blocked by Tools: " + join_tool_names(blocked) +
                       ". Re-enable them in Project Settings -> Tools.";
            }
        }
        return "Left/Right or Enter cycles Read-Only, Read+Edit, and Full/Shell.";
    }
    if (row.enum_key == "repo_remove") {
        return "Enter/Space or Delete/d removes this repo from the project.";
    }
    if (row.enum_key == "repo_add") {
        return "Enter/Space or 'a' adds a repo (opens folder picker).";
    }
    if (row.enum_key == "project_instructions_edit") {
        if (!draft_.project_instructions_path.empty()) {
            return "Left/Right picks View/Edit or Open in Editor (" +
                   abbreviate_home_path(draft_.project_instructions_path) + ").";
        }
        return "Left/Right picks View/Edit or Open in Editor.";
    }
    if (row.enum_key.rfind("project_", 0) == 0) {
        if (row.enum_key == "project_builtin_tool") {
            return "Left/Right/Space cycles inherit → allow → ask → deny. Backspace/r resets to inherit.";
        }
        if (row.enum_key == "project_mcp" || row.enum_key == "project_skill") {
            return "Left/Right/Space cycles override. Backspace/r resets to inherit.";
        }
        if (row_is_project_overridden(row)) {
            return "Overridden for this project. Press Backspace or r to reset to inherit.";
        }
        return "Inheriting global setting. Change value to override for this project.";
    }
    if (row.enum_key == "web_show_qr") {
        return web_admin_.running ? "Display the LAN login QR code."
                                  : "Start the local LAN server and display a login QR code.";
    }
    if (row.enum_key == "web_create_user") {
        return "Create a new web account · Enter create";
    }
    if (row.enum_key == "web_accounts_tree") {
        return "Enter expand/collapse · ←/→ collapse/expand";
    }
    if (row.enum_key == "web_account_user") {
        return "Open Manage account dialog · Enter manage";
    }
    if (row.enum_key == "web_pending_tree") {
        return "Enter expand/collapse pending profile requests.";
    }
    if (row.enum_key == "web_pending_user") {
        return "←/→ choose Approve or Reject · Enter confirm";
    }
    if (category_ == Category::WebUsers && !web_admin_.status_message.empty()) {
        return web_admin_.status_message;
    }
    if (row.enum_key == "permission_add" || permission_rule_index(row.enum_key) >= 0) {
        const std::string hint = ui_settings_row_hint("permission_rule", "");
        if (!hint.empty()) {
            return hint;
        }
        return "Enter edits action | resource. Left and right cycle ask, allow, and deny.";
    }
    if (row.kind == Row::Kind::Section) {
        return "";
    }
    if (row.enum_key == "context_window" && model_context_limit_fixed()) {
        return apply_settings_hint_placeholders(ui_settings_row_hint("context_window_fixed", ""));
    }
    if (row.kind == Row::Kind::MCPToggle) {
        return apply_settings_hint_placeholders(ui_settings_row_hint("mcp_toggle", ""));
    }
    if (row.kind == Row::Kind::MCPToolToggle) {
        const std::string desc = mcp_tool_description(row.mcp_tool_server, row.mcp_tool_name);
        if (!desc.empty()) {
            return desc;
        }
        return apply_settings_hint_placeholders(ui_settings_row_hint("mcp_tool_toggle", ""));
    }
    if (row.kind == Row::Kind::BuiltinToolToggle) {
        return "Left/right or Space: allow, ask, deny. Enter: edit exceptions, for example git push *=deny.";
    }
    if (row.kind == Row::Kind::SkillAllowToggle) {
        return apply_settings_hint_placeholders(ui_settings_row_hint("skill_toggle", ""));
    }
    if (row.kind == Row::Kind::PackAllowToggle) {
        return apply_settings_hint_placeholders(ui_settings_row_hint("pack_toggle",
                                                                    "Enable or disable context packs for this chat."));
    }
    return apply_settings_hint_placeholders(ui_settings_row_hint(row.enum_key, ""));
}

void SettingsModal::begin_value_edit(int row, const std::string& initial_buffer, bool replace_buffer) {
    if (!row_is_interactive(row) || editing_text_) {
        return;
    }
    const Row& r = rows_[row];
    if (r.kind != Row::Kind::IntValue && r.kind != Row::Kind::FloatValue && r.kind != Row::Kind::Text) {
        return;
    }
    if (r.kind == Row::Kind::Text) {
        activate_row(row, 1);
        return;
    }

    inline_error_.clear();
    editing_text_ = true;
    text_edit_row_ = row;
    text_edit_target_ = r.enum_key;
    if (replace_buffer) {
        text_edit_buffer_ = initial_buffer;
    } else if (r.enum_key == "max_steps") {
        text_edit_buffer_ = std::to_string(draft_.max_steps);
    } else if (r.enum_key == "project_max_steps") {
        text_edit_buffer_ = std::to_string(draft_.project_max_steps_override.value_or(
            draft_.project_max_steps > 0 ? draft_.project_max_steps : draft_.max_steps));
    } else if (r.enum_key == "project_max_tokens") {
        text_edit_buffer_ = std::to_string(draft_.project_max_tokens.value_or(
            draft_.max_tokens_set ? draft_.max_tokens : draft_.max_tokens_default));
    } else if (r.enum_key == "project_context_window") {
        text_edit_buffer_ = std::to_string(draft_.project_context_window.value_or(
            draft_.context_window_set ? draft_.context_window : draft_.context_window_default));
    } else if (r.enum_key == "project_temperature") {
        text_edit_buffer_ = format_float(draft_.project_temperature.value_or(
            draft_.temperature_set ? draft_.temperature : draft_.temperature_default));
    } else if (r.enum_key == "max_tokens") {
        text_edit_buffer_ = draft_.max_tokens_set ? std::to_string(draft_.max_tokens)
                                                 : std::to_string(draft_.max_tokens_default);
    } else if (r.enum_key == "thought_max_chars") {
        text_edit_buffer_ =
            draft_.thought_max_chars <= 0 ? "0" : std::to_string(draft_.thought_max_chars);
    } else if (r.enum_key == "stt_sample_rate") {
        text_edit_buffer_ = std::to_string(draft_.stt_sample_rate);
    } else if (r.enum_key == "call_silence_ms") {
        text_edit_buffer_ = std::to_string(draft_.call_silence_ms);
    } else if (r.enum_key == "call_echo_cooldown_ms") {
        text_edit_buffer_ = std::to_string(draft_.call_echo_cooldown_ms);
    } else if (r.enum_key == "stt_silence_level") {
        text_edit_buffer_ = draft_.stt_silence_level <= 0.f ? "0" : format_float(draft_.stt_silence_level);
    } else if (r.enum_key == "tts_speed") {
        text_edit_buffer_ = format_float(draft_.tts_speed > 0.f ? draft_.tts_speed : 1.0f);
    } else if (r.enum_key == "temperature") {
        text_edit_buffer_ = draft_.temperature_set ? format_float(draft_.temperature)
                                                   : format_float(draft_.temperature_default);
    } else if (r.enum_key == "context_window") {
        if (model_context_limit_fixed()) {
            editing_text_ = false;
            text_edit_row_ = -1;
            text_edit_target_.clear();
            text_edit_buffer_.clear();
            return;
        }
        text_edit_buffer_ = draft_.context_window_set
                                ? std::to_string(draft_.context_window)
                                : std::to_string(draft_.context_window_default);
    } else {
        editing_text_ = false;
        text_edit_row_ = -1;
        text_edit_target_.clear();
        text_edit_buffer_.clear();
    }
    note_dirty();
}

void SettingsModal::cancel_text_edit() {
    if (!editing_text_) {
        return;
    }
    editing_text_ = false;
    text_edit_row_ = -1;
    text_edit_target_.clear();
    text_edit_buffer_.clear();
    note_dirty();
}

void SettingsModal::commit_text_edit() {
    if (!editing_text_) {
        return;
    }
    const std::string target = text_edit_target_;
    const std::string buf = text_edit_buffer_;
    int row = text_edit_row_;
    editing_text_ = false;
    text_edit_row_ = -1;
    text_edit_target_.clear();
    text_edit_buffer_.clear();

    if (target.rfind("source_title:", 0) == 0) {
        const std::size_t colon = target.find(':');
        if (colon != std::string::npos) {
            try {
                const int idx = std::stoi(target.substr(colon + 1));
                if (idx >= 0 && idx < static_cast<int>(sources_.sources.size()) && !buf.empty()) {
                    auto& src = sources_.sources[static_cast<std::size_t>(idx)];
                    src.title = buf;
                    if (handle_ != 0) {
                        char* err = nullptr;
                        const char* scope = (surface_ == Surface::Personal) ? "global" : "project";
                        char* res = taiji_source_set_title_scope(handle_, const_cast<char*>(scope),
                                                                 const_cast<char*>(src.id.c_str()),
                                                                 const_cast<char*>(buf.c_str()), &err);
                        if (res != nullptr) {
                            std::free(res);
                        }
                        if (err != nullptr) {
                            inline_error_ = err;
                            std::free(err);
                        }
                    }
                    if (on_sources_changed_) {
                        on_sources_changed_();
                    }
                    rebuild_rows();
                    mark_dirty();
                }
            } catch (...) {
            }
        }
        return;
    }
    if (target.rfind("repo_name:", 0) == 0 || target.rfind("repo_path:", 0) == 0 ||
        target.rfind("repo_description:", 0) == 0) {
        const bool is_name = target.rfind("repo_name:", 0) == 0;
        const bool is_path = target.rfind("repo_path:", 0) == 0;
        const std::size_t colon = target.find(':');
        if (colon != std::string::npos) {
            try {
                const int idx = std::stoi(target.substr(colon + 1));
                if (idx >= 0 && idx < static_cast<int>(draft_.repos.size())) {
                    auto& repo = draft_.repos[static_cast<std::size_t>(idx)];
                    if (is_name) {
                        repo.name = unique_repo_alias(draft_.repos, buf, idx);
                    } else if (is_path) {
                        repo.path = buf;
                        refresh_repo_fs_flags(repo);
                    } else {
                        std::string one_line = buf;
                        std::replace(one_line.begin(), one_line.end(), '\n', ' ');
                        std::replace(one_line.begin(), one_line.end(), '\r', ' ');
                        repo.description = one_line;
                    }
                    rebuild_rows();
                    note_dirty();
                }
            } catch (...) {
            }
        }
        return;
    }
    if (target == "session_name") {
        draft_.session_name = buf;
        note_dirty();
        return;
    }
    if (target == "project_council_actors") {
        draft_.project_council_actors.clear();
        std::size_t i = 0;
        while (i < buf.size()) {
            while (i < buf.size() && (buf[i] == ' ' || buf[i] == ',')) {
                ++i;
            }
            if (i >= buf.size()) {
                break;
            }
            const std::size_t end = buf.find(',', i);
            std::string part = buf.substr(i, end == std::string::npos ? std::string::npos : end - i);
            i = end == std::string::npos ? buf.size() : end + 1;
            while (!part.empty() && part.back() == ' ') {
                part.pop_back();
            }
            if (!part.empty()) {
                draft_.project_council_actors.push_back(part);
            }
        }
        draft_.project_council_actors_set = true;
        note_dirty();
        return;
    }
    if (target == "project_max_steps") {
        try {
            draft_.project_max_steps_override = std::clamp(std::stoi(buf), 1, 200);
        } catch (...) {
        }
        note_dirty();
        return;
    }
    if (target == "project_max_tokens") {
        try {
            draft_.project_max_tokens = std::clamp(std::stoi(buf), 0, 200000);
        } catch (...) {
        }
        note_dirty();
        return;
    }
    if (target == "project_context_window") {
        try {
            draft_.project_context_window = std::clamp(std::stoi(buf), 1024, 2'000'000);
        } catch (...) {
        }
        note_dirty();
        return;
    }
    if (target == "project_temperature") {
        try {
            draft_.project_temperature = std::clamp(std::stod(buf), 0.0, 2.0);
        } catch (...) {
        }
        note_dirty();
        return;
    }
    if (target == "system_prompt_extra") {
        draft_.system_prompt_extra = buf;
        note_dirty();
        return;
    }
    if (target == "stt_model") {
        draft_.stt_model = buf;
        note_dirty();
        return;
    }
    if (target == "stt_base_url") {
        draft_.stt_base_url = buf;
        note_dirty();
        return;
    }
    if (target == "stt_api_key_env") {
        draft_.stt_api_key_env = buf;
        note_dirty();
        return;
    }
    if (target == "stt_command") {
        draft_.stt_command = buf;
        note_dirty();
        return;
    }
    if (target == "tts_model") {
        draft_.tts_model = buf;
        note_dirty();
        return;
    }
    if (target == "tts_voice") {
        draft_.tts_voice = buf;
        note_dirty();
        return;
    }
    if (target == "tts_base_url") {
        draft_.tts_base_url = buf;
        note_dirty();
        return;
    }
    if (target == "tts_api_key_env") {
        draft_.tts_api_key_env = buf;
        note_dirty();
        return;
    }
    if (target == "tts_command") {
        draft_.tts_command = buf;
        note_dirty();
        return;
    }
    if (target == "stt_capture_device") {
        draft_.stt_capture_device = buf.empty() ? "default" : buf;
        note_dirty();
        return;
    }
    if (target == "key_open_theme_picker") {
        draft_.key_open_theme_picker = buf.empty() ? "Ctrl+T" : buf;
        note_dirty();
        return;
    }
    if (target == "vim_escape_sequence") {
        draft_.vim_escape_sequence = buf.empty() ? "jk" : buf;
        note_dirty();
        return;
    }
    if (target == "leader_key") {
        draft_.leader_key = buf.empty() ? "Space" : buf;
        note_dirty();
        return;
    }
    if (target.compare(0, 9, "permtool:") == 0) {
        set_tool_extra_rules(draft_, target.substr(9), buf);
        note_dirty();
        return;
    }
    const int permission_index = permission_rule_index(target);
    if (permission_index >= 0 && permission_index < static_cast<int>(draft_.permissions.size())) {
        auto& rule = draft_.permissions[static_cast<std::size_t>(permission_index)];
        const std::string trimmed = buf;
        if (trimmed.empty() || trimmed == "-") {
            draft_.permissions.erase(draft_.permissions.begin() + permission_index);
        } else {
            const std::string sep = " | ";
            const std::size_t cut = trimmed.find(sep);
            if (cut == std::string::npos) {
                rule.action = trimmed;
            } else {
                rule.action = trimmed.substr(0, cut);
                rule.resource = trimmed.substr(cut + sep.size());
            }
            if (rule.action.empty()) {
                rule.action = "shell";
            }
            if (rule.resource.empty()) {
                rule.resource = "*";
            }
        }
        rebuild_rows();
        note_dirty();
        return;
    }

    const Row* r = nullptr;
    if (row >= 0 && row < static_cast<int>(rows_.size())) {
        r = &rows_[row];
    }

    if (target == "max_tokens") {
        if (buf.empty()) {
            draft_.max_tokens_set = false;
            draft_.max_tokens = draft_.max_tokens_default;
            inline_error_.clear();
            note_dirty();
            return;
        }
        try {
            const long v = std::stol(buf);
            int max_v = 200000;
            if (r != nullptr) {
                max_v = r->int_max;
            }
            draft_.max_tokens_set = true;
            draft_.max_tokens = static_cast<int>(std::clamp(v, 0L, static_cast<long>(max_v)));
            inline_error_.clear();
        } catch (...) {
            inline_error_ = "Invalid number for Max Tokens.";
        }
        note_dirty();
        return;
    }
    if (target == "max_steps") {
        try {
            const long v = std::stol(buf);
            int min_v = 1;
            int max_v = 100;
            if (r != nullptr) {
                min_v = r->int_min;
                max_v = r->int_max;
            }
            draft_.max_steps = static_cast<int>(std::clamp(v, static_cast<long>(min_v), static_cast<long>(max_v)));
            inline_error_.clear();
        } catch (...) {
            inline_error_ = "Invalid number for Max Steps.";
        }
        note_dirty();
        return;
    }
    if (target == "thought_max_chars") {
        try {
            const long v = std::stol(buf);
            draft_.thought_max_chars = static_cast<int>(std::max(0L, v));
            inline_error_.clear();
        } catch (...) {
            inline_error_ = "Invalid number for Thought Max Chars.";
        }
        note_dirty();
        return;
    }
    if (target == "stt_sample_rate") {
        try {
            const long v = std::stol(buf);
            const int min_v = r != nullptr ? r->int_min : 8000;
            const int max_v = r != nullptr ? r->int_max : 48000;
            draft_.stt_sample_rate = static_cast<int>(std::clamp(v, static_cast<long>(min_v), static_cast<long>(max_v)));
            inline_error_.clear();
        } catch (...) {
            inline_error_ = "Invalid sample rate (8000–48000 Hz).";
        }
        note_dirty();
        return;
    }
    if (target == "call_silence_ms") {
        try {
            const long v = std::stol(buf);
            const int min_v = r != nullptr ? r->int_min : 250;
            const int max_v = r != nullptr ? r->int_max : 3000;
            draft_.call_silence_ms = static_cast<int>(std::clamp(v, static_cast<long>(min_v), static_cast<long>(max_v)));
            inline_error_.clear();
        } catch (...) {
            inline_error_ = "Invalid pause duration (250–3000 ms).";
        }
        note_dirty();
        return;
    }
    if (target == "call_echo_cooldown_ms") {
        try {
            const long v = std::stol(buf);
            const int min_v = r != nullptr ? r->int_min : 0;
            const int max_v = r != nullptr ? r->int_max : 2000;
            draft_.call_echo_cooldown_ms =
                static_cast<int>(std::clamp(v, static_cast<long>(min_v), static_cast<long>(max_v)));
            inline_error_.clear();
        } catch (...) {
            inline_error_ = "Invalid echo cooldown (0–2000 ms).";
        }
        note_dirty();
        return;
    }
    if (target == "stt_silence_level") {
        if (buf.empty()) {
            draft_.stt_silence_level = 0.f;
            inline_error_.clear();
            note_dirty();
            return;
        }
        try {
            draft_.stt_silence_level = static_cast<float>(std::clamp(std::stod(buf), 0.0, 1.0));
            inline_error_.clear();
        } catch (...) {
            inline_error_ = "Invalid number for Silence level (0–1).";
        }
        note_dirty();
        return;
    }
    if (target == "tts_speed") {
        if (buf.empty()) {
            draft_.tts_speed = 1.0f;
            inline_error_.clear();
            note_dirty();
            return;
        }
        try {
            draft_.tts_speed = static_cast<float>(std::clamp(std::stod(buf), 0.5, 2.5));
            inline_error_.clear();
        } catch (...) {
            inline_error_ = "Invalid number for Speech speed (0.5–2.5).";
        }
        note_dirty();
        return;
    }
    if (target == "temperature") {
        if (buf.empty()) {
            draft_.temperature_set = false;
            draft_.temperature = draft_.temperature_default;
            inline_error_.clear();
            note_dirty();
            return;
        }
        try {
            const double v = std::stod(buf);
            draft_.temperature_set = true;
            draft_.temperature = std::clamp(v, 0.0, 2.0);
            inline_error_.clear();
        } catch (...) {
            inline_error_ = "Invalid number for Temperature (0–2).";
        }
        note_dirty();
        return;
    }
    if (target == "context_window") {
        if (buf.empty()) {
            draft_.context_window_set = false;
            draft_.context_window = draft_.context_window_default;
            inline_error_.clear();
            note_dirty();
            return;
        }
        try {
            const long v = std::stol(buf);
            int min_v = 1024;
            int max_v = 2'000'000;
            if (r != nullptr) {
                min_v = r->int_min;
                max_v = r->int_max;
            }
            draft_.context_window_set = true;
            draft_.context_window = static_cast<int>(std::clamp(v, static_cast<long>(min_v), static_cast<long>(max_v)));
            inline_error_.clear();
        } catch (...) {
            inline_error_ = "Invalid number for Context Limit.";
        }
        note_dirty();
    }
}

int settings_cycle_slot_width(int value_w) {
    constexpr int kSlotCols = 28;
    const int min_w = tuinator::text_display_width("◂ ") + tuinator::text_display_width("▸") + 4;
    if (value_w <= 0) {
        return min_w;
    }
    return std::min(value_w, std::max(min_w, kSlotCols));
}

int settings_cycle_right_arrow_x(int slot_w) {
    const int left_w = tuinator::text_display_width("◂ ");
    const int arrow_w = tuinator::text_display_width("▸");
    return std::max(left_w, slot_w - arrow_w);
}

int settings_cycle_arrow_direction(int x_in_value, int slot_w) {
    if (x_in_value < 0 || slot_w <= 0) {
        return 1;
    }
    const int left_w = tuinator::text_display_width("◂ ");
    if (x_in_value < left_w) {
        return -1;
    }
    if (x_in_value >= settings_cycle_right_arrow_x(slot_w)) {
        return 1;
    }
    return 1;
}

int SettingsModal::arrow_cycle_direction(tuinator::Point local, int row) const {
    if (row < 0 || row >= static_cast<int>(rows_.size())) {
        return 1;
    }
    const Row& r = rows_[static_cast<std::size_t>(row)];
    if (r.kind != Row::Kind::EnumCycle && r.kind != Row::Kind::PresetCombo) {
        return 1;
    }
    if (r.kind == Row::Kind::EnumCycle && r.enum_key == "ui_theme") {
        return 1;
    }
    const PanelRect panel = panel_rect();
    const int value_x = panel.x + nav_width() + 2 + key_col_width();
    const int value_w = std::max(0, panel.w - (value_x - panel.x) - 2);
    return settings_cycle_arrow_direction(local.x - value_x, settings_cycle_slot_width(value_w));
}

void SettingsModal::cycle_row_value(int row, int direction) {
    if (!row_is_interactive(row)) {
        return;
    }
    if (permission_rule_index(rows_[row].enum_key) >= 0) {
        const int index = rows_[row].permission_index;
        if (index >= 0 && index < static_cast<int>(draft_.permissions.size())) {
            auto& rule = draft_.permissions[static_cast<std::size_t>(index)];
            rule.effect = next_permission_effect(rule.effect, direction);
            note_dirty();
        }
        return;
    }
    if (rows_[row].kind == Row::Kind::ProviderCycle) {
        cycle_provider_row(row, direction);
        return;
    }
    activate_row(row, direction);
}

void SettingsModal::activate_row(int row, int direction) {
    if (!row_is_interactive(row)) {
        return;
    }
    Row& r = rows_[row];
    const int dir = direction == 0 ? 1 : direction;

    switch (r.kind) {
        case Row::Kind::ScopeToggle:
            toggle_scope();
            break;
        case Row::Kind::Text:
            if (r.enum_key == "none") {
                break;
            }
            if (r.enum_key == "permission_add") {
                Draft::PermissionRule rule;
                rule.action = "shell";
                rule.resource = "*";
                rule.effect = "ask";
                draft_.permissions.push_back(rule);
                rebuild_rows();
                note_dirty();
                break;
            }
            if (permission_rule_index(r.enum_key) >= 0) {
                const int index = r.permission_index;
                if (editing_text_ || index < 0 || index >= static_cast<int>(draft_.permissions.size())) {
                    break;
                }
                const auto& rule = draft_.permissions[static_cast<std::size_t>(index)];
                editing_text_ = true;
                text_edit_target_ = r.enum_key;
                text_edit_buffer_ = rule.action + " | " + rule.resource;
                break;
            }
            if (r.enum_key == "model" || r.enum_key == "project_model") {
                open_model_fuzzy();
                break;
            }
            if (editing_text_) {
                break;
            }
            editing_text_ = true;
            if (r.enum_key == "source_title" && r.source_index >= 0 &&
                r.source_index < static_cast<int>(sources_.sources.size())) {
                const auto& src = sources_.sources[static_cast<std::size_t>(r.source_index)];
                text_edit_target_ = "source_title:" + std::to_string(r.source_index);
                text_edit_buffer_ = src.title;
                break;
            }
            if ((r.enum_key == "repo_name" || r.enum_key == "repo_path" || r.enum_key == "repo_description") &&
                r.repo_index >= 0 && r.repo_index < static_cast<int>(draft_.repos.size())) {
                const auto& repo = draft_.repos[static_cast<std::size_t>(r.repo_index)];
                text_edit_target_ = r.enum_key + ":" + std::to_string(r.repo_index);
                text_edit_buffer_ = r.enum_key == "repo_name"
                                        ? repo.name
                                        : (r.enum_key == "repo_path" ? repo.path : repo.description);
                break;
            }
            text_edit_target_ = r.enum_key;
            if (text_edit_target_ == "session_name") {
                text_edit_buffer_ = draft_.session_name;
            } else if (text_edit_target_ == "project_council_actors") {
                std::string joined;
                const auto& src = draft_.project_council_actors_set ? draft_.project_council_actors
                                                                    : draft_.council_actors;
                for (std::size_t i = 0; i < src.size(); ++i) {
                    if (i > 0) {
                        joined += ", ";
                    }
                    joined += src[i];
                }
                text_edit_buffer_ = joined;
            } else if (text_edit_target_ == "system_prompt_extra") {
                text_edit_buffer_ = draft_.system_prompt_extra;
            } else if (text_edit_target_ == "stt_model") {
                text_edit_buffer_ = draft_.stt_model;
            } else if (text_edit_target_ == "stt_base_url") {
                text_edit_buffer_ = draft_.stt_base_url;
            } else if (text_edit_target_ == "stt_api_key_env") {
                text_edit_buffer_ = draft_.stt_api_key_env;
            } else if (text_edit_target_ == "stt_command") {
                text_edit_buffer_ = draft_.stt_command;
            } else if (text_edit_target_ == "tts_model") {
                text_edit_buffer_ = draft_.tts_model;
            } else if (text_edit_target_ == "tts_voice") {
                text_edit_buffer_ = draft_.tts_voice;
            } else if (text_edit_target_ == "tts_base_url") {
                text_edit_buffer_ = draft_.tts_base_url;
            } else if (text_edit_target_ == "tts_api_key_env") {
                text_edit_buffer_ = draft_.tts_api_key_env;
            } else if (text_edit_target_ == "tts_command") {
                text_edit_buffer_ = draft_.tts_command;
            } else if (text_edit_target_ == "stt_capture_device") {
                text_edit_buffer_ = draft_.stt_capture_device;
            } else if (text_edit_target_ == "key_open_theme_picker") {
                text_edit_buffer_ = draft_.key_open_theme_picker;
            } else if (text_edit_target_ == "vim_escape_sequence") {
                text_edit_buffer_ = draft_.vim_escape_sequence;
            } else if (text_edit_target_ == "leader_key") {
                text_edit_buffer_ = draft_.leader_key;
            } else {
                text_edit_buffer_.clear();
            }
            break;
        case Row::Kind::ProviderCycle:
            open_provider_fuzzy(r.enum_key == "project_provider");
            break;
        case Row::Kind::IntValue:
            if (r.enum_key == "max_steps") {
                draft_.max_steps = std::clamp(draft_.max_steps + dir, r.int_min, r.int_max);
            } else if (r.enum_key == "project_max_steps") {
                const int base = draft_.project_max_steps_override.value_or(
                    draft_.project_max_steps > 0 ? draft_.project_max_steps : draft_.max_steps);
                draft_.project_max_steps_override = std::clamp(base + dir, r.int_min, r.int_max);
            } else if (r.enum_key == "project_max_tokens") {
                const int base = draft_.project_max_tokens.value_or(
                    draft_.max_tokens_set ? draft_.max_tokens : draft_.max_tokens_default);
                draft_.project_max_tokens = std::clamp(base + dir * 256, 0, r.int_max);
            } else if (r.enum_key == "project_context_window") {
                const int base = draft_.project_context_window.value_or(
                    draft_.context_window_set ? draft_.context_window : draft_.context_window_default);
                const int step = base >= 100000 ? 50000 : (base >= 10000 ? 4096 : 1024);
                draft_.project_context_window = std::clamp(base + dir * step, r.int_min, r.int_max);
            } else if (r.enum_key == "max_tokens") {
                draft_.max_tokens_set = true;
                draft_.max_tokens = std::clamp(draft_.max_tokens + dir * 256, 0, r.int_max);
            } else if (r.enum_key == "context_window") {
                draft_.context_window_set = true;
                const int step = draft_.context_window >= 100000 ? 50000 : (draft_.context_window >= 10000 ? 4096 : 1024);
                draft_.context_window =
                    std::clamp(draft_.context_window + dir * step, r.int_min, r.int_max);
            } else if (r.enum_key == "thought_max_chars") {
                draft_.thought_max_chars = std::max(0, draft_.thought_max_chars + dir * 500);
            } else if (r.enum_key == "stt_sample_rate") {
                draft_.stt_sample_rate = std::clamp(draft_.stt_sample_rate + dir * 1000, r.int_min, r.int_max);
            } else if (r.enum_key == "call_silence_ms") {
                draft_.call_silence_ms = std::clamp(draft_.call_silence_ms + dir * 50, r.int_min, r.int_max);
            } else if (r.enum_key == "call_echo_cooldown_ms") {
                draft_.call_echo_cooldown_ms =
                    std::clamp(draft_.call_echo_cooldown_ms + dir * 50, r.int_min, r.int_max);
            }
            break;
        case Row::Kind::FloatValue:
            if (r.enum_key == "project_temperature") {
                const double base = draft_.project_temperature.value_or(
                    draft_.temperature_set ? draft_.temperature : draft_.temperature_default);
                draft_.project_temperature = std::clamp(base + dir * 0.1, 0.0, 2.0);
            } else if (r.enum_key == "stt_silence_level") {
                draft_.stt_silence_level =
                    std::clamp(draft_.stt_silence_level + dir * 0.05f, 0.f, 1.f);
            } else if (r.enum_key == "tts_speed") {
                const float cur = draft_.tts_speed > 0.f ? draft_.tts_speed : 1.0f;
                draft_.tts_speed = std::clamp(cur + dir * 0.1f, 0.5f, 2.5f);
            } else {
                draft_.temperature_set = true;
                draft_.temperature = std::clamp(draft_.temperature + dir * 0.1, 0.0, 2.0);
            }
            break;
        case Row::Kind::EnumCycle: {
            if (r.enum_key == "project_decisions_enabled" || r.enum_key == "project_memory_enabled" ||
                r.enum_key == "project_council_enabled") {
                std::optional<bool>* target = &draft_.project_decisions_enabled;
                if (r.enum_key == "project_memory_enabled") {
                    target = &draft_.project_memory_enabled;
                } else if (r.enum_key == "project_council_enabled") {
                    target = &draft_.project_council_enabled;
                }
                const int cur = !target->has_value() ? 0 : (**target ? 1 : 2);
                const int next = (cur + dir + 3) % 3;
                if (next == 0) {
                    target->reset();
                } else {
                    *target = (next == 1);
                }
                note_dirty();
                return;
            }
            if (r.enum_key == "project_chain_of_thought") {
                static const char* kCotOrder[] = {"", "off", "prompt", "full"};
                int cur = 0;
                for (int i = 0; i < 4; ++i) {
                    if (draft_.project_chain_of_thought_override == kCotOrder[i]) {
                        cur = i;
                        break;
                    }
                }
                draft_.project_chain_of_thought_override = kCotOrder[(cur + dir + 4) % 4];
                note_dirty();
                return;
            }
            if (r.enum_key == "global_source_override" && r.source_index >= 0 &&
                r.source_index < static_cast<int>(sources_.global_sources.size())) {
                auto& gs = sources_.global_sources[static_cast<std::size_t>(r.source_index)];
                static const char* kOvModes[] = {"inherit", "pin", "idx", "off"};
                const std::string cur = gs.overridden ? gs.mode : "inherit";
                int idx = 0;
                for (int i = 0; i < 4; ++i) {
                    if (cur == kOvModes[i]) {
                        idx = i;
                        break;
                    }
                }
                const std::string next = kOvModes[(idx + dir + 4) % 4];
                if (next == "inherit") {
                    gs.overridden = false;
                    gs.mode = gs.global_mode.empty() ? "idx" : gs.global_mode;
                } else {
                    gs.overridden = true;
                    gs.mode = next;
                }
                if (handle_ != 0) {
                    char* err = nullptr;
                    char* res = taiji_source_set_mode_scope(handle_, const_cast<char*>("project"),
                                                            const_cast<char*>(gs.id.c_str()),
                                                            const_cast<char*>(next.c_str()), &err);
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
            if (r.enum_key == "source_mode" && r.source_index >= 0 &&
                r.source_index < static_cast<int>(sources_.sources.size())) {
                auto& src = sources_.sources[static_cast<std::size_t>(r.source_index)];
                static const char* kModes[] = {"pin", "idx", "off"};
                int idx = 1;
                for (int i = 0; i < 3; ++i) {
                    if (src.mode == kModes[i]) {
                        idx = i;
                        break;
                    }
                }
                src.mode = kModes[(idx + dir + 3) % 3];
                if (handle_ != 0) {
                    char* err = nullptr;
                    const char* scope = (surface_ == Surface::Personal) ? "global" : "project";
                    char* res = taiji_source_set_mode_scope(handle_, const_cast<char*>(scope),
                                                            const_cast<char*>(src.id.c_str()),
                                                            const_cast<char*>(src.mode.c_str()), &err);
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
            if (r.enum_key == "repo_preset" && r.repo_index >= 0 &&
                r.repo_index < static_cast<int>(draft_.repos.size())) {
                auto& repo = draft_.repos[static_cast<std::size_t>(r.repo_index)];
                static const char* kPresets[] = {"read_only", "read_edit", "full"};
                int idx = 1;
                for (int i = 0; i < 3; ++i) {
                    if (repo.preset == kPresets[i]) {
                        idx = i;
                        break;
                    }
                }
                repo.preset = kPresets[(idx + dir + 3) % 3];
                rebuild_rows();
                note_dirty();
                return;
            }
            if (r.enum_key == "repo_tool_effect" && r.repo_index >= 0 &&
                r.repo_index < static_cast<int>(draft_.repos.size())) {
                auto& tools = draft_.repos[static_cast<std::size_t>(r.repo_index)].tools;
                static const char* kEffects[] = {"", "allow", "ask", "deny"};
                const std::string cur = tools.count(r.repo_tool_name) ? tools[r.repo_tool_name] : "";
                int idx = 0;
                for (int i = 0; i < 4; ++i) {
                    if (cur == kEffects[i]) {
                        idx = i;
                        break;
                    }
                }
                const int next = (idx + dir + 4) % 4;
                if (next == 0) {
                    tools.erase(r.repo_tool_name);
                } else {
                    tools[r.repo_tool_name] = kEffects[next];
                }
                rebuild_rows();
                note_dirty();
                return;
            }
            std::string* field = nullptr;
            std::string current;
            if (r.enum_key == "chain_of_thought") {
                field = &draft_.chain_of_thought;
                current = draft_.chain_of_thought;
            } else if (r.enum_key == "turn_metrics_preset") {
                field = &draft_.turn_metrics_preset;
                current = normalize_metrics(draft_.turn_metrics_preset);
            } else if (r.enum_key == "tool_labels_locale") {
                field = &draft_.tool_labels_locale;
                current = draft_.tool_labels_locale;
            } else if (r.enum_key == "ui_theme") {
                field = &draft_.ui_theme;
                current = draft_.ui_theme;
            } else if (r.enum_key == "ui_locale") {
                field = &draft_.ui_locale;
                current = draft_.ui_locale;
            } else if (r.enum_key == "ui_corners") {
                field = &draft_.ui_corners;
                if (draft_.ui_corners == "rounded" || draft_.ui_corners == "flat") {
                    current = draft_.ui_corners;
                } else {
                    current = "square";
                }
            } else if (r.enum_key == "context_bar_style") {
                field = &draft_.context_bar_style;
                if (draft_.context_bar_style == "line" || draft_.context_bar_style == "block" ||
                    draft_.context_bar_style == "braille" || draft_.context_bar_style == "ascii") {
                    current = draft_.context_bar_style;
                } else {
                    current = "subcell";
                }
            } else if (r.enum_key == "tool_call_density") {
                field = &draft_.tool_call_density;
                current = draft_.tool_call_density;
            } else if (r.enum_key == "file_diff_layout") {
                field = &draft_.file_diff_layout;
                current = draft_.file_diff_layout.empty() ? "stacked" : draft_.file_diff_layout;
            } else if (r.enum_key == "tool_expand_sections") {
                std::string current_section =
                    tool_expand_sections_id(draft_.tool_expand_show_parameters, draft_.tool_expand_show_result);
                std::size_t idx = 0;
                for (std::size_t i = 0; i < r.enum_values.size(); ++i) {
                    if (r.enum_values[i] == current_section) {
                        idx = i;
                        break;
                    }
                }
                const std::size_t next =
                    (idx + static_cast<std::size_t>(dir) + r.enum_values.size()) % r.enum_values.size();
                apply_tool_expand_sections_id(r.enum_values[next], draft_);
                break;
            } else if (r.enum_key == "tool_expand_args_format") {
                field = &draft_.tool_expand_args_format;
                current = draft_.tool_expand_args_format == "json" ? "json" : "pretty";
            } else if (r.enum_key == "tool_expand_result_format") {
                field = &draft_.tool_expand_result_format;
                current = draft_.tool_expand_result_format == "json" ? "json" : "text";
            } else if (r.enum_key == "activity_spacing_lines") {
                static const int kSpacingLevels[] = {0, 1, 2, 3, 4};
                std::size_t idx = 1;
                for (std::size_t i = 0; i < 5; ++i) {
                    if (draft_.activity_spacing_lines == kSpacingLevels[i]) {
                        idx = i;
                        break;
                    }
                }
                const std::size_t next = (idx + static_cast<std::size_t>(dir) + 5) % 5;
                draft_.activity_spacing_lines = kSpacingLevels[next];
                break;
            } else if (r.enum_key == "message_spacing_lines") {
                static const int kSpacingLevels[] = {0, 1, 2, 3, 4};
                std::size_t idx = 1;
                for (std::size_t i = 0; i < 5; ++i) {
                    if (draft_.message_spacing_lines == kSpacingLevels[i]) {
                        idx = i;
                        break;
                    }
                }
                const std::size_t next = (idx + static_cast<std::size_t>(dir) + 5) % 5;
                draft_.message_spacing_lines = kSpacingLevels[next];
                break;
            } else if (r.enum_key == "presentation") {
                field = &draft_.presentation;
                current = draft_.presentation;
            } else if (r.enum_key == "user_message_style") {
                field = &draft_.user_message_style;
                current = draft_.user_message_style.empty() ? "messenger" : draft_.user_message_style;
                if (current == "messenger") {
                    current = "chat";
                }
            } else if (r.enum_key == "assistant_message_style") {
                field = &draft_.assistant_message_style;
                current = draft_.assistant_message_style.empty() ? "messenger" : draft_.assistant_message_style;
                if (current == "messenger") {
                    current = "chat";
                }
            } else if (r.enum_key == "user_message_align") {
                field = &draft_.user_message_align;
                current = draft_.user_message_align.empty() ? "auto" : draft_.user_message_align;
            } else if (r.enum_key == "assistant_message_align") {
                field = &draft_.assistant_message_align;
                current = draft_.assistant_message_align.empty() ? "auto" : draft_.assistant_message_align;
            } else if (r.enum_key == "auto_compact_context_pct") {
                static const int kAutoCompactLevels[] = {0, 75, 80, 85, 90};
                std::size_t idx = 0;
                for (std::size_t i = 0; i < 5; ++i) {
                    if (draft_.auto_compact_context_pct == kAutoCompactLevels[i]) {
                        idx = i;
                        break;
                    }
                }
                draft_.auto_compact_context_pct = kAutoCompactLevels[(idx + 1) % 5];
                break;
            } else if (r.enum_key == "chat_width") {
                field = &draft_.chat_width;
                current = draft_.chat_width;
            } else if (r.enum_key == "keybinding_style") {
                field = &draft_.keybinding_style;
                current = draft_.keybinding_style.empty() ? "standard" : draft_.keybinding_style;
            } else if (r.enum_key == "message_time_clock") {
                field = &draft_.message_time_clock;
                current = draft_.message_time_clock == "12h" ? "12h" : "24h";
            } else if (r.enum_key == "stt_backend") {
                field = &draft_.stt_backend;
                current = draft_.stt_backend.empty() ? "auto" : draft_.stt_backend;
            } else if (r.enum_key == "stt_driver") {
                field = &draft_.stt_driver;
                current = draft_.stt_driver;
            } else if (r.enum_key == "stt_model") {
                field = &draft_.stt_model;
                current = draft_.stt_model;
            } else if (r.enum_key == "stt_language") {
                field = &draft_.stt_language;
                current = draft_.stt_language;
            } else if (r.enum_key == "stt_indicator_mode") {
                field = &draft_.stt_indicator_mode;
                current = draft_.stt_indicator_mode == "text" ? "text" : "visual";
            } else if (r.enum_key == "stt_quality") {
                field = &draft_.stt_quality;
                current = draft_.stt_quality;
            } else if (r.enum_key == "tts_backend") {
                field = &draft_.tts_backend;
                current = draft_.tts_backend.empty() ? "auto" : draft_.tts_backend;
            } else if (r.enum_key == "tts_driver") {
                field = &draft_.tts_driver;
                current = draft_.tts_driver;
            } else if (r.enum_key == "tts_model") {
                field = &draft_.tts_model;
                current = draft_.tts_model;
            } else if (r.enum_key == "tts_voice") {
                field = &draft_.tts_voice;
                current = draft_.tts_voice;
            } else if (r.enum_key == "tts_language") {
                field = &draft_.tts_language;
                current = draft_.tts_language;
            } else if (r.enum_key == "call_barge_in") {
                field = &draft_.call_barge_in;
                current = draft_.call_barge_in.empty() ? "auto" : draft_.call_barge_in;
            } else if (r.enum_key == "stream_pacing") {
                field = &draft_.stream_pacing;
                current = draft_.stream_pacing;
            } else if (r.enum_key == "web_qr_mode") {
                web_admin_.qr_mode = (web_admin_.qr_mode == "admin_pair") ? "login" : "admin_pair";
                web_admin_.status_message.clear();
                mark_dirty();
                break;
            }
            if (field != nullptr && !r.enum_values.empty()) {
                std::size_t idx = 0;
                for (std::size_t i = 0; i < r.enum_values.size(); ++i) {
                    if (r.enum_values[i] == current) {
                        idx = i;
                        break;
                    }
                }
                const int n = static_cast<int>(r.enum_values.size());
                const int next = (static_cast<int>(idx) + dir + n) % n;
                *field = r.enum_values[static_cast<std::size_t>(next)];
                if (r.enum_key == "stt_backend" || r.enum_key == "tts_backend") {
                    rebuild_rows();
                }
                if ((r.enum_key == "user_message_style" || r.enum_key == "assistant_message_style") && *field == "chat") {
                    *field = "messenger";
                }
                if (r.enum_key == "ui_locale") {
                    ui_set_locale(draft_.ui_locale);
                    draft_.tool_labels_locale = draft_.ui_locale;
                    refresh_translated_content();
                }
                if ((r.enum_key == "ui_locale" || r.enum_key == "tool_labels_locale" || r.enum_key == "chat_width" ||
                     r.enum_key == "keybinding_style" || r.enum_key == "message_time_clock" ||
                     r.enum_key == "ui_corners" || r.enum_key == "context_bar_style" ||
                     r.enum_key == "ui_theme" || r.enum_key == "user_message_style" ||
                     r.enum_key == "assistant_message_style" || r.enum_key == "user_message_align" ||
                     r.enum_key == "assistant_message_align") &&
                    on_preview_) {
                    on_preview_(draft_);
                }
            }
            break;
        }
        case Row::Kind::PercentBar:
            if (r.enum_key == "user_message_max_width_pct") {
                draft_.user_message_max_width_pct =
                    std::clamp(draft_.user_message_max_width_pct + dir * 5, r.int_min, r.int_max);
            } else if (r.enum_key == "assistant_message_max_width_pct") {
                draft_.assistant_message_max_width_pct =
                    std::clamp(draft_.assistant_message_max_width_pct + dir * 5, r.int_min, r.int_max);
            }
            if (on_preview_) {
                on_preview_(draft_);
            }
            break;
        case Row::Kind::BoolToggle:
            if (r.enum_key == "global_pack_toggle" && r.global_pack_index >= 0 &&
                r.global_pack_index < static_cast<int>(sources_.global_packs.size())) {
                auto& gp = sources_.global_packs[static_cast<std::size_t>(r.global_pack_index)];
                gp.enabled = !gp.enabled;
                persist_global_packs_opt_in();
                rebuild_rows();
                mark_dirty();
                return;
            }
            if (r.enum_key == "repo_enabled" && r.repo_index >= 0 &&
                r.repo_index < static_cast<int>(draft_.repos.size())) {
                auto& repo = draft_.repos[static_cast<std::size_t>(r.repo_index)];
                repo.enabled = !repo.enabled;
                rebuild_rows();
                note_dirty();
                return;
            }
            if (r.enum_key == "decisions_enabled") {
                draft_.decisions_enabled = !draft_.decisions_enabled;
            } else if (r.enum_key == "memory_enabled") {
                draft_.memory_enabled = !draft_.memory_enabled;
            } else if (r.enum_key == "council_enabled") {
                draft_.council_enabled = !draft_.council_enabled;
            } else if (r.enum_key == "turn_metrics_show_actions") {
                draft_.turn_metrics_show_actions = !draft_.turn_metrics_show_actions;
            } else if (r.enum_key == "activity_show_pipeline_title") {
                draft_.activity_show_pipeline_title = !draft_.activity_show_pipeline_title;
            } else if (r.enum_key == "code_block_wrap") {
                draft_.code_block_wrap = !draft_.code_block_wrap;
            } else if (r.enum_key == "reduce_motion") {
                draft_.reduce_motion = !draft_.reduce_motion;
            } else if (r.enum_key == "stt_enabled") {
                draft_.stt_enabled = !draft_.stt_enabled;
            } else if (r.enum_key == "tts_enabled") {
                draft_.tts_enabled = !draft_.tts_enabled;
            } else if (r.enum_key == "stt_trim_silence") {
                draft_.stt_trim_silence = !draft_.stt_trim_silence;
            } else if (r.enum_key == "call_enabled") {
                draft_.call_enabled = !draft_.call_enabled;
            } else if (r.enum_key == "call_voice_prompt") {
                draft_.call_voice_prompt = !draft_.call_voice_prompt;
            } else if (r.enum_key == "call_tool_chime") {
                draft_.call_tool_chime = !draft_.call_tool_chime;
            } else if (r.enum_key == "message_timestamps") {
                draft_.message_timestamps = !draft_.message_timestamps;
                rebuild_rows();
                if (on_preview_) {
                    on_preview_(draft_);
                }
            } else if (r.enum_key == "sticky_user_message") {
                draft_.sticky_user_message = !draft_.sticky_user_message;
                if (on_preview_) {
                    on_preview_(draft_);
                }
            } else if (r.enum_key == "user_message_fill_background") {
                draft_.user_message_fill_background = !draft_.user_message_fill_background;
                if (on_preview_) {
                    on_preview_(draft_);
                }
            } else if (r.enum_key == "assistant_message_fill_background") {
                draft_.assistant_message_fill_background = !draft_.assistant_message_fill_background;
                if (on_preview_) {
                    on_preview_(draft_);
                }
            } else if (r.enum_key == "web_lan_server") {
                toggle_web_lan_server();
                return;
            } else if (r.enum_key == "web_allow_signup") {
                const bool next = !web_admin_.allow_signup;
                run_web_admin_action(std::string("{\"action\":\"set_allow_signup\",\"allow\":") +
                                         (next ? "true" : "false") + "}",
                                     next ? "Profile requests enabled." : "Profile requests disabled.");
                return;
            }
            break;
        case Row::Kind::PresetCombo: {
            if (r.enum_values.empty()) {
                break;
            }
            std::string current;
            if (!draft_.preset.empty()) {
                current = "preset:" + draft_.preset;
            } else if (!draft_.template_id.empty()) {
                current = "template:" + draft_.template_id;
            } else {
                current = "presentation:" + draft_.presentation;
            }
            std::size_t idx = 0;
            for (std::size_t i = 0; i < r.enum_values.size(); ++i) {
                if (r.enum_values[i] == current) {
                    idx = i;
                    break;
                }
            }
            const int n = static_cast<int>(r.enum_values.size());
            const int next = (static_cast<int>(idx) + dir + n) % n;
            const std::string& pick = r.enum_values[static_cast<std::size_t>(next)];
            if (pick.rfind("template:", 0) == 0) {
                const std::string id = pick.substr(9);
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
            } else if (pick.rfind("preset:", 0) == 0) {
                draft_.preset = pick.substr(7);
                draft_.template_id.clear();
                if (!draft_.preset.empty()) {
                    draft_.presentation = draft_.preset;
                }
            } else if (pick.rfind("presentation:", 0) == 0) {
                draft_.presentation = pick.substr(13);
                draft_.preset.clear();
                draft_.template_id.clear();
            }
            break;
        }
        case Row::Kind::MCPToggle: {
            const std::string& name = draft_.mcp_available[r.mcp_index];
            if (r.enum_key == "project_mcp") {
                cycle_project_mcp_policy(name, dir);
                break;
            }
            auto it = std::find(draft_.mcp_enabled.begin(), draft_.mcp_enabled.end(), name);
            if (it == draft_.mcp_enabled.end()) {
                draft_.mcp_enabled.push_back(name);
                std::sort(draft_.mcp_enabled.begin(), draft_.mcp_enabled.end());
            } else {
                draft_.mcp_enabled.erase(it);
            }
            break;
        }
        case Row::Kind::MCPToolToggle:
            toggle_mcp_tool_denied(r.mcp_tool_server, r.mcp_tool_name);
            break;
        case Row::Kind::BuiltinToolToggle: {
            if (r.enum_key == "project_builtin_tool") {
                cycle_project_builtin_tool_effect(r.builtin_tool_name, dir);
                break;
            }
            const std::string effect = tool_star_effect(draft_, r.builtin_tool_name);
            set_tool_star_effect(draft_, r.builtin_tool_name, next_permission_effect(effect, dir));
            break;
        }
        case Row::Kind::SkillAllowToggle: {
            const std::string& name = draft_.skills_available[r.skill_index];
            if (r.enum_key == "project_skill") {
                cycle_project_skill_policy(name, dir);
                break;
            }
            cycle_skill_state(name);
            break;
        }
        case Row::Kind::PackAllowToggle: {
            if (r.pack_index >= 0 && r.pack_index < static_cast<int>(draft_.packs_available.size())) {
                toggle_pack_enabled(draft_.packs_available[static_cast<std::size_t>(r.pack_index)]);
            }
            break;
        }
        case Row::Kind::Action: {
            if ((r.enum_key == "repo_toggle" || r.enum_key == "repo_tools_toggle") && r.repo_index >= 0) {
                confirm_remove_repo_ = -1;
                if (expanded_repo_ == r.repo_index) {
                    expanded_repo_ = -1;
                } else {
                    expanded_repo_ = r.repo_index;
                }
                rebuild_rows();
                mark_dirty();
                return;
            }
            if (r.enum_key == "repo_remove" && r.repo_index >= 0 &&
                r.repo_index < static_cast<int>(draft_.repos.size())) {
                if (confirm_remove_repo_ != r.repo_index) {
                    confirm_remove_repo_ = r.repo_index;
                    mark_dirty();
                    return;
                }
                const int removed = r.repo_index;
                confirm_remove_repo_ = -1;
                draft_.repos.erase(draft_.repos.begin() + removed);
                if (expanded_repo_ == removed) {
                    expanded_repo_ = -1;
                } else if (expanded_repo_ > removed) {
                    --expanded_repo_;
                }
                rebuild_rows();
                selected_row_ = first_interactive_row();
                note_dirty();
                return;
            }
            if (r.enum_key == "source_toggle" && r.source_index >= 0) {
                confirm_remove_source_ = -1;
                source_action_index_ = 0;
                expanded_source_ = (expanded_source_ == r.source_index) ? -1 : r.source_index;
                rebuild_rows();
                mark_dirty();
                return;
            }
            if (r.enum_key == "source_actions" && r.source_index >= 0) {
                const auto labels = source_action_labels(r.source_index);
                if (!labels.empty()) {
                    const int slot = std::clamp(source_action_index_, 0, static_cast<int>(labels.size()) - 1);
                    run_source_action(r.source_index, slot);
                }
                return;
            }
            if (r.enum_key == "artifact_toggle" && r.artifact_index >= 0) {
                confirm_remove_artifact_ = -1;
                artifact_action_index_ = 0;
                expanded_artifact_ = (expanded_artifact_ == r.artifact_index) ? -1 : r.artifact_index;
                rebuild_rows();
                mark_dirty();
                return;
            }
            if (r.enum_key == "artifact_actions" && r.artifact_index >= 0) {
                const auto labels = artifact_action_labels(r.artifact_index);
                if (!labels.empty()) {
                    const int slot = std::clamp(artifact_action_index_, 0, static_cast<int>(labels.size()) - 1);
                    run_artifact_action(r.artifact_index, slot);
                }
                return;
            }
            if (r.enum_key == "source_preview" && r.source_index >= 0) {
                open_text_preview_for_source(r.source_index);
                return;
            }
            if (r.enum_key == "global_pack_toggle" && r.global_pack_index >= 0 &&
                surface_ == Surface::Personal) {
                expanded_global_pack_ = (expanded_global_pack_ == r.global_pack_index) ? -1 : r.global_pack_index;
                rebuild_rows();
                mark_dirty();
                return;
            }
            if (r.enum_key == "project_pack_toggle" && r.global_pack_index >= 0) {
                expanded_project_pack_ = (expanded_project_pack_ == r.global_pack_index) ? -1 : r.global_pack_index;
                rebuild_rows();
                mark_dirty();
                return;
            }
            if (r.enum_key == "pack_node_row") {
                open_text_preview_for_pack_node(r.pack_is_project, r.global_pack_index, r.pack_node_index);
                return;
            }
            if (r.enum_key == "source_reindex" && r.source_index >= 0 &&
                r.source_index < static_cast<int>(sources_.sources.size())) {
                const auto& src = sources_.sources[static_cast<std::size_t>(r.source_index)];
                if (handle_ != 0) {
                    char* err = nullptr;
                    const char* scope = (surface_ == Surface::Personal) ? "global" : "project";
                    char* res = taiji_source_reindex_scope(handle_, const_cast<char*>(scope),
                                                           const_cast<char*>(src.id.c_str()), &err);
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
            if (r.enum_key == "source_remove" && r.source_index >= 0 &&
                r.source_index < static_cast<int>(sources_.sources.size())) {
                if (confirm_remove_source_ != r.source_index) {
                    confirm_remove_source_ = r.source_index;
                    mark_dirty();
                    return;
                }
                const int removed = r.source_index;
                const std::string remove_id = sources_.sources[static_cast<std::size_t>(removed)].id;
                confirm_remove_source_ = -1;
                if (handle_ != 0) {
                    char* err = nullptr;
                    const char* scope = (surface_ == Surface::Personal) ? "global" : "project";
                    taiji_source_remove_scope(handle_, const_cast<char*>(scope),
                                              const_cast<char*>(remove_id.c_str()), &err);
                    if (err != nullptr) {
                        inline_error_ = err;
                        std::free(err);
                    }
                    reload_sources_from_backend();
                } else {
                    sources_.sources.erase(sources_.sources.begin() + removed);
                }
                if (expanded_source_ == removed) {
                    expanded_source_ = -1;
                } else if (expanded_source_ > removed) {
                    --expanded_source_;
                }
                if (on_sources_changed_) {
                    on_sources_changed_();
                }
                rebuild_rows();
                selected_row_ = first_interactive_row();
                mark_dirty();
                return;
            }
            if (r.enum_key == "source_add") {
                open_source_add_fuzzy();
                return;
            }
            if (r.enum_key == "repo_add") {
                open_repo_add_fuzzy();
                return;
            }
            if (r.enum_key == "project_instructions_edit") {
                if (project_instructions_action_ == 1) {
                    open_project_instructions_editor();
                } else {
                    open_instructions_overlay();
                }
                return;
            }
            if (r.enum_key == "web_show_qr") {
                if (!web_admin_.running) {
                    toggle_web_lan_server();
                }
                if (web_admin_.running) {
                    qr_overlay_open_ = true;
                    mark_dirty();
                }
                return;
            }
            if (r.enum_key == "web_revoke_paired") {
                run_web_admin_action("{\"action\":\"revoke_paired\"}", "Revoked all paired admin devices.");
                return;
            }
            if (r.enum_key == "web_create_user") {
                open_create_user_overlay();
                return;
            }
            if (r.enum_key == "web_pending_tree") {
                web_pending_expanded_ = !web_pending_expanded_;
                rebuild_rows();
                mark_dirty();
                return;
            }
            if (r.enum_key == "web_accounts_tree") {
                web_accounts_expanded_ = !web_accounts_expanded_;
                rebuild_rows();
                mark_dirty();
                return;
            }
            if (r.enum_key == "web_pending_user") {
                execute_web_user_action(row);
                return;
            }
            if (r.enum_key == "web_account_user" && r.web_user_index >= 0 &&
                r.web_user_index < static_cast<int>(web_admin_.users.size())) {
                open_manage_user_overlay(r.web_user_index);
                return;
            }
            break;
        }
        default:
            break;
    }
    note_dirty();
}

int SettingsModal::look_preview_height(const PanelRect& panel) const {
    if (!is_look_studio_three_col()) {
        return 0;
    }
    const int avail = std::max(0, footer_sep_y(panel) - 1);
    return std::clamp((avail * 44) / 100, 8, 12);
}

int SettingsModal::content_row_start_y() const {
    if (is_look_studio_three_col()) {
        const PanelRect panel = panel_rect();
        // 1 (top border) + preview_h + 1 (divider) + 1 (heading) + optional filter pill row
        return 1 + look_preview_height(panel) + 1 + 1 + (look_zone_filter_.empty() ? 0 : 1);
    }
    return 3;
}

int SettingsModal::look_settings_pane_width(const PanelRect& panel) const {
    return panel.w - nav_width() - 1;
}

int SettingsModal::content_right_x(const PanelRect& panel) const {
    return panel.w - 1;
}

int SettingsModal::look_preview_x(const PanelRect&) const {
    return nav_width() + 1;
}

int SettingsModal::look_preview_w(const PanelRect& panel) const {
    if (!is_look_studio_three_col()) {
        return 0;
    }
    return std::max(0, panel.w - 1 - look_preview_x(panel));
}

tuinator::Rect SettingsModal::look_preview_bounds_for_test() const {
    const PanelRect panel = panel_rect();
    if (is_look_studio_three_col()) {
        const int px = look_preview_x(panel);
        const int pw = look_preview_w(panel);
        return {bounds_.x + panel.x + px, bounds_.y + panel.y + 1, pw, look_preview_height(panel)};
    }
    if (is_look_studio_narrow() && bounds_.height < 24 && look_narrow_preview_open_) {
        const int px = nav_width() + 1;
        const int pw = std::max(0, panel.w - 1 - px);
        return {bounds_.x + panel.x + px, bounds_.y + panel.y + 1, pw, std::max(0, footer_sep_y(panel) - 1)};
    }
    return {};
}

void SettingsModal::select_look_setting_for_test(const std::string& enum_key) {
    if (category_ != Category::Appearance) {
        set_category(Category::Appearance);
    }
    focus_nav_ = false;
    focus_preview_ = false;
    for (int i = 0; i < static_cast<int>(rows_.size()); ++i) {
        if (rows_[static_cast<std::size_t>(i)].enum_key == enum_key) {
            selected_row_ = i;
            sync_content_scroll();
            mark_dirty();
            return;
        }
    }
}

void SettingsModal::clear_look_zone_filter() {
    if (look_zone_filter_.empty()) {
        return;
    }
    look_zone_filter_.clear();
    rebuild_rows();
    selected_row_ = first_interactive_row();
    content_scroll_ = 0;
    sync_content_scroll();
    mark_dirty();
}

void SettingsModal::jump_or_filter_look_zone(const std::string& zone_id, int setting_count) {
    settings_look::PreviewZone target_zone = settings_look::PreviewZone::GlobalChrome;
    for (int z = 0; z <= static_cast<int>(settings_look::PreviewZone::Prompt); ++z) {
        const auto pz = static_cast<settings_look::PreviewZone>(z);
        if (zone_id == settings_look::preview_zone_id(pz)) {
            target_zone = pz;
            break;
        }
    }
    const auto keys = settings_look::preview_zone_setting_keys(target_zone);
    if (keys.empty()) {
        return;
    }
    focus_nav_ = false;
    focus_preview_ = false;
    look_narrow_preview_open_ = false;
    if (setting_count >= 3 || keys.size() >= 3) {
        look_zone_filter_ = zone_id;
        rebuild_rows();
        selected_row_ = first_interactive_row();
        content_scroll_ = 0;
    } else {
        look_zone_filter_.clear();
        rebuild_rows();
        for (int i = 0; i < static_cast<int>(rows_.size()); ++i) {
            if (rows_[static_cast<std::size_t>(i)].enum_key == keys.front()) {
                selected_row_ = i;
                break;
            }
        }
    }
    sync_content_scroll();
    mark_dirty();
}

bool SettingsModal::hit_look_preview_toggle(tuinator::Point local) const {
    if (!is_look_studio_narrow()) {
        return false;
    }
    const PanelRect panel = panel_rect();
    if (local.y != panel.y) {
        return false;
    }
    const std::string label = look_preview_enabled_ ? "Preview: On" : "Preview: Off";
    const int pw = settings_ui::pill_width(label);
    const int px = panel.x + std::max(nav_width() + 2, panel.w - pw - 2);
    return local.x >= px && local.x < px + pw;
}

bool SettingsModal::hit_look_filter_pill(tuinator::Point local) const {
    if (category_ != Category::Appearance || look_zone_filter_.empty()) {
        return false;
    }
    const PanelRect panel = panel_rect();
    const int left = panel.x + nav_width() + 2;
    const int right = panel.x + content_right_x(panel) - 1;
    const int pill_y = panel.y + (is_look_studio_three_col() ? (1 + look_preview_height(panel) + 2) : 2);
    return local.y == pill_y && local.x >= left && local.x < right;
}

bool SettingsModal::hit_look_preview_pane(tuinator::Point local) const {
    const PanelRect panel = panel_rect();
    if (is_look_studio_three_col()) {
        const int left = panel.x + look_preview_x(panel);
        const int right = left + look_preview_w(panel);
        const int ph = look_preview_height(panel);
        return local.x >= left && local.x < right && local.y >= panel.y + 1 && local.y < panel.y + 1 + ph;
    }
    if (is_look_studio_narrow() && look_narrow_preview_open_) {
        const int left = panel.x + nav_width() + 1;
        const int right = panel.x + panel.w - 1;
        return local.x >= left && local.x < right && local.y >= panel.y + 1 && local.y < panel.y + footer_sep_y(panel);
    }
    return false;
}

SettingsModal::PanelRect SettingsModal::panel_rect() const {
    PanelRect panel;
    if (!open_) {
        return panel;
    }
    const int max_w = std::max(48, bounds_.width - 4);
    const int max_h = std::max(18, bounds_.height - 4);
    panel.w = std::min(100, max_w);
    if (is_look_studio_three_col()) {
        panel.h = std::min(34, max_h);
    } else {
        panel.h = std::min(26, max_h);
    }
    panel.x = std::max(0, (bounds_.width - panel.w) / 2);
    panel.y = std::max(0, (bounds_.height - panel.h) / 2);
    return panel;
}

tuinator::Rect SettingsModal::panel_bounds() const {
    const PanelRect panel = panel_rect();
    return {bounds_.x + panel.x, bounds_.y + panel.y, panel.w, panel.h};
}

tuinator::Point SettingsModal::to_local(tuinator::Point point) const {
    return {point.x - bounds_.x, point.y - bounds_.y};
}

tuinator::Size SettingsModal::preferred_size() const {
    if (!open_) {
        return {0, 0};
    }
    return bounds_.size();
}

void SettingsModal::layout(tuinator::Rect bounds) {
    bounds_ = bounds;
}

void SettingsModal::paint_frame(tuinator::Canvas& clipped, const PanelRect& panel) const {
    const tuinator::Theme& theme = ui_app_theme();
    const settings_ui::Palette pal = settings_ui::palette(any_child_overlay_open());
    tuinator::Style border;
    border.foreground_rgb = pal.border_default;
    border.background_rgb = pal.bg_panel;
    const int nav_w = nav_width();
    const int sep_y = footer_sep_y(panel);
    const tuinator::Rect inner{0, 0, panel.w, panel.h};

    clipped.draw_box(inner, border, theme.glyphs);
    for (int x = 1; x < panel.w - 1; ++x) {
        clipped.draw_text({x, sep_y}, "─", border);
    }
    for (int y = 1; y < sep_y; ++y) {
        clipped.draw_text({nav_w, y}, "│", border);
    }
    clipped.draw_text({nav_w, 0}, "┬", border);
    clipped.draw_text({nav_w, sep_y}, "┴", border);
    if (is_look_studio_three_col()) {
        const int div_y = 1 + look_preview_height(panel);
        clipped.draw_text({nav_w, div_y}, "├", border);
        for (int x = nav_w + 1; x < panel.w - 1; ++x) {
            clipped.draw_text({x, div_y}, "─", border);
        }
        clipped.draw_text({panel.w - 1, div_y}, "┤", border);
    }
}

void SettingsModal::paint_content_row(tuinator::Canvas& clipped, const Row& row, int y, int content_x, int value_x,
                                      int value_w, bool selected) const {
    const settings_ui::Palette pal = settings_ui::palette(any_child_overlay_open());
    const int pane_left = nav_width() + 1;
    const int pane_w = std::max(1, value_x + value_w - pane_left + 1);
    const int right_anchor_x = value_x + value_w - 1;
    const bool pane_focused = !focus_nav_ && !any_child_overlay_open();

    if (row.kind == Row::Kind::Gap) {
        return;
    }
    if (row.kind == Row::Kind::Section) {
        tuinator::Style section;
        section.foreground_rgb = pal.text_primary;
        section.background_rgb = pal.bg_panel;
        section.bold = true;
        clipped.draw_text({content_x, y}, clip(row.label, value_x + value_w - content_x), section);
        return;
    }

    const bool is_tree_child = (row.enum_key == "web_pending_user" || row.enum_key == "web_account_user" ||
                                row.enum_key == "web_pending_empty" || row.enum_key == "web_accounts_empty");
    const bool is_accounts_header = (row.enum_key == "web_accounts_tree");
    const bool row_highlight = selected;
    const tuinator::Rgb row_bg =
        row_highlight ? (pane_focused ? pal.bg_row_focus : pal.bg_row_focus_dim) : pal.bg_panel;

    if (row_highlight) {
        tuinator::Style bg_fill;
        bg_fill.background_rgb = row_bg;
        clipped.fill_rect({pane_left, y, pane_w, 1}, ' ', bg_fill);
        tuinator::Style bar;
        bar.foreground_rgb = pane_focused ? pal.accent_primary : pal.text_muted;
        bar.background_rgb = row_bg;
        clipped.draw_text({pane_left, y}, "▎", bar);
    }

    tuinator::Style key_style;
    key_style.foreground_rgb = row_highlight ? pal.text_primary : pal.text_label;
    key_style.background_rgb = row_bg;
    if (row.enum_key == "none" || row.enum_key == "web_pending_empty" || row.enum_key == "web_accounts_empty") {
        key_style.foreground_rgb = pal.text_muted;
    }

    tuinator::Style value_style;
    value_style.foreground_rgb = pal.text_primary;
    value_style.background_rgb = row_bg;

    bool mcp_expandable = false;
    std::string mcp_server_name;
    if (row.kind == Row::Kind::MCPToggle && row.mcp_index >= 0 &&
        row.mcp_index < static_cast<int>(draft_.mcp_available.size())) {
        mcp_server_name = draft_.mcp_available[static_cast<std::size_t>(row.mcp_index)];
        mcp_expandable = mcp_server_has_tools(mcp_server_name);
    }
    const bool mcp_tool_child = row.kind == Row::Kind::MCPToolToggle;

    int label_x = content_x;
    if (mcp_expandable) {
        tuinator::Style expand_style = key_style;
        if (row_highlight && pane_focused) {
            expand_style.foreground_rgb = pal.accent_primary;
        }
        const std::string expand_glyph =
            mcp_server_expanded(mcp_server_name) ? std::string("▾ ") : std::string("▸ ");
        clipped.draw_text({label_x, y}, expand_glyph, expand_style);
        label_x += 2;
    } else if (mcp_tool_child) {
        label_x += 2;
    }

    // Full-width horizontal action bar for Artifacts and Sources (left / center / right).
    if (row.kind == Row::Kind::Action &&
        (row.enum_key == "artifact_actions" || row.enum_key == "source_actions")) {
        const bool is_artifact = (row.enum_key == "artifact_actions");
        const std::vector<std::string> labels =
            is_artifact ? artifact_action_labels(row.artifact_index) : source_action_labels(row.source_index);
        if (labels.empty()) {
            return;
        }
        const int left_x = content_x + 2;
        const int right_x = value_x + value_w - 1;
        const auto slots = settings_ui::layout_action_bar(left_x, right_x, labels);
        const int focused_slot = std::clamp(is_artifact ? artifact_action_index_ : source_action_index_, 0,
                                            static_cast<int>(labels.size()) - 1);
        const bool has_preview = is_artifact ||
                                 (row.source_index >= 0 &&
                                  row.source_index < static_cast<int>(sources_.sources.size()) &&
                                  !sources_.sources[static_cast<std::size_t>(row.source_index)].is_error());
        const bool is_promoted = is_artifact && row.artifact_index >= 0 &&
                                 row.artifact_index < static_cast<int>(artifacts_.artifacts.size()) &&
                                 is_artifact_promoted(artifacts_.artifacts[static_cast<std::size_t>(row.artifact_index)]);
        for (std::size_t i = 0; i < labels.size(); ++i) {
            const bool slot_focus = selected && pane_focused && static_cast<int>(i) == focused_slot;
            const bool is_preview = has_preview && i == 0;
            const bool is_remove = (i + 1 == labels.size());
            tuinator::Rgb pill_bg = pal.bg_chip;
            tuinator::Rgb pill_fg = pal.text_primary;
            if (is_preview) {
                pill_bg = slot_focus ? pal.accent_primary
                                     : settings_ui::blend_rgb(pal.accent_primary, pal.bg_panel, 0.14f);
                pill_fg = settings_ui::contrast_on_fill(pill_bg);
            } else if (is_remove) {
                const bool confirming = is_artifact ? (confirm_remove_artifact_ == row.artifact_index)
                                                    : (confirm_remove_source_ == row.source_index);
                pill_bg = (slot_focus || confirming)
                              ? pal.semantic_danger_fill
                              : settings_ui::blend_rgb(pal.semantic_danger_fill, pal.bg_panel, 0.14f);
                pill_fg = settings_ui::contrast_on_fill(pill_bg);
            } else if (is_promoted) {
                pill_bg = settings_ui::blend_rgb(pal.bg_chip, pal.semantic_on, slot_focus ? 0.28f : 0.16f);
                pill_fg = pal.semantic_on;
            } else {
                pill_bg = slot_focus ? settings_ui::blend_rgb(pal.bg_chip, pal.accent_primary, 0.22f) : pal.bg_chip;
                pill_fg = slot_focus ? pal.text_primary : pal.text_label;
            }
            settings_ui::draw_pill(clipped, slots[i].x, y, labels[i], pill_bg, pill_fg, row_bg, slot_focus);
        }
        return;
    }

    const int label_budget = std::max(1, key_col_width() - (label_x - content_x));
    if (row.enum_key == "source_toggle" && row.source_index >= 0 &&
        row.source_index < static_cast<int>(sources_.sources.size())) {
        const auto& src = sources_.sources[static_cast<std::size_t>(row.source_index)];
        const bool dim_src = (src.mode == "off");
        tuinator::Style header_style = key_style;
        if (dim_src) {
            header_style.foreground_rgb = pal.text_muted;
        } else if (src.is_error()) {
            header_style.foreground_rgb = settings_ui::blend_rgb(pal.text_label, pal.semantic_danger_idle, 0.45f);
        }
        const std::string chev = (expanded_source_ == row.source_index) ? "▾ " : "▸ ";
        clipped.draw_text({label_x, y}, chev, header_style);
        int cx = label_x + tuinator::text_display_width(chev);
        tuinator::Style dot_style = header_style;
        const char* dot = "● ";
        if (src.is_error()) {
            dot_style.foreground_rgb = pal.semantic_danger_idle;
            dot = "● ";
        } else if (dim_src) {
            dot_style.foreground_rgb = pal.semantic_off;
            dot = "○ ";
        } else {
            dot_style.foreground_rgb = pal.semantic_on;
            dot = "● ";
        }
        clipped.draw_text({cx, y}, dot, dot_style);
        cx += 2;
        const std::string title = src.title.empty() ? src.id : src.title;
        clipped.draw_text({cx, y}, clip(title, std::max(1, key_col_width() - (cx - content_x))), header_style);
    } else if (row.enum_key == "artifact_toggle" && row.artifact_index >= 0 &&
               row.artifact_index < static_cast<int>(artifacts_.artifacts.size())) {
        const auto& art = artifacts_.artifacts[static_cast<std::size_t>(row.artifact_index)];
        const std::string chev = (expanded_artifact_ == row.artifact_index) ? "▾ " : "▸ ";
        clipped.draw_text({label_x, y}, chev, key_style);
        int cx = label_x + tuinator::text_display_width(chev);
        const std::string badge = "[" + taiji::artifacts_ui::artifact_kind_badge(art.kind) + "]";
        tuinator::Style badge_style = key_style;
        badge_style.foreground_rgb = art.is_binary_media() ? pal.semantic_half : ui_git_branch_accent();
        clipped.draw_text({cx, y}, badge, badge_style);
        cx += tuinator::text_display_width(badge) + 1;
        const std::string title = art.title.empty() ? art.id : art.title;
        const int title_budget = std::max(1, key_col_width() - (cx - content_x) - 2);
        clipped.draw_text({cx, y}, clip(title, title_budget), key_style);
    } else if ((row.enum_key == "global_pack_toggle" || row.enum_key == "project_pack_toggle") &&
               row.global_pack_index >= 0) {
        const bool is_proj = (row.enum_key == "project_pack_toggle");
        const auto& list = is_proj ? sources_.project_packs : sources_.global_packs;
        if (row.global_pack_index < static_cast<int>(list.size())) {
            const auto& pack = list[static_cast<std::size_t>(row.global_pack_index)];
            const bool expanded = is_proj ? (expanded_project_pack_ == row.global_pack_index)
                                          : (expanded_global_pack_ == row.global_pack_index);
            tuinator::Style header_style = key_style;
            if (!is_proj && surface_ != Surface::Personal && !pack.enabled) {
                header_style.foreground_rgb = pal.text_muted;
            }
            const std::string chev = expanded ? "▾ " : "▸ ";
            clipped.draw_text({label_x, y}, chev, header_style);
            const int cx = label_x + tuinator::text_display_width(chev);
            clipped.draw_text({cx, y}, clip(pack.name, std::max(1, key_col_width() - (cx - content_x))), header_style);
        }
    } else if (row.enum_key == "pack_node_row") {
        tuinator::Style node_style = key_style;
        if (row.pack_is_project && row.global_pack_index >= 0 &&
            row.global_pack_index < static_cast<int>(sources_.project_packs.size())) {
            const auto& p = sources_.project_packs[static_cast<std::size_t>(row.global_pack_index)];
            if (p.read_only) {
                node_style.foreground_rgb = pal.text_muted;
            }
        }
        const int nx = label_x + 2;
        clipped.draw_text({nx, y}, clip(row.label, std::max(1, key_col_width() - (nx - content_x))), node_style);
    } else if (row.enum_key == "repo_toggle" && row.repo_index >= 0 &&
        row.repo_index < static_cast<int>(draft_.repos.size())) {
        const auto& repo = draft_.repos[static_cast<std::size_t>(row.repo_index)];
        const bool dim_repo = !repo.enabled;
        tuinator::Style header_style = key_style;
        if (dim_repo) {
            header_style.foreground_rgb = pal.text_muted;
        } else if (!repo.exists) {
            header_style.foreground_rgb = settings_ui::blend_rgb(pal.text_label, pal.semantic_danger_idle, 0.45f);
        }
        const std::string chev = (expanded_repo_ == row.repo_index) ? "▾ " : "▸ ";
        clipped.draw_text({label_x, y}, chev, header_style);
        int cx = label_x + tuinator::text_display_width(chev);
        tuinator::Style dot_style = header_style;
        const char* dot = "● ";
        if (!repo.exists) {
            dot_style.foreground_rgb = pal.semantic_danger_idle;
            dot = repo.enabled ? "● " : "○ ";
        } else if (!repo.enabled) {
            dot_style.foreground_rgb = pal.semantic_off;
            dot = "○ ";
        } else {
            dot_style.foreground_rgb = pal.semantic_on;
            dot = "● ";
        }
        clipped.draw_text({cx, y}, dot, dot_style);
        cx += 2;
        const std::string alias = repo.name.empty() ? ("repo-" + std::to_string(row.repo_index + 1)) : repo.name;
        clipped.draw_text({cx, y}, clip(alias, std::max(1, key_col_width() - (cx - content_x))), header_style);
    } else if (is_tree_child && (row.label.rfind("  ├─ ", 0) == 0 || row.label.rfind("  └─ ", 0) == 0)) {
        const std::string conn = row.label.substr(0, 9); // "  ├─ " or "  └─ " (UTF-8: 2+3+3+1=9 bytes)
        const std::string name = row.label.substr(9);
        tuinator::Style conn_style;
        conn_style.foreground_rgb = pal.border_default;
        conn_style.background_rgb = row_bg;
        clipped.draw_text({label_x, y}, conn, conn_style);
        const int conn_w = tuinator::text_display_width(conn);
        clipped.draw_text({label_x + conn_w, y}, clip(name, std::max(1, label_budget - conn_w)), key_style);
    } else {
        clipped.draw_text({label_x, y}, clip(row.label, label_budget), key_style);
    }

    if (is_accounts_header || row.enum_key == "web_pending_tree" || row.enum_key == "web_pending_empty" ||
        row.enum_key == "web_accounts_empty") {
        return;
    }

    if (row.enum_key == "pack_node_row") {
        const auto& list = row.pack_is_project ? sources_.project_packs : sources_.global_packs;
        if (row.global_pack_index >= 0 && row.global_pack_index < static_cast<int>(list.size())) {
            const auto& pack = list[static_cast<std::size_t>(row.global_pack_index)];
            if (row.pack_node_index >= 0 && row.pack_node_index < static_cast<int>(pack.nodes.size())) {
                const auto& n = pack.nodes[static_cast<std::size_t>(row.pack_node_index)];
                const std::string badge = " " + taiji::sources_ui::injection_short_badge(n.injection) + " ";
                tuinator::Rgb badge_fg = pal.text_muted;
                if (n.injection == "always") {
                    badge_fg = pal.semantic_on;
                } else if (n.injection == "semantic") {
                    badge_fg = ui_git_branch_accent();
                } else if (n.injection == "keyword") {
                    badge_fg = pal.semantic_half;
                }
                const tuinator::Rgb chip_bg = settings_ui::blend_rgb(row_bg, badge_fg, 0.14f);
                tuinator::Style chip_style;
                chip_style.foreground_rgb = badge_fg;
                chip_style.background_rgb = chip_bg;
                const int chip_w = tuinator::text_display_width(badge);
                clipped.draw_text({value_x, y}, badge, chip_style);

                int tail_x = value_x + chip_w;
                std::string tail = " " + taiji::sources_ui::format_node_size(n.token_estimate, n.char_count);
                if (n.read_only || pack.read_only) {
                    tail += " [RO]";
                }
                if (!n.description.empty()) {
                    tail += " · " + n.description;
                } else if (!n.keywords.empty()) {
                    tail += " · " + n.keywords[0];
                    for (std::size_t k = 1; k < n.keywords.size() && k < 3; ++k) {
                        tail += ", " + n.keywords[k];
                    }
                }
                tuinator::Style tail_style = value_style;
                tail_style.foreground_rgb = pal.text_muted;
                if (tail_x < value_x + value_w) {
                    clipped.draw_text({tail_x, y}, clip(tail, value_x + value_w - tail_x), tail_style);
                }
            }
        }
        return;
    }

    if (row.enum_key == "artifact_toggle" && row.artifact_index >= 0 &&
        row.artifact_index < static_cast<int>(artifacts_.artifacts.size())) {
        const auto& art = artifacts_.artifacts[static_cast<std::size_t>(row.artifact_index)];
        const std::string meta = "v" + std::to_string(art.version) + " · " +
                                 taiji::artifacts_ui::format_bytes_compact(art.size_bytes);
        tuinator::Style tail_style = value_style;
        tail_style.foreground_rgb = pal.text_muted;
        const std::string shown = clip(meta, value_w);
        const int shown_w = tuinator::text_display_width(shown);
        const int draw_x = std::max(value_x, right_anchor_x - shown_w + 1);
        clipped.draw_text({draw_x, y}, shown, tail_style);
        return;
    }

    if (row.enum_key == "source_toggle" && row.source_index >= 0 &&
        row.source_index < static_cast<int>(sources_.sources.size())) {
        const auto& src = sources_.sources[static_cast<std::size_t>(row.source_index)];
        const bool dim_src = (src.mode == "off");
        const std::string badge_txt = taiji::sources_ui::source_mode_badge(src);
        tuinator::Rgb badge_fg = pal.text_muted;
        if (src.is_error()) {
            badge_fg = pal.semantic_danger_idle;
        } else if (dim_src) {
            badge_fg = pal.text_muted;
        } else if (src.mode == "pin") {
            badge_fg = ui_git_branch_accent();
        } else {
            badge_fg = pal.semantic_half;
        }
        const std::string chip = (badge_txt.size() == 1) ? ("  " + badge_txt + " ") : (" " + badge_txt + " ");
        const int chip_w = tuinator::text_display_width(chip);
        const tuinator::Rgb chip_bg = settings_ui::blend_rgb(row_bg, badge_fg, dim_src ? 0.08f : 0.14f);
        tuinator::Style chip_style;
        chip_style.foreground_rgb = badge_fg;
        chip_style.background_rgb = chip_bg;
        if (!dim_src && src.is_error()) {
            chip_style.bold = true;
        }
        clipped.draw_text({value_x, y}, chip, chip_style);

        const int tail_x = value_x + chip_w;
        tuinator::Style tail_style = value_style;
        tail_style.foreground_rgb = pal.text_muted;
        const std::string tail = " · ~" + taiji::sources_ui::format_compact_count(src.token_estimate) + " tok · " + src.kind;
        if (tail_x < value_x + value_w) {
            clipped.draw_text({tail_x, y}, clip(tail, value_x + value_w - tail_x), tail_style);
        }
        return;
    }

    if (row.enum_key == "repo_toggle" && row.repo_index >= 0 &&
        row.repo_index < static_cast<int>(draft_.repos.size())) {
        const auto& repo = draft_.repos[static_cast<std::size_t>(row.repo_index)];
        const bool dim_repo = !repo.enabled;
        const bool blocked = repo.enabled && !blocked_tools_for_repo_preset(draft_, repo.preset).empty();
        std::string badge_txt = repo.exists ? repo_preset_short_badge(repo.preset) : "!";
        tuinator::Rgb badge_fg = pal.text_muted;
        if (!repo.exists) {
            badge_fg = pal.semantic_danger_idle;
        } else if (dim_repo) {
            badge_fg = pal.text_muted;
        } else if (blocked) {
            badge_fg = pal.semantic_half;
        } else if (repo.preset == "read_only") {
            badge_fg = settings_ui::blend_rgb(ui_git_branch_accent(), ui_secondary_text(), 0.30f);
        } else if (repo.preset == "full") {
            badge_fg = settings_ui::blend_rgb(ui_quick_action_git(), ui_danger(), 0.25f);
        } else {
            badge_fg = pal.semantic_half;
        }
        const std::string chip = (badge_txt.size() == 1) ? ("  " + badge_txt + " ") : (" " + badge_txt + " ");
        const int chip_w = tuinator::text_display_width(chip);
        const tuinator::Rgb chip_bg = settings_ui::blend_rgb(row_bg, badge_fg, dim_repo ? 0.08f : 0.14f);
        tuinator::Style chip_style;
        chip_style.foreground_rgb = badge_fg;
        chip_style.background_rgb = chip_bg;
        if (!dim_repo && (!repo.exists || blocked)) {
            chip_style.bold = true;
        }
        clipped.draw_text({value_x, y}, chip, chip_style);

        int tail_x = value_x + chip_w;
        tuinator::Style tail_style = value_style;
        tail_style.foreground_rgb = pal.text_muted;
        std::string tail;
        if (repo.is_git) {
            tail += " · [git]";
        }
        if (!repo.path.empty()) {
            const int remaining = (value_x + value_w) - tail_x - tuinator::text_display_width(tail) - 3;
            if (remaining >= 10) {
                tail += " · " + middle_ellipsize(abbreviate_home_path(repo.path), remaining);
            }
        }
        if (!tail.empty() && tail_x < value_x + value_w) {
            clipped.draw_text({tail_x, y}, clip(tail, value_x + value_w - tail_x), tail_style);
        }
        return;
    }

    const std::string value = row_value_text(row);
    const bool dim_value = value.find("inherit (") == 0 || value.find("(default)") != std::string::npos ||
                           value.find("(empty)") != std::string::npos || value.find("(none)") != std::string::npos ||
                           value == "0 (unlimited)" || value == "(server stopped)";
    if (dim_value) {
        value_style.foreground_rgb = pal.text_muted;
    } else if (is_project_surface() && row_is_project_overridden(row)) {
        value_style.foreground_rgb = pal.text_primary;
        value_style.bold = true;
    }

    // 3.1 Flags & Tri-State Toggles (no background box)
    if (row.kind == Row::Kind::MCPToggle && row.enum_key == "project_mcp" && row.mcp_index >= 0 &&
        row.mcp_index < static_cast<int>(draft_.mcp_available.size())) {
        const std::string& server = draft_.mcp_available[static_cast<std::size_t>(row.mcp_index)];
        const bool global_on =
            std::find(draft_.mcp_enabled.begin(), draft_.mcp_enabled.end(), server) != draft_.mcp_enabled.end();
        const auto pit = draft_.project_mcp_policy.find(server);
        tuinator::Style toggle = value_style;
        std::string rendered;
        if (pit == draft_.project_mcp_policy.end()) {
            toggle.foreground_rgb = pal.text_muted;
            rendered = std::string(global_on ? "● " : "○ ") + "inherit (" + (global_on ? "on" : "off") + ")";
        } else {
            toggle.foreground_rgb = pit->second ? pal.semantic_on : pal.semantic_off;
            toggle.bold = true;
            rendered = std::string(pit->second ? "● " : "○ ") + (pit->second ? "on" : "off") + " (override)";
        }
        clipped.draw_text({value_x, y}, clip(rendered, value_w), toggle);
        return;
    }
    if (row.kind == Row::Kind::BoolToggle || row.kind == Row::Kind::MCPToggle ||
        row.kind == Row::Kind::MCPToolToggle || row.kind == Row::Kind::PackAllowToggle) {
        bool on = false;
        if (row.kind == Row::Kind::PackAllowToggle) {
            if (row.pack_index >= 0 && row.pack_index < static_cast<int>(draft_.packs_available.size())) {
                on = pack_enabled(draft_.packs_available[static_cast<std::size_t>(row.pack_index)]);
            }
        } else {
            on = row_bool_toggle_on(row);
        }
        tuinator::Style toggle = value_style;
        toggle.foreground_rgb = on ? pal.semantic_on : pal.semantic_off;
        const std::string rendered = (on ? "● " : "○ ") + value;
        clipped.draw_text({value_x, y}, clip(rendered, value_w), toggle);
        return;
    }
    if (row.kind == Row::Kind::BuiltinToolToggle) {
        const std::string global_effect = tool_star_effect(draft_, row.builtin_tool_name);
        const std::string extra = tool_extra_rules(draft_, row.builtin_tool_name);
        if (row.enum_key == "project_builtin_tool") {
            const std::string proj_effect = project_builtin_tool_effect(row.builtin_tool_name);
            const bool overridden = !proj_effect.empty();
            const std::string eff = overridden ? proj_effect : global_effect;
            tuinator::Style toggle = value_style;
            std::string glyph = "◐ ";
            if (!overridden) {
                toggle.foreground_rgb = pal.text_muted;
                glyph = (eff == "allow") ? "● " : ((eff == "deny") ? "○ " : "◐ ");
            } else if (eff == "allow") {
                toggle.foreground_rgb = pal.semantic_on;
                toggle.bold = true;
                glyph = "● ";
            } else if (eff == "deny") {
                toggle.foreground_rgb = pal.semantic_off;
                toggle.bold = true;
                glyph = "○ ";
            } else {
                toggle.foreground_rgb = pal.semantic_half;
                toggle.bold = true;
            }
            const std::string main_txt =
                overridden ? (glyph + eff) : (glyph + "inherit (" + global_effect + ")");
            clipped.draw_text({value_x, y}, clip(main_txt, value_w), toggle);
            std::string prov = overridden ? ("project=" + proj_effect) : ("global=" + global_effect);
            if (!extra.empty()) {
                prov += "  " + extra;
            }
            const int mw = tuinator::text_display_width(main_txt) + 2;
            if (mw < value_w) {
                tuinator::Style prov_style = value_style;
                prov_style.foreground_rgb = overridden ? pal.accent_primary_tint : pal.text_muted;
                prov_style.bold = false;
                clipped.draw_text({value_x + mw, y}, clip(prov, value_w - mw), prov_style);
            }
            return;
        }
        tuinator::Style toggle = value_style;
        std::string glyph = "◐ ";
        if (global_effect == "allow") {
            toggle.foreground_rgb = pal.semantic_on;
            glyph = "● ";
        } else if (global_effect == "deny") {
            toggle.foreground_rgb = pal.semantic_off;
            glyph = "○ ";
        } else {
            toggle.foreground_rgb = pal.semantic_half;
        }
        const std::string main_txt = glyph + global_effect;
        clipped.draw_text({value_x, y}, clip(main_txt, value_w), toggle);
        if (!extra.empty()) {
            const int mw = tuinator::text_display_width(main_txt) + 2;
            if (mw < value_w) {
                tuinator::Style extra_style = value_style;
                extra_style.foreground_rgb = pal.text_muted;
                clipped.draw_text({value_x + mw, y}, clip(extra, value_w - mw), extra_style);
            }
        }
        return;
    }
    if (row.kind == Row::Kind::SkillAllowToggle) {
        if (row.skill_index < 0 || row.skill_index >= static_cast<int>(draft_.skills_available.size())) {
            return;
        }
        const std::string& name = draft_.skills_available[static_cast<std::size_t>(row.skill_index)];
        if (row.enum_key == "project_skill") {
            const std::string global_state = skill_state(name);
            const auto pit = draft_.project_skills_policy.find(name);
            tuinator::Style toggle = value_style;
            std::string rendered;
            if (pit == draft_.project_skills_policy.end()) {
                toggle.foreground_rgb = pal.text_muted;
                const char* g = global_state == "pinned" ? "● " : (global_state == "off" ? "○ " : "◐ ");
                rendered = std::string(g) + "inherit (" + global_state + ")";
            } else {
                const std::string& st = pit->second;
                if (st == "pinned") {
                    toggle.foreground_rgb = pal.semantic_on;
                    rendered = "● pinned (override)";
                } else if (st == "auto") {
                    toggle.foreground_rgb = pal.semantic_half;
                    rendered = "◐ auto (override)";
                } else {
                    toggle.foreground_rgb = pal.semantic_off;
                    rendered = "○ off (override)";
                }
                toggle.bold = true;
            }
            clipped.draw_text({value_x, y}, clip(rendered, value_w), toggle);
            return;
        }
        const std::string state = skill_state(name);
        tuinator::Style toggle = value_style;
        std::string rendered;
        if (state == "pinned") {
            toggle.foreground_rgb = pal.semantic_on;
            rendered = "● " + value;
        } else if (state == "auto") {
            toggle.foreground_rgb = pal.semantic_half;
            rendered = "◐ " + value;
        } else {
            toggle.foreground_rgb = pal.semantic_off;
            rendered = "○ " + value;
        }
        clipped.draw_text({value_x, y}, clip(rendered, value_w), toggle);
        return;
    }

    // 3.3 Inline Action Buttons (Iconless Powerline Pills)
    if (row.kind == Row::Kind::Action && row.enum_key == "project_instructions_edit") {
        const bool view_focus = selected && pane_focused && project_instructions_action_ == 0;
        const bool editor_focus = selected && pane_focused && project_instructions_action_ == 1;
        const int vw = settings_ui::draw_pill(
            clipped, value_x, y, "View/Edit",
            view_focus ? pal.accent_primary : pal.bg_chip,
            view_focus ? pal.accent_on_fill : pal.accent_primary_tint, row_bg, view_focus);
        const int editor_x = value_x + vw + 2;
        if (editor_x < value_x + value_w) {
            settings_ui::draw_pill(
                clipped, editor_x, y, "Open in Editor",
                editor_focus ? pal.accent_primary : pal.bg_chip,
                editor_focus ? pal.accent_on_fill : pal.text_label, row_bg, editor_focus);
        }
        return;
    }
    if (row.enum_key == "sources_pinned_budget") {
        tuinator::Style bstyle = value_style;
        const double ratio = sources_.max_pinned_chars > 0
                                 ? static_cast<double>(sources_.pinned_chars) /
                                       static_cast<double>(sources_.max_pinned_chars)
                                 : 0.0;
        if (ratio > 1.0) {
            bstyle.foreground_rgb = pal.semantic_danger_idle;
            bstyle.bold = true;
        } else if (ratio > 0.8) {
            bstyle.foreground_rgb = pal.semantic_half;
            bstyle.bold = true;
        } else {
            bstyle.foreground_rgb = pal.semantic_on;
        }
        clipped.draw_text({value_x, y}, clip(value, value_w), bstyle);
        return;
    }
    if (row.enum_key == "source_status" && row.source_index >= 0 &&
        row.source_index < static_cast<int>(sources_.sources.size())) {
        const auto& src = sources_.sources[static_cast<std::size_t>(row.source_index)];
        tuinator::Style sstyle = value_style;
        sstyle.foreground_rgb = src.is_error() ? pal.semantic_danger_idle : pal.semantic_on;
        clipped.draw_text({value_x, y}, clip(value, value_w), sstyle);
        return;
    }
    if (row.kind == Row::Kind::Action &&
        (row.enum_key == "web_show_qr" || row.enum_key == "web_revoke_paired" || row.enum_key == "web_create_user" ||
         row.enum_key == "repo_add" || row.enum_key == "repo_remove" ||
         row.enum_key == "source_add" || row.enum_key == "source_remove" ||
         row.enum_key == "source_reindex" || row.enum_key == "source_preview" ||
         row.enum_key == "artifact_preview" || row.enum_key == "artifact_promote" ||
         row.enum_key == "artifact_remove")) {
        const bool is_danger = (row.enum_key == "web_revoke_paired" || row.enum_key == "repo_remove" ||
                                row.enum_key == "source_remove" || row.enum_key == "artifact_remove");
        const bool is_disabled = (row.enum_key == "web_revoke_paired" && web_admin_.paired_devices_count <= 0);
        const bool active_fill = selected && pane_focused && !is_disabled;
        tuinator::Rgb pill_bg = pal.bg_chip;
        tuinator::Rgb pill_fg = pal.text_primary;
        if (is_disabled) {
            pill_bg = pal.bg_chip;
            pill_fg = pal.text_muted;
        } else if (active_fill) {
            pill_bg = is_danger ? pal.semantic_danger_fill : pal.accent_primary;
            pill_fg = pal.accent_on_fill;
        } else if (is_danger) {
            pill_fg = pal.semantic_danger_idle;
        } else if (row.enum_key == "web_create_user" || row.enum_key == "repo_add" || row.enum_key == "source_add") {
            pill_fg = pal.accent_primary_tint;
        }
        settings_ui::draw_pill(clipped, value_x, y, value, pill_bg, pill_fg, row_bg, active_fill);
        return;
    }

    // 3.7 Account child row: metadata muted + right-anchored Manage ›
    if (row.kind == Row::Kind::Action && row.enum_key == "web_account_user") {
        tuinator::Style meta_style = value_style;
        meta_style.foreground_rgb = pal.text_muted;
        const std::string manage_txt = "Manage ›";
        const int manage_w = tuinator::text_display_width(manage_txt);
        const int meta_budget = std::max(0, value_w - manage_w - 2);
        clipped.draw_text({value_x, y}, clip(value, meta_budget), meta_style);
        tuinator::Style manage_style = value_style;
        manage_style.foreground_rgb = (selected && pane_focused) ? pal.accent_primary : pal.text_label;
        manage_style.bold = (selected && pane_focused);
        clipped.draw_text({std::max(value_x, right_anchor_x - manage_w + 1), y}, manage_txt, manage_style);
        return;
    }

    // 3.7 Pending request row: green Approve / red Reject powerline pills
    if (row.kind == Row::Kind::Action && row.enum_key == "web_pending_user") {
        bool is_reject = false;
        if (row.web_user_index >= 0 && row.web_user_index < static_cast<int>(web_admin_.users.size())) {
            is_reject = (web_admin_.users[static_cast<std::size_t>(row.web_user_index)].pending_action == "reject");
        }
        const bool approve_focus = selected && pane_focused && !is_reject;
        const bool reject_focus = selected && pane_focused && is_reject;
        const int aw = settings_ui::draw_pill(
            clipped, value_x, y, "Approve",
            approve_focus ? pal.semantic_on : pal.bg_chip,
            approve_focus ? pal.accent_on_fill : pal.semantic_on, row_bg, approve_focus);
        const int reject_x = value_x + aw + 2;
        if (reject_x < value_x + value_w) {
            settings_ui::draw_pill(
                clipped, reject_x, y, "Reject",
                reject_focus ? pal.semantic_danger_fill : pal.bg_chip,
                reject_focus ? pal.accent_on_fill : pal.semantic_danger_idle, row_bg, reject_focus);
        }
        return;
    }

    // 3.2 Unified Selector (inline row: zero shift on focus, k/N + right-anchored ▾)
    if (row.kind == Row::Kind::EnumCycle || row.kind == Row::Kind::ProviderCycle ||
        row.kind == Row::Kind::PresetCombo ||
        (row.kind == Row::Kind::Text && (row.enum_key == "model" || row.enum_key == "project_model"))) {
        if (row.enum_key == "repo_preset" && row.repo_index >= 0 &&
            row.repo_index < static_cast<int>(draft_.repos.size()) &&
            !blocked_tools_for_repo_preset(draft_, draft_.repos[static_cast<std::size_t>(row.repo_index)].preset)
                 .empty()) {
            value_style.foreground_rgb = pal.semantic_half;
        }
        int cur_idx = 0;
        int total_cnt = 0;
        const bool has_count = enum_option_index_and_count(row, cur_idx, total_cnt);
        const std::string count_txt =
            (selected && has_count && total_cnt > 0) ? (std::to_string(cur_idx + 1) + "/" + std::to_string(total_cnt))
                                                     : "";
        const int count_w = count_txt.empty() ? 0 : tuinator::text_display_width(count_txt);
        const int tail_reserve = 2 + (count_w > 0 ? count_w + 2 : 0);
        const int val_budget = std::max(0, value_w - tail_reserve - 2);
        const std::string shown_val = clip(value, val_budget);
        const int shown_w = tuinator::text_display_width(shown_val);

        if (selected && pane_focused) {
            tuinator::Style chev;
            chev.foreground_rgb = pal.accent_primary;
            chev.background_rgb = row_bg;
            // Zero horizontal shift: ‹ sits in the gutter at value_x - 2!
            clipped.draw_text({value_x - 2, y}, "‹", chev);
            clipped.draw_text({value_x, y}, shown_val, value_style);
            clipped.draw_text({value_x + shown_w + 1, y}, "›", chev);
            if (!count_txt.empty()) {
                tuinator::Style cnt_style;
                cnt_style.foreground_rgb = pal.text_muted;
                cnt_style.background_rgb = row_bg;
                clipped.draw_text({right_anchor_x - 1 - count_w, y}, count_txt, cnt_style);
            }
            clipped.draw_text({right_anchor_x, y}, "▾", chev);
        } else {
            clipped.draw_text({value_x, y}, shown_val, value_style);
            tuinator::Style chev;
            chev.foreground_rgb = pal.text_muted;
            chev.background_rgb = row_bg;
            clipped.draw_text({right_anchor_x, y}, "▾", chev);
        }
        return;
    }

    if (row.kind == Row::Kind::PercentBar) {
        int pct = 80;
        try {
            if (!value.empty() && value.back() == '%') {
                pct = std::stoi(value.substr(0, value.size() - 1));
            }
        } catch (...) {
        }
        pct = std::clamp(pct, row.int_min, row.int_max);
        const PercentBarLayout layout = percent_bar_layout(value_x, value_w, pct);
        const int span = std::max(1, row.int_max - row.int_min);
        int filled = std::clamp((pct - row.int_min) * layout.bar_w / span, 0, layout.bar_w);
        if (filled == 0 && layout.bar_w > 0 && pct == row.int_min) {
            filled = 1;
        }

        tuinator::Style track;
        track.background_rgb = pal.bg_well;
        track.foreground_rgb = pal.bg_well;
        clipped.fill_rect({layout.bar_x, y, layout.bar_w, 1}, ' ', track);

        if (filled > 0) {
            tuinator::Style fill;
            fill.foreground_rgb = selected ? pal.accent_primary : pal.accent_primary_tint;
            fill.background_rgb = fill.foreground_rgb;
            clipped.fill_rect({layout.bar_x, y, filled, 1}, ' ', fill);
        }

        tuinator::Style pct_style = value_style;
        pct_style.foreground_rgb = selected ? pal.text_primary : pal.text_muted;
        clipped.draw_text({layout.pct_x, y}, std::to_string(pct) + "%", pct_style);
        return;
    }

    // 3.6 Keybind / Shortcut Fields (Split Keycaps, zero ✎)
    if (row.kind == Row::Kind::Text && settings_ui::is_keybind_row_key(row.enum_key)) {
        if (recording_keybind_ && recording_keybind_target_ == row.enum_key) {
            tuinator::Style rec;
            rec.foreground_rgb = pal.accent_primary;
            rec.background_rgb = row_bg;
            rec.bold = true;
            clipped.draw_text({value_x, y}, clip("● Press shortcut…", value_w), rec);
            return;
        }
        settings_ui::draw_keycaps(clipped, value_x, y, value, pal, row_bg, selected && pane_focused, value_w);
        return;
    }

    // 3.5 Editable Values & Numeric Steppers (zero box when idle, recessed bg.well when editing)
    if (row.kind == Row::Kind::IntValue || row.kind == Row::Kind::FloatValue) {
        const bool is_editing = editing_text_ && text_edit_target_ == row.enum_key;
        if (is_editing) {
            const int well_w = std::max(8, std::min(value_w, 22));
            tuinator::Style well;
            well.background_rgb = pal.bg_well;
            well.foreground_rgb = pal.text_primary;
            clipped.fill_rect({value_x, y, well_w, 1}, ' ', well);
            tuinator::Style bar;
            bar.foreground_rgb = pal.accent_primary;
            bar.background_rgb = pal.bg_well;
            clipped.draw_text({value_x, y}, "▎", bar);
            clipped.draw_text({value_x + 2, y}, clip(value, well_w - 3), well);
            return;
        }
        if (selected && pane_focused) {
            const bool at_min = numeric_at_min(row);
            const bool at_max = numeric_at_max(row);
            tuinator::Style minus_s;
            minus_s.foreground_rgb = at_min ? pal.text_muted : pal.accent_primary;
            minus_s.background_rgb = row_bg;
            tuinator::Style plus_s;
            plus_s.foreground_rgb = at_max ? pal.text_muted : pal.accent_primary;
            plus_s.background_rgb = row_bg;
            const std::string shown = clip(value, std::max(0, value_w - 4));
            const int shown_w = tuinator::text_display_width(shown);
            // Zero shift: − sits in gutter at value_x - 2!
            clipped.draw_text({value_x - 2, y}, "−", minus_s);
            clipped.draw_text({value_x, y}, shown, value_style);
            clipped.draw_text({value_x + shown_w + 2, y}, "+", plus_s);
            return;
        }
        clipped.draw_text({value_x, y}, clip(value, value_w), value_style);
        return;
    }

    if (row.kind == Row::Kind::Text) {
        const bool is_editing = editing_text_ && text_edit_target_ == row.enum_key;
        if (is_editing) {
            const int well_w = std::max(10, value_w);
            tuinator::Style well;
            well.background_rgb = pal.bg_well;
            well.foreground_rgb = pal.text_primary;
            clipped.fill_rect({value_x, y, well_w, 1}, ' ', well);
            tuinator::Style bar;
            bar.foreground_rgb = pal.accent_primary;
            bar.background_rgb = pal.bg_well;
            clipped.draw_text({value_x, y}, "▎", bar);
            clipped.draw_text({value_x + 2, y}, clip(value, well_w - 3), well);
            return;
        }
        clipped.draw_text({value_x, y}, clip(value, value_w), value_style);
        return;
    }

    clipped.draw_text({value_x, y}, clip(value, value_w), value_style);
}

std::vector<SettingsModal::NavItem> SettingsModal::build_nav_items() const {
    std::vector<NavItem> items;
    std::vector<std::pair<int, std::string>> active_sections;
    for (int i = 0; i < static_cast<int>(rows_.size()); ++i) {
        if (rows_[static_cast<std::size_t>(i)].kind == Row::Kind::Section) {
            active_sections.emplace_back(i, rows_[static_cast<std::size_t>(i)].label);
        }
    }

    for (int i = 0; i < category_count(); ++i) {
        const Category cat = static_cast<Category>(i);
        if (!category_visible_on_surface(cat)) {
            continue;
        }
        NavItem cat_item;
        cat_item.is_category = true;
        cat_item.category = cat;
        cat_item.label = category_title(cat, true);
        items.push_back(std::move(cat_item));

        if (cat == category_ && nav_expanded_category_ == static_cast<int>(cat) &&
            active_sections.size() >= 2) {
            for (std::size_t s = 0; s < active_sections.size(); ++s) {
                NavItem sec_item;
                sec_item.is_category = false;
                sec_item.category = cat;
                sec_item.section_row_index = active_sections[s].first;
                sec_item.label = active_sections[s].second;
                sec_item.is_last_child = (s + 1 == active_sections.size());
                items.push_back(std::move(sec_item));
            }
        }
    }
    return items;
}

void SettingsModal::move_nav_selection(int delta) {
    const std::vector<NavItem> items = build_nav_items();
    if (items.empty()) {
        return;
    }
    int cur = 0;
    for (int i = 0; i < static_cast<int>(items.size()); ++i) {
        const NavItem& it = items[static_cast<std::size_t>(i)];
        if (nav_selected_section_row_ >= 0) {
            if (!it.is_category && it.category == category_ && it.section_row_index == nav_selected_section_row_) {
                cur = i;
                break;
            }
        } else if (it.is_category && it.category == category_) {
            cur = i;
            break;
        }
    }
    const int next = std::clamp(cur + delta, 0, static_cast<int>(items.size()) - 1);
    const NavItem& target = items[static_cast<std::size_t>(next)];
    if (target.is_category) {
        if (target.category != category_) {
            set_category(target.category);
        } else {
            nav_selected_section_row_ = -1;
            mark_dirty();
        }
    } else {
        nav_selected_section_row_ = target.section_row_index;
        content_scroll_ = target.section_row_index;
        int first = target.section_row_index + 1;
        while (first < static_cast<int>(rows_.size()) && !row_is_interactive(first)) {
            ++first;
        }
        if (first < static_cast<int>(rows_.size())) {
            selected_row_ = first;
        }
        sync_content_scroll();
        mark_dirty();
    }
}

bool SettingsModal::hit_nav_item(tuinator::Point local, NavItem& out) const {
    const PanelRect panel = panel_rect();
    if (local.x < panel.x + 1 || local.x >= panel.x + nav_width()) {
        return false;
    }
    const int idx = local.y - panel.y - 2;
    const std::vector<NavItem> items = build_nav_items();
    if (idx < 0 || idx >= static_cast<int>(items.size())) {
        return false;
    }
    out = items[static_cast<std::size_t>(idx)];
    return true;
}

bool SettingsModal::hit_scope_toggle(tuinator::Point local) const {
    Surface target = Surface::Personal;
    return hit_surface_tab(local, target);
}

bool SettingsModal::hit_surface_tab(tuinator::Point /*local*/, Surface& /*out*/) const {
    return false;
}

void SettingsModal::paint(tuinator::PaintContext& ctx) const {
    if (!open_) {
        return;
    }
    tuinator::Canvas& canvas = ctx.canvas;
    const PanelRect panel = panel_rect();
    const tuinator::Rect box{panel.x, panel.y, panel.w, panel.h};
    const settings_ui::Palette pal = settings_ui::palette(any_child_overlay_open());
    tuinator::Style panel_bg;
    panel_bg.background_rgb = pal.bg_panel;
    panel_bg.foreground_rgb = pal.text_primary;

    canvas.with_clip(box, [&](tuinator::Canvas& clipped) {
        const tuinator::Rect inner{0, 0, panel.w, panel.h};
        clipped.fill_rect(inner, ' ', panel_bg);
        paint_frame(clipped, panel);

        tuinator::Style title_style;
        title_style.foreground_rgb = pal.text_primary;
        title_style.background_rgb = pal.bg_panel;
        title_style.bold = !any_child_overlay_open();
        const std::string title_label = surface_title() + (is_dirty() ? " *" : "");
        clipped.draw_text({2, 0}, " " + title_label + " ", title_style);

        const int nav_w = nav_width();
        const int content_x = nav_w + 2;
        const int right_edge = content_right_x(panel);
        const int value_x = content_x + key_col_width();
        const int value_w = std::max(0, right_edge - value_x - 1);
        const int sep_y = footer_sep_y(panel);
        const int help_row = footer_help_y(panel);
        const int footer_row = footer_y(panel);

        if (is_look_studio_narrow()) {
            const std::string p_label = look_preview_enabled_ ? "Preview: On" : "Preview: Off";
            const int pw = settings_ui::pill_width(p_label);
            const int px = std::max(nav_w + 2, panel.w - pw - 2);
            settings_ui::draw_pill(clipped, px, 0, p_label,
                                   look_preview_enabled_ ? pal.accent_primary : pal.bg_chip,
                                   look_preview_enabled_ ? pal.accent_on_fill : pal.text_primary,
                                   pal.bg_panel, look_preview_enabled_);
        }

        tuinator::Style nav_heading;
        nav_heading.foreground_rgb = (focus_nav_ && !any_child_overlay_open()) ? pal.text_primary : pal.text_muted;
        nav_heading.background_rgb = pal.bg_panel;
        nav_heading.bold = focus_nav_ && !any_child_overlay_open();
        const std::string nav_categories = ui_tr("settings", "nav.categories");
        clipped.draw_text({2, 1},
                          clip(nav_categories.empty() ? "Categories" : nav_categories, nav_w - 3), nav_heading);

        const int content_heading_y = is_look_studio_three_col() ? (1 + look_preview_height(panel) + 1) : 1;
        const bool show_narrow_preview = is_look_studio_narrow() && bounds_.height < 24 && look_preview_enabled_;
        if (!show_narrow_preview) {
            tuinator::Style content_heading;
            content_heading.foreground_rgb =
                (!focus_nav_ && !focus_preview_ && !any_child_overlay_open()) ? pal.text_primary : pal.text_muted;
            content_heading.background_rgb = pal.bg_panel;
            content_heading.bold = !focus_nav_ && !focus_preview_ && !any_child_overlay_open();
            clipped.draw_text({content_x, content_heading_y},
                              clip(category_subtitle(), std::max(4, right_edge - content_x - 1)), content_heading);

            if (category_ == Category::Appearance && !look_zone_filter_.empty()) {
                const int filter_y = content_heading_y + 1;
                settings_look::PreviewZone fz = settings_look::PreviewZone::GlobalChrome;
                for (int z = 0; z <= static_cast<int>(settings_look::PreviewZone::Prompt); ++z) {
                    const auto pz = static_cast<settings_look::PreviewZone>(z);
                    if (look_zone_filter_ == settings_look::preview_zone_id(pz)) {
                        fz = pz;
                        break;
                    }
                }
                tuinator::Style flbl;
                flbl.foreground_rgb = pal.text_muted;
                flbl.background_rgb = pal.bg_panel;
                clipped.draw_text({content_x, filter_y}, "Filtered:", flbl);
                const std::string pill_txt = std::string(settings_look::preview_zone_label(fz)) + " ✕";
                settings_ui::draw_pill(clipped, content_x + 10, filter_y, pill_txt, pal.bg_chip, pal.accent_primary_tint,
                                       pal.bg_panel, false);
            }
        }

        const std::vector<NavItem> nav_items = build_nav_items();
        const bool nav_focused = focus_nav_ && !any_child_overlay_open();
        for (int i = 0; i < static_cast<int>(nav_items.size()) && (2 + i) < sep_y; ++i) {
            const NavItem& it = nav_items[static_cast<std::size_t>(i)];
            const bool is_active = it.is_category
                                       ? (it.category == category_ && nav_selected_section_row_ < 0)
                                       : (it.category == category_ && it.section_row_index == nav_selected_section_row_);
            const tuinator::Rgb row_bg =
                is_active ? (nav_focused ? pal.bg_row_focus : pal.bg_row_focus_dim) : pal.bg_panel;

            if (is_active) {
                tuinator::Style fill;
                fill.background_rgb = row_bg;
                clipped.fill_rect({1, 2 + i, nav_w - 1, 1}, ' ', fill);
                tuinator::Style bar;
                bar.foreground_rgb = nav_focused ? pal.accent_primary : pal.text_muted;
                bar.background_rgb = row_bg;
                clipped.draw_text({1, 2 + i}, "▎", bar);
            }

            if (it.is_category) {
                tuinator::Style style;
                style.background_rgb = row_bg;
                style.foreground_rgb = is_active ? pal.text_primary
                                                 : (it.category == category_ ? pal.text_primary : pal.text_label);
                style.bold = (it.category == category_);
                clipped.draw_text({3, 2 + i}, clip(it.label, nav_w - 4), style);
            } else {
                const std::string conn = it.is_last_child ? "└─ " : "├─ ";
                tuinator::Style conn_style;
                conn_style.foreground_rgb = pal.border_default;
                conn_style.background_rgb = row_bg;
                clipped.draw_text({3, 2 + i}, conn, conn_style);
                tuinator::Style style;
                style.background_rgb = row_bg;
                style.foreground_rgb = is_active ? pal.text_primary : pal.text_muted;
                clipped.draw_text({6, 2 + i}, clip(it.label, nav_w - 7), style);
            }
        }

        const int row_start_y = content_row_start_y();
        const int visible_rows = content_visible_row_count();
        if (!show_narrow_preview) {
            for (int vis = 0; vis < visible_rows; ++vis) {
                const int row = content_scroll_ + vis;
                if (row >= static_cast<int>(rows_.size())) {
                    break;
                }
                const bool selected = !focus_nav_ && !focus_preview_ && row == selected_row_;
                paint_content_row(clipped, rows_[row], row_start_y + vis, content_x, value_x, value_w, selected);
            }

            if (static_cast<int>(rows_.size()) > visible_rows && visible_rows > 0) {
                tuinator::Style scroll_mark;
                scroll_mark.foreground_rgb = pal.text_muted;
                scroll_mark.background_rgb = pal.bg_panel;
                const int mark_x = right_edge - 1;
                if (content_scroll_ > 0) {
                    clipped.draw_text({mark_x, row_start_y}, "▲", scroll_mark);
                }
                if (content_scroll_ + visible_rows < static_cast<int>(rows_.size())) {
                    clipped.draw_text({mark_x, sep_y - 1}, "▼", scroll_mark);
                }
            }
        }

        // Look Studio Live Preview Pane (stacked above Look settings inside the right pane)
        if (is_look_studio_three_col() || show_narrow_preview) {
            const int px = is_look_studio_three_col() ? look_preview_x(panel) : (nav_w + 1);
            const int pw = is_look_studio_three_col() ? look_preview_w(panel) : std::max(0, panel.w - 1 - px);
            const int ph = is_look_studio_three_col() ? look_preview_height(panel) : std::max(1, sep_y - 1);

            settings_look::RenderOptions opts;
            opts.width = pw;
            opts.height = ph;
            opts.scroll_y = look_preview_scroll_;
            opts.panel_bg = pal.bg_panel;
            opts.accent = pal.accent_primary;
            opts.text_muted = pal.text_muted;
            opts.hover_bg = pal.bg_row_focus_dim;

            settings_look::PreviewZone active_zone = settings_look::PreviewZone::GlobalChrome;
            if (selected_row_ >= 0 && selected_row_ < static_cast<int>(rows_.size())) {
                const std::string& ek = rows_[static_cast<std::size_t>(selected_row_)].enum_key;
                active_zone = settings_look::preview_zone_for_setting(ek);
                opts.force_expand_tools = settings_look::setting_auto_expands_tools(ek);
                opts.presentation_focused = (ek == "presentation");
                opts.turn_metrics_focused = (ek == "turn_metrics_preset");
                opts.turn_actions_focused = (ek == "turn_metrics_show_actions");
            }
            opts.single_zone_only = true;
            opts.only_zone = active_zone;
            opts.has_focused_zone = true;
            opts.focused_zone = active_zone;

            const settings_look::RenderResult rr = settings_look::paint_preview(clipped, px, 1, draft_, opts);
            look_zone_rect_starts_.clear();
            look_zone_rect_ends_.clear();
            look_zone_rect_ids_.clear();

            const std::string preview_title =
                std::string(" Preview · ") + settings_look::preview_zone_label(active_zone) + " ";
            tuinator::Style ptitle_style;
            ptitle_style.foreground_rgb = pal.text_primary;
            ptitle_style.background_rgb = pal.bg_panel;
            const int ptitle_max = std::max(8, pw - 22);
            clipped.draw_text({px + 1, 0}, clip(preview_title, ptitle_max), ptitle_style);
        }

        // Two-line Footer: Line 1 = Context Help / inline error, Line 2 = Keybind Bar
        std::string hint;
        int hint_row = -1;
        if (!focus_nav_ && !focus_preview_ && selected_row_ >= 0 && selected_row_ < static_cast<int>(rows_.size()) &&
            row_is_interactive(selected_row_)) {
            hint_row = selected_row_;
        } else if (hover_row_ >= 0 && hover_row_ < static_cast<int>(rows_.size())) {
            hint_row = hover_row_;
        }
        if (category_ == Category::Appearance && !look_zone_filter_.empty() && inline_error_.empty()) {
            settings_look::PreviewZone fz = settings_look::PreviewZone::GlobalChrome;
            for (int z = 0; z <= static_cast<int>(settings_look::PreviewZone::Prompt); ++z) {
                const auto pz = static_cast<settings_look::PreviewZone>(z);
                if (look_zone_filter_ == settings_look::preview_zone_id(pz)) {
                    fz = pz;
                    break;
                }
            }
            const auto cnt = settings_look::preview_zone_setting_keys(fz).size();
            hint = "Showing " + std::to_string(cnt) + " settings for " + settings_look::preview_zone_label(fz) +
                   " · Esc clear filter";
        } else if (hint_row >= 0 && hint_row < static_cast<int>(rows_.size())) {
            hint = row_hint_text(rows_[static_cast<std::size_t>(hint_row)]);
            if (is_look_studio_three_col() && inline_error_.empty() && !hint.empty()) {
                hint += " · Click preview to jump";
            }
        }
        if (!hint.empty()) {
            tuinator::Style hint_style;
            hint_style.foreground_rgb = !inline_error_.empty() ? pal.semantic_danger_fill : pal.text_label;
            hint_style.background_rgb = pal.bg_panel;
            clipped.draw_text({2, help_row}, clip(hint, panel.w - 4), hint_style);
        }

        std::string footer = "Esc close · Tab pane · Enter activate · ←/→ cycle";
        if (category_ == Category::Appearance) {
            footer = look_preview_enabled_
                         ? "Esc close · Ctrl+P hide preview · Tab pane · ←/→ cycle"
                         : "Esc close · Ctrl+P preview · Tab pane · ←/→ cycle";
        }
        if (confirm_discard_) {
            footer = "Discard unsaved changes? [y] Yes  [n] No";
        }
        tuinator::Style keybind_style;
        keybind_style.foreground_rgb = confirm_discard_ ? pal.semantic_danger_idle : pal.text_muted;
        keybind_style.background_rgb = pal.bg_panel;
        clipped.draw_text({2, footer_row}, clip(footer, panel.w - 36), keybind_style);
        if (is_dirty()) {
            tuinator::Style apply_style;
            apply_style.foreground_rgb = pal.accent_primary;
            apply_style.background_rgb = pal.bg_panel;
            apply_style.bold = true;
            const std::string apply_text = "Unsaved changes · Ctrl+S apply";
            const int apply_w = tuinator::text_display_width(apply_text);
            clipped.draw_text({std::max(2, panel.w - apply_w - 2), footer_row}, apply_text, apply_style);
        }
        paint_fuzzy_overlay(clipped, panel);
        paint_model_detail_overlay(clipped, panel);
    });
    paint_qr_overlay(canvas);
    paint_create_user_overlay(canvas);
    paint_manage_user_overlay(canvas);
    paint_instructions_overlay(canvas);
    {
        const PanelRect pr = panel_rect();
        text_preview_overlay_.paint(canvas, {pr.x, pr.y, pr.w, pr.h});
    }
}

bool SettingsModal::hit_nav(tuinator::Point local, Category& cat) const {
    NavItem item;
    if (!hit_nav_item(local, item)) {
        return false;
    }
    cat = item.category;
    return true;
}

bool SettingsModal::content_row_click_on_value(tuinator::Point local) const {
    const PanelRect panel = panel_rect();
    if (local.x < panel.x || local.x >= panel.x + panel.w) {
        return false;
    }
    const int x_in_panel = local.x - panel.x;
    const int value_col = nav_width() + 2 + key_col_width();
    return x_in_panel >= value_col;
}

bool SettingsModal::hit_content_row(tuinator::Point local, int& row) const {
    row = -1;
    if (is_look_studio_narrow() && look_narrow_preview_open_) {
        return false;
    }
    const PanelRect panel = panel_rect();
    const int content_x = panel.x + nav_width() + 2;
    if (local.x < content_x || local.x >= panel.x + content_right_x(panel)) {
        return false;
    }
    const int row_start_y = panel.y + content_row_start_y();
    const int rel = local.y - row_start_y;
    if (rel < 0 || rel >= content_visible_row_count()) {
        return false;
    }
    row = content_scroll_ + rel;
    return row >= 0 && row < static_cast<int>(rows_.size());
}

bool SettingsModal::hit_content_row_for_hint(tuinator::Point local, int& row) const {
    if (!hit_content_row(local, row)) {
        return false;
    }
    if (!row_is_interactive(row)) {
        row = -1;
        return false;
    }
    if (row >= 0 && row < static_cast<int>(rows_.size()) && row_hint_text(rows_[row]).empty()) {
        row = -1;
        return false;
    }
    return true;
}

bool SettingsModal::hit_footer(tuinator::Point local, bool& apply) const {
    const PanelRect panel = panel_rect();
    apply = false;
    if (local.y != panel.y + footer_y(panel)) {
        return false;
    }
    if (is_dirty() && local.x >= panel.x + panel.w - 34) {
        apply = true;
        return true;
    }
    return false;
}

tuinator::Widget* SettingsModal::hit_test(tuinator::Point point) {
    if (!open_ || !bounds_.contains(point)) {
        return nullptr;
    }
    return this;
}

tuinator::Widget* SettingsModal::hit_test_focusable(tuinator::Point point) {
    if (!open_ || !bounds_.contains(point)) {
        return nullptr;
    }
    return this;
}

bool SettingsModal::handle_event(const tuinator::Event& event) {
    if (!open_) {
        return false;
    }
    if (qr_overlay_open_) {
        return handle_qr_overlay_event(event);
    }
    if (create_user_open_) {
        return handle_create_user_overlay_event(event);
    }
    if (manage_user_open_) {
        return handle_manage_user_overlay_event(event);
    }
    if (text_preview_overlay_.is_open()) {
        const bool handled = text_preview_overlay_.handle_event(event, text_preview_overlay_.last_visible_rows());
        mark_dirty();
        return handled;
    }
    if (instructions_overlay_open_) {
        return handle_instructions_overlay_event(event);
    }
    if (model_detail_open_) {
        return handle_model_detail_event(event);
    }
    if (fuzzy_open_) {
        return handle_fuzzy_event(event);
    }

    const auto apply_settings = [this]() { apply_draft_to_backend(); };

    if (recording_keybind_) {
        if (const auto* key = std::get_if<tuinator::KeyPress>(&event)) {
            apply_keybind_record_key(*key);
            return true;
        }
        return true;
    }

    if (editing_text_) {
        if (const auto* key = std::get_if<tuinator::KeyPress>(&event)) {
            if (key->key == tuinator::Key::Escape) {
                cancel_text_edit();
                inline_error_.clear();
                return true;
            }
            if (key->key == tuinator::Key::Tab || key->key == tuinator::Key::BackTab) {
                const bool back = (key->key == tuinator::Key::BackTab) || key->shift;
                commit_text_edit();
                focus_nav_ = back ? true : !focus_nav_;
                note_dirty();
                return true;
            }
            if (key->ctrl && (key->character == 'j' || key->character == 'n')) {
                commit_text_edit();
                move_selected_row(1);
                note_dirty();
                return true;
            }
            if (key->ctrl && (key->character == 'k' || key->character == 'p')) {
                commit_text_edit();
                move_selected_row(-1);
                note_dirty();
                return true;
            }
            if (key->key == tuinator::Key::Enter) {
                commit_text_edit();
                return true;
            }
            if (key->key == tuinator::Key::Backspace && !text_edit_buffer_.empty()) {
                text_edit_buffer_.pop_back();
                note_dirty();
                return true;
            }
            if (key->character >= 32 && key->character < 127) {
                const bool numeric_field = text_edit_target_ == "max_tokens" || text_edit_target_ == "max_steps" ||
                                           text_edit_target_ == "thought_max_chars" ||
                                           text_edit_target_ == "context_window" ||
                                           text_edit_target_ == "stt_sample_rate" ||
                                           text_edit_target_ == "call_silence_ms" ||
                                           text_edit_target_ == "call_echo_cooldown_ms";
                const bool float_field = text_edit_target_ == "temperature" ||
                                         text_edit_target_ == "stt_silence_level" ||
                                         text_edit_target_ == "tts_speed";
                if (numeric_field) {
                    if (key->character < '0' || key->character > '9') {
                        return true;
                    }
                } else if (float_field) {
                    if ((key->character < '0' || key->character > '9') && key->character != '.') {
                        return true;
                    }
                    if (key->character == '.' && text_edit_buffer_.find('.') != std::string::npos) {
                        return true;
                    }
                }
                text_edit_buffer_.push_back(key->character);
                note_dirty();
                return true;
            }
            return true;
        }
        if (const auto* mouse = std::get_if<tuinator::MouseEvent>(&event)) {
            if (mouse->action == tuinator::MouseAction::Click || mouse->action == tuinator::MouseAction::Release) {
                commit_text_edit();
            } else {
                return true;
            }
        } else {
            return true;
        }
    }

    if (const auto* key = std::get_if<tuinator::KeyPress>(&event)) {
        if (confirm_discard_) {
            if (key->character == 'y' || key->character == 'Y') {
                confirm_discard_ = false;
                close(false);
                return true;
            }
            if (key->character == 'n' || key->character == 'N' || key->key == tuinator::Key::Escape ||
                key->key == tuinator::Key::Enter) {
                confirm_discard_ = false;
                mark_dirty();
                return true;
            }
            return true;
        }
        if (confirm_remove_source_ >= 0 && !editing_text_) {
            if (key->character == 'y' || key->character == 'Y' || key->key == tuinator::Key::Enter ||
                key->character == ' ') {
                const int removed = confirm_remove_source_;
                confirm_remove_source_ = -1;
                if (removed >= 0 && removed < static_cast<int>(sources_.sources.size())) {
                    const std::string remove_id = sources_.sources[static_cast<std::size_t>(removed)].id;
                    if (handle_ != 0) {
                        char* err = nullptr;
                        const char* scope = (surface_ == Surface::Personal) ? "global" : "project";
                        taiji_source_remove_scope(handle_, const_cast<char*>(scope),
                                                  const_cast<char*>(remove_id.c_str()), &err);
                        if (err != nullptr) {
                            inline_error_ = err;
                            std::free(err);
                        }
                        reload_sources_from_backend();
                    } else {
                        sources_.sources.erase(sources_.sources.begin() + removed);
                    }
                    if (expanded_source_ == removed) {
                        expanded_source_ = -1;
                    } else if (expanded_source_ > removed) {
                        --expanded_source_;
                    }
                    if (on_sources_changed_) {
                        on_sources_changed_();
                    }
                    rebuild_rows();
                    selected_row_ = first_interactive_row();
                    mark_dirty();
                }
                return true;
            }
            if (key->character == 'n' || key->character == 'N' || key->key == tuinator::Key::Escape) {
                confirm_remove_source_ = -1;
                mark_dirty();
                return true;
            }
            return true;
        }
        if (confirm_remove_repo_ >= 0 && !editing_text_) {
            if (key->character == 'y' || key->character == 'Y' || key->key == tuinator::Key::Enter ||
                key->character == ' ') {
                const int removed = confirm_remove_repo_;
                confirm_remove_repo_ = -1;
                if (removed >= 0 && removed < static_cast<int>(draft_.repos.size())) {
                    draft_.repos.erase(draft_.repos.begin() + removed);
                    if (expanded_repo_ == removed) {
                        expanded_repo_ = -1;
                    } else if (expanded_repo_ > removed) {
                        --expanded_repo_;
                    }
                    rebuild_rows();
                    selected_row_ = first_interactive_row();
                    note_dirty();
                }
                return true;
            }
            if (key->character == 'n' || key->character == 'N' || key->key == tuinator::Key::Escape) {
                confirm_remove_repo_ = -1;
                mark_dirty();
                return true;
            }
            return true;
        }
        if (key->key == tuinator::Key::Escape) {
            if (category_ == Category::Appearance && !look_zone_filter_.empty()) {
                clear_look_zone_filter();
                return true;
            }
            if (focus_preview_) {
                focus_preview_ = false;
                focus_nav_ = false;
                note_dirty();
                return true;
            }
            if (!focus_nav_) {
                focus_nav_ = true;
                inline_error_.clear();
                note_dirty();
                return true;
            }
            if (is_dirty()) {
                confirm_discard_ = true;
                mark_dirty();
                return true;
            }
            close(false);
            return true;
        }
        if (key->ctrl && (key->character == 'p' || key->character == 'P') && category_ == Category::Appearance) {
            look_preview_enabled_ = !look_preview_enabled_;
            focus_preview_ = false;
            mark_dirty();
            return true;
        }
        if (key->key == tuinator::Key::Tab || key->key == tuinator::Key::BackTab) {
            focus_nav_ = !focus_nav_;
            focus_preview_ = false;
            inline_error_.clear();
            note_dirty();
            return true;
        }
        if (key->ctrl && (key->character == 's' || key->character == 'S')) {
            apply_settings();
            close(true);
            return true;
        }
        if (focus_preview_) {
            const auto& nav_zones = settings_look::navigable_preview_zones();
            const int n = static_cast<int>(nav_zones.size());
            if (n > 0) {
                if (key->key == tuinator::Key::Down || key->character == 'j') {
                    look_preview_zone_idx_ = (look_preview_zone_idx_ + 1) % n;
                    mark_dirty();
                    return true;
                }
                if (key->key == tuinator::Key::Up || key->character == 'k') {
                    look_preview_zone_idx_ = (look_preview_zone_idx_ - 1 + n) % n;
                    mark_dirty();
                    return true;
                }
                if (key->key == tuinator::Key::Left || key->character == 'h') {
                    focus_preview_ = false;
                    focus_nav_ = false;
                    mark_dirty();
                    return true;
                }
                if (key->key == tuinator::Key::Enter || key->character == ' ') {
                    const int idx = std::clamp(look_preview_zone_idx_, 0, n - 1);
                    const settings_look::PreviewZone z = nav_zones[static_cast<std::size_t>(idx)];
                    const int cnt = static_cast<int>(settings_look::preview_zone_setting_keys(z).size());
                    jump_or_filter_look_zone(settings_look::preview_zone_id(z), cnt);
                    return true;
                }
            }
            return true;
        }
        if (focus_nav_) {
            if (key->key == tuinator::Key::Down || key->character == 'j') {
                move_nav_selection(1);
                return true;
            }
            if (key->key == tuinator::Key::Up || key->character == 'k') {
                move_nav_selection(-1);
                return true;
            }
            if (key->key == tuinator::Key::Right || key->character == 'l') {
                int section_count = 0;
                for (const auto& r : rows_) {
                    if (r.kind == Row::Kind::Section) {
                        ++section_count;
                    }
                }
                if (section_count >= 2 && nav_expanded_category_ != static_cast<int>(category_)) {
                    nav_expanded_category_ = static_cast<int>(category_);
                    mark_dirty();
                }
                return true;
            }
            if (key->key == tuinator::Key::Left || key->character == 'h') {
                if (nav_expanded_category_ == static_cast<int>(category_)) {
                    nav_expanded_category_ = -1;
                    nav_selected_section_row_ = -1;
                    mark_dirty();
                }
                return true;
            }
            if (key->key == tuinator::Key::Enter) {
                focus_nav_ = false;
                if (nav_selected_section_row_ < 0) {
                    selected_row_ = first_interactive_row();
                }
                sync_content_scroll();
                note_dirty();
                return true;
            }
        } else {
            if (key->key == tuinator::Key::Down || key->character == 'j') {
                inline_error_.clear();
                move_selected_row(1);
                note_dirty();
                return true;
            }
            if (key->key == tuinator::Key::Up || key->character == 'k') {
                inline_error_.clear();
                move_selected_row(-1);
                note_dirty();
                return true;
            }
            if (key->key == tuinator::Key::Left || key->character == 'h') {
                inline_error_.clear();
                if (row_is_interactive(selected_row_)) {
                    const Row& r = rows_[selected_row_];
                    if (r.kind == Row::Kind::Action && r.enum_key == "web_pending_user") {
                        cycle_web_user_action(selected_row_, -1);
                        return true;
                    }
                    if (r.kind == Row::Kind::Action && r.enum_key == "artifact_actions") {
                        const int count = static_cast<int>(artifact_action_labels(r.artifact_index).size());
                        if (count > 0) {
                            confirm_remove_artifact_ = -1;
                            artifact_action_index_ = (artifact_action_index_ - 1 + count) % count;
                            rebuild_rows();
                            mark_dirty();
                        }
                        return true;
                    }
                    if (r.kind == Row::Kind::Action && r.enum_key == "source_actions") {
                        const int count = static_cast<int>(source_action_labels(r.source_index).size());
                        if (count > 0) {
                            confirm_remove_source_ = -1;
                            source_action_index_ = (source_action_index_ - 1 + count) % count;
                            rebuild_rows();
                            mark_dirty();
                        }
                        return true;
                    }
                    if (r.kind == Row::Kind::Action && r.enum_key == "project_instructions_edit") {
                        project_instructions_action_ = (project_instructions_action_ == 0) ? 1 : 0;
                        mark_dirty();
                        return true;
                    }
                    if (r.kind == Row::Kind::Action && r.enum_key == "web_pending_tree") {
                        web_pending_expanded_ = false;
                        rebuild_rows();
                        mark_dirty();
                        return true;
                    }
                    if (r.kind == Row::Kind::Action && r.enum_key == "web_accounts_tree") {
                        web_accounts_expanded_ = false;
                        rebuild_rows();
                        mark_dirty();
                        return true;
                    }
                    if (r.kind == Row::Kind::EnumCycle || r.kind == Row::Kind::ProviderCycle ||
                        r.kind == Row::Kind::PresetCombo || r.kind == Row::Kind::IntValue ||
                        r.kind == Row::Kind::FloatValue || r.kind == Row::Kind::PercentBar ||
                        r.kind == Row::Kind::BoolToggle || r.kind == Row::Kind::BuiltinToolToggle ||
                        r.kind == Row::Kind::SkillAllowToggle) {
                        const int mult = (key->shift && (r.kind == Row::Kind::IntValue || r.kind == Row::Kind::FloatValue)) ? 5 : 1;
                        cycle_row_value(selected_row_, -mult);
                        note_dirty();
                        return true;
                    }
                }
                focus_nav_ = true;
                note_dirty();
                return true;
            }
            if (key->key == tuinator::Key::Right || key->character == 'l') {
                inline_error_.clear();
                if (row_is_interactive(selected_row_)) {
                    const Row& r = rows_[selected_row_];
                    if (r.kind == Row::Kind::Action && r.enum_key == "web_pending_user") {
                        cycle_web_user_action(selected_row_, 1);
                        return true;
                    }
                    if (r.kind == Row::Kind::Action && r.enum_key == "artifact_actions") {
                        const int count = static_cast<int>(artifact_action_labels(r.artifact_index).size());
                        if (count > 0) {
                            confirm_remove_artifact_ = -1;
                            artifact_action_index_ = (artifact_action_index_ + 1) % count;
                            rebuild_rows();
                            mark_dirty();
                        }
                        return true;
                    }
                    if (r.kind == Row::Kind::Action && r.enum_key == "source_actions") {
                        const int count = static_cast<int>(source_action_labels(r.source_index).size());
                        if (count > 0) {
                            confirm_remove_source_ = -1;
                            source_action_index_ = (source_action_index_ + 1) % count;
                            rebuild_rows();
                            mark_dirty();
                        }
                        return true;
                    }
                    if (r.kind == Row::Kind::Action && r.enum_key == "project_instructions_edit") {
                        project_instructions_action_ = (project_instructions_action_ == 0) ? 1 : 0;
                        mark_dirty();
                        return true;
                    }
                    if (r.kind == Row::Kind::Action && r.enum_key == "web_pending_tree") {
                        web_pending_expanded_ = true;
                        rebuild_rows();
                        mark_dirty();
                        return true;
                    }
                    if (r.kind == Row::Kind::Action && r.enum_key == "web_accounts_tree") {
                        web_accounts_expanded_ = true;
                        rebuild_rows();
                        mark_dirty();
                        return true;
                    }
                    const int mult = (key->shift && (r.kind == Row::Kind::IntValue || r.kind == Row::Kind::FloatValue)) ? 5 : 1;
                    cycle_row_value(selected_row_, mult);
                    note_dirty();
                }
                return true;
            }
            // Sources category keyboard shortcuts: 'a' adds source, 'p' previews source, 'e' edits pack node, 'd'/Delete removes selected source.
            if (category_ == Category::Sources && !key->ctrl && !key->alt) {
                if ((key->character == 'p' || key->character == 'P') && row_is_interactive(selected_row_)) {
                    const Row& sr = rows_[static_cast<std::size_t>(selected_row_)];
                    if (sr.enum_key == "global_source_override" && sr.source_index >= 0 &&
                        sr.source_index < static_cast<int>(sources_.global_sources.size())) {
                        const auto& gs = sources_.global_sources[static_cast<std::size_t>(sr.source_index)];
                        init_text_preview_overlay_callback();
                        if (handle_ != 0) {
                            char* err = nullptr;
                            if (char* raw = taiji_read_text_preview(handle_, const_cast<char*>("source"),
                                                                    const_cast<char*>(gs.id.c_str()), &err)) {
                                const std::string json(raw);
                                std::free(raw);
                                const auto p = taiji::sources_ui::parse_text_preview_json(json);
                                text_preview_overlay_.open({p.title.empty() ? gs.title : p.title, p.abs_path, p.meta,
                                                            p.content, true, p.truncated, "source", gs.id});
                            }
                            if (err != nullptr) {
                                inline_error_ = err;
                                std::free(err);
                            }
                        }
                        mark_dirty();
                        return true;
                    }
                    if (sr.source_index >= 0 && sr.source_index < static_cast<int>(sources_.sources.size())) {
                        open_text_preview_for_source(sr.source_index);
                        return true;
                    }
                    if (sr.enum_key == "pack_node_row") {
                        open_text_preview_for_pack_node(sr.pack_is_project, sr.global_pack_index, sr.pack_node_index);
                        return true;
                    }
                }
                if ((key->character == 'e' || key->character == 'E') && row_is_interactive(selected_row_)) {
                    const Row& sr = rows_[static_cast<std::size_t>(selected_row_)];
                    if (sr.enum_key == "pack_node_row") {
                        edit_pack_node_in_editor(sr.pack_is_project, sr.global_pack_index, sr.pack_node_index);
                        return true;
                    }
                }
                if (key->character == 'a' || key->character == 'A') {
                    for (int i = 0; i < static_cast<int>(rows_.size()); ++i) {
                        if (rows_[static_cast<std::size_t>(i)].enum_key == "source_add") {
                            activate_row(i, 1);
                            return true;
                        }
                    }
                }
                if ((key->character == 'd' || key->character == 'D' || key->key == tuinator::Key::Delete) &&
                    row_is_interactive(selected_row_)) {
                    const int idx = rows_[static_cast<std::size_t>(selected_row_)].source_index;
                    if (idx >= 0 && idx < static_cast<int>(sources_.sources.size())) {
                        confirm_remove_source_ = idx;
                        mark_dirty();
                        return true;
                    }
                }
            }
            // Repos category keyboard shortcuts: 'a' adds repo, 'd'/Delete removes selected repo.
            if (category_ == Category::Repositories && !key->ctrl && !key->alt) {
                if (key->character == 'a' || key->character == 'A') {
                    for (int i = 0; i < static_cast<int>(rows_.size()); ++i) {
                        if (rows_[static_cast<std::size_t>(i)].enum_key == "repo_add") {
                            activate_row(i, 1);
                            return true;
                        }
                    }
                }
                if ((key->character == 'd' || key->character == 'D' || key->key == tuinator::Key::Delete) &&
                    row_is_interactive(selected_row_)) {
                    const int idx = rows_[static_cast<std::size_t>(selected_row_)].repo_index;
                    if (idx >= 0 && idx < static_cast<int>(draft_.repos.size())) {
                        confirm_remove_repo_ = idx;
                        mark_dirty();
                        return true;
                    }
                }
            }
            // Project Settings quick reset: Backspace or 'r' snaps an overridden row back to inherit.
            if (is_project_surface() && !key->ctrl && !key->alt &&
                (key->key == tuinator::Key::Backspace || key->character == 'r' || key->character == 'R') &&
                row_is_interactive(selected_row_) && row_is_project_overridden(rows_[selected_row_])) {
                reset_project_row_override(selected_row_);
                return true;
            }
            // Keybind reset/unbind on Backspace / Delete
            if ((key->key == tuinator::Key::Backspace || key->key == tuinator::Key::Delete) &&
                row_is_interactive(selected_row_) &&
                settings_ui::is_keybind_row_key(rows_[selected_row_].enum_key)) {
                clear_keybind_row(selected_row_);
                return true;
            }
            // Direct digit / '.' / '-' typing on numeric row enters Inline Edit Mode immediately
            if (row_is_interactive(selected_row_)) {
                const Row& r = rows_[selected_row_];
                const bool is_num = r.kind == Row::Kind::IntValue || r.kind == Row::Kind::FloatValue;
                if (is_num && !key->ctrl && !key->alt &&
                    ((key->character >= '0' && key->character <= '9') ||
                     (r.kind == Row::Kind::FloatValue && key->character == '.'))) {
                    begin_value_edit(selected_row_, std::string(1, key->character), true);
                    return true;
                }
            }
            if (!focus_nav_ && row_is_interactive(selected_row_) &&
                (rows_[selected_row_].enum_key == "model" || rows_[selected_row_].enum_key == "project_model") &&
                (key->character == '?' || key->character == 'i' || key->character == 'I')) {
                open_model_detail(current_model_id());
                return true;
            }
            if (key->key == tuinator::Key::Enter) {
                if (row_is_interactive(selected_row_)) {
                    const Row& r = rows_[selected_row_];
                    if (r.enum_key == "global_pack_toggle" && r.global_pack_index >= 0) {
                        expanded_global_pack_ = (expanded_global_pack_ == r.global_pack_index) ? -1 : r.global_pack_index;
                        rebuild_rows();
                        mark_dirty();
                        return true;
                    }
                    if (r.kind == Row::Kind::MCPToggle && r.mcp_index >= 0 &&
                        r.mcp_index < static_cast<int>(draft_.mcp_available.size())) {
                        toggle_mcp_server_expanded(draft_.mcp_available[static_cast<std::size_t>(r.mcp_index)]);
                        rebuild_rows();
                        note_dirty();
                        return true;
                    }
                }
            }
            if (key->key == tuinator::Key::Enter || key->character == ' ') {
                if (row_is_interactive(selected_row_)) {
                    const Row& r = rows_[selected_row_];
                    if (r.kind == Row::Kind::Action && r.enum_key == "web_revoke_paired" &&
                        web_admin_.paired_devices_count <= 0) {
                        mark_dirty();
                        return true;
                    }
                    if (r.kind == Row::Kind::Text && settings_ui::is_keybind_row_key(r.enum_key)) {
                        begin_keybind_record(selected_row_);
                    } else if (r.kind == Row::Kind::ProviderCycle) {
                        open_provider_fuzzy(r.enum_key == "project_provider");
                    } else if (r.kind == Row::Kind::EnumCycle && r.enum_key == "ui_theme") {
                        open_theme_fuzzy();
                    } else if (r.kind == Row::Kind::EnumCycle || r.kind == Row::Kind::PresetCombo) {
                        open_enum_fuzzy(selected_row_);
                    } else if (r.kind == Row::Kind::FixedValue) {
                        note_dirty();
                    } else if (r.kind == Row::Kind::Text || r.kind == Row::Kind::IntValue ||
                               r.kind == Row::Kind::FloatValue) {
                        begin_value_edit(selected_row_);
                    } else if (r.kind == Row::Kind::BuiltinToolToggle && key->key == tuinator::Key::Enter) {
                        editing_text_ = true;
                        text_edit_target_ = "permtool:" + r.builtin_tool_name;
                        text_edit_buffer_ = tool_extra_rules(draft_, r.builtin_tool_name);
                        note_dirty();
                    } else if (r.kind == Row::Kind::BoolToggle || r.kind == Row::Kind::MCPToggle ||
                               r.kind == Row::Kind::MCPToolToggle || r.kind == Row::Kind::BuiltinToolToggle ||
                               r.kind == Row::Kind::SkillAllowToggle || r.kind == Row::Kind::PackAllowToggle ||
                               r.kind == Row::Kind::Action) {
                        activate_row(selected_row_, 1);
                    } else {
                        cycle_row_value(selected_row_, 1);
                    }
                }
                return true;
            }
        }
        return true;
    }

    if (const auto* mouse = std::get_if<tuinator::MouseEvent>(&event)) {
        const tuinator::Point local = to_local(mouse->position);
        pointer_local_ = local;
        pointer_valid_ = true;
        if (mouse->action == tuinator::MouseAction::Move && percent_bar_drag_row_ < 0) {
            if (hit_look_preview_pane(local)) {
                const PanelRect panel = panel_rect();
                const int rel_y = local.y - (panel.y + 1);
                std::vector<settings_look::PreviewZoneRect> rects;
                rects.reserve(look_zone_rect_ids_.size());
                for (std::size_t i = 0; i < look_zone_rect_ids_.size(); ++i) {
                    rects.push_back({look_zone_rect_starts_[i], look_zone_rect_ends_[i],
                                     static_cast<settings_look::PreviewZone>(look_zone_rect_ids_[i])});
                }
                const auto z = settings_look::hit_test_zone(rects, look_preview_scroll_, rel_y);
                const int zid = static_cast<int>(z);
                if (zid != look_preview_hover_zone_id_) {
                    look_preview_hover_zone_id_ = zid;
                    mark_dirty();
                }
                if (hover_row_ != -1) {
                    hover_row_ = -1;
                    note_dirty();
                }
                return true;
            }
            if (look_preview_hover_zone_id_ != -1) {
                look_preview_hover_zone_id_ = -1;
                mark_dirty();
            }
            int row = -1;
            const int next_hover = hit_content_row_for_hint(local, row) ? row : -1;
            if (next_hover != hover_row_) {
                hover_row_ = next_hover;
                note_dirty();
            }
            return true;
        }
        if (percent_bar_drag_row_ >= 0) {
            if (mouse->action == tuinator::MouseAction::Move) {
                update_percent_bar_from_local(local, percent_bar_drag_row_);
                return true;
            }
            if (mouse->action == tuinator::MouseAction::Release && mouse->button == tuinator::MouseButton::Left) {
                update_percent_bar_from_local(local, percent_bar_drag_row_);
                percent_bar_drag_row_ = -1;
                return true;
            }
        }
        if (mouse->action == tuinator::MouseAction::Move && mouse->left_pressed && percent_bar_drag_row_ < 0) {
            int row = 0;
            if (hit_content_row(local, row) && row_is_interactive(row) &&
                rows_[static_cast<std::size_t>(row)].kind == Row::Kind::PercentBar && content_row_click_on_value(local)) {
                focus_nav_ = false;
                selected_row_ = row;
                percent_bar_drag_row_ = row;
                update_percent_bar_from_local(local, row);
                return true;
            }
        }
        if (mouse->action == tuinator::MouseAction::WheelUp || mouse->action == tuinator::MouseAction::WheelDown) {
            const PanelRect panel = panel_rect();
            const tuinator::Point local = to_local(mouse->position);
            const int content_left = panel.x + nav_width();
            const int content_top = panel.y + content_row_start_y();
            const int content_bottom = panel.y + footer_sep_y(panel);
            if (local.x >= content_left && local.y >= content_top && local.y < content_bottom) {
                const int delta = mouse->action == tuinator::MouseAction::WheelUp ? -1 : 1;
                const int max_scroll =
                    std::max(0, static_cast<int>(rows_.size()) - content_visible_row_count());
                content_scroll_ = std::clamp(content_scroll_ + delta, 0, max_scroll);
                note_dirty();
                return true;
            }
        }
        if ((mouse->action == tuinator::MouseAction::Press || mouse->action == tuinator::MouseAction::Click) &&
            mouse->button == tuinator::MouseButton::Left) {
            int row = 0;
            if (hit_content_row(local, row) && row_is_interactive(row) && content_row_click_on_value(local) &&
                rows_[static_cast<std::size_t>(row)].kind == Row::Kind::PercentBar) {
                focus_nav_ = false;
                selected_row_ = row;
                percent_bar_drag_row_ = row;
                update_percent_bar_from_local(local, row);
                return true;
            }
        }
        if (mouse->action == tuinator::MouseAction::Click || mouse->action == tuinator::MouseAction::Release) {
            bool apply = false;
            if (hit_footer(local, apply) && apply) {
                apply_settings();
                close(true);
                return true;
            }
            Surface clicked_surface = surface_;
            if (hit_surface_tab(local, clicked_surface) && mouse->action == tuinator::MouseAction::Release &&
                mouse->button == tuinator::MouseButton::Left) {
                set_surface(clicked_surface);
                return true;
            }
            if (hit_look_preview_toggle(local) && mouse->action == tuinator::MouseAction::Release &&
                mouse->button == tuinator::MouseButton::Left) {
                look_preview_enabled_ = !look_preview_enabled_;
                focus_preview_ = false;
                mark_dirty();
                return true;
            }
            if (hit_look_preview_pane(local) && mouse->action == tuinator::MouseAction::Release &&
                mouse->button == tuinator::MouseButton::Left) {
                return true;
            }
            NavItem nav_item;
            if (hit_nav_item(local, nav_item)) {
                focus_nav_ = true;
                if (nav_item.is_category) {
                    set_category(nav_item.category);
                } else {
                    nav_selected_section_row_ = nav_item.section_row_index;
                    content_scroll_ = nav_item.section_row_index;
                    int first = nav_item.section_row_index + 1;
                    while (first < static_cast<int>(rows_.size()) && !row_is_interactive(first)) {
                        ++first;
                    }
                    if (first < static_cast<int>(rows_.size())) {
                        selected_row_ = first;
                    }
                    sync_content_scroll();
                    mark_dirty();
                }
                return true;
            }
            int row = 0;
            if (hit_content_row(local, row)) {
                if (mouse->action == tuinator::MouseAction::Click) {
                    focus_nav_ = false;
                    selected_row_ = row;
                    mark_dirty();
                    return true;
                }
                if (mouse->action == tuinator::MouseAction::Release && mouse->button == tuinator::MouseButton::Left) {
                    focus_nav_ = false;
                    selected_row_ = row;
                    if (row_is_interactive(row) &&
                        (rows_[row].enum_key == "artifact_actions" || rows_[row].enum_key == "source_actions")) {
                        const Row& r = rows_[row];
                        const bool is_artifact = (r.enum_key == "artifact_actions");
                        const auto labels = is_artifact ? artifact_action_labels(r.artifact_index)
                                                        : source_action_labels(r.source_index);
                        const PanelRect panel = panel_rect();
                        const int left_x = panel.x + nav_width() + 4;
                        const int right_x = panel.x + content_right_x(panel) - 2;
                        const auto slots = settings_ui::layout_action_bar(left_x, right_x, labels);
                        for (std::size_t i = 0; i < slots.size(); ++i) {
                            if (local.x >= slots[i].x && local.x < slots[i].x + slots[i].width) {
                                if (is_artifact) {
                                    artifact_action_index_ = static_cast<int>(i);
                                    run_artifact_action(r.artifact_index, static_cast<int>(i));
                                } else {
                                    source_action_index_ = static_cast<int>(i);
                                    run_source_action(r.source_index, static_cast<int>(i));
                                }
                                break;
                            }
                        }
                        return true;
                    }
                    if (row_is_interactive(row) && content_row_click_on_value(local)) {
                        const Row& r = rows_[row];
                        if (r.kind == Row::Kind::Action && r.enum_key == "web_accounts_tree") {
                            activate_row(row, 1);
                            return true;
                        }
                        if (r.kind == Row::Kind::ProviderCycle) {
                            open_provider_fuzzy(r.enum_key == "project_provider");
                        } else if (r.kind == Row::Kind::Text && r.enum_key == "model") {
                            open_model_fuzzy();
                        } else if (r.kind == Row::Kind::Text && settings_ui::is_keybind_row_key(r.enum_key)) {
                            begin_keybind_record(row);
                        } else if (r.kind == Row::Kind::EnumCycle && r.enum_key == "ui_theme") {
                            open_theme_fuzzy();
                        } else if (r.kind == Row::Kind::EnumCycle || r.kind == Row::Kind::PresetCombo) {
                            open_enum_fuzzy(row);
                        } else if (r.kind == Row::Kind::IntValue || r.kind == Row::Kind::FloatValue) {
                            begin_value_edit(row);
                        } else if (r.kind == Row::Kind::Text) {
                            begin_value_edit(row);
                        } else if (r.kind == Row::Kind::PercentBar) {
                            update_percent_bar_from_local(local, row);
                            percent_bar_drag_row_ = -1;
                        } else if (r.kind == Row::Kind::Action && r.enum_key == "project_instructions_edit") {
                            const PanelRect panel = panel_rect();
                            const int value_x = panel.x + nav_width() + 2 + key_col_width();
                            const int view_w = settings_ui::pill_width("View/Edit");
                            const int editor_x = value_x + view_w + 2;
                            const int editor_w = settings_ui::pill_width("Open in Editor");
                            if (local.x >= value_x && local.x < value_x + view_w) {
                                project_instructions_action_ = 0;
                                open_instructions_overlay();
                            } else if (local.x >= editor_x && local.x < editor_x + editor_w) {
                                project_instructions_action_ = 1;
                                open_project_instructions_editor();
                            }
                        } else if (r.kind == Row::Kind::Action && r.enum_key == "web_pending_user" &&
                                   r.web_user_index >= 0 &&
                                   r.web_user_index < static_cast<int>(web_admin_.users.size())) {
                            const PanelRect panel = panel_rect();
                            const int value_x = panel.x + nav_width() + 2 + key_col_width();
                            const int approve_w = settings_ui::pill_width("Approve");
                            const int reject_x = value_x + approve_w + 2;
                            const int reject_w = settings_ui::pill_width("Reject");
                            auto& u = web_admin_.users[static_cast<std::size_t>(r.web_user_index)];
                            if (local.x >= value_x && local.x < value_x + approve_w) {
                                u.pending_action = "approve_user";
                                execute_web_user_action(row);
                            } else if (local.x >= reject_x && local.x < reject_x + reject_w) {
                                u.pending_action = "reject";
                                execute_web_user_action(row);
                            }
                        } else {
                            activate_row(row, arrow_cycle_direction(local, row));
                        }
                    } else if (row_is_interactive(row)) {
                        const Row& r = rows_[row];
                        if (r.kind == Row::Kind::MCPToggle && r.mcp_index >= 0 &&
                            r.mcp_index < static_cast<int>(draft_.mcp_available.size())) {
                            toggle_mcp_server_expanded(
                                draft_.mcp_available[static_cast<std::size_t>(r.mcp_index)]);
                            rebuild_rows();
                            note_dirty();
                        } else if (r.kind == Row::Kind::Action && r.enum_key == "project_instructions_edit") {
                            const PanelRect panel = panel_rect();
                            const int value_x = panel.x + nav_width() + 2 + key_col_width();
                            const int view_w = settings_ui::pill_width("View/Edit");
                            const int editor_x = value_x + view_w + 2;
                            const int editor_w = settings_ui::pill_width("Open in Editor");
                            if (local.x >= editor_x && local.x < editor_x + editor_w) {
                                project_instructions_action_ = 1;
                                open_project_instructions_editor();
                            } else {
                                project_instructions_action_ = 0;
                                open_instructions_overlay();
                            }
                        } else if (r.enum_key == "global_pack_toggle" && r.global_pack_index >= 0) {
                            expanded_global_pack_ =
                                (expanded_global_pack_ == r.global_pack_index) ? -1 : r.global_pack_index;
                            rebuild_rows();
                            mark_dirty();
                        } else if (r.kind == Row::Kind::Action &&
                                   (r.enum_key == "web_pending_tree" || r.enum_key == "web_accounts_tree" ||
                                    r.enum_key == "web_create_user" || r.enum_key == "web_account_user" ||
                                    r.enum_key == "repo_toggle" || r.enum_key == "repo_tools_toggle" ||
                                    r.enum_key == "repo_remove" || r.enum_key == "repo_add" ||
                                    r.enum_key == "source_toggle" || r.enum_key == "source_preview" ||
                                    r.enum_key == "source_reindex" || r.enum_key == "source_remove" ||
                                    r.enum_key == "source_add" || r.enum_key == "project_pack_toggle" ||
                                    r.enum_key == "pack_node_row" || r.enum_key == "artifact_toggle" ||
                                    r.enum_key == "artifact_preview" || r.enum_key == "artifact_promote" ||
                                    r.enum_key == "artifact_remove")) {
                            activate_row(row, 1);
                        } else {
                            mark_dirty();
                        }
                    } else {
                        mark_dirty();
                    }
                    return true;
                }
                return true;
            }
            close(false);
            return true;
        }
        return true;
    }
    return true;
}
