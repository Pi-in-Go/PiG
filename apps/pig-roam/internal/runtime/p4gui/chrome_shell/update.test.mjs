import { afterEach, expect, test } from "bun:test";
import { createMockShell, createTestDOM } from "../dom_test_helper.mjs";
import { mountUpdate, updateButton } from "./update.ts";

const original = Object.getOwnPropertyDescriptor(globalThis, "document");
let stop;
afterEach(() => {
  stop?.();
  stop = undefined;
  if (original) Object.defineProperty(globalThis, "document", original);
  else delete globalThis.document;
});

const settled = () => new Promise((done) => setTimeout(done, 5));

function start(answers, state = {}) {
  const doc = createTestDOM();
  const element = doc.createElement;
  doc.createElementNS = (_, tag) => element.call(doc, tag);
  const asked = [];
  const shell = Object.assign(createMockShell(), {
    getState: () => state,
    async apiFetch(path, opts) {
      asked.push(`${opts?.method ?? "GET"} ${path}`);
      if (opts?.method) return {};
      const next = answers.length > 1 ? answers.shift() : answers[0];
      if (next instanceof Error) throw next;
      return next;
    },
  });
  return { asked, doc, shell };
}

test("the button shows only to an owner with a version to go to or to start", async () => {
  for (const [answer, state, hidden] of [
    [{ current: "0.2.0" }, {}, true],
    [{ current: "0.2.0", newer: "0.3.0" }, {}, false],
    [{ current: "0.2.0", installed: "0.3.0" }, {}, false],
    [{ current: "0.2.0", newer: "0.3.0" }, { isOwner: false }, true],
    [new Error("offline"), {}, true],
  ]) {
    const { asked, shell } = start([answer], state);
    const { node, stop: end } = updateButton(shell, () => {});
    await settled();
    end();
    expect(node.hidden).toBe(hidden);
    expect(asked.length).toBe(state.isOwner === false ? 0 : 1);
  }
});

test("a person updates, sees it run, and restarts", async () => {
  const { asked, doc, shell } = start([
    { current: "0.2.0", newer: "0.3.0", page: "https://example.test/notes" },
    { current: "0.2.0", newer: "0.3.0", running: true },
    { current: "0.2.0", installed: "0.3.0", restarts: true },
  ]);
  const host = doc.body;
  stop = mountUpdate(host, shell);
  await settled();
  expect(host.textContent).toContain("Version 0.3.0 is out. You have 0.2.0.");
  expect(host.querySelector("a").getAttribute("href")).toBe("https://example.test/notes");
  host.querySelector('[data-roam-action="update-install"]').click();
  await settled();
  expect(host.textContent).toContain("Downloading and checking version 0.3.0");
  expect(host.querySelector("button")).toBeNull();
  await new Promise((done) => setTimeout(done, 1050));
  expect(host.textContent).toContain("Version 0.3.0 is installed.");
  host.querySelector('[data-roam-action="update-restart"]').click();
  await settled();
  expect(host.textContent).toBe("Starting again…");
  expect(asked.filter((line) => line.startsWith("POST"))).toEqual(["POST /api/update", "POST /api/update/restart"]);
});

test("the page says why it cannot update, what went wrong, and how a server starts again", async () => {
  for (const [answer, said, action] of [
    [{ current: "1", newer: "2", refused: "move it first" }, "move it first.", undefined],
    [{ current: "1", newer: "2", failed: "checksum mismatch" }, "nothing changed: checksum mismatch", "update-install"],
    [{ current: "1", installed: "2" }, "pig-roam restart", undefined],
    [{ current: "1" }, "Version 1 is the newest.", undefined],
    [new Error("not reachable"), "not reachable", undefined],
  ]) {
    const { doc, shell } = start([answer]);
    const end = mountUpdate(doc.body, shell);
    await settled();
    end();
    expect(doc.body.textContent).toContain(said);
    expect(doc.body.querySelector("button")?.getAttribute("data-roam-action")).toBe(action);
  }
});
