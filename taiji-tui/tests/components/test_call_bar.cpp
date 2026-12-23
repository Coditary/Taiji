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

tuinator::Rgb border_fg_for_call_state(ChatTextInput::CallState state, bool muted) {
    tuinator::TextInputOptions opts;
    opts.chrome = tuinator::TextInputChrome::Framed;
    ChatTextInput input(opts, tuinator::Style{}, tuinator::Style{});
    input.set_bottom_toolbar_rows(2);
    input.set_call_state(true, state, muted);
    input.layout({0, 0, 60, 5});
    tuinator::MemoryTerminalBackend backend({60, 5});
    backend.init();
    backend.begin_frame();
    tuinator::Canvas canvas(backend);
    canvas.set_glyphs(tuinator::dark_theme().glyphs);
    tuinator::PaintContext ctx{canvas, tuinator::dark_theme()};
    input.paint(ctx);
    backend.end_frame();
    return backend.cells()[2][0].style.foreground_rgb.value_or(tuinator::Rgb{});
}

} // namespace

TAIJI_TUI_TEST(call_toggle_button_sits_left_of_mic_and_hides_in_call_mode) {
    ChatInputBar bar;
    tuinator::TextInputOptions opts;
    opts.chrome = tuinator::TextInputChrome::Framed;
    auto composer = std::make_unique<MessageComposer>(opts, tuinator::Style{}, tuinator::Style{}, tuinator::dark_theme());
    auto* mc = composer.get();
    bar.set_composer(std::move(composer));

    auto mic = std::make_unique<SpeechMicButton>(tuinator::Style{}, tuinator::Style{}, tuinator::Style{}, []() {});
    auto* mic_ptr = mic.get();
    bar.set_mic(std::move(mic));

    auto call_btn = std::make_unique<CallToggleButton>(tuinator::Style{}, tuinator::Style{}, tuinator::Style{}, []() {});
    auto* call_ptr = call_btn.get();
    bar.set_call_button(std::move(call_btn));

    bar.layout({0, 0, 100, 6});
    TAIJI_TUI_CHECK(call_ptr->bounds().width > 0);
    TAIJI_TUI_CHECK(mic_ptr->bounds().width > 0);
    TAIJI_TUI_CHECK(call_ptr->bounds().x + call_ptr->bounds().width <= mic_ptr->bounds().x);

    mc->text_input()->set_call_state(true, ChatTextInput::CallState::Listening, false);
    bar.layout({0, 0, 100, 6});
    TAIJI_TUI_CHECK(call_ptr->bounds().width == 0);
    TAIJI_TUI_CHECK(mic_ptr->bounds().width == 0);
}

TAIJI_TUI_TEST(call_bar_renders_timer_state_controls_without_caption_in_prompt) {
    tuinator::TextInputOptions opts;
    opts.chrome = tuinator::TextInputChrome::Framed;
    MessageComposer composer(opts, tuinator::Style{}, tuinator::Style{}, tuinator::dark_theme());
    auto* input = composer.text_input();
    input->set_model_info("gemma4_26b-128k", "Llama Local");
    input->set_value("hidden draft text");
    input->set_call_state(true, ChatTextInput::CallState::Speaking, false);
    input->set_call_elapsed_seconds(134);
    input->set_call_caption("Sure, I'll check the logs");
    input->push_recording_level(0.75f);

    const std::string snap = render_widget(composer, 84, 6);
    TAIJI_TUI_CHECK(snap.find("CALL ACTIVE 02:14") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("[AI SPEAKING]") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("Sure, I'll check the logs") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("gemma4_26b-128k") != std::string::npos);
    TAIJI_TUI_CHECK(std::string(kNfPhoneOff) == u8"\U000F0DEF"); // nf-md-phone_off (not nf-md-bugle U+F0DB4)
    TAIJI_TUI_CHECK(snap.find(kNfHeadphones) != std::string::npos);
    TAIJI_TUI_CHECK(snap.find(kNfPhoneOff) != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("[Space] Mute") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("[Esc] Hang Up") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("hidden draft text") == std::string::npos);

    input->set_call_state(true, ChatTextInput::CallState::Listening, true);
    const std::string muted_snap = render_widget(composer, 84, 6);
    TAIJI_TUI_CHECK(muted_snap.find("[MUTED]") != std::string::npos);
    TAIJI_TUI_CHECK(muted_snap.find(kNfHeadphonesOff) != std::string::npos);
    TAIJI_TUI_CHECK(muted_snap.find(kNfPhoneOff) != std::string::npos);

    // Real audio-driven AI speaking waveform: zero levels stay flat (no fake sine wave).
    input->set_call_state(false, ChatTextInput::CallState::Idle, false);
    input->set_call_state(true, ChatTextInput::CallState::Speaking, false);
    const std::string quiet_ai_snap = render_widget(composer, 84, 6);
    TAIJI_TUI_CHECK(quiet_ai_snap.find("█") == std::string::npos);
    TAIJI_TUI_CHECK(quiet_ai_snap.find("▆") == std::string::npos);
    TAIJI_TUI_CHECK(quiet_ai_snap.find("▅") == std::string::npos);
}

TAIJI_TUI_TEST(call_bar_color_codes_listening_thinking_and_speaking) {
    const tuinator::Rgb listening = border_fg_for_call_state(ChatTextInput::CallState::Listening, false);
    const tuinator::Rgb thinking = border_fg_for_call_state(ChatTextInput::CallState::Thinking, false);
    const tuinator::Rgb speaking = border_fg_for_call_state(ChatTextInput::CallState::Speaking, false);
    TAIJI_TUI_CHECK(listening != thinking);
    TAIJI_TUI_CHECK(thinking != speaking);
    TAIJI_TUI_CHECK(listening != speaking);
}

TAIJI_TUI_TEST(call_bar_buttons_have_pill_bg_hover_and_click_handlers) {
    tuinator::TextInputOptions opts;
    opts.chrome = tuinator::TextInputChrome::Framed;
    MessageComposer composer(opts, tuinator::Style{}, tuinator::Style{}, tuinator::dark_theme());
    auto* input = composer.text_input();
    input->set_model_info("gemma4_26b-128k", "Llama Local");
    input->set_call_state(true, ChatTextInput::CallState::Listening, false);

    int mute_clicks = 0;
    int hangup_clicks = 0;
    composer.set_on_call_mute([&]() { mute_clicks++; });
    composer.set_on_call_hangup([&]() { hangup_clicks++; });

    composer.layout({0, 0, 84, 6});
    const tuinator::Rect mute_b = composer.call_mute_bounds();
    const tuinator::Rect hang_b = composer.call_hangup_bounds();
    TAIJI_TUI_CHECK(mute_b.width == 3 && hang_b.width == 3);
    TAIJI_TUI_CHECK(mute_b.x + mute_b.width <= hang_b.x);

    auto paint_cell_bg = [&](int x, int y) -> std::optional<tuinator::Rgb> {
        tuinator::MemoryTerminalBackend backend({84, 6});
        backend.init();
        backend.begin_frame();
        tuinator::Canvas canvas(backend);
        canvas.set_glyphs(tuinator::dark_theme().glyphs);
        tuinator::PaintContext ctx{canvas, tuinator::dark_theme()};
        composer.paint(ctx);
        backend.end_frame();
        return backend.cells()[static_cast<std::size_t>(y)][static_cast<std::size_t>(x)].style.background_rgb;
    };

    const auto idle_bg = paint_cell_bg(hang_b.x, hang_b.y);
    TAIJI_TUI_CHECK(idle_bg.has_value() && idle_bg.value() == ui_badge_bg());

    // Hover changes button background clearly.
    tuinator::MouseEvent move_ev{};
    move_ev.action = tuinator::MouseAction::Move;
    move_ev.button = tuinator::MouseButton::None;
    move_ev.position = {hang_b.x + 1, hang_b.y};
    composer.handle_event(move_ev);
    const auto hover_bg = paint_cell_bg(hang_b.x, hang_b.y);
    TAIJI_TUI_CHECK(hover_bg.has_value() && hover_bg.value() != idle_bg.value());

    // Click triggers callbacks on both buttons.
    tuinator::MouseEvent mute_click{};
    mute_click.action = tuinator::MouseAction::Release;
    mute_click.button = tuinator::MouseButton::Left;
    mute_click.position = {mute_b.x + 1, mute_b.y};
    composer.handle_event(mute_click);
    tuinator::MouseEvent hang_click{};
    hang_click.action = tuinator::MouseAction::Release;
    hang_click.button = tuinator::MouseButton::Left;
    hang_click.position = {hang_b.x + 1, hang_b.y};
    composer.handle_event(hang_click);
    TAIJI_TUI_CHECK(mute_clicks == 1);
    TAIJI_TUI_CHECK(hangup_clicks == 1);
}
