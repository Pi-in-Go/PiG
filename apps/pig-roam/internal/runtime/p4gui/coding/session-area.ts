// Port of apps/p4/plugins/coding/session-area.tsx.
// Desktop pane/tab layout with pointer & keyboard drag-resize split ratio clamping (20..80% discrete data-split-pct,
// zero inline styles, localStorage persistence) and narrow SessionStrip switcher.

import { createIcon, el } from "./dom.ts";
import { renderSessionStrip, TRANSCRIPT_PANE_ID } from "./session-strip.ts";
import { MSG, type SessionPane } from "./types.ts";

export const SESSION_SPLIT_KEY = "pig-roam.coding.session-split";
export const DEFAULT_SPLIT_SHARE = 0.55;
export const MIN_SPLIT_SHARE = 0.2;
export const MAX_SPLIT_SHARE = 0.8;
export const SPLIT_KEY_STEP = 0.05;

export function clampSplitShare(share: number): number {
  if (!Number.isFinite(share)) return DEFAULT_SPLIT_SHARE;
  return Number(Math.min(MAX_SPLIT_SHARE, Math.max(MIN_SPLIT_SHARE, share)).toFixed(4));
}

export function quantizeSplitPct(share: number): string {
  const clamped = clampSplitShare(share);
  const rounded = Math.round((clamped * 100) / 5) * 5;
  return String(Math.min(80, Math.max(20, rounded)));
}

export function loadStoredSplitShare(storageKey = SESSION_SPLIT_KEY): number {
  try {
    if (typeof localStorage === "undefined") return DEFAULT_SPLIT_SHARE;
    const raw = localStorage.getItem(storageKey);
    if (!raw) return DEFAULT_SPLIT_SHARE;
    const num = Number(raw);
    if (!Number.isFinite(num)) return DEFAULT_SPLIT_SHARE;
    return clampSplitShare(num);
  } catch {
    return DEFAULT_SPLIT_SHARE;
  }
}

export function saveStoredSplitShare(share: number, storageKey = SESSION_SPLIT_KEY): void {
  try {
    if (typeof localStorage !== "undefined") {
      localStorage.setItem(storageKey, String(clampSplitShare(share)));
    }
  } catch {
    // Storage denied or unavailable.
  }
}

export interface SessionAreaOptions {
  panes: readonly SessionPane[];
  focused: string;
  narrow?: boolean;
  splitShare?: number;
  persistKey?: string;
  onResize?: (nextShare: number) => void;
  onFocus: (paneId: string) => void;
  onClose: (paneId: string) => void;
  onSeen?: (paneId: string) => void;
  stripEnd?: HTMLElement | null;
  addControl?: HTMLElement | null;
}

export function renderSessionArea(opts: SessionAreaOptions): HTMLElement {
  const persistKey = opts.persistKey ?? SESSION_SPLIT_KEY;
  let share = clampSplitShare(opts.splitShare ?? loadStoredSplitShare(persistKey));

  const area = el("div", {
    className: "pgc-area",
    dataset: { codingArea: opts.focused },
  });

  if (opts.onSeen && opts.focused !== TRANSCRIPT_PANE_ID) {
    opts.onSeen(opts.focused);
  }

  if (opts.narrow) {
    area.appendChild(
      renderSessionStrip({
        panes: opts.panes,
        focused: opts.focused,
        onFocus: opts.onFocus,
        onClose: opts.onClose,
        end: opts.stripEnd,
        addControl: opts.addControl,
      })
    );
    return area;
  }

  const byId = new Map(opts.panes.map((p) => [p.pane, p]));
  const chat = byId.get(TRANSCRIPT_PANE_ID) || opts.panes[0];
  const sidePanes = opts.panes.filter((p) => p !== chat);
  const activeSide = sidePanes.find((p) => p.pane === opts.focused) || sidePanes[0] || null;

  const grid = el("div", {
    className: activeSide ? "pgc-pane-grid pgc-pane-grid-split" : "pgc-pane-grid",
    dataset: {
      codingPaneGrid: activeSide ? "split" : "single",
      ...(activeSide ? { splitPct: quantizeSplitPct(share) } : {}),
    },
  });

  if (chat) {
    const chatTabBar = el("div", {
      className: "pgc-pane-tabs",
      children: [
        el("button", {
          className: opts.focused === chat.pane ? "pgc-pane-tab pgc-pane-tab-active" : "pgc-pane-tab",
          attrs: { type: "button", role: "tab", "aria-selected": String(opts.focused === chat.pane) },
          dataset: { codingPaneTab: chat.pane },
          children: [chat.icon ? createIcon(chat.icon) : null, el("span", { text: chat.title || MSG.chat })],
        }),
        !activeSide && opts.addControl ? opts.addControl : null,
      ],
    });
    const mainPane = el("div", {
      className: "pgc-pane",
      dataset: { codingPane: chat.pane, ...(opts.focused === chat.pane ? { focused: "" } : {}) },
      children: [
        chatTabBar,
        el("div", { className: "pgc-pane-body", children: [chat.render()] }),
      ],
    });
    mainPane.querySelector(`[data-coding-pane-tab="${chat.pane}"]`)?.addEventListener("click", () => {
      opts.onFocus(chat.pane);
    });
    grid.appendChild(mainPane);
  }

  if (activeSide) {
    const divider = el("div", {
      className: "pgc-pane-divider",
      attrs: {
        role: "separator",
        tabindex: "0",
        "aria-label": "Resize panes",
        "aria-orientation": "vertical",
        "aria-valuemin": "20",
        "aria-valuemax": "80",
        "aria-valuenow": quantizeSplitPct(share),
      },
      dataset: { codingDivider: "" },
    });

    const applyShare = (nextRaw: number) => {
      share = clampSplitShare(nextRaw);
      const pct = quantizeSplitPct(share);
      grid.dataset.splitPct = pct;
      grid.dataset.splitShare = share.toFixed(3);
      divider.setAttribute("aria-valuenow", pct);
      saveStoredSplitShare(share, persistKey);
      opts.onResize?.(share);
    };
    grid.dataset.splitShare = share.toFixed(3);

    divider.addEventListener("keydown", (ev) => {
      const ke = ev as KeyboardEvent;
      if (ke.key === "ArrowLeft" || ke.key === "ArrowUp") {
        ke.preventDefault();
        applyShare(share - SPLIT_KEY_STEP);
      } else if (ke.key === "ArrowRight" || ke.key === "ArrowDown") {
        ke.preventDefault();
        applyShare(share + SPLIT_KEY_STEP);
      } else if (ke.key === "Home") {
        ke.preventDefault();
        applyShare(MIN_SPLIT_SHARE);
      } else if (ke.key === "End") {
        ke.preventDefault();
        applyShare(MAX_SPLIT_SHARE);
      }
    });

    divider.addEventListener("pointerdown", (ev) => {
      const pe = ev as PointerEvent;
      if (pe.button !== undefined && pe.button !== 0) return;
      if (typeof window === "undefined" || typeof window.addEventListener !== "function") return;
      if (typeof grid.getBoundingClientRect !== "function") return;
      const rect = grid.getBoundingClientRect();
      if (rect.width <= 0) return;
      const startX = pe.clientX ?? 0;
      const baseShare = share;
      const pointerId = pe.pointerId ?? 0;
      grid.setAttribute("data-resizing", "");

      const onMove = (moveEv: Event) => {
        const me = moveEv as PointerEvent;
        if ((me.pointerId ?? 0) !== pointerId) return;
        const delta = ((me.clientX ?? 0) - startX) / rect.width;
        applyShare(baseShare + delta);
      };
      const onEnd = (endEv: Event) => {
        const ee = endEv as PointerEvent;
        if ((ee.pointerId ?? 0) !== pointerId) return;
        grid.removeAttribute("data-resizing");
        window.removeEventListener("pointermove", onMove, true);
        window.removeEventListener("pointerup", onEnd, true);
        window.removeEventListener("pointercancel", onEnd, true);
      };
      window.addEventListener("pointermove", onMove, true);
      window.addEventListener("pointerup", onEnd, true);
      window.addEventListener("pointercancel", onEnd, true);
    });

    grid.appendChild(divider);

    const tabBar = el("div", {
      className: "pgc-pane-tabs",
      attrs: { role: "tablist", "aria-label": MSG.views },
    });
    for (const p of sidePanes) {
      const isActive = p === activeSide;
      const tab = el("div", {
        className: isActive ? "pgc-pane-tab pgc-pane-tab-active" : "pgc-pane-tab",
        dataset: { codingPaneTabWrap: p.pane },
      });
      const tabBtn = el("button", {
        className: "pgc-pane-tab-btn",
        attrs: { type: "button", role: "tab", "aria-selected": String(isActive), title: p.title },
        dataset: { codingPaneTab: p.pane },
        children: [p.icon ? createIcon(p.icon) : null, el("span", { text: p.title })],
      });
      tabBtn.addEventListener("click", () => opts.onFocus(p.pane));
      tab.appendChild(tabBtn);
      if (p.unseen) {
        tab.appendChild(
          el("span", {
            className: "pgc-unseen-dot",
            attrs: { role: "img", "aria-label": MSG.unseen },
            dataset: { codingUnseen: p.pane },
          })
        );
      }
      if (p.closable) {
        const closeBtn = el("button", {
          className: "pgc-pane-tab-close",
          attrs: { type: "button", "aria-label": MSG.closeView(p.title) },
          dataset: { codingPaneClose: p.pane },
          children: [createIcon("close")],
        });
        closeBtn.addEventListener("click", (ev) => {
          ev.stopPropagation();
          opts.onClose(p.pane);
        });
        tab.appendChild(closeBtn);
      }
      tabBar.appendChild(tab);
    }
    if (opts.addControl) {
      tabBar.appendChild(opts.addControl);
    }

    const sidePaneEl = el("div", {
      className: "pgc-pane pgc-pane-side",
      dataset: { codingPane: activeSide.pane, ...(opts.focused === activeSide.pane ? { focused: "" } : {}) },
      children: [
        tabBar,
        el("div", { className: "pgc-pane-body", dataset: { codingView: activeSide.pane }, children: [activeSide.render()] }),
      ],
    });
    grid.appendChild(sidePaneEl);
  }

  area.appendChild(grid);
  return area;
}
