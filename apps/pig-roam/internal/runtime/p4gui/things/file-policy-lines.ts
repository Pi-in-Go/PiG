// Pure DOM port of apps/p4/plugins/things/file-policy-lines.tsx.
// Displays device policy lock and file-default disclosure lines on seeded things.
// Strict CSP: zero HTML string sinks, zero inline styling attributes.
import { type ManagedRow, type ThingId, el } from "./types.ts";
import { RowNote } from "./rows.ts";

export interface FilePolicyLock {
  readonly by: string;
  readonly state: "inForce" | "requested" | "gated";
}

export interface FilePolicyDefault {
  readonly by: string;
  readonly field: string;
}

export interface FilePolicyInfo {
  readonly kind: string;
  readonly seed: ThingId;
  readonly lock: FilePolicyLock | null;
  readonly defaults: readonly FilePolicyDefault[];
}

/** Seeded things bound by a device policy lock (in force or requested), or "loading". */
export type LockedSeeds = ReadonlySet<ThingId> | "loading";

export function computeLockedSeeds(policies: readonly FilePolicyInfo[] | undefined): LockedSeeds {
  if (policies === undefined) return "loading";
  const set = new Set<ThingId>();
  for (const p of policies) {
    if (p.lock !== null) set.add(p.seed);
  }
  return set;
}

export function isSeedLocked(locked: LockedSeeds, thingId: ThingId): boolean {
  if (locked === "loading") return true;
  return locked.has(thingId);
}

export interface FilePolicyLinesProps {
  readonly row: ManagedRow;
  readonly policy: FilePolicyInfo | "loading" | null | undefined;
  readonly blocked?: string | null;
}

/**
 * Renders disclosure lines when `row` is its kind's policy seed:
 * - Lock line (`data-things-policy-line`) when `policy.lock.state === "inForce"` and not already blocked.
 * - One line per config layer (`data-things-policy-defaults`) listing defaulted fields.
 * Returns null if loading, missing, or `row` is not the policy's seed.
 */
export function FilePolicyLines({ row, policy, blocked = null }: FilePolicyLinesProps): HTMLElement | null {
  if (!policy || policy === "loading" || policy.seed !== row.thing) return null;

  const lines: HTMLElement[] = [];
  if (policy.lock?.state === "inForce" && blocked === null) {
    lines.push(
      RowNote({
        icon: "🔒",
        text: `Set in ${policy.lock.by}`,
        data: { "data-things-policy-line": policy.lock.by },
      })
    );
  }

  const layers: string[] = [];
  const seen = new Set<string>();
  for (const d of policy.defaults) {
    if (!seen.has(d.by)) {
      seen.add(d.by);
      layers.push(d.by);
    }
  }
  const listFmt =
    typeof Intl !== "undefined" && typeof Intl.ListFormat === "function"
      ? new Intl.ListFormat("en", { type: "conjunction" })
      : null;
  for (const by of layers) {
    const names = policy.defaults
      .filter((one) => one.by === by)
      .map((one) => one.field);
    const fields = listFmt ? listFmt.format(names) : names.join(", ");
    lines.push(
      RowNote({
        text: `Default from ${by}: ${fields}`,
        data: { "data-things-policy-defaults": by },
      })
    );
  }

  if (lines.length === 0) return null;
  return el("div", { className: "pt-policy-lines", data: { "data-things-policy-wrap": row.thing } }, ...lines);
}
