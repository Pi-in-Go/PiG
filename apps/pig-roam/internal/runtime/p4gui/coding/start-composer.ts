// Port of apps/p4/plugins/coding/start-composer.tsx.
// Centered "What do you want to do?" start block with PlacePicker, location label,
// FirstLogin banner (when no model is available), model selector, composer form,
// and real @ completion popover wired to POST /api/mentions/complete.

import { createIcon, el } from "./dom.ts";
import { renderPlacePicker } from "./place-picker.ts";
import { type CodingShellLike, MSG, type PlaceOption, type WorkspaceId } from "./types.ts";

export interface MentionCandidate {
  key: string;
  label: string;
  hint?: string;
  icon?: string;
  score?: number;
  continueWith?: string;
  typed?: string;
  subject?: unknown;
}

export interface MentionTrigger {
  start: number;
  end: number;
  query: string;
}

export interface StartComposerOptions {
  root: WorkspaceId;
  place: WorkspaceId;
  places: readonly PlaceOption[];
  shell: CodingShellLike;
  narrow?: boolean;
  models?: ReadonlyArray<{ id: string; name?: string }>;
  activeModel?: string;
  onAddProvider?: () => void;
  onPlaceChange?: (place: WorkspaceId) => void;
  /** Called as the session is about to be made: the composer must stay on screen until it is, or until it failed. */
  onStarting?: (place: WorkspaceId) => void;
  onCreated?: (sessionId: string, prompt: string, place: WorkspaceId) => void;
}

export function extractMentionTrigger(text: string, cursor: number): MentionTrigger | null {
  const safeCursor = Math.max(0, Math.min(cursor, text.length));
  let i = safeCursor - 1;
  while (i >= 0) {
    const ch = text[i]!;
    if (ch === "@") {
      const prev = i > 0 ? text[i - 1]! : "";
      if (i === 0 || /\s/.test(prev)) {
        return {
          start: i,
          end: safeCursor,
          query: text.slice(i + 1, safeCursor),
        };
      }
      return null;
    }
    if (/\s/.test(ch)) return null;
    i -= 1;
  }
  return null;
}

export function renderStartComposer(opts: StartComposerOptions): HTMLElement {
  let selectedPlace = opts.place;
  const models = opts.models ?? opts.shell.getState?.()?.models ?? [];
  let selectedModel = opts.activeModel ?? opts.shell.getState?.()?.activeModel ?? (models[0]?.id || "");
  let sending = false;
  // The session made for a prompt the shell then refused: sending again uses it rather than making another.
  let made: { readonly id: string; readonly cwd: string } | null = null;

  // Mention popover state.
  let mentionTrigger: MentionTrigger | null = null;
  let mentionItems: MentionCandidate[] = [];
  let mentionActiveIdx = 0;
  let mentionSeq = 0;

  const container = el("div", {
    className: "pgc-start-composer",
    dataset: { codingStartComposer: opts.place },
  });

  const head = el("div", { className: "pgc-start-head" });
  const mark = el("div", {
    className: "pgc-start-mark",
    attrs: { "aria-hidden": "true" },
    text: "π",
  });
  const heading = el("h2", { className: "pgc-start-heading", text: MSG.whatToDo });

  const placesBar = el("div", { className: "pgc-start-places" });
  const placePicker = renderPlacePicker({
    root: opts.root,
    value: selectedPlace,
    places: opts.places,
    narrow: opts.narrow,
    onChange: (next) => {
      selectedPlace = next;
      const matched = opts.places.find((p) => p.workspace === next);
      locLabel.textContent = matched?.path || matched?.name || next;
      container.dataset.codingStartComposer = next;
      closeMentionPopover();
      opts.onPlaceChange?.(next);
    },
  });
  const initialPlace = opts.places.find((p) => p.workspace === selectedPlace);
  const locLabel = el("span", {
    className: "pgc-start-location",
    dataset: { codingStartLocation: "" },
    text: initialPlace?.path || initialPlace?.name || opts.shell.getState?.()?.cwd || "Global",
  });
  placesBar.append(placePicker, locLabel);
  head.append(mark, heading, placesBar);

  // FirstLogin prompt when no model reaches a new session at this place (upstream start-composer.tsx:133).
  let firstLoginBanner: HTMLElement | null = null;
  if (models.length === 0) {
    firstLoginBanner = el("div", {
      className: "pgc-first-login",
      attrs: { role: "status" },
      dataset: { codingFirstLogin: "" },
    });
    firstLoginBanner.appendChild(
      el("span", {
        className: "pgc-muted",
        text: "Connect a model provider to start a session here.",
      })
    );
    const canOpenSettings = Boolean(opts.onAddProvider || opts.shell.setRoute);
    const addBtn = el("button", {
      className: "pgc-btn pgc-btn-ghost",
      attrs: {
        type: "button",
        ...(canOpenSettings ? {} : { disabled: true, title: "Settings route unavailable" }),
      },
      dataset: { codingFirstLoginAction: "" },
      text: "Add provider",
    });
    addBtn.addEventListener("click", () => {
      if (opts.onAddProvider) opts.onAddProvider();
      else opts.shell.setRoute?.("settings");
    });
    firstLoginBanner.appendChild(addBtn);
  }

  const errorBox = el("div", {
    className: "pgc-error-line",
    attrs: { role: "alert" },
    dataset: { codingStartError: "" },
  });
  errorBox.hidden = true;

  const form = el("form", {
    className: "pgc-composer-card",
    dataset: { codingStartForm: "" },
  });
  const textarea = el("textarea", {
    className: "pgc-composer-input",
    attrs: {
      rows: "3",
      placeholder: MSG.startPromptPlaceholder,
      "aria-label": MSG.whatToDo,
      "aria-autocomplete": "list",
      "aria-expanded": "false",
    },
    dataset: { codingStartInput: "" },
  });

  const mentionPopover = el("ul", {
    className: "pgc-mention-popover",
    attrs: { role: "listbox", "aria-label": "Mentions" },
    dataset: { codingMentionPopover: "" },
  });
  mentionPopover.hidden = true;

  const footer = el("div", { className: "pgc-composer-footer" });
  const modelSelect = el("select", {
    className: "pgc-select pgc-model-select",
    attrs: { "aria-label": "Model" },
    dataset: { codingStartModel: "" },
  });
  let discoveredModels = [...models];
  const populateModelSelect = (list: ReadonlyArray<{ id: string; name?: string }>) => {
    discoveredModels = [...list];
    modelSelect.replaceChildren();
    if (discoveredModels.length === 0) {
      modelSelect.appendChild(el("option", { attrs: { value: "" }, text: "Choose a model" }));
      return;
    }
    if (!selectedModel || !discoveredModels.some((m) => m.id === selectedModel)) {
      selectedModel = discoveredModels[0]?.id || "";
    }
    for (const m of discoveredModels) {
      const opt = el("option", { attrs: { value: m.id }, text: m.name || m.id });
      if (m.id === selectedModel) opt.selected = true;
      modelSelect.appendChild(opt);
    }
    modelSelect.value = selectedModel;
    if (firstLoginBanner) {
      firstLoginBanner.hidden = true;
    }
  };
  populateModelSelect(models);
  if (models.length === 0 && typeof opts.shell.apiFetch === "function") {
    void opts.shell
      .apiFetch<{ models?: Array<{ id: string; name?: string }> }>("/api/models")
      .then((res) => {
        const fetched = Array.isArray(res?.models) ? res.models : [];
        if (fetched.length > 0 && modelSelect.isConnected) {
          populateModelSelect(fetched);
        }
      })
      .catch(() => {});
  }
  modelSelect.addEventListener("change", () => {
    selectedModel = modelSelect.value;
    opts.shell.setModel?.(selectedModel);
  });

  const submitBtn = el("button", {
    className: "pgc-btn pgc-btn-primary pgc-start-send",
    attrs: { type: "submit" },
    dataset: { codingStartSend: "" },
    children: [createIcon("send"), el("span", { text: MSG.send })],
  });

  footer.append(modelSelect, submitBtn);
  form.append(textarea, mentionPopover, footer);

  function currentCwd(): string {
    const matched = opts.places.find((p) => p.workspace === selectedPlace);
    const raw = matched?.path || matched?.workspace || opts.shell.getState?.()?.cwd || "";
    return raw === "pi" ? "" : raw;
  }

  function closeMentionPopover() {
    mentionSeq += 1;
    mentionTrigger = null;
    mentionItems = [];
    mentionActiveIdx = 0;
    mentionPopover.hidden = true;
    mentionPopover.replaceChildren();
    textarea.setAttribute("aria-expanded", "false");
  }

  function renderMentionPopover() {
    if (!mentionTrigger || mentionItems.length === 0) {
      mentionPopover.hidden = true;
      mentionPopover.replaceChildren();
      textarea.setAttribute("aria-expanded", "false");
      return;
    }
    if (mentionActiveIdx >= mentionItems.length) mentionActiveIdx = 0;
    if (mentionActiveIdx < 0) mentionActiveIdx = mentionItems.length - 1;

    const nodes = mentionItems.map((item, idx) => {
      const isSelected = idx === mentionActiveIdx;
      const li = el("li", {
        className: isSelected ? "pgc-mention-item pgc-mention-item-active" : "pgc-mention-item",
        attrs: {
          role: "option",
          "aria-selected": isSelected ? "true" : "false",
        },
        dataset: { codingMentionItem: item.key },
      });
      li.appendChild(el("span", { className: "pgc-mention-label", text: item.label }));
      if (item.hint) {
        li.appendChild(el("span", { className: "pgc-mention-hint", text: item.hint }));
      }
      li.addEventListener("mousedown", (ev) => {
        ev.preventDefault();
      });
      li.addEventListener("click", () => {
        applyMentionItem(item);
      });
      return li;
    });
    mentionPopover.replaceChildren(...nodes);
    mentionPopover.hidden = false;
    textarea.setAttribute("aria-expanded", "true");
  }

  function applyMentionItem(item: MentionCandidate) {
    if (!mentionTrigger) return;
    const text = textarea.value;
    const replacement = item.continueWith
      ? `@${item.continueWith}`
      : `@${item.typed || item.label} `;
    const before = text.slice(0, mentionTrigger.start);
    const after = text.slice(mentionTrigger.end);
    textarea.value = `${before}${replacement}${after}`;
    const nextCursor = before.length + replacement.length;
    if (typeof textarea.setSelectionRange === "function") {
      try {
        textarea.setSelectionRange(nextCursor, nextCursor);
      } catch {
        // Ignore in minimal mock DOMs.
      }
    }
    closeMentionPopover();
    textarea.focus?.();
  }

  async function refreshMentions() {
    if (typeof opts.shell.apiFetch !== "function") {
      closeMentionPopover();
      return;
    }
    const text = textarea.value || "";
    const cursor = typeof textarea.selectionStart === "number" ? textarea.selectionStart : text.length;
    const trigger = extractMentionTrigger(text, cursor);
    if (!trigger) {
      closeMentionPopover();
      return;
    }
    const seq = ++mentionSeq;
    mentionTrigger = trigger;
    const cwd = currentCwd();
    try {
      const res = await opts.shell.apiFetch<{
        query?: string;
        trigger?: { start?: number; end?: number; query?: string } | null;
        items?: MentionCandidate[];
      }>("/api/mentions/complete", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          cwd: cwd || undefined,
          query: trigger.query,
          text,
          cursor,
          limit: 8,
        }),
      });
      if (seq !== mentionSeq) return;
      const items = Array.isArray(res?.items) ? res.items : [];
      if (res?.trigger && typeof res.trigger.start === "number" && typeof res.trigger.end === "number") {
        mentionTrigger = {
          start: res.trigger.start,
          end: res.trigger.end,
          query: res.trigger.query ?? trigger.query,
        };
      }
      mentionItems = items;
      mentionActiveIdx = 0;
      renderMentionPopover();
    } catch {
      if (seq === mentionSeq) closeMentionPopover();
    }
  }

  const doSubmit = async () => {
    if (sending) return;
    const text = textarea.value.trim();
    if (!text) return;
    if (discoveredModels.length > 0 && !selectedModel) {
      errorBox.textContent = MSG.chooseModelFirst;
      errorBox.hidden = false;
      return;
    }
    if (typeof opts.shell.createDurableConversation !== "function" && typeof opts.shell.sendPrompt !== "function") {
      errorBox.textContent = MSG.cantStartHere;
      errorBox.hidden = false;
      return;
    }

    closeMentionPopover();
    errorBox.hidden = true;
    errorBox.textContent = "";
    sending = true;
    submitBtn.disabled = true;
    submitBtn.setAttribute("disabled", "");

    const cwd = currentCwd();
    opts.onStarting?.(selectedPlace);

    try {
      let convId = made?.cwd === cwd ? made.id : "";
      if (!convId && typeof opts.shell.createDurableConversation === "function") {
        const title = text.slice(0, 60) || MSG.sessionName;
        const conv = await opts.shell.createDurableConversation({
          title,
          model: selectedModel || undefined,
          cwd: cwd || undefined,
        });
        convId = conv?.id || "";
        if (convId) made = { id: convId, cwd };
      }
      if (typeof opts.shell.sendPrompt === "function") {
        await opts.shell.sendPrompt(text, {
          cwd: cwd || undefined,
          model: selectedModel || undefined,
          durableConversationId: convId || undefined,
        });
      }
      textarea.value = "";
      made = null;
      opts.onCreated?.(convId || selectedPlace, text, selectedPlace);
    } catch (err: any) {
      errorBox.textContent = String(err?.message || err || MSG.cantStartHere);
      errorBox.hidden = false;
    } finally {
      sending = false;
      submitBtn.disabled = false;
      submitBtn.removeAttribute("disabled");
    }
  };

  form.addEventListener("submit", (ev) => {
    ev.preventDefault();
    void doSubmit();
  });

  textarea.addEventListener("input", () => {
    void refreshMentions();
  });

  textarea.addEventListener("keydown", (ev: Event) => {
    const ke = ev as KeyboardEvent;
    const popoverOpen = !mentionPopover.hidden && mentionItems.length > 0;
    if (popoverOpen) {
      if (ke.key === "ArrowDown") {
        ke.preventDefault();
        mentionActiveIdx = (mentionActiveIdx + 1) % mentionItems.length;
        renderMentionPopover();
        return;
      }
      if (ke.key === "ArrowUp") {
        ke.preventDefault();
        mentionActiveIdx = (mentionActiveIdx - 1 + mentionItems.length) % mentionItems.length;
        renderMentionPopover();
        return;
      }
      if (ke.key === "Enter" || ke.key === "Tab") {
        ke.preventDefault();
        const item = mentionItems[mentionActiveIdx];
        if (item) applyMentionItem(item);
        return;
      }
      if (ke.key === "Escape") {
        ke.preventDefault();
        closeMentionPopover();
        return;
      }
    }
    // An Enter that ends a composition (IME) picks a word, it doesn't send.
    if (ke.key === "Enter" && !ke.shiftKey && !ke.isComposing) {
      ke.preventDefault();
      void doSubmit();
    }
  });

  if (firstLoginBanner) container.append(head, firstLoginBanner, errorBox, form);
  else container.append(head, errorBox, form);
  return container;
}
