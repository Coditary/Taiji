#include "settings_modal.hpp"
#include "support/test_harness.hpp"

#include <tuinator/render/text.hpp>

TAIJI_TUI_TEST(settings_cycle_arrows_keep_the_same_columns_for_short_and_long_values) {
    const int slot = settings_cycle_slot_width(40);
    TAIJI_TUI_CHECK(slot == settings_cycle_slot_width(80));
    TAIJI_TUI_CHECK(slot == 28);

    const int left_w = tuinator::text_display_width("◂ ");
    const int right_x = settings_cycle_right_arrow_x(slot);
    TAIJI_TUI_CHECK(right_x == slot - tuinator::text_display_width("▸"));
    TAIJI_TUI_CHECK(right_x > left_w);

    TAIJI_TUI_CHECK(settings_cycle_arrow_direction(0, slot) == -1);
    TAIJI_TUI_CHECK(settings_cycle_arrow_direction(left_w - 1, slot) == -1);
    TAIJI_TUI_CHECK(settings_cycle_arrow_direction(left_w, slot) == 1);
    TAIJI_TUI_CHECK(settings_cycle_arrow_direction(right_x, slot) == 1);
    TAIJI_TUI_CHECK(settings_cycle_arrow_direction(right_x, slot) ==
                    settings_cycle_arrow_direction(right_x, settings_cycle_slot_width(40)));
}

TAIJI_TUI_TEST(settings_cycle_slot_shrinks_only_when_the_column_is_narrower) {
    const int narrow = settings_cycle_slot_width(12);
    TAIJI_TUI_CHECK(narrow == 12);
    TAIJI_TUI_CHECK(settings_cycle_right_arrow_x(narrow) < settings_cycle_right_arrow_x(28));
    TAIJI_TUI_CHECK(settings_cycle_arrow_direction(0, narrow) == -1);
    TAIJI_TUI_CHECK(settings_cycle_arrow_direction(settings_cycle_right_arrow_x(narrow), narrow) == 1);
    TAIJI_TUI_CHECK(settings_cycle_arrow_direction(-1, 28) == 1);
}
