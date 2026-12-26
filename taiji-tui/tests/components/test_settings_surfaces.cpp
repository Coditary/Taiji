#include "settings_modal.hpp"
#include "support/test_harness.hpp"
#include "ui_theme.hpp"

#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/render/canvas.hpp>
#include <tuinator/render/paint_context.hpp>

#include <filesystem>
#include <fstream>
#include <sstream>
#include <unistd.h>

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
    // Repositories belong to Project Settings, not the global Personal hub.
    TAIJI_TUI_CHECK(snap.find("Repositories") == std::string::npos);
}

TAIJI_TUI_TEST(project_settings_exposes_repositories_category_and_serializes_repos) {
    SettingsModal modal(tuinator::dark_theme());
    modal.open_surface(SettingsModal::Surface::Project);
    const std::string nav_snap = render_modal(modal, 110, 34);
    TAIJI_TUI_CHECK(nav_snap.find("Repos") != std::string::npos);

    modal.select_category_for_test(SettingsModal::Category::Repositories);
    modal.set_repo_dir_picker([]() -> std::optional<std::string> { return std::string("/tmp/my-api"); });

    SettingsModal::Draft draft = modal.draft_for_test();
    const char* home = std::getenv("HOME");
    const std::string long_path = std::string(home && *home ? home : "/home/demo") +
                                  "/Dev/Very/Long/Nested/Path/iux_aufmerksamkeit";
    SettingsModal::Draft::RepoEntry repo;
    repo.name = "backend";
    repo.path = long_path;
    repo.description = "Core API service";
    repo.preset = "full";
    repo.enabled = true;
    repo.is_git = true;
    repo.exists = true;
    draft.repos.push_back(repo);

    SettingsModal::Draft::RepoEntry missing;
    missing.name = "old-web";
    missing.path = "/srv/missing";
    missing.preset = "read_only";
    missing.enabled = false;
    missing.is_git = false;
    missing.exists = false;
    draft.repos.push_back(missing);

    modal.set_draft_for_test(draft);

    const std::string collapsed_snap = render_modal(modal, 110, 38);
    // No duplicate "Repos" section header right below the pane title.
    {
        const std::size_t first = collapsed_snap.find("Repos");
        TAIJI_TUI_CHECK(first != std::string::npos);
        // Only nav label + pane subtitle (2 occurrences max), never a 3rd duplicate section header inside the body.
        std::size_t count = 0;
        std::size_t pos = 0;
        while ((pos = collapsed_snap.find("Repos", pos)) != std::string::npos) {
            ++count;
            pos += 5;
        }
        TAIJI_TUI_CHECK(count <= 2);
    }

    // Repos start collapsed by default as compact 1-line summaries with dot, compact RO/RW/SH badge, ~ + middle-ellipsized path.
    TAIJI_TUI_CHECK(collapsed_snap.find("▸ ● backend") != std::string::npos);
    TAIJI_TUI_CHECK(collapsed_snap.find("SH") != std::string::npos);
    TAIJI_TUI_CHECK(collapsed_snap.find("[git]") != std::string::npos);
    TAIJI_TUI_CHECK(collapsed_snap.find("Full/Shell") == std::string::npos);
    TAIJI_TUI_CHECK(collapsed_snap.find("iux_aufmerksamkeit") != std::string::npos);
    TAIJI_TUI_CHECK(collapsed_snap.find("~") != std::string::npos);
    TAIJI_TUI_CHECK(collapsed_snap.find("▸ ○ old-web") != std::string::npos);
    TAIJI_TUI_CHECK(collapsed_snap.find("!") != std::string::npos);
    TAIJI_TUI_CHECK(collapsed_snap.find("Read-Only") == std::string::npos);
    TAIJI_TUI_CHECK(collapsed_snap.find("Core API service") == std::string::npos);
    TAIJI_TUI_CHECK(collapsed_snap.find("Add Repo") != std::string::npos);
    TAIJI_TUI_CHECK(collapsed_snap.find("+ Add") != std::string::npos);

    // Expanding the first repo via Enter reveals its fields cleanly.
    tuinator::KeyPress enter;
    enter.key = tuinator::Key::Enter;
    TAIJI_TUI_CHECK(modal.handle_event(enter));

    const std::string expanded_snap = render_modal(modal, 110, 38);
    TAIJI_TUI_CHECK(expanded_snap.find("▾ ● backend") != std::string::npos);
    TAIJI_TUI_CHECK(expanded_snap.find("Core API service") != std::string::npos);
    TAIJI_TUI_CHECK(expanded_snap.find("Full/Shell") != std::string::npos);
    TAIJI_TUI_CHECK(expanded_snap.find("Alias") != std::string::npos);
    TAIJI_TUI_CHECK(expanded_snap.find("Path") != std::string::npos);
    TAIJI_TUI_CHECK(expanded_snap.find("Enabled") != std::string::npos);
    // No duplicate "Remove | Remove" text; shows [ Remove Repo ] danger pill.
    TAIJI_TUI_CHECK(expanded_snap.find("Remove Repo") != std::string::npos);

    // Focusing Path shows the full untruncated path in the bottom hint line.
    tuinator::KeyPress down;
    down.key = tuinator::Key::Down;
    TAIJI_TUI_CHECK(modal.handle_event(down)); // Alias
    TAIJI_TUI_CHECK(modal.handle_event(down)); // Path
    const std::string path_hint_snap = render_modal(modal, 110, 38);
    TAIJI_TUI_CHECK(path_hint_snap.find(long_path) != std::string::npos);

    // Check pill styling colors: Remove Repo uses danger red, + Add uses pill accent/chip styling,
    // enabled dot is green, disabled dot is gray.
    {
        modal.layout({0, 0, 110, 38});
        tuinator::MemoryTerminalBackend backend({110, 38});
        backend.init();
        backend.begin_frame();
        tuinator::Canvas canvas(backend);
        canvas.set_glyphs(tuinator::dark_theme().glyphs);
        tuinator::PaintContext ctx{canvas, tuinator::dark_theme()};
        modal.paint(ctx);
        backend.end_frame();
        bool found_red_remove = false;
        bool found_add_pill = false;
        bool found_green_dot = false;
        for (int y = 0; y < 38; ++y) {
            const auto& row = backend.cells()[static_cast<std::size_t>(y)];
            std::string line;
            for (const auto& cell : row) {
                line += cell.glyph;
            }
            if (line.find("Remove Repo") != std::string::npos) {
                for (int x = 0; x < 110; ++x) {
                    if (row[static_cast<std::size_t>(x)].glyph == "R" &&
                        row[static_cast<std::size_t>(x)].style.foreground_rgb.has_value()) {
                        const auto& fg = *row[static_cast<std::size_t>(x)].style.foreground_rgb;
                        if (fg.r > fg.g && fg.r > fg.b) {
                            found_red_remove = true;
                        }
                    }
                }
            }
            if (line.find("+ Add") != std::string::npos) {
                for (int x = 0; x < 110; ++x) {
                    if (row[static_cast<std::size_t>(x)].glyph == "+" &&
                        row[static_cast<std::size_t>(x)].style.background_rgb.has_value()) {
                        found_add_pill = true;
                    }
                }
            }
            if (line.find("backend") != std::string::npos) {
                for (int x = 0; x < 110; ++x) {
                    if (row[static_cast<std::size_t>(x)].glyph == "●" &&
                        row[static_cast<std::size_t>(x)].style.foreground_rgb.has_value()) {
                        const auto& fg = *row[static_cast<std::size_t>(x)].style.foreground_rgb;
                        if (fg.g > fg.r && fg.g > fg.b) {
                            found_green_dot = true;
                        }
                    }
                }
            }
        }
        TAIJI_TUI_CHECK(found_red_remove);
        TAIJI_TUI_CHECK(found_add_pill);
        TAIJI_TUI_CHECK(found_green_dot);
    }

    // Pressing 'd' on a repo header starts inline confirmation (does not silently delete immediately).
    tuinator::KeyPress up;
    up.key = tuinator::Key::Up;
    TAIJI_TUI_CHECK(modal.handle_event(up)); // Alias
    TAIJI_TUI_CHECK(modal.handle_event(up)); // backend header
    tuinator::KeyPress key_d;
    key_d.character = 'd';
    TAIJI_TUI_CHECK(modal.handle_event(key_d));
    const std::string confirm_del_snap = render_modal(modal, 110, 38);
    TAIJI_TUI_CHECK(confirm_del_snap.find("y/n") != std::string::npos || confirm_del_snap.find("Confirm") != std::string::npos);
    TAIJI_TUI_CHECK(modal.draft_for_test().repos.size() == 2);
    tuinator::KeyPress key_n;
    key_n.character = 'n';
    TAIJI_TUI_CHECK(modal.handle_event(key_n));
    TAIJI_TUI_CHECK(modal.draft_for_test().repos.size() == 2);

    // Accordion: collapsing back via Enter.
    TAIJI_TUI_CHECK(modal.handle_event(enter));
    const std::string recollapsed_snap = render_modal(modal, 110, 38);
    TAIJI_TUI_CHECK(recollapsed_snap.find("▸ ● backend") != std::string::npos);
    TAIJI_TUI_CHECK(recollapsed_snap.find("Core API service") == std::string::npos);

    // Accordion: expanding second repo closes the first if it was open.
    TAIJI_TUI_CHECK(modal.handle_event(enter)); // open backend
    TAIJI_TUI_CHECK(modal.handle_event(down)); // Alias
    TAIJI_TUI_CHECK(modal.handle_event(down)); // Path
    TAIJI_TUI_CHECK(modal.handle_event(down)); // Description
    TAIJI_TUI_CHECK(modal.handle_event(down)); // Enabled
    TAIJI_TUI_CHECK(modal.handle_event(down)); // Permissions
    TAIJI_TUI_CHECK(modal.handle_event(down)); // Remove Repo
    TAIJI_TUI_CHECK(modal.handle_event(down)); // old-web header
    TAIJI_TUI_CHECK(modal.handle_event(enter)); // open old-web -> closes backend!
    const std::string accordion_snap = render_modal(modal, 110, 38);
    TAIJI_TUI_CHECK(accordion_snap.find("▸ ● backend") != std::string::npos);
    TAIJI_TUI_CHECK(accordion_snap.find("▾ ○ old-web") != std::string::npos);

    // Dirty indicator & Esc discard confirmation.
    tuinator::KeyPress key_a;
    key_a.character = 'a';
    TAIJI_TUI_CHECK(modal.handle_event(key_a)); // opens Add Repo picker
    for (char ch : std::string("Browse")) {
        tuinator::KeyPress k;
        k.character = ch;
        TAIJI_TUI_CHECK(modal.handle_event(k));
    }
    TAIJI_TUI_CHECK(modal.handle_event(enter)); // invokes repo_dir_picker_ -> adds /tmp/my-api -> dirty!
    const std::string dirty_snap = render_modal(modal, 110, 38);
    TAIJI_TUI_CHECK(dirty_snap.find("Project Settings *") != std::string::npos);
    TAIJI_TUI_CHECK(dirty_snap.find("Unsaved changes") != std::string::npos);

    tuinator::KeyPress esc;
    esc.key = tuinator::Key::Escape;
    TAIJI_TUI_CHECK(modal.handle_event(esc)); // content -> nav
    TAIJI_TUI_CHECK(modal.handle_event(esc)); // nav while dirty -> discard confirm!
    TAIJI_TUI_CHECK(modal.is_open());
    const std::string discard_snap = render_modal(modal, 110, 38);
    TAIJI_TUI_CHECK(discard_snap.find("Discard") != std::string::npos);
    TAIJI_TUI_CHECK(modal.handle_event(key_n)); // cancel discard -> stays open
    TAIJI_TUI_CHECK(modal.is_open());
    TAIJI_TUI_CHECK(modal.handle_event(esc)); // open discard confirm again
    tuinator::KeyPress key_y;
    key_y.character = 'y';
    TAIJI_TUI_CHECK(modal.handle_event(key_y)); // confirm discard -> closes!
    TAIJI_TUI_CHECK(!modal.is_open());

    const std::string json = modal.build_settings_json_for_test();
    TAIJI_TUI_CHECK(json.find("\"repos\":[") != std::string::npos);
    TAIJI_TUI_CHECK(json.find("\"backend\"") != std::string::npos);
    TAIJI_TUI_CHECK(json.find("\"description\":\"Core API service\"") != std::string::npos);
    TAIJI_TUI_CHECK(json.find("\"preset\":\"full\"") != std::string::npos);
    TAIJI_TUI_CHECK(json.find("\"enabled\":false") != std::string::npos);
}

TAIJI_TUI_TEST(project_settings_repos_warns_when_tools_block_preset) {
    SettingsModal modal(tuinator::dark_theme());
    modal.open_surface(SettingsModal::Surface::Project);
    modal.select_category_for_test(SettingsModal::Category::Repositories);

    SettingsModal::Draft draft = modal.draft_for_test();
    draft.scope = "project";
    draft.repos.clear();
    SettingsModal::Draft::RepoEntry api;
    api.name = "api";
    api.path = "/tmp/api";
    api.preset = "read_edit";
    api.enabled = true;
    api.exists = true;
    draft.repos.push_back(api);
    SettingsModal::Draft::RepoEntry docs;
    docs.name = "docs";
    docs.path = "/tmp/docs";
    docs.preset = "read_only";
    docs.enabled = true;
    docs.exists = true;
    draft.repos.push_back(docs);
    // Globally deny write_file under Tools.
    draft.builtin_tools_deny = {"write_file"};
    // Also add a disabled repo to ensure disabled rows dim properly with gray ○ and never look yellow/active.
    SettingsModal::Draft::RepoEntry off_repo;
    off_repo.name = "lynx";
    off_repo.path = "/tmp/lynx";
    off_repo.preset = "read_edit";
    off_repo.enabled = false;
    off_repo.exists = true;
    draft.repos.push_back(off_repo);
    modal.set_draft_for_test(draft);

    const std::string collapsed_snap = render_modal(modal, 120, 38);
    // Collapsed rows use compact badges (RW / RO) rather than verbose Read+Edit (blocked by Tools).
    TAIJI_TUI_CHECK(collapsed_snap.find("RW") != std::string::npos);
    TAIJI_TUI_CHECK(collapsed_snap.find("RO") != std::string::npos);
    TAIJI_TUI_CHECK(collapsed_snap.find("Read+Edit (blocked by Tools)") == std::string::npos);

    // Check dark & nord theme colors: disabled repo header dot is dim gray (not yellow) and alias is dimmed;
    // enabled-but-blocked repo badge is amber/warn.
    auto check_repo_modal_colors = [&](const char* theme_id) {
        tuinator::Application tmp_app(tuinator::MemoryTerminalBackend::create({120, 38}));
        ui_apply_stylesheet(tmp_app, theme_id);
        modal.layout({0, 0, 120, 38});
        tuinator::MemoryTerminalBackend backend({120, 38});
        backend.init();
        backend.begin_frame();
        tuinator::Canvas canvas(backend);
        canvas.set_glyphs(tuinator::dark_theme().glyphs);
        tuinator::PaintContext ctx{canvas, tuinator::dark_theme()};
        modal.paint(ctx);
        backend.end_frame();
        const tuinator::Rgb expected_warn = ui_status_warn();
        const tuinator::Rgb expected_off = ui_toggle_off();
        bool found_api_warn = false;
        bool found_lynx_off_dot = false;
        bool found_lynx_not_yellow = true;
        for (int y = 0; y < 38; ++y) {
            const auto& row = backend.cells()[static_cast<std::size_t>(y)];
            std::string line;
            for (const auto& cell : row) {
                line += cell.glyph;
            }
            if (line.find("api") != std::string::npos && line.find("RW") != std::string::npos) {
                for (const auto& cell : row) {
                    if (cell.glyph == "R" && cell.style.foreground_rgb.has_value()) {
                        const auto& fg = *cell.style.foreground_rgb;
                        if (fg.r == expected_warn.r && fg.g == expected_warn.g && fg.b == expected_warn.b) {
                            found_api_warn = true;
                        }
                    }
                }
            }
            if (line.find("lynx") != std::string::npos) {
                for (const auto& cell : row) {
                    if (cell.glyph == "○" && cell.style.foreground_rgb.has_value()) {
                        const auto& fg = *cell.style.foreground_rgb;
                        if (fg.r == expected_off.r && fg.g == expected_off.g && fg.b == expected_off.b) {
                            found_lynx_off_dot = true;
                        }
                        if (fg.r == expected_warn.r && fg.g == expected_warn.g && fg.b == expected_warn.b) {
                            found_lynx_not_yellow = false;
                        }
                    }
                }
            }
        }
        TAIJI_TUI_CHECK(found_api_warn);
        TAIJI_TUI_CHECK(found_lynx_off_dot);
        TAIJI_TUI_CHECK(found_lynx_not_yellow);
    };
    check_repo_modal_colors("dark");
    check_repo_modal_colors("nord");
    {
        tuinator::Application tmp_app(tuinator::MemoryTerminalBackend::create({120, 38}));
        ui_apply_stylesheet(tmp_app, "dark");
    }

    // Expand api and check Permissions row value and hint.
    tuinator::KeyPress enter;
    enter.key = tuinator::Key::Enter;
    TAIJI_TUI_CHECK(modal.handle_event(enter));
    tuinator::KeyPress down;
    down.key = tuinator::Key::Down;
    for (int i = 0; i < 5; ++i) {
        TAIJI_TUI_CHECK(modal.handle_event(down)); // Alias -> Path -> Description -> Enabled -> Permissions
    }
    const std::string perm_snap = render_modal(modal, 120, 38);
    TAIJI_TUI_CHECK(perm_snap.find("Read+Edit (blocked by Tools)") != std::string::npos);
    TAIJI_TUI_CHECK(perm_snap.find("write_file") != std::string::npos);

    // Also test permissions deny rule (edit_file = deny on *).
    draft.builtin_tools_deny.clear();
    draft.permissions.push_back({"edit_file", "*", "deny"});
    modal.set_draft_for_test(draft);
    const std::string rule_snap = render_modal(modal, 120, 38);
    TAIJI_TUI_CHECK(rule_snap.find("Read+Edit (blocked by Tools)") != std::string::npos);
    TAIJI_TUI_CHECK(rule_snap.find("edit_file") != std::string::npos);
}

TAIJI_TUI_TEST(project_settings_add_repo_fuzzy_picker_supports_folders_and_tab_completion) {
    const auto base = std::filesystem::temp_directory_path() /
                      ("taiji-repo-picker-" + std::to_string(static_cast<long long>(::getpid())));
    std::error_code ec;
    std::filesystem::remove_all(base, ec);
    const auto target_dir = base / "alpha_service";
    std::filesystem::create_directories(target_dir);
    struct Cleanup {
        std::filesystem::path dir;
        ~Cleanup() {
            std::error_code e;
            std::filesystem::remove_all(dir, e);
        }
    } cleanup{base};

    SettingsModal modal(tuinator::dark_theme());
    modal.set_workspace_folders_provider([]() {
        return std::vector<SettingsModal::FolderOption>{
            {"Leodoras", "/home/Leodoras"},
            {"Dev", "/home/Leodoras/Dev"},
        };
    });
    bool picker_called = false;
    modal.set_repo_dir_picker([&]() -> std::optional<std::string> {
        picker_called = true;
        return "/tmp/picked-by-dialog";
    });
    modal.open_surface(SettingsModal::Surface::Project);
    modal.select_category_for_test(SettingsModal::Category::Repositories);

    SettingsModal::Draft draft = modal.draft_for_test();
    draft.scope = "project";
    draft.repos.clear();
    modal.set_draft_for_test(draft);

    // Pressing 'a' opens the Add Repo fuzzy picker with FOLDERS quick-import + OS picker option.
    tuinator::KeyPress key_a;
    key_a.character = 'a';
    TAIJI_TUI_CHECK(modal.handle_event(key_a));
    const std::string picker_snap = render_modal(modal, 120, 38);
    TAIJI_TUI_CHECK(picker_snap.find("Add Repo") != std::string::npos);
    TAIJI_TUI_CHECK(picker_snap.find("Leodoras") != std::string::npos);
    TAIJI_TUI_CHECK(picker_snap.find("Dev") != std::string::npos);
    TAIJI_TUI_CHECK(picker_snap.find("Browse") != std::string::npos);

    // Selecting the first folder (Leodoras) adds it directly and marks settings dirty.
    tuinator::KeyPress enter;
    enter.key = tuinator::Key::Enter;
    TAIJI_TUI_CHECK(modal.handle_event(enter));
    TAIJI_TUI_CHECK(modal.draft_for_test().repos.size() == 1);
    TAIJI_TUI_CHECK(modal.draft_for_test().repos[0].name == "Leodoras");
    TAIJI_TUI_CHECK(modal.draft_for_test().repos[0].path == "/home/Leodoras");

    // Reopen Add Repo picker, type a path prefix, press Tab to complete, Enter to add!
    TAIJI_TUI_CHECK(modal.handle_event(key_a));
    const std::string prefix = (base / "alp").string();
    for (char ch : prefix) {
        tuinator::KeyPress k;
        k.character = ch;
        TAIJI_TUI_CHECK(modal.handle_event(k));
    }
    tuinator::KeyPress tab;
    tab.key = tuinator::Key::Tab;
    TAIJI_TUI_CHECK(modal.handle_event(tab));
    const std::string completed_snap = render_modal(modal, 120, 38);
    TAIJI_TUI_CHECK(completed_snap.find("alpha_service") != std::string::npos);
    TAIJI_TUI_CHECK(modal.handle_event(enter));
    TAIJI_TUI_CHECK(modal.draft_for_test().repos.size() == 2);
    TAIJI_TUI_CHECK(modal.draft_for_test().repos[1].name == "alpha_service");
    TAIJI_TUI_CHECK(modal.draft_for_test().repos[1].path == target_dir.string());

    // Selecting Browse invokes the OS folder picker callback.
    TAIJI_TUI_CHECK(modal.handle_event(key_a));
    for (char ch : std::string("Browse")) {
        tuinator::KeyPress k;
        k.character = ch;
        TAIJI_TUI_CHECK(modal.handle_event(k));
    }
    TAIJI_TUI_CHECK(modal.handle_event(enter));
    TAIJI_TUI_CHECK(picker_called);
    TAIJI_TUI_CHECK(modal.draft_for_test().repos.size() == 3);
    TAIJI_TUI_CHECK(modal.draft_for_test().repos[2].path == "/tmp/picked-by-dialog");
}

TAIJI_TUI_TEST(project_settings_model_agent_tools_show_inherit_and_override_cascade) {
    SettingsModal modal(tuinator::dark_theme());
    std::string opened_instructions_path;
    modal.set_instructions_editor_launcher([&](const std::string& path) {
        opened_instructions_path = path;
        return true;
    });
    modal.open_surface(SettingsModal::Surface::Project);

    SettingsModal::Draft draft = modal.draft_for_test();
    draft.scope = "project";
    draft.provider = "local";
    draft.provider_options = {"local", "coder"};
    draft.provider_labels = {"Llama (Local)", "Coder API"};
    draft.provider_models = {"qwen3.8_27b", "gemma4_26b"};
    draft.model_default = "qwen3.8_27b";
    draft.temperature_default = 0.7;
    draft.max_tokens_default = 4096;
    draft.context_window_default = 65536;
    draft.max_steps = 25;
    draft.decisions_enabled = true;
    draft.memory_enabled = true;
    draft.council_enabled = false;
    draft.council_actors = {"taiji"};
    draft.chain_of_thought = "prompt";
    draft.mcp_available = {"work-mcp", "home-mcp"};
    draft.mcp_enabled = {"work-mcp", "home-mcp"};
    draft.skills_available = {"git-workflow", "sauerteig"};
    draft.builtin_tools_available = {"read_file", "edit_file", "delete_file"};
    draft.permissions = {{"edit_file", "AGENTS.md", "allow"}};
    draft.project_instructions_path = "/home/demo/.config/taiji/notebooks/alpha/instructions.md";
    modal.set_draft_for_test(draft);

    // 1. Model tab shows all 5 inherit rows (Provider, Model, Temperature, Max Tokens, Context Limit).
    modal.select_category_for_test(SettingsModal::Category::Model);
    const std::string model_snap = render_modal(modal, 120, 38);
    TAIJI_TUI_CHECK(model_snap.find("Provider") != std::string::npos);
    TAIJI_TUI_CHECK(model_snap.find("Model") != std::string::npos);
    TAIJI_TUI_CHECK(model_snap.find("Temperature") != std::string::npos);
    TAIJI_TUI_CHECK(model_snap.find("Max Tokens") != std::string::npos ||
                    model_snap.find("Max tokens") != std::string::npos);
    TAIJI_TUI_CHECK(model_snap.find("Context") != std::string::npos);
    TAIJI_TUI_CHECK(model_snap.find("inherit") != std::string::npos);
    TAIJI_TUI_CHECK(model_snap.find("Llama (Local)") != std::string::npos);

    // Override Provider with Right arrow, verify (override), then reset with 'r'.
    tuinator::KeyPress right;
    right.key = tuinator::Key::Right;
    TAIJI_TUI_CHECK(modal.handle_event(right));
    const std::string model_override_snap = render_modal(modal, 120, 38);
    TAIJI_TUI_CHECK(modal.draft_for_test().project_provider == "coder");
    TAIJI_TUI_CHECK(model_override_snap.find("(override)") != std::string::npos);
    tuinator::KeyPress key_r;
    key_r.character = 'r';
    TAIJI_TUI_CHECK(modal.handle_event(key_r));
    TAIJI_TUI_CHECK(modal.draft_for_test().project_provider.empty());

    // 2. Agent tab shows Execution, Council, Thinking, and Project instructions (no stray Default provider).
    modal.select_category_for_test(SettingsModal::Category::AgentBehaviour);
    const std::string agent_snap = render_modal(modal, 120, 38);
    TAIJI_TUI_CHECK(agent_snap.find("Default provider") == std::string::npos &&
                    agent_snap.find("Default Provider") == std::string::npos);
    TAIJI_TUI_CHECK(agent_snap.find("Execution") != std::string::npos);
    TAIJI_TUI_CHECK(agent_snap.find("Max Steps") != std::string::npos ||
                    agent_snap.find("Max steps") != std::string::npos);
    TAIJI_TUI_CHECK(agent_snap.find("Decisions") != std::string::npos);
    TAIJI_TUI_CHECK(agent_snap.find("Memory") != std::string::npos);
    TAIJI_TUI_CHECK(agent_snap.find("Council") != std::string::npos);
    TAIJI_TUI_CHECK(agent_snap.find("Chain of Thought") != std::string::npos ||
                    agent_snap.find("Chain of thought") != std::string::npos);
    TAIJI_TUI_CHECK(agent_snap.find("View/Edit") != std::string::npos);
    TAIJI_TUI_CHECK(agent_snap.find("Open in Editor") != std::string::npos);
    // Navigate down to Project instructions:
    // Right + Enter activates "Open in Editor" directly; Left + Enter opens the in-app overlay.
    tuinator::KeyPress down;
    down.key = tuinator::Key::Down;
    for (int i = 0; i < 6; ++i) {
        TAIJI_TUI_CHECK(modal.handle_event(down));
    }
    tuinator::KeyPress left;
    left.key = tuinator::Key::Left;
    tuinator::KeyPress enter;
    enter.key = tuinator::Key::Enter;
    TAIJI_TUI_CHECK(modal.handle_event(right));
    TAIJI_TUI_CHECK(modal.handle_event(enter));
    TAIJI_TUI_CHECK(opened_instructions_path == "/home/demo/.config/taiji/notebooks/alpha/instructions.md");
    TAIJI_TUI_CHECK(!modal.instructions_overlay_open());

    opened_instructions_path.clear();
    TAIJI_TUI_CHECK(modal.handle_event(left));
    TAIJI_TUI_CHECK(modal.handle_event(enter));
    TAIJI_TUI_CHECK(modal.instructions_overlay_open());
    tuinator::KeyPress ctrl_e;
    ctrl_e.character = 'e';
    ctrl_e.ctrl = true;
    TAIJI_TUI_CHECK(modal.handle_event(ctrl_e));
    TAIJI_TUI_CHECK(opened_instructions_path == "/home/demo/.config/taiji/notebooks/alpha/instructions.md");
    tuinator::KeyPress esc;
    esc.key = tuinator::Key::Escape;
    TAIJI_TUI_CHECK(modal.handle_event(esc));
    TAIJI_TUI_CHECK(!modal.instructions_overlay_open());
    TAIJI_TUI_CHECK(modal.is_open());

    // 3. Tools tab shows MCP Servers, Skills, Built-in tools with 4-state cycle & provenance (no stray Default provider).
    modal.select_category_for_test(SettingsModal::Category::ToolsSkills);
    const std::string tools_snap = render_modal(modal, 120, 38);
    TAIJI_TUI_CHECK(tools_snap.find("Default provider") == std::string::npos &&
                    tools_snap.find("Default Provider") == std::string::npos);
    TAIJI_TUI_CHECK(tools_snap.find("MCP Servers") != std::string::npos);
    TAIJI_TUI_CHECK(tools_snap.find("work-mcp") != std::string::npos);
    TAIJI_TUI_CHECK(tools_snap.find("Skills") != std::string::npos);
    TAIJI_TUI_CHECK(tools_snap.find("git-workflow") != std::string::npos);
    TAIJI_TUI_CHECK(tools_snap.find("Built-in tools") != std::string::npos);
    TAIJI_TUI_CHECK(tools_snap.find("global=") != std::string::npos);
    TAIJI_TUI_CHECK(tools_snap.find("AGENTS.md=allow") != std::string::npos);

    // Move to edit_file (2 MCP + 2 Skills + 1 read_file = 5 Downs) and cycle inherit -> allow -> ask -> deny -> inherit.
    for (int i = 0; i < 5; ++i) {
        TAIJI_TUI_CHECK(modal.handle_event(down));
    }
    TAIJI_TUI_CHECK(modal.handle_event(right));
    TAIJI_TUI_CHECK(modal.draft_for_test().project_builtin_tool_policy.at("edit_file") == "allow");
    const std::string proj_prov_snap = render_modal(modal, 120, 38);
    TAIJI_TUI_CHECK(proj_prov_snap.find("project=allow") != std::string::npos);

    // Backspace resets back to inherit.
    tuinator::KeyPress bs;
    bs.key = tuinator::Key::Backspace;
    TAIJI_TUI_CHECK(modal.handle_event(bs));
    TAIJI_TUI_CHECK(modal.draft_for_test().project_builtin_tool_policy.count("edit_file") == 0);
}

TAIJI_TUI_TEST(project_instructions_overlay_reads_edits_saves_and_launches_editor) {
    const std::filesystem::path tmp_dir =
        std::filesystem::temp_directory_path() / ("taiji_instr_test_" + std::to_string(getpid()));
    std::filesystem::remove_all(tmp_dir);
    std::filesystem::create_directories(tmp_dir);
    const std::filesystem::path instr_path = tmp_dir / "instructions.md";
    {
        std::ofstream out(instr_path);
        out << "# Projekt Regeln\n"
            << "Bitte antworte immer kurz, präzise und mit klickbaren Dateilinks am Ende der Antwort.";
    }

    SettingsModal modal(tuinator::dark_theme());
    std::string launched_path;
    modal.set_instructions_editor_launcher([&](const std::string& path) {
        launched_path = path;
        // Verify pending in-app edits were flushed before launching external editor, then modify externally.
        std::ifstream in(path);
        std::ostringstream ss;
        ss << in.rdbuf();
        const std::string before = ss.str();
        std::ofstream out(path, std::ios::trunc);
        out << before << "\nExtern ergänzt";
        return true;
    });
    modal.open_surface(SettingsModal::Surface::Project);
    SettingsModal::Draft draft = modal.draft_for_test();
    draft.scope = "project";
    draft.project_instructions_path = instr_path.string();
    modal.set_draft_for_test(draft);
    modal.select_category_for_test(SettingsModal::Category::AgentBehaviour);
    render_modal(modal, 120, 38);

    // Move to Project instructions and open the overlay.
    tuinator::KeyPress down;
    down.key = tuinator::Key::Down;
    for (int i = 0; i < 6; ++i) {
        TAIJI_TUI_CHECK(modal.handle_event(down));
    }
    tuinator::KeyPress enter;
    enter.key = tuinator::Key::Enter;
    TAIJI_TUI_CHECK(modal.handle_event(enter));
    TAIJI_TUI_CHECK(modal.instructions_overlay_open());
    TAIJI_TUI_CHECK(!modal.instructions_overlay_dirty());

    const std::string open_snap = render_modal(modal, 120, 38);
    TAIJI_TUI_CHECK(open_snap.find("Project Instructions") != std::string::npos);
    TAIJI_TUI_CHECK(open_snap.find("Projekt Regeln") != std::string::npos);
    // Soft wrapping keeps the tail of a long sentence visible inside the overlay.
    TAIJI_TUI_CHECK(open_snap.find("klickbaren Dateilinks") != std::string::npos);
    TAIJI_TUI_CHECK(open_snap.find("Open in $EDITOR") != std::string::npos);
    TAIJI_TUI_CHECK(open_snap.find("Save") != std::string::npos);
    TAIJI_TUI_CHECK(open_snap.find("Close") != std::string::npos);

    // Move to end of line 1, insert newline, type "Neu".
    tuinator::KeyPress end_key;
    end_key.key = tuinator::Key::End;
    TAIJI_TUI_CHECK(modal.handle_event(end_key));
    TAIJI_TUI_CHECK(modal.handle_event(enter));
    for (const char ch : std::string("Neu")) {
        tuinator::KeyPress kp;
        kp.character = ch;
        TAIJI_TUI_CHECK(modal.handle_event(kp));
    }
    TAIJI_TUI_CHECK(modal.instructions_overlay_dirty());
    const std::string dirty_snap = render_modal(modal, 120, 38);
    TAIJI_TUI_CHECK(dirty_snap.find("Neu") != std::string::npos);

    // First Esc warns about unsaved changes instead of closing.
    tuinator::KeyPress esc;
    esc.key = tuinator::Key::Escape;
    TAIJI_TUI_CHECK(modal.handle_event(esc));
    TAIJI_TUI_CHECK(modal.instructions_overlay_open());
    const std::string warn_snap = render_modal(modal, 120, 38);
    TAIJI_TUI_CHECK(warn_snap.find("Unsaved") != std::string::npos);

    // Ctrl+S persists changes to disk and clears dirty flag.
    tuinator::KeyPress ctrl_s;
    ctrl_s.character = 's';
    ctrl_s.ctrl = true;
    TAIJI_TUI_CHECK(modal.handle_event(ctrl_s));
    TAIJI_TUI_CHECK(!modal.instructions_overlay_dirty());
    {
        std::ifstream in(instr_path);
        std::ostringstream ss;
        ss << in.rdbuf();
        TAIJI_TUI_CHECK(ss.str().find("# Projekt Regeln\nNeu\n") != std::string::npos);
    }

    // Type one more unsaved marker, then press Ctrl+E -> flushes buffer, launches $EDITOR, reloads external change.
    for (const char ch : std::string("!")) {
        tuinator::KeyPress kp;
        kp.character = ch;
        TAIJI_TUI_CHECK(modal.handle_event(kp));
    }
    TAIJI_TUI_CHECK(modal.instructions_overlay_dirty());
    tuinator::KeyPress ctrl_e;
    ctrl_e.character = 'e';
    ctrl_e.ctrl = true;
    TAIJI_TUI_CHECK(modal.handle_event(ctrl_e));
    TAIJI_TUI_CHECK(launched_path == instr_path.string());
    TAIJI_TUI_CHECK(!modal.instructions_overlay_dirty());
    const std::string reloaded_snap = render_modal(modal, 120, 38);
    TAIJI_TUI_CHECK(reloaded_snap.find("Neu!") != std::string::npos);
    TAIJI_TUI_CHECK(reloaded_snap.find("Extern ergänzt") != std::string::npos);

    // Clean Esc closes only the instructions overlay, leaving Settings open.
    TAIJI_TUI_CHECK(modal.handle_event(esc));
    TAIJI_TUI_CHECK(!modal.instructions_overlay_open());
    TAIJI_TUI_CHECK(modal.is_open());

    // Opening a missing file shows placeholder without creating it on disk or marking dirty.
    const std::filesystem::path missing_path = tmp_dir / "new_project" / "instructions.md";
    draft.project_instructions_path = missing_path.string();
    modal.set_draft_for_test(draft);
    modal.select_category_for_test(SettingsModal::Category::AgentBehaviour);
    render_modal(modal, 120, 38);
    for (int i = 0; i < 6; ++i) {
        TAIJI_TUI_CHECK(modal.handle_event(down));
    }
    TAIJI_TUI_CHECK(modal.handle_event(enter));
    TAIJI_TUI_CHECK(modal.instructions_overlay_open());
    TAIJI_TUI_CHECK(!modal.instructions_overlay_dirty());
    TAIJI_TUI_CHECK(!std::filesystem::exists(missing_path));
    const std::string empty_snap = render_modal(modal, 120, 38);
    TAIJI_TUI_CHECK(empty_snap.find("Write project instructions") != std::string::npos);

    std::filesystem::remove_all(tmp_dir);
}
