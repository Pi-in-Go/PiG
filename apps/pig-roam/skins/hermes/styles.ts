// Scoped stylesheet for the Hermes Desktop skin (`[data-skin="hermes.desktop"]`).
// Matches upstream geometry, typography, colours, radii, shadows, and responsive rules
// from apps/desktop/src/styles.css, titlebar.ts, layout-constants.ts, and sidebar/chat components.

export const HERMES_SKIN_CSS = `
[data-skin="hermes.desktop"] {
  font-family: var(--dt-font-sans);
  font-size: 16px;
  color: var(--dt-foreground);
  background: var(--dt-background);
}

[data-skin="hermes.desktop"] body {
  font-family: var(--dt-font-sans);
  font-size: 13px;
  line-height: 1.5;
  background: var(--dt-background);
  color: var(--dt-foreground);
  margin: 0;
  overflow: hidden;
}

[data-skin="hermes.desktop"] button,
[data-skin="hermes.desktop"] input,
[data-skin="hermes.desktop"] textarea {
  font-family: var(--dt-font-sans);
}
/* ── Titlebar / Top Tab Strip (34px desktop, 44px touch) ─────────────────── */
[data-skin="hermes.desktop"] .hd-titlebar {
  display: flex;
  align-items: stretch;
  justify-content: space-between;
  gap: 0;
  height: var(--titlebar-height, 34px);
  min-height: var(--titlebar-height, 34px);
  padding: 0;
  background: var(--ui-sidebar-surface-background);
  border-bottom: 0;
  color: var(--dt-foreground);
  user-select: none;
  flex-shrink: 0;
  z-index: 30;
}

@media (pointer: coarse) {
  [data-skin="hermes.desktop"] .hd-titlebar {
    height: 44px;
    min-height: 44px;
  }
}

[data-skin="hermes.desktop"] .hd-tb-left-zone {
  width: var(--hd-left-width, 260px);
  flex-shrink: 0;
  display: flex;
  align-items: center;
  justify-content: flex-start;
  padding-left: 88px;
  background: var(--ui-sidebar-surface-background);
  box-sizing: border-box;
}

[data-skin="hermes.desktop"] .hd-tb-left-zone[data-collapsed="true"] {
  width: auto;
  padding-left: 14px;
  background: transparent;
}

[data-skin="hermes.desktop"] .hd-tb-tabs {
  flex: 1;
  min-width: 0;
  display: flex;
  align-items: stretch;
  gap: 2px;
  padding-left: 2px;
  overflow: hidden;
}

[data-skin="hermes.desktop"] .hd-pane-tab {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 100%;
  padding: 0 10px;
  border: 0;
  border-bottom: 2px solid transparent;
  background: transparent;
  color: var(--ui-text-tertiary);
  font-size: 11px;
  font-weight: 600;
  letter-spacing: 0.04em;
  text-transform: uppercase;
  cursor: pointer;
  white-space: nowrap;
  box-sizing: border-box;
}

[data-skin="hermes.desktop"] .hd-pane-tab[data-active="true"] {
  color: var(--dt-foreground);
  border-bottom-color: var(--dt-primary);
}

[data-skin="hermes.desktop"] .hd-pane-tab:hover {
  color: var(--dt-foreground);
}

[data-skin="hermes.desktop"] .hd-tb-cluster {
  display: flex;
  align-items: center;
  gap: 0;
  padding-right: 12px;
  flex-shrink: 0;
}

[data-skin="hermes.desktop"] .hd-tb-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  position: relative;
  width: var(--titlebar-control-size, 24px);
  height: var(--titlebar-control-size, 24px);
  padding: 0;
  border: 0;
  border-radius: 4px;
  background: transparent;
  color: var(--ui-text-tertiary);
  cursor: pointer;
  transition: background-color 80ms ease-out, color 80ms ease-out;
}

[data-skin="hermes.desktop"] .hd-tb-btn:hover {
  background: var(--ui-control-hover-background);
  color: var(--dt-foreground);
}

[data-skin="hermes.desktop"] .hd-tb-btn[data-active="true"] {
  color: var(--dt-foreground);
}

[data-skin="hermes.desktop"] .hd-kbd-chip {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 18px;
  height: 18px;
  padding: 0 4px;
  border: 1px solid var(--ui-stroke-tertiary);
  border-radius: 3px;
  background: var(--ui-control-hover-background);
  color: var(--ui-text-tertiary);
  font-family: var(--dt-font-kbd);
  font-size: 10px;
  line-height: 1;
}
/* ── Main Shell Grid (left rail | workspace+terminal | right rail + statusbar) */
[data-skin="hermes.desktop"] .hd-shell {
  display: flex;
  flex-direction: column;
  width: 100%;
  height: calc(100dvh - var(--titlebar-height, 34px));
  overflow: hidden;
  background: var(--dt-background);
}

[data-skin="hermes.desktop"] .hd-workspace-row {
  display: flex;
  flex: 1;
  min-height: 0;
  width: 100%;
  overflow: hidden;
  position: relative;
}

[data-skin="hermes.desktop"] .hd-workspace-row[data-flipped="true"] {
  flex-direction: row-reverse;
}

/* ── Left Sidebar (260px default, min 237px, max 360px) ───────────────────── */
[data-skin="hermes.desktop"] .hd-sidebar {
  width: var(--hd-left-width, 260px);
  min-width: 237px;
  max-width: 360px;
  flex-shrink: 0;
  display: flex;
  flex-direction: column;
  background: var(--ui-sidebar-surface-background);
  border-right: 0;
  color: var(--dt-foreground);
  overflow: hidden;
  padding: 0 10px 6px;
  box-sizing: border-box;
}

[data-skin="hermes.desktop"] .hd-sidebar-tabs {
  display: flex;
  align-items: stretch;
  gap: 4px;
  height: 28px;
  margin: 0 -10px 6px;
  padding: 0 6px;
  border-bottom: 1px solid var(--ui-stroke-quaternary);
  flex-shrink: 0;
}

[data-skin="hermes.desktop"] .hd-sidebar-blank {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  text-align: center;
  color: var(--ui-text-tertiary);
  font-size: 12px;
}

[data-skin="hermes.desktop"] .hd-sidebar-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  padding-top: 6px;
  flex-shrink: 0;
}

[data-skin="hermes.desktop"] .hd-sidebar-footer-icons {
  display: flex;
  align-items: center;
  gap: 4px;
}
[data-skin="hermes.desktop"] .hd-workspace-row[data-flipped="true"] .hd-sidebar {
  border-right: 0;
  border-left: 1px solid var(--sidebar-edge-border);
}

[data-skin="hermes.desktop"] .hd-sidebar[data-open="false"] {
  display: none;
}

[data-skin="hermes.desktop"] .hd-nav-list {
  display: flex;
  flex-direction: column;
  gap: 1px;
  margin-bottom: 8px;
}

[data-skin="hermes.desktop"] .hd-nav-btn {
  display: flex;
  align-items: center;
  gap: 8px;
  height: 28px;
  width: 100%;
  padding: 0 8px;
  border: 1px solid transparent;
  border-radius: 2px;
  background: transparent;
  color: var(--ui-text-secondary);
  font-size: 13px;
  font-weight: 500;
  line-height: 18.57px;
  text-align: left;
  cursor: pointer;
}

[data-skin="hermes.desktop"] .hd-nav-btn:hover {
  background: var(--ui-control-hover-background);
  color: var(--dt-foreground);
}

[data-skin="hermes.desktop"] .hd-nav-btn[data-active="true"] {
  background: var(--ui-control-active-background);
  border-color: var(--ui-stroke-tertiary);
  color: var(--dt-foreground);
}

[data-skin="hermes.desktop"] .hd-kbd {
  margin-left: auto;
  font-family: var(--dt-font-kbd);
  font-size: 0.6875rem;
  color: var(--ui-text-quaternary);
  letter-spacing: 0.02em;
}

[data-skin="hermes.desktop"] .hd-search-row {
  display: flex;
  align-items: center;
  gap: 4px;
  margin-bottom: 6px;
}

[data-skin="hermes.desktop"] .hd-search-box {
  display: flex;
  align-items: center;
  flex: 1;
  gap: 6px;
  height: 26px;
  padding: 0 6px;
  background: transparent;
  border: 0;
  border-radius: 4px;
  color: var(--ui-text-tertiary);
}
[data-skin="hermes.desktop"] .hd-search-box:focus-within {
  border-color: var(--dt-ring);
}

[data-skin="hermes.desktop"] .hd-search-input {
  flex: 1;
  min-width: 0;
  border: 0;
  outline: none;
  background: transparent;
  color: var(--dt-foreground);
  font-size: 0.75rem;
  font-family: var(--dt-font-sans);
}

[data-skin="hermes.desktop"] .hd-sidebar-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

[data-skin="hermes.desktop"] .hd-section-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 2px 6px;
  border: 0;
  background: transparent;
  color: var(--ui-text-tertiary);
  font-size: 0.6875rem;
  font-weight: 600;
  text-transform: uppercase;
  letter-spacing: 0.05em;
  cursor: pointer;
  width: 100%;
  text-align: left;
}

[data-skin="hermes.desktop"] .hd-section-head:hover {
  color: var(--dt-foreground);
}

[data-skin="hermes.desktop"] .hd-session-row {
  display: flex;
  align-items: center;
  gap: 7px;
  height: 28px;
  padding: 0 8px;
  border-radius: 4px;
  border: 1px solid transparent;
  background: transparent;
  color: var(--ui-text-secondary);
  font-size: 0.8125rem;
  cursor: pointer;
  width: 100%;
  text-align: left;
  box-sizing: border-box;
}

[data-skin="hermes.desktop"] .hd-session-row:hover {
  background: var(--ui-row-hover-background);
  color: var(--dt-foreground);
}

[data-skin="hermes.desktop"] .hd-session-row[data-active="true"] {
  background: var(--ui-row-active-background);
  border-color: var(--ui-stroke-tertiary);
  color: var(--dt-foreground);
}

[data-skin="hermes.desktop"] .hd-session-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  flex-shrink: 0;
  background: var(--ui-text-quaternary);
}

[data-skin="hermes.desktop"] .hd-session-dot[data-status="running"] {
  background: var(--dt-primary);
  box-shadow: 0 0 0 2px color-mix(in srgb, var(--dt-primary) 28%, transparent);
}

[data-skin="hermes.desktop"] .hd-session-dot[data-status="active"] {
  background: var(--ui-green);
}

[data-skin="hermes.desktop"] .hd-session-title {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

[data-skin="hermes.desktop"] .hd-session-meta {
  font-size: 0.6875rem;
  color: var(--ui-text-quaternary);
  flex-shrink: 0;
}

/* ── Sash Resizers ────────────────────────────────────────────────────────── */
[data-skin="hermes.desktop"] .hd-sash-v {
  width: 4px;
  margin: 0 -2px;
  cursor: col-resize;
  z-index: 15;
  flex-shrink: 0;
  background: transparent;
}

[data-skin="hermes.desktop"] .hd-sash-v:hover {
  background: color-mix(in srgb, var(--dt-primary) 35%, transparent);
}

[data-skin="hermes.desktop"] .hd-sash-h {
  height: 4px;
  margin: -2px 0;
  cursor: row-resize;
  z-index: 15;
  flex-shrink: 0;
  background: transparent;
}

[data-skin="hermes.desktop"] .hd-sash-h:hover {
  background: color-mix(in srgb, var(--dt-primary) 35%, transparent);
}

/* ── Main Center Column (Chat + Bottom Terminal Deck) ─────────────────────── */
[data-skin="hermes.desktop"] .hd-main-col {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  background: var(--ui-chat-surface-background);
  overflow: hidden;
  position: relative;
}

[data-skin="hermes.desktop"] .hd-chat-pane {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  position: relative;
  overflow: hidden;
}

/* ── Transcript Area ──────────────────────────────────────────────────────── */
[data-skin="hermes.desktop"] .hd-transcript-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 6px 24px 24px;
  scroll-behavior: smooth;
}
[data-skin="hermes.desktop"] .hd-thread-col {
  width: 100%;
  max-width: none;
  min-height: 100%;
  margin: 0;
  display: flex;
  flex-direction: column;
  gap: var(--turn-block-gap, 0.75rem);
}

[data-skin="hermes.desktop"] .hd-empty-intro {
  pointer-events: none;
  display: flex;
  flex: 1;
  width: 100%;
  min-width: 0;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  text-align: center;
  padding: 24px 32px 48px;
  box-sizing: border-box;
  color: var(--ui-text-tertiary);
}

[data-skin="hermes.desktop"] .hd-empty-wordmark {
  margin: 0 auto 4px;
  width: calc(100% - 1rem);
  font-family: var(--dt-font-sans);
  font-weight: 800;
  font-size: clamp(2.75rem, 8.2vw, 7.25rem);
  line-height: 0.9;
  letter-spacing: 0.08em;
  text-transform: uppercase;
  color: var(--dt-midground);
}
[data-theme="dark"][data-skin="hermes.desktop"] .hd-empty-wordmark {
  color: color-mix(in srgb, var(--dt-foreground) 90%, transparent);
}

[data-skin="hermes.desktop"] .hd-empty-sub {
  max-width: 34rem;
  margin: 0 auto;
  font-size: 0.875rem;
  line-height: 1.45;
  letter-spacing: -0.01em;
  color: var(--ui-text-tertiary);
}

[data-skin="hermes.desktop"] .hd-quick-prompts {
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  gap: 6px;
  margin-top: 6px;
}

[data-skin="hermes.desktop"] .hd-quick-chip {
  padding: 5px 10px;
  border: 1px solid var(--dt-border);
  border-radius: 4px;
  background: var(--dt-card);
  color: var(--ui-text-secondary);
  font-size: 0.75rem;
  cursor: pointer;
}

[data-skin="hermes.desktop"] .hd-quick-chip:hover {
  border-color: var(--dt-primary);
  color: var(--dt-foreground);
}

/* Sticky User Message Bubble */
[data-skin="hermes.desktop"] .hd-user-turn {
  position: sticky;
  top: 2px;
  z-index: 10;
  padding: 0;
}

[data-skin="hermes.desktop"] .hd-user-bubble {
  position: relative;
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 8px 36px 8px 12px;
  min-height: 36px;
  border-radius: var(--radius-xl, 3.2px);
  border: 1px solid var(--dt-user-bubble-border);
  background: var(--dt-user-bubble);
  color: var(--dt-foreground);
  font-size: var(--conversation-text-font-size, 0.8125rem);
  line-height: 1.32;
}
[data-skin="hermes.desktop"] .hd-user-bubble .hd-prose {
  font-size: calc(var(--conversation-text-font-size, 0.8125rem) * var(--chat-text-scale, 1.1));
  line-height: 1.32;
}
[data-skin="hermes.desktop"] .hd-user-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: 0.6875rem;
  color: var(--ui-text-tertiary);
}

/* Assistant Prose & Response Group */
[data-skin="hermes.desktop"] .hd-assistant-turn {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 0 0 0 12px;
}

[data-skin="hermes.desktop"] .hd-prose {
  font-size: calc(var(--conversation-text-font-size, 0.8125rem) * var(--chat-text-scale, 1.1));
  line-height: 1.5;
  color: var(--dt-foreground);
  word-break: break-word;
}

[data-skin="hermes.desktop"] .hd-prose p {
  margin: 0 0 var(--paragraph-gap, 0.7rem);
}

[data-skin="hermes.desktop"] .hd-prose p:last-child {
  margin-bottom: 0;
}

[data-skin="hermes.desktop"] .hd-prose code {
  font-family: var(--dt-font-mono);
  font-size: 0.75rem;
  padding: 1px 4px;
  border-radius: 3px;
  background: var(--ui-inline-code-background);
  color: var(--ui-inline-code-foreground);
}

[data-skin="hermes.desktop"] .hd-prose pre {
  margin: 6px 0;
  padding: 10px 12px;
  border-radius: 6px;
  border: 0;
  background: transparent;
  overflow-x: auto;
  font-family: var(--dt-font-mono);
  font-size: 12.32px;
  line-height: 20.02px;
}

[data-skin="hermes.desktop"] .hd-prose pre code {
  padding: 0;
  background: transparent;
}

[data-skin="hermes.desktop"] .hd-prose .hd-tok-kw { color: #ff7b72; }
[data-skin="hermes.desktop"] .hd-prose .hd-tok-pkg { color: #ffa657; }
[data-skin="hermes.desktop"] .hd-prose .hd-tok-fn { color: #d2a8ff; }
[data-skin="hermes.desktop"] .hd-prose .hd-tok-str { color: #a5d6ff; }
[data-skin="hermes.desktop"] .hd-prose .hd-tok-num { color: #79c0ff; }
[data-skin="hermes.desktop"] .hd-prose .hd-tok-cmt { color: #8b949e; }
[data-skin="hermes.desktop"] .hd-prose .hd-link { color: var(--dt-primary); text-decoration: underline; }

/* Markdown GFM Table */
[data-skin="hermes.desktop"] .hd-table-wrap {
  overflow-x: auto;
  margin: 8px 0;
  width: 100%;
  border: 1px solid var(--dt-border);
  border-radius: 4px;
}
[data-skin="hermes.desktop"] .hd-md-table {
  border-collapse: collapse;
  width: 100%;
  font-size: calc(var(--conversation-text-font-size, 0.8125rem) * var(--chat-text-scale, 1.1));
}
[data-skin="hermes.desktop"] .hd-md-table thead tr {
  border-bottom: 1px solid var(--dt-border);
}
[data-skin="hermes.desktop"] .hd-md-table th {
  text-align: left;
  padding: 6px 12px;
  font-weight: 500;
  color: var(--ui-text-secondary);
}
[data-skin="hermes.desktop"] .hd-md-table td {
  padding: 6px 12px;
  color: var(--dt-foreground);
}
[data-skin="hermes.desktop"] .hd-md-table tbody tr + tr {
  border-top: 1px solid var(--ui-stroke-quaternary);
}
[data-skin="hermes.desktop"] .hd-msg-actions {
  display: flex;
  align-items: center;
  gap: 4px;
  opacity: 0;
  transition: opacity 100ms ease;
}

[data-skin="hermes.desktop"] .hd-assistant-turn:hover .hd-msg-actions,
[data-skin="hermes.desktop"] .hd-assistant-turn:focus-within .hd-msg-actions {
  opacity: 1;
}
[data-skin="hermes.desktop"] .hd-icon-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 4px;
  height: 22px;
  padding: 0 5px;
  border: 0;
  border-radius: 4px;
  background: transparent;
  color: var(--ui-text-tertiary);
  font-size: 0.6875rem;
  cursor: pointer;
}

[data-skin="hermes.desktop"] .hd-icon-btn:hover {
  background: var(--ui-control-hover-background);
  color: var(--dt-foreground);
}

/* Quiet Scaffold Rows (Thinking, Folded Tool Groups, Single Tool Cards) */
[data-skin="hermes.desktop"] .hd-scaffold-group {
  display: flex;
  flex-direction: column;
  gap: var(--scaffold-block-gap, 0.25rem);
}

[data-skin="hermes.desktop"] .hd-scaffold-row {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  width: fit-content;
  max-width: 100%;
  min-height: 20px;
  padding: 0 2px;
  border: 0;
  border-radius: 4px;
  background: transparent;
  color: var(--conversation-scaffold-text);
  font-size: 12.1px;
  line-height: 18px;
  text-align: left;
  cursor: pointer;
}

[data-skin="hermes.desktop"] .hd-scaffold-row:hover {
  background: var(--ui-row-hover-background);
  color: var(--dt-foreground);
}
[data-skin="hermes.desktop"] .hd-scaffold-row[data-error="true"] {
  color: var(--dt-destructive);
}
[data-skin="hermes.desktop"] .hd-tool-section-lbl {
  margin: 0 0 4px;
  font-size: 0.65rem;
  font-weight: 500;
  text-transform: uppercase;
  letter-spacing: 0.08em;
  color: var(--ui-text-tertiary);
}
[data-skin="hermes.desktop"] .hd-tool-card {
  border: 0;
  border-radius: 4px;
  background: transparent;
  overflow: hidden;
}
[data-skin="hermes.desktop"] .hd-tool-card[data-variant="memory"] {
  border-color: color-mix(in srgb, var(--ui-purple) 45%, var(--ui-yellow));
}

[data-skin="hermes.desktop"] .hd-tool-body {
  margin-top: 4px;
  padding: 6px 8px;
  border: 1px solid var(--ui-stroke-tertiary);
  border-radius: 5px;
  font-family: var(--dt-font-mono);
  font-size: 0.7rem;
  line-height: 1.5;
  color: var(--ui-text-secondary);
  max-height: 220px;
  overflow: auto;
  white-space: pre-wrap;
  word-break: break-word;
}

[data-skin="hermes.desktop"] .hd-diff-add {
  background: var(--ui-diff-add-background);
  color: var(--ui-diff-add-foreground);
  display: block;
  padding: 0 4px;
}

[data-skin="hermes.desktop"] .hd-diff-del {
  background: var(--ui-diff-remove-background);
  color: var(--ui-diff-remove-foreground);
  display: block;
  padding: 0 4px;
}

/* System & Error Cards */
[data-skin="hermes.desktop"] .hd-system-note {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  padding: 7px 10px;
  border-radius: 5px;
  border: 1px dashed var(--dt-border);
  background: var(--dt-card);
  color: var(--ui-text-secondary);
  font-size: 0.75rem;
}

[data-skin="hermes.desktop"] .hd-error-card {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 10px 12px;
  border-radius: 5px;
  border: 1px solid color-mix(in srgb, var(--dt-destructive) 45%, transparent);
  background: color-mix(in srgb, var(--dt-destructive) 8%, var(--dt-card));
  color: var(--dt-foreground);
  font-size: 0.75rem;
}

/* Pending Approval Stack */
[data-skin="hermes.desktop"] .hd-approval-stack {
  max-width: 46rem;
  width: 100%;
  margin: 0 auto 8px;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

[data-skin="hermes.desktop"] .hd-approval-card {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 10px 12px;
  border-radius: 6px;
  border: 1px solid var(--dt-primary);
  background: var(--dt-popover);
  box-shadow: var(--shadow-md);
}

[data-skin="hermes.desktop"] .hd-approval-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

[data-skin="hermes.desktop"] .hd-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  height: 26px;
  padding: 0 10px;
  border: 1px solid var(--dt-border);
  border-radius: 0px;
  background: var(--dt-card);
  color: var(--dt-foreground);
  font-size: 0.75rem;
  font-weight: 500;
  cursor: pointer;
}

[data-skin="hermes.desktop"] .hd-btn:hover {
  background: var(--ui-control-hover-background);
}

[data-skin="hermes.desktop"] .hd-btn-primary {
  background: var(--dt-primary);
  border-color: var(--dt-primary);
  color: var(--dt-primary-foreground);
}

[data-skin="hermes.desktop"] .hd-btn-danger {
  border-color: var(--dt-destructive);
  color: var(--dt-destructive);
}

/* ── Composer Dock (Full-width with 16px insets, matching upstream) ───────── */
[data-skin="hermes.desktop"] .hd-composer-dock {
  flex-shrink: 0;
  padding: 0 11px 10px;
  background: var(--ui-chat-surface-background);
}

[data-skin="hermes.desktop"] .hd-composer-inner {
  width: 100%;
  display: flex;
  flex-direction: column;
  gap: 4px;
}
[data-skin="hermes.desktop"] .hd-status-stack {
  border: 1px solid var(--dt-border);
  border-bottom: 0;
  border-radius: 6px 6px 0 0;
  background: var(--dt-card);
  font-size: 0.75rem;
  color: var(--ui-text-secondary);
}

[data-skin="hermes.desktop"] .hd-status-stack-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 4px 10px;
  cursor: pointer;
}

[data-skin="hermes.desktop"] .hd-queue-bar {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 6px 10px;
  border: 1px solid var(--dt-border);
  border-radius: 5px;
  background: var(--dt-card);
  font-size: 0.75rem;
}

[data-skin="hermes.desktop"] .hd-composer-surface {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 5px 8px;
  border: 1px solid var(--dt-border);
  border-radius: 4.8px;
  background: var(--dt-input);
  box-shadow: 0 1px 2px color-mix(in srgb, #000 5%, transparent);
}

[data-skin="hermes.desktop"] .hd-composer-surface:focus-within {
  border-color: var(--dt-composer-ring);
}

[data-skin="hermes.desktop"] .hd-composer-attachments {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}

[data-skin="hermes.desktop"] .hd-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 6px;
  border-radius: 4px;
  border: 1px solid var(--dt-border);
  background: var(--dt-secondary);
  color: var(--dt-secondary-foreground);
  font-size: 0.6875rem;
}

[data-skin="hermes.desktop"] .hd-composer-row {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr) auto;
  align-items: center;
  gap: 6px;
}

[data-skin="hermes.desktop"] .hd-composer-textarea {
  width: 100%;
  min-height: 29px;
  max-height: 150px;
  padding: 4px 4px 4px 0;
  border: 0;
  outline: none;
  resize: none;
  background: transparent;
  color: var(--dt-foreground);
  font-family: var(--dt-font-sans);
  font-size: 14.3px;
  line-height: 21.45px;
  box-sizing: border-box;
}

[data-skin="hermes.desktop"] .hd-composer-controls {
  display: flex;
  align-items: center;
  gap: 4px;
}

[data-skin="hermes.desktop"] .hd-pill-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 24px;
  padding: 0 8px;
  border: 0;
  border-radius: 2px;
  background: transparent;
  color: var(--ui-text-tertiary);
  font-size: 12px;
  font-weight: 400;
  line-height: 16px;
  font-family: var(--dt-font-sans);
  cursor: pointer;
  white-space: nowrap;
  max-width: 180px;
}

[data-skin="hermes.desktop"] .hd-pill-btn:hover {
  background: var(--ui-control-hover-background);
  color: var(--dt-foreground);
}

[data-skin="hermes.desktop"] .hd-trigger-popover {
  position: absolute;
  left: 0;
  bottom: calc(100% + 6px);
  z-index: 45;
  min-width: 240px;
  max-width: 360px;
  max-height: 220px;
  overflow-y: auto;
  padding: 4px;
  border: 1px solid var(--dt-border);
  border-radius: 6px;
  background: var(--dt-popover);
  box-shadow: 0 8px 24px color-mix(in srgb, #000 22%, transparent);
  display: flex;
  flex-direction: column;
  gap: 1px;
}

[data-skin="hermes.desktop"] .hd-changed-files-card {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 8px 10px;
  border: 1px solid var(--ui-stroke-tertiary);
  border-radius: 5px;
  background: var(--dt-card);
  font-size: 0.75rem;
}

[data-skin="hermes.desktop"] .hd-clarify-card {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 10px 12px;
  border: 1px solid var(--dt-border);
  border-radius: 6px;
  background: var(--ui-widget-surface-background);
  font-size: 0.78rem;
}

[data-skin="hermes.desktop"] .hd-scroll-bottom-btn {
  position: absolute;
  right: 20px;
  bottom: 12px;
  z-index: 25;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 26px;
  padding: 0 10px;
  border: 1px solid var(--dt-border);
  border-radius: 13px;
  background: var(--dt-popover);
  color: var(--dt-foreground);
  font-size: 0.72rem;
  cursor: pointer;
  box-shadow: 0 4px 12px color-mix(in srgb, #000 18%, transparent);
}

[data-skin="hermes.desktop"] .hd-send-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 26px;
  height: 26px;
  padding: 0;
  border: 0;
  border-radius: 4px;
  background: var(--dt-primary);
  color: var(--dt-primary-foreground);
  cursor: pointer;
  flex-shrink: 0;
}

[data-skin="hermes.desktop"] .hd-send-btn[data-stop="true"] {
  background: var(--dt-destructive);
  color: var(--dt-destructive-foreground);
}

/* ── Bottom Terminal Deck ─────────────────────────────────────────────────── */
[data-skin="hermes.desktop"] .hd-terminal-deck {
  height: var(--hd-terminal-height, 180px);
  min-height: 100px;
  max-height: 60vh;
  flex-shrink: 0;
  display: flex;
  flex-direction: column;
  border-top: 1px solid var(--dt-border);
  background: var(--ui-terminal-surface-background);
}

[data-skin="hermes.desktop"] .hd-terminal-deck[data-open="false"] {
  display: none;
}

[data-skin="hermes.desktop"] .hd-pane-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  height: 28px;
  padding: 0 8px;
  border-bottom: 1px solid var(--ui-stroke-tertiary);
  background: var(--ui-sidebar-surface-background);
  font-size: 0.75rem;
  color: var(--ui-text-secondary);
  flex-shrink: 0;
}
[data-skin="hermes.desktop"] .hd-sash-h {
  height: 4px;
  cursor: row-resize;
  flex-shrink: 0;
  background: transparent;
}
[data-skin="hermes.desktop"] .hd-sash-h:hover {
  background: var(--dt-primary);
}
[data-skin="hermes.desktop"] .hd-term-label {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 0.72rem;
  font-weight: 600;
  color: var(--ui-text-secondary);
}
[data-skin="hermes.desktop"] .hd-term-tabs {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  margin-left: 8px;
}
[data-skin="hermes.desktop"] .hd-term-tab {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 20px;
  padding: 0 7px;
  border: 1px solid transparent;
  border-radius: 3px;
  background: transparent;
  color: var(--ui-text-tertiary);
  font-size: 0.7rem;
  cursor: pointer;
}
[data-skin="hermes.desktop"] .hd-term-tab[data-active="true"] {
  background: var(--ui-control-active-background);
  border-color: var(--ui-stroke-tertiary);
  color: var(--dt-foreground);
}
[data-skin="hermes.desktop"] .hd-term-tab-close {
  display: inline-flex;
  opacity: 0.65;
}
[data-skin="hermes.desktop"] .hd-term-tab-close:hover {
  opacity: 1;
}
[data-skin="hermes.desktop"] .hd-terminal-host {
  flex: 1;
  min-height: 0;
  position: relative;
  overflow: hidden;
  padding: 4px 6px;
  background: var(--ui-terminal-surface-background);
}
[data-skin="hermes.desktop"] .hd-term-instance {
  width: 100%;
  height: 100%;
  display: none;
}
[data-skin="hermes.desktop"] .hd-term-instance[data-active="true"] {
  display: block;
}
/* ── Right Rail (Files / Review / Preview, default 237px) ─────────────────── */
[data-skin="hermes.desktop"] .hd-right-rail {
  width: var(--hd-right-width, 237px);
  min-width: 160px;
  max-width: 420px;
  flex-shrink: 0;
  display: flex;
  flex-direction: column;
  background: var(--ui-sidebar-surface-background);
  border-left: 1px solid var(--sidebar-edge-border);
  overflow: hidden;
}

[data-skin="hermes.desktop"] .hd-workspace-row[data-flipped="true"] .hd-right-rail {
  border-left: 0;
  border-right: 1px solid var(--sidebar-edge-border);
}

[data-skin="hermes.desktop"] .hd-right-rail[data-open="false"] {
  display: none;
}

[data-skin="hermes.desktop"] .hd-tab-strip {
  display: flex;
  align-items: center;
  gap: 2px;
  height: 28px;
  padding: 0 6px;
  border-bottom: 1px solid var(--ui-stroke-tertiary);
  flex-shrink: 0;
}

[data-skin="hermes.desktop"] .hd-tab-btn {
  height: 22px;
  padding: 0 8px;
  border: 0;
  border-radius: 4px;
  background: transparent;
  color: var(--ui-text-tertiary);
  font-size: 0.75rem;
  font-weight: 500;
  cursor: pointer;
}

[data-skin="hermes.desktop"] .hd-tab-btn:hover {
  background: var(--ui-control-hover-background);
  color: var(--dt-foreground);
}

[data-skin="hermes.desktop"] .hd-tab-btn[data-active="true"] {
  background: var(--ui-control-active-background);
  color: var(--dt-foreground);
}

[data-skin="hermes.desktop"] .hd-right-body {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 6px;
  font-size: 0.75rem;
}

[data-skin="hermes.desktop"] .hd-file-row {
  display: flex;
  align-items: center;
  gap: 6px;
  height: var(--file-tree-row-height, 22px);
  padding: 0 6px;
  border-radius: 3px;
  border: 0;
  background: transparent;
  color: var(--ui-text-secondary);
  font-size: 0.75rem;
  cursor: pointer;
  width: 100%;
  text-align: left;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

[data-skin="hermes.desktop"] .hd-file-row:hover {
  background: var(--ui-row-hover-background);
  color: var(--dt-foreground);
}

[data-skin="hermes.desktop"] .hd-file-row[data-active="true"] {
  background: var(--ui-row-active-background);
  color: var(--dt-foreground);
}

/* ── Statusbar (20px footer) ──────────────────────────────────────────────── */
[data-skin="hermes.desktop"] .hd-statusbar {
  display: flex;
  align-items: stretch;
  justify-content: space-between;
  gap: 8px;
  height: var(--statusbar-height, 20px);
  min-height: var(--statusbar-height, 20px);
  padding: 0 4px;
  background: var(--ui-sidebar-surface-background);
  border-top: 0;
  box-shadow: inset 0 1px 0 var(--sidebar-edge-border);
  color: var(--ui-text-tertiary);
  font-size: 13px;
  flex-shrink: 0;
  user-select: none;
}

[data-skin="hermes.desktop"] .hd-statusbar[data-visible="false"] {
  display: none;
}

[data-skin="hermes.desktop"] .hd-sb-side {
  display: flex;
  align-items: stretch;
  gap: 2px;
  min-width: 0;
  overflow: hidden;
}

[data-skin="hermes.desktop"] .hd-sb-item {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 20px;
  padding: 0 6px;
  border: 0;
  border-radius: 0;
  background: transparent;
  color: var(--ui-text-tertiary);
  font-size: 11px;
  line-height: 16.5px;
  cursor: pointer;
  white-space: nowrap;
}
[data-skin="hermes.desktop"] .hd-sb-item:hover {
  background: var(--ui-control-hover-background);
  color: var(--dt-foreground);
}

/* ── Overlays (Settings, Command Palette, Session Switcher, Context Menu) ─── */
[data-skin="hermes.desktop"] .hd-overlay-backdrop {
  position: fixed;
  inset: 0;
  z-index: 120;
  background: rgba(0, 0, 0, 0.22);
  backdrop-filter: blur(2px);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: calc(var(--titlebar-height, 34px) + 14px);
}
[data-skin="hermes.desktop"] #pig-roam-cmdk-overlay {
  display: none !important;
}
[data-skin="hermes.desktop"] .hd-overlay-backdrop[data-hud="true"] {
  background: transparent;
  backdrop-filter: none;
  align-items: flex-start;
  padding: 12px 16px 0;
}

[data-skin="hermes.desktop"] .hd-overlay-wrap {
  position: relative;
  width: 100%;
  height: 100%;
  min-height: 0;
}
[data-skin="hermes.desktop"] .hd-overlay-card {
  position: relative;
  z-index: 130;
  width: 100%;
  height: 100%;
  background: var(--ui-chat-surface-background);
  border: 1px solid var(--ui-stroke-secondary);
  border-radius: var(--radius-xl, 3.2px);
  box-shadow: 0 0 0 1px color-mix(in srgb, var(--dt-foreground) 7%, transparent), 0 4px 16px rgba(0, 0, 0, 0.08), 0 16px 32px -24px rgba(0, 0, 0, 0.18);
  display: flex;
  flex-direction: column;
  overflow: hidden;
  color: var(--dt-foreground);
}
[data-skin="hermes.desktop"] .hd-overlay-edge-pill {
  position: absolute;
  left: 50%;
  top: 0;
  z-index: 140;
  transform: translate(-50%, -50%);
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 24px;
  padding: 0 10px;
  border-radius: 9999px;
  border: 1px solid var(--ui-stroke-secondary);
  background: var(--ui-chat-surface-background);
  color: var(--ui-text-tertiary);
  font-size: 12px;
  cursor: pointer;
  box-shadow: 0 0 0 1px color-mix(in srgb, var(--dt-foreground) 5%, transparent), 0 2px 8px rgba(0, 0, 0, 0.04);
}
[data-skin="hermes.desktop"] .hd-overlay-edge-pill:hover {
  color: var(--dt-foreground);
}
[data-skin="hermes.desktop"] .hd-settings-split {
  display: grid;
  grid-template-columns: 13rem minmax(0, 1fr);
  flex: 1;
  min-height: 0;
  overflow: hidden;
}
[data-skin="hermes.desktop"] .hd-settings-nav {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-height: 0;
  padding: 10px 10px 12px;
  background: var(--ui-sidebar-surface-background);
  overflow-y: auto;
}
[data-skin="hermes.desktop"] .hd-settings-nav-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  color: var(--ui-text-tertiary);
  flex-shrink: 0;
}
[data-skin="hermes.desktop"] .hd-nav-btn[data-active="true"] .hd-settings-nav-icon {
  color: var(--dt-foreground);
}
[data-skin="hermes.desktop"] .hd-settings-mobile-bar {
  display: none;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  height: 37px;
  padding: 0 48px 0 12px;
  border-bottom: 0;
  background: transparent;
}
[data-skin="hermes.desktop"] .hd-settings-mobile-select {
  height: 28px;
  padding: 0 4px;
  border: 0;
  border-radius: 0;
  background: transparent;
  color: var(--dt-foreground);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
}
[data-skin="hermes.desktop"] .hd-settings-main {
  flex: 1;
  min-width: 0;
  overflow-y: auto;
  padding: 22px clamp(14px, 2.67vw, 42px) 16px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}
[data-skin="hermes.desktop"] .hd-settings-form-grid {
  display: flex;
  flex-direction: column;
  gap: 12px;
  margin-top: 4px;
}
[data-skin="hermes.desktop"] .hd-settings-field-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  min-height: 32px;
}
[data-skin="hermes.desktop"] .hd-settings-field-lbl {
  font-size: 13px;
  font-weight: 500;
  color: var(--dt-foreground);
}
[data-skin="hermes.desktop"] .hd-settings-field-val {
  font-size: 13px;
  color: var(--ui-text-secondary);
  font-family: var(--dt-font-mono);
}
[data-skin="hermes.desktop"] .hd-settings-select {
  height: 30px;
  min-width: 220px;
  max-width: 100%;
  padding: 0 10px;
  border: 1px solid var(--ui-stroke-tertiary);
  border-radius: 4px;
  background: var(--ui-chat-surface-background);
  color: var(--dt-foreground);
  font-size: 13px;
}
[data-skin="hermes.desktop"] .hd-settings-sub-hdr {
  margin-top: 12px;
  font-size: 12px;
  color: var(--ui-text-tertiary);
}
[data-skin="hermes.desktop"] .hd-overlay-close-float {
  position: absolute;
  top: 8px;
  right: 12px;
  z-index: 10;
}

[data-skin="hermes.desktop"] .hd-palette-card {
  z-index: 210;
  width: min(34rem, calc(100vw - 32px));
  max-height: min(23rem, 64vh);
  background: var(--dt-user-bubble);
  border: 1px solid color-mix(in srgb, var(--dt-foreground) 6%, transparent);
  border-radius: var(--radius-xl, 3.2px);
  box-shadow: 0 2px 4px -2px rgba(0, 0, 0, 0.07), 0 8px 12px -6px rgba(0, 0, 0, 0.06), 0 20px 28px -14px rgba(0, 0, 0, 0.06);
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
[data-skin="hermes.desktop"] .hd-palette-input-wrap {
  display: flex;
  align-items: center;
  gap: 8px;
  height: 44px;
  padding: 0 12px;
  border-bottom: 1px solid var(--dt-border);
  flex-shrink: 0;
}
[data-skin="hermes.desktop"] .hd-palette-input-wrap:focus-within {
  border-bottom-color: var(--dt-primary);
}
[data-skin="hermes.desktop"] .hd-palette-list {
  flex: 1;
  overflow-y: auto;
  padding: 4px;
  display: flex;
  flex-direction: column;
  gap: 1px;
}
[data-skin="hermes.desktop"] .hd-timeline-rail {
  position: absolute;
  right: 6px;
  top: 50%;
  transform: translateY(-50%);
  z-index: 20;
  display: flex;
  flex-direction: column;
  gap: 5px;
}
[data-skin="hermes.desktop"] .hd-timeline-dot {
  width: 6px;
  height: 6px;
  padding: 0;
  border: 0;
  border-radius: 999px;
  background: var(--ui-text-quaternary);
  cursor: pointer;
}
[data-skin="hermes.desktop"] .hd-timeline-dot:hover {
  background: var(--dt-primary);
}
[data-skin="hermes.desktop"] .hd-drop-overlay {
  position: absolute;
  inset: 8px;
  z-index: 40;
  display: none;
  align-items: center;
  justify-content: center;
  border: 2px dashed var(--dt-primary);
  border-radius: 8px;
  background: color-mix(in srgb, var(--dt-background) 85%, transparent);
  color: var(--dt-foreground);
  font-size: 0.85rem;
  font-weight: 600;
  pointer-events: none;
}
[data-skin="hermes.desktop"] .hd-drop-overlay[data-active="true"] {
  display: flex;
}

[data-skin="hermes.desktop"] .hd-switcher-card {
  z-index: 220;
  width: min(19rem, calc(100vw - 32px));
  max-height: min(22rem, 64vh);
  background: var(--dt-user-bubble);
  border: 1px solid color-mix(in srgb, var(--dt-foreground) 6%, transparent);
  border-radius: var(--radius-xl, 3.2px);
  box-shadow: 0 2px 4px -2px rgba(0, 0, 0, 0.07), 0 8px 12px -6px rgba(0, 0, 0, 0.06), 0 20px 28px -14px rgba(0, 0, 0, 0.06);
  padding: 4px;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 0;
}
[data-skin="hermes.desktop"] .hd-switcher-card .hd-ctx-item {
  min-height: 24px;
  height: 24px;
  padding: 2px 8px;
}
/* Utility classes for the strict stylesheet policy. */
[data-skin="hermes.desktop"] .hd-trunc {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
[data-skin="hermes.desktop"] .hd-trunc-flex {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
[data-skin="hermes.desktop"] .hd-inline-row {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
[data-skin="hermes.desktop"] .hd-inline-muted {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  color: var(--ui-text-tertiary);
}
[data-skin="hermes.desktop"] .hd-settings-list {
  display: flex;
  flex-direction: column;
  border: 1px solid var(--dt-border);
  border-radius: 6px;
  overflow: hidden;
}
[data-skin="hermes.desktop"] .hd-settings-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 8px 12px;
  background: var(--dt-card);
  font-size: 0.78rem;
}
[data-skin="hermes.desktop"] .hd-settings-row + .hd-settings-row {
  border-top: 1px solid var(--ui-stroke-quaternary);
}
[data-skin="hermes.desktop"] .hd-settings-row-main {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
  flex: 1;
}
[data-skin="hermes.desktop"] .hd-settings-row-title {
  font-weight: 500;
  color: var(--dt-foreground);
}
[data-skin="hermes.desktop"] .hd-settings-row-detail {
  font-size: 0.72rem;
  color: var(--ui-text-tertiary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
[data-skin="hermes.desktop"] .hd-pill {
  display: inline-flex;
  align-items: center;
  height: 20px;
  padding: 0 7px;
  border-radius: 999px;
  font-size: 0.68rem;
  font-weight: 500;
  border: 1px solid var(--dt-border);
  color: var(--ui-text-secondary);
  background: var(--dt-background);
  flex-shrink: 0;
}
[data-skin="hermes.desktop"] .hd-pill[data-tone="ok"] {
  color: var(--ui-green);
  border-color: color-mix(in srgb, var(--ui-green) 40%, var(--dt-border));
}
[data-skin="hermes.desktop"] .hd-pill[data-tone="err"] {
  color: var(--dt-destructive);
  border-color: color-mix(in srgb, var(--dt-destructive) 40%, var(--dt-border));
}
[data-skin="hermes.desktop"] .hd-settings-form {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  align-items: center;
}
[data-skin="hermes.desktop"] .hd-settings-input {
  height: 28px;
  padding: 0 8px;
  border: 1px solid var(--dt-border);
  border-radius: 4px;
  background: var(--dt-input);
  color: var(--dt-foreground);
  font-size: 0.78rem;
  min-width: 140px;
  flex: 1;
}
[data-skin="hermes.desktop"] .hd-settings-err {
  padding: 8px 10px;
  border-radius: 6px;
  border: 1px solid color-mix(in srgb, var(--dt-destructive) 45%, var(--dt-border));
  background: color-mix(in srgb, var(--dt-destructive) 8%, transparent);
  color: var(--dt-destructive);
  font-size: 0.76rem;
}
[data-skin="hermes.desktop"] .hd-settings-ok {
  padding: 8px 10px;
  border-radius: 6px;
  border: 1px solid color-mix(in srgb, var(--ui-green) 45%, var(--dt-border));
  background: color-mix(in srgb, var(--ui-green) 8%, transparent);
  color: var(--ui-green);
  font-size: 0.76rem;
}
[data-skin="hermes.desktop"] .hd-card-hdr {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 0.75rem;
  font-weight: 600;
}
[data-skin="hermes.desktop"] .hd-card-hdr-lg {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 0.875rem;
  font-weight: 600;
}
[data-skin="hermes.desktop"] .hd-card-hdr-err {
  display: flex;
  align-items: center;
  gap: 6px;
  font-weight: 600;
  color: var(--dt-destructive);
}
[data-skin="hermes.desktop"] .hd-card-pre {
  margin: 0;
  padding: 6px 8px;
  border-radius: 4px;
  background: var(--dt-card);
  border: 1px solid var(--dt-border);
  font-family: var(--dt-font-mono);
  font-size: 0.72rem;
  overflow-x: auto;
}
[data-skin="hermes.desktop"] .hd-bold-sec { font-weight: 600; color: var(--ui-text-secondary); }
[data-skin="hermes.desktop"] .hd-bold { font-weight: 600; }
[data-skin="hermes.desktop"] .hd-mono-add { color: var(--ui-green); font-family: var(--dt-font-mono); }
[data-skin="hermes.desktop"] .hd-mono-del { color: var(--ui-red); font-family: var(--dt-font-mono); }
[data-skin="hermes.desktop"] .hd-mono-muted { font-family: var(--dt-font-mono); color: var(--ui-text-tertiary); overflow: hidden; text-overflow: ellipsis; }
[data-skin="hermes.desktop"] .hd-badge-run { margin-left: auto; color: var(--dt-primary); }
[data-skin="hermes.desktop"] .hd-badge-err { margin-left: auto; color: var(--dt-destructive); }
[data-skin="hermes.desktop"] .hd-text-muted { color: var(--ui-text-tertiary); }
[data-skin="hermes.desktop"] .hd-text-quat { color: var(--ui-text-quaternary); margin-left: 2px; }
[data-skin="hermes.desktop"] .hd-spin-dim { opacity: 0.5; }
[data-skin="hermes.desktop"] .hd-kbd-chips { margin-left: auto; display: inline-flex; align-items: center; gap: 3px; flex-shrink: 0; }
[data-skin="hermes.desktop"] .hd-empty-pad { padding: 16px 8px; color: var(--ui-text-tertiary); }
[data-skin="hermes.desktop"] .hd-empty-center { padding: 12px; text-align: center; font-size: 0.75rem; color: var(--ui-text-tertiary); }
[data-skin="hermes.desktop"] .hd-empty-sm { padding: 12px; color: var(--ui-text-tertiary); font-size: 0.75rem; }
[data-skin="hermes.desktop"] .hd-picker-hdr { padding: 10px 12px; border-bottom: 1px solid var(--dt-border); font-size: 0.8125rem; font-weight: 600; }
[data-skin="hermes.desktop"] .hd-settings-h3 { margin: 0; font-size: 1rem; font-weight: 600; }
[data-skin="hermes.desktop"] .hd-settings-p { margin: 0; font-size: 0.78rem; color: var(--ui-text-tertiary); }
[data-skin="hermes.desktop"] .hd-settings-p-sec { margin: 0; font-size: 0.78rem; color: var(--ui-text-secondary); }
[data-skin="hermes.desktop"] .hd-settings-ul { margin: 0; padding-left: 18px; font-size: 0.78rem; }
[data-skin="hermes.desktop"] .hd-settings-group-hdr {
  padding: 10px 8px 4px;
  font-size: 0.64rem;
  font-weight: 600;
  text-transform: uppercase;
  letter-spacing: 0.14em;
  color: var(--dt-primary);
}
[data-skin="hermes.desktop"] .hd-kb-tr { border-bottom: 1px solid var(--ui-stroke-quaternary); }
[data-skin="hermes.desktop"] .hd-kb-grp { padding: 6px 4px; color: var(--ui-text-tertiary); }
[data-skin="hermes.desktop"] .hd-kb-lbl { padding: 6px 4px; }
[data-skin="hermes.desktop"] .hd-kb-key { padding: 6px 4px; text-align: right; font-family: var(--dt-font-kbd); }
[data-skin="hermes.desktop"] .hd-subpage-h2 { margin: 0; font-size: 1.125rem; }
[data-skin="hermes.desktop"] .hd-subpage-p { margin: 4px 0 0; font-size: 0.78rem; color: var(--ui-text-tertiary); }
[data-skin="hermes.desktop"] .hd-mt-8 { margin-top: 8px; }
[data-skin="hermes.desktop"] .hd-palette-group-hdr {
  padding: 10px 10px 4px;
  font-size: 0.64rem;
  font-weight: 600;
  text-transform: uppercase;
  letter-spacing: 0.16em;
  color: var(--dt-primary);
}

[data-skin="hermes.desktop"] .hd-ctx-menu {
  position: fixed;
  z-index: 215;
  min-width: 180px;
  padding: 4px;
  background: var(--dt-popover);
  border: 1px solid var(--dt-border);
  border-radius: 6px;
  box-shadow: 0 8px 24px color-mix(in srgb, #000 22%, transparent);
  display: flex;
  flex-direction: column;
  gap: 1px;
}

[data-skin="hermes.desktop"] .hd-ctx-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  min-height: 26px;
  height: 26px;
  padding: 4px 8px;
  border: 0;
  border-radius: 4px;
  background: transparent;
  color: var(--dt-foreground);
  font-size: 12px;
  line-height: 1.25;
  cursor: pointer;
  text-align: left;
  flex-shrink: 0;
}
[data-skin="hermes.desktop"] .hd-ctx-item:hover {
  background: var(--dt-accent);
  color: var(--dt-accent-foreground);
}

[data-skin="hermes.desktop"] .hd-ctx-item[data-danger="true"] {
  color: var(--dt-destructive);
}

[data-skin="hermes.desktop"] .hd-find-bar {
  position: absolute;
  top: 8px;
  right: 16px;
  z-index: 35;
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 4px 8px;
  border: 1px solid var(--dt-border);
  border-radius: 6px;
  background: var(--dt-popover);
  box-shadow: 0 4px 14px color-mix(in srgb, #000 16%, transparent);
}

[data-skin="hermes.desktop"] .hd-toast {
  position: fixed;
  right: 16px;
  bottom: 30px;
  z-index: 205;
  padding: 8px 12px;
  border-radius: 6px;
  border: 1px solid var(--dt-border);
  background: var(--dt-popover);
  color: var(--dt-foreground);
  font-size: 0.75rem;
  box-shadow: 0 6px 20px color-mix(in srgb, #000 20%, transparent);
}

/* ── Responsive Breakpoints (< 760px overlay nav collapse, < 640px mobile) ─── */
@media (max-width: 760px) {
  [data-skin="hermes.desktop"] .hd-overlay-backdrop[data-hud="true"] {
    padding: calc(var(--titlebar-height, 34px) + 6px) 16px 0;
  }
  [data-skin="hermes.desktop"] .hd-settings-split {
    display: grid;
    grid-template-columns: 1fr;
    grid-template-rows: auto minmax(0, 1fr);
  }
  [data-skin="hermes.desktop"] .hd-settings-nav {
    display: none;
  }
  [data-skin="hermes.desktop"] .hd-settings-mobile-bar {
    display: flex;
  }
  [data-skin="hermes.desktop"] .hd-settings-main {
    padding: 6px 14px 16px;
  }
  [data-skin="hermes.desktop"] .hd-settings-field-row {
    flex-direction: column;
    align-items: stretch;
    gap: 6px;
  }
  [data-skin="hermes.desktop"] .hd-settings-select {
    min-width: 0;
    width: 100%;
  }
}

@media (max-width: 640px) {
  [data-skin="hermes.desktop"] .hd-sidebar[data-open="true"] {
    position: absolute;
    top: 0;
    bottom: 0;
    left: 0;
    z-index: 40;
    box-shadow: 0 8px 28px color-mix(in srgb, #000 32%, transparent);
  }
  [data-skin="hermes.desktop"] .hd-right-rail[data-open="true"] {
    position: absolute;
    top: 0;
    bottom: 0;
    right: 0;
    z-index: 40;
    box-shadow: 0 8px 28px color-mix(in srgb, #000 32%, transparent);
  }
  [data-skin="hermes.desktop"] .hd-pane-tab {
    max-width: 190px;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  [data-skin="hermes.desktop"] .hd-transcript-scroll {
    padding: 8px 24px 24px;
  }
  [data-skin="hermes.desktop"] .hd-empty-intro {
    padding: 24px 2px 48px;
  }
  [data-skin="hermes.desktop"] .hd-empty-wordmark {
    font-size: clamp(2.1rem, 11vw, 2.75rem);
  }
  [data-skin="hermes.desktop"] .hd-composer-dock {
    padding: 0 17px 10px;
  }
  [data-skin="hermes.desktop"] .hd-composer-textarea {
    font-size: 14.3px;
    line-height: 20px;
    min-height: 24px;
  }
  [data-skin="hermes.desktop"] .hd-pill-btn[data-hermes-model-pill="1"] span,
  [data-skin="hermes.desktop"] .hd-pill-btn[data-hermes-reasoning-pill="1"] span {
    display: none;
  }
  [data-skin="hermes.desktop"] .hd-pill-btn {
    padding: 0 4px;
  }
  [data-skin="hermes.desktop"] .hd-sash-v {
    display: none;
  }
  [data-skin="hermes.desktop"] .hd-overlay-backdrop {
    padding: calc(var(--titlebar-height, 34px) + 10px);
  }
}
[data-skin="hermes.desktop"] .hd-shell-card {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 8px 10px;
  border: 1px solid var(--dt-border);
  border-radius: 6px;
  background: var(--dt-card);
  font-family: var(--dt-font-mono);
  font-size: 0.75rem;
}
[data-skin="hermes.desktop"] .hd-shell-card-hdr {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
[data-skin="hermes.desktop"] .hd-shell-card-cmd {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
[data-skin="hermes.desktop"] .hd-shell-card-out {
  margin: 0;
  padding: 6px 8px;
  border-radius: 4px;
  background: var(--dt-background);
  border: 1px solid var(--ui-stroke-quaternary);
  font-family: var(--dt-font-mono);
  font-size: 0.7rem;
  line-height: 1.45;
  white-space: pre-wrap;
  overflow-x: auto;
}
[data-skin="hermes.desktop"] .hd-composer-surface[data-shell-mode="true"] {
  border-color: var(--dt-primary);
}
`;
