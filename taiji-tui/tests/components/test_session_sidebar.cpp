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
    sidebar->set_width_hint(32);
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
    TAIJI_TUI_CHECK(idle.find("New Chat") != std::string::npos);
    TAIJI_TUI_CHECK(idle.find(u8"── CHATS") == std::string::npos);
    TAIJI_TUI_CHECK(idle.find(u8"── FOLDERS") == std::string::npos);
    TAIJI_TUI_CHECK(idle.find(u8"── PROJECTS") == std::string::npos);
    TAIJI_TUI_CHECK(idle.find(u8"CHATS ──") != std::string::npos);
    TAIJI_TUI_CHECK(tuinator::testing::find_by_selector(
                        driver.root(), taiji::ui::test_id::kSessionSidebarPrimaryNewChat) != nullptr);

    driver.hover(taiji::ui::test_id::project_header("/home/demo/f1"));
    driver.present();
    const std::string hovered_folder = driver.snapshot_text();
    TAIJI_TUI_CHECK(hovered_folder.find(u8"󰐕") != std::string::npos);
    TAIJI_TUI_CHECK(hovered_folder.find("▾") != std::string::npos);

    driver.hover(taiji::ui::test_id::kSessionSidebarNewChat);
    driver.present();
    const std::string hovered_chats = driver.snapshot_text();
    TAIJI_TUI_CHECK(hovered_chats.find(u8"󰐕") != std::string::npos);
    TAIJI_TUI_CHECK(hovered_chats.find("▾") == std::string::npos);
    TAIJI_TUI_CHECK(hovered_chats.find("▸") == std::string::npos);
    TAIJI_TUI_CHECK(hovered_chats.find("  CHATS ──") != std::string::npos);
    TAIJI_TUI_CHECK(hovered_chats.find("   CHATS") == std::string::npos);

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
    sidebar->set_width_hint(32);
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

    auto find_row_y = [&](const std::string& needle) -> int {
        const std::string snap = driver.snapshot_text();
        int line_idx = 0;
        std::size_t start = 0;
        while (start <= snap.size()) {
            const std::size_t nl = snap.find('\n', start);
            const std::string line =
                (nl == std::string::npos) ? snap.substr(start) : snap.substr(start, nl - start);
            if (line.find(needle) != std::string::npos) {
                return line_idx;
            }
            if (nl == std::string::npos) {
                break;
            }
            start = nl + 1;
            ++line_idx;
        }
        return -1;
    };

    // Drag CHATS above PROJECTS.
    drag(find_row_y("CHATS"), find_row_y("PROJECTS"));
    driver.present();
    TAIJI_TUI_CHECK(moved_sections.size() == 3 && moved_sections[0] == "chats" && moved_sections[1] == "projects");

    // Drag Beta above Alpha.
    drag(find_row_y("Beta"), find_row_y("Alpha"));
    driver.present();
    TAIJI_TUI_CHECK(moved_group_kind == "folders");
    TAIJI_TUI_CHECK(moved_groups.size() == 2 && moved_groups[0] == "/home/demo/f2" && moved_groups[1] == "/home/demo/f1");

    // Drag Chat One into CHATS (onto Loose Chat).
    drag(find_row_y("Chat One"), find_row_y("Loose Chat"));
    TAIJI_TUI_CHECK(moved_from == "/home/demo/f1");
    TAIJI_TUI_CHECK(moved_to == "user:chats");
    TAIJI_TUI_CHECK(moved_session == "s1");
    TAIJI_TUI_CHECK(moved_index >= 0);
}

TAIJI_TUI_TEST(session_sidebar_prefers_updated_at_over_created_at) {
    const std::time_t now = std::time(nullptr);
    std::tm utc{};
    gmtime_r(&now, &utc);
    char now_buf[32];
    std::snprintf(now_buf, sizeof(now_buf), "%04d-%02d-%02dT%02d:%02d:%02dZ",
                  utc.tm_year + 1900, utc.tm_mon + 1, utc.tm_mday, utc.tm_hour, utc.tm_min, utc.tm_sec);

    const std::string json = std::string(R"json({
  "current_project": "user:chats",
  "current_session": "c1",
  "folders": [],
  "projects": [],
  "chats": [{
    "id": "c1",
    "name": "Revived",
    "created_at": "2020-01-01T00:00:00Z",
    "updated_at": ")json") + now_buf + R"json("
  }]
})json";
    auto nav = std::make_unique<SessionSidebar>(
        tuinator::dark_theme(),
        [](const std::string&, const std::string&) {},
        [](const std::string&) {},
        nullptr, []() {}, []() {}, []() {});
    nav->set_width_hint(32);
    nav->apply_list_json(json);
    tuinator::testing::AppDriver driver({36, 14}, std::move(nav));
    driver.present();

    const std::string snap = driver.snapshot_text();
    TAIJI_TUI_CHECK(snap.find("Revived") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("now") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("2000d") == std::string::npos);
}

TAIJI_TUI_TEST(session_sidebar_collapses_and_expands_sections) {
    const char* json = R"json({
  "current_project": "user:chats",
  "current_session": "c1",
  "folders": [{
    "root": "/home/demo/f1",
    "name": "AlphaFolder",
    "sessions": [{ "id": "s1", "name": "Folder Chat", "created_at": "2026-12-23T12:00:00Z" }]
  }],
  "projects": [{
    "root": "/home/demo/p1",
    "name": "BetaProj",
    "sessions": [{ "id": "p1", "name": "Project Chat", "created_at": "2026-12-23T12:00:00Z" }]
  }],
  "chats": [{
    "id": "c1",
    "name": "Loose Chat",
    "created_at": "2026-12-23T12:00:00Z"
  }]
})json";
    auto nav = std::make_unique<SessionSidebar>(
        tuinator::dark_theme(),
        [](const std::string&, const std::string&) {},
        [](const std::string&) {},
        nullptr, []() {}, []() {}, []() {});
    nav->set_width_hint(32);
    nav->apply_list_json(json);
    tuinator::testing::AppDriver driver({36, 22}, std::move(nav));
    driver.present();

    TAIJI_TUI_CHECK(tuinator::testing::find_by_selector(
                        driver.root(), taiji::ui::test_id::section_header("chats")) != nullptr);
    TAIJI_TUI_CHECK(tuinator::testing::find_by_selector(
                        driver.root(), taiji::ui::test_id::section_header("folders")) != nullptr);
    TAIJI_TUI_CHECK(tuinator::testing::find_by_selector(
                        driver.root(), taiji::ui::test_id::section_header("projects")) != nullptr);

    const std::string initial = driver.snapshot_text();
    TAIJI_TUI_CHECK(initial.find("Loose Chat") != std::string::npos);
    TAIJI_TUI_CHECK(initial.find("AlphaFolder") != std::string::npos);
    TAIJI_TUI_CHECK(initial.find("BetaProj") != std::string::npos);

    // Collapse CHATS
    driver.click(taiji::ui::test_id::section_header("chats"));
    driver.present();
    const std::string chats_collapsed = driver.snapshot_text();
    TAIJI_TUI_CHECK(chats_collapsed.find("Loose Chat") == std::string::npos);
    TAIJI_TUI_CHECK(chats_collapsed.find("▸") == std::string::npos);
    TAIJI_TUI_CHECK(chats_collapsed.find("▾") == std::string::npos);
    TAIJI_TUI_CHECK(chats_collapsed.find("AlphaFolder") != std::string::npos);
    TAIJI_TUI_CHECK(chats_collapsed.find("BetaProj") != std::string::npos);

    // Collapse FOLDERS
    driver.click(taiji::ui::test_id::section_header("folders"));
    driver.present();
    const std::string folders_collapsed = driver.snapshot_text();
    TAIJI_TUI_CHECK(folders_collapsed.find("AlphaFolder") == std::string::npos);
    TAIJI_TUI_CHECK(folders_collapsed.find("Folder Chat") == std::string::npos);
    TAIJI_TUI_CHECK(folders_collapsed.find("BetaProj") != std::string::npos);

    // Collapse PROJECTS
    driver.click(taiji::ui::test_id::section_header("projects"));
    driver.present();
    const std::string all_collapsed = driver.snapshot_text();
    TAIJI_TUI_CHECK(all_collapsed.find("BetaProj") == std::string::npos);
    TAIJI_TUI_CHECK(all_collapsed.find("Project Chat") == std::string::npos);

    // Re-expand CHATS
    driver.click(taiji::ui::test_id::section_header("chats"));
    driver.present();
    const std::string chats_reopened = driver.snapshot_text();
    TAIJI_TUI_CHECK(chats_reopened.find("Loose Chat") != std::string::npos);
    TAIJI_TUI_CHECK(chats_reopened.find("AlphaFolder") == std::string::npos);
    TAIJI_TUI_CHECK(chats_reopened.find("BetaProj") == std::string::npos);
}
