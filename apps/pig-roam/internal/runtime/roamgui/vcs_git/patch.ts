// Unified diff parser ported from upstream apps/p4/plugins/vcs/patch.ts.
// Pure TypeScript, zero DOM/framework dependencies.

export type Change = "same" | "add" | "remove";

export type DiffRow =
  | {
      readonly kind: "hunk";
      readonly oldStart: number;
      readonly newStart: number;
      readonly section: string;
      readonly header: string;
    }
  | {
      readonly kind: "line";
      readonly change: Change;
      readonly old: number | undefined;
      readonly new: number | undefined;
      readonly text: string;
      readonly oldIndex: number | undefined;
      readonly newIndex: number | undefined;
      readonly noNewline: boolean;
    };

export type PatchNote =
  | { readonly kind: "binary" }
  | { readonly kind: "renamed"; readonly from: string }
  | { readonly kind: "copied"; readonly from: string }
  | { readonly kind: "mode"; readonly from: string; readonly to: string }
  | { readonly kind: "new"; readonly mode: string }
  | { readonly kind: "deleted"; readonly mode: string };

export interface ParsedPatch {
  readonly path: string;
  readonly notes: readonly PatchNote[];
  readonly rows: readonly DiffRow[];
  readonly old: readonly string[];
  readonly new: readonly string[];
}

const HUNK = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@ ?(.*)$/;

function lineRow(
  change: Change,
  oldNumber: number | undefined,
  newNumber: number | undefined,
  text: string,
  oldIndex: number | undefined,
  newIndex: number | undefined,
): DiffRow {
  return {
    kind: "line",
    change,
    old: oldNumber,
    new: newNumber,
    text,
    oldIndex,
    newIndex,
    noNewline: false,
  };
}

function noteOf(line: string): PatchNote | undefined {
  if (line.startsWith("Binary files ") || line === "GIT binary patch") return { kind: "binary" };
  if (line.startsWith("rename from ")) return { kind: "renamed", from: line.slice("rename from ".length) };
  if (line.startsWith("copy from ")) return { kind: "copied", from: line.slice("copy from ".length) };
  if (line.startsWith("new file mode ")) return { kind: "new", mode: line.slice("new file mode ".length) };
  if (line.startsWith("deleted file mode ")) return { kind: "deleted", mode: line.slice("deleted file mode ".length) };
  if (line.startsWith("old mode ")) return { kind: "mode", from: line.slice("old mode ".length), to: "" };
  if (line.startsWith("new mode ")) return { kind: "mode", from: "", to: line.slice("new mode ".length) };
  return undefined;
}

function filePathFromHeader(line: string): string {
  const m = line.match(/^diff --git a\/(.+?) b\/(.+)$/);
  if (m) return m[2]!;
  return line.slice("diff --git ".length).trim();
}

/** Parses a single file's unified diff (or the first file in a multi-file diff). */
export function parsePatch(text: string): ParsedPatch {
  const parts = parseMultiPatch(text);
  if (parts.length > 0) return parts[0]!;
  return { path: "", notes: [], rows: [], old: [], new: [] };
}

/** Splits and parses a unified diff containing one or more `diff --git` sections. */
export function parseMultiPatch(text: string): ParsedPatch[] {
  const normalized = (text || "").replace(/\r\n/g, "\n");
  if (!normalized.trim()) return [];
  const rawLines = normalized.split("\n");
  if (rawLines.at(-1) === "") rawLines.pop();

  const sections: string[][] = [];
  let current: string[] = [];
  for (const line of rawLines) {
    if (line.startsWith("diff --git ") && current.length > 0) {
      sections.push(current);
      current = [line];
    } else {
      current.push(line);
    }
  }
  if (current.length > 0) sections.push(current);

  const result: ParsedPatch[] = [];
  for (const lines of sections) {
    let path = "";
    const notes: PatchNote[] = [];
    const rows: DiffRow[] = [];
    const oldLines: string[] = [];
    const newLines: string[] = [];
    let at = 0;

    for (; at < lines.length; at++) {
      const line = lines[at]!;
      if (line.startsWith("diff --git ")) {
        path = filePathFromHeader(line);
        continue;
      }
      if (line.startsWith("+++ b/") && !path) {
        path = line.slice("+++ b/".length);
        continue;
      }
      if (line.startsWith("@@")) break;
      const note = noteOf(line);
      const last = notes.at(-1);
      if (note?.kind === "mode" && last?.kind === "mode") {
        notes[notes.length - 1] = { ...last, to: note.to };
      } else if (note !== undefined) {
        notes.push(note);
      }
    }

    let oldNumber = 0;
    let newNumber = 0;
    for (; at < lines.length; at++) {
      const line = lines[at]!;
      const hunk = HUNK.exec(line);
      if (hunk !== null) {
        oldNumber = Number(hunk[1]);
        newNumber = Number(hunk[2]);
        rows.push({
          kind: "hunk",
          oldStart: oldNumber,
          newStart: newNumber,
          section: hunk[3] ?? "",
          header: line,
        });
        continue;
      }
      if (line.startsWith("\\")) {
        const last = rows.at(-1);
        if (last?.kind === "line") {
          rows[rows.length - 1] = { ...last, noNewline: true };
        }
        continue;
      }
      const sign = line[0];
      const code = line.slice(1);
      if (sign === "+") {
        rows.push(lineRow("add", undefined, newNumber++, code, undefined, newLines.push(code) - 1));
      } else if (sign === "-") {
        rows.push(lineRow("remove", oldNumber++, undefined, code, oldLines.push(code) - 1, undefined));
      } else if (sign === " " || line === "") {
        rows.push(lineRow("same", oldNumber++, newNumber++, code, oldLines.push(code) - 1, newLines.push(code) - 1));
      }
    }

    result.push({ path, notes, rows, old: oldLines, new: newLines });
  }
  return result;
}
