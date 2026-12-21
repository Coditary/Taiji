#include "settings_modal.hpp"
#include "support/test_harness.hpp"
#include "ui_theme.hpp"

#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/render/canvas.hpp>
#include <tuinator/render/paint_context.hpp>

namespace {

std::string render_modal_snapshot(SettingsModal& modal, int w = 100, int h = 34) {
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

SettingsModal::WebAdminState sample_web_admin_state() {
    SettingsModal::WebAdminState st;
    st.running = true;
    st.managed_by_tui = true;
    st.addr = "0.0.0.0:7331";
    st.login_url = "http://192.168.1.42:7331/";
    st.admin_pair_url = "http://192.168.1.42:7331/pair?code=ADMIN99";
    st.pairing_code = "ADMIN99";
    st.qr_login = "█▀█ LOGIN_QR_BLOCKS\n▀▄▀ LOGIN_QR_ROW2";
    st.qr_admin = "█▀█ ADMIN_QR_BLOCKS\n▀▄▀ ADMIN_QR_ROW2";
    st.paired_devices_count = 2;
    st.allow_signup = true;
    st.qr_mode = "login";

    SettingsModal::WebUserEntry pending;
    pending.id = "u_pending";
    pending.username = "kumpel";
    pending.role = "user";
    pending.status = "pending";
    st.users.push_back(pending);

    SettingsModal::WebUserEntry approved;
    approved.id = "u_alice";
    approved.username = "alice";
    approved.role = "user";
    approved.status = "approved";
    st.users.push_back(approved);
    return st;
}

void send_text(SettingsModal& modal, const std::string& text) {
    for (char ch : text) {
        tuinator::KeyPress kp{};
        kp.character = ch;
        TAIJI_TUI_CHECK(modal.handle_event(kp));
    }
}

void send_key(SettingsModal& modal, tuinator::Key key) {
    tuinator::KeyPress kp{};
    kp.key = key;
    TAIJI_TUI_CHECK(modal.handle_event(kp));
}

bool find_text_pos(const std::string& snapshot, const std::string& needle, int& out_x, int& out_y) {
    int y = 0;
    std::size_t start = 0;
    while (start <= snapshot.size()) {
        const std::size_t nl = snapshot.find('\n', start);
        const std::string line =
            (nl == std::string::npos) ? snapshot.substr(start) : snapshot.substr(start, nl - start);
        const std::size_t pos = line.find(needle);
        if (pos != std::string::npos) {
            // Convert UTF-8 byte offset to display column (ASCII/simple chars here)
            int col = 0;
            for (std::size_t i = 0; i < pos; ++i) {
                if ((static_cast<unsigned char>(line[i]) & 0xC0) != 0x80) {
                    ++col;
                }
            }
            out_x = col;
            out_y = y;
            return true;
        }
        if (nl == std::string::npos) {
            break;
        }
        start = nl + 1;
        ++y;
    }
    return false;
}

void send_mouse_click(SettingsModal& modal, int x, int y) {
    tuinator::MouseEvent press{};
    press.position = {x, y};
    press.button = tuinator::MouseButton::Left;
    press.action = tuinator::MouseAction::Press;
    press.left_pressed = true;
    TAIJI_TUI_CHECK(modal.handle_event(press));

    tuinator::MouseEvent release{};
    release.position = {x, y};
    release.button = tuinator::MouseButton::Left;
    release.action = tuinator::MouseAction::Release;
    release.left_pressed = false;
    TAIJI_TUI_CHECK(modal.handle_event(release));
}

} // namespace

TAIJI_TUI_TEST(settings_web_users_renders_qr_controls_trees_and_button_without_brackets) {
    SettingsModal modal(tuinator::dark_theme());
    modal.open();
    modal.set_web_admin_state_for_test(sample_web_admin_state());
    modal.select_category_for_test(SettingsModal::Category::WebUsers);

    const std::string collapsed = render_modal_snapshot(modal);
    TAIJI_TUI_CHECK(collapsed.find("Web & QR") != std::string::npos);
    TAIJI_TUI_CHECK(collapsed.find("Normal (Login)") != std::string::npos);
    TAIJI_TUI_CHECK(collapsed.find("http://192.168.1.42:7331/") != std::string::npos);

    // Buttons must NOT use square brackets [ ... ]
    TAIJI_TUI_CHECK(collapsed.find("[ + Create") == std::string::npos);
    TAIJI_TUI_CHECK(collapsed.find("[ Open QR ]") == std::string::npos);
    TAIJI_TUI_CHECK(collapsed.find("[ Revoke") == std::string::npos);
    TAIJI_TUI_CHECK(collapsed.find("+ Create") != std::string::npos ||
                    collapsed.find("+ Anlegen") != std::string::npos);

    // Tree headers show counts and stay collapsed by default
    TAIJI_TUI_CHECK(collapsed.find("▸ Profile requests (1)") != std::string::npos ||
                    collapsed.find("▸ Profilanfragen (1)") != std::string::npos);
    TAIJI_TUI_CHECK(collapsed.find("▸ Accounts (1)") != std::string::npos ||
                    collapsed.find("▸ Konten (1)") != std::string::npos);
    TAIJI_TUI_CHECK(collapsed.find("kumpel") == std::string::npos);
    TAIJI_TUI_CHECK(collapsed.find("alice") == std::string::npos);
}

TAIJI_TUI_TEST(settings_web_users_tree_expand_shows_pending_and_accounts) {
    SettingsModal modal(tuinator::dark_theme());
    modal.open();
    modal.set_web_admin_state_for_test(sample_web_admin_state());
    modal.select_category_for_test(SettingsModal::Category::WebUsers);

    // Rows (interactive):
    // 0: LAN server, 1: QR mode, 2: Show QR, 3: Share URL, 4: Paired devices,
    // 5: Allow signup, 6: Profile requests (1) tree, 7: Add account button, 8: Accounts (1) tree
    for (int i = 0; i < 6; ++i) {
        send_key(modal, tuinator::Key::Down);
    }
    send_key(modal, tuinator::Key::Enter); // expand Profile requests
    const std::string pending_open = render_modal_snapshot(modal);
    TAIJI_TUI_CHECK(pending_open.find("▾ Profile requests (1)") != std::string::npos ||
                    pending_open.find("▾ Profilanfragen (1)") != std::string::npos);
    TAIJI_TUI_CHECK(pending_open.find("kumpel") != std::string::npos);
    TAIJI_TUI_CHECK(pending_open.find("Approve") != std::string::npos);
    TAIJI_TUI_CHECK(pending_open.find("Reject") != std::string::npos);
    TAIJI_TUI_CHECK(pending_open.find("◂") == std::string::npos ||
                    pending_open.find("◂ Approve") == std::string::npos);
    TAIJI_TUI_CHECK(pending_open.find("alice") == std::string::npos);

    // Move onto kumpel row, press Right to focus Reject, Enter submits reject action
    send_key(modal, tuinator::Key::Down);
    send_key(modal, tuinator::Key::Right);
    send_key(modal, tuinator::Key::Enter);
    TAIJI_TUI_CHECK(modal.last_web_admin_action_for_test().find("\"action\":\"reject\"") != std::string::npos);

    // Move past Add account -> Accounts (1) tree
    send_key(modal, tuinator::Key::Down);
    send_key(modal, tuinator::Key::Down);
    send_key(modal, tuinator::Key::Enter); // expand Accounts
    const std::string accounts_open = render_modal_snapshot(modal);
    TAIJI_TUI_CHECK(accounts_open.find("▾ Accounts (1)") != std::string::npos ||
                    accounts_open.find("▾ Konten (1)") != std::string::npos);
    TAIJI_TUI_CHECK(accounts_open.find("alice") != std::string::npos);

    // Enter on alice opens the Manage Account overlay
    send_key(modal, tuinator::Key::Down);
    send_key(modal, tuinator::Key::Enter);
    TAIJI_TUI_CHECK(modal.manage_user_overlay_open());

    const std::string manage_snap = render_modal_snapshot(modal);
    TAIJI_TUI_CHECK(manage_snap.find("alice") != std::string::npos);
    TAIJI_TUI_CHECK(manage_snap.find("[ Save ]") == std::string::npos);
    TAIJI_TUI_CHECK(manage_snap.find("[ Delete ]") == std::string::npos);
    TAIJI_TUI_CHECK(manage_snap.find("[ Cancel ]") == std::string::npos);

    // Change role to admin via Tab x3 (username -> pw -> confirm -> role) + Right, then save
    send_key(modal, tuinator::Key::Tab);
    send_key(modal, tuinator::Key::Tab);
    send_key(modal, tuinator::Key::Tab);
    send_key(modal, tuinator::Key::Right);
    send_key(modal, tuinator::Key::Enter);
    TAIJI_TUI_CHECK(!modal.manage_user_overlay_open());
    const std::string& payload = modal.last_web_admin_action_for_test();
    TAIJI_TUI_CHECK(payload.find("\"action\":\"update_user\"") != std::string::npos);
    TAIJI_TUI_CHECK(payload.find("\"role\":\"admin\"") != std::string::npos);
}

TAIJI_TUI_TEST(settings_web_users_qr_overlay_switches_normal_and_admin_modes) {
    SettingsModal modal(tuinator::dark_theme());
    modal.open();
    modal.set_web_admin_state_for_test(sample_web_admin_state());
    modal.select_category_for_test(SettingsModal::Category::WebUsers);
    modal.open_qr_overlay_for_test();
    TAIJI_TUI_CHECK(modal.qr_overlay_open());

    const std::string login_snap = render_modal_snapshot(modal);
    TAIJI_TUI_CHECK(login_snap.find("Normal (Login)") != std::string::npos);
    TAIJI_TUI_CHECK(login_snap.find("LOGIN_QR_BLOCKS") != std::string::npos);
    TAIJI_TUI_CHECK(login_snap.find("http://192.168.1.42:7331/") != std::string::npos);

    // Switch live from Normal (Login) to Admin (Direct) via Right arrow
    tuinator::KeyPress right{};
    right.key = tuinator::Key::Right;
    TAIJI_TUI_CHECK(modal.handle_event(right));
    TAIJI_TUI_CHECK(modal.web_admin_state().qr_mode == "admin_pair");

    const std::string admin_snap = render_modal_snapshot(modal);
    TAIJI_TUI_CHECK(admin_snap.find("ADMIN") != std::string::npos);
    TAIJI_TUI_CHECK(admin_snap.find("ADMIN_QR_BLOCKS") != std::string::npos);
    TAIJI_TUI_CHECK(admin_snap.find("/pair?code=ADMIN99") != std::string::npos);

    // Escape closes QR overlay but keeps Settings modal open
    tuinator::KeyPress esc{};
    esc.key = tuinator::Key::Escape;
    TAIJI_TUI_CHECK(modal.handle_event(esc));
    TAIJI_TUI_CHECK(!modal.qr_overlay_open());
    TAIJI_TUI_CHECK(modal.is_open());
}

TAIJI_TUI_TEST(settings_web_users_create_user_dialog_masks_passwords_and_checks_confirmation) {
    SettingsModal modal(tuinator::dark_theme());
    modal.open();
    modal.set_web_admin_state_for_test(sample_web_admin_state());
    modal.select_category_for_test(SettingsModal::Category::WebUsers);

    const std::string before_snap = render_modal_snapshot(modal);
    TAIJI_TUI_CHECK(before_snap.find("username:password") == std::string::npos);

    modal.open_create_user_overlay_for_test();
    TAIJI_TUI_CHECK(modal.create_user_overlay_open());

    const std::string dialog_snap = render_modal_snapshot(modal);
    TAIJI_TUI_CHECK(dialog_snap.find("[ Create ]") == std::string::npos);
    TAIJI_TUI_CHECK(dialog_snap.find("[ Cancel ]") == std::string::npos);

    // Enter username
    send_text(modal, "bob");
    send_key(modal, tuinator::Key::Enter);

    // Enter password and confirm it is masked as ***** (never plaintext)
    send_text(modal, "secret123");
    const std::string pw_snap = render_modal_snapshot(modal);
    TAIJI_TUI_CHECK(pw_snap.find("bob") != std::string::npos);
    TAIJI_TUI_CHECK(pw_snap.find("*********") != std::string::npos);
    TAIJI_TUI_CHECK(pw_snap.find("secret123") == std::string::npos);

    // Move to confirm password and enter a mismatched value
    send_key(modal, tuinator::Key::Enter);
    send_text(modal, "secret999");
    const std::string mismatch_typing_snap = render_modal_snapshot(modal);
    TAIJI_TUI_CHECK(mismatch_typing_snap.find("secret999") == std::string::npos);

    // Submitting with mismatched passwords must keep dialog open and show error
    send_key(modal, tuinator::Key::Enter);
    TAIJI_TUI_CHECK(modal.create_user_overlay_open());
    const std::string err_snap = render_modal_snapshot(modal);
    TAIJI_TUI_CHECK(err_snap.find("do not match") != std::string::npos ||
                    err_snap.find("stimmen nicht") != std::string::npos);

    // Fix the last 3 characters so both passwords match, then submit
    send_key(modal, tuinator::Key::Backspace);
    send_key(modal, tuinator::Key::Backspace);
    send_key(modal, tuinator::Key::Backspace);
    send_text(modal, "123");
    send_key(modal, tuinator::Key::Enter);

    TAIJI_TUI_CHECK(!modal.create_user_overlay_open());
    TAIJI_TUI_CHECK(modal.is_open());
    const std::string& payload = modal.last_web_admin_action_for_test();
    TAIJI_TUI_CHECK(payload.find("\"action\":\"create\"") != std::string::npos);
    TAIJI_TUI_CHECK(payload.find("\"username\":\"bob\"") != std::string::npos);
    TAIJI_TUI_CHECK(payload.find("\"password\":\"secret123\"") != std::string::npos);
    TAIJI_TUI_CHECK(payload.find("\"role\":\"user\"") != std::string::npos);
}

TAIJI_TUI_TEST(settings_web_users_create_user_dialog_role_and_escape_cancel) {
    SettingsModal modal(tuinator::dark_theme());
    modal.open();
    modal.set_web_admin_state_for_test(sample_web_admin_state());
    modal.select_category_for_test(SettingsModal::Category::WebUsers);

    // Open dialog via keyboard navigation to "Add account" button
    // Interactive rows (with both trees collapsed):
    // 0: LAN server, 1: QR mode, 2: Show QR, 3: Share URL, 4: Paired devices,
    // 5: Allow signup, 6: Profile requests (1), 7: Add account
    for (int i = 0; i < 7; ++i) {
        send_key(modal, tuinator::Key::Down);
    }
    send_key(modal, tuinator::Key::Enter);
    TAIJI_TUI_CHECK(modal.create_user_overlay_open());

    // Fill fields and switch role to admin via Tab + Right
    send_text(modal, "carol");
    send_key(modal, tuinator::Key::Tab);
    send_text(modal, "pass1234");
    send_key(modal, tuinator::Key::Tab);
    send_text(modal, "pass1234");
    send_key(modal, tuinator::Key::Tab);
    send_key(modal, tuinator::Key::Right);
    send_key(modal, tuinator::Key::Enter);

    TAIJI_TUI_CHECK(!modal.create_user_overlay_open());
    const std::string& payload = modal.last_web_admin_action_for_test();
    TAIJI_TUI_CHECK(payload.find("\"username\":\"carol\"") != std::string::npos);
    TAIJI_TUI_CHECK(payload.find("\"role\":\"admin\"") != std::string::npos);

    // Reopen, type sensitive data, press Escape -> closes dialog and clears buffer
    modal.open_create_user_overlay_for_test();
    TAIJI_TUI_CHECK(modal.create_user_overlay_open());
    send_text(modal, "tempuser");
    send_key(modal, tuinator::Key::Escape);
    TAIJI_TUI_CHECK(!modal.create_user_overlay_open());
    TAIJI_TUI_CHECK(modal.is_open());

    // Reopening starts fresh without leftover username
    modal.open_create_user_overlay_for_test();
    const std::string fresh_snap = render_modal_snapshot(modal);
    TAIJI_TUI_CHECK(fresh_snap.find("tempuser") == std::string::npos);
}

TAIJI_TUI_TEST(settings_web_users_manage_account_mouse_save_and_delete) {
    SettingsModal modal(tuinator::dark_theme());
    modal.open();
    modal.set_web_admin_state_for_test(sample_web_admin_state());
    modal.select_category_for_test(SettingsModal::Category::WebUsers);

    // Expand Accounts (1) and open alice's Manage Account dialog
    for (int i = 0; i < 8; ++i) {
        send_key(modal, tuinator::Key::Down);
    }
    send_key(modal, tuinator::Key::Enter); // expand Accounts
    send_key(modal, tuinator::Key::Down);  // select alice
    send_key(modal, tuinator::Key::Enter); // open Manage Account
    TAIJI_TUI_CHECK(modal.manage_user_overlay_open());

    const std::string snap = render_modal_snapshot(modal);
    int save_x = -1, save_y = -1;
    TAIJI_TUI_CHECK(find_text_pos(snap, " Save ", save_x, save_y));
    send_mouse_click(modal, save_x + 2, save_y);
    TAIJI_TUI_CHECK(!modal.manage_user_overlay_open());
    TAIJI_TUI_CHECK(modal.last_web_admin_action_for_test().find("\"action\":\"update_user\"") != std::string::npos);

    // Reopen Manage Account and click Delete -> asks for confirmation first (does NOT delete yet)
    send_key(modal, tuinator::Key::Enter);
    TAIJI_TUI_CHECK(modal.manage_user_overlay_open());
    const std::string snap2 = render_modal_snapshot(modal);
    int del_x = -1, del_y = -1;
    TAIJI_TUI_CHECK(find_text_pos(snap2, " Delete ", del_x, del_y));
    send_mouse_click(modal, del_x + 2, del_y);
    TAIJI_TUI_CHECK(modal.manage_user_overlay_open());
    TAIJI_TUI_CHECK(modal.last_web_admin_action_for_test().find("\"action\":\"delete\"") == std::string::npos);

    const std::string confirm_snap = render_modal_snapshot(modal);
    TAIJI_TUI_CHECK(confirm_snap.find("alice") != std::string::npos);
    TAIJI_TUI_CHECK(confirm_snap.find("cannot be undone") != std::string::npos ||
                    confirm_snap.find("rückgängig") != std::string::npos);

    // Clicking Cancel in the confirmation returns to Manage Account without deleting
    int cancel_x = -1, cancel_y = -1;
    TAIJI_TUI_CHECK(find_text_pos(confirm_snap, " Cancel ", cancel_x, cancel_y));
    send_mouse_click(modal, cancel_x + 2, cancel_y);
    TAIJI_TUI_CHECK(modal.manage_user_overlay_open());
    TAIJI_TUI_CHECK(modal.last_web_admin_action_for_test().find("\"action\":\"delete\"") == std::string::npos);

    // Click Delete again, then confirm Delete -> actually deletes
    send_mouse_click(modal, del_x + 2, del_y);
    const std::string confirm_snap2 = render_modal_snapshot(modal);
    int confirm_del_x = -1, confirm_del_y = -1;
    TAIJI_TUI_CHECK(find_text_pos(confirm_snap2, " Delete    Cancel ", confirm_del_x, confirm_del_y));
    send_mouse_click(modal, confirm_del_x + 2, confirm_del_y);
    TAIJI_TUI_CHECK(!modal.manage_user_overlay_open());
    TAIJI_TUI_CHECK(modal.last_web_admin_action_for_test().find("\"action\":\"delete\"") != std::string::npos);
}

TAIJI_TUI_TEST(settings_web_users_live_poll_updates_pending_requests) {
    SettingsModal modal(tuinator::dark_theme());
    modal.open();
    SettingsModal::WebAdminState st = sample_web_admin_state();
    st.qr_mode = "admin_pair";
    modal.set_web_admin_state_for_test(st);
    modal.select_category_for_test(SettingsModal::Category::WebUsers);

    const std::string before = render_modal_snapshot(modal);
    TAIJI_TUI_CHECK(before.find("▸ Profile requests (1)") != std::string::npos ||
                    before.find("▸ Profilanfragen (1)") != std::string::npos);

    // Simulate a new pending request arriving while Settings stays open
    const std::string updated_json =
        R"({"running":true,"managed_by_tui":true,"addr":"0.0.0.0:7331","login_url":"http://192.168.1.42:7331/","admin_pair_url":"http://192.168.1.42:7331/pair?code=ADMIN99","pairing_code":"ADMIN99","paired_devices_count":2,"allow_signup":true,"users":[{"id":"u_pending","username":"kumpel","role":"user","status":"pending"},{"id":"u_new","username":"neuling","role":"user","status":"pending"},{"id":"u_alice","username":"alice","role":"user","status":"approved"}]})";
    modal.apply_live_web_admin_json_for_test(updated_json);

    const std::string after = render_modal_snapshot(modal);
    TAIJI_TUI_CHECK(after.find("▸ Profile requests (2)") != std::string::npos ||
                    after.find("▸ Profilanfragen (2)") != std::string::npos);
    TAIJI_TUI_CHECK(modal.web_admin_state().qr_mode == "admin_pair");

    // Expand Profile requests -> newly arrived user is immediately visible
    for (int i = 0; i < 6; ++i) {
        send_key(modal, tuinator::Key::Down);
    }
    send_key(modal, tuinator::Key::Enter);
    const std::string expanded = render_modal_snapshot(modal);
    TAIJI_TUI_CHECK(expanded.find("neuling") != std::string::npos);
}
