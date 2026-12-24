#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/core/application.hpp>
#include <tuinator/core/event.hpp>
#include <tuinator/testing/widget_query.hpp>

#include "chat_app.hpp"
#include "chat_input.hpp"
#include "sidebar_kv_row.hpp"
#include "sidebar_section_list.hpp"
#include "support/test_harness.hpp"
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
