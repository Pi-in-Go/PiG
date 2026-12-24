// SPDX-License-Identifier: MIT
// Answers that arrive late or out of order, and controls pressed twice, in the inbox, session settings and headers.

import assert from "node:assert/strict";
import { beforeEach, describe, it } from "node:test";
import { createMockShell, createTestDOM } from "../dom_test_helper.mjs";
import { mountCodingApp } from "./coding-app.ts";
import { renderFocusHeader } from "./focus-header.ts";
import { createInboxStore, renderInboxView } from "./inbox-view.ts";
import { renderPlacePicker } from "./place-picker.ts";
import { createRailStore } from "./rail-data.ts";
import { renderRailRow } from "./rail-row-view.ts";
import { renderSessionHere } from "./session-here.ts";
import { createSessionSettingsStore } from "./session-settings.ts";
import { renderSettingsView } from "./settings-route.ts";
import { renderStartComposer } from "./start-composer.ts";
import { createRequestLog, instrumentDom, settle } from "./test_support.mjs";

const active = (id, extra = {}) => ({ id, title: `T ${id}`, status: "unread", touchedAt: 1000, ...extra });
const conv = (id, extra = {}) => ({ id, title: `T ${id}`, entryCount: 1, createdAt: 1, updatedAt: 1, active: false, ...extra });

function loggedShell(state = {}) {
  const log = createRequestLog();
  let current = { cwd: "/w/a", sessions: [], durableConversations: [], models: [], messages: [], ...state };
  const subs = new Set();
  const shell = createMockShell({
    getState: () => current,
    setState(patch) {
      current = { ...current, ...patch };
      for (const fn of [...subs]) fn(current);
    },
    subscribe(fn) {
      subs.add(fn);
      return () => subs.delete(fn);
    },
    apiFetch: (path, opts) =>
      log.ask({ path, method: opts?.method || "GET", body: opts?.body ? JSON.parse(opts.body) : null }),
  });
  const take = (match) => {
    const found = log.pending.find((p) => p.path.includes(match));
    assert.ok(found, `no request for ${match}; pending: ${log.pending.map((p) => p.path).join(" ")}`);
    return found;
  };
  return { shell, log, take };
}

describe("late answers and double presses", () => {
  beforeEach(() => {
    // What another test saved on this device is not this test's choice.
    delete globalThis.localStorage;
    instrumentDom(createTestDOM());
  });

  it("leaves what was opened beside the chat, and another chat, when a first run ends", async () => {
    for (const moved of [false, true]) {
      const { shell } = loggedShell();
      let end;
      shell.createDurableConversation = async () => {
        shell.setState({ activeDurableId: "c9" });
        return { id: "c9" };
      };
      shell.sendPrompt = () => new Promise((resolve) => { end = resolve; });
      const mount = document.createElement("div");
      document.body.appendChild(mount);
      const app = mountCodingApp(mount, shell);
      mount.querySelector("[data-coding-start-input]").value = "Go";
      mount.querySelector("[data-coding-start-form]").dispatchEvent(new Event("submit", { cancelable: true }));
      await settle();
      const told = [];
      globalThis.window = { dispatchEvent: (ev) => told.push(ev.type) };
      if (moved) shell.setState({ activeDurableId: "other" });
      end();
      await settle();
      delete globalThis.window;
      assert.deepEqual(told, []);
      (app?.dispose ?? app)?.();
      mount.remove();
    }
  });

  it("shows the last inbox read when an earlier one answers after it", async () => {
    const { shell, log } = loggedShell();
    const store = createInboxStore(shell, () => {});
    void store.load();
    const first = [...log.pending];
    void store.load();
    const second = log.pending.filter((p) => !first.includes(p));
    second[0].resolve({ rows: [active("new")] });
    second[1].resolve({ conversations: [conv("new")] });
    await settle();
    first[0].resolve({ rows: [active("old")] });
    first[1].resolve({ conversations: [conv("old")] });
    await settle();
    assert.deepEqual(store.getState().activeRows.map((r) => r.id), ["new"]);
    assert.equal(store.getState().loading, false);
  });

  it("doesn't bring back a session marked read while the inbox was being read", async () => {
    const { shell, log, take } = loggedShell();
    const store = createInboxStore(shell, () => {});
    void store.load();
    take("active-sessions").resolve({ rows: [active("a"), active("b")] });
    take("/api/durable/conversations").resolve({ conversations: [] });
    await settle();
    void store.load();
    const asked = [...log.pending];
    void store.markRead(active("a"));
    take("read-at").resolve({});
    await settle();
    asked[0].resolve({ rows: [active("a"), active("b")] });
    asked[1].resolve({ conversations: [] });
    await settle();
    // What was asked before the mark is asked again.
    if (log.pending.length > 0) {
      take("active-sessions").resolve({ rows: [active("b")] });
      take("/api/durable/conversations").resolve({ conversations: [] });
      await settle();
    }
    assert.deepEqual(store.getState().activeRows.map((r) => r.id), ["b"]);
    assert.equal(store.getState().loading, false);
  });

  it("pins once for two presses", async () => {
    const { shell, log } = loggedShell();
    const store = createInboxStore(shell, () => {});
    void store.togglePin("a", true);
    void store.togglePin("a", true);
    assert.equal(log.pending.length, 1);
  });

  it("names inbox rows without their internal ids", async () => {
    const { shell, take } = loggedShell();
    const store = createInboxStore(shell, () => {});
    void store.load();
    take("active-sessions").resolve({ rows: [active("0199aa-internal", { title: "Fix it" })] });
    take("/api/durable/conversations").resolve({ conversations: [conv("0199aa-internal", { title: "Fix it", cwd: "/w/a" })] });
    await settle();
    store.select("0199aa-internal");
    const text = renderInboxView({ store, onOpenSession() {} }).textContent;
    assert.ok(text.includes("Fix it"));
    assert.ok(!text.includes("0199aa-internal"), text);
  });

  it("saves session defaults once for two submits, and ignores a load answered after the save", async () => {
    const { shell, log, take } = loggedShell();
    const snap = (model) => ({
      ok: true, workspace: "/w/a", thing: "d", name: "D", here: true, canEdit: true, machines: [],
      defaults: { model: { provider: "p", model, thinking: "" }, location: null, shared: false, opensWith: null },
    });
    const store = createSessionSettingsStore(shell, { workspace: "/w/a" }, () => {});
    void store.load();
    take("defaults").resolve(snap("one"));
    take("mcp").resolve({ servers: [] });
    await settle();
    void store.load();
    const lateDefaults = take("defaults?");
    const lateMcp = take("mcp");
    const patch = { model: { provider: "p", model: "two", thinking: "" } };
    void store.saveDefaults(patch);
    void store.saveDefaults(patch);
    assert.equal(log.pending.filter((p) => p.method === "PATCH").length, 1);
    log.pending.find((p) => p.method === "PATCH").resolve(snap("two"));
    await settle();
    lateDefaults.resolve(snap("one"));
    lateMcp.resolve({ servers: [] });
    await settle();
    assert.equal(store.getState().defaultsSnap.defaults.model.model, "two");
  });

  it("keeps the typed defaults when saving them fails", async () => {
    const { shell, log, take } = loggedShell({ activeSessionId: "s0", activeSessionTitle: "S" });
    const mount = document.createElement("div");
    document.body.appendChild(mount);
    const app = mountCodingApp(mount, shell);
    mount.querySelector("[data-coding-add]").click();
    mount.querySelector('[data-coding-add-item="side:settings"]').click();
    take("sessions/defaults").resolve({
      ok: true, workspace: "s0", thing: "d", name: "D", here: true, canEdit: true, machines: [],
      defaults: { model: null, location: null, shared: false, opensWith: null },
    });
    take("mcp/servers").resolve({ servers: [] });
    await settle();
    mount.querySelector("[data-coding-defaults-provider]").value = "acme";
    mount.querySelector("[data-coding-defaults-model]").value = "large";
    mount.querySelector("[data-coding-defaults-form]").dispatchEvent(new Event("submit", { cancelable: true }));
    log.pending.find((p) => p.method === "PATCH").reject(new Error("Disk full"));
    await settle();
    assert.ok(mount.querySelector("[data-coding-session-settings]").textContent.includes("Disk full"));
    assert.equal(mount.querySelector("[data-coding-defaults-provider]").value, "acme");
    assert.equal(mount.querySelector("[data-coding-defaults-model]").value, "large");
    app.dispose();
  });

  it("renames a thing once when Enter is followed by leaving the field", () => {
    const names = [];
    const header = renderFocusHeader({
      target: { kind: "thing", id: "t", name: "Old", gear: "only" },
      settings: { shown: true, open() {}, close() {}, toggle() {} },
      onRenameThing: async (n) => {
        names.push(n);
      },
    });
    const input = header.querySelector("[data-coding-thing-title]");
    input.value = "New";
    input.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter" }));
    input.dispatchEvent(new Event("blur"));
    assert.deepEqual(names, ["New"]);
  });

  it("renames once for two presses of Save in settings", () => {
    const names = [];
    const view = renderSettingsView({
      target: { kind: "workspace", id: "w", name: "Old", gear: "toggle" },
      shell: {},
      onRename: (n) => {
        names.push(n);
        return new Promise(() => {});
      },
    });
    const input = view.querySelector("[data-coding-settings-rename]");
    input.value = "New";
    input.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter" }));
    view.querySelector(".pgc-btn-primary").click();
    assert.deepEqual(names, ["New"]);
  });

  it("makes one invite for two presses", () => {
    let made = 0;
    const btn = renderSessionHere({
      session: "s",
      people: [{ person: "p", name: "Ada" }],
      shell: {
        createRemoteInvite() {
          made += 1;
          return new Promise(() => {});
        },
      },
    });
    btn.click();
    const invite = document.body.querySelector(".pgc-btn-primary");
    invite.click();
    invite.click();
    assert.equal(made, 1);
  });

  it("marks the place chosen last in the picker's list", () => {
    const place = (id) => ({ workspace: id, kind: "project", name: id, path: id, text: id });
    const picker = renderPlacePicker({ root: "pi", value: "/a", places: [place("/a"), place("/b")], onChange() {} });
    picker.querySelector("[data-coding-where]").click();
    picker.querySelector('[data-coding-where-place="/b"]').click();
    picker.querySelector("[data-coding-where]").click();
    assert.equal(picker.querySelector('[data-coding-where-place="/b"]').getAttribute("aria-selected"), "true");
    assert.equal(picker.querySelector('[data-coding-where-place="/a"]').getAttribute("aria-selected"), "false");
  });

  it("says in the row's menu why hiding a thing failed", async () => {
    const { shell, take } = loggedShell({ mcpServers: [{ id: "fs", name: "Files", enabled: true }] });
    const store = createRailStore(shell, { onChange() {}, onSelectTarget() {}, onOpenSettings() {} });
    const thing = store.model.level("pi").things.here[0].rows[0];
    const line = renderRailRow({ row: thing, model: store.model, onDialog() {} });
    line.querySelector("[data-coding-more]").click();
    line.querySelector('[data-coding-action="hide"]').click();
    take("/api/things/managed").reject(new Error("Not allowed here"));
    await settle();
    assert.ok(line.querySelector("[data-coding-menu-error]"));
    assert.equal(line.querySelector("[data-coding-menu-error]").textContent, "Not allowed here");
  });

  it("clears the detail of a session once it was marked read", async () => {
    const { shell, take } = loggedShell();
    const store = createInboxStore(shell, () => {});
    void store.load();
    take("active-sessions").resolve({ rows: [active("a"), active("b")] });
    take("/api/durable/conversations").resolve({ conversations: [] });
    await settle();
    store.select("a");
    void store.markRead(active("a"));
    take("read-at").resolve({});
    await settle();
    const view = renderInboxView({ store, onOpenSession() {} });
    assert.equal(view.querySelector("[data-coding-inbox-open]"), null);
  });

  it("makes one session when a refused prompt is sent again", async () => {
    let made = 0;
    const sent = [];
    const composer = renderStartComposer({
      root: "pi",
      place: "/w/a",
      places: [{ workspace: "/w/a", kind: "project", name: "a", path: "/w/a", text: "a" }],
      shell: {
        getState: () => ({ models: [{ id: "m" }], activeModel: "m" }),
        createDurableConversation: async () => ({ id: `c${++made}` }),
        async sendPrompt(text, opts) {
          sent.push(opts.durableConversationId);
          if (sent.length === 1) throw new Error("refused");
        },
      },
    });
    const send = async () => {
      composer.querySelector("[data-coding-start-input]").value = "go";
      composer.querySelector("[data-coding-start-form]").dispatchEvent(new Event("submit", { cancelable: true }));
      await settle();
    };
    await send();
    await send();
    assert.equal(made, 1);
    assert.deepEqual(sent, ["c1", "c1"]);
  });

  it("doesn't show the last session's messages under a session still loading", () => {
    const { shell } = loggedShell({ activeSessionId: "a", activeSessionTitle: "A", messages: [{ role: "user", content: "said in A" }] });
    const mount = document.createElement("div");
    document.body.appendChild(mount);
    const app = mountCodingApp(mount, shell);
    shell.setState({ activeSessionId: "b", activeSessionTitle: "B", loadingSession: true });
    assert.ok(!mount.querySelector("[data-coding-transcript]").textContent.includes("said in A"));
    app.dispose();
  });

  it("shows the open session's new name after it was renamed", async () => {
    const { shell } = loggedShell({ durableConversations: [conv("c1", { title: "Before", cwd: "" })] });
    shell.selectDurableConversation = async (id) =>
      shell.setState({ activeDurableId: id, activeSessionTitle: "Before" });
    const mount = document.createElement("div");
    document.body.appendChild(mount);
    const app = mountCodingApp(mount, shell);
    mount.querySelector('[data-coding-row="c1"]').click();
    shell.setState({ durableConversations: [conv("c1", { title: "After", cwd: "" })] });
    assert.equal(mount.querySelector(".pgc-header-title").textContent, "After");
    app.dispose();
  });

  it("renames a thing as a thing, never as a session", () => {
    const renamed = [];
    const { shell, take } = loggedShell({ mcpServers: [{ id: "fs", name: "Files", enabled: true }] });
    shell.renameSession = async (id) => {
      renamed.push(id);
    };
    const mount = document.createElement("div");
    document.body.appendChild(mount);
    const app = mountCodingApp(mount, shell);
    mount.querySelector('[data-coding-things-switch]')?.click();
    if (!mount.querySelector('[data-coding-thing="mcp:fs"]')) mount.querySelector('[data-coding-things-switch]')?.click();
    mount.querySelector('[data-coding-thing="mcp:fs"]').click();
    mount.querySelector("[data-coding-settings-gear]").click();
    const input = mount.querySelector("[data-coding-settings-rename]");
    input.value = "Disk";
    input.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", cancelable: true }));
    assert.deepEqual(renamed, []);
    assert.deepEqual(take("/api/things/workspaces/thing").body, { workspace: "pi", thing: "mcp:fs", name: "Disk" });
    app.dispose();
  });

  it("closes a row's menu on a press elsewhere or Escape, and then listens to nothing", () => {
    const heard = new Map();
    document.addEventListener = (type, fn) => heard.set(fn, type);
    document.removeEventListener = (_type, fn) => heard.delete(fn);
    const say = (type, ev) => {
      for (const [fn, t] of [...heard]) if (t === type) fn({ type, preventDefault() {}, ...ev });
    };
    const { shell } = loggedShell({ sessions: [{ id: "s", title: "S", cwd: "" }] });
    const store = createRailStore(shell, { onChange() {}, onSelectTarget() {}, onOpenSettings() {} });
    const line = renderRailRow({ row: store.model.level("pi").sessions[0], model: store.model, onDialog() {} });
    document.body.appendChild(line);
    const more = line.querySelector("[data-coding-more]");
    more.click();
    const menu = line.querySelector("[data-coding-menu]");
    say("pointerdown", { target: menu });
    assert.ok(line.querySelector("[data-coding-menu]") === menu);
    say("pointerdown", { target: document.body });
    assert.equal(line.querySelector("[data-coding-menu]"), null);
    assert.equal(heard.size, 0);
    more.click();
    say("keydown", { key: "Escape" });
    assert.equal(line.querySelector("[data-coding-menu]"), null);
    assert.ok(document.activeElement === more);
    assert.equal(heard.size, 0);
  });
});
