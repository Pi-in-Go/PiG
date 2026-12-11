import { spawn, spawnSync } from "node:child_process";
import process from "node:process";
import crossSpawn from "../../../cross-spawn/index.js";
import { McpConnectionClosedError } from "../protocol/jsonrpc.js";
import { JsonRpcLineReader } from "./lines.js";
import { TransportEvents } from "./transport.js";
const DEFAULT_CLOSE_TIMEOUT_MS = 2_000;
/** How long a server gets to exit on its own after stdin closes, before it is sent SIGTERM. */
const STDIN_CLOSE_GRACE_MS = 500;
const USE_PROCESS_GROUPS = process.platform !== "win32";
/**
 * Running servers, killed if the host exits without closing them: process group ids, on Windows the
 * servers' pids.
 */
const liveServers = new Set();
let exitHookInstalled = false;
function killProcessTree(child, signal) {
    const pid = child.pid;
    if (process.platform === "win32" && pid !== undefined) {
        if (child.exitCode !== null)
            return;
        // Windows has no graceful signals, and cross-spawn runs `.cmd` shims through cmd.exe; killing only
        // that would leave the server running.
        spawn("taskkill", ["/pid", String(pid), "/T", "/F"], { stdio: "ignore", windowsHide: true }).on("error", () => { });
        return;
    }
    if (USE_PROCESS_GROUPS && pid !== undefined) {
        try {
            // Negative pid: the whole group, so wrappers like `npx` or `uvx` do not leave the server behind.
            process.kill(-pid, signal);
            return;
        }
        catch {
            // The group is gone or was never created; fall back to the direct child.
        }
    }
    try {
        child.kill(signal);
    }
    catch { }
}
function installExitHook() {
    if (exitHookInstalled)
        return;
    exitHookInstalled = true;
    process.once("exit", killLiveServers);
}
function killLiveServers() {
    if (liveServers.size === 0)
        return;
    if (!USE_PROCESS_GROUPS) {
        // Exiting kills each server (libuv's job object), after which taskkill /T no longer finds what a
        // wrapper such as cmd.exe started, so wait for it. windowsHide gives it a console of its own, so a
        // console close does not end it too.
        const pidArgs = [...liveServers].flatMap((pid) => ["/PID", String(pid)]);
        spawnSync("taskkill", ["/F", "/T", ...pidArgs], { stdio: "ignore", timeout: 2_000, windowsHide: true });
        return;
    }
    for (const pid of liveServers) {
        try {
            process.kill(-pid, "SIGTERM");
        }
        catch { }
    }
}
export class StdioTransport extends TransportEvents {
    options;
    child;
    lines;
    started = false;
    closed = false;
    constructor(options) {
        super();
        this.options = Object.freeze({ ...options, args: options.args ? [...options.args] : undefined });
        this.lines = new JsonRpcLineReader({
            maxMessageBytes: this.options.maxMessageBytes,
            maxStderrBytes: this.options.maxStderrBytes,
            onStderr: this.options.onStderr,
            onMessage: (message) => this.emitMessage(message),
            onError: (error) => this.emitError(error),
        });
    }
    get pid() {
        return this.child?.pid;
    }
    get stderr() {
        return this.lines.stderr;
    }
    async start() {
        if (this.started)
            throw new Error("MCP stdio transport already started");
        if (this.closed)
            throw new McpConnectionClosedError();
        this.started = true;
        const env = this.options.inheritEnv === false ? { ...this.options.env } : { ...process.env, ...this.options.env };
        const child = crossSpawn(this.options.command, this.options.args ?? [], {
            cwd: this.options.cwd,
            env,
            stdio: ["pipe", "pipe", this.options.stderr === "inherit" ? "inherit" : "pipe"],
            windowsHide: true,
            // Own process group, so closing the transport can terminate the server's children too.
            detached: USE_PROCESS_GROUPS,
        });
        this.child = child;
        const pid = child.pid;
        if (pid !== undefined) {
            installExitHook();
            liveServers.add(pid);
            // A group outlives its leader: children of the server can still hold its pipes, so not on "exit".
            // taskkill /T reaches nothing through an exited pid, which Windows may also give to another process.
            child.once(USE_PROCESS_GROUPS ? "close" : "exit", () => liveServers.delete(pid));
        }
        child.stdout?.on("data", (chunk) => this.lines.readStdout(chunk));
        child.stdout?.on("error", (error) => this.emitError(error));
        child.stdin?.on("error", (error) => {
            if (!this.closed)
                this.emitError(error);
        });
        child.stderr?.on("data", (chunk) => this.lines.readStderr(chunk));
        child.stderr?.on("error", (error) => this.emitError(error));
        child.on("close", () => {
            // A server that ended on its own can leave children behind (a wrapper's server, a helper with pipes of
            // its own); `close()` signals the group only while it knows the child.
            if (!this.closed && USE_PROCESS_GROUPS)
                killProcessTree(child, "SIGTERM");
            this.child = undefined;
            this.lines.end();
            this.emitClose();
        });
        await new Promise((resolve, reject) => {
            const onSpawn = () => {
                child.off("error", onError);
                resolve();
            };
            const onError = (error) => {
                child.off("spawn", onSpawn);
                reject(error);
            };
            child.once("spawn", onSpawn);
            child.once("error", onError);
        });
        child.on("error", (error) => {
            if (!this.closed)
                this.emitError(error);
        });
    }
    async send(message) {
        const stdin = this.child?.stdin;
        if (!this.started || this.closed || !stdin?.writable)
            throw new McpConnectionClosedError();
        const payload = `${JSON.stringify(message)}\n`;
        await new Promise((resolve, reject) => {
            stdin.write(payload, (error) => (error ? reject(error) : resolve()));
        });
    }
    async close() {
        if (this.closed)
            return;
        this.closed = true;
        const child = this.child;
        if (!child) {
            this.emitClose();
            return;
        }
        // With process groups, a server that already exited can leave children holding its pipes; the
        // group cleanup below still has to run for them.
        if (!USE_PROCESS_GROUPS && (child.exitCode !== null || child.signalCode !== null)) {
            child.stdin?.end();
            return;
        }
        // Shutdown per the spec: close stdin and let the server exit, then SIGTERM, then SIGKILL.
        const closeTimeoutMs = this.options.closeTimeoutMs ?? DEFAULT_CLOSE_TIMEOUT_MS;
        await new Promise((resolve) => {
            const timers = [];
            child.once("close", () => {
                for (const timer of timers)
                    clearTimeout(timer);
                // Children of the server that ignored stdin closing would otherwise outlive it.
                killProcessTree(child, "SIGTERM");
                resolve();
            });
            const grace = Math.min(STDIN_CLOSE_GRACE_MS, closeTimeoutMs);
            timers.push(setTimeout(() => killProcessTree(child, "SIGTERM"), grace));
            timers.push(setTimeout(() => {
                killProcessTree(child, "SIGKILL");
                // A process no kill reaches (another process group; on Windows, the child of a server that
                // already exited) can hold the pipes open forever, and "close" waits for them.
                child.stdout?.destroy();
                child.stderr?.destroy();
            }, grace + closeTimeoutMs));
            child.stdin?.end();
        });
    }
}
//# sourceMappingURL=stdio.js.map