#include "composer_thinking_picker.hpp"

#include "ui_locale.hpp"

ComposerThinkingPicker::ComposerThinkingPicker(tuinator::Theme theme) : picker_(std::move(theme)) {
    picker_.set_panel_max_width(0);
    picker_.set_on_commit([this](const std::string& id) {
        if (on_commit_) {
            on_commit_(id);
        }
    });
    sync_view();
}

void ComposerThinkingPicker::set_on_commit(std::function<void(const std::string& id)> handler) {
    on_commit_ = std::move(handler);
}

void ComposerThinkingPicker::sync_view() {
    ComposerFuzzyPickerView view;
    const std::string picker_title = ui_tr("common", "thinking_picker.title");
    view.title = picker_title.empty() ? "Thinking" : picker_title;
    const std::string no_matches = ui_tr("common", "thinking_picker.no_matches");
    view.no_matches_text = no_matches.empty() ? "(no thinking levels)" : no_matches;
    view.format_row_label = [](const ComposerFuzzyPickerItem& item) {
        if (!item.label.empty()) {
            return item.label;
        }
        return item.line;
    };
    picker_.set_view(std::move(view));
}

void ComposerThinkingPicker::open(std::vector<ComposerFuzzyPickerItem> items, const std::string& active_level) {
    sync_view();
    picker_.set_items(std::move(items));
    picker_.open();
    picker_.set_filter("");
    picker_.set_initial_selection_id(active_level);
}

void ComposerThinkingPicker::close() {
    picker_.close();
}

void ComposerThinkingPicker::set_filter(const std::string& query) {
    picker_.set_filter(query);
}

const std::string& ComposerThinkingPicker::selected_id() const {
    return picker_.selected_id();
}

std::string ComposerThinkingPicker::selected_label() const {
    return picker_.selected_label();
}

tuinator::Size ComposerThinkingPicker::preferred_size(int width, int max_rows) const {
    return picker_.preferred_size(width, max_rows);
}

void ComposerThinkingPicker::layout(tuinator::Rect bounds) {
    picker_.layout(bounds);
}

void ComposerThinkingPicker::paint(tuinator::PaintContext& ctx) const {
    picker_.paint(ctx);
}

bool ComposerThinkingPicker::move_selection(int delta) {
    return picker_.move_selection(delta);
}

bool ComposerThinkingPicker::move_page(int rows) {
    return picker_.move_page(rows);
}

bool ComposerThinkingPicker::jump_selection(bool to_end) {
    return picker_.jump_selection(to_end);
}

bool ComposerThinkingPicker::select_visible_row(int visible_index) {
    return picker_.select_visible_row(visible_index);
}

bool ComposerThinkingPicker::hit_test_row(tuinator::Point local, int& visible_index) const {
    return picker_.hit_test_row(local, visible_index);
}

void ComposerThinkingPicker::commit_selection() {
    picker_.commit_selection();
}
