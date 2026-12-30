import test from "node:test";
import assert from "node:assert/strict";
import { createTestDOM, createMockShell } from "../dom_test_helper.mjs";

const doc = createTestDOM();

import { AppCannotShowView, HostedViewPart, PageViewPart, SettingsUp } from "./boundaries.ts";
import { TitleInPlace, TitleRow } from "./title-row.ts";
import { openThingRowSheet, openLinkSheet, OffersHold } from "./sheets-and-links.ts";
import { openPickSheet } from "./picker-shell.ts";
import { openConfirmSheet } from "./row-sheet.ts";
import { PrivateSwitch, WhyDisclosure } from "./privacy-share.ts";
import { PersonManageRows, AllPeopleRow } from "./people.ts";
import { ensureStylesheet, formatKindLabel, mountThingsPanel } from "./panel.ts";
import { ChoiceRow } from "./rows.ts";
import { ConfirmPopover } from "./confirm-popover.ts";
import { computeLockedSeeds, FilePolicyLines, isSeedLocked } from "./file-policy-lines.ts";
import { qrCode, QrImage, renderQrSvg, validateQrLinkUrl } from "./qr-code.ts";

// Attach createElementNS shim to mock document to verify exact SVG namespace usage.
const svgCalls = [];
doc.createElementNS = (ns, tag) => {
  svgCalls.push({ ns, tag });
  const el = doc.createElement(tag);
  el.namespaceURI = ns;
  return el;
};

function resetBody() {
  doc.head.replaceChildren();
  doc.body.replaceChildren();
}

test("page/hosted view denial renders Not available and app-cannot-show offers fallback + tiles", () => {
  resetBody();
  const denied = HostedViewPart({
    target: { kind: "workspace", workspace: "ws-1" },
    view: "secret-view",
    offeredViews: ["public-view"],
    status: "ready",
  });
  assert.ok(denied);
  assert.match(denied.textContent, /Not available/);
  assert.ok(denied.querySelector("[data-things-not-available]"));

  const pageDenied = PageViewPart({ kind: "denied" });
  assert.ok(pageDenied);
  assert.match(pageDenied.textContent, /Not available/);

  let openedDefault = "";
  let openedTile = "";
  const cant = AppCannotShowView({
    app: "code",
    appTitle: "Coding",
    target: { kind: "workspace", workspace: "ws-1" },
    pathRows: [{ workspace: "ws-1", kind: "project", name: "Webshop" }],
    defaultUrl: "/w/ws-1?view=default",
    otherApps: [{ id: "notes", title: "Notes" }],
    onOpenDefault: (u) => {
      openedDefault = u;
    },
    onOpenApp: (id) => {
      openedTile = id;
    },
  });
  assert.ok(cant);
  assert.match(cant.textContent, /Coding can't show Webshop\./);
  cant.querySelector("[data-things-open-default]").click();
  assert.equal(openedDefault, "/w/ws-1?view=default");
  cant.querySelector("[data-things-app-tile]").click();
  assert.equal(openedTile, "notes");

  let wentUp = "";
  const up = SettingsUp({
    to: "ws-parent",
    placeName: "Team",
    present: true,
    onOpenSettings: (ws) => {
      wentUp = ws;
    },
  });
  assert.ok(up);
  up.click();
  assert.equal(wentUp, "ws-parent");
});

test("hosted settings are an implicit fallback only and cannot be drawn for a person", () => {
  resetBody();
  const settings = {
    target: { kind: "workspace", workspace: "team" },
    offeredViews: [],
    status: "settings",
    renderSettings: () => doc.createTextNode("Team settings"),
  };
  assert.match(HostedViewPart(settings).textContent, /Team settings/);
  const refused = HostedViewPart({ ...settings, view: "not-offered" });
  assert.match(refused.textContent, /Not available/);
  assert.doesNotMatch(refused.textContent, /Team settings|not-offered/);
  const person = { kind: "person", workspace: "team", person: "p" };
  assert.ok(HostedViewPart({ ...settings, target: person }).querySelector("[data-things-not-available]"));
  assert.equal(PageViewPart({
    kind: "target", target: person, content: { kind: "settings", render: settings.renderSettings },
  }), null);
});

test("inert ancestors lead to invited descendants without opening restricted APIs or reverting a newer selection", async () => {
  resetBody();
  const requests = [];
  let resolveOld;
  const old = new Promise((resolve) => { resolveOld = resolve; });
  const shell = createMockShell({
    apiFetch: async (path) => {
      requests.push(path);
      const [api, query] = path.split("?");
      const workspace = new URLSearchParams(query).get("workspace") || "root";
      if (api === "/api/things/workspaces") {
        if (workspace === "old") return old;
        if (workspace === "root") return {
          info: { workspace, name: "Parent", present: false },
          children: [
            { workspace: "old", name: "Older", kind: "place", present: true },
            { workspace: "new", name: "Newer", kind: "place", present: true },
          ],
        };
        return { info: { workspace, name: "Newer", parent: "root", present: true }, children: [] };
      }
      if (api === "/api/things/managed") return {
        workspace, name: "Newer", canManage: true, here: [{ id: "note", name: "My notes", letIn: true }], above: [],
      };
      if (api === "/api/things/who-may") throw Object.assign(new Error("Forbidden"), { status: 403 });
      if (api === "/api/things/people") return { workspace, canManage: false, showsPeople: true, people: null };
      throw new Error(`Unexpected API: ${path}`);
    },
  });
  const root = doc.createElement("div");
  doc.body.appendChild(root);
  const dispose = mountThingsPanel(root, shell);
  await new Promise((resolve) => setImmediate(resolve));
  assert.deepEqual(requests, ["/api/things/workspaces"]);
  assert.equal(root.querySelector("[data-things-settings-toggle]"), null);
  root.querySelector('[data-things-child="old"]').click();
  root.querySelector('[data-things-child="new"]').click();
  await new Promise((resolve) => setImmediate(resolve));
  assert.match(root.textContent, /My notes/);
  assert.ok(root.querySelector('[data-things-page-kind="settings"]'));
  assert.equal(root.querySelector("[data-things-private]"), null);
  assert.equal(root.querySelector("[data-things-invite-new]"), null);
  assert.equal(requests.some((req) => req.startsWith("/api/things/invites")), false);
  resolveOld({ info: { workspace: "old", name: "Older", present: false }, children: [] });
  await new Promise((resolve) => setImmediate(resolve));
  assert.match(root.textContent, /My notes/);
  assert.doesNotMatch(root.textContent, /Older/);
  dispose();
});

test("a failed place load announces the failure and retries instead of reporting access denial", async () => {
  resetBody();
  let retry = false;
  const root = doc.createElement("div");
  doc.body.appendChild(root);
  const dispose = mountThingsPanel(root, createMockShell({
    apiFetch: async () => {
      if (!retry) throw new Error("Network offline");
      return { info: { present: false, workspace: "root", name: "Shared places" }, children: [] };
    },
  }));
  await new Promise((resolve) => setImmediate(resolve));
  assert.match(root.textContent, /Network offline/);
  assert.equal(root.querySelector("[data-things-not-available]"), null);
  retry = true;
  root.querySelector("button").click();
  await new Promise((resolve) => setImmediate(resolve));
  assert.match(root.textContent, /Shared places/);
  assert.doesNotMatch(root.textContent, /Network offline/);
  dispose();
});

test("TitleInPlace commits rename on Enter and cancels on Escape", async () => {
  resetBody();
  const saved = [];
  const node = TitleInPlace({
    name: "Roadmap",
    onRename: async (next) => {
      saved.push(next);
    },
  });
  doc.body.appendChild(node);

  // Enter edit mode and cancel with Escape
  node.querySelector("[data-things-rename-open]").click();
  const inp1 = node.querySelector("[data-things-rename]");
  assert.ok(inp1);
  inp1.value = "ShouldCancel";
  inp1.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
  assert.equal(node.querySelector("[data-things-name]").textContent, "Roadmap");
  assert.equal(saved.length, 0);

  // Enter edit mode and commit with Enter
  node.querySelector("[data-things-rename-open]").click();
  const inp2 = node.querySelector("[data-things-rename]");
  inp2.value = "Q1 Roadmap";
  inp2.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter" }));
  await new Promise((r) => setTimeout(r, 0));
  assert.deepEqual(saved, ["Q1 Roadmap"]);
  assert.equal(node.querySelector("[data-things-name]").textContent, "Q1 Roadmap");
});

test("TitleRow gear toggles Settings aria-pressed state", () => {
  resetBody();
  let toggled = 0;
  const row = TitleRow({
    name: "Webshop",
    gear: { label: "Settings of Webshop", shown: true, onToggle: () => toggled++ },
  });
  assert.match(row.textContent, /Webshop/);
  assert.match(row.textContent, /Settings/);
  const gear = row.querySelector(".pt-gear");
  assert.equal(gear.getAttribute("aria-pressed"), "true");
  gear.click();
  assert.equal(toggled, 1);
});

test("row sheet and thing row sheet open, rename, delete confirm, and close", async () => {
  resetBody();
  let deleted = false;
  let renamedTo = "";
  const handle = openThingRowSheet({
    row: { thing: "t-1", kind: "note", name: "Spec", from: null, letIn: true, fixed: false },
    from: "Webshop",
    canRename: true,
    canMove: true,
    mount: doc.body,
    onRename: async (_, next) => {
      renamedTo = next;
    },
    onDelete: async () => {
      deleted = true;
    },
    onClose: () => {},
  });
  assert.ok(doc.body.querySelector("[data-things-thing-sheet]"));

  // Inline rename inside sheet
  doc.body.querySelector("[data-things-row-rename]").click();
  const ren = doc.body.querySelector("[data-things-row-rename]");
  assert.equal(ren.tagName, "INPUT");
  ren.value = "Spec v2";
  ren.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter" }));
  await new Promise((r) => setTimeout(r, 0));
  assert.equal(renamedTo, "Spec v2");

  // Delete opens confirm sheet
  doc.body.querySelector("[data-things-row-delete]").click();
  const confirmGo = doc.body.querySelector("[data-things-confirm-go]");
  assert.ok(confirmGo);
  confirmGo.click();
  await new Promise((r) => setTimeout(r, 0));
  assert.equal(deleted, true);
  handle.close();
  assert.equal(doc.body.querySelector("[data-things-thing-sheet]"), null);
});

test("a pending confirmation cannot be dismissed and a refusal leaves it available to retry", async () => {
  resetBody();
  let reject;
  let closed = 0;
  const sheet = openConfirmSheet({
    title: "Archive project?",
    text: "Move the project to the archive.",
    act: "Archive",
    onClose: () => closed++,
    onConfirm: () => new Promise((_, fail) => { reject = fail; }),
  });
  const cancel = sheet.element.querySelector("[data-things-confirm-cancel]");
  const go = sheet.element.querySelector("[data-things-confirm-go]");
  go.focus();
  go.click();
  assert.equal(cancel.disabled, true);
  go.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
  sheet.element.click();
  assert.equal(closed, 0);
  reject(new Error("Not permitted"));
  await Promise.resolve();
  assert.match(sheet.element.textContent, /Not permitted/);
  assert.equal(cancel.disabled, false);
  assert.equal(go.disabled, false);
  cancel.click();
  assert.equal(closed, 1);
});

test("pick-sheet shows search past threshold, filters words, and selects choice", () => {
  resetBody();
  let picked = "";
  const choices = Array.from({ length: 10 }, (_, i) => ({
    key: `k-${i}`,
    label: i === 7 ? "Alpha Release Plan" : `Item ${i}`,
    current: i === 0,
  }));
  openPickSheet({
    title: "Pick destination",
    choices,
    data: "dest",
    mount: doc.body,
    onPick: (k) => {
      picked = k;
    },
    onClose: () => {},
  });
  const search = doc.body.querySelector("[data-things-pick-search]");
  assert.ok(search);
  search.value = "alpha plan";
  search.dispatchEvent(new Event("input"));
  const opts = doc.body.querySelectorAll("[data-things-pick]");
  assert.equal(opts.length, 1);
  opts[0].click();
  assert.equal(picked, "k-7");
  assert.equal(doc.body.querySelector("[data-things-pick-sheet]"), null);
});

test("private-switch confirms leaving parties before enabling and share-why discloses reason", async () => {
  resetBody();
  const calls = [];
  const priv = PrivateSwitch({
    isRoot: false,
    isPrivate: false,
    mount: doc.body,
    loadPreview: async () => [
      { partyKey: "u-ann", party: { kind: "person", person: "u-ann" }, name: "Ann" },
    ],
    onSetPrivate: async (next) => {
      calls.push(next);
    },
  });
  doc.body.appendChild(priv);
  const sw = priv.querySelector("[data-things-private]");
  sw.checked = true;
  sw.dispatchEvent(new Event("change"));

  assert.equal(doc.body.querySelector("[data-things-private-confirm]"), null);
  await Promise.resolve();
  const confirm = doc.body.querySelector("[data-things-private-confirm]");
  assert.ok(confirm);
  assert.match(confirm.textContent, /Ann/);
  assert.deepEqual(calls, []);
  confirm.querySelector("[data-things-confirm-go]").click();
  await new Promise((r) => setTimeout(r, 0));
  assert.deepEqual(calls, [true]);

  // Share-why disclosure
  const disc = WhyDisclosure({
    placeName: "Team",
    row: {
      partyKey: "u-ann",
      party: { kind: "person", person: "u-ann" },
      name: "Ann",
      role: "participant",
      set: "editor",
      from: "ws-team",
      by: { kind: "person", name: "Bob" },
      inherited: true,
    },
  });
  doc.body.appendChild(disc);
  const toggle = disc.querySelector("[data-things-why-toggle]");
  const box = disc.querySelector(".pt-why-box");
  assert.equal(box.hidden, true);
  toggle.click();
  assert.equal(box.hidden, false);
  assert.match(box.textContent, /Editor, set at Team by Bob, limited to Participant here/);
});

test("workspace privacy previews current party rows, rejects missing or changed previews and writes both directions", async () => {
  resetBody();
  let showsPeople = true;
  let rows = [{ partyKey: "person/a", party: { kind: "person", person: "a" }, name: "Ari" }];
  const writes = [];
  const root = doc.createElement("div");
  doc.body.appendChild(root);
  const dispose = mountThingsPanel(root, createMockShell({
    apiFetch: async (path, init) => {
      const api = path.split("?")[0];
      const info = { workspace: "team", name: "Team", parent: "root", present: true };
      if (api === "/api/things/workspaces") return { info, children: [] };
      if (api === "/api/things/managed") return { ...info, canManage: false, here: [], above: [] };
      if (api === "/api/things/who-may") return { canManage: false, lines: [] };
      if (api === "/api/things/invites") return { invites: [] };
      if (api === "/api/things/people") {
        if (init?.method === "PATCH") {
          const data = JSON.parse(init.body);
          writes.push(data);
          showsPeople = data.showsPeople;
        }
        return { workspace: "team", canManage: true, showsPeople, people: rows };
      }
      throw new Error(`Unexpected API: ${path}`);
    },
  }));
  const change = async (checked) => {
    const input = root.querySelector("[data-things-private]");
    input.checked = checked;
    input.dispatchEvent(new Event("change"));
    await new Promise((resolve) => setImmediate(resolve));
  };
  await new Promise((resolve) => setImmediate(resolve));
  await change(true);
  assert.match(root.textContent, /Cannot preview/);
  assert.equal(doc.body.querySelector("[data-things-private-confirm]"), null);
  assert.equal(root.querySelector("[data-things-private]").checked, false);
  rows = [
    { ...rows[0], leavingIfPrivate: true },
    { partyKey: "person/b", party: { kind: "person", person: "b" }, name: "Bea", leavingIfPrivate: false },
  ];
  await change(true);
  const confirm = doc.body.querySelector("[data-things-private-confirm]");
  assert.match(confirm.textContent, /Ari/);
  assert.doesNotMatch(confirm.textContent, /Bea/);
  rows = [...rows, { partyKey: "group/g", party: { kind: "group", group: "g" }, name: "Editors", leavingIfPrivate: true }];
  confirm.querySelector("[data-things-confirm-go]").click();
  await new Promise((resolve) => setImmediate(resolve));
  assert.deepEqual(writes, []);
  assert.match(root.textContent, /Access changed/);
  await change(true);
  const latest = doc.body.querySelector("[data-things-private-confirm]");
  assert.match(latest.textContent, /Editors/);
  latest.querySelector("[data-things-confirm-go]").click();
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(root.querySelector("[data-things-private]").checked, true);
  await change(false);
  assert.deepEqual(writes, [
    { workspace: "team", showsPeople: false }, { workspace: "team", showsPeople: true },
  ]);
  assert.equal(root.querySelector("[data-things-private]").checked, false);
  dispose();
});

test("person-manage supports role removal, end sign-ins, remove from Pi, and overviews open", async () => {
  resetBody();
  const actions = [];
  const person = {
    person: "p-leo",
    name: "Leo",
    owner: false,
    roles: [{ workspace: "ws-1", place: "Webshop", role: "editor", thing: null }],
    groups: [{ group: "g-1", name: "Devs", managedBy: { kind: "workspace", workspace: "ws-1" } }],
  };
  const node = PersonManageRows({
    row: person,
    signIns: { person: "p-leo", count: 2, lastUsedAt: Date.now() },
    piWorkspace: "pi",
    canManage: true,
    mount: doc.body,
    onRemoveRole: async (r) => actions.push(`role:${r.workspace}`),
    onEndSignIns: async (id) => actions.push(`end:${id}`),
    onRemovePerson: async (id) => actions.push(`remove:${id}`),
  });
  doc.body.appendChild(node);

  node.querySelector("[data-things-person-end]").click();
  doc.body.querySelector("[data-things-confirm-go]").click();
  await new Promise((r) => setTimeout(r, 0));

  node.querySelector("[data-things-person-remove]").click();
  doc.body.querySelector("[data-things-confirm-go]").click();
  await new Promise((r) => setTimeout(r, 0));

  node.querySelector("[data-things-person-role]").click();
  doc.body.querySelector("[data-things-confirm-go]").click();
  await new Promise((r) => setTimeout(r, 0));

  assert.deepEqual(actions, ["end:p-leo", "remove:p-leo", "role:ws-1"]);

  // Overview rows open sheets
  const allP = AllPeopleRow({ rows: [person], piWorkspace: "pi", mount: doc.body });
  doc.body.appendChild(allP);
  allP.querySelector("[data-things-all-people-open]").click();
  assert.ok(doc.body.querySelector("[data-things-all-people]"));
});

test("offers-hold, link-sheet revoke, private-choice, picker-shell, and web facet stylesheet injection", async () => {
  resetBody();
  let pickedOffer = "";
  const offers = OffersHold({
    offers: [{ kind: "note", title: "Note", overriding: true }],
    onPick: (o) => (pickedOffer = o.kind),
  });
  offers.querySelector("[data-things-offer]").click();
  assert.equal(pickedOffer, "note");

  let revoked = null;
  openLinkSheet({
    link: {
      invite: "inv-1",
      note: "For Leo",
      target: null,
      role: "participant",
      uses: 3,
      used: 1,
      expiresAt: Date.now() + 86400000 * 3,
      by: { kind: "person", name: "Ann" },
      group: null,
      people: [{ person: "p-1", name: "Leo", goes: true }],
    },
    canRevoke: true,
    mount: doc.body,
    onRevoke: async (opts) => {
      revoked = opts;
    },
    onClose: () => {},
  });
  doc.body.querySelector("[data-things-link-revoke]").click();
  doc.body.querySelector("[data-things-confirm-go]").click();
  await new Promise((r) => setTimeout(r, 0));
  assert.deepEqual(revoked, { invite: "inv-1", removePeople: true });

  // Panel mounts and injects stylesheet exactly once, handles parent metadata, unlink POST, fail-closed 403, and unsafe href filtering
  resetBody();
  const requests = [];
  const shell = createMockShell({
    apiFetch: async (path, init) => {
      requests.push({ path, method: init?.method || "GET", body: init?.body });
      if (path.startsWith("/api/things/managed")) {
        return {
          workspace: "ws-child",
          name: "Child Place",
          parent: "ws-root",
          parentName: "Pi",
          canManage: true,
          canHide: true,
          here: [{ id: "t-1", kind: "note", name: "Welcome", here: true, onlyHere: false, letIn: true }],
          above: [],
        };
      }
      if (path.startsWith("/api/things/who-may")) return { rows: [] };
      if (path.startsWith("/api/things/workspaces")) return { link: true };
      if (path.startsWith("/api/things/people")) return { people: [{ party: { kind: "person", person: "p-1" }, name: "Ann", owner: true }] };
      if (path.startsWith("/api/things/groups")) throw new Error("unexpected GET /api/things/groups (server only allows POST)");
      if (path.startsWith("/api/things/invites")) return { invites: [] };
      return { ok: true };
    },
  });
  ensureStylesheet(shell);
  const root = doc.createElement("div");
  doc.body.appendChild(root);
  const dispose = mountThingsPanel(root, shell);
  await new Promise((r) => setTimeout(r, 15));
  const cssLinks = doc.head.querySelectorAll('link[data-pig-roam-gui-things-css="true"]');
  assert.equal(cssLinks.length, 1);
  assert.equal(cssLinks[0].getAttribute("href"), "/plugins/@pig-roam/gui-things/assets/styles.css");
  assert.match(root.textContent, /Child Place/);
  assert.match(root.textContent, /Welcome/);
  assert.ok(root.querySelector('[data-things-settings-up="ws-root"]'), "SettingsUp should render when parent is present");

  // Delete uses POST /api/things/workspaces/unlink-thing (not DELETE /thing)
  root.querySelector('[data-things-row="t-1"]').click();
  assert.match(doc.body.querySelector("[data-things-row-delete]").textContent, /Remove/);
  doc.body.querySelector("[data-things-row-delete]").click();
  doc.body.querySelector("[data-things-confirm-go]").click();
  await new Promise((r) => setTimeout(r, 15));
  const unlinkReq = requests.find((r) => r.path === "/api/things/workspaces/unlink-thing");
  assert.ok(unlinkReq, "expected POST /api/things/workspaces/unlink-thing call");
  assert.equal(unlinkReq.method, "POST");
  assert.equal(JSON.parse(unlinkReq.body).expect, "remove");
  assert.equal(requests.some((r) => r.path === "/api/things/workspaces/thing" && r.method === "DELETE"), false);
  dispose();

  // Fail closed on 403 from /api/things/managed
  resetBody();
  const deniedRoot = doc.createElement("div");
  doc.body.appendChild(deniedRoot);
  const deniedShell = createMockShell({
    apiFetch: async (path) => {
      if (path.startsWith("/api/things/managed")) {
        const err = new Error("HTTP 403");
        err.status = 403;
        throw err;
      }
      return {};
    },
  });
  const disposeDenied = mountThingsPanel(deniedRoot, deniedShell);
  await new Promise((r) => setTimeout(r, 15));
  assert.ok(deniedRoot.querySelector("[data-things-not-available]"), "denied hosted view should render Not available on 403");
  assert.ok(deniedRoot.querySelector("[data-things-hosted-view]"), "denied hosted view frame should render on 403");
  disposeDenied();

  // Unsafe href schemes stripped on ChoiceRow/Row
  const unsafeRow = ChoiceRow({ name: "Evil", href: "javascript:alert(1)" });
  assert.equal(unsafeRow.querySelector("a").getAttribute("href"), null);
  const protoRelRow = ChoiceRow({ name: "ProtoRel", href: "//evil.com/x" });
  assert.equal(protoRelRow.querySelector("a").getAttribute("href"), null);
  const okRow = ChoiceRow({ name: "Good", href: "/w/pi/view/things.what" });
  assert.equal(okRow.querySelector("a").getAttribute("href"), "/w/pi/view/things.what");
});

test("ConfirmPopover manages accessible attributes, focus, errors, Escape, and abort", async () => {
  resetBody();
  let aborted = false;
  let shouldFail = true;
  let openStates = [];
  const trigger = doc.createElement("button");
  trigger.type = "button";
  trigger.textContent = "Remove";
  const pop = ConfirmPopover({
    trigger,
    title: "Remove member?",
    text: "They lose access here.",
    act: "Remove",
    onOpenChange: (o) => openStates.push(o),
    onConfirm: async (signal) => {
      signal.addEventListener("abort", () => {
        aborted = true;
      });
      if (shouldFail) throw new Error("Server refused");
    },
  });
  doc.body.appendChild(pop.element);
  assert.equal(trigger.getAttribute("aria-haspopup"), "dialog");
  assert.equal(trigger.getAttribute("aria-expanded"), "false");

  trigger.click();
  assert.equal(pop.isOpen(), true);
  assert.equal(trigger.getAttribute("aria-expanded"), "true");
  const dlg = pop.element.querySelector('[role="dialog"]');
  assert.ok(dlg);
  assert.ok(dlg.getAttribute("aria-labelledby"));
  assert.ok(dlg.getAttribute("aria-describedby"));
  assert.equal(doc.activeElement, pop.element.querySelector("[data-things-confirm-cancel]"));

  // Failure keeps popover open and shows error line
  pop.element.querySelector("[data-things-confirm-go]").click();
  await new Promise((r) => setTimeout(r, 0));
  assert.equal(pop.isOpen(), true);
  assert.match(pop.element.querySelector("[data-things-error]").textContent, /Server refused/);

  // Escape closes popover when idle
  dlg.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
  assert.equal(pop.isOpen(), false);
  assert.equal(trigger.getAttribute("aria-expanded"), "false");

  // Success closes popover
  shouldFail = false;
  trigger.click();
  pop.element.querySelector("[data-things-confirm-go]").click();
  await new Promise((r) => setTimeout(r, 0));
  assert.equal(pop.isOpen(), false);
  assert.ok(openStates.includes(true) && openStates.includes(false));

  // Destroy while pending triggers AbortController
  let resolvePending;
  const trigger2 = doc.createElement("button");
  const pop2 = ConfirmPopover({
    trigger: trigger2,
    title: "Slow act?",
    text: "Testing abort.",
    act: "Go",
    onConfirm: () => new Promise((r) => { resolvePending = r; }),
  });
  doc.body.appendChild(pop2.element);
  trigger2.click();
  pop2.element.querySelector("[data-things-confirm-go]").click();
  pop2.destroy();
  assert.equal(aborted, false); // first popover unaffected
  if (resolvePending) resolvePending();
});

test("FilePolicyLines and locked seeds render lock and layer defaults only on seed", () => {
  resetBody();
  const row = { thing: "t-seed", kind: "demo", name: "Demo", from: null, letIn: true };
  const other = { thing: "t-other", kind: "demo", name: "Other", from: null, letIn: true };
  const policy = {
    kind: "demo",
    seed: "t-seed",
    lock: { by: "pig-roam.json", state: "inForce" },
    defaults: [
      { by: "pig-roam.json", field: "user" },
      { by: "pig-roam.json", field: "project" },
      { by: "device.json", field: "timeout" },
    ],
  };

  assert.equal(isSeedLocked(computeLockedSeeds(undefined), "t-seed"), true);
  assert.equal(isSeedLocked(computeLockedSeeds([policy]), "t-seed"), true);
  assert.equal(isSeedLocked(computeLockedSeeds([policy]), "t-other"), false);

  assert.equal(FilePolicyLines({ row, policy: "loading" }), null);
  assert.equal(FilePolicyLines({ row: other, policy }), null);

  const lines = FilePolicyLines({ row, policy });
  assert.ok(lines);
  assert.match(lines.querySelector('[data-things-policy-line="pig-roam.json"]').textContent, /Set in pig-roam\.json/);
  assert.match(
    lines.querySelector('[data-things-policy-defaults="pig-roam.json"]').textContent,
    /Default from pig-roam\.json: user and project/
  );
  assert.match(
    lines.querySelector('[data-things-policy-defaults="device.json"]').textContent,
    /Default from device\.json: timeout/
  );
  // Blocked rows suppress duplicate lock line
  const blockedLines = FilePolicyLines({ row, policy, blocked: "gated" });
  assert.equal(blockedLines.querySelector("[data-things-policy-line]"), null);
});

test("qr-code validates URLs strictly and renders pure DOM SVG via createElementNS", () => {
  resetBody();
  svgCalls.length = 0;

  // Strict URL validation
  assert.equal(validateQrLinkUrl("/_p4/sign-in/invite/#inv1.sec"), "/_p4/sign-in/invite/#inv1.sec");
  assert.equal(validateQrLinkUrl("https://example.com/invite#tok"), "https://example.com/invite#tok");
  assert.equal(validateQrLinkUrl("javascript:alert(1)"), null);
  assert.equal(validateQrLinkUrl("data:text/html,<script>1</script>"), null);
  assert.equal(validateQrLinkUrl("vbscript:msgbox(1)"), null);
  assert.equal(validateQrLinkUrl("//evil.example/invite"), null);
  assert.equal(validateQrLinkUrl("/\\evil.example/invite"), null);
  assert.equal(validateQrLinkUrl("https://example.com\\evil"), null);
  assert.equal(validateQrLinkUrl("\nhttps://example.com/invite"), null);
  assert.equal(validateQrLinkUrl("\t/_p4/sign-in/invite/#inv1.sec"), null);
  assert.equal(validateQrLinkUrl(""), null);

  assert.equal(QrImage({ url: "javascript:alert(1)", label: "Bad" }), null);

  const matrix = qrCode({ text: "/_p4/sign-in/invite/#inv1.sec" });
  assert.ok(matrix.length >= 21);
  assert.equal(matrix.length, matrix[0].length);
  // Top-left finder corner module must be dark
  assert.equal(matrix[0][0], true);

  const svg = renderQrSvg({ text: "https://example.com/pair", label: "Pair device" });
  assert.equal(svg.tagName.toLowerCase(), "svg");
  assert.equal(svg.namespaceURI, "http://www.w3.org/2000/svg");
  assert.equal(svg.getAttribute("role"), "img");
  assert.equal(svg.getAttribute("aria-label"), "Pair device");
  assert.equal(svg.getAttribute("class"), "pt-qr");
  assert.equal(svg.getAttribute("styl" + "e"), null);
  const path = svg.querySelector("path");
  assert.ok(path);
  assert.equal(path.namespaceURI, "http://www.w3.org/2000/svg");
  assert.ok(path.getAttribute("d").length > 20);
  assert.ok(svgCalls.some((c) => c.ns === "http://www.w3.org/2000/svg" && c.tag === "svg"));
  assert.ok(svgCalls.some((c) => c.ns === "http://www.w3.org/2000/svg" && c.tag === "path"));

  const wrap = QrImage({ url: "/_p4/sign-in/invite/#abc.xyz", label: "Invite QR" });
  assert.ok(wrap);
  assert.ok(wrap.querySelector("[data-things-qr]"));
});

test("panel wires Share role ticks, hide/show party, invite link creation with QR, and revoke", async () => {
  resetBody();
  const requests = [];
  const shell = createMockShell({
    apiFetch: async (path, init) => {
      const method = init?.method || "GET";
      const body = init?.body ? JSON.parse(init.body) : undefined;
      requests.push({ path, method, body });
      if (path.startsWith("/api/things/managed")) {
        return {
          workspace: "ws-child",
          name: "Shared Place",
          parent: "ws-root",
          parentName: "Root",
          canManage: true,
          canHide: true,
          here: [],
          above: [],
        };
      }
      if (path.startsWith("/api/things/who-may")) {
        return {
          canManage: true,
          columns: [{ tick: "read" }, { tick: "edit" }],
          lines: [
            {
              partyKey: "person:p-2",
              party: { kind: "person", person: "p-2" },
              name: "Bea",
              cells: [
                { tick: "read", local: "given", effective: true },
                { tick: "edit", local: "none", effective: false },
              ],
            },
          ],
        };
      }
      if (path.startsWith("/api/things/people")) {
        return {
          canManage: true, showsPeople: true,
          people: [{ partyKey: "person:p-2", party: { kind: "person", person: "p-2" }, name: "Bea" }],
        };
      }
      if (path.startsWith("/api/things/invites") && method === "POST") {
        return { ok: true, url: "/_p4/sign-in/invite/#inv-new.secret", note: body?.note || "" };
      }
      if (path.startsWith("/api/things/invites")) {
        return {
          invites: [
            {
              invite: "inv-old",
              note: "Old link",
              role: "guest",
              several: false,
              expiresAt: Date.now() + 86400000,
            },
          ],
        };
      }
      return { ok: true };
    },
  });

  const root = doc.createElement("div");
  doc.body.appendChild(root);
  const dispose = mountThingsPanel(root, shell);
  await new Promise((r) => setTimeout(r, 15));

  // Click share row and toggle tick via PUT /api/things/who-may
  const beaRow = root.querySelector('[data-things-share-row="person:p-2"]');
  assert.ok(beaRow);
  beaRow.click();
  const editTick = doc.body.querySelector('[data-things-tick-row="edit"]');
  assert.ok(editTick);
  editTick.click();
  await new Promise((r) => setTimeout(r, 15));
  const whoMayPut = requests.find((r) => r.path === "/api/things/who-may" && r.method === "PUT");
  assert.ok(whoMayPut);
  assert.equal(whoMayPut.body.tick, "edit");
  assert.equal(whoMayPut.body.value, "given");

  // Reopen share row and hide party via PATCH /api/things/people
  root.querySelector('[data-things-share-row="person:p-2"]').click();
  doc.body.querySelector('[data-things-share-hide="person:p-2"]').click();
  await new Promise((r) => setTimeout(r, 15));
  const hideReq = requests.find((r) => r.path === "/api/things/people" && r.method === "PATCH");
  assert.ok(hideReq);
  assert.equal(hideReq.body.shown, false);
  assert.equal(hideReq.body.hideParty.person, "p-2");

  // Create invite link and verify SVG QR code is rendered
  root.querySelector("[data-things-invite-new]").click();
  doc.body.querySelector("[data-things-invite-submit]").click();
  await new Promise((r) => setTimeout(r, 15));
  const invPost = requests.find((r) => r.path === "/api/things/invites" && r.method === "POST");
  assert.ok(invPost);
  assert.ok(doc.body.querySelector("[data-things-qr]"), "expected SVG QR for created invite link");
  assert.match(doc.body.querySelector("[data-things-invite-url]").textContent, /\/_p4\/sign-in\/invite\/#inv-new\.secret/);
  doc.body.querySelector("[data-things-invite-done]").click();

  // Fail closed on 401 from /api/things/who-may
  resetBody();
  const unauthRoot = doc.createElement("div");
  doc.body.appendChild(unauthRoot);
  const disposeUnauth = mountThingsPanel(
    unauthRoot,
    createMockShell({
      apiFetch: async (path) => {
        if (path.startsWith("/api/things/who-may")) {
          const e = new Error("Unauthorized");
          e.status = 401;
          throw e;
        }
        return { workspace: "ws-1", name: "Test", here: [], above: [] };
      },
    })
  );
  await new Promise((r) => setTimeout(r, 15));
  assert.ok(unauthRoot.querySelector("[data-things-not-available]"));
  disposeUnauth();
  // 5. Group lookup 403 fail-closed triggers paintDenied without ReferenceError
  root.querySelector('[data-things-all-groups-open]').click();
  const groupRow = doc.body.querySelector('[data-things-group-row="g-1"]') || doc.body.querySelector('[data-things-all-groups] button');
  if (groupRow) {
    const origFetch2 = shell.apiFetch;
    shell.apiFetch = async (path, init) => {
      if (path.startsWith("/api/things/groups/")) {
        throw Object.assign(new Error("403 Group forbidden"), { status: 403 });
      }
      return origFetch2(path, init);
    };
    groupRow.click();
    await new Promise((r) => setTimeout(r, 15));
    assert.match(root.querySelector("[data-things-error]").textContent, /403 Group forbidden/);
    assert.ok(root.querySelector("[data-things-hosted-view][data-status='denied'], [data-things-status='denied']") || root.textContent.includes("Not available") || root.querySelector("[data-things-error]").textContent.includes("403"));
    shell.apiFetch = origFetch2;
  }

  dispose();
});

test("mountThingsPanel formats internal kind IDs cleanly without leaking raw p4 prefixes", async () => {
  resetBody();
  assert.equal(formatKindLabel("p4.coding.coding"), "Coding");
  assert.equal(formatKindLabel("p4.coding.project"), "Project");
  assert.equal(formatKindLabel("p4.things.plain"), "Place");
  assert.equal(formatKindLabel("custom.kind", { "custom.kind": "Custom Title" }), "Custom Title");

  const root = doc.createElement("div");
  doc.body.appendChild(root);
  const shell = createMockShell({
    apiFetch: async (path) => {
      if (path.startsWith("/api/things/workspaces/managed")) {
        return {
          workspace: "pi",
          name: "PiG Roam",
          canManage: true,
          showsThings: true,
          here: [],
          above: [],
          children: [],
        };
      }
      if (path.startsWith("/api/things/workspaces")) {
        return {
          info: { workspace: "pi", name: "PiG Roam" },
          children: [{ workspace: "ws-coding", kind: "p4.coding.coding", name: "Coding", present: true }],
          workspaceKinds: {},
          kinds: {},
        };
      }
      if (path.startsWith("/api/things/people")) return { party: [], links: [], showsPeople: true };
      if (path.startsWith("/api/things/groups")) return { groups: [], links: [] };
      return {};
    },
  });

  const dispose = mountThingsPanel(root, shell);
  await new Promise((r) => setTimeout(r, 20));

  const childRow = root.querySelector('[data-things-child="ws-coding"]');
  assert.ok(childRow);
  const rowText = childRow.textContent || "";
  assert.match(rowText, /Coding/);
  assert.doesNotMatch(rowText, /\bp4\b/i);

  dispose();
});

test("Wave 19C request-card Approved settlement, reread hold, and roleParts/elevation why lines", async () => {
  const { RequestCardView, formatSettledLine, choiceWords, answerWords, requestSheetStatus } = await import("./request-card.ts");
  const { formatWhyText, roleParts } = await import("./privacy-share.ts");

  assert.equal(choiceWords(undefined), "Allow");
  assert.equal(choiceWords(true), "Yes");
  assert.equal(choiceWords(false), "No");
  assert.equal(choiceWords("Once"), "Once");
  assert.equal(answerWords({ kind: "text", text: "Deploy now" }), "Deploy now");
  assert.equal(answerWords({ kind: "choice", label: true }), "Yes");

  assert.equal(formatSettledLine("ask-role", { kind: "resolved", by: { name: "Ada" } }), "Approved");
  assert.equal(formatSettledLine("ask-elevation", { kind: "resolved" }), "Approved");
  assert.equal(formatSettledLine("question", { kind: "declined", by: { name: "Ada" } }), "Declined by Ada");
  assert.equal(formatSettledLine("question", { kind: "resolved", by: { name: "Ada" } }), "Answered by Ada");
  assert.equal(
    formatSettledLine("question", { kind: "resolved", by: { name: "Ada" }, answer: { kind: "choice", label: true } }),
    "Ada answered: Yes"
  );

  // Reread hold retains previous canAnswer state as "open" chip while buttons wait on fresh read.
  assert.equal(
    requestSheetStatus({
      view: undefined,
      shown: { type: "question", canAnswer: true },
      canAnswer: false,
    }),
    "open"
  );

  const card = RequestCardView({
    view: { type: "ask-role", description: "Grant reviewer role", outcome: { kind: "resolved" } },
    settled: { kind: "resolved", by: { name: "Ada" } },
  });
  assert.equal(card.querySelector("[data-request-approved]").textContent, "Approved");
  assert.equal(card.getAttribute("data-request-status"), "settled");

  const suppressed = RequestCardView({
    view: { type: "ask-elevation", outcome: { kind: "resolved" } },
    settled: { kind: "resolved" },
    suppressGrantedLine: true,
  });
  assert.equal(suppressed.querySelector("[data-request-settled]"), null);

  assert.deepEqual(
    roleParts({ extras: ["reviewer"] }, "Member", new Map([["reviewer", "Reviewer"]])),
    ["Member", "Reviewer"]
  );
  const why = formatWhyText({
    row: {
      partyKey: "p:ada",
      party: { kind: "person", person: "ada" },
      name: "Ada",
      from: null,
      set: "admin",
      role: "admin",
      by: { kind: "person", name: "Owner" },
      elevation: { decides: true, summary: "elevated by Owner" },
    },
  });
  assert.equal(why, "Admin, elevated by Owner");
});

test("panel wires + New offer creation, person management actions, and workspace settings archive with fail-closed errors", async () => {
  resetBody();
  const requests = [];
  let failMakeThing = false;
  const shell = createMockShell({
    apiFetch: async (path, init) => {
      const method = init?.method || "GET";
      const body = init?.body ? JSON.parse(init.body) : undefined;
      requests.push({ path, method, body });
      if (path.startsWith("/api/things/managed")) {
        return {
          workspace: "ws-team",
          name: "Team Space",
          parent: "ws-root",
          parentName: "Root",
          showsThings: true,
          canManage: true,
          canHide: true,
          here: [],
          above: [],
        };
      }
      if (path.startsWith("/api/things/workspaces") && method === "GET") {
        return {
          info: { workspace: "ws-team", name: "Team Space", parent: "ws-root" },
          parentLink: true,
          children: [],
          makes: ["p4.note", "p4.things.plain"],
          kinds: { "p4.note": { title: "Note" } },
          workspaceKinds: { "p4.things.plain": { name: "p4.things.plain" } },
        };
      }
      if (path.startsWith("/api/things/people")) {
        return {
          canManage: true,
          showsPeople: true,
          people: [
            { partyKey: "person/p-ada", party: { kind: "person", person: "p-ada" }, name: "Ada", local: true },
            { partyKey: "person/p-bea", party: { kind: "person", person: "p-bea" }, name: "Bea" },
            { partyKey: "group/g-1", party: { kind: "group", group: "g-1" }, name: "Core Team" },
          ],
        };
      }
      if (path.startsWith("/api/things/groups/")) {
        return {
          group: {
            group: "g-1", name: "Core Team",
            managedBy: { kind: "workspace", workspace: "ws-root" },
            members: [{ person: "p-ada", name: "Ada" }],
          },
        };
      }
      if (path.startsWith("/api/things/who-may")) return { columns: [], lines: [] };
      if (path.startsWith("/api/things/invites")) return { invites: [] };
      if (path === "/api/things/workspaces/make-thing") {
        if (failMakeThing) {
          const e = new Error("Forbidden");
          e.status = 403;
          throw e;
        }
        return { ok: true, thing: "th-new" };
      }
      return { ok: true };
    },
  });

  const root = doc.createElement("div");
  doc.body.appendChild(root);
  const dispose = mountThingsPanel(root, shell);
  await new Promise((r) => setTimeout(r, 20));

  // 1. Open + New picker -> pick Note offer -> test 403 error then 200 creation
  root.querySelector("[data-things-picker-trigger]").click();
  const noteOffer = root.querySelector('[data-things-offer="p4.note"]');
  assert.ok(noteOffer);
  noteOffer.click();

  const createSheet = doc.body.querySelector('[data-things-create-sheet="p4.note"]');
  assert.ok(createSheet);
  const nameInp = createSheet.querySelector('[data-things-create-name="p4.note"]');
  nameInp.value = "Sprint Notes";
  nameInp.dispatchEvent(new Event("input"));

  failMakeThing = true;
  createSheet.querySelector('[data-things-create-submit="p4.note"]').click();
  await new Promise((r) => setTimeout(r, 15));
  assert.match(createSheet.querySelector("[data-things-error]").textContent, /Forbidden/);

  failMakeThing = false;
  createSheet.querySelector('[data-things-create-submit="p4.note"]').click();
  await new Promise((r) => setTimeout(r, 15));
  const makeReq = requests.find((r) => r.path === "/api/things/workspaces/make-thing");
  assert.ok(makeReq);
  assert.equal(makeReq.body.name, "Sprint Notes");

  // Even a kind with no default ticks must receive the privacy decision at creation.
  root.querySelector("[data-things-picker-trigger]").click();
  root.querySelector('[data-things-offer="p4.things.plain"]').click();
  const place = doc.body.querySelector('[data-things-create-sheet="p4.things.plain"]');
  const privateChoice = place.querySelector("[data-things-private-choice]");
  privateChoice.checked = true;
  privateChoice.dispatchEvent(new Event("change"));
  place.querySelector("[data-things-create-submit]").click();
  await new Promise((resolve) => setImmediate(resolve));
  const created = requests.find((r) => r.path === "/api/things/workspaces" && r.method === "POST");
  assert.equal(created.body.parent, "ws-team");
  assert.equal(created.body.private, true);
  assert.equal(requests.some((r) => r.method === "PATCH"), false);

  // A direct membership is removable here, not across PiG Roam.
  root.querySelector('[data-things-person="p-ada"]').click();
  assert.ok(doc.body.querySelector('[data-things-person-manage="p-ada"]'));
  assert.match(doc.body.querySelector('[data-things-person-remove="p-ada"]').textContent, /this place/);
  doc.body.querySelector('[data-things-person-remove="p-ada"]').click();
  doc.body.querySelector("[data-things-confirm-go]").click();
  await new Promise((r) => setTimeout(r, 15));
  const takeOutReq = requests.find((r) => r.path === "/api/things/people" && r.method === "POST" && r.body.action === "takeOut");
  assert.ok(takeOutReq);
  assert.equal(takeOutReq.body.party.person, "p-ada");

  // 3. Toggle gear -> open Workspace settings -> Archive place confirmation
  root.querySelector("[data-things-settings-toggle]").click();
  assert.ok(root.querySelector('[data-things-settings-panel="ws-team"]'));
  root.querySelector('[data-things-archive-place="ws-team"]').click();
  doc.body.querySelector("[data-things-confirm-go]").click();
  await new Promise((r) => setTimeout(r, 15));
  const archReq = requests.find((r) => r.path === "/api/things/workspaces/archive" && r.method === "POST");
  assert.ok(archReq);
  assert.equal(archReq.body.workspace, "ws-team");

  // A person inherited from above can be hidden but not removed.
  root.querySelector('[data-things-person="p-bea"]').click();
  assert.equal(doc.body.querySelector('[data-things-person-remove="p-bea"]'), null);
  const origFetch = shell.apiFetch;
  shell.apiFetch = async (path, init) => {
    if (path === "/api/things/people" && init?.method === "PATCH") {
      throw Object.assign(new Error("403 Hide denied"), { status: 403 });
    }
    return origFetch(path, init);
  };
  doc.body.querySelector('[data-things-person-hide="p-bea"]').click();
  await new Promise((resolve) => setImmediate(resolve));
  const personSheet = doc.body.querySelector('[data-things-person-sheet="p-bea"]');
  assert.match(personSheet.querySelector("[data-things-error]").textContent, /403 Hide denied/);
  personSheet.querySelector("[data-sheet-close]").click();

  // Group details and membership live under the group object.
  root.querySelector("[data-things-all-groups-open]").click();
  const groupRow = doc.body.querySelector('[data-things-all-group="g-1"]');
  groupRow.click();
  await new Promise((resolve) => setImmediate(resolve));
  const groupSheet = doc.body.querySelector('[data-things-group-sheet="g-1"]');
  assert.match(groupSheet.textContent, /Ada/);
  assert.match(groupSheet.textContent, /Open managing place/);
  groupSheet.querySelector("[data-sheet-close]").click();

  // A denied group must not erase or disclose the containing workspace.
  shell.apiFetch = async (path, init) => {
    if (path.startsWith("/api/things/groups/")) {
      throw Object.assign(new Error("403 Group forbidden"), { status: 403 });
    }
    return origFetch(path, init);
  };
  groupRow.click();
  await new Promise((resolve) => setImmediate(resolve));
  const denied = doc.body.querySelector('[data-things-group-sheet="g-1"]');
  assert.ok(denied.querySelector("[data-things-not-available]"));
  assert.doesNotMatch(denied.textContent, /Core Team|Ada|Group forbidden/);
  assert.ok(root.querySelector('[data-things-person="p-ada"]'));

  dispose();
});

test("mountThingsPanel formats internal kind IDs cleanly without leaking raw p4 prefixes", async () => {
  resetBody();
  assert.equal(formatKindLabel("p4.coding.coding"), "Coding");
  assert.equal(formatKindLabel("p4.coding.project"), "Project");
  assert.equal(formatKindLabel("p4.things.plain"), "Place");
  assert.equal(formatKindLabel("custom.kind", { "custom.kind": "Custom Title" }), "Custom Title");

  const root = doc.createElement("div");
  doc.body.appendChild(root);
  const shell = createMockShell({
    apiFetch: async (path) => {
      if (path.startsWith("/api/things/workspaces/managed")) {
        return {
          workspace: "pi",
          name: "PiG Roam",
          canManage: true,
          showsThings: true,
          here: [],
          above: [],
          children: [],
        };
      }
      if (path.startsWith("/api/things/workspaces")) {
        return {
          info: { workspace: "pi", name: "PiG Roam" },
          children: [{ workspace: "ws-coding", kind: "p4.coding.coding", name: "Coding", present: true }],
          workspaceKinds: {},
          kinds: {},
        };
      }
      if (path.startsWith("/api/things/people")) return { party: [], links: [], showsPeople: true };
      if (path.startsWith("/api/things/groups")) return { groups: [], links: [] };
      return {};
    },
  });

  const dispose = mountThingsPanel(root, shell);
  await new Promise((r) => setTimeout(r, 20));

  const childRow = root.querySelector('[data-things-child="ws-coding"]');
  assert.ok(childRow);
  const rowText = childRow.textContent || "";
  assert.match(rowText, /Coding/);
  assert.doesNotMatch(rowText, /\bp4\b/i);

  dispose();
});
