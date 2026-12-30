// Default keybinding catalog, key normalization, conflict detection, and local keybinding store.

import type { CommandsSearchApi } from "./api_client.ts";
import { isAuthRefusal, type NotificationPrefs } from "./types.ts";

export interface KeybindingActionDef {
  readonly id: string;
  readonly label: string;
  readonly group: string;
  readonly defaultKey: string;
}

export interface ResolvedKeybinding extends KeybindingActionDef {
  readonly key: string;
  readonly source: "default" | "custom";
  readonly conflictsWith: readonly string[];
}

export interface KeybindingConflict {
  readonly normalizedKey: string;
  readonly actionIds: readonly string[];
  readonly labels: readonly string[];
}

export const DEFAULT_KEYBINDINGS: readonly KeybindingActionDef[] = [
  { id: "commands.open", label: "Open command menu", group: "Commands", defaultKey: "Mod+K" },
  { id: "commands.keys", label: "Open keyboard shortcuts", group: "Commands", defaultKey: "Mod+Shift+/" },
  { id: "search.open", label: "Search workspace & sessions", group: "Search", defaultKey: "Mod+Shift+F" },
  { id: "session.new", label: "New conversation", group: "Sessions", defaultKey: "Mod+Shift+N" },
  { id: "workspace.switch", label: "Switch workspace", group: "Workspace", defaultKey: "Mod+O" },
  { id: "inspector.toggle", label: "Toggle inspector panel", group: "Layout", defaultKey: "Mod+Shift+I" },
  { id: "composer.focus", label: "Focus prompt composer", group: "Composer", defaultKey: "Mod+L" },
  { id: "run.stop", label: "Stop active run", group: "Run", defaultKey: "Mod+." },
];

const LOCAL_CACHE_KEY = "pig-roam.commands.keybindings.v1";

function safeReadLocalCache(): Record<string, string> {
  try {
    if (typeof globalThis.localStorage === "undefined") return {};
    const raw = globalThis.localStorage.getItem(LOCAL_CACHE_KEY);
    if (!raw) return {};
    const parsed = JSON.parse(raw);
    return sanitizeOverrides(parsed);
  } catch {
    return {};
  }
}

function safeWriteLocalCache(overrides: Readonly<Record<string, string>>): void {
  try {
    if (typeof globalThis.localStorage === "undefined") return;
    if (Object.keys(overrides).length === 0) {
      globalThis.localStorage.removeItem(LOCAL_CACHE_KEY);
    } else {
      globalThis.localStorage.setItem(LOCAL_CACHE_KEY, JSON.stringify(overrides));
    }
  } catch {
    // Ignore storage quota or sandbox errors.
  }
}

export function sanitizeOverrides(raw: unknown): Record<string, string> {
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) return {};
  const out: Record<string, string> = {};
  for (const [k, v] of Object.entries(raw as Record<string, unknown>)) {
    const id = k.trim();
    if (!id || typeof v !== "string") continue;
    const norm = normalizeKeyCombo(v);
    if (norm) out[id] = norm;
  }
  return out;
}

const MOD_ORDER = ["Mod", "Ctrl", "Alt", "Shift", "Super"] as const;

/** The keys as the browser names them, in one text: apart, "Delete" would be shown as a word of the person's language,
 * and a shortcut must not be. */
const KEYS = "Escape Enter Space ArrowUp ArrowDown ArrowLeft ArrowRight Tab Backspace Delete".split(" ");
const KEY_ALIASES: Readonly<Record<string, string>> = {
  ...Object.fromEntries(KEYS.map((key) => [key.toLowerCase(), key])),
  ...Object.fromEntries("esc:Escape return:Enter up:ArrowUp down:ArrowDown left:ArrowLeft right:ArrowRight".split(" ").map((pair) => pair.split(":"))),
};

/** Normalizes a key combination string into canonical order (e.g. `shift+mod+k` -> `Mod+Shift+K`). */
export function normalizeKeyCombo(raw: string): string {
  const trimmed = raw.trim();
  if (!trimmed) return "";
  const parts = trimmed.split("+").map((p) => p.trim()).filter(Boolean);
  if (parts.length === 0) return "";

  const mods = new Set<string>();
  let mainKey = "";
  for (const part of parts) {
    const lower = part.toLowerCase();
    if (lower === "mod" || lower === "cmdorctrl") mods.add("Mod");
    else if (lower === "ctrl" || lower === "control") mods.add("Ctrl");
    else if (lower === "alt" || lower === "option") mods.add("Alt");
    else if (lower === "shift") mods.add("Shift");
    else if (lower === "super" || lower === "meta" || lower === "cmd" || lower === "command") mods.add("Super");
    else {
      if (mainKey) return "";
      if (KEY_ALIASES[lower]) mainKey = KEY_ALIASES[lower]!;
      else if (/^f([1-9]|1[0-2])$/i.test(lower)) mainKey = lower.toUpperCase();
      else if (part.length === 1) mainKey = part.toUpperCase();
      else return "";
    }
  }
  if (!mainKey) return "";
  const isFnKey = /^F([1-9]|1[0-2])$/.test(mainKey);
  if (mods.size === 0 && !isFnKey) return "";
  const orderedMods = MOD_ORDER.filter((m) => mods.has(m));
  return [...orderedMods, mainKey].join("+");
}

/** Converts a browser KeyboardEvent into a canonical shortcut string, or "" if only modifiers / invalid. */
export function comboFromKeyboardEvent(ev: {
  key?: string;
  metaKey?: boolean;
  ctrlKey?: boolean;
  altKey?: boolean;
  shiftKey?: boolean;
}): string {
  const key = String(ev.key || "");
  if (!key) return "";
  const lower = key.toLowerCase();
  if (lower === "control" || lower === "shift" || lower === "alt" || lower === "meta" || lower === "os") {
    return "";
  }
  const parts: string[] = [];
  if (ev.metaKey || ev.ctrlKey) parts.push("Mod");
  if (ev.altKey) parts.push("Alt");
  if (ev.shiftKey) parts.push("Shift");
  parts.push(key === " " ? "Space" : key);
  return normalizeKeyCombo(parts.join("+"));
}

/** Checks if a KeyboardEvent matches a canonical key combo string. */
export function eventMatchesCombo(
  ev: { key?: string; metaKey?: boolean; ctrlKey?: boolean; altKey?: boolean; shiftKey?: boolean },
  combo: string,
): boolean {
  const norm = normalizeKeyCombo(combo);
  if (!norm) return false;
  return comboFromKeyboardEvent(ev) === norm;
}

/** Formats a combo string as readable keycap tokens (e.g. `["Mod", "K"]`). */
export function keyCapTokens(combo: string): string[] {
  const norm = normalizeKeyCombo(combo) || combo.trim();
  if (!norm) return [];
  return norm.split("+").filter(Boolean);
}

/** Resolves defaults + overrides and attaches per-row conflict labels. */
export function resolveKeybindings(
  defs: readonly KeybindingActionDef[],
  overrides: Readonly<Record<string, string>>,
): ResolvedKeybinding[] {
  const byKey = new Map<string, KeybindingActionDef[]>();
  const preliminary = defs.map((def) => {
    const rawOverride = overrides[def.id];
    const normOverride = rawOverride ? normalizeKeyCombo(rawOverride) : "";
    const key = normOverride || normalizeKeyCombo(def.defaultKey) || def.defaultKey;
    const source: "default" | "custom" = normOverride && normOverride !== normalizeKeyCombo(def.defaultKey) ? "custom" : "default";
    let list = byKey.get(key);
    if (!list) {
      list = [];
      byKey.set(key, list);
    }
    list.push(def);
    return { def, key, source };
  });

  return preliminary.map(({ def, key, source }) => {
    const peers = (byKey.get(key) ?? []).filter((p) => p.id !== def.id);
    return {
      ...def,
      key,
      source,
      conflictsWith: peers.map((p) => p.label),
    };
  });
}

/** Returns all normalized key combos bound to more than one action. */
export function detectConflicts(rows: readonly ResolvedKeybinding[]): KeybindingConflict[] {
  const map = new Map<string, ResolvedKeybinding[]>();
  for (const row of rows) {
    const k = normalizeKeyCombo(row.key) || row.key;
    if (!k) continue;
    let list = map.get(k);
    if (!list) {
      list = [];
      map.set(k, list);
    }
    list.push(row);
  }
  const conflicts: KeybindingConflict[] = [];
  for (const [normalizedKey, list] of map.entries()) {
    if (list.length > 1) {
      conflicts.push({
        normalizedKey,
        actionIds: list.map((r) => r.id),
        labels: list.map((r) => r.label),
      });
    }
  }
  return conflicts;
}

export interface KeybindingStore {
  getOverrides(): Readonly<Record<string, string>>;
  getResolved(): ResolvedKeybinding[];
  getKeyFor(actionId: string): string;
  getPrefs(): NotificationPrefs;
  load(api: CommandsSearchApi): Promise<void>;
  save(api: CommandsSearchApi, nextOverrides: Readonly<Record<string, string>>): Promise<void>;
  clearDenied(): void;
  isDenied(): boolean;
  subscribe(fn: () => void): () => void;
}

export function createKeybindingStore(defs: readonly KeybindingActionDef[] = DEFAULT_KEYBINDINGS): KeybindingStore {
  let overrides: Record<string, string> = safeReadLocalCache();
  let prefs: NotificationPrefs = {};
  let denied = false;
  const listeners = new Set<() => void>();

  const emit = () => {
    for (const fn of listeners) fn();
  };

  return {
    getOverrides() {
      return { ...overrides };
    },
    getResolved() {
      return resolveKeybindings(defs, overrides);
    },
    getKeyFor(actionId) {
      const hit = resolveKeybindings(defs, overrides).find((r) => r.id === actionId);
      return hit?.key ?? "";
    },
    getPrefs() {
      return { ...prefs };
    },
    async load(api) {
      try {
        const [loadedPrefs] = await Promise.all([
          api.getPrefs(),
          api.getPreferences().catch((err) => {
            if (isAuthRefusal(err)) throw err;
            return {};
          }),
        ]);
        denied = false;
        prefs = loadedPrefs && typeof loadedPrefs === "object" ? { ...loadedPrefs } : {};
        overrides = safeReadLocalCache();
        emit();
      } catch (err) {
        if (isAuthRefusal(err)) {
          denied = true;
          prefs = {};
          overrides = {};
          safeWriteLocalCache({});
          emit();
        }
        throw err;
      }
    },
    async save(api, nextOverrides) {
      const clean = sanitizeOverrides(nextOverrides);
      try {
        // Verify live session authorization before committing local shortcut overrides;
        // PiG Roam /api/prefs stores notification & locale flags only and does not accept keybindings.
        const livePrefs = await api.getPrefs();
        denied = false;
        prefs = livePrefs && typeof livePrefs === "object" ? { ...livePrefs } : {};
        overrides = clean;
        safeWriteLocalCache(overrides);
        emit();
      } catch (err) {
        if (isAuthRefusal(err)) {
          denied = true;
          prefs = {};
          overrides = {};
          safeWriteLocalCache({});
          emit();
        }
        throw err;
      }
    },
    clearDenied() {
      denied = true;
      prefs = {};
      overrides = {};
      safeWriteLocalCache({});
      emit();
    },
    isDenied() {
      return denied;
    },
    subscribe(fn) {
      listeners.add(fn);
      return () => {
        listeners.delete(fn);
      };
    },
  };
}

export interface GlobalPaletteKeyOptions {
  readonly store: KeybindingStore;
  readonly isOpen: () => boolean;
  readonly onOpen: () => void;
  readonly onClose: () => void;
}

/**
 * Handles global command-palette shortcuts and Escape dismissal.
 * Calls preventDefault(), stopPropagation(), and stopImmediatePropagation()
 * so legacy window-level Mod+K handlers cannot open a second overlapping overlay.
 */
export function createGlobalPaletteKeyHandler(opts: GlobalPaletteKeyOptions): (ev: Event) => void {
  return (ev: Event) => {
    const kev = ev as KeyboardEvent;
    const openCombo = opts.store.getKeyFor("commands.open") || "Mod+K";
    if (eventMatchesCombo(kev, openCombo)) {
      kev.preventDefault();
      kev.stopPropagation();
      if (typeof kev.stopImmediatePropagation === "function") {
        kev.stopImmediatePropagation();
      }
      opts.onOpen();
    } else if (kev.key === "Escape" && opts.isOpen()) {
      kev.preventDefault();
      kev.stopPropagation();
      if (typeof kev.stopImmediatePropagation === "function") {
        kev.stopImmediatePropagation();
      }
      opts.onClose();
    }
  };
}
