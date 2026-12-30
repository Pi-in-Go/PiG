// SPDX-License-Identifier: MIT
// The Changes pane, from upstream plugins/vcs/changes-pane.tsx and file-tree.tsx: the repository a chat works in, as a
// pull request shows it. Its head says the branch and its base, with the layout and Refresh; under it two parts, each
// scrolling on its own: the navigator (the revisions, all changes, the uncommitted ones, each commit since the base: a
// click shows one alone, Shift-click a span; then the range's files as a tree) and the diffs (every file's, or one
// picked file's in a long range or a new folder). A wide pane puts them side by side; a narrow one folds the navigator
// into a bar over the diffs. The pane reads the repository as it opens, on Refresh, and when it changed.

import type { VcsGitApi } from "./api_client.ts";
import type { DiffLayout } from "./diff_viewer.ts";
import { countsOf, errorLine, FileSection, LoadSlots, type SectionHost, statusLetter } from "./file_section.ts";
import { icon } from "./icons.ts";
import { vcsMessages } from "./messages.ts";
import { type TreeNode, treeLineCount, treeOf } from "./tree_model.ts";
import { btn, type ChangedFile, type ChangedFiles, el, errorTextOf, replaceAll, type Revision, type ShellLike, type Stack, type VcsRange } from "./types.ts";
import { watchRepository } from "./watch_repository.ts";

/** More files than this in a range: no list of every diff, a pick in the file list shows one. */
const MANY_FILES = 100;
/** More changed lines than this in a file: its diff in the list of every diff waits for a click. */
const MANY_LINES = 2000;
/** How many patches a pane asks for at once. */
const PATCHES_AT_ONCE = 4;
/** What the reader does to scroll: any of it ends a jump's hold on its file. */
const READER_SCROLLS = ["wheel", "touchstart", "pointerdown", "keydown"] as const;

/** A range as the reader picked it: all changes, or revisions by id (`anchor` where Shift extends from). */
type Picked = { readonly anchor: string; readonly other: string } | undefined;

/** Every listed file's diff, scrolled to `path` when it is picked, or one file's alone. */
type Shown = { readonly kind: "all"; readonly path: string } | { readonly kind: "one"; readonly path: string; readonly file: ChangedFile } | undefined;

/** The answer for an opened new folder: its files, or why there are none. */
type Branch = { readonly changed?: ChangedFiles; readonly error?: string };

/** The files of a range as they were read; `generation` tells one read from the next. */
interface Listing {
  readonly range: VcsRange;
  readonly changed: ChangedFiles;
  readonly generation: number;
}

/** The range `picked` names in `revisions` (all of them without one, or for a pick no longer there); none without any. */
export function rangeOf(revisions: readonly Revision[], picked: Picked): VcsRange | undefined {
  if (revisions.length === 0) return undefined;
  const at = [picked?.anchor, picked?.other].map((id) => revisions.findIndex(({ revision }) => revision === id));
  // Newest first: the larger index is the older end.
  const [newest, oldest] = at.includes(-1) ? [0, revisions.length - 1] : [Math.min(...at), Math.max(...at)];
  return { from: revisions[oldest]!.revision, to: revisions[newest]!.revision };
}

const UNITS = [[24 * 60, "day"], [60, "hour"], [1, "minute"]] as const;

/** How long ago `at` was, as its largest whole unit ("2m", "3d"). */
export function ago(at: number, now = Date.now()): string {
  const minutes = Math.floor((now - at) / 60_000);
  const [size, unit] = UNITS.find(([size]) => minutes >= size) ?? [];
  if (!size) return vcsMessages.underAMinute;
  return new Intl.NumberFormat("en", { style: "unit", unit, unitDisplay: "narrow" }).format(Math.floor(minutes / size));
}

export function renderChangesPane(container: HTMLElement, api: VcsGitApi, shell?: ShellLike): () => void {
  let disposed = false;
  let stack: Stack | undefined;
  let folder = "";
  let stamp: string | undefined;
  let error = "";
  let picked: Picked;
  let layout: DiffLayout = "unified";
  let listing: Listing | undefined;
  let filesError = "";
  let shown: Shown;
  let navigating: boolean | undefined;
  /** What the reader waits for: the parts from before it are dimmed. */
  let stale = false;
  /** The read asked last: an earlier one's answer is dropped. */
  let ask = 0;
  const viewed = new Set<string>();
  const opened = new Map<string, boolean>();
  const folders = new Map<string, boolean>();
  const branches = new Map<string, Branch>();
  const sections = new Map<string, FileSection>();

  const old = (mine: number) => disposed || mine !== ask;
  const range = () => (stack ? rangeOf(stack.revisions, picked) : undefined);
  const many = () => (listing?.changed.files.length ?? 0) > MANY_FILES;

  const openFile = (path: string) => {
    const root = `${stack!.root}/${path}`.replaceAll("\\", "/");
    const at = `${folder.replaceAll("\\", "/").replace(/\/$/, "")}/`;
    if (!root.startsWith(at)) return undefined;
    return () => {
      window.dispatchEvent(new CustomEvent("pig-roam:open-file", { detail: { path: root.slice(at.length), pending: true } }));
    };
  };
  const host: SectionHost = {
    api,
    shell,
    slots: new LoadSlots(PATCHES_AT_ONCE),
    openFile,
    onOpen(path, open) {
      opened.set(path, open);
      drawDiffs();
    },
    onViewed(path, on) {
      if (on) viewed.add(path);
      else viewed.delete(path);
      drawDiffs();
      drawTree();
    },
  };

  // The parts that stay for the pane's life.
  const root = el("div", "vcs-pane");
  root.setAttribute("data-vcs-pane", "");
  const branch = el("div", "vcs-branch");
  branch.setAttribute("data-vcs-branch", "");
  const layouts = el("div", "vcs-layouts");
  layouts.setAttribute("role", "group");
  layouts.setAttribute("aria-label", vcsMessages.layout);
  const layoutButtons = (["unified", "split"] as const).map((each) => {
    const button = iconButton(each, vcsMessages[each], () => {
      layout = each;
      drawHead();
      drawDiffs();
    });
    button.className = "vcs-layout";
    button.setAttribute("data-vcs-layout", each);
    return button;
  });
  layouts.append(...layoutButtons);
  const refresh = iconButton("refresh", vcsMessages.refresh, () => void read());
  refresh.setAttribute("data-vcs-refresh", "");
  const tools = el("div", "vcs-head-tools");
  tools.append(layouts, refresh);
  const headLine = el("div", "vcs-head-line");
  const branchIcon = el("span", "vcs-head-icon");
  branchIcon.append(icon("branch"));
  headLine.append(branchIcon, branch, tools);
  const head = el("header", "vcs-head");

  const navigator = el("nav", "vcs-navigator");
  navigator.setAttribute("aria-label", vcsMessages.files);
  const bar = btn("", "vcs-navigator-bar", () => {
    navigating = !navigatorOpen();
    drawNavigator();
  });
  bar.setAttribute("data-vcs-navigator", "");
  const revisions = el("nav", "vcs-revisions");
  const summary = el("div", "vcs-navigator-summary");
  const tree = el("div", "vcs-file-list");
  tree.setAttribute("data-vcs-file-list", "");
  const navigatorBody = el("div", "vcs-navigator-body");
  navigatorBody.append(revisions, summary, tree);
  navigator.append(bar, navigatorBody);
  const files = el("div", "vcs-files");
  const diffs = el("div", "vcs-diffs");
  diffs.setAttribute("data-vcs-diffs", "");
  diffs.append(files);
  const split = el("div", "vcs-split");
  split.append(navigator, diffs);
  replaceAll(container, root);

  function iconButton(name: Parameters<typeof icon>[0], label: string, run: () => void): HTMLButtonElement {
    const button = btn("", "vcs-icon-button", run);
    button.setAttribute("aria-label", label);
    button.title = label;
    button.append(icon(name));
    return button;
  }

  const note = (text: string) => el("p", "vcs-note", text);

  /** Puts `nodes` in `place`; the control in use there, named by `data-key`, keeps the focus. */
  const redraw = (place: HTMLElement, nodes: Array<Node | false | undefined>) => {
    const active = document.activeElement;
    const key = active && place.contains(active) ? active.getAttribute("data-key") : null;
    replaceAll(place, ...nodes);
    if (key === null || place.contains(document.activeElement)) return;
    [...place.querySelectorAll<HTMLElement>("[data-key]")].find((node) => node.getAttribute("data-key") === key)?.focus({ preventScroll: true });
  };

  const draw = () => {
    if (disposed) return;
    if (error) {
      const again = btn(vcsMessages.refresh, "vcs-button", () => void read());
      return replaceAll(root, errorLine(error), again);
    }
    if (!stack) return replaceAll(root, note(stamp === undefined ? vcsMessages.loading : vcsMessages.inNoRepository(folder)));
    drawHead();
    drawNavigator();
    drawDiffs();
    replaceAll(root, head, split);
  };

  const drawHead = () => {
    const { branch: name, base } = stack!;
    const parts = [name || vcsMessages.detachedBranch, ...(base ? [vcsMessages.branchBase(base.name)] : [])];
    if (branch.textContent !== parts.join("")) {
      replaceAll(branch, ...parts.map((text, i) => {
        const part = el("span", "", text);
        part.title = i === 0 ? text : base!.name;
        return part;
      }));
    }
    layoutButtons.forEach((button) => button.setAttribute("aria-pressed", String(button.getAttribute("data-vcs-layout") === layout)));
    replaceAll(head, headLine, !base && note(vcsMessages.noBase));
  };

  const summaryOf = ({ files, folders }: ChangedFiles) => {
    let additions = 0;
    let deletions = 0;
    for (const file of files) {
      additions += file.additions;
      deletions += file.deletions;
    }
    const line = el("span", "vcs-summary");
    const counts = el("span", "vcs-counts");
    counts.append(el("span", "vcs-added", `+${additions}`), el("span", "vcs-removed", `−${deletions}`));
    line.append(el("span", "", vcsMessages.filesChanged(folders.reduce((sum, folder) => sum + folder.files, files.length))), counts);
    return line;
  };

  const navigatorOpen = () => navigating ?? (listing !== undefined && (many() || listing.changed.files.length === 0));

  const drawNavigator = () => {
    const open = navigatorOpen();
    if (open) navigator.setAttribute("data-open", "");
    else navigator.removeAttribute("data-open");
    bar.setAttribute("aria-expanded", String(open));
    const chevron = el("span", "vcs-tree-chevron");
    chevron.append(icon(open ? "open" : "closed"));
    replaceAll(bar, chevron, listing ? summaryOf(listing.changed) : el("span", "", vcsMessages.files),
      shown?.kind === "one" && el("span", "vcs-navigator-file", shown.path));
    replaceAll(summary, listing && summaryOf(listing.changed));
    drawRevisions();
    drawTree();
  };

  const drawRevisions = () => {
    const list = stack!.revisions;
    const span = range();
    const commits = vcsMessages.commits(list.filter(({ kind }) => kind === "commit").length);
    revisions.setAttribute("aria-label", commits);
    const row = (key: string, on: boolean, pick: (ev: MouseEvent) => void, ...parts: HTMLElement[]) => {
      const button = btn("", "vcs-revision", (ev) => pick(ev as MouseEvent));
      button.setAttribute("aria-pressed", String(on));
      button.setAttribute("data-key", key);
      button.append(...parts);
      return button;
    };
    const all = row("", !picked, () => pick(undefined), el("span", "vcs-revision-title", vcsMessages.allChanges), el("span", "vcs-revision-meta", commits));
    all.setAttribute("data-vcs-all", "");
    const from = list.findIndex(({ revision }) => revision === span?.from);
    const to = list.findIndex(({ revision }) => revision === span?.to);
    const rows = list.map(({ revision, kind, short, title, author, at }, index) => {
      const parts = kind === "working"
        ? [el("span", "vcs-revision-title", vcsMessages.uncommitted)]
        : [el("code", "vcs-sha", short), el("span", "vcs-revision-title", title), el("span", "vcs-revision-meta", `${author} · ${ago(at)}`)];
      const button = row(revision, !!picked && index >= to && index <= from, (ev) =>
        pick({ anchor: ev.shiftKey && picked ? picked.anchor : revision, other: revision }), ...parts);
      button.setAttribute("data-vcs-revision", revision);
      button.setAttribute("data-kind", kind);
      return button;
    });
    redraw(revisions, [all, ...rows, stack!.cut && note(vcsMessages.stackCut), list.length > 1 && el("p", "vcs-hint", vcsMessages.pickHint)]);
  };

  const pick = (next: Picked) => {
    picked = next;
    void readFiles(++ask, false);
    draw();
  };

  /** Picks a file of the list; `listed`: its diff is among the pane's (not inside a new folder). */
  const pickFile = (file: ChangedFile, listed: boolean) => {
    navigating = false;
    opened.set(file.path, true);
    shown = listed && !many() ? { kind: "all", path: file.path } : { kind: "one", path: file.path, file };
    drawNavigator();
    drawDiffs();
    jump(shown.kind === "all" ? file.path : undefined);
  };

  const drawTree = () => {
    if (!listing) return replaceAll(tree);
    flag(tree, "data-stale", stale);
    redraw(tree, [treeRows(treeOf(listing.changed), 0, true), listing.changed.cut && note(vcsMessages.filesCut)]);
  };

  const treeRow = (path: string, depth: number, run: () => void) => {
    const button = btn("", "vcs-tree-row", run);
    button.setAttribute("data-key", path);
    button.setAttribute("data-depth", String(Math.min(depth, 12)));
    button.disabled = stale;
    return button;
  };

  const treeRows = (nodes: readonly TreeNode[], depth: number, listed: boolean): HTMLElement => {
    const list = el("ul", "vcs-tree");
    for (const node of nodes) {
      const item = el("li");
      const chevron = el("span", "vcs-tree-chevron");
      const name = el("span", "vcs-tree-name", node.kind === "file" ? node.name : `${node.name}/`);
      if (node.kind === "file") {
        const { additions, deletions, path, status } = node.file;
        const button = treeRow(path, depth, () => pickFile(node.file, listed));
        button.setAttribute("data-vcs-tree-file", path);
        flag(button, "data-viewed", viewed.has(path));
        if (shown?.path === path) button.setAttribute("aria-current", "true");
        if (additions >= 1_000 || deletions >= 1_000)
          button.title = [additions > 0 && vcsMessages.addedLines(additions), deletions > 0 && vcsMessages.removedLines(deletions)].filter(Boolean).join(" · ");
        button.append(chevron, statusLetter(status), name, countsOf(additions, deletions, treeLineCount));
        item.append(button);
      } else {
        const open = folders.get(node.path) ?? node.kind === "folder";
        const button = treeRow(node.path, depth, () => {
          folders.set(node.path, !open);
          if (open) branches.delete(node.path);
          drawTree();
        });
        button.setAttribute("aria-expanded", String(open));
        button.setAttribute("data-vcs-tree-folder", node.path);
        chevron.append(icon(open ? "open" : "closed"));
        button.append(chevron);
        if (node.kind === "new") button.append(statusLetter("added"));
        button.append(name, el("span", "vcs-tree-count", vcsMessages.fileCount(node.files)));
        item.append(button);
        if (open) item.append(node.kind === "folder" ? treeRows(node.children, depth + 1, listed) : newFolderRows(node.path, depth + 1));
      }
      list.append(item);
    }
    return list;
  };

  /** An opened new folder's rows, once its contents came. */
  const newFolderRows = (path: string, depth: number): HTMLElement => {
    const known = branches.get(path);
    if (known?.changed) return treeRows(treeOf(known.changed, path), depth, false);
    if (known?.error) return errorLine(known.error);
    if (!known) {
      branches.set(path, {});
      const mine = ask;
      void readFolder(listing!.range, path).then((branch) => {
        if (old(mine) || !branches.has(path)) return;
        branches.set(path, branch);
        drawTree();
      });
    }
    return note(vcsMessages.loading);
  };

  const readFolder = (span: VcsRange, path: string): Promise<Branch> =>
    api.getFiles(span, path).then((changed) => ({ changed }), (err) => ({ error: errorTextOf(err, vcsMessages.loadFailedStatus) }));

  const drawDiffs = () => {
    if (!stack) return;
    const span = range();
    const asked = span && listing && (span.from !== listing.range.from || span.to !== listing.range.to);
    if (asked) diffs.setAttribute("inert", "");
    else diffs.removeAttribute("inert");
    flag(files, "data-stale", stale);
    const one = shown?.kind === "one" ? shown.file : undefined;
    const list = one ? [one] : many() ? [] : (listing?.changed.files ?? []);
    const nodes: Array<Node | false | undefined> = [];
    if (!span) nodes.push(note(vcsMessages.nothingInRange));
    else if (filesError) nodes.push(errorLine(filesError));
    else if (!listing) nodes.push(note(vcsMessages.loading));
    if (span && listing) {
      const { changed } = listing;
      if (one && !many() && changed.files.length > 0) {
        const back = btn("", "vcs-quiet vcs-all-files", () => {
          shown = undefined;
          drawNavigator();
          drawDiffs();
        });
        back.setAttribute("data-vcs-all-files", "");
        back.disabled = stale;
        back.append(icon("back"), document.createTextNode(vcsMessages.allFiles));
        nodes.push(back);
      }
      if (!one && many()) nodes.push(note(vcsMessages.manyFiles));
      if (changed.files.length === 0 && changed.folders.length === 0) nodes.push(note(vcsMessages.nothingInRange));
    }
    const paths = new Set(list.map(({ path }) => path));
    for (const [path, section] of sections) {
      if (paths.has(path)) continue;
      section.dispose();
      sections.delete(path);
    }
    for (const file of list) {
      let section = sections.get(file.path);
      if (!section) sections.set(file.path, section = new FileSection(file.path, host));
      section.update({
        file,
        range: listing!.range,
        generation: listing!.generation,
        layout,
        stale,
        viewed: viewed.has(file.path),
        opened: opened.get(file.path) ?? (!!one || file.additions + file.deletions <= MANY_LINES),
      });
      nodes.push(section.node);
    }
    if (listing && !one && !many() && listing.changed.folders.length > 0) nodes.push(note(vcsMessages.foldersInList));
    replaceAll(files, ...nodes);
  };

  let release = () => {};
  /** Keeps `path`'s diff at the top while the ones around it load and grow, until the reader scrolls. */
  const jump = (path: string | undefined) => {
    release();
    if (!path) {
      diffs.scrollTop = 0;
      return;
    }
    const target = sections.get(path)?.node;
    const hold = () => target?.scrollIntoView?.({ block: "start" });
    hold();
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(hold);
    observer.observe(files);
    release = () => {
      observer.disconnect();
      for (const type of READER_SCROLLS) diffs.removeEventListener(type, release);
    };
    for (const type of READER_SCROLLS) diffs.addEventListener(type, release, { passive: true });
  };

  /**
   * Reads the repository. `quiet`: on the pane's own account, so what it shows stays in use until the answer, and stays
   * when there is none.
   */
  const read = async (quiet = false) => {
    const mine = ++ask;
    if (!quiet) {
      stale = stack !== undefined;
      draw();
    }
    try {
      const next = await api.getStack();
      if (old(mine)) return;
      if (next.stack?.root !== stack?.root) reset();
      stack = next.stack;
      folder = next.cwd;
      stamp = next.stamp;
      error = "";
    } catch (err) {
      if (old(mine)) return;
      stale = false;
      if (quiet) stamp = "";
      else {
        reset();
        stack = stamp = undefined;
        error = errorTextOf(err, vcsMessages.loadFailedStatus);
      }
      return draw();
    }
    await readFiles(mine, quiet);
  };

  const reset = () => {
    picked = shown = listing = navigating = undefined;
    filesError = "";
    viewed.clear();
    opened.clear();
    folders.clear();
    branches.clear();
    for (const section of sections.values()) section.dispose();
    sections.clear();
  };

  /** Reads the files of the range shown, and the opened new folders and the picked file with them. */
  const readFiles = async (mine: number, quiet: boolean) => {
    const span = range();
    if (!span) {
      listing = shown = undefined;
      stale = false;
      return draw();
    }
    if (!quiet) stale = true;
    const same = listing?.range.from === span.from && listing.range.to === span.to;
    const found = new Map<string, Branch>();
    let next: ChangedFiles;
    let kept: Shown;
    try {
      next = await api.getFiles(span);
      const path = same ? shown?.path : undefined;
      let within: ChangedFiles | undefined = next;
      // The picked file by its path, in the new folder that holds it.
      while (path !== undefined && within) {
        const inside: string | undefined = within.folders.find((each) => path.startsWith(`${each.path}/`))?.path;
        if (inside === undefined) break;
        const branch = await readFolder(span, inside);
        found.set(inside, branch);
        within = branch.changed;
      }
      const file = within?.files.find((each) => each.path === path);
      if (file) kept = shown!.kind === "all" && next.files.length <= MANY_FILES && within === next ? shown : { kind: "one", path: file.path, file };
    } catch (err) {
      if (old(mine)) return;
      stale = false;
      if (quiet) stamp = "";
      else {
        listing = shown = undefined;
        filesError = errorTextOf(err, vcsMessages.loadFailedDiff);
      }
      return draw();
    }
    if (old(mine)) return;
    if (!same || !kept) {
      if (shown) navigating = undefined;
      release();
    }
    shown = kept;
    filesError = "";
    // An opened folder shows what it held until its own answer comes.
    if (!same) branches.clear();
    for (const [path, branch] of found) branches.set(path, branch);
    for (const path of [...branches.keys()].filter((path) => !found.has(path))) {
      void readFolder(span, path).then((branch) => {
        if (old(mine)) return;
        branches.set(path, branch);
        drawTree();
      });
    }
    listing = { range: span, changed: next, generation: mine };
    stale = false;
    draw();
  };

  draw();
  const stop = watchRepository(root, shell, async () => {
    if (stamp === undefined) return read();
    // A read of the reader's is on its way.
    if (stale) return;
    const mine = ask;
    const next = await api.getStamp().catch(() => undefined);
    if (!next || old(mine) || next.stamp === stamp) return;
    await read(true);
  });

  return () => {
    disposed = true;
    release();
    stop();
    for (const section of sections.values()) section.dispose();
  };
}

/** `node.toggleAttribute(name, on)`. */
function flag(node: HTMLElement, name: string, on: boolean): void {
  if (on) node.setAttribute(name, "");
  else node.removeAttribute(name);
}
