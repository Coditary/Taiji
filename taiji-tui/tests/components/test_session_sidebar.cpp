#include <tuinator/testing/app_driver.hpp>
#include <tuinator/testing/widget_query.hpp>

#include "scenes/scenes.hpp"
#include "session_sidebar.hpp"
#include "support/test_harness.hpp"
#include "ui_test_ids.hpp"

TAIJI_TUI_TEST(session_sidebar_lists_fixture_sessions) {
    tuinator::testing::AppDriver driver({32, 14}, taiji::ui::test_scenes::make_session_sidebar());
    driver.present();

    const std::string snapshot = driver.snapshot_text();
    TAIJI_TUI_CHECK(snapshot.find("Alpha chat") != std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("Beta chat") != std::string::npos);
}

TAIJI_TUI_TEST(session_sidebar_exposes_row_and_action_selectors) {
    tuinator::testing::AppDriver driver({32, 14}, taiji::ui::test_scenes::make_session_sidebar());
    driver.present();

    TAIJI_TUI_CHECK(tuinator::testing::find_by_selector(driver.root(), taiji::ui::test_id::session_row("sess-alpha")) !=
                    nullptr);
    TAIJI_TUI_CHECK(tuinator::testing::find_by_selector(
                        driver.root(), taiji::ui::test_id::project_new_button("/home/demo/proj")) != nullptr);
    TAIJI_TUI_CHECK(tuinator::testing::find_by_selector(driver.root(), taiji::ui::test_id::kSessionSidebarSettings) !=
                    nullptr);
}

TAIJI_TUI_TEST(session_sidebar_lists_empty_folder_group) {
    const char* json = R"json({
  "current_session": "",
  "folders": [{
    "root": "/home/Leodoras",
    "name": "Leodoras",
    "sessions": []
  }],
  "projects": []
})json";
    auto nav = taiji::ui::test_scenes::make_session_sidebar();
    SessionSidebar* sidebar = nav.get();
    tuinator::testing::AppDriver driver({36, 12}, std::move(nav));
    sidebar->apply_list_json(json);
    driver.present();

    const std::string snapshot = driver.snapshot_text();
    TAIJI_TUI_CHECK(snapshot.find("Leodoras") != std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("(no chats yet)") != std::string::npos);
}

TAIJI_TUI_TEST(session_sidebar_active_row_is_style_probeable) {
    tuinator::testing::AppDriver driver({32, 14}, taiji::ui::test_scenes::make_session_sidebar());
    driver.present();

    const tuinator::testing::RegionStyleAnalysis analysis =
        driver.analyze_selector(taiji::ui::test_id::session_row("sess-alpha"));
    TAIJI_TUI_CHECK(analysis.left_background.has_value());
}

TAIJI_TUI_TEST(session_sidebar_renders_chats_section_and_creates_user_chat) {
    const char* json = R"json({
  "current_project": "user:chats",
  "current_session": "chat-1",
  "folders": [{
    "root": "/home/demo/folder",
    "name": "folder",
    "sessions": []
  }],
  "projects": [{
    "root": "/home/demo/proj",
    "name": "Demo",
    "sessions": []
  }],
  "chats": [{
    "id": "chat-1",
    "name": "Standalone Note",
    "created_at": "2026-12-23T12:00:00Z"
  }]
})json";
    std::string created_root;
    std::string selected_root;
    std::string selected_id;
    auto nav = std::make_unique<SessionSidebar>(
        tuinator::dark_theme(),
        [&](const std::string& root, const std::string& id) {
            selected_root = root;
            selected_id = id;
        },
        [&](const std::string& root) { created_root = root; },
        nullptr, []() {}, []() {}, []() {});
    SessionSidebar* sidebar = nav.get();
    sidebar->apply_list_json(json);
    tuinator::testing::AppDriver driver({36, 18}, std::move(nav));
    driver.present();

    const std::string snapshot = driver.snapshot_text();
    const std::size_t chats_pos = snapshot.find("CHATS");
    const std::size_t folders_pos = snapshot.find("FOLDERS");
    const std::size_t projects_pos = snapshot.find("PROJECTS");
    TAIJI_TUI_CHECK(chats_pos != std::string::npos);
    TAIJI_TUI_CHECK(folders_pos != std::string::npos && folders_pos > chats_pos);
    TAIJI_TUI_CHECK(projects_pos != std::string::npos && projects_pos > folders_pos);
    TAIJI_TUI_CHECK(snapshot.find("Standalone Note") != std::string::npos);

    TAIJI_TUI_CHECK(tuinator::testing::find_by_selector(driver.root(), taiji::ui::test_id::kSessionSidebarNewChat) !=
                    nullptr);
    driver.click(taiji::ui::test_id::kSessionSidebarNewChat);
    TAIJI_TUI_CHECK(created_root == "user:chats");

    driver.click(taiji::ui::test_id::session_row("chat-1"));
    TAIJI_TUI_CHECK(selected_root == "user:chats");
    TAIJI_TUI_CHECK(selected_id == "chat-1");
}

TAIJI_TUI_TEST(session_sidebar_shows_folder_icon_and_hover_only_plus) {
    const char* json = R"json({
  "current_project": "/home/demo/f1",
  "current_session": "",
  "folders": [{
    "root": "/home/demo/f1",
    "name": "Alpha",
    "sessions": []
  }],
  "projects": [{
    "root": "/home/demo/p1",
    "name": "ProjOne",
    "sessions": []
  }],
  "chats": []
})json";
    auto nav = std::make_unique<SessionSidebar>(
        tuinator::dark_theme(),
        [](const std::string&, const std::string&) {},
        [](const std::string&) {},
        nullptr, []() {}, []() {}, []() {});
    nav->apply_list_json(json);
    tuinator::testing::AppDriver driver({36, 16}, std::move(nav));
    driver.present();

    const std::string idle = driver.snapshot_text();
    TAIJI_TUI_CHECK(idle.find("▸") == std::string::npos);
    TAIJI_TUI_CHECK(idle.find("▾") == std::string::npos);
    TAIJI_TUI_CHECK(idle.find(std::string(kNfFolderOpen) + " Alpha") != std::string::npos);
    TAIJI_TUI_CHECK(idle.find(std::string(kNfProject) + " ProjOne") != std::string::npos);
    TAIJI_TUI_CHECK(idle.find(u8"󰐕") == std::string::npos);

    driver.hover(taiji::ui::test_id::project_header("/home/demo/f1"));
    driver.present();
    const std::string hovered_folder = driver.snapshot_text();
    TAIJI_TUI_CHECK(hovered_folder.find(u8"󰐕") != std::string::npos);

    driver.hover(taiji::ui::test_id::kSessionSidebarNewChat);
    driver.present();
    const std::string hovered_chats = driver.snapshot_text();
    TAIJI_TUI_CHECK(hovered_chats.find(u8"󰐕") != std::string::npos);

    // Moving the pointer outside the sidebar bounds must clear hover and hide '+'.
    tuinator::MouseEvent leave_ev;
    leave_ev.position = {45, 2};
    leave_ev.action = tuinator::MouseAction::Move;
    driver.root().handle_event(leave_ev);
    driver.present();
    const std::string after_leave = driver.snapshot_text();
    TAIJI_TUI_CHECK(after_leave.find(u8"󰐕") == std::string::npos);
}

TAIJI_TUI_TEST(session_sidebar_respects_section_order_and_drag_drop_callbacks) {
    const char* json = R"json({
  "current_project": "/home/demo/f1",
  "current_session": "s1",
  "section_order": ["projects", "chats", "folders"],
  "folders": [{
    "root": "/home/demo/f1",
    "name": "Alpha",
    "sessions": [{ "id": "s1", "name": "Chat One", "created_at": "2026-12-23T12:00:00Z" }]
  }, {
    "root": "/home/demo/f2",
    "name": "Beta",
    "sessions": [{ "id": "s2", "name": "Chat Two", "created_at": "2026-12-23T12:00:00Z" }]
  }],
  "projects": [],
  "chats": [{ "id": "c1", "name": "Loose Chat", "created_at": "2026-12-23T12:00:00Z" }]
})json";
    std::vector<std::string> moved_sections;
    std::string moved_group_kind;
    std::vector<std::string> moved_groups;
    std::string moved_from;
    std::string moved_to;
    std::string moved_session;
    int moved_index = -1;

    auto nav = std::make_unique<SessionSidebar>(
        tuinator::dark_theme(),
        [](const std::string&, const std::string&) {},
        [](const std::string&) {},
        nullptr, []() {}, []() {}, []() {});
    nav->set_reorder_sections_handler([&](const std::vector<std::string>& order) { moved_sections = order; });
    nav->set_reorder_groups_handler([&](const std::string& kind, const std::vector<std::string>& roots) {
        moved_group_kind = kind;
        moved_groups = roots;
    });
    nav->set_move_session_handler([&](const std::string& from_root, const std::string& to_root,
                                      const std::string& session_id, int to_index) {
        moved_from = from_root;
        moved_to = to_root;
        moved_session = session_id;
        moved_index = to_index;
    });
    SessionSidebar* sidebar = nav.get();
    sidebar->apply_list_json(json);
    tuinator::testing::AppDriver driver({36, 20}, std::move(nav));
    driver.present();

    const std::string snapshot = driver.snapshot_text();
    const std::size_t projects_pos = snapshot.find("PROJECTS");
    const std::size_t chats_pos = snapshot.find("CHATS");
    const std::size_t folders_pos = snapshot.find("FOLDERS");
    TAIJI_TUI_CHECK(projects_pos != std::string::npos);
    TAIJI_TUI_CHECK(chats_pos != std::string::npos && chats_pos > projects_pos);
    TAIJI_TUI_CHECK(folders_pos != std::string::npos && folders_pos > chats_pos);

    auto drag = [&](int y1, int y2) {
        tuinator::MouseEvent press;
        press.position = {6, y1};
        press.button = tuinator::MouseButton::Left;
        press.action = tuinator::MouseAction::Press;
        press.left_pressed = true;
        sidebar->handle_event(press);
        tuinator::MouseEvent move = press;
        move.position = {6, y2};
        move.action = tuinator::MouseAction::Move;
        sidebar->handle_event(move);
        tuinator::MouseEvent release = move;
        release.action = tuinator::MouseAction::Release;
        release.left_pressed = false;
        sidebar->handle_event(release);
    };

    // Row layout (paint_y = row_index + 1):
    // 1: PROJECTS, 2: CHATS, 3: Loose Chat, 4: FOLDERS, 5: Alpha, 6: Chat One, 7: Beta, 8: Chat Two
    // Drag CHATS (2) above PROJECTS (1).
    drag(2, 1);
    TAIJI_TUI_CHECK(moved_sections.size() == 3 && moved_sections[0] == "chats" && moved_sections[1] == "projects");

    // Drag Beta (7) above Alpha (5).
    drag(7, 5);
    TAIJI_TUI_CHECK(moved_group_kind == "folders");
    TAIJI_TUI_CHECK(moved_groups.size() == 2 && moved_groups[0] == "/home/demo/f2" && moved_groups[1] == "/home/demo/f1");

    // After moving CHATS above PROJECTS and Beta above Alpha:
    // 1: CHATS, 2: Loose Chat, 3: PROJECTS, 4: FOLDERS, 5: Beta, 6: Chat Two, 7: Alpha, 8: Chat One
    // Drag Chat One (8) into CHATS (onto Loose Chat at 2).
    drag(8, 2);
    TAIJI_TUI_CHECK(moved_from == "/home/demo/f1");
    TAIJI_TUI_CHECK(moved_to == "user:chats");
    TAIJI_TUI_CHECK(moved_session == "s1");
    TAIJI_TUI_CHECK(moved_index >= 0);
}
