import net from "node:net";
import { flushCompileCache } from "node:module";
import { posix, resolve, win32 } from "node:path";
import { createInterface } from "node:readline";
import { importExtension } from "./jiti-loader.mjs";
import { reevaluateEdited } from "./loader.mjs";
import { invalidFactory, isHostCancellation, loadFailure, reportLoadFailure, Runtime } from "./runtime.mjs";
import { runWithRuntime } from "./state.mjs";

// Ports packages/coding-agent/src/core/extensions/loader.ts: extensionCache, useExtensionCacheCwd, loadExtensionModule.
// Pi re-invokes an extension's factory inside the process that already holds its module: /reload clears the factory cache (resource-loader.ts reload) and re-imports each module through jiti, while a session replacement keeps the cache for an unchanged cwd and calls the cached factory again. Module-level state therefore survives exactly as far as Pi's loader keeps the module.
// pig additive (D20): the host admits each generation over the process's stdin, one tab-separated line: admit, name, socket, entry, cwd, reload pass (0 outside a reload), optional Host group (D232) and optional batch marker. Text fields are percent-encoded so a name or path with a tab or line break survives. The generation registers on its own socket, so an older generation keeps serving until the host swaps and closes it.
// decodePath reverses the host's percent-encoding of the four characters that delimit a control line (packed_go.go encodeAdmissionField).
const pathEscapes = { "%25": "%", "%09": "\t", "%0A": "\n", "%0D": "\r" };
function decodePath(value) {
  return value?.replace(/%(?:25|09|0A|0D)/g, (escape) => pathEscapes[escape]);
}

// Ports packages/coding-agent/src/utils/paths.ts getPathComparisonKey and pathsEqual (Pi 1be312b4, #11588): the platform's resolved path, lower-cased on Windows only because Windows paths are case-insensitive; the platform is read at call time so a test can simulate Windows. Comparison only, never for display or filesystem access.
function getPathComparisonKey(path) {
  const pathApi = process.platform === "win32" ? win32 : posix;
  const resolvedPath = pathApi.resolve(path);
  return pathApi === win32 ? resolvedPath.toLowerCase() : resolvedPath;
}
function pathsEqual(left, right) {
  return getPathComparisonKey(left) === getPathComparisonKey(right);
}

// How long the generations of a lost host may take to stop their handlers before the process ends anyway. Runtime.serve gives handlers one second of it.
const LOST_HOST_DRAIN_MS = 2000;

export class Generations {
  // expected is the number of admissions the host owes a fresh process before it may go idle: a Node cell's manifest length.
  constructor(expected = 0) {
    this.expected = expected;
    this.admitted = 0;
    this.factories = new Map();
    this.messagePackages = new Map();
    this.cacheCwd = undefined;
    this.reloadPass = "0";
    this.nativeProviderObjects = new Map();
    this.providerConfigObjects = new Map();
    this.live = 0;
    this.loading = 0;
    this.loaded = 0;
    this.parked = false;
    this.running = new Set();
    this.close = () => {};
    this.input = undefined;
    this.connected = 0;
    this.connectionLost = false;
    this.inputEnded = false;
  }

  // pig additive (D19): the host keeps this process's stdin open for its whole life, so stdin at its end and every connection closed, one of them without a shutdown frame, mean that the host died without stopping this process (a SIGKILL, a crash). Pi's extensions live in Pi's process and die with it. Here the closed connections abort what runs, which lets a tool stop a child process, and then the process ends whatever timers, sockets or children its extensions still hold.
  endWithLostHost() {
    if (!this.inputEnded || !this.connectionLost || this.connected > 0) return;
    this.connectionLost = false;
    setTimeout(() => process.exit(), LOST_HOST_DRAIN_MS);
    void Promise.allSettled([...this.running]).then(() => process.exit());
  }

  // The control channel keeps the event loop alive only while the process waits for an admission: before its manifest members have all arrived, and while parked for a replacement Session. Otherwise the runtime's own connections decide when the loop drains, which quit handling after RPC input ends depends on.
  holdInput() {
    if (this.parked || this.loading > 0 || this.admitted < this.expected) this.input?.ref?.();
    else this.input?.unref?.();
  }

  // Pi clears the cache on a cwd change, and once when a reload starts, before any module is looked up; the factories that reload loads stay cached (resource-loader.ts reload, loader.ts useExtensionCacheCwd). Every admission of one reload carries the same pass, so a later member does not evict an earlier member's factory.
  prepareCache({ reload = "0", cwd }) {
    const resolved = cwd ? resolve(cwd) : this.cacheCwd;
    const reloadStarts = reload !== "0" && reload !== this.reloadPass;
    if (reloadStarts || (this.cacheCwd !== undefined && resolved !== undefined && !pathsEqual(this.cacheCwd, resolved))) {
      this.factories.clear();
      this.messagePackages.clear();
    }
    if (reloadStarts) {
      this.reloadPass = reload;
      reevaluateEdited(reload);
    }
    this.cacheCwd = resolved;
  }

  async factoryFor(entry) {
    const cached = this.factories.get(entry);
    if (cached) return cached;
    const factory = await importExtension(entry);
    if (typeof factory !== "function") throw invalidFactory(entry);
    this.factories.set(entry, factory);
    return factory;
  }

  // admit runs one generation's factory and, when it succeeds, serves its connection until the host closes it. It resolves once the factory has finished, with whether the generation loaded.
  async admit(admission) {
    this.loading++;
    try {
      return await this.load(admission);
    } finally {
      this.loading--;
      this.admitted++;
      this.holdInput();
      this.settle();
    }
  }

  async load({ name, entry, socket, reload = "0", cwd, group = "", batch }) {
    this.parked = false;
    process.env.PIG_EXT_NAME = name;
    this.prepareCache({ reload, cwd });
    const runtime = new Runtime(entry, this.nativeProviderObjects, this.providerConfigObjects, { name, socket, group });
    let phase = "import";
    try {
      await runWithRuntime(runtime, async () => {
        const install = await this.factoryFor(entry);
        phase = "factory";
        await install(runtime.api);
      });
    } catch (error) {
      runtime.discardLoad();
      // The final failure also releases the host's ready barrier. Only "last" has successful siblings awaiting publication.
      if (batch === "last") flushCompileCache();
      if (runtime.earlyConn) await runtime.reportLoadFailureOnConnection(loadFailure(error, phase));
      else await reportLoadFailure(socket, loadFailure(error, phase));
      return false;
    }
    // pig additive (D20): the host owns teardown, so publish bytecode before it can send ready and start the renderer lease (D56). Node serializes the whole thread's cache synchronously. Earlier packed registrations only admit the next factory; the final registration, or the sole isolated one, must follow the flush.
    if (batch !== "more") flushCompileCache();
    runtime.commitLoad(this.messagePackages);
    process.env.PIG_EXT_SOCKET = socket;
    this.live++;
    this.loaded++;
    this.connected++;
    let connected = true;
    const disconnected = () => {
      if (connected) this.connected--;
      connected = false;
    };
    runtime.onConnectionLost = () => {
      disconnected();
      this.connectionLost = true;
      this.endWithLostHost();
    };
    const run = runWithRuntime(runtime, () => runtime.run()).catch((error) => {
      if (isHostCancellation(error)) return;
      console.error(`extension "${runtime.name}" runtime failed: ${error?.stack || error}`);
      process.exitCode = 1;
    }).finally(() => {
      disconnected();
      this.running.delete(run);
      this.live--;
      this.endWithLostHost();
      this.settle();
    });
    this.running.add(run);
    return true;
  }

  // The process ends when every generation has ended and the host has not parked it for a replacement Session, as it did before the process outlived a factory call.
  // When a connection was lost before stdin ended, keep input open and un-destroyed so it can still observe EOF and trigger endWithLostHost().
  settle() {
    if (this.live === 0 && this.loading === 0 && this.admitted >= this.expected && !this.parked && (!this.connectionLost || this.inputEnded)) this.close();
  }

  // A park line names a socket the host listens on. Connecting to it tells the host that the process holds itself open, so the host may then retire its last generation.
  park(address) {
    this.parked = true;
    this.holdInput();
    if (!address) return Promise.resolve();
    return new Promise((resolve) => {
      const socket = net.createConnection(address, () => socket.destroy());
      socket.on("close", resolve);
      socket.on("error", resolve);
    });
  }

  // serve reads admissions until stdin closes. Loading is sequential: the host admits the next factory only after this one's register handshake.
  async serve(input = process.stdin) {
    const lines = createInterface({ input, crlfDelay: Infinity });
    this.close = () => { lines.close(); input.destroy?.(); };
    this.input = input;
    input.once?.("end", () => {
      this.inputEnded = true;
      this.endWithLostHost();
    });
    this.holdInput();
    for await (const line of lines) {
      const [op, encodedName, encodedSocket, encodedEntry, encodedCwd, reload, encodedGroup, batch] = line.split("\t");
      const name = decodePath(encodedName);
      const socket = decodePath(encodedSocket);
      const entry = decodePath(encodedEntry);
      const cwd = decodePath(encodedCwd);
      if (op === "park") {
        await this.park(socket);
        continue;
      }
      if (op === "admit") await this.admit({ name, entry, socket, cwd, reload: reload || "0", group: decodePath(encodedGroup) ?? "", batch });
    }
    await Promise.all(this.running);
  }
}
