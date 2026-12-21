// Pure DOM port of apps/p4/plugins/things/confirm-popover.tsx.
// Anchored accessible confirmation popover for inline row actions.
// Strict CSP: zero HTML string sinks, zero inline styling attributes.
import { type DataAttrs, el, makeErrorLine, setErrorLine } from "./types.ts";

export interface ConfirmPopoverProps {
  readonly trigger: HTMLButtonElement;
  readonly title: string;
  readonly text: string | Node;
  readonly act: string;
  readonly cancelText?: string;
  readonly danger?: boolean;
  readonly data?: DataAttrs;
  readonly onConfirm: (signal: AbortSignal) => Promise<unknown> | void;
  readonly onOpenChange?: (open: boolean) => void;
}

export interface ConfirmPopoverHandle {
  readonly element: HTMLElement;
  readonly trigger: HTMLButtonElement;
  readonly isOpen: () => boolean;
  readonly open: () => void;
  readonly close: (force?: boolean) => void;
  readonly destroy: () => void;
}

let popoverSeq = 1;

/**
 * Wraps `trigger` in an anchored popover wrapper and opens an accessible inline
 * confirmation dialog beside it. Focus moves to Cancel on open and returns to
 * `trigger` on close (unless detached or focus moved elsewhere).
 * While `onConfirm` is running, Cancel/Escape/outside clicks are refused;
 * calling `close(true)` or `destroy()` aborts the pending AbortController.
 */
export function ConfirmPopover({
  trigger,
  title,
  text,
  act,
  cancelText = "Cancel",
  danger = true,
  data,
  onConfirm,
  onOpenChange,
}: ConfirmPopoverProps): ConfirmPopoverHandle {
  const wrap = el("span", { className: "pt-confirm-popover-wrap" });
  const dialogId = `pt-cp-${popoverSeq++}`;
  const titleId = `${dialogId}-title`;
  const descId = `${dialogId}-desc`;

  trigger.setAttribute("aria-haspopup", "dialog");
  trigger.setAttribute("aria-expanded", "false");
  trigger.setAttribute("aria-controls", dialogId);
  wrap.appendChild(trigger);

  let popup: HTMLElement | null = null;
  let runningAbort: AbortController | null = null;
  let pending = false;

  const returnFocus = (frame: HTMLElement | null) => {
    if (!trigger.isConnected) return;
    const active = document.activeElement as HTMLElement | null;
    const movedOn =
      active !== null &&
      active !== document.body &&
      active !== trigger &&
      !(frame && typeof frame.contains === "function" && frame.contains(active));
    if (!movedOn && typeof trigger.focus === "function") {
      trigger.focus();
    }
  };

  const onOutsideClick = (ev: Event) => {
    if (!popup || pending) return;
    const target = ev.target as Node | null;
    if (target && wrap.contains?.(target)) return;
    close(false);
  };

  const close = (force = false) => {
    if (!popup) return;
    if (pending && !force) return;
    if (force && runningAbort) {
      runningAbort.abort();
      runningAbort = null;
    }
    const frame = popup;
    popup = null;
    frame.remove();
    document.removeEventListener?.("click", onOutsideClick);
    trigger.setAttribute("aria-expanded", "false");
    onOpenChange?.(false);
    if (!force) returnFocus(frame);
  };

  const open = () => {
    if (popup) return;
    pending = false;

    const errLine = makeErrorLine();
    const cancelBtn = el("button", {
      className: "pt-btn",
      type: "button",
      text: cancelText,
      data: { "data-things-confirm-cancel": "" },
    });
    const goBtn = el("button", {
      className: danger ? "pt-btn pt-btn-danger" : "pt-btn pt-btn-primary",
      type: "button",
      text: act,
      data: { "data-things-confirm-go": "" },
    });

    const titleEl = el("h3", { className: "pt-confirm-popover-title", text: title });
    titleEl.id = titleId;
    const descEl = el("div", { className: "pt-confirm-popover-text" });
    descEl.id = descId;
    if (typeof text === "string") descEl.textContent = text;
    else descEl.appendChild(text);

    const buttons = el("div", { className: "pt-confirm-popover-buttons" }, cancelBtn, goBtn);

    const frame = el(
      "div",
      {
        className: "pt-confirm-popover",
        role: "dialog",
        data: { "data-things-confirm-popover": "", ...(data || {}) },
      },
      titleEl,
      descEl,
      errLine,
      buttons
    );
    frame.id = dialogId;
    frame.setAttribute("aria-modal", "false");
    frame.setAttribute("aria-labelledby", titleId);
    frame.setAttribute("aria-describedby", descId);

    cancelBtn.addEventListener("click", () => close(false));
    goBtn.addEventListener("click", async () => {
      if (runningAbort !== null) return;
      const abort = new AbortController();
      runningAbort = abort;
      pending = true;
      cancelBtn.disabled = true;
      goBtn.disabled = true;
      setErrorLine(errLine);
      try {
        await onConfirm(abort.signal);
        runningAbort = null;
        pending = false;
        close(false);
      } catch (err) {
        runningAbort = null;
        pending = false;
        cancelBtn.disabled = false;
        goBtn.disabled = false;
        if (!abort.signal.aborted) {
          setErrorLine(errLine, err instanceof Error ? err.message : String(err));
        }
      }
    });

    frame.addEventListener("keydown", (ev) => {
      const key = (ev as KeyboardEvent).key;
      if (key === "Escape") {
        ev.preventDefault();
        ev.stopPropagation();
        close(false);
      }
    });

    popup = frame;
    wrap.appendChild(frame);
    trigger.setAttribute("aria-expanded", "true");
    document.addEventListener?.("click", onOutsideClick);
    if (typeof cancelBtn.focus === "function") cancelBtn.focus();
    onOpenChange?.(true);
  };

  const onTriggerClick = (ev: Event) => {
    ev.stopPropagation();
    if (popup) close(false);
    else open();
  };
  trigger.addEventListener("click", onTriggerClick);

  return {
    element: wrap,
    trigger,
    isOpen: () => popup !== null,
    open,
    close,
    destroy: () => {
      trigger.removeEventListener("click", onTriggerClick);
      close(true);
    },
  };
}
