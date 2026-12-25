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
    TAIJI_TUI_CHECK(personal_snap.find("Settings") != std::string::npos);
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

TAIJI_TUI_TEST(bottom_left_settings_shows_all_categories_as_base_hub) {
    SettingsModal modal(tuinator::dark_theme());
    modal.open();
    TAIJI_TUI_CHECK(modal.surface() == SettingsModal::Surface::Personal);

    // Tall enough to list all 8 categories cleanly in the left navigation.
    const std::string snap = render_modal(modal, 110, 34);
    TAIJI_TUI_CHECK(snap.find("General") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("Model") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("Agent") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("Tools") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("Audio") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("Look") != std::string::npos || snap.find("Appearance") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("Keys") != std::string::npos || snap.find("Shortcuts") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("Web/Users") != std::string::npos || snap.find("Web & Users") != std::string::npos);

    // Base Settings hub starts on General (top of the list) and omits single-chat rename.
    TAIJI_TUI_CHECK(snap.find("Preset & template") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("Chat Name") == std::string::npos && snap.find("Chat name") == std::string::npos);
}
