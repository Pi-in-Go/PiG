// Port of apps/p4/plugins/chrome/app-switcher.tsx
// Chrome's switcher: pig Home link + current app trigger opening listed apps menu.

import { createCompactTip } from "./compact-tip.ts";
import { homeMark } from "./controls.ts";
import {
  type ChromeVariant,
  type PageShown,
  type SwitcherEntry,
  type Translator,
  el,
  isSafeHref,
  makeTranslator,
} from "./types.ts";

export interface AppSwitcherOptions {
  page: PageShown;
  entries: SwitcherEntry[];
  variant?: ChromeVariant;
  homePath?: string;
  t?: Translator;
  onNavigate?: (path: string, appId?: string) => void;
}

export interface AppSwitcherHandle {
  element: HTMLElement;
  isOpen(): boolean;
  setOpen(open: boolean): void;
  setVariant(variant: ChromeVariant): void;
  update(page: PageShown, entries?: SwitcherEntry[]): void;
}

function currentLabel(page: PageShown, t: Translator): string {
  if (page.kind === "app") return page.title;
  if (page.kind === "home") return t("home");
  return t("apps");
}

export function createAppSwitcher(opts: AppSwitcherOptions): AppSwitcherHandle {
  const t = opts.t ?? makeTranslator("en");
  let page = opts.page;
  let entries = opts.entries;
  let variant: ChromeVariant = opts.variant ?? "default";
  let open = false;
  const homeHref = opts.homePath && isSafeHref(opts.homePath) ? opts.homePath : "/";

  const root = el("div", {
    className: variant === "compact" ? "pg-cs-switcher pg-cs-switcher-compact" : "pg-cs-switcher",
    attrs: { "data-app-switcher": "" },
  });

  const homeLink = el("a", {
    className: "pg-cs-home-btn",
    attrs: {
      href: homeHref,
      "aria-label": t("home"),
      "data-switcher-home-link": "",
    },
  });
  homeLink.append(homeMark());
  homeLink.addEventListener("click", (ev) => {
    if (opts.onNavigate) {
      ev.preventDefault();
      open = false;
      renderPopup();
      opts.onNavigate(homeHref, "home");
    }
  });
  const homeTip = createCompactTip({
    label: t("home"),
    shown: variant === "compact",
    control: homeLink,
  });

  const trigger = el("button", {
    className: "pg-cs-switcher-trigger",
    attrs: {
      type: "button",
      "aria-haspopup": "menu",
      "aria-expanded": "false",
      "data-switcher": "",
    },
  });
  const triggerTip = createCompactTip({
    label: currentLabel(page, t),
    shown: variant === "compact" && page.kind === "app",
    control: trigger,
  });

  const popup = el("div", {
    className: "pg-cs-switcher-popup pg-cs-hidden",
    attrs: { role: "menu", "data-switcher-popup": "" },
  });

  function renderTrigger() {
    const label = currentLabel(page, t);
    const compactApp = variant === "compact" && page.kind === "app";
    triggerTip.setLabel(label);
    triggerTip.setShown(compactApp);
    if (compactApp) {
      trigger.setAttribute("aria-label", label);
      trigger.textContent = page.iconText ?? Array.from(label)[0]?.toUpperCase() ?? "•";
    } else {
      trigger.removeAttribute("aria-label");
      trigger.textContent = `${label} ▾`;
    }
    trigger.setAttribute("aria-expanded", open ? "true" : "false");
  }

  function renderPopup() {
    popup.classList.toggle("pg-cs-hidden", !open);
    trigger.setAttribute("aria-expanded", open ? "true" : "false");
    const drawing = page.kind === "app" ? page.app : undefined;
    const nodes: HTMLElement[] = [];
    for (const entry of entries) {
      const safePath = isSafeHref(entry.path) ? entry.path : "/";
      const isCurrent = entry.id === drawing;
      const item = el("a", {
        className: "pg-cs-menu-item",
        attrs: {
          role: "menuitem",
          href: safePath,
          "data-switcher-app": entry.id,
          "aria-current": isCurrent ? "page" : undefined,
        },
      });
      const main = el("span", { className: "pg-cs-menu-item-main" });
      if (entry.iconText) {
        main.appendChild(el("span", { text: entry.iconText, attrs: { "aria-hidden": "true" } }));
      }
      main.appendChild(el("span", { text: entry.title }));
      item.appendChild(main);
      if (isCurrent) {
        item.appendChild(el("span", { text: "✓", attrs: { "aria-hidden": "true", "data-switcher-check": "" } }));
      }
      item.addEventListener("click", (ev) => {
        if (opts.onNavigate) {
          ev.preventDefault();
          opts.onNavigate(safePath, entry.id);
        }
        open = false;
        renderPopup();
      });
      nodes.push(item);
    }
    popup.replaceChildren(...nodes);
  }

  trigger.addEventListener("click", () => {
    open = !open;
    renderPopup();
  });

  root.addEventListener("keydown", (ev) => {
    if (ev.key === "Escape" && open) {
      open = false;
      renderPopup();
      trigger.focus();
    }
  });

  root.appendChild(homeTip.element);
  root.appendChild(triggerTip.element);
  root.appendChild(popup);
  renderTrigger();
  renderPopup();

  return {
    element: root,
    isOpen: () => open,
    setOpen(next: boolean) {
      open = Boolean(next);
      renderPopup();
    },
    setVariant(next: ChromeVariant) {
      variant = next;
      root.className = variant === "compact" ? "pg-cs-switcher pg-cs-switcher-compact" : "pg-cs-switcher";
      homeTip.setShown(variant === "compact");
      renderTrigger();
    },
    update(nextPage: PageShown, nextEntries?: SwitcherEntry[]) {
      page = nextPage;
      if (nextEntries) entries = nextEntries;
      renderTrigger();
      renderPopup();
    },
  };
}

export function createPlacedSwitcher(
  ownBar: boolean,
  opts: AppSwitcherOptions
): AppSwitcherHandle | null {
  if (!ownBar) return null;
  return createAppSwitcher(opts);
}
