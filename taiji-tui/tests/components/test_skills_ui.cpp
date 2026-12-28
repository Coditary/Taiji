#include <tuinator/core/event.hpp>
#include <tuinator/testing/app_driver.hpp>
#include <tuinator/testing/widget_query.hpp>
#include <tuinator/widgets/controls/text_input.hpp>

#include "activity_log.hpp"
#include "chat_input_bar.hpp"
#include "message_composer.hpp"
#include "scenes/scenes.hpp"
#include "skills_modal.hpp"
#include "support/test_harness.hpp"
#include "ui_test_ids.hpp"
#include "ui_theme.hpp"

namespace {

tuinator::KeyPress key_code(tuinator::Key k, bool shift = false) {
    tuinator::KeyPress kp;
    kp.key = k;
    kp.shift = shift;
    return kp;
}

tuinator::KeyPress key_char(char ch) {
    tuinator::KeyPress kp;
    kp.key = tuinator::Key::None;
    kp.character = static_cast<char32_t>(static_cast<unsigned char>(ch));
    return kp;
}

void set_prompt(tuinator::testing::AppDriver& driver, MessageComposer* mc, const std::string& text) {
    auto* input = dynamic_cast<tuinator::TextInput*>(
        tuinator::testing::find_by_selector(driver.root(), taiji::ui::test_id::kComposerPromptInput));
    TAIJI_TUI_CHECK(input != nullptr);
    input->set_value(text);
    mc->notify_input_changed(text);
    driver.present();
}

std::vector<SkillsModal::Entry> sample_skills() {
    SkillsModal::Entry a;
    a.name = "hallo";
    a.description = "Greet and bootstrap session";
    a.scope = "project";
    a.body_tokens = 180;
    a.path = "/proj/.taiji/skills/hallo/SKILL.md";
    a.body = "Say servus and summarize workspace state.";
    a.required_tools = {"read_file"};
    a.bundled_files = {"helper.sh"};
    a.default_decision = "strict-dev";
    a.pinned = true;
    a.shadowed = {{"user", "/home/u/.config/taiji/skills/hallo/SKILL.md"}};

    SkillsModal::Entry b;
    b.name = "commit-msg";
    b.description = "Draft conventional commit message";
    b.scope = "user";
    b.body_tokens = 140;
    b.path = "/home/u/.config/taiji/skills/commit-msg/SKILL.md";
    b.body = "Use conventional commits.";

    SkillsModal::Entry c;
    c.name = "go-audit";
    c.description = "Race, cover, and lint checks";
    c.scope = "global";
    c.body_tokens = 260;
    c.path = "/opt/taiji/global/skills/go-audit/SKILL.md";
    c.body = "Run go test -race.";
    c.warnings = {"minor warning"};
    return {a, b, c};
}

} // namespace

TAIJI_TUI_TEST(skills_slash_picker_two_stage_divider_and_direct_jump) {
    auto composer = taiji::ui::test_scenes::make_message_composer();
    MessageComposer* mc = composer.get();
    mc->set_host_context([]() {
        MessageComposerHostContext ctx;
        ctx.skill_entries = {
            {"hallo", "Greet and bootstrap session", "project", false},
            {"commit-msg", "Draft conventional commit message", "user", false},
            {"go-audit", "Race, cover, and lint checks", "global", false},
        };
        return ctx;
    });
    std::string submitted;
    mc->set_on_submit([&](const std::string& text) { submitted = text; });
    auto bar = std::make_unique<ChatInputBar>();
    bar->set_composer(std::move(composer));
    tuinator::testing::AppDriver driver({90, 24}, std::move(bar));
    driver.present();

    // Bare `/` stays strictly top-level (no individual skills).
    set_prompt(driver, mc, "/");
    std::string snap = driver.snapshot_text();
    TAIJI_TUI_CHECK(snap.find("1/10") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("go-audit") == std::string::npos);

    // `/s` matches command prefix only (/skills, /settings).
    set_prompt(driver, mc, "/s");
    snap = driver.snapshot_text();
    TAIJI_TUI_CHECK(snap.find("1/2") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("go-audit") == std::string::npos);

    // Tab on `/skills` opens Stage 2 `/skills ›` with divider + management actions.
    TAIJI_TUI_CHECK(mc->route_slash_picker_key(key_code(tuinator::Key::Tab)));
    driver.present();
    auto* input = dynamic_cast<tuinator::TextInput*>(
        tuinator::testing::find_by_selector(driver.root(), taiji::ui::test_id::kComposerPromptInput));
    TAIJI_TUI_CHECK(input != nullptr && input->value() == "/skills ");
    snap = driver.snapshot_text();
    TAIJI_TUI_CHECK(snap.find("/skills ›") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("hallo") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("project") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("reload") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("list") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("action") != std::string::npos);

    // Tab on a Stage 2 skill inserts `/skills hallo ` with trailing space.
    TAIJI_TUI_CHECK(mc->route_slash_picker_key(key_code(tuinator::Key::Tab)));
    TAIJI_TUI_CHECK(!mc->is_slash_picker_open());
    TAIJI_TUI_CHECK(input->value() == "/skills hallo ");

    // Hidden direct-jump: typing `/go-a` surfaces `go-audit` tagged `skill` and expands to `/skills go-audit`.
    set_prompt(driver, mc, "");
    set_prompt(driver, mc, "/go-a");
    snap = driver.snapshot_text();
    TAIJI_TUI_CHECK(snap.find("go-audit") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("skill") != std::string::npos);
    TAIJI_TUI_CHECK(mc->route_slash_picker_key(key_code(tuinator::Key::Tab)));
    TAIJI_TUI_CHECK(input->value() == "/skills go-audit ");
}

TAIJI_TUI_TEST(skills_modal_browser_pin_toggle_info_and_keys) {
    auto root = std::make_unique<SkillsModal>(tuinator::dark_theme());
    SkillsModal* m = root.get();
    std::string invoked;
    std::string inserted;
    std::string pinned_name;
    bool pinned_val = false;
    std::string disabled_name;
    bool disabled_val = false;
    bool reloaded = false;
    m->set_entries(sample_skills(), {});
    m->set_on_invoke([&](const std::string& name) { invoked = name; });
    m->set_on_insert([&](const std::string& name) { inserted = name; });
    m->set_on_pin([&](const std::string& name, bool v) {
        pinned_name = name;
        pinned_val = v;
    });
    m->set_on_toggle_disabled([&](const std::string& name, bool v) {
        disabled_name = name;
        disabled_val = v;
    });
    m->set_on_reload([&]() { reloaded = true; });
    m->open();

    tuinator::testing::AppDriver driver({90, 24}, std::move(root));
    driver.present();

    std::string snap = driver.snapshot_text();
    TAIJI_TUI_CHECK(snap.find("Skills (3 loaded · 1 pinned)") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("hallo") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("~180") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("project") != std::string::npos);

    // Pin toggle on selected (hallo is pinned -> unpin).
    m->handle_event(key_char('p'));
    TAIJI_TUI_CHECK(pinned_name == "hallo" && !pinned_val);

    // Disable toggle on selected.
    m->handle_event(key_char(' '));
    TAIJI_TUI_CHECK(disabled_name == "hallo" && disabled_val);

    // Reload trigger.
    m->handle_event(key_char('r'));
    TAIJI_TUI_CHECK(reloaded);

    // Info view shows body, tools, bundled files, default decision, shadowed entry.
    m->handle_event(key_char('i'));
    driver.step_frame();
    driver.present();
    snap = driver.snapshot_text();
    TAIJI_TUI_CHECK(snap.find("Say servus") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("read_file") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("helper.sh") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("strict-dev") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("shadowed") != std::string::npos || snap.find("Shadowed") != std::string::npos);

    // Esc returns from info to list without closing.
    m->handle_event(key_code(tuinator::Key::Escape));
    TAIJI_TUI_CHECK(m->is_open() && !m->is_info_open());

    // Enter invokes selected skill.
    m->handle_event(key_code(tuinator::Key::Enter));
    TAIJI_TUI_CHECK(invoked == "hallo");
    TAIJI_TUI_CHECK(!m->is_open());

    // Reopen and verify Tab inserts.
    m->open();
    m->handle_event(key_code(tuinator::Key::Tab));
    TAIJI_TUI_CHECK(inserted == "hallo");
}

TAIJI_TUI_TEST(activity_log_skill_manual_and_error_markers) {
    auto log = std::make_unique<ActivityLog>(tuinator::Style{}, tuinator::Style{});
    ActivityLog* al = log.get();
    tuinator::testing::AppDriver driver({80, 20}, std::move(log));

    al->start_tool("invoke_skill", R"({"name":"hallo"})", false, true, "hallo", "", false, "", false, false);
    al->finish_tool("invoke_skill", "## Skill: hallo\n\nHi", "", 10, "hallo", false, "", false);

    al->start_tool("invoke_skill", R"({"name":"manual-sk"})", false, true, "manual-sk", "", false, "", false, true);
    al->finish_tool("invoke_skill", "## Skill: manual-sk\n\nHi", "", 12, "manual-sk", false, "", false);

    al->start_tool("invoke_skill", R"({"name":"bad-sk"})", false, true, "bad-sk", "", false, "", false, true);
    al->finish_tool("invoke_skill", "error: permission deny: invoke_skill bad-sk", "", 5, "bad-sk", false, "", false);

    driver.present();
    const std::string snap = driver.snapshot_text();
    TAIJI_TUI_CHECK(snap.find("Skill · hallo") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("Skill · hallo (manual)") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("Skill · manual-sk (manual)") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("! Skill · bad-sk · denied") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("permission deny") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("invoke_skill") == std::string::npos);
}

TAIJI_TUI_TEST(activity_log_failed_skill_does_not_split_explored_cluster) {
    auto log = std::make_unique<ActivityLog>(tuinator::Style{}, tuinator::Style{});
    ActivityLog* al = log.get();
    al->set_trace_mode(ActivityTraceMode::Clustered);
    tuinator::testing::AppDriver driver({80, 20}, std::move(log));

    al->start_tool("read_file", R"({"path":"a.cpp"})", false, false, "", "");
    al->finish_tool("read_file", "ok", "", 10);
    al->start_tool("invoke_skill", R"({"name":"bad-sk"})", false, true, "bad-sk", "", false, "", false, true);
    al->finish_tool("invoke_skill", "error: permission deny: invoke_skill bad-sk", "", 5, "bad-sk", false, "", false);
    al->start_tool("grep", R"({"pattern":"foo"})", false, false, "", "");
    al->finish_tool("grep", "match", "", 8);

    driver.present();
    const std::string snap = driver.snapshot_text();
    const std::size_t first = snap.find("Explored");
    TAIJI_TUI_CHECK(first != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("Explored", first + 1) == std::string::npos);
}
