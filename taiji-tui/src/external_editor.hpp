#pragma once

#include <tuinator/backend/terminal_backend.hpp>
#include <tuinator/core/application.hpp>

#include <cstdlib>
#include <filesystem>
#include <fstream>
#include <string>
#include <system_error>
#if defined(__unix__) || defined(__APPLE__)
#include <fcntl.h>
#include <termios.h>
#include <unistd.h>
#endif

namespace taiji::external_editor {

struct LaunchResult {
    bool ok = false;
    bool mtime_changed = false;
    int exit_code = 0;
    std::string error;
};

inline bool executable_in_path(const std::string& name) {
    if (name.empty()) {
        return false;
    }
    const char* path_env = std::getenv("PATH");
    if (path_env == nullptr || *path_env == '\0') {
        return false;
    }
    std::string paths(path_env);
    std::size_t pos = 0;
    while (pos <= paths.size()) {
        const std::size_t sep = paths.find(':', pos);
        const std::string dir = paths.substr(pos, sep == std::string::npos ? std::string::npos : sep - pos);
        if (!dir.empty()) {
            std::error_code ec;
            const std::filesystem::path candidate = std::filesystem::path(dir) / name;
            const auto st = std::filesystem::status(candidate, ec);
            if (!ec && std::filesystem::is_regular_file(st)) {
                const auto perms = st.permissions();
                const auto exec_bits = std::filesystem::perms::owner_exec |
                                       std::filesystem::perms::group_exec |
                                       std::filesystem::perms::others_exec;
                if ((perms & exec_bits) != std::filesystem::perms::none) {
                    return true;
                }
            }
        }
        if (sep == std::string::npos) {
            break;
        }
        pos = sep + 1;
    }
    return false;
}

inline std::string resolve_editor() {
    if (const char* visual = std::getenv("VISUAL"); visual != nullptr && *visual != '\0') {
        return std::string(visual);
    }
    if (const char* editor = std::getenv("EDITOR"); editor != nullptr && *editor != '\0') {
        return std::string(editor);
    }
    if (executable_in_path("vi")) {
        return "vi";
    }
    if (executable_in_path("nano")) {
        return "nano";
    }
    return "vi";
}

inline std::string shell_single_quote(const std::string& value) {
    std::string out;
    out.reserve(value.size() + 4);
    out.push_back('\'');
    for (char ch : value) {
        if (ch == '\'') {
            out += "'\\''";
        } else {
            out.push_back(ch);
        }
    }
    out.push_back('\'');
    return out;
}

inline LaunchResult launch_with_suspend(tuinator::Application& app, const std::string& path,
                                        bool create_if_missing = false) {
    LaunchResult result;
    if (path.empty()) {
        result.error = "No file path specified.";
        return result;
    }
    if (create_if_missing) {
        std::error_code ec;
        std::filesystem::create_directories(std::filesystem::path(path).parent_path(), ec);
        if (!std::filesystem::exists(path, ec)) {
            std::ofstream out(path);
            out << "# Project instructions\n";
        }
    }

    std::error_code before_ec;
    const bool existed_before = std::filesystem::exists(path, before_ec) && !before_ec;
    const auto mtime_before = existed_before ? std::filesystem::last_write_time(path, before_ec)
                                             : std::filesystem::file_time_type{};

    const std::string editor = resolve_editor();
    const std::string cmd = editor + " " + shell_single_quote(path);

    auto& backend = app.backend();
#if defined(__unix__) || defined(__APPLE__)
    // Disable mouse capture cleanly before suspending so SGR fragments cannot leak on resume.
    if (const int tty = ::open("/dev/tty", O_WRONLY | O_NOCTTY); tty >= 0) {
        constexpr char kDisableMouse[] = "\033[?1000l\033[?1002l\033[?1003l\033[?1006l";
        const auto ignored = ::write(tty, kDisableMouse, sizeof(kDisableMouse) - 1);
        (void)ignored;
        ::close(tty);
    }
#endif
    backend.shutdown();
    const int rc = std::system(cmd.c_str());
#if defined(__unix__) || defined(__APPLE__)
    // Drain any orphaned stdin bytes / escape fragments before re-enabling raw mode & mouse tracking.
    ::tcflush(STDIN_FILENO, TCIFLUSH);
#endif
    backend.init();
    backend.invalidate_graphics();
    app.repaint_all();

    result.exit_code = rc;
    std::error_code after_ec;
    const bool exists_after = std::filesystem::exists(path, after_ec) && !after_ec;
    if (exists_after) {
        const auto mtime_after = std::filesystem::last_write_time(path, after_ec);
        if (!after_ec) {
            result.mtime_changed = (!existed_before || mtime_after != mtime_before);
        }
    }
    if (rc != 0) {
        result.ok = false;
        result.error = "Editor exited with status " + std::to_string(rc) + ".";
        return result;
    }
    result.ok = true;
    return result;
}

inline bool open_external_file(const std::string& path) {
    if (path.empty()) {
        return false;
    }
#if defined(__APPLE__)
    const std::string opener = "open";
#else
    const std::string opener = "xdg-open";
#endif
    if (!executable_in_path(opener)) {
        return false;
    }
    const std::string cmd = opener + " " + shell_single_quote(path) + " >/dev/null 2>&1 &";
    return std::system(cmd.c_str()) == 0;
}

} // namespace taiji::external_editor
