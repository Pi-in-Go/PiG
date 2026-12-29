// SPDX-License-Identifier: MIT
// Runs the shipped browser host (bundled by TestWebHost) in a small DOM. Each world is an independent page:
// its own window, document, storage, controllable fetch and shell.
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import { compileFunction } from "node:vm";
import { createTestDOM } from "../../roamgui/dom_test_helper.mjs";

const proto = Object.getPrototypeOf(createTestDOM().documentElement);
Object.defineProperties(proto, {
  isConnected: { get() { let n = this; while (n.parentNode) n = n.parentNode; return n === this.ownerDocument.documentElement; } },
  firstElementChild: { get() { return this.children[0] ?? null; } },
  nextSibling: { get() { const l = this.parentNode?.childNodes; return l ? l[l.indexOf(this) + 1] ?? null : null; } },
});
proto.insertBefore = function (node, ref) {
  node.parentNode?.removeChild(node);
  const at = ref ? this.childNodes.indexOf(ref) : this.childNodes.length;
  if (at < 0) throw new Error("insertBefore: reference is not a child");
  node.parentNode = this;
  this.childNodes.splice(at, 0, node);
  return node;
};
proto.prepend = function (...nodes) { for (const n of nodes.reverse()) this.insertBefore(n, this.childNodes[0] ?? null); };
proto.after = function (node) { this.parentNode.insertBefore(node, this.nextSibling); };

proto.contains = function (node) { for (let n = node; n; n = n.parentNode) if (n === this) return true; return false; };
proto.getBoundingClientRect = () => ({ left: 0, top: 0, width: 0, height: 0 });
proto.setSelectionRange = () => {};
proto.scrollIntoView = () => {};

class Style {
  props = new Map();
  setProperty(k, v) { this.props.set(k, String(v)); }
  removeProperty(k) { this.props.delete(k); }
  getPropertyValue(k) { return this.props.get(k) ?? ""; }
}
const styles = new WeakMap();
Object.defineProperties(proto, {
  style: { get() { if (!styles.has(this)) styles.set(this, new Style()); return styles.get(this); } },
  // Only the shipped skins set markup; it stands here as text.
  innerHTML: { set(v) { this.textContent = v; } },
});

const define = (name, value) => Object.defineProperty(globalThis, name, { value, configurable: true, writable: true });

class Sheet {
  cssRules = [];
  text = "";
  insertRule(text, at) {
    const props = new Map();
    this.cssRules.splice(at, 0, { selector: text, style: { props, setProperty: (k, v) => props.set(k, v), removeProperty: (k) => props.delete(k), getPropertyValue: (k) => props.get(k) ?? "" } });
    return at;
  }
  replaceSync(text) { this.text = text; }
}

function storage(seed = {}) {
  const map = new Map(Object.entries(seed));
  return {
    map, get length() { return map.size; }, key: (i) => [...map.keys()][i] ?? null,
    getItem: (k) => map.get(k) ?? null, setItem: (k, v) => { map.set(k, String(v)); }, removeItem: (k) => { map.delete(k); },
  };
}

function setPage({ stored, url = "http://localhost/" } = {}) {
  const document = createTestDOM();
  document.adoptedStyleSheets = [];
  document.readyState = "loading";
  document.hidden = false;
  document.created = 0;
  const createElement = document.createElement;
  document.createElement = (tag) => { document.created++; return createElement(tag); };
  document.createDocumentFragment = () => createElement("fragment");
  document.createElementNS = (_ns, tag) => document.createElement(tag);
  document.getElementById = (id) => document.querySelector("#" + id);
  const docEvents = new EventTarget();
  document.addEventListener = docEvents.addEventListener.bind(docEvents);
  document.removeEventListener = docEvents.removeEventListener.bind(docEvents);
  document.dispatchEvent = docEvents.dispatchEvent.bind(docEvents);
  const window = new EventTarget();
  const intervals = new Set();
  // The listeners on window by event type, so a test can compare before and after.
  const listeners = new Map();
  const { addEventListener: add, removeEventListener: remove } = EventTarget.prototype;
  window.addEventListener = (type, fn, opts) => { listeners.set(type, (listeners.get(type) ?? new Set()).add(fn)); add.call(window, type, fn, opts); };
  window.removeEventListener = (type, fn, opts) => { listeners.get(type)?.delete(fn); remove.call(window, type, fn, opts); };
  const media = new EventTarget();
  media.matches = true;
  const loc = new URL(url);
  const go = (_s, _t, next) => { loc.href = new URL(next, loc.href).href; };
  Object.assign(window, {
    location: loc, navigation: {}, history: { replaceState: go, pushState: go }, innerWidth: 1280,
    matchMedia: (q) => (q.includes("prefers-color-scheme") ? media : { matches: false, addEventListener() {}, removeEventListener() {} }),
  });
  define("window", window);
  define("document", document);
  define("localStorage", storage(stored));
  define("sessionStorage", storage());
  define("CSSStyleSheet", Sheet);
  define("CSS", { escape: String });
  define("MutationObserver", class { observe() {} disconnect() {} });
  const frames = new Map();
  let frame = 0;
  define("requestAnimationFrame", (fn) => { frames.set(++frame, fn); return frame; });
  define("cancelAnimationFrame", (id) => { frames.delete(id); });
  window.paint = () => { const due = [...frames.values()]; frames.clear(); for (const fn of due) fn(0); };
  window.setTimeout = setTimeout;
  window.clearTimeout = clearTimeout;
  window.setInterval = (fn) => { intervals.add(fn); return fn; };
  window.clearInterval = (fn) => { intervals.delete(fn); };
  define("HTMLElement", proto.constructor);
  define("Element", proto.constructor);
  // The DOM helper installs its own Event, which a native EventTarget refuses.
  define("Event", Object.getPrototypeOf(CustomEvent));
  return { window, document, media, intervals, listeners };
}

setPage();
export const host = await import(pathToFileURL(process.env.WEB_HOST_BUNDLE).href);

// Lets every already settled promise and scheduled render run.
export async function settle(turns = 1) {
  for (let i = 0; i < turns; i++) await new Promise((resolve) => setImmediate(resolve));
}

/** fetch answers from routes (path without query, a value or a function); a path with no route waits in `requests`. */
export function createWorld({ stored, url, routes = {}, mount = true } = {}) {
  const page = setPage({ stored, url });
  const requests = [];
  define("fetch", (input, init = {}) => {
    const path = String(input);
    const answer = routes[path] ?? routes[path.split("?")[0]];
    return new Promise((resolve, reject) => {
      const request = {
        path, init, done: false,
        json(body, status = 200, headers = {}) {
          request.done = true;
          resolve(new Response(typeof body === "string" ? body : JSON.stringify(body), { status, headers }));
        },
        respond(response) { request.done = true; resolve(response); },
      };
      requests.push(request);
      init.signal?.addEventListener("abort", () => { request.done = true; reject(Object.assign(new Error("aborted"), { name: "AbortError" })); });
      if (answer !== undefined) request.json(typeof answer === "function" ? answer(request) : answer);
    });
  });
  const shell = host.createPiGRoamShell();
  define("__pigRoamShell", shell);
  const root = page.document.createElement("div");
  root.id = "pig-roam-root";
  page.document.body.append(root);
  if (mount) shell.mount(root);
  const open = (part) => requests.filter((r) => !r.done && r.path.includes(part));
  return { ...page, shell, root, requests, open, state: () => shell.getState() };
}

/** Loads a facet the way a plugin script does. */
export function load(world, name, digest, setup) {
  world.shell.loadPluginFacet(name, digest, (_require, mod) => { mod.exports.default = { setup }; });
}

/** Loads a shipped skin's own script. */
export function loadSkin(world, name, digest = "1") {
  const source = readFileSync(join(process.env.WEB_HOST_SKINS, name + ".js"), "utf8");
  world.shell.loadPluginFacet("skin-" + name, digest, compileFunction(source, ["require", "module", "exports"]));
}

/** A layout with every slot, so the shell renders in its layout mode. */
export function layoutFacet({ registerView }) {
  registerView({
    id: "layout", slot: "layout", title: "Layout",
    render(el) {
      for (const slot of ["sidebar", "main", "inspector"]) {
        const part = document.createElement("div");
        part.dataset.slot = slot;
        el.append(part);
      }
    },
  });
}

/**
 * Breadth-first search over event sequences of real worlds. `run(path)` replays a sequence from a fresh world, checks
 * the invariants after each event, and returns { key, next }: the state's identity and the events enabled in it.
 */
export async function explore(run, depth) {
  const seen = new Set();
  let frontier = [[]];
  let sequences = 0;
  for (let level = 0; level <= depth && frontier.length; level++) {
    const following = [];
    for (const path of frontier) {
      sequences++;
      const { key, next } = await run(path);
      if (seen.has(key)) continue;
      seen.add(key);
      for (const event of next) following.push([...path, event]);
    }
    frontier = following;
  }
  return { states: seen.size, sequences };
}
