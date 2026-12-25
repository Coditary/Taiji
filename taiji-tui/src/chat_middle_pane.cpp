#include "chat_middle_pane.hpp"

#include "chat_message.hpp"
#include "ui_chat_column.hpp"
#include "ui_navigation.hpp"
#include "ui_theme.hpp"

#include <tuinator/render/scrollbar/core.hpp>
#include <tuinator/render/text.hpp>
#include <tuinator/widgets/containers/scroll_view.hpp>

namespace {

constexpr int kStickyUserBodyLines = 3;

int chat_scroll_viewport_width(const tuinator::ScrollView& scroll) {
    const int w = scroll.bounds().width;
    const int h = scroll.bounds().height;
    if (w <= 0 || h <= 0) {
        return w;
    }
    if (scroll.max_scroll_y() <= 0) {
        return w;
    }
    const int content_height = scroll.max_scroll_y() + h;
    const tuinator::ScrollbarMetrics metrics = tuinator::compute_scrollbar_metrics(
        w, h, w, content_height, scroll.options().scrollbars.config);
    return metrics.viewport_width > 0 ? metrics.viewport_width : w;
}

} // namespace

ChatMiddlePane::ChatMiddlePane(std::unique_ptr<tuinator::Widget> empty_state,
                               std::unique_ptr<tuinator::Widget> chat_scroll)
    : empty_state_(std::move(empty_state)), chat_scroll_(std::move(chat_scroll)) {}

void ChatMiddlePane::set_show_empty(bool show) {
    if (show_empty_ == show) {
        return;
    }
    show_empty_ = show;
    mark_layout_dirty();
    mark_dirty();
}

void ChatMiddlePane::set_top_banner(std::string text) {
    if (top_banner_ == text) {
        return;
    }
    top_banner_ = std::move(text);
    mark_layout_dirty();
    mark_dirty();
}

void ChatMiddlePane::set_sticky_user_message_enabled(bool enabled) {
    if (sticky_user_message_enabled_ == enabled) {
        return;
    }
    sticky_user_message_enabled_ = enabled;
    mark_layout_dirty();
    mark_dirty();
}

void ChatMiddlePane::set_sticky_user_resolver(std::function<const ChatMessage*()> resolver) {
    sticky_user_resolver_ = std::move(resolver);
    mark_dirty();
}

int ChatMiddlePane::sticky_overlay_height() const {
    if (show_empty_ || !sticky_user_message_enabled_ || sticky_user_resolver_ == nullptr) {
        return 0;
    }
    const ChatMessage* sticky = sticky_user_resolver_();
    if (sticky == nullptr) {
        return 0;
    }
    return sticky->sticky_preview_height(kStickyUserBodyLines);
}

tuinator::Size ChatMiddlePane::preferred_size() const {
    int height = 8;
    if (show_empty_ && empty_state_ != nullptr) {
        height = std::max(height, empty_state_->preferred_size().height);
    } else if (chat_scroll_ != nullptr) {
        height = std::max(height, chat_scroll_->preferred_size().height);
    }
    return {0, height};
}

void ChatMiddlePane::layout(tuinator::Rect bounds) {
    bounds_ = bounds;
    const int banner_h = (!top_banner_.empty() && bounds.height > 1) ? 1 : 0;
    const tuinator::Rect content_bounds{bounds.x, bounds.y + banner_h, bounds.width,
                                        std::max(0, bounds.height - banner_h)};
    const tuinator::Rect hidden{bounds.x, bounds.y, 0, 0};
    if (show_empty_) {
        if (empty_state_ != nullptr) {
            empty_state_->layout(content_bounds);
        }
        if (chat_scroll_ != nullptr) {
            chat_scroll_->layout(hidden);
        }
    } else {
        if (empty_state_ != nullptr) {
            empty_state_->layout(hidden);
        }
        if (chat_scroll_ != nullptr) {
            // Keep the scroll viewport at full height so the scrollbar thumb size stays stable
            // while sticky is painted as an overlay (not by shrinking this widget).
            chat_scroll_->layout(content_bounds);
        }
    }
}

void ChatMiddlePane::paint(tuinator::PaintContext& ctx) const {
    if (bounds_.width <= 0 || bounds_.height <= 0) {
        return;
    }
    paint_bounds_background(ctx, ui_main_panel_style());
    const int banner_h = (!top_banner_.empty() && bounds_.height > 1) ? 1 : 0;
    if (banner_h > 0) {
        const ChatStreamLayout col = chat_stream_layout_in_widget(bounds_.width);
        const std::string label = " " + top_banner_ + " ";
        const int label_w = tuinator::text_display_width(label);
        const int col_w = std::max(label_w, col.content_width);
        const int col_x = std::min(col.offset_x, std::max(0, bounds_.width - col_w));
        const int left_dash = std::max(0, (col_w - label_w) / 2);
        const int right_dash = std::max(0, col_w - label_w - left_dash);
        tuinator::Style line_style = ui_main_panel_style();
        line_style.foreground_rgb = ui_border_chrome();
        tuinator::Style text_style = ui_main_panel_style();
        text_style.foreground_rgb = ui_secondary_text();
        text_style.dim = true;
        int x = col_x;
        if (left_dash > 0) {
            std::string dashes;
            dashes.reserve(static_cast<std::size_t>(left_dash) * 3);
            for (int i = 0; i < left_dash; ++i) {
                dashes += "─";
            }
            ctx.canvas.draw_text({x, 0}, dashes, line_style);
            x += left_dash;
        }
        const std::size_t bytes = tuinator::text_byte_length_for_width(label, std::max(0, bounds_.width - x));
        if (bytes > 0) {
            const std::string drawn = label.substr(0, bytes);
            ctx.canvas.draw_text({x, 0}, drawn, text_style);
            x += tuinator::text_display_width(drawn);
        }
        if (right_dash > 0 && x < bounds_.width) {
            const int count = std::min(right_dash, bounds_.width - x);
            std::string dashes;
            dashes.reserve(static_cast<std::size_t>(count) * 3);
            for (int i = 0; i < count; ++i) {
                dashes += "─";
            }
            ctx.canvas.draw_text({x, 0}, dashes, line_style);
        }
    }
    if (show_empty_ && empty_state_ != nullptr) {
        const tuinator::Rect local{
            empty_state_->bounds().x - bounds_.x,
            empty_state_->bounds().y - bounds_.y,
            empty_state_->bounds().width,
            empty_state_->bounds().height,
        };
        ctx.with_clip(local, [&](tuinator::PaintContext& child_ctx) { empty_state_->paint(child_ctx); });
        return;
    }

    const int sticky_h = sticky_overlay_height();
    auto* scroll_view = dynamic_cast<tuinator::ScrollView*>(chat_scroll_.get());

    ui_paint_vim_focus_accent(ctx, UiFocusPane::Chat, bounds_.height);

    if (chat_scroll_ != nullptr) {
        const tuinator::Rect local{
            chat_scroll_->bounds().x - bounds_.x,
            chat_scroll_->bounds().y - bounds_.y,
            chat_scroll_->bounds().width,
            chat_scroll_->bounds().height,
        };
        ctx.with_clip(local, [&](tuinator::PaintContext& child_ctx) { chat_scroll_->paint(child_ctx); });
    }

    if (sticky_h <= 0 || !sticky_user_message_enabled_ || sticky_user_resolver_ == nullptr) {
        return;
    }
    const ChatMessage* sticky = sticky_user_resolver_();
    if (sticky == nullptr) {
        return;
    }

    const int content_w =
        scroll_view != nullptr ? chat_scroll_viewport_width(*scroll_view) : bounds_.width;
    const int sticky_w = std::max(0, std::min(content_w, bounds_.width));
    ctx.with_clip({0, banner_h, sticky_w, sticky_h}, [&](tuinator::PaintContext& sticky_ctx) {
        sticky->paint_sticky_preview(sticky_ctx, sticky_w, kStickyUserBodyLines);
    });
}

bool ChatMiddlePane::handle_event(const tuinator::Event& event) {
    tuinator::Widget* target = show_empty_ ? empty_state_.get() : chat_scroll_.get();
    if (target == nullptr) {
        return false;
    }
    return target->handle_event(event);
}

tuinator::Widget* ChatMiddlePane::hit_test(tuinator::Point point) {
    if (!bounds_.contains(point)) {
        return nullptr;
    }
    tuinator::Widget* target = show_empty_ ? empty_state_.get() : chat_scroll_.get();
    if (target == nullptr) {
        return this;
    }
    return target->hit_test(point);
}

tuinator::Widget* ChatMiddlePane::hit_test_focusable(tuinator::Point point) {
    if (!bounds_.contains(point)) {
        return nullptr;
    }
    if (show_empty_) {
        return nullptr;
    }
    if (chat_scroll_ != nullptr) {
        return chat_scroll_->hit_test_focusable(point);
    }
    return nullptr;
}

void ChatMiddlePane::collect_focusable(std::vector<tuinator::Widget*>& out) {
    if (!show_empty_ && chat_scroll_ != nullptr) {
        chat_scroll_->collect_focusable(out);
    }
}
