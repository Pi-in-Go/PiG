// Port of upstream apps/p4/plugins/terminals/terminals-pane.tsx.
// Multi-tab Terminals pane wired onto PiG Roam's server-side terminal APIs:
// - GET/POST/DELETE /api/terminals (via shell.listTerminals / openTerminal / closeTerminal)
// - The ticketed format=cells socket owns the live VT, including key and paste encoding.
// Supports route fragments (#~side/pi.terminals.pane/<id>), desktop list vs narrow switcher,
// unseen markers, remote-disabled states, and busy-process kill confirmation.

import { clearEl, el, followNarrowViewport, isNarrowViewport, isWithin, setBoolAttr } from "./dom-utils.ts";
import { createEmptyPane } from "./empty-pane.ts";
import { MESSAGES } from "./messages.ts";
import { createOpensFooter, createTerminalFooter } from "./terminal-footer.ts";
import { createTerminalList, updateTerminalList } from "./terminal-list.ts";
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
  TerminalFrameRow,
  WhereState,
} from "./types.ts";

export const TERMINALS_PANE_ID = "pi.terminals.pane";
const ROUTE_PREFIX = `#~side/${TERMINALS_PANE_ID}`;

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
    /** The home folder of the computer the app runs on. */
    home?: string;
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
  apiFetch: <T = unknown>(path: string, opts?: RequestInit) => Promise<T>;
};

/** Closes terminal `id`; one that is gone already is closed. */
export async function closeIfLive(shell: Pick<TerminalsShellAdapter, "closeTerminal">, id: string): Promise<void> {
  try {
    await shell.closeTerminal(id);
  } catch (err) {
    if (!(err && typeof err === "object" && "status" in err && err.status === 404)) throw err;
  }
}

// What a render builds again, and so must find its focus and its open menu again.
const MENU_TRIGGERS = ["data-terminals-switcher", "data-terminals-new-on", "data-terminals-elsewhere"];
const SINGLE = [...MENU_TRIGGERS, "data-terminals-new", "data-terminals-retry", "data-terminals-again"];
const KEYED = ["data-terminals-kill", "data-terminals-new-at", "data-terminals-item"];

function selectorOf(node: Element): string | undefined {
  const single = SINGLE.find((name) => node.hasAttribute(name));
  if (single) return `[${single}]`;
  const keyed = KEYED.find((name) => node.hasAttribute(name));
  return keyed && `[${keyed}="${node.getAttribute(keyed)}"]`;
}

function inHidden(root: HTMLElement, node: HTMLElement): boolean {
  for (let at: HTMLElement | null = node; at && at !== root; at = at.parentNode as HTMLElement | null) {
    if (at.hidden) return true;
  }
  return false;
}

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
  // Keep the screen mounted while the list, connection state or title changes.
  // Detaching the textarea cancels IME composition and text selection.
  const switcher = el("div", "pgt-slot");
  const work = el("div", "pgt-work");
  const main = el("div", "pgt-main");
  const errors = el("div", "pgt-slot");
  const body = el("div", "pgt-body");
  const list = el("div", "pgt-slot");
  const footer = el("div", "pgt-slot");
  const modal = el("div", "pgt-slot");
  main.append(errors, body);
  work.append(main, list);
  root.append(switcher, work, footer, modal);
  const nameCache = new TerminalNameCache();
  const seenSeq = new Map<string, number>();
  const seenEnded = new Set<string>();
  const screenMeta = new Map<string, TerminalScreenSnapshot>();
  const frames = new Map<string, { latest: TerminalFrame; lines: Map<number, TerminalFrameRow> }>();
  const sockets = new Map<string, WebSocket>();

  let rows: TerminalRow[] = [];
  let seqCounter = 0;
  let wantedId: string | undefined = opts.initialTerminalId;
  let where: WhereState = { kind: "loading" };
  let home: string | undefined;
  const engine = "libghostty-vt";
  let pending = false;
  let errorText: string | undefined;
  let busy: BusyPrompt | null = null;
  let askedBusy: BusyPrompt | null = null; // the question on the page
  let listNav: HTMLElement | null = null;
  let lostFocus: string | undefined; // what had the focus before a render took it away
  let refreshAgain = false; // an action overtook a refresh: its list is still to be loaded
  let revision = 0;
  let loading = 0; // the revision of the latest list asked for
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

  const systemLight = globalThis.matchMedia?.("(prefers-color-scheme: light)");
  function theme() {
    const choice = document.documentElement.dataset.theme || shell.getState().theme;
    const scheme = choice === "light" || choice === "dark" ? choice : systemLight?.matches ? "light" : "dark";
    return { type: "theme", scheme };
  }
  function syncTheme(): void {
    const message = theme();
    for (const id of sockets.keys()) sendToSocket(id, message);
  }
  const observer = typeof MutationObserver === "function" ? new MutationObserver(syncTheme) : null;
  observer?.observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme"] });
  systemLight?.addEventListener?.("change", syncTheme);
  const stopFollowing = followNarrowViewport(() => { if (!disposed) render(); });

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
      if (url.protocol === "http:") url.protocol = "ws:";
      if (url.protocol === "https:") url.protocol = "wss:";
      url.searchParams.set("format", "cells");
      const ws = new WebSocket(url.toString());
      sockets.set(terminalId, ws);
      ws.onopen = () => {
        if (sockets.get(terminalId) !== ws) return;
        sendToSocket(terminalId, theme());
        if (activeViewId === terminalId) render();
      };
      ws.onmessage = (ev) => {
        if (sockets.get(terminalId) !== ws) return;
        let frame: TerminalFrame;
        try {
          frame = JSON.parse(String(ev.data));
        } catch {
          return;
        }
        ingestFrame(terminalId, frame);
      };
      ws.onclose = () => {
        if (sockets.get(terminalId) !== ws) return;
        sockets.delete(terminalId);
        revision++;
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
        if (activeViewId === terminalId) activeView?.setRun({ kind: "ended", exitCode: null });
        render();
      };
    } catch (err) {
      errorText = String(err);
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
    } catch (err) {
      if (err && typeof err === "object" && "status" in err) {
        if (err.status === 409) return { kind: "busy" };
        if (err.status === 404) return { kind: "ended" };
      }
      throw err;
    }
  }

  async function runAction(fn: () => Promise<void>): Promise<void> {
    if (pending || disposed) return;
    pending = true;
    revision++;
    errorText = undefined;
    render();
    try {
      await fn();
    } catch (err) {
      errorText = err instanceof Error ? err.message : String(err || "Terminal unavailable");
    } finally {
      pending = false;
      render();
      if (refreshAgain) void load(true);
    }
  }

  async function openNew(at: OpenAt = { kind: "session" }): Promise<void> {
    if (at.kind === "machine" || where.kind === "disabled") {
      errorText = where.kind === "disabled" ? where.reason : MESSAGES.remoteDisabled;
      render();
      return;
    }
    const state = shell.getState();
    const cwd = state.activeSession?.cwd || state.cwd || "";
    if (!cwd) {
      errorText = MESSAGES.nowhere;
      render();
      return;
    }
    await runAction(async () => {
      const opened = await shell.openTerminal({ cwd, cols: 80, rows: 24 });
      if (disposed) return shell.closeTerminal(opened.id);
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
      attachSocket(row.terminal, opened.wsUrl);
      opts.onRouteChange?.(row.terminal);
    });
  }

  function forget(id: string): void {
    const ws = sockets.get(id);
    sockets.delete(id);
    ws?.close();
    frames.delete(id);
    screenMeta.delete(id);
    seenSeq.delete(id);
    seenEnded.delete(id);
  }

  async function closeTerminalConfirmed(row: TerminalRow, alreadyClosed = false): Promise<void> {
    // Closing the socket also kills its PTY. Never do that before DELETE succeeds.
    if (!alreadyClosed && row.run.kind === "running") await closeIfLive(shell, row.terminal);
    forget(row.terminal);
    rows = rows.filter((r) => r.terminal !== row.terminal);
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
      await closeTerminalConfirmed(row, result.kind === "ended");
    });
  }

  function startAgain(row: TerminalRow): void {
    void runAction(async () => {
      const opened = await shell.openTerminal({ cwd: row.cwd, cols: row.cols, rows: row.rows });
      if (disposed) return shell.closeTerminal(opened.id);
      const next = toRow(
        opened.terminal ?? { id: opened.id, cwd: row.cwd, cols: row.cols, rows: row.rows },
      );
      rows = rows.map((r) => (r.terminal === row.terminal ? next : r));
      forget(row.terminal);
      wantedId = next.terminal;
      attachSocket(next.terminal, opened.wsUrl);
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
    if (disposed) return;
    // A delta can contain no rows at all. Keep the latest version of each
    // row so returning to a background terminal restores the whole viewport.
    let cache = frames.get(terminalId);
    if (!cache) {
      cache = { latest: frame, lines: new Map() };
      frames.set(terminalId, cache);
    } else if (frame.Dirty === "full" || cache.latest.Rows !== frame.Rows || cache.latest.Cols !== frame.Cols) {
      cache.lines.clear();
    }
    cache.latest = frame;
    for (const row of frame.Changed ?? []) cache.lines.set(row.Y, row);
    const meta = screenMeta.get(terminalId);
    const title = frame.Title || meta?.title || "";
    const seq = (meta?.seq ?? 0) + 1;
    screenMeta.set(terminalId, { terminal: terminalId, title, reachable: true, seq });
    if (activeViewId === terminalId && activeView) {
      activeView.drawFrame(frame);
      seenSeq.set(terminalId, seq);
    } else if ((meta?.seq ?? 0) === (seenSeq.get(terminalId) ?? 0)) {
      render();
      return;
    }
    if (title !== (meta?.title ?? "")) render();
  }

  async function refresh(): Promise<void> {
    await load(false);
  }

  async function load(keepError: boolean): Promise<void> {
    if (disposed) return;
    if (pending) {
      refreshAgain = true;
      return;
    }
    refreshAgain = false;
    const request = ++revision;
    loading = request;
    const state = shell.getState();
    const cwd = state.activeSession?.cwd || state.cwd || "";
    try {
      const listed = await shell.listTerminals();
      if (overtaken(request)) return;
      if (!keepError) errorText = undefined;
      home = listed.home;
      if (!listed.supported) {
        where = {
          kind: "disabled",
          reason: listed.reason || MESSAGES.remoteDisabled,
        };
        if (sockets.size) errorText = where.reason;
        rows = rows.filter((row) => sockets.has(row.terminal));
        render();
        return;
      }
      where = cwd ? { kind: "somewhere", cwd } : { kind: "nowhere" };
      const live = listed.terminals.map(toRow);
      for (const row of rows) {
        if (live.some((other) => other.terminal === row.terminal)) continue;
        if (row.run.kind === "ended" || sockets.has(row.terminal)) live.push(row);
        else forget(row.terminal);
      }
      rows = live;
      wantedId = shownOf(rows, wantedId)?.terminal;
      render();
    } catch (err) {
      if (overtaken(request)) return;
      errorText = err instanceof Error ? err.message : String(err || MESSAGES.remoteDisabled);
      where = {
        kind: "disabled",
        reason: errorText,
      };
      render();
    }
  }

  // Whether something newer than list `request` changed the rows. Unless that is another list, load one again.
  function overtaken(request: number): boolean {
    if (disposed) return true;
    if (request === revision) return false;
    if (loading === request) {
      if (pending) refreshAgain = true;
      else void load(true);
    }
    return true;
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
    const cancel = () => {
      busy = null;
      lostFocus = `[data-terminals-kill="${prompt.row.terminal}"]`;
      render();
    };
    cancelBtn.addEventListener("click", cancel);
    sheet.addEventListener("keydown", (ev) => {
      if ((ev as KeyboardEvent).key !== "Escape") return;
      ev.preventDefault();
      ev.stopPropagation();
      cancel();
    });

    const killBtn = el("button", "pgt-btn pgt-btn-danger", {
      type: "button",
      "data-terminals-busy-confirm": prompt.row.terminal,
    });
    killBtn.textContent = MESSAGES.killAct;
    killBtn.addEventListener("click", () => {
      if (pending) return; // The question stays until it can be answered.
      const target = prompt.row;
      busy = null;
      lostFocus = `[data-terminals-kill="${target.terminal}"]`;
      void runAction(() => closeTerminalConfirmed(target));
    });

    actions.append(cancelBtn, killBtn);
    sheet.append(title, text, actions);
    return sheet;
  }

  function restoreFocus(): void {
    if (!lostFocus) return;
    let target = root.querySelector<HTMLElement>(lostFocus);
    if (target && inHidden(root, target)) target = root.querySelector<HTMLElement>("[data-terminals-switcher]");
    if (!target || (target as HTMLButtonElement).disabled) {
      if (pending) return; // It is back when the action is done.
      const field = activeView?.field;
      target = field && !field.disabled ? field : root.querySelector<HTMLElement>("[data-terminals-new]");
    }
    lostFocus = undefined;
    target?.focus({ preventScroll: true });
  }

  function render(): void {
    if (disposed) return;
    const active = document.activeElement;
    if (active && isWithin(root, active)) lostFocus = selectorOf(active) ?? lostFocus;
    else if (active && active !== document.body && isWithin(document.documentElement, active)) lostFocus = undefined;
    const open = MENU_TRIGGERS.filter((name) =>
      root.querySelector(`[${name}]`)?.getAttribute("aria-expanded") === "true");

    renderParts();
    const asks = busy !== askedBusy;
    if (asks) {
      askedBusy = busy;
      const sheet = renderBusySheet();
      modal.replaceChildren(...(sheet ? [sheet] : []));
    }

    for (const name of open) {
      const trigger = root.querySelector<HTMLButtonElement>(`[${name}]`);
      if (trigger && !trigger.disabled && trigger.getAttribute("aria-expanded") === "false") trigger.click();
    }
    if (active && isWithin(root, active)) lostFocus = undefined;
    else restoreFocus();
    if (asks) modal.querySelector<HTMLElement>("[data-terminals-busy-cancel]")?.focus();
  }

  function renderParts(): void {
    const narrow = isNarrow();
    setBoolAttr(root, "data-narrow", narrow);
    clearEl(switcher);
    clearEl(errors);
    clearEl(footer);

    const shown = shownOf(rows, wantedId);
    const socket = shown && sockets.get(shown.terminal);
    const connection: ConnectionState = socket?.readyState === 1 ? "connected"
      : socket?.readyState === 0 ? "connecting" : "disconnected";
    const screens = Array.from(screenMeta.values());
    const unseen = computeUnseenSet(rows, screens, shown?.terminal, seenSeq, seenEnded);

    const controls: PaneControls = {
      where,
      home,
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
      switcher.append(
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
      errors.append(errEl);
    }

    if (!shown) {
      activeView?.stop();
      activeView = null;
      activeViewId = undefined;
      body.replaceChildren(createEmptyPane(controls));
    } else {
      if (activeViewId !== shown.terminal || !activeView) {
        activeView?.stop();
        activeViewId = shown.terminal;
        const cache = frames.get(shown.terminal);
        activeView = createTerminalView({
          terminal: shown.terminal,
          run: shown.run,
          initialFrame: cache && { ...cache.latest, Dirty: "full", Changed: Array.from(cache.lines.values()) },
          showKeyRow: opts.showKeyRow,
          onSend: (msg) => sendToSocket(shown.terminal, msg),
        });
        body.replaceChildren(activeView.element);
      }
      activeView.setConnectionState(connection);
    }

    if (!narrow) {
      const props = { controls, rows, screens, shown, unseen, nameCache };
      if (listNav) {
        updateTerminalList(listNav, props);
      } else {
        const [splitter, nav] = createTerminalList(props);
        listNav = nav;
        list.append(splitter, nav);
      }
    } else {
      clearEl(list);
      listNav = null;
    }

    if (shown) {
      const meta = screenMeta.get(shown.terminal);
      footer.append(
        createTerminalFooter({
          controls,
          row: shown,
          connection,
          reachable: connection !== "disconnected" && (meta?.reachable ?? true),
        }),
      );
    } else {
      const opens = createOpensFooter(controls);
      if (opens) footer.append(opens);
    }
  }

  render();

  return {
    element: root,
    refresh,
    selectTerminal,
    openNew,
    ingestFrame,
    dispose: () => {
      disposed = true;
      observer?.disconnect();
      systemLight?.removeEventListener?.("change", syncTheme);
      stopFollowing();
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
