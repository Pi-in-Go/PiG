// SPDX-License-Identifier: MIT
// Provider sign-in attempts: which one is shown, polled and cancelled when requests overlap.
import { afterAll, afterEach, beforeEach, expect, test } from "bun:test";
import { createTestDOM } from "../dom_test_helper.mjs";
import { renderModelPicker } from "./model_picker.ts";
import { renderProvidersSuitePanel } from "./provider_settings.ts";
import { renderMySignInsPanel, renderSignInForm } from "./sign_in_form.ts";

const saved = Object.getOwnPropertyDescriptor(globalThis, "document");
const realTimers = [globalThis.setTimeout, globalThis.clearTimeout];
let timers;
beforeEach(() => {
  createTestDOM();
  timers = new Map();
  let next = 0;
  globalThis.setTimeout = (fn) => { timers.set(++next, fn); return next; };
  globalThis.clearTimeout = (id) => { timers.delete(id); };
});
afterEach(() => { [globalThis.setTimeout, globalThis.clearTimeout] = realTimers; });
afterAll(() => {
  if (saved) Object.defineProperty(globalThis, "document", saved);
  else delete globalThis.document;
});

const flush = async () => { for (let i = 0; i < 25; i++) await Promise.resolve(); };
const httpError = (status) => Object.assign(new Error(`HTTP ${status}`), { status });
const isInside = (root, node) => { while (node && node !== root) node = node.parentNode; return node === root; };

// A server whose start, poll and answer responses arrive when the test says so.
// A response holds the attempt as it was when the server handled the request.
function mountSuite() {
  const attempts = [];
  const calls = [];
  const view = (a) => ({
    attempt: a.id, flow: a.flow, method: "oauth", status: a.status, notices: [],
    prompt: a.status === "working" && !a.answered ? { prompt: "p1", type: "text", message: "Code" } : null,
  });
  const send = (kind, attempt) => new Promise((resolve, reject) => {
    const reply = view(attempt);
    calls.push({ kind, attempt, reply, open: true, resolve: () => resolve(reply), reject });
  });
  const flow = (id) => ({ id, name: id, signedIn: false, source: "", methods: [{ method: "oauth", label: "Sign in" }] });
  const api = {
    getProvidersConfig: async () => ({ defaultModel: "", defaultThinking: "", defaultHarness: "", slots: {} }),
    fetchDetectedProviders: async () => [],
    fetchModels: async () => ({ models: [], count: 0, defaultModel: "" }),
    listSecrets: async () => ({ secrets: [], backend: "", count: 0 }),
    setSecret: async (key) => ({ ok: true, key, maskedValue: "*" }),
    fetchProviderSetups: async () => ({ providers: [], apis: [] }),
    fetchOAuthFlows: async () => ({ providers: [flow("anthropic"), flow("openai-codex")] }),
    startOAuthAttempt: (provider) => {
      const attempt = { id: `s${attempts.length + 1}`, flow: provider, status: "working", answered: false };
      attempts.push(attempt);
      return send("start", attempt);
    },
    getOAuthAttempt: (id) => send("poll", attempts.find((a) => a.id === id)),
    answerOAuthPrompt: (id) => {
      const attempt = attempts.find((a) => a.id === id);
      attempt.answered = true;
      return send("answer", attempt);
    },
    cancelOAuthAttempt: async (id) => {
      const attempt = attempts.find((a) => a.id === id);
      attempt.deletes = (attempt.deletes ?? 0) + 1;
      if (attempt.status === "working") attempt.status = "ended";
      return { ok: true, cancelled: true, attempt: id, status: "ended" };
    },
  };
  const host = document.createElement("div");
  document.body.append(host);
  const dispose = renderProvidersSuitePanel(host, api);
  const settle = (call, error) => {
    call.open = false;
    if (error) call.reject(error);
    else call.resolve();
    return flush();
  };
  return {
    host, api, attempts, calls, dispose, settle,
    start: (id) => { const b = host.querySelector(`[data-oauth-start="${id}"]`); b.focus(); b.click(); return flush(); },
    tick: () => { const [id, fn] = [...timers][0]; timers.delete(id); fn(); return flush(); },
    sheet: () => host.querySelector("[data-oauth-active-sheet]")?.getAttribute("data-oauth-active-sheet") ?? "",
    status: () => host.querySelector("[data-providers-attempt]")?.getAttribute("data-providers-attempt") ?? "",
    input: () => host.querySelector("[data-providers-prompt]"),
    answer: (value = "v") => {
      const input = host.querySelector("[data-providers-prompt]");
      input.value = value;
      input.closest("form").dispatchEvent(new Event("submit"));
      return flush();
    },
    close: () => { host.querySelector("[data-oauth-sheet-close]").click(); return flush(); },
    repaint: () => {
      host.querySelector("[data-secret-key-input]").value = "K";
      host.querySelector("[data-secret-value-input]").value = "V";
      host.querySelector("[data-secret-save]").closest("form").dispatchEvent(new Event("submit"));
      return flush();
    },
  };
}
async function working() {
  const s = mountSuite();
  await flush();
  await s.start("anthropic");
  await s.settle(s.calls[0]);
  return s;
}

test("the provider chosen last is shown when an earlier start answers last, and the earlier one is cancelled", async () => {
  const s = mountSuite();
  await flush();
  await s.start("anthropic");
  await s.start("openai-codex");
  await s.settle(s.calls[1]);
  await s.settle(s.calls[0]);
  expect(s.sheet()).toBe("openai-codex");
  expect(s.attempts.map((a) => a.status)).toEqual(["ended", "working"]);
});

test("a second click on the same sign-in starts one attempt", async () => {
  const s = mountSuite();
  await flush();
  await s.start("anthropic");
  await s.start("anthropic");
  expect(s.attempts).toHaveLength(1);
});

test("an attempt that starts after the panel closed is cancelled", async () => {
  const s = mountSuite();
  await flush();
  await s.start("anthropic");
  s.dispose();
  await s.settle(s.calls[0]);
  expect(s.attempts[0].status).toBe("ended");
  expect(timers.size).toBe(0);
});

test("a poll sent before the answer does not ask the question again", async () => {
  const s = await working();
  await s.tick();
  await s.answer();
  await s.settle(s.calls[2]);
  expect(s.input()).toBeNull();
  await s.settle(s.calls[1]);
  expect(s.input()).toBeNull();
  expect(timers.size).toBe(1);
});

test("an answer that returns after another provider was chosen leaves that one alone", async () => {
  const s = await working();
  await s.answer();
  await s.start("openai-codex");
  await s.settle(s.calls[2]);
  await s.settle(s.calls[1]);
  await s.tick();
  expect(s.sheet()).toBe("openai-codex");
  expect(s.calls.at(-1).attempt.id).toBe("s2");
});

test("polling goes on after a failed request, and an expired attempt offers a new try", async () => {
  const s = await working();
  await s.tick();
  await s.settle(s.calls[1], new Error("network down"));
  expect(s.host.querySelector("[data-oauth-error]").textContent).toContain("network down");
  expect(timers.size).toBe(1);
  await s.tick();
  await s.settle(s.calls[2]);
  expect(s.host.querySelector("[data-oauth-error]")).toBeNull();
  await s.tick();
  await s.settle(s.calls[3], httpError(404));
  expect(s.status()).toBe("ended");
  expect(s.host.querySelector("[data-providers-retry]")).not.toBeNull();
  expect(timers.size).toBe(0);
});

test("saving something else on the page keeps the sign-in and what is typed in it", async () => {
  const s = await working();
  const input = s.input();
  input.value = "half a code";
  input.focus();
  await s.repaint();
  expect(s.attempts[0].status).toBe("working");
  expect(s.input()).toBe(input);
  expect(s.input().value).toBe("half a code");
  expect(document.activeElement).toBe(input);
});

test("a refresh gives the focus back unless the user moved it", async () => {
  for (const moved of [false, true]) {
    const s = mountSuite();
    const other = document.createElement("button");
    document.body.append(other);
    await flush();
    s.host.querySelector("[data-providers-refresh]").focus();
    s.host.querySelector("[data-providers-refresh]").click();
    if (moved) other.focus();
    await flush();
    expect(document.activeElement).toBe(moved ? other : s.host.querySelector("[data-providers-refresh]"));
    s.dispose();
  }
});

test("closing the sign-in returns the focus to its button, and a failed start leaves no dead form", async () => {
  const s = await working();
  s.host.querySelector("[data-oauth-sheet-close]").focus();
  await s.close();
  expect(document.activeElement).toBe(s.host.querySelector('[data-oauth-start="anthropic"]'));
  await s.start("anthropic");
  await s.settle(s.calls[1]);
  await s.start("openai-codex");
  await s.settle(s.calls[2], new Error("no route"));
  expect(s.sheet()).toBe("");
  expect(s.host.querySelector("[data-oauth-error]").textContent).toContain("no route");
});

const form = (more = {}) => {
  const host = document.createElement("div");
  document.body.append(host);
  const attempt = {
    attempt: "s1", flow: "x", method: "oauth", status: "working", notices: [],
    prompt: { prompt: "p1", type: "secret", message: "Key" },
  };
  const ctrl = renderSignInForm(host, { flow: "x", name: "X", flows: [{ flow: "x", methods: [{ method: "oauth", label: "O" }] }], attempt, ...more });
  return { host, ctrl, attempt };
};

test("a notice that arrives while a code is typed keeps the field, its text and the focus", () => {
  const { host, ctrl, attempt } = form();
  const input = host.querySelector("[data-providers-prompt]");
  input.value = "sk-1";
  input.focus();
  host.querySelector("[data-providers-show]").click();
  ctrl.update({ attempt: { ...attempt, notices: [{ type: "progress", message: "Waiting" }] } });
  const after = host.querySelector("[data-providers-prompt]");
  expect([after.value, after.type]).toEqual(["sk-1", "text"]);
  expect(isInside(host, document.activeElement)).toBe(true);
  expect(document.activeElement).toBe(after);
  ctrl.update({ attempt: { ...attempt, prompt: { prompt: "p2", type: "secret", message: "Key" } } });
  expect(host.querySelector("[data-providers-prompt]").value).toBe("");
  expect(document.activeElement).toBe(host.querySelector("[data-providers-prompt]"));
});

test("a question is answered once and a retry starts once, however often they are pressed", async () => {
  const sent = [];
  const never = new Promise(() => {});
  const a = form({ onAnswer: (...args) => { sent.push(args); return never; } });
  a.host.querySelector("[data-providers-prompt]").value = "v";
  for (let i = 0; i < 2; i++) a.host.querySelector("form").dispatchEvent(new Event("submit"));
  expect(sent).toHaveLength(1);
  const starts = [];
  const b = form({ onStart: (...args) => { starts.push(args); return never; } });
  b.ctrl.update({ attempt: { ...b.attempt, status: "ended", prompt: null } });
  for (let i = 0; i < 2; i++) b.host.querySelector("[data-providers-retry]").click();
  expect(starts).toHaveLength(1);
});

test("a sign-in is revoked once, and a failed revoke keeps the list", async () => {
  const revoked = [];
  let fail;
  const host = document.createElement("div");
  renderMySignInsPanel(host, {
    listMySignIns: async () => ({ rows: [{ id: "a", label: "Laptop", provider: "x", kind: "k" }], ownSignIn: "" }),
    revokeMySignIn: (id) => { revoked.push(id); return new Promise((_, no) => { fail = no; }); },
  });
  await flush();
  host.querySelector('[data-sign-in-revoke="a"]').click();
  const confirm = document.querySelector('[data-sign-in-revoke-confirm="a"]').closest("form");
  for (let i = 0; i < 2; i++) confirm.dispatchEvent(new Event("submit"));
  expect(revoked).toEqual(["a"]);
  fail(new Error("busy"));
  await flush();
  expect(host.querySelector("[data-auth-error]").textContent).toContain("busy");
  expect(host.querySelector('[data-sign-in-id="a"]')).not.toBeNull();
});

test("the model picker takes the focus when it opens and gives it back when it closes", () => {
  const host = document.createElement("div");
  document.body.append(host);
  const models = [{ provider: "p", name: "P", providerName: "P", models: [{ model: "m", name: "M", reasoning: true }] }];
  const ctrl = renderModelPicker(host, { models, value: null, onChange: (value) => ctrl.update({ value }) });
  const at = (attr) => host.querySelector(`[${attr}]`);
  for (const leave of [
    () => at("data-providers-search").dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" })),
    () => at("data-providers-model").click(),
  ]) {
    at("data-providers-model-trigger").focus();
    at("data-providers-model-trigger").click();
    expect(document.activeElement).toBe(at("data-providers-search"));
    leave();
    expect(document.activeElement).toBe(at("data-providers-model-trigger"));
  }
  const level = at("data-providers-thinking");
  level.focus();
  level.value = "high";
  level.dispatchEvent(new Event("change"));
  expect(document.activeElement).toBe(at("data-providers-thinking"));
});

test("every order of starts, answers, polls, failures and closing keeps one live attempt, up to the bound", async () => {
  const DEPTH = 7;
  const seen = new Set();
  let frontier = [[]];
  let sequences = 0;
  const run = async (trace) => {
    timers.clear();
    createTestDOM();
    const s = mountSuite();
    await flush();
    let want = ""; // The attempt the user is looking at, or the start they wait for.
    let gone = false;
    let failures = 0;
    const known = new Set(); // Attempts whose start has returned to the browser.
    for (const [op, arg, error] of trace) {
      if (op === "start") { const n = s.attempts.length; await s.start(arg); if (s.attempts.length > n) want = s.attempts.at(-1).id; }
      if (op === "answer") await s.answer();
      if (op === "close") { want = ""; await s.close(); }
      if (op === "repaint") await s.repaint();
      if (op === "tick") await s.tick();
      if (op === "finish") s.attempts[arg].status = "done";
      if (op === "dispose") { s.dispose(); gone = true; want = ""; await flush(); }
      if (op === "settle") {
        const call = s.calls[arg];
        if (call.kind === "start" && error) { call.attempt.status = "never"; if (want === call.attempt.id) want = ""; }
        if (call.kind === "start" && !error) known.add(call.attempt.id);
        if (call.kind === "poll") failures = error === 500 ? failures + 1 : 0;
        call.failed = Boolean(error);
        if (error === 404) call.attempt.status = "forgotten";
        await s.settle(call, error && httpError(error));
      }
    }
    const open = s.calls.filter((c) => c.open);
    const fail = (why) => { throw new Error(`${why}: ${JSON.stringify(trace)}`); };
    const starting = open.some((c) => c.kind === "start" && c.attempt.id === want);
    if (timers.size > 1) fail("two poll chains");
    if (gone && timers.size) fail("polling after the panel closed");
    for (const a of s.attempts) {
      if (a.status === "working" && known.has(a.id) && a.id !== want) fail(`attempt ${a.id} was left running`);
      if (a.deletes && a.id === want) fail(`the wanted attempt ${a.id} was cancelled`);
      if (a.deletes > 1) fail(`attempt ${a.id} was cancelled twice`);
    }
    if (!gone && !starting) {
      const shown = s.sheet();
      const wanted = s.attempts.find((a) => a.id === want);
      if (shown !== (wanted?.flow ?? "")) fail(`shows "${shown}" for ${want || "nothing"}`);
      const answered = s.calls.some((c) => c.kind === "answer" && c.attempt === wanted && !c.open && !c.failed);
      if (wanted && answered && s.input()) fail("asks an answered question");
      if (wanted && s.status() === "working" && !timers.size && !open.some((c) => c.kind !== "start" && c.attempt === wanted)) fail("nothing refreshes the shown attempt");
    }
    const state = JSON.stringify([want, gone, failures, [...known], s.sheet(), s.status(), !!s.input(), timers.size,
      s.attempts.map((a) => [a.flow, a.status, a.answered]), open.map((c) => [c.kind, c.attempt.id, c.reply.status, !!c.reply.prompt])]);
    const next = [];
    if (!gone) {
      if (s.attempts.length < 3) next.push(["start", "anthropic"], ["start", "openai-codex"]);
      if (s.input()) next.push(["answer"]);
      if (s.sheet()) next.push(["close"], ["repaint"]);
      next.push(["dispose"]);
    }
    if (timers.size) next.push(["tick"]);
    s.attempts.forEach((a, i) => { if (a.answered && a.status === "working") next.push(["finish", i]); });
    s.calls.forEach((c, i) => {
      if (!c.open) return;
      next.push(["settle", i], ["settle", i, 500]);
      if (c.kind === "poll") next.push(["settle", i, 404]);
    });
    if (!gone) s.dispose();
    return { state, next };
  };
  for (let depth = 0; depth <= DEPTH; depth++) {
    const level = [];
    for (const trace of frontier) {
      sequences++;
      const { state, next } = await run(trace);
      if (seen.has(state)) continue;
      seen.add(state);
      for (const op of next) level.push([...trace, op]);
    }
    frontier = level;
  }
  console.log(`provider sign-in: ${seen.size} states, ${sequences} sequences, depth ${DEPTH}`);
  expect(seen.size).toBeGreaterThan(500);
}, 30000);
