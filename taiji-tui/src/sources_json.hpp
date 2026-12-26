#pragma once

#include "chat_json.hpp"

#include <cstdio>
#include <cstdlib>
#include <string>
#include <vector>

namespace taiji::sources_ui {

struct SourceItem {
    std::string id;
    std::string title;
    std::string file_path;
    std::string origin_path;
    std::string mime_type;
    std::string kind = "txt";   // md, txt, pdf, code, json, csv
    std::string mode = "idx";   // pin | idx | off
    int token_estimate = 0;
    int line_count = 0;
    std::string status = "ready"; // ready | error
    std::string error_msg;
    std::string scope;        // "global" | "project"
    std::string global_mode;  // default global mode when overridden in a project
    bool overridden = false;

    bool is_active() const { return mode != "off" && status == "ready"; }
    bool is_error() const { return status == "error"; }
};

struct PackNodeItem {
    std::string name;
    std::string rel_path;
    std::string abs_path;
    std::string injection = "keyword"; // always | keyword | semantic | manual
    int char_count = 0;
    int token_estimate = 0;
    std::string description;
    std::vector<std::string> keywords;
    bool read_only = false;
};

struct GlobalPackItem {
    std::string name;
    std::string dir;
    int node_count = 0;
    bool enabled = true;
    bool read_only = false;
    std::vector<PackNodeItem> nodes;
};

struct TextPreviewPayload {
    std::string title;
    std::string abs_path;
    std::string meta;
    int line_count = 0;
    bool truncated = false;
    bool read_only = false;
    bool extracted = false;
    std::string content;
};

struct SourcesSnapshot {
    std::string scope;
    bool is_notebook = false;
    std::vector<SourceItem> sources;
    std::vector<SourceItem> global_sources;
    int pinned_chars = 0;
    int max_pinned_chars = 12000;
    std::vector<GlobalPackItem> project_packs;
    std::vector<GlobalPackItem> global_packs;
    bool global_packs_opt_in_explicit = false;
    std::string global_packs_dir;
    std::string global_sources_dir;
};

inline std::vector<std::string> parse_json_string_array(const std::string& arr_json) {
    std::vector<std::string> out;
    std::size_t i = 0;
    while (i < arr_json.size()) {
        while (i < arr_json.size() && arr_json[i] != '"') {
            ++i;
        }
        if (i >= arr_json.size()) {
            break;
        }
        ++i; // skip opening quote
        std::string cur;
        while (i < arr_json.size()) {
            char c = arr_json[i++];
            if (c == '\\' && i < arr_json.size()) {
                char esc = arr_json[i++];
                switch (esc) {
                    case '"': cur.push_back('"'); break;
                    case '\\': cur.push_back('\\'); break;
                    case 'n': cur.push_back('\n'); break;
                    case 'r': cur.push_back('\r'); break;
                    case 't': cur.push_back('\t'); break;
                    default: cur.push_back(esc); break;
                }
            } else if (c == '"') {
                break;
            } else {
                cur.push_back(c);
            }
        }
        if (!cur.empty()) {
            out.push_back(std::move(cur));
        }
    }
    return out;
}

inline PackNodeItem parse_pack_node_json(const std::string& obj) {
    PackNodeItem n;
    n.name = chat_json::extract_top_level_string(obj, "name");
    n.rel_path = chat_json::extract_top_level_string(obj, "rel_path");
    n.abs_path = chat_json::extract_top_level_string(obj, "abs_path");
    const std::string inj = chat_json::extract_top_level_string(obj, "injection");
    if (!inj.empty()) {
        n.injection = inj;
    }
    n.char_count = static_cast<int>(chat_json::extract_top_level_int(obj, "char_count", 0));
    n.token_estimate = static_cast<int>(chat_json::extract_top_level_int(obj, "token_estimate", 0));
    n.description = chat_json::extract_top_level_string(obj, "description");
    n.keywords = parse_json_string_array(chat_json::extract_top_level_value(obj, "keywords"));
    n.read_only = chat_json::extract_top_level_bool(obj, "read_only");
    if (n.name.empty()) {
        n.name = n.rel_path;
    }
    return n;
}

inline GlobalPackItem parse_pack_item_json(const std::string& obj) {
    GlobalPackItem gp;
    gp.name = chat_json::extract_top_level_string(obj, "name");
    gp.dir = chat_json::extract_top_level_string(obj, "dir");
    gp.node_count = static_cast<int>(chat_json::extract_top_level_int(obj, "node_count", 0));
    gp.enabled = chat_json::extract_top_level_bool(obj, "enabled");
    gp.read_only = chat_json::extract_top_level_bool(obj, "read_only");
    const std::string nodes_arr = chat_json::extract_top_level_value(obj, "nodes");
    for (const std::string& nobj : chat_json::split_top_level_objects(nodes_arr)) {
        PackNodeItem n = parse_pack_node_json(nobj);
        if (!n.name.empty() || !n.rel_path.empty()) {
            gp.nodes.push_back(std::move(n));
        }
    }
    if (gp.node_count == 0 && !gp.nodes.empty()) {
        gp.node_count = static_cast<int>(gp.nodes.size());
    }
    return gp;
}

inline TextPreviewPayload parse_text_preview_json(const std::string& json) {
    TextPreviewPayload p;
    if (json.empty()) {
        return p;
    }
    p.title = chat_json::extract_top_level_string(json, "title");
    p.abs_path = chat_json::extract_top_level_string(json, "abs_path");
    p.meta = chat_json::extract_top_level_string(json, "meta");
    p.line_count = static_cast<int>(chat_json::extract_top_level_int(json, "line_count", 0));
    p.truncated = chat_json::extract_top_level_bool(json, "truncated");
    p.read_only = chat_json::extract_top_level_bool(json, "read_only");
    p.extracted = chat_json::extract_top_level_bool(json, "extracted");
    p.content = chat_json::extract_top_level_string(json, "content");
    return p;
}

inline SourceItem parse_source_item_json(const std::string& obj) {
    SourceItem item;
    item.id = chat_json::extract_top_level_string(obj, "id");
    item.title = chat_json::extract_top_level_string(obj, "title");
    item.file_path = chat_json::extract_top_level_string(obj, "file_path");
    item.origin_path = chat_json::extract_top_level_string(obj, "origin_path");
    item.mime_type = chat_json::extract_top_level_string(obj, "mime_type");
    const std::string k = chat_json::extract_top_level_string(obj, "kind");
    if (!k.empty()) {
        item.kind = k;
    }
    const std::string m = chat_json::extract_top_level_string(obj, "mode");
    if (!m.empty()) {
        item.mode = m;
    }
    item.token_estimate = static_cast<int>(chat_json::extract_top_level_int(obj, "token_estimate", 0));
    item.line_count = static_cast<int>(chat_json::extract_top_level_int(obj, "line_count", 0));
    const std::string st = chat_json::extract_top_level_string(obj, "status");
    if (!st.empty()) {
        item.status = st;
    }
    item.error_msg = chat_json::extract_top_level_string(obj, "error_msg");
    item.scope = chat_json::extract_top_level_string(obj, "scope");
    item.global_mode = chat_json::extract_top_level_string(obj, "global_mode");
    item.overridden = chat_json::extract_top_level_bool(obj, "overridden");
    if (item.title.empty()) {
        item.title = item.id.empty() ? item.file_path : item.id;
    }
    return item;
}

inline SourcesSnapshot parse_sources_list_json(const std::string& json) {
    SourcesSnapshot snap;
    if (json.empty()) {
        return snap;
    }
    snap.scope = chat_json::extract_top_level_string(json, "scope");
    snap.is_notebook = chat_json::extract_top_level_bool(json, "is_notebook");
    snap.pinned_chars = static_cast<int>(chat_json::extract_top_level_int(json, "pinned_chars", 0));
    snap.max_pinned_chars = static_cast<int>(chat_json::extract_top_level_int(json, "max_pinned_chars", 12000));
    if (snap.max_pinned_chars <= 0) {
        snap.max_pinned_chars = 12000;
    }
    snap.global_packs_opt_in_explicit = chat_json::extract_top_level_bool(json, "global_packs_opt_in_explicit");
    snap.global_packs_dir = chat_json::extract_top_level_string(json, "global_packs_dir");
    snap.global_sources_dir = chat_json::extract_top_level_string(json, "global_sources_dir");

    const std::string sources_arr = chat_json::extract_top_level_value(json, "sources");
    for (const std::string& obj : chat_json::split_top_level_objects(sources_arr)) {
        SourceItem item = parse_source_item_json(obj);
        if (!item.id.empty() || !item.title.empty()) {
            snap.sources.push_back(std::move(item));
        }
    }

    const std::string global_sources_arr = chat_json::extract_top_level_value(json, "global_sources");
    for (const std::string& obj : chat_json::split_top_level_objects(global_sources_arr)) {
        SourceItem item = parse_source_item_json(obj);
        if (item.scope.empty()) {
            item.scope = "global";
        }
        if (!item.id.empty() || !item.title.empty()) {
            snap.global_sources.push_back(std::move(item));
        }
    }

    const std::string proj_packs_arr = chat_json::extract_top_level_value(json, "project_packs");
    for (const std::string& obj : chat_json::split_top_level_objects(proj_packs_arr)) {
        GlobalPackItem pp = parse_pack_item_json(obj);
        if (!pp.name.empty()) {
            snap.project_packs.push_back(std::move(pp));
        }
    }

    const std::string packs_arr = chat_json::extract_top_level_value(json, "global_packs");
    for (const std::string& obj : chat_json::split_top_level_objects(packs_arr)) {
        GlobalPackItem gp = parse_pack_item_json(obj);
        if (!gp.name.empty()) {
            snap.global_packs.push_back(std::move(gp));
        }
    }
    return snap;
}

inline std::string json_escape(const std::string& in) {
    std::string out;
    out.reserve(in.size() + 2);
    for (char c : in) {
        switch (c) {
            case '"': out += "\\\""; break;
            case '\\': out += "\\\\"; break;
            case '\n': out += "\\n"; break;
            case '\r': out += "\\r"; break;
            case '\t': out += "\\t"; break;
            default: out.push_back(c); break;
        }
    }
    return out;
}

inline std::string build_global_packs_json(const std::vector<GlobalPackItem>& packs) {
    std::string out = "[";
    bool first = true;
    for (const auto& gp : packs) {
        if (!gp.enabled || gp.name.empty()) {
            continue;
        }
        if (!first) {
            out += ",";
        }
        first = false;
        out += "\"" + json_escape(gp.name) + "\"";
    }
    out += "]";
    return out;
}

inline std::string format_compact_count(int n) {
    if (n < 0) {
        n = 0;
    }
    if (n < 1000) {
        return std::to_string(n);
    }
    char buf[32];
    std::snprintf(buf, sizeof(buf), "%.1fk", static_cast<double>(n) / 1000.0);
    return std::string(buf);
}

inline std::string format_pinned_budget(int pinned_chars, int max_pinned_chars) {
    if (max_pinned_chars <= 0) {
        max_pinned_chars = 12000;
    }
    return format_compact_count(pinned_chars) + " / " + format_compact_count(max_pinned_chars) + " chars";
}

inline std::string injection_short_badge(const std::string& injection) {
    if (injection == "always") {
        return "always";
    }
    if (injection == "semantic") {
        return "sem";
    }
    if (injection == "manual") {
        return "man";
    }
    return "kw";
}

inline std::string format_node_size(int token_estimate, int char_count) {
    if (token_estimate > 0) {
        return "~" + format_compact_count(token_estimate) + " tok";
    }
    return format_compact_count(char_count) + " chars";
}

inline std::string source_mode_badge(const SourceItem& src) {
    if (src.is_error()) {
        return "!";
    }
    if (src.mode == "pin") {
        return "PIN";
    }
    return "IDX";
}

inline std::string source_mode_badge_kind(const SourceItem& src) {
    if (src.is_error()) {
        return "deny";
    }
    if (src.mode == "off") {
        return "dim";
    }
    if (src.mode == "pin") {
        return "ro";
    }
    return "rw";
}

inline std::string abbreviate_home_path(const std::string& path) {
    if (const char* home = std::getenv("HOME"); home != nullptr && *home != '\0') {
        const std::string h(home);
        if (path == h) {
            return "~";
        }
        if (path.size() > h.size() && path.compare(0, h.size(), h) == 0 && path[h.size()] == '/') {
            return "~" + path.substr(h.size());
        }
    }
    return path;
}

} // namespace taiji::sources_ui
