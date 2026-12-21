#include "settings_look_preview.hpp"
#include "settings_modal.hpp"
#include "support/test_harness.hpp"
#include "ui_theme.hpp"

#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/render/canvas.hpp>
#include <tuinator/render/paint_context.hpp>

namespace {

std::string render_modal(SettingsModal& modal, int w, int h) {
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

TAIJI_TUI_TEST(look_studio_preview_toggles_with_ctrl_p_and_defaults_off) {
    SettingsModal modal(tuinator::dark_theme());
    modal.open();
    modal.layout({0, 0, 120, 38});
    modal.select_category_for_test(SettingsModal::Category::Appearance);

    // Preview is OFF by default.
    TAIJI_TUI_CHECK(!modal.look_preview_enabled_for_test());
    const std::string off_snap = render_modal(modal, 120, 38);
    TAIJI_TUI_CHECK(off_snap.find("Preview: Off") != std::string::npos);
    TAIJI_TUI_CHECK(off_snap.find("Ctrl+P preview") != std::string::npos);
    TAIJI_TUI_CHECK(modal.panel_bounds().height <= 26);

    // Ctrl+P turns Preview ON above the settings.
    send_key(modal, tuinator::Key::None, 'p', true);
    TAIJI_TUI_CHECK(modal.look_preview_enabled_for_test());
    const tuinator::Rect preview = modal.look_preview_bounds_for_test();
    TAIJI_TUI_CHECK(preview.height >= 8);
    TAIJI_TUI_CHECK(preview.y < modal.panel_bounds().y + modal.panel_bounds().height / 2);

    const std::string on_snap = render_modal(modal, 120, 38);
    TAIJI_TUI_CHECK(on_snap.find("Preview: On") != std::string::npos);
    TAIJI_TUI_CHECK(on_snap.find("Ctrl+P hide preview") != std::string::npos);

    // Ctrl+P again hides Preview.
    send_key(modal, tuinator::Key::None, 'p', true);
    TAIJI_TUI_CHECK(!modal.look_preview_enabled_for_test());
}

TAIJI_TUI_TEST(look_studio_shows_only_focused_section_preview) {
    SettingsModal modal(tuinator::dark_theme());
    modal.open();
    modal.layout({0, 0, 120, 38});
    modal.select_category_for_test(SettingsModal::Category::Appearance);
    send_key(modal, tuinator::Key::None, 'p', true); // Preview ON

    // User message setting -> ONLY user message, NO prompt composer / NO assistant reply
    modal.select_look_setting_for_test("user_message_style");
    const std::string user_snap = render_modal(modal, 120, 38);
    TAIJI_TUI_CHECK(user_snap.find("Fix the auth token check") != std::string::npos);
    TAIJI_TUI_CHECK(user_snap.find("verify_session()") == std::string::npos);
    TAIJI_TUI_CHECK(user_snap.find("Write a message") == std::string::npos);

    // Assistant message setting -> ONLY assistant reply, NO prompt composer / NO user message
    modal.select_look_setting_for_test("assistant_message_style");
    const std::string asst_snap = render_modal(modal, 120, 38);
    TAIJI_TUI_CHECK(asst_snap.find("verify_session()") != std::string::npos);
    TAIJI_TUI_CHECK(asst_snap.find("Fix the auth token check") == std::string::npos);
    TAIJI_TUI_CHECK(asst_snap.find("Write a message") == std::string::npos);

    // Corner style / theme -> ONLY prompt composer, NO chat messages
    modal.select_look_setting_for_test("ui_corners");
    const std::string prompt_snap = render_modal(modal, 120, 38);
    TAIJI_TUI_CHECK(prompt_snap.find("Send") != std::string::npos);
    TAIJI_TUI_CHECK(prompt_snap.find("Fix the auth token check") == std::string::npos);
    TAIJI_TUI_CHECK(prompt_snap.find("verify_session()") == std::string::npos);
}

TAIJI_TUI_TEST(look_studio_zone_mapping_and_auto_expand) {
    TAIJI_TUI_CHECK(settings_look::preview_zone_for_setting("ui_theme") == settings_look::PreviewZone::GlobalChrome);
    TAIJI_TUI_CHECK(settings_look::preview_zone_for_setting("user_message_style") ==
                    settings_look::PreviewZone::UserMessage);
    TAIJI_TUI_CHECK(settings_look::preview_zone_for_setting("tool_call_density") ==
                    settings_look::PreviewZone::ToolActivity);
    TAIJI_TUI_CHECK(settings_look::preview_zone_for_setting("file_diff_layout") ==
                    settings_look::PreviewZone::FileDiff);
    TAIJI_TUI_CHECK(settings_look::preview_zone_for_setting("presentation") ==
                    settings_look::PreviewZone::AssistantMessage);
    TAIJI_TUI_CHECK(settings_look::preview_zone_for_setting("turn_metrics_preset") ==
                    settings_look::PreviewZone::TurnMetrics);
    TAIJI_TUI_CHECK(settings_look::preview_zone_for_setting("turn_metrics_show_actions") ==
                    settings_look::PreviewZone::TurnActions);

    TAIJI_TUI_CHECK(settings_look::setting_auto_expands_tools("file_diff_layout"));
    TAIJI_TUI_CHECK(settings_look::setting_auto_expands_tools("tool_expand_sections"));
    TAIJI_TUI_CHECK(settings_look::setting_auto_expands_tools("tool_expand_args_format"));
    TAIJI_TUI_CHECK(settings_look::setting_auto_expands_tools("tool_expand_result_format"));
    TAIJI_TUI_CHECK(!settings_look::setting_auto_expands_tools("turn_metrics_preset"));
}

TAIJI_TUI_TEST(look_studio_selection_popup_avoids_preview_and_reverts_on_esc) {
    SettingsModal modal(tuinator::dark_theme());
    modal.open();
    modal.layout({0, 0, 120, 38});
    modal.select_category_for_test(SettingsModal::Category::Appearance);
    send_key(modal, tuinator::Key::None, 'p', true); // Preview ON

    modal.select_look_setting_for_test("ui_corners");
    const std::string orig_corners = modal.draft_for_test().ui_corners;
    send_key(modal, tuinator::Key::Enter); // opens enum popup below preview

    const std::string popup_snap = render_modal(modal, 120, 38);
    TAIJI_TUI_CHECK(popup_snap.find("Send") != std::string::npos);
    TAIJI_TUI_CHECK(popup_snap.find("live preview") != std::string::npos);

    send_key(modal, tuinator::Key::Down);
    TAIJI_TUI_CHECK(modal.draft_for_test().ui_corners != orig_corners);

    send_key(modal, tuinator::Key::Escape);
    TAIJI_TUI_CHECK(modal.draft_for_test().ui_corners == orig_corners);
}

TAIJI_TUI_TEST(look_studio_hidden_turn_metrics_placeholder) {
    SettingsModal modal(tuinator::dark_theme());
    modal.open();
    modal.layout({0, 0, 120, 38});
    modal.select_category_for_test(SettingsModal::Category::Appearance);
    send_key(modal, tuinator::Key::None, 'p', true); // Preview ON
    modal.select_look_setting_for_test("turn_metrics_preset");

    for (int i = 0; i < 3; ++i) {
        if (modal.draft_for_test().turn_metrics_preset == "off") {
            break;
        }
        send_key(modal, tuinator::Key::Right);
    }
    TAIJI_TUI_CHECK(modal.draft_for_test().turn_metrics_preset == "off");

    const std::string snap = render_modal(modal, 120, 38);
    TAIJI_TUI_CHECK(snap.find("Turn metrics hidden") != std::string::npos);
}

TAIJI_TUI_TEST(look_studio_prompt_respects_corner_style_flat_rounded_square) {
    SettingsModal::Draft draft{};
    draft.model = "qwen3.8_27b";
    draft.provider = "llama";

    auto render_prompt = [&](const std::string& corners) {
        draft.ui_corners = corners;
        tuinator::MemoryTerminalBackend backend({64, 10});
        backend.init();
        backend.begin_frame();
        tuinator::Canvas canvas(backend);
        canvas.set_glyphs(tuinator::dark_theme().glyphs);
        settings_look::RenderOptions opts{};
        opts.width = 64;
        opts.height = 10;
        opts.panel_bg = ui_main_bg();
        opts.accent = ui_accent();
        opts.text_muted = ui_secondary_text();
        opts.single_zone_only = true;
        opts.only_zone = settings_look::PreviewZone::Prompt;
        opts.has_focused_zone = true;
        opts.focused_zone = settings_look::PreviewZone::Prompt;
        settings_look::paint_preview(canvas, 0, 0, draft, opts);
        backend.end_frame();
        return backend.snapshot();
    };

    const std::string flat_snap = render_prompt("flat");
    TAIJI_TUI_CHECK(flat_snap.find("Send") != std::string::npos);
    for (const char* glyph : {"┌", "┐", "└", "┘", "─", "│", "┏", "┓", "┗", "┛", "━", "┃",
                              "╭", "╮", "╰", "╯", "▁", "▔", "▕", "▏"}) {
        TAIJI_TUI_CHECK(flat_snap.find(glyph) == std::string::npos);
    }
    TAIJI_TUI_CHECK(flat_snap.find("▎") != std::string::npos);

    const std::string rounded_snap = render_prompt("rounded");
    TAIJI_TUI_CHECK(rounded_snap.find("╭") != std::string::npos);
    TAIJI_TUI_CHECK(rounded_snap.find("╯") != std::string::npos);

    const std::string square_snap = render_prompt("square");
    TAIJI_TUI_CHECK(square_snap.find("▁") != std::string::npos);
    TAIJI_TUI_CHECK(square_snap.find("▔") != std::string::npos);
}

TAIJI_TUI_TEST(look_studio_file_diff_side_by_side_differs_from_stacked_and_shows_context) {
    SettingsModal::Draft draft{};
    draft.tool_call_density = "subtree";

    auto render_diff = [&](const std::string& layout) {
        draft.file_diff_layout = layout;
        tuinator::MemoryTerminalBackend backend({80, 14});
        backend.init();
        backend.begin_frame();
        tuinator::Canvas canvas(backend);
        canvas.set_glyphs(tuinator::dark_theme().glyphs);
        settings_look::RenderOptions opts{};
        opts.width = 80;
        opts.height = 14;
        opts.panel_bg = ui_main_bg();
        opts.accent = ui_accent();
        opts.text_muted = ui_secondary_text();
        opts.single_zone_only = true;
        opts.only_zone = settings_look::PreviewZone::FileDiff;
        opts.force_expand_tools = true;
        opts.has_focused_zone = true;
        opts.focused_zone = settings_look::PreviewZone::FileDiff;
        settings_look::paint_preview(canvas, 0, 0, draft, opts);
        backend.end_frame();
        return backend.snapshot();
    };

    const std::string stacked_snap = render_diff("stacked");
    const std::string split_snap = render_diff("side_by_side");

    auto count_bars = [](const std::string& s) {
        std::size_t count = 0;
        std::size_t pos = 0;
        while ((pos = s.find("│", pos)) != std::string::npos) {
            ++count;
            pos += std::string("│").size();
        }
        return count;
    };

    TAIJI_TUI_CHECK(stacked_snap.find("check_auth") != std::string::npos);
    TAIJI_TUI_CHECK(stacked_snap.find("Ok(claims)") != std::string::npos);
    TAIJI_TUI_CHECK(split_snap.find("check_auth") != std::string::npos);
    TAIJI_TUI_CHECK(split_snap.find("Ok(claims)") != std::string::npos);
    TAIJI_TUI_CHECK(stacked_snap != split_snap);
    TAIJI_TUI_CHECK(count_bars(split_snap) > count_bars(stacked_snap));
}

TAIJI_TUI_TEST(look_studio_tool_expand_shows_parameters_and_result) {
    SettingsModal::Draft draft{};
    draft.tool_call_density = "clustered";
    draft.tool_expand_show_parameters = true;
    draft.tool_expand_show_result = true;
    draft.tool_expand_args_format = "json";
    draft.tool_expand_result_format = "plain";

    auto render_tools = [&](bool show_params, bool show_result) {
        draft.tool_expand_show_parameters = show_params;
        draft.tool_expand_show_result = show_result;
        tuinator::MemoryTerminalBackend backend({80, 14});
        backend.init();
        backend.begin_frame();
        tuinator::Canvas canvas(backend);
        canvas.set_glyphs(tuinator::dark_theme().glyphs);
        settings_look::RenderOptions opts{};
        opts.width = 80;
        opts.height = 14;
        opts.panel_bg = ui_main_bg();
        opts.accent = ui_accent();
        opts.text_muted = ui_secondary_text();
        opts.single_zone_only = true;
        opts.only_zone = settings_look::PreviewZone::ToolActivity;
        opts.force_expand_tools = true;
        opts.has_focused_zone = true;
        opts.focused_zone = settings_look::PreviewZone::ToolActivity;
        settings_look::paint_preview(canvas, 0, 0, draft, opts);
        backend.end_frame();
        return backend.snapshot();
    };

    const std::string both_snap = render_tools(true, true);
    TAIJI_TUI_CHECK(both_snap.find("Parameters") != std::string::npos);
    TAIJI_TUI_CHECK(both_snap.find("Result") != std::string::npos);
    TAIJI_TUI_CHECK(both_snap.find("src/auth.rs") != std::string::npos);
    TAIJI_TUI_CHECK(both_snap.find("24") != std::string::npos);

    const std::string params_only = render_tools(true, false);
    TAIJI_TUI_CHECK(params_only.find("Parameters") != std::string::npos);
    TAIJI_TUI_CHECK(params_only.find("Result") == std::string::npos);

    const std::string result_only = render_tools(false, true);
    TAIJI_TUI_CHECK(result_only.find("Parameters") == std::string::npos);
    TAIJI_TUI_CHECK(result_only.find("Result") != std::string::npos);
}

TAIJI_TUI_TEST(look_studio_tool_result_format_text_vs_json_differs) {
    SettingsModal::Draft draft{};
    draft.tool_call_density = "subtree";
    draft.tool_expand_show_parameters = false;
    draft.tool_expand_show_result = true;

    auto render_with_fmt = [&](const std::string& fmt) {
        draft.tool_expand_result_format = fmt;
        tuinator::MemoryTerminalBackend backend({80, 14});
        backend.init();
        backend.begin_frame();
        tuinator::Canvas canvas(backend);
        canvas.set_glyphs(tuinator::dark_theme().glyphs);
        settings_look::RenderOptions opts{};
        opts.width = 80;
        opts.height = 14;
        opts.panel_bg = ui_main_bg();
        opts.accent = ui_accent();
        opts.text_muted = ui_secondary_text();
        opts.single_zone_only = true;
        opts.only_zone = settings_look::PreviewZone::ToolActivity;
        opts.force_expand_tools = true;
        opts.has_focused_zone = true;
        opts.focused_zone = settings_look::PreviewZone::ToolActivity;
        settings_look::paint_preview(canvas, 0, 0, draft, opts);
        backend.end_frame();
        return backend.snapshot();
    };

    const std::string text_snap = render_with_fmt("text");
    const std::string json_snap = render_with_fmt("json");
    TAIJI_TUI_CHECK(text_snap.find("Result") != std::string::npos);
    TAIJI_TUI_CHECK(json_snap.find("Result") != std::string::npos);
    TAIJI_TUI_CHECK(text_snap != json_snap);
}

TAIJI_TUI_TEST(look_studio_presentation_renders_distinct_styles_and_markdown) {
    SettingsModal::Draft draft{};

    auto render_pres = [&](const std::string& mode) {
        draft.presentation = mode;
        tuinator::MemoryTerminalBackend backend({80, 14});
        backend.init();
        backend.begin_frame();
        tuinator::Canvas canvas(backend);
        canvas.set_glyphs(tuinator::dark_theme().glyphs);
        settings_look::RenderOptions opts{};
        opts.width = 80;
        opts.height = 14;
        opts.panel_bg = ui_main_bg();
        opts.accent = ui_accent();
        opts.text_muted = ui_secondary_text();
        opts.single_zone_only = true;
        opts.only_zone = settings_look::PreviewZone::AssistantMessage;
        opts.presentation_focused = true;
        opts.has_focused_zone = true;
        opts.focused_zone = settings_look::PreviewZone::AssistantMessage;
        settings_look::paint_preview(canvas, 0, 0, draft, opts);
        backend.end_frame();
        return backend.snapshot();
    };

    const std::string md_snap = render_pres("markdown");
    const std::string wa_snap = render_pres("whatsapp");
    const std::string story_snap = render_pres("story");

    // Shows both user prompt and rich assistant Markdown (code block / bold / bullet)
    TAIJI_TUI_CHECK(md_snap.find("Fix the auth token check") != std::string::npos);
    TAIJI_TUI_CHECK(md_snap.find("verify_session()") != std::string::npos);
    TAIJI_TUI_CHECK(md_snap.find("tok.valid()") != std::string::npos);
    // Distinct presentation presets produce visibly different layouts
    TAIJI_TUI_CHECK(md_snap != wa_snap);
    TAIJI_TUI_CHECK(wa_snap != story_snap);
    TAIJI_TUI_CHECK(md_snap != story_snap);
}
