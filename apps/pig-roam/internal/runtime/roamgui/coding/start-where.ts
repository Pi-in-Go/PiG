// Port of apps/p4/plugins/coding/start-where.tsx (Wave 19C: c2c90d0e2, 0db47acda).
// Renders the start screen's translated pill sentence with slotted widgets so each
// language controls word order while keeping interactive pickers mounted.

import { createIcon, el } from "./dom.ts";
import { MSG } from "./types.ts";

/** A piece of a sentence cut at its slots: its own words, or the slot standing for part `index`. */
export type SentencePart =
  | { readonly kind: "text"; readonly text: string }
  | { readonly kind: "slot"; readonly index: number };

const SLOT_RE = /\uE000(\d+)\uE001/;

/** Value passed to a message for the widget at `index`: private-use delimiters absent from prose. */
export function slot(index: number): string {
  return `\uE000${index}\uE001`;
}

/** Cuts a rendered message at its `slot(i)` markers in language order, omitting empty text runs. */
export function sentenceParts(text: string): readonly SentencePart[] {
  return text.split(SLOT_RE).flatMap((piece, at): SentencePart[] => {
    if (at % 2 === 1) return [{ kind: "slot", index: Number(piece) }];
    return piece === "" ? [] : [{ kind: "text", text: piece }];
  });
}

/**
 * Renders a message containing `slot(i)` markers into a DOM container, grouping each
 * slot with its preceding words so wrapping preserves natural phrase breaks.
 */
export function renderPillSentence(
  text: string,
  parts: readonly Node[],
  end?: Node | null
): HTMLElement[] {
  const groups: Node[][] = [];
  let words: Node[] = [];
  for (const piece of sentenceParts(text)) {
    if (piece.kind === "slot") {
      const node = parts[piece.index];
      if (node) {
        groups.push([...words, node]);
      } else if (words.length > 0) {
        groups.push([...words]);
      }
      words = [];
    } else if (piece.text.trim() !== "") {
      words.push(el("span", { className: "pgc-start-words", text: piece.text.trim() }));
    }
  }
  if (groups.length === 0) {
    if (words.length > 0 || end) {
      groups.push([...words, ...(end ? [end] : [])]);
    }
  } else {
    const last = groups[groups.length - 1]!;
    last.push(...words);
    if (end) last.push(end);
  }
  return groups.map((group) =>
    el("span", { className: "pgc-start-part", children: group })
  );
}

/**
 * Renders "without a project" or "without a project at <machine>" (off This device),
 * wrapping the joining words in `.pgc-start-joiner`.
 */
export function renderWithoutProject(machineName?: string): HTMLElement {
  const span = el("span", { dataset: { codingStartScratch: "" } });
  if (!machineName) {
    span.textContent = MSG.withoutProject;
    return span;
  }
  const parts = [MSG.withoutProject, machineName];
  const rendered = MSG.withoutProjectAt(slot(0), slot(1));
  for (const piece of sentenceParts(rendered)) {
    if (piece.kind === "slot") {
      span.appendChild(document.createTextNode(parts[piece.index] ?? ""));
    } else {
      span.appendChild(el("span", { className: "pgc-start-joiner", text: piece.text }));
    }
  }
  return span;
}

/** The quiet "Change folder" beside a project at its own folder `folder`, its tooltip; `onPress` gets what holds it. */
export function renderChangeFolder(folder: string | undefined, onPress: (holder: HTMLElement) => void): HTMLElement {
  const button = el("button", {
    className: "pgc-start-change-folder",
    attrs: { type: "button", "aria-haspopup": "dialog", ...(folder ? { title: folder } : {}) },
    dataset: { codingStartChangeFolder: "" },
    children: [createIcon("folder"), el("span", { text: MSG.changeFolder })],
  });
  const holder = el("div", { className: "pgc-picker-wrap", children: [button] });
  button.addEventListener("click", () => onPress(holder));
  return holder;
}

export interface StartWhereOptions {
  readonly placeNode: Node;
  readonly locationNode?: Node;
  readonly templateText?: string;
  readonly onChangeFolder?: () => void;
  readonly changeFolderTip?: string;
}

/**
 * Renders the start screen's "Work on <place> in <location>" pill sentence with
 * optional quiet "Change folder" trigger when using a project's default folder.
 */
export function renderStartWhere(opts: StartWhereOptions): HTMLElement {
  const wrap = el("div", {
    className: "pgc-start-where",
    dataset: { codingStartWhere: "" },
  });

  const endNode = opts.onChangeFolder ? renderChangeFolder(opts.changeFolderTip, opts.onChangeFolder) : null;

  const text =
    opts.templateText ??
    (opts.locationNode ? MSG.workOnIn(slot(0), slot(1)) : MSG.workOn(slot(0)));
  const parts = opts.locationNode ? [opts.placeNode, opts.locationNode] : [opts.placeNode];
  for (const group of renderPillSentence(text, parts, endNode)) {
    wrap.appendChild(group);
  }
  return wrap;
}
