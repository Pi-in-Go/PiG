// SPDX-License-Identifier: MIT
// The classic transcript plugin, loaded as its own script into the shipped host.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { compileFunction } from "node:vm";
import { createWorld, settle } from "./harness.mjs";

const source = readFileSync(process.env.WEB_HOST_TRANSCRIPT, "utf8");

for (const moved of [false, true]) {
  test(moved ? "a finished run leaves the person in the session they moved to" : "a finished run reloads its own session", async () => {
    const loads = [];
    let finish;
    const w = createWorld({
      url: "http://roam.test/#/coding",
      routes: {
        "/api/durable/conversations": { conversations: [{ id: "a", title: "A" }, { id: "b", title: "B" }] },
        "/api/durable/conversations/a/entries": () => { loads.push("a"); return { entries: [] }; },
        "/api/durable/conversations/b/entries": () => { loads.push("b"); return { entries: [] }; },
      },
    });
    const fetched = globalThis.fetch;
    globalThis.fetch = (url, init) => String(url).startsWith("/api/chat/stream")
      ? Promise.resolve(new Response(new ReadableStream({ start(c) { finish = () => c.close(); } })))
      : fetched(url, init);
    w.shell.loadPluginFacet("transcript", "1", compileFunction(source, ["require", "module", "exports"]));
    await settle(3);
    await w.shell.selectDurableConversation("a");
    await settle();
    w.window.dispatchEvent(new CustomEvent("pig-roam:send-prompt", { detail: { prompt: "hello" } }));
    await settle(3);
    assert.ok(finish, "the prompt was not sent");
    if (moved) await w.shell.selectDurableConversation("b");
    loads.length = 0;
    finish();
    await settle(5);
    assert.equal(w.shell.getState().activeDurableId, moved ? "b" : "a");
    assert.deepEqual(loads, moved ? [] : ["a"]);
  });
}
