#pragma once

#include <tuinator/core/event.hpp>
#include <tuinator/core/geometry.hpp>
#include <tuinator/render/canvas.hpp>

#include <functional>
#include <string>
#include <vector>

namespace taiji::ui {

struct TextPreviewData {
    std::string title;
    std::string abs_path;
    std::string meta;
    std::string content;
    bool read_only = false;
    bool truncated = false;
    std::string reload_kind; // "pack", "source", "file", "artifact"
    std::string reload_id;   // source ID, artifact ID, or file path
    bool can_promote = false;
    std::string promote_id;
};

class TextPreviewOverlay {
  public:
    void open(TextPreviewData data);
    void close();
    bool is_open() const { return open_; }

    const TextPreviewData& data() const { return data_; }
    const std::vector<std::string>& lines() const { return lines_; }
    int scroll_offset() const { return scroll_offset_; }
    int total_lines() const { return static_cast<int>(lines_.size()); }
    int max_scroll(int visible_rows) const;
    int last_visible_rows() const { return last_visible_rows_; }
    tuinator::Rect last_box_rect() const { return last_box_rect_; }
    tuinator::Rect last_edit_button_rect() const { return last_edit_btn_; }
    tuinator::Rect last_close_button_rect() const { return last_close_btn_; }
    void set_scroll_offset_for_test(int offset);

    void set_on_edit(std::function<void(const TextPreviewData&)> on_edit) {
        on_edit_ = std::move(on_edit);
    }
    void set_on_promote(std::function<void(const TextPreviewData&)> on_promote) {
        on_promote_ = std::move(on_promote);
    }

    bool handle_event(const tuinator::Event& event, int visible_rows = 0);
    void paint(tuinator::Canvas& canvas, const tuinator::Rect& area) const;

  private:
    void split_content_lines();
    void clamp_scroll(int visible_rows);

    bool open_ = false;
    TextPreviewData data_;
    std::vector<std::string> lines_;
    int scroll_offset_ = 0;
    mutable int last_visible_rows_ = 16;
    mutable tuinator::Rect last_box_rect_{};
    mutable tuinator::Rect last_edit_btn_{};
    mutable tuinator::Rect last_promote_btn_{};
    mutable tuinator::Rect last_close_btn_{};
    std::function<void(const TextPreviewData&)> on_edit_;
    std::function<void(const TextPreviewData&)> on_promote_;
};

} // namespace taiji::ui
