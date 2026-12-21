# Taiji Declarative UI Specification (`ui-spec/`)

This directory is the **single source of truth** for the structure, slot order,
component anatomy, interaction states, shortcuts, and canonical `test_id`s of
both Taiji frontends:

- **TUI:** `taiji-tui/` (C++ / Tuinator — authoritative baseline)
- **Web / PWA:** `taiji-ui/` (React / TypeScript)

## Why this exists

Terminal layouts (Tuinator) and browser/mobile layouts (React/CSS) render
natively in their own tech stack, but they **must never drift** in structure,
element order, states, or keyboard behavior (e.g. putting `status.footer` above
`chat.input-bar`, omitting interactive handlers, or breaking `Escape` priority).

## Rules for humans & AI agents

1. **Read `ui-spec/` before editing UI code** in `taiji-tui/` or `taiji-ui/`.
2. **Order arrays are binding:** `horizontal_panes`, `vertical_slots`,
   `row.order`, `sections`, and `escape_priority` define the exact visual or
   behavioral order.
3. **Every interactive control must have a real action** — never ship dead
   buttons. If a feature is not yet implemented on one target, mark it
   `status: planned` in the spec instead of rendering a non-functional control.
4. **Reuse canonical `test_id`s** from `taiji-tui/src/ui_test_ids.hpp` (in Web,
   attach as `data-testid="<test_id>"`) so automated layout tests can verify
   invariants on both targets.
5. **Update the spec first** when intentionally changing layout or behavior,
   then validate with:

```bash
python3 scripts/check_ui_spec.py
```

## Files

| File | Scope |
|------|-------|
| `shell.yaml` | Top-level 3-pane split, `main_pane` vertical slots, mobile drawers, layout invariants |
| `shortcuts.yaml` | Global keybindings, picker keys, Vim modal keys, exact `Escape` priority chain |
| `components/sidebar.yaml` | Left session/workspace sidebar & context menu |
| `components/composer.yaml` | `MessageComposer`, overlays/pickers, and `QuestionComposer` swap |
| `components/chat_feed.yaml` | Empty state, user/assistant turn anatomy, `ActivityLog`, `FileDiff`, metrics |
| `components/context_panel.yaml` | Right context panel (`CONTEXT`, reorderable sections, footer) |
| `components/status_footer.yaml` | Bottom status bar & state-dependent keybind hints |
| `components/settings.yaml` | Full SettingsModal spec (all 7 categories, fields, enums, ranges, visibility rules) |
| `components/modals.yaml` | `AgentTranscriptView`, `ComposerImageModal`, `SessionContextMenu`, and link to `settings.yaml` |
