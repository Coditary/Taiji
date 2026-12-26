#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/core/application.hpp>
#include <tuinator/core/event.hpp>
#include <tuinator/testing/app_driver.hpp>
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
#include <fstream>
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
              ("taiji-sources-ui-test-" + std::to_string(reinterpret_cast<std::uintptr_t>(this)));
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

void check_sidebar_sources_for_theme(const std::string& theme_id) {
    ScopedTempEnv env;
    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 48}));
    (void)ui_apply_stylesheet(app, theme_id);
    ChatApp chat(app);
    chat.set_root();
    ui_set_locale("en");
    chat.refresh_shell_strings_for_test();

    SidebarSectionList* sources = find_section(app, taiji::ui::test_id::kSidebarSources);
    tuinator::Widget* caps = tuinator::testing::find_by_selector(*app.root(), taiji::ui::test_id::kSidebarCapabilities);
    TAIJI_TUI_CHECK(sources != nullptr && caps != nullptr);
    if (!sources || !caps) {
        return;
    }

    // 1. Non-notebook project with NO sources hides Sources section.
    chat.apply_sources_sidebar_from_json_for_test(R"({"is_notebook":false,"sources":[],"global_sources":[]})");
    TAIJI_TUI_CHECK(sources->items().empty());

    // 1b. Non-notebook standalone chat WITH active global sources shows them in CAPABILITIES -> Sources!
    chat.apply_sources_sidebar_from_json_for_test(R"({
        "is_notebook": false,
        "sources": [],
        "global_sources": [
            {"id":"linux","title":"linux.md","kind":"md","mode":"idx","token_estimate":900,"line_count":60,"status":"ready","scope":"global"}
        ]
    })");
    TAIJI_TUI_CHECK(sources->heading() == "Sources (1/1)");
    TAIJI_TUI_CHECK(sources->header_badge() == "●");
    TAIJI_TUI_CHECK(sources->rich_items().size() == 1);
    TAIJI_TUI_CHECK(sources->rich_items()[0].badge_text == "IDX");

    // 2. Notebook project with mixed PIN / IDX / OFF / ERROR sources.
    chat.apply_sources_sidebar_from_json_for_test(R"({
        "is_notebook": true,
        "pinned_chars": 4200,
        "max_pinned_chars": 12000,
        "sources": [
            {"id":"spec","title":"spec.md","kind":"md","mode":"pin","token_estimate":1200,"line_count":142,"status":"ready"},
            {"id":"lecture","title":"lecture.pdf","kind":"pdf","mode":"idx","token_estimate":5400,"line_count":300,"status":"ready"},
            {"id":"old","title":"old-notes.md","kind":"md","mode":"off","token_estimate":800,"line_count":40,"status":"ready"},
            {"id":"broken","title":"broken.pdf","kind":"pdf","mode":"idx","token_estimate":0,"line_count":0,"status":"error","error_msg":"pdf is encrypted"}
        ]
    })");

    TAIJI_TUI_CHECK(sources->heading() == "Sources (2/4)");
    TAIJI_TUI_CHECK(sources->header_badge() == "◐");
    TAIJI_TUI_CHECK(sources->header_badge_kind() == "warn");

    const auto& items = sources->rich_items();
    TAIJI_TUI_CHECK(items.size() == 4);
    if (items.size() == 4) {
        // PIN active
        TAIJI_TUI_CHECK(items[0].badge_text == "PIN");
        TAIJI_TUI_CHECK(items[0].status_text == "●");
        TAIJI_TUI_CHECK(items[0].status_kind == "ok");
        TAIJI_TUI_CHECK(!items[0].dimmed);
        // IDX active
        TAIJI_TUI_CHECK(items[1].badge_text == "IDX");
        TAIJI_TUI_CHECK(items[1].status_text == "●");
        TAIJI_TUI_CHECK(items[1].status_kind == "ok");
        TAIJI_TUI_CHECK(!items[1].dimmed);
        // OFF dimmed
        TAIJI_TUI_CHECK(items[2].badge_text == "IDX");
        TAIJI_TUI_CHECK(items[2].status_text == "○");
        TAIJI_TUI_CHECK(items[2].status_kind == "idle");
        TAIJI_TUI_CHECK(items[2].dimmed);
        // ERROR red !
        TAIJI_TUI_CHECK(items[3].badge_text == "!");
        TAIJI_TUI_CHECK(items[3].badge_kind == "deny");
        TAIJI_TUI_CHECK(items[3].status_text == "●");
        TAIJI_TUI_CHECK(items[3].status_kind == "deny");
    }

    // 3. Space toggles PIN -> OFF -> remembers PIN on re-toggle.
    chat.toggle_sidebar_source_for_test(0);
    TAIJI_TUI_CHECK(sources->rich_items()[0].dimmed);
    TAIJI_TUI_CHECK(sources->heading() == "Sources (1/4)");
    chat.toggle_sidebar_source_for_test(0);
    TAIJI_TUI_CHECK(!sources->rich_items()[0].dimmed);
    TAIJI_TUI_CHECK(sources->rich_items()[0].badge_text == "PIN");
    TAIJI_TUI_CHECK(sources->heading() == "Sources (2/4)");

    // 4. Cycle mode PIN -> IDX -> OFF.
    chat.cycle_sidebar_source_mode_for_test(0, 1);
    TAIJI_TUI_CHECK(sources->rich_items()[0].badge_text == "IDX");
    chat.cycle_sidebar_source_mode_for_test(0, 1);
    TAIJI_TUI_CHECK(sources->rich_items()[0].dimmed);

    // 5. All active & ready gives green ● rollup dot.
    chat.apply_sources_sidebar_from_json_for_test(R"({
        "is_notebook": true,
        "sources": [
            {"id":"a","title":"a.md","kind":"md","mode":"pin","token_estimate":100,"line_count":10,"status":"ready"}
        ]
    })");
    TAIJI_TUI_CHECK(sources->heading() == "Sources (1/1)");
    TAIJI_TUI_CHECK(sources->header_badge() == "●");
    TAIJI_TUI_CHECK(sources->header_badge_kind() == "ok");

    // 6. Zero active gives ○ idle rollup dot.
    chat.apply_sources_sidebar_from_json_for_test(R"({
        "is_notebook": true,
        "sources": [
            {"id":"a","title":"a.md","kind":"md","mode":"off","token_estimate":100,"line_count":10,"status":"ready"}
        ]
    })");
    TAIJI_TUI_CHECK(sources->heading() == "Sources (0/1)");
    TAIJI_TUI_CHECK(sources->header_badge() == "○");
    TAIJI_TUI_CHECK(sources->header_badge_kind() == "idle");
}

void check_settings_sources_panel_for_theme(const std::string& theme_id) {
    ScopedTempEnv env;
    tuinator::Application app(tuinator::MemoryTerminalBackend::create({120, 40}));
    const tuinator::Theme theme = ui_apply_stylesheet(app, theme_id);
    auto modal = std::make_unique<SettingsModal>(theme);
    SettingsModal* ptr = modal.get();
    app.set_root(std::move(modal));

    ptr->open_surface(SettingsModal::Surface::Project);
    ptr->set_sources_snapshot_for_test(R"({
        "is_notebook": true,
        "pinned_chars": 10200,
        "max_pinned_chars": 12000,
        "sources": [
            {"id":"spec","title":"spec.md","file_path":"spec.md","origin_path":"/tmp/spec.md","kind":"md","mode":"pin","token_estimate":2550,"line_count":142,"status":"ready"},
            {"id":"bad","title":"broken.pdf","file_path":"bad.pdf","origin_path":"/tmp/broken.pdf","kind":"pdf","mode":"idx","token_estimate":0,"line_count":0,"status":"error","error_msg":"pdf is encrypted"}
        ],
        "project_packs": [
            {
                "name": "sauerteig",
                "node_count": 1,
                "enabled": true,
                "read_only": false,
                "nodes": [
                    {"name":"Starter","rel_path":"starter.md","abs_path":"/tmp/starter.md","injection":"semantic","char_count":1600,"token_estimate":400,"description":"Feeding ratio 1:2:2","keywords":["starter","feed"],"read_only":false}
                ]
            }
        ],
        "global_packs": [
            {
                "name": "shared-style",
                "node_count": 2,
                "enabled": true,
                "read_only": false,
                "nodes": [
                    {"name":"Tone","rel_path":"tone.md","abs_path":"/tmp/tone.md","injection":"always","char_count":800,"token_estimate":200,"description":"Crisp concise voice","keywords":[],"read_only":false},
                    {"name":"Glossary","rel_path":"glossary.md","abs_path":"/tmp/glossary.md","injection":"keyword","char_count":400,"token_estimate":100,"description":"","keywords":["taiji","wuji"],"read_only":false}
                ]
            },
            {"name":"legacy-lore","node_count":0,"enabled":false,"read_only":false,"nodes":[]}
        ]
    })");
    ptr->select_category_for_test(SettingsModal::Category::Sources);
    app.present();

    auto& mem = dynamic_cast<tuinator::MemoryTerminalBackend&>(app.backend());
    const std::string snap_collapsed = mem.snapshot();
    // No duplicate "Pinned:" wording inside value column.
    TAIJI_TUI_CHECK(snap_collapsed.find("Pinned Budget") != std::string::npos);
    TAIJI_TUI_CHECK(snap_collapsed.find("10.2k / 12.0k chars") != std::string::npos);
    TAIJI_TUI_CHECK(snap_collapsed.find("Pinned: 10.2k") == std::string::npos);
    // Vertical breathing room between Pinned Budget and Project Sources.
    const auto budget_pos = snap_collapsed.find("Pinned Budget");
    const auto proj_src_pos = snap_collapsed.find("Project Sources");
    TAIJI_TUI_CHECK(budget_pos != std::string::npos && proj_src_pos != std::string::npos);
    if (budget_pos != std::string::npos && proj_src_pos != std::string::npos) {
        const std::string between = snap_collapsed.substr(budget_pos, proj_src_pos - budget_pos);
        int newlines = 0;
        for (char c : between) {
            if (c == '\n') ++newlines;
        }
        TAIJI_TUI_CHECK(newlines >= 2);
    }
    TAIJI_TUI_CHECK(snap_collapsed.find("spec.md") != std::string::npos);
    TAIJI_TUI_CHECK(snap_collapsed.find("PIN") != std::string::npos);
    TAIJI_TUI_CHECK(snap_collapsed.find("Project Packs") != std::string::npos);
    TAIJI_TUI_CHECK(snap_collapsed.find("sauerteig") != std::string::npos);
    TAIJI_TUI_CHECK(snap_collapsed.find("Global Packs (Opt-In)") != std::string::npos);
    TAIJI_TUI_CHECK(snap_collapsed.find("shared-style") != std::string::npos);
    TAIJI_TUI_CHECK(snap_collapsed.find("legacy-lore") != std::string::npos);

    // Expand global pack & project pack -> shows node rows with injection badge, size, description/keywords.
    ptr->expand_global_pack_for_test(0);
    ptr->expand_project_pack_for_test(0);
    app.present();
    const std::string snap_packs = mem.snapshot();
    TAIJI_TUI_CHECK(snap_packs.find("Tone") != std::string::npos);
    TAIJI_TUI_CHECK(snap_packs.find("always") != std::string::npos);
    TAIJI_TUI_CHECK(snap_packs.find("~200 tok") != std::string::npos);
    TAIJI_TUI_CHECK(snap_packs.find("Crisp concise voice") != std::string::npos);
    TAIJI_TUI_CHECK(snap_packs.find("Glossary") != std::string::npos);
    TAIJI_TUI_CHECK(snap_packs.find("kw") != std::string::npos);
    TAIJI_TUI_CHECK(snap_packs.find("Starter") != std::string::npos);
    TAIJI_TUI_CHECK(snap_packs.find("sem") != std::string::npos);

    // Space toggles global pack opt-in On -> Off immediately.
    ptr->toggle_global_pack_for_test(0);
    TAIJI_TUI_CHECK(!ptr->sources_snapshot().global_packs[0].enabled);
    ptr->toggle_global_pack_for_test(0);
    TAIJI_TUI_CHECK(ptr->sources_snapshot().global_packs[0].enabled);

    // Expand first source -> shows Title, File, Mode, Status, Preview, Reindex, Remove Source.
    ptr->expand_source_for_test(0);
    app.present();
    const std::string snap_expanded = mem.snapshot();
    TAIJI_TUI_CHECK(snap_expanded.find("Title") != std::string::npos);
    TAIJI_TUI_CHECK(snap_expanded.find("File") != std::string::npos);
    TAIJI_TUI_CHECK(snap_expanded.find("Mode") != std::string::npos);
    TAIJI_TUI_CHECK(snap_expanded.find("ready") != std::string::npos);
    TAIJI_TUI_CHECK(snap_expanded.find("Preview") != std::string::npos);
    TAIJI_TUI_CHECK(snap_expanded.find("Reindex") != std::string::npos);
    TAIJI_TUI_CHECK(snap_expanded.find("Remove Source") != std::string::npos);
    // Horizontal button bar on one line: Preview (left), Reindex (center), Remove Source (right).
    auto find_src_pos = [&](const std::string& needle, int& out_row, int& out_col) -> bool {
        const auto& rows = mem.cells();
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
    int sp_row = -1, sp_col = -1, sm_row = -1, sm_col = -1, sr_row = -1, sr_col = -1;
    TAIJI_TUI_CHECK(find_src_pos("Preview", sp_row, sp_col));
    TAIJI_TUI_CHECK(find_src_pos("Reindex", sm_row, sm_col));
    TAIJI_TUI_CHECK(find_src_pos("Remove Source", sr_row, sr_col));
    TAIJI_TUI_CHECK(sp_row >= 0 && sp_row == sm_row && sm_row == sr_row);
    TAIJI_TUI_CHECK(sp_col < sm_col && sm_col < sr_col);

    // Empty state + over-budget: clean left labels (no "Status" or repeated "Global Packs"), Project Packs hidden.
    ptr->set_sources_snapshot_for_test(R"({
        "is_notebook": true,
        "pinned_chars": 14500,
        "max_pinned_chars": 12000,
        "sources": [],
        "global_sources": [
            {"id":"linux","title":"linux.md","kind":"md","mode":"idx","global_mode":"idx","overridden":false,"token_estimate":900,"line_count":60,"status":"ready","scope":"global"},
            {"id":"rules","title":"rules.md","kind":"md","mode":"pin","global_mode":"idx","overridden":true,"token_estimate":200,"line_count":20,"status":"ready","scope":"global"}
        ],
        "project_packs": [],
        "global_packs": []
    })");
    app.present();
    const std::string snap_over = mem.snapshot();
    TAIJI_TUI_CHECK(snap_over.find("14.5k / 12.0k") != std::string::npos);
    TAIJI_TUI_CHECK(snap_over.find("truncated") != std::string::npos);
    TAIJI_TUI_CHECK(snap_over.find("Project Packs") == std::string::npos);
    TAIJI_TUI_CHECK(snap_over.find("Global Sources") != std::string::npos);
    TAIJI_TUI_CHECK(snap_over.find("inherit (IDX)") != std::string::npos);
    TAIJI_TUI_CHECK(snap_over.find("PIN (override)") != std::string::npos);
    TAIJI_TUI_CHECK(snap_over.find("none in ~/.config/taiji/packs") != std::string::npos);
    TAIJI_TUI_CHECK(snap_over.find("Status") == std::string::npos);
}

void check_global_settings_sources_tab_for_theme(const std::string& theme_id) {
    ScopedTempEnv env;
    tuinator::Application app(tuinator::MemoryTerminalBackend::create({120, 40}));
    const tuinator::Theme theme = ui_apply_stylesheet(app, theme_id);
    auto modal = std::make_unique<SettingsModal>(theme);
    SettingsModal* ptr = modal.get();
    app.set_root(std::move(modal));

    ptr->open_surface(SettingsModal::Surface::Personal);
    ptr->set_sources_snapshot_for_test(R"({
        "scope": "global",
        "is_notebook": false,
        "pinned_chars": 800,
        "max_pinned_chars": 12000,
        "sources": [
            {"id":"linux","title":"linux-manual.md","file_path":"linux.md","kind":"md","mode":"idx","token_estimate":900,"line_count":60,"status":"ready","scope":"global"}
        ],
        "global_sources": [],
        "project_packs": [],
        "global_packs": [
            {
                "name": "house-style",
                "node_count": 1,
                "enabled": true,
                "read_only": false,
                "nodes": [
                    {"name":"Tone","rel_path":"tone.md","abs_path":"/tmp/tone.md","injection":"always","char_count":400,"token_estimate":100,"description":"Crisp","keywords":[],"read_only":false}
                ]
            }
        ]
    })");
    ptr->select_category_for_test(SettingsModal::Category::Sources);
    app.present();

    auto& mem = dynamic_cast<tuinator::MemoryTerminalBackend&>(app.backend());
    const std::string snap = mem.snapshot();
    TAIJI_TUI_CHECK(snap.find("Sources") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("800 / 12.0k chars") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("Global Sources") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("linux-manual.md") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("Global Packs") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("Global Packs (Opt-In)") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("house-style") != std::string::npos);
    // Regression: Global Packs row in Global Settings MUST show node count.
    TAIJI_TUI_CHECK(snap.find("1 node") != std::string::npos);

    // Regression: clicking a pack row with the mouse MUST expand it and clicking a node MUST open preview.
    auto find_row_y = [](const std::string& screen, const std::string& needle) -> int {
        int y = 0;
        std::size_t pos = 0;
        while (pos <= screen.size()) {
            const std::size_t nl = screen.find('\n', pos);
            const std::string line = screen.substr(pos, nl == std::string::npos ? std::string::npos : nl - pos);
            if (line.find(needle) != std::string::npos) {
                return y;
            }
            if (nl == std::string::npos) break;
            pos = nl + 1;
            ++y;
        }
        return -1;
    };
    const int pack_y = find_row_y(snap, "house-style");
    TAIJI_TUI_CHECK(pack_y >= 0);
    if (pack_y >= 0) {
        const std::size_t line_start = [&]() {
            int cur = 0;
            std::size_t p = 0;
            while (cur < pack_y && p < snap.size()) {
                p = snap.find('\n', p);
                if (p == std::string::npos) break;
                ++p;
                ++cur;
            }
            return p;
        }();
        const std::string line = snap.substr(line_start, snap.find('\n', line_start) - line_start);
        const int col = static_cast<int>(line.find("house-style"));
        tuinator::MouseEvent click{{col, pack_y}, tuinator::MouseButton::Left, tuinator::MouseAction::Release};
        ptr->handle_event(click);
        app.present();
        const std::string snap_clicked = mem.snapshot();
        TAIJI_TUI_CHECK(snap_clicked.find("Tone") != std::string::npos);
        TAIJI_TUI_CHECK(snap_clicked.find("always") != std::string::npos);

        // Now click the expanded node row -> opens TextPreviewOverlay!
        const int node_y = find_row_y(snap_clicked, "Tone");
        TAIJI_TUI_CHECK(node_y >= 0);
        if (node_y >= 0) {
            tuinator::MouseEvent node_click{{col, node_y}, tuinator::MouseButton::Left, tuinator::MouseAction::Release};
            ptr->handle_event(node_click);
            app.present();
            TAIJI_TUI_CHECK(ptr->text_preview_overlay_open());
        }
    }
}

void check_text_preview_overlay_for_theme(const std::string& theme_id) {
    ScopedTempEnv env;
    tuinator::Application app(tuinator::MemoryTerminalBackend::create({100, 26}));
    (void)ui_apply_stylesheet(app, theme_id);

    taiji::ui::TextPreviewOverlay overlay;
    std::string body;
    for (int i = 1; i <= 40; ++i) {
        body += "Line number " + std::to_string(i) + " content\n";
    }

    bool edit_called = false;
    overlay.set_on_edit([&](const taiji::ui::TextPreviewData&) { edit_called = true; });
    overlay.open({
        "Tone Rules",
        std::string(std::getenv("HOME")) + "/.config/taiji/packs/style/tone.md",
        "always · ~420 tok",
        body,
        false,
        false,
        "pack",
        "/tmp/tone.md",
    });

    auto& mem = dynamic_cast<tuinator::MemoryTerminalBackend&>(app.backend());
    auto make_char = [](char c) {
        tuinator::KeyPress kp;
        kp.key = tuinator::Key::Unknown;
        kp.character = c;
        return kp;
    };
    auto render = [&]() {
        mem.begin_frame({true, true, {}, {}});
        tuinator::Canvas canvas(mem);
        overlay.paint(canvas, {0, 0, 100, 26});
        mem.end_frame();
        return mem.snapshot();
    };

    const std::string s0 = render();
    TAIJI_TUI_CHECK(s0.find("Tone Rules") != std::string::npos);
    TAIJI_TUI_CHECK(s0.find("~/.config/taiji/packs/style/tone.md") != std::string::npos);
    TAIJI_TUI_CHECK(s0.find("always · ~420 tok") != std::string::npos);
    TAIJI_TUI_CHECK(s0.find("e edit in $EDITOR") != std::string::npos);
    TAIJI_TUI_CHECK(s0.find("Line number 1 ") != std::string::npos);

    // Scroll down with j, jump to bottom with G, back to top with g.
    overlay.handle_event(make_char('j'), overlay.last_visible_rows());
    TAIJI_TUI_CHECK(overlay.scroll_offset() == 1);
    overlay.handle_event(make_char('G'), overlay.last_visible_rows());
    const std::string s_end = render();
    TAIJI_TUI_CHECK(s_end.find("Line number 40 ") != std::string::npos);
    overlay.handle_event(make_char('g'), overlay.last_visible_rows());
    TAIJI_TUI_CHECK(overlay.scroll_offset() == 0);

    // Writable triggers edit callback on 'e'.
    overlay.handle_event(make_char('e'), overlay.last_visible_rows());
    TAIJI_TUI_CHECK(edit_called);

    // Read-only omits 'e edit' hint and ignores 'e'.
    edit_called = false;
    overlay.open({"lecture.pdf", "/tmp/.extracted/lecture.txt", "pdf extracted · 40 lines", body, true, false, "source", "lecture"});
    const std::string s_ro = render();
    TAIJI_TUI_CHECK(s_ro.find("[read-only]") != std::string::npos);
    TAIJI_TUI_CHECK(s_ro.find("e edit in $EDITOR") == std::string::npos);
    overlay.handle_event(make_char('e'), overlay.last_visible_rows());
    TAIJI_TUI_CHECK(!edit_called);

    // 'q' closes overlay.
    overlay.handle_event(make_char('q'), overlay.last_visible_rows());
    TAIJI_TUI_CHECK(!overlay.is_open());

    // Compact height for short files, accent dividers, and clickable Edit / Close buttons.
    edit_called = false;
    std::string short_body = "line 1\nline 2\nline 3\nline 4\nline 5\nline 6\n";
    overlay.open({"note.md", "/tmp/note.md", "kw · 6 lines", short_body, false, false, "pack", "/tmp/note.md"});
    tuinator::Application tall_app(tuinator::MemoryTerminalBackend::create({110, 48}));
    (void)ui_apply_stylesheet(tall_app, theme_id);
    auto& tall_mem = dynamic_cast<tuinator::MemoryTerminalBackend&>(tall_app.backend());
    tall_mem.begin_frame({true, true, {}, {}});
    tuinator::Canvas tall_canvas(tall_mem);
    overlay.paint(tall_canvas, {0, 0, 110, 48});
    tall_mem.end_frame();
    const std::string s_short = tall_mem.snapshot();
    TAIJI_TUI_CHECK(overlay.last_box_rect().height >= 12 && overlay.last_box_rect().height <= 16);
    TAIJI_TUI_CHECK(s_short.find("Close") != std::string::npos);
    TAIJI_TUI_CHECK(s_short.find("Edit") != std::string::npos);

    // Clicking Edit button triggers on_edit.
    const auto edit_btn = overlay.last_edit_button_rect();
    TAIJI_TUI_CHECK(edit_btn.width > 0);
    overlay.handle_event(tuinator::MouseEvent{{edit_btn.x + 1, edit_btn.y}, tuinator::MouseButton::Left, tuinator::MouseAction::Release},
                         overlay.last_visible_rows());
    TAIJI_TUI_CHECK(edit_called);

    // Clicking Close button closes overlay.
    const auto close_btn = overlay.last_close_button_rect();
    TAIJI_TUI_CHECK(close_btn.width > 0);
    overlay.handle_event(tuinator::MouseEvent{{close_btn.x + 1, close_btn.y}, tuinator::MouseButton::Left, tuinator::MouseAction::Release},
                         overlay.last_visible_rows());
    TAIJI_TUI_CHECK(!overlay.is_open());

    // Read-only omits Edit button while keeping Close button.
    overlay.open({"doc.pdf", "/tmp/doc.txt", "pdf extracted · 6 lines", short_body, true, false, "source", "doc"});
    tall_mem.begin_frame({true, true, {}, {}});
    tuinator::Canvas ro_canvas(tall_mem);
    overlay.paint(ro_canvas, {0, 0, 110, 48});
    tall_mem.end_frame();
    TAIJI_TUI_CHECK(overlay.last_edit_button_rect().width == 0);
    TAIJI_TUI_CHECK(overlay.last_close_button_rect().width > 0);
    TAIJI_TUI_CHECK(tall_mem.snapshot().find("Close") != std::string::npos);

    // Clicking Edit inside SettingsModal opens the in-TUI editor window (same as Project Instructions).
    const std::filesystem::path pack_file = env.dir / "tone.md";
    {
        std::ofstream out(pack_file);
        out << "---\nname: Tone\n---\nInitial line.\n";
    }
    tuinator::Application sm_app(tuinator::MemoryTerminalBackend::create({120, 40}));
    const tuinator::Theme sm_theme = ui_apply_stylesheet(sm_app, theme_id);
    auto sm = std::make_unique<SettingsModal>(sm_theme);
    SettingsModal* sm_ptr = sm.get();
    sm_app.set_root(std::move(sm));
    sm_ptr->open_surface(SettingsModal::Surface::Personal);
    sm_ptr->open_in_tui_editor_for_test(pack_file.string(), "Tone", "pack", pack_file.string());
    sm_app.present();
    auto& sm_mem = dynamic_cast<tuinator::MemoryTerminalBackend&>(sm_app.backend());
    const std::string ed_snap = sm_mem.snapshot();
    TAIJI_TUI_CHECK(sm_ptr->instructions_overlay_open());
    TAIJI_TUI_CHECK(ed_snap.find("Tone") != std::string::npos);
    TAIJI_TUI_CHECK(ed_snap.find("Initial line.") != std::string::npos);
    TAIJI_TUI_CHECK(ed_snap.find("Open in $EDITOR") != std::string::npos);
    TAIJI_TUI_CHECK(ed_snap.find("Save") != std::string::npos);
    TAIJI_TUI_CHECK(ed_snap.find("Close") != std::string::npos);
}

} // namespace

TAIJI_TUI_TEST(sidebar_sources_badges_rollup_and_shortcuts_dark_and_nord) {
    check_sidebar_sources_for_theme("dark");
    check_sidebar_sources_for_theme("nord");
}

TAIJI_TUI_TEST(settings_sources_budget_accordion_and_global_packs_dark_and_nord) {
    check_settings_sources_panel_for_theme("dark");
    check_settings_sources_panel_for_theme("nord");
}

TAIJI_TUI_TEST(text_preview_overlay_scroll_readonly_and_close_dark_and_nord) {
    check_text_preview_overlay_for_theme("dark");
    check_text_preview_overlay_for_theme("nord");
}

TAIJI_TUI_TEST(global_settings_sources_tab_and_packs_dark_and_nord) {
    check_global_settings_sources_tab_for_theme("dark");
    check_global_settings_sources_tab_for_theme("nord");
}
