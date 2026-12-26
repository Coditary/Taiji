#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/core/application.hpp>
#include <tuinator/core/event.hpp>
#include <tuinator/testing/app_driver.hpp>
#include <tuinator/testing/widget_query.hpp>

#include "chat_app.hpp"
#include "mcp_server_list.hpp"
#include "sidebar_divider.hpp"
#include "sidebar_kv_row.hpp"
#include "sidebar_section_column.hpp"
#include "sidebar_section_list.hpp"
#include "ui_panel_box.hpp"
#include "support/test_harness.hpp"
#include "ui_locale.hpp"
#include "ui_test_ids.hpp"
#include "ui_theme.hpp"

#include <cstdlib>
#include <cstring>
#include <filesystem>
#include <fstream>
#include <unistd.h>

#include <libtaiji.h>

namespace {

SidebarSectionList* section(tuinator::Application& app, const char* id) {
    tuinator::Widget* root = app.root();
    if (root == nullptr) {
        return nullptr;
    }
    return dynamic_cast<SidebarSectionList*>(tuinator::testing::find_by_selector(*root, id));
}

bool divider_between(tuinator::Widget& root, const tuinator::Widget& above, const tuinator::Widget& below) {
    bool found = false;
    root.for_each_descendant([&](tuinator::Widget* widget) {
        if (dynamic_cast<SidebarDivider*>(widget) == nullptr) {
            return;
        }
        const int y = widget->bounds().y;
        if (y > above.bounds().y && y < below.bounds().y) {
            found = true;
        }
    });
    return found;
}

class FullSidebar final : public SidebarPanelVBox {
  public:
    using SidebarPanelVBox::SidebarPanelVBox;
    bool wants_full_screen() const override { return true; }
};

} // namespace

/// A named sidebar block paints its heading on one line and its rows underneath, with a count.
TAIJI_TUI_TEST(sidebar_section_paints_heading_then_rows) {
    auto section = std::make_unique<SidebarSectionList>(tuinator::Theme{});
    section->set_title("SKILLS");
    section->set_count_pattern("SKILLS ({count})");
    section->set_empty_text("none");
    section->set_items({"halle"});

    tuinator::testing::AppDriver driver({28, 4}, std::move(section));
    driver.present();

    const std::string snapshot = driver.snapshot_text();
    const std::size_t split = snapshot.find('\n');
    TAIJI_TUI_CHECK(split != std::string::npos);
    const std::string heading = snapshot.substr(0, split);
    TAIJI_TUI_CHECK(heading.find("SKILLS (1)") != std::string::npos);
    TAIJI_TUI_CHECK(heading.find("halle") == std::string::npos);
    TAIJI_TUI_CHECK(snapshot.find("halle") != std::string::npos);
}

/// Clicking the heading folds the rows away and leaves the item count on that line.
TAIJI_TUI_TEST(sidebar_section_collapses_to_the_item_count) {
    auto section = std::make_unique<SidebarSectionList>(tuinator::Theme{});
    section->set_test_id("sidebar.section");
    section->set_title("SKILLS");
    section->set_count_pattern("SKILLS ({count})");
    section->set_empty_text("none");
    std::vector<std::string> items;
    for (int i = 0; i < 10; ++i) {
        items.push_back("skill-" + std::to_string(i));
    }
    section->set_items(std::move(items));
    SidebarSectionList* list = section.get();
    auto column = std::make_unique<FullSidebar>(tuinator::BoxOptions{.gap = 0, .padding = 0});
    column->add_child(std::move(section));

    tuinator::testing::AppDriver driver({36, 16}, std::move(column));
    driver.present();

    TAIJI_TUI_CHECK(!list->collapsed());
    TAIJI_TUI_CHECK(driver.snapshot_text().find("SKILLS (10)") != std::string::npos);
    TAIJI_TUI_CHECK(driver.snapshot_text().find("skill-0") != std::string::npos);

    const auto click_heading = [&]() {
        tuinator::MouseEvent press;
        press.position = {list->bounds().x + 1, list->bounds().y};
        press.button = tuinator::MouseButton::Left;
        press.action = tuinator::MouseAction::Press;
        press.left_pressed = true;
        driver.app().dispatch_event(press);
        tuinator::MouseEvent release = press;
        release.action = tuinator::MouseAction::Release;
        release.left_pressed = false;
        driver.app().dispatch_event(release);
        driver.present();
    };
    click_heading();

    TAIJI_TUI_CHECK(list->collapsed());
    TAIJI_TUI_CHECK(list->preferred_size().height == 1);
    const std::string folded = driver.snapshot_text();
    const std::size_t split = folded.find('\n');
    TAIJI_TUI_CHECK(split != std::string::npos);
    const std::string line = folded.substr(0, split);
    TAIJI_TUI_CHECK(line.find("SKILLS") != std::string::npos);
    TAIJI_TUI_CHECK(line.find("10") != std::string::npos);
    TAIJI_TUI_CHECK(line.find("(10)") == std::string::npos);
    TAIJI_TUI_CHECK(folded.find("skill-0") == std::string::npos);

    click_heading();
    TAIJI_TUI_CHECK(!list->collapsed());
    TAIJI_TUI_CHECK(driver.snapshot_text().find("skill-0") != std::string::npos);
}

/// An empty section is only its name: no chevron, no zero, and nothing to open.
TAIJI_TUI_TEST(empty_sidebar_section_shows_only_its_name) {
    auto section = std::make_unique<SidebarSectionList>(tuinator::Theme{});
    section->set_title("SKILLS");
    section->set_count_pattern("SKILLS ({count})");
    section->set_empty_text("none");
    SidebarSectionList* list = section.get();
    auto column = std::make_unique<FullSidebar>(tuinator::BoxOptions{.gap = 0, .padding = 0});
    column->add_child(std::move(section));

    tuinator::testing::AppDriver driver({36, 6}, std::move(column));
    driver.present();

    TAIJI_TUI_CHECK(list->preferred_size().height == 1);
    TAIJI_TUI_CHECK(!list->collapsed());
    const std::string open = driver.snapshot_text();
    const std::string line = open.substr(0, open.find('\n'));
    TAIJI_TUI_CHECK(line.find("SKILLS") != std::string::npos);
    TAIJI_TUI_CHECK(line.find("0") == std::string::npos);
    TAIJI_TUI_CHECK(open.find("none") == std::string::npos);

    tuinator::MouseEvent press;
    press.position = {list->bounds().x + 1, list->bounds().y};
    press.button = tuinator::MouseButton::Left;
    press.action = tuinator::MouseAction::Press;
    press.left_pressed = true;
    driver.app().dispatch_event(press);
    tuinator::MouseEvent release = press;
    release.action = tuinator::MouseAction::Release;
    release.left_pressed = false;
    driver.app().dispatch_event(release);
    driver.present();

    TAIJI_TUI_CHECK(!list->collapsed());
    TAIJI_TUI_CHECK(list->preferred_size().height == 1);
    TAIJI_TUI_CHECK(driver.snapshot_text().find("none") == std::string::npos);
}

/// Actor state uses the same heading mark as the other sections and folds to a count.
TAIJI_TUI_TEST(actor_state_heading_has_a_chevron_and_folds_to_a_count) {
    auto row = std::make_unique<SidebarKvRow>(tuinator::Theme{}, "Actor state");
    row->set_collapse_when_empty(true);
    row->set_detail("status: Aufgabe t2 in Arbeit");
    SidebarKvRow* state = row.get();
    auto column = std::make_unique<FullSidebar>(tuinator::BoxOptions{.gap = 0, .padding = 0});
    column->add_child(std::move(row));

    tuinator::testing::AppDriver driver({36, 8}, std::move(column));
    driver.present();

    const std::string open = driver.snapshot_text();
    const std::string heading = open.substr(0, open.find('\n'));
    TAIJI_TUI_CHECK(!state->folded());
    TAIJI_TUI_CHECK(heading.find("Actor state") != std::string::npos);
    TAIJI_TUI_CHECK(open.find("status: Aufgabe t2 in Arbeit") != std::string::npos);

    tuinator::MouseEvent press;
    press.position = {state->bounds().x + 1, state->bounds().y};
    press.button = tuinator::MouseButton::Left;
    press.action = tuinator::MouseAction::Press;
    press.left_pressed = true;
    driver.app().dispatch_event(press);
    tuinator::MouseEvent release = press;
    release.action = tuinator::MouseAction::Release;
    release.left_pressed = false;
    driver.app().dispatch_event(release);
    driver.present();

    const std::string folded = driver.snapshot_text();
    const std::string line = folded.substr(0, folded.find('\n'));
    TAIJI_TUI_CHECK(state->folded());
    TAIJI_TUI_CHECK(line.find("Actor state") != std::string::npos);
    TAIJI_TUI_CHECK(line.find("1") != std::string::npos);
    TAIJI_TUI_CHECK(folded.find("status: Aufgabe t2 in Arbeit") == std::string::npos);
}

/// Skills, decisions, LSP, and agents are separate sections, divided like MCP and todos.
TAIJI_TUI_TEST(sidebar_splits_skills_decisions_lsp_and_agents_into_sections) {
    ui_set_locale("en");
    setenv("TAIJI_SIDEBAR_ORDER_PATH", "taiji-tui/build-test/sidebar-section-order-absent.txt", 1);
    std::remove("taiji-tui/build-test/sidebar-section-order-absent.txt");
    // Startup now resumes the saved chat. Keep this empty screen off the user's
    // projects and off a session that already has decisions.
    const std::filesystem::path home = std::filesystem::temp_directory_path() / "taiji-sidebar-sections";
    const std::filesystem::path xdg = home / "xdg";
    std::filesystem::create_directories(xdg / "taiji");
    {
        std::ofstream out(xdg / "taiji" / "config.yaml");
        out << "ui:\n  locale: en\n  theme: dark\n";
    }
    char* previous_xdg = taiji_getenv(const_cast<char*>("XDG_CONFIG_HOME"));
    char* previous_root = taiji_getenv(const_cast<char*>("TAIJI_ROOT"));
    const std::string xdg_text = xdg.string();
    const std::string home_text = home.string();
    taiji_setenv(const_cast<char*>("XDG_CONFIG_HOME"), const_cast<char*>(xdg_text.c_str()));
    taiji_setenv(const_cast<char*>("TAIJI_ROOT"), nullptr);
    setenv("TAIJI_LOCAL", "1", 1);
    setenv("TAIJI_START_PROJECT", home_text.c_str(), 1);
    struct RestoreEnv {
        char* xdg;
        char* root;
        std::filesystem::path dir;
        std::filesystem::path cwd;
        ~RestoreEnv() {
            taiji_setenv(const_cast<char*>("XDG_CONFIG_HOME"),
                         xdg != nullptr && xdg[0] != '\0' ? xdg : nullptr);
            taiji_setenv(const_cast<char*>("TAIJI_ROOT"), root != nullptr && root[0] != '\0' ? root : nullptr);
            std::free(xdg);
            std::free(root);
            unsetenv("TAIJI_LOCAL");
            unsetenv("TAIJI_START_PROJECT");
            unsetenv("TAIJI_SIDEBAR_ORDER_PATH");
            std::error_code ec;
            std::filesystem::current_path(cwd, ec);
            std::filesystem::remove_all(dir, ec);
        }
    } restore{previous_xdg, previous_root, home, std::filesystem::current_path()};
    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 48}));
    ChatApp chat(app);
    chat.set_root();
    ui_set_locale("en");
    chat.refresh_shell_strings_for_test();
    app.present();

    SidebarSectionList* skills = section(app, taiji::ui::test_id::kSidebarSkills);
    SidebarSectionList* decisions = section(app, taiji::ui::test_id::kSidebarDecisions);
    SidebarSectionList* lsp = section(app, taiji::ui::test_id::kSidebarLsp);
    SidebarSectionList* tools = section(app, taiji::ui::test_id::kSidebarTools);
    SidebarSectionList* agents = section(app, taiji::ui::test_id::kSidebarAgents);
    tuinator::Widget* caps = tuinator::testing::find_by_selector(*app.root(), taiji::ui::test_id::kSidebarCapabilities);
    tuinator::Widget* mcp = tuinator::testing::find_by_selector(*app.root(), taiji::ui::test_id::kSidebarMcp);
    TAIJI_TUI_CHECK(caps != nullptr);
    TAIJI_TUI_CHECK(tools != nullptr);
    TAIJI_TUI_CHECK(mcp != nullptr);
    TAIJI_TUI_CHECK(skills != nullptr);
    TAIJI_TUI_CHECK(decisions != nullptr);
    TAIJI_TUI_CHECK(lsp != nullptr);
    TAIJI_TUI_CHECK(agents != nullptr);
    if (!caps || !tools || !mcp || !skills || !decisions || !lsp || !agents) {
        return;
    }

    TAIJI_TUI_CHECK(tools->heading().rfind("Tools (", 0) == 0);
    TAIJI_TUI_CHECK(tools->items().size() > 10);
    TAIJI_TUI_CHECK(skills->heading().rfind("Skills", 0) == 0);
    for (const std::string& sk : skills->items()) {
        TAIJI_TUI_CHECK(sk.find("Verfügbare Skills") == std::string::npos);
        TAIJI_TUI_CHECK(sk.find("Keine ") == std::string::npos);
        TAIJI_TUI_CHECK(sk.find("Skills werden") == std::string::npos);
    }
    TAIJI_TUI_CHECK(skills->empty_text() == "none");
    TAIJI_TUI_CHECK(decisions->heading() == "Decisions");
    TAIJI_TUI_CHECK(decisions->empty_text() == "none");
    TAIJI_TUI_CHECK(lsp->heading() == "LSP");
    TAIJI_TUI_CHECK(lsp->empty_text() == "inactive");
    TAIJI_TUI_CHECK(agents->heading() == "AGENTS");
    TAIJI_TUI_CHECK(agents->empty_text() == "none");
    TAIJI_TUI_CHECK(agents->items().empty());

    tuinator::Widget* root = app.root();
    TAIJI_TUI_CHECK(root != nullptr);
    TAIJI_TUI_CHECK(divider_between(*root, *caps, *agents));
    tuinator::Widget* actor_state =
        tuinator::testing::find_by_selector(*root, taiji::ui::test_id::kSidebarActorState);
    TAIJI_TUI_CHECK(actor_state != nullptr);
    if (!actor_state) {
        return;
    }
    TAIJI_TUI_CHECK(divider_between(*root, *agents, *actor_state));

    // CAPABILITIES starts collapsed; clicking its heading reveals Tools, MCP, LSP, Skills, Decisions with policy badges.
    auto& memory = dynamic_cast<tuinator::MemoryTerminalBackend&>(app.backend());
    TAIJI_TUI_CHECK(memory.snapshot().find("CAPABILITIES") != std::string::npos);
    TAIJI_TUI_CHECK(memory.snapshot().find("Decisions") == std::string::npos);
    tuinator::MouseEvent press;
    press.position = {caps->bounds().x + 2, caps->bounds().y};
    press.button = tuinator::MouseButton::Left;
    press.action = tuinator::MouseAction::Press;
    press.left_pressed = true;
    app.dispatch_event(press);
    tuinator::MouseEvent release = press;
    release.action = tuinator::MouseAction::Release;
    release.left_pressed = false;
    app.dispatch_event(release);
    app.present();
    const std::string expanded = memory.snapshot();
    TAIJI_TUI_CHECK(expanded.find("Tools") != std::string::npos);
    TAIJI_TUI_CHECK(expanded.find("MCP") != std::string::npos);
    TAIJI_TUI_CHECK(expanded.find("LSP") != std::string::npos);
    TAIJI_TUI_CHECK(expanded.find("Skills") != std::string::npos);
    TAIJI_TUI_CHECK(expanded.find("Decisions") != std::string::npos);
    TAIJI_TUI_CHECK(expanded.find("●") != std::string::npos);
    TAIJI_TUI_CHECK(expanded.find("◐") != std::string::npos);
    TAIJI_TUI_CHECK(expanded.find("ASK") == std::string::npos);
    TAIJI_TUI_CHECK(expanded.find("AUTO") == std::string::npos);

    // MCP, Decisions, Skills, and LSP expand when clicked (even when Click arrives instead of Release).
    if (auto* mcp_widget = dynamic_cast<McpServerList*>(mcp)) {
        mcp_widget->set_servers({"fs", "git"});
        app.present();
        const bool was_collapsed = mcp_widget->collapsed();
        tuinator::MouseEvent click;
        click.position = {mcp_widget->bounds().x + 2, mcp_widget->bounds().y};
        click.button = tuinator::MouseButton::Left;
        click.action = tuinator::MouseAction::Click;
        app.dispatch_event(click);
        app.present();
        TAIJI_TUI_CHECK(mcp_widget->collapsed() != was_collapsed);
    }

    // Expanding a large Tools list stays capped and scrolls with the mouse wheel.
    std::vector<std::string> many_tools;
    for (int i = 0; i < 40; ++i) {
        many_tools.push_back("tool_" + std::to_string(i));
    }
    tools->set_items(many_tools);
    tools->set_max_visible_rows(8);
    tools->set_default_collapsed(false);
    TAIJI_TUI_CHECK(tools->preferred_size().height == 9);
    app.present();
    TAIJI_TUI_CHECK(memory.snapshot().find("tool_0") != std::string::npos);
    TAIJI_TUI_CHECK(memory.snapshot().find("tool_39") == std::string::npos);

    tuinator::MouseEvent wheel;
    wheel.position = {tools->bounds().x + 2, tools->bounds().y + 2};
    wheel.action = tuinator::MouseAction::WheelDown;
    for (int i = 0; i < 20; ++i) {
        app.dispatch_event(wheel);
    }
    app.present();
    TAIJI_TUI_CHECK(memory.snapshot().find("tool_0") == std::string::npos);
    TAIJI_TUI_CHECK(memory.snapshot().find("tool_39") != std::string::npos);

    // Keyboard navigation works without a mouse wheel (Home, Down, j, PageDown, End, Up).
    app.focus_widget(tools);
    tuinator::KeyPress home_key;
    home_key.key = tuinator::Key::Home;
    app.dispatch_event(home_key);
    app.present();
    TAIJI_TUI_CHECK(tools->selected_index() == 0);
    TAIJI_TUI_CHECK(tools->scroll_offset() == 0);
    TAIJI_TUI_CHECK(memory.snapshot().find("tool_0") != std::string::npos);

    tuinator::KeyPress down_key;
    down_key.key = tuinator::Key::Down;
    for (int i = 0; i < 10; ++i) {
        app.dispatch_event(down_key);
    }
    app.present();
    TAIJI_TUI_CHECK(tools->selected_index() == 10);
    TAIJI_TUI_CHECK(tools->scroll_offset() > 0);
    TAIJI_TUI_CHECK(memory.snapshot().find("tool_10") != std::string::npos);

    tuinator::KeyPress j_key;
    j_key.character = 'j';
    j_key.text = "j";
    app.dispatch_event(j_key);
    TAIJI_TUI_CHECK(tools->selected_index() == 11);

    tuinator::KeyPress end_key;
    end_key.key = tuinator::Key::End;
    app.dispatch_event(end_key);
    app.present();
    TAIJI_TUI_CHECK(tools->selected_index() == 39);
    TAIJI_TUI_CHECK(memory.snapshot().find("tool_39") != std::string::npos);

    tuinator::KeyPress up_key;
    up_key.key = tuinator::Key::Up;
    app.dispatch_event(up_key);
    TAIJI_TUI_CHECK(tools->selected_index() == 38);

    // Enter, Shift+Enter, Right/Left, and h/l cycle item permissions via callback.
    int cycle_calls = 0;
    int last_delta = 0;
    int last_idx = -1;
    tools->set_on_item_cycle([&](int idx, int delta) {
        ++cycle_calls;
        last_idx = idx;
        last_delta = delta;
    });

    tuinator::KeyPress enter_key;
    enter_key.key = tuinator::Key::Enter;
    app.dispatch_event(enter_key);
    TAIJI_TUI_CHECK(cycle_calls == 1 && last_idx == 38 && last_delta == 1);

    tuinator::KeyPress shift_enter;
    shift_enter.key = tuinator::Key::Enter;
    shift_enter.shift = true;
    app.dispatch_event(shift_enter);
    TAIJI_TUI_CHECK(cycle_calls == 2 && last_idx == 38 && last_delta == -1);

    tuinator::KeyPress right_key;
    right_key.key = tuinator::Key::Right;
    app.dispatch_event(right_key);
    TAIJI_TUI_CHECK(cycle_calls == 3 && last_delta == 1);

    tuinator::KeyPress left_key;
    left_key.key = tuinator::Key::Left;
    app.dispatch_event(left_key);
    TAIJI_TUI_CHECK(cycle_calls == 4 && last_delta == -1);

    tuinator::KeyPress l_key;
    l_key.character = 'l';
    l_key.text = "l";
    app.dispatch_event(l_key);
    TAIJI_TUI_CHECK(cycle_calls == 5 && last_delta == 1);

    tuinator::KeyPress h_key;
    h_key.character = 'h';
    h_key.text = "h";
    app.dispatch_event(h_key);
    TAIJI_TUI_CHECK(cycle_calls == 6 && last_delta == -1);

    chat.apply_switched_session_settings_for_test(
        R"({"template_display_name":"Laya","council_actors":["Taiji","Laya"]})");
    TAIJI_TUI_CHECK(agents->heading() == "AGENTS (2)");
    TAIJI_TUI_CHECK(agents->items().size() == 2);
    TAIJI_TUI_CHECK(agents->items()[0] == "Laya");
    TAIJI_TUI_CHECK(agents->items()[1] == "Taiji");
}

struct SectionColumnFixture {
    SidebarSectionColumn* column = nullptr;
    SidebarSectionList* skills = nullptr;
    SidebarSectionList* decisions = nullptr;
    SidebarSectionList* todos = nullptr;
};

SectionColumnFixture build_section_column(std::unique_ptr<tuinator::Widget>& root, const std::string& order_path) {
    auto skills = std::make_unique<SidebarSectionList>(tuinator::Theme{});
    skills->set_test_id("sidebar.skills");
    skills->set_title("SKILLS");
    skills->set_count_pattern("SKILLS ({count})");
    skills->set_items({"one", "two"});
    auto decisions = std::make_unique<SidebarSectionList>(tuinator::Theme{});
    decisions->set_test_id("sidebar.decisions");
    decisions->set_title("DECISIONS");
    decisions->set_count_pattern("DECISIONS ({count})");
    auto todos = std::make_unique<SidebarSectionList>(tuinator::Theme{});
    todos->set_test_id("sidebar.todos");
    todos->set_title("TODOS");
    todos->set_count_pattern("TODOS ({count})");
    todos->set_items({"task"});

    SectionColumnFixture fixture;
    fixture.skills = skills.get();
    fixture.decisions = decisions.get();
    fixture.todos = todos.get();

    auto column = std::make_unique<SidebarSectionColumn>(tuinator::Theme{});
    column->set_flex(1);
    fixture.column = column.get();
    column->add_section("skills", std::move(skills));
    column->add_section("decisions", std::move(decisions));
    column->add_section("todos", std::move(todos));
    if (!order_path.empty()) {
        column->set_order_path(order_path);
    }

    auto page = std::make_unique<FullSidebar>(tuinator::BoxOptions{.gap = 0, .padding = 0});
    page->add_child(std::move(column));
    root = std::move(page);
    return fixture;
}

void drag_pointer(tuinator::testing::AppDriver& driver, tuinator::Point from, tuinator::Point to) {
    tuinator::MouseEvent press;
    press.position = from;
    press.button = tuinator::MouseButton::Left;
    press.action = tuinator::MouseAction::Press;
    press.left_pressed = true;
    driver.app().dispatch_event(press);

    tuinator::MouseEvent move = press;
    move.position = to;
    move.action = tuinator::MouseAction::Move;
    move.left_pressed = true;
    driver.app().dispatch_event(move);

    tuinator::MouseEvent release = move;
    release.action = tuinator::MouseAction::Release;
    release.left_pressed = false;
    driver.app().dispatch_event(release);
    driver.present();
}

tuinator::Point heading_point(const tuinator::Widget& widget) {
    return {widget.bounds().x + 1, widget.bounds().y};
}

/// Dragging one section heading onto another moves that section to the drop position.
TAIJI_TUI_TEST(sidebar_sections_reorder_when_a_heading_is_dragged) {
    std::unique_ptr<tuinator::Widget> root;
    const SectionColumnFixture fixture = build_section_column(root, "");
    tuinator::testing::AppDriver driver({40, 16}, std::move(root));
    driver.present();

    TAIJI_TUI_CHECK(fixture.skills->bounds().y < fixture.decisions->bounds().y);
    drag_pointer(driver, heading_point(*fixture.decisions), heading_point(*fixture.skills));

    TAIJI_TUI_CHECK(fixture.decisions->bounds().y < fixture.skills->bounds().y);
    TAIJI_TUI_CHECK(fixture.skills->bounds().y < fixture.todos->bounds().y);
    TAIJI_TUI_CHECK(fixture.column->order().size() == 3);
    TAIJI_TUI_CHECK(fixture.column->order()[0] == "decisions");
    TAIJI_TUI_CHECK(fixture.column->order()[1] == "skills");
    TAIJI_TUI_CHECK(fixture.column->order()[2] == "todos");
}

/// Dragging the first section onto the last one lands it at the bottom and leaves it open.
TAIJI_TUI_TEST(sidebar_sections_move_to_the_bottom_without_folding) {
    std::unique_ptr<tuinator::Widget> root;
    const SectionColumnFixture fixture = build_section_column(root, "");
    tuinator::testing::AppDriver driver({40, 16}, std::move(root));
    driver.present();

    drag_pointer(driver, heading_point(*fixture.skills), heading_point(*fixture.todos));

    TAIJI_TUI_CHECK(fixture.decisions->bounds().y < fixture.todos->bounds().y);
    TAIJI_TUI_CHECK(fixture.todos->bounds().y < fixture.skills->bounds().y);
    TAIJI_TUI_CHECK(!fixture.skills->collapsed());
    TAIJI_TUI_CHECK(fixture.column->order()[0] == "decisions");
    TAIJI_TUI_CHECK(fixture.column->order()[1] == "todos");
    TAIJI_TUI_CHECK(fixture.column->order()[2] == "skills");
}

/// A click on the heading still folds the section and leaves the order alone.
TAIJI_TUI_TEST(sidebar_section_click_still_folds_inside_the_column) {
    std::unique_ptr<tuinator::Widget> root;
    const SectionColumnFixture fixture = build_section_column(root, "");
    tuinator::testing::AppDriver driver({40, 16}, std::move(root));
    driver.present();

    const tuinator::Point heading = heading_point(*fixture.skills);
    tuinator::MouseEvent press;
    press.position = heading;
    press.button = tuinator::MouseButton::Left;
    press.action = tuinator::MouseAction::Press;
    press.left_pressed = true;
    driver.app().dispatch_event(press);
    tuinator::MouseEvent release = press;
    release.action = tuinator::MouseAction::Release;
    release.left_pressed = false;
    driver.app().dispatch_event(release);
    driver.present();

    TAIJI_TUI_CHECK(fixture.skills->collapsed());
    TAIJI_TUI_CHECK(fixture.skills->bounds().y < fixture.decisions->bounds().y);
    TAIJI_TUI_CHECK(fixture.column->order()[0] == "skills");
}

/// Pressing a row under the heading, or the divider, does not reorder the sections.
TAIJI_TUI_TEST(sidebar_sections_ignore_drags_that_do_not_start_on_a_heading) {
    std::unique_ptr<tuinator::Widget> root;
    const SectionColumnFixture fixture = build_section_column(root, "");
    tuinator::testing::AppDriver driver({40, 16}, std::move(root));
    driver.present();

    const tuinator::Point item{fixture.skills->bounds().x + 1, fixture.skills->bounds().y + 1};
    drag_pointer(driver, item, heading_point(*fixture.todos));
    TAIJI_TUI_CHECK(fixture.column->order()[0] == "skills");
    TAIJI_TUI_CHECK(fixture.column->order()[1] == "decisions");
    TAIJI_TUI_CHECK(fixture.column->order()[2] == "todos");

    const int divider_y = fixture.skills->bounds().y + fixture.skills->bounds().height;
    drag_pointer(driver, {fixture.skills->bounds().x + 1, divider_y}, heading_point(*fixture.todos));
    TAIJI_TUI_CHECK(fixture.column->order()[0] == "skills");
    TAIJI_TUI_CHECK(fixture.skills->bounds().y < fixture.decisions->bounds().y);
}

/// A saved order is restored the next time the column is built, and a missing file keeps the default.
TAIJI_TUI_TEST(sidebar_section_order_is_restored_from_its_file) {
    const std::string path = "taiji-tui/build-test/sidebar-section-order-test.txt";
    std::remove(path.c_str());

    std::unique_ptr<tuinator::Widget> first_root;
    const SectionColumnFixture first = build_section_column(first_root, path);
    tuinator::testing::AppDriver driver({40, 16}, std::move(first_root));
    driver.present();
    drag_pointer(driver, heading_point(*first.decisions), heading_point(*first.skills));
    TAIJI_TUI_CHECK(first.column->order()[0] == "decisions");

    std::unique_ptr<tuinator::Widget> restored_root;
    const SectionColumnFixture restored = build_section_column(restored_root, path);
    tuinator::testing::AppDriver restored_driver({40, 16}, std::move(restored_root));
    restored_driver.present();
    TAIJI_TUI_CHECK(restored.column->order()[0] == "decisions");
    TAIJI_TUI_CHECK(restored.column->order()[1] == "skills");
    TAIJI_TUI_CHECK(restored.column->order()[2] == "todos");
    TAIJI_TUI_CHECK(restored.decisions->bounds().y < restored.skills->bounds().y);

    std::remove(path.c_str());
    std::unique_ptr<tuinator::Widget> fresh_root;
    const SectionColumnFixture fresh = build_section_column(fresh_root, path);
    TAIJI_TUI_CHECK(fresh.column->order()[0] == "skills");
    TAIJI_TUI_CHECK(fresh.column->order()[1] == "decisions");
    TAIJI_TUI_CHECK(fresh.column->order()[2] == "todos");
}

TAIJI_TUI_TEST(capabilities_shows_project_repos_and_permissions) {
    char* previous_xdg = taiji_getenv(const_cast<char*>("XDG_CONFIG_HOME"));
    char* previous_data = taiji_getenv(const_cast<char*>("XDG_DATA_HOME"));
    char* previous_home = taiji_getenv(const_cast<char*>("HOME"));
    char* previous_root = taiji_getenv(const_cast<char*>("TAIJI_ROOT"));
    const auto dir = std::filesystem::temp_directory_path() /
                     ("taiji-cap-repos-" + std::to_string(static_cast<long long>(::getpid())));
    std::error_code ec;
    std::filesystem::remove_all(dir, ec);
    const auto home = dir / "home";
    std::filesystem::create_directories(home / ".config");
    std::filesystem::create_directories(home / ".local" / "share");
    const std::string home_text = home.string();
    const std::string xdg_text = (home / ".config").string();
    const std::string data_text = (home / ".local" / "share").string();
    taiji_setenv(const_cast<char*>("HOME"), const_cast<char*>(home_text.c_str()));
    taiji_setenv(const_cast<char*>("XDG_CONFIG_HOME"), const_cast<char*>(xdg_text.c_str()));
    taiji_setenv(const_cast<char*>("XDG_DATA_HOME"), const_cast<char*>(data_text.c_str()));
    taiji_setenv(const_cast<char*>("TAIJI_ROOT"), nullptr);
    setenv("TAIJI_LOCAL", "1", 1);
    setenv("TAIJI_START_PROJECT", dir.c_str(), 1);
    setenv("TAIJI_SIDEBAR_ORDER_PATH", (dir / "sidebar-order.txt").c_str(), 1);
    struct RestoreEnv {
        char* xdg;
        char* data;
        char* home;
        char* root;
        std::filesystem::path dir;
        std::filesystem::path cwd;
        ~RestoreEnv() {
            taiji_setenv(const_cast<char*>("XDG_CONFIG_HOME"),
                         xdg != nullptr && xdg[0] != '\0' ? xdg : nullptr);
            taiji_setenv(const_cast<char*>("XDG_DATA_HOME"),
                         data != nullptr && data[0] != '\0' ? data : nullptr);
            taiji_setenv(const_cast<char*>("HOME"),
                         home != nullptr && home[0] != '\0' ? home : nullptr);
            taiji_setenv(const_cast<char*>("TAIJI_ROOT"),
                         root != nullptr && root[0] != '\0' ? root : nullptr);
            std::free(xdg);
            std::free(data);
            std::free(home);
            std::free(root);
            unsetenv("TAIJI_LOCAL");
            unsetenv("TAIJI_START_PROJECT");
            unsetenv("TAIJI_SIDEBAR_ORDER_PATH");
            std::error_code e;
            std::filesystem::current_path(cwd, e);
            std::filesystem::remove_all(dir, e);
        }
    } restore{previous_xdg, previous_data, previous_home, previous_root, dir, std::filesystem::current_path()};

    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 48}));
    ChatApp chat(app);
    chat.set_root();
    ui_set_locale("en");
    chat.refresh_shell_strings_for_test();
    app.present();

    SidebarSectionList* repos = section(app, taiji::ui::test_id::kSidebarRepos);
    tuinator::Widget* caps = tuinator::testing::find_by_selector(*app.root(), taiji::ui::test_id::kSidebarCapabilities);
    TAIJI_TUI_CHECK(repos != nullptr);
    TAIJI_TUI_CHECK(caps != nullptr);
    if (!repos || !caps) {
        return;
    }

    // Without repos, the Repos subsection stays hidden.
    TAIJI_TUI_CHECK(repos->items().empty());

    // Populate a project with Read+Edit (blocked by Tools), Read-Only, Full/Shell, Disabled, and Missing repos.
    const std::string settings_json = R"({
        "repos": [
            {"name": "backend", "path": "/tmp/backend", "description": "Core API", "preset": "read_edit", "enabled": true, "exists": true},
            {"name": "docs", "path": "/tmp/docs", "preset": "read_only", "enabled": true, "exists": true},
            {"name": "ops", "path": "/tmp/ops", "preset": "full", "enabled": true, "exists": true},
            {"name": "lynx", "path": "/tmp/lynx", "preset": "read_edit", "enabled": false, "exists": true},
            {"name": "broken-repo", "path": "/tmp/missing", "preset": "read_edit", "enabled": true, "exists": false}
        ],
        "builtin_tools_deny": ["write_file"]
    })";
    chat.apply_repos_sidebar_from_settings_json_for_test(settings_json);

    // Expand CAPABILITIES.
    tuinator::MouseEvent press;
    press.position = {caps->bounds().x + 2, caps->bounds().y};
    press.button = tuinator::MouseButton::Left;
    press.action = tuinator::MouseAction::Press;
    press.left_pressed = true;
    app.dispatch_event(press);
    tuinator::MouseEvent release = press;
    release.action = tuinator::MouseAction::Release;
    release.left_pressed = false;
    app.dispatch_event(release);
    app.present();

    // Repos is expanded by default so opening CAPABILITIES immediately shows repos & permissions.
    TAIJI_TUI_CHECK(!repos->collapsed());

    auto& memory = dynamic_cast<tuinator::MemoryTerminalBackend&>(app.backend());
    const std::string snap = memory.snapshot();
    TAIJI_TUI_CHECK(repos->items().size() == 5);
    TAIJI_TUI_CHECK(repos->active_count() == 4);
    TAIJI_TUI_CHECK(repos->heading() == "Repos (4/5)");
    TAIJI_TUI_CHECK(snap.find("Repos (4/5)") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("backend") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("docs") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("ops") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("lynx") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("broken-repo") != std::string::npos);
    // Compact fixed-width badges instead of verbose Read-Only / Read+Edit / Full/Shell labels.
    TAIJI_TUI_CHECK(snap.find("Read-Only") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("Read+Edit") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("RO") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("RW") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("SH") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("!") != std::string::npos);
    // backend (read_edit) and ops (full) are both blocked while write_file is denied in Tools -> warn status kind.
    TAIJI_TUI_CHECK(repos->rich_items()[0].status_kind == "warn");
    TAIJI_TUI_CHECK(repos->rich_items()[0].badge_text == "RW");
    TAIJI_TUI_CHECK(repos->rich_items()[1].badge_text == "RO");
    TAIJI_TUI_CHECK(repos->rich_items()[1].status_kind == "ok");
    TAIJI_TUI_CHECK(repos->rich_items()[2].badge_text == "SH");
    TAIJI_TUI_CHECK(repos->rich_items()[2].status_kind == "warn");
    // Disabled repo is dimmed with hollow ○ idle dot (not warning yellow).
    TAIJI_TUI_CHECK(repos->rich_items()[3].dimmed);
    TAIJI_TUI_CHECK(repos->rich_items()[3].status_text == "○");
    TAIJI_TUI_CHECK(repos->rich_items()[3].status_kind == "idle");
    // Missing repo shows red ! badge and red ● dot.
    TAIJI_TUI_CHECK(repos->rich_items()[4].badge_text == "!");
    TAIJI_TUI_CHECK(repos->rich_items()[4].badge_kind == "deny");
    TAIJI_TUI_CHECK(repos->rich_items()[4].status_text == "●");
    TAIJI_TUI_CHECK(repos->rich_items()[4].status_kind == "deny");
    // Rollup header dot is partial/warn (◐) because one is off and one is missing/warn.
    TAIJI_TUI_CHECK(repos->header_badge() == "◐");
    TAIJI_TUI_CHECK(repos->header_badge_kind() == "warn");

    // Verify no leading bullet dot on repo rows and check theme-aware painted colors on dark + nord.
    auto check_theme_colors = [&](const char* theme_id) {
        ui_apply_stylesheet(app, theme_id);
        app.present();
        const auto& cells = memory.cells();
        const tuinator::Rgb expected_ok = ui_status_ok();
        const tuinator::Rgb expected_warn = ui_status_warn();
        const tuinator::Rgb expected_idle = ui_status_idle();
        const tuinator::Rgb expected_danger = ui_danger();
        bool found_header_warn = false;
        bool found_disabled_idle_dot = false;
        bool found_disabled_dim_label = false;
        bool found_missing_red_bang = false;
        bool found_ok_dot = false;
        for (int y = 0; y < static_cast<int>(cells.size()); ++y) {
            std::string line;
            for (const auto& cell : cells[static_cast<std::size_t>(y)]) {
                line += cell.glyph;
            }
            if (line.find("Repos (4/5)") != std::string::npos) {
                for (const auto& cell : cells[static_cast<std::size_t>(y)]) {
                    if (cell.glyph == "◐" && cell.style.foreground_rgb.has_value()) {
                        const auto& fg = *cell.style.foreground_rgb;
                        if (fg.r == expected_warn.r && fg.g == expected_warn.g && fg.b == expected_warn.b) {
                            found_header_warn = true;
                        }
                    }
                }
            }
            if (line.find("docs") != std::string::npos) {
                // No leading bullet dot before "docs".
                const std::size_t docs_pos = line.find("docs");
                const std::string before = line.substr(0, docs_pos);
                TAIJI_TUI_CHECK(before.find("●") == std::string::npos);
                for (const auto& cell : cells[static_cast<std::size_t>(y)]) {
                    if (cell.glyph == "●" && cell.style.foreground_rgb.has_value()) {
                        const auto& fg = *cell.style.foreground_rgb;
                        if (fg.r == expected_ok.r && fg.g == expected_ok.g && fg.b == expected_ok.b) {
                            found_ok_dot = true;
                        }
                    }
                }
            }
            if (line.find("lynx") != std::string::npos) {
                for (const auto& cell : cells[static_cast<std::size_t>(y)]) {
                    if (cell.glyph == "○" && cell.style.foreground_rgb.has_value()) {
                        const auto& fg = *cell.style.foreground_rgb;
                        if (fg.r == expected_idle.r && fg.g == expected_idle.g && fg.b == expected_idle.b) {
                            found_disabled_idle_dot = true;
                        }
                    }
                    if (cell.glyph == "l" && cell.style.foreground_rgb.has_value()) {
                        const auto& fg = *cell.style.foreground_rgb;
                        if (fg.r == expected_idle.r && fg.g == expected_idle.g && fg.b == expected_idle.b) {
                            found_disabled_dim_label = true;
                        }
                    }
                }
            }
            if (line.find("broken-repo") != std::string::npos) {
                for (const auto& cell : cells[static_cast<std::size_t>(y)]) {
                    if (cell.glyph == "!" && cell.style.foreground_rgb.has_value()) {
                        const auto& fg = *cell.style.foreground_rgb;
                        if (fg.r == expected_danger.r && fg.g == expected_danger.g && fg.b == expected_danger.b) {
                            found_missing_red_bang = true;
                        }
                    }
                }
            }
        }
        TAIJI_TUI_CHECK(found_header_warn);
        TAIJI_TUI_CHECK(found_ok_dot);
        TAIJI_TUI_CHECK(found_disabled_idle_dot);
        TAIJI_TUI_CHECK(found_disabled_dim_label);
        TAIJI_TUI_CHECK(found_missing_red_bang);
    };
    check_theme_colors("dark");
    check_theme_colors("nord");
    ui_apply_stylesheet(app, "dark");

    // All enabled & valid -> Repos (3/3) with green ● rollup dot and RO/RW/SH badges all ok.
    chat.apply_repos_sidebar_from_settings_json_for_test(R"({
        "repos": [
            {"name": "api", "path": "/tmp/api", "preset": "read_edit", "enabled": true, "exists": true},
            {"name": "web", "path": "/tmp/web", "preset": "read_only", "enabled": true, "exists": true},
            {"name": "cli", "path": "/tmp/cli", "preset": "full", "enabled": true, "exists": true}
        ]
    })");
    TAIJI_TUI_CHECK(repos->heading() == "Repos (3/3)");
    TAIJI_TUI_CHECK(repos->active_count() == 3);
    TAIJI_TUI_CHECK(repos->header_badge() == "●");
    TAIJI_TUI_CHECK(repos->header_badge_kind() == "ok");
    TAIJI_TUI_CHECK(repos->rich_items()[2].badge_text == "SH");
    TAIJI_TUI_CHECK(repos->rich_items()[2].status_kind == "ok");

    // 0 enabled -> Repos (0/2) with dim gray ○ rollup dot.
    chat.apply_repos_sidebar_from_settings_json_for_test(R"({
        "repos": [
            {"name": "api", "path": "/tmp/api", "preset": "read_edit", "enabled": false, "exists": true},
            {"name": "web", "path": "/tmp/web", "preset": "read_only", "enabled": false, "exists": true}
        ]
    })");
    TAIJI_TUI_CHECK(repos->heading() == "Repos (0/2)");
    TAIJI_TUI_CHECK(repos->active_count() == 0);
    TAIJI_TUI_CHECK(repos->header_badge() == "○");
    TAIJI_TUI_CHECK(repos->header_badge_kind() == "idle");
}

TAIJI_TUI_TEST(sidebar_repos_quick_interactions_and_tool_pruning) {
    auto previous_xdg = std::getenv("XDG_CONFIG_HOME") ? strdup(std::getenv("XDG_CONFIG_HOME")) : nullptr;
    auto previous_data = std::getenv("XDG_DATA_HOME") ? strdup(std::getenv("XDG_DATA_HOME")) : nullptr;
    auto previous_home = std::getenv("HOME") ? strdup(std::getenv("HOME")) : nullptr;
    auto previous_root = std::getenv("TAIJI_ROOT") ? strdup(std::getenv("TAIJI_ROOT")) : nullptr;
    const auto dir = std::filesystem::temp_directory_path() /
                     ("taiji-repos-interact-" + std::to_string(static_cast<long long>(::getpid())));
    std::error_code ec;
    std::filesystem::remove_all(dir, ec);
    std::filesystem::create_directories(dir / "config");
    std::filesystem::create_directories(dir / "data");
    std::filesystem::create_directories(dir / "home");
    std::filesystem::create_directories(dir / "project");
    taiji_setenv(const_cast<char*>("XDG_CONFIG_HOME"), const_cast<char*>((dir / "config").c_str()));
    taiji_setenv(const_cast<char*>("XDG_DATA_HOME"), const_cast<char*>((dir / "data").c_str()));
    taiji_setenv(const_cast<char*>("HOME"), const_cast<char*>((dir / "home").c_str()));
    taiji_setenv(const_cast<char*>("TAIJI_ROOT"), const_cast<char*>((dir / "project").c_str()));
    setenv("TAIJI_LOCAL", "1", 1);
    setenv("TAIJI_START_PROJECT", (dir / "project").c_str(), 1);
    setenv("TAIJI_SIDEBAR_ORDER_PATH", (dir / "config" / "sidebar_order.json").c_str(), 1);
    struct RestoreEnv {
        char* xdg;
        char* data;
        char* home;
        char* root;
        std::filesystem::path dir;
        std::filesystem::path cwd;
        ~RestoreEnv() {
            taiji_setenv(const_cast<char*>("XDG_CONFIG_HOME"), xdg && xdg[0] ? xdg : nullptr);
            taiji_setenv(const_cast<char*>("XDG_DATA_HOME"), data && data[0] ? data : nullptr);
            taiji_setenv(const_cast<char*>("HOME"), home && home[0] ? home : nullptr);
            taiji_setenv(const_cast<char*>("TAIJI_ROOT"), root && root[0] ? root : nullptr);
            std::free(xdg);
            std::free(data);
            std::free(home);
            std::free(root);
            unsetenv("TAIJI_LOCAL");
            unsetenv("TAIJI_START_PROJECT");
            unsetenv("TAIJI_SIDEBAR_ORDER_PATH");
            std::error_code e;
            std::filesystem::current_path(cwd, e);
            std::filesystem::remove_all(dir, e);
        }
    } restore{previous_xdg, previous_data, previous_home, previous_root, dir, std::filesystem::current_path()};

    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 48}));
    ChatApp chat(app);
    chat.set_root();
    ui_set_locale("en");
    chat.refresh_shell_strings_for_test();

    SidebarSectionList* repos = section(app, taiji::ui::test_id::kSidebarRepos);
    SidebarSectionList* tools = section(app, taiji::ui::test_id::kSidebarTools);
    tuinator::Widget* caps = tuinator::testing::find_by_selector(*app.root(), taiji::ui::test_id::kSidebarCapabilities);
    TAIJI_TUI_CHECK(repos != nullptr && tools != nullptr && caps != nullptr);
    if (!repos || !tools || !caps) {
        return;
    }

    // Seed available tools and one Full/Shell repo.
    chat.apply_tools_sidebar_data_for_test({"read_file", "write_file", "edit_file", "shell", "run_tests", "memory_recall"});
    chat.apply_repos_sidebar_from_settings_json_for_test(R"({
        "repos": [
            {"name": "app", "path": "/tmp/app", "description": "Main desktop app", "preset": "full", "enabled": true, "exists": true}
        ]
    })");
    // Full/Shell keeps read, edit, shell, and non-repo tools.
    TAIJI_TUI_CHECK(tools->items().size() == 6);
    TAIJI_TUI_CHECK(repos->heading() == "Repos (1/1)");

    // Expand CAPABILITIES and focus repos.
    app.present();
    tuinator::MouseEvent click;
    click.position = {caps->bounds().x + 2, caps->bounds().y};
    click.button = tuinator::MouseButton::Left;
    click.action = tuinator::MouseAction::Click;
    app.dispatch_event(click);
    app.present();
    repos->set_selected_index(0);
    app.focus_widget(repos);

    // Enter expands the muted 1-2 line sub-block with path + description.
    tuinator::KeyPress enter;
    enter.key = tuinator::Key::Enter;
    TAIJI_TUI_CHECK(repos->handle_event(enter));
    app.present();
    auto& memory = dynamic_cast<tuinator::MemoryTerminalBackend&>(app.backend());
    const std::string expanded_snap = memory.snapshot();
    TAIJI_TUI_CHECK(expanded_snap.find("/tmp/app") != std::string::npos);
    TAIJI_TUI_CHECK(expanded_snap.find("Main desktop app") != std::string::npos);

    // Left cycles Full (SH) -> Read+Edit (RW), pruning shell & run_tests from active Tools list!
    tuinator::KeyPress left;
    left.key = tuinator::Key::Left;
    TAIJI_TUI_CHECK(repos->handle_event(left));
    TAIJI_TUI_CHECK(repos->rich_items()[0].badge_text == "RW");
    TAIJI_TUI_CHECK(tools->items().size() == 4); // read_file, write_file, edit_file, memory_recall

    // Left again cycles RW -> RO, pruning write_file & edit_file as well!
    TAIJI_TUI_CHECK(repos->handle_event(left));
    TAIJI_TUI_CHECK(repos->rich_items()[0].badge_text == "RO");
    TAIJI_TUI_CHECK(tools->items().size() == 2); // read_file, memory_recall

    // Space toggles repo Off -> Repos (0/1), dim ○ dot, prunes read_file too (only non-repo memory_recall remains).
    tuinator::KeyPress space;
    space.character = ' ';
    TAIJI_TUI_CHECK(repos->handle_event(space));
    TAIJI_TUI_CHECK(repos->heading() == "Repos (0/1)");
    TAIJI_TUI_CHECK(repos->rich_items()[0].dimmed);
    TAIJI_TUI_CHECK(repos->rich_items()[0].status_text == "○");
    TAIJI_TUI_CHECK(tools->items().size() == 1); // memory_recall only
    TAIJI_TUI_CHECK(repos->active_count() == 0);
}

TAIJI_TUI_TEST(capabilities_shows_active_over_total_when_tools_pruned) {
    const auto dir = std::filesystem::temp_directory_path() /
                     ("taiji-caps-ratio-" + std::to_string(static_cast<long long>(::getpid())));
    std::error_code ec;
    std::filesystem::remove_all(dir, ec);
    std::filesystem::create_directories(dir / "cfg");
    std::filesystem::create_directories(dir / "data");
    std::filesystem::create_directories(dir / "home");
    std::filesystem::create_directories(dir / "proj");
    char* prev_xdg = std::getenv("XDG_CONFIG_HOME") ? strdup(std::getenv("XDG_CONFIG_HOME")) : nullptr;
    char* prev_data = std::getenv("XDG_DATA_HOME") ? strdup(std::getenv("XDG_DATA_HOME")) : nullptr;
    char* prev_home = std::getenv("HOME") ? strdup(std::getenv("HOME")) : nullptr;
    char* prev_root = std::getenv("TAIJI_ROOT") ? strdup(std::getenv("TAIJI_ROOT")) : nullptr;
    taiji_setenv(const_cast<char*>("XDG_CONFIG_HOME"), const_cast<char*>((dir / "cfg").c_str()));
    taiji_setenv(const_cast<char*>("XDG_DATA_HOME"), const_cast<char*>((dir / "data").c_str()));
    taiji_setenv(const_cast<char*>("HOME"), const_cast<char*>((dir / "home").c_str()));
    taiji_setenv(const_cast<char*>("TAIJI_ROOT"), const_cast<char*>((dir / "proj").c_str()));
    struct RestoreEnv {
        char* xdg;
        char* data;
        char* home;
        char* root;
        std::filesystem::path dir;
        ~RestoreEnv() {
            taiji_setenv(const_cast<char*>("XDG_CONFIG_HOME"), xdg && xdg[0] ? xdg : nullptr);
            taiji_setenv(const_cast<char*>("XDG_DATA_HOME"), data && data[0] ? data : nullptr);
            taiji_setenv(const_cast<char*>("HOME"), home && home[0] ? home : nullptr);
            taiji_setenv(const_cast<char*>("TAIJI_ROOT"), root && root[0] ? root : nullptr);
            std::free(xdg);
            std::free(data);
            std::free(home);
            std::free(root);
            std::error_code e;
            std::filesystem::remove_all(dir, e);
        }
    } restore{prev_xdg, prev_data, prev_home, prev_root, dir};

    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 48}));
    ChatApp chat(app);
    chat.set_root();
    ui_set_locale("en");
    chat.refresh_shell_strings_for_test();

    chat.apply_repos_sidebar_from_settings_json_for_test(
        R"({"repos":[{"name":"docs","path":"/tmp/docs","preset":"read_only","enabled":true,"exists":true}]})");
    chat.apply_tools_sidebar_data_for_test({"read_file", "write_file", "edit_file", "shell", "memory_recall"});

    auto* caps = dynamic_cast<SidebarCapabilitiesSection*>(
        tuinator::testing::find_by_selector(*app.root(), taiji::ui::test_id::kSidebarCapabilities));
    TAIJI_TUI_CHECK(caps != nullptr);
    if (!caps) {
        return;
    }
    caps->set_collapsed(false);
    // Active: docs (1) + read_file (1) + memory_recall (1) = 3; Total: docs (1) + 5 tools = 6.
    TAIJI_TUI_CHECK(caps->heading() == "CAPABILITIES (3/6)");
}
