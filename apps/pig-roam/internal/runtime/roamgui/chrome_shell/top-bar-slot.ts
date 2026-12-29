// Port of apps/p4/plugins/chrome/top-bar-slot.tsx
// Manages slot registration for the phone View sheet's "This tab" section.

export interface TopBarSlotController {
  mount(node: HTMLElement, opts?: { hosted?: boolean }): () => void;
  isFilled(): boolean;
  setTarget(target: HTMLElement | null): void;
  subscribe(listener: (filled: boolean) => void): () => void;
}

export function createTopBarSlotController(): TopBarSlotController {
  const nodes = new Set<HTMLElement>();
  const listeners = new Set<(filled: boolean) => void>();
  let target: HTMLElement | null = null;

  function notify() {
    const filled = nodes.size > 0;
    for (const fn of [...listeners]) fn(filled);
  }

  function syncTarget() {
    if (!target) return;
    target.replaceChildren(...Array.from(nodes));
  }

  return {
    mount(node: HTMLElement, opts?: { hosted?: boolean }) {
      if (opts?.hosted) return () => {};
      nodes.add(node);
      if (target) target.appendChild(node);
      notify();
      return () => {
        if (!nodes.delete(node)) return;
        node.remove();
        notify();
      };
    },
    isFilled() {
      return nodes.size > 0;
    },
    setTarget(next: HTMLElement | null) {
      target = next;
      syncTarget();
    },
    subscribe(listener: (filled: boolean) => void) {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
  };
}
