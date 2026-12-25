#pragma once

#include <cctype>
#include <cstdint>
#include <string>
#include <vector>

namespace chat_json {

inline std::size_t skip_ws(const std::string& s, std::size_t i) {
    while (i < s.size() && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r')) {
        ++i;
    }
    return i;
}

inline std::size_t skip_string(const std::string& s, std::size_t i) {
    if (i >= s.size() || s[i] != '"') {
        return i;
    }
    ++i;
    while (i < s.size()) {
        if (s[i] == '\\' && i + 1 < s.size()) {
            i += 2;
            continue;
        }
        if (s[i] == '"') {
            return i + 1;
        }
        ++i;
    }
    return s.size();
}

inline std::size_t skip_value(const std::string& s, std::size_t i) {
    i = skip_ws(s, i);
    if (i >= s.size()) {
        return i;
    }
    if (s[i] == '"') {
        return skip_string(s, i);
    }
    if (s[i] == '{' || s[i] == '[') {
        const char open = s[i];
        const char close = open == '{' ? '}' : ']';
        int depth = 0;
        while (i < s.size()) {
            if (s[i] == '"') {
                i = skip_string(s, i);
                continue;
            }
            if (s[i] == open) {
                ++depth;
            } else if (s[i] == close) {
                --depth;
                if (depth == 0) {
                    return i + 1;
                }
            }
            ++i;
        }
        return s.size();
    }
    while (i < s.size() && s[i] != ',' && s[i] != '}' && s[i] != ']' && s[i] != ' ' &&
           s[i] != '\t' && s[i] != '\n' && s[i] != '\r') {
        ++i;
    }
    return i;
}

inline std::string unescape_string_contents(const std::string& raw) {
    std::string out;
    out.reserve(raw.size());
    for (std::size_t i = 0; i < raw.size(); ++i) {
        if (raw[i] != '\\' || i + 1 >= raw.size()) {
            out.push_back(raw[i]);
            continue;
        }
        const char next = raw[++i];
        switch (next) {
        case '"': out.push_back('"'); break;
        case '\\': out.push_back('\\'); break;
        case '/': out.push_back('/'); break;
        case 'b': out.push_back('\b'); break;
        case 'f': out.push_back('\f'); break;
        case 'n': out.push_back('\n'); break;
        case 'r': out.push_back('\r'); break;
        case 't': out.push_back('\t'); break;
        case 'u': {
            if (i + 4 < raw.size()) {
                uint32_t cp = 0;
                bool ok = true;
                for (int k = 1; k <= 4; ++k) {
                    const char h = raw[i + k];
                    cp <<= 4;
                    if (h >= '0' && h <= '9') {
                        cp |= static_cast<uint32_t>(h - '0');
                    } else if (h >= 'a' && h <= 'f') {
                        cp |= static_cast<uint32_t>(10 + (h - 'a'));
                    } else if (h >= 'A' && h <= 'F') {
                        cp |= static_cast<uint32_t>(10 + (h - 'A'));
                    } else {
                        ok = false;
                        break;
                    }
                }
                if (ok) {
                    i += 4;
                    if (cp < 0x80) {
                        out.push_back(static_cast<char>(cp));
                    } else if (cp < 0x800) {
                        out.push_back(static_cast<char>(0xC0 | (cp >> 6)));
                        out.push_back(static_cast<char>(0x80 | (cp & 0x3F)));
                    } else {
                        out.push_back(static_cast<char>(0xE0 | (cp >> 12)));
                        out.push_back(static_cast<char>(0x80 | ((cp >> 6) & 0x3F)));
                        out.push_back(static_cast<char>(0x80 | (cp & 0x3F)));
                    }
                    break;
                }
            }
            out.push_back('u');
            break;
        }
        default: out.push_back(next); break;
        }
    }
    return out;
}

// Splits a JSON array of objects `[ {...}, {...} ]` while properly skipping strings and escapes.
inline std::vector<std::string> split_top_level_objects(const std::string& array_json) {
    std::vector<std::string> out;
    std::size_t i = skip_ws(array_json, 0);
    if (i >= array_json.size() || array_json[i] != '[') {
        return out;
    }
    ++i;
    while (i < array_json.size()) {
        i = skip_ws(array_json, i);
        if (i >= array_json.size() || array_json[i] == ']') {
            break;
        }
        if (array_json[i] == ',') {
            ++i;
            continue;
        }
        if (array_json[i] != '{') {
            i = skip_value(array_json, i);
            continue;
        }
        const std::size_t start = i;
        const std::size_t end = skip_value(array_json, i);
        if (end <= start) {
            break;
        }
        out.push_back(array_json.substr(start, end - start));
        i = end;
    }
    return out;
}

// Extracts the raw JSON token for a direct (depth-1) key of obj_json.
inline std::string extract_top_level_value(const std::string& obj_json, const std::string& key) {
    std::size_t i = skip_ws(obj_json, 0);
    if (i >= obj_json.size() || obj_json[i] != '{') {
        return "";
    }
    ++i;
    while (i < obj_json.size()) {
        i = skip_ws(obj_json, i);
        if (i >= obj_json.size() || obj_json[i] == '}') {
            break;
        }
        if (obj_json[i] == ',') {
            ++i;
            continue;
        }
        if (obj_json[i] != '"') {
            break;
        }
        const std::size_t key_start = i + 1;
        const std::size_t key_end = skip_string(obj_json, i);
        if (key_end <= key_start) {
            break;
        }
        const std::string current_key =
            unescape_string_contents(obj_json.substr(key_start, key_end - key_start - 1));
        i = skip_ws(obj_json, key_end);
        if (i >= obj_json.size() || obj_json[i] != ':') {
            break;
        }
        const std::size_t val_start = skip_ws(obj_json, i + 1);
        const std::size_t val_end = skip_value(obj_json, val_start);
        if (current_key == key) {
            return obj_json.substr(val_start, val_end - val_start);
        }
        i = val_end;
    }
    return "";
}

inline std::string extract_top_level_string(const std::string& obj_json, const std::string& key) {
    const std::string raw = extract_top_level_value(obj_json, key);
    if (raw.size() < 2 || raw.front() != '"' || raw.back() != '"') {
        return "";
    }
    return unescape_string_contents(raw.substr(1, raw.size() - 2));
}

inline int64_t extract_top_level_int(const std::string& obj_json, const std::string& key, int64_t fallback = 0) {
    const std::string raw = extract_top_level_value(obj_json, key);
    if (raw.empty()) {
        return fallback;
    }
    try {
        return std::stoll(raw);
    } catch (...) {
        return fallback;
    }
}

inline double extract_top_level_double(const std::string& obj_json, const std::string& key, double fallback = 0.0) {
    const std::string raw = extract_top_level_value(obj_json, key);
    if (raw.empty()) {
        return fallback;
    }
    try {
        return std::stod(raw);
    } catch (...) {
        return fallback;
    }
}

inline bool extract_top_level_bool(const std::string& obj_json, const std::string& key) {
    return extract_top_level_value(obj_json, key) == "true";
}

} // namespace chat_json
