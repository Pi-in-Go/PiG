// Port of apps/p4/plugins/coding/start-composer.tsx.
// Centered "What do you want to do?" start block with PlacePicker, location label,
// FirstLogin banner (when no model is available), model selector, composer form,
// and real @ completion popover wired to POST /api/mentions/complete.

import { pastedImages } from "./pasted-images.ts";
import { openCommandPage } from "./command-page.ts";
import { basenameOf, createIcon, el } from "./dom.ts";
import { folderPage } from "./folder-page.ts";
import { renderPlacePicker } from "./place-picker.ts";
import { dismissable } from "./popup.ts";
import { renderChangeFolder, renderPillSentence, renderWithoutProject, slot } from "./start-where.ts";
import { ATTACH_MAX, type CodingShellLike, MSG, type PlaceOption, type WorkspaceId } from "./types.ts";
export { ATTACH_MAX };

export interface StartUpdate {
  readonly place?: WorkspaceId;
  readonly models?: readonly StartModel[];
}
const updates = new WeakMap<Element, (change: StartUpdate) => void>();

/** Tells a start screen that stays, with its message and files, another place to start at or the models offered now. */
export function updateStartComposer(composer: Element, change: StartUpdate): void {
  updates.get(composer)?.(change);
}
const TOUR_VIEW = "gui-onboarding-tour";

export interface StartModel {
  readonly id: string;
  readonly name?: string;
  readonly provider?: string;
  readonly providerName?: string;
}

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
  models?: readonly StartModel[];
  activeModel?: string;
  onAddProvider?: () => void;
  onPlaceChange?: (place: WorkspaceId) => void;
  /** Opens the form a project is made with; the project made is then given as the place. */
  onNewProject?: () => void;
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

/** A model as upstream's picker words it: its name, and whose it is. */
export function modelWords(model: StartModel): { readonly name: string; readonly provider: string } {
  const cut = model.id.indexOf("/");
  const provider = model.provider || (cut > 0 ? model.id.slice(0, cut) : "");
  const rest = provider && model.id.startsWith(`${provider}/`) ? model.id.slice(provider.length + 1) : model.id;
  return { name: model.name && model.name !== model.id ? model.name : rest, provider: model.providerName || provider };
}

/** PiG's pig above the start heading, in the sprite the user chose. */
function renderStartMark(): HTMLElement {
  return el("div", {
    className: "pgc-start-mark",
    attrs: { "aria-hidden": "true" },
    children: [el("img", { attrs: { src: "/logo.png", alt: "" } })],
  });
}

/** The start screen of somebody whose role makes no session (upstream start-composer.tsx `NoStart`): why, and what to do. */
export function renderNoStart(): HTMLElement {
  return el("div", {
    className: "pgc-start-composer",
    dataset: { codingStartDenied: "" },
    children: [
      el("div", {
        className: "pgc-start-head",
        children: [
          renderStartMark(),
          el("h2", { className: "pgc-start-heading", text: MSG.cantStartTitle }),
          el("p", { className: "pgc-start-why", text: MSG.cantStartWhy }),
        ],
      }),
    ],
  });
}

export function renderStartComposer(opts: StartComposerOptions): HTMLElement {
  let selectedPlace = opts.place;
  // Where the project's session works, when that isn't the project's own folder.
  let elsewhere: { readonly kind: "folder"; readonly folder: string } | { readonly kind: "scratch" } | null = null;
  const models = opts.models ?? opts.shell.getState?.()?.models ?? [];
  let discoveredModels: readonly StartModel[] = [...models];
  let selectedModel = opts.activeModel ?? opts.shell.getState?.()?.activeModel ?? "";
  let modelPicked = false;
  /** Pi has no model to answer with; another harness brings its own. */
  let noModels = opts.models?.length === 0;
  let sending = false;
  // The session made for a prompt the shell then refused: sending again uses it rather than making another.
  let made: { readonly id: string; readonly place: WorkspaceId; readonly where: string; readonly cwd: string } | null = null;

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
  const mark = renderStartMark();
  const heading = el("h2", { className: "pgc-start-heading", text: MSG.whatToDo });

  // "Work without a project", or "Work on <place>", as upstream's one sentence with the picker in it.
  const placesBar = el("div", { className: "pgc-start-places", dataset: { codingStartPlaces: "" } });
  const choosePlace = (next: WorkspaceId) => {
    selectedPlace = next;
    elsewhere = null;
    void readModels();
    container.dataset.codingStartComposer = next;
    closeMentionPopover();
    showPlace();
    opts.onPlaceChange?.(next);
  };
  const reset = el("button", {
    className: "pgc-icon-btn pgc-start-reset",
    attrs: { type: "button", "aria-label": MSG.resetWhere, title: MSG.resetWhere },
    dataset: { codingStartReset: "" },
    children: [createIcon("close")],
  });
  reset.addEventListener("click", () => {
    choosePlace(opts.root);
    placesBar.querySelector<HTMLElement>("[data-coding-where]")?.focus?.();
  });
  const focusWhere = () => placesBar.querySelector<HTMLElement>("[data-coding-where]")?.focus?.();
  const openFolder = async (path: string) => {
    const project = opts.places.find((p) => p.workspace === selectedPlace)?.path;
    // What is in the project is open already.
    if (project && path.startsWith(project) && /[\\/]/.test(path[project.length] ?? "")) return path;
    return opts.shell.selectProject!(path);
  };
  const workIn = (next: typeof elsewhere) => {
    elsewhere = next;
    closeMentionPopover();
    showPlace();
  };
  function openChangeFolder(anchor: HTMLElement) {
    const own = projectFolder();
    const place = opts.places.find((p) => p.workspace === selectedPlace)?.name || basenameOf(own);
    openCommandPage(anchor, folderPage({
      shell: opts.shell,
      title: elsewhere ? MSG.changeLocation : MSG.changeFolder,
      value: elsewhere?.kind === "scratch" ? undefined : (elsewhere?.folder ?? own),
      preset: { title: MSG.projectFolder(place), folder: own, onPick: () => workIn(null) },
      scratch: { current: elsewhere?.kind === "scratch", onPick: () => workIn({ kind: "scratch" }) },
      onPick: async (path) => {
        const folder = path === own ? own : await openFolder(path);
        workIn(folder === own ? null : { kind: "folder", folder });
      },
    }), focusLocation);
  }
  const focusLocation = () =>
    placesBar.querySelector<HTMLElement>("[data-coding-start-change-folder], [data-coding-start-location]")?.focus?.();
  function showPlace() {
    const none = selectedPlace === opts.root;
    const canOpen = Boolean(opts.shell.selectProject);
    const picker = renderPlacePicker({
      root: opts.root,
      value: selectedPlace,
      // Read again at each opening: a project may be made or renamed meanwhile.
      get places() {
        return opts.places;
      },
      label: none ? renderWithoutProject() : undefined,
      onChange: choosePlace,
      onClosed: focusWhere,
      onNewProject: opts.onNewProject,
      folder: canOpen
        ? () => folderPage({
            shell: opts.shell,
            title: MSG.changeLocation,
            value: none ? undefined : projectFolder(),
            onPick: async (path) => choosePlace(await opts.shell.selectProject!(path)),
          })
        : undefined,
    });
    if (none) return placesBar.replaceChildren(...renderPillSentence(MSG.work(slot(0)), [picker]));
    if (!elsewhere) {
      const change = canOpen && typeof opts.shell.apiFetch === "function" ? [renderChangeFolder(projectFolder(), openChangeFolder)] : [];
      return placesBar.replaceChildren(...renderPillSentence(MSG.workOn(slot(0)), [picker]), ...change, reset);
    }
    const location = el("button", {
      className: "pgc-where-trigger",
      attrs: { type: "button", "aria-haspopup": "dialog" },
      dataset: { codingStartLocation: "" },
      children: [
        el("span", { className: "pgc-where-name", text: elsewhere.kind === "scratch" ? MSG.aScratchFolder : elsewhere.folder }),
        createIcon("arrowDown"),
      ],
    });
    const holder = el("div", { className: "pgc-picker-wrap", children: [location] });
    location.addEventListener("click", () => openChangeFolder(holder));
    placesBar.replaceChildren(...renderPillSentence(MSG.workOnIn(slot(0), slot(1)), [picker, holder]), reset);
  }
  head.append(mark, heading, placesBar);

  // The first-login ask, once a send found no model (upstream start-composer.tsx `askedModel`).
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
  const firstLoginBanner = el("div", {
    className: "pgc-first-login",
    attrs: { role: "status" },
    dataset: { codingFirstLogin: "" },
    children: [el("span", { className: "pgc-muted", text: "Connect a model provider to start a session here." }), addBtn],
  });
  firstLoginBanner.hidden = true;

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
      rows: "1",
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

  // Files wait here and go up with the message, once it is known where it is sent.
  let files: File[] = [];
  const uploaded = new Map<File, { id: string; name: string; path: string; mime: string }>();
  const chips = el("div", { className: "pgc-start-files", dataset: { codingStartFiles: "" } });
  const attachLimitMB = Math.round(ATTACH_MAX / (1024 * 1024));
  const showFiles = () => {
    chips.hidden = files.length === 0;
    chips.replaceChildren(...files.map((file) => {
      const remove = el("button", {
        className: "pgc-icon-btn",
        attrs: { type: "button", "aria-label": MSG.removeFile(file.name) },
        children: [createIcon("close")],
      });
      remove.addEventListener("click", () => {
        files = files.filter((f) => f !== file);
        showFiles();
        textarea.focus?.();
      });
      return el("span", { className: "pgc-start-file", children: [el("span", { text: file.name }), remove] });
    }));
  };
  const addFiles = (incoming: readonly File[]) => {
    const valid: File[] = [];
    const tooLarge: string[] = [];
    for (const file of incoming) {
      if (typeof file.size === "number" && file.size > ATTACH_MAX) tooLarge.push(file.name);
      else valid.push(file);
    }
    if (tooLarge.length > 0) {
      errorBox.textContent = MSG.attachTooLarge(tooLarge, attachLimitMB);
      errorBox.hidden = false;
    } else if (valid.length > 0) {
      errorBox.hidden = true;
      errorBox.textContent = "";
    }
    if (!valid.length) return;
    files = [...files, ...valid];
    showFiles();
  };
  showFiles();
  const fileInput = el("input", { attrs: { type: "file", multiple: true, tabindex: "-1", "aria-hidden": "true" } });
  fileInput.hidden = true;
  fileInput.addEventListener("change", () => {
    addFiles(Array.from(fileInput.files ?? []));
    fileInput.value = "";
    textarea.focus?.();
  });
  const attachBtn = el("button", {
    className: "pgc-icon-btn pgc-start-attach",
    attrs: { type: "button", "aria-label": MSG.attach, title: MSG.attach },
    dataset: { codingStartAttach: "" },
    children: [createIcon("add")],
  });
  attachBtn.hidden = typeof opts.shell.uploadAttachment !== "function";
  attachBtn.addEventListener("click", () => fileInput.click());

  const submitBtn = el("button", {
    className: "pgc-btn pgc-btn-primary pgc-start-send",
    attrs: { type: "submit", "aria-label": MSG.send, title: MSG.send },
    dataset: { codingStartSend: "" },
    children: [createIcon("send")],
  });
  const showReady = () => submitBtn.classList.toggle("pgc-start-ready", Boolean(textarea.value.trim()));
  textarea.addEventListener("input", showReady);
  textarea.addEventListener("paste", (ev) => {
    if (typeof opts.shell.uploadAttachment !== "function") return;
    const images = pastedImages(ev);
    if (!images.length) return;
    addFiles(images);
  });
  form.append(textarea, mentionPopover, chips, fileInput, el("div", { className: "pgc-composer-footer", children: [attachBtn, submitBtn] }));

  // What the session starts with, under the box.
  const modelWrap = el("div", { className: "pgc-start-model" });
  const modelBtn = el("button", {
    className: "pgc-start-model-button",
    attrs: { type: "button", "aria-haspopup": "listbox", "aria-expanded": "false" },
    dataset: { codingStartModel: "" },
  });
  const wordsOf = (model: StartModel): HTMLElement[] => {
    const { name, provider } = modelWords(model);
    return [el("span", { text: name }), ...(provider ? [el("span", { className: "pgc-muted", text: ` (${provider})` })] : [])];
  };
  let modelMenu: HTMLElement | null = null;
  let stopDismiss = () => {};
  const closeModels = () => {
    stopDismiss();
    modelMenu?.remove();
    modelMenu = null;
    modelBtn.setAttribute("aria-expanded", "false");
  };
  const showModel = () => {
    const model = discoveredModels.find((m) => m.id === selectedModel);
    modelBtn.replaceChildren(...(model ? wordsOf(model) : [el("span", { text: discoveredModels.length ? "Choose a model" : "No model" })]));
    modelBtn.disabled = discoveredModels.length === 0;
  };
  modelBtn.addEventListener("click", () => {
    if (modelMenu) return closeModels();
    const rows = discoveredModels.map((model) => {
      const row = el("button", {
        className: model.id === selectedModel ? "pgc-choice-row pgc-choice-current" : "pgc-choice-row",
        attrs: { type: "button", role: "option", "aria-selected": String(model.id === selectedModel) },
        dataset: { codingStartModelOption: model.id },
        children: [el("span", { className: "pgc-choice-name", children: wordsOf(model) })],
      });
      row.addEventListener("click", () => {
        selectedModel = model.id;
        modelPicked = true;
        closeModels();
        showModel();
        modelBtn.focus?.();
      });
      return row;
    });
    modelMenu = el("div", { className: "pgc-popover pgc-choice-list", attrs: { role: "listbox", "aria-label": "Model" }, children: rows });
    modelMenu.addEventListener("keydown", (ev: Event) => {
      const step = { ArrowDown: 1, ArrowUp: rows.length - 1 }[(ev as KeyboardEvent).key];
      if (!step) return;
      ev.preventDefault();
      rows[(rows.indexOf(document.activeElement as HTMLButtonElement) + step) % rows.length]?.focus();
    });
    modelWrap.appendChild(modelMenu);
    modelBtn.setAttribute("aria-expanded", "true");
    stopDismiss = dismissable(modelMenu, modelWrap, modelBtn, closeModels);
    (rows.find((row) => row.dataset.codingStartModelOption === selectedModel) ?? rows[0])?.focus();
  });
  modelWrap.appendChild(modelBtn);
  const takeModels = (list: readonly StartModel[], preferred?: string) => {
    if (list.length) discoveredModels = [...list];
    if (!modelPicked && preferred && discoveredModels.some((m) => m.id === preferred)) selectedModel = preferred;
    if (discoveredModels.length && !discoveredModels.some((m) => m.id === selectedModel)) selectedModel = discoveredModels[0]!.id;
    if (discoveredModels.length) firstLoginBanner.hidden = true;
    showModel();
  };
  takeModels(models);
  // A new session starts with what its project, else Session defaults, say now, not with the last chat's model.
  async function readModels() {
    if (opts.activeModel || typeof opts.shell.apiFetch !== "function") return;
    const place = selectedPlace;
    const at = place === opts.root ? "" : `?project=${encodeURIComponent(projectFolder())}`;
    await opts.shell
      .apiFetch<{ models?: StartModel[]; defaultModel?: string }>(`/api/models${at}`)
      .then((res) => {
        if (place !== selectedPlace) return;
        const list = Array.isArray(res?.models) ? res.models : [];
        noModels = res?.models !== undefined && list.length === 0 && (opts.shell.getState?.()?.activeHarness ?? "pig") === "pig";
        takeModels(list, res?.defaultModel);
      })
      .catch(() => {});
  }
  void readModels();

  const below = el("div", { className: "pgc-start-below" });
  if ((opts.shell.getViews?.() ?? []).some((view) => view.id === TOUR_VIEW)) {
    const around = el("button", {
      className: "pgc-show-around",
      attrs: { type: "button" },
      dataset: { onboardingShowAround: "coding" },
      children: [el("img", { attrs: { src: "/logo.png", alt: "" } }), el("span", { text: MSG.showAround })],
    });
    around.addEventListener("click", () => {
      globalThis.window?.dispatchEvent?.(new CustomEvent("pig-roam:panel", { detail: { viewId: TOUR_VIEW } }));
    });
    below.appendChild(around);
  }

  function currentCwd(): string {
    // A scratch folder is made with the session: there is none to read yet.
    if (selectedPlace === opts.root || elsewhere?.kind === "scratch") return "";
    return elsewhere?.folder ?? projectFolder();
  }

  function projectFolder(): string {
    return opts.places.find((p) => p.workspace === selectedPlace)?.path || selectedPlace;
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
    // The page may take the words for itself (chrome_shell/egg.ts); then nothing is sent.
    if (!files.length && !dispatchEvent(new CustomEvent("pig-roam:typed", { detail: text, cancelable: true }))) {
      textarea.value = "";
      showReady();
      return;
    }
    // With no model the person still typed: the message stays, and the ask says what is missing.
    if (noModels) {
      firstLoginBanner.hidden = false;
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

    const place = selectedPlace;
    const sent = files.filter((file) => !(typeof file.size === "number" && file.size > ATTACH_MAX));
    if (sent.length !== files.length) {
      const skipped = files.filter((file) => typeof file.size === "number" && file.size > ATTACH_MAX).map((file) => file.name);
      files = sent;
      showFiles();
      errorBox.textContent = MSG.attachTooLarge(skipped, attachLimitMB);
      errorBox.hidden = false;
      sending = false;
      submitBtn.disabled = false;
      return;
    }
    let cwd = currentCwd();
    const where = cwd;
    const project = elsewhere ? projectFolder() : "";
    opts.onStarting?.(place);

    try {
      for (const file of sent) {
        if (!uploaded.has(file)) uploaded.set(file, await opts.shell.uploadAttachment!(file));
      }
      if (made?.place !== place || made.where !== where) made = null;
      if (!made && typeof opts.shell.createDurableConversation === "function") {
        const conv = await opts.shell.createDurableConversation({
          title: text.slice(0, 60) || MSG.sessionName,
          model: selectedModel || undefined,
          ...(cwd ? { cwd } : { scratch: true }),
          ...(project ? { project } : {}),
        });
        if (conv?.id) made = { id: conv.id, place, where, cwd: conv.cwd || cwd };
      }
      const convId = made?.id || "";
      cwd = made?.cwd || cwd;
      // The session goes on with the model it started with.
      if (selectedModel) opts.shell.setModel?.(selectedModel);
      if (typeof opts.shell.sendPrompt === "function") {
        await opts.shell.sendPrompt(text, {
          cwd: cwd || undefined,
          model: selectedModel || undefined,
          durableConversationId: convId || undefined,
          ...(sent.length ? { attachments: sent.map((file) => uploaded.get(file)!).map(({ id, name, path, mime }) => ({ id, name, path, mime })) } : {}),
        });
      }
      textarea.value = "";
      showReady();
      made = null;
      files = files.filter((file) => !sent.includes(file));
      showFiles();
      opts.onCreated?.(convId || place, text, place);
    } catch (err: any) {
      errorBox.textContent = String(err?.message || err || MSG.cantStartHere);
      errorBox.hidden = false;
    } finally {
      sending = false;
      submitBtn.disabled = false;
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

  updates.set(container, ({ place, models: list }) => {
    if (place !== undefined && place !== selectedPlace) choosePlace(place);
    if (list?.length) {
      noModels = false;
      takeModels(list);
    }
  });

  showPlace();
  container.append(head, firstLoginBanner, errorBox, form, modelWrap, below);
  return container;
}
