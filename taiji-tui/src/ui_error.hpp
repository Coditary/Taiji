#pragma once

#include <string>

enum class UiErrorSeverity {
    Info,
    Warning,
    Error,
};

struct FormattedUiError {
    UiErrorSeverity severity = UiErrorSeverity::Error;
    bool is_cancellation = false;
    std::string icon;       // "⊘" for Info/cancel, "⚠" for Warning/Error
    std::string summary;    // Clean human-readable line (no raw gRPC/HTTP/Go errors)
    std::string raw_detail; // Technical error string for expandable details only
};

bool is_ui_cancellation_error(const std::string& raw_error);

FormattedUiError format_ui_error(const std::string& raw_error, const std::string& backend_hint = "");

std::string format_ui_error_inline(const std::string& raw_error, const std::string& backend_hint = "");
