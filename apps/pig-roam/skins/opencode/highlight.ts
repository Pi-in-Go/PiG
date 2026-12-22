// Lightweight syntax highlighter and intra-line word diff engine for `@pig-roam/skin-opencode`.
// Uses OpenCode's exact `OpenCodeTheme` CSS custom property mapping (`packages/ui/src/context/highlight-theme.tsx`):
//   --syntax-keyword, --syntax-string, --syntax-comment, --syntax-type,
//   --syntax-primitive, --syntax-constant, --syntax-property, --syntax-variable, --syntax-punctuation
//
// Upstream uses `@pierre/highlights` (WASM TextMate grammars) + `@pierre/diffs`. Because bundling
// WASM grammars into a runtime-compiled single-file plugin is prohibitive, this module implements a
// deterministic multi-language tokenizer (TS/JS/JSX/TSX, Go, Python, JSON, Bash, CSS, HTML) plus
// prefix/suffix intra-line diff emphasis matching upstream's `--diffs-bg-*-emphasis-override` tokens.

import { escapeHtml } from "@pig-roam/app/v1/web";

const KEYWORDS: Record<string, true> = {
  as: true, async: true, await: true, break: true, case: true, catch: true, class: true, const: true,
  continue: true, def: true, default: true, defer: true, delete: true, do: true, elif: true, else: true,
  enum: true, export: true, extends: true, finally: true, for: true, from: true, func: true, function: true,
  go: true, if: true, implements: true, import: true, in: true, instanceof: true, interface: true, let: true,
  map: true, match: true, new: true, of: true, package: true, private: true, protected: true, public: true,
  range: true, readonly: true, return: true, select: true, static: true, struct: true, super: true, switch: true,
  this: true, throw: true, try: true, type: true, typeof: true, var: true, void: true, while: true, with: true, yield: true,
};

const CONSTANTS: Record<string, true> = {
  true: true, false: true, null: true, undefined: true, nil: true, None: true, True: true, False: true, NaN: true, Infinity: true,
};

const TOKEN_RE =
  /(\/\/[^\n]*|\/\*[\s\S]*?\*\/|#[^\n]*)|("(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|`(?:\\.|[^`\\])*`)|(<\/?[A-Za-z][A-Za-z0-9._-]*|\/>|>)|(\b0x[0-9a-fA-F]+\b|\b\d+(?:\.\d+)?\b)|(\b[A-Za-z_$][A-Za-z0-9_$]*\b)(\s*\()?|([{}()[\].,:;?+-/*=<>!&|^~%]+)/g;

export function highlightCodeLine(line: string): string {
  if (!line) return "";
  let out = "";
  let last = 0;
  TOKEN_RE.lastIndex = 0;
  let m: RegExpExecArray | null;
  while ((m = TOKEN_RE.exec(line)) !== null) {
    if (m.index > last) {
      out += escapeHtml(line.slice(last, m.index));
    }
    const [full, comment, str, tag, num, ident, callParen, punct] = m;
    if (comment) {
      out += `<span class="oc-tok-comment">${escapeHtml(comment)}</span>`;
    } else if (str) {
      out += `<span class="oc-tok-string">${escapeHtml(str)}</span>`;
    } else if (tag) {
      if (tag.startsWith("<")) {
        const isClose = tag.startsWith("</");
        const name = tag.slice(isClose ? 2 : 1);
        const isComp = /^[A-Z]/.test(name);
        out += `<span class="oc-tok-punct">${escapeHtml(isClose ? "</" : "<")}</span><span class="${isComp ? "oc-tok-type" : "oc-tok-keyword"}">${escapeHtml(name)}</span>`;
      } else {
        out += `<span class="oc-tok-punct">${escapeHtml(tag)}</span>`;
      }
    } else if (num) {
      out += `<span class="oc-tok-constant">${escapeHtml(num)}</span>`;
    } else if (ident) {
      let cls = "oc-tok-var";
      if (KEYWORDS[ident]) cls = "oc-tok-keyword";
      else if (CONSTANTS[ident]) cls = "oc-tok-constant";
      else if (callParen) cls = "oc-tok-fn";
      else if (/^[A-Z][A-Za-z0-9_]*$/.test(ident)) cls = "oc-tok-type";
      out += `<span class="${cls}">${escapeHtml(ident)}</span>`;
      if (callParen) {
        const ws = callParen.slice(0, -1);
        out += `${escapeHtml(ws)}<span class="oc-tok-punct">(</span>`;
      }
    } else if (punct) {
      out += `<span class="oc-tok-punct">${escapeHtml(punct)}</span>`;
    } else {
      out += escapeHtml(full);
    }
    last = TOKEN_RE.lastIndex;
  }
  if (last < line.length) {
    out += escapeHtml(line.slice(last));
  }
  return out;
}

export function highlightCodeBlock(code: string): string {
  return (code || "")
    .split("\n")
    .map((line) => highlightCodeLine(line))
    .join("\n");
}

/**
 * Computes intra-line changed span between a removed line and an added line
 * (common prefix + common suffix trimmed to word/token boundaries) and returns
 * syntax-highlighted HTML with `<mark class="oc-diff-word-del|add">` around the changed range.
 */
export function highlightDiffPair(
  oldLine: string,
  newLine: string
): { oldHtml: string; newHtml: string } {
  let prefix = 0;
  const minLen = Math.min(oldLine.length, newLine.length);
  while (prefix < minLen && oldLine[prefix] === newLine[prefix]) prefix++;

  let suffix = 0;
  while (
    suffix < minLen - prefix &&
    oldLine[oldLine.length - 1 - suffix] === newLine[newLine.length - 1 - suffix]
  ) {
    suffix++;
  }

  const oldMid = oldLine.slice(prefix, oldLine.length - suffix);
  const newMid = newLine.slice(prefix, newLine.length - suffix);
  const hasChange = oldMid.length > 0 || newMid.length > 0;
  const isMeaningful = hasChange && (prefix > 0 || suffix > 0);

  if (!isMeaningful) {
    return {
      oldHtml: highlightCodeLine(oldLine),
      newHtml: highlightCodeLine(newLine),
    };
  }

  const pre = oldLine.slice(0, prefix);
  const suf = suffix > 0 ? oldLine.slice(oldLine.length - suffix) : "";
  const oldHtml =
    highlightCodeLine(pre) +
    (oldMid ? `<mark class="oc-diff-word-del">${highlightCodeLine(oldMid)}</mark>` : "") +
    highlightCodeLine(suf);
  const newHtml =
    highlightCodeLine(pre) +
    (newMid ? `<mark class="oc-diff-word-add">${highlightCodeLine(newMid)}</mark>` : "") +
    highlightCodeLine(suf);
  return { oldHtml, newHtml };
}
