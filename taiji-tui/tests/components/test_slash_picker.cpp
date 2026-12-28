#include <tuinator/core/event.hpp>
#include <tuinator/render/text.hpp>
#include <tuinator/testing/app_driver.hpp>
#include <tuinator/testing/widget_query.hpp>
#include <tuinator/widgets/controls/text_input.hpp>

#include "chat_input.hpp"
#include "message_composer.hpp"
#include "scenes/scenes.hpp"
#include "support/test_harness.hpp"
#include "ui_test_ids.hpp"
#include "ui_theme.hpp"

namespace {

tuinator::KeyPress escape_key() {
    tuinator::KeyPress key;
    key.key = tuinator::Key::Escape;
    return key;
}

tuinator::KeyPress enter_key() {
    tuinator::KeyPress key;
    key.key = tuinator::Key::Enter;
    return key;
}

tuinator::KeyPress tab_key() {
    tuinator::KeyPress key;
    key.key = tuinator::Key::Tab;
    return key;
}

tuinator::KeyPress down_key() {
    tuinator::KeyPress key;
    key.key = tuinator::Key::Down;
    return key;
}

void set_prompt_and_notify(tuinator::testing::AppDriver& driver, MessageComposer* mc, const std::string& text) {
    tuinator::Widget* field =
        tuinator::testing::find_by_selector(driver.root(), taiji::ui::test_id::kComposerPromptInput);
    auto* input = dynamic_cast<tuinator::TextInput*>(field);
    TAIJI_TUI_CHECK(input != nullptr);
    input->set_value(text);
    mc->notify_input_changed(text);
    driver.present();
}

} // namespace

TAIJI_TUI_TEST(slash_picker_opens_on_leading_slash_and_renders_commands) {
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    auto bar = std::make_unique<ChatInputBar>();
    bar->set_composer(std::move(composer));
    tuinator::testing::AppDriver driver({80, 24}, std::move(bar));
    driver.present();

    TAIJI_TUI_CHECK(!mc->is_slash_picker_open());

    set_prompt_and_notify(driver, mc, "/");
    driver.step_frame();
    driver.present();

    TAIJI_TUI_CHECK(mc->is_slash_picker_open());
    const std::string snap = driver.snapshot_text();
    TAIJI_TUI_CHECK(snap.find("Commands") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("1/4") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("▸ /compact") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("/skills") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("/decisions") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("/settings") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("[scope]") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("built-in") != std::string::npos);
    // Consolidated list: no duplicate /prefs or space-containing settings commands.
    TAIJI_TUI_CHECK(snap.find("/prefs") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("/project settings") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("/chat settings") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("/admin") == std::string::npos);
    // No em-dash separator and no redundant footer hints inside the popup.
    TAIJI_TUI_CHECK(snap.find("—") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("↑↓ navigate") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("Tab autocomplete") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("Enter run") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("Esc close") == std::string::npos);
}

TAIJI_TUI_TEST(slash_picker_filters_with_prompt_and_submits_on_enter) {
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    std::string submitted;
    mc->set_on_submit([&](const std::string& text) { submitted = text; });
    tuinator::testing::AppDriver driver({80, 24}, std::move(composer));
    driver.present();

    set_prompt_and_notify(driver, mc, "/dec");

    TAIJI_TUI_CHECK(mc->is_slash_picker_open());
    TAIJI_TUI_CHECK(mc->route_slash_picker_key(enter_key()));
    TAIJI_TUI_CHECK(!mc->is_slash_picker_open());
    TAIJI_TUI_CHECK(submitted == "/decisions");
}

TAIJI_TUI_TEST(slash_picker_tab_completes_without_submitting) {
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    std::string submitted;
    mc->set_on_submit([&](const std::string& text) { submitted = text; });
    tuinator::testing::AppDriver driver({80, 24}, std::move(composer));
    driver.present();

    set_prompt_and_notify(driver, mc, "/comp");

    TAIJI_TUI_CHECK(mc->is_slash_picker_open());
    TAIJI_TUI_CHECK(mc->route_slash_picker_key(tab_key()));
    TAIJI_TUI_CHECK(!mc->is_slash_picker_open());
    TAIJI_TUI_CHECK(submitted.empty());

    tuinator::Widget* field =
        tuinator::testing::find_by_selector(driver.root(), taiji::ui::test_id::kComposerPromptInput);
    auto* input = dynamic_cast<tuinator::TextInput*>(field);
    TAIJI_TUI_CHECK(input != nullptr);
    TAIJI_TUI_CHECK(input->value() == "/compact");
}

TAIJI_TUI_TEST(slash_picker_escape_closes_and_keeps_text) {
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    tuinator::testing::AppDriver driver({80, 24}, std::move(composer));
    driver.present();

    set_prompt_and_notify(driver, mc, "/sk");

    TAIJI_TUI_CHECK(mc->is_slash_picker_open());
    TAIJI_TUI_CHECK(mc->route_slash_picker_key(escape_key()));
    TAIJI_TUI_CHECK(!mc->is_slash_picker_open());

    tuinator::Widget* field =
        tuinator::testing::find_by_selector(driver.root(), taiji::ui::test_id::kComposerPromptInput);
    auto* input = dynamic_cast<tuinator::TextInput*>(field);
    TAIJI_TUI_CHECK(input != nullptr);
    TAIJI_TUI_CHECK(input->value() == "/sk");
}

TAIJI_TUI_TEST(slash_picker_down_and_enter_selects_second_command) {
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    std::string submitted;
    mc->set_on_submit([&](const std::string& text) { submitted = text; });
    tuinator::testing::AppDriver driver({80, 24}, std::move(composer));
    driver.present();

    set_prompt_and_notify(driver, mc, "/");

    TAIJI_TUI_CHECK(mc->is_slash_picker_open());
    TAIJI_TUI_CHECK(mc->route_slash_picker_key(down_key()));
    TAIJI_TUI_CHECK(mc->route_slash_picker_key(enter_key()));
    TAIJI_TUI_CHECK(submitted == "/skills");
}

TAIJI_TUI_TEST(slash_picker_closes_when_slash_removed) {
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    tuinator::testing::AppDriver driver({80, 24}, std::move(composer));
    driver.present();

    set_prompt_and_notify(driver, mc, "/");
    TAIJI_TUI_CHECK(mc->is_slash_picker_open());

    set_prompt_and_notify(driver, mc, "hello");
    TAIJI_TUI_CHECK(!mc->is_slash_picker_open());
}

TAIJI_TUI_TEST(slash_picker_matches_prompt_width_and_uses_main_bg) {
    ui_apply_corners_pref("rounded");
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    auto bar = std::make_unique<ChatInputBar>();
    bar->set_composer(std::move(composer));
    tuinator::testing::AppDriver driver({80, 24}, std::move(bar));
    ui_apply_stylesheet(driver.app(), "dark");
    driver.present();

    set_prompt_and_notify(driver, mc, "/");
    driver.step_frame();
    driver.present();

    TAIJI_TUI_CHECK(mc->is_slash_picker_open());
    const tuinator::Rect box = mc->text_input()->bounds();
    const auto& cells = driver.backend().cells();
    // Picker has 4 command rows + 1 divider + 1 footer + 2 borders = 8 rows.
    int picker_top_y = -1;
    for (int y = box.y - 1; y >= 0; --y) {
        if (cells[static_cast<std::size_t>(y)][static_cast<std::size_t>(box.x)].glyph == "╭") {
            picker_top_y = y;
            break;
        }
    }
    TAIJI_TUI_CHECK(picker_top_y >= 0);
    if (picker_top_y >= 0) {
        const auto& left_corner = cells[static_cast<std::size_t>(picker_top_y)][static_cast<std::size_t>(box.x)];
        const auto& right_corner =
            cells[static_cast<std::size_t>(picker_top_y)][static_cast<std::size_t>(box.x + box.width - 1)];
        TAIJI_TUI_CHECK(left_corner.glyph == "╭");
        TAIJI_TUI_CHECK(right_corner.glyph == "╮");
        TAIJI_TUI_CHECK(left_corner.style.background_rgb == ui_main_bg());
        TAIJI_TUI_CHECK(right_corner.style.background_rgb == ui_main_bg());
    }
}

TAIJI_TUI_TEST(slash_picker_aligns_descriptions_to_fixed_column) {
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    auto bar = std::make_unique<ChatInputBar>();
    bar->set_composer(std::move(composer));
    tuinator::testing::AppDriver driver({80, 24}, std::move(bar));
    driver.present();

    set_prompt_and_notify(driver, mc, "/");
    driver.step_frame();
    driver.present();

    const std::string snap = driver.snapshot_text();
    auto col_of = [&](const char* needle) -> std::size_t {
        std::size_t pos = 0;
        while (pos < snap.size()) {
            const std::size_t nl = snap.find('\n', pos);
            const std::string line =
                snap.substr(pos, nl == std::string::npos ? snap.size() - pos : nl - pos);
            const std::size_t found = line.find(needle);
            if (found != std::string::npos) {
                return static_cast<std::size_t>(tuinator::text_display_width(line.substr(0, found)));
            }
            if (nl == std::string::npos) {
                break;
            }
            pos = nl + 1;
        }
        return std::string::npos;
    };
    const std::size_t compact_col = col_of("Summarize older turns");
    const std::size_t skills_col = col_of("List or run loaded skills");
    const std::size_t decisions_col = col_of("Switch or inspect decision");
    const std::size_t settings_col = col_of("Personal, project, chat");
    TAIJI_TUI_CHECK(compact_col != std::string::npos);
    TAIJI_TUI_CHECK(compact_col == skills_col);
    TAIJI_TUI_CHECK(compact_col == decisions_col);
    TAIJI_TUI_CHECK(compact_col == settings_col);
}

TAIJI_TUI_TEST(slash_picker_stage1_tab_on_settings_enters_stage2_scope_picker) {
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    auto bar = std::make_unique<ChatInputBar>();
    bar->set_composer(std::move(composer));
    tuinator::testing::AppDriver driver({80, 24}, std::move(bar));
    driver.present();

    set_prompt_and_notify(driver, mc, "/set");
    TAIJI_TUI_CHECK(mc->is_slash_picker_open());
    TAIJI_TUI_CHECK(mc->route_slash_picker_key(tab_key()));
    driver.step_frame();
    driver.present();

    TAIJI_TUI_CHECK(mc->is_slash_picker_open());
    TAIJI_TUI_CHECK(mc->text_input()->value() == "/settings ");
    const std::string snap = driver.snapshot_text();
    TAIJI_TUI_CHECK(snap.find("/settings › scope") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("1/4") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("personal") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("project") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("chat") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("admin") != std::string::npos);
}

TAIJI_TUI_TEST(slash_picker_stage2_filters_and_submits_subcommand) {
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    std::string submitted;
    mc->set_on_submit([&](const std::string& text) { submitted = text; });
    tuinator::testing::AppDriver driver({80, 24}, std::move(composer));
    driver.present();

    set_prompt_and_notify(driver, mc, "/settings proj");
    TAIJI_TUI_CHECK(mc->is_slash_picker_open());
    TAIJI_TUI_CHECK(mc->route_slash_picker_key(enter_key()));
    TAIJI_TUI_CHECK(!mc->is_slash_picker_open());
    TAIJI_TUI_CHECK(submitted == "/settings project");
}

TAIJI_TUI_TEST(slash_picker_narrows_with_prefix_priority_on_s) {
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    auto bar = std::make_unique<ChatInputBar>();
    bar->set_composer(std::move(composer));
    tuinator::testing::AppDriver driver({80, 24}, std::move(bar));
    driver.present();

    set_prompt_and_notify(driver, mc, "/");
    driver.step_frame();
    driver.present();
    {
        const std::string snap = driver.snapshot_text();
        TAIJI_TUI_CHECK(snap.find("1/4") != std::string::npos);
        TAIJI_TUI_CHECK(snap.find("/compact") != std::string::npos);
        TAIJI_TUI_CHECK(snap.find("/skills") != std::string::npos);
        TAIJI_TUI_CHECK(snap.find("/decisions") != std::string::npos);
        TAIJI_TUI_CHECK(snap.find("/settings") != std::string::npos);
    }

    set_prompt_and_notify(driver, mc, "/s");
    driver.step_frame();
    driver.present();
    {
        const std::string snap = driver.snapshot_text();
        TAIJI_TUI_CHECK(snap.find("1/2") != std::string::npos);
        TAIJI_TUI_CHECK(snap.find("1/8") == std::string::npos);
        TAIJI_TUI_CHECK(snap.find("/skills") != std::string::npos);
        TAIJI_TUI_CHECK(snap.find("/settings") != std::string::npos);
        // Must not pull in /compact ("Summarize") or /decisions ("s" in middle).
        TAIJI_TUI_CHECK(snap.find("/compact") == std::string::npos);
        TAIJI_TUI_CHECK(snap.find("/decisions") == std::string::npos);
        // Must not expand with flat subcommand rows.
        TAIJI_TUI_CHECK(snap.find("subcommand") == std::string::npos);
        TAIJI_TUI_CHECK(snap.find("/settings personal") == std::string::npos);
        TAIJI_TUI_CHECK(snap.find("/settings project") == std::string::npos);
        TAIJI_TUI_CHECK(snap.find("/settings chat") == std::string::npos);
        TAIJI_TUI_CHECK(snap.find("/settings admin") == std::string::npos);
    }

    set_prompt_and_notify(driver, mc, "/se");
    driver.step_frame();
    driver.present();
    {
        const std::string snap = driver.snapshot_text();
        TAIJI_TUI_CHECK(snap.find("1/1") != std::string::npos);
        TAIJI_TUI_CHECK(snap.find("/settings") != std::string::npos);
        TAIJI_TUI_CHECK(snap.find("/skills") == std::string::npos);
        TAIJI_TUI_CHECK(snap.find("subcommand") == std::string::npos);
    }

    set_prompt_and_notify(driver, mc, "/sk");
    driver.step_frame();
    driver.present();
    {
        const std::string snap = driver.snapshot_text();
        TAIJI_TUI_CHECK(snap.find("1/1") != std::string::npos);
        TAIJI_TUI_CHECK(snap.find("/skills") != std::string::npos);
        TAIJI_TUI_CHECK(snap.find("/settings") == std::string::npos);
    }
}

TAIJI_TUI_TEST(slash_picker_never_shows_flat_subcommands_in_root_list) {
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    auto bar = std::make_unique<ChatInputBar>();
    bar->set_composer(std::move(composer));
    tuinator::testing::AppDriver driver({80, 24}, std::move(bar));
    driver.present();

    for (const char* query : {"/", "/s", "/se", "/admin", "/proj"}) {
        set_prompt_and_notify(driver, mc, query);
        driver.step_frame();
        driver.present();
        const std::string snap = driver.snapshot_text();
        TAIJI_TUI_CHECK(snap.find("subcommand") == std::string::npos);
        TAIJI_TUI_CHECK(snap.find("/settings personal") == std::string::npos);
        TAIJI_TUI_CHECK(snap.find("/settings project") == std::string::npos);
        TAIJI_TUI_CHECK(snap.find("/settings chat") == std::string::npos);
        TAIJI_TUI_CHECK(snap.find("/settings admin") == std::string::npos);
    }
}

TAIJI_TUI_TEST(slash_picker_stage2_prefix_prioritizes_option_names) {
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    auto bar = std::make_unique<ChatInputBar>();
    bar->set_composer(std::move(composer));
    tuinator::testing::AppDriver driver({80, 24}, std::move(bar));
    driver.present();

    set_prompt_and_notify(driver, mc, "/settings ");
    driver.step_frame();
    driver.present();
    TAIJI_TUI_CHECK(driver.snapshot_text().find("1/4") != std::string::npos);

    set_prompt_and_notify(driver, mc, "/settings p");
    driver.step_frame();
    driver.present();
    {
        const std::string snap = driver.snapshot_text();
        TAIJI_TUI_CHECK(snap.find("1/2") != std::string::npos);
        TAIJI_TUI_CHECK(snap.find("personal") != std::string::npos);
        TAIJI_TUI_CHECK(snap.find("project") != std::string::npos);
        TAIJI_TUI_CHECK(snap.find("chat") == std::string::npos);
        TAIJI_TUI_CHECK(snap.find("admin") == std::string::npos);
    }

    set_prompt_and_notify(driver, mc, "/settings pr");
    driver.step_frame();
    driver.present();
    {
        const std::string snap = driver.snapshot_text();
        TAIJI_TUI_CHECK(snap.find("1/1") != std::string::npos);
        TAIJI_TUI_CHECK(snap.find("project") != std::string::npos);
        TAIJI_TUI_CHECK(snap.find("personal") == std::string::npos);
    }
}

TAIJI_TUI_TEST(slash_picker_drill_down_and_back_stays_clean) {
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    auto bar = std::make_unique<ChatInputBar>();
    bar->set_composer(std::move(composer));
    tuinator::testing::AppDriver driver({80, 24}, std::move(bar));
    driver.present();

    set_prompt_and_notify(driver, mc, "/set");
    TAIJI_TUI_CHECK(mc->route_slash_picker_key(tab_key()));
    driver.step_frame();
    driver.present();
    TAIJI_TUI_CHECK(mc->text_input()->value() == "/settings ");
    TAIJI_TUI_CHECK(driver.snapshot_text().find("/settings › scope") != std::string::npos);
    TAIJI_TUI_CHECK(driver.snapshot_text().find("1/4") != std::string::npos);

    set_prompt_and_notify(driver, mc, "/settings");
    driver.step_frame();
    driver.present();
    const std::string snap = driver.snapshot_text();
    TAIJI_TUI_CHECK(snap.find("Commands") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("1/1") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("/settings") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("subcommand") == std::string::npos);
}

TAIJI_TUI_TEST(slash_picker_closes_for_unknown_command_arguments) {
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    tuinator::testing::AppDriver driver({80, 24}, std::move(composer));
    driver.present();

    set_prompt_and_notify(driver, mc, "/compact");
    TAIJI_TUI_CHECK(mc->is_slash_picker_open());

    set_prompt_and_notify(driver, mc, "/compact extra");
    TAIJI_TUI_CHECK(!mc->is_slash_picker_open());
}

TAIJI_TUI_TEST(slash_picker_hidden_prefs_alias_matches_settings) {
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    std::string submitted;
    mc->set_on_submit([&](const std::string& text) { submitted = text; });
    tuinator::testing::AppDriver driver({80, 24}, std::move(composer));
    driver.present();

    set_prompt_and_notify(driver, mc, "/prefs");
    TAIJI_TUI_CHECK(mc->is_slash_picker_open());
    TAIJI_TUI_CHECK(mc->route_slash_picker_key(enter_key()));
    TAIJI_TUI_CHECK(submitted == "/settings");
}

TAIJI_TUI_TEST(model_and_theme_pickers_use_main_bg) {
    ui_apply_corners_pref("rounded");
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    auto bar = std::make_unique<ChatInputBar>();
    bar->set_composer(std::move(composer));
    tuinator::testing::AppDriver driver({80, 24}, std::move(bar));
    ui_apply_stylesheet(driver.app(), "dark");
    driver.present();

    auto find_picker_top_y = [&](const tuinator::Rect& box) {
        const auto& cells = driver.backend().cells();
        for (int y = std::min(box.y - 1, static_cast<int>(cells.size()) - 1); y >= 0; --y) {
            if (box.x >= 0 && box.x < static_cast<int>(cells[static_cast<std::size_t>(y)].size()) &&
                cells[static_cast<std::size_t>(y)][static_cast<std::size_t>(box.x)].glyph == "╭") {
                return y;
            }
        }
        return -1;
    };

    ComposerFuzzyPickerItem alpha;
    alpha.id = "alpha";
    alpha.label = "Alpha";
    alpha.line = "Alpha";
    ComposerFuzzyPickerItem beta;
    beta.id = "beta";
    beta.label = "Beta";
    beta.line = "Beta";
    mc->open_model_picker({alpha, beta}, "alpha");
    driver.step_frame();
    driver.present();

    const tuinator::Rect box = mc->text_input()->bounds();
    const int model_top_y = find_picker_top_y(box);
    TAIJI_TUI_CHECK(model_top_y >= 0);
    if (model_top_y >= 0) {
        const auto& cells = driver.backend().cells();
        const auto& model_corner = cells[static_cast<std::size_t>(model_top_y)][static_cast<std::size_t>(box.x)];
        TAIJI_TUI_CHECK(model_corner.style.background_rgb == ui_main_bg());
    }

    mc->close_model_picker(false);
    mc->open_theme_picker("dark");
    driver.step_frame();
    driver.present();

    const tuinator::Rect tbox = mc->text_input()->bounds();
    const int theme_top_y = find_picker_top_y(tbox);
    TAIJI_TUI_CHECK(theme_top_y >= 0);
    if (theme_top_y >= 0) {
        const auto& cells = driver.backend().cells();
        const auto& theme_corner = cells[static_cast<std::size_t>(theme_top_y)][static_cast<std::size_t>(tbox.x)];
        TAIJI_TUI_CHECK(theme_corner.style.background_rgb == ui_main_bg());
    }
}
