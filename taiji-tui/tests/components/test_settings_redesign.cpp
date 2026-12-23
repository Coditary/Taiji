#include "settings_modal.hpp"
#include "support/test_harness.hpp"
#include "ui_theme.hpp"

#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/render/canvas.hpp>
#include <tuinator/render/paint_context.hpp>

namespace {

std::string render_modal(SettingsModal& modal, int w = 100, int h = 34) {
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

SettingsModal::WebAdminState sample_web_state() {
    SettingsModal::WebAdminState st;
    st.running = false;
    st.managed_by_tui = false;
    st.paired_devices_count = 0;
    st.allow_signup = true;
    st.qr_mode = "login";

    SettingsModal::WebUserEntry u1;
    u1.id = "u1";
    u1.username = "test";
    u1.role = "user";
    u1.status = "approved";
    st.users.push_back(u1);

    SettingsModal::WebUserEntry u2;
    u2.id = "u2";
    u2.username = "Leonard";
    u2.role = "user";
    u2.status = "approved";
    st.users.push_back(u2);
    return st;
}

void send_key(SettingsModal& modal, tuinator::Key key, char ch = 0, bool shift = false) {
    tuinator::KeyPress kp{};
    kp.key = key;
    kp.character = ch;
    kp.shift = shift;
    TAIJI_TUI_CHECK(modal.handle_event(kp));
}

void send_text(SettingsModal& modal, const std::string& text) {
    for (char ch : text) {
        tuinator::KeyPress kp{};
        kp.character = ch;
        TAIJI_TUI_CHECK(modal.handle_event(kp));
    }
}

} // namespace

TAIJI_TUI_TEST(settings_redesign_uses_left_bar_and_removes_help_pictographs) {
    SettingsModal modal(tuinator::dark_theme());
    modal.open();
    modal.select_category_for_test(SettingsModal::Category::Model);

    const std::string snap = render_modal(modal);
    TAIJI_TUI_CHECK(snap.find("▎") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("(?)") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("✎") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("(⌕)") == std::string::npos);
}

TAIJI_TUI_TEST(settings_redesign_categories_tree_expands_only_multi_section_tabs) {
    SettingsModal modal(tuinator::dark_theme());
    modal.open();
    modal.set_web_admin_state_for_test(sample_web_state());

    // Starts in left pane with no auto-expanded subcategories
    modal.select_category_for_test(SettingsModal::Category::WebUsers);
    send_key(modal, tuinator::Key::Escape); // back to Categories pane
    TAIJI_TUI_CHECK(modal.is_open());
    const std::string collapsed_snap = render_modal(modal);
    TAIJI_TUI_CHECK(collapsed_snap.find("├─ ") == std::string::npos);
    TAIJI_TUI_CHECK(collapsed_snap.find("└─ ") == std::string::npos);

    // Pressing Right expands subcategories in the left pane (does not leave left pane)
    send_key(modal, tuinator::Key::Right);
    const std::string expanded_snap = render_modal(modal);
    TAIJI_TUI_CHECK(expanded_snap.find("├─ ") != std::string::npos);
    TAIJI_TUI_CHECK(expanded_snap.find("└─ ") != std::string::npos);

    // Pressing Left collapses them again
    send_key(modal, tuinator::Key::Left);
    const std::string recollapsed_snap = render_modal(modal);
    TAIJI_TUI_CHECK(recollapsed_snap.find("├─ ") == std::string::npos);
    TAIJI_TUI_CHECK(recollapsed_snap.find("└─ ") == std::string::npos);

    // Vim 'l' also expands subcategories in the left pane
    send_text(modal, "l");
    const std::string vim_expanded_snap = render_modal(modal);
    TAIJI_TUI_CHECK(vim_expanded_snap.find("├─ ") != std::string::npos);
    TAIJI_TUI_CHECK(vim_expanded_snap.find("└─ ") != std::string::npos);

    // Enter jumps into the right pane; first Esc returns to Categories; second Esc closes Settings
    send_key(modal, tuinator::Key::Enter);
    send_key(modal, tuinator::Key::Escape);
    TAIJI_TUI_CHECK(modal.is_open());
    send_key(modal, tuinator::Key::Escape);
    TAIJI_TUI_CHECK(!modal.is_open());
}

TAIJI_TUI_TEST(settings_redesign_web_users_inline_add_pill_and_no_show_hide) {
    SettingsModal modal(tuinator::dark_theme());
    modal.open();
    modal.set_web_admin_state_for_test(sample_web_state());
    modal.select_category_for_test(SettingsModal::Category::WebUsers);

    const std::string snap = render_modal(modal);
    // No redundant show/hide labels on tree headers
    auto line_containing = [&](const std::string& needle) -> std::string {
        const auto pos = snap.find(needle);
        if (pos == std::string::npos) {
            return {};
        }
        const auto start = snap.rfind('\n', pos);
        const auto end = snap.find('\n', pos);
        return snap.substr(start == std::string::npos ? 0 : start + 1,
                           (end == std::string::npos ? snap.size() : end) -
                               (start == std::string::npos ? 0 : start + 1));
    };
    const std::string pending_line = line_containing("Profile requests (0)");
    const std::string accounts_line = line_containing("Accounts (2)");
    const std::string add_line = line_containing("Add account");
    TAIJI_TUI_CHECK(!pending_line.empty());
    TAIJI_TUI_CHECK(!accounts_line.empty());
    TAIJI_TUI_CHECK(!add_line.empty());
    TAIJI_TUI_CHECK(pending_line.find("show") == std::string::npos);
    TAIJI_TUI_CHECK(pending_line.find("hide") == std::string::npos);
    TAIJI_TUI_CHECK(accounts_line.find("show") == std::string::npos);
    TAIJI_TUI_CHECK(accounts_line.find("hide") == std::string::npos);
    // + Add is its own dedicated row, NOT inline beside Accounts (2)
    TAIJI_TUI_CHECK(accounts_line.find("+ Add") == std::string::npos);
    TAIJI_TUI_CHECK(add_line.find("+ Add") != std::string::npos);

    // Powerline rounded caps (U+E0B6 / U+E0B4) used for pills
    TAIJI_TUI_CHECK(snap.find("\xEE\x82\xB6") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("\xEE\x82\xB4") != std::string::npos);

    // Navigate to New account row (8th interactive row with both trees collapsed)
    // 0: LAN server, 1: QR mode, 2: Show QR, 3: Share URL, 4: Paired devices,
    // 5: Allow profile requests, 6: Profile requests (0), 7: Accounts (2), 8: New account
    for (int i = 0; i < 8; ++i) {
        send_key(modal, tuinator::Key::Down);
    }
    send_key(modal, tuinator::Key::Enter);
    TAIJI_TUI_CHECK(modal.create_user_overlay_open());
}

TAIJI_TUI_TEST(settings_redesign_selection_popup_shows_display_labels_not_raw_keys) {
    SettingsModal modal(tuinator::dark_theme());
    modal.open();
    modal.select_category_for_test(SettingsModal::Category::Appearance);

    // Navigate to Tool expand sections row (enum_key == "tool_expand_sections")
    bool found = false;
    for (int i = 0; i < 30; ++i) {
        const std::string snap = render_modal(modal);
        if (snap.find("▎") != std::string::npos) {
            if (snap.find("Parameters and result") != std::string::npos ||
                snap.find("Parameter und Ergebnis") != std::string::npos) {
                if (snap.find("‹ Parameters and result") != std::string::npos ||
                    snap.find("‹ Parameter und Ergebnis") != std::string::npos) {
                    found = true;
                    break;
                }
            }
        }
        send_key(modal, tuinator::Key::Down);
    }
    TAIJI_TUI_CHECK(found);

    // Open Selection Popup and confirm raw keys like parameters_only / response_only are NOT displayed
    send_key(modal, tuinator::Key::Enter);
    const std::string popup = render_modal(modal);
    TAIJI_TUI_CHECK(popup.find("parameters_only") == std::string::npos);
    TAIJI_TUI_CHECK(popup.find("response_only") == std::string::npos);
    TAIJI_TUI_CHECK(popup.find("Parameters only") != std::string::npos ||
                    popup.find("Nur Parameter") != std::string::npos);
}

TAIJI_TUI_TEST(settings_redesign_unified_selector_and_popup) {
    SettingsModal modal(tuinator::dark_theme());
    modal.open();
    modal.set_web_admin_state_for_test(sample_web_state());
    modal.select_category_for_test(SettingsModal::Category::WebUsers);

    // Move to QR code mode (row 1)
    send_key(modal, tuinator::Key::Down);
    const std::string focused = render_modal(modal);
    TAIJI_TUI_CHECK(focused.find("‹ Normal (Login) ›") != std::string::npos);
    TAIJI_TUI_CHECK(focused.find("1/2") != std::string::npos);
    TAIJI_TUI_CHECK(focused.find("▾") != std::string::npos);

    // Enter opens rounded Selection Popup
    send_key(modal, tuinator::Key::Enter);
    const std::string popup = render_modal(modal);
    TAIJI_TUI_CHECK(popup.find("╭─") != std::string::npos);
    TAIJI_TUI_CHECK(popup.find("Normal (Login)") != std::string::npos);
    TAIJI_TUI_CHECK(popup.find("Admin (Direct)") != std::string::npos);
    TAIJI_TUI_CHECK(popup.find("(active)") != std::string::npos);

    // Down + Enter commits Admin (Direct)
    send_key(modal, tuinator::Key::Down);
    send_key(modal, tuinator::Key::Enter);
    TAIJI_TUI_CHECK(modal.web_admin_state().qr_mode == "admin_pair");
}

TAIJI_TUI_TEST(settings_redesign_numeric_stepper_and_inline_digit_edit) {
    SettingsModal modal(tuinator::dark_theme());
    modal.open();
    modal.select_category_for_test(SettingsModal::Category::Audio);

    // Move down to Sample rate (Hz). Default backend=auto shows extra STT rows:
    // 0:Voice input, 1:Recording indicator, 2:STT backend, 3:STT driver, 4:STT model,
    // 5:STT base URL, 6:API key env var, 7:STT command, 8:Language, 9:Quality,
    // 10:Trim silence, 11:Silence level, 12:Capture device, 13:Sample rate
    for (int i = 0; i < 13; ++i) {
        send_key(modal, tuinator::Key::Down);
    }
    const std::string stepper = render_modal(modal);
    TAIJI_TUI_CHECK(stepper.find("−") != std::string::npos);
    TAIJI_TUI_CHECK(stepper.find("+") != std::string::npos);

    // Typing a digit switches immediately into inline edit mode replacing the value
    send_text(modal, "48000");
    const std::string editing = render_modal(modal);
    TAIJI_TUI_CHECK(editing.find("48000█") != std::string::npos);
    send_key(modal, tuinator::Key::Enter);
    const std::string committed = render_modal(modal);
    TAIJI_TUI_CHECK(committed.find("48000") != std::string::npos);
}

TAIJI_TUI_TEST(settings_redesign_keybind_recording_and_no_pencil) {
    SettingsModal modal(tuinator::dark_theme());
    modal.open();
    modal.select_category_for_test(SettingsModal::Category::Shortcuts);

    const std::string snap = render_modal(modal);
    TAIJI_TUI_CHECK(snap.find("✎") == std::string::npos);

    // Move to Leader key (row 2: style -> vim escape -> leader key)
    send_key(modal, tuinator::Key::Down);
    send_key(modal, tuinator::Key::Down);
    send_key(modal, tuinator::Key::Enter);
    const std::string recording = render_modal(modal);
    TAIJI_TUI_CHECK(recording.find("Press shortcut") != std::string::npos);

    // Esc cancels recording without closing Settings
    send_key(modal, tuinator::Key::Escape);
    TAIJI_TUI_CHECK(modal.is_open());
}

TAIJI_TUI_TEST(settings_redesign_manage_account_bullets_and_inline_confirm_delete) {
    SettingsModal modal(tuinator::dark_theme());
    modal.open();
    modal.set_web_admin_state_for_test(sample_web_state());
    modal.select_category_for_test(SettingsModal::Category::WebUsers);

    // Expand Accounts (2) and open test
    for (int i = 0; i < 7; ++i) {
        send_key(modal, tuinator::Key::Down);
    }
    send_key(modal, tuinator::Key::Enter); // expand
    send_key(modal, tuinator::Key::Down);  // select test
    send_key(modal, tuinator::Key::Enter); // open Manage account
    TAIJI_TUI_CHECK(modal.manage_user_overlay_open());

    const std::string open_snap = render_modal(modal);
    TAIJI_TUI_CHECK(open_snap.find("(optional)") != std::string::npos);

    // Tab to New password and type secret -> masked with • (U+2022)
    send_key(modal, tuinator::Key::Tab);
    send_text(modal, "abcd");
    const std::string pw_snap = render_modal(modal);
    TAIJI_TUI_CHECK(pw_snap.find("••••") != std::string::npos);
    TAIJI_TUI_CHECK(pw_snap.find("abcd") == std::string::npos);

    // Tab down to button row (confirm -> role -> footer Save), Left x2 -> Delete
    send_key(modal, tuinator::Key::Tab);
    send_key(modal, tuinator::Key::Tab);
    send_key(modal, tuinator::Key::Tab);
    send_key(modal, tuinator::Key::Left);
    send_key(modal, tuinator::Key::Left);
    send_key(modal, tuinator::Key::Enter); // morphs inline to Confirm Delete?
    TAIJI_TUI_CHECK(modal.manage_user_overlay_open());
    const std::string confirm_snap = render_modal(modal);
    TAIJI_TUI_CHECK(confirm_snap.find("Confirm Delete?") != std::string::npos);

    // Second Enter actually deletes
    send_key(modal, tuinator::Key::Enter);
    TAIJI_TUI_CHECK(!modal.manage_user_overlay_open());
    TAIJI_TUI_CHECK(modal.last_web_admin_action_for_test().find("\"action\":\"delete\"") != std::string::npos);
}

TAIJI_TUI_TEST(settings_redesign_dialogs_shift_tab_and_vim_navigation) {
    SettingsModal modal(tuinator::dark_theme());
    modal.open();
    modal.set_web_admin_state_for_test(sample_web_state());
    modal.select_category_for_test(SettingsModal::Category::WebUsers);

    // Navigate to Add account (row 8) and open Create account dialog
    for (int i = 0; i < 8; ++i) {
        send_key(modal, tuinator::Key::Down);
    }
    send_key(modal, tuinator::Key::Enter);
    TAIJI_TUI_CHECK(modal.create_user_overlay_open());

    // Plain h/j/k/l inside text input MUST insert characters
    send_text(modal, "hjkl");
    const std::string typed = render_modal(modal);
    TAIJI_TUI_CHECK(typed.find("hjkl") != std::string::npos);

    // Ctrl+j moves down to Password; Shift+Tab moves back to Username
    tuinator::KeyPress ctrl_j{};
    ctrl_j.character = 'j';
    ctrl_j.ctrl = true;
    TAIJI_TUI_CHECK(modal.handle_event(ctrl_j));
    send_text(modal, "pw12");
    const std::string pw_snap = render_modal(modal);
    TAIJI_TUI_CHECK(pw_snap.find("••••") != std::string::npos);

    send_key(modal, tuinator::Key::BackTab); // BackTab (what terminals emit for Shift+Tab) back to Username
    send_text(modal, "X");
    const std::string back_snap = render_modal(modal);
    TAIJI_TUI_CHECK(back_snap.find("hjklX") != std::string::npos);

    // Tab to Role (1 -> 2 -> 3), press 'l' to toggle role to Admin
    send_key(modal, tuinator::Key::Tab);
    send_key(modal, tuinator::Key::Tab);
    send_key(modal, tuinator::Key::Tab);
    send_text(modal, "l");
    const std::string role_snap = render_modal(modal);
    TAIJI_TUI_CHECK(role_snap.find("Admin") != std::string::npos);

    // Tab jumps to default Create button (5); BackTab steps back to Cancel (4); Enter closes
    send_key(modal, tuinator::Key::Tab);
    send_key(modal, tuinator::Key::BackTab);
    send_key(modal, tuinator::Key::Enter);
    TAIJI_TUI_CHECK(!modal.create_user_overlay_open());
}
