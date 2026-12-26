#pragma once

#include "chat_json.hpp"

#include <cstdio>
#include <cstdlib>
#include <string>
#include <vector>

namespace taiji::artifacts_ui {

struct ArtifactItem {
    std::string id;
    std::string kind;      // image | audio | video | document | code | svg | html
    std::string title;
    std::string file_path;
    std::string abs_path;
    std::string mime_type;
    int version = 1;
    std::string parent_id;
    std::string chat_id;
    std::string prompt;
    std::string model;
    long long size_bytes = 0;
    std::string created_at;

    bool is_binary_media() const {
        return kind == "image" || kind == "audio" || kind == "video";
    }
    bool is_text() const { return !is_binary_media(); }
};

struct ArtifactsSnapshot {
    std::string dir;
    std::vector<ArtifactItem> artifacts;
};

inline std::string artifact_kind_badge(const std::string& kind) {
    if (kind == "image") return "IMG";
    if (kind == "audio") return "AUD";
    if (kind == "video") return "VID";
    if (kind == "document") return "DOC";
    if (kind == "code") return "COD";
    if (kind == "svg") return "SVG";
    if (kind == "html") return "HTM";
    return "ART";
}

inline std::string artifact_badge_kind(const std::string& kind) {
    if (kind == "image") return "running";
    if (kind == "audio" || kind == "video") return "sh";
    if (kind == "document") return "ro";
    if (kind == "code") return "rw";
    if (kind == "svg" || kind == "html") return "ok";
    return "dim";
}

inline std::string format_bytes_compact(long long bytes) {
    if (bytes < 0) {
        bytes = 0;
    }
    if (bytes >= 1024LL * 1024LL) {
        char buf[32];
        std::snprintf(buf, sizeof(buf), "%.1fM B", static_cast<double>(bytes) / (1024.0 * 1024.0));
        return buf;
    }
    if (bytes >= 1024LL) {
        char buf[32];
        std::snprintf(buf, sizeof(buf), "%.1fk B", static_cast<double>(bytes) / 1024.0);
        return buf;
    }
    return std::to_string(bytes) + " B";
}

inline ArtifactsSnapshot parse_artifacts_list_json(const std::string& json) {
    ArtifactsSnapshot out;
    if (json.empty()) {
        return out;
    }
    out.dir = chat_json::extract_top_level_string(json, "dir");

    const std::string arr = chat_json::extract_top_level_value(json, "artifacts");
    for (const std::string& obj : chat_json::split_top_level_objects(arr)) {
        ArtifactItem item;
        item.id = chat_json::extract_top_level_string(obj, "id");
        if (item.id.empty()) {
            continue;
        }
        item.kind = chat_json::extract_top_level_string(obj, "kind");
        item.title = chat_json::extract_top_level_string(obj, "title");
        item.file_path = chat_json::extract_top_level_string(obj, "file_path");
        item.abs_path = chat_json::extract_top_level_string(obj, "abs_path");
        item.mime_type = chat_json::extract_top_level_string(obj, "mime_type");
        item.version = static_cast<int>(chat_json::extract_top_level_int(obj, "version", 1));
        if (item.version <= 0) {
            item.version = 1;
        }
        item.parent_id = chat_json::extract_top_level_string(obj, "parent_id");
        item.chat_id = chat_json::extract_top_level_string(obj, "chat_id");
        item.prompt = chat_json::extract_top_level_string(obj, "prompt");
        item.model = chat_json::extract_top_level_string(obj, "model");
        item.size_bytes = chat_json::extract_top_level_int(obj, "size_bytes", 0);
        item.created_at = chat_json::extract_top_level_string(obj, "created_at");
        out.artifacts.push_back(std::move(item));
    }
    return out;
}

} // namespace taiji::artifacts_ui
