#include <tuinator/core/event.hpp>
#include <tuinator/testing/app_driver.hpp>
#include <tuinator/testing/widget_query.hpp>
#include <tuinator/widgets/controls/text_input.hpp>

#include "chat_input.hpp"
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

tuinator::KeyPress ctrl_m_key(char letter) {
    tuinator::KeyPress key;
    key.ctrl = true;
    key.character = letter;
    return key;
}

tuinator::KeyPress plain_m_key() {
    tuinator::KeyPress key;
    key.character = 'm';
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

ChatTextInput* composer_input(tuinator::testing::AppDriver& driver) {
    tuinator::Widget* field =
        tuinator::testing::find_by_selector(driver.root(), taiji::ui::test_id::kComposerPromptInput);
    return dynamic_cast<ChatTextInput*>(field);
}

TAIJI_TUI_TEST(model_picker_commit_shows_chosen_model_not_the_first) {
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    tuinator::testing::AppDriver driver({80, 24}, std::move(composer));
    driver.present();

    ChatTextInput* input = composer_input(driver);
    TAIJI_TUI_CHECK(input != nullptr);
    input->set_model_info("Alpha", "Llama Local");

    mc->open_model_picker(sample_models(), "alpha-model");
    driver.present();
    TAIJI_TUI_CHECK(mc->route_model_picker_key(down_key()));
    TAIJI_TUI_CHECK(mc->route_model_picker_key(enter_key()));
    driver.present();

    input = composer_input(driver);
    TAIJI_TUI_CHECK(input != nullptr);
    TAIJI_TUI_CHECK(input->model_label() == "Beta Coder");
    TAIJI_TUI_CHECK(input->provider_label() == "Llama Local");
}

TAIJI_TUI_TEST(model_picker_commit_shows_a_different_later_model) {
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    tuinator::testing::AppDriver driver({80, 24}, std::move(composer));
    driver.present();

    ChatTextInput* input = composer_input(driver);
    TAIJI_TUI_CHECK(input != nullptr);
    input->set_model_info("Alpha", "Ollama");

    ComposerFuzzyPickerItem mid;
    mid.id = "mid-model";
    mid.label = "Mid Model";
    mid.line = "Mid Model";
    ComposerFuzzyPickerItem zeta;
    zeta.id = "zeta-model";
    zeta.label = "Zeta";
    zeta.line = "Zeta";
    std::vector<ComposerFuzzyPickerItem> models = sample_models();
    models.push_back(std::move(mid));
    models.push_back(std::move(zeta));
    mc->open_model_picker(std::move(models), "alpha-model");
    driver.present();
    TAIJI_TUI_CHECK(mc->route_model_picker_key(down_key()));
    TAIJI_TUI_CHECK(mc->route_model_picker_key(down_key()));
    TAIJI_TUI_CHECK(mc->route_model_picker_key(down_key()));
    TAIJI_TUI_CHECK(mc->route_model_picker_key(enter_key()));
    driver.present();

    input = composer_input(driver);
    TAIJI_TUI_CHECK(input != nullptr);
    TAIJI_TUI_CHECK(input->model_label() == "Zeta");
    TAIJI_TUI_CHECK(input->provider_label() == "Ollama");
}

TAIJI_TUI_TEST(model_picker_escape_keeps_the_model_that_was_already_shown) {
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    tuinator::testing::AppDriver driver({80, 24}, std::move(composer));
    driver.present();

    ChatTextInput* input = composer_input(driver);
    TAIJI_TUI_CHECK(input != nullptr);
    input->set_model_info("Alpha", "Llama Local");

    mc->open_model_picker(sample_models(), "alpha-model");
    driver.present();
    TAIJI_TUI_CHECK(mc->route_model_picker_key(down_key()));
    TAIJI_TUI_CHECK(mc->route_model_picker_key(escape_key()));
    driver.present();

    input = composer_input(driver);
    TAIJI_TUI_CHECK(input != nullptr);
    TAIJI_TUI_CHECK(input->model_label() == "Alpha");
    TAIJI_TUI_CHECK(input->provider_label() == "Llama Local");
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

TAIJI_TUI_TEST(model_picker_ctrl_m_closes_without_committing_and_restores_draft) {
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    std::string picked = "unchanged";
    mc->set_on_model_picked([&](const std::string& id) { picked = id; });
    tuinator::testing::AppDriver driver({80, 24}, std::move(composer));
    driver.present();

    driver.type_into(taiji::ui::test_id::kComposerPromptInput, "keep-me");
    ChatTextInput* input = composer_input(driver);
    TAIJI_TUI_CHECK(input != nullptr);
    input->set_model_info("Alpha", "Llama Local");

    mc->open_model_picker(sample_models(), "alpha-model");
    driver.present();
    TAIJI_TUI_CHECK(mc->route_model_picker_key(down_key()));
    TAIJI_TUI_CHECK(mc->route_model_picker_key(ctrl_m_key('m')));
    driver.present();

    TAIJI_TUI_CHECK(!mc->is_model_picker_open());
    TAIJI_TUI_CHECK(picked == "unchanged");
    input = composer_input(driver);
    TAIJI_TUI_CHECK(input != nullptr);
    TAIJI_TUI_CHECK(input->value() == "keep-me");
    TAIJI_TUI_CHECK(input->model_label() == "Alpha");
    TAIJI_TUI_CHECK(input->provider_label() == "Llama Local");
}

TAIJI_TUI_TEST(model_picker_ctrl_shift_m_closes_a_different_draft_without_switching_model) {
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    int commits = 0;
    mc->set_on_model_picked([&](const std::string&) { commits += 1; });
    tuinator::testing::AppDriver driver({80, 24}, std::move(composer));
    driver.present();

    driver.type_into(taiji::ui::test_id::kComposerPromptInput, "other-note");
    ChatTextInput* input = composer_input(driver);
    TAIJI_TUI_CHECK(input != nullptr);
    input->set_model_info("Zeta", "Ollama");

    ComposerFuzzyPickerItem mid;
    mid.id = "mid-model";
    mid.label = "Mid Model";
    mid.line = "Mid Model";
    ComposerFuzzyPickerItem zeta;
    zeta.id = "zeta-model";
    zeta.label = "Zeta";
    zeta.line = "Zeta";
    std::vector<ComposerFuzzyPickerItem> models = sample_models();
    models.push_back(std::move(mid));
    models.push_back(std::move(zeta));
    mc->open_model_picker(std::move(models), "zeta-model");
    driver.present();
    TAIJI_TUI_CHECK(mc->route_model_picker_key(down_key()));
    TAIJI_TUI_CHECK(mc->route_model_picker_key(down_key()));
    TAIJI_TUI_CHECK(mc->route_model_picker_key(ctrl_m_key('M')));
    driver.present();

    TAIJI_TUI_CHECK(!mc->is_model_picker_open());
    TAIJI_TUI_CHECK(commits == 0);
    input = composer_input(driver);
    TAIJI_TUI_CHECK(input != nullptr);
    TAIJI_TUI_CHECK(input->value() == "other-note");
    TAIJI_TUI_CHECK(input->model_label() == "Zeta");
    TAIJI_TUI_CHECK(input->provider_label() == "Ollama");
}

TAIJI_TUI_TEST(model_picker_plain_m_stays_open_and_ctrl_m_does_nothing_when_closed) {
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    tuinator::testing::AppDriver driver({80, 24}, std::move(composer));
    driver.present();

    TAIJI_TUI_CHECK(!mc->route_model_picker_key(ctrl_m_key('m')));
    TAIJI_TUI_CHECK(!mc->is_model_picker_open());

    mc->open_model_picker(sample_models(), "alpha-model");
    driver.present();
    TAIJI_TUI_CHECK(!mc->route_model_picker_key(plain_m_key()));
    TAIJI_TUI_CHECK(mc->is_model_picker_open());
}
