#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/core/application.hpp>
#include <tuinator/testing/widget_query.hpp>

#include "chat_app.hpp"
#include "sidebar_kv_row.hpp"
#include "support/test_harness.hpp"
#include "ui_test_ids.hpp"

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
