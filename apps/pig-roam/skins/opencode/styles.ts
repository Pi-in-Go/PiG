// Complete stylesheet for `@pig-roam/skin-opencode`, matching OpenCode v2.4.3 tokens and geometry.
// Scoped under `[data-skin="opencode.app"]` so clearing the skin cleanly restores PiG Roam's default UI.

export const OPENCODE_SKIN_CSS = `
[data-skin="opencode.app"] {
  font-family: var(--font-family-sans);
  font-size: 13px;
  font-weight: 440;
  line-height: 20px;
  color: var(--v2-text-text-base);
  background: var(--v2-background-bg-deep);
}

[data-skin="opencode.app"] body {
  font-family: var(--font-family-sans);
  font-size: 13px;
  font-weight: 440;
  color: var(--v2-text-text-base);
  background: var(--v2-background-bg-deep);
  margin: 0;
  overflow: hidden;
}

/* Hide default PiG Roam chrome/layout wrapper padding when skin owns full viewport */
[data-skin="opencode.app"] .oc-chrome-root {
  display: flex;
  align-items: center;
  height: 36px;
  min-height: 36px;
  padding: 0 8px;
  background: var(--v2-background-bg-deep);
  color: var(--v2-text-text-base);
  gap: 4px;
  user-select: none;
  box-sizing: border-box;
}

[data-skin="opencode.app"] .oc-chrome-root[data-hidden="true"] {
  display: none;
}

[data-skin="opencode.app"] .oc-icon {
  display: inline-block;
  vertical-align: middle;
  flex-shrink: 0;
}

/* Titlebar buttons & tab strip */
[data-skin="opencode.app"] .oc-tb-group {
  display: flex;
  align-items: center;
  gap: 2px;
  flex-shrink: 0;
}

[data-skin="opencode.app"] .oc-tb-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  height: 26px;
  min-width: 26px;
  padding: 0 7px;
  border: 0;
  border-radius: 6px;
  background: transparent;
  color: var(--v2-text-text-muted);
  font: inherit;
  font-size: 13px;
  cursor: pointer;
}

[data-skin="opencode.app"] .oc-tb-btn:hover {
  background: var(--v2-overlay-simple-overlay-hover);
  color: var(--v2-text-text-base);
}

[data-skin="opencode.app"] .oc-tb-btn[data-active="true"] {
  background: var(--v2-background-bg-layer-01);
  color: var(--v2-text-text-base);
}

[data-skin="opencode.app"] .oc-tab-strip {
  display: flex;
  align-items: center;
  gap: 2px;
  flex: 1;
  min-width: 0;
  overflow-x: auto;
  scrollbar-width: none;
}

[data-skin="opencode.app"] .oc-tab-strip::-webkit-scrollbar {
  display: none;
}

[data-skin="opencode.app"] .oc-tab {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 26px;
  max-width: 220px;
  min-width: 96px;
  padding: 0 8px;
  border: 0;
  border-radius: 6px;
  background: transparent;
  color: var(--v2-text-text-muted);
  font: inherit;
  font-size: 12.5px;
  cursor: pointer;
  flex-shrink: 0;
}

[data-skin="opencode.app"] .oc-tab:hover {
  background: var(--v2-overlay-simple-overlay-hover);
  color: var(--v2-text-text-base);
}

[data-skin="opencode.app"] .oc-tab[data-active="true"] {
  background: var(--v2-background-bg-layer-01);
  color: var(--v2-text-text-base);
}

[data-skin="opencode.app"] .oc-tab-title {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  flex: 1;
  text-align: left;
}

[data-skin="opencode.app"] .oc-tab-close {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 16px;
  height: 16px;
  border-radius: 4px;
  opacity: 0.6;
}

[data-skin="opencode.app"] .oc-tab-close:hover {
  background: var(--v2-overlay-simple-overlay-pressed);
  opacity: 1;
}

[data-skin="opencode.app"] .oc-tab-num {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 16px;
  height: 16px;
  padding: 0 3px;
  border-radius: 4px;
  background: var(--v2-background-bg-layer-02);
  color: var(--v2-text-text-base);
  font-size: 11px;
  font-weight: 530;
}

/* Main shell frame: deep canvas + inset rounded raised panel */
[data-skin="opencode.app"] .oc-shell {
  position: relative;
  display: flex;
  flex-direction: row;
  width: 100%;
  height: calc(100dvh - 36px);
  background: var(--v2-background-bg-deep);
  color: var(--v2-text-text-base);
  overflow: hidden;
  box-sizing: border-box;
  --shell-inline-inset: 8px;
  --shell-top-inset: 8px;
  --shell-bottom-inset: 8px;
}

[data-skin="opencode.app"] .oc-shell[data-no-topbar="true"] {
  height: 100dvh;
}

/* Vertical sidebar & hover-peek */
[data-skin="opencode.app"] .oc-sidebar {
  position: relative;
  flex-shrink: 0;
  height: 100%;
  background: var(--v2-background-bg-deep);
  display: flex;
  flex-direction: column;
  padding: 8px 3px 10px 11px;
  box-sizing: border-box;
  transition: width 160ms cubic-bezier(0.215, 0.61, 0.355, 1);
  z-index: 15;
}

[data-skin="opencode.app"] .oc-sidebar[data-state="closed"] {
  width: 0 !important;
  padding: 0;
  overflow: hidden;
}

[data-skin="opencode.app"] .oc-sidebar[data-peek="true"] {
  position: absolute;
  left: 0;
  top: 0;
  bottom: 0;
  width: 248px !important;
  padding: 8px 11px 10px 11px;
  background: var(--v2-background-bg-deep);
  box-shadow: var(--v2-elevation-floating);
  z-index: 40;
}

[data-skin="opencode.app"] .oc-sidebar-edge {
  position: absolute;
  left: 0;
  top: 0;
  bottom: 0;
  width: 10px;
  z-index: 35;
}

[data-skin="opencode.app"] .oc-sidebar-resize {
  position: absolute;
  right: -2px;
  top: 8px;
  bottom: 8px;
  width: 5px;
  cursor: col-resize;
  z-index: 20;
}

[data-skin="opencode.app"] .oc-sidebar-resize:hover {
  background: var(--v2-border-border-focus);
  opacity: 0.4;
}

[data-skin="opencode.app"] .oc-sidebar-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  padding: 2px 4px 8px;
}

[data-skin="opencode.app"] .oc-sidebar-action {
  display: flex;
  align-items: center;
  gap: 8px;
  height: 28px;
  width: 100%;
  padding: 0 8px;
  border: 0;
  border-radius: 6px;
  background: transparent;
  color: var(--v2-text-text-faint);
  font: inherit;
  font-size: 13px;
  cursor: pointer;
  text-align: left;
}

[data-skin="opencode.app"] .oc-sidebar-action:hover,
[data-skin="opencode.app"] .oc-sidebar-action[data-active="true"] {
  background: var(--v2-overlay-simple-overlay-hover);
  color: var(--v2-text-text-base);
}

[data-skin="opencode.app"] .oc-sidebar-list {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 2px;
  margin-top: 8px;
}

[data-skin="opencode.app"] .oc-sidebar-section-label {
  font-size: 11px;
  font-weight: 530;
  color: var(--v2-text-text-faint);
  padding: 8px 8px 4px;
}

[data-skin="opencode.app"] .oc-sidebar-footer {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding-top: 8px;
  border-top: 1px solid var(--v2-border-border-muted);
}

/* Main raised panel */
[data-skin="opencode.app"] .oc-main-host {
  flex: 1;
  min-width: 0;
  min-height: 0;
  height: 100%;
  display: flex;
  flex-direction: column;
  padding: 0 var(--shell-inline-inset) var(--shell-bottom-inset) var(--shell-inline-inset);
  box-sizing: border-box;
}

[data-skin="opencode.app"] .oc-shell[data-no-topbar="true"] .oc-main-host {
  padding-top: var(--shell-top-inset);
}

[data-skin="opencode.app"] .oc-panel {
  position: relative;
  flex: 1;
  min-height: 0;
  min-width: 0;
  height: 100%;
  display: flex;
  flex-direction: column;
  border-radius: 10px;
  background: var(--v2-background-bg-base);
  box-shadow: var(--v2-elevation-raised);
  overflow: hidden;
}

/* Project avatar square (16x16 or 18x18 rounded-sm) */
[data-skin="opencode.app"] .oc-avatar {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 18px;
  height: 18px;
  border-radius: 4px;
  background: var(--v2-background-bg-layer-02);
  border: 1px solid var(--v2-border-border-base);
  color: var(--v2-text-text-base);
  font-size: 10px;
  font-weight: 670;
  flex-shrink: 0;
  text-transform: uppercase;
}

/* Home screen: 2-column grid 256px + minmax(0, 720px), max-w 1056px */
[data-skin="opencode.app"] .oc-home-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
}

[data-skin="opencode.app"] .oc-home-grid {
  max-width: 1056px;
  margin: 0 auto;
  padding: 36px 24px 48px;
  display: grid;
  grid-template-columns: 256px minmax(0, 720px);
  gap: 32px;
  box-sizing: border-box;
}

[data-skin="opencode.app"] .oc-home-projects {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

[data-skin="opencode.app"] .oc-home-section-hdr {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 12px;
  font-weight: 530;
  color: var(--v2-text-text-faint);
  padding: 0 8px 8px;
}

[data-skin="opencode.app"] .oc-project-row {
  display: flex;
  align-items: center;
  gap: 8px;
  height: 30px;
  padding: 0 8px;
  border: 0;
  border-radius: 6px;
  background: transparent;
  color: var(--v2-text-text-muted);
  font: inherit;
  font-size: 13px;
  cursor: pointer;
  width: 100%;
  text-align: left;
}

[data-skin="opencode.app"] .oc-project-row:hover {
  background: var(--v2-overlay-simple-overlay-hover);
  color: var(--v2-text-text-base);
}

[data-skin="opencode.app"] .oc-project-row[data-active="true"] {
  background: var(--v2-background-bg-layer-02);
  color: var(--v2-text-text-base);
}

[data-skin="opencode.app"] .oc-home-util-nav {
  margin-top: 20px;
  padding-top: 12px;
  border-top: 1px solid var(--v2-border-border-muted);
  display: flex;
  flex-direction: column;
  gap: 2px;
}

[data-skin="opencode.app"] .oc-home-sessions {
  display: flex;
  flex-direction: column;
  gap: 16px;
  min-width: 0;
}

[data-skin="opencode.app"] .oc-home-search-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  height: 36px;
  padding: 0 12px;
  border-radius: 8px;
  background: var(--v2-background-bg-layer-01);
  border: 1px solid var(--v2-border-border-base);
  color: var(--v2-text-text-muted);
}

[data-skin="opencode.app"] .oc-home-search-bar input {
  flex: 1;
  min-width: 0;
  border: 0;
  outline: none;
  background: transparent;
  color: var(--v2-text-text-base);
  font: inherit;
  font-size: 13px;
}

[data-skin="opencode.app"] .oc-home-search-bar input::placeholder {
  color: var(--v2-text-text-faint);
}

[data-skin="opencode.app"] .oc-session-group {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

[data-skin="opencode.app"] .oc-session-group-title {
  font-size: 12px;
  font-weight: 530;
  color: var(--v2-text-text-faint);
  padding: 6px 8px 4px;
}

[data-skin="opencode.app"] .oc-session-row {
  display: flex;
  align-items: center;
  gap: 10px;
  height: 36px;
  padding: 0 10px;
  border: 0;
  border-radius: 6px;
  background: transparent;
  color: var(--v2-text-text-base);
  font: inherit;
  font-size: 13px;
  cursor: pointer;
  width: 100%;
  text-align: left;
}

[data-skin="opencode.app"] .oc-session-row:hover {
  background: var(--v2-overlay-simple-overlay-hover);
}

[data-skin="opencode.app"] .oc-session-row-title {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-weight: 440;
}

[data-skin="opencode.app"] .oc-session-row-project {
  font-size: 12px;
  color: var(--v2-text-text-faint);
  flex-shrink: 0;
}

[data-skin="opencode.app"] .oc-session-row-time {
  font-size: 12px;
  color: var(--v2-text-text-faint);
  flex-shrink: 0;
  font-variant-numeric: tabular-nums;
}

[data-skin="opencode.app"] .oc-home-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  padding: 72px 24px;
  text-align: center;
  gap: 12px;
  color: var(--v2-text-text-muted);
}

/* New-session Draft screen (top: 25.375%, centered max-w 680px) */
[data-skin="opencode.app"] .oc-draft-wrap {
  position: relative;
  flex: 1;
  min-height: 0;
  width: 100%;
  display: flex;
  flex-direction: column;
  align-items: center;
  padding-top: 18vh;
  padding-left: 24px;
  padding-right: 24px;
  box-sizing: border-box;
  overflow-y: auto;
}

[data-skin="opencode.app"] .oc-draft-inner {
  width: 100%;
  max-width: 680px;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 24px;
}

[data-skin="opencode.app"] .oc-draft-brand {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 12px;
  opacity: 0.72;
}

[data-skin="opencode.app"] .oc-draft-wordmark {
  font-size: 36px;
  font-weight: 670;
  letter-spacing: -0.04em;
  color: var(--v2-text-text-faint);
  user-select: none;
}

[data-skin="opencode.app"] .oc-draft-location-bar {
  width: 100%;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 4px 4px 0;
  font-size: 12px;
  color: var(--v2-text-text-muted);
}

[data-skin="opencode.app"] .oc-draft-loc-left {
  display: flex;
  align-items: center;
  gap: 12px;
}

[data-skin="opencode.app"] .oc-draft-loc-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  border: 0;
  background: transparent;
  color: var(--v2-text-text-muted);
  font: inherit;
  font-size: 12.5px;
  cursor: pointer;
  padding: 2px 6px;
  border-radius: 5px;
}

[data-skin="opencode.app"] .oc-draft-loc-btn:hover {
  background: var(--v2-overlay-simple-overlay-hover);
  color: var(--v2-text-text-base);
}

/* Session workspace: chat column + optional right side panel + optional bottom terminal */
[data-skin="opencode.app"] .oc-session-split {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: row;
  overflow: hidden;
}

[data-skin="opencode.app"] .oc-session-main {
  flex: 1;
  min-width: 0;
  min-height: 0;
  display: flex;
  flex-direction: column;
  position: relative;
}

[data-skin="opencode.app"] .oc-session-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  height: 52px;
  padding: 0 16px;
  border-bottom: 1px solid var(--v2-border-border-muted);
  background: var(--v2-background-bg-base);
  flex-shrink: 0;
}

[data-skin="opencode.app"] .oc-session-header-left {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

[data-skin="opencode.app"] .oc-session-title {
  font-size: 14px;
  font-weight: 530;
  line-height: 20px;
  margin: 0;
  color: var(--v2-text-text-base);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

[data-skin="opencode.app"] .oc-session-subtitle {
  font-size: 12px;
  line-height: 16px;
  margin: 0;
  color: var(--v2-text-text-faint);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
[data-skin="opencode.app"] .oc-session-header-right {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}

[data-skin="opencode.app"] .oc-btn-neutral {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  height: 28px;
  padding: 0 10px;
  border-radius: 6px;
  border: 0;
  background: var(--v2-background-bg-button-neutral);
  box-shadow: var(--v2-elevation-button-neutral);
  color: var(--v2-text-text-base);
  font: inherit;
  font-size: 12.5px;
  font-weight: 530;
  cursor: pointer;
}

[data-skin="opencode.app"] .oc-btn-neutral:hover {
  background: var(--v2-background-bg-layer-02);
}

[data-skin="opencode.app"] .oc-btn-accent {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  height: 28px;
  padding: 0 12px;
  border-radius: 6px;
  border: 0;
  background: var(--v2-background-bg-accent);
  color: #ffffff;
  font: inherit;
  font-size: 12.5px;
  font-weight: 530;
  cursor: pointer;
}

[data-skin="opencode.app"] .oc-btn-danger {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  height: 28px;
  padding: 0 10px;
  border-radius: 6px;
  border: 1px solid var(--v2-state-border-danger);
  background: var(--v2-state-bg-danger);
  color: var(--v2-state-fg-danger);
  font: inherit;
  font-size: 12.5px;
  font-weight: 530;
  cursor: pointer;
}

/* Timeline */
[data-skin="opencode.app"] .oc-timeline-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 20px 24px 24px;
}

[data-skin="opencode.app"] .oc-timeline {
  max-width: 792px;
  margin: 0 auto;
  display: flex;
  flex-direction: column;
  gap: 16px;
}

/* User message bubble (right-aligned, borderless layer-01 pill matching upstream) */
[data-skin="opencode.app"] .oc-msg-user-wrap {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 6px;
}

[data-skin="opencode.app"] .oc-msg-user-bubble {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  max-width: 82%;
  padding: 10px 14px;
  border-radius: 10px;
  background: var(--v2-background-bg-layer-01);
  border: 0;
  color: var(--v2-text-text-base);
  font-size: 13.5px;
  line-height: 20px;
  white-space: pre-wrap;
  word-break: break-word;
}

[data-skin="opencode.app"] .oc-msg-more {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 20px;
  height: 20px;
  border: 0;
  border-radius: 4px;
  background: transparent;
  color: var(--v2-text-text-faint);
  cursor: pointer;
  flex-shrink: 0;
}

[data-skin="opencode.app"] .oc-msg-more:hover {
  background: var(--v2-overlay-simple-overlay-hover);
  color: var(--v2-text-text-base);
}

[data-skin="opencode.app"] .oc-msg-user-meta {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
  line-height: 16px;
  color: var(--v2-text-text-faint);
}

/* Assistant text & markdown */
[data-skin="opencode.app"] .oc-msg-assistant {
  display: flex;
  flex-direction: column;
  gap: 12px;
  color: var(--v2-text-text-base);
  font-size: 13.5px;
  line-height: 21px;
}

[data-skin="opencode.app"] .oc-msg-assistant p {
  margin: 0 0 10px;
}

[data-skin="opencode.app"] .oc-msg-assistant p:last-child {
  margin-bottom: 0;
}

[data-skin="opencode.app"] .oc-msg-assistant ul {
  margin: 6px 0 10px 20px;
  padding: 0;
}

[data-skin="opencode.app"] .oc-msg-assistant li {
  margin: 6px 0;
  line-height: 21px;
}

[data-skin="opencode.app"] .oc-msg-assistant code {
  font-family: var(--font-family-mono);
  font-size: 12.5px;
  background: var(--v2-background-bg-layer-01);
  padding: 1px 5px;
  border-radius: 4px;
}

[data-skin="opencode.app"] .oc-msg-assistant pre {
  margin: 8px 0;
  padding: 10px 12px;
  border-radius: 8px;
  background: var(--v2-background-bg-layer-01);
  border: 1px solid var(--v2-border-border-muted);
  overflow-x: auto;
  font-family: var(--font-family-mono);
  font-size: 12.5px;
  line-height: 18px;
}

[data-skin="opencode.app"] .oc-msg-actions {
  display: flex;
  align-items: center;
  gap: 6px;
  color: var(--v2-text-text-faint);
}

/* Grouped context / read / thinking rows */
[data-skin="opencode.app"] .oc-group-summary {
  display: flex;
  align-items: center;
  gap: 6px;
  color: var(--v2-text-text-muted);
  font-size: 13px;
  cursor: pointer;
  background: transparent;
  border: 0;
  padding: 2px 0;
  font-family: inherit;
}

[data-skin="opencode.app"] .oc-group-summary strong {
  color: var(--v2-text-text-base);
  font-weight: 530;
}

[data-skin="opencode.app"] .oc-read-line {
  display: flex;
  align-items: baseline;
  gap: 8px;
  font-size: 13px;
  color: var(--v2-text-text-muted);
  line-height: 19px;
}

[data-skin="opencode.app"] .oc-read-line strong {
  color: var(--v2-text-text-base);
  font-weight: 530;
}

/* File-edit accordion card with inline +/- diff */
[data-skin="opencode.app"] .oc-tool-card {
  border-radius: 8px;
  border: 1px solid var(--v2-border-border-base);
  background: var(--v2-background-bg-base);
  overflow: hidden;
}

[data-skin="opencode.app"] .oc-tool-card-hdr-wrap {
  margin: 0;
  font: inherit;
}

[data-skin="opencode.app"] .oc-tool-card-hdr {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  width: 100%;
  height: 32px;
  padding: 0 12px;
  border: 0;
  background: var(--v2-background-bg-base);
  border-bottom: 1px solid var(--v2-border-border-muted);
  color: var(--v2-text-text-base);
  font: inherit;
  font-size: 12.5px;
  cursor: pointer;
}

[data-skin="opencode.app"] .oc-tool-card-path {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--v2-text-text-muted);
}

[data-skin="opencode.app"] .oc-tool-card-path strong {
  color: var(--v2-text-text-base);
  font-weight: 530;
}

[data-skin="opencode.app"] .oc-diff-stat {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-family: var(--font-family-mono);
  font-size: 12px;
  flex-shrink: 0;
}

[data-skin="opencode.app"] .oc-diff-add {
  color: var(--v2-state-fg-success);
}

[data-skin="opencode.app"] .oc-diff-del {
  color: var(--v2-state-fg-danger);
}

[data-skin="opencode.app"] .oc-diff-body {
  font-family: var(--font-family-mono);
  font-size: 12px;
  line-height: 20px;
  overflow-x: auto;
  padding: 6px 0;
  background: var(--v2-background-bg-base);
}

[data-skin="opencode.app"] .oc-diff-row {
  display: flex;
  padding: 0 12px;
  white-space: pre;
}

[data-skin="opencode.app"] .oc-session-split[data-wrap-lines="true"] .oc-diff-row {
  white-space: pre-wrap;
  word-break: break-word;
}

[data-skin="opencode.app"] .oc-diff-row[data-kind="add"] {
  background: var(--diffs-bg-add);
  border-left: 2px solid var(--v2-state-fg-success);
}

[data-skin="opencode.app"] .oc-diff-row[data-kind="del"] {
  background: var(--diffs-bg-del);
  border-left: 2px solid var(--v2-state-fg-danger);
}

[data-skin="opencode.app"] .oc-diff-ln {
  width: 28px;
  color: var(--v2-text-text-faint);
  user-select: none;
  flex-shrink: 0;
}

[data-skin="opencode.app"] .oc-diff-code {
  flex: 1;
  min-width: 0;
}

[data-skin="opencode.app"] .oc-diff-word-add {
  background: var(--diffs-bg-add-word);
  color: inherit;
  border-radius: 2px;
  padding: 0 1px;
}

[data-skin="opencode.app"] .oc-diff-word-del {
  background: var(--diffs-bg-del-word);
  color: inherit;
  border-radius: 2px;
  padding: 0 1px;
}

/* OpenCodeTheme syntax classes */
[data-skin="opencode.app"] .oc-tok-comment { color: var(--syntax-comment); font-style: italic; }
[data-skin="opencode.app"] .oc-tok-string { color: var(--syntax-string); }
[data-skin="opencode.app"] .oc-tok-keyword { color: var(--syntax-keyword); }
[data-skin="opencode.app"] .oc-tok-fn { color: var(--syntax-primitive); }
[data-skin="opencode.app"] .oc-tok-type { color: var(--syntax-type); }
[data-skin="opencode.app"] .oc-tok-constant { color: var(--syntax-constant); }
[data-skin="opencode.app"] .oc-tok-var { color: var(--syntax-variable); }
[data-skin="opencode.app"] .oc-tok-punct { color: var(--syntax-punctuation); }

/* Shell tool card */
[data-skin="opencode.app"] .oc-shell-card {
  border-radius: 8px;
  border: 1px solid var(--v2-border-border-base);
  overflow: hidden;
}

[data-skin="opencode.app"] .oc-shell-cmd {
  position: relative;
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 8px;
  padding: 10px 12px;
  background: var(--v2-background-bg-base);
  border-bottom: 1px solid var(--v2-border-border-muted);
  font-family: var(--font-family-mono);
  font-size: 12.5px;
  color: var(--v2-text-text-base);
}

[data-skin="opencode.app"] .oc-shell-out {
  position: relative;
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 8px;
  padding: 10px 12px;
  background: var(--v2-background-bg-layer-01);
  font-family: var(--font-family-mono);
  font-size: 12px;
  line-height: 18px;
  color: var(--v2-text-text-muted);
  white-space: pre-wrap;
  max-height: 240px;
  overflow-y: auto;
}

[data-skin="opencode.app"] .oc-shell-cmd code,
[data-skin="opencode.app"] .oc-shell-out code {
  background: transparent;
  padding: 0;
  font-family: inherit;
  font-size: inherit;
  color: inherit;
  flex: 1;
  min-width: 0;
}

[data-skin="opencode.app"] .oc-shell-copy {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 24px;
  height: 24px;
  border: 0;
  border-radius: 5px;
  background: transparent;
  color: var(--v2-text-text-faint);
  cursor: pointer;
  flex-shrink: 0;
}

[data-skin="opencode.app"] .oc-shell-copy:hover {
  background: var(--v2-overlay-simple-overlay-hover);
  color: var(--v2-text-text-base);
}
/* Turn diff summary */
[data-skin="opencode.app"] .oc-turn-diff {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 8px 12px;
  border-radius: 8px;
  border: 1px solid var(--v2-border-border-muted);
  background: var(--v2-background-bg-layer-01);
  font-size: 12.5px;
}

[data-skin="opencode.app"] .oc-turn-diff-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  cursor: pointer;
}

/* Composer box (rounded-xl 12px, elevated input) */
[data-skin="opencode.app"] .oc-composer-region {
  padding: 0 24px 16px;
  flex-shrink: 0;
}

[data-skin="opencode.app"] .oc-composer-box {
  position: relative;
  max-width: 792px;
  width: 100%;
  margin: 0 auto;
  border-radius: 12px;
  background: var(--v2-background-bg-layer-01);
  box-shadow: var(--v2-elevation-input);
  padding: 12px 14px 10px;
  box-sizing: border-box;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

[data-skin="opencode.app"] .oc-composer-box[data-mode="shell"] {
  border: 1px solid var(--v2-state-border-warning);
}

[data-skin="opencode.app"] .oc-composer-input {
  width: 100%;
  min-height: 28px;
  max-height: 180px;
  border: 0;
  outline: none;
  resize: none;
  background: transparent;
  color: var(--v2-text-text-base);
  font: inherit;
  font-size: 13.5px;
  line-height: 20px;
}

[data-skin="opencode.app"] .oc-composer-box[data-mode="shell"] .oc-composer-input {
  font-family: var(--font-family-mono);
  font-size: 13px;
}

[data-skin="opencode.app"] .oc-composer-input::placeholder {
  color: var(--v2-text-text-faint);
}

[data-skin="opencode.app"] .oc-composer-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

[data-skin="opencode.app"] .oc-composer-chips {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

[data-skin="opencode.app"] .oc-chip-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 24px;
  padding: 0 7px;
  border: 0;
  border-radius: 6px;
  background: transparent;
  color: var(--v2-text-text-muted);
  font: inherit;
  font-size: 12.5px;
  cursor: pointer;
}

[data-skin="opencode.app"] .oc-chip-btn:hover {
  background: var(--v2-overlay-simple-overlay-hover);
  color: var(--v2-text-text-base);
}

[data-skin="opencode.app"] .oc-send-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  border: 0;
  border-radius: 6px;
  background: var(--v2-background-bg-icon-button-contrast);
  color: var(--v2-icon-icon-inverse);
  cursor: pointer;
  flex-shrink: 0;
}

[data-skin="opencode.app"] .oc-send-btn[data-ready="true"] {
  background: var(--v2-background-bg-inverse);
  color: var(--v2-text-text-inverse);
}

/* Composer popover (@mentions / slash commands) */
[data-skin="opencode.app"] .oc-composer-popover {
  position: absolute;
  left: 0;
  right: 0;
  bottom: calc(100% + 6px);
  max-height: 240px;
  overflow-y: auto;
  border-radius: 10px;
  background: var(--v2-background-bg-base);
  box-shadow: var(--v2-elevation-floating);
  padding: 6px;
  z-index: 30;
}

[data-skin="opencode.app"] .oc-popover-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  width: 100%;
  padding: 6px 8px;
  border: 0;
  border-radius: 6px;
  background: transparent;
  color: var(--v2-text-text-base);
  font: inherit;
  font-size: 13px;
  cursor: pointer;
  text-align: left;
}

[data-skin="opencode.app"] .oc-popover-item:hover {
  background: var(--v2-overlay-simple-overlay-hover);
}

/* Composer docks (permission, question, elicitation) */
[data-skin="opencode.app"] .oc-dock-card {
  max-width: 720px;
  width: 100%;
  margin: 0 auto;
  border-radius: 12px;
  background: var(--v2-background-bg-layer-01);
  box-shadow: var(--v2-elevation-floating);
  padding: 14px 16px;
  display: flex;
  flex-direction: column;
  gap: 10px;
  box-sizing: border-box;
}

[data-skin="opencode.app"] .oc-dock-hdr {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 13.5px;
  font-weight: 530;
}

[data-skin="opencode.app"] .oc-dock-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
}

/* Right side panel & bottom terminal pane */
[data-skin="opencode.app"] .oc-side-region {
  width: 380px;
  min-width: 280px;
  max-width: 560px;
  border-left: 1px solid var(--v2-border-border-muted);
  background: var(--v2-background-bg-base);
  display: flex;
  flex-direction: column;
  flex-shrink: 0;
}

[data-skin="opencode.app"] .oc-side-tabs {
  display: flex;
  align-items: center;
  gap: 4px;
  height: 40px;
  padding: 0 10px;
  border-bottom: 1px solid var(--v2-border-border-muted);
}

[data-skin="opencode.app"] .oc-bottom-pane {
  height: 210px;
  border-top: 1px solid var(--v2-border-border-muted);
  background: var(--v2-background-bg-deep);
  display: flex;
  flex-direction: column;
  flex-shrink: 0;
}

/* Command Palette Dialog */
[data-skin="opencode.app"] .oc-overlay-scrim {
  position: fixed;
  inset: 0;
  background: var(--v2-overlay-simple-overlay-scrim);
  display: flex;
  align-items: flex-start;
  justify-content: center;
  padding-top: 150px;
  z-index: 100;
}

[data-skin="opencode.app"] .oc-palette {
  width: min(680px, calc(100vw - 32px));
  max-height: 460px;
  border-radius: 12px;
  background: var(--v2-background-bg-base);
  box-shadow: var(--v2-elevation-overlay);
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

[data-skin="opencode.app"] .oc-palette-input-row {
  display: flex;
  align-items: center;
  gap: 8px;
  height: 44px;
  padding: 0 14px;
  border-bottom: 1px solid var(--v2-border-border-muted);
  color: var(--v2-text-text-faint);
}

[data-skin="opencode.app"] .oc-palette-input {
  flex: 1;
  border: 0;
  outline: none;
  background: transparent;
  color: var(--v2-text-text-base);
  font: inherit;
  font-size: 13.5px;
}

[data-skin="opencode.app"] .oc-palette-list {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 8px;
}

[data-skin="opencode.app"] .oc-palette-group {
  font-size: 11.5px;
  font-weight: 530;
  color: var(--v2-text-text-faint);
  padding: 6px 8px 4px;
}

[data-skin="opencode.app"] .oc-palette-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  width: 100%;
  height: 34px;
  padding: 0 10px;
  border: 0;
  border-radius: 6px;
  background: transparent;
  color: var(--v2-text-text-base);
  font: inherit;
  font-size: 13px;
  cursor: pointer;
  text-align: left;
}

[data-skin="opencode.app"] .oc-palette-row:hover,
[data-skin="opencode.app"] .oc-palette-row[data-selected="true"] {
  background: var(--v2-background-bg-layer-01);
}

[data-skin="opencode.app"] .oc-kbd-group {
  display: inline-flex;
  align-items: center;
  gap: 3px;
}

[data-skin="opencode.app"] .oc-kbd {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 18px;
  height: 18px;
  padding: 0 4px;
  border-radius: 4px;
  background: var(--v2-background-bg-layer-02);
  color: var(--v2-text-text-muted);
  font-size: 11px;
  font-family: var(--font-family-sans);
}

/* Settings screen (left 240px nav rail + centered 680px content) */
[data-skin="opencode.app"] .oc-settings-screen {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: row;
  justify-content: center;
  overflow-y: auto;
  background: var(--v2-background-bg-base);
  padding: 48px 24px;
  gap: 48px;
  box-sizing: border-box;
}

[data-skin="opencode.app"] .oc-settings-nav {
  width: 220px;
  flex-shrink: 0;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

[data-skin="opencode.app"] .oc-settings-back {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  height: 30px;
  padding: 0 8px;
  margin-bottom: 14px;
  border: 0;
  border-radius: 6px;
  background: transparent;
  color: var(--v2-text-text-muted);
  font: inherit;
  cursor: pointer;
  width: fit-content;
}

[data-skin="opencode.app"] .oc-settings-back:hover {
  color: var(--v2-text-text-base);
  background: var(--v2-overlay-simple-overlay-hover);
}

[data-skin="opencode.app"] .oc-settings-search {
  display: flex;
  align-items: center;
  gap: 8px;
  height: 30px;
  padding: 0 8px;
  margin-bottom: 8px;
  color: var(--v2-text-text-faint);
}

[data-skin="opencode.app"] .oc-settings-search input {
  flex: 1;
  min-width: 0;
  border: 0;
  outline: none;
  background: transparent;
  color: var(--v2-text-text-base);
  font: inherit;
}

[data-skin="opencode.app"] .oc-settings-group-sep {
  height: 12px;
}

[data-skin="opencode.app"] .oc-settings-tab {
  display: flex;
  align-items: center;
  gap: 8px;
  height: 30px;
  padding: 0 10px;
  border: 0;
  border-radius: 6px;
  background: transparent;
  color: var(--v2-text-text-muted);
  font: inherit;
  font-size: 13px;
  cursor: pointer;
  width: 100%;
  text-align: left;
}

[data-skin="opencode.app"] .oc-settings-tab:hover {
  background: var(--v2-overlay-simple-overlay-hover);
  color: var(--v2-text-text-base);
}

[data-skin="opencode.app"] .oc-settings-tab[data-active="true"] {
  background: var(--v2-background-bg-layer-02);
  color: var(--v2-text-text-base);
}

[data-skin="opencode.app"] .oc-settings-body {
  width: min(720px, 100%);
  display: flex;
  flex-direction: column;
  gap: 16px;
}

[data-skin="opencode.app"] .oc-settings-hdr {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
}

[data-skin="opencode.app"] .oc-settings-help {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 24px;
  color: var(--v2-text-text-muted);
  text-decoration: none;
  font-size: 12.5px;
  flex-shrink: 0;
}

[data-skin="opencode.app"] .oc-settings-help:hover {
  color: var(--v2-text-text-base);
}

[data-skin="opencode.app"] .oc-settings-section-title {
  font-size: 13px;
  font-weight: 530;
  color: var(--v2-text-text-base);
  margin: 4px 0 -8px;
}

[data-skin="opencode.app"] .oc-settings-title {
  font-size: 16px;
  font-weight: 530;
  margin: 0 0 4px;
}

[data-skin="opencode.app"] .oc-settings-desc {
  font-size: 13px;
  color: var(--v2-text-text-muted);
  margin: 0;
}

[data-skin="opencode.app"] .oc-settings-card {
  border-radius: 10px;
  background: var(--v2-background-bg-layer-01);
  border: 1px solid var(--v2-border-border-muted);
  overflow: visible;
}

[data-skin="opencode.app"] .oc-settings-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 14px 16px;
  border-bottom: 1px solid var(--v2-border-border-muted);
}

[data-skin="opencode.app"] .oc-settings-row:last-child {
  border-bottom: 0;
}

[data-skin="opencode.app"] .oc-settings-row-title {
  font-size: 13px;
  font-weight: 530;
  color: var(--v2-text-text-base);
}

[data-skin="opencode.app"] .oc-settings-row-desc {
  font-size: 12px;
  color: var(--v2-text-text-muted);
  margin-top: 2px;
}

[data-skin="opencode.app"] .oc-sr-only {
  position: absolute;
  width: 1px;
  height: 1px;
  overflow: hidden;
  clip: rect(0 0 0 0);
  white-space: nowrap;
}

[data-skin="opencode.app"] .oc-project-row-wrap {
  display: flex;
  align-items: center;
  gap: 2px;
  border-radius: 6px;
}

[data-skin="opencode.app"] .oc-project-row-wrap:hover,
[data-skin="opencode.app"] .oc-project-row-wrap[data-active="true"] {
  background: var(--v2-overlay-simple-overlay-hover);
}

[data-skin="opencode.app"] .oc-project-row-action {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 22px;
  height: 22px;
  border: 0;
  border-radius: 4px;
  background: transparent;
  color: var(--v2-text-text-faint);
  cursor: pointer;
  flex-shrink: 0;
}

[data-skin="opencode.app"] .oc-project-row-action:hover {
  background: var(--v2-overlay-simple-overlay-pressed);
  color: var(--v2-text-text-base);
}

[data-skin="opencode.app"] .oc-layout-picker {
  display: flex;
  gap: 10px;
  border: 0;
  margin: 0;
  padding: 0;
}

[data-skin="opencode.app"] .oc-layout-card {
  position: relative;
  display: flex;
  flex-direction: column;
  width: 120px;
  height: 78px;
  box-sizing: border-box;
  border-radius: 8px;
  border: 1px solid var(--v2-border-border-muted);
  background: var(--v2-background-bg-base);
  color: var(--v2-text-text-muted);
  font: inherit;
  font-size: 12px;
  cursor: pointer;
}

[data-skin="opencode.app"] .oc-layout-card[data-checked="true"] {
  border-color: var(--v2-border-border-strong);
  color: var(--v2-text-text-base);
}

[data-skin="opencode.app"] .oc-sketch {
  display: flex;
  height: 56px;
  margin: 10px 10px 0;
  border-radius: 5px 5px 0 0;
  background: var(--v2-background-bg-layer-01);
  overflow: hidden;
  mask-image: linear-gradient(to bottom, #000 45%, transparent calc(100% - 12px));
}

[data-skin="opencode.app"] .oc-sketch[data-mode="top"] {
  flex-direction: column;
}

[data-skin="opencode.app"] .oc-sketch-tabs {
  display: flex;
  gap: 3px;
  padding: 5px;
  background: var(--v2-background-bg-layer-02);
}

[data-skin="opencode.app"] .oc-sketch-tab {
  width: 24px;
  height: 8px;
  border-radius: 2.5px;
  background: var(--v2-background-bg-layer-03);
}

[data-skin="opencode.app"] .oc-layout-card[data-checked="true"] .oc-sketch-tab[data-active="true"],
[data-skin="opencode.app"] .oc-layout-card[data-checked="true"] .oc-sketch-row[data-active="true"] {
  background: rgba(59, 92, 246, 0.4);
}

[data-skin="opencode.app"] .oc-sketch-list {
  display: flex;
  flex-direction: column;
  gap: 3px;
  width: 44px;
  padding: 5px 4px;
  background: var(--v2-background-bg-layer-02);
}

[data-skin="opencode.app"] .oc-sketch-row {
  height: 7px;
  border-radius: 2px;
  background: var(--v2-background-bg-layer-03);
}

[data-skin="opencode.app"] .oc-layout-name {
  margin-top: -14px;
  padding: 0 8px 6px;
  text-align: center;
  font-size: 12px;
  font-weight: 530;
  position: relative;
}

[data-skin="opencode.app"] .oc-layout-check {
  position: absolute;
  top: -7px;
  right: -7px;
  width: 16px;
  height: 16px;
  border-radius: 50%;
  background: var(--v2-background-bg-accent);
  color: #ffffff;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  box-shadow: 0 0 0 2px var(--v2-background-bg-layer-01);
}

[data-skin="opencode.app"] .oc-switch {
  width: 34px;
  height: 18px;
  border-radius: 999px;
  border: 0;
  background: var(--v2-background-bg-layer-03);
  position: relative;
  cursor: pointer;
  flex-shrink: 0;
}

[data-skin="opencode.app"] .oc-switch[aria-checked="true"] {
  background: var(--v2-background-bg-accent);
}

[data-skin="opencode.app"] .oc-switch-thumb {
  position: absolute;
  top: 2px;
  left: 2px;
  width: 14px;
  height: 14px;
  border-radius: 999px;
  background: #ffffff;
  transition: transform 140ms ease;
}

[data-skin="opencode.app"] .oc-switch[aria-checked="true"] .oc-switch-thumb {
  transform: translateX(16px);
}

[data-skin="opencode.app"] .oc-select {
  height: 28px;
  padding: 0 8px;
  border-radius: 6px;
  border: 1px solid var(--v2-border-border-base);
  background: var(--v2-background-bg-base);
  color: var(--v2-text-text-base);
  font: inherit;
  font-size: 12.5px;
}

/* Toasts */
[data-skin="opencode.app"] .oc-toast-region {
  position: fixed;
  right: 16px;
  bottom: 16px;
  display: flex;
  flex-direction: column;
  gap: 8px;
  z-index: 120;
  pointer-events: none;
}

[data-skin="opencode.app"] .oc-toast {
  pointer-events: auto;
  min-width: 240px;
  max-width: 360px;
  padding: 10px 12px;
  border-radius: 8px;
  background: var(--v2-background-bg-layer-01);
  box-shadow: var(--v2-elevation-floating);
  border: 1px solid var(--v2-border-border-base);
  color: var(--v2-text-text-base);
  font-size: 12.5px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

/* Utility classes replacing inline style attributes (CSP style-src 'self' safe) */
[data-skin="opencode.app"] .oc-min-w-0 { min-width: 0; }
[data-skin="opencode.app"] .oc-shrink-0 { flex-shrink: 0; }
[data-skin="opencode.app"] .oc-cursor-default { cursor: default; }
[data-skin="opencode.app"] .oc-truncate { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
[data-skin="opencode.app"] .oc-truncate-flex { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
[data-skin="opencode.app"] .oc-faint-xs { font-size: 11.5px; color: var(--v2-text-text-faint); }
[data-skin="opencode.app"] .oc-faint-sm { font-size: 12px; color: var(--v2-text-text-faint); }
[data-skin="opencode.app"] .oc-muted-sm { font-size: 12.5px; color: var(--v2-text-text-muted); }
[data-skin="opencode.app"] .oc-accent-sm { font-size: 12px; color: var(--v2-text-text-accent); }
[data-skin="opencode.app"] .oc-text-base { color: var(--v2-text-text-base); }
[data-skin="opencode.app"] .oc-text-danger { color: var(--v2-state-fg-danger); }
[data-skin="opencode.app"] .oc-status-ok { font-size: 12px; color: var(--v2-state-fg-success); }
[data-skin="opencode.app"] .oc-empty-title { font-size: 14px; font-weight: 530; color: var(--v2-text-text-base); }
[data-skin="opencode.app"] .oc-empty-desc { font-size: 13px; max-width: 340px; }
[data-skin="opencode.app"] .oc-dock-prompt { font-size: 13px; }
[data-skin="opencode.app"] .oc-turn-diff-hdr { font-size: 11.5px; font-weight: 530; color: var(--v2-text-text-faint); }
[data-skin="opencode.app"] .oc-side-diff-pre { margin: 0; font-family: var(--font-family-mono); font-size: 12px; white-space: pre-wrap; }
[data-skin="opencode.app"] .oc-palette-row-left { display: inline-flex; align-items: center; gap: 8px; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
[data-skin="opencode.app"] .oc-avatar-sm { width: 16px; height: 16px; }
[data-skin="opencode.app"] .oc-avatar-xs { width: 15px; height: 15px; }
[data-skin="opencode.app"] .oc-avatar-top { margin-top: 2px; }
[data-skin="opencode.app"] .oc-inbox-col { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 2px; }
[data-skin="opencode.app"] .oc-session-hdr-icon { display: inline-flex; align-items: center; justify-content: center; width: 32px; height: 32px; border-radius: 6px; background: var(--v2-background-bg-base); color: var(--v2-icon-icon-muted); flex-shrink: 0; }
[data-skin="opencode.app"] .oc-md-table { width: 100%; border-collapse: collapse; margin: 8px 0; font-size: 13px; }
[data-skin="opencode.app"] .oc-md-table th,
[data-skin="opencode.app"] .oc-md-table td { padding: 6px 10px; border: 1px solid var(--v2-border-border-muted); text-align: left; }
[data-skin="opencode.app"] .oc-bottom-panel { height: 240px; min-height: 160px; max-height: 45%; flex-shrink: 0; display: flex; flex-direction: column; border-top: 1px solid var(--v2-border-border-muted); background: var(--v2-background-bg-deep); }
[data-skin="opencode.app"] .oc-term-bar { display: flex; align-items: center; justify-content: space-between; height: 32px; padding: 0 10px; border-bottom: 1px solid var(--v2-border-border-muted); background: var(--v2-background-bg-base); flex-shrink: 0; }
[data-skin="opencode.app"] .oc-term-title { display: inline-flex; align-items: center; gap: 6px; font-size: 12.5px; font-weight: 530; color: var(--v2-text-text-base); }
[data-skin="opencode.app"] .oc-term-host { flex: 1; min-height: 0; display: flex; flex-direction: column; overflow: hidden; padding: 4px 6px; background: var(--v2-background-bg-deep); }
[data-skin="opencode.app"] .oc-pin-badge { display: inline-flex; align-items: center; color: var(--v2-text-text-accent); flex-shrink: 0; }
[data-skin="opencode.app"] .oc-session-crumb-proj { font-size: 13px; color: var(--v2-text-text-muted); font-weight: 450; white-space: nowrap; flex-shrink: 0; }
[data-skin="opencode.app"] .oc-session-crumb-sep { font-size: 13px; color: var(--v2-text-text-faint); margin: 0 2px; flex-shrink: 0; }
[data-skin="opencode.app"] .oc-group-verb { color: var(--v2-text-text-muted); font-weight: 430; }
[data-skin="opencode.app"] .oc-turn-steps-body { display: flex; flex-direction: column; gap: 10px; margin-top: 8px; }
[data-skin="opencode.app"] .oc-turn-steps-body[hidden],
[data-skin="opencode.app"] .oc-thought-body[hidden] { display: none; }
[data-skin="opencode.app"] .oc-thought-body { padding: 8px 10px; border-radius: 6px; background: var(--v2-background-bg-layer-01); color: var(--v2-text-text-muted); font-size: 12.5px; white-space: pre-wrap; }
[data-skin="opencode.app"] .oc-todo-row { display: flex; align-items: center; gap: 8px; font-size: 12.5px; color: var(--v2-text-text-base); }
[data-skin="opencode.app"] .oc-todo-row[data-status="completed"] { color: var(--v2-text-text-muted); text-decoration: line-through; }
[data-skin="opencode.app"] .oc-md-table th { background: var(--v2-background-bg-layer-01); font-weight: 530; color: var(--v2-text-text-base); }
[data-skin="opencode.app"] .oc-code-block { border: 1px solid var(--v2-border-border-muted); border-radius: 8px; overflow: hidden; background: var(--v2-background-bg-layer-01); margin: 8px 0; }
[data-skin="opencode.app"] .oc-code-block-hdr { display: flex; align-items: center; justify-content: space-between; height: 28px; padding: 0 10px; border-bottom: 1px solid var(--v2-border-border-muted); background: var(--v2-background-bg-base); }
[data-skin="opencode.app"] .oc-code-lang { font-family: var(--font-family-mono); font-size: 11px; color: var(--v2-text-text-faint); text-transform: lowercase; }
[data-skin="opencode.app"] .oc-code-copy-btn { width: 22px; height: 22px; border: 0; border-radius: 4px; background: transparent; color: var(--v2-text-text-muted); display: inline-flex; align-items: center; justify-content: center; cursor: pointer; }
[data-skin="opencode.app"] .oc-code-copy-btn:hover { background: var(--v2-background-bg-layer-02); color: var(--v2-text-text-base); }
[data-skin="opencode.app"] .oc-code-block pre { margin: 0; border: 0; border-radius: 0; background: transparent; }
[data-skin="opencode.app"] .oc-chord-hint { position: fixed; right: 16px; bottom: 16px; z-index: 130; padding: 6px 10px; border-radius: 8px; background: var(--v2-background-bg-layer-01); border: 1px solid var(--v2-border-border-base); box-shadow: var(--v2-elevation-floating); font-size: 12px; font-weight: 530; color: var(--v2-text-text-base); display: inline-flex; align-items: center; gap: 6px; }
[data-skin="opencode.app"] .oc-tab[data-dragging="true"] { opacity: 0.45; }
[data-skin="opencode.app"] .oc-tab[data-drop-target="true"] { box-shadow: inset 2px 0 0 var(--v2-background-bg-accent); }
[data-skin="opencode.app"] .oc-details-tokens { margin-top: 8px; padding-top: 8px; border-top: 1px solid var(--v2-border-border-muted); font-size: 12px; color: var(--v2-text-text-base); font-variant-numeric: tabular-nums; }
[data-skin="opencode.app"] .oc-palette-empty { padding: 24px; text-align: center; color: var(--v2-text-text-faint); font-size: 13px; }

/* Responsive breakpoints: tablet <=1023px, mobile <=767px */
@media (max-width: 1023px) {
  [data-skin="opencode.app"] .oc-home-grid {
    grid-template-columns: minmax(0, 1fr);
    max-width: 768px;
    padding: 16px 12px;
    gap: 14px;
  }
  [data-skin="opencode.app"] .oc-home-projects {
    display: none;
  }
  [data-skin="opencode.app"] .oc-settings-screen {
    flex-direction: column;
    justify-content: flex-start;
    padding: 16px 14px 28px;
    gap: 14px;
  }
  [data-skin="opencode.app"] .oc-settings-nav {
    width: 100%;
    flex-direction: column;
    gap: 6px;
  }
  [data-skin="opencode.app"] .oc-settings-tabs-strip {
    display: flex;
    flex-direction: row;
    gap: 4px;
    overflow-x: auto;
    padding-bottom: 4px;
    scrollbar-width: none;
  }
  [data-skin="opencode.app"] .oc-settings-tab {
    width: auto;
    flex-shrink: 0;
    white-space: nowrap;
  }
  [data-skin="opencode.app"] .oc-settings-group-sep {
    display: none;
  }
  [data-skin="opencode.app"] .oc-settings-back {
    margin-bottom: 0;
    white-space: nowrap;
  }
  [data-skin="opencode.app"] .oc-settings-search {
    margin-bottom: 0;
  }
}

[data-skin="opencode.app"] .oc-composer-tray {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  padding: 10px 14px 0;
}
[data-skin="opencode.app"] .oc-quote-card {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  padding: 6px 10px;
  border-radius: 6px;
  background: var(--v2-background-bg-layer-01);
  border: 1px solid var(--v2-border-border-muted);
  font-size: 12px;
  color: var(--v2-text-text-muted);
}
[data-skin="opencode.app"] .oc-quote-bar {
  width: 2px;
  align-self: stretch;
  border-radius: 2px;
  background: var(--v2-background-bg-accent);
  flex-shrink: 0;
}
[data-skin="opencode.app"] .oc-quote-text {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
[data-skin="opencode.app"] .oc-attach-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  max-width: 220px;
  padding: 3px 8px;
  border-radius: 6px;
  background: var(--v2-background-bg-layer-01);
  border: 1px solid var(--v2-border-border-base);
  font-size: 12px;
  color: var(--v2-text-text-base);
}
[data-skin="opencode.app"] .oc-chip-remove {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 16px;
  height: 16px;
  border: 0;
  padding: 0;
  border-radius: 4px;
  background: transparent;
  color: var(--v2-text-text-faint);
  cursor: pointer;
}
[data-skin="opencode.app"] .oc-chip-remove:hover {
  color: var(--v2-text-text-base);
  background: var(--v2-background-bg-layer-02);
}
[data-skin="opencode.app"] .oc-draft-composer-host {
  width: 100%;
}
[data-skin="opencode.app"] .oc-draft-dropzone {
  position: absolute;
  inset: 12px;
  z-index: 40;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 10px;
  border: 2px dashed var(--v2-border-border-focus);
  background: color-mix(in srgb, var(--v2-background-bg-base) 88%, transparent);
  pointer-events: none;
}
[data-skin="opencode.app"] .oc-draft-dropzone-inner {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  font-size: 14px;
  font-weight: 530;
  color: var(--v2-text-text-base);
}
[data-skin="opencode.app"] .oc-upload-toast-host {
  position: fixed;
  right: 16px;
  bottom: 72px;
  z-index: 90;
  display: flex;
  flex-direction: column;
  gap: 6px;
}
[data-skin="opencode.app"] .oc-connect-dialog {
  padding: 16px;
  gap: 12px;
}
[data-skin="opencode.app"] .oc-connect-hdr {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
[data-skin="opencode.app"] .oc-connect-form {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
[data-skin="opencode.app"] .oc-session-loading-pill,
[data-skin="opencode.app"] .oc-session-fork-pill {
  display: inline-flex;
  align-items: center;
  padding: 1px 7px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 530;
  background: var(--v2-background-bg-layer-02);
  color: var(--v2-text-text-muted);
  flex-shrink: 0;
}
[data-skin="opencode.app"] .oc-side-file-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-bottom: 8px;
}
[data-skin="opencode.app"] .oc-side-file-row {
  display: flex;
  align-items: center;
  gap: 4px;
}
[data-skin="opencode.app"] .oc-side-file-row .oc-sidebar-action {
  flex: 1;
  min-width: 0;
}
[data-skin="opencode.app"] .oc-chip-btn {
  max-width: 260px;
  white-space: nowrap;
}
[data-skin="opencode.app"] .oc-chip-btn > span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
[data-skin="opencode.app"] .oc-mobile-view-nav {
  display: none;
}
[data-skin="opencode.app"] .oc-settings-nav-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
[data-skin="opencode.app"] .oc-settings-mobile-select {
  display: none;
}

@media (max-width: 767px) {
  [data-skin="opencode.app"] .oc-overlay-scrim {
    padding-top: 122px;
  }
  [data-skin="opencode.app"] .oc-chrome-root {
    height: 36px;
    padding: 0 10px;
  }
  [data-skin="opencode.app"] .oc-shell {
    --shell-inline-inset: 2px;
    --shell-top-inset: 2px;
    --shell-bottom-inset: 2px;
    height: calc(100dvh - 36px);
  }
  [data-skin="opencode.app"] .oc-panel {
    border-radius: 10px 10px 0 0;
  }
  [data-skin="opencode.app"] .oc-sidebar {
    display: none;
  }
  [data-skin="opencode.app"] .oc-side-region {
    display: none;
  }
  [data-skin="opencode.app"] .oc-mobile-view-nav {
    display: flex;
    align-items: stretch;
    height: 36px;
    flex-shrink: 0;
    border-bottom: 1px solid var(--v2-border-border-base);
  }
  [data-skin="opencode.app"] .oc-mobile-view-tab {
    flex: 1;
    min-width: 0;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    border: 0;
    border-bottom: 1.5px solid transparent;
    background: transparent;
    color: var(--v2-text-text-muted);
    font: inherit;
    font-size: 13px;
    font-weight: 500;
    cursor: pointer;
  }
  [data-skin="opencode.app"] .oc-mobile-view-tab[data-active="true"] {
    color: var(--v2-text-text-base);
    border-bottom-color: var(--v2-text-text-base);
  }
  [data-skin="opencode.app"] .oc-session-header {
    height: 36px;
    padding: 0 12px;
  }
  [data-skin="opencode.app"] .oc-session-header-right {
    display: none;
  }
  [data-skin="opencode.app"] .oc-msg-user-bubble {
    background: var(--v2-background-bg-layer-02);
    max-width: 78%;
  }
  [data-skin="opencode.app"] .oc-msg-user-meta {
    display: none;
  }
  [data-skin="opencode.app"] .oc-timeline-scroll {
    padding: 12px 14px 12px;
  }
  [data-skin="opencode.app"] .oc-composer-region {
    padding: 0 10px 10px;
  }
  [data-skin="opencode.app"] .oc-composer-chips {
    flex-wrap: nowrap;
    overflow: hidden;
    min-width: 0;
  }
  [data-skin="opencode.app"] .oc-chip-btn {
    max-width: 190px;
    white-space: nowrap;
    overflow: hidden;
  }
  [data-skin="opencode.app"] .oc-settings-screen {
    flex-direction: column;
    padding: 12px 16px 24px;
    gap: 14px;
  }
  [data-skin="opencode.app"] .oc-settings-nav {
    width: 100%;
    gap: 8px;
  }
  [data-skin="opencode.app"] .oc-settings-back {
    margin-bottom: 0;
  }
  [data-skin="opencode.app"] .oc-settings-mobile-select {
    display: inline-flex;
  }
  [data-skin="opencode.app"] .oc-settings-tabs-strip {
    display: none;
  }
  [data-skin="opencode.app"] .oc-settings-row[data-stack-mobile="true"] {
    flex-direction: column;
    align-items: stretch;
  }
  [data-skin="opencode.app"] .oc-layout-picker {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 8px;
  }
  [data-skin="opencode.app"] .oc-layout-card {
    width: auto;
    height: 58px;
  }
}
[data-skin="opencode.app"] .oc-session-fork-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 20px;
  padding: 0 7px;
  border-radius: 999px;
  border: 1px solid var(--v2-border-border-base);
  background: var(--v2-background-bg-layer-01);
  color: var(--v2-text-text-muted);
  font: inherit;
  font-size: 11px;
  cursor: pointer;
}
[data-skin="opencode.app"] .oc-session-fork-btn:hover {
  color: var(--v2-text-text-base);
  border-color: var(--v2-border-border-strong);
}
[data-skin="opencode.app"] .oc-chip-btn[data-active="true"] {
  border-color: var(--v2-border-border-strong);
  color: var(--v2-text-text-accent);
}
[data-skin="opencode.app"] .oc-open-project-form {
  display: flex;
  gap: 8px;
  align-items: center;
  padding: 12px 16px;
  border-bottom: 1px solid var(--v2-border-border-muted);
}
[data-skin="opencode.app"] .oc-open-project-form .oc-select {
  flex: 1;
  min-width: 0;
}
`;
