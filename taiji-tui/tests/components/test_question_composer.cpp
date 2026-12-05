#include <tuinator/testing/app_driver.hpp>
#include <tuinator/testing/cell_styles.hpp>
#include <tuinator/widgets/controls/text_input.hpp>

#include "chat_input_bar.hpp"
#include "left_anchored_split.hpp"
#include "question_composer.hpp"
#include "support/test_harness.hpp"

namespace {

QuestionComposer::QuestionInfo permission_question() {
    QuestionComposer::QuestionInfo info;
    info.header = "Permission";
    info.question = "Allow invoke_skill to use hallo?";
    info.custom = false;
    info.options = {
        {"Allow", ""},
        {"Allow always", ""},
        {"Deny", ""},
        {"Deny always", ""},
    };
    return info;
}

tuinator::testing::RegionStyleAnalysis row_colors(tuinator::testing::AppDriver& driver, const tuinator::Rect& bounds,
                                                  int local_y) {
    return tuinator::testing::analyze_region(driver.backend(),
                                              {bounds.x, bounds.y + local_y, bounds.width, 1});
}

bool row_is_highlighted(const tuinator::testing::RegionStyleAnalysis& selected,
                        const tuinator::testing::RegionStyleAnalysis& plain) {
    return selected.cells_sampled > 0 && selected.uniform_background && selected.left_background.has_value() &&
           selected.right_background.has_value() && *selected.left_background == *selected.right_background &&
           plain.left_background.has_value() && *selected.left_background != *plain.left_background;
}

class ArrowSink : public tuinator::Widget {
  public:
    int arrows = 0;

    bool is_focusable() const override { return true; }
    bool wants_initial_focus() const override { return true; }
    tuinator::Size preferred_size() const override { return {20, 8}; }

    bool handle_event(const tuinator::Event& event) override {
        const auto* key = std::get_if<tuinator::KeyPress>(&event);
        if (key != nullptr && (key->key == tuinator::Key::Up || key->key == tuinator::Key::Down)) {
            ++arrows;
            return true;
        }
        return false;
    }
};

void click_at(tuinator::testing::AppDriver& driver, tuinator::Point position) {
    tuinator::MouseEvent press;
    press.position = position;
    press.button = tuinator::MouseButton::Left;
    press.action = tuinator::MouseAction::Press;
    press.left_pressed = true;
    driver.app().dispatch_event(press);

    tuinator::MouseEvent click = press;
    click.action = tuinator::MouseAction::Click;
    click.left_pressed = false;
    driver.app().dispatch_event(click);
}

} // namespace

TAIJI_TUI_TEST(question_prompt_arrows_highlight_the_whole_row_without_a_chevron) {
    auto input = std::make_unique<tuinator::TextInput>();
    tuinator::TextInput* input_ptr = input.get();
    auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
    QuestionComposer* question_ptr = question.get();
    auto prompt = std::make_unique<ComposerSwitch>(std::move(input), std::move(question));
    ComposerSwitch* prompt_ptr = prompt.get();

    auto bar = std::make_unique<ChatInputBar>();
    bar->set_composer(std::move(prompt));
    tuinator::testing::AppDriver driver({72, 16}, std::move(bar));
    driver.present();
    driver.app().focus_widget(input_ptr);

    prompt_ptr->show_question();
    question_ptr->begin("req", {permission_question()});
    driver.present();

    driver.press_key(tuinator::Key::Down);
    driver.present();

    const tuinator::Rect bounds = question_ptr->bounds();
    const auto selected = row_colors(driver, bounds, 3);
    const auto plain = row_colors(driver, bounds, 2);
    TAIJI_TUI_CHECK(row_is_highlighted(selected, plain));
    TAIJI_TUI_CHECK(driver.snapshot_text().find("›") == std::string::npos);
}

TAIJI_TUI_TEST(question_prompt_arrows_move_while_another_pane_is_focused) {
    auto sink = std::make_unique<ArrowSink>();
    ArrowSink* sink_ptr = sink.get();
    auto input = std::make_unique<tuinator::TextInput>();
    auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
    QuestionComposer* question_ptr = question.get();
    auto prompt = std::make_unique<ComposerSwitch>(std::move(input), std::move(question));
    ComposerSwitch* prompt_ptr = prompt.get();

    auto bar = std::make_unique<ChatInputBar>();
    bar->set_composer(std::move(prompt));
    auto split = std::make_unique<LeftAnchoredSplit>(std::move(sink), std::move(bar), 18);

    tuinator::testing::AppDriver driver({80, 16}, std::move(split));
    driver.present();
    driver.app().focus_widget(sink_ptr);

    prompt_ptr->show_question();
    question_ptr->begin("req", {permission_question()});
    driver.present();
    driver.app().focus_widget(sink_ptr);

    driver.press_key(tuinator::Key::Down);
    driver.present();

    const tuinator::Rect bounds = question_ptr->bounds();
    const auto selected = row_colors(driver, bounds, 3);
    const auto plain = row_colors(driver, bounds, 2);
    TAIJI_TUI_CHECK(sink_ptr->arrows == 0);
    TAIJI_TUI_CHECK(row_is_highlighted(selected, plain));
}

TAIJI_TUI_TEST(question_prompt_hover_highlights_the_row_under_the_pointer) {
    auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
    QuestionComposer* question_ptr = question.get();
    question_ptr->begin("req", {permission_question()});

    tuinator::testing::AppDriver driver({72, 12}, std::move(question));
    driver.app().set_pointer_hover_tracking(true);
    driver.present();

    const tuinator::Rect bounds = question_ptr->bounds();
    driver.hover_at({bounds.x + 2, bounds.y + 4});
    driver.present();

    const auto selected = row_colors(driver, bounds, 4);
    const auto plain = row_colors(driver, bounds, 2);
    TAIJI_TUI_CHECK(row_is_highlighted(selected, plain));
    TAIJI_TUI_CHECK(driver.snapshot_text().find("›") == std::string::npos);
}

TAIJI_TUI_TEST(question_prompt_click_chooses_deny_always) {
    auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
    QuestionComposer* question_ptr = question.get();
    std::string chosen;
    question_ptr->set_on_submit([&](const std::string&, std::vector<std::vector<std::string>> answers) {
        if (!answers.empty() && !answers[0].empty()) {
            chosen = answers[0][0];
        }
    });
    question_ptr->begin("req", {permission_question()});

    tuinator::testing::AppDriver driver({72, 12}, std::move(question));
    driver.present();

    const tuinator::Rect bounds = question_ptr->bounds();
    click_at(driver, {bounds.x + 4, bounds.y + 5});

    TAIJI_TUI_CHECK(chosen == "Deny always");
    TAIJI_TUI_CHECK(!question_ptr->is_active());
}

TAIJI_TUI_TEST(question_prompt_click_chooses_allow_always) {
    auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
    QuestionComposer* question_ptr = question.get();
    std::string chosen;
    question_ptr->set_on_submit([&](const std::string&, std::vector<std::vector<std::string>> answers) {
        if (!answers.empty() && !answers[0].empty()) {
            chosen = answers[0][0];
        }
    });
    question_ptr->begin("req-2", {permission_question()});

    tuinator::testing::AppDriver driver({80, 14}, std::move(question));
    driver.present();

    const tuinator::Rect bounds = question_ptr->bounds();
    click_at(driver, {bounds.x + 6, bounds.y + 3});

    TAIJI_TUI_CHECK(chosen == "Allow always");
    TAIJI_TUI_CHECK(!question_ptr->is_active());
}

TAIJI_TUI_TEST(question_prompt_click_outside_a_choice_does_not_submit) {
    auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
    QuestionComposer* question_ptr = question.get();
    bool submitted = false;
    question_ptr->set_on_submit([&](const std::string&, std::vector<std::vector<std::string>>) { submitted = true; });
    question_ptr->begin("req", {permission_question()});

    tuinator::testing::AppDriver driver({72, 12}, std::move(question));
    driver.present();

    const tuinator::Rect bounds = question_ptr->bounds();
    click_at(driver, {bounds.x + 4, bounds.y + 1});

    TAIJI_TUI_CHECK(!submitted);
    TAIJI_TUI_CHECK(question_ptr->is_active());
}
