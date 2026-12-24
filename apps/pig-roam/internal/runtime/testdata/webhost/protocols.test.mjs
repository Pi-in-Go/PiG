// SPDX-License-Identifier: MIT
// Explicit-state model checks of the shipped browser host. Every sequence of the listed events up to the bound runs
// against the real shell in a fresh page, breadth first, and the invariants are checked after each event.
import assert from "node:assert/strict";
import test from "node:test";
import { createWorld, explore, layoutFacet, load, settle } from "./harness.mjs";

const RENDER = "render"; // the scheduled render runs; until then events pile up between two renders

async function check(name, run, depth, least) {
  const started = performance.now();
  const { states, sequences } = await explore(run, depth);
  console.log(`${name}: exhaustive up to ${depth} events, ${states} states, ${sequences} sequences, ${Math.round(performance.now() - started)} ms`);
  assert.ok(states >= least, `${name}: only ${states} states explored`);
}

// Counts what each loaded instance of a plugin mounted, cleaned and disposed.
function tracked() {
  const instances = [];
  const mounts = [];
  const facet = (name, digest, extra) => (host) => {
    const me = { name, digest, disposed: 0, returned: 0, host };
    instances.push(me);
    const view = (id, slot) => ({
      id, slot, title: id,
      render(el) {
        assert.equal(me.disposed, 0, `${name}@${digest} rendered ${id} after it was disposed`);
        const mount = { me, id, el, cleaned: 0 };
        mounts.push(mount);
        return () => { mount.cleaned++; };
      },
    });
    extra(host, view, me);
    host.onDispose(() => { me.disposed++; });
    return () => { me.returned++; };
  };
  const live = () => instances.filter((i) => i.disposed === 0);
  const mounted = () => mounts.filter((m) => m.cleaned === 0);
  const checkCleanups = (settled) => {
    for (const i of instances) {
      assert.ok(i.disposed <= 1 && i.returned === i.disposed, "a plugin's cleanups run exactly once, together");
    }
    for (const m of mounts) {
      assert.ok(m.cleaned <= 1, `${m.id} cleaned ${m.cleaned} times`);
      if (settled) assert.equal(m.cleaned === 0, m.el.isConnected, `${m.me.name}@${m.me.digest} ${m.id} is cleaned exactly when it leaves the page`);
      if (settled && m.cleaned === 0) assert.equal(m.me.disposed, 0, `${m.id} of a disposed plugin is still shown`);
    }
  };
  return { facet, instances, live, mounted, checkCleanups };
}

test("plugins: load, reload, late registration, replacement, removal and routes in every order", async () => {
  await check("plugin lifecycle", async (path) => {
    const w = createWorld({ url: "http://localhost/?route=sessions" });
    const t = tracked();
    load(w, "layout", "1", layoutFacet);
    await settle();
    const extra = (host, view, me) => {
      me.undo = host.registerView(view("chat", "transcript"));
      me.chat = "first";
      host.registerView(view("panel", "inspector"));
      host.registerTheme({ "--from": me.name });
      host.registerToolCard({ id: "card", match: () => true, render() {} });
    };
    const wanted = new Map([["layout", "1"]]);
    const sync = () => {
      void w.shell.syncWebScripts({ plugins: [...wanted].map(([name, digest]) => ({ name, digest, url: "/" + name + digest })) });
      for (const tag of w.document.head.querySelectorAll("script")) {
        const name = tag.src.slice(1, -1);
        const digest = tag.src.slice(-1);
        load(w, name, digest, t.facet(name, digest, extra));
        tag.onload();
      }
    };
    let settled = true;
    for (const event of path) {
      settled = event === RENDER;
      const [verb, name, digest] = event.split(" ");
      if (verb === "load") { wanted.set(name, digest); sync(); }
      if (verb === "drop") { wanted.delete(name); sync(); }
      if (verb === "late") t.instances.at(-1)?.host.registerPaletteAction({ id: "late", label: "", category: "", run() {} });
      // The newest instance registers its view again, or takes back its first registration.
      const newest = t.instances.at(-1);
      if (verb === "again" && newest) {
        newest.host.registerView({ id: "chat", slot: "transcript", title: "second", render() {} });
        if (!newest.disposed) newest.chat = "second";
      }
      if (verb === "undo" && newest) { newest.undo(); if (newest.chat === "first") newest.chat = undefined; }
      if (verb === "route") w.shell.setRoute(name);
      if (event === RENDER) await settle();
      t.checkCleanups(settled);
      const live = t.live().map((i) => i.name + "@" + i.digest).sort();
      assert.deepEqual(w.state().loadedPlugins.filter((n) => n !== "layout"), t.live().map((i) => i.name).sort(), "loaded plugins");
      const owners = new Set(t.live().map((i) => i.name));
      for (const r of [...w.shell.getViews(), ...w.shell.getPaletteActions()]) {
        assert.ok(owners.has(r.pluginName) || r.pluginName === "layout", `${r.id} outlived ${r.pluginName}`);
      }
      assert.deepEqual(w.shell.getViews("transcript").map((v) => [v.pluginName, v.title === "second" ? "second" : "first"]).sort(),
        t.live().filter((i) => i.chat).map((i) => [i.name, i.chat]).sort(), "the views registered last");
      assert.equal(Boolean(w.shell.getToolCard("x")), live.length > 0, "tool cards");
      assert.equal(w.document.adoptedStyleSheets.length - 1, live.length, "one theme per live plugin, beside the host geometry");
    }
    const key = JSON.stringify([
      settled, w.state().activeRoute, t.live().map((i) => [i.name, i.digest]).sort(), t.live().at(-1)?.name,
      t.instances.at(-1)?.disposed, w.shell.getPaletteActions().map((a) => a.pluginName),
      t.live().map((i) => i.chat),
      t.mounted().map((m) => [m.me.name, m.me.digest, m.id, m.me.disposed]).sort(),
    ]);
    return { key, next: ["load a 1", "load a 2", "load b 1", "drop a", "drop b", "late", "again", "undo", "route home", "route sessions", RENDER] };
  }, 5, 200);
});

test("script sets: overlapping sets and scripts arriving in every order", async () => {
  const sets = {
    both: [["a", "1"], ["b", "1"]],
    newer: [["a", "2"], ["b", "1"]],
    only: [["a", "1"]],
    none: [],
  };
  await check("script sync", async (path) => {
    const w = createWorld({ mount: false });
    const events = [];
    let wanted = null;
    const tags = () => w.document.head.querySelectorAll("script");
    const links = () => w.document.head.querySelectorAll("[data-pig-roam-plugin-css]");
    const loadedNow = () => events.reduce((m, [op, n, d]) => { if (op === "+") m.set(n, d); else m.delete(n); return m; }, new Map());
    const invariants = () => {
      const srcs = tags().map((s) => s.src);
      assert.equal(new Set(srcs).size, srcs.length, "a script is asked for once at a time");
      for (const [name] of loadedNow()) assert.ok(wanted.some(([n]) => n === name), `${name} is loaded but not wanted`);
      for (const l of links()) assert.ok(wanted.some(([n]) => n === l.dataset.pigRoamPluginCss), "a stylesheet outlived its plugin");
    };
    const arrive = async (tag) => {
      const [, name, digest] = tag.src.match(/^\/(.+)\.(.+)$/);
      load(w, name, digest, ({ onDispose }) => { events.push(["+", name, digest]); onDispose(() => events.push(["-", name])); });
      const last = events.at(-1);
      if (last?.[0] === "+" && last[1] === name && last[2] === digest) {
        assert.ok(wanted.some(([n, d]) => n === name && d === digest), `${name}@${digest} arrived late and was loaded`);
      }
      tag.onload();
      await settle();
    };
    const take = async (event) => {
      if (event.startsWith("script ")) return arrive(tags().find((s) => s.src === event.slice(7)));
      if (event === "script-fails") { tags()[0].onerror(); return settle(); }
      if (event === "css") { links().at(-1).dispatchEvent({ type: "load", bubbles: false }); return settle(); }
      wanted = sets[event];
      void w.shell.syncWebScripts({ plugins: wanted.map(([name, digest]) => ({ name, digest, url: `/${name}.${digest}`, css: `/${name}.${digest}.css` })) });
      await settle();
    };
    const error = console.error;
    console.error = () => {};
    try {
      for (const event of path) { await take(event); invariants(); }
    } finally { console.error = error; }
    const next = [...Object.keys(sets), ...tags().map((s) => "script " + s.src), ...(tags().length ? ["script-fails"] : []), ...(links().length ? ["css"] : [])];
    const key = JSON.stringify([wanted, tags().map((s) => s.src), links().map((l) => l.href), [...loadedNow()].sort(), path.at(-1) === "script-fails"]);
    // Everything still on its way arrives, then the runtime check asks for the same set once more: the page shows it.
    if (wanted) {
      const wantedKey = Object.keys(sets).find((k) => sets[k] === wanted);
      for (let round = 0; round < 2; round++) {
        while (tags().length) await arrive(tags()[0]);
        for (const l of links()) l.dispatchEvent({ type: "load", bubbles: false });
        await take(wantedKey);
      }
      invariants();
      assert.deepEqual([...loadedNow()].sort(), wanted, "the newest set is what ends up loaded");
      assert.deepEqual(links().map((l) => l.href).sort(), wanted.map(([n, d]) => `/${n}.${d}.css`), "one stylesheet per plugin");
    }
    return { key, next };
  }, 6, 200);
});

test("skins: activation, reload, removal, theme and routes in every order", async () => {
  const slotViews = (id, view, slots) => Object.fromEntries(slots.map((s) => [s, view(id + "-" + s, s).render]));
  await check("skin switching", async (path) => {
    const w = createWorld({ url: "http://localhost/?route=sessions" });
    const t = tracked();
    load(w, "layout", "1", layoutFacet);
    load(w, "chrome", "1", t.facet("chrome", "1", ({ registerView }, view) => {
      const v = view("chrome", "chrome");
      registerView({ ...v, render(el, ctx) { ctx.shell.renderBrandMark(el); return v.render(el); } });
      registerView(view("chat", "transcript"));
    }));
    await settle();
    let jumps = 0;
    const skins = {
      // Leaves the mark out of its chrome; adds a page of its own.
      bare: (host, view) => host.registerSkin({
        id: "bare", label: "Bare", css: "bare", tokens: { dark: { "--bg": "dark" }, light: { "--bg": "light" } },
        slots: slotViews("bare", view, ["chrome", "transcript"]),
        routes: [{ id: "extra", label: "Extra", render: view("extra", "main").render }],
      }),
      // Activates the other skin while it renders.
      jump: (host, view) => host.registerSkin({
        id: "jump", label: "Jump", css: "jump",
        slots: { chrome(el, ctx) {
          ctx.shell.renderBrandMark(el);
          if (jumps++ === 0) ctx.shell.setActiveSkin("bare");
          return view("jump-chrome", "chrome").render(el);
        } },
      }),
    };
    let settled = true;
    let digest = 0;
    for (const event of path) {
      settled = event === RENDER;
      const [verb, name] = event.split(" ");
      if (verb === "skin") w.shell.setActiveSkin(name === "none" ? null : name);
      if (verb === "load") { digest++; load(w, name, String(digest), t.facet(name, String(digest), skins[name])); }
      if (verb === "break") { digest++; load(w, name, String(digest), t.facet(name, String(digest), () => {})); }
      if (verb === "theme") w.shell.setState({ theme: w.state().theme === "dark" ? "light" : "dark" });
      if (verb === "route") w.shell.setRoute(name);
      if (event === RENDER) await settle();
      const { activeSkin, activeRoute, theme } = w.state();
      const sheets = w.document.adoptedStyleSheets.filter((s) => s.text);
      assert.deepEqual(sheets.map((s) => s.text), activeSkin ? [activeSkin] : [], "exactly the active skin's sheet");
      if (activeSkin === "bare") assert.equal(sheets[0].cssRules[0].style.getPropertyValue("--bg"), theme, "the theme's tokens");
      assert.equal(w.document.documentElement.getAttribute("data-skin"), activeSkin);
      assert.equal(w.shell.getActiveSkin()?.id ?? null, activeSkin);
      if (activeRoute === "extra") assert.equal(activeSkin, "bare", "a skin's page goes with the skin");
      t.checkCleanups(settled);
      if (settled) {
        assert.equal(w.root.querySelectorAll('[data-pig-roam-brand="1"]').length, 1, "one PiG mark");
        const foreign = t.mounted().filter((m) => m.me.name !== "chrome" && m.me.name !== activeSkin);
        assert.deepEqual(foreign.map((m) => m.id), [], "views of a skin that is not active");
      }
    }
    const s = w.state();
    const key = JSON.stringify([
      settled, s.activeSkin, s.activeRoute, s.theme, localStorage.getItem("pig-roam.skin"), Math.min(jumps, 1),
      w.shell.listSkins().map((k) => k.id), t.live().map((i) => i.name).sort(),
      t.mounted().map((m) => [m.me.name, m.id, m.me.disposed]).sort(),
    ]);
    const next = ["skin bare", "skin jump", "skin none", "load bare", "load jump", "break bare", "theme", "route sessions", "route home", RENDER];
    if (s.activeSkin === "bare") next.push("route extra");
    return { key, next };
  }, 6, 300);
});

test("sessions: opening, leaving, deleting and answers in every order", async () => {
  await check("session opening", async (path) => {
    const w = createWorld({ mount: false, routes: { "/api/durable/conversations": { conversations: [] } } });
    w.window.addEventListener("pig-roam:session-loaded", (ev) => {
      assert.equal(ev.detail.session.id, w.state().activeSessionId, "only the open session is announced as loaded");
    });
    const open = () => w.open("/entries").concat(w.open("/api/sessions/messages"));
    const idOf = (r) => r.path.match(/conversations\/(\w+)|path=(\w+)/).slice(1).find(Boolean);
    const answer = async (r) => {
      const id = idOf(r);
      r.json({ entries: [{ id: "m" + id, text: id }], messages: [{ id: "m" + id, text: id }] });
      await settle();
    };
    const invariants = () => {
      const s = w.state();
      if (!s.loadingSession && s.activeSessionId) assert.deepEqual(s.messages.map((m) => m.content), [s.activeSessionId], "the messages shown are the open session's");
      if (s.activeDurableId) assert.equal(s.activeDurableId, s.activeSessionId);
    };
    const take = async (event) => {
      const [verb, arg] = event.split(" ");
      if (verb === "durable") void w.shell.selectDurableConversation({ id: arg, title: arg });
      if (verb === "native") void w.shell.selectSession({ id: arg, title: arg, harness: "pig", path: arg });
      if (verb === "blank") w.shell.setState({ activeSessionId: null, activeDurableId: null, messages: [] });
      if (verb === "answer") await answer(open()[Number(arg)]);
      await settle();
    };
    for (const event of path) { await take(event); invariants(); }
    const s = w.state();
    const key = JSON.stringify([s.activeSessionId, s.activeDurableId, s.loadingSession, s.messages.map((m) => m.content), open().map(idOf)]);
    const next = ["durable a", "durable b", "native c", "blank", ...open().map((_, i) => "answer " + i)];
    while (open().length) await answer(open()[0]);
    invariants();
    assert.ok(!w.state().loadingSession, "loading ends");
    return { key, next };
  }, 6, 200);
});

test("runs: sending, stopping, ending and late stop answers in every order", async () => {
  await check("prompt runs", async (path) => {
    const w = createWorld({ mount: false });
    w.shell.setState({ activeSessionId: "s", activeSessionPath: "/s.jsonl" });
    const live = [];
    for (const event of path) {
      if (event === "send") {
        void w.shell.sendPrompt("p");
        const request = w.open("/api/chat/stream")[0];
        if (request) {
          let out;
          const run = { over: false };
          const response = new Response(new ReadableStream({ start(c) { out = c; } }), { status: 200, headers: { "X-Pig-Roam-Run-ID": "r" + live.length } });
          request.init.signal.addEventListener("abort", () => { if (!run.over) { run.over = true; out.error(Object.assign(new Error("aborted"), { name: "AbortError" })); } });
          run.end = () => { run.over = true; out.close(); };
          live.push(run);
          request.respond(response);
        }
      }
      if (event === "stop") void w.shell.stopRun();
      if (event === "end") live.at(-1).end();
      if (event === "stop-answer") w.open("/api/chat/stop")[0].json({});
      await settle(2);
      const s = w.state();
      const running = live.filter((r) => !r.over);
      assert.ok(running.length <= 1, "one run at a time");
      assert.equal(s.streaming, running.length === 1, "streaming exactly while a run is");
      assert.equal(s.activeRunId, running.length ? "r" + live.indexOf(running[0]) : null);
      assert.equal(s.messages.filter((m) => m.streaming).length, running.length);
    }
    const running = live.length > 0 && !live.at(-1).over;
    const stops = w.open("/api/chat/stop").length;
    // A stop answer outlives its run, so which run asked for it is part of the state.
    const key = JSON.stringify([running, live.length, stops, path.filter((e) => e !== "stop-answer")]);
    return { key, next: ["send", "stop", ...(running ? ["end"] : []), ...(stops ? ["stop-answer"] : [])] };
  }, 5, 40);
});
