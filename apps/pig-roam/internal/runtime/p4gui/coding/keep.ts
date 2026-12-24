// SPDX-License-Identifier: MIT
// Nodes kept from one draw to the next. A view asks for each of its parts by key with the values it was drawn from: the
// same values answer the node already on the page, so a poll that changed nothing builds nothing, and only a part whose
// values changed is built again. A part holding an open menu stays as it is until the menu closes.

const FOCUSABLE = "button, input, select, textarea";

interface Kept {
  sig: readonly unknown[];
  node: HTMLElement;
  used: boolean;
  dispose?: () => void;
}

export interface KeepOptions {
  /** Whether the node must stay as it is for now (it holds an open menu). */
  hold?: (node: HTMLElement) => boolean;
  /** Classes of the scrolling elements inside, whose positions a rebuild carries over. */
  scrollers?: string;
}

/** What a part's builder is told: the node it replaces, and where to leave the part's cleanup. */
export interface Building {
  readonly prev: HTMLElement | undefined;
  onDrop(dispose: () => void): void;
}

export interface Parts {
  /** The node of part `key`, built again only when `sig` differs from the last draw's. */
  keep<T extends HTMLElement>(key: string, sig: readonly unknown[], build: (b: Building) => T, opts?: KeepOptions): T;
  /** A value held as long as the view (which lists are unfolded). */
  state<T>(key: string, make: () => T): T;
  /** Ends a draw: focus and scroll go back where they were, and parts not asked for since the last `finish` are dropped. */
  finish(): void;
  /** Ends a partial draw: focus and scroll only. */
  settle(): void;
  dispose(): void;
}

function sameValues(a: readonly unknown[], b: readonly unknown[]): boolean {
  return a.length === b.length && a.every((v, i) => Object.is(v, b[i]));
}

function holds(node: HTMLElement, inner: Element): boolean {
  for (let cur: Node | null = inner; cur; cur = cur.parentNode) if (cur === node) return true;
  return false;
}

/** Puts `next` where `prev` stands, when it stands anywhere. */
function swap(prev: HTMLElement, next: HTMLElement): void {
  const parent = prev.parentNode as HTMLElement | null;
  if (!parent) return;
  if (typeof parent.insertBefore === "function") {
    parent.insertBefore(next, prev);
    prev.remove();
  } else {
    parent.replaceChildren(...Array.from(parent.childNodes).map((n) => (n === prev ? next : n)));
  }
}

export function createParts(): Parts {
  const kept = new Map<string, Kept>();
  const states = new Map<string, unknown>();
  let after: Array<() => void> = [];

  const settle = () => {
    const run = after;
    after = [];
    for (const fn of run) fn();
  };

  const carry = (prev: HTMLElement, next: HTMLElement, scrollers?: string) => {
    const active = document.activeElement;
    if (active && holds(prev, active)) {
      const at = Array.from(prev.querySelectorAll(FOCUSABLE)).indexOf(active);
      if (at >= 0) {
        after.push(() => {
          if (document.activeElement !== active && document.activeElement !== document.body && document.activeElement) return;
          (next.querySelectorAll(FOCUSABLE)[at] as HTMLElement | undefined)?.focus({ preventScroll: true });
        });
      }
    }
    if (scrollers) {
      const tops = Array.from(prev.querySelectorAll(scrollers)).map((n) => [n.scrollTop, n.scrollLeft]);
      after.push(() => {
        Array.from(next.querySelectorAll(scrollers)).forEach((n, i) => {
          if (tops[i]?.[0]) n.scrollTop = tops[i][0];
          if (tops[i]?.[1]) n.scrollLeft = tops[i][1];
        });
      });
    }
  };

  return {
    keep<T extends HTMLElement>(key: string, sig: readonly unknown[], build: (b: Building) => T, opts?: KeepOptions): T {
      const old = kept.get(key);
      if (old) {
        old.used = true;
        if (sameValues(old.sig, sig) || opts?.hold?.(old.node)) return old.node as T;
      }
      let dispose: (() => void) | undefined;
      const node = build({
        prev: old?.node,
        onDrop: (fn) => {
          dispose = fn;
        },
      });
      if (old) {
        carry(old.node, node, opts?.scrollers);
        swap(old.node, node);
        old.dispose?.();
      }
      kept.set(key, { sig, node, used: true, dispose });
      return node;
    },
    state<T>(key: string, make: () => T): T {
      if (!states.has(key)) states.set(key, make());
      return states.get(key) as T;
    },
    settle,
    finish() {
      settle();
      for (const [key, part] of kept) {
        if (part.used) part.used = false;
        else {
          kept.delete(key);
          part.dispose?.();
        }
      }
    },
    dispose() {
      for (const part of kept.values()) part.dispose?.();
      kept.clear();
      states.clear();
      after = [];
    },
  };
}

/** Makes `next` the children of `parent`, leaving every child already in its place untouched. */
export function syncChildren(parent: HTMLElement, next: ReadonlyArray<HTMLElement | null | undefined | false>): void {
  const want = next.filter((n): n is HTMLElement => Boolean(n));
  const now = Array.from(parent.childNodes) as Node[];
  if (now.length === want.length && now.every((n, i) => n === want[i])) return;
  if (typeof parent.insertBefore !== "function") {
    parent.replaceChildren(...want);
    return;
  }
  const active = document.activeElement as HTMLElement | null;
  const wanted = new Set<Node>(want);
  for (const n of now) if (!wanted.has(n)) parent.removeChild(n);
  const left = now.filter((n) => wanted.has(n));
  // Walk both lists. A node the page has too early goes to the end and is put in its place in its turn, so a row moved
  // down moves one node, not every row it passes.
  let at = 0;
  const placed = new Set<Node>();
  for (let i = 0; i < want.length; i += 1) {
    while (at < left.length && placed.has(left[at])) at += 1;
    const node = want[i];
    if (left[at] === node) {
      at += 1;
      continue;
    }
    if (left[at + 1] === node && left[at] !== want[i + 1]) {
      // The page's node here belongs further down: it moves, its followers stay.
      const early = left[at];
      parent.insertBefore(early, null);
      left.splice(at, 1);
      at += 1;
      continue;
    }
    parent.insertBefore(node, left[at] ?? null);
    placed.add(node);
  }
  if (active && document.activeElement !== active && holds(parent, active)) active.focus?.({ preventScroll: true });
}
