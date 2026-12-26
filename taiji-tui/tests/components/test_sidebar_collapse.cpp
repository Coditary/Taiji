#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <filesystem>
#include <libtaiji.h>
#include <memory>
#include <string>
#include <vector>

#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/core/application.hpp>
#include <tuinator/core/event.hpp>
#include <tuinator/render/canvas.hpp>
#include <tuinator/render/paint_context.hpp>
#include <tuinator/testing/widget_query.hpp>

#include "activity_log.hpp"
#include "chat_app.hpp"
#include "chat_session_header.hpp"
#include "left_anchored_split.hpp"
#include "right_anchored_split.hpp"
#include "support/test_harness.hpp"
#include "ui_chat_column.hpp"
#include "ui_test_ids.hpp"
#include "ui_theme.hpp"

namespace {

class DummyPane : public tuinator::Widget {
  public:
    explicit DummyPane(std::string marker) : marker_(std::move(marker)) {}
    tuinator::Size preferred_size() const override { return {10, 5}; }
    void layout(tuinator::Rect bounds) override { bounds_ = bounds; }
    void paint(tuinator::PaintContext& ctx) const override {
        if (bounds_.width <= 0 || bounds_.height <= 0) {
            return;
        }
        ctx.canvas.draw_text({0, 0}, marker_, tuinator::Style{});
    }
    void collect_focusable(std::vector<tuinator::Widget*>& out) override { out.push_back(this); }
    tuinator::Widget* hit_test_focusable(tuinator::Point point) override {
        return bounds_.contains(point) ? this : nullptr;
    }

  private:
    std::string marker_;
};

std::string paint_widget(tuinator::Widget& w, int width, int height) {
    w.layout({0, 0, width, height});
    tuinator::MemoryTerminalBackend backend({width, height});
    backend.init();
    backend.begin_frame();
    tuinator::Canvas canvas(backend);
    canvas.set_glyphs(tuinator::dark_theme().glyphs);
    tuinator::PaintContext ctx{canvas, tuinator::dark_theme()};
    w.paint(ctx);
    backend.end_frame();
    return backend.snapshot();
}

tuinator::MouseEvent mouse_ev(int x, int y, tuinator::MouseAction action) {
    tuinator::MouseEvent ev{};
    ev.button = tuinator::MouseButton::Left;
    ev.action = action;
    ev.position = {x, y};
    return ev;
}

tuinator::KeyPress ctrl_key(char ch) {
    tuinator::KeyPress key{};
    key.ctrl = true;
    key.character = ch;
    return key;
}

} // namespace

TAIJI_TUI_TEST(left_anchored_split_collapses_and_expands_left_pane) {
    auto left = std::make_unique<DummyPane>("LEFT_TREE");
    auto right = std::make_unique<DummyPane>("MAIN_AREA");
    DummyPane* left_ptr = left.get();
    DummyPane* right_ptr = right.get();

    LeftAnchoredSplit split(std::move(left), std::move(right), 26);
    split.layout({0, 0, 100, 20});
    TAIJI_TUI_CHECK(!split.is_left_collapsed());
    TAIJI_TUI_CHECK(left_ptr->bounds().width == 26);
    TAIJI_TUI_CHECK(right_ptr->bounds().width == 73);

    split.set_left_collapsed(true);
    const std::string collapsed_snap = paint_widget(split, 100, 20);
    TAIJI_TUI_CHECK(split.is_left_collapsed());
    TAIJI_TUI_CHECK(left_ptr->bounds().width == 0);
    TAIJI_TUI_CHECK(right_ptr->bounds().x == 0);
    TAIJI_TUI_CHECK(right_ptr->bounds().width == 100);
    TAIJI_TUI_CHECK(collapsed_snap.find("LEFT_TREE") == std::string::npos);
    TAIJI_TUI_CHECK(collapsed_snap.find("MAIN_AREA") != std::string::npos);

    std::vector<tuinator::Widget*> focusable;
    split.collect_focusable(focusable);
    TAIJI_TUI_CHECK(focusable.size() == 1 && focusable[0] == right_ptr);
    TAIJI_TUI_CHECK(split.hit_test_focusable({26, 5}) == right_ptr);

    split.set_left_collapsed(false);
    const std::string expanded_snap = paint_widget(split, 100, 20);
    TAIJI_TUI_CHECK(!split.is_left_collapsed());
    TAIJI_TUI_CHECK(left_ptr->bounds().width == 26);
    TAIJI_TUI_CHECK(right_ptr->bounds().width == 73);
    TAIJI_TUI_CHECK(expanded_snap.find("LEFT_TREE") != std::string::npos);
}

TAIJI_TUI_TEST(right_anchored_split_collapses_and_expands_sidebar_pane) {
    auto main_w = std::make_unique<DummyPane>("MAIN_AREA");
    auto sidebar = std::make_unique<DummyPane>("RIGHT_CTX");
    DummyPane* main_ptr = main_w.get();
    DummyPane* sidebar_ptr = sidebar.get();

    RightAnchoredSplit split(std::move(main_w), std::move(sidebar), 28);
    split.layout({0, 0, 100, 20});
    TAIJI_TUI_CHECK(!split.is_sidebar_collapsed());
    TAIJI_TUI_CHECK(main_ptr->bounds().width == 71);
    TAIJI_TUI_CHECK(sidebar_ptr->bounds().width == 28);

    split.set_sidebar_collapsed(true);
    const std::string collapsed_snap = paint_widget(split, 100, 20);
    TAIJI_TUI_CHECK(split.is_sidebar_collapsed());
    TAIJI_TUI_CHECK(sidebar_ptr->bounds().width == 0);
    TAIJI_TUI_CHECK(main_ptr->bounds().x == 0);
    TAIJI_TUI_CHECK(main_ptr->bounds().width == 100);
    TAIJI_TUI_CHECK(collapsed_snap.find("RIGHT_CTX") == std::string::npos);
    TAIJI_TUI_CHECK(collapsed_snap.find("MAIN_AREA") != std::string::npos);

    std::vector<tuinator::Widget*> focusable;
    split.collect_focusable(focusable);
    TAIJI_TUI_CHECK(focusable.size() == 1 && focusable[0] == main_ptr);
    TAIJI_TUI_CHECK(split.hit_test_focusable({71, 5}) == main_ptr);

    split.set_sidebar_collapsed(false);
    const std::string expanded_snap = paint_widget(split, 100, 20);
    TAIJI_TUI_CHECK(!split.is_sidebar_collapsed());
    TAIJI_TUI_CHECK(main_ptr->bounds().width == 71);
    TAIJI_TUI_CHECK(sidebar_ptr->bounds().width == 28);
    TAIJI_TUI_CHECK(expanded_snap.find("RIGHT_CTX") != std::string::npos);
}

TAIJI_TUI_TEST(chat_session_header_renders_and_clicks_sidebar_toggles) {
    ChatSessionHeader header(tuinator::dark_theme());
    int left_clicks = 0;
    int right_clicks = 0;
    header.set_on_toggle_left_sidebar([&]() { ++left_clicks; });
    header.set_on_toggle_right_sidebar([&]() { ++right_clicks; });
    header.set_project_name("Taiji");
    header.set_session_name("Main Chat");

    const std::string snap = paint_widget(header, 60, 1);
    TAIJI_TUI_CHECK(snap.find("◧") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("◨") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("Main Chat") != std::string::npos);

    const tuinator::Rect left_btn = header.left_toggle_bounds();
    const tuinator::Rect right_btn = header.right_toggle_bounds();
    TAIJI_TUI_CHECK(left_btn.width > 0 && right_btn.width > 0);

    header.handle_event(mouse_ev(left_btn.x, 0, tuinator::MouseAction::Press));
    header.handle_event(mouse_ev(left_btn.x, 0, tuinator::MouseAction::Click));
    header.handle_event(mouse_ev(left_btn.x, 0, tuinator::MouseAction::Release));
    TAIJI_TUI_CHECK(left_clicks == 1);
    TAIJI_TUI_CHECK(right_clicks == 0);

    header.handle_event(mouse_ev(right_btn.x, 0, tuinator::MouseAction::Press));
    header.handle_event(mouse_ev(right_btn.x, 0, tuinator::MouseAction::Release));
    TAIJI_TUI_CHECK(right_clicks == 1);

    // Also paints toggles when no project/session title is set yet.
    ChatSessionHeader empty_header(tuinator::dark_theme());
    empty_header.set_on_toggle_left_sidebar([&]() {});
    empty_header.set_on_toggle_right_sidebar([&]() {});
    const std::string empty_snap = paint_widget(empty_header, 40, 1);
    TAIJI_TUI_CHECK(empty_snap.find("◧") != std::string::npos);
    TAIJI_TUI_CHECK(empty_snap.find("◨") != std::string::npos);
}

TAIJI_TUI_TEST(chat_app_toggles_left_tree_and_right_context_with_shortcuts) {
    const std::filesystem::path tmp_root =
        std::filesystem::temp_directory_path() / "taiji-tui-sidebar-collapse-test";
    std::error_code ec;
    std::filesystem::remove_all(tmp_root, ec);
    std::filesystem::create_directories(tmp_root / "config", ec);
    std::filesystem::create_directories(tmp_root / "data", ec);
    std::filesystem::create_directories(tmp_root / "proj", ec);

    const std::string cfg_dir = (tmp_root / "config").string();
    const std::string data_dir = (tmp_root / "data").string();
    const std::string proj_dir = (tmp_root / "proj").string();
    auto dup_env = [](const char* k) -> char* {
        const char* v = std::getenv(k);
        return v != nullptr ? strdup(v) : nullptr;
    };
    struct RestoreEnv {
        char* old_cfg;
        char* old_data;
        char* old_root;
        std::filesystem::path dir;
        ~RestoreEnv() {
            auto restore = [](const char* k, char* v) {
                if (v != nullptr && v[0] != '\0') {
                    setenv(k, v, 1);
                    taiji_setenv(const_cast<char*>(k), v);
                } else {
                    unsetenv(k);
                    taiji_setenv(const_cast<char*>(k), nullptr);
                }
                std::free(v);
            };
            restore("XDG_CONFIG_HOME", old_cfg);
            restore("XDG_DATA_HOME", old_data);
            restore("TAIJI_ROOT", old_root);
            std::error_code rm_ec;
            std::filesystem::remove_all(dir, rm_ec);
        }
    } guard{dup_env("XDG_CONFIG_HOME"), dup_env("XDG_DATA_HOME"), dup_env("TAIJI_ROOT"), tmp_root};

    setenv("XDG_CONFIG_HOME", cfg_dir.c_str(), 1);
    setenv("XDG_DATA_HOME", data_dir.c_str(), 1);
    setenv("TAIJI_ROOT", proj_dir.c_str(), 1);
    taiji_setenv(const_cast<char*>("XDG_CONFIG_HOME"), const_cast<char*>(cfg_dir.c_str()));
    taiji_setenv(const_cast<char*>("XDG_DATA_HOME"), const_cast<char*>(data_dir.c_str()));
    taiji_setenv(const_cast<char*>("TAIJI_ROOT"), const_cast<char*>(proj_dir.c_str()));

    tuinator::Application app(tuinator::MemoryTerminalBackend::create({120, 36}));
    ChatApp chat(app);
    chat.set_root();
    app.present();

    tuinator::Widget* root = app.root();
    TAIJI_TUI_CHECK(root != nullptr);
    if (root == nullptr) {
        return;
    }
    auto* left_nav = tuinator::testing::find_by_selector(*root, taiji::ui::test_id::kSessionSidebar);
    auto* ctx_panel = tuinator::testing::find_by_selector(*root, taiji::ui::test_id::kContextPanel);
    auto* main_header = tuinator::testing::find_by_selector(*root, taiji::ui::test_id::kChatSessionHeader);
    TAIJI_TUI_CHECK(left_nav != nullptr && ctx_panel != nullptr && main_header != nullptr);
    if (left_nav == nullptr || ctx_panel == nullptr || main_header == nullptr) {
        return;
    }

    const int initial_main_w = main_header->bounds().width;
    TAIJI_TUI_CHECK(!chat.left_sidebar_collapsed());
    TAIJI_TUI_CHECK(!chat.right_sidebar_collapsed());

    // Ctrl+B collapses the left chat-tree sidebar.
    app.dispatch_event(ctrl_key('b'));
    app.present();
    TAIJI_TUI_CHECK(chat.left_sidebar_collapsed());
    TAIJI_TUI_CHECK(left_nav->bounds().width == 0);
    TAIJI_TUI_CHECK(main_header->bounds().width > initial_main_w);

    // Ctrl+E collapses the right context sidebar as well.
    app.dispatch_event(ctrl_key('e'));
    app.present();
    TAIJI_TUI_CHECK(chat.right_sidebar_collapsed());
    TAIJI_TUI_CHECK(ctx_panel->bounds().width == 0);
    TAIJI_TUI_CHECK(main_header->bounds().width == 120);

    // Ctrl+H auto-expands the left sidebar when focusing it.
    app.dispatch_event(ctrl_key('h'));
    app.present();
    TAIJI_TUI_CHECK(!chat.left_sidebar_collapsed());
    TAIJI_TUI_CHECK(left_nav->bounds().width > 0);

    // Ctrl+L auto-expands the right context sidebar when focusing it.
    app.dispatch_event(ctrl_key('l'));
    app.present();
    TAIJI_TUI_CHECK(!chat.right_sidebar_collapsed());
    TAIJI_TUI_CHECK(ctx_panel->bounds().width > 0);
    TAIJI_TUI_CHECK(main_header->bounds().width == initial_main_w);
}

TAIJI_TUI_TEST(repeated_sidebar_toggles_keep_chat_and_prompt_offsets_exact) {
    const std::filesystem::path tmp_root =
        std::filesystem::temp_directory_path() / "taiji-tui-sidebar-drift-test";
    std::error_code ec;
    std::filesystem::remove_all(tmp_root, ec);
    std::filesystem::create_directories(tmp_root / "config", ec);
    std::filesystem::create_directories(tmp_root / "data", ec);
    std::filesystem::create_directories(tmp_root / "proj", ec);

    const std::string cfg_dir = (tmp_root / "config").string();
    const std::string data_dir = (tmp_root / "data").string();
    const std::string proj_dir = (tmp_root / "proj").string();
    auto dup_env = [](const char* k) -> char* {
        const char* v = std::getenv(k);
        return v != nullptr ? strdup(v) : nullptr;
    };
    struct RestoreEnv {
        char* old_cfg;
        char* old_data;
        char* old_root;
        std::filesystem::path dir;
        ~RestoreEnv() {
            auto restore = [](const char* k, char* v) {
                if (v != nullptr && v[0] != '\0') {
                    setenv(k, v, 1);
                    taiji_setenv(const_cast<char*>(k), v);
                } else {
                    unsetenv(k);
                    taiji_setenv(const_cast<char*>(k), nullptr);
                }
                std::free(v);
            };
            restore("XDG_CONFIG_HOME", old_cfg);
            restore("XDG_DATA_HOME", old_data);
            restore("TAIJI_ROOT", old_root);
            std::error_code rm_ec;
            std::filesystem::remove_all(dir, rm_ec);
        }
    } guard{dup_env("XDG_CONFIG_HOME"), dup_env("XDG_DATA_HOME"), dup_env("TAIJI_ROOT"), tmp_root};

    setenv("XDG_CONFIG_HOME", cfg_dir.c_str(), 1);
    setenv("XDG_DATA_HOME", data_dir.c_str(), 1);
    setenv("TAIJI_ROOT", proj_dir.c_str(), 1);
    taiji_setenv(const_cast<char*>("XDG_CONFIG_HOME"), const_cast<char*>(cfg_dir.c_str()));
    taiji_setenv(const_cast<char*>("XDG_DATA_HOME"), const_cast<char*>(data_dir.c_str()));
    taiji_setenv(const_cast<char*>("TAIJI_ROOT"), const_cast<char*>(proj_dir.c_str()));

    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 36}));
    ChatApp chat(app);
    chat.set_root();
    app.present();

    tuinator::Widget* root = app.root();
    TAIJI_TUI_CHECK(root != nullptr);
    if (root == nullptr) {
        return;
    }
    auto* main_header = tuinator::testing::find_by_selector(*root, taiji::ui::test_id::kChatSessionHeader);
    auto* composer = tuinator::testing::find_by_selector(*root, taiji::ui::test_id::kComposerRoot);
    TAIJI_TUI_CHECK(main_header != nullptr && composer != nullptr);
    if (main_header == nullptr || composer == nullptr) {
        return;
    }

    auto check_aligned = [&]() {
        const int main_w = main_header->bounds().width;
        const int main_x = main_header->bounds().x;
        TAIJI_TUI_CHECK(ui_chat_stream_panel_width() == main_w);
        const ChatStreamLayout expected = chat_stream_layout_for_panel(main_w);
        const ChatStreamLayout in_widget = chat_stream_layout_in_widget(main_w);
        TAIJI_TUI_CHECK(in_widget.offset_x == expected.offset_x);
        TAIJI_TUI_CHECK(in_widget.content_width == expected.content_width);
        TAIJI_TUI_CHECK(composer->bounds().x == main_x + expected.offset_x);
        TAIJI_TUI_CHECK(composer->bounds().width == expected.content_width);
    };

    const int base_w = main_header->bounds().width;
    const int base_composer_x = composer->bounds().x;
    check_aligned();

    // Repeated toggle cycles across all 4 states (both open, left closed, both closed, right closed).
    for (int i = 0; i < 4; ++i) {
        app.dispatch_event(ctrl_key('b'));
        app.present();
        check_aligned();

        app.dispatch_event(ctrl_key('e'));
        app.present();
        check_aligned();

        app.dispatch_event(ctrl_key('b'));
        app.present();
        check_aligned();

        app.dispatch_event(ctrl_key('e'));
        app.present();
        check_aligned();
    }

    TAIJI_TUI_CHECK(main_header->bounds().width == base_w);
    TAIJI_TUI_CHECK(composer->bounds().x == base_composer_x);
}

TAIJI_TUI_TEST(right_context_toggle_restores_chat_text_snapshot_identically) {
    const std::filesystem::path tmp_root =
        std::filesystem::temp_directory_path() / "taiji-tui-right-ctx-snap-test";
    std::error_code ec;
    std::filesystem::remove_all(tmp_root, ec);
    std::filesystem::create_directories(tmp_root / "config", ec);
    std::filesystem::create_directories(tmp_root / "data", ec);
    std::filesystem::create_directories(tmp_root / "proj", ec);

    const std::string cfg_dir = (tmp_root / "config").string();
    const std::string data_dir = (tmp_root / "data").string();
    const std::string proj_dir = (tmp_root / "proj").string();
    auto dup_env = [](const char* k) -> char* {
        const char* v = std::getenv(k);
        return v != nullptr ? strdup(v) : nullptr;
    };
    struct RestoreEnv {
        char* old_cfg;
        char* old_data;
        char* old_root;
        std::filesystem::path dir;
        ~RestoreEnv() {
            auto restore = [](const char* k, char* v) {
                if (v != nullptr && v[0] != '\0') {
                    setenv(k, v, 1);
                    taiji_setenv(const_cast<char*>(k), v);
                } else {
                    unsetenv(k);
                    taiji_setenv(const_cast<char*>(k), nullptr);
                }
                std::free(v);
            };
            restore("XDG_CONFIG_HOME", old_cfg);
            restore("XDG_DATA_HOME", old_data);
            restore("TAIJI_ROOT", old_root);
            std::error_code rm_ec;
            std::filesystem::remove_all(dir, rm_ec);
        }
    } guard{dup_env("XDG_CONFIG_HOME"), dup_env("XDG_DATA_HOME"), dup_env("TAIJI_ROOT"), tmp_root};

    setenv("XDG_CONFIG_HOME", cfg_dir.c_str(), 1);
    setenv("XDG_DATA_HOME", data_dir.c_str(), 1);
    setenv("TAIJI_ROOT", proj_dir.c_str(), 1);
    taiji_setenv(const_cast<char*>("XDG_CONFIG_HOME"), const_cast<char*>(cfg_dir.c_str()));
    taiji_setenv(const_cast<char*>("XDG_DATA_HOME"), const_cast<char*>(data_dir.c_str()));
    taiji_setenv(const_cast<char*>("TAIJI_ROOT"), const_cast<char*>(proj_dir.c_str()));

    tuinator::Application app(tuinator::MemoryTerminalBackend::create({160, 36}));
    auto* memory = dynamic_cast<tuinator::MemoryTerminalBackend*>(&app.backend());
    TAIJI_TUI_CHECK(memory != nullptr);
    ChatApp chat(app);
    chat.set_root();
    for (int i = 0; i < 8; ++i) {
        chat.append_local_reply_for_test(
            "USER_" + std::to_string(i) + " asking something long enough to wrap nicely across the chat stream.",
            "ASST_" + std::to_string(i) +
                " with a clear marker text so we can see exact horizontal alignment across toggles.");
    }
    chat.poll_updates();
    app.present();
    app.step_frame();
    const std::string baseline = memory->snapshot();

    auto* main_header = tuinator::testing::find_by_selector(*app.root(), taiji::ui::test_id::kChatSessionHeader);
    auto* hdr_w = dynamic_cast<ChatSessionHeader*>(main_header);
    TAIJI_TUI_CHECK(hdr_w != nullptr);
    const tuinator::Rect rb1 = hdr_w->right_toggle_bounds();
    app.dispatch_event(mouse_ev(rb1.x + 1, rb1.y, tuinator::MouseAction::Press));
    app.dispatch_event(mouse_ev(rb1.x + 1, rb1.y, tuinator::MouseAction::Release));
    app.step_frame();
    TAIJI_TUI_CHECK(chat.right_sidebar_collapsed());

    const tuinator::Rect rb2 = hdr_w->right_toggle_bounds();
    app.dispatch_event(mouse_ev(rb2.x + 1, rb2.y, tuinator::MouseAction::Press));
    app.dispatch_event(mouse_ev(rb2.x + 1, rb2.y, tuinator::MouseAction::Release));
    app.step_frame();
    TAIJI_TUI_CHECK(!chat.right_sidebar_collapsed());
    TAIJI_TUI_CHECK(memory->snapshot() == baseline);
}

TAIJI_TUI_TEST(activity_log_shrinks_back_after_right_context_collapse_and_expand) {
    const int prev_panel_w = ui_chat_stream_panel_width();
    struct RestorePanelWidth {
        int prev;
        ~RestorePanelWidth() { ui_set_chat_stream_panel_width(prev); }
    } guard{prev_panel_w};

    auto log = std::make_unique<ActivityLog>(tuinator::Style{}, tuinator::Style{});
    ActivityLog* log_ptr = log.get();
    log_ptr->set_pipeline_title("Taiji (model)");
    log_ptr->start_tool("read_file", "{\"path\":\"foo.cpp\"}", false, false, "", "");
    log_ptr->finish_tool("read_file", "ok", "", 42);

    tuinator::ScrollViewOptions opts;
    tuinator::ScrollView scroll(std::move(log), opts);

    // Baseline: both sidebars open -> 104 cols.
    ui_set_chat_stream_panel_width(104);
    log_ptr->set_wrap_width(88);
    scroll.layout({27, 2, 104, 20});
    TAIJI_TUI_CHECK(log_ptr->bounds().width == 104);

    // Collapse right Context sidebar -> 133 cols.
    ui_set_chat_stream_panel_width(133);
    scroll.refresh_content();
    scroll.layout({27, 2, 133, 20});
    TAIJI_TUI_CHECK(log_ptr->bounds().width == 133);

    // Re-expand right Context sidebar -> MUST shrink back to 104 (not stay stuck at 133!).
    ui_set_chat_stream_panel_width(104);
    scroll.refresh_content();
    scroll.layout({27, 2, 104, 20});
    TAIJI_TUI_CHECK(log_ptr->preferred_size().width == 104);
    TAIJI_TUI_CHECK(log_ptr->bounds().width == 104);
}
