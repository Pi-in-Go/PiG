// SPDX-License-Identifier: MIT
// Port of apps/p4/plugins/sessions/location-page.tsx, on this device alone: a folder chosen among those used last and
// the home, or by its path, whose subfolders are listed as it is typed and which is made when it isn't there.

import type { CommandPage, PageGroup, PageRow } from "./command-page.ts";
import { basenameOf, matchesWords } from "./dom.ts";
import { type CodingShellLike, MSG } from "./types.ts";

/** What /api/workspace/folders answers: the start of the page, or what is at a path. */
interface Folders {
  readonly home?: string;
  readonly separator?: string;
  readonly recent?: readonly string[];
  readonly path?: string;
  readonly missing?: number;
  readonly folders?: readonly string[];
}

export interface FolderPageOptions {
  readonly shell: CodingShellLike;
  readonly title: string;
  /** The folder chosen now. */
  readonly value?: string;
  /** The place's own folder, offered first as the way back. */
  readonly preset?: { readonly title: string; readonly folder: string; readonly onPick: () => void };
  /** Offers a new empty folder for each session. */
  readonly scratch?: { readonly current: boolean; readonly onPick: () => void };
  readonly onPick: (folder: string) => void | Promise<void>;
}

export function folderPage(opts: FolderPageOptions): CommandPage {
  const ask = (path?: string): Promise<Folders> =>
    opts.shell.apiFetch?.<Folders>(`/api/workspace/folders${path === undefined ? "" : `?path=${encodeURIComponent(path)}`}`) ??
    Promise.resolve({});
  // A failure is said and asked again at the next word.
  let first: Promise<Folders> | undefined;
  const start = () => (first ??= ask().catch((err) => {
    first = undefined;
    throw err;
  }));

  const groups = async (query: string): Promise<readonly PageGroup[]> => {
    const typed = query.trim();
    const from = await start().catch((err): Folders & { readonly error: string } => ({ error: String(err?.message || err) }));
    const { home = "", separator: sep = "/", recent = [] } = from;
    const below = (folder: string, root: string) => folder.startsWith(root + (root.endsWith(sep) ? "" : sep));
    const said = (folder: string) => (!home ? folder : folder === home ? "~" : below(folder, home) ? `~${sep}${folder.slice(home.length + 1)}` : folder);
    const into = (folder: string) => said(folder) + (folder.endsWith(sep) ? "" : sep);
    const row = (folder: string, more: Partial<PageRow> = {}): PageRow => ({
      icon: "folder",
      title: said(folder),
      current: folder === opts.value,
      run: () => opts.onPick(folder),
      into: into(folder),
      ...more,
    });
    const title = MSG.folderOnDevice;

    const full = /^(~|\/|[A-Za-z]:[\\/])/.test(typed);
    if (full || typed.includes(sep)) {
      const base = opts.value || home;
      const path = full ? query.trimStart() : `${base}${sep}${query.trimStart()}`;
      let found: Folders = {};
      let error: string | undefined;
      try {
        found = await ask(path);
      } catch (err) {
        error = String((err as Error)?.message || err);
      }
      const at = found.path || path.trimEnd();
      const folders = (found.folders ?? []).filter((folder) => folder !== at).map((folder) => row(folder, { dataset: { codingFolder: folder } }));
      const missing = found.missing ?? 0;
      if (missing > 0) {
        const make = async () => {
          const made = await opts.shell.apiFetch!<{ folder: string }>("/api/workspace/folders", { method: "POST", body: JSON.stringify({ path: at }) });
          await opts.onPick(made.folder);
        };
        // After the folders its start names, so Enter on a name half typed takes the folder it names.
        return [{
          title,
          rows: [...folders, { icon: "add", title: MSG.createPath(typed), ...(missing > 1 ? { hint: MSG.newFolders(missing) } : {}), dataset: { codingFolderCreate: "" }, run: make }],
        }];
      }
      return [{ title, rows: [row(at, { title: MSG.usePath(typed), dataset: { codingFolderUse: "" } }), ...folders], error }];
    }

    const { preset, scratch } = opts;
    const matching = (text: string) => matchesWords(text, typed);
    const own = preset && matching(said(preset.folder))
      ? [{ title: preset.title, rows: [row(preset.folder, { run: preset.onPick, into: undefined, dataset: { codingFolderOwn: "" }, ...(preset.folder === opts.value ? { hint: MSG.current } : {}) })] }]
      : [];
    const here = opts.value && opts.value !== home && opts.value !== preset?.folder ? opts.value : undefined;
    const rows: PageRow[] = [];
    if (scratch && matching(MSG.scratchFolder))
      rows.push({ icon: "add", title: MSG.scratchFolder, hint: scratch.current ? MSG.current : MSG.scratchHint, current: scratch.current, run: scratch.onPick });
    if (here && matching(said(here))) rows.push(row(here, { hint: MSG.current }));
    if (home && matching(MSG.home)) rows.push(row(home, { icon: "home", title: MSG.home, hint: home }));
    for (const folder of recent)
      if (folder !== home && folder !== here && folder !== preset?.folder && matching(said(folder)))
        rows.push(row(folder, { icon: "history", dataset: { codingFolder: folder } }));
    const browsed = opts.value || home || recent[0];
    if (typed && browsed) {
      const found = await ask(into(browsed) + typed).catch((): Folders => ({}));
      for (const folder of found.folders ?? [])
        if (!rows.some((each) => each.title === said(folder))) rows.push(row(folder, { dataset: { codingFolder: folder } }));
    }
    if (!typed && browsed) rows.push({ icon: "folderOpen", title: MSG.browse, into: into(browsed), dataset: { codingFolderBrowse: "" } });
    return [...own, { title, rows, error: "error" in from ? from.error : undefined }];
  };

  return {
    title: opts.title,
    chips: [MSG.thisDevice, ...(opts.value ? [basenameOf(opts.value)] : [])],
    dataset: { codingFolderPage: "" },
    inputDataset: { codingWherePath: "" },
    groups,
  };
}
