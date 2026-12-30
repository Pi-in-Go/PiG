// SPDX-License-Identifier: MIT
// Closing a menu or popover the way a person expects: a press anywhere else, or Escape wherever the focus is.

function within(node: Node, inner: unknown): boolean {
  for (let cur = inner as Node | null; cur; cur = cur.parentNode) if (cur === node) return true;
  return false;
}

/**
 * Calls `close` on a press outside `anchor` (which holds both the trigger and the popup) or `popup`, and on Escape,
 * after which the focus returns to `trigger`. Answers what stops listening, to be called when the popup closes; a popup
 * the page dropped stops by itself at the next press or key.
 */
export function dismissable(popup: HTMLElement, anchor: HTMLElement, trigger: HTMLElement, close: () => void): () => void {
  if (typeof document.addEventListener !== "function") return () => {};
  const stop = () => {
    document.removeEventListener("pointerdown", onPress, true);
    document.removeEventListener("keydown", onKey);
  };
  const onPress = (ev: Event) => {
    if (!popup.isConnected) stop();
    else if (!within(popup, ev.target) && !within(anchor, ev.target)) close();
  };
  const onKey = (ev: KeyboardEvent) => {
    if (!popup.isConnected) {
      stop();
      return;
    }
    if (ev.key !== "Escape" || ev.defaultPrevented) return;
    ev.preventDefault();
    close();
    trigger.focus?.();
  };
  document.addEventListener("pointerdown", onPress, true);
  document.addEventListener("keydown", onKey);
  return stop;
}
