import {
  ARMIN_HEIGHT,
  ARMIN_WIDTH,
  isArminPixel
} from "./chunk-OCAAQZUH.js";
import {
  formatKeyText,
  theme
} from "./chunk-LSKCOARN.js";
import "./chunk-DJMRY3QF.js";
import {
  __name
} from "./chunk-FIOAHQVQ.js";

// pi-dist/pi-coding-agent/modes/interactive/components/easter-egg-3d.js
import { backgroundAnsi, colorToRgb, foregroundAnsi, getKeybindings, indexedColor, rgbColor, visibleWidth } from "../../../pi-tui.mjs";

// pi-dist/pi-coding-agent/modes/interactive/components/easter-egg-radius.js
var TIMES = {
  lens: [1, 2.6],
  move: [2.8, 7.4],
  swoopShape: [7.4, 8],
  swoopSweep: [8, 9.2],
  legTurn: [9.2, 9.8],
  legGrow: [9.8, 10.5],
  lensBack: [10.3, 11.4]
};
var PACE = 1.45;
var RUSH = 1.61;
var RUSH_START = TIMES.lens[1];
var RUSH_END = TIMES.legGrow[1];
var RUSH_END_PACED = RUSH_START + (RUSH_END - RUSH_START) / RUSH;
var RADIUS_DURATION = (RUSH_END_PACED + TIMES.lensBack[1] - RUSH_END) / PACE;
var RADIUS_FEATURES = [
  "Curated frontier and open models, language, image and decision models, from hand-picked providers",
  "Memberships from $15, with $1 of free usage for every $5 spent",
  "Web search built in",
  "Virtual models and routing rules, set up from inside Pi",
  "Budgets for people, teams and agents",
  "Usage analytics",
  "Rules that trim context, so you pay for less",
  "Share artifacts with your team",
  "One account for your whole team"
];
var RADIUS_RAINBOW = "free usage";
var TITLE = { start: RADIUS_DURATION - 1.1, reveal: 0.8 };
var FEATURES = { start: TITLE.start + 0.9, reveal: 0.8, fade: 0.5 };
var FEATURE_PERIODS = RADIUS_FEATURES.map((text) => FEATURES.reveal + 1 + text.length / 15 + FEATURES.fade);
var FEATURE_CYCLE = FEATURE_PERIODS.reduce((sum, period) => sum + period, 0);
var SIGN_UP = { start: FEATURES.start + 1, reveal: 0.6 };
var HINT = { start: SIGN_UP.start + 0.8, fade: 0.5 };
function radiusCaptions(time, signUp) {
  const captions = [];
  const decode = /* @__PURE__ */ __name((kind, start, reveal) => {
    if (time > start)
      captions.push({ kind, reveal: Math.min(1, (time - start) / reveal), alpha: 1 });
  }, "decode");
  decode("title", TITLE.start, TITLE.reveal);
  if (time > FEATURES.start) {
    let phase = (time - FEATURES.start) % FEATURE_CYCLE;
    let index = 0;
    while (index < FEATURE_PERIODS.length - 1 && phase >= FEATURE_PERIODS[index])
      phase -= FEATURE_PERIODS[index++];
    captions.push({
      kind: "feature",
      text: RADIUS_FEATURES[index],
      reveal: Math.min(1, phase / FEATURES.reveal),
      alpha: Math.min(1, (FEATURE_PERIODS[index] - phase) / FEATURES.fade)
    });
  }
  if (signUp)
    decode("sign-up", SIGN_UP.start, SIGN_UP.reveal);
  if (time > HINT.start)
    captions.push({ kind: "hint", reveal: 1, alpha: Math.min(1, (time - HINT.start) / HINT.fade) });
  return captions;
}
__name(radiusCaptions, "radiusCaptions");
function radiusFrame(time, colors) {
  const story = storyTime(time);
  const lens = inOut(span(story, TIMES.lens)) * (1 - inOut(span(story, TIMES.lensBack)));
  const move = sine(span(story, TIMES.move));
  const prisms = [];
  const add = /* @__PURE__ */ __name((outline2, [x, y, z], color) => prisms.push({ outline: outline2.map(([px, py]) => [px + x - 2, py + y - 2]), z, color }), "add");
  const blue = place(SWOOP, move);
  const yellow = place(BLEND, move);
  const overlap = yellow[0] - blue[0] < 1;
  for (const block2 of BLOCKS) {
    if (block2 === COVERED && move >= 0.97)
      continue;
    if (block2 === BLEND && overlap)
      continue;
    if (block2 === SWOOP && overlap && move < 1) {
      const band = /* @__PURE__ */ __name((left, right) => [
        [left, blue[1] - 0.5],
        [right, blue[1] - 0.5],
        [right, blue[1] + 0.5],
        [left, blue[1] + 0.5]
      ], "band");
      const height = [0, 0, blue[2]];
      add(band(blue[0] - 0.5, yellow[0] - 0.5), height, colors.blue);
      add(band(yellow[0] - 0.5, blue[0] + 0.5), height, colors.teal);
      add(band(blue[0] + 0.5, yellow[0] + 0.5), height, colors.yellow);
      continue;
    }
    const color = block2 === SWOOP && move >= 1 ? colors.teal : colors[block2.color];
    add(outline(block2, story), place(block2, move), color);
  }
  return { prisms, yaw: -0.5 * lens, pitch: 0.62 * lens };
}
__name(radiusFrame, "radiusFrame");
function storyTime(time) {
  const paced = time * PACE;
  if (paced <= RUSH_START)
    return paced;
  if (paced <= RUSH_END_PACED)
    return RUSH_START + (paced - RUSH_START) * RUSH;
  return RUSH_END + paced - RUSH_END_PACED;
}
__name(storyTime, "storyTime");
var SIDE = 12;
var RING = { x: 1, y: 1, inner: 1.5, outer: 2.5 };
var SEED_ANGLE = 1 / ((RING.inner + RING.outer) / 2);
var MEET = onRing((RING.inner + RING.outer) / 2, SEED_ANGLE / 2);
function block(color, from, to) {
  return { color, from, to, lift: 0.5 + 0.55 * Math.hypot(to[0] - from[0], to[1] - from[1]) };
}
__name(block, "block");
var COVERED = { color: "coral", from: [2.5, 1.5], to: MEET, lift: 0 };
var SWOOP = { color: "blue", from: [1.5, 2.5], to: MEET, lift: 0.5 + 0.55 * Math.SQRT2 };
var BLEND = { ...SWOOP, color: "yellow", from: [3.5, 2.5] };
var LEG_BLOCK = block("yellow", [3.5, 3.5], [3.5, 3.5]);
var BLOCKS = [
  block("blue", [0.5, 1.5], [0.5, 1.5]),
  block("blue", [0.5, 2.5], [0.5, 2.5]),
  block("blue", [0.5, 3.5], [0.5, 3.5]),
  block("coral", [0.5, 0.5], [1.5, 0.5]),
  block("coral", [1.5, 0.5], [2.5, 0.5]),
  block("coral", [2.5, 0.5], [3.5, 0.5]),
  COVERED,
  SWOOP,
  BLEND,
  LEG_BLOCK
];
function place(block2, u) {
  const v = 1 - u;
  const along = u * u * (3 - 2 * u);
  return [
    block2.from[0] + (block2.to[0] - block2.from[0]) * along,
    block2.from[1] + (block2.to[1] - block2.from[1]) * along,
    3 * v * u * block2.lift
  ];
}
__name(place, "place");
function outline(block2, story) {
  if (block2 === SWOOP) {
    const sweep = sine(span(story, TIMES.swoopSweep));
    if (sweep > 0)
      return relative(wedge(SEED_ANGLE + (Math.PI / 2 - SEED_ANGLE) * sweep), MEET);
    return morph(SQUARE, relative(wedge(SEED_ANGLE), MEET), inOut(span(story, TIMES.swoopShape)));
  }
  if (block2 === LEG_BLOCK) {
    const grow = inOut(span(story, TIMES.legGrow));
    if (grow > 0)
      return morph(relative(LEG_FOOT, block2.to), relative(LEG, block2.to), grow);
    const turn = inOut(span(story, TIMES.legTurn));
    const [cx, cy] = FOOT_CENTER;
    const angle = turn * Math.PI / 4;
    const [cos, sin] = [Math.cos(angle), Math.sin(angle)];
    return SQUARE.map(([x, y]) => [x * cos - y * sin + cx * turn, x * sin + y * cos + cy * turn]);
  }
  return SQUARE;
}
__name(outline, "outline");
function line(a, b) {
  return Array.from({ length: SIDE }, (_, i) => [
    a[0] + (b[0] - a[0]) * i / SIDE,
    a[1] + (b[1] - a[1]) * i / SIDE
  ]);
}
__name(line, "line");
function onRing(radius, angle) {
  return [RING.x + Math.cos(angle) * radius, RING.y + Math.sin(angle) * radius];
}
__name(onRing, "onRing");
function arc(radius, from, to) {
  return Array.from({ length: SIDE }, (_, i) => onRing(radius, from + (to - from) * i / SIDE));
}
__name(arc, "arc");
function wedge(to) {
  return [
    ...line(onRing(RING.inner, 0), onRing(RING.outer, 0)),
    ...arc(RING.outer, 0, to),
    ...line(onRing(RING.outer, to), onRing(RING.inner, to)),
    ...arc(RING.inner, to, 0)
  ];
}
__name(wedge, "wedge");
var SQUARE = [
  ...line([-0.5, -0.5], [0.5, -0.5]),
  ...line([0.5, -0.5], [0.5, 0.5]),
  ...line([0.5, 0.5], [-0.5, 0.5]),
  ...line([-0.5, 0.5], [-0.5, -0.5])
];
var svg = /* @__PURE__ */ __name((x, y) => [x / 140, y / 140], "svg");
var LEG_TOP = svg(432.014, 333.019);
var LEG_RIGHT = svg(560, 461.005);
var LEG_BOTTOM = svg(461.005, 560);
var LEG_LEFT = svg(333.019, 432.014);
var angleOf = /* @__PURE__ */ __name(([x, y]) => Math.atan2(y - RING.y, x - RING.x), "angleOf");
var LEG = [
  ...line(LEG_TOP, LEG_RIGHT),
  ...line(LEG_RIGHT, LEG_BOTTOM),
  ...line(LEG_BOTTOM, LEG_LEFT),
  ...arc(RING.outer, angleOf(LEG_LEFT), angleOf(LEG_TOP))
];
var LEG_FOOT = (() => {
  const back = Math.SQRT1_2;
  const top = [LEG_RIGHT[0] - back, LEG_RIGHT[1] - back];
  const left = [LEG_BOTTOM[0] - back, LEG_BOTTOM[1] - back];
  return [...line(top, LEG_RIGHT), ...line(LEG_RIGHT, LEG_BOTTOM), ...line(LEG_BOTTOM, left), ...line(left, top)];
})();
var FOOT_CENTER = centroid(relative(LEG_FOOT, LEG_BLOCK.to));
function relative(points, [x, y]) {
  return points.map(([px, py]) => [px - x, py - y]);
}
__name(relative, "relative");
function morph(from, to, amount) {
  return from.map(([x, y], i) => [x + (to[i][0] - x) * amount, y + (to[i][1] - y) * amount]);
}
__name(morph, "morph");
function centroid(points) {
  let x = 0;
  let y = 0;
  for (const [px, py] of points) {
    x += px;
    y += py;
  }
  return [x / points.length, y / points.length];
}
__name(centroid, "centroid");
function span(time, [start, end]) {
  return Math.max(0, Math.min(1, (time - start) / (end - start)));
}
__name(span, "span");
function inOut(u) {
  return u < 0.5 ? 4 * u * u * u : 1 - (-2 * u + 2) ** 3 / 2;
}
__name(inOut, "inOut");
function sine(u) {
  return (1 - Math.cos(Math.PI * u)) / 2;
}
__name(sine, "sine");

// pi-dist/pi-coding-agent/modes/interactive/components/easter-egg-3d.js
var DEPTH = 0.7;
var FLY_START = 0.1;
var FLY_DURATION = 1.3;
var START_SCALE = 0.1;
function centeredLabel(row, width, parts) {
  const text = parts.map((part) => part.text).join("");
  return {
    row,
    start: Math.floor((width - text.length) / 2),
    text,
    colors: parts.flatMap((part) => Array.from(part.text, () => part.color))
  };
}
__name(centeredLabel, "centeredLabel");
function wrapCaption(text, width) {
  if (text.length <= width)
    return [text];
  let split = -1;
  for (let index = 0; index < text.length; index++) {
    if (text[index] !== " ")
      continue;
    if (split < 0 || Math.abs(index - text.length / 2) < Math.abs(split - text.length / 2))
      split = index;
  }
  if (split < 0)
    return void 0;
  const lines = [text.slice(0, split), text.slice(split + 1)];
  return lines.every((line2) => line2.length <= width) ? lines : void 0;
}
__name(wrapCaption, "wrapCaption");
function createModel(columns, rows, pixel, options) {
  const blocks = [];
  for (let row = 0; row < rows; row++) {
    for (let column = 0; column < columns; column++) {
      const color = pixel(column, row);
      if (color)
        blocks.push({ home: [column, row, 0], color });
    }
  }
  return {
    columns,
    rows,
    cameraDistance: options.cameraDistance,
    radius: Math.hypot(columns / 2, rows / 2, 1 + DEPTH / 2),
    widthShare: options.widthShare,
    heightShare: 0.96,
    origin: options.origin,
    // The hint to leave.
    textRows: { top: 0, bottom: 1 },
    motion: { kind: "puzzle", blocks, puzzleMoves: /* @__PURE__ */ __name((random) => options.puzzleMoves(random, blocks.length), "puzzleMoves") }
  };
}
__name(createModel, "createModel");
var CORAL = [228, 138, 122];
var BLUE = [79, 142, 179];
var YELLOW = [234, 182, 93];
var PI_LOGO_PIXELS = ["ccc.", "b.c.", "bb.y", "b..y"];
var PI_LOGO_COLORS = { c: CORAL, b: BLUE, y: YELLOW };
function piLogoModel(origin) {
  return createModel(4, 4, (column, row) => PI_LOGO_COLORS[PI_LOGO_PIXELS[row][column]], {
    cameraDistance: 10,
    widthShare: 0.35,
    puzzleMoves: /* @__PURE__ */ __name((random) => random < 0.4 ? 2 : 1, "puzzleMoves"),
    origin
  });
}
__name(piLogoModel, "piLogoModel");
var TEAL = [120, 190, 196];
function radiusModel(onLogin) {
  return {
    columns: 4,
    rows: 4,
    cameraDistance: 10,
    // Blocks arc toward the camera as they move, up to about 1.3 pixels.
    radius: Math.hypot(2, 2, 1.3 + DEPTH / 2),
    widthShare: 0.4,
    // The reach counts the blocks' arcs toward the camera, which only last while they move; the finished logo is
    // flat and smaller, so it may take more of the rows.
    heightShare: 1.35,
    origin: void 0,
    // Some air above; the title, a feature on up to two rows, the sign-up offer, and the hint below.
    textRows: { top: 3, bottom: 10 },
    motion: {
      kind: "radius-morph",
      colors: { coral: CORAL, blue: BLUE, yellow: YELLOW, teal: TEAL },
      onLogin
    }
  };
}
__name(radiusModel, "radiusModel");
function arminModel(color) {
  return createModel(ARMIN_WIDTH, ARMIN_HEIGHT, (column, row) => isArminPixel(column, row) ? color : void 0, {
    // Far enough that the perspective stays mild for a figure about 36 blocks tall.
    cameraDistance: 80,
    widthShare: 0.45,
    puzzleMoves: /* @__PURE__ */ __name((random, blockCount) => Math.round(blockCount * (0.03 + random * 0.04)), "puzzleMoves"),
    origin: void 0
  });
}
__name(arminModel, "arminModel");
var PUZZLE_START = FLY_START + FLY_DURATION + 3;
var PUZZLE_STEP = 0.3;
var PUZZLE_STEPS = 12;
var PUZZLE_RETURN = 1;
var PUZZLE_HOLD = 0.6;
var PUZZLE_CYCLE = PUZZLE_STEP * PUZZLE_STEPS + PUZZLE_RETURN + PUZZLE_HOLD;
var PUZZLE_MOVES = [
  [1, 0, 0],
  [-1, 0, 0],
  [0, 1, 0],
  [0, -1, 0],
  [1, 0, 0],
  [-1, 0, 0],
  [0, 1, 0],
  [0, -1, 0],
  [0, 0, 1],
  [0, 0, -1]
];
function shuffleSteps(model, motion, cycle) {
  const { columns, rows } = model;
  let positions = motion.blocks.map((block2) => block2.home);
  const steps = [positions];
  const lastMoved = /* @__PURE__ */ new Set();
  let random = cycle * 7919 + 1;
  const next = /* @__PURE__ */ __name(() => hash(random++), "next");
  const key = /* @__PURE__ */ __name(([x, y, z]) => ((z + 1) * rows + y) * columns + x, "key");
  for (let step = 0; step < PUZZLE_STEPS; step++) {
    const occupied = new Set(positions.map(key));
    const nextPositions = [...positions];
    const moved = /* @__PURE__ */ new Set();
    const moveCount = motion.puzzleMoves(next());
    for (let move = 0; move < moveCount; move++) {
      const candidates = [];
      for (let block2 = 0; block2 < positions.length; block2++) {
        if (moved.has(block2))
          continue;
        const [x, y, z] = positions[block2];
        for (const [dx, dy, dz] of PUZZLE_MOVES) {
          const target = [x + dx, y + dy, z + dz];
          if (target[0] < 0 || target[0] >= columns || target[1] < 0 || target[1] >= rows)
            continue;
          if (target[2] < -1 || target[2] > 1 || occupied.has(key(target)))
            continue;
          candidates.push({ block: block2, target });
        }
      }
      const fresh = candidates.filter((candidate) => !lastMoved.has(candidate.block));
      const pool = fresh.length > 0 ? fresh : candidates;
      const choice = pool[Math.floor(next() * pool.length)];
      if (!choice)
        break;
      occupied.add(key(choice.target));
      nextPositions[choice.block] = choice.target;
      moved.add(choice.block);
    }
    lastMoved.clear();
    for (const block2 of moved)
      lastMoved.add(block2);
    positions = nextPositions;
    steps.push(positions);
  }
  return steps;
}
__name(shuffleSteps, "shuffleSteps");
var FRAME_MS = 1e3 / 30;
var DUST_DURATION = 0.35;
var WAVE_SPREAD = 0.55;
var WAVE_JITTER = 0.12;
var DISSOLVE_END = FLY_START + WAVE_SPREAD + WAVE_JITTER + DUST_DURATION;
var BACKGROUND_FADE = 0.5;
var EXIT_DURATION = 1.1;
var RADIUS_EXIT_DURATION = 2.4;
var STARS_START = 2.5;
var STARS_FADE = 2;
var STAR_DENSITY = 0.018;
var STAR_TINTS = [
  [255, 255, 255],
  [170, 195, 255],
  [255, 225, 170],
  [255, 190, 205]
];
var LOGO_COLOR_STEP = 5;
var LIGHT_HALO_STRENGTH = 0.3;
var HALO_RADIUS_X = 6;
var HALO_RADIUS_Y = 3;
var HALO_LEVELS = 32;
var STAR_ALPHA_LEVELS = 8;
var STAR_FLICKER_LEVELS = 3;
var HINT_FADE = 0.5;
var DOT_BITS = [1, 8, 2, 16, 4, 32, 64, 128];
var BRAILLE = Array.from({ length: 256 }, (_, bits) => String.fromCharCode(10240 + bits));
var CAPTION_DUST = DOT_BITS.flatMap((a) => DOT_BITS.map((b) => BRAILLE[a | b]));
var CAPTION_SCRAMBLE = 8;
var CAPTION_GLYPHS_PER_SECOND = 24;
var CAPTION_WIDTH = 72;
var SHIMMER_CHARS_PER_COLOR = 1.5;
var SHIMMER_COLORS_PER_SECOND = 1.6;
var RAINBOW_HUE_PER_CHAR = 36;
var RAINBOW_HUE_PER_SECOND = 240;
var LIGHT = normalize([-0.45, -0.6, 0.75]);
var HALF_VECTOR = normalize([LIGHT[0], LIGHT[1], LIGHT[2] + 1]);
function normalize(v) {
  const length = Math.hypot(v[0], v[1], v[2]);
  return [v[0] / length, v[1] / length, v[2] / length];
}
__name(normalize, "normalize");
function clamp01(value) {
  return value < 0 ? 0 : value > 1 ? 1 : value;
}
__name(clamp01, "clamp01");
function smooth(value) {
  const t = clamp01(value);
  return t * t * t * (t * (t * 6 - 15) + 10);
}
__name(smooth, "smooth");
function easeOut(value) {
  const t = 1 - clamp01(value);
  return 1 - t * t * t;
}
__name(easeOut, "easeOut");
function mix(a, b, amount) {
  return [a[0] + (b[0] - a[0]) * amount, a[1] + (b[1] - a[1]) * amount, a[2] + (b[2] - a[2]) * amount];
}
__name(mix, "mix");
function hash(value) {
  let x = Math.imul(value ^ 2654435769, 2246822507);
  x ^= x >>> 13;
  x = Math.imul(x, 3266489909);
  x ^= x >>> 16;
  return (x >>> 0) / 4294967296;
}
__name(hash, "hash");
function isLight([r, g, b]) {
  return 0.2126 * r + 0.7152 * g + 0.0722 * b > 128;
}
__name(isLight, "isLight");
function toRgb(color) {
  const { r, g, b } = colorToRgb(color);
  return [r, g, b];
}
__name(toRgb, "toRgb");
function glyphInk(text, seed) {
  if (text.trim() === "")
    return 0;
  if (/^[.,:;'`\-_·]$/.test(text))
    return 2;
  if (/^[\u2500-\u257f]$/.test(text))
    return 3;
  return 4 + Math.floor(seed * 3);
}
__name(glyphInk, "glyphInk");
var segmenter = new Intl.Segmenter();
function parseScreen(lines, width, foreground, background) {
  const palette = /* @__PURE__ */ __name((index) => toRgb(indexedColor(index)), "palette");
  return lines.map((line2) => {
    const cells = [];
    let fg;
    let bg;
    let dim = false;
    let inverse = false;
    const applySgr = /* @__PURE__ */ __name((params) => {
      const codes = params === "" ? ["0"] : params.split(";");
      for (let i2 = 0; i2 < codes.length; i2++) {
        const parts = codes[i2].split(":").map((part) => Number.parseInt(part, 10));
        const code = parts[0] ?? 0;
        if (code === 38 || code === 48) {
          let args;
          if (parts.length > 1) {
            args = parts.slice(1).filter((part) => !Number.isNaN(part));
          } else {
            const kind = Number.parseInt(codes[i2 + 1] ?? "", 10);
            const count = kind === 5 ? 2 : kind === 2 ? 4 : 1;
            args = codes.slice(i2 + 1, i2 + 1 + count).map((part) => Number.parseInt(part, 10));
            i2 += count;
          }
          let color;
          if (args[0] === 5 && args[1] !== void 0)
            color = palette(args[1]);
          else if (args[0] === 2 && args.length >= 4)
            color = [args[1], args[2], args[3]];
          if (color) {
            if (code === 38)
              fg = color;
            else
              bg = color;
          }
        } else if (code === 0) {
          fg = void 0;
          bg = void 0;
          dim = false;
          inverse = false;
        } else if (code === 2)
          dim = true;
        else if (code === 22)
          dim = false;
        else if (code === 7)
          inverse = true;
        else if (code === 27)
          inverse = false;
        else if (code >= 30 && code <= 37)
          fg = palette(code - 30);
        else if (code >= 90 && code <= 97)
          fg = palette(code - 90 + 8);
        else if (code === 39)
          fg = void 0;
        else if (code >= 40 && code <= 47)
          bg = palette(code - 40);
        else if (code >= 100 && code <= 107)
          bg = palette(code - 100 + 8);
        else if (code === 49)
          bg = void 0;
      }
    }, "applySgr");
    const pushText = /* @__PURE__ */ __name((text) => {
      for (const { segment } of segmenter.segment(text)) {
        const glyphWidth = visibleWidth(segment);
        if (glyphWidth === 0 || cells.length + glyphWidth > width)
          continue;
        let cellFg = fg ?? foreground;
        let cellBg = bg;
        if (inverse) {
          cellFg = bg ?? background;
          cellBg = fg ?? foreground;
        }
        if (dim)
          cellFg = mix(cellFg, cellBg ?? background, 0.4);
        const cell = { text: segment, width: glyphWidth, fg: cellFg, bg: cellBg, delay: 0, ink: 0, seed: 0 };
        cells.push(cell);
        if (glyphWidth === 2)
          cells.push({ ...cell, text: "", width: 0 });
      }
    }, "pushText");
    let i = 0;
    while (i < line2.length) {
      const sequenceStart = line2.indexOf("\x1B", i);
      if (sequenceStart === -1) {
        pushText(line2.slice(i));
        break;
      }
      if (sequenceStart > i)
        pushText(line2.slice(i, sequenceStart));
      const kind = line2[sequenceStart + 1];
      if (kind === "[") {
        let end = sequenceStart + 2;
        while (end < line2.length && (line2.charCodeAt(end) < 64 || line2.charCodeAt(end) > 126))
          end++;
        if (line2[end] === "m")
          applySgr(line2.slice(sequenceStart + 2, end));
        i = end + 1;
      } else if (kind === "]" || kind === "_" || kind === "P" || kind === "^") {
        const bell = line2.indexOf("\x07", sequenceStart + 2);
        const st = line2.indexOf("\x1B\\", sequenceStart + 2);
        if (bell === -1 && st === -1)
          break;
        i = bell !== -1 && (st === -1 || bell < st) ? bell + 1 : st + 2;
      } else {
        i = sequenceStart + 2;
      }
    }
    return cells;
  });
}
__name(parseScreen, "parseScreen");
function rotation(yaw, pitch, roll) {
  const [sy, cy, sx, cx, sz, cz] = [
    Math.sin(yaw),
    Math.cos(yaw),
    Math.sin(pitch),
    Math.cos(pitch),
    Math.sin(roll),
    Math.cos(roll)
  ];
  const ry = [cy, 0, sy, 0, 1, 0, -sy, 0, cy];
  const rx = [1, 0, 0, 0, cx, -sx, 0, sx, cx];
  const rz = [cz, -sz, 0, sz, cz, 0, 0, 0, 1];
  return multiply(rz, multiply(rx, ry));
}
__name(rotation, "rotation");
function multiply(a, b) {
  const result = new Array(9);
  for (let row = 0; row < 3; row++) {
    for (let column = 0; column < 3; column++) {
      result[row * 3 + column] = a[row * 3] * b[column] + a[row * 3 + 1] * b[3 + column] + a[row * 3 + 2] * b[6 + column];
    }
  }
  return result;
}
__name(multiply, "multiply");
var SPIN_RAMP = 1.4;
var SPIN_SPEED = Math.PI * 2 / PUZZLE_CYCLE;
var SPIN_LINGER = 0.6;
var FIRST_FRONT_VIEW = PUZZLE_START + PUZZLE_STEP * PUZZLE_STEPS + PUZZLE_RETURN + PUZZLE_HOLD / 2;
function baseSpinPhase(time) {
  const elapsed = time - FLY_START;
  if (elapsed <= 0)
    return 0;
  const u = elapsed / SPIN_RAMP;
  if (u < 1)
    return SPIN_SPEED * SPIN_RAMP * (u ** 6 - 3 * u ** 5 + 2.5 * u ** 4);
  return SPIN_SPEED * (SPIN_RAMP * 0.5 + elapsed - SPIN_RAMP);
}
__name(baseSpinPhase, "baseSpinPhase");
var SPIN_ALIGNMENT = Math.PI * 2 - baseSpinPhase(FIRST_FRONT_VIEW) % (Math.PI * 2);
function spinPhase(time) {
  return baseSpinPhase(time) + SPIN_ALIGNMENT * smooth((time - FLY_START) / FLY_DURATION);
}
__name(spinPhase, "spinPhase");
function spinAngle(time) {
  const phase = spinPhase(time);
  return phase - SPIN_LINGER * Math.sin(phase);
}
__name(spinAngle, "spinAngle");
function shadeFace(color, nx, ny, nz, lightBackground) {
  const diffuse = Math.max(0, nx * LIGHT[0] + ny * LIGHT[1] + nz * LIGHT[2]);
  const rim = Math.max(0, nx * 0.8 - nz * 0.3);
  const specular = lightBackground ? 0 : Math.max(0, nx * HALF_VECTOR[0] + ny * HALF_VECTOR[1] + nz * HALF_VECTOR[2]) ** 24 * 0.6 * 255;
  const light = lightBackground ? Math.min(1, 0.55 + diffuse * 0.45 + rim * 0.1) : 0.45 + diffuse * 0.78 + rim * 0.25;
  return [
    Math.min(255, color[0] * light + specular),
    Math.min(255, color[1] * light + specular),
    Math.min(255, color[2] * light + specular)
  ];
}
__name(shadeFace, "shadeFace");
var BlockRaster = class {
  static {
    __name(this, "BlockRaster");
  }
  /** Braille dot bits per cell. */
  bits = new Uint8Array(0);
  /** Lit dots per cell. */
  counts = new Uint8Array(0);
  /** Summed RGB of the lit dots per cell. */
  rgb = new Float32Array(0);
  /** Halo tint strength per cell, from 0 to 1. Only set when a halo was requested. */
  haloAmount = new Float32Array(0);
  /** Halo color per cell. */
  haloRgb = new Float32Array(0);
  width = 0;
  height = 0;
  /** Ray parameter of the nearest hit per dot; smaller is nearer. */
  depth = new Float32Array(0);
  /** Face index + 1 of the nearest hit per dot, 0 for none. */
  faceIds = new Uint16Array(0);
  /** Cells written by the previous frame, cleared before the next one. */
  dirty;
  /** Cells with a halo from the previous frame, cleared before the next one. */
  haloDirty;
  cameraDistance;
  constructor(cameraDistance) {
    this.cameraDistance = cameraDistance;
  }
  render(width, height, pose, boxes, prisms, background, haloStrength) {
    const dotWidth = width * 2;
    const dotHeight = height * 4;
    if (width !== this.width || height !== this.height) {
      this.width = width;
      this.height = height;
      this.bits = new Uint8Array(width * height);
      this.counts = new Uint8Array(width * height);
      this.rgb = new Float32Array(width * height * 3);
      this.haloAmount = new Float32Array(width * height);
      this.haloRgb = new Float32Array(width * height * 3);
      this.haloDirty = void 0;
      this.depth = new Float32Array(dotWidth * dotHeight).fill(Infinity);
      this.faceIds = new Uint16Array(dotWidth * dotHeight);
      this.dirty = void 0;
    } else if (this.dirty) {
      const { minX: minX2, minY: minY2, maxX: maxX2, maxY: maxY2 } = this.dirty;
      for (let row = minY2; row <= maxY2; row++) {
        this.bits.fill(0, row * width + minX2, row * width + maxX2 + 1);
        this.counts.fill(0, row * width + minX2, row * width + maxX2 + 1);
        this.rgb.fill(0, (row * width + minX2) * 3, (row * width + maxX2 + 1) * 3);
      }
      this.dirty = void 0;
    }
    if (this.haloDirty) {
      const { minX: minX2, minY: minY2, maxX: maxX2, maxY: maxY2 } = this.haloDirty;
      for (let row = minY2; row <= maxY2; row++) {
        this.haloAmount.fill(0, row * width + minX2, row * width + maxX2 + 1);
        this.haloRgb.fill(0, (row * width + minX2) * 3, (row * width + maxX2 + 1) * 3);
      }
      this.haloDirty = void 0;
    }
    const m = rotation(pose.yaw, pose.pitch, pose.roll);
    const { centerX, centerY, scale } = pose;
    const cameraDistance = this.cameraDistance;
    const origin = [m[6] * cameraDistance, m[7] * cameraDistance, m[8] * cameraDistance];
    const light = isLight(background);
    const faces = this.visibleFaces(m, origin, pose, boxes, dotWidth, dotHeight, light);
    const polygons = this.visiblePolygons(m, pose, prisms, dotWidth, dotHeight, light);
    if (faces.length === 0 && polygons.length === 0)
      return;
    let minX = dotWidth;
    let minY = dotHeight;
    let maxX = -1;
    let maxY = -1;
    for (const face of [...faces, ...polygons]) {
      minX = Math.min(minX, face.minX);
      minY = Math.min(minY, face.minY);
      maxX = Math.max(maxX, face.maxX);
      maxY = Math.max(maxY, face.maxY);
    }
    if (maxX < minX || maxY < minY)
      return;
    const depth = this.depth;
    const faceIds = this.faceIds;
    for (let faceIndex = 0; faceIndex < faces.length; faceIndex++) {
      const face = faces[faceIndex];
      const a = face.axis;
      const u = (a + 1) % 3;
      const v = (a + 2) % 3;
      const originA = origin[a];
      const originU = origin[u];
      const originV = origin[v];
      const stepA = m[a] / scale;
      const stepU = m[u] / scale;
      const stepV = m[v] / scale;
      const sx = (face.minX + 0.5 - centerX) / scale;
      for (let dotY = face.minY; dotY <= face.maxY; dotY++) {
        const sy = (dotY + 0.5 - centerY) / scale;
        let directionA = m[a] * sx + m[3 + a] * sy - m[6 + a] * cameraDistance;
        let directionU = m[u] * sx + m[3 + u] * sy - m[6 + u] * cameraDistance;
        let directionV = m[v] * sx + m[3 + v] * sy - m[6 + v] * cameraDistance;
        let index = dotY * dotWidth + face.minX;
        for (let dotX = face.minX; dotX <= face.maxX; dotX++, index++) {
          const t = (face.plane - originA) / directionA;
          if (t > 0 && t < depth[index]) {
            const hitU = originU + t * directionU;
            const hitV = originV + t * directionV;
            if (hitU >= face.uMin && hitU <= face.uMax && hitV >= face.vMin && hitV <= face.vMax) {
              depth[index] = t;
              faceIds[index] = faceIndex + 1;
            }
          }
          directionA += stepA;
          directionU += stepU;
          directionV += stepV;
        }
      }
    }
    this.rasterizePolygons(polygons, faces.length, pose, dotWidth);
    const bits = this.bits;
    const counts = this.counts;
    const rgb = this.rgb;
    let cellMinX = width;
    let cellMinY = height;
    let cellMaxX = -1;
    let cellMaxY = -1;
    for (let dotY = minY; dotY <= maxY; dotY++) {
      let index = dotY * dotWidth + minX;
      for (let dotX = minX; dotX <= maxX; dotX++, index++) {
        const id = faceIds[index];
        if (id === 0)
          continue;
        const face = id <= faces.length ? faces[id - 1] : polygons[id - 1 - faces.length];
        const fog = clamp01(0.15 - cameraDistance * (1 - depth[index]) * 0.12) * (light ? 0.5 : 1);
        faceIds[index] = 0;
        depth[index] = Infinity;
        const cellX = dotX >> 1;
        const cellY = dotY >> 2;
        const cell = cellY * width + cellX;
        bits[cell] |= DOT_BITS[(dotY & 3) * 2 + (dotX & 1)];
        counts[cell]++;
        rgb[cell * 3] += face.red + (background[0] - face.red) * fog;
        rgb[cell * 3 + 1] += face.green + (background[1] - face.green) * fog;
        rgb[cell * 3 + 2] += face.blue + (background[2] - face.blue) * fog;
        if (cellX < cellMinX)
          cellMinX = cellX;
        if (cellX > cellMaxX)
          cellMaxX = cellX;
        if (cellY < cellMinY)
          cellMinY = cellY;
        if (cellY > cellMaxY)
          cellMaxY = cellY;
      }
    }
    if (cellMaxX >= 0)
      this.dirty = { minX: cellMinX, minY: cellMinY, maxX: cellMaxX, maxY: cellMaxY };
    if (haloStrength > 0)
      this.renderHalo(haloStrength);
  }
  /**
   * Blur the logo's coverage and color over neighboring cells with a separable tent filter, so the tint falls
   * off smoothly past the logo's edges.
   */
  renderHalo(strength) {
    const cells = this.dirty;
    if (!cells)
      return;
    const { width, height, counts, rgb } = this;
    const minX = Math.max(0, cells.minX - HALO_RADIUS_X);
    const maxX = Math.min(width - 1, cells.maxX + HALO_RADIUS_X);
    const minY = Math.max(0, cells.minY - HALO_RADIUS_Y);
    const maxY = Math.min(height - 1, cells.maxY + HALO_RADIUS_Y);
    const regionWidth = maxX - minX + 1;
    const tent = /* @__PURE__ */ __name((radius) => {
      const weights = Array.from({ length: radius * 2 + 1 }, (_, i) => radius + 1 - Math.abs(i - radius));
      const total = weights.reduce((sum, weight) => sum + weight, 0);
      return weights.map((weight) => weight / total);
    }, "tent");
    const weightsX = tent(HALO_RADIUS_X);
    const weightsY = tent(HALO_RADIUS_Y);
    const rows = cells.maxY - cells.minY + 1;
    const horizontal = new Float32Array(rows * regionWidth * 4);
    for (let y = cells.minY; y <= cells.maxY; y++) {
      for (let x = minX; x <= maxX; x++) {
        let coverage = 0;
        let red = 0;
        let green = 0;
        let blue = 0;
        for (let dx = -HALO_RADIUS_X; dx <= HALO_RADIUS_X; dx++) {
          const sourceX = x + dx;
          if (sourceX < cells.minX || sourceX > cells.maxX)
            continue;
          const source = y * width + sourceX;
          const count = counts[source];
          if (count === 0)
            continue;
          const weight = weightsX[dx + HALO_RADIUS_X] / 8;
          coverage += count * weight;
          red += rgb[source * 3] * weight;
          green += rgb[source * 3 + 1] * weight;
          blue += rgb[source * 3 + 2] * weight;
        }
        const target = ((y - cells.minY) * regionWidth + (x - minX)) * 4;
        horizontal[target] = coverage;
        horizontal[target + 1] = red;
        horizontal[target + 2] = green;
        horizontal[target + 3] = blue;
      }
    }
    for (let y = minY; y <= maxY; y++) {
      for (let x = minX; x <= maxX; x++) {
        let coverage = 0;
        let red = 0;
        let green = 0;
        let blue = 0;
        for (let dy = -HALO_RADIUS_Y; dy <= HALO_RADIUS_Y; dy++) {
          const sourceY = y + dy;
          if (sourceY < cells.minY || sourceY > cells.maxY)
            continue;
          const weight = weightsY[dy + HALO_RADIUS_Y];
          const source = ((sourceY - cells.minY) * regionWidth + (x - minX)) * 4;
          coverage += horizontal[source] * weight;
          red += horizontal[source + 1] * weight;
          green += horizontal[source + 2] * weight;
          blue += horizontal[source + 3] * weight;
        }
        const target = y * width + x;
        const count = counts[target];
        if (count > 0 && count / 8 > coverage) {
          coverage = count / 8;
          red = rgb[target * 3] / count * coverage;
          green = rgb[target * 3 + 1] / count * coverage;
          blue = rgb[target * 3 + 2] / count * coverage;
        }
        if (coverage <= 0)
          continue;
        const amount = Math.round(strength * Math.min(1, coverage) ** 0.7 * HALO_LEVELS) / HALO_LEVELS;
        if (amount <= 0)
          continue;
        this.haloAmount[target] = amount;
        this.haloRgb[target * 3] = Math.round(red / coverage / LOGO_COLOR_STEP) * LOGO_COLOR_STEP;
        this.haloRgb[target * 3 + 1] = Math.round(green / coverage / LOGO_COLOR_STEP) * LOGO_COLOR_STEP;
        this.haloRgb[target * 3 + 2] = Math.round(blue / coverage / LOGO_COLOR_STEP) * LOGO_COLOR_STEP;
      }
    }
    this.haloDirty = { minX, minY, maxX, maxY };
  }
  /**
   * Scan-converts prism faces into the depth buffer, sampling dot centers. Their ids follow the box faces'. A dot's
   * ray is (t sx, t sy, D (1 - t)) in camera space, the parametrization the box faces use, so depths compare.
   */
  rasterizePolygons(polygons, firstId, pose, dotWidth) {
    const { depth, faceIds, cameraDistance } = this;
    const crossings = [];
    for (let polygonIndex = 0; polygonIndex < polygons.length; polygonIndex++) {
      const polygon = polygons[polygonIndex];
      const { points, nx, ny, nz, d } = polygon;
      const numerator = d - nz * cameraDistance;
      for (let dotY = polygon.minY; dotY <= polygon.maxY; dotY++) {
        const y = dotY + 0.5;
        crossings.length = 0;
        for (let i = 0; i < points.length; i++) {
          const [xa, ya] = points[i];
          const [xb, yb] = points[(i + 1) % points.length];
          if (ya <= y && yb > y || yb <= y && ya > y)
            crossings.push(xa + (y - ya) / (yb - ya) * (xb - xa));
        }
        if (crossings.length < 2)
          continue;
        crossings.sort((a, b) => a - b);
        const sy = (y - pose.centerY) / pose.scale;
        for (let k = 0; k + 1 < crossings.length; k += 2) {
          const first = Math.max(polygon.minX, Math.ceil(crossings[k] - 0.5));
          const last = Math.min(polygon.maxX, Math.ceil(crossings[k + 1] - 0.5) - 1);
          let index = dotY * dotWidth + first;
          for (let dotX = first; dotX <= last; dotX++, index++) {
            const sx = (dotX + 0.5 - pose.centerX) / pose.scale;
            const t = numerator / (nx * sx + ny * sy - nz * cameraDistance);
            if (t > 0 && t < depth[index]) {
              depth[index] = t;
              faceIds[index] = firstId + polygonIndex + 1;
            }
          }
        }
      }
    }
  }
  /** The faces of the prisms that point at the camera: front and back faces and one wall per outline edge. */
  visiblePolygons(m, pose, prisms, dotWidth, dotHeight, lightBackground) {
    const polygons = [];
    const cameraDistance = this.cameraDistance;
    const toCamera = /* @__PURE__ */ __name((x, y, z) => [
      m[0] * x + m[1] * y + m[2] * z,
      m[3] * x + m[4] * y + m[5] * z,
      m[6] * x + m[7] * y + m[8] * z
    ], "toCamera");
    const add = /* @__PURE__ */ __name((corners, normal, color) => {
      const [nx, ny, nz] = toCamera(normal[0], normal[1], normal[2]);
      const [px, py, pz] = corners[0];
      const d = nx * px + ny * py + nz * pz;
      if (nz * cameraDistance - d <= 0)
        return;
      let minX = Infinity;
      let minY = Infinity;
      let maxX = -Infinity;
      let maxY = -Infinity;
      const points = corners.map(([x, y, z]) => {
        const perspective = pose.scale * cameraDistance / (cameraDistance - z);
        const screenX = pose.centerX + x * perspective;
        const screenY = pose.centerY + y * perspective;
        minX = Math.min(minX, screenX);
        minY = Math.min(minY, screenY);
        maxX = Math.max(maxX, screenX);
        maxY = Math.max(maxY, screenY);
        return [screenX, screenY];
      });
      const bounds = {
        minX: Math.max(0, Math.floor(minX)),
        minY: Math.max(0, Math.floor(minY)),
        maxX: Math.min(dotWidth - 1, Math.ceil(maxX)),
        maxY: Math.min(dotHeight - 1, Math.ceil(maxY))
      };
      if (bounds.maxX < bounds.minX || bounds.maxY < bounds.minY)
        return;
      const [red, green, blue] = shadeFace(color, nx, ny, nz, lightBackground);
      polygons.push({ points, ...bounds, nx, ny, nz, d, red, green, blue });
    }, "add");
    const half = DEPTH / 2;
    for (const prism of prisms) {
      const { outline: outline2, z, color } = prism;
      const front = outline2.map(([x, y]) => toCamera(x, y, z + half));
      const back = outline2.map(([x, y]) => toCamera(x, y, z - half));
      add(front, [0, 0, 1], color);
      add(back, [0, 0, -1], color);
      let area = 0;
      for (let i = 0; i < outline2.length; i++) {
        const [xa, ya] = outline2[i];
        const [xb, yb] = outline2[(i + 1) % outline2.length];
        area += xa * yb - xb * ya;
      }
      const winding = area > 0 ? 1 : -1;
      for (let i = 0; i < outline2.length; i++) {
        const j = (i + 1) % outline2.length;
        const [xa, ya] = outline2[i];
        const [xb, yb] = outline2[j];
        const length = Math.hypot(xb - xa, yb - ya);
        if (length < 1e-9)
          continue;
        const normal = [(yb - ya) / length * winding, -(xb - xa) / length * winding, 0];
        add([front[i], front[j], back[j], back[i]], normal, color);
      }
    }
    return polygons;
  }
  visibleFaces(m, origin, pose, boxes, dotWidth, dotHeight, lightBackground) {
    const faces = [];
    const cameraDistance = this.cameraDistance;
    for (const box of boxes) {
      for (let a = 0; a < 3; a++) {
        const u = (a + 1) % 3;
        const v = (a + 2) % 3;
        for (const side of [-1, 1]) {
          const plane = side > 0 ? box.max[a] : box.min[a];
          if ((origin[a] - plane) * side <= 0)
            continue;
          const covered = boxes.some((other) => other !== box && (side > 0 ? other.min[a] : other.max[a]) === plane && other.min[u] <= box.min[u] && other.max[u] >= box.max[u] && other.min[v] <= box.min[v] && other.max[v] >= box.max[v]);
          if (covered)
            continue;
          let minX = Infinity;
          let minY = Infinity;
          let maxX = -Infinity;
          let maxY = -Infinity;
          const corner = [0, 0, 0];
          for (const cornerU of [box.min[u], box.max[u]]) {
            for (const cornerV of [box.min[v], box.max[v]]) {
              corner[a] = plane;
              corner[u] = cornerU;
              corner[v] = cornerV;
              const x = m[0] * corner[0] + m[1] * corner[1] + m[2] * corner[2];
              const y = m[3] * corner[0] + m[4] * corner[1] + m[5] * corner[2];
              const z = m[6] * corner[0] + m[7] * corner[1] + m[8] * corner[2];
              const perspective = pose.scale * cameraDistance / (cameraDistance - z);
              const screenX = pose.centerX + x * perspective;
              const screenY = pose.centerY + y * perspective;
              minX = Math.min(minX, screenX);
              minY = Math.min(minY, screenY);
              maxX = Math.max(maxX, screenX);
              maxY = Math.max(maxY, screenY);
            }
          }
          const face = {
            minX: Math.max(0, Math.floor(minX)),
            minY: Math.max(0, Math.floor(minY)),
            maxX: Math.min(dotWidth - 1, Math.ceil(maxX)),
            maxY: Math.min(dotHeight - 1, Math.ceil(maxY))
          };
          if (face.maxX < face.minX || face.maxY < face.minY)
            continue;
          const [red, green, blue] = shadeFace(box.color, m[a] * side, m[3 + a] * side, m[6 + a] * side, lightBackground);
          faces.push({
            axis: a,
            plane,
            uMin: box.min[u],
            uMax: box.max[u],
            vMin: box.min[v],
            vMax: box.max[v],
            ...face,
            red,
            green,
            blue
          });
        }
      }
    }
    return faces;
  }
};
var playing = false;
async function playEasterEgg3d(tui, screen, egg) {
  if (playing)
    return;
  playing = true;
  const reported = await tui.queryTerminalColors({ timeoutMs: 100 });
  const dark = theme.appearance === "dark";
  const toRgbTuple = /* @__PURE__ */ __name((rgb, fallback) => rgb ? [rgb.r, rgb.g, rgb.b] : fallback, "toRgbTuple");
  const colors = {
    foreground: toRgbTuple(reported.foreground, toRgb(theme.colors.text)),
    background: toRgbTuple(reported.background, dark ? [0, 0, 0] : [255, 255, 255])
  };
  if (tui.hasOverlay()) {
    playing = false;
    return;
  }
  const model = egg.kind === "armin" ? arminModel(toRgb(theme.colors.accent)) : egg.kind === "radius" ? radiusModel(egg.onLogin) : piLogoModel({ column: egg.column, row: egg.row });
  const animation = new EasterEgg3dAnimation(tui, screen, model, colors, () => {
    playing = false;
    overlay.hide();
  });
  const overlay = tui.showOverlay(animation, { anchor: "top-left", width: "100%", maxHeight: "100%" });
}
__name(playEasterEgg3d, "playEasterEgg3d");
var EasterEgg3dAnimation = class {
  static {
    __name(this, "EasterEgg3dAnimation");
  }
  tui;
  /** The screen to dissolve, as rendered lines. */
  screen;
  model;
  foreground;
  background;
  onDone;
  startTime = performance.now();
  lastRender = performance.now();
  timer;
  exit;
  shuffle;
  screenWidth = -1;
  screenHeight = -1;
  /** Star per cell index, or undefined. */
  stars = [];
  cells = [];
  ansiCache = /* @__PURE__ */ new Map();
  raster;
  constructor(tui, screen, model, colors, onDone) {
    this.tui = tui;
    this.screen = screen;
    this.model = model;
    this.raster = new BlockRaster(model.cameraDistance);
    this.foreground = colors.foreground;
    this.background = colors.background;
    this.onDone = onDone;
    this.timer = setInterval(() => {
      if (this.exit && this.exitProgress() >= 1 || performance.now() - this.lastRender > 1e3)
        this.finish();
      else
        this.tui.requestRender();
    }, FRAME_MS);
    this.timer.unref?.();
  }
  /** Play the exit animation. A second call skips it. */
  close() {
    if (this.exit) {
      this.finish();
      return;
    }
    const time = this.elapsed();
    const start = performance.now();
    const motion = this.model.motion;
    if (motion.kind === "radius-morph") {
      this.exit = { start, time, landing: { kind: "rewind", motion } };
      return;
    }
    const yaw = spinAngle(time);
    const turn = Math.PI * 2;
    const targetYaw = Math.ceil(yaw / turn) * turn;
    this.exit = {
      start,
      time,
      landing: { kind: "spin", motion, yaw, targetYaw, offsets: this.blockOffsets(motion, time) }
    };
  }
  handleInput(data) {
    const keybindings = getKeybindings();
    if (keybindings.matches(data, "tui.select.cancel") || keybindings.matches(data, "app.clear"))
      this.close();
    else if (keybindings.matches(data, "tui.select.confirm") && !this.startLogin())
      this.close();
  }
  handleMouse(event) {
    if (event.type === "click" && !this.startLogin())
      this.close();
    return { handled: true, render: false };
  }
  /**
   * Closes the easter egg at once and runs `/login radius`, at any time before leaving, where the easter egg offers
   * sign-up. Returns whether it did.
   */
  startLogin() {
    const motion = this.model.motion;
    if (this.exit || motion.kind !== "radius-morph" || !motion.onLogin)
      return false;
    this.finish();
    motion.onLogin();
    return true;
  }
  invalidate() {
    this.screenWidth = -1;
    this.screenHeight = -1;
    this.ansiCache.clear();
  }
  render(width) {
    const height = Math.max(1, this.tui.terminal.rows);
    const foreground = this.foreground;
    const background = this.background;
    this.lastRender = performance.now();
    if (width !== this.screenWidth || height !== this.screenHeight) {
      this.screenWidth = width;
      this.screenHeight = height;
      this.cells = this.prepareCells(width, foreground);
      this.stars = this.prepareStars(width, height);
    }
    let dissolveTime;
    let captionTime;
    let captionFade;
    let starAlpha;
    let scene;
    if (this.exit) {
      const { time, landing } = this.exit;
      const progress = this.exitProgress();
      const arrival = clamp01(progress / 0.8);
      const settle = 1 - smooth(arrival);
      dissolveTime = Math.min(time, DISSOLVE_END) * (1 - progress);
      captionTime = time;
      captionFade = 1 - smooth(progress / 0.2);
      starAlpha = this.starAlpha(time) * (1 - smooth(progress / 0.3));
      const flight = this.flyProgress(time) * settle;
      if (landing.kind === "spin") {
        const pose = this.spinPose(width, height, flight, time);
        pose.yaw = landing.yaw + (landing.targetYaw - landing.yaw) * easeOut(arrival);
        pose.pitch *= settle;
        pose.roll *= settle;
        const gather = 1 - smooth(progress / 0.5);
        const offsets = landing.offsets.map(([x, y, z]) => [x * gather, y * gather, z * gather]);
        scene = { pose, boxes: this.boxes(landing.motion, offsets), prisms: [] };
      } else {
        scene = this.morphScene(width, height, flight, time * (1 - smooth(progress / 0.75)), landing.motion);
      }
    } else {
      const time = this.elapsed();
      dissolveTime = time;
      captionTime = time;
      captionFade = 1;
      starAlpha = this.starAlpha(time);
      const flight = this.flyProgress(time);
      const motion2 = this.model.motion;
      scene = motion2.kind === "puzzle" ? {
        pose: this.spinPose(width, height, flight, time),
        boxes: this.boxes(motion2, this.blockOffsets(motion2, time)),
        prisms: []
      } : this.morphScene(width, height, flight, time, motion2);
    }
    const raster = this.raster;
    const haloStrength = isLight(background) ? LIGHT_HALO_STRENGTH : 0;
    raster.render(width, height, scene.pose, scene.boxes, scene.prisms, background, haloStrength);
    const halo = /* @__PURE__ */ __name((index, base) => {
      const amount = raster.haloAmount[index];
      if (amount <= 0)
        return base;
      const color = raster.haloRgb;
      return mix(base ?? background, [color[index * 3], color[index * 3 + 1], color[index * 3 + 2]], amount);
    }, "halo");
    const backgroundFade = smooth(dissolveTime / BACKGROUND_FADE);
    const textFade = smooth(dissolveTime / 0.6) * 0.3;
    const textActive = dissolveTime < DISSOLVE_END || backgroundFade < 1;
    const motion = this.model.motion;
    const labels = motion.kind === "puzzle" ? [this.hint(width, height, this.hintAlpha(captionTime) * captionFade, background)] : this.captionLabels(width, height, captionTime, captionFade, background, motion);
    const frame = Math.floor(dissolveTime * 14);
    const now = this.elapsed();
    const starLevel = Math.round(starAlpha * STAR_ALPHA_LEVELS) / STAR_ALPHA_LEVELS;
    const starfield = /* @__PURE__ */ __name((index) => {
      if (starLevel <= 0)
        return void 0;
      const star = this.stars[index];
      if (!star)
        return void 0;
      const flicker = Math.round((0.5 + 0.5 * Math.sin(now * star.speed + star.phase)) * STAR_FLICKER_LEVELS) / STAR_FLICKER_LEVELS;
      return {
        text: star.glyph,
        fg: mix(background, mix(foreground, star.tint, 0.5), star.strength * (0.7 + 0.3 * flicker) * starLevel)
      };
    }, "starfield");
    const lines = [];
    for (let row = 0; row < height; row++) {
      const cells = this.cells[row] ?? [];
      let line2 = "";
      let currentFg = -1;
      let currentBg = -1;
      const emit = /* @__PURE__ */ __name((text, fg, bg) => {
        const fgKey = fg ? this.pack(fg) : -1;
        const bgKey = bg ? this.pack(bg) : -1;
        if (fgKey !== currentFg && text !== " ") {
          line2 += fg ? this.ansi(fgKey, false) : "\x1B[39m";
          currentFg = fgKey;
        }
        if (bgKey !== currentBg) {
          line2 += bg ? this.ansi(bgKey, true) : "\x1B[49m";
          currentBg = bgKey;
        }
        line2 += text;
      }, "emit");
      const label = labels.find((candidate) => candidate?.row === row);
      for (let column = 0; column < width; column++) {
        const index = row * width + column;
        const cell = textActive ? cells[column] : void 0;
        const cellBg = halo(index, cell?.bg && backgroundFade < 1 ? mix(cell.bg, background, backgroundFade) : void 0);
        if (label && column >= label.start && column < label.start + label.text.length) {
          const offset = column - label.start;
          emit(label.text[offset], label.colors[offset], cellBg);
          continue;
        }
        const dots = raster.bits[index];
        if (dots) {
          const step = LOGO_COLOR_STEP * raster.counts[index];
          const rgb = raster.rgb;
          const color = [
            Math.round(rgb[index * 3] / step) * LOGO_COLOR_STEP,
            Math.round(rgb[index * 3 + 1] / step) * LOGO_COLOR_STEP,
            Math.round(rgb[index * 3 + 2] / step) * LOGO_COLOR_STEP
          ];
          emit(BRAILLE[dots], color, cellBg);
          continue;
        }
        if (!cell) {
          const star = starfield(index);
          emit(star?.text ?? " ", star?.fg, cellBg);
          continue;
        }
        const dust = (dissolveTime - cell.delay) / DUST_DURATION;
        if (dust < 0 && cell.width === 2 && !raster.bits[index + 1]) {
          emit(cell.text, mix(cell.fg, background, textFade), cellBg);
          column++;
          continue;
        }
        if (dust < 0 && cell.width === 1) {
          emit(cell.text, mix(cell.fg, background, textFade), cellBg);
          continue;
        }
        const dotCount = dust < 0 ? cell.ink : Math.round(cell.ink * (1 - clamp01(dust)));
        if (dotCount <= 0) {
          const star = starfield(index);
          emit(star?.text ?? " ", star?.fg, cellBg);
          continue;
        }
        let bits = 0;
        let placed = 0;
        for (let attempt = 0; placed < dotCount && attempt < 32; attempt++) {
          const bit = DOT_BITS[Math.floor(hash(cell.seed * 7919 + frame * 131 + attempt) * 8)];
          if (bits & bit)
            continue;
          bits |= bit;
          placed++;
        }
        const fade = textFade + (1 - textFade) * clamp01(dust) ** 0.8;
        emit(BRAILLE[bits], mix(cell.fg, background, fade), cellBg);
      }
      lines.push(`${line2}\x1B[0m`);
    }
    return lines;
  }
  elapsed() {
    return (performance.now() - this.startTime) / 1e3;
  }
  exitProgress() {
    if (!this.exit)
      return 0;
    const duration = this.exit.landing.kind === "rewind" ? RADIUS_EXIT_DURATION : EXIT_DURATION;
    return clamp01((performance.now() - this.exit.start) / 1e3 / duration);
  }
  finish() {
    if (!this.timer)
      return;
    clearInterval(this.timer);
    this.timer = void 0;
    this.onDone();
  }
  /** The spinning puzzle's pose at `time`, `progress` of the way to the center. */
  spinPose(width, height, progress, time) {
    return {
      ...this.placement(width, height, progress),
      yaw: spinAngle(time),
      // Tilts are zero at whole turns, so the camera looks straight at the front of the reassembled logo.
      pitch: 0.3 * Math.sin(spinPhase(time)) * progress,
      roll: 0.06 * Math.sin(2 * spinPhase(time)) * progress
    };
  }
  /** The Radius morph at `time`: its prisms, seen from the morph's still camera. */
  morphScene(width, height, progress, time, motion) {
    const frame = radiusFrame(time, motion.colors);
    return {
      pose: { ...this.placement(width, height, progress), yaw: frame.yaw, pitch: frame.pitch, roll: 0 },
      boxes: [],
      prisms: frame.prisms
    };
  }
  /** The puzzle's blocks, displaced from their places in the model by `offsets`. */
  boxes(motion, offsets) {
    const { columns, rows } = this.model;
    return motion.blocks.map((block2, index) => {
      const [dx, dy, dz] = offsets[index];
      const x = block2.home[0] - columns / 2 + dx;
      const y = block2.home[1] - rows / 2 + dy;
      return { min: [x, y, dz - DEPTH / 2], max: [x + 1, y + 1, dz + DEPTH / 2], color: block2.color };
    });
  }
  /** Each block's displacement from its place in the model at `time`, in grid units. */
  blockOffsets(motion, time) {
    const blocks = motion.blocks;
    const home = /* @__PURE__ */ __name(() => blocks.map(() => [0, 0, 0]), "home");
    if (time < PUZZLE_START)
      return home();
    const cycle = Math.floor((time - PUZZLE_START) / PUZZLE_CYCLE);
    const local = time - PUZZLE_START - cycle * PUZZLE_CYCLE;
    if (this.shuffle?.cycle !== cycle)
      this.shuffle = { cycle, steps: shuffleSteps(this.model, motion, cycle) };
    const steps = this.shuffle.steps;
    const offset = /* @__PURE__ */ __name((position, index) => {
      const block2 = blocks[index].home;
      return [position[0] - block2[0], position[1] - block2[1], position[2] - block2[2]];
    }, "offset");
    const shuffleEnd = PUZZLE_STEP * PUZZLE_STEPS;
    if (local < shuffleEnd) {
      const step = Math.floor(local / PUZZLE_STEP);
      const progress = smooth((local - step * PUZZLE_STEP) / PUZZLE_STEP);
      return steps[step].map((from, index) => {
        const a = offset(from, index);
        const b = offset(steps[step + 1][index], index);
        return [a[0] + (b[0] - a[0]) * progress, a[1] + (b[1] - a[1]) * progress, a[2] + (b[2] - a[2]) * progress];
      });
    }
    if (local < shuffleEnd + PUZZLE_RETURN) {
      const u = (local - shuffleEnd) / PUZZLE_RETURN;
      const remaining = 1 - smooth(u);
      const arc2 = Math.sin(Math.PI * clamp01(u)) * 0.8;
      return steps[PUZZLE_STEPS].map((position, index) => {
        const [x, y, z] = offset(position, index);
        return [x * remaining, y * remaining, z * remaining + (index % 2 === 0 ? arc2 : -arc2)];
      });
    }
    return home();
  }
  flyProgress(time) {
    return smooth((time - FLY_START) / FLY_DURATION);
  }
  starAlpha(time) {
    return smooth((time - STARS_START) / STARS_FADE);
  }
  hintAlpha(time) {
    return smooth((time - FLY_START - FLY_DURATION) / HINT_FADE);
  }
  /** Where the model is drawn and how large, `progress` of the way from its start to the center. */
  placement(width, height, progress) {
    const { columns, rows, cameraDistance, radius, widthShare, heightShare, origin, textRows } = this.model;
    const reach = radius * (cameraDistance / (cameraDistance - radius));
    const startScale = origin ? 2 * (cameraDistance - DEPTH / 2) / cameraDistance : START_SCALE;
    const freeRows = height - textRows.top - textRows.bottom - 1;
    const endScale = Math.max(startScale, Math.min(width * 2 * widthShare, freeRows * 4 * heightShare / 2) / reach);
    const endX = width;
    const endY = (height + textRows.top - textRows.bottom) * 2;
    const startX = origin ? origin.column * 2 + columns : endX;
    const startY = origin ? origin.row * 4 + rows : endY;
    return {
      centerX: startX + (endX - startX) * progress,
      centerY: startY + (endY - startY) * progress,
      // Interpolate the zoom geometrically so it feels uniform.
      scale: startScale * (endScale / startScale) ** progress
    };
  }
  /**
   * The Radius morph's captions at `time`, faded by `fade`, at the bottom: the title, the feature (one or two
   * rows), the sign-up offer, and the hint.
   */
  captionLabels(width, height, time, fade, background, motion) {
    const dim = toRgb(theme.colors.dim);
    const muted = toRgb(theme.colors.muted);
    const accent = toRgb(theme.colors.accent);
    const text = toRgb(theme.colors.text);
    const labels = [];
    for (const caption of radiusCaptions(time, motion.onLogin !== void 0)) {
      const alpha = caption.alpha * fade;
      const decode = /* @__PURE__ */ __name((row, parts, reveal = caption.reveal) => this.decodedLabel(row, width, parts, reveal, alpha, background), "decode");
      switch (caption.kind) {
        case "title":
          labels.push(decode(height - 9, [
            ...Array.from("Radius", (char, index) => ({
              text: char,
              color: this.shimmer(index, motion.colors)
            })),
            { text: " extends your Pi", color: text }
          ]));
          break;
        case "feature": {
          const lines = wrapCaption(caption.text, Math.min(width - 4, CAPTION_WIDTH));
          if (!lines)
            break;
          const firstRow = height - 5 - lines.length;
          lines.forEach((line2, index) => {
            const reveal = clamp01(caption.reveal * (1 + index / 2) - index / 2);
            const at = line2.indexOf(RADIUS_RAINBOW);
            const parts = at < 0 ? [{ text: line2, color: muted }] : [
              { text: line2.slice(0, at), color: muted },
              ...Array.from(RADIUS_RAINBOW, (char, offset) => ({
                text: char,
                color: this.rainbow(offset, background)
              })),
              { text: line2.slice(at + RADIUS_RAINBOW.length), color: muted }
            ];
            labels.push(decode(firstRow + index, parts, reveal));
          });
          break;
        }
        case "sign-up": {
          const key = formatKeyText(getKeybindings().getKeys("tui.select.confirm")[0] ?? "enter");
          labels.push(decode(height - 4, [
            { text: key, color: muted },
            { text: " to ", color: dim },
            { text: "sign up", color: accent }
          ]));
          break;
        }
        case "hint":
          labels.push(this.hint(width, height, alpha, background));
          break;
      }
    }
    return labels;
  }
  /**
   * A centered label `reveal` of the way through decoding: settled characters, then a band of changing braille dust,
   * then blanks. Undefined while hidden or when it does not fit.
   */
  decodedLabel(row, width, parts, reveal, alpha, background) {
    if (alpha <= 0 || reveal <= 0 || row < 0)
      return void 0;
    const label = centeredLabel(row, width, parts);
    if (label.text.length > width)
      return void 0;
    const front = reveal * (label.text.length + CAPTION_SCRAMBLE);
    const glyphFrame = Math.floor(this.elapsed() * CAPTION_GLYPHS_PER_SECOND);
    let text = "";
    for (let index = 0; index < label.text.length; index++) {
      const char = label.text[index];
      const color = label.colors[index];
      if (index < front - CAPTION_SCRAMBLE || char === " ") {
        text += char;
        label.colors[index] = mix(background, color, alpha);
      } else if (index < front) {
        text += CAPTION_DUST[Math.floor(hash(index * 977 + glyphFrame * 131 + row) * CAPTION_DUST.length)];
        label.colors[index] = mix(background, color, alpha * 0.6);
      } else {
        text += " ";
      }
    }
    return { ...label, text };
  }
  /** Color of character `index` of a rainbow text, flowing over time; darker on light backgrounds to stay legible. */
  rainbow(index, background) {
    const hue = ((index * RAINBOW_HUE_PER_CHAR - this.elapsed() * RAINBOW_HUE_PER_SECOND) % 360 + 360) % 360;
    const value = isLight(background) ? 0.7 : 1;
    const channel = /* @__PURE__ */ __name((n) => {
      const k = (n + hue / 60) % 6;
      return 255 * value * (1 - 0.55 * Math.max(0, Math.min(k, 4 - k, 1)));
    }, "channel");
    return [channel(5), channel(3), channel(1)];
  }
  /** Color of character `index` of "Radius": the logo's colors flow through it. */
  shimmer(index, colors) {
    const palette = [colors.blue, colors.teal, colors.yellow, colors.coral];
    const flow = index / SHIMMER_CHARS_PER_COLOR - this.elapsed() * SHIMMER_COLORS_PER_SECOND;
    const position = (flow % palette.length + palette.length) % palette.length;
    const band = Math.floor(position);
    return mix(palette[band], palette[(band + 1) % palette.length], smooth(position - band));
  }
  hint(width, height, alpha, background) {
    if (alpha <= 0)
      return void 0;
    const key = formatKeyText(getKeybindings().getKeys("tui.select.cancel")[0] ?? "escape");
    const result = centeredLabel(height - 2, width, [
      { text: key, color: mix(background, toRgb(theme.colors.muted), alpha) },
      { text: " to return", color: mix(background, toRgb(theme.colors.dim), alpha) }
    ]);
    return result.text.length > width ? void 0 : result;
  }
  /** A sparse, deterministic starfield: one braille dot in about STAR_DENSITY of all cells. */
  prepareStars(width, height) {
    const stars = new Array(width * height);
    for (let index = 0; index < width * height; index++) {
      if (hash(index * 3 + 20973) >= STAR_DENSITY)
        continue;
      const random = /* @__PURE__ */ __name((salt) => hash(index * 7 + salt * 40503), "random");
      stars[index] = {
        glyph: BRAILLE[DOT_BITS[Math.floor(random(1) * 8)]],
        tint: STAR_TINTS[Math.floor(random(2) * STAR_TINTS.length)],
        strength: 0.1 + random(3) * 0.12,
        phase: random(4) * Math.PI * 2,
        speed: 0.4 + random(5) * 0.8
      };
    }
    return stars;
  }
  prepareCells(width, foreground) {
    const cells = parseScreen(this.screen, width, foreground, this.background);
    const height = Math.max(1, this.tui.terminal.rows);
    const { columns, rows, origin } = this.model;
    const centerX = origin ? origin.column + columns / 2 : width / 2;
    const centerY = origin ? origin.row + rows / 4 : height / 2;
    const farthest = Math.hypot(Math.max(centerX, width - centerX), Math.max(centerY, height - centerY) * 2);
    for (let row = 0; row < cells.length; row++) {
      const line2 = cells[row];
      for (let column = 0; column < line2.length; column++) {
        const cell = line2[column];
        const owner = cell.width === 0 ? line2[column - 1] : cell;
        const seed = hash(row * 65537 + column);
        if (cell.width !== 0) {
          const distance = Math.hypot(column - centerX, (row - centerY) * 2) / farthest;
          cell.delay = FLY_START + distance * WAVE_SPREAD + seed * WAVE_JITTER;
        } else {
          cell.delay = owner.delay;
        }
        cell.seed = row * 65537 + column;
        cell.ink = glyphInk(owner.text, seed);
      }
    }
    if (origin) {
      for (let row = origin.row; row < origin.row + Math.ceil(rows / 2); row++) {
        const line2 = cells[row];
        if (!line2)
          continue;
        for (let column = origin.column; column < origin.column + columns; column++) {
          const cell = line2[column];
          if (cell) {
            cell.text = " ";
            cell.width = 1;
            cell.ink = 0;
            cell.bg = void 0;
          }
        }
      }
    }
    return cells;
  }
  pack(color) {
    return Math.round(color[0]) << 16 | Math.round(color[1]) << 8 | Math.round(color[2]);
  }
  ansi(key, isBackground) {
    const cacheKey = key * 2 + (isBackground ? 1 : 0);
    let value = this.ansiCache.get(cacheKey);
    if (value === void 0) {
      const color = rgbColor(key >> 16 & 255, key >> 8 & 255, key & 255);
      const mode = theme.getColorMode();
      value = isBackground ? backgroundAnsi(color, mode) : foregroundAnsi(color, mode);
      this.ansiCache.set(cacheKey, value);
    }
    return value;
  }
};
export {
  EasterEgg3dAnimation,
  playEasterEgg3d
};
