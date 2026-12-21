import assert from 'node:assert/strict';
import test from 'node:test';
import { Screen } from '../static/terminal-screen.js';

const cell = (Text, Width = 1, Flags = 0, Fg = -1, Bg = -1) => ({ Text, Width, Flags, Fg, Bg });
const row = (Y, Cells, Wrapped = false) => ({ Y, Cells, Wrapped });

// A synthetic grid with fractional character advances. Record the device
// pixels sent to the canvas independently of the DOM text used for copying.
function grid(devicePixelRatio = 1) {
  const doc = {
    defaultView: {
      devicePixelRatio,
      getComputedStyle: () => ({ fontSize: '14px', fontFamily: 'monospace' }),
    },
    createElement() {
      return {
        ownerDocument: doc, children: [], attributes: new Set(),
        getBoundingClientRect: () => ({ left: 20, top: 30, width: 850, height: 18 }),
        append(child) {
          if (typeof child === 'string') child = { textContent: child };
          this.children.push(child);
          child.remove = () => this.children.splice(this.children.indexOf(child), 1);
        },
        replaceChildren() { this.children.length = 0; },
        toggleAttribute(key, on) { if (on) this.attributes.add(key); else this.attributes.delete(key); },
      };
    },
  };
  const area = Object.assign(doc.createElement(), { clientWidth: 170, clientHeight: 54 });
  const rects = [], glyphs = [], cursors = [];
  const canvas = { getContext: () => ctx };
  const ctx = {
    canvas, globalAlpha: 1,
    save() {}, restore() {}, beginPath() {}, rect() {}, clip() {},
    fillRect(...bounds) { rects.push([this.fillStyle, this.globalAlpha, ...bounds]); },
    clearRect(...bounds) { rects.push(['clear', ...bounds]); },
    fillText(text, x, y, width) { glyphs.push([text, x, y, width, this.fillStyle, this.globalAlpha, this.font]); },
  };
  const screen = new Screen(area, canvas, doc.createElement());
  screen.measure();
  function draw(Changed, extra, force) {
    rects.length = glyphs.length = 0;
    screen.draw({
      Cols: 20, Rows: 3, Foreground: 0xeeeeee, Background: 0x112233,
      Dirty: 'partial', Changed, ...extra,
    }, (x, y) => cursors.push([x, y]), force);
  }
  return { area, screen, canvas, rects, glyphs, cursors, draw };
}

const text = node => node.children.map(child => child.textContent).join('');

test('measured fractional advances determine how many whole cells fit within PTY bounds', () => {
  const { screen, area } = grid();
  assert.deepEqual(screen.cell, { width: 8.5, height: 18 });
  area.clientWidth = 169;
  area.clientHeight = 179;
  assert.deepEqual(screen.size(), { cols: 19, rows: 9 });
  area.clientWidth = area.clientHeight = 1;
  assert.deepEqual(screen.size(), { cols: 10, rows: 3 });
  area.clientWidth = area.clientHeight = 10000;
  assert.deepEqual(screen.size(), { cols: 300, rows: 120 });
});

test('selection and long presses follow grapheme widths, invisible cells and wraps', () => {
  const { screen, draw, glyphs } = grid();
  draw([row(1, [cell('<'), cell(' '), cell('界', 2), cell('', 0), cell('e\u0301'),
    cell('X', 1, 64), cell('█'), cell('')], true)]);
  const line = screen.rows.children[1];
  assert.equal(text(line), '< 界e\u0301 █ ');
  assert.equal(line.attributes.has('data-wrapped'), true);
  assert.match(line.children[1].className, /terminal-wide/);
  assert.equal(glyphs.some(([g]) => g === 'X'), false);
  const hit = x => screen.textAt(20 + (x + 0.5) * 8.5, 49);
  assert.deepEqual([-1, 0, 1, 2, 3, 4, 5, 6, 7, 8].map(hit),
    [false, true, false, true, true, true, false, true, false, false]);
  draw([row(1, [cell('A')])]);
  assert.equal(screen.rows.children[1].attributes.has('data-wrapped'), false);
  assert.equal(hit(3), false);
  screen.clear();
  assert.equal(hit(0), false);
  assert.equal(screen.rows.children.length, 0);
});

test('blocks meet at snapped edges; shade opacity multiplies faint without leaking', () => {
  const { draw, canvas, rects, glyphs } = grid(1.5);
  draw([row(0, [cell('▀'), cell('▄'), cell('▞'), cell('▇'), cell('▏'), cell('▒', 1, 4),
    cell('█'), cell('界', 2), cell('', 0), cell('!')])]);
  assert.deepEqual([canvas.width, canvas.height], [255, 81]);
  assert.deepEqual(rects.filter(([ink]) => ink === '#eeeeee').map(r => r.slice(1)), [
    [1, 0, 0, 13, 14], [1, 13, 14, 13, 13],
    [1, 32, 0, 6, 14], [1, 26, 14, 6, 13],
    [1, 38, 3, 13, 24], [1, 51, 0, 2, 27],
    [0.3, 64, 0, 13, 27], [1, 77, 0, 12, 27],
  ]);
  assert.deepEqual(glyphs.map(g => g.slice(0, 4)), [['界', 89, 14, 26], ['!', 115, 14, 13]]);
});

test('inverse uses the default background for ink and decorates the whole cell', () => {
  const { draw, rects, glyphs } = grid();
  draw([row(1, [cell('A', 1, 1 | 2 | 4 | 8 | 16 | 32 | 256, 0xcc), cell('B')])]);
  assert.deepEqual(glyphs, [
    ['A', 0, 27, 9, '#112233', 0.6, 'italic bold 14px monospace'],
    ['B', 9, 27, 8, '#eeeeee', 1, '14px monospace'],
  ]);
  assert.deepEqual(rects.slice(1), [
    ['#0000cc', 1, 0, 18, 9, 18], ['#112233', 0.6, 0, 34, 9, 1],
    ['#112233', 0.6, 0, 27, 9, 1], ['#112233', 0.6, 0, 18, 9, 1],
  ]);
});

test('cursor-only frames restore the old row and leave selection nodes intact', () => {
  const { screen, draw, cursors, glyphs, rects } = grid(2);
  draw([row(0, [cell('a'), cell('b')]), row(1, [cell('c')])],
    { Cursor: { X: 1, Y: 0, Style: 'block', Color: 0 } });
  const selected = screen.rows.children[0].children[0];
  assert.deepEqual(rects.at(-1), ['#000000', 1, 17, 0, 17, 36]);
  assert.equal(glyphs[1][4], '#112233');
  draw(null, { Dirty: 'none', Cursor: { X: 0, Y: 1, Style: 'bar' } });
  assert.deepEqual(cursors, [[8.5, 0], [0, 18]]);
  assert.equal(screen.rows.children[0].children[0], selected);
  assert.equal(glyphs.find(([g]) => g === 'b')[4], '#eeeeee');
  assert.deepEqual(rects.at(-1), ['#eeeeee', 1, 0, 36, 4, 36]);
  draw(null, { Cursor: { X: 0, Y: 1, Style: 'underline' } });
  assert.deepEqual(rects.at(-1), ['#eeeeee', 1, 0, 68, 17, 4]);
  draw(null, { Cursor: null });
  assert.deepEqual(rects, [['#112233', 1, 0, 36, 340, 36]]);
});

test('scrollback thumb disappears at the bottom and forced replay drops prior output', () => {
  const { screen, draw, rects, glyphs } = grid();
  const Scrollbar = { Total: 1000, Offset: 970, Length: 10 };
  draw([row(2, [cell('Z')])], { Scrollbar });
  assert.deepEqual(rects.at(-1), ['#eeeeee', 1, 167, 51, 3, 2]);
  draw(null, { Scrollbar: { ...Scrollbar, Offset: 990 } });
  assert.deepEqual(rects, [['#112233', 1, 0, 0, 170, 54]]);
  assert.equal(glyphs[0][0], 'Z');
  draw([row(0, [cell('Q')])], {}, true);
  assert.deepEqual(glyphs.map(([g]) => g), ['Q']);
  assert.equal(text(screen.rows.children[2]), '');
  screen.clear();
  assert.deepEqual(rects.at(-1), ['clear', 0, 0, 170, 54]);
});
