// Port of upstream apps/p4/plugins/terminals/empty-pane.tsx.
// The pane without a terminal: the terminal icon over what the pane says, New terminal, and "On another machine…" with
// another machine to open on. Where New opens is the footer's, as a terminal's place is.

import { createIcon, el, setBoolAttr } from "./dom-utils.ts";
import { MESSAGES } from "./messages.ts";
import { createMachineMenuItems, otherMachines } from "./new-terminal.ts";
import type { PaneControls } from "./types.ts";

export function createEmptyPane(controls: PaneControls): HTMLElement {
  const nowhere = controls.where.kind === "nowhere";
  const disabledRemote = controls.where.kind === "disabled";
  const others = otherMachines(controls);

  const root = el("div", "pgt-empty", {
    "data-terminals-empty": !nowhere && !disabledRemote ? "" : undefined,
    "data-terminals-nowhere": nowhere ? "" : undefined,
    "data-terminals-disabled": disabledRemote ? "" : undefined,
  });

  const illustration = el("span", "pgt-empty-icon");
  illustration.append(createIcon("terminal"));
  const copy = el("div", "pgt-empty-copy");
  const title = el("h3", "pgt-empty-title");
  if (disabledRemote && controls.where.kind === "disabled") {
    title.textContent = controls.where.reason || MESSAGES.remoteDisabled;
  } else if (nowhere) {
    title.textContent = MESSAGES.nowhere;
  } else {
    title.textContent = MESSAGES.empty;
  }
  copy.append(title);

  if (disabledRemote) {
    const sub = el("div", "pgt-faded", { "data-terminals-remote-reason": "" });
    sub.textContent = MESSAGES.remoteDisabled;
    copy.append(sub);
  }

  root.append(illustration, copy);

  const actions = el("div", "pgt-empty-actions");
  if (!nowhere) {
    const btn = el("button", "pgt-btn pgt-btn-primary pgt-wide", {
      type: "button",
      "data-terminals-new": "",
      disabled: controls.pending || controls.where.kind === "loading" || disabledRemote,
    });
    setBoolAttr(btn, "data-narrow", controls.narrow);
    const label = el("span");
    label.textContent = MESSAGES.newTerminal;
    btn.append(createIcon("add"), label);
    btn.addEventListener("click", () => controls.open({ kind: "session" }));
    actions.append(btn);
  }

  if (others.length > 0) {
    const menu = el("div", "pgt-menu", {
      role: "menu",
      "data-terminals-new-menu": "",
      hidden: true,
    });
    const elsewhereBtn = el("button", "pgt-btn pgt-btn-ghost pgt-wide", {
      type: "button",
      "data-terminals-elsewhere": "",
      disabled: controls.pending,
      "aria-haspopup": "menu",
      "aria-expanded": "false",
    });
    setBoolAttr(elsewhereBtn, "data-narrow", controls.narrow);
    elsewhereBtn.textContent = MESSAGES.newElsewhere;
    elsewhereBtn.addEventListener("click", (ev) => {
      ev.stopPropagation();
      const open = menu.hidden;
      menu.hidden = !open;
      elsewhereBtn.setAttribute("aria-expanded", String(open));
    });
    actions.addEventListener("keydown", (ev) => {
      if ((ev as KeyboardEvent).key === "Escape" && !menu.hidden) {
        ev.stopPropagation();
        menu.hidden = true;
        elsewhereBtn.setAttribute("aria-expanded", "false");
        elsewhereBtn.focus();
      }
    });
    for (const item of createMachineMenuItems(controls, () => {
      menu.hidden = true;
      elsewhereBtn.setAttribute("aria-expanded", "false");
    })) {
      menu.append(item);
    }
    actions.append(elsewhereBtn, menu);
  }

  root.append(actions);
  return root;
}
