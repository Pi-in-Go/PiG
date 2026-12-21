// Port of apps/p4/plugins/coding/session-elevated.tsx (Wave 19C / ERNDL-1551).
// Shows active agent elevations in the session dock and allows ending them.
// Gracefully handles empty/absent elevation data so the dock hold never waits unbound.

import { createIcon, el, iconButton } from "./dom.ts";
import { type CodingShellLike, errorTextOf, isAuthRefusal, MSG } from "./types.ts";

/** Sentinel value matching upstream NO_TIME (0) for open-ended elevations. */
export const NO_TIME = 0;

export interface AgentElevation {
  readonly at: string;
  readonly place: string;
  readonly by: string;
  readonly until: number;
}

export interface SessionElevatedOptions {
  readonly session: string;
  readonly elevations?: readonly AgentElevation[];
  readonly shell?: CodingShellLike;
  readonly canEnd?: boolean;
  readonly onEnd?: (elevation: AgentElevation) => Promise<void> | void;
}

/**
 * Who gave `row` and until when, returning a distinct sentence per shape:
 * - giver unknown (`by === ""`) vs known
 * - open-ended (`until === NO_TIME`) vs expiring (`until > 0`)
 */
export function givenLine(row: AgentElevation): string {
  const untilLabel = row.until !== NO_TIME && Number.isFinite(row.until) ? formatUntil(row.until) : "";
  if (row.until === NO_TIME || !untilLabel) {
    return row.by === "" ? MSG.elevatedOpen : MSG.elevatedByOpen(row.by);
  }
  return row.by === "" ? MSG.elevatedUntil(untilLabel) : MSG.elevatedByUntil(row.by, untilLabel);
}

function formatUntil(ts: number): string {
  try {
    return new Intl.DateTimeFormat("en", { hour: "numeric", minute: "2-digit" }).format(new Date(ts));
  } catch {
    return new Date(ts).toISOString();
  }
}

export function renderSessionElevated(opts: SessionElevatedOptions): HTMLElement {
  const rows = opts.elevations ?? [];
  const root = el("section", {
    className: "pgc-elevated",
    attrs: { "aria-label": MSG.elevatedHeading },
    dataset: { codingElevated: opts.session, codingElevatedCount: String(rows.length) },
  });

  if (rows.length === 0) {
    root.hidden = true;
    root.setAttribute("hidden", "");
    return root;
  }

  const head = el("div", {
    className: "pgc-elevated-head",
    children: [
      createIcon("share"),
      el("span", { className: "pgc-elevated-title", text: MSG.elevatedHeading }),
      el("span", { className: "pgc-badge", text: String(rows.length) }),
    ],
  });
  root.appendChild(head);

  const errorLine = el("div", {
    className: "pgc-error-line",
    attrs: { role: "alert" },
    dataset: { codingElevatedError: "" },
  });
  errorLine.hidden = true;
  root.appendChild(errorLine);

  const list = el("ul", { className: "pgc-elevated-list" });
  for (const row of rows) {
    const li = el("li", {
      className: "pgc-elevated-row",
      dataset: { codingElevatedRow: row.at },
      children: [
        el("div", {
          className: "pgc-elevated-info",
          children: [
            el("span", { className: "pgc-elevated-place", text: MSG.elevatedAt(row.place) }),
            el("span", {
              className: "pgc-muted pgc-elevated-desc",
              dataset: { codingElevatedDesc: row.at },
              text: givenLine(row),
            }),
          ],
        }),
      ],
    });

    if (opts.canEnd !== false && opts.onEnd) {
      const endBtn = iconButton({
        icon: "close",
        label: MSG.elevatedEnd(row.place),
        attrs: { "data-coding-elevated-end": row.at },
        onClick: () => {
          endBtn.disabled = true;
          errorLine.hidden = true;
          errorLine.textContent = "";
          Promise.resolve(opts.onEnd?.(row))
            .catch((err) => {
              errorLine.textContent = errorTextOf(err, MSG.elevatedEndFailed);
              errorLine.hidden = false;
              if (isAuthRefusal(err)) {
                list.replaceChildren();
                endBtn.disabled = true;
              } else {
                endBtn.disabled = false;
              }
            });
        },
      });
      li.appendChild(endBtn);
    }

    list.appendChild(li);
  }
  root.appendChild(list);
  return root;
}

/**
 * Fetches elevations for the session dock; returns `[]` cleanly when the endpoint
 * is absent/404 so the dock hold never waits unbound (ERNDL-1551).
 */
export async function fetchSessionElevations(
  shell: CodingShellLike,
  session: string
): Promise<readonly AgentElevation[]> {
  if (typeof shell.apiFetch !== "function" || !session) return [];
  try {
    const res = await shell.apiFetch<{ elevations?: AgentElevation[] }>(
      `/api/coding/sessions/${encodeURIComponent(session)}/elevations`
    );
    return Array.isArray(res?.elevations) ? res.elevations : [];
  } catch (err) {
    if (isAuthRefusal(err)) throw err;
    return [];
  }
}
