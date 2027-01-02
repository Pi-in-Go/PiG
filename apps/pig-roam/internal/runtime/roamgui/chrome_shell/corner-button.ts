// Port of apps/p4/plugins/chrome/corner-button.tsx
// Persistent menu button on whole-page views: menu popup on desktop, AppsSheet on phone.

import { homeMark } from "./controls.ts";
import { createAppsSheet, type SheetFrameHandle } from "./page-sheets.ts";
import { type PageShown, type SwitcherEntry, type Translator, el, makeTranslator } from "./types.ts";

export interface CornerButtonOptions {
  page: PageShown;
  entries: SwitcherEntry[];
  homePath?: string;
  sheetHost?: HTMLElement;
  t?: Translator;
  onNavigate?: (path: string, appId?: string) => void;
  onSignOut?: () => Promise<void> | void;
}

export function createPhoneCorner(opts: CornerButtonOptions): HTMLElement {
  const t = opts.t ?? makeTranslator("en");
  const wrap = el("div", { className: "pg-cs-corner" });
  const btn = el("button", {
    className: "pg-cs-icon-btn pg-cs-touch",
    text: "☰",
    attrs: {
      type: "button",
      "aria-label": t("menu"),
      "data-corner-button": "phone",
    },
  });
  let openSheet: SheetFrameHandle | null = null;
  btn.addEventListener("click", () => {
    if (openSheet) return;
    const host = opts.sheetHost ?? (typeof document !== "undefined" ? document.body : null);
    if (!host) return;
    openSheet = createAppsSheet({
      page: opts.page,
      entries: opts.entries,
      homePath: opts.homePath,
      t,
      onClose: () => {
        openSheet = null;
      },
      onNavigate: (path, appId) => {
        openSheet?.close();
        opts.onNavigate?.(path, appId);
      },
      onSignOut: opts.onSignOut,
    });
    host.appendChild(openSheet.element);
  });
  wrap.appendChild(btn);
  return wrap;
}

export function createDesktopCorner(opts: CornerButtonOptions): HTMLElement {
  const t = opts.t ?? makeTranslator("en");
  const wrap = el("div", { className: "pg-cs-corner" });
  let open = false;
  const btn = el("button", {
    className: "pg-cs-icon-btn",
    text: "☰",
    attrs: {
      type: "button",
      "aria-label": t("menu"),
      "aria-haspopup": "menu",
      "aria-expanded": "false",
      "data-corner-button": "desktop",
    },
  });
  const popup = el("div", {
    className: "pg-cs-corner-popup pg-cs-hidden",
    attrs: { role: "menu", "data-corner-popup": "" },
  });
  const errLine = el("p", { className: "pg-cs-error-line pg-cs-hidden", attrs: { role: "alert" } });

  function renderPopup() {
    popup.classList.toggle("pg-cs-hidden", !open);
    btn.setAttribute("aria-expanded", open ? "true" : "false");
    const drawing = opts.page.kind === "app" ? opts.page.app : undefined;
    const nodes: HTMLElement[] = [];

    const homeItem = el("button", {
      className: "pg-cs-menu-item",
      attrs: { type: "button", role: "menuitem", "data-switcher-home": "" },
    });
    homeItem.append(homeMark(), el("span", { className: "pg-cs-home-label", text: t("home") }));
    homeItem.addEventListener("click", () => {
      open = false;
      renderPopup();
      opts.onNavigate?.(opts.homePath ?? "/", "home");
    });
    nodes.push(homeItem);

    for (const entry of opts.entries) {
      const isCurrent = entry.id === drawing;
      const item = el("button", {
        className: "pg-cs-menu-item",
        attrs: {
          type: "button",
          role: "menuitem",
          "data-switcher-app": entry.id,
          "aria-current": isCurrent ? "page" : undefined,
        },
      });
      item.appendChild(el("span", { text: entry.title }));
      if (isCurrent) item.appendChild(el("span", { text: "✓", attrs: { "aria-hidden": "true" } }));
      item.addEventListener("click", () => {
        open = false;
        renderPopup();
        opts.onNavigate?.(entry.path, entry.id);
      });
      nodes.push(item);
    }

    nodes.push(el("div", { className: "pg-cs-menu-sep" }));
    const meItem = el("button", {
      className: "pg-cs-menu-item",
      text: t("me"),
      attrs: { type: "button", role: "menuitem", "data-account-me": "" },
    });
    meItem.addEventListener("click", () => {
      open = false;
      renderPopup();
      opts.onNavigate?.("/me", "me");
    });
    nodes.push(meItem);

    const signOutItem = el("button", {
      className: "pg-cs-menu-item",
      text: t("signOut"),
      attrs: { type: "button", role: "menuitem", "data-account-sign-out": "" },
    });
    signOutItem.addEventListener("click", async () => {
      errLine.classList.add("pg-cs-hidden");
      try {
        await opts.onSignOut?.();
        open = false;
        renderPopup();
      } catch (err) {
        errLine.textContent = err instanceof Error && err.message ? err.message : t("signOutFailed");
        errLine.classList.remove("pg-cs-hidden");
      }
    });
    nodes.push(signOutItem);
    nodes.push(errLine);
    popup.replaceChildren(...nodes);
  }

  btn.addEventListener("click", () => {
    open = !open;
    renderPopup();
  });
  wrap.addEventListener("keydown", (ev) => {
    if (ev.key === "Escape" && open) {
      open = false;
      renderPopup();
      btn.focus();
    }
  });

  renderPopup();
  wrap.appendChild(btn);
  wrap.appendChild(popup);
  return wrap;
}
