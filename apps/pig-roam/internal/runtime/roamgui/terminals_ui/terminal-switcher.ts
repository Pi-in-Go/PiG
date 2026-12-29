// Port of upstream apps/p4/plugins/terminals/terminal-switcher.tsx.
// Phone/narrow switcher dropdown at the top of the Terminals pane showing active
// terminal name, unseen-others marker, menu of all terminals, kill/remove, and New items.

import { createGlyph, el, setBoolAttr } from "./dom-utils.ts";
import { formatLocationWords, MESSAGES } from "./messages.ts";
import { createNewMenuGroup } from "./new-terminal.ts";
import type { TerminalListProps } from "./terminal-list.ts";
import { createTerminalMarkIcon, createUnseenMarker } from "./terminal-mark.ts";

export function createTerminalSwitcher(props: TerminalListProps): HTMLElement {
  const { controls, rows, screens, shown, unseen, nameCache } = props;
  const names = nameCache.resolve(rows, screens);

  const wrap = el("div", "pgt-switcher-wrap");
  const trigger = el("button", "pgt-switcher", {
    type: "button",
    "aria-haspopup": "menu",
    "aria-expanded": "false",
    "data-terminals-switcher": shown.terminal,
  });

  const shownBox = el("span", "pgt-shown");
  const shownIcon = el("span", "pgt-shown-icon");
  shownIcon.append(createTerminalMarkIcon(shown));
  const shownLabel = el("span", "pgt-shown-label");
  shownLabel.textContent = names.get(shown.terminal) ?? MESSAGES.untitled(shown.number);
  shownBox.append(shownIcon, shownLabel);
  if (unseen.size > 0) {
    shownBox.append(createUnseenMarker(MESSAGES.unseenOthers));
  }
  trigger.append(shownBox, createGlyph("▾", "pgt-chevron"));

  const menu = el("div", "pgt-menu pgt-menu-start", {
    role: "menu",
    "data-terminals-menu": "",
    hidden: true,
  });

  const closeMenu = () => {
    menu.hidden = true;
    trigger.setAttribute("aria-expanded", "false");
  };

  // On the wrap: the focus stays on the trigger when it opens the menu.
  wrap.addEventListener("keydown", (ev) => {
    if ((ev as KeyboardEvent).key === "Escape" && !menu.hidden) {
      ev.stopPropagation();
      closeMenu();
      trigger.focus();
    }
  });

  trigger.addEventListener("click", (ev) => {
    ev.stopPropagation();
    const open = menu.hidden;
    menu.hidden = !open;
    trigger.setAttribute("aria-expanded", String(open));
  });

  const groupLabel = el("div", "pgt-menu-group-label");
  groupLabel.textContent = MESSAGES.terminals;
  menu.append(groupLabel);

  for (const row of rows) {
    const isCurrent = row.terminal === shown.terminal;
    const isUnseen = unseen.has(row.terminal);
    const isEnded = row.run.kind === "ended";
    const machineName = controls.machines.find((m) => m.machine === row.location.machine)?.name;
    const where = formatLocationWords(machineName, row.location.folder || row.cwd, controls.home);
    const subText = isEnded
      ? row.run.exitCode === null
        ? MESSAGES.endedShort
        : MESSAGES.exitedShort(row.run.exitCode)
      : isUnseen
        ? MESSAGES.unseen
        : where?.text ?? "";

    const item = el("button", "pgt-menu-item", {
      type: "button",
      role: "menuitem",
      "data-terminals-item": row.terminal,
      "aria-current": isCurrent ? "true" : undefined,
    });
    setBoolAttr(item, "data-current", isCurrent);
    setBoolAttr(item, "data-terminals-ended", isEnded);
    setBoolAttr(item, "data-terminals-unseen", isUnseen);

    const icon = el("span", "pgt-row-icon");
    icon.append(createTerminalMarkIcon(row));
    item.append(icon);

    const textWrap = el("span", "pgt-item-text");
    const itemLabel = el("span", "pgt-item-label");
    itemLabel.textContent = names.get(row.terminal) ?? MESSAGES.untitled(row.number);
    textWrap.append(itemLabel);

    if (isUnseen) {
      textWrap.append(createUnseenMarker(MESSAGES.unseen));
    }
    if (row.opener.kind === "agent") {
      const agent = el("span", "pgt-agent-badge", {
        role: "img",
        "aria-label": MESSAGES.byAgent,
        title: MESSAGES.byAgent,
      });
      agent.textContent = "🤖";
      textWrap.append(agent);
    }

    const sub = el("span", "pgt-item-sub", {
      title: row.run.kind === "running" ? where?.full : undefined,
    });
    sub.textContent = subText;
    textWrap.append(sub);
    item.append(textWrap);

    if (isCurrent) {
      item.append(createGlyph("✓", "pgt-check"));
    }

    item.addEventListener("click", () => {
      closeMenu();
      trigger.focus();
      controls.show(row.terminal);
    });
    menu.append(item);
  }

  const killItem = el("button", "pgt-menu-item", {
    type: "button",
    role: "menuitem",
    "data-terminals-kill": shown.terminal,
    disabled: controls.pending,
  });
  killItem.append(createGlyph("×", "pgt-row-icon"));
  const killLabel = el("span", "pgt-item-label");
  killLabel.textContent =
    shown.run.kind === "ended"
      ? MESSAGES.remove(shown.number)
      : MESSAGES.kill(shown.number);
  killItem.append(killLabel);
  killItem.addEventListener("click", () => {
    closeMenu();
    trigger.focus();
    controls.kill(shown);
  });
  menu.append(killItem);

  menu.append(el("div", "pgt-menu-sep", { role: "separator" }));
  menu.append(createNewMenuGroup(controls, closeMenu));

  wrap.append(trigger, menu);
  return wrap;
}
