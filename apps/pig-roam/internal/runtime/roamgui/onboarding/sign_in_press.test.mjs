// SPDX-License-Identifier: MIT
// A provider's sign-in inside its own row on Home (upstream home/provider-choice.tsx over auth/sign-in-press.tsx).
import { afterEach, beforeEach, expect, test } from "bun:test";
import { createMockShell, createTestDOM } from "../dom_test_helper.mjs";
import { renderHome } from "./home.ts";
import { signInPress } from "./sign_in_press.ts";

const kept = ["document", "window", "Event", "KeyboardEvent", "MouseEvent"].map((name) => [name, Object.getOwnPropertyDescriptor(globalThis, name)]);
const OAUTH = { method: "oauth", label: "Sign in with Acme" };
const KEY = { method: "apiKey", label: "Acme API key" };
const settle = async (until = () => false) => {
  for (let i = 0; i < 40 && !until(); i++) await Bun.sleep(1);
};
let tabs;
let presses;

beforeEach(() => {
  const doc = createTestDOM();
  doc.createElementNS = (_, tag) => doc.createElement(tag);
  tabs = [];
  presses = [];
  globalThis.window = doc.createElement("window");
  window.location = { hostname: "localhost" };
  window.open = () => {
    const tab = { location: { href: "about:blank" }, closed: false, close() { tab.closed = true; } };
    tabs.push(tab);
    return tab;
  };
});

afterEach(() => {
  for (const press of presses) press.dispose();
  for (const [name, was] of kept) {
    if (was) Object.defineProperty(globalThis, name, was);
    else delete globalThis[name];
  }
});

/** A server with one sign-in at a time, whose next answers the test puts in `now`. */
function server(first) {
  const calls = [];
  const at = { now: first, calls, id: 0 };
  at.apiFetch = async (path, init) => {
    const method = init?.method ?? "GET";
    calls.push([method, path.replace("/api/providers/oauth/", ""), init?.body && JSON.parse(init.body)]);
    if (path.endsWith("/start")) at.id++;
    const reply = typeof at.now === "function" ? at.now(method, path) : at.now;
    if (reply instanceof Error) throw reply;
    return { attempt: `a${at.id}`, method: "oauth", status: "working", notices: [], prompt: null, ...reply };
  };
  at.said = (method) => calls.filter(([each]) => each === method);
  return at;
}

function row(shell, extra = {}) {
  let done = 0;
  const press = signInPress({ id: "acme", name: "Acme", methods: [OAUTH, KEY], opensTab: true, shell, ways: {}, icon: () => document.createElement("svg"), onDone: () => { done++; }, every: 1, ...extra });
  presses.push(press);
  document.body.append(press.element);
  const root = press.element;
  const find = (selector) => root.querySelector(selector);
  return { press, root, find, head: () => find("[data-roam-action]"), state: () => root.dataset.state, done: () => done };
}

const url = (at) => ({ type: "auth_url", url: `https://acme.test/${at}` });

test("one way starts at once, several open inside the row, and only one row's are open", async () => {
  const shell = server({ notices: [url("a")] });
  const ways = {};
  const one = row(shell, { methods: [KEY], ways });
  const many = row(shell, { ways });
  const more = row(shell, { ways });
  many.head().click();
  expect([many.state(), many.head().getAttribute("aria-expanded"), many.find(".rh-fold").inert]).toEqual(["choosing", "true", false]);
  expect(document.activeElement).toBe(many.find('[data-home-method="oauth"]'));
  more.head().click();
  expect([many.state(), many.find(".rh-fold").inert, more.state()]).toEqual(["rest", true, "choosing"]);
  more.root.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", cancelable: true }));
  expect(more.state()).toBe("rest");
  expect(document.activeElement).toBe(more.head());
  expect(shell.calls).toEqual([]);
  one.head().click();
  expect(shell.calls).toEqual([["POST", "start", { provider: "acme", method: "apiKey" }]]);
});

test("a browser sign-in opens its page in the press's tab, waits beside Cancel, and hands on once signed in", async () => {
  const shell = server({ notices: [url("sign-in")] });
  const it = row(shell);
  it.head().click();
  it.find('[data-home-method="oauth"]').click();
  expect(tabs).toHaveLength(1);
  expect(tabs[0].opener).toBeNull();
  await settle(() => it.state() === "waiting");
  expect(tabs[0].location.href).toBe("https://acme.test/sign-in");
  expect(it.find("[role=status]").textContent).toBe("Waiting for you to sign in…");
  expect(it.find(".rh-steps").children).toHaveLength(0);
  expect(document.activeElement).toBe(it.find("[data-home-cancel]"));
  shell.now = new Error("offline");
  const polls = shell.said("GET").length;
  await settle(() => shell.said("GET").length > polls + 1);
  expect(it.state()).toBe("waiting");
  shell.now = { status: "done", notices: [url("sign-in")] };
  await settle(() => it.done() > 0);
  expect([it.state(), it.done(), it.find("[role=status]").textContent]).toEqual(["done", 1, "Signed in"]);
  it.press.dispose();
  expect(shell.said("DELETE")).toEqual([]);
});

test("the browser way is taken by itself; another waits under Doesn't work? and starts again on it", async () => {
  const options = [{ option: "browser", label: "In this browser" }, { option: "copy_code", label: "With a code" }];
  const shell = server();
  shell.now = (method, path) => {
    if (path.endsWith("/start")) return { prompt: { prompt: `p${shell.id}`, type: "select", message: "How?", options } };
    return { notices: [url("x")], prompt: { prompt: `q${shell.id}`, type: "code", message: "Paste the code" } };
  };
  const it = row(shell);
  it.head().click();
  it.find('[data-home-method="oauth"]').click();
  await settle(() => tabs[0].location.href !== "about:blank");
  expect(shell.said("POST")[1]).toEqual(["POST", "attempts/a1/answer", { prompt: "p1", value: "browser" }]);
  expect(it.find("[data-home-prompt]")).toBeNull();
  it.find("[data-home-help]").click();
  expect(it.find("[data-home-prompt]").getAttribute("aria-label")).toBe("Paste the address you ended up on");
  [...it.find(".rh-steps").querySelectorAll(".rh-way")].find((each) => each.textContent === "With a code").click();
  await settle(() => it.find("[data-home-prompt]")?.getAttribute("aria-label") === "Paste the code");
  expect(shell.said("DELETE")).toEqual([["DELETE", "attempts/a1", undefined]]);
  expect(shell.said("POST").at(-1)).toEqual(["POST", "attempts/a2/answer", { prompt: "p2", value: "copy_code" }]);
  expect(tabs).toHaveLength(1);
  expect(it.find(".rh-step-link").href).toBe("https://acme.test/x");
});

test("a key is asked under the row, kept while it is typed, and a refused one can be tried again", async () => {
  const asks = { method: "apiKey", prompt: { prompt: "k", type: "secret", message: "Enter Acme API key" } };
  const shell = server(asks);
  const it = row(shell, { methods: [KEY] });
  it.head().click();
  await settle(() => it.state() === "waiting");
  expect(tabs).toHaveLength(0);
  const input = it.find("[data-home-prompt]");
  expect(document.activeElement).toBe(input);
  expect([input.type, it.find("[data-home-submit]").disabled, it.find("[role=status]")]).toEqual(["password", true, null]);
  input.value = "sk-1";
  input.dispatchEvent(new Event("input"));
  const polls = shell.said("GET").length;
  await settle(() => shell.said("GET").length > polls + 1);
  expect(it.find("[data-home-prompt]")).toBe(input);
  expect(input.value).toBe("sk-1");
  shell.now = { method: "apiKey", status: "ended", message: "Acme refused the key." };
  it.find("form").dispatchEvent(new Event("submit", { cancelable: true }));
  await settle(() => it.state() === "rest");
  expect(shell.said("POST").at(-1)).toEqual(["POST", "attempts/a1/answer", { prompt: "k", value: "sk-1" }]);
  expect(it.find("[role=alert]").textContent).toBe("Acme refused the key.");
  shell.now = asks;
  it.find("[data-home-retry]").click();
  await settle(() => it.state() === "waiting");
  expect(it.find("[data-home-prompt]").value).toBe("");
});

test("Cancel, leaving Home, and an answer that comes too late each end the sign-in at the server", async () => {
  const shell = server({ notices: [url("x")] });
  const it = row(shell, { methods: [OAUTH] });
  it.head().click();
  await settle(() => it.state() === "waiting");
  it.find("[data-home-cancel]").click();
  expect(it.state()).toBe("rest");
  expect(document.activeElement).toBe(it.head());
  it.head().click();
  await settle(() => it.state() === "waiting");
  it.press.dispose();
  const late = row(shell, { methods: [OAUTH] });
  late.head().click();
  late.press.dispose();
  await settle(() => shell.said("DELETE").length === 3);
  expect(shell.said("DELETE").map(([, path]) => path)).toEqual(["attempts/a1", "attempts/a2", "attempts/a3"]);
  expect(tabs[2].closed).toBe(true);
});

test("a device code is shown with its page, and a blocked tab leaves a link to the provider", async () => {
  const shell = server({ notices: [{ type: "device_code", userCode: "AB-12", verificationUri: "https://acme.test/device" }] });
  const code = row(shell, { methods: [OAUTH], opensTab: false });
  code.head().click();
  await settle(() => code.state() === "waiting");
  expect([code.find("code").textContent, code.find(".rh-step-link").href, tabs.length]).toEqual(["AB-12", "https://acme.test/device", 0]);
  window.open = () => null;
  shell.now = { notices: [url("y")] };
  const blocked = row(shell, { methods: [OAUTH] });
  blocked.head().click();
  await settle(() => blocked.state() === "waiting");
  expect(blocked.find(".rh-step-link").href).toBe("https://acme.test/y");
});

test("on Home the provider signs in inside its row, and Home turns once its models are there", async () => {
  window.addEventListener = () => {};
  window.removeEventListener = () => {};
  let signedIn = false;
  const shell = createMockShell({
    setRoute() {},
    async apiFetch(path) {
      if (path === "/api/p4/chrome/state") return { me: { kind: "person", name: "Ada", owner: true } };
      if (path === "/api/providers/oauth/flows") return { providers: [{ id: "google", name: "Google", methods: [{ method: "apiKey", label: "Gemini API key" }], signedIn }] };
      if (path === "/api/models") return { models: signedIn ? [{ id: "google/g", provider: "google", model: "g" }] : [] };
      if (path.endsWith("/start")) {
        signedIn = true;
        return { attempt: "a", method: "apiKey", status: "done", notices: [], prompt: null };
      }
      if (path === "/api/sessions/defaults") return { workspace: "pi", thing: "d", canEdit: true, defaults: { model: null } };
      return {};
    },
  });
  const host = document.createElement("div");
  document.body.append(host);
  const dispose = renderHome(host, shell);
  await settle(() => host.querySelector('[data-home-sign-in="google"]'));
  expect(host.querySelector('[data-roam-action="keys"]').textContent).toBe("All model providersOr a compatible endpoint");
  host.querySelector('[data-roam-action="google"]').click();
  await settle(() => host.querySelector("[data-roam-home]").dataset.roamMode === "returning");
  expect(host.querySelector('[data-home-provider="google"]').textContent).toBe("Google1 model");
  dispose();
});
