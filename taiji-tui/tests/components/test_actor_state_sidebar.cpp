#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/core/application.hpp>
#include <tuinator/core/event.hpp>
#include <tuinator/testing/widget_query.hpp>

#include "chat_app.hpp"
#include "chat_input.hpp"
#include "context_panel.hpp"
#include "mcp_server_list.hpp"
#include "session_todo_panel.hpp"
#include "sidebar_kv_row.hpp"
#include "sidebar_section_list.hpp"
#include "support/test_harness.hpp"
#include "ui_anim.hpp"
#include "ui_locale.hpp"
#include "ui_test_ids.hpp"

#include <libtaiji.h>

#include <cstdlib>
#include <filesystem>
#include <fstream>
#include <string>

namespace {

SidebarKvRow* actor_state_row(tuinator::Application& app) {
    tuinator::Widget* root = app.root();
    if (root == nullptr) {
        return nullptr;
    }
    return dynamic_cast<SidebarKvRow*>(
        tuinator::testing::find_by_selector(*root, taiji::ui::test_id::kSidebarActorState));
}

} // namespace

/// Setting actor state during a chat must update the sidebar before the app is restarted.
TAIJI_TUI_TEST(actor_state_sidebar_updates_when_the_tool_sets_it) {
    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    app.present();

    SidebarKvRow* row = actor_state_row(app);
    TAIJI_TUI_CHECK(row != nullptr);
    TAIJI_TUI_CHECK(row->detail().empty());

    const char* event =
        R"({"type":"observation","tool_name":"update_actor_state","text":"state[mood]=calm","data":{"actor_state_summary":"mood: calm"}})";
    chat.apply_agent_event_for_test(event);
    chat.poll_updates();

    TAIJI_TUI_CHECK(row->detail() == "mood: calm");
}

/// A chat switch must replace the sidebar actor state, including a chat that has none.
TAIJI_TUI_TEST(actor_state_sidebar_follows_the_chat_that_is_open) {
    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();

    const char* event =
        R"({"type":"observation","tool_name":"update_actor_state","text":"state[status]=Aufgabe t2 in Arbeit","data":{"actor_state_summary":"status: Aufgabe t2 in Arbeit"}})";
    chat.apply_agent_event_for_test(event);
    chat.apply_switched_session_settings_for_test("{}");
    chat.poll_updates();

    SidebarKvRow* row = actor_state_row(app);
    TAIJI_TUI_CHECK(row != nullptr);
    TAIJI_TUI_CHECK(row->detail().empty());

    chat.apply_switched_session_settings_for_test(R"({"actor_state_summary":"place: harbor"})");
    TAIJI_TUI_CHECK(row->detail() == "place: harbor");
}

/// The sidebar heading names this block after the agent, in the active language.
TAIJI_TUI_TEST(sidebar_names_the_state_section_agent_state) {
    setenv("TAIJI_SIDEBAR_ORDER_PATH", "taiji-tui/build-test/sidebar-section-order-absent.txt", 1);
    std::remove("taiji-tui/build-test/sidebar-section-order-absent.txt");

    ui_set_locale("en");
    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    // Startup applies the saved locale. The heading still follows whatever
    // language is active once the shell strings are refreshed.
    ui_set_locale("en");
    chat.refresh_shell_strings_for_test();
    SidebarKvRow* row = actor_state_row(app);
    TAIJI_TUI_CHECK(row != nullptr);
    TAIJI_TUI_CHECK(row->title() == "AGENT STATE");
    TAIJI_TUI_CHECK(row->title() != "Actor state");
    TAIJI_TUI_CHECK(row->title() != "AGENTS");

    ui_set_locale("de");
    tuinator::Application app_de(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat_de(app_de);
    chat_de.set_root();
    ui_set_locale("de");
    chat_de.refresh_shell_strings_for_test();
    SidebarKvRow* row_de = actor_state_row(app_de);
    TAIJI_TUI_CHECK(row_de != nullptr);
    TAIJI_TUI_CHECK(row_de->title() == "AGENTENSTATUS");
    TAIJI_TUI_CHECK(row_de->title() != "Actor state");
    ui_set_locale("en");
}

/// Agent state shows one agent's fields. The agents list chooses which agent.
TAIJI_TUI_TEST(agent_state_shows_only_the_agent_chosen_in_the_list) {
    setenv("TAIJI_SIDEBAR_ORDER_PATH", "taiji-tui/build-test/sidebar-section-order-absent.txt", 1);
    std::remove("taiji-tui/build-test/sidebar-section-order-absent.txt");
    ui_set_locale("en");

    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    chat.apply_switched_session_settings_for_test(
        R"({"actor_state_summary":"Taiji · status: Aufgabe t2 in Arbeit\nlaya · mood: calm"})");
    app.present();

    SidebarSectionList* agents = dynamic_cast<SidebarSectionList*>(
        tuinator::testing::find_by_selector(*app.root(), taiji::ui::test_id::kSidebarAgents));
    SidebarKvRow* state = actor_state_row(app);
    TAIJI_TUI_CHECK(agents != nullptr);
    TAIJI_TUI_CHECK(state != nullptr);
    TAIJI_TUI_CHECK(agents->items().size() == 2);
    if (agents->items().size() == 2) {
        TAIJI_TUI_CHECK(agents->items()[0] == "Taiji");
        TAIJI_TUI_CHECK(agents->items()[1] == "laya");
    }
    TAIJI_TUI_CHECK(agents->selected_index() == 0);
    TAIJI_TUI_CHECK(state->detail() == "status: Aufgabe t2 in Arbeit");

    tuinator::MouseEvent press;
    press.position = {agents->bounds().x + 2, agents->bounds().y + 2};
    press.button = tuinator::MouseButton::Left;
    press.action = tuinator::MouseAction::Press;
    press.left_pressed = true;
    app.dispatch_event(press);
    tuinator::MouseEvent release = press;
    release.action = tuinator::MouseAction::Release;
    release.left_pressed = false;
    app.dispatch_event(release);
    app.present();

    TAIJI_TUI_CHECK(agents->selected_index() == 1);
    TAIJI_TUI_CHECK(state->detail() == "mood: calm");
}

/// A persistent sub-agent stays in the agents list. A finished temporary one leaves it.
TAIJI_TUI_TEST(subagents_appear_under_agents_until_a_temporary_one_is_gone) {
    setenv("TAIJI_SIDEBAR_ORDER_PATH", "taiji-tui/build-test/sidebar-section-order-absent.txt", 1);
    std::remove("taiji-tui/build-test/sidebar-section-order-absent.txt");
    ui_set_locale("en");

    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    chat.apply_switched_session_settings_for_test(
        R"({"actor_state_summary":"Taiji","subagent_ids":["Taiji:1"]})");

    SidebarSectionList* agents = dynamic_cast<SidebarSectionList*>(
        tuinator::testing::find_by_selector(*app.root(), taiji::ui::test_id::kSidebarAgents));
    TAIJI_TUI_CHECK(agents != nullptr);
    TAIJI_TUI_CHECK(agents->items().size() == 2);
    if (agents->items().size() == 2) {
        TAIJI_TUI_CHECK(agents->items()[0] == "Taiji");
        TAIJI_TUI_CHECK(agents->items()[1] == "Taiji:1");
    }

    chat.apply_agent_event_for_test(
        R"({"type":"subagent","text":"laya:1","data":{"status":"running"}})");
    chat.poll_updates();
    TAIJI_TUI_CHECK(agents->items().size() == 3);
    if (agents->items().size() == 3) {
        TAIJI_TUI_CHECK(agents->items()[2] == "laya:1");
    }

    chat.apply_agent_event_for_test(
        R"({"type":"subagent","text":"laya:1","data":{"status":"gone"}})");
    chat.poll_updates();
    TAIJI_TUI_CHECK(agents->items().size() == 2);
    if (agents->items().size() == 2) {
        TAIJI_TUI_CHECK(agents->items()[1] == "Taiji:1");
    }
}

/// A double click shows that agent's text and does not accept typing.
TAIJI_TUI_TEST(double_clicking_an_agent_shows_its_text_read_only) {
    setenv("TAIJI_SIDEBAR_ORDER_PATH", "taiji-tui/build-test/sidebar-section-order-absent.txt", 1);
    std::remove("taiji-tui/build-test/sidebar-section-order-absent.txt");
    // The whole screen is checked for the letter z. A real chat titled "Kurze …"
    // would fail that check, so this scene stays off the user's projects.
    const std::filesystem::path home = std::filesystem::temp_directory_path() / "taiji-agent-transcript";
    const std::filesystem::path xdg = home / "xdg";
    std::filesystem::create_directories(xdg / "taiji");
    {
        std::ofstream out(xdg / "taiji" / "config.yaml");
        out << "ui:\n  locale: en\n  theme: dark\n";
    }
    char* previous_xdg = taiji_getenv(const_cast<char*>("XDG_CONFIG_HOME"));
    char* previous_root = taiji_getenv(const_cast<char*>("TAIJI_ROOT"));
    const std::string xdg_text = xdg.string();
    const std::string home_text = home.string();
    taiji_setenv(const_cast<char*>("XDG_CONFIG_HOME"), const_cast<char*>(xdg_text.c_str()));
    taiji_setenv(const_cast<char*>("TAIJI_ROOT"), nullptr);
    setenv("TAIJI_LOCAL", "1", 1);
    setenv("TAIJI_START_PROJECT", home_text.c_str(), 1);
    struct RestoreEnv {
        char* xdg;
        char* root;
        std::filesystem::path dir;
        std::filesystem::path cwd;
        ~RestoreEnv() {
            taiji_setenv(const_cast<char*>("XDG_CONFIG_HOME"),
                         xdg != nullptr && xdg[0] != '\0' ? xdg : nullptr);
            taiji_setenv(const_cast<char*>("TAIJI_ROOT"), root != nullptr && root[0] != '\0' ? root : nullptr);
            std::free(xdg);
            std::free(root);
            unsetenv("TAIJI_LOCAL");
            unsetenv("TAIJI_START_PROJECT");
            unsetenv("TAIJI_SIDEBAR_ORDER_PATH");
            std::error_code ec;
            std::filesystem::current_path(cwd, ec);
            std::filesystem::remove_all(dir, ec);
        }
    } restore{previous_xdg, previous_root, home, std::filesystem::current_path()};
    ui_set_locale("en");

    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    chat.set_agent_transcript_for_test("Taiji:1", "only look");
    chat.apply_switched_session_settings_for_test(
        R"({"actor_state_summary":"Taiji","subagent_ids":["Taiji:1"]})");
    app.present();

    SidebarSectionList* agents = dynamic_cast<SidebarSectionList*>(
        tuinator::testing::find_by_selector(*app.root(), taiji::ui::test_id::kSidebarAgents));
    TAIJI_TUI_CHECK(agents != nullptr);
    TAIJI_TUI_CHECK(agents->items().size() == 2);

    auto click_row = [&](int local_y) {
        tuinator::MouseEvent press;
        press.position = {agents->bounds().x + 2, agents->bounds().y + local_y};
        press.button = tuinator::MouseButton::Left;
        press.action = tuinator::MouseAction::Press;
        press.left_pressed = true;
        app.dispatch_event(press);
        tuinator::MouseEvent release = press;
        release.action = tuinator::MouseAction::Release;
        release.left_pressed = false;
        app.dispatch_event(release);
    };

    click_row(2);
    app.present();
    TAIJI_TUI_CHECK(!chat.agent_transcript_open());

    click_row(2);
    app.present();
    TAIJI_TUI_CHECK(chat.agent_transcript_open());
    TAIJI_TUI_CHECK(chat.agent_transcript_title() == "Taiji:1");
    TAIJI_TUI_CHECK(chat.agent_transcript_body() == "only look");

    auto& memory = dynamic_cast<tuinator::MemoryTerminalBackend&>(app.backend());
    const std::string shown = memory.snapshot();
    TAIJI_TUI_CHECK(shown.find("only look") != std::string::npos);
    TAIJI_TUI_CHECK(shown.find('z') == std::string::npos);

    tuinator::KeyPress typed;
    typed.character = 'z';
    typed.text = "z";
    app.dispatch_event(typed);
    app.present();
    const std::string after_type = memory.snapshot();
    TAIJI_TUI_CHECK(after_type.find('z') == std::string::npos);
    TAIJI_TUI_CHECK(chat.agent_transcript_body() == "only look");

    tuinator::KeyPress escape;
    escape.key = tuinator::Key::Escape;
    app.dispatch_event(escape);
    app.present();
    TAIJI_TUI_CHECK(!chat.agent_transcript_open());
    TAIJI_TUI_CHECK(memory.snapshot().find("only look") == std::string::npos);
}

/// A terminal double click arrives as Click, and the composer must not take keys afterwards.
TAIJI_TUI_TEST(agent_click_opens_a_read_only_view_and_typing_stays_out) {
    setenv("TAIJI_SIDEBAR_ORDER_PATH", "taiji-tui/build-test/sidebar-section-order-absent.txt", 1);
    std::remove("taiji-tui/build-test/sidebar-section-order-absent.txt");
    ui_set_locale("en");

    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    chat.set_agent_transcript_for_test("laya", "laya wrote this");
    chat.apply_switched_session_settings_for_test(
        R"({"actor_state_summary":"Taiji · status: here\nlaya · mood: calm"})");
    app.present();

    auto* prompt = dynamic_cast<ChatTextInput*>(
        tuinator::testing::find_by_selector(*app.root(), taiji::ui::test_id::kComposerPromptInput));
    SidebarSectionList* agents = dynamic_cast<SidebarSectionList*>(
        tuinator::testing::find_by_selector(*app.root(), taiji::ui::test_id::kSidebarAgents));
    TAIJI_TUI_CHECK(prompt != nullptr);
    TAIJI_TUI_CHECK(agents != nullptr);
    app.focus_widget(prompt);

    tuinator::KeyPress letter;
    letter.character = 'z';
    letter.text = "z";
    app.dispatch_event(letter);
    TAIJI_TUI_CHECK(prompt->value() == "z");

    auto click_row = [&](int local_y) {
        tuinator::MouseEvent click;
        click.position = {agents->bounds().x + 2, agents->bounds().y + local_y};
        click.button = tuinator::MouseButton::Left;
        click.action = tuinator::MouseAction::Click;
        app.dispatch_event(click);
    };
    click_row(2);
    click_row(2);
    app.present();

    TAIJI_TUI_CHECK(chat.agent_transcript_open());
    TAIJI_TUI_CHECK(chat.agent_transcript_title() == "laya");
    TAIJI_TUI_CHECK(chat.agent_transcript_body() == "laya wrote this");

    tuinator::KeyPress extra;
    extra.character = 'q';
    extra.text = "q";
    app.dispatch_event(extra);
    app.present();
    TAIJI_TUI_CHECK(prompt->value() == "z");
    TAIJI_TUI_CHECK(chat.agent_transcript_body() == "laya wrote this");
}

/// AGENTS renders subagents as a tree with live right-aligned status badges and selected orange bar.
TAIJI_TUI_TEST(agents_section_renders_tree_statuses_and_scoped_state) {
    setenv("TAIJI_SIDEBAR_ORDER_PATH", "taiji-tui/build-test/sidebar-section-order-absent.txt", 1);
    std::remove("taiji-tui/build-test/sidebar-section-order-absent.txt");
    ui_set_locale("en");

    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    chat.apply_switched_session_settings_for_test(
        R"({"actor_state_summary":"Taiji\nResearcher:1 · mode: deep_search · target: sway-err.log · matches: 14 · next_step: summarize_errors\nReviewer:1","subagent_ids":["Researcher:1","Reviewer:1"],"subagents":[{"id":"Researcher:1","persona":"Researcher","parent_id":"Taiji","persistent":true,"status":"idle"},{"id":"Reviewer:1","persona":"Reviewer","parent_id":"Taiji","persistent":true,"status":"done"}]})");
    app.present();

    SidebarSectionList* agents = dynamic_cast<SidebarSectionList*>(
        tuinator::testing::find_by_selector(*app.root(), taiji::ui::test_id::kSidebarAgents));
    SidebarKvRow* state = actor_state_row(app);
    TAIJI_TUI_CHECK(agents != nullptr);
    TAIJI_TUI_CHECK(state != nullptr);

    auto& memory = dynamic_cast<tuinator::MemoryTerminalBackend&>(app.backend());
    std::string screen = memory.snapshot();
    TAIJI_TUI_CHECK(screen.find("AGENTS (3)") != std::string::npos);
    TAIJI_TUI_CHECK(screen.find("IDLE") != std::string::npos);
    TAIJI_TUI_CHECK(screen.find("├─") != std::string::npos);
    TAIJI_TUI_CHECK(screen.find("└─") != std::string::npos);
    TAIJI_TUI_CHECK(screen.find("DONE") != std::string::npos);

    // Start Researcher:1 and emit a grep tool call tagged with subagent_id.
    chat.apply_agent_event_for_test(
        R"({"type":"subagent","text":"Researcher:1","data":{"id":"Researcher:1","parent_id":"Taiji","status":"running"}})");
    chat.apply_agent_event_for_test(
        R"({"type":"tool_call","tool_name":"grep","data":{"subagent_id":"Researcher:1"}})");
    chat.poll_updates();
    app.present();

    screen = memory.snapshot();
    TAIJI_TUI_CHECK(screen.find("WAITING") != std::string::npos);
    TAIJI_TUI_CHECK(screen.find("TOOL:rg") != std::string::npos);

    // Select Researcher:1 (row 2 under heading) and verify orange bar + scoped STATE header + aligned rows.
    tuinator::MouseEvent click;
    click.position = {agents->bounds().x + 4, agents->bounds().y + 2};
    click.button = tuinator::MouseButton::Left;
    click.action = tuinator::MouseAction::Click;
    app.dispatch_event(click);
    app.present();

    screen = memory.snapshot();
    TAIJI_TUI_CHECK(screen.find("▎") != std::string::npos);
    TAIJI_TUI_CHECK(screen.find("STATE · Researcher:1 (4)") != std::string::npos);
    TAIJI_TUI_CHECK(screen.find("deep_search") != std::string::npos);
    TAIJI_TUI_CHECK(screen.find("sway-err.log") != std::string::npos);
    TAIJI_TUI_CHECK(screen.find("summarize_errors") != std::string::npos);

    // Finish Researcher:1 -> DONE, parent back to IDLE when no worker run is active.
    chat.apply_agent_event_for_test(
        R"({"type":"subagent","text":"Researcher:1","data":{"id":"Researcher:1","parent_id":"Taiji","status":"idle"}})");
    chat.poll_updates();
    app.present();

    screen = memory.snapshot();
    TAIJI_TUI_CHECK(screen.find("TOOL:rg") == std::string::npos);
    TAIJI_TUI_CHECK(screen.find("DONE") != std::string::npos);
}

/// Replaying a finished chat's historical events must not leave the primary agent stuck in THINKING.
TAIJI_TUI_TEST(finished_chat_with_stale_running_subagent_is_not_stuck_thinking) {
    setenv("TAIJI_SIDEBAR_ORDER_PATH", "taiji-tui/build-test/sidebar-section-order-absent.txt", 1);
    std::remove("taiji-tui/build-test/sidebar-section-order-absent.txt");
    ui_set_locale("en");

    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    chat.apply_switched_session_settings_for_test(
        R"({"actor_state_summary":"Taiji","subagent_ids":["Researcher:1"],"subagents":[{"id":"Researcher:1","persona":"Researcher","parent_id":"Taiji","persistent":true,"status":"running"}]})");
    app.present();

    auto& memory = dynamic_cast<tuinator::MemoryTerminalBackend&>(app.backend());
    const std::string screen = memory.snapshot();
    TAIJI_TUI_CHECK(screen.find("THINKING") == std::string::npos);
    TAIJI_TUI_CHECK(screen.find("IDLE") != std::string::npos);
}

/// Double-clicking the primary agent must keep the standard interactive main chat view
/// (never a read-only overlay, no duplicate orange header border, prompt composer + status footer visible).
TAIJI_TUI_TEST(agent_transcript_renders_chat_layout_and_closes_on_session_switch) {
    setenv("TAIJI_SIDEBAR_ORDER_PATH", "taiji-tui/build-test/sidebar-section-order-absent.txt", 1);
    std::remove("taiji-tui/build-test/sidebar-section-order-absent.txt");
    ui_set_locale("en");

    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    chat.apply_switched_session_settings_for_test(R"({"actor_state_summary":"Taiji"})");
    chat.append_local_reply_for_test("hey, wie geht es dir", "sehr **gut**");
    app.present();

    auto& memory = dynamic_cast<tuinator::MemoryTerminalBackend&>(app.backend());
    const std::string baseline_screen = memory.snapshot();

    SidebarSectionList* agents = dynamic_cast<SidebarSectionList*>(
        tuinator::testing::find_by_selector(*app.root(), taiji::ui::test_id::kSidebarAgents));
    auto* prompt = dynamic_cast<ChatTextInput*>(
        tuinator::testing::find_by_selector(*app.root(), taiji::ui::test_id::kComposerPromptInput));
    TAIJI_TUI_CHECK(agents != nullptr);
    TAIJI_TUI_CHECK(prompt != nullptr);

    auto double_click_row = [&](int local_y) {
        tuinator::MouseEvent click;
        click.position = {agents->bounds().x + 2, agents->bounds().y + local_y};
        click.button = tuinator::MouseButton::Left;
        click.action = tuinator::MouseAction::Click;
        app.dispatch_event(click);
        app.dispatch_event(click);
    };
    double_click_row(1);
    app.present();

    // Main/root agent must NOT open a separate read-only overlay.
    TAIJI_TUI_CHECK(!chat.agent_transcript_open());
    const std::string shown = memory.snapshot();
    TAIJI_TUI_CHECK(shown.find("read-only") == std::string::npos);
    TAIJI_TUI_CHECK(shown.find("hey, wie geht es dir") != std::string::npos);
    TAIJI_TUI_CHECK(shown.find("sehr") != std::string::npos);
    TAIJI_TUI_CHECK(shown.find("gut") != std::string::npos);
    // Markdown must be rendered, not dumped verbatim as raw "**gut**".
    TAIJI_TUI_CHECK(shown.find("**gut**") == std::string::npos);
    // Must match the default main chat view (same prompt composer, same footer).
    TAIJI_TUI_CHECK(prompt->bounds().height > 0);
    TAIJI_TUI_CHECK(shown == baseline_screen);
}

/// Double-clicking the primary agent preserves ActivityLog tool clusters, TurnMetricsNote,
/// no extra orange assistant header border box, and keeps composer + status footer visible.
TAIJI_TUI_TEST(agent_transcript_preserves_activity_log_and_turn_metrics) {
    setenv("TAIJI_SIDEBAR_ORDER_PATH", "taiji-tui/build-test/sidebar-section-order-absent.txt", 1);
    std::remove("taiji-tui/build-test/sidebar-section-order-absent.txt");
    ui_set_locale("en");

    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    chat.apply_switched_session_settings_for_test(R"({"actor_state_summary":"Taiji"})");
    chat.append_local_reply_for_test("check files", "All **good**");
    // Feed two completed tool calls into turn 0's ActivityLog so the cluster summary renders "Explored ...".
    chat.apply_agent_event_for_test(R"({"type":"tool_call","tool_name":"read_file","args":"a.cpp"})");
    chat.apply_agent_event_for_test(R"({"type":"observation","tool_name":"read_file","text":"ok","duration_ms":120})");
    chat.apply_agent_event_for_test(R"({"type":"tool_call","tool_name":"grep","args":"foo"})");
    chat.apply_agent_event_for_test(R"({"type":"observation","tool_name":"grep","text":"match","duration_ms":80})");
    chat.poll_updates();
    chat.set_turn_metrics_for_test(0, "gemma4_26b", "medium", 1420, 42);
    app.present();

    auto& memory = dynamic_cast<tuinator::MemoryTerminalBackend&>(app.backend());
    const std::string before_click = memory.snapshot();

    SidebarSectionList* agents = dynamic_cast<SidebarSectionList*>(
        tuinator::testing::find_by_selector(*app.root(), taiji::ui::test_id::kSidebarAgents));
    TAIJI_TUI_CHECK(agents != nullptr);

    // Double-click Taiji (row 1 under heading).
    tuinator::MouseEvent click;
    click.position = {agents->bounds().x + 2, agents->bounds().y + 1};
    click.button = tuinator::MouseButton::Left;
    click.action = tuinator::MouseAction::Click;
    app.dispatch_event(click);
    app.dispatch_event(click);
    app.present();

    // Selecting root agent keeps the exact identical live chat view (zero drift).
    TAIJI_TUI_CHECK(!chat.agent_transcript_open());
    const std::string shown = memory.snapshot();
    TAIJI_TUI_CHECK(shown == before_click);
    TAIJI_TUI_CHECK(shown.find("read-only") == std::string::npos);
    TAIJI_TUI_CHECK(shown.find("check files") != std::string::npos);
    TAIJI_TUI_CHECK(shown.find("Explored") != std::string::npos);
    TAIJI_TUI_CHECK(shown.find("gemma4_26b") != std::string::npos);
    TAIJI_TUI_CHECK(shown.find("1.4s") != std::string::npos);
    TAIJI_TUI_CHECK(shown.find("**good**") == std::string::npos);
}

/// Async subagents stay interactive (prompt composer visible + no read-only badge),
/// while sync subagents hide the prompt composer and show read-only.
/// Cloned subagents slice inherited messages and show the subtle top divider.
TAIJI_TUI_TEST(async_subagent_is_interactive_and_clone_hides_inherited_messages) {
    setenv("TAIJI_SIDEBAR_ORDER_PATH", "taiji-tui/build-test/sidebar-section-order-absent.txt", 1);
    std::remove("taiji-tui/build-test/sidebar-section-order-absent.txt");
    ui_set_locale("en");

    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    chat.apply_switched_session_settings_for_test(
        R"({"actor_state_summary":"Taiji","subagent_ids":["AsyncWorker:1","SyncWorker:1"],"subagents":[{"id":"AsyncWorker:1","persona":"AsyncWorker","parent_id":"Taiji","persistent":true,"interactive":true,"execution_mode":"async","context_mode":"clone","display_start_index":2,"status":"idle"},{"id":"SyncWorker:1","persona":"SyncWorker","parent_id":"Taiji","persistent":true,"interactive":false,"execution_mode":"sync","context_mode":"clean","status":"done"}]})");
    chat.set_agent_transcript_view_for_test(
        "AsyncWorker:1",
        R"({"agent_id":"AsyncWorker:1","interactive":true,"execution_mode":"async","context_mode":"clone","display_start_index":2,"hidden_inherited_count":2,"messages":[{"role":"user","author":"You","content":"subagent own prompt"},{"role":"assistant","author":"AsyncWorker:1","content":"subagent **reply**"}]})");
    chat.set_agent_transcript_view_for_test(
        "SyncWorker:1",
        R"({"agent_id":"SyncWorker:1","interactive":false,"execution_mode":"sync","context_mode":"clean","hidden_inherited_count":0,"messages":[{"role":"user","author":"You","content":"sync task"},{"role":"assistant","author":"SyncWorker:1","content":"sync finished"}]})");
    chat.append_local_reply_for_test("parent secret message", "parent answer");
    app.present();

    SidebarSectionList* agents = dynamic_cast<SidebarSectionList*>(
        tuinator::testing::find_by_selector(*app.root(), taiji::ui::test_id::kSidebarAgents));
    auto* prompt = dynamic_cast<ChatTextInput*>(
        tuinator::testing::find_by_selector(*app.root(), taiji::ui::test_id::kComposerPromptInput));
    TAIJI_TUI_CHECK(agents != nullptr);
    TAIJI_TUI_CHECK(prompt != nullptr);

    auto double_click_row = [&](int local_y) {
        tuinator::MouseEvent click;
        click.position = {agents->bounds().x + 2, agents->bounds().y + local_y};
        click.button = tuinator::MouseButton::Left;
        click.action = tuinator::MouseAction::Click;
        app.dispatch_event(click);
        app.dispatch_event(click);
    };

    // Verify tree placement: SyncWorker:1 nests under Taiji (row 2), while bidirectional
    // AsyncWorker:1 renders as a top-level peer (row 3) without a tree connector.
    auto& memory = dynamic_cast<tuinator::MemoryTerminalBackend&>(app.backend());
    std::string screen = memory.snapshot();
    TAIJI_TUI_CHECK(agents->items().size() == 3);
    TAIJI_TUI_CHECK(agents->items()[0] == "Taiji");
    TAIJI_TUI_CHECK(agents->items()[1] == "SyncWorker:1");
    TAIJI_TUI_CHECK(agents->items()[2] == "AsyncWorker:1");
    {
        std::istringstream lines(screen);
        std::string line;
        bool saw_sync_nested = false;
        bool saw_async_top_level = false;
        while (std::getline(lines, line)) {
            if (line.find("SyncWorker:1") != std::string::npos) {
                saw_sync_nested = line.find("└─") != std::string::npos || line.find("├─") != std::string::npos;
            }
            if (line.find("AsyncWorker:1") != std::string::npos) {
                saw_async_top_level = line.find("└─") == std::string::npos && line.find("├─") == std::string::npos;
            }
        }
        TAIJI_TUI_CHECK(saw_sync_nested);
        TAIJI_TUI_CHECK(saw_async_top_level);
    }

    // Open AsyncWorker:1 (row 3 under heading) -> interactive + clone divider + sliced messages.
    double_click_row(3);
    app.present();

    screen = memory.snapshot();
    TAIJI_TUI_CHECK(chat.agent_transcript_open());
    TAIJI_TUI_CHECK(chat.viewed_agent_is_interactive());
    TAIJI_TUI_CHECK(prompt->bounds().height > 0);
    TAIJI_TUI_CHECK(screen.find("read-only") == std::string::npos);
    TAIJI_TUI_CHECK(screen.find("Cloned context (2 inherited messages hidden)") != std::string::npos);
    TAIJI_TUI_CHECK(screen.find("subagent own prompt") != std::string::npos);
    TAIJI_TUI_CHECK(screen.find("reply") != std::string::npos);
    TAIJI_TUI_CHECK(screen.find("**reply**") == std::string::npos);
    TAIJI_TUI_CHECK(screen.find("parent secret message") == std::string::npos);

    // Open SyncWorker:1 (row 2 under heading) -> read-only, prompt hidden, no clone divider.
    double_click_row(2);
    app.present();

    screen = memory.snapshot();
    TAIJI_TUI_CHECK(chat.agent_transcript_open());
    TAIJI_TUI_CHECK(!chat.viewed_agent_is_interactive());
    TAIJI_TUI_CHECK(prompt->bounds().height == 0);
    TAIJI_TUI_CHECK(screen.find("read-only") != std::string::npos);
    TAIJI_TUI_CHECK(screen.find("Cloned context") == std::string::npos);
    TAIJI_TUI_CHECK(screen.find("sync task") != std::string::npos);
    TAIJI_TUI_CHECK(screen.find("sync finished") != std::string::npos);

    // Escape returns to the interactive root agent view with the parent chat intact.
    tuinator::KeyPress escape;
    escape.key = tuinator::Key::Escape;
    app.dispatch_event(escape);
    app.present();

    screen = memory.snapshot();
    TAIJI_TUI_CHECK(!chat.agent_transcript_open());
    TAIJI_TUI_CHECK(chat.viewed_agent_is_interactive());
    TAIJI_TUI_CHECK(prompt->bounds().height > 0);
    TAIJI_TUI_CHECK(screen.find("parent secret message") != std::string::npos);
    TAIJI_TUI_CHECK(screen.find("read-only") == std::string::npos);
}

/// Opening a running subagent must show its live prompt, thinking, tool calls, and streamed
/// text instead of the empty Taiji logo, and continue updating as new live events arrive.
TAIJI_TUI_TEST(running_subagent_shows_live_thinking_tools_and_streaming_text) {
    setenv("TAIJI_SIDEBAR_ORDER_PATH", "taiji-tui/build-test/sidebar-section-order-absent.txt", 1);
    std::remove("taiji-tui/build-test/sidebar-section-order-absent.txt");
    ui_set_locale("en");

    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    chat.apply_switched_session_settings_for_test(R"({"actor_state_summary":"Taiji"})");
    chat.append_local_reply_for_test("parent question", "parent working");

    // Simulate a live async subagent launched while it is still running.
    chat.apply_agent_event_for_test(
        R"({"type":"subagent","text":"Researcher:1","data":{"id":"Researcher:1","persona":"Researcher","parent_id":"Taiji","status":"running","persistent":true,"interactive":true,"execution_mode":"async","context_mode":"clean","prompt":"inspect sway logs"}})");
    chat.apply_agent_event_for_test(
        R"({"type":"think_delta","text":"scanning error lines","data":{"subagent_id":"Researcher:1"}})");
    chat.apply_agent_event_for_test(
        R"({"type":"tool_call","tool_name":"read_file","args":"{\"path\":\"sway.log\"}","data":{"subagent_id":"Researcher:1"}})");
    chat.apply_agent_event_for_test(
        R"({"type":"observation","tool_name":"read_file","text":"ERR boom","duration_ms":120,"data":{"subagent_id":"Researcher:1"}})");
    chat.apply_agent_event_for_test(
        R"({"type":"message","text":"found 1 error","data":{"subagent_id":"Researcher:1","delta":true}})");
    chat.poll_updates();
    app.present();

    SidebarSectionList* agents = dynamic_cast<SidebarSectionList*>(
        tuinator::testing::find_by_selector(*app.root(), taiji::ui::test_id::kSidebarAgents));
    auto* prompt = dynamic_cast<ChatTextInput*>(
        tuinator::testing::find_by_selector(*app.root(), taiji::ui::test_id::kComposerPromptInput));
    TAIJI_TUI_CHECK(agents != nullptr);
    TAIJI_TUI_CHECK(prompt != nullptr);
    TAIJI_TUI_CHECK(agents->items().size() == 2);
    TAIJI_TUI_CHECK(agents->items()[0] == "Taiji");
    TAIJI_TUI_CHECK(agents->items()[1] == "Researcher:1");

    auto& memory = dynamic_cast<tuinator::MemoryTerminalBackend&>(app.backend());
    // Async subagent must sit at top level (no tree connector) and parent chat must stay clean.
    {
        std::istringstream lines(memory.snapshot());
        std::string line;
        bool async_top_level = false;
        while (std::getline(lines, line)) {
            if (line.find("Researcher:1") != std::string::npos) {
                async_top_level = line.find("└─") == std::string::npos && line.find("├─") == std::string::npos;
            }
        }
        TAIJI_TUI_CHECK(async_top_level);
        TAIJI_TUI_CHECK(memory.snapshot().find("sway.log") == std::string::npos);
    }

    // Double-click Researcher:1 while it is still running.
    tuinator::MouseEvent click;
    click.position = {agents->bounds().x + 2, agents->bounds().y + 2};
    click.button = tuinator::MouseButton::Left;
    click.action = tuinator::MouseAction::Click;
    app.dispatch_event(click);
    app.dispatch_event(click);
    app.present();

    std::string screen = memory.snapshot();
    TAIJI_TUI_CHECK(chat.agent_transcript_open());
    TAIJI_TUI_CHECK(chat.viewed_agent_is_interactive());
    TAIJI_TUI_CHECK(prompt->bounds().height > 0);
    TAIJI_TUI_CHECK(screen.find("inspect sway logs") != std::string::npos);
    TAIJI_TUI_CHECK(screen.find("Explored") != std::string::npos);
    TAIJI_TUI_CHECK(screen.find("found 1 error") != std::string::npos);

    // Emit another live delta while the user is watching the subagent.
    chat.apply_agent_event_for_test(
        R"({"type":"message","text":" in sway.log","data":{"subagent_id":"Researcher:1","delta":true}})");
    chat.poll_updates();
    app.present();
    screen = memory.snapshot();
    TAIJI_TUI_CHECK(screen.find("found 1 error in sway.log") != std::string::npos);
}

/// When a subagent hits an ask permission prompt, AGENTS shows ASKING instead of THINKING,
/// the parent chat is not hijacked, and opening the subagent (even read-only sync) displays
/// the permission prompt so the user can answer it.
TAIJI_TUI_TEST(subagent_permission_prompt_shows_asking_and_opens_when_selected) {
    setenv("TAIJI_SIDEBAR_ORDER_PATH", "taiji-tui/build-test/sidebar-section-order-absent.txt", 1);
    std::remove("taiji-tui/build-test/sidebar-section-order-absent.txt");
    ui_set_locale("en");

    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    chat.apply_switched_session_settings_for_test(R"({"actor_state_summary":"Taiji"})");
    chat.append_local_reply_for_test("parent question", "parent answer");

    chat.apply_agent_event_for_test(
        R"({"type":"subagent","text":"Writer:1","data":{"id":"Writer:1","persona":"Writer","parent_id":"Taiji","status":"running","persistent":false,"interactive":false,"execution_mode":"sync","context_mode":"clone","prompt":"create report.txt"}})");
    chat.apply_agent_event_for_test(
        R"({"type":"user_prompt","is_ask_user":true,"data":{"subagent_id":"Writer:1","request_id":"req-sub-1","questions":[{"header":"Permission","question":"Allow write_file to use report.txt?","options":[{"id":"allow","label":"Allow"},{"id":"deny","label":"Deny"}],"custom":false}]}})");
    chat.poll_updates();
    app.present();

    auto& memory = dynamic_cast<tuinator::MemoryTerminalBackend&>(app.backend());
    std::string screen = memory.snapshot();
    TAIJI_TUI_CHECK(screen.find("ASKING") != std::string::npos);
    TAIJI_TUI_CHECK(screen.find("Allow write_file to use report.txt?") == std::string::npos);

    // Even if a subsequent observation/running event arrives while waiting for the user, keep ASKING.
    chat.apply_agent_event_for_test(
        R"({"type":"subagent","text":"Writer:1","data":{"id":"Writer:1","parent_id":"Taiji","status":"running"}})");
    chat.poll_updates();
    app.present();
    screen = memory.snapshot();
    TAIJI_TUI_CHECK(screen.find("ASKING") != std::string::npos);

    // Double-click Writer:1 (row 2 under heading) -> shows prompt + permission prompt even though sync is read-only.
    SidebarSectionList* agents = dynamic_cast<SidebarSectionList*>(
        tuinator::testing::find_by_selector(*app.root(), taiji::ui::test_id::kSidebarAgents));
    TAIJI_TUI_CHECK(agents != nullptr);
    tuinator::MouseEvent click;
    click.position = {agents->bounds().x + 2, agents->bounds().y + 2};
    click.button = tuinator::MouseButton::Left;
    click.action = tuinator::MouseAction::Click;
    app.dispatch_event(click);
    app.dispatch_event(click);
    app.present();

    screen = memory.snapshot();
    TAIJI_TUI_CHECK(chat.agent_transcript_open());
    TAIJI_TUI_CHECK(screen.find("create report.txt") != std::string::npos);
    TAIJI_TUI_CHECK(screen.find("PERMISSION · WRITE") != std::string::npos);
    TAIJI_TUI_CHECK(screen.find("Allow write_file to use report.txt?") == std::string::npos);
    TAIJI_TUI_CHECK(screen.find("[y] Allow") != std::string::npos);
    TAIJI_TUI_CHECK(screen.find("[n] Deny") != std::string::npos);
}

/// Spawning a subagent renders a clickable row inside the parent chat stream; clicking it
/// jumps directly to that subagent's live view (useful when it is blocking or ASKING).
TAIJI_TUI_TEST(spawned_subagent_row_in_chat_is_clickable_and_opens_agent) {
    setenv("TAIJI_SIDEBAR_ORDER_PATH", "taiji-tui/build-test/sidebar-section-order-absent.txt", 1);
    std::remove("taiji-tui/build-test/sidebar-section-order-absent.txt");
    ui_set_locale("en");

    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    chat.apply_switched_session_settings_for_test(R"({"actor_state_summary":"Taiji"})");
    chat.append_local_reply_for_test("delegate this", "");

    chat.apply_agent_event_for_test(
        R"({"type":"subagent","text":"Writer:1","data":{"id":"Writer:1","persona":"Writer","parent_id":"Taiji","status":"running","persistent":false,"interactive":false,"execution_mode":"sync","context_mode":"clone","prompt":"write changelog.md"}})");
    chat.poll_updates();
    app.present();

    auto& memory = dynamic_cast<tuinator::MemoryTerminalBackend&>(app.backend());
    const std::string screen = memory.snapshot();
    TAIJI_TUI_CHECK(screen.find("Subagent Writer:1") != std::string::npos);

    // Find the row in the middle chat pane (between left sidebar ~x=28 and right sidebar ~x=112).
    int target_x = -1;
    int target_y = -1;
    const auto& cells = memory.cells();
    for (int y = 0; y < static_cast<int>(cells.size()); ++y) {
        std::string row;
        for (const auto& cell : cells[static_cast<std::size_t>(y)]) {
            row.push_back(cell.ch);
        }
        const std::size_t pos = row.find("Subagent Writer:1", 26);
        if (pos != std::string::npos && pos < 105) {
            target_x = static_cast<int>(pos) + 2;
            target_y = y;
            break;
        }
    }
    TAIJI_TUI_CHECK(target_x >= 0 && target_y >= 0);

    if (target_x >= 0 && target_y >= 0) {
        tuinator::MouseEvent press;
        press.position = {target_x, target_y};
        press.button = tuinator::MouseButton::Left;
        press.action = tuinator::MouseAction::Press;
        press.left_pressed = true;
        app.dispatch_event(press);
        tuinator::MouseEvent release = press;
        release.action = tuinator::MouseAction::Release;
        release.left_pressed = false;
        app.dispatch_event(release);
        app.present();
    }

    TAIJI_TUI_CHECK(chat.agent_transcript_open());
    TAIJI_TUI_CHECK(chat.agent_transcript_title() == "Writer:1");
    TAIJI_TUI_CHECK(memory.snapshot().find("write changelog.md") != std::string::npos);
}

/// Agent-to-agent messages show up in both the sender's and receiver's chat views.
TAIJI_TUI_TEST(agent_message_renders_in_sender_and_receiver_views) {
    setenv("TAIJI_SIDEBAR_ORDER_PATH", "taiji-tui/build-test/sidebar-section-order-absent.txt", 1);
    std::remove("taiji-tui/build-test/sidebar-section-order-absent.txt");
    ui_set_locale("en");

    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    chat.apply_switched_session_settings_for_test(
        R"({"actor_state_summary":"Taiji","subagent_ids":["Worker:1"],"subagents":[{"id":"Worker:1","persona":"Worker","parent_id":"Taiji","persistent":true,"interactive":true,"execution_mode":"async","context_mode":"clean","status":"idle"}]})");
    chat.append_local_reply_for_test("coordinate", "working");

    chat.apply_agent_event_for_test(
        R"({"type":"agent_message","text":"check tests please","data":{"from":"Taiji","to":"Worker:1","subagent_id":"Taiji"}})");
    chat.poll_updates();
    app.present();

    auto& memory = dynamic_cast<tuinator::MemoryTerminalBackend&>(app.backend());
    TAIJI_TUI_CHECK(memory.snapshot().find("check tests please") != std::string::npos);
    TAIJI_TUI_CHECK(memory.snapshot().find("Worker:1") != std::string::npos);

    // Open Worker:1 (row 2 under heading) and verify it received the message.
    SidebarSectionList* agents = dynamic_cast<SidebarSectionList*>(
        tuinator::testing::find_by_selector(*app.root(), taiji::ui::test_id::kSidebarAgents));
    TAIJI_TUI_CHECK(agents != nullptr);
    tuinator::MouseEvent click;
    click.position = {agents->bounds().x + 2, agents->bounds().y + 2};
    click.button = tuinator::MouseButton::Left;
    click.action = tuinator::MouseAction::Click;
    app.dispatch_event(click);
    app.dispatch_event(click);
    app.present();

    TAIJI_TUI_CHECK(chat.agent_transcript_open());
    TAIJI_TUI_CHECK(memory.snapshot().find("check tests please") != std::string::npos);
    TAIJI_TUI_CHECK(memory.snapshot().find("from Taiji") != std::string::npos);
}

/// An agent_message delivered to an IDLE subagent that already has a persisted transcript
/// must still appear when the user opens that subagent.
TAIJI_TUI_TEST(agent_message_persists_when_opening_idle_existing_subagent) {
    setenv("TAIJI_SIDEBAR_ORDER_PATH", "taiji-tui/build-test/sidebar-section-order-absent.txt", 1);
    std::remove("taiji-tui/build-test/sidebar-section-order-absent.txt");
    ui_set_locale("en");

    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    chat.apply_switched_session_settings_for_test(
        R"({"actor_state_summary":"Taiji","subagent_ids":["Worker:1"],"subagents":[{"id":"Worker:1","persona":"Worker","parent_id":"Taiji","persistent":true,"interactive":true,"execution_mode":"async","context_mode":"clean","status":"idle"}]})");
    chat.set_agent_transcript_view_for_test(
        "Worker:1",
        R"({"agent_id":"Worker:1","interactive":true,"execution_mode":"async","context_mode":"clean","hidden_inherited_count":0,"messages":[{"role":"user","author":"You","content":"initial task"},{"role":"assistant","author":"Worker:1","content":"initial reply"}]})");
    app.present();

    chat.apply_agent_event_for_test(
        R"({"type":"agent_message","text":"ping from parent","data":{"from":"Taiji","to":"Worker:1","subagent_id":"Taiji"}})");
    chat.poll_updates();
    app.present();

    SidebarSectionList* agents = dynamic_cast<SidebarSectionList*>(
        tuinator::testing::find_by_selector(*app.root(), taiji::ui::test_id::kSidebarAgents));
    TAIJI_TUI_CHECK(agents != nullptr);
    tuinator::MouseEvent click;
    click.position = {agents->bounds().x + 2, agents->bounds().y + 2};
    click.button = tuinator::MouseButton::Left;
    click.action = tuinator::MouseAction::Click;
    app.dispatch_event(click);
    app.dispatch_event(click);
    app.present();

    auto& memory = dynamic_cast<tuinator::MemoryTerminalBackend&>(app.backend());
    const std::string screen = memory.snapshot();
    TAIJI_TUI_CHECK(chat.agent_transcript_open());
    TAIJI_TUI_CHECK(screen.find("initial task") != std::string::npos);
    TAIJI_TUI_CHECK(screen.find("ping from parent") != std::string::npos);
    TAIJI_TUI_CHECK(screen.find("from Taiji") != std::string::npos);
}

/// Agent messages distinguish expect_reply and automatic replies in their row labels.
TAIJI_TUI_TEST(agent_message_labels_show_expect_reply_and_reply) {
    setenv("TAIJI_SIDEBAR_ORDER_PATH", "taiji-tui/build-test/sidebar-section-order-absent.txt", 1);
    std::remove("taiji-tui/build-test/sidebar-section-order-absent.txt");
    ui_set_locale("en");

    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 60}));
    ChatApp chat(app);
    chat.set_root();
    chat.apply_switched_session_settings_for_test(
        R"({"actor_state_summary":"Taiji","subagent_ids":["Worker:1"],"subagents":[{"id":"Worker:1","persona":"Worker","parent_id":"Taiji","persistent":true,"interactive":true,"execution_mode":"async","context_mode":"clean","status":"idle"}]})");
    chat.append_local_reply_for_test("coordinate", "working");

    chat.apply_agent_event_for_test(
        R"({"type":"agent_message","text":"need status","data":{"from":"Taiji","to":"Worker:1","expect_reply":true,"subagent_id":"Taiji"}})");
    chat.apply_agent_event_for_test(
        R"({"type":"agent_message","text":"all green","data":{"from":"Worker:1","to":"Taiji","is_reply":true,"expect_reply":false,"subagent_id":"Worker:1"}})");
    chat.apply_agent_event_for_test(
        R"({"type":"agent_message","text":"summary for user","data":{"from":"Taiji","to":"","is_reply":true,"expect_reply":false}})");
    chat.poll_updates();
    app.present();

    auto& memory = dynamic_cast<tuinator::MemoryTerminalBackend&>(app.backend());
    const std::string screen = memory.snapshot();
    TAIJI_TUI_CHECK(screen.find("expects reply") != std::string::npos);
    TAIJI_TUI_CHECK(screen.find("Reply from Worker:1") != std::string::npos);
    TAIJI_TUI_CHECK(screen.find("summary for user") != std::string::npos);
}

/// Primary agent shows ASKING instead of IDLE/THINKING/WAITING on live user_prompt
/// (permission or ask_user) and returns out of ASKING when rejected with Esc.
TAIJI_TUI_TEST(primary_agent_shows_asking_on_live_prompt_and_clears_on_reject) {
    setenv("TAIJI_SIDEBAR_ORDER_PATH", "taiji-tui/build-test/sidebar-section-order-absent.txt", 1);
    std::remove("taiji-tui/build-test/sidebar-section-order-absent.txt");
    ui_set_locale("en");

    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    chat.apply_switched_session_settings_for_test(R"({"actor_state_summary":"Taiji"})");
    chat.append_local_reply_for_test("save this", "");
    chat.set_worker_busy_for_test(true);

    // ask_user tool call itself should show ASKING rather than WAITING.
    chat.apply_agent_event_for_test(R"({"type":"tool_call","tool_name":"ask_user","is_ask_user":true})");
    chat.poll_updates();
    app.present();

    auto& memory = dynamic_cast<tuinator::MemoryTerminalBackend&>(app.backend());
    std::string screen = memory.snapshot();
    TAIJI_TUI_CHECK(screen.find("ASKING") != std::string::npos);

    // Live permission user_prompt without subagent_id belongs to primary agent -> stays ASKING.
    chat.apply_agent_event_for_test(
        R"({"type":"user_prompt","is_ask_user":true,"data":{"request_id":"req-main-1","questions":[{"header":"Permission","action":"memory_remember","resource":"user likes coffee","question":"Allow memory_remember?","options":[{"id":"allow","label":"Allow"},{"id":"deny","label":"Deny"}],"custom":false}]}})");
    chat.poll_updates();
    app.present();

    screen = memory.snapshot();
    TAIJI_TUI_CHECK(screen.find("ASKING") != std::string::npos);
    TAIJI_TUI_CHECK(screen.find("IDLE") == std::string::npos);

    // Even if an observation event arrives while the prompt is open, keep ASKING.
    chat.apply_agent_event_for_test(R"({"type":"observation","tool_name":"read_file","text":"ok"})");
    chat.poll_updates();
    app.present();

    screen = memory.snapshot();
    TAIJI_TUI_CHECK(screen.find("ASKING") != std::string::npos);

    // Rejecting via Esc clears the pending prompt and exits ASKING.
    tuinator::KeyPress esc;
    esc.key = tuinator::Key::Escape;
    app.dispatch_event(esc);
    app.present();

    screen = memory.snapshot();
    TAIJI_TUI_CHECK(screen.find("ASKING") == std::string::npos);
}

/// Restored pending permission on the main agent shows ASKING instead of IDLE in AGENTS,
/// survives settings refreshes, and returns to IDLE when dismissed with Esc.
TAIJI_TUI_TEST(restored_pending_permission_shows_asking_instead_of_idle) {
    setenv("TAIJI_SIDEBAR_ORDER_PATH", "taiji-tui/build-test/sidebar-section-order-absent.txt", 1);
    std::remove("taiji-tui/build-test/sidebar-section-order-absent.txt");
    ui_set_locale("en");

    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    chat.apply_switched_session_settings_for_test(R"({"actor_state_summary":"Taiji"})");
    chat.apply_restored_permission_for_test("req-restored-1", "memory_remember", "test memory");
    app.present();

    auto& memory = dynamic_cast<tuinator::MemoryTerminalBackend&>(app.backend());
    std::string screen = memory.snapshot();
    TAIJI_TUI_CHECK(screen.find("ASKING") != std::string::npos);
    TAIJI_TUI_CHECK(screen.find("IDLE") == std::string::npos);

    // Dismissing with Esc clears ASKING and returns the primary agent to IDLE.
    tuinator::KeyPress esc;
    esc.key = tuinator::Key::Escape;
    app.dispatch_event(esc);
    app.present();

    screen = memory.snapshot();
    TAIJI_TUI_CHECK(screen.find("ASKING") == std::string::npos);
    TAIJI_TUI_CHECK(screen.find("IDLE") != std::string::npos);
}

/// Both async subagents and persisted status:"asking" subagents display ASKING in AGENTS,
/// and ask_user tool calls from subagents show ASKING instead of WAITING.
TAIJI_TUI_TEST(subagents_show_asking_for_ask_user_async_and_persisted_status) {
    setenv("TAIJI_SIDEBAR_ORDER_PATH", "taiji-tui/build-test/sidebar-section-order-absent.txt", 1);
    std::remove("taiji-tui/build-test/sidebar-section-order-absent.txt");
    ui_set_locale("en");

    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    chat.apply_switched_session_settings_for_test(
        R"({"actor_state_summary":"Taiji","subagent_ids":["Worker:1","Reader:1"],"subagents":[{"id":"Worker:1","persona":"Worker","parent_id":"Taiji","persistent":true,"interactive":true,"execution_mode":"async","status":"asking"},{"id":"Reader:1","persona":"Reader","parent_id":"Taiji","persistent":false,"interactive":false,"execution_mode":"sync","status":"idle"}]})");
    app.present();

    auto& memory = dynamic_cast<tuinator::MemoryTerminalBackend&>(app.backend());
    std::string screen = memory.snapshot();
    TAIJI_TUI_CHECK(screen.find("ASKING") != std::string::npos);

    // Sync subagent issuing ask_user tool call also switches to ASKING instead of WAITING.
    chat.apply_agent_event_for_test(
        R"({"type":"tool_call","tool_name":"ask_user","is_ask_user":true,"data":{"subagent_id":"Reader:1"}})");
    chat.poll_updates();
    app.present();

    screen = memory.snapshot();
    const std::size_t first = screen.find("ASKING");
    TAIJI_TUI_CHECK(first != std::string::npos);
    TAIJI_TUI_CHECK(screen.find("ASKING", first + 6) != std::string::npos);
}

/// Live ask_user (non-Permission) prompt on the primary agent replaces the left sidebar
/// generating spinner with the amber warning icon (⚠) and clears it when rejected.
TAIJI_TUI_TEST(primary_agent_ask_user_shows_warning_badge_in_left_sidebar) {
    setenv("TAIJI_SIDEBAR_ORDER_PATH", "taiji-tui/build-test/sidebar-section-order-absent.txt", 1);
    std::remove("taiji-tui/build-test/sidebar-section-order-absent.txt");
    ui_set_locale("en");

    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    chat.set_sidebar_session_for_test("sess-q1", "SauerteigChat", true);
    chat.set_worker_busy_for_test(true);
    app.present();

    auto& memory = dynamic_cast<tuinator::MemoryTerminalBackend&>(app.backend());
    TAIJI_TUI_CHECK(memory.snapshot().find("⚠") == std::string::npos);

    chat.apply_agent_event_for_test(
        R"json({"type":"user_prompt","is_ask_user":true,"data":{"request_id":"req-q-sidebar","questions":[{"header":"Größtes Risiko","question":"Was ist das größte Risiko?","options":[{"label":"A (Recommended)"},{"label":"B"}],"custom":true}]}})json");
    chat.poll_updates();
    app.present();

    bool found_warn = false;
    for (const auto& row : memory.cells()) {
        for (const auto& cell : row) {
            if (cell.glyph == "⚠" && cell.style.foreground_rgb.has_value() &&
                *cell.style.foreground_rgb == ui_status_warn()) {
                found_warn = true;
            }
        }
    }
    TAIJI_TUI_CHECK(found_warn);

    // Dismissing via Esc clears the warning icon in the left sidebar.
    tuinator::KeyPress esc;
    esc.key = tuinator::Key::Escape;
    app.dispatch_event(esc);
    app.present();

    bool still_warn = false;
    for (const auto& row : memory.cells()) {
        for (const auto& cell : row) {
            if (cell.glyph == "⚠") {
                still_warn = true;
            }
        }
    }
    TAIJI_TUI_CHECK(!still_warn);
}

/// Selecting or opening a subagent updates CONTEXT, CAPABILITIES (Tools/MCP/Skills/Decisions),
/// AGENT STATE, and TODOS to that agent's data; returning to root restores root data.
TAIJI_TUI_TEST(switching_agent_scopes_all_right_sidebar_panels) {
    setenv("TAIJI_SIDEBAR_ORDER_PATH", "taiji-tui/build-test/sidebar-section-order-absent.txt", 1);
    std::remove("taiji-tui/build-test/sidebar-section-order-absent.txt");
    ui_set_locale("en");

    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    chat.apply_switched_session_settings_for_test(
        R"json({"template_display_name":"Taiji","actor_state_summary":"Taiji · status: lead\nResearcher:1 · mode: deep","subagents":[{"id":"Researcher:1","persona":"Researcher","parent_id":"Taiji","persistent":true,"execution_mode":"async","context_mode":"clean","status":"idle"}]})json");
    chat.set_agent_sidebar_for_test(
        "Taiji",
        R"json({"agent_id":"Taiji","is_root":true,"model":"root-model","context_tokens":12000,"context_window":128000,"context_used_pct":9.4,"estimated_cost_usd":0.12,"breakdown":[{"id":"system","label":"System","tokens":2000},{"id":"chat","label":"Chat","tokens":10000}],"tools_available":["read_file","shell"],"tool_counts":{"shell":2},"mcp_servers":["github"],"skills_active":["git"],"skills_available":["git","docs"],"decisions":["arch"],"todos":"[>] Root task","actor_state":"status: lead"})json");
    chat.set_agent_sidebar_for_test(
        "Researcher:1",
        R"json({"agent_id":"Researcher:1","is_root":false,"model":"sub-model","context_tokens":1500,"context_window":64000,"context_used_pct":2.3,"estimated_cost_usd":0.0,"breakdown":[{"id":"system","label":"System","tokens":300},{"id":"tools","label":"Tools","tokens":1200,"count":1}],"tools_available":["read_file"],"tool_counts":{"read_file":3},"mcp_servers":[],"skills_active":[],"skills_available":[],"decisions":[],"todos":"[ ] Sub task","actor_state":"mode: deep"})json");

    ContextPanel* ctx_panel = dynamic_cast<ContextPanel*>(
        tuinator::testing::find_by_selector(*app.root(), taiji::ui::test_id::kContextPanel));
    SidebarSectionList* tools = dynamic_cast<SidebarSectionList*>(
        tuinator::testing::find_by_selector(*app.root(), taiji::ui::test_id::kSidebarTools));
    McpServerList* mcp = dynamic_cast<McpServerList*>(
        tuinator::testing::find_by_selector(*app.root(), taiji::ui::test_id::kSidebarMcp));
    SidebarSectionList* skills = dynamic_cast<SidebarSectionList*>(
        tuinator::testing::find_by_selector(*app.root(), taiji::ui::test_id::kSidebarSkills));
    SidebarSectionList* decisions = dynamic_cast<SidebarSectionList*>(
        tuinator::testing::find_by_selector(*app.root(), taiji::ui::test_id::kSidebarDecisions));
    SidebarSectionList* agents = dynamic_cast<SidebarSectionList*>(
        tuinator::testing::find_by_selector(*app.root(), taiji::ui::test_id::kSidebarAgents));
    SidebarKvRow* state = actor_state_row(app);
    SessionTodoPanel* todos = dynamic_cast<SessionTodoPanel*>(
        tuinator::testing::find_by_selector(*app.root(), taiji::ui::test_id::kSessionTodoPanel));

    TAIJI_TUI_CHECK(ctx_panel != nullptr);
    TAIJI_TUI_CHECK(tools != nullptr);
    TAIJI_TUI_CHECK(mcp != nullptr);
    TAIJI_TUI_CHECK(skills != nullptr);
    TAIJI_TUI_CHECK(decisions != nullptr);
    TAIJI_TUI_CHECK(agents != nullptr);
    TAIJI_TUI_CHECK(state != nullptr);
    TAIJI_TUI_CHECK(todos != nullptr);

    chat.select_sidebar_agent_for_test(1);
    app.present();

    if (ctx_panel != nullptr) {
        TAIJI_TUI_CHECK(ctx_panel->tokens() == 1500);
        TAIJI_TUI_CHECK(ctx_panel->context_window() == 64000);
        TAIJI_TUI_CHECK(ctx_panel->model_label() == "sub-model");
        TAIJI_TUI_CHECK(ctx_panel->breakdown().size() == 2);
    }
    if (tools != nullptr) {
        TAIJI_TUI_CHECK(tools->rich_items().size() == 1);
        if (tools->rich_items().size() == 1) {
            TAIJI_TUI_CHECK(tools->rich_items()[0].id == "read_file");
            TAIJI_TUI_CHECK(tools->rich_items()[0].label == "read_file ·3");
        }
    }
    if (mcp != nullptr) {
        TAIJI_TUI_CHECK(mcp->servers().empty());
    }
    if (skills != nullptr) {
        TAIJI_TUI_CHECK(skills->items().empty());
    }
    if (decisions != nullptr) {
        TAIJI_TUI_CHECK(decisions->items().empty());
    }
    if (state != nullptr) {
        TAIJI_TUI_CHECK(state->detail() == "mode: deep");
    }
    if (todos != nullptr) {
        TAIJI_TUI_CHECK(todos->items().size() == 1);
        if (todos->items().size() == 1) {
            TAIJI_TUI_CHECK(todos->items()[0].task == "Sub task");
        }
    }

    // Live tool call on subagent updates subagent's count without affecting root.
    chat.apply_agent_event_for_test(
        R"json({"type":"tool_call","tool_name":"read_file","args":"{}","data":{"subagent_id":"Researcher:1"}})json");
    chat.poll_updates();
    if (tools != nullptr && tools->rich_items().size() == 1) {
        TAIJI_TUI_CHECK(tools->rich_items()[0].label == "read_file ·4");
    }

    // Return to root agent: all root panels restored!
    chat.select_sidebar_agent_for_test(0);
    app.present();

    if (ctx_panel != nullptr) {
        TAIJI_TUI_CHECK(ctx_panel->tokens() == 12000);
        TAIJI_TUI_CHECK(ctx_panel->context_window() == 128000);
        TAIJI_TUI_CHECK(ctx_panel->model_label() == "root-model");
    }
    if (tools != nullptr) {
        TAIJI_TUI_CHECK(tools->rich_items().size() == 2);
    }
    if (mcp != nullptr) {
        TAIJI_TUI_CHECK(mcp->servers().size() == 1);
    }
    if (skills != nullptr) {
        TAIJI_TUI_CHECK(skills->items().size() == 2);
    }
    if (decisions != nullptr) {
        TAIJI_TUI_CHECK(decisions->items().size() == 1);
    }
    if (state != nullptr) {
        TAIJI_TUI_CHECK(state->detail() == "status: lead");
    }
    if (todos != nullptr) {
        TAIJI_TUI_CHECK(todos->items().size() == 1);
        if (todos->items().size() == 1) {
            TAIJI_TUI_CHECK(todos->items()[0].task == "Root task");
        }
    }

    // Opening the subagent chat view (double-click / open_agent_view) also selects & scopes sidebar!
    chat.open_agent_view_for_test("Researcher:1");
    app.present();
    if (agents != nullptr) {
        TAIJI_TUI_CHECK(agents->selected_index() == 1);
    }
    if (ctx_panel != nullptr) {
        TAIJI_TUI_CHECK(ctx_panel->tokens() == 1500);
    }
    if (todos != nullptr && todos->items().size() == 1) {
        TAIJI_TUI_CHECK(todos->items()[0].task == "Sub task");
    }

    // Closing the subagent chat view restores root selection & root sidebar!
    chat.close_agent_view_for_test();
    app.present();
    if (agents != nullptr) {
        TAIJI_TUI_CHECK(agents->selected_index() == 0);
    }
    if (ctx_panel != nullptr) {
        TAIJI_TUI_CHECK(ctx_panel->tokens() == 12000);
    }
    if (todos != nullptr && todos->items().size() == 1) {
        TAIJI_TUI_CHECK(todos->items()[0].task == "Root task");
    }
}

TAIJI_TUI_TEST(agents_selected_row_matches_active_chat_colors) {
    setenv("TAIJI_SIDEBAR_ORDER_PATH", "taiji-tui/build-test/sidebar-section-order-absent.txt", 1);
    std::remove("taiji-tui/build-test/sidebar-section-order-absent.txt");
    ui_set_locale("en");

    auto check_theme = [](const char* theme_id) {
        tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
        ui_apply_stylesheet(app, theme_id);
        SidebarSectionList agents(ui_app_theme());
        agents.set_title("AGENTS");
        agents.set_selected_accent_bar(true);
        agents.set_rich_items({
            SidebarListItem{.id = "Taiji", .label = "Taiji", .status_text = "IDLE", .status_kind = "idle"},
            SidebarListItem{.id = "Worker:1", .label = "Worker:1", .status_text = "DONE", .status_kind = "done"},
        });
        agents.set_selected_index(0);
        agents.layout({0, 0, 28, 6});

        auto& memory = dynamic_cast<tuinator::MemoryTerminalBackend&>(app.backend());
        memory.begin_frame();
        tuinator::Canvas canvas(memory);
        canvas.set_glyphs(ui_app_theme().glyphs);
        tuinator::PaintContext ctx{canvas, ui_app_theme()};
        agents.paint(ctx);
        memory.end_frame();

        const tuinator::Rgb expected_bg = ui_lerp_rgb(ui_sidebar_bg(), ui_text(), 0.08);
        const tuinator::Rgb expected_fg =
            ui_resolve_panel_text(
                [&]() {
                    tuinator::Style s = ui_app_theme().label;
                    s.bold = true;
                    s.background_rgb = expected_bg;
                    s.foreground_rgb = ui_lerp_rgb(ui_list_active_fg(), ui_session_active_bar(), 0.45);
                    return s;
                }(),
                expected_bg)
                .foreground_rgb.value_or(tuinator::Rgb{});

        // Row y=1 is the selected "Taiji" row: x=0 is "▎", label starts at x=3 ("●" at x=1, space at x=2).
        const auto& row = memory.cells()[1];
        const auto& bar_cell = row[0];
        const auto& label_cell = row[3];
        TAIJI_TUI_CHECK(memory.snapshot().find("▎") != std::string::npos);
        TAIJI_TUI_CHECK(bar_cell.style.bold);
        TAIJI_TUI_CHECK(bar_cell.style.foreground_rgb.has_value() &&
                        *bar_cell.style.foreground_rgb == ui_session_active_bar());
        TAIJI_TUI_CHECK(bar_cell.style.background_rgb.has_value() && *bar_cell.style.background_rgb == expected_bg);
        TAIJI_TUI_CHECK(label_cell.style.bold);
        TAIJI_TUI_CHECK(label_cell.style.background_rgb.has_value() && *label_cell.style.background_rgb == expected_bg);
        TAIJI_TUI_CHECK(label_cell.style.foreground_rgb.has_value() && *label_cell.style.foreground_rgb == expected_fg);
    };

    check_theme("dark");
    check_theme("nord");
}
