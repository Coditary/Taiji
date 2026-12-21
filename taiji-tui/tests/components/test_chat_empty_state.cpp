#include "chat_empty_state.hpp"
#include "support/test_harness.hpp"

TAIJI_TUI_TEST(chat_empty_state_quick_actions_ignore_letter_keys) {
    ChatEmptyState empty(tuinator::dark_theme());
    empty.set_visible(true);

    int triggered = -1;
    empty.set_on_quick_action([&](int idx) { triggered = idx; });

    // Typing letters like 't', 'T', 'c', 'g' must not trigger quick actions.
    for (char ch : {'t', 'T', 'c', 'C', 'g', 'G'}) {
        tuinator::KeyPress kp{};
        kp.character = ch;
        TAIJI_TUI_CHECK(!empty.try_quick_action(kp));
        TAIJI_TUI_CHECK(triggered == -1);
    }

    // Digits '1', '2', '3' still match their displayed quick action shortcuts.
    tuinator::KeyPress d1{};
    d1.character = '1';
    TAIJI_TUI_CHECK(empty.try_quick_action(d1));
    TAIJI_TUI_CHECK(triggered == 0);

    tuinator::KeyPress d2{};
    d2.character = '2';
    TAIJI_TUI_CHECK(empty.try_quick_action(d2));
    TAIJI_TUI_CHECK(triggered == 1);

    tuinator::KeyPress d3{};
    d3.character = '3';
    TAIJI_TUI_CHECK(empty.try_quick_action(d3));
    TAIJI_TUI_CHECK(triggered == 2);
}
