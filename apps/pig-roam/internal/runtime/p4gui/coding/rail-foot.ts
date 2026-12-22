// Port of apps/p4/plugins/coding/rail-foot.tsx.
// Rail footer: Inbox trigger, three-state things switch, active account badge, and root Settings gear.

import { el, iconButton, initialsOf } from "./dom.ts";
import { renderRailInboxButton } from "./rail-inbox.ts";
import { renderThingsSwitchButton } from "./rail-switches.ts";
import { MSG, type RailThings, type WorkspaceId } from "./types.ts";

export interface RailFootOptions {
  root: WorkspaceId;
  rootName: string;
  accountName?: string;
  settingsOpen: boolean;
  compact?: boolean;
  inboxCount?: number;
  inboxOpen?: boolean;
  inboxDisabled?: boolean;
  things?: RailThings;
  onOpenInbox?: () => void;
  onChangeThings?: (next: RailThings) => void;
  onOpenSettings: () => void;
}

export function renderRailFoot(opts: RailFootOptions): HTMLElement {
  const accountLabel = opts.accountName || "Owner";
  const foot = el("div", {
    className: opts.compact ? "pgc-rail-foot pgc-rail-foot-compact" : "pgc-rail-foot",
    dataset: { codingRailFoot: "" },
  });

  if (opts.onOpenInbox) {
    foot.appendChild(
      renderRailInboxButton({
        count: opts.inboxCount,
        open: Boolean(opts.inboxOpen),
        compact: opts.compact,
        disabled: opts.inboxDisabled,
        onClick: opts.onOpenInbox,
      })
    );
  }

  const controls = el("div", {
    className: opts.compact ? "pgc-rail-foot-row pgc-rail-foot-row-compact" : "pgc-rail-foot-row",
  });

  const account = el("div", {
    className: "pgc-account",
    attrs: { title: accountLabel },
    dataset: { codingAccount: "" },
    children: [
      el("span", { className: "pgc-account-initial", text: initialsOf(accountLabel) }),
      opts.compact ? null : el("span", { className: "pgc-account-name", text: accountLabel }),
    ],
  });

  const actions = el("div", {
    className: opts.compact ? "pgc-rail-foot-actions pgc-rail-foot-actions-compact" : "pgc-rail-foot-actions",
  });

  if (opts.things && opts.onChangeThings) {
    actions.appendChild(
      renderThingsSwitchButton({
        value: opts.things,
        onChange: opts.onChangeThings,
      })
    );
  }

  const gear = iconButton({
    icon: "settings",
    label: MSG.settingsOf(opts.rootName || "Global"),
    className: "pgc-gear",
    pressed: opts.settingsOpen,
    attrs: { "data-coding-pi-settings": opts.settingsOpen ? "on" : "off" },
    onClick: () => opts.onOpenSettings(),
  });
  actions.appendChild(gear);

  controls.append(account, actions);
  foot.appendChild(controls);
  return foot;
}
