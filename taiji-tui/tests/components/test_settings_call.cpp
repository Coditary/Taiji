#include "settings_modal.hpp"
#include "support/test_harness.hpp"

#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/render/canvas.hpp>
#include <tuinator/render/paint_context.hpp>

namespace {

std::string render_modal(SettingsModal& modal, int w = 110, int h = 90) {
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

TAIJI_TUI_TEST(settings_call_is_separate_section_inside_audio) {
    SettingsModal modal(tuinator::dark_theme());
    modal.open_surface(SettingsModal::Surface::Personal);
    SettingsModal::Draft d = modal.draft_for_test();
    d.stt_backend = "browser";
    d.tts_backend = "browser";
    d.call_enabled = true;
    d.call_voice_prompt = true;
    d.call_tool_chime = true;
    d.call_silence_ms = 700;
    d.call_barge_in = "auto";
    d.call_echo_cooldown_ms = 550;
    modal.set_draft_for_test(d);
    modal.select_category_for_test(SettingsModal::Category::Audio);

    const std::string snap = render_modal(modal, 110, 60);
    // Audio category contains three distinct sections in order: STT, TTS, Voice calls.
    const auto stt_pos = snap.find("Speech-to-text");
    const auto tts_pos = snap.find("Text-to-speech");
    const auto call_pos = snap.find("Voice calls");
    TAIJI_TUI_CHECK(stt_pos != std::string::npos);
    TAIJI_TUI_CHECK(tts_pos != std::string::npos);
    TAIJI_TUI_CHECK(call_pos != std::string::npos);
    TAIJI_TUI_CHECK(stt_pos < tts_pos);
    TAIJI_TUI_CHECK(tts_pos < call_pos);

    // Every call field appears strictly AFTER the Voice calls section header.
    const auto enabled_pos = snap.find("Voice calls enabled");
    const auto prompt_pos = snap.find("Voice system prompt");
    const auto chime_pos = snap.find("Tool activity chime");
    const auto silence_pos = snap.find("End-of-speech pause");
    const auto barge_pos = snap.find("Barge-in");
    const auto cooldown_pos = snap.find("Echo cooldown");
    TAIJI_TUI_CHECK(enabled_pos != std::string::npos && enabled_pos > call_pos);
    TAIJI_TUI_CHECK(prompt_pos != std::string::npos && prompt_pos > call_pos);
    TAIJI_TUI_CHECK(chime_pos != std::string::npos && chime_pos > call_pos);
    TAIJI_TUI_CHECK(silence_pos != std::string::npos && silence_pos > call_pos);
    TAIJI_TUI_CHECK(barge_pos != std::string::npos && barge_pos > call_pos);
    TAIJI_TUI_CHECK(cooldown_pos != std::string::npos && cooldown_pos > call_pos);
}

TAIJI_TUI_TEST(settings_call_section_edits_fields_inside_audio) {
    SettingsModal modal(tuinator::dark_theme());
    modal.open_surface(SettingsModal::Surface::Personal);
    SettingsModal::Draft d = modal.draft_for_test();
    d.stt_backend = "browser";
    d.tts_backend = "browser";
    d.call_enabled = true;
    d.call_barge_in = "auto";
    modal.set_draft_for_test(d);
    modal.select_category_for_test(SettingsModal::Category::Audio);
    modal.layout({0, 0, 110, 60});

    // With stt_backend=browser (4 rows: enabled, indicator, backend, language)
    // and tts_backend=browser (4 rows: enabled, backend, voice, language, speed = 5 rows),
    // total before call_enabled = 9 interactive rows.
    for (int i = 0; i < 9; ++i) {
        send_key(modal, tuinator::Key::Down);
    }
    send_key(modal, tuinator::Key::Enter);
    TAIJI_TUI_CHECK(!modal.draft_for_test().call_enabled);

    // Move to Barge-in (call_voice_prompt, call_tool_chime, call_silence_ms, call_barge_in = +4).
    for (int i = 0; i < 4; ++i) {
        send_key(modal, tuinator::Key::Down);
    }
    send_key(modal, tuinator::Key::Right);
    TAIJI_TUI_CHECK(modal.draft_for_test().call_barge_in == "on");
}

TAIJI_TUI_TEST(settings_call_draft_json_roundtrip) {
    const std::string json =
        R"({"scope":"chat","call_enabled":false,"call_voice_prompt":false,"call_tool_chime":false,)"
        R"("call_silence_ms":1050,"call_barge_in":"off","call_echo_cooldown_ms":800})";
    SettingsModal::Draft d;
    TAIJI_TUI_CHECK(settings_parse_draft(json, d));
    TAIJI_TUI_CHECK(!d.call_enabled);
    TAIJI_TUI_CHECK(!d.call_voice_prompt);
    TAIJI_TUI_CHECK(!d.call_tool_chime);
    TAIJI_TUI_CHECK(d.call_silence_ms == 1050);
    TAIJI_TUI_CHECK(d.call_barge_in == "off");
    TAIJI_TUI_CHECK(d.call_echo_cooldown_ms == 800);
}
