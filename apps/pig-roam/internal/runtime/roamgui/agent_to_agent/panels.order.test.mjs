// SPDX-License-Identifier: MIT
import { describe, expect, test } from "bun:test";
import { createTestDOM } from "../dom_test_helper.mjs";
import { createInboxPanel } from "./inbox_panel.ts";
import { createMessagesPanel } from "./messages_panel.ts";

const settle = async () => { for (let i = 0; i < 12; i++) await Promise.resolve(); };
const session = (id) => ({ id, name: id, active: true, private: false, inbox: "open", inboxSet: true, canStart: true });
const message = (id, extra = {}) => ({
  id, exchangeId: `ex_${id}`, from: "a", to: "b", as: "message", mode: "followUp", body: `body ${id}`,
  status: "sent", createdAt: "t", updatedAt: "t", ...extra,
});
const listed = (messages = [], sessions = [], inboxes = {}) => ({ sessions, messages, exchanges: [], inboxes });

// A panel whose answers the test gives by hand, in any order.
function manual(create) {
  createTestDOM();
  const box = document.createElement("div");
  document.body.append(box);
  const calls = [];
  const api = Object.fromEntries(["list", "send", "answer", "stop", "getInbox", "setInbox"].map((name) => [
    name, (req) => new Promise((resolve, reject) => calls.push({ name, req, resolve, reject })),
  ]));
  create(box, api);
  const waiting = (name) => calls.filter((c) => !c.done && c.name === name);
  const t = {
    box, waiting,
    $: (sel) => box.querySelector(sel),
    ids: () => box.querySelectorAll("[data-ga2a-msg-id]").map((n) => n.getAttribute("data-ga2a-msg-id")),
    async answer(name, value) {
      const call = waiting(name)[0];
      if (!call) throw new Error(`no ${name} is waiting`);
      call.done = true;
      if (value instanceof Error) call.reject(value); else call.resolve(value);
      await settle();
    },
    type(sel, value) {
      t.$(sel).value = value;
      t.$(sel).dispatchEvent(new Event("input"));
    },
    async send() {
      t.type("[data-ga2a-to-input]", "sess_b");
      t.type("[data-ga2a-body-input]", "hello");
      t.$("[data-ga2a-send-form]").dispatchEvent(new Event("submit"));
      await settle();
    },
  };
  return t;
}

describe("messages panel", () => {
  test("a list read before a message was sent does not hide it", async () => {
    const t = manual(createMessagesPanel);
    await t.send();
    await t.answer("send", { as: "message", message: message("new") });
    await t.answer("list", listed([message("old")]));
    expect(t.ids()).toContain("new");
    await t.answer("list", listed([message("old"), message("new")]));
    expect(t.ids()).toEqual(["new", "old"]);
    expect(t.waiting("list").length).toBe(0);
  });

  test("a message that a list already shows is not shown twice", async () => {
    const t = manual(createMessagesPanel);
    await t.answer("list", listed());
    await t.send();
    t.$("[data-ga2a-refresh]").click();
    await t.answer("list", listed([message("new")]));
    await t.answer("send", { as: "message", message: message("new") });
    expect(t.ids()).toEqual(["new"]);
  });

  test("a list read before an exchange was stopped does not reopen it", async () => {
    const t = manual(createMessagesPanel);
    await t.answer("list", listed([message("m")]));
    t.$("[data-ga2a-refresh]").click();
    t.$('[data-ga2a-stop-btn="ex_m"]').click();
    await t.answer("stop", { exchangeId: "ex_m" });
    await t.answer("list", listed([message("m")]));
    expect(t.$('[data-ga2a-stop-btn="ex_m"]')).toBeNull();
  });

  test("a list that arrives after a sign-out shows nothing", async () => {
    const t = manual(createMessagesPanel);
    await t.send();
    await t.answer("send", Object.assign(new Error("HTTP 401"), { status: 401 }));
    await t.answer("list", listed([message("secret")], [session("s1")]));
    expect(t.ids()).toEqual([]);
    expect(t.box.textContent).not.toContain("secret");
  });

  test("a list that arrives keeps the focus and the caret in the field being typed in", async () => {
    const t = manual(createMessagesPanel);
    t.type("[data-ga2a-body-input]", "typing");
    t.$("[data-ga2a-body-input]").focus();
    await t.answer("list", listed([message("m")]));
    expect(document.activeElement).toBe(t.$("[data-ga2a-body-input]"));
    t.$('[data-ga2a-reply-input="ex_m"]').focus();
    t.$("[data-ga2a-refresh]").click();
    await t.answer("list", listed([message("m"), message("n")]));
    expect(document.activeElement).toBe(t.$('[data-ga2a-reply-input="ex_m"]'));
  });
});

describe("inbox panel", () => {
  const view = (id, inbox) => ({ session: id, inbox, private: false, locked: false, set: true });

  test("policies read before a change do not undo it", async () => {
    const t = manual(createInboxPanel);
    const old = listed([], [session("s1")], { s1: view("s1", "open") });
    await t.answer("list", old);
    t.$("[data-ga2a-inbox-refresh]").click();
    t.$('[data-ga2a-set-replies="s1"]').click();
    await t.answer("setInbox", view("s1", "replies"));
    await t.answer("list", old);
    expect(t.$('[data-ga2a-set-replies="s1"]').disabled).toBe(true);
    await t.answer("list", listed([], [session("s1")], { s1: view("s1", "replies") }));
    expect(t.$('[data-ga2a-set-open="s1"]').disabled).toBe(false);
  });

  test("a second change waits until the first has ended", async () => {
    const t = manual(createInboxPanel);
    await t.answer("list", listed([], [session("s1"), session("s2")]));
    t.$('[data-ga2a-set-replies="s1"]').click();
    expect(t.$('[data-ga2a-set-replies="s2"]').disabled).toBe(true);
    t.$('[data-ga2a-set-replies="s2"]').click();
    expect(t.waiting("setInbox").length).toBe(1);
    await t.answer("setInbox", view("s1", "replies"));
    expect(t.$('[data-ga2a-set-replies="s2"]').disabled).toBe(false);
  });

  test("a list that arrives after a sign-out shows nothing", async () => {
    const t = manual(createInboxPanel);
    await t.answer("list", listed([], [session("s1")]));
    t.$("[data-ga2a-inbox-refresh]").click();
    t.$('[data-ga2a-set-replies="s1"]').click();
    await t.answer("setInbox", Object.assign(new Error("HTTP 401"), { status: 401 }));
    await t.answer("list", listed([], [session("s1")]));
    expect(t.$('[data-ga2a-session-id="s1"]')).toBeNull();
  });
});
