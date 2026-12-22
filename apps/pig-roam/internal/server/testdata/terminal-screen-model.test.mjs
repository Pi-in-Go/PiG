// SPDX-License-Identifier: MIT
// Drives the shipped Screen through every frame sequence up to a bound and compares its pixels, its selectable text
// and its reads of the page's layout with a new Screen given one full frame.
import assert from 'node:assert/strict';
import test from 'node:test';
import { Screen } from '../static/terminal-screen.js';

const WIDTH = 24, HEIGHT = 54, ROW = 18;

function page() {
  let reads = 0;
  const doc = {
    defaultView: { devicePixelRatio: 1, getComputedStyle: () => ({ fontSize: '14px', fontFamily: 'monospace' }) },
    createElement() {
      return {
        ownerDocument: doc, children: [],
        getBoundingClientRect: () => ({ left: 0, top: 0, width: 800, height: ROW }),
        append(child) {
          if (typeof child === 'string') child = { textContent: child };
          this.children.push(child);
          child.remove = () => this.children.splice(this.children.indexOf(child), 1);
        },
        get lastElementChild() { return this.children.at(-1); },
        replaceChildren() { this.children.length = 0; },
        toggleAttribute() {},
      };
    },
  };
  const area = doc.createElement();
  Object.defineProperty(area, 'clientWidth', { get: () => (reads++, WIDTH) });
  Object.defineProperty(area, 'clientHeight', { get: () => (reads++, HEIGHT) });
  let pixels = [], width = 0, height = 0, clip = null, path = null;
  const reset = () => { pixels = new Array(width * height).fill(''); };
  const canvas = {
    get width() { return width; }, set width(v) { width = v; reset(); },
    get height() { return height; }, set height(v) { height = v; reset(); },
    getContext: () => ctx,
  };
  const paint = (x, y, w, h, ink) => {
    const [cx, cy, cw, ch] = clip ?? [0, 0, width, height];
    for (let j = Math.max(y, cy, 0); j < Math.min(y + h, cy + ch, height); j++) {
      for (let i = Math.max(x, cx, 0); i < Math.min(x + w, cx + cw, width); i++) pixels[j * width + i] = ink(pixels[j * width + i]);
    }
  };
  const ctx = {
    canvas, globalAlpha: 1, glyphs: 0,
    save() {}, restore() { clip = null; }, beginPath() {}, rect(...r) { path = r; }, clip() { clip = path; },
    fillRect(...r) { const ink = this.fillStyle; paint(...r, () => ink); },
    clearRect(...r) { paint(...r, () => ''); },
    fillText(text, x, middle, w) { // a glyph taller than its row
      this.glyphs++;
      const ink = `+${text}${this.fillStyle}`;
      paint(x, middle - ROW / 2 - 2, w, ROW + 4, under => (under.length > 40 ? ink : under + ink));
    },
  };
  const screen = new Screen(area, canvas, doc.createElement());
  screen.measure();
  return {
    screen, ctx,
    draw(frame, force) {
      reads = 0;
      screen.draw(frame, () => {}, force);
      return reads;
    },
    look: () => pixels.join() + '\n' + screen.rows.children.map(r => r.children.map(c => c.textContent).join('')).join('\n'),
  };
}

const cursors = [null, { X: 0, Y: 0, Style: 'block' }, { X: 1, Y: 0, Style: 'bar' }, { X: 0, Y: 2, Style: 'hollow' }];
const bars = [undefined, { Total: 9, Offset: 0, Length: 3 }, { Total: 9, Offset: 4, Length: 3 }];
const all = [0, 1, 2];
const start = { letters: 'aaa', cursor: 1, bar: 0, rows: 3, light: false };

function frame(s, Dirty, changed) {
  return {
    Dirty, Cols: 3, Rows: s.rows, Foreground: s.light ? 0x111111 : 0xeeeeee, Background: s.light ? 0xffffff : 0,
    Cursor: cursors[s.cursor], Scrollbar: bars[s.bar],
    Changed: changed.filter(y => y < s.rows).map(Y => ({
      Y, Wrapped: false, Cells: [...`${s.letters[Y]} -`].map(Text => ({ Text, Width: 1, Flags: 0, Fg: -1, Bg: -1 })),
    })),
  };
}
const type = (s, y) => ({ ...s, letters: s.letters.slice(0, y) + (s.letters[y] === 'a' ? 'b' : 'a') + s.letters.slice(y + 1) });

function events(s) {
  const out = [];
  for (const y of all.slice(0, s.rows)) out.push([`row${y}`, type(s, y), 'partial', [y]]);
  for (const cursor of cursors.keys()) {
    if (cursor === s.cursor || cursors[cursor]?.Y >= s.rows) continue;
    out.push([`cursor${cursor}`, { ...s, cursor }, 'none', []]);
    out.push([`cursor${cursor}+row1`, type({ ...s, cursor }, 1), 'partial', [1]]);
  }
  for (const bar of bars.keys()) if (bar !== s.bar) out.push([`bar${bar}`, { ...s, bar }, 'none', []]);
  out.push(['theme', { ...s, light: !s.light }, 'full', all]);
  out.push(['resize', { ...s, rows: s.rows === 3 ? 2 : 3, cursor: s.cursor === 3 ? 0 : s.cursor }, 'full', all]);
  return out.map(([name, after, dirty, rows]) => ({ name, after, frame: frame(after, dirty, rows) }));
}

test('incremental frames show what one full frame shows, for every sequence up to seven', () => {
  const wanted = new Map();
  const want = s => {
    const key = JSON.stringify(s);
    if (!wanted.has(key)) {
      const fresh = page();
      fresh.draw(frame(s, 'full', all));
      wanted.set(key, fresh.look());
    }
    return wanted.get(key);
  };
  const seen = new Set([JSON.stringify(start)]);
  let frontier = [[start, []]], steps = 0;
  for (let depth = 0; depth < 7; depth++) {
    const next = [];
    for (const [state, route] of frontier) {
      for (const event of events(state)) {
        const path = [...route, event];
        const p = page();
        p.draw(frame(start, 'full', all));
        for (const step of path) {
          const reads = p.draw(step.frame);
          assert.equal(reads, 0, `drawing ${step.name} read the page's layout`);
        }
        steps++;
        assert.equal(p.look() === want(event.after), true, `screen differs after ${path.map(e => e.name).join(' ')}`);
        const key = JSON.stringify(event.after);
        if (seen.has(key)) continue;
        seen.add(key);
        next.push([event.after, path]);
      }
    }
    frontier = next;
  }
  console.log(`terminal screen: ${seen.size} screens, ${steps} frame steps`);
  assert.equal(seen.size, 336); // 8 texts, 2 themes, 3 bars; 4 cursors with 3 rows, 3 with 2
});
