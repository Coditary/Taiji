#include "chat_input_bar.hpp"

#include "message_composer.hpp"
#include "question_composer.hpp"
#include "speech_mic_button.hpp"
#include "ui_test_ids.hpp"
#include "ui_theme.hpp"

#include <tuinator/render/text.hpp>

#include <algorithm>

namespace {

tuinator::Rect mic_local_bounds(const tuinator::Rect& inner_bounds, const tuinator::Size& mic_size) {
    const int local_x = std::max(1, inner_bounds.width - mic_size.width - 3);
    const int local_y = std::max(1, inner_bounds.height - 2);
    return {inner_bounds.x + local_x, inner_bounds.y + local_y, mic_size.width, 1};
}

tuinator::Rect chat_stream_inner_abs(const tuinator::Rect& host_bounds) {
    const ChatStreamLayout column = chat_stream_layout_in_widget(host_bounds.width);
    return {host_bounds.x + column.offset_x, host_bounds.y, column.content_width, host_bounds.height};
}

} // namespace

void ChatInputBar::set_composer(std::unique_ptr<tuinator::Widget> composer) {
    set_test_id(taiji::ui::test_id::kChatInputBar);
    auto column = std::make_unique<CenteredChatColumn>(std::move(composer));
    column->set_apply_top_pad(false);
    column_ = std::move(column);
    if (on_layout_ && column_ != nullptr) {
        column_->set_on_layout(on_layout_);
    }
    if (on_dirty_ && column_ != nullptr) {
        column_->set_on_dirty(on_dirty_);
    }
}

void ChatInputBar::set_on_layout(std::function<void()> callback) {
    Widget::set_on_layout(std::move(callback));
    if (column_ != nullptr) {
        column_->set_on_layout(on_layout_);
    }
}

void ChatInputBar::set_on_dirty(std::function<void(tuinator::Rect)> callback) {
    Widget::set_on_dirty(std::move(callback));
    if (column_ != nullptr) {
        column_->set_on_dirty(on_dirty_);
    }
    if (mic_ != nullptr) {
        mic_->set_on_dirty(on_dirty_);
    }
    if (call_button_ != nullptr) {
        call_button_->set_on_dirty(on_dirty_);
    }
}

void ChatInputBar::set_mic(std::unique_ptr<SpeechMicButton> mic) {
    mic_ = std::move(mic);
    if (mic_ != nullptr) {
        mic_->set_test_id(taiji::ui::test_id::kSpeechMic);
    }
}

void ChatInputBar::set_call_button(std::unique_ptr<CallToggleButton> call_button) {
    call_button_ = std::move(call_button);
    if (call_button_ != nullptr) {
        call_button_->set_test_id(taiji::ui::test_id::kCallToggle);
    }
}

bool ChatInputBar::captures_keyboard() const {
    if (read_only_) {
        return false;
    }
    if (column_ == nullptr || column_->content() == nullptr) {
        return false;
    }
    const auto* prompt = dynamic_cast<const ComposerSwitch*>(column_->content());
    return prompt != nullptr && prompt->showing_question();
}

bool ChatInputBar::has_focused_descendant() const {
    if (read_only_) {
        return false;
    }
    return column_ != nullptr && column_->has_focused_descendant();
}

void ChatInputBar::set_suppress_prompt_chrome(bool suppress) {
    if (suppress_prompt_chrome_ == suppress) {
        return;
    }
    suppress_prompt_chrome_ = suppress;
    mark_layout_dirty();
    mark_dirty();
}

void ChatInputBar::set_read_only(bool read_only, std::string notice) {
    if (read_only_ == read_only && read_only_notice_ == notice) {
        return;
    }
    read_only_ = read_only;
    read_only_notice_ = std::move(notice);
    mark_layout_dirty();
    mark_dirty();
}

tuinator::Size ChatInputBar::preferred_size() const {
    const int width = bounds_.width > 0 ? bounds_.width : kChatStreamMaxCols;
    if (read_only_) {
        return {width, 1};
    }
    const int bottom_pad = suppress_prompt_chrome_ ? 0 : 1;
    int height = suppress_prompt_chrome_ ? 0 : 3;
    if (column_ != nullptr) {
        height = std::max(height, column_->preferred_size().height);
    }
    return {width, height + bottom_pad};
}

void ChatInputBar::layout(tuinator::Rect bounds) {
    bounds_ = bounds;
    if (read_only_) {
        const tuinator::Rect hidden{bounds_.x, bounds_.y, 0, 0};
        if (column_ != nullptr) {
            column_->layout(hidden);
            column_->for_each_descendant([&](tuinator::Widget* w) {
                if (auto* mc = dynamic_cast<MessageComposer*>(w); mc != nullptr && mc->text_input() != nullptr) {
                    mc->text_input()->layout(hidden);
                }
            });
        }
        if (mic_ != nullptr) {
            mic_->layout(hidden);
        }
        if (call_button_ != nullptr) {
            call_button_->layout(hidden);
        }
        return;
    }
    const int bottom_pad = (!suppress_prompt_chrome_ && bounds_.height > 1) ? 1 : 0;
    const tuinator::Rect col_bounds{bounds_.x, bounds_.y, bounds_.width, std::max(0, bounds_.height - bottom_pad)};
    if (column_ != nullptr) {
        column_->layout(col_bounds);
    }
    QuestionComposer* question = column_ != nullptr ? active_question_in(column_.get()) : nullptr;
    if (question != nullptr && question->is_active()) {
        if (mic_ != nullptr) {
            mic_->layout({0, 0, 0, 0});
        }
        if (call_button_ != nullptr) {
            call_button_->layout({0, 0, 0, 0});
        }
        return;
    }

    if (mic_ != nullptr) {
        if (suppress_prompt_chrome_ || bounds_.width <= 0 || bounds_.height <= 0) {
            mic_->layout({0, 0, 0, 0});
            if (call_button_ != nullptr) {
                call_button_->layout({0, 0, 0, 0});
            }
        } else {
            const tuinator::Rect inner = chat_stream_inner_abs(bounds_);
            if (inner.width > 2 && inner.height > 2) {
                MessageComposer* mc = nullptr;
                if (column_ != nullptr) {
                    column_->for_each_descendant([&](tuinator::Widget* w) {
                        if (mc == nullptr) {
                            mc = dynamic_cast<MessageComposer*>(w);
                        }
                    });
                }
                if (mc != nullptr && mc->is_call_active()) {
                    mic_->layout({0, 0, 0, 0});
                    if (call_button_ != nullptr) {
                        call_button_->layout({0, 0, 0, 0});
                    }
                } else {
                    mic_->set_compact_recording(mc != nullptr && mc->is_recording_visual());
                    const tuinator::Size mic_size = mic_->preferred_size();
                    tuinator::Rect mic_rect{};
                    if (mc != nullptr) {
                        const tuinator::Rect send_b = mc->submit_bounds();
                        if (send_b.width > 0 && send_b.height > 0) {
                            const int mic_x = std::max(inner.x + 2, send_b.x - mic_size.width - 1);
                            mic_rect = {mic_x, send_b.y, mic_size.width, 1};
                        } else {
                            mic_rect = mic_local_bounds(inner, mic_size);
                        }
                    } else {
                        mic_rect = mic_local_bounds(inner, mic_size);
                    }
                    mic_->layout(mic_rect);
                    if (call_button_ != nullptr) {
                        const tuinator::Size call_size = call_button_->preferred_size();
                        const int call_x = std::max(inner.x + 2, mic_rect.x - call_size.width - 1);
                        call_button_->layout({call_x, mic_rect.y, call_size.width, 1});
                    }
                }
            } else {
                mic_->layout({0, 0, 0, 0});
                if (call_button_ != nullptr) {
                    call_button_->layout({0, 0, 0, 0});
                }
            }
        }
    }
}

void ChatInputBar::paint(tuinator::PaintContext& ctx) const {
    if (bounds_.width > 0 && bounds_.height > 0) {
        paint_bounds_background(ctx, ui_main_panel_style());
    }
    if (read_only_) {
        const std::string text = read_only_notice_.empty()
                                     ? "Read-only subagent · Esc to return"
                                     : read_only_notice_;
        const int w = tuinator::text_display_width(text);
        const int x = std::max(0, (bounds_.width - w) / 2);
        tuinator::Style s = ui_main_panel_style();
        s.foreground_rgb = ui_secondary_text();
        s.dim = true;
        const std::size_t bytes = tuinator::text_byte_length_for_width(text, std::max(0, bounds_.width - x));
        if (bytes > 0) {
            ctx.canvas.draw_text({x, 0}, text.substr(0, bytes), s);
        }
        return;
    }
    if (column_ != nullptr) {
        column_->paint(ctx);
    }
    if (!suppress_prompt_chrome_ && call_button_ != nullptr && call_button_->bounds().width > 0 &&
        call_button_->bounds().height > 0) {
        const tuinator::Rect local{
            call_button_->bounds().x - bounds_.x,
            call_button_->bounds().y - bounds_.y,
            call_button_->bounds().width,
            call_button_->bounds().height,
        };
        ctx.with_clip(local, [&](tuinator::PaintContext& call_ctx) { call_button_->paint(call_ctx); });
    }
    if (!suppress_prompt_chrome_ && mic_ != nullptr && mic_->bounds().width > 0 && mic_->bounds().height > 0) {
        const tuinator::Rect local{
            mic_->bounds().x - bounds_.x,
            mic_->bounds().y - bounds_.y,
            mic_->bounds().width,
            mic_->bounds().height,
        };
        ctx.with_clip(local, [&](tuinator::PaintContext& mic_ctx) { mic_->paint(mic_ctx); });
    }
    if (column_ != nullptr) {
        MessageComposer* mc = nullptr;
        column_->for_each_descendant([&](tuinator::Widget* w) {
            if (mc == nullptr) {
                mc = dynamic_cast<MessageComposer*>(w);
            }
        });
        if (mc != nullptr && !mc->overlay_hosted_externally() && mc->has_floating_overlay_open()) {
            mc->paint_floating_overlay(ctx, bounds_);
        }
    }
}

bool ChatInputBar::handle_event(const tuinator::Event& event) {
    if (read_only_) {
        return false;
    }
    if (column_ != nullptr) {
        MessageComposer* mc = nullptr;
        column_->for_each_descendant([&](tuinator::Widget* w) {
            if (mc == nullptr) {
                mc = dynamic_cast<MessageComposer*>(w);
            }
        });
        if (mc != nullptr && !mc->overlay_hosted_externally() && mc->has_floating_overlay_open()) {
            if (mc->handle_floating_overlay_event(event)) {
                mark_dirty();
                return true;
            }
        }
    }
    if (call_button_ != nullptr && call_button_->handle_event(event)) {
        return true;
    }
    if (mic_ != nullptr && mic_->handle_event(event)) {
        return true;
    }
    if (column_ != nullptr) {
        return column_->handle_event(event);
    }
    return false;
}

tuinator::Widget* ChatInputBar::hit_test(tuinator::Point point) {
    if (read_only_) {
        return bounds_.contains(point) ? this : nullptr;
    }
    if (column_ != nullptr) {
        MessageComposer* mc = nullptr;
        column_->for_each_descendant([&](tuinator::Widget* w) {
            if (mc == nullptr) {
                mc = dynamic_cast<MessageComposer*>(w);
            }
        });
        if (mc != nullptr && !mc->overlay_hosted_externally() && mc->has_floating_overlay_open()) {
            if (tuinator::Widget* hit = mc->floating_overlay_hit_test(point)) {
                return hit;
            }
        }
    }
    if (call_button_ != nullptr) {
        if (tuinator::Widget* hit = call_button_->hit_test(point)) {
            return hit;
        }
    }
    if (mic_ != nullptr) {
        if (tuinator::Widget* hit = mic_->hit_test(point)) {
            return hit;
        }
    }
    if (column_ != nullptr) {
        return column_->hit_test(point);
    }
    return nullptr;
}

tuinator::Widget* ChatInputBar::hit_test_focusable(tuinator::Point point) {
    if (read_only_) {
        return nullptr;
    }
    if (column_ != nullptr) {
        return column_->hit_test_focusable(point);
    }
    return nullptr;
}

void ChatInputBar::collect_focusable(std::vector<tuinator::Widget*>& out) {
    if (read_only_) {
        return;
    }
    if (column_ != nullptr) {
        column_->collect_focusable(out);
    }
}

void ChatInputBar::for_each_descendant(const std::function<void(tuinator::Widget*)>& visitor) {
    if (column_ != nullptr) {
        visitor(column_.get());
        column_->for_each_descendant(visitor);
    }
    if (call_button_ != nullptr) {
        visitor(call_button_.get());
        call_button_->for_each_descendant(visitor);
    }
    if (mic_ != nullptr) {
        visitor(mic_.get());
        mic_->for_each_descendant(visitor);
    }
    Widget::for_each_descendant(visitor);
}

void ChatInputBar::for_each_descendant(const std::function<void(const tuinator::Widget*)>& visitor) const {
    if (column_ != nullptr) {
        visitor(column_.get());
        column_->for_each_descendant(visitor);
    }
    if (call_button_ != nullptr) {
        visitor(call_button_.get());
        call_button_->for_each_descendant(visitor);
    }
    if (mic_ != nullptr) {
        visitor(mic_.get());
        mic_->for_each_descendant(visitor);
    }
    Widget::for_each_descendant(visitor);
}
