// Headless Chromium CDP end-to-end verification of PiG Roam's P4 GUI plugins (@pig-roam/gui-*):
// - Zero Runtime.exceptionThrown and zero Log.entryAdded error / CSP violations on boot & interaction
// - All @pig-roam/gui-* external styles.css stylesheets load 200 text/css without CSP blocks
// - Zero slot collisions on boot (no duplicate topbars, layout frames, timelines, or composers)
// - Inspector Panel <select> cycles through @pig-roam/gui-* views and coding inspector tabs cleanly
// - Desktop (1440x900) and narrow/mobile (390x844) viewports + light/dark theme toggle
// Run via: bun internal/server/testdata/p4gui_plugins_e2e.mjs
import { spawn, spawnSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import net from "node:net";
import { fileURLToPath } from "node:url";

const scriptDir = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(scriptDir, "../../..");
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

const tmpDir = fs.mkdtempSync(path.join("/tmp", "pg-p4gui-"));
const homeDir = path.join(tmpDir, "home");
const workDir = path.join(tmpDir, "work");
const isolatedRoot = path.join(tmpDir, "iso");
const chromeProfile = path.join(tmpDir, "chrome");
fs.mkdirSync(homeDir, { recursive: true });
fs.mkdirSync(workDir, { recursive: true });
fs.mkdirSync(isolatedRoot, { recursive: true });
fs.mkdirSync(chromeProfile, { recursive: true });
fs.writeFileSync(path.join(workDir, "README.md"), "# P4 GUI Live E2E\n\nWorkspace sample file.\n");

let piggyBin = process.env.PIG_ROAM_BIN ? path.resolve(process.env.PIG_ROAM_BIN) : (process.env.PIGGY_BIN ? path.resolve(process.env.PIGGY_BIN) : "");
if (!piggyBin || !fs.existsSync(piggyBin)) {
  piggyBin = path.join(tmpDir, "pig-roam");
  const build = spawnSync("go", ["build", "-o", piggyBin, "./cmd/pig-roam"], {
    cwd: repoRoot,
    env: { ...process.env, CGO_ENABLED: "0", GOWORK: "off", GOFLAGS: "-p=2" },
    stdio: "inherit",
  });
  if (build.status !== 0) {
    fs.rmSync(tmpDir, { recursive: true, force: true });
    process.exit(build.status ?? 1);
  }
}

const port = await getFreePort("127.0.0.1");
const cdpPort = await getFreePort("127.0.0.1");
const baseUrl = `http://127.0.0.1:${port}`;

const server = spawn(
  piggyBin,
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

  // Seed a child workspace so Things & Coding GUI plugins have real hierarchy data.
  const rootWsRes = await fetch(`${baseUrl}/api/things/workspaces`);
  if (!rootWsRes.ok) {
    throw new Error(`GET /api/things/workspaces failed: ${rootWsRes.status}`);
  }
  const rootWs = await rootWsRes.json();
  const piId = rootWs?.info?.workspace || "";
  if (piId) {
    const childRes = await fetch(`${baseUrl}/api/things/workspaces`, {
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
  await cdp.send("Emulation.setDeviceMetricsOverride", {
    width: 1440,
    height: 900,
    deviceScaleFactor: 1,
    mobile: false,
  });

  // 1. Navigate to / and wait for shell + @pig-roam/gui-* stylesheets to boot.
  await cdp.send("Page.navigate", { url: `${baseUrl}/` });
  await waitFor(
    cdp,
    `Boolean((window.__pigRoamShell || window.__piggyShell) && document.querySelector('[data-slot="main"]'))`,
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

  // 3. Verify ZERO slot collisions on boot (before opening inspector and on coding route).
  const checkSlots = async (label) => {
    const res = await cdp.evaluateInPage(`(() => {
      const count = (sel) => document.querySelectorAll(sel).length;
      const outsideGuiNodes = Array.from(document.body.querySelectorAll('[data-plugin^="@pig-roam/gui-"]'))
        .filter((el) => !el.closest('[data-slot="inspector"]'))
        .map((el) => ({ tag: el.tagName, plugin: el.getAttribute('data-plugin'), viewId: el.getAttribute('data-view-id') }));
      const composersOutsideInspector = Array.from(document.querySelectorAll('[data-composer]'))
        .filter((el) => !el.closest('[data-slot="inspector"]')).length;
      return {
        chromeBar: count('header.pig-roam-chrome-bar'),
        sidebar: count('[data-slot="sidebar"]'),
        main: count('[data-slot="main"]'),
        transcript: count('[data-slot="transcript"]'),
        composerSlot: count('[data-slot="composer"]'),
        inspector: count('[data-slot="inspector"]'),
        composersOutsideInspector,
        chromeBarsOutsideInspector: Array.from(document.querySelectorAll('[data-chrome-shell-bar]'))
          .filter((el) => !el.closest('[data-slot="inspector"]')).length,
        outsideGuiNodes,
      };
    })()`);
    if (
      res.chromeBar !== 1 ||
      res.sidebar !== 1 ||
      res.main !== 1 ||
      res.transcript > 1 ||
      res.composerSlot > 1 ||
      res.inspector !== 1 ||
      res.composersOutsideInspector > 1 ||
      res.chromeBarsOutsideInspector > 0 ||
      res.outsideGuiNodes.length > 0
    ) {
      throw new Error(`slot collision detected (${label}): ${JSON.stringify(res)}`);
    }
    return res;
  };

  const bootSlots = await checkSlots("initial boot");

  // Switch to coding route so topbar Inspector toggle + Inspector <select> are visible.
  await cdp.evaluateInPage(`window.__piggyShell.setRoute("coding")`);
  await waitFor(
    cdp,
    `Boolean(document.querySelector('[data-slot="main"]'))`,
    "coding route mounted",
  );
  await checkSlots("coding route");

  // 4. Open the right Inspector Panel and cycle through @pig-roam/gui-* views.
  await cdp.evaluateInPage(`(() => {
    const inspector = document.querySelector('[data-slot="inspector"]');
    const isHidden = !inspector || getComputedStyle(inspector).display === 'none';
    if (isHidden) {
      const btn = document.querySelector('[data-pig-roam-inspector-btn]');
      if (btn) btn.click();
      else window.dispatchEvent(new CustomEvent('pig-roam:toggle-inspector'));
    }
  })()`);
  await waitFor(
    cdp,
    `Boolean(document.querySelector('[data-slot="inspector"] select[title="Select inspector panel"]'))`,
    "Inspector panel <select>",
    10000,
  );

  const inspectorOptions = await cdp.evaluateInPage(`(() => {
    const sel = document.querySelector('[data-slot="inspector"] select[title="Select inspector panel"]');
    return Array.from(sel.options).map((o) => ({ value: o.value, text: o.textContent || '' }));
  })()`);

  const visitedGuiViews = [];
  for (const opt of inspectorOptions) {
    const viewResult = await cdp.evaluateInPage(`(async () => {
      const sel = document.querySelector('[data-slot="inspector"] select[title="Select inspector panel"]');
      if (!sel) throw new Error('inspector select disappeared');
      sel.value = ${JSON.stringify(opt.value)};
      sel.dispatchEvent(new Event('change', { bubbles: true }));
      for (let i = 0; i < 40; i++) {
        const view = document.querySelector('[data-slot="inspector"] .pg-slot-view[data-view-id=' + JSON.stringify(${JSON.stringify(opt.value)}) + ']');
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

  if (visitedGuiViews.length < 48) {
    throw new Error(`expected >= 48 @pig-roam/gui-* inspector views, visited ${visitedGuiViews.length}: ${JSON.stringify(visitedGuiViews)}`);
  }

  // 5. Switch to Workspace Inspector (pig-roam.coding.inspector) and cycle through coding inspector tabs.
  const codingTabsResult = await cdp.evaluateInPage(`(async () => {
    const sel = document.querySelector('[data-slot="inspector"] select[title="Select inspector panel"]');
    sel.value = 'pig-roam.coding.inspector';
    sel.dispatchEvent(new Event('change', { bubbles: true }));
    for (let i = 0; i < 40; i++) {
      if (document.querySelector('[data-slot="inspector"] .pg-slot-view[data-view-id="pig-roam.coding.inspector"]')) break;
      await new Promise((r) => setTimeout(r, 60));
    }
    await new Promise((r) => setTimeout(r, 120));
    const view = document.querySelector('[data-slot="inspector"] .pg-slot-view[data-view-id="pig-roam.coding.inspector"]');
    const tabBtns = Array.from(view.querySelectorAll('button[data-pane-opens]'));
    const visited = [];
    for (const btn of tabBtns) {
      const tabId = btn.getAttribute('data-pane-opens') || '';
      const label = (btn.textContent || '').trim();
      btn.click();
      await new Promise((r) => setTimeout(r, 120));
      const body = view.children[1];
      const text = (body?.textContent || '').trim();
      const input = body?.querySelector('input[type="search"], input[type="text"]');
      if (input && !input.disabled) {
        input.value = 'README';
        input.dispatchEvent(new Event('input', { bubbles: true }));
        input.value = '';
        input.dispatchEvent(new Event('input', { bubbles: true }));
      }
      visited.push({ tabId, label, childCount: body?.children?.length || 0, textLen: text.length });
    }
    return visited;
  })()`);
  if (!Array.isArray(codingTabsResult) || codingTabsResult.length < 4) {
    throw new Error("expected >= 4 coding inspector tabs, got: " + JSON.stringify(codingTabsResult));
  }

  // 6. Test light/dark theme toggle (verify both dark and light states toggle cleanly via topbar control).
  const themeCheck = await cdp.evaluateInPage(`(async () => {
    const btn = Array.from(document.querySelectorAll('button'))
      .find((b) => /switch to pig\.(light|dark)/i.test(b.title || ''));
    const toggleOnce = async () => {
      if (btn) btn.click();
      else if (window.__piggyShell?.toggleTheme) window.__piggyShell.toggleTheme();
      else throw new Error('theme toggle control not found');
      await new Promise((r) => setTimeout(r, 100));
      return {
        attr: document.documentElement.getAttribute('data-theme') || '',
        stateTheme: window.__piggyShell?.getState?.()?.theme || '',
      };
    };
    const initial = document.documentElement.getAttribute('data-theme') || '';
    const first = await toggleOnce();
    const second = await toggleOnce();
    const third = await toggleOnce();
    return { initial, first, second, third, usedButton: Boolean(btn) };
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

  // 7. Test narrow/mobile viewport (390x844) + Chrome Shell responsive bar.
  await cdp.send("Emulation.setDeviceMetricsOverride", {
    width: 390,
    height: 844,
    deviceScaleFactor: 2,
    mobile: true,
  });
  await cdp.evaluateInPage(`(() => {
    window.dispatchEvent(new Event('resize'));
    const sel = document.querySelector('[data-slot="inspector"] select[title="Select inspector panel"]');
    if (sel && Array.from(sel.options).some((o) => o.value === 'gui-chrome-shell.bar')) {
      sel.value = 'gui-chrome-shell.bar';
      sel.dispatchEvent(new Event('change', { bubbles: true }));
    }
  })()`);
  await new Promise((r) => setTimeout(r, 250));
  const mobileCheck = await cdp.evaluateInPage(`(() => ({
    innerWidth: window.innerWidth,
    innerHeight: window.innerHeight,
    hasMain: Boolean(document.querySelector('[data-slot="main"]')),
  }))()`);
  if (mobileCheck.innerWidth !== 390 || !mobileCheck.hasMain) {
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
        route: window.__piggyShell?.getState?.()?.activeRoute,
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
