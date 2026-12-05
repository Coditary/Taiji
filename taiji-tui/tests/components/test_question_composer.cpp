#include <algorithm>
#include <string>

#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/testing/app_driver.hpp>
#include <tuinator/testing/cell_styles.hpp>
#include <tuinator/widgets/controls/text_input.hpp>

#include "chat_input_bar.hpp"
#include "left_anchored_split.hpp"
#include "question_composer.hpp"
#include "support/test_harness.hpp"
#include "ui_theme.hpp"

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

bool same_rgb(const std::optional<tuinator::Rgb>& got, tuinator::Rgb want) {
    return got.has_value() && got->r == want.r && got->g == want.g && got->b == want.b;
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

QuestionComposer::QuestionInfo permission_question_with_text(std::string question) {
    QuestionComposer::QuestionInfo info = permission_question();
    info.question = std::move(question);
    return info;
}

void wheel_at(tuinator::testing::AppDriver& driver, tuinator::Point position, tuinator::MouseAction action) {
    tuinator::MouseEvent wheel;
    wheel.position = position;
    wheel.button = tuinator::MouseButton::None;
    wheel.action = action;
    driver.app().dispatch_event(wheel);
    driver.present();
}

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

TAIJI_TUI_TEST(question_prompt_wraps_a_long_question_instead_of_cutting_it_off) {
    auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
    QuestionComposer* question_ptr = question.get();
    question_ptr->set_wrap_width(32);
    question_ptr->begin("req", {permission_question_with_text(
                                    "Allow memory_remember to use invoke_skill hallo failed with permission deny")});

    tuinator::testing::AppDriver driver({32, 16}, std::move(question));
    driver.present();

    const std::string snapshot = driver.snapshot_text();
    TAIJI_TUI_CHECK(snapshot.find("memory_remember") != std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("invoke_skill") != std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("permission deny") != std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("...") == std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("Deny always") != std::string::npos);
}

TAIJI_TUI_TEST(question_prompt_wraps_a_different_question_on_a_narrower_prompt) {
    auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
    QuestionComposer* question_ptr = question.get();
    question_ptr->set_wrap_width(22);
    question_ptr->begin("req", {permission_question_with_text(
                                    "Bitte den Skill hallo laden nachdem die Berechtigung verweigert wurde")});

    tuinator::testing::AppDriver driver({22, 18}, std::move(question));
    driver.present();

    const std::string snapshot = driver.snapshot_text();
    TAIJI_TUI_CHECK(snapshot.find("Bitte den Skill") != std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("verweigert wurde") != std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("...") == std::string::npos);
}

TAIJI_TUI_TEST(question_prompt_scrolls_when_the_wrapped_question_does_not_fit) {
    auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
    QuestionComposer* question_ptr = question.get();
    std::string chosen;
    question_ptr->set_on_submit([&](const std::string&, std::vector<std::vector<std::string>> answers) {
        if (!answers.empty() && !answers[0].empty()) {
            chosen = answers[0][0];
        }
    });
    question_ptr->set_wrap_width(24);
    question_ptr->begin("req", {permission_question_with_text(
                                    "headtoken word word word word word word word word word word word word "
                                    "word word word word word word word word word word word word tailtoken")});

    tuinator::testing::AppDriver driver({24, 7}, std::move(question));
    driver.present();

    const tuinator::Rect bounds = question_ptr->bounds();
    const tuinator::Point inside{bounds.x + 2, bounds.y + 2};
    TAIJI_TUI_CHECK(driver.snapshot_text().find("headtoken") != std::string::npos);
    TAIJI_TUI_CHECK(driver.snapshot_text().find("tailtoken") == std::string::npos);

    for (int i = 0; i < 12 && driver.snapshot_text().find("tailtoken") == std::string::npos; ++i) {
        wheel_at(driver, inside, tuinator::MouseAction::WheelDown);
    }
    TAIJI_TUI_CHECK(driver.snapshot_text().find("tailtoken") != std::string::npos);

    for (int i = 0; i < 12 && driver.snapshot_text().find("Deny always") == std::string::npos; ++i) {
        wheel_at(driver, inside, tuinator::MouseAction::WheelDown);
    }
    const std::string scrolled = driver.snapshot_text();
    const std::size_t deny_at = scrolled.find("Deny always");
    TAIJI_TUI_CHECK(deny_at != std::string::npos);
    const int deny_line =
        deny_at == std::string::npos
            ? 0
            : static_cast<int>(std::count(scrolled.begin(), scrolled.begin() + static_cast<std::ptrdiff_t>(deny_at), '\n'));
    click_at(driver, {bounds.x + 2, bounds.y + deny_line});
    TAIJI_TUI_CHECK(chosen == "Deny always");
}

TAIJI_TUI_TEST(question_prompt_page_down_scrolls_a_long_question) {
    auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
    QuestionComposer* question_ptr = question.get();
    question_ptr->set_wrap_width(20);
    question_ptr->begin("req", {permission_question_with_text(
                                    "alpha beta gamma delta epsilon zeta eta theta iota kappa lambda mu "
                                    "nu xi omicron pi rho sigma tau upsilon phi chi psi omega")});

    tuinator::testing::AppDriver driver({20, 6}, std::move(question));
    driver.present();
    driver.app().focus_widget(question_ptr);

    TAIJI_TUI_CHECK(driver.snapshot_text().find("omega") == std::string::npos);
    for (int i = 0; i < 8 && driver.snapshot_text().find("omega") == std::string::npos; ++i) {
        driver.press_key(tuinator::Key::PageDown);
        driver.present();
    }
    TAIJI_TUI_CHECK(driver.snapshot_text().find("omega") != std::string::npos);
}

TAIJI_TUI_TEST(question_prompt_wraps_a_long_answer_onto_several_lines) {
    QuestionComposer::QuestionInfo info = permission_question();
    info.question = "Pick one";
    info.options = {
        {"Strukturierter Plan mit Meilensteinen und Prioritaeten", ""},
        {"Kurz", ""},
    };
    auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
    QuestionComposer* question_ptr = question.get();
    question_ptr->set_wrap_width(28);
    question_ptr->begin("req", {info});

    tuinator::testing::AppDriver driver({28, 16}, std::move(question));
    driver.present();

    const std::string snapshot = driver.snapshot_text();
    TAIJI_TUI_CHECK(snapshot.find("Strukturierter Plan") != std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("Prioritaeten") != std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("Kurz") != std::string::npos);
}

TAIJI_TUI_TEST(question_prompt_wraps_a_different_long_answer) {
    QuestionComposer::QuestionInfo info = permission_question();
    info.question = "Welche Richtung";
    info.options = {
        {"Konkrete Ressourcen und naechste Schritte fuer das Team", ""},
        {"Spaeter", ""},
    };
    auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
    QuestionComposer* question_ptr = question.get();
    question_ptr->set_wrap_width(24);
    question_ptr->begin("req", {info});

    tuinator::testing::AppDriver driver({24, 16}, std::move(question));
    driver.present();

    const std::string snapshot = driver.snapshot_text();
    TAIJI_TUI_CHECK(snapshot.find("Konkrete Ressourcen") != std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("naechste Schritte") != std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("das Team") != std::string::npos);
}

TAIJI_TUI_TEST(question_prompt_highlights_every_line_of_the_selected_answer) {
    QuestionComposer::QuestionInfo info = permission_question();
    info.question = "Pick one";
    info.options = {
        {"Plan mit Meilensteinen extra", ""},
        {"Kurz", ""},
    };
    auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
    QuestionComposer* question_ptr = question.get();
    question_ptr->set_wrap_width(28);
    question_ptr->begin("req", {info});

    tuinator::testing::AppDriver driver({28, 16}, std::move(question));
    driver.present();

    const tuinator::Rect bounds = question_ptr->bounds();
    const auto first = row_colors(driver, bounds, 2);
    const auto continuation = row_colors(driver, bounds, 3);
    const auto other = row_colors(driver, bounds, 4);
    TAIJI_TUI_CHECK(row_is_highlighted(first, other));
    TAIJI_TUI_CHECK(row_is_highlighted(continuation, other));
    TAIJI_TUI_CHECK(same_rgb(first.left_background, *continuation.left_background));
}

void restore_process_theme() {
    static tuinator::Application anchor(tuinator::MemoryTerminalBackend::create({1, 1}));
    ui_apply_stylesheet(anchor, "dark");
}

void expect_prompt_uses_theme(const char* theme_id) {
    auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
    QuestionComposer* question_ptr = question.get();
    question_ptr->begin("req", {permission_question()});

    tuinator::testing::AppDriver driver({40, 12}, std::move(question));
    ui_apply_stylesheet(driver.app(), theme_id);
    driver.present();

    const tuinator::Rect bounds = question_ptr->bounds();
    const auto body = row_colors(driver, bounds, 1);
    const auto selected = row_colors(driver, bounds, 2);
    TAIJI_TUI_CHECK(same_rgb(body.left_background, ui_main_bg()));
    TAIJI_TUI_CHECK(same_rgb(selected.left_background, ui_list_active_bg()));
    TAIJI_TUI_CHECK(same_rgb(selected.left_background, *selected.right_background));
    const tuinator::Rgb hardcoded_purple = tuinator::rgb(92, 78, 148);
    TAIJI_TUI_CHECK(!same_rgb(selected.left_background, hardcoded_purple) ||
                    (ui_list_active_bg().r == hardcoded_purple.r && ui_list_active_bg().g == hardcoded_purple.g &&
                     ui_list_active_bg().b == hardcoded_purple.b));
    restore_process_theme();
}

TAIJI_TUI_TEST(question_prompt_uses_the_nord_theme) { expect_prompt_uses_theme("nord"); }

TAIJI_TUI_TEST(question_prompt_uses_the_dark_theme) { expect_prompt_uses_theme("dark"); }

TAIJI_TUI_TEST(question_prompt_decodes_unicode_escapes_in_answers) {
    std::string request_id;
    std::vector<QuestionComposer::QuestionInfo> questions;
    const char* json =
        R"({"type":"user_prompt","data":{"request_id":"r","questions":[{"header":"Plan","question":"Go?","options":[{"label":"A \u0026 B","description":"use \u003cplan\u003e"},{"label":"Nein","description":""}]}]}})";
    TAIJI_TUI_CHECK(parse_user_prompt_event(json, request_id, questions));
    TAIJI_TUI_CHECK(questions.size() == 1);
    TAIJI_TUI_CHECK(questions[0].options[0].label == "A & B");
    TAIJI_TUI_CHECK(questions[0].options[0].description == "use <plan>");
    TAIJI_TUI_CHECK(questions[0].options[1].label == "Nein");
}
