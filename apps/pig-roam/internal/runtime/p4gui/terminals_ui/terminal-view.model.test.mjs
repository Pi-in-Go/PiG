// SPDX-License-Identifier: MIT
// Drives the shipped terminal view through every order of server and person events up to a bound, and compares what
// it shows with a fresh view given one full frame.
import { describe, expect, test } from "bun:test";
import { createTestDOM } from "../dom_test_helper.mjs";
import { createTerminalView } from "./terminal-view.ts";

const COLS = 3;
const ROWS = 3;

// A canvas that remembers the last ink of every device pixel, honours clip and lets glyphs overflow their row by two
// pixels, as tall fallback glyphs do.
function fakeCanvas() {
  const ops = { fillRect: 0, fillText: 0 };
  let width = 0, height = 0, pixels = [];
  const reset = () => { pixels = new Array(width * height).fill("blank"); };
  const canvas = {
    get width() { return width; },
    set width(v) { width = v; reset(); },
    get height() { return height; },
    set height(v) { height = v; reset(); },
  };
  let clip = null, path = null;
  const stack = [];
  const paint = (x, y, w, h, ink) => {
    const x0 = Math.max(0, x, clip?.[0] ?? 0), y0 = Math.max(0, y, clip?.[1] ?? 0);
    const x1 = Math.min(width, x + w, clip ? clip[0] + clip[2] : width);
    const y1 = Math.min(height, y + h, clip ? clip[1] + clip[3] : height);
    for (let j = y0; j < y1; j++) for (let i = x0; i < x1; i++) pixels[j * width + i] = ink(pixels[j * width + i]);
  };
  const ctx = {
    canvas, ops, globalAlpha: 1, fillStyle: "", font: "", textBaseline: "",
    save() { stack.push(clip); },
    restore() { clip = stack.pop() ?? null; },
    beginPath() { path = null; },
    rect(...r) { path = r; },
    clip() { clip = path; },
    fillRect(x, y, w, h) {
      ops.fillRect++;
      const ink = this.fillStyle;
      paint(x, y, w, h, () => ink);
    },
    fillText(text, x, _y, w) {
      ops.fillText++;
      const ink = text + this.fillStyle;
      const top = Math.floor(_y / 18) * 18;
      paint(x, top - 2, w, 22, (under) => (under.length > 40 ? ink : `${under}+${ink}`));
    },
    pixels: () => `${width}x${height}:${pixels.join()}`,
  };
  return ctx;
}

function openView(withCanvas = true, onSend) {
  const doc = createTestDOM();
  const listeners = new Map();
  doc.addEventListener = (type, fn) => listeners.set(type, fn);
  doc.removeEventListener = (type, fn) => { if (listeners.get(type) === fn) listeners.delete(type); };
  let selection = null;
  doc.getSelection = () => selection;
  const create = doc.createElement;
  let ctx = null;
  doc.createElement = (tag) => {
    const node = create(tag);
    if (tag === "canvas" && withCanvas) {
      ctx = fakeCanvas();
      for (const side of ["width", "height"]) {
        Object.defineProperty(node, side, { get: () => ctx.canvas[side], set: (v) => { ctx.canvas[side] = v; } });
      }
      node.getContext = () => ctx;
    }
    return node;
  };
  const view = createTerminalView({
    terminal: "term-1", run: { kind: "running" }, showKeyRow: false, onSend,
  });
  view.setConnectionState("connected");
  const rows = view.element.querySelector(".pgt-screen-rows");
  return {
    doc, view, rows, listeners,
    get ctx() { return ctx; },
    select(on) {
      selection = on
        ? { isCollapsed: false, rangeCount: 1, getRangeAt: () => ({ intersectsNode: (n) => n === rows }), toString: () => "x" }
        : { isCollapsed: true, rangeCount: 0, toString: () => "" };
      listeners.get("selectionchange")?.();
    },
    text: () => rows.children.map((r) => r.textContent).join("\n"),
  };
}

const cells = (letter, cols) => Array.from({ length: cols }, (_, x) => ({
  Text: x === 0 ? letter : x === 1 ? "" : " ", Width: 1, Fg: -1, Bg: -1, Flags: x === 1 ? 8 : 0,
}));

const CURSORS = [null, { X: 0, Y: 0, Style: "block" }, { X: 1, Y: 0, Style: "bar" }, { X: 0, Y: 2, Style: "underline" }];
const BARS = [undefined, { Total: 9, Offset: 0, Length: 3 }, { Total: 9, Offset: 4, Length: 3 }];
const start = { letters: "aaa", cursor: 1, bar: 0, cols: COLS, light: false };

function frameOf(s, dirty, rows) {
  return {
    Dirty: dirty, Cols: s.cols, Rows: ROWS, Title: "",
    Foreground: s.light ? 0x111111 : 0xeeeeee, Background: s.light ? 0xffffff : 0x000000,
    Cursor: CURSORS[s.cursor], Scrollbar: BARS[s.bar],
    Changed: rows.map((Y) => ({ Y, Wrapped: false, Cells: cells(s.letters[Y], s.cols) })),
  };
}

const ALL = [0, 1, 2];
const setLetter = (s, y, c) => ({ ...s, letters: s.letters.slice(0, y) + c + s.letters.slice(y + 1) });
const flip = (c) => (c === "a" ? "b" : "a");

// Every event of the server that ends in one frame: [state after, frame].
function serverEvents(s) {
  const out = [];
  for (const y of ALL) {
    const n = setLetter(s, y, flip(s.letters[y]));
    out.push([`row${y}`, n, frameOf(n, "partial", [y])]);
  }
  for (const c of CURSORS.keys()) {
    if (c === s.cursor) continue;
    const n = { ...s, cursor: c };
    out.push([`cursor${c}`, n, frameOf(n, "none", [])]);
    const both = setLetter(n, 1, flip(s.letters[1]));
    out.push([`cursor${c}+row1`, both, frameOf(both, "partial", [1])]);
  }
  for (const b of BARS.keys()) {
    if (b === s.bar) continue;
    const n = { ...s, bar: b };
    out.push([`bar${b}`, n, frameOf(n, "none", [])]);
  }
  const wide = { ...s, cols: s.cols === COLS ? COLS + 1 : COLS };
  out.push(["resize", wide, frameOf(wide, "full", ALL)]);
  const light = { ...s, light: !s.light };
  out.push(["theme", light, frameOf(light, "full", ALL)]);
  return out;
}

const keyOf = (s) => JSON.stringify(s);

function explore(depth, check) {
  const seen = new Map([[keyOf(start), []]]);
  let frontier = [[start, []]];
  let steps = 0;
  for (let d = 0; d < depth && frontier.length; d++) {
    const next = [];
    for (const [state, path] of frontier) {
      for (const [name, after, frame] of serverEvents(state)) {
        steps++;
        const route = [...path, { name, frame, after }];
        check(route);
        if (!seen.has(keyOf(after))) {
          seen.set(keyOf(after), route);
          next.push([after, route]);
        }
      }
    }
    frontier = next;
  }
  return { states: seen.size, steps };
}

describe("terminal view renderer", () => {
  test("dirty-row frames show the same screen as one full frame, for every frame sequence up to seven", () => {
    const fresh = new Map();
    const want = (s) => {
      const key = keyOf(s);
      if (!fresh.has(key)) {
        const page = openView();
        page.view.drawFrame(frameOf(s, "full", ALL));
        fresh.set(key, { pixels: page.ctx.pixels(), text: page.text() });
      }
      return fresh.get(key);
    };
    const { states, steps } = explore(7, (route) => {
      const page = openView();
      page.view.drawFrame(frameOf(start, "full", ALL));
      for (const { frame } of route) page.view.drawFrame(frame);
      const last = route.at(-1).after;
      const names = route.map((r) => r.name).join(" ");
      if (page.ctx.pixels() !== want(last).pixels) throw new Error(`pixels differ after ${names}`);
      if (page.text() !== want(last).text) throw new Error(`text differs after ${names}`);
    });
    console.log(`terminal view renderer: ${states} screens, ${steps} frame steps`);
    expect(states).toBe(384); // 2^3 texts, 4 cursors, 3 scrollbars, 2 sizes, 2 themes
  });

  test("a one-row change repaints one row, and a moving cursor leaves the selectable text alone", () => {
    const page = openView();
    page.view.drawFrame(frameOf({ ...start, cursor: 0 }, "full", ALL));
    const ops = page.ctx.ops;
    ops.fillRect = ops.fillText = 0;
    page.view.drawFrame(frameOf({ ...start, cursor: 0, letters: "aba" }, "partial", [1]));
    expect(ops.fillText).toBe(1);
    const row = page.rows.children[0].childNodes[0];
    page.view.drawFrame(frameOf({ ...start, letters: "aba" }, "none", []));
    expect(page.rows.children[0].childNodes[0]).toBe(row);
    // Without a canvas the row itself shows the cursor.
    const plain = openView(false);
    plain.view.drawFrame(frameOf(start, "full", ALL));
    plain.view.drawFrame(frameOf({ ...start, cursor: 3 }, "none", []));
    expect(plain.rows.children[0].querySelector(".pgt-cell-cursor-block")).toBeNull();
    expect(plain.rows.children[2].querySelector(".pgt-cell-cursor")).not.toBeNull();
  });

  test("a selection keeps its rows through output, and its end shows the latest screen, in every order up to seven", () => {
    const realSet = globalThis.setTimeout, realClear = globalThis.clearTimeout;
    let timer = null;
    globalThis.setTimeout = (fn, ms) => (timer = { fn, ms });
    globalThis.clearTimeout = (t) => { if (timer === t) timer = null; };
    // What the person and the server can do next. The server stops sending while it holds, but frames already on
    // their way still arrive, and the release brings a full one.
    const moves = {
      row0: (m) => ({ ...m, screen: setLetter(m.screen, 0, flip(m.screen.letters[0])), dirty: [0] }),
      row1: (m) => ({ ...m, screen: setLetter(m.screen, 1, flip(m.screen.letters[1])), dirty: [1] }),
      cursor: (m) => ({ ...m, screen: { ...m.screen, cursor: m.screen.cursor === 1 ? 3 : 1 }, dirty: [] }),
      theme: (m) => ({ ...m, screen: { ...m.screen, light: !m.screen.light }, dirty: ALL }),
      select: (m) => ({ ...m, held: true }),
      deselect: (m) => ({ ...m, held: false }),
      key: (m) => ({ ...m, held: false }),
      wait: (m) => ({ ...m, held: false }),
      ended: (m) => ({ ...m, held: false, ended: true }),
    };
    const run = (route, withCanvas) => {
      timer = null;
      const sent = [];
      const page = openView(withCanvas, (msg) => sent.push(msg));
      page.view.drawFrame(frameOf(start, "full", ALL));
      let m = { screen: start, held: false, ended: false }, nodes = null;
      for (const name of route) {
        const before = m;
        m = moves[name](m);
        if (m.dirty) page.view.drawFrame(frameOf(m.screen, name === "theme" ? "full" : "partial", m.dirty));
        delete m.dirty;
        if (name === "select" && !m.ended) page.select(true);
        else if (name === "select") m = before;
        if (name === "deselect") page.select(false);
        if (name === "key") page.view.field.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", code: "Enter" }));
        if (name === "key" && before.ended) m = before;
        if (name === "wait") timer?.fn();
        if (name === "ended") page.view.setRun({ kind: "ended", exitCode: 0 });
        const at = route.join(" ");
        if (m.held) {
          nodes ??= [...page.rows.children];
          if (page.rows.children.some((n, i) => n !== nodes[i]) || page.text() !== nodes.text) {
            if (nodes.text !== undefined) throw new Error(`selected rows changed after ${at}`);
          }
          nodes.text = page.text();
          if (timer?.ms !== 15000) throw new Error(`the hold never expires after ${at}`);
        } else {
          nodes = null;
          if (timer) throw new Error(`a timer is left after ${at}`);
          const fresh = openView(withCanvas);
          fresh.view.drawFrame(frameOf(m.screen, "full", ALL));
          globalThis.document = page.doc;
          if (page.text() !== fresh.text()) throw new Error(`stale text after ${at}`);
          if (withCanvas && page.ctx.pixels() !== fresh.ctx.pixels()) throw new Error(`stale pixels after ${at}`);
        }
        const told = sent.filter((msg) => msg.type === "hold").at(-1)?.hold ?? false;
        if (told !== m.held) throw new Error(`the server believes hold=${told} after ${at}`);
      }
      page.view.stop();
      if (timer || page.listeners.size) throw new Error(`stop leaks after ${route.join(" ")}`);
      if (sent.filter((msg) => msg.type === "hold").at(-1)?.hold) throw new Error(`stop leaves a hold after ${route.join(" ")}`);
      return JSON.stringify(m) + (nodes?.text ?? "");
    };
    try {
      let total = 0;
      for (const withCanvas of [true, false]) {
        const seen = new Set([run([], withCanvas)]);
        let frontier = [[]];
        for (let depth = 0; depth < 7; depth++) {
          const next = [];
          for (const route of frontier) {
            for (const name of Object.keys(moves)) {
              const key = run([...route, name], withCanvas);
              if (!seen.has(key)) {
                seen.add(key);
                next.push([...route, name]);
              }
            }
          }
          frontier = next;
        }
        total += seen.size;
      }
      console.log(`terminal view selection: ${total} states`);
      expect(total).toBe(192);
    } finally {
      globalThis.setTimeout = realSet;
      globalThis.clearTimeout = realClear;
    }
  });

  test("an underlined blank is drawn", () => {
    const page = openView();
    page.view.drawFrame({ ...frameOf({ ...start, cursor: 0 }, "full", []), Changed: [
      { Y: 0, Wrapped: false, Cells: [{ Text: "", Width: 1, Fg: -1, Bg: -1, Flags: 8 }] },
    ] });
    expect(page.ctx.pixels()).toContain("#eeeeee");
  });

  test("one changed row of a full 80 by 24 screen costs that row's canvas work and no layout read", () => {
    const page = openView();
    const line = (Y, ch) => ({ Y, Wrapped: false, Cells: Array.from({ length: 80 }, () => ({ Text: ch, Width: 1, Fg: -1, Bg: -1, Flags: 0 })) });
    const frame = { Dirty: "full", Cols: 80, Rows: 24, Foreground: 0xeeeeee, Background: 0, Changed: Array.from({ length: 24 }, (_, y) => line(y, "a")) };
    page.view.drawFrame(frame);
    const ops = page.ctx.ops;
    ops.fillRect = ops.fillText = 0;
    page.view.drawFrame({ ...frame, Dirty: "partial", Changed: [line(7, "b")] });
    console.log(`one-row frame at 80x24: ${ops.fillText} fillText, ${ops.fillRect} fillRect`);
    expect(ops).toEqual({ fillRect: 1, fillText: 80 });
  });
});
