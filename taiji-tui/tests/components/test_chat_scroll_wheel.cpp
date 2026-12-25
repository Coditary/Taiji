#include "assistant_markdown.hpp"
#include "chat_middle_pane.hpp"
#include "left_anchored_split.hpp"
#include "right_anchored_split.hpp"
#include "session_sidebar.hpp"
#include "support/test_harness.hpp"
#include "ui_panel_box.hpp"
#include "ui_theme.hpp"

#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/core/application.hpp>
#include <tuinator/core/event.hpp>
#include <tuinator/testing/app_driver.hpp>
#include <tuinator/widgets/containers/scroll_view.hpp>
#include <tuinator/widgets/display/label.hpp>

#include <memory>
#include <string>

namespace {

tuinator::MouseEvent make_wheel(int x, int y, bool down) {
    tuinator::MouseEvent ev{};
    ev.position = {x, y};
    ev.action = down ? tuinator::MouseAction::WheelDown : tuinator::MouseAction::WheelUp;
    return ev;
}

std::string long_markdown(int lines = 60) {
    std::string out;
    for (int i = 1; i <= lines; ++i) {
        out += "Line " + std::to_string(i) + " of chat content for wheel scrolling.\n\n";
    }
    return out;
}

} // namespace

TAIJI_TUI_TEST(split_routes_mouse_wheel_to_chat_scroll_view) {
    auto empty = std::make_unique<tuinator::Label>("empty", tuinator::dark_theme().label);
    auto chat_log = std::make_unique<MainPanelVBox>(tuinator::BoxOptions{.gap = 0, .padding = 0});
    auto md = std::make_unique<AssistantMarkdown>();
    md->set_author_label("");
    md->set_wrap_width(60);
    md->set_markdown(long_markdown(60));
    chat_log->add_child(std::move(md));

    tuinator::ScrollViewOptions scroll_opts;
    scroll_opts.scrollbars = ui_chat_scrollbar_options();
    auto chat_scroll = std::make_unique<tuinator::ScrollView>(std::move(chat_log), scroll_opts);
    tuinator::ScrollView* scroll_ptr = chat_scroll.get();

    auto middle = std::make_unique<ChatMiddlePane>(std::move(empty), std::move(chat_scroll));
    middle->set_show_empty(false);
    middle->set_flex(1);

    auto main_column = std::make_unique<MainPanelVBox>(tuinator::BoxOptions{.gap = 0, .padding = 0});
    main_column->add_child(std::move(middle));

    auto right_sidebar = std::make_unique<SidebarPanelVBox>(tuinator::BoxOptions{.gap = 0, .padding = 0});
    auto right_split = std::make_unique<RightAnchoredSplit>(std::move(main_column), std::move(right_sidebar), 20);

    auto left_sidebar = std::make_unique<SidebarPanelVBox>(tuinator::BoxOptions{.gap = 0, .padding = 0});
    LeftAnchoredSplit root(std::move(left_sidebar), std::move(right_split), 20);

    root.layout({0, 0, 120, 20});
    scroll_ptr->refresh_content();
    TAIJI_TUI_CHECK(scroll_ptr->max_scroll_y() > 10);
    TAIJI_TUI_CHECK(scroll_ptr->scroll_y() == 0);

    // Point squarely over the AssistantMarkdown inside the ScrollView (center of main column).
    const int x = 50;
    const int y = 10;

    // WheelDown with NO focused widget must still scroll the chat ScrollView.
    const bool down_handled = root.handle_event(make_wheel(x, y, true));
    TAIJI_TUI_CHECK(down_handled);
    const int after_down = scroll_ptr->scroll_y();
    TAIJI_TUI_CHECK(after_down > 0);

    // WheelUp must scroll back to the top.
    const bool up_handled = root.handle_event(make_wheel(x, y, false));
    TAIJI_TUI_CHECK(up_handled);
    TAIJI_TUI_CHECK(scroll_ptr->scroll_y() < after_down);
}

namespace {

void restore_scrollbar_test_theme() {
    static tuinator::Application anchor(tuinator::MemoryTerminalBackend::create({1, 1}));
    ui_apply_stylesheet(anchor, "dark");
}

} // namespace

TAIJI_TUI_TEST(chat_scrollbar_uses_main_bg_for_thumb_and_track) {
    tuinator::Application bootstrap(tuinator::MemoryTerminalBackend::create({1, 1}));

    for (const char* theme_id : {"dark", "nord", "catppuccin_mocha"}) {
        ui_apply_stylesheet(bootstrap, theme_id);
        const tuinator::Rgb main_bg = ui_main_bg();
        const tuinator::ScrollbarOptions opts = ui_chat_scrollbar_options();
        const tuinator::ScrollbarPalette pal = opts.style.palette();

        TAIJI_TUI_CHECK(pal.track.background_rgb.has_value());
        TAIJI_TUI_CHECK(*pal.track.background_rgb == main_bg);
        TAIJI_TUI_CHECK(pal.thumb.background_rgb.has_value());
        TAIJI_TUI_CHECK(*pal.thumb.background_rgb == main_bg);
    }

    restore_scrollbar_test_theme();
}

TAIJI_TUI_TEST(chat_scroll_view_paints_scrollbar_with_main_bg) {
    tuinator::Application bootstrap(tuinator::MemoryTerminalBackend::create({1, 1}));
    ui_apply_stylesheet(bootstrap, "dark");
    const tuinator::Rgb main_bg = ui_main_bg();

    auto chat_log = std::make_unique<MainPanelVBox>(tuinator::BoxOptions{.gap = 0, .padding = 0});
    auto md = std::make_unique<AssistantMarkdown>();
    md->set_author_label("");
    md->set_wrap_width(50);
    md->set_markdown(long_markdown(60));
    chat_log->add_child(std::move(md));

    tuinator::ScrollViewOptions scroll_opts;
    scroll_opts.width = 60;
    scroll_opts.height = 16;
    scroll_opts.scrollbars = ui_chat_scrollbar_options();
    scroll_opts.background = ui_main_panel_style();
    auto chat_scroll = std::make_unique<tuinator::ScrollView>(std::move(chat_log), scroll_opts);
    tuinator::ScrollView* scroll_ptr = chat_scroll.get();

    tuinator::testing::AppDriver driver({60, 16}, std::move(chat_scroll));
    scroll_ptr->refresh_content();
    driver.present();

    TAIJI_TUI_CHECK(scroll_ptr->bounds().width == 60);
    TAIJI_TUI_CHECK(scroll_ptr->bounds().height == 16);
    TAIJI_TUI_CHECK(scroll_ptr->max_scroll_y() > 0);

    const auto& rows = driver.backend().cells();
    TAIJI_TUI_CHECK(static_cast<int>(rows.size()) == 16);
    bool saw_thumb = false;
    bool saw_track = false;
    for (int y = 0; y < 16; ++y) {
        const auto& cell = rows[static_cast<std::size_t>(y)][59];
        if (cell.glyph == "┃") {
            saw_thumb = true;
        } else if (cell.glyph == "│") {
            saw_track = true;
        }
        TAIJI_TUI_CHECK(cell.style.background_rgb.has_value());
        TAIJI_TUI_CHECK(*cell.style.background_rgb == main_bg);
    }

    restore_scrollbar_test_theme();

    TAIJI_TUI_CHECK(saw_thumb);
    TAIJI_TUI_CHECK(saw_track);
}
