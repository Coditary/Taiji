# Taiji Web UI Protocol Specification (v1)

> **Source of Truth** for both `taiji-ai/internal/server/web` (Go) and `taiji-ui/` (TypeScript + WASM).
> Every field name below matches existing Go structs in `taiji-ai/internal/` so zero translation boilerplate is needed.

---

## 1. Transport & Security Invariants

| Setting | Default / Rule |
|---|---|
| Bind address | `127.0.0.1:7331` (`taiji web --addr 127.0.0.1:7331`) |
| Non-loopback bind | **Forbidden** unless `--allow-remote` AND `--token` / `TAIJI_WEB_TOKEN` is non-empty |
| Auth (when token set) | HTTP: `Authorization: Bearer <token>`; WebSocket: `?token=<token>` query param or `Sec-WebSocket-Protocol` |
| WebSocket Origin check | Allow empty Origin (native/curl), `localhost`, `127.0.0.1`, `[::1]`, and `*.ts.net` (Tailscale MagicDNS). Reject all others with `403 Forbidden`. |
| Path traversal guard | `project_root` on session endpoints MUST match an entry returned by `config.VisibleFolders` / `config.VisibleProjects` (canonicalized via `filepath.Clean`). `POST /api/v1/workspaces/open` validates the path is an existing directory and registers it via `config.RegisterProject`. |
| Remote access (Phone) | Do **not** port-forward. Use `tailscale serve --bg http://127.0.0.1:7331` for automatic HTTPS (required by iOS/Android for PWA install + Web Push). |

---

## 2. REST API (`/api/v1/...`)

All JSON responses use `Content-Type: application/json; charset=utf-8`.
Error responses always have the shape:
```json
{ "error": "human-readable message", "code": "bad_request | not_found | conflict | forbidden | internal" }
```

### 2.1 Health & Runtime Info
- **`GET /api/v1/health`**
  - Response `200`:
    ```json
    {
      "ok": true,
      "version": "0.1.0",
      "work_dir": "/abs/path/to/current/project",
      "default_provider": "wuji",
      "providers": ["wuji", "openai"]
    }
    ```

### 2.2 Projects & Sessions (Sidebar)
- **`GET /api/v1/sidebar`**
  - Query params: optional `project_root`, `session_id`
  - Uses `session.BuildSidebar(currentRoot, currentSessionID)`
  - Response `200`: `ProjectsSidebar` (`taiji-ai/internal/config/projects.go`)
    ```json
    {
      "current_project": "/abs/path",
      "current_session": "sess_abc123",
      "folders": [
        {
          "root": "/abs/path",
          "name": "Taiji",
          "local": false,
          "sessions": [
            { "id": "sess_abc123", "name": "Web UI planning", "created_at": "2026-12-11T15:00:00Z", "messages": 12 }
          ]
        }
      ],
      "projects": []
    }
    ```

- **`POST /api/v1/workspaces/open`**
  - Body: `{ "path": "/abs/path/to/dir", "local": false }`
  - Validates `os.Stat(path).IsDir()`, registers via `config.RegisterProject(cleanPath, local)`, returns updated `ProjectsSidebar`.

- **`POST /api/v1/sessions`**
  - Body: `{ "project_root": "/abs/path", "provider": "" }`
  - Creates a new session via `session.New(projectRoot, "", provider, "")` and saves it.
  - Response `201`: `{ "session_id": "...", "project_root": "...", "name": "..." }`

- **`GET /api/v1/sessions/{sessionId}`**
  - Query params: `project_root` (required)
  - Loads session via `session.Load(projectRoot, sessionId)` and builds turns via `session.TurnsFromMessages(sess.State.Messages)` (plus activity/metrics if persisted).
  - Response `200`: `SessionSnapshot` (see Section 3.3).

- **`DELETE /api/v1/sessions/{sessionId}`**
  - Query params: `project_root` (required)
  - Cancels any active run for `sessionId`, deletes session via `session.Delete(projectRoot, sessionId)`.
  - Response `204 No Content`.

### 2.3 Chat Execution & Control
- **`POST /api/v1/sessions/{sessionId}/chat`**
  - Body:
    ```json
    {
      "project_root": "/abs/path",
      "goal": "Fix the bug in main.go",
      "provider": "",
      "think": ""
    }
    ```
  - Starts `agent.Run(...)` asynchronously in the `SessionHub` goroutine for `sessionId`.
  - Returns `409 Conflict` if a turn is already running for `sessionId`.
  - Response `202 Accepted`: `{ "run_id": "...", "session_id": "..." }`
  - All tokens, thinking deltas, tool calls, diffs, permission prompts, and completion events stream over WebSocket to every client subscribed to `sessionId`.

- **`POST /api/v1/sessions/{sessionId}/cancel`**
  - Cancels the active `context.CancelFunc` for `sessionId` (idempotent; `200 OK` even if idle).

### 2.4 Interactive Prompts & Tool Permission Approvals
> **Unified Design:** In `taiji-ai`, `permissions.WithQuestionDecider` converts every tool `"ask"` check into a `question.Request` (`Header: "Permission"`, Options: `allow`, `allow_always`, `deny`, `deny_always`). Both `ask_user` and tool approvals use the exact same endpoints!

- **`GET /api/v1/questions/pending`**
  - Query params: optional `session_id`
  - Returns `rt.Questions.ListPending()` (filtered by `session_id` if provided).
  - Response `200`: `{ "requests": [ QuestionRequest, ... ] }`

- **`POST /api/v1/questions/{requestId}/reply`**
  - Body:
    ```json
    {
      "answers": [["allow"]]
    }
    ```
  - Calls `rt.Questions.Reply(question.ReplyInput{ RequestID: requestId, Answers: body.Answers })`.
  - Broadcasts `question_resolved` over WebSocket so all other connected devices immediately dismiss the approval card.
  - Response `200`: `{ "ok": true }` (or `404 Not Found` if already answered/expired).

- **`POST /api/v1/questions/{requestId}/reject`**
  - Calls `rt.Questions.Reject(requestId)` and broadcasts `question_resolved`.
  - Response `200`: `{ "ok": true }`.

---

## 3. WebSocket Protocol (`/api/v1/ws`)

### 3.1 Connection
- URL: `ws://127.0.0.1:7331/api/v1/ws?project_root=<url-encoded>&session_id=<id>`
  - (`wss://` automatically when served behind `tailscale serve`).
- Heartbeat: Server sends WebSocket Ping every 25s; client responds with Pong (handled automatically by browser) and reconnects with exponential backoff (500ms → 1s → 2s → 5s max).

### 3.2 Envelope Format
Every WebSocket text frame is a single JSON object:
```json
{
  "type": "<message_type>",
  "session_id": "sess_abc123",
  "seq": 42,
  "ts": "2026-12-11T16:00:00Z",
  "payload": { ... }
}
```
- `seq`: monotonically increasing integer per session inside the `SessionHub` (helps clients detect gaps and deduplicate).

### 3.3 Server → Client Message Types

| `type` | `payload` | Description |
|---|---|---|
| `snapshot` | `SessionSnapshot` | Sent immediately on WS connect & on `switch_session`. Full state hydration (history + in-flight stream + pending approval cards). |
| `turn_start` | `{ "run_id": string, "goal": string, "user_sent_at": string }` | Fired when any client starts a chat turn in this session. |
| `delta` | `{ "text": string }` | Assistant answer token chunk (from `agent.RunRequest.StreamDelta`). Preserve whitespace/newlines! |
| `think_start` | `{ "thought_num": number }` | Start of a reasoning/thinking block (`StreamThoughtStart`). |
| `think_delta` | `{ "text": string }` | Thinking token chunk (`StreamThinkDelta`). |
| `event` | `AgentEvent` (`events.Event`) | Any agent loop event (`step`, `tool_call`, `observation`, `diff`, `error`, `turn_metrics`, `subagent`, etc.). |
| `question_asked` | `QuestionRequest` (`question.Request`) | Fired via `question.WithOnAsk(ctx, ...)` for both `ask_user` and tool permission cards (`Header === "Permission"`). |
| `question_resolved` | `{ "request_id": string, "status": "replied" \| "rejected" }` | Dismisses the approval/question card across all connected devices. |
| `turn_done` | `{ "run_id": string, "ok": boolean, "answer": string, "error"?: string, "metrics"?: TurnMetrics }` | Turn finished (or cancelled/errored). Client appends final turn and clears streaming buffer. |
| `sidebar_updated` | `{}` | Hint that session list/names changed; client may refetch `GET /api/v1/sidebar`. |
| `error` | `{ "code": string, "message": string }` | Protocol or command error. |

### 3.4 Client → Server Message Types

| `type` | `payload` | Description |
|---|---|---|
| `subscribe` | `{ "project_root": string, "session_id": string }` | Switch the WS connection to another session; server replies with a fresh `snapshot`. |
| `chat` | `{ "goal": string, "provider"?: string, "think"?: string }` | Convenience WS equivalent of `POST /api/v1/sessions/{id}/chat`. |
| `cancel` | `{}` | Cancel active run in subscribed session. |
| `question_reply` | `{ "request_id": string, "answers": string[][] }` | Answer a pending question / permission card. |
| `question_reject` | `{ "request_id": string }` | Reject/dismiss a pending question / permission card. |
| `ping` | `{}` | Application-level keepalive (server replies `{ "type": "pong" }`). |

### 3.5 `SessionSnapshot` Schema
```json
{
  "session_id": "sess_abc123",
  "project_root": "/abs/path",
  "name": "Web UI planning",
  "provider": "wuji",
  "running": true,
  "turns": [
    {
      "user": "Hello",
      "assistant": "Hi there!",
      "user_sent_at": "2026-12-11T15:59:00Z",
      "activity": [],
      "metrics": { "total_duration_ms": 1200, "output_tokens": 42, "tokens_per_sec": 35.0 }
    }
  ],
  "in_flight": {
    "run_id": "run_1",
    "goal": "Refactor hub.go",
    "answer_text": "Sure, I will...",
    "thinking_text": "Checking locks...",
    "events": []
  },
  "pending_questions": [
    {
      "id": "a1b2c3d4",
      "session_id": "sess_abc123",
      "questions": [
        {
          "header": "Permission",
          "question": "Allow run_command to use go test ./...?",
          "options": [
            { "id": "allow", "label": "Allow" },
            { "id": "allow_always", "label": "Allow always" },
            { "id": "deny", "label": "Deny" },
            { "id": "deny_always", "label": "Deny always" }
          ],
          "custom": false
        }
      ]
    }
  ]
}
```
