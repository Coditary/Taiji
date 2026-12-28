#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/core/application.hpp>
#include <tuinator/testing/app_driver.hpp>
#include <tuinator/testing/widget_query.hpp>

#include "chat_app.hpp"
#include "chat_input.hpp"
#include "chat_input_bar.hpp"
#include "message_composer.hpp"
#include "scenes/scenes.hpp"
#include "support/test_harness.hpp"
#include "ui_test_ids.hpp"
#include "ui_theme.hpp"

#include <optional>
#include <sstream>
#include <string>
#include <utility>
#include <vector>

namespace {

struct RestoreCorners {
    ~RestoreCorners() { ui_apply_corners_pref("square"); }
};

std::vector<std::string> split_lines(const std::string& s) {
    std::vector<std::string> lines;
    std::istringstream in(s);
    std::string line;
    while (std::getline(in, line)) {
        lines.push_back(line);
    }
    return lines;
}

std::string row_at(const std::string& snapshot, int y) {
    const auto lines = split_lines(snapshot);
    if (y < 0 || y >= static_cast<int>(lines.size())) {
        return {};
    }
    return lines[static_cast<std::size_t>(y)];
}

std::string composer_top_border(tuinator::testing::AppDriver& driver, MessageComposer* mc) {
    const tuinator::Rect frame = mc->prompt_frame_bounds();
    return row_at(driver.snapshot_text(), frame.y);
}

bool rgb_eq(std::optional<tuinator::Rgb> a, tuinator::Rgb b) {
    return a.has_value() && a->r == b.r && a->g == b.g && a->b == b.b;
}

std::vector<std::optional<tuinator::Rgb>> agent_label_colors(const tuinator::MemoryTerminalBackend& backend,
                                                            int row_y, const std::string& name) {
    std::vector<std::optional<tuinator::Rgb>> colors;
    const auto& rows = backend.cells();
    if (row_y < 0 || row_y >= static_cast<int>(rows.size())) {
        return colors;
    }
    const auto& row = rows[static_cast<std::size_t>(row_y)];
    std::string text;
    text.reserve(row.size());
    for (const auto& cell : row) {
        text.push_back(cell.ch);
    }
    const auto at = text.find(name);
    if (at == std::string::npos) {
        return colors;
    }
    for (std::size_t i = 0; i < name.size(); ++i) {
        const std::size_t x = at + i;
        if (x >= row.size()) {
            break;
        }
        colors.push_back(row[x].style.foreground_rgb);
    }
    return colors;
}

bool all_rgb(const std::vector<std::optional<tuinator::Rgb>>& colors, tuinator::Rgb expected) {
    if (colors.empty()) {
        return false;
    }
    for (const auto& color : colors) {
        if (!rgb_eq(color, expected)) {
            return false;
        }
    }
    return true;
}

void restore_process_theme() {
    static tuinator::Application anchor(tuinator::MemoryTerminalBackend::create({1, 1}));
    ui_apply_stylesheet(anchor, "dark");
}

std::string chat_prompt_top_border(tuinator::Application& app) {
    tuinator::Widget* field =
        tuinator::testing::find_by_selector(*app.root(), taiji::ui::test_id::kComposerPromptInput);
    if (field == nullptr) {
        return {};
    }
    auto& memory = dynamic_cast<tuinator::MemoryTerminalBackend&>(app.backend());
    return row_at(memory.snapshot(), field->bounds().y);
}

} // namespace

TAIJI_TUI_TEST(composer_prompt_frame_paints_agent_name_on_top_left_border) {
    RestoreCorners restore_corners;
    ui_apply_corners_pref("rounded");
    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    mc->set_agent_label("Taiji");
    mc->text_input()->set_model_info("qwen3.8_27b", "Llama Local");
    bar->set_composer(std::move(composer));
    tuinator::testing::AppDriver driver({80, 12}, std::move(bar));
    driver.present();

    const std::string top = composer_top_border(driver, mc);
    TAIJI_TUI_CHECK(top.find("─ Taiji") != std::string::npos);
    TAIJI_TUI_CHECK(top.find("qwen3.8_27b") == std::string::npos);

    const auto lines = split_lines(driver.snapshot_text());
    const tuinator::Rect box = mc->text_input()->bounds();
    TAIJI_TUI_CHECK(static_cast<int>(lines.size()) > box.y + box.height - 2);
    const std::string& toolbar = lines[static_cast<std::size_t>(box.y + box.height - 2)];
    TAIJI_TUI_CHECK(toolbar.find("qwen3.8_27b") != std::string::npos);
}

TAIJI_TUI_TEST(composer_prompt_frame_paints_agent_name_with_square_corners) {
    RestoreCorners restore_corners;
    ui_apply_corners_pref("square");
    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    mc->set_agent_label("Museshi");
    bar->set_composer(std::move(composer));
    tuinator::testing::AppDriver driver({80, 12}, std::move(bar));
    driver.present();

    const std::string top = composer_top_border(driver, mc);
    TAIJI_TUI_CHECK(top.find("Museshi") != std::string::npos);
}

TAIJI_TUI_TEST(composer_prompt_frame_paints_a_different_agent_name) {
    RestoreCorners restore_corners;
    ui_apply_corners_pref("rounded");
    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    mc->set_agent_label("Researcher:1");
    bar->set_composer(std::move(composer));
    tuinator::testing::AppDriver driver({80, 12}, std::move(bar));
    driver.present();

    const std::string top = composer_top_border(driver, mc);
    TAIJI_TUI_CHECK(top.find("─ Researcher:1") != std::string::npos);
    TAIJI_TUI_CHECK(top.find("Taiji") == std::string::npos);
}

TAIJI_TUI_TEST(composer_prompt_frame_hides_agent_name_when_label_is_empty) {
    RestoreCorners restore_corners;
    ui_apply_corners_pref("rounded");
    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    mc->set_agent_label("");
    bar->set_composer(std::move(composer));
    tuinator::testing::AppDriver driver({80, 12}, std::move(bar));
    driver.present();

    const std::string top = composer_top_border(driver, mc);
    TAIJI_TUI_CHECK(top.find("Taiji") == std::string::npos);
    TAIJI_TUI_CHECK(top.find("Researcher") == std::string::npos);
}

TAIJI_TUI_TEST(composer_prompt_frame_truncates_overlong_agent_name) {
    RestoreCorners restore_corners;
    ui_apply_corners_pref("rounded");
    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    const std::string long_name = "VeryLongAgentNameThatCannotFitOnANarrowPromptFrame";
    mc->set_agent_label(long_name);
    bar->set_composer(std::move(composer));
    tuinator::testing::AppDriver driver({36, 12}, std::move(bar));
    driver.present();

    const std::string top = composer_top_border(driver, mc);
    TAIJI_TUI_CHECK(top.find(long_name) == std::string::npos);
    TAIJI_TUI_CHECK(top.find("VeryLong") != std::string::npos);
    TAIJI_TUI_CHECK(top.find("╮") != std::string::npos || top.find("┐") != std::string::npos);
}

TAIJI_TUI_TEST(composer_prompt_frame_keeps_recording_badge_instead_of_agent_name) {
    RestoreCorners restore_corners;
    ui_apply_corners_pref("rounded");
    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    mc->set_agent_label("Taiji");
    mc->text_input()->set_recording_state(true, false);
    mc->text_input()->set_recording_elapsed_seconds(15);
    bar->set_composer(std::move(composer));
    tuinator::testing::AppDriver driver({80, 12}, std::move(bar));
    driver.present();

    const std::string snap = driver.snapshot_text();
    TAIJI_TUI_CHECK(snap.find("● REC 0:15") != std::string::npos);
    const std::string top = composer_top_border(driver, mc);
    TAIJI_TUI_CHECK(top.find("Taiji") == std::string::npos);
}

TAIJI_TUI_TEST(chat_app_prompt_frame_shows_default_agent_name) {
    RestoreCorners restore_corners;
    ui_apply_corners_pref("rounded");
    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    app.present();

    const std::string top = chat_prompt_top_border(app);
    TAIJI_TUI_CHECK(top.find("─ Taiji") != std::string::npos);
}

TAIJI_TUI_TEST(chat_app_prompt_frame_shows_viewed_subagent_name) {
    RestoreCorners restore_corners;
    ui_apply_corners_pref("rounded");
    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    chat.apply_switched_session_settings_for_test(
        R"({"actor_state_summary":"Taiji","subagent_ids":["Researcher:1"],"subagents":[{"id":"Researcher:1","persona":"Researcher","parent_id":"Taiji","persistent":true,"interactive":true,"execution_mode":"async","context_mode":"clean","status":"idle"}]})");
    chat.set_agent_transcript_view_for_test(
        "Researcher:1",
        R"({"agent_id":"Researcher:1","interactive":true,"execution_mode":"async","context_mode":"clean","hidden_inherited_count":0,"messages":[{"role":"user","author":"You","content":"look"},{"role":"assistant","author":"Researcher:1","content":"looking"}]})");
    chat.open_agent_view_for_test("Researcher:1");
    app.present();

    TAIJI_TUI_CHECK(chat.viewed_agent_is_interactive());
    const std::string top = chat_prompt_top_border(app);
    TAIJI_TUI_CHECK(top.find("─ Researcher:1") != std::string::npos);

    chat.close_agent_view_for_test();
    app.present();
    const std::string restored = chat_prompt_top_border(app);
    TAIJI_TUI_CHECK(restored.find("─ Taiji") != std::string::npos);
    TAIJI_TUI_CHECK(restored.find("Researcher:1") == std::string::npos);
}

/// The prompt-frame agent name uses the active theme accent, matching other agent chrome.
TAIJI_TUI_TEST(composer_prompt_frame_agent_name_uses_theme_accent) {
    RestoreCorners restore_corners;
    ui_apply_corners_pref("rounded");
    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    mc->set_agent_label("Taiji");
    bar->set_composer(std::move(composer));
    tuinator::testing::AppDriver driver({80, 12}, std::move(bar));
    ui_apply_stylesheet(driver.app(), "dark");
    driver.present();

    const tuinator::Rect frame = mc->prompt_frame_bounds();
    const auto colors = agent_label_colors(driver.backend(), frame.y, "Taiji");
    const tuinator::Rgb accent = ui_accent();
    const tuinator::Rgb text = ui_text();
    restore_process_theme();

    TAIJI_TUI_CHECK(all_rgb(colors, accent));
    TAIJI_TUI_CHECK(!all_rgb(colors, text));
}

/// Switching themes recolors the prompt-frame agent name with that theme's accent.
TAIJI_TUI_TEST(composer_prompt_frame_agent_name_follows_nord_theme_accent) {
    RestoreCorners restore_corners;
    ui_apply_corners_pref("rounded");
    auto bar = std::make_unique<ChatInputBar>();
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    mc->set_agent_label("Researcher:1");
    bar->set_composer(std::move(composer));
    tuinator::testing::AppDriver driver({80, 12}, std::move(bar));
    ui_apply_stylesheet(driver.app(), "nord");
    driver.present();

    const tuinator::Rect frame = mc->prompt_frame_bounds();
    const auto colors = agent_label_colors(driver.backend(), frame.y, "Researcher:1");
    const tuinator::Rgb nord_accent = ui_accent();
    restore_process_theme();

    TAIJI_TUI_CHECK(all_rgb(colors, nord_accent));
}
