#include <tuinator/testing/app_driver.hpp>
#include <tuinator/testing/widget_query.hpp>

#include "context_panel.hpp"
#include "left_anchored_split.hpp"
#include "right_anchored_split.hpp"
#include "support/test_harness.hpp"
#include "ui_layout.hpp"
#include "ui_panel_box.hpp"
#include "ui_test_ids.hpp"
#include "ui_theme.hpp"

#include <string>
#include <vector>

namespace {

std::vector<std::string> split_lines(const std::string& text) {
    std::vector<std::string> lines;
    std::size_t start = 0;
    while (start <= text.size()) {
        const std::size_t nl = text.find('\n', start);
        if (nl == std::string::npos) {
            lines.push_back(text.substr(start));
            break;
        }
        lines.push_back(text.substr(start, nl - start));
        start = nl + 1;
    }
    return lines;
}

class FullWidthHost final : public tuinator::Widget {
  public:
    explicit FullWidthHost(std::unique_ptr<ContextPanel> child) : child_(std::move(child)) {}
    std::string_view widget_type_name() const override { return "FullWidthHost"; }
    bool wants_full_screen() const override { return true; }
    tuinator::Size preferred_size() const override { return child_->preferred_size(); }
    void layout(tuinator::Rect bounds) override {
        bounds_ = bounds;
        const int h = std::min(bounds.height, child_->preferred_size().height);
        child_->layout({bounds.x, bounds.y, bounds.width, h});
    }
    void paint(tuinator::PaintContext& ctx) const override { child_->paint(ctx); }
    bool handle_event(const tuinator::Event& event) override { return child_->handle_event(event); }
    void for_each_child(const std::function<void(tuinator::Widget*)>& visitor) override {
        visitor(child_.get());
    }
    void for_each_child(const std::function<void(const tuinator::Widget*)>& visitor) const override {
        visitor(child_.get());
    }

  private:
    std::unique_ptr<ContextPanel> child_;
};

std::vector<std::string> render_panel(int width, int tokens, int window, double pct, double cost,
                                      const std::string& style) {
    tuinator::Theme theme;
    auto panel = std::make_unique<ContextPanel>(theme);
    panel->set_stats(tokens, window, pct, cost);
    panel->set_bar_style(style);
    for (int i = 0; i < 80; ++i) {
        panel->tick(16);
    }
    auto host = std::make_unique<FullWidthHost>(std::move(panel));
    tuinator::testing::AppDriver driver({width, 3}, std::move(host));
    driver.present();
    return split_lines(driver.snapshot_text());
}

} // namespace

TAIJI_TUI_TEST(context_panel_renders_three_lines_with_cost_and_bar) {
    const std::vector<std::string> lines = render_panel(32, 7000, 128000, 5.0, 0.042, "ascii");
    TAIJI_TUI_CHECK(lines.size() >= 3);

    // Line 1: left CONTEXT, right 5%
    TAIJI_TUI_CHECK(lines[0].find("CONTEXT") != std::string::npos);
    TAIJI_TUI_CHECK(lines[0].find("5%") != std::string::npos);
    TAIJI_TUI_CHECK(lines[0].find("7.0k") == std::string::npos);

    // Line 2: ascii progress bar spanning inner width (30 chars: '[' + 28 + ']')
    TAIJI_TUI_CHECK(lines[1].find('[') != std::string::npos);
    TAIJI_TUI_CHECK(lines[1].find(']') != std::string::npos);
    TAIJI_TUI_CHECK(lines[1].find('#') != std::string::npos);
    TAIJI_TUI_CHECK(lines[1].find('-') != std::string::npos);

    // Line 3: compact lowercase tok line + right-aligned cost
    TAIJI_TUI_CHECK(lines[2].find("7.0k / 128k tok") != std::string::npos);
    TAIJI_TUI_CHECK(lines[2].find("$0.042") != std::string::npos);
}

TAIJI_TUI_TEST(context_panel_hides_cost_when_zero) {
    const std::vector<std::string> lines = render_panel(32, 7000, 128000, 5.0, 0.0, "line");
    TAIJI_TUI_CHECK(lines.size() >= 3);
    TAIJI_TUI_CHECK(lines[1].find("━") != std::string::npos);
    TAIJI_TUI_CHECK(lines[1].find("─") != std::string::npos);
    TAIJI_TUI_CHECK(lines[2].find("7.0k / 128k tok") != std::string::npos);
    TAIJI_TUI_CHECK(lines[2].find('$') == std::string::npos);
}

TAIJI_TUI_TEST(context_panel_supports_all_bar_styles_and_subcell_smoothness) {
    // Block style
    {
        const std::vector<std::string> lines = render_panel(32, 64000, 128000, 50.0, 0.0, "block");
        TAIJI_TUI_CHECK(lines[1].find("█") != std::string::npos);
        TAIJI_TUI_CHECK(lines[1].find("░") != std::string::npos);
    }

    // Braille style with intermediate glyphs
    {
        const std::vector<std::string> lines = render_panel(32, 28000, 128000, 22.0, 0.0, "braille");
        TAIJI_TUI_CHECK(lines[1].find("⣿") != std::string::npos);
        TAIJI_TUI_CHECK(lines[1].find("⣀") != std::string::npos);
    }

    // Subcell style at 1% shows partial eighth-block instead of empty
    {
        const std::vector<std::string> lines = render_panel(32, 1280, 128000, 1.0, 0.0, "subcell");
        const bool has_partial = lines[1].find("▏") != std::string::npos ||
                                 lines[1].find("▎") != std::string::npos ||
                                 lines[1].find("▍") != std::string::npos ||
                                 lines[1].find("▌") != std::string::npos ||
                                 lines[1].find("▋") != std::string::npos ||
                                 lines[1].find("▊") != std::string::npos ||
                                 lines[1].find("▉") != std::string::npos;
        TAIJI_TUI_CHECK(has_partial);
    }

    // Preferred size height is 3
    tuinator::Theme theme;
    ContextPanel probe(theme);
    TAIJI_TUI_CHECK(probe.preferred_size().height == 3);
}

TAIJI_TUI_TEST(context_panel_does_not_expand_on_hover_and_toggles_on_click) {
    tuinator::Theme theme;
    auto panel = std::make_unique<ContextPanel>(theme);
    panel->set_stats(7000, 128000, 5.0, 0.042);
    panel->set_bar_style("line");
    panel->set_breakdown({
        {"system", "System", 1200, 0},
        {"rules", "Rules", 400, 0},
        {"tools", "Tools", 3100, 48},
        {"chat", "Chat", 1400, 0},
        {"tool_outputs", "Tool Outputs", 900, 0},
    });
    for (int i = 0; i < 80; ++i) {
        panel->tick(16);
    }
    ContextPanel* raw_panel = panel.get();
    auto host = std::make_unique<FullWidthHost>(std::move(panel));
    tuinator::testing::AppDriver driver({32, 12}, std::move(host));
    driver.present();

    // Collapsed by default: height 3, right-pointing chevron ▸
    TAIJI_TUI_CHECK(!raw_panel->is_breakdown_expanded());
    TAIJI_TUI_CHECK(raw_panel->preferred_size().height == 3);
    const std::vector<std::string> collapsed = split_lines(driver.snapshot_text());
    TAIJI_TUI_CHECK(collapsed[2].find("▸") != std::string::npos);

    // Hovering over row 2 ("7.0k / 128k tok") must NOT expand
    tuinator::MouseEvent hover;
    hover.action = tuinator::MouseAction::Move;
    hover.position = {5, 2};
    driver.app().dispatch_event(hover);
    driver.present();
    TAIJI_TUI_CHECK(!raw_panel->is_breakdown_expanded());
    TAIJI_TUI_CHECK(raw_panel->preferred_size().height == 3);

    // Left click (Press + Release) on row 2 expands
    tuinator::MouseEvent press;
    press.action = tuinator::MouseAction::Press;
    press.button = tuinator::MouseButton::Left;
    press.position = {5, 2};
    tuinator::MouseEvent release = press;
    release.action = tuinator::MouseAction::Release;
    driver.app().dispatch_event(press);
    driver.app().dispatch_event(release);
    driver.present();

    TAIJI_TUI_CHECK(raw_panel->is_breakdown_expanded());
    TAIJI_TUI_CHECK(raw_panel->preferred_size().height == 8);
    const std::vector<std::string> expanded = split_lines(driver.snapshot_text());
    TAIJI_TUI_CHECK(expanded.size() >= 8);
    TAIJI_TUI_CHECK(expanded[2].find("▾") != std::string::npos);
    TAIJI_TUI_CHECK(expanded[3].find("├─") != std::string::npos);
    TAIJI_TUI_CHECK(expanded[3].find("System") != std::string::npos);
    TAIJI_TUI_CHECK(expanded[3].find("1.2k") != std::string::npos);
    TAIJI_TUI_CHECK(expanded[5].find("Tools (48)") != std::string::npos);
    TAIJI_TUI_CHECK(expanded[5].find("3.1k") != std::string::npos);
    TAIJI_TUI_CHECK(expanded[7].find("└─") != std::string::npos);
    TAIJI_TUI_CHECK(expanded[7].find("Tool Outputs") != std::string::npos);
    TAIJI_TUI_CHECK(expanded[7].find("900") != std::string::npos);

    // Moving pointer away must keep it open
    tuinator::MouseEvent leave;
    leave.action = tuinator::MouseAction::Move;
    leave.position = {5, 0};
    driver.app().dispatch_event(leave);
    driver.present();
    TAIJI_TUI_CHECK(raw_panel->is_breakdown_expanded());

    // Clicking row 2 again (Press + Release) collapses it
    driver.app().dispatch_event(press);
    driver.app().dispatch_event(release);
    driver.present();
    TAIJI_TUI_CHECK(!raw_panel->is_breakdown_expanded());
    TAIJI_TUI_CHECK(raw_panel->preferred_size().height == 3);

    // Synthetic Click alone expands it
    tuinator::MouseEvent click = press;
    click.action = tuinator::MouseAction::Click;
    driver.app().dispatch_event(click);
    driver.present();
    TAIJI_TUI_CHECK(raw_panel->is_breakdown_expanded());

    // Synthetic Click followed by Release toggles only once (collapses, does not bounce back)
    driver.app().dispatch_event(click);
    driver.app().dispatch_event(release);
    driver.present();
    TAIJI_TUI_CHECK(!raw_panel->is_breakdown_expanded());
}

TAIJI_TUI_TEST(context_panel_click_toggle_works_inside_nested_splits) {
    tuinator::Theme theme;
    auto left = std::make_unique<SidebarPanelVBox>(tuinator::BoxOptions{.gap = 0, .padding = 0});
    auto main = std::make_unique<MainPanelVBox>(tuinator::BoxOptions{.gap = 0, .padding = 0});
    auto sidebar = std::make_unique<SidebarPanelVBox>(tuinator::BoxOptions{.gap = 0, .padding = 0});

    auto panel = std::make_unique<ContextPanel>(theme);
    panel->set_stats(7038, 128000, 5.5, 0.0);
    panel->set_bar_style("subcell");
    panel->set_breakdown({
        {"system", "System", 1200, 0},
        {"tools", "Tools", 3100, 48},
        {"chat", "Chat", 1800, 0},
        {"tool_outputs", "Tool Outputs", 938, 0},
    });
    for (int i = 0; i < 80; ++i) {
        panel->tick(16);
    }
    ContextPanel* raw_panel = panel.get();
    sidebar->add_child(std::move(panel));

    auto chat_split = std::make_unique<RightAnchoredSplit>(std::move(main), std::move(sidebar), 32);
    auto root_split = std::make_unique<LeftAnchoredSplit>(std::move(left), std::move(chat_split), 24);

    class FullScreenRoot final : public tuinator::Widget {
      public:
        explicit FullScreenRoot(std::unique_ptr<tuinator::Widget> child) : child_(std::move(child)) {
            attach_child_widget(child_.get());
        }
        std::string_view widget_type_name() const override { return "FullScreenRoot"; }
        bool wants_full_screen() const override { return true; }
        tuinator::Size preferred_size() const override { return child_->preferred_size(); }
        void layout(tuinator::Rect bounds) override {
            bounds_ = bounds;
            child_->layout(bounds);
        }
        void paint(tuinator::PaintContext& ctx) const override { child_->paint(ctx); }
        tuinator::Widget* hit_test(tuinator::Point point) override { return child_->hit_test(point); }
        bool handle_event(const tuinator::Event& event) override { return child_->handle_event(event); }
        void for_each_child(const std::function<void(tuinator::Widget*)>& visitor) override {
            visitor(child_.get());
        }
        void for_each_child(const std::function<void(const tuinator::Widget*)>& visitor) const override {
            visitor(child_.get());
        }

      private:
        std::unique_ptr<tuinator::Widget> child_;
    };

    tuinator::testing::AppDriver driver({120, 24}, std::make_unique<FullScreenRoot>(std::move(root_split)));
    driver.present();

    const tuinator::Rect pb = raw_panel->bounds();
    TAIJI_TUI_CHECK(pb.width > 20 && pb.height == 3);

    // Hovering over row 2 inside the nested splits must NOT expand
    tuinator::MouseEvent hover;
    hover.action = tuinator::MouseAction::Move;
    hover.position = {pb.x + 5, pb.y + 2};
    driver.app().dispatch_event(hover);
    driver.present();
    TAIJI_TUI_CHECK(!raw_panel->is_breakdown_expanded());

    // Left click (Press + Release) on row 2 expands and stays open across ticks
    tuinator::MouseEvent press;
    press.action = tuinator::MouseAction::Press;
    press.button = tuinator::MouseButton::Left;
    press.position = {pb.x + 5, pb.y + 2};
    tuinator::MouseEvent release = press;
    release.action = tuinator::MouseAction::Release;
    driver.app().dispatch_event(press);
    driver.app().dispatch_event(release);
    driver.present();
    TAIJI_TUI_CHECK(raw_panel->is_breakdown_expanded());

    for (int i = 0; i < 10; ++i) {
        raw_panel->tick(33);
    }
    TAIJI_TUI_CHECK(raw_panel->is_breakdown_expanded());

    // Clicking row 2 again collapses
    driver.app().dispatch_event(press);
    driver.app().dispatch_event(release);
    driver.present();
    TAIJI_TUI_CHECK(!raw_panel->is_breakdown_expanded());
}

TAIJI_TUI_TEST(context_panel_colors_breakdown_rows_and_progress_bar_segments) {
    tuinator::Theme theme;
    auto panel = std::make_unique<ContextPanel>(theme);
    panel->set_stats(64000, 128000, 50.0, 0.0);
    panel->set_bar_style("block");
    panel->set_breakdown({
        {"system", "System", 16000, 0},
        {"rag", "RAG", 16000, 0},
        {"memory", "Memory", 16000, 0},
        {"chat", "Chat", 16000, 0},
    });
    for (int i = 0; i < 80; ++i) {
        panel->tick(16);
    }
    auto host = std::make_unique<FullWidthHost>(std::move(panel));
    tuinator::testing::AppDriver driver({32, 10}, std::move(host));
    driver.present();

    // Expand breakdown by clicking row 2.
    tuinator::MouseEvent press;
    press.action = tuinator::MouseAction::Press;
    press.button = tuinator::MouseButton::Left;
    press.position = {5, 2};
    tuinator::MouseEvent release = press;
    release.action = tuinator::MouseAction::Release;
    driver.app().dispatch_event(press);
    driver.app().dispatch_event(release);
    driver.present();

    const auto& cells = driver.backend().cells();
    const auto lines = split_lines(driver.snapshot_text());
    TAIJI_TUI_CHECK(lines.size() >= 7);
    TAIJI_TUI_CHECK(lines[3].find("● System") != std::string::npos);
    TAIJI_TUI_CHECK(lines[4].find("● RAG") != std::string::npos);
    TAIJI_TUI_CHECK(lines[5].find("● Memory") != std::string::npos);
    TAIJI_TUI_CHECK(lines[6].find("● Chat") != std::string::npos);

    auto find_glyph_fg = [&](int row_idx, const std::string& glyph) -> std::optional<tuinator::Rgb> {
        for (int x = 0; x < static_cast<int>(cells[row_idx].size()); ++x) {
            if (cells[row_idx][x].glyph == glyph) {
                return cells[row_idx][x].style.foreground_rgb;
            }
        }
        return std::nullopt;
    };

    const auto sys_fg = find_glyph_fg(3, "●");
    const auto rag_fg = find_glyph_fg(4, "●");
    const auto mem_fg = find_glyph_fg(5, "●");
    const auto chat_fg = find_glyph_fg(6, "●");
    TAIJI_TUI_CHECK(sys_fg.has_value() && rag_fg.has_value() && mem_fg.has_value() && chat_fg.has_value());
    // Colors must come dynamically from the active UI color theme, not hardcoded constants.
    TAIJI_TUI_CHECK(*sys_fg == ui_quick_action_code());
    TAIJI_TUI_CHECK(*rag_fg == ui_quick_action_test());
    TAIJI_TUI_CHECK(*mem_fg == ui_logo_mid());
    TAIJI_TUI_CHECK(*chat_fg == ui_quick_action_git());
    TAIJI_TUI_CHECK(*sys_fg != *rag_fg);
    TAIJI_TUI_CHECK(*rag_fg != *mem_fg);
    TAIJI_TUI_CHECK(*mem_fg != *chat_fg);
    TAIJI_TUI_CHECK(*sys_fg != *chat_fg);

    // Every legend dot color must appear in the filled segment of row 1 (progress bar).
    int matched_bar_colors = 0;
    for (const tuinator::Rgb target : {*sys_fg, *rag_fg, *mem_fg, *chat_fg}) {
        bool found = false;
        for (const auto& cell : cells[1]) {
            if (cell.glyph == "█" && cell.style.foreground_rgb.has_value() &&
                *cell.style.foreground_rgb == target) {
                found = true;
                break;
            }
        }
        if (found) {
            ++matched_bar_colors;
        }
    }
    TAIJI_TUI_CHECK(matched_bar_colors == 4);
}
