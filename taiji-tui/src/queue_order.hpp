#pragma once

#include <cstddef>
#include <deque>
#include <optional>
#include <vector>

/// Moves `turn_index` to right after the last non-queued turn so the visible
/// chat order always matches actual execution order (e.g. 5, 9, 1 instead of 1, 5, 9).
/// Updates every queued index in `job_queue` and `editing_queue_turn` in place.
/// Returns the new index of the moved turn and sets `*moved = true` if anything shifted.
template <typename Turn, typename IsQueuedFn>
std::size_t move_queued_turn_to_history_tail(std::vector<Turn>& turns,
                                             std::deque<std::size_t>& job_queue,
                                             std::optional<std::size_t>& editing_queue_turn,
                                             std::size_t turn_index,
                                             IsQueuedFn is_queued,
                                             bool* moved = nullptr) {
    if (moved != nullptr) {
        *moved = false;
    }
    if (turn_index >= turns.size()) {
        return turn_index;
    }

    std::size_t target = 0;
    for (std::size_t i = 0; i < turns.size(); ++i) {
        if (!is_queued(turns[i])) {
            target = i + 1;
        }
    }

    if (turn_index <= target) {
        return turn_index;
    }

    Turn item = std::move(turns[turn_index]);
    turns.erase(turns.begin() + static_cast<std::ptrdiff_t>(turn_index));
    turns.insert(turns.begin() + static_cast<std::ptrdiff_t>(target), std::move(item));

    for (std::size_t& idx : job_queue) {
        if (idx >= target && idx < turn_index) {
            ++idx;
        }
    }
    if (editing_queue_turn.has_value()) {
        if (*editing_queue_turn == turn_index) {
            *editing_queue_turn = target;
        } else if (*editing_queue_turn >= target && *editing_queue_turn < turn_index) {
            ++(*editing_queue_turn);
        }
    }

    if (moved != nullptr) {
        *moved = true;
    }
    return target;
}

/// Removes a turn that never ran (e.g. deleted from the queue) and decrements
/// any higher indices in `job_queue` and `editing_queue_turn`.
template <typename Turn>
bool erase_turn_and_shift_indices(std::vector<Turn>& turns,
                                  std::deque<std::size_t>& job_queue,
                                  std::optional<std::size_t>& editing_queue_turn,
                                  std::size_t turn_index) {
    if (turn_index >= turns.size()) {
        return false;
    }
    turns.erase(turns.begin() + static_cast<std::ptrdiff_t>(turn_index));
    for (std::size_t& idx : job_queue) {
        if (idx > turn_index) {
            --idx;
        }
    }
    if (editing_queue_turn.has_value()) {
        if (*editing_queue_turn == turn_index) {
            editing_queue_turn.reset();
        } else if (*editing_queue_turn > turn_index) {
            --(*editing_queue_turn);
        }
    }
    return true;
}
