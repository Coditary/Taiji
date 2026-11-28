#include "composer_image_clipboard.hpp"
#include "support/test_harness.hpp"

#include <filesystem>
#include <fstream>
#include <string>

namespace {

std::filesystem::path write_temp_png(const std::string& name) {
    const std::filesystem::path path = std::filesystem::temp_directory_path() / name;
    std::ofstream out(path, std::ios::binary);
    out << "png";
    return path;
}

template <typename Fn>
bool runs_without_throw(Fn&& fn) {
    try {
        fn();
        return true;
    } catch (const std::exception&) {
        return false;
    }
}

} // namespace

TAIJI_TUI_TEST(pasted_chat_line_is_not_a_filename) {
    const std::string chat(400, 'a');
    std::optional<std::string> got;
    TAIJI_TUI_CHECK(runs_without_throw([&] { got = image_path_from_pasted_text(chat); }));
    TAIJI_TUI_CHECK(!got.has_value());
}

TAIJI_TUI_TEST(pasted_sentence_is_not_a_filename) {
    const std::string chat = "hello, this is a message and not a file path";
    std::optional<std::string> got;
    TAIJI_TUI_CHECK(runs_without_throw([&] { got = image_path_from_pasted_text(chat); }));
    TAIJI_TUI_CHECK(!got.has_value());
}

TAIJI_TUI_TEST(pasted_overlong_image_name_is_not_a_filename) {
    const std::string chat = std::string(300, 'b') + ".png";
    std::optional<std::string> got;
    TAIJI_TUI_CHECK(runs_without_throw([&] { got = image_path_from_pasted_text(chat); }));
    TAIJI_TUI_CHECK(!got.has_value());
}

TAIJI_TUI_TEST(pasted_existing_png_path_stays_a_path) {
    const std::filesystem::path file = write_temp_png("taiji-paste-shot.png");
    const std::optional<std::string> got = image_path_from_pasted_text(file.string());
    TAIJI_TUI_CHECK(got.has_value());
    TAIJI_TUI_CHECK(got == file.string());
    std::filesystem::remove(file);
}

TAIJI_TUI_TEST(pasted_quoted_png_path_stays_a_path) {
    const std::filesystem::path file = write_temp_png("taiji-paste-quoted.png");
    const std::optional<std::string> got = image_path_from_pasted_text("\"" + file.string() + "\"");
    TAIJI_TUI_CHECK(got.has_value());
    TAIJI_TUI_CHECK(got == file.string());
    std::filesystem::remove(file);
}
