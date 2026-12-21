// Port of upstream apps/p4/plugins/terminals/terminal-view.tsx.
// Renders PiG Roam's server-side libghostty-vt JSON cell stream (NO browser WASM!):
// - In browsers with Canvas 2D: pixel-accurate cell rendering onto <canvas> with a
//   transparent selectable DOM row overlay.
// - In DOM-only / headless environments: styled DOM cell rows via CSS classes only.
// Includes hidden textarea input (IME, paste, keydown, beforeinput), clipboard paste
// fallback note, and the mobile/touch KeyRow shortcut bar.

import { clearEl, el, isTouchScreen, setBoolAttr } from "./dom-utils.ts";
import { createKeyRow, formatTmuxKeyName, NONE_MODIFIERS } from "./key-row.ts";
import { MESSAGES } from "./messages.ts";
import type {
  ConnectionState,
  KeyInput,
  StickyModifiers,
  TerminalFrame,
  TerminalFrameRow,
  TerminalRun,
} from "./types.ts";

// Cell attribute bitmask matching internal/terminals/vt.go.
const CELL_BOLD = 1;
const CELL_ITALIC = 2;
const CELL_FAINT = 4;
const CELL_UNDERLINE = 8;
const CELL_STRIKE = 16;
const CELL_INVERSE = 32;
const CELL_INVISIBLE = 64;
const CELL_OVERLINE = 256;

const rgbHex = (n: number): string => "#" + (n & 0xffffff).toString(16).padStart(6, "0");

export type TerminalViewProps = {
  readonly terminal: string;
  readonly run: TerminalRun;
  readonly initialFrame?: TerminalFrame;
  readonly showKeyRow?: boolean;
  readonly onState?: (state: ConnectionState) => void;
  readonly onSend?: (msg: Record<string, unknown>) => void;
  readonly onKeyEncode?: (tmuxKeys: readonly string[], paste?: string) => void;
  readonly onClipboardRead?: () => Promise<string>;
};

export type TerminalViewHandle = {
  readonly element: HTMLElement;
  readonly field: HTMLTextAreaElement;
  drawFrame: (frame: TerminalFrame, force?: boolean) => void;
  setConnectionState: (state: ConnectionState) => void;
  setRun: (run: TerminalRun) => void;
  setPasteNote: (note: string | undefined) => void;
  stop: () => void;
};

function drawFrameToCanvas(
  ctx: CanvasRenderingContext2D,
  frame: TerminalFrame,
  lines: readonly (TerminalFrameRow | undefined)[],
  cellW: number,
  cellH: number,
): void {
  const canvas = ctx.canvas;
  const cols = Math.max(1, frame.Cols || 80);
  const rows = Math.max(1, frame.Rows || 24);
  const targetW = Math.round(cols * cellW);
  const targetH = Math.round(rows * cellH);
  if (canvas.width !== targetW) canvas.width = targetW;
  if (canvas.height !== targetH) canvas.height = targetH;

  ctx.textBaseline = "middle";
  ctx.fillStyle = rgbHex(frame.Background ?? 0x101c1a);
  ctx.fillRect(0, 0, targetW, targetH);

  const fontSize = Math.max(10, Math.round(cellH * 0.78));
  const baseFont = `${fontSize}px ui-monospace, SFMono-Regular, Menlo, Consolas, monospace`;
  ctx.font = baseFont;

  const cursor = frame.Cursor;
  for (let y = 0; y < lines.length; y++) {
    const row = lines[y];
    if (!row) continue;
    const top = Math.round(row.Y * cellH);
    const h = Math.round(cellH);
    for (let x = 0; x < row.Cells.length; x++) {
      const cell = row.Cells[x]!;
      if (!cell.Width) continue;
      const left = Math.round(x * cellW);
      const w = Math.round(cell.Width * cellW);
      let fg = cell.Fg < 0 ? frame.Foreground : cell.Fg;
      let bg = cell.Bg < 0 ? frame.Background : cell.Bg;
      if (cell.Flags & CELL_INVERSE) {
        const tmp = fg;
        fg = bg;
        bg = tmp;
      }
      const atCursor = cursor && cursor.Y === row.Y && cursor.X === x;
      if (atCursor && cursor.Style === "block") {
        const tmp = fg;
        fg = bg;
        bg = typeof cursor.Color === "number" ? cursor.Color : tmp;
      }
      if (bg !== frame.Background) {
        ctx.fillStyle = rgbHex(bg);
        ctx.fillRect(left, top, w, h);
      }
      const text = cell.Text;
      if (!(cell.Flags & CELL_INVISIBLE) && text && text !== " ") {
        ctx.fillStyle = rgbHex(fg);
        ctx.globalAlpha = cell.Flags & CELL_FAINT ? 0.6 : 1;
        const prefix =
          (cell.Flags & CELL_ITALIC ? "italic " : "") +
          (cell.Flags & CELL_BOLD ? "bold " : "");
        ctx.font = prefix + baseFont;
        ctx.fillText(text, left, top + Math.round(h / 2), w);
        if (cell.Flags & CELL_UNDERLINE) ctx.fillRect(left, top + h - 2, w, 1);
        if (cell.Flags & CELL_STRIKE) ctx.fillRect(left, top + Math.floor(h / 2), w, 1);
        if (cell.Flags & CELL_OVERLINE) ctx.fillRect(left, top, w, 1);
        ctx.globalAlpha = 1;
      }
      if (atCursor && cursor.Style !== "block") {
        ctx.fillStyle = rgbHex(typeof cursor.Color === "number" ? cursor.Color : fg);
        if (cursor.Style === "bar") ctx.fillRect(left, top, 2, h);
        else if (cursor.Style === "underline") ctx.fillRect(left, top + h - 2, w, 2);
        else {
          ctx.fillRect(left, top, w, 1);
          ctx.fillRect(left, top + h - 1, w, 1);
          ctx.fillRect(left, top, 1, h);
          ctx.fillRect(left + w - 1, top, 1, h);
        }
      }
    }
  }

  const bar = frame.Scrollbar;
  if (bar && bar.Length > 0 && bar.Offset + bar.Length < bar.Total) {
    const bw = 3;
    const bh = Math.round(targetH * Math.max(0.04, bar.Length / bar.Total));
    const bt = Math.round(((targetH - bh) * bar.Offset) / (bar.Total - bar.Length));
    ctx.fillStyle = rgbHex(frame.Foreground ?? 0xe8f4f0);
    ctx.fillRect(targetW - bw, bt, bw, bh);
  }
}

function renderDOMRow(rowEl: HTMLElement, row: TerminalFrameRow, frame: TerminalFrame): void {
  setBoolAttr(rowEl, "data-wrapped", Boolean(row.Wrapped));
  clearEl(rowEl);
  const cursor = frame.Cursor;
  for (let x = 0; x < row.Cells.length; x++) {
    const cell = row.Cells[x]!;
    if (!cell.Width) continue;
    const atCursor = Boolean(cursor && cursor.Y === row.Y && cursor.X === x);
    const hasDecor = cell.Flags !== 0 || cell.Width === 2 || atCursor;
    const ch = cell.Flags & CELL_INVISIBLE ? " " : cell.Text || " ";
    if (!hasDecor && rowEl.ownerDocument) {
      rowEl.append(ch);
      continue;
    }
    const span = el("span", "pgt-cell");
    if (cell.Width === 2) span.classList.add("pgt-cell-wide");
    if (cell.Flags & CELL_BOLD) span.classList.add("pgt-cell-bold");
    if (cell.Flags & CELL_ITALIC) span.classList.add("pgt-cell-italic");
    if (cell.Flags & CELL_FAINT) span.classList.add("pgt-cell-faint");
    if (cell.Flags & CELL_UNDERLINE) span.classList.add("pgt-cell-underline");
    if (cell.Flags & CELL_STRIKE) span.classList.add("pgt-cell-strike");
    if (cell.Flags & CELL_OVERLINE) span.classList.add("pgt-cell-overline");
    if (cell.Flags & CELL_INVERSE) span.classList.add("pgt-cell-inverse");
    if (cell.Flags & CELL_INVISIBLE) span.classList.add("pgt-cell-invisible");
    if (atCursor && cursor) {
      span.classList.add(cursor.Style === "block" ? "pgt-cell-cursor-block" : "pgt-cell-cursor");
      span.setAttribute("data-cursor-style", cursor.Style || "block");
    }
    span.textContent = ch;
    rowEl.append(span);
  }
}

export function createTerminalView(props: TerminalViewProps): TerminalViewHandle {
  let currentRun: TerminalRun = props.run;
  let connState: ConnectionState = props.run.kind === "ended" ? "disconnected" : "connecting";
  let heldMods: StickyModifiers = { ...NONE_MODIFIERS };
  let lines: (TerminalFrameRow | undefined)[] = [];
  let lastFrame: TerminalFrame | undefined;
  let keyRowHandle: ReturnType<typeof createKeyRow> | null = null;
  const removers: (() => void)[] = [];

  const root = el("div", "pgt-terminal", {
    "data-terminal": props.terminal,
    "data-terminal-state": currentRun.kind === "ended" ? "ended" : connState,
  });

  const screen = el("div", "pgt-screen");
  const canvas = el("canvas", "pgt-canvas", { "aria-hidden": "true" });
  let ctx2d: CanvasRenderingContext2D | null = null;
  if (typeof canvas.getContext === "function") {
    try {
      ctx2d = canvas.getContext("2d");
    } catch {
      ctx2d = null;
    }
  }

  const content = el("div", ctx2d ? "pgt-content pgt-content-overlay" : "pgt-content", {
    "data-terminal-screen": "",
  });
  const rowsWrap = el("div", "pgt-screen-rows");
  content.append(rowsWrap);

  const field = el("textarea", "pgt-field", {
    "aria-label": MESSAGES.input,
    "data-terminal-input": "",
    autocapitalize: "off",
    autocomplete: "off",
    autocorrect: "off",
    spellcheck: "false",
  });

  if (ctx2d) screen.append(canvas);
  screen.append(content, field);
  root.append(screen);

  const pasteNoteEl = el("div", "pgt-paste-note", {
    role: "status",
    "data-terminal-paste-note": "",
    hidden: true,
  });
  root.append(pasteNoteEl);

  const touch = props.showKeyRow !== undefined ? props.showKeyRow : isTouchScreen();

  function setPasteNote(note: string | undefined): void {
    if (!note) {
      pasteNoteEl.textContent = "";
      pasteNoteEl.hidden = true;
    } else {
      pasteNoteEl.textContent = note;
      pasteNoteEl.hidden = false;
    }
  }

  function consumeModifiers(): StickyModifiers {
    const now = heldMods;
    if (now.ctrl || now.alt) {
      heldMods = { ...NONE_MODIFIERS };
      keyRowHandle?.setModifiers(heldMods);
    }
    return now;
  }

  function sendKey(input: KeyInput): void {
    const mods = consumeModifiers();
    const merged: KeyInput = {
      ...input,
      ctrl: Boolean(input.ctrl || mods.ctrl),
      alt: Boolean(input.alt || mods.alt),
    };
    props.onSend?.({ type: "key", key: merged });
    props.onKeyEncode?.([formatTmuxKeyName(merged)]);
  }

  function triggerPaste(): void {
    const read =
      props.onClipboardRead ??
      (typeof globalThis.navigator !== "undefined" &&
      globalThis.navigator.clipboard &&
      typeof globalThis.navigator.clipboard.readText === "function"
        ? () => globalThis.navigator.clipboard.readText()
        : () => Promise.reject(new Error("clipboard unavailable")));

    read().then(
      (text) => {
        setPasteNote(undefined);
        props.onSend?.({ type: "paste", text });
        props.onKeyEncode?.([], text);
      },
      () => {
        const isApple =
          typeof globalThis.navigator !== "undefined" &&
          /Mac|iPhone|iPad/i.test(globalThis.navigator.platform || "");
        setPasteNote(
          touch
            ? MESSAGES.pasteTouch
            : MESSAGES.pasteKey(isApple ? "⌘V" : "Ctrl+Shift+V"),
        );
      },
    );
  }

  const keyRowContainer = el("div", "pgt-keyrow-slot");
  function syncKeyRow(): void {
    clearEl(keyRowContainer);
    keyRowHandle = null;
    if (touch && currentRun.kind === "running") {
      keyRowHandle = createKeyRow({
        modifiers: heldMods,
        onModifiers: (next) => {
          heldMods = { ...next };
        },
        onKey: sendKey,
        onPaste: triggerPaste,
      });
      keyRowContainer.append(keyRowHandle.element);
    }
  }
  syncKeyRow();
  root.append(keyRowContainer);

  const onScreenClick = () => {
    if (field.hasAttribute("data-native-menu")) return;
    if (typeof field.focus === "function") field.focus();
  };
  screen.addEventListener("click", onScreenClick);
  removers.push(() => screen.removeEventListener("click", onScreenClick));

  const onKeyDown = (ev: Event) => {
    const kev = ev as KeyboardEvent;
    const name = kev.key || "";
    if (!name || ["Shift", "Control", "Alt", "Meta", "CapsLock", "AltGraph"].includes(name)) return;
    if (kev.shiftKey && name === "Tab") return;
    if (kev.metaKey) return;
    if (typeof kev.preventDefault === "function") kev.preventDefault();
    sendKey({
      code: kev.code || name,
      key: name,
      ctrl: Boolean(kev.ctrlKey),
      alt: Boolean(kev.altKey),
      shift: Boolean(kev.shiftKey),
      repeat: Boolean(kev.repeat),
    });
  };
  field.addEventListener("keydown", onKeyDown);
  removers.push(() => field.removeEventListener("keydown", onKeyDown));

  const onInput = () => {
    if (!field.value) return;
    const text = field.value;
    field.value = "";
    if (heldMods.ctrl || heldMods.alt) {
      if (text.length === 1) {
        sendKey({ code: `Key${text.toUpperCase()}`, key: text });
        return;
      }
      consumeModifiers();
    }
    props.onSend?.({ type: "text", text, deleted: 0 });
  };
  field.addEventListener("input", onInput);
  removers.push(() => field.removeEventListener("input", onInput));

  const onPaste = (ev: Event) => {
    const cev = ev as ClipboardEvent;
    const data = cev.clipboardData?.getData?.("text/plain");
    if (data === undefined) return;
    if (typeof cev.preventDefault === "function") cev.preventDefault();
    setPasteNote(undefined);
    props.onSend?.({ type: "paste", text: data });
    props.onKeyEncode?.([], data);
  };
  field.addEventListener("paste", onPaste);
  removers.push(() => field.removeEventListener("paste", onPaste));

  function drawFrame(frame: TerminalFrame, force = false): void {
    lastFrame = frame;
    const rowCount = Math.max(0, frame.Rows || 0);
    if (force || frame.Dirty === "full") {
      lines = new Array(rowCount);
      clearEl(rowsWrap);
    } else if (lines.length !== rowCount) {
      lines.length = rowCount;
    }

    while (rowsWrap.children.length < rowCount) {
      rowsWrap.append(el("div", "pgt-screen-row"));
    }
    while (rowsWrap.children.length > rowCount) {
      const last = rowsWrap.children[rowsWrap.children.length - 1];
      if (last) last.remove();
    }

    for (const row of frame.Changed ?? []) {
      if (row.Y < 0 || row.Y >= rowCount) continue;
      lines[row.Y] = row;
      const rowEl = rowsWrap.children[row.Y] as HTMLElement | undefined;
      if (rowEl) renderDOMRow(rowEl, row, frame);
    }

    if (frame.Cursor) {
      root.setAttribute("data-cursor-x", String(frame.Cursor.X));
      root.setAttribute("data-cursor-y", String(frame.Cursor.Y));
      root.setAttribute("data-cursor-style", frame.Cursor.Style || "block");
    }

    if (ctx2d) {
      drawFrameToCanvas(ctx2d, frame, lines, 8, 18);
    }
  }

  function setConnectionState(next: ConnectionState): void {
    connState = next;
    root.setAttribute("data-terminal-state", currentRun.kind === "ended" ? "ended" : connState);
    props.onState?.(next);
  }

  function setRun(next: TerminalRun): void {
    currentRun = next;
    root.setAttribute("data-terminal-state", currentRun.kind === "ended" ? "ended" : connState);
    syncKeyRow();
  }

  if (props.initialFrame) {
    drawFrame(props.initialFrame, true);
  }

  return {
    element: root,
    field,
    drawFrame,
    setConnectionState,
    setRun,
    setPasteNote,
    stop: () => {
      for (const fn of removers) fn();
      removers.length = 0;
      if (lastFrame) {
        lines = [];
      }
    },
  };
}
