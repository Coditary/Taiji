#include <tuinator/core/event.hpp>
#include <tuinator/testing/app_driver.hpp>
#include <tuinator/testing/widget_query.hpp>
#include <tuinator/widgets/controls/text_input.hpp>

#include "chat_input.hpp"
#include "message_composer.hpp"
#include "scenes/scenes.hpp"
#include "support/test_harness.hpp"
#include "ui_test_ids.hpp"

#include <memory>

namespace {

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

tuinator::KeyPress ctrl_letter(char letter) {
    tuinator::KeyPress key;
    key.ctrl = true;
    key.character = letter;
    return key;
}

tuinator::KeyPress plain_letter(char letter) {
    tuinator::KeyPress key;
    key.character = letter;
    return key;
}

ComposerFuzzyPickerItem level_item(const std::string& level) {
    ComposerFuzzyPickerItem item;
    item.id = level;
    item.label = level;
    item.line = level;
    return item;
}

ChatTextInput* composer_input(tuinator::testing::AppDriver& driver) {
    tuinator::Widget* field =
        tuinator::testing::find_by_selector(driver.root(), taiji::ui::test_id::kComposerPromptInput);
    return dynamic_cast<ChatTextInput*>(field);
}

class ThinkingPickerHost : public tuinator::Widget {
  public:
    explicit ThinkingPickerHost(std::unique_ptr<MessageComposer> composer) {
        composer_ = composer.get();
        add_child(std::move(composer));
    }

    bool wants_full_screen() const override { return true; }
    MessageComposer* composer() const { return composer_; }

    tuinator::Size preferred_size() const override {
        if (composer_ == nullptr) {
            return {80, 24};
        }
        tuinator::Size size = composer_->preferred_size();
        if (size.width <= 0) {
            size.width = 80;
        }
        if (size.height <= 0) {
            size.height = 24;
        }
        return size;
    }

    void layout(tuinator::Rect bounds) override {
        bounds_ = bounds;
        if (composer_ != nullptr) {
            composer_->layout(bounds);
        }
    }

    void paint(tuinator::PaintContext& ctx) const override {
        if (composer_ != nullptr) {
            composer_->paint(ctx);
        }
    }

  private:
    MessageComposer* composer_ = nullptr;
};

} // namespace

TAIJI_TUI_TEST(thinking_picker_keeps_supplied_level_order_and_commits_the_first) {
    auto owned = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = owned.get();
    std::string picked;
    mc->set_on_thinking_picked([&](const std::string& level) { picked = level; });
    auto host = std::make_unique<ThinkingPickerHost>(std::move(owned));
    tuinator::testing::AppDriver driver({80, 24}, std::move(host));
    driver.present();

    mc->open_thinking_picker({level_item("off"), level_item("low"), level_item("medium")}, "");
    driver.present();
    TAIJI_TUI_CHECK(mc->is_thinking_picker_open());

    const std::string screen = driver.snapshot_text();
    const std::size_t off_at = screen.find("off");
    const std::size_t low_at = screen.find("low");
    const std::size_t medium_at = screen.find("medium");
    TAIJI_TUI_CHECK(off_at != std::string::npos);
    TAIJI_TUI_CHECK(low_at != std::string::npos);
    TAIJI_TUI_CHECK(medium_at != std::string::npos);
    TAIJI_TUI_CHECK(off_at < low_at);
    TAIJI_TUI_CHECK(low_at < medium_at);
    TAIJI_TUI_CHECK(screen.find("xhigh") == std::string::npos);

    TAIJI_TUI_CHECK(mc->route_thinking_picker_key(enter_key()));
    driver.present();
    TAIJI_TUI_CHECK(!mc->is_thinking_picker_open());
    TAIJI_TUI_CHECK(picked == "off");
    ChatTextInput* input = composer_input(driver);
    TAIJI_TUI_CHECK(input != nullptr);
    TAIJI_TUI_CHECK(input->thinking_mode() == "off");
}

TAIJI_TUI_TEST(thinking_picker_commits_a_later_level_from_a_different_model_list) {
    auto owned = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = owned.get();
    std::string picked;
    mc->set_on_thinking_picked([&](const std::string& level) { picked = level; });
    auto host = std::make_unique<ThinkingPickerHost>(std::move(owned));
    tuinator::testing::AppDriver driver({80, 24}, std::move(host));
    driver.present();

    mc->open_thinking_picker({level_item("none"), level_item("high")}, "none");
    driver.present();
    const std::string screen = driver.snapshot_text();
    TAIJI_TUI_CHECK(screen.find("none") != std::string::npos);
    TAIJI_TUI_CHECK(screen.find("high") != std::string::npos);
    TAIJI_TUI_CHECK(screen.find("medium") == std::string::npos);

    TAIJI_TUI_CHECK(mc->route_thinking_picker_key(down_key()));
    TAIJI_TUI_CHECK(mc->route_thinking_picker_key(enter_key()));
    driver.present();
    TAIJI_TUI_CHECK(picked == "high");
    ChatTextInput* input = composer_input(driver);
    TAIJI_TUI_CHECK(input != nullptr);
    TAIJI_TUI_CHECK(input->thinking_mode() == "high");
}

TAIJI_TUI_TEST(thinking_picker_ctrl_r_closes_without_committing_and_plain_r_stays_open) {
    auto owned = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = owned.get();
    int commits = 0;
    mc->set_on_thinking_picked([&](const std::string&) { commits += 1; });
    auto host = std::make_unique<ThinkingPickerHost>(std::move(owned));
    tuinator::testing::AppDriver driver({80, 24}, std::move(host));
    driver.present();

    TAIJI_TUI_CHECK(!mc->route_thinking_picker_key(ctrl_letter('r')));
    TAIJI_TUI_CHECK(!mc->is_thinking_picker_open());

    driver.type_into(taiji::ui::test_id::kComposerPromptInput, "keep-thinking");
    mc->open_thinking_picker({level_item("low"), level_item("medium")}, "low");
    driver.present();
    TAIJI_TUI_CHECK(!mc->route_thinking_picker_key(plain_letter('r')));
    TAIJI_TUI_CHECK(!mc->route_thinking_picker_key(ctrl_letter('m')));
    TAIJI_TUI_CHECK(mc->is_thinking_picker_open());

    TAIJI_TUI_CHECK(mc->route_thinking_picker_key(ctrl_letter('R')));
    driver.present();
    TAIJI_TUI_CHECK(!mc->is_thinking_picker_open());
    TAIJI_TUI_CHECK(commits == 0);
    tuinator::Widget* field =
        tuinator::testing::find_by_selector(driver.root(), taiji::ui::test_id::kComposerPromptInput);
    auto* input = dynamic_cast<tuinator::TextInput*>(field);
    TAIJI_TUI_CHECK(input != nullptr);
    TAIJI_TUI_CHECK(input->value() == "keep-thinking");
}
