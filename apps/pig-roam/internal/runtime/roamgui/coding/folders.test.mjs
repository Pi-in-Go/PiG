// SPDX-License-Identifier: MIT
// Where a session starts (upstream coding/place-picker.tsx, start-where.tsx, project-make.tsx and
// sessions/location-page.tsx): the page of places, the folder browser, and the form a project is made with.

import assert from "node:assert/strict";
import { beforeEach, describe, it } from "node:test";
import { createMockShell, createTestDOM } from "../dom_test_helper.mjs";
import { createRailStore } from "./rail-data.ts";
import { renderRailDialog } from "./rail-dialogs.ts";
import { renderStartComposer, updateStartComposer } from "./start-composer.ts";
import { settle } from "./test_support.mjs";

const TREE = ["/h", "/h/code", "/h/code/pig", "/h/code/pin", "/h/docs", "/w/a", "/w/a/sub", "/w/b"];
const MODELS = [{ id: "fake/one", provider: "fake", model: "one" }, { id: "fake/two", provider: "fake", model: "two" }];

/** What /api/workspace/folders answers over TREE. */
function folders(path) {
  const typed = decodeURIComponent(path.split("?path=")[1] ?? "").replace(/^~/, "/h");
  if (!typed) return { home: "/h", separator: "/", recent: ["/w/a"] };
  const at = typed.replace(/(.)\/+$/, "$1");
  let near = at;
  while (near && !TREE.includes(near) && !TREE.some((f) => f.startsWith(`${near}/`))) near = near.slice(0, near.lastIndexOf("/"));
  const cut = typed.lastIndexOf("/");
  const [folder, prefix] = [typed.slice(0, cut), typed.slice(cut + 1)];
  return {
    home: "/h", separator: "/", path: at, missing: at.slice(near.length).split("/").filter(Boolean).length,
    folders: TREE.filter((f) => f.slice(0, f.lastIndexOf("/")) === folder && f.slice(folder.length + 1).startsWith(prefix)),
  };
}

function shellOf(calls) {
  return createMockShell({
    getState: () => ({ cwd: "/launch", models: MODELS, sessions: [], durableConversations: calls.conversations ?? [] }),
    async apiFetch(path, init) {
      calls.asked.push(path);
      if (init?.method === "POST") calls.posted.push([path, JSON.parse(init.body)]);
      if (path === "/api/workspace/folders" && init?.method === "POST") return { folder: JSON.parse(init.body).path };
      if (path.startsWith("/api/workspace/folders")) return folders(path);
      if (path.startsWith("/api/models")) return { models: MODELS, defaultModel: path.includes("project=") ? "fake/two" : "fake/one" };
      if (path === "/api/sessions/defaults") return { defaults: { model: calls.defaults ?? null } };
      if (path === "/api/coding/projects" && init?.method === "POST")
        return { project: { id: "p1", ...JSON.parse(init.body) } };
      return {};
    },
    async selectProject(path) {
      if (path === "/w/gone") throw new Error("not a folder");
      calls.opened.push(path);
      return path;
    },
    async createDurableConversation(o) {
      calls.made.push(o);
      return { id: "c1", cwd: o.scratch ? "/scratch/1" : o.cwd };
    },
    async sendPrompt() {},
  });
}

const log = (more) => ({ asked: [], posted: [], opened: [], made: [], ...more });
const titles = (node) => [...node.querySelectorAll(".pgc-page-name")].map((n) => n.textContent);
const field = (node) => node.querySelector(".pgc-page-input");
const type = async (node, text) => {
  field(node).value = text;
  field(node).dispatchEvent(new Event("input"));
  await settle();
};
const press = async (node, key) => {
  field(node).dispatchEvent(new KeyboardEvent("keydown", { key, cancelable: true }));
  await settle();
};

describe("where a session starts", () => {
  beforeEach(() => createTestDOM());

  const start = async (place = "/w/a", more = {}) => {
    const calls = log();
    const node = renderStartComposer({
      root: "pi",
      place,
      places: [
        { workspace: "pi", kind: "pi", name: "Global", path: "", text: "Global" },
        { workspace: "/w/a", kind: "project", name: "Alpha", path: "/w/a", text: "Alpha" },
      ],
      shell: shellOf(calls),
      ...more,
    });
    document.body.appendChild(node);
    await settle();
    const send = async () => {
      node.querySelector("[data-coding-start-input]").value = "hello";
      node.querySelector("[data-coding-start-form]").dispatchEvent(new Event("submit", { cancelable: true }));
      await settle();
    };
    const where = () => node.querySelector("[data-coding-start-places]").textContent.replace(/\s+/g, " ").trim();
    return { node, calls, send, where };
  };

  it("offers the places, New project… and Choose a folder…, and works on the project made", async () => {
    let asked = 0;
    const { node, where } = await start("pi", { onNewProject: () => asked++ });
    node.querySelector("[data-coding-where]").click();
    assert.deepEqual(titles(node), ["No project", "Alpha", "New project…", "Choose a folder…"]);
    await type(node, "new p");
    assert.deepEqual(titles(node), ["New project…"]);
    await press(node, "Enter");
    assert.equal(asked, 1);
    assert.equal(field(node), null, "the page closed");
    updateStartComposer(node, { place: "/w/a" });
    assert.match(where(), /^Work on ?Alpha/);
  });

  it("browses the folders of a path as it is typed, goes into one, and says how many it would make", async () => {
    const { node, calls } = await start("pi");
    node.querySelector("[data-coding-where]").click();
    node.querySelector("[data-coding-where-folder]").click();
    await settle();
    assert.deepEqual(titles(node), ["Home", "/w/a", "Browse…"]);
    node.querySelector("[data-coding-folder-browse]").click();
    await settle();
    assert.equal(field(node).value, "~/");
    assert.deepEqual(titles(node), ["Use ~/", "~/code", "~/docs"]);
    await press(node, "ArrowDown");
    await press(node, "Tab");
    assert.equal(field(node).value, "~/code/");
    await type(node, "~/code/pi");
    assert.deepEqual(titles(node), ["~/code/pig", "~/code/pin", "Create ~/code/pi"]);
    await type(node, "~/new/deep");
    assert.deepEqual(titles(node), ["Create ~/new/deep"]);
    assert.equal(node.querySelector(".pgc-page-hint").textContent, "2 new folders");
    await press(node, "Enter");
    assert.deepEqual(calls.posted, [["/api/workspace/folders", { path: "/h/new/deep" }]]);
    assert.deepEqual(calls.opened, ["/h/new/deep"]);
  });

  it("answers Enter for the words typed, not for the rows of the words before", async () => {
    const { node, calls } = await start("pi");
    node.querySelector("[data-coding-where]").click();
    node.querySelector("[data-coding-where-folder]").click();
    field(node).value = "/w/b";
    await press(node, "Enter");
    assert.deepEqual(calls.opened, ["/w/b"]);
  });

  it("changes the folder a project's session works in, and goes back to the project's own", async () => {
    const { node, calls, send, where } = await start();
    const change = () => node.querySelector("[data-coding-start-change-folder]");
    assert.match(where(), /^Work on ?Alpha ?Change folder/);
    change().click();
    await settle();
    assert.deepEqual(titles(node).slice(0, 2), ["/w/a", "Scratch folder"]);
    assert.ok(node.textContent.includes("Alpha's folder"));
    await type(node, "/w/gone");
    await press(node, "Enter");
    assert.ok(node.querySelector("[data-coding-page-error]").textContent.includes("not a folder"));
    await type(node, "/w/b");
    await press(node, "Enter");
    assert.match(where(), /^Work on ?Alpha ?in ?\/w\/b/);
    await send();
    assert.deepEqual([calls.made[0].cwd, calls.made[0].project], ["/w/b", "/w/a"]);

    node.querySelector("[data-coding-start-location]").click();
    await settle();
    node.querySelector("[data-coding-folder-own]").click();
    await settle();
    assert.match(where(), /^Work on ?Alpha ?Change folder/);
    await send();
    assert.deepEqual([calls.made[1].cwd, calls.made[1].project], ["/w/a", undefined]);
  });

  it("opens no other folder for one inside the project, and a scratch folder stays the project's", async () => {
    const { node, calls, send } = await start();
    node.querySelector("[data-coding-start-change-folder]").click();
    await type(node, "/w/a/sub");
    await press(node, "Enter");
    assert.deepEqual(calls.opened, []);
    await send();
    assert.deepEqual([calls.made[0].cwd, calls.made[0].project], ["/w/a/sub", "/w/a"]);
    node.querySelector("[data-coding-start-location]").click();
    await type(node, "scratch");
    await press(node, "Enter");
    await send();
    assert.deepEqual([calls.made[1].scratch, calls.made[1].cwd, calls.made[1].project], [true, undefined, "/w/a"]);
  });

  it("starts a project's session with the project's model", async () => {
    const { node, calls, send } = await start("pi");
    await send();
    assert.equal(calls.made[0].model, "fake/one");
    updateStartComposer(node, { place: "/w/a" });
    await settle();
    await send();
    assert.equal(calls.made[1].model, "fake/two");
    assert.ok(calls.asked.includes(`/api/models?project=${encodeURIComponent("/w/a")}`));
  });

  it("lists a session under its project when it works in another folder", () => {
    const store = createRailStore(shellOf(log({ conversations: [
      { id: "c0", title: "home", cwd: "/w/a" },
      { id: "c1", title: "away", cwd: "/scratch/1", project: "/w/a", scratch: true },
    ] })), { onChange() {} });
    return settle().then(async () => {
      await store.model.createIn("pi", "project", "Alpha", "/w/a");
      assert.deepEqual(store.model.level("/w/a").sessions.map((s) => s.name).sort(), ["away", "home"]);
      store.dispose();
    });
  });
});

describe("the form a project is made with", () => {
  beforeEach(() => createTestDOM());

  const form = async (calls) => {
    const made = [];
    const node = renderRailDialog({
      dialog: { kind: "new", workspace: "pi", name: "Global", make: "project" },
      shell: shellOf(calls),
      onClose() {},
      async onCreate(...args) { made.push(args); },
    });
    document.body.appendChild(node);
    await settle();
    return { node, made };
  };

  it("chooses its folder on the folder page, and sends the model it shows and Private", async () => {
    const { node, made } = await form(log({ defaults: { provider: "fake", model: "two" } }));
    const make = node.querySelector("[data-coding-new-submit]");
    assert.equal(make.disabled, true);
    assert.ok(node.textContent.includes("Choose its folder."));
    node.querySelector("[data-coding-new-folder-choose]").click();
    await type(node, "/w/b");
    await press(node, "Enter");
    assert.equal(node.querySelector("[data-coding-new-folder]").value, "/w/b");
    assert.equal(node.querySelector("[data-coding-new-model]").value, "fake/two");
    node.querySelector("[data-coding-new-private]").checked = true;
    make.click();
    await settle();
    assert.deepEqual(made, [["pi", "project", "b", "/w/b", { model: "fake/two", private: true }]]);
  });

  it("chooses no model where Session defaults have none", async () => {
    const { node, made } = await form(log());
    node.querySelector("[data-coding-new-folder]").value = "/w/b";
    node.querySelector("[data-coding-new-folder]").dispatchEvent(new Event("input"));
    node.querySelector("[data-coding-new-submit]").click();
    await settle();
    assert.deepEqual(made, [["pi", "project", "b", "/w/b"]]);
  });
});

it("sharing names the project by its id at the server, also for one of its chats", async () => {
  const calls = log({ conversations: [
    { id: "in", title: "In a project", cwd: "/w/a", project: "/w/tiles" }, { id: "folder", title: "In a folder", cwd: "/w/b" }, { id: "alone", title: "Alone", cwd: "/scratch/1", scratch: true },
  ] });
  const invited = [];
  const shell = Object.assign(shellOf(calls), { createRemoteInvite: async (what) => { invited.push(what.workspace); return { url: "/link" }; } });
  const ask = shell.apiFetch;
  shell.apiFetch = async (path, init) => (path === "/api/coding/projects" && !init?.method ? { projects: [{ id: "id-tiles", name: "Tiles", folder: "/w/tiles" }] } : ask(path, init));
  shell.getState = ((was) => () => ({ ...was(), sessions: [{ id: "s", cwd: "/w/b", title: "b" }] }))(shell.getState);
  const store = createRailStore(shell, { onChange() {}, onSelectTarget() {}, onOpenSettings() {} });
  await store.loadAsync();
  const share = async (workspace, name, thing) => {
    const dialog = renderRailDialog({ dialog: { kind: "share", workspace, name, thing }, shell, share: store, onClose() {} });
    [...dialog.querySelectorAll("button")].find((b) => b.textContent === "Create invite link")?.click();
    for (let i = 0; i < 5; i++) await new Promise((done) => setImmediate(done));
    return dialog.textContent;
  };
  store.model.children?.("pi");
  assert.match(await share("/w/tiles", "Tiles"), /Share access to “Tiles”/);
  assert.match(await share("in", "In a project"), /This is shared with everything in “Tiles”/);
  assert.match(await share("/w/tiles", "Notes", "notes"), /This is shared with everything in “Tiles”/);
  assert.match(await share("alone", "Alone"), /This chat is in no project/);
  assert.match(await share("pi", "Global"), /Share access to “Global”/);
  assert.deepEqual(invited, ["id-tiles", "id-tiles", "id-tiles", ""]);
  // A folder that only has chats becomes a project first.
  await share("/w/b", "b");
  assert.deepEqual(calls.posted.at(-1), ["/api/coding/projects", { name: "b", folder: "/w/b" }]);
  assert.equal(invited.at(-1), "p1");
  store.dispose();
});
