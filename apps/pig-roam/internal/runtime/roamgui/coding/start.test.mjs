// SPDX-License-Identifier: MIT
// The start screen (upstream coding/start-composer.tsx): where a session starts, with which model, and with which files.

import assert from "node:assert/strict";
import { beforeEach, describe, it } from "node:test";
import { createMockShell, createTestDOM } from "../dom_test_helper.mjs";
import { mountCodingApp } from "./coding-app.ts";
import { createRailStore } from "./rail-data.ts";
import { ATTACH_MAX, modelWords, renderStartComposer } from "./start-composer.ts";
import { settle } from "./test_support.mjs";

const MODELS = [{ id: "fake/one", name: "one", provider: "fake" }, { id: "fake/two", name: "two", provider: "fake" }];
const PLACES = [
  { workspace: "pi", kind: "pi", name: "Global", path: "", text: "Global" },
  { workspace: "/w/a", kind: "project", name: "a", path: "/w/a", text: "a" },
];

function start(extra = {}, opts = {}) {
  const calls = { made: [], sent: [], uploads: [], models: [] };
  const shell = createMockShell({
    getState: () => ({ cwd: "/launch", models: MODELS, activeModel: "fake/one" }),
    apiFetch: async (path) => (path === "/api/models" ? { models: MODELS, defaultModel: "fake/two" } : {}),
    async createDurableConversation(o) {
      calls.made.push(o);
      return { id: "c1", cwd: o.scratch ? "/data/scratch/chat-1" : o.cwd };
    },
    async sendPrompt(text, o) {
      calls.sent.push({ text, ...o });
    },
    async uploadAttachment(file) {
      calls.uploads.push(file.name);
      return { id: `up-${file.name}`, name: file.name, path: `/up/${file.name}`, mime: "text/plain", size: 1 };
    },
    setModel: (id) => calls.models.push(id),
    ...extra,
  });
  const node = renderStartComposer({ root: "pi", place: "pi", places: PLACES, shell, ...opts });
  document.body.appendChild(node);
  const send = async (text) => {
    node.querySelector("[data-coding-start-input]").value = text;
    node.querySelector("[data-coding-start-form]").dispatchEvent(new Event("submit", { cancelable: true }));
    await settle();
  };
  return { node, calls, send };
}

describe("start screen", () => {
  beforeEach(() => createTestDOM());

  it("starts without a project in a folder of the session's own, never the folder PiG Roam runs in", async () => {
    const { node, calls, send } = start();
    assert.match(node.querySelector("[data-coding-start-places]").textContent, /^Work\s*without a project/);
    await settle();
    await send("hello");
    assert.equal(calls.made[0].scratch, true);
    assert.equal(calls.made[0].cwd, undefined);
    assert.equal(calls.sent[0].cwd, "/data/scratch/chat-1");
  });

  it("heads the page with PiG's pig, never the letter π", () => {
    const { node } = start();
    const mark = node.querySelector(".pgc-start-mark");
    assert.equal(mark.querySelector("img").getAttribute("src"), "/logo.png");
    assert.equal(mark.textContent, "");
  });

  it("sends nothing when the page takes the words for itself", async () => {
    const { node, calls, send } = start();
    await settle();
    const taken = [];
    const take = (event) => { taken.push(event.detail); if (event.detail === "/pigsayhi") event.preventDefault(); };
    addEventListener("pig-roam:typed", take);
    try {
      await send(" /pigsayhi ");
      assert.deepEqual([calls.made, calls.sent], [[], []]);
      assert.equal(node.querySelector("[data-coding-start-input]").value, "");
      await send("/pigsayhi there");
      assert.equal(calls.sent[0].text, "/pigsayhi there");
      assert.deepEqual(taken, ["/pigsayhi", "/pigsayhi there"]);
    } finally {
      removeEventListener("pig-roam:typed", take);
    }
  });

  it("works on the project picked, and × starts over with none", async () => {
    const { node, calls, send } = start();
    assert.equal(node.querySelector("[data-coding-start-reset]"), null);
    node.querySelector("[data-coding-where]").click();
    assert.ok(node.querySelector('[data-coding-where-place="pi"]').textContent.includes("No project"));
    node.querySelector('[data-coding-where-place="/w/a"]').click();
    assert.ok(node.querySelector("[data-coding-start-places]").textContent.includes("Work on"));
    node.querySelector("[data-coding-start-reset]").click();
    assert.equal(node.querySelector("[data-coding-where]").dataset.codingWhere, "pi");
    node.querySelector("[data-coding-where]").click();
    node.querySelector('[data-coding-where-place="/w/a"]').click();
    await send("hello");
    assert.equal(calls.made[0].cwd, "/w/a");
    assert.equal(calls.made[0].scratch, undefined);
  });

  it("opens a folder by its path, and says why one can't be", async () => {
    const { node } = start({
      async selectProject(path) {
        if (path !== "/w/b") throw new Error("not a folder");
        return path;
      },
    });
    node.querySelector("[data-coding-where]").click();
    node.querySelector("[data-coding-where-folder]").click();
    const path = node.querySelector("[data-coding-where-path]");
    const enter = async (value) => {
      path.value = value;
      path.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", cancelable: true }));
      await settle();
    };
    await enter("/nope");
    assert.ok(node.querySelector("[data-coding-start-places]").textContent.includes("not a folder"));
    await enter("/w/b");
    assert.equal(node.querySelector("[data-coding-where]").dataset.codingWhere, "/w/b");
  });

  it("starts with the Session defaults' model, unless another is picked", async () => {
    const first = start();
    await settle();
    assert.equal(first.node.querySelector("[data-coding-start-model]").textContent, "two (fake)");
    await first.send("hello");
    assert.equal(first.calls.sent[0].model, "fake/two");
    assert.deepEqual(first.calls.models, ["fake/two"]);

    let answer;
    const late = start({ apiFetch: () => new Promise((done) => { answer = done; }) });
    late.node.querySelector("[data-coding-start-model]").click();
    late.node.querySelector('[data-coding-start-model-option="fake/one"]').click();
    answer({ models: MODELS, defaultModel: "fake/two" });
    await settle();
    await late.send("hello");
    assert.equal(late.calls.sent[0].model, "fake/one");
  });

  it("sends the files with the message, once each however often it is sent", async () => {
    let refuse = true;
    const { node, calls, send } = start({
      async sendPrompt(text, o) {
        calls.sent.push(o);
        if (refuse) throw new Error("refused");
      },
    });
    const input = node.querySelector('input[type="file"]') ?? node.querySelectorAll("input")[0];
    Object.defineProperty(input, "files", { value: [{ name: "a.txt" }, { name: "b.txt" }], configurable: true });
    input.dispatchEvent(new Event("change"));
    node.querySelector("[data-coding-start-files]").querySelectorAll("button")[1].click();
    await send("read it");
    assert.ok(node.querySelector("[data-coding-start-files]").textContent.includes("a.txt"));
    refuse = false;
    await send("read it");
    assert.deepEqual(calls.uploads, ["a.txt"]);
    assert.deepEqual(calls.sent[1].attachments.map((a) => a.id), ["up-a.txt"]);
    assert.equal(node.querySelector("[data-coding-start-files]").hidden, true);
  });

  it("offers the tour to those who have it", () => {
    assert.equal(start().node.querySelector("[data-onboarding-show-around]"), null);
    assert.ok(start({ getViews: () => [{ id: "gui-onboarding-tour" }] }).node.querySelector("[data-onboarding-show-around]"));
  });

  it("words a model as its name and whose it is", () => {
    assert.deepEqual(modelWords({ id: "fake/fake-1" }), { name: "fake-1", provider: "fake" });
    assert.deepEqual(modelWords({ id: "x/y", name: "Y", provider: "x", providerName: "X Inc" }), { name: "Y", provider: "X Inc" });
    assert.deepEqual(modelWords({ id: "plain" }), { name: "plain", provider: "" });
  });

  it("keeps the place picked while the models behind it change, and New starts over", async () => {
    let state = { cwd: "/launch", models: MODELS, activeModel: "fake/one", durableConversations: [], sessions: [] };
    let changed = () => {};
    const shell = createMockShell({
      getState: () => state,
      subscribe: (fn) => { changed = () => fn(state); return () => {}; },
      listProjects: async () => [{ path: "/w/a", name: "a" }, { path: "/launch", name: "launch", unopened: true }],
      apiFetch: async () => ({}),
    });
    const mount = document.createElement("div");
    document.body.appendChild(mount);
    const app = mountCodingApp(mount, shell);
    await settle();
    mount.querySelector("[data-coding-where]").click();
    assert.ok(mount.querySelector('[data-coding-where-place="/launch"]'), "the folder PiG Roam runs in is still offered");
    mount.querySelector('[data-coding-where-place="/w/a"]').click();
    mount.querySelector("[data-coding-start-input]").value = "half a tho";
    state = { ...state, models: [...MODELS, { id: "fake/three" }] };
    changed();
    assert.equal(mount.querySelector("[data-coding-where]").dataset.codingWhere, "/w/a");
    assert.equal(mount.querySelector("[data-coding-start-input]").value, "half a tho");
    mount.querySelector("[data-coding-new]").click();
    assert.equal(mount.querySelector("[data-coding-where]").dataset.codingWhere, "pi");
    app.dispose();
  });

  it("lists neither the launch folder nor a session's own folder as a project", async () => {
    const state = {
      cwd: "/data/scratch/chat-1",
      models: [],
      sessions: [{ path: "s", cwd: "/data/scratch/chat-1", title: "x" }],
      durableConversations: [{ id: "c1", title: "x", cwd: "/data/scratch/chat-1", scratch: true, updatedAt: 1 }],
    };
    const store = createRailStore(createMockShell({
      getState: () => state,
      listProjects: async () => [{ path: "/launch", name: "launch", unopened: true }, { path: "/w/a", name: "a" }],
      apiFetch: async () => ({}),
    }), { onChange() {}, onSelectTarget() {}, onOpenSettings() {} });
    await store.loadAsync();
    assert.deepEqual(store.placesList().map((p) => p.workspace), ["pi", "/w/a", "/launch"]);
    assert.ok(!JSON.stringify(store.model.level("pi")).includes('"/launch"'));
    assert.ok(JSON.stringify(store.model.level("pi")).includes('"c1"'));
  });

  it("rejects files larger than ATTACH_MAX without uploading them", async () => {
    const { node, calls, send } = start();
    const input = node.querySelector('input[type="file"]');
    Object.defineProperty(input, "files", {
      value: [
        { name: "huge.bin", size: ATTACH_MAX + 1, type: "application/octet-stream" },
        { name: "ok.txt", size: 4, type: "text/plain" },
      ],
      configurable: true,
    });
    input.dispatchEvent(new Event("change"));
    const errEl = node.querySelector("[data-coding-start-error]");
    assert.equal(errEl.hidden, false);
    assert.ok(errEl.textContent.includes("huge.bin"));
    assert.ok(!node.querySelector("[data-coding-start-files]").textContent.includes("huge.bin"));
    assert.ok(node.querySelector("[data-coding-start-files]").textContent.includes("ok.txt"));
    await send("check");
    assert.deepEqual(calls.uploads, ["ok.txt"]);
  });
});
