#pragma once

#include <tuinator/tuinator.hpp>

#include <functional>
#include <string>
#include <utility>
#include <vector>

class SkillsModal : public tuinator::Widget {
  public:
    struct ShadowedRef {
        std::string scope;
        std::string path;
    };

    struct Entry {
        std::string name;
        std::string description;
        std::string scope; // "project" | "user" | "global" | "custom"
        int body_tokens = 0;
        std::string path;
        std::string body;
        std::vector<std::string> required_tools;
        std::vector<std::string> bundled_files;
        std::string default_decision;
        bool disable_model_invocation = false;
        bool pinned = false;
        bool disabled = false;
        bool active = false;
        std::vector<std::string> warnings;
        std::string error; // non-empty for load/parse error rows
        std::vector<ShadowedRef> shadowed;
    };

    struct LoadError {
        std::string name;
        std::string scope;
        std::string path;
        std::string error;
    };

    explicit SkillsModal(tuinator::Theme theme);

    void set_entries(std::vector<Entry> entries, std::vector<LoadError> errors);
    static void parse_catalog_json(const std::string& json, std::vector<Entry>& entries,
                                   std::vector<LoadError>& errors);

    void open(const std::string& initial_filter = "");
    void open_info_for(const std::string& name);
    void close();

    bool is_open() const { return open_; }
    bool is_info_open() const { return info_open_; }
    const std::string& filter() const { return filter_; }
    tuinator::Rect panel_bounds() const { return panel_bounds_; }

    void set_on_invoke(std::function<void(const std::string& name)> fn) { on_invoke_ = std::move(fn); }
    void set_on_insert(std::function<void(const std::string& name)> fn) { on_insert_ = std::move(fn); }
    void set_on_pin(std::function<void(const std::string& name, bool pinned)> fn) { on_pin_ = std::move(fn); }
    void set_on_toggle_disabled(std::function<void(const std::string& name, bool disabled)> fn) {
        on_toggle_disabled_ = std::move(fn);
    }
    void set_on_reload(std::function<void()> fn) { on_reload_ = std::move(fn); }
    void set_on_close(std::function<void()> fn) { on_close_ = std::move(fn); }

    std::string_view widget_type_name() const override { return "SkillsModal"; }

    tuinator::Size preferred_size() const override;
    void layout(tuinator::Rect bounds) override;
    void paint(tuinator::PaintContext& ctx) const override;
    bool handle_event(const tuinator::Event& event) override;
    bool wants_hover() const override { return true; }

  private:
    const Entry* selected_entry() const;
    Entry* mutable_selected_entry();
    void rebuild_filter();
    void ensure_selection_visible();
    void update_panel_bounds();
    int visible_rows() const;
    std::vector<std::string> build_info_lines(const Entry& e) const;

    tuinator::Theme theme_;
    bool open_ = false;
    bool info_open_ = false;
    bool filter_focused_ = false;
    std::string filter_;
    std::vector<Entry> entries_;
    std::vector<LoadError> errors_;
    std::vector<int> filtered_;
    int selected_ = 0;
    int hovered_ = -1;
    int scroll_ = 0;
    int info_scroll_ = 0;
    tuinator::Rect panel_bounds_{};

    std::function<void(const std::string& name)> on_invoke_;
    std::function<void(const std::string& name)> on_insert_;
    std::function<void(const std::string& name, bool pinned)> on_pin_;
    std::function<void(const std::string& name, bool disabled)> on_toggle_disabled_;
    std::function<void()> on_reload_;
    std::function<void()> on_close_;
};
