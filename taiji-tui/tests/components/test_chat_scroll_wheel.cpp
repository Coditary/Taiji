#include "assistant_markdown.hpp"
#include "chat_middle_pane.hpp"
#include "left_anchored_split.hpp"
#include "right_anchored_split.hpp"
#include "session_sidebar.hpp"
#include "support/test_harness.hpp"
#include "ui_panel_box.hpp"
#include "ui_theme.hpp"

#include <tuinator/core/event.hpp>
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
