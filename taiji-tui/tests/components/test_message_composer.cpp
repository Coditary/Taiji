#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/core/application.hpp>
#include <tuinator/core/event.hpp>
#include <tuinator/testing/app_driver.hpp>
#include <tuinator/testing/widget_query.hpp>
#include <tuinator/widgets/controls/text_input.hpp>

#include "chat_input_bar.hpp"
#include "message_composer.hpp"
#include "scenes/scenes.hpp"
#include "settings_visual_tokens.hpp"
#include "speech_mic_button.hpp"
#include "support/test_harness.hpp"
#include "ui_test_ids.hpp"
#include "ui_theme.hpp"

#include <chrono>
#include <filesystem>
#include <fstream>
#include <sstream>
#include <string>
#include <thread>
#include <tuinator/render/graphics_encode.hpp>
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

namespace {

void move_mouse_to(tuinator::testing::AppDriver& driver, tuinator::Point pt) {
    tuinator::MouseEvent move;
    move.action = tuinator::MouseAction::Move;
    move.position = pt;
    driver.app().dispatch_event(move);
    driver.present();
}

int find_row_containing(const std::vector<std::string>& lines, const std::string& needle) {
    for (int i = 0; i < static_cast<int>(lines.size()); ++i) {
        if (lines[static_cast<std::size_t>(i)].find(needle) != std::string::npos) {
            return i;
        }
    }
    return -1;
}

class TestOverlayShell : public tuinator::Widget {
  public:
    TestOverlayShell(std::unique_ptr<tuinator::Widget> child, MessageComposer* mc)
        : child_(std::move(child)), mc_(mc) {
        if (mc_ != nullptr) {
            mc_->set_overlay_hosted_externally(true);
        }
        attach_child_widget(child_.get());
    }

    bool wants_full_screen() const override { return true; }
    tuinator::Size preferred_size() const override {
        return bounds_.width > 0 && bounds_.height > 0 ? bounds_.size() : tuinator::Size{96, 26};
    }
    void layout(tuinator::Rect bounds) override {
        bounds_ = bounds;
        if (child_ != nullptr) {
            child_->layout(bounds);
        }
    }
    void paint(tuinator::PaintContext& ctx) const override {
        if (child_ != nullptr) {
            child_->paint(ctx);
        }
        if (mc_ != nullptr && mc_->has_floating_overlay_open()) {
            mc_->paint_floating_overlay(ctx, bounds_);
        }
    }
    bool handle_event(const tuinator::Event& event) override {
        if (mc_ != nullptr && mc_->has_floating_overlay_open()) {
            if (mc_->handle_floating_overlay_event(event)) {
                mark_dirty();
                return true;
            }
        }
        return child_ != nullptr && child_->handle_event(event);
    }
    tuinator::Widget* hit_test(tuinator::Point pt) override {
        if (mc_ != nullptr && mc_->has_floating_overlay_open()) {
            if (auto* h = mc_->floating_overlay_hit_test(pt)) {
                return h;
            }
        }
        return child_ != nullptr ? child_->hit_test(pt) : nullptr;
    }

  private:
    std::unique_ptr<tuinator::Widget> child_;
    MessageComposer* mc_ = nullptr;
};

} // namespace

TAIJI_TUI_TEST(composer_plus_menu_shows_attach_and_tools_left_aligned_without_checkboxes) {
    auto root = std::make_unique<tuinator::VBox>();
    auto spacer = std::make_unique<tuinator::Label>("TAIJI");
    spacer->set_flex(1);
    root->add_child(std::move(spacer));

    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    bar->set_composer(std::move(composer));
    root->add_child(std::move(bar));

    tuinator::testing::AppDriver driver({96, 26}, std::make_unique<TestOverlayShell>(std::move(root), mc));
    ui_apply_stylesheet(driver.app(), "dark");
    driver.present();

    const tuinator::Rect plus_b = mc->plus_bounds();
    TAIJI_TUI_CHECK(plus_b.width > 0);
    click_left_at(driver, {plus_b.x + 1, plus_b.y});

    TAIJI_TUI_CHECK(mc->is_palette_open());
    const tuinator::Rect panel_b = mc->palette_panel_bounds();
    const tuinator::Rect frame_b = mc->prompt_frame_bounds();
    TAIJI_TUI_CHECK(panel_b.width > 0 && panel_b.height > 0);
    // Left-aligned and docked flush against the top border of the input box (zero gap!).
    TAIJI_TUI_CHECK(panel_b.x == frame_b.x);
    TAIJI_TUI_CHECK(panel_b.y + panel_b.height == frame_b.y);

    const std::string snap = driver.snapshot_text();
    const auto lines = split_lines(snap);
    const int attach_y = find_row_containing(lines, "ATTACH");
    const int file_y = find_row_containing(lines, "File or Folder");
    const int image_y = find_row_containing(lines, "Image");
    const int pack_y = find_row_containing(lines, "Pack");
    const int plan_y = find_row_containing(lines, "Plan");
    const int tools_y = find_row_containing(lines, "TOOLS");
    const int web_y = find_row_containing(lines, "Web Search");
    const int deep_y = find_row_containing(lines, "Deep Research");
    const int create_img_y = find_row_containing(lines, "Create Image");

    // Plain rounded top border with NO embedded title text.
    TAIJI_TUI_CHECK(snap.find("Attach & Tools") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("File / Folder") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("Clipboard / File") == std::string::npos);
    const std::string& top_border_row = lines[static_cast<std::size_t>(panel_b.y)];
    TAIJI_TUI_CHECK(top_border_row.find("╭") != std::string::npos);
    TAIJI_TUI_CHECK(top_border_row.find("╮") != std::string::npos);

    TAIJI_TUI_CHECK(attach_y >= 0 && file_y >= 0 && image_y >= 0 && pack_y >= 0 && plan_y >= 0);
    TAIJI_TUI_CHECK(tools_y >= 0 && web_y >= 0 && deep_y >= 0 && create_img_y >= 0);
    if (attach_y < 0 || file_y < 0 || image_y < 0 || pack_y < 0 || plan_y < 0 ||
        tools_y < 0 || web_y < 0 || deep_y < 0 || create_img_y < 0) {
        restore_composer_test_theme();
        return;
    }

    // Compact vertical fit: 0 extra blank lines at top and bottom inside the border.
    TAIJI_TUI_CHECK(attach_y == panel_b.y + 1);
    TAIJI_TUI_CHECK(file_y == attach_y + 1);
    TAIJI_TUI_CHECK(image_y == file_y + 1);
    TAIJI_TUI_CHECK(pack_y == image_y + 1);
    TAIJI_TUI_CHECK(plan_y == pack_y + 1);
    // Single thin divider line between ATTACH and TOOLS (no extra blank lines above/below it).
    TAIJI_TUI_CHECK(tools_y == plan_y + 2);
    TAIJI_TUI_CHECK(lines[static_cast<std::size_t>(plan_y + 1)].find("─") != std::string::npos);
    TAIJI_TUI_CHECK(web_y == tools_y + 1);
    TAIJI_TUI_CHECK(deep_y == web_y + 1);
    TAIJI_TUI_CHECK(create_img_y == deep_y + 1);
    TAIJI_TUI_CHECK(panel_b.y + panel_b.height - 1 == create_img_y + 1);

    // Compact width proportional to longest label + icon + chevron + padding.
    TAIJI_TUI_CHECK(panel_b.width < 32);

    // Right-aligned chevron only on submenu items.
    TAIJI_TUI_CHECK(lines[static_cast<std::size_t>(file_y)].find("▸") != std::string::npos);
    TAIJI_TUI_CHECK(lines[static_cast<std::size_t>(image_y)].find("▸") != std::string::npos);
    TAIJI_TUI_CHECK(lines[static_cast<std::size_t>(pack_y)].find("▸") != std::string::npos);
    TAIJI_TUI_CHECK(lines[static_cast<std::size_t>(plan_y)].find("▸") == std::string::npos);
    TAIJI_TUI_CHECK(lines[static_cast<std::size_t>(web_y)].find("▸") == std::string::npos);
    TAIJI_TUI_CHECK(lines[static_cast<std::size_t>(deep_y)].find("▸") == std::string::npos);
    TAIJI_TUI_CHECK(lines[static_cast<std::size_t>(create_img_y)].find("▸") == std::string::npos);

    // Amber border, native background (no custom popover surface tint), dimmed section headers, amber accent bar.
    const auto& cells = driver.backend().cells();
    const tuinator::Rgb expected_bg = ui_corners_rounded() ? ui_main_bg() : ui_input_chrome_fill();
    TAIJI_TUI_CHECK(cells[static_cast<std::size_t>(panel_b.y)][static_cast<std::size_t>(panel_b.x)]
                        .style.foreground_rgb == ui_accent());
    TAIJI_TUI_CHECK(cells[static_cast<std::size_t>(attach_y)][static_cast<std::size_t>(panel_b.x + 2)]
                        .style.background_rgb == expected_bg);
    TAIJI_TUI_CHECK(cells[static_cast<std::size_t>(attach_y)][static_cast<std::size_t>(panel_b.x + 3)]
                        .style.dim);
    TAIJI_TUI_CHECK(!cells[static_cast<std::size_t>(attach_y)][static_cast<std::size_t>(panel_b.x + 3)]
                         .style.bold);
    TAIJI_TUI_CHECK(cells[static_cast<std::size_t>(tools_y)][static_cast<std::size_t>(panel_b.x + 3)]
                        .style.dim);
    TAIJI_TUI_CHECK(cells[static_cast<std::size_t>(web_y)][static_cast<std::size_t>(panel_b.x + 2)]
                        .style.background_rgb == expected_bg);
    TAIJI_TUI_CHECK(lines[static_cast<std::size_t>(file_y)].find("▎") != std::string::npos);

    // Section headers indented to match menu items (inner_x + 2 = panel_b.x + 3).
    TAIJI_TUI_CHECK(cells[static_cast<std::size_t>(attach_y)][static_cast<std::size_t>(panel_b.x + 3)].glyph == "A");
    TAIJI_TUI_CHECK(cells[static_cast<std::size_t>(tools_y)][static_cast<std::size_t>(panel_b.x + 3)].glyph == "T");

    // Force Skill removed; no checkbox brackets or numbered [1]/[4] clutter.
    TAIJI_TUI_CHECK(snap.find("Force Skill") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("[✓]") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("[ ]") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("[1]") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("[4]") == std::string::npos);
    restore_composer_test_theme();
}

TAIJI_TUI_TEST(composer_plus_menu_does_not_shrink_chat_or_shift_input) {
    auto root = std::make_unique<tuinator::VBox>();
    auto chat_area = std::make_unique<tuinator::Label>("TAIJI");
    chat_area->set_flex(1);
    auto* chat_ptr = chat_area.get();
    root->add_child(std::move(chat_area));

    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    bar->set_composer(std::move(composer));
    root->add_child(std::move(bar));

    tuinator::testing::AppDriver driver({96, 26}, std::make_unique<TestOverlayShell>(std::move(root), mc));
    ui_apply_stylesheet(driver.app(), "dark");
    driver.present();

    const int chat_h_before = chat_ptr->bounds().height;
    const int frame_y_before = mc->prompt_frame_bounds().y;
    const tuinator::Rect plus_b = mc->plus_bounds();

    click_left_at(driver, {plus_b.x + 1, plus_b.y});
    TAIJI_TUI_CHECK(mc->is_palette_open());
    // ZERO layout jump: chat area & input box MUST NOT move or shrink.
    TAIJI_TUI_CHECK(chat_ptr->bounds().height == chat_h_before);
    TAIJI_TUI_CHECK(mc->prompt_frame_bounds().y == frame_y_before);

    // Open + button must NOT use bright danger red.
    const auto& cells = driver.backend().cells();
    const auto& plus_cell = cells[static_cast<std::size_t>(plus_b.y)][static_cast<std::size_t>(plus_b.x + 1)];
    TAIJI_TUI_CHECK(!(plus_cell.style.background_rgb == ui_danger()));
    TAIJI_TUI_CHECK(plus_cell.style.foreground_rgb == ui_accent());
    restore_composer_test_theme();
}

TAIJI_TUI_TEST(composer_tools_are_mutually_exclusive_while_attachments_stack) {
    namespace fs = std::filesystem;
    const fs::path f1 = fs::temp_directory_path() / "taiji_excl_1.md";
    const fs::path f2 = fs::temp_directory_path() / "taiji_excl_2.md";
    { std::ofstream(f1) << "one\n"; }
    { std::ofstream(f2) << "two\n"; }

    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    mc->text_input()->set_model_info("qwen3.8_27b", "llama");
    bar->set_composer(std::move(composer));

    auto root = std::make_unique<tuinator::VBox>();
    auto spacer = std::make_unique<tuinator::Label>("");
    spacer->set_flex(1);
    root->add_child(std::move(spacer));
    root->add_child(std::move(bar));

    tuinator::testing::AppDriver driver({96, 26}, std::make_unique<TestOverlayShell>(std::move(root), mc));
    driver.present();

    // Select Web Search.
    click_left_at(driver, {mc->plus_bounds().x + 1, mc->plus_bounds().y});
    auto lines = split_lines(driver.snapshot_text());
    int web_y = find_row_containing(lines, "Web Search");
    TAIJI_TUI_CHECK(web_y >= 0);
    click_left_at(driver, {mc->palette_panel_bounds().x + 4, web_y});
    TAIJI_TUI_CHECK(mc->chips().size() == 1);
    TAIJI_TUI_CHECK(mc->chips()[0].kind == ComposerChipKind::WebSearch);

    // Select Deep Research -> must replace Web Search!
    click_left_at(driver, {mc->plus_bounds().x + 1, mc->plus_bounds().y});
    lines = split_lines(driver.snapshot_text());
    int deep_y = find_row_containing(lines, "Deep Research");
    TAIJI_TUI_CHECK(deep_y >= 0);
    click_left_at(driver, {mc->palette_panel_bounds().x + 4, deep_y});
    int tool_count = 0;
    for (const auto& c : mc->chips()) {
        if (composer_chip_is_tool(c.kind)) {
            ++tool_count;
            TAIJI_TUI_CHECK(c.kind == ComposerChipKind::DeepResearch);
        }
    }
    TAIJI_TUI_CHECK(tool_count == 1);

    // Multiple files CAN be attached simultaneously.
    TAIJI_TUI_CHECK(mc->attach_file_path(f1.string()));
    TAIJI_TUI_CHECK(mc->attach_file_path(f2.string()));
    int file_count = 0;
    for (const auto& c : mc->chips()) {
        if (c.kind == ComposerChipKind::File) {
            ++file_count;
        }
    }
    TAIJI_TUI_CHECK(file_count == 2);

    std::error_code ec;
    fs::remove(f1, ec);
    fs::remove(f2, ec);
}

TAIJI_TUI_TEST(composer_attach_file_path_routes_png_to_image_attachment_with_size) {
    namespace fs = std::filesystem;
    tuinator::TerminalImage img(4, 4, std::vector<std::uint8_t>(4 * 4 * 4, 180));
    const std::vector<std::uint8_t> png = tuinator::rgba_to_png(img);
    TAIJI_TUI_CHECK(!png.empty());
    const fs::path tmp_png = fs::temp_directory_path() / "taiji_musashi_test.png";
    {
        std::ofstream out(tmp_png, std::ios::binary);
        out.write(reinterpret_cast<const char*>(png.data()), static_cast<std::streamsize>(png.size()));
    }

    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    bar->set_composer(std::move(composer));

    tuinator::testing::AppDriver driver({90, 18}, std::move(bar));
    driver.present();

    TAIJI_TUI_CHECK(mc->attach_file_path(tmp_png.string()));
    driver.present();

    // Must become a real image attachment (with thumbnail), NOT a generic file chip!
    TAIJI_TUI_CHECK(mc->image_attachments().size() == 1);
    TAIJI_TUI_CHECK(mc->chips().empty());
    TAIJI_TUI_CHECK(mc->image_attachments()[0].size_bytes == png.size());

    const tuinator::Rect card_b = mc->image_attachment_bounds(0);
    const tuinator::Rect frame_b = mc->prompt_frame_bounds();
    TAIJI_TUI_CHECK(card_b.y > frame_b.y);
    TAIJI_TUI_CHECK(card_b.x > frame_b.x);

    std::error_code ec;
    fs::remove(tmp_png, ec);
}

TAIJI_TUI_TEST(composer_tool_pill_renders_between_model_and_call_with_hover_remove) {
    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    mc->text_input()->set_model_info("qwen3.8_27b", "llama");
    auto mic = std::make_unique<SpeechMicButton>(tuinator::Style{}, tuinator::Style{}, tuinator::Style{}, []() {});
    auto call_btn = std::make_unique<CallToggleButton>(tuinator::Style{}, tuinator::Style{}, tuinator::Style{}, []() {});
    CallToggleButton* call_ptr = call_btn.get();
    bar->set_composer(std::move(composer));
    bar->set_mic(std::move(mic));
    bar->set_call_button(std::move(call_btn));

    auto root = std::make_unique<tuinator::VBox>();
    auto spacer = std::make_unique<tuinator::Label>("");
    spacer->set_flex(1);
    root->add_child(std::move(spacer));
    root->add_child(std::move(bar));

    tuinator::testing::AppDriver driver({100, 26}, std::make_unique<TestOverlayShell>(std::move(root), mc));
    driver.present();

    const int initial_input_y = mc->text_input()->bounds().y;
    const tuinator::Rect plus_b = mc->plus_bounds();
    click_left_at(driver, {plus_b.x + 1, plus_b.y});
    TAIJI_TUI_CHECK(mc->is_palette_open());

    const auto palette_lines = split_lines(driver.snapshot_text());
    const int web_y = find_row_containing(palette_lines, "Web Search");
    TAIJI_TUI_CHECK(web_y >= 0);
    const tuinator::Rect panel_b = mc->palette_panel_bounds();
    click_left_at(driver, {panel_b.x + 4, web_y});

    TAIJI_TUI_CHECK(!mc->is_palette_open());
    // Tool pill lives inside the toolbar — must NOT add a row above the prompt box.
    TAIJI_TUI_CHECK(mc->text_input()->bounds().y == initial_input_y);

    const tuinator::Rect pill_b = mc->tool_pill_bounds(0);
    const tuinator::Rect model_b = mc->model_trigger_bounds();
    const tuinator::Rect call_b = call_ptr->bounds();
    TAIJI_TUI_CHECK(pill_b.width > 0 && pill_b.height == 1);
    TAIJI_TUI_CHECK(pill_b.y == model_b.y);
    TAIJI_TUI_CHECK(pill_b.x >= model_b.x + model_b.width);
    TAIJI_TUI_CHECK(pill_b.x + pill_b.width <= call_b.x);

    const auto toolbar_lines = split_lines(driver.snapshot_text());
    const std::string& toolbar_row = toolbar_lines[static_cast<std::size_t>(pill_b.y)];
    TAIJI_TUI_CHECK(toolbar_row.find("Web Search") != std::string::npos);
    TAIJI_TUI_CHECK(toolbar_row.find(settings_ui::kPillLeftCap) != std::string::npos);
    TAIJI_TUI_CHECK(toolbar_row.find(settings_ui::kPillRightCap) != std::string::npos);
    // No × shown before hover.
    TAIJI_TUI_CHECK(toolbar_row.find("×") == std::string::npos);

    // Hover reveals ×.
    move_mouse_to(driver, {pill_b.x + pill_b.width / 2, pill_b.y});
    const auto hover_lines = split_lines(driver.snapshot_text());
    const std::string& hover_row = hover_lines[static_cast<std::size_t>(pill_b.y)];
    TAIJI_TUI_CHECK(hover_row.find("×") != std::string::npos);

    // Clicking the pill removes Web Search.
    click_left_at(driver, {pill_b.x + pill_b.width / 2, pill_b.y});
    TAIJI_TUI_CHECK(mc->chips().empty());
    const auto after_lines = split_lines(driver.snapshot_text());
    TAIJI_TUI_CHECK(after_lines[static_cast<std::size_t>(pill_b.y)].find("Web Search") == std::string::npos);
}

TAIJI_TUI_TEST(composer_attach_file_chip_renders_filename_above_prompt_with_hover_remove) {
    namespace fs = std::filesystem;
    const fs::path tmp_file = fs::temp_directory_path() / "taiji_composer_attach_test.md";
    {
        std::ofstream out(tmp_file);
        out << "# Test Doc\nHello attach\n";
    }

    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    mc->text_input()->set_model_info("qwen3.8_27b", "llama");
    bar->set_composer(std::move(composer));

    tuinator::testing::AppDriver driver({90, 14}, std::move(bar));
    driver.present();

    TAIJI_TUI_CHECK(mc->attach_file_path(tmp_file.string()));
    driver.present();

    // Attachments share one horizontal row of uniform portrait cards inside the frame!
    const tuinator::Rect chip_b = mc->attach_chip_bounds(0);
    const tuinator::Rect frame_b = mc->prompt_frame_bounds();
    const tuinator::Rect input_b = mc->text_input()->bounds();
    TAIJI_TUI_CHECK(chip_b.width >= 16 && chip_b.height == kComposerImageChipHeight);
    TAIJI_TUI_CHECK(chip_b.y > frame_b.y);
    TAIJI_TUI_CHECK(chip_b.y + chip_b.height <= input_b.y + 1);

    const auto lines = split_lines(driver.snapshot_text());
    const std::string& chip_row = lines[static_cast<std::size_t>(chip_b.y)];
    // Borderless solid card: no rounded box-drawing corners.
    TAIJI_TUI_CHECK(chip_row.find("╭") == std::string::npos);
    // File name displayed inside card (truncated if longer than card width) — no temp dir path prefix.
    TAIJI_TUI_CHECK(chip_row.find("taiji_composer") != std::string::npos);
    TAIJI_TUI_CHECK(chip_row.find(fs::temp_directory_path().string()) == std::string::npos);
    // Red trash icon hidden before hover; no ×.
    TAIJI_TUI_CHECK(chip_row.find(kNfTrash) == std::string::npos);
    TAIJI_TUI_CHECK(chip_row.find("×") == std::string::npos);

    move_mouse_to(driver, {chip_b.x + chip_b.width - 2, chip_b.y});
    const auto hover_lines = split_lines(driver.snapshot_text());
    const std::string& hover_row = hover_lines[static_cast<std::size_t>(chip_b.y)];
    TAIJI_TUI_CHECK(hover_row.find(kNfTrash) != std::string::npos);
    const auto& cells = driver.backend().cells();
    TAIJI_TUI_CHECK(cells[static_cast<std::size_t>(chip_b.y)][static_cast<std::size_t>(chip_b.x + chip_b.width - 2)]
                        .style.foreground_rgb == ui_danger());

    click_left_at(driver, {chip_b.x + chip_b.width - 2, chip_b.y});
    TAIJI_TUI_CHECK(mc->chips().empty());

    std::error_code ec;
    fs::remove(tmp_file, ec);
}

TAIJI_TUI_TEST(composer_image_attachment_card_shows_remove_only_on_hover) {
    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    bar->set_composer(std::move(composer));

    tuinator::testing::AppDriver driver({80, 16}, std::move(bar));
    driver.present();

    tuinator::TerminalImage img(4, 4, std::vector<std::uint8_t>(4 * 4 * 4, 200));
    mc->add_image_attachment(std::move(img), "shot.png", "", 245760);
    driver.present();

    const tuinator::Rect card_b = mc->image_attachment_bounds(0);
    const tuinator::Rect frame_b = mc->prompt_frame_bounds();
    const tuinator::Rect input_b = mc->text_input()->bounds();
    TAIJI_TUI_CHECK(card_b.width >= 16 && card_b.height >= 5);
    // Inside the unified prompt frame!
    TAIJI_TUI_CHECK(card_b.y > frame_b.y);
    TAIJI_TUI_CHECK(card_b.x > frame_b.x);
    TAIJI_TUI_CHECK(card_b.y + card_b.height <= input_b.y + 1);

    const auto lines = split_lines(driver.snapshot_text());
    const std::string& top_row = lines[static_cast<std::size_t>(card_b.y)];
    const std::string& meta_row = lines[static_cast<std::size_t>(card_b.y + card_b.height - 1)];
    TAIJI_TUI_CHECK(top_row.find("shot.png") != std::string::npos);
    TAIJI_TUI_CHECK(meta_row.find("240 KB") != std::string::npos);
    TAIJI_TUI_CHECK(top_row.find(kNfImage) != std::string::npos);
    // Borderless solid card: no box-drawing border!
    TAIJI_TUI_CHECK(top_row.find("╭") == std::string::npos);
    // Trash icon hidden until hovered; no ×.
    TAIJI_TUI_CHECK(top_row.find(kNfTrash) == std::string::npos);
    TAIJI_TUI_CHECK(top_row.find("×") == std::string::npos);

    move_mouse_to(driver, {card_b.x + card_b.width - 2, card_b.y});
    const auto hover_lines = split_lines(driver.snapshot_text());
    TAIJI_TUI_CHECK(hover_lines[static_cast<std::size_t>(card_b.y)].find(kNfTrash) != std::string::npos);
    const auto& cells = driver.backend().cells();
    TAIJI_TUI_CHECK(cells[static_cast<std::size_t>(card_b.y)][static_cast<std::size_t>(card_b.x + card_b.width - 2)]
                        .style.foreground_rgb == ui_danger());

    click_left_at(driver, {card_b.x + card_b.width - 2, card_b.y});
    TAIJI_TUI_CHECK(mc->image_attachments().empty());
}

TAIJI_TUI_TEST(composer_image_and_file_cards_sit_side_by_side_same_height) {
    namespace fs = std::filesystem;
    const fs::path tmp_md = fs::temp_directory_path() / "notes.md";
    { std::ofstream(tmp_md) << "# Hello\n"; }

    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    bar->set_composer(std::move(composer));

    tuinator::testing::AppDriver driver({90, 16}, std::move(bar));
    driver.present();

    tuinator::TerminalImage img(4, 4, std::vector<std::uint8_t>(4 * 4 * 4, 200));
    mc->add_image_attachment(std::move(img), "shot.png", "", 10240);
    TAIJI_TUI_CHECK(mc->attach_file_path(tmp_md.string()));
    driver.present();

    const tuinator::Rect img_b = mc->image_attachment_bounds(0);
    const tuinator::Rect file_b = mc->attach_chip_bounds(0);
    TAIJI_TUI_CHECK(img_b.width > 0 && file_b.width > 0);
    // Exact same row and height, file card directly to the right of image card!
    TAIJI_TUI_CHECK(file_b.y == img_b.y);
    TAIJI_TUI_CHECK(file_b.height == img_b.height);
    TAIJI_TUI_CHECK(file_b.x > img_b.x + img_b.width);

    std::error_code ec;
    fs::remove(tmp_md, ec);
}

TAIJI_TUI_TEST(composer_build_outgoing_message_includes_tool_directives) {
    std::vector<ComposerChip> chips;
    chips.push_back({ComposerChipKind::WebSearch, "web_search", "Web Search", "", ui_accent()});
    chips.push_back({ComposerChipKind::DeepResearch, "deep_research", "Deep Research", "", ui_accent()});
    chips.push_back({ComposerChipKind::CreateImage, "create_image", "Create Image", "", ui_accent()});
    const std::string out = composer_build_outgoing_message("Test prompt", chips, {}, "");
    TAIJI_TUI_CHECK(out.find("web_search") != std::string::npos);
    TAIJI_TUI_CHECK(out.find("Deep Research") != std::string::npos);
    TAIJI_TUI_CHECK(out.find("generate_image") != std::string::npos);
    TAIJI_TUI_CHECK(out.find("Test prompt") != std::string::npos);
}

TAIJI_TUI_TEST(composer_palette_submenu_docks_flush_and_shows_hints_and_packs) {
    auto root = std::make_unique<tuinator::VBox>();
    auto spacer = std::make_unique<tuinator::Label>("TAIJI");
    spacer->set_flex(1);
    root->add_child(std::move(spacer));

    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    mc->set_host_context([]() {
        MessageComposerHostContext ctx;
        ctx.local_packs.push_back("proj-notes\tproj-notes");
        ctx.global_packs.push_back("sauerteig\tsauerteig");
        ctx.clipboard_has_image = true;
        return ctx;
    });
    bar->set_composer(std::move(composer));
    root->add_child(std::move(bar));

    tuinator::testing::AppDriver driver({96, 26}, std::make_unique<TestOverlayShell>(std::move(root), mc));
    ui_apply_stylesheet(driver.app(), "dark");
    driver.present();

    const tuinator::Rect plus_b = mc->plus_bounds();
    click_left_at(driver, {plus_b.x + 1, plus_b.y});
    const tuinator::Rect panel_b = mc->palette_panel_bounds();
    auto lines = split_lines(driver.snapshot_text());

    // Open Image submenu: docked flush to right edge of main popover, aligned to parent row, with clipboard hint.
    const int image_y = find_row_containing(lines, "Image");
    TAIJI_TUI_CHECK(image_y >= 0);
    click_left_at(driver, {panel_b.x + 4, image_y});
    lines = split_lines(driver.snapshot_text());
    const int paste_y = find_row_containing(lines, "Paste from clipboard");
    const int browse_img_y = find_row_containing(lines, "Browse image");
    TAIJI_TUI_CHECK(paste_y >= 0 && browse_img_y >= 0);
    if (paste_y >= 0) {
        TAIJI_TUI_CHECK(paste_y == image_y);
        TAIJI_TUI_CHECK(lines[static_cast<std::size_t>(paste_y)].find("ready") != std::string::npos);
        // Docked flush (0-column gap): flyout left border directly touches main panel right edge.
        const auto& cells = driver.backend().cells();
        TAIJI_TUI_CHECK(cells[static_cast<std::size_t>(paste_y)][static_cast<std::size_t>(panel_b.x + panel_b.width)]
                            .glyph == "│");
    }

    // Open Pack submenu: shows both local and global packs with scope hints.
    const int pack_y = find_row_containing(lines, "Pack");
    TAIJI_TUI_CHECK(pack_y >= 0);
    click_left_at(driver, {panel_b.x + 4, pack_y});
    lines = split_lines(driver.snapshot_text());
    const int local_y = find_row_containing(lines, "proj-notes");
    const int global_y = find_row_containing(lines, "sauerteig");
    TAIJI_TUI_CHECK(local_y >= 0 && global_y >= 0);
    if (local_y >= 0) {
        TAIJI_TUI_CHECK(lines[static_cast<std::size_t>(local_y)].find("local") != std::string::npos);
    }
    if (global_y >= 0) {
        TAIJI_TUI_CHECK(lines[static_cast<std::size_t>(global_y)].find("global") != std::string::npos);
    }
    restore_composer_test_theme();
}

TAIJI_TUI_TEST(composer_workspace_files_filter_hidden_and_internal_dirs) {
    namespace fs = std::filesystem;
    const fs::path base = fs::temp_directory_path() / ".taiji_dot_parent_test";
    std::error_code ec;
    fs::remove_all(base, ec);
    fs::create_directories(base / "src", ec);
    fs::create_directories(base / ".git", ec);
    fs::create_directories(base / ".rag-index", ec);
    fs::create_directories(base / ".taiji", ec);
    fs::create_directories(base / "node_modules" / "pkg", ec);
    { std::ofstream(base / "README.md") << "hi\n"; }
    { std::ofstream(base / "src" / "main.cpp") << "int main(){}\n"; }
    { std::ofstream(base / ".git" / "config") << "x\n"; }
    { std::ofstream(base / ".rag-index" / "index.json") << "{}\n"; }
    { std::ofstream(base / ".migrated-v1") << "1\n"; }
    { std::ofstream(base / ".env") << "SECRET=1\n"; }
    { std::ofstream(base / ".taiji" / "memory.json") << "{}\n"; }
    { std::ofstream(base / "node_modules" / "pkg" / "index.js") << "export {}\n"; }

    const auto files = list_workspace_files(base.string());
    bool has_readme = false;
    bool has_main = false;
    for (const auto& entry : files) {
        TAIJI_TUI_CHECK(entry.path.find(".git") == std::string::npos);
        TAIJI_TUI_CHECK(entry.path.find(".rag-index") == std::string::npos);
        TAIJI_TUI_CHECK(entry.path.find(".migrated") == std::string::npos);
        TAIJI_TUI_CHECK(entry.path.find(".env") == std::string::npos);
        TAIJI_TUI_CHECK(entry.path.find(".taiji") == std::string::npos);
        TAIJI_TUI_CHECK(entry.path.find("node_modules") == std::string::npos);
        if (entry.path == "README.md") {
            has_readme = true;
        }
        if (entry.path == "src/main.cpp") {
            has_main = true;
        }
    }
    TAIJI_TUI_CHECK(has_readme);
    TAIJI_TUI_CHECK(has_main);
    TAIJI_TUI_CHECK(files.size() == 2);
    fs::remove_all(base, ec);
}

TAIJI_TUI_TEST(composer_attach_image_path_async_shows_placeholder_then_loads) {
    namespace fs = std::filesystem;
    tuinator::TerminalImage img(4, 4, std::vector<std::uint8_t>(4 * 4 * 4, 180));
    const std::vector<std::uint8_t> png = tuinator::rgba_to_png(img);
    TAIJI_TUI_CHECK(!png.empty());
    const fs::path tmp_png = fs::temp_directory_path() / "taiji_async_musashi.png";
    {
        std::ofstream out(tmp_png, std::ios::binary);
        out.write(reinterpret_cast<const char*>(png.data()), static_cast<std::streamsize>(png.size()));
    }

    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    bar->set_composer(std::move(composer));

    tuinator::testing::AppDriver driver({90, 18}, std::move(bar));
    driver.present();

    TAIJI_TUI_CHECK(mc->attach_image_path_async(tmp_png.string()));
    TAIJI_TUI_CHECK(mc->image_attachments().size() == 1);
    TAIJI_TUI_CHECK(mc->image_attachments()[0].loading);
    TAIJI_TUI_CHECK(mc->image_attachments()[0].size_bytes == png.size());
    driver.present();
    TAIJI_TUI_CHECK(driver.snapshot_text().find("Loading") != std::string::npos);

    // Poll until background decode finishes.
    for (int i = 0; i < 200 && mc->image_attachments()[0].loading; ++i) {
        mc->poll_async_image_loads();
        std::this_thread::sleep_for(std::chrono::milliseconds(10));
    }
    mc->poll_async_image_loads();
    TAIJI_TUI_CHECK(mc->image_attachments().size() == 1);
    TAIJI_TUI_CHECK(!mc->image_attachments()[0].loading);
    TAIJI_TUI_CHECK(!mc->image_attachments()[0].image.empty());

    std::error_code ec;
    fs::remove(tmp_png, ec);
}

TAIJI_TUI_TEST(composer_plus_menu_plan_enters_read_only_mode) {
    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    bar->set_composer(std::move(composer));

    auto root = std::make_unique<tuinator::VBox>();
    auto spacer = std::make_unique<tuinator::Label>("");
    spacer->set_flex(1);
    root->add_child(std::move(spacer));
    root->add_child(std::move(bar));

    tuinator::testing::AppDriver driver({96, 26}, std::make_unique<TestOverlayShell>(std::move(root), mc));
    driver.present();

    std::string submitted;
    mc->set_on_plan_handoff([&](const std::string& command) { submitted = command; });

    click_left_at(driver, {mc->plus_bounds().x + 1, mc->plus_bounds().y});
    TAIJI_TUI_CHECK(mc->is_palette_open());
    auto lines = split_lines(driver.snapshot_text());
    const int plan_y = find_row_containing(lines, "Plan");
    TAIJI_TUI_CHECK(plan_y >= 0);
    if (plan_y < 0) {
        return;
    }
    click_left_at(driver, {mc->palette_panel_bounds().x + 4, plan_y});

    TAIJI_TUI_CHECK(mc->plan_mode());
    TAIJI_TUI_CHECK(submitted == "/plan on");
    const std::string snap = driver.snapshot_text();
    TAIJI_TUI_CHECK(snap.find("Read only") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("PLAN · READ-ONLY") == std::string::npos);
}

TAIJI_TUI_TEST(composer_plan_mode_does_not_print_read_only_inside_the_prompt) {
    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    bar->set_composer(std::move(composer));

    tuinator::testing::AppDriver driver({90, 16}, std::move(bar));
    driver.present();

    const std::string idle = driver.snapshot_text();
    TAIJI_TUI_CHECK(idle.find("Read only") == std::string::npos);
    TAIJI_TUI_CHECK(idle.find("PLAN · READ-ONLY") == std::string::npos);

    mc->set_plan_mode(true, false);
    driver.present();
    const std::string planning = driver.snapshot_text();
    TAIJI_TUI_CHECK(mc->plan_mode());
    TAIJI_TUI_CHECK(planning.find("Read only") == std::string::npos);
    TAIJI_TUI_CHECK(planning.find("PLAN · READ-ONLY") == std::string::npos);

    mc->set_plan_mode(true, true);
    driver.present();
    const std::string ready = driver.snapshot_text();
    TAIJI_TUI_CHECK(mc->plan_mode());
    TAIJI_TUI_CHECK(ready.find("Read only") == std::string::npos);
    TAIJI_TUI_CHECK(ready.find("PLAN · READ-ONLY") == std::string::npos);
    TAIJI_TUI_CHECK(ready.find("[1] Approve") != std::string::npos);
}

TAIJI_TUI_TEST(composer_removing_plan_chip_leaves_plan_mode) {
    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    mc->text_input()->set_model_info("qwen3.8_27b", "llama");
    bar->set_composer(std::move(composer));

    auto root = std::make_unique<tuinator::VBox>();
    auto spacer = std::make_unique<tuinator::Label>("");
    spacer->set_flex(1);
    root->add_child(std::move(spacer));
    root->add_child(std::move(bar));

    tuinator::testing::AppDriver driver({100, 26}, std::make_unique<TestOverlayShell>(std::move(root), mc));
    driver.present();

    std::string submitted;
    mc->set_on_plan_handoff([&](const std::string& command) { submitted = command; });
    mc->set_plan_mode(true, false);
    driver.present();

    TAIJI_TUI_CHECK(mc->plan_mode());
    TAIJI_TUI_CHECK(!mc->chips().empty());
    const tuinator::Rect pill_b = mc->tool_pill_bounds(0);
    TAIJI_TUI_CHECK(pill_b.width > 0 && pill_b.height == 1);
    move_mouse_to(driver, {pill_b.x + pill_b.width / 2, pill_b.y});
    const auto hover_lines = split_lines(driver.snapshot_text());
    TAIJI_TUI_CHECK(hover_lines[static_cast<std::size_t>(pill_b.y)].find("×") != std::string::npos);
    click_left_at(driver, {pill_b.x + pill_b.width / 2, pill_b.y});

    TAIJI_TUI_CHECK(!mc->plan_mode());
    TAIJI_TUI_CHECK(submitted == "/plan exit");
    TAIJI_TUI_CHECK(driver.snapshot_text().find("Read only") == std::string::npos);
}

TAIJI_TUI_TEST(composer_removing_a_tool_chip_keeps_plan_mode) {
    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    bar->set_composer(std::move(composer));

    auto root = std::make_unique<tuinator::VBox>();
    auto spacer = std::make_unique<tuinator::Label>("");
    spacer->set_flex(1);
    root->add_child(std::move(spacer));
    root->add_child(std::move(bar));

    tuinator::testing::AppDriver driver({96, 26}, std::make_unique<TestOverlayShell>(std::move(root), mc));
    driver.present();

    std::string submitted;
    mc->set_on_plan_handoff([&](const std::string& command) { submitted = command; });
    mc->set_plan_mode(true, false);
    driver.present();

    click_left_at(driver, {mc->plus_bounds().x + 1, mc->plus_bounds().y});
    auto lines = split_lines(driver.snapshot_text());
    const int web_y = find_row_containing(lines, "Web Search");
    TAIJI_TUI_CHECK(web_y >= 0);
    if (web_y < 0) {
        return;
    }
    click_left_at(driver, {mc->palette_panel_bounds().x + 4, web_y});
    TAIJI_TUI_CHECK(mc->plan_mode());

    std::size_t web_tool = 0;
    bool found_web = false;
    std::size_t tool_i = 0;
    for (const ComposerChip& chip : mc->chips()) {
        if (!composer_chip_is_tool(chip.kind)) {
            continue;
        }
        if (chip.kind == ComposerChipKind::WebSearch) {
            web_tool = tool_i;
            found_web = true;
        }
        ++tool_i;
    }
    TAIJI_TUI_CHECK(found_web);
    const tuinator::Rect tool_b = mc->tool_pill_bounds(web_tool);
    TAIJI_TUI_CHECK(tool_b.width > 0);
    click_left_at(driver, {tool_b.x + 1, tool_b.y});

    TAIJI_TUI_CHECK(mc->plan_mode());
    TAIJI_TUI_CHECK(submitted.empty());
    TAIJI_TUI_CHECK(driver.snapshot_text().find("Read only") == std::string::npos);
}
