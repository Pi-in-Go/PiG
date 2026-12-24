// Zero-dependency DOM & Shell mock harness for PiG Roam GUI unit tests (strict #30 CSP).
// Runs cleanly under both `bun test` and `node --test`.

class MockClassList {
  constructor(el) {
    this.el = el;
  }
  _set() {
    const raw = (this.el._attrs.get("class") || "").trim();
    return new Set(raw ? raw.split(/\s+/) : []);
  }
  _save(set) {
    this.el._attrs.set("class", Array.from(set).join(" "));
  }
  add(...tokens) {
    const s = this._set();
    for (const t of tokens) if (t) s.add(t);
    this._save(s);
  }
  remove(...tokens) {
    const s = this._set();
    for (const t of tokens) s.delete(t);
    this._save(s);
  }
  toggle(token, force) {
    const s = this._set();
    const next = force === undefined ? !s.has(token) : Boolean(force);
    if (next) s.add(token);
    else s.delete(token);
    this._save(s);
    return next;
  }
  contains(token) {
    return this._set().has(token);
  }
}

class MockEvent {
  constructor(type, opts = {}) {
    this.type = type;
    this.bubbles = opts.bubbles !== false;
    this.cancelable = Boolean(opts.cancelable);
    this.defaultPrevented = false;
    this.propagationStopped = false;
    this.target = null;
    this.currentTarget = null;
    Object.assign(this, opts);
  }
  preventDefault() {
    this.defaultPrevented = true;
  }
  stopPropagation() {
    this.propagationStopped = true;
  }
}

function camelToKebab(name) {
  return String(name).replace(/[A-Z]/g, (m) => "-" + m.toLowerCase());
}

// As in a browser, an element that leaves its parent, or sits in one that does, loses the focus.
function dropFocus(node) {
  const doc = node.ownerDocument;
  for (let cur = doc?.activeElement; cur; cur = cur.parentNode) {
    if (cur === node) {
      doc.activeElement = null;
      return;
    }
  }
}

class MockElement {
  constructor(tagName, doc) {
    this.tagName = String(tagName || "div").toUpperCase();
    this.nodeType = 1;
    this.ownerDocument = doc;
    this.parentNode = null;
    this.childNodes = [];
    this._attrs = new Map();
    this._listeners = new Map();
    this._text = "";
    this.value = "";
    this.checked = false;
    this.disabled = false;
    this.open = false;
    this.hidden = false;
    this.classList = new MockClassList(this);
    this.dataset = new Proxy(
      {},
      {
        get: (_, prop) => this._attrs.get("data-" + camelToKebab(prop)),
        set: (_, prop, val) => {
          this._attrs.set("data-" + camelToKebab(prop), String(val));
          return true;
        },
        deleteProperty: (_, prop) => {
          this._attrs.delete("data-" + camelToKebab(prop));
          return true;
        },
      }
    );
  }
  get children() {
    return this.childNodes.filter((n) => n.nodeType === 1);
  }
  get childElementCount() {
    return this.childNodes.filter((n) => n.nodeType === 1).length;
  }
  get className() {
    return this._attrs.get("class") || "";
  }
  set className(v) {
    this._attrs.set("class", String(v || ""));
  }
  get id() {
    return this._attrs.get("id") || "";
  }
  set id(v) {
    this._attrs.set("id", String(v || ""));
  }
  get href() {
    return this._attrs.get("href") || "";
  }
  set href(v) {
    this._attrs.set("href", String(v || ""));
  }
  get src() {
    return this._attrs.get("src") || "";
  }
  set src(v) {
    this._attrs.set("src", String(v || ""));
  }
  get type() {
    return this._attrs.get("type") || "";
  }
  set type(v) {
    this._attrs.set("type", String(v || ""));
  }
  get textContent() {
    if (this.childNodes.length === 0) return this._text;
    return this.childNodes.map((c) => c.textContent).join("");
  }
  set textContent(v) {
    for (const c of this.childNodes) {
      dropFocus(c);
      c.parentNode = null;
    }
    this.childNodes = [];
    this._text = v == null ? "" : String(v);
  }
  setAttribute(k, v) {
    this._attrs.set(String(k), String(v));
    if (k === "disabled") this.disabled = true;
    if (k === "hidden") this.hidden = true;
  }
  getAttribute(k) {
    const val = this._attrs.get(String(k));
    return val === undefined ? null : val;
  }
  hasAttribute(k) {
    return this._attrs.has(String(k));
  }
  getAttributeNames() {
    return [...this._attrs.keys()];
  }
  removeAttribute(k) {
    this._attrs.delete(String(k));
    if (k === "disabled") this.disabled = false;
    if (k === "hidden") this.hidden = false;
  }
  contains(node) {
    for (let cur = node; cur; cur = cur.parentNode) if (cur === this) return true;
    return false;
  }
  get isConnected() {
    return this.ownerDocument.documentElement.contains(this);
  }
  insertBefore(node, ref) {
    this.ownerDocument?._onInsertBefore?.(this, node, ref);
    if (!ref) return this.appendChild(node);
    if (node === ref) return node;
    if (node.parentNode) node.parentNode.removeChild(node);
    const at = this.childNodes.indexOf(ref);
    if (at < 0) throw new Error("insertBefore: the reference node is not a child");
    this.childNodes.splice(at, 0, node);
    node.parentNode = this;
    return node;
  }
  appendChild(node) {
    if (node.parentNode) node.parentNode.removeChild(node);
    node.parentNode = this;
    this.childNodes.push(node);
    return node;
  }
  append(...nodes) {
    for (const n of nodes) {
      if (typeof n === "string") {
        const span = this.ownerDocument.createTextNode(n);
        this.appendChild(span);
      } else if (n) {
        this.appendChild(n);
      }
    }
  }
  removeChild(node) {
    const idx = this.childNodes.indexOf(node);
    if (idx >= 0) {
      dropFocus(node);
      this.childNodes.splice(idx, 1);
      node.parentNode = null;
    }
    return node;
  }
  replaceChildren(...nodes) {
    for (const c of this.childNodes) {
      dropFocus(c);
      c.parentNode = null;
    }
    this.childNodes = [];
    this._text = "";
    this.append(...nodes);
  }
  remove() {
    if (this.parentNode) this.parentNode.removeChild(this);
  }
  focus() {
    if (!this.disabled) this.ownerDocument.activeElement = this;
  }
  click() {
    this.dispatchEvent(new MockEvent("click"));
  }
  addEventListener(type, fn) {
    if (!this._listeners.has(type)) this._listeners.set(type, []);
    this._listeners.get(type).push(fn);
  }
  removeEventListener(type, fn) {
    const list = this._listeners.get(type);
    if (!list) return;
    const idx = list.indexOf(fn);
    if (idx >= 0) list.splice(idx, 1);
  }
  dispatchEvent(ev) {
    if (!ev.target) ev.target = this;
    let cur = this;
    while (cur) {
      ev.currentTarget = cur;
      const listeners = cur._listeners?.get(ev.type) || [];
      for (const fn of [...listeners]) fn.call(cur, ev);
      if (!ev.bubbles || ev.propagationStopped) break;
      cur = cur.parentNode;
    }
    return !ev.defaultPrevented;
  }
  querySelectorAll(selector) {
    const out = [];
    const match = compileSelector(selector);
    const walk = (el) => {
      for (const ch of el.children) {
        if (match(ch)) out.push(ch);
        walk(ch);
      }
    };
    walk(this);
    return out;
  }
  querySelector(selector) {
    return this.querySelectorAll(selector)[0] || null;
  }
  closest(selector) {
    const match = compileSelector(selector);
    let cur = this;
    while (cur && cur.nodeType === 1) {
      if (match(cur)) return cur;
      cur = cur.parentNode;
    }
    return null;
  }
}

class MockTextNode {
  constructor(text) {
    this.nodeType = 3;
    this.textContent = String(text ?? "");
    this.parentNode = null;
  }
  appendData(data) {
    this.textContent += String(data ?? "");
  }
  remove() {
    if (this.parentNode) this.parentNode.removeChild(this);
  }
}

function compileSelector(sel) {
  const parts = String(sel).split(",").map((s) => s.trim()).filter(Boolean);
  return (el) =>
    parts.some((part) => {
      const mAttr = part.match(/^([a-zA-Z0-9_-]*)\[([a-zA-Z0-9_-]+)(?:=["']?([^"'\]]+)["']?)?\]$/);
      if (mAttr) {
        const [, tag, attr, want] = mAttr;
        if (tag && el.tagName.toLowerCase() !== tag.toLowerCase()) return false;
        if (!el.hasAttribute(attr)) return false;
        return want === undefined ? true : el.getAttribute(attr) === want;
      }
      if (part.startsWith(".")) return el.classList.contains(part.slice(1));
      if (part.startsWith("#")) return el.id === part.slice(1);
      return el.tagName.toLowerCase() === part.toLowerCase();
    });
}

export function createTestDOM() {
  const doc = {
    activeElement: null,
    head: null,
    body: null,
    createElement(tag) {
      return new MockElement(tag, doc);
    },
    createElementNS(_ns, tag) {
      return new MockElement(tag, doc);
    },
    createTextNode(txt) {
      return new MockTextNode(txt);
    },
    querySelector(sel) {
      return doc.documentElement.querySelector(sel);
    },
    querySelectorAll(sel) {
      return doc.documentElement.querySelectorAll(sel);
    },
  };
  doc.documentElement = new MockElement("html", doc);
  doc.head = new MockElement("head", doc);
  doc.body = new MockElement("body", doc);
  doc.documentElement.appendChild(doc.head);
  doc.documentElement.appendChild(doc.body);
  globalThis.document = doc;
  globalThis.Event = MockEvent;
  globalThis.KeyboardEvent = MockEvent;
  globalThis.MouseEvent = MockEvent;
  return doc;
}

const VALID_SLOTS = new Set([
  "chrome",
  "layout",
  "home",
  "sidebar",
  "main",
  "inspector",
  "transcript",
  "composer",
]);

export function createMockShell(overrides = {}) {
  const views = [];
  const state = {
    activeRoute: "coding",
    theme: "dark",
    cwd: "/workspace/demo",
    activeSessionId: "sess-1",
    activeDurableId: null,
    activeRunId: null,
    activeModel: "mock-model",
    streaming: false,
    canSend: true,
    ...(overrides.state || {}),
  };
  return {
    views,
    registerView(spec) {
      if (!VALID_SLOTS.has(spec?.slot)) {
        throw new Error(`Invalid SlotName: ${String(spec?.slot)} for view ${String(spec?.id)}`);
      }
      views.push(spec);
      return () => {};
    },
    registerCodingInspectorTab() { return () => {}; },
    registerTranscriptHeaderExt() { return () => {}; },
    registerComposerExt() { return () => {}; },
    registerChromeToolbarItem() { return () => {}; },
    registerPaletteAction() { return () => {}; },
    registerShortcutHelp() { return () => {}; },
    registerToolCard() { return () => {}; },
    getState() { return state; },
    setState(patch) { Object.assign(state, typeof patch === "function" ? patch(state) : patch); },
    subscribe() { return () => {}; },
    t(k) { return k; },
    pluginAssetUrl(pkg, rel) { return `/plugins/${pkg}/assets/${rel}`; },
    async apiFetch() { return {}; },
    ...overrides,
  };
}
