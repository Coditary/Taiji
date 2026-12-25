#pragma once

#include "speech_mic_button.hpp"
#include "ui_chat_column.hpp"

#include <tuinator/tuinator.hpp>

#include <memory>
#include <string>

/// Composer plus speech mic overlaid at the bottom-right inside the prompt frame.
class ChatInputBar : public tuinator::Widget {
  public:
    void set_composer(std::unique_ptr<tuinator::Widget> composer);
    void set_mic(std::unique_ptr<SpeechMicButton> mic);
    void set_call_button(std::unique_ptr<CallToggleButton> call_button);
    /// Theme picker replaces the prompt; hide mic/extra chrome in the input bar slot.
    void set_suppress_prompt_chrome(bool suppress);
    /// Synchronous subagents are read-only: hide the prompt composer and show a muted notice.
    void set_read_only(bool read_only, std::string notice = "");
    bool is_read_only() const { return read_only_; }

    std::string_view widget_type_name() const override { return "ChatInputBar"; }
    bool captures_keyboard() const override;
    bool has_focused_descendant() const override;

    tuinator::Size preferred_size() const override;
    void layout(tuinator::Rect bounds) override;
    void paint(tuinator::PaintContext& ctx) const override;
    bool handle_event(const tuinator::Event& event) override;
    tuinator::Widget* hit_test(tuinator::Point point) override;
    tuinator::Widget* hit_test_focusable(tuinator::Point point) override;
    void collect_focusable(std::vector<tuinator::Widget*>& out) override;
    void set_on_layout(std::function<void()> callback) override;
    void set_on_dirty(std::function<void(tuinator::Rect)> callback) override;
    void for_each_descendant(const std::function<void(tuinator::Widget*)>& visitor) override;
    void for_each_descendant(const std::function<void(const tuinator::Widget*)>& visitor) const override;

  private:
    std::unique_ptr<CenteredChatColumn> column_;
    std::unique_ptr<SpeechMicButton> mic_;
    std::unique_ptr<CallToggleButton> call_button_;
    bool suppress_prompt_chrome_ = false;
    bool read_only_ = false;
    std::string read_only_notice_;
};
