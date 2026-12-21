#include "persona_segments.hpp"

#include <cctype>

namespace {

std::string trim_ascii_whitespace(std::string_view text) {
    std::size_t start = 0;
    while (start < text.size() && std::isspace(static_cast<unsigned char>(text[start])) != 0) {
        ++start;
    }
    std::size_t end = text.size();
    while (end > start && std::isspace(static_cast<unsigned char>(text[end - 1])) != 0) {
        --end;
    }
    return std::string(text.substr(start, end - start));
}

bool iequals_ascii(std::string_view a, std::string_view b) {
    if (a.size() != b.size()) {
        return false;
    }
    for (std::size_t i = 0; i < a.size(); ++i) {
        if (std::tolower(static_cast<unsigned char>(a[i])) != std::tolower(static_cast<unsigned char>(b[i]))) {
            return false;
        }
    }
    return true;
}

bool is_valid_persona_tag(std::string_view tag) {
    if (tag.empty() || tag.size() > 48) {
        return false;
    }
    for (char ch : tag) {
        if (ch == '\n' || ch == '\r' || ch == '[' || ch == ']') {
            return false;
        }
    }
    return true;
}

} // namespace

bool has_persona_tags(std::string_view text) {
    return text.find("[[[") != std::string_view::npos && text.find("]]]") != std::string_view::npos;
}

std::vector<PersonaSegment> parse_persona_segments(std::string_view text) {
    if (!has_persona_tags(text)) {
        if (text.empty()) {
            return {};
        }
        return {PersonaSegment{"", std::string(text), true}};
    }

    std::vector<PersonaSegment> segments;
    std::string current_persona;
    std::string buf;

    const auto flush = [&](bool closed) {
        std::string content = trim_ascii_whitespace(buf);
        buf.clear();
        if (content.empty() && current_persona.empty()) {
            return;
        }
        if (content.empty() && !closed) {
            segments.push_back(PersonaSegment{current_persona, "", false});
            return;
        }
        if (content.empty()) {
            return;
        }
        segments.push_back(PersonaSegment{current_persona, std::move(content), closed});
    };

    std::size_t i = 0;
    while (i < text.size()) {
        const std::size_t open_idx = text.find("[[[", i);
        if (open_idx == std::string_view::npos) {
            buf.append(text.substr(i));
            break;
        }
        const std::size_t close_idx = text.find("]]]", open_idx + 3);
        if (close_idx == std::string_view::npos) {
            // Incomplete tag during streaming; hide raw "[[[" until closing "]]]".
            buf.append(text.substr(i, open_idx - i));
            break;
        }
        const std::string raw_tag = trim_ascii_whitespace(text.substr(open_idx + 3, close_idx - (open_idx + 3)));
        if (is_valid_persona_tag(raw_tag)) {
            buf.append(text.substr(i, open_idx - i));
            if (iequals_ascii(raw_tag, "END")) {
                flush(true);
                current_persona.clear();
            } else {
                flush(true);
                current_persona = raw_tag;
            }
            i = close_idx + 3;
            continue;
        }
        buf.append(text.substr(i, (close_idx + 3) - i));
        i = close_idx + 3;
    }

    flush(current_persona.empty());
    return segments;
}
