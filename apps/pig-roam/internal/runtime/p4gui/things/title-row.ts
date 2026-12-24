// Pure DOM port of apps/p4/plugins/things/title-in-place.tsx, thing-title.tsx, and title-row.tsx.
import {
  type DataAttrs,
  NAME_MAX,
  el,
  makeErrorLine,
  makeGlyph,
  onLeave,
  setErrorLine,
} from "./types.ts";

export interface TitleInPlaceProps {
  readonly name: string;
  readonly onRename?: (nextName: string) => Promise<unknown> | void;
  readonly inline?: boolean;
  /** Told when an edit ended, saved or given up. */
  readonly onEditEnd?: () => void;
}

export function TitleInPlace({ name, onRename, inline = false, onEditEnd }: TitleInPlaceProps): HTMLElement {
  let currentName = name;
  let editing = false;
  let pending = false;

  const wrap = el("span", { className: "pt-title-in-place" });
  const errLine = makeErrorLine();

  const makeTitleNode = () =>
    el(inline ? "span" : "h2", {
      className: inline ? "pt-inline-title" : "pt-title-heading",
      text: currentName,
      data: { "data-things-name": "" },
    });

  const renderRead = () => {
    const titleNode = makeTitleNode();
    if (!onRename) {
      wrap.replaceChildren(titleNode);
      return;
    }
    const btn = el(
      "button",
      {
        className: inline ? "pt-inline-button" : "pt-title-button",
        type: "button",
        data: { "data-things-rename-open": "" },
      },
      titleNode
    );
    btn.addEventListener("click", () => {
      editing = true;
      renderEdit();
    });
    wrap.replaceChildren(btn);
  };

  const renderEdit = () => {
    const input = el("input", {
      className: inline ? "pt-inline-input" : "pt-title-input",
      type: "text",
      ariaLabel: currentName,
      data: { "data-things-rename": "" },
    });
    input.value = currentName;
    input.setAttribute("autocomplete", "off");
    input.setAttribute("maxlength", String(NAME_MAX));

    const cancel = () => {
      editing = false;
      setErrorLine(errLine);
      renderRead();
      onEditEnd?.();
    };

    const commit = async () => {
      if (pending || !editing) return;
      const next = input.value.trim();
      if (!onRename || !next || next === currentName) {
        cancel();
        return;
      }
      pending = true;
      input.disabled = true;
      setErrorLine(errLine);
      try {
        await onRename(next);
        currentName = next;
        editing = false;
        renderRead();
        onEditEnd?.();
      } catch (err) {
        input.disabled = false;
        setErrorLine(errLine, `Rename failed: ${err instanceof Error ? err.message : String(err)}`);
      } finally {
        pending = false;
      }
    };

    input.addEventListener("keydown", (ev) => {
      const key = (ev as KeyboardEvent).key;
      if (key === "Enter") {
        ev.preventDefault();
        void commit();
      } else if (key === "Escape") {
        ev.preventDefault();
        ev.stopPropagation();
        cancel();
      }
    });
    onLeave(input, () => {
      if (editing && !pending) void commit();
    });

    wrap.replaceChildren(input, errLine);
    input.focus();
  };

  renderRead();
  return wrap;
}

export interface ThingTitleProps {
  readonly name: string;
  readonly canRename: boolean;
  readonly onRename?: (nextName: string) => Promise<unknown> | void;
  readonly inline?: boolean;
}

export function ThingTitle({ name, canRename, onRename, inline = true }: ThingTitleProps): HTMLElement {
  return TitleInPlace({
    name,
    inline,
    onRename: canRename ? onRename : undefined,
  });
}

export interface WorkspaceTitleProps {
  readonly name: string;
  readonly isRoot?: boolean;
  readonly canRename: boolean;
  readonly onRename?: (nextName: string) => Promise<unknown> | void;
  readonly inline?: boolean;
  readonly onEditEnd?: () => void;
}

export function WorkspaceTitle({
  name,
  isRoot = false,
  canRename,
  onRename,
  inline = true,
  onEditEnd,
}: WorkspaceTitleProps): HTMLElement {
  return TitleInPlace({
    name,
    inline,
    onEditEnd,
    onRename: !isRoot && canRename ? onRename : undefined,
  });
}

export interface PlaceNameProps extends WorkspaceTitleProps {}
export const PlaceName = WorkspaceTitle;

export interface ThingNameProps extends ThingTitleProps {}
export const ThingName = ThingTitle;

export interface TitleRowGear {
  readonly label: string;
  readonly shown: boolean;
  readonly only?: boolean;
  readonly onToggle?: () => void;
  readonly data?: DataAttrs;
}

export interface TitleRowProps {
  readonly lead?: Node;
  readonly mark?: Node | string;
  readonly name?: string;
  readonly title?: Node;
  readonly line?: string;
  readonly actions?: readonly Node[];
  readonly gear?: TitleRowGear;
  readonly end?: Node;
  readonly level?: 1 | 2 | 3;
  readonly data?: DataAttrs;
}

export function TitleRow({
  lead,
  mark,
  name,
  title,
  line,
  actions = [],
  gear,
  end,
  level = 2,
  data,
}: TitleRowProps): HTMLElement {
  const row = el("div", { className: "pt-title-row", data });
  if (lead) row.appendChild(lead);

  const settingsShown = Boolean(gear && (gear.shown || gear.only));
  const lineWrap = el("span", { className: "pt-title-line" });
  if (mark) lineWrap.appendChild(typeof mark === "string" ? makeGlyph(mark, "pt-icon") : mark);

  const headingTag = level === 1 ? "h1" : level === 3 ? "h3" : "h2";
  const heading = el(headingTag, { className: "pt-title-heading" });
  const nameSpan = el("span", { className: "pt-title-name" });
  if (title) nameSpan.appendChild(title);
  else if (name) nameSpan.textContent = name;
  heading.appendChild(nameSpan);
  if (settingsShown) {
    heading.appendChild(el("span", { className: "pt-title-face", text: " · Settings" }));
  }
  lineWrap.appendChild(heading);

  const block = el("div", { className: "pt-title-block" }, lineWrap);
  if (line) block.appendChild(el("span", { className: "pt-title-aside", text: line }));
  row.appendChild(block);

  for (const act of actions) row.appendChild(act);

  if (gear) {
    const gearBtn = el("button", {
      className: "pt-gear",
      type: "button",
      ariaLabel: gear.label,
      text: "⚙",
      data: gear.data,
    });
    gearBtn.setAttribute("aria-pressed", settingsShown ? "true" : "false");
    if (gear.only) gearBtn.setAttribute("aria-disabled", "true");
    else if (gear.onToggle) gearBtn.addEventListener("click", () => gear.onToggle?.());
    row.appendChild(gearBtn);
  }

  if (end) row.appendChild(end);
  return row;
}
