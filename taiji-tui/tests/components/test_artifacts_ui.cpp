#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/core/application.hpp>
#include <tuinator/core/event.hpp>
#include <tuinator/testing/widget_query.hpp>

#include "chat_app.hpp"
#include "settings_modal.hpp"
#include "sidebar_section_list.hpp"
#include "support/test_harness.hpp"
#include "text_preview_overlay.hpp"
#include "ui_locale.hpp"
#include "ui_test_ids.hpp"
#include "ui_theme.hpp"

#include <cstdlib>
#include <filesystem>
#include <string>

namespace {

SidebarSectionList* find_section(tuinator::Application& app, const std::string& id) {
    return dynamic_cast<SidebarSectionList*>(tuinator::testing::find_by_selector(*app.root(), id));
}

struct ScopedTempEnv {
    std::string prev_xdg;
    std::string prev_data;
    std::string prev_home;
    bool had_xdg = false;
    bool had_data = false;
    bool had_home = false;
    std::filesystem::path dir;
    std::filesystem::path prev_cwd;

    ScopedTempEnv() : prev_cwd(std::filesystem::current_path()) {
        if (const char* v = std::getenv("XDG_CONFIG_HOME")) {
            had_xdg = true;
            prev_xdg = v;
        }
        if (const char* v = std::getenv("XDG_DATA_HOME")) {
            had_data = true;
            prev_data = v;
        }
        if (const char* v = std::getenv("HOME")) {
            had_home = true;
            prev_home = v;
        }
        dir = std::filesystem::temp_directory_path() /
              ("taiji-artifacts-ui-test-" + std::to_string(reinterpret_cast<std::uintptr_t>(this)));
        std::filesystem::remove_all(dir);
        std::filesystem::create_directories(dir / "cfg");
        std::filesystem::create_directories(dir / "data");
        std::filesystem::create_directories(dir / "home");
        setenv("XDG_CONFIG_HOME", (dir / "cfg").c_str(), 1);
        setenv("XDG_DATA_HOME", (dir / "data").c_str(), 1);
        setenv("HOME", (dir / "home").c_str(), 1);
        std::filesystem::current_path(dir);
    }

    ~ScopedTempEnv() {
        if (had_xdg) {
            setenv("XDG_CONFIG_HOME", prev_xdg.c_str(), 1);
        } else {
            unsetenv("XDG_CONFIG_HOME");
        }
        if (had_data) {
            setenv("XDG_DATA_HOME", prev_data.c_str(), 1);
        } else {
            unsetenv("XDG_DATA_HOME");
        }
        if (had_home) {
            setenv("HOME", prev_home.c_str(), 1);
        } else {
            unsetenv("HOME");
        }
        std::error_code ec;
        std::filesystem::current_path(prev_cwd, ec);
        std::filesystem::remove_all(dir, ec);
    }
};

void check_sidebar_artifacts_for_theme(const std::string& theme_id) {
    ScopedTempEnv env;
    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 48}));
    (void)ui_apply_stylesheet(app, theme_id);
    ChatApp chat(app);
    chat.set_root();
    ui_set_locale("en");
    chat.refresh_shell_strings_for_test();

    SidebarSectionList* artifacts = find_section(app, taiji::ui::test_id::kSidebarArtifacts);
    TAIJI_TUI_CHECK(artifacts != nullptr);
    if (!artifacts) {
        return;
    }

    // Empty hides Artifacts section.
    chat.apply_artifacts_sidebar_from_json_for_test(R"({"dir":"","artifacts":[]})");
    TAIJI_TUI_CHECK(artifacts->items().empty());

    // Populated shows count, compact kind badges, and version tag.
    chat.apply_artifacts_sidebar_from_json_for_test(R"({
        "dir": "/tmp/artifacts",
        "artifacts": [
            {"id":"spec","kind":"document","title":"Design Spec","file_path":"spec_v1.md","abs_path":"/tmp/artifacts/spec_v1.md","version":1,"chat_id":"chat-1","model":"qwen3","size_bytes":2048},
            {"id":"fox","kind":"image","title":"Neon Fox","file_path":"fox_v1.png","abs_path":"/tmp/artifacts/fox_v1.png","version":2,"chat_id":"chat-2","model":"flux","prompt":"neon fox","size_bytes":51200},
            {"id":"diagram","kind":"svg","title":"Flow","file_path":"diagram_v1.svg","abs_path":"/tmp/artifacts/diagram_v1.svg","version":1,"size_bytes":600}
        ]
    })");

    TAIJI_TUI_CHECK(artifacts->heading() == "Artifacts (3)");
    const auto& items = artifacts->rich_items();
    TAIJI_TUI_CHECK(items.size() == 3);
    if (items.size() == 3) {
        TAIJI_TUI_CHECK(items[0].badge_text == "DOC");
        TAIJI_TUI_CHECK(items[0].status_text == "v1");
        TAIJI_TUI_CHECK(items[1].badge_text == "IMG");
        TAIJI_TUI_CHECK(items[1].status_text == "v2");
        TAIJI_TUI_CHECK(items[2].badge_text == "SVG");
    }

    // Space expands metadata details.
    chat.toggle_sidebar_artifact_expand_for_test(0);
    TAIJI_TUI_CHECK(artifacts->rich_items()[0].expanded);
    TAIJI_TUI_CHECK(artifacts->rich_items()[0].sub_text.find("2.0k B") != std::string::npos);

    // Activating binary media opens via external media opener hook (never dumps binary into text preview).
    std::string opened_external;
    chat.set_external_opener_for_test([&](const std::string& p) {
        opened_external = p;
        return true;
    });
    chat.activate_sidebar_artifact_for_test(1);
    TAIJI_TUI_CHECK(opened_external == "/tmp/artifacts/fox_v1.png");
    TAIJI_TUI_CHECK(!chat.artifact_preview_overlay_open_for_test());

    // Activating text artifact opens TextPreviewOverlay with promote enabled.
    chat.set_artifact_preview_loader_for_test([](const std::string& id) {
        taiji::ui::TextPreviewData d;
        d.title = "Design Spec";
        d.abs_path = "/tmp/artifacts/" + id + "_v1.md";
        d.meta = "document · v1 · 2 lines";
        d.content = "# Spec\nBody text\n";
        d.can_promote = true;
        d.promote_id = id;
        return d;
    });
    chat.activate_sidebar_artifact_for_test(0);
    TAIJI_TUI_CHECK(chat.artifact_preview_overlay_open_for_test());
}

void check_preview_overlay_promote_and_truncated() {
    auto backend = tuinator::MemoryTerminalBackend::create({100, 26});
    auto& mem = *backend;
    tuinator::Canvas canvas(mem);
    taiji::ui::TextPreviewOverlay overlay;

    std::string promoted_id;
    overlay.set_on_promote([&](const taiji::ui::TextPreviewData& d) {
        promoted_id = d.promote_id;
    });

    taiji::ui::TextPreviewData data;
    data.title = "Spec";
    data.abs_path = "/tmp/spec_v1.md";
    data.meta = "document · v1";
    data.content = "line 1\nline 2\n";
    data.read_only = true;
    data.truncated = true;
    data.can_promote = true;
    data.promote_id = "spec";
    overlay.open(data);

    overlay.paint(canvas, {0, 0, 100, 26});
    const std::string snap = mem.snapshot();
    TAIJI_TUI_CHECK(snap.find("[truncated]") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("p Promote") != std::string::npos);

    tuinator::KeyPress p_key;
    p_key.key = tuinator::Key::Unknown;
    p_key.character = 'p';
    overlay.handle_event(p_key, 10);
    TAIJI_TUI_CHECK(promoted_id == "spec");
}

} // namespace

TAIJI_TUI_TEST(artifacts_sidebar_dark_and_nord) {
    check_sidebar_artifacts_for_theme("dark");
    check_sidebar_artifacts_for_theme("nord");
}

TAIJI_TUI_TEST(artifacts_preview_overlay_promote_and_truncated) {
    check_preview_overlay_promote_and_truncated();
}

TAIJI_TUI_TEST(settings_artifacts_tab_dark_and_nord) {
    for (const std::string& theme : {std::string("dark"), std::string("nord")}) {
        ScopedTempEnv env;
        tuinator::Application app(tuinator::MemoryTerminalBackend::create({160, 48}));
        (void)ui_apply_stylesheet(app, theme);
        SettingsModal modal(tuinator::dark_theme());
        modal.layout({0, 0, 160, 48});
        modal.open_surface(SettingsModal::Surface::Personal);
        modal.select_category_for_test(SettingsModal::Category::Artifacts);
        modal.set_artifacts_snapshot_for_test(R"({
            "dir": "/tmp/artifacts",
            "artifacts": [
                {"id":"spec","kind":"document","title":"Die kleine Begegnung im dunklen Nebelwald","file_path":"spec_v1.md","abs_path":"/tmp/artifacts/spec_v1.md","version":1,"size_bytes":576,"chat_id":"1798294984173440352","model":"gemma4_26b-128k","created_at":"2026-12-26T15:23:05Z"},
                {"id":"fox","kind":"image","title":"Neon Fox","file_path":"fox_v1.png","abs_path":"/tmp/artifacts/fox_v1.png","version":2,"size_bytes":4096}
            ]
        })");
        auto backend = tuinator::MemoryTerminalBackend::create({160, 48});
        tuinator::Canvas canvas(*backend);
        tuinator::PaintContext ctx{canvas, tuinator::dark_theme()};
        modal.paint(ctx);
        const std::string snap = backend->snapshot();
        TAIJI_TUI_CHECK(snap.find("Artifacts") != std::string::npos);
        TAIJI_TUI_CHECK(snap.find("Die kleine") != std::string::npos);
        TAIJI_TUI_CHECK(snap.find("Neon Fox") != std::string::npos);
        TAIJI_TUI_CHECK(snap.find("[DOC]") != std::string::npos);
        TAIJI_TUI_CHECK(snap.find("[IMG]") != std::string::npos);
        // Header truncation must leave spacing before "v1 · 576 B" (never "...v1").
        TAIJI_TUI_CHECK(snap.find("...v1") == std::string::npos);
        TAIJI_TUI_CHECK(snap.find("v1 · 576 B") != std::string::npos);

        // Helper to locate a text substring inside rendered cells.
        auto find_pos = [&](const tuinator::MemoryTerminalBackend& b, const std::string& needle,
                            int& out_row, int& out_col) -> bool {
            const auto& rows = b.cells();
            for (int r = 0; r < static_cast<int>(rows.size()); ++r) {
                const auto& row_cells = rows[static_cast<std::size_t>(r)];
                std::string line;
                for (const auto& cell : row_cells) {
                    line += cell.glyph.empty() ? std::string(1, static_cast<char>(cell.ch)) : cell.glyph;
                }
                const std::size_t pos = line.find(needle);
                if (pos != std::string::npos) {
                    std::size_t bytes = 0;
                    std::size_t col = 0;
                    for (; col < row_cells.size() && bytes < pos; ++col) {
                        const auto& c = row_cells[col];
                        bytes += c.glyph.empty() ? 1 : c.glyph.size();
                    }
                    out_row = r;
                    out_col = static_cast<int>(col);
                    return true;
                }
            }
            return false;
        };
        auto color_close = [](tuinator::Rgb a, tuinator::Rgb b, int tol) {
            return std::abs(static_cast<int>(a.r) - static_cast<int>(b.r)) <= tol &&
                   std::abs(static_cast<int>(a.g) - static_cast<int>(b.g)) <= tol &&
                   std::abs(static_cast<int>(a.b) - static_cast<int>(b.b)) <= tol;
        };

        // Expand the first artifact (Enter on the first artifact_toggle row).
        tuinator::KeyPress enter;
        enter.key = tuinator::Key::Enter;
        modal.handle_event(enter);
        auto expanded_backend = tuinator::MemoryTerminalBackend::create({160, 48});
        tuinator::Canvas expanded_canvas(*expanded_backend);
        tuinator::PaintContext expanded_ctx{expanded_canvas, tuinator::dark_theme()};
        modal.paint(expanded_ctx);
        const std::string expanded_snap = expanded_backend->snapshot();
        // Raw 19-digit numeric chat_id must not appear; readable date must appear.
        TAIJI_TUI_CHECK(expanded_snap.find("1798294984173440352") == std::string::npos);
        TAIJI_TUI_CHECK(expanded_snap.find("2026-12-26") != std::string::npos);
        // Horizontal button bar: Preview (left), Promote to Source (center), Remove Artifact (right).
        int p_row = -1, p_col = -1;
        int m_row = -1, m_col = -1;
        int r_row = -1, r_col = -1;
        TAIJI_TUI_CHECK(find_pos(*expanded_backend, "Preview", p_row, p_col));
        TAIJI_TUI_CHECK(find_pos(*expanded_backend, "Promote to Source", m_row, m_col));
        TAIJI_TUI_CHECK(find_pos(*expanded_backend, "Remove Artifact", r_row, r_col));
        TAIJI_TUI_CHECK(p_row >= 0 && p_row == m_row && m_row == r_row);
        TAIJI_TUI_CHECK(p_col < m_col && m_col < r_col);
        // Filled BACKGROUND colors come from the active theme (accent for Preview, danger for Remove).
        if (p_row >= 0 && p_col >= 0) {
            const auto bg = expanded_backend->cells()[static_cast<std::size_t>(p_row)][static_cast<std::size_t>(p_col)].style.background_rgb;
            TAIJI_TUI_CHECK(bg.has_value() && color_close(*bg, ui_accent(), 45));
        }
        if (r_row >= 0 && r_col >= 0) {
            const auto bg = expanded_backend->cells()[static_cast<std::size_t>(r_row)][static_cast<std::size_t>(r_col)].style.background_rgb;
            TAIJI_TUI_CHECK(bg.has_value() && color_close(*bg, ui_danger(), 45));
        }

        // Once the artifact is already present in sources (matching origin_path), show "Promoted".
        modal.set_sources_snapshot_for_test(R"({
            "is_notebook": true,
            "sources": [
                {"id":"spec-src","title":"Die kleine Begegnung","origin_path":"/tmp/artifacts/spec_v1.md","kind":"md","mode":"idx","status":"ready","scope":"project"}
            ]
        })");
        auto promoted_backend = tuinator::MemoryTerminalBackend::create({160, 48});
        tuinator::Canvas promoted_canvas(*promoted_backend);
        tuinator::PaintContext promoted_ctx{promoted_canvas, tuinator::dark_theme()};
        modal.paint(promoted_ctx);
        const std::string promoted_snap = promoted_backend->snapshot();
        TAIJI_TUI_CHECK(promoted_snap.find("Promoted") != std::string::npos);
        TAIJI_TUI_CHECK(promoted_snap.find("Promote to Source") == std::string::npos);

        // Mouse-clicking the rendered "Remove Artifact" pill twice (confirm + remove) must delete it,
        // even when the artifact was already promoted.
        int rm_row = -1, rm_col = -1;
        TAIJI_TUI_CHECK(find_pos(*promoted_backend, "Remove Artifact", rm_row, rm_col));
        auto click_at = [&](int x, int y) {
            tuinator::MouseEvent down;
            down.action = tuinator::MouseAction::Click;
            down.button = tuinator::MouseButton::Left;
            down.position = {x, y};
            modal.handle_event(down);
            tuinator::MouseEvent up;
            up.action = tuinator::MouseAction::Release;
            up.button = tuinator::MouseButton::Left;
            up.position = {x, y};
            modal.handle_event(up);
        };
        if (rm_row >= 0 && rm_col >= 0) {
            click_at(rm_col + 2, rm_row);
            auto confirm_backend = tuinator::MemoryTerminalBackend::create({160, 48});
            tuinator::Canvas confirm_canvas(*confirm_backend);
            tuinator::PaintContext confirm_ctx{confirm_canvas, tuinator::dark_theme()};
            modal.paint(confirm_ctx);
            const std::string confirm_snap = confirm_backend->snapshot();
            TAIJI_TUI_CHECK(confirm_snap.find("Confirm Remove?") != std::string::npos);

            int cf_row = -1, cf_col = -1;
            TAIJI_TUI_CHECK(find_pos(*confirm_backend, "Confirm Remove?", cf_row, cf_col));
            if (cf_row >= 0 && cf_col >= 0) {
                click_at(cf_col + 2, cf_row);
                auto after_backend = tuinator::MemoryTerminalBackend::create({160, 48});
                tuinator::Canvas after_canvas(*after_backend);
                tuinator::PaintContext after_ctx{after_canvas, tuinator::dark_theme()};
                modal.paint(after_ctx);
                const std::string after_snap = after_backend->snapshot();
                TAIJI_TUI_CHECK(after_snap.find("Die kleine") == std::string::npos);
                TAIJI_TUI_CHECK(after_snap.find("Neon Fox") != std::string::npos);
            }
        }
    }
}
