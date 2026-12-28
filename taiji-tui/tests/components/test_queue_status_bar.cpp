#include <algorithm>
#include <memory>
#include <string>
#include <vector>

#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/core/application.hpp>
#include <tuinator/render/text.hpp>
#include <tuinator/testing/app_driver.hpp>

#include "chat_app.hpp"
#include "chat_input.hpp"
#include "queue_order.hpp"
#include "queue_status_bar.hpp"
#include "support/test_harness.hpp"
#include "ui_chat_column.hpp"
#include "ui_theme.hpp"

namespace {

struct QueueBarFixture {
    std::vector<std::size_t> popped;
    std::vector<std::size_t> sent_now;
    std::vector<std::size_t> deleted;
    int cleared = 0;
    int toggled = 0;
    bool last_expanded = false;
    QueueStatusBar* bar = nullptr;
    std::unique_ptr<tuinator::testing::AppDriver> driver;

    explicit QueueBarFixture(tuinator::Size size, std::vector<std::string> items) {
        ui_apply_corners_pref("rounded");
        QueueStatusBar::Callbacks callbacks;
        callbacks.on_pop = [this](std::size_t idx) { popped.push_back(idx); };
        callbacks.on_send_now = [this](std::size_t idx) { sent_now.push_back(idx); };
        callbacks.on_delete = [this](std::size_t idx) { deleted.push_back(idx); };
        callbacks.on_clear_all = [this]() { ++cleared; };
        callbacks.on_toggle = [this](bool expanded) {
            ++toggled;
            last_expanded = expanded;
        };
        auto widget = std::make_unique<QueueStatusBar>(tuinator::Theme{}, std::move(callbacks));
        bar = widget.get();
        bar->set_wrap_width(size.width);
        bar->set_items(std::move(items));
        driver = std::make_unique<tuinator::testing::AppDriver>(size, std::move(widget));
        driver->present();
    }
};

void send_mouse(tuinator::testing::AppDriver& driver, tuinator::Point position, tuinator::MouseAction action) {
    tuinator::MouseEvent mouse;
    mouse.position = position;
    mouse.button = tuinator::MouseButton::Left;
    mouse.action = action;
    mouse.left_pressed = action == tuinator::MouseAction::Press;
    driver.app().dispatch_event(mouse);
}

void move_mouse(tuinator::testing::AppDriver& driver, tuinator::Point position) {
    tuinator::MouseEvent mouse;
    mouse.position = position;
    mouse.button = tuinator::MouseButton::None;
    mouse.action = tuinator::MouseAction::Move;
    driver.app().dispatch_event(mouse);
}

void click_only(tuinator::testing::AppDriver& driver, tuinator::Point position) {
    send_mouse(driver, position, tuinator::MouseAction::Click);
}

tuinator::Point rect_center(const tuinator::Rect& r) {
    return {r.x + r.width / 2, r.y + r.height / 2};
}

} // namespace

TAIJI_TUI_TEST(queue_starts_collapsed_with_compact_tab_and_junctions) {
    QueueBarFixture fixture({90, 5}, {"ncoh was", "noch eine frage zu sauerteig"});
    const std::string snap = fixture.driver->snapshot_text();

    TAIJI_TUI_CHECK(!fixture.bar->is_expanded());
    TAIJI_TUI_CHECK(fixture.bar->preferred_size().height == 1);
    TAIJI_TUI_CHECK(snap.find("2 QUEUED ▾") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("⏳") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("ncoh was") == std::string::npos);

    const auto junctions = fixture.bar->top_border_junctions();
    TAIJI_TUI_CHECK(junctions.has_value());
    TAIJI_TUI_CHECK(junctions->first > 0);
    TAIJI_TUI_CHECK(junctions->second > junctions->first);
}

TAIJI_TUI_TEST(queue_clicking_collapsed_tab_expands_and_shows_items_and_header_buttons) {
    QueueBarFixture fixture({90, 6}, {"ncoh was", "noch eine frage zu sauerteig"});
    const tuinator::Rect tab = fixture.bar->tab_bounds();
    TAIJI_TUI_CHECK(tab.width > 0);

    click_only(*fixture.driver, rect_center(tab));
    fixture.driver->present();

    const std::string snap = fixture.driver->snapshot_text();
    TAIJI_TUI_CHECK(fixture.bar->is_expanded());
    TAIJI_TUI_CHECK(fixture.toggled == 1);
    TAIJI_TUI_CHECK(fixture.last_expanded);
    TAIJI_TUI_CHECK(fixture.bar->preferred_size().height == 3);
    TAIJI_TUI_CHECK(snap.find("2 QUEUED ▴") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("⏳") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("QUEUED (2)") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("pop") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("clr") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("1. ncoh was") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("2. noch eine frage zu sauerteig") != std::string::npos);

    // Row actions are hidden until hovering that row.
    TAIJI_TUI_CHECK(snap.find("↵") == std::string::npos);
}

TAIJI_TUI_TEST(queue_clicking_expanded_header_collapses_back_to_tab) {
    QueueBarFixture fixture({90, 6}, {"eins", "zwei"});
    fixture.bar->set_expanded(true);
    fixture.driver->present();

    const tuinator::Rect header_toggle = fixture.bar->header_toggle_bounds();
    TAIJI_TUI_CHECK(header_toggle.width > 0);

    click_only(*fixture.driver, rect_center(header_toggle));
    fixture.driver->present();

    TAIJI_TUI_CHECK(!fixture.bar->is_expanded());
    TAIJI_TUI_CHECK(fixture.driver->snapshot_text().find("2 QUEUED ▾") != std::string::npos);
}

TAIJI_TUI_TEST(queue_header_pop_and_clear_mini_buttons_fire_callbacks) {
    QueueBarFixture fixture({90, 6}, {"erste", "zweite"});
    fixture.bar->set_expanded(true);
    fixture.driver->present();

    const tuinator::Rect pop_btn = fixture.bar->header_pop_bounds();
    const tuinator::Rect clear_btn = fixture.bar->header_clear_bounds();
    TAIJI_TUI_CHECK(pop_btn.width > 0);
    TAIJI_TUI_CHECK(clear_btn.width > 0);

    click_only(*fixture.driver, rect_center(pop_btn));
    TAIJI_TUI_CHECK(fixture.popped.size() == 1);
    TAIJI_TUI_CHECK(fixture.popped[0] == 0);

    click_only(*fixture.driver, rect_center(clear_btn));
    TAIJI_TUI_CHECK(fixture.cleared == 1);
}

TAIJI_TUI_TEST(queue_hovering_row_shows_mini_buttons_and_dispatches_pop_send_delete) {
    QueueBarFixture fixture({90, 6}, {"erste nachricht", "zweite nachricht"});
    fixture.bar->set_expanded(true);
    fixture.driver->present();

    const tuinator::Rect row1 = fixture.bar->row_bounds(1);
    TAIJI_TUI_CHECK(row1.width > 0);

    move_mouse(*fixture.driver, {row1.x + 3, row1.y});
    fixture.driver->present();

    const std::string snap = fixture.driver->snapshot_text();
    TAIJI_TUI_CHECK(snap.find("↑") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("↵") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("×") != std::string::npos);

    const tuinator::Rect pop_r = fixture.bar->row_pop_bounds(1);
    const tuinator::Rect send_r = fixture.bar->row_send_bounds(1);
    const tuinator::Rect del_r = fixture.bar->row_delete_bounds(1);
    TAIJI_TUI_CHECK(pop_r.width > 0 && send_r.width > 0 && del_r.width > 0);
    // Row 0 is not hovered so its actions stay empty.
    TAIJI_TUI_CHECK(fixture.bar->row_pop_bounds(0).width == 0);

    click_only(*fixture.driver, rect_center(pop_r));
    click_only(*fixture.driver, rect_center(send_r));
    click_only(*fixture.driver, rect_center(del_r));

    TAIJI_TUI_CHECK(fixture.popped.size() == 1 && fixture.popped[0] == 1);
    TAIJI_TUI_CHECK(fixture.sent_now.size() == 1 && fixture.sent_now[0] == 1);
    TAIJI_TUI_CHECK(fixture.deleted.size() == 1 && fixture.deleted[0] == 1);
}

TAIJI_TUI_TEST(queue_press_click_and_release_trigger_action_once) {
    QueueBarFixture fixture({90, 6}, {"erste", "zweite"});
    fixture.bar->set_expanded(true);
    fixture.driver->present();

    const tuinator::Rect row0 = fixture.bar->row_bounds(0);
    move_mouse(*fixture.driver, {row0.x + 3, row0.y});
    fixture.driver->present();

    const tuinator::Point send_pt = rect_center(fixture.bar->row_send_bounds(0));
    send_mouse(*fixture.driver, send_pt, tuinator::MouseAction::Press);
    send_mouse(*fixture.driver, send_pt, tuinator::MouseAction::Click);
    send_mouse(*fixture.driver, send_pt, tuinator::MouseAction::Release);

    TAIJI_TUI_CHECK(fixture.sent_now.size() == 1 && fixture.sent_now[0] == 0);
    TAIJI_TUI_CHECK(fixture.popped.empty());
    TAIJI_TUI_CHECK(fixture.deleted.empty());
}

TAIJI_TUI_TEST(queue_clicks_outside_controls_do_nothing) {
    QueueBarFixture fixture({90, 6}, {"erste"});
    fixture.bar->set_expanded(true);
    fixture.driver->present();

    const tuinator::Rect row0 = fixture.bar->row_bounds(0);
    click_only(*fixture.driver, {row0.x + 3, row0.y});
    click_only(*fixture.driver, {fixture.bar->bounds().x + fixture.bar->bounds().width - 1, row0.y});

    TAIJI_TUI_CHECK(fixture.popped.empty());
    TAIJI_TUI_CHECK(fixture.sent_now.empty());
    TAIJI_TUI_CHECK(fixture.deleted.empty());
    TAIJI_TUI_CHECK(fixture.cleared == 0);
}

TAIJI_TUI_TEST(queue_junctions_paint_tees_on_rounded_composer_top_border) {
    const std::string saved_corners = ui_corners_rounded() ? "rounded" : (ui_corners_flat() ? "flat" : "square");
    ui_apply_corners_pref("rounded");

    tuinator::TextInputOptions opts;
    opts.chrome = tuinator::TextInputChrome::Framed;
    opts.placeholder = "write a message...";
    auto input = std::make_unique<ChatTextInput>(opts, tuinator::Style{}, tuinator::Style{});
    input->set_bottom_toolbar_rows(2);
    input->set_top_border_junctions(2, 18);

    tuinator::testing::AppDriver driver({60, 5}, std::move(input));
    driver.present();

    const std::string snap = driver.snapshot_text();
    const std::size_t nl = snap.find('\n');
    const std::string top_line = (nl == std::string::npos) ? snap : snap.substr(0, nl);
    const std::size_t first_tee = top_line.find("┴");
    TAIJI_TUI_CHECK(first_tee != std::string::npos);
    TAIJI_TUI_CHECK(top_line.find("┴", first_tee + 1) != std::string::npos);

    ui_apply_corners_pref(saved_corners);
}

TAIJI_TUI_TEST(queue_editing_row_shows_editing_placeholder_and_hides_pop_button) {
    QueueBarFixture fixture({90, 6}, {"eins", "zwei"});
    fixture.bar->set_expanded(true);
    fixture.bar->set_editing_index(0);
    fixture.driver->present();

    const std::string snap = fixture.driver->snapshot_text();
    TAIJI_TUI_CHECK(snap.find("1. [editing...]") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("1. eins") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("2. zwei") != std::string::npos);

    const tuinator::Rect row0 = fixture.bar->row_bounds(0);
    move_mouse(*fixture.driver, {row0.x + 3, row0.y});
    fixture.driver->present();

    TAIJI_TUI_CHECK(fixture.bar->row_pop_bounds(0).width == 0);
    TAIJI_TUI_CHECK(fixture.bar->row_send_bounds(0).width > 0);
    TAIJI_TUI_CHECK(fixture.bar->row_delete_bounds(0).width > 0);

    fixture.bar->set_editing_index(std::nullopt);
    fixture.driver->present();
    TAIJI_TUI_CHECK(fixture.driver->snapshot_text().find("1. eins") != std::string::npos);
}

TAIJI_TUI_TEST(queue_execution_order_moves_turns_to_5_9_1_in_history) {
    struct FakeTurn {
        std::string text;
        bool queued = true;
    };
    std::vector<FakeTurn> turns;
    std::deque<std::size_t> queue;
    for (int i = 1; i <= 10; ++i) {
        turns.push_back({std::to_string(i), true});
        queue.push_back(static_cast<std::size_t>(i - 1));
    }
    std::optional<std::size_t> editing = 6; // turn "7"

    auto start_item = [&](const std::string& label) {
        auto it = std::find_if(queue.begin(), queue.end(), [&](std::size_t idx) { return turns[idx].text == label; });
        TAIJI_TUI_CHECK(it != queue.end());
        const std::size_t orig = *it;
        queue.erase(it);
        bool moved = false;
        const std::size_t next = move_queued_turn_to_history_tail(
            turns, queue, editing, orig, [](const FakeTurn& t) { return t.queued; }, &moved);
        turns[next].queued = false;
        return std::make_pair(next, moved);
    };

    const auto r5 = start_item("5");
    TAIJI_TUI_CHECK(r5.first == 0 && r5.second);
    TAIJI_TUI_CHECK(editing.has_value() && turns[*editing].text == "7");

    const auto r9 = start_item("9");
    TAIJI_TUI_CHECK(r9.first == 1 && r9.second);
    TAIJI_TUI_CHECK(editing.has_value() && turns[*editing].text == "7");

    const auto r1 = start_item("1");
    TAIJI_TUI_CHECK(r1.first == 2 && !r1.second);
    TAIJI_TUI_CHECK(editing.has_value() && turns[*editing].text == "7");

    TAIJI_TUI_CHECK(turns[0].text == "5");
    TAIJI_TUI_CHECK(turns[1].text == "9");
    TAIJI_TUI_CHECK(turns[2].text == "1");
    TAIJI_TUI_CHECK(queue.size() == 7);
}

TAIJI_TUI_TEST(drop_queued_at_removes_turn_from_chat_and_preserves_remaining_queue) {
    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    chat.set_runtime_ready_for_test(true);
    chat.set_worker_busy_for_test(true);
    app.present();

    chat.submit_message_for_test("eins");
    chat.submit_message_for_test("zwei");
    chat.submit_message_for_test("drei");
    app.present();

    TAIJI_TUI_CHECK(chat.turn_count_for_test() == 3);
    chat.drop_queued_at_for_test(1);
    app.present();

    const auto queued = chat.queued_items_for_test();
    TAIJI_TUI_CHECK(queued.size() == 2);
    TAIJI_TUI_CHECK(queued.size() == 2 && queued[0] == "eins" && queued[1] == "drei");
    TAIJI_TUI_CHECK(chat.turn_count_for_test() == 2);
}

TAIJI_TUI_TEST(clear_all_queued_removes_all_queued_turns_and_keeps_history) {
    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    chat.set_runtime_ready_for_test(true);
    chat.append_local_reply_for_test("echte frage", "echte antwort");
    chat.set_worker_busy_for_test(true);
    app.present();

    chat.submit_message_for_test("nie gesendet 1");
    chat.submit_message_for_test("nie gesendet 2");
    app.present();

    TAIJI_TUI_CHECK(chat.turn_count_for_test() == 3);
    chat.clear_all_queued_for_test();
    app.present();

    TAIJI_TUI_CHECK(chat.queued_items_for_test().empty());
    TAIJI_TUI_CHECK(chat.turn_count_for_test() == 1);
}
