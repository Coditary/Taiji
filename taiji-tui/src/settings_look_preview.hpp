#pragma once

#include "settings_modal.hpp"

#include <tuinator/render/canvas.hpp>

#include <string>
#include <vector>

namespace settings_look {

enum class PreviewZone {
    GlobalChrome = 0,
    UserMessage,
    ToolActivity,
    FileDiff,
    AssistantMessage,
    TurnMetrics,
    TurnActions,
    Prompt,
};

struct PreviewZoneRect {
    int y_start = 0; // inclusive, local to preview pane
    int y_end = 0;   // exclusive, local to preview pane
    PreviewZone zone = PreviewZone::GlobalChrome;
};

struct RenderOptions {
    int width = 56;
    int height = 24;
    int scroll_y = 0;
    PreviewZone focused_zone = PreviewZone::GlobalChrome;
    PreviewZone hovered_zone = PreviewZone::GlobalChrome;
    bool has_focused_zone = false;
    bool has_hovered_zone = false;
    bool single_zone_only = false;
    PreviewZone only_zone = PreviewZone::GlobalChrome;
    bool force_expand_tools = false;
    bool presentation_focused = false;
    bool turn_metrics_focused = false;
    bool turn_actions_focused = false;
    tuinator::Rgb panel_bg{24, 26, 27};
    tuinator::Rgb accent{217, 149, 176};
    tuinator::Rgb text_muted{99, 101, 105};
    tuinator::Rgb hover_bg{29, 31, 33};
};

struct RenderResult {
    int total_height = 0;
    std::vector<PreviewZoneRect> zone_rects; // in un-scrolled content coords [0, total_height)
    int focused_y_start = 0;
    int focused_y_end = 0;
    bool has_focused_rect = false;
};

/// Canonical string ID matching ui-spec/components/settings.yaml and Web UI data-preview-zone.
const char* preview_zone_id(PreviewZone zone);

/// Short human label used in Preview border title and filter pill.
const char* preview_zone_label(PreviewZone zone);

/// Ordered list of interactive preview zones cycled with Up/Down when Pane 3 is focused.
const std::vector<PreviewZone>& navigable_preview_zones();

/// Maps a Look setting's enum_key to its semantic preview zone.
PreviewZone preview_zone_for_setting(const std::string& enum_key);

/// Returns all Look setting enum_keys mapped to the given preview zone.
std::vector<std::string> preview_zone_setting_keys(PreviewZone zone);

/// True if focusing this Look setting should temporarily expand collapsed tool steps in Pane 3.
bool setting_auto_expands_tools(const std::string& enum_key);

/// Renders the deterministic mock session using real Taiji TUI widgets (ChatMessage, ActivityLog,
/// TurnMetricsNote, MessageComposer) into `canvas` at origin `(origin_x, origin_y)`.
RenderResult paint_preview(tuinator::Canvas& canvas, int origin_x, int origin_y,
                           const SettingsModal::Draft& draft, const RenderOptions& opts);

/// Hit-test a local y coordinate (relative to preview top) against the last rendered zone rects.
PreviewZone hit_test_zone(const std::vector<PreviewZoneRect>& zone_rects, int scroll_y, int local_y);

} // namespace settings_look
