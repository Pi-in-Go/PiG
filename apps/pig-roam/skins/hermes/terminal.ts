// Integrated PTY terminal deck backed by PiG Roam's /api/terminals WebSocket + @xterm/xterm 6.0.0.
// Only mounted when shell.listTerminals().supported === true.

import type { PiGRoamShell } from "@pig-roam/app/v1/web";
import { ICONS } from "./icons";
import type { HermesStore } from "./state";
// @ts-ignore Vendored ESM builds of @xterm/xterm@6.0.0 and @xterm/addon-fit@0.11.0 (MIT; see NOTICE.md and assets/LICENSE-xterm.txt)
import { Terminal } from "./assets/xterm.mjs";
// @ts-ignore Vendored ESM build of @xterm/addon-fit@0.11.0
import { FitAddon } from "./assets/addon-fit.mjs";

const PLUGIN_NAME = "@pig-roam/skin-hermes";

interface XtermInstance {
  loadAddon(addon: FitAddonInstance): void;
  open(container: HTMLElement): void;
  write(data: string | Uint8Array): void;
  onData(cb: (data: string) => void): { dispose(): void };
  focus(): void;
  dispose(): void;
  cols: number;
  rows: number;
  options: Record<string, unknown>;
}
interface FitAddonInstance {
  fit(): void;
  proposeDimensions(): { cols: number; rows: number } | undefined;
}
const DEFAULT_TERMINAL_FONT_FAMILY =
  "'JetBrains Mono', 'Cascadia Code', 'SF Mono', Menlo, Consolas, monospace";

interface LiveTerminal {
  id: string;
  title: string;
  cwd: string;
  ws: WebSocket;
  term: XtermInstance;
  fit: FitAddonInstance;
  mountEl: HTMLElement;
  ro: ResizeObserver | null;
  disposeCspSheets: () => void;
  closed: boolean;
}
let xtermCssLoaded = false;

function ensureXtermCss(shell: PiGRoamShell): void {
  if (xtermCssLoaded || typeof document === "undefined") return;
  xtermCssLoaded = true;
  if (document.querySelector('link[data-hermes-xterm-css="1"]')) return;
  const link = document.createElement("link");
  link.rel = "stylesheet";
  link.href = shell.pluginAssetUrl(PLUGIN_NAME, "xterm.css");
  link.setAttribute("data-hermes-xterm-css", "1");
  document.head.appendChild(link);
}

// Written against @xterm/xterm@6.0.0 (vendored in assets/xterm.mjs).
// xterm.js 6.0.0's DOM renderer and viewport create 3 internal <style> elements (one on
// mainDocument and two on ownerDocument) and assign .textContent. Under Chord's strict
// `style-src 'self'` CSP, inline <style> elements without a nonce trigger `style-src-elem`
// violations. Scoping document.createElement("style") during term.open() to return a hidden
// stub whose .textContent updates an adopted CSSStyleSheet routes all 3 into
// document.adoptedStyleSheets with 0 CSP violations, restored in finally and disposed on close.
function withCspSafeStyleCreation<T>(fn: () => T): { result: T; dispose: () => void } {
  const sheets: CSSStyleSheet[] = [];
  const realDoc = document;
  const origCreateElement = realDoc.createElement.bind(realDoc);

  (realDoc as any).createElement = (tagName: string, options?: ElementCreationOptions) => {
    if (String(tagName).toLowerCase() === "style") {
      const sheet = new CSSStyleSheet();
      sheets.push(sheet);
      realDoc.adoptedStyleSheets = [...realDoc.adoptedStyleSheets, sheet];
      const stub = origCreateElement("span");
      stub.setAttribute("data-xterm-adopted-style", "1");
      stub.style.display = "none";
      let cssText = "";
      Object.defineProperty(stub, "textContent", {
        get: () => cssText,
        set: (v: string | null) => {
          cssText = v || "";
          try {
            sheet.replaceSync(cssText);
          } catch {}
        },
        configurable: true,
      });
      return stub;
    }
    return origCreateElement(tagName, options);
  };

  let result: T;
  try {
    result = fn();
  } finally {
    (realDoc as any).createElement = origCreateElement;
  }

  return {
    result,
    dispose: () => {
      if (sheets.length > 0) {
        const set = new Set(sheets);
        realDoc.adoptedStyleSheets = realDoc.adoptedStyleSheets.filter((s) => !set.has(s));
      }
    },
  };
}
export interface TerminalDeckController {
  mount(deckEl: HTMLElement): void;
  sync(open: boolean, height: number, theme: "dark" | "light"): void;
  openNew(): Promise<void>;
  dispose(): void;
}

export function createTerminalDeckController(shell: PiGRoamShell, store: HermesStore): TerminalDeckController {
  let deckEl: HTMLElement | null = null;
  let tabsEl: HTMLElement | null = null;
  let hostEl: HTMLElement | null = null;
  let sessions: LiveTerminal[] = [];
  let activeId: string | null = null;
  let opening = false;
  let curTheme: "dark" | "light" = shell.getState().theme;

  const termTheme = (t: "dark" | "light") =>
    t === "light"
      ? { background: "#ffffff", foreground: "#1f2328", cursor: "#0053fd", selectionBackground: "#dae7fd" }
      : { background: "#0d1117", foreground: "#e6edf3", cursor: "#4a84fe", selectionBackground: "#1f3554" };

  function renderTabs() {
    if (!tabsEl || !hostEl) return;
    tabsEl.innerHTML = "";
    for (const s of sessions) {
      const tab = document.createElement("button");
      tab.type = "button";
      tab.className = "hd-term-tab";
      tab.setAttribute("data-active", String(s.id === activeId));
      tab.setAttribute("data-terminal-id", s.id);
      tab.textContent = s.title;
      tab.onclick = () => {
        activeId = s.id;
        renderTabs();
        syncVisibility();
      };
      const close = document.createElement("span");
      close.className = "hd-term-tab-close";
      close.innerHTML = ICONS.close(10);
      close.onclick = (e) => {
        e.stopPropagation();
        closeSession(s.id);
      };
      tab.appendChild(close);
      tabsEl.appendChild(tab);
    }
    syncVisibility();
  }

  function syncVisibility() {
    for (const s of sessions) {
      const active = s.id === activeId;
      s.mountEl.setAttribute("data-active", String(active));
      if (active && s.fit) {
        try {
          s.fit.fit();
          if (s.term && s.ws.readyState === WebSocket.OPEN) {
            s.ws.send(JSON.stringify({ type: "resize", cols: s.term.cols, rows: s.term.rows }));
          }
          s.term?.focus();
        } catch {
          // ignore fit errors when hidden
        }
      }
    }
  }

  function closeSession(id: string) {
    const idx = sessions.findIndex((x) => x.id === id);
    if (idx < 0) return;
    const [s] = sessions.splice(idx, 1);
    s.closed = true;
    try {
      s.ro?.disconnect();
    } catch {}
    try {
      s.ws.close();
    } catch {}
    try {
      s.term?.dispose();
    } catch {}
    try {
      s.disposeCspSheets();
    } catch {}
    s.mountEl.remove();
    shell.closeTerminal(s.id).catch(() => {});
    if (activeId === id) {
      activeId = sessions[sessions.length - 1]?.id ?? null;
    }
    if (sessions.length === 0) {
      store.set({ terminalOpen: false });
    }
    renderTabs();
  }

  async function openNew(): Promise<void> {
    if (opening || !hostEl) return;
    opening = true;
    try {
      ensureXtermCss(shell);
      if (typeof document !== "undefined" && document.fonts) {
        await document.fonts.load('11px "JetBrains Mono"').catch(() => {});
        await document.fonts.ready.catch(() => {});
      }
      const st = shell.getState();
      const res = await shell.openTerminal({ cwd: st.cwd, cols: 80, rows: 16 });
      const mountEl = document.createElement("div");
      mountEl.className = "hd-term-instance";
      mountEl.setAttribute("data-terminal-id", res.id);
      mountEl.setAttribute("data-active", "true");
      hostEl.appendChild(mountEl);

      // The single-use ticket in wsUrl authenticates the upgrade (internal/server/terminal.go
      // consumeTicket). The sign-in token is not offered as a subprotocol: the server selects
      // none, and a browser fails a handshake whose offered subprotocols get no answer.
      const parsed = new URL(res.wsUrl, window.location.href);
      if (parsed.host !== window.location.host) {
        throw new Error("Refusing cross-origin terminal WebSocket URL");
      }
      parsed.protocol = window.location.protocol === "https:" ? "wss:" : "ws:";
      const ws = new WebSocket(parsed.toString());
      ws.binaryType = "arraybuffer";

      const term: XtermInstance = new Terminal({
        allowTransparency: false,
        cursorBlink: true,
        fontFamily: DEFAULT_TERMINAL_FONT_FAMILY,
        fontSize: 11,
        fontWeight: "normal",
        fontWeightBold: "bold",
        letterSpacing: 0,
        lineHeight: 1.12,
        minimumContrastRatio: 4.5,
        theme: termTheme(curTheme),
      });
      const fit: FitAddonInstance = new FitAddon();
      term.loadAddon(fit);
      const opened = withCspSafeStyleCreation(() => {
        term.open(mountEl);
        try {
          fit.fit();
        } catch {}
      });
      (mountEl as any).__hermesXterm = term;
      const shellBase = (res.terminal as { shell?: string } | undefined)?.shell
        ? String((res.terminal as { shell?: string }).shell).split(/[\\/]/).filter(Boolean).pop()
        : "";
      const live: LiveTerminal = {
        id: res.id,
        title: shellBase || `Terminal ${sessions.length + 1}`,
        cwd: res.terminal?.cwd || st.cwd || ".",
        ws,
        term,
        fit,
        mountEl,
        ro: null,
        disposeCspSheets: opened.dispose,
        closed: false,
      };
      const sendResize = () => {
        if (!live.fit || !live.term || live.closed) return;
        try {
          live.fit.fit();
          const cols = Math.max(20, live.term.cols);
          const rows = Math.max(4, live.term.rows);
          if (ws.readyState === WebSocket.OPEN) {
            ws.send(JSON.stringify({ type: "resize", cols, rows }));
          } else {
            shell.resizeTerminal(live.id, cols, rows).catch(() => {});
          }
        } catch {}
      };

      const encoder = new TextEncoder();
      if (term) {
        term.onData((data) => {
          if (ws.readyState === WebSocket.OPEN) {
            ws.send(encoder.encode(data));
          }
        });
      }

      const decoder = new TextDecoder();
      ws.onmessage = (ev) => {
        if (!live.term) return;
        if (ev.data instanceof ArrayBuffer) {
          live.term.write(new Uint8Array(ev.data));
        } else if (typeof ev.data === "string") {
          live.term.write(ev.data);
        } else if (ev.data instanceof Blob) {
          ev.data.arrayBuffer().then((buf) => live.term?.write(decoder.decode(buf)));
        }
      };
      ws.onopen = () => {
        sendResize();
        live.term?.focus();
      };
      ws.onclose = () => {
        if (!live.closed && live.term) {
          live.term.write("\r\n[process exited]\r\n");
        }
      };

      if (typeof ResizeObserver !== "undefined") {
        const ro = new ResizeObserver(() => sendResize());
        ro.observe(mountEl);
        live.ro = ro;
      }

      sessions.push(live);
      activeId = live.id;
      renderTabs();
    } catch (err) {
      store.notify(err instanceof Error ? err.message : "Failed to open terminal", "error");
    } finally {
      opening = false;
    }
  }

  function mount(el: HTMLElement): void {
    deckEl = el;
    deckEl.innerHTML = "";
    deckEl.className = "hd-terminal-deck";
    deckEl.setAttribute("data-hermes-terminal-deck", "1");
    deckEl.setAttribute("data-open", "false");

    const hdr = document.createElement("div");
    hdr.className = "hd-pane-header";

    const left = document.createElement("div");
    left.className = "hd-inline-row";
    const title = document.createElement("span");
    title.className = "hd-term-label";
    title.innerHTML = `${ICONS.terminal(12)}<span>Terminal</span>`;
    tabsEl = document.createElement("div");
    tabsEl.className = "hd-term-tabs";
    left.append(title, tabsEl);

    const actions = document.createElement("div");
    actions.className = "hd-inline-row";
    const addBtn = document.createElement("button");
    addBtn.type = "button";
    addBtn.className = "hd-tb-btn";
    addBtn.title = "New terminal";
    addBtn.setAttribute("data-hermes-terminal-new", "1");
    addBtn.innerHTML = ICONS.plus(12);
    addBtn.onclick = () => {
      openNew();
    };
    const closeBtn = document.createElement("button");
    closeBtn.type = "button";
    closeBtn.className = "hd-tb-btn";
    closeBtn.title = "Hide terminal (⌃`)";
    closeBtn.innerHTML = ICONS.close(12);
    closeBtn.onclick = () => store.set({ terminalOpen: false });
    actions.append(addBtn, closeBtn);

    hdr.append(left, actions);

    hostEl = document.createElement("div");
    hostEl.className = "hd-terminal-host";
    hostEl.setAttribute("data-hermes-terminal-host", "1");
    hostEl.oncontextmenu = (e) => {
      e.preventDefault();
      const active = sessions.find((x) => x.id === activeId);
      if (!active) return;
      store.set({
        contextMenu: {
          x: e.clientX,
          y: e.clientY,
          items: [
            { id: "term-new", label: "New terminal", onSelect: () => { openNew(); } },
            {
              id: "term-clear",
              label: "Clear terminal",
              onSelect: () => {
                if (active.ws.readyState === WebSocket.OPEN) {
                  active.ws.send(new TextEncoder().encode("clear\n"));
                }
              },
            },
            { id: "term-close", label: "Close terminal", danger: true, onSelect: () => closeSession(active.id) },
          ],
        },
      });
    };

    deckEl.append(hdr, hostEl);
  }

  function sync(open: boolean, height: number, theme: "dark" | "light"): void {
    curTheme = theme;
    if (!deckEl) return;
    deckEl.setAttribute("data-open", String(open));
    deckEl.style.setProperty("--hd-terminal-height", `${height}px`);
    for (const s of sessions) {
      if (s.term) {
        s.term.options.theme = termTheme(theme);
      }
    }
    if (open) {
      if (sessions.length === 0) {
        openNew();
      } else {
        syncVisibility();
      }
    }
  }

  function dispose(): void {
    for (const s of [...sessions]) {
      closeSession(s.id);
    }
  }

  return { mount, sync, openNew, dispose };
}
