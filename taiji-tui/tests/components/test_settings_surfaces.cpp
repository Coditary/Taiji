#include "settings_modal.hpp"
#include "support/test_harness.hpp"
#include "ui_theme.hpp"

#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/render/canvas.hpp>
#include <tuinator/render/paint_context.hpp>

namespace {

std::string render_modal(SettingsModal& modal, int w = 100, int h = 34) {
    modal.layout({0, 0, w, h});
    tuinator::MemoryTerminalBackend backend({w, h});
    backend.init();
    backend.begin_frame();
    tuinator::Canvas canvas(backend);
    canvas.set_glyphs(tuinator::dark_theme().glyphs);
    tuinator::PaintContext ctx{canvas, tuinator::dark_theme()};
    modal.paint(ctx);
    backend.end_frame();
    return backend.snapshot();
}

} // namespace

TAIJI_TUI_TEST(settings_modal_uses_four_surfaces_without_scope_chat_toggle) {
    SettingsModal modal(tuinator::dark_theme());
    modal.open_surface(SettingsModal::Surface::Personal);
    TAIJI_TUI_CHECK(modal.surface() == SettingsModal::Surface::Personal);

    const std::string personal_snap = render_modal(modal);
    TAIJI_TUI_CHECK(personal_snap.find("Personal Preferences") != std::string::npos);
    TAIJI_TUI_CHECK(personal_snap.find("Scope:") == std::string::npos);
    // Header should stay clean without a crowded 4-tab bar.
    TAIJI_TUI_CHECK(personal_snap.find("Admin") == std::string::npos);

    modal.set_surface(SettingsModal::Surface::Project);
    const std::string project_snap = render_modal(modal);
    TAIJI_TUI_CHECK(project_snap.find("Project Settings") != std::string::npos);
    TAIJI_TUI_CHECK(project_snap.find("Scope:") == std::string::npos);

    modal.set_surface(SettingsModal::Surface::Chat);
    const std::string chat_snap = render_modal(modal);
    TAIJI_TUI_CHECK(chat_snap.find("Chat Settings") != std::string::npos);
    TAIJI_TUI_CHECK(chat_snap.find("Scope:") == std::string::npos);

    modal.set_surface(SettingsModal::Surface::Admin);
    const std::string admin_snap = render_modal(modal);
    TAIJI_TUI_CHECK(admin_snap.find("Admin Console") != std::string::npos);
    TAIJI_TUI_CHECK(admin_snap.find("Scope:") == std::string::npos);
}
