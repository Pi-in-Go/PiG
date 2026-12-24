// Headless Chromium CDP end-to-end verification of SettingsView, SettingsButton,
// AddThing (Make + Link + Defaults), PartyPicker (Add someone / Add party / Invite group / Add member),
// PersonView (header marks + PersonDetails + /me account link), and GroupView (header + Add/Remove member).
// Run via: bun internal/server/testdata/things_views_e2e.mjs
import { signIn } from "./sign_in.mjs";
import { spawn, spawnSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import net from "node:net";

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
      const { port } = srv.address();
      srv.close(() => resolve(port));
    });
  });
}

async function waitForHTTP(url, timeoutMs = 15000) {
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
      const msg = JSON.parse(ev.data);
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
  send(method, params = {}) {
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

async function waitFor(cdp, expr, label, timeoutMs = 10000) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    const val = await cdp.evaluateInPage(expr);
    if (val) return val;
    await new Promise((r) => setTimeout(r, 100));
  }
  throw new Error(`timeout waiting for: ${label}`);
}

const tmpDir = fs.mkdtempSync(path.join("/tmp", "pg-tv-"));
const homeDir = path.join(tmpDir, "home");
const workDir = path.join(tmpDir, "work");
const isolatedRoot = path.join(tmpDir, "iso");
const chromeProfile = path.join(tmpDir, "chrome");
fs.mkdirSync(homeDir, { recursive: true });
fs.mkdirSync(workDir, { recursive: true });
fs.mkdirSync(isolatedRoot, { recursive: true });
fs.mkdirSync(chromeProfile, { recursive: true });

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
  env: { ...process.env, HOME: homeDir, PIG_CODING_AGENT_DIR: "", PI_CODING_AGENT_DIR: "" },
  stdio: ["ignore", "pipe", "pipe"],
});
let serverLog = "";
server.stdout.on("data", (d) => { serverLog += d.toString(); });
server.stderr.on("data", (d) => { serverLog += d.toString(); });

let chrome = null;
let cdp = null;

try {
  await waitForHTTP(`${baseUrl}/api/health`);
  const { api, pageScript } = await signIn(roamBin, isolatedRoot, baseUrl);

  // Seed a child workspace and a group so SettingsView, AddThing, PartyPicker, PersonView, GroupView all have live data.
  const rootRes = await (await api(`/api/things/workspaces`)).json();
  const piId = rootRes.info.workspace;
  const subRes = await (await api(`/api/things/workspaces`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ parent: piId, kind: "p4.things.plain", name: "Studio" }),
  })).json();
  const subId = subRes.workspace;

  const grpRes = await (await api(`/api/things/groups`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ workspace: piId, name: "Builders" }),
  })).json();
  const groupId = grpRes.group.group;

  chrome = spawn(chromeBin, [
    "--headless=new",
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
  ], { stdio: ["ignore", "ignore", "pipe"] });
  let chromeStderr = "";
  chrome.stderr?.on("data", (d) => { chromeStderr += d.toString(); });

  if (!(await waitForHTTP(`http://127.0.0.1:${cdpPort}/json/version`, 30000))) {
    throw new Error(`chrome CDP failed to start (${chromeBin}): ${chromeStderr}`);
  }
  const targets = await (await fetch(`http://127.0.0.1:${cdpPort}/json/list`)).json();
  const pageTarget = targets.find((t) => t.type === "page") || targets[0];
  cdp = new CDPClient(pageTarget.webSocketDebuggerUrl);
  await cdp.ready;

  const consoleErrors = [];
  const failedRequests = [];
  await cdp.send("Runtime.enable");
  await cdp.send("Network.enable");
  await cdp.send("Page.enable");
  await cdp.send("Page.addScriptToEvaluateOnNewDocument", { source: pageScript });
  await cdp.send("Emulation.setDeviceMetricsOverride", { width: 1440, height: 900, deviceScaleFactor: 1, mobile: false });

  await cdp.send("Page.navigate", { url: `${baseUrl}/p4` });
  await waitFor(cdp, `Boolean(window.__pigRoamShell && document.querySelector('[data-slot="main"]'))`, "shell loaded");

  // Navigate to Admin & Settings route via shell API.
  await cdp.evaluateInPage(`window.__pigRoamShell.setRoute("admin")`);

  // 1. SettingsButton + SettingsView (WorkspaceSettings: Rename, Opens with, Sections, Archive).
  await waitFor(cdp, `Boolean(document.querySelector('[data-things-settings-button="${subId}"]'))`, "SettingsButton on Studio in AdminTree");
  await cdp.evaluateInPage(`document.querySelector('[data-things-settings-button="${subId}"]').click()`);
  await waitFor(cdp, `Boolean(document.querySelector('[data-things-settings="workspace"] [data-things-rename-input]'))`, "WorkspaceSettings General RenameField");

  await cdp.evaluateInPage(`(() => {
    const inp = document.querySelector('[data-things-settings="workspace"] [data-things-rename-input]');
    inp.value = 'Studio Renamed';
    inp.dispatchEvent(new Event('input', { bubbles: true }));
    document.querySelector('[data-things-settings="workspace"] [data-things-rename]').click();
  })()`);
  await waitFor(cdp, `document.querySelector('[data-admin-workspace="${subId}"]')?.textContent?.includes('Studio Renamed')`, "Studio renamed in AdminTree");

  // Test Opens with dropdown.
  await cdp.evaluateInPage(`(() => {
    const sel = document.querySelector('[data-things-opens-with]');
    if (!sel) throw new Error('opens-with select missing');
    sel.value = 'coding';
    sel.dispatchEvent(new Event('change', { bubbles: true }));
  })()`);

  // Open AddThing from WorkspaceSettings "What is here" section and create a child workspace.
  await cdp.evaluateInPage(`document.querySelector('[data-things-section="what"] [data-things-add]').click()`);
  await waitFor(cdp, `Boolean(document.querySelector('[data-things-add-thing][data-things-held] [data-things-make="p4.things.plain"]'))`, "AddThing MakeChoices");
  await cdp.evaluateInPage(`document.querySelector('[data-things-make="p4.things.plain"]').click()`);
  await waitFor(cdp, `Boolean(document.querySelector('[data-things-make-step="p4.things.plain"] [data-things-make-name]'))`, "AddThing MakeStep");
  await cdp.evaluateInPage(`(() => {
    const inp = document.querySelector('[data-things-make-name]');
    inp.value = 'Lab';
    inp.dispatchEvent(new Event('input', { bubbles: true }));
    document.querySelector('[data-things-make-go]').click();
  })()`);
  await waitFor(cdp, `!document.querySelector('[data-things-add-thing]')`, "AddThing sheet closed after Make");

  // Close Settings sheet.
  await cdp.evaluateInPage(`document.querySelector('[data-sheet-close]').click()`);
  await waitFor(cdp, `!document.querySelector('[data-things-settings]')`, "Settings sheet closed");

  // 2. Open Pi Settings -> Who is here -> Add someone (PartyPicker) -> PersonView (owner) -> Account link, and GroupView (Builders) -> Add member (PartyPicker) -> Remove member.
  await cdp.evaluateInPage(`document.querySelector('[data-things-settings-button="${piId}"]').click()`);
  await waitFor(cdp, `Boolean(document.querySelector('[data-things-section="who"] button'))`, "Who is here button inside Pi Settings");
  await cdp.evaluateInPage(`document.querySelector('[data-things-section="who"] button').click()`);
  await waitFor(cdp, `Boolean(document.querySelector('[data-things-who-is-here] [data-things-open-person]'))`, "Person row button in Who is here");

  // Test PartyPicker via Add someone sheet.
  await cdp.evaluateInPage(`document.querySelector('[data-things-add-person]').click()`);
  await waitFor(cdp, `Boolean(document.querySelector('[data-things-add-person-sheet] [data-things-picker="people"] [data-things-picker-query]'))`, "Add someone PartyPicker");
  await cdp.evaluateInPage(`document.querySelectorAll('[data-sheet-close]')[document.querySelectorAll('[data-sheet-close]').length - 1].click()`);

  // Open PersonView for owner.
  await cdp.evaluateInPage(`document.querySelector('[data-things-open-person]').click()`);
  await waitFor(cdp, `Boolean(document.querySelector('[data-things-person] [data-things-person-mark="you"]') && document.querySelector('[data-things-person-account]'))`, "PersonView with You mark and account link");
  await cdp.evaluateInPage(`document.querySelectorAll('[data-sheet-close]')[document.querySelectorAll('[data-sheet-close]').length - 1].click()`);

  // Open GroupView for Builders, add owner via PartyPicker(parties="persons"), then remove.
  await waitFor(cdp, `Boolean(document.querySelector('[data-things-open-group="${groupId}"]'))`, "Builders group link in Who is here");
  await cdp.evaluateInPage(`document.querySelector('[data-things-open-group="${groupId}"]').click()`);
  await waitFor(cdp, `Boolean(document.querySelector('[data-things-group="${groupId}"] [data-things-add-member]'))`, "GroupView with Add member button");
  await cdp.evaluateInPage(`document.querySelector('[data-things-add-member]').click()`);
  await waitFor(cdp, `Boolean(document.querySelector('[data-things-add-member-sheet] [data-things-pick]'))`, "AddMember PartyPicker rows");
  await cdp.evaluateInPage(`document.querySelector('[data-things-add-member-sheet] [data-things-pick]').click()`);
  await waitFor(cdp, `Boolean(document.querySelector('[data-things-group="${groupId}"] [data-things-member-remove]'))`, "Added member row with Remove button");
  await cdp.evaluateInPage(`document.querySelector('[data-things-group="${groupId}"] [data-things-member-remove]').click()`);
  await waitFor(cdp, `document.querySelector('[data-things-group="${groupId}"]')?.textContent?.includes('Nobody in this group yet.')`, "Member removed and empty state restored");
  // Close GroupView sheet.
  await cdp.evaluateInPage(`document.querySelectorAll('[data-sheet-close]')[document.querySelectorAll('[data-sheet-close]').length - 1].click()`);

  // 6. Create and redeem a guest invite on Pi so the Guests group has 1 member, then test TakeOutGuests confirm sheet.
  const invRes = await api(`/api/things/invites`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ workspace: piId, role: "guest", uses: "one", note: "test guest", expires: 86400000 }),
  });
  if (!invRes.ok) throw new Error(`guest invite failed: ${invRes.status} ${await invRes.text()}`);
  const invData = await invRes.json();
  const inviteToken = new URL(invData.url, baseUrl).hash.replace(/^#/, "");
  const redeemRes = await fetch(`${baseUrl}/_p4/sign-in/invite/`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ token: inviteToken, name: "Guest One" }),
  });
  if (!redeemRes.ok) throw new Error(`guest redeem failed: ${redeemRes.status} ${await redeemRes.text()}`);
  // Re-open Who is here so Guests row is loaded.
  await cdp.evaluateInPage(`document.querySelectorAll('[data-sheet-close]')[document.querySelectorAll('[data-sheet-close]').length - 1].click()`);
  await waitFor(cdp, `Boolean(document.querySelector('[data-things-section="who"] button'))`, "Who is here button inside Pi Settings");
  await cdp.evaluateInPage(`document.querySelector('[data-things-section="who"] button').click()`);
  const guestsPartyKey = await waitFor(cdp, `(() => {
    const btn = Array.from(document.querySelectorAll('[data-things-who-is-here] tr, [data-things-who-is-here] li')).find((tr) => tr.textContent?.includes('Everyone who joined by a guest link'))?.querySelector('[data-things-take-out]');
    return btn ? btn.getAttribute('data-things-take-out') : null;
  })()`, "Guests row Take out button");
  await cdp.evaluateInPage(`document.querySelector('[data-things-take-out="${guestsPartyKey}"]').click()`);
  await waitFor(cdp, `Boolean(document.querySelector('[data-things-take-out-guests] [data-things-take-out-guests-count="1"]') && !document.querySelector('[data-things-take-out-guests-go]').disabled)`, "TakeOutGuests confirm sheet with 1 member enabled");
  await cdp.evaluateInPage(`document.querySelector('[data-things-take-out-guests-cancel]').click()`);
  await cdp.evaluateInPage(`Array.from(document.querySelectorAll('[data-things-who-is-here] button')).find((b) => b.textContent === 'Who may').click()`);
  await waitFor(cdp, `Boolean(document.querySelector('[data-things-manage="share"] [data-things-make]'))`, "Who may MakeCell button");
  await cdp.evaluateInPage(`document.querySelector('[data-things-manage="share"] [data-things-make]').click()`);
  await waitFor(cdp, `Boolean(document.querySelector('[data-things-make-grants] [data-things-make-grant="@make:*"]'))`, "MakeCell popover with @make:* grant");
  // Close all open sheets.
  await cdp.evaluateInPage(`while (document.querySelector('[data-sheet-close]')) { const bs = document.querySelectorAll('[data-sheet-close]'); bs[bs.length - 1].click(); }`);

  // 8. Test ManageDialog(part="what") and FoldedRows via Things inspector tab.
  await cdp.evaluateInPage(`(() => {
    const chip = Array.from(document.querySelectorAll('div[draggable="true"] span')).find((el) => el.textContent?.trim() === 'Things');
    if (chip) { chip.click(); return; }
    const sel = document.querySelector('select[title="Add tab to pane"]');
    if (sel) { sel.value = 'things'; sel.dispatchEvent(new Event('change', { bubbles: true })); }
  })()`);
  await waitFor(cdp, `Boolean(document.querySelector('[data-things-open-what]'))`, "Things inspector What is here button");
  await cdp.evaluateInPage(`document.querySelector('[data-things-open-what]').click()`);
  await waitFor(cdp, `Boolean(document.querySelector('[data-things-manage="what"] [data-things-shows-things]'))`, "ManageDialog(part='what') sheet");
  await cdp.evaluateInPage(`document.querySelector('[data-sheet-close]').click()`);

  // 9. Verify WorkspaceSettings Opens with dropdown populates registered views via resolveViewChoices.
  await cdp.evaluateInPage(`document.querySelector('[data-things-settings-button="${subId}"]').click()`);
  await waitFor(cdp, `Boolean(document.querySelector('[data-things-opens-with] option[value="things.what"]'))`, "WorkspaceSettings Opens with includes things.what from resolveViewChoices");
  await cdp.evaluateInPage(`document.querySelector('[data-sheet-close]').click()`);

  // Collect console/network errors from CDP events.
  for (const ev of cdp.events) {
    if (ev.method === "Runtime.exceptionThrown") consoleErrors.push(ev.params?.exceptionDetails?.text || "exception");
    if (ev.method === "Network.loadingFailed" && !ev.params?.canceled) failedRequests.push(ev.params?.errorText || "failed");
  }

  console.log("THINGS_VIEWS_E2E_OK", JSON.stringify({
    subId,
    groupId,
    consoleErrors,
    failedRequests,
  }));
  if (consoleErrors.length > 0 || failedRequests.length > 0) {
    process.exitCode = 1;
  }
} catch (err) {
  console.error("THINGS_VIEWS_E2E_FAILED:", err);
  if (cdp) {
    try {
      const diag = await cdp.evaluateInPage(`(async () => {
        const wsResp = await fetch('/api/things/workspaces').then(async (r) => ({ status: r.status, text: (await r.text()).slice(0, 300) }));
        return {
          url: location.href,
          route: window.__pigRoamShell?.getState?.()?.activeRoute,
          treeHTML: document.querySelector('[data-admin-tree]')?.innerHTML?.slice(0, 600),
          wsResp,
        };
      })()`);
      console.error("DOM_DIAG:", JSON.stringify(diag));
      const excs = cdp.events.filter((e) => e.method === "Runtime.exceptionThrown" || e.method === "Runtime.consoleAPICalled").map((e) => e.params);
      console.error("RUNTIME_LOGS:", JSON.stringify(excs).slice(0, 2000));
    } catch {}
  }
  console.error("SERVER_LOG:\n" + serverLog);
  process.exitCode = 1;
} finally {
  if (cdp) cdp.close();
  if (chrome) { try { chrome.kill("SIGKILL"); } catch {} }
  try { server.kill("SIGTERM"); } catch {}
  await new Promise((r) => setTimeout(r, 300));
  try { server.kill("SIGKILL"); } catch {}
  try { fs.rmSync(tmpDir, { recursive: true, force: true }); } catch {}
}
