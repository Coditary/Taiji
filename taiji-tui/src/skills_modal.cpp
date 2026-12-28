#include "skills_modal.hpp"

#include "chat_json.hpp"
#include "ui_test_ids.hpp"
#include "ui_theme.hpp"

#include <tuinator/render/glyphs.hpp>
#include <tuinator/render/text.hpp>

#include <algorithm>
#include <cctype>
#include <sstream>

namespace {

std::string to_lower_copy(std::string s) {
    std::transform(s.begin(), s.end(), s.begin(),
                   [](unsigned char ch) { return static_cast<char>(std::tolower(ch)); });
    return s;
}

std::vector<std::string> parse_json_string_list(const std::string& arr_json) {
    std::vector<std::string> out;
    std::size_t i = 0;
    while (i < arr_json.size()) {
        while (i < arr_json.size() && (arr_json[i] == ' ' || arr_json[i] == '\t' || arr_json[i] == '\n' ||
                                       arr_json[i] == '\r' || arr_json[i] == '[' || arr_json[i] == ',')) {
            ++i;
        }
        if (i >= arr_json.size() || arr_json[i] == ']') {
            break;
        }
        if (arr_json[i] != '"') {
            break;
        }
        const std::size_t end = chat_json::skip_string(arr_json, i);
        if (end <= i + 1) {
            break;
        }
        out.push_back(chat_json::unescape_string_contents(arr_json.substr(i + 1, end - i - 2)));
        i = end;
    }
    return out;
}

std::vector<std::string> parse_json_objects(const std::string& arr_json) {
    std::vector<std::string> out;
    std::size_t i = 0;
    while (i < arr_json.size()) {
        while (i < arr_json.size() && arr_json[i] != '{' && arr_json[i] != ']') {
            ++i;
        }
        if (i >= arr_json.size() || arr_json[i] == ']') {
            break;
        }
        const std::size_t start = i;
        int depth = 0;
        bool in_str = false;
        while (i < arr_json.size()) {
            const char ch = arr_json[i];
            if (in_str) {
                if (ch == '\\' && i + 1 < arr_json.size()) {
                    i += 2;
                    continue;
                }
                if (ch == '"') {
                    in_str = false;
                }
                ++i;
                continue;
            }
            if (ch == '"') {
                in_str = true;
                ++i;
                continue;
            }
            if (ch == '{') {
                ++depth;
            } else if (ch == '}') {
                --depth;
                if (depth == 0) {
                    out.push_back(arr_json.substr(start, i - start + 1));
                    ++i;
                    break;
                }
            }
            ++i;
        }
    }
    return out;
}

bool extract_json_bool(const std::string& obj, const std::string& key) {
    const std::string v = chat_json::extract_top_level_value(obj, key);
    return v == "true";
}

int extract_json_int(const std::string& obj, const std::string& key) {
    const std::string v = chat_json::extract_top_level_value(obj, key);
    if (v.empty()) {
        return 0;
    }
    return std::atoi(v.c_str());
}

std::string truncate_cols(const std::string& s, int max_cols) {
    if (max_cols <= 0 || s.empty()) {
        return {};
    }
    if (tuinator::text_display_width(s) <= max_cols) {
        return s;
    }
    if (max_cols <= 1) {
        return s.substr(0, tuinator::text_byte_length_for_width(s, max_cols));
    }
    const std::size_t bytes = tuinator::text_byte_length_for_width(s, max_cols - 1);
    return s.substr(0, bytes) + "…";
}

std::vector<std::string> wrap_text_lines(const std::string& text, int max_cols) {
    std::vector<std::string> out;
    if (max_cols <= 4) {
        max_cols = 4;
    }
    std::size_t pos = 0;
    while (pos <= text.size()) {
        const std::size_t nl = text.find('\n', pos);
        const std::string line =
            text.substr(pos, nl == std::string::npos ? std::string::npos : nl - pos);
        if (line.empty()) {
            out.emplace_back("");
        } else {
            std::size_t off = 0;
            while (off < line.size()) {
                const std::string rem = line.substr(off);
                if (tuinator::text_display_width(rem) <= max_cols) {
                    out.push_back(rem);
                    break;
                }
                std::size_t take = tuinator::text_byte_length_for_width(rem, max_cols);
                if (take == 0) {
                    break;
                }
                const std::size_t sp = rem.rfind(' ', take);
                if (sp != std::string::npos && sp > 0) {
                    take = sp;
                }
                out.push_back(rem.substr(0, take));
                off += take;
                while (off < line.size() && line[off] == ' ') {
                    ++off;
                }
            }
        }
        if (nl == std::string::npos) {
            break;
        }
        pos = nl + 1;
    }
    return out;
}

} // namespace

SkillsModal::SkillsModal(tuinator::Theme theme) : theme_(std::move(theme)) {
    set_test_id(taiji::ui::test_id::kSkillsModal);
}

void SkillsModal::parse_catalog_json(const std::string& json, std::vector<Entry>& entries,
                                     std::vector<LoadError>& errors) {
    entries.clear();
    errors.clear();
    if (json.empty()) {
        return;
    }
    const std::string skills_arr = chat_json::extract_top_level_value(json, "skills");
    for (const std::string& obj : parse_json_objects(skills_arr)) {
        Entry e;
        e.name = chat_json::extract_top_level_string(obj, "name");
        e.description = chat_json::extract_top_level_string(obj, "description");
        e.scope = chat_json::extract_top_level_string(obj, "scope");
        e.body_tokens = extract_json_int(obj, "body_tokens");
        e.path = chat_json::extract_top_level_string(obj, "path");
        e.body = chat_json::extract_top_level_string(obj, "body");
        e.required_tools = parse_json_string_list(chat_json::extract_top_level_value(obj, "required_tools"));
        e.bundled_files = parse_json_string_list(chat_json::extract_top_level_value(obj, "bundled_files"));
        e.default_decision = chat_json::extract_top_level_string(obj, "default_decision");
        e.disable_model_invocation = extract_json_bool(obj, "disable_model_invocation");
        e.pinned = extract_json_bool(obj, "pinned");
        e.disabled = extract_json_bool(obj, "disabled");
        e.active = extract_json_bool(obj, "active");
        e.warnings = parse_json_string_list(chat_json::extract_top_level_value(obj, "warnings"));
        const std::string shadowed_arr = chat_json::extract_top_level_value(obj, "shadowed");
        for (const std::string& sobj : parse_json_objects(shadowed_arr)) {
            e.shadowed.push_back({chat_json::extract_top_level_string(sobj, "scope"),
                                  chat_json::extract_top_level_string(sobj, "path")});
        }
        if (!e.name.empty()) {
            entries.push_back(std::move(e));
        }
    }
    const std::string errs_arr = chat_json::extract_top_level_value(json, "errors");
    for (const std::string& obj : parse_json_objects(errs_arr)) {
        LoadError le;
        le.name = chat_json::extract_top_level_string(obj, "name");
        le.scope = chat_json::extract_top_level_string(obj, "scope");
        le.path = chat_json::extract_top_level_string(obj, "path");
        le.error = chat_json::extract_top_level_string(obj, "error");
        if (!le.error.empty()) {
            errors.push_back(std::move(le));
        }
    }
}

void SkillsModal::set_entries(std::vector<Entry> entries, std::vector<LoadError> errors) {
    const std::string prev_name = selected_entry() != nullptr ? selected_entry()->name : std::string{};
    entries_ = std::move(entries);
    errors_ = std::move(errors);
    for (const LoadError& le : errors_) {
        Entry err_row;
        err_row.name = le.name.empty() ? "(error)" : le.name;
        err_row.scope = le.scope;
        err_row.path = le.path;
        err_row.error = le.error;
        err_row.description = le.error;
        entries_.push_back(std::move(err_row));
    }
    rebuild_filter();
    if (!prev_name.empty()) {
        for (int i = 0; i < static_cast<int>(filtered_.size()); ++i) {
            if (entries_[static_cast<std::size_t>(filtered_[i])].name == prev_name) {
                selected_ = i;
                break;
            }
        }
    }
    ensure_selection_visible();
    update_panel_bounds();
    mark_dirty();
}

void SkillsModal::open(const std::string& initial_filter) {
    open_ = true;
    info_open_ = false;
    filter_focused_ = false;
    filter_ = initial_filter;
    selected_ = 0;
    scroll_ = 0;
    info_scroll_ = 0;
    rebuild_filter();
    update_panel_bounds();
    mark_dirty();
}

void SkillsModal::open_info_for(const std::string& name) {
    open();
    const std::string target = to_lower_copy(name);
    for (int i = 0; i < static_cast<int>(filtered_.size()); ++i) {
        if (to_lower_copy(entries_[static_cast<std::size_t>(filtered_[i])].name) == target) {
            selected_ = i;
            info_open_ = true;
            info_scroll_ = 0;
            ensure_selection_visible();
            break;
        }
    }
    mark_dirty();
}

void SkillsModal::close() {
    if (!open_) {
        return;
    }
    open_ = false;
    info_open_ = false;
    filter_focused_ = false;
    if (on_close_) {
        on_close_();
    }
    mark_dirty();
}

const SkillsModal::Entry* SkillsModal::selected_entry() const {
    if (filtered_.empty() || selected_ < 0 || selected_ >= static_cast<int>(filtered_.size())) {
        return nullptr;
    }
    return &entries_[static_cast<std::size_t>(filtered_[selected_])];
}

SkillsModal::Entry* SkillsModal::mutable_selected_entry() {
    if (filtered_.empty() || selected_ < 0 || selected_ >= static_cast<int>(filtered_.size())) {
        return nullptr;
    }
    return &entries_[static_cast<std::size_t>(filtered_[selected_])];
}

void SkillsModal::rebuild_filter() {
    filtered_.clear();
    const std::string lq = to_lower_copy(filter_);
    for (std::size_t i = 0; i < entries_.size(); ++i) {
        if (lq.empty()) {
            filtered_.push_back(static_cast<int>(i));
            continue;
        }
        const Entry& e = entries_[i];
        const std::string hay = to_lower_copy(e.name + " " + e.description + " " + e.scope);
        if (hay.find(lq) != std::string::npos) {
            filtered_.push_back(static_cast<int>(i));
        }
    }
    if (selected_ >= static_cast<int>(filtered_.size())) {
        selected_ = std::max(0, static_cast<int>(filtered_.size()) - 1);
    }
    ensure_selection_visible();
}

int SkillsModal::visible_rows() const {
    return std::max(1, panel_bounds_.height - 2);
}

void SkillsModal::ensure_selection_visible() {
    const int vis = visible_rows();
    if (selected_ < scroll_) {
        scroll_ = selected_;
    } else if (selected_ >= scroll_ + vis) {
        scroll_ = selected_ - vis + 1;
    }
    const int max_scroll = std::max(0, static_cast<int>(filtered_.size()) - vis);
    scroll_ = std::clamp(scroll_, 0, max_scroll);
}

void SkillsModal::update_panel_bounds() {
    if (bounds_.width <= 0 || bounds_.height <= 0) {
        panel_bounds_ = {};
        return;
    }
    const int w = std::clamp(bounds_.width - 8, 44, 82);
    const int desired_rows = info_open_ ? 18 : std::clamp(static_cast<int>(filtered_.size()) + 2, 6, 16);
    const int h = std::min(std::max(6, bounds_.height - 4), desired_rows);
    const int x = bounds_.x + std::max(0, (bounds_.width - w) / 2);
    const int y = bounds_.y + std::max(1, (bounds_.height - h) / 2);
    panel_bounds_ = {x, y, w, h};
}

tuinator::Size SkillsModal::preferred_size() const {
    return {90, 22};
}

void SkillsModal::layout(tuinator::Rect bounds) {
    bounds_ = bounds;
    update_panel_bounds();
    ensure_selection_visible();
}

std::vector<std::string> SkillsModal::build_info_lines(const Entry& e) const {
    std::vector<std::string> lines;
    const int wrap_w = std::max(20, panel_bounds_.width - 6);
    if (!e.error.empty()) {
        lines.push_back("Error: " + e.error);
        lines.push_back("");
    }
    if (!e.description.empty() && e.error.empty()) {
        lines.push_back(e.description);
        lines.push_back("");
    }
    lines.push_back("Scope: " + (e.scope.empty() ? "custom" : e.scope) +
                    "   Tokens: ~" + std::to_string(e.body_tokens) +
                    (e.pinned ? "   [pinned]" : "") +
                    (e.disabled ? "   [disabled]" : ""));
    if (!e.path.empty()) {
        lines.push_back("Path: " + e.path);
    }
    if (!e.default_decision.empty()) {
        lines.push_back("Decision profile: " + e.default_decision);
    }
    if (!e.required_tools.empty()) {
        std::string tools;
        for (std::size_t i = 0; i < e.required_tools.size(); ++i) {
            if (i > 0) tools += ", ";
            tools += e.required_tools[i];
        }
        lines.push_back("Required tools: " + tools);
    }
    if (!e.bundled_files.empty()) {
        std::string files;
        for (std::size_t i = 0; i < e.bundled_files.size(); ++i) {
            if (i > 0) files += ", ";
            files += e.bundled_files[i];
        }
        lines.push_back("Bundled files: " + files);
    }
    if (!e.warnings.empty()) {
        for (const std::string& w : e.warnings) {
            lines.push_back("Warning: " + w);
        }
    }
    if (!e.shadowed.empty()) {
        lines.push_back("Shadowed:");
        for (const ShadowedRef& s : e.shadowed) {
            lines.push_back("  (" + s.scope + ") " + s.path);
        }
    }
    if (!e.body.empty()) {
        lines.push_back("");
        lines.push_back("Instructions:");
        for (const std::string& l : wrap_text_lines(e.body, wrap_w)) {
            lines.push_back(l);
        }
    }
    return lines;
}

void SkillsModal::paint(tuinator::PaintContext& ctx) const {
    if (!open_ || panel_bounds_.width <= 4 || panel_bounds_.height <= 2) {
        return;
    }

    const tuinator::Rgb surface_bg = ui_corners_rounded() ? ui_main_bg() : ui_input_chrome_fill();
    tuinator::Style frame = theme_.label;
    frame.background_rgb = surface_bg;
    frame.foreground_rgb = ui_border_chrome();
    ctx.canvas.draw_box(panel_bounds_, frame, tuinator::unicode_rounded_border_glyphs());

    const int inner_x = panel_bounds_.x + 1;
    const int inner_y = panel_bounds_.y + 1;
    const int inner_w = panel_bounds_.width - 2;
    const int inner_h = panel_bounds_.height - 2;

    tuinator::Style fill = ui_overlay_panel_style();
    fill.background_rgb = surface_bg;
    ctx.canvas.fill_rect({inner_x, inner_y, inner_w, inner_h}, ' ', fill);

    int loaded = 0;
    int pinned = 0;
    int err_count = 0;
    for (const Entry& e : entries_) {
        if (!e.error.empty()) {
            ++err_count;
            continue;
        }
        ++loaded;
        if (e.pinned) {
            ++pinned;
        }
    }

    std::string title;
    if (info_open_ && selected_entry() != nullptr) {
        title = " Skill · " + selected_entry()->name + " ";
    } else {
        title = " Skills (" + std::to_string(loaded) + " loaded · " + std::to_string(pinned) + " pinned";
        if (err_count > 0) {
            title += " · " + std::to_string(err_count) + " err";
        }
        title += ") ";
    }
    tuinator::Style title_style = ui_resolve_main_text(theme_.heading);
    title_style.bold = true;
    title_style.background_rgb = surface_bg;
    ctx.canvas.draw_text({panel_bounds_.x + 2, panel_bounds_.y}, title, title_style);

    if (!info_open_) {
        const std::string filter_text = filter_.empty() ? "/ filter" : "/ " + filter_;
        const int fw = tuinator::text_display_width(filter_text);
        const int fx = panel_bounds_.x + panel_bounds_.width - 2 - fw;
        if (fx > panel_bounds_.x + 2 + tuinator::text_display_width(title)) {
            tuinator::Style fstyle = frame;
            fstyle.background_rgb = surface_bg;
            fstyle.foreground_rgb = (filter_focused_ || !filter_.empty()) ? ui_accent() : ui_secondary_text();
            fstyle.dim = filter_.empty() && !filter_focused_;
            ctx.canvas.fill_rect({fx - 1, panel_bounds_.y, fw + 2, 1}, ' ', fstyle);
            ctx.canvas.draw_text({fx, panel_bounds_.y}, filter_text, fstyle);
        }
    }

    if (info_open_) {
        const Entry* e = selected_entry();
        if (e == nullptr) {
            return;
        }
        const std::vector<std::string> lines = build_info_lines(*e);
        tuinator::Style body_style = ui_resolve_main_text(theme_.label);
        body_style.background_rgb = surface_bg;
        for (int row = 0; row < inner_h; ++row) {
            const int idx = info_scroll_ + row;
            if (idx < 0 || idx >= static_cast<int>(lines.size())) {
                break;
            }
            const std::string& line = lines[idx];
            tuinator::Style ls = body_style;
            if (line.rfind("Error:", 0) == 0 || line.rfind("Warning:", 0) == 0) {
                ls.foreground_rgb = ui_status_warn();
            } else if (line.rfind("Scope:", 0) == 0 || line.rfind("Path:", 0) == 0 ||
                       line.rfind("Decision profile:", 0) == 0 || line.rfind("Required tools:", 0) == 0 ||
                       line.rfind("Bundled files:", 0) == 0 || line.rfind("Shadowed:", 0) == 0) {
                ls.foreground_rgb = ui_secondary_text();
            }
            const std::string clipped = truncate_cols(line, inner_w - 2);
            ctx.canvas.draw_text({inner_x + 1, inner_y + row}, clipped, ls);
        }
        return;
    }

    if (filtered_.empty()) {
        tuinator::Style empty = ui_resolve_main_text(theme_.label);
        empty.background_rgb = surface_bg;
        empty.foreground_rgb = ui_secondary_text();
        empty.dim = true;
        ctx.canvas.draw_text({inner_x + 2, inner_y}, "(no matching skills)", empty);
        return;
    }

    for (int row = 0; row < inner_h; ++row) {
        const int idx = scroll_ + row;
        if (idx >= static_cast<int>(filtered_.size())) {
            break;
        }
        const Entry& e = entries_[static_cast<std::size_t>(filtered_[idx])];
        const bool active = idx == selected_;
        const tuinator::Rgb row_bg = active ? ui_list_active_bg() : surface_bg;
        tuinator::Style base = ui_resolve_main_text(theme_.label);
        base.background_rgb = row_bg;
        if (active) {
            base.foreground_rgb = ui_list_active_fg();
        }
        ctx.canvas.fill_rect({inner_x, inner_y + row, inner_w, 1}, ' ', base);

        constexpr int kLeftPad = 1;
        constexpr int kChevronW = 2; // "▸ "
        constexpr int kDotW = 2;     // "● "
        constexpr int kNameW = 16;
        constexpr int kScopeW = 7;
        constexpr int kTokW = 6;

        tuinator::Style chev = base;
        chev.foreground_rgb = active ? ui_list_active_fg() : ui_accent();
        chev.bold = active;
        ctx.canvas.draw_text({inner_x + kLeftPad, inner_y + row}, active ? "▸ " : "  ", chev);

        const std::string dot = !e.error.empty() ? "! " : ((e.pinned || e.active) ? "● " : "○ ");
        tuinator::Style dot_s = base;
        if (!e.error.empty()) {
            dot_s.foreground_rgb = ui_status_warn();
        } else if (e.disabled) {
            dot_s.foreground_rgb = ui_status_idle();
            dot_s.dim = true;
        } else if (e.pinned) {
            dot_s.foreground_rgb = ui_accent();
        } else if (e.active) {
            dot_s.foreground_rgb = ui_status_ok();
        } else {
            dot_s.foreground_rgb = ui_secondary_text();
        }
        ctx.canvas.draw_text({inner_x + kLeftPad + kChevronW, inner_y + row}, dot, dot_s);

        const int name_x = inner_x + kLeftPad + kChevronW + kDotW;
        tuinator::Style name_s = base;
        if (!e.error.empty()) {
            name_s.foreground_rgb = ui_status_warn();
        } else if (e.disabled) {
            name_s.foreground_rgb = ui_secondary_text();
            name_s.dim = true;
        } else if (e.pinned) {
            name_s.foreground_rgb = active ? ui_list_active_fg() : ui_accent();
            name_s.bold = true;
        } else {
            name_s.bold = active;
        }
        ctx.canvas.draw_text({name_x, inner_y + row}, truncate_cols(e.name, kNameW), name_s);

        const int tok_x = inner_x + inner_w - 1 - kTokW;
        const int scope_x = tok_x - 2 - kScopeW;
        const std::string tok_str = e.error.empty() ? ("~" + std::to_string(e.body_tokens)) : "err";
        tuinator::Style meta_s = base;
        meta_s.foreground_rgb = !e.error.empty() ? ui_status_warn()
                                                 : (active ? ui_list_active_fg() : ui_secondary_text());
        meta_s.dim = !active && e.error.empty();
        if (scope_x > name_x + kNameW + 4) {
            const std::string scope_lbl = e.scope.empty() ? "custom" : e.scope;
            const int scope_pad = std::max(0, kScopeW - tuinator::text_display_width(scope_lbl));
            ctx.canvas.draw_text({scope_x + scope_pad, inner_y + row}, truncate_cols(scope_lbl, kScopeW), meta_s);
            const int tok_pad = std::max(0, kTokW - tuinator::text_display_width(tok_str));
            ctx.canvas.draw_text({tok_x + tok_pad, inner_y + row}, truncate_cols(tok_str, kTokW), meta_s);
        }

        const int desc_x = name_x + kNameW + 1;
        const int desc_limit = (scope_x > desc_x + 2 ? scope_x - 2 : inner_x + inner_w - 1) - desc_x;
        if (desc_limit > 0 && !e.description.empty()) {
            tuinator::Style desc_s = base;
            desc_s.foreground_rgb = !e.error.empty() ? ui_status_warn()
                                                     : (active ? ui_list_active_fg() : ui_secondary_text());
            if (e.disabled) {
                desc_s.dim = true;
            }
            ctx.canvas.draw_text({desc_x, inner_y + row}, truncate_cols(e.description, desc_limit), desc_s);
        }
    }
}

bool SkillsModal::handle_event(const tuinator::Event& event) {
    if (!open_) {
        return false;
    }
    if (const auto* key = std::get_if<tuinator::KeyPress>(&event)) {
        if (key->key == tuinator::Key::Escape) {
            if (info_open_) {
                info_open_ = false;
                update_panel_bounds();
                mark_dirty();
                return true;
            }
            if (!filter_.empty()) {
                filter_.clear();
                filter_focused_ = false;
                rebuild_filter();
                mark_dirty();
                return true;
            }
            close();
            return true;
        }
        auto is_ch = [&](char ch) {
            return key->key == tuinator::Key::None && !key->ctrl && !key->alt &&
                   (key->character == static_cast<char32_t>(ch) ||
                    key->character == static_cast<char32_t>(std::toupper(static_cast<unsigned char>(ch))));
        };
        if (info_open_) {
            if (is_ch('i')) {
                info_open_ = false;
                update_panel_bounds();
                mark_dirty();
                return true;
            }
            if (is_ch('r')) {
                if (on_reload_) {
                    on_reload_();
                }
                return true;
            }
            if (key->key == tuinator::Key::Up || is_ch('k')) {
                info_scroll_ = std::max(0, info_scroll_ - 1);
                mark_dirty();
                return true;
            }
            if (key->key == tuinator::Key::Down || is_ch('j')) {
                info_scroll_ += 1;
                mark_dirty();
                return true;
            }
            return true;
        }

        if (filter_focused_) {
            if (key->key == tuinator::Key::Enter) {
                filter_focused_ = false;
                mark_dirty();
                return true;
            }
            if (key->key == tuinator::Key::Backspace) {
                if (!filter_.empty()) {
                    filter_.pop_back();
                    rebuild_filter();
                    mark_dirty();
                } else {
                    filter_focused_ = false;
                    mark_dirty();
                }
                return true;
            }
            if (key->key == tuinator::Key::None && !key->ctrl && !key->alt && key->character >= 32 &&
                key->character < 127) {
                filter_.push_back(static_cast<char>(key->character));
                rebuild_filter();
                mark_dirty();
                return true;
            }
        }

        if (key->key == tuinator::Key::Up || is_ch('k')) {
            if (!filtered_.empty()) {
                selected_ = std::max(0, selected_ - 1);
                ensure_selection_visible();
                mark_dirty();
            }
            return true;
        }
        if (key->key == tuinator::Key::Down || is_ch('j')) {
            if (!filtered_.empty()) {
                selected_ = std::min(static_cast<int>(filtered_.size()) - 1, selected_ + 1);
                ensure_selection_visible();
                mark_dirty();
            }
            return true;
        }
        if (key->key == tuinator::Key::Enter) {
            if (const Entry* e = selected_entry(); e != nullptr && e->error.empty()) {
                const std::string name = e->name;
                open_ = false;
                if (on_invoke_) {
                    on_invoke_(name);
                }
                mark_dirty();
            } else if (selected_entry() != nullptr) {
                info_open_ = true;
                info_scroll_ = 0;
                update_panel_bounds();
                mark_dirty();
            }
            return true;
        }
        if (key->key == tuinator::Key::Tab && !key->shift) {
            if (const Entry* e = selected_entry(); e != nullptr && e->error.empty()) {
                const std::string name = e->name;
                open_ = false;
                if (on_insert_) {
                    on_insert_(name);
                }
                mark_dirty();
            }
            return true;
        }
        if (key->key == tuinator::Key::None && !key->ctrl && !key->alt) {
            const char32_t ch = key->character;
            if (ch == '/') {
                filter_focused_ = true;
                mark_dirty();
                return true;
            }
            if (ch == 'p' || ch == 'P') {
                if (Entry* e = mutable_selected_entry(); e != nullptr && e->error.empty()) {
                    e->pinned = !e->pinned;
                    if (on_pin_) {
                        on_pin_(e->name, e->pinned);
                    }
                    mark_dirty();
                }
                return true;
            }
            if (ch == ' ') {
                if (Entry* e = mutable_selected_entry(); e != nullptr && e->error.empty()) {
                    e->disabled = !e->disabled;
                    if (on_toggle_disabled_) {
                        on_toggle_disabled_(e->name, e->disabled);
                    }
                    mark_dirty();
                }
                return true;
            }
            if (ch == 'i' || ch == 'I') {
                if (selected_entry() != nullptr) {
                    info_open_ = true;
                    info_scroll_ = 0;
                    update_panel_bounds();
                    mark_dirty();
                }
                return true;
            }
            if (ch == 'r' || ch == 'R') {
                if (on_reload_) {
                    on_reload_();
                }
                return true;
            }
        }
        return true;
    }

    if (const auto* mouse = std::get_if<tuinator::MouseEvent>(&event)) {
        if (mouse->action == tuinator::MouseAction::Press && mouse->button == tuinator::MouseButton::Left) {
            if (!panel_bounds_.contains(mouse->position)) {
                close();
                return true;
            }
            const int row = mouse->position.y - (panel_bounds_.y + 1);
            if (!info_open_ && row >= 0 && row < visible_rows()) {
                const int idx = scroll_ + row;
                if (idx >= 0 && idx < static_cast<int>(filtered_.size())) {
                    if (idx == selected_) {
                        if (const Entry* e = selected_entry(); e != nullptr && e->error.empty()) {
                            const std::string name = e->name;
                            open_ = false;
                            if (on_invoke_) {
                                on_invoke_(name);
                            }
                        } else {
                            info_open_ = true;
                            info_scroll_ = 0;
                            update_panel_bounds();
                        }
                    } else {
                        selected_ = idx;
                    }
                    mark_dirty();
                }
            }
            return true;
        }
        if (mouse->action == tuinator::MouseAction::WheelUp || mouse->action == tuinator::MouseAction::WheelDown) {
            const int delta = mouse->action == tuinator::MouseAction::WheelUp ? -1 : 1;
            if (info_open_) {
                info_scroll_ = std::max(0, info_scroll_ + delta);
            } else if (!filtered_.empty()) {
                selected_ = std::clamp(selected_ + delta, 0, static_cast<int>(filtered_.size()) - 1);
                ensure_selection_visible();
            }
            mark_dirty();
            return true;
        }
    }
    return true;
}
