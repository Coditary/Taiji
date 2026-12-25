#include <memory>
#include <string>

#include <tuinator/testing/app_driver.hpp>

#include "activity_log.hpp"
#include "support/test_harness.hpp"
#include "turn_metrics_note.hpp"
#include "ui_error.hpp"
#include "ui_theme.hpp"

namespace {

void send_click(tuinator::testing::AppDriver& driver, tuinator::Point pt) {
    tuinator::MouseEvent mouse;
    mouse.position = pt;
    mouse.button = tuinator::MouseButton::Left;
    mouse.action = tuinator::MouseAction::Press;
    mouse.left_pressed = true;
    driver.app().dispatch_event(mouse);
}

} // namespace

TAIJI_TUI_TEST(ui_error_maps_grpc_and_context_canceled_to_muted_cancellation) {
    const FormattedUiError grpc = format_ui_error("rpc error: code = Canceled desc = context canceled");
    TAIJI_TUI_CHECK(grpc.is_cancellation);
    TAIJI_TUI_CHECK(grpc.severity == UiErrorSeverity::Info);
    TAIJI_TUI_CHECK(grpc.icon == "⊘");
    TAIJI_TUI_CHECK(grpc.summary == "Stopped by user");
    TAIJI_TUI_CHECK(grpc.raw_detail.empty());

    const FormattedUiError ctx = format_ui_error("context canceled");
    TAIJI_TUI_CHECK(ctx.is_cancellation);
    TAIJI_TUI_CHECK(ctx.severity == UiErrorSeverity::Info);

    const FormattedUiError plain = format_ui_error("cancelled");
    TAIJI_TUI_CHECK(plain.is_cancellation);
    TAIJI_TUI_CHECK(is_ui_cancellation_error("rpc error: code = Canceled desc = context canceled"));
    TAIJI_TUI_CHECK(!is_ui_cancellation_error("connection refused"));
}

TAIJI_TUI_TEST(ui_error_maps_timeouts_and_unreachable_backends_with_hint) {
    const FormattedUiError timeout =
        format_ui_error("rpc error: code = DeadlineExceeded desc = context deadline exceeded", "Llama Local");
    TAIJI_TUI_CHECK(!timeout.is_cancellation);
    TAIJI_TUI_CHECK(timeout.severity == UiErrorSeverity::Warning);
    TAIJI_TUI_CHECK(timeout.icon == "⚠");
    TAIJI_TUI_CHECK(timeout.summary == "Connection to Llama Local timed out");
    TAIJI_TUI_CHECK(timeout.raw_detail.find("DeadlineExceeded") != std::string::npos);

    const FormattedUiError unreach =
        format_ui_error("Post \"http://127.0.0.1:8080/v1/chat\": dial tcp 127.0.0.1:8080: connect: connection refused",
                        "Llama Local");
    TAIJI_TUI_CHECK(!unreach.is_cancellation);
    TAIJI_TUI_CHECK(unreach.severity == UiErrorSeverity::Warning);
    TAIJI_TUI_CHECK(unreach.summary.find("Backend unreachable") != std::string::npos);
    TAIJI_TUI_CHECK(unreach.summary.find("Llama Local") != std::string::npos);
}

TAIJI_TUI_TEST(ui_error_hides_unknown_raw_backend_errors_behind_summary) {
    const std::string raw = "rpc error: code = Internal desc = panic: runtime error: invalid memory address";
    const FormattedUiError err = format_ui_error(raw, "Llama Local");
    TAIJI_TUI_CHECK(!err.is_cancellation);
    TAIJI_TUI_CHECK(err.severity == UiErrorSeverity::Error);
    TAIJI_TUI_CHECK(err.icon == "⚠");
    TAIJI_TUI_CHECK(err.summary == "Generation failed");
    TAIJI_TUI_CHECK(err.raw_detail == raw);
}

TAIJI_TUI_TEST(turn_metrics_note_renders_cancellation_and_expandable_error_details) {
    int toggles = 0;
    auto widget = std::make_unique<TurnMetricsNote>(tuinator::Theme{}, [](TurnMetricsNote::Action) {});
    TurnMetricsNote* note = widget.get();
    note->set_status_note("⊘ Stopped by user · 42 tok", UiErrorSeverity::Info);

    tuinator::testing::AppDriver driver({90, 5}, std::move(widget));
    driver.present();

    const std::string cancel_snap = driver.snapshot_text();
    TAIJI_TUI_CHECK(cancel_snap.find("⊘ Stopped by user · 42 tok") != std::string::npos);

    const std::string raw = "rpc error: code = DeadlineExceeded desc = context deadline exceeded";
    note->set_status_note("⚠ Connection to Llama Local timed out", UiErrorSeverity::Warning, raw, false,
                          [&]() { ++toggles; });
    driver.present();

    const std::string collapsed_snap = driver.snapshot_text();
    TAIJI_TUI_CHECK(collapsed_snap.find("⚠ Connection to Llama Local timed out") != std::string::npos);
    TAIJI_TUI_CHECK(collapsed_snap.find("Details (press 'd' to toggle raw error)") != std::string::npos);
    TAIJI_TUI_CHECK(collapsed_snap.find("DeadlineExceeded") == std::string::npos);

    const tuinator::Rect bounds = note->bounds();
    send_click(driver, {bounds.x + 4, bounds.y + 1});
    TAIJI_TUI_CHECK(toggles == 1);

    note->set_status_note("⚠ Connection to Llama Local timed out", UiErrorSeverity::Warning, raw, true,
                          [&]() { ++toggles; });
    driver.present();

    const std::string expanded_snap = driver.snapshot_text();
    TAIJI_TUI_CHECK(expanded_snap.find("▾ Details (press 'd' to toggle raw error)") != std::string::npos);
    TAIJI_TUI_CHECK(expanded_snap.find("DeadlineExceeded") != std::string::npos);
}

TAIJI_TUI_TEST(activity_log_cancel_replaces_generating_tail_with_terminal_node) {
    auto widget = std::make_unique<ActivityLog>(tuinator::Style{}, tuinator::Style{});
    ActivityLog* log = widget.get();
    log->set_wrap_width(80);
    log->set_pipeline_title("Taiji (qwen3.8_27b)");
    log->add_thought("kurzer gedanke", 120);
    log->set_generating_tail(true, "Generating response…");

    tuinator::testing::AppDriver driver({80, 10}, std::move(widget));
    driver.present();

    const std::string running_snap = driver.snapshot_text();
    TAIJI_TUI_CHECK(running_snap.find("Generating response…") != std::string::npos);

    log->finish_all();
    log->set_generating_tail(false, "");
    log->set_terminal_tail("⊘ Canceled before response", UiErrorSeverity::Info);
    driver.present();

    const std::string canceled_snap = driver.snapshot_text();
    TAIJI_TUI_CHECK(canceled_snap.find("Generating response…") == std::string::npos);
    TAIJI_TUI_CHECK(canceled_snap.find("⊘ Canceled before response") != std::string::npos);
    TAIJI_TUI_CHECK(canceled_snap.find("╰─") != std::string::npos);
    TAIJI_TUI_CHECK(canceled_snap.find("├─") != std::string::npos);
}

TAIJI_TUI_TEST(activity_log_renders_title_and_terminal_tail_without_entries) {
    auto widget = std::make_unique<ActivityLog>(tuinator::Style{}, tuinator::Style{});
    ActivityLog* log = widget.get();
    log->set_wrap_width(80);
    log->set_pipeline_title("Taiji (qwen3.8_27b)");
    log->set_terminal_tail("⊘ Permission denied (memory_remember)", UiErrorSeverity::Info);

    tuinator::testing::AppDriver driver({80, 6}, std::move(widget));
    driver.present();

    const std::string snap = driver.snapshot_text();
    TAIJI_TUI_CHECK(snap.find("╭─") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("Taiji (qwen3.8_27b)") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("╰─") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("⊘ Permission denied (memory_remember)") != std::string::npos);
}
