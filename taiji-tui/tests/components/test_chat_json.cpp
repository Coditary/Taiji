#include "chat_json.hpp"
#include "support/test_harness.hpp"

#include <string>
#include <vector>

TAIJI_TUI_TEST(chat_json_splits_objects_with_braces_in_strings) {
    const std::string payload =
        R"([{"user":"show {\"a\":1}","assistant":"} fake {","activity":[{"type":"observation","text":"{\"metrics\":{\"total_duration_ms\":999}}"}],"metrics":{"total_duration_ms":420,"model":"gemma4_12b"}},{"user":"second","assistant":"ok","metrics":{"total_duration_ms":150,"output_tokens":7},"terminal_note":""}])";

    const std::vector<std::string> objs = chat_json::split_top_level_objects(payload);
    TAIJI_TUI_CHECK(objs.size() == 2);

    const std::string first_metrics = chat_json::extract_top_level_value(objs[0], "metrics");
    TAIJI_TUI_CHECK(first_metrics.find("420") != std::string::npos);
    TAIJI_TUI_CHECK(first_metrics.find("999") == std::string::npos);

    const std::string second_user = chat_json::extract_top_level_value(objs[1], "user");
    TAIJI_TUI_CHECK(second_user == "\"second\"");

    const std::string second_metrics = chat_json::extract_top_level_value(objs[1], "metrics");
    TAIJI_TUI_CHECK(second_metrics.find("150") != std::string::npos);
}
