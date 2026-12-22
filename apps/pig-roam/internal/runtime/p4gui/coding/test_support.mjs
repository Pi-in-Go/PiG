// SPDX-License-Identifier: MIT
// Test-only support for the workspace plugins (coding, files_prompt, things, vcs_git): node-creation counters,
// the DOM operations dom_test_helper.mjs leaves out, controllable promises, and a breadth-first state explorer.
// EmbedTSDir embeds .ts and .json files only, so nothing here ships.

/** Adds insertBefore/contains/isConnected/firstChild to the mock DOM and counts created nodes and moved children. */
export function instrumentDom(doc) {
  const counts = { elements: 0, texts: 0, moves: 0 };
  const createElement = doc.createElement.bind(doc);
  const createTextNode = doc.createTextNode.bind(doc);
  doc.createElement = (tag) => {
    counts.elements += 1;
    return createElement(tag);
  };
  doc.createTextNode = (text) => {
    counts.texts += 1;
    return createTextNode(text);
  };
  const proto = Object.getPrototypeOf(doc.body);
  proto.insertBefore = function insertBefore(node, ref) {
    counts.moves += 1;
    if (node === ref) return node;
    if (node.parentNode) node.parentNode.removeChild(node);
    const at = ref ? this.childNodes.indexOf(ref) : this.childNodes.length;
    if (at < 0) throw new Error("NotFoundError: ref is not a child");
    this.childNodes.splice(at, 0, node);
    node.parentNode = this;
    return node;
  };
  proto.contains = function contains(node) {
    for (let cur = node; cur; cur = cur.parentNode) if (cur === this) return true;
    return false;
  };
  if (!Object.getOwnPropertyDescriptor(proto, "isConnected")) {
    Object.defineProperty(proto, "isConnected", {
      configurable: true,
      get() {
        return this.ownerDocument.documentElement.contains(this);
      },
    });
  }
  return {
    counts,
    reset() {
      counts.elements = 0;
      counts.texts = 0;
      counts.moves = 0;
    },
    created: () => counts.elements + counts.texts,
  };
}

/** A stable text form of a mock subtree: tag, attributes, live properties, text and children. */
export function serialize(node) {
  if (node.nodeType === 3) return JSON.stringify(node.textContent);
  const attrs = [...node._attrs.entries()]
    .filter(([k]) => k !== "hidden" && k !== "disabled")
    .sort(([a], [b]) => (a < b ? -1 : 1))
    .map(([k, v]) => `${k}=${JSON.stringify(v)}`)
    .join(" ");
  const flags = `${node.hidden ? "!hidden" : ""}${node.disabled ? "!disabled" : ""}${node.checked ? "!checked" : ""}`;
  const kids = node.childNodes.length ? node.childNodes.map(serialize).join("") : JSON.stringify(node.textContent);
  return `<${node.tagName} ${attrs} ${flags}>${kids}</>`;
}

/** Lets every settled promise continuation run. */
export async function settle(rounds = 12) {
  for (let i = 0; i < rounds; i += 1) await Promise.resolve();
}

/** Requests that answer only when told to, in any order. */
export function createRequestLog() {
  const pending = [];
  let next = 0;
  return {
    pending,
    ask(info) {
      const entry = { ...info, id: next++ };
      entry.promise = new Promise((resolve, reject) => {
        entry.resolve = (value) => {
          pending.splice(pending.indexOf(entry), 1);
          resolve(value);
        };
        entry.reject = (err) => {
          pending.splice(pending.indexOf(entry), 1);
          reject(err);
        };
      });
      pending.push(entry);
      return entry.promise;
    },
  };
}

/**
 * Exhaustive breadth-first exploration by replay: a state is the list of actions that reaches it, rebuilt from scratch
 * on the real code each time, and deduplicated by `key`. `actions(world)` names what may happen next; `apply` does one;
 * `check` throws when an invariant is broken. Returns how many distinct states and transitions were visited.
 */
export async function explore({ make, actions, apply, key, check, depth }) {
  const seen = new Set();
  let frontier = [[]];
  let transitions = 0;
  let deepest = 0;
  const reach = async (path) => {
    const world = await make();
    for (const action of path) await apply(world, action);
    return world;
  };
  for (let level = 0; level <= depth && frontier.length > 0; level += 1) {
    const next = [];
    for (const path of frontier) {
      const world = await reach(path);
      const id = key(world);
      if (seen.has(id)) {
        world.dispose?.();
        continue;
      }
      seen.add(id);
      deepest = level;
      try {
        check(world, path);
      } catch (err) {
        err.message = `after [${path.join(", ")}]: ${err.message}`;
        throw err;
      }
      if (level < depth) {
        for (const action of actions(world)) {
          transitions += 1;
          next.push([...path, action]);
        }
      }
      world.dispose?.();
    }
    frontier = next;
  }
  return { states: seen.size, transitions, deepest };
}
