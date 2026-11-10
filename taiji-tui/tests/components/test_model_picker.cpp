#include <tuinator/core/event.hpp>
#include <tuinator/testing/app_driver.hpp>
#include <tuinator/testing/widget_query.hpp>
#include <tuinator/widgets/controls/text_input.hpp>

#include "message_composer.hpp"
#include "scenes/scenes.hpp"
#include "support/test_harness.hpp"
#include "ui_test_ids.hpp"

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

tuinator::KeyPress down_key() {
    tuinator::KeyPress key;
    key.key = tuinator::Key::Down;
    return key;
}

std::vector<ComposerFuzzyPickerItem> sample_models() {
    ComposerFuzzyPickerItem alpha;
    alpha.id = "alpha-model";
    alpha.label = "Alpha";
    alpha.line = "Alpha";
    ComposerFuzzyPickerItem beta;
    beta.id = "beta-coder";
    beta.label = "Beta Coder";
    beta.line = "Beta Coder";
    return {alpha, beta};
}

} // namespace

TAIJI_TUI_TEST(model_picker_lists_only_supplied_models_and_filters) {
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    tuinator::testing::AppDriver driver({80, 24}, std::move(composer));
    driver.present();

    driver.type_into(taiji::ui::test_id::kComposerPromptInput, "draft");
    mc->open_model_picker(sample_models(), "beta-coder");
    driver.present();

    TAIJI_TUI_CHECK(mc->is_model_picker_open());
    tuinator::Widget* field =
        tuinator::testing::find_by_selector(driver.root(), taiji::ui::test_id::kComposerPromptInput);
    auto* input = dynamic_cast<tuinator::TextInput*>(field);
    TAIJI_TUI_CHECK(input != nullptr);
    TAIJI_TUI_CHECK(input->value().empty());

    std::string picked;
    mc->set_on_model_picked([&](const std::string& id) { picked = id; });
    input->set_value("Beta");
    mc->notify_input_changed(input->value());
    driver.present();
    TAIJI_TUI_CHECK(mc->route_model_picker_key(enter_key()));
    TAIJI_TUI_CHECK(picked == "beta-coder");
}

TAIJI_TUI_TEST(model_picker_letter_filters_without_clicking_the_prompt) {
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    std::string picked;
    mc->set_on_model_picked([&](const std::string& id) { picked = id; });
    tuinator::testing::AppDriver driver({80, 24}, std::move(composer));
    driver.present();

    mc->open_model_picker(sample_models(), "alpha-model");
    driver.present();
    tuinator::KeyPress letter;
    letter.character = 'B';
    TAIJI_TUI_CHECK(mc->insert_picker_query_key(letter));
    tuinator::Widget* field =
        tuinator::testing::find_by_selector(driver.root(), taiji::ui::test_id::kComposerPromptInput);
    auto* input = dynamic_cast<tuinator::TextInput*>(field);
    TAIJI_TUI_CHECK(input != nullptr);
    TAIJI_TUI_CHECK(input->value() == "B");
    TAIJI_TUI_CHECK(mc->route_model_picker_key(enter_key()));
    TAIJI_TUI_CHECK(picked == "beta-coder");
}

TAIJI_TUI_TEST(model_picker_sorts_labels_alphabetically_and_returns_that_id) {
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    std::string picked;
    mc->set_on_model_picked([&](const std::string& id) { picked = id; });
    tuinator::testing::AppDriver driver({80, 24}, std::move(composer));
    driver.present();

    ComposerFuzzyPickerItem zebra;
    zebra.id = "id-zebra";
    zebra.label = "Zebra";
    zebra.line = "Zebra";
    ComposerFuzzyPickerItem alpha;
    alpha.id = "id-alpha";
    alpha.label = "Alpha";
    alpha.line = "Alpha";
    mc->open_model_picker({zebra, alpha}, "");
    driver.present();
    TAIJI_TUI_CHECK(mc->route_model_picker_key(enter_key()));
    TAIJI_TUI_CHECK(picked == "id-alpha");
}

TAIJI_TUI_TEST(model_picker_enter_commits_selection_and_esc_restores_draft) {
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    std::string picked;
    mc->set_on_model_picked([&](const std::string& id) { picked = id; });
    tuinator::testing::AppDriver driver({80, 24}, std::move(composer));
    driver.present();
    driver.type_into(taiji::ui::test_id::kComposerPromptInput, "keep-me");
    mc->open_model_picker(sample_models(), "alpha-model");
    driver.present();

    TAIJI_TUI_CHECK(mc->route_model_picker_key(down_key()));
    TAIJI_TUI_CHECK(mc->route_model_picker_key(enter_key()));
    driver.present();
    TAIJI_TUI_CHECK(!mc->is_model_picker_open());
    TAIJI_TUI_CHECK(picked == "beta-coder");

    mc->open_model_picker(sample_models(), "alpha-model");
    driver.present();
    TAIJI_TUI_CHECK(mc->route_model_picker_key(escape_key()));
    driver.present();
    tuinator::Widget* field =
        tuinator::testing::find_by_selector(driver.root(), taiji::ui::test_id::kComposerPromptInput);
    auto* input = dynamic_cast<tuinator::TextInput*>(field);
    TAIJI_TUI_CHECK(input != nullptr);
    TAIJI_TUI_CHECK(input->value() == "keep-me");
    TAIJI_TUI_CHECK(picked == "beta-coder");
}

TAIJI_TUI_TEST(model_picker_empty_catalog_shows_no_matches_and_enter_does_not_commit) {
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    int commits = 0;
    mc->set_on_model_picked([&](const std::string&) { commits += 1; });
    tuinator::testing::AppDriver driver({80, 24}, std::move(composer));
    driver.present();
    mc->open_model_picker({}, "");
    driver.present();
    TAIJI_TUI_CHECK(mc->is_model_picker_open());
    TAIJI_TUI_CHECK(mc->route_model_picker_key(enter_key()));
    TAIJI_TUI_CHECK(!mc->is_model_picker_open());
    TAIJI_TUI_CHECK(commits == 0);
}
