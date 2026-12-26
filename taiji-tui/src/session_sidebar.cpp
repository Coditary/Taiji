#include "session_sidebar.hpp"

#include "ui_test_ids.hpp"
#include "ui_anim.hpp"
#include "ui_layout.hpp"
#include "ui_locale.hpp"
#include "ui_navigation.hpp"
#include "ui_theme.hpp"

#include <libtaiji.h>

#include <tuinator/render/text.hpp>

#include <algorithm>
#include <cstdio>
#include <cstdlib>
#include <ctime>

namespace {

constexpr const char* kUserChatsAlias = "user:chats";

std::string json_unescape(const std::string& value) {
    std::string out;
    out.reserve(value.size());
    for (std::size_t i = 0; i < value.size(); ++i) {
        if (value[i] != '\\' || i + 1 >= value.size()) {
            out.push_back(value[i]);
            continue;
        }
        const char next = value[i + 1];
        switch (next) {
        case '"':
            out.push_back('"');
            break;
        case '\\':
            out.push_back('\\');
            break;
        case 'n':
            out.push_back('\n');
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

std::vector<std::string> json_split_objects(const std::string& array_json) {
    std::vector<std::string> out;
    if (array_json.empty() || array_json.front() != '[') {
        return out;
    }
    int depth = 0;
    std::size_t start = std::string::npos;
    for (std::size_t i = 0; i < array_json.size(); ++i) {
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
            if (depth == 1 && start == std::string::npos) {
                start = i;
            }
            ++depth;
        } else if (ch == '}') {
            --depth;
            if (depth == 1 && start != std::string::npos) {
                out.push_back(array_json.substr(start, i - start + 1));
                start = std::string::npos;
            }
        } else if (ch == '[') {
            ++depth;
        } else if (ch == ']') {
            --depth;
        }
    }
    return out;
}

constexpr const char* kProjectNewGlyph = u8"󰐕";
constexpr int kSidebarPadX = 2;
constexpr int kSessionIndentCols = 2;

tuinator::Style live_label_style() {
    tuinator::Style style = ui_app_theme().label;
    if (!style.foreground_rgb.has_value()) {
        style.foreground_rgb = ui_text();
    }
    return style;
}

tuinator::Rgb active_row_bg() {
    return ui_lerp_rgb(ui_sidebar_bg(), ui_text(), 0.08);
}

tuinator::Rgb active_session_fg() {
    return ui_lerp_rgb(ui_list_active_fg(), ui_session_active_bar(), 0.45);
}

tuinator::Rgb inactive_session_fg() {
    return ui_lerp_rgb(ui_secondary_text(), ui_quick_action_code(), 0.55);
}

tuinator::Rgb section_header_fg() {
    return ui_lerp_rgb(ui_section_heading(), ui_secondary_text(), 0.35);
}

std::string normalize_draft_title(const std::string& raw) {
    std::string out;
    out.reserve(raw.size());
    bool last_space = true;
    for (char ch : raw) {
        const unsigned char uch = static_cast<unsigned char>(ch);
        if (ch == '\n' || ch == '\r' || ch == '\t' || uch == ' ') {
            if (!last_space) {
                out.push_back(' ');
                last_space = true;
            }
            continue;
        }
        out.push_back(ch);
        last_space = false;
    }
    while (!out.empty() && out.back() == ' ') {
        out.pop_back();
    }
    return out;
}

bool is_placeholder_session_name(const std::string& name) {
    return name.empty() || name == "New Chat" || name == "Neue Session" || name == "New Session";
}

class SidebarHitRegion : public tuinator::Widget {
  public:
    explicit SidebarHitRegion(std::string id) { set_test_id(std::move(id)); }

    tuinator::Size preferred_size() const override { return {0, 0}; }
    void layout(tuinator::Rect bounds) override { bounds_ = bounds; }
    void paint(tuinator::PaintContext&) const override {}
};

} // namespace

SessionSidebar::SessionSidebar(tuinator::Theme theme, SessionSelectHandler on_select, NewSessionHandler on_new,
                               SessionContextHandler on_context, std::function<void()> on_settings,
                               AddFolderHandler on_add_folder, AddFolderHandler on_add_project)
    : theme_(theme),
      on_select_(std::move(on_select)),
      on_new_(std::move(on_new)),
      on_context_(std::move(on_context)),
      on_settings_(std::move(on_settings)),
      on_add_folder_(std::move(on_add_folder)),
      on_add_project_(std::move(on_add_project)) {
    set_test_id(taiji::ui::test_id::kSessionSidebar);
}

void SessionSidebar::set_width_hint(int cols) {
    width_hint_ = std::max(18, cols);
    mark_layout_dirty();
    mark_dirty();
}

void SessionSidebar::parse_project_groups(const std::string& json, const std::string& array_key,
                                          std::vector<ProjectGroup>& out) {
    const std::string needle = "\"" + array_key + "\":";
    const std::size_t pos = json.find(needle);
    if (pos == std::string::npos) {
        return;
    }
    std::size_t i = pos + needle.size();
    while (i < json.size() && (json[i] == ' ' || json[i] == '\t')) {
        ++i;
    }
    if (i >= json.size() || json[i] != '[') {
        return;
    }
    int depth = 0;
    const std::size_t start = i;
    std::string projects_array;
    for (; i < json.size(); ++i) {
        if (json[i] == '[') {
            ++depth;
        } else if (json[i] == ']') {
            --depth;
            if (depth == 0) {
                projects_array = json.substr(start, i - start + 1);
                break;
            }
        }
    }
    if (projects_array.empty()) {
        return;
    }

    const std::string current_session = json_extract_string(json, "current_session");
    for (const std::string& project_json : json_split_objects(projects_array)) {
        ProjectGroup group;
        group.root = json_extract_string(project_json, "root");
        group.name = json_extract_string(project_json, "name");
        if (group.name.empty()) {
            group.name = group.root;
        }

        const std::string sessions_array = [&project_json]() {
            const std::string sessions_needle = "\"sessions\":";
            const std::size_t sessions_pos = project_json.find(sessions_needle);
            if (sessions_pos == std::string::npos) {
                return std::string();
            }
            std::size_t j = sessions_pos + sessions_needle.size();
            while (j < project_json.size() && (project_json[j] == ' ' || project_json[j] == '\t')) {
                ++j;
            }
            if (j >= project_json.size() || project_json[j] != '[') {
                return std::string();
            }
            int session_depth = 0;
            const std::size_t session_start = j;
            for (; j < project_json.size(); ++j) {
                if (project_json[j] == '[') {
                    ++session_depth;
                } else if (project_json[j] == ']') {
                    --session_depth;
                    if (session_depth == 0) {
                        return project_json.substr(session_start, j - session_start + 1);
                    }
                }
            }
            return std::string();
        }();

        for (const std::string& session_json : json_split_objects(sessions_array)) {
            SessionItem item;
            item.project_root = group.root;
            item.session_id = json_extract_string(session_json, "id");
            item.name = json_extract_string(session_json, "name");
            item.created_at = json_extract_string(session_json, "created_at");
            item.updated_at = json_extract_string(session_json, "updated_at");
            item.active = !current_session.empty() && item.session_id == current_session;
            item.waiting_for_permission = session_json.find("\"waiting_for_permission\":true") != std::string::npos ||
                                          session_json.find("\"waiting_for_permission\": true") != std::string::npos;
            if (item.name.empty()) {
                const std::string fallback = ui_shell("sidebar.new_session");
                item.name = fallback.empty() ? "New Session" : fallback;
            }
            group.sessions.push_back(std::move(item));
        }
        if (!group.root.empty()) {
            out.push_back(std::move(group));
        }
    }
}

void SessionSidebar::parse_chats(const std::string& json, std::vector<SessionItem>& out) {
    const std::string needle = "\"chats\":";
    const std::size_t pos = json.find(needle);
    if (pos == std::string::npos) {
        return;
    }
    std::size_t i = pos + needle.size();
    while (i < json.size() && (json[i] == ' ' || json[i] == '\t')) {
        ++i;
    }
    if (i >= json.size() || json[i] != '[') {
        return;
    }
    int depth = 0;
    const std::size_t start = i;
    std::string chats_array;
    for (; i < json.size(); ++i) {
        if (json[i] == '[') {
            ++depth;
        } else if (json[i] == ']') {
            --depth;
            if (depth == 0) {
                chats_array = json.substr(start, i - start + 1);
                break;
            }
        }
    }
    if (chats_array.empty()) {
        return;
    }
    const std::string current_session = json_extract_string(json, "current_session");
    for (const std::string& session_json : json_split_objects(chats_array)) {
        SessionItem item;
        item.project_root = kUserChatsAlias;
        item.session_id = json_extract_string(session_json, "id");
        item.name = json_extract_string(session_json, "name");
        item.created_at = json_extract_string(session_json, "created_at");
        item.updated_at = json_extract_string(session_json, "updated_at");
        item.active = !current_session.empty() && item.session_id == current_session;
        item.waiting_for_permission = session_json.find("\"waiting_for_permission\":true") != std::string::npos ||
                                      session_json.find("\"waiting_for_permission\": true") != std::string::npos;
        if (item.name.empty()) {
            const std::string fallback = ui_shell("sidebar.new_session");
            item.name = fallback.empty() ? "New Session" : fallback;
        }
        if (!item.session_id.empty()) {
            out.push_back(std::move(item));
        }
    }
}

void SessionSidebar::parse_section_order(const std::string& json, std::vector<std::string>& out) {
    out.clear();
    const std::string needle = "\"section_order\":";
    const std::size_t pos = json.find(needle);
    if (pos != std::string::npos) {
        std::size_t i = pos + needle.size();
        while (i < json.size() && (json[i] == ' ' || json[i] == '\t')) {
            ++i;
        }
        if (i < json.size() && json[i] == '[') {
            ++i;
            while (i < json.size() && json[i] != ']') {
                while (i < json.size() && (json[i] == ' ' || json[i] == '\t' || json[i] == ',')) {
                    ++i;
                }
                if (i >= json.size() || json[i] != '"') {
                    break;
                }
                ++i;
                std::string raw;
                while (i < json.size() && json[i] != '"') {
                    raw.push_back(json[i++]);
                }
                if (i < json.size() && json[i] == '"') {
                    ++i;
                }
                if ((raw == "chats" || raw == "folders" || raw == "projects") &&
                    std::find(out.begin(), out.end(), raw) == out.end()) {
                    out.push_back(raw);
                }
            }
        }
    }
    for (const char* def : {"chats", "folders", "projects"}) {
        if (std::find(out.begin(), out.end(), def) == out.end()) {
            out.emplace_back(def);
        }
    }
}

void SessionSidebar::refresh(uint64_t taiji_handle) {
    const std::string prev_session = current_session_;
    folders_.clear();
    projects_.clear();
    chats_.clear();
    section_order_ = {"chats", "folders", "projects"};
    current_project_.clear();
    current_session_.clear();
    if (taiji_handle == 0) {
        draft_title_.clear();
        rebuild_rows();
        mark_dirty();
        return;
    }

    char* raw = taiji_projects_list(taiji_handle);
    if (raw == nullptr) {
        rebuild_rows();
        mark_dirty();
        return;
    }
    const std::string json(raw);
    std::free(raw);

    current_project_ = json_extract_string(json, "current_project");
    current_session_ = json_extract_string(json, "current_session");
    if (!prev_session.empty() && prev_session != current_session_) {
        draft_title_.clear();
    }
    parse_section_order(json, section_order_);
    parse_project_groups(json, "folders", folders_);
    parse_project_groups(json, "projects", projects_);
    parse_chats(json, chats_);

    rebuild_rows();
    mark_dirty();
}

void SessionSidebar::apply_list_json(const std::string& json) {
    const std::string prev_session = current_session_;
    folders_.clear();
    projects_.clear();
    chats_.clear();
    section_order_ = {"chats", "folders", "projects"};
    current_project_ = json_extract_string(json, "current_project");
    current_session_ = json_extract_string(json, "current_session");
    if (!prev_session.empty() && prev_session != current_session_) {
        draft_title_.clear();
    }
    parse_section_order(json, section_order_);
    parse_project_groups(json, "folders", folders_);
    parse_project_groups(json, "projects", projects_);
    parse_chats(json, chats_);
    rebuild_rows();
    mark_dirty();
}

void SessionSidebar::set_draft_title(const std::string& title) {
    std::string normalized = normalize_draft_title(title);
    if (draft_title_ == normalized) {
        return;
    }
    draft_title_ = std::move(normalized);
    rebuild_rows();
    mark_dirty();
}

void SessionSidebar::set_session_generating(const std::string& session_id, bool generating) {
    if (session_id.empty()) {
        return;
    }
    if (generating) {
        session_generating_[session_id] = true;
        session_complete_pulse_ms_.erase(session_id);
    } else {
        session_generating_.erase(session_id);
    }
    mark_dirty();
}

void SessionSidebar::set_session_waiting_permission(const std::string& session_id, bool waiting) {
    if (session_id.empty()) {
        return;
    }
    session_waiting_permission_[session_id] = waiting;
    mark_dirty();
}

void SessionSidebar::notify_session_generation_complete(const std::string& session_id) {
    if (session_id.empty()) {
        return;
    }
    session_generating_.erase(session_id);
    session_complete_pulse_ms_[session_id] = 2800;
    mark_dirty();
}

void SessionSidebar::tick_animations(int dt_ms) {
    if (dt_ms <= 0) {
        return;
    }
    anim_ms_ = (anim_ms_ + dt_ms) % 600000;
    bool dirty = !session_generating_.empty();
    for (auto it = session_complete_pulse_ms_.begin(); it != session_complete_pulse_ms_.end();) {
        it->second -= dt_ms;
        dirty = true;
        if (it->second <= 0) {
            it = session_complete_pulse_ms_.erase(it);
        } else {
            ++it;
        }
    }
    if (dirty) {
        mark_dirty();
    }
}

bool SessionSidebar::needs_animation_tick() const {
    return !session_generating_.empty() || !session_complete_pulse_ms_.empty();
}

void SessionSidebar::expand_project(const std::string& project_root) {
    if (project_root.empty()) {
        return;
    }
    collapsed_projects_.erase(project_root);
    rebuild_rows();
    mark_dirty();
}

bool SessionSidebar::is_project(const std::string& project_root) const {
    for (const ProjectGroup& group : projects_) {
        if (group.root == project_root) {
            return true;
        }
    }
    return false;
}

void SessionSidebar::set_context_target(const std::string& project_root, const std::string& session_id) {
    context_target_active_ = !project_root.empty();
    context_target_project_ = project_root;
    context_target_session_ = session_id;
    mark_dirty();
}

void SessionSidebar::clear_context_target() {
    if (!context_target_active_) {
        return;
    }
    context_target_active_ = false;
    context_target_project_.clear();
    context_target_session_.clear();
    mark_dirty();
}

std::optional<tuinator::Rect> SessionSidebar::row_screen_rect(const std::string& project_root,
                                                              const std::string& session_id) const {
    const int content_height = std::max(0, bounds_.height - 2);
    const int visible_rows = std::min(content_height, static_cast<int>(rows_.size()) - scroll_offset_);
    for (int y = 0; y < visible_rows; ++y) {
        const int row_index = scroll_offset_ + y;
        if (row_index < 0 || row_index >= static_cast<int>(rows_.size())) {
            break;
        }
        const Row& row = rows_[static_cast<std::size_t>(row_index)];
        const bool match = session_id.empty()
                               ? (row.kind == Row::Kind::ProjectHeader && row.project_root == project_root)
                               : (row.kind == Row::Kind::Session && row.project_root == project_root &&
                                  row.session_id == session_id);
        if (match) {
            return tuinator::Rect{bounds_.x, bounds_.y + y + 1, bounds_.width, 1};
        }
    }
    return std::nullopt;
}

std::string SessionSidebar::target_title(const std::string& project_root, const std::string& session_id) const {
    for (const Row& row : rows_) {
        const bool match = session_id.empty()
                               ? (row.kind == Row::Kind::ProjectHeader && row.project_root == project_root)
                               : (row.kind == Row::Kind::Session && row.project_root == project_root &&
                                  row.session_id == session_id);
        if (match && !row.label.empty()) {
            return row.label;
        }
    }
    return {};
}

bool SessionSidebar::is_section_collapsed(const std::string& section_key) const {
    return collapsed_sections_.find(section_key) != collapsed_sections_.end();
}

void SessionSidebar::toggle_section_collapsed(const std::string& section_key) {
    if (section_key.empty()) {
        return;
    }
    if (is_section_collapsed(section_key)) {
        collapsed_sections_.erase(section_key);
    } else {
        collapsed_sections_.insert(section_key);
    }
    rebuild_rows();
    mark_dirty();
}

bool SessionSidebar::is_project_collapsed(const std::string& project_root) const {
    return collapsed_projects_.find(project_root) != collapsed_projects_.end();
}

void SessionSidebar::toggle_project_collapsed(const std::string& project_root) {
    if (project_root.empty()) {
        return;
    }
    if (is_project_collapsed(project_root)) {
        collapsed_projects_.erase(project_root);
    } else {
        collapsed_projects_.insert(project_root);
    }
    rebuild_rows();
    mark_dirty();
}

void SessionSidebar::rebuild_rows() {
    rows_.clear();

    const std::string new_chat_label = ui_shell("sidebar.new_chat");
    rows_.push_back(Row{
        .kind = Row::Kind::PrimaryNewChat,
        .project_root = kUserChatsAlias,
        .label = new_chat_label.empty() ? "New Chat" : new_chat_label,
    });
    const std::string search_label = ui_shell("sidebar.search");
    rows_.push_back(Row{
        .kind = Row::Kind::PrimarySearch,
        .label = search_label.empty() ? "Search" : search_label,
    });
    rows_.push_back(Row{.kind = Row::Kind::Spacer});

    bool current_session_listed = false;
    if (!current_session_.empty()) {
        const auto check_groups = [&](const std::vector<ProjectGroup>& groups) {
            for (const ProjectGroup& project : groups) {
                for (const SessionItem& session : project.sessions) {
                    if (session.session_id == current_session_) {
                        current_session_listed = true;
                        return;
                    }
                }
            }
        };
        check_groups(folders_);
        if (!current_session_listed) {
            check_groups(projects_);
        }
        if (!current_session_listed) {
            for (const SessionItem& session : chats_) {
                if (session.session_id == current_session_) {
                    current_session_listed = true;
                    break;
                }
            }
        }
    }

    const auto append_section = [&](const std::string& title, const std::string& section_key,
                                    const std::vector<ProjectGroup>& groups, bool section_add) {
        Row section;
        section.kind = Row::Kind::SectionHeader;
        section.section_key = section_key;
        section.label = title;
        section.section_add = section_add;
        rows_.push_back(std::move(section));
        if (is_section_collapsed(section_key)) {
            return;
        }

        for (const ProjectGroup& project : groups) {
            rows_.push_back(Row{.kind = Row::Kind::ProjectHeader,
                                .project_root = project.root,
                                .label = project.name,
                                .is_project = section_key == "projects"});
            if (is_project_collapsed(project.root)) {
                continue;
            }
            const bool insert_draft_row =
                !current_session_listed && !current_session_.empty() && project.root == current_project_;
            if (insert_draft_row) {
                rows_.push_back(Row{
                    .kind = Row::Kind::Session,
                    .project_root = project.root,
                    .session_id = current_session_,
                    .label = draft_title_.empty() ? "New Chat" : draft_title_,
                    .suffix = "",
                    .active = true,
                });
            }
            for (const SessionItem& session : project.sessions) {
                std::string label = session.name;
                if (session.active && is_placeholder_session_name(label) && !draft_title_.empty()) {
                    label = draft_title_;
                }
                rows_.push_back(Row{
                    .kind = Row::Kind::Session,
                    .project_root = project.root,
                    .session_id = session.session_id,
                    .label = std::move(label),
                    .suffix = format_relative_time(session.updated_at.empty() ? session.created_at : session.updated_at),
                    .active = session.active,
                    .waiting_for_permission = session.waiting_for_permission,
                });
            }
            if (project.sessions.empty() && !insert_draft_row) {
                const std::string hint = ui_shell("sidebar.no_sessions");
                rows_.push_back(Row{.kind = Row::Kind::EmptyHint,
                                     .project_root = project.root,
                                     .label = hint.empty() ? "(no chats yet)" : hint});
            }
        }
    };

    const auto append_chats_section = [&]() {
        const std::string chats_title = ui_shell("sidebar.chats");
        Row section;
        section.kind = Row::Kind::SectionHeader;
        section.section_key = "chats";
        section.label = chats_title.empty() ? "CHATS" : chats_title;
        section.section_add = true;
        rows_.push_back(std::move(section));
        if (is_section_collapsed("chats")) {
            return;
        }

        const bool insert_draft_row =
            !current_session_listed && !current_session_.empty() && current_project_ == kUserChatsAlias;
        if (insert_draft_row) {
            rows_.push_back(Row{
                .kind = Row::Kind::Session,
                .project_root = kUserChatsAlias,
                .session_id = current_session_,
                .label = draft_title_.empty() ? "New Chat" : draft_title_,
                .suffix = "",
                .active = true,
            });
        }
        for (const SessionItem& session : chats_) {
            std::string label = session.name;
            if (session.active && is_placeholder_session_name(label) && !draft_title_.empty()) {
                label = draft_title_;
            }
            rows_.push_back(Row{
                .kind = Row::Kind::Session,
                .project_root = kUserChatsAlias,
                .session_id = session.session_id,
                .label = std::move(label),
                .suffix = format_relative_time(session.updated_at.empty() ? session.created_at : session.updated_at),
                .active = session.active,
                .waiting_for_permission = session.waiting_for_permission,
            });
        }
        if (chats_.empty() && !insert_draft_row) {
            const std::string hint = ui_shell("sidebar.no_sessions");
            rows_.push_back(Row{.kind = Row::Kind::EmptyHint,
                                 .project_root = kUserChatsAlias,
                                 .label = hint.empty() ? "(no chats yet)" : hint});
        }
    };

    for (std::size_t sec_i = 0; sec_i < section_order_.size(); ++sec_i) {
        if (sec_i > 0) {
            rows_.push_back(Row{.kind = Row::Kind::Spacer});
        }
        const std::string& key = section_order_[sec_i];
        if (key == "chats") {
            append_chats_section();
        } else if (key == "folders") {
            const std::string folders_title = ui_shell("sidebar.folders");
            append_section(folders_title.empty() ? "FOLDERS" : folders_title, "folders", folders_, true);
        } else if (key == "projects") {
            const std::string projects_title = ui_shell("sidebar.projects");
            append_section(projects_title.empty() ? "PROJECTS" : projects_title, "projects", projects_, true);
        }
    }

    if (scroll_offset_ > static_cast<int>(rows_.size())) {
        scroll_offset_ = 0;
    }
    sync_hit_regions();
}

std::string SessionSidebar::format_relative_time(const std::string& iso_time) const {
    if (iso_time.empty()) {
        return "";
    }

    std::tm tm{};
    int year = 0;
    int month = 0;
    int day = 0;
    int hour = 0;
    int minute = 0;
    int second = 0;
    if (std::sscanf(iso_time.c_str(), "%d-%d-%dT%d:%d:%d", &year, &month, &day, &hour, &minute, &second) < 6) {
        return "";
    }
    tm.tm_year = year - 1900;
    tm.tm_mon = month - 1;
    tm.tm_mday = day;
    tm.tm_hour = hour;
    tm.tm_min = minute;
    tm.tm_sec = second;
    tm.tm_isdst = -1;

    const std::time_t created = timegm(&tm);
    if (created <= 0) {
        return "";
    }
    const std::time_t now = std::time(nullptr);
    const std::time_t diff = now > created ? now - created : 0;

    char buf[16];
    if (diff < 60) {
        std::snprintf(buf, sizeof(buf), "now");
    } else if (diff < 3600) {
        std::snprintf(buf, sizeof(buf), "%dm", static_cast<int>(diff / 60));
    } else if (diff < 86400) {
        std::snprintf(buf, sizeof(buf), "%dh", static_cast<int>(diff / 3600));
    } else {
        std::snprintf(buf, sizeof(buf), "%dd", static_cast<int>(diff / 86400));
    }
    return buf;
}

std::string SessionSidebar::truncate_label(const std::string& text, int max_cols) const {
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

tuinator::Size SessionSidebar::preferred_size() const {
    return {width_hint_, std::max(8, static_cast<int>(rows_.size()) + 2)};
}

void SessionSidebar::layout(tuinator::Rect bounds) {
    bounds_ = bounds;
    const int content_height = std::max(1, bounds_.height - 2);
    if (static_cast<int>(rows_.size()) > content_height) {
        scroll_offset_ = std::min(scroll_offset_, static_cast<int>(rows_.size()) - content_height);
    } else {
        scroll_offset_ = 0;
    }
    sync_hit_regions();
}

void SessionSidebar::sync_hit_regions() {
    hit_regions_.clear();
    if (bounds_.width <= 0 || bounds_.height <= 0) {
        return;
    }

    if (on_settings_) {
        auto settings = std::make_unique<SidebarHitRegion>(taiji::ui::test_id::kSessionSidebarSettings);
        const int fy = footer_y();
        settings->layout({kSidebarPadX, fy, std::max(1, bounds_.width - kSidebarPadX * 2), 1});
        hit_regions_.push_back(std::move(settings));
    }

    const int content_height = std::max(0, bounds_.height - 2);
    const int visible_rows = std::min(content_height, static_cast<int>(rows_.size()) - scroll_offset_);
    for (int y = 0; y < visible_rows; ++y) {
        const int row_index = scroll_offset_ + y;
        if (row_index < 0 || row_index >= static_cast<int>(rows_.size())) {
            break;
        }
        const Row& row = rows_[static_cast<std::size_t>(row_index)];
        const int paint_y = y + 1;

        if (row.kind == Row::Kind::PrimaryNewChat) {
            auto btn = std::make_unique<SidebarHitRegion>(taiji::ui::test_id::kSessionSidebarPrimaryNewChat);
            btn->layout({kSidebarPadX, paint_y, std::max(1, bounds_.width - kSidebarPadX * 2), 1});
            hit_regions_.push_back(std::move(btn));
            continue;
        }
        if (row.kind == Row::Kind::PrimarySearch) {
            auto btn = std::make_unique<SidebarHitRegion>(taiji::ui::test_id::kSessionSidebarSearch);
            btn->layout({kSidebarPadX, paint_y, std::max(1, bounds_.width - kSidebarPadX * 2), 1});
            hit_regions_.push_back(std::move(btn));
            continue;
        }
        if (row.kind == Row::Kind::Spacer) {
            continue;
        }

        if (row.kind == Row::Kind::Session && !row.session_id.empty()) {
            auto region = std::make_unique<SidebarHitRegion>(taiji::ui::test_id::session_row(row.session_id));
            region->layout({0, paint_y, bounds_.width, 1});
            hit_regions_.push_back(std::move(region));
            continue;
        }
        if (row.kind == Row::Kind::ProjectHeader) {
            auto header = std::make_unique<SidebarHitRegion>(taiji::ui::test_id::project_header(row.project_root));
            header->layout({0, paint_y, bounds_.width, 1});
            hit_regions_.push_back(std::move(header));
            const int btn_w = tuinator::text_display_width(kProjectNewGlyph) + 1;
            auto btn = std::make_unique<SidebarHitRegion>(taiji::ui::test_id::project_new_button(row.project_root));
            btn->layout({trailing_action_button_x(), paint_y, btn_w, 1});
            hit_regions_.push_back(std::move(btn));
            continue;
        }
        if (row.kind == Row::Kind::SectionHeader) {
            auto header = std::make_unique<SidebarHitRegion>(taiji::ui::test_id::section_header(row.section_key));
            header->layout({0, paint_y, bounds_.width, 1});
            hit_regions_.push_back(std::move(header));
            if (row.section_add && (row.section_key == "chats" || row.section_key == "folders")) {
                const int btn_w = tuinator::text_display_width(kProjectNewGlyph) + 1;
                const char* btn_id = row.section_key == "chats" ? taiji::ui::test_id::kSessionSidebarNewChat
                                                                 : taiji::ui::test_id::kSessionSidebarAddFolder;
                auto btn = std::make_unique<SidebarHitRegion>(btn_id);
                btn->layout({trailing_action_button_x(), paint_y, btn_w, 1});
                hit_regions_.push_back(std::move(btn));
            }
        }
    }
}

void SessionSidebar::for_each_descendant(const std::function<void(tuinator::Widget*)>& visitor) {
    Widget::for_each_descendant(visitor);
    for (const std::unique_ptr<tuinator::Widget>& region : hit_regions_) {
        if (region != nullptr) {
            visitor(region.get());
        }
    }
}

void SessionSidebar::for_each_descendant(const std::function<void(const tuinator::Widget*)>& visitor) const {
    Widget::for_each_descendant(visitor);
    for (const std::unique_ptr<tuinator::Widget>& region : hit_regions_) {
        if (region != nullptr) {
            visitor(region.get());
        }
    }
}

int SessionSidebar::row_at_y(int local_y) const {
    if (local_y < 1 || local_y >= bounds_.height - 1) {
        return -1;
    }
    return scroll_offset_ + (local_y - 1);
}

int SessionSidebar::trailing_action_button_x() const {
    return std::max(kSidebarPadX, bounds_.width - kSidebarPadX - tuinator::text_display_width(kProjectNewGlyph));
}

std::string SessionSidebar::settings_label() const {
    const std::string settings_word = ui_tr("common", "app.sidebar_settings");
    return std::string(kNfSettings) + " " + (settings_word.empty() ? "Settings" : settings_word);
}

bool SessionSidebar::is_settings_click(int local_x, int local_y) const {
    if (!on_settings_ || local_y != footer_y()) {
        return false;
    }
    const int pad = kSidebarPadX;
    const int settings_w = tuinator::text_display_width(settings_label());
    return local_x >= pad && local_x < pad + settings_w;
}

bool SessionSidebar::is_trailing_action_click(int local_x, int local_y) const {
    const int row_index = row_at_y(local_y);
    if (row_index < 0 || row_index >= static_cast<int>(rows_.size())) {
        return false;
    }
    const Row& row = rows_[static_cast<std::size_t>(row_index)];
    if (row.kind == Row::Kind::SectionHeader) {
        return row.section_add && local_x >= trailing_action_button_x();
    }
    if (row.kind == Row::Kind::ProjectHeader) {
        return local_x >= trailing_action_button_x();
    }
    return false;
}

void SessionSidebar::paint(tuinator::PaintContext& ctx) const {
    if (bounds_.width <= 0 || bounds_.height <= 0) {
        return;
    }

    paint_bounds_background(ctx, ui_sidebar_panel_style());
    ui_paint_vim_focus_accent(ctx, UiFocusPane::Projects, bounds_.height);

    const int pad = kSidebarPadX;

    const int content_height = std::max(0, bounds_.height - 2);
    const int visible_rows = std::min(content_height, static_cast<int>(rows_.size()) - scroll_offset_);
    for (int y = 0; y < visible_rows; ++y) {
        const int row_index = scroll_offset_ + y;
        const int paint_y = y + 1;
        if (row_index < 0 || row_index >= static_cast<int>(rows_.size())) {
            break;
        }
        const Row& row = rows_[static_cast<std::size_t>(row_index)];

        if (row.kind == Row::Kind::Spacer) {
            ctx.canvas.fill_rect({0, paint_y, bounds_.width, 1}, ' ', ui_sidebar_panel_style());
            continue;
        }

        if (row.kind == Row::Kind::PrimaryNewChat) {
            ctx.canvas.fill_rect({0, paint_y, bounds_.width, 1}, ' ', ui_sidebar_panel_style());
            const int pill_w = std::max(1, bounds_.width - pad * 2);
            const bool hovered = row_index == hovered_row_;
            const tuinator::Rgb pill_bg = hovered ? ui_list_active_bg() : ui_badge_bg();
            tuinator::Style pill_fill = ui_sidebar_panel_style();
            pill_fill.background_rgb = pill_bg;
            ctx.canvas.fill_rect({pad, paint_y, pill_w, 1}, ' ', pill_fill);

            const std::string btn_label = "+ " + row.label;
            const int text_w = tuinator::text_display_width(btn_label);
            const int text_x = pad + std::max(0, (pill_w - text_w) / 2);
            tuinator::Style btn_style = ui_accent_on_sidebar();
            btn_style.bold = true;
            btn_style.background_rgb = pill_bg;
            ctx.canvas.draw_text({text_x, paint_y}, truncate_label(btn_label, pill_w),
                                 ui_resolve_panel_text(btn_style, pill_bg));
            continue;
        }

        if (row.kind == Row::Kind::PrimarySearch) {
            ctx.canvas.fill_rect({0, paint_y, bounds_.width, 1}, ' ', ui_sidebar_panel_style());
            const int pill_w = std::max(1, bounds_.width - pad * 2);
            const bool hovered = row_index == hovered_row_;
            const tuinator::Rgb pill_bg = hovered ? ui_badge_bg() : ui_sidebar_bg();
            tuinator::Style pill_fill = ui_sidebar_panel_style();
            pill_fill.background_rgb = pill_bg;
            ctx.canvas.fill_rect({pad, paint_y, pill_w, 1}, ' ', pill_fill);

            tuinator::Style lbl_style = hovered ? live_label_style() : ui_secondary_style(theme_);
            lbl_style.background_rgb = pill_bg;
            const std::string text = truncate_label(row.label, pill_w);
            ctx.canvas.draw_text({pad + 1, paint_y}, text, ui_resolve_panel_text(lbl_style, pill_bg));

            const std::string hint = "Ctrl+F";
            const int hw = tuinator::text_display_width(hint);
            if (pill_w > tuinator::text_display_width(text) + hw + 3) {
                tuinator::Style hint_style = ui_secondary_style(theme_);
                hint_style.dim = true;
                hint_style.background_rgb = pill_bg;
                ctx.canvas.draw_text({pad + pill_w - hw - 1, paint_y}, hint,
                                     ui_resolve_panel_text(hint_style, pill_bg));
            }
            continue;
        }

        if (row.kind == Row::Kind::SectionHeader) {
            tuinator::Style row_fill = ui_sidebar_panel_style();
            tuinator::Style heading_style = live_label_style();
            heading_style.bold = true;
            heading_style.foreground_rgb = section_header_fg();
            heading_style.background_rgb = ui_sidebar_bg();
            if (drag_active_ && row_index == drag_source_row_) {
                heading_style.dim = true;
            }
            if (drag_active_ && row_index == drag_target_row_) {
                heading_style.background_rgb = ui_badge_bg();
                row_fill.background_rgb = ui_badge_bg();
                heading_style.underline = true;
            }
            ctx.canvas.fill_rect({0, paint_y, bounds_.width, 1}, ' ', row_fill);

            const bool show_plus = row.section_add && row_index == hovered_row_;
            const int plus_w = show_plus ? tuinator::text_display_width(kProjectNewGlyph) + 1 : 0;
            const int right_edge = bounds_.width - pad - plus_w;

            tuinator::Style rule_style = ui_secondary_style(theme_);
            rule_style.background_rgb = row_fill.background_rgb.value_or(ui_sidebar_bg());
            rule_style.dim = true;
            const std::string dash = u8"─";
            const int dash_w = std::max(1, tuinator::text_display_width(dash));

            const int title_x = pad;
            const int max_title = std::max(1, right_edge - title_x);
            const std::string title = truncate_label(row.label, max_title);
            ctx.canvas.draw_text({title_x, paint_y}, title, ui_resolve_sidebar_text(ctx, *this, heading_style));

            int trail_x = title_x + tuinator::text_display_width(title) + 1;
            if (trail_x < right_edge) {
                std::string trail;
                while (trail_x + tuinator::text_display_width(trail) + dash_w <= right_edge) {
                    trail += dash;
                }
                if (!trail.empty()) {
                    ctx.canvas.draw_text({trail_x, paint_y}, trail,
                                         ui_resolve_sidebar_text(ctx, *this, rule_style));
                }
            }
            if (show_plus) {
                tuinator::Style plus_style = ui_accent_on_sidebar();
                plus_style.bold = true;
                plus_style.background_rgb = row_fill.background_rgb.value_or(ui_sidebar_bg());
                ctx.canvas.draw_text({trailing_action_button_x(), paint_y}, kProjectNewGlyph,
                                     ui_resolve_sidebar_text(ctx, *this, plus_style));
            }
            continue;
        }

        bool session_generating = false;
        bool session_waiting_permission = row.waiting_for_permission;
        int session_complete_ms = 0;
        if (row.kind == Row::Kind::Session && !row.session_id.empty()) {
            const auto gen_it = session_generating_.find(row.session_id);
            session_generating = gen_it != session_generating_.end() && gen_it->second;
            const auto wait_it = session_waiting_permission_.find(row.session_id);
            if (wait_it != session_waiting_permission_.end()) {
                session_waiting_permission = wait_it->second;
            }
            const auto pulse_it = session_complete_pulse_ms_.find(row.session_id);
            if (pulse_it != session_complete_pulse_ms_.end()) {
                session_complete_ms = pulse_it->second;
            }
        }

        const bool is_context_target =
            context_target_active_ &&
            (context_target_session_.empty()
                 ? (row.kind == Row::Kind::ProjectHeader && row.project_root == context_target_project_)
                 : (row.kind == Row::Kind::Session && row.project_root == context_target_project_ &&
                    row.session_id == context_target_session_));

        tuinator::Style row_fill = ui_sidebar_panel_style();
        tuinator::Style style = live_label_style();
        style.background_rgb = ui_sidebar_bg();
        if (row.kind == Row::Kind::SectionHeader) {
            style.bold = true;
            style.foreground_rgb = section_header_fg();
            style.background_rgb = ui_sidebar_bg();
        } else if (row.kind == Row::Kind::ProjectHeader) {
            style.bold = true;
            style.foreground_rgb = ui_section_heading();
            style.background_rgb = is_context_target ? ui_badge_bg() : ui_sidebar_bg();
            if (is_context_target) {
                row_fill.background_rgb = ui_badge_bg();
            }
        } else if (row.active) {
            style = live_label_style();
            style.bold = true;
            style.foreground_rgb = active_session_fg();
            const tuinator::Rgb active_bg =
                (row_index == hovered_row_ || is_context_target) ? ui_badge_bg() : active_row_bg();
            style.background_rgb = active_bg;
            row_fill.background_rgb = active_bg;
        } else if (row_index == hovered_row_ || is_context_target) {
            style.foreground_rgb = ui_text();
            style.background_rgb = ui_badge_bg();
            row_fill.background_rgb = ui_badge_bg();
            if (is_context_target) {
                style.bold = true;
            }
        } else if (row.kind == Row::Kind::Session) {
            style.foreground_rgb = inactive_session_fg();
        }
        if (drag_active_ && row_index == drag_source_row_) {
            style.dim = true;
        }
        if (drag_active_ && row_index == drag_target_row_) {
            style.background_rgb = ui_badge_bg();
            row_fill.background_rgb = ui_badge_bg();
            style.underline = true;
        }
        if (session_complete_ms > 0) {
            tuinator::Rgb base_bg = row.active ? active_row_bg() : ui_sidebar_bg();
            if (row_fill.background_rgb.has_value()) {
                base_bg = *row_fill.background_rgb;
            }
            const tuinator::Rgb pulse_bg =
                ui_fade_toward(ui_status_ok(), base_bg, static_cast<double>(session_complete_ms) / 2800.0);
            row_fill.background_rgb = pulse_bg;
            style.background_rgb = pulse_bg;
        }
        ctx.canvas.fill_rect({0, paint_y, bounds_.width, 1}, ' ', row_fill);

        std::string text;
        if (row.kind == Row::Kind::SectionHeader) {
            text = row.label;
        } else if (row.kind == Row::Kind::ProjectHeader) {
            const char* icon = row.is_project
                                   ? kNfProject
                                   : (is_project_collapsed(row.project_root) ? kNfFolder : kNfFolderOpen);
            if (row_index == hovered_row_) {
                const char* chevron = is_project_collapsed(row.project_root) ? "▸" : "▾";
                text = std::string(chevron) + " " + std::string(icon) + " " + row.label;
            } else {
                text = std::string(icon) + " " + row.label;
            }
        } else if (row.kind == Row::Kind::EmptyHint) {
            style.dim = true;
            style.foreground_rgb = ui_secondary_text();
            text = "  " + row.label;
        } else {
            text = row.label;
        }

        const bool show_action =
            (row.kind == Row::Kind::ProjectHeader) || (row.kind == Row::Kind::SectionHeader && row.section_add);
        const bool paint_action = show_action && row_index == hovered_row_;
        const int new_btn_cols = paint_action ? tuinator::text_display_width(kProjectNewGlyph) + 1 : 0;

        std::string left_draw;
        tuinator::Style left_style = style;
        if (session_waiting_permission) {
            left_draw = "⚠";
            left_style.foreground_rgb = ui_status_warn();
            left_style.bold = false;
        } else if (session_generating) {
            left_draw = ui_braille_spinner_frame(anim_ms_, 1);
            left_style.foreground_rgb =
                ui_pulse_rgb(ui_secondary_text(), ui_session_active_bar(), static_cast<double>(anim_ms_), 700.0);
        } else if (session_complete_ms > 0) {
            left_draw = "✓";
            left_style.foreground_rgb = ui_pulse_rgb(
                ui_status_ok(), ui_secondary_text(), static_cast<double>(2800 - session_complete_ms), 600.0);
            left_style.bold = true;
        }
        const std::string suffix_draw = row.suffix;
        const int suffix_cols = suffix_draw.empty() ? 0 : tuinator::text_display_width(suffix_draw) + 1;
        const int prefix_cols = row.kind == Row::Kind::Session ? kSessionIndentCols : 0;
        const int label_cols =
            std::max(4, bounds_.width - pad * 2 - suffix_cols - new_btn_cols - prefix_cols);
        if (row.kind == Row::Kind::Session && !left_draw.empty()) {
            text = truncate_label(row.label, label_cols);
        } else {
            text = truncate_label(text, label_cols);
        }

        const auto resolve_row_text = [&](const tuinator::Style& s) {
            if (row_fill.background_rgb.has_value()) {
                return ui_resolve_panel_text(s, *row_fill.background_rgb);
            }
            return ui_resolve_sidebar_text(ctx, *this, s);
        };
        const tuinator::Style draw_style = resolve_row_text(style);
        const tuinator::Style left_draw_style = resolve_row_text(left_style);
        if (row.active) {
            tuinator::Style bar = draw_style;
            bar.foreground_rgb = ui_session_active_bar();
            bar.bold = true;
            ctx.canvas.draw_text({0, paint_y}, "▎", bar);
            if (!left_draw.empty()) {
                ctx.canvas.draw_text({pad, paint_y}, left_draw, left_draw_style);
            }
            ctx.canvas.draw_text({pad + kSessionIndentCols, paint_y}, text, draw_style);
        } else if (row.kind == Row::Kind::Session) {
            if (is_context_target) {
                tuinator::Style bar = draw_style;
                bar.foreground_rgb = ui_session_active_bar();
                bar.bold = true;
                ctx.canvas.draw_text({0, paint_y}, "▎", bar);
            }
            if (!left_draw.empty()) {
                ctx.canvas.draw_text({pad, paint_y}, left_draw, left_draw_style);
            }
            ctx.canvas.draw_text({pad + kSessionIndentCols, paint_y}, text, draw_style);
        } else if (row.kind == Row::Kind::ProjectHeader) {
            if (is_context_target) {
                tuinator::Style bar = draw_style;
                bar.foreground_rgb = ui_session_active_bar();
                bar.bold = true;
                ctx.canvas.draw_text({0, paint_y}, "▎", bar);
            }
            int cursor_x = pad;
            const bool collapsed = is_project_collapsed(row.project_root);
            if (row_index == hovered_row_) {
                const char* chevron = collapsed ? "▸" : "▾";
                tuinator::Style chevron_style = draw_style;
                chevron_style.foreground_rgb = ui_secondary_text();
                chevron_style.bold = false;
                ctx.canvas.draw_text({cursor_x, paint_y}, chevron, resolve_row_text(chevron_style));
                cursor_x += tuinator::text_display_width(chevron) + 1;
            }
            const char* icon = row.is_project ? kNfProject : (collapsed ? kNfFolder : kNfFolderOpen);
            tuinator::Style icon_style = draw_style;
            icon_style.foreground_rgb = row.is_project ? ui_git_branch_accent() : ui_status_warn();
            icon_style.bold = false;
            ctx.canvas.draw_text({cursor_x, paint_y}, icon, resolve_row_text(icon_style));
            cursor_x += tuinator::text_display_width(icon) + 1;
            const int name_max = std::max(0, bounds_.width - pad - new_btn_cols - cursor_x);
            if (name_max > 0) {
                ctx.canvas.draw_text({cursor_x, paint_y}, truncate_label(row.label, name_max), draw_style);
            }
        } else {
            ctx.canvas.draw_text({pad, paint_y}, text, draw_style);
        }
        if (paint_action) {
            tuinator::Style plus_style = ui_accent_on_sidebar();
            plus_style.bold = true;
            if (row_fill.background_rgb.has_value()) {
                plus_style.background_rgb = row_fill.background_rgb;
            }
            ctx.canvas.draw_text({trailing_action_button_x(), paint_y}, kProjectNewGlyph,
                                 resolve_row_text(plus_style));
        }
        if (!suffix_draw.empty()) {
            tuinator::Style suffix_style = ui_secondary_style(theme_);
            if (row.active) {
                suffix_style.foreground_rgb = ui_lerp_rgb(ui_secondary_text(), ui_text(), 0.25);
            }
            if (style.background_rgb.has_value()) {
                suffix_style.background_rgb = style.background_rgb;
            } else if (row_fill.background_rgb.has_value()) {
                suffix_style.background_rgb = row_fill.background_rgb;
            }
            const int suffix_x =
                std::max(pad, bounds_.width - pad - new_btn_cols - tuinator::text_display_width(suffix_draw));
            ctx.canvas.draw_text({suffix_x, paint_y}, suffix_draw, resolve_row_text(suffix_style));
        }
    }

    if (bounds_.height > 0) {
        const int hint_y = footer_y();
        ctx.canvas.fill_rect({0, hint_y, bounds_.width, 1}, ' ', ui_sidebar_panel_style());
        if (on_settings_) {
            tuinator::Style settings = ui_accent_on_sidebar();
            if (settings_hover_) {
                settings.bold = true;
            }
            ctx.canvas.draw_text({pad, hint_y}, settings_label(), ui_resolve_sidebar_text(ctx, *this, settings));
        }
        const std::string hint_text = ui_shell("sidebar.projects_menu_hint");
        const char* hint = hint_text.empty() ? "R-Click: menu" : hint_text.c_str();
        tuinator::Style hint_style = ui_secondary_style(theme_);
        hint_style.background_rgb = ui_sidebar_bg();
        const int hint_w = tuinator::text_display_width(hint);
        const int hint_x = std::max(pad, bounds_.width - pad - hint_w);
        if (!on_settings_ || hint_x > pad + tuinator::text_display_width(settings_label()) + 1) {
            ctx.canvas.draw_text({hint_x, hint_y}, hint, ui_resolve_sidebar_text(ctx, *this, hint_style));
        }
    }
}

void SessionSidebar::reset_drag() {
    if (drag_has_candidate_ || drag_active_ || drag_target_row_ >= 0) {
        drag_has_candidate_ = false;
        drag_active_ = false;
        drag_source_row_ = -1;
        drag_press_y_ = -1;
        drag_target_row_ = -1;
        mark_dirty();
    }
}

int SessionSidebar::resolve_drop_target(int local_y) const {
    if (rows_.empty()) {
        return -1;
    }
    const int row_index = row_at_y(local_y);
    if (row_index < 0) {
        return -1;
    }
    if (row_index >= static_cast<int>(rows_.size())) {
        return static_cast<int>(rows_.size()) - 1;
    }
    return row_index;
}

void SessionSidebar::finish_drag(int local_y) {
    const int src_index = drag_source_row_;
    const int dst_index = resolve_drop_target(local_y);
    reset_drag();

    if (src_index < 0 || src_index >= static_cast<int>(rows_.size()) || dst_index < 0 ||
        dst_index >= static_cast<int>(rows_.size()) || src_index == dst_index) {
        return;
    }

    const Row src = rows_[static_cast<std::size_t>(src_index)];
    const Row dst = rows_[static_cast<std::size_t>(dst_index)];

    const auto section_of_row = [&](int idx) -> std::string {
        for (int i = idx; i >= 0; --i) {
            if (rows_[static_cast<std::size_t>(i)].kind == Row::Kind::SectionHeader) {
                return rows_[static_cast<std::size_t>(i)].section_key;
            }
        }
        return "";
    };

    if (src.kind == Row::Kind::SectionHeader) {
        const std::string target_section = section_of_row(dst_index);
        if (target_section.empty() || target_section == src.section_key) {
            return;
        }
        auto from_it = std::find(section_order_.begin(), section_order_.end(), src.section_key);
        auto to_it = std::find(section_order_.begin(), section_order_.end(), target_section);
        if (from_it == section_order_.end() || to_it == section_order_.end()) {
            return;
        }
        const int from_pos = static_cast<int>(std::distance(section_order_.begin(), from_it));
        const int to_pos = static_cast<int>(std::distance(section_order_.begin(), to_it));
        std::string moved = std::move(section_order_[static_cast<std::size_t>(from_pos)]);
        section_order_.erase(section_order_.begin() + from_pos);
        section_order_.insert(section_order_.begin() + to_pos, std::move(moved));
        rebuild_rows();
        mark_dirty();
        if (on_reorder_sections_) {
            on_reorder_sections_(section_order_);
        }
        return;
    }

    if (src.kind == Row::Kind::ProjectHeader) {
        const std::string src_kind = section_of_row(src_index);
        const std::string dst_kind = section_of_row(dst_index);
        if (src_kind.empty() || src_kind != dst_kind || src.project_root == dst.project_root ||
            dst.project_root.empty()) {
            return;
        }
        std::vector<ProjectGroup>& groups = (src_kind == "folders") ? folders_ : projects_;
        int from_pos = -1;
        int to_pos = -1;
        for (int i = 0; i < static_cast<int>(groups.size()); ++i) {
            if (groups[static_cast<std::size_t>(i)].root == src.project_root) {
                from_pos = i;
            }
            if (groups[static_cast<std::size_t>(i)].root == dst.project_root) {
                to_pos = i;
            }
        }
        if (from_pos < 0 || to_pos < 0 || from_pos == to_pos) {
            return;
        }
        ProjectGroup moved = std::move(groups[static_cast<std::size_t>(from_pos)]);
        groups.erase(groups.begin() + from_pos);
        groups.insert(groups.begin() + to_pos, std::move(moved));
        std::vector<std::string> roots;
        roots.reserve(groups.size());
        for (const ProjectGroup& g : groups) {
            roots.push_back(g.root);
        }
        rebuild_rows();
        mark_dirty();
        if (on_reorder_groups_) {
            on_reorder_groups_(src_kind, roots);
        }
        return;
    }

    if (src.kind == Row::Kind::Session && !src.session_id.empty()) {
        std::string dst_root;
        int target_idx = 0;
        if (dst.kind == Row::Kind::SectionHeader && dst.section_key == "chats") {
            dst_root = kUserChatsAlias;
            target_idx = 0;
        } else if (dst.kind == Row::Kind::ProjectHeader || dst.kind == Row::Kind::EmptyHint) {
            dst_root = dst.project_root;
            target_idx = 0;
        } else if (dst.kind == Row::Kind::Session) {
            dst_root = dst.project_root;
            const auto find_session_index = [&](const std::string& root, const std::string& sid) -> int {
                if (root == kUserChatsAlias) {
                    for (int i = 0; i < static_cast<int>(chats_.size()); ++i) {
                        if (chats_[static_cast<std::size_t>(i)].session_id == sid) {
                            return i;
                        }
                    }
                    return 0;
                }
                for (const std::vector<ProjectGroup>* list : {&folders_, &projects_}) {
                    for (const ProjectGroup& g : *list) {
                        if (g.root != root) {
                            continue;
                        }
                        for (int i = 0; i < static_cast<int>(g.sessions.size()); ++i) {
                            if (g.sessions[static_cast<std::size_t>(i)].session_id == sid) {
                                return i;
                            }
                        }
                    }
                }
                return 0;
            };
            target_idx = find_session_index(dst_root, dst.session_id);
        } else {
            return;
        }
        if (dst_root.empty()) {
            return;
        }
        if (on_move_session_) {
            on_move_session_(src.project_root, dst_root, src.session_id, target_idx);
        }
    }
}

bool SessionSidebar::handle_event(const tuinator::Event& event) {
    const auto* mouse = std::get_if<tuinator::MouseEvent>(&event);
    if (mouse != nullptr) {
        const tuinator::Point local{mouse->position.x - bounds_.x, mouse->position.y - bounds_.y};
        if (mouse->action == tuinator::MouseAction::Move) {
            const bool inside = bounds_.contains(mouse->position);
            if (drag_has_candidate_) {
                if (!mouse->left_pressed) {
                    reset_drag();
                } else {
                    if (std::abs(local.y - drag_press_y_) >= 1) {
                        drag_active_ = true;
                    }
                    if (drag_active_) {
                        const int target = inside ? resolve_drop_target(local.y) : -1;
                        if (target != drag_target_row_) {
                            drag_target_row_ = target;
                            mark_dirty();
                        }
                    }
                    return true;
                }
            }
            const int row = inside ? row_at_y(local.y) : -1;
            const bool in_settings = inside && is_settings_click(local.x, local.y);
            if (row != hovered_row_) {
                hovered_row_ = row;
                mark_dirty();
            }
            if (in_settings != settings_hover_) {
                settings_hover_ = in_settings;
                mark_dirty();
            }
            return inside;
        }
        if (mouse->action == tuinator::MouseAction::Press || mouse->action == tuinator::MouseAction::Click ||
            mouse->action == tuinator::MouseAction::Release) {
            if (!bounds_.contains(mouse->position)) {
                if (mouse->action == tuinator::MouseAction::Release) {
                    reset_drag();
                }
                return false;
            }

            if (mouse->button == tuinator::MouseButton::Right &&
                (mouse->action == tuinator::MouseAction::Click || mouse->action == tuinator::MouseAction::Release)) {
                const int row_index = row_at_y(local.y);
                if (row_index >= 0 && row_index < static_cast<int>(rows_.size())) {
                    const Row& row = rows_[static_cast<std::size_t>(row_index)];
                    if (on_context_ &&
                        (row.kind == Row::Kind::Session || row.kind == Row::Kind::ProjectHeader)) {
                        const std::string session_id =
                            row.kind == Row::Kind::Session ? row.session_id : std::string();
                        on_context_(row.project_root, session_id, mouse->position);
                    }
                }
                return true;
            }

            if (mouse->button != tuinator::MouseButton::Left) {
                return true;
            }

            if (mouse->action == tuinator::MouseAction::Press) {
                const int row_index = row_at_y(local.y);
                if (!is_settings_click(local.x, local.y) && !is_trailing_action_click(local.x, local.y) &&
                    row_index >= 0 && row_index < static_cast<int>(rows_.size())) {
                    const Row::Kind kind = rows_[static_cast<std::size_t>(row_index)].kind;
                    if (kind == Row::Kind::SectionHeader || kind == Row::Kind::ProjectHeader ||
                        kind == Row::Kind::Session) {
                        drag_has_candidate_ = true;
                        drag_active_ = false;
                        drag_source_row_ = row_index;
                        drag_press_y_ = local.y;
                        drag_target_row_ = row_index;
                    }
                }
                return true;
            }

            if (mouse->action != tuinator::MouseAction::Release) {
                return true;
            }

            if (drag_active_) {
                finish_drag(local.y);
                return true;
            }
            reset_drag();

            if (is_settings_click(local.x, local.y)) {
                if (on_settings_) {
                    on_settings_();
                }
                return true;
            }

            const int row_index = row_at_y(local.y);
            if (row_index < 0 || row_index >= static_cast<int>(rows_.size())) {
                return false;
            }
            const Row& row = rows_[static_cast<std::size_t>(row_index)];

            if (row.kind == Row::Kind::PrimaryNewChat) {
                if (on_new_) {
                    on_new_(kUserChatsAlias);
                }
                return true;
            }
            if (row.kind == Row::Kind::PrimarySearch) {
                if (on_open_search_) {
                    on_open_search_();
                }
                return true;
            }
            if (row.kind == Row::Kind::Spacer) {
                return true;
            }
            if (row.kind == Row::Kind::SectionHeader) {
                if (is_trailing_action_click(local.x, local.y)) {
                    if (is_section_collapsed(row.section_key)) {
                        collapsed_sections_.erase(row.section_key);
                        rebuild_rows();
                        mark_dirty();
                    }
                    if (row.section_key == "chats" && on_new_) {
                        on_new_(kUserChatsAlias);
                    } else if (row.section_key == "projects" && on_add_project_) {
                        on_add_project_();
                    } else if (on_add_folder_) {
                        on_add_folder_();
                    }
                } else {
                    toggle_section_collapsed(row.section_key);
                }
                return true;
            }
            if (row.kind == Row::Kind::ProjectHeader) {
                if (is_trailing_action_click(local.x, local.y)) {
                    if (on_new_) {
                        on_new_(row.project_root);
                    }
                } else {
                    toggle_project_collapsed(row.project_root);
                }
                return true;
            }
            if (row.kind == Row::Kind::Session && on_select_) {
                on_select_(row.project_root, row.session_id);
                return true;
            }
            return true;
        }
    }

    const auto* key = std::get_if<tuinator::KeyPress>(&event);
    if (key != nullptr) {
        const bool up = key->key == tuinator::Key::Up || ui_key_plain_char(*key, 'k');
        const bool down = key->key == tuinator::Key::Down || ui_key_plain_char(*key, 'j');
        if (up) {
            scroll_offset_ = std::max(0, scroll_offset_ - 1);
            mark_dirty();
            return true;
        }
        if (down) {
            const int viewport = std::max(1, bounds_.height - 2);
            const int max_offset = std::max(0, static_cast<int>(rows_.size()) - viewport);
            scroll_offset_ = std::min(max_offset, scroll_offset_ + 1);
            mark_dirty();
            return true;
        }
        if (ui_key_plain_char(*key, '/')) {
            if (on_open_search_) {
                on_open_search_();
            }
            return true;
        }
        if (ui_key_plain_char(*key, 'a') && on_add_repo_) {
            if (hovered_row_ >= 0 && hovered_row_ < static_cast<int>(rows_.size())) {
                const Row& r = rows_[static_cast<std::size_t>(hovered_row_)];
                if (r.is_project && !r.project_root.empty()) {
                    on_add_repo_(r.project_root);
                    return true;
                }
            }
            if (!current_project_.empty() && is_project(current_project_)) {
                on_add_repo_(current_project_);
                return true;
            }
        }
    }

    return false;
}

void SessionSidebar::collect_focusable(std::vector<tuinator::Widget*>& out) {
    out.push_back(this);
}
