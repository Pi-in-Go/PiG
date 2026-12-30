// Localized text catalog ported from upstream apps/p4/plugins/terminals/messages.ts.

const NUMBER_FORMAT = new Intl.NumberFormat("en");

export const MESSAGES = {
  title: "Terminals",
  loading: "Loading…",
  numbered: (name: string, number: number) => `${name} · ${number}`,
  untitled: (number: number) => `Terminal ${number}`,
  byAgent: "Opened by the agent",
  terminals: "Terminals",
  unseenOthers: "Another terminal has new output or ended",
  unseen: "new output",
  exitedShort: (code: number) => `exited ${code}`,
  endedShort: "ended",
  newTerminal: "New terminal",
  resizeList: "Resize the list of terminals",
  newTerminalAt: (where: string) => `New terminal: ${where}`,
  newTerminalOn: "New terminal on another machine…",
  opensAt: (where: string) => `Opens on ${where}`,
  newElsewhere: "On another machine…",
  machineFolder: (machine: string, folder: string) => `${machine} · ${folder}`,
  machineGone: "a machine no longer here",
  thisDevice: "This device",
  empty: "No terminals in this session",
  noTerminals: "No terminals",
  nowhere: "This session works nowhere, so no terminal can open here.",
  remoteDisabled: "Terminals are disabled for remote access. Restart with --allow-remote-terminal or open locally.",
  kill: (number: number) => `Kill terminal ${number}`,
  remove: (number: number) => `Remove terminal ${number}`,
  killTitle: (number: number) => `Kill terminal ${number}?`,
  killText: (program: string) => `${program} is running in this terminal. Killing the terminal ends it.`,
  killUnknown: "A program might be running in this terminal. Killing the terminal ends it.",
  killAct: "Kill",
  cancel: "Cancel",
  exited: (code: number) => `Exited with code ${code}`,
  exitedUnknown: "Exited",
  startAgain: "Start again here",
  running: "Running",
  noKept: "No terminal of this PiG Roam runs on this machine.",
  keptInSessions: "Terminals in sessions",
  keptLost: "Terminals not in a session",
  keptUnnamed: "A terminal",
  keptHiddenSession: "a session you can't see",
  keptArchived: (session: string) => `${session} (archived)`,
  keptWhere: (folder: string, state: string) => `${folder} · ${state}`,
  keptSince: (time: string) => `since ${time}`,
  killKeptTitle: "Kill the terminal?",
  killKeptText: "Its program ends.",
  killKeptSession: (session: string) => `Its program ends, and it leaves ${session}.`,
  connecting: "Connecting…",
  unreachable: "The machine can't be reached now.",
  input: "Terminal input",
  keys: "Extra keys",
  toggleKeys: "Keys",
  ctrl: "Ctrl",
  alt: "Alt",
  esc: "Esc",
  tabKey: "Tab",
  up: "Up",
  down: "Down",
  left: "Left",
  right: "Right",
  paste: "Paste",
  pasteTouch: "The clipboard can't be read. Long-press the terminal to paste.",
  pasteKey: (key: string) => `The clipboard can't be read. Press ${key} in the terminal to paste.`,
  cardTerminal: "Terminal",
  cardTerminalLine: (line: string) => `Terminal ${line}`,
  cardTerminals: (count: number, place: "first" | "later" = "first") =>
    `${place === "first" ? "Used" : "used"} ${count === 1 ? "a terminal" : `terminals ${NUMBER_FORMAT.format(count)} times`}`,
  cardOpenTerminal: (window: number) => `Open terminal ${window}`,
  restarting: "Terminals are restarting. Try again in a moment.",
  noTerminal: "This terminal no longer exists.",
  noSignIn: "Terminals open only in a signed-in browser.",
  unknownKey: (key: string) => `${key} is no key name.`,
} as const;

/** The segments of a deep folder its words keep: its last ones. */
const KEPT_SEGMENTS = 2;

/** `folder` from `home` (`~`) or its root, cut to its last segments after "…" when it is deeper (`~/…/apps/web`). */
export function shortFolder(folder: string, home?: string): string {
  const separator = /^([A-Za-z]:|\\\\)/.test(folder) ? "\\" : "/";
  const names = (path: string) => path.split(/[\\/]/).filter(Boolean);
  const root = names(home ?? "");
  const whole = names(folder);
  const inHome = root.length > 0 && root.every((name, at) => name === whole[at]);
  const below = inHome ? whole.slice(root.length) : whole;
  if (below.length <= KEPT_SEGMENTS) return inHome ? ["~", ...below].join(separator) : folder;
  return [...(inHome ? ["~"] : []), "…", ...below.slice(-KEPT_SEGMENTS)].join(separator);
}

export function formatLocationWords(
  machineName: string | undefined,
  folder: string | undefined,
  home?: string,
): { text: string; full: string } | undefined {
  const m = (machineName || "").trim() || MESSAGES.thisDevice;
  const f = (folder || "").trim();
  if (!f && !machineName) return undefined;
  return {
    text: MESSAGES.machineFolder(m, f ? shortFolder(f, home) : "~"),
    full: f ? `${m} · ${f}` : m,
  };
}

export function formatSinceTime(iso: string): string {
  const raw = String(iso || "").trim();
  if (!raw) return "unknown";
  const date = new Date(raw);
  if (Number.isNaN(date.getTime())) return raw;
  try {
    return date.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
  } catch {
    return raw.slice(11, 16) || raw;
  }
}
