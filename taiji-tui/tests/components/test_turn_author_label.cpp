#include "model_display.hpp"
#include "support/test_harness.hpp"
#include "turn_author_label.hpp"

TAIJI_TUI_TEST(turn_author_keeps_the_model_that_ran_the_turn) {
    const std::string stored = "Taiji (qwen3.0.27b)";
    const std::string live = "Taiji (gemma4.12b)";
    TAIJI_TUI_CHECK(turn_author_label(stored, live) == stored);
    TAIJI_TUI_CHECK(turn_author_label("", live) == live);
}

TAIJI_TUI_TEST(switching_models_freezes_finished_turns_on_the_previous_model) {
    std::string unlabeled;
    keep_finished_turn_author(unlabeled, true, "Taiji (qwen3.0.27b)");
    TAIJI_TUI_CHECK(unlabeled == "Taiji (qwen3.0.27b)");

    std::string already = "Taiji (qwen3.0.27b)";
    keep_finished_turn_author(already, true, "Taiji (gemma4.12b)");
    TAIJI_TUI_CHECK(already == "Taiji (qwen3.0.27b)");

    std::string queued;
    keep_finished_turn_author(queued, false, "Taiji (qwen3.0.27b)");
    TAIJI_TUI_CHECK(queued.empty());
}

TAIJI_TUI_TEST(model_display_formats_raw_ollama_gguf_and_matches_header) {
    const std::string display = format_model_display_label("ollama/qwen3.8_27b.gguf");
    TAIJI_TUI_CHECK(display == "qwen3.8_27b");

    const std::string header =
        turn_author_label_for_model("", display, "Taiji", "Taiji (gemma4_12b-100k)");
    TAIJI_TUI_CHECK(header == "Taiji (qwen3.8_27b)");

    const std::string override_stale =
        turn_author_label_for_model("Taiji (gemma4_12b-100k)", display, "Taiji", "Taiji (gemma4_12b-100k)");
    TAIJI_TUI_CHECK(override_stale == "Taiji (qwen3.8_27b)");
}
