#include "message_composer.hpp"

#include "ui_test_ids.hpp"
#include "ui_keybindings.hpp"

#include <tuinator/platform/clipboard.hpp>

#include "skim_fuzzy.hpp"
#include "settings_visual_tokens.hpp"
#include "ui_chat_column.hpp"
#include "ui_locale.hpp"
#include "ui_theme.hpp"

#include <tuinator/render/glyphs.hpp>
#include <tuinator/render/text.hpp>

#include <algorithm>
#include <cstdio>
#include <filesystem>
#include <fstream>
#include <sstream>
#include <thread>

namespace {

constexpr int kMaxComposerOverlayPrefHeight = 12;
constexpr int kMaxComposerPalettePrefHeight = 14;

std::string chip_icon_glyph(ComposerChipKind kind) {
    switch (kind) {
    case ComposerChipKind::File:
        return kNfFile;
    case ComposerChipKind::Context:
        return kNfBook;
    case ComposerChipKind::GitDiff:
        return kNfGit;
    case ComposerChipKind::Clipboard:
        return kNfFile;
    case ComposerChipKind::Terminal:
        return ">_";
    case ComposerChipKind::WebSearch:
        return kNfWeb;
    case ComposerChipKind::DeepResearch:
        return kNfSearch;
    case ComposerChipKind::CreateImage:
        return kNfPalette;
    case ComposerChipKind::Skill:
        return kNfBolt;
    case ComposerChipKind::Thinking:
        return kNfModel;
    case ComposerChipKind::AgentMode:
        return kNfBolt;
    case ComposerChipKind::McpFilter:
        return kNfSettings;
    }
    return {};
}

std::string format_size_short(std::uint64_t bytes) {
    if (bytes == 0) {
        return {};
    }
    char buf[32];
    if (bytes < 1024) {
        std::snprintf(buf, sizeof(buf), "%llu B", static_cast<unsigned long long>(bytes));
        return buf;
    }
    if (bytes < 1024 * 1024) {
        const double kb = static_cast<double>(bytes) / 1024.0;
        if (kb >= 10.0) {
            std::snprintf(buf, sizeof(buf), "%.0f KB", kb);
        } else {
            std::snprintf(buf, sizeof(buf), "%.1f KB", kb);
        }
        return buf;
    }
    const double mb = static_cast<double>(bytes) / (1024.0 * 1024.0);
    std::snprintf(buf, sizeof(buf), "%.1f MB", mb);
    return buf;
}

bool is_image_file_extension(const std::string& path) {
    std::string ext = std::filesystem::path(path).extension().string();
    std::transform(ext.begin(), ext.end(), ext.begin(),
                   [](unsigned char ch) { return static_cast<char>(std::tolower(ch)); });
    return ext == ".png" || ext == ".jpg" || ext == ".jpeg" || ext == ".webp" || ext == ".gif" || ext == ".bmp";
}

bool is_exclusive_composer_tool(ComposerChipKind kind) {
    return kind == ComposerChipKind::WebSearch || kind == ComposerChipKind::DeepResearch ||
           kind == ComposerChipKind::CreateImage;
}

std::string attachment_type_badge(const ComposerChip& chip) {
    switch (chip.kind) {
    case ComposerChipKind::File: {
        std::string ext = std::filesystem::path(chip.label).extension().string();
        if (!ext.empty() && ext.front() == '.') {
            ext.erase(ext.begin());
        }
        std::transform(ext.begin(), ext.end(), ext.begin(),
                       [](unsigned char ch) { return static_cast<char>(std::toupper(ch)); });
        if (ext.empty() && !chip.label.empty() && chip.label.back() == '/') {
            return std::string(kNfFolder) + " DIR";
        }
        if (ext.size() > 6) {
            ext.resize(6);
        }
        return std::string(kNfFile) + " " + (ext.empty() ? "FILE" : ext);
    }
    case ComposerChipKind::Context:
        return std::string(kNfBook) + " PACK";
    case ComposerChipKind::GitDiff:
        return std::string(kNfGit) + " DIFF";
    case ComposerChipKind::Clipboard:
        return std::string(kNfFile) + " CLIP";
    case ComposerChipKind::Terminal:
        return ">_ LOG";
    default:
        return chip_icon_glyph(chip.kind);
    }
}

tuinator::Rgb solid_card_bg(tuinator::Rgb canvas_bg, bool hovered) {
    const int luma = (static_cast<int>(canvas_bg.r) * 299 + static_cast<int>(canvas_bg.g) * 587 +
                      static_cast<int>(canvas_bg.b) * 114) /
                     1000;
    if (luma < 128) {
        return settings_ui::blend_rgb(canvas_bg, tuinator::Rgb{255, 255, 255}, hovered ? 0.14f : 0.08f);
    }
    return settings_ui::blend_rgb(canvas_bg, tuinator::Rgb{0, 0, 0}, hovered ? 0.11f : 0.06f);
}

std::string chip_pill_label(const ComposerChip& chip, bool hovered) {
    const std::string icon = chip_icon_glyph(chip.kind);
    std::string text;
    if (!icon.empty()) {
        text = icon + " " + chip.label;
    } else {
        text = chip.label;
    }
    if (chip.size_bytes > 0) {
        const std::string sz = format_size_short(chip.size_bytes);
        if (!sz.empty()) {
            text += " · " + sz;
        }
    }
    if (hovered) {
        text += " ×";
    }
    return text;
}

std::string short_filename(const std::string& path) {
    if (path.empty()) {
        return path;
    }
    const std::filesystem::path p(path);
    std::string name = p.filename().string();
    if (name.empty()) {
        name = p.parent_path().filename().string();
    }
    return name.empty() ? path : name;
}

void replace_agent_mode_chip(std::vector<ComposerChip>& chips, ComposerChip chip) {
    chips.erase(std::remove_if(chips.begin(), chips.end(),
                               [](const ComposerChip& c) { return c.kind == ComposerChipKind::AgentMode; }),
                chips.end());
    chips.push_back(std::move(chip));
}

} // namespace

MessageComposer::MessageComposer(tuinator::TextInputOptions input_options, tuinator::Style style,
                                 tuinator::Style focused_style, tuinator::Theme theme)
    : palette_(theme), theme_picker_(theme), actor_picker_(theme), slash_picker_(theme), model_picker_(theme),
      thinking_picker_(theme), theme_(std::move(theme)) {
    set_test_id(taiji::ui::test_id::kComposerRoot);
    palette_.set_test_id(taiji::ui::test_id::kComposerPalette);
    plan_badge_mark_.set_test_id(taiji::ui::test_id::kComposerPlanBadge);
    plan_handoff_mark_.set_test_id(taiji::ui::test_id::kComposerPlanHandoff);
    {
        ComposerFuzzyPickerView slash_view;
        slash_view.title = "Commands";
        slash_view.no_matches_text = "(no matches)";
        slash_view.show_border_footer = false;
        slash_view.footer_rows = 0;
        slash_view.format_row_label = [](const ComposerFuzzyPickerItem& item) {
            return item.label.empty() ? item.line : item.label;
        };
        slash_view.filter_indices = [](const std::string& query,
                                       const std::vector<ComposerFuzzyPickerItem>& items) -> std::vector<int> {
            std::vector<int> visible_all;
            visible_all.reserve(items.size());
            for (std::size_t i = 0; i < items.size(); ++i) {
                if (!items[i].hidden_unless_query) {
                    visible_all.push_back(static_cast<int>(i));
                }
            }
            if (query.empty()) {
                return visible_all;
            }
            auto to_lower_ascii = [](std::string s) {
                std::transform(s.begin(), s.end(), s.begin(),
                               [](unsigned char ch) { return static_cast<char>(std::tolower(ch)); });
                return s;
            };
            const std::string lq = to_lower_ascii(query);
            // 1. Primary (non-hidden) command/argument prefix matches always win.
            std::vector<int> prefix_matches;
            for (std::size_t i = 0; i < items.size(); ++i) {
                if (items[i].is_divider || items[i].hidden_unless_query) {
                    continue;
                }
                const std::string& line = items[i].line;
                const std::string key = to_lower_ascii((!line.empty() && line[0] == '/') ? line.substr(1) : line);
                if (key.rfind(lq, 0) == 0) {
                    prefix_matches.push_back(static_cast<int>(i));
                }
            }
            if (!prefix_matches.empty()) {
                return prefix_matches;
            }
            // 2. Hidden direct-jump prefix matches (e.g. `/go-a` -> `go-audit`).
            std::vector<int> hidden_prefix;
            for (std::size_t i = 0; i < items.size(); ++i) {
                if (items[i].is_divider || !items[i].hidden_unless_query) {
                    continue;
                }
                const std::string key = to_lower_ascii(items[i].line);
                if (key.rfind(lq, 0) == 0) {
                    hidden_prefix.push_back(static_cast<int>(i));
                }
            }
            if (!hidden_prefix.empty()) {
                return hidden_prefix;
            }
            // 3. Fuzzy fallback across non-divider items (including hidden direct-jumps).
            std::vector<int> index_map;
            std::vector<std::string> lines;
            std::vector<std::string> meta;
            for (std::size_t i = 0; i < items.size(); ++i) {
                if (items[i].is_divider) {
                    continue;
                }
                index_map.push_back(static_cast<int>(i));
                lines.push_back(items[i].line);
                meta.push_back(items[i].meta);
            }
            const std::vector<int> hits = skim_fuzzy_filter_indices(query, lines, meta, meta);
            std::vector<int> mapped;
            mapped.reserve(hits.size());
            for (int h : hits) {
                if (h >= 0 && h < static_cast<int>(index_map.size())) {
                    mapped.push_back(index_map[static_cast<std::size_t>(h)]);
                }
            }
            return mapped;
        };
        slash_view.paint_row = [](tuinator::PaintContext& ctx, const tuinator::Rect& row_rect,
                                  const ComposerFuzzyPickerItem& item, bool active,
                                  const tuinator::Style& row_style, const tuinator::Style& active_style) {
            const int x = row_rect.x;
            const int y = row_rect.y;
            const int w = row_rect.width;
            if (w <= 2) {
                return;
            }
            if (item.is_divider) {
                tuinator::Style sep = row_style;
                sep.foreground_rgb = ui_border_chrome();
                sep.dim = true;
                std::string rule;
                const int rule_w = std::max(0, w - 2);
                rule.reserve(static_cast<std::size_t>(rule_w) * 3);
                for (int i = 0; i < rule_w; ++i) {
                    rule += "─";
                }
                ctx.canvas.draw_text({x + 1, y}, rule, sep);
                return;
            }
            const tuinator::Style base = active ? active_style : row_style;
            constexpr int kLeftPad = 1;
            constexpr int kChevronWidth = 2; // "▸ " or "  "
            constexpr int kCmdColWidth = 20; // fixed column for command + optional [arg]

            tuinator::Style chevron_style = base;
            chevron_style.foreground_rgb = active ? active_style.foreground_rgb : ui_accent();
            chevron_style.bold = active;
            ctx.canvas.draw_text({x + kLeftPad, y}, active ? "▸ " : "  ", chevron_style);

            const int cmd_x = x + kLeftPad + kChevronWidth;
            tuinator::Style cmd_style = base;
            cmd_style.foreground_rgb = active ? active_style.foreground_rgb : ui_accent();
            cmd_style.bold = active;

            const int right_pad = 1;
            int tag_w = 0;
            int tag_x = x + w - right_pad;
            if (!item.source_tag.empty()) {
                tag_w = tuinator::text_display_width(item.source_tag);
                if (w > kLeftPad + kChevronWidth + kCmdColWidth + tag_w + 4) {
                    tag_x = x + w - right_pad - tag_w;
                } else {
                    tag_w = 0;
                }
            }
            const int content_end = tag_w > 0 ? tag_x - 2 : x + w - right_pad;
            const int content_w = std::max(0, content_end - cmd_x);
            const int line_w = tuinator::text_display_width(item.line);
            const int args_extra = item.args.empty() ? 0 : 1 + tuinator::text_display_width(item.args);
            const int natural = line_w + args_extra;
            const int desc_w = item.description.empty() ? 0 : tuinator::text_display_width(item.description);
            const int gap = desc_w > 0 ? 2 : 0;
            int name_span = std::max(kCmdColWidth, natural);
            if (desc_w > 0 && name_span + gap + desc_w > content_w) {
                name_span = std::max(1, content_w - gap - desc_w);
            }
            if (name_span > content_w) {
                name_span = content_w;
            }

            const int name_draw_w = std::min(line_w, name_span);
            const std::size_t name_bytes = tuinator::text_byte_length_for_width(item.line, name_draw_w);
            ctx.canvas.draw_text({cmd_x, y}, item.line.substr(0, name_bytes), cmd_style);
            int after_cmd_x = cmd_x + tuinator::text_display_width(item.line.substr(0, name_bytes));
            if (!item.args.empty() && after_cmd_x < cmd_x + name_span) {
                tuinator::Style arg_style = base;
                arg_style.foreground_rgb = active ? active_style.foreground_rgb : ui_secondary_text();
                arg_style.dim = true;
                arg_style.italic = true;
                const std::string arg_text = " " + item.args;
                const int args_room = cmd_x + name_span - after_cmd_x;
                const std::size_t arg_bytes = tuinator::text_byte_length_for_width(arg_text, args_room);
                ctx.canvas.draw_text({after_cmd_x, y}, arg_text.substr(0, arg_bytes), arg_style);
            }

            if (tag_w > 0) {
                tuinator::Style tag_style = base;
                tag_style.foreground_rgb = active ? active_style.foreground_rgb : ui_secondary_text();
                tag_style.dim = true;
                ctx.canvas.draw_text({tag_x, y}, item.source_tag, tag_style);
            }

            const int desc_x = natural <= kCmdColWidth ? cmd_x + kCmdColWidth
                                                       : cmd_x + std::min(natural, name_span) + gap;
            const int desc_limit = content_end - desc_x;
            if (desc_limit > 0 && !item.description.empty() && desc_x >= after_cmd_x) {
                tuinator::Style desc_style = base;
                desc_style.foreground_rgb = active ? active_style.foreground_rgb : ui_secondary_text();
                const std::size_t desc_bytes = tuinator::text_byte_length_for_width(item.description, desc_limit);
                ctx.canvas.draw_text({desc_x, y}, item.description.substr(0, desc_bytes), desc_style);
            }
        };
        slash_picker_.set_view(std::move(slash_view));
        slash_picker_.set_panel_max_width(0);
        register_slash_command({"/compact", "[focus]", "", "Summarize older turns", "built-in",
                                "compact summarize older turns focus instructions", {}});
        register_slash_command({"/skills", "[name]", "", "List or run loaded skills", "built-in",
                                "skills list run loaded", [this]() -> std::vector<SlashCommandArgOption> {
                                    std::vector<SlashCommandArgOption> out;
                                    if (host_context_) {
                                        const MessageComposerHostContext ctx = host_context_();
                                        for (const auto& sk : ctx.skill_entries) {
                                            if (sk.name.empty() || sk.disabled) {
                                                continue;
                                            }
                                            SlashCommandArgOption opt;
                                            opt.value = sk.name;
                                            opt.description = sk.description;
                                            opt.source_tag = sk.scope.empty() ? "custom" : sk.scope;
                                            opt.meta = sk.name + " " + sk.description + " " + sk.scope;
                                            opt.insert_value = "/skills " + sk.name + " ";
                                            out.push_back(std::move(opt));
                                        }
                                    }
                                    if (!out.empty()) {
                                        SlashCommandArgOption sep;
                                        sep.is_divider = true;
                                        out.push_back(std::move(sep));
                                    }
                                    out.push_back({"reload", "Rescan skill directories", "action", "reload rescan refresh", false, "/skills reload"});
                                    out.push_back({"list", "Open full interactive skill browser", "action", "list browse open overlay", false, "/skills list"});
                                    out.push_back({"info", "Inspect skill details", "action", "info inspect details", false, "/skills info "});
                                    return out;
                                }});
        register_slash_command({"/decisions", "", "", "Switch or inspect decision profile", "built-in",
                                "decisions switch inspect profile", {}});
        register_slash_command({"/settings", "[scope]", "scope", "Personal, project, chat, or admin", "built-in",
                                "settings prefs scope", []() -> std::vector<SlashCommandArgOption> {
                                    return {
                                        {"personal", "Personal preferences & UI theme", "", "personal prefs settings"},
                                        {"project", "Current project overrides", "", "project settings"},
                                        {"chat", "Session-specific model & context", "", "chat settings"},
                                        {"admin", "Global runtime & permission defaults", "", "admin settings"},
                                    };
                                }});
        register_slash_command({"/new", "[title]", "", "Create a fresh session", "built-in",
                                "new fresh session chat title", {}});
        register_slash_command({"/fork", "[name]", "", "Branch from latest turn", "built-in",
                                "fork branch session clone copy name", {}});
        register_slash_command({"/branch", "[name]", "", "Branch from latest turn", "built-in",
                                "branch fork session clone copy name", {}});
        register_slash_command({"/model", "[ref]", "ref", "Switch chat model", "built-in",
                                "model switch ref", [this]() -> std::vector<SlashCommandArgOption> {
                                    std::vector<SlashCommandArgOption> out;
                                    if (!host_context_) {
                                        return out;
                                    }
                                    const MessageComposerHostContext ctx = host_context_();
                                    for (const auto& entry : ctx.model_entries) {
                                        if (entry.is_provider || (entry.id.empty() && entry.label.empty())) {
                                            continue;
                                        }
                                        SlashCommandArgOption opt;
                                        opt.value = !entry.label.empty() ? entry.label : entry.id;
                                        opt.description.clear();
                                        opt.source_tag = !entry.provider_label.empty()
                                                             ? entry.provider_label
                                                             : (!entry.provider_id.empty() ? entry.provider_id : "model");
                                        opt.meta = entry.id + " " + entry.label + " " + entry.provider_id + " " +
                                                   entry.provider_label;
                                        opt.insert_value = "/model " + opt.value;
                                        out.push_back(std::move(opt));
                                    }
                                    return out;
                                }});
        register_slash_command({"/provider", "[id]", "id", "Switch chat provider", "built-in",
                                "provider switch id", [this]() -> std::vector<SlashCommandArgOption> {
                                    std::vector<SlashCommandArgOption> out;
                                    if (!host_context_) {
                                        return out;
                                    }
                                    const MessageComposerHostContext ctx = host_context_();
                                    for (const auto& entry : ctx.model_entries) {
                                        if (!entry.is_provider || (entry.id.empty() && entry.label.empty())) {
                                            continue;
                                        }
                                        SlashCommandArgOption opt;
                                        opt.value = !entry.label.empty() ? entry.label : entry.id;
                                        opt.description.clear();
                                        opt.source_tag.clear();
                                        opt.meta = entry.id + " " + entry.label + " " + entry.provider_label;
                                        opt.insert_value = "/provider " + (!entry.id.empty() ? entry.id : opt.value);
                                        out.push_back(std::move(opt));
                                    }
                                    return out;
                                }});
        register_slash_command({"/think", "[level]", "level", "Set reasoning level", "built-in",
                                "think thinking reasoning level", [this]() -> std::vector<SlashCommandArgOption> {
                                    std::vector<SlashCommandArgOption> out;
                                    if (!host_context_) {
                                        return out;
                                    }
                                    const MessageComposerHostContext ctx = host_context_();
                                    for (const auto& level : ctx.thinking_levels) {
                                        if (level.empty()) {
                                            continue;
                                        }
                                        SlashCommandArgOption opt;
                                        opt.value = level;
                                        opt.description = "Reasoning effort";
                                        opt.source_tag = "think";
                                        opt.meta = level + " thinking reasoning";
                                        opt.insert_value = "/think " + level;
                                        out.push_back(std::move(opt));
                                    }
                                    return out;
                                }});
        register_slash_command({"/quit", "", "", "Quit Taiji", "built-in", "quit exit leave close", {}});
        register_slash_command({"/exit", "", "", "Quit Taiji", "built-in", "exit quit leave close", {}});
        register_slash_command({"/plan", "[task]", "",
                                "Explores the codebase, clarifies requirements, and drafts a reviewable implementation plan.",
                                "built-in", "plan explore requirements implementation plan", {}});
        slash_picker_.set_on_commit([this](const std::string&) { confirm_slash_picker_selection(); });
    }
    default_input_placeholder_ = input_options.placeholder;
    input_options.prompt = "";
    input_options.content_pad_left = 1;
    input_options.content_pad_right = 1;
    input_ = std::make_unique<ChatTextInput>(input_options, style, focused_style);
    input_->set_show_border_label(false);
    input_->set_bottom_toolbar_rows(2);
    input_->set_test_id(taiji::ui::test_id::kComposerPromptInput);
    input_->set_on_layout([this]() { mark_layout_dirty(); });
    input_->set_on_submit([this](const std::string& value) {
        if (theme_picker_.is_open()) {
            confirm_theme_picker_selection();
            return;
        }
        if (actor_picker_.is_open()) {
            confirm_actor_picker_selection();
            return;
        }
        if (slash_picker_.is_open()) {
            confirm_slash_picker_selection();
            return;
        }
        if (model_picker_.is_open()) {
            confirm_model_picker_selection();
            return;
        }
        if (thinking_picker_.is_open()) {
            confirm_thinking_picker_selection();
            return;
        }
        if (palette_.is_open()) {
            return;
        }
        std::string work_dir;
        if (host_context_) {
            work_dir = host_context_().work_dir;
        }
        const std::string composed = composer_build_outgoing_message(value, chips_, image_attachments_, work_dir);
        if (on_submit_ && (!composed.empty() || !image_attachments_.empty())) {
            on_submit_(composed);
        }
    });

    input_->set_paste_intercept([this](const std::string& pasted) { return try_consume_paste_event(pasted); });

    theme_picker_.set_on_preview([this](const std::string& theme_id) {
        if (on_theme_preview_) {
            on_theme_preview_(theme_id);
        }
    });
    theme_picker_.set_on_commit([this](const std::string& theme_id) {
        if (on_theme_picked_) {
            on_theme_picked_(theme_id);
        }
    });

    palette_.set_on_select([this](const std::string& id) { handle_palette_select(id); });
    palette_.set_on_close([this]() {
        sync_palette_key_intercept();
        if (on_palette_open_changed_) {
            on_palette_open_changed_(false);
        }
        mark_layout_dirty();
    });
    if (input_ != nullptr) {
        layout_input_height_ = input_->preferred_size().height;
    }
}

void MessageComposer::set_on_submit(SubmitHandler handler) {
    on_submit_ = std::move(handler);
}

void MessageComposer::set_on_cancel(std::function<void()> handler) {
    on_cancel_ = std::move(handler);
}

void MessageComposer::set_on_open_model_picker(std::function<void()> handler) {
    on_open_model_picker_ = std::move(handler);
}

void MessageComposer::set_on_call_mute(std::function<void()> handler) {
    on_call_mute_ = std::move(handler);
}

void MessageComposer::set_on_call_hangup(std::function<void()> handler) {
    on_call_hangup_ = std::move(handler);
}

bool MessageComposer::is_recording_visual() const {
    return input_ != nullptr && input_->is_recording_visual();
}

bool MessageComposer::is_call_active() const {
    return input_ != nullptr && input_->is_call_active();
}

void MessageComposer::set_host_context(HostContextProvider provider) {
    host_context_ = std::move(provider);
}

void MessageComposer::set_on_palette_open_changed(std::function<void(bool)> handler) {
    on_palette_open_changed_ = std::move(handler);
}

void MessageComposer::set_on_theme_preview(std::function<void(const std::string& theme_id)> handler) {
    on_theme_preview_ = std::move(handler);
}

void MessageComposer::set_on_theme_picked(std::function<void(const std::string& theme_id)> handler) {
    on_theme_picked_ = std::move(handler);
}

void MessageComposer::set_on_model_picked(std::function<void(const std::string& model_id)> handler) {
    on_model_picked_ = std::move(handler);
}

void MessageComposer::set_on_image_preview(
    std::function<void(const tuinator::TerminalImage&, const std::string&)> handler) {
    on_image_preview_ = std::move(handler);
}

void MessageComposer::sync_field_styles(tuinator::Style normal, tuinator::Style focused) {
    if (input_ != nullptr) {
        input_->sync_field_styles(std::move(normal), std::move(focused));
        input_->sync_frame_border_style();
    }
}

void MessageComposer::notify_input_changed(const std::string& value) {
    if (theme_picker_.is_open()) {
        theme_picker_.set_filter(value);
        mark_dirty();
        return;
    }
    if (model_picker_.is_open()) {
        model_picker_.set_filter(value);
        mark_layout_dirty();
        mark_dirty();
        return;
    }
    if (thinking_picker_.is_open()) {
        thinking_picker_.set_filter(value);
        mark_layout_dirty();
        mark_dirty();
        return;
    }
    if (actor_picker_.is_open()) {
        if (palette_.is_open()) {
            palette_.close();
            if (on_palette_open_changed_) {
                on_palette_open_changed_(false);
            }
        }
        rebuild_actor_picker_entries();
        actor_picker_.set_filter(value);
        mark_layout_dirty();
        mark_dirty();
        return;
    }
    if (slash_picker_.is_open()) {
        if (value.empty() || value[0] != '/') {
            close_slash_picker();
            slash_picker_dismissed_ = false;
        } else {
            update_slash_picker_for_input(value);
            return;
        }
    }
    sync_trigger_from_input();
    if (input_ != nullptr) {
        const int h = input_->preferred_size().height;
        if (h != layout_input_height_) {
            layout_input_height_ = h;
            mark_layout_dirty();
        }
    }
    mark_dirty();
}

void MessageComposer::refresh_locale_strings() {
    if (input_ == nullptr || theme_picker_.is_open() || actor_picker_.is_open() || slash_picker_.is_open() ||
        model_picker_.is_open() || thinking_picker_.is_open()) {
        return;
    }
    const std::string ph = ui_tr("common", "composer.placeholder");
    input_->set_placeholder(ph.empty() ? "Write a message…" : ph);
}

void MessageComposer::clear_after_send() {
    close_actor_picker();
    close_slash_picker();
    slash_picker_dismissed_ = false;
    chips_.clear();
    image_attachments_.clear();
    pending_cot_.clear();
    pending_mcp_enabled_.clear();
    hovered_tool_chip_ = -1;
    hovered_attach_chip_ = -1;
    hovered_image_index_ = -1;
    if (input_ != nullptr) {
        input_->set_value("");
        const int h = input_->preferred_size().height;
        if (h != layout_input_height_) {
            layout_input_height_ = h;
            mark_layout_dirty();
        }
    }
    mark_dirty();
}

void MessageComposer::tick(int dt_ms) {
    poll_async_image_loads();
    plus_anim_ms_ += dt_ms;
    palette_.tick(dt_ms);
    if (input_ != nullptr) {
        input_->tick_chrome(dt_ms);
    }
}

tuinator::Size MessageComposer::preferred_size() const {
    const int attach_h = image_attachment_bar_height();
    int h = input_ != nullptr ? input_->preferred_size().height : 3;
    // Unified box: ALL attachments (images + files/packs) share one horizontal card row INSIDE the prompt frame.
    h += attach_h;
    // Floating + Attach & Tools menu does NOT contribute to preferred_size (zero layout jump!).
    if (theme_picker_.is_open()) {
        h += std::min(theme_picker_.preferred_size(42).height, kMaxComposerOverlayPrefHeight);
    } else if (model_picker_.is_open()) {
        h += std::min(model_picker_.preferred_size(42).height, kMaxComposerOverlayPrefHeight);
    } else if (thinking_picker_.is_open()) {
        h += std::min(thinking_picker_.preferred_size(42).height, kMaxComposerOverlayPrefHeight);
    } else if (actor_picker_.is_open()) {
        h += std::min(actor_picker_.preferred_size(42).height, kMaxComposerOverlayPrefHeight);
    } else if (slash_picker_.is_open()) {
        h += std::min(slash_picker_.preferred_size(42).height, kMaxComposerOverlayPrefHeight);
    }
    return {0, h};
}

tuinator::Rect MessageComposer::stream_bounds(const tuinator::Rect& bounds) const {
    // ChatInputBar/CenteredChatColumn already apply chat_stream_layout_in_widget().
    // A second inset here (e.g. stale ui_set_chat_stream_panel_width from the scroll viewport)
    // shrinks and shifts the prompt, so model chrome and placeholder paint on top of each other.
    return bounds;
}

void MessageComposer::layout(tuinator::Rect bounds) {
    bounds_ = bounds;
    const tuinator::Rect stream = stream_bounds(bounds);

    const int attach_h = image_attachment_bar_height();
    const int input_h = input_ != nullptr ? std::max(3, input_->preferred_size().height) : 3;
    layout_input_height_ = input_h;

    int overlay_h = 0;
    if (theme_picker_.is_open()) {
        overlay_h = theme_picker_.preferred_size(stream.width).height;
    } else if (model_picker_.is_open()) {
        overlay_h = model_picker_.preferred_size(stream.width).height;
    } else if (thinking_picker_.is_open()) {
        overlay_h = thinking_picker_.preferred_size(stream.width).height;
    } else if (actor_picker_.is_open()) {
        overlay_h = actor_picker_.preferred_size(stream.width).height;
    } else if (slash_picker_.is_open()) {
        overlay_h = slash_picker_.preferred_size(stream.width).height;
    }
    overlay_h = std::min(overlay_h, kMaxComposerOverlayPrefHeight);

    const int stack_bottom = bounds.y + bounds.height;
    const int input_y = stack_bottom - input_h;
    const int frame_y = input_y - attach_h;
    const int frame_h = input_h + attach_h;
    frame_bounds_ = {stream.x, frame_y, stream.width, frame_h};

    const int max_overlay_h = std::max(0, frame_y - bounds.y);
    overlay_h = std::min(overlay_h, max_overlay_h);
    const int overlay_y = frame_y - overlay_h;
    const int overlay_slot_h = overlay_h;

    theme_picker_bounds_ = {};
    actor_picker_bounds_ = {};
    slash_picker_bounds_ = {};
    model_picker_bounds_ = {};
    thinking_picker_bounds_ = {};
    if (theme_picker_.is_open() && overlay_slot_h > 0) {
        theme_picker_bounds_ = {stream.x, overlay_y, stream.width, overlay_slot_h};
        theme_picker_.layout(theme_picker_bounds_);
    } else {
        theme_picker_.layout({0, 0, 0, 0});
    }
    if (actor_picker_.is_open() && overlay_slot_h > 0) {
        actor_picker_bounds_ = {stream.x, overlay_y, stream.width, overlay_slot_h};
        actor_picker_.layout(actor_picker_bounds_);
    } else {
        actor_picker_.layout({0, 0, 0, 0});
    }
    if (slash_picker_.is_open() && overlay_slot_h > 0) {
        slash_picker_bounds_ = {stream.x, overlay_y, stream.width, overlay_slot_h};
        slash_picker_.layout(slash_picker_bounds_);
    } else {
        slash_picker_.layout({0, 0, 0, 0});
    }
    if (model_picker_.is_open() && overlay_slot_h > 0) {
        model_picker_bounds_ = {stream.x, overlay_y, stream.width, overlay_slot_h};
        model_picker_.layout(model_picker_bounds_);
    } else {
        model_picker_.layout({0, 0, 0, 0});
    }
    if (thinking_picker_.is_open() && overlay_slot_h > 0) {
        thinking_picker_bounds_ = {stream.x, overlay_y, stream.width, overlay_slot_h};
        thinking_picker_.layout(thinking_picker_bounds_);
    } else {
        thinking_picker_.layout({0, 0, 0, 0});
    }
    if (palette_.is_open() && !actor_picker_.is_open()) {
        palette_.set_anchor_rect(frame_bounds_);
        // Standalone fallback viewport (overridden by ChatInputBar / AppShell when painting overlay).
        if (!overlay_hosted_externally_) {
            palette_.set_viewport_bounds({0, 0, 0, 0});
            palette_.layout(bounds);
        }
    } else if (!overlay_hosted_externally_) {
        palette_.layout({0, 0, 0, 0});
    }

    // All attachments (images + files/packs) share ONE horizontal card row inside the unified frame.
    image_attachments_bounds_ = {};
    chips_bounds_ = {};
    if (attach_h > 0) {
        image_attachments_bounds_ = {stream.x + 1, frame_y + 1, std::max(0, stream.width - 2), attach_h};
    }

    input_bounds_ = {};
    if (input_ != nullptr) {
        input_->set_suppress_frame_chrome(attach_h > 0);
        if (input_h > 0) {
            input_bounds_ = {stream.x, input_y, stream.width, input_h};
            input_->layout(input_bounds_);
        } else {
            input_->layout({stream.x, input_y, stream.width, 0});
        }
    }
}

std::string MessageComposer::submit_button_label() const {
    if (input_ != nullptr && input_->chrome_busy()) {
        return " ■ Stop ";
    }
    return " Send ⏎ ";
}

void MessageComposer::trigger_submit_or_cancel() {
    if (input_ != nullptr && input_->chrome_busy()) {
        if (on_cancel_) {
            on_cancel_();
        }
        return;
    }
    if (input_ == nullptr) {
        return;
    }
    std::string work_dir;
    if (host_context_) {
        work_dir = host_context_().work_dir;
    }
    const std::string composed = composer_build_outgoing_message(input_->value(), chips_, image_attachments_, work_dir);
    if (on_submit_ && (!composed.empty() || !image_attachments_.empty())) {
        on_submit_(composed);
    }
}

std::vector<std::size_t> MessageComposer::tool_chip_indices() const {
    std::vector<std::size_t> out;
    for (std::size_t i = 0; i < chips_.size(); ++i) {
        if (composer_chip_is_tool(chips_[i].kind)) {
            out.push_back(i);
        }
    }
    return out;
}

std::vector<std::size_t> MessageComposer::attach_chip_indices() const {
    std::vector<std::size_t> out;
    for (std::size_t i = 0; i < chips_.size(); ++i) {
        if (!composer_chip_is_tool(chips_[i].kind)) {
            out.push_back(i);
        }
    }
    return out;
}

bool MessageComposer::has_chip(ComposerChipKind kind, const std::string& id) const {
    for (const ComposerChip& c : chips_) {
        if (c.kind == kind && (id.empty() || c.id == id)) {
            return true;
        }
    }
    return false;
}

int MessageComposer::tool_pills_total_width() const {
    const std::vector<std::size_t> tools = tool_chip_indices();
    if (tools.empty()) {
        return 0;
    }
    int total = 0;
    for (std::size_t k = 0; k < tools.size(); ++k) {
        if (k > 0) {
            total += 1;
        }
        const bool hovered = (static_cast<int>(k) == hovered_tool_chip_);
        total += settings_ui::pill_width(chip_pill_label(chips_[tools[k]], hovered));
    }
    return total;
}

int MessageComposer::model_trigger_width_for(int max_avail) const {
    if (input_ == nullptr || input_->model_label().empty() || max_avail < 6) {
        return 0;
    }
    std::string text = std::string(kNfModel) + " " + input_->model_label();
    if (!input_->thinking_mode().empty()) {
        text += " · " + input_->thinking_mode();
    }
    if (!input_->provider_label().empty()) {
        text += " · " + input_->provider_label();
    }
    text += " ▾";
    return std::min(max_avail, tuinator::text_display_width(text) + 2);
}

tuinator::Rect MessageComposer::tool_pill_bounds(std::size_t tool_index) const {
    if (input_bounds_.width < 20 || input_bounds_.height < 4) {
        return {};
    }
    const std::vector<std::size_t> tools = tool_chip_indices();
    if (tool_index >= tools.size()) {
        return {};
    }
    const tuinator::Rect send = submit_bounds();
    const int right_limit = send.x - 9;
    const tuinator::Rect model_b = model_trigger_bounds();
    int x = (model_b.width > 0) ? (model_b.x + model_b.width + 1) : (plus_bounds().x + plus_bounds().width + 2);
    const int y = input_bounds_.y + input_bounds_.height - 2;
    for (std::size_t k = 0; k < tools.size(); ++k) {
        const bool hovered = (static_cast<int>(k) == hovered_tool_chip_);
        const int w = settings_ui::pill_width(chip_pill_label(chips_[tools[k]], hovered));
        if (x + w > right_limit) {
            return {};
        }
        if (k == tool_index) {
            return {x, y, w, 1};
        }
        x += w + 1;
    }
    return {};
}

tuinator::Rect MessageComposer::attach_chip_bounds(std::size_t attach_index) const {
    if (image_attachments_bounds_.height <= 0 || image_attachments_bounds_.width <= 0) {
        return {};
    }
    const std::vector<std::size_t> attaches = attach_chip_indices();
    if (attach_index >= attaches.size()) {
        return {};
    }
    const std::size_t slot = image_attachments_.size() + attach_index;
    const int x = image_attachments_bounds_.x + 1 + static_cast<int>(slot) * (kComposerImageChipWidth + 1);
    return {x, image_attachments_bounds_.y, kComposerImageChipWidth, kComposerImageChipHeight};
}

tuinator::Rect MessageComposer::image_attachment_bounds(std::size_t index) const {
    return image_attachment_chip_bounds(index);
}

tuinator::Rect MessageComposer::prompt_frame_bounds() const {
    return frame_bounds_.width > 0 ? frame_bounds_ : input_bounds_;
}

tuinator::Rect MessageComposer::palette_panel_bounds() const {
    return palette_.panel_bounds();
}

void MessageComposer::set_overlay_hosted_externally(bool hosted) {
    overlay_hosted_externally_ = hosted;
}

void MessageComposer::paint_floating_overlay(tuinator::PaintContext& ctx, tuinator::Rect host_bounds) const {
    if (!palette_.is_open() || actor_picker_.is_open()) {
        return;
    }
    auto* mut_palette = const_cast<ComposerPalette*>(&palette_);
    mut_palette->set_anchor_rect(prompt_frame_bounds());
    mut_palette->set_viewport_bounds(host_bounds);
    mut_palette->layout(host_bounds);
    palette_.paint(ctx);
}

bool MessageComposer::handle_floating_overlay_event(const tuinator::Event& event) {
    if (!palette_.is_open() || actor_picker_.is_open()) {
        return false;
    }
    if (const auto* mouse = std::get_if<tuinator::MouseEvent>(&event)) {
        const tuinator::Point local{mouse->position.x - bounds_.x, mouse->position.y - bounds_.y};
        if (mouse->button == tuinator::MouseButton::Left && mouse->action == tuinator::MouseAction::Release &&
            plus_hit(local)) {
            close_palette();
            return true;
        }
    }
    if (palette_.handle_event(event)) {
        mark_dirty();
        return true;
    }
    return false;
}

tuinator::Widget* MessageComposer::floating_overlay_hit_test(tuinator::Point point) {
    if (!palette_.is_open() || actor_picker_.is_open()) {
        return nullptr;
    }
    return palette_.hit_test(point);
}

void MessageComposer::set_on_pick_attach_file(std::function<std::string()> handler) {
    on_pick_attach_file_ = std::move(handler);
}

void MessageComposer::set_on_pick_attach_folder(std::function<std::string()> handler) {
    on_pick_attach_folder_ = std::move(handler);
}

void MessageComposer::set_on_pick_attach_image(std::function<std::string()> handler) {
    on_pick_attach_image_ = std::move(handler);
}

void MessageComposer::set_on_request_async_pick(std::function<void(const std::string& kind)> handler) {
    on_request_async_pick_ = std::move(handler);
}

void MessageComposer::set_on_attach_error(std::function<void(const std::string&)> handler) {
    on_attach_error_ = std::move(handler);
}

void MessageComposer::set_on_attachments_changed(std::function<void()> handler) {
    on_attachments_changed_ = std::move(handler);
}

bool MessageComposer::attach_file_path(const std::string& path) {
    if (path.empty()) {
        return false;
    }
    std::error_code ec;
    const std::filesystem::path p(path);
    if (!std::filesystem::exists(p, ec) || !std::filesystem::is_regular_file(p, ec)) {
        if (on_attach_error_) {
            on_attach_error_("Could not attach file: " + short_filename(path));
        }
        return false;
    }
    if (is_image_file_extension(path)) {
        return async_image_attach_ ? attach_image_path_async(path) : attach_image_path(path);
    }
    const std::uint64_t fsize = std::filesystem::file_size(p, ec);
    std::ifstream in(p);
    if (!in) {
        if (on_attach_error_) {
            on_attach_error_("Could not read file: " + short_filename(path));
        }
        return false;
    }
    std::ostringstream out;
    out << in.rdbuf();
    std::string content = out.str();
    if (content.size() > 80000) {
        content.resize(80000);
        content += "\n… (file truncated)";
    }
    const std::string label = short_filename(path);
    ComposerChip chip{ComposerChipKind::File, path, label, std::move(content), ui_quick_action_code()};
    chip.size_bytes = ec ? 0 : fsize;
    add_chip(std::move(chip));
    if (on_attachments_changed_) {
        on_attachments_changed_();
    }
    return true;
}

bool MessageComposer::attach_folder_path(const std::string& path) {
    if (path.empty()) {
        return false;
    }
    std::error_code ec;
    const std::filesystem::path p(path);
    if (!std::filesystem::exists(p, ec) || !std::filesystem::is_directory(p, ec)) {
        return false;
    }
    std::ostringstream listing;
    int count = 0;
    for (auto it = std::filesystem::directory_iterator(p, std::filesystem::directory_options::skip_permission_denied, ec);
         it != std::filesystem::directory_iterator(); it.increment(ec)) {
        if (ec) {
            ec.clear();
            continue;
        }
        listing << it->path().filename().string();
        if (it->is_directory(ec)) {
            listing << "/";
        }
        listing << "\n";
        if (++count >= 200) {
            listing << "… (truncated)\n";
            break;
        }
    }
    const std::string label = short_filename(path) + "/";
    add_chip({ComposerChipKind::File, path, label, listing.str(), ui_quick_action_code()});
    return true;
}

bool MessageComposer::attach_image_path(const std::string& path) {
    if (path.empty()) {
        return false;
    }
    const std::optional<tuinator::TerminalImage> image = load_image_file(path);
    if (!image.has_value()) {
        if (on_attach_error_) {
            on_attach_error_("Could not load image: " + short_filename(path));
        }
        return false;
    }
    std::error_code ec;
    const std::uint64_t fsize = std::filesystem::file_size(std::filesystem::path(path), ec);
    add_image_attachment(*image, short_filename(path), path, ec ? 0 : fsize);
    if (on_attachments_changed_) {
        on_attachments_changed_();
    }
    return true;
}

bool MessageComposer::attach_image_path_async(const std::string& path) {
    if (path.empty()) {
        return false;
    }
    std::error_code ec;
    const std::filesystem::path p(path);
    if (!std::filesystem::is_regular_file(p, ec) || ec) {
        if (on_attach_error_) {
            on_attach_error_("Could not load image: " + short_filename(path));
        }
        return false;
    }
    const std::uint64_t fsize = std::filesystem::file_size(p, ec);
    ComposerImageAttachment placeholder;
    placeholder.id = "img-" + std::to_string(next_image_id_++);
    placeholder.label = short_filename(path);
    placeholder.source_path = path;
    placeholder.size_bytes = ec ? 0 : fsize;
    placeholder.loading = true;
    const std::string id = placeholder.id;
    const std::string label = placeholder.label;
    image_attachments_.push_back(std::move(placeholder));
    mark_layout_dirty();
    mark_dirty();
    if (on_attachments_changed_) {
        on_attachments_changed_();
    }

    auto queue = async_image_queue_;
    std::thread([queue, id, label, path]() {
        PendingImageLoad done;
        done.id = id;
        done.label = label;
        done.image = load_image_file(path);
        done.ok = done.image.has_value() && !done.image->empty();
        std::lock_guard<std::mutex> lock(queue->mu);
        queue->completed.push_back(std::move(done));
    }).detach();
    return true;
}

bool MessageComposer::poll_async_image_loads() {
    std::vector<PendingImageLoad> ready;
    {
        std::lock_guard<std::mutex> lock(async_image_queue_->mu);
        if (async_image_queue_->completed.empty()) {
            return false;
        }
        ready.swap(async_image_queue_->completed);
    }

    bool changed = false;
    for (PendingImageLoad& item : ready) {
        auto it = std::find_if(image_attachments_.begin(), image_attachments_.end(),
                               [&](const ComposerImageAttachment& a) { return a.id == item.id; });
        if (it == image_attachments_.end()) {
            continue;
        }
        if (item.ok && item.image.has_value()) {
            it->image = std::move(*item.image);
            it->loading = false;
            changed = true;
        } else {
            image_attachments_.erase(it);
            changed = true;
            if (on_attach_error_) {
                on_attach_error_("Could not load image: " + item.label);
            }
        }
    }
    if (changed) {
        mark_layout_dirty();
        mark_dirty();
        if (on_attachments_changed_) {
            on_attachments_changed_();
        }
    }
    return changed;
}

tuinator::Rect MessageComposer::plus_bounds() const {
    if (input_bounds_.width < 6 || input_bounds_.height < 4) {
        return {};
    }
    return {input_bounds_.x + 2, input_bounds_.y + input_bounds_.height - 2, 3, 1};
}

tuinator::Rect MessageComposer::submit_bounds() const {
    if (input_bounds_.width < 12 || input_bounds_.height < 4) {
        return {};
    }
    const int label_w = tuinator::text_display_width(submit_button_label());
    const int x = input_bounds_.x + input_bounds_.width - 2 - label_w;
    return {std::max(input_bounds_.x + 2, x), input_bounds_.y + input_bounds_.height - 2, label_w, 1};
}

tuinator::Rect MessageComposer::model_trigger_bounds() const {
    if (input_ == nullptr || input_bounds_.width < 20 || input_bounds_.height < 4) {
        return {};
    }
    if (input_->model_label().empty()) {
        return {};
    }
    const tuinator::Rect plus = plus_bounds();
    const tuinator::Rect send = submit_bounds();
    const int start_x = plus.x + plus.width + 2;
    // Leave room on the right for the call button (3 + 1), mic button (3 + 1), and the Send button.
    const int right_limit = send.x - 9;
    const int avail = right_limit - start_x;
    if (avail < 6) {
        return {};
    }
    int model_max = avail;
    const int pills_w = tool_pills_total_width();
    if (pills_w > 0) {
        // Reserve room for active tool pills right of the model trigger.
        const int reserved = pills_w + 1;
        model_max = std::max(std::min(avail, 14), avail - reserved);
    }
    const int w = model_trigger_width_for(model_max);
    if (w <= 0) {
        return {};
    }
    return {start_x, plus.y, w, 1};
}

bool MessageComposer::plus_hit(tuinator::Point local) const {
    const tuinator::Rect plus = plus_bounds();
    return plus.width > 0 && plus.contains({bounds_.x + local.x, bounds_.y + local.y});
}

bool MessageComposer::model_trigger_hit(tuinator::Point local) const {
    const tuinator::Rect model = model_trigger_bounds();
    return model.width > 0 && model.contains({bounds_.x + local.x, bounds_.y + local.y});
}

bool MessageComposer::submit_hit(tuinator::Point local) const {
    const tuinator::Rect submit = submit_bounds();
    return submit.width > 0 && submit.contains({bounds_.x + local.x, bounds_.y + local.y});
}

void MessageComposer::paint_plus_button(tuinator::PaintContext& ctx, tuinator::Rect area) const {
    if (area.width <= 0) {
        return;
    }
    const tuinator::Rgb surface_bg = ui_corners_rounded() ? ui_main_bg() : ui_input_chrome_fill();
    tuinator::Style style;
    if (palette_.is_open()) {
        style.background_rgb = settings_ui::blend_rgb(surface_bg, ui_accent(), 0.22f);
        style.foreground_rgb = ui_accent();
        style.bold = true;
    } else if (plus_hover_) {
        style.background_rgb = ui_accent();
        style.foreground_rgb = surface_bg;
        style.bold = true;
    } else {
        style.background_rgb = ui_badge_bg();
        style.foreground_rgb = ui_accent();
        style.bold = true;
    }
    const std::string glyph = palette_.is_open() ? " × " : std::string(" ") + std::string(kNfAdd) + " ";
    ctx.canvas.fill_rect(area, ' ', style);
    ctx.canvas.draw_text({area.x, area.y}, glyph, style);
}

tuinator::Rect MessageComposer::call_hangup_bounds() const {
    if (!is_call_active() || input_bounds_.width < 10 || input_bounds_.height < 4) {
        return {};
    }
    const int w = 3;
    const int x = input_bounds_.x + input_bounds_.width - 2 - w;
    return {std::max(input_bounds_.x + 2, x), input_bounds_.y + input_bounds_.height - 2, w, 1};
}

tuinator::Rect MessageComposer::call_mute_bounds() const {
    if (!is_call_active() || input_bounds_.width < 16 || input_bounds_.height < 4) {
        return {};
    }
    const tuinator::Rect hangup = call_hangup_bounds();
    const int w = 3;
    const int x = hangup.x - 1 - w;
    return {std::max(input_bounds_.x + 2, x), input_bounds_.y + input_bounds_.height - 2, w, 1};
}

void MessageComposer::paint_toolbar(tuinator::PaintContext& ctx, tuinator::Rect input_area) const {
    if (input_area.width < 6 || input_area.height < 4) {
        return;
    }

    const int toolbar_y = input_area.height - 2;
    const int divider_y = input_area.height - 3;
    const tuinator::Rgb surface_bg = ui_corners_rounded() ? ui_main_bg() : ui_input_chrome_fill();

    // Clear the toolbar & gap rows inside the frame borders.
    tuinator::Style row_bg;
    row_bg.background_rgb = surface_bg;
    ctx.canvas.fill_rect({1, divider_y, input_area.width - 2, 2}, ' ', row_bg);

    if (is_call_active()) {
        const tuinator::Rect mute_abs = call_mute_bounds();
        const tuinator::Rect hangup_abs = call_hangup_bounds();
        const int right_limit = mute_abs.width > 0 ? (mute_abs.x - input_area.x - 2)
                                : (hangup_abs.width > 0 ? hangup_abs.x - input_area.x - 2 : input_area.width - 3);
        int x = 3;
        int remain = std::max(0, right_limit - x);
        tuinator::Style model_st = row_bg;
        model_st.foreground_rgb = ui_secondary_text();
        auto draw_meta = [&](const std::string& seg) {
            if (seg.empty() || remain <= 0) {
                return;
            }
            const std::size_t bytes = tuinator::text_byte_length_for_width(seg, remain);
            if (bytes == 0) {
                return;
            }
            const std::string draw = seg.substr(0, bytes);
            ctx.canvas.draw_text({x, toolbar_y}, draw, model_st);
            const int dw = tuinator::text_display_width(draw);
            x += dw;
            remain -= dw;
        };
        if (input_ != nullptr && !input_->model_label().empty()) {
            draw_meta(input_->model_label());
            if (!input_->provider_label().empty()) {
                draw_meta(" · " + input_->provider_label());
            }
        }
        if (mute_abs.width > 0) {
            const bool muted = input_ != nullptr && input_->call_muted();
            const std::string glyph = std::string(" ") + std::string(muted ? kNfHeadphonesOff : kNfHeadphones) + " ";
            tuinator::Style mute_st;
            if (call_mute_hover_) {
                mute_st.background_rgb = muted ? ui_status_warn() : ui_accent();
                mute_st.foreground_rgb = surface_bg;
                mute_st.bold = true;
            } else {
                mute_st.background_rgb = ui_badge_bg();
                mute_st.foreground_rgb = muted ? ui_status_warn() : ui_accent();
                mute_st.bold = true;
            }
            const tuinator::Rect local_mute{mute_abs.x - input_area.x, toolbar_y, mute_abs.width, 1};
            ctx.canvas.fill_rect(local_mute, ' ', mute_st);
            ctx.canvas.draw_text({local_mute.x, local_mute.y}, glyph, mute_st);
        }
        if (hangup_abs.width > 0) {
            const std::string glyph = std::string(" ") + std::string(kNfPhoneOff) + " ";
            tuinator::Style hang_st;
            if (call_hangup_hover_) {
                hang_st.background_rgb = ui_danger();
                hang_st.foreground_rgb = surface_bg;
                hang_st.bold = true;
            } else {
                hang_st.background_rgb = ui_badge_bg();
                hang_st.foreground_rgb = ui_danger();
                hang_st.bold = true;
            }
            const tuinator::Rect local_hang{hangup_abs.x - input_area.x, toolbar_y, hangup_abs.width, 1};
            ctx.canvas.fill_rect(local_hang, ' ', hang_st);
            ctx.canvas.draw_text({local_hang.x, local_hang.y}, glyph, hang_st);
        }
        return;
    }

    // Draw a subtle divider line only when the input has multiple visible lines (> 5 rows total).
    if (input_area.height > 5) {
        tuinator::Style rule_style = row_bg;
        rule_style.foreground_rgb = ui_border_chrome();
        const std::string rule = ui_corners_framed() ? ui_frame_border_glyphs().horizontal : std::string("-");
        const int rule_w = std::max(1, tuinator::text_display_width(rule));
        for (int x = 2; x + rule_w <= input_area.width - 2; x += rule_w) {
            ctx.canvas.draw_text({x, divider_y}, rule, rule_style);
        }
    }

    // Plus button (left)
    const tuinator::Rect plus_abs = plus_bounds();
    if (plus_abs.width > 0) {
        paint_plus_button(ctx, {plus_abs.x - input_area.x, toolbar_y, plus_abs.width, 1});
    }

    // Model trigger (next to plus button)
    const tuinator::Rect model_abs = model_trigger_bounds();
    if (model_abs.width > 0 && input_ != nullptr) {
        const int mx = model_abs.x - input_area.x;
        const int mw = model_abs.width;
        tuinator::Style chip_bg = row_bg;
        if (model_hover_) {
            chip_bg.background_rgb = ui_badge_bg();
        }
        ctx.canvas.fill_rect({mx, toolbar_y, mw, 1}, ' ', chip_bg);

        tuinator::Style icon_style = chip_bg;
        icon_style.foreground_rgb = ui_accent();
        icon_style.bold = true;
        tuinator::Style model_style = chip_bg;
        model_style.foreground_rgb = model_hover_ ? ui_text() : ui_text();
        model_style.bold = model_hover_;
        tuinator::Style meta_style = chip_bg;
        meta_style.foreground_rgb = ui_secondary_text();
        tuinator::Style thinking_style = chip_bg;
        thinking_style.foreground_rgb = ui_accent();
        tuinator::Style caret_style = chip_bg;
        caret_style.foreground_rgb = model_hover_ ? ui_accent() : ui_secondary_text();

        int x = mx + 1;
        int remain = std::max(0, mw - 2);
        auto draw_seg = [&](const std::string& seg, const tuinator::Style& st) {
            if (seg.empty() || remain <= 0) {
                return;
            }
            const std::size_t bytes = tuinator::text_byte_length_for_width(seg, remain);
            if (bytes == 0) {
                return;
            }
            const std::string draw = seg.substr(0, bytes);
            ctx.canvas.draw_text({x, toolbar_y}, draw, st);
            const int dw = tuinator::text_display_width(draw);
            x += dw;
            remain -= dw;
        };

        const std::string suffix = " ▾";
        const int suffix_w = tuinator::text_display_width(suffix);
        const int text_budget = std::max(0, remain - suffix_w);
        remain = text_budget;
        draw_seg(std::string(kNfModel) + " ", icon_style);
        draw_seg(input_->model_label(), model_style);
        if (!input_->thinking_mode().empty()) {
            draw_seg(" · " + input_->thinking_mode(), thinking_style);
        }
        if (!input_->provider_label().empty()) {
            draw_seg(" · " + input_->provider_label(), meta_style);
        }
        remain = suffix_w;
        draw_seg(suffix, caret_style);
    }

    // Active tool pills (right of model trigger, left of call/mic/send buttons)
    paint_tool_pills(ctx, input_area, toolbar_y, surface_bg);

    // Send / Stop button (right)
    const tuinator::Rect send_abs = submit_bounds();
    if (send_abs.width > 0 && input_ != nullptr) {
        const bool busy = input_->chrome_busy();
        const bool has_content = !input_->value().empty() || !image_attachments_.empty();
        tuinator::Style send_style;
        if (busy) {
            send_style.background_rgb = submit_hover_ ? ui_danger() : ui_badge_bg();
            send_style.foreground_rgb = submit_hover_ ? ui_input_chrome_fill() : ui_danger();
            send_style.bold = true;
        } else if (submit_hover_ && has_content) {
            send_style.background_rgb = ui_accent();
            send_style.foreground_rgb = ui_input_chrome_fill();
            send_style.bold = true;
        } else if (has_content) {
            send_style.background_rgb = ui_badge_bg();
            send_style.foreground_rgb = ui_accent();
            send_style.bold = true;
        } else {
            send_style.background_rgb = ui_badge_bg();
            send_style.foreground_rgb = ui_secondary_text();
        }
        const tuinator::Rect local_send{send_abs.x - input_area.x, toolbar_y, send_abs.width, 1};
        ctx.canvas.fill_rect(local_send, ' ', send_style);
        ctx.canvas.draw_text({local_send.x, local_send.y}, submit_button_label(), send_style);
    }
}

void MessageComposer::paint_tool_pills(tuinator::PaintContext& ctx, tuinator::Rect input_area, int toolbar_y,
                                       tuinator::Rgb surface_bg) const {
    const std::vector<std::size_t> tools = tool_chip_indices();
    if (tools.empty()) {
        return;
    }
    const settings_ui::Palette pal = settings_ui::palette();
    for (std::size_t k = 0; k < tools.size(); ++k) {
        const tuinator::Rect pill_abs = tool_pill_bounds(k);
        if (pill_abs.width <= 0) {
            break;
        }
        const bool hovered = (static_cast<int>(k) == hovered_tool_chip_);
        const ComposerChip& chip = chips_[tools[k]];
        const std::string label = chip_pill_label(chip, hovered);
        const tuinator::Rgb pill_bg = hovered
                                          ? settings_ui::blend_rgb(pal.bg_chip, pal.semantic_danger_fill, 0.25f)
                                          : settings_ui::blend_rgb(pal.bg_chip, pal.accent_primary, 0.20f);
        const tuinator::Rgb pill_fg = hovered ? pal.semantic_danger_fill : pal.accent_primary;
        settings_ui::draw_pill(ctx.canvas, pill_abs.x - input_area.x, toolbar_y, label, pill_bg, pill_fg,
                               surface_bg, hovered);
    }
}

void MessageComposer::paint_chips(tuinator::PaintContext& ctx, tuinator::Rect area) const {
    const std::vector<std::size_t> attaches = attach_chip_indices();
    if (area.width <= 0 || attaches.empty()) {
        return;
    }
    const tuinator::Rgb row_bg = ui_corners_rounded() ? ui_main_bg() : ui_input_chrome_fill();
    tuinator::Style bg;
    bg.background_rgb = row_bg;
    ctx.canvas.fill_rect({0, 0, area.width, area.height}, ' ', bg);

    const settings_ui::Palette pal = settings_ui::palette();
    for (std::size_t k = 0; k < attaches.size(); ++k) {
        const tuinator::Rect chip_abs = attach_chip_bounds(k);
        if (chip_abs.width <= 0) {
            break;
        }
        const bool hovered = (static_cast<int>(k) == hovered_attach_chip_);
        const ComposerChip& chip = chips_[attaches[k]];
        const std::string label = chip_pill_label(chip, hovered);
        const tuinator::Rgb pill_bg =
            hovered ? settings_ui::blend_rgb(pal.bg_chip, pal.semantic_danger_fill, 0.22f)
                    : settings_ui::blend_rgb(row_bg, pal.accent_primary, 0.14f);
        const tuinator::Rgb pill_fg = hovered ? pal.semantic_danger_fill : pal.text_primary;
        settings_ui::draw_pill(ctx.canvas, chip_abs.x - area.x, 0, label, pill_bg, pill_fg, row_bg, hovered);
    }
}

void MessageComposer::paint(tuinator::PaintContext& ctx) const {
    const tuinator::Rect stream = stream_bounds(bounds_);
    const tuinator::Rect host{bounds_.x, bounds_.y, bounds_.width, bounds_.height};
    const auto paint_in_bounds = [&](tuinator::Rect area, const auto& draw) {
        const int x0 = std::max(area.x, host.x);
        const int y0 = std::max(area.y, host.y);
        const int x1 = std::min(area.x + area.width, host.x + host.width);
        const int y1 = std::min(area.y + area.height, host.y + host.height);
        if (x1 <= x0 || y1 <= y0) {
            return;
        }
        area = {x0, y0, x1 - x0, y1 - y0};
        const tuinator::Rect local{area.x - stream.x, area.y - bounds_.y, area.width, area.height};
        ctx.with_clip(local, [&](tuinator::PaintContext& child_ctx) { draw(child_ctx); });
    };

    if (theme_picker_.is_open()) {
        paint_in_bounds(theme_picker_bounds_, [&](tuinator::PaintContext& child_ctx) { theme_picker_.paint(child_ctx); });
    }
    if (model_picker_.is_open()) {
        paint_in_bounds(model_picker_bounds_,
                        [&](tuinator::PaintContext& child_ctx) { model_picker_.paint(child_ctx); });
    }
    if (thinking_picker_.is_open()) {
        paint_in_bounds(thinking_picker_bounds_,
                        [&](tuinator::PaintContext& child_ctx) { thinking_picker_.paint(child_ctx); });
    }
    if (actor_picker_.is_open()) {
        paint_in_bounds(actor_picker_bounds_,
                        [&](tuinator::PaintContext& child_ctx) { actor_picker_.paint(child_ctx); });
    }
    if (slash_picker_.is_open()) {
        paint_in_bounds(slash_picker_bounds_,
                        [&](tuinator::PaintContext& child_ctx) { slash_picker_.paint(child_ctx); });
    }

    const bool has_inside_attachments = image_attachments_bounds_.height > 0 || chips_bounds_.height > 0;
    const tuinator::Rgb surface_bg = ui_corners_rounded() ? ui_main_bg() : ui_input_chrome_fill();

    if (input_bounds_.width > 0 && input_bounds_.height > 0) {
        paint_in_bounds(input_bounds_, [&](tuinator::PaintContext& child_ctx) {
            if (input_ != nullptr) {
                input_->paint(child_ctx);
            }
            if (has_inside_attachments) {
                // Erase the inner top border row of TextInput so attachments merge seamlessly inside the frame.
                tuinator::Style clear_st;
                clear_st.background_rgb = surface_bg;
                child_ctx.canvas.fill_rect({0, 0, input_bounds_.width, 1}, ' ', clear_st);
            }
            paint_toolbar(child_ctx, input_bounds_);
        });
    }
    if (image_attachments_bounds_.height > 0) {
        paint_in_bounds(image_attachments_bounds_, [&](tuinator::PaintContext& child_ctx) {
            paint_image_attachments(child_ctx, image_attachments_bounds_);
        });
    }
    if (chips_bounds_.height > 0) {
        paint_in_bounds(chips_bounds_,
                        [&](tuinator::PaintContext& child_ctx) { paint_chips(child_ctx, chips_bounds_); });
    }
    if (has_inside_attachments && frame_bounds_.width > 2 && frame_bounds_.height > 2) {
        const bool focused = input_ != nullptr && input_->is_focused();
        const bool rec = input_ != nullptr && input_->is_recording();
        const bool spk = input_ != nullptr && input_->is_speaking();
        const std::optional<tuinator::Rgb> border_override =
            (plan_mode_ && !rec) ? std::optional<tuinator::Rgb>(ui_accent()) : std::nullopt;
        paint_in_bounds(frame_bounds_, [&](tuinator::PaintContext& child_ctx) {
            paint_composer_frame_chrome(child_ctx, frame_bounds_.width, frame_bounds_.height, focused, rec, spk,
                                        border_override);
        });
    }
    if (plan_mode_ && plan_ready_ && frame_bounds_.width > 2) {
        paint_in_bounds(frame_bounds_, [&](tuinator::PaintContext& child_ctx) {
            tuinator::Style st;
            st.foreground_rgb = ui_accent();
            st.background_rgb = surface_bg;
            child_ctx.canvas.draw_text({2, 0}, "[1] Approve  [2] Fresh  [3] Refine  [4] Cancel", st);
        });
    }
    if (frame_bounds_.width > 2 && frame_bounds_.height > 2) {
        paint_in_bounds(frame_bounds_,
                        [&](tuinator::PaintContext& child_ctx) { paint_agent_border_label(child_ctx); });
    }
}

void MessageComposer::paint_agent_border_label(tuinator::PaintContext& ctx) const {
    if (agent_label_.empty() || !ui_corners_framed() || frame_bounds_.width < 10) {
        return;
    }
    if (input_ != nullptr && (input_->is_recording() || input_->is_call_active())) {
        return;
    }
    if (plan_mode_ && plan_ready_) {
        return;
    }

    const int max_name_w = std::max(1, frame_bounds_.width - 8);
    std::string shown = agent_label_;
    if (tuinator::text_display_width(shown) > max_name_w) {
        if (max_name_w == 1) {
            shown = "…";
        } else {
            const std::size_t bytes = tuinator::text_byte_length_for_width(shown, max_name_w - 1);
            shown = shown.substr(0, bytes) + "…";
        }
    }

    const std::string badge = std::string(" ") + shown + " ";
    const int badge_w = tuinator::text_display_width(badge);
    const int x = 2;
    if (x + badge_w >= frame_bounds_.width - 2) {
        return;
    }

    const tuinator::Rgb canvas_bg = ui_main_bg();
    tuinator::Style pad;
    pad.background_rgb = canvas_bg;
    tuinator::Style name_style = pad;
    name_style.foreground_rgb = ui_accent();
    name_style.bold = true;

    ctx.canvas.fill_rect({x, 0, badge_w, 1}, ' ', pad);
    ctx.canvas.draw_text({x, 0}, " ", pad);
    ctx.canvas.draw_text({x + 1, 0}, shown, name_style);
    ctx.canvas.draw_text({x + 1 + tuinator::text_display_width(shown), 0}, " ", pad);
}

bool MessageComposer::theme_picker_navigation_key(const tuinator::KeyPress& key) {
    switch (key.key) {
    case tuinator::Key::Up:
    case tuinator::Key::Down:
    case tuinator::Key::PageUp:
    case tuinator::Key::PageDown:
    case tuinator::Key::Home:
    case tuinator::Key::End:
        return true;
    default:
        return false;
    }
}

bool MessageComposer::has_focused_descendant() const {
    if (input_ != nullptr && (input_->is_focused() || input_->has_focused_descendant())) {
        return true;
    }
    return tuinator::Widget::has_focused_descendant();
}

bool MessageComposer::route_theme_picker_key(const tuinator::KeyPress& key) {
    if (!theme_picker_.is_open()) {
        return false;
    }
    if (key.key == tuinator::Key::Escape || ui_keybinding_matches(theme_picker_shortcut_, key)) {
        close_theme_picker(false);
        return true;
    }
    if (ui_key_theme_picker_list_prev(key)) {
        theme_picker_.move_selection(-1);
        return true;
    }
    if (ui_key_theme_picker_list_next(key)) {
        theme_picker_.move_selection(1);
        return true;
    }
    if (key.key == tuinator::Key::PageUp) {
        theme_picker_.move_page(-5);
        return true;
    }
    if (key.key == tuinator::Key::PageDown) {
        theme_picker_.move_page(5);
        return true;
    }
    if (key.key == tuinator::Key::Home) {
        theme_picker_.jump_selection(false);
        return true;
    }
    if (key.key == tuinator::Key::End) {
        theme_picker_.jump_selection(true);
        return true;
    }
    if (key.key == tuinator::Key::Enter) {
        confirm_theme_picker_selection();
        return true;
    }
    return false;
}

void MessageComposer::confirm_theme_picker_selection() {
    if (!theme_picker_.is_open()) {
        return;
    }
    theme_picker_.commit_selection();
    close_theme_picker(true);
}

bool MessageComposer::route_palette_key(const tuinator::KeyPress& key) {
    if (!palette_.is_open()) {
        return false;
    }
    const bool slash_mode =
        input_ != nullptr && !input_->value().empty() && input_->value()[0] == '/';
    if (slash_mode) {
        switch (key.key) {
        case tuinator::Key::Up:
        case tuinator::Key::Down:
        case tuinator::Key::Left:
        case tuinator::Key::Right:
        case tuinator::Key::Enter:
        case tuinator::Key::Escape:
        case tuinator::Key::Tab:
            return palette_.handle_keypress(key);
        default:
            return false;
        }
    }
    return palette_.handle_keypress(key);
}

void MessageComposer::set_vim_key_intercept(VimKeyIntercept handler) {
    vim_key_intercept_ = std::move(handler);
    sync_palette_key_intercept();
}

void MessageComposer::sync_palette_key_intercept() {
    if (input_ == nullptr || theme_picker_.is_open() || actor_picker_.is_open() || slash_picker_.is_open() ||
        model_picker_.is_open() || thinking_picker_.is_open()) {
        return;
    }
    if (palette_.is_open()) {
        input_->set_composer_intercept_key(
            [this](const tuinator::KeyPress& key) { return route_palette_key(key); });
    } else if (vim_key_intercept_) {
        input_->set_composer_intercept_key(vim_key_intercept_);
    } else {
        input_->set_composer_intercept_key({});
    }
}

bool MessageComposer::route_plan_handoff_key(const tuinator::KeyPress& key) {
    if (!plan_mode_ || !plan_ready_ || !on_plan_handoff_) {
        return false;
    }
    if (input_ != nullptr && !input_->value().empty()) {
        return false;
    }
    if (is_composer_overlay_open()) {
        return false;
    }
    std::string command;
    switch (key.character) {
    case '1':
        command = "/plan approve";
        break;
    case '2':
        command = "/plan approve fresh";
        break;
    case '3':
        command = "/plan refine";
        break;
    case '4':
        command = "/plan exit";
        break;
    default:
        return false;
    }
    on_plan_handoff_(command);
    return true;
}

bool MessageComposer::handle_event(const tuinator::Event& event) {
    if (const auto* key = std::get_if<tuinator::KeyPress>(&event)) {
        if (route_plan_handoff_key(*key)) {
            mark_dirty();
            return true;
        }
    }
    if (actor_picker_.is_open()) {
        if (const auto* key = std::get_if<tuinator::KeyPress>(&event)) {
            if (route_actor_picker_key(*key)) {
                mark_dirty();
                return true;
            }
        }
        if (const auto* mouse = std::get_if<tuinator::MouseEvent>(&event)) {
            if (mouse->button == tuinator::MouseButton::Left && mouse->action == tuinator::MouseAction::Release) {
                int visible_row = -1;
                const tuinator::Point picker_local{mouse->position.x - actor_picker_bounds_.x,
                                                   mouse->position.y - actor_picker_bounds_.y};
                if (actor_picker_.hit_test_row(picker_local, visible_row)) {
                    actor_picker_.select_visible_row(visible_row);
                    confirm_actor_picker_selection();
                    return true;
                }
            }
            if (mouse->action == tuinator::MouseAction::WheelUp || mouse->action == tuinator::MouseAction::WheelDown) {
                const tuinator::Point picker_local{mouse->position.x - actor_picker_bounds_.x,
                                                   mouse->position.y - actor_picker_bounds_.y};
                if (picker_local.x >= 0 && picker_local.y >= 0 && picker_local.x < actor_picker_bounds_.width &&
                    picker_local.y < actor_picker_bounds_.height) {
                    const int delta = mouse->action == tuinator::MouseAction::WheelUp ? -1 : 1;
                    actor_picker_.move_selection(delta);
                    mark_dirty();
                    return true;
                }
            }
        }
    }

    if (slash_picker_.is_open()) {
        if (const auto* key = std::get_if<tuinator::KeyPress>(&event)) {
            if (route_slash_picker_key(*key)) {
                mark_dirty();
                return true;
            }
        }
        if (const auto* mouse = std::get_if<tuinator::MouseEvent>(&event)) {
            if (mouse->button == tuinator::MouseButton::Left && mouse->action == tuinator::MouseAction::Release) {
                int visible_row = -1;
                const tuinator::Point picker_local{mouse->position.x - slash_picker_bounds_.x,
                                                   mouse->position.y - slash_picker_bounds_.y};
                if (slash_picker_.hit_test_row(picker_local, visible_row)) {
                    slash_picker_.select_visible_row(visible_row);
                    confirm_slash_picker_selection();
                    return true;
                }
            }
            if (mouse->action == tuinator::MouseAction::WheelUp || mouse->action == tuinator::MouseAction::WheelDown) {
                const tuinator::Point picker_local{mouse->position.x - slash_picker_bounds_.x,
                                                   mouse->position.y - slash_picker_bounds_.y};
                if (picker_local.x >= 0 && picker_local.y >= 0 && picker_local.x < slash_picker_bounds_.width &&
                    picker_local.y < slash_picker_bounds_.height) {
                    const int delta = mouse->action == tuinator::MouseAction::WheelUp ? -1 : 1;
                    slash_picker_.move_selection(delta);
                    mark_dirty();
                    return true;
                }
            }
        }
    }

    if (model_picker_.is_open()) {
        if (const auto* key = std::get_if<tuinator::KeyPress>(&event)) {
            if (route_model_picker_key(*key)) {
                mark_dirty();
                return true;
            }
        }
        if (const auto* mouse = std::get_if<tuinator::MouseEvent>(&event)) {
            if (mouse->button == tuinator::MouseButton::Left && mouse->action == tuinator::MouseAction::Release) {
                int visible_row = -1;
                const tuinator::Point picker_local{mouse->position.x - model_picker_bounds_.x,
                                                   mouse->position.y - model_picker_bounds_.y};
                if (model_picker_.hit_test_row(picker_local, visible_row)) {
                    model_picker_.select_visible_row(visible_row);
                    confirm_model_picker_selection();
                    return true;
                }
            }
        }
    }
    if (thinking_picker_.is_open()) {
        if (const auto* key = std::get_if<tuinator::KeyPress>(&event)) {
            if (route_thinking_picker_key(*key)) {
                mark_dirty();
                return true;
            }
        }
        if (const auto* mouse = std::get_if<tuinator::MouseEvent>(&event)) {
            if (mouse->button == tuinator::MouseButton::Left && mouse->action == tuinator::MouseAction::Release) {
                int visible_row = -1;
                const tuinator::Point picker_local{mouse->position.x - thinking_picker_bounds_.x,
                                                   mouse->position.y - thinking_picker_bounds_.y};
                if (thinking_picker_.hit_test_row(picker_local, visible_row)) {
                    thinking_picker_.select_visible_row(visible_row);
                    confirm_thinking_picker_selection();
                    return true;
                }
            }
        }
    }
    if (theme_picker_.is_open()) {
        if (const auto* key = std::get_if<tuinator::KeyPress>(&event)) {
            if (route_theme_picker_key(*key)) {
                mark_dirty();
                return true;
            }
        }
        if (const auto* mouse = std::get_if<tuinator::MouseEvent>(&event)) {
            const tuinator::Point local{mouse->position.x - bounds_.x, mouse->position.y - bounds_.y};
            if (mouse->button == tuinator::MouseButton::Left && mouse->action == tuinator::MouseAction::Release) {
                int visible_row = -1;
                const tuinator::Point picker_local{mouse->position.x - theme_picker_bounds_.x,
                                                   mouse->position.y - theme_picker_bounds_.y};
                if (theme_picker_.hit_test_row(picker_local, visible_row)) {
                    theme_picker_.select_visible_row(visible_row);
                    confirm_theme_picker_selection();
                    return true;
                }
            }
            if (mouse->action == tuinator::MouseAction::WheelUp || mouse->action == tuinator::MouseAction::WheelDown) {
                const tuinator::Point picker_local{mouse->position.x - theme_picker_bounds_.x,
                                                   mouse->position.y - theme_picker_bounds_.y};
                if (picker_local.x >= 0 && picker_local.y >= 0 && picker_local.x < theme_picker_bounds_.width &&
                    picker_local.y < theme_picker_bounds_.height) {
                    const int delta = mouse->action == tuinator::MouseAction::WheelUp ? -1 : 1;
                    theme_picker_.move_selection(delta);
                    mark_dirty();
                    return true;
                }
            }
        }
    }

    // Floating overlay event routing when hosted by ChatInputBar / AppShell runs before MessageComposer::handle_event.
    if (!overlay_hosted_externally_ && palette_.is_open()) {
        if (const auto* mouse = std::get_if<tuinator::MouseEvent>(&event)) {
            const tuinator::Point local{mouse->position.x - bounds_.x, mouse->position.y - bounds_.y};
            if (mouse->button == tuinator::MouseButton::Left && mouse->action == tuinator::MouseAction::Release &&
                plus_hit(local)) {
                close_palette();
                return true;
            }
        }
        if (palette_.handle_event(event)) {
            mark_dirty();
            return true;
        }
    }

    if (const auto* mouse = std::get_if<tuinator::MouseEvent>(&event)) {
        const tuinator::Point local{mouse->position.x - bounds_.x, mouse->position.y - bounds_.y};
        if (mouse->action == tuinator::MouseAction::Move) {
            if (is_call_active()) {
                const tuinator::Point global{bounds_.x + local.x, bounds_.y + local.y};
                const bool mh = call_mute_bounds().contains(global);
                const bool hh = call_hangup_bounds().contains(global);
                if (mh != call_mute_hover_ || hh != call_hangup_hover_) {
                    call_mute_hover_ = mh;
                    call_hangup_hover_ = hh;
                    mark_dirty();
                }
            } else {
                const bool ph = plus_hit(local);
                const bool mh = model_trigger_hit(local);
                const bool sh = submit_hit(local);

                int new_tool_hover = -1;
                const std::vector<std::size_t> tools = tool_chip_indices();
                for (std::size_t k = 0; k < tools.size(); ++k) {
                    if (tool_pill_bounds(k).contains(mouse->position)) {
                        new_tool_hover = static_cast<int>(k);
                        break;
                    }
                }

                int new_attach_hover = -1;
                const std::vector<std::size_t> attaches = attach_chip_indices();
                for (std::size_t k = 0; k < attaches.size(); ++k) {
                    if (attach_chip_bounds(k).contains(mouse->position)) {
                        new_attach_hover = static_cast<int>(k);
                        break;
                    }
                }

                int new_img_hover = -1;
                for (std::size_t i = 0; i < image_attachments_.size(); ++i) {
                    if (image_attachment_chip_bounds(i).contains(mouse->position)) {
                        new_img_hover = static_cast<int>(i);
                        break;
                    }
                }

                if (ph != plus_hover_ || mh != model_hover_ || sh != submit_hover_ ||
                    new_tool_hover != hovered_tool_chip_ || new_attach_hover != hovered_attach_chip_ ||
                    new_img_hover != hovered_image_index_ || call_mute_hover_ || call_hangup_hover_) {
                    plus_hover_ = ph;
                    model_hover_ = mh;
                    submit_hover_ = sh;
                    hovered_tool_chip_ = new_tool_hover;
                    hovered_attach_chip_ = new_attach_hover;
                    hovered_image_index_ = new_img_hover;
                    call_mute_hover_ = false;
                    call_hangup_hover_ = false;
                    mark_dirty();
                }
            }
        }
        if (mouse->button == tuinator::MouseButton::Left && is_call_active()) {
            const tuinator::Point global{bounds_.x + local.x, bounds_.y + local.y};
            if (mouse->action == tuinator::MouseAction::Press || mouse->action == tuinator::MouseAction::Click) {
                return true;
            }
            if (mouse->action == tuinator::MouseAction::Release) {
                if (call_mute_bounds().contains(global)) {
                    if (on_call_mute_) {
                        on_call_mute_();
                    }
                    return true;
                }
                if (call_hangup_bounds().contains(global)) {
                    if (on_call_hangup_) {
                        on_call_hangup_();
                    }
                    return true;
                }
                return true;
            }
        }
        if (mouse->button == tuinator::MouseButton::Left && mouse->action == tuinator::MouseAction::Release) {
            if (plus_hit(local)) {
                if (palette_.is_open()) {
                    close_palette();
                } else {
                    open_palette_with_trigger("");
                }
                return true;
            }
            if (model_trigger_hit(local)) {
                if (on_open_model_picker_) {
                    on_open_model_picker_();
                }
                return true;
            }
            if (submit_hit(local)) {
                trigger_submit_or_cancel();
                return true;
            }
            {
                const std::vector<std::size_t> tools = tool_chip_indices();
                for (std::size_t k = 0; k < tools.size(); ++k) {
                    if (tool_pill_bounds(k).contains(mouse->position)) {
                        remove_chip_at(tools[k]);
                        return true;
                    }
                }
            }
            if (!image_attachments_.empty() || !attach_chip_indices().empty()) {
                std::size_t index = 0;
                bool remove_button = false;
                if (image_attachment_hit(mouse->position, &index, &remove_button)) {
                    if (remove_button) {
                        image_attachments_.erase(image_attachments_.begin() + static_cast<std::ptrdiff_t>(index));
                        hovered_image_index_ = -1;
                        mark_layout_dirty();
                        if (on_attachments_changed_) {
                            on_attachments_changed_();
                        }
                    } else if (on_image_preview_) {
                        on_image_preview_(image_attachments_[index].image, image_attachments_[index].label);
                    }
                    mark_dirty();
                    return true;
                }
                const std::vector<std::size_t> attaches = attach_chip_indices();
                for (std::size_t k = 0; k < attaches.size(); ++k) {
                    const tuinator::Rect card = attach_chip_bounds(k);
                    if (!card.contains(mouse->position)) {
                        continue;
                    }
                    const int local_x = mouse->position.x - card.x;
                    const int local_y = mouse->position.y - card.y;
                    if (local_y == 0 && local_x >= card.width - 3) {
                        remove_chip_at(attaches[k]);
                        if (on_attachments_changed_) {
                            on_attachments_changed_();
                        }
                        return true;
                    }
                    return true;
                }
            }
        }
    }

    if (input_ != nullptr && input_->handle_event(event)) {
        return true;
    }
    return false;
}

tuinator::Widget* MessageComposer::hit_test(tuinator::Point point) {
    if (!bounds_.contains(point)) {
        return nullptr;
    }
    if (palette_.is_open()) {
        if (palette_.hit_test(point)) {
            return this;
        }
    }
    if (input_ != nullptr) {
        return input_->hit_test(point);
    }
    return this;
}

tuinator::Widget* MessageComposer::hit_test_focusable(tuinator::Point point) {
    if (palette_.is_open()) {
        return this;
    }
    if ((theme_picker_.is_open() || actor_picker_.is_open() || slash_picker_.is_open() || model_picker_.is_open() ||
         thinking_picker_.is_open()) &&
        input_ != nullptr) {
        return input_->hit_test_focusable(point);
    }
    if (input_ != nullptr) {
        return input_->hit_test_focusable(point);
    }
    return nullptr;
}

void MessageComposer::collect_focusable(std::vector<tuinator::Widget*>& out) {
    if (input_ != nullptr) {
        input_->collect_focusable(out);
    }
}

void MessageComposer::for_each_descendant(const std::function<void(tuinator::Widget*)>& visitor) {
    if (input_ != nullptr) {
        visitor(input_.get());
        input_->for_each_descendant(visitor);
    }
    visitor(&palette_);
    palette_.for_each_descendant(visitor);
    if (plan_mode_) {
        visitor(&plan_badge_mark_);
    }
    if (plan_mode_ && plan_ready_) {
        visitor(&plan_handoff_mark_);
    }
    Widget::for_each_descendant(visitor);
}

void MessageComposer::for_each_descendant(const std::function<void(const tuinator::Widget*)>& visitor) const {
    if (input_ != nullptr) {
        visitor(input_.get());
        input_->for_each_descendant(visitor);
    }
    visitor(&palette_);
    palette_.for_each_descendant(visitor);
    if (plan_mode_) {
        visitor(&plan_badge_mark_);
    }
    if (plan_mode_ && plan_ready_) {
        visitor(&plan_handoff_mark_);
    }
    Widget::for_each_descendant(visitor);
}

void MessageComposer::rebuild_actor_picker_entries() {
    if (host_context_) {
        ctx_cache_ = host_context_();
    }
    if ((!file_index_built_ || file_index_work_dir_ != ctx_cache_.work_dir) && !ctx_cache_.work_dir.empty()) {
        file_index_ = list_workspace_files(ctx_cache_.work_dir);
        file_index_work_dir_ = ctx_cache_.work_dir;
        file_index_built_ = true;
    }

    std::vector<ComposerFuzzyPickerItem> entries;
    for (const std::string& packed : ctx_cache_.template_mentions) {
        const std::size_t tab = packed.find('\t');
        if (tab == std::string::npos) {
            continue;
        }
        const std::string id = packed.substr(0, tab);
        const std::string label = packed.substr(tab + 1);
        ComposerFuzzyPickerItem item;
        item.id = "actor." + id;
        item.line = id + "  ·  " + label + "  actor template";
        std::string meta = id + " " + label + " actor persona template @mention";
        for (char& ch : meta) {
            if (ch == '-') {
                ch = ' ';
            }
        }
        item.meta = std::move(meta);
        item.label = label + "  @" + id;
        entries.push_back(std::move(item));
    }
    for (const std::string& packed : ctx_cache_.pack_mentions) {
        const std::size_t tab = packed.find('\t');
        if (tab == std::string::npos) {
            continue;
        }
        const std::string id = packed.substr(0, tab);
        const std::string label = packed.substr(tab + 1);
        ComposerFuzzyPickerItem item;
        item.id = "pack." + id;
        item.line = id + "  ·  " + label + "  context pack";
        item.meta = id + " " + label + " lore pack context @mention";
        item.label = "📚 " + label;
        entries.push_back(std::move(item));
    }

    std::string filter;
    if (actor_picker_.is_open() && input_ != nullptr) {
        filter = input_->value();
    }

    // Files are optional in @-mention: only search the workspace index when the user is
    // clearly looking for a path, so actors/templates are not drowned out by ~/Downloads noise.
    constexpr std::size_t kMinFileFilterLen = 3;
    constexpr int kMaxFilePickerRows = 8;
    const bool want_files = filter.size() >= kMinFileFilterLen &&
                            (filter.find('/') != std::string::npos || filter.find('.') != std::string::npos ||
                             filter.find('\\') != std::string::npos);
    if (want_files && !file_index_.empty()) {
        std::vector<std::string> file_lines;
        std::vector<std::string> file_meta;
        file_lines.reserve(file_index_.size());
        file_meta.reserve(file_index_.size());
        for (const WorkspaceFileEntry& entry : file_index_) {
            file_lines.push_back(entry.display);
            file_meta.push_back(entry.path);
        }
        std::vector<int> file_hits = skim_fuzzy_filter_indices(filter, file_lines, file_meta, file_meta);
        int shown = 0;
        for (int idx : file_hits) {
            if (idx < 0 || idx >= static_cast<int>(file_index_.size())) {
                continue;
            }
            if (++shown > kMaxFilePickerRows) {
                break;
            }
            const WorkspaceFileEntry& entry = file_index_[static_cast<std::size_t>(idx)];
            ComposerFuzzyPickerItem item;
            item.id = "file." + entry.path;
            item.line = entry.display + "  file";
            item.meta = entry.path + " " + entry.display + " workspace file @mention";
            item.label = "📄 " + entry.display;
            entries.push_back(std::move(item));
        }
    }

    actor_picker_.set_entries(std::move(entries));
}

void MessageComposer::close_actor_picker() {
    if (!actor_picker_.is_open()) {
        actor_mention_at_ = std::string::npos;
        actor_stash_prefix_.clear();
        return;
    }
    actor_picker_.close();
    if (input_ != nullptr && !theme_picker_.is_open()) {
        if (actor_mention_at_ != std::string::npos) {
            input_->set_value(actor_stash_prefix_);
            input_->set_placeholder(default_input_placeholder_);
        }
        input_->set_composer_intercept_key({});
    }
    actor_mention_at_ = std::string::npos;
    actor_stash_prefix_.clear();
    if (!palette_.is_open() && !theme_picker_.is_open() && on_palette_open_changed_) {
        on_palette_open_changed_(false);
    }
    mark_layout_dirty();
    mark_dirty();
}

void MessageComposer::confirm_actor_picker_selection() {
    if (!actor_picker_.is_open() || input_ == nullptr || actor_mention_at_ == std::string::npos) {
        close_actor_picker();
        return;
    }
    const std::string row_id = actor_picker_.selected_id();
    if (row_id.empty()) {
        return;
    }

    const std::string prefix = actor_stash_prefix_;
    actor_stash_prefix_.clear();
    actor_mention_at_ = std::string::npos;
    actor_picker_.close();
    input_->set_placeholder(default_input_placeholder_);
    input_->set_composer_intercept_key({});

    if (row_id.rfind("actor.", 0) == 0) {
        const std::string id = row_id.substr(6);
        input_->set_value(prefix + "@" + id + " ");
    } else if (row_id == "pack.__none") {
        return;
    } else if (row_id.rfind("pack.", 0) == 0) {
        const std::string id = row_id.substr(5);
        std::string label = id;
        const std::size_t slash = id.find('/');
        if (slash != std::string::npos && slash + 1 < id.size()) {
            label = id.substr(slash + 1);
        }
        input_->set_value(prefix);
        add_chip({ComposerChipKind::Context, id, label, "", ui_status_warn()});
    } else if (row_id.rfind("file.", 0) == 0) {
        const std::string path = row_id.substr(5);
        input_->set_value(prefix);
        const std::string snippet = read_file_snippet(path);
        add_chip({ComposerChipKind::File, path, path, snippet, ui_quick_action_code()});
    } else {
        input_->set_value(prefix);
    }

    if (!palette_.is_open() && !theme_picker_.is_open() && on_palette_open_changed_) {
        on_palette_open_changed_(false);
    }
    mark_layout_dirty();
    mark_dirty();
}

bool MessageComposer::route_actor_picker_key(const tuinator::KeyPress& key) {
    return actor_picker_.route_key(
        key, [this]() { close_actor_picker(); }, [this]() { confirm_actor_picker_selection(); });
}

void MessageComposer::sync_actor_mention_from_input() {
    if (input_ == nullptr || theme_picker_.is_open() || actor_picker_.is_open() || slash_picker_.is_open() ||
        model_picker_.is_open() || thinking_picker_.is_open()) {
        return;
    }
    const std::string& value = input_->value();
    if (value.empty()) {
        close_actor_picker();
        return;
    }
    if (!value.empty() && value[0] == '/') {
        close_actor_picker();
        return;
    }
    const std::size_t at = value.rfind('@');
    if (at == std::string::npos) {
        close_actor_picker();
        return;
    }
    if (at > 0) {
        const char prev = value[at - 1];
        if (prev != ' ' && prev != '\n' && prev != '\t') {
            close_actor_picker();
            return;
        }
    }
    const std::string token = value.substr(at + 1);
    if (token.find_first_of(" \t\n") != std::string::npos) {
        close_actor_picker();
        return;
    }
    if (palette_.is_open()) {
        palette_.close();
        if (on_palette_open_changed_) {
            on_palette_open_changed_(false);
        }
        mark_layout_dirty();
    }
    actor_mention_at_ = at;
    actor_stash_prefix_ = value.substr(0, at);
    rebuild_actor_picker_entries();
    if (!actor_picker_.is_open()) {
        actor_picker_.open();
        if (input_ != nullptr) {
            const std::string ph = ui_tr("common", "actor_picker.filter_placeholder");
            input_->set_placeholder(ph.empty() ? "Filter actors…" : ph);
            input_->set_composer_intercept_key(
                [this](const tuinator::KeyPress& key) { return route_actor_picker_key(key); });
            input_->set_value(token);
        }
        if (on_palette_open_changed_) {
            on_palette_open_changed_(true);
        }
        mark_layout_dirty();
    }
    actor_picker_.set_filter(token);
    mark_dirty();
}

void MessageComposer::sync_trigger_from_input() {
    if (input_ == nullptr) {
        return;
    }
    const std::string& value = input_->value();
    if (value.empty()) {
        close_actor_picker();
        close_slash_picker();
        slash_picker_dismissed_ = false;
        return;
    }
    if (value[0] == '/') {
        close_actor_picker();
        if (palette_.is_open()) {
            palette_.close();
            if (on_palette_open_changed_) {
                on_palette_open_changed_(false);
            }
            mark_layout_dirty();
        }
        sync_slash_picker_from_input();
        return;
    }
    slash_picker_dismissed_ = false;
    close_slash_picker();
    if (palette_.is_open()) {
        palette_.close();
        if (on_palette_open_changed_) {
            on_palette_open_changed_(false);
        }
        mark_layout_dirty();
    }
    sync_actor_mention_from_input();
}

void MessageComposer::open_palette_with_trigger(const std::string& filter) {
    if (theme_picker_.is_open() || actor_picker_.is_open() || slash_picker_.is_open() || model_picker_.is_open() ||
        thinking_picker_.is_open()) {
        return;
    }
    close_actor_picker();
    if (input_ != nullptr) {
        const std::string& value = input_->value();
        if (!value.empty() && value[0] == '@') {
            return;
        }
        const std::size_t at = value.rfind('@');
        if (at != std::string::npos) {
            const std::string tail = value.substr(at + 1);
            if (tail.find_first_of(" \t\n") == std::string::npos) {
                return;
            }
        }
    }
    if (host_context_) {
        ctx_cache_ = host_context_();
    }
    if ((!file_index_built_ || file_index_work_dir_ != ctx_cache_.work_dir) && !ctx_cache_.work_dir.empty()) {
        file_index_ = list_workspace_files(ctx_cache_.work_dir);
        file_index_work_dir_ = ctx_cache_.work_dir;
        file_index_built_ = true;
    }
    rebuild_palette_rows(filter);
    palette_.set_filter(filter);
    palette_.open();
    sync_palette_key_intercept();
    if (on_palette_open_changed_) {
        on_palette_open_changed_(true);
    }
    mark_layout_dirty();
    mark_dirty();
}

void MessageComposer::close_palette() {
    palette_.close();
    sync_palette_key_intercept();
    if (input_ != nullptr) {
        std::string value = input_->value();
        if (!value.empty() && value[0] == '/') {
            const auto end = value.find_first_not_of(" \t", 1);
            if (end == std::string::npos) {
                input_->set_value("");
            }
        }
    }
    mark_layout_dirty();
    mark_dirty();
}

void MessageComposer::rebuild_palette_rows(const std::string& filter) {
    std::vector<ComposerPaletteRow> rows;

    // ── ATTACH section (top) ────────────────────────────────────────────────
    {
        ComposerPaletteRow r;
        r.id = "menu.attach_file";
        r.section = "attach";
        r.section_title = "ATTACH";
        r.icon = kNfFile;
        r.title = "File or Folder";
        r.submenu = true;
        rows.push_back(std::move(r));
    }
    {
        ComposerPaletteRow r;
        r.id = "attach.browse_file";
        r.section = "menu.attach_file";
        r.icon = kNfFile;
        r.title = "Browse file…";
        rows.push_back(std::move(r));
    }
    {
        ComposerPaletteRow r;
        r.id = "attach.browse_folder";
        r.section = "menu.attach_file";
        r.icon = kNfFolder;
        r.title = "Browse folder…";
        rows.push_back(std::move(r));
    }
    int shown = 0;
    for (const WorkspaceFileEntry& entry : file_index_) {
        if (++shown > 24) {
            break;
        }
        ComposerPaletteRow r;
        r.id = "file." + entry.path;
        r.section = "menu.attach_file";
        r.icon = kNfFile;
        r.title = entry.display;
        rows.push_back(std::move(r));
    }

    {
        ComposerPaletteRow r;
        r.id = "menu.attach_image";
        r.section = "attach";
        r.icon = kNfImage;
        r.title = "Image";
        r.submenu = true;
        rows.push_back(std::move(r));
    }
    {
        ComposerPaletteRow r;
        r.id = "attach.image_clipboard";
        r.section = "menu.attach_image";
        r.icon = kNfImage;
        r.title = "Paste from clipboard";
        if (ctx_cache_.clipboard_has_image) {
            r.hint = "ready";
        }
        rows.push_back(std::move(r));
    }
    {
        ComposerPaletteRow r;
        r.id = "attach.image_browse";
        r.section = "menu.attach_image";
        r.icon = kNfFolder;
        r.title = "Browse image…";
        rows.push_back(std::move(r));
    }

    {
        ComposerPaletteRow r;
        r.id = "menu.attach_pack";
        r.section = "attach";
        r.icon = kNfBook;
        r.title = "Pack";
        r.submenu = true;
        rows.push_back(std::move(r));
    }
    std::vector<std::string> seen_packs;
    auto push_pack_list = [&](const std::vector<std::string>& entries, const char* scope_hint) {
        for (const std::string& packed : entries) {
            const std::size_t tab = packed.find('\t');
            if (tab == std::string::npos) {
                continue;
            }
            const std::string id = packed.substr(0, tab);
            const std::string label = packed.substr(tab + 1);
            if (id.empty() || std::find(seen_packs.begin(), seen_packs.end(), id) != seen_packs.end()) {
                continue;
            }
            seen_packs.push_back(id);
            ComposerPaletteRow r;
            r.id = "pack." + id;
            r.section = "menu.attach_pack";
            r.icon = kNfBook;
            r.title = label;
            r.subtitle = id;
            if (scope_hint != nullptr) {
                r.hint = scope_hint;
            }
            rows.push_back(std::move(r));
        }
    };
    push_pack_list(ctx_cache_.local_packs, "local");
    push_pack_list(ctx_cache_.global_packs, "global");
    if (seen_packs.empty()) {
        push_pack_list(ctx_cache_.pack_mentions, nullptr);
    }
    if (seen_packs.empty()) {
        ComposerPaletteRow r;
        r.id = "pack.__none";
        r.section = "menu.attach_pack";
        r.title = "No packs";
        rows.push_back(std::move(r));
    }

    {
        ComposerPaletteRow r;
        r.id = "mode.plan";
        r.section = "attach";
        r.icon = kNfBolt;
        r.title = "Plan";
        r.active = plan_mode_;
        rows.push_back(std::move(r));
    }

    // ── TOOLS section (bottom, mutually exclusive) ──────────────────────────
    {
        ComposerPaletteRow r;
        r.id = "tool.web_search";
        r.section = "tools";
        r.section_title = "TOOLS";
        r.icon = kNfWeb;
        r.title = "Web Search";
        r.active = has_chip(ComposerChipKind::WebSearch, "web_search");
        r.separator_before = true;
        rows.push_back(std::move(r));
    }
    {
        ComposerPaletteRow r;
        r.id = "tool.deep_research";
        r.section = "tools";
        r.icon = kNfSearch;
        r.title = "Deep Research";
        r.active = has_chip(ComposerChipKind::DeepResearch, "deep_research");
        rows.push_back(std::move(r));
    }
    {
        ComposerPaletteRow r;
        r.id = "tool.create_image";
        r.section = "tools";
        r.icon = kNfPalette;
        r.title = "Create Image";
        r.active = has_chip(ComposerChipKind::CreateImage, "create_image");
        rows.push_back(std::move(r));
    }

    palette_.set_rows(std::move(rows));
    palette_.set_filter(filter);
}

void MessageComposer::toggle_tool_chip(ComposerChip chip) {
    const bool already_active = has_chip(chip.kind, chip.id);
    if (is_exclusive_composer_tool(chip.kind)) {
        // TOOLS are mutually exclusive: selecting one clears any other active tool.
        chips_.erase(std::remove_if(chips_.begin(), chips_.end(),
                                    [](const ComposerChip& c) { return is_exclusive_composer_tool(c.kind); }),
                     chips_.end());
        hovered_tool_chip_ = -1;
        if (!already_active) {
            chips_.push_back(std::move(chip));
        }
    } else {
        auto it = std::find_if(chips_.begin(), chips_.end(),
                               [&](const ComposerChip& c) { return c.kind == chip.kind && c.id == chip.id; });
        if (it != chips_.end()) {
            chips_.erase(it);
            hovered_tool_chip_ = -1;
        } else {
            chips_.push_back(std::move(chip));
        }
    }
    mark_layout_dirty();
    mark_dirty();
}

void MessageComposer::handle_palette_select(const std::string& row_id) {
    if (row_id == "attach.browse_file") {
        close_palette();
        if (on_request_async_pick_) {
            on_request_async_pick_("file");
            return;
        }
        if (on_pick_attach_file_) {
            const std::string path = on_pick_attach_file_();
            if (!path.empty()) {
                attach_file_path(path);
            }
        }
        return;
    } else if (row_id == "attach.browse_folder") {
        close_palette();
        if (on_request_async_pick_) {
            on_request_async_pick_("folder");
            return;
        }
        if (on_pick_attach_folder_) {
            const std::string path = on_pick_attach_folder_();
            if (!path.empty()) {
                attach_folder_path(path);
            }
        }
        return;
    } else if (row_id == "attach.image_clipboard") {
        const bool ok = try_import_clipboard_image();
        close_palette();
        if (ok && on_attachments_changed_) {
            on_attachments_changed_();
        } else if (!ok && on_attach_error_) {
            on_attach_error_("No image found in clipboard");
        }
        return;
    } else if (row_id == "attach.image_browse") {
        close_palette();
        if (on_request_async_pick_) {
            on_request_async_pick_("image");
            return;
        }
        if (on_pick_attach_image_) {
            const std::string path = on_pick_attach_image_();
            if (!path.empty()) {
                attach_image_path(path);
            }
        }
        return;
    } else if (row_id == "tool.web_search") {
        toggle_tool_chip({ComposerChipKind::WebSearch, "web_search", "Web Search", "", ui_accent()});
        close_palette();
        return;
    } else if (row_id == "tool.deep_research") {
        toggle_tool_chip({ComposerChipKind::DeepResearch, "deep_research", "Deep Research", "", ui_accent()});
        close_palette();
        return;
    } else if (row_id == "tool.create_image") {
        toggle_tool_chip({ComposerChipKind::CreateImage, "create_image", "Create Image", "", ui_accent()});
        close_palette();
        return;
    } else if (row_id == "mode.plan") {
        activate_plan_mode();
        close_palette();
        if (on_plan_handoff_) {
            on_plan_handoff_("/plan on");
        }
        return;
    } else if (row_id == "mode.debug") {
        replace_agent_mode_chip(chips_, {ComposerChipKind::AgentMode, "debug", "Debug", "", ui_accent()});
    } else if (row_id == "mode.ask") {
        replace_agent_mode_chip(chips_, {ComposerChipKind::AgentMode, "ask", "Ask", "", ui_accent()});
    } else if (row_id.rfind("skill.", 0) == 0) {
        const std::string name = row_id.substr(6);
        toggle_tool_chip({ComposerChipKind::Skill, name, name, "", ui_accent()});
        close_palette();
        return;
    } else if (row_id.rfind("template.", 0) == 0) {
        const std::string id = row_id.substr(9);
        if (on_submit_) {
            on_submit_("/template " + id);
        }
    } else if (row_id.rfind("actor.", 0) == 0) {
        const std::string id = row_id.substr(6);
        if (input_ != nullptr) {
            input_->set_value("@" + id + " ");
        }
    } else if (row_id.rfind("council.", 0) == 0) {
        if (on_submit_) {
            if (row_id == "council.list") {
                on_submit_("/council");
            } else if (row_id == "council.on") {
                on_submit_("/council on");
            } else if (row_id == "council.off") {
                on_submit_("/council off");
            } else if (row_id.rfind("council.add.", 0) == 0) {
                const std::string id = row_id.substr(12);
                on_submit_("/council add " + id);
            }
        }
    } else if (row_id == "pack.__none") {
        return;
    } else if (row_id.rfind("pack.", 0) == 0) {
        const std::string id = row_id.substr(5);
        std::string label = id;
        const std::size_t slash = id.find('/');
        if (slash != std::string::npos && slash + 1 < id.size()) {
            label = id.substr(slash + 1);
        }
        add_chip({ComposerChipKind::Context, id, label, "", ui_status_warn()});
    } else if (row_id.rfind("file.", 0) == 0) {
        const std::string path = row_id.substr(5);
        const std::string full = ctx_cache_.work_dir.empty() ? path : (ctx_cache_.work_dir + "/" + path);
        if (is_image_file_extension(full)) {
            const bool started = async_image_attach_ ? attach_image_path_async(full) : attach_image_path(full);
            if (started) {
                close_palette();
                return;
            }
        }
        std::error_code ec;
        const std::uint64_t fsize = std::filesystem::file_size(std::filesystem::path(full), ec);
        const std::string snippet = read_file_snippet(path);
        const std::string label = short_filename(path);
        ComposerChip chip{ComposerChipKind::File, path, label, snippet, ui_quick_action_code()};
        chip.size_bytes = ec ? 0 : fsize;
        add_chip(std::move(chip));
    } else if (row_id == "ctx.git") {
        const std::string diff = capture_git_diff(ctx_cache_.work_dir);
        add_chip({ComposerChipKind::GitDiff, "git", "Git diff", diff, ui_quick_action_git()});
    } else if (row_id == "ctx.clipboard") {
        const std::string clip = read_clipboard_text();
        std::string label = "Clipboard";
        if (!clip.empty()) {
            label = "Clipboard text";
        }
        add_chip({ComposerChipKind::Clipboard, "clip", label, clip, ui_quick_action_test()});
    } else if (row_id == "ctx.terminal") {
        const std::string log = read_last_terminal_capture();
        add_chip({ComposerChipKind::Terminal, "build", "Build log", log, ui_quick_action_git()});
    } else if (row_id == "thinking.off") {
        pending_cot_ = "off";
        add_chip({ComposerChipKind::Thinking, "off", "Thinking off", "", ui_accent()});
    } else if (row_id == "thinking.low") {
        pending_cot_ = "low";
        add_chip({ComposerChipKind::Thinking, "low", "Thinking low", "", ui_accent()});
    } else if (row_id == "thinking.high") {
        pending_cot_ = "high";
        add_chip({ComposerChipKind::Thinking, "high", "Thinking high", "", ui_accent()});
    } else if (row_id.rfind("mcp.", 0) == 0) {
        const std::string server = row_id.substr(4);
        auto it = std::find(pending_mcp_enabled_.begin(), pending_mcp_enabled_.end(), server);
        if (it == pending_mcp_enabled_.end()) {
            pending_mcp_enabled_.push_back(server);
            add_chip({ComposerChipKind::McpFilter, server, server, "", ui_status_warn()});
        } else {
            pending_mcp_enabled_.erase(it);
            chips_.erase(std::remove_if(chips_.begin(), chips_.end(),
                                        [&](const ComposerChip& c) {
                                            return c.kind == ComposerChipKind::McpFilter && c.id == server;
                                        }),
                           chips_.end());
        }
        rebuild_palette_rows(palette_.filter());
        mark_dirty();
        return;
    } else if (row_id == "model.keep") {
        close_palette();
        return;
    }

    close_palette();
    mark_layout_dirty();
    mark_dirty();
}

void MessageComposer::add_chip(ComposerChip chip) {
    chips_.push_back(std::move(chip));
    mark_layout_dirty();
    mark_dirty();
}

void MessageComposer::remove_chip_at(std::size_t index) {
    if (index >= chips_.size()) {
        return;
    }
    const ComposerChip removed = chips_[index];
    chips_.erase(chips_.begin() + static_cast<std::ptrdiff_t>(index));
    hovered_tool_chip_ = -1;
    hovered_attach_chip_ = -1;
    if (removed.kind == ComposerChipKind::McpFilter) {
        pending_mcp_enabled_.erase(
            std::remove(pending_mcp_enabled_.begin(), pending_mcp_enabled_.end(), removed.id),
            pending_mcp_enabled_.end());
    }
    if (removed.kind == ComposerChipKind::Thinking) {
        pending_cot_.clear();
    }
    if (removed.kind == ComposerChipKind::AgentMode && removed.id == "plan") {
        plan_mode_ = false;
        plan_ready_ = false;
        if (input_ != nullptr) {
            input_->set_plan_mode_border(false);
        }
        if (on_plan_handoff_) {
            on_plan_handoff_("/plan exit");
        }
    }
    mark_layout_dirty();
    mark_dirty();
}

void MessageComposer::open_model_picker(std::vector<ComposerFuzzyPickerItem> items,
                                        const std::string& active_model_id) {
    if (model_picker_.is_open() || theme_picker_.is_open() || thinking_picker_.is_open() || palette_.is_open() ||
        input_ == nullptr) {
        return;
    }
    close_actor_picker();
    close_slash_picker();
    stashed_input_ = input_->value();
    stashed_model_label_ = input_->model_label();
    stashed_provider_label_ = input_->provider_label();
    input_->set_composer_intercept_key([this](const tuinator::KeyPress& key) { return route_model_picker_key(key); });
    model_picker_.open(std::move(items), active_model_id);
    input_->set_value("");
    input_bounds_ = {};
    if (on_palette_open_changed_) {
        on_palette_open_changed_(true);
    }
    mark_layout_dirty();
    mark_dirty();
}

void MessageComposer::close_model_picker(bool commit) {
    if (!model_picker_.is_open()) {
        return;
    }
    model_picker_.close();
    // Cancelling puts the previous model chrome back. Committing must not:
    // the row the user confirmed is applied after this returns.
    restore_stashed_input(!commit);
    if (input_ != nullptr) {
        layout_input_height_ = std::max(3, input_->preferred_size().height);
        input_->sync_frame_border_style();
    }
    if (on_palette_open_changed_) {
        on_palette_open_changed_(false);
    }
    mark_layout_dirty();
    mark_dirty();
}

bool MessageComposer::route_model_picker_key(const tuinator::KeyPress& key) {
    if (!model_picker_.is_open()) {
        return false;
    }
    if (key.key == tuinator::Key::Escape || ui_keybinding_matches("Ctrl+M", key)) {
        close_model_picker(false);
        return true;
    }
    if (ui_key_theme_picker_list_prev(key)) {
        model_picker_.move_selection(-1);
        return true;
    }
    if (ui_key_theme_picker_list_next(key)) {
        model_picker_.move_selection(1);
        return true;
    }
    if (key.key == tuinator::Key::PageUp) {
        model_picker_.move_page(-5);
        return true;
    }
    if (key.key == tuinator::Key::PageDown) {
        model_picker_.move_page(5);
        return true;
    }
    if (key.key == tuinator::Key::Home) {
        model_picker_.jump_selection(false);
        return true;
    }
    if (key.key == tuinator::Key::End) {
        model_picker_.jump_selection(true);
        return true;
    }
    if (key.key == tuinator::Key::Enter) {
        confirm_model_picker_selection();
        return true;
    }
    return false;
}

bool MessageComposer::insert_picker_query_key(const tuinator::KeyPress& key) {
    if (input_ == nullptr ||
        (!model_picker_.is_open() && !theme_picker_.is_open() && !thinking_picker_.is_open())) {
        return false;
    }
    if (key.ctrl || key.alt || key.character == '\0') {
        if (key.key != tuinator::Key::Backspace) {
            return false;
        }
    }
    std::string query = input_->value();
    if (key.key == tuinator::Key::Backspace) {
        if (query.empty()) {
            return true;
        }
        query.pop_back();
        while (!query.empty() && (static_cast<unsigned char>(query.back()) & 0xC0) == 0x80) {
            query.pop_back();
        }
    } else {
        query.push_back(key.character);
    }
    input_->set_value(query);
    notify_input_changed(query);
    return true;
}

void MessageComposer::confirm_model_picker_selection() {
    if (!model_picker_.is_open()) {
        return;
    }
    const std::string id = model_picker_.selected_id();
    const std::string label = model_picker_.selected_label();
    const std::string provider = input_ != nullptr ? input_->provider_label() : std::string{};
    model_picker_.commit_selection();
    close_model_picker(true);
    if (on_model_picked_ && !id.empty()) {
        on_model_picked_(id);
    }
    if (input_ != nullptr && !label.empty()) {
        input_->set_model_info(label, provider);
    }
}

void MessageComposer::set_on_thinking_picked(std::function<void(const std::string& level)> handler) {
    on_thinking_picked_ = std::move(handler);
}

void MessageComposer::open_thinking_picker(std::vector<ComposerFuzzyPickerItem> items, const std::string& active_level) {
    if (thinking_picker_.is_open() || theme_picker_.is_open() || model_picker_.is_open() || palette_.is_open() ||
        input_ == nullptr) {
        return;
    }
    close_actor_picker();
    close_slash_picker();
    stashed_input_ = input_->value();
    stashed_model_label_ = input_->model_label();
    stashed_provider_label_ = input_->provider_label();
    input_->set_composer_intercept_key(
        [this](const tuinator::KeyPress& key) { return route_thinking_picker_key(key); });
    thinking_picker_.open(std::move(items), active_level);
    input_->set_value("");
    input_bounds_ = {};
    if (on_palette_open_changed_) {
        on_palette_open_changed_(true);
    }
    mark_layout_dirty();
    mark_dirty();
}

void MessageComposer::close_thinking_picker(bool commit) {
    if (!thinking_picker_.is_open()) {
        return;
    }
    thinking_picker_.close();
    restore_stashed_input(!commit);
    if (input_ != nullptr) {
        layout_input_height_ = std::max(3, input_->preferred_size().height);
        input_->sync_frame_border_style();
    }
    if (on_palette_open_changed_) {
        on_palette_open_changed_(false);
    }
    mark_layout_dirty();
    mark_dirty();
}

bool MessageComposer::route_thinking_picker_key(const tuinator::KeyPress& key) {
    if (!thinking_picker_.is_open()) {
        return false;
    }
    if (key.key == tuinator::Key::Escape || ui_keybinding_matches("Ctrl+R", key)) {
        close_thinking_picker(false);
        return true;
    }
    if (ui_key_theme_picker_list_prev(key)) {
        thinking_picker_.move_selection(-1);
        return true;
    }
    if (ui_key_theme_picker_list_next(key)) {
        thinking_picker_.move_selection(1);
        return true;
    }
    if (key.key == tuinator::Key::PageUp) {
        thinking_picker_.move_page(-5);
        return true;
    }
    if (key.key == tuinator::Key::PageDown) {
        thinking_picker_.move_page(5);
        return true;
    }
    if (key.key == tuinator::Key::Home) {
        thinking_picker_.jump_selection(false);
        return true;
    }
    if (key.key == tuinator::Key::End) {
        thinking_picker_.jump_selection(true);
        return true;
    }
    if (key.key == tuinator::Key::Enter) {
        confirm_thinking_picker_selection();
        return true;
    }
    return false;
}

void MessageComposer::confirm_thinking_picker_selection() {
    if (!thinking_picker_.is_open()) {
        return;
    }
    const std::string id = thinking_picker_.selected_id();
    const std::string label = thinking_picker_.selected_label();
    thinking_picker_.commit_selection();
    close_thinking_picker(true);
    if (on_thinking_picked_ && !id.empty()) {
        on_thinking_picked_(id);
    }
    if (input_ != nullptr && !label.empty()) {
        input_->set_thinking_mode(label);
    }
}

void MessageComposer::set_theme_picker_shortcut(std::string shortcut) {
    if (shortcut.empty()) {
        shortcut = ui_keybinding_default_open_theme_picker();
    }
    theme_picker_shortcut_ = std::move(shortcut);
}

void MessageComposer::open_theme_picker(const std::string& active_theme_id) {
    if (theme_picker_.is_open() || palette_.is_open() || model_picker_.is_open() || thinking_picker_.is_open() ||
        input_ == nullptr) {
        return;
    }
    close_actor_picker();
    close_slash_picker();
    theme_revert_id_ = active_theme_id;
    stashed_input_ = input_->value();
    stashed_model_label_ = input_->model_label();
    stashed_provider_label_ = input_->provider_label();
    const bool draft_saved = !stashed_input_.empty();
    input_->set_composer_intercept_key([this](const tuinator::KeyPress& key) { return route_theme_picker_key(key); });
    theme_picker_.open(active_theme_id, draft_saved);
    input_->set_value("");
    input_bounds_ = {};
    if (on_palette_open_changed_) {
        on_palette_open_changed_(true);
    }
    mark_layout_dirty();
    mark_dirty();
}

void MessageComposer::close_theme_picker(bool commit) {
    if (!theme_picker_.is_open()) {
        return;
    }
    if (!commit && on_theme_preview_ && !theme_revert_id_.empty()) {
        on_theme_preview_(theme_revert_id_);
    }
    theme_picker_.close();
    restore_stashed_input();
    theme_revert_id_.clear();
    if (input_ != nullptr) {
        layout_input_height_ = std::max(3, input_->preferred_size().height);
        input_->sync_frame_border_style();
    }
    if (on_palette_open_changed_) {
        on_palette_open_changed_(false);
    }
    mark_layout_dirty();
    mark_dirty();
}

void MessageComposer::restore_stashed_input(bool restore_model) {
    if (input_ == nullptr) {
        return;
    }
    input_->set_composer_intercept_key(nullptr);
    input_->set_placeholder(default_input_placeholder_);
    if (restore_model && (!stashed_model_label_.empty() || !stashed_provider_label_.empty())) {
        input_->set_model_info(stashed_model_label_, stashed_provider_label_);
    }
    stashed_model_label_.clear();
    stashed_provider_label_.clear();
    const std::string restored = stashed_input_;
    stashed_input_.clear();
    input_->set_value(restored);
    layout_input_height_ = input_->preferred_size().height;
    sync_palette_key_intercept();
    notify_input_changed(restored);
    mark_layout_dirty();
}

std::string MessageComposer::read_file_snippet(const std::string& rel_path) const {
    if (ctx_cache_.work_dir.empty()) {
        return {};
    }
    const std::string full = ctx_cache_.work_dir + "/" + rel_path;
    std::ifstream in(full);
    if (!in) {
        return {};
    }
    std::ostringstream out;
    out << in.rdbuf();
    std::string content = out.str();
    if (content.size() > 80000) {
        content.resize(80000);
        content += "\n… (file truncated)";
    }
    return content;
}

int MessageComposer::image_attachment_bar_height() const {
    return (image_attachments_.empty() && attach_chip_indices().empty()) ? 0 : kComposerImageChipHeight;
}

tuinator::Rect MessageComposer::image_attachment_chip_bounds(std::size_t index) const {
    int x = image_attachments_bounds_.x + 1;
    for (std::size_t i = 0; i < index; ++i) {
        x += kComposerImageChipWidth + 1;
    }
    return {x, image_attachments_bounds_.y, kComposerImageChipWidth, kComposerImageChipHeight};
}

bool MessageComposer::image_attachment_hit(tuinator::Point global, std::size_t* index, bool* remove_button) const {
    if (index == nullptr || remove_button == nullptr) {
        return false;
    }
    for (std::size_t i = 0; i < image_attachments_.size(); ++i) {
        const tuinator::Rect chip = image_attachment_chip_bounds(i);
        if (!chip.contains(global)) {
            continue;
        }
        *index = i;
        const tuinator::Point local{global.x - chip.x, global.y - chip.y};
        *remove_button = local.y == 0 && local.x >= chip.width - 3;
        return true;
    }
    return false;
}

void MessageComposer::paint_image_attachments(tuinator::PaintContext& ctx, tuinator::Rect area) const {
    const std::vector<std::size_t> attaches = attach_chip_indices();
    if (area.width <= 0 || area.height <= 0 || (image_attachments_.empty() && attaches.empty())) {
        return;
    }

    const tuinator::Rgb canvas_bg = ui_corners_rounded() ? ui_main_bg() : ui_input_chrome_fill();
    const tuinator::Rgb accent = ui_accent();
    tuinator::Style bg;
    bg.background_rgb = canvas_bg;
    ctx.canvas.fill_rect({0, 0, area.width, area.height}, ' ', bg);

    auto draw_card_chrome = [&](const tuinator::Rect& chip, bool hovered, const std::string& icon,
                                const std::string& name, const std::string& meta) {
        const tuinator::Rgb fill_rgb = solid_card_bg(canvas_bg, hovered);
        tuinator::Style fill;
        fill.background_rgb = fill_rgb;
        fill.foreground_rgb = ui_text();
        // Solid borderless card (no draw_box!).
        ctx.canvas.fill_rect(chip, ' ', fill);

        tuinator::Style icon_st = fill;
        icon_st.foreground_rgb = accent;
        tuinator::Style label_st = fill;
        label_st.foreground_rgb = ui_text();
        tuinator::Style meta_st = fill;
        meta_st.foreground_rgb = ui_secondary_text();
        meta_st.dim = true;
        tuinator::Style trash_st = fill;
        trash_st.foreground_rgb = ui_danger();
        trash_st.bold = true;

        const std::string icon_prefix = icon.empty() ? std::string{} : (icon + " ");
        const int icon_w = tuinator::text_display_width(icon_prefix);
        const int reserve_right = hovered ? 3 : 1;
        const int max_label_w = std::max(0, chip.width - 2 - icon_w - reserve_right);
        std::string caption = name;
        if (tuinator::text_display_width(caption) > max_label_w && max_label_w > 1) {
            const std::size_t bytes = tuinator::text_byte_length_for_width(caption, max_label_w - 1);
            caption = caption.substr(0, bytes) + "…";
        }
        if (!icon_prefix.empty()) {
            ctx.canvas.draw_text({chip.x + 1, chip.y}, icon_prefix, icon_st);
        }
        if (!caption.empty() && max_label_w > 0) {
            ctx.canvas.draw_text({chip.x + 1 + icon_w, chip.y}, caption, label_st);
        }
        if (hovered) {
            ctx.canvas.draw_text({chip.x + chip.width - 2, chip.y}, kNfTrash, trash_st);
        }
        if (!meta.empty()) {
            const int meta_max = std::max(0, chip.width - 2);
            std::string m = meta;
            if (tuinator::text_display_width(m) > meta_max && meta_max > 1) {
                const std::size_t bytes = tuinator::text_byte_length_for_width(m, meta_max - 1);
                m = m.substr(0, bytes) + "…";
            }
            ctx.canvas.draw_text({chip.x + 1, chip.y + chip.height - 1}, m, meta_st);
        }
        return fill;
    };

    int x = 1;
    // 1. Image cards
    for (std::size_t i = 0; i < image_attachments_.size(); ++i) {
        const ComposerImageAttachment& attachment = image_attachments_[i];
        if (x + kComposerImageChipWidth > area.width) {
            break;
        }
        const bool hovered = (static_cast<int>(i) == hovered_image_index_);
        const tuinator::Rect chip{x, 0, kComposerImageChipWidth, kComposerImageChipHeight};
        const std::string meta = attachment.size_bytes > 0 ? format_size_short(attachment.size_bytes) : std::string{};
        const tuinator::Style fill = draw_card_chrome(chip, hovered, kNfImage, attachment.label, meta);

        if (attachment.loading) {
            const std::string msg = "Loading…";
            const int msg_w = tuinator::text_display_width(msg);
            const int mx = chip.x + std::max(1, (chip.width - msg_w) / 2);
            tuinator::Style load_st = fill;
            load_st.foreground_rgb = ui_secondary_text();
            load_st.dim = true;
            ctx.canvas.draw_text({mx, chip.y + 2}, msg, load_st);
        } else if (!attachment.image.empty()) {
            const int img_x = chip.x + std::max(1, (chip.width - kComposerImageThumbCols) / 2);
            ctx.canvas.draw_image({img_x, chip.y + 1}, {kComposerImageThumbCols, kComposerImageThumbRows},
                                  attachment.image);
        }
        x += kComposerImageChipWidth + 1;
    }

    // 2. File / Pack / Context cards side-by-side on the exact same row
    for (std::size_t k = 0; k < attaches.size(); ++k) {
        const ComposerChip& c = chips_[attaches[k]];
        if (x + kComposerImageChipWidth > area.width) {
            break;
        }
        const bool hovered = (static_cast<int>(k) == hovered_attach_chip_);
        const tuinator::Rect chip{x, 0, kComposerImageChipWidth, kComposerImageChipHeight};
        const std::string meta = c.size_bytes > 0 ? format_size_short(c.size_bytes) : std::string{};
        const tuinator::Style fill = draw_card_chrome(chip, hovered, chip_icon_glyph(c.kind), c.label, meta);

        const std::string badge = attachment_type_badge(c);
        const int badge_w = tuinator::text_display_width(badge);
        const int bx = chip.x + std::max(1, (chip.width - badge_w) / 2);
        tuinator::Style badge_st = fill;
        badge_st.foreground_rgb = accent;
        badge_st.bold = true;
        ctx.canvas.draw_text({bx, chip.y + 2}, badge, badge_st);

        x += kComposerImageChipWidth + 1;
    }
}

void MessageComposer::add_image_attachment(tuinator::TerminalImage image, std::string label, std::string source_path,
                                           std::uint64_t size_bytes) {
    if (image.empty()) {
        return;
    }
    if (label.empty()) {
        label = "image.png";
    }

    ComposerImageAttachment attachment;
    attachment.id = "img-" + std::to_string(next_image_id_++);
    attachment.label = std::move(label);
    if (size_bytes == 0 && !source_path.empty()) {
        std::error_code ec;
        const std::uint64_t fsize = std::filesystem::file_size(std::filesystem::path(source_path), ec);
        if (!ec) {
            size_bytes = fsize;
        }
    }
    attachment.source_path = std::move(source_path);
    attachment.size_bytes = size_bytes;
    attachment.image = std::move(image);
    image_attachments_.push_back(std::move(attachment));
    mark_layout_dirty();
    mark_dirty();
}

bool MessageComposer::try_import_clipboard_image() {
    const std::optional<ClipboardImagePayload> payload = read_clipboard_image();
    if (!payload.has_value()) {
        return false;
    }
    const std::optional<tuinator::TerminalImage> image = decode_image_bytes(*payload);
    if (!image.has_value()) {
        return false;
    }

    std::string label = "clipboard";
    if (payload->mime.find("jpeg") != std::string::npos) {
        label = "clipboard.jpg";
    } else if (payload->mime.find("webp") != std::string::npos) {
        label = "clipboard.webp";
    } else {
        label = "clipboard.png";
    }
    add_image_attachment(*image, std::move(label));
    return true;
}

bool MessageComposer::try_consume_pasted_text(const std::string& pasted) {
    if (const std::optional<std::string> path = image_path_from_pasted_text(pasted)) {
        if (const std::optional<tuinator::TerminalImage> image = load_image_file(*path)) {
            const std::filesystem::path file_path(*path);
            add_image_attachment(*image, file_path.filename().string(), *path);
            return true;
        }
    }
    return false;
}

bool MessageComposer::try_consume_paste_event(const std::string& pasted) {
    if (try_consume_pasted_text(pasted)) {
        mark_layout_dirty();
        mark_dirty();
        return true;
    }

    if (read_clipboard_image().has_value() && try_import_clipboard_image()) {
        mark_layout_dirty();
        mark_dirty();
        return true;
    }

    return false;
}

void MessageComposer::activate_plan_mode() {
    set_plan_mode(true, plan_ready_);
}

void MessageComposer::set_agent_label(std::string label) {
    if (agent_label_ == label) {
        return;
    }
    agent_label_ = std::move(label);
    mark_dirty();
}

void MessageComposer::set_plan_mode(bool enabled, bool plan_ready) {
    plan_mode_ = enabled;
    plan_ready_ = enabled && plan_ready;
    if (input_ != nullptr) {
        input_->set_plan_mode_border(plan_mode_);
    }
    if (plan_mode_) {
        replace_agent_mode_chip(chips_, {ComposerChipKind::AgentMode, "plan", "Plan", "", ui_accent()});
    } else {
        chips_.erase(std::remove_if(chips_.begin(), chips_.end(),
                                    [](const ComposerChip& c) {
                                        return c.kind == ComposerChipKind::AgentMode && c.id == "plan";
                                    }),
                     chips_.end());
    }
    mark_layout_dirty();
    mark_dirty();
}

void MessageComposer::set_on_plan_handoff(std::function<void(const std::string&)> handler) {
    on_plan_handoff_ = std::move(handler);
}

void MessageComposer::register_slash_command(SlashCommandSpec spec) {
    for (auto& existing : slash_commands_) {
        if (existing.name == spec.name) {
            existing = std::move(spec);
            return;
        }
    }
    slash_commands_.push_back(std::move(spec));
}

void MessageComposer::update_slash_picker_for_input(const std::string& value) {
    const std::size_t sp = value.find_first_of(" \t\n");
    if (sp != std::string::npos) {
        // Stage 2: argument / enum completion for commands with an arg_provider.
        const std::string cmd_name = value.substr(0, sp);
        const std::size_t arg_start = value.find_first_not_of(" \t", sp);
        const std::string arg_query = arg_start == std::string::npos ? std::string{} : value.substr(arg_start);
        const SlashCommandSpec* spec = nullptr;
        for (const auto& s : slash_commands_) {
            if (s.name == cmd_name && s.arg_provider) {
                spec = &s;
                break;
            }
        }
        if (spec == nullptr) {
            close_slash_picker();
            return;
        }
        if (slash_picker_mode_ != cmd_name) {
            slash_picker_mode_ = cmd_name;
            const std::string title =
                spec->arg_label.empty() ? (cmd_name + " ›") : (cmd_name + " › " + spec->arg_label);
            slash_picker_.set_title(title);
            std::vector<ComposerFuzzyPickerItem> items;
            for (const auto& opt : spec->arg_provider()) {
                ComposerFuzzyPickerItem item;
                item.is_divider = opt.is_divider;
                if (opt.is_divider) {
                    item.id = "";
                } else {
                    item.id = cmd_name + " " + opt.value;
                    if (!opt.insert_value.empty()) {
                        const auto begin = opt.insert_value.find_first_not_of(" \t\n\r");
                        const auto end = opt.insert_value.find_last_not_of(" \t\n\r");
                        if (begin != std::string::npos) {
                            item.id = opt.insert_value.substr(begin, end - begin + 1);
                        }
                    }
                    item.line = opt.value;
                    item.label = opt.value;
                    item.description = opt.description;
                    item.source_tag = opt.source_tag;
                    item.meta = opt.meta.empty() ? opt.value + " " + opt.description : opt.meta;
                    item.insert_value = opt.insert_value;
                }
                items.push_back(std::move(item));
            }
            slash_picker_.set_items(std::move(items));
        }
        slash_picker_.set_filter(arg_query);
        mark_layout_dirty();
        mark_dirty();
        return;
    }

    // Stage 1: strictly top-level commands by default; individual skills are indexed
    // as hidden direct-jump items so typing `/go-a` surfaces `go-audit` tagged `skill`.
    const std::string query = value.size() > 1 ? value.substr(1) : std::string{};
    if (!slash_picker_mode_.empty()) {
        slash_picker_mode_.clear();
        slash_picker_.set_title("Commands");
        std::vector<ComposerFuzzyPickerItem> items;
        for (const auto& spec : slash_commands_) {
            items.push_back({spec.name, spec.name, spec.meta, spec.name, spec.args, spec.description,
                             spec.source_tag});
        }
        if (host_context_) {
            const MessageComposerHostContext ctx = host_context_();
            for (const auto& sk : ctx.skill_entries) {
                if (sk.name.empty() || sk.disabled) {
                    continue;
                }
                ComposerFuzzyPickerItem item;
                item.id = "/skills " + sk.name;
                item.line = sk.name;
                item.label = sk.name;
                item.description = sk.description;
                item.source_tag = "skill";
                item.meta = sk.name + " " + sk.description + " " + sk.scope;
                item.hidden_unless_query = true;
                item.insert_value = "/skills " + sk.name + " ";
                items.push_back(std::move(item));
            }
        }
        slash_picker_.set_items(std::move(items));
    }
    slash_picker_.set_filter(query);
    mark_layout_dirty();
    mark_dirty();
}

void MessageComposer::sync_slash_picker_from_input() {
    if (input_ == nullptr || theme_picker_.is_open() || actor_picker_.is_open() || model_picker_.is_open() ||
        thinking_picker_.is_open() || palette_.is_open()) {
        return;
    }
    const std::string& value = input_->value();
    if (value.empty() || value[0] != '/') {
        slash_picker_dismissed_ = false;
        close_slash_picker();
        return;
    }
    if (slash_picker_dismissed_) {
        return;
    }
    const std::size_t sp = value.find_first_of(" \t\n");
    if (sp != std::string::npos) {
        const std::string cmd_name = value.substr(0, sp);
        bool has_provider = false;
        for (const auto& s : slash_commands_) {
            if (s.name == cmd_name && s.arg_provider) {
                has_provider = true;
                break;
            }
        }
        if (!has_provider) {
            close_slash_picker();
            return;
        }
    }
    if (!slash_picker_.is_open()) {
        // Force a fresh Stage 1 / Stage 2 item load on open.
        slash_picker_mode_ = "__unset__";
        slash_picker_.open();
        input_->set_composer_intercept_key(
            [this](const tuinator::KeyPress& key) { return route_slash_picker_key(key); });
        if (on_palette_open_changed_) {
            on_palette_open_changed_(true);
        }
        mark_layout_dirty();
    }
    update_slash_picker_for_input(value);
}

void MessageComposer::close_slash_picker() {
    if (!slash_picker_.is_open()) {
        return;
    }
    slash_picker_.close();
    slash_picker_mode_.clear();
    if (input_ != nullptr && !theme_picker_.is_open() && !actor_picker_.is_open() && !model_picker_.is_open() &&
        !thinking_picker_.is_open()) {
        input_->set_composer_intercept_key({});
        sync_palette_key_intercept();
    }
    if (!palette_.is_open() && !theme_picker_.is_open() && !actor_picker_.is_open() && on_palette_open_changed_) {
        on_palette_open_changed_(false);
    }
    mark_layout_dirty();
    mark_dirty();
}

void MessageComposer::confirm_slash_picker_selection() {
    if (!slash_picker_.is_open()) {
        return;
    }
    const std::string cmd = slash_picker_.selected_id();
    if (cmd.empty()) {
        return;
    }
    slash_picker_dismissed_ = false;
    close_slash_picker();
    clear_after_send();
    if (on_submit_) {
        on_submit_(cmd);
    }
}

bool MessageComposer::route_slash_picker_key(const tuinator::KeyPress& key) {
    if (!slash_picker_.is_open()) {
        return false;
    }
    if (key.key == tuinator::Key::Tab && !key.shift) {
        const ComposerFuzzyPickerItem* item = slash_picker_.selected_item();
        if (item == nullptr || item->id.empty()) {
            return true;
        }
        const std::string cmd = item->id;
        // Stage 1 -> Stage 2: if the selected command takes arguments, insert trailing space and stay open.
        if (slash_picker_mode_.empty() && !item->hidden_unless_query && cmd.find(' ') == std::string::npos) {
            for (const auto& spec : slash_commands_) {
                if (spec.name == cmd && spec.arg_provider) {
                    const std::string next = cmd + " ";
                    if (input_ != nullptr) {
                        input_->set_value(next);
                    }
                    update_slash_picker_for_input(next);
                    return true;
                }
            }
        }
        const std::string insert_text = item->insert_value.empty() ? cmd : item->insert_value;
        slash_picker_dismissed_ = true;
        close_slash_picker();
        if (input_ != nullptr) {
            input_->set_value(insert_text);
        }
        mark_dirty();
        return true;
    }
    return composer_fuzzy_picker_route_key(
        key, slash_picker_,
        [this]() {
            slash_picker_dismissed_ = true;
            close_slash_picker();
        },
        [this]() { confirm_slash_picker_selection(); });
}

bool MessageComposer::try_paste_shortcut(const tuinator::KeyPress& key) {
    char shortcut = '\0';
    if (key.ctrl && key.character >= 'a' && key.character <= 'z') {
        shortcut = static_cast<char>(key.character);
    } else if (key.character >= 1 && key.character <= 26) {
        shortcut = static_cast<char>('a' + key.character - 1);
    }
    if (shortcut != 'v') {
        return false;
    }

    if (try_import_clipboard_image()) {
        mark_layout_dirty();
        mark_dirty();
        return true;
    }

    if (input_ != nullptr) {
        const std::string text = tuinator::clipboard::get();
        if (!text.empty()) {
            input_->insert_pasted_text(text);
            mark_dirty();
        }
    }
    return true;
}
