// Pure-DOM strict-CSP Messages panel for @pig-roam/gui-agent-to-agent.
// Lists exchanges/messages, lets owners send followUp/steer messages, post replies,
// stop exchanges, and fails closed on 401/403.

import type { AgentToAgentApi } from "./api_client.ts";
import { a2aMessages as msg } from "./messages.ts";
import {
  type A2AMessage,
  type A2ASendMode,
  type A2ASession,
  btn,
  el,
  errorTextOf,
  isAuthRefusal,
  keepFocus,
  replaceAll,
  validateMessageBody,
  validateSessionId,
} from "./types.ts";

export interface MessagesPanelOptions {
  readonly autoLoad?: boolean;
  readonly activeSessionId?: string;
}

export interface MessagesPanelHandle {
  readonly refresh: () => Promise<void>;
  readonly dispose: () => void;
}

export function createMessagesPanel(
  container: HTMLElement,
  api: AgentToAgentApi,
  opts: MessagesPanelOptions = {},
): MessagesPanelHandle {
  let disposed = false;
  let loading = false;
  let sending = false;
  let busyExchange: string | null = null;
  let authLocked = false;
  // Counts the starts and ends of changes: a list asked for before the latest one is out of date.
  let changes = 0;
  let errorText = "";
  let statusText = "";
  let sessions: A2ASession[] = [];
  let messages: A2AMessage[] = [];

  let draftFrom = opts.activeSessionId?.trim() || "";
  let draftTo = "";
  let draftMode: A2ASendMode = "followUp";
  let draftBody = "";
  const replyDrafts = new Map<string, string>();

  const root = el("section", "ga2a-panel");
  root.setAttribute("data-ga2a-panel", "messages");
  replaceAll(container, root);

  const lockFailClosed = (err: unknown) => {
    authLocked = true;
    sessions = [];
    messages = [];
    replyDrafts.clear();
    sending = false;
    busyExchange = null;
    statusText = "";
    errorText = errorTextOf(err, msg.authLockedMessages);
  };

  const renderMessageItem = (m: A2AMessage): HTMLLIElement => {
    const li = el("li", "ga2a-msg-item");
    li.setAttribute("data-ga2a-msg-id", m.id);
    li.setAttribute("data-ga2a-exchange-id", m.exchangeId);

    const top = el("div", "ga2a-row");
    const route = el("span", "ga2a-msg-route", `${m.from} -> ${m.to}`);
    const badges = el("div", "ga2a-badges");
    badges.append(
      el("span", "ga2a-badge", m.as === "reply" ? msg.asReply : msg.asMessage),
      el("span", "ga2a-badge", m.mode),
    );
    const statusCls =
      m.status === "stopped"
        ? "ga2a-badge ga2a-badge-err"
        : m.status === "answered"
          ? "ga2a-badge ga2a-badge-ok"
          : "ga2a-badge ga2a-badge-warn";
    badges.append(el("span", statusCls, m.status));
    top.append(route, badges);

    const body = el("p", "ga2a-msg-body", m.body);
    const meta = el("span", "ga2a-mono ga2a-muted", `${m.exchangeId} · ${m.createdAt}`);
    li.append(top, body, meta);
    if (m.status !== "stopped" && (m.delivery === "queued" || m.delivery === "failed")) {
      const failed = m.delivery === "failed";
      const state = el("p", failed ? "ga2a-error" : "ga2a-muted", failed ? msg.deliveryFailed(m.error ?? "") : msg.deliveryQueued);
      state.setAttribute("data-ga2a-delivery", m.delivery);
      li.append(state);
    }

    if (m.status !== "stopped") {
      const isBusy = busyExchange === m.exchangeId;
      const replyRow = el("div", "ga2a-reply-row");
      const replyInput = el("input", "ga2a-input");
      replyInput.type = "text";
      replyInput.placeholder = msg.answerPlaceholder;
      replyInput.value = replyDrafts.get(m.exchangeId) ?? "";
      replyInput.disabled = authLocked || isBusy;
      replyInput.setAttribute("data-ga2a-reply-input", m.exchangeId);
      replyInput.addEventListener("input", () => {
        replyDrafts.set(m.exchangeId, replyInput.value);
      });

      const replyBtn = btn(
        isBusy ? msg.answeringButton : msg.answerButton,
        "ga2a-btn",
        () => {
          void postReply(m.exchangeId);
        },
      );
      replyBtn.disabled = authLocked || isBusy;
      replyBtn.setAttribute("data-ga2a-answer-btn", m.exchangeId);

      const stopBtn = btn(
        isBusy ? msg.stoppingButton : msg.stopButton,
        "ga2a-btn ga2a-btn-danger",
        () => {
          void stopExchange(m.exchangeId);
        },
      );
      stopBtn.disabled = authLocked || isBusy;
      stopBtn.setAttribute("data-ga2a-stop-btn", m.exchangeId);

      replyRow.append(replyInput, replyBtn, stopBtn);
      li.append(replyRow);
    }

    return li;
  };

  // A list that arrived meanwhile may show the message already.
  const addMessage = (added: A2AMessage) => {
    if (!messages.some((m) => m.id === added.id)) messages.push(added);
  };

  const paint = keepFocus(root, [
    "data-ga2a-to-input", "data-ga2a-from-input", "data-ga2a-mode-select", "data-ga2a-body-input",
    "data-ga2a-send-btn", "data-ga2a-pick-session", "data-ga2a-reply-input", "data-ga2a-answer-btn",
    "data-ga2a-stop-btn", "data-ga2a-refresh",
  ], () => {
    if (disposed) return;

    const head = el("div", "ga2a-head");
    head.append(el("h3", "ga2a-title", msg.messagesTitle));
    const refreshBtn = btn(msg.refresh, "ga2a-btn", () => {
      void refresh();
    });
    refreshBtn.disabled = loading || authLocked;
    refreshBtn.setAttribute("data-ga2a-refresh", "true");
    head.append(refreshBtn);

    const intro = el("p", "ga2a-muted", msg.messagesIntro);
    const children: Array<Node | null | false> = [head, intro];

    if (errorText) {
      const alert = el("p", "ga2a-error", errorText);
      alert.setAttribute("role", "alert");
      alert.setAttribute("data-ga2a-error", "true");
      children.push(alert);
    }
    if (statusText) {
      const ok = el("p", "ga2a-status", statusText);
      ok.setAttribute("data-ga2a-status", "true");
      children.push(ok);
    }

    const form = el("form", "ga2a-card ga2a-form");
    form.setAttribute("data-ga2a-send-form", "true");
    form.append(el("h4", "ga2a-subtitle", msg.sendHeading));

    const grid = el("div", "ga2a-form-grid");

    const toField = el("label", "ga2a-field");
    toField.append(el("span", "ga2a-field-label", msg.targetLabel));
    const toInput = el("input", "ga2a-input");
    toInput.type = "text";
    toInput.value = draftTo;
    toInput.placeholder = msg.targetPlaceholder;
    toInput.disabled = authLocked || sending;
    toInput.setAttribute("data-ga2a-to-input", "true");
    toInput.addEventListener("input", () => {
      draftTo = toInput.value;
    });
    toField.append(toInput);

    const fromField = el("label", "ga2a-field");
    fromField.append(el("span", "ga2a-field-label", msg.senderLabel));
    const fromInput = el("input", "ga2a-input");
    fromInput.type = "text";
    fromInput.value = draftFrom;
    fromInput.placeholder = msg.senderPlaceholder;
    fromInput.disabled = authLocked || sending;
    fromInput.setAttribute("data-ga2a-from-input", "true");
    fromInput.addEventListener("input", () => {
      draftFrom = fromInput.value;
    });
    fromField.append(fromInput);

    const modeField = el("label", "ga2a-field");
    modeField.append(el("span", "ga2a-field-label", msg.modeLabel));
    const modeSelect = el("select", "ga2a-select");
    modeSelect.disabled = authLocked || sending;
    modeSelect.setAttribute("data-ga2a-mode-select", "true");
    const optFollow = el("option", "", msg.modeFollowUp);
    optFollow.value = "followUp";
    optFollow.selected = draftMode === "followUp";
    const optSteer = el("option", "", msg.modeSteer);
    optSteer.value = "steer";
    optSteer.selected = draftMode === "steer";
    modeSelect.append(optFollow, optSteer);
    modeSelect.value = draftMode;
    modeSelect.addEventListener("change", () => {
      draftMode = modeSelect.value === "steer" ? "steer" : "followUp";
    });
    modeField.append(modeSelect);

    grid.append(toField, fromField, modeField);

    const bodyField = el("label", "ga2a-field");
    bodyField.append(el("span", "ga2a-field-label", msg.bodyLabel));
    const bodyInput = el("textarea", "ga2a-textarea");
    bodyInput.value = draftBody;
    bodyInput.placeholder = msg.bodyPlaceholder;
    bodyInput.disabled = authLocked || sending;
    bodyInput.setAttribute("data-ga2a-body-input", "true");
    bodyInput.addEventListener("input", () => {
      draftBody = bodyInput.value;
    });
    bodyField.append(bodyInput);

    const actions = el("div", "ga2a-actions");
    const sendBtn = btn(
      sending ? msg.sendingButton : msg.sendButton,
      "ga2a-btn ga2a-btn-primary",
      () => {},
      "submit",
    );
    sendBtn.disabled = authLocked || sending;
    sendBtn.setAttribute("data-ga2a-send-btn", "true");
    actions.append(sendBtn);

    if (sessions.length > 0 && !authLocked) {
      const quickPick = el("div", "ga2a-badges");
      for (const s of sessions.slice(0, 6)) {
        const chip = btn(
          s.private ? `${s.name || s.id} (private)` : s.name || s.id,
          "ga2a-btn ga2a-btn-quiet",
          () => {
            draftTo = s.id;
            paint();
          },
        );
        chip.disabled = authLocked || sending;
        chip.setAttribute("data-ga2a-pick-session", s.id);
        quickPick.append(chip);
      }
      actions.append(quickPick);
    }

    form.addEventListener("submit", (ev) => {
      ev.preventDefault();
      void sendMessage();
    });
    form.append(grid, bodyField, actions);
    children.push(form);

    if (loading && messages.length === 0) {
      children.push(el("p", "ga2a-muted", msg.loading));
    } else if (!authLocked && messages.length === 0) {
      const empty = el("p", "ga2a-muted", msg.emptyMessages);
      empty.setAttribute("data-ga2a-empty", "true");
      children.push(empty);
    } else if (!authLocked) {
      const list = el("ul", "ga2a-msg-list");
      list.setAttribute("data-ga2a-msg-list", "true");
      for (let i = messages.length - 1; i >= 0; i--) {
        list.append(renderMessageItem(messages[i]!));
      }
      children.push(list);
    }

    replaceAll(root, ...children);
  });

  const sendMessage = async () => {
    if (authLocked || sending) return;
    const toCheck = validateSessionId(draftTo);
    if (!toCheck.ok) {
      errorText = toCheck.error;
      statusText = "";
      paint();
      return;
    }
    const bodyCheck = validateMessageBody(draftBody);
    if (!bodyCheck.ok) {
      errorText = bodyCheck.error;
      statusText = "";
      paint();
      return;
    }
    sending = true;
    changes++;
    errorText = "";
    statusText = "";
    paint();
    try {
      const res = await api.send({
        from: draftFrom.trim() || undefined,
        to: toCheck.value,
        body: bodyCheck.value,
        mode: draftMode,
      });
      if (disposed) return;
      addMessage(res.message);
      draftBody = "";
      statusText = msg.sentStatus(res.as, toCheck.value);
    } catch (err) {
      if (disposed) return;
      if (isAuthRefusal(err)) {
        lockFailClosed(err);
      } else {
        errorText = errorTextOf(err, "Failed to send message.");
      }
    } finally {
      sending = false;
      changes++;
      paint();
    }
  };

  const postReply = async (exchangeId: string) => {
    if (authLocked || busyExchange) return;
    const raw = replyDrafts.get(exchangeId) ?? "";
    const check = validateMessageBody(raw);
    if (!check.ok) {
      errorText = check.error;
      statusText = "";
      paint();
      return;
    }
    busyExchange = exchangeId;
    changes++;
    errorText = "";
    statusText = "";
    paint();
    try {
      const res = await api.answer({
        exchangeId,
        body: check.value,
      });
      if (disposed) return;
      for (let i = messages.length - 1; i >= 0; i--) {
        if (messages[i]!.exchangeId === exchangeId) {
          messages[i] = { ...messages[i]!, status: "answered", updatedAt: res.message.updatedAt };
          break;
        }
      }
      addMessage(res.message);
      replyDrafts.delete(exchangeId);
      statusText = msg.answeredStatus(exchangeId);
    } catch (err) {
      if (disposed) return;
      if (isAuthRefusal(err)) {
        lockFailClosed(err);
      } else {
        errorText = errorTextOf(err, "Failed to post reply.");
      }
    } finally {
      busyExchange = null;
      changes++;
      paint();
    }
  };

  const stopExchange = async (exchangeId: string) => {
    if (authLocked || busyExchange) return;
    busyExchange = exchangeId;
    changes++;
    errorText = "";
    statusText = "";
    paint();
    try {
      const res = await api.stop({ exchangeId });
      if (disposed) return;
      messages = messages.map((m) =>
        m.exchangeId === exchangeId ? { ...m, status: "stopped" } : m,
      );
      replyDrafts.delete(exchangeId);
      statusText = msg.stoppedStatus(res.exchangeId);
    } catch (err) {
      if (disposed) return;
      if (isAuthRefusal(err)) {
        lockFailClosed(err);
      } else {
        errorText = errorTextOf(err, "Failed to stop exchange.");
      }
    } finally {
      busyExchange = null;
      changes++;
      paint();
    }
  };

  const refresh = async () => {
    if (disposed || loading || authLocked) return;
    loading = true;
    errorText = "";
    paint();
    try {
      let res;
      let asked;
      do {
        asked = changes;
        res = await api.list(draftFrom.trim() || undefined);
        if (disposed || authLocked) return;
      } while (asked !== changes);
      sessions = [...res.sessions];
      messages = [...res.messages];
    } catch (err) {
      if (disposed) return;
      if (isAuthRefusal(err)) {
        lockFailClosed(err);
      } else {
        errorText = errorTextOf(err, "Failed to load agent-to-agent messages.");
      }
    } finally {
      loading = false;
      paint();
    }
  };

  paint();
  if (opts.autoLoad !== false) {
    void refresh();
  }

  return {
    refresh,
    dispose() {
      disposed = true;
    },
  };
}

export function renderMessagesPanel(
  container: HTMLElement,
  api: AgentToAgentApi,
  opts: MessagesPanelOptions = {},
): () => void {
  const handle = createMessagesPanel(container, api, opts);
  return () => handle.dispose();
}
