// Widget file download helper (`pi.download`): sanitizes untrusted widget filenames and
// coordinates user-confirmed octet-stream saves from sandboxed widget frames.
// Upstream: apps/roam/plugins/html-widgets/download-name.ts, bridge-message.ts, download.tsx (36040204).

/** The longest name, in UTF-8 bytes: within every file system's 255, with room for a browser's " (1)". */
const NAME_BYTES_MAX = 200;

/** The longest ending after the last dot that counts as an extension, the dot included. */
const EXTENSION_MAX = 17;

/** The most of a widget's text that is looked at. */
const TEXT_MAX = 4_096;

/** The longest id a download message may carry. */
const ID_MAX = 64;

/** How long a saved file's object URL stays valid before revocation (10 minutes). */
const ADDRESS_MS = 10 * 60_000;

const ENCODER = new TextEncoder();

export interface WidgetDownloadMessage {
  readonly kind: "download";
  readonly id: string;
  readonly file: Blob;
  readonly name: string;
}

export type WidgetDownloadAnswer =
  | { readonly ok: true; readonly saved: boolean }
  | { readonly ok: false; readonly error: string };

/**
 * Sanitizes `text` as a plain file name: strips format/bidi (`\p{Cf}`) and control (`\p{Cc}`) characters,
 * collapses whitespace to single spaces, replaces path/Windows-forbidden characters with `_`, trims
 * leading/trailing dots and spaces, and truncates UTF-8 bytes to `NAME_BYTES_MAX` before the extension.
 * Falls back to `"download"` when nothing remains.
 */
export function downloadName(text: string): string {
  const sliced = text.slice(0, TEXT_MAX);
  const wellFormed = typeof (sliced as string & { toWellFormed?: () => string }).toWellFormed === "function"
    ? (sliced as string & { toWellFormed: () => string }).toWellFormed()
    : sliced;
  const name = wellFormed
    .replace(/\p{Cf}/gu, "")
    .replace(/[\s\p{Cc}]+/gu, (run) => (/\s/.test(run) ? " " : ""))
    .replace(/[/\\:*?"<>|]/g, "_")
    .replace(/^[. ]+|[. ]+$/g, "");
  if (name === "") return "download";
  const dot = name.lastIndexOf(".");
  const extension = dot > 0 && name.length - dot <= EXTENSION_MAX ? name.slice(dot) : "";
  let room = NAME_BYTES_MAX - ENCODER.encode(extension).length;
  let base = "";
  for (const character of name.slice(0, name.length - extension.length)) {
    room -= ENCODER.encode(character).length;
    if (room < 0) break;
    base += character;
  }
  return `${base.trimEnd()}${extension}`;
}

/** Validates an untrusted bridge `download` message from a sandboxed widget frame. */
export function parseWidgetDownloadMessage(data: unknown): WidgetDownloadMessage | undefined {
  if (!data || typeof data !== "object" || Array.isArray(data)) return undefined;
  const msg = data as Record<string, unknown>;
  if (msg.kind !== "download") return undefined;
  if (typeof msg.id !== "string" || msg.id === "" || msg.id.length > ID_MAX) return undefined;
  if (typeof Blob === "undefined" || !(msg.file instanceof Blob)) return undefined;
  if (typeof msg.name !== "string") return undefined;
  return { kind: "download", id: msg.id, file: msg.file, name: downloadName(msg.name) };
}

/** Saves `file` as `name` through a neutral `application/octet-stream` download link. */
export function saveWidgetDownload(
  file: Blob,
  name: string,
  deps?: {
    createObjectURL?: (blob: Blob) => string;
    revokeObjectURL?: (url: string) => void;
    createAnchor?: () => { href: string; download: string; click(): void };
    scheduleRevoke?: (fn: () => void, ms: number) => void;
  },
): void {
  const createObjectURL = deps?.createObjectURL ?? ((b: Blob) => URL.createObjectURL(b));
  const revokeObjectURL = deps?.revokeObjectURL ?? ((u: string) => URL.revokeObjectURL(u));
  const createAnchor = deps?.createAnchor ?? (() => document.createElement("a"));
  const scheduleRevoke = deps?.scheduleRevoke ?? ((fn: () => void, ms: number) => { setTimeout(fn, ms); });

  const url = createObjectURL(file.slice(0, file.size, "application/octet-stream"));
  const link = createAnchor();
  link.href = url;
  link.download = name;
  link.click();
  scheduleRevoke(() => revokeObjectURL(url), ADDRESS_MS);
}

/** Coordinates one-at-a-time user confirmation for `pi.download` requests from a widget frame. */
export function createWidgetDownloadController(opts: {
  isVisible: () => boolean;
  onAsk: (ask: { readonly file: Blob; readonly name: string; readonly confirm: () => void; readonly cancel: () => void }) => void;
  save?: (file: Blob, name: string) => void;
}) {
  let open = false;
  const doSave = opts.save ?? ((file: Blob, name: string) => saveWidgetDownload(file, name));
  return {
    request(file: Blob, name: string, answer: (outcome: WidgetDownloadAnswer) => void): void {
      if (!opts.isVisible()) {
        answer({ ok: false, error: "pi.download: the widget is behind another pane" });
        return;
      }
      if (open) {
        answer({ ok: false, error: "pi.download: another file waits for the person's answer" });
        return;
      }
      open = true;
      let settled = false;
      const finish = (saved: boolean) => {
        if (settled) return;
        settled = true;
        open = false;
        answer({ ok: true, saved });
      };
      opts.onAsk({
        file,
        name: downloadName(name),
        confirm: () => {
          doSave(file, downloadName(name));
          finish(true);
        },
        cancel: () => finish(false),
      });
    },
  };
}
