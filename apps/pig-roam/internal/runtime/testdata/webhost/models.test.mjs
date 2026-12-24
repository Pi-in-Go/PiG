// SPDX-License-Identifier: MIT
// A chat's model is its own; a new one starts on what Session defaults say (upstream apps/p4 sessions).
import assert from "node:assert/strict";
import test from "node:test";
import { createWorld, settle } from "./harness.mjs";

function world(stored) {
  const server = { fallback: "acme/default", patched: [], made: [], chats: [{ id: "a", title: "A", model: "acme/a" }, { id: "b", title: "B", model: "acme/b" }, { id: "old", title: "Old" }] };
  const patch = (id) => ({ init }) => {
    const { model } = JSON.parse(init.body);
    server.patched.push([id, model]);
    server.chats = server.chats.map((c) => (c.id === id ? { ...c, model } : c));
    return { conversation: server.chats.find((c) => c.id === id) };
  };
  const routes = {
    ...Object.fromEntries(["runtime", "fleet", "sessions", "providers", "preferences", "session/permissions", "workspace/files", "workspace/prompt-sources", "workspace/diff", "mcp/servers", "skills", "runs", "system/resources"].map((p) => ["/api/" + p, {}])),
    "/api/models": () => ({ models: ["default", "next", "a", "b", "c"].map((m) => ({ id: "acme/" + m, name: m })), defaultModel: server.fallback }),
    "/api/durable/conversations": ({ init }) => {
      if (init.method !== "POST") return { conversations: server.chats };
      const made = { id: "n" + server.made.length, title: "", model: JSON.parse(init.body).model || server.fallback };
      server.made.push(made.model);
      server.chats = [...server.chats, made];
      return { conversation: made };
    },
  };
  for (const id of ["a", "b", "old", "n0", "n1"]) {
    routes["/api/durable/conversations/" + id] = patch(id);
    routes["/api/durable/conversations/" + id + "/entries"] = { entries: [] };
  }
  const w = createWorld({ stored, url: "http://roam.test/#/coding", routes });
  return { w, server, model: () => w.shell.getState().activeModel };
}

test("a model picked in one chat stays there, and a new chat starts on the default", async () => {
  const { w, server, model } = world({ "pig-roam.model": "acme/c" });
  await w.shell.refreshData();
  assert.equal(model(), "acme/default", "the browser's last pick is not the default");
  await w.shell.selectDurableConversation("a");
  assert.equal(model(), "acme/a");
  w.shell.setModel("acme/c");
  await settle(3);
  assert.deepEqual(server.patched, [["a", "acme/c"]]);
  await w.shell.selectDurableConversation("b");
  assert.equal(model(), "acme/b");
  await w.shell.selectDurableConversation("a");
  assert.equal(model(), "acme/c");
  await w.shell.selectDurableConversation("old");
  assert.equal(model(), "acme/default", "a chat from before models were kept");
  // The default was changed since the page was loaded; the server knows.
  server.fallback = "acme/next";
  await w.shell.selectDurableConversation("a");
  await w.shell.createDurableConversation();
  assert.deepEqual(server.made, ["acme/next"]);
  assert.equal(model(), "acme/next");
  await w.shell.createDurableConversation({ model: "acme/b" });
  assert.deepEqual(server.made, ["acme/next", "acme/b"]);
  assert.equal(model(), "acme/b");
  w.shell.setModel("acme/b");
  await settle(3);
  assert.equal(server.patched.length, 1, "the chat has it already");
});

test("a pick made before there is a chat is the chat's", async () => {
  const { w, server, model } = world();
  await w.shell.refreshData();
  w.shell.setModel("acme/c");
  await w.shell.refreshData();
  assert.equal(model(), "acme/c", "a refresh keeps it");
  await w.shell.createDurableConversation();
  assert.deepEqual(server.made, ["acme/c"]);
  await w.shell.createDurableConversation();
  assert.deepEqual(server.made, ["acme/c", "acme/default"], "once");
});

test("a refresh that began before a pick does not undo it", async () => {
  const { w, model } = world();
  await w.shell.refreshData();
  await w.shell.selectDurableConversation("a");
  const refreshed = w.shell.refreshData();
  w.shell.setModel("acme/c");
  await refreshed;
  assert.equal(model(), "acme/c");
  await settle(3);
  assert.equal(model(), "acme/c");
});
