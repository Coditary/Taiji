# Taiji Web UI — Full TUI Parity Plan (for Composer 2.5)

> **Goal:** Bring `taiji-ui` to visual & functional parity with `taiji-tui` (3-pane desktop layout + mobile drawers):
> 1. **Left Sidebar Footer** → `⚙ Settings` button (opens Settings Modal) instead of `llama · connected`.
> 2. **Right Context Panel** → `CONTEXT`, `SKILLS`, `DECISIONS`, `LSP`, `AGENTS`, `AGENT STATE`, `MCP`, `TODOS`, plus right footer (`taiji-ui v0.1` + connection dot).
> 3. **Bottom Status Bar (`StatusFooter`)** → shortened `work_dir` on left + keyboard hint badges & HUD line on right.
> 4. **Settings Modal** → tabbed overlay (`General`, `Model`, `Agent`, `Tools`, `Appearance`) wired to real `taiji-ai` config & session settings.
>
> **Rules:** Follow TDD (write tests first → red → implement → green). Never return JSON `null` for Go slices (initialize empty slices `[]T{}`). Keep `taiji-tui/` untouched.

---

## Step A — Backend Context & Settings Endpoints (`taiji-ai/internal/server/web/`)

### A1. Export Structured Todos (`taiji-ai/internal/tools/builtin/todo_store.go`)
- Add an exported struct + helper on `TodoManager` (or package-level `ListTodos(sessionID string) []TodoItem`):
  ```go
  type TodoItem struct {
      ID     string `json:"id"`
      Task   string `json:"task"`
      Status string `json:"status"` // "pending" | "in_progress" | "done" | "cancelled"
  }
  func ListTodos(sessionID string) []TodoItem
  ```
- Keep existing `FormatTodosSidebar` untouched.

### A2. New REST Endpoints in `taiji-ai/internal/server/web/server.go`
Register on `s.mux`:

1. **`GET /api/v1/sessions/{sessionId}/context?project_root=...`**
   Returns a single aggregated `ContextPanelSnapshot` JSON payload for the right sidebar (so the UI makes 1 fast call on session switch and after `turn_done` / `event` updates):
   ```go
   type ContextPanelSnapshot struct {
       ContextTokens    int                 `json:"context_tokens"`
       ContextWindow    int                 `json:"context_window"`
       ContextUsedPct   float64             `json:"context_used_pct"`
       InputTokens      int                 `json:"input_tokens"`
       OutputTokens     int                 `json:"output_tokens"`
       EstimatedCostUSD float64             `json:"estimated_cost_usd"`
       TokensPerSec     float64             `json:"tokens_per_sec"`
       IsLocalProvider  bool                `json:"is_local_provider"`
       ModelLabel       string              `json:"model_label"`
       ProviderLabel    string              `json:"provider_label"`
       ThinkingMode     string              `json:"thinking_mode"`
       ActiveSkills     []string            `json:"active_skills"`
       AvailableSkills  []NamedItem         `json:"available_skills"`
       Decisions        []NamedItem         `json:"decisions"`
       LSP              []NamedItem         `json:"lsp"` // empty [] for now
       Agents           []AgentEntry        `json:"agents"`
       AgentStates      map[string]string   `json:"agent_states"` // agentID -> formatted state summary
       MCPServers       []MCPServerEntry    `json:"mcp_servers"`
       Todos            []builtin.TodoItem  `json:"todos"`
       HUDLine          string              `json:"hud_line"`
       Graph            *session.GraphView  `json:"graph,omitempty"`
   }
   ```
   Where to pull each field (all already exist in `taiji-ai/internal/`):
   - `sess.ContextSnapshot(cfg, ...)` (`internal/session/context.go`) → `context_tokens`, `context_window`, `context_used_pct`, `input_tokens`, `output_tokens`, `estimated_cost_usd`.
   - `skills.ActiveFromMessages(sess.State.Messages)` (`internal/skills/active.go`) → `active_skills`.
   - `rt.Skills.LoadAll()` (`internal/skills/loader.go`) → `available_skills` (`{name, description}`).
   - `rt.DecisionProfiles.LoadAll()` (`internal/decisions/catalog.go`) → `decisions` (`{name, description}`).
   - `rt.MCP.ConnectedServers()` (`internal/tools/mcp/bridge.go`) → `mcp_servers` (`{name, connected: true}`).
   - `builtin.ListTodos(sessionID)` → `todos`.
   - `builtin.FormatSessionHUDLine(builtin.GetSessionHUD(sessionID))` → `hud_line`.
   - `sess.BuildGraphView(root)` (`internal/session/graph_view.go`) → `graph` (omit if `!gv.Active`).
   - `Agents` & `AgentStates`: collect primary agent (`session.ActiveAgentID`), `sess.State.Settings.CouncilActors`, `sess.State.Settings.SubAgents` (ID, persona, persistent), and `session.FormatAgentStates(sess)` (`internal/session/agent_ids.go`).
   - Initialize EVERY slice to non-nil (`[]string{}`, `[]NamedItem{}`, etc.) so JSON always emits `[]`, never `null`.

2. **`GET /api/v1/sessions/{sessionId}/agents/{agentId}/transcript?project_root=...`**
   - Calls `session.FormatAgentTranscript(sess, agentID)` (`internal/session/subagents.go`) and returns `{"agent_id": agentID, "transcript": text}`.

3. **`GET /api/v1/settings?project_root=...&session_id=...`** and **`POST /api/v1/settings`**
   - Exposes a clean JSON `WebSettings` DTO covering the 5 primary tabs:
     - **General:** `session_name`, `template_id`, `templates` (`session.ListChatTemplates(root)`)
     - **Model:** `provider`, `provider_options`, `model`, `provider_models` (`provider.ListProviderModels`), `temperature`, `max_tokens`, `context_window`, `thinking_level` (`modelthink.ThinkingValues`)
     - **Agent:** `max_steps`, `chain_of_thought`, `decisions_enabled`, `memory_enabled`, `council_enabled`, `council_actors`, `system_prompt_extra`
     - **Tools:** `mcp_available`, `mcp_enabled`, `skills_available`, `skills_allow`, `skills_deny`, `permissions` (`[{action, resource, effect}]`)
     - **Appearance:** `ui_theme`, `ui_corners`, `tool_call_density`, `message_timestamps`
   - `POST /api/v1/settings` updates `sess.State.Settings` + `sess.Save()` (and global config when `scope == "project"` / `"global"`), then broadcasts `sidebar_updated` + `context_updated` over WebSocket.

4. **WebSocket event:** Broadcast `{"type": "context_updated", "session_id": sid, "payload": {}}` on `turn_done`, `tool_call`/`observation` (for `todo_plan`, `update_actor_state`, `delegate_task`), and settings apply so the Right Context Panel stays live in real time!

### A3. Backend Tests (TDD)
- Add tests in `taiji-ai/internal/server/web/server_test.go`:
  - `TestContextPanelEndpointReturnsNonNullSlices`
  - `TestSettingsGetAndApplyUpdatesSession`
- Run: `cd taiji-ai && go test -race -v ./internal/server/web/...`

---

## Step B — Frontend TUI Parity (`taiji-ui/src/`)

### B1. Protocol Types (`taiji-ui/src/types/protocol.ts`) & API (`taiji-ui/src/lib/api.ts`)
- Add `ContextPanelSnapshot`, `NamedItem`, `AgentEntry`, `MCPServerEntry`, `TodoItem`, `GraphView`, `WebSettings`, and `WsEnvelope<'context_updated', Record<string, never>>`.
- Add `api.getContext(projectRoot, sessionId)`, `api.getAgentTranscript(projectRoot, sessionId, agentId)`, `api.getSettings(projectRoot, sessionId)`, `api.applySettings(payload)`.

### B2. Left Sidebar Footer Fix (`taiji-ui/src/components/Sidebar.tsx`)
Replace the current `llama · connected` footer with the exact TUI Left Sidebar Footer (`session_sidebar.cpp:723-742`):
- Left: clickable button `⚙ Settings` in `--accent` (`#cba6f7`, bold on hover) → opens `SettingsModal`.
- Right: subtle dim hint (e.g. `Ctrl+,`) in `--secondary-text` (`#565f89`).

### B3. Right Context Panel (`taiji-ui/src/components/ContextPanel.tsx`)
Mount as the 3rd column on desktop (`width: 280px`, `background: var(--sidebar-bg)` `#16161e`, `border-left: 1px solid var(--divider)`), and as a slide-over drawer from the right on mobile (`< 1024px`, toggled via a header `ⓘ Context` button):

Exact vertical stack (matching `chat_app.cpp:1403-1417` & `context_panel.cpp`):
1. **`CONTEXT` Header (2 rows):**
   - Row 1: Left `CONTEXT` (bold `--section-heading`), Right `{pct}%  {tokens_short} / {window_short}` (`--secondary-text`).
   - Row 2: `{tokens_compact} · {speed or $cost} · {model_label}` + ` {thinking_mode}` in `--accent`.
   - Thin 2px progress bar under row 2 (`--accent`, turns `--status-warn` > 80%, `--danger` > 95%).
2. **Divider (`1px solid var(--divider)`)**
3. **Collapsible Sections** (exact TUI behavior: when empty, render 1-line title only; when populated, `▾ TITLE (N)` expanded / `▸ TITLE` + right-aligned `N` collapsed):
   - **`SKILLS`**: `● <name>` (`●` in `--status-ok` `#73daca`).
   - **`DECISIONS`**: `● <name>` (`●` in `--status-ok`).
   - **`LSP`**: renders 1-line `LSP` (or `● <server>` when populated).
   - **`AGENTS`**: `● <id>` (`status: running` pulses `--git-branch` `#7dcfff`; single-click selects agent & updates `AGENT STATE`; double-click opens `AgentTranscriptModal`).
   - **`AGENT STATE`**: shows formatted KV state lines for the selected agent (collapsed 1-line when empty).
   - **`MCP`**: `● <server>` (`--status-ok` dot; pulses `--git-branch` when an MCP tool call is in-flight).
   - **`TODOS`**:
     - `done`: `✓` (`--status-ok`, dimmed text)
     - `in_progress`: `◐` (`--git-branch` `#7dcfff`, bold text)
     - `pending`: `○` (`--status-idle`, normal text)
4. **Right Sidebar Footer (pinned bottom):**
   - Left: live connection dot (`status-dot is-connected|reconnecting|disconnected`) + connection label.
   - Right: `taiji-ui v0.1` in `--secondary-text`.

### B4. Bottom Status Footer (`taiji-ui/src/components/StatusFooter.tsx`)
1-row bar at the bottom of the center pane (`background: var(--sidebar-bg)`, `border-top: 1px solid var(--divider)`):
- Left: shortened `work_dir` (`$HOME` → `~`, monospace `--secondary-text`).
- Right: live `hud_line` (if non-empty) + key-hint badges (`Enter` send · `Shift+Enter` newline · `Esc` stop) with `--badge-bg` (`#292e42`) key pills.
- Also add the TUI top-border label above the composer box (`🤖 {model_label}  {thinking_mode}  {provider_label}`).

### B5. Settings Modal (`taiji-ui/src/components/SettingsModal.tsx`)
Centered overlay (`max-width: 780px`, `height: min(600px, 85dvh)`, `background: var(--sidebar-bg)`, `border: 1px solid var(--border-chrome)`):
- Top header: `Settings` (left) + `Scope: Chat / Project` toggle (right) + close `✕`.
- Left nav (`180px` on desktop, horizontal pill bar on mobile): `General`, `Model`, `Agent`, `Tools`, `Appearance`.
- Right scrollable form matching the TUI controls:
  - Text/Number inputs (`--input-fill` `#2a263a`)
  - Cycle/Select dropdowns (Provider, Model, Thinking Level, Chain of Thought, Theme)
  - Toggle pills (`● On` in `--status-ok` / `○ Off` in `--secondary-text`)
- Footer: `Esc: close` (left) + `Apply` button (`--accent`, enabled when dirty) on right.

### B6. Optional Overlay: `AgentTranscriptModal`
- Opens when double-clicking an agent in the `AGENTS` section of the Right Context Panel; displays `GET /api/v1/sessions/{id}/agents/{agentId}/transcript` in monospace with `Esc` to close.

---

## Step C — Verification
1. `cd taiji-ai && go test -race -v ./internal/server/web/...`
2. `cd taiji-ui && npx tsc --noEmit && pnpm build`
3. `cd taiji-ai && go build -o bin/taiji ./cmd/taiji`
4. Restart `./taiji-ai/bin/taiji web`, open in browser:
   - Desktop (>1024px): 3-pane layout (`Sessions + ⚙ Settings` | `Chat + Composer + StatusFooter` | `CONTEXT + SKILLS + DECISIONS + LSP + AGENTS + AGENT STATE + MCP + TODOS + v0.1`).
   - Mobile (<768px): Left Sessions Drawer (`☰`) + Right Context Drawer (`ⓘ`) + full-screen Settings Modal.
