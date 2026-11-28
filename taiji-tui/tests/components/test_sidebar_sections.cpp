#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/core/application.hpp>
#include <tuinator/core/event.hpp>
#include <tuinator/testing/app_driver.hpp>
#include <tuinator/testing/widget_query.hpp>

#include "chat_app.hpp"
#include "sidebar_divider.hpp"
#include "sidebar_kv_row.hpp"
#include "sidebar_section_list.hpp"
#include "ui_panel_box.hpp"
#include "support/test_harness.hpp"
#include "ui_locale.hpp"
#include "ui_test_ids.hpp"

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
    tuinator::Application app(tuinator::MemoryTerminalBackend::create({140, 48}));
    ChatApp chat(app);
    chat.set_root();
    app.present();

    SidebarSectionList* skills = section(app, taiji::ui::test_id::kSidebarSkills);
    SidebarSectionList* decisions = section(app, taiji::ui::test_id::kSidebarDecisions);
    SidebarSectionList* lsp = section(app, taiji::ui::test_id::kSidebarLsp);
    SidebarSectionList* agents = section(app, taiji::ui::test_id::kSidebarAgents);
    TAIJI_TUI_CHECK(skills != nullptr);
    TAIJI_TUI_CHECK(decisions != nullptr);
    TAIJI_TUI_CHECK(lsp != nullptr);
    TAIJI_TUI_CHECK(agents != nullptr);

    TAIJI_TUI_CHECK(skills->heading() == "SKILLS");
    TAIJI_TUI_CHECK(skills->empty_text() == "none");
    TAIJI_TUI_CHECK(decisions->heading() == "DECISIONS");
    TAIJI_TUI_CHECK(decisions->empty_text() == "none");
    TAIJI_TUI_CHECK(lsp->heading() == "LSP");
    TAIJI_TUI_CHECK(lsp->empty_text() == "inactive");
    TAIJI_TUI_CHECK(agents->heading() == "AGENTS");
    TAIJI_TUI_CHECK(agents->empty_text() == "none");
    TAIJI_TUI_CHECK(agents->items().empty());

    tuinator::Widget* root = app.root();
    TAIJI_TUI_CHECK(root != nullptr);
    TAIJI_TUI_CHECK(divider_between(*root, *skills, *decisions));
    TAIJI_TUI_CHECK(divider_between(*root, *decisions, *lsp));
    TAIJI_TUI_CHECK(divider_between(*root, *lsp, *agents));
    tuinator::Widget* actor_state =
        tuinator::testing::find_by_selector(*root, taiji::ui::test_id::kSidebarActorState);
    TAIJI_TUI_CHECK(actor_state != nullptr);
    TAIJI_TUI_CHECK(divider_between(*root, *agents, *actor_state));

    chat.apply_switched_session_settings_for_test(
        R"({"template_display_name":"Laya","council_actors":["Taiji","Laya"]})");
    TAIJI_TUI_CHECK(agents->heading() == "AGENTS (2)");
    TAIJI_TUI_CHECK(agents->items().size() == 2);
    TAIJI_TUI_CHECK(agents->items()[0] == "Laya");
    TAIJI_TUI_CHECK(agents->items()[1] == "Taiji");
}
