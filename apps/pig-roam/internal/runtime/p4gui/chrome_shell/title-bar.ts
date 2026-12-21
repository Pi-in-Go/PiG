// Port of apps/p4/plugins/chrome/title-bar.tsx & title-bar-view.tsx
// Unified desktop title bar with active session tab bar, PiG Roam Home mark,
// showTitleBar control, and replaceable renderer helper. Pure DOM, zero inline styles.

import { type Translator, el, isSafeHref, makeTranslator } from "./types.ts";

export interface SessionTabItem {
  id: string;
  title: string;
  dirty?: boolean;
  closable?: boolean;
}

export interface TitleBarOptions {
  showTitleBar?: boolean;
  /** When true, the host or app draws its own Home control, so the PiG Roam mark is omitted. */
  ownWay?: boolean;
  homePath?: string;
  homeLabel?: string;
  tabs?: SessionTabItem[];
  activeTabId?: string;
  title?: string;
  items?: HTMLElement[];
  endItems?: HTMLElement[];
  t?: Translator;
  onHome?: (path: string) => void;
  onSelectTab?: (id: string) => void;
  onCloseTab?: (id: string) => void;
  onNewTab?: () => void;
}

export interface TitleBarHandle {
  element: HTMLElement;
  update(patch: Partial<Pick<TitleBarOptions, "showTitleBar" | "ownWay" | "tabs" | "activeTabId" | "title" | "items" | "endItems">>): void;
  getTabs(): SessionTabItem[];
  dispose(): void;
}

export type TitleBarRenderer = (opts: TitleBarRenderContext) => HTMLElement;

export interface TitleBarRenderContext {
  showTitleBar: boolean;
  ownWay: boolean;
  homePath: string;
  homeLabel: string;
  tabs: SessionTabItem[];
  activeTabId: string | undefined;
  title: string | undefined;
  items: HTMLElement[];
  endItems: HTMLElement[];
  t: Translator;
  onHome?: (path: string) => void;
  onSelectTab?: (id: string) => void;
  onCloseTab?: (id: string) => void;
  onNewTab?: () => void;
}

let customTitleBarRenderer: TitleBarRenderer | null = null;

/** Replace the default title bar view renderer (mirrors upstream TitleBarView token). */
export function registerTitleBarRenderer(renderer: TitleBarRenderer): () => void {
  const prev = customTitleBarRenderer;
  customTitleBarRenderer = renderer;
  return () => {
    if (customTitleBarRenderer === renderer) customTitleBarRenderer = prev;
  };
}

export function getTitleBarRenderer(): TitleBarRenderer {
  return customTitleBarRenderer ?? defaultTitleBarRenderer;
}

export function resetTitleBarRenderer(): void {
  customTitleBarRenderer = null;
}

export function defaultTitleBarRenderer(ctx: TitleBarRenderContext): HTMLElement {
  const bar = el("header", {
    className: "pg-cs-title-bar",
    attrs: {
      "data-title-bar": "",
      "data-top-bar": "desktop",
      role: "banner",
    },
  });

  if (!ctx.showTitleBar) {
    bar.classList.add("pg-cs-hidden");
    bar.setAttribute("data-title-bar-hidden", "");
    bar.setAttribute("aria-hidden", "true");
    return bar;
  }

  // PiG Roam Home mark (omitted when app/host provides its own Home control).
  if (!ctx.ownWay) {
    const safeHome = isSafeHref(ctx.homePath) ? ctx.homePath : "/";
    const homeLink = el("a", {
      className: "pg-cs-title-bar-home",
      attrs: {
        href: safeHome,
        "aria-label": ctx.homeLabel,
        title: ctx.homeLabel,
        "data-title-bar-home": "",
      },
    });
    const mark = el("span", {
      className: "pg-cs-pig-roam-mark",
      text: "PG",
      attrs: { "aria-hidden": "true" },
    });
    homeLink.appendChild(mark);
    homeLink.appendChild(el("span", { className: "pg-cs-title-bar-home-label", text: ctx.homeLabel }));
    homeLink.addEventListener("click", (ev) => {
      if (ctx.onHome) {
        ev.preventDefault();
        ctx.onHome(safeHome);
      }
    });
    bar.appendChild(homeLink);
  }

  // Active session tab bar.
  if (ctx.tabs.length > 0 || ctx.onNewTab) {
    const tabList = el("div", {
      className: "pg-cs-title-bar-tabs",
      attrs: {
        role: "tablist",
        "aria-label": ctx.t("tabs"),
        "data-title-bar-tabs": "",
      },
    });

    const tabButtons: HTMLButtonElement[] = [];

    for (const tab of ctx.tabs) {
      const isActive = tab.id === ctx.activeTabId;
      const tabWrap = el("div", {
        className: "pg-cs-title-bar-tab",
        attrs: {
          "data-title-bar-tab": tab.id,
          "data-active": isActive ? "true" : "false",
        },
      });
      const btn = el("button", {
        className: "pg-cs-title-bar-tab-btn",
        attrs: {
          type: "button",
          role: "tab",
          "aria-selected": isActive ? "true" : "false",
          tabindex: isActive ? "0" : "-1",
          "data-title-bar-tab-select": tab.id,
        },
      });
      btn.appendChild(el("span", { className: "pg-cs-title-bar-tab-label", text: tab.title }));
      if (tab.dirty) {
        btn.appendChild(
          el("span", {
            className: "pg-cs-title-bar-tab-dot",
            attrs: { "aria-hidden": "true", "data-title-bar-tab-dirty": "" },
          })
        );
      }
      btn.addEventListener("click", () => {
        ctx.onSelectTab?.(tab.id);
      });
      btn.addEventListener("keydown", (ev) => {
        const key = (ev as KeyboardEvent).key;
        if (key !== "ArrowLeft" && key !== "ArrowRight") return;
        const idx = tabButtons.indexOf(btn);
        if (idx < 0 || tabButtons.length < 2) return;
        ev.preventDefault();
        const nextIdx = key === "ArrowRight" ? (idx + 1) % tabButtons.length : (idx - 1 + tabButtons.length) % tabButtons.length;
        const nextBtn = tabButtons[nextIdx];
        nextBtn?.focus?.();
        const nextTab = ctx.tabs[nextIdx];
        if (nextTab) ctx.onSelectTab?.(nextTab.id);
      });
      tabButtons.push(btn);
      tabWrap.appendChild(btn);

      if (tab.closable !== false && ctx.onCloseTab) {
        const closeBtn = el("button", {
          className: "pg-cs-title-bar-tab-close",
          text: "✕",
          attrs: {
            type: "button",
            "aria-label": `${ctx.t("closeTab")}: ${tab.title}`,
            "data-title-bar-tab-close": tab.id,
          },
        });
        closeBtn.addEventListener("click", (ev) => {
          ev.stopPropagation();
          ctx.onCloseTab?.(tab.id);
        });
        tabWrap.appendChild(closeBtn);
      }

      tabList.appendChild(tabWrap);
    }

    if (ctx.onNewTab) {
      const addBtn = el("button", {
        className: "pg-cs-title-bar-new-tab",
        text: "+",
        attrs: {
          type: "button",
          "aria-label": ctx.t("newSessionTab"),
          "data-title-bar-new-tab": "",
        },
      });
      addBtn.addEventListener("click", () => {
        ctx.onNewTab?.();
      });
      tabList.appendChild(addBtn);
    }

    bar.appendChild(tabList);
  }

  // Optional title place.
  if (ctx.title) {
    bar.appendChild(
      el("span", {
        className: "pg-cs-title-bar-title",
        text: ctx.title,
        attrs: { "data-title-bar-title": "" },
      })
    );
  }

  // Plugin/page items slot.
  if (ctx.items.length > 0) {
    const itemsSlot = el("div", {
      className: "pg-cs-title-bar-slot",
      attrs: { "data-title-bar-slot": "items" },
    });
    for (const item of ctx.items) itemsSlot.appendChild(item);
    bar.appendChild(itemsSlot);
  }

  // End slot (chips, connection badge, account menu).
  const endSlot = el("div", {
    className: "pg-cs-title-bar-slot pg-cs-title-bar-end",
    attrs: { "data-title-bar-slot": "end" },
  });
  for (const item of ctx.endItems) endSlot.appendChild(item);
  bar.appendChild(endSlot);

  return bar;
}

export function createTitleBar(opts: TitleBarOptions = {}): TitleBarHandle {
  const t = opts.t ?? makeTranslator("en");
  const container = el("div", { className: "pg-cs-title-bar-host", attrs: { "data-title-bar-host": "" } });

  const state: TitleBarRenderContext = {
    showTitleBar: opts.showTitleBar !== false,
    ownWay: Boolean(opts.ownWay),
    homePath: opts.homePath ?? "/",
    homeLabel: opts.homeLabel ?? t("home"),
    tabs: [...(opts.tabs ?? [])],
    activeTabId: opts.activeTabId,
    title: opts.title,
    items: [...(opts.items ?? [])],
    endItems: [...(opts.endItems ?? [])],
    t,
    onHome: opts.onHome,
    onSelectTab: opts.onSelectTab,
    onCloseTab: opts.onCloseTab,
    onNewTab: opts.onNewTab,
  };

  function render() {
    const renderer = getTitleBarRenderer();
    container.replaceChildren(renderer(state));
  }

  render();

  return {
    element: container,
    update(patch) {
      if (patch.showTitleBar !== undefined) state.showTitleBar = patch.showTitleBar;
      if (patch.ownWay !== undefined) state.ownWay = patch.ownWay;
      if (patch.tabs !== undefined) state.tabs = [...patch.tabs];
      if (patch.activeTabId !== undefined) state.activeTabId = patch.activeTabId;
      if (patch.title !== undefined) state.title = patch.title;
      if (patch.items !== undefined) state.items = [...patch.items];
      if (patch.endItems !== undefined) state.endItems = [...patch.endItems];
      render();
    },
    getTabs() {
      return [...state.tabs];
    },
    dispose() {
      container.replaceChildren();
    },
  };
}
