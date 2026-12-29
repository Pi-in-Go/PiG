// Port of apps/p4/plugins/chrome/text-size.tsx
// Device-local text zoom with upstream STEPS, Cmd/Ctrl +/-/0 shortcuts, cross-tab storage sync,
// and CSP-strict discrete CSS classes (pg-cs-scale-75 .. pg-cs-scale-300, zero inline styles).

import {
  TEXT_SIZE_KEY,
  type Translator,
  el,
  makeTranslator,
  safeStorageGet,
  safeStorageRemove,
  safeStorageSet,
} from "./types.ts";

export const TEXT_SIZE_STEPS: readonly number[] = [0.75, 0.8, 0.9, 1, 1.1, 1.25, 1.5, 1.75, 2, 2.5, 3];

function scaleClass(scale: number): string {
  return `pg-cs-scale-${Math.round(scale * 100)}`;
}

export function readStoredTextSize(): number {
  const raw = safeStorageGet(TEXT_SIZE_KEY);
  const val = raw === null ? NaN : Number(raw);
  return TEXT_SIZE_STEPS.includes(val) ? val : 1;
}

export function persistTextSize(scale: number): void {
  if (scale === 1) safeStorageRemove(TEXT_SIZE_KEY);
  else safeStorageSet(TEXT_SIZE_KEY, String(scale));
}

export function applyTextSize(scale: number): void {
  if (typeof document === "undefined" || !document.documentElement) return;
  const root = document.documentElement;
  for (const s of TEXT_SIZE_STEPS) root.classList.remove(scaleClass(s));
  if (scale !== 1) {
    root.classList.add(scaleClass(scale));
    root.dataset.textSize = String(Math.round(scale * 100));
  } else {
    delete root.dataset.textSize;
  }
}

export function stepTextSize(scale: number, by: -1 | 0 | 1): number {
  if (by === 0) return 1;
  const at = TEXT_SIZE_STEPS.indexOf(scale);
  const curIdx = at === -1 ? TEXT_SIZE_STEPS.indexOf(1) : at;
  const nextIdx = Math.min(TEXT_SIZE_STEPS.length - 1, Math.max(0, curIdx + by));
  return TEXT_SIZE_STEPS[nextIdx] ?? 1;
}

export function textSizeShortcutDirection(event: {
  key?: string;
  code?: string;
  metaKey?: boolean;
  ctrlKey?: boolean;
  altKey?: boolean;
  shiftKey?: boolean;
}): -1 | 0 | 1 | null {
  const mac =
    typeof navigator !== "undefined" && /Mac|iPhone|iPad/i.test(navigator.platform || navigator.userAgent || "");
  const modifier = mac ? Boolean(event.metaKey) && !event.ctrlKey : Boolean(event.ctrlKey) && !event.metaKey;
  if (!modifier || event.altKey) return null;
  switch (event.key) {
    case "=":
    case "+":
      return 1;
    case "-":
    case "_":
      return -1;
    case "0":
      return event.shiftKey ? null : 0;
    default:
      if (event.code === "Equal" || event.code === "NumpadAdd") return 1;
      if (event.code === "Minus" || event.code === "NumpadSubtract") return -1;
      return null;
  }
}

export interface TextSizeHoldHandle {
  getScale(): number;
  step(by: -1 | 0 | 1): number;
  setScale(scale: number): number;
  subscribe(fn: (scale: number) => void): () => void;
  dispose(): void;
}

export function createTextSizeHold(): TextSizeHoldHandle {
  let scale = readStoredTextSize();
  const listeners = new Set<(s: number) => void>();
  applyTextSize(scale);

  function notify() {
    for (const fn of [...listeners]) fn(scale);
  }

  function setScale(next: number): number {
    const valid = TEXT_SIZE_STEPS.includes(next) ? next : 1;
    scale = valid;
    applyTextSize(scale);
    persistTextSize(scale);
    notify();
    return scale;
  }

  function step(by: -1 | 0 | 1): number {
    return setScale(stepTextSize(scale, by));
  }

  const onKey = (ev: Event) => {
    const ke = ev as KeyboardEvent;
    const dir = textSizeShortcutDirection(ke);
    if (dir === null) return;
    ke.preventDefault();
    step(dir);
  };

  const onStorage = (ev: Event) => {
    const se = ev as StorageEvent;
    if (se.key !== TEXT_SIZE_KEY && se.key !== null) return;
    scale = readStoredTextSize();
    applyTextSize(scale);
    notify();
  };

  const win = typeof window !== "undefined" ? window : null;
  if (win && typeof win.addEventListener === "function") {
    win.addEventListener("keydown", onKey, { capture: true });
    win.addEventListener("storage", onStorage);
  }

  return {
    getScale: () => scale,
    step,
    setScale,
    subscribe(fn: (s: number) => void) {
      listeners.add(fn);
      return () => {
        listeners.delete(fn);
      };
    },
    dispose() {
      if (win && typeof win.removeEventListener === "function") {
        win.removeEventListener("keydown", onKey, { capture: true });
        win.removeEventListener("storage", onStorage);
      }
      applyTextSize(1);
    },
  };
}

export function createTextSizeControls(hold: TextSizeHoldHandle, t?: Translator): {
  element: HTMLElement;
  dispose(): void;
} {
  const tr = t ?? makeTranslator("en");
  const group = el("div", {
    className: "pg-cs-textsize-group",
    attrs: { role: "group", "aria-label": tr("textSize"), "data-text-size-controls": "" },
  });
  const decBtn = el("button", {
    className: "pg-cs-icon-btn",
    text: "A−",
    attrs: { type: "button", "aria-label": tr("zoomOut"), "data-text-size-dec": "" },
  });
  const readout = el("button", {
    className: "pg-cs-icon-btn pg-cs-textsize-readout",
    attrs: { type: "button", "aria-label": tr("textSizeReset"), "data-text-size-reset": "" },
  });
  const incBtn = el("button", {
    className: "pg-cs-icon-btn",
    text: "A+",
    attrs: { type: "button", "aria-label": tr("zoomIn"), "data-text-size-inc": "" },
  });

  function sync(scale: number) {
    readout.textContent = `${Math.round(scale * 100)}%`;
    decBtn.disabled = scale <= TEXT_SIZE_STEPS[0]!;
    incBtn.disabled = scale >= TEXT_SIZE_STEPS[TEXT_SIZE_STEPS.length - 1]!;
  }

  decBtn.addEventListener("click", () => hold.step(-1));
  readout.addEventListener("click", () => hold.step(0));
  incBtn.addEventListener("click", () => hold.step(1));

  const unsub = hold.subscribe(sync);
  sync(hold.getScale());

  group.appendChild(decBtn);
  group.appendChild(readout);
  group.appendChild(incBtn);

  return {
    element: group,
    dispose: unsub,
  };
}
