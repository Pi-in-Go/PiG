# Shell API Requests for `@pig-roam/skin-dsh`

Every displayed figure or interactive control in `@pig-roam/skin-dsh` requires real backing data or actions from PiG Roam's shell API. Controls that cannot be backed by the shell are omitted rather than stubbed.

## 1. Unambiguous Cache-Hit Denominator & Decode Speed (`tok/s`)
- **Requested API**: Separate `uncachedInput` (or `totalPromptTokens`) on `TokenUsage` (since `internal/harness/runner.go` currently maps both uncached `input_tokens` and total `prompt_tokens` into `TokenUsage.input`), plus decode-only duration (`decodeMs`) for `tok/s`.
- **Note**: `ShellState.contextUsage` (`{ used, window }`) is now supported and used directly for the context ring.
- **Blocked rows**: `chat-transcript:widget:chat-stats-pills-and-dialogs`, `tool-cards-and-trajectory:widget:trajectory-timeline-waterfall`.

## 2. Permission Preset & Plan Mode on `sendPrompt`
- **Requested API**: Extend `shell.sendPrompt(prompt, opts)` with optional `permissionPreset?: "workspace-write" | "read-only" | "full-access"` and `planMode?: boolean` (reasoning level is now supported via `ShellState.thinkingLevels` / `shell.setThinkingLevel`).
- **Blocked rows**: `composer-and-interactions:widget:permission-preset-seat`, `composer-and-interactions:widget:plan-mode-seat-and-placeholder`, `settings-plugins-schedules:settings:settings-agent-presets`.

## 3. Message Feedback (Like/Dislike)
- **Requested API**: `shell.submitFeedback(messageId, rating, comment?)` (session export is now supported via `shell.exportSession(sessionId, format)` and wired in `conversation.ts` and `sidebar.ts`).
- **Blocked rows**: `chat-transcript:widget:message-feedback-like-dislike-dialog`.

## 4. Automation Schedules Persistence & Execution
- **Requested API**: `shell.listSchedules()`, `shell.saveSchedule(task)`, `shell.deleteSchedule(id)`, `shell.runScheduleNow(id)`.
- **Blocked rows**: `settings-plugins-schedules:panel:schedule-task-manager-page-and-tab`.

## 5. Multimodal Image Attachments (Vision Payload)
- **Requested API**: Inline multimodal image attachment delivery to the harness (file reference uploads via `shell.uploadAttachment` and `attachments` / `contextSnippets` / `quote` on `shell.sendPrompt` are now supported and wired in `conversation.ts`; `pig` CLI currently accepts text prompts only, so vision-image uploads remain blocked).
- **Blocked rows**: `composer-and-interactions:widget:attachments-rail-upload-and-limits` (image thumbnails & byte/count vision limits).

## 6. Context Occupancy Breakdown & Agent Todos Projections
- **Requested API**: `ShellState.contextBreakdown?: { system: number; tools: number; messages: number; window: number }` and `ShellState.todos?: Array<{ content: string; status: "pending" | "in_progress" | "completed" }>`.
- **Blocked rows**: `composer-and-interactions:widget:context-occupancy-meter-popover`, `composer-and-interactions:widget:todo-panel-dock`.


## 7. Remote Connection QR Pairing, Plugin Market & Account Settings
- **Requested API**: `shell.createRemoteInvite()`, `shell.cancelRemoteInvite()`, `shell.openConfigFile()`, `shell.searchPluginMarket(q)`, `shell.listConnectors()`, `shell.listBackgroundJobs()`, `shell.getQuotaNotice()`.
- **Blocked rows**: `settings-plugins-schedules:settings:settings-remote-connection-qr-pairing`, `settings-plugins-schedules:settings:settings-language-selector`, `settings-plugins-schedules:settings:settings-account-and-notifications`, `settings-plugins-schedules:settings:settings-data-session-log-upload`, `settings-plugins-schedules:panel:plugin-market-discover-tab`, `settings-plugins-schedules:widget:connector-accounts-and-mcp-status`, `right-sidebar-and-panels:widget:background-jobs-panel-and-stream`, `chat-transcript:notice:live-quota-notice-host`.
