// Port of apps/p4/plugins/chrome/phone-bar.tsx
// Responsive <48rem top bar with AppSwitcher, View sheet trigger (when TopBarSlot filled),
// compact Plugins chip, connection badge, and Account sheet trigger.
// Synchronizes mutually exclusive sheets, aria-expanded states, and TopBarSlot lifecycle.

import { createAppSwitcher } from "./app-switcher.ts";
import { createConnectionBadge, createPluginsChip } from "./chrome-menu.ts";
import { createAccountSheet, createViewSheet, type SheetFrameHandle } from "./page-sheets.ts";
import { createPersonInitial } from "./person-initial.ts";
import type { TopBarSlotController } from "./top-bar-slot.ts";
import {
  type ChipState,
  type ConnectionStatus,
  type MeIdentity,
  type PageShown,
  type SwitcherEntry,
  type Translator,
  el,
  makeTranslator,
} from "./types.ts";

export interface PhoneBarOptions {
  page: PageShown;
  entries: SwitcherEntry[];
  chip: ChipState;
  connection?: ConnectionStatus;
  me?: MeIdentity;
  shownKey?: string;
  compact?: boolean;
  slotController: TopBarSlotController;
  sheetHost?: HTMLElement;
  t?: Translator;
  onNavigate?: (path: string, appId?: string) => void;
  onOpenPlugins?: () => void;
  onOpenAccountModal?: () => void;
  onSignOut?: () => Promise<void> | void;
}

export interface PhoneBarHandle {
  element: HTMLElement;
  setShownKey(nextKey: string | undefined): void;
  update(patch: Partial<Pick<PhoneBarOptions, "chip" | "connection" | "page">>): void;
  dispose(): void;
}

export function createPhoneBar(opts: PhoneBarOptions): PhoneBarHandle {
  const t = opts.t ?? makeTranslator("en");
  let shownKey = opts.shownKey;
  let chip = opts.chip;
  let connection = opts.connection;
  let page = opts.page;
  let viewSheet: SheetFrameHandle | null = null;
  let accountSheet: SheetFrameHandle | null = null;
  let askedOnShown: string | undefined = undefined;
  let accountBtn: HTMLButtonElement | null = null;

  const bar = el("header", {
    className: opts.compact ? "pg-cs-phone-bar pg-cs-phone-bar-compact" : "pg-cs-phone-bar",
    attrs: {
      "data-top-bar": "phone",
      "data-phone-compact": opts.compact ? "true" : undefined,
    },
  });
  const identity = el("div", { className: "pg-cs-phone-identity" });
  const switcher = createAppSwitcher({
    page,
    entries: opts.entries,
    t,
    onNavigate: opts.onNavigate,
  });
  identity.appendChild(switcher.element);

  const actions = el("div", { className: "pg-cs-phone-actions" });

  const viewBtn = el("button", {
    className: "pg-cs-icon-btn pg-cs-touch",
    text: "⊞",
    attrs: {
      type: "button",
      "aria-label": t("view"),
      "aria-expanded": "false",
      "aria-haspopup": "dialog",
      "data-view-button": "",
    },
  });

  function closeViewSheet() {
    if (viewSheet) {
      viewSheet.close();
      viewSheet = null;
    }
    askedOnShown = undefined;
    viewBtn.setAttribute("aria-expanded", "false");
  }

  function closeAccountSheet() {
    if (accountSheet) {
      accountSheet.close();
      accountSheet = null;
    }
    accountBtn?.setAttribute("aria-expanded", "false");
  }

  viewBtn.addEventListener("click", () => {
    const host = opts.sheetHost ?? (typeof document !== "undefined" ? document.body : null);
    if (!host) return;
    if (viewSheet) {
      closeViewSheet();
      return;
    }
    // Sheets are mutually exclusive on narrow viewports.
    closeAccountSheet();
    askedOnShown = shownKey;
    viewSheet = createViewSheet({
      t,
      onSlot: (target) => opts.slotController.setTarget(target),
      onClose: () => {
        viewSheet = null;
        askedOnShown = undefined;
        viewBtn.setAttribute("aria-expanded", "false");
      },
    });
    viewBtn.setAttribute("aria-expanded", "true");
    host.appendChild(viewSheet.element);
  });

  const statusSlot = el("span", { className: "pg-cs-phone-actions", attrs: { "data-phone-status": "" } });

  function syncAccountLabel() {
    if (!accountBtn) return;
    const parts = [t("account")];
    if (chip.kind === "failed") parts.push(t("applyFailedShort"));
    else if (chip.kind === "restart") parts.push(t("restartShort"));
    else if (chip.kind === "changed" && chip.count) parts.push(`${chip.count} changes`);
    if (connection?.kind === "offline") parts.push(t("offline"));
    else if (connection?.kind === "connecting") parts.push(t("connecting"));
    accountBtn.setAttribute("aria-label", parts.join(", "));
  }

  function renderStatusBadges() {
    const badgeNodes: HTMLElement[] = [];
    const nextChip = createPluginsChip(chip, { compact: true, t, onClick: opts.onOpenPlugins });
    if (nextChip) badgeNodes.push(nextChip);
    const nextConn = createConnectionBadge(connection, t);
    if (nextConn) badgeNodes.push(nextConn);
    statusSlot.replaceChildren(...badgeNodes);
    syncAccountLabel();
  }

  function syncViewButton() {
    const filled = opts.slotController.isFilled();
    viewBtn.classList.toggle("pg-cs-hidden", !filled);
    viewBtn.setAttribute("aria-hidden", filled ? "false" : "true");
    if (!filled && viewSheet) {
      closeViewSheet();
    }
  }

  actions.appendChild(viewBtn);
  actions.appendChild(statusSlot);

  if (opts.me?.kind === "person") {
    accountBtn = el("button", {
      className: "pg-cs-icon-btn pg-cs-touch",
      attrs: {
        type: "button",
        "aria-label": t("account"),
        "aria-expanded": "false",
        "aria-haspopup": "dialog",
        "data-account-menu": "",
      },
    });
    accountBtn.appendChild(createPersonInitial(opts.me.name));
    accountBtn.addEventListener("click", () => {
      const host = opts.sheetHost ?? (typeof document !== "undefined" ? document.body : null);
      if (!host) return;
      if (accountSheet) {
        closeAccountSheet();
        return;
      }
      closeViewSheet();
      accountSheet = createAccountSheet({
        me: opts.me,
        chip,
        connection,
        t,
        onClose: () => {
          accountSheet = null;
          accountBtn?.setAttribute("aria-expanded", "false");
        },
        onNavigate: (path, appId) => {
          closeAccountSheet();
          if (appId === "me" && opts.onOpenAccountModal) {
            opts.onOpenAccountModal();
            return;
          }
          opts.onNavigate?.(path, appId);
        },
        onOpenPlugins: () => {
          closeAccountSheet();
          opts.onOpenPlugins?.();
        },
        onSignOut: opts.onSignOut,
      });
      accountBtn?.setAttribute("aria-expanded", "true");
      host.appendChild(accountSheet.element);
    });
    actions.appendChild(accountBtn);
  }

  renderStatusBadges();

  bar.appendChild(identity);
  bar.appendChild(actions);

  const unsub = opts.slotController.subscribe(() => syncViewButton());
  syncViewButton();

  return {
    element: bar,
    setShownKey(nextKey: string | undefined) {
      shownKey = nextKey;
      if (viewSheet && askedOnShown !== nextKey) {
        closeViewSheet();
      }
    },
    update(patch) {
      if (patch.chip !== undefined) chip = patch.chip;
      if (patch.connection !== undefined) connection = patch.connection;
      if (patch.page !== undefined) page = patch.page;
      renderStatusBadges();
    },
    dispose() {
      unsub();
      closeViewSheet();
      closeAccountSheet();
    },
  };
}
