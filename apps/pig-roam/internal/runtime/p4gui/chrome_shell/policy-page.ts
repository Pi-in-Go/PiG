// Port of apps/p4/plugins/chrome/policy-page.tsx
// Read-only device policy summary panel for owners (`owner === false` hides completely).
// Distinguishes absent, loaded, held (previous), and unreadable layers.
// Note: does NOT call nonexistent server endpoints; accepts injected policy snapshot or loader.

import { type Translator, el, makeTranslator } from "./types.ts";

export type PolicyLayerKind = "admin" | "organization" | "pi";
export type PolicyReadState = "read" | "absent" | "held" | "unreadable";

export interface PolicyFieldRow {
  field: string;
  known?: boolean;
  effective?: unknown;
  state: "applied" | "pending" | "waiting" | "failed" | "omitted" | string;
  reason?: string;
}

export interface PolicyEntryRow {
  key: string;
  layer: PolicyLayerKind;
  fields: PolicyFieldRow[];
  lock?: { state: string; detail?: string } | null;
}

export interface PolicyRestrictionRow {
  name: string;
  by: PolicyLayerKind;
  make?: string;
  allowCount?: number;
  denyCount?: number;
}

export interface PolicyProblemRow {
  layer: PolicyLayerKind;
  at: string;
  why: string;
}

export interface PolicyLayerInfo {
  layer: PolicyLayerKind;
  read: PolicyReadState;
  sources: string[];
}

export interface PolicySnapshot {
  owner?: boolean;
  layers: PolicyLayerInfo[];
  entries: PolicyEntryRow[];
  restrictions?: PolicyRestrictionRow[];
  problems?: PolicyProblemRow[];
}

export interface PolicyPageOptions {
  snapshot?: PolicySnapshot;
  loadPolicy?: () => Promise<PolicySnapshot>;
  t?: Translator;
}

export interface PolicyPageHandle {
  element: HTMLElement;
  update(snapshot: PolicySnapshot): void;
  refresh(): Promise<void>;
  dispose(): void;
}

const LAYER_ORDER: PolicyLayerKind[] = ["admin", "organization", "pi"];

function layerTitleKey(layer: PolicyLayerKind): string {
  if (layer === "admin") return "policyLayerAdmin";
  if (layer === "organization") return "policyLayerOrg";
  return "policyLayerPi";
}

function readLabelKey(read: PolicyReadState): string {
  if (read === "read") return "policyReadOk";
  if (read === "held") return "policyReadHeld";
  if (read === "unreadable") return "policyReadUnreadable";
  return "policyReadAbsent";
}

function emptyPolicySnapshot(): PolicySnapshot {
  return {
    owner: true,
    layers: [
      { layer: "admin", read: "absent", sources: [] },
      { layer: "organization", read: "absent", sources: [] },
      { layer: "pi", read: "absent", sources: [] },
    ],
    entries: [],
    restrictions: [],
    problems: [],
  };
}

export function computePolicyStatus(snapshot: PolicySnapshot, t: Translator): { kind: "error" | "held" | "pending" | "applied" | "empty"; text: string } {
  if (snapshot.layers.some((l) => l.read === "unreadable")) {
    return { kind: "error", text: t("policyReadFailed") };
  }
  if (snapshot.layers.some((l) => l.read === "held")) {
    return { kind: "held", text: t("policyUsingPrevious") };
  }
  const problems = snapshot.problems ?? [];
  const failedFields = snapshot.entries.reduce(
    (sum, e) => sum + e.fields.filter((f) => f.state === "failed" || f.state === "omitted").length,
    0
  );
  if (problems.length > 0 || failedFields > 0) {
    return { kind: "error", text: `${t("policyNotApplied")} (${problems.length + failedFields})` };
  }
  const pendingFields = snapshot.entries.reduce(
    (sum, e) => sum + e.fields.filter((f) => f.state === "pending" || f.state === "waiting").length,
    0
  );
  if (pendingFields > 0) {
    return { kind: "pending", text: t("policyBeingApplied") };
  }
  const configured =
    snapshot.entries.length > 0 || (snapshot.restrictions ?? []).length > 0;
  if (configured) {
    return { kind: "applied", text: t("policyAllApplied") };
  }
  return { kind: "empty", text: t("policyEmpty") };
}

function safeFormatValue(val: unknown): string {
  if (val === undefined) return "";
  if (val === null) return "null";
  if (typeof val === "boolean" || typeof val === "number") return String(val);
  if (typeof val === "string") return val.length > 80 ? `${val.slice(0, 77)}…` : val;
  try {
    const s = JSON.stringify(val);
    return s.length > 80 ? `${s.slice(0, 77)}…` : s;
  } catch {
    return "[value]";
  }
}

export function createPolicyPage(opts: PolicyPageOptions = {}): PolicyPageHandle {
  const t = opts.t ?? makeTranslator("en");
  let snapshot: PolicySnapshot = opts.snapshot ?? emptyPolicySnapshot();
  let disposed = false;

  const root = el("section", {
    className: "pg-cs-plugins-page pg-cs-policy-page",
    attrs: { "data-chrome-policy": "" },
  });

  function render() {
    if (snapshot.owner === false) {
      root.replaceChildren();
      root.classList.add("pg-cs-hidden");
      return;
    }
    root.classList.remove("pg-cs-hidden");

    const nodes: HTMLElement[] = [];
    const status = computePolicyStatus(snapshot, t);
    const head = el("div", { className: "pg-cs-plugins-head" });
    const left = el("div");
    left.appendChild(el("h2", { className: "pg-cs-plugins-title", text: t("policyTitle") }));
    left.appendChild(
      el("div", {
        className: `pg-cs-plugins-status pg-cs-policy-status-${status.kind}`,
        text: status.text,
        attrs: { "aria-live": "polite", "data-chrome-policy-status": status.kind },
      })
    );
    head.appendChild(left);
    nodes.push(head);

    for (const layerKind of LAYER_ORDER) {
      const layer = snapshot.layers.find((l) => l.layer === layerKind);
      if (!layer) continue;

      nodes.push(el("div", { className: "pg-cs-sheet-label", text: t(layerTitleKey(layerKind)) }));

      const fileList = el("div", {
        className: "pg-cs-row-list",
        attrs: { "data-chrome-policy-file": layerKind },
      });
      const fileRow = el("div", { className: "pg-cs-row" });
      fileRow.appendChild(el("span", { text: t(readLabelKey(layer.read)) }));
      fileRow.appendChild(
        el("span", {
          className: `pg-cs-state-badge pg-cs-policy-read-${layer.read}`,
          text: layer.read,
        })
      );
      fileList.appendChild(fileRow);
      for (const src of layer.sources) {
        fileList.appendChild(el("pre", { className: "pg-cs-lines", text: src }));
      }
      nodes.push(fileList);

      const layerProblems = (snapshot.problems ?? []).filter((p) => p.layer === layerKind);
      for (const prob of layerProblems) {
        nodes.push(
          el("p", {
            className: "pg-cs-error-line",
            text: `${prob.at}: ${prob.why}`,
            attrs: { role: "alert", "data-chrome-policy-problem": prob.at },
          })
        );
      }

      const entries = snapshot.entries.filter((e) => e.layer === layerKind);
      const restrictions = (snapshot.restrictions ?? []).filter((r) => r.by === layerKind);
      if (entries.length > 0 || restrictions.length > 0) {
        const layerList = el("div", {
          className: "pg-cs-row-list",
          attrs: { "data-chrome-policy-layer": layerKind },
        });
        for (const entry of entries) {
          for (const field of entry.fields) {
            const name = field.known === false ? t("policyUnknownField") : field.field;
            const formatted = safeFormatValue(field.effective);
            const row = el("div", {
              className: "pg-cs-row",
              attrs: { "data-chrome-policy-field": `${entry.key}/${field.field}` },
            });
            const meta = el("div", { className: "pg-cs-sheet-group" });
            meta.appendChild(el("span", { text: formatted ? `${entry.key} › ${name}: ${formatted}` : `${entry.key} › ${name}` }));
            if (field.reason) meta.appendChild(el("span", { className: "pg-cs-plugins-status", text: field.reason }));
            row.appendChild(meta);
            row.appendChild(el("span", { className: `pg-cs-state-badge pg-cs-policy-field-${field.state}`, text: field.state }));
            layerList.appendChild(row);
          }
          if (entry.lock) {
            const lockRow = el("div", {
              className: "pg-cs-row",
              attrs: { "data-chrome-policy-lock": entry.key },
            });
            lockRow.appendChild(el("span", { text: `${entry.key} › ${t("policyLock")}` }));
            lockRow.appendChild(el("span", { className: "pg-cs-state-badge", text: entry.lock.state }));
            layerList.appendChild(lockRow);
          }
        }
        for (const r of restrictions) {
          const rRow = el("div", {
            className: "pg-cs-row",
            attrs: { "data-chrome-policy-restriction": r.name },
          });
          rRow.appendChild(el("span", { text: `${t("policyRestrictions")} · ${r.name}` }));
          const parts: string[] = [];
          if (r.make) parts.push(`make=${r.make}`);
          if (typeof r.allowCount === "number") parts.push(`allow=${r.allowCount}`);
          if (typeof r.denyCount === "number") parts.push(`deny=${r.denyCount}`);
          rRow.appendChild(el("span", { className: "pg-cs-plugins-status", text: parts.join(" · ") }));
          layerList.appendChild(rRow);
        }
        nodes.push(layerList);
      }
    }

    root.replaceChildren(...nodes);
  }

  async function refresh() {
    if (disposed || !opts.loadPolicy) return;
    try {
      const next = await opts.loadPolicy();
      if (disposed) return;
      snapshot = next;
      render();
    } catch (err) {
      if (disposed) return;
      const errMsg = err instanceof Error ? err.message : t("policyReadFailed");
      snapshot = {
        ...snapshot,
        problems: [{ layer: "admin", at: "load", why: errMsg }],
        layers: snapshot.layers.map((l) => (l.layer === "admin" ? { ...l, read: "unreadable" } : l)),
      };
      render();
    }
  }

  render();
  if (opts.loadPolicy) void refresh();

  return {
    element: root,
    update(next) {
      snapshot = next;
      render();
    },
    refresh,
    dispose() {
      disposed = true;
      root.replaceChildren();
    },
  };
}
