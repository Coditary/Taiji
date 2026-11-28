#include "sidebar_section_column.hpp"

#include "sidebar_divider.hpp"

#include <algorithm>
#include <cstdlib>
#include <filesystem>
#include <fstream>

SidebarSectionColumn::SidebarSectionColumn(tuinator::Theme theme)
    : SidebarPanelVBox(tuinator::BoxOptions{.gap = 0, .padding = 0}), theme_(std::move(theme)) {}

void SidebarSectionColumn::add_section(std::string id, std::unique_ptr<tuinator::Widget> section) {
    if (!ids_.empty()) {
        add_child(std::make_unique<SidebarDivider>(theme_));
    }
    ids_.push_back(std::move(id));
    add_child(std::move(section));
}

void SidebarSectionColumn::set_order_path(std::string path) {
    order_path_ = std::move(path);
    load_order();
}

tuinator::Widget* SidebarSectionColumn::section_widget(int index) const {
    const int child_index = index * 2;
    if (index < 0 || child_index >= static_cast<int>(children_.size())) {
        return nullptr;
    }
    return children_[static_cast<std::size_t>(child_index)].get();
}

int SidebarSectionColumn::heading_index(tuinator::Point position) const {
    for (int index = 0; index < static_cast<int>(ids_.size()); ++index) {
        const tuinator::Widget* section = section_widget(index);
        if (section == nullptr) {
            continue;
        }
        const tuinator::Rect bounds = section->bounds();
        if (position.y == bounds.y && position.x >= bounds.x && position.x < bounds.x + bounds.width) {
            return index;
        }
    }
    return -1;
}

int SidebarSectionColumn::section_index_at(int y) const {
    int nearest = -1;
    int nearest_distance = 0;
    for (int index = 0; index < static_cast<int>(ids_.size()); ++index) {
        const tuinator::Widget* section = section_widget(index);
        if (section == nullptr) {
            continue;
        }
        const tuinator::Rect bounds = section->bounds();
        const int height = std::max(1, bounds.height);
        if (y >= bounds.y && y < bounds.y + height) {
            return index;
        }
        const int distance = std::abs(y - (bounds.y + height / 2));
        if (nearest < 0 || distance < nearest_distance) {
            nearest = index;
            nearest_distance = distance;
        }
    }
    return nearest;
}

void SidebarSectionColumn::move_section(int from, int to) {
    if (from == to || from < 0 || to < 0 || from >= static_cast<int>(ids_.size()) ||
        to >= static_cast<int>(ids_.size())) {
        return;
    }

    std::vector<std::unique_ptr<tuinator::Widget>> sections;
    std::vector<std::unique_ptr<tuinator::Widget>> dividers;
    sections.reserve(ids_.size());
    for (std::size_t i = 0; i < children_.size(); ++i) {
        if (i % 2 == 0) {
            sections.push_back(std::move(children_[i]));
        } else {
            dividers.push_back(std::move(children_[i]));
        }
    }
    children_.clear();

    auto moved = std::move(sections[static_cast<std::size_t>(from)]);
    sections.erase(sections.begin() + from);
    sections.insert(sections.begin() + to, std::move(moved));

    auto moved_id = std::move(ids_[static_cast<std::size_t>(from)]);
    ids_.erase(ids_.begin() + from);
    ids_.insert(ids_.begin() + to, std::move(moved_id));

    for (std::size_t i = 0; i < sections.size(); ++i) {
        children_.push_back(std::move(sections[i]));
        if (i + 1 < sections.size() && i < dividers.size()) {
            children_.push_back(std::move(dividers[i]));
        }
    }
    mark_dirty();
    mark_layout_dirty();
    save_order();
}

void SidebarSectionColumn::load_order() {
    if (order_path_.empty() || ids_.empty()) {
        return;
    }
    std::ifstream input(order_path_);
    if (!input) {
        return;
    }
    std::vector<std::string> wanted;
    std::string line;
    while (std::getline(input, line)) {
        if (!line.empty() && std::find(ids_.begin(), ids_.end(), line) != ids_.end() &&
            std::find(wanted.begin(), wanted.end(), line) == wanted.end()) {
            wanted.push_back(line);
        }
    }
    for (const std::string& id : ids_) {
        if (std::find(wanted.begin(), wanted.end(), id) == wanted.end()) {
            wanted.push_back(id);
        }
    }
    if (wanted == ids_) {
        return;
    }

    std::vector<std::unique_ptr<tuinator::Widget>> sections;
    std::vector<std::unique_ptr<tuinator::Widget>> dividers;
    for (std::size_t i = 0; i < children_.size(); ++i) {
        if (i % 2 == 0) {
            sections.push_back(std::move(children_[i]));
        } else {
            dividers.push_back(std::move(children_[i]));
        }
    }
    children_.clear();

    std::vector<std::unique_ptr<tuinator::Widget>> ordered(sections.size());
    for (std::size_t i = 0; i < ids_.size() && i < sections.size(); ++i) {
        const auto place = std::find(wanted.begin(), wanted.end(), ids_[i]);
        if (place == wanted.end()) {
            continue;
        }
        const std::size_t dest = static_cast<std::size_t>(std::distance(wanted.begin(), place));
        if (dest < ordered.size()) {
            ordered[dest] = std::move(sections[i]);
        }
    }
    ids_ = std::move(wanted);
    for (std::size_t i = 0; i < ordered.size(); ++i) {
        if (ordered[i] == nullptr) {
            continue;
        }
        children_.push_back(std::move(ordered[i]));
        if (i + 1 < ordered.size() && i < dividers.size()) {
            children_.push_back(std::move(dividers[i]));
        }
    }
}

void SidebarSectionColumn::save_order() const {
    if (order_path_.empty()) {
        return;
    }
    try {
        const std::filesystem::path file(order_path_);
        if (file.has_parent_path()) {
            std::filesystem::create_directories(file.parent_path());
        }
        std::ofstream output(file, std::ios::trunc);
        for (const std::string& id : ids_) {
            output << id << '\n';
        }
    } catch (const std::filesystem::filesystem_error&) {
    }
}

tuinator::Widget* SidebarSectionColumn::hit_test(tuinator::Point point) {
    if (!bounds_.contains(point)) {
        return nullptr;
    }
    if (heading_index(point) >= 0) {
        return this;
    }
    return SidebarPanelVBox::hit_test(point);
}

bool SidebarSectionColumn::handle_event(const tuinator::Event& event) {
    const auto* mouse = std::get_if<tuinator::MouseEvent>(&event);
    if (mouse == nullptr) {
        return SidebarPanelVBox::handle_event(event);
    }

    if (mouse->action == tuinator::MouseAction::Press && mouse->button == tuinator::MouseButton::Left) {
        const int index = heading_index(mouse->position);
        if (index >= 0) {
            armed_ = true;
            dragging_ = false;
            drag_index_ = index;
            press_y_ = mouse->position.y;
            return true;
        }
    }

    if (armed_ && mouse->action == tuinator::MouseAction::Move && mouse->left_pressed) {
        if (std::abs(mouse->position.y - press_y_) >= 1) {
            dragging_ = true;
            const int target = section_index_at(mouse->position.y);
            if (target >= 0 && target != drag_index_) {
                move_section(drag_index_, target);
                drag_index_ = target;
            }
        }
        return true;
    }

    if (armed_ && mouse->action == tuinator::MouseAction::Release) {
        const bool dragged = dragging_;
        const int index = drag_index_;
        armed_ = false;
        dragging_ = false;
        drag_index_ = -1;
        if (dragged) {
            return true;
        }
        if (tuinator::Widget* section = section_widget(index)) {
            return section->handle_event(event);
        }
        return true;
    }

    return SidebarPanelVBox::handle_event(event);
}

std::string sidebar_section_order_path() {
    if (const char* override_path = std::getenv("TAIJI_SIDEBAR_ORDER_PATH")) {
        if (override_path[0] == '\0') {
            return {};
        }
        return override_path;
    }
    const char* config_home = std::getenv("XDG_CONFIG_HOME");
    std::string directory;
    if (config_home != nullptr && config_home[0] != '\0') {
        directory = config_home;
    } else if (const char* home = std::getenv("HOME"); home != nullptr && home[0] != '\0') {
        directory = std::string(home) + "/.config";
    } else {
        return {};
    }
    return directory + "/taiji/sidebar-section-order";
}
