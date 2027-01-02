// Port of apps/p4/plugins/chrome/page-sheets.tsx
// Modal sheets for phone/corner navigation: AppsSheet, AccountSheet, ViewSheet.

import { createConnectionBadge, createPluginsChip } from "./chrome-menu.ts";
import { homeMark } from "./controls.ts";
import {
  type ChipState,
  type ConnectionStatus,
  type MeIdentity,
  type PageShown,
  type SwitcherEntry,
  type Translator,
  el,
  isSafeHref,
  makeTranslator,
} from "./types.ts";

export interface SheetFrameHandle {
  element: HTMLElement;
  close(): void;
}

function createSheetFrame(title: string, t: Translator, onClose: () => void, content: HTMLElement): SheetFrameHandle {
  const backdrop = el("div", {
    className: "pg-cs-sheet-backdrop",
    attrs: { role: "dialog", "aria-modal": "true", "aria-label": title, "data-sheet-backdrop": "" },
  });
  const panel = el("div", { className: "pg-cs-sheet-panel" });
  const head = el("div", { className: "pg-cs-sheet-head" });
  head.appendChild(el("h2", { className: "pg-cs-sheet-title", text: title }));
  const closeBtn = el("button", {
    className: "pg-cs-icon-btn",
    text: "✕",
    attrs: { type: "button", "aria-label": t("close"), "data-sheet-close": "" },
  });

  function close() {
    backdrop.remove();
    onClose();
  }

  closeBtn.addEventListener("click", close);
  backdrop.addEventListener("click", (ev) => {
    if (ev.target === backdrop) close();
  });
  backdrop.addEventListener("keydown", (ev) => {
    if (ev.key === "Escape") {
      ev.preventDefault();
      close();
    }
  });

  head.appendChild(closeBtn);
  panel.appendChild(head);
  panel.appendChild(content);
  backdrop.appendChild(panel);
  return { element: backdrop, close };
}

function createAccountSection(opts: {
  t: Translator;
  onNavigate?: (path: string, appId?: string) => void;
  onSignOut?: () => Promise<void> | void;
  onError: (msg: string) => void;
}): HTMLElement {
  const group = el("section", { className: "pg-cs-sheet-group" });
  const meLink = el("a", {
    className: "pg-cs-menu-item",
    text: opts.t("me"),
    attrs: { href: "/me", "data-account-me": "" },
  });
  meLink.addEventListener("click", (ev) => {
    if (opts.onNavigate) {
      ev.preventDefault();
      opts.onNavigate("/me", "me");
    }
  });
  const signOutBtn = el("button", {
    className: "pg-cs-menu-item",
    text: opts.t("signOut"),
    attrs: { type: "button", "data-account-sign-out": "" },
  });
  let pending = false;
  signOutBtn.addEventListener("click", async () => {
    if (pending || !opts.onSignOut) return;
    pending = true;
    signOutBtn.disabled = true;
    opts.onError("");
    try {
      await opts.onSignOut();
    } catch (err) {
      const msg = err instanceof Error && err.message ? err.message : opts.t("signOutFailed");
      opts.onError(msg);
    } finally {
      pending = false;
      signOutBtn.disabled = false;
    }
  });
  group.appendChild(meLink);
  group.appendChild(signOutBtn);
  return group;
}

export function createAppsSheet(opts: {
  page: PageShown;
  entries: SwitcherEntry[];
  homePath?: string;
  t?: Translator;
  onClose: () => void;
  onNavigate?: (path: string, appId?: string) => void;
  onSignOut?: () => Promise<void> | void;
}): SheetFrameHandle {
  const t = opts.t ?? makeTranslator("en");
  const body = el("div", { className: "pg-cs-sheet-group", attrs: { "data-apps-sheet": "" } });
  const appsGroup = el("section", { className: "pg-cs-sheet-group" });
  appsGroup.appendChild(el("div", { className: "pg-cs-sheet-label", text: t("apps") }));

  const homeHref = opts.homePath && isSafeHref(opts.homePath) ? opts.homePath : "/";
  const homeRow = el("a", {
    className: "pg-cs-menu-item",
    attrs: { href: homeHref, "data-switcher-home": "" },
  });
  homeRow.append(homeMark(), el("span", { className: "pg-cs-home-label", text: t("home") }));
  homeRow.addEventListener("click", (ev) => {
    if (opts.onNavigate) {
      ev.preventDefault();
      opts.onNavigate(homeHref, "home");
    }
  });
  appsGroup.appendChild(homeRow);

  const drawing = opts.page.kind === "app" ? opts.page.app : undefined;
  for (const entry of opts.entries) {
    const safePath = isSafeHref(entry.path) ? entry.path : "/";
    const isCurrent = entry.id === drawing;
    const row = el("a", {
      className: "pg-cs-menu-item",
      attrs: {
        href: safePath,
        "data-switcher-app": entry.id,
        "aria-current": isCurrent ? "page" : undefined,
      },
    });
    row.appendChild(el("span", { text: entry.title }));
    if (isCurrent) row.appendChild(el("span", { text: "✓", attrs: { "aria-hidden": "true" } }));
    row.addEventListener("click", (ev) => {
      if (opts.onNavigate) {
        ev.preventDefault();
        opts.onNavigate(safePath, entry.id);
      }
    });
    appsGroup.appendChild(row);
  }

  const errLine = el("p", { className: "pg-cs-error-line pg-cs-hidden", attrs: { role: "alert", "data-sheet-error": "" } });
  const accountGroup = createAccountSection({
    t,
    onNavigate: opts.onNavigate,
    onSignOut: opts.onSignOut,
    onError: (msg) => {
      errLine.textContent = msg;
      errLine.classList.toggle("pg-cs-hidden", !msg);
    },
  });

  body.appendChild(appsGroup);
  body.appendChild(el("div", { className: "pg-cs-menu-sep" }));
  body.appendChild(accountGroup);
  body.appendChild(errLine);

  return createSheetFrame(t("menu"), t, opts.onClose, body);
}

export function createAccountSheet(opts: {
  me?: MeIdentity;
  chip: ChipState;
  connection?: ConnectionStatus;
  t?: Translator;
  onClose: () => void;
  onNavigate?: (path: string, appId?: string) => void;
  onOpenPlugins?: () => void;
  onSignOut?: () => Promise<void> | void;
}): SheetFrameHandle {
  const t = opts.t ?? makeTranslator("en");
  const title = opts.me?.kind === "person" && opts.me.name ? opts.me.name : t("account");
  const body = el("div", { className: "pg-cs-sheet-group", attrs: { "data-account-sheet": "" } });

  const statusRow = el("div", { className: "pg-cs-chrome-menu" });
  const chipEl = createPluginsChip(opts.chip, { compact: false, t, onClick: opts.onOpenPlugins });
  if (chipEl) statusRow.appendChild(chipEl);
  const connEl = createConnectionBadge(opts.connection, t);
  if (connEl) statusRow.appendChild(connEl);
  if (statusRow.children.length > 0) body.appendChild(statusRow);

  const errLine = el("p", { className: "pg-cs-error-line pg-cs-hidden", attrs: { role: "alert", "data-sheet-error": "" } });
  const accountGroup = createAccountSection({
    t,
    onNavigate: opts.onNavigate,
    onSignOut: opts.onSignOut,
    onError: (msg) => {
      errLine.textContent = msg;
      errLine.classList.toggle("pg-cs-hidden", !msg);
    },
  });
  body.appendChild(accountGroup);
  body.appendChild(errLine);

  return createSheetFrame(title, t, opts.onClose, body);
}

export function createViewSheet(opts: {
  t?: Translator;
  onClose: () => void;
  onSlot: (target: HTMLElement | null) => void;
}): SheetFrameHandle {
  const t = opts.t ?? makeTranslator("en");
  const body = el("div", { className: "pg-cs-sheet-group", attrs: { "data-view-sheet": "" } });
  body.appendChild(el("div", { className: "pg-cs-sheet-label", text: t("thisTab") }));
  const slotContainer = el("div", { attrs: { "data-view-sheet-slot": "" } });
  body.appendChild(slotContainer);
  opts.onSlot(slotContainer);
  return createSheetFrame(t("view"), t, () => {
    opts.onSlot(null);
    opts.onClose();
  }, body);
}
