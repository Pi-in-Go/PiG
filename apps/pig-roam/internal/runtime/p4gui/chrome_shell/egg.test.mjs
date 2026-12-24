// SPDX-License-Identifier: MIT
import assert from "node:assert/strict";
import { test } from "node:test";
import { listenForEggs } from "./egg.ts";
import { blocksOf, faces, hash, sceneAt, shuffle, yawAt } from "./pig-egg.js";

const TURN = Math.PI * 2;
const size = { width: 1440, height: 900 };
const from = { x: 40, y: 30, width: 28 };
// A 14 by 14 picture with a pig-like outline, three pixels to a square.
const data = new Uint8ClampedArray(42 * 42 * 4);
for (let y = 0; y < 42; y++) for (let x = 0; x < 42; x++) if (Math.hypot(x - 20.5, y - 20.5) < 18) data.set([90, 200, 150, 255], 4 * (y * 42 + x));
const head = () => ({ blocks: blocksOf({ data, width: 42, height: 42 }, 3), columns: 14 });
const run = { columns: 38, rows: 22, frames: [0, 1, 2, 3].map((f) => [{ home: [f, 0, 0], color: [1, 2, 3] }, { home: [f + 1, 0, 0], color: [1, 2, 3] }]) };

test("the spin faces the person in the middle of each rest, as in the terminal", () => {
  for (let cycle = 0; cycle < 4; cycle++) {
    const turns = yawAt(4.4 + (cycle + 1) * 5.2 - 0.3) / TURN;
    assert.ok(Math.abs(turns - Math.round(turns)) < 1e-9, `cycle ${cycle}: ${turns} turns`);
  }
  // What PiG gives for the same times and numbers (logoSpinAngle, logoHash).
  assert.equal(yawAt(1).toFixed(6), "1.690851");
  assert.equal(yawAt(6).toFixed(6), "8.129858");
  assert.equal(hash(0).toFixed(6), "0.114788");
  assert.equal(hash(1).toFixed(6), "0.246790");
});

test("the puzzle moves blocks one place at a time, never two into one place", () => {
  const { blocks } = head();
  const steps = shuffle(blocks, 14, 14, 3);
  assert.equal(steps.length, 13);
  assert.deepEqual(steps, shuffle(blocks, 14, 14, 3));
  assert.notDeepEqual(steps[12], shuffle(blocks, 14, 14, 4)[12]);
  for (let i = 1; i < steps.length; i++) {
    assert.equal(new Set(steps[i].map(String)).size, blocks.length, `step ${i}`);
    const moves = steps[i].map((p, b) => p.reduce((sum, c, a) => sum + Math.abs(c - steps[i - 1][b][a]), 0));
    assert.ok(moves.every((m) => m <= 1) && moves.some((m) => m === 1), `step ${i}`);
    assert.ok(steps[i].every(([x, y, z]) => x >= 0 && x < 14 && y >= 0 && y < 14 && Math.abs(z) <= 1), `step ${i}`);
  }
});

test("the head lifts off the logo exactly where it is and lands there again", () => {
  const edges = (scene) => {
    const all = scene.layers.flatMap((l) => faces(l.boxes, l.pose, scene.camera, false)).map((f) => f.points);
    const xs = all.flatMap((p) => p.filter((_, i) => i % 2 === 0));
    return [Math.min(...xs), Math.max(...xs)];
  };
  // Twelve of the fourteen squares are drawn, so 24 of the logo's 28 pixels.
  const near = ([a, b]) => assert.ok(Math.abs(a - 28) < 0.5 && Math.abs(b - 52) < 0.5, `${a} to ${b}`);
  near(edges(sceneAt("logo", head(), run, size, from, 0)));
  for (const time of [2, 6, 9]) near(edges(sceneAt("logo", head(), run, size, from, time, { time, since: 0.9 })));
  assert.equal(sceneAt("logo", head(), run, size, from, 6, { time: 6, since: 1.1 }).over, true);
});

test("the pig from the logo runs where the head's blocks would slide, and both fit the window at all times", () => {
  const h = head();
  for (const [kind, still] of [["logo", 0], ["say", 0]]) {
    for (let time = still; time < 11; time += 0.17) {
      const scene = sceneAt(kind, h, run, size, from, time);
      for (const layer of scene.layers) {
        for (const { points } of faces(layer.boxes, layer.pose, scene.camera, true)) {
          assert.ok(points.every((p, i) => p >= 0 && p <= (i % 2 ? size.height : size.width)), `${kind} at ${time}`);
        }
      }
      if (time > 1.5) assert.equal(scene.layers.length, kind === "logo" && (time - 4.4) % 5.2 > 0 && time > 4.4 && (time - 4.4) % 5.2 < 3.6 ? 2 : 1, `${kind} at ${time}`);
    }
  }
  assert.equal(sceneAt("logo", h, run, size, from, 6).layers[0].boxes.length, 0);
});

test("a side against a neighbor is not painted", () => {
  const box = (x) => ({ at: [x, 0, 0], h: 0.5, d: 0.35, color: [100, 100, 100], cell: x, grown: 1 });
  const pose = { x: 0, y: 0, scale: 10, yaw: 0.5, pitch: 0.3, roll: 0 };
  const alone = faces([box(0)], pose, 80, false).length;
  assert.equal(alone, 3);
  assert.equal(faces([box(0), box(1)], pose, 80, false).length, 2 * alone - 1);
  assert.equal(faces([box(0), { ...box(1), grown: 0.5 }], pose, 80, false).length, 2 * alone);
});

test("the words in a message box and a click on the logo at Home play, and nothing else does", () => {
  const { addEventListener, removeEventListener } = globalThis;
  const listeners = new Map();
  globalThis.addEventListener = (type, run) => listeners.set(type, run);
  globalThis.removeEventListener = (type, run) => listeners.get(type) === run && listeners.delete(type);
  try {
    const played = [];
    let home = true;
    const stop = listenForEggs(() => home, (logo) => played.push(logo ?? "typed"));
    const type = (detail) => {
      let sent = true;
      listeners.get("pig-roam:typed")({ detail, preventDefault: () => (sent = false) });
      return sent;
    };
    assert.equal(type("/pigsayhi"), false);
    assert.equal(type("/arminsayshi"), false);
    for (const text of ["/pigsayhi there", "pigsayhi", "/PIGSAYHI", ""]) assert.equal(type(text), true, text);
    assert.deepEqual(played.splice(0), ["typed", "typed"]);

    const img = {};
    const brand = { closest: (s) => (s.includes("[data-pig-roam-brand]") ? { querySelector: () => img } : null) };
    const click = (target, detail) => listeners.get("click")({ target, detail });
    click(brand, 1);
    click(brand, 0); // the keyboard
    click({ closest: () => null }, 1);
    home = false;
    click(brand, 1);
    assert.deepEqual(played, [img]);
    stop();
    assert.equal(listeners.size, 0);
  } finally {
    Object.assign(globalThis, { addEventListener, removeEventListener });
  }
});
