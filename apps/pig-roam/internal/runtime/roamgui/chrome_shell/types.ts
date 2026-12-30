// Shared types, strict-CSP DOM helpers, safe URL validation, and i18n catalog for @pig-roam/gui-chrome-shell.

export const PLUGIN_PKG = "@pig-roam/gui-chrome-shell";
export const STYLES_ID = "pg-gui-chrome-shell-styles";
export const TEXT_SIZE_KEY = "p4.chrome.text-size";
export const THEME_KEY = "pig-roam.theme";
export const PANE_SPLITS_KEY = "pig-roam.layout.pane-splits";

export type ChromeVariant = "default" | "compact";

export type ChipKind = "none" | "changed" | "restart" | "failed";

export interface ChipState {
  kind: ChipKind;
  count?: number;
}

export interface ConnectionStatus {
  kind: "connected" | "connecting" | "offline";
}

export interface SwitcherEntry {
  id: string;
  title: string;
  path: string;
  iconText?: string;
}

export type PageShown =
  | { kind: "home"; path?: string }
  | { kind: "app"; app: string; title: string; iconText?: string; path?: string }
  | {
      kind: "target";
      name: string;
      kindLabel?: string;
      iconText?: string;
      path: string;
      face: "none" | "settings";
      choices: Array<"view" | "settings">;
      editableTitle?: boolean;
    }
  | { kind: "me" }
  | { kind: "unknown" }
  | { kind: "loading" };

export interface OwnBarContext {
  chip: ChipState;
  connection?: ConnectionStatus;
}

export interface ChromeStateResponse {
  plugin?: string;
  homePlugin?: string;
  homeApp?: string;
  homePath?: string;
  chipState?: { Kind?: string; Count?: number; kind?: string; count?: number };
  switcherCount?: number;
  switcherEntries?: Array<{
    App?: { App?: string; Title?: { Key?: string; Namespace?: string } };
    Path?: string;
    app?: { app?: string; title?: string };
    path?: string;
  }>;
}

export interface MeIdentity {
  kind: "person" | "anonymous";
  name: string;
  owner?: boolean;
}

export type LocaleChoice = "system" | "en" | "de" | "ja" | "zh-Hans" | "zh-Hant" | "ko" | "es" | "fr";
export type ThemeChoice = "system" | "light" | "dark";

export interface PluginRowInfo {
  plugin: string;
  name?: string;
  root?: string;
  facets?: string[];
  state?: "loaded" | "changed" | "needs_install" | "failed";
  changedSince?: boolean;
  error?: string;
  origin?: "yours" | "installed" | "builtin" | "built-in" | string;
  sourceLabel?: string;
  description?: string;
  errorCount?: number;
  pageErrors?: number;
}

export interface PageErrorInfo {
  plugin: string;
  count?: number;
  message?: string;
  lines?: string[];
}

export interface HostFailureInfo {
  host: { kind: "server" | "web" | "session"; session?: string };
  failed: Array<{ plugin: string; lines: string[] }>;
}

export interface ApplyStepHost {
  host: string;
  kind: "reloaded" | "stopped" | "failed";
  lines?: string[];
  failed?: Array<{ plugin: string; lines: string[] }>;
}

export interface ApplyRecordInfo {
  seq: number;
  steps?: Array<{ name: string; hosts: ApplyStepHost[] }>;
  stopped?: { step: string; lines: string[] } | null;
  restartNeeded?: string[];
  comparison?: { kind: "ok" | "not_compared"; failed?: Array<{ base: string; error: string }> };
}

export interface ControlPluginsSnapshot {
  owner?: boolean;
  supervised?: boolean;
  plugins?: PluginRowInfo[];
  marks?: { dirty?: string[]; install?: string[]; base?: string[] };
  failures?: HostFailureInfo[];
  pageErrors?: PageErrorInfo[];
  problems?: Array<{ path: string; error: string }>;
  lastApply?: ApplyRecordInfo | null;
}

export const DEFAULT_EN_MESSAGES: Record<string, string> = {
  plugin: "Page frame",
  home: "Home",
  apps: "Apps",
  more: "More",
  view: "View",
  settings: "Settings",
  thisTab: "This tab",
  applyFailed: "Apply failed",
  restartNeeded: "Restart needed",
  restartShort: "Restart",
  plugins: "Plugins",
  allRunning: "All plugins running",
  applying: "Applying…",
  restartFiles: "Base files changed since the server started; a restart applies them:",
  restart: "Restart",
  restarting: "Restarting…",
  restartAsk: "Restart the server?",
  restartWhat:
    "It stops and starts again at once with the changed files. Running sessions pause and go on; open pages reload.",
  problems: "Plugins not loaded",
  notCompared: "Not every base was compared",
  stateFailed: "failed",
  stateFailedChanged: "failed · changed since",
  stateChanged: "changed",
  stateInstall: "to install",
  stateRunning: "running",
  pluginState: "State",
  pluginFolder: "Folder",
  pluginRuns: "Runs on",
  hostServer: "the server",
  hostPage: "the page",
  hostSession: "a session",
  hostReloaded: "reloaded",
  hostStopped: "stopped",
  hostFailed: "failed",
  applyFailedShort: "Failed",
  connected: "Connected",
  connecting: "Connecting…",
  offline: "Offline",
  account: "Account",
  me: "Your page",
  signOut: "Sign out",
  signOutFailed: "Signing out didn't work. Check the connection and try again.",
  signOutRefused: "This sign-in can't be ended here: another sign-in provider made it.",
  menu: "Menu",
  close: "Close",
  cancel: "Cancel",
  nothingToShow: "Nothing to show here yet.",
  notFound: "There is nothing at this address.",
  stopped: "This view stopped with an error.",
  details: "Details",
  preferences: "Preferences",
  theme: "Theme",
  system: "System",
  light: "Light",
  dark: "Dark",
  language: "Language",
  browserLanguage: "Browser language",
  textSize: "Text size",
  textSizeReset: "Reset text size",
  zoomIn: "Zoom in",
  zoomOut: "Zoom out",
  resize: "Resize panes",
  closeTab: "Close tab",
  tabs: "Tabs",
  place: "Place",
  private: "Private",
  privateHint: "Only you and invited people can see this place.",
  recommended: "Recommended",
  signedOut: "Signed out",
  signInHere: "Open a sign-in link to use PiG Roam here.",
  ownerLink: "On the computer PiG Roam runs on, the pig-roam command prints the owner's sign-in link.",
  tooOld: "This browser is too old for PiG Roam",
  updateBrowser: "Open PiG Roam in a current Chrome, Safari or Firefox, or update this browser.",
  holdError: "A background hold stopped with an error.",
  you: "You",
  profile: "Profile",
  yourPreferences: "Your preferences",
  signInsAndSecurity: "Sign-ins and security",
  anotherDevice: "Sign in another device",
  signIns: "Sign-ins",
  createOneTimeLink: "Create one-time link",
  creatingLink: "Creating link…",
  revealOwnerLink: "Reveal owner link",
  copyLink: "Copy link",
  copied: "Copied",
  copyFailed: "Could not copy link. Copy it manually.",
  revokeLink: "Revoke link",
  revoke: "Revoke",
  oneTimeLinkHint: "Creates a one-time sign-in link for another browser or device.",
  authRequired: "Sign in required to manage sign-in links (401/403).",
  invalidLinkError: "Refused unsafe or invalid sign-in link.",
  noActiveSignIns: "No active sign-ins found.",
  currentSignIn: "This device",
  newSessionTab: "New session tab",
  whatChanged: "What changed",
  groupYours: "Yours",
  groupBuiltin: "Built-in",
  addPlugin: "Add plugin",
  addPluginHint: "Enter a local plugin folder, npm:, or git: source.",
  addPluginPlaceholder: "npm:my-plugin or ~/plugins/my-plugin",
  addPluginManualNote: "To install a new plugin, place it in the server plugins folder and select Apply changes.",
  lookUp: "Look up",
  install: "Install",
  whyFiles: "files changed",
  whyInstall: "needs install",
  whyFailedChanged: "failed · changed since",
  whyRestart: "restart needed",
  policyTitle: "Device policy",
  policyAllApplied: "All policy settings applied",
  policyEmpty: "No device policy configured",
  policyBeingApplied: "Policy changes are being applied",
  policyReadFailed: "A policy layer could not be read",
  policyUsingPrevious: "Using previous policy settings",
  policyNotApplied: "Policy entries not applied",
  policyLayerAdmin: "Device policy (admin)",
  policyLayerOrg: "Organization policy",
  loadMore: "Load more",
  failsOnServer: "Fails on server",
  failsOnPage: "Fails on page",
  failsOnSession: "Fails on session",
  restartPolicyWhy: "Restart needed: device policy changed",
  restartWhy: (file: string, more = 0) =>
    more === 0
      ? `Restart needed: ${file} changed`
      : `Restart needed: ${file} and ${more === 1 ? "1 other file" : `${more} other files`} changed`,
  policyLayerPi: "This PiG Roam (pig-roam.json)",
  policyReadOk: "Loaded",
  policyReadAbsent: "Not present",
  policyReadHeld: "Previous version kept",
  policyReadUnreadable: "Unreadable",
  policyLock: "Lock",
  policyUnknownField: "Unknown field",
  policyRestrictions: "Restrictions",
};

export const FALLBACK_DE_MESSAGES: Record<string, string> = {
  plugin: "Seitenrahmen",
  home: "Start",
  apps: "Apps",
  view: "Ansicht",
  settings: "Einstellungen",
  thisTab: "Dieser Tab",
  applyFailed: "Übernehmen fehlgeschlagen",
  restartNeeded: "Neustart erforderlich",
  restartShort: "Neustart",
  plugins: "Plugins",
  allRunning: "Alle Plugins laufen",
  applying: "Wird angewendet…",
  restart: "Neu starten",
  restarting: "Startet neu…",
  problems: "Nicht geladene Plugins",
  stateFailed: "fehlgeschlagen",
  stateChanged: "geändert",
  stateInstall: "zu installieren",
  stateRunning: "läuft",
  connected: "Verbunden",
  connecting: "Verbinde…",
  offline: "Offline",
  account: "Konto",
  me: "Deine Seite",
  signOut: "Abmelden",
  menu: "Menü",
  close: "Schließen",
  cancel: "Abbrechen",
  preferences: "Einstellungen",
  theme: "Farbschema",
  system: "System",
  light: "Hell",
  dark: "Dunkel",
  language: "Sprache",
  browserLanguage: "Browsersprache",
  textSize: "Textgröße",
  textSizeReset: "Textgröße zurücksetzen",
  resize: "Bereiche anpassen",
  place: "Ort",
  private: "Privat",
  signedOut: "Abgemeldet",
  signInHere: "Öffne einen Anmeldelink, um PiG Roam hier zu nutzen.",
  ownerLink: "Auf dem Computer, auf dem PiG Roam läuft, gibt der Befehl pig-roam den Anmeldelink aus.",
  you: "Du",
  profile: "Profil",
  yourPreferences: "Deine Einstellungen",
  signInsAndSecurity: "Anmeldungen und Sicherheit",
  anotherDevice: "Weiteres Gerät anmelden",
  signIns: "Anmeldungen",
  createOneTimeLink: "Einmallink erstellen",
  copied: "Kopiert",
  revoke: "Widerrufen",
  whatChanged: "Was sich geändert hat",
  groupYours: "Deine",
  groupBuiltin: "Integriert",
  addPlugin: "Plugin hinzufügen",
  policyTitle: "Geräterichtlinie",
  policyEmpty: "Keine Geräterichtlinie konfiguriert",
  policyAllApplied: "Alle Richtlinien angewendet",
};

export type Translator = (key: string, fallback?: string) => string;

export function makeTranslator(locale: string, overrides?: Record<string, string>): Translator {
  const norm = String(locale || "en").toLowerCase();
  const base = norm.startsWith("de") ? { ...DEFAULT_EN_MESSAGES, ...FALLBACK_DE_MESSAGES } : DEFAULT_EN_MESSAGES;
  return (key: string, fallback?: string) => {
    if (overrides && typeof overrides[key] === "string" && overrides[key]) return overrides[key];
    if (typeof base[key] === "string") return base[key];
    return fallback ?? key;
  };
}

export function hasControlChars(raw: string): boolean {
  for (let i = 0; i < raw.length; i++) {
    const code = raw.charCodeAt(i);
    if (code <= 0x1f || code === 0x7f) return true;
  }
  return false;
}

export function validateHttpUrl(raw: string): string | null {
  if (typeof raw !== "string" || !raw) return null;
  if (hasControlChars(raw)) return null;
  if (raw.includes("\\") || raw.includes("/\\")) return null;
  const s = raw.trim();
  if (!s || s.startsWith("//") || s.includes("/\\") || s.includes("\\")) return null;
  if (!/^https?:\/\//i.test(s)) return null;
  try {
    const u = new URL(s);
    if (u.protocol !== "http:" && u.protocol !== "https:") return null;
    if (!u.hostname || u.username || u.password) return null;
    return u.toString();
  } catch {
    return null;
  }
}

export function validateSignInUrl(raw: string, baseOrigin?: string): string | null {
  if (typeof raw !== "string" || !raw) return null;
  if (hasControlChars(raw)) return null;
  if (raw.includes("\\") || raw.includes("/\\")) return null;
  const s = raw.trim();
  if (!s || s.startsWith("//")) return null;
  if (s.startsWith("/")) {
    const origin =
      baseOrigin && validateHttpUrl(baseOrigin)
        ? new URL(baseOrigin).origin
        : typeof window !== "undefined" && window.location?.origin && /^https?:\/\//i.test(window.location.origin)
          ? window.location.origin
          : "https://pig-roam.local";
    try {
      const u = new URL(s, origin);
      if (u.protocol !== "http:" && u.protocol !== "https:") return null;
      if (u.origin !== origin) return null;
      return s;
    } catch {
      return null;
    }
  }
  return validateHttpUrl(s);
}

export function isSafeHref(raw: string): boolean {
  if (typeof raw !== "string") return false;
  if (hasControlChars(raw)) return false;
  if (raw.includes("\\") || raw.includes("/\\")) return false;
  const s = raw.trim();
  if (!s) return false;
  if (s.startsWith("/") || s.startsWith("?") || s.startsWith("#")) return !s.startsWith("//");
  return validateHttpUrl(s) !== null;
}

export function el<K extends keyof HTMLElementTagNameMap>(
  tag: K,
  opts?: {
    className?: string;
    text?: string;
    attrs?: Record<string, string | number | boolean | undefined>;
    dataset?: Record<string, string | undefined>;
  }
): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag);
  if (opts?.className) node.className = opts.className;
  if (opts?.text !== undefined) node.textContent = opts.text;
  if (opts?.attrs) {
    for (const [k, v] of Object.entries(opts.attrs)) {
      if (v === undefined || v === false) continue;
      if (v === true) node.setAttribute(k, "");
      else node.setAttribute(k, String(v));
    }
  }
  if (opts?.dataset) {
    for (const [k, v] of Object.entries(opts.dataset)) {
      if (v !== undefined) node.dataset[k] = v;
    }
  }
  return node;
}

export function ensureChromeShellStyles(assetUrl: string): HTMLLinkElement | null {
  if (typeof document === "undefined" || !document.head) return null;
  const byId = typeof document.getElementById === "function" ? document.getElementById(STYLES_ID) : null;
  const existing = byId || document.querySelector(`link[data-pg-plugin="${PLUGIN_PKG}"]`);
  if (existing) return existing as HTMLLinkElement;
  if (!isSafeHref(assetUrl)) return null;
  const link = document.createElement("link");
  link.id = STYLES_ID;
  link.rel = "stylesheet";
  link.setAttribute("rel", "stylesheet");
  link.href = assetUrl;
  link.setAttribute("href", assetUrl);
  link.setAttribute("data-pg-plugin", PLUGIN_PKG);
  document.head.appendChild(link);
  return link;
}

export function formatCount(count: number, one: string, many: string): string {
  return count === 1 ? one : many.replace("{n}", String(count));
}

export function safeStorageGet(key: string): string | null {
  try {
    return typeof localStorage !== "undefined" ? localStorage.getItem(key) : null;
  } catch {
    return null;
  }
}

export function safeStorageSet(key: string, value: string): void {
  try {
    if (typeof localStorage !== "undefined") localStorage.setItem(key, value);
  } catch {
    // Storage denied or unavailable.
  }
}

export function safeStorageRemove(key: string): void {
  try {
    if (typeof localStorage !== "undefined") localStorage.removeItem(key);
  } catch {
    // Storage denied or unavailable.
  }
}
