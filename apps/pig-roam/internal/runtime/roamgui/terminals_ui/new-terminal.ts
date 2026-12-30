// Port of upstream apps/p4/plugins/terminals/new-terminal.tsx.
// Split "+" button opening a terminal where the session works, plus dropdown menu
// offering other available machines when configured.

import { createGlyph, el } from "./dom-utils.ts";
import { formatLocationWords, MESSAGES } from "./messages.ts";
import { createPaneButton, createPaneIconButton } from "./pane-button.ts";
import type { MachineRow, PaneControls } from "./types.ts";

export function otherMachines(controls: PaneControls): readonly MachineRow[] {
  if (!controls.machines || controls.machines.length === 0) return [];
  return controls.machines.filter((m) => m.machine !== controls.sessionMachine);
}

export function hereWords(controls: PaneControls): { text: string; full: string } | undefined {
  if (controls.where.kind !== "somewhere") return undefined;
  const machine = controls.machines.find((m) => m.machine === controls.where.machine)?.name;
  return formatLocationWords(controls.where.label || machine, controls.where.cwd, controls.home);
}

export function createMachineMenuItems(
  controls: PaneControls,
  onPick?: () => void,
): HTMLElement[] {
  return otherMachines(controls).map((machine) => {
    const words = formatLocationWords(machine.name, machine.home || "~");
    const item = el("button", "pgt-menu-item", {
      type: "button",
      role: "menuitem",
      "data-terminals-new-at": machine.machine,
      disabled: controls.pending || machine.status === "unavailable",
      title: words?.full ?? machine.name,
    });
    item.append(createGlyph("+", "pgt-row-icon"));
    const label = el("span", "pgt-item-label");
    label.textContent = words?.text ?? machine.name;
    item.append(label);
    item.addEventListener("click", () => {
      onPick?.();
      controls.open({ kind: "machine", machine: machine.machine });
    });
    return item;
  });
}

export function createNewMenuGroup(
  controls: PaneControls,
  onPick?: () => void,
): HTMLElement {
  const group = el("div", "pgt-menu-group", { role: "group" });
  const heading = el("div", "pgt-menu-group-label");
  heading.textContent = MESSAGES.newTerminal;
  group.append(heading);

  const here = hereWords(controls);
  if (here && controls.where.kind === "somewhere") {
    const sessionItem = el("button", "pgt-menu-item", {
      type: "button",
      role: "menuitem",
      "data-terminals-new-at": "session",
      disabled: controls.pending,
      title: here.full,
    });
    sessionItem.append(createGlyph("+", "pgt-row-icon"));
    const label = el("span", "pgt-item-label");
    label.textContent = here.text;
    sessionItem.append(label);
    sessionItem.addEventListener("click", () => {
      onPick?.();
      controls.open({ kind: "session" });
    });
    group.append(sessionItem);
  }

  for (const item of createMachineMenuItems(controls, onPick)) {
    group.append(item);
  }
  return group;
}

export function createNewButton(controls: PaneControls): HTMLElement {
  const wrap = el("span", "pgt-split");
  const here = hereWords(controls);
  const others = otherMachines(controls);
  const disabled =
    controls.pending ||
    controls.where.kind === "loading" ||
    controls.where.kind === "disabled";

  if (controls.where.kind !== "nowhere") {
    const label = here
      ? MESSAGES.newTerminalAt(here.text)
      : controls.where.kind === "disabled"
        ? controls.where.reason
        : MESSAGES.newTerminal;
    const addBtn = createPaneButton({
      label,
      icon: "add",
      disabled,
      narrow: controls.narrow,
      data: { "data-terminals-new": "" },
      onClick: () => controls.open({ kind: "session" }),
    });
    wrap.append(addBtn);
  }

  if (others.length > 0) {
    const menu = el("div", "pgt-menu", {
      role: "menu",
      "data-terminals-new-menu": "",
      hidden: true,
    });
    const toggle = () => {
      const open = menu.hidden;
      menu.hidden = !open;
      chevron.setAttribute("aria-expanded", String(open));
    };
    const chevron = createPaneIconButton({
      label: MESSAGES.newTerminalOn,
      glyph: "▾",
      disabled: controls.pending,
      narrow: controls.narrow,
      data: {
        "data-terminals-new-on": "",
        "aria-haspopup": "menu",
        "aria-expanded": "false",
      },
      onClick: (ev) => {
        ev.stopPropagation();
        toggle();
      },
    });
    wrap.addEventListener("keydown", (ev) => {
      if ((ev as KeyboardEvent).key === "Escape" && !menu.hidden) {
        ev.stopPropagation();
        menu.hidden = true;
        chevron.setAttribute("aria-expanded", "false");
        chevron.focus();
      }
    });
    menu.append(createNewMenuGroup(controls, () => {
      menu.hidden = true;
      chevron.setAttribute("aria-expanded", "false");
    }));
    wrap.append(chevron, menu);
  }

  return wrap;
}
