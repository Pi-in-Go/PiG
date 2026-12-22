// Command Menu (Cmd+K / Ctrl+K palette & inspector panel).
// Fuzzy filter over registered commands/actions and recent sessions,
// group headers, shortcut keycaps, keyboard ArrowDown/ArrowUp/Enter/Escape navigation.

import type { CommandsSearchApi } from "./api_client.ts";
import { appendHighlightedText, fuzzyMatch } from "./fuzzy.ts";
import { keyCapTokens, type KeybindingStore } from "./keybindings.ts";
import { messages } from "./messages.ts";
import { btn, el, errorTextOf, isAuthRefusal, replaceAll, type DurableConversationSummary, type PaletteAction, type ShellLike } from "./types.ts";

export interface PaletteEntry {
  readonly kind: "command" | "session";
  readonly id: string;
  readonly group: string;
  readonly label: string;
  readonly subtitle?: string;
  readonly shortcut?: string;
  readonly score: number;
  readonly run: () => void | Promise<void>;
}

export interface CommandPaletteOptions {
  api: CommandsSearchApi;
  shell: ShellLike;
  store: KeybindingStore;
  mode?: "panel" | "overlay";
  onClose?: () => void;
  onOpenTab?: (tab: "palette" | "keys" | "search") => void;
}

function renderKeyCaps(combo: string): HTMLElement {
  const wrap = el("span", "gcs-keycaps");
  for (const tok of keyCapTokens(combo)) {
    wrap.appendChild(el("kbd", "gcs-kbd", tok));
  }
  return wrap;
}

export function buildPaletteEntries(
  query: string,
  actions: readonly PaletteAction[],
  sessions: readonly DurableConversationSummary[],
  store: KeybindingStore,
  shell: ShellLike,
  onAfterRun?: () => void,
): PaletteEntry[] {
  const cmdEntries: PaletteEntry[] = [];
  for (const act of actions) {
    const haystack = [act.label, act.category ?? "", act.keywords ?? ""].join(" ");
    const hit = fuzzyMatch(query, haystack);
    if (!hit) continue;
    const labelHit = fuzzyMatch(query, act.label);
    const score = (labelHit ? labelHit.score + 25 : hit.score) + 1; // commands win ties over sessions
    const shortcut = act.shortcut || store.getKeyFor(act.id) || "";
    cmdEntries.push({
      kind: "command",
      id: `cmd:${act.id}`,
      group: act.category?.trim() || messages.paletteGroupCommands,
      label: act.label,
      shortcut,
      score,
      run: async () => {
        await act.run();
        onAfterRun?.();
      },
    });
  }

  const sessEntries: PaletteEntry[] = [];
  for (const s of sessions) {
    const title = s.title?.trim() || s.id;
    const haystack = [title, s.cwd ?? ""].join(" ");
    const hit = fuzzyMatch(query, haystack);
    if (!hit) continue;
    sessEntries.push({
      kind: "session",
      id: `sess:${s.id}`,
      group: messages.paletteGroupSessions,
      label: title,
      subtitle: s.cwd || "",
      score: hit.score,
      run: async () => {
        if (shell.selectDurableConversation) {
          await shell.selectDurableConversation(s.id);
        } else {
          shell.setState?.({ activeDurableId: s.id });
        }
        onAfterRun?.();
      },
    });
  }

  cmdEntries.sort((a, b) => b.score - a.score || a.label.localeCompare(b.label));
  sessEntries.sort((a, b) => b.score - a.score || a.label.localeCompare(b.label));

  if (!query.trim()) {
    return [...cmdEntries, ...sessEntries.slice(0, 8)];
  }
  return [...cmdEntries, ...sessEntries].sort((a, b) => b.score - a.score || (a.kind === b.kind ? 0 : a.kind === "command" ? -1 : 1));
}

export function renderCommandPalette(container: HTMLElement, opts: CommandPaletteOptions): () => void {
  const { api, shell, store, mode = "panel", onClose, onOpenTab } = opts;
  const root = el("div", mode === "overlay" ? "gcs-palette gcs-palette-overlay" : "gcs-palette");
  root.setAttribute("role", mode === "overlay" ? "dialog" : "region");
  root.setAttribute("aria-label", messages.paletteTitle);

  const header = el("div", "gcs-head");
  header.appendChild(el("h3", "gcs-title", messages.paletteTitle));
  const headActions = el("div", "gcs-actions");
  if (mode === "panel" && onOpenTab) {
    headActions.appendChild(btn(messages.tabKeys, "gcs-btn gcs-btn-ghost", () => onOpenTab("keys")));
    headActions.appendChild(btn(messages.tabSearch, "gcs-btn gcs-btn-ghost", () => onOpenTab("search")));
  }
  if (onClose) {
    const closeBtn = btn(messages.paletteClose, "gcs-btn gcs-btn-ghost", () => onClose());
    closeBtn.setAttribute("aria-label", messages.paletteClose);
    headActions.appendChild(closeBtn);
  }
  header.appendChild(headActions);

  const input = el("input", "gcs-input");
  input.type = "text";
  input.placeholder = messages.palettePlaceholder;
  input.setAttribute("aria-label", messages.palettePlaceholder);
  input.setAttribute("role", "combobox");
  input.setAttribute("aria-expanded", "true");
  input.setAttribute("autocomplete", "off");

  const statusArea = el("div", "gcs-status-slot");
  const list = el("div", "gcs-palette-list");
  list.setAttribute("role", "listbox");
  list.setAttribute("aria-label", messages.paletteTitle);

  const hint = el("p", "gcs-muted", messages.paletteRunHint);
  root.append(header, input, statusArea, list, hint);
  replaceAll(container, root);

  let disposed = false;
  let denied = store.isDenied();
  let sessions: DurableConversationSummary[] = [];
  let errorText = "";
  let entries: PaletteEntry[] = [];
  let activeIndex = 0;

  const builtInActions = (): PaletteAction[] => {
    const extra: PaletteAction[] = [];
    if (onOpenTab) {
      extra.push({
        id: "commands.keys",
        label: messages.keysTitle,
        category: "Commands",
        keywords: "shortcuts keybindings rebind keys",
        shortcut: store.getKeyFor("commands.keys"),
        run: () => onOpenTab("keys"),
      });
      extra.push({
        id: "search.open",
        label: messages.searchTitle,
        category: "Search",
        keywords: "find workspace files sessions grep",
        shortcut: store.getKeyFor("search.open"),
        run: () => onOpenTab("search"),
      });
    }
    const registered = typeof shell.getPaletteActions === "function" ? shell.getPaletteActions() : [];
    const seen = new Set(registered.map((a) => a.id));
    return [...registered, ...extra.filter((e) => !seen.has(e.id))];
  };

  const paintStatus = () => {
    if (errorText) {
      const alert = el("div", "gcs-alert", errorText);
      alert.setAttribute("role", "alert");
      replaceAll(statusArea, alert);
    } else {
      replaceAll(statusArea);
    }
  };

  const updateActiveHighlight = () => {
    const items = list.querySelectorAll("[data-gcs-item-index]");
    items.forEach((node) => {
      const idx = Number(node.getAttribute("data-gcs-item-index"));
      const selected = idx === activeIndex;
      node.classList.toggle("gcs-item-active", selected);
      node.setAttribute("aria-selected", selected ? "true" : "false");
      if (selected) (node as HTMLElement).scrollIntoView?.({ block: "nearest" });
    });
    if (entries[activeIndex]) {
      input.setAttribute("aria-activedescendant", `gcs-opt-${activeIndex}`);
    } else {
      input.removeAttribute("aria-activedescendant");
    }
  };

  const runEntry = async (entry: PaletteEntry | undefined) => {
    if (!entry || denied) return;
    try {
      errorText = "";
      paintStatus();
      await entry.run();
    } catch (err) {
      if (isAuthRefusal(err)) {
        denied = true;
        sessions = [];
        input.disabled = true;
        store.clearDenied();
      }
      errorText = isAuthRefusal(err)
        ? errorTextOf(err, "Authorization refused.")
        : messages.paletteActionFailed(entry.label, errorTextOf(err, "Unexpected error"));
      paint();
    }
  };

  // `keep`: the entries may have changed under the selection, so follow the entry and not its place.
  const paintList = (keep?: string) => {
    entries = denied
      ? []
      : buildPaletteEntries(input.value, builtInActions(), sessions, store, shell, () => {
          if (mode === "overlay") onClose?.();
        });
    const kept = keep === undefined ? -1 : entries.findIndex((entry) => entry.id === keep);
    if (kept >= 0) activeIndex = kept;
    if (activeIndex >= entries.length) activeIndex = Math.max(0, entries.length - 1);
    if (activeIndex < 0) activeIndex = 0;

    if (denied) {
      replaceAll(list, el("p", "gcs-muted", messages.paletteEmpty));
      return;
    }
    if (entries.length === 0) {
      replaceAll(list, el("p", "gcs-muted", messages.paletteEmpty));
      return;
    }

    const fragmentNodes: HTMLElement[] = [];
    let lastGroup = "";
    entries.forEach((entry, idx) => {
      if (entry.group !== lastGroup) {
        lastGroup = entry.group;
        const gh = el("div", "gcs-group-header", entry.group);
        gh.setAttribute("role", "presentation");
        fragmentNodes.push(gh);
      }
      const row = el("button", idx === activeIndex ? "gcs-item gcs-item-active" : "gcs-item");
      row.type = "button";
      row.id = `gcs-opt-${idx}`;
      row.setAttribute("role", "option");
      row.setAttribute("data-gcs-item-index", String(idx));
      row.setAttribute("data-gcs-item-kind", entry.kind);
      row.setAttribute("aria-selected", idx === activeIndex ? "true" : "false");

      const left = el("span", "gcs-item-main");
      const titleSpan = el("span", "gcs-item-label");
      appendHighlightedText(titleSpan, entry.label, input.value, "fuzzy");
      left.appendChild(titleSpan);
      if (entry.subtitle) {
        left.appendChild(el("span", "gcs-item-sub", entry.subtitle));
      }
      row.appendChild(left);
      if (entry.shortcut) {
        row.appendChild(renderKeyCaps(entry.shortcut));
      }
      row.addEventListener("click", () => {
        activeIndex = idx;
        void runEntry(entry);
      });
      fragmentNodes.push(row);
    });

    replaceAll(list, ...fragmentNodes);
    if (entries[activeIndex]) {
      input.setAttribute("aria-activedescendant", `gcs-opt-${activeIndex}`);
    }
  };

  const paint = () => {
    input.disabled = denied;
    paintStatus();
    paintList(entries[activeIndex]?.id);
  };

  const onInput = () => {
    activeIndex = 0;
    paintList();
  };

  const onKeyDown = (ev: Event) => {
    const kev = ev as KeyboardEvent;
    if (kev.isComposing) return;
    if (kev.key === "ArrowDown") {
      kev.preventDefault();
      if (entries.length > 0) {
        activeIndex = (activeIndex + 1) % entries.length;
        updateActiveHighlight();
      }
    } else if (kev.key === "ArrowUp") {
      kev.preventDefault();
      if (entries.length > 0) {
        activeIndex = (activeIndex - 1 + entries.length) % entries.length;
        updateActiveHighlight();
      }
    } else if (kev.key === "Enter") {
      kev.preventDefault();
      void runEntry(entries[activeIndex]);
    } else if (kev.key === "Escape") {
      kev.preventDefault();
      if (onClose) {
        onClose();
      } else if (input.value) {
        input.value = "";
        activeIndex = 0;
        paintList();
      }
    }
  };

  input.addEventListener("input", onInput);
  input.addEventListener("keydown", onKeyDown);

  const unsubStore = store.subscribe(() => {
    if (disposed) return;
    if (store.isDenied()) {
      denied = true;
      sessions = [];
      errorText = errorText || "Authentication required (401): please sign in again.";
    }
    paint();
  });

  paint();

  // Load recent durable conversations for quick jumping.
  void api
    .listDurableConversations()
    .then((rows) => {
      if (disposed) return;
      if (store.isDenied()) {
        denied = true;
        sessions = [];
        paint();
        return;
      }
      sessions = [...rows];
      paintList(entries[activeIndex]?.id);
    })
    .catch((err) => {
      if (disposed) return;
      if (isAuthRefusal(err)) {
        denied = true;
        sessions = [];
        errorText = errorTextOf(err, "Authentication required (401): please sign in again.");
        store.clearDenied();
        paint();
      }
    });

  if (mode === "overlay" && typeof input.focus === "function") {
    input.focus();
  }

  return () => {
    disposed = true;
    input.removeEventListener("input", onInput);
    input.removeEventListener("keydown", onKeyDown);
    unsubStore();
  };
}
