#pragma once

#include <tuinator/widgets/controls/text_input.hpp>

#include <array>
#include <functional>
#include <string>

class ChatTextInput : public tuinator::TextInput {
  public:
    using QuickKeyHandler = std::function<bool(const tuinator::KeyPress&)>;
    using PasteInterceptHandler = std::function<bool(const std::string& pasted)>;

    ChatTextInput(tuinator::TextInputOptions options, tuinator::Style style, tuinator::Style focused_style);

    void set_value(std::string value);
    void set_model_info(std::string model, std::string provider);
    void set_thinking_mode(std::string mode);
    const std::string& model_label() const { return model_label_; }
    const std::string& provider_label() const { return provider_label_; }
    const std::string& thinking_mode() const { return thinking_label_; }
    void sync_frame_border_style();
    void sync_field_styles(tuinator::Style normal, tuinator::Style focused);
    void apply_stylesheet(const tuinator::StyleResolver& styles) override;
    void set_quick_key_handler(QuickKeyHandler handler);
    /// Runs before bracketed paste is inserted (e.g. image attachments from clipboard).
    void set_paste_intercept(PasteInterceptHandler handler);
    /// When set, runs before normal input handling while focused (e.g. theme picker ↑↓ Esc).
    void set_composer_intercept_key(QuickKeyHandler handler);
    void insert_pasted_text(const std::string& text);
    void set_chrome_busy(bool busy);
    bool chrome_busy() const { return chrome_busy_; }
    void set_recording_state(bool recording, bool speaking);
    void set_recording_visual_mode(bool visual);
    void set_recording_elapsed_seconds(int seconds);
    void push_recording_level(float level);
    bool is_recording() const { return recording_; }
    bool is_speaking() const { return speaking_; }
    bool is_recording_visual() const { return recording_ && recording_visual_; }
    void set_show_border_label(bool show);
    void set_bottom_toolbar_rows(int rows);
    int bottom_toolbar_rows() const { return bottom_toolbar_rows_; }
    void tick_chrome(int dt_ms);
    bool chrome_animating() const { return chrome_busy_; }
    bool needs_caret_animation() const { return is_focused(); }

    bool wants_initial_focus() const override { return true; }

    tuinator::Size preferred_size() const override;
    void layout(tuinator::Rect bounds) override;
    void paint(tuinator::PaintContext& ctx) const override;
    bool handle_event(const tuinator::Event& event) override;

  private:
    void paint_border_label(tuinator::PaintContext& ctx) const;
    void paint_recording_border_label(tuinator::PaintContext& ctx) const;
    void paint_recording_waveform(tuinator::PaintContext& ctx) const;
    void paint_chrome_animation(tuinator::PaintContext& ctx) const;
    void paint_caret(tuinator::PaintContext& ctx) const;
    void note_caret_activity();

    tuinator::TextInputOptions options_;
    int bottom_toolbar_rows_ = 0;
    bool show_border_label_ = true;
    int chrome_anim_ms_ = 0;
    bool chrome_busy_ = false;
    bool recording_ = false;
    bool speaking_ = false;
    bool recording_visual_ = true;
    int recording_elapsed_seconds_ = 0;
    std::array<float, 80> recording_levels_{};
    mutable bool caret_visible_ = true;
    mutable int caret_blink_ms_ = 0;
    mutable int caret_solid_ms_ = 0;
    std::string model_label_;
    std::string thinking_label_;
    std::string provider_label_;
    QuickKeyHandler quick_key_handler_;
    PasteInterceptHandler paste_intercept_;
    QuickKeyHandler composer_intercept_key_;
};
