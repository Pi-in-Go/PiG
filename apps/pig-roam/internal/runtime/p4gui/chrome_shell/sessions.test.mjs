import { expect, test } from "bun:test";
import { createTestDOM, createMockShell } from "../dom_test_helper.mjs";
import { mountSessions } from "./sessions.ts";

test("a harness session with the same ID as a saved conversation opens the selected source", async () => {
  createTestDOM();
  const host = document.createElement("div");
  const opened = [];
  const shell = createMockShell({
    state: {
      durableConversations: [{ id: "a", title: "Saved" }, { id: "b", title: "Older", archived: true }],
      sessions: [{ id: "a", title: "Local", harness: "pig", cwd: "/work" }],
      activeDurableId: "a", activeSessionId: "a",
    },
    async selectSession(session) { opened.push(session.cwd); },
    async selectDurableConversation(conversation) { opened.push(conversation.title); },
  });
  const dispose = mountSessions(host, shell);
  const current = host.querySelectorAll('[aria-current="page"]');
  expect(current).toHaveLength(1);
  expect(current[0].querySelector("span").textContent).toBe("Saved");
  expect(host.textContent).not.toContain("Older");
  current[0].click();
  await Promise.resolve();
  const search = host.querySelector("input");
  search.value = "WORK";
  search.dispatchEvent({ type: "input" });
  host.querySelector('[data-roam-action="resume-session"]').click();
  expect(opened).toEqual(["Saved", "/work"]);
  dispose();
});

test("saved conversations with identical names and folders show distinct activity in milliseconds", () => {
  createTestDOM();
  const host = document.createElement("div");
  const common = { title: "Plan", cwd: "/work", createdAt: 1700000000000 };
  const updatedAt = 1700086400000;
  const dispose = mountSessions(host, createMockShell({
    state: {
      sessions: [],
      durableConversations: [{ ...common, id: "a", updatedAt }, { ...common, id: "b", updatedAt: 0 }],
    },
  }));
  const rows = host.querySelectorAll("small");
  expect(rows[0].textContent).toContain(new Date(updatedAt).toLocaleString());
  expect(rows[1].textContent).toContain(new Date(common.createdAt).toLocaleString());
  dispose();
});

test("a refused session creation leaves the drawer usable without duplicating a pending request", async () => {
  createTestDOM();
  const host = document.createElement("div");
  let requests = 0;
  const shell = createMockShell({
    state: { sessions: [], durableConversations: [] },
    async createDurableConversation() { requests++; throw new Error("Access denied"); },
  });
  const dispose = mountSessions(host, shell);
  const create = host.querySelector('[data-roam-action="new-session"]');
  create.click();
  create.click();
  await Promise.resolve();
  await Promise.resolve();
  expect(requests).toBe(1);
  expect(host.querySelector('[role="status"]').textContent).toContain("Access denied");
  expect(create.disabled).toBe(false);
  create.click();
  expect(requests).toBe(2);
  dispose();
});

test("sessions that change while one is opening are listed once it is open or refused", async () => {
  createTestDOM();
  const host = document.createElement("div");
  let notify;
  let refuse;
  const session = (id) => ({ id, title: id, harness: "pi" });
  const shell = createMockShell({
    state: { sessions: [session("one")], durableConversations: [] },
    subscribe: (fn) => { notify = fn; return () => {}; },
    selectSession: () => new Promise((_, no) => { refuse = no; }),
  });
  const dispose = mountSessions(host, shell);
  host.querySelector('[data-roam-action="resume-session"]').click();
  notify({ ...shell.getState(), sessions: [session("one"), session("two")] });
  refuse(new Error("Harness is not installed"));
  for (let i = 0; i < 5; i++) await Promise.resolve();
  expect(host.textContent).toContain("two");
  const notice = host.querySelector('[role="status"]');
  expect([notice.textContent, notice.hidden]).toEqual(["Harness is not installed", false]);
  dispose();
});
