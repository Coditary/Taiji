#pragma once

#include <string>
#include <string_view>

namespace taiji::ui::test_id {

inline constexpr const char* kAppShell = "app.shell";

inline constexpr const char* kChatInputBar = "chat.input-bar";
inline constexpr const char* kComposerRoot = "composer";
inline constexpr const char* kComposerPlanBadge = "composer.plan-badge";
inline constexpr const char* kComposerPlanHandoff = "composer.plan-handoff";
inline constexpr const char* kComposerPromptInput = "composer.prompt.input";
inline constexpr const char* kComposerAgentLabel = "composer.agent-label";
inline constexpr const char* kComposerPalette = "composer.palette";
inline constexpr const char* kComposerThemePicker = "composer.theme-picker";
inline constexpr const char* kComposerActorPicker = "composer.actor-picker";
inline constexpr const char* kComposerSlashPicker = "composer.slash-picker";
inline constexpr const char* kComposerPlus = "composer.prompt.plus";
inline constexpr const char* kComposerModelTrigger = "composer.model-trigger";
inline constexpr const char* kComposerSubmit = "composer.submit";
inline constexpr const char* kSpeechMic = "composer.speech-mic";
inline constexpr const char* kCallToggle = "composer.call-toggle";
inline constexpr const char* kCallBar = "composer.call-bar";
inline constexpr const char* kCallState = "composer.call-state";
inline constexpr const char* kCallTimer = "composer.call-timer";
inline constexpr const char* kCallMute = "composer.call-mute";
inline constexpr const char* kCallHangup = "composer.call-hangup";
inline constexpr const char* kSpeechTimer = "composer.speech-timer";
inline constexpr const char* kSpeechMeter = "composer.speech-meter";
inline constexpr const char* kTurnActionSpeak = "turn.action.speak";

inline constexpr const char* kSessionSidebar = "session.sidebar";
inline constexpr const char* kSessionSidebarSettings = "session.sidebar.settings";
inline constexpr const char* kSessionSidebarAddFolder = "session.sidebar.add-folder";
inline constexpr const char* kSessionSidebarNewChat = "session.sidebar.new-chat";
inline constexpr const char* kSessionSidebarPrimaryNewChat = "session.sidebar.primary-new-chat";
inline constexpr const char* kSessionSidebarSearch = "session.sidebar.search";
inline constexpr const char* kSearchModal = "search.modal";
inline constexpr const char* kSearchModalInput = "search.modal.input";
inline constexpr const char* kSearchModalResults = "search.modal.results";
inline constexpr const char* kSkillsModal = "skills.modal";
inline constexpr const char* kSkillsModalFilter = "skills.modal.filter";
inline constexpr const char* kSkillsModalList = "skills.modal.list";
inline constexpr const char* kSkillsModalInfo = "skills.modal.info";

inline constexpr const char* kContextPanel = "context.panel";
inline constexpr const char* kContextBreakdown = "context.breakdown";
inline constexpr const char* kSidebarActorState = "sidebar.actor-state";
inline constexpr const char* kSidebarCapabilities = "sidebar.capabilities";
inline constexpr const char* kSidebarRepos = "sidebar.repos";
inline constexpr const char* kSidebarSources = "sidebar.sources";
inline constexpr const char* kSidebarArtifacts = "sidebar.artifacts";
inline constexpr const char* kOverlayTextPreview = "overlay.text-preview";
inline constexpr const char* kSidebarTools = "sidebar.tools";
inline constexpr const char* kSidebarMcp = "sidebar.mcp";
inline constexpr const char* kSidebarSkills = "sidebar.skills";
inline constexpr const char* kSidebarDecisions = "sidebar.decisions";
inline constexpr const char* kSidebarLsp = "sidebar.lsp";
inline constexpr const char* kSidebarAgents = "sidebar.agents";
inline constexpr const char* kStatusFooter = "status.footer";
inline constexpr const char* kChatSessionHeader = "chat.session-header";
inline constexpr const char* kChatSidebarToggle = "chat.sidebar-toggle";
inline constexpr const char* kChatContextToggle = "chat.context-toggle";
inline constexpr const char* kChatMiddlePane = "chat.middle-pane";
inline constexpr const char* kChatEmptyState = "chat.empty-state";
inline constexpr const char* kActivityLog = "activity.log";
inline constexpr const char* kGraphPanel = "graph.panel";
inline constexpr const char* kSettingsModal = "settings.modal";
inline constexpr const char* kSettingsProjectInstructions = "settings.project.instructions";
inline constexpr const char* kSettingsGear = "settings.gear";
inline constexpr const char* kSettingsUsersPanel = "settings.users.panel";
inline constexpr const char* kSettingsUsersQr = "settings.users.qr";
inline constexpr const char* kSettingsUsersPending = "settings.users.pending";
inline constexpr const char* kSettingsUsersList = "settings.users.list";
inline constexpr const char* kSessionContextMenu = "session.context-menu";
inline constexpr const char* kSessionTodoPanel = "session.todo-panel";
inline constexpr const char* kQueueStatusBar = "queue.status-bar";
inline constexpr const char* kComposerImageModal = "composer.image-modal";

inline std::string selector_token(std::string_view raw) {
    std::string out;
    for (const char ch : raw) {
        if (ch == '/' || ch == '\\' || ch == ' ' || ch == ':') {
            out.push_back('_');
        } else {
            out.push_back(ch);
        }
    }
    return out;
}

inline std::string session_row(std::string_view session_id) {
    return std::string("session.sidebar.session.") + selector_token(session_id);
}

inline std::string project_new_button(std::string_view project_root) {
    return std::string("session.sidebar.project.") + selector_token(project_root) + ".new";
}

inline std::string project_header(std::string_view project_root) {
    return std::string("session.sidebar.project.") + selector_token(project_root);
}

inline std::string section_header(std::string_view section_key) {
    return std::string("session.sidebar.section.") + selector_token(section_key);
}

inline std::string search_result(int index) {
    return std::string("search.modal.result.") + std::to_string(index);
}

} // namespace taiji::ui::test_id
