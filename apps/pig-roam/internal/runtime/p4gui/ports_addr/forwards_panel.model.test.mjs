// SPDX-License-Identifier: MIT
// Drives the shipped port forward panel through every order of clicks and answers up to a bound. The server answers a
// request with what was true when it arrived; answers can reach the page in any order.
import { expect, test } from "bun:test";
import { createTestDOM } from "../dom_test_helper.mjs";
import { createAddressPanel } from "./address_panel.ts";
import { createForwardsPanel } from "./forwards_panel.ts";

const settle = async () => { for (let i = 0; i < 6; i++) await Promise.resolve(); };
const refused = () => Object.assign(new Error("HTTP 401"), { status: 401 });
const forward = (id, localPort) => ({
  id, name: id, localHost: "127.0.0.1", localPort, targetPort: localPort, url: `http://127.0.0.1:${localPort}/`,
  public: false, openedBy: "person", probed: false,
});

function world() {
  createTestDOM();
  const w = { live: [forward("pf_a", 3000)], requests: [], made: 0, signedIn: true, disposed: false, ever: 0 };
  const ask = (name, act) => new Promise((resolve, reject) => {
    let answer, error;
    if (w.broken && name !== "list") {
      w.broken = false;
      error = Object.assign(new Error("HTTP 500"), { status: 500 });
    } else if (w.signedIn) {
      try { act(); answer = { forwards: [...w.live] }; } catch (err) { error = err; }
    } else error = refused();
    w.requests.push({ name: `${name}:${error ? error.message : answer.forwards.map((f) => f.id)}`, list: name === "list", refused: error?.status === 401,
      reply: () => (error ? reject(error) : resolve(answer)) });
  });
  const api = {
    listForwards: () => ask("list", () => {}),
    createForward: (req) => ask("create", () => { w.live = [...w.live, forward(`pf_${++w.made}`, req.localPort)]; }),
    deleteForward: (id) => ask(`delete ${id}`, () => { w.live = w.live.filter((f) => f.id !== id); }),
  };
  const box = document.createElement("div");
  document.body.append(box);
  w.panel = createForwardsPanel(box, api);
  w.$ = (sel) => box.querySelector(sel);
  w.ids = () => box.querySelectorAll("[data-gpa-forward-id]").map((n) => n.getAttribute("data-gpa-forward-id"));
  return w;
}

function moves(w) {
  const out = w.requests.map((r, i) => [`reply ${r.name}`, () => { w.requests.splice(i, 1); r.reply(); }]);
  if (w.disposed) return out;
  if (w.requests.filter((r) => r.list).length < 2) out.push(["refresh", () => void w.panel.refresh()]);
  const submit = w.$("[data-gpa-create-submit]");
  if (w.made < 1 && !submit.disabled) out.push(["create", () => {
    const port = w.$('[data-gpa-input="localPort"]');
    port.value = "4000";
    port.dispatchEvent(new Event("input"));
    w.$("[data-gpa-create-form]").dispatchEvent(new Event("submit"));
  }]);
  const stop = w.$("[data-gpa-stop]");
  const yes = w.$("[data-gpa-confirm-yes]");
  if (stop && !stop.disabled && !yes) out.push(["stop", () => stop.click()]);
  if (yes && !yes.disabled) out.push(["confirm", () => yes.click()], ["cancel", () => w.$("[data-gpa-confirm-cancel]").click()]);
  if (w.signedIn && w.broken === undefined) out.push(["break the next change", () => { w.broken = true; }]);
  if (w.signedIn) out.push(["sign out", () => { w.signedIn = false; }]);
  out.push(["dispose", () => { w.disposed = true; w.panel.dispose(); }]);
  return out;
}

const look = (w) => JSON.stringify([
  w.live.map((f) => f.id), w.requests.map((r) => r.name), w.made, w.signedIn, String(w.broken), w.disposed, w.ids(),
  w.$("[data-gpa-refresh]").disabled, w.$("[data-gpa-create-submit]").disabled, Boolean(w.$("[data-gpa-confirm-yes]")),
  w.$("[data-gpa-error]")?.textContent, w.$("[data-gpa-status]")?.textContent,
]);

test("every order of list, create and delete answers up to eight ends on the server's list", async () => {
  let runs = 0;
  const run = async (route) => {
    runs++;
    const w = world();
    await settle();
    let locked = false;
    const names = [];
    const step = async (name, act) => {
      names.push(name);
      const before = w.$("[data-gpa-panel]").textContent;
      act();
      await settle();
      if (w.disposed && name !== "dispose" && w.$("[data-gpa-panel]").textContent !== before) throw new Error(`a disposed panel changed after ${names}`);
      if (w.disposed) return;
      const adding = w.$("[data-gpa-create-submit]").textContent !== "Add forward";
      const now = locked ? w.$("[data-gpa-input]").disabled : w.$("[data-gpa-input]").disabled && !adding;
      if (now && w.ids().length) throw new Error(`forwards are shown while signed out after ${names}`);
      if (locked && !now && !name.startsWith("reply list")) throw new Error(`an older answer unlocked the panel after ${names}`);
      locked = now;
    };
    for (const index of route) await step(...moves(w)[index]);
    const result = { key: look(w), next: moves(w).length };
    for (let i = 0; w.requests.length; i++) {
      if (i > 20) throw new Error(`requests never end after ${names}`);
      const [r] = w.requests.splice(0, 1);
      await step(`reply ${r.name}`, r.reply);
    }
    if (!w.disposed) {
      const alert = w.$("[data-gpa-error]")?.textContent ?? "";
      if (w.$("[data-gpa-refresh]").disabled) throw new Error(`the panel loads forever after ${names}`);
      if (!alert.includes("401") && w.signedIn && w.ids().join() !== w.live.map((f) => f.id).join()) {
        throw new Error(`the panel shows [${w.ids()}], the server has [${w.live.map((f) => f.id)}] after ${names}`);
      }
      w.panel.dispose();
    }
    return result;
  };
  const seen = new Set([(await run([])).key]);
  let frontier = [[]];
  for (let depth = 0; depth < 8; depth++) {
    const next = [];
    for (const route of frontier) {
      const { next: count } = await run(route);
      for (let i = 0; i < count; i++) {
        const { key } = await run([...route, i]);
        if (seen.has(key)) continue;
        seen.add(key);
        next.push([...route, i]);
      }
    }
    frontier = next;
  }
  console.log(`port forwards: ${seen.size} states, ${runs} runs`);
  expect(seen.size).toBeGreaterThan(300);
}, 30000);

test("a list that arrives leaves the field being typed in, and Stop moves the focus to its question", async () => {
  const w = world();
  const port = w.$('[data-gpa-input="localPort"]');
  port.focus();
  port.value = "40";
  port.dispatchEvent(new Event("input"));
  w.requests.shift().reply();
  await settle();
  expect(w.$('[data-gpa-input="localPort"]')).toBe(port);
  expect(port.value).toBe("40");
  w.$("[data-gpa-stop]").focus();
  w.$("[data-gpa-stop]").click();
  expect(document.activeElement).toBe(w.$("[data-gpa-confirm-cancel]"));
  document.activeElement.click();
  expect(document.activeElement).toBe(w.$("[data-gpa-stop]"));
});

test("an older address answer never replaces a newer one", async () => {
  createTestDOM();
  const answers = [];
  const api = {
    getHealth: () => new Promise((resolve) => answers.push(resolve)),
    getSystemResources: async () => null,
  };
  const box = document.createElement("div");
  const panel = createAddressPanel(box, api);
  void panel.refresh();
  answers[1]({ ok: true, version: "new" });
  await settle();
  answers[0]({ ok: true, version: "old" });
  await settle();
  expect(box.textContent).toContain("new");
  expect(box.textContent).not.toContain("old");
});
