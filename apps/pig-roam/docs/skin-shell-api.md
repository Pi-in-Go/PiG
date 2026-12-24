# PiG Roam Skin Shell API Reference

> **Rule for skins:** A skin draws a figure or a control **only** when the shell provides the data or the action; otherwise it is not drawn. Never hard-code metrics (such as tok/s), assume context window sizes, or wire local-only controls that do not reach the harness.

This document describes the shell state fields, actions, events, HTTP endpoints, and isolation flags added for PiG Roam UI skins (`@pig-roam/app/v1/web`).

## 1. Data Isolation (`--isolated-root` / `PIG_ROAM_ISOLATED_ROOT`)

- `--dir <path>` scopes only the PiG instance data directory (`durable.sqlite`, `plugins/`, `chord/`, `instance.json`). For normal users, session and harness discovery still reads `$HOME`.
- `--isolated-root <path>` (or env `PIG_ROAM_ISOLATED_ROOT=<path>`) roots **every** lookup under `<path>`:
  - Instance data: `<path>/data/<pi>` (unless `--dir` is also passed)
  - Home root for session discovery and `/api/sessions/messages`: `<path>/home`
  - Harness binary discovery: `<path>/home/.local/bin`
  - Agent dir env (`PIG_CODING_AGENT_DIR`, `PI_CODING_AGENT_DIR`): `<path>/home/.pig/agent`

Example:
```sh
pig-roam server --isolated-root /tmp/pig-roam-iso --cwd /tmp/workspace --port 0
```

## 2. Interactive Approvals, Clarify Prompts, and Forms

### State & Types
```ts
export interface InteractiveOption {
  id: string;
  label: string;
  description?: string;
}

export interface PendingRequest {
  id: string;
  runId: string;
  kind: "approval" | "clarify" | "question" | "form" | "elicitation";
  title?: string;
  prompt?: string;
  toolName?: string;
  toolArgs?: string;
  options?: InteractiveOption[];
  schema?: Record<string, any>;
  allowCustom?: boolean;
  createdAt?: string;
}

// On ShellState:
pendingRequests: PendingRequest[];
```

### Shell Actions
```ts
shell.sendPrompt(prompt: string, opts?: {
  harness?: string;
  cwd?: string;
  sessionPath?: string;
  model?: string;
  durableConversationId?: string;
  interactive?: boolean; // keep harness stdin open for approvals/steer; stock `pig` reads neither, so it ignores this
}): Promise<void>;

shell.getPendingRequests(): PendingRequest[];
shell.respondApproval(id: string, choice: "once" | "session" | "always" | "deny" | "reject", reason?: string): Promise<void>;
shell.respondClarify(id: string, answer: unknown): Promise<void>;
shell.respondForm(id: string, values: Record<string, unknown>): Promise<void>;
shell.cancelRequest(id: string): Promise<void>;
```

### Events & Endpoints
- Window `CustomEvent`s: `pig-roam:interactive-request` (`detail: PendingRequest`), `pig-roam:interactive-resolved` (`detail: { id: string }`).
- SSE frames on `POST /api/chat/stream`: `interactive_request`, `interactive_resolved`.
- `GET /api/chat/pending[?runId=<id>]` — list open interactive requests.
- `POST /api/chat/respond` — body `{ runId?, id, choice?, reason?, answer?, values?, cancel? }` (loopback/same-origin/auth guarded).

Example:
```ts
const pending = shell.getPendingRequests();
if (pending[0]?.kind === "approval") {
  await shell.respondApproval(pending[0].id, "once");
}
```

## 3. Structured Transcript Detail

### Types
```ts
// input is strictly uncached input tokens (matching PiG's ai.Usage; OpenAI prompt_tokens has cached_tokens subtracted).
export interface TokenUsage { input?: number; output?: number; cacheRead?: number; cacheWrite?: number; }
export interface RetryInfo { attempt: number; nextAt?: string; message?: string; }
export interface DiffStats { additions: number; deletions: number; files?: number; }
export interface ToolDiagnostic { file?: string; line?: number; message: string; severity?: string; }

export interface ToolCallItem {
  id?: string;
  name: string;
  input?: string;
  inputParts?: any[];
  output?: string;
  outputParts?: any[];
  status?: string;
  metadata?: Record<string, any>;
  diffStats?: DiffStats;
  diagnostics?: ToolDiagnostic[];
  startedAt?: string; // RFC3339Nano measured on tool_start; absent when not measured
  endedAt?: string;   // RFC3339Nano measured on tool_end; absent when not measured
}
// Added optional fields on ChatMessage:
kind?: "user" | "assistant" | "shell" | "notice" | "compaction" | "error" | "retry";
tokens?: TokenUsage;
cost?: number;
durationMs?: number; // measured wall time (ms) from run start / previous message_end to this message_end; absent when not measured
retry?: RetryInfo;
toolCalls?: ToolCallItem[];
```
### Source Coverage by Harness
| Field | Live NDJSON Stream (`pig*`) | Saved PiG v3 JSONL | Codex Rollout JSONL | DSH v4 JSONL |
| --- | --- | --- | --- | --- |
| `kind` | Yes (`message_end`, `retry`, `compaction`, `notice`, `error`) | Yes (`user`, `assistant`, `compaction`) | Partial (`user`, `assistant`) | Partial (`user`, `assistant`) |
| `tokens`, `cost` | Yes (`message_end.usage` / `cost`) | Yes (`message.usage` / `usage.cost.total`) | Absent at source | Absent at source |
| `retry` | Yes (`retry` / `session_retry`) | Absent at source | Absent at source | Absent at source |
| `toolCalls[].inputParts` / `outputParts` | Yes (`tool_execution_start` / `end`) | Absent (flattened to text) | Absent | Absent |
| `toolCalls[].diffStats` / `diagnostics` / `metadata` | Yes when emitted by harness | Absent at source | Absent at source | Absent at source |
| `toolCalls[].childSessionId` | Yes when emitted by harness | Absent at source | Absent at source | Absent at source |

## 4. Session Mutation Actions & Workspace Git Helpers

```ts
shell.renameSession(id: string, title: string): Promise<DurableConversation | null>;
shell.archiveSession(id: string, archived?: boolean): Promise<DurableConversation | null>;
shell.pinSession(id: string, pinned?: boolean): Promise<DurableConversation | null>; // persisted in durable metadata; exposed as DurableConversation.pinned
shell.deleteSession(id: string): Promise<void>;
shell.revertTurn(id: string, entryId: string): Promise<DurableConversation | null>; // forks at entryId
shell.steerRun(runId: string, text: string, mode?: "steer" | "queue" | "interrupt", opts?: { attachments?, quote?, model?, thinkingLevel? }): Promise<void>;
shell.takeQueued(id?: string): Promise<QueuedMessage[]>; // takes a waiting message off the queue; without an id, those a stopped run left
shell.stopRun(runId?: string): Promise<void>;

// Workspace git helpers (wrap /api/workspace/git/* and refresh state.gitDiff):
shell.gitStage(paths: string | string[]): Promise<any>;
shell.gitUnstage(paths: string | string[]): Promise<any>;
shell.gitDiscard(paths: string | string[]): Promise<any>;
shell.gitCommit(message: string, opts?: { stageAll?: boolean }): Promise<any>;
```

Endpoints (all new mutating endpoints enforce same-origin + loopback/auth guard):
- `PATCH /api/durable/conversations/<id>` (`{ title }`)
- `POST /api/durable/conversations/<id>/archive` (`{ archived?: boolean }`)
- `POST /api/durable/conversations/<id>/pin` (`{ pinned?: boolean }`)
- `DELETE /api/durable/conversations/<id>`
- `POST /api/durable/conversations/<id>/fork` (`{ entryId }`)
- `POST /api/chat/steer` (`{ runId, text, mode: "steer" | "queue" | "interrupt", quote?, attachments?, model?, thinkingLevel? }`). An agent that takes no message while it works, as one-shot `pig`, gets it as the next message when its run ends; the answer then has `mode: "queue"` and the chat's `queue`. `404` means the run is over and nothing was sent.
- `POST /api/chat/stop` (`{ runId?, take? }`). What waits behind the run is returned, not sent. With `take: true` the answer holds it as `taken`, and it is the caller's alone.
- `GET /api/chat/queue?conversationId=<id>` (or `sessionPath=<path>`), `POST /api/chat/queue` (`{ conversationId | sessionPath, take: "<message id>" | "returned" }`): what waits in a chat, and taking it back. Whoever takes a message has it; `taken` is empty for everyone after.
- `GET /api/chat/stream?runId=<id>`: follows a run that is under way, from its start. `404` once it is over.

A run in a saved conversation goes on when its page leaves. `GET /api/durable/conversations/<id>/entries` answers `live`: `{ runId?, entryId?, queued, returned, rev }`, where `entryId` is the message the run answers. `ShellState.queued` and `ShellState.returned` hold the same for the shown chat. The run's stream tells `queue` (the same fields, a larger `rev` is newer) and, before it ends, `next` (`{ runId, entryId, message }`) when a waiting message follows.

Example:
```ts
await shell.archiveSession(conv.id, true);
await shell.steerRun(state.activeRunId!, "Skip tests for now", "steer");
```

## 5. Static Plugin Assets & CSP-Safe Skin Stylesheets

- Place static files (fonts, images, licence texts) under `<pluginDir>/assets/`.
- Served at `GET /plugins/<pluginName>/assets/<relPath>` (matches either `package.json` `name` or plugin directory name) with content types (`font/woff2`, `font/ttf`, `image/svg+xml`, `text/plain`, etc.), `Cache-Control: public, max-age=3600`, and `X-Content-Type-Options: nosniff`. Path traversal and symlink escapes outside `assets/` are refused.
- Helper: `shell.pluginAssetUrl(pluginName: string, assetPath: string): string`.
- `registerSkin({ css })` applies stylesheets via `new CSSStyleSheet()` + `document.adoptedStyleSheets` (falling back to `<style nonce="...">` copying the page script nonce), so skin CSS works under Chord's strict `style-src` CSP without loosening the policy.

Example:
```ts
const fontUrl = shell.pluginAssetUrl("@pig-roam/skin-opencode", "Inter.woff2");
registerSkin({
  id: "opencode",
  label: "OpenCode",
  css: `@font-face { font-family: "Inter"; src: url("${fontUrl}") format("woff2"); }`,
});
```

## 6. Integrated PTY Terminal

### Shell Actions & Types
```ts
export interface TerminalInfo {
  id: string;
  cwd: string;
  shell?: string; // resolved shell binary actually started
  cols: number;
  rows: number;
  createdAt: string;
}

export interface OpenTerminalResult {
  id: string;
  wsUrl: string; // includes single-use ?ticket=<token>
  terminal: TerminalInfo;
}

shell.openTerminal(opts?: { cwd?: string; cols?: number; rows?: number }): Promise<OpenTerminalResult>;
shell.closeTerminal(id: string): Promise<void>;
shell.resizeTerminal(id: string, cols: number, rows: number): Promise<void>;
shell.listTerminals(): Promise<{ supported: boolean; reason?: string; terminals: TerminalInfo[]; max: number; home?: string }>;
```
- **Endpoints:**
  - `GET /api/terminals` — returns `{ supported, reason?, terminals, count, max }`. On Windows, `supported` is `false` (ConPTY not yet implemented) and `POST /api/terminals` returns `501 Not Implemented`.
  - `POST /api/terminals` (`{ cwd?, cols?, rows? }`) — spawns a Unix PTY (`setsid` process group), returns `{ id, terminal, ticket, wsUrl }`. Returns `400` on malformed JSON (empty body is allowed).
  - `GET /api/terminals/<id>/ws?ticket=<token>` — WebSocket carrying raw PTY bytes (binary frames both ways, 1 MiB read limit) plus JSON resize control messages (`{"type":"resize","cols":N,"rows":M}` on text frames).
  - `POST /api/terminals/<id>/resize` (`{ cols, rows }`) — HTTP resize fallback.
  - `DELETE /api/terminals/<id>` — kills the PTY process group and closes the WebSocket.
- **Threat model & guards:**
  - **Cross-site WebSocket hijacking (CSWSH):** browsers do not apply CORS to WebSocket upgrades. Both `POST /api/terminals` and `GET /api/terminals/<id>/ws` enforce `requireMutationGuard` (Host check against DNS rebinding, strict `http`/`https` same-origin `Origin` check rejecting `null` and foreign origins) plus `websocket.Upgrader.CheckOrigin`.
  - **One-time ticket:** `POST /api/terminals` issues a cryptographically random, 60 s TTL, single-use ticket that travels in the WebSocket URL query string (`?ticket=<token>`) and is consumed atomically on upgrade; missing, expired, or reused tickets return `401`. Unattached sessions are reaped automatically when their ticket expires (killing the PTY process group and freeing the slot).
  - **Loopback-only by default (`--allow-remote-terminal`):** even when `--allow-remote` is enabled, non-loopback requests to any `/api/terminals*` route are refused (`403`, `supported: false` with a reason) unless the server is explicitly started with `--allow-remote-terminal`, because a remote shell bypasses the harness's tool-approval policy.
  - **Scope & non-goals (not a sandbox):** the `cwd` check constrains **only the starting directory** (symlink-resolved under the workspace root); once started, the shell runs with the user's full privileges and can `cd` anywhere. `--isolated-root` is test isolation, not a sandbox, and does not confine a running terminal. Environment is filtered to a minimal allow-list (`PATH`, `HOME`, `USER`, `SHELL`, `TERM`, `LANG`, `PIG_CODING_AGENT_DIR`, etc.). Concurrent terminals are capped (default 8; excess returns `429`), WebSocket reads are capped at 1 MiB, and every PTY process group is killed on `DELETE`, WebSocket disconnect, ticket expiry, and server shutdown.
Example:
```ts
const { supported } = await shell.listTerminals();
if (supported) {
  const { id, wsUrl } = await shell.openTerminal({ cols: 100, rows: 30 });
  const ws = new WebSocket(wsUrl);
  ws.binaryType = "arraybuffer";
  ws.onopen = () => ws.send(JSON.stringify({ type: "resize", cols: 120, rows: 40 }));
}
```
## 7. Security

Every registered HTTP route on the PiG Roam server (including `/`, `/classic`, `/p4/`, `/_chord/*`, `/chord`, `/_p4/*`, `/api/*`, and `/plugins/*`) is wrapped in `wrapAPIHostGuard`, and mutating API endpoints are additionally wrapped in `guardMutation` (`requireMutationGuard`):

1. **Host check (DNS rebinding):** Applied to **every** registered route. Loopback peers (`127.0.0.1`, `::1`) must always send a loopback `Host` (`localhost`, `127.0.0.1`, `[::1]`) or the configured `--host` value — even when `--allow-remote` is set — so a hostile page cannot DNS-rebind to loopback and bypass remote authentication.
2. **Cross-origin & WebSocket guard:** Any request with a foreign `Origin` is refused (`403`). WebSocket upgrades (including `/chord` and `/api/terminals/<id>/ws`) require an explicit same-origin `Origin` header matching `Host` (`403` otherwise), and the Chord reverse proxy only rewrites `Origin` to Chord's internal loopback origin after the incoming `Origin` has passed that check.
3. **Content-Type & Origin/Sec-Fetch-Site check (CSRF):** Mutating endpoints require `Content-Type: application/json` (or `multipart/form-data` on `/api/attachments`) and same-origin `Origin` or `Sec-Fetch-Site: same-origin` (browser requests without either are refused; `null` and non-`http(s)` origins are refused with `403`).
4. **Sign-in:** Every data or action route must be called with a valid `SignInController.AuthenticateHTTP` session, on this computer too (`Authorization: Bearer <token>`, `?p4-token=`, or `Sec-WebSocket-Protocol: p4.token.<token>`); otherwise `401`. Public exceptions for `GET`/`HEAD` (still under Host and cross-origin checks) cover only what a browser must fetch by navigation or tag without a bearer header: the HTML page shell (`/`, `/index.html`, `/classic`, `/p4`, `/p4/*`), built Chord web bundles (`/_chord/web/*`, where `/_chord/web/base` returns only the current base bundle hash JSON), jailed static plugin assets (`/plugins/<name>/assets/<relPath>`, directory listings and escapes refused), page stylesheets/fonts/favicon (`/tokens.css`, `/fonts/inter/*`, `/logo.png`), liveness (`/api/health`, returning only `{"ok":true}` to anyone but the owner), and sign-in status (`/api/signin`, which makes an `ownerLink` only for the signed-in owner on this computer). Sign-in/out routes (`/_p4/sign-in/*`, `/_p4/signed-in`, `/_p4/sign-out`) also allow their `POST` flows (8 KiB body cap; per-IP attempt limit on owner sign-in). All other `/api/*` routes, `/_chord/owner`, `/_chord/pair*`, `/chord` (WebSocket), and any non-asset `/plugins/*` route require authentication. `GET /api/runtime` redacts `ownerLink` for non-loopback peers.
5. **Remote execution opt-in (`--allow-remote-terminal`):** Non-loopback callers require `--allow-remote-terminal` for PTY terminals (`/api/terminals*`), direct shell commands (`/api/chat/shell`), workspace file mutations (`/api/workspace/file/{create,rename,delete}`), git worktree mutations (`/api/workspace/worktrees`), and selecting a workspace outside already-opened workspaces (`/api/workspace/select`).
6. **Workspace & git hardening:** File mutations and `POST /api/workspace/git/discard` (untracked removal) use `os.Root` confinement and `isDotGitSegment` (case/HFS+/NTFS `.git` rejection plus symlink verification). `git diff` and `git log` pass `--no-ext-diff --no-textconv` alongside `-c safe.bareRepository=explicit -c core.fsmonitor=false`.

### What `--allow-remote` Means

- **On this computer:** A loopback connection (`127.0.0.1`, `::1`) needs a sign-in as any other does, so another program or another person's account on the computer is not the owner. `pig-roam server` and `pig-roam start` print an owner link, and `pig-roam owner-link` makes a fresh one: it signs one browser in, once, within ten minutes. The link comes over the socket in the data directory, which only the owner's own processes reach; a program that runs as the owner can ask for one, as upstream allows. The desktop app signs its own windows in, and each start ends the sign-in of the run before. On Windows, data-directory permission checks are not enforced (`internal/base/files_windows.go:37-47`), so rely on OS account/ACL isolation when sharing a Windows host.
- **When signing in is not possible:** If PiG Roam's plugin host does not start, there are no sign-ins. PiG Roam then lets nobody in, and `/_p4/sign-in/owner/` says so.
- **Unsigned remote peer (not signed in):** Can only fetch the public page shell (`/`, `/index.html`, `/classic`, `/p4`, `/p4/*`), built web bundles (`/_chord/web/*`), jailed static plugin assets (`/plugins/<name>/assets/*`), page fonts/styles/icon (`/tokens.css`, `/fonts/inter/*`, `/logo.png`), liveness (`/api/health` → `{"ok":true}` only), and sign-in flows (`/_p4/sign-in/*`, `/_p4/signed-in`, `/_p4/sign-out`, `/api/signin` without `ownerLink`). All data and action routes — every other `/api/*`, `/_chord/owner`, `/_chord/pair*`, `/chord` WebSocket, and non-asset `/plugins/*` — return `401`.
- **Signed-in remote owner:** Only the owner can sign in via a one-time owner link (`/_p4/sign-in/owner/#<token>`). The sign-in page (served with strict nonce CSP, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`, and `Cache-Control: no-store`) stores the issued bearer token in `localStorage["p4.sign-in"]` and redirects back to `/`. PiG Roam's web shell attaches `Authorization: Bearer <token>` to every same-origin `fetch` of the page (`new URL(path, window.location.href).origin === window.location.origin`), a plugin's or a skin's own included, and to no other origin's; that covers `apiFetch`, streaming chat (`/api/chat/stream`), uploads (`/api/attachments`), session export, and built-in plugins, and redirects to `/_p4/sign-in/owner/` on `401` (preserving the return path in `sessionStorage`). Once signed in, the bearer session grants full owner control of PiG Roam's APIs — starting agent runs (`POST /api/chat/stream`), answering interactive approval/clarify prompts (`POST /api/chat/respond`), steering/stopping runs, modifying tools (`PUT /api/tools`), staging/committing/discarding via git (`/api/workspace/git/*`), managing secrets and providers (`/api/secrets`, `/api/providers`), importing backups (`POST /api/backup/import`), applying plugins (`POST /api/plugins/apply`), and stopping the runtime (`POST /api/runtime/stop`) — **regardless of `--allow-remote-terminal`**. Because agent runs and plugins can execute commands on the host, `--allow-remote-terminal` does **not** isolate a signed-in remote owner from command execution; it only additionally gates direct PTY terminals (`/api/terminals*`), `/api/chat/shell`, direct file create/rename/delete, git worktree add/remove, and arbitrary `/api/workspace/select`. On sign-out (`POST /_p4/sign-out`) or session expiry, all terminals, pending terminal tickets, and in-progress agent runs created by that sign-in are closed/cancelled without affecting those of another sign-in.
- **Session tokens, skins & transport:** Sessions are bearer tokens (`Authorization: Bearer <token>`, `?p4-token=`, or `Sec-WebSocket-Protocol: p4.token.<token>`) with a 400-day idle lifetime (`SignInIdleMS`). PiG Roam serves plain HTTP; tokens are transmitted in cleartext unless terminated behind TLS (e.g. a TLS reverse proxy or encrypted tunnel/VPN). **Skin trust model:** skins are loaded as scripts inside the PiG Roam page origin and therefore share `window` and `localStorage` with the shell — a third-party skin can read `localStorage.getItem("p4.sign-in")` directly and call any PiG Roam API as the signed-in owner. Only install skins you trust.
- **Reverse proxy on the same machine:** Traffic from a co-located reverse proxy arrives from a loopback `RemoteAddr` (`127.0.0.1` / `::1`). PiG Roam's Host guard refuses a loopback peer sending a non-loopback `Host` header by design. A proxy that rewrites `Host` to `127.0.0.1` or `localhost` does not remove the sign-in, but it does pass the owner's rights to use terminals and choose folders, which are otherwise kept from remote callers without `--allow-remote-terminal`.
## 8. Reasoning Level, Turn Timing, Context Window & Action Errors

### Reasoning Level
```ts
// On ShellState:
thinkingLevels?: string[]; // levels accepted by active harness & model; absent/empty when unsupported
thinkingLevel?: string;    // active level (synced with /api/providers defaultThinking)

// On PiGRoamShell:
shell.setThinkingLevel(level: string): Promise<void>;
```
- PiG harnesses (`pig`, `pig-*`, `oh-my-*-pig`) accept `["off","minimal","low","medium","high","xhigh","max"]` via `--thinking <level>` on `POST /api/chat/stream`. Plugin harnesses may declare `"thinkingLevels": [...]` in `harness.json`; harnesses without support omit `thinkingLevels`, and models with `thinking: false` clear `thinkingLevels` on `ShellState`.
- Example:
```ts
if (state.thinkingLevels?.length) {
  await shell.setThinkingLevel("high");
}
```

### Turn Timing & Context Window / Usage
```ts
// On ModelInfo (ShellState.models[]):
contextWindow?: number; // parsed from provider/CLI model catalogue; absent when unknown
// On ShellState:
contextUsage?: { used: number; window: number }; // requires both numeric used >= 0 and window > 0 in a context_usage event or message_end.contextUsage
sessionTokens?: { input?: number; output?: number; cacheRead?: number; cacheWrite?: number }; // cumulative tokens reported by message_end events in the active session; absent when the harness emits no usage

// On ChatMessage:
durationMs?: number; // wall-clock milliseconds from run start (or previous message_end) to message_end; absent for historical messages
```
- **Current harness support for `contextUsage`:** **none yet.** Shipped PiG (`pig`, `pig-*`, `oh-my-*-pig`) JSON stream mode does not currently emit `context_usage` or `message_end.contextUsage` (and PiG Roam does not guess it from `max_tokens` or token sums), so skins should omit context-usage rings/meters until a harness emits that event. `sessionTokens` accumulates real `message_end.tokens` when emitted and resets when switching sessions.
- **Durable tool timing replay:** persisted durable assistant turns store and replay `startedAt`, `endedAt`, and `durationMs` on every tool call (`DurableToolCallView`).
- **Harness banner race:** `ShellState.missingHarness` stays `null` until `/api/fleet` finishes loading once (`harnessesLoaded`), and re-resolves after `syncWebScripts` registers skins.
### Action Error Contract
`archiveSession`, `deleteSession`, `renameSession`, `respondApproval`, `respondClarify`, `respondForm`, `gitStage`, `gitUnstage`, `gitDiscard`, `gitCommit`, and `setThinkingLevel` reject their returned `Promise` with an `Error` containing the server's readable message (or validation message) on failure. Skins should show success/error toasts **after** awaiting the promise.

## 9. Session Lifecycle, Attachments, Files, Worktrees, Shell, Projects & Preferences

### Session State & Lifecycle
```ts
// On ShellState (all optional; absent when unknown):
loadingSession?: boolean;   // true while selectDurableConversation / selectSession is fetching entries
sessionStartedAt?: string;  // ISO timestamp from DurableConversation.createdAt or SessionInfo.updatedAt
parentSessionId?: string;   // parent durable conversation ID when viewing a forked conversation

// On PiGRoamShell:
shell.forkSession(sessionId: string, entryId?: string): Promise<DurableConversation | null>; // defaults entryId to latest entry
shell.exportSession(sessionId: string, format?: "markdown" | "json"): Promise<string>;       // GET /api/durable/conversations/:id/export
```

### File Attachments (File References), Context Snippets & Quote on `sendPrompt`
```ts
shell.uploadAttachment(file: File, opts?: { onProgress?: (pct: number) => void }): Promise<{
  id: string; name: string; path: string; mime: string; size: number; createdAt: string;
}>;
// Extended opts on shell.sendPrompt(prompt, opts):
attachments?: Array<{ id?: string; name?: string; path?: string; mime?: string }>;
contextSnippets?: Array<{ path: string; startLine?: number; endLine?: number; text: string }>;
quote?: { messageId?: string; text: string };
```
- `POST /api/attachments` (`multipart/form-data`, max 25 MiB, requires `Origin` or `Sec-Fetch-Site: same-origin` plus `guardMutation`) stores the file under `<dataDir>/attachments/` (cleaned on server start; refuses if no persistent data dir is configured). Unknown attachment IDs in `POST /api/chat/stream` are dropped.
- **Note on image attachments:** For PiG harnesses (`pig`, `pig-*`, `oh-my-*-pig`), uploaded image attachments (`image/*`) are passed as `@<server-path>` positional `FileArgs` after `--` so PiG's `ProcessCLIFileArguments` loads them into multimodal vision content blocks, while `[Attachment: <name> (<server-path>)]` preserves file references for non-PiG harnesses and durable history.

### Workspace File Mutations, Git Worktrees & Projects
```ts
shell.createFile(relPath: string, content?: string, opts?: { overwrite?: boolean }): Promise<{ ok: boolean; path: string }>;
shell.renameFile(fromPath: string, toPath: string, opts?: { overwrite?: boolean }): Promise<{ ok: boolean; path: string }>;
shell.deleteFile(relPath: string): Promise<void>;
shell.listWorktrees(cwd?: string): Promise<Array<{ path: string; head?: string; branch?: string; bare?: boolean }>>;
shell.createWorktree(opts: { path: string; branch?: string; base?: string; cwd?: string }): Promise<{ path: string; worktrees: Array<{ path: string; head?: string; branch?: string; bare?: boolean }> }>;
shell.removeWorktree(path: string, opts?: { force?: boolean; cwd?: string }): Promise<void>;
shell.listProjects(): Promise<Array<{ path: string; name: string; lastUsed?: string }>>;
shell.selectProject(path: string): Promise<string>;
shell.removeProject(path: string): Promise<void>;
```
- File mutations take no `cwd` parameter and execute through `*os.Root` (`os.OpenRoot`) on the active workspace, rejecting symlinks, `..`, existing targets (unless `overwrite: true`, returning `409`), and all git `.git` variants (`is_hfs_dotgit`/`is_ntfs_dotgit` after symlink resolution). Worktrees accept only a single sibling directory name directly beside the repository root. Every git invocation passes `-c safe.bareRepository=explicit -c core.fsmonitor=false`.

### Local Shell Command, Provider Connect & Reload
```ts
shell.runShellCommand(cmd: string, opts?: { cwd?: string }): Promise<{ command: string; cwd: string; output: string; exitCode: number }>;
shell.connectProvider(secretKey: string, apiKey: string): Promise<void>; // POST /api/secrets (guardMutation; secret key/value only, no base URL) + refreshData
shell.reloadServer(): Promise<any>;                                      // POST /api/plugins/apply (guardMutation) + refreshData
```
- `POST /api/chat/shell` enforces `Content-Type: application/json`, `Origin`/`Sec-Fetch-Site: same-origin`, loopback-only execution unless `--allow-remote-terminal` is set, `resolveTerminalCWD` jail, `buildTerminalEnv()`, process-group kill on timeout (30 s default), 64 KiB output cap with `[output truncated]`, concurrency cap (4, excess returns `429`), and persists to the active durable conversation as a non-user `pig-roam.shell` entry.

## 10. Streaming Telemetry, Todos, Compaction State & Management Routes (`#27`)

### Stream Projections & Telemetry
- `TokenUsage` includes optional `uncachedInput` and `totalPromptTokens`; `ChatMessage` includes measured `decodeMs` (from first output token to `message_end`) and `tps` (`output / (decodeMs/1000)`), and `ShellState.telemetry` surfaces `{ decodeMs, tps, cacheHitRate }`.
- `ShellState.todos` projects `todos_update` events as well as `TodoWrite` / `todo_write` / `update_plan` tool calls.
- `ShellState.compactionState` tracks `"queued" | "running" | "idle"` across `compaction_queued`, `compaction_start`, and `compaction` / `compaction_end` events.

### Endpoints & Shell Helpers (all `AudienceOwner` + `guardMutation` on mutations)
- **Remote invites:** `shell.createRemoteInvite(opts?)`, `shell.cancelRemoteInvite(id)`, `shell.listRemoteInvites(workspace?)` wrapping `/api/things/invites`.
- **MCP & Skills:** `GET /api/mcp/servers` (secrets redacted), `POST /api/mcp/servers/:id/toggle`, `GET /api/skills` -> `shell.getMcpServers()`, `shell.listConnectors()`, `shell.toggleMcpServer()`, `shell.getSkills()`, `ShellState.{mcpServers, skills}`.
- **Background runs & Logs:** `GET /api/runs`, `POST /api/chat/background`, `GET /api/logs`, `GET /api/logs/stream` -> `shell.listBackgroundJobs()`, `shell.backgroundRun()`, `shell.getLogs()`, `ShellState.backgroundJobs`.
- **Preferences, Feedback, Schedules, Rewind, Resources, Config:**
  - `GET/PUT /api/prefs` -> `shell.getNotificationPrefs()`, `shell.setNotificationPrefs()`
  - `GET/POST /api/feedback` -> `shell.submitFeedback()`
  - `GET/POST /api/schedules`, `DELETE /api/schedules/:id`, `POST /api/schedules/:id/run` -> `shell.listSchedules()`, `shell.saveSchedule()`, `shell.deleteSchedule()`, `shell.runScheduleNow()`
  - `POST /api/durable/conversations/:id/rewind` -> `shell.editMessageRewind()`
  - `GET /api/system/resources` -> `shell.getSystemResources()`, `ShellState.systemResources`
  - `GET/PUT /api/config`, `POST /api/config/open` -> `shell.getConfigFile()`, `shell.openConfigFile()`, `shell.saveConfigFile()`
