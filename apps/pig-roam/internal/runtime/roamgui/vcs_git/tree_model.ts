// SPDX-License-Identifier: MIT
// A range's changed files as a tree, ported from upstream plugins/vcs/tree-model.ts: folders before files, each in name
// order; a chain of folders holding one folder each folded into one node; a new folder of many files as a node whose
// contents are asked when it opens. Pure: changed files in, nodes out.

import type { ChangedFile, ChangedFiles } from "./types.ts";

export type TreeNode =
  | {
      readonly kind: "folder";
      /** Its path from the repository's root, and its name as the row shows it (a folded chain's names joined). */
      readonly path: string;
      readonly name: string;
      readonly children: readonly TreeNode[];
      /** The changed files under it, a new folder's counted whole. */
      readonly files: number;
    }
  | { readonly kind: "new"; readonly path: string; readonly name: string; readonly files: number }
  | { readonly kind: "file"; readonly path: string; readonly name: string; readonly file: ChangedFile };

/** A folder while the tree is built: its children by name, the changed files under it. */
type Draft = { readonly kind: "draft"; readonly children: Map<string, Draft | Leaf>; files: number };
type Leaf = { readonly kind: "file"; readonly file: ChangedFile } | { readonly kind: "new"; readonly files: number };

/** `changed` as a tree under folder `within` (`undefined`: the repository's root), whose paths start with it. */
export function treeOf(changed: ChangedFiles, within?: string): TreeNode[] {
  const root: Draft = { kind: "draft", children: new Map(), files: 0 };
  const skip = within === undefined ? 0 : within.length + 1;
  for (const file of changed.files) place(root, file.path, skip, { kind: "file", file });
  for (const folder of changed.folders) place(root, folder.path, skip, { kind: "new", files: folder.files });
  return nodesOf(root, within);
}

function place(root: Draft, path: string, skip: number, leaf: Leaf): void {
  const names = path.slice(skip).split("/");
  const count = leaf.kind === "file" ? 1 : leaf.files;
  let folder = root;
  folder.files += count;
  for (const name of names.slice(0, -1)) {
    let next = folder.children.get(name);
    if (next?.kind !== "draft") {
      next = { kind: "draft", children: new Map(), files: 0 };
      folder.children.set(name, next);
    }
    next.files += count;
    folder = next;
  }
  folder.children.set(names.at(-1)!, leaf);
}

function nodesOf(draft: Draft, path: string | undefined): TreeNode[] {
  const folders: TreeNode[] = [];
  const files: TreeNode[] = [];
  for (const [name, child] of [...draft.children].sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0))) {
    const childPath = path === undefined ? name : `${path}/${name}`;
    if (child.kind === "draft") folders.push(folded(child, name, childPath));
    else if (child.kind === "new") folders.push({ kind: "new", path: childPath, name, files: child.files });
    else files.push({ kind: "file", path: childPath, name, file: child.file });
  }
  return [...folders, ...files];
}

/** Folder `draft` with the chain of folders holding one folder each below it folded in. */
function folded(draft: Draft, name: string, path: string): TreeNode {
  let at = draft;
  let shown = name;
  let deep = path;
  for (;;) {
    const [only, ...more] = at.children;
    if (only === undefined || more.length > 0 || only[1].kind === "file") break;
    const [inner, child] = only;
    // A folder holding nothing but a new folder is that new folder, under its joined name.
    if (child.kind === "new") return { kind: "new", path: `${deep}/${inner}`, name: `${shown}/${inner}`, files: child.files };
    at = child;
    shown = `${shown}/${inner}`;
    deep = `${deep}/${inner}`;
  }
  return { kind: "folder", path: deep, name: shown, children: nodesOf(at, deep), files: at.files };
}

const SHORT = new Intl.NumberFormat("en", {
  maximumFractionDigits: 1,
  maximumSignificantDigits: 3,
  roundingPriority: "lessPrecision",
  useGrouping: false,
} as Intl.NumberFormatOptions);

/** A line count in the file tree: 999.5K rounds to 1M, not 1000K. */
export function treeLineCount(count: number): string {
  if (count < 1_000) return String(count);
  return count < 999_500 ? `${SHORT.format(count / 1_000)}K` : `${SHORT.format(count / 1_000_000)}M`;
}
