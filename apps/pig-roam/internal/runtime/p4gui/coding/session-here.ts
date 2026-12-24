// Port of apps/p4/plugins/coding/session-here.tsx.
// Shows who else has a session open and opens the Share sheet on click.

import { createIcon, el, initialsOf } from "./dom.ts";
import { type CodingShellLike, MSG, type PresentPerson, type SessionId } from "./types.ts";

const SHOWN_INITIALS = 3;
const NAMED_LIMIT = 2;

export interface SessionHereOptions {
  session: SessionId;
  people: readonly PresentPerson[];
  selfPersonId?: string;
  narrow?: boolean;
  shell?: CodingShellLike;
  onOpenShare?: (session: SessionId, people: readonly PresentPerson[]) => void;
}

const LIST_FORMAT =
  typeof Intl !== "undefined" && typeof Intl.ListFormat === "function"
    ? new Intl.ListFormat("en", { type: "conjunction" })
    : null;

function formatNames(names: readonly string[]): string {
  if (LIST_FORMAT) return LIST_FORMAT.format(names);
  if (names.length <= 1) return names[0] ?? "";
  if (names.length === 2) return `${names[0]} and ${names[1]}`;
  return `${names.slice(0, -1).join(", ")}, and ${names[names.length - 1]}`;
}

export function renderSessionHere(opts: SessionHereOptions): HTMLElement | null {
  const faces = opts.people.filter((p) => p.person !== opts.selfPersonId);
  const others = faces.length;
  if (others <= 0) return null;

  const named = faces.slice(0, NAMED_LIMIT).map((p) => p.name);
  const rest = others - named.length;
  const listText =
    rest > 0 ? formatNames([...named, MSG.hereMore(rest)]) : formatNames(named);
  const label = MSG.hereNamed(listText, others);

  const btn = el("button", {
    className: "pgc-here",
    attrs: {
      type: "button",
      "aria-label": label,
      title: label,
    },
    dataset: { codingHere: String(others) },
  });

  if (opts.narrow) {
    btn.appendChild(
      el("span", {
        className: "pgc-here-count",
        dataset: { codingHereCount: "" },
        children: [createIcon("people"), el("span", { text: String(others) })],
      })
    );
  } else {
    const shown = faces.slice(0, SHOWN_INITIALS);
    const wideExtra = others - shown.length;
    shown.forEach((p, idx) => {
      btn.appendChild(
        el("span", {
          className: idx === SHOWN_INITIALS - 1 ? "pgc-here-initial pgc-here-last" : "pgc-here-initial",
          text: initialsOf(p.name),
          attrs: { title: p.name },
        })
      );
    });
    if (wideExtra > 0) {
      btn.appendChild(el("span", { className: "pgc-here-more", text: `+${wideExtra}` }));
    }
  }

  btn.addEventListener("click", () => {
    if (opts.onOpenShare) {
      opts.onOpenShare(opts.session, opts.people);
      return;
    }
    const existing = document.querySelector(`[data-coding-here-sheet="${opts.session}"]`);
    if (existing) {
      existing.remove();
      return;
    }
    const sheet = renderHereShareSheet(opts.session, opts.people, opts.selfPersonId, opts.shell);
    document.body.appendChild(sheet);
  });

  return btn;
}

function renderHereShareSheet(
  session: SessionId,
  people: readonly PresentPerson[],
  selfPersonId?: string,
  shell?: CodingShellLike
): HTMLElement {
  const backdrop = el("div", {
    className: "pgc-dialog-backdrop",
    dataset: { codingHereSheet: session },
  });
  const close = () => backdrop.remove();
  backdrop.addEventListener("click", (ev) => {
    if (ev.target === backdrop) close();
  });

  const panel = el("div", {
    className: "pgc-dialog",
    attrs: { role: "dialog", "aria-modal": "true", "aria-label": MSG.hereShare },
  });
  const head = el("div", {
    className: "pgc-dialog-head",
    children: [
      el("h3", { className: "pgc-dialog-title", text: MSG.hereShare }),
      el("button", {
        className: "pgc-icon-btn",
        attrs: { type: "button", "aria-label": MSG.close },
        children: [createIcon("close")],
      }),
    ],
  });
  head.querySelector("button")?.addEventListener("click", close);

  const list = el("ul", { className: "pgc-here-list" });
  for (const person of people) {
    const isYou = person.person === selfPersonId;
    list.appendChild(
      el("li", {
        className: "pgc-here-person",
        children: [
          el("span", { className: "pgc-here-initial", text: initialsOf(person.name) }),
          el("span", { className: "pgc-here-name", text: isYou ? `${person.name} (${MSG.you})` : person.name }),
          el("span", { className: "pgc-badge", text: "here" }),
        ],
      })
    );
  }

  const footer = el("div", { className: "pgc-dialog-actions" });
  if (shell?.createRemoteInvite) {
    const status = el("div", { className: "pgc-muted" });
    const inviteBtn = el("button", {
      className: "pgc-btn pgc-btn-primary",
      attrs: { type: "button" },
      text: MSG.createInvite,
    });
    inviteBtn.addEventListener("click", async () => {
      if (inviteBtn.disabled) return;
      inviteBtn.disabled = true;
      try {
        const res = await shell.createRemoteInvite?.({ workspace: session, role: "member" });
        status.textContent = res?.url ? `Invite created: ${res.url}` : "Invite created.";
      } catch (err: any) {
        status.textContent = String(err?.message || err || "Invite failed.");
      } finally {
        inviteBtn.disabled = false;
      }
    });
    panel.append(head, list, status);
    footer.appendChild(inviteBtn);
  } else {
    panel.append(head, list);
  }

  const closeBtn = el("button", {
    className: "pgc-btn pgc-btn-ghost",
    attrs: { type: "button" },
    text: MSG.close,
  });
  closeBtn.addEventListener("click", close);
  footer.appendChild(closeBtn);
  panel.appendChild(footer);
  backdrop.appendChild(panel);
  return backdrop;
}
