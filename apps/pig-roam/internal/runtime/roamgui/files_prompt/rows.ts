// SPDX-License-Identifier: MIT
// Rows kept from one draw of a list to the next: a row is asked for by key with what it is drawn from, and the one on
// the page answers while that is the same. Rows not asked for in a draw are dropped at its end.

export interface Rows {
  row(key: string, from: string, build: () => HTMLElement): HTMLElement;
  /** Ends a draw; `onDrop` hears the key of each row dropped. */
  end(onDrop?: (key: string) => void): void;
}

export function createRows(): Rows {
  let shown = new Map<string, { readonly from: string; readonly node: HTMLElement }>();
  let next: typeof shown = new Map();
  return {
    row(key, from, build) {
      const old = next.get(key) ?? shown.get(key);
      const kept = old?.from === from ? old : { from, node: build() };
      next.set(key, kept);
      return kept.node;
    },
    end(onDrop) {
      if (onDrop) for (const key of shown.keys()) if (!next.has(key)) onDrop(key);
      shown = next;
      next = new Map();
    },
  };
}
