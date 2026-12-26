#include "session_context_menu.hpp"

SessionContextMenu::Item SessionContextMenu::make_confirm_delete_item(SessionContextMenu* menu,
                                                                      tuinator::Point position, std::string label,
                                                                      std::function<void()> on_confirm,
                                                                      std::function<void()> on_repaint) {
    return ContextMenu::make_confirm_item(menu, position, std::move(label), std::move(on_confirm),
                                          std::move(on_repaint));
}
