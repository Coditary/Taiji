# Taiji Web UI (`taiji-ui`) — Master Implementation Plan for Composer 2.5

> **How to use this plan:**
> Read [PROTOCOL.md](./PROTOCOL.md) and [src/types/protocol.ts](./src/types/protocol.ts) first. They are the **locked contract**. Do not rename fields or invent alternate wire formats.
> Execute **one phase at a time**, following TDD (write tests → run red → implement → run green).
> **Escalation rule:** If a Go concurrency/race test fails twice in a row or a security boundary is unclear, STOP and hand the diff back to the architect model instead of thrashing.

---

## Architecture Overview

```
┌───────────────────────────┐       ┌───────────────────────────────┐
│  Desktop Browser (Local)  │       │  Phone PWA (via Tailscale)    │
│  http://127.0.0.1:7331    │       │  https://<host>.ts.net        │
└─────────────┬─────────────┘       └──────────────┬────────────────┘
              │  REST + WebSocket (/api/v1/ws)     │
              └─────────────────┬──────────────────┘
                                ▼
┌───────────────────────────────────────────────────────────────────┐
│  taiji-ai (`taiji web`) — Go Core + Embedded Static Frontend      │
│  • internal/server/web/hub.go      (multi-client WS broadcast)    │
│  • internal/server/web/server.go   (REST + WS + Origin/Auth)      │
│  • internal/server/web/assets.go   (//go:embed dist)              │
│  • Reuses runtime.Runtime, agent.Run, session.*, events.*,        │
│    question.Service, permissions.WithQuestionDecider              │
└───────────────────────────────────────────────────────────────────┘
```

### Why Hybrid TypeScript + Targeted Rust/WASM?
- **UI & State (`taiji-ui/src/`):** **Vite + React 19 + TypeScript + Tailwind CSS v4 + `vite-plugin-pwa`**. Fast mobile cold-start, tiny bundle, rock-solid touch scrolling, zero WASM↔DOM overhead.
- **Compute-Hot Path (`taiji-ui/wasm/`):** **Rust + `wasm-pack` (`pulldown-cmark` + unified diff parser)**. Streaming AI Markdown re-parses and large tool-output diffs run at native WASM speed with zero JS GC jank on mobile phones. Behind a clean `src/lib/renderer.ts` adapter with a pure-TS fallback so unit tests (`vitest`) run effortlessly without a browser WASM loader.
- **`taiji-tui/` stays 100% untouched** during Phases 1–4.

---

## Phase 1 — Go WebSocket Hub & Multi-Client Session Runner (`taiji-ai/internal/server/web/`)

> **Goal:** Goroutine-safe pub/sub hub + per-session agent runner + embedded static file handler.
> **Dependency to add in `taiji-ai/`:** `go get github.com/coder/websocket`

### Files to Create
1. `taiji-ai/internal/server/web/protocol.go`
   - Go structs matching `taiji-ui/PROTOCOL.md` (`WsEnvelope`, `SessionSnapshot`, `InFlightTurn`, `HealthResponse`, `ChatRequest`, `QuestionReplyRequest`, `APIError`).
2. `taiji-ai/internal/server/web/hub.go`
   - `Hub` struct:
     - `mu sync.RWMutex`
     - `clients map[*Client]struct{}`
     - `bySession map[string]map[*Client]struct{}`
     - `runs map[string]*activeRun` (tracks `runID`, `goal`, `cancel context.CancelFunc`, `answerBuf strings.Builder`, `thinkBuf strings.Builder`, `events []events.Event`, `seq int64`).
   - **Concurrency invariants (DO NOT VIOLATE):**
     - Each `Client` owns a buffered `send chan []byte` (cap `256`) and a single writer goroutine (`writePump`). NEVER call `conn.Write` from two goroutines.
     - `Broadcast(sessionID string, msgType string, payload any)` marshals once, copies the slice of target `*Client`s under `RLock`, releases the lock, and does a **non-blocking** `select { case c.send <- data: default: c.drop() }`.
     - Starting a run checks `runs[sessionID] != nil` under `Lock` and returns `ErrRunAlreadyActive` (`409 Conflict`).
     - `Snapshot(projectRoot, sessionID)` reads persisted turns via `session.Load` + `session.TurnsFromMessages`, overlays `in_flight` from `runs[sessionID]` (if active), and attaches `rt.Questions.ListPending()` filtered by `sessionID`.
3. `taiji-ai/internal/server/web/runner.go`
   - `StartChat(projectRoot, sessionID, goal, providerID, think string) (runID string, err error)`:
     - Loads `sess`, creates `ctx, cancel := context.WithCancel(context.Background())`.
     - Attaches `question.WithSessionID(ctx, sessionID)` and `question.WithOnAsk(ctx, func(req question.Request) { hub.Broadcast(sessionID, "question_asked", req) })`.
     - Attaches `permissions.WithQuestionDecider(ctx, rt.Questions, rememberRuleFn)` so tool approvals automatically appear as mobile-friendly cards!
     - Ensures `rt.Questions.SetPrompter(nil)` so `Ask()` uses deferred `Reply()`/`Reject()`.
     - Runs `agent.Run(ctx, agent.RunRequest{ ... })` in a goroutine:
       - `StreamDelta`: append to `run.answerBuf`, broadcast `delta`.
       - `StreamThoughtStart`: broadcast `think_start`.
       - `StreamThinkDelta`: append to `run.thinkBuf`, broadcast `think_delta`.
       - `EventHandler`: append to `run.events`, broadcast `event`.
     - On finish: calls `sess.Save()`, clears `runs[sessionID]`, broadcasts `turn_done` and `sidebar_updated`.
4. `taiji-ai/internal/server/web/server.go`
   - `Server` wrapping `http.ServeMux` (Go 1.22+ method+path routing: `GET /api/v1/health`, `GET /api/v1/sidebar`, `POST /api/v1/workspaces/open`, `POST /api/v1/sessions`, `GET /api/v1/sessions/{sessionId}`, `DELETE /api/v1/sessions/{sessionId}`, `POST /api/v1/sessions/{sessionId}/chat`, `POST /api/v1/sessions/{sessionId}/cancel`, `GET /api/v1/questions/pending`, `POST /api/v1/questions/{requestId}/reply`, `POST /api/v1/questions/{requestId}/reject`, `GET /api/v1/ws`).
   - **Security middleware:**
     - `isLoopback(addr string) bool`: blocks non-loopback listen unless `AllowRemote && Token != ""`.
     - `authMiddleware`: if `Token != ""`, requires `Authorization: Bearer <token>` (or `?token=<token>` on `/api/v1/ws`) using `subtle.ConstantTimeCompare`.
     - `checkWSOrigin(origin string) bool`: allows empty, `localhost`, `127.0.0.1`, `[::1]`, `*.ts.net`.
     - `validateProjectRoot(root string) (string, error)`: cleans path and verifies it exists in `config.VisibleFolders` or `config.VisibleProjects`.
5. `taiji-ai/internal/server/web/assets.go` + `taiji-ai/internal/server/web/dist/index.html`
   - `//go:embed all:dist` (`var distFS embed.FS`).
   - SPA fallback handler: serves static files from `dist/`, falls back to `dist/index.html` for non-`/api/` paths so client-side routing works.
   - Commit a tiny placeholder `taiji-ai/internal/server/web/dist/index.html` ("Taiji UI not built yet — run `make build-ui`") so `go build` / `go test` ALWAYS pass even before Vite builds.
6. `taiji-ai/internal/cli/web.go` + register `newWebCmd(app)` in `taiji-ai/internal/cli/root.go`
   - Command: `taiji web [--addr 127.0.0.1:7331] [--token ""] [--allow-remote]`
   - Initializes `runtime.New(...)` with `Quiet: false`, starts `web.NewServer(rt, opts)`, handles `SIGINT`/`SIGTERM` graceful shutdown.

### Phase 1 Tests (TDD — Write First!)
- `taiji-ai/internal/server/web/hub_test.go`:
  - Multi-client fan-out (2 clients subscribed to same session both receive `delta` & `event`).
  - Slow client drop does not block other clients.
  - Concurrent `StartChat` on same session returns `409 Conflict`.
  - Run with `go test -race ./internal/server/web/...` — **must pass with `-race`!**
- `taiji-ai/internal/server/web/server_test.go`:
  - Security: rejects non-loopback without token; rejects bad `Origin` on WS upgrade; rejects path traversal `project_root=../../etc`.
  - REST CRUD: `/health`, `/sidebar`, `POST /sessions`, `GET /sessions/{id}`, `DELETE /sessions/{id}`.
  - Question/Permission flow: pending `question.Service.Ask` appears in `snapshot.pending_questions`, `POST /questions/{id}/reply` unblocks `Ask()` and broadcasts `question_resolved` to all WS clients.
- Verification:
  ```bash
  cd taiji-ai && go test -race -v ./internal/server/web/... && make test-cover COVER_PKGS=./internal/server/web/...
  ```

---

## Phase 2 — Rust/WASM Markdown & Diff Engine (`taiji-ui/wasm/`)

> **Goal:** Ultra-fast, safe Markdown→HTML renderer + Unified Diff parser compiled to WebAssembly (`< 80KB` gzipped) for 60fps streaming on mobile.

### Files to Create
1. `taiji-ui/wasm/Cargo.toml`
   - Crate type `["cdylib", "rlib"]`
   - Dependencies: `wasm-bindgen = "0.2"`, `pulldown-cmark = { version = "0.12", default-features = false, features = ["simd"] }` (or default without simd for wasm32), `serde = { version = "1", features = ["derive"] }`, `serde-wasm-bindgen = "0.6"`.
2. `taiji-ui/wasm/src/lib.rs`
   - `#[wasm_bindgen] pub fn render_markdown(input: &str) -> String`:
     - Uses `pulldown_cmark::Parser` with `ENABLE_TABLES | ENABLE_STRIKETHROUGH | ENABLE_TASKLISTS`.
     - **XSS Security:** Escapes raw `Event::Html` / `Event::InlineHtml` into `Event::Text` (never emit raw `<script>`/`<iframe>` from LLM output!), and blocks `javascript:` / `data:` link destinations.
   - `#[wasm_bindgen] pub fn parse_unified_diff(diff: &str) -> JsValue`:
     - Parses unified diff text into `Vec<DiffFile>` (`path`, `additions`, `deletions`, `hunks: Vec<DiffHunk>` with `header` and `lines: Vec<DiffLine { kind: "ctx"|"add"|"del", old_line, new_line, text }>`).
3. `taiji-ui/wasm/tests/` (or `#[cfg(test)]` in `lib.rs`):
   - Tests: GFM tables, fenced code blocks, XSS `<script>alert(1)</script>` escaped, `javascript:alert(1)` link neutralized, unified diff parsing with line numbers & +/- counts.

### Phase 2 Verification
```bash
cd taiji-ui/wasm && cargo test && wasm-pack build --target web --out-dir ../src/wasm-pkg --release
```

---

## Phase 3 — Mobile-First PWA Frontend (`taiji-ui/`)

> **Goal:** Fast, thumb-friendly dark-mode PWA with 4 core views and real-time multi-device sync.

### Tech Stack & Setup
- **Toolchain:** `pnpm` (or `npm`), Vite 6, React 19, TypeScript 5, Tailwind CSS v4, `vite-plugin-pwa`, `lucide-react`, `vitest` + `@testing-library/react`.
- **Vite config (`taiji-ui/vite.config.ts`):**
  - `server.proxy`: `/api` → `http://127.0.0.1:7331` (`ws: true` for `/api/v1/ws`) so `pnpm dev` works seamlessly against `taiji web`.
  - `build.outDir`: `'../taiji-ai/internal/server/web/dist'` with `emptyOutDir: true`.
  - `VitePWA`: `registerType: 'autoUpdate'`, manifest `name: "Taiji"`, `short_name: "Taiji"`, `display: "standalone"`, `theme_color: "#0b0f17"`, `background_color: "#0b0f17"`, icons in `public/icons/`.

### Directory Layout
```
taiji-ui/
├── PROTOCOL.md                 # (Created)
├── IMPLEMENTATION_PLAN.md      # (Created)
├── package.json
├── vite.config.ts
├── tsconfig.json
├── index.html                  # viewport-fit=cover, mobile-web-app-capable
├── public/icons/               # 192x192, 512x512, apple-touch-icon.png
├── wasm/                       # Phase 2 Rust crate
└── src/
    ├── main.tsx
    ├── App.tsx
    ├── index.css               # Tailwind v4 + safe-area-inset utilities
    ├── types/
    │   └── protocol.ts         # (Created — DO NOT BREAK)
    ├── lib/
    │   ├── api.ts              # Typed REST client (fetch + Bearer token support)
    │   ├── ws.ts               # Reconnecting WebSocket client (exponential backoff + ping)
    │   └── renderer.ts         # Loads WASM module lazily; pure-TS fallback for Vitest
    ├── state/
    │   └── useTaijiStore.ts    # Single reducer/store handling ServerWsMessage + optimistic UI
    └── components/
        ├── SidebarDrawer.tsx   # View 1: Project & session picker (slide-over on mobile, pinned on desktop)
        ├── ChatFeed.tsx        # View 2: Streaming chat feed + collapsible thinking & tool steps
        ├── DiffCard.tsx        # View 3: Collapsible unified diff viewer (uses WASM diff parser)
        ├── ApprovalCard.tsx    # View 4: Big thumb-friendly Allow / Allow Always / Deny / Deny Always cards
        ├── QuestionCard.tsx    # General ask_user card (single/multi-select + custom text)
        ├── Composer.tsx        # Auto-growing mobile input bar + Send / Stop button + safe-area padding
        └── ConnectionBadge.tsx # Live status dot (Connected / Reconnecting / Offline)
```

### Mobile UX Rules (Non-Negotiable)
1. **Viewport:** Use `h-[100dvh]` (dynamic viewport height), NEVER `100vh` (breaks with mobile browser address bars & virtual keyboards).
2. **Touch targets:** All buttons (especially Approve / Deny) MUST be at least `44px × 44px` (`min-h-11`).
3. **Approval Card Layout:** Sticky banner / bottom sheet directly above the composer when `pending_questions.length > 0`, with clear tool name + command/path preview in monospace and color-coded buttons:
   - Primary green: **Allow**
   - Secondary emerald: **Allow always**
   - Secondary rose: **Deny**
   - Subtle red: **Deny always**
4. **Streaming Performance:** Throttle React re-renders of incoming `delta` chunks to `requestAnimationFrame` (~60fps max) so fast local models (100+ tok/s) never freeze mobile Safari/Chrome.
5. **Diff Viewer:** Collapsed by default inside tool observation rows with `+N / -M` pill; expands on tap with horizontal scroll (`overflow-x-auto`) and green/red line tinting.

### Phase 3 Tests (TDD)
- `src/state/useTaijiStore.test.ts`:
  - `snapshot` hydrates turns + pending questions + in-flight text.
  - `delta` + `think_delta` append without trimming newlines.
  - `question_asked` adds card; `question_resolved` removes it (multi-device sync).
  - `turn_done` commits turn and clears in-flight state.
- `src/components/ApprovalCard.test.tsx`:
  - Renders permission prompt, fires `onReply([["allow"]])` / `onReply([["deny"]])` on click.
- Verification:
  ```bash
  cd taiji-ui && pnpm test -- --run && pnpm build
  ```

---

## Phase 4 — Monorepo Build Integration (`Makefile`)

### Files to Edit
1. Root `Makefile`:
   - Add `UI_DIR := $(ROOT)/taiji-ui`
   - Add targets:
     - `build-ui`: builds `taiji-ui/wasm` (via `wasm-pack`) + `taiji-ui` (`pnpm build` → outputs into `taiji-ai/internal/server/web/dist`)
     - `test-ui`: runs `cargo test` in `taiji-ui/wasm` + `pnpm test -- --run` in `taiji-ui`
     - `web`: `build-ui build-taiji` then runs `taiji-ai/bin/taiji web`
   - Keep `build-taiji` working standalone (thanks to committed placeholder `dist/index.html`).
2. `.gitignore`:
   - Ignore `taiji-ui/node_modules`, `taiji-ui/wasm/target`, `taiji-ui/src/wasm-pkg`, and generated assets in `taiji-ai/internal/server/web/dist/*` EXCEPT `!taiji-ai/internal/server/web/dist/index.html` (or track a `.keep` / placeholder).

### Phase 4 End-to-End Verification
1. `make build-ui && make build-taiji`
2. Start `./taiji-ai/bin/taiji web`
3. Verify `curl http://127.0.0.1:7331/api/v1/health` returns `{"ok":true,...}`
4. Open `http://127.0.0.1:7331` in two browser windows side-by-side:
   - Send a prompt in Window A → confirm live token stream appears in Window B simultaneously.
   - Trigger a tool permission prompt → click **Allow** in Window B → confirm card disappears in Window A and tool executes.

---

## Phase 5 — Private Mobile Access via Tailscale (User Setup)

No router port-forwarding, no public internet exposure, automatic TLS certificate for PWA installation:

1. **On Linux PC (host running Taiji):**
   ```bash
   # Install Tailscale (Fedora/Arch/Ubuntu — see https://tailscale.com/download/linux)
   sudo tailscale up
   # Start Taiji Web bound strictly to localhost:
   taiji web --addr 127.0.0.1:7331
   # Expose privately to your Tailnet over HTTPS:
   tailscale serve --bg http://127.0.0.1:7331
   tailscale serve status   # prints https://<your-pc>.<your-tailnet>.ts.net
   ```
2. **On your Phone (iOS / Android):**
   - Install the **Tailscale** app and sign in to the same Tailnet.
   - Open `https://<your-pc>.<your-tailnet>.ts.net` in Safari (iOS) or Chrome (Android).
   - Tap **Share → Add to Home Screen** (iOS) or **Install App** (Android) → Taiji opens fullscreen as a native-feeling PWA!

*(Optional future Phase 6: Web Push VAPID notifications when a `question_asked` permission prompt fires while the phone screen is locked.)*
