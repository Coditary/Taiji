#include <cstdlib>
#include <filesystem>
#include <string>

#include <libtaiji.h>
#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/core/application.hpp>
#include <tuinator/core/event.hpp>
#include <tuinator/testing/cell_styles.hpp>
#include <tuinator/testing/widget_query.hpp>

#include "chat_app.hpp"
#include "chat_input.hpp"
#include "support/test_harness.hpp"
#include "ui_test_ids.hpp"

TAIJI_TUI_TEST(theme_preview_keeps_the_chat_layout_when_only_the_theme_changes) {
    SettingsModal::Draft applied;
    SettingsModal::Draft next = applied;
    next.ui_theme = "nord";
    TAIJI_TUI_CHECK(!SettingsModal::preview_needs_chat_layout(applied, next));
    next.chat_width = "80";
    TAIJI_TUI_CHECK(SettingsModal::preview_needs_chat_layout(applied, next));
    next = applied;
    next.ui_locale = "de";
    TAIJI_TUI_CHECK(SettingsModal::preview_needs_chat_layout(applied, next));
}

namespace {

tuinator::KeyPress ctrl_t_key() {
    tuinator::KeyPress key;
    key.ctrl = true;
    key.character = 't';
    return key;
}

tuinator::KeyPress enter_key() {
    tuinator::KeyPress key;
    key.key = tuinator::Key::Enter;
    return key;
}

tuinator::KeyPress down_key() {
    tuinator::KeyPress key;
    key.key = tuinator::Key::Down;
    return key;
}

int painted_prompt_cells(const tuinator::MemoryTerminalBackend& memory, const tuinator::Widget& prompt) {
    return tuinator::testing::analyze_region(memory, prompt.bounds()).cells_sampled;
}

} // namespace

/// Full ChatApp: after theme pick, painted prompt width must match baseline without waiting for poll_updates.
TAIJI_TUI_TEST(theme_picker_ctrl_t_enter_keeps_prompt_in_full_chat_app) {
    setenv("TAIJI_LOCAL", "1", 1);
    // Keep RegisterProject off the user's real ~/.config/taiji/projects.json.
    // Go reads its own environment copy, so C setenv is not enough.
    char* previous_xdg = taiji_getenv(const_cast<char*>("XDG_CONFIG_HOME"));
    const std::filesystem::path xdg = std::filesystem::temp_directory_path() / "taiji-theme-picker-xdg";
    std::filesystem::create_directories(xdg);
    const std::string xdg_text = xdg.string();
    taiji_setenv(const_cast<char*>("XDG_CONFIG_HOME"), const_cast<char*>(xdg_text.c_str()));
    struct RestoreXdg {
        char* previous;
        std::filesystem::path dir;
        ~RestoreXdg() {
            if (previous != nullptr && previous[0] != '\0') {
                taiji_setenv(const_cast<char*>("XDG_CONFIG_HOME"), previous);
            } else {
                taiji_setenv(const_cast<char*>("XDG_CONFIG_HOME"), nullptr);
            }
            std::free(previous);
            std::error_code ec;
            std::filesystem::remove_all(dir, ec);
        }
    } restore{previous_xdg, xdg};

    tuinator::Application app(tuinator::MemoryTerminalBackend::create({120, 36}));
    ChatApp chat(app);
    chat.set_root();

    for (int i = 0; i < 400; ++i) {
        chat.poll_updates();
        app.step_frame();
    }

    tuinator::Widget* root = app.root();
    TAIJI_TUI_CHECK(root != nullptr);
    tuinator::Widget* prompt =
        tuinator::testing::find_by_selector(*root, taiji::ui::test_id::kComposerPromptInput);
    TAIJI_TUI_CHECK(prompt != nullptr);
    auto* chat_input = dynamic_cast<ChatTextInput*>(prompt);
    TAIJI_TUI_CHECK(chat_input != nullptr);
    chat_input->set_model_info("gemma4_26b-128k-nothink", "Llama Local");

    auto* memory = dynamic_cast<tuinator::MemoryTerminalBackend*>(&app.backend());
    TAIJI_TUI_CHECK(memory != nullptr);

    app.focus_widget(prompt);
    app.present();

    const int baseline_cells = painted_prompt_cells(*memory, *prompt);
    const int baseline_width = prompt->bounds().width;
    const int baseline_height = prompt->bounds().height;
    const std::string baseline_model = chat_input->model_label();
    const std::string baseline_placeholder = chat_input->placeholder();
    TAIJI_TUI_CHECK(baseline_width >= 40);
    TAIJI_TUI_CHECK(baseline_height >= 3);
    TAIJI_TUI_CHECK(baseline_cells >= 36);
    TAIJI_TUI_CHECK(baseline_model == "gemma4_26b-128k-nothink");
    TAIJI_TUI_CHECK(baseline_placeholder.find("Write a message") != std::string::npos);

    app.dispatch_event(ctrl_t_key());
    app.present();

    // The theme list opens above the prompt. The prompt itself keeps its frame,
    // model border, and placeholder — it does not collapse or turn into a filter field.
    TAIJI_TUI_CHECK(painted_prompt_cells(*memory, *prompt) == baseline_cells);
    TAIJI_TUI_CHECK(prompt->bounds().width == baseline_width);
    TAIJI_TUI_CHECK(prompt->bounds().height == baseline_height);
    TAIJI_TUI_CHECK(chat_input->model_label() == baseline_model);
    TAIJI_TUI_CHECK(chat_input->placeholder() == baseline_placeholder);

    app.dispatch_event(down_key());
    app.present();

    TAIJI_TUI_CHECK(painted_prompt_cells(*memory, *prompt) == baseline_cells);

    app.dispatch_event(enter_key());
    // No poll_updates here — reproduces the real key handler path (immediate repaint).
    app.present();

    TAIJI_TUI_CHECK(prompt->bounds().width == baseline_width);
    TAIJI_TUI_CHECK(prompt->bounds().height == baseline_height);
    TAIJI_TUI_CHECK(painted_prompt_cells(*memory, *prompt) == baseline_cells);
    TAIJI_TUI_CHECK(chat_input->placeholder() == baseline_placeholder);
    const std::string screen = memory->snapshot();
    const std::size_t prompt_row = screen.rfind("Write a message");
    TAIJI_TUI_CHECK(prompt_row != std::string::npos);
    if (prompt_row != std::string::npos) {
        const std::string row = screen.substr(prompt_row, 140);
        TAIJI_TUI_CHECK(row.find('[') == std::string::npos);
        TAIJI_TUI_CHECK(row.find("…-") == std::string::npos);
        TAIJI_TUI_CHECK(row.find("...-") == std::string::npos);
    }

}
