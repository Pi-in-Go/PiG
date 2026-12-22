// Port of upstream apps/p4/plugins/terminals/terminals-pane.tsx.
// Multi-tab Terminals pane wired onto PiG Roam's server-side terminal APIs:
// - GET/POST/DELETE /api/terminals (via shell.listTerminals / openTerminal / closeTerminal)
// - GET /api/p4/terminals/state (libghostty-vt JSON cell stream snapshot + engine metadata)
// - POST /api/p4/terminals/keys (server-side Ghostty key encoding)
// Supports route fragments (#~side/pi.terminals.pane/<id>), desktop list vs narrow switcher,
// unseen markers, remote-disabled states, and busy-process kill confirmation.

import { clearEl, el, isNarrowViewport, setBoolAttr } from "./dom-utils.ts";
import { createEmptyPane } from "./empty-pane.ts";
import { MESSAGES } from "./messages.ts";
import { createTerminalFooter } from "./terminal-footer.ts";
import { createTerminalList } from "./terminal-list.ts";
import { computeUnseenSet, TerminalNameCache } from "./terminal-mark.ts";
import { createTerminalSwitcher } from "./terminal-switcher.ts";
import { createTerminalView, type TerminalViewHandle } from "./terminal-view.ts";
import type {
  BusyPrompt,
  ConnectionState,
  MachineRow,
  OpenAt,
  PaneControls,
  TerminalFrame,
  TerminalRow,
  TerminalScreenSnapshot,
  TerminalStateAPIResponse,
  WhereState,
} from "./types.ts";

export const TERMINALS_PANE_ID = "pi.terminals.pane";
const ROUTE_PREFIX = `#~side/${TERMINALS_PANE_ID}`;

export function decodeHexBytes(hexStr: string): Uint8Array {
  const clean = String(hexStr || "").trim();
  if (!clean || clean.length % 2 !== 0 || !/^[0-9a-fA-F]+$/.test(clean)) {
    return new Uint8Array(0);
  }
  const out = new Uint8Array(clean.length / 2);
  for (let i = 0; i < clean.length; i += 2) {
    out[i / 2] = parseInt(clean.slice(i, i + 2), 16);
  }
  return out;
}

export function parseTerminalRoute(hash: string): string | null {
  if (hash === ROUTE_PREFIX) return "";
  if (!hash.startsWith(ROUTE_PREFIX + "/")) return null;
  const id = hash.slice(ROUTE_PREFIX.length + 1);
  return /^term-\d+$/.test(id) ? id : null;
}

export type TerminalsShellAdapter = {
  getState: () => { cwd?: string; theme?: string; activeSession?: { cwd?: string } };
  listTerminals: () => Promise<{
    supported: boolean;
    reason?: string;
    terminals: Array<{
      id: string;
      cwd: string;
      shell?: string;
      cols: number;
      rows: number;
      createdAt?: string;
    }>;
    max: number;
  }>;
  openTerminal: (opts?: { cwd?: string; cols?: number; rows?: number }) => Promise<{
    id: string;
    wsUrl: string;
    terminal?: {
      id: string;
      cwd: string;
      shell?: string;
      cols: number;
      rows: number;
      createdAt?: string;
    };
  }>;
  closeTerminal: (id: string) => Promise<void>;
  resizeTerminal: (id: string, cols: number, rows: number) => Promise<void>;
  apiFetch: <T = any>(path: string, opts?: RequestInit) => Promise<T>;
};

export type TerminalsPaneOptions = {
  readonly shell: TerminalsShellAdapter;
  readonly narrow?: boolean;
  readonly showKeyRow?: boolean;
  readonly machines?: readonly MachineRow[];
  readonly initialTerminalId?: string;
  readonly checkIfIdle?: (id: string) => Promise<{ kind: "busy" | "idle" | "ended"; program?: string }>;
  readonly onRouteChange?: (terminalId: string | undefined) => void;
};

export type TerminalsPaneHandle = {
  readonly element: HTMLElement;
  refresh: () => Promise<void>;
  selectTerminal: (terminalId: string) => void;
  openNew: (at?: OpenAt) => Promise<void>;
  ingestFrame: (terminalId: string, frame: TerminalFrame) => void;
  dispose: () => void;
};

function shownOf(rows: readonly TerminalRow[], wanted: string | undefined): TerminalRow | undefined {
  if (wanted) {
    const exact = rows.find((r) => r.terminal === wanted);
    if (exact) return exact;
  }
  for (let i = rows.length - 1; i >= 0; i--) {
    if (rows[i]!.run.kind === "running") return rows[i];
  }
  return rows[rows.length - 1];
}

export function createTerminalsPane(opts: TerminalsPaneOptions): TerminalsPaneHandle {
  const { shell } = opts;
  const root = el("section", "pgt-pane", { "data-terminals-pane": "" });
  const nameCache = new TerminalNameCache();
  const seenSeq = new Map<string, number>();
  const seenEnded = new Set<string>();
  const screenMeta = new Map<string, TerminalScreenSnapshot>();
  const frames = new Map<string, TerminalFrame>();
  const sockets = new Map<string, WebSocket>();

  let rows: TerminalRow[] = [];
  let seqCounter = 0;
  let wantedId: string | undefined = opts.initialTerminalId;
  let where: WhereState = { kind: "loading" };
  let engine = "libghostty-vt";
  let pending = false;
  let errorText: string | undefined;
  let busy: BusyPrompt | null = null;
  let connection: ConnectionState = "connecting";
  let activeView: TerminalViewHandle | null = null;
  let activeViewId: string | undefined;
  let disposed = false;

  const isNarrow = () => (opts.narrow !== undefined ? opts.narrow : isNarrowViewport());
  const machines = () => opts.machines ?? [];

  function rowNumber(id: string): number {
    const m = id.match(/(\d+)$/);
    if (m) return Number(m[1]);
    seqCounter += 1;
    return seqCounter;
  }

  function toRow(info: {
    id: string;
    cwd: string;
    shell?: string;
    cols: number;
    rows: number;
    createdAt?: string;
  }): TerminalRow {
    const num = rowNumber(info.id);
    if (num > seqCounter) seqCounter = num;
    return {
      terminal: info.id,
      number: num,
      name: "",
      cwd: info.cwd,
      shell: info.shell,
      cols: info.cols || 80,
      rows: info.rows || 24,
      run: { kind: "running" },
      opener: { kind: "user" },
      location: { folder: info.cwd },
      createdAt: info.createdAt,
    };
  }

  const encodedPayloads: Uint8Array[] = [];

  async function sendKeyEncode(keys: readonly string[], paste?: string): Promise<Uint8Array[]> {
    const activeWS = activeViewId ? sockets.get(activeViewId) : undefined;
    // Live cellStream WebSockets already encode {type:"key"} / {type:"paste"} directly via onSend.
    if (activeWS && activeWS.readyState === 1) {
      return [];
    }
    try {
      const res = await shell.apiFetch<{ keys?: Array<{ hex?: string }>; pasteHex?: string }>("/api/p4/terminals/keys", {
        method: "POST",
        body: JSON.stringify({ keys, paste, cols: 80, rows: 24 }),
      });
      const out: Uint8Array[] = [];
      if (Array.isArray(res?.keys)) {
        for (const item of res.keys) {
          const bytes = decodeHexBytes(item?.hex || "");
          if (bytes.length > 0) out.push(bytes);
        }
      }
      if (res?.pasteHex) {
        const bytes = decodeHexBytes(res.pasteHex);
        if (bytes.length > 0) out.push(bytes);
      }
      encodedPayloads.push(...out);
      if (encodedPayloads.length > 64) {
        encodedPayloads.splice(0, encodedPayloads.length - 64);
      }
      return out;
    } catch {
      return [];
    }
  }

  function sendToSocket(terminalId: string, msg: Record<string, unknown>): void {
    const ws = sockets.get(terminalId);
    if (ws && ws.readyState === 1) {
      ws.send(JSON.stringify(msg));
    }
  }

  function attachSocket(terminalId: string, wsUrl: string): void {
    if (typeof globalThis.WebSocket !== "function" || !wsUrl) return;
    try {
      const url = new URL(wsUrl, typeof location !== "undefined" ? location.href : "http://localhost");
      url.searchParams.set("format", "cells");
      const ws = new WebSocket(url.toString());
      sockets.set(terminalId, ws);
      ws.onopen = () => {
        if (activeViewId === terminalId) {
          connection = "connected";
          activeView?.setConnectionState("connected");
          render();
        }
      };
      ws.onmessage = (ev) => {
        try {
          const frame = JSON.parse(String(ev.data)) as TerminalFrame;
          ingestFrame(terminalId, frame);
        } catch {
          // Ignore malformed frame payloads.
        }
      };
      ws.onerror = () => {
        if (activeViewId === terminalId) {
          connection = "disconnected";
          activeView?.setConnectionState("disconnected");
        }
      };
      ws.onclose = () => {
        sockets.delete(terminalId);
        rows = rows.map((r) =>
          r.terminal === terminalId ? { ...r, run: { kind: "ended", exitCode: null } } : r,
        );
        const meta = screenMeta.get(terminalId);
        screenMeta.set(terminalId, {
          terminal: terminalId,
          title: meta?.title ?? "",
          reachable: false,
          seq: (meta?.seq ?? 0) + 1,
          ended: true,
        });
        if (activeViewId === terminalId) {
          connection = "disconnected";
          activeView?.setRun({ kind: "ended", exitCode: null });
        }
        render();
      };
    } catch {
      // Headless or restricted environments may not permit WebSocket construction.
    }
  }

  async function fetchSnapshot(sample?: string): Promise<void> {
    try {
      const state = shell.getState();
      const scheme = state.theme === "light" ? "light" : "dark";
      const qs = sample
        ? `?cols=80&rows=24&scheme=${scheme}&sample=${encodeURIComponent(sample)}`
        : `?cols=80&rows=24&scheme=${scheme}`;
      const res = await shell.apiFetch<TerminalStateAPIResponse>(`/api/p4/terminals/state${qs}`);
      if (res?.engine) engine = res.engine;
      const shown = shownOf(rows, wantedId);
      if (shown && res?.frame && !frames.has(shown.terminal)) {
        frames.set(shown.terminal, res.frame);
      }
    } catch {
      // Fallback gracefully when VT state probe is unavailable.
    }
  }

  async function defaultCheckIfIdle(
    id: string,
  ): Promise<{ kind: "busy" | "idle" | "ended"; program?: string }> {
    try {
      const res = await shell.apiFetch<{ kind?: string; program?: string }>(
        `/api/terminals/${encodeURIComponent(id)}?ifIdle=1`,
        { method: "DELETE" },
      );
      if (res?.kind === "busy") return { kind: "busy", program: res.program };
      return { kind: "ended" };
    } catch (err: any) {
      const msg = String(err?.message || err || "");
      const status = typeof err?.status === "number" ? err.status : 0;
      if (status === 409 || /409|busy/i.test(msg)) {
        const program = err?.body?.program ?? err?.data?.program;
        return { kind: "busy", program: typeof program === "string" ? program : undefined };
      }
      if (status === 404 || /404|not found/i.test(msg)) return { kind: "ended" };
      return { kind: "idle" };
    }
  }

  async function runAction(fn: () => Promise<void>): Promise<void> {
    if (pending || disposed) return;
    pending = true;
    errorText = undefined;
    render();
    try {
      await fn();
    } catch (err: any) {
      errorText = String(err?.message || err || "Terminal unavailable");
    } finally {
      pending = false;
      render();
    }
  }

  async function openNew(at: OpenAt = { kind: "session" }): Promise<void> {
    const cwd = where.kind === "somewhere" ? where.cwd : shell.getState().cwd || "";
    if (!cwd && at.kind === "session") {
      errorText = MESSAGES.nowhere;
      render();
      return;
    }
    await runAction(async () => {
      const opened = await shell.openTerminal({ cwd, cols: 80, rows: 24 });
      const row = toRow(
        opened.terminal ?? {
          id: opened.id,
          cwd,
          cols: 80,
          rows: 24,
        },
      );
      rows = [...rows.filter((r) => r.terminal !== row.terminal), row];
      wantedId = row.terminal;
      connection = "connecting";
      attachSocket(row.terminal, opened.wsUrl);
      await fetchSnapshot();
      opts.onRouteChange?.(row.terminal);
    });
  }

  async function closeTerminalConfirmed(row: TerminalRow): Promise<void> {
    const ws = sockets.get(row.terminal);
    if (ws) {
      ws.close();
      sockets.delete(row.terminal);
    }
    if (row.run.kind === "running") {
      await shell.closeTerminal(row.terminal);
    }
    rows = rows.filter((r) => r.terminal !== row.terminal);
    frames.delete(row.terminal);
    screenMeta.delete(row.terminal);
    if (wantedId === row.terminal) {
      const next = shownOf(rows, undefined);
      wantedId = next?.terminal;
      opts.onRouteChange?.(wantedId);
    }
  }

  function requestKill(row: TerminalRow): void {
    if (row.run.kind === "ended") {
      void runAction(() => closeTerminalConfirmed(row));
      return;
    }
    void runAction(async () => {
      const checker = opts.checkIfIdle ?? defaultCheckIfIdle;
      const result = await checker(row.terminal);
      if (result.kind === "busy") {
        busy = { row, program: result.program ?? "" };
        return;
      }
      if (result.kind === "ended") {
        rows = rows.filter((r) => r.terminal !== row.terminal);
        if (wantedId === row.terminal) wantedId = shownOf(rows, undefined)?.terminal;
        return;
      }
      await closeTerminalConfirmed(row);
    });
  }

  function startAgain(row: TerminalRow): void {
    void runAction(async () => {
      const opened = await shell.openTerminal({ cwd: row.cwd, cols: row.cols, rows: row.rows });
      const next = toRow(
        opened.terminal ?? { id: opened.id, cwd: row.cwd, cols: row.cols, rows: row.rows },
      );
      rows = rows.map((r) => (r.terminal === row.terminal ? next : r));
      frames.delete(row.terminal);
      wantedId = next.terminal;
      connection = "connecting";
      attachSocket(next.terminal, opened.wsUrl);
      await fetchSnapshot();
      opts.onRouteChange?.(next.terminal);
    });
  }

  function selectTerminal(terminalId: string): void {
    if (wantedId === terminalId) return;
    wantedId = terminalId;
    opts.onRouteChange?.(terminalId);
    render();
  }

  function ingestFrame(terminalId: string, frame: TerminalFrame): void {
    frames.set(terminalId, frame);
    const meta = screenMeta.get(terminalId);
    screenMeta.set(terminalId, {
      terminal: terminalId,
      title: meta?.title ?? "",
      reachable: true,
      seq: (meta?.seq ?? 0) + 1,
    });
    if (activeViewId === terminalId && activeView) {
      activeView.drawFrame(frame);
    } else {
      render();
    }
  }

  async function refresh(): Promise<void> {
    if (disposed) return;
    const state = shell.getState();
    const cwd = state.activeSession?.cwd || state.cwd || "";
    try {
      const listed = await shell.listTerminals();
      if (disposed) return;
      errorText = undefined;
      if (!listed.supported) {
        where = {
          kind: "disabled",
          reason: listed.reason || MESSAGES.remoteDisabled,
        };
        rows = [];
        render();
        return;
      }
      where = cwd ? { kind: "somewhere", cwd } : { kind: "nowhere" };
      rows = listed.terminals.map(toRow);
      if (!wantedId && rows.length > 0) {
        wantedId = shownOf(rows, undefined)?.terminal;
      }
      await fetchSnapshot();
      render();
    } catch (err: any) {
      if (disposed) return;
      errorText = String(err?.message || err || MESSAGES.remoteDisabled);
      where = {
        kind: "disabled",
        reason: errorText,
      };
      rows = [];
      render();
    }
  }

  function renderBusySheet(): HTMLElement | null {
    if (!busy) return null;
    const prompt = busy;
    const sheet = el("div", "pgt-confirm", {
      role: "alertdialog",
      "aria-label": MESSAGES.killTitle(prompt.row.number),
      "data-terminals-busy": prompt.row.terminal,
    });
    const title = el("h4", "pgt-confirm-title");
    title.textContent = MESSAGES.killTitle(prompt.row.number);
    const text = el("p", "pgt-confirm-text");
    text.textContent = prompt.program
      ? MESSAGES.killText(prompt.program)
      : MESSAGES.killUnknown;

    const actions = el("div", "pgt-confirm-actions");
    const cancelBtn = el("button", "pgt-btn pgt-btn-ghost", {
      type: "button",
      "data-terminals-busy-cancel": prompt.row.terminal,
    });
    cancelBtn.textContent = MESSAGES.cancel;
    cancelBtn.addEventListener("click", () => {
      busy = null;
      render();
    });

    const killBtn = el("button", "pgt-btn pgt-btn-danger", {
      type: "button",
      "data-terminals-busy-confirm": prompt.row.terminal,
    });
    killBtn.textContent = MESSAGES.killAct;
    killBtn.addEventListener("click", () => {
      const target = prompt.row;
      busy = null;
      void runAction(() => closeTerminalConfirmed(target));
    });

    actions.append(cancelBtn, killBtn);
    sheet.append(title, text, actions);
    return sheet;
  }

  function render(): void {
    if (disposed) return;
    const narrow = isNarrow();
    setBoolAttr(root, "data-narrow", narrow);
    clearEl(root);

    const shown = shownOf(rows, wantedId);
    const screens = Array.from(screenMeta.values());
    const unseen = computeUnseenSet(rows, screens, shown?.terminal, seenSeq, seenEnded);

    const controls: PaneControls = {
      where,
      machines: machines(),
      pending,
      narrow,
      engine,
      open: (at) => void openNew(at),
      show: selectTerminal,
      kill: requestKill,
      again: startAgain,
    };

    if (narrow && shown) {
      root.append(
        createTerminalSwitcher({
          controls,
          rows,
          screens,
          shown,
          unseen,
          nameCache,
        }),
      );
    }

    const work = el("div", "pgt-work");
    const main = el("div", "pgt-main");

    if (errorText) {
      const errEl = el("div", "pgt-error", {
        role: "alert",
        "data-terminals-error": "",
      });
      const errSpan = el("span");
      errSpan.textContent = errorText;
      const retryBtn = el("button", "pgt-btn pgt-btn-ghost", {
        type: "button",
        "data-terminals-retry": "",
      });
      retryBtn.textContent = "Retry";
      retryBtn.addEventListener("click", () => void refresh());
      errEl.append(errSpan, retryBtn);
      main.append(errEl);
    }

    const body = el("div", "pgt-body");
    if (!shown) {
      activeView?.stop();
      activeView = null;
      activeViewId = undefined;
      body.append(createEmptyPane(controls));
    } else {
      if (activeViewId !== shown.terminal || !activeView) {
        activeView?.stop();
        activeViewId = shown.terminal;
        activeView = createTerminalView({
          terminal: shown.terminal,
          run: shown.run,
          initialFrame: frames.get(shown.terminal),
          showKeyRow: opts.showKeyRow,
          onState: (next) => {
            connection = next;
          },
          onSend: (msg) => sendToSocket(shown.terminal, msg),
          onKeyEncode: sendKeyEncode,
        });
      }
      body.append(activeView.element);
    }

    main.append(body);
    work.append(main);

    if (!narrow && shown) {
      const listNodes = createTerminalList({
        controls,
        rows,
        screens,
        shown,
        unseen,
        nameCache,
      });
      if (Array.isArray(listNodes)) {
        for (const node of listNodes) work.append(node);
      } else {
        work.append(listNodes);
      }
    }

    root.append(work);

    if (shown) {
      const meta = screenMeta.get(shown.terminal);
      root.append(
        createTerminalFooter({
          controls,
          row: shown,
          connection,
          reachable: meta?.reachable ?? true,
        }),
      );
    }

    const confirm = renderBusySheet();
    if (confirm) root.append(confirm);
  }

  render();

  return {
    element: root,
    refresh,
    selectTerminal,
    openNew,
    ingestFrame,
    getEncodedPayloads: () => [...encodedPayloads],
    dispose: () => {
      disposed = true;
      activeView?.stop();
      activeView = null;
      activeViewId = undefined;
      for (const ws of sockets.values()) {
        try {
          ws.close();
        } catch {
          // Ignore close errors during teardown.
        }
      }
      sockets.clear();
    },
  };
}
