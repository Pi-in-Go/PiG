// SPDX-License-Identifier: MIT
// PiG's easter eggs (D87) in the browser: the pig's head in 3D over the page, after pi's easter-egg-3d.ts as PiG plays it
// (internal/codingagent/pig_logo_animation.go, pig_egg3d.go). Its times, spin, puzzle and light are the terminal's; the
// blocks are drawn as polygons where a terminal has braille dots. The page loads this file when it first plays one (egg.ts).

const DEPTH = 0.7;
const FLY = 0.1;
const FLY_FOR = 1.3;
const STEP = 0.3;
const STEPS = 12;
const HOME = 1;
const SHUFFLE = STEP * STEPS;
const START = FLY + FLY_FOR + 3;
const CYCLE = SHUFFLE + HOME + 0.6;
const EXIT = 1.1;
const DUST = 0.35;
const WAVE = 0.55;
const JITTER = 0.12;
const DISSOLVED = FLY + WAVE + JITTER + DUST;
const RUN_FADE = 0.6;
const RUN_FRAMES = 4;
const TURN = Math.PI * 2;
const TINTS = [[255, 255, 255], [170, 195, 255], [255, 225, 170], [255, 190, 205]];
const MOVES = [[1, 0, 0], [-1, 0, 0], [0, 1, 0], [0, -1, 0], [1, 0, 0], [-1, 0, 0], [0, 1, 0], [0, -1, 0], [0, 0, 1], [0, 0, -1]];

const clamp = (v) => Math.min(1, Math.max(0, v));
export const smooth = (v) => { const t = clamp(v); return t * t * t * (t * (t * 6 - 15) + 10); };
const unit = (v) => { const l = Math.hypot(...v); return v.map((c) => c / l); };
const mix = (a, b, amount) => a.map((c, i) => c + (b[i] - c) * amount);
const LIGHT = unit([-0.45, -0.6, 0.75]);
const HALF = unit([LIGHT[0], LIGHT[1], LIGHT[2] + 1]);

export function hash(value) {
  let x = (value ^ 0x9e3779b9) >>> 0;
  x = Math.imul(x, 0x85ebca6b) >>> 0;
  x = (x ^ (x >>> 13)) >>> 0;
  x = Math.imul(x, 0xc2b2ae35) >>> 0;
  return ((x ^ (x >>> 16)) >>> 0) / 0x100000000;
}

// One turn in each cycle, with the face to the camera in the middle of each rest.
const SPEED = TURN / CYCLE;
function baseSpin(time) {
  const elapsed = time - FLY;
  if (elapsed <= 0) return 0;
  const u = elapsed / 1.4;
  return u < 1 ? SPEED * 1.4 * (u ** 6 - 3 * u ** 5 + 2.5 * u ** 4) : SPEED * (0.7 + elapsed - 1.4);
}
const ALIGN = TURN - (baseSpin(START + CYCLE - 0.3) % TURN);
const spin = (time) => baseSpin(time) + ALIGN * smooth((time - FLY) / FLY_FOR);
export const yawAt = (time) => spin(time) - 0.6 * Math.sin(spin(time));

/** The blocks of a picture whose every square is `size` pixels wide. */
export function blocksOf({ data, width, height }, size = 1, left = 0, columns = width / size) {
  const blocks = [];
  for (let y = 0; y < height / size; y++) {
    for (let x = 0; x < columns; x++) {
      const at = 4 * (((y * size + (size >> 1)) * width) + (left + x) * size + (size >> 1));
      if (data[at + 3]) blocks.push({ home: [x, y, 0], color: [data[at], data[at + 1], data[at + 2]] });
    }
  }
  return blocks;
}

/** Where every block is after each step of a cycle's sliding puzzle. The same cycle always plays the same way. */
export function shuffle(blocks, columns, rows, cycle) {
  let positions = blocks.map((b) => b.home);
  const steps = [positions];
  let random = cycle * 7919 + 1;
  let last = new Set();
  const next = () => hash(random++);
  const key = ([x, y, z]) => ((z + 1) * rows + y) * columns + x;
  for (let step = 0; step < STEPS; step++) {
    const taken = new Set(positions.map(key));
    const after = [...positions];
    const moved = new Set();
    for (let left = Math.round(blocks.length * (0.03 + next() * 0.04)); left > 0; left--) {
      const all = [];
      positions.forEach((p, block) => {
        if (moved.has(block)) return;
        for (const d of MOVES) {
          const to = [p[0] + d[0], p[1] + d[1], p[2] + d[2]];
          if (to[0] < 0 || to[0] >= columns || to[1] < 0 || to[1] >= rows || Math.abs(to[2]) > 1 || taken.has(key(to))) continue;
          all.push({ block, to });
        }
      });
      const fresh = all.filter((c) => !last.has(c.block));
      const pool = fresh.length ? fresh : all;
      const chosen = pool[Math.floor(next() * pool.length)];
      if (!chosen) break;
      taken.add(key(chosen.to));
      after[chosen.block] = chosen.to;
      moved.add(chosen.block);
    }
    last = moved;
    positions = after;
    steps.push(positions);
  }
  return steps;
}

function rotation(yaw, pitch, roll) {
  const [sy, cy, sx, cx, sz, cz] = [Math.sin(yaw), Math.cos(yaw), Math.sin(pitch), Math.cos(pitch), Math.sin(roll), Math.cos(roll)];
  const times = (a, b) => a.map((_, i) => { const r = i - (i % 3); return a[r] * b[i % 3] + a[r + 1] * b[3 + (i % 3)] + a[r + 2] * b[6 + (i % 3)]; });
  return times([cz, -sz, 0, sz, cz, 0, 0, 0, 1], times([1, 0, 0, 0, cx, -sx, 0, sx, cx], [cy, 0, sy, 0, 1, 0, -sy, 0, cy]));
}

/**
 * The faces to paint, from far to near. A box has a center, half sides `h` and `d`, its share `grown` of its full size, and
 * its `cell` while it rests: a face against a resting neighbor is not seen.
 */
export function faces(boxes, pose, camera, light) {
  const m = rotation(pose.yaw, pose.pitch, pose.roll);
  const eye = [m[6] * camera, m[7] * camera, m[8] * camera];
  const resting = new Set();
  for (const b of boxes) if (b.cell !== undefined && b.grown >= 1) resting.add(b.cell);
  // A side is lit alike on every box.
  const lights = [0, 1, 2].map((a) => [-1, 1].map((side) => {
    const [nx, ny, nz] = [m[a] * side, m[3 + a] * side, m[6 + a] * side];
    const diffuse = Math.max(0, nx * LIGHT[0] + ny * LIGHT[1] + nz * LIGHT[2]);
    const rim = Math.max(0, nx * 0.8 - nz * 0.3);
    if (light) return [Math.min(1, 0.55 + diffuse * 0.45 + rim * 0.1), 0];
    return [0.45 + diffuse * 0.78 + rim * 0.25, Math.max(0, nx * HALF[0] + ny * HALF[1] + nz * HALF[2]) ** 24 * 153];
  }));
  const away = (b) => (b.at[0] - eye[0]) ** 2 + (b.at[1] - eye[1]) ** 2 + (b.at[2] - eye[2]) ** 2;
  const out = [];
  for (const { b } of boxes.map((b) => ({ b, far: away(b) })).sort((x, y) => y.far - x.far)) {
    if (b.grown <= 0) continue;
    const half = [b.h * b.grown, b.h * b.grown, b.d * b.grown];
    for (let a = 0; a < 3; a++) {
      const side = eye[a] > b.at[a] ? 1 : -1;
      if ((eye[a] - b.at[a]) * side <= half[a]) continue;
      if (a < 2 && b.cell !== undefined && b.grown >= 1 && resting.has(b.cell + side * (a ? 1000 : 1))) continue;
      const [u, v] = [(a + 1) % 3, (a + 2) % 3];
      const points = [];
      for (const [du, dv] of [[-1, -1], [1, -1], [1, 1], [-1, 1]]) {
        const c = [];
        c[a] = b.at[a] + side * half[a];
        c[u] = b.at[u] + du * half[u];
        c[v] = b.at[v] + dv * half[v];
        const p = (pose.scale * camera) / (camera - (m[6] * c[0] + m[7] * c[1] + m[8] * c[2]));
        points.push(pose.x + (m[0] * c[0] + m[1] * c[1] + m[2] * c[2]) * p, pose.y + (m[3] * c[0] + m[4] * c[1] + m[5] * c[2]) * p);
      }
      const [shade, shine] = lights[a][side > 0 ? 1 : 0];
      out.push({ points, color: b.color.map((c) => Math.round(Math.min(255, c * shade + shine))) });
    }
  }
  return out;
}

/**
 * What is on screen `time` seconds in: `kind` "say" grows the head out of a speck and slides its blocks; "logo" lifts it
 * off the logo at `from` and lets the pig run. `left` is how the person left, if they did.
 */
export function sceneAt(kind, head, run, size, from, time, left) {
  const logo = kind === "logo";
  const pixel = logo ? 0.5 : 1;
  const camera = logo ? 10 : 80;
  const n = head.columns;
  const center = (n * pixel) / 2;
  const radius = Math.hypot(center, center, 1 + DEPTH / 2);
  const reach = radius * (camera / (camera - radius));
  const start = logo ? (from.width / (n * pixel)) * ((camera - DEPTH / 2) / camera) : 0.2;
  const end = Math.max(start, Math.min(size.width * (logo ? 0.35 : 0.45), size.height * 0.46) / reach);
  const origin = logo ? from : { x: size.width / 2, y: size.height * 0.48 };

  const progress = left ? clamp(left.since / EXIT) : 0;
  const at = left ? left.time : time;
  const landing = clamp(progress / 0.8);
  const settle = left ? 1 - smooth(landing) : 1;
  const fly = smooth((at - FLY) / FLY_FOR) * settle;
  const phase = spin(at);
  const pose = {
    x: origin.x + (size.width / 2 - origin.x) * fly,
    y: origin.y + (size.height * 0.48 - origin.y) * fly,
    scale: start * (end / start) ** fly,
    yaw: yawAt(at),
    pitch: 0.3 * Math.sin(phase) * fly * settle,
    roll: 0.06 * Math.sin(2 * phase) * fly * settle,
  };
  if (left) pose.yaw += (Math.ceil(pose.yaw / TURN) * TURN - pose.yaw) * (1 - (1 - landing) ** 3);

  const cycle = Math.floor((at - START) / CYCLE);
  const local = at - START - cycle * CYCLE;
  let runner;
  if (logo && cycle >= 0 && local < SHUFFLE) {
    const weight = smooth(local / RUN_FADE) * (1 - smooth((local - (SHUFFLE - RUN_FADE)) / RUN_FADE)) * (left ? 1 - smooth(left.since / RUN_FADE) : 1);
    if (weight > 0) runner = { weight, frame: Math.floor((local + (left?.since ?? 0)) / (STEP / 3)) % RUN_FRAMES };
  }

  // Blocks trade places one by one while one pig turns into the other.
  const grown = (seed, share) => clamp((share - hash(seed) * 0.85) / 0.15);
  const rests = logo || cycle < 0 || local >= SHUFFLE + HOME;
  const gather = left ? 1 - smooth(progress / 0.5) : 1;
  let steps;
  if (!rests) steps = head.shuffled?.cycle === cycle ? head.shuffled.steps : (head.shuffled = { cycle, steps: shuffle(head.blocks, n, n, cycle) }).steps;
  const step = Math.floor(local / STEP);
  const boxes = runner?.weight >= 1 ? [] : head.blocks.map(({ home, color }, i) => {
    let offset = [0, 0, 0];
    if (!rests && local < SHUFFLE) {
      offset = mix(steps[step][i], steps[step + 1][i], smooth(local / STEP - step)).map((c, a) => c - home[a]);
    } else if (!rests) {
      const u = (local - SHUFFLE) / HOME;
      offset = steps[STEPS][i].map((c, a) => (c - home[a]) * (1 - smooth(u)));
      offset[2] += Math.sin(Math.PI * u) * 0.8 * (i % 2 ? -1 : 1);
    }
    offset = offset.map((c) => c * gather);
    const still = !offset.some(Boolean);
    return {
      at: [(home[0] + offset[0] + 0.5) * pixel - center, (home[1] + offset[1] + 0.5) * pixel - center, offset[2]],
      h: pixel / 2, d: DEPTH / 2, color,
      cell: still ? home[1] * 1000 + home[0] : undefined,
      grown: runner ? 1 - grown(i + 0.5, runner.weight) : 1,
    };
  });
  const layers = [{ boxes, pose }];
  if (runner) {
    const side = (2 * center) / run.columns;
    const turn = 1 - runner.weight;
    layers.push({
      boxes: run.frames[runner.frame].map(({ home: [x, y], color }) => ({
        at: [(x + 0.5 - run.columns / 2) * side, (y + 0.5 - run.rows / 2) * side, 0],
        h: side / 2, d: DEPTH / 2, color, cell: y * 1000 + x, grown: grown(y * 1000 + x, runner.weight),
      })),
      // As long as the head is wide, so that its ends stay clear of the camera, then drawn as much larger.
      pose: { ...pose, yaw: pose.yaw + (Math.round(pose.yaw / TURN) * TURN - pose.yaw) * runner.weight, pitch: pose.pitch * turn, roll: pose.roll * turn, scale: (pose.scale * pixel) / side },
    });
  }
  const dissolve = left ? Math.min(at, DISSOLVED) * (1 - progress) : at;
  const gone = (share) => (left ? 1 - smooth(progress / share) : 1);
  return {
    layers, camera, dissolve,
    cover: smooth(dissolve / 0.5),
    stars: smooth((at - 2.5) / 2) * gone(0.3),
    hint: smooth((at - FLY - FLY_FOR) / 0.5) * gone(0.2),
    over: progress >= 1,
  };
}

async function picture(src) {
  const img = new Image();
  img.src = src;
  await img.decode();
  const canvas = document.createElement("canvas");
  canvas.width = img.naturalWidth;
  canvas.height = img.naturalHeight;
  const ctx = canvas.getContext("2d", { willReadFrequently: true });
  ctx.drawImage(img, 0, 0);
  return ctx.getImageData(0, 0, canvas.width, canvas.height);
}

const css = (c) => `rgb(${c.map(Math.round).join(" ")})`;
const colorOf = (text) => (text.match(/[\d.]+/g) ?? []).slice(0, 3).map(Number);

let playing = false;

/** Plays over the page until the person leaves with Escape or a click. `logo` is the picture that lifts off, if one does. */
async function play(logo) {
  if (playing || document.querySelector("dialog[open]")) return;
  playing = true;
  const kind = logo ? "logo" : "say";
  try {
    const [face, legs] = await Promise.all([picture("/logo.png"), logo && picture("/logo.png?run")]);
    const head = { blocks: blocksOf(face, 3), columns: face.width / 3 };
    const run = legs && { columns: legs.width / RUN_FRAMES, rows: legs.height, frames: Array.from({ length: RUN_FRAMES }, (_, f) => blocksOf(legs, 1, (f * legs.width) / RUN_FRAMES, legs.width / RUN_FRAMES)) };
    await show(kind, head, run, logo);
  } finally {
    playing = false;
  }
}

function show(kind, head, run, logo) {
  const dialog = document.createElement("dialog");
  dialog.className = "pig-egg";
  dialog.setAttribute("aria-label", "A pig in space");
  const canvas = document.createElement("canvas");
  const hint = document.createElement("p");
  const key = document.createElement("kbd");
  key.textContent = matchMedia("(pointer: coarse)").matches ? "Tap" : "Esc";
  hint.append(key, " to return");
  dialog.append(canvas, hint);
  document.body.append(dialog);
  const ctx = canvas.getContext("2d");
  const page = getComputedStyle(document.body);
  const ground = colorOf(page.backgroundColor);
  const ink = colorOf(page.color);
  const light = 0.299 * ground[0] + 0.587 * ground[1] + 0.114 * ground[2] > 128;
  const still = matchMedia("(prefers-reduced-motion: reduce)").matches;
  const box = logo?.getBoundingClientRect();
  const from = box && { x: box.x + box.width / 2, y: box.y + box.height / 2, width: box.width };
  const size = { width: 0, height: 0 };
  let stars = [];
  let dust = [];

  const fit = () => {
    const dots = Math.min(2, devicePixelRatio || 1);
    size.width = innerWidth;
    size.height = innerHeight;
    canvas.width = Math.round(size.width * dots);
    canvas.height = Math.round(size.height * dots);
    ctx.setTransform(dots, 0, 0, dots, 0, 0);
    ctx.lineJoin = "round";
    const area = size.width * size.height;
    stars = Array.from({ length: Math.round(area / 7000) }, (_, i) => {
      const r = (salt) => hash(i * 7 + salt * 0x9e37);
      return { x: r(6) * size.width, y: r(7) * size.height, color: css(mix(ink, TINTS[Math.floor(r(2) * 4)], 0.5)), strength: 0.2 + r(3) * 0.35, phase: r(4) * TURN, speed: 0.4 + r(5) * 0.8, side: r(1) < 0.2 ? 2 : 1.25 };
    });
    const middle = from ?? { x: size.width / 2, y: size.height / 2 };
    const farthest = Math.hypot(Math.max(middle.x, size.width - middle.x), Math.max(middle.y, size.height - middle.y));
    dust = Array.from({ length: Math.min(1600, Math.round(area / 700)) }, (_, i) => {
      const [x, y] = [hash(i * 3 + 1) * size.width, hash(i * 3 + 2) * size.height];
      return { x, y, delay: FLY + (Math.hypot(x - middle.x, y - middle.y) / farthest) * WAVE + hash(i * 3) * JITTER };
    });
  };

  const paint = (scene, time) => {
    ctx.clearRect(0, 0, size.width, size.height);
    ctx.globalAlpha = scene.cover;
    ctx.fillStyle = css(ground);
    ctx.fillRect(0, 0, size.width, size.height);
    if (scene.dissolve < DISSOLVED) {
      ctx.fillStyle = css(ink);
      for (const d of dust) {
        const age = (scene.dissolve - d.delay) / DUST;
        if (age <= 0 || age >= 1) continue;
        ctx.globalAlpha = 0.6 * (1 - age);
        ctx.fillRect(d.x + Math.sin(d.y + age * 3) * 3, d.y - age * 6, 1.5, 1.5);
      }
    }
    if (scene.stars > 0) {
      for (const s of stars) {
        ctx.globalAlpha = s.strength * (0.7 + 0.3 * (0.5 + 0.5 * Math.sin(time * s.speed + s.phase))) * scene.stars;
        ctx.fillStyle = s.color;
        ctx.fillRect(s.x, s.y, s.side, s.side);
      }
    }
    ctx.globalAlpha = 1;
    // The outline closes the hairlines between faces that meet.
    ctx.lineWidth = 1;
    for (const layer of scene.layers) {
      for (const { points: p, color } of faces(layer.boxes, layer.pose, scene.camera, light)) {
        ctx.fillStyle = ctx.strokeStyle = css(color);
        ctx.beginPath();
        ctx.moveTo(p[0], p[1]);
        ctx.lineTo(p[2], p[3]);
        ctx.lineTo(p[4], p[5]);
        ctx.lineTo(p[6], p[7]);
        ctx.closePath();
        ctx.fill();
        ctx.stroke();
      }
    }
    hint.hidden = scene.hint < 0.5;
  };

  return new Promise((resolve) => {
    let began;
    let left;
    let frame = 0;
    let now = 0;
    const finish = () => {
      cancelAnimationFrame(frame);
      removeEventListener("resize", resized);
      logo?.classList.remove("pig-egg-away");
      if (dialog.open) dialog.close();
      dialog.remove();
      resolve();
    };
    const leave = () => {
      if (still || left) return finish();
      left = { time: now, since: 0, at: performance.now() };
    };
    const draw = () => {
      const scene = sceneAt(kind, head, run, size, from, now, left);
      if (scene.over) return false;
      paint(scene, now + (left?.since ?? 0));
      return true;
    };
    const tick = (at) => {
      began ??= at;
      if (left) left.since = Math.max(0, (at - left.at) / 1000);
      else now = (at - began) / 1000;
      if (draw()) frame = requestAnimationFrame(tick);
      else finish();
    };
    const resized = () => { fit(); if (still) draw(); };
    dialog.addEventListener("cancel", (event) => { event.preventDefault(); leave(); });
    dialog.addEventListener("close", finish);
    dialog.addEventListener("click", leave);
    addEventListener("resize", resized);
    fit();
    dialog.showModal();
    logo?.classList.add("pig-egg-away");
    // Without motion the pig stands there, turned a little to the side.
    if (still) { now = START - 1.2; draw(); } else frame = requestAnimationFrame(tick);
  });
}

addEventListener("pig-roam:egg", (event) => void play(event.detail));
