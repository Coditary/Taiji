#include <sstream>

#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/render/text.hpp>
#include <tuinator/testing/app_driver.hpp>
#include <tuinator/testing/cell_styles.hpp>
#include <tuinator/widgets/containers/scroll_view.hpp>

#include "activity_log.hpp"
#include "support/test_harness.hpp"
#include "ui_chat_column.hpp"
#include "ui_chat_spacing.hpp"
#include "ui_test_ids.hpp"
#include "ui_theme.hpp"

namespace {

constexpr tuinator::Rgb kFailedToolPanelBg{55, 38, 42};
constexpr tuinator::Rgb kFailedToolBadgeBg{78, 48, 48};
constexpr tuinator::Rgb kFailedToolLabelFg{250, 200, 200};

std::unique_ptr<ActivityLog> make_failed_remember_log() {
    tuinator::Style muted;
    muted.foreground_rgb = tuinator::rgb(140, 145, 160);
    tuinator::Style active;
    active.foreground_rgb = tuinator::rgb(220, 225, 240);
    auto log = std::make_unique<ActivityLog>(active, muted);
    ui_set_tool_expand_display(true, true, "pretty", "text");
    log->set_wrap_width(64);
    log->start_tool("memory_remember", R"({"kind":"preference","text":"Leonard"})", false, false, "", "");
    log->finish_tool("memory_remember", "error: recall_text is required", "", 0);
    return log;
}

void click_activity_log_header(tuinator::testing::AppDriver& driver) {
    tuinator::Widget& widget = driver.require(taiji::ui::test_id::kActivityLog);
    const tuinator::Rect bounds = widget.bounds();
    const tuinator::Point at{bounds.x + 6, bounds.y};
    tuinator::MouseEvent press;
    press.position = at;
    press.button = tuinator::MouseButton::Left;
    press.action = tuinator::MouseAction::Press;
    press.left_pressed = true;
    driver.app().dispatch_event(press);
    tuinator::MouseEvent release = press;
    release.action = tuinator::MouseAction::Release;
    release.left_pressed = false;
    driver.app().dispatch_event(release);
}

bool uses_only_main_background(const tuinator::testing::RegionStyleAnalysis& analysis, tuinator::Rgb main_bg) {
    if (!analysis.uniform_background) {
        return false;
    }
    for (const tuinator::Rgb& bg : analysis.distinct_backgrounds) {
        if (bg != main_bg) {
            return false;
        }
    }
    return analysis.left_background.has_value() && *analysis.left_background == main_bg &&
           analysis.right_background.has_value() && *analysis.right_background == main_bg;
}

} // namespace

/// Failed tool rows (header + expanded parameters/result) should use the normal chat panel
/// background, not the red failure tint (activity_log failed_style_ / failed_body_style_).
TAIJI_TUI_TEST(activity_log_failed_tool_uses_main_background_when_expanded) {
    auto log = make_failed_remember_log();
    log->layout({0, 0, 72, 20});
    tuinator::testing::AppDriver driver({72, 20}, std::move(log));
    ui_apply_stylesheet(driver.app(), "dark");
    const tuinator::Rgb main_bg = ui_main_bg();
    click_activity_log_header(driver);
    driver.present();

    const std::string snapshot = driver.snapshot_text();
    TAIJI_TUI_CHECK(snapshot.find("Parameters") != std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("recall_text") != std::string::npos);

    const tuinator::testing::RegionStyleAnalysis analysis =
        driver.analyze_selector(taiji::ui::test_id::kActivityLog);
    TAIJI_TUI_CHECK(analysis.cells_sampled > 0);
    TAIJI_TUI_CHECK(uses_only_main_background(analysis, main_bg));

    for (const tuinator::Rgb& bg : analysis.distinct_backgrounds) {
        TAIJI_TUI_CHECK(bg != kFailedToolPanelBg);
        TAIJI_TUI_CHECK(bg != kFailedToolBadgeBg);
    }
}

int display_col_of(const std::string& line, const std::string& glyph) {
    const std::size_t pos = line.find(glyph);
    if (pos == std::string::npos) {
        return -1;
    }
    return tuinator::text_display_width(line.substr(0, pos));
}

/// Expanded body trunk (│) stays in the same column as the row's ├, not shifted into the text.
TAIJI_TUI_TEST(activity_log_expanded_tree_bar_aligns_with_branch) {
    auto log = make_failed_remember_log();
    log->layout({0, 0, 72, 16});
    tuinator::testing::AppDriver driver({72, 16}, std::move(log));
    ui_apply_stylesheet(driver.app(), "dark");
    click_activity_log_header(driver);
    driver.present();

    int branch_col = -1;
    int bar_col = -1;
    std::string line;
    std::istringstream snapshot(driver.snapshot_text());
    while (std::getline(snapshot, line)) {
        if (branch_col < 0) {
            for (const char* glyph : {"├", "╰", "╭"}) {
                if (line.find(glyph) != std::string::npos) {
                    branch_col = display_col_of(line, glyph);
                    break;
                }
            }
        }
        if (bar_col < 0 && line.find("Parameters") != std::string::npos) {
            bar_col = display_col_of(line, "│");
        }
    }
    TAIJI_TUI_CHECK(branch_col >= 0);
    TAIJI_TUI_CHECK(bar_col == branch_col);
}

/// Tree branch glyphs (├─, │) stay muted; failure color is only on ✗ and the tool title text.
TAIJI_TUI_TEST(activity_log_failed_tool_tree_branches_are_not_failure_colored) {
    auto log = make_failed_remember_log();
    log->layout({0, 0, 72, 4});
    tuinator::testing::AppDriver driver({72, 4}, std::move(log));
    ui_apply_stylesheet(driver.app(), "dark");
    driver.present();

    const tuinator::Widget& widget = driver.require(taiji::ui::test_id::kActivityLog);
    const tuinator::Rect bounds = widget.bounds();
    const tuinator::Rect branch_column{bounds.x, bounds.y, 2, 1};
    const tuinator::testing::RegionStyleAnalysis branch =
        tuinator::testing::analyze_region(driver.backend(), branch_column);
    TAIJI_TUI_CHECK(branch.cells_sampled > 0);
    for (const tuinator::Rgb& fg : branch.distinct_foregrounds) {
        TAIJI_TUI_CHECK(fg != kFailedToolLabelFg);
    }
}

TAIJI_TUI_TEST(activity_log_truncates_huge_search_result_when_expanded) {
    tuinator::Style muted;
    muted.foreground_rgb = tuinator::rgb(140, 145, 160);
    tuinator::Style active;
    active.foreground_rgb = tuinator::rgb(220, 225, 240);
    auto log = std::make_unique<ActivityLog>(active, muted);
    ui_set_tool_expand_display(true, true, "pretty", "text");
    log->set_wrap_width(64);
    log->layout({0, 0, 72, 24});
    std::string huge(200000, 'a');
    huge += "\nunique-tail-marker";
    log->start_tool("workspace_find", "{}", false, false, "", "");
    log->finish_tool("workspace_find", huge, "", 12);
    tuinator::testing::AppDriver driver({72, 24}, std::move(log));
    ui_apply_stylesheet(driver.app(), "dark");
    click_activity_log_header(driver);
    driver.present();
    const std::string snapshot = driver.snapshot_text();
    TAIJI_TUI_CHECK(snapshot.find("bytes truncated for display") != std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("unique-tail-marker") == std::string::npos);
}

/// A tall activity log scrolled to the end shows the last rows, not the first.
TAIJI_TUI_TEST(activity_log_scrolled_viewport_shows_the_tail) {
    tuinator::Style muted;
    muted.foreground_rgb = tuinator::rgb(140, 145, 160);
    tuinator::Style active;
    active.foreground_rgb = tuinator::rgb(220, 225, 240);
    auto log = std::make_unique<ActivityLog>(active, muted);
    log->set_wrap_width(48);
    log->set_trace_mode(ActivityTraceMode::Subtree);
    for (int i = 0; i < 12; ++i) {
        const std::string name = "toolrow" + std::to_string(i);
        log->start_tool(name, "", false, false, "", "");
        log->finish_tool(name, "ok", "", 1);
    }

    tuinator::ScrollViewOptions options;
    options.width = 60;
    options.height = 3;
    tuinator::ScrollView scroll(std::move(log), options);
    scroll.layout({0, 0, 60, 3});
    scroll.scroll_to(0, scroll.max_scroll_y());

    tuinator::MemoryTerminalBackend backend({60, 3});
    backend.init();
    backend.begin_frame();
    tuinator::Canvas canvas(backend);
    const tuinator::Theme theme = tuinator::dark_theme();
    canvas.set_glyphs(theme.glyphs);
    tuinator::PaintContext ctx{canvas, theme};
    scroll.paint(ctx);
    backend.end_frame();

    const std::string snapshot = backend.snapshot();
    TAIJI_TUI_CHECK(snapshot.find("toolrow11") != std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("toolrow0") == std::string::npos);
}

std::unique_ptr<ActivityLog> make_activity_log() {
    tuinator::Style muted;
    muted.foreground_rgb = tuinator::rgb(140, 145, 160);
    tuinator::Style active;
    active.foreground_rgb = tuinator::rgb(220, 225, 240);
    auto log = std::make_unique<ActivityLog>(active, muted);
    log->set_wrap_width(64);
    ui_set_chat_stream_panel_width(0);
    ui_set_chat_stream_max_cols(0);
    return log;
}

TAIJI_TUI_TEST(activity_log_running_tool_is_not_labeled_thinking) {
    auto log = make_activity_log();
    log->start_tool("grep", R"({"pattern":"theme"})", false, false, "", "");
    const std::string label = log->running_label();
    TAIJI_TUI_CHECK(label.find("Thinking") == std::string::npos);
    TAIJI_TUI_CHECK(label.find("Denken") == std::string::npos);
    TAIJI_TUI_CHECK(label.find("grep") != std::string::npos);

    log->finish_tool("grep", "ok", "", 40);
    log->start_tool("list_dir", R"({"path":"."})", false, false, "", "");
    const std::string again = log->running_label();
    TAIJI_TUI_CHECK(again.find("list_dir") != std::string::npos);
    TAIJI_TUI_CHECK(again.find("Thinking") == std::string::npos);
}

TAIJI_TUI_TEST(activity_log_click_shows_the_thought_while_it_streams) {
    auto owned = make_activity_log();
    ActivityLog* log = owned.get();
    log->begin_thinking();
    log->append_thinking("alpha plan");
    const std::string live = log->running_label();
    TAIJI_TUI_CHECK(live.find("0ms") != std::string::npos);
    TAIJI_TUI_CHECK(live.find("Thinking") != std::string::npos || live.find("Denkt") != std::string::npos);
    tuinator::testing::AppDriver driver({72, 16}, std::move(owned));
    driver.present();
    click_activity_log_header(driver);
    driver.present();

    std::string snapshot = driver.snapshot_text();
    TAIJI_TUI_CHECK(snapshot.find("alpha plan") != std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("0") != std::string::npos);

    log->append_thinking(" and beta");
    driver.present();
    snapshot = driver.snapshot_text();
    TAIJI_TUI_CHECK(snapshot.find("alpha plan and beta") != std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("list_dir") == std::string::npos);
}

TAIJI_TUI_TEST(activity_log_keeps_a_later_thought_and_its_duration) {
    auto owned = make_activity_log();
    ActivityLog* log = owned.get();
    log->begin_thinking();
    log->append_thinking("first pass");
    log->add_thought("first pass", 800);
    log->add_thought("second plan", 12000);
    log->set_layout_row_gap(0);
    tuinator::testing::AppDriver driver({72, 16}, std::move(owned));
    driver.present();

    const std::string headers = driver.snapshot_text();
    TAIJI_TUI_CHECK(headers.find("12") != std::string::npos);
    TAIJI_TUI_CHECK(headers.find("800") != std::string::npos);

    tuinator::Widget& widget = driver.require(taiji::ui::test_id::kActivityLog);
    const tuinator::Rect bounds = widget.bounds();
    tuinator::MouseEvent press;
    press.position = {bounds.x + 6, bounds.y + 1};
    press.button = tuinator::MouseButton::Left;
    press.action = tuinator::MouseAction::Press;
    press.left_pressed = true;
    driver.app().dispatch_event(press);
    tuinator::MouseEvent release = press;
    release.action = tuinator::MouseAction::Release;
    release.left_pressed = false;
    driver.app().dispatch_event(release);
    driver.present();
    const std::string opened = driver.snapshot_text();
    TAIJI_TUI_CHECK(opened.find("second plan") != std::string::npos);
    TAIJI_TUI_CHECK(opened.find("first pass") == std::string::npos);
}

TAIJI_TUI_TEST(generating_status_hides_once_the_reply_is_visible) {
    TAIJI_TUI_CHECK(!ActivityLog::show_generating_status("Na klar!"));
    TAIJI_TUI_CHECK(!ActivityLog::show_generating_status("Der letzte Leuchtturmwärter"));
}

TAIJI_TUI_TEST(generating_status_stays_while_the_reply_is_blank) {
    TAIJI_TUI_CHECK(ActivityLog::show_generating_status(""));
    TAIJI_TUI_CHECK(ActivityLog::show_generating_status("  \n\t"));
}

TAIJI_TUI_TEST(activity_log_generating_tail_does_not_repeat_the_reply) {
    auto owned = make_activity_log();
    ActivityLog* log = owned.get();
    log->start_tool("grep", "{}", false, false, "", "");
    log->finish_tool("grep", "ok", "", 10);
    log->set_layout_row_gap(0);
    log->set_generating_tail(ActivityLog::show_generating_status("Na klar!"), "Generating response...");
    tuinator::testing::AppDriver driver({72, 12}, std::move(owned));
    driver.present();
    const std::string snapshot = driver.snapshot_text();
    TAIJI_TUI_CHECK(snapshot.find("Na klar!") == std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("Generating response") == std::string::npos);
}

TAIJI_TUI_TEST(activity_log_formats_duration_in_ms_s_m_h) {
    TAIJI_TUI_CHECK(ActivityLog::format_duration(0) == "0ms");
    TAIJI_TUI_CHECK(ActivityLog::format_duration(850) == "850ms");
    TAIJI_TUI_CHECK(ActivityLog::format_duration(1500) == "1.5s");
    TAIJI_TUI_CHECK(ActivityLog::format_duration(12000) == "12s");
    TAIJI_TUI_CHECK(ActivityLog::format_duration(90000) == "1m 30s");
    TAIJI_TUI_CHECK(ActivityLog::format_duration(120000) == "2m");
    TAIJI_TUI_CHECK(ActivityLog::format_duration(3720000) == "1h 2m");
}

TAIJI_TUI_TEST(activity_log_unwraps_tool_search_ask_user_into_question_leaves) {
    auto owned = make_activity_log();
    ActivityLog* log = owned.get();
    log->set_pipeline_title("Taiji (qwen3.8_27b)");
    log->set_layout_row_gap(0);
    const std::string wrapped_args =
        R"json({"name":"ask_user","args_json":"{\"questions\":[{\"header\":\"Nächster Schritt\",\"question\":\"Was nun?\"},{\"header\":\"Back-Zeit\",\"question\":\"Wann backst du?\"}]}"})json";
    const std::string obs_text =
        R"json(User has answered your questions: "Was nun?"="Einkaufsliste", "Wann backst du?"="Nächste Woche". Continue with these answers in mind.)json";
    log->start_tool("tool_search", wrapped_args, false, false, "", "");
    log->finish_tool("tool_search", obs_text, "", 1200);

    tuinator::testing::AppDriver driver({80, 12}, std::move(owned));
    ui_apply_stylesheet(driver.app(), "dark");
    driver.present();
    const std::string snapshot = driver.snapshot_text();

    // Must NOT render raw tool_search or args_json wrapper or "?" prefix.
    TAIJI_TUI_CHECK(snapshot.find("tool_search") == std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("args_json") == std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("? Nächster Schritt") == std::string::npos);

    // Must render BOTH questions in chronological order using "Question <Header> → <Answer>".
    const std::size_t first_pos = snapshot.find("Question Nächster Schritt → Einkaufsliste");
    const std::size_t second_pos = snapshot.find("Question Back-Zeit → Nächste Woche");
    TAIJI_TUI_CHECK(first_pos != std::string::npos);
    TAIJI_TUI_CHECK(second_pos != std::string::npos);
    TAIJI_TUI_CHECK(first_pos < second_pos);
}

TAIJI_TUI_TEST(activity_log_renders_multiline_question_terminal_tail_as_tree_leaves) {
    auto owned = make_activity_log();
    ActivityLog* log = owned.get();
    log->set_pipeline_title("Taiji (qwen3.8_27b)");
    log->set_layout_row_gap(0);
    log->set_terminal_tail("Question Nächster Schritt → Einkaufsliste\nQuestion Back-Zeit → Nächste Woche",
                           UiErrorSeverity::Info);

    tuinator::testing::AppDriver driver({80, 10}, std::move(owned));
    ui_apply_stylesheet(driver.app(), "dark");
    driver.present();
    const std::string snapshot = driver.snapshot_text();

    const std::size_t first_pos = snapshot.find("├─ Question Nächster Schritt → Einkaufsliste");
    const std::size_t second_pos = snapshot.find("╰─ Question Back-Zeit → Nächste Woche");
    TAIJI_TUI_CHECK(first_pos != std::string::npos);
    TAIJI_TUI_CHECK(second_pos != std::string::npos);
    TAIJI_TUI_CHECK(first_pos < second_pos);
}

TAIJI_TUI_TEST(activity_log_reports_has_question_entry_for_deduplication) {
    auto owned = make_activity_log();
    ActivityLog* log = owned.get();
    TAIJI_TUI_CHECK(!log->has_question_entry());

    log->start_tool("grep", "{}", false, false, "", "");
    log->finish_tool("grep", "ok", "", 10);
    TAIJI_TUI_CHECK(!log->has_question_entry());

    const std::string args =
        R"json({"questions":[{"header":"Anfänger-Fehler","question":"Welche Fehler?"}]})json";
    const std::string obs =
        R"json(User has answered your questions: "Welche Fehler?"="Sauerteig ist nicht aktiv genug". Continue with these answers in mind.)json";
    log->finish_question(args, obs, 9500);
    TAIJI_TUI_CHECK(log->has_question_entry());

    log->clear();
    TAIJI_TUI_CHECK(!log->has_question_entry());
}
