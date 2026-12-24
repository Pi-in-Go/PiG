// Port of upstream apps/p4/plugins/terminals/terminal-list.tsx.
// Desktop right-edge terminal list, with none its New over "No terminals", so the pane keeps its layout; its keyboard/pointer resizable splitter (using
// discrete CSS width classes rather than inline styles for strict CSP compliance).

import { el, readStorage, setBoolAttr, writeStorage } from "./dom-utils.ts";
import { MESSAGES } from "./messages.ts";
import { createNewButton } from "./new-terminal.ts";
import { createPaneButton } from "./pane-button.ts";
import { createTerminalMarkIcon, createUnseenMarker, TerminalNameCache } from "./terminal-mark.ts";
import type { PaneControls, TerminalRow, TerminalScreenSnapshot } from "./types.ts";

const WIDTH_STEP_KEY = "pi.terminals.list-width-step";
const MIN_STEP = 1;
const MAX_STEP = 7;
const DEFAULT_STEP = 3;

export type TerminalListProps = {
  readonly controls: PaneControls;
  readonly rows: readonly TerminalRow[];
  readonly screens: readonly TerminalScreenSnapshot[] | undefined;
  /** The terminal shown, none while there are none. */
  readonly shown: TerminalRow | undefined;
  readonly unseen: ReadonlySet<string>;
  readonly nameCache: TerminalNameCache;
};

function readWidthStep(): number {
  const raw = readStorage(WIDTH_STEP_KEY);
  const n = raw ? Number(raw) : NaN;
  if (Number.isFinite(n) && n >= MIN_STEP && n <= MAX_STEP) return Math.round(n);
  return DEFAULT_STEP;
}

/** The splitter and the list; updateTerminalList shows other rows in them. */
export function createTerminalList(props: TerminalListProps): [HTMLElement, HTMLElement] {
  let step = readWidthStep();

  const splitter = el("div", "pgt-splitter", {
    role: "separator",
    tabindex: "0",
    "aria-label": MESSAGES.resizeList,
    "aria-orientation": "vertical",
    "aria-valuemin": String(MIN_STEP),
    "aria-valuemax": String(MAX_STEP),
    "aria-valuenow": String(step),
    "data-terminals-splitter": "",
  });

  const nav = el("nav", `pgt-list pgt-list-w-${step}`, {
    "aria-label": MESSAGES.terminals,
    "data-terminals-list": "",
  });

  function applyStep(next: number): void {
    const clamped = Math.max(MIN_STEP, Math.min(MAX_STEP, next));
    if (clamped === step) return;
    nav.classList.remove(`pgt-list-w-${step}`);
    step = clamped;
    nav.classList.add(`pgt-list-w-${step}`);
    splitter.setAttribute("aria-valuenow", String(step));
    writeStorage(WIDTH_STEP_KEY, String(step));
  }

  splitter.addEventListener("keydown", (ev) => {
    const kev = ev as KeyboardEvent;
    if (kev.key === "ArrowLeft") {
      kev.preventDefault();
      applyStep(step + 1);
    } else if (kev.key === "ArrowRight") {
      kev.preventDefault();
      applyStep(step - 1);
    }
  });

  let dragStartX: number | null = null;
  let dragStartStep = step;
  splitter.addEventListener("pointerdown", (ev) => {
    const pev = ev as PointerEvent;
    if (typeof pev.button === "number" && pev.button !== 0) return;
    dragStartX = pev.clientX ?? 0;
    dragStartStep = step;
    if (typeof splitter.setPointerCapture === "function" && typeof pev.pointerId === "number") {
      try {
        splitter.setPointerCapture(pev.pointerId);
      } catch {
        // Ignore capture failures on synthetic events.
      }
    }
  });
  splitter.addEventListener("pointermove", (ev) => {
    if (dragStartX === null) return;
    const pev = ev as PointerEvent;
    const deltaPx = dragStartX - (pev.clientX ?? dragStartX);
    applyStep(dragStartStep + Math.round(deltaPx / 32));
  });
  splitter.addEventListener("pointerup", () => {
    dragStartX = null;
  });
  splitter.addEventListener("lostpointercapture", () => {
    dragStartX = null;
  });

  updateTerminalList(nav, props);
  return [splitter, nav];
}

/** Fills the list `nav` of createTerminalList. The splitter stays: a drag of it goes on, and so does its width. */
export function updateTerminalList(nav: HTMLElement, props: TerminalListProps): void {
  const { controls, rows, screens, shown, unseen, nameCache } = props;
  const names = nameCache.resolve(rows, screens);
  const head = el("div", "pgt-list-head");
  head.append(createNewButton(controls));

  if (rows.length === 0) {
    const none = el("span", "pgt-none", { "data-terminals-none": "" });
    none.textContent = MESSAGES.noTerminals;
    nav.replaceChildren(head, none);
    return;
  }

  const listEl = el("div", "pgt-rows", {
    role: "tree",
    "aria-label": MESSAGES.terminals,
  });

  const items: HTMLElement[] = [];
  const moveTo = (index: number): void => {
    const target = items[Math.max(0, Math.min(items.length - 1, index))];
    for (const item of items) item.setAttribute("tabindex", item === target ? "0" : "-1");
    target?.focus();
  };

  for (const row of rows) {
    const name = names.get(row.terminal) ?? MESSAGES.untitled(row.number);
    const isCurrent = row.terminal === shown?.terminal;
    const isUnseen = unseen.has(row.terminal);
    const isEnded = row.run.kind === "ended";

    const item = el("div", "pgt-row", {
      role: "treeitem",
      tabindex: isCurrent ? "0" : "-1",
      "aria-selected": String(isCurrent),
      "data-terminals-item": row.terminal,
    });
    setBoolAttr(item, "data-current", isCurrent);
    setBoolAttr(item, "data-terminals-ended", isEnded);
    setBoolAttr(item, "data-terminals-unseen", isUnseen);

    item.addEventListener("click", () => controls.show(row.terminal));
    item.addEventListener("keydown", (ev) => {
      const kev = ev as KeyboardEvent;
      if (kev.key === "Enter" || kev.key === " ") {
        kev.preventDefault();
        controls.show(row.terminal);
        return;
      }
      const at = items.indexOf(item);
      const to = kev.key === "ArrowDown" ? at + 1 : kev.key === "ArrowUp" ? at - 1
        : kev.key === "Home" ? 0 : kev.key === "End" ? items.length - 1 : undefined;
      if (to === undefined) return;
      kev.preventDefault();
      moveTo(to);
    });

    const icon = el("span", "pgt-row-icon");
    icon.append(createTerminalMarkIcon(row));
    item.append(icon);

    const label = el("span", "pgt-row-label", { title: name });
    label.textContent = name;
    item.append(label);

    if (isUnseen) {
      item.append(createUnseenMarker(MESSAGES.unseen));
    }

    const closeWrap = el("span", "pgt-row-close");
    const killBtn = createPaneButton({
      label: isEnded ? MESSAGES.remove(row.number) : MESSAGES.kill(row.number),
      icon: "close",
      disabled: controls.pending,
      narrow: controls.narrow,
      data: { "data-terminals-kill": row.terminal },
      onClick: (ev) => {
        ev.stopPropagation();
        controls.kill(row);
      },
      onKeyDown: (ev) => {
        ev.stopPropagation();
      },
    });
    closeWrap.append(killBtn);
    item.append(closeWrap);

    items.push(item);
    listEl.append(item);
  }

  nav.replaceChildren(head, listEl);
}
