// Shared types for PiG Roam's CSP-strict pure-TypeScript terminals GUI plugin.
// Mirrors upstream apps/p4/plugins/terminals contracts without React or browser WASM.

export type ConnectionState = "connecting" | "connected" | "disconnected";

export type TerminalRun =
  | { readonly kind: "running" }
  | { readonly kind: "ended"; readonly exitCode: number | null };

export type TerminalOpener =
  | { readonly kind: "user" }
  | { readonly kind: "agent" };

export type TerminalLocation = {
  readonly machine?: string;
  readonly folder?: string;
};

export type TerminalRow = {
  readonly terminal: string;
  readonly number: number;
  readonly name: string;
  readonly cwd: string;
  readonly shell?: string;
  readonly cols: number;
  readonly rows: number;
  readonly run: TerminalRun;
  readonly opener: TerminalOpener;
  readonly location: TerminalLocation;
  readonly createdAt?: string;
};

export type TerminalCell = {
  readonly Text: string;
  readonly Width: number;
  readonly Fg: number;
  readonly Bg: number;
  readonly Flags: number;
};

export type TerminalFrameRow = {
  readonly Y: number;
  readonly Cells: readonly TerminalCell[];
  readonly Wrapped: boolean;
};

export type TerminalCursor = {
  readonly X: number;
  readonly Y: number;
  readonly Style: "bar" | "block" | "underline" | "hollow" | string;
  readonly Blinking?: boolean;
  readonly Color?: number | null;
};

export type TerminalScrollbar = {
  readonly Total: number;
  readonly Offset: number;
  readonly Length: number;
};

export type TerminalFrame = {
  readonly Dirty: string;
  readonly Cols: number;
  readonly Rows: number;
  readonly Foreground: number;
  readonly Background: number;
  readonly Cursor?: TerminalCursor | null;
  readonly Changed?: readonly TerminalFrameRow[];
  readonly Scrollbar?: TerminalScrollbar | null;
  readonly MouseTracking?: boolean;
  readonly AlternateScroll?: boolean;
};

export type TerminalScreenSnapshot = {
  readonly terminal: string;
  readonly title: string;
  readonly reachable: boolean;
  readonly seq?: number;
  readonly ended?: boolean;
};

export type MachineRow = {
  readonly machine: string;
  readonly name: string;
  readonly status: "available" | "unavailable";
  readonly home?: string;
};

export type WhereState =
  | { readonly kind: "loading" }
  | { readonly kind: "nowhere" }
  | { readonly kind: "disabled"; readonly reason: string }
  | { readonly kind: "somewhere"; readonly cwd: string; readonly machine?: string; readonly label?: string };

export type OpenAt =
  | { readonly kind: "session" }
  | { readonly kind: "machine"; readonly machine: string };

export type StickyModifiers = {
  readonly ctrl: boolean;
  readonly alt: boolean;
};

export type KeyInput = {
  readonly code: string;
  readonly key: string;
  readonly ctrl?: boolean;
  readonly alt?: boolean;
  readonly shift?: boolean;
  readonly repeat?: boolean;
};

export type BusyPrompt = {
  readonly row: TerminalRow;
  readonly program: string;
};

export type PaneControls = {
  readonly where: WhereState;
  readonly machines: readonly MachineRow[];
  readonly sessionMachine?: string;
  readonly pending: boolean;
  readonly narrow: boolean;
  readonly engine?: string;
  readonly open: (at: OpenAt) => void;
  readonly show: (terminalId: string) => void;
  readonly kill: (row: TerminalRow) => void;
  readonly again: (row: TerminalRow) => void;
};

export type KeptOwnerRow =
  | { readonly kind: "session"; readonly sessionId?: string; readonly name: string; readonly archived?: boolean; readonly hidden?: boolean }
  | { readonly kind: "lost" };

export type MachineTerminalRow = {
  readonly kept: string;
  readonly number?: number;
  readonly name: string;
  readonly folder?: string;
  readonly startedAt: string;
  readonly exitCode: number | null;
  readonly owner: KeptOwnerRow;
};

export type ToolCallInput = {
  readonly id: string;
  readonly name: string;
  readonly args: string;
  readonly result: string;
  readonly status: "running" | "ok" | "err";
};

export type TerminalStateAPIResponse = {
  readonly plugin?: string;
  readonly engine?: string;
  readonly wasmUsed?: boolean;
  readonly frame?: TerminalFrame;
  readonly cols?: number;
  readonly rows?: number;
  readonly alternateScreen?: boolean;
  readonly text?: string;
  readonly scrollbar?: TerminalScrollbar;
  readonly dirty?: string;
};
