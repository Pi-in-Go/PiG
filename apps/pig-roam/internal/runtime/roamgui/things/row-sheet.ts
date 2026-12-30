// Pure DOM port of apps/p4/plugins/things/row-sheet.tsx and apps/p4/plugins/things/thing-row-sheet.tsx.
import {
  type DataAttrs,
  NAME_MAX,
  el,
  holds,
  isNarrowViewport,
  makeErrorLine,
  makeGlyph,
  onLeave,
  setErrorLine,
} from "./types.ts";

export interface SheetHandle {
  readonly element: HTMLElement;
  readonly close: () => void;
}

export interface SmallSheetProps {
  readonly kind: "row" | "confirm" | "frame";
  readonly title?: string;
  readonly data?: DataAttrs;
  readonly onClose: () => void;
  readonly mount?: HTMLElement;
  readonly build: (close: () => void) => Node | readonly Node[];
}

export function openSmallSheet({ kind, title, data, onClose, mount, build }: SmallSheetProps): SheetHandle {
  const narrow = isNarrowViewport();
  const backdrop = el("div", {
    className: "pt-sheet-backdrop",
    data: narrow ? { "data-narrow": "" } : undefined,
  });
  const dialog = el("div", {
    className: [
      "pt-sheet-dialog",
      kind === "confirm" ? "pt-sheet-confirm" : "",
      narrow ? "pt-sheet-drawer" : "",
    ]
      .filter(Boolean)
      .join(" "),
    role: "dialog",
    ariaLabel: title,
    data,
  });
  dialog.setAttribute("aria-modal", "true");
  dialog.setAttribute("tabindex", "-1");
  const opener = document.activeElement as HTMLElement | null;
  if (narrow) dialog.appendChild(el("span", { className: "pt-sheet-handle" }));

  let closed = false;
  const close = () => {
    if (closed) return;
    closed = true;
    const focused = holds(backdrop, document.activeElement);
    backdrop.remove();
    if (focused && opener && holds(document.body, opener)) opener.focus?.({ preventScroll: true });
    onClose();
  };

  backdrop.addEventListener("click", (ev) => {
    if (ev.target === backdrop && !dialog.hasAttribute("aria-busy")) close();
  });
  dialog.addEventListener("keydown", (ev) => {
    if (ev.key === "Escape" && !ev.isComposing) {
      ev.stopPropagation();
      if (!dialog.hasAttribute("aria-busy")) close();
    } else if (ev.key === "Tab") {
      // Sheets are mounted outside their opener, so the parent panel cannot contain Tab here.
      const controls = Array.from(dialog.querySelectorAll<HTMLElement>("button, input, select, textarea, a[href], [tabindex]"))
        .filter((node) => node.tabIndex >= 0 && !node.matches(":disabled") && node.getClientRects().length);
      const first = controls[0];
      const last = controls.at(-1);
      const active = document.activeElement;
      if (!first || (ev.shiftKey ? active === first || active === dialog : active === last)) {
        ev.preventDefault();
        (ev.shiftKey ? last : first)?.focus();
      }
    }
  });

  const content = build(close);
  if (Array.isArray(content)) {
    for (const node of content) dialog.appendChild(node);
  } else {
    dialog.appendChild(content as Node);
  }
  backdrop.appendChild(dialog);
  (mount || document.body).appendChild(backdrop);
  // The keys (Escape) are the sheet's from the start; a title it opens for renaming takes them itself.
  (dialog.querySelector<HTMLElement>("[data-things-row-rename]:not(button)") ?? dialog).focus?.({ preventScroll: true });
  return { element: backdrop, close };
}

export interface SheetFrameProps {
  readonly title: string;
  readonly data?: DataAttrs;
  readonly onClose: () => void;
  readonly mount?: HTMLElement;
  readonly children: readonly (Node | null | undefined | false)[];
}

export function openSheetFrame({ title, data, onClose, mount, children }: SheetFrameProps): SheetHandle {
  return openSmallSheet({
    kind: "frame",
    title,
    data,
    onClose,
    mount,
    build: (close) => {
      const closeBtn = el("button", {
        className: "pt-btn pt-btn-tertiary",
        type: "button",
        ariaLabel: "Close",
        text: "×",
        data: { "data-sheet-close": "" },
      });
      closeBtn.addEventListener("click", close);
      const head = el(
        "div",
        { className: "pt-sheet-head" },
        el("div", { className: "pt-sheet-head-text" }, el("h2", { className: "pt-sheet-title", text: title })),
        closeBtn
      );
      const body = el("div", { className: "pt-sheet-rows" });
      for (const ch of children) if (ch) body.appendChild(ch);
      return [head, body];
    },
  });
}

export interface RowSheetProps {
  readonly icon?: Node | string;
  readonly title: string;
  readonly line?: string;
  readonly note?: string;
  readonly rename?: "only" | "allowed";
  readonly onRename?: (nextName: string) => Promise<unknown> | void;
  readonly onClose: () => void;
  readonly data?: DataAttrs;
  readonly mount?: HTMLElement;
  readonly body: (ctx: { close: () => void; rename: () => void; setError: (message?: string) => void }) => Node | readonly Node[];
}

export function openRowSheet({
  icon,
  title,
  line,
  note,
  rename,
  onRename,
  onClose,
  data,
  mount,
  body,
}: RowSheetProps): SheetHandle {
  return openSmallSheet({
    kind: "row",
    title,
    data: { "data-things-row-sheet": "", ...(data || {}) },
    onClose,
    mount,
    build: (close) => {
      let currentTitle = title;
      let pending = false;
      const errLine = makeErrorLine();
      const headText = el("div", { className: "pt-sheet-head-text" });
      const titleEl = el("h2", { className: "pt-sheet-title", text: currentTitle });
      const lineEl = line ? el("span", { className: "pt-sheet-line", text: line }) : null;
      headText.appendChild(titleEl);
      if (lineEl) headText.appendChild(lineEl);

      const renderHeadText = (node: Node) => {
        const nodes: Node[] = [node];
        if (lineEl) nodes.push(lineEl);
        headText.replaceChildren(...nodes);
      };

      let inputEl: HTMLInputElement | null = null;
      const showTitle = () => {
        // Let go of first: a field leaving the page blurs, which would save it.
        inputEl = null;
        titleEl.textContent = currentTitle;
        renderHeadText(titleEl);
      };

      const startRename = () => {
        if (inputEl) return;
        const trigger = document.activeElement as HTMLElement | null;
        const input = el("input", {
          className: "pt-title-input",
          type: "text",
          ariaLabel: currentTitle,
          data: { "data-things-row-rename": "" },
        });
        input.value = currentTitle;
        input.setAttribute("autocomplete", "off");
        input.setAttribute("maxlength", String(NAME_MAX));

        const cancel = () => {
          setErrorLine(errLine);
          if (rename === "only") {
            inputEl = null;
            close();
          } else showTitle();
        };

        const save = async () => {
          if (pending) return;
          const next = input.value.trim();
          if (!onRename || !next || next === currentTitle) {
            cancel();
            return;
          }
          pending = true;
          input.disabled = true;
          setErrorLine(errLine);
          try {
            await onRename(next);
            currentTitle = next;
            if (rename === "only") close();
            else showTitle();
          } catch (err) {
            input.disabled = false;
            setErrorLine(errLine, err instanceof Error ? err.message : String(err));
          } finally {
            pending = false;
          }
        };

        input.addEventListener("keydown", (ev) => {
          const k = (ev as KeyboardEvent).key;
          if (k === "Enter") {
            ev.preventDefault();
            void save();
          } else if (k === "Escape") {
            ev.preventDefault();
            ev.stopPropagation();
            cancel();
            if (rename !== "only") trigger?.focus({ preventScroll: true });
          }
        });
        onLeave(input, () => {
          if (!pending && inputEl === input) void save();
        });

        inputEl = input;
        renderHeadText(input);
        input.focus();
      };

      const head = el("div", { className: "pt-sheet-head" });
      if (icon) head.appendChild(typeof icon === "string" ? makeGlyph(icon, "pt-icon") : icon);
      head.appendChild(headText);
      const closeBtn = el("button", {
        className: "pt-btn pt-btn-tertiary",
        type: "button",
        ariaLabel: "Close",
        text: "×",
        data: { "data-sheet-close": "" },
      });
      closeBtn.addEventListener("click", close);
      head.appendChild(closeBtn);

      const rowsWrap = el("div", { className: "pt-sheet-rows" });
      const built = body({ close, rename: startRename, setError: (msg?: string) => setErrorLine(errLine, msg) });
      if (Array.isArray(built)) {
        for (const n of built) rowsWrap.appendChild(n);
      } else {
        rowsWrap.appendChild(built as Node);
      }

      const nodes: Node[] = [head, errLine, rowsWrap];
      if (note) nodes.push(el("p", { className: "pt-note", text: note }));
      if (rename === "only") startRename();
      return nodes;
    },
  });
}

export interface ConfirmSheetProps {
  readonly title: string;
  readonly text: string;
  readonly act: string;
  readonly danger?: boolean;
  readonly cancelText?: string;
  readonly data?: DataAttrs;
  readonly mount?: HTMLElement;
  readonly children?: readonly (Node | null | undefined | false)[];
  readonly onConfirm: () => Promise<unknown> | void;
  readonly onClose: () => void;
}

export function openConfirmSheet({
  title,
  text,
  act,
  danger = true,
  cancelText = "Cancel",
  data,
  mount,
  children = [],
  onConfirm,
  onClose,
}: ConfirmSheetProps): SheetHandle {
  return openSmallSheet({
    kind: "confirm",
    title,
    data: { "data-things-confirm": "", ...(data || {}) },
    onClose,
    mount,
    build: (close) => {
      const errLine = makeErrorLine();
      const cancelBtn = el("button", {
        className: "pt-btn",
        type: "button",
        text: cancelText,
        data: { "data-things-confirm-cancel": "" },
      });
      cancelBtn.addEventListener("click", close);

      const goBtn = el("button", {
        className: danger ? "pt-btn pt-btn-danger" : "pt-btn pt-btn-primary",
        type: "button",
        text: act,
        data: { "data-things-confirm-go": "" },
      });
      goBtn.addEventListener("click", async () => {
        const dialog = goBtn.closest<HTMLElement>('[role="dialog"]')!;
        dialog.setAttribute("aria-busy", "true");
        dialog.focus({ preventScroll: true });
        cancelBtn.disabled = goBtn.disabled = true;
        setErrorLine(errLine);
        try {
          await onConfirm();
          close();
        } catch (err) {
          dialog.removeAttribute("aria-busy");
          cancelBtn.disabled = goBtn.disabled = false;
          setErrorLine(errLine, err instanceof Error ? err.message : String(err));
          if (document.activeElement === dialog) goBtn.focus();
        }
      });

      const body = el("div", { className: "pt-sheet-rows" });
      body.appendChild(el("h2", { className: "pt-sheet-title", text: title }));
      body.appendChild(el("p", { className: "pt-note", text }));
      for (const ch of children) if (ch) body.appendChild(ch);
      body.appendChild(errLine);
      body.appendChild(el("div", { className: "pt-sheet-buttons" }, cancelBtn, goBtn));
      return body;
    },
  });
}
