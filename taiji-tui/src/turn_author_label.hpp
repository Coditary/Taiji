#pragma once

#include <string>

// The header on a turn stays the model that produced it. An empty stored label
// still follows the model selected in the composer.
inline std::string turn_author_label(const std::string& stored, const std::string& live) {
    if (!stored.empty()) {
        return stored;
    }
    return live;
}

// Prefers an explicit recorded model name so tree headers and footers always match on reload.
inline std::string turn_author_label_for_model(const std::string& stored, const std::string& recorded_model,
                                               const std::string& default_agent, const std::string& live) {
    if (!recorded_model.empty()) {
        std::string agent = default_agent.empty() ? "Taiji" : default_agent;
        const std::size_t lp = stored.find(" (");
        if (lp != std::string::npos && lp > 0) {
            agent = stored.substr(0, lp);
        } else if (!stored.empty()) {
            agent = stored;
        }
        return agent + " (" + recorded_model + ")";
    }
    return turn_author_label(stored, live);
}

// When the composer model changes, a finished turn that was drawn with the previous
// model keeps that label instead of tracking the new one.
inline void keep_finished_turn_author(std::string& stored, bool finished, const std::string& shown_before_switch) {
    if (!finished || !stored.empty() || shown_before_switch.empty()) {
        return;
    }
    stored = shown_before_switch;
}
