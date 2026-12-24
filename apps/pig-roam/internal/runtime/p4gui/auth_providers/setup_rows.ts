// SPDX-License-Identifier: MIT
// The rows and the small dialog a provider's settings are made of (upstream web/rows.tsx and things/row-sheet.tsx): one
// line under each row, never a box around them.

import { btn, el, errorTextOf, replaceAll } from "./types.ts";

export type Attrs = Readonly<Record<string, string | undefined>>;

function mark(node: HTMLElement, attrs?: Attrs): void {
  for (const [name, value] of Object.entries(attrs ?? {})) if (value !== undefined) node.setAttribute(name, value);
}

export function lineIcon(d: string): SVGElement {
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("class", "gap-icon");
  svg.setAttribute("aria-hidden", "true");
  const path = document.createElementNS(ns, "path");
  path.setAttribute("d", d);
  svg.append(path);
  return svg;
}

export const ICONS = {
  open: "M9 6l6 6-6 6",
  expand: "m6 9 6 6 6-6",
  collapse: "m18 15-6-6-6 6",
  back: "M19 12H5M11 6l-6 6 6 6",
  close: "M18 6 6 18M6 6l12 12",
  again: "M20 11a8 8 0 1 0-2.3 6.3M20 5v6h-6",
  signOut: "M10 4H5v16h5M9 12h12M17 8l4 4-4 4",
  lock: "M6 11h12v9H6zM9 11V8a3 3 0 0 1 6 0v3",
} as const;

export function rowList(...rows: Array<Node | false | null | undefined>): HTMLElement {
  const list = el("div", "gap-lines");
  for (const row of rows) if (row) list.append(row);
  return list;
}

export const rowHeading = (text: string): HTMLElement => el("h4", "gap-line-heading", text);
export const rowNote = (text: string): HTMLElement => el("p", "gap-line-note", text);

export function errorLine(text: string): HTMLElement {
  const line = el("p", "gap-error", text);
  line.setAttribute("role", "alert");
  line.hidden = text === "";
  return line;
}

function words(label: string, description?: string): HTMLElement {
  const box = el("span", "gap-line-label", description === undefined ? label : undefined);
  if (description !== undefined) box.append(el("span", "", label), el("span", "gap-line-description", description));
  return box;
}

export function valueRow(opts: {
  readonly label: string;
  readonly value?: string;
  readonly description?: string;
  readonly onChoose?: () => void;
  readonly attrs?: Attrs;
}): HTMLElement {
  const row = opts.onChoose ? btn("", "gap-line", opts.onChoose) : el("div", "gap-line");
  row.append(words(opts.label, opts.description), el("span", "gap-line-value", opts.value ?? ""));
  if (opts.onChoose) row.append(lineIcon(ICONS.open));
  mark(row, opts.attrs);
  return row;
}

export function actionRow(opts: {
  readonly label: string;
  readonly icon?: string;
  readonly danger?: boolean;
  readonly plain?: boolean;
  readonly disabled?: boolean;
  readonly onChoose: () => void;
  readonly attrs?: Attrs;
}): HTMLButtonElement {
  const row = btn("", opts.danger ? "gap-line gap-line-danger" : opts.plain ? "gap-line" : "gap-line gap-line-link", opts.onChoose);
  if (opts.icon) row.append(lineIcon(opts.icon));
  row.append(el("span", "gap-line-label", opts.label));
  row.disabled = opts.disabled === true;
  mark(row, opts.attrs);
  return row;
}

export interface InputRow {
  readonly row: HTMLElement;
  readonly input: HTMLInputElement;
}

export function inputRow(opts: {
  readonly label: string;
  readonly value?: string;
  readonly placeholder?: string;
  readonly secret?: boolean;
  readonly onInput?: (value: string) => void;
  readonly end?: Node | null;
  readonly attrs?: Attrs;
}): InputRow {
  const row = el("div", "gap-line");
  const label = el("label", "gap-line-field");
  const input = el("input", "gap-line-input");
  input.type = opts.secret ? "password" : "text";
  input.autocomplete = "off";
  input.setAttribute("spellcheck", "false");
  input.setAttribute("autocapitalize", "off");
  input.setAttribute("aria-label", opts.label);
  if (opts.placeholder) input.placeholder = opts.placeholder;
  input.value = opts.value ?? "";
  mark(input, opts.attrs);
  input.addEventListener("input", () => opts.onInput?.(input.value));
  label.append(el("span", "gap-line-name", opts.label), input);
  row.append(label);
  if (opts.end) row.append(opts.end);
  return { row, input };
}

export function pickRow(opts: {
  readonly label: string;
  readonly value: string;
  readonly options: ReadonlyArray<{ readonly value: string; readonly label: string }>;
  readonly onPick: (value: string) => void;
  readonly attrs?: Attrs;
}): HTMLElement {
  const row = el("label", "gap-line");
  const select = el("select", "gap-line-select");
  select.setAttribute("aria-label", opts.label);
  for (const { value, label } of opts.options) {
    const option = el("option", "", label);
    option.value = value;
    option.setAttribute("value", value);
    select.append(option);
  }
  select.value = opts.value;
  mark(select, opts.attrs);
  select.addEventListener("change", () => opts.onPick(select.value));
  row.append(el("span", "gap-line-label", opts.label), select);
  return row;
}

/** An on/off row: a switch applies at once, a check is part of a form. */
export function toggleRow(opts: {
  readonly label: string;
  readonly description?: string;
  readonly checked: boolean;
  readonly disabled?: boolean;
  readonly look: "switch" | "check";
  readonly onChange?: (checked: boolean) => void;
  readonly attrs?: Attrs;
}): HTMLElement {
  const row = el("label", "gap-line");
  const box = el("input", opts.look === "switch" ? "gap-switch" : "gap-check");
  box.type = "checkbox";
  if (opts.look === "switch") box.setAttribute("role", "switch");
  box.setAttribute("aria-label", opts.label);
  box.checked = opts.checked;
  box.disabled = opts.disabled === true || !opts.onChange;
  mark(box, opts.attrs);
  box.addEventListener("change", () => opts.onChange?.(box.checked));
  row.append(words(opts.label, opts.description), box);
  return row;
}

export interface Sheet {
  readonly dialog: HTMLDialogElement;
  readonly body: HTMLElement;
  close(): void;
}

/** A dialog over the page. Escape, a press outside it and its cross close it, and the focus goes back to its row. */
export function openSheet(opts: {
  readonly title: string;
  readonly line?: string;
  readonly icon?: Node;
  readonly attrs?: Attrs;
  readonly onClose?: () => void;
}): Sheet {
  const dialog = el("dialog", "gap-dialog");
  dialog.setAttribute("aria-label", opts.title);
  mark(dialog, opts.attrs);
  const body = el("div", "gap-dialog-body");
  let open = true;
  const close = () => {
    if (!open) return;
    open = false;
    dialog.close?.();
    dialog.remove();
    opts.onClose?.();
  };
  const head = el("div", "gap-dialog-head");
  const names = el("div", "gap-dialog-names");
  names.append(el("h3", "gap-dialog-title", opts.title));
  if (opts.line) names.append(el("p", "gap-muted", opts.line));
  const cross = btn("", "gap-btn gap-btn-quiet gap-dialog-close", close);
  cross.setAttribute("aria-label", "Close");
  cross.append(lineIcon(ICONS.close));
  if (opts.icon) head.append(opts.icon);
  head.append(names, cross);
  const panel = el("div", "gap-dialog-panel");
  panel.append(head, body);
  dialog.append(panel);
  dialog.addEventListener("cancel", (ev) => {
    ev.preventDefault();
    close();
  });
  // The page under the dialog closes its own panels on Escape too.
  dialog.addEventListener("keydown", (ev) => {
    if ((ev as KeyboardEvent).key !== "Escape") return;
    ev.stopPropagation();
    ev.preventDefault();
    close();
  });
  dialog.addEventListener("click", (ev) => {
    if (ev.target === dialog) close();
  });
  document.body.append(dialog);
  if (typeof dialog.showModal === "function") dialog.showModal();
  else dialog.open = true;
  return { dialog, body, close };
}

/** A form of `rows` with its one button, which waits for `submit` and says why it failed. */
export function rowForm(opts: {
  readonly label: string;
  readonly submitLabel: string;
  readonly rows: readonly Node[];
  readonly before?: Node | null;
  readonly attrs?: Attrs;
  readonly submit: () => Promise<void>;
}): { readonly form: HTMLFormElement; readonly button: HTMLButtonElement; readonly error: HTMLElement } {
  const form = el("form", "gap-line-form");
  form.setAttribute("aria-label", opts.label);
  const button = el("button", "gap-btn gap-btn-primary", opts.submitLabel);
  button.type = "submit";
  mark(button, opts.attrs);
  const error = errorLine("");
  const actions = el("div", "gap-line-actions");
  if (opts.before) actions.append(opts.before);
  actions.append(button);
  let pending = false;
  form.addEventListener("submit", (ev) => {
    ev.preventDefault();
    if (pending || button.disabled) return;
    pending = true;
    error.textContent = "";
    error.hidden = true;
    form.setAttribute("aria-busy", "true");
    void opts
      .submit()
      .catch((err) => {
        error.textContent = errorTextOf(err, "That didn't work. Try again.");
        error.hidden = false;
      })
      .finally(() => {
        pending = false;
        form.removeAttribute("aria-busy");
      });
  });
  form.append(...opts.rows, error, actions);
  return { form, button, error };
}

/** Asks before `act`, which can't be taken back. */
export function confirmSheet(opts: {
  readonly title: string;
  readonly text: string;
  readonly act: string;
  readonly attrs?: Attrs;
  readonly run: () => Promise<void>;
  readonly onClose?: () => void;
}): Sheet {
  const sheet = openSheet({ title: opts.title, onClose: opts.onClose });
  const cancel = btn("Cancel", "gap-btn", () => sheet.close());
  const { form, button } = rowForm({
    label: opts.title,
    submitLabel: opts.act,
    rows: [rowNote(opts.text)],
    before: cancel,
    attrs: opts.attrs,
    submit: async () => {
      await opts.run();
      sheet.close();
    },
  });
  button.className = "gap-btn gap-btn-danger";
  replaceAll(sheet.body, form);
  cancel.focus();
  return sheet;
}
