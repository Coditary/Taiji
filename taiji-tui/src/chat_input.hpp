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

    enum class CallState { Idle, Listening, Transcribing, Thinking, Speaking };
    void set_call_state(bool active, CallState state, bool muted);
    void set_call_elapsed_seconds(int seconds);
    void set_call_caption(std::string caption);
    bool is_call_active() const { return call_active_; }
    bool call_muted() const { return call_muted_; }
    CallState call_state() const { return call_state_; }
    void set_show_border_label(bool show);
    void set_top_border_junctions(int left_col, int right_col);
    void set_bottom_toolbar_rows(int rows);
    int bottom_toolbar_rows() const { return bottom_toolbar_rows_; }
    void set_suppress_frame_chrome(bool suppress);
    void set_plan_mode_border(bool enabled) { plan_mode_border_ = enabled; }
    void tick_chrome(int dt_ms);
    bool chrome_animating() const { return chrome_busy_ || call_active_; }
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
    void paint_call_border_labels(tuinator::PaintContext& ctx) const;
    void paint_call_body(tuinator::PaintContext& ctx) const;
    tuinator::Rgb call_border_color() const;
    void paint_chrome_animation(tuinator::PaintContext& ctx) const;
    void paint_caret(tuinator::PaintContext& ctx) const;
    void note_caret_activity();

    tuinator::TextInputOptions options_;
    int bottom_toolbar_rows_ = 0;
    bool suppress_frame_chrome_ = false;
    bool plan_mode_border_ = false;
    bool show_border_label_ = true;
    int top_junction_left_ = -1;
    int top_junction_right_ = -1;
    int chrome_anim_ms_ = 0;
    bool chrome_busy_ = false;
    bool recording_ = false;
    bool speaking_ = false;
    bool recording_visual_ = true;
    int recording_elapsed_seconds_ = 0;
    std::array<float, 80> recording_levels_{};
    bool call_active_ = false;
    bool call_muted_ = false;
    CallState call_state_ = CallState::Idle;
    int call_elapsed_seconds_ = 0;
    std::string call_caption_;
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

void paint_composer_frame_chrome(tuinator::PaintContext& ctx, int w, int h, bool focused,
                                 bool recording = false, bool speaking = false,
                                 std::optional<tuinator::Rgb> border_override = std::nullopt);
