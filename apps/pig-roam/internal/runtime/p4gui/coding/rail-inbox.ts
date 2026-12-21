// Inbox trigger for the Coding App rail foot (expanded and compact modes).
// Wired to GET /api/coding/active-sessions with fail-closed auth handling.

import { createIcon, el } from "./dom.ts";
import { type ActiveSessionRow, type CodingShellLike, isAuthRefusal, MSG } from "./types.ts";

export interface RailInboxButtonOptions {
  count?: number;
  open: boolean;
  compact?: boolean;
  disabled?: boolean;
  onClick: () => void;
}

export interface InboxCountResult {
  readonly count: number;
  readonly moreAfter: boolean;
  readonly rows: readonly ActiveSessionRow[];
}

export function formatInboxBadge(count?: number): string | undefined {
  if (typeof count !== "number" || !Number.isFinite(count) || count <= 0) return undefined;
  return count > 99 ? MSG.inboxBadgeOverflow : String(Math.floor(count));
}

export function formatInboxLabel(count?: number): string {
  if (typeof count !== "number" || !Number.isFinite(count) || count < 0) return MSG.inbox;
  const n = Math.floor(count);
  return MSG.inboxCount(String(n), n === 1);
}

/** Fetches active/unread session rows from GET /api/coding/active-sessions. Re-throws 401/403 so callers fail closed. */
export async function fetchActiveSessions(
  shell: CodingShellLike,
  limit = 20,
  offset = 0
): Promise<InboxCountResult> {
  if (typeof shell.apiFetch !== "function") {
    return { count: 0, moreAfter: false, rows: [] };
  }
  const safeLimit = Math.max(1, Math.min(100, Math.floor(limit)));
  const safeOffset = Math.max(0, Math.floor(offset));
  const res = await shell.apiFetch<{ rows?: ActiveSessionRow[]; moreAfter?: boolean }>(
    `/api/coding/active-sessions?limit=${safeLimit}&offset=${safeOffset}`
  );
  const rows = Array.isArray(res?.rows) ? res.rows : [];
  return {
    count: rows.length,
    moreAfter: Boolean(res?.moreAfter),
    rows,
  };
}

export async function fetchInboxCount(shell: CodingShellLike): Promise<{ count: number; moreAfter: boolean }> {
  try {
    const res = await fetchActiveSessions(shell, 100, 0);
    return { count: res.count, moreAfter: res.moreAfter };
  } catch (err) {
    if (isAuthRefusal(err)) throw err;
    return { count: 0, moreAfter: false };
  }
}

export function renderRailInboxButton(opts: RailInboxButtonOptions): HTMLButtonElement {
  const badge = formatInboxBadge(opts.count);
  const label = formatInboxLabel(opts.count);
  const waiting = badge !== undefined;

  const glyphChildren: Array<Node | null> = [createIcon("inbox")];
  if (waiting && opts.compact) {
    glyphChildren.push(
      el("span", {
        className: "pgc-inbox-dot",
        attrs: { "aria-hidden": "true" },
        dataset: { codingInboxBadge: String(opts.count) },
      })
    );
  }

  const children: Array<Node | null> = [
    el("span", {
      className: "pgc-inbox-glyph",
      children: glyphChildren,
    }),
  ];

  if (!opts.compact) {
    children.push(el("span", { className: "pgc-rail-name", text: MSG.inbox }));
    if (badge !== undefined) {
      children.push(
        el("span", {
          className: "pgc-inbox-badge",
          attrs: { "aria-hidden": "true" },
          dataset: { codingInboxBadge: String(opts.count) },
          text: badge,
        })
      );
    }
  }

  const btn = el("button", {
    className: opts.compact ? "pgc-icon-btn pgc-inbox-btn-compact" : "pgc-plain-row pgc-inbox-row",
    attrs: {
      type: "button",
      "aria-label": label,
      title: label,
      "aria-pressed": String(opts.open),
      ...(opts.open ? { "aria-current": "page" } : {}),
      ...(opts.disabled ? { disabled: true } : {}),
    },
    dataset: { codingInboxEntry: "" },
    children,
  });
  btn.addEventListener("click", () => {
    if (opts.disabled) return;
    opts.onClick();
  });
  return btn;
}
