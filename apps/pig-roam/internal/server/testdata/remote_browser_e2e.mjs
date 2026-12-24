// Headless Chromium CDP end-to-end verification of PiG Roam's remote sign-in flow (--allow-remote).
// Run via: bun internal/server/testdata/remote_browser_e2e.mjs
import { spawn, spawnSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import net from "node:net";

const repoRoot = path.resolve(import.meta.dir, "../../..");
const chromeBin = process.env.CHROME_BIN || [
  "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
  "/usr/bin/google-chrome",
  "/usr/bin/chromium",
  "/usr/bin/chromium-browser",
].find((p) => fs.existsSync(p)) || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";

function pickLANAddress() {
  const ifaces = os.networkInterfaces();
  for (const entries of Object.values(ifaces)) {
    for (const info of entries || []) {
      if (info.family === "IPv4" && !info.internal && info.address) {
        return info.address;
      }
    }
  }
  return null;
}

function getFreePort(host) {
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

async function waitForHTTP(url, timeoutMs = 15000) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    try {
      const res = await fetch(url);
      if (res.ok) return true;
    } catch {}
    await new Promise((r) => setTimeout(r, 150));
  }
  return false;
}

class CDPClient {
  constructor(wsUrl) {
    this.ws = new WebSocket(wsUrl);
    this.seq = 0;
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
        if (msg.error) reject(new Error(JSON.stringify(msg.error)));
        else resolve(msg.result);
      } else if (msg.method) {
        this.events.push(msg);
      }
    });
  }
  send(method, params = {}) {
    const id = ++this.seq;
    return new Promise((resolve, reject) => {
      this.pending.set(id, { resolve, reject });
      this.ws.send(JSON.stringify({ id, method, params }));
    });
  }
  async evalJS(expression) {
    const r = await this.send("Runtime.evaluate", {
      expression,
      awaitPromise: true,
      returnByValue: true,
    });
    if (r.exceptionDetails) {
      throw new Error("JS exception: " + JSON.stringify(r.exceptionDetails));
    }
    return r.result?.value;
  }
  close() {
    try { this.ws.close(); } catch {}
  }
}

async function waitUntil(fn, label, timeoutMs = 15000) {
  const deadline = Date.now() + timeoutMs;
  let last;
  while (Date.now() < deadline) {
    last = await fn();
    if (last) return last;
    await new Promise((r) => setTimeout(r, 150));
  }
  throw new Error(`Timed out waiting for: ${label} (last=${JSON.stringify(last)})`);
}

const lanIP = pickLANAddress();
if (!lanIP) {
  console.error("NO_LAN_ADDRESS");
  process.exit(2);
}

const isoRoot = fs.mkdtempSync(path.join("/tmp", "pg-e2e-"));
const workDir = path.join(isoRoot, "workspace");
const binDir = path.join(isoRoot, "home", ".local", "bin");
const pluginsDir = path.join(isoRoot, "data", "default", "plugins");
const chromeProfile = path.join(isoRoot, "chrome-profile");
fs.mkdirSync(workDir, { recursive: true });
fs.mkdirSync(binDir, { recursive: true });
fs.mkdirSync(pluginsDir, { recursive: true });
fs.mkdirSync(chromeProfile, { recursive: true });

// Install fake pig harness.
const fakePig = path.join(binDir, "pig");
fs.writeFileSync(
  fakePig,
  `#!/bin/sh
printf '{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"REMOTE_HARNESS_REPLY_OK"}}\\n'
printf '{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"REMOTE_HARNESS_REPLY_OK"}]}}\\n'
`,
  { mode: 0o755 },
);

// Copy the opencode skin into the isolated plugins directory so we can test skin switch + font loading.
fs.cpSync(path.join(repoRoot, "skins", "opencode"), path.join(pluginsDir, "skin-opencode"), { recursive: true });

// Build pig-roam binary into isoRoot so we don't pollute repo root.
const roamBin = path.join(isoRoot, "pig-roam");
const buildRes = spawnSync("go", ["build", "-o", roamBin, "./cmd/pig-roam"], {
  cwd: repoRoot,
  env: { ...process.env, GOWORK: "off", GOFLAGS: "-p=2" },
  encoding: "utf8",
});
if (buildRes.status !== 0) {
  console.error("go build failed:", buildRes.stderr);
  fs.rmSync(isoRoot, { recursive: true, force: true });
  process.exit(1);
}

const port = await getFreePort(lanIP);
const debugPort = await getFreePort("127.0.0.1");
const baseURL = `http://${lanIP}:${port}`;

const serverProc = spawn(
  roamBin,
  ["server", "--isolated-root", isoRoot, "--cwd", workDir, "--host", lanIP, "--port", String(port), "--allow-remote"],
  { stdio: ["ignore", "pipe", "pipe"] },
);
let serverLog = "";
serverProc.stdout.on("data", (d) => { serverLog += d.toString(); });
serverProc.stderr.on("data", (d) => { serverLog += d.toString(); });

let chromeProc = null;
let cdp = null;

try {
  const up = await waitForHTTP(`${baseURL}/api/health`, 20000);
  if (!up) throw new Error(`Server did not come up at ${baseURL}:\n${serverLog}`);

  chromeProc = spawn(
    chromeBin,
    [
      "--headless=new",
      "--disable-gpu",
      "--no-sandbox",
      "--disable-setuid-sandbox",
      "--disable-dev-shm-usage",
      "--no-first-run",
      "--no-default-browser-check",
      "--disable-background-networking",
      "--remote-debugging-address=127.0.0.1",
      `--remote-debugging-port=${debugPort}`,
      `--user-data-dir=${chromeProfile}`,
      "about:blank",
    ],
    { stdio: ["ignore", "pipe", "pipe"] },
  );
  let chromeStderr = "";
  chromeProc.stderr?.on("data", (d) => { chromeStderr += d.toString(); });

  const cdpReady = await waitForHTTP(`http://127.0.0.1:${debugPort}/json/version`, 30000);
  if (!cdpReady) throw new Error(`Chrome CDP did not start (${chromeBin}): ${chromeStderr}`);

  const targets = await (await fetch(`http://127.0.0.1:${debugPort}/json/list`)).json();
  const pageTarget = targets.find((t) => t.type === "page") || targets[0];
  cdp = new CDPClient(pageTarget.webSocketDebuggerUrl);
  await cdp.ready;

  await cdp.send("Page.enable");
  await cdp.send("Runtime.enable");
  await cdp.send("Network.enable");
  await cdp.send("Log.enable");

  const consoleErrors = [];
  const failedRequests = [];
  let recordErrors = true;
  let signedIn = false;
  const reqMap = new Map();

  cdp.ws.addEventListener("message", (ev) => {
    const msg = JSON.parse(String(ev.data));
    if (!recordErrors) return;
    if (msg.method === "Runtime.consoleAPICalled" && msg.params?.type === "error") {
      consoleErrors.push(msg.params.args?.map((a) => a.value ?? a.description).join(" "));
    } else if (msg.method === "Runtime.exceptionThrown") {
      consoleErrors.push(msg.params?.exceptionDetails?.text || "exception");
    } else if (msg.method === "Network.requestWillBeSent") {
      reqMap.set(msg.params.requestId, msg.params.request.url);
    } else if (msg.method === "Network.responseReceived") {
      const st = msg.params.response.status;
      const url = msg.params.response.url;
      // Expected 403 on GET /api/terminals when --allow-remote-terminal is off (capability probe).
      if (st === 403 && new URL(url).pathname === "/api/terminals") {
        return;
      }
      // The page asks whether it is signed in; before the first sign-in, it is not.
      if (st === 401 && !signedIn && new URL(url).pathname === "/_p4/signed-in") return;
      if (st >= 400 && !url.endsWith("/favicon.ico")) {
        failedRequests.push(`${st} ${url}`);
      }
    } else if (msg.method === "Network.loadingFailed") {
      const url = reqMap.get(msg.params.requestId) || msg.params.requestId;
      if (!msg.params.canceled && !String(url).endsWith("/favicon.ico")) {
        failedRequests.push(`FAIL(${msg.params.errorText}) ${url}`);
      }
    }
  });

  // Step 1: Open http://<lanIP>:<port>/ without a token -> redirected to sign-in page.
  await cdp.send("Page.navigate", { url: `${baseURL}/` });
  const signInURL = await waitUntil(async () => {
    const u = await cdp.evalJS("window.location.href");
    return u && u.includes("/_p4/sign-in/owner/") ? u : null;
  }, "redirect to /_p4/sign-in/owner/");
  console.log("STEP1_SIGNIN_REDIRECT:", signInURL);

  // Step 2: Mint owner link via local CLI command.
  const mintRes = spawnSync(roamBin, ["owner-link", "--isolated-root", isoRoot], { encoding: "utf8" });
  if (mintRes.status !== 0) {
    throw new Error(`pig-roam owner-link failed: ${mintRes.stderr}`);
  }
  const ownerLink = mintRes.stdout.trim();
  console.log("STEP2_MINTED_LINK_PREFIX:", ownerLink.split("#")[0]);

  // Step 3: Redeem owner link in the browser -> lands on app with token stored.
  // Opened over the sign-in page, as in its tab: only the address's fragment changes, and the page has to notice.
  await cdp.send("Page.navigate", { url: ownerLink });
  await waitUntil(async () => {
    return await cdp.evalJS(`(async () => {
      const p = window.location.pathname;
      const sh = window.__pigRoamShell;
      const tok = localStorage.getItem("p4.sign-in");
      return p === "/" && sh && tok && sh.getState().harnesses.length > 0;
    })()`);
  }, "signed-in app load with harnesses");
  signedIn = true;
  console.log("STEP3_SIGNED_IN_LOADED: ok");

  // Step 4: Send a prompt and observe fake harness reply.
  const replyText = await cdp.evalJS(`(async () => {
    const sh = window.__pigRoamShell;
    await sh.sendPrompt("hello remote", { harness: "pig" });
    const msgs = sh.getState().messages || [];
    const asst = msgs.find((m) => m.role === "assistant" && (m.content || "").includes("REMOTE_HARNESS_REPLY_OK"));
    return asst ? asst.content : null;
  })()`);
  if (!replyText || !replyText.includes("REMOTE_HARNESS_REPLY_OK")) {
    throw new Error(`Expected fake harness reply, got: ${JSON.stringify(replyText)}`);
  }
  console.log("STEP4_PROMPT_REPLY:", replyText.trim());

  // Step 5: Switch to opencode.app skin and verify it renders and loads its font.
  const skinResult = await cdp.evalJS(`(async () => {
    const sh = window.__pigRoamShell;
    const skins = sh.listSkins().map((s) => s.id);
    sh.setActiveSkin("opencode.app");
    await new Promise((r) => setTimeout(r, 800));
    await document.fonts.ready;
    const loadedFonts = [];
    for (const f of document.fonts) {
      if (f.status === "loaded") loadedFonts.push(f.family);
    }
    return {
      skins,
      activeSkin: sh.getActiveSkin(),
      loadedFonts: [...new Set(loadedFonts)],
      hasOpenCodeDOM: Boolean(document.querySelector('.oc-shell, [class*="oc-"], [data-skin="opencode.app"]')),
    };
  })()`);
  console.log("STEP5_SKIN_AND_FONTS:", JSON.stringify(skinResult));

  // Step 6: Reload and confirm session persists.
  await cdp.send("Page.reload", { ignoreCache: false });
  await waitUntil(async () => {
    return await cdp.evalJS(`Boolean(window.__pigRoamShell && window.location.pathname === "/" && localStorage.getItem("p4.sign-in") && window.__pigRoamShell.getState().harnesses.length > 0)`);
  }, "reload stays signed in");
  console.log("STEP6_RELOAD_PERSISTED: ok");

  // Step 7: With --allow-remote and NO --allow-remote-terminal, verify terminal, shell command,
  // and file creation are refused with explicit reasons (pause error recorder for expected 403s).
  recordErrors = false;
  const remoteGates = await cdp.evalJS(`(async () => {
    const sh = window.__pigRoamShell;
    const termList = await sh.listTerminals();
    let shellErr = "";
    try { await sh.runShellCommand("echo hi"); } catch (e) { shellErr = String(e?.message || e); }
    let fileErr = "";
    try { await sh.createFile("remote-test.txt", "x"); } catch (e) { fileErr = String(e?.message || e); }
    return { termSupported: termList.supported, termReason: termList.reason || "", shellErr, fileErr };
  })()`);
  console.log("STEP7_REMOTE_TERMINAL_GATES:", JSON.stringify(remoteGates));
  if (remoteGates.termSupported !== false || !remoteGates.termReason.includes("--allow-remote-terminal")) {
    throw new Error("Expected terminal refused with reason: " + JSON.stringify(remoteGates));
  }
  if (!remoteGates.shellErr.includes("--allow-remote-terminal") || !remoteGates.fileErr.includes("--allow-remote-terminal")) {
    throw new Error("Expected shell & file creation refused with reason: " + JSON.stringify(remoteGates));
  }

  // Step 8: Switch back to built-in UI, click the Sign out button (directly or via Me menu in roam-frame), and confirm redirect + 401 with old token.
  const oldToken = await cdp.evalJS(`localStorage.getItem("p4.sign-in")`);
  await cdp.evalJS(`window.__pigRoamShell.setActiveSkin(null)`);
  await waitUntil(async () => {
    return await cdp.evalJS(`Boolean(document.querySelector('[data-pig-roam-sign-out-btn]') || document.querySelector('[data-roam-action="me"]'))`);
  }, "Sign out button or Me menu trigger rendered");
  // A request refused between the server's sign-out and the page's leaving takes the page away first. That is no address
  // to come back to: whoever signs in next starts at the front.
  await cdp.evalJS(`(() => {
    const send = window.fetch;
    history.replaceState(null, '', location.pathname + '#/coding');
    window.fetch = async (input, init) => {
      const answer = await send(input, init);
      if (String(input?.url ?? input).includes('/_p4/sign-out')) {
        await window.__pigRoamShell.fetchResponse('/api/fleet').catch(() => {});
        await new Promise((r) => setTimeout(r, 100));
      }
      return answer;
    };
  })()`);
  const hasDirectSignOut = await cdp.evalJS(`Boolean(document.querySelector('[data-pig-roam-sign-out-btn]'))`);
  if (hasDirectSignOut) {
    await cdp.evalJS(`document.querySelector('[data-pig-roam-sign-out-btn]').click()`);
  } else {
    await cdp.evalJS(`document.querySelector('[data-roam-action="me"]').click()`);
    await waitUntil(async () => {
      return await cdp.evalJS(`Boolean(document.querySelector('[data-roam-panel="me"] [data-roam-action="sign-out"]'))`);
    }, "Sign out action rendered in Me menu");
    await cdp.evalJS(`document.querySelector('[data-roam-panel="me"] [data-roam-action="sign-out"]').click()`);
  }
  const afterSignOutURL = await waitUntil(async () => {
    const u = await cdp.evalJS("window.location.href");
    return u && u.includes("/_p4/sign-in/owner/") ? u : null;
  }, "redirect to /_p4/sign-in/owner/ after Sign out");
  const afterStatus = await cdp.evalJS(`(async () => {
    const r = await fetch("/api/fleet", { headers: { "Authorization": "Bearer " + ${JSON.stringify(oldToken)} } });
    return { afterSignOutFleetStatus: r.status, storedToken: localStorage.getItem("p4.sign-in") };
  })()`);
  console.log("STEP8_SIGNOUT:", JSON.stringify({ afterSignOutURL, ...afterStatus }));
  if (afterStatus.afterSignOutFleetStatus !== 401 || afterStatus.storedToken !== null) {
    throw new Error("Unexpected sign-out result: " + JSON.stringify(afterStatus));
  }
  // Step 9: Companion mode stays on the selected server. A CLI link's
  // loopback origin is not a navigation destination on a phone.
  const fresh = spawnSync(roamBin, ["owner-link", "--isolated-root", isoRoot], { encoding: "utf8" });
  if (fresh.status !== 0) throw new Error("Could not mint companion link");
  const pasted = new URL(fresh.stdout.trim());
  pasted.host = "127.0.0.1:1";
  await waitUntil(() => cdp.evalJS(`Boolean(document.querySelector('#owner:not([hidden]) input'))`), "owner form");
  await cdp.evalJS(`document.querySelector('#ownerLink').focus()`);
  await cdp.send("Input.insertText", { text: pasted.href });
  await cdp.evalJS(`document.querySelector('#owner button').click()`);
  await waitUntil(() => cdp.evalJS(`location.origin === ${JSON.stringify(baseURL)} && location.pathname === '/' &&
    !location.hash && Boolean(window.__pigRoamShell && localStorage.getItem('p4.sign-in'))`), "companion sign in").catch(async (err) => { throw new Error(err.message + " at " + await cdp.evalJS("location.href.replace(/#[A-Za-z0-9_-]{20,}/, '#<code>') + ' ' + document.body.innerText.slice(0, 200)")); });
  console.log("STEP9_COMPANION_SIGNIN: ok");
  console.log("CONSOLE_ERRORS:", JSON.stringify(consoleErrors));
  console.log("FAILED_REQUESTS:", JSON.stringify(failedRequests));
  if (consoleErrors.length > 0 || failedRequests.length > 0) {
    process.exitCode = 1;
  }
} finally {
  if (cdp) cdp.close();
  if (chromeProc) chromeProc.kill("SIGTERM");
  serverProc.kill("SIGTERM");
  await new Promise((r) => setTimeout(r, 400));
  fs.rmSync(isoRoot, { recursive: true, force: true });
}
