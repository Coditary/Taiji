#pragma once

#include <cstdlib>
#include <iostream>
#include <string>
#include <vector>

namespace tuinator::test {

struct Failure {
    std::string message;
};

inline std::vector<Failure>& failures() {
    static std::vector<Failure> items;
    return items;
}

inline void check(bool condition, const char* expr, const char* file, int line) {
    if (!condition) {
        failures().push_back({std::string(file) + ":" + std::to_string(line) + ": " + expr});
    }
}

#define TAIJI_TUI_CHECK(expr) ::tuinator::test::check(static_cast<bool>(expr), #expr, __FILE__, __LINE__)

struct TestCase {
    const char* name;
    const char* file;
    void (*run)();
};

inline std::vector<TestCase>& registry() {
    static std::vector<TestCase> cases;
    return cases;
}

struct Registrar {
    Registrar(const char* name, const char* file, void (*run)()) { registry().push_back({name, file, run}); }
};

#define TAIJI_TUI_TEST(name)                                                                                           \
    void taiji_tui_test_##name();                                                                                      \
    static ::tuinator::test::Registrar taiji_tui_registrar_##name(#name, __FILE__, taiji_tui_test_##name);            \
    void taiji_tui_test_##name()

// TAIJI_TUI_TEST_LAYER selects unit (components, i18n), integration, or system
// (full ChatApp). Unset runs every registered test.
inline bool layer_selected(const char* file) {
    const char* layer = std::getenv("TAIJI_TUI_TEST_LAYER");
    if (layer == nullptr || layer[0] == '\0' || std::string(layer) == "all") {
        return true;
    }
    const std::string path = file != nullptr ? file : "";
    const bool in_integration = path.find("tests/integration/") != std::string::npos;
    const bool system = path.find("test_theme_picker_chat_app.cpp") != std::string::npos ||
                        path.find("test_startup_first_frame.cpp") != std::string::npos;
    const std::string want = layer;
    if (want == "unit") {
        return !in_integration;
    }
    if (want == "integration") {
        return in_integration && !system;
    }
    if (want == "system") {
        return system;
    }
    return true;
}

inline int run_all() {
    int ran = 0;
    int skipped = 0;
    for (const TestCase& test : registry()) {
        if (!layer_selected(test.file)) {
            ++skipped;
            continue;
        }
        if (const char* filter = std::getenv("TAIJI_TUI_TEST_FILTER");
            filter != nullptr && filter[0] != '\0') {
            const std::string name = test.name != nullptr ? test.name : "";
            const std::string file = test.file != nullptr ? test.file : "";
            if (name.find(filter) == std::string::npos && file.find(filter) == std::string::npos) {
                ++skipped;
                continue;
            }
        }
        std::cout << "[....] " << test.name << ' ';
        failures().clear();
        test.run();
        if (failures().empty()) {
            std::cout << "OK\n";
            ++ran;
        } else {
            std::cout << "FAIL\n";
            for (const Failure& failure : failures()) {
                std::cerr << "       " << failure.message << '\n';
            }
            return 1;
        }
    }
    const char* layer = std::getenv("TAIJI_TUI_TEST_LAYER");
    if (ran == 0 && layer != nullptr && layer[0] != '\0' && std::string(layer) != "all") {
        std::cerr << "no tests matched TAIJI_TUI_TEST_LAYER=" << layer << '\n';
        return 1;
    }
    std::cout << "\nResult: " << ran << " passed, 0 failed";
    if (skipped > 0) {
        std::cout << ", " << skipped << " skipped";
    }
    std::cout << '\n';
    return 0;
}

} // namespace tuinator::test
