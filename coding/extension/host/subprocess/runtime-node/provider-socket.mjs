// pig additive (D19, D20): one IO worker serves the process while synchronous Provider methods wait. A packed cell shares a transport, not a registration: each generation has its own routed stream.
import { EventEmitter } from "node:events";
import { FrameBuffer } from "./frame-buffer.mjs";
import { runtimeWorker } from "./runtime-modules.mjs";
import { currentRuntime, runWithRuntime } from "./state.mjs";
import net from "node:net";
import { isMainThread, MessageChannel, parentPort, receiveMessageOnPort, Worker, workerData } from "node:worker_threads";

const MAX_FRAME_SIZE = 128 * 1024 * 1024;
// Large frames reach the main thread as shared bytes. On independent sockets the worker can recognize repeats by comparison; on a cell the host sends one registry publication for a group.
const SHARED_FRAME_MIN = 64 * 1024;
// The IO worker compares a large frame with the last SHARED_FRAMES_KEPT distinct ones up to SHARED_FRAME_KEPT_MAX bytes, which covers the host's consecutive registry publications.
const SHARED_FRAMES_KEPT = 2;
const SHARED_FRAME_KEPT_MAX = 16 * 1024 * 1024;
const parseJSON = JSON.parse;
const transports = new Set();
const ID_MASK = 0x3fffffff;
const BROADCAST = 1;
const PING = 2;
const CLOSE = 3;

// Build the whole batch, including cell routes, before posting it. The worker
// can write it immediately, without stitching headers onto individual frames
// or waiting for a setImmediate to uncork the socket.
export function frameBytes(socket, envs) {
  const route = socket.cellID;
  const prefix = route === undefined ? 4 : 8;
  const bodies = envs.map(env => JSON.stringify(env));
  let size = 0;
  for (const body of bodies) {
    const bytes = Buffer.byteLength(body);
    if (bytes > MAX_FRAME_SIZE) throw new Error(`frame too large: ${bytes} bytes exceeds ${MAX_FRAME_SIZE}`);
    size += prefix + bytes;
  }
  // The MessagePort takes ownership of this allocation, never a pooled slab.
  const frames = Buffer.allocUnsafeSlow(size);
  let offset = 0;
  for (const body of bodies) {
    const length = frames.write(body, offset + prefix);
    frames.writeUInt32BE(length + prefix - 4, offset);
    if (route !== undefined) frames.writeUInt32BE(route, offset + 4);
    offset += prefix + length;
  }
  return frames;
}

// The length includes the route, but the frame size limit applies to JSON alone.
function cellHeader(route, size) {
  const header = Buffer.allocUnsafe(8);
  header.writeUInt32BE(size + 4, 0);
  header.writeUInt32BE(route, 4);
  return header;
}
const wake = new Int32Array(workerData?.providerSocket ? workerData.wake : new SharedArrayBuffer(Int32Array.BYTES_PER_ELEMENT));
let waitDepth = 0;

// isWaiting reports whether the main thread is inside a synchronous host wait, where queued microtasks cannot run until the wait returns.
export function isWaiting() {
  return waitDepth > 0;
}

if (!isMainThread && workerData?.providerSocket) {
  // The state of each socket whose transport has not ended.
  const open = new Set();
  // The last distinct large frames validated, newest first, and the identity of each large frame.
  const kept = [];
  const identities = new WeakMap();
  let frameIDs = 0;
  const keep = bytes => {
    if (bytes.length > SHARED_FRAME_KEPT_MAX || kept[0] === bytes) return;
    const index = kept.indexOf(bytes);
    if (index > 0) kept.splice(index, 1);
    kept.unshift(bytes);
    kept.length = Math.min(kept.length, SHARED_FRAMES_KEPT);
  };
  const repeatOf = size => kept.find(bytes => bytes.length === size);
  parentPort.on("message", message => {
    // The main thread stops the worker after the last transport ends.
    if (message.kind === "stop") return parentPort.close();
    const { port, path, shared, cell } = message;
    const state = new Int32Array(shared);
    open.add(state);
    let unread = 0;
    const post = message => {
      port.postMessage(message);
      Atomics.add(state, 0, 1);
      Atomics.notify(state, 0);
      Atomics.add(wake, 0, 1);
      Atomics.notify(wake, 0);
    };
    const socket = net.createConnection(path, () => post({ kind: "ready", highWaterMark: socket.writableHighWaterMark }));
    socket.on("error", error => post({ kind: "error", message: error.message }));
    socket.on("close", () => {
      post({ kind: "close" });
      port.close();
      open.delete(state);
      ended(state);
    });
    socket.on("drain", () => { Atomics.store(state, 2, 0); post({ kind: "drain" }); });
    const pong = (envelope, id) => {
      const response = Buffer.from(JSON.stringify({ type: "pong", pong: { nonce: envelope.ping?.nonce ?? "" } }));
      const header = cell ? cellHeader(id, response.length) : Buffer.allocUnsafe(4);
      if (!cell) header.writeUInt32BE(response.length);
      socket.write(Buffer.concat([header, response]));
    };
    const routed = body => {
      if (body.length < 4) throw new Error("missing cell route");
      const route = body.readUInt32BE(0);
      const id = route & ID_MASK;
      const kind = route >>> 30;
      if (!id) throw new Error("invalid cell route");
      if (kind === CLOSE) {
        if (body.length !== 4) throw new Error("unexpected cell close payload");
        post({ kind: "detach", id });
        return;
      }
      if (kind === PING) {
        // The host nonce is "h" and a uint64. A misrouted data frame must
        // never make the IO worker parse an extension-sized payload.
        if (body.length >= SHARED_FRAME_MIN) throw new Error("oversized cell ping");
        const envelope = parseJSON(body.toString("utf8", 4));
        if (envelope?.type !== "ping") throw new Error("invalid cell ping");
        pong(envelope, id);
        return;
      }
      // The route identifies control frames without decoding ordinary JSON here. Large frames already live in a dedicated shared allocation.
      const bytes = body.length + 4;
      unread += bytes;
      if (body.length >= SHARED_FRAME_MIN) post({ kind: "envelope", route, frame: body.buffer, bytes });
      else post({ kind: "envelope", route, json: body.toString("utf8", 4), bytes });
    };
    const ordinary = (body, repeated) => {
      let shared = repeated ? body : body.length >= SHARED_FRAME_MIN ? kept.find(bytes => bytes.equals(body)) : undefined;
      if (shared === undefined) {
        const json = body.toString("utf8");
        const envelope = parseJSON(json);
        if (envelope.type === "ping") {
          pong(envelope);
          return;
        }
        // Validate on the IO worker, but forward text or shared bytes rather than structured-cloning the decoded graph. The main thread decodes them with its captured native parser.
        if (body.length < SHARED_FRAME_MIN) {
          unread += body.length + 4;
          post({ kind: "envelope", json, bytes: body.length + 4 });
          return;
        }
        shared = body;
        identities.set(shared, ++frameIDs);
      }
      keep(shared);
      unread += shared.length + 4;
      post({ kind: "envelope", frame: shared.buffer, id: identities.get(shared), bytes: shared.length + 4 });
    };
    const frames = cell
      ? new FrameBuffer(MAX_FRAME_SIZE + 4, routed, { sharedMin: SHARED_FRAME_MIN })
      : new FrameBuffer(MAX_FRAME_SIZE, ordinary, { sharedMin: SHARED_FRAME_MIN, repeatOf });
    socket.on("data", chunk => {
      try {
        // A complete small cell frame is decoded to text before this callback
        // returns. Fragmented and shared bodies still need owned storage.
        if (cell && frames.size === undefined && !frames.headerOffset && chunk.length >= 8 &&
            chunk.length - 4 < SHARED_FRAME_MIN && chunk.readUInt32BE(0) === chunk.length - 4) {
          routed(chunk.subarray(4));
        } else frames.write(chunk);
        if (unread >= MAX_FRAME_SIZE) socket.pause();
      } catch (error) {
        socket.destroy(error);
      }
    });
    port.on("message", message => {
      if (message.kind === "write") {
        const { data, id } = message;
        const written = () => {
          Atomics.sub(state, 1, data.length);
          post({ kind: "drain", id });
        };
        if (!socket.write(data, written)) Atomics.store(state, 2, 1);
      } else if (message.kind === "detach") {
        // A failed factory must be able to exit once its failure and EOF are on the wire, even if the host has not accepted yet.
        socket.write(cellHeader(((CLOSE << 30) | message.id) >>> 0, 0), () => post(message));
      } else if (message.kind === "read") {
        unread -= message.bytes;
        if (unread < MAX_FRAME_SIZE) socket.resume();
      } else if (message.kind === "close") {
        socket.destroy();
      }
    });
  });
  process.on("exit", () => {
    for (const state of open) ended(state);
  });
}

// ended tells a main thread waiting on a socket that its transport is gone.
function ended(state) {
  Atomics.store(state, 3, 1);
  Atomics.add(state, 0, 1);
  Atomics.notify(state, 0);
  Atomics.add(wake, 0, 1);
  Atomics.notify(wake, 0);
}

// The process's IO worker. The first socket starts it and it stops after its last socket ends; a worker that exits ends its sockets, and the next socket starts another.
let transport;
function ioWorker() {
  if (transport) return transport;
  // The worker outlives its first client. Its MessagePorts must not inherit
  // that client's AsyncLocalStorage store and pin the retired generation.
  const worker = runWithRuntime(undefined, () => new Worker(runtimeWorker("./provider-socket.mjs"), {
    workerData: { providerSocket: true, wake: wake.buffer },
    // The transport loads only this trusted module, not the parent's eval/loader bootstrap.
    execArgv: [],
  }));
  worker.on("error", error => {
    for (const wire of transports) if (wire.worker === worker) wire.fail(error);
  });
  // Worker exit can precede delivery from a transferred MessagePort. Drain each socket's posted envelopes and errors before closing its port.
  worker.on("exit", () => {
    if (transport === worker) transport = undefined;
    for (const wire of transports) {
      if (wire.worker !== worker) continue;
      wire.pump();
      wire.finish();
    }
  });
  transport = worker;
  return worker;
}

// A parked cell retains its primary between admissions, but neither the port nor the worker may keep a drained process alive.
function holdWorker(worker, last) {
  let serving = false;
  let held = false;
  for (const wire of transports) {
    if (wire.worker !== worker) continue;
    serving = true;
    held ||= wire.referenced;
  }
  if (!serving) {
    held = last?.referenced === true;
    if (transport === worker) transport = undefined;
    worker.postMessage({ kind: "stop" });
  }
  if (held) worker.ref();
  else worker.unref();
}

// setProviderSocketsRef makes the host transports keep this process alive,
// or lets the event loop drain while they stay open.
export function setProviderSocketsRef(ref) {
  for (const wire of transports) {
    for (const socket of wire.members.values()) socket.referenced = ref;
    wire.updateRef();
  }
  if (transport) holdWorker(transport);
}

// A shared frame whose decoded envelope passes the runtime's test (shareDecodedFrames) decodes once: every socket that receives the same frame gets the same envelope, which the runtime reads without changing it and copies before an extension sees any of it. The newest such envelope is held; older ones only while something else still holds them.
let shareable = () => false;
const decodedFrames = [];
const DECODED_FRAMES_KEPT = 4;

export function shareDecodedFrames(accepts) {
  shareable = accepts;
}

// decodeEnvelope parses a frame. A request whose context_start names the last member of its args keeps that member's bytes undecoded until something reads it: a boundary event's context is the whole projected session, and most handlers never look at it. The member is then an ordinary value.
export function decodeEnvelope(bytes) {
  const head = bytes.latin1Slice(0, Math.min(512, bytes.length));
  const span = /^\{"type":"request","context_start":(\d+),"id":"[^"\\]*","request":\{[^{}[\]]*"args":/.exec(head);
  if (span) {
    const start = span[0].length + Number(span[1]);
    if (start >= 11 && start < bytes.length && bytes[start] === 0x7b && bytes.latin1Slice(start - 11, start) === ',"context":') {
      const end = findObjectEnd(bytes, start);
      if (end > start && end < bytes.length && bytes[end] === 0x7d) {
        const envelope = parseJSON(bytes.utf8Slice(0, start) + "null" + bytes.utf8Slice(end));
        // Copy only the context slice so the lazy getter never retains the full multi-MB frame buffer.
        defineLazy(envelope.request.args, "context", lazyJSON(Buffer.from(bytes.subarray(start, end))));
        return envelope;
      }
    }
  }
  return parseJSON(bytes.utf8Slice(0, bytes.length));
}

function findObjectEnd(bytes, start) {
  if (bytes[start] !== 0x7b) return -1;
  let depth = 0;
  for (let i = start; i < bytes.length; i++) {
    const b = bytes[i];
    if (b === 0x22) {
      i++;
      while (i < bytes.length) {
        const s = bytes[i];
        if (s === 0x22) break;
        if (s === 0x5c) i++;
        i++;
      }
    } else if (b === 0x7b) {
      depth++;
    } else if (b === 0x7d && --depth === 0) {
      return i + 1;
    }
  }
  return -1;
}

function lazyJSON(slice) {
  return () => parseJSON(slice.utf8Slice(0, slice.length));
}

// defineLazy makes name a member of object that read computes when it is first read. Reading or assigning it leaves an ordinary data member.
export function defineLazy(object, name, read) {
  const settle = value => Object.defineProperty(object, name, { value, enumerable: true, configurable: true, writable: true });
  Object.defineProperty(object, name, {
    enumerable: true, configurable: true,
    get() { const value = read(); settle(value); return value; },
    set: settle,
  });
}

function decodeFrame(worker, { frame, id }) {
  for (const decoded of decodedFrames) {
    if (decoded.worker !== worker || decoded.id !== id) continue;
    const envelope = decoded.envelope ?? decoded.held.deref();
    if (envelope !== undefined) return envelope;
  }
  const envelope = decodeEnvelope(Buffer.from(frame));
  if (!shareable(envelope)) return envelope;
  for (const decoded of decodedFrames) {
    if (decoded.envelope === undefined) continue;
    decoded.held = new WeakRef(decoded.envelope);
    decoded.envelope = undefined;
  }
  decodedFrames.unshift({ worker, id, envelope });
  decodedFrames.length = Math.min(decodedFrames.length, DECODED_FRAMES_KEPT);
  return envelope;
}

let primary;

// framesDelivered counts the frames of the host this process has read. Several can arrive in one turn of the event loop.
let delivered = 0;
export const framesDelivered = () => delivered;

class SocketTransport {
  constructor(path, cell) {
    this.path = path;
    this.members = new Map();
    this.consumed = 0;
    this.state = new Int32Array(new SharedArrayBuffer(4 * Int32Array.BYTES_PER_ELEMENT));
    const { port1, port2 } = new MessageChannel();
    this.port = port1;
    this.worker = ioWorker();
    this.worker.postMessage({ kind: "open", path, cell, port: port2, shared: this.state.buffer }, [port2]);
    this.port.on("message", message => this.deliver(message));
    transports.add(this);
  }

  updateRef() {
    this.referenced = false;
    for (const socket of this.members.values()) {
      if (socket.referenced || (socket.cellID !== undefined && socket.closing)) {
        this.referenced = true;
        break;
      }
    }
    if (this.referenced) this.port.ref();
    else this.port.unref();
  }

  fail(error) {
    this.error = error;
    for (const socket of this.members.values()) socket.dispatch("error", error);
  }

  finish() {
    if (this.closed) return;
    this.closed = true;
    transports.delete(this);
    holdWorker(this.worker, this);
    for (const socket of this.members.values()) socket.finish();
    this.port.close();
  }

  routed(message) {
    const id = message.route & ID_MASK;
    const broadcast = message.route >>> 30 === BROADCAST;
    const socket = this.members.get(id);
    if (!broadcast && (!socket || socket.closing)) return;
    let envelope, failure;
    try {
      envelope = message.frame ? decodeEnvelope(Buffer.from(message.frame, 4)) : parseJSON(message.json);
      if (envelope === null) throw new Error("null cell envelope");
      if (broadcast && envelope.type === "notify" && envelope.notify?.method === "state_update") {
        const { state_revision, members } = envelope.notify.args;
        if (!Number.isSafeInteger(state_revision) || state_revision <= 0 || !Array.isArray(members)) throw new Error("invalid cell state publication");
      } else if (broadcast && !shareable(envelope)) throw new Error("invalid cell broadcast");
    } catch (error) {
      // The stream has a known boundary. Reject it before another queued frame can run, without discarding a healthy sibling's replies.
      failure = error;
    }
    if (!broadcast) return failure ? socket.reject(failure) : socket.dispatch("envelope", envelope);
    if (!failure && envelope.notify?.method === "state_update") {
      // Only recipients whose cursors were locked by this publication may
      // advance. In particular a registered sibling might still await ready.
      const { state_revision, state, members, pages } = envelope.notify.args;
      for (const { stream, flags, page } of members) {
        const member = this.members.get(stream);
        if (member?.cellGroup !== id || !member.registered || member.closing) continue;
        const args = { state_revision, state, flags, session: page ? pages[page - 1] : undefined };
        member.dispatch("envelope", { type: "notify", notify: { method: "state_update", args } });
      }
      return;
    }
    for (const member of this.members.values()) {
      if (member.cellGroup !== id || !member.registered || member.closing) continue;
      if (failure) member.reject(failure);
      else member.dispatch("envelope", envelope);
    }
  }

  deliver(message) {
    if (message.kind === "envelope") {
      delivered++;
      // Return read credit in batches. The worker pauses at MAX_FRAME_SIZE,
      // so a partial batch can never leave a paused socket without a wakeup.
      this.consumed += message.bytes;
      if (this.consumed >= SHARED_FRAME_MIN) {
        this.port.postMessage({ kind: "read", bytes: this.consumed });
        this.consumed = 0;
      }
      if (message.route !== undefined) return this.routed(message);
      this.members.get(undefined).emit("envelope", message.frame ? decodeFrame(this.worker, message) : parseJSON(message.json));
    } else if (message.kind === "ready") {
      this.highWaterMark = message.highWaterMark;
      for (const socket of this.members.values()) socket.ready();
    } else if (message.kind === "error") this.fail(new Error(message.message));
    else if (message.kind === "close") this.finish();
    else if (message.kind === "detach") this.members.get(message.id)?.finish();
    else if (message.kind === "drain") {
      // All streams share the write budget. Besides the writer only streams that observed backpressure need a wakeup, and they can re-arm from a drain listener.
      const waiting = this.waitingForDrain;
      this.waitingForDrain = undefined;
      const writer = this.members.get(message.id);
      if (writer && !writer.closing && !waiting?.has(writer)) writer.dispatch("drain");
      if (waiting) for (const socket of waiting) {
        if (!socket.closing && !socket.closed) socket.dispatch("drain");
      }
    }
  }

  pump() {
    // Sample termination before draining; otherwise a final error and close can be posted between the empty read and the termination check.
    const ended = Atomics.load(this.state, 3);
    let packet;
    while ((packet = receiveMessageOnPort(this.port))) this.deliver(packet.message);
    if (ended) this.finish();
  }
}

export class ProviderSocket extends EventEmitter {
  static async connect(path) {
    const socket = new ProviderSocket(path);
    await new Promise((resolve, reject) => {
      const closed = () => reject(new Error("connection closed"));
      socket.once("close", closed);
      socket.once("error", reject);
      socket.once("ready", () => {
        socket.off("close", closed);
        resolve();
      });
    });
    return socket;
  }

  constructor(path) {
    super();
    if (typeof path === "string" && path.startsWith("pig-cell:")) {
      const match = /^pig-cell:([1-9]\d*):([1-9]\d*):(.+)$/s.exec(path);
      if (!match || +match[1] > ID_MASK || +match[2] > ID_MASK) throw new Error("invalid cell address");
      this.cellID = Number(match[1]);
      this.cellGroup = Number(match[2]);
      this.runtime = currentRuntime();
      // A shared MessagePort must not inherit and pin the first generation's context.
      primary ??= runWithRuntime(undefined, () => new SocketTransport(match[3], true));
      if (primary.path !== match[3] || primary.members.has(this.cellID)) throw new Error("conflicting cell admission");
      if (primary.error || primary.closed) throw primary.error ?? new Error("connection closed");
      this.wire = primary;
    } else this.wire = new SocketTransport(path, false);
    this.worker = this.wire.worker;
    this.port = this.wire.port;
    this.state = this.wire.state;
    this.referenced = true;
    this.wire.members.set(this.cellID, this);
    this.wire.updateRef();
    holdWorker(this.worker);
    if (this.wire.highWaterMark !== undefined) queueMicrotask(() => this.ready());
  }

  dispatch(event, value) {
    if (this.cellID === undefined) return this.emit(event, value);
    return runWithRuntime(this.runtime, () => this.emit(event, value));
  }

  ready() {
    if (this.highWaterMark !== undefined || this.closed || this.closing) return;
    this.highWaterMark = this.wire.highWaterMark;
    this.dispatch("ready");
  }

  reject(error) {
    this.destroy();
    this.dispatch("error", error);
  }

  finish() {
    if (this.closed) return;
    this.closed = true;
    this.wire.members.delete(this.cellID);
    this.wire.waitingForDrain?.delete(this);
    if (!this.wire.closed) {
      this.wire.updateRef();
      holdWorker(this.worker);
    }
    this.dispatch("close");
  }

  pump() {
    this.wire.pump();
  }

  waitUntil(complete) {
    waitDepth++;
    try {
      // A loading factory can open a stream on an already connected primary and synchronously wait for readiness before its microtasks run.
      if (this.highWaterMark === undefined && this.wire?.highWaterMark !== undefined) this.ready();
      while (!complete()) {
        const sequence = Atomics.load(wake, 0);
        // Service every stream's restricted synchronous dispatcher, including siblings called by the host, without running arbitrary async handlers reentrantly.
        for (const wire of transports) wire.pump();
        if (complete()) return;
        if (this.closed || this.wire?.closed) throw new Error("connection closed");
        Atomics.wait(wake, 0, sequence);
      }
    } finally {
      waitDepth--;
    }
  }

  destroy() {
    if (!this.closed && !this.closing) {
      this.closing = true;
      // Even an unreferenced quit drain must flush this stream's final writes and EOF before the primary goes idle.
      if (this.cellID !== undefined && !this.wire.referenced) {
        this.wire.updateRef();
        holdWorker(this.worker);
      }
      this.port.postMessage(this.cellID === undefined ? { kind: "close" } : { kind: "detach", id: this.cellID });
    }
    return this;
  }

  get writableNeedDrain() {
    const congested = Atomics.load(this.state, 1) >= this.highWaterMark || Atomics.load(this.state, 2) !== 0;
    if (congested && !this.closed && !this.closing) (this.wire.waitingForDrain ??= new Set()).add(this);
    return congested;
  }

  write(data) {
    if (Atomics.load(this.state, 1) >= MAX_FRAME_SIZE) {
      this.waitUntil(() => Atomics.load(this.state, 1) < MAX_FRAME_SIZE || this.closed || this.closing);
    }
    if (this.closed || this.closing) throw new Error("connection closed");
    Atomics.add(this.state, 1, data.length);
    this.port.postMessage({ kind: "write", id: this.cellID, data }, this.cellID === undefined ? undefined : [data.buffer]);
  }
}
