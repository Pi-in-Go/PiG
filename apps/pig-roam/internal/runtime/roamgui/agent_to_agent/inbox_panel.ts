// Pure-DOM strict-CSP Inbox policy panel for @pig-roam/gui-agent-to-agent.
// Allows toggling each session between "open" and "replies", locking Private sessions
// to "replies", and failing closed on 401/403.

import type { AgentToAgentApi } from "./api_client.ts";
import { a2aMessages as msg } from "./messages.ts";
import {
  type A2AInboxMode,
  type A2AInboxView,
  type A2ASession,
  btn,
  el,
  errorTextOf,
  isAuthRefusal,
  keepFocus,
  replaceAll,
  validateSessionId,
} from "./types.ts";

export interface InboxPanelOptions {
  readonly autoLoad?: boolean;
  readonly activeSessionId?: string;
}

export interface InboxPanelHandle {
  readonly refresh: () => Promise<void>;
  readonly dispose: () => void;
}

export function createInboxPanel(
  container: HTMLElement,
  api: AgentToAgentApi,
  opts: InboxPanelOptions = {},
): InboxPanelHandle {
  let disposed = false;
  let loading = false;
  let updatingSession: string | null = null;
  let authLocked = false;
  // Counts the starts and ends of changes: a list asked for before the latest one is out of date.
  let changes = 0;
  let errorText = "";
  let statusText = "";
  let sessions: A2ASession[] = [];
  let inboxes: Record<string, A2AInboxView> = {};
  let draftSession = opts.activeSessionId?.trim() || "";
  let draftPrivate = false;

  const root = el("section", "ga2a-panel");
  root.setAttribute("data-ga2a-panel", "inbox");
  replaceAll(container, root);

  const lockFailClosed = (err: unknown) => {
    authLocked = true;
    sessions = [];
    inboxes = {};
    updatingSession = null;
    statusText = "";
    errorText = errorTextOf(err, msg.authLockedInbox);
  };

  const renderSessionRow = (sess: A2ASession): HTMLLIElement => {
    const view = inboxes[sess.id];
    const isPrivate = Boolean(view?.private ?? sess.private);
    const effectiveMode: A2AInboxMode = isPrivate ? "replies" : (view?.inbox ?? sess.inbox ?? "open");
    const isLocked = isPrivate || Boolean(view?.locked);
    const isBusy = updatingSession !== null;

    const li = el("li", "ga2a-session-item");
    li.setAttribute("data-ga2a-session-id", sess.id);

    const top = el("div", "ga2a-row");
    const info = el("div", "ga2a-session-info");
    info.append(
      el("span", "ga2a-session-title", sess.name || sess.id),
      el("span", "ga2a-mono ga2a-muted", sess.id),
    );

    const badges = el("div", "ga2a-badges");
    if (isPrivate) {
      badges.append(el("span", "ga2a-badge ga2a-badge-warn", msg.inboxPrivateBadge));
    }
    const modeBadge = el(
      "span",
      effectiveMode === "open" ? "ga2a-badge ga2a-badge-ok" : "ga2a-badge",
      effectiveMode === "open" ? msg.inboxOpenBadge : msg.inboxRepliesBadge,
    );
    modeBadge.setAttribute("data-ga2a-inbox-badge", sess.id);
    badges.append(modeBadge);
    top.append(info, badges);
    li.append(top);

    if (isPrivate) {
      const note = el("p", "ga2a-muted", msg.inboxPrivateLocked);
      note.setAttribute("data-ga2a-private-lock", sess.id);
      li.append(note);
    } else if (!(view?.set ?? sess.inboxSet)) {
      li.append(el("p", "ga2a-muted", msg.inboxDefaultNote));
    }

    const actions = el("div", "ga2a-actions");
    const openBtn = btn(
      msg.inboxOpenLabel,
      effectiveMode === "open" ? "ga2a-btn ga2a-btn-active" : "ga2a-btn",
      () => {
        void updateInbox(sess.id, "open", false);
      },
    );
    openBtn.disabled = authLocked || isBusy || isLocked || effectiveMode === "open";
    openBtn.setAttribute("data-ga2a-set-open", sess.id);

    const repliesBtn = btn(
      msg.inboxRepliesLabel,
      effectiveMode === "replies" ? "ga2a-btn ga2a-btn-active" : "ga2a-btn",
      () => {
        void updateInbox(sess.id, "replies", isPrivate);
      },
    );
    repliesBtn.disabled = authLocked || isBusy || effectiveMode === "replies";
    repliesBtn.setAttribute("data-ga2a-set-replies", sess.id);

    actions.append(openBtn, repliesBtn);
    li.append(actions);
    return li;
  };

  const paint = keepFocus(root, [
    "data-ga2a-inbox-session-input", "data-ga2a-inbox-private-check", "data-ga2a-inbox-apply-open",
    "data-ga2a-inbox-apply-replies", "data-ga2a-set-open", "data-ga2a-set-replies", "data-ga2a-inbox-refresh",
  ], () => {
    if (disposed) return;

    const head = el("div", "ga2a-head");
    head.append(el("h3", "ga2a-title", msg.inboxTitle));
    const refreshBtn = btn(msg.refresh, "ga2a-btn", () => {
      void refresh();
    });
    refreshBtn.disabled = loading || authLocked;
    refreshBtn.setAttribute("data-ga2a-inbox-refresh", "true");
    head.append(refreshBtn);

    const intro = el("p", "ga2a-muted", msg.inboxIntro);
    const children: Array<Node | null | false> = [head, intro];

    if (errorText) {
      const alert = el("p", "ga2a-error", errorText);
      alert.setAttribute("role", "alert");
      alert.setAttribute("data-ga2a-inbox-error", "true");
      children.push(alert);
    }
    if (statusText) {
      const ok = el("p", "ga2a-status", statusText);
      ok.setAttribute("data-ga2a-inbox-status", "true");
      children.push(ok);
    }

    // Add/configure session policy form
    const form = el("form", "ga2a-card ga2a-form");
    form.setAttribute("data-ga2a-inbox-form", "true");
    const sessField = el("label", "ga2a-field");
    sessField.append(el("span", "ga2a-field-label", msg.targetLabel));
    const sessInput = el("input", "ga2a-input");
    sessInput.type = "text";
    sessInput.value = draftSession;
    sessInput.placeholder = msg.targetPlaceholder;
    sessInput.disabled = authLocked || updatingSession !== null;
    sessInput.setAttribute("data-ga2a-inbox-session-input", "true");
    sessInput.addEventListener("input", () => {
      draftSession = sessInput.value;
    });
    sessField.append(sessInput);

    const privLabel = el("label", "ga2a-check-label");
    const privCheck = el("input", "");
    privCheck.type = "checkbox";
    privCheck.checked = draftPrivate;
    privCheck.disabled = authLocked || updatingSession !== null;
    privCheck.setAttribute("data-ga2a-inbox-private-check", "true");
    privCheck.addEventListener("change", () => {
      draftPrivate = privCheck.checked;
    });
    privLabel.append(privCheck, el("span", "", msg.inboxPrivateBadge));

    const formActions = el("div", "ga2a-actions");
    const setOpenBtn = btn(msg.inboxOpenLabel, "ga2a-btn", () => {
      void applyDraft("open");
    });
    setOpenBtn.disabled = authLocked || updatingSession !== null || draftPrivate;
    setOpenBtn.setAttribute("data-ga2a-inbox-apply-open", "true");

    const setRepliesBtn = btn(msg.inboxRepliesLabel, "ga2a-btn ga2a-btn-primary", () => {
      void applyDraft("replies");
    });
    setRepliesBtn.disabled = authLocked || updatingSession !== null;
    setRepliesBtn.setAttribute("data-ga2a-inbox-apply-replies", "true");

    privCheck.addEventListener("change", () => {
      setOpenBtn.disabled = authLocked || updatingSession !== null || draftPrivate;
    });

    formActions.append(setOpenBtn, setRepliesBtn);
    form.addEventListener("submit", (ev) => {
      ev.preventDefault();
      void applyDraft(draftPrivate ? "replies" : "open");
    });
    form.append(sessField, privLabel, formActions);
    children.push(form);

    if (loading && sessions.length === 0) {
      children.push(el("p", "ga2a-muted", msg.loading));
    } else if (!authLocked && sessions.length === 0) {
      const empty = el("p", "ga2a-muted", msg.emptySessions);
      empty.setAttribute("data-ga2a-inbox-empty", "true");
      children.push(empty);
    } else if (!authLocked) {
      const list = el("ul", "ga2a-session-list");
      list.setAttribute("data-ga2a-session-list", "true");
      for (const s of sessions) {
        list.append(renderSessionRow(s));
      }
      children.push(list);
    }

    replaceAll(root, ...children);
  });

  const applyDraft = async (mode: A2AInboxMode) => {
    if (authLocked) return;
    const check = validateSessionId(draftSession);
    if (!check.ok) {
      errorText = check.error;
      statusText = "";
      paint();
      return;
    }
    await updateInbox(check.value, draftPrivate ? "replies" : mode, draftPrivate);
  };

  const updateInbox = async (session: string, mode: A2AInboxMode, isPrivate: boolean) => {
    if (authLocked || updatingSession !== null) return;
    updatingSession = session;
    changes++;
    errorText = "";
    statusText = "";
    paint();
    try {
      const updated = await api.setInbox({
        session,
        inbox: isPrivate ? "replies" : mode,
        private: isPrivate,
      });
      if (disposed) return;
      inboxes[session] = updated;
      if (!sessions.some((s) => s.id === session)) {
        sessions.push({
          id: session,
          name: session,
          active: true,
          private: updated.private,
          inbox: updated.inbox,
          inboxSet: updated.set,
          canStart: updated.inbox === "open" && !updated.private,
        });
      }
      statusText = updated.note
        ? updated.note
        : msg.inboxSetStatus(session, updated.inbox);
    } catch (err) {
      if (disposed) return;
      if (isAuthRefusal(err)) {
        lockFailClosed(err);
      } else {
        errorText = errorTextOf(err, "Failed to update inbox policy.");
      }
    } finally {
      updatingSession = null;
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
        res = await api.list(opts.activeSessionId);
        if (disposed || authLocked) return;
      } while (asked !== changes);
      sessions = [...res.sessions];
      inboxes = { ...res.inboxes };
    } catch (err) {
      if (disposed) return;
      if (isAuthRefusal(err)) {
        lockFailClosed(err);
      } else {
        errorText = errorTextOf(err, "Failed to load session inbox policies.");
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

export function renderInboxPanel(
  container: HTMLElement,
  api: AgentToAgentApi,
  opts: InboxPanelOptions = {},
): () => void {
  const handle = createInboxPanel(container, api, opts);
  return () => handle.dispose();
}
