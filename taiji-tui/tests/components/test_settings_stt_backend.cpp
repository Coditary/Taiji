#include "settings_modal.hpp"
#include "support/test_harness.hpp"
#include "ui_theme.hpp"

#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/render/canvas.hpp>
#include <tuinator/render/paint_context.hpp>

namespace {

std::string render_modal(SettingsModal& modal, int w = 110, int h = 40) {
    modal.layout({0, 0, w, h});
    tuinator::MemoryTerminalBackend backend({w, h});
    backend.init();
    backend.begin_frame();
    tuinator::Canvas canvas(backend);
    canvas.set_glyphs(tuinator::dark_theme().glyphs);
    tuinator::PaintContext ctx{canvas, tuinator::dark_theme()};
    modal.paint(ctx);
    backend.end_frame();
    return backend.snapshot();
}

void send_key(SettingsModal& modal, tuinator::Key key, char ch = 0, bool ctrl = false, bool shift = false) {
    tuinator::KeyPress kp{};
    kp.key = key;
    kp.character = ch;
    kp.ctrl = ctrl;
    kp.shift = shift;
    TAIJI_TUI_CHECK(modal.handle_event(kp));
}

} // namespace

TAIJI_TUI_TEST(settings_audio_section_is_speech_to_text_without_wuji_suffix) {
    SettingsModal modal(tuinator::dark_theme());
    modal.open();
    modal.select_category_for_test(SettingsModal::Category::Audio);
    const std::string snap = render_modal(modal);
    TAIJI_TUI_CHECK(snap.find("Speech-to-text") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("Speech-to-text (Wuji)") == std::string::npos);
}

TAIJI_TUI_TEST(settings_audio_shows_tts_section_and_driver_fields) {
    SettingsModal modal(tuinator::dark_theme());
    modal.open();
    SettingsModal::Draft d;
    d.tts_enabled = true;
    d.tts_backend = "wuji";
    d.tts_driver = "espeak";
    d.tts_driver_options = {"espeak"};
    d.tts_driver_labels = {"eSpeak NG (local TTS)"};
    d.tts_voice = "de";
    d.tts_active_backend = "wuji";
    modal.set_draft_for_test(d);
    modal.select_category_for_test(SettingsModal::Category::Audio);
    const std::string snap = render_modal(modal, 110, 90);
    TAIJI_TUI_CHECK(snap.find("Text-to-speech") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("TTS backend") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("eSpeak NG (local TTS)") != std::string::npos);
    for (int i = 0; i < 20; ++i) {
        send_key(modal, tuinator::Key::Down);
    }
    const std::string scrolled = render_modal(modal, 110, 90);
    TAIJI_TUI_CHECK(scrolled.find("TTS voice") != std::string::npos);
    TAIJI_TUI_CHECK(scrolled.find("Speech speed") != std::string::npos);
}

TAIJI_TUI_TEST(settings_audio_shows_stt_backend_and_manual_fields) {
    SettingsModal modal(tuinator::dark_theme());
    modal.open();
    modal.select_category_for_test(SettingsModal::Category::Audio);
    const std::string snap = render_modal(modal);
    TAIJI_TUI_CHECK(snap.find("Recording indicator") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("STT backend") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("STT base URL") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("STT command") != std::string::npos);
}

TAIJI_TUI_TEST(settings_audio_stt_backend_picker_applies_selection_on_enter) {
    SettingsModal modal(tuinator::dark_theme());
    modal.open();
    modal.layout({0, 0, 110, 40});
    modal.select_category_for_test(SettingsModal::Category::Audio);
    send_key(modal, tuinator::Key::Down);  // row 2: Recording indicator
    send_key(modal, tuinator::Key::Down);  // row 3: STT backend
    send_key(modal, tuinator::Key::Enter); // open STT backend picker
    send_key(modal, tuinator::Key::Down);  // move from auto -> wuji
    send_key(modal, tuinator::Key::Enter); // apply wuji
    const std::string snap = render_modal(modal);
    const auto row_pos = snap.find("STT backend");
    TAIJI_TUI_CHECK(row_pos != std::string::npos);
    const auto row_end = snap.find('\n', row_pos);
    const std::string row_line = snap.substr(row_pos, row_end == std::string::npos ? std::string::npos : row_end - row_pos);
    TAIJI_TUI_CHECK(row_line.find("wuji") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("STT base URL") == std::string::npos);
}

TAIJI_TUI_TEST(settings_audio_hides_irrelevant_fields_per_backend) {
    SettingsModal modal(tuinator::dark_theme());
    modal.open();
    modal.layout({0, 0, 110, 40});
    modal.select_category_for_test(SettingsModal::Category::Audio);
    send_key(modal, tuinator::Key::Down);  // Recording indicator
    send_key(modal, tuinator::Key::Down);  // STT backend

    // Switch auto -> wuji -> openai_compat
    send_key(modal, tuinator::Key::Enter);
    send_key(modal, tuinator::Key::Down);
    send_key(modal, tuinator::Key::Down);
    send_key(modal, tuinator::Key::Enter);
    std::string snap = render_modal(modal);
    TAIJI_TUI_CHECK(snap.find("STT base URL") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("API key env var") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("STT driver") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("STT command") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("Transcription quality") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("Trim silence") == std::string::npos);

    // Switch openai_compat -> command
    send_key(modal, tuinator::Key::Enter);
    send_key(modal, tuinator::Key::Down);
    send_key(modal, tuinator::Key::Enter);
    snap = render_modal(modal);
    TAIJI_TUI_CHECK(snap.find("STT command") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("STT base URL") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("Transcription quality") == std::string::npos);

    // Switch command -> browser
    send_key(modal, tuinator::Key::Enter);
    send_key(modal, tuinator::Key::Down);
    send_key(modal, tuinator::Key::Enter);
    snap = render_modal(modal);
    TAIJI_TUI_CHECK(snap.find("Transcription language") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("STT model") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("Capture device") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("Sample rate") == std::string::npos);
}

TAIJI_TUI_TEST(settings_audio_stt_model_picker_lists_and_selects_models) {
    SettingsModal modal(tuinator::dark_theme());
    modal.open();
    SettingsModal::Draft d = modal.draft_for_test();
    d.scope = "system";
    d.stt_enabled = true;
    d.stt_backend = "wuji";
    d.stt_active_backend = "wuji";
    d.stt_driver = "whisper";
    d.stt_driver_options = {"whisper"};
    d.stt_driver_labels = {"Whisper"};
    d.stt_model = "";
    d.stt_model_options = {"", "ggml-base.bin", "ggml-large-v3-turbo-q5_0.bin", "ggml-small-q5_1.bin", "ggml-tiny.bin"};
    modal.set_draft_for_test(d);
    modal.layout({0, 0, 110, 40});
    modal.select_category_for_test(SettingsModal::Category::Audio);

    // Navigate from Voice input enabled -> Recording indicator -> STT backend -> STT driver -> STT model.
    send_key(modal, tuinator::Key::Down);
    send_key(modal, tuinator::Key::Down);
    send_key(modal, tuinator::Key::Down);
    send_key(modal, tuinator::Key::Down);
    send_key(modal, tuinator::Key::Enter);
    std::string picker_snap = render_modal(modal);
    TAIJI_TUI_CHECK(picker_snap.find("ggml-base.bin") != std::string::npos);
    TAIJI_TUI_CHECK(picker_snap.find("ggml-small-q5_1.bin") != std::string::npos);

    // Pick ggml-base.bin (index 1).
    send_key(modal, tuinator::Key::Down);
    send_key(modal, tuinator::Key::Enter);
    const std::string snap = render_modal(modal);
    TAIJI_TUI_CHECK(snap.find("ggml-base.bin") != std::string::npos);
}
