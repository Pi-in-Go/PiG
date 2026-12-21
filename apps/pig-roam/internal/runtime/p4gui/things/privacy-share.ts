// Pure DOM port of apps/p4/plugins/things/private-choice.tsx, private-switch.tsx, and share-why.tsx.
import {
  type ShareRow,
  type ShareSetter,
  el,
  leavingOnPrivate,
  makeAvatar,
  makeErrorLine,
  rungLabel,
  setErrorLine,
} from "./types.ts";
import { openConfirmSheet } from "./row-sheet.ts";
import { RowList, RowNote, SwitchRow, ValueRow } from "./rows.ts";

export interface PrivateChoiceProps {
  readonly checked: boolean;
  readonly onChange: (checked: boolean) => void;
}

export function PrivateChoice({ checked, onChange }: PrivateChoiceProps): HTMLLIElement {
  return SwitchRow({
    label: "Private",
    description: "Only you and people you add see it.",
    checked,
    onChange,
    data: { "data-things-private-choice": "" },
  });
}

export interface PrivateSwitchProps {
  readonly isRoot?: boolean;
  readonly isPrivate: boolean;
  readonly rows?: readonly ShareRow[];
  readonly onSetPrivate: (next: boolean) => Promise<unknown> | void;
  readonly mount?: HTMLElement;
}

export function PrivateSwitch({
  isRoot = false,
  isPrivate,
  rows,
  onSetPrivate,
  mount,
}: PrivateSwitchProps): HTMLElement | null {
  if (isRoot) return null;

  let current = isPrivate;
  let pending = false;
  const wrap = el("div", { className: "pt-sheet-rows" });
  const errLine = makeErrorLine();

  const render = () => {
    const sw = SwitchRow({
      label: "Private",
      description: "Inherited roles stop here; inherited Admins still come in.",
      checked: current,
      disabled: pending,
      data: { "data-things-private": "" },
      onChange: (on) => {
        if (on) {
          const leaving = rows ? leavingOnPrivate(rows) : undefined;
          const summaryText =
            leaving === undefined
              ? "Inherited Admins still come in."
              : leaving.length === 0
                ? "Nobody stops coming in."
                : "These stop coming in:";
          const children: Node[] = [];
          if (leaving && leaving.length > 0) {
            children.push(
              RowList({
                children: leaving.map((row) =>
                  ValueRow({
                    label: row.name,
                    icon: makeAvatar(row.name, row.party.kind),
                    data: { "data-things-private-leaving": row.partyKey },
                  })
                ),
              })
            );
          }
          if (leaving !== undefined) {
            children.push(RowNote({ text: "Inherited Admins still come in." }));
          }
          openConfirmSheet({
            title: "Make this place private?",
            text: summaryText,
            act: "Make private",
            danger: false,
            data: { "data-things-private-confirm": "" },
            mount,
            children,
            onClose: () => {
              render();
            },
            onConfirm: async () => {
              pending = true;
              setErrorLine(errLine);
              try {
                await onSetPrivate(true);
                current = true;
              } catch (err) {
                setErrorLine(errLine, err instanceof Error ? err.message : String(err));
                throw err;
              } finally {
                pending = false;
                render();
              }
            },
          });
          return;
        }
        pending = true;
        setErrorLine(errLine);
        Promise.resolve(onSetPrivate(false))
          .then(() => {
            current = false;
          })
          .catch((err) => {
            setErrorLine(errLine, err instanceof Error ? err.message : String(err));
          })
          .finally(() => {
            pending = false;
            render();
          });
      },
    });
    wrap.replaceChildren(RowList({ children: [sw] }), errLine);
  };

  render();
  return wrap;
}

export function setterText(by: ShareSetter): string {
  switch (by.kind) {
    case "person":
      return by.name;
    case "agent":
      return by.name ?? "an agent";
    case "removed":
      return "someone removed";
    case "system":
      if (by.reason === "owner") return "the system, as the owner";
      if (by.reason === "maker") return "the system, as its maker";
      return "the system, as this place's own agents";
    case "plugin":
      return `the plugin ${by.name}`;
    case "link":
      return `an invite link from ${setterText(by.maker)}`;
  }
}

export interface WhyLineProps {
  readonly row: ShareRow & {
    readonly extras?: readonly string[];
    readonly elevation?: { readonly decides?: boolean; readonly summary?: string };
  };
  readonly placeName?: string;
  readonly onThing?: boolean;
}

const LIST_FMT =
  typeof Intl !== "undefined" && typeof Intl.ListFormat === "function"
    ? new Intl.ListFormat("en", { type: "conjunction" })
    : null;

function formatList(items: readonly string[]): string {
  if (LIST_FMT) return LIST_FMT.format(items);
  if (items.length <= 1) return items[0] ?? "";
  if (items.length === 2) return `${items[0]} and ${items[1]}`;
  return `${items.slice(0, -1).join(", ")}, and ${items[items.length - 1]}`;
}

/** A row's role parts: its rung label followed by any extra plugin role labels (Wave 19C share.ts). */
export function roleParts(
  row: { readonly extras?: readonly string[] },
  rung: string,
  extraLabels?: ReadonlyMap<string, string>
): readonly string[] {
  const extras = (row.extras ?? []).map((name) => extraLabels?.get(name) ?? name);
  return [rung, ...extras];
}

function setLine(role: string, place: string | null, onThing: boolean, by: string): string {
  if (place !== null) return `${role}, set at ${place} by ${by}`;
  return onThing ? `${role}, set on this thing by ${by}` : `${role}, set here by ${by}`;
}

function linkLine(role: string, place: string | null, onThing: boolean, maker: string): string {
  if (place !== null) return `${role}, set at ${place} through an invite link from ${maker}`;
  return onThing
    ? `${role}, set on this thing through an invite link from ${maker}`
    : `${role}, set here through an invite link from ${maker}`;
}

export function formatWhyText({ row, placeName, onThing = false }: WhyLineProps): string {
  const place = row.from === null ? null : (placeName || row.from);
  const setWord = formatList(roleParts(row, rungLabel(row.set)));
  const elevated = row.elevation?.summary;
  const said =
    elevated !== undefined && row.elevation?.decides === true
      ? `${rungLabel(row.set)}, ${elevated}`
      : row.by.kind === "link"
        ? linkLine(setWord, place, onThing, setterText(row.by.maker))
        : setLine(setWord, place, onThing, setterText(row.by));
  const line = row.set === row.role ? said : `${said}, limited to ${rungLabel(row.role)} here`;
  return elevated === undefined || row.elevation?.decides === true ? line : `${line}; ${elevated}`;
}

export function WhyLine(props: WhyLineProps): HTMLElement {
  return el("span", {
    className: "pt-hint",
    text: formatWhyText(props),
    data: { "data-things-why-line": props.row.partyKey },
  });
}

export function WhyDisclosure(props: WhyLineProps): HTMLElement {
  let open = false;
  const wrap = el("div", { className: "pt-sheet-rows" });
  const btn = el("button", {
    className: "pt-btn pt-btn-tertiary pt-why-toggle",
    type: "button",
    text: "Why?",
    data: { "data-things-why-toggle": props.row.partyKey },
  });
  btn.setAttribute("aria-expanded", "false");
  const box = el("div", { className: "pt-why-box" }, WhyLine(props));
  box.hidden = true;
  box.setAttribute("hidden", "");

  btn.addEventListener("click", (ev) => {
    ev.stopPropagation();
    open = !open;
    btn.setAttribute("aria-expanded", open ? "true" : "false");
    box.hidden = !open;
    if (open) box.removeAttribute("hidden");
    else box.setAttribute("hidden", "");
  });
  wrap.appendChild(btn);
  wrap.appendChild(box);
  return wrap;
}
