# Shell API Requests for `@pig-roam/skin-opencode`

The PiG Roam Skin Shell API (`docs/skin-shell-api.md` §1–§9) now provides interactive approval/question/form docks, structured transcript fields, session mutations (`pinSession`, `renameSession`, `archiveSession`, `deleteSession`, `compactSession`, `revertTurn`, `forkSession`, `exportSession`, `steerRun`), file attachment references (`uploadAttachment`, `sendPrompt.{attachments,contextSnippets,quote}`), workspace git & file helpers (`createFile`, `renameFile`, `deleteFile`, `listWorktrees`, `createWorktree`, `removeWorktree`), projects (`listProjects`, `selectProject`, `removeProject`), local shell commands (`runShellCommand`), provider connect & reload (`connectProvider`, `reloadServer`), static plugin assets (`shell.pluginAssetUrl`), CSP-safe `registerSkin({ css })`, and integrated PTY terminals (`openTerminal`, `resizeTerminal`, `closeTerminal`, `listTerminals`).

The initial-boot `missingHarness` banner race (formerly §A.1) is fixed in the host shell and confirmed banner-free in browser tests.

## A. Owner Decision (CSP)

### 1. CSP `'wasm-unsafe-eval'` for Upstream WASM Terminal (`ghostty-web`)
- **Requested directive**: Add `'wasm-unsafe-eval'` to `script-src` in PiG Roam/Chord's `Content-Security-Policy` header if upstream's `ghostty-web` (`ghostty-vt.wasm`) is desired instead of pure-JS `@xterm/xterm@6.0.0`.
- **Why**: Upstream `opencode-v2.4.3` uses `ghostty-web`, which requires `WebAssembly.compile`/`WebAssembly.instantiate`. Currently `@pig-roam/skin-opencode` runs real `@xterm/xterm@6.0.0` + `addon-fit` + `addon-webgl` with 0 CSP violations.

## B. Session Header & Composer Missing Shell Data (Confirmed Absent in `docs/skin-shell-api.md`)

- **Context usage pill (`2k`)** (`session:widget:context-pill`): Confirmed in `docs/skin-shell-api.md` §8 (`:260, :266`) that `ShellState.contextUsage?: { used: number; window: number }` exists in the type, but shipped PiG harnesses emit **no** `context_usage` / `message_end.contextUsage` event yet. Request: emit `context_usage` from PiG harnesses so `ShellState.contextUsage` is populated.
- **Agent selector chip (`build`)** (`composer:widget:agent-chip`): Confirmed absent from `docs/skin-shell-api.md` — no `ShellState.agents` or `shell.setAgent` exists. Request: `ShellState.agents?: Array<{ id: string; name: string; color?: string }>`, `ShellState.activeAgent?: string`, and `shell.setAgent(agentId: string): Promise<void>`.
- **Multimodal image attachments**: `uploadAttachment` passes file references (`[Attachment: <name> (<server-path>)]`) because PiG CLI invokes `-p --mode json --no-stdin -- <prompt>` as plain text. Multimodal inline image vision requires a PiG CLI multimodal stdin/image protocol.

## C. 12 Remaining Inventory Rows Blocked on Shell API (One Line Each)

1. `session:widget:todo-pill`: `ShellState.todos?: Array<{ id: string; content: string; status: "pending" | "in_progress" | "completed" }>`.
2. `session:widget:activity-chips`: `ShellState.backgroundJobs?: Array<{ id: string; label: string; kind: "shell" | "subagent"; status: "running" | "done" | "failed" }>`.
3. `session:command:session-background`: `shell.backgroundRun(runId: string): Promise<void>`.
4. `session:transcript-entry:assistant-events-group`: `ChatMessage.kind = "events"` with `events?: Array<{ id: string; label: string; status: string }>` on `ShellState.messages`.
5. `session:widget:subagent-bar`: `ShellState.subagentStatus?: { agent: string; state: "running" | "done" | "error" }` (`parentSessionId` is now on `ShellState`).
6. `session:transcript-entry:assistant-subagent-group`: `ChatMessage.subagentCalls?: Array<{ id: string; agent: string; childSessionId: string; status: string }>`.
7. `session:tool-card:tool-subagent`: `ToolCallItem.childSessionId` populated on live/saved subagent calls + `shell.openChildSession(childId: string): Promise<void>`.
8. `session:tool-card:tool-skill`: `ToolCallItem.skillName?: string` (or `kind: "skill"`) when a harness loads a skill.
9. `session:transcript-entry:compaction-queued`: `ShellState.compactionState?: "queued" | "running" | "idle"`.
10. `session:dock:websearch-dock`: `PendingRequest.kind = "websearch"` with `providers?: Array<{ id: string; name: string }>` and `shell.respondWebSearch(id, providerId)`.
11. `session:command:mcp-and-autoaccept`: `ShellState.mcpServers?: Array<{ id: string; name: string; connected: boolean }>`, `shell.toggleMcpServer(id, enabled)`, and `shell.setAutoApprove(enabled: boolean)`.
12. `settings:screen:settings-notifications`: `shell.getNotificationPrefs()` / `shell.setNotificationPrefs(prefs)` persisted on server.
