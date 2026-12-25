#include <algorithm>
#include <ctime>
#include <string>

#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/testing/app_driver.hpp>
#include <tuinator/testing/cell_styles.hpp>
#include <tuinator/widgets/controls/text_input.hpp>

#include "chat_input_bar.hpp"
#include "left_anchored_split.hpp"
#include "question_composer.hpp"
#include "speech_mic_button.hpp"
#include "support/test_harness.hpp"
#include "ui_theme.hpp"

namespace {

QuestionComposer::QuestionInfo permission_question() {
    QuestionComposer::QuestionInfo info;
    info.header = "Question";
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

QuestionComposer::QuestionInfo real_permission_question(std::string question_text, std::string action = {},
                                                        std::string resource = {}, std::string target = {}) {
    QuestionComposer::QuestionInfo info;
    info.header = "Permission";
    info.question = std::move(question_text);
    info.action = std::move(action);
    info.resource = std::move(resource);
    info.target = std::move(target);
    info.custom = false;
    info.options = {
        {"Allow", ""},
        {"Allow always", ""},
        {"Deny", ""},
        {"Deny always", ""},
    };
    return info;
}

std::optional<tuinator::Rgb> cell_fg_at(tuinator::testing::AppDriver& driver, int x, int y) {
    const auto& cells = driver.backend().cells();
    if (y < 0 || static_cast<std::size_t>(y) >= cells.size()) {
        return std::nullopt;
    }
    const auto& row = cells[static_cast<std::size_t>(y)];
    if (x < 0 || static_cast<std::size_t>(x) >= row.size()) {
        return std::nullopt;
    }
    return row[static_cast<std::size_t>(x)].style.foreground_rgb;
}

std::optional<tuinator::Rgb> cell_bg_at(tuinator::testing::AppDriver& driver, int x, int y) {
    const auto& cells = driver.backend().cells();
    if (y < 0 || static_cast<std::size_t>(y) >= cells.size()) {
        return std::nullopt;
    }
    const auto& row = cells[static_cast<std::size_t>(y)];
    if (x < 0 || static_cast<std::size_t>(x) >= row.size()) {
        return std::nullopt;
    }
    return row[static_cast<std::size_t>(x)].style.background_rgb;
}

int snapshot_col_of(const std::string& snapshot, int target_line, const std::string& needle) {
    int line_idx = 0;
    std::size_t pos = 0;
    while (pos <= snapshot.size() && line_idx < target_line) {
        const std::size_t nl = snapshot.find('\n', pos);
        if (nl == std::string::npos) {
            return -1;
        }
        pos = nl + 1;
        ++line_idx;
    }
    const std::size_t nl = snapshot.find('\n', pos);
    const std::string line = snapshot.substr(pos, nl == std::string::npos ? std::string::npos : nl - pos);
    const std::size_t found = line.find(needle);
    if (found == std::string::npos) {
        return -1;
    }
    return tuinator::text_display_width(line.substr(0, found));
}

tuinator::testing::RegionStyleAnalysis row_colors(tuinator::testing::AppDriver& driver, const tuinator::Rect& bounds,
                                                  int local_y) {
    return tuinator::testing::analyze_region(driver.backend(),
                                              {bounds.x, bounds.y + local_y, bounds.width, 1});
}

bool same_rgb(const std::optional<tuinator::Rgb>& got, tuinator::Rgb want) {
    return got.has_value() && got->r == want.r && got->g == want.g && got->b == want.b;
}

bool row_has_left_accent(const tuinator::testing::RegionStyleAnalysis& selected,
                         const tuinator::testing::RegionStyleAnalysis& plain) {
    return selected.cells_sampled > 0 && plain.cells_sampled > 0 && selected.left_background.has_value() &&
           selected.right_background.has_value() && plain.right_background.has_value() &&
           *selected.left_background != *selected.right_background &&
           *selected.right_background == *plain.right_background;
}

int snapshot_line_of(const std::string& snapshot, const std::string& needle) {
    const std::size_t at = snapshot.find(needle);
    if (at == std::string::npos) {
        return -1;
    }
    return static_cast<int>(std::count(snapshot.begin(), snapshot.begin() + static_cast<std::ptrdiff_t>(at), '\n'));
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
    TAIJI_TUI_CHECK(row_has_left_accent(selected, plain));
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
    TAIJI_TUI_CHECK(row_has_left_accent(selected, plain));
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
    TAIJI_TUI_CHECK(row_has_left_accent(selected, plain));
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
    TAIJI_TUI_CHECK(snapshot.find("naechste") != std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("Schritte") != std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("Team") != std::string::npos);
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
    TAIJI_TUI_CHECK(row_has_left_accent(first, other));
    TAIJI_TUI_CHECK(row_has_left_accent(continuation, other));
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
    TAIJI_TUI_CHECK(same_rgb(body.left_background, ui_input_chrome_fill()));
    TAIJI_TUI_CHECK(same_rgb(cell_fg_at(driver, bounds.x, bounds.y), ui_status_warn()));
    TAIJI_TUI_CHECK(same_rgb(selected.left_background, ui_accent()));
    TAIJI_TUI_CHECK(same_rgb(selected.right_background, ui_input_chrome_fill()));
    const tuinator::Rgb hardcoded_purple = tuinator::rgb(92, 78, 148);
    TAIJI_TUI_CHECK(!same_rgb(selected.right_background, hardcoded_purple));
    restore_process_theme();
}

TAIJI_TUI_TEST(question_prompt_uses_the_nord_theme) { expect_prompt_uses_theme("nord"); }

TAIJI_TUI_TEST(question_prompt_uses_the_dark_theme) { expect_prompt_uses_theme("dark"); }

QuestionComposer::QuestionInfo question_with_custom_answer() {
    QuestionComposer::QuestionInfo info;
    info.header = "Question";
    info.question = "Was meinst du?";
    info.custom = true;
    info.options = {{"Ja", ""}, {"Nein", ""}};
    return info;
}

void open_custom_answer(tuinator::testing::AppDriver& driver) {
    driver.press_key(tuinator::Key::Down);
    driver.press_key(tuinator::Key::Down);
    driver.press_key(tuinator::Key::Enter);
    driver.present();
}

class FullScreenHost : public tuinator::Widget {
  public:
    explicit FullScreenHost(std::unique_ptr<QuestionComposer> question) {
        question_ = question.get();
        add_child(std::move(question));
    }

    QuestionComposer* question() const { return question_; }
    bool wants_full_screen() const override { return true; }
    tuinator::Size preferred_size() const override { return {48, 22}; }
    bool captures_keyboard() const override { return question_ != nullptr && question_->captures_keyboard(); }

    void layout(tuinator::Rect bounds) override {
        bounds_ = bounds;
        if (question_ != nullptr) {
            question_->layout(bounds);
        }
    }

    void paint(tuinator::PaintContext& ctx) const override {
        if (question_ != nullptr) {
            question_->paint(ctx);
        }
    }

    bool handle_event(const tuinator::Event& event) override {
        return question_ != nullptr && question_->handle_event(event);
    }

  private:
    QuestionComposer* question_ = nullptr;
};

TAIJI_TUI_TEST(question_prompt_embeds_the_title_in_the_top_border) {
    auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
    QuestionComposer* question_ptr = question.get();
    question_ptr->begin("req", {permission_question()});

    tuinator::testing::AppDriver driver({48, 14}, std::move(question));
    driver.present();

    const std::string snapshot = driver.snapshot_text();
    const int title_line = snapshot_line_of(snapshot, "Question");
    TAIJI_TUI_CHECK(title_line >= 0);
    const std::string rule = ui_frame_border_glyphs().horizontal;
    const std::size_t line_start = snapshot.rfind('\n', snapshot.find("Question"));
    const std::size_t line_end = snapshot.find('\n', snapshot.find("Question"));
    const std::string line = snapshot.substr(line_start == std::string::npos ? 0 : line_start,
                                              line_end == std::string::npos ? std::string::npos : line_end - (line_start == std::string::npos ? 0 : line_start));
    TAIJI_TUI_CHECK(line.find(rule) != std::string::npos);
    const int hint_line = snapshot_line_of(snapshot, "Enter: confirm");
    TAIJI_TUI_CHECK(hint_line > title_line);
}

TAIJI_TUI_TEST(question_prompt_custom_answer_keeps_the_question_above_the_field) {
    auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
    QuestionComposer* question_ptr = question.get();
    question_ptr->begin("req", {question_with_custom_answer()});
    auto host = std::make_unique<FullScreenHost>(std::move(question));

    tuinator::testing::AppDriver driver({48, 22}, std::move(host));
    driver.present();
    driver.app().focus_widget(question_ptr);
    open_custom_answer(driver);

    const std::string snapshot = driver.snapshot_text();
    const int question_line = snapshot_line_of(snapshot, "Was meinst du?");
    const int field_line = snapshot_line_of(snapshot, "Type your answer...");
    TAIJI_TUI_CHECK(question_line >= 0);
    TAIJI_TUI_CHECK(field_line == question_line + 1);
    TAIJI_TUI_CHECK(snapshot_line_of(snapshot, "Custom answer") >= 0);
    TAIJI_TUI_CHECK(snapshot_line_of(snapshot, "Enter: apply") == field_line + 2);
}

TAIJI_TUI_TEST(question_prompt_custom_answer_puts_the_microphone_on_the_input_line) {
    auto input = std::make_unique<tuinator::TextInput>();
    auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
    QuestionComposer* question_ptr = question.get();
    auto prompt = std::make_unique<ComposerSwitch>(std::move(input), std::move(question));
    ComposerSwitch* prompt_ptr = prompt.get();
    auto bar = std::make_unique<ChatInputBar>();
    bar->set_composer(std::move(prompt));
    bar->set_mic(std::make_unique<SpeechMicButton>(tuinator::Style{}, tuinator::Style{}, tuinator::Style{}, [] {}));

    tuinator::testing::AppDriver driver({64, 18}, std::move(bar));
    driver.present();
    prompt_ptr->show_question();
    question_ptr->begin("req", {question_with_custom_answer()});
    driver.present();
    driver.app().focus_widget(question_ptr);

    TAIJI_TUI_CHECK(driver.snapshot_text().find(kNfMicrophone) == std::string::npos);

    open_custom_answer(driver);
    const std::string snapshot = driver.snapshot_text();
    const int field_line = snapshot_line_of(snapshot, ">");
    const int mic_line = snapshot_line_of(snapshot, kNfMicrophone);
    const int question_line = snapshot_line_of(snapshot, "Was meinst du?");
    TAIJI_TUI_CHECK(field_line >= 0);
    TAIJI_TUI_CHECK(mic_line == field_line);
    TAIJI_TUI_CHECK(question_line == field_line - 1);
}

TAIJI_TUI_TEST(question_prompt_custom_answer_accepts_typed_text) {
    auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
    QuestionComposer* question_ptr = question.get();
    std::string chosen;
    question_ptr->set_on_submit([&](const std::string&, std::vector<std::vector<std::string>> answers) {
        if (!answers.empty() && !answers[0].empty()) {
            chosen = answers[0][0];
        }
    });
    question_ptr->begin("req", {question_with_custom_answer()});

    tuinator::testing::AppDriver driver({48, 16}, std::move(question));
    driver.present();
    driver.app().focus_widget(question_ptr);
    open_custom_answer(driver);
    driver.type_text("hallo");
    driver.present();

    TAIJI_TUI_CHECK(driver.snapshot_text().find("hallo") != std::string::npos);
    driver.press_key(tuinator::Key::Enter);
    TAIJI_TUI_CHECK(chosen == "hallo");
}

TAIJI_TUI_TEST(question_prompt_custom_answer_submits_a_different_sentence) {
    auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
    QuestionComposer* question_ptr = question.get();
    std::string chosen;
    question_ptr->set_on_submit([&](const std::string&, std::vector<std::vector<std::string>> answers) {
        if (!answers.empty() && !answers[0].empty()) {
            chosen = answers[0][0];
        }
    });
    question_ptr->begin("req", {question_with_custom_answer()});

    tuinator::testing::AppDriver driver({48, 16}, std::move(question));
    driver.present();
    driver.app().focus_widget(question_ptr);
    open_custom_answer(driver);
    driver.type_text("andere idee");
    driver.press_key(tuinator::Key::Enter);
    TAIJI_TUI_CHECK(chosen == "andere idee");
}

TAIJI_TUI_TEST(question_prompt_escape_leaves_custom_answer_without_submitting) {
    auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
    QuestionComposer* question_ptr = question.get();
    bool submitted = false;
    question_ptr->set_on_submit(
        [&](const std::string&, std::vector<std::vector<std::string>>) { submitted = true; });
    question_ptr->begin("req", {question_with_custom_answer()});

    tuinator::testing::AppDriver driver({48, 16}, std::move(question));
    driver.present();
    driver.app().focus_widget(question_ptr);
    open_custom_answer(driver);
    driver.type_text("weg");
    driver.press_key(tuinator::Key::Escape);
    driver.present();

    TAIJI_TUI_CHECK(!submitted);
    TAIJI_TUI_CHECK(question_ptr->is_active());
    TAIJI_TUI_CHECK(driver.snapshot_text().find("Ja") != std::string::npos);
    TAIJI_TUI_CHECK(driver.snapshot_text().find("weg") == std::string::npos);
}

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

TAIJI_TUI_TEST(permission_dialog_renders_two_section_rounded_box_for_message) {
    auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
    QuestionComposer* question_ptr = question.get();
    question_ptr->set_wrap_width(76);
    question_ptr->begin("req-msg",
                        {real_permission_question(
                            "Allow send_message to use Kurze Anfrage: Bitte gib einen Tipp?",
                            "send_message", "Kurze Anfrage: Bitte gib einen Tipp", "→ Taiji:1")});

    tuinator::testing::AppDriver driver({76, 10}, std::move(question));
    driver.present();

    const std::string snapshot = driver.snapshot_text();
    const tuinator::Rect bounds = question_ptr->bounds();

    TAIJI_TUI_CHECK(snapshot.find("╭") != std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("╮") != std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("├") != std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("┤") != std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("╰") != std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("╯") != std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("PERMISSION · MESSAGE") != std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("→ Taiji:1") != std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("Allow send_message to use") == std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("Kurze Anfrage: Bitte gib einen Tipp") != std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("[y] Allow") != std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("[a] Always") != std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("[n] Deny") != std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("[d] Never") != std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("Esc: skip") != std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("▸") == std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("›") == std::string::npos);

    const int top_line = snapshot_line_of(snapshot, "PERMISSION · MESSAGE");
    const int divider_line = snapshot_line_of(snapshot, "├");
    const int bar_line = snapshot_line_of(snapshot, "[y] Allow");
    TAIJI_TUI_CHECK(top_line >= 0);
    TAIJI_TUI_CHECK(divider_line > top_line);
    TAIJI_TUI_CHECK(bar_line == divider_line + 1);
    TAIJI_TUI_CHECK(snapshot_line_of(snapshot, "[a] Always") == bar_line);
    TAIJI_TUI_CHECK(snapshot_line_of(snapshot, "[n] Deny") == bar_line);
    TAIJI_TUI_CHECK(snapshot_line_of(snapshot, "[d] Never") == bar_line);
    TAIJI_TUI_CHECK(snapshot_line_of(snapshot, "Esc: skip") == bar_line);

    // Medium risk -> amber/warning border color
    TAIJI_TUI_CHECK(same_rgb(cell_fg_at(driver, bounds.x, bounds.y + top_line), ui_status_warn()));
    // Default selection for medium risk -> Allow (green filled pill)
    const int allow_col = snapshot_col_of(snapshot, bar_line, "[y] Allow");
    const int deny_col = snapshot_col_of(snapshot, bar_line, "[n] Deny");
    TAIJI_TUI_CHECK(allow_col >= 0 && deny_col >= 0);
    TAIJI_TUI_CHECK(same_rgb(cell_bg_at(driver, bounds.x + allow_col, bounds.y + bar_line), ui_status_ok()));
    TAIJI_TUI_CHECK(!same_rgb(cell_bg_at(driver, bounds.x + deny_col, bounds.y + bar_line), ui_danger()));
}

TAIJI_TUI_TEST(permission_dialog_renders_read_and_search_as_low_risk_and_write_as_medium_risk) {
    // READ via legacy wrapper string
    {
        auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
        QuestionComposer* question_ptr = question.get();
        question_ptr->set_wrap_width(76);
        question_ptr->begin("req-read",
                            {real_permission_question("Allow read_file to use ~/.local/share/taiji/config.toml?")});
        tuinator::testing::AppDriver driver({76, 10}, std::move(question));
        driver.present();

        const std::string snapshot = driver.snapshot_text();
        const tuinator::Rect bounds = question_ptr->bounds();
        const int top_line = snapshot_line_of(snapshot, "PERMISSION · READ");
        TAIJI_TUI_CHECK(top_line >= 0);
        TAIJI_TUI_CHECK(snapshot.find("Allow read_file to use") == std::string::npos);
        TAIJI_TUI_CHECK(snapshot.find("config.toml") != std::string::npos);
        const auto border_fg = cell_fg_at(driver, bounds.x, bounds.y + top_line);
        TAIJI_TUI_CHECK(same_rgb(border_fg, ui_status_warn()));
        const int badge_col = snapshot_col_of(snapshot, top_line, "PERMISSION · READ");
        const auto badge_fg = cell_fg_at(driver, bounds.x + badge_col, bounds.y + top_line);
        TAIJI_TUI_CHECK(badge_fg.has_value());
        TAIJI_TUI_CHECK(!same_rgb(badge_fg, ui_status_warn()));
        TAIJI_TUI_CHECK(!same_rgb(badge_fg, ui_danger()));
    }

    // SEARCH via legacy wrapper string
    {
        auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
        QuestionComposer* question_ptr = question.get();
        question_ptr->set_wrap_width(76);
        question_ptr->begin("req-search", {real_permission_question("Allow grep to use TODO?")});
        tuinator::testing::AppDriver driver({76, 10}, std::move(question));
        driver.present();

        const std::string snapshot = driver.snapshot_text();
        TAIJI_TUI_CHECK(snapshot.find("PERMISSION · SEARCH") != std::string::npos);
        TAIJI_TUI_CHECK(snapshot.find("Allow grep to use") == std::string::npos);
        TAIJI_TUI_CHECK(snapshot.find("TODO") != std::string::npos);
    }

    // WRITE via legacy wrapper string
    {
        auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
        QuestionComposer* question_ptr = question.get();
        question_ptr->set_wrap_width(76);
        question_ptr->begin("req-write", {real_permission_question("Allow write_file to use report.txt?")});
        tuinator::testing::AppDriver driver({76, 10}, std::move(question));
        driver.present();

        const std::string snapshot = driver.snapshot_text();
        const tuinator::Rect bounds = question_ptr->bounds();
        const int top_line = snapshot_line_of(snapshot, "PERMISSION · WRITE");
        TAIJI_TUI_CHECK(top_line >= 0);
        TAIJI_TUI_CHECK(same_rgb(cell_fg_at(driver, bounds.x, bounds.y + top_line), ui_status_warn()));
    }
}

TAIJI_TUI_TEST(permission_dialog_renders_exec_and_delete_as_high_risk_default_deny) {
    // EXEC
    {
        auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
        QuestionComposer* question_ptr = question.get();
        std::string chosen;
        question_ptr->set_on_submit([&](const std::string&, std::vector<std::vector<std::string>> answers) {
            if (!answers.empty() && !answers[0].empty()) {
                chosen = answers[0][0];
            }
        });
        question_ptr->set_wrap_width(76);
        question_ptr->begin("req-exec",
                            {real_permission_question("Allow shell to use rm -rf ./build && cargo build --release?",
                                                      "shell", "rm -rf ./build && cargo build --release",
                                                      "/workspace")});
        tuinator::testing::AppDriver driver({76, 10}, std::move(question));
        driver.present();

        const std::string snapshot = driver.snapshot_text();
        const tuinator::Rect bounds = question_ptr->bounds();
        const int top_line = snapshot_line_of(snapshot, "PERMISSION · EXEC");
        const int bar_line = snapshot_line_of(snapshot, "[n] Deny");
        TAIJI_TUI_CHECK(top_line >= 0);
        TAIJI_TUI_CHECK(snapshot.find("/workspace") != std::string::npos);
        TAIJI_TUI_CHECK(snapshot.find("$ rm -rf ./build && cargo build --release") != std::string::npos);
        TAIJI_TUI_CHECK(same_rgb(cell_fg_at(driver, bounds.x, bounds.y + top_line), ui_status_warn()));
        const int exec_col = snapshot_col_of(snapshot, top_line, "PERMISSION · EXEC");
        TAIJI_TUI_CHECK(same_rgb(cell_fg_at(driver, bounds.x + exec_col, bounds.y + top_line), ui_danger()));

        const int deny_col = snapshot_col_of(snapshot, bar_line, "[n] Deny");
        TAIJI_TUI_CHECK(same_rgb(cell_bg_at(driver, bounds.x + deny_col, bounds.y + bar_line), ui_danger()));

        driver.app().focus_widget(question_ptr);
        driver.press_key(tuinator::Key::Enter);
        TAIJI_TUI_CHECK(chosen == "Deny");
    }

    // DELETE
    {
        auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
        QuestionComposer* question_ptr = question.get();
        std::string chosen;
        question_ptr->set_on_submit([&](const std::string&, std::vector<std::vector<std::string>> answers) {
            if (!answers.empty() && !answers[0].empty()) {
                chosen = answers[0][0];
            }
        });
        question_ptr->set_wrap_width(76);
        question_ptr->begin("req-del", {real_permission_question("Allow delete_file to use old.log?")});
        tuinator::testing::AppDriver driver({76, 10}, std::move(question));
        driver.present();

        const std::string snapshot = driver.snapshot_text();
        const tuinator::Rect bounds = question_ptr->bounds();
        const int top_line = snapshot_line_of(snapshot, "PERMISSION · DELETE");
        TAIJI_TUI_CHECK(top_line >= 0);
        TAIJI_TUI_CHECK(same_rgb(cell_fg_at(driver, bounds.x, bounds.y + top_line), ui_status_warn()));
        const int del_col = snapshot_col_of(snapshot, top_line, "PERMISSION · DELETE");
        TAIJI_TUI_CHECK(same_rgb(cell_fg_at(driver, bounds.x + del_col, bounds.y + top_line), ui_danger()));

        driver.app().focus_widget(question_ptr);
        driver.press_key(tuinator::Key::Enter);
        TAIJI_TUI_CHECK(chosen == "Deny");
    }
}

TAIJI_TUI_TEST(permission_dialog_truncates_long_payload_to_three_lines_with_ellipsis) {
    auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
    QuestionComposer* question_ptr = question.get();
    const std::string long_msg =
        "one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen "
        "seventeen eighteen nineteen twenty twentyone twentytwo twentythree twentyfour twentyfive twentysix "
        "twentyseven twentyeight twentynine thirty thirtyone thirtytwo endtoken";
    question_ptr->set_wrap_width(48);
    question_ptr->begin("req-long", {real_permission_question("", "send_message", long_msg, "→ Taiji:1")});

    tuinator::testing::AppDriver driver({48, 12}, std::move(question));
    driver.present();

    const std::string snapshot = driver.snapshot_text();
    const int top_line = snapshot_line_of(snapshot, "PERMISSION · MESSAGE");
    const int divider_line = snapshot_line_of(snapshot, "├");
    TAIJI_TUI_CHECK(top_line >= 0);
    TAIJI_TUI_CHECK(divider_line - top_line - 1 == 3);
    TAIJI_TUI_CHECK(snapshot.find("...") != std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("endtoken") == std::string::npos);
}

TAIJI_TUI_TEST(permission_dialog_hotkeys_and_escape_trigger_immediately) {
    const struct {
        char ch;
        const char* want;
    } cases[] = {
        {'y', "Allow"},
        {'a', "Allow always"},
        {'n', "Deny"},
        {'d', "Deny always"},
    };
    for (const auto& tc : cases) {
        auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
        QuestionComposer* question_ptr = question.get();
        std::string chosen;
        question_ptr->set_on_submit([&](const std::string&, std::vector<std::vector<std::string>> answers) {
            if (!answers.empty() && !answers[0].empty()) {
                chosen = answers[0][0];
            }
        });
        question_ptr->begin("req-hk", {real_permission_question("Allow read_file to use foo.txt?")});
        tuinator::testing::AppDriver driver({76, 10}, std::move(question));
        driver.present();
        driver.app().focus_widget(question_ptr);

        driver.type_text(std::string(1, tc.ch));
        TAIJI_TUI_CHECK(chosen == tc.want);
        TAIJI_TUI_CHECK(!question_ptr->is_active());
    }

    auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
    QuestionComposer* question_ptr = question.get();
    bool rejected = false;
    question_ptr->set_on_reject([&](const std::string& id) { rejected = (id == "req-esc"); });
    question_ptr->begin("req-esc", {real_permission_question("Allow read_file to use foo.txt?")});
    tuinator::testing::AppDriver driver({76, 10}, std::move(question));
    driver.present();
    driver.app().focus_widget(question_ptr);
    driver.press_key(tuinator::Key::Escape);
    TAIJI_TUI_CHECK(rejected);
    TAIJI_TUI_CHECK(!question_ptr->is_active());
}

TAIJI_TUI_TEST(permission_dialog_navigation_moves_pill_without_shifting_buttons) {
    auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
    QuestionComposer* question_ptr = question.get();
    std::string chosen;
    question_ptr->set_on_submit([&](const std::string&, std::vector<std::vector<std::string>> answers) {
        if (!answers.empty() && !answers[0].empty()) {
            chosen = answers[0][0];
        }
    });
    question_ptr->set_wrap_width(76);
    question_ptr->begin("req-nav", {real_permission_question("Allow write_file to use main.cpp?")});
    tuinator::testing::AppDriver driver({76, 10}, std::move(question));
    driver.present();
    driver.app().focus_widget(question_ptr);

    const std::string before = driver.snapshot_text();
    const int bar_line = snapshot_line_of(before, "[y] Allow");
    const int col_allow_before = snapshot_col_of(before, bar_line, "[y] Allow");
    const int col_always_before = snapshot_col_of(before, bar_line, "[a] Always");
    const int col_deny_before = snapshot_col_of(before, bar_line, "[n] Deny");
    const int col_never_before = snapshot_col_of(before, bar_line, "[d] Never");

    driver.press_key(tuinator::Key::Right);
    driver.present();
    const std::string after_right = driver.snapshot_text();
    TAIJI_TUI_CHECK(snapshot_col_of(after_right, bar_line, "[y] Allow") == col_allow_before);
    TAIJI_TUI_CHECK(snapshot_col_of(after_right, bar_line, "[a] Always") == col_always_before);
    TAIJI_TUI_CHECK(snapshot_col_of(after_right, bar_line, "[n] Deny") == col_deny_before);
    TAIJI_TUI_CHECK(snapshot_col_of(after_right, bar_line, "[d] Never") == col_never_before);
    const tuinator::Rect bounds = question_ptr->bounds();
    TAIJI_TUI_CHECK(same_rgb(cell_bg_at(driver, bounds.x + col_always_before, bounds.y + bar_line), ui_status_warn()));

    driver.press_key(tuinator::Key::Tab);
    driver.present();
    TAIJI_TUI_CHECK(same_rgb(cell_bg_at(driver, bounds.x + col_deny_before, bounds.y + bar_line), ui_danger()));

    driver.press_key(tuinator::Key::Right);
    driver.press_key(tuinator::Key::Left);
    driver.press_key(tuinator::Key::Enter);
    TAIJI_TUI_CHECK(chosen == "Deny");
}

TAIJI_TUI_TEST(permission_dialog_click_hits_horizontal_options_only) {
    auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
    QuestionComposer* question_ptr = question.get();
    std::string chosen;
    question_ptr->set_on_submit([&](const std::string&, std::vector<std::vector<std::string>> answers) {
        if (!answers.empty() && !answers[0].empty()) {
            chosen = answers[0][0];
        }
    });
    question_ptr->set_wrap_width(76);
    question_ptr->begin("req-click", {real_permission_question("Allow read_file to use notes.md?")});
    tuinator::testing::AppDriver driver({76, 10}, std::move(question));
    driver.present();

    const std::string snapshot = driver.snapshot_text();
    const tuinator::Rect bounds = question_ptr->bounds();
    const int payload_line = snapshot_line_of(snapshot, "notes.md");
    click_at(driver, {bounds.x + 4, bounds.y + payload_line});
    TAIJI_TUI_CHECK(chosen.empty());
    TAIJI_TUI_CHECK(question_ptr->is_active());

    const int bar_line = snapshot_line_of(snapshot, "[d] Never");
    const int never_col = snapshot_col_of(snapshot, bar_line, "[d] Never");
    TAIJI_TUI_CHECK(never_col >= 0);
    click_at(driver, {bounds.x + never_col + 2, bounds.y + bar_line});
    TAIJI_TUI_CHECK(chosen == "Deny always");
    TAIJI_TUI_CHECK(!question_ptr->is_active());
}

TAIJI_TUI_TEST(permission_dialog_hotkeys_work_while_another_pane_is_focused) {
    auto sink = std::make_unique<ArrowSink>();
    ArrowSink* sink_ptr = sink.get();
    auto input = std::make_unique<tuinator::TextInput>();
    auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
    QuestionComposer* question_ptr = question.get();
    std::string chosen;
    question_ptr->set_on_submit([&](const std::string&, std::vector<std::vector<std::string>> answers) {
        if (!answers.empty() && !answers[0].empty()) {
            chosen = answers[0][0];
        }
    });
    auto prompt = std::make_unique<ComposerSwitch>(std::move(input), std::move(question));
    ComposerSwitch* prompt_ptr = prompt.get();
    auto bar = std::make_unique<ChatInputBar>();
    bar->set_composer(std::move(prompt));
    auto split = std::make_unique<LeftAnchoredSplit>(std::move(sink), std::move(bar), 18);

    tuinator::testing::AppDriver driver({96, 16}, std::move(split));
    driver.present();
    prompt_ptr->show_question();
    question_ptr->begin("req-pane", {real_permission_question("Allow read_file to use notes.md?")});
    driver.present();
    driver.app().focus_widget(sink_ptr);

    driver.type_text("n");
    TAIJI_TUI_CHECK(chosen == "Deny");
}

TAIJI_TUI_TEST(permission_dialog_parses_structured_fields_from_json) {
    std::string request_id;
    std::vector<QuestionComposer::QuestionInfo> questions;
    const char* json =
        R"({"type":"user_prompt","data":{"request_id":"p1","questions":[{"header":"Permission","question":"Allow send_message to use hi?","action":"send_message","resource":"hi there","target":"→ Taiji:1","options":[{"id":"allow","label":"Allow"},{"id":"allow_always","label":"Allow always"},{"id":"deny","label":"Deny"},{"id":"deny_always","label":"Deny always"}],"custom":false}]}})";
    TAIJI_TUI_CHECK(parse_user_prompt_event(json, request_id, questions));
    TAIJI_TUI_CHECK(questions.size() == 1);
    TAIJI_TUI_CHECK(questions[0].action == "send_message");
    TAIJI_TUI_CHECK(questions[0].resource == "hi there");
    TAIJI_TUI_CHECK(questions[0].target == "→ Taiji:1");
}

TAIJI_TUI_TEST(permission_dialog_follows_live_theme_colors) {
    auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
    QuestionComposer* question_ptr = question.get();
    question_ptr->set_wrap_width(76);
    question_ptr->begin("req-theme", {real_permission_question("Allow write_file to use a.txt?")});

    tuinator::testing::AppDriver driver({76, 10}, std::move(question));
    ui_apply_stylesheet(driver.app(), "nord");
    driver.present();

    const tuinator::Rect bounds = question_ptr->bounds();
    const std::string snapshot = driver.snapshot_text();
    const int top_line = snapshot_line_of(snapshot, "PERMISSION · WRITE");
    const int bar_line = snapshot_line_of(snapshot, "[y] Allow");
    const int allow_col = snapshot_col_of(snapshot, bar_line, "[y] Allow");
    TAIJI_TUI_CHECK(same_rgb(cell_fg_at(driver, bounds.x, bounds.y + top_line), ui_status_warn()));
    TAIJI_TUI_CHECK(same_rgb(cell_bg_at(driver, bounds.x + allow_col, bounds.y + bar_line), ui_status_ok()));
    restore_process_theme();
}

TAIJI_TUI_TEST(permission_dialog_renders_memory_and_tool_specific_labels_not_write) {
    // memory_remember -> PERMISSION · REMEMBER with header right "memory_remember · insight" and clean body
    {
        auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
        QuestionComposer* question_ptr = question.get();
        question_ptr->set_wrap_width(76);
        question_ptr->begin("req-mem-rem",
                            {real_permission_question(
                                "Allow memory_remember to use User wants to test permission prompts?",
                                "memory_remember", "User wants to test permission prompts", "insight")});
        tuinator::testing::AppDriver driver({76, 10}, std::move(question));
        driver.present();

        const std::string snapshot = driver.snapshot_text();
        const int top_line = snapshot_line_of(snapshot, "PERMISSION · REMEMBER");
        TAIJI_TUI_CHECK(top_line >= 0);
        TAIJI_TUI_CHECK(snapshot_line_of(snapshot, "memory_remember · insight") == top_line);
        TAIJI_TUI_CHECK(snapshot.find("PERMISSION · WRITE") == std::string::npos);
        TAIJI_TUI_CHECK(snapshot.find("[insight]") == std::string::npos);
        TAIJI_TUI_CHECK(snapshot.find("\"User wants to test permission prompts\"") != std::string::npos);
        const tuinator::Rect bounds = question_ptr->bounds();
        TAIJI_TUI_CHECK(same_rgb(cell_fg_at(driver, bounds.x, bounds.y + top_line), ui_status_warn()));
    }

    // memory_recall -> PERMISSION · RECALL (low risk)
    {
        auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
        QuestionComposer* question_ptr = question.get();
        question_ptr->set_wrap_width(76);
        question_ptr->begin("req-mem-rec",
                            {real_permission_question("", "memory_recall", "editor font", "preference")});
        tuinator::testing::AppDriver driver({76, 10}, std::move(question));
        driver.present();

        const std::string snapshot = driver.snapshot_text();
        const int top_line = snapshot_line_of(snapshot, "PERMISSION · RECALL");
        TAIJI_TUI_CHECK(top_line >= 0);
        TAIJI_TUI_CHECK(snapshot_line_of(snapshot, "memory_recall · preference") == top_line);
        TAIJI_TUI_CHECK(snapshot.find("PERMISSION · WRITE") == std::string::npos);
        TAIJI_TUI_CHECK(snapshot.find("editor font") != std::string::npos);
        const tuinator::Rect bounds = question_ptr->bounds();
        const auto border_fg = cell_fg_at(driver, bounds.x, bounds.y + top_line);
        TAIJI_TUI_CHECK(same_rgb(border_fg, ui_status_warn()));
        const int badge_col = snapshot_col_of(snapshot, top_line, "PERMISSION · RECALL");
        const auto fg = cell_fg_at(driver, bounds.x + badge_col, bounds.y + top_line);
        TAIJI_TUI_CHECK(fg.has_value());
        TAIJI_TUI_CHECK(!same_rgb(fg, ui_status_warn()));
        TAIJI_TUI_CHECK(!same_rgb(fg, ui_danger()));
    }

    // remember_in_pack -> PERMISSION · REMEMBER with "pack: sauerteig" in header right
    {
        auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
        QuestionComposer* question_ptr = question.get();
        question_ptr->set_wrap_width(76);
        question_ptr->begin("req-pack",
                            {real_permission_question("", "remember_in_pack", "Starter fed at 08:00",
                                                      "sauerteig/log.md")});
        tuinator::testing::AppDriver driver({76, 10}, std::move(question));
        driver.present();

        const std::string snapshot = driver.snapshot_text();
        const int top_line = snapshot_line_of(snapshot, "PERMISSION · REMEMBER");
        TAIJI_TUI_CHECK(top_line >= 0);
        TAIJI_TUI_CHECK(snapshot_line_of(snapshot, "pack: sauerteig") == top_line);
        TAIJI_TUI_CHECK(snapshot.find("Starter fed at 08:00") != std::string::npos);
    }

    // memory_revise -> PERMISSION · REVISE with "memory_revise · mem-1" in header right and clean body
    {
        auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
        QuestionComposer* question_ptr = question.get();
        question_ptr->set_wrap_width(76);
        question_ptr->begin("req-rev", {real_permission_question("", "memory_revise", "Updated note", "mem-1")});
        tuinator::testing::AppDriver driver({76, 10}, std::move(question));
        driver.present();

        const std::string snapshot = driver.snapshot_text();
        const int top_line = snapshot_line_of(snapshot, "PERMISSION · REVISE");
        TAIJI_TUI_CHECK(top_line >= 0);
        TAIJI_TUI_CHECK(snapshot_line_of(snapshot, "memory_revise · mem-1") == top_line);
        TAIJI_TUI_CHECK(snapshot.find("[mem-1]") == std::string::npos);
        TAIJI_TUI_CHECK(snapshot.find("Updated note") != std::string::npos);
    }

    // Non-filesystem tools must get distinct labels, never generic WRITE
    const struct {
        const char* raw;
        const char* want_header;
    } cases[] = {
        {"update_actor_state", "PERMISSION · STATE"},
        {"create_goal", "PERMISSION · GOAL"},
        {"rag_index", "PERMISSION · INDEX"},
        {"create_chat_tool", "PERMISSION · TOOL"},
        {"decision_remember", "PERMISSION · DECISION"},
        {"decide", "PERMISSION · DECIDE"},
        {"invoke_skill", "PERMISSION · SKILL"},
        {"generate_image", "PERMISSION · IMAGE"},
        {"web_fetch", "PERMISSION · FETCH"},
        {"mcp:github:create_issue", "PERMISSION · MCP"},
    };
    for (const auto& tc : cases) {
        auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
        QuestionComposer* question_ptr = question.get();
        question_ptr->set_wrap_width(76);
        question_ptr->begin("req-lbl", {real_permission_question("", tc.raw, "payload")});
        tuinator::testing::AppDriver driver({76, 10}, std::move(question));
        driver.present();

        const std::string snapshot = driver.snapshot_text();
        TAIJI_TUI_CHECK(snapshot.find(tc.want_header) != std::string::npos);
        TAIJI_TUI_CHECK(snapshot.find("PERMISSION · WRITE") == std::string::npos);
    }
}

TAIJI_TUI_TEST(permission_dialog_uses_transparent_bg_and_theme_warn_lines) {
    auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
    QuestionComposer* question_ptr = question.get();
    question_ptr->set_wrap_width(76);
    question_ptr->begin("req-bg",
                        {real_permission_question("", "memory_recall", "Transparent box warn lines", "pref")});
    tuinator::testing::AppDriver driver({76, 10}, std::move(question));

    for (const char* theme_name : {"dark", "nord", "gruvbox_light"}) {
        ui_apply_stylesheet(driver.app(), theme_name);
        driver.present();

        const std::string snapshot = driver.snapshot_text();
        const tuinator::Rect bounds = question_ptr->bounds();
        const int top_line = snapshot_line_of(snapshot, "PERMISSION · RECALL");
        const int payload_line = snapshot_line_of(snapshot, "Transparent box warn lines");
        const int divider_line = snapshot_line_of(snapshot, "├");
        const int bar_line = snapshot_line_of(snapshot, "[n] Deny");
        const int deny_col = snapshot_col_of(snapshot, bar_line, "[n] Deny");
        // Transparent background matches main canvas
        TAIJI_TUI_CHECK(same_rgb(cell_bg_at(driver, bounds.x + 2, bounds.y + payload_line), ui_main_bg()));
        TAIJI_TUI_CHECK(same_rgb(cell_bg_at(driver, bounds.x + 4, bounds.y + divider_line), ui_main_bg()));
        TAIJI_TUI_CHECK(same_rgb(cell_bg_at(driver, bounds.x + deny_col, bounds.y + bar_line), ui_main_bg()));
        // Border & divider lines use the theme's warning/amber token
        TAIJI_TUI_CHECK(same_rgb(cell_fg_at(driver, bounds.x, bounds.y + top_line), ui_status_warn()));
        TAIJI_TUI_CHECK(same_rgb(cell_fg_at(driver, bounds.x + 4, bounds.y + divider_line), ui_status_warn()));
    }
    restore_process_theme();
}

TAIJI_TUI_TEST(permission_dialog_shows_staleness_indicator_when_old) {
    const std::time_t now = std::time(nullptr);
    const std::time_t two_hours_ago = now - 7200;
    std::tm utc{};
    gmtime_r(&two_hours_ago, &utc);
    char buf[32]{};
    std::strftime(buf, sizeof(buf), "%Y-%m-%dT%H:%M:%SZ", &utc);

    QuestionComposer::QuestionInfo old_q =
        real_permission_question("", "memory_remember", "Stale payload", "insight");
    old_q.created_at = buf;

    auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
    QuestionComposer* question_ptr = question.get();
    question_ptr->set_wrap_width(80);
    question_ptr->begin("req-stale", {old_q});
    tuinator::testing::AppDriver driver({80, 10}, std::move(question));
    driver.present();

    const std::string snapshot = driver.snapshot_text();
    const int top_line = snapshot_line_of(snapshot, "PERMISSION · REMEMBER");
    TAIJI_TUI_CHECK(top_line >= 0);
    TAIJI_TUI_CHECK(snapshot_line_of(snapshot, "pending · 2h ago") == top_line);

    // Fresh permission must NOT show staleness indicator.
    std::tm utc_now{};
    gmtime_r(&now, &utc_now);
    std::strftime(buf, sizeof(buf), "%Y-%m-%dT%H:%M:%SZ", &utc_now);
    QuestionComposer::QuestionInfo fresh_q =
        real_permission_question("", "memory_remember", "Fresh payload", "insight");
    fresh_q.created_at = buf;
    question_ptr->begin("req-fresh", {fresh_q});
    driver.present();
    TAIJI_TUI_CHECK(driver.snapshot_text().find("pending ·") == std::string::npos);
}

TAIJI_TUI_TEST(chat_input_bar_hides_phone_and_mic_in_permission_and_question_modes) {
    auto input = std::make_unique<tuinator::TextInput>();
    auto question = std::make_unique<QuestionComposer>(tuinator::Style{}, tuinator::Style{});
    QuestionComposer* question_ptr = question.get();
    auto prompt = std::make_unique<ComposerSwitch>(std::move(input), std::move(question));
    ComposerSwitch* prompt_ptr = prompt.get();

    auto bar = std::make_unique<ChatInputBar>();
    bar->set_composer(std::move(prompt));
    bar->set_mic(std::make_unique<SpeechMicButton>(tuinator::Style{}, tuinator::Style{}, tuinator::Style{}, [] {}));
    bar->set_call_button(
        std::make_unique<CallToggleButton>(tuinator::Style{}, tuinator::Style{}, tuinator::Style{}, [] {}));

    tuinator::testing::AppDriver driver({80, 18}, std::move(bar));
    driver.present();

    // 1. Normal composer shows phone and mic buttons.
    const std::string normal_snap = driver.snapshot_text();
    TAIJI_TUI_CHECK(normal_snap.find(kNfPhone) != std::string::npos);
    TAIJI_TUI_CHECK(normal_snap.find(kNfMicrophone) != std::string::npos);

    // 2. Permission box hides BOTH phone and mic buttons completely.
    prompt_ptr->show_question();
    question_ptr->set_wrap_width(76);
    question_ptr->begin("req-perm",
                        {real_permission_question("", "memory_remember", "hello memory", "insight")});
    driver.present();
    const std::string perm_snap = driver.snapshot_text();
    TAIJI_TUI_CHECK(perm_snap.find("Esc: skip") != std::string::npos);
    TAIJI_TUI_CHECK(perm_snap.find(kNfPhone) == std::string::npos);
    TAIJI_TUI_CHECK(perm_snap.find(kNfMicrophone) == std::string::npos);

    // 3. Question box (multiple-choice options) hides BOTH phone and mic buttons.
    question_ptr->begin("req-q", {question_with_custom_answer()});
    driver.present();
    const std::string q_snap = driver.snapshot_text();
    TAIJI_TUI_CHECK(q_snap.find(kNfPhone) == std::string::npos);
    TAIJI_TUI_CHECK(q_snap.find(kNfMicrophone) == std::string::npos);

    // 4. Question box (Custom answer input open) shows BOTH phone and mic on the input line.
    driver.app().focus_widget(question_ptr);
    open_custom_answer(driver);
    const std::string custom_snap = driver.snapshot_text();
    const int field_line = snapshot_line_of(custom_snap, ">");
    TAIJI_TUI_CHECK(field_line >= 0);
    TAIJI_TUI_CHECK(snapshot_line_of(custom_snap, kNfMicrophone) == field_line);
    TAIJI_TUI_CHECK(snapshot_line_of(custom_snap, kNfPhone) == field_line);
}
