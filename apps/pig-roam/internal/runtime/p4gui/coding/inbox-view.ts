// Inbox split/drawer view: list + detail + quick actions wired strictly to verified server routes:
// - GET  /api/coding/active-sessions?limit=<n>&offset=<n>
// - POST /api/coding/read-at  { conversationId, answeredAt }
// - GET  /api/durable/conversations
// - POST /api/durable/conversations/{id}/archive  { archived }
// - POST /api/durable/conversations/{id}/pin      { pinned }
// Strictly fail-closed on 401/403: clears cached rows, sets role="alert", disables all controls.

import { createIcon, el, iconButton, timeAgo } from "./dom.ts";
import { fetchActiveSessions } from "./rail-inbox.ts";
import {
  type ActiveSessionRow,
  type CodingShellLike,
  type DurableConversationRow,
  errorTextOf,
  isAuthRefusal,
  MSG,
} from "./types.ts";

export type InboxTab = "waiting" | "all";

export interface InboxState {
  readonly tab: InboxTab;
  readonly loading: boolean;
  /** True when the displayed detail row comes from a settled fresh read rather than a stale reread placeholder. */
  readonly fresh: boolean;
  readonly authDenied: boolean;
  readonly error: string | null;
  readonly activeRows: readonly ActiveSessionRow[];
  readonly moreAfter: boolean;
  readonly conversations: readonly DurableConversationRow[];
  readonly selectedId: string | null;
  readonly shownSelection: ActiveSessionRow | DurableConversationRow | null;
  readonly busyId: string | null;
}

export interface InboxStore {
  getState(): InboxState;
  load(): Promise<void>;
  loadMore(): Promise<void>;
  setTab(tab: InboxTab): void;
  select(id: string | null): void;
  markRead(row: ActiveSessionRow): Promise<void>;
  togglePin(id: string, pinned: boolean): Promise<void>;
  toggleArchive(id: string, archived: boolean): Promise<void>;
  dispose(): void;
}

const PAGE_SIZE = 20;

function jsonHeaders(): Record<string, string> {
  return { "Content-Type": "application/json" };
}

function toIsoTime(ms?: number): string | undefined {
  if (typeof ms !== "number" || !Number.isFinite(ms) || ms <= 0) return undefined;
  return new Date(ms).toISOString();
}

export function createInboxStore(shell: CodingShellLike, onChange: () => void): InboxStore {
  let tab: InboxTab = "waiting";
  let loading = false;
  let authDenied = false;
  let error: string | null = null;
  let activeRows: ActiveSessionRow[] = [];
  let moreAfter = false;
  let conversations: DurableConversationRow[] = [];
  let selectedId: string | null = null;
  let shownSelection: ActiveSessionRow | DurableConversationRow | null = null;
  let lastAnnouncedDesc = "";
  let busyId: string | null = null;
  let disposed = false;

  const syncShownSelection = () => {
    if (!selectedId) {
      shownSelection = null;
      return;
    }
    const found =
      activeRows.find((r) => r.id === selectedId) ||
      conversations.find((c) => c.id === selectedId) ||
      null;
    if (found) shownSelection = found;
  };

  const notify = () => {
    if (!disposed) onChange();
  };

  const failClosed = (err: unknown) => {
    authDenied = true;
    error = errorTextOf(err, MSG.inboxLoadFailed);
    activeRows = [];
    moreAfter = false;
    conversations = [];
    selectedId = null;
    shownSelection = null;
    lastAnnouncedDesc = "";
    busyId = null;
    loading = false;
    notify();
  };

  const load = async (): Promise<void> => {
    loading = true;
    error = null;
    notify();

    try {
      if (typeof shell.apiFetch !== "function") {
        const st = shell.getState?.() || {};
        conversations = Array.isArray(st.durableConversations) ? [...st.durableConversations] : [];
        activeRows = [];
        moreAfter = false;
        loading = false;
        notify();
        return;
      }

      const [activeRes, convRes] = await Promise.all([
        fetchActiveSessions(shell, PAGE_SIZE, 0),
        shell.apiFetch<{ conversations?: DurableConversationRow[] }>("/api/durable/conversations"),
      ]);

      authDenied = false;
      error = null;
      activeRows = [...activeRes.rows];
      moreAfter = activeRes.moreAfter;
      conversations = Array.isArray(convRes?.conversations) ? [...convRes.conversations] : [];
      if (selectedId) {
        const stillPresent =
          activeRows.some((r) => r.id === selectedId) || conversations.some((c) => c.id === selectedId);
        if (!stillPresent) {
          selectedId = null;
          shownSelection = null;
        }
      }
      syncShownSelection();
      loading = false;
      notify();
    } catch (err) {
      if (isAuthRefusal(err)) {
        failClosed(err);
        return;
      }
      loading = false;
      error = errorTextOf(err, MSG.inboxLoadFailed);
      notify();
    }
  };

  const loadMore = async (): Promise<void> => {
    if (authDenied || loading || !moreAfter || typeof shell.apiFetch !== "function") return;
    loading = true;
    error = null;
    notify();
    try {
      const next = await fetchActiveSessions(shell, PAGE_SIZE, activeRows.length);
      const seen = new Set(activeRows.map((r) => r.id));
      for (const row of next.rows) {
        if (!seen.has(row.id)) {
          activeRows.push(row);
          seen.add(row.id);
        }
      }
      moreAfter = next.moreAfter;
      loading = false;
      notify();
    } catch (err) {
      if (isAuthRefusal(err)) {
        failClosed(err);
        return;
      }
      loading = false;
      error = errorTextOf(err, MSG.inboxLoadFailed);
      notify();
    }
  };

  const markRead = async (row: ActiveSessionRow): Promise<void> => {
    if (authDenied || typeof shell.apiFetch !== "function") return;
    busyId = row.id;
    error = null;
    notify();
    try {
      await shell.apiFetch("/api/coding/read-at", {
        method: "POST",
        headers: jsonHeaders(),
        body: JSON.stringify({
          conversationId: row.id,
          answeredAt: row.answeredAt || row.touchedAt || Date.now(),
        }),
      });
      activeRows = activeRows.filter((r) => r.id !== row.id);
      if (tab === "waiting" && selectedId === row.id) {
        selectedId = null;
      }
      busyId = null;
      notify();
    } catch (err) {
      if (isAuthRefusal(err)) {
        failClosed(err);
        return;
      }
      busyId = null;
      error = errorTextOf(err, MSG.inboxLoadFailed);
      notify();
    }
  };

  const togglePin = async (id: string, pinned: boolean): Promise<void> => {
    if (authDenied || typeof shell.apiFetch !== "function") return;
    busyId = id;
    error = null;
    notify();
    try {
      const res = await shell.apiFetch<{ conversation?: DurableConversationRow }>(
        `/api/durable/conversations/${encodeURIComponent(id)}/pin`,
        {
          method: "POST",
          headers: jsonHeaders(),
          body: JSON.stringify({ pinned }),
        }
      );
      if (res?.conversation) {
        const updated = res.conversation;
        conversations = conversations.map((c) => (c.id === id ? updated : c));
      } else {
        conversations = conversations.map((c) => (c.id === id ? { ...c, pinned } : c));
      }
      busyId = null;
      notify();
    } catch (err) {
      if (isAuthRefusal(err)) {
        failClosed(err);
        return;
      }
      busyId = null;
      error = errorTextOf(err, MSG.inboxLoadFailed);
      notify();
    }
  };

  const toggleArchive = async (id: string, archived: boolean): Promise<void> => {
    if (authDenied || typeof shell.apiFetch !== "function") return;
    busyId = id;
    error = null;
    notify();
    try {
      const res = await shell.apiFetch<{ conversation?: DurableConversationRow }>(
        `/api/durable/conversations/${encodeURIComponent(id)}/archive`,
        {
          method: "POST",
          headers: jsonHeaders(),
          body: JSON.stringify({ archived }),
        }
      );
      if (res?.conversation) {
        const updated = res.conversation;
        conversations = conversations.map((c) => (c.id === id ? updated : c));
      } else {
        conversations = conversations.map((c) => (c.id === id ? { ...c, archived } : c));
      }
      if (archived) {
        activeRows = activeRows.filter((r) => r.id !== id);
      }
      busyId = null;
      notify();
    } catch (err) {
      if (isAuthRefusal(err)) {
        failClosed(err);
        return;
      }
      busyId = null;
      error = errorTextOf(err, MSG.inboxLoadFailed);
      notify();
    }
  };

  return {
    getState() {
      return {
        tab,
        loading,
        fresh: !loading,
        authDenied,
        error,
        activeRows,
        moreAfter,
        conversations,
        selectedId,
        shownSelection,
        busyId,
      };
    },
    load,
    loadMore,
    setTab(next: InboxTab) {
      if (authDenied) return;
      tab = next;
      selectedId = null;
      shownSelection = null;
      lastAnnouncedDesc = "";
      notify();
    },
    select(id: string | null) {
      if (authDenied) return;
      selectedId = id;
      syncShownSelection();
      const desc = shownSelection?.title ?? "";
      if (desc && desc !== lastAnnouncedDesc) {
        lastAnnouncedDesc = desc;
      }
      notify();
    },
    markRead,
    togglePin,
    toggleArchive,
    dispose() {
      disposed = true;
    },
  };
}

export interface InboxViewOptions {
  store: InboxStore;
  narrow?: boolean;
  onOpenSession: (id: string, title: string) => void;
  onBack?: () => void;
}

function statusLabelOf(status: string): string {
  switch (status) {
    case "working":
      return MSG.inboxStatusWorking;
    case "unread":
      return MSG.inboxStatusUnread;
    case "failed":
      return MSG.inboxStatusFailed;
    case "archived":
      return MSG.inboxStatusArchived;
    default:
      return MSG.inboxStatusIdle;
  }
}

export function renderInboxView(opts: InboxViewOptions): HTMLElement {
  const { store, narrow } = opts;
  const st = store.getState();

  const root = el("section", {
    className: narrow ? "pgc-inbox pgc-inbox-narrow" : "pgc-inbox",
    attrs: { "aria-label": MSG.inbox },
    dataset: { codingInbox: "" },
  });

  const head = el("div", {
    className: "pgc-inbox-head",
    children: [
      el("div", {
        className: "pgc-inbox-head-title",
        children: [
          opts.onBack
            ? iconButton({
                icon: "back",
                label: MSG.back,
                attrs: { "data-coding-inbox-back": "" },
                onClick: () => opts.onBack?.(),
              })
            : null,
          createIcon("inbox"),
          el("h2", { className: "pgc-inbox-title", text: MSG.inbox }),
        ],
      }),
      el("p", { className: "pgc-muted pgc-inbox-subtitle", text: MSG.inboxSubtitle }),
    ],
  });
  root.appendChild(head);

  if (st.error) {
    const alert = el("div", {
      className: "pgc-error-line pgc-inbox-alert",
      attrs: { role: "alert" },
      dataset: { codingInboxAlert: st.authDenied ? "auth" : "error" },
      children: [el("span", { text: st.error })],
    });
    if (!st.authDenied) {
      const retry = el("button", {
        className: "pgc-btn pgc-btn-ghost",
        attrs: { type: "button" },
        dataset: { codingInboxRetry: "" },
        text: MSG.inboxRetry,
      });
      retry.addEventListener("click", () => {
        void store.load();
      });
      alert.appendChild(retry);
    }
    root.appendChild(alert);
  }

  const tabs = el("div", {
    className: "pgc-inbox-tabs",
    attrs: { role: "tablist", "aria-label": MSG.inbox },
  });

  const waitingTab = el("button", {
    className: st.tab === "waiting" ? "pgc-inbox-tab pgc-inbox-tab-active" : "pgc-inbox-tab",
    attrs: {
      type: "button",
      role: "tab",
      "aria-selected": String(st.tab === "waiting"),
      ...(st.authDenied ? { disabled: true } : {}),
    },
    dataset: { codingInboxTab: "waiting" },
    children: [
      el("span", { text: MSG.inboxWaiting }),
      st.activeRows.length > 0
        ? el("span", {
            className: "pgc-inbox-badge",
            dataset: { codingInboxCount: String(st.activeRows.length) },
            text: st.activeRows.length > 99 ? MSG.inboxBadgeOverflow : String(st.activeRows.length),
          })
        : null,
    ],
  });
  waitingTab.addEventListener("click", () => store.setTab("waiting"));

  const allTab = el("button", {
    className: st.tab === "all" ? "pgc-inbox-tab pgc-inbox-tab-active" : "pgc-inbox-tab",
    attrs: {
      type: "button",
      role: "tab",
      "aria-selected": String(st.tab === "all"),
      ...(st.authDenied ? { disabled: true } : {}),
    },
    dataset: { codingInboxTab: "all" },
    text: MSG.inboxAll,
  });
  allTab.addEventListener("click", () => store.setTab("all"));

  tabs.append(waitingTab, allTab);
  root.appendChild(tabs);

  const selectedActive = st.activeRows.find((r) => r.id === st.selectedId) || null;
  const selectedConv = st.conversations.find((c) => c.id === st.selectedId) || null;
  // Keep last shown row rendered during a reread so requester details do not flash (Wave 19C inbox-detail).
  const shownActive = selectedActive || (st.shownSelection && "status" in st.shownSelection ? st.shownSelection : null);
  const shownConv = selectedConv || (st.shownSelection && !("status" in st.shownSelection) ? st.shownSelection : null);
  const hasSelection = Boolean(shownActive || shownConv);

  const split = el("div", {
    className: narrow ? "pgc-inbox-body pgc-inbox-body-narrow" : "pgc-inbox-body",
    dataset: { codingInboxBody: "" },
  });

  // List pane
  const listPane = el("div", {
    className: "pgc-inbox-list-pane",
    attrs: { ...(narrow && hasSelection ? { hidden: true } : {}) },
    dataset: { codingInboxList: "" },
  });

  if (st.loading && st.activeRows.length === 0 && st.conversations.length === 0) {
    listPane.appendChild(el("div", { className: "pgc-muted pgc-inbox-empty", text: MSG.loading }));
  } else if (st.authDenied) {
    listPane.appendChild(el("div", { className: "pgc-muted pgc-inbox-empty", text: MSG.inboxUnavailable }));
  } else if (st.tab === "waiting") {
    if (st.activeRows.length === 0) {
      listPane.appendChild(el("div", { className: "pgc-muted pgc-inbox-empty", text: MSG.inboxEmpty }));
    } else {
      const ul = el("ul", { className: "pgc-inbox-list" });
      for (const row of st.activeRows) {
        const isSelected = st.selectedId === row.id;
        const btn = el("button", {
          className: isSelected ? "pgc-inbox-item pgc-inbox-item-active" : "pgc-inbox-item",
          attrs: {
            type: "button",
            "aria-pressed": String(isSelected),
            ...(st.authDenied ? { disabled: true } : {}),
          },
          dataset: { codingInboxRow: row.id },
          children: [
            el("div", {
              className: "pgc-inbox-item-top",
              children: [
                el("span", { className: "pgc-inbox-item-title", text: row.title || row.id }),
                el("span", {
                  className: `pgc-badge pgc-inbox-status-${row.status}`,
                  text: statusLabelOf(row.status),
                }),
              ],
            }),
            el("div", {
              className: "pgc-inbox-item-meta",
              children: [
                el("span", { className: "pgc-muted", text: row.id }),
                el("span", { className: "pgc-session-time", text: timeAgo(toIsoTime(row.touchedAt)) }),
              ],
            }),
          ],
        });
        btn.addEventListener("click", () => store.select(row.id));
        ul.appendChild(el("li", { children: [btn] }));
      }
      listPane.appendChild(ul);
      if (st.moreAfter) {
        const moreBtn = el("button", {
          className: "pgc-btn pgc-btn-ghost pgc-inbox-more",
          attrs: { type: "button", ...(st.loading || st.authDenied ? { disabled: true } : {}) },
          dataset: { codingInboxMore: "" },
          text: MSG.inboxLoadMore,
        });
        moreBtn.addEventListener("click", () => {
          void store.loadMore();
        });
        listPane.appendChild(moreBtn);
      }
    }
  } else {
    if (st.conversations.length === 0) {
      listPane.appendChild(el("div", { className: "pgc-muted pgc-inbox-empty", text: MSG.inboxAllEmpty }));
    } else {
      const ul = el("ul", { className: "pgc-inbox-list" });
      for (const conv of st.conversations) {
        const isSelected = st.selectedId === conv.id;
        const status = conv.archived ? "archived" : conv.active ? "working" : "idle";
        const btn = el("button", {
          className: isSelected ? "pgc-inbox-item pgc-inbox-item-active" : "pgc-inbox-item",
          attrs: {
            type: "button",
            "aria-pressed": String(isSelected),
            ...(st.authDenied ? { disabled: true } : {}),
          },
          dataset: { codingInboxRow: conv.id },
          children: [
            el("div", {
              className: "pgc-inbox-item-top",
              children: [
                el("span", { className: "pgc-inbox-item-title", text: conv.title || conv.id }),
                el("span", { className: "pgc-badge", text: statusLabelOf(status) }),
              ],
            }),
            el("div", {
              className: "pgc-inbox-item-meta",
              children: [
                el("span", { className: "pgc-muted", text: conv.pinned ? "Pinned" : conv.cwd || conv.id }),
                el("span", { className: "pgc-session-time", text: timeAgo(toIsoTime(conv.updatedAt || conv.createdAt)) }),
              ],
            }),
          ],
        });
        btn.addEventListener("click", () => store.select(conv.id));
        ul.appendChild(el("li", { children: [btn] }));
      }
      listPane.appendChild(ul);
    }
  }

  // Detail pane
  const detailPane = el("div", {
    className: "pgc-inbox-detail-pane",
    attrs: { ...(narrow && !hasSelection ? { hidden: true } : {}) },
    dataset: { codingInboxDetail: st.selectedId || "", codingInboxFresh: String(st.fresh) },
  });

  if (hasSelection && !st.authDenied) {
    const id = shownActive?.id || shownConv?.id || "";
    const title = shownActive?.title || shownConv?.title || id;
    const isBusy = st.busyId === id;
    const status = shownActive?.status || (shownConv?.archived ? "archived" : shownConv?.active ? "working" : "idle");
    const isPinned = Boolean(shownConv?.pinned);
    const isArchived = Boolean(shownConv?.archived);

    if (narrow) {
      const backBtn = el("button", {
        className: "pgc-btn pgc-btn-ghost pgc-settings-back",
        attrs: { type: "button" },
        dataset: { codingInboxDetailBack: "" },
        children: [createIcon("back"), el("span", { text: MSG.back })],
      });
      backBtn.addEventListener("click", () => store.select(null));
      detailPane.appendChild(backBtn);
    }

    detailPane.appendChild(
      el("div", {
        className: "pgc-inbox-detail-head",
        children: [
          el("h3", { className: "pgc-inbox-detail-title", text: title }),
          el("span", { className: "pgc-badge", text: statusLabelOf(status) }),
        ],
      })
    );

    const metaList = el("dl", { className: "pgc-inbox-meta" });
    metaList.append(
      el("dt", { text: "ID" }),
      el("dd", { text: id }),
    );
    if (shownConv?.cwd) {
      metaList.append(el("dt", { text: MSG.folder }), el("dd", { text: shownConv.cwd }));
    }
    if (shownConv) {
      metaList.append(el("dt", { text: "Entries" }), el("dd", { text: String(shownConv.entryCount) }));
    }
    detailPane.appendChild(metaList);

    const actions = el("div", { className: "pgc-inbox-actions" });

    // Only expose navigation link on a fresh read so stale reread addresses are never clicked (Wave 19C inbox-detail).
    const openBtn = el("button", {
      className: "pgc-btn pgc-btn-primary",
      attrs: { type: "button", ...(isBusy || st.authDenied || !st.fresh ? { disabled: true } : {}) },
      dataset: { codingInboxOpen: id },
      children: [createIcon("open"), el("span", { text: MSG.inboxOpenSession })],
    });
    openBtn.addEventListener("click", () => {
      if (st.fresh) opts.onOpenSession(id, title);
    });
    actions.appendChild(openBtn);

    if (selectedActive) {
      const readBtn = el("button", {
        className: "pgc-btn pgc-btn-ghost",
        attrs: { type: "button", ...(isBusy || st.authDenied ? { disabled: true } : {}) },
        dataset: { codingInboxMarkRead: id },
        children: [createIcon("check"), el("span", { text: MSG.inboxMarkRead })],
      });
      readBtn.addEventListener("click", () => {
        void store.markRead(selectedActive);
      });
      actions.appendChild(readBtn);
    }

    const pinBtn = el("button", {
      className: "pgc-btn pgc-btn-ghost",
      attrs: { type: "button", ...(isBusy || st.authDenied ? { disabled: true } : {}) },
      dataset: { codingInboxPin: id },
      text: isPinned ? MSG.inboxUnpinSession : MSG.inboxPinSession,
    });
    pinBtn.addEventListener("click", () => {
      void store.togglePin(id, !isPinned);
    });
    actions.appendChild(pinBtn);

    const archiveBtn = el("button", {
      className: "pgc-btn pgc-btn-ghost",
      attrs: { type: "button", ...(isBusy || st.authDenied ? { disabled: true } : {}) },
      dataset: { codingInboxArchive: id },
      children: [
        createIcon(isArchived ? "unarchive" : "archive"),
        el("span", { text: isArchived ? MSG.inboxRestoreSession : MSG.inboxArchiveSession }),
      ],
    });
    archiveBtn.addEventListener("click", () => {
      void store.toggleArchive(id, !isArchived);
    });
    actions.appendChild(archiveBtn);

    detailPane.appendChild(actions);
  } else {
    detailPane.appendChild(el("div", { className: "pgc-muted pgc-inbox-empty", text: MSG.inboxNoSelection }));
  }

  split.append(listPane, detailPane);
  root.appendChild(split);
  return root;
}
