#include "ui_error.hpp"

#include <algorithm>
#include <cctype>

namespace {

std::string trim_copy(const std::string& text) {
    const auto begin = text.find_first_not_of(" \t\r\n");
    if (begin == std::string::npos) {
        return {};
    }
    const auto end = text.find_last_not_of(" \t\r\n");
    return text.substr(begin, end - begin + 1);
}

std::string to_lower_copy(const std::string& text) {
    std::string out = text;
    std::transform(out.begin(), out.end(), out.begin(),
                   [](unsigned char ch) { return static_cast<char>(std::tolower(ch)); });
    return out;
}

bool contains(const std::string& haystack, const char* needle) {
    return haystack.find(needle) != std::string::npos;
}

bool looks_raw_technical(const std::string& raw, const std::string& lower) {
    if (raw.size() > 96 || raw.find('\n') != std::string::npos) {
        return true;
    }
    return contains(lower, "rpc error") || contains(lower, "grpc") || contains(lower, "panic:") ||
           contains(lower, "http://") || contains(lower, "https://") || contains(lower, "dial tcp") ||
           contains(lower, "code =") || contains(lower, "code=") || contains(lower, "desc =") ||
           contains(lower, "status code") || contains(lower, "errno") || contains(lower, "error:");
}

} // namespace

bool is_ui_cancellation_error(const std::string& raw_error) {
    const std::string lower = to_lower_copy(trim_copy(raw_error));
    if (lower.empty()) {
        return false;
    }
    if (lower == "cancelled" || lower == "canceled" || lower == "interrupted" || lower == "stopped by user") {
        return true;
    }
    return contains(lower, "context canceled") || contains(lower, "context.canceled") ||
           contains(lower, "code = canceled") || contains(lower, "code=canceled") ||
           contains(lower, "code = cancelled") || contains(lower, "code=cancelled") ||
           contains(lower, "request canceled") || contains(lower, "request cancelled") ||
           contains(lower, "aborted by user");
}

FormattedUiError format_ui_error(const std::string& raw_error, const std::string& backend_hint) {
    const std::string raw = trim_copy(raw_error);
    const std::string hint = trim_copy(backend_hint);
    const std::string lower = to_lower_copy(raw);

    FormattedUiError out;
    if (raw.empty()) {
        out.severity = UiErrorSeverity::Error;
        out.icon = "⚠";
        out.summary = "Generation failed";
        return out;
    }

    if (is_ui_cancellation_error(raw)) {
        out.severity = UiErrorSeverity::Info;
        out.is_cancellation = true;
        out.icon = "⊘";
        out.summary = "Stopped by user";
        return out;
    }

    out.raw_detail = raw;
    out.icon = "⚠";

    if (contains(lower, "deadline exceeded") || contains(lower, "deadlineexceeded") ||
        contains(lower, "timed out") || contains(lower, "timeout")) {
        out.severity = UiErrorSeverity::Warning;
        out.summary = hint.empty() ? "Request timed out" : ("Connection to " + hint + " timed out");
        return out;
    }

    if (contains(lower, "unavailable") || contains(lower, "connection refused") ||
        contains(lower, "econnrefused") || contains(lower, "no such host") ||
        contains(lower, "network is unreachable") || contains(lower, "broken pipe") ||
        contains(lower, "connection reset") || contains(lower, "failed to connect") ||
        contains(lower, "unexpected eof") || lower == "eof") {
        out.severity = UiErrorSeverity::Warning;
        out.summary = hint.empty() ? "Backend unreachable (check if server is running)"
                                   : ("Backend unreachable (check if " + hint + " is running)");
        return out;
    }

    if (contains(lower, "401") || contains(lower, "403") || contains(lower, "unauthorized") ||
        contains(lower, "invalid api key") || contains(lower, "authentication")) {
        out.severity = UiErrorSeverity::Error;
        out.summary = "Authentication failed (check API key)";
        return out;
    }

    if (contains(lower, "429") || contains(lower, "rate limit") || contains(lower, "quota") ||
        contains(lower, "too many requests")) {
        out.severity = UiErrorSeverity::Warning;
        out.summary = "Rate limit exceeded — try again shortly";
        return out;
    }

    if (contains(lower, "out of memory") || contains(lower, "oom") || contains(lower, "model crashed") ||
        contains(lower, "cuda error") || contains(lower, "exit status")) {
        out.severity = UiErrorSeverity::Error;
        out.summary = hint.empty() ? "Model backend crashed or ran out of memory"
                                   : (hint + " crashed or ran out of memory");
        return out;
    }

    out.severity = UiErrorSeverity::Error;
    if (looks_raw_technical(raw, lower)) {
        out.summary = "Generation failed";
    } else {
        out.summary = raw;
        out.raw_detail.clear();
    }
    return out;
}

std::string format_ui_error_inline(const std::string& raw_error, const std::string& backend_hint) {
    const std::string raw = trim_copy(raw_error);
    if (raw.empty()) {
        return {};
    }
    const FormattedUiError fe = format_ui_error(raw, backend_hint);
    if (fe.icon.empty()) {
        return fe.summary;
    }
    return fe.icon + " " + fe.summary;
}
