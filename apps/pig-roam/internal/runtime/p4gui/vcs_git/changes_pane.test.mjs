// SPDX-License-Identifier: MIT
// The Changes pane over a stand-in repository: what upstream's plugins/vcs/test (changes-pane.stand-ins, tree-model,
// load, messages) hold of what it shows, and when it reads the repository again on its own.

import { afterEach, beforeEach, describe, expect, test } from "bun:test";
import { settle } from "../coding/test_support.mjs";
import { createMockShell, createTestDOM } from "../dom_test_helper.mjs";
import { createVcsGitApi } from "./api_client.ts";
import { ago, rangeOf, renderChangesPane } from "./changes_pane.ts";
import { LoadSlots } from "./file_section.ts";
import { followWorkspace } from "./follow_workspace.ts";
import { treeLineCount, treeOf } from "./tree_model.ts";
import { watchRepository } from "./watch_repository.ts";

const file = (path, more = {}) => ({ path, status: "modified", additions: 1, deletions: 1, binary: false, ...more });
const commit = (revision, title) => ({ revision, kind: "commit", short: revision.slice(0, 7), title, author: "Ann", at: Date.now() - 5 * 60_000 });
const WORKING = { revision: "working", kind: "working", short: "", title: "", author: "", at: 0 };
const stackOf = (revisions, more = {}) => ({ root: "/w/a", branch: "topic", base: { name: "main", revision: "0" }, revisions, cut: false, ...more });
const patchOf = (path, line = "new") => `diff --git a/${path} b/${path}\n--- a/${path}\n+++ b/${path}\n@@ -1,2 +1,2 @@ inside\n same\n-old\n+${line}\n`;

const saved = {};
let host;
let stops;
let windowEvents;
beforeEach(() => {
  for (const name of ["window", "CustomEvent"]) saved[name] = globalThis[name];
  createTestDOM();
  windowEvents = [];
  const listeners = new Map();
  globalThis.window = {
    addEventListener: (type, run) => listeners.set(type, [...(listeners.get(type) ?? []), run]),
    removeEventListener: (type, run) => listeners.set(type, (listeners.get(type) ?? []).filter((each) => each !== run)),
    dispatchEvent(ev) {
      windowEvents.push(ev);
      for (const run of listeners.get(ev.type) ?? []) run(ev);
    },
  };
  globalThis.CustomEvent = class { constructor(type, { detail } = {}) { Object.assign(this, { type, detail }); } };
  host = document.createElement("div");
  document.body.appendChild(host);
  stops = [];
});
afterEach(() => {
  for (const stop of stops) stop();
  Object.assign(globalThis, saved);
});

/** A repository whose answers a test changes in place; `hold` keeps a route's answers back. */
function repository(repo) {
  const asked = [];
  const held = [];
  const subs = new Set();
  let state = { cwd: "/w/a", streaming: false };
  const answer = (route, query) => {
    if (repo.fail?.[route]) throw new Error(repo.fail[route]);
    switch (route) {
      case "stamp": return { kind: repo.stack ? "repository" : "none", cwd: "/w/a", stamp: repo.stamp ?? "" };
      case "stack": return { kind: repo.stack ? "repository" : "none", cwd: "/w/a", stamp: repo.stamp ?? "", stack: repo.stack };
      case "files": {
        const found = query.folder ? repo.inside?.[query.folder] : repo.files;
        if (!found) throw new Error(`no folder ${query.folder}`);
        return { folders: [], cut: false, ...found };
      }
      case "patch": return repo.patch?.(query) ?? { text: patchOf(query.path), cut: false };
    }
    return {};
  };
  const shell = createMockShell({
    getState: () => state,
    setState(next) {
      state = { ...state, ...next };
      for (const run of [...subs]) run(state);
    },
    subscribe(run) {
      subs.add(run);
      return () => subs.delete(run);
    },
    async apiFetch(path) {
      const url = new URL(path, "http://pig");
      const route = url.pathname.split("/").at(-1);
      if (route === "colors") return { runs: null };
      const { cwd, ...query } = Object.fromEntries(url.searchParams);
      asked.push({ route, cwd, ...query });
      if (repo.hold === route) await new Promise((go) => held.push(go));
      return answer(route, query);
    },
  });
  return {
    repo, shell, asked,
    of: (route) => asked.filter((each) => each.route === route),
    go: async () => { held.splice(0).forEach((go) => go()); await settle(40); },
  };
}

async function open(repo) {
  const git = repository({ stamp: "1", files: { files: [] }, ...repo });
  stops.push(renderChangesPane(host, createVcsGitApi(git.shell, "/w/a"), git.shell));
  await settle(40);
  return git;
}
const look = async () => { window.dispatchEvent({ type: "focus" }); await settle(40); };
const all = (selector) => host.querySelectorAll(selector);
const texts = (selector) => all(selector).map((node) => node.textContent);
const section = (path) => all(".vcs-file").find((node) => node.getAttribute("data-vcs-file") === path);
const press = async (node) => { node.click(); await settle(40); };
const row = (path) => all(".vcs-tree-row").find((node) => node.getAttribute("data-key") === path);

describe("the range shown", () => {
  const TWO = { stack: stackOf([WORKING, commit("bbbbbbbbb", "Second"), commit("aaaaaaaaa", "First")]), files: { files: [file("a.ts"), file("src/b.ts", { status: "added", deletions: 0 })] } };

  test("a branch against its base, its files' diffs in path order, and no form", async () => {
    const git = await open(TWO);
    expect(host.querySelector("[data-vcs-branch]").children.map((part) => part.textContent)).toEqual(["topic", "→ main"]);
    expect(host.querySelector("[data-vcs-navigator]").textContent).toBe("2 files changed+2−1");
    expect(git.of("files")).toEqual([{ route: "files", cwd: "/w/a", from: "aaaaaaaaa", to: "working" }]);
    expect(texts(".vcs-file-path")).toEqual(["a.ts", "src/b.ts"]);
    expect(["a.ts", "src/b.ts"].map((path) => section(path).querySelector(".vcs-status").textContent)).toEqual(["M", "A"]);
    expect(texts("[data-vcs-hunk]")[0]).toBe("@@ -1 +1 @@inside");
    expect(section("a.ts").querySelectorAll(".vcs-row").map((line) => [line.getAttribute("data-change"), line.textContent])).toEqual([["same", "11 same"], ["remove", "2-old"], ["add", "2+new"]]);
    expect(host.querySelector("form")).toBeNull();
  });

  test("a stack with no revisions says nothing changed, and asks for no files", async () => {
    const git = await open({ stack: stackOf([], { base: null }) });
    expect(texts(".vcs-note")).toEqual(["No base branch found", "Nothing changed in this range."]);
    expect(git.of("files")).toEqual([]);
  });

  test("a revision alone, a span by Shift, and all again; a read's late answer is dropped", async () => {
    const git = await open(TWO);
    const rows = () => all(".vcs-revision");
    expect(texts(".vcs-revision-title")).toEqual(["All changes", "Uncommitted changes", "Second", "First"]);
    expect(rows()[2].textContent).toBe("bbbbbbbSecondAnn · 5m");
    await press(rows()[1]);
    expect(git.of("files").at(-1)).toMatchObject({ from: "working", to: "working" });
    rows()[3].dispatchEvent(new Event("click", { shiftKey: true }));
    await settle(40);
    expect(git.of("files").at(-1)).toMatchObject({ from: "aaaaaaaaa", to: "working" });
    expect(rows().map((each) => each.getAttribute("aria-pressed"))).toEqual(["false", "true", "true", "true"]);
    git.repo.hold = "files";
    rows()[2].click();
    git.repo.files = { files: [file("late.ts")] };
    expect(host.querySelector("[data-vcs-diffs]").hasAttribute("inert")).toBe(true);
    await settle();
    git.repo.hold = undefined;
    await press(rows()[0]);
    const shown = texts(".vcs-file-path");
    await git.go();
    expect(texts(".vcs-file-path")).toEqual(shown);
    expect(git.of("files").at(-1)).toMatchObject({ from: "aaaaaaaaa", to: "working" });
    expect(host.querySelector("[data-vcs-diffs]").hasAttribute("inert")).toBe(false);
  });

  test("the layout is one of two, and split pairs what was removed with what was added", async () => {
    await open(TWO);
    const buttons = all("[data-vcs-layout]");
    expect(buttons.map((button) => [button.getAttribute("aria-label"), button.getAttribute("aria-pressed")])).toEqual([["Unified", "true"], ["Split", "false"]]);
    await press(buttons[1]);
    await press(buttons[1]);
    expect(buttons.map((button) => button.getAttribute("aria-pressed"))).toEqual(["false", "true"]);
    expect(section("a.ts").querySelectorAll(".vcs-pair").map((pair) => pair.children.map((half) => half.textContent))).toEqual([["1 same", "1 same"], ["2-old", "2+new"]]);
  });

  test("a folder in no repository, and a read that fails, say so", async () => {
    const git = await open({ stack: undefined, stamp: "" });
    expect(host.textContent).toBe("/w/a is in no repository this PiG Roam can read.");
    git.repo.fail = { stack: "Git failed: it took too long" };
    git.repo.stamp = "2";
    git.repo.stack = TWO.stack;
    await look();
    expect(host.textContent).toContain("in no repository");
    git.repo.fail = undefined;
    git.repo.files = TWO.files;
    await look();
    expect(texts(".vcs-file-path")).toEqual(["a.ts", "src/b.ts"]);
    git.repo.fail = { stack: "Git failed: it took too long" };
    await press(host.querySelector("[data-vcs-refresh]"));
    expect(host.querySelector("[role=alert]").textContent).toBe("Git failed: it took too long");
    git.repo.fail = undefined;
    await press(host.querySelector("button"));
    expect(texts(".vcs-file-path")).toEqual(["a.ts", "src/b.ts"]);
  });
});

describe("a file's section", () => {
  const ONE = (more) => ({ stack: stackOf([WORKING]), files: { files: [file("a.ts", more)] } });

  test("All lines asks for the whole file, and is not offered for an added, deleted or binary one", async () => {
    const git = await open(ONE());
    const whole = () => all(".vcs-all-lines")[0];
    expect(whole().getAttribute("aria-label")).toBe("All lines in a.ts");
    await press(whole());
    expect([whole().getAttribute("aria-pressed"), git.of("patch").at(-1).full]).toEqual(["true", "true"]);
    for (const more of [{ status: "added" }, { status: "deleted" }, { binary: true }]) {
      git.repo.files = { files: [file("a.ts", more)] };
      git.repo.stamp += "x";
      await look();
      expect(whole()).toBeUndefined();
    }
    expect(section("a.ts").textContent).toContain("Binary file: no text to display.");
    // A mode change alone has no other lines.
    git.repo.files = { files: [file("a.ts", { additions: 0, deletions: 0 })] };
    git.repo.patch = () => ({ text: "diff --git a/a.ts b/a.ts\nold mode 100644\nnew mode 100755\n", cut: false });
    git.repo.stamp += "x";
    await look();
    expect(whole()).toBeUndefined();
    expect(section("a.ts").textContent).toContain("No change of the text (mode or name only).");
  });

  test("Viewed folds it here and quiets it in the list; its path opens the file", async () => {
    await open(ONE());
    const box = section("a.ts").querySelector("[data-vcs-viewed]");
    box.checked = true;
    box.dispatchEvent(new Event("change"));
    expect(section("a.ts").querySelector(".vcs-diff")).toBeNull();
    expect(row("a.ts").hasAttribute("data-viewed")).toBe(true);
    await press(section("a.ts").querySelector(".vcs-chevron"));
    expect(section("a.ts").querySelector(".vcs-diff")).not.toBeNull();
    expect(box.checked).toBe(false);
    section("a.ts").querySelector("[data-vcs-open-file]").click();
    expect(windowEvents.at(-1)).toMatchObject({ type: "pig-roam:open-file", detail: { path: "a.ts", pending: true } });
  });

  test("a file outside the chat's folder opens nowhere, and one in it by its path from there", async () => {
    const git = repository({ stamp: "1", stack: stackOf([WORKING], { root: "/w" }), files: { files: [file("a/x.ts"), file("b.ts")] } });
    stops.push(renderChangesPane(host, createVcsGitApi(git.shell, "/w/a"), git.shell));
    await settle(40);
    expect(all("[data-vcs-open-file]").map((button) => button.disabled)).toEqual([false, true]);
    all("[data-vcs-open-file]")[0].click();
    expect(windowEvents.at(-1).detail.path).toBe("x.ts");
  });

  test("a large patch waits for Show diff, a cut one says where it ends, a failed one why", async () => {
    const git = await open({ ...ONE(), patch: ({ path }) => ({ text: patchOf(path, "x".repeat(300 * 1024)), cut: true }) });
    expect(host.querySelector(".vcs-large").querySelector(".vcs-note").textContent).toBe("This diff is large (300 KB).");
    await press(host.querySelector("[data-vcs-show-large]"));
    expect(all(".vcs-row")).toHaveLength(3);
    expect(section("a.ts").textContent).toContain("This diff is too large to show whole: it ends here.");
    git.repo.fail = { patch: "Git failed: gone" };
    git.repo.stamp = "2";
    await look();
    expect(section("a.ts").querySelector("[role=alert]").textContent).toBe("Git failed: gone");
  });

  test("a file of many lines shows its diff only on a click", async () => {
    const git = await open(ONE({ additions: 2_001 }));
    expect([git.of("patch").length, section("a.ts").querySelector(".vcs-chevron").getAttribute("aria-expanded")]).toEqual([0, "false"]);
    await press(section("a.ts").querySelector(".vcs-chevron"));
    expect([git.of("patch").length, all(".vcs-diff").length]).toEqual([1, 1]);
  });
});

describe("large ranges", () => {
  const FOLDER = () => ({
    stack: stackOf([WORKING]),
    files: { files: [file("src/a.ts")], folders: [{ path: "out", files: 150 }] },
    inside: { out: { files: [file("out/x.json", { status: "added" })] } },
  });

  test("a new folder is in the tree alone, asked when it opens, and a file picked in it shows by itself", async () => {
    const git = await open(FOLDER());
    expect(texts(".vcs-tree-row")).toEqual(["Aout/150 files", "src/1 file", "Ma.ts+1−1"]);
    expect(texts(".vcs-file-path")).toEqual(["src/a.ts"]);
    expect(host.textContent).toContain("New folders of many files are in the file list");
    await press(row("out"));
    expect(git.of("files").at(-1).folder).toBe("out");
    await press(row("out/x.json"));
    expect(texts(".vcs-file-path")).toEqual(["out/x.json"]);
    expect(row("out/x.json").getAttribute("aria-current")).toBe("true");
    // Kept by its path through a read, in a folder closed since.
    await press(row("out"));
    git.repo.inside.out = { files: [file("out/x.json", { status: "added", additions: 9 })] };
    git.repo.stamp = "2";
    await look();
    expect(section("out/x.json").querySelector(".vcs-added").textContent).toBe("+9");
    git.repo.inside.out = { files: [] };
    git.repo.stamp = "3";
    await look();
    expect(texts(".vcs-file-path")).toEqual(["src/a.ts"]);
  });

  test("a folder that can't be read says so in its row", async () => {
    const git = await open(FOLDER());
    git.repo.inside = {};
    await press(row("out"));
    expect(host.querySelector("[data-vcs-file-list]").querySelector("[role=alert]").textContent).toBe("no folder out");
    git.repo.inside = { out: { files: [file("out/x.json")] } };
    await press(row("out"));
    await press(row("out"));
    expect(row("out/x.json")).toBeDefined();
  });

  test("an opened folder keeps its rows while it is read again", async () => {
    const git = await open(FOLDER());
    await press(row("out"));
    git.repo.stamp = "2";
    git.repo.files = { ...git.repo.files };
    const before = git.of("files").length;
    await look();
    expect(git.of("files").slice(before).map((each) => each.folder)).toEqual([undefined, "out"]);
    expect(row("out/x.json")).toBeDefined();
  });

  test("a range of many files shows the one picked, which goes when it is no more", async () => {
    const files = Array.from({ length: 101 }, (_, i) => file(`f${String(i).padStart(3, "0")}.ts`));
    const git = await open({ stack: stackOf([WORKING]), files: { files } });
    expect(all(".vcs-file")).toHaveLength(0);
    expect(host.textContent).toContain("Many files changed: pick one in the file list");
    expect(host.querySelector("[data-vcs-navigator]").getAttribute("aria-expanded")).toBe("true");
    await press(row("f007.ts"));
    expect(texts(".vcs-file-path")).toEqual(["f007.ts"]);
    expect([host.querySelector("[data-vcs-navigator]").getAttribute("aria-expanded"), host.querySelector(".vcs-navigator-file").textContent]).toEqual(["false", "f007.ts"]);
    git.repo.files = { files: files.filter(({ path }) => path !== "f007.ts") };
    git.repo.stamp = "2";
    await look();
    // A hundred are few enough to list them all.
    expect([all(".vcs-file").length, section("f007.ts"), host.querySelector(".vcs-navigator-file")]).toEqual([100, undefined, null]);
  });

  test("large line counts are short in the tree, with the exact ones as the row's hint", async () => {
    await open({ stack: stackOf([WORKING]), files: { files: [file("a.ts", { additions: 12_345, deletions: 7 })] } });
    expect([row("a.ts").textContent, row("a.ts").title]).toEqual(["Ma.ts+12.3K−7", "Added: 12,345 · Removed: 7"]);
    expect(section("a.ts").querySelector(".vcs-counts").textContent).toBe("+12345−7");
  });
});

describe("reading again", () => {
  const ONE = { stack: stackOf([WORKING]), files: { files: [file("a.ts"), file("b.ts")] } };

  test("a look asks the stamp alone, and nothing else while it is the same", async () => {
    const git = await open(ONE);
    const before = git.asked.length;
    await look();
    await look();
    expect(git.asked.slice(before).map(({ route }) => route)).toEqual(["stamp", "stamp"]);
  });

  test("git init, a commit and a file's change show, and leave the diffs that stayed the same alone", async () => {
    const git = await open({ ...ONE, stack: undefined, stamp: "" });
    expect(host.textContent).toContain("in no repository");
    Object.assign(git.repo, { stack: ONE.stack, stamp: "1" });
    await look();
    expect(texts(".vcs-file-path")).toEqual(["a.ts", "b.ts"]);
    const [a, b] = ["a.ts", "b.ts"].map((path) => section(path).querySelector(".vcs-diff"));
    git.repo.patch = ({ path }) => ({ text: patchOf(path, path === "b.ts" ? "newer" : "new"), cut: false });
    git.repo.stack = stackOf([WORKING, commit("ccccccccc", "Third")]);
    git.repo.stamp = "2";
    await look();
    expect(texts(".vcs-revision-title")).toEqual(["All changes", "Uncommitted changes", "Third"]);
    expect(section("a.ts").querySelector(".vcs-diff")).toBe(a);
    expect(section("b.ts").querySelector(".vcs-diff")).not.toBe(b);
    expect(section("b.ts").textContent).toContain("newer");
  });

  test("what is on the page stays in use through a read of the pane's own, and dims through the reader's", async () => {
    const git = await open(ONE);
    const list = host.querySelector(".vcs-files");
    git.repo.hold = "files";
    git.repo.stamp = "2";
    await look();
    expect([list.hasAttribute("data-stale"), row("a.ts").disabled]).toEqual([false, false]);
    host.querySelector("[data-vcs-refresh]").click();
    expect([list.hasAttribute("data-stale"), row("a.ts").disabled]).toEqual([true, true]);
    git.repo.hold = undefined;
    await git.go();
    expect([list.hasAttribute("data-stale"), row("a.ts").disabled]).toEqual([false, false]);
  });

  test("a failed read of its own leaves the page as it is, and the next look reads again", async () => {
    const git = await open(ONE);
    git.repo.fail = { files: "gone" };
    git.repo.stamp = "2";
    await look();
    expect(texts(".vcs-file-path")).toEqual(["a.ts", "b.ts"]);
    git.repo.fail = undefined;
    git.repo.files = { files: [file("c.ts")] };
    await look();
    expect(texts(".vcs-file-path")).toEqual(["c.ts"]);
  });

  test("the end of the agent's turn is a look, and so is a change made in another pane", async () => {
    const git = repository({ stamp: "1", ...ONE });
    let change;
    stops.push(followWorkspace(host, git.shell, (body, api) => renderChangesPane(body, api, git.shell)));
    stops.push(followWorkspace(document.createElement("div"), git.shell, (_body, api) => {
      change = api;
      return () => {};
    }));
    await settle(40);
    const looks = () => git.of("stamp").length;
    git.shell.setState({ streaming: true });
    await settle(40);
    const before = looks();
    git.shell.setState({ streaming: false });
    await settle(40);
    expect(looks()).toBe(before + 1);
    await change.commit("message");
    await settle(40);
    expect(looks()).toBe(before + 2);
  });

  test("looks are seconds apart, further when they are slow, and none is made out of sight", async () => {
    const waits = [];
    const real = { setTimeout: globalThis.setTimeout, performance: globalThis.performance, IntersectionObserver: globalThis.IntersectionObserver };
    let clock = 0;
    let see;
    let looks = 0;
    try {
      globalThis.setTimeout = (run, wait) => { waits.push({ run, wait }); return waits.length; };
      globalThis.performance = { now: () => clock };
      globalThis.IntersectionObserver = class { constructor(run) { see = (isIntersecting) => run([{ isIntersecting }]); } observe() {} disconnect() {} };
      const stop = watchRepository(host, undefined, async () => { looks++; clock += looks === 1 ? 10 : 1_000; });
      await settle();
      expect([looks, waits.length]).toEqual([0, 0]);
      see(true);
      await settle();
      expect([looks, waits.at(-1).wait]).toEqual([1, 5_000]);
      waits.at(-1).run();
      await settle();
      expect([looks, waits.at(-1).wait]).toEqual([2, 20_000]);
      see(false);
      window.dispatchEvent({ type: "focus" });
      await settle();
      expect(looks).toBe(2);
      see(true);
      await settle();
      expect(looks).toBe(3);
      const last = waits.length;
      stop();
      see(false);
      see(true);
      await settle();
      expect([looks, waits.length]).toEqual([3, last]);
    } finally {
      Object.assign(globalThis, real);
    }
  });
});

describe("the parts", () => {
  const shape = (nodes) => nodes.map((node) => node.kind === "folder" ? [node.name, node.files, shape(node.children)] : node.kind === "new" ? [node.name, "new", node.files] : node.name);

  test("the tree puts folders first and folds a chain of single ones, a new folder at its end too", () => {
    const changed = (files, folders = []) => ({ files: files.map((path) => file(path)), folders, cut: false });
    expect(shape(treeOf(changed(["b.ts", "src/z.ts", "src/a.ts", "a.ts"])))).toEqual([["src", 2, ["a.ts", "z.ts"]], "a.ts", "b.ts"]);
    const deep = treeOf(changed(["apps/p4/plugins/vcs/a.ts", "apps/p4/plugins/git/b.ts"], [{ path: "eval/prompt-cull", files: 4260 }]));
    expect(shape(deep)).toEqual([["apps/p4/plugins", 2, [["git", 1, ["b.ts"]], ["vcs", 1, ["a.ts"]]]], ["eval/prompt-cull", "new", 4260]]);
    const within = treeOf(changed(["out/README.md"], [{ path: "out/run", files: 100 }]), "out");
    expect([shape(within), within.map(({ path }) => path)]).toEqual([[["run", "new", 100], "README.md"], ["out/run", "out/README.md"]]);
  });

  test("line counts keep K and M, with at most three significant digits", () => {
    expect([999, 1_000, 12_345, 987_654, 999_499, 999_500, 1_050_000].map(treeLineCount)).toEqual(["999", "1K", "12.3K", "988K", "999K", "1M", "1.1M"]);
  });

  test("a pick no longer in the stack is all of it, and a time is its largest whole unit", () => {
    const revisions = [WORKING, commit("bbb", ""), commit("aaa", "")];
    expect(rangeOf(revisions, { anchor: "aaa", other: "bbb" })).toEqual({ from: "aaa", to: "bbb" });
    expect(rangeOf(revisions, { anchor: "gone", other: "bbb" })).toEqual({ from: "aaa", to: "working" });
    expect(rangeOf([], undefined)).toBeUndefined();
    expect([0, 59_999, 60_000, 3_600_000, 50 * 3_600_000].map((past) => ago(1e12 - past, 1e12))).toEqual(["now", "now", "1m", "1h", "2d"]);
  });

  test("loads run a few at once, a failed one's turn goes on, and one no longer wanted is not run", async () => {
    const slots = new LoadSlots(2);
    const started = [];
    const ends = [];
    const load = (name) => () => new Promise((resolve, reject) => { started.push(name); ends.push({ resolve, reject }); });
    const results = ["a", "b", "c", "d"].map((name) => slots.run(load(name), () => name !== "c").catch(() => "failed"));
    await settle();
    expect(started).toEqual(["a", "b"]);
    ends[0].reject(new Error("no"));
    await settle();
    expect(started).toEqual(["a", "b", "d"]);
    ends[1].resolve(1);
    ends[2].resolve(2);
    expect(await Promise.all(results)).toEqual(["failed", 1, undefined, 2]);
  });
});
