// Pure DOM port of apps/p4/plugins/things/rows.tsx.
import {
  type DataAttrs,
  QUERY_MAX,
  applyData,
  el,
  isNarrowViewport,
  makeGlyph,
  renderLines,
} from "./types.ts";

export interface MoreSpec {
  readonly label: string;
  readonly onChoose: () => void;
  readonly data?: DataAttrs;
}

export interface RowListProps {
  readonly children?: readonly (Node | null | undefined | false)[];
  readonly data?: DataAttrs;
}

export function RowList({ children = [], data }: RowListProps = {}): HTMLUListElement {
  const ul = el("ul", { className: "pt-list", data });
  for (const ch of children) {
    if (ch) ul.appendChild(ch);
  }
  return ul;
}

export function RowHeading(text: string): HTMLHeadingElement {
  return el("h3", { className: "pt-heading", text });
}

export interface RowNoteProps {
  readonly text: string;
  readonly icon?: string;
  readonly end?: Node;
  readonly data?: DataAttrs;
}

export function RowNote({ text, icon, end, data }: RowNoteProps): HTMLDivElement {
  const wrap = el("div", { className: "pt-note", data });
  if (end) wrap.setAttribute("data-end", "");
  if (icon) wrap.appendChild(makeGlyph(icon, "pt-icon"));
  wrap.appendChild(el("span", { className: "pt-note-text", text }));
  if (end) wrap.appendChild(end);
  return wrap;
}

function makeMoreButton(more: MoreSpec): HTMLButtonElement {
  const btn = el("button", {
    className: "pt-more",
    type: "button",
    ariaLabel: more.label,
    text: "⋯",
    data: more.data,
  });
  btn.addEventListener("click", (ev) => {
    ev.stopPropagation();
    more.onChoose();
  });
  return btn;
}

function safeHref(url: string): string | null {
  const trimmed = String(url ?? "").trim();
  if (!trimmed || trimmed.startsWith("//")) return null;
  if (trimmed.startsWith("/") || trimmed.startsWith("./") || trimmed.startsWith("../") || trimmed.startsWith("#")) {
    return trimmed;
  }
  try {
    const parsed = new URL(trimmed, "https://pig-roam.local");
    if (parsed.protocol === "http:" || parsed.protocol === "https:" || parsed.protocol === "mailto:") {
      return trimmed;
    }
    return null;
  } catch {
    return null;
  }
}

function makeItem(opts: {
  icon?: Node | string;
  as: "div" | "button" | "a";
  href?: string;
  onClick?: () => void;
  disabled?: boolean;
  tone?: "action" | "plain" | "danger";
  current?: boolean;
  depth?: number;
  data?: DataAttrs;
  more?: MoreSpec;
  children: Node[];
}): HTMLLIElement {
  const li = el("li", { className: "pt-item" });
  const row = document.createElement(opts.as);
  row.className = "pt-row";
  if (isNarrowViewport()) row.setAttribute("data-narrow", "");
  if (opts.more) row.setAttribute("data-more", "");
  if (!opts.icon) row.setAttribute("data-iconless", "");
  if (opts.tone) row.setAttribute("data-tone", opts.tone);
  if (opts.current) {
    row.setAttribute("data-current", "");
    row.setAttribute("aria-current", "page");
  }
  if (opts.depth !== undefined) row.setAttribute("data-row-depth", String(opts.depth));
  applyData(row, opts.data);

  if (opts.as === "button") {
    row.setAttribute("type", "button");
    if (opts.disabled) {
      (row as HTMLButtonElement).disabled = true;
      row.setAttribute("disabled", "");
    }
    if (opts.onClick) row.addEventListener("click", () => opts.onClick?.());
  } else if (opts.as === "a") {
    const safe = opts.href ? safeHref(opts.href) : null;
    if (safe) row.setAttribute("href", safe);
    if (opts.onClick) row.addEventListener("click", () => opts.onClick?.());
  } else if (opts.disabled) {
    row.setAttribute("data-disabled", "");
  }

  if (opts.icon) {
    row.appendChild(typeof opts.icon === "string" ? makeGlyph(opts.icon, "pt-icon") : opts.icon);
  }
  for (const ch of opts.children) row.appendChild(ch);

  li.appendChild(row);
  if (opts.more) li.appendChild(makeMoreButton(opts.more));
  return li;
}

export interface SwitchRowProps {
  readonly label: string;
  readonly description?: string;
  readonly checked: boolean;
  readonly onChange?: (next: boolean) => void;
  readonly disabled?: boolean;
  readonly icon?: Node | string;
  readonly data?: DataAttrs;
}

let nextControlSeq = 1;

export function SwitchRow({
  label,
  description,
  checked,
  onChange,
  disabled = false,
  icon,
  data,
}: SwitchRowProps): HTMLLIElement {
  const id = `pt-sw-${nextControlSeq++}`;
  const off = !onChange || disabled;
  const input = el("input", {
    className: "pt-switch",
    type: "checkbox",
    role: "switch",
    data,
  });
  input.id = id;
  input.checked = Boolean(checked);
  input.setAttribute("aria-checked", checked ? "true" : "false");
  if (off) {
    input.disabled = true;
    input.setAttribute("disabled", "");
  }
  input.addEventListener("change", () => {
    const next = Boolean(input.checked);
    input.setAttribute("aria-checked", next ? "true" : "false");
    onChange?.(next);
  });
  const lab = el("label", { className: "pt-switch-label" }, renderLines(label, description), input);
  lab.setAttribute("for", id);
  return makeItem({ as: "div", disabled: !onChange, icon, children: [lab] });
}

export interface CheckRowProps {
  readonly label: string;
  readonly checked: boolean;
  readonly onChange: (next: boolean) => void;
  readonly icon?: Node | string;
  readonly data?: DataAttrs;
}

export function CheckRow({ label, checked, onChange, icon, data }: CheckRowProps): HTMLLIElement {
  const id = `pt-cb-${nextControlSeq++}`;
  const input = el("input", {
    className: "pt-switch",
    type: "checkbox",
    data,
  });
  input.id = id;
  input.checked = Boolean(checked);
  input.addEventListener("change", () => onChange(Boolean(input.checked)));
  const lab = el("label", { className: "pt-switch-label" }, el("span", { className: "pt-label", text: label }), input);
  lab.setAttribute("for", id);
  return makeItem({ as: "div", icon, children: [lab] });
}

export interface ValueRowProps {
  readonly label: string | Node;
  readonly value?: string | Node;
  readonly control?: Node;
  readonly onChoose?: () => void;
  readonly more?: MoreSpec;
  readonly icon?: Node | string;
  readonly data?: DataAttrs;
}

export function ValueRow({ label, value, control, onChoose, more, icon, data }: ValueRowProps): HTMLLIElement {
  const end = el("span", { className: "pt-end" });
  if (control) {
    end.appendChild(control);
  } else if (value !== undefined) {
    if (typeof value === "string") end.appendChild(el("span", { className: "pt-value", text: value }));
    else end.appendChild(value);
  }
  if (onChoose && !more) end.appendChild(makeGlyph("›", "pt-chevron"));
  const labelNode = typeof label === "string" ? el("span", { className: "pt-label", text: label }) : label;
  return makeItem({
    as: onChoose ? "button" : "div",
    onClick: onChoose,
    more,
    icon,
    data,
    children: [labelNode, end],
  });
}

export interface PickOption<V extends string = string> {
  readonly value: V;
  readonly label: string;
}

export interface PickRowProps<V extends string = string> {
  readonly label: string;
  readonly options: readonly PickOption<V>[];
  readonly value: V;
  readonly onPick?: (value: V) => void;
  readonly data?: DataAttrs;
}

export function PickRow<V extends string = string>({
  label,
  options,
  value,
  onPick,
  data,
}: PickRowProps<V>): HTMLLIElement {
  const current = options.find((o) => o.value === value)?.label ?? "";
  if (!onPick) return ValueRow({ label, value: current, data });

  const li = el("li", { className: "pt-item" });
  const trigger = el(
    "button",
    { className: "pt-row", type: "button", data },
    el("span", { className: "pt-label", text: label }),
    el("span", { className: "pt-end" }, el("span", { className: "pt-value", text: current }), makeGlyph("›", "pt-chevron"))
  );
  trigger.setAttribute("data-iconless", "");
  trigger.setAttribute("aria-haspopup", "listbox");
  trigger.setAttribute("aria-expanded", "false");
  li.appendChild(trigger);

  let menu: HTMLDivElement | null = null;
  const closeMenu = () => {
    if (menu) {
      menu.remove();
      menu = null;
      trigger.setAttribute("aria-expanded", "false");
    }
  };
  trigger.addEventListener("click", () => {
    if (menu) {
      closeMenu();
      return;
    }
    menu = el("div", { className: "pt-pick-menu", role: "listbox", data: { "data-pick-sheet": "" } });
    menu.addEventListener("keydown", (ev) => {
      if ((ev as KeyboardEvent).key === "Escape") {
        ev.stopPropagation();
        closeMenu();
        trigger.focus();
      }
    });
    for (const opt of options) {
      const btn = el(
        "button",
        {
          className: "pt-pick-option",
          type: "button",
          role: "option",
          data: { "data-pick-option": opt.value },
        },
        el("span", { text: opt.label }),
        opt.value === value ? el("span", { text: "✓" }) : null
      );
      if (opt.value === value) btn.setAttribute("aria-selected", "true");
      btn.addEventListener("click", () => {
        closeMenu();
        onPick(opt.value);
      });
      menu.appendChild(btn);
    }
    li.appendChild(menu);
    trigger.setAttribute("aria-expanded", "true");
  });
  return li;
}

export interface InputRowProps {
  readonly label: string;
  readonly description?: string;
  readonly value: string;
  readonly onChange: (value: string) => void;
  readonly onSubmit?: () => void;
  readonly placeholder?: string;
  readonly secret?: boolean;
  readonly autoFocus?: boolean;
  readonly end?: Node;
  readonly icon?: Node | string;
  readonly data?: DataAttrs;
}

export function InputRow({
  label,
  description,
  value,
  onChange,
  onSubmit,
  placeholder,
  secret = false,
  end,
  icon,
  data,
}: InputRowProps): HTMLLIElement {
  const id = `pt-in-${nextControlSeq++}`;
  const lab = el("label", { className: "pt-input-label" }, renderLines(label, description));
  lab.setAttribute("for", id);
  const input = el("input", {
    className: "pt-input",
    type: secret ? "password" : "text",
    data,
  });
  input.id = id;
  input.value = value;
  input.setAttribute("autocomplete", "off");
  if (placeholder) input.setAttribute("placeholder", placeholder);
  input.addEventListener("input", () => onChange(input.value));
  input.addEventListener("keydown", (ev) => {
    if ((ev as KeyboardEvent).key === "Enter") onSubmit?.();
  });
  const endWrap = el("span", { className: "pt-input-end" }, input, end);
  return makeItem({ as: "div", icon, children: [lab, endWrap] });
}

export interface TextRowProps {
  readonly text: string;
  readonly empty: string;
  readonly onChoose?: () => void;
  readonly whole?: boolean;
  readonly data?: DataAttrs;
}

export function TextRow({ text, empty, onChoose, whole, data }: TextRowProps): HTMLLIElement {
  const span = el("span", { className: "pt-text", text: text === "" ? empty : text });
  if (whole) span.setAttribute("data-whole", "");
  const attrs: Record<string, string | undefined> = { "data-text": "", ...(data || {}) };
  if (whole) attrs["data-whole"] = "";
  return makeItem({
    as: onChoose ? "button" : "div",
    onClick: onChoose,
    data: attrs,
    children: [span, onChoose ? makeGlyph("›", "pt-chevron") : el("span")],
  });
}

export interface ActionRowProps {
  readonly label: string;
  readonly icon?: Node | string;
  readonly onChoose?: () => void;
  readonly danger?: boolean;
  readonly plain?: boolean;
  readonly disabled?: boolean;
  readonly data?: DataAttrs;
}

export function ActionRow({
  label,
  icon,
  onChoose,
  danger,
  plain,
  disabled,
  data,
}: ActionRowProps): HTMLLIElement {
  return makeItem({
    as: "button",
    icon,
    onClick: onChoose,
    disabled,
    tone: danger ? "danger" : plain ? "plain" : "action",
    data,
    children: [el("span", { className: "pt-label", text: label }), el("span")],
  });
}

export function ChoiceList(children: readonly (Node | null | undefined | false)[] = []): HTMLUListElement {
  return RowList({ children });
}

export interface ChoiceRowProps {
  readonly name: string;
  readonly icon?: Node | string;
  readonly end?: Node | string;
  readonly onChoose?: () => void;
  readonly href?: string;
  readonly current?: boolean;
  readonly depth?: number;
  readonly disabled?: boolean;
  readonly more?: MoreSpec;
  readonly data?: DataAttrs;
}

export function ChoiceRow({
  name,
  icon,
  end,
  onChoose,
  href,
  current,
  depth,
  disabled,
  more,
  data,
}: ChoiceRowProps): HTMLLIElement {
  const endWrap = el("span", { className: "pt-end" });
  if (typeof end === "string") endWrap.appendChild(el("span", { className: "pt-value", text: end }));
  else if (end) endWrap.appendChild(end);
  return makeItem({
    as: href ? "a" : "button",
    href,
    onClick: onChoose,
    disabled,
    icon,
    current,
    depth,
    more,
    data,
    children: [el("span", { className: "pt-label", text: name }), endWrap],
  });
}

export interface SearchFieldProps {
  readonly placeholder: string;
  readonly value: string;
  readonly onChange: (next: string) => void;
  readonly data?: DataAttrs;
}

export function SearchField({ placeholder, value, onChange, data }: SearchFieldProps): HTMLDivElement {
  const input = el("input", {
    className: "pt-search-input",
    type: "search",
    ariaLabel: placeholder,
    data,
  });
  input.value = value;
  input.setAttribute("placeholder", placeholder);
  input.setAttribute("maxlength", String(QUERY_MAX));
  input.addEventListener("input", () => onChange(input.value));
  return el("div", { className: "pt-search" }, input);
}
