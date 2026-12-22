// SPDX-License-Identifier: MIT
import assert from "node:assert/strict";
import test from "node:test";
import { createWorld, host, layoutFacet, load, settle } from "./harness.mjs";

const view = (id, slot, log, text = id) => ({
  id, slot, title: id,
  render(el) {
    el.textContent = text;
    log.push("mount " + text);
    return () => log.push("clean " + text);
  },
});
const brandMarks = (w) => w.root.querySelectorAll('[data-pig-roam-brand="1"]').length;
const banner = (w) => w.root.querySelector('[data-pig-roam-missing-harness="1"]')?.textContent;

test("the PiG mark stays when a skin's chrome leaves it out, however often the shell renders", async () => {
  const w = createWorld();
  load(w, "layout", "1", layoutFacet);
  load(w, "skins", "1", ({ registerSkin }) => { registerSkin({ id: "bare", label: "Bare", slots: { chrome() {} } }); });
  w.shell.setActiveSkin("bare");
  await settle();
  for (const route of ["coding", "sessions", "home", "coding"]) {
    assert.equal(brandMarks(w), 1, "before " + route);
    w.shell.setRoute(route);
    await settle();
  }
  assert.equal(brandMarks(w), 1);
});

test("a skin's own PiG mark replaces the fallback mark", async () => {
  const w = createWorld();
  load(w, "layout", "1", layoutFacet);
  load(w, "skins", "1", ({ registerSkin }) => {
    registerSkin({ id: "own", label: "Own", slots: { chrome(el, { shell }) { shell.renderBrandMark(el); } } });
  });
  w.shell.setActiveSkin("own");
  await settle();
  w.shell.setRoute("sessions");
  await settle();
  assert.equal(brandMarks(w), 1);
  assert.equal(w.root.querySelector('[data-pig-roam-brand-fallback="1"]'), null);
});

test("disposing a replaced registration leaves its replacement in place", () => {
  const { shell } = createWorld();
  const kinds = {
    toolCard: [(v) => shell.registerToolCard({ id: "x", match: () => true, render() {}, v }), () => shell.getToolCard("t")?.v],
    entryRenderer: [(v) => shell.registerEntryRenderer({ kind: "x", render: v }), () => shell.getEntryRenderer("x")],
    paletteAction: [(v) => shell.registerPaletteAction({ id: "x", label: "", category: "", run() {}, v }), () => shell.getPaletteActions()[0]?.v],
    toolbarItem: [(v) => shell.registerChromeToolbarItem({ id: "x", render() {}, v }), () => shell.getChromeToolbarItems()[0]?.v],
    inspectorTab: [(v) => shell.registerCodingInspectorTab({ id: "x", label: "", render() {}, v }), () => shell.getCodingInspectorTabs()[0]?.v],
    sidebarExt: [(v) => shell.registerSessionSidebarExt({ id: "x", v }), () => shell.getSessionSidebarExts()[0]?.v],
    composerExt: [(v) => shell.registerComposerExt({ id: "x", v }), () => shell.getComposerExts()[0]?.v],
    transcriptExt: [(v) => shell.registerTranscriptHeaderExt({ id: "x", v }), () => shell.getTranscriptHeaderExts()[0]?.v],
  };
  const lost = [];
  for (const [kind, [register, current]] of Object.entries(kinds)) {
    const first = register("first");
    const second = register("second");
    first();
    if (current() !== "second") lost.push(kind);
    second();
    assert.equal(current() ?? undefined, undefined, kind);
  }
  assert.deepEqual(lost, []);
});

test("disposing a replaced skin registration keeps the replacement active", async () => {
  const w = createWorld({ stored: { "pig-roam.skin": "s" } });
  const first = w.shell.registerSkin({ id: "s", label: "First", css: "first" });
  w.shell.registerSkin({ id: "s", label: "Second", css: "second" });
  first();
  assert.equal(w.shell.getActiveSkin()?.label, "Second");
  assert.deepEqual(w.document.adoptedStyleSheets.map((s) => s.text).filter(Boolean), ["second"]);
});

test("removing the last inspector view cleans it up and clears its panel", async () => {
  const w = createWorld();
  const log = [];
  load(w, "layout", "1", layoutFacet);
  load(w, "panel", "1", ({ registerView }) => { registerView(view("p", "inspector", log)); });
  w.shell.setRoute("sessions");
  await settle();
  assert.ok(log.includes("mount p"));
  await w.shell.syncWebScripts({ plugins: [{ name: "layout", digest: "1", url: "/l.js" }] });
  await settle();
  assert.equal(log.at(-1), "clean p");
  assert.equal(w.root.querySelector('[data-view-id="p"]'), null);
});

test("leaving a route cleans up the views it mounted", async () => {
  const w = createWorld({ url: "http://localhost/?route=sessions" });
  const log = [];
  load(w, "layout", "1", layoutFacet);
  load(w, "chat", "1", ({ registerView }) => {
    registerView(view("t", "transcript", log));
    registerView(view("c", "composer", log));
    registerView(view("h", "home", log));
  });
  await settle();
  w.shell.setRoute("home");
  await settle();
  assert.deepEqual(log, ["mount t", "mount c", "clean t", "clean c", "mount h"]);
  w.shell.setRoute("sessions");
  await settle();
  assert.equal(log.filter((l) => l === "clean h").length, 1);
});

const scripts = (w) => w.document.head.querySelectorAll("script");
const entry = (name, digest, css) => ({ name, digest, url: "/" + name + "." + digest + ".js", ...(css ? { css } : {}) });
function runScript(w, tag, log) {
  const [, name, digest] = tag.src.match(/^\/(.+)\.(.+)\.js$/);
  load(w, name, digest, ({ onDispose }) => { log.push("+" + name + digest); onDispose(() => log.push("-" + name + digest)); });
  tag.onload();
}

test("an older script set still loading does not bring back what a newer set replaced or removed", async () => {
  const w = createWorld();
  const log = [];
  const older = w.shell.syncWebScripts({ plugins: [entry("a", "1"), entry("b", "1"), entry("gone", "1")] });
  const newer = w.shell.syncWebScripts({ plugins: [entry("a", "1"), entry("b", "2")] });
  assert.equal(scripts(w).filter((s) => s.src === "/a.1.js").length, 1, "one request for a script both sets want");
  for (let i = 0; i < 10; i++) {
    for (const tag of scripts(w)) runScript(w, tag, log);
    await settle();
  }
  await Promise.all([older, newer]);
  assert.deepEqual(log, ["+a1", "+b2"]);
  assert.deepEqual(w.state().loadedPlugins, ["a", "b"]);
});

test("a reloaded plugin's old stylesheet stays until the new one has loaded", async () => {
  const w = createWorld();
  const log = [];
  const sync = async (set) => {
    const done = w.shell.syncWebScripts(set);
    for (const tag of scripts(w)) runScript(w, tag, log);
    await done;
  };
  const links = () => w.document.head.querySelectorAll('[data-pig-roam-plugin-css="a"]');
  await sync({ plugins: [entry("a", "1", "/a1.css")] });
  await sync({ plugins: [entry("a", "2", "/a2.css")] });
  assert.deepEqual(links().map((l) => l.href), ["/a1.css", "/a2.css"]);
  await sync({ plugins: [entry("a", "3", "/a3.css")] });
  links().at(-1).dispatchEvent({ type: "load", bubbles: false });
  assert.deepEqual(links().map((l) => l.href), ["/a3.css"]);
  await sync({ plugins: [entry("a", "4", "/a4.css")] });
  await sync({ plugins: [] });
  assert.deepEqual(links(), []);
});

test("what a facet registers later belongs to it and goes with it", async () => {
  const w = createWorld();
  let host1;
  load(w, "late", "1", (h) => { host1 = h; });
  host1.registerPaletteAction({ id: "later", label: "Later", category: "c", run() {} });
  assert.equal(w.shell.getPaletteActions()[0].pluginName, "late");
  load(w, "late", "2", () => {});
  assert.deepEqual(w.shell.getPaletteActions(), []);
  host1.registerPaletteAction({ id: "after", label: "After", category: "c", run() {} });
  assert.deepEqual(w.shell.getPaletteActions(), [], "a disposed facet registers nothing");
});

test("the session opened last is the one shown, whichever answers last", async () => {
  const w = createWorld();
  const loaded = [];
  w.window.addEventListener("pig-roam:session-loaded", (ev) => loaded.push(ev.detail.session.id));
  const a = w.shell.selectDurableConversation({ id: "a", title: "A" });
  const b = w.shell.selectSession({ id: "b", title: "B", harness: "pig", path: "/b" });
  w.open("path=%2Fb")[0].json({ messages: [{ id: "mb", text: "from b" }] });
  await b;
  w.open("/a/entries")[0].json({ entries: [{ id: "ma", text: "from a" }] });
  await a;
  assert.deepEqual([w.state().activeSessionId, w.state().activeDurableId, w.state().messages.map((m) => m.content)], ["b", null, ["from b"]]);
  assert.deepEqual(loaded, ["b"]);
  assert.equal(w.state().loadingSession, false);
});

test("the file opened last is the one shown", async () => {
  const w = createWorld();
  const a = w.shell.selectFile("a.txt");
  const b = w.shell.selectFile("b.txt");
  w.open("path=b.txt")[0].json({ content: "B" });
  await b;
  w.open("path=a.txt")[0].json({ content: "A" });
  await a;
  assert.deepEqual([w.state().selectedFile, w.state().selectedFileContent], ["b.txt", "B"]);
});

test("switching folders reads the file list once and forgets the old folder's open file", async () => {
  const w = createWorld({ routes: { "/api/workspace/select": { cwd: "/new" }, "/api/workspace/files": { cwd: "/new", files: ["n"] }, "/api/workspace/prompt-sources": {}, "/api/workspace/diff": { diff: "d" } } });
  w.shell.setState({ cwd: "/old", selectedFile: "old.txt", selectedFileContent: "old" });
  await w.shell.selectProject("/new");
  await settle();
  assert.deepEqual(w.state().workspaceFiles, ["n"]);
  assert.equal(w.state().gitDiff, "d");
  assert.deepEqual([w.state().selectedFile, w.state().selectedFileContent], [null, null]);
  assert.equal(w.requests.filter((r) => r.path.startsWith("/api/workspace/files")).length, 1);
});

test("the folder chosen last keeps its files when an earlier folder answers late", async () => {
  const w = createWorld({ routes: { "/api/workspace/select": (r) => ({ cwd: JSON.parse(r.init.body).path }) } });
  void w.shell.selectProject("/a");
  await settle();
  void w.shell.selectProject("/b");
  await settle();
  for (const dir of ["b", "a"]) {
    for (let i = 0; i < 3; i++) {
      for (const r of w.open("cwd=%2F" + dir)) r.json({ cwd: "/" + dir, files: [dir], diff: dir });
      await settle();
    }
  }
  assert.deepEqual([w.state().cwd, w.state().workspaceFiles, w.state().gitDiff], ["/b", ["b"], "b"]);
});

test("a slow refresh does not put back the folder left meanwhile", async () => {
  const first = { "/api/runtime": { cwd: "/a" }, "/api/fleet": {}, "/api/sessions": {}, "/api/models": {}, "/api/durable/conversations": {}, "/api/providers": {}, "/api/runs": {}, "/api/system/resources": {}, "/api/preferences": {}, "/api/session/permissions": {} };
  const w = createWorld({ routes: first });
  const refresh = w.shell.refreshData();
  await settle();
  w.shell.setState({ cwd: "/b", workspaceFiles: ["b"], gitDiff: "b" });
  for (const r of w.open("cwd=%2Fa")) r.json({ cwd: "/a", files: ["a"], diff: "a", servers: [], skills: [], agentsFiles: [] });
  await refresh;
  assert.deepEqual([w.state().cwd, w.state().workspaceFiles, w.state().gitDiff], ["/b", ["b"], "b"]);
});

test("what the person may do and prefers does not wait for the session scan", async () => {
  const w = createWorld({ routes: { "/api/session/permissions": { canSend: false }, "/api/preferences": { version: 1, theme: "light" } } });
  void w.shell.refreshData();
  await settle();
  assert.equal(w.open("/api/sessions").length, 1, "the session scan is still running");
  assert.equal(w.state().canSend, false);
  assert.equal(w.state().theme, "light");
});

test("an older refresh answering last does not put back what a newer one read", async () => {
  const w = createWorld({ routes: { "/api/fleet": {}, "/api/sessions": {}, "/api/runtime": {}, "/api/durable/conversations": {}, "/api/providers": {} } });
  void w.shell.refreshData();
  void w.shell.refreshData();
  const [older, newer] = w.open("/api/models");
  newer.json({ models: [{ id: "new" }] });
  await settle();
  older.json({ models: [{ id: "old" }] });
  await settle();
  assert.deepEqual(w.state().models.map((m) => m.id), ["new"]);
});

test("a file list or diff read for the folder left does not land in the new one", async () => {
  const w = createWorld({ routes: { "/api/workspace/git/commit": {}, "/api/workspace/file/create": {} } });
  w.shell.setState({ cwd: "/a" });
  void w.shell.gitCommit("m");
  void w.shell.createFile("f");
  await settle();
  w.shell.setState({ cwd: "/b", workspaceFiles: ["b"], gitDiff: "b" });
  for (const r of w.open("cwd=%2Fa")) r.json({ files: ["a"], diff: "a" });
  await settle();
  assert.deepEqual([w.state().workspaceFiles, w.state().gitDiff], [["b"], "b"]);
});

test("following a fragment link opens its session once", async () => {
  const w = createWorld();
  w.window.location.hash = "#/durable/x";
  w.window.dispatchEvent(new Event("popstate"));
  w.window.dispatchEvent(new Event("hashchange"));
  assert.equal(w.open("/api/durable/conversations/x/entries").length, 1);
});

const encoder = new TextEncoder();
// The body of a run's answer; like a browser's, it fails once its request is aborted.
function answerRun(w) {
  const request = w.open("/api/chat/stream")[0];
  const run = stream();
  request.init.signal?.addEventListener("abort", () => run.fail(Object.assign(new Error("aborted"), { name: "AbortError" })));
  request.respond(run.response);
  return run;
}
function stream() {
  let out;
  const body = new ReadableStream({ start(c) { out = c; } });
  return { response: new Response(body, { status: 200, headers: { "X-Pig-Roam-Run-ID": "r" } }), send: (ev) => out.enqueue(encoder.encode("data: " + JSON.stringify(ev) + "\n\n")), fail: (err) => out.error(err) };
}

test("a late answer to Stop does not end the run started after it", async () => {
  const w = createWorld();
  void w.shell.sendPrompt("one");
  answerRun(w);
  await settle();
  const stopped = w.shell.stopRun();
  await settle();
  void w.shell.sendPrompt("two");
  answerRun(w);
  await settle();
  w.open("/api/chat/stop")[0].json({});
  await stopped;
  assert.equal(w.state().streaming, true);
  assert.equal(w.state().activeRunId, "r");
});

test("Stop before the run has an id stops that run alone, once the id is known", async () => {
  const w = createWorld();
  void w.shell.sendPrompt("one");
  await settle();
  const stopped = w.shell.stopRun();
  await settle();
  // An empty id would stop every run of the server.
  assert.equal(w.open("/api/chat/stop").length, 0);
  assert.equal(w.state().streaming, false);
  answerRun(w);
  await settle();
  const [stop] = w.open("/api/chat/stop");
  assert.deepEqual(JSON.parse(stop.init.body), { runId: "r" });
  assert.equal(w.state().activeRunId, null);
  stop.json({});
  await stopped;
});

test("Stop with nothing running asks nothing, and stopping another run leaves the shown one streaming", async () => {
  const w = createWorld();
  void w.shell.stopRun();
  await settle();
  assert.equal(w.open("/api/chat/stop").length, 0);
  void w.shell.sendPrompt("one");
  answerRun(w);
  await settle();
  const other = w.shell.stopRun("another");
  await settle();
  w.open("/api/chat/stop")[0].json({});
  await other;
  assert.equal(w.state().streaming, true);
  assert.equal(w.state().activeRunId, "r");
});

for (const name of ["gitStage", "gitUnstage", "gitDiscard"]) {
  test(`${name} keeps to the workspace it was asked in when another is opened meanwhile`, async () => {
    const w = createWorld();
    w.shell.setState({ cwd: "/a" });
    void w.shell[name](["one", "two"]);
    const route = "/api/workspace/git/" + name.slice(3).toLowerCase();
    w.open(route)[0].json({});
    w.shell.setState({ cwd: "/b" });
    await settle();
    assert.deepEqual(JSON.parse(w.open(route)[0].init.body), { path: "two", cwd: "/a" });
  });
}

test("a cancelled upload ends its request", async () => {
  const w = createWorld();
  const controller = new AbortController();
  const upload = w.shell.uploadAttachment(new File(["x"], "a.txt"), { signal: controller.signal });
  await settle();
  const [request] = w.open("/api/attachments");
  controller.abort();
  assert.equal(request.init.signal?.aborted, true);
  upload.catch(() => {});
  request.json({});
});

test("a run's notices and usage stay out of a session opened while it streams", async () => {
  const w = createWorld({ routes: { "/api/durable/conversations/b/entries": { entries: [{ id: "mb", text: "from b" }] } } });
  void w.shell.sendPrompt("one");
  const run = answerRun(w);
  await settle();
  await w.shell.selectDurableConversation({ id: "b", title: "B" });
  run.send({ type: "notice", text: "from the other run" });
  run.send({ type: "context_usage", contextUsage: { used: 5, window: 10 } });
  run.send({ type: "todos_update", todos: [{ id: "1" }] });
  run.send({ type: "message_end", tokens: { input: 3 }, contextUsage: { used: 5, window: 10 } });
  await settle(3);
  const s = w.state();
  assert.deepEqual(s.messages.map((m) => m.content), ["from b"]);
  assert.deepEqual([s.contextUsage, s.todos, s.sessionTokens, s.telemetry], [undefined, undefined, undefined, undefined]);
});

const harnesses = [{ id: "pig", thinkingLevels: ["low", "high"] }, { id: "other", thinkingLevels: ["max"] }];

test("a skin's harness brings its own thinking levels", () => {
  const w = createWorld();
  w.shell.setState({ harnesses, activeHarness: "pig", thinkingLevels: ["low", "high"], thinkingLevel: "low" });
  w.shell.registerSkin({ id: "s", label: "S", harnessId: "other" });
  w.shell.setActiveSkin("s");
  assert.deepEqual([w.state().activeHarness, w.state().thinkingLevels, w.state().thinkingLevel], ["other", ["max"], "max"]);
});

test("reloading the active skin keeps its page open", async () => {
  const w = createWorld({ stored: { "pig-roam.skin": "s" } });
  const skin = ({ registerSkin }) => { registerSkin({ id: "s", label: "S", routes: [{ id: "extra", label: "Extra", render(el) { el.textContent = "extra page"; } }] }); };
  load(w, "layout", "1", layoutFacet);
  load(w, "skin", "1", skin);
  w.shell.setRoute("extra");
  await settle();
  assert.match(w.root.textContent, /extra page/);
  load(w, "skin", "2", skin);
  await settle();
  assert.equal(w.state().activeRoute, "extra");
  assert.match(w.root.textContent, /extra page/);
});

test("the notice for a skin's missing harness shows once the harnesses are known", async () => {
  const w = createWorld({ stored: { "pig-roam.skin": "s" }, routes: { "/api/fleet": { harnesses } } });
  load(w, "layout", "1", layoutFacet);
  load(w, "skin", "1", ({ registerSkin }) => { registerSkin({ id: "s", label: "S", harnessId: "absent" }); });
  await settle();
  assert.equal(banner(w), undefined);
  void w.shell.refreshData();
  for (let i = 0; i < 4; i++) {
    for (const r of w.open("/api/")) r.json({});
    await settle();
  }
  assert.match(banner(w) ?? "", /absent/);
});

test("the runtime check asks once at a time and not from a hidden tab", async () => {
  const w = createWorld({ mount: false, routes: Object.fromEntries(["fleet", "sessions", "models"].map((p) => ["/api/" + p, {}])) });
  const ticks = [];
  const real = globalThis.setInterval;
  globalThis.setInterval = (fn) => { ticks.push(fn); return 0; };
  try { await host.boot(); } finally { globalThis.setInterval = real; }
  assert.equal(ticks.length, 1);
  const asked = () => w.requests.filter((r) => r.path === "/api/runtime").length;
  const before = asked();
  ticks[0](); ticks[0](); ticks[0]();
  assert.equal(asked() - before, 1);
  for (const r of w.open("/api/runtime")) r.json({});
  await settle();
  w.document.hidden = true;
  ticks[0]();
  assert.equal(asked() - before, 1);
  w.document.hidden = false;
  w.document.dispatchEvent(new Event("visibilitychange"));
  assert.equal(asked() - before, 2);
});
