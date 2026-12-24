// Pure DOM port of apps/p4/plugins/things/picker-shell.tsx and pick-sheet.tsx.
import { type DataAttrs, el, isNarrowViewport, matchesWords } from "./types.ts";
import { openSheetFrame, type SheetHandle } from "./row-sheet.ts";
import { ChoiceList, ChoiceRow, SearchField } from "./rows.ts";

export interface PickChoice<K extends string = string> {
  readonly key: K;
  readonly label: string;
  readonly icon?: Node | string;
  readonly current: boolean;
}

const SEARCH_THRESHOLD = 8;

export interface PickSheetProps<K extends string = string> {
  readonly title: string;
  readonly choices: readonly PickChoice<K>[];
  readonly onPick: (key: K) => void;
  readonly onClose: () => void;
  readonly data: string;
  readonly mount?: HTMLElement;
  readonly searchThreshold?: number;
}

export function buildPickList<K extends string = string>({
  choices,
  onPick,
  data,
  searchThreshold = SEARCH_THRESHOLD,
}: {
  readonly choices: readonly PickChoice<K>[];
  readonly onPick: (key: K) => void;
  readonly data: string;
  readonly searchThreshold?: number;
}): HTMLElement {
  let query = "";
  const container = el("div", { className: "pt-sheet-rows", data: { "data-things-pick-sheet": data } });
  const resultsWrap = el("div", { className: "pt-sheet-rows" });

  const renderChoices = () => {
    const found = choices.filter((ch) => matchesWords(ch.label, query));
    if (found.length === 0) {
      resultsWrap.replaceChildren(el("p", { className: "pt-note", text: "Nothing matches." }));
      return;
    }
    const items = found.map((ch) =>
      ChoiceRow({
        name: ch.label,
        icon: ch.icon,
        current: ch.current,
        end: ch.current ? "✓" : undefined,
        data: { "data-things-pick": ch.key },
        onChoose: () => onPick(ch.key),
      })
    );
    resultsWrap.replaceChildren(ChoiceList(items));
  };

  if (choices.length > searchThreshold) {
    container.appendChild(
      SearchField({
        placeholder: "Search",
        value: query,
        data: { "data-things-pick-search": "" },
        onChange: (next) => {
          query = next;
          renderChoices();
        },
      })
    );
  }
  container.appendChild(resultsWrap);
  renderChoices();
  return container;
}

export function openPickSheet<K extends string = string>({
  title,
  choices,
  onPick,
  onClose,
  data,
  mount,
  searchThreshold = SEARCH_THRESHOLD,
}: PickSheetProps<K>): SheetHandle {
  const handle = openSheetFrame({
    title,
    onClose,
    mount,
    children: [
      buildPickList({
        choices,
        data,
        searchThreshold,
        onPick: (key) => {
          onPick(key);
          handle.close();
        },
      }),
    ],
  });
  return handle;
}

export interface PickerShellProps {
  readonly triggerLabel: string;
  readonly title: string;
  readonly align?: "start" | "end";
  readonly data?: DataAttrs;
  /** The trigger's own marks: what opens the picker from elsewhere. */
  readonly triggerData?: Record<string, string>;
  readonly mount?: HTMLElement;
  readonly content: (close: () => void) => Node;
  /** Told when the popup closed. */
  readonly onClosed?: () => void;
}

export function PickerShell({
  triggerLabel,
  title,
  align = "start",
  data,
  triggerData,
  mount,
  content,
  onClosed,
}: PickerShellProps): HTMLElement {
  const wrap = el("div", { className: "pt-picker-wrap" });
  const trigger = el("button", {
    className: "pt-btn",
    type: "button",
    text: triggerLabel,
    data: { "data-things-picker-trigger": "", ...triggerData },
  });
  trigger.setAttribute("aria-haspopup", "dialog");
  trigger.setAttribute("aria-expanded", "false");
  wrap.appendChild(trigger);

  let popup: HTMLElement | null = null;
  let sheet: SheetHandle | null = null;

  const closed = () => {
    sheet = null;
    trigger.setAttribute("aria-expanded", "false");
    onClosed?.();
  };
  const close = () => {
    if (sheet) return sheet.close();
    if (!popup) return;
    popup.remove();
    popup = null;
    // At large text sizes, reaching the last choice can scroll the trigger out of its panel.
    trigger.focus();
    closed();
  };

  trigger.addEventListener("click", () => {
    if (popup || sheet) {
      close();
      return;
    }
    if (isNarrowViewport()) {
      trigger.setAttribute("aria-expanded", "true");
      sheet = openSheetFrame({
        title,
        data,
        mount,
        onClose: closed,
        children: [content(close)],
      });
      return;
    }
    // The shell scopes Escape and Tab to the innermost sheet, including this anchored one.
    const choices = el(
      "div",
      {
        className: "pt-picker-popup",
        role: "dialog",
        ariaLabel: title,
        data: { "data-align": align, ...(data || {}) },
      },
      content(close)
    );
    choices.setAttribute("tabindex", "-1");
    popup = el("div", { className: "pt-sheet-backdrop pt-picker-backdrop" }, choices);
    popup.addEventListener("click", (ev) => {
      if (ev.target === popup) close();
    });
    popup.addEventListener("keydown", (ev) => {
      if ((ev as KeyboardEvent).key === "Escape") {
        ev.stopPropagation();
        close();
      }
    });
    wrap.appendChild(popup);
    trigger.setAttribute("aria-expanded", "true");
    (choices.querySelector<HTMLElement>("input, button") ?? choices).focus({ preventScroll: true });
  });

  return wrap;
}
