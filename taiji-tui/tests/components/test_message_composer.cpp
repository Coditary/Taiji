#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/core/application.hpp>
#include <tuinator/core/event.hpp>
#include <tuinator/testing/app_driver.hpp>
#include <tuinator/testing/widget_query.hpp>
#include <tuinator/widgets/controls/text_input.hpp>

#include "chat_input_bar.hpp"
#include "message_composer.hpp"
#include "scenes/scenes.hpp"
#include "speech_mic_button.hpp"
#include "support/test_harness.hpp"
#include "ui_test_ids.hpp"
#include "ui_theme.hpp"

#include <sstream>
#include <string>
#include <vector>

namespace {

std::vector<std::string> split_lines(const std::string& s) {
    std::vector<std::string> lines;
    std::istringstream in(s);
    std::string line;
    while (std::getline(in, line)) {
        lines.push_back(line);
    }
    return lines;
}

void click_left_at(tuinator::testing::AppDriver& driver, tuinator::Point pt) {
    tuinator::MouseEvent press;
    press.button = tuinator::MouseButton::Left;
    press.action = tuinator::MouseAction::Press;
    press.position = pt;
    driver.app().dispatch_event(press);

    tuinator::MouseEvent release;
    release.button = tuinator::MouseButton::Left;
    release.action = tuinator::MouseAction::Release;
    release.position = pt;
    driver.app().dispatch_event(release);
    driver.present();
}

} // namespace

TAIJI_TUI_TEST(composer_prompt_input_is_in_widget_tree) {
    tuinator::testing::AppDriver driver({72, 24}, taiji::ui::test_scenes::make_composer_column());
    driver.present();

    TAIJI_TUI_CHECK(tuinator::testing::find_by_selector(driver.root(), taiji::ui::test_id::kChatInputBar) != nullptr);
    TAIJI_TUI_CHECK(tuinator::testing::find_by_selector(driver.root(), taiji::ui::test_id::kComposerRoot) != nullptr);
    TAIJI_TUI_CHECK(tuinator::testing::find_by_selector(driver.root(), taiji::ui::test_id::kComposerPromptInput) !=
                    nullptr);
}

TAIJI_TUI_TEST(composer_prompt_input_exposes_text_field) {
    tuinator::testing::AppDriver driver({72, 24}, taiji::ui::test_scenes::make_message_composer());
    tuinator::Widget* field =
        tuinator::testing::find_by_selector(driver.root(), taiji::ui::test_id::kComposerPromptInput);
    auto* input = dynamic_cast<tuinator::TextInput*>(field);
    TAIJI_TUI_CHECK(input != nullptr);
    input->set_value("hello");
    driver.present();
    TAIJI_TUI_CHECK(input->value() == "hello");
}

TAIJI_TUI_TEST(slash_in_prompt_does_not_open_command_palette) {
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    tuinator::testing::AppDriver driver({72, 24}, std::move(composer));
    driver.present();

    tuinator::Widget* field =
        tuinator::testing::find_by_selector(driver.root(), taiji::ui::test_id::kComposerPromptInput);
    auto* input = dynamic_cast<tuinator::TextInput*>(field);
    TAIJI_TUI_CHECK(input != nullptr);

    input->set_value("/");
    mc->notify_input_changed(input->value());
    driver.present();
    TAIJI_TUI_CHECK(!mc->is_palette_open());
    TAIJI_TUI_CHECK(input->value() == "/");

    input->set_value("/plan");
    mc->notify_input_changed(input->value());
    driver.present();
    TAIJI_TUI_CHECK(!mc->is_palette_open());
    TAIJI_TUI_CHECK(input->value() == "/plan");

    input->set_value("hello");
    mc->notify_input_changed(input->value());
    driver.present();
    TAIJI_TUI_CHECK(!mc->is_palette_open());
    TAIJI_TUI_CHECK(input->value() == "hello");
}

TAIJI_TUI_TEST(composer_renders_bottom_toolbar_with_plus_model_and_send) {
    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    mc->text_input()->set_model_info("qwen3.8_27b", "llama");
    bar->set_composer(std::move(composer));
    tuinator::testing::AppDriver driver({80, 12}, std::move(bar));
    driver.present();

    const tuinator::Rect box = mc->text_input()->bounds();
    TAIJI_TUI_CHECK(box.height == 5);

    const auto lines = split_lines(driver.snapshot_text());
    TAIJI_TUI_CHECK(static_cast<int>(lines.size()) > box.y + box.height - 1);
    const std::string& gap_row = lines[static_cast<std::size_t>(box.y + box.height - 3)];
    const std::string& toolbar_row = lines[static_cast<std::size_t>(box.y + box.height - 2)];

    // Single-line mode keeps a blank spacing row (no horizontal rule).
    TAIJI_TUI_CHECK(gap_row.find("───") == std::string::npos);

    const std::size_t plus_pos = toolbar_row.find(kNfAdd);
    const std::size_t model_pos = toolbar_row.find("qwen3.8_27b");
    const std::size_t provider_pos = toolbar_row.find("llama");
    const std::size_t send_pos = toolbar_row.find("Send");
    const std::size_t enter_pos = toolbar_row.find("⏎");
    TAIJI_TUI_CHECK(plus_pos != std::string::npos);
    TAIJI_TUI_CHECK(model_pos != std::string::npos);
    TAIJI_TUI_CHECK(model_pos > plus_pos);
    TAIJI_TUI_CHECK(provider_pos != std::string::npos);
    TAIJI_TUI_CHECK(provider_pos > model_pos);
    TAIJI_TUI_CHECK(send_pos != std::string::npos);
    TAIJI_TUI_CHECK(send_pos > provider_pos);
    TAIJI_TUI_CHECK(enter_pos != std::string::npos);
    TAIJI_TUI_CHECK(enter_pos > send_pos);
}

TAIJI_TUI_TEST(composer_shows_divider_row_when_multiline) {
    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    bar->set_composer(std::move(composer));
    tuinator::testing::AppDriver driver({80, 14}, std::move(bar));
    driver.present();

    mc->text_input()->set_value("hallo\ntest\ntest");
    mc->notify_input_changed(mc->text_input()->value());
    driver.present();

    const tuinator::Rect box = mc->text_input()->bounds();
    TAIJI_TUI_CHECK(box.height >= 7);

    const auto lines = split_lines(driver.snapshot_text());
    const std::string& divider_row = lines[static_cast<std::size_t>(box.y + box.height - 3)];
    const std::string rule = ui_corners_framed() ? ui_frame_border_glyphs().horizontal : std::string("-");
    const std::string triple = rule + rule + rule;
    TAIJI_TUI_CHECK(divider_row.find(triple) != std::string::npos);
}

TAIJI_TUI_TEST(composer_send_button_click_submits_and_cancel_when_running) {
    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    std::string submitted;
    int cancels = 0;
    mc->set_on_submit([&](const std::string& text) { submitted = text; });
    mc->set_on_cancel([&]() { ++cancels; });
    bar->set_composer(std::move(composer));

    tuinator::testing::AppDriver driver({80, 12}, std::move(bar));
    driver.present();

    mc->text_input()->set_value("hello world");
    mc->notify_input_changed("hello world");
    driver.present();

    const tuinator::Rect send_b = mc->submit_bounds();
    TAIJI_TUI_CHECK(send_b.width > 0 && send_b.height == 1);
    click_left_at(driver, {send_b.x + send_b.width / 2, send_b.y});
    TAIJI_TUI_CHECK(submitted == "hello world");

    mc->text_input()->set_chrome_busy(true);
    driver.present();
    const tuinator::Rect stop_b = mc->submit_bounds();
    TAIJI_TUI_CHECK(stop_b.width > 0);
    click_left_at(driver, {stop_b.x + stop_b.width / 2, stop_b.y});
    TAIJI_TUI_CHECK(cancels == 1);
}

TAIJI_TUI_TEST(composer_model_trigger_click_opens_model_picker) {
    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    int opened = 0;
    mc->text_input()->set_model_info("qwen3.8_27b", "llama");
    mc->set_on_open_model_picker([&]() { ++opened; });
    bar->set_composer(std::move(composer));

    tuinator::testing::AppDriver driver({80, 12}, std::move(bar));
    driver.present();

    const tuinator::Rect model_b = mc->model_trigger_bounds();
    TAIJI_TUI_CHECK(model_b.width > 0 && model_b.height == 1);
    click_left_at(driver, {model_b.x + model_b.width / 2, model_b.y});
    TAIJI_TUI_CHECK(opened == 1);
}

TAIJI_TUI_TEST(composer_mic_sits_left_of_send_button_in_toolbar) {
    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    tuinator::Style normal;
    auto mic = std::make_unique<SpeechMicButton>(normal, normal, normal, []() {});
    SpeechMicButton* mic_ptr = mic.get();
    bar->set_composer(std::move(composer));
    bar->set_mic(std::move(mic));

    tuinator::testing::AppDriver driver({80, 12}, std::move(bar));
    driver.present();

    const tuinator::Rect mic_b = mic_ptr->bounds();
    const tuinator::Rect send_b = mc->submit_bounds();
    TAIJI_TUI_CHECK(mic_b.width > 0 && send_b.width > 0);
    TAIJI_TUI_CHECK(mic_b.y == send_b.y);
    TAIJI_TUI_CHECK(mic_b.x + mic_b.width <= send_b.x);
}

TAIJI_TUI_TEST(composer_rounded_uses_main_bg_without_halo) {
    tuinator::Application bootstrap(tuinator::MemoryTerminalBackend::create({1, 1}));
    ui_apply_stylesheet(bootstrap, "dark");
    ui_apply_corners_pref("rounded");
    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    bar->set_composer(std::move(composer));

    tuinator::testing::AppDriver driver({80, 12}, std::move(bar));
    ui_apply_stylesheet(driver.app(), "dark");
    driver.focus(taiji::ui::test_id::kComposerPromptInput);
    driver.present();

    const tuinator::Rect box = mc->text_input()->bounds();
    const auto& cells = driver.backend().cells();
    const auto& corner = cells[static_cast<std::size_t>(box.y)][static_cast<std::size_t>(box.x)];
    const auto& placeholder_cell =
        cells[static_cast<std::size_t>(box.y + 1)][static_cast<std::size_t>(box.x + 5)];
    TAIJI_TUI_CHECK(corner.style.background_rgb == ui_main_bg());
    TAIJI_TUI_CHECK(placeholder_cell.style.background_rgb == ui_main_bg());

    // Simulate typed text while unfocused (e.g. Settings modal open).
    mc->text_input()->set_value("hello");
    mc->text_input()->set_focused(false);
    driver.present();
    const auto& text_cell =
        cells[static_cast<std::size_t>(box.y + 1)][static_cast<std::size_t>(box.x + 3)];
    TAIJI_TUI_CHECK(text_cell.style.background_rgb == ui_main_bg());
    ui_apply_corners_pref("square");

    // Restore global theme stylesheet pointer onto an anchor that outlives this test.
    static tuinator::Application anchor(tuinator::MemoryTerminalBackend::create({1, 1}));
    ui_apply_stylesheet(anchor, "dark");
}

TAIJI_TUI_TEST(composer_square_uses_eighth_block_border_on_main_bg) {
    ui_apply_corners_pref("square");
    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    bar->set_composer(std::move(composer));

    tuinator::testing::AppDriver driver({80, 12}, std::move(bar));
    driver.present();

    const tuinator::Rect box = mc->text_input()->bounds();
    const auto lines = split_lines(driver.snapshot_text());
    const std::string& top = lines[static_cast<std::size_t>(box.y)];
    const std::string& mid = lines[static_cast<std::size_t>(box.y + 1)];
    const std::string& bot = lines[static_cast<std::size_t>(box.y + box.height - 1)];

    TAIJI_TUI_CHECK(top.find("▁▁▁") != std::string::npos);
    TAIJI_TUI_CHECK(bot.find("▔▔▔") != std::string::npos);
    TAIJI_TUI_CHECK(mid.find("▕") != std::string::npos);
    TAIJI_TUI_CHECK(mid.find("▏") != std::string::npos);

    const auto& cells = driver.backend().cells();
    const auto& corner = cells[static_cast<std::size_t>(box.y)][static_cast<std::size_t>(box.x)];
    TAIJI_TUI_CHECK(corner.ch == ' ');
    TAIJI_TUI_CHECK(corner.style.background_rgb == ui_main_bg());
}

TAIJI_TUI_TEST(composer_flat_draws_left_focus_rail) {
    ui_apply_corners_pref("flat");
    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    bar->set_composer(std::move(composer));

    tuinator::testing::AppDriver driver({80, 12}, std::move(bar));
    driver.present();

    const tuinator::Rect box = mc->text_input()->bounds();
    const auto lines = split_lines(driver.snapshot_text());
    const std::string& mid = lines[static_cast<std::size_t>(box.y + 1)];
    TAIJI_TUI_CHECK(mid.find("▎") != std::string::npos);
    ui_apply_corners_pref("square");
}

TAIJI_TUI_TEST(composer_input_bar_leaves_one_blank_row_below_prompt) {
    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    bar->set_composer(std::move(composer));

    tuinator::testing::AppDriver driver({80, 12}, std::move(bar));
    driver.present();

    const tuinator::Rect bar_b = driver.root().bounds();
    const tuinator::Rect box = mc->text_input()->bounds();
    TAIJI_TUI_CHECK(bar_b.y + bar_b.height == box.y + box.height + 1);
}

TAIJI_TUI_TEST(composer_grows_and_wraps_long_programmatic_text) {
    auto root = std::make_unique<tuinator::VBox>();
    auto spacer = std::make_unique<tuinator::Label>("");
    spacer->set_flex(1);
    root->add_child(std::move(spacer));

    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    bar->set_composer(std::move(composer));
    root->add_child(std::move(bar));

    tuinator::testing::AppDriver driver({50, 14}, std::move(root));
    driver.present();

    TAIJI_TUI_CHECK(mc->text_input()->bounds().height == 5);

    const std::string long_text =
        "Das ist ein langer eingesprochener Text ZweiteZeileEnde";
    // Simulate STT inserting text programmatically during the normal frame loop
    // (step_frame only re-layouts when mark_layout_dirty() was called).
    mc->text_input()->set_value(long_text);
    driver.step_frame();

    const tuinator::Rect box = mc->text_input()->bounds();
    const std::string snap = driver.snapshot_text();
    TAIJI_TUI_CHECK(box.height >= 6);
    TAIJI_TUI_CHECK(snap.find("ZweiteZeileEnde") != std::string::npos);
}

namespace {
void restore_composer_test_theme() {
    static tuinator::Application anchor(tuinator::MemoryTerminalBackend::create({1, 1}));
    ui_apply_stylesheet(anchor, "dark");
    ui_apply_corners_pref("rounded");
}
} // namespace

TAIJI_TUI_TEST(composer_busy_border_keeps_normal_background_rounded) {
    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    bar->set_composer(std::move(composer));

    tuinator::testing::AppDriver driver({80, 12}, std::move(bar));
    ui_apply_stylesheet(driver.app(), "dark");
    ui_apply_corners_pref("rounded");
    mc->text_input()->sync_frame_border_style();
    driver.present();

    const tuinator::Rect box = mc->text_input()->bounds();
    const tuinator::Rgb expected_bg = ui_main_bg();
    const tuinator::Rgb wrong_bg = ui_input_chrome_fill();
    TAIJI_TUI_CHECK(box.width >= 6 && box.height >= 4);
    TAIJI_TUI_CHECK(!(expected_bg == wrong_bg));

    mc->text_input()->set_chrome_busy(true);
    driver.present();

    const auto& cells = driver.backend().cells();
    const int top = box.y;
    const int bottom = box.y + box.height - 1;
    const int left = box.x;
    const int right = box.x + box.width - 1;
    for (int x = left; x <= right; ++x) {
        TAIJI_TUI_CHECK(cells[top][x].style.background_rgb == expected_bg);
        TAIJI_TUI_CHECK(cells[bottom][x].style.background_rgb == expected_bg);
    }
    for (int y = top; y <= bottom; ++y) {
        TAIJI_TUI_CHECK(cells[y][left].style.background_rgb == expected_bg);
        TAIJI_TUI_CHECK(cells[y][right].style.background_rgb == expected_bg);
    }
    restore_composer_test_theme();
}

TAIJI_TUI_TEST(composer_busy_border_keeps_normal_hairlines_and_background_square) {
    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    bar->set_composer(std::move(composer));

    tuinator::testing::AppDriver driver({80, 12}, std::move(bar));
    ui_apply_stylesheet(driver.app(), "dark");
    ui_apply_corners_pref("square");
    mc->text_input()->sync_frame_border_style();
    driver.present();

    const tuinator::Rect box = mc->text_input()->bounds();
    const tuinator::Rgb expected_bg = ui_main_bg();
    TAIJI_TUI_CHECK(box.width >= 6 && box.height >= 4);

    mc->text_input()->set_chrome_busy(true);
    driver.present();

    const auto& cells = driver.backend().cells();
    const int top = box.y;
    const int bottom = box.y + box.height - 1;
    const int left = box.x;
    const int right = box.x + box.width - 1;
    for (int x = left + 1; x < right; ++x) {
        TAIJI_TUI_CHECK(cells[top][x].style.background_rgb == expected_bg);
        TAIJI_TUI_CHECK(cells[bottom][x].style.background_rgb == expected_bg);
        TAIJI_TUI_CHECK(cells[top][x].glyph == "▁");
        TAIJI_TUI_CHECK(cells[bottom][x].glyph == "▔");
    }
    for (int y = top + 1; y < bottom; ++y) {
        TAIJI_TUI_CHECK(cells[y][left].style.background_rgb == expected_bg);
        TAIJI_TUI_CHECK(cells[y][right].style.background_rgb == expected_bg);
        TAIJI_TUI_CHECK(cells[y][left].glyph == "▕");
        TAIJI_TUI_CHECK(cells[y][right].glyph == "▏");
    }

    restore_composer_test_theme();
}
