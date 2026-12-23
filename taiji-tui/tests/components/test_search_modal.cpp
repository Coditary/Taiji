#include <tuinator/testing/app_driver.hpp>
#include <tuinator/testing/widget_query.hpp>

#include "search_modal.hpp"
#include "session_sidebar.hpp"
#include "support/test_harness.hpp"
#include "ui_test_ids.hpp"

TAIJI_TUI_TEST(session_sidebar_exposes_search_button_below_new_chat) {
    bool opened = false;
    auto nav = std::make_unique<SessionSidebar>(
        tuinator::dark_theme(),
        [](const std::string&, const std::string&) {},
        [](const std::string&) {},
        nullptr, []() {}, []() {}, []() {});
    nav->set_open_search_handler([&]() { opened = true; });
    nav->set_width_hint(32);
    nav->apply_list_json(R"json({"current_project":"","current_session":"","folders":[],"projects":[],"chats":[]})json");
    tuinator::testing::AppDriver driver({36, 16}, std::move(nav));
    driver.present();

    auto* new_btn = tuinator::testing::find_by_selector(driver.root(), taiji::ui::test_id::kSessionSidebarPrimaryNewChat);
    auto* search_btn = tuinator::testing::find_by_selector(driver.root(), taiji::ui::test_id::kSessionSidebarSearch);
    TAIJI_TUI_CHECK(new_btn != nullptr);
    TAIJI_TUI_CHECK(search_btn != nullptr);
    TAIJI_TUI_CHECK(search_btn->bounds().y == new_btn->bounds().y + 1);

    const std::string snap = driver.snapshot_text();
    TAIJI_TUI_CHECK(snap.find("Search") != std::string::npos);

    driver.click(taiji::ui::test_id::kSessionSidebarSearch);
    TAIJI_TUI_CHECK(opened);
}

TAIJI_TUI_TEST(search_modal_filters_navigates_selects_and_closes_on_escape) {
    std::string last_query;
    std::string selected_root;
    std::string selected_id;
    bool closed = false;

    auto modal = std::make_unique<SearchModal>(tuinator::dark_theme());
    modal->set_search_fn([&](const std::string& q) {
        last_query = q;
        std::vector<SearchModal::Hit> out;
        if (q.empty() || q.find("docker") != std::string::npos) {
            out.push_back(SearchModal::Hit{
                .project_root = "user:chats",
                .group_name = "CHATS",
                .domain = "chats",
                .session_id = "c-1",
                .session_name = "Quick Note",
                .model = "gemma4_26b",
                .role = "assistant",
                .snippet = "Restart nginx inside docker compose.",
                .match_kind = "content",
                .updated_at = "2026-12-23T23:00:00Z",
            });
        }
        if (q.empty() || q.find("f:leo") != std::string::npos) {
            out.push_back(SearchModal::Hit{
                .project_root = "/home/Leodoras",
                .group_name = "Leodoras",
                .domain = "folders",
                .session_id = "f-1",
                .session_name = "Server Setup",
                .match_kind = "title",
                .updated_at = "2026-12-23T22:00:00Z",
            });
        }
        return out;
    });
    modal->set_on_select([&](const std::string& root, const std::string& id) {
        selected_root = root;
        selected_id = id;
    });
    modal->set_on_close([&]() { closed = true; });
    SearchModal* ptr = modal.get();

    tuinator::testing::AppDriver driver({92, 26}, std::move(modal));
    ptr->open();
    driver.present();

    const std::string initial = driver.snapshot_text();
    TAIJI_TUI_CHECK(initial.find("Quick Note") != std::string::npos);
    TAIJI_TUI_CHECK(initial.find("[CHATS]") != std::string::npos);
    TAIJI_TUI_CHECK(initial.find("Server Setup") != std::string::npos);
    TAIJI_TUI_CHECK(initial.find("[Leodoras]") != std::string::npos);
    TAIJI_TUI_CHECK(initial.find("[f:folder]") != std::string::npos);

    // Type "docker" and verify live query updates and snippet appears.
    for (const char ch : std::string("docker")) {
        tuinator::KeyPress kp;
        kp.character = ch;
        ptr->handle_event(kp);
    }
    driver.present();
    TAIJI_TUI_CHECK(last_query == "docker");
    const std::string filtered = driver.snapshot_text();
    TAIJI_TUI_CHECK(filtered.find("Quick Note") != std::string::npos);
    TAIJI_TUI_CHECK(filtered.find("docker compose") != std::string::npos);
    TAIJI_TUI_CHECK(filtered.find("Server Setup") == std::string::npos);

    // Enter selects the hit and closes the modal.
    tuinator::KeyPress enter;
    enter.key = tuinator::Key::Enter;
    ptr->handle_event(enter);
    TAIJI_TUI_CHECK(selected_root == "user:chats");
    TAIJI_TUI_CHECK(selected_id == "c-1");
    TAIJI_TUI_CHECK(!ptr->is_open());
    TAIJI_TUI_CHECK(closed);

    // Reopen and close with Escape.
    closed = false;
    ptr->open();
    tuinator::KeyPress esc;
    esc.key = tuinator::Key::Escape;
    ptr->handle_event(esc);
    TAIJI_TUI_CHECK(!ptr->is_open());
    TAIJI_TUI_CHECK(closed);
}
