#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/core/application.hpp>
#include <tuinator/testing/app_driver.hpp>

#include "chat_input.hpp"
#include "support/test_harness.hpp"
#include "ui_theme.hpp"

#include <sstream>
#include <string>

namespace {

tuinator::TextInputOptions framed_prompt_options() {
    tuinator::TextInputOptions options;
    options.min_width = 40;
    options.placeholder = "Write a message...";
    options.chrome = tuinator::TextInputChrome::Framed;
    options.max_content_lines = 5;
    options.soft_wrap = true;
    options.content_pad_left = 1;
    options.content_pad_right = 6;
    options.prompt = "  ";
    return options;
}

struct PromptRows {
    bool saw_model = false;
    bool saw_placeholder = false;
    bool merged = false;
    bool bracket_placeholder = false;
};

PromptRows inspect_prompt(const std::string& screen, const std::string& model) {
    PromptRows rows;
    std::istringstream in(screen);
    std::string line;
    while (std::getline(in, line)) {
        const bool has_model = !model.empty() && line.find(model) != std::string::npos;
        const bool has_placeholder = line.find("Write a message") != std::string::npos;
        rows.saw_model = rows.saw_model || has_model;
        rows.saw_placeholder = rows.saw_placeholder || has_placeholder;
        rows.merged = rows.merged || (has_model && has_placeholder);
        if (has_placeholder && line.find('[') != std::string::npos) {
            rows.bracket_placeholder = true;
        }
    }
    return rows;
}

/// Replays the chat-app theme switch: stylesheet apply, then the border sync that
/// no-ops once the framed border style already matches.
void switch_theme(tuinator::testing::AppDriver& driver, ChatTextInput& input, const std::string& theme_id) {
    ui_apply_stylesheet(driver.app(), theme_id);
    input.sync_frame_border_style();
    driver.present();
}

/// ui_apply_stylesheet stores the app's stylesheet in process-global theme state.
/// Put that pointer back on an app that outlives this test so later cases can read it.
void restore_process_theme() {
    static tuinator::Application anchor(tuinator::MemoryTerminalBackend::create({1, 1}));
    ui_apply_stylesheet(anchor, "dark");
}

} // namespace

/// Theme apply must keep the model name on the frame border, not on the placeholder row.
TAIJI_TUI_TEST(theme_stylesheet_keeps_long_model_name_off_placeholder_row) {
    tuinator::Application bootstrap(tuinator::MemoryTerminalBackend::create({1, 1}));
    ui_apply_stylesheet(bootstrap, "dark");

    tuinator::Style field = ui_composer_input_style();
    auto owned = std::make_unique<ChatTextInput>(framed_prompt_options(), field, field);
    ChatTextInput* input = owned.get();
    input->set_model_info("gemma4_26b-128k-think", "llama Local");
    input->sync_frame_border_style();

    tuinator::testing::AppDriver driver({100, 10}, std::move(owned));
    switch_theme(driver, *input, "nord");
    const int prompt_height = input->preferred_size().height;
    const std::string model = input->model_label();
    const PromptRows rows = inspect_prompt(driver.snapshot_text(), "gemma4_26b-128k-think");
    restore_process_theme();

    TAIJI_TUI_CHECK(prompt_height >= 3);
    TAIJI_TUI_CHECK(model == "gemma4_26b-128k-think");
    TAIJI_TUI_CHECK(rows.saw_model);
    TAIJI_TUI_CHECK(rows.saw_placeholder);
    TAIJI_TUI_CHECK(!rows.merged);
    TAIJI_TUI_CHECK(!rows.bracket_placeholder);
}

/// A second model/provider pair stays split across border and placeholder after another theme.
TAIJI_TUI_TEST(theme_stylesheet_keeps_other_model_name_off_placeholder_row) {
    tuinator::Application bootstrap(tuinator::MemoryTerminalBackend::create({1, 1}));
    ui_apply_stylesheet(bootstrap, "dark");

    tuinator::Style field = ui_composer_input_style();
    auto owned = std::make_unique<ChatTextInput>(framed_prompt_options(), field, field);
    ChatTextInput* input = owned.get();
    input->set_model_info("qwen2.5-coder", "Ollama");
    input->sync_frame_border_style();

    tuinator::testing::AppDriver driver({90, 8}, std::move(owned));
    switch_theme(driver, *input, "high_contrast");
    const int prompt_height = input->preferred_size().height;
    const std::string provider = input->provider_label();
    const PromptRows rows = inspect_prompt(driver.snapshot_text(), "qwen2.5-coder");
    restore_process_theme();

    TAIJI_TUI_CHECK(prompt_height >= 3);
    TAIJI_TUI_CHECK(provider == "Ollama");
    TAIJI_TUI_CHECK(rows.saw_model);
    TAIJI_TUI_CHECK(rows.saw_placeholder);
    TAIJI_TUI_CHECK(!rows.merged);
    TAIJI_TUI_CHECK(!rows.bracket_placeholder);
}

/// Empty model chrome still stays a framed prompt; theme apply must not collapse it to [brackets].
TAIJI_TUI_TEST(theme_stylesheet_keeps_empty_model_prompt_framed) {
    tuinator::Application bootstrap(tuinator::MemoryTerminalBackend::create({1, 1}));
    ui_apply_stylesheet(bootstrap, "nord");

    tuinator::Style field = ui_composer_input_style();
    auto owned = std::make_unique<ChatTextInput>(framed_prompt_options(), field, field);
    ChatTextInput* input = owned.get();
    input->set_model_info("", "");
    input->sync_frame_border_style();

    tuinator::testing::AppDriver driver({80, 8}, std::move(owned));
    switch_theme(driver, *input, "dark");
    const int prompt_height = input->preferred_size().height;
    const PromptRows rows = inspect_prompt(driver.snapshot_text(), "");
    restore_process_theme();

    TAIJI_TUI_CHECK(prompt_height >= 3);
    TAIJI_TUI_CHECK(rows.saw_placeholder);
    TAIJI_TUI_CHECK(!rows.bracket_placeholder);
}
