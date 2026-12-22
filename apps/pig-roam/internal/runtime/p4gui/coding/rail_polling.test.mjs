// SPDX-License-Identifier: MIT
// The rail while the shell polls: an unchanged poll builds nothing, a changed row builds only itself, and scroll,
// focus, an open menu, an open dialog and typed text survive.

import assert from "node:assert/strict";
import { beforeEach, describe, it } from "node:test";
import { createMockShell, createTestDOM } from "../dom_test_helper.mjs";
import { mountCodingApp } from "./coding-app.ts";
import { instrumentDom, settle } from "./test_support.mjs";

const T0 = Date.now() - 3 * 86400_000;

export function makeSessions(count, projects = 4) {
  return Array.from({ length: count }, (_, i) => ({
    id: `s${i}`,
    title: `Session ${i}`,
    cwd: `/work/p${i % projects}`,
    project: `p${i % projects}`,
    updatedAt: new Date(T0 - i * 60_000).toISOString(),
  }));
}

function makeLiveShell(initial = {}, extra = {}) {
  let state = {
    cwd: "/work/p0",
    activeDurableId: null,
    activeSessionId: null,
    streaming: false,
    messages: [],
    models: [{ id: "m1", name: "Model one" }],
    activeModel: "m1",
    durableConversations: [],
    sessions: [],
    mcpServers: [],
    skills: [],
    ...initial,
  };
  const subs = new Set();
  const shell = createMockShell({
    getState: () => state,
    setState(patch) {
      state = { ...state, ...patch };
      for (const fn of [...subs]) fn(state);
    },
    subscribe(fn) {
      subs.add(fn);
      return () => subs.delete(fn);
    },
    async selectSession(s) {
      shell.setState({ activeSessionId: s.id, activeSessionTitle: s.title });
    },
    ...extra,
  });
  return { shell, subs };
}

const clone = (rows) => rows.map((r) => ({ ...r }));

describe("coding rail under polling", () => {
  let doc;
  let dom;
  let mount;
  beforeEach(() => {
    doc = createTestDOM();
    dom = instrumentDom(doc);
    mount = document.createElement("div");
    document.body.appendChild(mount);
  });

  const expandAll = () => {
    const open = (sel) => {
      for (;;) {
        const btn = mount.querySelectorAll(sel).find((b) => b.getAttribute("aria-expanded") !== "true");
        if (!btn) return;
        btn.click();
      }
    };
    open("[data-coding-fold]");
    for (let b = mount.querySelector("[data-coding-older]"); b; b = mount.querySelector("[data-coding-older]")) b.click();
  };

  it("builds no node for an unchanged poll and one row for a single-row change, with 240 sessions shown", async () => {
    const sessions = makeSessions(240);
    const { shell } = makeLiveShell({ sessions });
    const app = mountCodingApp(mount, shell);
    await settle();
    expandAll();
    const rows = mount.querySelectorAll("[data-coding-row]").length;
    assert.ok(rows >= 240, `expected every session shown, got ${rows} rows`);

    dom.reset();
    shell.setState({ sessions: clone(sessions) });
    const idle = dom.created();

    dom.reset();
    const changed = clone(sessions);
    changed[100].title = "Renamed elsewhere";
    shell.setState({ sessions: changed });
    const one = dom.created();
    console.log(`rail poll node creations, 240 sessions: unchanged=${idle} one-row=${one}`);
    assert.ok(mount.textContent.includes("Renamed elsewhere"));
    assert.equal(idle, 0);
    assert.ok(one <= 20, `one row rebuilt ${one} nodes`);
    app.dispose();
  });

  it("builds no node for an unchanged poll while a filter shows 240 sessions", async () => {
    const sessions = makeSessions(240);
    const { shell } = makeLiveShell({ sessions });
    const app = mountCodingApp(mount, shell);
    await settle();
    mount.querySelector("[data-coding-search]").click();
    const field = mount.querySelector("[data-coding-rail-filter]");
    field.value = "Session";
    field.dispatchEvent(new Event("input"));
    assert.ok(mount.querySelectorAll("[data-coding-row]").length >= 240);
    dom.reset();
    shell.setState({ sessions: clone(sessions) });
    const idle = dom.created();
    const changed = clone(sessions);
    changed[100].title = "Session renamed";
    dom.reset();
    shell.setState({ sessions: changed });
    const one = dom.created();
    console.log(`filtered rail poll node creations, 240 sessions: unchanged=${idle} one-row=${one}`);
    assert.equal(idle, 0);
    assert.ok(one <= 20, `one row rebuilt ${one} nodes`);
    app.dispose();
  });

  it("keeps the scrolled rail, the focused row, an open row menu and unfolded lists across polls", async () => {
    const sessions = makeSessions(40);
    const { shell } = makeLiveShell({ sessions });
    const app = mountCodingApp(mount, shell);
    await settle();
    mount.querySelector("[data-coding-older]").click();
    const shown = mount.querySelectorAll("[data-coding-row]").length;
    const scroll = mount.querySelector(".pgc-rail-scroll");
    const row = mount.querySelector('[data-coding-row="s8"]');
    mount.querySelector('[data-coding-item="s4"]').querySelector("[data-coding-more]").click();
    assert.ok(mount.querySelector("[data-coding-menu]"));
    row.focus();

    const next = clone(sessions);
    next[12].title = "Another row";
    next[4].title = "The row whose menu is open";
    shell.setState({ sessions: next });

    assert.ok(mount.querySelector(".pgc-rail-scroll") === scroll);
    assert.ok(document.activeElement === row);
    assert.ok(row.isConnected);
    assert.ok(mount.querySelector("[data-coding-menu]"), "the open row menu closed on a poll");
    assert.equal(mount.querySelectorAll("[data-coding-row]").length, shown);

    // The menu closes: its row takes the name it was given meanwhile.
    mount.querySelector('[data-coding-item="s4"]').querySelector("[data-coding-more]").click();
    assert.equal(mount.querySelector("[data-coding-menu]"), null);
    assert.ok(mount.querySelector('[data-coding-row="s4"]').textContent.includes("The row whose menu is open"));
    app.dispose();
  });

  it("keeps the filter field while its words are typed", async () => {
    const { shell } = makeLiveShell({ sessions: makeSessions(12) });
    const app = mountCodingApp(mount, shell);
    await settle();
    mount.querySelector("[data-coding-search]").click();
    const field = mount.querySelector("[data-coding-rail-filter]");
    field.focus();
    field.value = "Session 1";
    field.dispatchEvent(new Event("input"));
    assert.ok(mount.querySelector("[data-coding-rail-filter]") === field);
    assert.ok(document.activeElement === field);
    assert.equal(mount.querySelector('[data-coding-row="s2"]'), null);
    assert.ok(mount.querySelector('[data-coding-row="s1"]'));
    app.dispose();
  });

  it("keeps the start prompt being typed across polls", async () => {
    const sessions = makeSessions(3);
    const { shell } = makeLiveShell({ sessions });
    const app = mountCodingApp(mount, shell);
    await settle();
    const input = mount.querySelector("[data-coding-start-input]");
    input.value = "half a tho";
    input.focus();
    shell.setState({ sessions: clone(sessions) });
    const more = clone(sessions);
    more[0].title = "Other";
    shell.setState({ sessions: more });
    assert.ok(mount.querySelector("[data-coding-start-input]") === input);
    assert.ok(document.activeElement === input);
    app.dispose();
  });

  it("shows why a start failed, and keeps the prompt, when the shell already lists the new session", async () => {
    const { shell } = makeLiveShell({}, {
      async createDurableConversation(opts) {
        const conv = { id: "c1", title: opts.title, cwd: "/work/p0", updatedAt: new Date(T0).toISOString() };
        shell.setState({ durableConversations: [conv] });
        return conv;
      },
      async sendPrompt() {
        throw new Error("Provider refused the prompt");
      },
    });
    const app = mountCodingApp(mount, shell);
    await settle();
    mount.querySelector("[data-coding-start-input]").value = "do the thing";
    mount.querySelector("[data-coding-start-form]").dispatchEvent(new Event("submit", { cancelable: true }));
    await settle();
    assert.equal(mount.querySelector("[data-coding-start-error]").textContent, "Provider refused the prompt");
    assert.equal(mount.querySelector("[data-coding-start-input]").value, "do the thing");
    app.dispose();
  });

  it("keeps a rename dialog, its text and its one request while the shell polls", async () => {
    const sessions = makeSessions(3);
    const renames = [];
    let finish;
    const { shell } = makeLiveShell({ sessions }, {
      renameSession(id, title) {
        renames.push([id, title]);
        return new Promise((resolve) => {
          finish = resolve;
        });
      },
    });
    const app = mountCodingApp(mount, shell);
    await settle();
    mount.querySelector('[data-coding-item="s0"]').querySelector("[data-coding-more]").click();
    mount.querySelector('[data-coding-action="rename"]').click();
    const input = mount.querySelector("[data-coding-rename-input]");
    input.value = "New na";
    shell.setState({ sessions: clone(sessions) });
    assert.ok(mount.querySelector("[data-coding-rename-input]") === input);
    mount.querySelector("[data-coding-rename-save]").click();
    shell.setState({ sessions: clone(sessions) });
    mount.querySelector("[data-coding-rename-save]").click();
    assert.deepEqual(renames, [["s0", "New na"]]);
    finish();
    await settle();
    assert.equal(mount.querySelector("[data-coding-rename-input]"), null);
    app.dispose();
  });

  it("mounts a side pane's terminal view once and disposes it", async () => {
    let live = 0;
    let mounts = 0;
    const { shell } = makeLiveShell({ sessions: makeSessions(3), activeSessionId: "s0", activeSessionTitle: "Session 0" }, {
      getViews: () => [
        {
          id: "pi.terminals.pane",
          render() {
            live += 1;
            mounts += 1;
            return () => {
              live -= 1;
            };
          },
        },
      ],
    });
    const app = mountCodingApp(mount, shell);
    await settle();
    mount.querySelector("[data-coding-add]").click();
    mount.querySelector('[data-coding-add-item="side:terminal"]').click();
    for (let i = 0; i < 5; i += 1) shell.setState({ sessions: makeSessions(3) });
    assert.equal(mounts, 1);
    assert.equal(live, 1);
    mount.querySelector('[data-coding-pane-close="side:terminal"]').click();
    assert.equal(live, 0);
    app.dispose();
  });

  it("follows a session chosen elsewhere: the title and the transcript are of the same session", async () => {
    const sessions = makeSessions(3);
    const { shell } = makeLiveShell({ sessions });
    const app = mountCodingApp(mount, shell);
    await settle();
    mount.querySelector('[data-coding-row="s0"]').click();
    await settle();
    assert.equal(mount.querySelector(".pgc-header-title").textContent, "Session 0");
    shell.setState({
      activeSessionId: "s1",
      activeSessionTitle: "Session 1",
      messages: [{ role: "user", content: "asked in session one" }],
    });
    assert.ok(mount.querySelector("[data-coding-transcript]").textContent.includes("asked in session one"));
    assert.equal(mount.querySelector(".pgc-header-title").textContent, "Session 1");
    app.dispose();
  });

  it("builds one message for one more message", async () => {
    const messages = Array.from({ length: 200 }, (_, i) => ({ role: i % 2 ? "assistant" : "user", content: `m${i}` }));
    const { shell } = makeLiveShell({ sessions: makeSessions(3), activeSessionId: "s0", activeSessionTitle: "Session 0", messages });
    const app = mountCodingApp(mount, shell);
    await settle();
    const pane = mount.querySelector("[data-coding-transcript]");
    dom.reset();
    shell.setState({ messages: [...messages, { role: "assistant", content: "one more" }] });
    const built = dom.created();
    console.log(`transcript node creations for one more message after 200: ${built}`);
    assert.ok(mount.querySelector("[data-coding-transcript]") === pane);
    assert.ok(pane.textContent.endsWith("one more"));
    assert.ok(built <= 5, `built ${built} nodes`);
    app.dispose();
  });

  it("drops a workspace files answer that arrives after the folder changed", async () => {
    let answer;
    const { shell } = makeLiveShell(
      { sessions: makeSessions(3), activeSessionId: "s0", activeSessionTitle: "Session 0", workspaceFiles: ["a.txt"] },
      {
        apiFetch: (path) =>
          path.startsWith("/api/workspace/files") ? new Promise((resolve) => (answer = resolve)) : Promise.resolve({}),
      }
    );
    const app = mountCodingApp(mount, shell);
    await settle();
    mount.querySelector("[data-coding-add]").click();
    mount.querySelector('[data-coding-add-item="side:files"]').click();
    mount.querySelector("[data-coding-files-refresh]").click();
    shell.setState({ cwd: "/work/p1", workspaceFiles: ["b.txt"] });
    answer({ files: ["only-in-p0.txt"] });
    await settle();
    assert.deepEqual(shell.getState().workspaceFiles, ["b.txt"]);
    app.dispose();
  });
});
