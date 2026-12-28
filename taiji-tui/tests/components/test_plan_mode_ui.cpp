#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/core/application.hpp>
#include <tuinator/core/event.hpp>
#include <tuinator/testing/app_driver.hpp>
#include <tuinator/testing/widget_query.hpp>

#include "chat_app.hpp"
#include "chat_input_bar.hpp"
#include "scenes/scenes.hpp"
#include "sidebar_kv_row.hpp"
#include "support/test_harness.hpp"
#include "ui_test_ids.hpp"
#include "ui_theme.hpp"

#include <chrono>
#include <string>
#include <thread>

namespace {

SidebarKvRow* actor_state_row(tuinator::Application& app) {
    tuinator::Widget* root = app.root();
    if (root == nullptr) {
        return nullptr;
    }
    return dynamic_cast<SidebarKvRow*>(
        tuinator::testing::find_by_selector(*root, taiji::ui::test_id::kSidebarActorState));
}

}  // namespace

TAIJI_TUI_TEST(plan_mode_does_not_print_plan_or_read_only_in_agent_state) {
    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    app.present();

    chat.apply_switched_session_settings_for_test(R"({"interaction_mode":"plan","plan_ready":true})");
    app.present();

    SidebarKvRow* row = actor_state_row(app);
    TAIJI_TUI_CHECK(row != nullptr);
    TAIJI_TUI_CHECK(row->detail().find("PLAN") == std::string::npos);
    TAIJI_TUI_CHECK(row->detail().find("READ-ONLY") == std::string::npos);
    TAIJI_TUI_CHECK(row->detail().find("Read only") == std::string::npos);

    tuinator::Widget* root = app.root();
    TAIJI_TUI_CHECK(root != nullptr);
    TAIJI_TUI_CHECK(tuinator::testing::find_by_selector(*root, taiji::ui::test_id::kComposerPlanBadge) != nullptr);
}

TAIJI_TUI_TEST(plan_mode_agent_state_stays_empty_when_the_agent_has_no_state) {
    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    app.present();

    chat.apply_switched_session_settings_for_test(R"({"interaction_mode":"plan"})");
    app.present();
    SidebarKvRow* plan_row = actor_state_row(app);
    TAIJI_TUI_CHECK(plan_row != nullptr);
    TAIJI_TUI_CHECK(plan_row->detail().find("PLAN") == std::string::npos);
    TAIJI_TUI_CHECK(plan_row->detail().find("READ-ONLY") == std::string::npos);

    chat.apply_switched_session_settings_for_test(R"({"interaction_mode":"agent"})");
    app.present();
    SidebarKvRow* agent_row = actor_state_row(app);
    TAIJI_TUI_CHECK(agent_row != nullptr);
    TAIJI_TUI_CHECK(agent_row->detail().find("PLAN") == std::string::npos);
    TAIJI_TUI_CHECK(agent_row->detail().find("READ-ONLY") == std::string::npos);
}

TAIJI_TUI_TEST(plan_ready_shows_handoff_choices) {
    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    app.present();

    chat.apply_switched_session_settings_for_test(R"({"interaction_mode":"plan","plan_ready":true})");
    app.present();

    tuinator::Widget* root = app.root();
    TAIJI_TUI_CHECK(root != nullptr);
    TAIJI_TUI_CHECK(tuinator::testing::find_by_selector(*root, taiji::ui::test_id::kComposerPlanHandoff) != nullptr);
}

TAIJI_TUI_TEST(plan_handoff_stays_hidden_until_a_plan_is_ready) {
    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    app.present();

    chat.apply_switched_session_settings_for_test(R"({"interaction_mode":"plan","plan_ready":false})");
    app.present();

    tuinator::Widget* root = app.root();
    TAIJI_TUI_CHECK(root != nullptr);
    TAIJI_TUI_CHECK(tuinator::testing::find_by_selector(*root, taiji::ui::test_id::kComposerPlanHandoff) == nullptr);
}

namespace {

void wait_for_runtime(ChatApp& chat) {
    for (int i = 0; i < 120; ++i) {
        chat.poll_updates();
        std::this_thread::sleep_for(std::chrono::milliseconds(25));
    }
    chat.set_runtime_ready_for_test(true);
    chat.poll_updates();
}

void focus_composer_prompt(tuinator::Application& app) {
    if (tuinator::Widget* root = app.root()) {
        if (tuinator::Widget* prompt =
                tuinator::testing::find_by_selector(*root, taiji::ui::test_id::kComposerPromptInput)) {
            app.focus_widget(prompt);
        }
    }
}

void press_digit(tuinator::Application& app, char digit) {
    tuinator::KeyPress key;
    key.character = digit;
    key.text = std::string(1, digit);
    app.dispatch_event(key);
}

}  // namespace

TAIJI_TUI_TEST(plan_handoff_hotkey_1_queues_approve) {
    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    wait_for_runtime(chat);
    app.present();
    chat.apply_switched_session_settings_for_test(R"({"interaction_mode":"plan","plan_ready":true})");
    chat.set_worker_busy_for_test(true);
    focus_composer_prompt(app);
    app.present();

    press_digit(app, '1');
    const auto queued = chat.queued_items_for_test();
    TAIJI_TUI_CHECK(queued.size() == 1);
    TAIJI_TUI_CHECK(!queued.empty() && queued[0] == "/plan approve");
}

TAIJI_TUI_TEST(plan_handoff_hotkey_2_queues_fresh_approve) {
    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    wait_for_runtime(chat);
    app.present();
    chat.apply_switched_session_settings_for_test(R"({"interaction_mode":"plan","plan_ready":true})");
    chat.set_worker_busy_for_test(true);
    focus_composer_prompt(app);
    app.present();

    press_digit(app, '2');
    const auto queued = chat.queued_items_for_test();
    TAIJI_TUI_CHECK(queued.size() == 1);
    TAIJI_TUI_CHECK(!queued.empty() && queued[0] == "/plan approve fresh");
}

TAIJI_TUI_TEST(plan_handoff_hotkey_4_queues_cancel) {
    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    wait_for_runtime(chat);
    app.present();
    chat.apply_switched_session_settings_for_test(R"({"interaction_mode":"plan","plan_ready":true})");
    chat.set_worker_busy_for_test(true);
    focus_composer_prompt(app);
    app.present();

    press_digit(app, '4');
    const auto queued = chat.queued_items_for_test();
    TAIJI_TUI_CHECK(queued.size() == 1);
    TAIJI_TUI_CHECK(!queued.empty() && queued[0] == "/plan exit");
}

TAIJI_TUI_TEST(plan_handoff_hotkeys_stay_inactive_until_a_plan_is_ready) {
    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    wait_for_runtime(chat);
    app.present();
    chat.apply_switched_session_settings_for_test(R"({"interaction_mode":"plan","plan_ready":false})");
    chat.set_worker_busy_for_test(true);
    focus_composer_prompt(app);
    app.present();

    press_digit(app, '1');
    TAIJI_TUI_CHECK(chat.queued_items_for_test().empty());
}

TAIJI_TUI_TEST(plan_handoff_bar_is_visible_in_rendered_composer_snapshot) {
    ui_apply_corners_pref("rounded");
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    auto bar = std::make_unique<ChatInputBar>();
    bar->set_composer(std::move(composer));
    tuinator::testing::AppDriver driver({100, 24}, std::move(bar));
    mc->set_plan_mode(true, true);
    driver.present();

    const std::string snap = driver.snapshot_text();
    TAIJI_TUI_CHECK(snap.find("[1] Approve") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("[2] Fresh") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("[3] Refine") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("[4] Cancel") != std::string::npos);
}

TAIJI_TUI_TEST(plan_mode_tints_composer_frame_border_with_accent) {
    ui_apply_corners_pref("rounded");
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    auto bar = std::make_unique<ChatInputBar>();
    bar->set_composer(std::move(composer));
    tuinator::testing::AppDriver driver({100, 24}, std::move(bar));
    mc->set_plan_mode(true, false);
    driver.present();

    const tuinator::Rgb accent = ui_accent();
    const auto& rows = driver.backend().cells();
    bool saw_accent_corner = false;
    for (const auto& row : rows) {
        for (const auto& cell : row) {
            if (cell.glyph == "╭" && cell.style.foreground_rgb == accent) {
                saw_accent_corner = true;
                break;
            }
        }
        if (saw_accent_corner) {
            break;
        }
    }
    TAIJI_TUI_CHECK(saw_accent_corner);
}

TAIJI_TUI_TEST(plan_handoff_double_space_approve_fresh_exits_plan_mode) {
    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    wait_for_runtime(chat);
    app.present();
    chat.apply_switched_session_settings_for_test(R"({"interaction_mode":"plan","plan_ready":true})");
    chat.set_worker_busy_for_test(true);
    app.present();

    chat.submit_message_for_test("/plan approve  fresh");
    app.present();

    tuinator::Widget* root = app.root();
    TAIJI_TUI_CHECK(root != nullptr);
    TAIJI_TUI_CHECK(tuinator::testing::find_by_selector(*root, taiji::ui::test_id::kComposerPlanBadge) == nullptr);
    TAIJI_TUI_CHECK(tuinator::testing::find_by_selector(*root, taiji::ui::test_id::kComposerPlanHandoff) == nullptr);
}

TAIJI_TUI_TEST(new_plan_task_clears_stale_plan_ready_handoff) {
    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 40}));
    ChatApp chat(app);
    chat.set_root();
    wait_for_runtime(chat);
    app.present();
    chat.apply_switched_session_settings_for_test(R"({"interaction_mode":"plan","plan_ready":true})");
    chat.set_worker_busy_for_test(true);
    app.present();

    chat.submit_message_for_test("/plan add webhook retries");
    app.present();

    tuinator::Widget* root = app.root();
    TAIJI_TUI_CHECK(root != nullptr);
    TAIJI_TUI_CHECK(tuinator::testing::find_by_selector(*root, taiji::ui::test_id::kComposerPlanBadge) != nullptr);
    TAIJI_TUI_CHECK(tuinator::testing::find_by_selector(*root, taiji::ui::test_id::kComposerPlanHandoff) == nullptr);
}
