#include "question_composer.hpp"

#include "ui_anim.hpp"
#include "ui_locale.hpp"
#include "ui_theme.hpp"

#include <tuinator/render/text.hpp>

#include <algorithm>
#include <cctype>
#include <ctime>
#include <sstream>

namespace {

void append_utf8(std::string& out, unsigned long codepoint) {
    if (codepoint < 0x80) {
        out.push_back(static_cast<char>(codepoint));
    } else if (codepoint < 0x800) {
        out.push_back(static_cast<char>(0xC0 | (codepoint >> 6)));
        out.push_back(static_cast<char>(0x80 | (codepoint & 0x3F)));
    } else {
        out.push_back(static_cast<char>(0xE0 | (codepoint >> 12)));
        out.push_back(static_cast<char>(0x80 | ((codepoint >> 6) & 0x3F)));
        out.push_back(static_cast<char>(0x80 | (codepoint & 0x3F)));
    }
}

std::string trim_copy(std::string_view text) {
    const std::size_t start = text.find_first_not_of(" \t\r\n");
    if (start == std::string_view::npos) {
        return {};
    }
    const std::size_t end = text.find_last_not_of(" \t\r\n");
    return std::string(text.substr(start, end - start + 1));
}

std::string json_extract_string(const std::string& json, const std::string& key) {
    const std::string needle = "\"" + key + "\":";
    const std::size_t pos = json.find(needle);
    if (pos == std::string::npos) {
        return {};
    }
    std::size_t i = pos + needle.size();
    while (i < json.size() && (json[i] == ' ' || json[i] == '\t')) {
        ++i;
    }
    if (i >= json.size() || json[i] != '"') {
        return {};
    }
    ++i;
    std::string out;
    while (i < json.size()) {
        const char ch = json[i++];
        if (ch == '\\' && i < json.size()) {
            const char esc = json[i++];
            switch (esc) {
            case '"':
            case '\\':
            case '/':
                out.push_back(esc);
                break;
            case 'b':
                out.push_back('\b');
                break;
            case 'f':
                out.push_back('\f');
                break;
            case 'n':
                out.push_back('\n');
                break;
            case 'r':
                out.push_back('\r');
                break;
            case 't':
                out.push_back('\t');
                break;
            case 'u': {
                if (i + 4 > json.size()) {
                    out.push_back('u');
                    break;
                }
                unsigned long codepoint = 0;
                bool valid = true;
                for (int digit = 0; digit < 4; ++digit) {
                    const char hex = json[i + static_cast<std::size_t>(digit)];
                    codepoint <<= 4;
                    if (hex >= '0' && hex <= '9') {
                        codepoint |= static_cast<unsigned long>(hex - '0');
                    } else if (hex >= 'a' && hex <= 'f') {
                        codepoint |= static_cast<unsigned long>(hex - 'a' + 10);
                    } else if (hex >= 'A' && hex <= 'F') {
                        codepoint |= static_cast<unsigned long>(hex - 'A' + 10);
                    } else {
                        valid = false;
                        break;
                    }
                }
                if (!valid) {
                    out.push_back('u');
                    break;
                }
                i += 4;
                append_utf8(out, codepoint);
                break;
            }
            default:
                out.push_back(esc);
                break;
            }
            continue;
        }
        if (ch == '"') {
            break;
        }
        out.push_back(ch);
    }
    return out;
}

std::string json_extract_value(const std::string& json, const std::string& key) {
    const std::string needle = "\"" + key + "\":";
    const std::size_t pos = json.find(needle);
    if (pos == std::string::npos) {
        return {};
    }
    std::size_t i = pos + needle.size();
    while (i < json.size() && (json[i] == ' ' || json[i] == '\t')) {
        ++i;
    }
    if (i >= json.size()) {
        return {};
    }
    if (json[i] == '"') {
        return json_extract_string(json, key);
    }
    if (json[i] == '{' || json[i] == '[') {
        const char open = json[i];
        const char close = open == '{' ? '}' : ']';
        int depth = 0;
        const std::size_t start = i;
        for (; i < json.size(); ++i) {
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
            if (ch == open) {
                ++depth;
            } else if (ch == close) {
                --depth;
                if (depth == 0) {
                    return json.substr(start, i - start + 1);
                }
            }
        }
        return {};
    }
    const std::size_t start = i;
    while (i < json.size() && json[i] != ',' && json[i] != '}' && json[i] != ']') {
        ++i;
    }
    return trim_copy(json.substr(start, i - start));
}

bool json_extract_bool(const std::string& json, const std::string& key) {
    const std::string needle = "\"" + key + "\":";
    const std::size_t pos = json.find(needle);
    if (pos == std::string::npos) {
        return false;
    }
    std::size_t i = pos + needle.size();
    while (i < json.size() && (json[i] == ' ' || json[i] == '\t')) {
        ++i;
    }
    return json.compare(i, 4, "true") == 0;
}

std::vector<std::string> json_extract_object_array(const std::string& json, const std::string& key) {
    const std::string array_json = json_extract_value(json, key);
    if (array_json.empty() || array_json.front() != '[') {
        return {};
    }

    std::vector<std::string> out;
    std::size_t i = 1;
    while (i < array_json.size()) {
        while (i < array_json.size() && (array_json[i] == ' ' || array_json[i] == '\t' || array_json[i] == ',')) {
            ++i;
        }
        if (i >= array_json.size() || array_json[i] == ']') {
            break;
        }
        if (array_json[i] != '{') {
            break;
        }
        int depth = 0;
        const std::size_t start = i;
        for (; i < array_json.size(); ++i) {
            const char ch = array_json[i];
            if (ch == '"') {
                ++i;
                while (i < array_json.size()) {
                    if (array_json[i] == '\\' && i + 1 < array_json.size()) {
                        i += 2;
                        continue;
                    }
                    if (array_json[i] == '"') {
                        break;
                    }
                    ++i;
                }
                continue;
            }
            if (ch == '{') {
                ++depth;
            } else if (ch == '}') {
                --depth;
                if (depth == 0) {
                    out.push_back(array_json.substr(start, i - start + 1));
                    ++i;
                    break;
                }
            }
        }
    }
    return out;
}

std::string json_escape(const std::string& text) {
    std::string out;
    out.reserve(text.size() + 8);
    for (const char ch : text) {
        switch (ch) {
        case '"':
            out += "\\\"";
            break;
        case '\\':
            out += "\\\\";
            break;
        case '\n':
            out += "\\n";
            break;
        case '\r':
            out += "\\r";
            break;
        case '\t':
            out += "\\t";
            break;
        default:
            out.push_back(ch);
            break;
        }
    }
    return out;
}

QuestionComposer::Option parse_option(const std::string& object_json) {
    QuestionComposer::Option opt;
    opt.label = json_extract_string(object_json, "label");
    opt.description = json_extract_string(object_json, "description");
    return opt;
}

QuestionComposer::QuestionInfo parse_question_info(const std::string& object_json) {
    QuestionComposer::QuestionInfo info;
    info.id = json_extract_string(object_json, "id");
    info.header = json_extract_string(object_json, "header");
    info.question = json_extract_string(object_json, "question");
    info.action = json_extract_string(object_json, "action");
    info.resource = json_extract_string(object_json, "resource");
    info.target = json_extract_string(object_json, "target");
    info.created_at = json_extract_string(object_json, "created_at");
    info.multiple = json_extract_bool(object_json, "multiple");
    if (object_json.find("\"custom\"") != std::string::npos) {
        info.custom = json_extract_bool(object_json, "custom");
    }
    for (const std::string& opt_json : json_extract_object_array(object_json, "options")) {
        QuestionComposer::Option opt = parse_option(opt_json);
        if (!opt.label.empty()) {
            info.options.push_back(std::move(opt));
        }
    }
    if (info.header.empty() && !info.question.empty()) {
        info.header = info.question.size() > 30 ? info.question.substr(0, 27) + "..." : info.question;
    }
    return info;
}

std::string to_lower_ascii(std::string_view text) {
    std::string out;
    out.reserve(text.size());
    for (const char ch : text) {
        out.push_back(static_cast<char>(std::tolower(static_cast<unsigned char>(ch))));
    }
    return out;
}

std::string to_upper_ascii(std::string_view text) {
    std::string out;
    out.reserve(text.size());
    for (const char ch : text) {
        out.push_back(static_cast<char>(std::toupper(static_cast<unsigned char>(ch))));
    }
    return out;
}

bool is_permission_question(const QuestionComposer::QuestionInfo& q) {
    const std::string header = to_lower_ascii(trim_copy(q.header));
    return header == "permission" || header.rfind("permission ", 0) == 0 ||
           header.rfind("permission\xc2\xb7", 0) == 0 || header.rfind("permission:", 0) == 0;
}

bool parse_allow_wrapper(const std::string& text, std::string& action, std::string& resource) {
    std::string trimmed = trim_copy(text);
    const std::string lower = to_lower_ascii(trimmed);
    if (lower.rfind("allow ", 0) != 0) {
        return false;
    }
    std::string body = trimmed.substr(6);
    if (!body.empty() && body.back() == '?') {
        body.pop_back();
    }
    const std::string sep = " to use ";
    const std::size_t at = body.find(sep);
    if (at == std::string::npos) {
        return false;
    }
    action = trim_copy(body.substr(0, at));
    resource = trim_copy(body.substr(at + sep.size()));
    return !action.empty();
}

std::string normalize_permission_action(const std::string& raw) {
    const std::string key = to_lower_ascii(trim_copy(raw));
    if (key.empty()) {
        return "ACTION";
    }
    if (key.rfind("mcp:", 0) == 0 || key.rfind("mcp__", 0) == 0) {
        return "MCP";
    }
    if (key == "send_message" || key == "agent_message" || key == "message") {
        return "MESSAGE";
    }
    if (key == "read_file" || key == "read_mcp_resource" || key == "read_lints" || key == "list_dir" ||
        key == "list_mcp_resources" || key == "file_outline" || key == "symbol_lookup" || key == "go_symbol_intel" ||
        key == "git_inspect" || key == "read") {
        return "READ";
    }
    if (key == "web_fetch" || key == "fetch") {
        return "FETCH";
    }
    if (key == "grep" || key == "glob_search" || key == "workspace_find" || key == "rag_search" ||
        key == "web_search" || key == "search_conversations" || key == "search") {
        return "SEARCH";
    }
    if (key == "memory_recall") {
        return "RECALL";
    }
    if (key == "memory_remember" || key == "remember_in_pack") {
        return "REMEMBER";
    }
    if (key == "memory_revise") {
        return "REVISE";
    }
    if (key == "update_actor_state") {
        return "STATE";
    }
    if (key == "create_goal" || key == "update_goal") {
        return "GOAL";
    }
    if (key == "write_file" || key == "edit_file" || key == "batch_edit" || key == "edit_notebook" ||
        key == "manage_file" || key == "write") {
        return "WRITE";
    }
    if (key == "rag_index") {
        return "INDEX";
    }
    if (key == "create_chat_tool") {
        return "TOOL";
    }
    if (key == "decision_remember") {
        return "DECISION";
    }
    if (key == "decide") {
        return "DECIDE";
    }
    if (key == "invoke_skill") {
        return "SKILL";
    }
    if (key == "generate_image") {
        return "IMAGE";
    }
    if (key == "shell" || key == "run_tests" || key == "bg_process" || key == "verify" || key == "exec" ||
        key == "bash" || key == "sh") {
        return "EXEC";
    }
    if (key == "delete_file" || key == "remove_file" || key == "delete" || key == "rm") {
        return "DELETE";
    }
    if (key == "workspace_checkpoint") {
        return "CHECKPOINT";
    }
    if (key == "switch_agent_mode") {
        return "MODE";
    }
    if (key == "set_active_branch") {
        return "BRANCH";
    }
    if (key == "todo_plan") {
        return "PLAN";
    }
    if (key == "await") {
        return "WAIT";
    }
    if (key == "delegate_task") {
        return "DELEGATE";
    }
    std::string out = to_upper_ascii(key);
    for (char& ch : out) {
        if (ch == '_' || ch == '-') {
            ch = ' ';
        }
    }
    return out;
}

double rgb_luminance(tuinator::Rgb c) {
    return 0.2126 * static_cast<double>(c.r) + 0.7152 * static_cast<double>(c.g) + 0.0722 * static_cast<double>(c.b);
}

tuinator::Rgb contrast_foreground(tuinator::Rgb bg) {
    const tuinator::Rgb a = ui_main_bg();
    const tuinator::Rgb b = ui_text();
    const double lum_bg = rgb_luminance(bg);
    const double diff_a = std::abs(lum_bg - rgb_luminance(a));
    const double diff_b = std::abs(lum_bg - rgb_luminance(b));
    const tuinator::Rgb best = diff_a >= diff_b ? a : b;
    if (std::abs(lum_bg - rgb_luminance(best)) >= 60.0) {
        return best;
    }
    return lum_bg > 140.0 ? tuinator::rgb(16, 18, 24) : tuinator::rgb(245, 246, 250);
}

std::string clip_to_cols(const std::string& text, int cols) {
    if (cols <= 0) {
        return {};
    }
    return text.substr(0, tuinator::text_byte_length_for_width(text, cols));
}

std::string ellipsize_to_cols(const std::string& text, int cols) {
    if (cols <= 0) {
        return {};
    }
    if (tuinator::text_display_width(text) <= cols) {
        return text;
    }
    if (cols <= 3) {
        return clip_to_cols(text, cols);
    }
    std::string head = clip_to_cols(text, cols - 3);
    while (!head.empty() && head.back() == ' ') {
        head.pop_back();
    }
    return head + "...";
}

struct ParsedOptionLabel {
    std::string display;
    bool recommended = false;
};

ParsedOptionLabel split_recommended_label(const std::string& raw) {
    ParsedOptionLabel out;
    out.display = raw;
    const std::string trimmed = trim_copy(raw);
    const std::string lower = to_lower_ascii(trimmed);
    constexpr const char* kSuffixes[] = {"(recommended)", "(empfohlen)"};
    for (const char* suffix : kSuffixes) {
        const std::size_t slen = std::char_traits<char>::length(suffix);
        if (lower.size() > slen && lower.compare(lower.size() - slen, slen, suffix) == 0) {
            std::string head = trim_copy(trimmed.substr(0, trimmed.size() - slen));
            if (!head.empty()) {
                out.display = std::move(head);
                out.recommended = true;
                return out;
            }
        }
    }
    return out;
}

constexpr int kMaxPromptRows = 16;

int clamp_width(int width) { return std::max(16, width); }

int painted_columns(const std::string& text) {
    int width = 0;
    for (std::size_t index = 0; index < text.size();) {
        const std::size_t length = std::max<std::size_t>(1, tuinator::utf8_char_length(text, index));
        const int cell = tuinator::text_display_width(std::string_view(text).substr(index, length));
        width += cell > 0 ? cell : 1;
        index += length;
    }
    return width;
}

std::string fit_header(const std::string& text, int max_cols) {
    if (max_cols <= 0 || text.empty()) {
        return {};
    }
    if (tuinator::text_display_width(text) <= max_cols) {
        return text;
    }
    if (max_cols <= 3) {
        return text.substr(0, tuinator::text_byte_length_for_width(text, max_cols));
    }
    return text.substr(0, tuinator::text_byte_length_for_width(text, max_cols - 3)) + "...";
}

std::vector<std::string> wrap_paragraph(const std::string& paragraph, int max_cols) {
    if (max_cols <= 0 || paragraph.empty()) {
        return paragraph.empty() ? std::vector<std::string>{} : std::vector<std::string>{paragraph};
    }

    std::vector<std::string> lines;
    std::istringstream words(paragraph);
    std::string word;
    std::string current;
    while (words >> word) {
        const std::string candidate = current.empty() ? word : current + " " + word;
        if (tuinator::text_display_width(candidate) <= max_cols) {
            current = candidate;
            continue;
        }
        if (!current.empty()) {
            lines.push_back(current);
            current.clear();
        }
        if (tuinator::text_display_width(word) <= max_cols) {
            current = word;
            continue;
        }
        std::size_t offset = 0;
        while (offset < word.size()) {
            const std::size_t bytes = tuinator::text_byte_length_for_width(std::string_view(word).substr(offset), max_cols);
            if (bytes == 0) {
                break;
            }
            lines.push_back(word.substr(offset, bytes));
            offset += bytes;
        }
    }
    if (!current.empty()) {
        lines.push_back(current);
    }
    return lines;
}

std::vector<std::string> wrap_question(const std::string& text, int max_cols) {
    std::vector<std::string> lines;
    std::size_t start = 0;
    while (start <= text.size()) {
        const std::size_t end = text.find('\n', start);
        const std::string paragraph = end == std::string::npos ? text.substr(start) : text.substr(start, end - start);
        const std::vector<std::string> wrapped = wrap_paragraph(paragraph, max_cols);
        if (wrapped.empty()) {
            lines.emplace_back();
        } else {
            lines.insert(lines.end(), wrapped.begin(), wrapped.end());
        }
        if (end == std::string::npos) {
            break;
        }
        start = end + 1;
    }
    if (lines.empty()) {
        lines.emplace_back();
    }
    return lines;
}

} // namespace

bool parse_user_prompt_event(const std::string& json, std::string& request_id,
                             std::vector<QuestionComposer::QuestionInfo>& questions) {
    if (json_extract_string(json, "type") != "user_prompt") {
        return false;
    }
    const std::string data_json = json_extract_value(json, "data");
    if (data_json.empty()) {
        return false;
    }
    request_id = json_extract_string(data_json, "request_id");
    questions.clear();
    for (const std::string& item : json_extract_object_array(data_json, "questions")) {
        QuestionComposer::QuestionInfo info = parse_question_info(item);
        const bool has_body = !info.question.empty() || !info.resource.empty();
        if (has_body && info.options.size() >= 2) {
            questions.push_back(std::move(info));
        }
    }
    return !request_id.empty() && !questions.empty();
}

std::string encode_question_answers_json(const std::vector<std::vector<std::string>>& answers) {
    std::ostringstream out;
    out << '[';
    for (std::size_t i = 0; i < answers.size(); ++i) {
        if (i > 0) {
            out << ',';
        }
        out << '[';
        for (std::size_t j = 0; j < answers[i].size(); ++j) {
            if (j > 0) {
                out << ',';
            }
            out << '"' << json_escape(answers[i][j]) << '"';
        }
        out << ']';
    }
    out << ']';
    return out.str();
}

QuestionComposer::QuestionComposer(tuinator::Style style, tuinator::Style focused_style)
    : style_(std::move(style)), focused_style_(std::move(focused_style)) {}

void QuestionComposer::set_wrap_width(int width) { wrap_width_ = clamp_width(width); }

void QuestionComposer::set_on_submit(
    std::function<void(std::string request_id, std::vector<std::vector<std::string>> answers)> callback) {
    on_submit_ = std::move(callback);
}

void QuestionComposer::set_on_reject(std::function<void(std::string request_id)> callback) {
    on_reject_ = std::move(callback);
}

void QuestionComposer::begin(std::string request_id, std::vector<QuestionInfo> questions) {
    request_id_ = std::move(request_id);
    questions_ = std::move(questions);
    answers_.assign(questions_.size(), {});
    custom_drafts_.assign(questions_.size(), {});
    multi_selected_.clear();
    current_tab_ = 0;
    selected_row_ = 0;
    scroll_ = 0;
    editing_custom_ = false;
    finish_custom_after_event_ = false;
    custom_input_.reset();
    active_ = !questions_.empty();
    rebuild_rows();
    if (is_permission_mode()) {
        selected_row_ = default_permission_selection();
    }
    mark_layout_dirty();
    mark_dirty();
}

void QuestionComposer::clear() {
    request_id_.clear();
    questions_.clear();
    answers_.clear();
    custom_drafts_.clear();
    multi_selected_.clear();
    visible_rows_.clear();
    current_tab_ = 0;
    selected_row_ = 0;
    scroll_ = 0;
    editing_custom_ = false;
    finish_custom_after_event_ = false;
    custom_input_.reset();
    active_ = false;
    mark_layout_dirty();
    mark_dirty();
}

const QuestionComposer::QuestionInfo& QuestionComposer::current_question() const {
    return questions_.at(static_cast<std::size_t>(current_tab_));
}

int QuestionComposer::option_count() const {
    if (!active_) {
        return 0;
    }
    return static_cast<int>(current_question().options.size());
}

int QuestionComposer::custom_index() const {
    if (!active_ || !current_question().custom) {
        return -1;
    }
    return option_count();
}

void QuestionComposer::rebuild_rows() {
    visible_rows_.clear();
    if (!active_) {
        return;
    }
    const QuestionInfo& q = current_question();
    for (int i = 0; i < static_cast<int>(q.options.size()); ++i) {
        visible_rows_.push_back(VisibleRow{.option_index = i, .custom = false});
    }
    if (q.custom) {
        visible_rows_.push_back(VisibleRow{.option_index = -1, .custom = true});
    }
    selected_row_ = std::clamp(selected_row_, 0, std::max(0, static_cast<int>(visible_rows_.size()) - 1));
}

int QuestionComposer::display_row_count() const { return static_cast<int>(visible_rows_.size()); }

int QuestionComposer::text_width() const {
    if (bounds_.width > 0) {
        return std::max(1, bounds_.width);
    }
    return clamp_width(wrap_width_);
}

int QuestionComposer::inner_width() const { return std::max(8, text_width() - 4); }

int QuestionComposer::card_height() const {
    if (!active_) {
        return 0;
    }
    if (is_permission_mode()) {
        const int payload_cols = std::max(8, text_width() - 6);
        const int payload_rows = std::max(1, static_cast<int>(permission_payload_lines(payload_cols).size()));
        return std::min(kMaxPromptRows, 4 + payload_rows);
    }
    // 1 top border + body lines + bottom divider + bottom row + 1 bottom border
    return std::min(kMaxPromptRows, std::max(5, static_cast<int>(body_lines().size()) + 4));
}

int QuestionComposer::content_origin() const {
    if (bounds_.height <= 0) {
        return 0;
    }
    return std::max(0, bounds_.height - card_height());
}

int QuestionComposer::painted_rows() const {
    if (bounds_.height > 0) {
        return std::min(card_height(), bounds_.height);
    }
    return card_height();
}

int QuestionComposer::custom_footer_local_y() const {
    if (!active_ || is_permission_mode()) {
        return -1;
    }
    const int rows = painted_rows();
    if (rows < 5) {
        return -1;
    }
    return content_origin() + rows - 2;
}

int QuestionComposer::custom_field_local_y() const {
    if (!active_ || !editing_custom_) {
        return -1;
    }
    return custom_footer_local_y();
}

int QuestionComposer::body_viewport() const { return std::max(0, painted_rows() - 4); }

std::vector<QuestionComposer::BodyLine> QuestionComposer::body_lines() const {
    std::vector<BodyLine> lines;
    if (!active_) {
        return lines;
    }

    const QuestionInfo& q = current_question();
    const int q_cols = std::max(8, inner_width());
    for (const std::string& part : wrap_question(q.question, q_cols)) {
        lines.push_back(BodyLine{BodyLine::Kind::Question, -1, part, {}});
    }
    if (lines.empty()) {
        lines.push_back(BodyLine{BodyLine::Kind::Question, -1, {}, {}});
    }

    lines.push_back(BodyLine{BodyLine::Kind::Divider, -1, {}, {}});

    for (int row = 0; row < display_row_count(); ++row) {
        const VisibleRow visible = row_at(row);
        if (visible.custom) {
            // Custom answer row lives pinned in the bottom dashed section.
            continue;
        }
        std::string prefix;
        if (q.multiple && visible.option_index >= 0) {
            const bool checked =
                std::find(multi_selected_.begin(), multi_selected_.end(), visible.option_index) != multi_selected_.end();
            prefix = checked ? "[x] " : "[ ] ";
        } else if (visible.option_index >= 0) {
            prefix = "[" + std::to_string(visible.option_index + 1) + "] ";
        }

        const auto& opt = q.options.at(static_cast<std::size_t>(visible.option_index));
        const ParsedOptionLabel parsed = split_recommended_label(opt.label);
        const std::string badge = parsed.recommended ? "Recommended" : std::string{};
        const int pill_inner_cols = std::max(8, text_width() - 6);
        const int prefix_cols = tuinator::text_display_width(prefix);
        const int badge_cols = badge.empty() ? 0 : tuinator::text_display_width(badge);
        const bool show_badge = !badge.empty() && pill_inner_cols > badge_cols + prefix_cols + 8;
        const int badge_reserve = show_badge ? (badge_cols + 2) : 0;
        const int label_cols = std::max(4, pill_inner_cols - prefix_cols - badge_reserve);
        const std::vector<std::string> parts = wrap_question(parsed.display, label_cols);
        const std::string pad(static_cast<std::size_t>(std::max(0, prefix_cols)), ' ');
        if (parts.empty()) {
            lines.push_back(BodyLine{BodyLine::Kind::Option, row, prefix + parsed.display,
                                     show_badge ? badge : std::string{}});
        }
        for (std::size_t part_index = 0; part_index < parts.size(); ++part_index) {
            const std::string& part = parts[part_index];
            lines.push_back(BodyLine{BodyLine::Kind::Option, row,
                                     part_index == 0 ? prefix + part : pad + part,
                                     (part_index == 0 && show_badge) ? badge : std::string{}});
        }

        if (!opt.description.empty()) {
            const int desc_cols = std::max(4, pill_inner_cols - prefix_cols);
            for (const std::string& part : wrap_question(opt.description, desc_cols)) {
                lines.push_back(BodyLine{BodyLine::Kind::Description, row, pad + part, {}});
            }
        }
    }
    return lines;
}

void QuestionComposer::clamp_scroll() {
    const int view = std::max(0, body_viewport());
    const int max_scroll = std::max(0, static_cast<int>(body_lines().size()) - view);
    scroll_ = std::clamp(scroll_, 0, max_scroll);
}

void QuestionComposer::scroll_by(int delta) {
    if (delta == 0) {
        return;
    }
    scroll_ += delta;
    clamp_scroll();
    mark_dirty();
}

void QuestionComposer::ensure_selected_visible() {
    const std::vector<BodyLine> lines = body_lines();
    int index = -1;
    for (int i = 0; i < static_cast<int>(lines.size()); ++i) {
        if (lines[static_cast<std::size_t>(i)].kind == BodyLine::Kind::Option &&
            lines[static_cast<std::size_t>(i)].option_row == selected_row_) {
            index = i;
            break;
        }
    }
    if (index < 0) {
        return;
    }
    const int view = std::max(1, body_viewport());
    if (index < scroll_) {
        scroll_ = index;
    } else if (index >= scroll_ + view) {
        scroll_ = index - view + 1;
    }
    clamp_scroll();
}

int QuestionComposer::row_at_local_y(int local_y) const {
    const int origin = content_origin();
    const int rows = painted_rows();
    const int footer_y = custom_footer_local_y();
    if (current_question().custom && footer_y >= 0 && local_y == footer_y) {
        return custom_index();
    }
    const int local = local_y - origin;
    if (local <= 0 || rows < 5 || local >= rows - 3) {
        return -1;
    }
    const int view = std::max(0, rows - 4);
    const int body_y = local - 1;
    if (body_y < 0 || body_y >= view) {
        return -1;
    }
    const std::vector<BodyLine> lines = body_lines();
    const int index = scroll_ + body_y;
    if (index < 0 || index >= static_cast<int>(lines.size())) {
        return -1;
    }
    const BodyLine& line = lines[static_cast<std::size_t>(index)];
    if (line.kind == BodyLine::Kind::Question || line.kind == BodyLine::Kind::Divider) {
        return -1;
    }
    return line.option_row;
}

QuestionComposer::VisibleRow QuestionComposer::row_at(int display_row) const {
    if (display_row < 0 || display_row >= display_row_count()) {
        return {};
    }
    return visible_rows_.at(static_cast<std::size_t>(display_row));
}

void QuestionComposer::set_selected_row(int row) {
    if (row < 0 || row >= display_row_count()) {
        return;
    }
    if (row == selected_row_) {
        return;
    }
    selected_row_ = row;
    ensure_selected_visible();
    mark_dirty();
}

void QuestionComposer::confirm_selected_row() {
    const VisibleRow selected = row_at(selected_row_);
    if (selected.custom) {
        begin_custom_edit();
        return;
    }
    if (current_question().multiple) {
        if (selected.option_index >= 0) {
            toggle_multi_selection(selected.option_index);
        }
        return;
    }
    pick_single(selected.option_index, false);
}

void QuestionComposer::toggle_multi_selection(int option_index) {
    if (option_index < 0 || option_index >= option_count()) {
        return;
    }
    const auto it = std::find(multi_selected_.begin(), multi_selected_.end(), option_index);
    if (it == multi_selected_.end()) {
        multi_selected_.push_back(option_index);
    } else {
        multi_selected_.erase(it);
    }
    mark_dirty();
}

void QuestionComposer::pick_single(int option_index, bool custom) {
    const QuestionInfo& q = current_question();
    std::vector<std::string> picked;
    if (custom) {
        if (custom_input_ != nullptr) {
            const std::string text = trim_copy(custom_input_->value());
            if (!text.empty()) {
                picked.push_back(text);
            }
        }
    } else if (option_index >= 0 && option_index < option_count()) {
        picked.push_back(q.options.at(static_cast<std::size_t>(option_index)).label);
    }
    if (picked.empty()) {
        return;
    }
    answers_.at(static_cast<std::size_t>(current_tab_)) = std::move(picked);
    advance_or_submit();
}

void QuestionComposer::advance_or_submit() {
    if (current_tab_ + 1 < static_cast<int>(questions_.size())) {
        current_tab_ += 1;
        multi_selected_.clear();
        selected_row_ = 0;
        editing_custom_ = false;
        custom_input_.reset();
        rebuild_rows();
        if (is_permission_mode()) {
            selected_row_ = default_permission_selection();
        }
        mark_layout_dirty();
        mark_dirty();
        return;
    }
    submit_all();
}

void QuestionComposer::submit_all() {
    if (!on_submit_ || request_id_.empty()) {
        clear();
        return;
    }
    const std::string request_id = request_id_;
    std::vector<std::vector<std::string>> answers = answers_;
    clear();
    on_submit_(request_id, std::move(answers));
}

void QuestionComposer::begin_custom_edit() {
    tuinator::TextInputOptions options;
    options.min_width = 16;
    options.chrome = tuinator::TextInputChrome::Framed;
    options.max_content_lines = 1;
    options.prompt = "› ";
    const std::string ph = ui_shell("question.custom_placeholder");
    options.placeholder = ph.empty() ? "Type your answer..." : ph;
    tuinator::Style field = ui_composer_input_style();
    if (!field.foreground_rgb.has_value()) {
        field.foreground_rgb = ui_text();
    }
    if (!field.background_rgb.has_value()) {
        field.background_rgb = ui_main_bg();
    }
    custom_input_ = std::make_unique<tuinator::TextInput>(options, field, field);
    custom_input_->set_on_dirty([this](tuinator::Rect) { mark_dirty(); });
    custom_input_->set_on_submit([this](const std::string&) { finish_custom_after_event_ = true; });
    const std::string draft = current_custom_draft();
    if (!draft.empty()) {
        custom_input_->set_value(draft);
    }
    custom_input_->set_focused(true);
    editing_custom_ = true;
    finish_custom_after_event_ = false;
    mark_layout_dirty();
    mark_dirty();
}

std::string QuestionComposer::current_custom_draft() const {
    if (current_tab_ < 0 || static_cast<std::size_t>(current_tab_) >= custom_drafts_.size()) {
        return {};
    }
    return custom_drafts_[static_cast<std::size_t>(current_tab_)];
}

void QuestionComposer::finish_custom_edit(bool keep) {
    if (!editing_custom_) {
        return;
    }
    if (keep) {
        if (current_question().multiple) {
            const std::string text = custom_input_ != nullptr ? trim_copy(custom_input_->value()) : std::string{};
            if (!text.empty()) {
                answers_.at(static_cast<std::size_t>(current_tab_)).push_back(text);
            }
            if (current_tab_ >= 0 && static_cast<std::size_t>(current_tab_) < custom_drafts_.size()) {
                custom_drafts_[static_cast<std::size_t>(current_tab_)].clear();
            }
            editing_custom_ = false;
            custom_input_.reset();
            mark_layout_dirty();
            mark_dirty();
            return;
        }
        pick_single(-1, true);
        return;
    }
    if (custom_input_ != nullptr && current_tab_ >= 0 &&
        static_cast<std::size_t>(current_tab_) < custom_drafts_.size()) {
        custom_drafts_[static_cast<std::size_t>(current_tab_)] = custom_input_->value();
    }
    editing_custom_ = false;
    custom_input_.reset();
    mark_layout_dirty();
    mark_dirty();
}

std::string QuestionComposer::footer_hint() const {
    if (editing_custom_) {
        const std::string hint = ui_shell("question.footer_apply");
        return hint.empty() ? "Enter: apply  ·  Esc: back" : hint;
    }
    if (current_question().multiple) {
        std::string hint = "↑↓ select  ·  Space: toggle  ·  Enter: next";
        if (questions_.size() > 1) {
            hint += "  ·  Tab: switch question";
        }
        return hint;
    }
    std::string hint = "↑↓ select  ·  Enter: confirm";
    if (questions_.size() > 1) {
        hint += "  ·  Tab: switch question";
    }
    if (current_question().custom) {
        hint += "  ·  custom answer available";
    }
    return hint;
}

tuinator::Size QuestionComposer::preferred_size() const {
    if (!active_) {
        return {0, 0};
    }
    return {clamp_width(text_width()), std::max(4, card_height())};
}

void QuestionComposer::layout(tuinator::Rect bounds) {
    bounds_ = bounds;
    clamp_scroll();
    if (editing_custom_ && custom_input_ != nullptr) {
        const int y = std::max(0, custom_field_local_y());
        const int width = std::max(1, bounds.width - 16);
        custom_input_->layout({4, y, width, 1});
    }
}

bool QuestionComposer::is_permission_mode() const {
    return active_ && !editing_custom_ && is_permission_question(current_question());
}

std::string QuestionComposer::permission_action_label() const {
    if (!active_) {
        return "ACTION";
    }
    const QuestionInfo& q = current_question();
    if (!trim_copy(q.action).empty()) {
        return normalize_permission_action(q.action);
    }
    std::string parsed_action;
    std::string parsed_resource;
    if (parse_allow_wrapper(q.question, parsed_action, parsed_resource)) {
        return normalize_permission_action(parsed_action);
    }
    return "ACTION";
}

QuestionComposer::PermissionRisk QuestionComposer::permission_risk() const {
    const std::string action = permission_action_label();
    if (action == "EXEC" || action == "DELETE") {
        return PermissionRisk::High;
    }
    if (action == "READ" || action == "SEARCH" || action == "FETCH" || action == "RECALL" ||
        action == "DECIDE" || action == "SKILL" || action == "PLAN" || action == "WAIT") {
        return PermissionRisk::Low;
    }
    return PermissionRisk::Medium;
}

std::string format_permission_age(const std::string& iso_utc) {
    if (iso_utc.size() < 19) {
        return {};
    }
    std::tm tm{};
    int y = 0, mo = 0, d = 0, hh = 0, mm = 0, ss = 0;
    if (std::sscanf(iso_utc.c_str(), "%d-%d-%dT%d:%d:%d", &y, &mo, &d, &hh, &mm, &ss) != 6) {
        return {};
    }
    tm.tm_year = y - 1900;
    tm.tm_mon = mo - 1;
    tm.tm_mday = d;
    tm.tm_hour = hh;
    tm.tm_min = mm;
    tm.tm_sec = ss;
    const std::time_t created = timegm(&tm);
    if (created <= 0) {
        return {};
    }
    const std::time_t now = std::time(nullptr);
    const long long diff = static_cast<long long>(now - created);
    if (diff < 180) {
        return {};
    }
    if (diff < 3600) {
        return "pending · " + std::to_string(diff / 60) + "m ago";
    }
    if (diff < 86400) {
        return "pending · " + std::to_string(diff / 3600) + "h ago";
    }
    return "pending · " + std::to_string(diff / 86400) + "d ago";
}

std::string QuestionComposer::permission_target_text() const {
    if (!active_) {
        return {};
    }
    const QuestionInfo& q = current_question();
    std::string raw_action = to_lower_ascii(trim_copy(q.action));
    if (raw_action.empty()) {
        std::string parsed_action;
        std::string parsed_resource;
        if (parse_allow_wrapper(q.question, parsed_action, parsed_resource)) {
            raw_action = to_lower_ascii(parsed_action);
        }
    }
    const std::string target = trim_copy(q.target);
    std::string label;
    if (raw_action == "remember_in_pack") {
        std::string pack = target;
        const std::size_t slash = pack.find('/');
        if (slash != std::string::npos) {
            pack = pack.substr(0, slash);
        }
        label = pack.empty() ? "remember_in_pack" : ("pack: " + pack);
    } else if (raw_action == "memory_remember" || raw_action == "memory_revise" || raw_action == "memory_recall") {
        label = target.empty() ? raw_action : (raw_action + " · " + target);
    } else {
        label = target;
    }

    const std::string age = format_permission_age(q.created_at);
    if (!age.empty()) {
        return label.empty() ? age : (age + " · " + label);
    }
    return label;
}

std::vector<std::string> QuestionComposer::permission_payload_lines(int max_cols) const {
    if (!active_) {
        return {};
    }
    const QuestionInfo& q = current_question();
    std::string payload = trim_copy(q.resource);
    if (payload.empty()) {
        std::string parsed_action;
        std::string parsed_resource;
        if (parse_allow_wrapper(q.question, parsed_action, parsed_resource) && !parsed_resource.empty()) {
            payload = parsed_resource;
        } else {
            payload = trim_copy(q.question);
        }
    }

    const std::string action = permission_action_label();
    if (!payload.empty()) {
        if ((action == "MESSAGE" || action == "REMEMBER") && payload.front() != '"' && payload.front() != '\'') {
            payload = "\"" + payload + "\"";
        } else if (action == "EXEC" && payload.rfind("$ ", 0) != 0) {
            payload = "$ " + payload;
        }
    }

    const int wrap_cols = std::max(8, max_cols);
    std::vector<std::string> wrapped = wrap_question(payload, wrap_cols);
    if (wrapped.empty()) {
        wrapped.emplace_back();
    }
    constexpr std::size_t kMaxPayloadLines = 3;
    if (wrapped.size() > kMaxPayloadLines) {
        std::string last = wrapped[kMaxPayloadLines - 1];
        wrapped.resize(kMaxPayloadLines);
        if (tuinator::text_display_width(last) + 3 <= wrap_cols) {
            while (!last.empty() && last.back() == ' ') {
                last.pop_back();
            }
            last += "...";
        } else {
            last = ellipsize_to_cols(last, wrap_cols);
        }
        wrapped[kMaxPayloadLines - 1] = std::move(last);
    }
    return wrapped;
}

std::vector<QuestionComposer::PermissionButton> QuestionComposer::permission_buttons(int width) const {
    std::vector<PermissionButton> buttons;
    if (!active_) {
        return buttons;
    }
    const QuestionInfo& q = current_question();
    buttons.reserve(q.options.size());

    int x = width >= 72 ? 2 : 1;
    const int gap = width >= 72 ? 2 : (width >= 60 ? 1 : 0);
    for (int i = 0; i < static_cast<int>(q.options.size()); ++i) {
        const std::string raw_label = trim_copy(q.options[static_cast<std::size_t>(i)].label);
        const std::string lower = to_lower_ascii(raw_label);
        PermissionButton btn;
        btn.option_index = i;
        if (lower == "allow") {
            btn.hotkey = 'y';
            btn.label = " [y] Allow ";
            btn.tone = PermissionButtonTone::Allow;
        } else if (lower == "allow always" || lower == "allow_always" || lower == "always") {
            btn.hotkey = 'a';
            btn.label = " [a] Always ";
            btn.tone = PermissionButtonTone::Always;
        } else if (lower == "deny") {
            btn.hotkey = 'n';
            btn.label = " [n] Deny ";
            btn.tone = PermissionButtonTone::Deny;
        } else if (lower == "deny always" || lower == "deny_always" || lower == "never") {
            btn.hotkey = 'd';
            btn.label = " [d] Never ";
            btn.tone = PermissionButtonTone::Deny;
        } else {
            btn.label = " " + raw_label + " ";
            btn.tone = PermissionButtonTone::Allow;
        }
        btn.x = x;
        btn.width = std::max(1, tuinator::text_display_width(btn.label));
        x += btn.width + gap;
        buttons.push_back(std::move(btn));
    }
    return buttons;
}

int QuestionComposer::default_permission_selection() const {
    if (!active_) {
        return 0;
    }
    const bool want_deny = permission_risk() == PermissionRisk::High;
    const QuestionInfo& q = current_question();
    for (int i = 0; i < static_cast<int>(q.options.size()); ++i) {
        const std::string lower = to_lower_ascii(trim_copy(q.options[static_cast<std::size_t>(i)].label));
        if (want_deny && lower == "deny") {
            return i;
        }
        if (!want_deny && lower == "allow") {
            return i;
        }
    }
    return 0;
}

int QuestionComposer::permission_button_at(int local_x, int local_y) const {
    if (!is_permission_mode()) {
        return -1;
    }
    const int origin = content_origin();
    const int payload_cols = std::max(8, text_width() - 6);
    const int payload_rows = std::max(1, static_cast<int>(permission_payload_lines(payload_cols).size()));
    const int bar_y = origin + 2 + payload_rows;
    if (local_y != bar_y) {
        return -1;
    }
    for (const PermissionButton& btn : permission_buttons(text_width())) {
        if (local_x >= btn.x && local_x < btn.x + btn.width) {
            return btn.option_index;
        }
    }
    return -1;
}

int QuestionComposer::permission_option_for_hotkey(char ch) const {
    const char lower = static_cast<char>(std::tolower(static_cast<unsigned char>(ch)));
    for (const PermissionButton& btn : permission_buttons(text_width())) {
        if (btn.hotkey != '\0' && btn.hotkey == lower) {
            return btn.option_index;
        }
    }
    return -1;
}

void QuestionComposer::paint_permission(tuinator::PaintContext& ctx) const {
    const tuinator::Rect rect = bounds();
    if (rect.width < 12 || rect.height < 5) {
        return;
    }

    tuinator::Style backdrop;
    backdrop.background_rgb = ui_main_bg();
    backdrop.foreground_rgb = ui_text();

    tuinator::Style card = backdrop;
    card.background_rgb = ui_main_bg();
    card.foreground_rgb = ui_text();

    tuinator::Rgb tone = ui_status_warn();
    const PermissionRisk risk = permission_risk();
    if (risk == PermissionRisk::Low) {
        tone = ui_lerp_rgb(ui_quick_action_code(), ui_secondary_text(), 0.35);
    } else if (risk == PermissionRisk::High) {
        tone = ui_danger();
    }

    tuinator::Style border = card;
    border.foreground_rgb = ui_status_warn();

    tuinator::Style title_style = border;
    title_style.foreground_rgb = tone;
    title_style.bold = true;

    tuinator::Style target_style = card;
    target_style.foreground_rgb = ui_secondary_text();

    tuinator::Style payload_style = card;
    payload_style.foreground_rgb = ui_text();

    tuinator::Style esc_hint = card;
    esc_hint.foreground_rgb = ui_secondary_text();
    esc_hint.dim = true;

    tuinator::Canvas& canvas = ctx.canvas;
    canvas.fill_rect({0, 0, rect.width, rect.height}, ' ', backdrop);

    const int payload_cols = std::max(8, rect.width - 6);
    const std::vector<std::string> payload_lines = permission_payload_lines(payload_cols);
    const int payload_rows = std::max(1, static_cast<int>(payload_lines.size()));
    const int box_h = std::min(rect.height, 4 + payload_rows);
    const int origin = std::max(0, rect.height - box_h);

    const tuinator::BorderGlyphs glyphs = tuinator::border_glyphs_for(tuinator::BorderStyle::Rounded);
    canvas.fill_rect({0, origin, rect.width, box_h}, ' ', card);
    canvas.draw_box({0, origin, rect.width, box_h}, border, glyphs);

    // Top border: ╭─ PERMISSION · <ACTION> ──────── <target> ─╮
    const std::string action_badge = "PERMISSION · " + permission_action_label();
    const std::string target_text = permission_target_text();
    const int rule_w = std::max(1, tuinator::text_display_width(glyphs.horizontal));

    int left_x = 1;
    const std::string left_lead = glyphs.horizontal + " ";
    canvas.draw_text({left_x, origin}, left_lead, border);
    left_x += tuinator::text_display_width(left_lead);

    const int max_title_cols = std::max(0, rect.width - left_x - 3);
    const std::string badge_fit = ellipsize_to_cols(action_badge, max_title_cols);
    canvas.draw_text({left_x, origin}, badge_fit, title_style);
    left_x += painted_columns(badge_fit);
    if (left_x < rect.width - 1) {
        canvas.draw_text({left_x, origin}, " ", border);
        left_x += 1;
    }

    int right_start = rect.width - 1;
    if (!target_text.empty()) {
        const std::string target_lead = " ";
        const std::string target_trail = " " + glyphs.horizontal;
        const int target_avail = rect.width - 1 - left_x - tuinator::text_display_width(target_lead) -
                                 tuinator::text_display_width(target_trail) - 2;
        if (target_avail >= 4) {
            const std::string target_fit = ellipsize_to_cols(target_text, target_avail);
            const int total_right = tuinator::text_display_width(target_lead) + painted_columns(target_fit) +
                                    tuinator::text_display_width(target_trail);
            right_start = rect.width - 1 - total_right;
            int rx = right_start;
            canvas.draw_text({rx, origin}, target_lead, border);
            rx += tuinator::text_display_width(target_lead);
            canvas.draw_text({rx, origin}, target_fit, target_style);
            rx += painted_columns(target_fit);
            canvas.draw_text({rx, origin}, target_trail, border);
        }
    }
    for (int x = left_x; x + rule_w <= right_start; x += rule_w) {
        canvas.draw_text({x, origin}, glyphs.horizontal, border);
    }

    // Upper section: payload lines (truncated to 3 lines with ellipsis)
    const int avail_payload_rows = std::max(1, box_h - 4);
    for (int i = 0; i < avail_payload_rows && i < static_cast<int>(payload_lines.size()); ++i) {
        canvas.draw_text({2, origin + 1 + i}, clip_to_cols(payload_lines[static_cast<std::size_t>(i)], rect.width - 4),
                         payload_style);
    }

    // Divider row: ├──────────────┤
    const int divider_y = origin + 1 + avail_payload_rows;
    canvas.draw_text({0, divider_y}, "├", border);
    for (int x = 1; x + rule_w <= rect.width - 1; x += rule_w) {
        canvas.draw_text({x, divider_y}, glyphs.horizontal, border);
    }
    canvas.draw_text({rect.width - 1, divider_y}, "┤", border);

    // Lower section: horizontal action bar with filled pill highlight (no arrow shift)
    const int bar_y = divider_y + 1;
    const std::vector<PermissionButton> buttons = permission_buttons(rect.width);
    int last_btn_end = 2;
    for (const PermissionButton& btn : buttons) {
        const bool selected = btn.option_index == selected_row_;
        if (btn.x >= rect.width - 1) {
            break;
        }
        const int draw_w = std::min(btn.width, rect.width - 1 - btn.x);
        const std::string text = clip_to_cols(btn.label, draw_w);
        if (selected) {
            tuinator::Rgb fill = ui_status_ok();
            if (btn.tone == PermissionButtonTone::Always) {
                fill = ui_status_warn();
            } else if (btn.tone == PermissionButtonTone::Deny) {
                fill = ui_danger();
            }
            tuinator::Style pill;
            pill.background_rgb = fill;
            pill.foreground_rgb = contrast_foreground(fill);
            pill.bold = true;
            canvas.draw_text({btn.x, bar_y}, text, pill);
        } else {
            tuinator::Style plain = card;
            plain.foreground_rgb = ui_text();
            canvas.draw_text({btn.x, bar_y}, text, plain);
        }
        last_btn_end = std::max(last_btn_end, btn.x + draw_w);
    }

    const std::string skip_text = "Esc: skip";
    const int skip_w = tuinator::text_display_width(skip_text);
    const int skip_margin = rect.width >= 72 ? 2 : 1;
    const int skip_x = rect.width - skip_margin - skip_w;
    if (skip_x >= last_btn_end + 1) {
        canvas.draw_text({skip_x, bar_y}, skip_text, esc_hint);
    }
}

bool QuestionComposer::handle_permission_event(const tuinator::Event& event) {
    if (const auto* mouse = std::get_if<tuinator::MouseEvent>(&event)) {
        if (!bounds_.contains(mouse->position)) {
            return false;
        }
        if (mouse->action != tuinator::MouseAction::Move && mouse->action != tuinator::MouseAction::Press &&
            mouse->action != tuinator::MouseAction::Click && mouse->action != tuinator::MouseAction::Release) {
            return false;
        }
        const int idx = permission_button_at(mouse->position.x - bounds_.x, mouse->position.y - bounds_.y);
        const bool choose = mouse->action == tuinator::MouseAction::Click || mouse->action == tuinator::MouseAction::Release;
        if (idx >= 0) {
            set_selected_row(idx);
            if (choose) {
                pick_single(idx, false);
            }
        }
        return true;
    }

    const auto* key = std::get_if<tuinator::KeyPress>(&event);
    if (!key) {
        return true;
    }

    if (key->key == tuinator::Key::Escape) {
        if (!on_reject_ || request_id_.empty()) {
            clear();
            return true;
        }
        const std::string request_id = request_id_;
        clear();
        on_reject_(request_id);
        return true;
    }

    const int count = option_count();
    if (key->key == tuinator::Key::Left || key->key == tuinator::Key::Up ||
        (key->key == tuinator::Key::Tab && key->shift)) {
        if (count > 0) {
            set_selected_row((selected_row_ - 1 + count) % count);
        }
        return true;
    }
    if (key->key == tuinator::Key::Right || key->key == tuinator::Key::Down || key->key == tuinator::Key::Tab) {
        if (count > 0) {
            set_selected_row((selected_row_ + 1) % count);
        }
        return true;
    }

    if (key->key == tuinator::Key::Enter) {
        pick_single(selected_row_, false);
        return true;
    }

    if (!key->ctrl && !key->alt && key->character >= 32 && key->character < 127) {
        const int hotkey_idx = permission_option_for_hotkey(static_cast<char>(key->character));
        if (hotkey_idx >= 0) {
            pick_single(hotkey_idx, false);
            return true;
        }
    }

    return true;
}

void QuestionComposer::paint(tuinator::PaintContext& ctx) const {
    if (!active_) {
        return;
    }

    if (is_permission_mode()) {
        paint_permission(ctx);
        return;
    }

    const tuinator::Rect rect = bounds();
    if (rect.width <= 0 || rect.height <= 0) {
        return;
    }

    tuinator::Style backdrop;
    backdrop.background_rgb = ui_main_bg();
    backdrop.foreground_rgb = ui_text();

    tuinator::Style card = backdrop;
    card.background_rgb = ui_main_bg();
    card.foreground_rgb = ui_text();

    tuinator::Style border = card;
    border.foreground_rgb = ui_status_warn();

    tuinator::Style title_style = border;
    title_style.foreground_rgb = ui_status_warn();
    title_style.bold = true;

    tuinator::Style counter_style = card;
    counter_style.foreground_rgb = ui_secondary_text();

    tuinator::Style hint = card;
    hint.foreground_rgb = ui_secondary_text();
    hint.dim = true;

    tuinator::Rgb pill_fill = ui_status_warn();
    tuinator::Style pill_style;
    pill_style.background_rgb = pill_fill;
    pill_style.foreground_rgb = contrast_foreground(pill_fill);
    pill_style.bold = true;

    tuinator::Canvas& canvas = ctx.canvas;
    canvas.fill_rect({0, 0, rect.width, rect.height}, ' ', backdrop);

    const int origin = content_origin();
    const int rows = painted_rows();
    if (rows < 5 || rect.width < 8) {
        return;
    }

    const tuinator::BorderGlyphs glyphs = tuinator::border_glyphs_for(tuinator::BorderStyle::Rounded);
    const int rule_w = std::max(1, tuinator::text_display_width(glyphs.horizontal));
    canvas.fill_rect({0, origin, rect.width, rows}, ' ', card);
    canvas.draw_box({0, origin, rect.width, rows}, border, glyphs);

    // Top border: ╭─ ? <header> ─────────────────── 1 / 2 ─╮
    const QuestionInfo& q = current_question();
    const std::string header_label = q.header.empty() ? std::string("Question") : q.header;
    const std::string title = "? " + header_label;

    int left_x = 1;
    const std::string left_lead = glyphs.horizontal + " ";
    canvas.draw_text({left_x, origin}, left_lead, border);
    left_x += tuinator::text_display_width(left_lead);

    int right_start = rect.width - 1;
    std::string counter_text;
    if (questions_.size() > 1) {
        counter_text = std::to_string(current_tab_ + 1) + " / " + std::to_string(questions_.size());
    }
    const std::string right_lead = " ";
    const std::string right_trail = " " + glyphs.horizontal;
    const int right_total =
        counter_text.empty()
            ? 0
            : tuinator::text_display_width(right_lead) + painted_columns(counter_text) +
                  tuinator::text_display_width(right_trail);
    const int max_title_cols = std::max(0, rect.width - left_x - 3 - (counter_text.empty() ? 0 : right_total + 1));
    const std::string title_fit = fit_header(title, max_title_cols);
    canvas.draw_text({left_x, origin}, title_fit, title_style);
    left_x += painted_columns(title_fit);
    if (left_x < rect.width - 1) {
        canvas.draw_text({left_x, origin}, " ", border);
        left_x += 1;
    }

    if (!counter_text.empty() && rect.width - 1 - right_total > left_x) {
        right_start = rect.width - 1 - right_total;
        int rx = right_start;
        canvas.draw_text({rx, origin}, right_lead, border);
        rx += tuinator::text_display_width(right_lead);
        canvas.draw_text({rx, origin}, counter_text, counter_style);
        rx += painted_columns(counter_text);
        canvas.draw_text({rx, origin}, right_trail, border);
    }
    for (int x = left_x; x + rule_w <= right_start; x += rule_w) {
        canvas.draw_text({x, origin}, glyphs.horizontal, border);
    }

    auto clip_text = [](const std::string& text, int cols) {
        if (cols <= 0) {
            return std::string{};
        }
        return text.substr(0, tuinator::text_byte_length_for_width(text, cols));
    };

    const int pill_x = 2;
    const int pill_w = std::max(1, rect.width - 4);
    const int option_text_x = rect.width >= 8 ? 3 : 2;

    const std::vector<BodyLine> lines = body_lines();
    const int view = body_viewport();
    const int max_scroll = std::max(0, static_cast<int>(lines.size()) - view);
    const int scroll = std::clamp(scroll_, 0, max_scroll);
    for (int slot = 0; slot < view; ++slot) {
        const int index = scroll + slot;
        if (index < 0 || index >= static_cast<int>(lines.size())) {
            break;
        }
        const BodyLine& line = lines[static_cast<std::size_t>(index)];
        const int y = origin + 1 + slot;
        if (line.kind == BodyLine::Kind::Divider) {
            canvas.draw_text({0, y}, "├", border);
            for (int x = 1; x + rule_w <= rect.width - 1; x += rule_w) {
                canvas.draw_text({x, y}, glyphs.horizontal, border);
            }
            canvas.draw_text({rect.width - 1, y}, "┤", border);
            continue;
        }
        if (line.kind == BodyLine::Kind::Question) {
            canvas.draw_text({2, y}, clip_text(line.text, std::max(1, rect.width - 4)), card);
            continue;
        }
        const bool selected = !editing_custom_ && line.option_row == selected_row_;
        if (selected) {
            canvas.fill_rect({pill_x, y, pill_w, 1}, ' ', pill_style);
        }
        const int badge_cols = line.badge.empty() ? 0 : tuinator::text_display_width(line.badge);
        const int badge_x = pill_x + pill_w - 1 - badge_cols;
        const int text_limit =
            line.badge.empty() ? (pill_x + pill_w - 1 - option_text_x) : std::max(1, badge_x - option_text_x - 1);
        if (line.kind == BodyLine::Kind::Description) {
            tuinator::Style desc = selected ? pill_style : counter_style;
            if (selected) {
                desc.bold = false;
            }
            canvas.draw_text({option_text_x, y}, clip_text(line.text, std::max(1, rect.width - option_text_x - 3)),
                             desc);
        } else {
            canvas.draw_text({option_text_x, y}, clip_text(line.text, std::max(1, text_limit)),
                             selected ? pill_style : card);
            if (!line.badge.empty() && badge_x > option_text_x) {
                tuinator::Style badge_style = selected ? pill_style : card;
                if (!selected) {
                    badge_style.foreground_rgb = ui_status_warn();
                }
                canvas.draw_text({badge_x, y}, line.badge, badge_style);
            }
        }
    }

    // Bottom divider row: dashed ├┄┄┄┤ when custom answer is enabled, solid ├────┤ otherwise
    const int bottom_div_y = origin + rows - 3;
    const std::string dash_glyph = q.custom ? "┄" : glyphs.horizontal;
    const int dash_w = std::max(1, tuinator::text_display_width(dash_glyph));
    canvas.draw_text({0, bottom_div_y}, "├", border);
    for (int x = 1; x + dash_w <= rect.width - 1; x += dash_w) {
        canvas.draw_text({x, bottom_div_y}, dash_glyph, border);
    }
    canvas.draw_text({rect.width - 1, bottom_div_y}, "┤", border);

    // Bottom row: custom answer prompt / inline editor + Esc: skip on right
    const int footer_y = origin + rows - 2;
    const int skip_margin = rect.width >= 72 ? 2 : 1;
    const std::string skip_text = "Esc: skip";
    const int skip_w = tuinator::text_display_width(skip_text);
    const int skip_x = rect.width - skip_margin - skip_w;

    if (q.custom && editing_custom_ && custom_input_ != nullptr) {
        tuinator::Style prompt_glyph = card;
        prompt_glyph.foreground_rgb = ui_status_warn();
        prompt_glyph.bold = true;
        canvas.draw_text({2, footer_y}, "› ", prompt_glyph);

        const std::string back_text = "Esc: back";
        const int back_w = tuinator::text_display_width(back_text);
        const int back_x = rect.width - skip_margin - back_w;
        const std::string value = custom_input_->value();
        const int text_x = 4;
        const int max_edit_end = back_x > text_x + 4 ? back_x - 1 : rect.width - 2;
        const int room = std::max(1, max_edit_end - text_x);
        tuinator::Style caret;
        caret.background_rgb = ui_status_warn();
        caret.foreground_rgb = contrast_foreground(ui_status_warn());
        if (value.empty()) {
            const std::string placeholder = custom_input_->placeholder();
            const std::string shown = clip_text(placeholder, room);
            canvas.draw_text({text_x, footer_y}, shown, hint);
            const std::string caret_glyph =
                shown.empty() ? std::string(" ") : shown.substr(0, tuinator::utf8_char_length(shown, 0));
            canvas.draw_text({text_x, footer_y}, caret_glyph, caret);
        } else {
            const std::string shown = clip_text(value, room);
            canvas.draw_text({text_x, footer_y}, shown, card);
            const std::size_t cursor = std::min(custom_input_->cursor_position(), value.size());
            const int caret_x = text_x + tuinator::text_display_width(value.substr(0, cursor));
            if (caret_x < text_x + room) {
                std::string caret_glyph = " ";
                if (cursor < value.size()) {
                    caret_glyph = value.substr(cursor, tuinator::utf8_char_length(value, cursor));
                }
                canvas.draw_text({caret_x, footer_y}, caret_glyph, caret);
            }
        }
        if (back_x > text_x + 4) {
            canvas.draw_text({back_x, footer_y}, back_text, hint);
        }
    } else if (q.custom) {
        const bool custom_selected = selected_row_ == custom_index();
        const int max_custom_end = skip_x > 6 ? skip_x - 1 : rect.width - 2;
        if (custom_selected && max_custom_end > pill_x) {
            canvas.fill_rect({pill_x, footer_y, max_custom_end - pill_x, 1}, ' ', pill_style);
        }
        const std::string draft = current_custom_draft();
        const bool has_draft = !trim_copy(draft).empty();
        const std::string prompt_text = has_draft ? ("› " + draft) : std::string("› Or type a custom answer...");
        const int custom_room = std::max(1, max_custom_end - option_text_x);
        tuinator::Style custom_style = custom_selected ? pill_style : (has_draft ? card : counter_style);
        canvas.draw_text({option_text_x, footer_y}, clip_text(prompt_text, custom_room), custom_style);
        if (skip_x > option_text_x + 4) {
            canvas.draw_text({skip_x, footer_y}, skip_text, hint);
        }
    } else {
        const std::string left_hint = q.multiple ? "↑↓ select · Space: toggle · Enter: next" : "↑↓ select · Enter: confirm";
        const int left_room = std::max(0, skip_x - option_text_x - 2);
        if (left_room > 4) {
            canvas.draw_text({option_text_x, footer_y}, clip_text(left_hint, left_room), hint);
        }
        if (skip_x > 2) {
            canvas.draw_text({skip_x, footer_y}, skip_text, hint);
        }
    }
}

tuinator::Widget* QuestionComposer::hit_test(tuinator::Point point) {
    if (!active_ || !bounds_.contains(point)) {
        return nullptr;
    }
    if (editing_custom_ && custom_input_ != nullptr) {
        if (tuinator::Widget* hit = custom_input_->hit_test(point)) {
            return hit;
        }
    }
    return this;
}

bool QuestionComposer::handle_event(const tuinator::Event& event) {
    if (!active_) {
        return false;
    }

    if (editing_custom_ && custom_input_ != nullptr) {
        if (const auto* key = std::get_if<tuinator::KeyPress>(&event)) {
            if (key->key == tuinator::Key::Escape) {
                finish_custom_edit(false);
                return true;
            }
            if (key->key == tuinator::Key::Up) {
                finish_custom_edit(false);
                if (option_count() > 0) {
                    set_selected_row(option_count() - 1);
                }
                return true;
            }
        }
        const bool handled = custom_input_->handle_event(event);
        if (finish_custom_after_event_) {
            finish_custom_after_event_ = false;
            finish_custom_edit(true);
            return true;
        }
        return handled;
    }

    if (is_permission_mode()) {
        return handle_permission_event(event);
    }

    if (const auto* mouse = std::get_if<tuinator::MouseEvent>(&event)) {
        if (!bounds_.contains(mouse->position)) {
            return false;
        }
        if (mouse->action == tuinator::MouseAction::WheelDown || mouse->action == tuinator::MouseAction::WheelUp) {
            scroll_by(mouse->action == tuinator::MouseAction::WheelDown ? 3 : -3);
            return true;
        }
        if (mouse->action != tuinator::MouseAction::Move && mouse->action != tuinator::MouseAction::Press &&
            mouse->action != tuinator::MouseAction::Click && mouse->action != tuinator::MouseAction::Release) {
            return false;
        }
        const int row = row_at_local_y(mouse->position.y - bounds_.y);
        const bool choose = mouse->action == tuinator::MouseAction::Click || mouse->action == tuinator::MouseAction::Release;
        if (row >= 0) {
            set_selected_row(row);
            if (choose) {
                confirm_selected_row();
            }
        }
        return true;
    }

    const auto* key = std::get_if<tuinator::KeyPress>(&event);
    if (!key) {
        return true;
    }

    if (key->key == tuinator::Key::Escape) {
        if (!on_reject_ || request_id_.empty()) {
            clear();
            return true;
        }
        const std::string request_id = request_id_;
        clear();
        on_reject_(request_id);
        return true;
    }

    if (key->key == tuinator::Key::Tab) {
        if (questions_.size() > 1) {
            if (key->shift) {
                current_tab_ = (current_tab_ - 1 + static_cast<int>(questions_.size())) % static_cast<int>(questions_.size());
            } else {
                current_tab_ = (current_tab_ + 1) % static_cast<int>(questions_.size());
            }
            multi_selected_.clear();
            selected_row_ = 0;
            scroll_ = 0;
            rebuild_rows();
            mark_layout_dirty();
            mark_dirty();
        }
        return true;
    }

    if (key->key == tuinator::Key::PageDown || key->key == tuinator::Key::PageUp) {
        const int page = std::max(1, body_viewport());
        scroll_by(key->key == tuinator::Key::PageDown ? page : -page);
        return true;
    }

    if (key->key == tuinator::Key::Up) {
        if (display_row_count() > 0) {
            set_selected_row((selected_row_ - 1 + display_row_count()) % display_row_count());
        }
        return true;
    }
    if (key->key == tuinator::Key::Down) {
        if (display_row_count() > 0) {
            set_selected_row((selected_row_ + 1) % display_row_count());
        }
        return true;
    }

    const VisibleRow selected = row_at(selected_row_);
    if (!key->ctrl && !key->alt && key->character >= '1' && key->character <= '9') {
        const int idx = static_cast<int>(key->character - '1');
        if (idx >= 0 && idx < option_count()) {
            if (current_question().multiple) {
                toggle_multi_selection(idx);
            } else {
                pick_single(idx, false);
            }
            return true;
        }
    }
    if (key->character == ' ' && current_question().multiple && selected.option_index >= 0) {
        toggle_multi_selection(selected.option_index);
        return true;
    }

    if (key->key == tuinator::Key::Enter) {
        if (current_question().multiple && !selected.custom) {
            std::vector<std::string> picked;
            for (const int idx : multi_selected_) {
                if (idx >= 0 && idx < option_count()) {
                    picked.push_back(current_question().options.at(static_cast<std::size_t>(idx)).label);
                }
            }
            if (picked.empty()) {
                return true;
            }
            answers_.at(static_cast<std::size_t>(current_tab_)) = std::move(picked);
            advance_or_submit();
            return true;
        }
        confirm_selected_row();
        return true;
    }

    return true;
}

QuestionComposer* active_question_in(tuinator::Widget* node) {
    if (node == nullptr) {
        return nullptr;
    }
    QuestionComposer* found = nullptr;
    node->for_each_descendant([&](tuinator::Widget* desc) {
        if (found != nullptr || desc == nullptr || desc == node) {
            return;
        }
        if (auto* question = dynamic_cast<QuestionComposer*>(desc); question != nullptr && question->is_active()) {
            found = question;
        }
    });
    return found;
}

ComposerSwitch::ComposerSwitch(std::unique_ptr<tuinator::Widget> input, std::unique_ptr<tuinator::Widget> question) {
    input_ = input.get();
    question_ = question.get();
    add_child(std::move(input));
    add_child(std::move(question));
}

void ComposerSwitch::show_input() {
    showing_question_ = false;
    mark_layout_dirty();
    mark_dirty();
}

void ComposerSwitch::show_question() {
    showing_question_ = true;
    mark_layout_dirty();
    mark_dirty();
}

tuinator::Widget* ComposerSwitch::active_child() const {
    if (showing_question_) {
        return question_;
    }
    return input_;
}

bool ComposerSwitch::has_focused_descendant() const {
    const tuinator::Widget* child = active_child();
    return child != nullptr && child->has_focused_descendant();
}

bool ComposerSwitch::wants_initial_focus() const {
    tuinator::Widget* child = active_child();
    return child != nullptr && child->wants_initial_focus();
}

tuinator::Size ComposerSwitch::preferred_size() const {
    tuinator::Widget* child = active_child();
    if (child == nullptr) {
        return {0, 0};
    }
    return child->preferred_size();
}

void ComposerSwitch::layout(tuinator::Rect bounds) {
    bounds_ = bounds;
    const tuinator::Rect hidden{bounds.x, bounds.y, 0, 0};
    if (input_ != nullptr) {
        input_->layout(showing_question_ ? hidden : bounds);
    }
    if (question_ != nullptr) {
        question_->layout(showing_question_ ? bounds : hidden);
    }
}

void ComposerSwitch::paint(tuinator::PaintContext& ctx) const {
    tuinator::Widget* child = active_child();
    if (child != nullptr) {
        child->paint(ctx);
    }
}

bool ComposerSwitch::handle_event(const tuinator::Event& event) {
    tuinator::Widget* child = active_child();
    if (child == nullptr) {
        return false;
    }
    return child->handle_event(event);
}

tuinator::Widget* ComposerSwitch::hit_test(tuinator::Point point) {
    tuinator::Widget* child = active_child();
    if (child == nullptr) {
        return nullptr;
    }
    return child->hit_test(point);
}

tuinator::Widget* ComposerSwitch::hit_test_focusable(tuinator::Point point) {
    if (!bounds_.contains(point)) {
        return nullptr;
    }
    tuinator::Widget* child = active_child();
    if (child == nullptr) {
        return nullptr;
    }
    return child->hit_test_focusable(point);
}

void ComposerSwitch::collect_focusable(std::vector<tuinator::Widget*>& out) {
    tuinator::Widget* child = active_child();
    if (child != nullptr) {
        child->collect_focusable(out);
    }
}
