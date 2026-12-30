// SPDX-License-Identifier: MIT
// Global's Settings (upstream things/workspace-settings.tsx): one list, whose rows open the view that holds each part
// in a pane beside it.

import assert from "node:assert/strict";
import { beforeEach, describe, it } from "node:test";
import { createMockShell, createTestDOM } from "../dom_test_helper.mjs";
import { renderSettingsView } from "./settings-route.ts";
import { settle } from "./test_support.mjs";

const VIEWS = ["gui-auth-sign-ins", "gui-auth-providers-hub", "gui-backup-restore", "p4-gui-things", "gui-chrome-shell.plugins"];
const provider = (id, name, kept = false) => ({ id, name, kept });
const ANSWERS = {
  "/api/me/sign-ins": { me: { name: "Ada" } },
  "/api/tools": { ticks: { bash: true, read: true, mcp: false } },
  "/api/providers/setup": { providers: [provider("fake", "Fake", true)] },
  "/api/things/people": { canManage: true, people: [{ partyKey: "person/1", party: { kind: "person", person: "1" }, name: "Ada", owner: true }] },
};

async function settings({ views = VIEWS, answers = ANSWERS, ...extra } = {}) {
  const log = [];
  let end;
  const shell = createMockShell({
    getViews: () => views.map((id) => ({
      id, slot: "inspector", pluginName: "p",
      render: (host, ctx) => {
        log.push(["render", id, ctx]);
        host.textContent = `view ${id}`;
        return () => log.push(["dispose", id]);
      },
    })),
    async apiFetch(path, init) {
      if (init?.method) log.push([init.method, path, JSON.parse(init.body)]);
      const answer = answers[path];
      if (!answer) throw new Error("denied");
      return typeof answer === "function" ? answer(init) : answer;
    },
    createRemoteInvite: async () => ({ url: "http://pig/invite" }),
    ...extra,
  });
  const view = renderSettingsView({
    target: { kind: "workspace", id: "pi", name: "Global", targetKind: "pi", gear: "toggle" }, shell, onDrop: (fn) => { end = fn; },
  });
  document.body.appendChild(view);
  await settle();
  const at = (selector) => view.querySelector(selector);
  return { view, log, at, end: () => end(), open: (id) => at(`[data-coding-settings-open="${id}"]`), pane: () => at("[data-coding-settings-pane]") };
}
const rows = ({ view }) => view.querySelectorAll("[data-coding-settings-open]").map((row) => row.dataset.codingSettingsOpen);
const onWindow = async (run) => {
  const sent = [];
  const saved = globalThis.window;
  globalThis.window = { dispatchEvent: (ev) => sent.push([ev.type, ev.detail]) };
  try { await run(); } finally { globalThis.window = saved; }
  return sent;
};

describe("Global's settings", () => {
  beforeEach(() => createTestDOM());

  it("lists only what is there, by name, with who you are and how many tools are on", async () => {
    const page = await settings();
    assert.deepEqual(rows(page), ["profile", "tools", "backup", "provider/fake", "new-here", "plugins", "people", "groups", "links", "person/1"]);
    assert.ok(page.open("profile").textContent.includes("Ada"));
    assert.ok(page.open("tools").textContent.includes("2"));
    assert.ok(page.at('[data-coding-settings-person="person/1"]').textContent.includes("Owner"));
    assert.equal(page.at("[data-coding-inherit-things]"), null);
  });

  it("opens a row's view beside the list, one at a time, and ends it when the page goes", async () => {
    const page = await settings();
    assert.equal(page.pane().hidden, true);
    page.open("backup").click();
    assert.equal(page.pane().hidden, false);
    assert.equal(page.open("backup").getAttribute("aria-current"), "true");
    assert.ok(page.pane().textContent.includes("view gui-backup-restore"));
    page.open("person/1").click();
    assert.equal(page.open("backup").getAttribute("aria-current"), null);
    assert.equal(page.log.at(-1)[2].person, "1");
    page.at("[data-coding-settings-up]").click();
    assert.equal(page.pane().hidden, true);
    assert.equal(document.activeElement, page.open("person/1"));
    page.open("backup").click();
    page.end();
    assert.deepEqual(page.log.map(([what, id]) => [what, id]), [
      ["render", "gui-backup-restore"], ["dispose", "gui-backup-restore"], ["render", "p4-gui-things"], ["dispose", "p4-gui-things"],
      ["render", "gui-backup-restore"], ["dispose", "gui-backup-restore"],
    ]);
  });

  it("opens what has pages of its own over the page", async () => {
    const page = await settings({ views: [...VIEWS, "roam-frame"] });
    assert.deepEqual(await onWindow(() => {
      page.open("profile").click();
      page.open("groups").click();
      page.open("plugins").click();
      page.at("[data-coding-settings-add-access]").click();
    }), [
      ["pig-roam:me", { section: "profile" }],
      ["pig-roam:panel", { viewId: "p4-gui-things", part: "all-groups" }],
      ["pig-roam:panel", { viewId: "gui-chrome-shell.plugins", part: undefined }],
      ["pig-roam:panel", { viewId: "p4-gui-things", part: "invite" }],
    ]);
  });

  it("opens the agent's tools in place, each with its switch", async () => {
    let refuse = false;
    const page = await settings({ answers: { ...ANSWERS, "/api/tools": (init) => {
      if (init && refuse) throw new Error("Owner only");
      return { ticks: { bash: true, read: true, mcp: Boolean(init) } };
    } } });
    assert.equal(page.at('[data-coding-settings-tool="mcp"]').closest(".pgc-set-fold").hidden, true);
    page.open("tools").click();
    assert.equal(page.at('[data-coding-settings-tool="mcp"]').closest(".pgc-set-fold").hidden, false);
    const flip = async (id, on) => {
      const box = page.at(`[data-coding-settings-tool="${id}"]`);
      box.checked = on;
      box.dispatchEvent(new Event("change"));
      await settle();
    };
    await flip("mcp", true);
    assert.deepEqual(page.log.at(-1), ["PUT", "/api/tools", { ticks: { mcp: true } }]);
    assert.ok(page.open("tools").textContent.includes("3"));
    assert.equal(page.open("tools").getAttribute("aria-expanded"), "true");
    refuse = true;
    await flip("bash", false);
    assert.equal(page.at('[data-coding-settings-tool="bash"]').checked, true);
    assert.ok(page.view.textContent.includes("Owner only"));
  });

  it("gives each provider its row and menu, several of them under one row", async () => {
    let here = [provider("b", "Beta"), provider("a", "Alpha", true)];
    const page = await settings({ answers: { ...ANSWERS, "/api/providers/setup": () => ({ providers: here }) } });
    assert.ok(page.open("providers").textContent.includes("Model provider2"));
    assert.deepEqual(rows(page).filter((id) => id.startsWith("provider/")), ["provider/a", "provider/b"]);
    const more = (id) => page.at(`[data-coding-settings-more="provider/${id}"]`);
    more("a").click();
    assert.equal(more("a").getAttribute("aria-expanded"), "true");
    assert.equal(page.at('[data-coding-settings-act="delete"]'), null);
    more("a").click();
    assert.equal(page.at('[data-coding-settings-act="rename"]'), null);
    more("b").click();
    page.at('[data-coding-settings-act="rename"]').click();
    const [, id, ctx] = page.log.at(-1);
    assert.deepEqual([id, ctx.provider, ctx.alone, ctx.act], ["gui-auth-providers-hub", "b", true, "rename"]);
    // Renamed there: its row follows, and stays the open one.
    here = [provider("b", "Zeta"), here[1]];
    ctx.onChanged();
    await settle();
    assert.ok(page.open("provider/b").textContent.includes("Zeta"));
    assert.equal(page.open("provider/b").getAttribute("aria-current"), "true");
    // Deleted there: one is left, by its own name, and the pane closes.
    here = [here[1]];
    ctx.onChanged();
    await settle();
    assert.equal(page.open("providers"), null);
    assert.equal(page.pane().hidden, true);
  });

  it("offers a model provider among what can be made here", async () => {
    const page = await settings();
    page.open("new-here").click();
    assert.deepEqual(rows({ view: page.pane() }), ["new-provider", "new-place"]);
    page.open("new-provider").click();
    assert.equal(page.log.at(-1)[2].add, true);
  });

  it("offers no sharing to someone who may not manage people, or whose list was refused", async () => {
    for (const people of [undefined, { canManage: false, people: [{ partyKey: "person/1", name: "Ada" }] }]) {
      const page = await settings({ answers: { ...ANSWERS, "/api/things/people": people } });
      assert.equal(page.at("[data-coding-settings-link]").parentNode.parentNode.hidden, true);
      assert.equal(page.at("[data-coding-settings-add-access]").hidden, true);
    }
  });

  it("makes one link for two presses and shows it, or why it can't", async () => {
    let made = 0;
    const page = await settings({ createRemoteInvite: async () => { made++; throw new Error("no address"); } });
    page.at("[data-coding-settings-link]").click();
    page.at("[data-coding-settings-link]").click();
    await settle();
    assert.equal(made, 1);
    assert.equal(page.at("[data-coding-settings-invite]").textContent, "no address");
  });
});
