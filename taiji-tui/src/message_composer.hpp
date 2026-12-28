#pragma once

#include "chat_input.hpp"
#include "left_label.hpp"
#include "composer_attachments.hpp"
#include "composer_image_clipboard.hpp"
#include "composer_palette.hpp"
#include "composer_actor_picker.hpp"
#include "composer_fuzzy_picker.hpp"
#include "composer_model_picker.hpp"
#include "composer_thinking_picker.hpp"
#include "composer_theme_picker.hpp"
#include "composer_workspace.hpp"
#include "ui_theme.hpp"

#include <tuinator/tuinator.hpp>

#include <cstdint>
#include <functional>
#include <memory>
#include <mutex>
#include <string>
#include <vector>

/// One dynamic or enum completion entry for a slash command argument (e.g. `/settings › scope`).
struct SlashCommandArgOption {
    std::string value;
    std::string description;
    std::string source_tag;
    std::string meta;
    bool is_divider = false;
    std::string insert_value;
};

/// Lightweight skill metadata passed from host context for `/skills` autocomplete.
struct SkillCompletionEntry {
    std::string name;
    std::string description;
    std::string scope;
    bool disabled = false;
};

/// Model or provider row for `/model` Stage-2 autocomplete.
struct ModelCompletionEntry {
    std::string id;
    std::string label;
    std::string provider_id;
    std::string provider_label;
    bool is_provider = false;
};

/// Declarative command spec powering Stage 1 (commands) and Stage 2 (argument) autocomplete.
struct SlashCommandSpec {
    std::string name;
    std::string args;
    std::string arg_label;
    std::string description;
    std::string source_tag;
    std::string meta;
    std::function<std::vector<SlashCommandArgOption>()> arg_provider;
};

struct MessageComposerHostContext {
    uint64_t taiji_handle = 0;
    std::string work_dir;
    GitWorkspaceStatus git{};
    std::vector<std::string> skills;
    std::vector<SkillCompletionEntry> skill_entries;
    std::vector<std::string> pack_mentions;
    std::vector<std::string> local_packs;
    std::vector<std::string> global_packs;
    bool clipboard_has_image = false;
    std::vector<std::string> template_mentions;
    std::vector<std::string> mcp_servers;
    std::vector<std::string> mcp_enabled;
    std::string model;
    std::string provider;
    std::vector<ModelCompletionEntry> model_entries;
    std::vector<std::string> thinking_levels;
};

class MessageComposer : public tuinator::Widget {
  public:
    using SubmitHandler = std::function<void(const std::string& composed_text)>;
    using HostContextProvider = std::function<MessageComposerHostContext()>;

    MessageComposer(tuinator::TextInputOptions input_options, tuinator::Style style, tuinator::Style focused_style,
                    tuinator::Theme theme);

    ChatTextInput* text_input() { return input_.get(); }
    const std::vector<ComposerChip>& chips() const { return chips_; }
    const std::vector<ComposerImageAttachment>& image_attachments() const { return image_attachments_; }
    const std::string& pending_chain_of_thought() const { return pending_cot_; }
    const std::vector<std::string>& pending_mcp_enabled() const { return pending_mcp_enabled_; }

    void set_on_submit(SubmitHandler handler);
    void set_on_cancel(std::function<void()> handler);
    void set_on_open_model_picker(std::function<void()> handler);
    void set_on_call_mute(std::function<void()> handler);
    void set_on_call_hangup(std::function<void()> handler);
    bool is_recording_visual() const;
    bool is_call_active() const;
    void set_host_context(HostContextProvider provider);
    void set_on_palette_open_changed(std::function<void(bool)> handler);
    void set_on_theme_preview(std::function<void(const std::string& theme_id)> handler);
    void set_on_theme_picked(std::function<void(const std::string& theme_id)> handler);
    void set_on_model_picked(std::function<void(const std::string& model_id)> handler);
    void set_on_thinking_picked(std::function<void(const std::string& level)> handler);
    /// Shortcut that opens the theme picker. Pressing it again closes the picker.
    void set_theme_picker_shortcut(std::string shortcut);
    void set_on_image_preview(std::function<void(const tuinator::TerminalImage&, const std::string& caption)> handler);

    void open_theme_picker(const std::string& active_theme_id);
    void close_theme_picker(bool commit);
    void open_model_picker(std::vector<ComposerFuzzyPickerItem> items, const std::string& active_model_id);
    void close_model_picker(bool commit);
    void open_thinking_picker(std::vector<ComposerFuzzyPickerItem> items, const std::string& active_level);
    void close_thinking_picker(bool commit);
    bool is_theme_picker_open() const { return theme_picker_.is_open(); }
    bool is_model_picker_open() const { return model_picker_.is_open(); }
    bool is_thinking_picker_open() const { return thinking_picker_.is_open(); }
    bool is_actor_picker_open() const { return actor_picker_.is_open(); }
    bool is_slash_picker_open() const { return slash_picker_.is_open(); }
    bool is_palette_open() const { return palette_.is_open(); }
    bool is_composer_overlay_open() const {
        return palette_.is_open() || theme_picker_.is_open() || actor_picker_.is_open() ||
               slash_picker_.is_open() || model_picker_.is_open() || thinking_picker_.is_open();
    }
    bool route_palette_key(const tuinator::KeyPress& key);
    /// Theme-picker list navigation (also used from global key preprocess while the overlay is open).
    bool route_theme_picker_key(const tuinator::KeyPress& key);
    bool route_model_picker_key(const tuinator::KeyPress& key);
    bool route_thinking_picker_key(const tuinator::KeyPress& key);
    /// Letters and backspace edit the prompt query even when the text field is not focused yet.
    bool insert_picker_query_key(const tuinator::KeyPress& key);
    void register_slash_command(SlashCommandSpec spec);
    void activate_plan_mode();
    void set_plan_mode(bool enabled, bool plan_ready = false);
    bool plan_mode() const { return plan_mode_; }
    /// Current agent name painted on the top-left of the prompt frame.
    void set_agent_label(std::string label);
    const std::string& agent_label() const { return agent_label_; }
    void set_on_plan_handoff(std::function<void(const std::string&)> handler);
    bool route_plan_handoff_key(const tuinator::KeyPress& key);
    bool route_actor_picker_key(const tuinator::KeyPress& key);
    bool route_slash_picker_key(const tuinator::KeyPress& key);
    static bool theme_picker_navigation_key(const tuinator::KeyPress& key);

    void tick(int dt_ms);
    void clear_after_send();
    void sync_field_styles(tuinator::Style normal, tuinator::Style focused);
    void notify_input_changed(const std::string& value);
    /// Updates default input placeholder from the active UI locale (skips theme-picker filter mode).
    void refresh_locale_strings();

    /// Ctrl+V: clipboard image first, otherwise OS text paste (Tuinator swallows bare Ctrl+V).
    bool try_paste_shortcut(const tuinator::KeyPress& key);

    using VimKeyIntercept = std::function<bool(const tuinator::KeyPress&)>;
    void set_vim_key_intercept(VimKeyIntercept handler);

    std::string_view widget_type_name() const override { return "MessageComposer"; }

    tuinator::Size preferred_size() const override;
    void layout(tuinator::Rect bounds) override;
    void paint(tuinator::PaintContext& ctx) const override;
    bool handle_event(const tuinator::Event& event) override;
    tuinator::Widget* hit_test(tuinator::Point point) override;
    tuinator::Widget* hit_test_focusable(tuinator::Point point) override;
    void collect_focusable(std::vector<tuinator::Widget*>& out) override;
    void for_each_descendant(const std::function<void(tuinator::Widget*)>& visitor) override;
    void for_each_descendant(const std::function<void(const tuinator::Widget*)>& visitor) const override;
    tuinator::Rect plus_bounds() const;
    tuinator::Rect model_trigger_bounds() const;
    tuinator::Rect submit_bounds() const;
    tuinator::Rect call_mute_bounds() const;
    tuinator::Rect call_hangup_bounds() const;
    tuinator::Rect tool_pill_bounds(std::size_t tool_index) const;
    tuinator::Rect attach_chip_bounds(std::size_t attach_index) const;
    tuinator::Rect image_attachment_bounds(std::size_t index) const;
    tuinator::Rect prompt_frame_bounds() const;
    tuinator::Rect palette_panel_bounds() const;

    /// When hosted by AppShell, the floating + menu is painted & routed above the entire shell.
    void set_overlay_hosted_externally(bool hosted);
    bool overlay_hosted_externally() const { return overlay_hosted_externally_; }
    bool has_floating_overlay_open() const { return palette_.is_open(); }
    void paint_floating_overlay(tuinator::PaintContext& ctx, tuinator::Rect host_bounds) const;
    bool handle_floating_overlay_event(const tuinator::Event& event);
    tuinator::Widget* floating_overlay_hit_test(tuinator::Point point);

    void set_on_pick_attach_file(std::function<std::string()> handler);
    void set_on_pick_attach_folder(std::function<std::string()> handler);
    void set_on_pick_attach_image(std::function<std::string()> handler);
    void set_on_request_async_pick(std::function<void(const std::string& kind)> handler);
    void set_on_attach_error(std::function<void(const std::string&)> handler);
    void set_on_attachments_changed(std::function<void()> handler);
    void set_async_image_attach(bool enabled) { async_image_attach_ = enabled; }
    bool attach_file_path(const std::string& path);
    bool attach_folder_path(const std::string& path);
    bool attach_image_path(const std::string& path);
    bool attach_image_path_async(const std::string& path);
    bool poll_async_image_loads();
    void add_image_attachment(tuinator::TerminalImage image, std::string label, std::string source_path = {},
                              std::uint64_t size_bytes = 0);
    bool has_focused_descendant() const override;
    bool wants_initial_focus() const override { return true; }
    bool captures_keyboard() const override {
        return palette_.is_open() || theme_picker_.is_open() || actor_picker_.is_open() ||
               model_picker_.is_open() || thinking_picker_.is_open();
    }

  private:
    void open_palette_with_trigger(const std::string& filter);
    void close_palette();
    void rebuild_palette_rows(const std::string& filter);
    void handle_palette_select(const std::string& row_id);
    void add_chip(ComposerChip chip);
    void toggle_tool_chip(ComposerChip chip);
    void remove_chip_at(std::size_t index);
    std::vector<std::size_t> tool_chip_indices() const;
    std::vector<std::size_t> attach_chip_indices() const;
    int tool_pills_total_width() const;
    int model_trigger_width_for(int max_avail) const;
    bool has_chip(ComposerChipKind kind, const std::string& id) const;
    void paint_chips(tuinator::PaintContext& ctx, tuinator::Rect area) const;
    void paint_tool_pills(tuinator::PaintContext& ctx, tuinator::Rect input_area, int toolbar_y,
                          tuinator::Rgb surface_bg) const;
    void paint_image_attachments(tuinator::PaintContext& ctx, tuinator::Rect area) const;
    bool try_import_clipboard_image();
    bool try_consume_pasted_text(const std::string& pasted);
    bool try_consume_paste_event(const std::string& pasted);
    bool image_attachment_hit(tuinator::Point global, std::size_t* index, bool* remove_button) const;
    tuinator::Rect image_attachment_chip_bounds(std::size_t index) const;
    int image_attachment_bar_height() const;
    void paint_plus_button(tuinator::PaintContext& ctx, tuinator::Rect area) const;
    void paint_toolbar(tuinator::PaintContext& ctx, tuinator::Rect input_area) const;
    void paint_agent_border_label(tuinator::PaintContext& ctx) const;
    void trigger_submit_or_cancel();
    std::string submit_button_label() const;
    bool plus_hit(tuinator::Point local) const;
    bool model_trigger_hit(tuinator::Point local) const;
    bool submit_hit(tuinator::Point local) const;
    void sync_trigger_from_input();
    void sync_actor_mention_from_input();
    void sync_slash_picker_from_input();
    void update_slash_picker_for_input(const std::string& value);
    void sync_palette_key_intercept();
    void rebuild_actor_picker_entries();
    void close_actor_picker();
    void close_slash_picker();
    void confirm_actor_picker_selection();
    void confirm_slash_picker_selection();
    void confirm_model_picker_selection();
    void confirm_thinking_picker_selection();
    void confirm_theme_picker_selection();
    void restore_stashed_input(bool restore_model = true);
    std::string read_file_snippet(const std::string& rel_path) const;
    tuinator::Rect stream_bounds(const tuinator::Rect& bounds) const;

    std::unique_ptr<ChatTextInput> input_;
    std::string agent_label_;
    LeftLabel plan_badge_mark_{"Plan", {}};
    LeftLabel plan_handoff_mark_{"Approve & execute", {}};
    bool plan_mode_ = false;
    bool plan_ready_ = false;
    std::function<void(const std::string&)> on_plan_handoff_;
    ComposerPalette palette_;
    ComposerThemePicker theme_picker_;
    ComposerActorPicker actor_picker_;
    ComposerFuzzyPicker slash_picker_;
    ComposerModelPicker model_picker_;
    ComposerThinkingPicker thinking_picker_;
    std::vector<ComposerChip> chips_;
    std::vector<ComposerImageAttachment> image_attachments_;
    int next_image_id_ = 1;
    HostContextProvider host_context_;
    SubmitHandler on_submit_;
    std::function<void()> on_cancel_;
    std::function<void()> on_open_model_picker_;
    std::function<void()> on_call_mute_;
    std::function<void()> on_call_hangup_;
    bool plus_hover_ = false;
    bool model_hover_ = false;
    bool submit_hover_ = false;
    bool call_mute_hover_ = false;
    bool call_hangup_hover_ = false;
    int hovered_tool_chip_ = -1;
    int hovered_attach_chip_ = -1;
    int hovered_image_index_ = -1;
    std::function<std::string()> on_pick_attach_file_;
    std::function<std::string()> on_pick_attach_folder_;
    std::function<std::string()> on_pick_attach_image_;
    std::function<void(const std::string&)> on_request_async_pick_;
    std::function<void(const std::string&)> on_attach_error_;
    std::function<void()> on_attachments_changed_;
    bool async_image_attach_ = false;
    struct PendingImageLoad {
        std::string id;
        std::string label;
        bool ok = false;
        std::optional<tuinator::TerminalImage> image;
    };
    struct AsyncImageQueue {
        std::mutex mu;
        std::vector<PendingImageLoad> completed;
    };
    std::shared_ptr<AsyncImageQueue> async_image_queue_ = std::make_shared<AsyncImageQueue>();
    std::function<void(bool)> on_palette_open_changed_;
    std::function<void(const std::string&)> on_theme_preview_;
    std::function<void(const std::string&)> on_theme_picked_;
    std::function<void(const tuinator::TerminalImage&, const std::string&)> on_image_preview_;
    std::string stashed_input_;
    std::string stashed_model_label_;
    std::string stashed_provider_label_;
    std::string actor_stash_prefix_;
    std::string theme_revert_id_;
    std::string theme_picker_shortcut_ = "Ctrl+T";
    std::string default_input_placeholder_;
    VimKeyIntercept vim_key_intercept_;
    MessageComposerHostContext ctx_cache_;
    std::vector<WorkspaceFileEntry> file_index_;
    std::string file_index_work_dir_;
    bool file_index_built_ = false;
    int plus_anim_ms_ = 0;
    std::string pending_cot_;
    std::vector<std::string> pending_mcp_enabled_;
    bool overlay_hosted_externally_ = false;
    tuinator::Rect frame_bounds_{};
    tuinator::Rect input_bounds_{};
    tuinator::Rect chips_bounds_{};
    tuinator::Rect image_attachments_bounds_{};
    tuinator::Rect theme_picker_bounds_{};
    tuinator::Rect actor_picker_bounds_{};
    tuinator::Rect slash_picker_bounds_{};
    tuinator::Rect model_picker_bounds_{};
    tuinator::Rect thinking_picker_bounds_{};
    std::function<void(const std::string&)> on_model_picked_;
    std::function<void(const std::string&)> on_thinking_picked_;
    std::size_t actor_mention_at_ = std::string::npos;
    std::vector<SlashCommandSpec> slash_commands_;
    std::string slash_picker_mode_;
    bool slash_picker_dismissed_ = false;
    int layout_input_height_ = 3;

    tuinator::Theme theme_;
};
