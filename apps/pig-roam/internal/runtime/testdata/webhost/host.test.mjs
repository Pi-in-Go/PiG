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
// A page with a session open: a blank one is saved before its first message is sent.
function openSession(opts) {
  const w = createWorld(opts);
  w.shell.setState({ activeSessionId: "s", activeSessionPath: "/s.jsonl" });
  return w;
}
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
  return { response: new Response(body, { status: 200, headers: { "X-Pig-Roam-Run-ID": "r" } }), send: (ev) => out.enqueue(encoder.encode("data: " + JSON.stringify(ev) + "\n\n")), fail: (err) => out.error(err), end: () => out.close() };
}

test("a late answer to Stop does not end the run started after it", async () => {
  const w = openSession();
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
  const w = openSession();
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
  const w = openSession();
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
  const w = openSession({ routes: { "/api/durable/conversations/b/entries": { entries: [{ id: "mb", text: "from b" }] } } });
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

test("an answer stays on its chat when the chat is opened again while it runs", async () => {
  const saved = [{ id: "u1", role: "user", text: "yes" }, { id: "a1", role: "assistant", text: "first" }, { id: "u2", role: "user", text: "yes" }];
  let entries = saved;
  const w = createWorld({ routes: { "/api/durable/conversations/b/entries": { entries: [{ id: "mb", role: "user", text: "from b" }] }, "/api/durable/conversations/a/entries": () => ({ entries }) } });
  const shown = () => w.state().messages.map((m) => [m.role, m.content]);
  w.shell.setState({ activeSessionId: "a", activeDurableId: "a" });
  void w.shell.sendPrompt("yes");
  const run = answerRun(w);
  await settle();
  run.send({ type: "text_delta", text: "se" });
  await settle(3);
  const live = [["user", "yes"], ["assistant", "first"], ["user", "yes"], ["assistant", "se"]];
  // The open chat's own row.
  await w.shell.selectDurableConversation({ id: "a", title: "A" });
  assert.deepEqual(shown(), live);
  // Another chat, and back: what arrived meanwhile is there, and what follows too.
  await w.shell.selectDurableConversation({ id: "b", title: "B" });
  run.send({ type: "text_delta", text: "co" });
  await settle(3);
  assert.deepEqual(shown(), [["user", "from b"]]);
  await w.shell.selectDurableConversation({ id: "a", title: "A" });
  run.send({ type: "text_delta", text: "nd" });
  await settle(3);
  assert.deepEqual(shown().at(-1), ["assistant", "second"]);
  assert.equal(shown().length, 4);
  run.end();
  await settle(3);
  assert.equal(w.state().streaming, false);
  assert.equal(w.state().messages.at(-1).streaming, false);
  // Once saved, the answer is the saved one alone.
  entries = [...saved, { id: "a2", role: "assistant", text: "second" }];
  await w.shell.selectDurableConversation({ id: "a", title: "A" });
  assert.deepEqual(w.state().messages.map((m) => m.id), ["u1", "a1", "u2", "a2"]);
});

test("an answer keeps what its requests measured, while it runs and from a saved chat", async () => {
  const usage = { input: 40, output: 5, cacheRead: 110, cacheWrite: 0, cost: { total: 0.5 } };
  const spent = { input: 140, output: 30, cacheRead: 120, cacheWrite: 0, cost: { total: 0.75 } };
  const w = openSession({ routes: { "/api/durable/conversations/b/entries": { entries: [{ id: "x", role: "assistant", text: "a", usage, spent }, { id: "y", role: "assistant", text: "b", usage }] } } });
  void w.shell.sendPrompt("one");
  const run = answerRun(w);
  await settle();
  run.send({ type: "message_end", tokens: { input: 100, output: 25, cacheRead: 10 }, cost: 0.25 });
  run.send({ type: "message_end", tokens: { input: 40, output: 5, cacheRead: 110 }, cost: 0.5 });
  await settle(3);
  const live = w.state().messages.at(-1);
  assert.deepEqual([live.tokens.input, live.spent, live.cost], [40, { input: 140, output: 30, cacheRead: 120, cacheWrite: 0 }, 0.75]);
  await w.shell.selectDurableConversation({ id: "b", title: "B" });
  assert.deepEqual(w.state().messages.map((m) => [m.tokens.input, m.spent.input, m.cost]), [[40, 140, 0.75], [40, 40, 0.5]]);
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

test("a browser that is not signed in goes to the sign-in page before anything asks for data", async () => {
  const w = createWorld({ mount: false, stored: { "p4.sign-in": "ended" } });
  const gone = [];
  w.window.location.replace = (to) => gone.push(to);
  const booted = host.boot();
  w.open("/_pig-roam/signed-in")[0].json({}, 401);
  await booted;
  assert.deepEqual(gone, ["/_pig-roam/sign-in/owner/"]);
  assert.equal(localStorage.getItem("p4.sign-in"), null);
  assert.deepEqual(w.requests.map((r) => r.path), ["/_pig-roam/signed-in"]);
});

test("every request to PiG Roam carries the sign-in, a plugin's plain fetch too, and no other origin gets it", async () => {
  const w = createWorld({ mount: false, stored: { "p4.sign-in": "mine" }, routes: { "/_pig-roam/signed-in": {} } });
  const real = globalThis.setInterval;
  globalThis.setInterval = () => 0;
  try { await host.boot(); } finally { globalThis.setInterval = real; }
  const sent = (path, init) => {
    void fetch(path, init);
    return new Headers(w.requests.at(-1).init.headers).get("authorization");
  };
  assert.equal(sent("/api/fleet"), "Bearer mine");
  assert.equal(sent(new URL("/api/fleet", window.location.href)), "Bearer mine");
  assert.equal(sent("/api/fleet", { method: "POST", headers: { Authorization: "Bearer own" } }), "Bearer own");
  assert.equal(sent("https://elsewhere.example/api/fleet"), null);
  assert.equal(sent("//elsewhere.example/api/fleet"), null);
  localStorage.removeItem("p4.sign-in");
  assert.equal(sent("/api/fleet"), null);
  assert.ok(w.requests.every((r) => r.path.includes("elsewhere") || r.path === "/api/fleet" || new Headers(r.init.headers).get("authorization") === "Bearer mine"));
});

test("the runtime check asks once at a time and not from a hidden tab", async () => {
  const w = createWorld({ mount: false, routes: { "/_pig-roam/signed-in": {}, ...Object.fromEntries(["fleet", "sessions", "models"].map((p) => ["/api/" + p, {}])) } });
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

test("the page of somebody who is not an owner asks for nothing that only an owner gets", async () => {
  const w = createWorld({ mount: false });
  const ticks = [];
  const real = globalThis.setInterval;
  globalThis.setInterval = (fn) => { ticks.push(fn); return 0; };
  try {
    const booted = host.boot();
    w.open("/_pig-roam/signed-in")[0].json({}, 200, { "X-Pig-Roam-Access": "shared" });
    await booted;
  } finally { globalThis.setInterval = real; }
  await settle();
  ticks[0]();
  assert.deepEqual([...new Set(w.requests.map((r) => r.path))].sort(), [
    "/_pig-roam/signed-in", "/api/durable/conversations", "/api/preferences", "/api/session/permissions",
  ]);
});

test("the first message of a blank session is sent in a saved conversation", async () => {
  const w = createWorld({ routes: { "/api/durable/conversations/7/entries": { entries: [] } } });
  void w.shell.sendPrompt("one");
  void w.shell.sendPrompt("pressed twice");
  await settle();
  const saves = w.open("/api/durable/conversations").filter((r) => r.init?.method === "POST");
  assert.equal(saves.length, 1);
  assert.equal(w.open("/api/chat/stream").length, 0);
  saves[0].json({ conversation: { id: "7", title: "T" } });
  for (let i = 0; i < 5; i++) {
    for (const list of w.open("/api/durable/conversations")) list.json({ conversations: [{ id: "7", title: "T" }] });
    await settle();
  }
  const runs = w.open("/api/chat/stream");
  assert.equal(runs.length, 1);
  const body = JSON.parse(runs[0].init.body);
  assert.deepEqual([body.prompt, body.durableConversationId], ["one", "7"]);
  assert.deepEqual(w.state().messages.map((m) => m.content), ["one", ""]);
});

test("a blank session that can't be saved still sends its message", async () => {
  const w = createWorld();
  void w.shell.sendPrompt("one");
  await settle();
  w.open("/api/durable/conversations").find((r) => r.init?.method === "POST").json({ error: "no" }, 503);
  await settle(3);
  const [run] = w.open("/api/chat/stream");
  assert.equal(JSON.parse(run.init.body).durableConversationId, "");
});

test("a page opened at a chat's address takes the chat's name and folder from the list it has not read yet", async () => {
  const w = createWorld({ url: "http://localhost/#/durable/7", routes: { "/api/durable/conversations/7/entries": { entries: [{ id: "m", text: "hello" }] } } });
  w.shell.setState({ cwd: "/launch" });
  await settle();
  assert.equal(w.state().activeSessionTitle, null);
  assert.equal(w.state().loadingSession, true);
  w.open("/api/durable/conversations")[0].json({ conversations: [{ id: "7", title: "Fix the build", cwd: "/work" }] });
  await settle(3);
  const { activeDurableId, activeSessionTitle, cwd, loadingSession, messages, activeRoute } = w.state();
  assert.deepEqual([activeDurableId, activeSessionTitle, cwd, loadingSession, messages.length, activeRoute], ["7", "Fix the build", "/work", false, 1, "coding"]);
});

test("an address that names a session by its id opens the file the session list gives", async () => {
  const w = createWorld({ url: "http://localhost/#/session/s1", mount: false });
  w.shell.mount(w.root);
  void w.shell.refreshData();
  await settle();
  assert.equal(w.open("/api/sessions/messages").length, 0);
  w.open("/api/sessions").find((r) => r.path === "/api/sessions").json({ sessions: [{ id: "s1", title: "Old one", harness: "pig", cwd: "/old", path: "/s/1.jsonl" }] });
  for (let i = 0; i < 6; i++) { for (const r of w.open("/api/")) if (!r.path.includes("/messages")) r.json({}); await settle(2); }
  assert.deepEqual(w.open("/api/sessions/messages").map((r) => r.path), ["/api/sessions/messages?path=" + encodeURIComponent("/s/1.jsonl")]);
  assert.equal(w.state().activeSessionTitle, "Old one");
});

test("the open chat's own link brings it back without loading it again", async () => {
  const w = createWorld({ url: "http://localhost/#/durable/7", routes: { "/api/durable/conversations": { conversations: [{ id: "7", title: "T" }] }, "/api/durable/conversations/7/entries": { entries: [] } } });
  await settle(3);
  w.shell.setState({ streaming: true, messages: [{ id: "live", role: "assistant", content: "so far" }] });
  w.shell.setRoute("home");
  w.window.dispatchEvent(new Event("popstate"));
  await settle(3);
  assert.equal(w.state().activeRoute, "coding");
  assert.equal(w.state().messages[0]?.content, "so far");
  assert.equal(w.requests.filter((r) => r.path.includes("/7/entries")).length, 1);
});

test("a plugin's view is drawn in its slot of the frame, without the older page's, and leaves with the plugin", async () => {
  const w = createWorld({ url: "http://localhost/?route=home" });
  const cleaned = [];
  const view = (id, slot, text) => ({ id, slot, title: id, render(el) { el.textContent = text; return () => { cleaned.push(id); }; } });
  for (const name of ["home", "core"]) load(w, "@pig-roam/" + name, "1", ({ registerView }) => registerView(view("old", "home", "older page")));
  load(w, "frame", "1", ({ registerView, shell }) => registerView({
    id: "roam-frame", slot: "frame", title: "Frame",
    render(el) {
      const at = document.createElement("div");
      at.dataset.at = "home";
      el.append(at);
      return shell.renderPluginViews(at, "home");
    },
  }));
  load(w, "mine", "1", ({ registerView }) => {
    registerView(view("hello", "home", "hello from a plugin"));
    registerView({ id: "broken", slot: "home", title: "Broken", render() { throw new Error("no"); } });
  });
  await settle();
  const shown = () => w.root.querySelector('[data-at="home"]').textContent;
  assert.match(shown(), /hello from a plugin/);
  assert.match(shown(), /Plugin render error \(broken\)/);
  assert.doesNotMatch(shown(), /older page/);
  const before = cleaned.length;
  load(w, "mine", "2", () => {});
  await settle();
  assert.equal(shown(), "");
  assert.deepEqual(cleaned.slice(before), ["hello"]);
});

const lastMessage = (w) => w.state().messages.at(-1);
async function runWith(w, events) {
  const run = answerRun(w);
  await settle();
  for (const ev of events) run.send(ev);
  await settle(2);
  return run;
}

test("Stop shows on the answer at once, with nothing in it still going", async () => {
  const w = openSession();
  void w.shell.sendPrompt("one");
  await runWith(w, [{ type: "text_delta", text: "so far" }, { type: "tool_start", toolId: "c", toolName: "bash" }]);
  void w.shell.stopRun();
  const { stopped, streaming, content, toolCalls } = lastMessage(w);
  assert.deepEqual([stopped, streaming, content, toolCalls[0].status, toolCalls[0].output], [true, false, "so far", "error", "No result was received."]);
});

test("a run stopped before it has an id, or from elsewhere, shows as stopped", async () => {
  const early = openSession();
  void early.shell.sendPrompt("one");
  await settle();
  void early.shell.stopRun();
  assert.equal(lastMessage(early).stopped, true);
  const w = openSession();
  void w.shell.sendPrompt("one");
  const run = await runWith(w, [{ type: "text_delta", text: "x" }, { type: "done", error: "cancelled" }]);
  run.end();
  await settle();
  assert.deepEqual([lastMessage(w).stopped, lastMessage(w).content, w.state().streaming], [true, "x", false]);
});

test("an answer keeps its text, tools and failed attempts in the order they happened", async () => {
  const w = openSession();
  void w.shell.sendPrompt("one");
  const run = await runWith(w, [
    { type: "text_delta", text: "a" }, { type: "text_delta", text: "b" },
    { type: "tool_start", toolId: "c", toolName: "bash" }, { type: "tool_end", toolId: "c", result: "ok" }, { type: "message_end" },
    { type: "retry", retry: { attempt: 1, message: "503" }, entryKind: "retry", text: "503" },
  ]);
  assert.deepEqual([lastMessage(w).kind, lastMessage(w).retry.message], ["retry", "503"]);
  for (const ev of [{ type: "text_delta", text: "d" }, { type: "message_end" }, { type: "text_delta", text: "e" }]) run.send(ev);
  await settle(2);
  assert.deepEqual(lastMessage(w).parts, [
    { kind: "text", text: "ab" }, { kind: "tool", tool: 0 }, { kind: "failed", text: "503" }, { kind: "text", text: "d" }, { kind: "text", text: "e" },
  ]);
  assert.equal(lastMessage(w).content, "abde");
  // Skins that show a retry in place of the answer show the answer again.
  assert.deepEqual([lastMessage(w).kind === "retry", lastMessage(w).retry], [false, undefined]);
  run.send({ type: "error", error: "400 no" });
  run.send({ type: "done", error: "failed" });
  run.end();
  await settle();
  assert.deepEqual([lastMessage(w).error, lastMessage(w).content], ["400 no", "abde400 no"]);
});

test("a sent message shows its quote and files as it is saved", async () => {
  const w = openSession();
  const tick = String.fromCharCode(96).repeat(3);
  void w.shell.sendPrompt("look", {
    quote: { text: " one\ntwo " },
    contextSnippets: [{ path: "a.go", startLine: 3, endLine: 5, text: "x := 1" }],
    attachments: [{ id: "1", name: "p.png", path: "/data/attachments/att-1-p.png", mime: "image/png" }],
  });
  await settle();
  const sent = w.state().messages.at(-2);
  assert.equal(sent.content, "> one\n> two\n\nContext (a.go:3-5):\n" + tick + "\nx := 1\n" + tick + "\n\n[Attachment: p.png (/data/attachments/att-1-p.png)]\n\nlook");
});

const chat = (entries, live) => ({ entries, live });
const u1 = { id: "u1", role: "user", text: "one" };

test("a message the agent can't take yet waits in the chat, and follows the run without a gap", async () => {
  const w = openSession();
  w.shell.setState({ activeSessionId: "7", activeDurableId: "7", activeSessionPath: null, activeModel: "m2" });
  void w.shell.sendPrompt("one");
  const run = await runWith(w, [{ type: "text_delta", text: "a1" }]);
  const steered = w.shell.steerRun("r", "two", "steer", { quote: { text: "q" } });
  await settle();
  const [steer] = w.open("/api/chat/steer");
  assert.deepEqual(JSON.parse(steer.init.body), { runId: "r", text: "two", mode: "steer", model: "m2", thinkingLevel: "", quote: { text: "q" } });
  const item = { id: "q1", text: "two", prompt: "> q\n\ntwo" };
  steer.json({ ok: true, mode: "queue", queue: { queued: [item], returned: 0, rev: 5 } });
  await steered;
  assert.deepEqual(w.state().queued, [item]);
  // An older account of the queue, sent before, changes nothing.
  run.send({ type: "queue", queued: [], returned: 0, rev: 4 });
  await settle();
  assert.equal(w.state().queued.length, 1);
  const flags = [];
  w.shell.subscribe((state) => flags.push(state.streaming));
  run.send({ type: "done" });
  run.send({ type: "queue", queued: [], returned: 0, rev: 6 });
  run.send({ type: "next", runId: "r2", entryId: "9", message: "> q\n\ntwo", harness: "pig" });
  run.end();
  await settle(3);
  assert.deepEqual([w.state().queued, w.state().activeRunId, flags.includes(false)], [[], "r2", false]);
  assert.deepEqual(w.state().messages.map((m) => [m.role, m.content, Boolean(m.streaming)]), [
    ["user", "one", false], ["assistant", "a1", false], ["user", "> q\n\ntwo", false], ["assistant", "", true],
  ]);
  assert.equal(w.open("/api/chat/stream")[0].path, "/api/chat/stream?runId=r2");
  const second = await runWith(w, [{ type: "text_delta", text: "a2" }, { type: "done" }]);
  second.end();
  await settle(2);
  assert.deepEqual([lastMessage(w).content, w.state().streaming], ["a2", false]);
});

test("a chat that opens while its run goes on shows the run from its start, and what waits", async () => {
  const queued = [{ id: "q1", text: "two", prompt: "two" }];
  const w = createWorld({ routes: { "/api/durable/conversations/7/entries": chat([u1], { runId: "r", entryId: "u1", queued, returned: 0, rev: 3 }) } });
  void w.shell.selectDurableConversation({ id: "7", title: "T" });
  await settle(3);
  assert.equal(w.open("/api/chat/stream")[0].path, "/api/chat/stream?runId=r");
  assert.deepEqual([w.state().streaming, w.state().activeRunId, w.state().queued], [true, "r", queued]);
  const run = await runWith(w, [{ type: "text_delta", text: "a1" }]);
  assert.deepEqual(w.state().messages.map((m) => m.content), ["one", "a1"]);
  // Another chat has no part in it.
  w.shell.setState({ activeSessionId: "8", activeDurableId: "8", messages: [] });
  assert.deepEqual(w.state().queued, []);
  run.end();
});

test("a run that ended while its chat opened shows its saved answer once", async () => {
  let entries = [u1];
  let live = { runId: "r", entryId: "u1", queued: [], returned: 0, rev: 3 };
  const w = createWorld({ routes: { "/api/durable/conversations": { conversations: [{ id: "7", title: "T" }] }, "/api/durable/conversations/7/entries": () => chat(entries, live) } });
  void w.shell.selectDurableConversation({ id: "7", title: "T" });
  await settle(3);
  entries = [u1, { id: "a1", role: "assistant", text: "done" }];
  live = undefined;
  w.open("/api/chat/stream")[0].json({ error: "that run is over" }, 404);
  await settle(4);
  assert.deepEqual([w.state().messages.map((m) => m.content), w.state().streaming], [["one", "done"], false]);
});

test("a broken connection doesn't end the run on the page: it is read again from its start", async () => {
  const w = openSession();
  w.shell.setState({ activeSessionId: "7", activeDurableId: "7", activeSessionPath: null });
  void w.shell.sendPrompt("one");
  const run = await runWith(w, [{ type: "text_delta", text: "a" }]);
  run.fail(new TypeError("network error"));
  await settle(3);
  assert.deepEqual([w.open("/api/chat/stream")[0].path, w.state().streaming], ["/api/chat/stream?runId=r", true]);
  await runWith(w, [{ type: "text_delta", text: "a" }, { type: "text_delta", text: "b" }]);
  assert.deepEqual([lastMessage(w).content, w.state().messages.length], ["ab", 2]);
});

test("Stop tells what comes back from the queue, and reopens a chat whose run had ended before", async () => {
  const w = openSession();
  w.shell.setState({ activeSessionId: "7", activeDurableId: "7", activeSessionPath: null });
  void w.shell.sendPrompt("one");
  await runWith(w, [{ type: "queue", queued: [{ id: "q", text: "two", prompt: "two" }], returned: 0, rev: 2 }]);
  void w.shell.stopRun();
  await settle();
  w.open("/api/chat/stop")[0].json({ ok: true, stopped: 1 });
  await settle(2);
  const [asked] = w.open("/api/chat/queue");
  assert.equal(asked.path, "/api/chat/queue?conversationId=7");
  asked.json({ queued: [], returned: 1, rev: 3 });
  await settle();
  assert.deepEqual([w.state().queued, w.state().returned], [[], 1]);
  const taken = w.shell.takeQueued();
  await settle();
  const [take] = w.open("/api/chat/queue");
  assert.deepEqual(JSON.parse(take.init.body), { conversationId: "7", take: "returned" });
  take.json({ queued: [], returned: 0, rev: 4, taken: [{ id: "q", text: "two", prompt: "two" }] });
  assert.deepEqual([(await taken).map((m) => m.text), w.state().returned], [["two"], 0]);

  void w.shell.sendPrompt("three");
  await runWith(w, []);
  void w.shell.stopRun();
  await settle();
  w.open("/api/chat/stop")[0].json({ ok: true, stopped: 0 });
  await settle(2);
  assert.equal(w.open("/api/durable/conversations/7/entries").length, 1);
});

test("a message whose answer fails was sent: it does not come back, and the message behind it follows", async () => {
  const w = openSession();
  const sent = w.shell.sendPrompt("one", { rejectOnFailure: true });
  const run = await runWith(w, [{ type: "error", error: "400 no" }, { type: "done", error: "failed" }, { type: "next", runId: "r2", message: "two" }]);
  run.end();
  await sent;
  const answers = w.state().messages.filter((m) => m.role === "assistant");
  assert.deepEqual([w.state().activeRunId, w.state().streaming, w.state().messages.length, answers[0].error], ["r2", true, 4, "400 no"]);
});

test("a message the server refuses comes back to its sender without leaving a phantom turn", async () => {
  const w = openSession();
  const refused = assert.rejects(w.shell.sendPrompt("one", { rejectOnFailure: true }), /409/);
  await settle();
  w.open("/api/chat/stream")[0].json({ error: "could not save prompt to conversation" }, 409);
  await refused;
  assert.equal(w.state().streaming, false);
  assert.deepEqual(w.state().messages, []);
  // Retrying after refusal produces a single turn, never a duplicate.
  void w.shell.sendPrompt("one", { rejectOnFailure: true });
  const run = await runWith(w, [{ type: "text_delta", text: "ok" }, { type: "done" }]);
  run.end();
  await settle(2);
  assert.deepEqual(w.state().messages.map((m) => [m.role, m.content]), [["user", "one"], ["assistant", "ok"]]);
});

test("a broken connection to a session file's run is joined again, and what it said stays when the run is over", async () => {
  const w = openSession();
  void w.shell.sendPrompt("one");
  const run = await runWith(w, [{ type: "text_delta", text: "said" }]);
  run.fail(new TypeError("network error"));
  await settle(3);
  w.open("/api/chat/stream")[0].json({ error: "that run is over" }, 404);
  await settle(3);
  assert.deepEqual([lastMessage(w).content, lastMessage(w).error, w.state().streaming], ["said", "The connection to this run was lost.", false]);
});

test("what waited behind a run this page stopped is this page's", async () => {
  const w = openSession();
  w.shell.setState({ activeSessionId: "7", activeDurableId: "7", activeSessionPath: null });
  void w.shell.sendPrompt("one");
  const item = { id: "q", text: "two", prompt: "two" };
  await runWith(w, [{ type: "queue", queued: [item], returned: 0, rev: 2 }]);
  void w.shell.stopRun();
  await settle();
  const [stop] = w.open("/api/chat/stop");
  assert.deepEqual(JSON.parse(stop.init.body), { runId: "r", take: true });
  stop.json({ ok: true, stopped: 1, taken: [item] });
  await settle(2);
  w.open("/api/chat/queue")[0].json({ queued: [], returned: 0, rev: 3 });
  await settle();
  assert.deepEqual([w.state().queued, w.state().returned], [[], 1]);
  assert.deepEqual([await w.shell.takeQueued(), w.state().returned, w.open("/api/chat/queue").length], [[item], 0, 0]);
});

test("an open chat shows what somebody else does there", async () => {
  const lines = () => w.requests.filter((r) => r.path.endsWith("/7/live"));
  const entries = [{ id: "1", role: "user", text: "mine" }];
  let live = {};
  const answers = { "/api/session/permissions": { isOwner: false, canSend: true }, "/api/preferences": {}, "/api/durable/conversations": { conversations: [{ id: "7", title: "Ours" }] },
    "/api/durable/conversations/7/entries": () => ({ entries: [...entries], live, canSend: true }) };
  const w = createWorld({ routes: answers });
  const reads = () => w.requests.filter((r) => r.path.endsWith("/7/entries")).length;
  w.shell.setState({ isOwner: false, canSend: false });
  await w.shell.selectDurableConversation("7");
  await settle(3);
  assert.equal(lines().length, 1, "one request follows the chat");
  assert.equal(w.state().canSend, true);
  let push;
  lines()[0].respond(new Response(new ReadableStream({ start(c) { push = (state) => c.enqueue(new TextEncoder().encode("event: chat\ndata: " + JSON.stringify(state) + "\n\n")); } })));
  push({ queued: [], returned: 0, rev: 0 });
  await settle(3);
  assert.equal(reads(), 1, "nothing is new");

  // Somebody else sends: their message shows, and their run is joined.
  entries.push({ id: "2", role: "user", text: "theirs", sender: { person: "p", name: "Mia" } });
  live = { runId: "r1", entryId: "2", queued: [], returned: 0, rev: 5 };
  push(live);
  await settle(5);
  assert.equal(w.state().loadingSession, false, "the chat stays in view meanwhile");
  assert.deepEqual(w.state().messages.filter((m) => m.role === "user").map((m) => [m.content, m.sender?.name]), [["mine", undefined], ["theirs", "Mia"]]);
  const follow = w.open("/api/chat/stream?runId=r1");
  assert.equal(follow.length, 1, "the run is followed");
  push({ ...live, queued: [{ id: "q", text: "next" }], rev: 6 });
  await settle(3);
  assert.equal(reads(), 2, "a run that this page shows is not loaded again");
  follow[0].respond(new Response('event: done\ndata: {"type":"done"}\n\n', { headers: { "X-Pig-Roam-Run-ID": "r1" } }));
  await settle(5);
  live = { lastRunId: "r1", queued: [], returned: 0, rev: 0 };
  push(live);
  await settle(5);
  assert.equal(reads(), 2, "nor is it when it ends");

  // One that ran between two looks at the chat is loaded.
  entries.push({ id: "3", role: "user", text: "quick", sender: { person: "p", name: "Mia" } });
  live = { ...live, lastRunId: "r2" };
  push(live);
  await settle(5);
  assert.equal(w.state().messages.at(-1).content, "quick");

  // A page out of sight does not listen, and one with no chat open may not send.
  w.document.hidden = true;
  w.shell.watchChat();
  assert.equal(lines()[0].init.signal.aborted, true);
  w.document.hidden = false;
  w.shell.watchChat();
  assert.equal(lines().length, 2);
  w.shell.setState({ activeDurableId: null, activeSessionId: null });
  assert.deepEqual([w.state().canSend, lines()[1].init.signal.aborted], [false, true]);
});

test("an invite's link says when only this computer opens it, and takes an address others reach", async () => {
  const w = createWorld();
  const parts = () => w.shell.inviteLink("/_p4/sign-in/invite/#id.secret");
  const [, link, , warning, address] = parts();
  assert.match(link.value, /^http:\/\/(localhost|127\.0\.0\.1)[^#]*\/_p4\/sign-in\/invite\/#id\.secret$/);
  assert.equal(warning.hidden, false);
  address.value = "http://studio.local:8799/";
  address.oninput();
  assert.equal(link.value, "http://studio.local:8799/_p4/sign-in/invite/#id.secret");
  assert.equal(warning.hidden, true);
  assert.equal(parts()[1].value, link.value, "the next invite remembers it");
  for (const bad of ["javascript:alert(1)", "https://me:pw@host", "https://host/?a=1"]) {
    address.value = bad;
    address.oninput();
    assert.match(link.value, /^http:\/\/(localhost|127\.0\.0\.1)/, bad);
    assert.equal(warning.hidden, false);
  }
});

test("a superseded run draining after switching to another live chat never bleeds into active state", async () => {
  const w = createWorld({
    routes: {
      "/api/durable/conversations": { conversations: [{ id: "a", title: "A" }, { id: "b", title: "B" }] },
      "/api/durable/conversations/b/entries": {
        entries: [{ id: "mb", role: "user", text: "from b" }],
        live: { runId: "rB", entryId: "mb", queued: [], returned: 0, rev: 1 },
      },
    },
  });
  w.shell.setState({ activeSessionId: "a", activeDurableId: "a" });
  void w.shell.sendPrompt("from a");
  const reqA = w.open("/api/chat/stream")[0];
  let ctrlA;
  reqA.respond(new Response(new ReadableStream({ start(c) { ctrlA = c; } }), { status: 200, headers: { "X-Pig-Roam-Run-ID": "rA" } }));
  await settle();

  // Switch to chat B which joins its own live run rB (so live !== mineA).
  await w.shell.selectDurableConversation("b");
  await settle(2);
  assert.equal(w.state().activeRunId, "rB");

  // Late frames / completion draining from superseded runA must not mutate chat B's state or messages.
  ctrlA.enqueue(encoder.encode('data: {"type":"notice","text":"bleed from a"}\n\n'));
  ctrlA.enqueue(encoder.encode('data: {"type":"todos_update","todos":[{"id":"t-a"}]}\n\n'));
  ctrlA.enqueue(encoder.encode('data: {"type":"context_usage","contextUsage":{"used":9,"window":10}}\n\n'));
  ctrlA.enqueue(encoder.encode('data: {"type":"message_end","tokens":{"input":99},"contextUsage":{"used":9,"window":10}}\n\n'));
  ctrlA.close();
  await settle(3);

  const s = w.state();
  assert.deepEqual(s.messages.map((m) => m.content), ["from b", ""]);
  assert.deepEqual([s.todos, s.contextUsage, s.sessionTokens, s.telemetry], [undefined, undefined, undefined, undefined]);
  assert.deepEqual([s.activeRunId, s.streaming], ["rB", true]);
  const runB = answerRun(w);
  runB.end();
  await settle(2);
  w.shell.setState({ activeDurableId: null, activeSessionId: null });
});

test("refreshPersonal ignores stale canSend and isOwner when the active conversation changed", async () => {
  const w = createWorld({
    routes: {
      "/api/preferences": { version: 1 },
      "/api/durable/conversations": { conversations: [{ id: "a", title: "A" }, { id: "b", title: "B" }] },
      "/api/durable/conversations/b/entries": { entries: [], canSend: true },
      "/api/fleet": {}, "/api/sessions": {}, "/api/models": {}, "/api/providers": {}, "/api/runtime": {},
      "/api/workspace/files": {}, "/api/workspace/prompt-sources": {}, "/api/workspace/diff": {},
      "/api/mcp/servers": {}, "/api/skills": {}, "/api/runs": {}, "/api/system/resources": {},
    },
  });
  w.shell.setState({ activeDurableId: "a", activeSessionId: "a", isOwner: true, canSend: true });
  const refreshing = w.shell.refreshData();
  await settle();
  const [stalePerms] = w.open("/api/session/permissions?conversationId=a");
  assert.ok(stalePerms, "expected permissions request for conversation a");

  await w.shell.selectDurableConversation("b");
  await settle(2);
  assert.equal(w.state().activeDurableId, "b");
  assert.equal(w.state().canSend, true);

  stalePerms.json({ canSend: false, isOwner: false });
  await refreshing;
  await settle(2);
  assert.equal(w.state().canSend, true);
  assert.equal(w.state().isOwner, true);
});

test("watchChat suppresses own-run reload before /live clears runId", async () => {
  let liveStreamController = null;
  const w = createWorld({
    routes: {
      "/api/durable/conversations": { conversations: [{ id: "7", title: "Seven" }] },
      "/api/durable/conversations/7/entries": { entries: [{ id: "1", role: "user", text: "init" }], canSend: true },
    },
  });
  const reads = () => w.requests.filter((r) => r.path.endsWith("/7/entries")).length;
  await w.shell.selectDurableConversation("7");
  await settle(3);
  assert.equal(reads(), 1);

  const req = w.open("/7/live")[0];
  req.respond(new Response(new ReadableStream({ start(c) { liveStreamController = c; } }), { status: 200 }));
  const push = (payload) => liveStreamController.enqueue(encoder.encode("event: chat\ndata: " + JSON.stringify(payload) + "\n\n"));

  // Own run finishes via /api/chat/stream EOF before /live clears runId: must NOT reload or wipe telemetry/tokens/todos.
  void w.shell.sendPrompt("own");
  const ownRun = answerRun(w);
  await settle();
  push({ runId: "r", queued: [], returned: 0, rev: 1 });
  ownRun.send({ type: "todos_update", todos: [{ id: "t1" }] });
  ownRun.send({ type: "context_usage", contextUsage: { used: 4, window: 10 } });
  ownRun.send({ type: "message_end", tokens: { input: 10, output: 2 }, decodeMs: 15, contextUsage: { used: 4, window: 10 } });
  ownRun.send({ type: "done" });
  ownRun.end();
  await settle(4);
  assert.equal(reads(), 1, "own run ending before /live clears runId must not reload entries");
  assert.deepEqual(w.state().todos, [{ id: "t1" }]);
  assert.deepEqual(w.state().contextUsage, { used: 4, window: 10 });
  assert.equal(w.state().sessionTokens?.input, 10);
  assert.equal(w.state().telemetry?.decodeMs, 15);

  liveStreamController.close();
  w.shell.setState({ activeDurableId: null, activeSessionId: null });
});

test("watchChat transient quiet error does not suppress 403 revocation reload, and abort cancels backoff timer and listener immediately", async () => {
  const realSetTimeout = globalThis.setTimeout;
  const realClearTimeout = globalThis.clearTimeout;
  const timers = new Map();
  let nextId = 1;
  globalThis.setTimeout = (fn, ms) => {
    const id = nextId++;
    timers.set(id, { fn: () => { timers.delete(id); fn(); }, ms });
    return id;
  };
  globalThis.clearTimeout = (id) => {
    timers.delete(id);
  };
  try {
    const w = createWorld({
      routes: {
        "/api/durable/conversations": { conversations: [{ id: "7", title: "Seven" }] },
      },
    });
    const reads = () => w.requests.filter((r) => r.path.endsWith("/7/entries")).length;
    void w.shell.selectDurableConversation("7");
    await settle(2);
    w.open("/7/entries")[0].json({ entries: [{ id: "1", role: "user", text: "init" }], canSend: true });
    await settle(3);
    assert.equal(reads(), 1);

    let ctrl;
    w.open("/7/live")[0].respond(new Response(new ReadableStream({ start(c) { ctrl = c; } }), { status: 200 }));
    ctrl.enqueue(encoder.encode('data: {"runId":"r-other","queued":[],"returned":0,"rev":1}\n\n'));
    await settle(3);
    assert.equal(reads(), 2);
    // Transient 500 on quiet /entries refresh.
    w.open("/7/entries")[0].json({ error: "transient" }, 500);
    await settle(3);

    // Stream ends and enters backoff; fire the backoff timer -> reconnect gets 403 -> must reload!
    ctrl.close();
    await settle(3);
    const backoffTimers = [...timers.values()].filter((t) => t.ms === 1000);
    assert.equal(backoffTimers.length, 1, "got timers: " + JSON.stringify([...timers.values()].map((t) => t.ms)));
    backoffTimers[0].fn();
    await settle(2);
    w.open("/7/live")[0].json({ error: "forbidden" }, 403);
    await settle(3);
    assert.equal(reads(), 3, "403 after transient quiet error still triggers access-revocation reload");
    w.open("/7/entries")[0].json({ error: "forbidden" }, 403);
    await settle(3);

    // Now test aborting during backoff: open a fresh durable chat, fail /live with 500, then switch away.
    void w.shell.selectDurableConversation("8");
    await settle(2);
    w.open("/8/entries")[0].json({ entries: [] });
    await settle(3);
    w.open("/8/live")[0].json({ error: "unavailable" }, 500);
    await settle(3);
    const beforeAbortTimers = [...timers.values()].filter((t) => t.ms >= 1000);
    assert.equal(beforeAbortTimers.length, 1);

    const listenerCountBefore = w.shell.subscribe(() => {});
    // Switch away -> aborts watchChat immediately: timer is cleared!
    w.shell.setState({ activeDurableId: null, activeSessionId: null });
    listenerCountBefore();
    const afterAbortTimers = [...timers.values()].filter((t) => t.ms >= 1000);
    assert.equal(afterAbortTimers.length, 0, "backoff timer must be cleared immediately on abort");
    assert.equal(w.requests.filter((r) => r.path.endsWith("/8/live")).length, 1);
  } finally {
    globalThis.setTimeout = realSetTimeout;
    globalThis.clearTimeout = realClearTimeout;
  }
});

test("pluginlib tears down DOM and running instance when emptied, avoids duplicate elements on retry, and blocks non-owner /chord WS", async () => {
  const prevLib = globalThis.pigRoamPluginLibrary;
  const prevWS = globalThis.WebSocket;
  const wsCalls = [];
  globalThis.WebSocket = class MockWS {
    constructor(url, protocols) { wsCalls.push({ url, protocols }); }
  };
  try {
    const w = createWorld();
    const libEvents = [];
    let startOpts = null;
    globalThis.pigRoamPluginLibrary = {
      async start(holder, opts) {
        startOpts = opts;
        libEvents.push("start:" + holder.id);
        return {
          async sync(list) { libEvents.push("sync:" + list.map((p) => p.plugin).join(",")); },
          place() { return () => {}; },
          async stop() { libEvents.push("stop"); },
        };
      },
    };

    const libFacet = (req) => { req("react"); };
    // 1. Fail first library.js script load, retry, and verify no duplicate <link> or <div id="pig-roam-plugins">.
    const origConsoleError = console.error;
    console.error = () => {};
    try {
      w.shell.loadPluginFacet("ext-a", "1", libFacet);
      await settle(2);
      const firstScript = w.document.head.querySelectorAll("script").find((s) => s.src === "/_p4/plugin-library/library.js");
      assert.ok(firstScript);
      firstScript.onerror();
      await settle(3);
      assert.equal(w.document.head.querySelectorAll("link").filter((l) => l.href === "/_p4/plugin-library/style.css").length, 1);

      w.shell.loadPluginFacet("ext-a", "2", libFacet);
      await settle(2);
      assert.equal(w.document.head.querySelectorAll("link").filter((l) => l.href === "/_p4/plugin-library/style.css").length, 1);
      const retryScript = w.document.head.querySelectorAll("script").find((s) => s.src === "/_p4/plugin-library/library.js");
      retryScript.onload();
      await settle(4);
    } finally {
      console.error = origConsoleError;
    }

    assert.equal(w.document.body.querySelectorAll("#pig-roam-plugins").length, 1);
    assert.equal(libEvents[0], "start:pig-roam-plugins");
    assert.ok(libEvents.slice(1).every((e) => e === "sync:ext-a"));

    // 2. Non-owner must never open a /chord WebSocket or return true from signedIn().
    w.shell.setState({ isOwner: false });
    const sock = startOpts.connect();
    assert.equal(wsCalls.length, 0);
    assert.equal(sock.readyState, 3);
    assert.equal(await startOpts.signedIn(), false);

    // Also when isOwner is undefined, X-Pig-Roam-Access: shared makes signedIn() return false.
    w.shell.setState({ isOwner: undefined });
    const signedInCheck = startOpts.signedIn();
    await settle();
    w.open("/_pig-roam/signed-in")[0].json({}, 200, { "X-Pig-Roam-Access": "shared" });
    assert.equal(await signedInCheck, false);

    // 3. Removing last library plugin tears down running.stop(), <link>, and <div id="pig-roam-plugins">.
    const syncCountBeforeStop = libEvents.length;
    await w.shell.syncWebScripts({ plugins: [] });
    await settle(4);
    assert.deepEqual(libEvents.slice(syncCountBeforeStop), ["stop"]);
    assert.equal(w.document.head.querySelectorAll("link").filter((l) => l.href === "/_p4/plugin-library/style.css").length, 0);
    assert.equal(w.document.getElementById("pig-roam-plugins"), null);
  } finally {
    globalThis.pigRoamPluginLibrary = prevLib;
    globalThis.WebSocket = prevWS;
  }
});
