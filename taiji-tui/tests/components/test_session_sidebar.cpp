#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/core/application.hpp>
#include <tuinator/render/canvas.hpp>
#include <tuinator/render/paint_context.hpp>
#include <tuinator/testing/app_driver.hpp>
#include <tuinator/testing/widget_query.hpp>

#include "left_anchored_split.hpp"
#include "scenes/scenes.hpp"
#include "session_context_menu.hpp"
#include "session_sidebar.hpp"
#include "support/test_harness.hpp"
#include "ui_anim.hpp"
#include "ui_test_ids.hpp"
#include "ui_theme.hpp"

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

namespace {

void restore_sidebar_test_theme() {
    static tuinator::Application anchor(tuinator::MemoryTerminalBackend::create({1, 1}));
    ui_apply_stylesheet(anchor, "dark");
}

int find_cell_row(const tuinator::MemoryTerminalBackend& backend, const std::string& needle) {
    const auto& rows = backend.cells();
    for (int y = 0; y < static_cast<int>(rows.size()); ++y) {
        std::string line;
        for (const auto& cell : rows[static_cast<std::size_t>(y)]) {
            line += cell.glyph.empty() ? std::string(1, static_cast<char>(cell.ch)) : cell.glyph;
        }
        if (line.find(needle) != std::string::npos) {
            return y;
        }
    }
    return -1;
}

void paint_sidebar_into(SessionSidebar& sidebar, tuinator::MemoryTerminalBackend& backend, int w, int h) {
    sidebar.layout({0, 0, w, h});
    backend.init();
    backend.begin_frame();
    tuinator::Canvas canvas(backend);
    canvas.set_glyphs(ui_app_theme().glyphs);
    tuinator::PaintContext ctx{canvas, ui_app_theme()};
    sidebar.paint(ctx);
    backend.end_frame();
}

} // namespace

TAIJI_TUI_TEST(session_sidebar_active_bar_is_flush_left) {
    tuinator::Application bootstrap(tuinator::MemoryTerminalBackend::create({1, 1}));
    ui_apply_stylesheet(bootstrap, "dark");

    const char* json = R"json({
  "current_project": "user:chats",
  "current_session": "c1",
  "folders": [],
  "projects": [],
  "chats": [
    { "id": "c1", "name": "ActiveChat", "created_at": "2026-12-23T12:00:00Z" },
    { "id": "c2", "name": "OtherChat", "created_at": "2026-12-23T12:00:00Z" }
  ]
})json";
    SessionSidebar sidebar(ui_app_theme(), nullptr, nullptr, nullptr);
    sidebar.apply_list_json(json);

    constexpr int kW = 36;
    constexpr int kH = 16;
    tuinator::MemoryTerminalBackend backend({kW, kH});
    paint_sidebar_into(sidebar, backend, kW, kH);

    const int active_y = find_cell_row(backend, "ActiveChat");
    const int other_y = find_cell_row(backend, "OtherChat");
    TAIJI_TUI_CHECK(active_y >= 0);
    TAIJI_TUI_CHECK(other_y >= 0);
    if (active_y < 0 || other_y < 0) {
        restore_sidebar_test_theme();
        return;
    }

    const auto& active_row = backend.cells()[static_cast<std::size_t>(active_y)];
    const auto& other_row = backend.cells()[static_cast<std::size_t>(other_y)];
    // Active indicator bar must be flush against the left edge (column 0), not floating inside padding.
    TAIJI_TUI_CHECK(active_row[0].glyph == "▎");
    TAIJI_TUI_CHECK(active_row[0].style.foreground_rgb.has_value());
    TAIJI_TUI_CHECK(*active_row[0].style.foreground_rgb == ui_session_active_bar());
    // Active row uses a very subtle tint derived from sidebar_bg + text (lighter than list_active_bg).
    const tuinator::Rgb expected_active_bg = ui_lerp_rgb(ui_sidebar_bg(), ui_text(), 0.08);
    TAIJI_TUI_CHECK(active_row[0].style.background_rgb.has_value());
    TAIJI_TUI_CHECK(*active_row[0].style.background_rgb == expected_active_bg);
    TAIJI_TUI_CHECK(active_row[4].style.background_rgb.has_value());
    TAIJI_TUI_CHECK(*active_row[4].style.background_rgb == expected_active_bg);
    TAIJI_TUI_CHECK(!(expected_active_bg == ui_sidebar_bg()));
    TAIJI_TUI_CHECK(!(expected_active_bg == ui_list_active_bg()));
    // Active and inactive chat names stay slightly indented (column 4: 2 chars less than the old column 6).
    TAIJI_TUI_CHECK(active_row[4].glyph == "A");
    TAIJI_TUI_CHECK(other_row[4].glyph == "O");

    restore_sidebar_test_theme();
}

TAIJI_TUI_TEST(session_sidebar_clears_hover_when_pointer_leaves_horizontally_in_split) {
    tuinator::Application bootstrap(tuinator::MemoryTerminalBackend::create({1, 1}));
    ui_apply_stylesheet(bootstrap, "dark");

    const char* json = R"json({
  "current_project": "/home/demo/f1",
  "current_session": "s1",
  "folders": [{
    "root": "/home/demo/f1",
    "name": "Alpha",
    "sessions": [
      { "id": "s1", "name": "ActiveChat", "created_at": "2026-12-23T12:00:00Z" },
      { "id": "s2", "name": "HoverChat", "created_at": "2026-12-23T12:00:00Z" }
    ]
  }],
  "projects": [],
  "chats": []
})json";

    class EmptyRightPane : public tuinator::Widget {
      public:
        tuinator::Size preferred_size() const override { return {20, 10}; }
        void paint(tuinator::PaintContext&) const override {}
    };

    auto nav = std::make_unique<SessionSidebar>(ui_app_theme(), nullptr, nullptr, nullptr);
    SessionSidebar* sidebar = nav.get();
    sidebar->apply_list_json(json);
    auto split = std::make_unique<LeftAnchoredSplit>(std::move(nav), std::make_unique<EmptyRightPane>(), 26);

    tuinator::testing::AppDriver driver({72, 18}, std::move(split));
    driver.present();

    // Hover the folder header inside the left sidebar -> chevron and '+' appear.
    driver.hover(taiji::ui::test_id::project_header("/home/demo/f1"));
    driver.present();
    const std::string hovered_folder = driver.snapshot_text();
    TAIJI_TUI_CHECK(hovered_folder.find("▾") != std::string::npos);
    TAIJI_TUI_CHECK(hovered_folder.find(u8"󰐕") != std::string::npos);

    // Move horizontally into the right pane -> folder hover indicators must clear immediately.
    tuinator::MouseEvent leave_to_right;
    leave_to_right.position = {40, 4};
    leave_to_right.action = tuinator::MouseAction::Move;
    driver.root().handle_event(leave_to_right);
    driver.present();
    const std::string after_right_exit = driver.snapshot_text();
    TAIJI_TUI_CHECK(after_right_exit.find("▾") == std::string::npos);
    TAIJI_TUI_CHECK(after_right_exit.find(u8"󰐕") == std::string::npos);

    // Hover a chat row -> background becomes badge_bg.
    driver.hover(taiji::ui::test_id::session_row("s2"));
    driver.present();
    const auto hovered_style = driver.analyze_selector(taiji::ui::test_id::session_row("s2"));
    TAIJI_TUI_CHECK(hovered_style.left_background.has_value());
    TAIJI_TUI_CHECK(*hovered_style.left_background == ui_badge_bg());

    // Move horizontally onto the divider column -> chat row hover background must clear.
    tuinator::MouseEvent leave_to_divider;
    leave_to_divider.position = {26, 4};
    leave_to_divider.action = tuinator::MouseAction::Move;
    driver.root().handle_event(leave_to_divider);
    driver.present();
    const auto unhovered_style = driver.analyze_selector(taiji::ui::test_id::session_row("s2"));
    TAIJI_TUI_CHECK(unhovered_style.left_background.has_value());
    TAIJI_TUI_CHECK(*unhovered_style.left_background == ui_sidebar_bg());

    restore_sidebar_test_theme();
}

TAIJI_TUI_TEST(session_sidebar_rows_follow_live_theme_changes) {
    tuinator::Application bootstrap(tuinator::MemoryTerminalBackend::create({1, 1}));
    ui_apply_stylesheet(bootstrap, "dark");

    // Simulate ChatApp constructing SessionSidebar once with the initial dark theme.
    SessionSidebar sidebar(ui_app_theme(), nullptr, nullptr, nullptr);
  const char* json = R"json({
  "current_project": "user:chats",
  "current_session": "c1",
  "folders": [{
    "root": "/home/demo/f1",
    "name": "MyFolder",
    "sessions": []
  }],
  "projects": [{
    "root": "/home/demo/p1",
    "name": "MyProject",
    "sessions": []
  }],
  "chats": [
    { "id": "c1", "name": "ActiveChat", "created_at": "2026-12-23T12:00:00Z" },
    { "id": "c2", "name": "OtherChat", "created_at": "2026-12-23T12:00:00Z" }
  ]
})json";
    sidebar.apply_list_json(json);

    constexpr int kW = 36;
    constexpr int kH = 22;

    // Switch live to gruvbox_light without recreating SessionSidebar.
    ui_apply_stylesheet(bootstrap, "gruvbox_light");
    const tuinator::Rgb light_inactive = ui_lerp_rgb(ui_secondary_text(), ui_quick_action_code(), 0.55);
    const tuinator::Rgb light_bar = ui_session_active_bar();
    const tuinator::Rgb light_active_fg = ui_lerp_rgb(ui_list_active_fg(), ui_session_active_bar(), 0.45);
    const tuinator::Rgb light_folder_icon = ui_status_warn();
    const tuinator::Rgb light_project_icon = ui_git_branch_accent();
    {
        tuinator::MemoryTerminalBackend backend({kW, kH});
        paint_sidebar_into(sidebar, backend, kW, kH);
        const int active_y = find_cell_row(backend, "ActiveChat");
        const int other_y = find_cell_row(backend, "OtherChat");
        const int folder_y = find_cell_row(backend, "MyFolder");
        const int project_y = find_cell_row(backend, "MyProject");
        TAIJI_TUI_CHECK(active_y >= 0 && other_y >= 0 && folder_y >= 0 && project_y >= 0);
        if (active_y >= 0 && other_y >= 0 && folder_y >= 0 && project_y >= 0) {
            const auto& active_row = backend.cells()[static_cast<std::size_t>(active_y)];
            const auto& other_row = backend.cells()[static_cast<std::size_t>(other_y)];
            const auto& folder_row = backend.cells()[static_cast<std::size_t>(folder_y)];
            const auto& project_row = backend.cells()[static_cast<std::size_t>(project_y)];
            TAIJI_TUI_CHECK(other_row[4].style.foreground_rgb.has_value());
            TAIJI_TUI_CHECK(*other_row[4].style.foreground_rgb == light_inactive);
            TAIJI_TUI_CHECK(!(*other_row[4].style.foreground_rgb == ui_text()));
            TAIJI_TUI_CHECK(!(*other_row[4].style.foreground_rgb == light_active_fg));
            TAIJI_TUI_CHECK(active_row[4].style.foreground_rgb.has_value());
            TAIJI_TUI_CHECK(*active_row[4].style.foreground_rgb == light_active_fg);
            TAIJI_TUI_CHECK(!(*active_row[4].style.foreground_rgb == ui_list_active_fg()));
            TAIJI_TUI_CHECK(active_row[0].style.foreground_rgb.has_value());
            TAIJI_TUI_CHECK(*active_row[0].style.foreground_rgb == light_bar);
            TAIJI_TUI_CHECK(folder_row[2].style.foreground_rgb.has_value());
            TAIJI_TUI_CHECK(*folder_row[2].style.foreground_rgb == light_folder_icon);
            TAIJI_TUI_CHECK(project_row[2].style.foreground_rgb.has_value());
            TAIJI_TUI_CHECK(*project_row[2].style.foreground_rgb == light_project_icon);
        }
    }

    // Switch live to nord on the exact same instance and verify colors change to nord.
    ui_apply_stylesheet(bootstrap, "nord");
    const tuinator::Rgb nord_inactive = ui_lerp_rgb(ui_secondary_text(), ui_quick_action_code(), 0.55);
    const tuinator::Rgb nord_active_fg = ui_lerp_rgb(ui_list_active_fg(), ui_session_active_bar(), 0.45);
    const tuinator::Rgb nord_bar = ui_session_active_bar();
    const tuinator::Rgb nord_folder_icon = ui_status_warn();
    const tuinator::Rgb nord_project_icon = ui_git_branch_accent();
    TAIJI_TUI_CHECK(!(nord_inactive == light_inactive));
    {
        tuinator::MemoryTerminalBackend backend({kW, kH});
        paint_sidebar_into(sidebar, backend, kW, kH);
        const int active_y = find_cell_row(backend, "ActiveChat");
        const int other_y = find_cell_row(backend, "OtherChat");
        const int folder_y = find_cell_row(backend, "MyFolder");
        const int project_y = find_cell_row(backend, "MyProject");
        TAIJI_TUI_CHECK(active_y >= 0 && other_y >= 0 && folder_y >= 0 && project_y >= 0);
        if (active_y >= 0 && other_y >= 0 && folder_y >= 0 && project_y >= 0) {
            const auto& active_row = backend.cells()[static_cast<std::size_t>(active_y)];
            const auto& other_row = backend.cells()[static_cast<std::size_t>(other_y)];
            const auto& folder_row = backend.cells()[static_cast<std::size_t>(folder_y)];
            const auto& project_row = backend.cells()[static_cast<std::size_t>(project_y)];
            TAIJI_TUI_CHECK(other_row[4].style.foreground_rgb.has_value());
            TAIJI_TUI_CHECK(*other_row[4].style.foreground_rgb == nord_inactive);
            TAIJI_TUI_CHECK(active_row[4].style.foreground_rgb.has_value());
            TAIJI_TUI_CHECK(*active_row[4].style.foreground_rgb == nord_active_fg);
            TAIJI_TUI_CHECK(active_row[0].style.foreground_rgb.has_value());
            TAIJI_TUI_CHECK(*active_row[0].style.foreground_rgb == nord_bar);
            TAIJI_TUI_CHECK(folder_row[2].style.foreground_rgb.has_value());
            TAIJI_TUI_CHECK(*folder_row[2].style.foreground_rgb == nord_folder_icon);
            TAIJI_TUI_CHECK(project_row[2].style.foreground_rgb.has_value());
            TAIJI_TUI_CHECK(*project_row[2].style.foreground_rgb == nord_project_icon);
        }
    }

    restore_sidebar_test_theme();
}

TAIJI_TUI_TEST(session_sidebar_shows_amber_warning_badge_for_waiting_permission) {
    SessionSidebar sidebar(
        tuinator::Theme{},
        [](const std::string&, const std::string&) {},
        [](const std::string&) {},
        [](const std::string&, const std::string&, tuinator::Point) {});
    sidebar.apply_list_json(R"({
        "current_project": "__user_chats__",
        "current_session": "s-ok",
        "chats": [
            {"id": "s-wait", "name": "WaitingChat", "waiting_for_permission": true, "created_at": "2026-12-25T20:00:00Z"},
            {"id": "s-ok", "name": "NormalChat", "created_at": "2026-12-25T20:01:00Z"}
        ],
        "folders": [
            {"root": "/tmp/leodoras", "name": "Leodoras", "sessions": []}
        ],
        "projects": []
    })");

    constexpr int kW = 28;
    constexpr int kH = 16;
    tuinator::MemoryTerminalBackend backend({kW, kH});
    paint_sidebar_into(sidebar, backend, kW, kH);

    const int wait_y = find_cell_row(backend, "WaitingChat");
    const int ok_y = find_cell_row(backend, "NormalChat");
    const int folder_y = find_cell_row(backend, "Leodoras");
    TAIJI_TUI_CHECK(wait_y >= 0 && ok_y >= 0 && folder_y >= 0);
    if (wait_y >= 0 && ok_y >= 0 && folder_y >= 0) {
        const auto& wait_row = backend.cells()[static_cast<std::size_t>(wait_y)];
        const auto& ok_row = backend.cells()[static_cast<std::size_t>(ok_y)];
        const auto& folder_row = backend.cells()[static_cast<std::size_t>(folder_y)];
        int warn_col = -1;
        int wait_title_col = -1;
        int ok_title_col = -1;
        int folder_icon_col = -1;
        for (int x = 0; x < kW; ++x) {
            if (wait_row[static_cast<std::size_t>(x)].glyph == "⚠") {
                warn_col = x;
                TAIJI_TUI_CHECK(wait_row[static_cast<std::size_t>(x)].style.foreground_rgb.has_value());
                TAIJI_TUI_CHECK(*wait_row[static_cast<std::size_t>(x)].style.foreground_rgb == ui_status_warn());
            }
            if (wait_title_col < 0 && wait_row[static_cast<std::size_t>(x)].glyph == "W") {
                wait_title_col = x;
            }
            if (ok_title_col < 0 && ok_row[static_cast<std::size_t>(x)].glyph == "N") {
                ok_title_col = x;
            }
            if (folder_icon_col < 0 && folder_row[static_cast<std::size_t>(x)].glyph == kNfFolderOpen) {
                folder_icon_col = x;
            }
        }
        TAIJI_TUI_CHECK(warn_col >= 0);
        TAIJI_TUI_CHECK(folder_icon_col >= 0);
        TAIJI_TUI_CHECK(warn_col == folder_icon_col);
        TAIJI_TUI_CHECK(wait_title_col >= 0 && wait_title_col == ok_title_col);
        bool ok_has_warn = false;
        for (const auto& cell : ok_row) {
            if (cell.glyph == "⚠") {
                ok_has_warn = true;
            }
        }
        TAIJI_TUI_CHECK(!ok_has_warn);
    }
}

TAIJI_TUI_TEST(session_sidebar_waiting_permission_overrides_generating_spinner) {
    SessionSidebar sidebar(
        tuinator::Theme{},
        [](const std::string&, const std::string&) {},
        [](const std::string&) {},
        [](const std::string&, const std::string&, tuinator::Point) {});
    sidebar.apply_list_json(R"({
        "current_project": "__user_chats__",
        "current_session": "s-live",
        "chats": [
            {"id": "s-live", "name": "LiveAskChat", "created_at": "2026-12-25T20:00:00Z"}
        ],
        "folders": [
            {"root": "/tmp/leodoras", "name": "Leodoras", "sessions": []}
        ],
        "projects": []
    })");

    sidebar.set_session_generating("s-live", true);
    sidebar.set_session_waiting_permission("s-live", true);

    constexpr int kW = 28;
    constexpr int kH = 16;
    tuinator::MemoryTerminalBackend backend({kW, kH});
    paint_sidebar_into(sidebar, backend, kW, kH);

    const int row_y = find_cell_row(backend, "LiveAskChat");
    const int folder_y = find_cell_row(backend, "Leodoras");
    TAIJI_TUI_CHECK(row_y >= 0 && folder_y >= 0);
    if (row_y >= 0 && folder_y >= 0) {
        const auto& row = backend.cells()[static_cast<std::size_t>(row_y)];
        const auto& folder_row = backend.cells()[static_cast<std::size_t>(folder_y)];
        int folder_col = -1;
        int warn_col = -1;
        for (int x = 0; x < kW; ++x) {
            if (folder_row[static_cast<std::size_t>(x)].glyph == kNfFolderOpen) {
                folder_col = x;
            }
            if (row[static_cast<std::size_t>(x)].glyph == "⚠") {
                warn_col = x;
                TAIJI_TUI_CHECK(row[static_cast<std::size_t>(x)].style.foreground_rgb.has_value());
                TAIJI_TUI_CHECK(*row[static_cast<std::size_t>(x)].style.foreground_rgb == ui_status_warn());
            }
        }
        TAIJI_TUI_CHECK(warn_col >= 0 && warn_col == folder_col);
    }

    // Once answered while still generating, spinner should take over again (no ⚠).
    sidebar.set_session_waiting_permission("s-live", false);
    tuinator::MemoryTerminalBackend backend2({kW, kH});
    paint_sidebar_into(sidebar, backend2, kW, kH);
    const int row_y2 = find_cell_row(backend2, "LiveAskChat");
    TAIJI_TUI_CHECK(row_y2 >= 0);
    if (row_y2 >= 0) {
        bool still_warn = false;
        for (const auto& cell : backend2.cells()[static_cast<std::size_t>(row_y2)]) {
            if (cell.glyph == "⚠") {
                still_warn = true;
            }
        }
        TAIJI_TUI_CHECK(!still_warn);
    }
}

TAIJI_TUI_TEST(session_sidebar_distinguishes_projects_from_folders) {
    const char* json = R"json({
  "current_project": "/home/demo/proj",
  "current_session": "",
  "folders": [{
    "root": "/home/demo/folder",
    "name": "MyFolder",
    "sessions": []
  }],
  "projects": [{
    "root": "/home/demo/proj",
    "name": "TestProj",
    "sessions": []
  }],
  "chats": []
})json";
    SessionSidebar sidebar(
        tuinator::dark_theme(),
        [](const std::string&, const std::string&) {},
        [](const std::string&) {},
        nullptr);
    sidebar.apply_list_json(json);
    TAIJI_TUI_CHECK(sidebar.is_project("/home/demo/proj"));
    TAIJI_TUI_CHECK(!sidebar.is_project("/home/demo/folder"));
    TAIJI_TUI_CHECK(!sidebar.is_project("/home/demo/unknown"));

    std::string added_for_project;
    sidebar.set_add_repo_handler([&](const std::string& root) { added_for_project = root; });
    tuinator::KeyPress key;
    key.character = 'a';
    TAIJI_TUI_CHECK(sidebar.handle_event(key));
    TAIJI_TUI_CHECK(added_for_project == "/home/demo/proj");
}

TAIJI_TUI_TEST(session_context_menu_confirms_project_delete) {
    auto menu_ptr = std::make_unique<SessionContextMenu>(tuinator::dark_theme());
    SessionContextMenu* menu = menu_ptr.get();
    tuinator::testing::AppDriver driver({40, 14}, std::move(menu_ptr));

    int deleted = 0;
    int repaints = 0;
    const tuinator::Point anchor{2, 2};
    auto reset_menu = [&]() {
        menu->set_items({
            SessionContextMenu::make_confirm_delete_item(
                menu, anchor, "Remove", [&]() { ++deleted; }, [&]() { ++repaints; }),
        });
        menu->show(anchor);
        driver.present();
    };

    auto press = [&](tuinator::Key k) {
        tuinator::KeyPress kp;
        kp.key = k;
        menu->handle_event(kp);
        driver.present();
    };

    // 1. Selecting Remove must prompt first and NOT delete immediately.
    reset_menu();
    press(tuinator::Key::Enter);
    TAIJI_TUI_CHECK(deleted == 0);
    TAIJI_TUI_CHECK(repaints == 1);
    TAIJI_TUI_CHECK(menu->is_open());
    const std::string prompt_snap = driver.snapshot_text();
    TAIJI_TUI_CHECK(prompt_snap.find("Cancel") != std::string::npos);
    TAIJI_TUI_CHECK(prompt_snap.find("Confirm Remove") != std::string::npos);

    // 2. Default active item is Cancel: pressing Enter aborts safely.
    press(tuinator::Key::Enter);
    TAIJI_TUI_CHECK(deleted == 0);
    TAIJI_TUI_CHECK(!menu->is_open());

    // 3. Pressing Escape on the confirmation menu also aborts safely.
    reset_menu();
    press(tuinator::Key::Enter);
    TAIJI_TUI_CHECK(menu->is_open());
    press(tuinator::Key::Escape);
    TAIJI_TUI_CHECK(deleted == 0);
    TAIJI_TUI_CHECK(!menu->is_open());

    // 4. Selecting Confirm Remove executes deletion once and closes the menu.
    reset_menu();
    press(tuinator::Key::Enter);
    press(tuinator::Key::Down);
    press(tuinator::Key::Enter);
    TAIJI_TUI_CHECK(deleted == 1);
    TAIJI_TUI_CHECK(!menu->is_open());
}
