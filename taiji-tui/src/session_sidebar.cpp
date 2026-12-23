#include "session_sidebar.hpp"

#include "ui_test_ids.hpp"
#include "ui_anim.hpp"
#include "ui_layout.hpp"
#include "ui_locale.hpp"
#include "ui_navigation.hpp"
#include "ui_theme.hpp"

#include <libtaiji.h>

#include <tuinator/render/text.hpp>

#include <cstdio>
#include <cstdlib>
#include <ctime>

namespace {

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
            item.active = !current_session.empty() && item.session_id == current_session;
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

void SessionSidebar::refresh(uint64_t taiji_handle) {
    const std::string prev_session = current_session_;
    folders_.clear();
    projects_.clear();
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
    parse_project_groups(json, "folders", folders_);
    parse_project_groups(json, "projects", projects_);

    rebuild_rows();
    mark_dirty();
}

void SessionSidebar::apply_list_json(const std::string& json) {
    const std::string prev_session = current_session_;
    folders_.clear();
    projects_.clear();
    current_project_ = json_extract_string(json, "current_project");
    current_session_ = json_extract_string(json, "current_session");
    if (!prev_session.empty() && prev_session != current_session_) {
        draft_title_.clear();
    }
    parse_project_groups(json, "folders", folders_);
    parse_project_groups(json, "projects", projects_);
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
    }

    const auto append_section = [&](const std::string& title, const std::string& section_key,
                                    const std::vector<ProjectGroup>& groups, bool section_add) {
        Row section;
        section.kind = Row::Kind::SectionHeader;
        section.section_key = section_key;
        section.label = title;
        section.section_add = section_add;
        rows_.push_back(std::move(section));

        for (const ProjectGroup& project : groups) {
            rows_.push_back(Row{.kind = Row::Kind::ProjectHeader, .project_root = project.root, .label = project.name});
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
                    .suffix = format_relative_time(session.created_at),
                    .active = session.active,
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

    const std::string folders_title = ui_shell("sidebar.folders");
    append_section(folders_title.empty() ? "FOLDERS" : folders_title, "folders", folders_, true);
    const std::string projects_title = ui_shell("sidebar.projects");
    append_section(projects_title.empty() ? "PROJECTS" : projects_title, "projects", projects_, true);

    if (scroll_offset_ > static_cast<int>(rows_.size())) {
        scroll_offset_ = 0;
    }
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
    return {width_hint_, std::max(8, static_cast<int>(rows_.size()))};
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
        settings->layout({kUiPadX, fy, std::max(1, bounds_.width - kUiPadX * 2), 1});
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
        if (row.kind == Row::Kind::SectionHeader && row.section_add) {
            const int btn_w = tuinator::text_display_width(kProjectNewGlyph) + 1;
            auto btn = std::make_unique<SidebarHitRegion>(taiji::ui::test_id::kSessionSidebarAddFolder);
            btn->layout({trailing_action_button_x(), paint_y, btn_w, 1});
            hit_regions_.push_back(std::move(btn));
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
    return std::max(kUiPadX, bounds_.width - kUiPadX - tuinator::text_display_width(kProjectNewGlyph));
}

std::string SessionSidebar::settings_label() const {
    const std::string settings_word = ui_tr("common", "app.sidebar_settings");
    return std::string(kNfSettings) + " " + (settings_word.empty() ? "Settings" : settings_word);
}

bool SessionSidebar::is_settings_click(int local_x, int local_y) const {
    if (!on_settings_ || local_y != footer_y()) {
        return false;
    }
    const int pad = kUiPadX;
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

    const int pad = kUiPadX;

    const int content_height = std::max(0, bounds_.height - 2);
    const int visible_rows = std::min(content_height, static_cast<int>(rows_.size()) - scroll_offset_);
    for (int y = 0; y < visible_rows; ++y) {
        const int row_index = scroll_offset_ + y;
        const int paint_y = y + 1;
        if (row_index < 0 || row_index >= static_cast<int>(rows_.size())) {
            break;
        }
        const Row& row = rows_[static_cast<std::size_t>(row_index)];

        bool session_generating = false;
        int session_complete_ms = 0;
        if (row.kind == Row::Kind::Session && !row.session_id.empty()) {
            const auto gen_it = session_generating_.find(row.session_id);
            session_generating = gen_it != session_generating_.end() && gen_it->second;
            const auto pulse_it = session_complete_pulse_ms_.find(row.session_id);
            if (pulse_it != session_complete_pulse_ms_.end()) {
                session_complete_ms = pulse_it->second;
            }
        }

        tuinator::Style row_fill = ui_sidebar_panel_style();
        tuinator::Style style = theme_.label;
        style.background_rgb = ui_sidebar_bg();
        if (row.kind == Row::Kind::SectionHeader) {
            style.bold = true;
            style.foreground_rgb = ui_section_heading();
            style.background_rgb = ui_sidebar_bg();
        } else if (row.kind == Row::Kind::ProjectHeader) {
            style.bold = true;
            style.foreground_rgb = ui_section_heading();
            style.background_rgb = ui_sidebar_bg();
        } else if (row.active) {
            style = theme_.label;
            style.bold = true;
            style.foreground_rgb = ui_list_active_fg();
            style.background_rgb = ui_list_active_bg();
            row_fill.background_rgb = ui_list_active_bg();
        } else if (row_index == hovered_row_) {
            style.background_rgb = ui_badge_bg();
            row_fill.background_rgb = ui_badge_bg();
        }
        if (session_complete_ms > 0) {
            tuinator::Rgb base_bg = row.active ? ui_list_active_bg() : ui_sidebar_bg();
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
            const char* chevron = is_project_collapsed(row.project_root) ? "▸" : "▾";
            text = std::string(chevron) + " " + row.label;
        } else if (row.kind == Row::Kind::EmptyHint) {
            style.dim = true;
            style.foreground_rgb = ui_secondary_text();
            text = "    " + row.label;
        } else if (row.active) {
            text = row.label;
        } else {
            text = "    " + row.label;
        }

        const bool show_action =
            (row.kind == Row::Kind::ProjectHeader) || (row.kind == Row::Kind::SectionHeader && row.section_add);
        const int new_btn_cols = show_action ? tuinator::text_display_width(kProjectNewGlyph) + 1 : 0;

        std::string left_draw;
        tuinator::Style left_style = style;
        if (session_generating) {
            left_draw = ui_braille_spinner_frame(anim_ms_, 1);
            left_style.foreground_rgb =
                ui_pulse_rgb(ui_secondary_text(), ui_session_active_bar(), static_cast<double>(anim_ms_), 700.0);
        } else if (session_complete_ms > 0) {
            left_draw = "✓";
            left_style.foreground_rgb = ui_pulse_rgb(
                ui_status_ok(), ui_secondary_text(), static_cast<double>(2800 - session_complete_ms), 600.0);
            left_style.bold = true;
        }
        const int left_indicator_cols =
            left_draw.empty() ? 0 : tuinator::text_display_width(left_draw) + 1;

        const std::string suffix_draw = row.suffix;
        const int suffix_cols = suffix_draw.empty() ? 0 : tuinator::text_display_width(suffix_draw) + 1;
        const int inactive_indent_cols = left_draw.empty() ? 4 : 0;
        const int active_prefix_cols =
            row.active ? tuinator::text_display_width("  ▎ ") + left_indicator_cols
                       : (row.kind == Row::Kind::ProjectHeader ? 0 : inactive_indent_cols + left_indicator_cols);
        const int label_cols =
            std::max(4, bounds_.width - pad * 2 - suffix_cols - new_btn_cols - active_prefix_cols);
        if (row.kind == Row::Kind::Session && !row.active && !left_draw.empty()) {
            text = truncate_label(row.label, label_cols);
        } else {
            text = truncate_label(text, label_cols);
        }

        const auto resolve_row_text = [&](const tuinator::Style& s) {
            if (session_complete_ms > 0 && row_fill.background_rgb.has_value()) {
                return ui_resolve_panel_text(s, *row_fill.background_rgb);
            }
            return ui_resolve_sidebar_text(ctx, *this, s);
        };
        const tuinator::Style draw_style = resolve_row_text(style);
        const tuinator::Style left_draw_style = resolve_row_text(left_style);
        if (row.active) {
            tuinator::Style indent = draw_style;
            ctx.canvas.draw_text({pad, paint_y}, "  ", indent);
            tuinator::Style bar = draw_style;
            bar.foreground_rgb = ui_session_active_bar();
            bar.bold = true;
            const int bar_x = pad + tuinator::text_display_width("  ");
            ctx.canvas.draw_text({bar_x, paint_y}, "▎", bar);
            int label_x = bar_x + tuinator::text_display_width("▎") + 1;
            if (!left_draw.empty()) {
                ctx.canvas.draw_text({label_x, paint_y}, left_draw, left_draw_style);
                label_x += tuinator::text_display_width(left_draw) + 1;
            }
            ctx.canvas.draw_text({label_x, paint_y}, text, draw_style);
        } else if (!left_draw.empty() && row.kind == Row::Kind::Session) {
            int label_x = pad + inactive_indent_cols;
            ctx.canvas.draw_text({label_x, paint_y}, left_draw, left_draw_style);
            label_x += tuinator::text_display_width(left_draw) + 1;
            ctx.canvas.draw_text({label_x, paint_y}, text, draw_style);
        } else {
            ctx.canvas.draw_text({pad, paint_y}, text, draw_style);
        }
        if (show_action) {
            tuinator::Style plus_style = ui_accent_on_sidebar();
            plus_style.bold = true;
            ctx.canvas.draw_text({trailing_action_button_x(), paint_y}, kProjectNewGlyph,
                                 ui_resolve_sidebar_text(ctx, *this, plus_style));
        }
        if (!suffix_draw.empty()) {
            tuinator::Style suffix_style = ui_secondary_style(theme_);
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

bool SessionSidebar::handle_event(const tuinator::Event& event) {
    const auto* mouse = std::get_if<tuinator::MouseEvent>(&event);
    if (mouse != nullptr) {
        const tuinator::Point local{mouse->position.x - bounds_.x, mouse->position.y - bounds_.y};
        if (mouse->action == tuinator::MouseAction::Move) {
            const int row = row_at_y(local.y);
            const bool in_settings = is_settings_click(local.x, local.y);
            if (row != hovered_row_) {
                hovered_row_ = row;
                mark_dirty();
            }
            if (in_settings != settings_hover_) {
                settings_hover_ = in_settings;
                mark_dirty();
            }
            return bounds_.contains(mouse->position);
        }
        if (mouse->action == tuinator::MouseAction::Press || mouse->action == tuinator::MouseAction::Click ||
            mouse->action == tuinator::MouseAction::Release) {
            if (!bounds_.contains(mouse->position)) {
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

            if (mouse->action != tuinator::MouseAction::Release) {
                return true;
            }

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

            if (row.kind == Row::Kind::SectionHeader) {
                if (is_trailing_action_click(local.x, local.y)) {
                    if (row.section_key == "projects" && on_add_project_) {
                        on_add_project_();
                    } else if (on_add_folder_) {
                        on_add_folder_();
                    }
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
    }

    return false;
}

void SessionSidebar::collect_focusable(std::vector<tuinator::Widget*>& out) {
    out.push_back(this);
}
