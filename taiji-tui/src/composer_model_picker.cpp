#include "composer_model_picker.hpp"

#include "ui_locale.hpp"

#include <algorithm>
#include <cctype>

namespace {

std::string model_row_sort_key(const ComposerFuzzyPickerItem& item) {
    std::string key = item.label.empty() ? item.line : item.label;
    for (char& ch : key) {
        ch = static_cast<char>(std::tolower(static_cast<unsigned char>(ch)));
    }
    return key;
}

} // namespace

ComposerModelPicker::ComposerModelPicker(tuinator::Theme theme) : picker_(std::move(theme)) {
    picker_.set_panel_max_width(0);
    picker_.set_on_commit([this](const std::string& id) {
        if (on_commit_) {
            on_commit_(id);
        }
    });
    sync_view();
}

void ComposerModelPicker::set_on_commit(std::function<void(const std::string& id)> handler) {
    on_commit_ = std::move(handler);
}

void ComposerModelPicker::sync_view() {
    ComposerFuzzyPickerView view;
    const std::string picker_title = ui_tr("common", "model_picker.title");
    view.title = picker_title.empty() ? "Models" : picker_title;
    const std::string no_matches = ui_tr("common", "model_picker.no_matches");
    view.no_matches_text = no_matches.empty() ? "(no matches)" : no_matches;
    view.format_row_label = [](const ComposerFuzzyPickerItem& item) {
        if (!item.label.empty()) {
            return item.label;
        }
        return item.line;
    };
    picker_.set_view(std::move(view));
}

void ComposerModelPicker::open(std::vector<ComposerFuzzyPickerItem> items, const std::string& active_model_id) {
    std::sort(items.begin(), items.end(), [](const ComposerFuzzyPickerItem& a, const ComposerFuzzyPickerItem& b) {
        const std::string key_a = model_row_sort_key(a);
        const std::string key_b = model_row_sort_key(b);
        if (key_a != key_b) {
            return key_a < key_b;
        }
        return a.id < b.id;
    });
    sync_view();
    picker_.set_items(std::move(items));
    picker_.open();
    picker_.set_filter("");
    picker_.set_initial_selection_id(active_model_id);
}

void ComposerModelPicker::close() {
    picker_.close();
}

void ComposerModelPicker::set_filter(const std::string& query) {
    picker_.set_filter(query);
}

const std::string& ComposerModelPicker::selected_id() const {
    return picker_.selected_id();
}

std::string ComposerModelPicker::selected_label() const {
    return picker_.selected_label();
}

tuinator::Size ComposerModelPicker::preferred_size(int width, int max_rows) const {
    return picker_.preferred_size(width, max_rows);
}

void ComposerModelPicker::layout(tuinator::Rect bounds) {
    picker_.layout(bounds);
}

void ComposerModelPicker::paint(tuinator::PaintContext& ctx) const {
    picker_.paint(ctx);
}

bool ComposerModelPicker::move_selection(int delta) {
    return picker_.move_selection(delta);
}

bool ComposerModelPicker::move_page(int rows) {
    return picker_.move_page(rows);
}

bool ComposerModelPicker::jump_selection(bool to_end) {
    return picker_.jump_selection(to_end);
}

bool ComposerModelPicker::select_visible_row(int visible_index) {
    return picker_.select_visible_row(visible_index);
}

bool ComposerModelPicker::hit_test_row(tuinator::Point local, int& visible_index) const {
    return picker_.hit_test_row(local, visible_index);
}

void ComposerModelPicker::commit_selection() {
    picker_.commit_selection();
}
