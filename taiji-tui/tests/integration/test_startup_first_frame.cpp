#include <algorithm>
#include <cstdlib>
#include <filesystem>
#include <fstream>
#include <map>
#include <optional>
#include <string>
#include <unistd.h>
#include <vector>

#include <libtaiji.h>
#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/core/application.hpp>
#include <tuinator/testing/cell_styles.hpp>

#include "chat_app.hpp"
#include "support/test_harness.hpp"

namespace fs = std::filesystem;

namespace {

// Go keeps its own environment copy from process start. C setenv does not
// reach os.Getenv, so theme and project paths must be set through the embed.
class GoEnv {
public:
    void set(const std::string& key, const std::string& value) {
        remember(key);
        taiji_setenv(const_cast<char*>(key.c_str()), const_cast<char*>(value.c_str()));
    }

    void clear(const std::string& key) {
        remember(key);
        taiji_setenv(const_cast<char*>(key.c_str()), nullptr);
    }

    ~GoEnv() {
        for (auto it = saved_.rbegin(); it != saved_.rend(); ++it) {
            if (it->second.has_value()) {
                taiji_setenv(const_cast<char*>(it->first.c_str()), const_cast<char*>(it->second->c_str()));
            } else {
                taiji_setenv(const_cast<char*>(it->first.c_str()), nullptr);
            }
        }
    }

private:
    void remember(const std::string& key) {
        if (saved_.find(key) != saved_.end()) {
            return;
        }
        char* cur = taiji_getenv(const_cast<char*>(key.c_str()));
        if (cur == nullptr || cur[0] == '\0') {
            saved_.emplace(key, std::nullopt);
        } else {
            saved_.emplace(key, std::string(cur));
        }
        std::free(cur);
    }

    std::map<std::string, std::optional<std::string>> saved_;
};

class EnvScope {
public:
    void set(const char* key, const std::string& value) {
        remember(key);
        setenv(key, value.c_str(), 1);
    }

    void clear(const char* key) {
        remember(key);
        unsetenv(key);
    }

    ~EnvScope() {
        for (auto it = saved_.rbegin(); it != saved_.rend(); ++it) {
            if (it->second.has_value()) {
                setenv(it->first.c_str(), it->second->c_str(), 1);
            } else {
                unsetenv(it->first.c_str());
            }
        }
    }

private:
    void remember(const char* key) {
        for (const auto& item : saved_) {
            if (item.first == key) {
                return;
            }
        }
        const char* old = std::getenv(key);
        saved_.push_back({key, old != nullptr ? std::optional<std::string>(old) : std::nullopt});
    }

    std::vector<std::pair<std::string, std::optional<std::string>>> saved_;
};

class TempTree {
public:
    TempTree() {
        previous_cwd_ = fs::current_path();
        std::string pattern = (fs::temp_directory_path() / "taiji-startup-XXXXXX").string();
        std::vector<char> buffer(pattern.begin(), pattern.end());
        buffer.push_back('\0');
        char* made = mkdtemp(buffer.data());
        TAIJI_TUI_CHECK(made != nullptr);
        if (made != nullptr) {
            root_ = fs::path(made);
        }
    }

    ~TempTree() {
        std::error_code ec;
        fs::current_path(previous_cwd_, ec);
        if (!root_.empty()) {
            fs::remove_all(root_, ec);
        }
    }

    const fs::path& root() const { return root_; }

private:
    fs::path root_;
    fs::path previous_cwd_;
};

void write_text(const fs::path& path, const std::string& body) {
    fs::create_directories(path.parent_path());
    std::ofstream out(path);
    out << body;
}

void write_global_theme(const fs::path& xdg, const std::string& theme) {
    write_text(xdg / "taiji" / "config.yaml", "ui:\n  theme: " + theme + "\n  locale: en\n");
}

void write_resumed_session(const fs::path& root, const std::string& session_id, const std::string& name,
                           const std::string& user_text) {
    const fs::path session = root / ".taiji" / "sessions" / session_id;
    write_text(session / "state.json",
               std::string("{\n") + "  \"id\": \"" + session_id + "\",\n" + "  \"name\": \"" + name + "\",\n" +
                   "  \"created_at\": \"2026-01-01T00:00:00Z\",\n" + "  \"goal\": \"tui-chat\",\n" +
                   "  \"messages\": [\n" + "    {\"role\": \"user\", \"content\": \"" + user_text + "\"},\n" +
                   "    {\"role\": \"assistant\", \"content\": \"ready\"}\n" + "  ]\n" + "}\n");
    write_text(session / "events.jsonl", "");

    const fs::path script = root / "write_binding.py";
    write_text(script,
               "import hashlib, json, os\n"
               "from pathlib import Path\n"
               "root = Path(os.path.abspath(os.environ['TAIJI_FIXTURE_ROOT']))\n"
               "key = hashlib.sha256(str(root).encode()).hexdigest()[:32]\n"
               "dest = root / '.taiji' / 'dir-sessions'\n"
               "dest.mkdir(parents=True, exist_ok=True)\n"
               "(dest / (key + '.json')).write_text(json.dumps({\n"
               "    'work_dir': str(root),\n"
               "    'session_id': os.environ['TAIJI_FIXTURE_SESSION'],\n"
               "    'updated_at': '2026-01-01T00:00:00Z',\n"
               "}))\n");
    setenv("TAIJI_FIXTURE_ROOT", root.string().c_str(), 1);
    setenv("TAIJI_FIXTURE_SESSION", session_id.c_str(), 1);
    const std::string command = "python3 " + script.string();
    TAIJI_TUI_CHECK(std::system(command.c_str()) == 0);
}

struct FirstFrame {
    std::string screen;
    std::optional<tuinator::Rgb> main_background;
};

FirstFrame present_once(const fs::path& root) {
    tuinator::Application app(tuinator::MemoryTerminalBackend::create({120, 36}));
    ChatApp chat(app);
    chat.set_root();
    app.present();

    FirstFrame frame;
    auto* memory = dynamic_cast<tuinator::MemoryTerminalBackend*>(&app.backend());
    if (memory != nullptr) {
        frame.screen = memory->snapshot();
    }
    if (memory != nullptr) {
        const auto& cells = memory->cells();
        tuinator::Rgb best{};
        int best_count = 0;
        for (int y = 0; y < static_cast<int>(cells.size()); ++y) {
            const int x_end = std::min(static_cast<int>(cells[static_cast<std::size_t>(y)].size()), 70);
            for (int x = 30; x < x_end; ++x) {
                const auto& cell = cells[static_cast<std::size_t>(y)][static_cast<std::size_t>(x)];
                if (cell.ch != ' ') {
                    continue;
                }
                const tuinator::Rgb bg = tuinator::testing::resolve_cell_style(cell).background;
                int count = 0;
                for (int y2 = 0; y2 < static_cast<int>(cells.size()); ++y2) {
                    const int x2_end = std::min(static_cast<int>(cells[static_cast<std::size_t>(y2)].size()), 70);
                    for (int x2 = 30; x2 < x2_end; ++x2) {
                        const auto& other = cells[static_cast<std::size_t>(y2)][static_cast<std::size_t>(x2)];
                        if (other.ch == ' ' && tuinator::testing::resolve_cell_style(other).background == bg) {
                            ++count;
                        }
                    }
                }
                if (count > best_count) {
                    best_count = count;
                    best = bg;
                }
            }
        }
        if (best_count > 0) {
            frame.main_background = best;
        }
    }
    (void)root;
    return frame;
}

void isolate_home(EnvScope& env, GoEnv& go, const fs::path& root, const fs::path& xdg) {
    env.set("TAIJI_LOCAL", "1");
    env.set("TAIJI_START_PROJECT", root.string());
    env.clear("TAIJI_START_NEW_SESSION");
    env.clear("TAIJI_ROOT");
    env.set("XDG_CONFIG_HOME", xdg.string());
    env.set("XDG_DATA_HOME", (root / "data").string());

    go.set("TAIJI_LOCAL", "1");
    go.clear("TAIJI_START_NEW_SESSION");
    go.clear("TAIJI_ROOT");
    go.set("XDG_CONFIG_HOME", xdg.string());
    go.set("XDG_DATA_HOME", (root / "data").string());
}

} // namespace

/// Resumed chat, its sidebar row, and the saved theme are already on the first frame.
TAIJI_TUI_TEST(startup_first_frame_shows_resumed_chat_in_saved_theme) {
    TempTree tree;
    TAIJI_TUI_CHECK(!tree.root().empty());
    if (tree.root().empty()) {
        return;
    }
    const fs::path xdg = tree.root() / "xdg";
    write_global_theme(xdg, "high_contrast");
    write_resumed_session(tree.root(), "sessalpha", "ZebChat", "ZebMsgAlpha");

    EnvScope env;
    GoEnv go;
    isolate_home(env, go, tree.root(), xdg);

    const FirstFrame frame = present_once(tree.root());
    TAIJI_TUI_CHECK(frame.screen.find("ZebMsgAlpha") != std::string::npos);
    TAIJI_TUI_CHECK(frame.screen.find("ZebChat") != std::string::npos);
    TAIJI_TUI_CHECK(frame.screen.find("Send a message to start") == std::string::npos);
    TAIJI_TUI_CHECK(frame.screen.find("Index codebase") == std::string::npos);
    TAIJI_TUI_CHECK(frame.main_background.has_value());
    if (frame.main_background.has_value()) {
        TAIJI_TUI_CHECK(*frame.main_background == tuinator::Rgb(10, 10, 18));
        TAIJI_TUI_CHECK(*frame.main_background != tuinator::Rgb(26, 27, 38));
    }
}

/// A different saved theme and a different resumed transcript, still on the first frame.
TAIJI_TUI_TEST(startup_first_frame_uses_each_saved_theme_and_transcript) {
    TempTree tree;
    TAIJI_TUI_CHECK(!tree.root().empty());
    if (tree.root().empty()) {
        return;
    }
    const fs::path xdg = tree.root() / "xdg";
    write_global_theme(xdg, "nord");
    write_resumed_session(tree.root(), "sessbeta", "NordChat", "NordMsgBeta");

    EnvScope env;
    GoEnv go;
    isolate_home(env, go, tree.root(), xdg);

    const FirstFrame frame = present_once(tree.root());
    TAIJI_TUI_CHECK(frame.screen.find("NordMsgBeta") != std::string::npos);
    TAIJI_TUI_CHECK(frame.screen.find("NordChat") != std::string::npos);
    TAIJI_TUI_CHECK(frame.screen.find("Send a message to start") == std::string::npos);
    TAIJI_TUI_CHECK(frame.main_background.has_value());
    if (frame.main_background.has_value()) {
        TAIJI_TUI_CHECK(*frame.main_background == tuinator::Rgb(46, 52, 64));
        TAIJI_TUI_CHECK(*frame.main_background != tuinator::Rgb(26, 27, 38));
    }
}

/// No resumed chat still paints the saved theme, and keeps the empty start screen.
TAIJI_TUI_TEST(startup_first_frame_without_session_keeps_saved_theme) {
    TempTree tree;
    TAIJI_TUI_CHECK(!tree.root().empty());
    if (tree.root().empty()) {
        return;
    }
    const fs::path xdg = tree.root() / "xdg";
    write_global_theme(xdg, "high_contrast");

    EnvScope env;
    GoEnv go;
    isolate_home(env, go, tree.root(), xdg);

    const FirstFrame frame = present_once(tree.root());
    TAIJI_TUI_CHECK(frame.screen.find("Send a message to start") != std::string::npos);
    TAIJI_TUI_CHECK(frame.screen.find("ZebMsgAlpha") == std::string::npos);
    TAIJI_TUI_CHECK(frame.main_background.has_value());
    if (frame.main_background.has_value()) {
        TAIJI_TUI_CHECK(*frame.main_background == tuinator::Rgb(10, 10, 18));
        TAIJI_TUI_CHECK(*frame.main_background != tuinator::Rgb(26, 27, 38));
    }
}

/// Resumed sessions with saved persistent/async subagents must list them under AGENTS
/// immediately on the first frame, without needing to switch chats or send a message first.
TAIJI_TUI_TEST(startup_first_frame_shows_resumed_subagents_in_agents_panel) {
    TempTree tree;
    TAIJI_TUI_CHECK(!tree.root().empty());
    if (tree.root().empty()) {
        return;
    }
    const fs::path xdg = tree.root() / "xdg";
    write_global_theme(xdg, "high_contrast");
    write_resumed_session(tree.root(), "sesssubs", "SubChat", "SubMsgStart");
    write_text(tree.root() / ".taiji" / "sessions" / "sesssubs" / "state.json",
               "{\n"
               "  \"id\": \"sesssubs\",\n"
               "  \"name\": \"SubChat\",\n"
               "  \"created_at\": \"2026-01-01T00:00:00Z\",\n"
               "  \"goal\": \"tui-chat\",\n"
               "  \"messages\": [\n"
               "    {\"role\": \"user\", \"content\": \"SubMsgStart\"},\n"
               "    {\"role\": \"assistant\", \"content\": \"ready\"}\n"
               "  ],\n"
               "  \"settings\": {\n"
               "    \"subagents\": [\n"
               "      {\"id\": \"Worker:1\", \"persona\": \"Worker\", \"parent_id\": \"Taiji\", \"persistent\": true, \"interactive\": true, \"execution_mode\": \"async\", \"context_mode\": \"clean\", \"status\": \"idle\"}\n"
               "    ]\n"
               "  }\n"
               "}\n");

    EnvScope env;
    GoEnv go;
    isolate_home(env, go, tree.root(), xdg);

    const FirstFrame frame = present_once(tree.root());
    TAIJI_TUI_CHECK(frame.screen.find("SubMsgStart") != std::string::npos);
    TAIJI_TUI_CHECK(frame.screen.find("Worker:1") != std::string::npos);
}
