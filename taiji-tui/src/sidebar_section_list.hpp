#pragma once

#include <tuinator/tuinator.hpp>

#include <chrono>
#include <functional>
#include <string>
#include <vector>

struct SidebarListItem {
    std::string id;
    std::string label;
    std::string status_text; // e.g. "IDLE", "THINKING", "TOOL:rg", "WAITING", "DONE", "ERROR", "●", "◐", "○"
    std::string status_kind; // "idle", "ok", "warn", "running", "waiting", "done", "error", "deny"
    std::string badge_text;  // optional compact fixed-width badge e.g. "RO", "RW", "SH", "!"
    std::string badge_kind;  // "ro", "rw", "sh", "warn", "deny", "dim"
    bool dimmed = false;     // dims entire row (e.g. disabled repo)
    std::string sub_text;    // optional 1-2 line muted detail shown when expanded
    bool expanded = false;
    std::string parent_id;   // empty for root items
    int depth = 0;
    std::string tree_prefix; // computed e.g. "├─ ", "└─ ", "│  ├─ "

    bool operator==(const SidebarListItem& other) const {
        return id == other.id && label == other.label && status_text == other.status_text &&
               status_kind == other.status_kind && badge_text == other.badge_text &&
               badge_kind == other.badge_kind && dimmed == other.dimmed &&
               sub_text == other.sub_text && expanded == other.expanded &&
               parent_id == other.parent_id && depth == other.depth &&
               tree_prefix == other.tree_prefix;
    }
};

/// Sidebar block with a section heading and one row per item, matching MCP and todos.
class SidebarSectionList : public tuinator::Widget {
  public:
    explicit SidebarSectionList(tuinator::Theme theme);

    void set_title(std::string title);
    void set_count_pattern(std::string pattern);
    void set_empty_text(std::string text);
    void set_items(std::vector<std::string> items);
    void set_rich_items(std::vector<SidebarListItem> items);
    void set_selected_accent_bar(bool enabled);
    void set_hide_item_glyph(bool hide);
    void set_header_badge(std::string badge, std::string kind = "");
    const std::string& header_badge() const { return header_badge_; }
    const std::string& header_badge_kind() const { return header_badge_kind_; }
    void set_heading_override(std::string text);
    void set_active_count_override(int count);
    int active_count() const;
    void set_total_count_override(int count);
    int total_count() const;
    void set_default_collapsed(bool collapsed);
    void set_hide_when_empty(bool hide);
    bool hidden_when_empty() const { return hide_when_empty_; }
    void set_max_visible_rows(int rows);
    int scroll_offset() const { return scroll_offset_; }
    void tick(int dt_ms);
    bool has_running_item() const;

    std::string heading() const;
    const std::string& empty_text() const { return empty_text_; }
    const std::vector<std::string>& items() const { return items_; }
    const std::vector<SidebarListItem>& rich_items() const { return rich_items_; }
    bool collapsed() const { return collapsed_; }
    int selected_index() const { return selected_; }
    void set_selected_index(int index);
    void set_on_item_selected(std::function<void(int)> callback);
    void set_on_item_double_clicked(std::function<void(int)> callback);
    void set_on_item_cycle(std::function<void(int, int)> callback);
    void set_on_item_toggle(std::function<void(int)> callback);
    void set_on_item_activate(std::function<void(int)> callback);
    void set_on_item_key(std::function<bool(int, const tuinator::KeyPress&)> callback);

    std::string_view widget_type_name() const override { return "SidebarSectionList"; }

    tuinator::Size preferred_size() const override;
    bool is_focusable() const override { return !items_.empty() && !collapsed_ && bounds_.height > 1; }
    void layout(tuinator::Rect bounds) override;
    void paint(tuinator::PaintContext& ctx) const override;
    bool handle_event(const tuinator::Event& event) override;

  private:
    void ensure_index_visible(int index);
    tuinator::Theme theme_;
    std::string title_;
    std::string count_pattern_;
    std::string empty_text_;
    std::vector<std::string> items_;
    std::vector<SidebarListItem> rich_items_;
    bool use_rich_items_ = false;
    std::string heading_override_;
    std::string header_badge_;
    std::string header_badge_kind_;
    int active_count_override_ = -1;
    int total_count_override_ = -1;
    bool hide_item_glyph_ = false;
    bool hide_when_empty_ = false;
    bool selected_accent_bar_ = false;
    int anim_ms_ = 0;
    int max_visible_rows_ = 0;
    int scroll_offset_ = 0;
    bool collapsed_ = false;
    int selected_ = -1;
    int last_click_index_ = -1;
    std::chrono::steady_clock::time_point last_click_at_{};
    std::function<void(int)> on_item_selected_;
    std::function<void(int)> on_item_double_clicked_;
    std::function<void(int, int)> on_item_cycle_;
    std::function<void(int)> on_item_toggle_;
    std::function<void(int)> on_item_activate_;
    std::function<bool(int, const tuinator::KeyPress&)> on_item_key_;
};
