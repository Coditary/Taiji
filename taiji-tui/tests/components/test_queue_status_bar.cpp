#include <algorithm>
#include <memory>
#include <string>

#include <tuinator/render/text.hpp>
#include <tuinator/testing/app_driver.hpp>

#include "queue_status_bar.hpp"
#include "support/test_harness.hpp"
#include "ui_chat_column.hpp"

namespace {

constexpr char kPromoteGlyph[] = "↑";
constexpr char kDeleteGlyph[] = "🗑";

struct QueueBarFixture {
    int promoted = 0;
    int deleted = 0;
    QueueStatusBar* bar = nullptr;
    std::unique_ptr<tuinator::testing::AppDriver> driver;

    explicit QueueBarFixture(tuinator::Size size, std::string preview) {
        auto widget = std::make_unique<QueueStatusBar>(
            tuinator::Theme{}, [this]() { ++promoted; }, [this]() { ++deleted; });
        bar = widget.get();
        bar->set_preview(std::move(preview));
        driver = std::make_unique<tuinator::testing::AppDriver>(size, std::move(widget));
        driver->present();
    }
};

int painted_promote_x(const QueueStatusBar& bar) {
    const ChatStreamLayout column = chat_stream_layout_in_widget(bar.bounds().width);
    const int delete_w = tuinator::text_display_width(kDeleteGlyph);
    const int promote_w = tuinator::text_display_width(kPromoteGlyph);
    const int delete_x = column.offset_x + std::max(0, column.content_width - delete_w);
    return delete_x - 1 - promote_w;
}

int painted_delete_x(const QueueStatusBar& bar) {
    const ChatStreamLayout column = chat_stream_layout_in_widget(bar.bounds().width);
    const int delete_w = tuinator::text_display_width(kDeleteGlyph);
    return column.offset_x + std::max(0, column.content_width - delete_w);
}

void send_mouse(tuinator::testing::AppDriver& driver, tuinator::Point position, tuinator::MouseAction action) {
    tuinator::MouseEvent mouse;
    mouse.position = position;
    mouse.button = tuinator::MouseButton::Left;
    mouse.action = action;
    mouse.left_pressed = action == tuinator::MouseAction::Press;
    driver.app().dispatch_event(mouse);
}

void click_only(tuinator::testing::AppDriver& driver, tuinator::Point position) {
    send_mouse(driver, position, tuinator::MouseAction::Click);
}

} // namespace

TAIJI_TUI_TEST(queue_promote_click_hits_the_painted_glyph_on_a_wide_bar) {
    QueueBarFixture fixture({120, 3}, "nochmal bitte");
    const tuinator::Rect bounds = fixture.bar->bounds();
    const tuinator::Point promote{bounds.x + painted_promote_x(*fixture.bar), bounds.y};

    click_only(*fixture.driver, promote);

    TAIJI_TUI_CHECK(fixture.promoted == 1);
    TAIJI_TUI_CHECK(fixture.deleted == 0);
}

TAIJI_TUI_TEST(queue_promote_click_hits_the_painted_glyph_on_a_narrow_bar) {
    QueueBarFixture fixture({64, 3}, "nochmal bitte");
    const tuinator::Rect bounds = fixture.bar->bounds();
    const tuinator::Point promote{bounds.x + painted_promote_x(*fixture.bar), bounds.y};

    click_only(*fixture.driver, promote);

    TAIJI_TUI_CHECK(fixture.promoted == 1);
    TAIJI_TUI_CHECK(fixture.deleted == 0);
}

TAIJI_TUI_TEST(queue_delete_click_hits_the_painted_glyph) {
    QueueBarFixture fixture({120, 3}, "nochmal bitte");
    const tuinator::Rect bounds = fixture.bar->bounds();
    const tuinator::Point trash{bounds.x + painted_delete_x(*fixture.bar), bounds.y};

    click_only(*fixture.driver, trash);

    TAIJI_TUI_CHECK(fixture.deleted == 1);
    TAIJI_TUI_CHECK(fixture.promoted == 0);
}

TAIJI_TUI_TEST(queue_clicks_outside_the_glyphs_do_nothing) {
    QueueBarFixture fixture({120, 3}, "nochmal bitte");
    const tuinator::Rect bounds = fixture.bar->bounds();
    const ChatStreamLayout column = chat_stream_layout_in_widget(bounds.width);
    const tuinator::Point message{bounds.x + column.offset_x + 2, bounds.y};
    const tuinator::Point padding{bounds.x + bounds.width - 1, bounds.y};

    click_only(*fixture.driver, message);
    click_only(*fixture.driver, padding);

    TAIJI_TUI_CHECK(fixture.promoted == 0);
    TAIJI_TUI_CHECK(fixture.deleted == 0);
}

TAIJI_TUI_TEST(queue_press_click_and_release_promote_once) {
    QueueBarFixture fixture({100, 3}, "bitte erneut");
    const tuinator::Rect bounds = fixture.bar->bounds();
    const tuinator::Point promote{bounds.x + painted_promote_x(*fixture.bar), bounds.y};

    send_mouse(*fixture.driver, promote, tuinator::MouseAction::Press);
    send_mouse(*fixture.driver, promote, tuinator::MouseAction::Click);
    send_mouse(*fixture.driver, promote, tuinator::MouseAction::Release);

    TAIJI_TUI_CHECK(fixture.promoted == 1);
    TAIJI_TUI_CHECK(fixture.deleted == 0);
}
