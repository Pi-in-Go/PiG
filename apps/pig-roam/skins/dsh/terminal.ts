// Integrated PTY terminal tab for the DSH right sidebar.
// Loads upstream's exact @xterm/xterm@6.0.0 + @xterm/addon-fit@0.11.0 (+ @xterm/addon-webgl@0.19.0)
// from /plugins/@pig-roam/skin-dsh/assets/ and attaches to PiG Roam's shell.openTerminal WebSocket.
// Redirects xterm's 3 internal <style> elements into constructable CSSStyleSheet via
// document.adoptedStyleSheets so it runs with 0 CSP violations under strict style-src 'self'.

import type { PiGRoamShell } from "@pig-roam/app/v1/web";

interface XtermTerminal {
  loadAddon(addon: unknown): void;
  open(el: HTMLElement): void;
  write(data: string | Uint8Array): void;
  onData(cb: (data: string) => void): { dispose(): void };
  focus(): void;
  dispose(): void;
  cols: number;
  rows: number;
  options: Record<string, unknown>;
  buffer: { active: unknown };
}

interface XtermFitAddon {
  fit(): void;
}

interface XtermModules {
  Terminal: new (opts?: Record<string, unknown>) => XtermTerminal;
  FitAddon: new () => XtermFitAddon;
  WebglAddon?: new () => unknown;
}

interface LiveTerminalSession {
  tabId: string;
  terminalId: string | null;
  ws: WebSocket | null;
  xterm: XtermTerminal | null;
  fit: XtermFitAddon | null;
  resizeObserver: ResizeObserver | null;
  adoptedSheets: CSSStyleSheet[];
  container: HTMLElement;
  statusEl: HTMLElement;
  disposed: boolean;
  connected: boolean;
  onDataDisp: { dispose(): void } | null;
}

const sessions = new Map<string, LiveTerminalSession>();
let xtermModPromise: Promise<XtermModules> | null = null;
let xtermCssLoaded = false;

function assetUrl(shell: PiGRoamShell, rel: string): string {
  return typeof shell.pluginAssetUrl === "function"
    ? shell.pluginAssetUrl("@pig-roam/skin-dsh", rel)
    : `/plugins/@pig-roam/skin-dsh/assets/${rel}`;
}

function ensureXtermCss(shell: PiGRoamShell): void {
  if (xtermCssLoaded || typeof document === "undefined") return;
  xtermCssLoaded = true;
  const href = assetUrl(shell, "xterm.css");
  if (!document.querySelector(`link[data-dsh-xterm-css="true"]`)) {
    const link = document.createElement("link");
    link.rel = "stylesheet";
    link.href = href;
    link.dataset.dshXtermCss = "true";
    document.head.appendChild(link);
  }
}

function loadScriptOnce(src: string): Promise<void> {
  const { promise, resolve, reject } = Promise.withResolvers<void>();
  const existing = document.querySelector(`script[data-dsh-src="${src}"]`);
  if (existing) {
    if (existing.getAttribute("data-loaded") === "true") {
      resolve();
      return promise;
    }
    existing.addEventListener("load", () => resolve(), { once: true });
    existing.addEventListener("error", () => reject(new Error(`Failed to load ${src}`)), { once: true });
    return promise;
  }
  const s = document.createElement("script");
  s.src = src;
  s.async = false;
  s.setAttribute("data-dsh-src", src);
  s.onload = () => {
    s.setAttribute("data-loaded", "true");
    resolve();
  };
  s.onerror = () => reject(new Error(`Failed to load ${src}`));
  document.head.appendChild(s);
  return promise;
}

function loadXtermModules(shell: PiGRoamShell): Promise<XtermModules> {
  if (!xtermModPromise) {
    ensureXtermCss(shell);
    const xtermUrl = assetUrl(shell, "xterm.js");
    const fitUrl = assetUrl(shell, "addon-fit.js");
    const webglUrl = assetUrl(shell, "addon-webgl.js");
    xtermModPromise = loadScriptOnce(xtermUrl)
      .then(() => Promise.all([loadScriptOnce(fitUrl), loadScriptOnce(webglUrl).catch(() => {})]))
      .then(() => {
        const g = globalThis as Record<string, any>;
        const Terminal = g.Terminal;
        const FitAddon = g.FitAddon?.FitAddon || g.FitAddon;
        const WebglAddon = g.WebglAddon?.WebglAddon || g.WebglAddon;
        if (!Terminal || !FitAddon) {
          throw new Error("xterm globals not initialized");
        }
        return { Terminal, FitAddon, WebglAddon };
      });
  }
  return xtermModPromise;
}

// Intercepts xterm's synchronous createElement('style') calls during open() and redirects
// their CSS text into constructable CSSStyleSheet instances on document.adoptedStyleSheets.
// This avoids inline <style> elements blocked by Chord's strict `style-src 'self'` CSP.
function runWithAdoptedStyleSink(adoptedOut: CSSStyleSheet[], fn: () => void): void {
  const origCreate = Document.prototype.createElement;
  Document.prototype.createElement = function (this: Document, tagName: string, options?: ElementCreationOptions) {
    if (String(tagName).toLowerCase() === "style" && typeof CSSStyleSheet !== "undefined" && "adoptedStyleSheets" in document) {
      const sheet = new CSSStyleSheet();
      document.adoptedStyleSheets = [...document.adoptedStyleSheets, sheet];
      adoptedOut.push(sheet);
      const stub = origCreate.call(this, "meta");
      stub.setAttribute("data-dsh-adopted-style", "true");
      let cssText = "";
      const sync = (v: unknown) => {
        cssText = String(v ?? "");
        try {
          sheet.replaceSync(cssText);
        } catch {
          // ignore partial CSS rules
        }
      };
      Object.defineProperty(stub, "textContent", { get: () => cssText, set: sync, configurable: true });
      Object.defineProperty(stub, "innerHTML", { get: () => cssText, set: sync, configurable: true });
      stub.remove = () => {
        document.adoptedStyleSheets = document.adoptedStyleSheets.filter((s) => s !== sheet);
        Element.prototype.remove.call(stub);
      };
      return stub;
    }
    return origCreate.call(this, tagName, options);
  } as typeof Document.prototype.createElement;
  try {
    fn();
  } finally {
    Document.prototype.createElement = origCreate;
  }
}

function buildXtermTheme(theme: "dark" | "light"): Record<string, string> {
  if (theme === "dark") {
    return {
      background: "#131314",
      foreground: "#f4f6f9",
      cursor: "#f4f6f9",
      selectionBackground: "rgba(122, 170, 255, 0.28)",
    };
  }
  return {
    background: "#ffffff",
    foreground: "#161b26",
    cursor: "#161b26",
    selectionBackground: "rgba(57, 100, 254, 0.2)",
  };
}

export function mountTerminalTab(
  hostEl: HTMLElement,
  tabId: string,
  shell: PiGRoamShell,
  theme: "dark" | "light",
  cwd?: string
): void {
  let sess = sessions.get(tabId);
  if (sess && !sess.disposed) {
    hostEl.appendChild(sess.container);
    if (sess.xterm) {
      sess.xterm.options.theme = buildXtermTheme(theme);
    }
    try {
      sess.fit?.fit();
    } catch {
      // ignore layout timing
    }
    return;
  }

  const container = document.createElement("section");
  container.className = "dsh-term-root";
  container.dataset.sidebarTerminal = "true";
  container.dataset.terminalTabId = tabId;

  const statusEl = document.createElement("div");
  statusEl.className = "dsh-term-status";
  statusEl.setAttribute("role", "status");
  statusEl.textContent = "Connecting terminal...";
  container.appendChild(statusEl);

  const screenEl = document.createElement("div");
  screenEl.className = "dsh-term-screen";
  container.appendChild(screenEl);

  hostEl.appendChild(container);

  sess = {
    tabId,
    terminalId: null,
    ws: null,
    xterm: null,
    fit: null,
    resizeObserver: null,
    adoptedSheets: [],
    container,
    statusEl,
    disposed: false,
    connected: false,
    onDataDisp: null,
  };
  sessions.set(tabId, sess);

  void (async () => {
    try {
      const [{ Terminal, FitAddon, WebglAddon }, openRes] = await Promise.all([
        loadXtermModules(shell),
        shell.openTerminal({ cwd, cols: 80, rows: 24 }),
      ]);
      if (sess.disposed) {
        void shell.closeTerminal(openRes.id).catch(() => {});
        return;
      }
      sess.terminalId = openRes.id;
      container.dataset.terminalId = openRes.id;
      if (openRes.terminal && "shell" in openRes.terminal && openRes.terminal.shell) {
        container.dataset.terminalShell = openRes.terminal.shell;
      }

      const xterm = new Terminal({
        cursorBlink: true,
        fontSize: 13,
        fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace',
        scrollback: 2000,
        theme: buildXtermTheme(theme),
      });
      const fit = new FitAddon();
      xterm.loadAddon(fit);
      runWithAdoptedStyleSink(sess.adoptedSheets, () => {
        xterm.open(screenEl);
        if (WebglAddon) {
          try {
            xterm.loadAddon(new WebglAddon());
          } catch {
            // Fall back cleanly to adopted-stylesheet DOM renderer if WebGL context unavailable
          }
        }
      });
      sess.xterm = xterm;
      sess.fit = fit;
      // Expose live xterm instance on the container for automated buffer/cell verification
      (container as unknown as Record<string, unknown>).__dshXterm = xterm;

      const sendResize = () => {
        if (sess.disposed || !sess.xterm || !sess.fit) return;
        try {
          sess.fit.fit();
        } catch {
          return;
        }
        const cols = Math.max(20, sess.xterm.cols || 80);
        const rows = Math.max(5, sess.xterm.rows || 24);
        if (sess.ws && sess.ws.readyState === WebSocket.OPEN) {
          sess.ws.send(JSON.stringify({ type: "resize", cols, rows }));
        } else if (sess.terminalId) {
          void shell.resizeTerminal(sess.terminalId, cols, rows).catch(() => {});
        }
      };

      // The single-use ticket in wsUrl authenticates the upgrade (internal/server/terminal.go
      // consumeTicket). The sign-in token is not offered as a subprotocol: the server selects
      // none, and a browser fails a handshake whose offered subprotocols get no answer.
      const parsed = new URL(openRes.wsUrl, window.location.href);
      if (parsed.host !== window.location.host) {
        throw new Error("Refusing cross-origin terminal WebSocket URL");
      }
      parsed.protocol = window.location.protocol === "https:" ? "wss:" : "ws:";
      const ws = new WebSocket(parsed.toString());
      ws.binaryType = "arraybuffer";
      sess.ws = ws;

      const enc = new TextEncoder();

      ws.onopen = () => {
        if (sess.disposed) return;
        sess.connected = true;
        statusEl.textContent = "";
        statusEl.dataset.hidden = "true";
        sendResize();
        xterm.focus();
      };

      ws.onmessage = (ev) => {
        if (sess.disposed) return;
        if (ev.data instanceof ArrayBuffer) {
          xterm.write(new Uint8Array(ev.data));
        } else if (typeof ev.data === "string") {
          xterm.write(ev.data);
        }
      };

      ws.onclose = () => {
        if (sess.disposed) return;
        sess.connected = false;
        statusEl.dataset.hidden = "false";
        statusEl.textContent = "Terminal disconnected";
      };

      ws.onerror = () => {
        if (sess.disposed) return;
        statusEl.dataset.hidden = "false";
        statusEl.textContent = "Terminal connection error";
      };

      sess.onDataDisp = xterm.onData((data) => {
        if (ws.readyState === WebSocket.OPEN) {
          ws.send(enc.encode(data));
        }
      });

      const ro = new ResizeObserver(() => sendResize());
      ro.observe(screenEl);
      sess.resizeObserver = ro;
    } catch (err) {
      if (!sess.disposed) {
        statusEl.dataset.hidden = "false";
        statusEl.textContent = err instanceof Error ? err.message : "Failed to start terminal";
      }
    }
  })();
}

export function disposeTerminalTab(tabId: string, shell: PiGRoamShell): void {
  const sess = sessions.get(tabId);
  if (!sess) return;
  sess.disposed = true;
  sessions.delete(tabId);
  try {
    sess.resizeObserver?.disconnect();
  } catch {}
  try {
    sess.onDataDisp?.dispose();
  } catch {}
  try {
    sess.ws?.close();
  } catch {}
  try {
    sess.xterm?.dispose();
  } catch {}
  if (typeof document !== "undefined" && "adoptedStyleSheets" in document && sess.adoptedSheets.length > 0) {
    const rm = new Set(sess.adoptedSheets);
    document.adoptedStyleSheets = document.adoptedStyleSheets.filter((s) => !rm.has(s));
  }
  if (sess.terminalId) {
    void shell.closeTerminal(sess.terminalId).catch(() => {});
  }
}

export function disposeAllTerminals(shell: PiGRoamShell): void {
  for (const tabId of [...sessions.keys()]) {
    disposeTerminalTab(tabId, shell);
  }
}
