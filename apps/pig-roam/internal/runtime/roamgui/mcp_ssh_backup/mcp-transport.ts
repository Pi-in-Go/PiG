// Ported from upstream v1.10.0 plugins/mcp/transport-draft.ts (plus SSE transport support).
// Validates stdio, http, and sse MCP server transports and derives human-friendly server names.

import { isValidMcpEndpointUrl } from "./types.ts";

export type McpTransportKind = "http" | "sse" | "stdio";

export type McpTransport =
  | { readonly kind: "http"; readonly url: string }
  | { readonly kind: "sse"; readonly url: string }
  | {
      readonly kind: "stdio";
      readonly command: string;
      readonly args: readonly string[];
      readonly folder?: string;
    };

export interface TransportDraft {
  readonly kind: McpTransportKind;
  readonly url: string;
  readonly command: string;
  readonly folder: string;
}

export const NO_DRAFT: TransportDraft = { kind: "http", url: "", command: "", folder: "" };

/** Parses a shell-style command line with single/double quotes and backslash escapes. */
export function parseCommandLine(raw: string): { command: string; args: string[] } | undefined {
  const src = String(raw || "").trim();
  if (!src) return undefined;
  const words: string[] = [];
  let cur = "";
  let inSingle = false;
  let inDouble = false;
  let hasToken = false;

  for (let i = 0; i < src.length; i++) {
    const ch = src[i]!;
    if (inSingle) {
      if (ch === "'") inSingle = false;
      else cur += ch;
      continue;
    }
    if (inDouble) {
      if (ch === '"') inDouble = false;
      else if (ch === "\\" && i + 1 < src.length) {
        cur += src[++i]!;
      } else cur += ch;
      continue;
    }
    if (ch === "'") {
      inSingle = true;
      hasToken = true;
    } else if (ch === '"') {
      inDouble = true;
      hasToken = true;
    } else if (ch === "\\" && i + 1 < src.length) {
      cur += src[++i]!;
      hasToken = true;
    } else if (ch === " " || ch === "\t" || ch === "\n" || ch === "\r") {
      if (hasToken) {
        words.push(cur);
        cur = "";
        hasToken = false;
      }
    } else {
      cur += ch;
      hasToken = true;
    }
  }
  if (inSingle || inDouble) return undefined;
  if (hasToken) words.push(cur);
  if (words.length === 0 || !words[0]) return undefined;
  return { command: words[0], args: words.slice(1) };
}

function quoteWord(word: string): string {
  if (!word) return "''";
  if (/^[a-zA-Z0-9._/:@=-]+$/.test(word)) return word;
  return `'${word.replace(/'/g, "'\\''")}'`;
}

export function formatCommandLine(transport: Extract<McpTransport, { kind: "stdio" }>): string {
  return [transport.command, ...transport.args].map(quoteWord).join(" ");
}

export function draftOf(transport: McpTransport): TransportDraft {
  switch (transport.kind) {
    case "http":
      return { kind: "http", url: transport.url, command: "", folder: "" };
    case "sse":
      return { kind: "sse", url: transport.url, command: "", folder: "" };
    case "stdio":
      return {
        kind: "stdio",
        url: "",
        command: formatCommandLine(transport),
        folder: transport.folder ?? "",
      };
  }
}

export type CheckedTransport =
  | { readonly kind: "ready"; readonly transport: McpTransport }
  | { readonly kind: "missing"; readonly key: "missingUrl" | "missingCommand" | "badFolder" };

export function checkedTransport(draft: TransportDraft): CheckedTransport {
  if (draft.kind === "http" || draft.kind === "sse") {
    const url = draft.url.trim();
    if (!isValidMcpEndpointUrl(url)) return { kind: "missing", key: "missingUrl" };
    return { kind: "ready", transport: { kind: draft.kind, url } };
  }
  const words = parseCommandLine(draft.command);
  if (!words) return { kind: "missing", key: "missingCommand" };
  const folder = draft.folder.trim();
  if (folder !== "" && !folder.startsWith("/")) return { kind: "missing", key: "badFolder" };
  return {
    kind: "ready",
    transport: {
      kind: "stdio",
      command: words.command,
      args: [...words.args],
      ...(folder === "" ? {} : { folder }),
    },
  };
}

export function sameTransport(a: McpTransport, b: McpTransport): boolean {
  if (a.kind !== b.kind) return false;
  if (a.kind === "stdio" && b.kind === "stdio") {
    if (a.command !== b.command || (a.folder ?? "") !== (b.folder ?? "")) return false;
    if (a.args.length !== b.args.length) return false;
    return a.args.every((arg, i) => arg === b.args[i]);
  }
  return (a as { url: string }).url === (b as { url: string }).url;
}

const GENERIC_HOSTS = new Set(["mcp", "www", "api"]);

/** Derives a suggested server name from an HTTP/SSE URL host or stdio command/runner target. */
export function nameOf(transport: McpTransport): string {
  if (transport.kind === "http" || transport.kind === "sse") {
    try {
      const host = new URL(transport.url).hostname;
      if (/^[0-9.]+$/.test(host) || host.startsWith("[")) return host;
      const words = host.split(".");
      const first = words.length > 2 && GENERIC_HOSTS.has(words[0]!) ? words[1] : words[0];
      return first || host;
    } catch {
      return "";
    }
  }
  const named = transport.args.find((arg) => !arg.startsWith("-")) ?? transport.command;
  return (
    named
      .split("/")
      .filter((part) => part !== "")
      .at(-1) ?? named
  );
}

/** Formats a validated transport as an mcp.json entry object (redacting nothing secret because none are accepted). */
export function transportToConfigSnippet(name: string, transport: McpTransport): string {
  const safeName = name.trim() || nameOf(transport) || "server";
  const entry: Record<string, unknown> =
    transport.kind === "stdio"
      ? {
          command: transport.command,
          ...(transport.args.length > 0 ? { args: [...transport.args] } : {}),
          ...(transport.folder ? { cwd: transport.folder } : {}),
        }
      : {
          type: transport.kind,
          transport: transport.kind,
          url: transport.url,
        };
  return JSON.stringify({ mcpServers: { [safeName]: entry } }, null, 2);
}
