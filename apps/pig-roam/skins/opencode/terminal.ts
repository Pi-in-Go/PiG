// Integrated PTY terminal pane for `@pig-roam/skin-opencode`.
// Uses real `@xterm/xterm@6.0.0` + `@xterm/addon-fit@0.11.0` + `@xterm/addon-webgl@0.19.0` (MIT)
// served from `/plugins/@pig-roam/skin-opencode/assets/`, backed by PiG Roam's Shell API
// (`listTerminals`, `openTerminal`, `resizeTerminal`, `closeTerminal`) over binary WebSocket frames.
//
// No fake/fallback screen: if xterm cannot load or cannot run cleanly under CSP `style-src 'self'`,
// the terminal pane is not drawn.

import type { PiGRoamShell } from "@pig-roam/app/v1/web";
import { iconSvg } from "./icons";
import type { OpenCodeStore } from "./state";

const PLUGIN_NAME = "@pig-roam/skin-opencode";

interface XtermCell {
  getChars(): string;
  getFgColor(): number;
  getFgColorMode(): number;
  isFgPalette(): boolean;
  isFgRGB(): boolean;
  isFgDefault(): boolean;
}

interface XtermBufferLine {
  translateToString(trimRight?: boolean): string;
  getCell(x: number): XtermCell | undefined;
}

interface XtermBuffer {
  type: "normal" | "alternate";
  cursorX: number;
  cursorY: number;
  baseY: number;
  viewportY: number;
  length: number;
  getLine(y: number): XtermBufferLine | undefined;
}

export interface XtermInstance {
  open(parent: HTMLElement): void;
  write(data: string | Uint8Array, cb?: () => void): void;
  focus(): void;
  resize(cols: number, rows: number): void;
  clear(): void;
  loadAddon(addon: unknown): void;
  onData(cb: (data: string) => void): { dispose(): void };
  onResize(cb: (ev: { cols: number; rows: number }) => void): { dispose(): void };
  dispose(): void;
  cols: number;
  rows: number;
  options: Record<string, unknown>;
  buffer: {
    active: XtermBuffer;
    normal: XtermBuffer;
    alternate: XtermBuffer;
  };
}

interface XtermFitAddon {
  fit(): void;
  proposeDimensions(): { cols: number; rows: number } | undefined;
  dispose?(): void;
}

interface XtermWebglAddon {
  onContextLoss?(cb: () => void): void;
  dispose(): void;
}

interface XtermModules {
  Terminal: new (opts?: Record<string, unknown>) => XtermInstance;
  FitAddon: new () => XtermFitAddon;
  WebglAddon?: new () => XtermWebglAddon;
}

let xtermCache: Promise<XtermModules | null> | null = null;
let xtermCssInjected = false;

function assetUrl(shell: PiGRoamShell, relPath: string): string {
  if (typeof shell.pluginAssetUrl === "function") {
    return shell.pluginAssetUrl(PLUGIN_NAME, relPath);
  }
  return `/plugins/${PLUGIN_NAME}/assets/${relPath}`;
}

function ensureXtermCss(shell: PiGRoamShell): void {
  if (xtermCssInjected || typeof document === "undefined") return;
  xtermCssInjected = true;
  if (document.querySelector('link[data-opencode-xterm-css="1"]')) return;
  const link = document.createElement("link");
  link.rel = "stylesheet";
  link.href = assetUrl(shell, "xterm.css");
  link.dataset.opencodeXtermCss = "1";
  document.head.appendChild(link);
}

function loadScriptOnce(url: string, key: string): Promise<boolean> {
  const { promise, resolve } = Promise.withResolvers<boolean>();
  if (typeof document === "undefined") {
    resolve(false);
    return promise;
  }
  const existing = document.querySelector(`script[data-opencode-script="${key}"]`);
  if (existing) {
    if (existing.getAttribute("data-loaded") === "1") {
      resolve(true);
      return promise;
    }
    existing.addEventListener("load", () => resolve(true), { once: true });
    existing.addEventListener("error", () => resolve(false), { once: true });
    return promise;
  }
  const s = document.createElement("script");
  s.src = url;
  s.async = false;
  s.dataset.opencodeScript = key;
  s.onload = () => {
    s.dataset.loaded = "1";
    resolve(true);
  };
  s.onerror = () => resolve(false);
  document.head.appendChild(s);
  return promise;
}

async function loadXterm(shell: PiGRoamShell): Promise<XtermModules | null> {
  if (xtermCache) return xtermCache;
  xtermCache = (async () => {
    try {
      ensureXtermCss(shell);
      const okMain = await loadScriptOnce(assetUrl(shell, "xterm.js"), "xterm");
      const okFit = await loadScriptOnce(assetUrl(shell, "addon-fit.js"), "addon-fit");
      await loadScriptOnce(assetUrl(shell, "addon-webgl.js"), "addon-webgl");
      if (!okMain || !okFit) return null;
      const g = globalThis as unknown as {
        Terminal?: XtermModules["Terminal"];
        FitAddon?: { FitAddon?: XtermModules["FitAddon"] };
        WebglAddon?: { WebglAddon?: XtermModules["WebglAddon"] };
      };
      const Terminal = g.Terminal;
      const FitAddon = g.FitAddon?.FitAddon;
      const WebglAddon = g.WebglAddon?.WebglAddon;
      if (!Terminal || !FitAddon) return null;
      return { Terminal, FitAddon, WebglAddon };
    } catch {
      return null;
    }
  })();
  return xtermCache;
}

function buildXtermTheme(theme: "dark" | "light"): Record<string, string> {
  if (theme === "light") {
    return {
      background: "#fafafa",
      foreground: "#1e1e1e",
      cursor: "#1e1e1e",
      selectionBackground: "rgba(59, 92, 246, 0.2)",
      black: "#1e1e1e",
      red: "#dc2626",
      green: "#16a34a",
      yellow: "#ca8a04",
      blue: "#2563eb",
      magenta: "#9333ea",
      cyan: "#0891b2",
      white: "#f4f4f5",
    };
  }
  return {
    background: "#080808",
    foreground: "#ececec",
    cursor: "#ececec",
    selectionBackground: "rgba(96, 165, 250, 0.28)",
    black: "#161616",
    red: "#ef4444",
    green: "#22c55e",
    yellow: "#eab308",
    blue: "#3b82f6",
    magenta: "#a855f7",
    cyan: "#06b6d4",
    white: "#ececec",
  };
}

export interface TerminalController {
  checkSupport(shell: PiGRoamShell): Promise<boolean>;
  isSupported(): boolean;
  mount(host: HTMLElement, shell: PiGRoamShell, store: OpenCodeStore): void;
  dispose(shell: PiGRoamShell): void;
}

export function createTerminalController(): TerminalController {
  let supported = false;
  let checked = false;
  let termId: string | null = null;
  let ws: WebSocket | null = null;
  let xterm: XtermInstance | null = null;
  let fitAddon: XtermFitAddon | null = null;
  let webglAddon: XtermWebglAddon | null = null;
  let statusText = "Idle";
  let statusEl: HTMLSpanElement | null = null;
  let termContainer: HTMLDivElement | null = null;
  let resizeObs: ResizeObserver | null = null;
  let onDataDisp: { dispose(): void } | null = null;
  let onResizeDisp: { dispose(): void } | null = null;
  let lastCols = 80;
  let lastRows = 16;
  let shellLabel = "Terminal";
  let titleLabelEl: HTMLSpanElement | null = null;

  function setStatus(s: string): void {
    statusText = s;
    if (statusEl) statusEl.textContent = s;
  }

  function sendInput(data: string): void {
    if (!ws || ws.readyState !== WebSocket.OPEN) return;
    ws.send(new TextEncoder().encode(data));
  }

  function sendResize(shell: PiGRoamShell, cols: number, rows: number): void {
    if (cols < 2 || rows < 2) return;
    if (cols === lastCols && rows === lastRows) return;
    lastCols = cols;
    lastRows = rows;
    if (ws && ws.readyState === WebSocket.OPEN) {
      ws.send(JSON.stringify({ type: "resize", cols, rows }));
    } else if (termId && typeof shell.resizeTerminal === "function") {
      void shell.resizeTerminal(termId, cols, rows).catch(() => {});
    }
  }

  async function ensureConnected(shell: PiGRoamShell, store: OpenCodeStore, cols: number, rows: number): Promise<void> {
    if (ws && (ws.readyState === WebSocket.OPEN || ws.readyState === WebSocket.CONNECTING)) return;
    if (typeof shell.openTerminal !== "function") return;
    setStatus("Connecting...");
    try {
      const st = shell.getState();
      const res = await shell.openTerminal({ cwd: st.cwd || undefined, cols, rows });
      termId = res.id;
      if (res.terminal?.shell) {
        const base = res.terminal.shell.split(/[\\/]/).filter(Boolean).pop() || res.terminal.shell;
        shellLabel = base;
        if (titleLabelEl) titleLabelEl.textContent = base;
      }
      lastCols = cols;
      lastRows = rows;
      // The single-use ticket in wsUrl authenticates the upgrade (internal/server/terminal.go
      // consumeTicket). The sign-in token is not offered as a subprotocol: the server selects
      // none, and a browser fails a handshake whose offered subprotocols get no answer.
      const parsed = new URL(res.wsUrl, window.location.href);
      if (parsed.host !== window.location.host) {
        throw new Error("Refusing cross-origin terminal WebSocket URL");
      }
      parsed.protocol = window.location.protocol === "https:" ? "wss:" : "ws:";
      const sock = new WebSocket(parsed.toString());
      sock.binaryType = "arraybuffer";
      ws = sock;

      sock.onopen = () => {
        setStatus("Connected");
        if (lastCols > 0 && lastRows > 0) {
          sock.send(JSON.stringify({ type: "resize", cols: lastCols, rows: lastRows }));
        }
      };
      sock.onmessage = (ev) => {
        if (!xterm) return;
        if (ev.data instanceof ArrayBuffer) {
          xterm.write(new Uint8Array(ev.data));
        } else if (typeof ev.data === "string") {
          xterm.write(ev.data);
        }
      };
      sock.onerror = () => {
        setStatus("Error");
      };
      sock.onclose = () => {
        if (ws === sock) ws = null;
        setStatus("Exited");
      };
    } catch (err) {
      setStatus("Failed");
      store.toast(err instanceof Error ? err.message : String(err), "danger");
    }
  }

  async function closeActive(shell: PiGRoamShell, store: OpenCodeStore): Promise<void> {
    if (resizeObs) {
      resizeObs.disconnect();
      resizeObs = null;
    }
    if (onDataDisp) {
      onDataDisp.dispose();
      onDataDisp = null;
    }
    if (onResizeDisp) {
      onResizeDisp.dispose();
      onResizeDisp = null;
    }
    if (webglAddon) {
      try { webglAddon.dispose(); } catch { /* ignore */ }
      webglAddon = null;
    }
    if (xterm) {
      try { xterm.dispose(); } catch { /* ignore */ }
      xterm = null;
      fitAddon = null;
    }
    if (termContainer) {
      termContainer.remove();
      termContainer = null;
    }
    if (ws) {
      try { ws.close(); } catch { /* ignore */ }
      ws = null;
    }
    if (termId && typeof shell.closeTerminal === "function") {
      const id = termId;
      termId = null;
      try {
        await shell.closeTerminal(id);
      } catch (err) {
        store.toast(err instanceof Error ? err.message : String(err), "danger");
      }
    }
    const win = globalThis as unknown as { __opencodeXterm?: XtermInstance | null };
    win.__opencodeXterm = null;
    setStatus("Closed");
  }

  return {
    async checkSupport(shell: PiGRoamShell): Promise<boolean> {
      if (checked) return supported;
      checked = true;
      if (typeof shell.listTerminals !== "function") {
        supported = false;
        return false;
      }
      try {
        const [res, mods] = await Promise.all([shell.listTerminals(), loadXterm(shell)]);
        supported = Boolean(res?.supported && mods);
      } catch {
        supported = false;
      }
      return supported;
    },

    isSupported(): boolean {
      return supported;
    },

    mount(host: HTMLElement, shell: PiGRoamShell, store: OpenCodeStore): void {
      host.innerHTML = "";
      host.className = "oc-bottom-panel";
      host.setAttribute("data-opencode-terminal", "1");

      const bar = document.createElement("div");
      bar.className = "oc-term-bar";

      const titleWrap = document.createElement("div");
      titleWrap.className = "oc-term-title";
      titleWrap.innerHTML = iconSvg("terminal", 14);
      titleLabelEl = document.createElement("span");
      titleLabelEl.textContent = shellLabel;
      titleWrap.appendChild(titleLabelEl);
      statusEl = document.createElement("span");
      statusEl.className = "oc-faint-xs";
      statusEl.textContent = statusText;
      titleWrap.appendChild(statusEl);
      bar.appendChild(titleWrap);

      const actions = document.createElement("div");
      actions.className = "oc-row-gap-4";

      const clearBtn = document.createElement("button");
      clearBtn.type = "button";
      clearBtn.className = "oc-tb-btn";
      clearBtn.setAttribute("aria-label", "Clear terminal");
      clearBtn.title = "Clear terminal";
      clearBtn.innerHTML = iconSvg("trash", 14);
      clearBtn.onclick = () => {
        xterm?.clear();
      };
      actions.appendChild(clearBtn);

      const closeBtn = document.createElement("button");
      closeBtn.type = "button";
      closeBtn.className = "oc-tb-btn";
      closeBtn.setAttribute("aria-label", "Close terminal");
      closeBtn.title = "Close terminal (⌘J)";
      closeBtn.innerHTML = iconSvg("close", 14);
      closeBtn.onclick = async () => {
        await closeActive(shell, store);
        store.set({ bottomPanelOpen: false });
      };
      actions.appendChild(closeBtn);
      bar.appendChild(actions);
      host.appendChild(bar);

      // Re-attach existing live xterm container across re-renders so the PTY stays alive
      if (xterm && termContainer) {
        xterm.options.theme = buildXtermTheme(shell.getState().theme === "light" ? "light" : "dark");
        host.appendChild(termContainer);
        try { fitAddon?.fit(); } catch { /* ignore */ }
        return;
      }

      termContainer = document.createElement("div");
      termContainer.className = "oc-term-host";
      host.appendChild(termContainer);

      void loadXterm(shell).then((mods) => {
        if (!mods || !termContainer || !host.isConnected) {
          store.set({ bottomPanelOpen: false });
          return;
        }
        const term = new mods.Terminal({
          allowProposedApi: true,
          cursorBlink: true,
          fontFamily: '"OpenMono", ui-monospace, SFMono-Regular, Menlo, monospace',
          fontSize: 12.5,
          lineHeight: 1.25,
          theme: buildXtermTheme(shell.getState().theme === "light" ? "light" : "dark"),
        });
        const fit = new mods.FitAddon();
        term.loadAddon(fit);
        term.open(termContainer);

        // Prefer WebGL canvas renderer so no inline <style> elements are needed by DOM renderer.
        if (mods.WebglAddon) {
          try {
            const wgl = new mods.WebglAddon();
            wgl.onContextLoss?.(() => {
              try { wgl.dispose(); } catch { /* ignore */ }
              webglAddon = null;
            });
            term.loadAddon(wgl);
            webglAddon = wgl;
            host.setAttribute("data-terminal-renderer", "webgl");
          } catch {
            host.setAttribute("data-terminal-renderer", "dom");
          }
        } else {
          host.setAttribute("data-terminal-renderer", "dom");
        }

        try { fit.fit(); } catch { /* ignore */ }

        xterm = term;
        fitAddon = fit;
        const win = globalThis as unknown as { __opencodeXterm?: XtermInstance | null };
        win.__opencodeXterm = term;

        onDataDisp = term.onData((data) => sendInput(data));
        onResizeDisp = term.onResize(({ cols, rows }) => sendResize(shell, cols, rows));

        if (typeof ResizeObserver !== "undefined") {
          resizeObs?.disconnect();
          resizeObs = new ResizeObserver(() => {
            if (!fitAddon || !xterm) return;
            try {
              fitAddon.fit();
              sendResize(shell, xterm.cols, xterm.rows);
            } catch { /* ignore */ }
          });
          resizeObs.observe(termContainer);
        }

        void ensureConnected(shell, store, term.cols || 80, term.rows || 16);
      });
    },

    dispose(shell: PiGRoamShell): void {
      if (resizeObs) {
        resizeObs.disconnect();
        resizeObs = null;
      }
      if (onDataDisp) {
        onDataDisp.dispose();
        onDataDisp = null;
      }
      if (onResizeDisp) {
        onResizeDisp.dispose();
        onResizeDisp = null;
      }
      if (webglAddon) {
        try { webglAddon.dispose(); } catch { /* ignore */ }
        webglAddon = null;
      }
      if (xterm) {
        try { xterm.dispose(); } catch { /* ignore */ }
        xterm = null;
        fitAddon = null;
      }
      termContainer = null;
      if (ws) {
        try { ws.close(); } catch { /* ignore */ }
        ws = null;
      }
      if (termId && typeof shell.closeTerminal === "function") {
        const id = termId;
        termId = null;
        void shell.closeTerminal(id).catch(() => {});
      }
      const win = globalThis as unknown as { __opencodeXterm?: XtermInstance | null };
      win.__opencodeXterm = null;
    },
  };
}
