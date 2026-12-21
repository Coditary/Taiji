#include "assistant_markdown.hpp"
#include "persona_segments.hpp"
#include "support/test_harness.hpp"
#include "turn_metrics_note.hpp"
#include "ui_theme.hpp"

#include <tuinator/backend/memory_backend.hpp>
#include <tuinator/render/canvas.hpp>
#include <tuinator/render/paint_context.hpp>

#include <optional>
#include <string>

namespace {

std::string render_widget(tuinator::Widget& w, int width = 80, int height = 16) {
    w.layout({0, 0, width, height});
    tuinator::MemoryTerminalBackend backend({width, height});
    backend.init();
    backend.begin_frame();
    tuinator::Canvas canvas(backend);
    canvas.set_glyphs(tuinator::dark_theme().glyphs);
    tuinator::PaintContext ctx{canvas, tuinator::dark_theme()};
    w.paint(ctx);
    backend.end_frame();
    return backend.snapshot();
}

} // namespace

TAIJI_TUI_TEST(persona_segments_parse_plain_and_multi) {
    const auto plain = parse_persona_segments("Just normal text.");
    TAIJI_TUI_CHECK(plain.size() == std::size_t(1));
    TAIJI_TUI_CHECK(plain[0].persona.empty());
    TAIJI_TUI_CHECK(plain[0].content == "Just normal text.");
    TAIJI_TUI_CHECK(plain[0].closed);

    const std::string input =
        "[[[ARCHITECT]]]\n"
        "Use a clean interface.\n"
        "[[[END]]]\n\n"
        "[[[CRITIC]]]\n"
        "Check concurrency.\n"
        "[[[END]]]\n\n"
        "Final note.";
    const auto segs = parse_persona_segments(input);
    TAIJI_TUI_CHECK(segs.size() == std::size_t(3));
    TAIJI_TUI_CHECK(segs[0].persona == "ARCHITECT");
    TAIJI_TUI_CHECK(segs[0].content == "Use a clean interface.");
    TAIJI_TUI_CHECK(segs[0].closed);
    TAIJI_TUI_CHECK(segs[1].persona == "CRITIC");
    TAIJI_TUI_CHECK(segs[1].content == "Check concurrency.");
    TAIJI_TUI_CHECK(segs[1].closed);
    TAIJI_TUI_CHECK(segs[2].persona.empty());
    TAIJI_TUI_CHECK(segs[2].content == "Final note.");
}

TAIJI_TUI_TEST(persona_segments_streaming_hides_partial_tag) {
    const auto segs = parse_persona_segments("[[[ARCHITECT]]]\nHello\n[[[EN");
    TAIJI_TUI_CHECK(segs.size() == std::size_t(1));
    TAIJI_TUI_CHECK(segs[0].persona == "ARCHITECT");
    TAIJI_TUI_CHECK(segs[0].content == "Hello");
    TAIJI_TUI_CHECK(!segs[0].closed);
}

TAIJI_TUI_TEST(assistant_markdown_renders_persona_blocks_without_raw_tags) {
    AssistantMarkdown md;
    md.set_author_label("");
    md.set_wrap_width(72);
    md.sync_from("[[[ARCHITECT]]]\nDesign first.\n[[[END]]]\n\n[[[CRITIC]]]\nTest edge cases.\n[[[END]]]", true);
    const std::string snap = render_widget(md, 72, 16);
    TAIJI_TUI_CHECK(snap.find("ARCHITECT") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("Design first.") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("CRITIC") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("Test edge cases.") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("[[[") == std::string::npos);
    TAIJI_TUI_CHECK(snap.find("[[[END]]]") == std::string::npos);
}

TAIJI_TUI_TEST(turn_metrics_note_renders_colored_agent_and_model) {
    TurnMetricsNote note(tuinator::dark_theme(), nullptr);
    note.set_content("2.4s total", false, 0, 1, "Taiji", "gemma4_27b-128k");
    note.layout({0, 0, 80, 2});

    tuinator::MemoryTerminalBackend backend({80, 2});
    backend.init();
    backend.begin_frame();
    tuinator::Canvas canvas(backend);
    canvas.set_glyphs(tuinator::dark_theme().glyphs);
    tuinator::PaintContext ctx{canvas, tuinator::dark_theme()};
    note.paint(ctx);
    backend.end_frame();

    const std::string snap = backend.snapshot();
    TAIJI_TUI_CHECK(snap.find("Taiji") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("gemma4_27b-128k") != std::string::npos);
    TAIJI_TUI_CHECK(snap.find("2.4s total") != std::string::npos);

    // Verify agent name uses a distinct foreground color from the trailing muted metrics.
    std::optional<tuinator::Rgb> agent_fg;
    std::optional<tuinator::Rgb> metric_fg;
    const auto& row = backend.cells()[0];
    for (std::size_t x = 0; x + 5 < row.size(); ++x) {
        if (row[x].glyph == "T" && row[x + 1].glyph == "a" && row[x + 2].glyph == "i") {
            agent_fg = row[x].style.foreground_rgb;
        }
        if (row[x].glyph == "t" && row[x + 1].glyph == "o" && row[x + 2].glyph == "t") {
            metric_fg = row[x].style.foreground_rgb;
        }
    }
    TAIJI_TUI_CHECK(agent_fg.has_value());
    TAIJI_TUI_CHECK(metric_fg.has_value());
    TAIJI_TUI_CHECK(agent_fg != metric_fg);
}
