#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/core/application.hpp>
#include <tuinator/core/event.hpp>
#include <tuinator/testing/widget_query.hpp>

#include "chat_app.hpp"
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
