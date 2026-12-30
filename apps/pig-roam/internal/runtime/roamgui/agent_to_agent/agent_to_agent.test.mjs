import { beforeEach, describe, expect, mock, test } from "bun:test";
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { createMockShell, createTestDOM } from "../dom_test_helper.mjs";
import { createAgentToAgentApi } from "./api_client.ts";
import { createInboxPanel } from "./inbox_panel.ts";
import { createMessagesPanel } from "./messages_panel.ts";
import {
  matchA2AToolAction,
  parseToolArgs,
  registerA2AToolCards,
  renderA2AToolCard,
} from "./tool_cards.ts";
import {
  ensureStylesheet,
  firstLine,
  isAuthRefusal,
  PLUGIN_ID,
  PLUGIN_PKG,
  safeUrl,
  validateMessageBody,
  validateSessionId,
} from "./types.ts";

mock.module("@pig-roam/app/v1/web", () => ({
  defineFacet: (fn) => fn,
}));

const { default: facetInit } = await import("./web.ts");

function flush() {
  return new Promise((resolve) => setTimeout(resolve, 0));
}

function httpErr(status, message) {
  const err = new Error(message);
  err.status = status;
  return err;
}

const SAMPLE_SESSIONS = [
  {
    id: "sess-a",
    name: "Frontend Build",
    active: true,
    private: false,
    inbox: "open",
    inboxSet: true,
    canStart: true,
  },
  {
    id: "priv-1",
    name: "Private Vault",
    active: true,
    private: true,
    inbox: "replies",
    inboxSet: true,
    canStart: false,
  },
];

const SAMPLE_MESSAGES = [
  {
    id: "a2a_m1",
    exchangeId: "a2a_ex_1",
    from: "sess-a",
    to: "sess-b",
    body: "Please run tests",
    mode: "followUp",
    as: "message",
    status: "open",
    createdAt: "2026-12-20T22:00:00Z",
    updatedAt: "2026-12-20T22:00:00Z",
  },
];

const SAMPLE_INBOXES = {
  "sess-a": {
    session: "sess-a",
    inbox: "open",
    mode: "open",
    set: true,
    private: false,
    locked: false,
  },
  "priv-1": {
    session: "priv-1",
    inbox: "replies",
    mode: "replies",
    set: true,
    private: true,
    locked: true,
  },
};

describe("@pig-roam/gui-agent-to-agent", () => {
  let doc;

  beforeEach(() => {
    doc = createTestDOM();
  });

  test("validators, URL guards, firstLine, auth refusal, and ensureStylesheet", () => {
    expect(validateSessionId("sess-1")).toEqual({ ok: true, value: "sess-1" });
    expect(validateSessionId("   ").ok).toBe(false);
    expect(validateSessionId("bad\nid").ok).toBe(false);
    expect(validateSessionId("a".repeat(129)).ok).toBe(false);

    expect(validateMessageBody("hello")).toEqual({ ok: true, value: "hello" });
    expect(validateMessageBody("").ok).toBe(false);
    expect(validateMessageBody("x".repeat(8001)).ok).toBe(false);

    expect(safeUrl("/plugins/@pig-roam/gui-agent-to-agent/assets/styles.css")).toBe(
      "/plugins/@pig-roam/gui-agent-to-agent/assets/styles.css",
    );
    expect(safeUrl("//evil.example/a.css")).toBeUndefined();
    expect(safeUrl("/\\evil.example/a.css")).toBeUndefined();
    expect(safeUrl("javascript:alert(1)")).toBeUndefined();
    expect(safeUrl("data:text/css,body{}")).toBeUndefined();
    expect(safeUrl("https://example.com/styles.css")).toBe("https://example.com/styles.css");
    expect(safeUrl("\nhttps://example.com/styles.css")).toBeUndefined();
    expect(safeUrl("\t/plugins/@pig-roam/gui-agent-to-agent/assets/styles.css")).toBeUndefined();
    expect(safeUrl("https://example.com/a\\b.css")).toBeUndefined();

    expect(firstLine("First line\nSecond line")).toBe("First line");
    expect(firstLine("   \nSecond")).toBeUndefined();
    expect(firstLine(42)).toBeUndefined();

    expect(isAuthRefusal(httpErr(401, "unauthorized"))).toBe(true);
    expect(isAuthRefusal(httpErr(403, "forbidden"))).toBe(true);
    expect(isAuthRefusal(httpErr(500, "boom"))).toBe(false);

    const shell = createMockShell();
    ensureStylesheet(shell);
    ensureStylesheet(shell);
    const links = doc.head.querySelectorAll(`link[data-pig-roam-plugin-css="${PLUGIN_PKG}"]`);
    expect(links.length).toBe(1);
    expect(links[0].href).toBe(`/plugins/${PLUGIN_PKG}/assets/styles.css`);
  });

  test("api_client uses exact endpoints, JSON headers, and validates inbox session ID", async () => {
    const calls = [];
    const shell = createMockShell({
      async apiFetch(path, opts) {
        calls.push({ path, opts });
        if (path.startsWith("/api/agent-to-agent/list")) {
          return {
            sessions: SAMPLE_SESSIONS,
            messages: SAMPLE_MESSAGES,
            exchanges: [],
            inboxes: SAMPLE_INBOXES,
          };
        }
        return { ok: true };
      },
    });
    const api = createAgentToAgentApi(shell);

    const listRes = await api.list("sess-a");
    expect(listRes.sessions.length).toBe(2);
    expect(calls[0].path).toBe("/api/agent-to-agent/list?session=sess-a");

    await api.send({ to: "sess-b", body: "hi", mode: "steer" });
    expect(calls[1].path).toBe("/api/agent-to-agent/send");
    expect(calls[1].opts.method).toBe("POST");
    expect(JSON.parse(calls[1].opts.body)).toEqual({ to: "sess-b", body: "hi", mode: "steer" });

    await api.answer({ exchangeId: "a2a_ex_1", body: "done" });
    expect(calls[2].path).toBe("/api/agent-to-agent/answer");
    expect(calls[2].opts.method).toBe("POST");

    await api.stop({ exchangeId: "a2a_ex_1" });
    expect(calls[3].path).toBe("/api/agent-to-agent/stop");
    expect(calls[3].opts.method).toBe("POST");

    await expect(api.getInbox("  ")).rejects.toThrow(/required/i);
    await api.getInbox("priv-1");
    expect(calls[4].path).toBe("/api/agent-to-agent/inbox?session=priv-1");

    await api.setInbox({ session: "sess-a", inbox: "replies", private: false });
    expect(calls[5].path).toBe("/api/agent-to-agent/inbox");
    expect(calls[5].opts.method).toBe("PUT");
  });

  test("messages_panel lists, sends followUp/steer, replies, stops, and validates inputs", async () => {
    const calls = [];
    const shell = createMockShell({
      async apiFetch(path, opts) {
        calls.push({ path, opts });
        if (path.startsWith("/api/agent-to-agent/list")) {
          return {
            sessions: SAMPLE_SESSIONS,
            messages: SAMPLE_MESSAGES,
            exchanges: [],
            inboxes: SAMPLE_INBOXES,
          };
        }
        if (path === "/api/agent-to-agent/send") {
          const payload = JSON.parse(opts.body);
          return {
            message: {
              id: "a2a_m2",
              exchangeId: "a2a_ex_2",
              from: payload.from || "owner",
              to: payload.to,
              body: payload.body,
              mode: payload.mode,
              as: "message",
              status: "open",
              createdAt: "2026-12-20T22:01:00Z",
              updatedAt: "2026-12-20T22:01:00Z",
            },
            exchangeId: "a2a_ex_2",
            as: "message",
            mode: payload.mode,
            inbox: SAMPLE_INBOXES["sess-a"],
          };
        }
        if (path === "/api/agent-to-agent/answer") {
          return {
            message: {
              id: "a2a_r1",
              exchangeId: "a2a_ex_1",
              from: "sess-b",
              to: "sess-a",
              body: "All green",
              mode: "followUp",
              as: "reply",
              status: "answered",
              createdAt: "2026-12-20T22:02:00Z",
              updatedAt: "2026-12-20T22:02:00Z",
            },
            exchangeId: "a2a_ex_1",
            status: "answered",
          };
        }
        if (path === "/api/agent-to-agent/stop") {
          return {
            stopped: true,
            exchangeId: "a2a_ex_2",
            affected: 1,
            status: "stopped",
          };
        }
        return {};
      },
    });

    const container = doc.createElement("div");
    doc.body.appendChild(container);
    const panel = createMessagesPanel(container, createAgentToAgentApi(shell), {
      activeSessionId: "sess-a",
    });
    await flush();

    expect(container.querySelectorAll(".ga2a-msg-item").length).toBe(1);

    // Submitting empty form shows role="alert" validation error.
    const form = container.querySelector('[data-ga2a-send-form="true"]');
    form.dispatchEvent(new Event("submit", { cancelable: true }));
    expect(container.querySelector('[role="alert"]').textContent).toContain("Session ID");

    // Fill and send a steer message.
    const toInput = container.querySelector('[data-ga2a-to-input="true"]');
    toInput.value = "sess-b";
    toInput.dispatchEvent(new Event("input"));

    const modeSelect = container.querySelector('[data-ga2a-mode-select="true"]');
    modeSelect.value = "steer";
    modeSelect.dispatchEvent(new Event("change"));

    const bodyInput = container.querySelector('[data-ga2a-body-input="true"]');
    bodyInput.value = "Steer now";
    bodyInput.dispatchEvent(new Event("input"));

    form.dispatchEvent(new Event("submit", { cancelable: true }));
    await flush();

    const sendCall = calls.find((c) => c.path === "/api/agent-to-agent/send");
    expect(JSON.parse(sendCall.opts.body)).toEqual({
      from: "sess-a",
      to: "sess-b",
      body: "Steer now",
      mode: "steer",
    });
    expect(container.querySelector('[data-ga2a-status="true"]').textContent).toContain("sess-b");
    expect(container.querySelectorAll(".ga2a-msg-item").length).toBe(2);

    // Post reply on first exchange.
    const replyInput = container.querySelector('[data-ga2a-reply-input="a2a_ex_1"]');
    replyInput.value = "All green";
    replyInput.dispatchEvent(new Event("input"));
    container.querySelector('[data-ga2a-answer-btn="a2a_ex_1"]').click();
    await flush();
    expect(calls.some((c) => c.path === "/api/agent-to-agent/answer")).toBe(true);

    // Stop second exchange.
    container.querySelector('[data-ga2a-stop-btn="a2a_ex_2"]').click();
    await flush();
    expect(calls.some((c) => c.path === "/api/agent-to-agent/stop")).toBe(true);
    expect(container.querySelector('[data-ga2a-stop-btn="a2a_ex_2"]')).toBeNull();

    panel.dispose();
  });

  test("messages_panel and inbox_panel fail closed on 401/403", async () => {
    for (const status of [401, 403]) {
      const shell = createMockShell({
        async apiFetch() {
          throw httpErr(status, status === 403 ? "Forbidden" : "Unauthorized");
        },
      });
      const api = createAgentToAgentApi(shell);

      const mBox = doc.createElement("div");
      const mPanel = createMessagesPanel(mBox, api);
      await flush();
      expect(mBox.querySelector('[role="alert"]').textContent).toContain(String(status));
      expect(mBox.querySelector('[data-ga2a-send-btn="true"]').disabled).toBe(true);
      expect(mBox.querySelector('[data-ga2a-to-input="true"]').disabled).toBe(true);
      expect(mBox.querySelectorAll(".ga2a-msg-item").length).toBe(0);
      mPanel.dispose();

      const iBox = doc.createElement("div");
      const iPanel = createInboxPanel(iBox, api);
      await flush();
      expect(iBox.querySelector('[role="alert"]').textContent).toContain(String(status));
      expect(iBox.querySelector('[data-ga2a-inbox-apply-open="true"]').disabled).toBe(true);
      expect(iBox.querySelector('[data-ga2a-inbox-apply-replies="true"]').disabled).toBe(true);
      expect(iBox.querySelectorAll(".ga2a-session-item").length).toBe(0);
      iPanel.dispose();
    }
  });

  test("messages_panel says which messages have not reached their chat", async () => {
    const message = { exchangeId: "ex", from: "1", to: "2", body: "hi", mode: "followUp", as: "message", status: "open", createdAt: "x", updatedAt: "x" };
    const shell = createMockShell({
      async apiFetch() {
        return {
          sessions: [],
          messages: [
            { ...message, id: "waits", delivery: "queued" },
            { ...message, id: "gone", delivery: "failed", error: "this conversation was deleted" },
            { ...message, id: "there", delivery: "delivered" },
            { ...message, id: "stopped", delivery: "queued", status: "stopped" },
          ],
        };
      },
    });
    const box = doc.createElement("div");
    const panel = createMessagesPanel(box, createAgentToAgentApi(shell));
    await flush();
    const said = (id) => box.querySelector(`[data-ga2a-msg-id="${id}"]`).querySelector("[data-ga2a-delivery]")?.textContent;
    expect(said("waits")).toBe("Waits for the session's agent to finish");
    expect(said("gone")).toBe("Not delivered: this conversation was deleted");
    expect(said("there")).toBeUndefined();
    expect(said("stopped")).toBeUndefined();
    panel.dispose();
  });

  test("messages_panel preserves composer and shows policy error on replies-only 403", async () => {
    const shell = createMockShell({
      async apiFetch(path) {
        if (path.startsWith("/api/agent-to-agent/list")) {
          return {
            sessions: [{ id: "sess-b", name: "Beta", inbox: "replies", mode: "replies" }],
            messages: [
              {
                id: "m1",
                exchangeId: "ex1",
                from: "sess-a",
                to: "sess-b",
                mode: "followUp",
                as: "message",
                status: "open",
                body: "existing",
                createdAt: "2026-12-20T00:00:00Z",
                updatedAt: "2026-12-20T00:00:00Z",
              },
            ],
            inboxes: {},
            exchanges: [{ id: "ex1", from: "sess-a", to: "sess-b", status: "open" }],
          };
        }
        if (path === "/api/agent-to-agent/send") {
          throw httpErr(403, 'Session "sess-b" takes only replies');
        }
        return {};
      },
    });
    const api = createAgentToAgentApi(shell);
    const box = doc.createElement("div");
    doc.body.appendChild(box);
    const panel = createMessagesPanel(box, api, { activeSessionId: "sess-a" });
    await flush();

    const toInput = box.querySelector('[data-ga2a-to-input="true"]');
    toInput.value = "sess-b";
    toInput.dispatchEvent(new Event("input"));
    const bodyInput = box.querySelector('[data-ga2a-body-input="true"]');
    bodyInput.value = "hello";
    bodyInput.dispatchEvent(new Event("input"));
    box.querySelector('[data-ga2a-send-form="true"]').dispatchEvent(new Event("submit", { cancelable: true }));
    await flush();

    expect(box.querySelector('[role="alert"]').textContent).toContain("takes only replies");
    expect(box.querySelector('[data-ga2a-send-btn="true"]').disabled).toBe(false);
    expect(box.querySelectorAll(".ga2a-msg-item").length).toBe(1);
    panel.dispose();
  });

  test("inbox_panel locks Private sessions to replies and toggles open sessions", async () => {
    const calls = [];
    const shell = createMockShell({
      async apiFetch(path, opts) {
        calls.push({ path, opts });
        if (path.startsWith("/api/agent-to-agent/list")) {
          return {
            sessions: SAMPLE_SESSIONS,
            messages: [],
            exchanges: [],
            inboxes: SAMPLE_INBOXES,
          };
        }
        if (path === "/api/agent-to-agent/inbox" && opts?.method === "PUT") {
          const req = JSON.parse(opts.body);
          return {
            session: req.session,
            inbox: req.private ? "replies" : req.inbox,
            mode: req.private ? "replies" : req.inbox,
            set: true,
            private: Boolean(req.private),
            locked: Boolean(req.private),
          };
        }
        return {};
      },
    });

    const container = doc.createElement("div");
    const panel = createInboxPanel(container, createAgentToAgentApi(shell));
    await flush();

    // Private session keeps open button disabled and displays lock note.
    expect(container.querySelector('[data-ga2a-set-open="priv-1"]').disabled).toBe(true);
    expect(container.querySelector('[data-ga2a-private-lock="priv-1"]').textContent).toContain("locked to replies");

    // Non-private open session can be switched to replies.
    const repliesBtn = container.querySelector('[data-ga2a-set-replies="sess-a"]');
    expect(repliesBtn.disabled).toBe(false);
    repliesBtn.click();
    await flush();

    const putCall = calls.find((c) => c.path === "/api/agent-to-agent/inbox");
    expect(JSON.parse(putCall.opts.body)).toEqual({
      session: "sess-a",
      inbox: "replies",
      private: false,
    });
    expect(container.querySelector('[data-ga2a-inbox-badge="sess-a"]').textContent).toBe("Replies only");

    // Checking Private in draft form disables Open button.
    const privCheck = container.querySelector('[data-ga2a-inbox-private-check="true"]');
    privCheck.checked = true;
    privCheck.dispatchEvent(new Event("change"));
    expect(container.querySelector('[data-ga2a-inbox-apply-open="true"]').disabled).toBe(true);

    panel.dispose();
  });

  test("tool_cards match all verbs and parse both JSON-stringified and object args", () => {
    expect(matchA2AToolAction("pig_roam__agent_to_agent__messages__send")).toBe("send");
    expect(matchA2AToolAction("pi.agent-to-agent.messages.answer")).toBe("answer");
    expect(matchA2AToolAction("agent_to_agent.stop")).toBe("stop");
    expect(matchA2AToolAction("pig_roam__agent_to_agent__messages__list")).toBe("list");
    expect(matchA2AToolAction("pig_roam__agent_to_agent__messages__inbox")).toBe("inbox");
    expect(matchA2AToolAction("unrelated__tool")).toBeNull();

    expect(parseToolArgs('{"session":"s1","message":"Hi\\nMore"}')).toEqual({
      session: "s1",
      message: "Hi\nMore",
    });
    expect(parseToolArgs({ session: "s2", inbox: "replies" })).toEqual({
      session: "s2",
      inbox: "replies",
    });
    expect(parseToolArgs("not-json")).toBeUndefined();
    expect(parseToolArgs("[1,2,3]")).toBeUndefined();

    const container = doc.createElement("div");

    // JSON-stringified args (web_entry.go shape)
    renderA2AToolCard(
      container,
      {
        id: "t1",
        name: "pig_roam__agent_to_agent__messages__send",
        status: "ok",
        args: JSON.stringify({ session: "sess-b", message: "Check logs\nLine 2" }),
      },
      "send",
    );
    expect(container.querySelector('[data-ga2a-tool-session="sess-b"]').textContent).toBe("sess-b");
    expect(container.querySelector('[data-ga2a-tool-preview="true"]').textContent).toBe("Check logs");
    expect(container.textContent).toContain("Messaged another session");

    // Plain object args for inbox set vs read
    renderA2AToolCard(
      container,
      {
        id: "t2",
        name: "pig_roam__agent_to_agent__messages__inbox",
        status: "ok",
        args: { session: "sess-a", inbox: "replies" },
      },
      "inbox",
    );
    expect(container.textContent).toContain("Set a session's inbox");

    renderA2AToolCard(
      container,
      {
        id: "t3",
        name: "pig_roam__agent_to_agent__messages__inbox",
        status: "running",
        args: { session: "sess-a" },
      },
      "inbox",
    );
    expect(container.textContent).toContain("Reading a session's inbox");

    // Registration
    const registered = [];
    const dispose = registerA2AToolCards({
      registerToolCard(spec) {
        registered.push(spec);
        return () => {};
      },
    });
    expect(registered.length).toBe(5);
    dispose();
  });

  test("web.ts registers only inspector slot views (75/76), coding tab (75), tool cards, and switches hub tabs", async () => {
    const shell = createMockShell({
      async apiFetch() {
        return {
          sessions: SAMPLE_SESSIONS,
          messages: SAMPLE_MESSAGES,
          exchanges: [],
          inboxes: SAMPLE_INBOXES,
        };
      },
    });

    const tabs = [];
    const cards = [];
    const disposeFns = [];
    const host = {
      shell,
      registerView: (spec) => shell.registerView(spec),
      registerCodingInspectorTab: (spec) => {
        tabs.push(spec);
        return () => {};
      },
      registerToolCard: (spec) => {
        cards.push(spec);
        return () => {};
      },
      onDispose: (fn) => disposeFns.push(fn),
    };

    facetInit(host);

    expect(tabs.length).toBe(1);
    expect(tabs[0].id).toBe(PLUGIN_ID);
    expect(tabs[0].order).toBe(75);

    expect(shell.views.length).toBe(2);
    expect(shell.views.every((v) => v.slot === "inspector")).toBe(true);
    expect(shell.views.map((v) => [v.id, v.order])).toEqual([
      ["gui-agent-to-agent.messages", 75],
      ["gui-agent-to-agent.inbox", 76],
    ]);
    expect(cards.length).toBe(5);

    const hubEl = doc.createElement("div");
    const hubDispose = tabs[0].render(hubEl, { shell });
    await flush();
    expect(hubEl.querySelector('[data-ga2a-panel="messages"]')).not.toBeNull();

    hubEl.querySelector('[data-ga2a-tab="inbox"]').click();
    await flush();
    expect(hubEl.querySelector('[data-ga2a-panel="inbox"]')).not.toBeNull();

    hubDispose();
    for (const fn of disposeFns) fn();
  });

  test("static CSP and stylesheet hygiene", () => {
    const dir = import.meta.dir;
    const files = readdirSync(dir).filter(
      (f) => f.endsWith(".ts") || f.endsWith(".css"),
    );
    const forbiddenInline = "styl" + "e=";
    const forbidden = [
      "innerHTML",
      "outerHTML",
      "insertAdjacentHTML",
      "document.write",
      "eval(",
      "new Function",
      forbiddenInline,
      "pi-roam",
      "Radius",
    ];
    for (const f of files) {
      const text = readFileSync(join(dir, f), "utf8");
      for (const pat of forbidden) {
        expect(text.includes(pat)).toBe(false);
      }
    }
    const css = readFileSync(join(dir, "styles.css"), "utf8").replace(/\/\*[\s\S]*?\*\//g, "");
    const classes = [...css.matchAll(/\.([a-zA-Z_][a-zA-Z0-9_-]*)/g)].map((m) => m[1]);
    expect(classes.length).toBeGreaterThan(10);
    for (const cls of classes) {
      expect(cls.startsWith("ga2a-")).toBe(true);
    }
  });
});
