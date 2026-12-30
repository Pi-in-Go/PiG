// SPDX-License-Identifier: MIT
// The files tree, the pickers and the prompt forms while answers come late, a page of a folder fails, uploads report
// their progress and the workspace changes; then every order of folder answers, expansions and refreshes up to a bound.

import { beforeEach, describe, expect, mock, test } from "bun:test";
import { createRequestLog, explore, instrumentDom, serialize, settle } from "../coding/test_support.mjs";
import { createMockShell, createTestDOM } from "../dom_test_helper.mjs";

mock.module("@pig-roam/app/v1/web", () => ({ defineFacet: (setup) => ({ setup }) }));

const { createFoldersManager, renderFilesPane, renderFilesRows, renderPicker } = await import("./files_browser.ts");
const { renderInstructionsSettings, renderSkillsSettings } = await import("./prompt_forms.ts");
const { createUploadsManager } = await import("./upload_card.ts");
const facet = (await import("./web.ts")).default;

const dir = (path) => ({ name: path.split("/").pop(), path, kind: "directory", size: 0 });
const plain = (path) => ({ name: path.split("/").pop(), path, kind: "file", size: 1 });

/** A files client whose folder answers come when the test says. */
function lateFiles(extra = {}) {
  const log = createRequestLog();
  return {
    log,
    of: (path) => {
      const found = log.pending.find((p) => p.path === path);
      if (!found) throw new Error(`no request for ${path}; pending: ${log.pending.map((p) => p.path)}`);
      return found;
    },
    files: {
      home: () => log.ask({ path: "~home" }),
      info: (path) => log.ask({ path: `info ${path}` }),
      entries: (path, after, signal) => log.ask({ path, after, signal }),
      ...extra,
    },
  };
}

let host;
let dom;
beforeEach(() => {
  dom = instrumentDom(createTestDOM());
  host = document.createElement("div");
  document.body.appendChild(host);
});

describe("the files tree", () => {
  const open = async (late, entries, next) => {
    const dispose = renderFilesPane(host, { held: { kind: "ready", files: late.files }, path: "/r" });
    late.of("/r").resolve({ entries, next });
    await settle();
    return dispose;
  };
  const one = (selector) => host.querySelector(selector);

  test("opens 5,000 entries page by page, building each row once", async () => {
    const all = Array.from({ length: 5000 }, (_, i) => (i < 50 ? dir(`/r/d${i}`) : plain(`/r/f${i}`)));
    const late = lateFiles();
    const page = (at) => [all.slice(at, at + 200), at + 200 < all.length ? { name: String(at + 200), folder: false } : undefined];
    dom.reset();
    const dispose = await open(late, ...page(0));
    const first = dom.created();
    for (let at = 200; at < all.length; at += 200) {
      one('[data-files-more="/r"]').click();
      const [entries, next] = page(at);
      late.of("/r").resolve({ entries, next });
      await settle();
    }
    const opened = dom.created();
    expect(host.querySelectorAll("[data-files-entry]").length).toBe(5000);
    dom.reset();
    one('[data-files-toggle="/r/d1"]').click();
    late.of("/r/d1").resolve({ entries: [plain("/r/d1/x")] });
    await settle();
    const expanded = dom.created();
    dom.reset();
    one('[data-files-toggle="/r/d1"]').click();
    const collapsed = dom.created();
    console.log(
      `files tree, nodes created: first page ${first}, all 5,000 entries over 25 pages ${opened}, expand ${expanded}, collapse ${collapsed}`,
    );
    expect(opened).toBeLessThan(5000 * 8);
    expect(expanded).toBeLessThan(30);
    expect(collapsed).toBeLessThan(5);
    dispose();
  });

  test("an expand keeps the focus on the folder and an open menu elsewhere", async () => {
    const late = lateFiles();
    const dispose = await open(late, [dir("/r/a"), dir("/r/b")]);
    one('[data-files-folder-menu="/r/b"]').click();
    const menuItem = one('[data-files-upload-here="/r/b"]');
    const toggle = one('[data-files-toggle="/r/a"]');
    toggle.focus();
    toggle.click();
    late.of("/r/a").resolve({ entries: [plain("/r/a/x")] });
    await settle();
    expect(one('[data-files-toggle="/r/a"]') === toggle).toBe(true);
    expect(document.activeElement === toggle).toBe(true);
    expect(toggle.getAttribute("aria-expanded")).toBe("true");
    expect(one('[data-files-upload-here="/r/b"]') === menuItem).toBe(true);
    expect(menuItem.parentNode.hidden).toBe(false);
    dispose();
  });

  test("a folder read again keeps its rows on the page until the answer", async () => {
    const late = lateFiles();
    const dispose = await open(late, [plain("/r/x")]);
    const row = one('[data-files-entry="x"]');
    one('[data-files-refresh="/r"]').click();
    expect(one('[data-files-entry="x"]') === row).toBe(true);
    late.of("/r").resolve({ entries: [plain("/r/w"), plain("/r/x")] });
    await settle();
    expect(one('[data-files-entry="x"]') === row).toBe(true);
    expect(one('[data-files-entry="w"]')).not.toBeNull();
    dispose();
  });

  test("a further page that fails leaves the pages before it, and is asked again", async () => {
    const late = lateFiles();
    const dispose = await open(late, [plain("/r/x")], { name: "x", folder: false });
    one('[data-files-more="/r"]').click();
    late.of("/r").reject(new Error("lost"));
    await settle();
    expect(one('[data-files-entry="x"]')).not.toBeNull();
    expect(host.textContent).toContain("lost");
    one('[data-files-more="/r"]').click();
    expect(late.of("/r").after).toEqual({ name: "x", folder: false });
    late.of("/r").resolve({ entries: [plain("/r/y")] });
    await settle();
    expect(one('[data-files-entry="y"]')).not.toBeNull();
    expect(host.textContent).not.toContain("lost");
    dispose();
  });

  test("upload progress moves the meter on the card there is, and its Cancel stays pressable", async () => {
    let report;
    const late = lateFiles({ upload: (_f, _to, onProgress) => new Promise(() => { report = onProgress; }) });
    const dispose = await open(late, [plain("/r/x")]);
    const drop = new Event("drop");
    drop.dataTransfer = { files: [{ name: "up.bin", size: 100 }] };
    one("[data-files-drop]").dispatchEvent(drop);
    const cancel = one("[data-files-cancel]");
    dom.reset();
    for (let sent = 1; sent <= 50; sent += 1) report(sent);
    console.log(`files tree, 50 progress reports: ${dom.created()} nodes created`);
    expect(dom.created()).toBe(0);
    expect(one("[data-files-cancel]") === cancel).toBe(true);
    expect(one("progress").value).toBe(50);
    expect(one('[data-files-upload-row="up.bin"]').textContent).toContain("50 B of 100 B");
    dispose();
  });

  test("only the folder under the dragged files is marked", async () => {
    const late = lateFiles();
    const dispose = await open(late, [dir("/r/a"), dir("/r/b")]);
    const over = (name) => {
      const ev = new Event("dragover");
      ev.dataTransfer = { types: ["Files"], files: [] };
      one(`[data-files-entry="${name}"]`).dispatchEvent(ev);
    };
    over("a");
    over("b");
    expect(host.querySelectorAll(".pfp-tree-folder").filter((r) => r.hasAttribute("data-files-drop-over")).map((r) => r.getAttribute("data-files-entry"))).toEqual(["b"]);
    dispose();
  });

  test("a link's target that answers after another file was opened doesn't open", async () => {
    const late = lateFiles();
    const opened = [];
    const dispose = renderFilesPane(host, {
      held: { kind: "ready", files: late.files },
      path: "/r",
      onOpenFile: (p) => opened.push(p),
    });
    late.of("/r").resolve({ entries: [{ ...plain("/r/link"), kind: "symlink" }, plain("/r/x")] });
    await settle();
    one('[data-files-entry="link"]').click();
    one('[data-files-entry="x"]').click();
    late.of("info /r/link").resolve(plain("/r/target"));
    await settle();
    expect(opened).toEqual(["/r/x"]);
    dispose();
  });

  test("a pane closed before the home folder is known asks nothing more", async () => {
    const late = lateFiles();
    renderFilesPane(host, { held: { kind: "ready", files: late.files } })();
    const picker = renderPicker(host, { held: { kind: "ready", files: late.files }, pick: "folder", onPick() {} });
    picker();
    for (const ask of [...late.log.pending]) ask.resolve("/home");
    await settle();
    expect(late.log.pending.map((p) => p.path)).toEqual([]);
  });

  test("a closed pane cancels the folders it was reading", async () => {
    const late = lateFiles();
    const dispose = await open(late, [dir("/r/a")]);
    one('[data-files-toggle="/r/a"]').click();
    const ask = late.of("/r/a");
    dispose();
    expect(ask.signal?.aborted).toBe(true);
  });

  test("a folder's rows on a phone stay as they are while an upload reports", async () => {
    let report;
    const late = lateFiles({ upload: (_f, _to, onProgress) => new Promise(() => { report = onProgress; }) });
    const uploads = createUploadsManager(late.files);
    const dispose = renderFilesRows(host, {
      folder: "/r",
      folders: createFoldersManager(late.files),
      uploads,
      onOpen() {},
      onUpload() {},
    });
    late.of("/r").resolve({ entries: Array.from({ length: 200 }, (_, i) => plain(`/r/f${i}`)) });
    await settle();
    uploads.start([{ name: "up.bin", size: 100 }], "/r");
    dom.reset();
    for (let sent = 1; sent <= 10; sent += 1) report(sent);
    expect(dom.created()).toBe(0);
    dispose();
  });
});

describe("the folder and file picker", () => {
  test("filters without building the rows it has, and keeps the filter field when the home folder is known", async () => {
    const late = lateFiles();
    const dispose = renderPicker(host, { held: { kind: "ready", files: late.files }, pick: "file", start: "/r", onPick() {} });
    late.of("/r").resolve({ entries: Array.from({ length: 200 }, (_, i) => plain(`/r/f${i}`)) });
    await settle();
    const input = host.querySelector("[data-files-filter]");
    input.focus();
    late.of("~home").resolve("/home");
    await settle();
    expect(host.querySelector("[data-files-filter]") === input).toBe(true);
    dom.reset();
    input.value = "f1";
    input.dispatchEvent(new Event("input"));
    expect(host.querySelectorAll("[data-files-entry]").length).toBe(111);
    expect(dom.created()).toBeLessThan(5);
    dispose();
  });
});

describe("the prompt forms", () => {
  const type = (text) => {
    const area = host.querySelector("[data-instructions-editor]");
    area.value = text;
    area.dispatchEvent(new Event("input"));
    return area;
  };
  const instructions = (log) =>
    renderInstructionsSettings(host, { text: "", debounceMs: 5, onSave: (text) => log.ask({ text }) });

  test("leaving the instructions while they are being saved doesn't save them twice", async () => {
    const log = createRequestLog();
    const dispose = instructions(log);
    const area = type("one");
    area.dispatchEvent(new Event("blur"));
    area.dispatchEvent(new Event("blur"));
    expect(log.pending.map((p) => p.text)).toEqual(["one"]);
    log.pending[0].resolve();
    await settle();
    expect(log.pending).toEqual([]);
    dispose();
  });

  test("text typed while a save is out is saved after it, also when it is the text from before", async () => {
    const log = createRequestLog();
    const dispose = instructions(log);
    type("one").dispatchEvent(new Event("blur"));
    type("").dispatchEvent(new Event("blur"));
    expect(log.pending.length).toBe(1);
    log.pending[0].resolve();
    await settle();
    expect(log.pending.map((p) => p.text)).toEqual([""]);
    log.pending[0].resolve();
    await settle();
    expect(log.pending).toEqual([]);
    dispose();
  });

  test("the instructions' line shows what was saved", async () => {
    const log = createRequestLog();
    const dispose = instructions(log);
    type("be brief").dispatchEvent(new Event("blur"));
    log.pending[0].resolve();
    await settle();
    expect(host.querySelector("[data-instructions-text]").textContent).toBe("be brief");
    dispose();
  });

  const turn = (name, on) => {
    const box = host.querySelector(`[data-skills-switch="${name}"]`).querySelector("input");
    box.focus();
    box.checked = on;
    box.dispatchEvent(new Event("change"));
  };
  const box = (name) => host.querySelector(`[data-skills-switch="${name}"]`).querySelector("input");

  test("two switches turned quickly are saved in order, the last state last", async () => {
    const log = createRequestLog();
    renderSkillsSettings(host, { onSave: (next) => log.ask({ next }) });
    turn("user", false);
    turn("project", false);
    expect(log.pending.map((p) => p.next)).toEqual([{ user: false, project: true }]);
    log.pending[0].resolve();
    await settle();
    expect(log.pending.map((p) => p.next)).toEqual([{ user: false, project: false }]);
    log.pending[0].resolve();
    await settle();
    expect(log.pending).toEqual([]);
  });

  test("a switch whose save failed goes back, says why, and keeps the focus", async () => {
    const log = createRequestLog();
    renderSkillsSettings(host, { onSave: (next) => log.ask({ next }) });
    turn("user", false);
    log.pending[0].reject(new Error("read only"));
    await settle();
    expect(box("user").checked).toBe(true);
    expect(host.querySelector('[role="alert"]').textContent).toBe("read only");
    expect(document.activeElement === box("user")).toBe(true);
  });
});

describe("the prompt settings pane", () => {
  function start(views = new Map()) {
    const log = createRequestLog();
    let state = { cwd: "/w/a", instructions: "" };
    const subs = new Set();
    const shell = createMockShell({
      getState: () => state,
      setState(next) {
        state = { ...state, ...next };
        for (const fn of [...subs]) fn(state);
      },
      subscribe(fn) {
        subs.add(fn);
        return () => subs.delete(fn);
      },
      apiFetch: (path, opts) => log.ask({ path, method: opts?.method || "GET", body: opts?.body ? JSON.parse(opts.body) : null }),
    });
    const ignore = () => () => {};
    facet.setup({
      shell,
      registerView: (spec) => {
        views.set(spec.id, spec);
        return () => {};
      },
      registerCodingInspectorTab: ignore,
      registerComposerExt: ignore,
      registerPaletteAction: ignore,
      onDispose() {},
    });
    return { shell, log, views, subs };
  }
  const answer = async (log, cwd, settings) => {
    for (const ask of [...log.pending]) {
      if (ask.method !== "GET" || !ask.path.includes(encodeURIComponent(cwd))) continue;
      if (ask.path.includes("/settings")) settings instanceof Error ? ask.reject(settings) : ask.resolve(settings);
      else ask.resolve({ agentsFiles: [], skills: [], templates: [] });
    }
    await settle();
  };
  const boxes = () => host.querySelectorAll("input");

  test("no switch can be turned before the settings are known, nor when they couldn't be read", async () => {
    const { shell, log, views } = start();
    const dispose = views.get("prompt-settings").render(host, { shell });
    expect(boxes().every((b) => b.disabled)).toBe(true);
    await answer(log, "/w/a", new Error("settings unreadable"));
    expect(boxes().every((b) => b.disabled)).toBe(true);
    expect(host.textContent).toContain("settings unreadable");
    host.querySelector("[data-prompt-settings-retry]").click();
    await answer(log, "/w/a", { skills: { user: false } });
    expect(boxes().every((b) => !b.disabled)).toBe(true);
    dispose();
  });

  test("instructions typed for a workspace are saved to it after another one was chosen", async () => {
    const { shell, log, views, subs } = start();
    const dispose = views.get("prompt-settings").render(host, { shell });
    await answer(log, "/w/a", { instructions: "" });
    const area = host.querySelector("[data-instructions-editor]");
    area.value = "for a";
    area.dispatchEvent(new Event("input"));
    shell.setState({ cwd: "/w/b" });
    await settle();
    const put = log.pending.find((p) => p.method === "PUT");
    expect(put.body).toEqual({ cwd: "/w/a", instructions: "for a" });
    expect(log.pending.some((p) => p.method === "GET" && p.path.includes(encodeURIComponent("/w/b")))).toBe(true);
    put.resolve({ instructions: "for a" });
    await settle();
    expect(shell.getState().instructions).toBe("");
    dispose();
    expect(subs.size).toBe(0);
  });

  test("the files pane shows the workspace chosen", async () => {
    const { shell, log, views } = start();
    const dispose = views.get("files-pane").render(host, { shell });
    log.pending[0].resolve({ entries: [plain("only-in-a")] });
    log.pending.find((p) => p.path.startsWith("/api/files/top")).resolve({ folder: "/w/a", top: "/w/a", home: "/h" });
    await settle();
    expect(host.textContent).toContain("only-in-a");
    shell.setState({ cwd: "/w/b" });
    expect(host.textContent).not.toContain("only-in-a");
    expect(log.pending[0].path).toContain(encodeURIComponent("/w/b"));
    dispose();
  });
});

describe("files tree, every order of answers", () => {
  test("each folder shows the rows of its newest answer, once, and never waits for nothing", async () => {
    // Two folders, one inside the other; /r and /r/a have a second page. The disk changes at each `write`.
    const make = async () => {
      const probe = instrumentDom(createTestDOM());
      const page = document.createElement("div");
      document.body.appendChild(page);
      const late = lateFiles();
      const world = { late, page, probe, disk: 0, asked: new Map(), done: new Map(), first: new Map() };
      world.dispose = renderFilesPane(page, { held: { kind: "ready", files: late.files }, path: "/r" });
      return world;
    };
    const listing = (path, disk, after) => {
      const stamp = plain(`${path}/v${disk}`);
      if (path === "/r") return after ? { entries: [plain("/r/z")] } : { entries: [dir("/r/a"), stamp], next: { name: "z", folder: false } };
      if (path === "/r/a") return after ? { entries: [plain("/r/a/z")] } : { entries: [dir("/r/a/b"), stamp], next: { name: "z", folder: false } };
      return { entries: [stamp] };
    };
    const stamp = (world) => {
      for (const ask of world.late.log.pending) {
        if (ask.disk === undefined && !ask.after) world.first.set(ask.path, ask);
        ask.disk ??= world.disk;
        ask.answer ??= listing(ask.path, world.disk, ask.after);
      }
    };
    const depth = 7;
    const result = await explore({
      make,
      depth,
      actions(world) {
        const names = world.disk < 2 ? ["write"] : [];
        for (const t of world.page.querySelectorAll("[data-files-toggle]")) names.push(`toggle ${t.getAttribute("data-files-toggle")}`);
        for (const t of world.page.querySelectorAll("[data-files-more]")) if (!t.disabled) names.push(`more ${t.getAttribute("data-files-more")}`);
        if (world.late.log.pending.length < 4) for (const f of ["/r", "/r/a"]) if (world.page.querySelector(`[data-files-refresh="${f}"]`)) names.push(`refresh ${f}`);
        world.late.log.pending.forEach((_, i) => names.push(`answer ${i}`, `fail ${i}`));
        return names;
      },
      async apply(world, name) {
        const [kind, arg] = name.split(" ");
        stamp(world);
        if (kind === "answer" || kind === "fail") {
          // A first page that came can't be dropped any more.
          const { path } = world.late.log.pending[Number(arg)];
          if (world.first.get(path) === world.late.log.pending[Number(arg)]) world.first.delete(path);
        }
        if (kind === "write") world.disk += 1;
        else if (kind === "answer") {
          const ask = world.late.log.pending[Number(arg)];
          if (!ask.signal?.aborted && !ask.after) world.done.set(ask.path, ask.disk);
          ask.resolve(ask.answer);
        } else if (kind === "fail") world.late.log.pending[Number(arg)].reject(new Error("lost"));
        else world.page.querySelector(`[data-files-${kind}="${arg}"]`).click();
        await settle(6);
        stamp(world);
      },
      key: (world) => JSON.stringify([world.disk, serialize(world.page), world.late.log.pending.map((p) => [p.path, p.after, p.signal?.aborted, p.answer])]),
      check(world) {
        // One read of a folder at most is still wanted, and a folder waiting for its first page is the only one saying so.
        const wanted = world.late.log.pending.filter((p) => !p.signal?.aborted).map((p) => p.path);
        if (new Set(wanted).size !== wanted.length) throw new Error(`asked twice: ${wanted}`);
        // The newest read of a folder's first page is never given up for a further page of an older one.
        for (const [path, ask] of world.first) if (ask.signal?.aborted) throw new Error(`the refresh of ${path} was dropped`);
        // No row twice, and every row under the folder it is in.
        const rows = world.page.querySelectorAll("[data-files-entry]").map((r) => r.closest("li"));
        for (const list of world.page.querySelectorAll("ul")) {
          const names = list.childNodes.flatMap((li) => li.childNodes.map((n) => n.getAttribute("data-files-entry"))).filter(Boolean);
          if (new Set(names).size !== names.length) throw new Error(`a row twice: ${names}`);
          // The rows are of one answer: a listing never mixes two reads of its folder.
          const stamps = names.filter((n) => /^v\d$/.test(n));
          if (stamps.length > 1) throw new Error(`two reads mixed: ${stamps}`);
          const owner = list.parentNode.tagName === "LI" ? list.parentNode.querySelector("[data-files-toggle]").getAttribute("data-files-toggle") : "/r";
          if (stamps.length === 1 && stamps[0] !== `v${world.done.get(owner)}`) throw new Error(`${owner} shows ${stamps[0]}, read v${world.done.get(owner)}`);
        }
        if (rows.some((r) => !r)) throw new Error("a row outside a list item");
        // A folder says it is open exactly when its rows are there.
        for (const t of world.page.querySelectorAll("[data-files-toggle]")) {
          const open = t.getAttribute("aria-expanded") === "true";
          const has = t.closest("li").childNodes.some((n) => n.tagName === "UL");
          if (open !== has) throw new Error(`${t.getAttribute("data-files-toggle")} open ${open}, rows ${has}`);
          if (t.parentNode.classList.contains("open") !== open) throw new Error("arrow and state differ");
        }
        // With nothing out, no row still says it is loading.
        if (wanted.length === 0 && world.page.querySelector("[data-files-loading]")) throw new Error("loads forever");
      },
    });
    console.log(`files tree: ${result.states} states, ${result.transitions} transitions, depth ${depth}`);
    expect(result.states).toBeGreaterThan(1000);
  }, 60_000);
});
