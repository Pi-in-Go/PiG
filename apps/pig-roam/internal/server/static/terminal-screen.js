// The canvas owns the pixels. A transparent copy in the same grid lets the
// browser select text without exposing terminal data as markup or styles.
const BOLD = 1, ITALIC = 2, FAINT = 4, UNDERLINE = 8, STRIKE = 16;
const INVERSE = 32, INVISIBLE = 64, OVERLINE = 256;
const DECORATIONS = UNDERLINE | STRIKE | OVERLINE;

const rgb = n => '#' + n.toString(16).padStart(6, '0');

// Cell rectangles in eighths, or the opacity of a shade. Shared edges are
// rounded once in device pixels, including the seams between quadrants.
const blocks = {
  '▀': [[0, 0, 8, 4]],
  '▁': [[0, 7, 8, 8]],
  '▂': [[0, 6, 8, 8]],
  '▃': [[0, 5, 8, 8]],
  '▄': [[0, 4, 8, 8]],
  '▅': [[0, 3, 8, 8]],
  '▆': [[0, 2, 8, 8]],
  '▇': [[0, 1, 8, 8]],
  '█': [[0, 0, 8, 8]],
  '▉': [[0, 0, 7, 8]],
  '▊': [[0, 0, 6, 8]],
  '▋': [[0, 0, 5, 8]],
  '▌': [[0, 0, 4, 8]],
  '▍': [[0, 0, 3, 8]],
  '▎': [[0, 0, 2, 8]],
  '▏': [[0, 0, 1, 8]],
  '▐': [[4, 0, 8, 8]],
  '░': 0.25, '▒': 0.5, '▓': 0.75,
  '▔': [[0, 0, 8, 1]],
  '▕': [[7, 0, 8, 8]],
  '▖': [[0, 4, 4, 8]],
  '▗': [[4, 4, 8, 8]],
  '▘': [[0, 0, 4, 4]],
  '▙': [[0, 0, 4, 8], [4, 4, 8, 8]],
  '▚': [[0, 0, 4, 4], [4, 4, 8, 8]],
  '▛': [[0, 0, 8, 4], [0, 4, 4, 8]],
  '▜': [[0, 0, 8, 4], [4, 4, 8, 8]],
  '▝': [[4, 0, 8, 4]],
  '▞': [[4, 0, 8, 4], [0, 4, 4, 8]],
  '▟': [[4, 0, 8, 8], [0, 4, 4, 8]],
};

function drawBlock(ctx, block, x, y, width, height) {
  if (typeof block === 'number') {
    const alpha = ctx.globalAlpha;
    ctx.globalAlpha = alpha * block;
    ctx.fillRect(x, y, width, height);
    ctx.globalAlpha = alpha;
    return;
  }
  for (const [left, top, right, bottom] of block) {
    const l = Math.round(width * left / 8), t = Math.round(height * top / 8);
    ctx.fillRect(x + l, y + t, Math.round(width * right / 8) - l, Math.round(height * bottom / 8) - t);
  }
}

function drawCursor(ctx, shape, x, y, width, height, line) {
  if (shape === 'bar') {
    ctx.fillRect(x, y, 2 * line, height);
  } else if (shape === 'underline') {
    ctx.fillRect(x, y + height - 2 * line, width, 2 * line);
  } else if (shape === 'hollow') {
    ctx.fillRect(x, y, width, line);
    ctx.fillRect(x, y + height - line, width, line);
    ctx.fillRect(x, y + line, line, height - 2 * line);
    ctx.fillRect(x + width - line, y + line, line, height - 2 * line);
  }
}

function drawRow(ctx, row, frame, pixels, clear) {
  const { width, height, fonts, line } = pixels;
  const top = Math.round(row.Y * height);
  const h = Math.round((row.Y + 1) * height) - top;
  const cursor = frame.Cursor?.Y === row.Y ? frame.Cursor : null;
  ctx.save();
  ctx.beginPath();
  ctx.rect(0, top, ctx.canvas.width, h);
  ctx.clip(); // Tall fallback glyphs must not leak into an unchanged row.
  if (clear) {
    ctx.fillStyle = rgb(frame.Background);
    ctx.fillRect(0, top, ctx.canvas.width, h);
  }
  let ink, font;
  for (let x = 0; x < row.Cells.length; x++) {
    const cell = row.Cells[x];
    if (!cell.Width) continue;
    const left = Math.round(x * width);
    const w = Math.round((x + cell.Width) * width) - left;
    const flags = cell.Flags;
    let fg = cell.Fg < 0 ? frame.Foreground : cell.Fg;
    let bg = cell.Bg < 0 ? frame.Background : cell.Bg;
    if (flags & INVERSE) [fg, bg] = [bg, fg];
    const here = cursor?.X === x;
    if (here && cursor.Style === 'block') [fg, bg] = [bg, cursor.Color ?? fg];
    if (bg !== frame.Background) {
      ctx.fillStyle = rgb(bg);
      ctx.fillRect(left, top, w, h);
      ink = bg;
    }
    const text = cell.Text;
    if (!(flags & INVISIBLE) && ((text && text !== ' ') || (flags & DECORATIONS))) {
      if (ink !== fg) ctx.fillStyle = rgb(fg);
      ink = fg;
      if (flags & FAINT) ctx.globalAlpha = 0.6;
      const block = text.length === 1 && blocks[text];
      if (block) {
        drawBlock(ctx, block, left, top, w, h);
      } else if (text && text !== ' ') {
        const variant = flags & (BOLD | ITALIC);
        if (font !== variant) ctx.font = fonts[variant];
        font = variant;
        ctx.fillText(text, left, top + Math.round(h / 2), w);
      }
      if (flags & UNDERLINE) ctx.fillRect(left, top + h - 2 * line, w, line);
      if (flags & STRIKE) ctx.fillRect(left, top + Math.floor(h / 2), w, line);
      if (flags & OVERLINE) ctx.fillRect(left, top, w, line);
      if (flags & FAINT) ctx.globalAlpha = 1;
    }
    if (here && cursor.Style !== 'block') {
      ink = cursor.Color ?? fg;
      ctx.fillStyle = rgb(ink);
      drawCursor(ctx, cursor.Style, left, top, w, h, line);
    }
  }
  ctx.restore();
}

// ASCII advances naturally. Box every other grapheme to its terminal width,
// not its fallback font's advance. A wide tail contributes no second glyph.
function selectRow(row, { Cells, Wrapped }) {
  row.toggleAttribute('data-wrapped', Wrapped);
  row.replaceChildren();
  let run = '';
  for (const cell of Cells) {
    if (!cell.Width) continue;
    const text = cell.Flags & INVISIBLE || !cell.Text ? ' ' : cell.Text;
    if (cell.Width === 1 && text.length === 1 && text.charCodeAt(0) < 127) {
      run += text;
      continue;
    }
    if (run) row.append(run);
    run = '';
    const box = row.ownerDocument.createElement('span');
    box.className = cell.Width === 2 ? 'terminal-cell terminal-wide' : 'terminal-cell';
    box.textContent = text;
    row.append(box);
  }
  if (run) row.append(run);
}

export class Screen {
  #area;
  #ctx;
  #lines = [];
  #dirty = new Set();
  #cursor;
  #bar;
  #background;
  #foreground;
  #pixels;
  #view = { width: 0, height: 0 };
  #fontSize = 14;
  #family = 'monospace';
  cell = { width: 8, height: 18 };

  constructor(area, canvas, rows) {
    this.#area = area;
    this.#ctx = canvas.getContext('2d');
    this.rows = rows;
  }

  measure() {
    const doc = this.#area.ownerDocument;
    const probe = doc.createElement('span');
    probe.className = 'terminal-probe';
    probe.textContent = '0';
    this.#area.append(probe);
    const box = probe.getBoundingClientRect();
    probe.remove();
    const font = doc.defaultView.getComputedStyle(this.#area);
    this.#family = font.fontFamily;
    this.#fontSize = parseFloat(font.fontSize);
    if (box.width && box.height) this.cell = { width: box.width / 100, height: box.height };
    this.#pixels = undefined;
    this.#view = { width: this.#area.clientWidth, height: this.#area.clientHeight };
  }

  size() {
    return {
      cols: Math.max(10, Math.min(300, Math.floor(this.#area.clientWidth / this.cell.width))),
      rows: Math.max(3, Math.min(120, Math.floor(this.#area.clientHeight / this.cell.height))),
    };
  }

  textAt(clientX, clientY) {
    const box = this.rows.getBoundingClientRect();
    const x = Math.floor((clientX - box.left) / this.cell.width);
    const y = Math.floor((clientY - box.top) / this.cell.height);
    const cells = this.#lines[y]?.Cells;
    const cell = cells?.[x]?.Width === 0 ? cells[x - 1] : cells?.[x];
    return !!cell && !(cell.Flags & INVISIBLE) && /\S/.test(cell.Text);
  }

  clear() {
    this.#lines.length = 0;
    this.#cursor = this.#bar = this.#background = this.#foreground = undefined;
    this.rows.replaceChildren();
    const ctx = this.#ctx;
    ctx.clearRect(0, 0, ctx.canvas.width, ctx.canvas.height);
  }

  draw(frame, onCursor, force = false) {
    const ctx = this.#ctx, canvas = ctx.canvas;
    const ratio = this.#area.ownerDocument.defaultView.devicePixelRatio || 1;
    // Read by measure, which follows every resize: reading here would force a layout for each frame.
    const width = Math.round(this.#view.width * ratio);
    const height = Math.round(this.#view.height * ratio);
    const cursor = frame.Cursor, previous = this.#cursor;
    const scroll = frame.Scrollbar;
    const bar = scroll?.Length > 0 && scroll.Offset + scroll.Length < scroll.Total ? scroll : null;
    const all = force || frame.Dirty === 'full' || canvas.width !== width || canvas.height !== height ||
      this.#pixels?.ratio !== ratio || this.#lines.length !== frame.Rows ||
      this.#background !== frame.Background || this.#foreground !== frame.Foreground ||
      this.#bar?.Offset !== bar?.Offset || this.#bar?.Length !== bar?.Length || this.#bar?.Total !== bar?.Total;
    if (canvas.width !== width) canvas.width = width;
    if (canvas.height !== height) canvas.height = height;
    if (this.#pixels?.ratio !== ratio) {
      const font = `${this.#fontSize * ratio}px ${this.#family}`;
      this.#pixels = {
        ratio, width: this.cell.width * ratio, height: this.cell.height * ratio,
        line: Math.max(1, Math.round(ratio)), fonts: [font, `bold ${font}`, `italic ${font}`, `italic bold ${font}`],
      };
    }
    if (force) {
      this.#lines.length = 0;
      this.rows.replaceChildren();
    }
    this.#lines.length = frame.Rows;
    while (this.rows.children.length < frame.Rows) this.rows.append(this.rows.ownerDocument.createElement('div'));
    while (this.rows.children.length > frame.Rows) this.rows.lastElementChild.remove();
    for (const row of frame.Changed ?? []) {
      this.#lines[row.Y] = row;
      selectRow(this.rows.children[row.Y], row);
      if (!all) this.#dirty.add(row.Y);
    }
    // A cursor-only update needs both its old and its new pixels, but must
    // leave the selection nodes on those lines untouched.
    if (!all && (cursor?.X !== previous?.X || cursor?.Y !== previous?.Y ||
        cursor?.Style !== previous?.Style || cursor?.Color !== previous?.Color)) {
      if (previous) this.#dirty.add(previous.Y);
      if (cursor) this.#dirty.add(cursor.Y);
    }
    this.#cursor = cursor;
    this.#bar = bar;
    this.#background = frame.Background;
    this.#foreground = frame.Foreground;
    if (cursor) onCursor(cursor.X * this.cell.width, cursor.Y * this.cell.height);
    if (!all && !this.#dirty.size) return;

    ctx.textBaseline = 'middle';
    if (all) {
      ctx.fillStyle = rgb(frame.Background);
      ctx.fillRect(0, 0, width, height);
      for (const row of this.#lines) if (row) drawRow(ctx, row, frame, this.#pixels, false);
    } else {
      for (const y of this.#dirty) {
        if (this.#lines[y]) drawRow(ctx, this.#lines[y], frame, this.#pixels, true);
      }
      this.#dirty.clear();
    }
    if (bar) {
      const w = Math.max(1, Math.round(3 * ratio));
      const h = Math.round(height * Math.max(0.04, bar.Length / bar.Total));
      const top = Math.round((height - h) * bar.Offset / (bar.Total - bar.Length));
      ctx.fillStyle = rgb(frame.Foreground);
      ctx.fillRect(width - w, top, w, h);
    }
  }
}
