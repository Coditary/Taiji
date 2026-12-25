#include "session_sidebar.hpp"
#include "support/test_harness.hpp"

#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/render/canvas.hpp>
#include <tuinator/render/paint_context.hpp>

namespace {

std::string render_sidebar(SessionSidebar& sidebar, int w = 32, int h = 16) {
    sidebar.layout({0, 0, w, h});
    tuinator::MemoryTerminalBackend backend({w, h});
    backend.init();
    backend.begin_frame();
    tuinator::Canvas canvas(backend);
    canvas.set_glyphs(tuinator::dark_theme().glyphs);
    tuinator::PaintContext ctx{canvas, tuinator::dark_theme()};
    sidebar.paint(ctx);
    backend.end_frame();
    return backend.snapshot();
}

} // namespace

TAIJI_TUI_TEST(session_sidebar_shows_active_new_chat_for_draft_and_live_title) {
    SessionSidebar sidebar(tuinator::dark_theme(), nullptr, nullptr, nullptr);
    const std::string json = R"({
        "current_project": "/tmp/notebooks/notes",
        "current_session": "s_draft_1",
        "folders": [],
        "projects": [
            {
                "root": "/tmp/notebooks/notes",
                "name": "Notes",
                "local": false,
                "sessions": [
                    { "id": "s_old", "name": "Old Chat", "created_at": "2026-12-21T10:00:00Z", "messages": 2 }
                ]
            }
        ]
    })";
    sidebar.apply_list_json(json);

    const std::string initial = render_sidebar(sidebar, 32, 22);
    TAIJI_TUI_CHECK(initial.find("▎   New Chat") != std::string::npos);
    TAIJI_TUI_CHECK(initial.find("Old Chat") != std::string::npos);

    sidebar.set_draft_title("Mein erster Gedanke");
    const std::string typing = render_sidebar(sidebar, 32, 22);
    TAIJI_TUI_CHECK(typing.find("Mein erster Gedanke") != std::string::npos);
    TAIJI_TUI_CHECK(typing.find("▎   New Chat") == std::string::npos);

    // Backend still has placeholder name before AI picks a title -> keep typed title.
    const std::string json_placeholder = R"({
        "current_project": "/tmp/notebooks/notes",
        "current_session": "s_draft_1",
        "folders": [],
        "projects": [
            {
                "root": "/tmp/notebooks/notes",
                "name": "Notes",
                "local": false,
                "sessions": [
                    { "id": "s_draft_1", "name": "Neue Session", "created_at": "2026-12-21T11:00:00Z", "messages": 1 },
                    { "id": "s_old", "name": "Old Chat", "created_at": "2026-12-21T10:00:00Z", "messages": 2 }
                ]
            }
        ]
    })";
    sidebar.apply_list_json(json_placeholder);
    const std::string waiting_for_ai = render_sidebar(sidebar);
    TAIJI_TUI_CHECK(waiting_for_ai.find("Mein erster Gedanke") != std::string::npos);

    // AI picked a real title -> AI title wins.
    const std::string json_named = R"({
        "current_project": "/tmp/notebooks/notes",
        "current_session": "s_draft_1",
        "folders": [],
        "projects": [
            {
                "root": "/tmp/notebooks/notes",
                "name": "Notes",
                "local": false,
                "sessions": [
                    { "id": "s_draft_1", "name": "Projektideen", "created_at": "2026-12-21T11:00:00Z", "messages": 2 },
                    { "id": "s_old", "name": "Old Chat", "created_at": "2026-12-21T10:00:00Z", "messages": 2 }
                ]
            }
        ]
    })";
    sidebar.apply_list_json(json_named);
    const std::string renamed = render_sidebar(sidebar);
    TAIJI_TUI_CHECK(renamed.find("Projektideen") != std::string::npos);
    TAIJI_TUI_CHECK(renamed.find("Mein erster Gedanke") == std::string::npos);
}

TAIJI_TUI_TEST(session_sidebar_complete_pulse_background_is_uniform) {
    SessionSidebar sidebar(tuinator::dark_theme(), nullptr, nullptr, nullptr);
    const std::string json = R"({
        "current_project": "/tmp/p",
        "current_session": "s1",
        "folders": [],
        "projects": [{
            "root": "/tmp/p",
            "name": "Test",
            "local": false,
            "sessions": [{
                "id": "s1",
                "name": "Test Der 2.",
                "created_at": "2026-12-21T21:00:00Z",
                "messages": 2
            }]
        }]
    })";
    sidebar.apply_list_json(json);
    sidebar.notify_session_generation_complete("s1");
    // Advance mid-fade so pulse_bg is a blended color between ui_status_ok() and base_bg.
    sidebar.tick_animations(700);

    const int w = 36;
    const int h = 16;
    sidebar.layout({0, 0, w, h});
    tuinator::MemoryTerminalBackend backend({w, h});
    backend.init();
    backend.begin_frame();
    tuinator::Canvas canvas(backend);
    canvas.set_glyphs(tuinator::dark_theme().glyphs);
    tuinator::PaintContext ctx{canvas, tuinator::dark_theme()};
    sidebar.paint(ctx);
    backend.end_frame();

    // Find the row containing "Test Der 2."
    const auto& rows = backend.cells();
    int target_y = -1;
    for (int y = 0; y < h; ++y) {
        std::string row_text;
        for (int x = 0; x < w; ++x) {
            row_text += rows[static_cast<std::size_t>(y)][static_cast<std::size_t>(x)].glyph;
        }
        if (row_text.find("Test Der 2.") != std::string::npos) {
            target_y = y;
            break;
        }
    }
    TAIJI_TUI_CHECK(target_y >= 0);
    if (target_y < 0) {
        return;
    }

    // Every cell in the completed-pulse row must share the exact same background RGB.
    const auto& target_row = rows[static_cast<std::size_t>(target_y)];
    const auto first_bg = target_row[0].style.background_rgb;
    TAIJI_TUI_CHECK(first_bg.has_value());
    for (int x = 1; x < w; ++x) {
        const auto cell_bg = target_row[static_cast<std::size_t>(x)].style.background_rgb;
        TAIJI_TUI_CHECK(cell_bg.has_value());
        TAIJI_TUI_CHECK(*cell_bg == *first_bg);
    }
}
