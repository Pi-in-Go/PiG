// Port of upstream apps/p4/plugins/terminals/tool-names.ts and call-line.ts.

export const TERMINAL_TOOLS = "terminal";
export const OPEN_TOOL = "terminal__open";
export const SEND_TOOL = "terminal__send";
export const READ_TOOL = "terminal__read";
export const CAPTURE_TOOL = "terminal__capture";
export const LIST_TOOL = "terminal__list";
export const CLOSE_TOOL = "terminal__close";

export const ALL_TERMINAL_TOOLS = [
  OPEN_TOOL,
  SEND_TOOL,
  READ_TOOL,
  CAPTURE_TOOL,
  LIST_TOOL,
  CLOSE_TOOL,
] as const;

export type TerminalToolName = (typeof ALL_TERMINAL_TOOLS)[number];
export type LineOf = (args: Record<string, unknown>) => string;
export type UsedTerminal = { readonly terminal: string; readonly window: number };

function prefixed(prefix: string, value: unknown): string {
  return typeof value === "string" && value !== "" ? `${prefix}${value}` : "";
}

function windowOf(args: Record<string, unknown>): string {
  return typeof args.window === "number" || typeof args.window === "string" ? String(args.window) : "?";
}

function keysOf(args: Record<string, unknown>): string {
  if (!Array.isArray(args.keys)) return "";
  return args.keys
    .filter((key): key is string => typeof key === "string")
    .map((key) => (key === "" || /[\s"]/.test(key) ? JSON.stringify(key) : key))
    .join(" ");
}

function untilOf(args: Record<string, unknown>): string {
  return typeof args.match === "string" ? ` until /${args.match}/` : "";
}

export const CALL_LINES: Readonly<Record<string, LineOf>> = {
  [OPEN_TOOL]: (args) => `open${prefixed(" ", args.name)}${prefixed(": ", args.command)}${untilOf(args)}`,
  [SEND_TOOL]: (args) => `send ${windowOf(args)}: ${keysOf(args)}${untilOf(args)}`,
  [READ_TOOL]: (args) => `read ${windowOf(args)}${untilOf(args)}`,
  [CAPTURE_TOOL]: (args) => `capture ${windowOf(args)}`,
  [LIST_TOOL]: () => "list",
  [CLOSE_TOOL]: (args) => `close ${windowOf(args)}`,
};

export function parseJsonObject(raw: unknown): Record<string, unknown> | undefined {
  if (typeof raw === "object" && raw !== null && !Array.isArray(raw)) {
    return raw as Record<string, unknown>;
  }
  if (typeof raw !== "string" || !raw.trim()) return undefined;
  try {
    const parsed: unknown = JSON.parse(raw);
    if (typeof parsed === "object" && parsed !== null && !Array.isArray(parsed)) {
      return parsed as Record<string, unknown>;
    }
  } catch {
    return undefined;
  }
  return undefined;
}

export function callLine(toolName: string, rawArgs: unknown): string {
  const fn = CALL_LINES[toolName];
  const args = parseJsonObject(rawArgs) ?? {};
  return fn ? fn(args) : toolName;
}

export function usedTerminal(rawResult: unknown): UsedTerminal | undefined {
  const obj = parseJsonObject(rawResult);
  if (!obj) return undefined;
  const details = parseJsonObject(obj.details) ?? obj;
  const terminal = typeof details.terminal === "string" ? details.terminal.trim() : "";
  const win = typeof details.window === "number" ? details.window : Number(details.window);
  if (!terminal || !Number.isFinite(win)) return undefined;
  return { terminal, window: win };
}
