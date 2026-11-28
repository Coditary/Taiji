#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/core/application.hpp>
#include <tuinator/core/event.hpp>
#include <tuinator/testing/widget_query.hpp>

#include "chat_app.hpp"
#include "sidebar_kv_row.hpp"
#include "sidebar_section_list.hpp"
#include "support/test_harness.hpp"
#include "ui_locale.hpp"
#include "ui_test_ids.hpp"

#include <cstdlib>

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
    SidebarKvRow* row = actor_state_row(app);
    TAIJI_TUI_CHECK(row != nullptr);
    TAIJI_TUI_CHECK(row->title() == "AGENT STATE");
    TAIJI_TUI_CHECK(row->title() != "Actor state");
    TAIJI_TUI_CHECK(row->title() != "AGENTS");

    ui_set_locale("de");
    tuinator::Application app_de(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat_de(app_de);
    chat_de.set_root();
    SidebarKvRow* row_de = actor_state_row(app_de);
    TAIJI_TUI_CHECK(row_de != nullptr);
    TAIJI_TUI_CHECK(row_de->title() == "AGENTENSTATUS");
    TAIJI_TUI_CHECK(row_de->title() != "Actor state");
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
