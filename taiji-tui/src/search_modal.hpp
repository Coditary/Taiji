#pragma once

#include <tuinator/tuinator.hpp>

#include <cstdint>
#include <functional>
#include <memory>
#include <string>
#include <vector>

class SearchModal : public tuinator::Widget {
  public:
    struct Hit {
        std::string project_root;
        std::string group_name;
        std::string domain; // "chats" | "folders" | "projects"
        std::string session_id;
        std::string session_name;
        std::string model;
        std::string role;
        std::string snippet;
        std::string match_kind; // "recent" | "title" | "group" | "content"
        std::string updated_at;
        bool active = false;
    };

    using SearchFn = std::function<std::vector<Hit>(const std::string& query)>;
    using SelectFn = std::function<void(const std::string& project_root, const std::string& session_id)>;
    using CloseFn = std::function<void()>;

    explicit SearchModal(tuinator::Theme theme);

    void set_handle(uint64_t handle) { handle_ = handle; }
    void set_search_fn(SearchFn fn) { search_fn_ = std::move(fn); }
    void set_on_select(SelectFn fn) { on_select_ = std::move(fn); }
    void set_on_close(CloseFn fn) { on_close_ = std::move(fn); }

    void open(const std::string& initial_query = "");
    void close();
    bool is_open() const { return open_; }
    const std::string& query() const { return query_; }
    tuinator::Rect panel_bounds() const { return panel_bounds_; }

    std::string_view widget_type_name() const override { return "SearchModal"; }

    tuinator::Size preferred_size() const override;
    void layout(tuinator::Rect bounds) override;
    void paint(tuinator::PaintContext& ctx) const override;
    bool handle_event(const tuinator::Event& event) override;
    void for_each_descendant(const std::function<void(tuinator::Widget*)>& visitor) override;
    void for_each_descendant(const std::function<void(const tuinator::Widget*)>& visitor) const override;
    bool wants_hover() const override { return true; }

  private:
    struct ChipRect {
        std::string token;
        std::string label;
        tuinator::Rect rect;
    };

    void run_search();
    void update_panel_bounds();
    void sync_hit_regions();
    void toggle_chip_token(const std::string& token);
    void ensure_selection_visible();
    void draw_highlighted_text(tuinator::Canvas& canvas, tuinator::Point pos, const std::string& text,
                               int max_cols, const tuinator::Style& base, const tuinator::Style& hl) const;
    std::string format_relative_time(const std::string& iso_time) const;
    std::string domain_badge(const Hit& hit) const;
    int visible_hit_capacity() const;
    int result_index_at(tuinator::Point point) const;
    static std::vector<Hit> parse_hits_json(const std::string& json);

    tuinator::Theme theme_;
    uint64_t handle_ = 0;
    SearchFn search_fn_;
    SelectFn on_select_;
    CloseFn on_close_;

    bool open_ = false;
    std::string query_;
    std::vector<Hit> hits_;
    int selected_ = 0;
    int hovered_ = -1;
    int scroll_ = 0;
    tuinator::Rect panel_bounds_{};
    std::vector<ChipRect> chips_;
    std::vector<std::unique_ptr<tuinator::Widget>> hit_regions_;
};
