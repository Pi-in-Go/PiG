// Port of apps/p4/plugins/coding/session-strip.tsx.
// One-view-at-a-time strip for narrow viewports and tab switching. Keeps transcript mounted with `hidden`.

import { createIcon, el } from "./dom.ts";
import { MSG, type SessionPane } from "./types.ts";

export const TRANSCRIPT_PANE_ID = "transcript";

export interface SessionStripOptions {
  panes: readonly SessionPane[];
  focused: string;
  onFocus: (paneId: string) => void;
  onClose: (paneId: string) => void;
  end?: HTMLElement | null;
  addControl?: HTMLElement | null;
}

export function renderSessionStrip(opts: SessionStripOptions): HTMLElement {
  const byId = new Map(opts.panes.map((p) => [p.pane, p]));
  const chat = byId.get(TRANSCRIPT_PANE_ID) || opts.panes[0];
  const others = opts.panes.filter((p) => p !== chat);
  const shown = byId.get(opts.focused) || chat;

  const root = el("div", { className: "pgc-strip-form", dataset: { codingStripForm: "" } });

  const showStrip = opts.panes.length > 1 || Boolean(opts.end) || Boolean(opts.addControl);
  if (showStrip) {
    const strip = el("div", { className: "pgc-strip", dataset: { codingStrip: "" } });
    const tabs = el("div", {
      className: "pgc-strip-tabs",
      attrs: { role: "tablist", "aria-label": MSG.views },
    });

    const makeChip = (pane: SessionPane): HTMLElement => {
      const active = pane === shown;
      const chip = el("div", {
        className: pane === chat ? "pgc-chip" : "pgc-chip pgc-view-chip",
        dataset: {
          codingChip: pane.pane,
          ...(active ? { active: "" } : {}),
        },
      });
      const tabBtn = el("button", {
        className: "pgc-chip-tab",
        attrs: {
          type: "button",
          role: "tab",
          "aria-selected": String(active),
          title: pane.title,
        },
        text: pane.title,
      });
      tabBtn.addEventListener("click", () => opts.onFocus(pane.pane));
      chip.appendChild(tabBtn);

      if (pane.unseen) {
        chip.appendChild(
          el("span", {
            className: "pgc-unseen-dot",
            attrs: { role: "img", "aria-label": MSG.unseen },
            dataset: { codingUnseen: pane.pane },
          })
        );
      }

      if (pane.closable) {
        const rm = el("button", {
          className: "pgc-chip-remove",
          attrs: { type: "button", "aria-label": MSG.closeView(pane.title) },
          dataset: { codingChipClose: pane.pane },
          children: [createIcon("close")],
        });
        rm.addEventListener("click", (ev) => {
          ev.stopPropagation();
          opts.onClose(pane.pane);
        });
        chip.appendChild(rm);
      }
      return chip;
    };

    if (chat) tabs.appendChild(makeChip(chat));
    const viewsRow = el("div", {
      className: "pgc-strip-views",
      dataset: { codingStripViews: "" },
    });
    for (const p of others) {
      viewsRow.appendChild(makeChip(p));
    }
    tabs.appendChild(viewsRow);
    if (opts.addControl) tabs.appendChild(opts.addControl);
    strip.appendChild(tabs);
    if (opts.end) strip.appendChild(opts.end);
    root.appendChild(strip);
  }

  if (chat) {
    const chatBody = el("div", {
      className: "pgc-strip-body",
      dataset: { codingStripBody: chat.pane },
      children: [chat.render()],
    });
    if (shown !== chat) {
      chatBody.hidden = true;
      chatBody.setAttribute("hidden", "");
    }
    root.appendChild(chatBody);
  }

  if (shown && shown !== chat) {
    const activeBody = el("div", {
      className: "pgc-strip-body",
      dataset: { codingStripBody: shown.pane },
      children: [shown.render()],
    });
    root.appendChild(activeBody);
  }

  return root;
}
