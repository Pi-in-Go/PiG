// Headless Chromium CDP end-to-end verification of PiG Roam's P4 GUI plugins (@pig-roam/gui-*):
// - Zero Runtime.exceptionThrown and zero Log.entryAdded error / CSP violations on boot & interaction
// - All @pig-roam/gui-* external styles.css stylesheets load 200 text/css without CSP blocks
// - Zero slot collisions on boot (no duplicate topbars, layout frames, timelines, or composers)
// - Inspector Panel <select> cycles through @pig-roam/gui-* views and coding inspector tabs cleanly
// - Desktop (1440x900) and narrow/mobile (390x844) viewports + light/dark theme toggle
// Run via: bun internal/server/testdata/roamgui_plugins_e2e.mjs
import { signIn } from "./sign_in.mjs";
import { roamBinary } from "./roam_binary.mjs";
import { spawn } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import net from "node:net";
const chromeBin = process.env.CHROME_BIN || [
  "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
  "/usr/bin/google-chrome",
  "/usr/bin/chromium",
  "/usr/bin/chromium-browser",
].find((p) => fs.existsSync(p)) || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";

function getFreePort(host = "127.0.0.1") {
  return new Promise((resolve, reject) => {
    const srv = net.createServer();
    srv.unref();
    srv.on("error", reject);
    srv.listen(0, host, () => {
      const addr = srv.address();
      const port = typeof addr === "object" && addr ? addr.port : 0;
      srv.close(() => resolve(port));
    });
  });
}

async function waitForHTTP(url, timeoutMs = 20000) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    try {
      const r = await fetch(url);
      if (r.ok) return true;
    } catch {}
    await new Promise((r) => setTimeout(r, 150));
  }
  throw new Error(`timeout waiting for ${url}`);
}

class CDPClient {
  constructor(wsUrl) {
    this.ws = new WebSocket(wsUrl);
    this.id = 0;
    this.pending = new Map();
    this.events = [];
    this.ready = new Promise((resolve, reject) => {
      this.ws.addEventListener("open", () => resolve());
      this.ws.addEventListener("error", (e) => reject(e));
    });
    this.ws.addEventListener("message", (ev) => {
      const msg = JSON.parse(String(ev.data));
      if (msg.id && this.pending.has(msg.id)) {
        const { resolve, reject } = this.pending.get(msg.id);
        this.pending.delete(msg.id);
        if (msg.error) reject(new Error(msg.error.message || JSON.stringify(msg.error)));
        else resolve(msg.result);
      } else if (msg.method) {
        this.events.push(msg);
      }
    });
  }
  async send(method, params = {}) {
    await this.ready;
    const id = ++this.id;
    return new Promise((resolve, reject) => {
      this.pending.set(id, { resolve, reject });
      this.ws.send(JSON.stringify({ id, method, params }));
    });
  }
  async evaluateInPage(expression) {
    const res = await this.send("Runtime.evaluate", {
      expression,
      awaitPromise: true,
      returnByValue: true,
    });
    if (res.exceptionDetails) {
      throw new Error("evaluateInPage exception: " + JSON.stringify(res.exceptionDetails));
    }
    return res.result?.value;
  }
  close() {
    try { this.ws.close(); } catch {}
  }
}

async function waitFor(cdp, expr, label, timeoutMs = 15000) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    const val = await cdp.evaluateInPage(expr);
    if (val) return val;
    await new Promise((r) => setTimeout(r, 120));
  }
  throw new Error(`timeout waiting for: ${label}`);
}

const tmpDir = fs.mkdtempSync(path.join("/tmp", "pg-roamgui-"));
const homeDir = path.join(tmpDir, "home");
const workDir = path.join(tmpDir, "work");
const isolatedRoot = path.join(tmpDir, "iso");
const chromeProfile = path.join(tmpDir, "chrome");
fs.mkdirSync(homeDir, { recursive: true });
fs.mkdirSync(workDir, { recursive: true });
fs.mkdirSync(isolatedRoot, { recursive: true });
fs.mkdirSync(chromeProfile, { recursive: true });
fs.writeFileSync(path.join(workDir, "README.md"), "# P4 GUI Live E2E\n\nWorkspace sample file.\n");

const roamBin = roamBinary(tmpDir, { pureGo: true });
const port = await getFreePort("127.0.0.1");
const cdpPort = await getFreePort("127.0.0.1");
const baseUrl = `http://127.0.0.1:${port}`;

const server = spawn(
  roamBin,
  ["server", "--host", "127.0.0.1", "--port", String(port), "--isolated-root", isolatedRoot, "--cwd", workDir],
  {
    cwd: workDir,
    env: {
      ...process.env,
      HOME: homeDir,
      PIG_CODING_AGENT_DIR: "",
      PI_CODING_AGENT_DIR: "",
      SHELL: "/bin/sh",
      LANG: "en_US.UTF-8",
    },
    stdio: ["ignore", "pipe", "pipe"],
  },
);
let serverLog = "";
server.stdout.on("data", (d) => { serverLog += d.toString(); });
server.stderr.on("data", (d) => { serverLog += d.toString(); });

let chrome = null;
let cdp = null;

try {
  await waitForHTTP(`${baseUrl}/api/health`, 25000);
  const { api, pageScript } = await signIn(roamBin, isolatedRoot, baseUrl);

  // Seed a child workspace so Things & Coding GUI plugins have real hierarchy data.
  const rootWsRes = await api(`/api/things/workspaces`);
  if (!rootWsRes.ok) {
    throw new Error(`GET /api/things/workspaces failed: ${rootWsRes.status}`);
  }
  const rootWs = await rootWsRes.json();
  const piId = rootWs?.info?.workspace || "";
  if (piId) {
    const childRes = await api(`/api/things/workspaces`, {
      method: "POST",
      headers: { "Content-Type": "application/json", Origin: baseUrl },
      body: JSON.stringify({ parent: piId, kind: "p4.things.plain", name: "GUI E2E Child" }),
    });
    if (!childRes.ok) {
      throw new Error(`POST /api/things/workspaces failed: ${childRes.status} ${await childRes.text()}`);
    }
  }

  const isHeadlessShell = path.basename(chromeBin).includes("chrome-headless-shell");
  const chromeArgs = [
    ...(isHeadlessShell ? [] : ["--headless=new"]),
    "--no-sandbox",
    "--disable-setuid-sandbox",
    "--disable-gpu",
    "--disable-dev-shm-usage",
    "--no-first-run",
    "--no-default-browser-check",
    "--disable-background-networking",
    "--remote-debugging-address=127.0.0.1",
    `--remote-debugging-port=${cdpPort}`,
    `--user-data-dir=${chromeProfile}`,
    "--window-size=1440,900",
    "about:blank",
  ];
  chrome = spawn(chromeBin, chromeArgs, { stdio: ["ignore", "ignore", "pipe"] });
  let chromeStderr = "";
  chrome.stderr?.on("data", (d) => { chromeStderr += d.toString(); });

  if (!(await waitForHTTP(`http://127.0.0.1:${cdpPort}/json/version`, 30000))) {
    throw new Error(`chrome CDP failed to start (${chromeBin}): ${chromeStderr}`);
  }
  const targets = await (await fetch(`http://127.0.0.1:${cdpPort}/json/list`)).json();
  const pageTarget = targets.find((t) => t.type === "page") || targets[0];
  if (!pageTarget?.webSocketDebuggerUrl) {
    throw new Error("no CDP page target found");
  }
  cdp = new CDPClient(pageTarget.webSocketDebuggerUrl);
  await cdp.ready;

  await cdp.send("Runtime.enable");
  await cdp.send("Log.enable");
  await cdp.send("Network.enable");
  await cdp.send("Page.enable");
  await cdp.send("Page.addScriptToEvaluateOnNewDocument", { source: pageScript });
  await cdp.send("Emulation.setDeviceMetricsOverride", {
    width: 1440,
    height: 900,
    deviceScaleFactor: 1,
    mobile: false,
  });

  // Start at the mounted page, not at the bundle URLs guessed by the test.
  await cdp.send("Page.navigate", { url: `${baseUrl}/_v2/` });
  await waitFor(cdp, `Boolean(document.querySelector('header a[href="/"]')?.getClientRects().length &&
    document.querySelector('link[rel="stylesheet"]')?.sheet?.cssRules.length)`, "mounted plugin page and stylesheet");
  const sharedStore = await cdp.evaluateInPage(`(() => {
    const host = window.__pigRoamHost;
    const [canonical, alias, adapter] = host.namespaces.map(ns => host.resolveHostModule(ns + '/web'));
    return canonical === alias && canonical.store === host.store && adapter.getShell() === host.store;
  })()`);
  if (!sharedStore) throw new Error("plugin import namespaces do not share the mounted store");
  await cdp.evaluateInPage(`document.querySelector('header a[href="/"]').click()`);
  // 1. Wait for shell + @pig-roam/gui-* stylesheets to boot.
  await waitFor(
    cdp,
    `Boolean(window.__pigRoamShell && document.querySelector('[data-slot="main"]'))`,
    "PiG Roam shell boot on /",
    20000,
  );
  await waitFor(
    cdp,
    `document.head.querySelectorAll('link[rel="stylesheet"][data-pig-roam-plugin-css^="@pig-roam/gui-"], link[rel="stylesheet"][href*="/plugins/@pig-roam/gui-"]').length >= 16`,
    "at least 16 @pig-roam/gui-* stylesheets loaded",
    15000,
  );

  // Give async plugin facet initialization a brief moment to settle.
  await new Promise((r) => setTimeout(r, 400));

  // 2. Verify all registered @pig-roam/gui-* stylesheet links return 200 text/css without CSP blocks.
  const styleCheck = await cdp.evaluateInPage(`(async () => {
    const links = Array.from(document.head.querySelectorAll('link[rel="stylesheet"]'))
      .filter((el) => (el.getAttribute('href') || '').includes('/plugins/@pig-roam/gui-') || (el.getAttribute('data-pig-roam-plugin-css') || '').startsWith('@pig-roam/gui-'));
    const results = [];
    for (const link of links) {
      const href = link.getAttribute('href') || '';
      const resp = await fetch(href);
      const ct = resp.headers.get('content-type') || '';
      const text = await resp.text();
      let ruleCount = -1;
      try {
        ruleCount = link.sheet ? link.sheet.cssRules.length : -1;
      } catch (e) {
        ruleCount = -2;
      }
      results.push({ href, status: resp.status, ct, length: text.trim().length, ruleCount });
    }
    return results;
  })()`);
  if (!Array.isArray(styleCheck) || styleCheck.length < 17) {
    throw new Error("expected >= 17 @pig-roam/gui-* stylesheet links, got: " + JSON.stringify(styleCheck));
  }
  for (const s of styleCheck) {
    if (s.status !== 200 || !s.ct.includes("text/css") || s.length === 0 || s.ruleCount <= 0) {
      throw new Error("stylesheet failed load or CSP check: " + JSON.stringify(s));
    }
  }

  // Verify strict CSP on /.
  const rootResp = await fetch(`${baseUrl}/`);
  const cspHeader = rootResp.headers.get("content-security-policy") || "";
  const forbiddenEval = "unsafe-" + "eval";
  if (!cspHeader.includes("style-src 'self'") || cspHeader.includes(forbiddenEval)) {
    throw new Error(`unexpected CSP on /: ${cspHeader}`);
  }

  // 3. Verify ZERO slot collisions on boot (Home floor) and on Coding route in roam-frame.
  const checkSlots = async (label, expectedViewId, expectedPlugin) => {
    const res = await cdp.evaluateInPage(`(() => {
      const count = (sel) => document.querySelectorAll(sel).length;
      const outsideGuiNodes = Array.from(document.body.querySelectorAll('[data-plugin^="@pig-roam/gui-"]'))
        .filter((el) => !el.closest('[data-slot="inspector"]') && !el.closest('[data-roam-inspector]') && !el.closest('.roam-pane[hidden]'))
        .map((el) => ({ tag: el.tagName, plugin: el.getAttribute('data-plugin'), viewId: el.getAttribute('data-view-id') }));
      const composersOutsideInspector = Array.from(document.querySelectorAll('[data-composer]'))
        .filter((el) => !el.closest('[data-slot="inspector"]') && !el.closest('[data-roam-inspector]') && !el.closest('.roam-pane[hidden]')).length;
      return {
        chromeBar: count('header.pig-roam-chrome-bar'),
        main: count('[data-slot="main"]'),
        composersOutsideInspector,
        chromeBarsOutsideInspector: Array.from(document.querySelectorAll('[data-chrome-shell-bar]'))
          .filter((el) => !el.closest('[data-slot="inspector"]') && !el.closest('[data-roam-inspector]')).length,
        outsideGuiNodes,
      };
    })()`);
    const singleExpected =
      res.outsideGuiNodes.length === 1 &&
      res.outsideGuiNodes[0].viewId === expectedViewId &&
      res.outsideGuiNodes[0].plugin === expectedPlugin;
    if (
      res.chromeBar !== 1 ||
      res.main !== 1 ||
      res.composersOutsideInspector > 1 ||
      res.chromeBarsOutsideInspector > 0 ||
      !singleExpected
    ) {
      throw new Error(`slot collision detected (${label}): ${JSON.stringify(res)}`);
    }
    return res;
  };

  const bootSlots = await checkSlots("initial boot", "roam-home", "@pig-roam/gui-onboarding");

  // Switch to coding route so workspace pane tabs + Inspector toggle are visible.
  await cdp.evaluateInPage(`window.__pigRoamShell.setRoute("coding")`);
  await waitFor(
    cdp,
    `Boolean(document.querySelector('.roam-pane:not([hidden]) .roam-view[data-view-id="gui-coding-app"]'))`,
    "coding route mounted",
  );
  await checkSlots("coding route", "gui-coding-app", "@pig-roam/gui-coding");

  // 4. Visit all 4 workspace panes (coding, transcript, files, terminals) then sweep Inspector views.
  const visitedPanes = [];
  for (const action of ["coding", "transcript", "files", "terminals"]) {
    const paneRes = await cdp.evaluateInPage(`(async () => {
      const at = (id) => document.querySelector('[data-roam-action=' + JSON.stringify(id) + ']');
      const open = {
        coding: () => window.dispatchEvent(new CustomEvent('pig-roam:coding')),
        transcript: () => window.dispatchEvent(new CustomEvent('pig-roam:chat')),
      }[${JSON.stringify(action)}] ?? (() => {
        at('add-view').click();
        at('add-' + ${JSON.stringify(action)}).click();
      });
      open();
      for (let i = 0; i < 40; i++) {
        const view = document.querySelector('.roam-pane:not([hidden]) .roam-view[data-plugin^="@pig-roam/gui-"]');
        if (view) {
          await new Promise((r) => setTimeout(r, 80));
          const id = view.getAttribute('data-view-id') || '';
          const plugin = view.getAttribute('data-plugin') || '';
          const text = (view.textContent || '').trim();
          const hasRenderErr = text.includes('Plugin render error');
          const childCount = view.children.length;
          return { ok: true, action: ${JSON.stringify(action)}, id, plugin, hasRenderErr, childCount, textLen: text.length };
        }
        await new Promise((r) => setTimeout(r, 60));
      }
      return { ok: false, action: ${JSON.stringify(action)} };
    })()`);
    if (!paneRes.ok || paneRes.hasRenderErr || (paneRes.childCount === 0 && paneRes.textLen === 0)) {
      throw new Error(`workspace pane failed to render: ${JSON.stringify(paneRes)}`);
    }
    visitedPanes.push(paneRes);
  }
  await cdp.evaluateInPage(`window.dispatchEvent(new CustomEvent('pig-roam:coding'))`);
  await waitFor(
    cdp,
    `Boolean(document.querySelector('.roam-pane:not([hidden]) .roam-view[data-view-id="gui-coding-app"]'))`,
    "coding pane restored",
  );

  // Open the roam-frame Inspector Panel and cycle through @pig-roam/gui-* views.
  await cdp.evaluateInPage(`(() => {
    const picker = document.querySelector('[data-roam-inspector] select[data-roam-inspector-picker]');
    if (!picker) {
      const btn = document.querySelector('[data-pig-roam-inspector-btn]');
      if (btn) btn.click();
      else window.dispatchEvent(new CustomEvent('pig-roam:toggle-inspector'));
    }
  })()`);
  await waitFor(
    cdp,
    `Boolean(document.querySelector('[data-roam-inspector] select[data-roam-inspector-picker]'))`,
    "Inspector panel <select>",
    10000,
  );

  const inspectorOptions = await cdp.evaluateInPage(`(() => {
    const sel = document.querySelector('[data-roam-inspector] select[data-roam-inspector-picker]');
    return Array.from(sel.options).map((o) => ({ value: o.value, text: o.textContent || '' }));
  })()`);

  const visitedGuiViews = [];
  for (const opt of inspectorOptions) {
    const viewResult = await cdp.evaluateInPage(`(async () => {
      const sel = document.querySelector('[data-roam-inspector] select[data-roam-inspector-picker]');
      if (!sel) throw new Error('inspector select disappeared');
      sel.value = ${JSON.stringify(opt.value)};
      sel.dispatchEvent(new Event('change', { bubbles: true }));
      for (let i = 0; i < 40; i++) {
        const view = document.querySelector('[data-roam-inspector] .roam-view[data-view-id=' + JSON.stringify(${JSON.stringify(opt.value)}) + ']');
        if (view) {
          await new Promise((r) => setTimeout(r, 80));
          const plugin = view.getAttribute('data-plugin') || '';
          const text = (view.textContent || '').trim();
          const hasRenderErr = text.includes('Plugin render error');
          const childCount = view.children.length;
          let interactions = 0;
          if (plugin.startsWith('@pig-roam/gui-')) {
            // Exercise safe non-destructive interactive inputs & tab/toggle buttons inside the plugin view.
            const inputs = Array.from(view.querySelectorAll('input[type="search"], input[type="text"], input:not([type])'))
              .filter((el) => !el.disabled && !el.readOnly && el.offsetParent !== null);
            for (const inp of inputs.slice(0, 2)) {
              const prev = inp.value;
              inp.value = 'test';
              inp.dispatchEvent(new Event('input', { bubbles: true }));
              inp.value = prev;
              inp.dispatchEvent(new Event('input', { bubbles: true }));
              interactions++;
            }
            const safeBtns = Array.from(view.querySelectorAll('button'))
              .filter((b) => {
                if (b.disabled || b.offsetParent === null) return false;
                const label = (b.textContent || b.title || '').toLowerCase();
                if (/sign out|logout|delete|remove|kill|archive|reset|restart|apply/.test(label)) return false;
                return b.getAttribute('role') === 'tab' || b.hasAttribute('aria-pressed') || /refresh|zoom|detail|step|preview|split|tab|files|prompt|things|terminal/i.test(label);
              });
            for (const btn of safeBtns.slice(0, 2)) {
              btn.click();
              interactions++;
            }
          }
          return { ok: true, id: ${JSON.stringify(opt.value)}, title: ${JSON.stringify(opt.text)}, plugin, hasRenderErr, childCount, textLen: text.length, interactions };
        }
        await new Promise((r) => setTimeout(r, 60));
      }
      return { ok: false, id: ${JSON.stringify(opt.value)} };
    })()`);

    if (!viewResult.ok) {
      throw new Error(`inspector view did not mount: ${JSON.stringify(opt)}`);
    }
    if (viewResult.hasRenderErr) {
      throw new Error(`inspector view rendered error: ${JSON.stringify(viewResult)}`);
    }
    if (viewResult.plugin.startsWith("@pig-roam/gui-")) {
      if (viewResult.childCount === 0 && viewResult.textLen === 0) {
        throw new Error(`@pig-roam/gui-* inspector view rendered empty: ${JSON.stringify(viewResult)}`);
      }
      visitedGuiViews.push(viewResult);
    }
  }

  if (!visitedGuiViews.some((v) => v.id === "gui-auth-providers-oauth")) {
    throw new Error("expected gui-auth-providers-oauth among visited inspector views");
  }
  const uniqueGuiViewIds = new Set(["roam-home", ...visitedPanes.map((v) => v.id), ...visitedGuiViews.map((v) => v.id)]);
  if (uniqueGuiViewIds.size < 48) {
    throw new Error(`expected >= 48 unique @pig-roam/gui-* views visited, got ${uniqueGuiViewIds.size}`);
  }

  // 5. Switch back to Coding and cycle through key workspace inspector views.
  await cdp.evaluateInPage(`window.dispatchEvent(new CustomEvent('pig-roam:coding'))`);
  const codingTabsResult = await cdp.evaluateInPage(`(async () => {
    const picker = document.querySelector('[data-roam-inspector] select[data-roam-inspector-picker]');
    if (!picker) {
      document.querySelector('[data-pig-roam-inspector-btn]')?.click();
    }
    let sel = null;
    for (let i = 0; i < 40; i++) {
      sel = document.querySelector('[data-roam-inspector] select[data-roam-inspector-picker]');
      if (sel) break;
      await new Promise((r) => setTimeout(r, 60));
    }
    if (!sel) throw new Error('roam-inspector picker missing in step 5');
    const targets = ['files-pane', 'gui-vcs-log', 'gui-search-panel', 'p4-gui-things'];
    const visited = [];
    for (const tabId of targets) {
      if (!Array.from(sel.options).some((o) => o.value === tabId)) {
        throw new Error('missing expected inspector option: ' + tabId);
      }
      sel.value = tabId;
      sel.dispatchEvent(new Event('change', { bubbles: true }));
      let view = null;
      for (let i = 0; i < 40; i++) {
        view = document.querySelector('[data-roam-inspector] .roam-view[data-view-id=' + JSON.stringify(tabId) + ']');
        if (view) break;
        await new Promise((r) => setTimeout(r, 60));
      }
      if (!view) throw new Error('inspector tab did not mount: ' + tabId);
      await new Promise((r) => setTimeout(r, 120));
      const text = (view.textContent || '').trim();
      const input = view.querySelector('input[type="search"], input[type="text"]');
      if (input && !input.disabled) {
        input.value = 'README';
        input.dispatchEvent(new Event('input', { bubbles: true }));
        input.value = '';
        input.dispatchEvent(new Event('input', { bubbles: true }));
      }
      visited.push({ tabId, childCount: view.children.length, textLen: text.length });
    }
    return visited;
  })()`);
  if (!Array.isArray(codingTabsResult) || codingTabsResult.length < 4 || codingTabsResult.some((t) => t.childCount === 0 && t.textLen === 0)) {
    throw new Error("expected >= 4 non-empty coding inspector tabs, got: " + JSON.stringify(codingTabsResult));
  }

  // 6. The theme picked in the person's preferences is the page's at once.
  const themeCheck = await cdp.evaluateInPage(`(async () => {
    const find = async (sel) => {
      for (let i = 0; i < 50; i++) {
        const node = document.querySelector(sel);
        if (node) return node;
        await new Promise((r) => setTimeout(r, 60));
      }
      throw new Error('theme control not found: ' + sel);
    };
    (await find('[data-roam-action="me"]')).click();
    (await find('[data-me-nav="preferences"]')).click();
    const row = await find('[data-pref-theme]');
    const select = row.matches('select') ? row : row.querySelector('select');
    const pick = async (theme) => {
      select.value = theme;
      select.dispatchEvent(new Event('change', { bubbles: true }));
      for (let i = 0; i < 30 && document.documentElement.getAttribute('data-theme') !== theme; i++) await new Promise((r) => setTimeout(r, 60));
      return {
        attr: document.documentElement.getAttribute('data-theme') || '',
        stateTheme: window.__pigRoamShell?.getState?.()?.theme || '',
      };
    };
    const initial = document.documentElement.getAttribute('data-theme') || '';
    const first = await pick('dark');
    const second = await pick('light');
    const third = await pick('dark');
    document.querySelector('[data-roam-panel="me"] [data-roam-action="close"]')?.click();
    return { initial, first, second, third };
  })()`);
  const seenThemes = new Set([themeCheck.first.attr, themeCheck.second.attr]);
  if (
    !seenThemes.has("dark") ||
    !seenThemes.has("light") ||
    themeCheck.first.attr === themeCheck.second.attr ||
    themeCheck.third.attr !== themeCheck.first.attr
  ) {
    throw new Error("light/dark theme toggle failed: " + JSON.stringify(themeCheck));
  }

  // 7. Test narrow/mobile viewport (390x844) + drawer trigger.
  await cdp.send("Emulation.setDeviceMetricsOverride", {
    width: 390,
    height: 844,
    deviceScaleFactor: 2,
    mobile: true,
  });
  await cdp.evaluateInPage(`(() => {
    window.dispatchEvent(new Event('resize'));
  })()`);
  await new Promise((r) => setTimeout(r, 250));
  const mobileCheck = await cdp.evaluateInPage(`(() => ({
    innerWidth: window.innerWidth,
    innerHeight: window.innerHeight,
    hasMain: Boolean(document.querySelector('[data-slot="main"]')),
    hasDrawer: Boolean(document.querySelector('[data-roam-action="drawer"]')),
  }))()`);
  if (mobileCheck.innerWidth !== 390 || !mobileCheck.hasMain || !mobileCheck.hasDrawer) {
    throw new Error("mobile 390x844 viewport check failed: " + JSON.stringify(mobileCheck));
  }

  // Restore desktop viewport (1440x900).
  await cdp.send("Emulation.setDeviceMetricsOverride", {
    width: 1440,
    height: 900,
    deviceScaleFactor: 1,
    mobile: false,
  });
  await new Promise((r) => setTimeout(r, 150));

  // 8. Collect and assert ZERO runtime exceptions, ZERO error/CSP log entries, and ZERO failed requests.
  const runtimeExceptions = [];
  const logErrors = [];
  const networkFailures = [];
  const badGuiStyleResponses = [];

  for (const ev of cdp.events) {
    if (ev.method === "Runtime.exceptionThrown") {
      runtimeExceptions.push(ev.params?.exceptionDetails?.text || JSON.stringify(ev.params));
    } else if (ev.method === "Log.entryAdded") {
      const entry = ev.params?.entry || {};
      const text = String(entry.text || "");
      if (entry.level === "error" || entry.source === "security" || /content security policy|\bcsp\b/i.test(text)) {
        logErrors.push({ level: entry.level, source: entry.source, url: entry.url || "", text });
      }
    } else if (ev.method === "Network.loadingFailed" && !ev.params?.canceled) {
      networkFailures.push({ errorText: ev.params?.errorText, type: ev.params?.type });
    } else if (ev.method === "Network.responseReceived") {
      const resp = ev.params?.response || {};
      if (typeof resp.url === "string" && resp.url.includes("/plugins/@pig-roam/gui-") && resp.url.endsWith("/assets/styles.css")) {
        if (resp.status !== 200) {
          badGuiStyleResponses.push({ url: resp.url, status: resp.status });
        }
      }
    }
  }

  const summary = {
    stylesLoaded: styleCheck.length,
    bootSlots,
    visitedGuiViewCount: visitedGuiViews.length,
    visitedGuiViewIds: visitedGuiViews.map((v) => v.id),
    codingTabs: codingTabsResult.map((t) => t.tabId),
    themeCheck,
    mobileCheck,
    runtimeExceptions,
    logErrors,
    networkFailures,
    badGuiStyleResponses,
  };

  if (
    runtimeExceptions.length > 0 ||
    logErrors.length > 0 ||
    networkFailures.length > 0 ||
    badGuiStyleResponses.length > 0
  ) {
    console.error("P4GUI_PLUGINS_E2E_ERRORS", JSON.stringify(summary, null, 2));
    process.exitCode = 1;
  } else {
    console.log("P4GUI_PLUGINS_E2E_OK", JSON.stringify(summary));
  }
} catch (err) {
  console.error("P4GUI_PLUGINS_E2E_FAILED:", err);
  if (cdp) {
    try {
      const diag = await cdp.evaluateInPage(`(() => ({
        url: location.href,
        route: window.__pigRoamShell?.getState?.()?.activeRoute,
        links: Array.from(document.head.querySelectorAll('link[rel="stylesheet"]')).map((l) => l.getAttribute('href')),
        inspectorVisible: Boolean(document.querySelector('[data-slot="inspector"]')),
      }))()`);
      console.error("DOM_DIAG:", JSON.stringify(diag));
      const excs = cdp.events
        .filter((e) => e.method === "Runtime.exceptionThrown" || e.method === "Log.entryAdded")
        .map((e) => ({ method: e.method, params: e.params }));
      console.error("CDP_ERRORS:", JSON.stringify(excs).slice(0, 3000));
    } catch {}
  }
  console.error("SERVER_LOG:\n" + serverLog.slice(-4000));
  process.exitCode = 1;
} finally {
  if (cdp) cdp.close();
  if (chrome) { try { chrome.kill("SIGKILL"); } catch {} }
  try { server.kill("SIGTERM"); } catch {}
  await new Promise((r) => setTimeout(r, 300));
  try { server.kill("SIGKILL"); } catch {}
  try { fs.rmSync(tmpDir, { recursive: true, force: true }); } catch {}
}
