// Ports of apps/p4/plugins/files/file-mention-web.tsx,
// apps/p4/plugins/mentions/party-web.tsx, and apps/p4/plugins/mentions/web.tsx.

import type { PlacedMentionPayload } from "./api_client.ts";
import { filesMessages, mentionsMessages } from "./messages.ts";
import {
  btn,
  el,
  errorTextOf,
  type FileEntry,
  type FilesClient,
  type FileSubject,
  isAuthOrForbiddenError,
  isPathQuery,
  type MentionItem,
  type MentionOpenTarget,
  type MentionTypeSpec,
  type MentionWhere,
  type PartySubject,
  type PeopleRow,
  rankLabel,
  replaceAll,
} from "./types.ts";

export const AGENT_HANDLE = "pi";
const MENTION_LIMIT = 20;

export interface MentionRegistry {
  register<S>(spec: MentionTypeSpec<S>): () => void;
  get(name: string): MentionTypeSpec | undefined;
  all(): readonly MentionTypeSpec[];
}

export function createMentionRegistry(): MentionRegistry {
  const byName = new Map<string, MentionTypeSpec>();
  return {
    register(spec) {
      if (!byName.has(spec.name)) byName.set(spec.name, spec);
      return () => {
        if (byName.get(spec.name) === spec) byName.delete(spec.name);
      };
    },
    get(name) {
      return byName.get(name);
    },
    all() {
      return [...byName.values()];
    },
  };
}

// ---------------------------------------------------------------------------
// `@` Trigger extractor (supports up to `spaces` single spaces, upstream default: 2)
// ---------------------------------------------------------------------------

export interface AtTriggerMatch {
  readonly query: string;
  readonly start: number;
  readonly end: number;
}

export function extractAtTrigger(text: string, cursor: number, maxSpaces = 2): AtTriggerMatch | null {
  const clamped = Math.max(0, Math.min(cursor, text.length));
  const before = text.slice(0, clamped);
  const at = before.lastIndexOf("@");
  if (at < 0) return null;
  if (at > 0 && !/[\s([{"']/.test(before[at - 1])) return null;
  const raw = before.slice(at + 1);
  if (raw.includes("\n") || raw.includes("\t")) return null;
  if (raw.includes("  ")) return null;
  const spaces = (raw.match(/ /g) || []).length;
  if (spaces > maxSpaces) return null;
  return { query: raw, start: at, end: clamped };
}

// ---------------------------------------------------------------------------
// File mention type (`file-mention-web.tsx`)
// ---------------------------------------------------------------------------

export const FILE_MENTION_SPEC: MentionTypeSpec<FileSubject> = {
  name: "file",
  title: filesMessages.title,
  describe: () => filesMessages.fileMention,
  scope(subject, label) {
    if (!label.endsWith("/")) return undefined;
    return { machine: subject.machine, folder: subject.path };
  },
  open(subject, label): MentionOpenTarget {
    return {
      kind: "side",
      pane: label.endsWith("/") ? "files-pane" : "file-pane",
      path: subject.path,
      machine: subject.machine,
    };
  },
};

export function matchFileMentions(
  query: string,
  paths: readonly string[],
  machine = "local",
): readonly MentionItem<FileSubject>[] {
  const dotted = query.startsWith(".") || query.includes("/.");
  const items: MentionItem<FileSubject>[] = [];
  for (const rawPath of paths) {
    const isDir = rawPath.endsWith("/");
    const clean = isDir ? rawPath.slice(0, -1) : rawPath;
    const score = rankLabel(query, rawPath);
    if (score <= 0) continue;
    const isDot = clean.startsWith(".") || clean.includes("/.");
    const adjusted = isDot && !dotted ? score - 5 : score;
    items.push({
      key: `file:${machine}:${clean}`,
      type: "file",
      label: rawPath,
      typed: clean,
      hint: isPathQuery(query) ? filesMessages.mentionFolder : filesMessages.fileMention,
      subject: { machine, path: clean },
      iconKind: isDir ? "folder" : "file",
      score: adjusted,
    });
  }
  return items.sort((a, b) => b.score - a.score).slice(0, MENTION_LIMIT);
}

// ---------------------------------------------------------------------------
// Party mention type (`party-web.tsx`)
// ---------------------------------------------------------------------------

export const PARTY_MENTION_SPEC: MentionTypeSpec<PartySubject> = {
  name: "party",
  title: mentionsMessages.peopleAndAgents,
  describe: (subject) =>
    subject.kind === "person" ? mentionsMessages.partyPerson : mentionsMessages.partyAgent,
  open(subject, _label, where): MentionOpenTarget | undefined {
    if (subject.kind === "person" && subject.person) {
      return {
        kind: "target",
        target: { kind: "person", workspace: where.workspace, person: subject.person },
      };
    }
    return undefined;
  },
};

export function matchPartyMentions(
  query: string,
  rows: readonly PeopleRow[],
  where: MentionWhere,
  base = true,
): readonly MentionItem<PartySubject>[] {
  if (!base) return [];
  const items: MentionItem<PartySubject>[] = [];
  const hasAgent = rows.some((r) => r.party.kind === "agent" && (!where.session || r.party.session === where.session));
  if (hasAgent && where.session) {
    const score = rankLabel(query, AGENT_HANDLE);
    if (score > 0) {
      items.push({
        key: "party:agent",
        type: "party",
        label: AGENT_HANDLE,
        hint: mentionsMessages.partyAgent,
        subject: { kind: "agent", session: where.session },
        iconKind: "agent",
        score: score + 0.5,
      });
    }
  }
  for (const row of rows) {
    if (row.party.kind !== "person" || !row.party.person || !row.name) continue;
    const score = rankLabel(query, row.name);
    if (score > 0) {
      items.push({
        key: `party:person:${row.party.person}`,
        type: "party",
        label: row.name,
        hint: mentionsMessages.partyPerson,
        subject: { kind: "person", person: row.party.person },
        iconKind: "person",
        score,
      });
    }
  }
  return items.sort((a, b) => b.score - a.score).slice(0, MENTION_LIMIT);
}

// ---------------------------------------------------------------------------
// Chip & interactive mentions completion panel (CSP-strict DOM)
// ---------------------------------------------------------------------------

export function renderMentionChip(
  type: "party" | "file" | "skill",
  label: string,
  subject: PartySubject | FileSubject | { readonly name: string },
  onOpen?: () => void,
): HTMLElement {
  const tooltip =
    type === "party"
      ? (subject as PartySubject).kind === "agent"
        ? mentionsMessages.mentionedAgent(label)
        : mentionsMessages.mentionedPerson(label)
      : type === "file"
        ? `${label} · ${filesMessages.fileMention}`
        : `${label} · skill`;

  const chip = onOpen
    ? btn(`@${label}`, "pfp-mention-chip", onOpen)
    : el("span", "pfp-mention-chip", `@${label}`);
  chip.setAttribute("data-chip-kind", "mention");
  chip.setAttribute("data-mention-type", type);
  chip.setAttribute("title", tooltip);
  chip.setAttribute("aria-label", tooltip);
  return chip;
}

// ---------------------------------------------------------------------------
// Lazy path-pill lookup (upstream post-v1.10.0 `4304ee7a2` / `43ed849a2`):
// Drawing a path pill issues zero stat (`files.info`) calls. Only pressing it
// probes `files.info(path)`; a miss searches below the working folder for
// entries ending in the written path at a separator (1 opens, >1 popover,
// 0 shows an inline missing note without strike-through). 401/403 fail closed.
// ---------------------------------------------------------------------------

export function endingInPath(entries: readonly FileEntry[], writtenPath: string): readonly FileEntry[] {
  const clean = writtenPath.replace(/\/+$/, "").replace(/^\.\//, "");
  if (!clean) return [];
  return entries.filter((entry) => {
    const p = entry.path.replace(/\/+$/, "").replace(/^\.\//, "");
    return p === clean || p.endsWith(`/${clean}`);
  });
}

export interface LazyPathPillOptions {
  readonly path: string;
  readonly label?: string;
  readonly files: Pick<FilesClient, "info" | "search">;
  readonly onOpen: (entry: FileEntry) => void;
}

export function renderLazyPathPill(opts: LazyPathPillOptions): HTMLElement {
  const isFolderForm = opts.path.endsWith("/");
  const displayLabel = opts.label ?? opts.path;
  const icon = isFolderForm ? "▸" : "·";

  const wrap = el("span", "pfp-path-pill-wrap");
  wrap.setAttribute("data-path-pill-wrap", opts.path);

  const feedback = el("span", "pfp-path-feedback");
  feedback.hidden = true;

  const pill = btn(`${icon} ${displayLabel}`, "pfp-mention-chip pfp-path-pill", () => {
    if (pill.disabled) return;
    pill.disabled = true;
    pill.setAttribute("data-path-state", "checking");
    pill.setAttribute("aria-busy", "true");
    feedback.hidden = true;
    feedback.removeAttribute("role");
    feedback.removeAttribute("data-path-missing");
    feedback.removeAttribute("data-path-popover");
    replaceAll(feedback);

    const finish = (state: string) => {
      pill.disabled = false;
      pill.setAttribute("data-path-state", state);
      pill.removeAttribute("aria-busy");
    };

    const showMessage = (state: string, text: string, isAlert: boolean, attr?: string) => {
      finish(state);
      feedback.className = isAlert ? "pfp-error pfp-path-feedback" : "pfp-faded pfp-path-feedback";
      if (isAlert) feedback.setAttribute("role", "alert");
      if (attr) feedback.setAttribute(attr, "");
      feedback.textContent = text;
      feedback.hidden = false;
    };

    const showPopover = (matches: readonly FileEntry[]) => {
      finish("several");
      feedback.className = "pfp-path-popover";
      feedback.setAttribute("data-path-popover", "");
      feedback.setAttribute("role", "menu");
      const heading = el("span", "pfp-faded", filesMessages.pathSeveral);
      const list = el("span", "pfp-path-popover-list");
      for (const match of matches) {
        const choice = btn(match.path, "pfp-choice-row", () => {
          feedback.hidden = true;
          replaceAll(feedback);
          pill.setAttribute("data-path-state", "found");
          opts.onOpen(match);
        });
        choice.setAttribute("data-path-choice", match.path);
        list.append(choice);
      }
      replaceAll(feedback, heading, list);
      feedback.hidden = false;
    };

    opts.files.info(opts.path).then(
      (entry) => {
        finish("found");
        opts.onOpen(entry);
      },
      (err) => {
        if (isAuthOrForbiddenError(err)) {
          showMessage("denied", errorTextOf(err) || filesMessages.pathDenied, true, "data-path-denied");
          return;
        }
        const status = (err as { status?: number } | null)?.status;
        const looksMissing =
          status === 404 || (err instanceof Error && /\b(404|not found|enoent|no such file)\b/i.test(err.message));
        if (!looksMissing || !opts.files.search) {
          if (looksMissing) {
            showMessage("missing", filesMessages.pathNotFound, false, "data-path-missing");
          } else {
            showMessage("error", errorTextOf(err), true);
          }
          return;
        }
        const baseQuery = opts.path.replace(/\/+$/, "").split("/").pop() || opts.path;
        opts.files.search(baseQuery).then(
          (found) => {
            const matches = endingInPath(found, opts.path);
            if (matches.length === 1) {
              finish("found");
              opts.onOpen(matches[0]);
            } else if (matches.length > 1) {
              showPopover(matches);
            } else {
              showMessage("missing", filesMessages.pathNotFound, false, "data-path-missing");
            }
          },
          (searchErr) => {
            if (isAuthOrForbiddenError(searchErr)) {
              showMessage("denied", errorTextOf(searchErr) || filesMessages.pathDenied, true, "data-path-denied");
            } else {
              showMessage("error", errorTextOf(searchErr), true);
            }
          },
        );
      },
    );
  });

  pill.setAttribute("data-chip-kind", "path");
  pill.setAttribute("data-path-pill", opts.path);
  pill.setAttribute("data-path-state", "idle");
  pill.setAttribute("title", opts.path);
  pill.setAttribute("aria-label", `${displayLabel} · ${isFolderForm ? filesMessages.folder : filesMessages.fileMention}`);

  wrap.append(pill, feedback);
  return wrap;
}

export interface MentionsPanelOptions {
  readonly query?: string;
  readonly items?: readonly MentionItem[];
  readonly onLoad?: (query: string, signal: AbortSignal) => Promise<readonly MentionItem[]>;
  readonly onExpand?: (text: string, placed: readonly PlacedMentionPayload[]) => Promise<{ readonly text: string }>;
  readonly onInsert?: (item: MentionItem) => void;
  readonly onOpenFile?: (path: string, folder: boolean) => void;
}

export function renderMentionsPanel(container: HTMLElement, opts: MentionsPanelOptions): () => void {
  let query = opts.query ?? "";
  let items: readonly MentionItem[] = opts.items ?? [];
  let placed: PlacedMentionPayload[] = [];
  let search: AbortController | undefined;
  let disposed = false;

  const root = el("section", "pfp-mentions-panel");
  root.setAttribute("data-mentions-panel", "");

  const input = el("input", "pfp-input");
  input.type = "text";
  input.value = query;
  input.setAttribute("placeholder", "Type @query to search people, files, skills…");
  input.setAttribute("data-mentions-query", "");

  const list = el("div", "pfp-choice-list");
  list.setAttribute("data-mentions-list", "");

  const chips = el("div", "pfp-chip-row");
  chips.setAttribute("data-mentions-chips", "");

  const expandOut = el("pre", "pfp-pre");
  expandOut.setAttribute("data-mentions-expanded", "");
  expandOut.hidden = true;

  const errEl = el("p", "pfp-error");
  errEl.setAttribute("role", "alert");
  errEl.setAttribute("data-mentions-error", "");
  errEl.hidden = true;

  const setError = (err?: unknown) => {
    if (!err) {
      errEl.textContent = "";
      errEl.hidden = true;
      return;
    }
    errEl.textContent = errorTextOf(err);
    errEl.hidden = false;
  };

  let expanding = false;
  const expandBtn = btn("Expand mentions", "pfp-btn pfp-btn-secondary", () => {
    if (!opts.onExpand || expanding) return;
    expanding = true;
    expandBtn.disabled = true;
    setError();
    const text = input.value;
    opts.onExpand(text, placed).then(
      (res) => {
        if (disposed || input.value !== text) return;
        expandOut.textContent = res.text;
        expandOut.hidden = !res.text;
      },
      (err) => {
        if (disposed || input.value !== text) return;
        setError(err);
      },
    ).finally(() => {
      expanding = false;
      if (!disposed) expandBtn.disabled = false;
    });
  });
  expandBtn.setAttribute("data-mentions-expand-btn", "");
  if (!opts.onExpand) {
    expandBtn.disabled = true;
    expandBtn.title = "Mention expansion unavailable";
  }

  const syncChips = () => {
    expandOut.hidden = true;
    placed = placed.filter((p) => input.value.slice(p.at, p.end) === `@${p.label}`);
    replaceAll(chips);
    for (const { type, label, subject } of placed) {
      const path = type === "file" && subject && typeof subject === "object" && "path" in subject ? subject.path : undefined;
      const open = typeof path === "string" && opts.onOpenFile ? () => opts.onOpenFile!(path, label.endsWith("/")) : undefined;
      chips.append(renderMentionChip(
        type === "party" || type === "skill" ? type : "file",
        label,
        subject as PartySubject | FileSubject,
        open,
      ));
    }
  };

  const paintList = () => {
    const nodes: Node[] = [];
    if (items.length === 0) {
      nodes.push(el("p", "pfp-faded", "No matching mentions."));
    } else {
      for (const item of items) {
        const icon =
          item.iconKind === "agent"
            ? "◆"
            : item.iconKind === "person"
              ? "●"
              : item.iconKind === "folder"
                ? "▸"
                : item.iconKind === "skill"
                  ? "★"
                  : "·";
        const row = btn(`${icon} @${item.label}${item.hint ? ` — ${item.hint}` : ""}`, "pfp-choice-row", () => {
          const trigger = extractAtTrigger(input.value, input.value.length);
          const at = trigger?.start ?? 0;
          input.value = `${input.value.slice(0, at)}@${item.label} `;
          placed = placed.filter((p) => p.end <= at);
          placed.push({ type: item.type, subject: item.subject, label: item.label, at, end: input.value.length - 1 });
          syncChips();
          input.focus();
          opts.onInsert?.(item);
        });
        row.setAttribute("data-mention-item", item.key);
        row.setAttribute("data-mention-type", item.type);
        nodes.push(row);
      }
    }
    replaceAll(list, ...nodes);
  };

  const refresh = () => {
    if (!opts.onLoad) {
      paintList();
      return;
    }
    setError();
    search?.abort();
    search = new AbortController();
    const { signal } = search;
    replaceAll(list, el("p", "pfp-faded", filesMessages.loading));
    opts.onLoad(query, signal).then(
      (next) => {
        if (signal.aborted) return;
        items = next;
        paintList();
      },
      (err) => {
        if (signal.aborted) return;
        replaceAll(list);
        setError(err);
      },
    );
  };

  input.addEventListener("input", () => {
    syncChips();
    const match = extractAtTrigger(input.value, input.value.length);
    query = match ? match.query : input.value.trim();
    refresh();
  });

  const bar = el("div", "pfp-row-bar");
  bar.append(input, expandBtn);
  root.append(bar, errEl, list, chips, expandOut);
  replaceAll(container, root);
  paintList();
  if (opts.onLoad && items.length === 0) {
    refresh();
  }

  return () => {
    disposed = true;
    search?.abort();
  };
}
