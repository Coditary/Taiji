#include <tuinator/core/event.hpp>
#include <tuinator/render/text.hpp>
#include <tuinator/testing/app_driver.hpp>
#include <tuinator/testing/widget_query.hpp>
#include <tuinator/widgets/containers/scroll_view.hpp>
#include <tuinator/widgets/controls/text_input.hpp>
#include <cstdio>

#include "chat_app.hpp"
#include "chat_input.hpp"
#include "chat_message.hpp"
#include "message_composer.hpp"
#include "scenes/scenes.hpp"
#include "support/test_harness.hpp"
#include "thinking_indicator.hpp"
#include "ui_anim.hpp"
#include "ui_chat_column.hpp"
#include "ui_panel_box.hpp"
#include "ui_test_ids.hpp"
#include "ui_theme.hpp"
#include <libtaiji.h>
#include <chrono>
#include <cstdlib>
#include <filesystem>
#include <fstream>
#include <thread>

namespace {
bool rgb_eq(std::optional<tuinator::Rgb> a, tuinator::Rgb b) {
    return a.has_value() && a->r == b.r && a->g == b.g && a->b == b.b;
}
} // namespace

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
    TAIJI_TUI_CHECK(snap.find("1/6") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("▸ /compact") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("/skills") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("/decisions") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("/settings") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("[scope]") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("/new") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("[title]") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("/fork") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("[name]") != std::string::npos);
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
    const std::size_t new_col = col_of("Create a fresh session");
    const std::size_t fork_col = col_of("Branch from latest turn");
    TAIJI_TUI_CHECK(compact_col != std::string::npos);
    TAIJI_TUI_CHECK(compact_col == skills_col);
    TAIJI_TUI_CHECK(compact_col == decisions_col);
    TAIJI_TUI_CHECK(compact_col == settings_col);
    TAIJI_TUI_CHECK(compact_col == new_col);
    TAIJI_TUI_CHECK(compact_col == fork_col);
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
        TAIJI_TUI_CHECK(snap.find("1/6") != std::string::npos);
        TAIJI_TUI_CHECK(snap.find("/compact") != std::string::npos);
        TAIJI_TUI_CHECK(snap.find("/skills") != std::string::npos);
        TAIJI_TUI_CHECK(snap.find("/decisions") != std::string::npos);
        TAIJI_TUI_CHECK(snap.find("/settings") != std::string::npos);
        TAIJI_TUI_CHECK(snap.find("/new") != std::string::npos);
        TAIJI_TUI_CHECK(snap.find("/fork") != std::string::npos);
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

TAIJI_TUI_TEST(slash_picker_compact_shows_focus_arg) {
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
    TAIJI_TUI_CHECK(snap.find("/compact [focus]") != std::string::npos);
}

TAIJI_TUI_TEST(compact_divider_preserves_title_case_label) {
    auto msg = std::make_unique<ChatMessage>("Summary body", tuinator::Style{}, ChatMessage::Align::Left,
                                             ChatMessage::Variant::UserPrompt);
    msg->set_compact_summary(true);
    msg->set_author_label("✦ Compacted · msgs: 5.5k → 940 tok (-83%) · 3.8s");
    msg->set_wrap_width(60);
    msg->set_compact_expanded(true);
    tuinator::testing::AppDriver driver({64, 10}, std::move(msg));
    driver.present();

    const std::string snap = driver.snapshot_text();
    TAIJI_TUI_CHECK(snap.find("✦ Compacted · msgs: 5.5k → 940 tok (-83%) · 3.8s") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("Summary body") != std::string::npos);
}

TAIJI_TUI_TEST(compact_divider_collapses_summary_and_toggles_on_click_or_enter) {
    auto msg = std::make_unique<ChatMessage>("Secret summary line", tuinator::Style{}, ChatMessage::Align::Left,
                                             ChatMessage::Variant::UserPrompt);
    ChatMessage* raw = msg.get();
    raw->set_compact_summary(true);
    raw->set_author_label("✦ Compacted · msgs: 5.5k → 940 tok (-83%) · 3.8s");
    raw->set_wrap_width(60);

    bool toggled = false;
    raw->set_on_compact_toggle([&](bool expanded) { toggled = expanded; });

    tuinator::testing::AppDriver driver({64, 10}, std::move(msg));
    driver.present();

    TAIJI_TUI_CHECK(!raw->is_compact_expanded());
    TAIJI_TUI_CHECK(raw->preferred_size().height == 1);
    {
        const std::string collapsed = driver.snapshot_text();
        TAIJI_TUI_CHECK(collapsed.find("✦ Compacted · msgs: 5.5k → 940 tok (-83%) · 3.8s") != std::string::npos);
        TAIJI_TUI_CHECK(collapsed.find("Secret summary line") == std::string::npos);
    }

    // Click row 0 to expand.
    tuinator::MouseEvent press;
    press.action = tuinator::MouseAction::Press;
    press.button = tuinator::MouseButton::Left;
    press.position = {raw->bounds().x + 5, raw->bounds().y};
    TAIJI_TUI_CHECK(raw->handle_event(press));
    driver.step_frame();
    driver.present();
    TAIJI_TUI_CHECK(raw->is_compact_expanded());
    TAIJI_TUI_CHECK(toggled);
    TAIJI_TUI_CHECK(raw->preferred_size().height >= 3);
    {
        const std::string expanded = driver.snapshot_text();
        TAIJI_TUI_CHECK(expanded.find("Secret summary line") != std::string::npos);
    }

    // Press Enter to collapse back to 1 row.
    TAIJI_TUI_CHECK(raw->handle_event(enter_key()));
    driver.step_frame();
    driver.present();
    TAIJI_TUI_CHECK(!raw->is_compact_expanded());
    TAIJI_TUI_CHECK(raw->preferred_size().height == 1);
}

namespace {

class FullWidthHost : public tuinator::Widget {
  public:
    explicit FullWidthHost(std::unique_ptr<tuinator::Widget> child) : child_(std::move(child)) {
        attach_child_widget(child_.get());
    }
    bool wants_full_screen() const override { return true; }
    tuinator::Size preferred_size() const override {
        return bounds_.width > 0 && bounds_.height > 0 ? bounds_.size() : child_->preferred_size();
    }
    void layout(tuinator::Rect bounds) override {
        bounds_ = bounds;
        child_->layout(bounds);
    }
    void paint(tuinator::PaintContext& ctx) const override { child_->paint(ctx); }
    void for_each_descendant(const std::function<void(tuinator::Widget*)>& visitor) override {
        visitor(child_.get());
        child_->for_each_descendant(visitor);
    }
    void for_each_descendant(const std::function<void(const tuinator::Widget*)>& visitor) const override {
        const tuinator::Widget* c = child_.get();
        visitor(c);
        c->for_each_descendant(visitor);
    }

  private:
    std::unique_ptr<tuinator::Widget> child_;
};

} // namespace

TAIJI_TUI_TEST(compact_divider_dims_rule_and_matches_composer_column) {
    ui_apply_corners_pref("square");
    ui_set_chat_stream_max_cols(kChatStreamMaxCols);

    for (int term_w : {80, 100, 120, 140}) {
        ui_set_chat_stream_panel_width(term_w);
        auto col = std::make_unique<MainPanelVBox>(tuinator::BoxOptions{.gap = 0, .padding = 0});
        auto chat_log = std::make_unique<MainPanelVBox>(tuinator::BoxOptions{.gap = 0, .padding = 0});

        auto msg = std::make_unique<ChatMessage>("", tuinator::Style{}, ChatMessage::Align::Left,
                                                 ChatMessage::Variant::UserPrompt);
        msg->set_compact_summary(true);
        msg->set_author_label("✦ Compacted · msgs: 485 → 440 tok (-9%) · 11s");
        ChatMessage* msg_raw = msg.get();
        chat_log->add_child(std::move(msg));

        tuinator::ScrollViewOptions scroll_opts;
        scroll_opts.scrollbars = ui_chat_scrollbar_options();
        auto scroll = std::make_unique<tuinator::ScrollView>(std::move(chat_log), scroll_opts);
        tuinator::ScrollView* scroll_raw = scroll.get();
        scroll->set_flex(1);
        col->add_child(std::move(scroll));

        auto composer = taiji::ui::test_scenes::make_message_composer();
        MessageComposer* mc = composer.get();
        auto bar = std::make_unique<ChatInputBar>();
        bar->set_composer(std::move(composer));
        col->add_child(std::move(bar));

        auto root = std::make_unique<FullWidthHost>(std::move(col));
        tuinator::testing::AppDriver driver({term_w, 12}, std::move(root));
        ui_apply_stylesheet(driver.app(), "dark");
        scroll_raw->refresh_content();
        driver.step_frame();
        driver.present();

        const tuinator::Rect box = mc->text_input()->bounds();
        const int div_y = msg_raw->bounds().y;
        const auto& cells = driver.backend().cells();
        int first_dash = -1;
        int last_dash = -1;
        int label_x = -1;
        for (int x = 0; x < term_w; ++x) {
            const auto& cell = cells[static_cast<std::size_t>(div_y)][static_cast<std::size_t>(x)];
            if (cell.glyph == "─") {
                if (first_dash < 0) {
                    first_dash = x;
                }
                last_dash = x;
            } else if (cell.glyph == "✦") {
                label_x = x;
            }
        }
        if (first_dash != box.x || last_dash != box.x + box.width - 1 || label_x <= first_dash) {
            std::fprintf(stderr,
                         "term_w=%d div_y=%d msg=(%d,%d,%d,%d) box=(%d,%d,%d,%d) first_dash=%d last_dash=%d label_x=%d\n",
                         term_w, div_y, msg_raw->bounds().x, msg_raw->bounds().y, msg_raw->bounds().width,
                         msg_raw->bounds().height, box.x, box.y, box.width, box.height, first_dash, last_dash, label_x);
        }
        TAIJI_TUI_CHECK(first_dash == box.x);
        TAIJI_TUI_CHECK(last_dash == box.x + box.width - 1);
        TAIJI_TUI_CHECK(label_x > first_dash && label_x < last_dash);
        if (first_dash >= 0 && label_x >= 0) {
            const auto& rule_style = cells[static_cast<std::size_t>(div_y)][static_cast<std::size_t>(first_dash)].style;
            const auto& label_style = cells[static_cast<std::size_t>(div_y)][static_cast<std::size_t>(label_x)].style;
            TAIJI_TUI_CHECK(rule_style.dim);
            TAIJI_TUI_CHECK(!label_style.dim);
            TAIJI_TUI_CHECK(rule_style.foreground_rgb.has_value());
            TAIJI_TUI_CHECK(label_style.foreground_rgb.has_value());
            if (rule_style.foreground_rgb.has_value() && label_style.foreground_rgb.has_value()) {
                TAIJI_TUI_CHECK(*rule_style.foreground_rgb != *label_style.foreground_rgb);
                TAIJI_TUI_CHECK(*rule_style.foreground_rgb != ui_border_chrome());
            }
        }
    }
    ui_set_chat_stream_panel_width(0);
}

TAIJI_TUI_TEST(compact_divider_live_updates_elapsed_inside_scroll_view) {
    ui_apply_corners_pref("square");
    ui_set_chat_stream_max_cols(kChatStreamMaxCols);
    ui_set_chat_stream_panel_width(100);

    auto col = std::make_unique<MainPanelVBox>(tuinator::BoxOptions{.gap = 0, .padding = 0});
    auto chat_log = std::make_unique<MainPanelVBox>(tuinator::BoxOptions{.gap = 0, .padding = 0});
    auto msg = std::make_unique<ChatMessage>("", tuinator::Style{}, ChatMessage::Align::Left,
                                             ChatMessage::Variant::UserPrompt);
    ChatMessage* msg_raw = msg.get();
    msg_raw->set_compact_summary(true);
    msg_raw->set_author_label(ui_format_compacting_status(0, 0, "Compacting conversation..."));
    chat_log->add_child(std::move(msg));

    tuinator::ScrollViewOptions scroll_opts;
    scroll_opts.scrollbars = ui_chat_scrollbar_options();
    auto scroll = std::make_unique<tuinator::ScrollView>(std::move(chat_log), scroll_opts);
    tuinator::ScrollView* scroll_raw = scroll.get();
    scroll->set_flex(1);
    col->add_child(std::move(scroll));

    auto root = std::make_unique<FullWidthHost>(std::move(col));
    tuinator::testing::AppDriver driver({100, 10}, std::move(root));
    ui_apply_stylesheet(driver.app(), "dark");
    scroll_raw->refresh_content();
    driver.step_frame();
    driver.present();

    TAIJI_TUI_CHECK(driver.snapshot_text().find("0.0s") != std::string::npos);

    // Simulate tick_ui_animations() updating the label without calling refresh_content().
    msg_raw->set_author_label(ui_format_compacting_status(240, 2300, "Compacting conversation..."));
    driver.app().invalidate();
    driver.step_frame();
    driver.present();

    const std::string after = driver.snapshot_text();
    TAIJI_TUI_CHECK(after.find("2.3s") != std::string::npos);
    TAIJI_TUI_CHECK(after.find("0.0s") == std::string::npos);
    ui_set_chat_stream_panel_width(0);
}

TAIJI_TUI_TEST(compact_divider_live_updates_in_full_chat_app) {
    setenv("TAIJI_LOCAL", "1", 1);
    const std::filesystem::path xdg = std::filesystem::temp_directory_path() / "taiji-compact-live-xdg";
    std::filesystem::create_directories(xdg);
    char* prev_xdg = taiji_getenv(const_cast<char*>("XDG_CONFIG_HOME"));
    const std::string xdg_str = xdg.string();
    taiji_setenv(const_cast<char*>("XDG_CONFIG_HOME"), const_cast<char*>(xdg_str.c_str()));
    struct RestoreXdg {
        char* prev;
        std::filesystem::path dir;
        ~RestoreXdg() {
            taiji_setenv(const_cast<char*>("XDG_CONFIG_HOME"),
                         (prev != nullptr && prev[0] != '\0') ? prev : nullptr);
            std::free(prev);
            std::error_code ec;
            std::filesystem::remove_all(dir, ec);
        }
    } restore{prev_xdg, xdg};

    auto backend_ptr = tuinator::MemoryTerminalBackend::create({120, 36});
    auto* mem = backend_ptr.get();
    tuinator::Application app(std::move(backend_ptr));
    ChatApp chat(app);
    chat.set_root();
    chat.start_compact_placeholder_for_test(0);
    app.step_frame();
    app.present();

    auto dump = [&]() -> std::string {
        std::string out;
        for (const auto& row : mem->cells()) {
            for (const auto& c : row) {
                out += c.glyph.empty() ? " " : c.glyph;
            }
            out += '\n';
        }
        return out;
    };
    const std::string t0 = dump();
    TAIJI_TUI_CHECK(t0.find("0.0s") != std::string::npos);

    // Wait for the real set_interval(33ms) timer and render via step_frame() only (no present(), no manual poll_updates()).
    std::this_thread::sleep_for(std::chrono::milliseconds(160));
    app.step_frame();
    const std::string t_timer = dump();
    if (t_timer.find("0.1s") == std::string::npos && t_timer.find("0.2s") == std::string::npos) {
        std::fprintf(stderr, "compact live update via real timer + step_frame failed:\n%s\n", t_timer.c_str());
    }
    TAIJI_TUI_CHECK(t_timer.find("0.0s") == std::string::npos);

    chat.advance_compact_clock_for_test(1400);
    std::this_thread::sleep_for(std::chrono::milliseconds(40));
    app.step_frame();
    const std::string t1 = dump();
    if (t1.find("1.5s") == std::string::npos && t1.find("1.6s") == std::string::npos) {
        std::fprintf(stderr, "compact live update failed t1:\n%s\n", t1.c_str());
    }
    TAIJI_TUI_CHECK(t1.find("1.5s") != std::string::npos || t1.find("1.6s") != std::string::npos);
    TAIJI_TUI_CHECK(t1.find("0.0s") == std::string::npos);

    chat.advance_compact_clock_for_test(1200);
    std::this_thread::sleep_for(std::chrono::milliseconds(40));
    app.step_frame();
    const std::string t2 = dump();
    TAIJI_TUI_CHECK(t2.find("2.7s") != std::string::npos || t2.find("2.8s") != std::string::npos ||
                    t2.find("2.9s") != std::string::npos);
    TAIJI_TUI_CHECK(t2.find("1.5s") == std::string::npos && t2.find("1.6s") == std::string::npos);
}

TAIJI_TUI_TEST(compact_divider_renders_active_spinner_centered_in_place) {
    ui_apply_corners_pref("square");
    ui_set_chat_stream_max_cols(kChatStreamMaxCols);
    ui_set_chat_stream_panel_width(100);

    auto msg = std::make_unique<ChatMessage>("", tuinator::Style{}, ChatMessage::Align::Left,
                                             ChatMessage::Variant::UserPrompt);
    msg->set_compact_summary(true);
    msg->set_compact_meta(ChatMessage::CompactMeta{
        .active = true,
        .running = true,
        .phase_ms = 0,
        .elapsed_ms = 2000,
        .running_label = "Compacting conversation...",
    });
    tuinator::testing::AppDriver driver({100, 4}, std::move(msg));
    ui_apply_stylesheet(driver.app(), "dark");
    driver.present();

    const ChatStreamLayout expected = chat_stream_layout_in_widget(100);
    const auto& cells = driver.backend().cells();
    int first_dash = -1;
    int last_dash = -1;
    int spinner_x = -1;
    for (int x = 0; x < 100; ++x) {
        const auto& cell = cells[0][static_cast<std::size_t>(x)];
        if (cell.glyph == "─") {
            if (first_dash < 0) {
                first_dash = x;
            }
            last_dash = x;
        } else if (cell.glyph == "⠋") {
            spinner_x = x;
        }
    }
    TAIJI_TUI_CHECK(first_dash == expected.offset_x);
    TAIJI_TUI_CHECK(last_dash == expected.offset_x + expected.content_width - 1);
    TAIJI_TUI_CHECK(spinner_x > first_dash + 5);
    const std::string snap = driver.snapshot_text();
    TAIJI_TUI_CHECK(snap.find("Compacting conversation... · 2.0s") != std::string::npos);

    // Check active color hierarchy: dim rule, amber spinner, soft primary fg text, dim elapsed.
    TAIJI_TUI_CHECK(cells[0][static_cast<std::size_t>(first_dash)].style.dim);
    TAIJI_TUI_CHECK(rgb_eq(cells[0][static_cast<std::size_t>(spinner_x)].style.foreground_rgb, ui_status_warn()));
    TAIJI_TUI_CHECK(!cells[0][static_cast<std::size_t>(spinner_x)].style.dim);
    // "Compacting" starts at spinner_x + 2
    TAIJI_TUI_CHECK(!cells[0][static_cast<std::size_t>(spinner_x + 2)].style.dim);
    // Elapsed "2.0s" ends right before trailing space + right dashes
    int dot_x = -1;
    for (int x = spinner_x + 2; x < last_dash; ++x) {
        if (cells[0][static_cast<std::size_t>(x)].glyph == "·") {
            dot_x = x;
        }
    }
    TAIJI_TUI_CHECK(dot_x > spinner_x);
    TAIJI_TUI_CHECK(cells[0][static_cast<std::size_t>(dot_x)].style.dim);
    TAIJI_TUI_CHECK(cells[0][static_cast<std::size_t>(dot_x + 2)].style.dim);

    ui_set_chat_stream_panel_width(0);
}

TAIJI_TUI_TEST(compact_finished_divider_uses_savings_wording_and_theme_colors) {
    ui_apply_corners_pref("square");
    ui_set_chat_stream_max_cols(kChatStreamMaxCols);
    ui_set_chat_stream_panel_width(100);

    auto msg = std::make_unique<ChatMessage>("", tuinator::Style{}, ChatMessage::Align::Left,
                                             ChatMessage::Variant::UserPrompt);
    msg->set_compact_summary(true);
    msg->set_compact_meta({
        .active = true,
        .running = false,
        .tokens_before = 817,
        .tokens_after = 651,
        .duration_ms = 18000,
    });
    tuinator::testing::AppDriver driver({100, 4}, std::move(msg));
    ui_apply_stylesheet(driver.app(), "dark");
    driver.present();

    const std::string snap = driver.snapshot_text();
    TAIJI_TUI_CHECK(snap.find("✦ Compacted · saved 166 tok (-20%) · 18s") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("msgs:") == std::string::npos);

    const auto& cells = driver.backend().cells();
    int glyph_x = -1;
    int pct_x = -1;
    int dash_x = -1;
    for (int x = 0; x < 100; ++x) {
        const auto& cell = cells[0][static_cast<std::size_t>(x)];
        if (cell.glyph == "─" && dash_x < 0) {
            dash_x = x;
        } else if (cell.glyph == "✦") {
            glyph_x = x;
        } else if (cell.glyph == "(" && pct_x < 0) {
            pct_x = x;
        }
    }
    TAIJI_TUI_CHECK(dash_x >= 0 && cells[0][static_cast<std::size_t>(dash_x)].style.dim);
    TAIJI_TUI_CHECK(glyph_x >= 0 && rgb_eq(cells[0][static_cast<std::size_t>(glyph_x)].style.foreground_rgb, ui_accent()));
    TAIJI_TUI_CHECK(pct_x >= 0 && rgb_eq(cells[0][static_cast<std::size_t>(pct_x)].style.foreground_rgb, ui_status_ok()));
    TAIJI_TUI_CHECK(!cells[0][static_cast<std::size_t>(pct_x)].style.dim);

    // Zero savings renders (0%) in dim amber.
    auto zero_msg = std::make_unique<ChatMessage>("", tuinator::Style{}, ChatMessage::Align::Left,
                                                  ChatMessage::Variant::UserPrompt);
    zero_msg->set_compact_summary(true);
    zero_msg->set_compact_meta({
        .active = true,
        .running = false,
        .tokens_before = 500,
        .tokens_after = 500,
        .duration_ms = 2000,
    });
    tuinator::testing::AppDriver driver2({100, 4}, std::move(zero_msg));
    ui_apply_stylesheet(driver2.app(), "dark");
    driver2.present();
    TAIJI_TUI_CHECK(driver2.snapshot_text().find("✦ Compacted · saved 0 tok (0%) · 2.0s") != std::string::npos);
    const auto& cells2 = driver2.backend().cells();
    int zero_pct_x = -1;
    for (int x = 0; x < 100; ++x) {
        if (cells2[0][static_cast<std::size_t>(x)].glyph == "(") {
            zero_pct_x = x;
            break;
        }
    }
    TAIJI_TUI_CHECK(zero_pct_x >= 0);
    TAIJI_TUI_CHECK(rgb_eq(cells2[0][static_cast<std::size_t>(zero_pct_x)].style.foreground_rgb, ui_status_warn()));
    TAIJI_TUI_CHECK(cells2[0][static_cast<std::size_t>(zero_pct_x)].style.dim);

    ui_set_chat_stream_panel_width(0);
}

TAIJI_TUI_TEST(compact_live_divider_scoped_per_session_and_no_zombie_on_skip) {
    setenv("TAIJI_LOCAL", "1", 1);
    const std::filesystem::path xdg = std::filesystem::temp_directory_path() / "taiji-compact-scope-xdg";
    std::filesystem::create_directories(xdg);
    char* prev_xdg = taiji_getenv(const_cast<char*>("XDG_CONFIG_HOME"));
    const std::string xdg_str = xdg.string();
    taiji_setenv(const_cast<char*>("XDG_CONFIG_HOME"), const_cast<char*>(xdg_str.c_str()));
    struct RestoreXdg {
        char* prev;
        std::filesystem::path dir;
        ~RestoreXdg() {
            taiji_setenv(const_cast<char*>("XDG_CONFIG_HOME"),
                         (prev != nullptr && prev[0] != '\0') ? prev : nullptr);
            std::free(prev);
            std::error_code ec;
            std::filesystem::remove_all(dir, ec);
        }
    } restore{prev_xdg, xdg};

    auto backend_ptr = tuinator::MemoryTerminalBackend::create({120, 36});
    auto* mem = backend_ptr.get();
    tuinator::Application app(std::move(backend_ptr));
    ChatApp chat(app);
    chat.set_root();
    auto dump = [&]() -> std::string {
        std::string out;
        for (const auto& row : mem->cells()) {
            for (const auto& c : row) {
                out += c.glyph.empty() ? " " : c.glyph;
            }
            out += '\n';
        }
        return out;
    };

    // Start compacting in session A.
    chat.set_sidebar_session_for_test("sess-a", "Session A", false);
    chat.start_compact_placeholder_for_test(0);
    chat.advance_compact_clock_for_test(1200);
    chat.poll_updates();
    app.step_frame();
    app.present();
    const std::string in_a = dump();
    TAIJI_TUI_CHECK(in_a.find("Compacting conversation...") != std::string::npos);
    TAIJI_TUI_CHECK(in_a.find("1.2s") != std::string::npos);

    // Switch to session B — live divider MUST NOT bleed into session B!
    chat.set_sidebar_session_for_test("sess-b", "Session B", false);
    chat.poll_updates();
    app.step_frame();
    app.present();
    const std::string in_b = dump();
    TAIJI_TUI_CHECK(in_b.find("Compacting conversation...") == std::string::npos);

    // Switch back to session A — live divider reappears with accurate elapsed time.
    chat.set_sidebar_session_for_test("sess-a", "Session A", false);
    chat.advance_compact_clock_for_test(1100);
    chat.poll_updates();
    app.step_frame();
    app.present();
    const std::string back_in_a = dump();
    TAIJI_TUI_CHECK(back_in_a.find("Compacting conversation...") != std::string::npos);
    TAIJI_TUI_CHECK(back_in_a.find("2.3s") != std::string::npos);

    // Emit compact.skipped for session A — live divider vanishes (no zombie 0.0s row) and notice shows.
    chat.apply_agent_event_for_test(
        R"({"type":"compact.skipped","session_id":"sess-a","text":"nothing new to compact","data":{"status":"skipped","reason":"nothing new to compact"}})");
    chat.poll_updates();
    app.step_frame();
    app.present();
    const std::string after_skip = dump();
    TAIJI_TUI_CHECK(after_skip.find("Compacting conversation...") == std::string::npos);
    TAIJI_TUI_CHECK(after_skip.find("Nothing new to compact") != std::string::npos);
}

TAIJI_TUI_TEST(compact_live_divider_has_one_line_gap_below_previous_turn) {
    setenv("TAIJI_LOCAL", "1", 1);
    const std::filesystem::path xdg = std::filesystem::temp_directory_path() / "taiji-compact-gap-xdg";
    const std::filesystem::path work = std::filesystem::temp_directory_path() / "taiji-compact-gap-work";
    std::filesystem::create_directories(xdg);
    std::filesystem::create_directories(work);
    const std::filesystem::path prev_cwd = std::filesystem::current_path();
    std::filesystem::current_path(work);
    char* prev_xdg = taiji_getenv(const_cast<char*>("XDG_CONFIG_HOME"));
    const std::string xdg_str = xdg.string();
    taiji_setenv(const_cast<char*>("XDG_CONFIG_HOME"), const_cast<char*>(xdg_str.c_str()));
    struct RestoreXdg {
        char* prev;
        std::filesystem::path cwd;
        std::filesystem::path dir;
        std::filesystem::path wdir;
        ~RestoreXdg() {
            std::error_code ec;
            std::filesystem::current_path(cwd, ec);
            taiji_setenv(const_cast<char*>("XDG_CONFIG_HOME"),
                         (prev != nullptr && prev[0] != '\0') ? prev : nullptr);
            std::free(prev);
            std::filesystem::remove_all(dir, ec);
            std::filesystem::remove_all(wdir, ec);
        }
    } restore{prev_xdg, prev_cwd, xdg, work};

    auto backend_ptr = tuinator::MemoryTerminalBackend::create({120, 36});
    auto* mem = backend_ptr.get();
    tuinator::Application app(std::move(backend_ptr));
    ChatApp chat(app);
    chat.set_root();
    chat.set_sidebar_session_for_test("sess-gap", "Gap Test", false);
    chat.append_local_reply_for_test("Hello", "World reply");
    chat.start_compact_placeholder_for_test(0);
    app.step_frame();
    app.present();

    int reply_y = -1;
    int divider_y = -1;
    const auto& cells = mem->cells();
    for (int y = 0; y < static_cast<int>(cells.size()); ++y) {
        std::string line;
        for (const auto& c : cells[static_cast<std::size_t>(y)]) {
            line += c.glyph.empty() ? " " : c.glyph;
        }
        if (line.find("World reply") != std::string::npos) {
            reply_y = y;
        }
        if (line.find("Compacting conversation...") != std::string::npos) {
            divider_y = y;
        }
    }
    TAIJI_TUI_CHECK(reply_y >= 0);
    TAIJI_TUI_CHECK(divider_y >= 0);
    // Live compact divider sits 1 row below chat_log_ bottom (matching a 1-line gap while running).
    TAIJI_TUI_CHECK(chat.chat_scroll_content_gap_for_test() == 1);
    TAIJI_TUI_CHECK(chat.compact_live_divider_y_for_test() == chat.chat_log_bottom_y_for_test() + 1);
    TAIJI_TUI_CHECK(divider_y > reply_y + 1);

    // After compaction settles, the extra scroll gap collapses back to 0.
    chat.apply_agent_event_for_test(
        R"({"type":"compact.skipped","session_id":"sess-gap","text":"nothing new to compact","data":{"status":"skipped","reason":"nothing new to compact"}})");
    chat.poll_updates();
    app.step_frame();
    app.present();
    TAIJI_TUI_CHECK(!chat.is_compact_live_divider_visible_for_test());
    TAIJI_TUI_CHECK(chat.chat_scroll_content_gap_for_test() == 0);
}

TAIJI_TUI_TEST(compact_command_queues_while_busy_and_blocks_pump_while_compacting) {
    setenv("TAIJI_LOCAL", "1", 1);
    const std::filesystem::path xdg = std::filesystem::temp_directory_path() / "taiji-compact-queue-xdg";
    const std::filesystem::path work = std::filesystem::temp_directory_path() / "taiji-compact-queue-work";
    std::filesystem::create_directories(xdg);
    std::filesystem::create_directories(work);
    const std::filesystem::path prev_cwd = std::filesystem::current_path();
    std::filesystem::current_path(work);
    char* prev_xdg = taiji_getenv(const_cast<char*>("XDG_CONFIG_HOME"));
    const std::string xdg_str = xdg.string();
    taiji_setenv(const_cast<char*>("XDG_CONFIG_HOME"), const_cast<char*>(xdg_str.c_str()));
    struct RestoreXdg {
        char* prev;
        std::filesystem::path cwd;
        std::filesystem::path dir;
        std::filesystem::path wdir;
        ~RestoreXdg() {
            std::error_code ec;
            std::filesystem::current_path(cwd, ec);
            taiji_setenv(const_cast<char*>("XDG_CONFIG_HOME"),
                         (prev != nullptr && prev[0] != '\0') ? prev : nullptr);
            std::free(prev);
            std::filesystem::remove_all(dir, ec);
            std::filesystem::remove_all(wdir, ec);
        }
    } restore{prev_xdg, prev_cwd, xdg, work};

    auto backend_ptr = tuinator::MemoryTerminalBackend::create({120, 36});
    tuinator::Application app(std::move(backend_ptr));
    ChatApp chat(app);
    chat.set_root();
    chat.set_sidebar_session_for_test("sess-q", "Queue Test", false);

    // Wait briefly for bootstrap handle so submit_message() doesn't bail on taiji_handle_ == 0.
    for (int i = 0; i < 60; ++i) {
        chat.poll_updates();
        std::this_thread::sleep_for(std::chrono::milliseconds(25));
    }
    chat.set_runtime_ready_for_test(true);

    // Case 1: worker is busy — /compact and follow-up messages queue in FIFO order instead of being dropped.
    chat.set_worker_busy_for_test(true);
    chat.submit_message_for_test("/compact keep paths");
    chat.submit_message_for_test("follow up message");
    auto q = chat.queued_items_for_test();
    TAIJI_TUI_CHECK(q.size() == 2);
    if (q.size() == 2) {
        TAIJI_TUI_CHECK(q[0] == "/compact keep paths");
        TAIJI_TUI_CHECK(q[1] == "follow up message");
    }

    // Case 2: while compacting, pump_worker must NOT start the queued prompt concurrently.
    chat.set_worker_busy_for_test(false);
    chat.start_compact_placeholder_for_test(0);
    chat.pump_worker_for_test();
    auto q_during_compact = chat.queued_items_for_test();
    TAIJI_TUI_CHECK(q_during_compact.size() == 2);
    TAIJI_TUI_CHECK(chat.is_compact_live_divider_visible_for_test());

    // Submitting another /compact while compacting also queues behind existing items.
    chat.submit_message_for_test("/compact second");
    auto q_after_second = chat.queued_items_for_test();
    TAIJI_TUI_CHECK(q_after_second.size() == 3);
    if (q_after_second.size() == 3) {
        TAIJI_TUI_CHECK(q_after_second[2] == "/compact second");
    }
}

TAIJI_TUI_TEST(compact_elapsed_duration_formats_smoothly) {
    TAIJI_TUI_CHECK(ui_format_elapsed_compact(0) == "0.0s");
    TAIJI_TUI_CHECK(ui_format_elapsed_compact(1240) == "1.2s");
    TAIJI_TUI_CHECK(ui_format_elapsed_compact(12400) == "12s");
    TAIJI_TUI_CHECK(ui_format_elapsed_compact(65000) == "1m 05s");
}

TAIJI_TUI_TEST(compact_status_line_animates_spinner_and_elapsed) {
    const std::string frame_a = ui_format_compacting_status(0, 1200, "Compacting conversation...");
    const std::string frame_b = ui_format_compacting_status(160, 1200, "Compacting conversation...");
    TAIJI_TUI_CHECK(frame_a != frame_b);
    TAIJI_TUI_CHECK(frame_a.find("Compacting conversation...") != std::string::npos);
    TAIJI_TUI_CHECK(frame_a.find("1.2s") != std::string::npos);
    TAIJI_TUI_CHECK(frame_b.find("1.2s") != std::string::npos);

    auto indicator = std::make_unique<ThinkingIndicator>(tuinator::Style{}, tuinator::Style{});
    indicator->set_active(true);
    indicator->set_label("Compacting conversation... · 2.4s");
    tuinator::testing::AppDriver driver({60, 3}, std::move(indicator));
    driver.present();
    const std::string snap = driver.snapshot_text();
    TAIJI_TUI_CHECK(snap.find("Compacting conversation... · 2.4s") != std::string::npos);
}

TAIJI_TUI_TEST(slash_picker_narrows_to_new_and_closes_on_space) {
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    std::string submitted;
    mc->set_on_submit([&](const std::string& text) { submitted = text; });
    auto bar = std::make_unique<ChatInputBar>();
    bar->set_composer(std::move(composer));
    tuinator::testing::AppDriver driver({80, 24}, std::move(bar));
    driver.present();

    set_prompt_and_notify(driver, mc, "/n");
    TAIJI_TUI_CHECK(mc->is_slash_picker_open());
    const std::string snap = driver.snapshot_text();
    TAIJI_TUI_CHECK(snap.find("1/1") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("▸ /new") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("[title]") != std::string::npos);

    // Free-text argument `/new fix-oom` closes the picker (no Stage 2 enum).
    set_prompt_and_notify(driver, mc, "/new fix-oom");
    TAIJI_TUI_CHECK(!mc->is_slash_picker_open());

    // Enter on `/new` submits `/new`.
    set_prompt_and_notify(driver, mc, "/new");
    TAIJI_TUI_CHECK(mc->is_slash_picker_open());
    TAIJI_TUI_CHECK(mc->route_slash_picker_key(enter_key()));
    TAIJI_TUI_CHECK(!mc->is_slash_picker_open());
    TAIJI_TUI_CHECK(submitted == "/new");
}

TAIJI_TUI_TEST(new_command_creates_fresh_session_with_optional_title) {
    setenv("TAIJI_LOCAL", "1", 1);
    const std::filesystem::path xdg = std::filesystem::temp_directory_path() / "taiji-new-cmd-xdg";
    const std::filesystem::path work = std::filesystem::temp_directory_path() / "taiji-new-cmd-work";
    std::filesystem::create_directories(xdg);
    std::filesystem::create_directories(work);
    const std::filesystem::path prev_cwd = std::filesystem::current_path();
    std::filesystem::current_path(work);
    char* prev_xdg = taiji_getenv(const_cast<char*>("XDG_CONFIG_HOME"));
    const std::string xdg_str = xdg.string();
    taiji_setenv(const_cast<char*>("XDG_CONFIG_HOME"), const_cast<char*>(xdg_str.c_str()));
    struct RestoreXdg {
        char* prev;
        std::filesystem::path cwd;
        std::filesystem::path dir;
        std::filesystem::path wdir;
        ~RestoreXdg() {
            std::error_code ec;
            std::filesystem::current_path(cwd, ec);
            taiji_setenv(const_cast<char*>("XDG_CONFIG_HOME"),
                         (prev != nullptr && prev[0] != '\0') ? prev : nullptr);
            std::free(prev);
            std::filesystem::remove_all(dir, ec);
            std::filesystem::remove_all(wdir, ec);
        }
    } restore{prev_xdg, prev_cwd, xdg, work};

    auto backend_ptr = tuinator::MemoryTerminalBackend::create({120, 36});
    tuinator::MemoryTerminalBackend* backend = backend_ptr.get();
    tuinator::Application app(std::move(backend_ptr));
    ChatApp chat(app);
    chat.set_root();

    for (int i = 0; i < 60; ++i) {
        chat.poll_updates();
        std::this_thread::sleep_for(std::chrono::milliseconds(25));
    }
    chat.set_runtime_ready_for_test(true);

    // Put some queued work + local turn on the current session, then run `/new`.
    chat.set_worker_busy_for_test(true);
    chat.submit_message_for_test("old queued message");
    TAIJI_TUI_CHECK(chat.queued_items_for_test().size() == 1);
    chat.set_worker_busy_for_test(false);
    chat.append_local_reply_for_test("hello", "world");

    chat.submit_message_for_test("/new");
    TAIJI_TUI_CHECK(chat.queued_items_for_test().empty());

    // Now run `/new fix-oom` and verify header + sidebar display `fix-oom`
    // and that typing draft text does NOT clobber the explicit title.
    chat.submit_message_for_test("/new fix-oom");
    auto dump_screen = [&]() {
        app.step_frame();
        std::string out;
        for (const auto& row : backend->cells()) {
            for (const auto& cell : row) {
                out += cell.glyph.empty() ? " " : cell.glyph;
            }
            out.push_back('\n');
        }
        return out;
    };
    const std::string screen = dump_screen();
    TAIJI_TUI_CHECK(screen.find("fix-oom") != std::string::npos);
    TAIJI_TUI_CHECK(screen.find("/new fix-oom") == std::string::npos);

    // Simulate user typing into the composer on the newly named draft session.
    tuinator::Widget* root_widget = app.root();
    TAIJI_TUI_CHECK(root_widget != nullptr);
    tuinator::Widget* field = root_widget != nullptr
        ? tuinator::testing::find_by_selector(*root_widget, taiji::ui::test_id::kComposerPromptInput)
        : nullptr;
    auto* input = dynamic_cast<tuinator::TextInput*>(field);
    TAIJI_TUI_CHECK(input != nullptr);
    if (input != nullptr) {
        tuinator::KeyPress kp;
        kp.character = 'x';
        input->handle_event(kp);
        chat.poll_updates();
    }
    const std::string after_typing = dump_screen();
    TAIJI_TUI_CHECK(after_typing.find("fix-oom") != std::string::npos);
}

TAIJI_TUI_TEST(slash_picker_narrows_to_fork_and_closes_on_space) {
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    std::string submitted;
    mc->set_on_submit([&](const std::string& text) { submitted = text; });
    auto bar = std::make_unique<ChatInputBar>();
    bar->set_composer(std::move(composer));
    tuinator::testing::AppDriver driver({80, 24}, std::move(bar));
    driver.present();

    set_prompt_and_notify(driver, mc, "/f");
    TAIJI_TUI_CHECK(mc->is_slash_picker_open());
    const std::string snap = driver.snapshot_text();
    TAIJI_TUI_CHECK(snap.find("1/1") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("▸ /fork") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("[name]") != std::string::npos);

    // Free-text argument `/fork risky-idea` closes the picker (no Stage 2 enum).
    set_prompt_and_notify(driver, mc, "/fork risky-idea");
    TAIJI_TUI_CHECK(!mc->is_slash_picker_open());

    // Enter on `/fork` submits `/fork`.
    set_prompt_and_notify(driver, mc, "/fork");
    TAIJI_TUI_CHECK(mc->is_slash_picker_open());
    TAIJI_TUI_CHECK(mc->route_slash_picker_key(enter_key()));
    TAIJI_TUI_CHECK(!mc->is_slash_picker_open());
    TAIJI_TUI_CHECK(submitted == "/fork");
}

TAIJI_TUI_TEST(fork_command_branches_latest_turn_with_optional_name) {
    setenv("TAIJI_LOCAL", "1", 1);
    const std::filesystem::path xdg = std::filesystem::temp_directory_path() / "taiji-fork-cmd-xdg";
    const std::filesystem::path work = std::filesystem::temp_directory_path() / "taiji-fork-cmd-work";
    std::filesystem::remove_all(xdg);
    std::filesystem::remove_all(work);
    std::filesystem::create_directories(xdg);
    std::filesystem::create_directories(work);
    const std::filesystem::path prev_cwd = std::filesystem::current_path();
    std::filesystem::current_path(work);
    char* prev_xdg = taiji_getenv(const_cast<char*>("XDG_CONFIG_HOME"));
    const std::string xdg_str = xdg.string();
    taiji_setenv(const_cast<char*>("XDG_CONFIG_HOME"), const_cast<char*>(xdg_str.c_str()));
    struct RestoreXdg {
        char* prev;
        std::filesystem::path cwd;
        std::filesystem::path dir;
        std::filesystem::path wdir;
        ~RestoreXdg() {
            std::error_code ec;
            std::filesystem::current_path(cwd, ec);
            taiji_setenv(const_cast<char*>("XDG_CONFIG_HOME"),
                         (prev != nullptr && prev[0] != '\0') ? prev : nullptr);
            std::free(prev);
            std::filesystem::remove_all(dir, ec);
            std::filesystem::remove_all(wdir, ec);
        }
    } restore{prev_xdg, prev_cwd, xdg, work};

    const std::filesystem::path seed_dir = work / ".taiji" / "sessions" / "seed-session";
    std::filesystem::create_directories(seed_dir);
    {
        std::ofstream out(seed_dir / "state.json");
        out << R"({"id":"seed-session","name":"main-thread","name_manual":true,"created_at":"2026-01-01T00:00:00Z","provider":"p","goal":"tui-chat","messages":[{"role":"user","content":"first question"},{"role":"assistant","content":"first answer"},{"role":"user","content":"second question"},{"role":"assistant","content":"second answer"}]})";
    }

    auto backend_ptr = tuinator::MemoryTerminalBackend::create({120, 36});
    tuinator::MemoryTerminalBackend* backend = backend_ptr.get();
    tuinator::Application app(std::move(backend_ptr));
    ChatApp chat(app);
    chat.set_root();

    for (int i = 0; i < 60; ++i) {
        chat.poll_updates();
        std::this_thread::sleep_for(std::chrono::milliseconds(25));
    }
    chat.set_runtime_ready_for_test(true);

    auto dump_screen = [&]() {
        app.step_frame();
        std::string out;
        for (const auto& row : backend->cells()) {
            for (const auto& cell : row) {
                out += cell.glyph.empty() ? " " : cell.glyph;
            }
            out.push_back('\n');
        }
        return out;
    };

    // Empty session: `/fork` reports no turns to branch and keeps session id unchanged.
    const std::string empty_id = chat.current_session_id_for_test();
    chat.submit_message_for_test("/fork");
    TAIJI_TUI_CHECK(chat.current_session_id_for_test() == empty_id);
    const std::string empty_screen = dump_screen();
    TAIJI_TUI_CHECK(empty_screen.find("session has no turns to branch") != std::string::npos);

    // Switch into seeded session with 2 turns.
    chat.switch_to_session_for_test(work.string(), "seed-session");
    TAIJI_TUI_CHECK(chat.current_session_id_for_test() == "seed-session");

    // Busy session: `/fork` must not branch while worker is running.
    chat.set_worker_busy_for_test(true);
    chat.submit_message_for_test("/fork busy-fork");
    TAIJI_TUI_CHECK(chat.current_session_id_for_test() == "seed-session");
    chat.set_worker_busy_for_test(false);

    // Run `/fork risky-idea` — creates a new session copied from the latest turn with name `risky-idea`.
    chat.submit_message_for_test("/fork risky-idea");
    const std::string forked_id = chat.current_session_id_for_test();
    TAIJI_TUI_CHECK(!forked_id.empty());
    TAIJI_TUI_CHECK(forked_id != "seed-session");

    const std::string forked_screen = dump_screen();
    TAIJI_TUI_CHECK(forked_screen.find("risky-idea") != std::string::npos);
    TAIJI_TUI_CHECK(forked_screen.find("second answer") != std::string::npos);
    TAIJI_TUI_CHECK(forked_screen.find("/fork risky-idea") == std::string::npos);

    auto read_file_str = [](const std::filesystem::path& p) {
        std::ifstream in(p);
        return std::string(std::istreambuf_iterator<char>(in), std::istreambuf_iterator<char>());
    };
    const std::string src_json = read_file_str(seed_dir / "state.json");
    TAIJI_TUI_CHECK(src_json.find("\"name\": \"main-thread\"") != std::string::npos ||
                    src_json.find("\"name\":\"main-thread\"") != std::string::npos);
    const std::string forked_json =
        read_file_str(work / ".taiji" / "sessions" / forked_id / "state.json");
    TAIJI_TUI_CHECK(forked_json.find("\"name\": \"risky-idea\"") != std::string::npos ||
                    forked_json.find("\"name\":\"risky-idea\"") != std::string::npos);
    TAIJI_TUI_CHECK(forked_json.find("first question") != std::string::npos);
    TAIJI_TUI_CHECK(forked_json.find("second answer") != std::string::npos);

    // Run bare `/fork` — creates another branch session using default `<name> (branch)` naming.
    chat.submit_message_for_test("/fork");
    const std::string second_fork_id = chat.current_session_id_for_test();
    TAIJI_TUI_CHECK(!second_fork_id.empty());
    TAIJI_TUI_CHECK(second_fork_id != forked_id);
    TAIJI_TUI_CHECK(second_fork_id != "seed-session");
    const std::string second_fork_json =
        read_file_str(work / ".taiji" / "sessions" / second_fork_id / "state.json");
    TAIJI_TUI_CHECK(second_fork_json.find("risky-idea (branch)") != std::string::npos);
}
