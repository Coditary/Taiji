#pragma once

#include <tuinator/widgets/display/markdown_view.hpp>

#include <memory>
#include <string>
#include <string_view>
#include <vector>

/// MarkdownView sized for a vertical chat log (full content height, outer scroll).
class AssistantMarkdown : public tuinator::Widget {
  public:
    explicit AssistantMarkdown(tuinator::MarkdownViewOptions options = {});

    void append(std::string_view chunk);
    void set_markdown(std::string text);
    void clear();
    bool is_empty() const;
    void set_wrap_width(int width);
    void sync_from(const std::string& text, bool clear_first);
    void tick_stream_glow(int dt_ms);
    void set_markdown_styles(tuinator::MarkdownStyleSet styles);
    void set_author_label(std::string label);
    void invalidate_for_user_style_change();
    bool has_stream_animation() const { return stream_glow_ms_ > 0; }

    std::string_view widget_type_name() const override { return "AssistantMarkdown"; }

    tuinator::Size preferred_size() const override;
    void layout(tuinator::Rect bounds) override;
    void paint(tuinator::PaintContext& ctx) const override;

  private:
    int stream_content_width() const;
    int markdown_inner_width() const;
    void relayout_content();
    void refresh_measure_cache(int inner_width) const;
    void sync_persona_views(const std::string& text);
    void paint_stream_glow(tuinator::PaintContext& ctx, const tuinator::Rect& inner, tuinator::Rgb bg) const;

    struct PersonaView {
        std::string persona;
        std::string source;
        std::unique_ptr<tuinator::MarkdownView> view;
        int cached_height = 1;
    };

    tuinator::MarkdownViewOptions options_;
    tuinator::MarkdownStyleSet styles_;
    bool has_custom_styles_ = false;
    tuinator::MarkdownView view_;
    std::string raw_source_;
    std::vector<PersonaView> persona_views_;
    int wrap_width_hint_ = 0;
    mutable int cached_inner_width_ = 0;
    mutable int cached_height_ = 1;
    int stream_glow_ms_ = 0;
    std::string author_label_;
    static constexpr int kBubblePadX = 2;
    static constexpr int kBubblePadY = 1;
};
