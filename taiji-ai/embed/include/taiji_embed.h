#ifndef TAIJI_EMBED_H
#define TAIJI_EMBED_H

#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

typedef struct taiji_session_stats_t {
    int32_t context_tokens;
    int32_t context_window;
    double context_used_pct;
    int32_t input_tokens;
    int32_t output_tokens;
    double estimated_cost_usd;
    int32_t usage_system_tokens;
    int32_t usage_tools_tokens;
    int32_t usage_mcp_tokens;
    int32_t usage_rules_tokens;
    int32_t usage_skills_tokens;
    int32_t usage_conversation_tokens;
} taiji_session_stats_t;

typedef struct taiji_turn_metrics_t {
    int32_t total_duration_ms;
    int32_t wait_duration_ms;
    int32_t thinking_duration_ms;
    int32_t output_tokens;
    int32_t generation_duration_ms;
    double tokens_per_sec;
    int32_t had_thinking;
    int32_t input_tokens;
    double estimated_cost_usd;
    int32_t tool_calls;
    int32_t tool_duration_ms;
    int32_t steps;
    int32_t context_tokens;
    int32_t context_window;
    double context_used_pct;
} taiji_turn_metrics_t;

typedef void (*taiji_delta_cb)(const char* delta, void* user_data);
typedef void (*taiji_done_cb)(int ok, const char* error, const char* answer, void* user_data);
typedef void (*taiji_event_cb)(const char* event_json, void* user_data);

void taiji_setenv(char* key, char* value);
char* taiji_getenv(char* key);
uint64_t taiji_init(char* work_dir, int local_mode, char** error_out);
int taiji_runtime_ready(uint64_t handle);
char* taiji_runtime_error(uint64_t handle);
void taiji_close(uint64_t handle);

int taiji_chat(uint64_t handle, char* goal, char* provider, taiji_delta_cb on_delta, taiji_done_cb on_done,
               void* user_data);

void taiji_set_event_callback(uint64_t handle, taiji_event_cb on_event, void* user_data);

void taiji_cancel(uint64_t handle);

char* taiji_session_label(uint64_t handle);
char* taiji_session_name(uint64_t handle);
char* taiji_session_id(uint64_t handle);
char* taiji_work_dir(uint64_t handle);
char* taiji_model_name(uint64_t handle);
char* taiji_thinking_level(uint64_t handle);
char* taiji_model_thinking_mode(char* model);
void taiji_set_thinking_level(uint64_t handle, char* level);
char* taiji_provider_label(uint64_t handle);
char* taiji_mcp_status(uint64_t handle);
char* taiji_mcp_servers(uint64_t handle);
char* taiji_skills_list(uint64_t handle);
char* taiji_skills_catalog_json(uint64_t handle);
char* taiji_skills_reload_json(uint64_t handle);
int taiji_skill_set_pinned(uint64_t handle, char* name, int pinned, char** error_out);
int taiji_skill_set_disabled(uint64_t handle, char* name, int disabled, char** error_out);
char* taiji_pack_mentions(uint64_t handle);
char* taiji_template_mentions(uint64_t handle);
char* taiji_decisions_list(uint64_t handle);
char* taiji_active_skills(uint64_t handle);
int taiji_session_stats(uint64_t handle, taiji_session_stats_t* out);
char* taiji_context_breakdown(uint64_t handle);
char* taiji_agent_sidebar_json(uint64_t handle, char* agent_id);
int taiji_last_turn_metrics(uint64_t handle, taiji_turn_metrics_t* out);
char* taiji_format_turn_metrics(uint64_t handle, taiji_turn_metrics_t* metrics, int32_t max_width);
int taiji_turn_metrics_show_actions(uint64_t handle);
int taiji_ui_set_display_locales(uint64_t handle, char* ui_locale, char* tool_labels_locale);
char* taiji_tool_display_title(uint64_t handle, char* tool_name);
char* taiji_tool_scope_label(uint64_t handle, char* scope);
char* taiji_projects_list(uint64_t handle);
int taiji_sidebar_reorder_sections(uint64_t handle, char* sections_json, char** error_out);
int taiji_sidebar_reorder_groups(uint64_t handle, char* kind, char* roots_json, char** error_out);
int taiji_sidebar_move_session(uint64_t handle, char* from_root, char* to_root, char* session_id, int32_t to_index, char** error_out);
int taiji_workspace_open(uint64_t handle, char* folder_path, char** error_out);
char* taiji_session_turns(uint64_t handle);
char* taiji_session_graph_view(uint64_t handle);
int taiji_session_graph_goto(uint64_t handle, char* node_id);
int taiji_session_truncate_after_turn(uint64_t handle, int32_t turn_index);
int taiji_session_branch(uint64_t handle, int32_t through_turn, char** error_out);
int taiji_session_compact(uint64_t handle, char** error_out);
char* taiji_session_compact_with_focus(uint64_t handle, char* focus, char** error_out);
char* taiji_session_hud_line(uint64_t handle);
char* taiji_session_todos(uint64_t handle);
int taiji_session_switch(uint64_t handle, char* project_root, char* session_id, char** error_out);
int taiji_session_new(uint64_t handle, char* project_root, char** error_out);
int taiji_session_set_name(uint64_t handle, char* name, char** error_out);
int taiji_session_is_draft(uint64_t handle);
int taiji_session_delete(uint64_t handle, char* project_root, char* session_id, char** error_out);
int taiji_project_delete(uint64_t handle, char* project_root, char** error_out);
int taiji_project_add_repo(uint64_t handle, char* project_root, char* repo_path, char* repo_name, char** error_out);
char* taiji_sources_list(uint64_t handle);
char* taiji_source_add(uint64_t handle, char* file_path, char* title, char** error_out);
char* taiji_source_set_mode(uint64_t handle, char* id, char* mode, char** error_out);
char* taiji_source_set_title(uint64_t handle, char* id, char* title, char** error_out);
int taiji_source_remove(uint64_t handle, char* id, char** error_out);
char* taiji_source_reindex(uint64_t handle, char* id, char** error_out);
int taiji_project_set_global_packs(uint64_t handle, char* names_json, char** error_out);
char* taiji_read_text_preview(uint64_t handle, char* kind, char* id_or_path, char** error_out);
int taiji_packs_reload(uint64_t handle, char** error_out);
char* taiji_sources_list_scope(uint64_t handle, char* scope);
char* taiji_source_add_scope(uint64_t handle, char* scope, char* file_path, char* title, char** error_out);
char* taiji_source_set_mode_scope(uint64_t handle, char* scope, char* id, char* mode, char** error_out);
char* taiji_source_set_title_scope(uint64_t handle, char* scope, char* id, char* title, char** error_out);
int taiji_source_remove_scope(uint64_t handle, char* scope, char* id, char** error_out);
char* taiji_source_reindex_scope(uint64_t handle, char* scope, char* id, char** error_out);
char* taiji_artifacts_list(uint64_t handle);
char* taiji_artifact_read_preview(uint64_t handle, char* id, char** error_out);
char* taiji_artifact_promote_to_source(uint64_t handle, char* id, char* mode, char** error_out);
int taiji_artifact_remove(uint64_t handle, char* id, char** error_out);
char* taiji_init_error(void);

int taiji_question_reply(uint64_t handle, char* request_id, char* answers_json);
int taiji_question_reject(uint64_t handle, char* request_id);
char* taiji_session_pending_permission(uint64_t handle);
int taiji_session_resolve_pending_permission(uint64_t handle, char* request_id, char* answer);
int taiji_session_resolve_pending_permission_with_goal(uint64_t handle, char* request_id, char* answer, char** goal_out);

char* taiji_settings_get(uint64_t handle, char* scope);
char* taiji_settings_get_local(uint64_t handle, char* scope);
int taiji_settings_apply(uint64_t handle, char* json_payload);
int taiji_set_tool_permission(uint64_t handle, char* tool_name, char* effect);
char* taiji_stt_toggle(uint64_t handle);
char* taiji_tts_speak(uint64_t handle, char* text, char* key);
void taiji_tts_stop(uint64_t handle);
char* taiji_tts_status(uint64_t handle);
char* taiji_call_start(uint64_t handle);
char* taiji_call_stop(uint64_t handle);
char* taiji_call_set_muted(uint64_t handle, int muted);
char* taiji_call_force_send(uint64_t handle);
char* taiji_provider_models(uint64_t handle, char* provider_id);
char* taiji_provider_model_details(uint64_t handle, char* provider_id, char* model_id);
int taiji_template_apply(uint64_t handle, char* template_id);
char* taiji_presentation_mode(uint64_t handle);

char* taiji_web_admin_state(uint64_t handle);
char* taiji_web_lan_set_running(uint64_t handle, int start);
char* taiji_web_admin_action(uint64_t handle, char* json_payload);

#ifdef __cplusplus
}
#endif

#endif
