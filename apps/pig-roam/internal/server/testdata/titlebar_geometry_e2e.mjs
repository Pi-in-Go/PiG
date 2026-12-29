// Headless Chromium CDP geometry gate asserting ZERO overlap between visible
// interactive controls and native OS window-controls safe areas on Windows and macOS.
// Run via: bun internal/server/testdata/titlebar_geometry_e2e.mjs
import { signIn } from "./sign_in.mjs";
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
].find((p) => fs.existsSync(p)) || "";

if (!chromeBin || !fs.existsSync(chromeBin)) {
  console.error("FAIL: No Chromium/Chrome binary found (set CHROME_BIN).");
  process.exit(1);
}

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

const tmpDir = fs.mkdtempSync(path.join("/tmp", "pg-titlebar-e2e-"));
const homeDir = path.join(tmpDir, "home");
const workDir = path.join(tmpDir, "work");
const isolatedRoot = path.join(tmpDir, "iso");
const chromeProfile = path.join(tmpDir, "chrome");
fs.mkdirSync(homeDir, { recursive: true });
fs.mkdirSync(workDir, { recursive: true });
fs.mkdirSync(isolatedRoot, { recursive: true });
fs.mkdirSync(chromeProfile, { recursive: true });

let roamBin = process.env.PIG_ROAM_BIN ? path.resolve(process.env.PIG_ROAM_BIN) : "";
if (!roamBin || !fs.existsSync(roamBin)) {
  roamBin = path.join(tmpDir, "pig-roam");
  const build = spawnSync("go", ["build", "-o", roamBin, "./cmd/pig-roam"], {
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

const SCENARIOS = [
  {
    name: "windows-1280x800",
    width: 1280,
    height: 800,
    cssVars: {
      "--titlebar-area-x": "0px",
      "--titlebar-area-y": "0px",
      "--titlebar-area-inset-right": "138px",
      "--titlebar-area-width": "calc(100vw - 0px - 138px)",
      "--titlebar-area-height": "42px",
    },
    forbidden: (vw) => ({ x1: vw - 138, y1: 0, x2: vw, y2: 42 }),
  },
  {
    name: "windows-640x720",
    width: 640,
    height: 720,
    cssVars: {
      "--titlebar-area-x": "0px",
      "--titlebar-area-y": "0px",
      "--titlebar-area-inset-right": "138px",
      "--titlebar-area-width": "calc(100vw - 0px - 138px)",
      "--titlebar-area-height": "42px",
    },
    forbidden: (vw) => ({ x1: vw - 138, y1: 0, x2: vw, y2: 42 }),
  },
  {
    name: "macos-1280x800",
    width: 1280,
    height: 800,
    cssVars: {
      "--titlebar-area-x": "78px",
      "--titlebar-area-y": "0px",
      "--titlebar-area-inset-right": "0px",
      "--titlebar-area-width": "calc(100vw - 78px - 0px)",
      "--titlebar-area-height": "42px",
    },
    forbidden: () => ({ x1: 0, y1: 0, x2: 78, y2: 42 }),
  },
  {
    name: "macos-640x720",
    width: 640,
    height: 720,
    cssVars: {
      "--titlebar-area-x": "78px",
      "--titlebar-area-y": "0px",
      "--titlebar-area-inset-right": "0px",
      "--titlebar-area-width": "calc(100vw - 78px - 0px)",
      "--titlebar-area-height": "42px",
    },
    forbidden: () => ({ x1: 0, y1: 0, x2: 78, y2: 42 }),
  },
];

try {
  await waitForHTTP(`${baseUrl}/api/health`, 25000);
  const { pageScript } = await signIn(roamBin, isolatedRoot, baseUrl);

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
    "--window-size=1280,800",
    "about:blank",
  ];
  chrome = spawn(chromeBin, chromeArgs, { stdio: ["ignore", "ignore", "pipe"] });
  let chromeStderr = "";
  chrome.stderr?.on("data", (d) => { chromeStderr += d.toString(); });

  await waitForHTTP(`http://127.0.0.1:${cdpPort}/json/version`, 30000);
  const targets = await (await fetch(`http://127.0.0.1:${cdpPort}/json/list`)).json();
  const pageTarget = targets.find((t) => t.type === "page") || targets[0];
  if (!pageTarget?.webSocketDebuggerUrl) {
    throw new Error(`no CDP page target found: ${chromeStderr}`);
  }
  cdp = new CDPClient(pageTarget.webSocketDebuggerUrl);
  await cdp.ready;

  await cdp.send("Runtime.enable");
  await cdp.send("Page.enable");
  await cdp.send("Page.addScriptToEvaluateOnNewDocument", { source: pageScript });
  await cdp.send("Emulation.setDeviceMetricsOverride", {
    width: 1280,
    height: 800,
    deviceScaleFactor: 1,
    mobile: false,
  });

  await cdp.send("Page.navigate", { url: `${baseUrl}/` });
  await waitFor(
    cdp,
    `Boolean(window.__pigRoamShell && document.querySelector('[data-slot="main"]'))`,
    "PiG Roam shell boot on /",
    20000,
  );
  await new Promise((r) => setTimeout(r, 400));

  for (const sc of SCENARIOS) {
    await cdp.send("Emulation.setDeviceMetricsOverride", {
      width: sc.width,
      height: sc.height,
      deviceScaleFactor: 1,
      mobile: false,
    });

    const forbidden = sc.forbidden(sc.width);
    const result = await cdp.evaluateInPage(`(async () => {
      const vars = ${JSON.stringify(sc.cssVars)};
      const root = document.documentElement;
      for (const [k, v] of Object.entries(vars)) {
        root.style.setProperty(k, v);
      }
      await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)));

      const forbidden = ${JSON.stringify(forbidden)};
      const selector = "button, a[href], input, select, [role='button']";
      const nodes = Array.from(document.querySelectorAll(selector));
      let visibleCount = 0;
      const overlaps = [];

      for (const el of nodes) {
        const style = getComputedStyle(el);
        if (style.display === "none" || style.visibility === "hidden" || parseFloat(style.opacity || "1") === 0) {
          continue;
        }
        const rect = el.getBoundingClientRect();
        if (rect.width <= 0 || rect.height <= 0) {
          continue;
        }
        // Clip against any overflow-clipping ancestor so off-screen scrolled/clipped elements aren't false positives.
        let left = rect.left;
        let top = rect.top;
        let right = rect.right;
        let bottom = rect.bottom;
        let anc = el.parentElement;
        while (anc && anc !== document.documentElement) {
          const as = getComputedStyle(anc);
          if (/(hidden|clip|scroll|auto)/.test(as.overflow + " " + as.overflowX + " " + as.overflowY)) {
            const ar = anc.getBoundingClientRect();
            left = Math.max(left, ar.left);
            top = Math.max(top, ar.top);
            right = Math.min(right, ar.right);
            bottom = Math.min(bottom, ar.bottom);
          }
          anc = anc.parentElement;
        }
        if (right <= left || bottom <= top) {
          continue;
        }
        visibleCount++;

        const ix = Math.min(right, forbidden.x2) - Math.max(left, forbidden.x1);
        const iy = Math.min(bottom, forbidden.y2) - Math.max(top, forbidden.y1);
        if (ix > 0.5 && iy > 0.5) {
          overlaps.push({
            tag: el.tagName.toLowerCase(),
            id: el.id || "",
            className: typeof el.className === "string" ? el.className : "",
            ariaLabel: el.getAttribute("aria-label") || "",
            text: (el.textContent || "").trim().slice(0, 48),
            rect: {
              left: Math.round(left * 10) / 10,
              top: Math.round(top * 10) / 10,
              right: Math.round(right * 10) / 10,
              bottom: Math.round(bottom * 10) / 10,
            },
            overlapPx: {
              width: Math.round(ix * 10) / 10,
              height: Math.round(iy * 10) / 10,
            },
          });
        }
      }

      return {
        vw: window.innerWidth,
        vh: window.innerHeight,
        visibleCount,
        overlaps,
      };
    })()`);

    if (result.visibleCount <= 0) {
      throw new Error(`[${sc.name}] expected visible interactive controls > 0, got 0`);
    }
    if (result.overlaps.length > 0) {
      throw new Error(
        `[${sc.name}] ${result.overlaps.length} interactive control(s) overlap forbidden window-controls rect ${JSON.stringify(forbidden)}: ${JSON.stringify(result.overlaps, null, 2)}`,
      );
    }
    console.log(
      `PASS [${sc.name}] vw=${result.vw}x${result.vh} forbidden=${JSON.stringify(forbidden)} checked=${result.visibleCount} overlaps=0`,
    );
  }

  console.log("PASS: titlebar_geometry_e2e — zero interactive controls overlap native window controls across Windows & macOS viewports");
} catch (err) {
  console.error("FAIL: titlebar_geometry_e2e:", err);
  if (serverLog) {
    console.error("--- server log ---\n" + serverLog.slice(-4000));
  }
  process.exitCode = 1;
} finally {
  if (cdp) cdp.close();
  if (chrome) {
    try { chrome.kill("SIGKILL"); } catch {}
  }
  if (server) {
    try { server.kill("SIGTERM"); } catch {}
  }
  fs.rmSync(tmpDir, { recursive: true, force: true });
}
