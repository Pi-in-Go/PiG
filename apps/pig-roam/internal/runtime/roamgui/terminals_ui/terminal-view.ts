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
const CELL_WIDTH = 8;
const CELL_HEIGHT = 18;
const CELL_BOLD = 1;
const CELL_ITALIC = 2;
const CELL_FAINT = 4;
const CELL_UNDERLINE = 8;
const CELL_STRIKE = 16;
const CELL_INVERSE = 32;
const CELL_INVISIBLE = 64;
const CELL_OVERLINE = 256;
const CELL_DECORATIONS = CELL_UNDERLINE | CELL_STRIKE | CELL_OVERLINE;
const SELECTION_HOLD_MS = 15_000;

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

type Painted = {
  readonly frame: TerminalFrame;
  readonly bar: TerminalFrame["Scrollbar"];
  readonly dpr: number;
};

function rawDpr(): number {
  const raw = Number((globalThis as { devicePixelRatio?: number }).devicePixelRatio);
  return Number.isFinite(raw) && raw > 0 ? raw : 1;
}

function currentDpr(): number {
  const raw = rawDpr();
  return raw > 1 ? Math.min(4, raw) : 1;
}

function shownBar(frame: TerminalFrame): TerminalFrame["Scrollbar"] {
  const bar = frame.Scrollbar;
  return bar && bar.Length > 0 && bar.Offset + bar.Length < bar.Total ? bar : undefined;
}

function sameCursor(a: TerminalFrame["Cursor"], b: TerminalFrame["Cursor"]): boolean {
  return a?.X === b?.X && a?.Y === b?.Y && a?.Style === b?.Style && a?.Color === b?.Color;
}

function isBatchableAscii(text: string): boolean {
  if (text.length !== 1) return false;
  const code = text.charCodeAt(0);
  return code >= 0x21 && code <= 0x7e;
}

type RunLimitCache = {
  measure: unknown;
  dpr: number;
  cellW: number;
  limits: Map<string, number>;
};

const runLimitCache = new WeakMap<CanvasRenderingContext2D, RunLimitCache>();

function getRunLimits(ctx: CanvasRenderingContext2D, dpr: number, cellW: number): Map<string, number> {
  const cached = runLimitCache.get(ctx);
  if (cached && cached.measure === ctx.measureText && cached.dpr === dpr && cached.cellW === cellW) {
    return cached.limits;
  }
  const limits = new Map<string, number>();
  runLimitCache.set(ctx, { measure: ctx.measureText, dpr, cellW, limits });
  return limits;
}

function drawCanvasRow(
  ctx: CanvasRenderingContext2D,
  frame: TerminalFrame,
  row: TerminalFrameRow,
  cellW: number,
  cellH: number,
  baseFont: string,
  longestRun: Map<string, number>,
): void {
  const cursor = frame.Cursor;
  const top = Math.round(row.Y * cellH);
  const h = Math.round(cellH);
  const textY = top + Math.round(h / 2);
  const cells = row.Cells;
  const len = cells.length;

  let lastFont = "";
  let lastFill = "";
  const setFill = (color: string) => {
    if (color !== lastFill) {
      ctx.fillStyle = color;
      lastFill = color;
    }
  };
  const setFont = (font: string) => {
    if (font !== lastFont) {
      ctx.font = font;
      lastFont = font;
    }
  };
  /** How many letters a run may have before its last is half a pixel off its cell: the font's advance adds up. */
  const runLimit = (font: string): number => {
    const cached = longestRun.get(font);
    if (cached !== undefined) return cached;
    if (typeof ctx.measureText !== "function") {
      longestRun.set(font, Infinity);
      return Infinity;
    }
    setFont(font);
    const w = ctx.measureText("M")?.width;
    if (typeof w !== "number" || !Number.isFinite(w)) {
      longestRun.set(font, Infinity);
      return Infinity;
    }
    const off = Math.abs(w - cellW);
    const limit = off > 0 ? Math.max(1, Math.floor(0.5 / off)) : Infinity;
    longestRun.set(font, limit);
    return limit;
  };

  // Pass 1: batch contiguous non-default background fills.
  let bgStart = -1;
  let bgEnd = 0;
  let bgColor = -1;
  const flushBg = () => {
    if (bgStart < 0) return;
    setFill(rgbHex(bgColor));
    ctx.fillRect(bgStart, top, bgEnd - bgStart, h);
    bgStart = -1;
  };
  for (let x = 0; x < len; x++) {
    const cell = cells[x]!;
    if (!cell.Width) continue;
    let fg = cell.Fg < 0 ? frame.Foreground : cell.Fg;
    let bg = cell.Bg < 0 ? frame.Background : cell.Bg;
    if (cell.Flags & CELL_INVERSE) {
      const tmp = fg;
      fg = bg;
      bg = tmp;
    }
    const atCursor = cursor && cursor.Y === row.Y && cursor.X === x;
    if (atCursor && cursor.Style === "block") {
      bg = typeof cursor.Color === "number" ? cursor.Color : fg;
    }
    if (bg !== frame.Background) {
      const left = Math.round(x * cellW);
      const right = left + Math.round(cell.Width * cellW);
      if (bgStart >= 0 && bgColor === bg && bgEnd === left) {
        bgEnd = right;
      } else {
        flushBg();
        bgStart = left;
        bgEnd = right;
        bgColor = bg;
      }
    } else {
      flushBg();
    }
  }
  flushBg();

  // Pass 2: batch contiguous single-width text runs with identical style; draw wide/decorated cells accurately.
  let runText = "";
  let runLeft = 0;
  let runNextX = -1;
  let runFg = -1;
  let runStyle = -1;
  const flushRun = () => {
    if (!runText) return;
    const faint = Boolean(runStyle & CELL_FAINT);
    const prefix =
      (runStyle & CELL_ITALIC ? "italic " : "") +
      (runStyle & CELL_BOLD ? "bold " : "");
    setFont(prefix + baseFont);
    setFill(rgbHex(runFg));
    if (faint) ctx.globalAlpha = 0.6;
    ctx.fillText(runText, runLeft, textY);
    if (faint) ctx.globalAlpha = 1;
    runText = "";
    runNextX = -1;
  };

  for (let x = 0; x < len; x++) {
    const cell = cells[x]!;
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

    const text = cell.Text;
    const inked = Boolean(text && text !== " ");
    const visible = !(cell.Flags & CELL_INVISIBLE);
    const styleKey = cell.Flags & (CELL_BOLD | CELL_ITALIC | CELL_FAINT);

    if (visible && inked) {
      const stylePrefix =
        (styleKey & CELL_ITALIC ? "italic " : "") +
        (styleKey & CELL_BOLD ? "bold " : "");
      const cellFont = stylePrefix + baseFont;
      if (cell.Width === 1 && isBatchableAscii(text) && runLimit(cellFont) > 1) {
        if (runText && runText.length < runLimit(cellFont) && runNextX === x && runFg === fg && runStyle === styleKey) {
          runText += text;
          runNextX = x + 1;
        } else {
          flushRun();
          runText = text;
          runLeft = left;
          runNextX = x + 1;
          runFg = fg;
          runStyle = styleKey;
        }
      } else {
        flushRun();
        const faint = Boolean(styleKey & CELL_FAINT);
        setFont(cellFont);
        setFill(rgbHex(fg));
        if (faint) ctx.globalAlpha = 0.6;
        ctx.fillText(text, left, textY, w); // a glyph of another font may be wider than its cells
        if (faint) ctx.globalAlpha = 1;
      }
    } else {
      flushRun();
    }

    if (visible && (cell.Flags & CELL_DECORATIONS)) {
      flushRun();
      const faint = Boolean(cell.Flags & CELL_FAINT);
      setFill(rgbHex(fg));
      if (faint) ctx.globalAlpha = 0.6;
      if (cell.Flags & CELL_UNDERLINE) ctx.fillRect(left, top + h - 2, w, 1);
      if (cell.Flags & CELL_STRIKE) ctx.fillRect(left, top + Math.floor(h / 2), w, 1);
      if (cell.Flags & CELL_OVERLINE) ctx.fillRect(left, top, w, 1);
      if (faint) ctx.globalAlpha = 1;
    }

    if (atCursor && cursor.Style !== "block") {
      flushRun();
      setFill(rgbHex(typeof cursor.Color === "number" ? cursor.Color : fg));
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
  flushRun();
}

// Paints the rows of `dirty` and those the cursor left and reached; every row when anything they share changed.
function drawFrameToCanvas(
  ctx: CanvasRenderingContext2D,
  frame: TerminalFrame,
  lines: readonly (TerminalFrameRow | undefined)[],
  cellW: number,
  cellH: number,
  painted: Painted | undefined,
  dirty: ReadonlySet<number>,
): Painted {
  const canvas = ctx.canvas;
  const cols = Math.max(1, frame.Cols || 80);
  const rows = Math.max(1, frame.Rows || 24);
  const dpr = currentDpr();
  const targetW = Math.round(cols * cellW);
  const targetH = Math.round(rows * cellH);
  const pixelW = Math.round(targetW * dpr);
  const pixelH = Math.round(targetH * dpr);
  const bar = shownBar(frame);
  const before = painted?.bar;
  const all = !painted || painted.dpr !== dpr || canvas.width !== pixelW || canvas.height !== pixelH ||
    painted.frame.Background !== frame.Background || painted.frame.Foreground !== frame.Foreground ||
    before?.Offset !== bar?.Offset || before?.Length !== bar?.Length || before?.Total !== bar?.Total;
  if (canvas.width !== pixelW) canvas.width = pixelW;
  if (canvas.height !== pixelH) canvas.height = pixelH;
  if (canvas.style) {
    const cssW = `${targetW}px`;
    const cssH = `${targetH}px`;
    if (canvas.style.width !== cssW) canvas.style.width = cssW;
    if (canvas.style.height !== cssH) canvas.style.height = cssH;
  }

  const todo = new Set(all ? lines.keys() : dirty);
  const oldCursor = painted?.frame.Cursor;
  if (!all && !sameCursor(oldCursor, frame.Cursor)) {
    if (oldCursor) todo.add(oldCursor.Y);
    if (frame.Cursor) todo.add(frame.Cursor.Y);
  }
  if (!all && !todo.size) return { frame, bar, dpr };

  if (typeof ctx.setTransform === "function") {
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  }
  const background = rgbHex(frame.Background ?? 0x101c1a);
  ctx.textBaseline = "middle";
  if (all) {
    ctx.fillStyle = background;
    ctx.fillRect(0, 0, targetW, targetH);
  }
  const fontSize = Math.max(10, Math.round(cellH * 0.78));
  const baseFont = `${fontSize}px ui-monospace, SFMono-Regular, Menlo, Consolas, monospace`;
  const longestRun = getRunLimits(ctx, dpr, cellW);
  for (const y of todo) {
    if (y < 0 || y >= rows) continue;
    const top = Math.round(y * cellH);
    const row = lines[y];
    ctx.save();
    ctx.beginPath();
    ctx.rect(0, top, targetW, Math.round(cellH));
    ctx.clip(); // Tall fallback glyphs must not leak into a row that stays as it is.
    if (!all) {
      ctx.fillStyle = background;
      ctx.fillRect(0, top, targetW, Math.round(cellH));
    }
    if (row) drawCanvasRow(ctx, frame, row, cellW, cellH, baseFont, longestRun);
    ctx.restore();
  }

  if (bar) {
    const bw = 3;
    const bh = Math.round(targetH * Math.max(0.04, bar.Length / bar.Total));
    const bt = Math.round(((targetH - bh) * bar.Offset) / (bar.Total - bar.Length));
    ctx.fillStyle = rgbHex(frame.Foreground ?? 0xe8f4f0);
    ctx.fillRect(targetW - bw, bt, bw, bh);
  }
  return { frame, bar, dpr };
}

function renderDOMRow(rowEl: HTMLElement, row: TerminalFrameRow, cursor: TerminalFrame["Cursor"]): void {
  setBoolAttr(rowEl, "data-wrapped", Boolean(row.Wrapped));
  clearEl(rowEl);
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
  let shown: TerminalFrame | undefined; // what the rows show, older than lastFrame while a selection holds them
  let painted: Painted | undefined;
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

  let stopped = false;
  let composing = false;
  let typed = "";
  function clearTyped(): void {
    typed = "";
    field.value = "";
  }

  function sendKey(input: KeyInput): void {
    if (stopped || currentRun.kind === "ended") return;
    release();
    clearTyped();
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
        if (stopped || currentRun.kind === "ended") return;
        release();
        clearTyped();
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
    if (touch && currentRun.kind === "running" && connState !== "disconnected") {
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

  let lastCols = 0, lastRows = 0;
  function fit(): void {
    if (connState !== "connected" || !content.clientWidth || !content.clientHeight) return;
    const cols = Math.min(300, Math.max(2, Math.floor(content.clientWidth / CELL_WIDTH)));
    const rows = Math.min(120, Math.max(1, Math.floor(content.clientHeight / CELL_HEIGHT)));
    if (cols === lastCols && rows === lastRows) return;
    lastCols = cols;
    lastRows = rows;
    props.onSend?.({ type: "resize", cols, rows });
  }
  if (typeof ResizeObserver === "function") {
    const observer = new ResizeObserver(fit);
    observer.observe(content);
    removers.push(() => observer.disconnect());
  }

  let remainder = 0;
  const onWheel = (ev: WheelEvent) => {
    if (!lastFrame || ev.ctrlKey || currentRun.kind === "ended") return;
    ev.preventDefault();
    remainder += ev.deltaY * (ev.deltaMode === 1 ? CELL_HEIGHT : ev.deltaMode === 2 ? content.clientHeight : 1);
    const delta = Math.trunc(remainder / CELL_HEIGHT);
    if (!delta) return;
    remainder -= delta * CELL_HEIGHT;
    release();
    const steps = Math.min(Math.abs(delta), 10);
    if (lastFrame.MouseTracking) {
      const box = content.getBoundingClientRect();
      const mouse = {
        action: "press", button: delta < 0 ? "wheelUp" : "wheelDown",
        x: ev.clientX - box.left, y: ev.clientY - box.top, width: box.width, height: box.height,
        cellWidth: CELL_WIDTH, cellHeight: CELL_HEIGHT, shift: ev.shiftKey, alt: ev.altKey,
      };
      for (let i = 0; i < steps; i++) props.onSend?.({ type: "mouse", mouse });
    } else if (lastFrame.AlternateScroll) {
      const code = delta < 0 ? "ArrowUp" : "ArrowDown";
      for (let i = 0; i < steps; i++) props.onSend?.({ type: "key", key: { code, key: code } });
    } else {
      props.onSend?.({ type: "scroll", delta });
    }
  };
  screen.addEventListener("wheel", onWheel, { passive: false });
  removers.push(() => screen.removeEventListener("wheel", onWheel));

  const onScreenClick = () => {
    if (field.hasAttribute("data-native-menu") || document.getSelection?.()?.toString()) return;
    if (typeof field.focus === "function") field.focus();
  };
  screen.addEventListener("click", onScreenClick);
  removers.push(() => screen.removeEventListener("click", onScreenClick));

  const onKeyDown = (ev: Event) => {
    const kev = ev as KeyboardEvent;
    const name = kev.key || "";
    if (!name || ["Shift", "Control", "Alt", "Meta", "CapsLock", "AltGraph"].includes(name)) return;
    if (kev.shiftKey && name === "Tab") return;
    if (kev.metaKey || composing || kev.isComposing || kev.keyCode === 229 ||
        name === "Unidentified" || name === "Dead" || kev.getModifierState?.("AltGraph")) return;
    if (kev.ctrlKey && (kev.code === "KeyV" ||
        (kev.code === "KeyC" && (kev.shiftKey || document.getSelection?.()?.toString())))) return;
    if (!kev.ctrlKey && !kev.altKey && !heldMods.ctrl && !heldMods.alt && Array.from(name).length === 1) return;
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
    if (composing || currentRun.kind === "ended") return;
    const value = field.value;
    if (typed === value) return;
    let same = 0;
    while (same < typed.length && typed.codePointAt(same) === value.codePointAt(same)) {
      same += typed.codePointAt(same)! > 0xffff ? 2 : 1;
    }
    const deleted = Array.from(typed.slice(same)).length;
    const text = value.slice(same).replace(/\r?\n/g, "\r");
    typed = value;
    if (heldMods.ctrl || heldMods.alt) {
      if (!deleted && text.length === 1) {
        const code = /^[a-z]$/i.test(text) ? `Key${text.toUpperCase()}` : /^\d$/.test(text) ? `Digit${text}` : "";
        sendKey({ code, key: text });
        return;
      }
      consumeModifiers();
    }
    release();
    props.onSend?.({ type: "text", text, deleted });
    if (text.includes("\r") || value.length > 500) clearTyped();
  };
  const startComposition = () => { composing = true; };
  const endComposition = () => { composing = false; onInput(); };
  const beforeInput = (ev: InputEvent) => {
    if (composing || ev.isComposing) return;
    if (ev.inputType === "insertLineBreak" || ev.inputType === "insertParagraph") {
      ev.preventDefault();
      sendKey({ code: "Enter", key: "Enter" });
    } else if (ev.inputType === "deleteContentBackward" && !field.value) {
      ev.preventDefault();
      sendKey({ code: "Backspace", key: "Backspace" });
    }
  };
  field.addEventListener("beforeinput", beforeInput);
  field.addEventListener("compositionstart", startComposition);
  field.addEventListener("compositionend", endComposition);
  removers.push(() => field.removeEventListener("beforeinput", beforeInput));
  removers.push(() => field.removeEventListener("compositionstart", startComposition));
  removers.push(() => field.removeEventListener("compositionend", endComposition));
  field.addEventListener("input", onInput);
  removers.push(() => field.removeEventListener("input", onInput));

  const onPaste = (ev: Event) => {
    const cev = ev as ClipboardEvent;
    const data = cev.clipboardData?.getData?.("text/plain");
    if (data === undefined || currentRun.kind === "ended") return;
    release();
    clearTyped();
    if (typeof cev.preventDefault === "function") cev.preventDefault();
    setPasteNote(undefined);
    props.onSend?.({ type: "paste", text: data });
    props.onKeyEncode?.([], data);
  };
  field.addEventListener("paste", onPaste);
  removers.push(() => field.removeEventListener("paste", onPaste));

  // Replacing a selected row loses the selection, its handles and the Copy menu. While one is held, frames only go
  // into `lines`; the server hears of it and answers the release with a full frame.
  let held = false;
  let holdTimer: ReturnType<typeof setTimeout> | undefined;
  function hasSelection(): boolean {
    const selection = document.getSelection?.();
    return Boolean(selection && !selection.isCollapsed && selection.rangeCount &&
      selection.getRangeAt(0).intersectsNode(rowsWrap));
  }
  function endHold(): boolean {
    clearTimeout(holdTimer);
    if (!held) return false;
    held = false;
    props.onSend?.({ type: "hold", hold: false });
    return true;
  }
  function release(): void {
    if (endHold() && lastFrame) paint(lastFrame, lines.keys(), true);
  }
  const onSelection = () => {
    if (!hasSelection() || currentRun.kind === "ended") return release();
    clearTimeout(holdTimer);
    if (!held) props.onSend?.({ type: "hold", hold: true });
    held = true;
    holdTimer = setTimeout(release, SELECTION_HOLD_MS);
  };
  document.addEventListener?.("selectionchange", onSelection);
  removers.push(() => document.removeEventListener?.("selectionchange", onSelection));

  // Repaint immediately when a window moves between 1x and HiDPI screens.
  let dprMedia: MediaQueryList | null = null;
  const onDprChange = () => {
    watchDpr();
    if (ctx2d && lastFrame && !held) {
      painted = drawFrameToCanvas(ctx2d, lastFrame, lines, CELL_WIDTH, CELL_HEIGHT, painted, new Set());
    }
  };
  const watchDpr = () => {
    if (dprMedia) {
      dprMedia.removeEventListener?.("change", onDprChange);
      dprMedia = null;
    }
    const mm = (globalThis as { matchMedia?: (q: string) => MediaQueryList }).matchMedia;
    if (typeof mm !== "function") return;
    try {
      dprMedia = mm(`(resolution: ${rawDpr()}dppx)`);
      dprMedia.addEventListener?.("change", onDprChange);
    } catch {
      dprMedia = null;
    }
  };
  if (ctx2d) {
    watchDpr();
    removers.push(() => {
      dprMedia?.removeEventListener?.("change", onDprChange);
      dprMedia = null;
      if (ctx2d) runLimitCache.delete(ctx2d);
    });
  }

  function paint(frame: TerminalFrame, changed: Iterable<number>, full: boolean): void {
    if (full) clearEl(rowsWrap);
    while (rowsWrap.children.length < lines.length) {
      rowsWrap.append(el("div", "pgt-screen-row"));
    }
    while (rowsWrap.children.length > lines.length) {
      const last = rowsWrap.children[rowsWrap.children.length - 1];
      if (last) last.remove();
    }
    // The canvas shows the cursor; without one the rows do, so the cursor's old and new row change with it.
    const text = new Set(changed);
    const dirty = new Set(text);
    const oldCursor = shown?.Cursor;
    if (!ctx2d && !sameCursor(oldCursor, frame.Cursor)) {
      if (oldCursor) text.add(oldCursor.Y);
      if (frame.Cursor) text.add(frame.Cursor.Y);
    }
    shown = frame;
    for (const y of text) {
      const row = lines[y];
      if (row) renderDOMRow(rowsWrap.children[y] as HTMLElement, row, ctx2d ? null : frame.Cursor);
    }
    if (ctx2d) {
      painted = drawFrameToCanvas(ctx2d, frame, lines, CELL_WIDTH, CELL_HEIGHT, full ? undefined : painted, dirty);
    }
  }

  function drawFrame(frame: TerminalFrame, force = false): void {
    lastFrame = frame;
    const rowCount = Math.max(0, frame.Rows || 0);
    const full = force || frame.Dirty === "full";
    if (full) lines = new Array(rowCount);
    else if (lines.length !== rowCount) lines.length = rowCount;

    const changed: number[] = [];
    for (const row of frame.Changed ?? []) {
      if (row.Y < 0 || row.Y >= rowCount) continue;
      lines[row.Y] = row;
      changed.push(row.Y);
    }
    if (frame.Cursor) {
      root.setAttribute("data-cursor-x", String(frame.Cursor.X));
      root.setAttribute("data-cursor-y", String(frame.Cursor.Y));
      root.setAttribute("data-cursor-style", frame.Cursor.Style || "block");
    } else {
      root.removeAttribute("data-cursor-x");
      root.removeAttribute("data-cursor-y");
      root.removeAttribute("data-cursor-style");
    }
    if (held && !force) return;
    paint(frame, changed, full);
  }

  function setConnectionState(next: ConnectionState): void {
    field.disabled = next !== "connected" || currentRun.kind === "ended";
    if (connState === next) return;
    connState = next;
    root.setAttribute("data-terminal-state", currentRun.kind === "ended" ? "ended" : connState);
    syncKeyRow();
    fit();
    props.onState?.(next);
  }

  function setRun(next: TerminalRun): void {
    currentRun = next;
    if (next.kind === "ended") release();
    field.disabled = next.kind === "ended" || connState !== "connected";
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
      stopped = true;
      for (const fn of removers) fn();
      removers.length = 0;
      endHold();
      if (lastFrame) {
        lines = [];
      }
    },
  };
}
