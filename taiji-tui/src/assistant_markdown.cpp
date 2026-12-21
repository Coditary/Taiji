#include "assistant_markdown.hpp"

#include "chat_message_chrome.hpp"
#include "persona_segments.hpp"
#include "ui_anim.hpp"
#include "ui_chat_column.hpp"
#include "ui_theme.hpp"

#include <tuinator/render/text.hpp>

#include <algorithm>

namespace {

std::string trim_trailing_whitespace(std::string text) {
    while (!text.empty()) {
        const char ch = text.back();
        if (ch != '\n' && ch != '\r' && ch != ' ' && ch != '\t') {
            break;
        }
        text.pop_back();
    }
    return text;
}

int effective_wrap_width(int wrap_width_hint, int bounds_width) {
    if (wrap_width_hint > 0) {
        return wrap_width_hint;
    }
    if (bounds_width > 0) {
        return bounds_width;
    }
    return 72;
}

int block_height_for_style(const UiChatRolePrefs& prefs, const std::string& title, int body_rows,
                           int bubble_pad_y) {
    int height = std::max(1, body_rows);
    if (prefs.style == UiUserMessageStyle::Messenger) {
        if (ui_assistant_message_fill_background()) {
            if (!title.empty()) {
                height += 1;
            }
        } else {
            height += bubble_pad_y * 2;
            if (!title.empty()) {
                height += 1;
            }
        }
    } else if (prefs.style == UiUserMessageStyle::Cornered) {
        height += 2;
    } else if (prefs.style == UiUserMessageStyle::Header) {
        if (!title.empty()) {
            height += 1;
        }
    } else if (prefs.style == UiUserMessageStyle::Block) {
        const UiUserBubbleInsets chrome = ui_user_bubble_insets();
        height += chrome.bottom_inset + (title.empty() ? 0 : 1);
        if (!ui_corners_flat()) {
            height += 1;
        }
    } else if (prefs.style == UiUserMessageStyle::Card) {
        height = std::max(3, height + 2 + (title.empty() ? 0 : 1));
    } else if (!title.empty()) {
        height += 1;
    }
    return std::max(1, height);
}

} // namespace

AssistantMarkdown::AssistantMarkdown(tuinator::MarkdownViewOptions options)
    : options_(options), view_(std::move(options)) {
    view_.set_follow_tail(false);
}

void AssistantMarkdown::set_markdown_styles(tuinator::MarkdownStyleSet styles) {
    styles_ = styles;
    has_custom_styles_ = true;
    view_.set_styles(styles);
    for (auto& pv : persona_views_) {
        if (pv.view != nullptr) {
            pv.view->set_styles(styles);
        }
    }
    mark_dirty();
}

void AssistantMarkdown::set_author_label(std::string label) {
    if (author_label_ == label) {
        return;
    }
    author_label_ = std::move(label);
    mark_dirty();
    mark_layout_dirty();
}

void AssistantMarkdown::invalidate_for_user_style_change() {
    cached_inner_width_ = 0;
    mark_dirty();
    mark_layout_dirty();
    relayout_content();
}

void AssistantMarkdown::append(std::string_view chunk) {
    if (chunk.empty()) {
        return;
    }
    raw_source_.append(chunk);
    if (has_persona_tags(raw_source_)) {
        sync_persona_views(raw_source_);
    } else {
        persona_views_.clear();
        view_.append(chunk);
    }
    stream_glow_ms_ = 90;
    relayout_content();
}

void AssistantMarkdown::tick_stream_glow(int dt_ms) {
    if (stream_glow_ms_ <= 0) {
        return;
    }
    stream_glow_ms_ = std::max(0, stream_glow_ms_ - dt_ms);
    mark_dirty();
}

void AssistantMarkdown::set_markdown(std::string text) {
    raw_source_ = trim_trailing_whitespace(std::move(text));
    if (has_persona_tags(raw_source_)) {
        view_.clear();
        sync_persona_views(raw_source_);
    } else {
        persona_views_.clear();
        view_.set_markdown(raw_source_);
    }
    relayout_content();
}

void AssistantMarkdown::clear() {
    if (raw_source_.empty() && view_.source().empty() && persona_views_.empty()) {
        return;
    }
    raw_source_.clear();
    persona_views_.clear();
    view_.clear();
    cached_inner_width_ = 0;
    cached_height_ = 0;
    mark_layout_dirty();
}

bool AssistantMarkdown::is_empty() const {
    return raw_source_.empty() && view_.source().empty() && persona_views_.empty();
}

void AssistantMarkdown::set_wrap_width(int width) {
    width = std::max(0, width);
    if (wrap_width_hint_ == width) {
        return;
    }
    wrap_width_hint_ = width;
    cached_inner_width_ = 0;
    mark_layout_dirty();
}

void AssistantMarkdown::sync_persona_views(const std::string& text) {
    const auto segments = parse_persona_segments(text);
    const int inner_width = markdown_inner_width();

    persona_views_.resize(segments.size());
    for (std::size_t i = 0; i < segments.size(); ++i) {
        PersonaView& pv = persona_views_[i];
        if (pv.view == nullptr) {
            pv.view = std::make_unique<tuinator::MarkdownView>(options_);
            pv.view->set_follow_tail(false);
            if (has_custom_styles_) {
                pv.view->set_styles(styles_);
            }
        }
        pv.persona = segments[i].persona;
        const std::string next_src = segments[i].content;
        if (pv.source != next_src) {
            if (!pv.source.empty() && next_src.size() >= pv.source.size() &&
                next_src.compare(0, pv.source.size(), pv.source) == 0) {
                pv.view->append(std::string_view(next_src).substr(pv.source.size()));
            } else {
                pv.view->set_markdown(next_src);
            }
            pv.source = next_src;
        }
        const int h = std::max(1, pv.view->content_height());
        pv.view->layout({0, 0, inner_width, h});
        if (!pv.source.empty() && pv.view->content_height() <= 0) {
            pv.view->set_markdown(pv.source);
            pv.view->layout({0, 0, inner_width, std::max(1, pv.view->content_height())});
        }
        pv.cached_height = std::max(1, pv.view->content_height());
    }
    cached_inner_width_ = 0;
}

void AssistantMarkdown::sync_from(const std::string& text, bool clear_first) {
    if (clear_first) {
        clear();
    }
    std::string normalized = trim_trailing_whitespace(text);
    if (normalized.empty()) {
        return;
    }

    if (has_persona_tags(normalized)) {
        if (normalized == raw_source_ && !persona_views_.empty()) {
            return;
        }
        raw_source_ = std::move(normalized);
        view_.clear();
        sync_persona_views(raw_source_);
        relayout_content();
        return;
    }

    persona_views_.clear();
    raw_source_ = normalized;

    const std::string& existing = view_.source();
    if (existing.empty()) {
        view_.append(normalized);
    } else if (normalized.size() >= existing.size() &&
               normalized.compare(0, existing.size(), existing) == 0) {
        if (normalized.size() > existing.size()) {
            view_.append(std::string_view(normalized).substr(existing.size()));
        } else if (view_.content_height() > 0) {
            return;
        }
    } else {
        set_markdown(std::move(normalized));
        return;
    }

    relayout_content();
}

int AssistantMarkdown::stream_content_width() const {
    const int panel =
        effective_wrap_width(wrap_width_hint_, bounds_.width > 0 ? bounds_.width : chat_stream_row_preferred_width(0));
    const ChatStreamLayout column = chat_stream_layout_in_widget(panel);
    return std::max(1, column.content_width);
}

int AssistantMarkdown::markdown_inner_width() const {
    const UiChatRolePrefs prefs = ui_assistant_chat_prefs();
    const int stream_w = stream_content_width();
    const ChatFrameLayout frame = chat_frame_layout(0, stream_w, 8, stream_w, prefs);
    if (prefs.style == UiUserMessageStyle::Messenger) {
        if (ui_assistant_message_fill_background()) {
            return std::max(8, frame.body_w);
        }
        const int pad_x = kBubblePadX;
        return std::max(8, frame.content_w - pad_x * 2);
    }
    if (prefs.style == UiUserMessageStyle::Card) {
        return std::max(8, std::min(48, stream_w - 4));
    }
    return std::max(8, frame.body_w);
}

void AssistantMarkdown::relayout_content() {
    const int inner_width = markdown_inner_width();
    if (!persona_views_.empty()) {
        for (auto& pv : persona_views_) {
            if (pv.view == nullptr) {
                continue;
            }
            const int h = std::max(1, pv.view->content_height());
            pv.view->layout({0, 0, inner_width, h});
            if (!pv.source.empty() && pv.view->content_height() <= 0) {
                pv.view->set_markdown(pv.source);
                pv.view->layout({0, 0, inner_width, std::max(1, pv.view->content_height())});
            }
            pv.cached_height = std::max(1, pv.view->content_height());
        }
        cached_inner_width_ = inner_width;
        mark_layout_dirty();
        mark_dirty();
        return;
    }

    const int height = std::max(1, view_.content_height());
    view_.layout({0, 0, inner_width, height});
    if (!view_.source().empty() && view_.content_height() <= 0) {
        view_.set_markdown(view_.source());
        view_.layout({0, 0, inner_width, std::max(1, view_.content_height())});
    }
    cached_inner_width_ = inner_width;
    cached_height_ = std::max(1, view_.content_height());
    mark_layout_dirty();
    mark_dirty();
}

void AssistantMarkdown::refresh_measure_cache(int inner_width) const {
    inner_width = std::max(8, inner_width);
    if (!persona_views_.empty()) {
        auto& self = const_cast<AssistantMarkdown&>(*this);
        if (inner_width == cached_inner_width_) {
            return;
        }
        for (auto& pv : self.persona_views_) {
            if (pv.view == nullptr) {
                continue;
            }
            int h = std::max(1, pv.view->content_height());
            pv.view->layout({0, 0, inner_width, h});
            if (!pv.source.empty() && pv.view->content_height() <= 0) {
                pv.view->set_markdown(pv.source);
                h = std::max(1, pv.view->content_height());
                pv.view->layout({0, 0, inner_width, h});
            }
            pv.cached_height = std::max(1, pv.view->content_height());
        }
        self.cached_inner_width_ = inner_width;
        return;
    }

    const bool needs_rewrap = !view_.source().empty() && view_.content_height() <= 0;
    if (inner_width == cached_inner_width_ && !needs_rewrap) {
        return;
    }

    auto& self = const_cast<AssistantMarkdown&>(*this);
    int height = std::max(1, self.view_.content_height());
    self.view_.layout({0, 0, inner_width, height});
    if (!self.view_.source().empty() && self.view_.content_height() <= 0) {
        self.view_.set_markdown(self.view_.source());
        height = std::max(1, self.view_.content_height());
        self.view_.layout({0, 0, inner_width, height});
    }
    self.cached_height_ = std::max(1, self.view_.content_height());
    self.cached_inner_width_ = inner_width;
}

tuinator::Size AssistantMarkdown::preferred_size() const {
    if (is_empty()) {
        return {0, 0};
    }
    const UiChatRolePrefs prefs = ui_assistant_chat_prefs();
    const int width =
        chat_stream_row_preferred_width(bounds_.width > 0 ? bounds_.width : (wrap_width_hint_ > 0 ? wrap_width_hint_ : 72));
    refresh_measure_cache(markdown_inner_width());

    if (!persona_views_.empty()) {
        int total_h = 0;
        for (std::size_t i = 0; i < persona_views_.size(); ++i) {
            if (i > 0) {
                total_h += 1; // visual gap between persona blocks
            }
            const auto& pv = persona_views_[i];
            total_h += block_height_for_style(prefs, pv.persona, pv.cached_height, kBubblePadY);
        }
        return {width, std::max(1, total_h)};
    }

    const int height = block_height_for_style(prefs, author_label_, cached_height_, kBubblePadY);
    return {width, std::max(1, height)};
}

void AssistantMarkdown::layout(tuinator::Rect bounds) {
    bounds_ = bounds;
    const int inner_width = markdown_inner_width();
    refresh_measure_cache(inner_width);

    if (!persona_views_.empty()) {
        for (auto& pv : persona_views_) {
            if (pv.view != nullptr) {
                pv.view->layout({0, 0, inner_width, std::max(1, pv.cached_height)});
            }
        }
        return;
    }

    const int height =
        cached_height_ > 0 ? cached_height_ : (bounds.height > 0 ? bounds.height : view_.content_height());
    view_.layout({0, 0, inner_width, std::max(1, height)});
}

void AssistantMarkdown::paint_stream_glow(tuinator::PaintContext& ctx, const tuinator::Rect& inner,
                                          tuinator::Rgb bg) const {
    if (stream_glow_ms_ <= 0 || view_.source().empty()) {
        return;
    }
    const int last_row = std::min(inner.height - 1, view_.content_height() - 1);
    if (last_row < 0) {
        return;
    }
    const std::string& src = view_.source();
    const std::size_t end = src.find_last_not_of(" \n\r\t");
    if (end == std::string::npos) {
        return;
    }
    std::size_t start = src.find_last_of(" \n\r\t", end);
    if (start == std::string::npos) {
        start = 0;
    } else {
        ++start;
    }
    const std::string tail = src.substr(start, end - start + 1);
    if (tail.empty()) {
        return;
    }
    tuinator::Style glow;
    glow.background_rgb = bg;
    glow.foreground_rgb =
        ui_fade_toward(ui_text(), ui_secondary_text(), 1.0 - static_cast<double>(stream_glow_ms_) / 90.0);
    const int tail_w = tuinator::text_display_width(tail);
    const int x = std::max(0, inner.width - tail_w);
    ctx.canvas.draw_text({x, last_row}, tail, glow);
}

void AssistantMarkdown::paint(tuinator::PaintContext& ctx) const {
    if (bounds_.width <= 0 || bounds_.height <= 0 || is_empty()) {
        return;
    }
    ui_fill_widget_bounds(ctx, *this, ui_main_bg());
    const ChatStreamLayout column = chat_stream_layout_in_widget(bounds_.width);
    const int box_x = column.offset_x;
    const int box_w = column.content_width;
    const UiChatRolePrefs prefs = ui_assistant_chat_prefs();
    const int layout_inner = markdown_inner_width();
    refresh_measure_cache(layout_inner);

    const ChatChromeStyles chrome = chat_chrome_styles(ChatMessageRole::Assistant);
    const tuinator::Style& accent = chrome.accent;
    const tuinator::Rgb panel_bg = ui_assistant_message_panel_bg();
    const tuinator::Rgb border_rgb = ui_assistant_message_border_rgb();

    const auto paint_block = [&](int top_y, const std::string& title, const tuinator::MarkdownView& md_view,
                                 int body_rows, bool allow_glow) -> int {
        if (top_y >= bounds_.height) {
            return bounds_.height;
        }
        const int header_min = chat_header_strip_min_width(title, "");
        const int body_text_w = std::max(layout_inner, std::max(1, header_min - 4));
        const ChatFrameLayout frame = chat_frame_layout(box_x, box_w, header_min, body_text_w, prefs);

        const auto paint_markdown_body = [&, panel_bg, allow_glow](tuinator::PaintContext& body_ctx,
                                                                   const ChatFrameLayout& body_frame, int body_top,
                                                                   int rows, const ChatChromeStyles& /*styles*/) {
            body_ctx.with_clip({body_frame.body_x, body_top, body_frame.body_w, rows},
                               [&](tuinator::PaintContext& child_ctx) {
                                   md_view.paint(child_ctx);
                                   if (allow_glow) {
                                       paint_stream_glow(child_ctx, {0, 0, body_frame.body_w, rows}, panel_bg);
                                   }
                               });
        };

        const int block_h = block_height_for_style(prefs, title, body_rows, kBubblePadY);
        const int avail_h = std::min(block_h, bounds_.height - top_y);
        if (avail_h <= 0) {
            return bounds_.height;
        }

        switch (prefs.style) {
            case UiUserMessageStyle::Messenger: {
                if (ui_assistant_message_fill_background()) {
                    if (title.empty()) {
                        paint_chat_framed_panel_fill(ctx, frame, top_y, avail_h, ChatMessageRole::Assistant);
                        paint_markdown_body(ctx, frame, top_y, avail_h, chrome);
                        return top_y + avail_h;
                    }
                    paint_chat_role_framed_message(ctx, top_y, top_y + avail_h, frame, UiUserMessageStyle::Header,
                                                   title, "", chrome, ChatMessageRole::Assistant, body_rows,
                                                   paint_markdown_body);
                    return top_y + avail_h;
                }
                const bool has_title = !title.empty() && top_y < bounds_.height;
                if (has_title) {
                    ctx.canvas.draw_text({frame.frame_x, top_y}, title, accent);
                }
                const int bubble_y = has_title ? top_y + 1 : top_y;
                const int bubble_h = std::max(1, (top_y + avail_h) - bubble_y);
                const tuinator::Rect bubble{frame.frame_x, bubble_y, frame.content_w, bubble_h};
                ui_paint_chat_bubble_panel(ctx, bubble, ui_quick_action_pill_bg(), border_rgb);
                const tuinator::Rect inner{bubble.x + kBubblePadX, bubble.y + kBubblePadY,
                                           std::max(1, bubble.width - kBubblePadX * 2),
                                           std::max(1, bubble.height - kBubblePadY * 2)};
                ctx.with_clip(inner, [&](tuinator::PaintContext& child_ctx) {
                    md_view.paint(child_ctx);
                    if (allow_glow) {
                        paint_stream_glow(child_ctx, inner, panel_bg);
                    }
                });
                return top_y + avail_h;
            }
            case UiUserMessageStyle::Header:
            case UiUserMessageStyle::Cornered: {
                if (prefs.style == UiUserMessageStyle::Header && title.empty()) {
                    if (ui_assistant_message_fill_background()) {
                        paint_chat_framed_panel_fill(ctx, frame, top_y, avail_h, ChatMessageRole::Assistant);
                    }
                    paint_markdown_body(ctx, frame, top_y, avail_h, chrome);
                    return top_y + avail_h;
                }
                paint_chat_role_framed_message(ctx, top_y, top_y + avail_h, frame, prefs.style, title, "", chrome,
                                               ChatMessageRole::Assistant, body_rows, paint_markdown_body);
                return top_y + avail_h;
            }
            case UiUserMessageStyle::Card: {
                const tuinator::Rect card{frame.frame_x, top_y, frame.content_w, avail_h};
                ui_paint_chat_bubble_panel(ctx, card, ui_quick_action_pill_bg(), border_rgb);
                int body_y = top_y + 1;
                if (!title.empty() && body_y < top_y + avail_h - 1) {
                    const tuinator::Style& title_style =
                        ui_assistant_message_fill_background() ? chrome.accent_on_fill : accent;
                    ctx.canvas.draw_text({card.x + 2, body_y}, title, title_style);
                    ++body_y;
                }
                const int body_h = std::max(1, (top_y + avail_h) - body_y - 1);
                ctx.with_clip({card.x + 2, body_y, std::max(1, card.width - 4), body_h},
                              [&](tuinator::PaintContext& child_ctx) {
                                  md_view.paint(child_ctx);
                                  if (allow_glow) {
                                      paint_stream_glow(child_ctx, {0, 0, card.width - 4, body_h}, panel_bg);
                                  }
                              });
                return top_y + avail_h;
            }
            case UiUserMessageStyle::Block: {
                const UiUserBubbleInsets insets = ui_user_bubble_insets();
                const tuinator::Rect panel{frame.frame_x, top_y, frame.content_w, avail_h};
                if (ui_assistant_message_fill_background()) {
                    paint_chat_framed_panel_fill(ctx, frame, panel.y, panel.height, ChatMessageRole::Assistant);
                    ui_paint_chat_bubble_panel(ctx, panel, ui_quick_action_pill_bg(), border_rgb);
                } else {
                    ui_paint_chat_bubble_panel(ctx, panel, ui_quick_action_pill_bg(), border_rgb);
                }
                int ty = panel.y + (ui_corners_flat() ? 0 : 1);
                if (!title.empty() && ty < panel.y + panel.height) {
                    const tuinator::Style& title_style =
                        ui_assistant_message_fill_background() ? chrome.accent_on_fill : accent;
                    ctx.canvas.draw_text({panel.x + insets.pad_x, ty}, title, title_style);
                    ++ty;
                }
                const int body_top = ty;
                const tuinator::Rect inner{panel.x + insets.body_pad_x, body_top,
                                           std::max(1, panel.width - insets.body_pad_x * 2),
                                           std::max(1, panel.y + panel.height - insets.bottom_inset - body_top)};
                ctx.with_clip(inner, [&](tuinator::PaintContext& child_ctx) {
                    md_view.paint(child_ctx);
                    if (allow_glow) {
                        paint_stream_glow(child_ctx, inner, panel_bg);
                    }
                });
                return top_y + avail_h;
            }
            default: {
                if (title.empty()) {
                    if (ui_assistant_message_fill_background()) {
                        paint_chat_framed_panel_fill(ctx, frame, top_y, avail_h, ChatMessageRole::Assistant);
                    }
                    paint_markdown_body(ctx, frame, top_y, avail_h, chrome);
                    return top_y + avail_h;
                }
                paint_chat_role_framed_message(ctx, top_y, top_y + avail_h, frame, UiUserMessageStyle::Header, title,
                                               "", chrome, ChatMessageRole::Assistant, body_rows, paint_markdown_body);
                return top_y + avail_h;
            }
        }
    };

    if (!persona_views_.empty()) {
        int y = 0;
        for (std::size_t i = 0; i < persona_views_.size() && y < bounds_.height; ++i) {
            if (i > 0) {
                ++y; // gap row between persona blocks
            }
            const auto& pv = persona_views_[i];
            if (pv.view == nullptr) {
                continue;
            }
            y = paint_block(y, pv.persona, *pv.view, pv.cached_height, false);
        }
        return;
    }

    paint_block(0, author_label_, view_, std::max(1, view_.content_height()), true);
}
