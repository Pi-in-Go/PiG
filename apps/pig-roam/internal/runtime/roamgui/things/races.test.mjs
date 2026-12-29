// SPDX-License-Identifier: MIT
// The Things panel while answers come late, a reload lands during an edit and another place is opened; then every order
// of edits, presses, answers and places up to a bound, over the shipped panel.

import { beforeEach, describe, expect, test } from "bun:test";
import { createRequestLog, explore, instrumentDom, settle } from "../coding/test_support.mjs";
import { createTestDOM } from "../dom_test_helper.mjs";
import { mountThingsPanel } from "./panel.ts";
import { openRowSheet } from "./row-sheet.ts";
import { openThingRowSheet } from "./sheets-and-links.ts";

/** The QR code is drawn as SVG. */
function withSvg(doc) {
  doc.createElementNS = (_ns, tag) => doc.createElement(tag);
}

/** Browsers blur a focused control as it leaves the page; the mock DOM doesn't. */
function blurOnRemoval(doc) {
  const proto = Object.getPrototypeOf(doc.body);
  proto.getAttributeNames ??= function () {
    return [...this._attrs.keys()];
  };
  if (!proto.blursOnRemoval) {
    proto.blursOnRemoval = true;
    const { removeChild, replaceChildren } = proto;
    const leave = (node) => {
      const active = document.activeElement;
      if (!active || active === document.body || !node.contains?.(active)) return;
      document.activeElement = document.body;
      active.dispatchEvent(new Event("blur"));
    };
    proto.removeChild = function (node) {
      leave(node);
      return node.parentNode === this ? removeChild.call(this, node) : node;
    };
    proto.replaceChildren = function (...nodes) {
      for (const child of [...this.childNodes]) if (!nodes.includes(child)) leave(child);
      return replaceChildren.call(this, ...nodes);
    };
    proto.remove = function () {
      this.parentNode?.removeChild(this);
    };
  }
}

/** A server of two places, the second under the first; a load is one request, answered with what was true when asked. */
function thingsServer() {
  const log = createRequestLog();
  const world = {
    log,
    names: { root: "Root", team: "Team" },
    things: { root: ["t1"], team: ["t2"] },
    ticks: { root: "none", team: "none" },
    showsThings: { root: true, team: true },
    writes: [],
  };
  const read = (at) => ({
    name: world.names[at],
    things: [...world.things[at]],
    tick: world.ticks[at],
    shows: world.showsThings[at],
    child: world.names.team,
  });
  let current;
  const shell = {
    pluginAssetUrl: () => "/x.css",
    async apiFetch(path, opts) {
      const url = new URL(path, "http://pig");
      const name = url.pathname.replace("/api/things/", "");
      if (opts?.method && opts.method !== "GET") {
        const body = opts.body ? JSON.parse(opts.body) : {};
        world.writes.push({ name, body });
        return log.ask({ name, method: opts.method, body });
      }
      const at = url.searchParams.get("workspace") || "root";
      if (name === "workspaces") {
        const seen = await log.ask({ name: "load", at, method: "GET", seen: read(at), signal: opts?.signal });
        current = { at, seen };
        return {
          info: { workspace: at, name: seen.name, parent: at === "team" ? "root" : "", present: true },
          children: at === "root" ? [{ workspace: "team", kind: "p4.coding.project", name: seen.child, present: true, link: true }] : [],
          parentRename: true,
          parentLink: true,
          link: true,
          rename: true,
          makes: ["p4.things.plain"],
          kinds: {},
          workspaceKinds: {},
        };
      }
      const { seen } = current;
      if (name === "managed") {
        return {
          workspace: at,
          name: seen.name,
          parent: at === "team" ? "root" : null,
          here: seen.things.map((id) => ({ id, name: `Thing ${id}`, kind: "p4.coding.coding", onlyHere: true, letIn: true, hidden: false })),
          above: [],
          showsThings: seen.shows,
          canHide: true,
        };
      }
      if (name === "who-may") {
        return {
          canManage: true,
          lines: [{ partyKey: "g", party: { kind: "group", group: "g" }, name: "Crew", cells: [{ tick: "edit", local: seen.tick, effective: false }] }],
        };
      }
      if (name === "people") {
        return { workspace: at, canManage: true, showsPeople: true, people: [{ partyKey: "g", party: { kind: "group", group: "g" }, name: "Crew" }] };
      }
      if (name === "invites") return { invites: [] };
      if (name.startsWith("groups/")) return log.ask({ name, method: "GET", signal: opts?.signal });
      throw new Error(`unexpected ${path}`);
    },
  };
  return { world, shell, log };
}

const answerLoad = async (log) => {
  const load = log.pending.filter((p) => p.name === "load").at(-1);
  load.resolve(load.seen);
  await settle(20);
};
const key = (node, k) => {
  const ev = new Event("keydown", { cancelable: true });
  ev.key = k;
  node.dispatchEvent(ev);
};

let doc;
let host;
beforeEach(() => {
  doc = createTestDOM();
  instrumentDom(doc);
  blurOnRemoval(doc);
  withSvg(doc);
  host = document.createElement("div");
  document.body.appendChild(host);
});
const one = (selector) => document.body.querySelector(selector);

describe("the Things panel", () => {
  const start = async () => {
    const server = thingsServer();
    const dispose = mountThingsPanel(host, server.shell);
    await answerLoad(server.log);
    return { ...server, dispose };
  };
  const toTeam = async (server) => {
    one('[data-things-child="team"]').click();
    await answerLoad(server.log);
  };

  test("a title being typed stays, and isn't saved half-typed, when a reload answers", async () => {
    const server = await start();
    await toTeam(server);
    one("[data-things-settings-toggle]").click();
    one("[data-things-toggle-inherit]").click();
    one("[data-things-rename-open]").click();
    const input = one("[data-things-rename]");
    input.value = "Half a na";
    server.log.pending.find((p) => p.name === "managed").resolve({ ok: true });
    await settle();
    server.world.names.team = "Changed elsewhere";
    await answerLoad(server.log);
    expect(server.world.writes.filter((w) => w.name === "workspaces")).toEqual([]);
    expect(one("[data-things-rename]") === input).toBe(true);
    expect(document.activeElement === input).toBe(true);
    key(input, "Escape");
    expect(one("[data-things-rename]")).toBeNull();
    expect(host.textContent).toContain("Team");
    server.dispose();
  });

  test("New takes the keyboard and Escape returns to its trigger without closing Things", async () => {
    const server = await start();
    const trigger = one("[data-things-picker-trigger]");
    trigger.focus();
    trigger.click();
    const picker = one("[data-things-new-picker]");
    expect(picker.contains(document.activeElement)).toBe(true);
    key(document.activeElement, "Escape");
    expect(one("[data-things-new-picker]")).toBeNull();
    expect(document.activeElement === trigger).toBe(true);
    server.dispose();
  });
  test("an open + New stays open when a reload answers", async () => {
    const server = await start();
    one("[data-things-settings-toggle]").click();
    one("[data-things-toggle-inherit]").click();
    one("[data-things-picker-trigger]").click();
    const offer = one("[data-things-offer]");
    server.log.pending[0].resolve({ ok: true });
    await settle();
    await answerLoad(server.log);
    expect(one("[data-things-offer]") === offer).toBe(true);
    one("[data-things-picker-trigger]").click();
    expect(host.textContent).toContain("Hide inherited things here");
    server.dispose();
  });

  test("a reload keeps the focus on the row it is on", async () => {
    const server = await start();
    one("[data-things-settings-toggle]").click();
    const act = one("[data-things-toggle-inherit]");
    act.focus();
    act.click();
    server.world.showsThings.root = false;
    server.log.pending[0].resolve({ ok: true });
    await settle();
    await answerLoad(server.log);
    expect(host.textContent).toContain("Show inherited things here");
    expect(document.activeElement?.getAttribute("data-things-toggle-inherit")).toBe("");
    server.dispose();
  });

  test("a switch or a permission pressed twice is sent once", async () => {
    const server = await start();
    one("[data-things-settings-toggle]").click();
    const inherit = one("[data-things-toggle-inherit]");
    inherit.click();
    inherit.click();
    one('[data-things-share-row="g"]').click();
    const tick = one('[data-things-tick-row="edit"]');
    tick.click();
    tick.click();
    expect(server.world.writes.map((w) => w.name)).toEqual(["managed", "who-may"]);
    server.dispose();
  });

  test("a change that ends after another place was opened neither reloads that place nor writes its error there", async () => {
    const server = await start();
    one("[data-things-settings-toggle]").click();
    one("[data-things-toggle-inherit]").click();
    await toTeam(server);
    server.log.pending[0].reject(new Error("refused at root"));
    await settle();
    expect(host.textContent).not.toContain("refused at root");
    expect(server.log.pending).toEqual([]);
    server.dispose();
  });

  test("the settings open while the place is being read again", async () => {
    const server = await start();
    one('[data-things-share-row="g"]').click();
    one('[data-things-tick-row="edit"]').click();
    server.log.pending[0].resolve({ ok: true });
    await settle();
    expect(server.log.pending.map((p) => p.name)).toEqual(["load"]);
    one("[data-things-settings-toggle]").click();
    expect(one("[data-things-toggle-inherit]")).not.toBeNull();
    await answerLoad(server.log);
    expect(one("[data-things-toggle-inherit]")).not.toBeNull();
    server.dispose();
  });

  test("an invite link just made stays on the page when the reload after it fails", async () => {
    const server = await start();
    one("[data-things-invite-new]").click();
    one("[data-things-invite-submit]").click();
    server.log.pending[0].resolve({ url: "/_p4/sign-in/invite/#inv.secret", note: "" });
    await settle();
    server.log.pending[0].reject(new Error("offline"));
    await settle();
    expect(one("[data-things-invite-url]")?.textContent).toContain("#inv.secret");
    server.dispose();
  });

  test("a group pressed twice opens one sheet", async () => {
    const server = await start();
    one("[data-things-all-groups-open]").click();
    const row = one('[data-things-all-group="g"]');
    row.click();
    row.click();
    for (const ask of [...server.log.pending]) ask.resolve({ group: { name: "Crew", members: [], managedBy: { kind: "people" } } });
    await settle();
    expect(document.body.querySelectorAll('[data-things-group-sheet="g"]').length).toBe(1);
    server.dispose();
  });

  test("a thing's sheet names its kind, not the kind's id", async () => {
    const server = await start();
    one('[data-things-row="t1"]').click();
    const text = one('[data-things-thing-sheet="t1"]').textContent;
    expect(text).toContain("Coding · lives in Root");
    expect(text).not.toContain("p4.coding");
    server.dispose();
  });
});

describe("the sheets", () => {
  const sheet = (props) =>
    openRowSheet({ title: "Old", onClose() {}, body: ({ rename }) => {
      const b = document.createElement("button");
      b.setAttribute("data-start", "");
      b.addEventListener("click", rename);
      return b;
    }, ...props });

  test("Escape gives up a rename without saving it", () => {
    for (const rename of ["allowed", "only"]) {
      const saved = [];
      const handle = sheet({ rename, onRename: (n) => { saved.push(n); } });
      if (rename === "allowed") {
        one("[data-start]").focus();
        one("[data-start]").click();
      }
      const input = one("[data-things-row-rename]");
      input.focus();
      input.value = "New";
      key(input, "Escape");
      expect(saved).toEqual([]);
      expect(one("[data-things-row-rename]")).toBeNull();
      if (rename === "allowed") expect(document.activeElement === one("[data-start]")).toBe(true);
      handle.close();
    }
  });

  test("a sheet takes the focus, so Escape closes it, and gives it back", () => {
    const opener = document.createElement("button");
    host.appendChild(opener);
    opener.focus();
    const handle = sheet({});
    expect(handle.element.contains(document.activeElement)).toBe(true);
    key(document.activeElement, "Escape");
    expect(one("[data-things-row-sheet]")).toBeNull();
    expect(document.activeElement === opener).toBe(true);
  });

  test("an inherited thing is disabled once, however often it is pressed", async () => {
    let calls = 0;
    openThingRowSheet({
      row: { thing: "t", kind: "k", name: "T", from: "above", hidden: false, letIn: true, onlyHere: false },
      from: "Root",
      canHide: true,
      onHide: () => { calls += 1; return new Promise(() => {}); },
      onClose() {},
    });
    const act = one('[data-things-row-hide="t"]');
    act.click();
    act.click();
    expect(calls).toBe(1);
  });
});

describe("the Things panel, every order", () => {
  test("the page is the place chosen, an edit survives every answer, and each change is sent once to its place", async () => {
    const make = async () => {
      const fresh = createTestDOM();
      instrumentDom(fresh);
      blurOnRemoval(fresh);
      const page = document.createElement("div");
      document.body.appendChild(page);
      const server = thingsServer();
      const world = { ...server, page, at: "root", shown: "team", settings: false, typed: null, asked: 0, elsewhere: 0 };
      world.dispose = mountThingsPanel(page, server.shell);
      await answerLoad(server.log);
      page.querySelector('[data-things-child="team"]').click();
      world.at = "team";
      await answerLoad(server.log);
      return world;
    };
    const q = (world, s) => document.body.querySelector(s);
    const press = (world, control) => {
      const before = world.world.writes.length;
      control.click();
      control.dispatchEvent(new Event("click"));
      if (world.world.writes.length > before) world.asked += 1;
    };
    const go = (world, at) => {
      world.at = at;
      world.settings = false;
    };
    const depth = 6;
    const result = await explore({
      make,
      depth,
      actions(world) {
        const names = [];
        const loaded = Boolean(q(world, "[data-things-settings-toggle]"));
        if (loaded) names.push("settings");
        if (q(world, "[data-things-rename-open]")) names.push("edit");
        if (q(world, "[data-things-rename]") && !q(world, "[data-things-rename]").disabled) names.push("type", "enter", "escape");
        if (q(world, "[data-things-toggle-inherit]")) names.push("inherit");
        if (q(world, '[data-things-share-row="g"]')) names.push("tick");
        if (q(world, '[data-things-child="team"]')) names.push("down");
        if (q(world, "[data-things-settings-up]")) names.push("up");
        if (world.elsewhere < 1) names.push("elsewhere");
        world.log.pending.forEach((p, i) => {
          names.push(`answer ${i}`);
          if (p.method !== "GET") names.push(`refuse ${i}`);
        });
        return names;
      },
      async apply(world, name) {
        const [kind, i] = name.split(" ");
        const { world: server, log } = world;
        // A press anywhere else takes the focus from the title first, which saves it (or gives up one left as it was).
        const field = q(world, "[data-things-rename]");
        if (field && !field.disabled && ["settings", "inherit", "tick", "down", "up"].includes(kind)) {
          const before = server.writes.length;
          field.dispatchEvent(new Event("blur"));
          await settle(2);
          if (server.writes.length > before) world.asked += 1;
          else world.typed = null;
        }
        if (kind === "settings") {
          q(world, "[data-things-settings-toggle]").click();
          if (world.shown === world.at) world.settings = !world.settings;
        } else if (kind === "edit") {
          q(world, "[data-things-rename-open]").click();
          world.typed = q(world, "[data-things-rename]").value;
        } else if (kind === "type") {
          q(world, "[data-things-rename]").value = "Typed";
          world.typed = "Typed";
        } else if (kind === "enter") {
          const before = server.writes.length;
          key(q(world, "[data-things-rename]"), "Enter");
          key(q(world, "[data-things-rename]") ?? world.page, "Enter");
          await settle(2);
          if (server.writes.length > before) world.asked += 1;
          else world.typed = null;
        } else if (kind === "escape") {
          key(q(world, "[data-things-rename]"), "Escape");
          world.typed = null;
        } else if (kind === "inherit") press(world, q(world, "[data-things-toggle-inherit]"));
        else if (kind === "tick") {
          q(world, '[data-things-share-row="g"]').click();
          press(world, q(world, '[data-things-tick-row="edit"]'));
        } else if (kind === "down") {
          q(world, '[data-things-child="team"]').click();
          go(world, "team");
        } else if (kind === "up") {
          q(world, "[data-things-settings-up]").click();
          go(world, "root");
        } else if (kind === "elsewhere") {
          world.elsewhere += 1;
          server.names.team = "Elsewhere";
        } else {
          const ask = log.pending[Number(i)];
          if (kind === "refuse") ask.reject(new Error("refused"));
          else if (ask.name === "load") {
            // The place chosen replaces the one before it, with any edit left open there.
            if (!ask.signal?.aborted && world.shown !== world.at) {
              world.shown = world.at;
              world.typed = null;
            }
            ask.resolve(ask.seen);
          }
          else {
            const at = ask.body.workspace;
            if (ask.name === "workspaces") {
              server.names[at] = ask.body.name;
              if (world.shown === at) world.typed = null;
            }
            if (ask.name === "managed") server.showsThings[at] = ask.body.showsThings;
            if (ask.name === "who-may") server.ticks[at] = ask.body.value;
            ask.resolve({ ok: true });
          }
        }
        await settle(20);
      },
      key: (world) =>
        JSON.stringify([
          world.at, world.shown, world.settings, world.typed, world.elsewhere, world.world.names, world.world.ticks, world.world.showsThings,
          document.body.textContent, q(world, "[data-things-rename]")?.value, q(world, "[data-things-rename]")?.disabled,
          world.log.pending.map((p) => [p.name, p.at, p.body, p.seen, p.signal?.aborted]),
        ]),
      check(world) {
        const { world: server, log, at } = world;
        if (server.writes.length !== world.asked) throw new Error(`${server.writes.length} changes sent for ${world.asked} asked`);
        const wrong = log.pending.find((p) => p.name === "load" && !p.signal?.aborted && p.at !== at);
        if (wrong) throw new Error(`reads ${wrong.at} while at ${at}`);
        const input = q(world, "[data-things-rename]");
        if (world.typed !== null && input?.value !== world.typed) throw new Error(`the title typed (${world.typed}) is ${input ? input.value : "gone"}`);
        if (world.typed === null && input) throw new Error("an edit given up or saved is still open");
        // With nothing out and no edit open, the page is what the server has.
        if (log.pending.filter((p) => !p.signal?.aborted).length > 0 || input) return;
        // A change made elsewhere shows at the next read, not before.
        const text = world.page.textContent;
        const shown = q(world, "[data-things-name]")?.textContent;
        if (!world.elsewhere && shown !== server.names[at]) throw new Error(`shows ${shown} for ${server.names[at]}`);
        if (at === "team" ? !q(world, '[data-things-row="t2"]') : !q(world, '[data-things-row="t1"]')) throw new Error(`not the rows of ${at}`);
        const act = q(world, "[data-things-toggle-inherit]");
        if (Boolean(act) !== world.settings) throw new Error(`settings ${world.settings}, shown ${Boolean(act)}`);
        if (act && text.includes("Hide inherited things here") !== server.showsThings[at]) throw new Error("the switch and the server differ");
      },
    });
    console.log(`Things panel: ${result.states} states, ${result.transitions} transitions, depth ${depth}`);
    expect(result.states).toBeGreaterThan(1000);
  }, 60_000);
});
