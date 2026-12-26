#pragma once

#include "context_menu.hpp"

/// Sidebar-specific specialization of the reusable borderless `ContextMenu`.
class SessionContextMenu : public ContextMenu {
  public:
    using ContextMenu::ContextMenu;

    /// Build a menu item that prompts with Cancel / Confirm <label> before running on_confirm.
    static Item make_confirm_delete_item(SessionContextMenu* menu, tuinator::Point position, std::string label,
                                         std::function<void()> on_confirm, std::function<void()> on_repaint = {});

    std::string_view widget_type_name() const override { return "SessionContextMenu"; }
};
