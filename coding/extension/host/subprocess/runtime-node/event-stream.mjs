// Event streams: the host sends the first payload of an event name whole and every later one as operations on the payload this connection last received (EventStream in the host's protocol.go). A runtime keeps one replica per event name and key (a tool_execution_update has one for each tool call), applies the operations as the frame arrives, in arrival order, and hands each handler its own copy.

export function cloneStreamValue(value) {
  // Iterative: a payload nests as deep as the host sends (up to 10000 levels), past where a recursive copy runs out of V8 stack.
  if (value === null || typeof value !== "object") return value;
  // Spread defines own data properties (even "__proto__"). Only nested
  // containers need another write; primitive leaves are already in place.
  const shallow = source => Array.isArray(source) ? source.slice() : { ...source };
  const root = shallow(value);
  const pending = [root];
  while (pending.length) {
    const copy = pending.pop();
    for (const key of Object.keys(copy)) {
      const member = copy[key];
      if (member !== null && typeof member === "object") {
        copy[key] = shallow(member);
        pending.push(copy[key]);
      }
    }
  }
  return root;
}

// Each recursive step consumes at least one field. Large or deep inputs keep
// the iterative replica copy and lazy segment snapshots instead.
const planFields = 128;
const noChildren = [];

function planChildren(source, budget) {
  if (Array.isArray(source) && source.length > budget.left) return;
  const keys = Object.keys(source);
  if ((budget.left -= keys.length) < 0) return;
  let children;
  for (const key of keys) {
    const value = source[key];
    if (!value || typeof value !== "object") continue;
    const nested = planChildren(value, budget);
    if (!nested) return;
    // A record of primitive leaves needs only a spread in its parent, not
    // another copy closure. Read it on every copy: a delta can edit a leaf.
    const copy = nested.length || Array.isArray(value) ? planCopy(value, nested) : undefined;
    (children ??= []).push({ key, value, copy });
  }
  return children ?? noChildren;
}

function reconnect(target, children) {
  for (let i = 0; i < children.length; i++) {
    const child = children[i];
    target[child.key] = child.copy ? child.copy() : { ...child.value };
  }
  return target;
}

// Spread copies all leaves as own data properties (including "__proto__").
// Plan only the container edges. Separate spread sites by child count so the
// common small branches keep short inline caches and need no per-copy loop.
function planCopy(source, children) {
  if (Array.isArray(source)) {
    if (source.length === 1 && children.length === 1) {
      const { value, copy } = children[0];
      return copy ? () => [copy()] : () => [{ ...value }];
    }
    return () => reconnect(source.slice(), children);
  }
  if (children.length === 1) {
    const { key, value, copy } = children[0];
    if (!copy) return () => {
      const result = { ...source };
      result[key] = { ...value };
      return result;
    };
    return () => {
      const result = { ...source };
      result[key] = copy();
      return result;
    };
  }
  if (children.length === 2) {
    const { key: a, copy: first } = children[0], { key: b, copy: second } = children[1];
    if (first && second) return () => {
      const result = { ...source };
      result[a] = first();
      result[b] = second();
      return result;
    };
  }
  return () => reconnect({ ...source }, children);
}

function replicaCopy(value) {
  const children = planChildren(value, { left: planFields });
  if (!children) return cloneStreamValue;
  if (Array.isArray(value)) return planCopy(value, children);
  return () => reconnect({ ...value }, children);
}

// A segment plans from its own immutable snapshot, never the advancing
// replica. Keep the current handler's top-level identities for edit detection.
export function segmentPayloadFactory(args, members = { ...args }) {
  if (!args || typeof args !== "object") return () => args;
  const children = planChildren(args, { left: planFields });
  if (!children) return () => lazyPayload(args, members);
  if (children.length === 2) {
    const { key: a, copy: first } = children[0], { key: b, copy: second } = children[1];
    if (first && second) return () => {
      members[a] = first();
      members[b] = second();
      return { ...members };
    };
  }
  return () => ({ ...reconnect(members, children) });
}

function lazyPayload(args, members) {
  for (const key of Object.keys(args)) {
    const value = args[key];
    if (!value || typeof value !== "object") continue;
    members[key] = Array.isArray(value) ? cloneStreamValue(value) : messageSnapshot(value);
  }
  return { ...members };
}

function messageSnapshot(source) {
  const copy = { ...source };
  for (const key of Object.keys(copy)) {
    const value = copy[key];
    if (!value || typeof value !== "object") continue;
    let pending = true;
    let local;
    Object.defineProperty(copy, key, {
      enumerable: true, configurable: true,
      get() {
        if (pending) {
          local = cloneStreamValue(value);
          pending = false;
        }
        return local;
      },
      set(replacement) {
        if (Object.isFrozen(copy)) throw new TypeError(`Cannot assign to read only property '${key}'`);
        local = replacement;
        pending = false;
      },
    });
  }
  return copy;
}

export function applyStreamOps(root, ops, replica) {
  if (!Array.isArray(ops)) throw new Error("event stream: ops are not an array");
  for (const op of ops) {
    const { path, value } = op;
    if (!Array.isArray(path)) throw new Error("event stream: bad path");
    if (path.length === 0) {
      if (op.op !== "set") throw new Error("event stream: bad root operation");
      root = value;
      if (replica) replica.copy = undefined;
      continue;
    }
    let parent = root;
    for (let index = 0; index < path.length - 1; index++) {
      if (parent === null || typeof parent !== "object") throw new Error("event stream: bad path");
      parent = Object.hasOwn(parent, path[index]) ? parent[path[index]] : undefined;
    }
    if (parent === null || typeof parent !== "object") throw new Error("event stream: bad path");
    const last = path[path.length - 1];
    const own = Object.hasOwn(parent, last);
    const current = own ? parent[last] : undefined;
    if (op.op === "append") {
      if (typeof current !== "string" || typeof value !== "string") throw new Error("event stream: append to a non-string");
    } else if (op.op !== "set") {
      throw new Error(`event stream: unknown operation ${op.op}`);
    }
    if (Array.isArray(parent)) {
      if (!Number.isInteger(last) || last < 0 || last > parent.length) throw new Error(`event stream: bad array index ${last}`);
    } else if (typeof last !== "string") {
      throw new Error("event stream: bad path");
    }
    // The plan reads leaves afresh, but captures container identities. A new
    // field (including array growth) also changes the plan's field budget.
    if (replica && (!own || typeof current === "object" || typeof value === "object")) replica.copy = undefined;
    if (own) parent[last] = op.op === "append" ? current + value : value;
    else Object.defineProperty(parent, last, { value, writable: true, enumerable: true, configurable: true });
  }
  return root;
}

export class EventReplicas {
  #replicas = new Map();

  // apply replaces request.args with the full payload request.stream produces, or sets request.streamError. A frame's evict names keys of the event whose replicas the runtime drops once it applied the frame.
  apply(request) {
    const { seq, base = 0, ops, key = "", evict } = request.stream;
    const id = `${request.event}\0${key}`;
    try {
      let replica;
      if (request.args !== undefined) {
        replica = { seq, value: request.args, copy: undefined };
        this.#replicas.set(id, replica);
      } else {
        replica = this.#replicas.get(id);
        if (!replica || replica.seq !== base) throw new Error(`${request.event} delta applies to payload ${base}, the replica holds ${replica?.seq}`);
        replica.value = applyStreamOps(replica.value, ops, replica);
        replica.seq = seq;
      }
      const value = replica.value;
      if (value && typeof value === "object") {
        replica.copy ??= replicaCopy(value);
        request.args = replica.copy(value);
      } else request.args = value;
    } catch (error) {
      this.#replicas.delete(id);
      request.streamError = error instanceof Error ? error : new Error(String(error));
    }
    if (Array.isArray(evict)) for (const evicted of evict) this.#replicas.delete(`${request.event}\0${evicted}`);
  }
}
