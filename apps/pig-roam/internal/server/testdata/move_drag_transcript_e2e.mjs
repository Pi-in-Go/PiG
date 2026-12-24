// Headless Chromium CDP end-to-end verification of AdminTree workspace drag-and-drop
// (allowed drop -> MovedNotice + Undo, refused drop -> data-things-drop="refused")
// and ConversationTranscriptModel rendering.
// Run via: bun internal/server/testdata/move_drag_transcript_e2e.mjs
import { signIn } from "./sign_in.mjs";
import { spawn, spawnSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import net from "node:net";
import { terminalE2E } from "./terminal_e2e.mjs";

const repoRoot = path.resolve(import.meta.dir, "../../..");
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
    const id = ++this.seq;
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
      throw new Error("JS exception: " + JSON.stringify(res.exceptionDetails));
    }
    return res.result?.value;
  }
  close() {
    try { this.ws.close(); } catch {}
  }
}

const tmpDir = fs.mkdtempSync(path.join("/tmp", "pg-mv-"));
const homeDir = path.join(tmpDir, "home");
const workDir = path.join(tmpDir, "work");
const isolatedRoot = path.join(tmpDir, "iso");
const chromeProfile = path.join(tmpDir, "chrome");
fs.mkdirSync(homeDir, { recursive: true });
fs.mkdirSync(workDir, { recursive: true });
fs.mkdirSync(isolatedRoot, { recursive: true });
fs.mkdirSync(chromeProfile, { recursive: true });

// Feed deterministic offers through the same CLI discovery as /api/models.
const bin = path.join(isolatedRoot, "home", ".local", "bin");
fs.mkdirSync(bin, { recursive: true });
fs.writeFileSync(path.join(bin, "pig"), `#!/bin/sh
[ "$1" = --list-models ] || exit 1
cat <<'MODELS'
provider model context max-out thinking images
openrouter anthropic/claude-sonnet-4.6
openrouter anthropic/claude-opus-4.6
openai gpt-5.2-codex
MODELS
`, { mode: 0o700 });

const roamBin = path.join(tmpDir, "pig-roam");
const build = spawnSync("go", ["build", "-o", roamBin, "./cmd/pig-roam"], {
  cwd: repoRoot,
  env: { ...process.env, GOWORK: "off", GOFLAGS: "-p=2" },
  stdio: "inherit",
});
if (build.status !== 0) process.exit(build.status ?? 1);

const port = await getFreePort("127.0.0.1");
const cdpPort = await getFreePort("127.0.0.1");
const baseUrl = `http://127.0.0.1:${port}`;

const server = spawn(roamBin, ["server", "--host", "127.0.0.1", "--port", String(port), "--isolated-root", isolatedRoot, "--cwd", workDir], {
  cwd: workDir,
  env: { ...process.env, HOME: homeDir, SHELL: "/bin/sh", LANG: "en_US.UTF-8" },
  stdio: ["ignore", "pipe", "pipe"],
});
let serverLog = "";
server.stdout.on("data", (d) => { serverLog += d.toString(); });
server.stderr.on("data", (d) => { serverLog += d.toString(); });

let chrome = null;
let cdp = null;

try {
  if (!(await waitForHTTP(`${baseUrl}/api/health`, 25000))) {
    throw new Error("pig-roam server failed to start:\n" + serverLog);
  }
  const { api, pageScript } = await signIn(roamBin, isolatedRoot, baseUrl);
  // Create two plain workspaces under Pi (FolderA, FolderB) and a child workspace under FolderA (SubItem).
  const wsA = await api(`/api/things/workspaces`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ name: "FolderA" }),
  }).then((r) => r.json());
  const wsB = await api(`/api/things/workspaces`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ name: "FolderB" }),
  }).then((r) => r.json());
  const wsChild = await api(`/api/things/workspaces`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ parent: wsA.workspace, name: "SubItem" }),
  }).then((r) => r.json());
  if (!wsA?.workspace || !wsB?.workspace || !wsChild?.workspace) {
    throw new Error("failed to create test workspaces: " + JSON.stringify({ wsA, wsB, wsChild }));
  }

  const conv = await api(`/api/durable/conversations`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ title: "ModelTest" }),
  }).then((r) => r.json());
  const convId = conv?.conversation?.id || conv?.id;

  chrome = spawn(chromeBin, [
    "--headless=new",
    "--disable-gpu",
    "--no-sandbox",
    "--disable-setuid-sandbox",
    "--disable-dev-shm-usage",
    "--no-first-run",
    "--no-default-browser-check",
    "--disable-background-networking",
    "--remote-debugging-address=127.0.0.1",
    `--user-data-dir=${chromeProfile}`,
    `--remote-debugging-port=${cdpPort}`,
    "--window-size=1440,900",
    "about:blank",
  ], { stdio: ["ignore", "ignore", "pipe"] });
  let chromeStderr = "";
  chrome.stderr?.on("data", (d) => { chromeStderr += d.toString(); });

  if (!(await waitForHTTP(`http://127.0.0.1:${cdpPort}/json/version`, 30000))) {
    throw new Error(`chrome CDP failed to start (${chromeBin}): ${chromeStderr}`);
  }

  const targets = await fetch(`http://127.0.0.1:${cdpPort}/json`).then((r) => r.json());
  const pageTarget = targets.find((t) => t.type === "page");
  if (!pageTarget) throw new Error("no chrome page target");
  cdp = new CDPClient(pageTarget.webSocketDebuggerUrl);
  await cdp.send("Page.enable");
  await cdp.send("Page.addScriptToEvaluateOnNewDocument", { source: pageScript });
  await cdp.send("Runtime.enable");
  await cdp.send("Emulation.setDeviceMetricsOverride", { width: 1440, height: 900, deviceScaleFactor: 1, mobile: false });

  await cdp.send("Page.navigate", { url: `${baseUrl}/p4` });
  // Wait for roam-frame Home boot, then enter the classic transcript+composer route for model & transcript checks.
  const booted = await cdp.evaluateInPage(`(async () => {
    for (let i = 0; i < 80; i++) {
      if (window.__pigRoamShell && document.querySelector('[data-slot="main"]') && document.querySelector('[data-roam-home]')) {
        window.__pigRoamShell.setRoute("transcript");
        for (let j = 0; j < 50; j++) {
          if (document.querySelector('[data-composer] [data-model-picker-trigger]')) return true;
          await new Promise((r) => setTimeout(r, 100));
        }
        return false;
      }
      await new Promise((r) => setTimeout(r, 150));
    }
    return false;
  })()`);
  if (!booted) throw new Error("PiG Roam UI did not boot");

  // 1. Verify ConversationTranscriptModel renders turns via pig-roam:session-loaded.
  const transcriptCheck = await cdp.evaluateInPage(`(async () => {
    window.dispatchEvent(new CustomEvent("pig-roam:session-loaded", {
      detail: {
        conversationId: ${JSON.stringify(convId || "conv-1")},
        loadState: "ready",
        messages: [
          { id: "m-1", role: "user", text: "Hello from model\\n> [**Docs**](url) \\x60__init__\\x60\\n~~~\\n> literal\\n~~~" },
          { id: "m-2", role: "assistant", text: "Answer from model", timestamp: new Date().toISOString() },
        ],
      },
    }));
    await new Promise((r) => setTimeout(r, 200));
    const turns = Array.from(document.querySelectorAll('[data-turn-id]')).map((el) => el.textContent || "");
    return { count: turns.length, hasUser: turns.some((t) => t.includes("Hello from model") && t.includes("> literal")), hasAssistant: turns.some((t) => t.includes("Answer from model")),
      quote: document.querySelector("[data-message-quote]")?.textContent };
  })()`);
  if (!transcriptCheck.hasUser || !transcriptCheck.hasAssistant || transcriptCheck.quote !== "Docs __init__") {
    throw new Error("ConversationTranscriptModel render check failed: " + JSON.stringify(transcriptCheck));
  }

  const modelCheck = await cdp.evaluateInPage(`(async () => {
    const shell = window.__pigRoamShell;
    const trigger = document.querySelector("[data-composer] [data-model-picker-trigger]");
    if (!trigger) throw new Error("missing composer picker");
    for (let i = 0; i < 60 && !shell.getState().models.length; i++) {
      await new Promise((r) => setTimeout(r, 100));
    }
    const search = (query) => {
      const field = document.querySelector("[data-composer] [data-model-picker-search]");
      field.value = query;
      field.dispatchEvent(new Event("input", { bubbles: true }));
      return Array.from(document.querySelectorAll("[data-composer] [data-model-option]"), (el) => el.dataset.modelOption);
    };
    trigger.click();
    const grouped = search(" / ... ");
    const first = search("openrouter/opus46")[0];
    const crossed = search("openroutersnnt");
    document.querySelector("[data-model-picker-search]").dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    window.dispatchEvent(new CustomEvent("pig-roam:open-palette"));
    const command = document.querySelector("#pig-roam-cmdk-overlay input");
    command.value = "Change model";
    command.dispatchEvent(new Event("input"));
    command.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter" }));
    const matches = search("codex52");
    document.querySelector("[data-model-picker-search]").dispatchEvent(new KeyboardEvent("keydown", { key: "Enter" }));
    return { grouped, first, crossed, matches, selected: shell.getState().activeModel };
  })()`);
  if (modelCheck.grouped[0] !== "" || modelCheck.first !== "openrouter/anthropic/claude-opus-4.6" ||
      modelCheck.crossed.length || modelCheck.matches.length !== 1 || modelCheck.selected !== "openai/gpt-5.2-codex") {
    throw new Error("model ranking failed: " + JSON.stringify(modelCheck));
  }
  console.log("MODEL_PICKER_OK", JSON.stringify(modelCheck));

  // 2. Navigate to Admin route and verify AdminTree workspace drag-and-drop:
  //    - dragging a child workspace marks self/parent refused and valid target allowed
  //    - dropping on allowed target moves it and displays MovedNotice with working Undo
  const dragCheck = await cdp.evaluateInPage(`(async () => {
    window.__pigRoamShell.setRoute("admin");
    for (let i = 0; i < 50; i++) {
      if (document.querySelector('[data-admin-tree] [data-admin-workspace]')) break;
      await new Promise((r) => setTimeout(r, 150));
    }
    // Wait until children under Coding are rendered.
    for (let i = 0; i < 40; i++) {
      const rows = document.querySelectorAll('[data-admin-tree] [data-admin-workspace]');
      if (rows.length >= 4) break;
      await new Promise((r) => setTimeout(r, 150));
    }
    const rows = Array.from(document.querySelectorAll('[data-admin-tree] [data-admin-workspace]'));
    const byText = (name) => rows.find((el) => (el.querySelector("span")?.textContent || el.textContent || "").trim() === name);
    const folderAEl = byText("FolderA");
    const folderBEl = byText("FolderB");
    const subItemEl = byText("SubItem");
    if (!folderAEl || !folderBEl || !subItemEl) {
      return { ok: false, reason: "missing tree rows", texts: rows.map((r) => r.textContent) };
    }
    const srcRect = subItemEl.getBoundingClientRect();
    const dstRect = folderBEl.getBoundingClientRect();
    // Start pointer drag on SubItem (>5px movement).
    subItemEl.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true, button: 0, pointerId: 1, pointerType: "mouse", clientX: srcRect.left + 8, clientY: srcRect.top + 8 }));
    window.dispatchEvent(new PointerEvent("pointermove", { bubbles: true, pointerId: 1, pointerType: "mouse", clientX: srcRect.left + 20, clientY: srcRect.top + 20 }));
    await new Promise((r) => setTimeout(r, 50));
    const selfDropState = subItemEl.getAttribute("data-things-drop");
    const parentDropState = folderAEl.getAttribute("data-things-drop");
    const targetDropState = folderBEl.getAttribute("data-things-drop");
    // Move over FolderB (allowed target) and release.
    window.dispatchEvent(new PointerEvent("pointermove", { bubbles: true, pointerId: 1, pointerType: "mouse", clientX: dstRect.left + 10, clientY: dstRect.top + 10 }));
    const targetOverAttr = folderBEl.hasAttribute("data-things-drop-over");
    window.dispatchEvent(new PointerEvent("pointerup", { bubbles: true, pointerId: 1, pointerType: "mouse", clientX: dstRect.left + 10, clientY: dstRect.top + 10 }));

    // Wait for MovedNotice, verify move committed, then click Undo and verify move reverted.
    let noticeText = "";
    let movedParentAfterDrop = "";
    let movedParentAfterUndo = "";
    for (let i = 0; i < 40; i++) {
      const notice = document.querySelector('[data-things-moved]');
      if (notice) {
        noticeText = notice.textContent || "";
        const afterDrop = await fetch("/api/things/workspaces?workspace=" + encodeURIComponent(${JSON.stringify(wsChild.workspace)})).then((r) => r.json());
        movedParentAfterDrop = afterDrop?.info?.parent || "";
        const undoBtn = notice.querySelector('[data-things-moved-undo]');
        if (undoBtn) {
          undoBtn.click();
          await new Promise((r) => setTimeout(r, 400));
          const afterUndo = await fetch("/api/things/workspaces?workspace=" + encodeURIComponent(${JSON.stringify(wsChild.workspace)})).then((r) => r.json());
          movedParentAfterUndo = afterUndo?.info?.parent || "";
        }
        break;
      }
      await new Promise((r) => setTimeout(r, 150));
    }
    return { ok: true, selfDropState, parentDropState, targetDropState, targetOverAttr, noticeText, movedParentAfterDrop, movedParentAfterUndo };
  })()`);

  if (!dragCheck.ok) {
    throw new Error("AdminTree drag check failed: " + JSON.stringify(dragCheck));
  }
  if (dragCheck.selfDropState !== "refused" || dragCheck.parentDropState !== "refused") {
    throw new Error("Expected self and current parent refused, got: " + JSON.stringify(dragCheck));
  }
  if (dragCheck.targetDropState !== "allowed" || !dragCheck.targetOverAttr) {
    throw new Error("Expected FolderB allowed+over, got: " + JSON.stringify(dragCheck));
  }
  if (!dragCheck.noticeText.includes("SubItem moved to FolderB")) {
    throw new Error("Expected MovedNotice text, got: " + JSON.stringify(dragCheck));
  }
  if (dragCheck.movedParentAfterDrop !== wsB.workspace) {
    throw new Error("Expected SubItem parent=FolderB after drop, got: " + JSON.stringify(dragCheck));
  }
  if (dragCheck.movedParentAfterUndo !== wsA.workspace) {
    throw new Error("Expected SubItem parent=FolderA after Undo, got: " + JSON.stringify(dragCheck));
  }
  console.log("E2E_OK", JSON.stringify({ transcriptCheck, dragCheck }));
  await terminalE2E(cdp, baseUrl, fs.realpathSync(workDir), api);
} finally {
  if (cdp) cdp.close();
  if (chrome) { try { chrome.kill("SIGKILL"); } catch {} }
  server.kill("SIGTERM");
  await new Promise((r) => setTimeout(r, 300));
  try { server.kill("SIGKILL"); } catch {}
  try { fs.rmSync(tmpDir, { recursive: true, force: true }); } catch {}
}
