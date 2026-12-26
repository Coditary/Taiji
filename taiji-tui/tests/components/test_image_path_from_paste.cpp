#include "composer_image_clipboard.hpp"
#include "support/test_harness.hpp"

#include <cstdlib>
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

TAIJI_TUI_TEST(load_image_file_decodes_grayscale_png_and_gif) {
    namespace fs = std::filesystem;
    const fs::path gray_png = fs::temp_directory_path() / "taiji-test-gray.png";
    const fs::path gif_file = fs::temp_directory_path() / "taiji-test-anim.gif";
    const fs::path gray_jpg = fs::temp_directory_path() / "taiji-test-gray.jpg";

    const int r1 = std::system(
        ("ffmpeg -loglevel error -y -f lavfi -i color=c=gray:s=8x8 -frames:v 1 -pix_fmt gray \"" + gray_png.string() +
         "\" 2>/dev/null")
            .c_str());
    const int r2 = std::system(
        ("ffmpeg -loglevel error -y -f lavfi -i color=c=red:s=8x8 -frames:v 1 \"" + gif_file.string() +
         "\" 2>/dev/null")
            .c_str());
    const int r3 = std::system(
        ("ffmpeg -loglevel error -y -f lavfi -i color=c=gray:s=8x8 -frames:v 1 -pix_fmt yuvj420p \"" +
         gray_jpg.string() + "\" 2>/dev/null")
            .c_str());
    TAIJI_TUI_CHECK(r1 == 0 && r2 == 0 && r3 == 0);

    const auto loaded_gray_png = load_image_file(gray_png.string());
    const auto loaded_gif = load_image_file(gif_file.string());
    const auto loaded_gray_jpg = load_image_file(gray_jpg.string());

    TAIJI_TUI_CHECK(loaded_gray_png.has_value() && !loaded_gray_png->empty());
    TAIJI_TUI_CHECK(loaded_gif.has_value() && !loaded_gif->empty());
    TAIJI_TUI_CHECK(loaded_gray_jpg.has_value() && !loaded_gray_jpg->empty());

    std::error_code ec;
    fs::remove(gray_png, ec);
    fs::remove(gif_file, ec);
    fs::remove(gray_jpg, ec);
}

TAIJI_TUI_TEST(ffmpeg_convert_command_disables_stdin_and_caps_thumbnail_size) {
    const std::string cmd = build_ffmpeg_convert_command("/tmp/in 'test'.png", "/tmp/out.png", 1024);
    TAIJI_TUI_CHECK(cmd.find("-nostdin") != std::string::npos);
    TAIJI_TUI_CHECK(cmd.find("</dev/null") != std::string::npos);
    TAIJI_TUI_CHECK(cmd.find("-frames:v 1") != std::string::npos);
    TAIJI_TUI_CHECK(cmd.find("-pix_fmt rgba") != std::string::npos);
    TAIJI_TUI_CHECK(cmd.find("scale=") != std::string::npos);
}
