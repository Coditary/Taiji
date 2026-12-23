#include "chat_input.hpp"
#include "chat_input_bar.hpp"
#include "message_composer.hpp"
#include "speech_mic_button.hpp"
#include "support/test_harness.hpp"
#include "ui_theme.hpp"

#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/render/canvas.hpp>
#include <tuinator/render/paint_context.hpp>

#include <string>

namespace {

std::string render_widget(tuinator::Widget& w, int width, int height) {
    w.layout({0, 0, width, height});
    tuinator::MemoryTerminalBackend backend({width, height});
    backend.init();
    backend.begin_frame();
    tuinator::Canvas canvas(backend);
    canvas.set_glyphs(tuinator::dark_theme().glyphs);
    tuinator::PaintContext ctx{canvas, tuinator::dark_theme()};
    w.paint(ctx);
    backend.end_frame();
    return backend.snapshot();
}

bool contains_bar_glyph(const std::string& text) {
    static constexpr const char* kBars[] = {"▁", "▂", "▃", "▄", "▅", "▆", "▇", "█"};
    for (const char* b : kBars) {
        if (text.find(b) != std::string::npos) {
            return true;
        }
    }
    return false;
}

} // namespace

TAIJI_TUI_TEST(speech_mic_idle_vs_recording_meter_and_timer) {
    tuinator::Style s;
    SpeechMicButton mic(s, s, s, []() {});

    const int idle_w = mic.preferred_size().width;
    const std::string idle_snap = render_widget(mic, idle_w, 1);
    TAIJI_TUI_CHECK(idle_snap.find("0:00") == std::string::npos);
    TAIJI_TUI_CHECK(!contains_bar_glyph(idle_snap));

    mic.set_recording(true);
    mic.set_elapsed_seconds(65);
    mic.set_level(0.0f, false);
    mic.set_level(0.75f, true);
    const int rec_w = mic.preferred_size().width;
    TAIJI_TUI_CHECK(rec_w > idle_w);
    const std::string rec_snap = render_widget(mic, rec_w, 1);
    TAIJI_TUI_CHECK(rec_snap.find("1:05") != std::string::npos);
    TAIJI_TUI_CHECK(contains_bar_glyph(rec_snap));
    TAIJI_TUI_CHECK(mic.speaking());
    // High level must produce a glyph above the quiet baseline bar ▁.
    TAIJI_TUI_CHECK(rec_snap.find("▆") != std::string::npos || rec_snap.find("▇") != std::string::npos ||
                    rec_snap.find("█") != std::string::npos);

    // Stopping resets timer and collapses width back to idle.
    mic.set_recording(false);
    TAIJI_TUI_CHECK(!mic.speaking());
    TAIJI_TUI_CHECK(mic.preferred_size().width == idle_w);
}

TAIJI_TUI_TEST(speech_mic_recording_layout_does_not_overlap_submit) {
    ChatInputBar bar;
    tuinator::TextInputOptions opts;
    opts.chrome = tuinator::TextInputChrome::Framed;
    auto composer = std::make_unique<MessageComposer>(opts, tuinator::Style{}, tuinator::Style{}, tuinator::dark_theme());
    auto* mc = composer.get();
    bar.set_composer(std::move(composer));

    auto mic = std::make_unique<SpeechMicButton>(tuinator::Style{}, tuinator::Style{}, tuinator::Style{}, []() {});
    auto* mic_ptr = mic.get();
    bar.set_mic(std::move(mic));

    mic_ptr->set_recording(true);
    mic_ptr->set_elapsed_seconds(12);
    mic_ptr->set_level(0.5f, true);
    bar.layout({0, 0, 100, 6});

    const tuinator::Rect submit_b = mc->submit_bounds();
    const tuinator::Rect mic_b = mic_ptr->bounds();
    TAIJI_TUI_CHECK(mic_b.width > 0);
    TAIJI_TUI_CHECK(mic_b.x + mic_b.width <= submit_b.x);

    // Visual recording mode keeps the mic button visible right beside Send (compact, no timer/bars duplication).
    mc->text_input()->set_recording_state(true, true);
    mc->text_input()->set_recording_visual_mode(true);
    mc->text_input()->set_recording_elapsed_seconds(12);
    bar.layout({0, 0, 100, 6});
    const tuinator::Rect visual_submit_b = mc->submit_bounds();
    const tuinator::Rect visual_mic_b = mic_ptr->bounds();
    TAIJI_TUI_CHECK(visual_mic_b.width > 0);
    TAIJI_TUI_CHECK(visual_mic_b.x + visual_mic_b.width <= visual_submit_b.x);
    const std::string visual_mic_snap = render_widget(*mic_ptr, visual_mic_b.width, 1);
    TAIJI_TUI_CHECK(visual_mic_snap.find("0:12") == std::string::npos);
    TAIJI_TUI_CHECK(!contains_bar_glyph(visual_mic_snap));
}

TAIJI_TUI_TEST(chat_input_border_highlights_while_speaking) {
    tuinator::TextInputOptions opts;
    opts.chrome = tuinator::TextInputChrome::Framed;
    ChatTextInput input(opts, tuinator::Style{}, tuinator::Style{});
    input.set_bottom_toolbar_rows(2);

    auto paint_border_fg = [&]() -> tuinator::Rgb {
        input.layout({0, 0, 40, 5});
        tuinator::MemoryTerminalBackend backend({40, 5});
        backend.init();
        backend.begin_frame();
        tuinator::Canvas canvas(backend);
        canvas.set_glyphs(tuinator::dark_theme().glyphs);
        tuinator::PaintContext ctx{canvas, tuinator::dark_theme()};
        input.paint(ctx);
        backend.end_frame();
        return backend.cells()[2][0].style.foreground_rgb.value_or(tuinator::Rgb{});
    };

    const tuinator::Rgb idle_fg = paint_border_fg();
    input.set_recording_state(true, false);
    const tuinator::Rgb listening_fg = paint_border_fg();
    input.set_recording_state(true, true);
    const tuinator::Rgb speaking_fg = paint_border_fg();

    TAIJI_TUI_CHECK(idle_fg != speaking_fg);
    TAIJI_TUI_CHECK(listening_fg != speaking_fg);
}

TAIJI_TUI_TEST(message_composer_visual_recording_mode_keeps_normal_toolbar_without_esc_hint) {
    tuinator::TextInputOptions opts;
    opts.chrome = tuinator::TextInputChrome::Framed;
    MessageComposer composer(opts, tuinator::Style{}, tuinator::Style{}, tuinator::dark_theme());
    auto* input = composer.text_input();
    input->set_model_info("qwen38-flash-next-iq3", "Colibri Local");
    input->set_value("draft text hidden in visual mode");
    input->set_recording_state(true, true);
    input->set_recording_visual_mode(true);
    input->set_recording_elapsed_seconds(15);
    input->push_recording_level(0.1f);
    input->push_recording_level(0.85f);
    input->push_recording_level(0.45f);

    const std::string snap = render_widget(composer, 80, 6);
    TAIJI_TUI_CHECK(snap.find("● REC 0:15") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("[Esc] Cancel") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("[↵]") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("Send") != std::string::npos);
    TAIJI_TUI_CHECK(composer.plus_bounds().width > 0);
    TAIJI_TUI_CHECK(composer.model_trigger_bounds().width > 0);
    TAIJI_TUI_CHECK(composer.submit_bounds().width > 0);
    TAIJI_TUI_CHECK(snap.find("draft text hidden in visual mode") == std::string::npos);
    TAIJI_TUI_CHECK(contains_bar_glyph(snap));

    // In text mode, ● REC 0:15 stays on the top border while the draft text remains visible!
    input->set_recording_visual_mode(false);
    const std::string text_snap = render_widget(composer, 80, 6);
    TAIJI_TUI_CHECK(text_snap.find("● REC 0:15") != std::string::npos);
    TAIJI_TUI_CHECK(text_snap.find("draft text hidden in visual mode") != std::string::npos);
    TAIJI_TUI_CHECK(text_snap.find("[Esc] Cancel") == std::string::npos);
}

