#include "support/test_harness.hpp"
#include "turn_metrics_note.hpp"
#include "ui_theme.hpp"

#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/render/canvas.hpp>
#include <tuinator/render/paint_context.hpp>

namespace {

std::string render_note(TurnMetricsNote& note, int w = 80, int h = 1) {
    note.layout({0, 0, w, h});
    tuinator::MemoryTerminalBackend backend({w, h});
    backend.init();
    backend.begin_frame();
    tuinator::Canvas canvas(backend);
    canvas.set_glyphs(tuinator::dark_theme().glyphs);
    tuinator::PaintContext ctx{canvas, tuinator::dark_theme()};
    note.paint(ctx);
    backend.end_frame();
    return backend.snapshot();
}

} // namespace

TAIJI_TUI_TEST(turn_metrics_note_renders_and_clicks_speaker_action) {
    TurnMetricsNote::Action last = TurnMetricsNote::Action::Copy;
    int calls = 0;
    TurnMetricsNote note(tuinator::dark_theme(), [&](TurnMetricsNote::Action a) {
        last = a;
        ++calls;
    });
    note.set_content("1.2s", true, 0, 1, "Taiji", "local");
    note.set_actions_hover(true);
    const std::string snap = render_note(note, 80, 1);
    // Font Awesome volume-up glyph U+F028
    TAIJI_TUI_CHECK(snap.find("\xEF\x80\xA8") != std::string::npos);

    // Clicking the speaker glyph triggers Action::Speak.
    const int speak_x = note.speak_x_for_test();
    tuinator::MouseEvent press{};
    press.action = tuinator::MouseAction::Press;
    press.button = tuinator::MouseButton::Left;
    press.position = {speak_x, 0};
    TAIJI_TUI_CHECK(note.handle_event(press));
    TAIJI_TUI_CHECK(calls == 1);
    TAIJI_TUI_CHECK(last == TurnMetricsNote::Action::Speak);

    // When speaking without hover, stop glyph U+F04D stays visible.
    note.set_actions_hover(false);
    note.set_speaking(true);
    const std::string speaking_snap = render_note(note, 80, 1);
    TAIJI_TUI_CHECK(speaking_snap.find("\xEF\x81\x8D") != std::string::npos);

    // With multiple versions ("< 1/2 >"), clicking the painted speaker glyph still fires Action::Speak.
    calls = 0;
    last = TurnMetricsNote::Action::Copy;
    note.set_speaking(false);
    note.set_content("1.2s", true, 0, 2, "Taiji", "local");
    note.set_actions_hover(true);
    (void)render_note(note, 80, 1);
    press.position = {note.speak_x_for_test(), 0};
    TAIJI_TUI_CHECK(note.handle_event(press));
    TAIJI_TUI_CHECK(calls == 1);
    TAIJI_TUI_CHECK(last == TurnMetricsNote::Action::Speak);
}
