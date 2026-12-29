// SPDX-License-Identifier: MIT
// One changed file in the Changes pane, from upstream plugins/vcs/file-section.tsx: its head (how it changed, its path,
// its added and removed lines, All lines, Viewed, collapse) over its diff. The patch is asked only once the open section
// stayed near the screen for a moment, a few at a time (`LoadSlots`), so a range of many files asks for the ones read;
// a patch too large to draw fast shows on request. The path opens the file in a tab of its own.

import type { VcsGitApi } from "./api_client.ts";
import { DiffColors } from "./diff_colors.ts";
import { renderDiffLines } from "./diff_lines.ts";
import type { DiffLayout } from "./diff_viewer.ts";
import { icon } from "./icons.ts";
import { vcsMessages } from "./messages.ts";
import { type ParsedPatch, parsePatch } from "./patch.ts";
import { btn, type ChangedFile, el, errorTextOf, type FilePatch, type FileStatus, replaceAll, type ShellLike, type VcsRange } from "./types.ts";

/** How long a section stays near the screen before its patch is asked. */
const NEAR_DWELL_MS = 150;
/** The longest patch drawn as it comes, so one file never holds up the page. */
const LARGE_PATCH = 256 * 1024;

/** Loads that run at once, the rest waiting in turn. One no longer wanted when its turn comes is not run. */
export class LoadSlots {
  private running = 0;
  private readonly waiting: (() => void)[] = [];
  constructor(private readonly max: number) {}

  async run<T>(load: () => Promise<T>, wanted: () => boolean): Promise<T | undefined> {
    if (this.running < this.max) this.running++;
    else await new Promise<void>((turn) => this.waiting.push(turn));
    try {
      return wanted() ? await load() : undefined;
    } finally {
      const next = this.waiting.shift();
      if (next) next();
      else this.running--;
    }
  }
}

/** What a section shows, and the pane's read it is of: another `generation` asks its patch again. */
export interface SectionState {
  readonly file: ChangedFile;
  readonly range: VcsRange;
  readonly generation: number;
  readonly layout: DiffLayout;
  readonly opened: boolean;
  readonly viewed: boolean;
  readonly stale: boolean;
}

export interface SectionHost {
  readonly api: VcsGitApi;
  readonly shell: ShellLike | undefined;
  readonly slots: LoadSlots;
  onOpen(path: string, open: boolean): void;
  onViewed(path: string, viewed: boolean): void;
  /** Opens a file of the repository; none for a file outside the chat's folder. */
  openFile(path: string): (() => void) | undefined;
}

const STATUS_LETTERS: Readonly<Record<FileStatus, string>> = {
  added: "A",
  modified: "M",
  deleted: "D",
  renamed: "R",
  copied: "C",
  typechange: "T",
};

export function statusLetter(status: FileStatus): HTMLElement {
  const letter = el("span", "vcs-status", STATUS_LETTERS[status]);
  letter.setAttribute("data-status", status);
  letter.title = vcsMessages.status[status];
  return letter;
}

/** The added and removed lines, as `count` writes them; empty without any. */
export function countsOf(additions: number, deletions: number, count: (n: number) => string = String): HTMLElement {
  const counts = el("span", "vcs-counts");
  if (additions > 0) counts.append(el("span", "vcs-added", `+${count(additions)}`));
  if (deletions > 0) counts.append(el("span", "vcs-removed", `−${count(deletions)}`));
  return counts;
}

type Loaded = { readonly text: string; readonly cut: boolean; readonly parsed: ParsedPatch | undefined };

export class FileSection {
  readonly node = el("section", "vcs-file");
  private readonly head = el("header", "vcs-file-head");
  private readonly body = el("div", "vcs-file-body");
  private readonly renamed = el("p", "vcs-note");
  private readonly whole = btn("", "vcs-quiet vcs-all-lines", () => {
    this.full = !this.full;
    this.show();
  });
  private readonly chevron = btn("", "vcs-icon-button vcs-chevron", () => {
    const { file, viewed } = this.state!;
    if (viewed) this.host.onViewed(file.path, false);
    else this.host.onOpen(file.path, !this.open);
  });
  private readonly viewedBox = el("input");
  private readonly colors: DiffColors | undefined;
  private state: SectionState | undefined;
  private seen = typeof IntersectionObserver === "undefined";
  private dwell: ReturnType<typeof setTimeout> | undefined;
  private readonly observer: IntersectionObserver | undefined;
  private full = false;
  private shownLarge = false;
  private asked = "";
  private loaded: Loaded | undefined;
  private failed = "";
  private disposed = false;
  private drawnHead = "";
  private drawnBody: readonly unknown[] = [];

  constructor(readonly path: string, private readonly host: SectionHost) {
    this.node.setAttribute("data-vcs-file", path);
    this.colors = host.shell?.apiFetch ? new DiffColors(host.shell) : undefined;
    this.viewedBox.type = "checkbox";
    this.viewedBox.setAttribute("data-vcs-viewed", "");
    this.viewedBox.addEventListener("change", () => host.onViewed(path, this.viewedBox.checked));
    this.whole.setAttribute("aria-label", vcsMessages.allLinesFor(path));
    this.observer = this.seen ? undefined : new IntersectionObserver((entries) => {
      const near = entries.at(-1)!.isIntersecting;
      clearTimeout(this.dwell);
      if (near) this.dwell = setTimeout(() => {
        this.seen = true;
        this.observer!.disconnect();
        this.show();
      }, NEAR_DWELL_MS);
    }, { rootMargin: "100% 0px" });
    this.observer?.observe(this.node);
  }

  private get open(): boolean {
    return this.state!.opened && !this.state!.viewed;
  }

  update(state: SectionState): void {
    this.state = state;
    this.show();
  }

  dispose(): void {
    this.disposed = true;
    clearTimeout(this.dwell);
    this.observer?.disconnect();
    this.colors?.reset(false);
  }

  private show(): void {
    this.drawHead();
    this.drawBody();
    void this.load();
  }

  private async load(): Promise<void> {
    const { file, range, generation, stale } = this.state!;
    if (!this.seen || !this.open || stale || file.binary) return;
    const key = JSON.stringify([range.from, range.to, generation, file.previous, this.full]);
    if (key === this.asked) return;
    this.asked = key;
    const wanted = () => !this.disposed && this.asked === key;
    let patch: FilePatch | undefined;
    let failed = "";
    try {
      patch = await this.host.slots.run(() => this.host.api.getPatch(range, file, this.full), wanted);
    } catch (err) {
      failed = errorTextOf(err, vcsMessages.loadFailedDiff);
    }
    if (!wanted()) return;
    this.failed = failed;
    if (failed || !patch) this.loaded = undefined;
    // The same text again stays as it is drawn, with what the reader selected in it.
    else if (patch.text !== this.loaded?.text || patch.cut !== this.loaded.cut)
      this.loaded = { ...patch, parsed: patch.text.length <= LARGE_PATCH || this.shownLarge ? parsePatch(patch.text) : undefined };
    this.drawHead();
    this.drawBody();
  }

  private drawHead(): void {
    const { file, stale, viewed } = this.state!;
    const { parsed, cut } = this.loaded ?? {};
    // A complete patch of notes alone has no context to show.
    const named = !!parsed && !cut && parsed.rows.length === 0 && parsed.notes.length > 0;
    const context = !file.binary && file.status !== "added" && file.status !== "deleted" && !named;
    const open = this.open;
    this.viewedBox.checked = viewed;
    for (const control of [this.viewedBox, this.whole, this.chevron]) control.disabled = stale;
    const from = JSON.stringify([file, open, context, this.full]);
    if (from === this.drawnHead) return;
    this.drawnHead = from;
    this.chevron.setAttribute("aria-expanded", String(open));
    this.chevron.setAttribute("aria-label", open ? vcsMessages.collapse : vcsMessages.expand);
    replaceAll(this.chevron, icon(open ? "open" : "closed"));
    this.whole.setAttribute("aria-pressed", String(this.full));
    replaceAll(this.whole, this.full && icon("check"), document.createTextNode(vcsMessages.allLines));

    const label = el("span", "vcs-file-label");
    const counts = countsOf(file.additions, file.deletions);
    if (counts.textContent!.length > 10) label.setAttribute("data-long", "");
    const openFile = this.host.openFile(file.path);
    const path = btn("", "vcs-file-path", () => openFile?.());
    path.disabled = !openFile;
    path.title = openFile ? `${vcsMessages.openFile}: ${file.path}` : file.path;
    path.setAttribute("data-vcs-open-file", "");
    const at = file.path.lastIndexOf("/") + 1;
    if (at > 0) path.append(el("span", "vcs-folder", file.path.slice(0, at)));
    path.append(el("span", "vcs-name", file.path.slice(at)));
    label.append(path);
    if (counts.childNodes.length > 0) label.append(counts);

    const tools = el("span", "vcs-file-tools");
    if (context) tools.append(this.whole);
    const viewedLabel = el("label", "vcs-viewed");
    viewedLabel.append(this.viewedBox, document.createTextNode(vcsMessages.viewed));
    tools.append(viewedLabel);
    const focus = this.head.contains(document.activeElement) ? document.activeElement as HTMLElement : undefined;
    replaceAll(this.head, this.chevron, statusLetter(file.status), label, tools);
    if (focus && this.head.contains(focus)) focus.focus({ preventScroll: true });
    this.renamed.textContent = file.previous ? vcsMessages.renamedFrom(file.previous) : "";
    replaceAll(this.node, this.head, file.previous !== undefined && open && this.renamed, open && this.body);
  }

  private drawBody(): void {
    const { file, layout } = this.state!;
    if (!this.open) return;
    const from = [file.binary, layout, this.loaded?.text, this.loaded?.cut, this.loaded?.parsed, this.failed];
    if (from.length === this.drawnBody.length && from.every((value, i) => value === this.drawnBody[i])) return;
    this.colors?.reset(from[2] === this.drawnBody[2]);
    this.drawnBody = from;
    const { text, cut, parsed } = this.loaded ?? {};
    const note = (words: string) => el("p", "vcs-note", words);
    if (file.binary || parsed?.notes.some(({ kind }) => kind === "binary")) return replaceAll(this.body, note(vcsMessages.binaryFile));
    if (this.failed) return replaceAll(this.body, errorLine(this.failed));
    if (text === undefined) return replaceAll(this.body, note(vcsMessages.loading));
    if (!parsed) {
      const held = el("div", "vcs-large");
      const show = btn(vcsMessages.showDiff, "vcs-button", () => {
        this.shownLarge = true;
        this.loaded = { ...this.loaded!, parsed: parsePatch(text) };
        this.drawHead();
        this.drawBody();
      });
      show.setAttribute("data-vcs-show-large", "");
      held.append(note(vcsMessages.largeDiff(Math.round(text.length / 1024))), show);
      return replaceAll(this.body, held);
    }
    if (parsed.rows.length === 0) return replaceAll(this.body, note(vcsMessages.textUnchanged));
    const { node, cells } = renderDiffLines(parsed, layout);
    replaceAll(this.body, node, cut && note(vcsMessages.patchCut));
    this.colors?.show(node, file.path, parsed, cells);
  }
}

export function errorLine(text: string): HTMLElement {
  const line = el("p", "vcs-error", text);
  line.setAttribute("role", "alert");
  return line;
}
