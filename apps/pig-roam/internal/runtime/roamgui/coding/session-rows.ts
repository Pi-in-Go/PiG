// Port of apps/p4/plugins/coding/session-rows.tsx.
// Session status mark (working / unread / failed / idle) and relative timestamp line.

import { createIcon, el, timeAgo } from "./dom.ts";
import type { RailRow, SessionMarkKind } from "./types.ts";

export function markOfRow(row: RailRow): SessionMarkKind {
  if (row.kind !== "workspace" || row.presence.kind !== "present") return "idle";
  if (row.presence.mark) return row.presence.mark;
  if (row.presence.working) return "working";
  if (row.presence.failed) return "failed";
  if (row.presence.unread) return "unread";
  return "idle";
}

export function renderSessionMarkIcon(row: RailRow): HTMLElement {
  if (row.kind !== "workspace" || row.presence.kind !== "present") {
    return el("span", { className: "pgc-mark-slot" });
  }
  const mark = markOfRow(row);
  if (mark === "idle") {
    return el("span", {
      className: "pgc-mark-slot",
      dataset: { sessionMark: "idle" },
      children: [createIcon("chat")],
    });
  }
  const wrap = el("span", {
    className: `pgc-session-mark pgc-session-mark-${mark}`,
    attrs: { "aria-label": mark, role: "img" },
    dataset: { sessionMark: mark },
  });
  if (mark === "working") {
    wrap.append(
      el("span", { className: "pgc-pulse" }),
      el("span", { className: "pgc-pulse" }),
      el("span", { className: "pgc-pulse" })
    );
  } else {
    wrap.appendChild(el("span", { className: "pgc-mark-dot" }));
  }
  return wrap;
}

export function renderSessionTime(row: RailRow): HTMLElement | null {
  if (row.kind !== "workspace" || row.presence.kind !== "present") return null;
  const label = timeAgo(row.presence.touchedAt);
  if (!label) return null;
  return el("span", {
    className: "pgc-session-time",
    text: label,
    dataset: { codingSessionTime: "" },
    attrs: row.presence.touchedAt ? { title: row.presence.touchedAt } : undefined,
  });
}
