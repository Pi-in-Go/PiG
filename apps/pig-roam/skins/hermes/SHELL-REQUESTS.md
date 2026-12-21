# Shell API Requests for `@pig-roam/skin-hermes`

Items previously requested for interactive approvals/clarify/forms, session mutations/steer, git review helpers, static plugin assets, CSP-safe skin stylesheets, server-backed session pinning (`pinSession`), integrated PTY terminal WebSocket (`openTerminal`/`listTerminals`/`resizeTerminal`/`closeTerminal`), `TerminalInfo.shell`, per-tool-call `startedAt`/`endedAt`, `ShellState.sessionStartedAt`, `ShellState.loadingSession`, `ShellState.parentSessionId`, `ShellState.contextUsage` (rendered when a harness emits it), `shell.forkSession`/`shell.exportSession`, `shell.uploadAttachment` (file references) + `contextSnippets`/`quote` on `sendPrompt`, `shell.createFile`/`shell.renameFile`/`shell.deleteFile`, `shell.listWorktrees`/`shell.createWorktree`/`shell.removeWorktree`, and `shell.listProjects`/`shell.selectProject`/`shell.removeProject` were shipped in PiG Roam's shell API (`docs/skin-shell-api.md` §1–§9) and are now adopted by this skin.

The following requests remain open:

## 1. Subagent Spawn Trees, Live Context-Usage Emission, and Token/TPS Telemetry
- **Requested API**: Harness emission of `context_usage` / `message_end.contextUsage` (with optional category `breakdown?: Record<string, number>`); `ShellState.subagents?: SubagentRun[]`; `ShellState.telemetry?: { tps?: number; cacheHitRate?: number }`.
- **Why**: The skin now wires `ShellState.contextUsage`, but shipped PiG JSON stream harnesses do not yet emit `context_usage` events, and live subagent spawn trees and TPS/cache hit-rate telemetry are not yet exposed by PiG Roam harnesses.
- **Blocked rows**: `shell:statusbar:context-usage` (wired, awaiting harness emission), `shell:statusbar:cache-tps`, `shell:statusbar:agents`, `composer:status-stack:subagents`, `overlays:agents:spawn-tree`.

## 2. Multimodal Image Attachments & In-Place Edit Rewind
- **Requested API**: Multimodal image payload channel on `shell.sendPrompt()` (beyond `[Attachment: <name> (<path>)]` file references, which require a PiG CLI multimodal stdin/file-image protocol); `shell.editMessageRewind()` for in-place user message edit + rewind without creating a separate branch.
- **Why**: `shell.uploadAttachment` now backs file-reference attachments, while true vision/image-paste prompts (`composer:input:paste-image`) and in-place edit rewind (`chat-transcript:entry:user-edit-inline`) remain pending harness/shell support.

## 3. Live Logs, Skills/MCP Lists, Approval Mode, and System Resources
- **Requested API**: `shell.getLogs()` / SSE log stream (`shell:layout:logs-pane`, `overlays:command-center:system`); `shell.getSkills()` / `shell.getMcpServers()` (`pages:capabilities:skills`, `pages:capabilities:connectors-mcp`); `ShellState.approvalMode` (`settings:tab:safety`, `shell:statusbar:approval-mode`); `ShellState.systemResources` (`shell:statusbar:system-resources`).
- **Why**: Skin controls are only rendered when backed by real PiG Roam shell APIs; these surfaces stay unrendered or partial until the shell exposes them.
