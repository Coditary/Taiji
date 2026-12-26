#pragma once

#include <tuinator/tuinator.hpp>

#include <cstdint>
#include <functional>
#include <memory>
#include <optional>
#include <string>
#include <unordered_map>
#include <unordered_set>
#include <vector>

class SessionSidebar : public tuinator::Widget {
  public:
    struct SessionItem {
        std::string project_root;
        std::string session_id;
        std::string name;
        std::string created_at;
        std::string updated_at;
        bool active = false;
        bool waiting_for_permission = false;
    };

    struct ProjectGroup {
        std::string root;
        std::string name;
        std::vector<SessionItem> sessions;
    };

    using SessionSelectHandler = std::function<void(const std::string& project_root, const std::string& session_id)>;
    using NewSessionHandler = std::function<void(const std::string& project_root)>;
    using SessionContextHandler = std::function<void(const std::string& project_root, const std::string& session_id,
                                                     tuinator::Point position)>;
    using AddFolderHandler = std::function<void()>;
    using ReorderSectionsHandler = std::function<void(const std::vector<std::string>&)>;
    using ReorderGroupsHandler = std::function<void(const std::string& kind, const std::vector<std::string>& roots)>;
    using MoveSessionHandler = std::function<void(const std::string& from_root, const std::string& to_root,
                                                  const std::string& session_id, int to_index)>;

    SessionSidebar(tuinator::Theme theme, SessionSelectHandler on_select, NewSessionHandler on_new,
                   SessionContextHandler on_context, std::function<void()> on_settings = nullptr,
                   AddFolderHandler on_add_folder = nullptr, AddFolderHandler on_add_project = nullptr);

    void set_reorder_sections_handler(ReorderSectionsHandler handler) {
        on_reorder_sections_ = std::move(handler);
    }
    void set_reorder_groups_handler(ReorderGroupsHandler handler) {
        on_reorder_groups_ = std::move(handler);
    }
    void set_move_session_handler(MoveSessionHandler handler) {
        on_move_session_ = std::move(handler);
    }
    void set_open_search_handler(std::function<void()> handler) {
        on_open_search_ = std::move(handler);
    }
    void set_add_repo_handler(NewSessionHandler handler) {
        on_add_repo_ = std::move(handler);
    }

    void refresh(uint64_t taiji_handle);
    /// Load sidebar rows from the same JSON shape as `taiji_projects_list` (for tests and fixtures).
    void apply_list_json(const std::string& json);
    void set_draft_title(const std::string& title);
    void expand_project(const std::string& project_root);
    bool is_project(const std::string& project_root) const;
    void set_context_target(const std::string& project_root, const std::string& session_id);
    void clear_context_target();
    std::optional<tuinator::Rect> row_screen_rect(const std::string& project_root,
                                                  const std::string& session_id) const;
    std::string target_title(const std::string& project_root, const std::string& session_id) const;
    const std::vector<ProjectGroup>& folders() const { return folders_; }
    void set_width_hint(int cols);
    void set_session_generating(const std::string& session_id, bool generating);
    void set_session_waiting_permission(const std::string& session_id, bool waiting);
    void notify_session_generation_complete(const std::string& session_id);
    void tick_animations(int dt_ms);
    bool needs_animation_tick() const;

    std::string_view widget_type_name() const override { return "SessionSidebar"; }

    tuinator::Size preferred_size() const override;
    void layout(tuinator::Rect bounds) override;
    void paint(tuinator::PaintContext& ctx) const override;
    bool handle_event(const tuinator::Event& event) override;
    void collect_focusable(std::vector<tuinator::Widget*>& out) override;
    void for_each_descendant(const std::function<void(tuinator::Widget*)>& visitor) override;
    void for_each_descendant(const std::function<void(const tuinator::Widget*)>& visitor) const override;
    bool wants_hover() const override { return true; }

  private:
    struct Row {
        enum class Kind {
            PrimaryNewChat,
            PrimarySearch,
            Spacer,
            SectionHeader,
            ProjectHeader,
            Session,
            EmptyHint
        } kind = Kind::Session;
        std::string section_key;
        std::string project_root;
        std::string session_id;
        std::string label;
        std::string suffix;
        bool active = false;
        bool waiting_for_permission = false;
        bool section_add = false;
        bool is_project = false;
    };

    void rebuild_rows();
    bool is_section_collapsed(const std::string& section_key) const;
    void toggle_section_collapsed(const std::string& section_key);
    bool is_project_collapsed(const std::string& project_root) const;
    void toggle_project_collapsed(const std::string& project_root);
    std::string format_relative_time(const std::string& iso_time) const;
    int row_at_y(int local_y) const;
    std::string truncate_label(const std::string& text, int max_cols) const;
    int trailing_action_button_x() const;
    bool is_trailing_action_click(int local_x, int local_y) const;
    void parse_project_groups(const std::string& json, const std::string& array_key,
                              std::vector<ProjectGroup>& out);
    void parse_chats(const std::string& json, std::vector<SessionItem>& out);
    void parse_section_order(const std::string& json, std::vector<std::string>& out);
    int resolve_drop_target(int local_y) const;
    void finish_drag(int local_y);
    void reset_drag();
    bool is_settings_click(int local_x, int local_y) const;
    std::string settings_label() const;
    int footer_y() const { return std::max(0, bounds_.height - 1); }
    void sync_hit_regions();

    tuinator::Theme theme_;
    SessionSelectHandler on_select_;
    NewSessionHandler on_new_;
    SessionContextHandler on_context_;
    std::function<void()> on_settings_;
    AddFolderHandler on_add_folder_;
    AddFolderHandler on_add_project_;
    ReorderSectionsHandler on_reorder_sections_;
    ReorderGroupsHandler on_reorder_groups_;
    MoveSessionHandler on_move_session_;
    std::function<void()> on_open_search_;
    NewSessionHandler on_add_repo_;
    std::vector<std::string> section_order_{"chats", "folders", "projects"};
    std::vector<ProjectGroup> folders_;
    std::vector<ProjectGroup> projects_;
    std::vector<SessionItem> chats_;
    std::string current_project_;
    std::string current_session_;
    std::string draft_title_;
    std::vector<Row> rows_;
    std::unordered_set<std::string> collapsed_sections_;
    std::unordered_set<std::string> collapsed_projects_;
    int width_hint_ = 26;
    int scroll_offset_ = 0;
    int hovered_row_ = -1;
    bool context_target_active_ = false;
    std::string context_target_project_;
    std::string context_target_session_;
    bool settings_hover_ = false;
    bool drag_has_candidate_ = false;
    bool drag_active_ = false;
    int drag_source_row_ = -1;
    int drag_press_y_ = -1;
    int drag_target_row_ = -1;
    std::unordered_map<std::string, bool> session_generating_;
    std::unordered_map<std::string, bool> session_waiting_permission_;
    std::unordered_map<std::string, int> session_complete_pulse_ms_;
    int anim_ms_ = 0;
    std::vector<std::unique_ptr<tuinator::Widget>> hit_regions_;
};
