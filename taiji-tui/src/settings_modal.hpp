#pragma once

#include "artifacts_json.hpp"
#include "sources_json.hpp"
#include "text_preview_overlay.hpp"

#include <tuinator/tuinator.hpp>

#include <chrono>
#include <cstdint>
#include <functional>
#include <map>
#include <optional>
#include <string>
#include <unordered_set>
#include <vector>

class SettingsModal : public tuinator::Widget {
  public:
    enum class Surface {
        Personal = 0,
        Project,
        Chat,
        Admin,
    };

    enum class Category {
        General = 0,
        Model,
        AgentBehaviour,
        ToolsSkills,
        Repositories,
        Sources,
        Artifacts,
        Audio,
        Appearance,
        Shortcuts,
        WebUsers,
        Count
    };

    struct WebUserEntry {
        std::string id;
        std::string username;
        std::string role = "user";
        std::string status = "approved"; // "approved" | "pending"
        std::string pending_action = "approve_user"; // "approve_user" | "approve_admin" | "reject"
        std::string account_action = "keep"; // "keep" | "toggle_role" | "delete"
    };

    struct WebAdminState {
        bool running = false;
        bool managed_by_tui = false;
        std::string addr;
        std::string login_url;
        std::string admin_pair_url;
        std::string pairing_code;
        std::string qr_login;
        std::string qr_admin;
        int paired_devices_count = 0;
        bool allow_signup = true;
        std::string qr_mode = "login"; // "login" | "admin_pair"
        std::string status_message;
        std::vector<WebUserEntry> users;
    };

    struct TemplateOption {
        std::string id;
        std::string name;
    };

    struct Draft {
        std::string scope = "chat";
        std::vector<TemplateOption> templates;
        std::string session_name;
        std::string template_id;
        std::string preset;
        std::string provider;
        std::vector<std::string> provider_options;
        std::vector<std::string> provider_labels;
        std::vector<std::string> provider_models;
        bool provider_is_local = false;
        int context_window = 32768;
        bool context_window_set = false;
        int context_window_default = 32768;
        std::string model;
        std::string model_default;
        double temperature = 0.7;
        bool temperature_set = false;
        double temperature_default = 0.7;
        int max_tokens = 0;
        bool max_tokens_set = false;
        int max_tokens_default = 4096;
        int max_steps = 25;
        std::string chain_of_thought = "off";
        int thought_max_chars = 0;
        std::string system_prompt_extra;
        std::string presentation = "markdown";
        std::string turn_metrics_preset = "dev";
        std::string tool_labels_locale = "en";
        struct MCPToolEntry {
            std::string server;
            std::string name;
            std::string description;
        };
        std::vector<std::string> mcp_available;
        std::vector<std::string> mcp_enabled;
        std::vector<MCPToolEntry> mcp_tools;
        std::vector<std::string> mcp_tools_deny;
        std::vector<std::string> skills_available;
        std::vector<std::string> skills_allow;
        std::vector<std::string> skills_deny;
        std::vector<std::string> builtin_tools_available;
        std::vector<std::string> builtin_tools_deny;
        std::string stream_pacing;
        bool council_enabled = false;
        std::vector<std::string> council_actors;
        std::vector<std::string> packs_available;
        std::vector<int> packs_node_counts;
        std::vector<std::string> packs_allow;
        struct PermissionRule {
            std::string action;
            std::string resource;
            std::string effect = "ask";
        };
        std::vector<PermissionRule> permissions;
        struct RepoEntry {
            std::string name;
            std::string path;
            std::string description;
            std::string preset = "read_edit"; // "read_only" | "read_edit" | "full"
            bool enabled = true;
            bool is_git = false;
            bool exists = true;
            std::map<std::string, std::string> tools; // optional legacy overrides
        };
        std::vector<RepoEntry> repos;
        std::vector<std::string> repo_tools_available;
        bool decisions_enabled = true;
        bool memory_enabled = true;
        std::string project_default_provider;
        int project_max_steps = 25;
        std::string project_chain_of_thought = "off";
        // Explicit Project Settings overrides (empty / nullopt = inherit from Global Settings).
        std::string project_provider;
        std::string project_model;
        std::optional<double> project_temperature;
        std::optional<int> project_max_tokens;
        std::optional<int> project_context_window;
        std::optional<int> project_max_steps_override;
        std::optional<bool> project_decisions_enabled;
        std::optional<bool> project_memory_enabled;
        std::optional<bool> project_council_enabled;
        std::vector<std::string> project_council_actors;
        bool project_council_actors_set = false;
        std::string project_chain_of_thought_override;
        std::map<std::string, bool> project_mcp_policy;
        std::map<std::string, std::string> project_skills_policy;
        std::map<std::string, std::string> project_builtin_tool_policy;
        std::string project_instructions_path;
        bool model_catalog_known = false;
        bool model_catalog_temperature = false;
        int model_catalog_context = 0;
        int model_catalog_output = 0;
        std::string ui_theme = "dark";
        std::string ui_locale = "en";
        std::string ui_corners = "square";
        std::string context_bar_style = "subcell";
        std::string tool_call_density = "subtree";
        std::string file_diff_layout = "stacked";
        int activity_spacing_lines = 1;
        int message_spacing_lines = 1;
        bool activity_show_pipeline_title = true;
        bool tool_expand_show_parameters = true;
        bool tool_expand_show_result = true;
        std::string tool_expand_args_format = "pretty";
        std::string tool_expand_result_format = "text";
        bool turn_metrics_show_actions = true;
        bool code_block_wrap = true;
        std::string chat_width = "auto";
        bool reduce_motion = false;
        bool message_timestamps = true;
        std::string message_time_clock = "24h";
        bool sticky_user_message = true;
        bool user_message_fill_background = true;
        bool assistant_message_fill_background = true;
        std::string user_message_style = "messenger";
        std::string user_message_align = "auto";
        int user_message_max_width_pct = 80;
        std::string assistant_message_style = "messenger";
        std::string assistant_message_align = "auto";
        int assistant_message_max_width_pct = 80;
        int auto_compact_context_pct = 0;
        std::string key_open_theme_picker = "Ctrl+T";
        std::string keybinding_style = "standard";
        std::string vim_escape_sequence = "jk";
        std::string leader_key = "Space";
        bool stt_enabled = true;
        std::string stt_backend = "auto";
        std::string stt_driver;
        std::vector<std::string> stt_driver_options;
        std::vector<std::string> stt_driver_labels;
        std::vector<std::string> stt_model_options;
        std::string stt_drivers_error;
        std::string stt_active_backend;
        std::string stt_model;
        std::string stt_base_url;
        std::string stt_api_key_env;
        std::string stt_command;
        std::string stt_language = "auto";
        std::string stt_indicator_mode = "visual";
        std::string stt_quality;
        bool stt_trim_silence = false;
        float stt_silence_level = 0.f;
        std::string stt_capture_device = "default";
        int stt_sample_rate = 16000;
        bool tts_enabled = true;
        std::string tts_backend = "auto";
        std::string tts_driver;
        std::vector<std::string> tts_driver_options;
        std::vector<std::string> tts_driver_labels;
        std::vector<std::string> tts_model_options;
        std::vector<std::string> tts_voice_options;
        std::string tts_drivers_error;
        std::string tts_active_backend;
        std::string tts_model;
        std::string tts_voice;
        std::string tts_language = "auto";
        float tts_speed = 1.0f;
        std::string tts_base_url;
        std::string tts_api_key_env;
        std::string tts_command;
        bool call_enabled = true;
        bool call_voice_prompt = true;
        bool call_tool_chime = true;
        int call_silence_ms = 700;
        std::string call_barge_in = "auto";
        int call_echo_cooldown_ms = 550;
    };

    explicit SettingsModal(tuinator::Theme theme);

    void set_handle(uint64_t handle);
    void set_on_closed(std::function<void(bool applied)> callback);
    /// Live preview while editing (e.g. chat width) before Ctrl+S applies.
    void set_on_preview(std::function<void(const Draft&)> callback);
    void set_on_preview_baseline(std::function<void(const Draft&)> callback);
    void set_repo_dir_picker(std::function<std::optional<std::string>()> picker) {
        repo_dir_picker_ = std::move(picker);
    }
    struct FolderOption {
        std::string name;
        std::string path;
    };
    void set_workspace_folders_provider(std::function<std::vector<FolderOption>()> provider) {
        workspace_folders_provider_ = std::move(provider);
    }
    void set_instructions_editor_launcher(std::function<bool(const std::string&)> launcher) {
        instructions_editor_launcher_ = std::move(launcher);
    }
    void set_external_editor_launcher(std::function<bool(const std::string&, bool& mtime_changed)> launcher) {
        external_editor_launcher_ = std::move(launcher);
    }
    void set_on_sources_changed(std::function<void()> callback) {
        on_sources_changed_ = std::move(callback);
    }
    void set_on_artifacts_changed(std::function<void()> callback) {
        on_artifacts_changed_ = std::move(callback);
    }
    void set_artifacts_snapshot_for_test(const std::string& json);
    const taiji::artifacts_ui::ArtifactsSnapshot& artifacts_snapshot() const { return artifacts_; }
    void open_sources_add_for_project();
    void set_sources_snapshot_for_test(const std::string& json);
    const taiji::sources_ui::SourcesSnapshot& sources_snapshot() const { return sources_; }
    void expand_source_for_test(int index) {
        expanded_source_ = index;
        rebuild_rows();
        mark_dirty();
    }
    void expand_project_pack_for_test(int index) {
        expanded_project_pack_ = index;
        rebuild_rows();
        mark_dirty();
    }
    void expand_global_pack_for_test(int index) {
        expanded_global_pack_ = index;
        rebuild_rows();
        mark_dirty();
    }
    void toggle_global_pack_for_test(int index) {
        if (index >= 0 && index < static_cast<int>(sources_.global_packs.size())) {
            sources_.global_packs[static_cast<std::size_t>(index)].enabled =
                !sources_.global_packs[static_cast<std::size_t>(index)].enabled;
            rebuild_rows();
            mark_dirty();
        }
    }
    bool text_preview_overlay_open() const { return text_preview_overlay_.is_open(); }
    /// Theme swaps do not change row sizes. Width, locale, and message chrome do.
    static bool preview_needs_chat_layout(const Draft& applied, const Draft& next);
    void open();
    void open_surface(Surface surface);
    void set_surface(Surface surface);
    Surface surface() const { return surface_; }
    void open_theme_fuzzy();
    void close(bool applied);
    bool is_open() const { return open_; }
    void set_web_admin_state_for_test(const WebAdminState& state);
    void select_category_for_test(Category cat);
    void open_qr_overlay_for_test();
    void open_create_user_overlay_for_test();
    bool qr_overlay_open() const { return qr_overlay_open_; }
    bool create_user_overlay_open() const { return create_user_open_; }
    bool manage_user_overlay_open() const { return manage_user_open_; }
    bool instructions_overlay_open() const { return instructions_overlay_open_; }
    bool instructions_overlay_dirty() const { return instructions_dirty_; }
    void open_in_tui_editor_for_test(const std::string& path, const std::string& title,
                                     const std::string& reload_kind, const std::string& reload_id) {
        open_in_tui_editor(path, title, reload_kind, reload_id);
    }
    const WebAdminState& web_admin_state() const { return web_admin_; }
    const std::string& last_web_admin_action_for_test() const { return last_web_admin_action_; }
    bool look_preview_focused_for_test() const { return focus_preview_; }
    bool look_preview_enabled_for_test() const { return look_preview_enabled_; }
    int look_preview_selected_zone_index_for_test() const { return look_preview_zone_idx_; }
    const std::string& look_active_zone_filter_for_test() const { return look_zone_filter_; }
    tuinator::Rect look_preview_bounds_for_test() const;
    void select_look_setting_for_test(const std::string& enum_key);
    const Draft& draft_for_test() const { return draft_; }
    void set_draft_for_test(const Draft& draft) { draft_ = draft; rebuild_rows(); }
    std::string build_settings_json_for_test() const { return build_apply_json(); }
    static std::string build_apply_json_for_draft(const Draft& draft, bool chat_only = false);
    void persist_chat_ui_theme(const std::string& theme_id);
    void sync_pointer_from_screen(tuinator::Point root_point);
    /// Periodically refreshes live state (e.g. pending web profile requests) while open.
    void poll_live_updates();
    void apply_live_web_admin_json_for_test(const std::string& json);
    /// Rebuild row labels after ui_set_locale (live preview while settings are open).
    void refresh_translated_content();

    std::string_view widget_type_name() const override { return "SettingsModal"; }
    bool wants_full_screen() const override { return true; }
    bool captures_pointer() const override { return open_; }
    bool captures_keyboard() const override { return open_; }
    bool wants_hover() const override { return open_; }

    tuinator::Size preferred_size() const override;
    void layout(tuinator::Rect bounds) override;
    void paint(tuinator::PaintContext& ctx) const override;
    bool handle_event(const tuinator::Event& event) override;
    tuinator::Widget* hit_test(tuinator::Point point) override;
    tuinator::Widget* hit_test_focusable(tuinator::Point point) override;

    tuinator::Rect panel_bounds() const;

  private:
    struct PanelRect {
        int x = 0;
        int y = 0;
        int w = 0;
        int h = 0;
    };

    struct FuzzyOverlayLayout {
        int x = 0;
        int y = 0;
        int w = 0;
        int h = 0;
        int list_y = 0;
        int max_rows = 0;
    };

    struct ModelDetailOverlayLayout {
        int x = 0;
        int y = 0;
        int w = 0;
        int h = 0;
        int body_rows = 0;
    };

    struct Row {
        std::string label;
        enum class Kind {
            Section,
            Gap,
            ScopeToggle,
            Text,
            ProviderCycle,
            IntValue,
            FloatValue,
            EnumCycle,
            BoolToggle,
            MCPToggle,
            MCPToolToggle,
            BuiltinToolToggle,
            SkillAllowToggle,
            PackAllowToggle,
            PresetCombo,
            FixedValue,
            PercentBar,
            Action
        } kind = Kind::Text;
        std::string enum_key;
        std::vector<std::string> enum_values;
        int int_min = 0;
        int int_max = 9999;
        int mcp_index = -1;
        std::string mcp_tool_server;
        std::string mcp_tool_name;
        std::string builtin_tool_name;
        int skill_index = -1;
        int pack_index = -1;
        int permission_index = -1;
        int web_user_index = -1;
        int repo_index = -1;
        std::string repo_tool_name;
        int source_index = -1;
        int artifact_index = -1;
        int global_pack_index = -1;
        int pack_node_index = -1;
        bool pack_is_project = false;
    };

    void reload_from_backend();
    std::string build_apply_json() const;
    PanelRect panel_rect() const;
    tuinator::Point to_local(tuinator::Point point) const;
    void rebuild_rows();
    void localize_settings_row(Row& row);
    std::vector<Row> rows_for_category() const;
    int nav_width() const { return 18; }
    int key_col_width() const { return 24; }
    bool is_look_studio_category() const { return category_ == Category::Appearance; }
    bool is_look_studio_three_col() const {
        return open_ && category_ == Category::Appearance && look_preview_enabled_ && bounds_.height >= 24;
    }
    bool is_look_studio_narrow() const {
        return open_ && category_ == Category::Appearance;
    }
    int look_preview_height(const PanelRect& panel) const;
    int look_settings_pane_width(const PanelRect& panel) const;
    int content_right_x(const PanelRect& panel) const;
    int look_preview_x(const PanelRect& panel) const;
    int look_preview_w(const PanelRect& panel) const;
    bool hit_look_preview_toggle(tuinator::Point local) const;
    bool hit_look_filter_pill(tuinator::Point local) const;
    bool hit_look_preview_pane(tuinator::Point local) const;
    void jump_or_filter_look_zone(const std::string& zone_id, int setting_count);
    void clear_look_zone_filter();
    void preview_look_fuzzy_selection();
    void revert_look_fuzzy_selection();
    int category_count() const { return static_cast<int>(Category::Count); }
    int footer_sep_y(const PanelRect& panel) const { return panel.h - 4; }
    int footer_help_y(const PanelRect& panel) const { return panel.h - 3; }
    int footer_y(const PanelRect& panel) const { return panel.h - 2; }
    int content_row_start_y() const;
    bool any_child_overlay_open() const {
        return fuzzy_open_ || model_detail_open_ || qr_overlay_open_ || create_user_open_ || manage_user_open_ ||
               instructions_overlay_open_ || text_preview_overlay_.is_open();
    }

    struct NavItem {
        bool is_category = true;
        Category category = Category::General;
        int section_row_index = -1;
        std::string label;
        bool is_last_child = false;
    };
    std::vector<NavItem> build_nav_items() const;
    void move_nav_selection(int delta);
    bool hit_nav_item(tuinator::Point local, NavItem& out) const;
    bool hit_scope_toggle(tuinator::Point local) const;
    bool hit_surface_tab(tuinator::Point local, Surface& out) const;
    bool category_visible_on_surface(Category cat) const;
    std::string surface_title() const;
    void set_category(Category cat);
    void activate_row(int row, int direction = 1);
    void cycle_row_value(int row, int direction);
    /// -1 when the click is on the left ◂, +1 on the value or the right ▸.
    int arrow_cycle_direction(tuinator::Point local, int row) const;
    void commit_text_edit();
    void cancel_text_edit();
    bool row_is_interactive(int row) const;
    void move_selected_row(int delta);
    int content_visible_row_count() const;
    void sync_content_scroll();
    void update_percent_bar_from_local(tuinator::Point local, int row);
    int first_interactive_row() const;
    std::string category_title(Category cat, bool short_nav) const;
    std::string category_subtitle() const;
    std::string enum_option_display_label(const Row& row, const std::string& raw) const;
    std::string row_value_text(const Row& row) const;
    bool row_bool_toggle_on(const Row& row) const;
    std::string row_hint_text(const Row& row) const;
    std::string provider_display_id() const;
    std::string provider_display_label() const;
    std::string format_context_window(int tokens) const;
    /** UI label for a model id (e.g. strips Wuji `ollama/` storage prefix). */
    std::string model_display_text(const std::string& model) const;
    std::string current_model_id() const;
    void toggle_scope();
    enum class FuzzyPickerMode { Model, Provider, Theme, EnumOption, RepoAdd, SourceAdd };

    void open_model_fuzzy();
    void open_provider_fuzzy(bool project_scope);
    bool is_project_surface() const { return !chat_only_ && draft_.scope == "project"; }
    std::string project_effective_provider() const;
    bool row_is_project_overridden(const Row& row) const;
    void reset_project_row_override(int row);
    bool open_project_instructions_editor();
    void open_instructions_overlay();
    void open_in_tui_editor(const std::string& path, const std::string& title,
                            const std::string& reload_kind, const std::string& reload_id);
    std::string editor_active_path() const;
    void run_editor_reload_hook();
    void close_instructions_overlay(bool force);
    bool load_instructions_from_disk();
    bool save_instructions_to_disk();
    void launch_external_instructions_editor();
    void paint_instructions_overlay(tuinator::Canvas& canvas) const;
    bool handle_instructions_overlay_event(const tuinator::Event& event);
    std::string project_builtin_tool_effect(const std::string& tool) const;
    void cycle_project_builtin_tool_effect(const std::string& tool, int direction);
    void cycle_project_mcp_policy(const std::string& server, int direction);
    void cycle_project_skill_policy(const std::string& skill, int direction);
    void open_enum_fuzzy(int row);
    void open_repo_add_fuzzy();
    void rebuild_repo_add_entries();
    bool complete_repo_add_path_tab();
    void reload_sources_from_backend();
    void reload_artifacts_from_backend();
    void open_source_add_fuzzy();
    void rebuild_source_add_entries();
    bool complete_source_add_path_tab();
    void persist_global_packs_opt_in();
    bool enum_option_index_and_count(const Row& row, int& out_index, int& out_count) const;
    bool numeric_at_min(const Row& row) const;
    bool numeric_at_max(const Row& row) const;
    void begin_keybind_record(int row);
    void apply_keybind_record_key(const tuinator::KeyPress& key);
    void clear_keybind_row(int row);
    void begin_value_edit(int row, const std::string& initial_buffer = "", bool replace_buffer = false);
    void apply_draft_to_backend();
    void preview_theme_fuzzy_selection();
    void cycle_provider_row(int row, int direction);
    void rebuild_fuzzy_filter();
    FuzzyOverlayLayout fuzzy_overlay_layout(const PanelRect& panel) const;
    ModelDetailOverlayLayout model_detail_overlay_layout(const PanelRect& panel) const;
    bool fuzzy_overlay_panel_point(tuinator::Point local, const PanelRect& panel, int& panel_x, int& panel_y) const;
    void paint_fuzzy_overlay(tuinator::Canvas& clipped, const PanelRect& panel) const;
    bool handle_fuzzy_event(const tuinator::Event& event);
    std::string skill_state(const std::string& name) const;
    void cycle_skill_state(const std::string& name);
    bool pack_enabled(const std::string& name) const;
    void toggle_pack_enabled(const std::string& name);
    bool mcp_server_expanded(const std::string& server) const;
    bool mcp_server_has_tools(const std::string& server) const;
    void toggle_mcp_server_expanded(const std::string& server);
    bool mcp_tool_denied(const std::string& server, const std::string& tool) const;
    void toggle_mcp_tool_denied(const std::string& server, const std::string& tool);
    std::string mcp_tool_description(const std::string& server, const std::string& tool) const;
    bool builtin_tool_denied(const std::string& tool) const;
    void toggle_builtin_tool_denied(const std::string& tool);
    void paint_content_row(tuinator::Canvas& clipped, const Row& row, int y, int content_x, int value_x, int value_w,
                           bool selected) const;
    void paint_frame(tuinator::Canvas& clipped, const PanelRect& panel) const;
    bool hit_nav(tuinator::Point local, Category& cat) const;
    bool hit_content_row(tuinator::Point local, int& row) const;
    bool hit_content_row_for_hint(tuinator::Point local, int& row) const;
    bool content_row_click_on_value(tuinator::Point local) const;
    bool hit_footer(tuinator::Point local, bool& apply) const;
    static void json_escape_append(std::string& out, const std::string& value);
    void note_dirty();
    bool is_dirty() const;
    void capture_saved_snapshot();

    tuinator::Theme theme_;
    bool chat_only_ = true;
    uint64_t handle_ = 0;
    std::function<void(bool applied)> on_closed_;
    std::function<void(const Draft&)> on_preview_;
    std::function<void(const Draft&)> on_preview_baseline_;
    std::function<std::optional<std::string>()> repo_dir_picker_;
    std::function<std::vector<FolderOption>()> workspace_folders_provider_;
    std::function<bool(const std::string&)> instructions_editor_launcher_;
    std::function<bool(const std::string&, bool& mtime_changed)> external_editor_launcher_;
    int expanded_repo_ = -1;
    int confirm_remove_repo_ = -1;
    taiji::sources_ui::SourcesSnapshot sources_;
    int expanded_source_ = -1;
    int confirm_remove_source_ = -1;
    int source_action_index_ = 0;
    taiji::artifacts_ui::ArtifactsSnapshot artifacts_;
    int expanded_artifact_ = -1;
    int confirm_remove_artifact_ = -1;
    int artifact_action_index_ = 0;
    int expanded_project_pack_ = -1;
    int expanded_global_pack_ = -1;
    taiji::ui::TextPreviewOverlay text_preview_overlay_;
    std::function<void()> on_sources_changed_;
    std::function<void()> on_artifacts_changed_;
    bool is_artifact_promoted(const taiji::artifacts_ui::ArtifactItem& art) const;
    std::vector<std::string> artifact_action_labels(int artifact_index) const;
    std::vector<std::string> source_action_labels(int source_index) const;
    void run_artifact_action(int artifact_index, int slot_index);
    void run_source_action(int source_index, int slot_index);
    void open_text_preview_for_source(int source_index);
    void open_text_preview_for_artifact(int artifact_index);
    void promote_artifact_from_settings(int artifact_index);
    void open_text_preview_for_pack_node(bool is_project, int pack_index, int node_index);
    void edit_pack_node_in_editor(bool is_project, int pack_index, int node_index);
    void edit_from_text_preview(const taiji::ui::TextPreviewData& data);
    void init_text_preview_overlay_callback();
    bool confirm_discard_ = false;
    bool open_ = false;
    Surface surface_ = Surface::Personal;
    Category category_ = Category::General;
    bool focus_nav_ = true;
    bool focus_preview_ = false;
    bool look_preview_enabled_ = false;
    int look_preview_zone_idx_ = 0;
    int look_preview_scroll_ = 0;
    int look_preview_hover_zone_id_ = -1; // settings_look::PreviewZone cast to int, -1 = none
    bool look_narrow_preview_open_ = false;
    std::string look_zone_filter_;
    mutable std::vector<int> look_zone_rect_starts_;
    mutable std::vector<int> look_zone_rect_ends_;
    mutable std::vector<int> look_zone_rect_ids_;
    bool look_popup_has_revert_ = false;
    Draft look_popup_revert_draft_{};
    int nav_selected_section_row_ = -1;
    int nav_expanded_category_ = -1;
    int selected_row_ = 0;
    int content_scroll_ = 0;
    bool editing_text_ = false;
    int text_edit_row_ = -1;
    std::string text_edit_buffer_;
    std::string text_edit_target_;
    std::string inline_error_;
    bool recording_keybind_ = false;
    std::string recording_keybind_target_;
    Draft draft_;
    std::vector<Row> rows_;
    std::vector<std::string> mcp_expanded_servers_;
    std::string saved_snapshot_;
    bool dirty_ = false;

    struct FuzzyEntry {
        std::string provider_id;
        std::string model;
        std::string line;
        std::string meta;
        bool is_header = false;
        bool is_active = false;
    };
    void apply_fuzzy_pick(const FuzzyEntry& pick);
    void sync_fuzzy_list_scroll(int max_visible_rows);
    void sync_fuzzy_viewport_to_cursor();
    bool fuzzy_models_match(const std::string& a, const std::string& b) const;
    void refresh_model_catalog_hints();
    bool model_setting_show_temperature() const;
    bool model_setting_show_max_tokens() const;
    bool model_setting_show_context_limit() const;
    bool model_context_limit_fixed() const;
    void sync_context_from_catalog();
    std::string stt_driver_display() const;
    std::string tts_driver_display() const;
    std::string model_value_with_thinking(const std::string& model) const;
    void open_model_detail(const std::string& model_id);
    void paint_model_detail_overlay(tuinator::Canvas& clipped, const PanelRect& panel) const;
    bool handle_model_detail_event(const tuinator::Event& event);
    bool hit_model_row_help(tuinator::Point local) const;
    void reload_web_admin_state();
    void parse_web_admin_state_json(const std::string& json);
    void run_web_admin_action(const std::string& payload_json, const std::string& ok_message);
    void toggle_web_lan_server();
    void cycle_web_user_action(int row, int direction);
    void execute_web_user_action(int row);
    void paint_qr_overlay(tuinator::Canvas& canvas) const;
    bool handle_qr_overlay_event(const tuinator::Event& event);
    void open_create_user_overlay();
    void close_create_user_overlay();
    void submit_create_user_overlay();
    void paint_create_user_overlay(tuinator::Canvas& canvas) const;
    bool handle_create_user_overlay_event(const tuinator::Event& event);
    void open_manage_user_overlay(int web_user_index);
    void close_manage_user_overlay();
    void submit_manage_user_overlay();
    void delete_from_manage_user_overlay();
    void paint_manage_user_overlay(tuinator::Canvas& canvas) const;
    bool handle_manage_user_overlay_event(const tuinator::Event& event);
    bool web_admin_test_override_ = false;
    WebAdminState web_admin_;
    std::string last_web_admin_json_;
    std::chrono::steady_clock::time_point last_web_admin_poll_{};
    std::string last_web_admin_action_;
    bool web_pending_expanded_ = false;
    bool web_accounts_expanded_ = false;
    bool qr_overlay_open_ = false;
    bool create_user_open_ = false;
    int create_user_field_ = 0; // 0: username, 1: password, 2: confirm, 3: role, 4: Cancel, 5: Create
    std::string create_user_username_;
    std::string create_user_password_;
    std::string create_user_password_confirm_;
    std::string create_user_role_ = "user";
    std::string create_user_error_;
    bool manage_user_open_ = false;
    bool manage_user_confirm_delete_ = false;
    bool instructions_overlay_open_ = false;
    std::string editor_overlay_path_;
    std::string editor_overlay_title_;
    std::string editor_overlay_reload_kind_;
    std::string editor_overlay_reload_id_;
    bool instructions_dirty_ = false;
    bool instructions_confirm_discard_ = false;
    bool instructions_file_exists_ = false;
    std::vector<std::string> instructions_lines_{""};
    int instructions_cursor_line_ = 0;
    std::size_t instructions_cursor_col_ = 0;
    int instructions_scroll_ = 0;
    int project_instructions_action_ = 0; // 0: View/Edit, 1: Open in Editor
    std::string instructions_status_;
    bool instructions_status_error_ = false;
    int manage_user_field_ = 0; // 0: username, 1: password (opt), 2: confirm, 3: role, 4: Delete, 5: Cancel, 6: Save
    std::string manage_user_id_;
    std::string manage_user_orig_username_;
    std::string manage_user_username_;
    std::string manage_user_password_;
    std::string manage_user_password_confirm_;
    std::string manage_user_role_ = "user";
    std::string manage_user_error_;
    bool fuzzy_open_ = false;
    FuzzyPickerMode fuzzy_picker_mode_ = FuzzyPickerMode::Model;
    std::string fuzzy_theme_revert_id_;
    std::string fuzzy_title_;
    int fuzzy_target_row_ = -1;
    std::string fuzzy_target_enum_key_;
    bool fuzzy_show_filter_ = false;
    bool fuzzy_provider_project_ = false;
    bool fuzzy_model_project_ = false;
    std::vector<FuzzyEntry> fuzzy_entries_;
    std::vector<int> fuzzy_filtered_;
    std::string fuzzy_query_;
    int fuzzy_cursor_ = 0;
    int fuzzy_list_scroll_ = 0;
    mutable std::string cached_thinking_model_;
    mutable std::string cached_thinking_mode_;
    bool model_detail_open_ = false;
    std::vector<std::string> model_detail_lines_;
    int model_detail_scroll_ = 0;
    int percent_bar_drag_row_ = -1;
    int hover_row_ = -1;
    bool pointer_valid_ = false;
    tuinator::Point pointer_local_{0, 0};
};

bool settings_parse_draft(const std::string& json, SettingsModal::Draft& out);
/// Fixed-width cycle control. Arrows stay put when the value text changes length.
int settings_cycle_slot_width(int value_w);
int settings_cycle_right_arrow_x(int slot_w);
/// Click x within that slot. Left arrow is -1, the value and right arrow are +1.
int settings_cycle_arrow_direction(int x_in_value, int slot_w);

struct ProviderModelPick {
    std::string id;
    std::string name;
};
std::vector<ProviderModelPick> parse_taiji_provider_models_response(const std::string& json);
std::vector<std::string> parse_taiji_model_detail_lines(const std::string& json);
void apply_model_catalog_json(const std::string& json, SettingsModal::Draft& out);
bool settings_json_has_error(const std::string& json);
