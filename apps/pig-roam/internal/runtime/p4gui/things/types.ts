// Shared types, DOM builders, CSP-safe utilities, and message catalog for @pig-roam/gui-things.
// Strictly avoids inline HTML/script/eval sinks and inline styling attributes.

export type WorkspaceId = string;
export type ThingId = string;
export type PersonId = string;
export type GroupId = string;
export type KindName = string;
export type ViewId = string;

export type Rung = "viewer" | "participant" | "editor" | "admin";

export type Party =
  | { readonly kind: "person"; readonly person: PersonId }
  | { readonly kind: "group"; readonly group: GroupId }
  | { readonly kind: "agent"; readonly session: string }
  | { readonly kind: "everyone" | "agents" };

export type ShareSetter =
  | { readonly kind: "person"; readonly name: string }
  | { readonly kind: "agent"; readonly name: string | null }
  | { readonly kind: "removed" }
  | { readonly kind: "system"; readonly reason: "owner" | "maker" | "ownAgents" }
  | { readonly kind: "plugin"; readonly name: string }
  | { readonly kind: "link"; readonly maker: ShareSetter };

export interface RoleValue {
  readonly rung: Rung;
  readonly label?: string;
}

export interface ShareRow {
  readonly partyKey: string;
  readonly party: Party;
  readonly name: string;
  readonly role: Rung | "none";
  readonly set: Rung | "none";
  readonly from: WorkspaceId | null;
  readonly by: ShareSetter;
  readonly inherited?: boolean;
  readonly isOwner?: boolean;
  readonly hereNow?: boolean;
}

export interface ManagedRow {
  readonly onlyHere?: boolean;
  readonly thing: ThingId;
  readonly kind: KindName;
  readonly name: string;
  readonly from: WorkspaceId | null;
  readonly fixed?: boolean;
  readonly hidden?: boolean;
  readonly letIn: boolean;
  readonly override?: boolean;
}

export interface LinkPerson {
  readonly person: PersonId;
  readonly name: string;
  readonly opens?: boolean;
  readonly goes?: boolean;
}

export interface LinkRow {
  readonly invite: string;
  readonly note?: string;
  readonly target: { readonly name: string } | null;
  readonly role: Rung | "member" | "guest";
  readonly uses: number | "unlimited";
  readonly used?: number;
  readonly expiresAt: number;
  readonly by?: ShareSetter;
  readonly group: { readonly group?: GroupId; readonly name: string } | null;
  readonly people: readonly LinkPerson[];
}

export interface PersonSignIns {
  readonly person: PersonId;
  readonly count: number;
  readonly lastUsedAt: number;
}

export interface PersonRoleRow {
  readonly workspace: WorkspaceId;
  readonly place: string;
  readonly role: Rung | "none";
  readonly thing: { readonly thing: ThingId; readonly name: string } | null;
  readonly canRemove?: boolean;
}

export interface PersonGroupRef {
  readonly group: GroupId;
  readonly name: string;
  readonly managedBy:
    | { readonly kind: "workspace"; readonly workspace: WorkspaceId }
    | { readonly kind: "owners" };
}

export interface PiPersonRow {
  readonly local?: boolean;
  readonly person: PersonId;
  readonly name: string;
  readonly owner: boolean;
  readonly roles: readonly PersonRoleRow[];
  readonly groups: readonly PersonGroupRef[];
}

export interface PiGroupRow {
  readonly group: GroupId;
  readonly name: string;
  readonly place: string;
  readonly managedBy:
    | { readonly kind: "workspace"; readonly workspace: WorkspaceId }
    | { readonly kind: "owners" };
}

export interface PiLinkRow {
  readonly invite: string;
  readonly workspace: WorkspaceId;
  readonly place: string;
  readonly link: LinkRow;
}

export type Target =
  | { readonly kind: "workspace"; readonly workspace: WorkspaceId }
  | { readonly kind: "thing"; readonly workspace: WorkspaceId; readonly thing: ThingId }
  | { readonly kind: "person"; readonly workspace: WorkspaceId; readonly person: PersonId }
  | { readonly kind: "group"; readonly workspace: WorkspaceId; readonly group: GroupId };

export interface PathRow {
  readonly workspace: WorkspaceId;
  readonly kind: string;
  readonly name: string;
}

export interface Offer {
  readonly kind: KindName;
  readonly title: string;
  readonly overriding: boolean;
  readonly overrideOf?: ThingId;
  readonly section?: "places" | "things" | "recommended";
}

export type DataAttrs = Readonly<Record<string, string | undefined>>;

export type RungWordMap = Readonly<Record<Rung, string>>;

export const NAME_MAX = 120;
export const QUERY_MAX = 200;

export const RUNG_WORD: RungWordMap = {
  viewer: "Viewer",
  participant: "Participant",
  editor: "Editor",
  admin: "Admin",
};

export function rungLabel(rung: Rung | "none"): string {
  return rung === "none" ? "Kept out" : RUNG_WORD[rung];
}

export function formatShortTime(ts: number): string {
  if (!Number.isFinite(ts) || ts <= 0) return "unknown";
  try {
    return new Date(ts).toLocaleString("en-US", {
      month: "short",
      day: "numeric",
      hour: "2-digit",
      minute: "2-digit",
    });
  } catch {
    return new Date(ts).toISOString();
  }
}

export function formatExpiry(expiresAt: number, now = Date.now()): string {
  const diffMs = expiresAt - now;
  const hours = Math.ceil(diffMs / (60 * 60 * 1000));
  if (hours <= 1) return "expires within the hour";
  if (hours < 24) return `expires in ${hours} hours`;
  const days = Math.ceil(hours / 24);
  if (days === 1) return "expires tomorrow";
  if (days <= 14) return `expires in ${days} days`;
  return `expires ${formatShortTime(expiresAt)}`;
}

export function matchesWords(label: string, query: string): boolean {
  const q = query.trim().toLowerCase();
  if (!q) return true;
  const hay = label.toLowerCase();
  return q.split(/\s+/).every((word) => hay.includes(word));
}

export function partyInitial(name: string): string {
  const trimmed = name.trim();
  return trimmed ? trimmed.slice(0, 1).toUpperCase() : "?";
}

export function compareNames(a: { name: string }, b: { name: string }): number {
  return a.name.localeCompare(b.name);
}

export function applyData(el: HTMLElement, data?: DataAttrs): void {
  if (!data) return;
  for (const [k, v] of Object.entries(data)) {
    if (v !== undefined) el.setAttribute(k, v);
  }
}

export function isNarrowViewport(): boolean {
  try {
    if (typeof globalThis.matchMedia === "function") {
      return globalThis.matchMedia("(max-width: 767px)").matches;
    }
    if (typeof globalThis.innerWidth === "number") {
      return globalThis.innerWidth < 768;
    }
  } catch {
    // ignore in headless test DOM
  }
  return false;
}

export interface ElOpts {
  className?: string;
  text?: string;
  title?: string;
  type?: string;
  role?: string;
  ariaLabel?: string;
  disabled?: boolean;
  data?: DataAttrs;
}

export function el<K extends keyof HTMLElementTagNameMap>(
  tag: K,
  opts: ElOpts = {},
  ...children: Array<Node | string | null | undefined | false>
): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag);
  if (opts.className) node.className = opts.className;
  if (opts.text !== undefined) node.textContent = opts.text;
  if (opts.title) node.setAttribute("title", opts.title);
  if (opts.type) node.setAttribute("type", opts.type);
  if (opts.role) node.setAttribute("role", opts.role);
  if (opts.ariaLabel) node.setAttribute("aria-label", opts.ariaLabel);
  if (opts.disabled) {
    (node as HTMLButtonElement).disabled = true;
    node.setAttribute("disabled", "");
  }
  if (opts.data) applyData(node, opts.data);
  for (const ch of children) {
    if (!ch) continue;
    if (typeof ch === "string") {
      node.appendChild(document.createTextNode(ch));
    } else {
      node.appendChild(ch);
    }
  }
  return node;
}

export function makeGlyph(symbol: string, className = "pt-icon"): HTMLElement {
  const span = el("span", { className, text: symbol });
  span.setAttribute("aria-hidden", "true");
  return span;
}

export function makeAvatar(name: string, kind: Party["kind"] = "person"): HTMLElement {
  const mark = el("span", {
    className: `pt-avatar pt-avatar-${kind}`,
    text: partyInitial(name),
  });
  mark.setAttribute("aria-hidden", "true");
  return mark;
}

/** Whether `node` is `root` or inside it. */
export function holds(root: Node, node: Node | null): boolean {
  for (let cur = node; cur; cur = cur.parentNode) if (cur === root) return true;
  return false;
}

/**
 * Calls `save` when the focus leaves `input` for elsewhere on the page. A field taken off the page blurs too: that saves
 * nothing, what is in it was not finished.
 */
export function onLeave(input: HTMLElement, save: () => void): void {
  input.addEventListener("blur", () => {
    queueMicrotask(() => {
      if (holds(document.documentElement, input)) save();
    });
  });
}

export function makeErrorLine(message?: string): HTMLElement {
  const line = el("p", {
    className: "pt-error-line",
    role: "alert",
    data: { "data-things-error": "" },
    text: message || "",
  });
  if (!message) line.hidden = true;
  return line;
}

export function setErrorLine(line: HTMLElement, message?: string): void {
  line.textContent = message || "";
  if (message) {
    line.hidden = false;
    line.removeAttribute("hidden");
  } else {
    line.hidden = true;
    line.setAttribute("hidden", "");
  }
}

export function renderLines(primary: string, secondary?: string): HTMLElement {
  const wrap = el("span", { className: "pt-label-lines" });
  wrap.appendChild(el("span", { className: "pt-label", text: primary }));
  if (secondary) wrap.appendChild(el("span", { className: "pt-description", text: secondary }));
  return wrap;
}
