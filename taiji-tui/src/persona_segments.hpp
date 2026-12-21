#pragma once

#include <string>
#include <string_view>
#include <vector>

struct PersonaSegment {
    std::string persona;
    std::string content;
    bool closed = true;
};

/// Returns true if text contains any [[[NAME]]] or [[[END]]] marker.
bool has_persona_tags(std::string_view text);

/// Splits an assistant reply on [[[PERSONA]]] ... [[[END]]] tags.
/// Text outside persona tags has persona == "".
/// While streaming an unclosed tag, closed == false.
std::vector<PersonaSegment> parse_persona_segments(std::string_view text);
