// Scoped stylesheet for the DSH web look-alike skin (`@pig-roam/skin-dsh`).
// Adopted via document.adoptedStyleSheets for CSP safety.

export const DSH_CSS = `
/* Hide PiG Roam's default chrome bar when the dsh.web skin owns chrome + layout */
[data-dsh-chrome-slot] {
  display: none !important;
  height: 0 !important;
  min-height: 0 !important;
  padding: 0 !important;
  border: 0 !important;
  overflow: hidden !important;
}

/* Elevation system: 0.5px hairline stroke inside box-shadow */
.dsh-shell,
.dsh-shell * {
  box-sizing: border-box;
  --dsw-elevation-stroke: 0 0 0 0.5px var(--dsw-elevation-stroke-color, rgba(0, 0, 0, 0.16));
  --dsw-elevation-panel:
    var(--dsw-elevation-stroke), 0 3px 8px 0 rgba(0, 0, 0, 0.03), 0 0 16px 0 rgba(0, 0, 0, 0.02);
  --dsw-elevation-prominent:
    var(--dsw-elevation-stroke), 0 3px 8px 0 rgba(0, 0, 0, 0.04), 0 0 20px 0 rgba(0, 0, 0, 0.05);
  --dsw-elevation-soft:
    var(--dsw-elevation-stroke), 0 4px 16px 0 rgba(0, 0, 0, 0.03), 0 0 24px 0 rgba(0, 0, 0, 0.03);
}

@supports (corner-shape: superellipse(1.5)) {
  .dsh-shell [data-dsh-rounded] {
    corner-shape: superellipse(1.5);
  }
}

.dsh-shell {
  position: relative;
  display: grid;
  grid-template-columns: var(--dsh-col-sidebar, 280px) minmax(0, 1fr) var(--dsh-col-rightbar, 0px);
  width: 100%;
  height: 100%;
  min-height: 0;
  flex: 1 1 auto;
  overflow: hidden;
  background: var(--dsw-alias-bg-base);
  color: var(--dsw-alias-label-primary);
  font-family: var(--dsw-font-family);
  font-size: 14px;
  line-height: 22px;
  -webkit-font-smoothing: antialiased;
}

.dsh-shell[data-sidebar-drawer="true"] {
  grid-template-columns: minmax(0, 1fr) var(--dsh-col-rightbar, 0px);
}

/* ── Left Sidebar ─────────────────────────────────────────────── */
.dsh-sidebar-col {
  position: relative;
  display: flex;
  flex-direction: column;
  min-width: 0;
  min-height: 0;
  height: 100%;
  background: var(--dsw-specific-sidebar-fill);
  border-right: 0.5px solid var(--dsw-alias-border-l2);
  padding: 6px 8px;
  overflow: hidden;
  z-index: 15;
}

.dsh-sidebar-col[data-collapsed="true"] {
  padding: 18px 10px 6px;
}

.dsh-shell[data-sidebar-drawer="true"] .dsh-sidebar-col {
  position: fixed;
  top: 0;
  left: 0;
  bottom: 0;
  width: 280px;
  max-width: calc(100vw - 48px);
  z-index: 45;
  transform: translateX(-100%);
  transition: transform 0.25s var(--ds-ease-in-out);
  box-shadow: var(--dsw-elevation-prominent);
}

.dsh-shell[data-sidebar-drawer="true"][data-drawer-open="true"] .dsh-sidebar-col {
  transform: none;
}

.dsh-drawer-mask {
  position: fixed;
  inset: 0;
  background: var(--dsw-alias-bg-mask-1);
  z-index: 40;
  display: none;
}

.dsh-shell[data-sidebar-drawer="true"][data-drawer-open="true"] .dsh-drawer-mask {
  display: block;
}

/* Column resize handles */
.dsh-col-handle {
  position: absolute;
  top: 0;
  bottom: 0;
  width: 8px;
  cursor: col-resize;
  z-index: 25;
  transform: translateX(-4px);
}
.dsh-col-handle:hover::after {
  content: "";
  position: absolute;
  top: 0;
  bottom: 0;
  left: 3.5px;
  width: 1px;
  background: var(--dsw-alias-border-l4);
}

/* Logo row */
.dsh-logo-row {
  flex: none;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  height: 60px;
  padding: 8px 0 8px 8px;
}

.dsh-sidebar-col[data-collapsed="true"] .dsh-logo-row {
  height: 36px;
  padding: 0;
  margin-bottom: 12px;
  justify-content: center;
}

.dsh-brand-btn {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  padding: 0;
  border: 0;
  background: transparent;
  color: var(--dsw-alias-label-primary);
  cursor: pointer;
  font-family: var(--dsw-font-family-brand);
  font-size: 16px;
  font-weight: 600;
  line-height: 24px;
}

.dsh-brand-pill {
  display: inline-flex;
  align-items: center;
  height: 18px;
  padding: 0 5px;
  border-radius: 4px;
  background: var(--dsw-alias-label-primary);
  color: var(--dsw-alias-label-primary-inverted);
  font-family: var(--ds-font-family-code);
  font-size: 10px;
  font-weight: 600;
  letter-spacing: 0.04em;
  line-height: 18px;
}

.dsh-icon-btn {
  flex: none;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  padding: 0;
  border: 0;
  border-radius: var(--dsw-radius-sm);
  background: transparent;
  color: var(--dsw-alias-label-secondary);
  cursor: pointer;
  transition: background-color 0.1s ease, color 0.1s ease;
}

.dsh-icon-btn:hover {
  background: var(--dsw-alias-interactive-bg-hover);
  color: var(--dsw-alias-label-primary);
}

.dsh-sidebar-col[data-collapsed="true"] .dsh-icon-btn {
  width: 36px;
  height: 36px;
  border-radius: var(--dsw-radius-md);
  color: var(--dsw-alias-label-primary);
}

/* New Session elevated button */
.dsh-new-session-wrap {
  flex: none;
  margin: 0 4px 6px;
}

.dsh-sidebar-col[data-collapsed="true"] .dsh-new-session-wrap {
  margin: 0 0 12px;
  display: flex;
  justify-content: center;
}

.dsh-new-session-btn {
  width: 100%;
  height: 38px;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  padding: 8px 12px;
  border: 0.5px solid var(--dsw-alias-border-l3);
  border-radius: var(--dsw-radius-md);
  background: var(--dsw-alias-button-elevated-fill);
  color: var(--dsw-alias-label-primary);
  font-family: inherit;
  font-size: 14px;
  font-weight: 500;
  line-height: 22px;
  cursor: pointer;
  transition: background-color 0.12s ease;
}

.dsh-new-session-btn:hover {
  background: var(--dsw-alias-button-floating-hover);
}

.dsh-sidebar-col[data-collapsed="true"] .dsh-new-session-btn {
  width: 36px;
  height: 36px;
  padding: 0;
  border-color: transparent;
  background: transparent;
}

.dsh-sidebar-col[data-collapsed="true"] .dsh-new-session-btn:hover {
  background: var(--dsw-alias-interactive-bg-hover);
}

.dsh-kbd-hint {
  margin-left: 6px;
  font-size: 11px;
  color: var(--dsw-alias-label-tertiary);
  opacity: 0;
  transition: opacity 0.12s ease;
}

.dsh-new-session-btn:hover .dsh-kbd-hint {
  opacity: 1;
}

/* Global panel nav rows (Plugins, Automation tasks, More) — exact 32px rows, 2px gap */
.dsh-panel-nav {
  flex: none;
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 12px 0 6px;
}

.dsh-panel-row {
  width: 100%;
  height: 32px;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 0 10px;
  border: 0;
  border-radius: var(--dsw-radius-md);
  background: transparent;
  color: var(--dsw-alias-label-primary);
  font-family: inherit;
  font-size: 14px;
  font-weight: 400;
  line-height: 22px;
  cursor: pointer;
  text-align: left;
}

.dsh-panel-row:hover {
  background: var(--dsw-alias-interactive-bg-hover);
}

.dsh-panel-row[aria-current="page"] {
  background: var(--dsw-specific-sidebar-nav-item-active);
  font-weight: 500;
}

.dsh-sidebar-col[data-collapsed="true"] .dsh-panel-row {
  width: 36px;
  height: 36px;
  padding: 0;
  justify-content: center;
}

/* Workspaces section */
.dsh-workspaces-section {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  margin-top: 8px;
}

.dsh-ws-header {
  flex: none;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 4px;
  height: 32px;
  padding: 0 4px 0 10px;
  color: var(--dsw-alias-label-tertiary);
  font-size: 13px;
  line-height: 20px;
}
.dsh-ws-actions {
  display: flex;
  align-items: center;
  gap: 2px;
}

.dsh-ws-search-input {
  width: 100%;
  height: 28px;
  padding: 0 10px;
  border: 0.5px solid var(--dsw-alias-border-l3);
  border-radius: var(--dsw-radius-sm);
  background: var(--dsw-specific-input-major);
  color: var(--dsw-alias-label-primary);
  font-family: inherit;
  font-size: 13px;
  outline: none;
}

.dsh-ws-list {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding-bottom: 12px;
}

.dsh-ws-group-row {
  display: flex;
  align-items: center;
  gap: 8px;
  height: 32px;
  padding: 0 10px;
  border: 0;
  border-radius: var(--dsw-radius-md);
  background: transparent;
  color: var(--dsw-alias-label-primary);
  font-family: inherit;
  font-size: 14px;
  font-weight: 400;
  cursor: pointer;
  text-align: left;
  width: 100%;
}

.dsh-ws-group-row:hover {
  background: var(--dsw-alias-interactive-bg-hover);
}

.dsh-ws-group-icon {
  color: var(--dsw-alias-state-business-primary);
  display: inline-flex;
  flex: none;
}

.dsh-session-row {
  position: relative;
  display: flex;
  align-items: center;
  gap: 8px;
  height: 32px;
  padding: 0 10px 0 34px;
  border: 0;
  border-radius: var(--dsw-radius-md);
  background: transparent;
  color: var(--dsw-alias-label-primary);
  font-family: inherit;
  font-size: 14px;
  line-height: 20px;
  cursor: pointer;
  text-align: left;
  width: 100%;
}

.dsh-session-row:hover {
  background: var(--dsw-alias-interactive-bg-hover);
}

.dsh-session-row[data-active="true"] {
  background: var(--dsw-alias-interactive-bg-hover);
  font-weight: 400;
}
.dsh-session-title {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.dsh-session-time {
  flex: none;
  font-size: 12px;
  color: var(--dsw-alias-label-tertiary);
}

.dsh-status-dot {
  width: 6px;
  height: 6px;
  border-radius: 999px;
  flex: none;
  background: var(--dsw-alias-state-business-primary);
}

.dsh-empty-sessions {
  padding: 8px 10px;
  font-size: 13px;
  color: var(--dsw-alias-label-tertiary);
}

/* Sidebar footer */
.dsh-sidebar-footer {
  position: relative;
  flex: none;
  padding-top: 6px;
  margin-top: auto;
}

.dsh-footer-more-btn {
  width: 100%;
  height: 40px;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 0 10px;
  border: 0;
  border-radius: var(--dsw-radius-md);
  background: transparent;
  color: var(--dsw-alias-label-primary);
  font-family: inherit;
  font-size: 14px;
  cursor: pointer;
  text-align: left;
}

.dsh-footer-more-btn:hover {
  background: var(--dsw-alias-interactive-bg-hover);
}

.dsh-sidebar-col[data-collapsed="true"] .dsh-footer-more-btn {
  width: 36px;
  height: 36px;
  padding: 0;
  justify-content: center;
}

/* Popover menu surface */
.dsh-menu {
  position: absolute;
  z-index: 60;
  min-width: 196px;
  padding: 6px;
  border-radius: var(--dsw-radius-md);
  background: var(--dsw-menu-surface-fill);
  backdrop-filter: var(--dsw-menu-backdrop-filter);
  box-shadow: var(--dsw-elevation-prominent);
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.dsh-menu-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  height: 34px;
  padding: 0 10px;
  border: 0;
  border-radius: var(--dsw-radius-sm);
  background: transparent;
  color: var(--dsw-alias-label-primary);
  font-family: inherit;
  font-size: 13px;
  cursor: pointer;
  text-align: left;
  width: 100%;
}

.dsh-menu-item:hover {
  background: var(--dsw-alias-interactive-bg-hover);
}

.dsh-menu-item-left {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.dsh-menu-shortcut {
  font-size: 11px;
  color: var(--dsw-alias-label-tertiary);
  font-family: var(--ds-font-family-code);
}

/* ── Center Column ────────────────────────────────────────────── */
.dsh-center-col {
  position: relative;
  display: flex;
  flex-direction: column;
  min-width: 0;
  min-height: 0;
  height: 100%;
  background: var(--dsw-alias-bg-base);
  overflow: hidden;
  container-type: inline-size;
  --dsh-chat-content-width: clamp(680px, 64cqw, 880px);
  --dsh-composer-card-max-width: calc(var(--dsh-chat-content-width) + 32px);
  --dsh-composer-side-clearance: 16px;
}
/* 76px Conversation Header */
.dsh-conv-header {
  flex: none;
  display: flex;
  flex-direction: column;
  min-height: 76px;
  padding: 10px 20px 0 20px;
  border-bottom: 0.5px solid var(--dsw-alias-border-l3);
  background: var(--dsw-alias-bg-base);
}

.dsh-conv-header[data-blank="true"] {
  min-height: 44px;
  padding-bottom: 4px;
  border-bottom: none;
}

.dsh-header-title-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  min-height: 30px;
}

.dsh-header-left {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  flex: 1;
}

.dsh-header-title {
  font-size: 14px;
  font-weight: 500;
  line-height: 20px;
  color: var(--dsw-alias-label-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.dsh-header-preset-badge {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 2px 8px;
  border-radius: var(--dsw-radius-sm);
  color: var(--dsw-alias-label-tertiary);
  font-size: 13px;
  line-height: 18px;
  white-space: nowrap;
}

.dsh-header-utilities {
  display: flex;
  align-items: center;
  gap: 4px;
  flex: none;
}

/* Header View Tabs (Chat / Trajectory) */
.dsh-view-tabs {
  display: flex;
  align-items: center;
  gap: 28px;
  margin-top: 10px;
  min-height: 25px;
  padding-left: 4px;
}

.dsh-view-tab {
  position: relative;
  padding: 0 0 9px;
  border: 0;
  background: transparent;
  color: var(--dsw-alias-label-tertiary);
  font-family: inherit;
  font-size: 13px;
  font-weight: 500;
  line-height: 16px;
  cursor: pointer;
}

.dsh-view-tab:hover {
  color: var(--dsw-alias-label-primary);
}

.dsh-view-tab[aria-selected="true"] {
  color: var(--dsw-alias-state-business-primary);
}

.dsh-view-tab[aria-selected="true"]::after {
  content: "";
  position: absolute;
  left: 0;
  right: 0;
  bottom: -1px;
  height: 2px;
  border-radius: 2px;
  background: var(--dsw-alias-state-business-primary);
}

/* ── Empty Hero View ──────────────────────────────────────────── */
.dsh-hero-wrap {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  padding: 0 24px 36px;
}

.dsh-hero-stack {
  width: 100%;
  max-width: var(--dsh-composer-card-max-width);
  display: flex;
  flex-direction: column;
  align-items: stretch;
  gap: 14px;
}

.dsh-hero-headline {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: center;
  gap: 10px;
  font-size: 26px;
  font-weight: 500;
  line-height: 32px;
  color: var(--dsw-alias-label-primary);
  margin-bottom: 6px;
}

.dsh-preview-badge {
  align-self: flex-start;
  margin-top: 2px;
  padding: 1px 7px 0;
  border: 0.5px solid var(--dsw-alias-interactive-bg-hover);
  border-radius: 999px;
  background: var(--dsw-alias-state-business-tertiary);
  color: var(--dsw-alias-label-primary-bluish);
  font-family: var(--ds-font-family-code);
  font-size: 12px;
  font-weight: 500;
  line-height: 18px;
}

.dsh-hero-controls-row {
  position: relative;
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 0 8px;
}

.dsh-workspace-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 30px;
  padding: 0 8px;
  border: 0;
  border-radius: var(--dsw-radius-sm);
  background: transparent;
  color: var(--dsw-alias-label-primary);
  font-family: inherit;
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
}

.dsh-workspace-chip:hover {
  background: var(--dsw-alias-interactive-bg-hover);
}

/* ── Chat Scrollport + Session Panel ─────────────────────────── */
.dsh-conv-body {
  position: relative;
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
}

.dsh-chat-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 18px 32px 24px;
}

@media (min-width: 1241px) {
  .dsh-conv-body[data-aside-open="true"] .dsh-chat-scroll {
    padding-left: 32px;
    padding-right: 348px;
  }
  .dsh-conv-body[data-aside-open="true"] .dsh-composer-wrap {
    padding-left: 16px;
    padding-right: 332px;
  }
}

.dsh-chat-column {
  width: 100%;
  max-width: var(--dsh-chat-content-width);
  margin: 0 auto;
  display: flex;
  flex-direction: column;
  gap: 14px;
}

/* Floating Session Environment Card on wide screens (302px wide, 12px right -> x=1126..1428) */
.dsh-session-aside {
  position: absolute;
  top: 12px;
  right: 12px;
  width: 302px;
  padding: 12px 14px;
  border-radius: var(--dsw-radius-lg);
  background: var(--dsw-alias-bg-layer-1);
  box-shadow: var(--dsw-elevation-panel);
  z-index: 6;
  font-size: 13px;
}
@media (max-width: 1240px) {
  .dsh-session-aside {
    display: none;
  }
}

.dsh-aside-title {
  font-size: 13px;
  font-weight: 500;
  color: var(--dsw-alias-label-secondary);
  margin-bottom: 8px;
}

.dsh-aside-row {
  display: flex;
  align-items: center;
  gap: 6px;
  color: var(--dsw-alias-label-primary);
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
}

.dsh-aside-path {
  color: var(--dsw-alias-label-tertiary);
  font-size: 12px;
  overflow: hidden;
  text-overflow: ellipsis;
}

/* Active icon button state (e.g. Session panel toggle) */
.dsh-icon-btn[data-active="true"] {
  background: var(--dsw-alias-interactive-bg-hover);
  color: var(--dsw-alias-label-primary);
}
/* ── Transcript Nodes ─────────────────────────────────────────── */
.dsh-user-row {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 6px;
}

.dsh-user-bubble {
  max-width: min(525px, 82%);
  background: var(--dsw-specific-bubble);
  border-radius: var(--dsw-radius-xl);
  padding: 10px 16px;
  font-size: var(--dsh-content-font-size, 14px);
  line-height: 22px;
  color: var(--dsw-alias-label-primary);
  white-space: pre-wrap;
  word-break: break-word;
}

.dsh-user-meta {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
  color: var(--dsw-alias-label-tertiary);
  padding-right: 4px;
}

.dsh-turn-process {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding-bottom: 8px;
  border-bottom: 0.5px solid var(--dsw-alias-border-l2);
}

.dsh-disclosure-row {
  display: flex;
  align-items: center;
  gap: 6px;
  height: 24px;
  border: 0;
  padding: 0;
  background: transparent;
  color: var(--dsw-alias-label-tertiary);
  font-family: inherit;
  font-size: 13px;
  line-height: 24px;
  cursor: pointer;
  text-align: left;
}

.dsh-disclosure-row:hover {
  color: var(--dsw-alias-label-secondary);
}

.dsh-reasoning-box {
  padding: 8px 12px;
  border-left: 2px solid var(--dsw-alias-border-l3);
  color: var(--dsw-alias-label-secondary);
  font-size: 13px;
  line-height: 20px;
  white-space: pre-wrap;
}

/* Tool cards */
.dsh-tool-card {
  border-radius: var(--dsw-radius-lg);
  background: var(--dsw-alias-markdown-code-block);
  border: 0.5px solid var(--dsw-alias-border-l2);
  overflow: hidden;
  margin: 4px 0;
}

.dsh-tool-card-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 8px 12px;
  cursor: pointer;
  font-size: 13px;
  color: var(--dsw-alias-label-secondary);
}

.dsh-tool-card-head-left {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.dsh-tool-card-body {
  padding: 8px 12px 10px;
  border-top: 0.5px solid var(--dsw-alias-border-l2);
  font-family: var(--ds-font-family-code);
  font-size: 12px;
  line-height: 18px;
  white-space: pre-wrap;
  overflow-x: auto;
  color: var(--dsw-alias-label-primary);
}

.dsh-exit-badge {
  padding: 1px 6px;
  border-radius: var(--dsw-radius-xs);
  font-family: var(--ds-font-family-code);
  font-size: 11px;
  background: var(--dsw-alias-state-success-tertiary);
  color: var(--dsw-alias-state-success-primary);
}

.dsh-exit-badge[data-err="true"] {
  background: var(--dsw-alias-code-diff-deleted);
  color: var(--dsw-alias-state-error-primary);
}

.dsh-diff-add {
  background: var(--dsw-alias-code-diff-added);
  color: var(--dsw-alias-file-diff-added-marker);
  display: block;
  padding: 0 6px;
}

.dsh-diff-del {
  background: var(--dsw-alias-code-diff-deleted);
  color: var(--dsw-alias-file-diff-deleted-marker);
  display: block;
  padding: 0 6px;
}

/* Assistant Markdown Body */
.dsh-assistant-body {
  font-size: var(--dsh-content-font-size, 14px);
  line-height: 24px;
  color: var(--dsw-alias-label-primary);
  word-break: break-word;
}

.dsh-assistant-body p {
  margin: 0 0 10px;
}

.dsh-assistant-body p:last-child {
  margin-bottom: 0;
}

.dsh-code-block {
  margin: 12px 0;
  border-radius: var(--dsw-radius-lg);
  background: var(--dsw-alias-markdown-code-block);
  overflow: hidden;
  border: 0;
}

.dsh-code-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 9px 14px;
  background: var(--dsw-alias-markdown-code-block-banner);
  font-family: var(--ds-font-family-code);
  font-size: 11px;
  color: var(--dsw-alias-label-primary);
}

.dsh-code-pre {
  margin: 0;
  padding: 6px 14px 14px;
  overflow-x: auto;
  font-family: var(--ds-font-family-code);
  font-size: 12px;
  line-height: 20px;
  color: var(--dsw-alias-label-primary);
}

.dsh-inline-code {
  padding: 1px 5px;
  border-radius: var(--dsw-radius-xs);
  background: var(--dsw-alias-markdown-inline-code);
  font-family: var(--ds-font-family-code);
  font-size: 12px;
}

/* Turn tail actions */
.dsh-turn-tail {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 8px;
  color: var(--dsw-alias-label-tertiary);
  font-size: 12px;
}

.dsh-tail-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 4px;
  height: 26px;
  min-width: 26px;
  padding: 0 4px;
  border: 0;
  border-radius: var(--dsw-radius-xs);
  background: transparent;
  color: var(--dsw-alias-label-tertiary);
  cursor: pointer;
  font-family: inherit;
  font-size: 12px;
}

.dsh-tail-btn:hover {
  background: var(--dsw-alias-interactive-bg-hover);
  color: var(--dsw-alias-label-primary);
}

.dsh-tail-btn[data-active="true"] {
  color: var(--dsw-alias-state-business-primary);
}

/* System / Error / Running / Divider rows */
.dsh-running-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 6px 0;
  font-size: 13px;
  color: var(--dsw-alias-state-business-primary);
}

.dsh-pulse-dot {
  width: 8px;
  height: 8px;
  border-radius: 999px;
  background: var(--dsw-alias-state-business-primary);
  animation: dsh-pulse 1.1s ease-in-out infinite alternate;
}

@keyframes dsh-pulse {
  from { opacity: 0.35; }
  to { opacity: 1; }
}

.dsh-divider-row {
  display: flex;
  align-items: center;
  gap: 12px;
  color: var(--dsw-alias-label-tertiary);
  font-size: 13px;
  padding: 6px 0;
}

.dsh-divider-line {
  flex: 1;
  border-top: 0.5px solid var(--dsw-alias-border-l2);
}

/* ── Composer Card (28px panel radius + soft elevation) ──────── */
.dsh-composer-wrap {
  flex: none;
  display: flex;
  flex-direction: column;
  align-items: center;
  padding: 0 var(--dsh-composer-side-clearance) 8px;
  width: 100%;
}

.dsh-composer-card {
  position: relative;
  display: flex;
  flex-direction: column;
  gap: 10px;
  width: 100%;
  max-width: var(--dsh-composer-card-max-width);
  padding-top: 8px;
  border: 0;
  --dsw-elevation-stroke-color: var(--dsw-alias-border-l2);
  border-radius: var(--dsw-radius-panel);
  background: var(--dsw-specific-input-major);
  box-shadow: var(--dsw-elevation-soft);
}

.dsh-composer-card[data-no-workspace="true"] {
  --dsw-elevation-stroke-color: transparent;
  border: 1px dashed var(--dsw-alias-border-l4);
  cursor: pointer;
}

.dsh-composer-textarea {
  width: 100%;
  min-height: 40px;
  max-height: 280px;
  padding: 4px 14px 0;
  border: 0;
  outline: none;
  resize: none;
  background: transparent;
  color: var(--dsw-alias-label-primary);
  caret-color: var(--dsw-alias-state-business-primary);
  font-family: var(--dsw-font-family);
  font-size: var(--dsh-content-font-size, 14px);
  line-height: 24px;
}

.dsh-composer-textarea[data-hero="true"] {
  min-height: 52px;
}

.dsh-composer-textarea::placeholder {
  color: var(--dsw-alias-label-caption);
}

.dsh-composer-toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 4px 8px 8px;
}

.dsh-composer-tools-left,
.dsh-composer-tools-right {
  display: flex;
  align-items: center;
  gap: 8px;
}

.dsh-circle-add {
  width: 32px;
  height: 32px;
  border: 0;
  border-radius: 999px;
  background: var(--dsw-specific-selector);
  color: var(--dsw-alias-label-primary);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
}

.dsh-circle-add:hover {
  background: var(--dsw-alias-interactive-bg-hover-solid);
}

.dsh-pill-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 28px;
  padding: 0 8px;
  border: 0;
  border-radius: var(--dsw-radius-sm);
  background: transparent;
  color: var(--dsw-alias-label-secondary);
  font-family: inherit;
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
}

.dsh-pill-btn:hover {
  background: var(--dsw-alias-interactive-bg-hover);
  color: var(--dsw-alias-label-primary);
}

.dsh-pill-btn[data-active="true"] {
  background: var(--dsw-alias-state-business-tertiary);
  color: var(--dsw-alias-state-business-primary);
}

.dsh-send-btn {
  width: 32px;
  height: 32px;
  border: 0;
  border-radius: 999px;
  background: var(--dsw-alias-button-info-fill);
  color: var(--dsw-alias-label-on-color);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  transition: opacity 0.12s ease;
}

.dsh-send-btn:disabled {
  opacity: 0.4;
  cursor: default;
}

/* Composer dock stats row */
.dsh-composer-dock {
  display: flex;
  align-items: center;
  justify-content: center;
  flex-wrap: wrap;
  gap: 14px;
  padding-top: 6px;
  min-height: 24px;
  font-size: 12px;
  color: var(--dsw-alias-label-tertiary);
}

.dsh-stat-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 1px 6px;
  border: 0;
  border-radius: var(--dsw-radius-xs);
  background: transparent;
  color: var(--dsw-alias-label-tertiary);
  font-family: inherit;
  font-size: 12px;
  cursor: pointer;
}

.dsh-stat-pill:hover {
  background: var(--dsw-alias-interactive-bg-hover);
  color: var(--dsw-alias-label-secondary);
}

/* Trigger menu (/ or @) anchored above composer */
.dsh-trigger-popover {
  position: absolute;
  left: 12px;
  right: 12px;
  bottom: calc(100% + 8px);
  max-height: 220px;
  overflow-y: auto;
  padding: 6px;
  border-radius: var(--dsw-radius-md);
  background: var(--dsw-menu-surface-fill);
  backdrop-filter: var(--dsw-menu-backdrop-filter);
  box-shadow: var(--dsw-elevation-prominent);
  z-index: 40;
}

/* ── Trajectory View ──────────────────────────────────────────── */
.dsh-traj-wrap {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  background: var(--dsw-alias-bg-layer-1);
}

.dsh-traj-toolbar {
  flex: none;
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px 12px;
  padding: 6px 14px;
  border-bottom: 0.5px solid var(--dsw-alias-border-l2);
  font-size: 12px;
  color: var(--dsw-alias-label-secondary);
}

.dsh-traj-toggles {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}

.dsh-traj-toggle-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 6px;
  border: 0;
  border-radius: var(--dsw-radius-xs);
  background: transparent;
  color: var(--dsw-alias-label-secondary);
  font-family: inherit;
  font-size: 12px;
  cursor: pointer;
}

.dsh-traj-toggle-btn[data-active="true"] {
  color: var(--dsw-alias-label-primary);
  background: transparent;
}
.dsh-traj-search {
  height: 24px;
  width: 178px;
  padding: 0 10px;
  border: 0.5px solid var(--dsw-alias-border-l2);
  border-radius: var(--dsw-radius-sm);
  background: var(--dsw-alias-bg-base);
  color: var(--dsw-alias-label-primary);
  font-family: inherit;
  font-size: 12px;
  outline: none;
}

.dsh-traj-timeline {
  flex: none;
  display: grid;
  grid-template-columns: 44px 1fr;
  align-items: center;
  row-gap: 4px;
  padding: 6px 14px;
  border-bottom: 0.5px solid var(--dsw-alias-border-l2);
  font-size: 10px;
  color: var(--dsw-alias-label-tertiary);
}

.dsh-traj-lane-label {
  text-align: right;
  padding-right: 8px;
  line-height: 10px;
}

.dsh-traj-track {
  display: flex;
  align-items: center;
  gap: 2px;
  height: 10px;
}

.dsh-traj-seg {
  height: 8px;
  border-radius: 2px;
  flex: 1 1 0;
  background: transparent;
}

.dsh-traj-track-timed {
  position: relative;
  display: block;
}

.dsh-traj-seg-timed {
  position: absolute;
  top: 1px;
  height: 8px;
  border-radius: 2px;
}

.dsh-traj-seg-timed[data-kind="assistant"],
.dsh-traj-seg[data-active="true"][data-kind="assistant"] {
  background: #8b5cf6;
}
.dsh-traj-seg-timed[data-kind="tool"],
.dsh-traj-seg-timed[data-kind="subtool"],
.dsh-traj-seg[data-active="true"][data-kind="tool"],
.dsh-traj-seg[data-active="true"][data-kind="subtool"] {
  background: #f59e0b;
}
.dsh-traj-seg[data-active="true"][data-kind="system"] {
  background: var(--dsw-alias-label-tertiary);
}
.dsh-traj-seg[data-active="true"][data-kind="user"] {
  background: var(--dsw-alias-state-business-primary);
}
.dsh-traj-seg[data-active="true"][data-err="true"],
.dsh-traj-seg-timed[data-err="true"] {
  background: var(--dsw-alias-state-error-primary);
}
.dsh-tool-dur,
.dsh-traj-dur {
  font-size: 11px;
  color: var(--dsw-alias-label-tertiary);
  font-variant-numeric: tabular-nums;
  flex-shrink: 0;
}
.dsh-traj-table-wrap {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
}

.dsh-traj-table {
  width: 100%;
  border-collapse: collapse;
  table-layout: fixed;
}

.dsh-traj-tr {
  border-bottom: 0.5px solid var(--dsw-alias-border-l2);
  cursor: pointer;
}

.dsh-traj-tr:hover {
  background: var(--dsw-alias-interactive-bg-hover);
}

.dsh-traj-td-meta {
  width: 122px;
  padding: 5px 8px;
  vertical-align: middle;
  white-space: nowrap;
}

.dsh-traj-td-body {
  padding: 5px 12px 5px 4px;
  vertical-align: middle;
  min-width: 0;
}

.dsh-traj-body-row {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.dsh-traj-detail-tr td {
  padding: 0 12px 10px;
  border-bottom: 0.5px solid var(--dsw-alias-border-l2);
}

@media (max-width: 767px) {
  .dsh-traj-toolbar {
    flex-direction: column;
    align-items: flex-end;
    padding: 6px 10px;
    gap: 6px;
  }
  .dsh-traj-toggles {
    width: 100%;
  }
  .dsh-traj-search {
    width: 178px;
  }
  .dsh-traj-td-meta {
    width: 96px;
    padding: 5px 6px;
  }
}
.dsh-traj-row {
  display: grid;
  grid-template-columns: 54px 86px minmax(0, 1fr) auto;
  align-items: center;
  gap: 8px;
  padding: 7px 14px;
  border-bottom: 0.5px solid var(--dsw-alias-border-l1);
  font-size: 13px;
  cursor: pointer;
}

.dsh-traj-row:hover {
  background: var(--dsw-alias-interactive-bg-hover);
}

.dsh-traj-badge {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  height: 20px;
  padding: 0 6px;
  border-radius: 4px;
  font-family: var(--ds-font-family-code);
  font-size: 10px;
  font-weight: 600;
  letter-spacing: 0.03em;
}

.dsh-traj-badge[data-kind="system"] { background: var(--dsw-specific-selector); color: var(--dsw-alias-label-secondary); }
.dsh-traj-badge[data-kind="user"] { background: var(--dsw-alias-state-business-tertiary); color: var(--dsw-alias-state-business-primary); }
.dsh-traj-badge[data-kind="assistant"] { background: rgba(124, 58, 237, 0.12); color: var(--dsw-alias-state-done-primary); }
.dsh-traj-badge[data-kind="tool"] { background: var(--dsw-alias-state-warn-tertiary); color: var(--dsw-alias-state-warn-primary); }

.dsh-traj-preview {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--dsw-alias-label-primary);
}

.dsh-traj-json {
  grid-column: 1 / -1;
  margin-top: 6px;
  padding: 8px 10px;
  border-radius: var(--dsw-radius-sm);
  background: var(--dsw-alias-markdown-code-block);
  font-family: var(--ds-font-family-code);
  font-size: 11px;
  line-height: 16px;
  white-space: pre-wrap;
  overflow-x: auto;
}

/* ── Right Sidebar (Dockkit-style 38px tab strip + 38px header = 76px) ── */
.dsh-rightbar-col {
  position: relative;
  display: flex;
  flex-direction: column;
  min-width: 0;
  min-height: 0;
  height: 100%;
  background: var(--dsw-alias-bg-base);
  border-left: 0.5px solid var(--dsw-alias-border-l3);
  overflow: hidden;
  z-index: 12;
}

.dsh-rightbar-col[data-open="false"] {
  display: none;
}

.dsh-rightbar-col[data-fullscreen="true"] {
  position: fixed;
  inset: 0;
  width: 100vw !important;
  z-index: 40;
  border-left: 0;
}

.dsh-right-tabstrip {
  flex: none;
  display: flex;
  align-items: center;
  justify-content: space-between;
  height: 38px;
  padding: 0 8px;
  border-bottom: 0.5px solid var(--dsw-alias-border-l2);
  background: var(--dsw-specific-sidebar-fill);
}

.dsh-right-tabs {
  display: flex;
  align-items: center;
  gap: 4px;
  min-width: 0;
  overflow-x: auto;
}

.dsh-right-tab {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 28px;
  padding: 0 10px;
  border: 0;
  border-radius: var(--dsw-radius-sm);
  background: transparent;
  color: var(--dsw-alias-label-secondary);
  font-family: inherit;
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
}

.dsh-right-tab[data-active="true"] {
  background: var(--dsw-alias-bg-base);
  color: var(--dsw-alias-label-primary);
  box-shadow: var(--dsw-elevation-stroke);
}

.dsh-right-pane-header {
  flex: none;
  display: flex;
  align-items: center;
  justify-content: space-between;
  height: 38px;
  padding: 0 12px;
  border-bottom: 0.5px solid var(--dsw-alias-border-l3);
  font-size: 13px;
  color: var(--dsw-alias-label-secondary);
}

.dsh-right-pane-body {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 12px;
}

.dsh-file-row {
  width: 100%;
  display: flex;
  align-items: center;
  gap: 8px;
  height: 30px;
  padding: 0 8px;
  border: 0;
  border-radius: var(--dsw-radius-sm);
  background: transparent;
  color: var(--dsw-alias-label-primary);
  font-family: var(--ds-font-family-code);
  font-size: 12px;
  cursor: pointer;
  text-align: left;
}

.dsh-file-row:hover {
  background: var(--dsw-alias-interactive-bg-hover);
}

/* ── Global Full-Page Panels (Plugins, Automation Tasks) ─────── */
.dsh-page-wrap {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 28px clamp(20px, 4vw, 48px) 48px;
  display: flex;
  flex-direction: column;
  align-items: center;
}

.dsh-page-inner {
  width: 100%;
  max-width: 960px;
  display: flex;
  flex-direction: column;
  gap: 20px;
}

.dsh-page-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.dsh-page-title {
  margin: 0;
  font-size: 22px;
  font-weight: 600;
  line-height: 30px;
  color: var(--dsw-alias-label-primary);
}

.dsh-card-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
  gap: 12px;
}

.dsh-card {
  padding: 14px 16px;
  border-radius: var(--dsw-radius-lg);
  background: var(--dsw-alias-card-fill);
  box-shadow: var(--dsw-elevation-stroke);
  display: flex;
  flex-direction: column;
  gap: 6px;
}

/* ── Settings Modal (824x800, 28px panel radius) ─────────────── */
.dsh-modal-overlay {
  position: fixed;
  inset: 0;
  z-index: 1000;
  display: flex;
  align-items: center;
  justify-content: center;
}

.dsh-modal-mask {
  position: absolute;
  inset: 0;
  background: var(--dsw-alias-bg-mask-1);
}

.dsh-settings-panel {
  position: relative;
  z-index: 1;
  display: grid;
  grid-template-columns: 212px minmax(0, 1fr);
  grid-template-rows: auto minmax(0, 1fr);
  grid-template-areas:
    "title header"
    "nav options";
  width: 824px;
  height: min(800px, calc(100vh - 48px));
  max-width: calc(100vw - 48px);
  border-radius: var(--dsw-radius-panel);
  overflow: hidden;
  background: var(--dsw-alias-bg-layer-2);
  box-shadow: var(--dsw-elevation-prominent);
}

@media (max-width: 767px) {
  .dsh-settings-panel {
    width: 100vw;
    height: 100vh;
    max-width: 100vw;
    border-radius: 0;
    background: var(--dsw-alias-bg-layer-2);
    grid-template-columns: 1fr;
    grid-template-rows: auto auto minmax(0, 1fr);
    grid-template-areas:
      "header"
      "nav"
      "options";
  }
  .dsh-settings-title {
    display: none;
  }
  .dsh-settings-header {
    justify-content: space-between;
    padding: 12px 14px 4px 16px;
    height: 44px;
  }
  .dsh-settings-mobile-title {
    display: inline-block !important;
    font-size: 16px;
    font-weight: 500;
    color: var(--dsw-alias-label-primary);
  }
  .dsh-settings-nav {
    flex-direction: row !important;
    overflow-x: auto;
    padding: 4px 12px 8px !important;
    border-bottom: 0;
  }
  .dsh-settings-options {
    padding: 8px 16px 24px;
  }
  .dsh-settings-card {
    background: var(--dsw-alias-bg-layer-2);
  }
  .dsh-appearance-grid {
    grid-template-columns: 1fr !important;
  }
  .dsh-appearance-card {
    min-height: 76px;
    padding: 16px 12px;
  }
}
.dsh-settings-title {
  grid-area: title;
  padding: 22px 12px 8px 24px;
  font-size: 16px;
  font-weight: 500;
  line-height: 24px;
  color: var(--dsw-alias-label-primary);
}

.dsh-settings-nav {
  grid-area: nav;
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 10px 12px 16px;
  overflow-y: auto;
}

.dsh-settings-nav-cell {
  display: flex;
  align-items: center;
  gap: 8px;
  height: 40px;
  padding: 9px 16px 9px 12px;
  border: 0;
  border-radius: var(--dsw-radius-md);
  background: transparent;
  color: var(--dsw-alias-label-primary);
  font-family: inherit;
  font-size: 14px;
  line-height: 22px;
  cursor: pointer;
  white-space: nowrap;
  text-align: left;
}

.dsh-settings-nav-cell:hover {
  background: var(--dsw-alias-interactive-bg-hover);
}

.dsh-settings-nav-cell[aria-selected="true"] {
  background: var(--dsw-specific-sidebar-nav-item-active);
}

.dsh-settings-header {
  grid-area: header;
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
  height: 54px;
  padding: 20px 14px 8px 10px;
}

.dsh-settings-page-title {
  margin: 0 0 4px;
  font-size: 18px;
  line-height: 28px;
  font-weight: 500;
  color: var(--dsw-alias-label-primary);
}

.dsh-settings-options {
  grid-area: options;
  padding: 8px 24px 24px;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 24px;
}

.dsh-settings-group-label {
  font-size: 13px;
  font-weight: 500;
  line-height: 22px;
  color: var(--dsw-alias-label-primary);
  margin-bottom: 10px;
}

.dsh-settings-card {
  padding: 0 16px;
  border-radius: var(--dsw-radius-xl);
  border: 0.5px solid var(--dsw-alias-border-l4);
  background: var(--dsw-alias-bg-layer-2);
  overflow: hidden;
}

.dsh-settings-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 16px 0;
  border-bottom: 0.5px solid var(--dsw-alias-border-l2);
}

.dsh-settings-row:last-child {
  border-bottom: 0;
}

.dsh-settings-row-title {
  font-size: 14px;
  font-weight: 400;
  line-height: 22px;
  color: var(--dsw-alias-label-primary);
}

.dsh-settings-row-desc {
  font-size: 12px;
  line-height: 18px;
  color: var(--dsw-alias-label-tertiary);
  margin-top: 2px;
}

.dsh-appearance-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 8px;
  margin-top: 8px;
}

.dsh-appearance-card {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 4px;
  padding: 20px 12px;
  min-height: 84px;
  border-radius: var(--dsw-radius-xl);
  border: 0.5px solid transparent;
  background: var(--dsw-specific-selector);
  color: var(--dsw-alias-label-primary);
  font-family: inherit;
  font-size: 14px;
  line-height: 22px;
  cursor: pointer;
}

.dsh-appearance-card[data-selected="true"] {
  background: var(--dsw-alias-appearance-selected-fill);
  border-color: var(--dsw-alias-appearance-selected-border);
}

/* Custom dropdown trigger button (replaces native <select>) */
.dsh-dropdown-btn {
  display: inline-flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  height: 36px;
  min-width: 96px;
  flex-shrink: 0;
  padding: 0 12px;
  border: 0.5px solid var(--dsw-alias-border-l2);
  border-radius: var(--dsw-radius-sm);
  background: var(--dsw-specific-selector);
  color: var(--dsw-alias-label-primary);
  font-family: inherit;
  font-size: 13px;
  cursor: pointer;
  white-space: nowrap;
}
.dsh-dropdown-btn:hover {
  background: var(--dsw-alias-interactive-bg-hover-solid);
}

.dsh-font-stepper {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.dsh-font-num-box {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 32px;
  padding: 0 6px 0 10px;
  border-radius: var(--dsw-radius-sm);
  border: 0.5px solid var(--dsw-alias-border-l2);
  background: var(--dsw-specific-selector);
  font-size: 13px;
}

.dsh-step-arrows {
  display: flex;
  flex-direction: column;
  gap: 1px;
}

.dsh-step-btn {
  width: 17px;
  height: 12px;
  border: 0;
  padding: 0;
  border-radius: 3px;
  background: var(--dsw-alias-interactive-bg-hover);
  color: var(--dsw-alias-label-secondary);
  font-size: 8px;
  line-height: 12px;
  cursor: pointer;
}

/* Interactive composer takeover cards (Approval, Question, Plan Review) */
.dsh-takeover-card {
  width: 100%;
  max-width: var(--dsh-composer-card-max-width);
  padding: 14px 16px;
  border-radius: var(--dsw-radius-panel);
  background: var(--dsw-specific-input-major);
  --dsw-elevation-stroke-color: var(--dsw-alias-border-l3);
  box-shadow: var(--dsw-elevation-soft);
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.dsh-takeover-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: 13px;
  font-weight: 500;
  color: var(--dsw-alias-label-primary);
}

.dsh-takeover-code {
  padding: 8px 12px;
  border-radius: var(--dsw-radius-md);
  background: var(--dsw-alias-markdown-code-block);
  font-family: var(--ds-font-family-code);
  font-size: 12px;
  line-height: 18px;
  white-space: pre-wrap;
  color: var(--dsw-alias-label-primary);
}

.dsh-takeover-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
}

.dsh-primary-btn {
  height: 32px;
  padding: 0 14px;
  border: 0;
  border-radius: var(--dsw-radius-sm);
  background: var(--dsw-alias-button-info-fill);
  color: var(--dsw-alias-label-on-color);
  font-family: inherit;
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
}

.dsh-option-btn {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 8px 12px;
  border-radius: var(--dsw-radius-md);
  border: 0.5px solid var(--dsw-alias-border-l2);
  background: var(--dsw-alias-bg-layer-1);
  color: var(--dsw-alias-label-primary);
  font-family: inherit;
  font-size: 13px;
  cursor: pointer;
  text-align: left;
}

.dsh-option-btn:hover {
  background: var(--dsw-alias-interactive-bg-hover);
}

.dsh-error-row {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  padding: 6px 10px;
  border-radius: var(--dsw-radius-md);
  background: var(--dsw-alias-code-diff-deleted);
  color: var(--dsw-alias-state-error-primary);
  font-size: 13px;
}

.dsh-retry-row {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 4px 0;
  color: var(--dsw-alias-state-warn-primary);
  font-size: 13px;
}
.dsh-switch {
  position: relative;
  width: 36px;
  height: 20px;
  border: 0;
  border-radius: 999px;
  background: var(--dsw-alias-border-l4);
  cursor: pointer;
  padding: 0;
  flex: none;
}

.dsh-switch[aria-checked="true"] {
  background: var(--dsw-alias-state-business-primary);
}

.dsh-switch::after {
  content: "";
  position: absolute;
  top: 2px;
  left: 2px;
  width: 16px;
  height: 16px;
  border-radius: 999px;
  background: #ffffff;
  transition: transform 0.15s ease;
}

.dsh-switch[aria-checked="true"]::after {
  transform: translateX(16px);
}

.dsh-outline-btn {
  height: 30px;
  padding: 0 12px;
  border-radius: var(--dsw-radius-sm);
  border: 0.5px solid var(--dsw-alias-border-l3);
  background: var(--dsw-alias-bg-layer-1);
  color: var(--dsw-alias-label-primary);
  font-family: inherit;
  font-size: 13px;
  cursor: pointer;
}

.dsh-outline-btn:hover {
  background: var(--dsw-alias-interactive-bg-hover);
}

/* Toast banner */
.dsh-toast {
  position: fixed;
  bottom: 24px;
  left: 50%;
  transform: translateX(-50%);
  z-index: 1200;
  padding: 8px 14px;
  border-radius: var(--dsw-radius-md);
  background: var(--dsw-alias-toast-bg);
  color: var(--dsw-alias-toast-label);
  font-size: 13px;
  box-shadow: var(--dsw-elevation-prominent);
}

/* CSP-safe utility classes (replaces inline style attributes in innerHTML) */
.dsh-code-actions {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}
.dsh-code-pre-wrap {
  white-space: pre-wrap;
}
.dsh-code-pre-nowrap {
  white-space: pre;
}
.dsh-tool-diff-chip {
  font-family: var(--ds-font-family-code);
  font-size: 11px;
}
.dsh-tool-diff-add {
  color: var(--dsw-alias-file-diff-added-marker);
}
.dsh-tool-diff-del {
  color: var(--dsw-alias-file-diff-deleted-marker);
}
.dsh-tool-name {
  font-weight: 500;
  color: var(--dsw-alias-label-primary);
}
.dsh-tool-summary {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.dsh-tool-head-right {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
.dsh-option-desc {
  font-size: 12px;
  color: var(--dsw-alias-label-tertiary);
}
.dsh-traj-turn {
  font-size: 11px;
  color: var(--dsw-alias-label-tertiary);
}
.dsh-traj-chevron {
  color: var(--dsw-alias-label-tertiary);
}
.dsh-guide-card-title {
  display: flex;
  align-items: center;
  gap: 8px;
  font-weight: 500;
}
.dsh-muted-12 {
  font-size: 12px;
  color: var(--dsw-alias-label-tertiary);
}
.dsh-muted-13 {
  font-size: 13px;
  color: var(--dsw-alias-label-tertiary);
}
.dsh-muted-text {
  color: var(--dsw-alias-label-tertiary);
}
.dsh-card-row-between {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.dsh-shortcuts-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 12px;
}
.dsh-shortcuts-title {
  font-size: 16px;
}
.dsh-pin-icon {
  opacity: 0.65;
  display: inline-flex;
}
.dsh-thinking-badge {
  color: var(--dsw-alias-label-tertiary);
  margin-left: 2px;
  text-transform: capitalize;
}
.dsh-settings-mobile-title {
  display: none;
}
.dsh-tab-close-btn {
  display: inline-flex;
  opacity: 0.6;
}
.dsh-guide-card {
  cursor: pointer;
  text-align: left;
  border: 0;
}
.dsh-kbd-hint kbd {
  font-family: inherit;
  font-size: inherit;
  padding: 0 1px;
}

/* Markdown lists, headings, tables, and todo checklist */
.dsh-md-list {
  margin: 6px 0 8px 20px;
  padding: 0;
}
.dsh-md-list li {
  margin: 2px 0;
}
.dsh-md-heading {
  margin: 12px 0 6px;
  font-weight: 600;
  color: var(--dsw-alias-label-primary);
}
.dsh-md-table-wrap {
  overflow-x: auto;
  margin: 10px 0;
  border-radius: var(--dsw-radius-md);
  border: 0.5px solid var(--dsw-alias-border-l2);
}
.dsh-md-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 13px;
}
.dsh-md-table th,
.dsh-md-table td {
  padding: 6px 10px;
  border-bottom: 0.5px solid var(--dsw-alias-border-l2);
  text-align: left;
}
.dsh-md-table th {
  font-weight: 500;
  background: var(--dsw-alias-bg-layer-1);
}
.dsh-todo-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.dsh-todo-item {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
}
.dsh-todo-item[data-status="completed"] {
  color: var(--dsw-alias-label-tertiary);
  text-decoration: line-through;
}

/* Right sidebar Terminal tab (xterm.js 6.0.0) */
.dsh-term-root {
  display: flex;
  flex: 1;
  flex-direction: column;
  height: 100%;
  min-height: 240px;
  background: var(--dsw-alias-bg-base);
  color: var(--dsw-alias-label-primary);
}
.dsh-term-status {
  padding: 5px 12px;
  font-size: 12px;
  background: var(--dsw-alias-bg-layer-1);
  color: var(--dsw-alias-label-secondary);
}
.dsh-term-status[data-hidden="true"] {
  display: none;
}
.dsh-term-screen {
  flex: 1;
  min-height: 200px;
  min-width: 0;
  overflow: hidden;
  padding: 8px;
}


/* Attachment, context snippet, and quote chips rail above composer */
.dsh-composer-card[data-drag-over="true"] {
  --dsw-elevation-stroke-color: var(--dsw-alias-state-business-primary);
  box-shadow: 0 0 0 1.5px var(--dsw-alias-state-business-primary), var(--dsw-elevation-soft);
}
.dsh-attachment-rail {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  padding: 2px 12px 0;
}
.dsh-attachment-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  max-width: 240px;
  height: 26px;
  padding: 0 6px 0 8px;
  border-radius: var(--dsw-radius-sm);
  border: 0.5px solid var(--dsw-alias-border-l2);
  background: var(--dsw-alias-bg-layer-1);
  color: var(--dsw-alias-label-primary);
  font-size: 12px;
}
.dsh-attachment-chip[data-status="error"] {
  border-color: var(--dsw-alias-state-error-primary);
  color: var(--dsw-alias-state-error-primary);
}
.dsh-attachment-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.dsh-attachment-remove {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 18px;
  height: 18px;
  border: 0;
  border-radius: var(--dsw-radius-xs);
  background: transparent;
  color: var(--dsw-alias-label-tertiary);
  cursor: pointer;
  padding: 0;
}
.dsh-attachment-remove:hover {
  background: var(--dsw-alias-interactive-bg-hover);
  color: var(--dsw-alias-label-primary);
}
.dsh-ws-picker-wrap {
  position: relative;
  display: inline-flex;
}
.dsh-ws-picker-menu {
  top: calc(100% + 6px);
  left: 0;
  min-width: 220px;
  z-index: 60;
}
.dsh-aside-subhead {
  margin-top: 10px;
}
.dsh-aside-mini-btn {
  margin-left: auto;
  height: 20px;
  padding: 0 6px;
  border: 0.5px solid var(--dsw-alias-border-l2);
  border-radius: var(--dsw-radius-xs);
  background: transparent;
  color: var(--dsw-alias-label-secondary);
  font-family: inherit;
  font-size: 11px;
  cursor: pointer;
}
.dsh-aside-mini-btn:hover {
  background: var(--dsw-alias-interactive-bg-hover);
  color: var(--dsw-alias-label-primary);
}
.dsh-aside-wt-btn {
  margin-top: 6px;
  height: 26px;
  font-size: 12px;
  width: 100%;
}
.dsh-pane-action-btn {
  margin-left: auto;
  height: 24px;
  padding: 0 8px;
  font-size: 12px;
}
.dsh-files-toolbar,
.dsh-changes-bar {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding-bottom: 10px;
  margin-bottom: 10px;
  border-bottom: 0.5px solid var(--dsw-alias-border-l2);
}
.dsh-files-toolbar {
  flex-direction: row;
  align-items: center;
  justify-content: space-between;
}
.dsh-changes-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}
.dsh-changes-commit-row {
  display: flex;
  gap: 6px;
  align-items: center;
}
.dsh-text-input {
  flex: 1;
  min-width: 0;
  height: 30px;
  padding: 0 10px;
  border-radius: var(--dsw-radius-sm);
  border: 0.5px solid var(--dsw-alias-border-l2);
  background: var(--dsw-alias-bg-layer-1);
  color: var(--dsw-alias-label-primary);
  font-family: inherit;
  font-size: 12.5px;
}
.dsh-danger-btn {
  color: var(--dsw-alias-state-error-primary);
}
.dsh-file-row-wrap {
  display: flex;
  align-items: center;
  gap: 4px;
}
.dsh-file-row-wrap .dsh-file-row {
  flex: 1;
  min-width: 0;
}
.dsh-file-row-actions {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  flex-shrink: 0;
}
.dsh-ws-picker-row {
  display: flex;
  align-items: center;
  gap: 4px;
}
.dsh-ws-picker-row .dsh-menu-item {
  flex: 1;
  min-width: 0;
}
.dsh-loading-state {
  display: flex;
  align-items: center;
  justify-content: center;
  flex: 1;
  padding: 32px;
  font-size: 13px;
  color: var(--dsw-alias-label-secondary);
}
.dsh-shell-card {
  margin: 8px 0;
  padding: 10px 12px;
  border-radius: var(--dsw-radius-md);
  border: 0.5px solid var(--dsw-alias-border-l2);
  background: var(--dsw-alias-bg-layer-1);
}
.dsh-shell-card-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 12.5px;
  color: var(--dsw-alias-label-primary);
}
.dsh-shell-card-cmd {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.dsh-shell-card-out {
  margin: 8px 0 0;
  padding: 8px 10px;
  border-radius: var(--dsw-radius-sm);
  background: var(--dsw-alias-markdown-code-block);
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 12px;
  line-height: 1.45;
  white-space: pre-wrap;
  overflow-x: auto;
}
.dsh-composer-card[data-shell-mode="true"] {
  --dsw-elevation-stroke-color: var(--dsw-alias-state-business-primary);
  box-shadow: 0 0 0 1px var(--dsw-alias-state-business-primary), var(--dsw-elevation-soft);
}
.dsh-mode-badge {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 24px;
  padding: 0 8px;
  border-radius: var(--dsw-radius-pill);
  border: 0.5px solid var(--dsw-alias-border-l2);
  background: transparent;
  color: var(--dsw-alias-label-secondary);
  font-family: inherit;
  font-size: 12px;
  cursor: pointer;
}
.dsh-mode-badge[data-active="true"] {
  border-color: var(--dsw-alias-state-business-primary);
  color: var(--dsw-alias-state-business-primary);
}
.dsh-connect-form {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  padding: 12px 14px;
  align-items: center;
}
.dsh-select {
  height: 30px;
  padding: 0 8px;
  border-radius: var(--dsw-radius-sm);
  border: 0.5px solid var(--dsw-alias-border-l2);
  background: var(--dsw-alias-bg-layer-1);
  color: var(--dsw-alias-label-primary);
  font-family: inherit;
  font-size: 12.5px;
}
.dsh-aside-link-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  width: 100%;
  padding: 2px 0;
  border: 0;
  background: transparent;
  color: var(--dsw-alias-state-business-primary);
  font-family: inherit;
  font-size: 12px;
  text-align: left;
  cursor: pointer;
}
.dsh-aside-link-btn:hover {
  text-decoration: underline;
}
`;
