// SPDX-License-Identifier: MIT
// The shipped skins, loaded as their own scripts into the shipped host.
import assert from "node:assert/strict";
import test from "node:test";
import { createWorld, layoutFacet, loadSkin, load, settle } from "./harness.mjs";

const SKINS = { dsh: "dsh.web", hermes: "hermes.desktop", opencode: "opencode.gui" };
const answers = { "/api/terminals": { supported: false }, "/api/workspace/recent": {}, "/api/workspace/worktrees": {} };

async function shown(name) {
  const w = createWorld({ routes: answers });
  load(w, "layout", "1", layoutFacet);
  loadSkin(w, name);
  await settle(3);
  const id = w.shell.listSkins()[0].id;
  return { ...w, id };
}

const footprint = (w) => ({
  title: w.document.title,
  html: [...w.document.documentElement._attrs].sort(),
  body: [...w.document.body._attrs].sort(),
  style: [...w.document.documentElement.style.props.keys()],
  sheets: w.document.adoptedStyleSheets.length,
  listeners: [...w.listeners].filter(([, fns]) => fns.size).map(([type, fns]) => [type, fns.size]).sort(),
  intervals: w.intervals.size,
});

for (const name of Object.keys(SKINS)) {
  test(`leaving the ${name} skin leaves nothing of it on the page`, async () => {
    const w = await shown(name);
    w.document.title = "PiG Roam";
    w.shell.setState({ sessionStartedAt: "2026-01-01T00:00:00Z" });
    await settle();
    const before = footprint(w);
    w.shell.setActiveSkin(w.id);
    await settle(3);
    w.window.paint();
    assert.equal(w.document.documentElement.dataset.skin, w.id);
    w.shell.setState({ theme: "light" });
    w.shell.setState({ theme: "system" });
    w.shell.setActiveSkin(null);
    await settle(3);
    w.window.paint();
    assert.deepEqual(footprint(w), before);
  });

  test(`the ${name} skin paints once per frame while an answer streams`, async () => {
    const w = await shown(name);
    w.shell.setActiveSkin(w.id);
    await settle(3);
    w.window.paint();
    const created = () => { const n = w.document.created; w.document.created = 0; return n; };
    const messages = Array.from({ length: 20 }, (_, i) => ({ id: "m" + i, role: i % 2 ? "assistant" : "user", content: "text " + i, harness: "pig", timestamp: "" }));
    w.shell.setState({ messages, activeSessionId: "s" });
    w.window.paint();
    created();
    w.shell.setState({ messages: [...messages, { ...messages[1], id: "last", content: "x" }] });
    w.window.paint();
    const once = created();
    for (let i = 0; i < 50; i++) w.shell.setState({ messages: [...messages, { ...messages[1], id: "last", content: "x".repeat(i) }] });
    w.window.paint();
    const fifty = created();
    console.log(`${name}: ${once} elements for one delta, ${fifty} for fifty in one frame`);
    assert.ok(once > 0);
    assert.ok(fifty <= once * 1.5, `${fifty} elements built for one frame`);
  });
}
