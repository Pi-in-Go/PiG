// Port of apps/p4/plugins/coding/rail-foot-view.tsx.
// The rail's one foot row: the mark (home), Collapse, Inbox, the things switch and Settings. Collapsed, Inbox and
// Settings stand above Expand, and the mark goes last, so the tab order follows what is seen.

import { el, iconButton } from "./dom.ts";
import { renderRailInboxButton } from "./rail-inbox.ts";
import { renderThingsSwitchButton } from "./rail-switches.ts";
import { MSG, type RailThings, type WorkspaceId } from "./types.ts";

export interface RailFootOptions {
  root: WorkspaceId;
  rootName: string;
  settingsOpen: boolean;
  compact?: boolean;
  inboxCount?: number;
  inboxOpen?: boolean;
  inboxDisabled?: boolean;
  things?: RailThings;
  onHome?: () => void;
  onCollapse?: () => void;
  onOpenInbox?: () => void;
  onChangeThings?: (next: RailThings) => void;
  onOpenSettings?: () => void;
}

export function renderRailFoot(opts: RailFootOptions): HTMLElement {
  const compact = Boolean(opts.compact);
  const mark = opts.onHome
    ? el("button", {
        className: "pgc-icon-btn pgc-foot-mark",
        attrs: { type: "button", "aria-label": MSG.home, title: MSG.home },
        dataset: { codingMark: "" },
        children: [el("img", { attrs: { src: "/logo.png", alt: "" } })],
      })
    : null;
  mark?.addEventListener("click", () => opts.onHome?.());
  const collapse = opts.onCollapse
    ? iconButton({
        icon: "sidebar",
        label: compact ? MSG.expandRail : MSG.collapseRail,
        className: "pgc-foot-collapse",
        expanded: !compact,
        attrs: { "data-coding-collapse": "" },
        onClick: () => opts.onCollapse?.(),
      })
    : null;
  const inbox = opts.onOpenInbox
    ? renderRailInboxButton({
        count: opts.inboxCount,
        open: Boolean(opts.inboxOpen),
        disabled: opts.inboxDisabled,
        onClick: opts.onOpenInbox,
      })
    : null;
  const things =
    !compact && opts.things && opts.onChangeThings
      ? renderThingsSwitchButton({ value: opts.things, onChange: opts.onChangeThings })
      : null;
  const gear = opts.onOpenSettings
    ? iconButton({
        icon: "settings",
        label: MSG.settingsOf(opts.rootName || "Global"),
        pressed: opts.settingsOpen,
        attrs: { "data-coding-pi-settings": opts.settingsOpen ? "on" : "off" },
        onClick: () => opts.onOpenSettings?.(),
      })
    : null;
  return el("div", {
    className: compact ? "pgc-rail-foot pgc-rail-foot-compact" : "pgc-rail-foot",
    dataset: { codingRailFoot: "" },
    children: compact ? [inbox, gear, collapse, mark] : [mark, collapse, inbox, things, gear],
  });
}
