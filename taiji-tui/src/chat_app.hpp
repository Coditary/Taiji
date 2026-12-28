#pragma once

#include "activity_log.hpp"
#include "assistant_markdown.hpp"
#include "chat_input_bar.hpp"
#include "chat_input.hpp"
#include "message_composer.hpp"
#include "question_composer.hpp"
#include "chat_message.hpp"
#include "left_label.hpp"
#include "queue_status_bar.hpp"
#include "left_anchored_split.hpp"
#include "right_anchored_split.hpp"
#include "session_context_menu.hpp"
#include "session_sidebar.hpp"
#include "search_modal.hpp"
#include "chat_empty_state.hpp"
#include "chat_middle_pane.hpp"
#include "chat_session_header.hpp"
#include "artifacts_json.hpp"
#include "context_panel.hpp"
#include "graph_panel.hpp"
#include "mcp_server_list.hpp"
#include "session_todo_panel.hpp"
#include "settings_modal.hpp"
#include "sidebar_footer.hpp"
#include "sidebar_capabilities_section.hpp"
#include "sidebar_kv_row.hpp"
#include "sidebar_section_list.hpp"
#include "sources_json.hpp"
#include "status_footer.hpp"
#include "text_preview_overlay.hpp"
#include "thinking_indicator.hpp"
#include "turn_metrics_note.hpp"
#include "ui_error.hpp"
#include "user_turn_actions_note.hpp"
#include "ui_message_time.hpp"
#include "ui_navigation.hpp"

#include <tuinator/tuinator.hpp>


#include <atomic>
#include <chrono>
#include <cstdint>
#include <deque>
#include <mutex>
#include <optional>
#include <string>
#include <unordered_map>
#include <thread>
#include <vector>

class SpeechMicButton;
class ComposerImageModal;
class NewProjectModal;
class SkillsModal;

class ChatApp {
  public:
    explicit ChatApp(tuinator::Application& app);
    ~ChatApp();

    void toggle_left_sidebar();
    void toggle_right_sidebar();
    void set_left_sidebar_collapsed(bool collapsed);
    void set_right_sidebar_collapsed(bool collapsed);
    bool left_sidebar_collapsed() const;
    bool right_sidebar_collapsed() const;
    void set_root();
    void poll_updates();
    void apply_agent_event_for_test(const char* event_json);
    void apply_switched_session_settings_for_test(const std::string& settings_json);
    void apply_restored_permission_for_test(const std::string& request_id, const std::string& action,
                                            const std::string& resource = "", const std::string& target = "",
                                            const std::string& created_at = "");
    void set_worker_busy_for_test(bool busy);
    void set_runtime_ready_for_test(bool ready);
    void submit_message_for_test(const std::string& text);
    bool quit_requested_for_test() const { return quit_requested_; }
    const std::string& footer_status_for_test() const { return last_footer_status_; }
    void pump_worker_for_test() { pump_worker(); }
    std::vector<std::string> queued_items_for_test() const;
    std::size_t turn_count_for_test() const;
    void drop_queued_at_for_test(std::size_t queue_index) { drop_queued_at(queue_index); }
    void clear_all_queued_for_test() { clear_all_queued(); }
    bool is_compact_live_divider_visible_for_test() const;
    int chat_log_bottom_y_for_test() const;
    int compact_live_divider_y_for_test() const;
    int chat_scroll_content_gap_for_test() const;
    void start_compact_placeholder_for_test(int64_t backdate_ms = 0);
    void advance_compact_clock_for_test(int64_t delta_ms);
    void set_sidebar_session_for_test(const std::string& session_id, const std::string& name, bool generating);
    void refresh_shell_strings_for_test() { refresh_shell_strings(); }
    void set_agent_transcript_for_test(std::string id, std::string text);
    void set_agent_transcript_view_for_test(std::string id, std::string view_json);
    void set_agent_sidebar_for_test(std::string id, std::string json);
    void apply_repos_sidebar_from_settings_json_for_test(const std::string& settings_json) {
        apply_repos_sidebar_from_settings_json(settings_json);
    }
    void apply_sources_sidebar_from_json_for_test(const std::string& sources_json) {
        apply_sources_sidebar_from_json(sources_json);
    }
    void toggle_sidebar_source_for_test(int index) { toggle_sidebar_source(index); }
    void cycle_sidebar_source_mode_for_test(int index, int delta) { cycle_sidebar_source_mode(index, delta); }
    void apply_artifacts_sidebar_from_json_for_test(const std::string& artifacts_json) {
        apply_artifacts_sidebar_from_json(artifacts_json);
    }
    void toggle_sidebar_artifact_expand_for_test(int index) { toggle_sidebar_artifact_expand(index); }
    void activate_sidebar_artifact_for_test(int index) { activate_sidebar_artifact(index); }
    void promote_sidebar_artifact_for_test(int index) { promote_sidebar_artifact(index); }
    void remove_sidebar_artifact_for_test(int index) { remove_sidebar_artifact(index); }
    bool artifact_preview_overlay_open_for_test() const { return artifact_preview_overlay_.is_open(); }
    void set_external_opener_for_test(std::function<bool(const std::string&)> fn) {
        external_opener_for_test_ = std::move(fn);
    }
    void set_artifact_preview_loader_for_test(std::function<taiji::ui::TextPreviewData(const std::string&)> fn) {
        artifact_preview_loader_for_test_ = std::move(fn);
    }
    void apply_tools_sidebar_data_for_test(const std::vector<std::string>& available_tools) {
        apply_tools_sidebar_data(available_tools, {});
    }
    void select_sidebar_agent_for_test(int index);
    void open_agent_view_for_test(const std::string& id);
    void close_agent_view_for_test();
    void append_local_reply_for_test(const std::string& user, const std::string& assistant) {
        append_local_reply(user, assistant);
    }
    void switch_to_session_for_test(const std::string& project_root, const std::string& session_id) {
        switch_to_session(project_root, session_id);
    }
    std::string current_session_id_for_test() const { return current_session_id(); }
    void set_turn_metrics_for_test(std::size_t index, std::string model, std::string thinking_level,
                                   int64_t total_duration_ms, int output_tokens);
    bool agent_transcript_open() const;
    bool viewed_agent_is_interactive() const { return viewed_agent_interactive_; }
    std::string agent_transcript_title() const;
    std::string agent_transcript_body() const;

  private:
    enum class TurnStatus { Queued, Running, Done, Cancelled };

    struct TurnMetrics {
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
        std::string provider;
        std::string model;
        std::string thinking_level;
    };

    struct ChatTurn {
        std::string user;
        std::string user_kind;
        std::string compact_label;
        bool has_compact_stats = false;
        int64_t compact_tokens_before = 0;
        int64_t compact_tokens_after = 0;
        int64_t compact_duration_ms = 0;
        std::string user_sent_at;
        std::string user_time_label;
        std::string assistant_preamble;
        std::string assistant;
        std::string assistant_author_label;
        std::vector<std::string> versions;
        std::size_t active_version = 0;
        TurnStatus status = TurnStatus::Queued;
        std::string terminal_note;
        UiErrorSeverity terminal_severity = UiErrorSeverity::Info;
        std::string terminal_raw_error;
        bool terminal_details_expanded = false;
        TurnMetrics metrics;
    };

    struct TurnView {
        tuinator::VBox* block = nullptr;
        ChatMessage* user = nullptr;
        ThinkingIndicator* thinking = nullptr;
        AssistantMarkdown* assistant_lead = nullptr;
        ActivityLog* activity = nullptr;
        AssistantMarkdown* assistant = nullptr;
        TurnMetricsNote* metrics = nullptr;
        UserTurnActionsNote* user_actions = nullptr;
    };

    struct ToolEventUpdate {
        enum class Kind { ToolCall, Observation, ThinkDelta, ThoughtStart, Thought } kind = Kind::ToolCall;
        std::size_t turn_index = 0;
        std::string tool_name;
        std::string args;
        std::string text;
        std::string diff;
        bool is_mcp = false;
        bool is_skill = false;
        bool is_manual = false;
        bool is_decision = false;
        bool is_ask_user = false;
        std::string skill_name;
        std::string decision_driver;
        std::string subagent_id;
        std::string mcp_server;
        int64_t duration_ms = -1;
    };

    struct TerminalUpdate {
        enum class Kind { Done, Error } kind;
        std::size_t turn_index = 0;
        std::string text;
        std::string answer;
    };

    struct QuestionPromptUpdate {
        std::string request_id;
        std::string subagent_id;
        std::vector<QuestionComposer::QuestionInfo> questions;
    };

    void submit_message(const std::string& text);
    void append_local_reply(const std::string& user, const std::string& assistant);
    void handle_skills_command(const std::string& args = "");
    void open_skills_modal(const std::string& info_skill = "");
    void refresh_skills_modal();
    void handle_skills_reload_command();
    void handle_decisions_command();
    void handle_compact_command(const std::string& focus = "");
    void handle_new_command(const std::string& title = "");
    void handle_fork_command(const std::string& name = "");
    void enqueue_message(const std::string& text);
    void pump_worker();
    void run_job(std::size_t turn_index, const std::string& goal);
    void append_assistant_delta(std::size_t turn_index, const std::string& delta);
    void set_footer_status(const std::string& text);
    void refresh_queue_ui(bool force = false);
    void sync_queue_junctions();
    void drop_front_queued();
    void drop_queued_at(std::size_t queue_index);
    void clear_all_queued();
    void pop_queued_to_input(std::size_t queue_index);
    void cancel_edit_queue();
    void send_queued_now(std::size_t queue_index);
    void promote_front_queued();
    void redo_turn(std::size_t turn_index);
    void branch_turn(std::size_t turn_index, const std::string& custom_name = "");
    void copy_turn_response(std::size_t turn_index);
    void speak_turn_response(std::size_t turn_index);
    void sync_tts_speaking_indicators();
    void copy_turn_user(std::size_t turn_index);
    void begin_edit_turn(std::size_t turn_index);
    void cancel_edit_turn();
    void toggle_turn_error_details(std::size_t turn_index);
    bool toggle_last_error_details();
    void refresh_user_edit_highlights();
    void step_turn_version(std::size_t turn_index, int delta);
    void start_regenerate(std::size_t turn_index, const std::string* override_user = nullptr);
    void truncate_turns_after(std::size_t turn_index);
    void ensure_turn_widgets(std::size_t count);
    void sync_turn_view(std::size_t index, const ChatTurn& turn, bool worker_busy, bool has_active_turn,
                        std::size_t active_turn);
    void refresh_turn_view(std::size_t index);
    void refresh_chat_log();
    void refresh_active_turn_stream();
    void request_chat_layout_refresh();
    void flush_chat_layout(bool scroll_to_bottom = false);
    void sync_prompt_and_chat_layout();
    void update_chat_wrap_widths(int panel_width_override = 0);
    int expected_main_column_width() const;
    void tick_ui_animations();
    void update_turn_action_hovers();
    bool ui_needs_animation_frame() const;
    void sync_scroll_follow();
    void scroll_chat_to_bottom(bool force = false);
    void focus_input();
    void show_question_prompt(const QuestionPromptUpdate& prompt);
    void hide_question_prompt();
    void apply_restored_permission_prompt(QuestionPromptUpdate prompt);
    void restore_pending_permission_from_backend();
    bool has_pending_question_for_agent(const std::string& id) const;
    void submit_question_answers(const std::string& request_id, std::vector<std::vector<std::string>> answers);
    void reject_question_prompt(const std::string& request_id);
    void sync_workspace_layout();
    bool apply_pending_updates();
    bool tick_natural_stream_pacing(int interval_ms);
    void flush_stream_typing_backlog();
    void on_job_finished(std::size_t turn_index, bool ok, const std::string& error, const std::string& answer);
    void refresh_session_sidebar();
    void refresh_template_chrome_from_settings(const std::string& settings_json);
    void refresh_actor_state_sidebar(const std::string& settings_json);
    void publish_agent_state(const std::string& settings_json);
    void select_sidebar_agent(int index);
    void show_agent_transcript(int index);
    void open_agent_view(const std::string& id);
    void close_agent_transcript();
    void close_agent_transcript_for_session_switch();
    std::string active_sidebar_agent_id() const;
    bool is_sidebar_root_agent() const;
    std::string fetch_agent_sidebar_json(const std::string& id) const;
    void refresh_all_agent_sidebar_panels();
    void apply_agent_sidebar_snapshot(const std::string& id, const std::string& json);
    void apply_tools_sidebar_data(const std::vector<std::string>& available_tools,
                                  const std::unordered_map<std::string, int>& counts);
    void apply_repos_sidebar_from_settings_json(const std::string& settings_json);
    void apply_sources_sidebar_from_json(const std::string& sources_json);
    void refresh_sources_sidebar();
    void rebuild_sources_sidebar_view();
    void toggle_sidebar_source(int index);
    void cycle_sidebar_source_mode(int index, int delta);
    void toggle_sidebar_source_expand(int index);
    void open_settings_sources_add(const std::string& project_root);
    void apply_artifacts_sidebar_from_json(const std::string& artifacts_json);
    void refresh_artifacts_sidebar();
    void rebuild_artifacts_sidebar_view();
    void toggle_sidebar_artifact_expand(int index);
    void activate_sidebar_artifact(int index);
    void open_sidebar_artifact_external(int index);
    void promote_sidebar_artifact(int index);
    void promote_artifact_by_id(const std::string& id);
    void remove_sidebar_artifact(int index);
    bool handle_sidebar_artifact_key(int index, const tuinator::KeyPress& key);
    bool is_root_agent_id(const std::string& id) const;
    bool is_viewing_subagent() const { return !viewed_agent_id_.empty(); }
    bool agent_can_accept_user_input(const std::string& id) const;
    void submit_subagent_message(const std::string& agent_id, const std::string& text);
    static void on_subagent_delta(const char* delta, void* user_data);
    static void on_subagent_done(int ok, const char* error, const char* answer, void* user_data);
    std::string transcript_for_agent(const std::string& id) const;
    std::string visible_chat_transcript(const std::string& id) const;
    void refresh_viewed_agent_chrome();
    void sync_composer_agent_label();
    void note_subagent(const std::string& id, const std::string& status, const std::string& parent_id = "");
    std::size_t ensure_live_subagent_turn(const std::string& id, const std::string& prompt = "");
    void route_subagent_tool_event(const ToolEventUpdate& update);
    void start_subagent_turn(const std::string& agent_id, const std::string& text);
    void record_agent_message(const std::string& from, const std::string& to, const std::string& text,
                              bool expect_reply = false, bool is_reply = false);
    void update_agent_live_status(const std::string& id, const std::string& kind, const std::string& text);
    void refresh_parent_waiting_state(const std::string& parent_id);
    void show_actor_state_for_settings(const std::string& settings_json);
    void refresh_actor_state_from_backend();
    void refresh_session_nav();
    void switch_to_session(const std::string& project_root, const std::string& session_id);
    std::string current_session_id() const;
    bool is_worker_session_visible() const;
    void detach_worker_from_view(const std::string& project_root);
    bool try_reattach_worker_for_session(const std::string& session_id);
    void apply_turns_to_chat_ui();
    void delete_session(const std::string& project_root, const std::string& session_id);
    void delete_project(const std::string& project_root);
    void show_session_context_menu(const tuinator::Point& position, const std::string& project_root,
                                   const std::string& session_id);
    void create_new_session(const std::string& project_root = "");
    bool session_is_draft() const;
    std::string current_session_name() const;
    std::string normalize_project_root(const std::string& project_root) const;
    void stash_new_session_composer_draft();
    void apply_composer_after_session_nav(const std::string& project_root);
    void prompt_add_workspace_folder();
    void prompt_add_project_repo(const std::string& project_root);
    std::optional<std::string> pick_repo_directory();
    void prompt_create_project();
    void create_standalone_project(const std::string& name);
    void open_workspace_folder(const std::string& path);
    void reload_turns_from_backend(bool preserve_queued = false);
    void clear_turn_view(std::size_t index);
    void refresh_context_sidebar();
    void refresh_graph_sidebar();
    void graph_goto_successor(std::size_t index);
    bool try_graph_hotkey(const tuinator::KeyPress& key);
    void apply_composer_session_prefs(const MessageComposer& composer);
    MessageComposerHostContext build_message_composer_context() const;
    void refresh_chat_header();
    void sync_empty_state();
    void trigger_empty_quick_action(int index);
    void refresh_status_footer();
    void refresh_input_model_info();
    void sync_thinking_level();
    void open_model_picker();
    void open_thinking_picker();
    void handle_model_command(const std::string& ref);
    void handle_provider_command(const std::string& id);
    void handle_think_command(const std::string& level);
    void refresh_slash_completion_catalog() const;
    bool apply_chat_provider_model(const std::string& provider_id, const std::string& model);
    bool ensure_active_session();
    void bind_slash_model_think_commands();
    std::vector<SlashCommandArgOption> model_slash_arg_options();
    std::vector<SlashCommandArgOption> provider_slash_arg_options();
    std::vector<SlashCommandArgOption> think_slash_arg_options();
    void refresh_mcp_sidebar();
    void refresh_tools_sidebar();
    void refresh_repos_sidebar();
    void rebuild_repos_sidebar_view();
    bool is_tool_allowed_by_repos(const std::string& tool_name) const;
    void toggle_sidebar_repo(int index);
    void cycle_sidebar_repo_preset(int index, int delta);
    void toggle_sidebar_repo_expand(int index);
    void persist_sidebar_repos();
    void cycle_tool_permission(int index, int delta);
    void refresh_skills_sidebar();
    void refresh_decisions_sidebar();
    void refresh_agents_sidebar(const std::string& settings_json);
    void apply_sidebar_section_labels();
    void refresh_todos_sidebar();
    void sync_activity_handles();
    void open_settings_modal();
    void open_settings_surface(SettingsModal::Surface surface);
    void open_search_modal();
    void refresh_appearance_prefs();
    void apply_chat_spacing_prefs();
    void apply_navigation_prefs(const std::string& keybinding_style, const std::string& vim_escape_sequence,
                                const std::string& leader_key);
    void sync_navigation_chrome();
    void sync_vim_composer_intercept();
    void focus_pane(UiFocusPane pane);
    void enter_insert_mode();
    void enter_normal_mode();
    bool prompt_allows_quick_actions() const;
    bool handle_global_keypress(const tuinator::KeyPress& key);
    bool handle_vim_escape_sequence(const tuinator::KeyPress& key);
    bool composer_blocks_vim_escape() const;
    void toggle_settings_modal();
    void refresh_shell_strings();
    void apply_message_time_prefs(bool enabled, const std::string& clock_pref);
    void apply_sticky_user_message_pref(bool enabled);
    const ChatMessage* resolve_sticky_user_message() const;
    const ChatMessage* sticky_user_message_candidate() const;
    int user_message_content_y(const ChatMessage& user) const;
    int widget_content_y(const tuinator::Widget& widget) const;
    std::string user_time_label_for_turn(const ChatTurn& turn) const;
    std::string template_avatar_;
    std::string template_display_name_;
    std::string template_theme_color_;

    std::string assistant_author_label() const;
    std::string assistant_author_label_for_turn(const ChatTurn& turn) const;
    void build_turn_metrics_display(const ChatTurn& turn, bool show_actions, std::size_t version_count,
                                    std::string& out_note, std::string& out_agent, std::string& out_model) const;
    void note_chat_model_label(const std::string& next);
    void apply_assistant_author_labels(TurnView& view, const ChatTurn& turn) const;
    void refresh_user_time_labels_on_screen();
    void refresh_user_message_chrome();
    void refresh_speech_input_prefs();
    void toggle_speech_input();
    void cancel_speech_input();
    void toggle_call_mode();
    void stop_call_mode();
    void toggle_call_mute();
    void force_send_call_utterance();
    void sync_call_bar_ui();
    void apply_ui_theme(const std::string& theme_id);
    void load_startup_state();
    void fetch_model_card_if_pending();
    void poll_background_init();
    void poll_runtime_ready();
    void poll_mcp_after_ready();
    void apply_bootstrap_handle(uint64_t handle, const std::string& error);
    void apply_runtime_ready();

    static void on_delta(const char* delta, void* user_data);
    static void on_done(int ok, const char* error, const char* answer, void* user_data);
    static void on_event(const char* event_json, void* user_data);
    static bool parse_tool_event(const std::string& json, std::size_t turn_index, ToolEventUpdate& update);
    void apply_tool_event(const ToolEventUpdate& update, bool update_live_agent_status = true);

    tuinator::Application& app_;
    bool quit_requested_ = false;
    tuinator::Theme theme_;
    int chat_max_width_cols_ = 0;
    bool message_timestamps_enabled_ = true;
    bool sticky_user_message_enabled_ = true;
    std::string key_open_theme_picker_ = "Ctrl+T";
    bool vim_modal_enabled_ = false;
    UiInputMode input_mode_ = UiInputMode::Insert;
    UiFocusPane focus_pane_ = UiFocusPane::Prompt;
    std::string vim_escape_sequence_ = "jk";
    std::string vim_escape_prefix_;
    std::string leader_key_ = "Space";
    std::string current_ui_theme_ = "dark";
    int last_chat_scroll_y_ = -1;
    MessageTimeClock message_time_clock_ = MessageTimeClock::Hour24;
    tuinator::Style thinking_style_;
    tuinator::Style input_style_;
    tuinator::Style input_focused_style_;

    tuinator::VBox* chat_scroll_content_ = nullptr;
    tuinator::VBox* chat_log_ = nullptr;
    ChatMessage* compact_live_divider_ = nullptr;
    std::string chat_model_label_;
    std::string chat_thinking_mode_;
    std::string model_card_model_;
    bool model_card_pending_ = false;
    bool model_card_poll_seen_ = false;
    std::string thinking_choice_;
    std::string thinking_choice_model_;
    tuinator::ScrollView* chat_scroll_ = nullptr;
    tuinator::Widget* main_column_ = nullptr;
    LeftAnchoredSplit* outer_split_ = nullptr;
    RightAnchoredSplit* chat_split_ = nullptr;
    SessionSidebar* session_nav_ = nullptr;
    SessionContextMenu* session_context_menu_ = nullptr;
    SettingsModal* settings_modal_ = nullptr;
    SearchModal* search_modal_ = nullptr;
    SkillsModal* skills_modal_ = nullptr;
    std::optional<SettingsModal::Draft> preview_layout_baseline_;
    ComposerImageModal* image_preview_modal_ = nullptr;
    NewProjectModal* new_project_modal_ = nullptr;
    int last_terminal_width_ = 0;
    int last_terminal_height_ = 0;
    int last_main_width_ = 0;
    ChatTextInput* input_ = nullptr;
    MessageComposer* message_composer_ = nullptr;
    std::string interaction_mode_;
    bool plan_ready_ = false;
    SpeechMicButton* speech_mic_ = nullptr;
    CallToggleButton* call_button_ = nullptr;
    ChatInputBar* input_bar_ = nullptr;
    QuestionComposer* question_composer_ = nullptr;
    ComposerSwitch* composer_switch_ = nullptr;
    ChatSessionHeader* chat_header_ = nullptr;
    ChatEmptyState* empty_state_ = nullptr;
    ChatMiddlePane* middle_pane_ = nullptr;
    ContextPanel* context_panel_ = nullptr;
    GraphPanel* graph_panel_ = nullptr;
    McpServerList* mcp_list_ = nullptr;
    SidebarCapabilitiesSection* capabilities_section_ = nullptr;
    SidebarSectionList* repos_section_ = nullptr;
    std::vector<SettingsModal::Draft::RepoEntry> sidebar_repos_;
    std::vector<std::string> sidebar_repo_deny_tools_;
    std::vector<SettingsModal::Draft::PermissionRule> sidebar_repo_perm_rules_;
    std::vector<std::string> last_available_tools_;
    std::string expanded_sidebar_repo_;
    SidebarSectionList* sources_section_ = nullptr;
    taiji::sources_ui::SourcesSnapshot sidebar_sources_;
    std::string expanded_sidebar_source_;
    std::unordered_map<std::string, std::string> last_active_source_mode_;
    SidebarSectionList* artifacts_section_ = nullptr;
    taiji::artifacts_ui::ArtifactsSnapshot sidebar_artifacts_;
    std::string expanded_sidebar_artifact_;
    taiji::ui::TextPreviewOverlay artifact_preview_overlay_;
    std::function<bool(const std::string&)> external_opener_for_test_;
    std::function<taiji::ui::TextPreviewData(const std::string&)> artifact_preview_loader_for_test_;
    SidebarSectionList* tools_section_ = nullptr;
    SidebarSectionList* skills_section_ = nullptr;
    SidebarSectionList* decisions_section_ = nullptr;
    SidebarSectionList* lsp_section_ = nullptr;
    std::unordered_map<std::string, int> session_tool_counts_;
    std::unordered_map<std::string, std::unordered_map<std::string, int>> agent_tool_counts_;
    SidebarSectionList* agents_section_ = nullptr;
    SidebarKvRow* actor_state_row_ = nullptr;
    std::string agent_state_summary_;
    std::string selected_agent_id_;
    SessionTodoPanel* todos_panel_ = nullptr;
    SidebarFooter* sidebar_footer_ = nullptr;
    bool context_show_cost_ = true;
    double last_gen_tok_per_sec_ = 0.0;
    QueueStatusBar* queue_bar_ = nullptr;
    StatusFooter* status_footer_ = nullptr;

    std::vector<TurnView> turn_views_;

    uint64_t taiji_handle_ = 0;
    std::thread init_thread_;
    std::atomic<bool> init_finished_{false};
    bool init_joined_ = false;
    uint64_t init_handle_ = 0;
    std::string init_error_;
    std::mutex init_mu_;
    bool startup_new_session_ = false;
    bool startup_local_mode_ = false;
    std::string startup_project_root_;
    bool runtime_ready_applied_ = false;
    std::chrono::steady_clock::time_point runtime_ready_at_{};
    std::thread worker_;
    struct CompactSessionState {
        std::chrono::steady_clock::time_point started_at{};
        int anim_ms = 0;
    };
    std::vector<std::thread> compact_threads_;
    std::unordered_map<std::string, CompactSessionState> compacting_sessions_;
    bool is_session_compacting(const std::string& session_id) const;
    bool is_current_session_compacting() const;
    void sync_compact_live_divider();
    std::string format_compact_skipped_notice(const std::string& reason) const;
    std::thread stt_thread_;
    std::atomic<bool> stt_busy_{false};
    std::thread tts_thread_;
    std::atomic<bool> tts_busy_{false};
    std::atomic<bool> worker_busy_{false};
    std::atomic<std::size_t> active_turn_index_{0};
    std::atomic<bool> has_active_turn_{false};
    std::string worker_session_id_;
    std::string worker_session_label_;
    std::size_t worker_turn_index_ = 0;

    struct DetachedWorkerState {
        std::string session_id;
        std::string project_root;
        std::vector<ChatTurn> turns;
        std::deque<std::size_t> job_queue;
    };
    std::optional<DetachedWorkerState> detached_worker_;

    std::mutex state_mu_;
    std::vector<ChatTurn> turns_;
    std::deque<std::size_t> job_queue_;
    std::string pending_stream_delta_;
    std::size_t pending_stream_turn_ = 0;
    std::string stream_typing_backlog_;
    std::size_t stream_typing_turn_ = 0;
    double stream_typing_carry_ = 0.0;
    bool stream_natural_typing_ = false;
    bool reduce_motion_pref_ = false;
    bool pending_actor_chrome_refresh_ = false;
    bool pending_artifacts_refresh_ = false;
    bool pending_sources_refresh_ = false;
    bool has_pending_actor_state_summary_ = false;
    std::string pending_actor_state_summary_;
    struct SubAgentNote {
        std::string id;
        std::string status;
        std::string parent_id;
        std::string persona;
        std::string prompt;
        std::string execution_mode;
        std::string context_mode;
        bool has_interactive = false;
        bool interactive = false;
        bool has_persistent = false;
        bool persistent = false;
        int display_start_index = 0;
    };
    struct SubAgentInfo {
        std::string id;
        std::string persona;
        std::string parent_id;
        bool persistent = false;
        bool interactive = false;
        std::string execution_mode;
        std::string context_mode;
        int display_start_index = 0;
        std::string status;
    };
    struct SubAgentStreamUpdate {
        std::string agent_id;
        std::size_t turn_index = 0;
        std::string delta;
        bool finished = false;
        bool ok = false;
        std::string error;
        std::string answer;
    };
    struct SubAgentCallbackCtx {
        ChatApp* app = nullptr;
        std::string agent_id;
        std::size_t turn_index = 0;
    };
    struct AgentMsgNote {
        std::string from;
        std::string to;
        std::string text;
        bool expect_reply = false;
        bool is_reply = false;
    };
    std::vector<SubAgentNote> pending_subagent_notes_;
    std::vector<AgentMsgNote> pending_agent_messages_;
    std::unordered_map<std::string, std::deque<std::string>> subagent_queues_;
    std::vector<std::string> live_subagent_ids_;
    std::string active_primary_agent_id_;
    std::unordered_map<std::string, std::string> agent_parents_;
    std::unordered_map<std::string, std::pair<std::string, std::string>> agent_live_status_;
    std::unordered_map<std::string, std::string> agent_active_tool_;
    std::unordered_map<std::string, std::vector<std::string>> agent_active_children_;
    std::unordered_map<std::string, SubAgentInfo> subagent_info_;
    std::unordered_map<std::string, std::string> agent_transcripts_for_test_;
    std::unordered_map<std::string, std::string> agent_transcript_views_for_test_;
    std::unordered_map<std::string, std::string> agent_sidebar_json_for_test_;
    std::string viewed_agent_id_;
    std::string viewed_agent_raw_body_;
    bool viewed_agent_interactive_ = true;
    std::string viewed_agent_context_mode_;
    int viewed_agent_hidden_count_ = 0;
    std::vector<ChatTurn> root_turns_backup_;
    std::vector<std::unique_ptr<ActivityLog>> root_activity_backup_;
    bool root_turns_backed_up_ = false;
    std::unordered_map<std::string, std::vector<ChatTurn>> subagent_turns_;
    std::unordered_map<std::string, std::vector<std::vector<ToolEventUpdate>>> subagent_activity_;
    std::unordered_map<std::string, bool> subagent_busy_;
    std::vector<std::thread> subagent_threads_;
    std::vector<std::unique_ptr<SubAgentCallbackCtx>> subagent_ctxs_;
    std::vector<SubAgentStreamUpdate> pending_subagent_streams_;
    bool has_pending_stream_reset_ = false;
    std::size_t pending_stream_reset_turn_ = 0;
    std::string pending_stream_reset_text_;
    std::deque<ToolEventUpdate> pending_tool_events_;
    bool has_pending_terminal_ = false;
    TerminalUpdate pending_terminal_{};
    bool has_pending_question_prompt_ = false;
    QuestionPromptUpdate pending_question_prompt_{};
    std::deque<QuestionPromptUpdate> pending_question_prompts_;
    std::unordered_map<std::string, QuestionPromptUpdate> pending_agent_questions_;
    bool question_prompt_active_ = false;
    bool question_is_restored_ = false;
    bool question_restored_is_question_ = false;
    std::string test_session_id_;
    std::string question_restored_action_;
    std::string pending_permission_resume_prompt_;
    std::string question_request_id_;
    std::unordered_map<std::size_t, std::string> pending_ask_user_args_;
    std::unordered_map<std::string, std::string> new_session_composer_drafts_;

    std::string session_label_;
    std::string footer_text_;
    std::vector<std::string> last_queue_items_;
    std::optional<std::size_t> last_editing_queue_index_;
    std::string last_footer_status_;
    mutable std::vector<ModelCompletionEntry> slash_model_entries_cache_;
    mutable std::vector<std::string> slash_thinking_levels_cache_;
    mutable std::string slash_completion_cache_key_;
    bool chat_layout_dirty_ = false;
    bool follow_chat_bottom_ = true;
    std::chrono::steady_clock::time_point last_stream_ui_refresh_{};
    std::chrono::steady_clock::time_point last_queue_ui_refresh_{};
    std::optional<std::size_t> pending_regenerate_turn_;
    std::optional<std::string> pending_regenerate_goal_;
    bool pending_new_project_name_ = false;
    std::optional<std::size_t> pending_edit_turn_;
    std::optional<std::size_t> editing_queue_turn_;

    struct PendingSttUpdate {
        bool recording = false;
        std::string text;
        std::string error;
    };
    bool has_pending_stt_ = false;
    PendingSttUpdate pending_stt_{};
    bool stt_enabled_ = true;
    std::string stt_indicator_mode_ = "visual";
    bool stt_discard_on_stop_ = false;
    bool stt_recording_ = false;
    bool stt_speaking_ = false;
    std::chrono::steady_clock::time_point stt_recording_start_{};
    int last_stt_elapsed_sec_ = -1;
    std::string stt_input_base_;
    bool has_pending_stt_partial_ = false;
    std::string pending_stt_partial_;
    bool has_pending_stt_level_ = false;
    double pending_stt_level_ = 0.0;
    bool pending_stt_speaking_ = false;

    struct PendingCallStateUpdate {
        std::string state;
        bool muted = false;
        std::string caption;
        std::string error;
    };
    bool has_pending_call_state_ = false;
    PendingCallStateUpdate pending_call_state_{};
    bool has_pending_call_level_ = false;
    double pending_call_level_ = 0.0;
    bool pending_call_speaking_ = false;
    std::string pending_call_utterance_;
    bool has_pending_call_utterance_ = false;
    bool call_active_ = false;
    std::string call_state_ = "idle";
    bool call_muted_ = false;
    std::string call_caption_;
    std::chrono::steady_clock::time_point call_start_{};
    int last_call_elapsed_sec_ = -1;
    std::atomic<bool> call_busy_{false};
    std::thread call_thread_;

    struct PendingTtsUpdate {
        bool speaking = false;
        std::string key;
        std::string error;
    };
    bool has_pending_tts_ = false;
    PendingTtsUpdate pending_tts_{};
    std::string tts_speaking_key_;
    bool tts_enabled_ = true;
    bool call_enabled_ = true;

    struct PendingCompactEvent {
        enum class Status { Done, Skipped, Error } status = Status::Done;
        std::string session_id;
        std::string label;
        std::string message;
    };
    std::deque<PendingCompactEvent> pending_compact_events_;
    std::string transient_footer_text_;
    std::chrono::steady_clock::time_point transient_footer_until_{};

    struct PendingAttachPick {
        std::string kind;
        std::string path;
    };
    struct AsyncAttachPickState {
        std::atomic<bool> busy{false};
        std::mutex mu;
        std::vector<PendingAttachPick> completed;
    };
    std::shared_ptr<AsyncAttachPickState> async_attach_pick_ = std::make_shared<AsyncAttachPickState>();
    void launch_async_attach_picker(const std::string& kind);
    bool poll_async_attach_picks();
};
