#include "search_modal.hpp"

#include "ui_layout.hpp"
#include "ui_locale.hpp"
#include "ui_navigation.hpp"
#include "ui_test_ids.hpp"
#include "ui_theme.hpp"

#include <libtaiji.h>

#include <tuinator/render/text.hpp>

#include <algorithm>
#include <array>
#include <cctype>
#include <cstdio>
#include <cstdlib>
#include <ctime>

namespace {

class SearchHitRegion : public tuinator::Widget {
  public:
    explicit SearchHitRegion(std::string id) { set_test_id(std::move(id)); }
    tuinator::Size preferred_size() const override { return {0, 0}; }
    void layout(tuinator::Rect bounds) override { bounds_ = bounds; }
    void paint(tuinator::PaintContext&) const override {}
};

std::string unescape_json(const std::string& value) {
    std::string out;
    out.reserve(value.size());
    for (std::size_t i = 0; i < value.size(); ++i) {
        if (value[i] != '\\' || i + 1 >= value.size()) {
            out.push_back(value[i]);
            continue;
        }
        const char next = value[++i];
        switch (next) {
        case '"': out.push_back('"'); break;
        case '\\': out.push_back('\\'); break;
        case '/': out.push_back('/'); break;
        case 'n': out.push_back('\n'); break;
        case 'r': out.push_back('\r'); break;
        case 't': out.push_back('\t'); break;
        default: out.push_back(next); break;
        }
    }
    return out;
}

std::string extract_json_string(const std::string& obj, const std::string& key) {
    const std::string needle = "\"" + key + "\":";
    const std::size_t pos = obj.find(needle);
    if (pos == std::string::npos) {
        return "";
    }
    std::size_t i = pos + needle.size();
    while (i < obj.size() && (obj[i] == ' ' || obj[i] == '\t')) {
        ++i;
    }
    if (i >= obj.size() || obj[i] != '"') {
        return "";
    }
    ++i;
    std::string raw;
    while (i < obj.size()) {
        if (obj[i] == '"') {
            return unescape_json(raw);
        }
        if (obj[i] == '\\' && i + 1 < obj.size()) {
            raw.push_back(obj[i]);
            raw.push_back(obj[i + 1]);
            i += 2;
            continue;
        }
        raw.push_back(obj[i++]);
    }
    return "";
}

bool extract_json_bool(const std::string& obj, const std::string& key) {
    const std::string needle = "\"" + key + "\":";
    const std::size_t pos = obj.find(needle);
    if (pos == std::string::npos) {
        return false;
    }
    std::size_t i = pos + needle.size();
    while (i < obj.size() && (obj[i] == ' ' || obj[i] == '\t')) {
        ++i;
    }
    return obj.compare(i, 4, "true") == 0;
}

std::vector<std::string> split_json_array_objects(const std::string& json) {
    std::vector<std::string> out;
    const std::size_t open_bracket = json.find('[');
    if (open_bracket == std::string::npos) {
        return out;
    }
    int depth = 0;
    std::size_t start = std::string::npos;
    for (std::size_t i = open_bracket; i < json.size(); ++i) {
        const char ch = json[i];
        if (ch == '"') {
            ++i;
            while (i < json.size()) {
                if (json[i] == '\\' && i + 1 < json.size()) {
                    i += 2;
                    continue;
                }
                if (json[i] == '"') {
                    break;
                }
                ++i;
            }
            continue;
        }
        if (ch == '{') {
            if (depth == 1 && start == std::string::npos) {
                start = i;
            }
            ++depth;
        } else if (ch == '}') {
            --depth;
            if (depth == 1 && start != std::string::npos) {
                out.push_back(json.substr(start, i - start + 1));
                start = std::string::npos;
            }
        } else if (ch == '[') {
            ++depth;
        } else if (ch == ']') {
            --depth;
            if (depth <= 0) {
                break;
            }
        }
    }
    return out;
}

std::string to_lower_ascii(std::string s) {
    for (char& ch : s) {
        if (static_cast<unsigned char>(ch) < 128) {
            ch = static_cast<char>(std::tolower(static_cast<unsigned char>(ch)));
        }
    }
    return s;
}

std::vector<std::string> free_query_keywords(const std::string& query) {
    std::vector<std::string> out;
    std::size_t i = 0;
    while (i < query.size()) {
        while (i < query.size() && query[i] == ' ') {
            ++i;
        }
        if (i >= query.size()) {
            break;
        }
        std::size_t j = i;
        while (j < query.size() && query[j] != ' ') {
            ++j;
        }
        const std::string tok = to_lower_ascii(query.substr(i, j - i));
        i = j;
        if (tok.rfind("p:", 0) == 0 || tok.rfind("f:", 0) == 0 || tok.rfind("m:", 0) == 0 ||
            tok.rfind("t:", 0) == 0 || tok == "is:active" || tok == "is:chat" || tok == "is:chats" ||
            tok == "c:") {
            continue;
        }
        if (!tok.empty()) {
            out.push_back(tok);
        }
    }
    return out;
}

std::string truncate_cols(const std::string& text, int max_cols) {
    if (max_cols <= 0 || text.empty()) {
        return {};
    }
    if (tuinator::text_display_width(text) <= max_cols) {
        return text;
    }
    if (max_cols <= 1) {
        return "…";
    }
    const std::size_t bytes = tuinator::text_byte_length_for_width(text, max_cols - 1);
    if (bytes == 0) {
        return "…";
    }
    return text.substr(0, bytes) + "…";
}

void pop_last_utf8(std::string& s) {
    while (!s.empty() && (static_cast<unsigned char>(s.back()) & 0xC0) == 0x80) {
        s.pop_back();
    }
    if (!s.empty()) {
        s.pop_back();
    }
}

void pop_last_word(std::string& s) {
    while (!s.empty() && s.back() == ' ') {
        s.pop_back();
    }
    while (!s.empty() && s.back() != ' ') {
        pop_last_utf8(s);
    }
}

std::size_t next_utf8_len(const std::string& s, std::size_t pos) {
    const unsigned char lead = static_cast<unsigned char>(s[pos]);
    if (lead < 0x80) return 1;
    if ((lead & 0xE0) == 0xC0) return std::min<std::size_t>(2, s.size() - pos);
    if ((lead & 0xF0) == 0xE0) return std::min<std::size_t>(3, s.size() - pos);
    if ((lead & 0xF8) == 0xF0) return std::min<std::size_t>(4, s.size() - pos);
    return 1;
}

std::vector<bool> compute_highlight_mask(const std::string& text, const std::vector<std::string>& keywords) {
    std::vector<bool> mask(text.size(), false);
    if (keywords.empty() || text.empty()) {
        return mask;
    }
    const std::string lower = to_lower_ascii(text);
    bool any_substr = false;
    for (const std::string& kw : keywords) {
        if (kw.empty()) {
            continue;
        }
        std::size_t pos = 0;
        while ((pos = lower.find(kw, pos)) != std::string::npos) {
            any_substr = true;
            for (std::size_t k = pos; k < std::min(text.size(), pos + kw.size()); ++k) {
                mask[k] = true;
            }
            pos += kw.size();
        }
    }
    if (!any_substr && keywords.size() == 1) {
        // Fallback fuzzy subsequence highlight for title matches like "srvset" -> "Server Setup".
        const std::string& kw = keywords[0];
        std::size_t ti = 0;
        std::vector<std::size_t> matched;
        bool ok = true;
        for (std::size_t qi = 0; qi < kw.size();) {
            const std::size_t qlen = next_utf8_len(kw, qi);
            const std::string qch = kw.substr(qi, qlen);
            bool found = false;
            while (ti < lower.size()) {
                const std::size_t tlen = next_utf8_len(lower, ti);
                if (lower.compare(ti, tlen, qch) == 0) {
                    for (std::size_t k = 0; k < tlen; ++k) {
                        matched.push_back(ti + k);
                    }
                    ti += tlen;
                    found = true;
                    break;
                }
                ti += tlen;
            }
            if (!found) {
                ok = false;
                break;
            }
            qi += qlen;
        }
        if (ok) {
            for (std::size_t idx : matched) {
                if (idx < mask.size()) {
                    mask[idx] = true;
                }
            }
        }
    }
    return mask;
}

constexpr std::array<std::pair<const char*, const char*>, 6> kFilterChips{{
    {"f:", "f:folder"},
    {"p:", "p:project"},
    {"is:active", "is:active"},
    {"t:today", "t:today"},
    {"t:7d", "t:7d"},
    {"m:", "m:model"},
}};

} // namespace

SearchModal::SearchModal(tuinator::Theme theme) : theme_(theme) {
    set_test_id(taiji::ui::test_id::kSearchModal);
}

std::vector<SearchModal::Hit> SearchModal::parse_hits_json(const std::string& json) {
    std::vector<Hit> out;
    for (const std::string& obj : split_json_array_objects(json)) {
        Hit h;
        h.project_root = extract_json_string(obj, "project_root");
        h.group_name = extract_json_string(obj, "group_name");
        h.domain = extract_json_string(obj, "domain");
        h.session_id = extract_json_string(obj, "session_id");
        h.session_name = extract_json_string(obj, "session_name");
        h.model = extract_json_string(obj, "model");
        h.role = extract_json_string(obj, "role");
        h.snippet = extract_json_string(obj, "snippet");
        h.match_kind = extract_json_string(obj, "match_kind");
        h.updated_at = extract_json_string(obj, "updated_at");
        h.active = extract_json_bool(obj, "active");
        if (!h.session_id.empty()) {
            out.push_back(std::move(h));
        }
    }
    return out;
}

void SearchModal::open(const std::string& initial_query) {
    open_ = true;
    query_ = initial_query;
    selected_ = 0;
    hovered_ = -1;
    scroll_ = 0;
    update_panel_bounds();
    run_search();
    mark_dirty();
}

void SearchModal::close() {
    if (!open_) {
        return;
    }
    open_ = false;
    hovered_ = -1;
    sync_hit_regions();
    mark_dirty();
    if (on_close_) {
        on_close_();
    }
}

void SearchModal::run_search() {
    if (search_fn_) {
        hits_ = search_fn_(query_);
    } else if (handle_ != 0) {
        char* raw = taiji_search_sessions(handle_, const_cast<char*>(query_.c_str()), 40);
        if (raw != nullptr) {
            hits_ = parse_hits_json(raw);
            std::free(raw);
        } else {
            hits_.clear();
        }
    } else {
        hits_.clear();
    }
    selected_ = hits_.empty() ? 0 : std::clamp(selected_, 0, static_cast<int>(hits_.size()) - 1);
    scroll_ = 0;
    ensure_selection_visible();
    sync_hit_regions();
}

tuinator::Size SearchModal::preferred_size() const {
    return bounds_.width > 0 && bounds_.height > 0 ? bounds_.size() : tuinator::Size{80, 24};
}

void SearchModal::update_panel_bounds() {
    if (bounds_.width <= 0 || bounds_.height <= 0) {
        panel_bounds_ = {};
        return;
    }
    const int pw = std::max(28, std::min(88, bounds_.width - 6));
    const int ph = std::max(12, std::min(26, bounds_.height - 4));
    const int px = bounds_.x + std::max(0, (bounds_.width - pw) / 2);
    const int py = bounds_.y + std::max(0, (bounds_.height - ph) / 2);
    panel_bounds_ = {px, py, pw, ph};
}

void SearchModal::layout(tuinator::Rect bounds) {
    bounds_ = bounds;
    update_panel_bounds();
    sync_hit_regions();
}

int SearchModal::visible_hit_capacity() const {
    // Border top (1) + input (1) + chips (1) + divider (1) + footer (1) + border bottom (1) = 6 chrome rows
    const int inner_h = std::max(0, panel_bounds_.height - 6);
    return std::max(1, inner_h / 2);
}

void SearchModal::ensure_selection_visible() {
    const int cap = visible_hit_capacity();
    if (selected_ < scroll_) {
        scroll_ = selected_;
    } else if (selected_ >= scroll_ + cap) {
        scroll_ = selected_ - cap + 1;
    }
    const int max_scroll = std::max(0, static_cast<int>(hits_.size()) - cap);
    scroll_ = std::clamp(scroll_, 0, max_scroll);
}

void SearchModal::sync_hit_regions() {
    hit_regions_.clear();
    chips_.clear();
    if (!open_ || panel_bounds_.width <= 4 || panel_bounds_.height <= 8) {
        return;
    }
    const int ix = panel_bounds_.x + 2;
    const int iw = std::max(1, panel_bounds_.width - 4);
    const int input_y = panel_bounds_.y + 1;
    const int chips_y = panel_bounds_.y + 2;
    const int results_y = panel_bounds_.y + 4;
    const int cap = visible_hit_capacity();

    auto input_reg = std::make_unique<SearchHitRegion>(taiji::ui::test_id::kSearchModalInput);
    input_reg->layout({ix, input_y, iw, 1});
    hit_regions_.push_back(std::move(input_reg));

    int cx = ix;
    for (const auto& [token, label] : kFilterChips) {
        const std::string text = "[" + std::string(label) + "]";
        const int w = tuinator::text_display_width(text);
        if (cx + w > panel_bounds_.x + panel_bounds_.width - 2) {
            break;
        }
        chips_.push_back(ChipRect{.token = token, .label = text, .rect = {cx, chips_y, w, 1}});
        cx += w + 1;
    }

    auto results_reg = std::make_unique<SearchHitRegion>(taiji::ui::test_id::kSearchModalResults);
    results_reg->layout({panel_bounds_.x + 1, results_y, std::max(1, panel_bounds_.width - 2), cap * 2});
    hit_regions_.push_back(std::move(results_reg));

    const int visible = std::min(cap, std::max(0, static_cast<int>(hits_.size()) - scroll_));
    for (int i = 0; i < visible; ++i) {
        auto row_reg = std::make_unique<SearchHitRegion>(taiji::ui::test_id::search_result(scroll_ + i));
        row_reg->layout({panel_bounds_.x + 1, results_y + i * 2, std::max(1, panel_bounds_.width - 2), 2});
        hit_regions_.push_back(std::move(row_reg));
    }
}

void SearchModal::for_each_descendant(const std::function<void(tuinator::Widget*)>& visitor) {
    Widget::for_each_descendant(visitor);
    for (const auto& reg : hit_regions_) {
        if (reg != nullptr) {
            visitor(reg.get());
        }
    }
}

void SearchModal::for_each_descendant(const std::function<void(const tuinator::Widget*)>& visitor) const {
    Widget::for_each_descendant(visitor);
    for (const auto& reg : hit_regions_) {
        if (reg != nullptr) {
            visitor(reg.get());
        }
    }
}

void SearchModal::toggle_chip_token(const std::string& token) {
    const std::string lower_q = to_lower_ascii(query_);
    const std::string lower_tok = to_lower_ascii(token);
    if (token.back() != ':') {
        const std::size_t pos = lower_q.find(lower_tok);
        if (pos != std::string::npos) {
            query_.erase(pos, token.size());
            while (pos < query_.size() && query_[pos] == ' ') {
                query_.erase(pos, 1);
            }
            while (!query_.empty() && query_.back() == ' ') {
                query_.pop_back();
            }
            run_search();
            mark_dirty();
            return;
        }
    }
    if (!query_.empty() && query_.back() != ' ') {
        query_.push_back(' ');
    }
    query_ += token;
    run_search();
    mark_dirty();
}

std::string SearchModal::format_relative_time(const std::string& iso_time) const {
    if (iso_time.empty()) {
        return "";
    }
    std::tm tm{};
    int year = 0, month = 0, day = 0, hour = 0, minute = 0, second = 0;
    if (std::sscanf(iso_time.c_str(), "%d-%d-%dT%d:%d:%d", &year, &month, &day, &hour, &minute, &second) < 6) {
        return "";
    }
    tm.tm_year = year - 1900;
    tm.tm_mon = month - 1;
    tm.tm_mday = day;
    tm.tm_hour = hour;
    tm.tm_min = minute;
    tm.tm_sec = second;
    tm.tm_isdst = -1;
    const std::time_t created = timegm(&tm);
    if (created <= 0) {
        return "";
    }
    const std::time_t now = std::time(nullptr);
    const std::time_t diff = now > created ? now - created : 0;
    char buf[16];
    if (diff < 60) {
        std::snprintf(buf, sizeof(buf), "now");
    } else if (diff < 3600) {
        std::snprintf(buf, sizeof(buf), "%dm", static_cast<int>(diff / 60));
    } else if (diff < 86400) {
        std::snprintf(buf, sizeof(buf), "%dh", static_cast<int>(diff / 3600));
    } else {
        std::snprintf(buf, sizeof(buf), "%dd", static_cast<int>(diff / 86400));
    }
    return buf;
}

std::string SearchModal::domain_badge(const Hit& hit) const {
    if (hit.domain == "chats") {
        return "[CHATS]";
    }
    if (hit.domain == "projects") {
        return "[Project: " + (hit.group_name.empty() ? "Project" : hit.group_name) + "]";
    }
    return "[" + (hit.group_name.empty() ? "Folder" : hit.group_name) + "]";
}

void SearchModal::draw_highlighted_text(tuinator::Canvas& canvas, tuinator::Point pos, const std::string& text,
                                        int max_cols, const tuinator::Style& base,
                                        const tuinator::Style& hl) const {
    if (max_cols <= 0 || text.empty()) {
        return;
    }
    const std::string shown = truncate_cols(text, max_cols);
    const auto keywords = free_query_keywords(query_);
    const auto mask = compute_highlight_mask(shown, keywords);
    int x = pos.x;
    std::size_t i = 0;
    while (i < shown.size() && x < pos.x + max_cols) {
        const bool is_hl = i < mask.size() && mask[i];
        std::size_t j = i;
        while (j < shown.size() && ((j < mask.size() && mask[j]) == is_hl)) {
            j += next_utf8_len(shown, j);
        }
        const std::string chunk = shown.substr(i, j - i);
        canvas.draw_text({x, pos.y}, chunk, is_hl ? hl : base);
        x += tuinator::text_display_width(chunk);
        i = j;
    }
}

void SearchModal::paint(tuinator::PaintContext& ctx) const {
    if (!open_ || panel_bounds_.width < 12 || panel_bounds_.height < 8) {
        return;
    }
    const tuinator::Rect local{panel_bounds_.x - bounds_.x, panel_bounds_.y - bounds_.y, panel_bounds_.width,
                               panel_bounds_.height};
    const tuinator::Rgb bg = ui_sidebar_bg();
    tuinator::Style fill = ui_sidebar_panel_style();
    fill.background_rgb = bg;
    ctx.canvas.fill_rect(local, ' ', fill);

    tuinator::Style border = ui_secondary_style(theme_);
    border.foreground_rgb = ui_border_chrome();
    border.background_rgb = bg;
    ctx.canvas.draw_box(local, border, theme_.glyphs);

    const std::string search_word = ui_shell("sidebar.search");
    const std::string title = " " + (search_word.empty() ? "Search" : search_word) + " ";
    tuinator::Style title_style = ui_accent_on_sidebar();
    title_style.bold = true;
    title_style.background_rgb = bg;
    ctx.canvas.draw_text({local.x + 2, local.y}, title, ui_resolve_panel_text(title_style, bg));

    const int ix = local.x + 2;
    const int iw = std::max(1, local.width - 4);
    const int input_y = local.y + 1;
    const int chips_y = local.y + 2;
    const int div_y = local.y + 3;
    const int results_y = local.y + 4;
    const int footer_y = local.y + local.height - 2;

    // Input row
    tuinator::Style prompt_style = ui_accent_on_sidebar();
    prompt_style.bold = true;
    prompt_style.background_rgb = bg;
    ctx.canvas.draw_text({ix, input_y}, "> ", ui_resolve_panel_text(prompt_style, bg));

    const int q_max = std::max(1, iw - 3);
    if (query_.empty()) {
        tuinator::Style placeholder = ui_secondary_style(theme_);
        placeholder.dim = true;
        placeholder.background_rgb = bg;
        ctx.canvas.draw_text({ix + 2, input_y},
                             truncate_cols("Search chats, folders, projects & messages…", q_max),
                             ui_resolve_panel_text(placeholder, bg));
        tuinator::Style cursor = ui_accent_on_sidebar();
        cursor.background_rgb = bg;
        ctx.canvas.draw_text({ix + 2, input_y}, "▏", ui_resolve_panel_text(cursor, bg));
    } else {
        const std::string shown_q = truncate_cols(query_, q_max);
        tuinator::Style q_style = theme_.label;
        q_style.background_rgb = bg;
        ctx.canvas.draw_text({ix + 2, input_y}, shown_q, ui_resolve_panel_text(q_style, bg));
        const int cur_x = ix + 2 + tuinator::text_display_width(shown_q);
        tuinator::Style cursor = ui_accent_on_sidebar();
        cursor.background_rgb = bg;
        ctx.canvas.draw_text({std::min(local.x + local.width - 2, cur_x), input_y}, "▏",
                             ui_resolve_panel_text(cursor, bg));
    }

    // Filter chips row
    const std::string lower_q = to_lower_ascii(query_);
    for (const ChipRect& chip : chips_) {
        const bool active = lower_q.find(to_lower_ascii(chip.token)) != std::string::npos;
        tuinator::Style cs = active ? ui_accent_on_sidebar() : ui_secondary_style(theme_);
        cs.background_rgb = active ? ui_badge_bg() : bg;
        cs.bold = active;
        ctx.canvas.draw_text({chip.rect.x - bounds_.x, chips_y}, chip.label,
                             ui_resolve_panel_text(cs, cs.background_rgb.value_or(bg)));
    }

    // Divider
    std::string line;
    for (int x = 0; x < std::max(0, local.width - 2); ++x) {
        line += u8"─";
    }
    tuinator::Style div_style = ui_secondary_style(theme_);
    div_style.dim = true;
    div_style.background_rgb = bg;
    ctx.canvas.draw_text({local.x + 1, div_y}, line, ui_resolve_panel_text(div_style, bg));

    // Results
    const int cap = visible_hit_capacity();
    if (hits_.empty()) {
        tuinator::Style empty = ui_secondary_style(theme_);
        empty.dim = true;
        empty.background_rgb = bg;
        ctx.canvas.draw_text({ix, results_y}, "No matching chats or messages.",
                             ui_resolve_panel_text(empty, bg));
    } else {
        const int visible = std::min(cap, std::max(0, static_cast<int>(hits_.size()) - scroll_));
        for (int i = 0; i < visible; ++i) {
            const int idx = scroll_ + i;
            const Hit& hit = hits_[static_cast<std::size_t>(idx)];
            const bool is_sel = idx == selected_;
            const bool is_hov = idx == hovered_;
            const int ry = results_y + i * 2;
            const tuinator::Rgb row_bg = is_sel ? ui_list_active_bg() : (is_hov ? ui_badge_bg() : bg);
            tuinator::Style row_fill = ui_sidebar_panel_style();
            row_fill.background_rgb = row_bg;
            ctx.canvas.fill_rect({local.x + 1, ry, local.width - 2, 2}, ' ', row_fill);

            if (is_sel) {
                tuinator::Style bar = ui_accent_on_sidebar();
                bar.foreground_rgb = ui_session_active_bar();
                bar.bold = true;
                bar.background_rgb = row_bg;
                ctx.canvas.draw_text({local.x + 1, ry}, "▎", ui_resolve_panel_text(bar, row_bg));
                ctx.canvas.draw_text({local.x + 1, ry + 1}, "▎", ui_resolve_panel_text(bar, row_bg));
            }

            const std::string age = format_relative_time(hit.updated_at);
            const int age_w = age.empty() ? 0 : tuinator::text_display_width(age) + 1;
            const std::string badge = domain_badge(hit);
            tuinator::Style badge_style = ui_secondary_style(theme_);
            badge_style.foreground_rgb = ui_quick_action_code();
            badge_style.background_rgb = row_bg;
            const int badge_max = std::min(22, iw / 3);
            const std::string shown_badge = truncate_cols(badge, badge_max);
            ctx.canvas.draw_text({ix, ry}, shown_badge, ui_resolve_panel_text(badge_style, row_bg));

            const int title_x = ix + tuinator::text_display_width(shown_badge) + 1;
            const std::string model_tag = hit.model.empty() ? "" : ("  · " + hit.model);
            const int right_limit = local.x + local.width - 2 - age_w;
            const int avail_title = std::max(4, right_limit - title_x);

            tuinator::Style title_base = theme_.label;
            title_base.bold = is_sel || hit.match_kind == "title";
            title_base.foreground_rgb = is_sel ? ui_list_active_fg() : ui_section_heading();
            title_base.background_rgb = row_bg;
            tuinator::Style hl_style = title_base;
            hl_style.foreground_rgb = ui_quick_action_git();
            hl_style.bold = true;

            draw_highlighted_text(ctx.canvas, {title_x, ry}, hit.session_name, avail_title,
                                  ui_resolve_panel_text(title_base, row_bg),
                                  ui_resolve_panel_text(hl_style, row_bg));

            const int after_title_x = title_x + tuinator::text_display_width(truncate_cols(hit.session_name, avail_title));
            if (!model_tag.empty() && after_title_x + 8 < right_limit) {
                tuinator::Style m_style = ui_secondary_style(theme_);
                m_style.dim = true;
                m_style.background_rgb = row_bg;
                ctx.canvas.draw_text({after_title_x, ry},
                                     truncate_cols(model_tag, right_limit - after_title_x),
                                     ui_resolve_panel_text(m_style, row_bg));
            }
            if (!age.empty()) {
                tuinator::Style a_style = ui_secondary_style(theme_);
                a_style.background_rgb = row_bg;
                ctx.canvas.draw_text({local.x + local.width - 2 - tuinator::text_display_width(age), ry}, age,
                                     ui_resolve_panel_text(a_style, row_bg));
            }

            // Line 2: snippet preview or project root hint
            tuinator::Style sub_base = ui_secondary_style(theme_);
            sub_base.background_rgb = row_bg;
            tuinator::Style sub_hl = sub_base;
            sub_hl.foreground_rgb = ui_quick_action_git();
            sub_hl.bold = true;
            if (!hit.snippet.empty()) {
                const std::string role_prefix = hit.role == "assistant" ? "AI: " : (hit.role == "user" ? "You: " : "");
                ctx.canvas.draw_text({ix, ry + 1}, role_prefix, ui_resolve_panel_text(sub_base, row_bg));
                const int sx = ix + tuinator::text_display_width(role_prefix);
                draw_highlighted_text(ctx.canvas, {sx, ry + 1}, hit.snippet, std::max(4, iw - tuinator::text_display_width(role_prefix)),
                                      ui_resolve_panel_text(sub_base, row_bg),
                                      ui_resolve_panel_text(sub_hl, row_bg));
            } else {
                sub_base.dim = true;
                const std::string sub = hit.domain == "chats" ? "Standalone chat" : hit.project_root;
                ctx.canvas.draw_text({ix, ry + 1}, truncate_cols(sub, iw), ui_resolve_panel_text(sub_base, row_bg));
            }
        }
    }

    // Footer
    tuinator::Style f_style = ui_secondary_style(theme_);
    f_style.dim = true;
    f_style.background_rgb = bg;
    ctx.canvas.draw_text({ix, footer_y}, "↑↓ Navigate · Enter Open · Esc Close",
                         ui_resolve_panel_text(f_style, bg));
    const std::string count = std::to_string(hits_.size()) + (hits_.size() == 1 ? " result" : " results");
    const int cw = tuinator::text_display_width(count);
    if (local.x + local.width - 2 - cw > ix + 34) {
        ctx.canvas.draw_text({local.x + local.width - 2 - cw, footer_y}, count,
                             ui_resolve_panel_text(f_style, bg));
    }
}

int SearchModal::result_index_at(tuinator::Point point) const {
    const int results_y = panel_bounds_.y + 4;
    const int cap = visible_hit_capacity();
    if (point.x <= panel_bounds_.x || point.x >= panel_bounds_.x + panel_bounds_.width - 1) {
        return -1;
    }
    if (point.y < results_y || point.y >= results_y + cap * 2) {
        return -1;
    }
    const int idx = scroll_ + (point.y - results_y) / 2;
    if (idx < 0 || idx >= static_cast<int>(hits_.size())) {
        return -1;
    }
    return idx;
}

bool SearchModal::handle_event(const tuinator::Event& event) {
    if (!open_) {
        return false;
    }
    if (const auto* mouse = std::get_if<tuinator::MouseEvent>(&event)) {
        if (mouse->action == tuinator::MouseAction::Move) {
            const int idx = result_index_at(mouse->position);
            if (idx != hovered_) {
                hovered_ = idx;
                mark_dirty();
            }
            return true;
        }
        if (mouse->action == tuinator::MouseAction::WheelUp) {
            if (!hits_.empty()) {
                selected_ = std::max(0, selected_ - 1);
                ensure_selection_visible();
                sync_hit_regions();
                mark_dirty();
            }
            return true;
        }
        if (mouse->action == tuinator::MouseAction::WheelDown) {
            if (!hits_.empty()) {
                selected_ = std::min(static_cast<int>(hits_.size()) - 1, selected_ + 1);
                ensure_selection_visible();
                sync_hit_regions();
                mark_dirty();
            }
            return true;
        }
        if (mouse->action == tuinator::MouseAction::Release && mouse->button == tuinator::MouseButton::Left) {
            if (!panel_bounds_.contains(mouse->position)) {
                close();
                return true;
            }
            for (const ChipRect& chip : chips_) {
                if (chip.rect.contains(mouse->position)) {
                    toggle_chip_token(chip.token);
                    return true;
                }
            }
            const int idx = result_index_at(mouse->position);
            if (idx >= 0) {
                const Hit hit = hits_[static_cast<std::size_t>(idx)];
                close();
                if (on_select_) {
                    on_select_(hit.project_root, hit.session_id);
                }
                return true;
            }
            return true;
        }
        return true;
    }

    const auto* key = std::get_if<tuinator::KeyPress>(&event);
    if (key == nullptr) {
        return false;
    }

    if (key->key == tuinator::Key::Escape) {
        close();
        return true;
    }
    if (key->key == tuinator::Key::Enter) {
        if (!hits_.empty() && selected_ >= 0 && selected_ < static_cast<int>(hits_.size())) {
            const Hit hit = hits_[static_cast<std::size_t>(selected_)];
            close();
            if (on_select_) {
                on_select_(hit.project_root, hit.session_id);
            }
        }
        return true;
    }
    if (key->key == tuinator::Key::Up || ui_key_ctrl_char(*key, 'p') || ui_key_ctrl_char(*key, 'k')) {
        if (!hits_.empty()) {
            selected_ = std::max(0, selected_ - 1);
            ensure_selection_visible();
            sync_hit_regions();
            mark_dirty();
        }
        return true;
    }
    if (key->key == tuinator::Key::Down || ui_key_ctrl_char(*key, 'n') || ui_key_ctrl_char(*key, 'j')) {
        if (!hits_.empty()) {
            selected_ = std::min(static_cast<int>(hits_.size()) - 1, selected_ + 1);
            ensure_selection_visible();
            sync_hit_regions();
            mark_dirty();
        }
        return true;
    }
    if (key->key == tuinator::Key::Backspace) {
        if (!query_.empty()) {
            pop_last_utf8(query_);
            selected_ = 0;
            run_search();
            mark_dirty();
        }
        return true;
    }
    if (ui_key_ctrl_char(*key, 'w')) {
        if (!query_.empty()) {
            pop_last_word(query_);
            selected_ = 0;
            run_search();
            mark_dirty();
        }
        return true;
    }
    if (ui_key_ctrl_char(*key, 'u')) {
        if (!query_.empty()) {
            query_.clear();
            selected_ = 0;
            run_search();
            mark_dirty();
        }
        return true;
    }
    if (tuinator::allows_text_insert_modifiers(*key)) {
        const std::string insert = tuinator::keypress_insert_text(*key);
        if (!insert.empty()) {
            query_ += insert;
            selected_ = 0;
            run_search();
            mark_dirty();
        }
        return true;
    }
    return true;
}
