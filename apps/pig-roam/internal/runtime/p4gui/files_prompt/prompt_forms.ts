// Ports of apps/p4/plugins/prompt/:
// - place-location.tsx
// - composer-place.tsx
// - switches-form.tsx
// - agents-files-form.tsx
// - skills-form.tsx
// - templates-form.tsx
// - instructions-settings.tsx
// - skill-mention-web.tsx
// - template-completion.tsx

import { promptMessages } from "./messages.ts";
import {
  type AgentsFilesSwitches,
  btn,
  el,
  errorTextOf,
  matchingSkills,
  matchingTemplates,
  type MentionItem,
  offered,
  type PlaceLocation,
  type PromptContextData,
  replaceAll,
  type SkillSubject,
  type TemplateCompletionItem,
  type TwoSwitches,
} from "./types.ts";

// ---------------------------------------------------------------------------
// Place location & composer place helpers
// ---------------------------------------------------------------------------

export type PlaceLine = "reading" | "nowhere" | "denied" | "other";

export function resolvePlaceLocation(opts: {
  readonly reading?: boolean;
  readonly denied?: boolean;
  readonly machine?: string;
  readonly folder?: string;
}): PlaceLocation {
  if (opts.reading) return { kind: "reading" };
  if (opts.denied) return { kind: "denied" };
  if (!opts.machine || !opts.folder) return { kind: "nowhere" };
  return { kind: "at", machine: opts.machine, folder: opts.folder };
}

export function renderPlaceList(
  container: HTMLElement,
  opts: {
    readonly location: PlaceLocation;
    readonly inEffectOther?: boolean;
    readonly renderLine: (line: PlaceLine) => HTMLElement;
    readonly renderAt: (loc: Extract<PlaceLocation, { kind: "at" }>, target: HTMLElement) => void;
  },
): void {
  if (opts.location.kind !== "at") {
    replaceAll(container, opts.renderLine(opts.location.kind));
    return;
  }
  if (opts.inEffectOther) {
    replaceAll(container, opts.renderLine("other"));
    return;
  }
  replaceAll(container);
  opts.renderAt(opts.location, container);
}

// ---------------------------------------------------------------------------
// Shared SwitchRow / SwitchRows / SwitchesMake (`switches-form.tsx`)
// ---------------------------------------------------------------------------

/**
 * What a person turned, saved one state at a time: a switch turned while a save is out is saved after it, so the last
 * state is stored last. A state that couldn't be saved goes back to the stored one, with `error` saying why.
 */
interface SavedSwitches<T> {
  readonly state: T;
  readonly error: string;
  turn(next: T): void;
  fail(error: unknown): void;
}

function savedSwitches<T>(start: T, save: ((next: T) => void | Promise<void>) | undefined, changed: () => void): SavedSwitches<T> {
  let stored = start;
  let state = start;
  let error = "";
  let saving = false;

  const run = async () => {
    saving = true;
    while (state !== stored) {
      const sent = state;
      try {
        await save?.(sent);
        stored = sent;
      } catch (err) {
        // Turned again meanwhile: that newer state is tried in its turn.
        if (state !== sent) continue;
        state = stored;
        error = errorTextOf(err);
        changed();
      }
    }
    saving = false;
  };

  return {
    get state() {
      return state;
    },
    get error() {
      return error;
    },
    turn(next) {
      state = next;
      error = "";
      if (!saving) void run();
      changed();
    },
    fail(err) {
      error = errorTextOf(err);
      changed();
    },
  };
}

/** Puts a form's new nodes on the page; the control that had the focus has it again, by its place in the form. */
function redraw(root: HTMLElement, ...nodes: Node[]): void {
  const controls = () => Array.from(root.querySelectorAll<HTMLElement>("input, button"));
  const at = controls().indexOf(document.activeElement as HTMLElement);
  replaceAll(root, ...nodes);
  if (at >= 0) controls()[at]?.focus?.({ preventScroll: true });
}

export interface SwitchesLook {
  readonly prefix: "skills" | "templates";
  readonly note: "skillsNote" | "templatesNote";
  readonly labels: {
    readonly user: "user" | "templatesUser";
    readonly project: "project" | "templatesProject";
  };
}

export const SKILLS_LOOK: SwitchesLook = {
  prefix: "skills",
  note: "skillsNote",
  labels: { user: "user", project: "project" },
};

export const TEMPLATES_LOOK: SwitchesLook = {
  prefix: "templates",
  note: "templatesNote",
  labels: { user: "templatesUser", project: "templatesProject" },
};

export function renderSwitchRow(opts: {
  readonly label: string;
  readonly checked: boolean;
  readonly disabled?: boolean;
  readonly locked?: boolean;
  readonly lockReason?: string;
  readonly dataAttr: string;
  readonly dataValue: string;
  readonly onChange?: (on: boolean) => void;
}): HTMLElement {
  const isLocked = Boolean(opts.locked);
  const row = el("label", isLocked ? "pfp-switch-row pfp-switch-locked" : "pfp-switch-row");
  row.setAttribute(opts.dataAttr, opts.dataValue);
  if (isLocked) {
    row.setAttribute("data-policy-locked", "true");
  }

  const labelWrap = el("span", "pfp-switch-label-wrap");
  labelWrap.append(el("span", "pfp-switch-label", opts.label));
  if (isLocked) {
    const badge = el("span", "pfp-lock-badge", opts.lockReason || promptMessages.policyLocked);
    badge.setAttribute("data-lock-indicator", "");
    labelWrap.append(badge);
  }

  const input = el("input", "pfp-switch-input");
  input.type = "checkbox";
  input.checked = opts.checked;
  const disabled = Boolean(opts.disabled || isLocked || !opts.onChange);
  input.disabled = disabled;
  if (disabled) {
    input.setAttribute("aria-disabled", "true");
  }
  input.addEventListener("change", () => {
    if (isLocked) return;
    opts.onChange?.(Boolean(input.checked));
  });

  row.append(labelWrap, input);
  return row;
}

export function renderSwitchRows(opts: {
  readonly look: SwitchesLook;
  readonly values: TwoSwitches;
  readonly disabled?: boolean;
  readonly locked?: boolean;
  readonly lockedSwitches?: Partial<Record<keyof TwoSwitches, boolean>>;
  readonly lockReason?: string;
  readonly onTurn?: (name: keyof TwoSwitches, on: boolean) => void;
}): HTMLElement {
  const list = el("div", "pfp-row-list");
  // Project first, matching upstream switches-form.tsx
  for (const name of ["project", "user"] as const) {
    const rowLocked = Boolean(opts.locked || opts.lockedSwitches?.[name]);
    list.append(
      renderSwitchRow({
        label: promptMessages[opts.look.labels[name]],
        checked: opts.values[name],
        disabled: opts.disabled,
        locked: rowLocked,
        lockReason: opts.lockReason,
        dataAttr: `data-${opts.look.prefix}-switch`,
        dataValue: name,
        onChange: opts.onTurn && !rowLocked ? (on) => opts.onTurn!(name, on) : undefined,
      }),
    );
  }
  return list;
}

export function renderSwitchesMake(
  container: HTMLElement,
  opts: {
    readonly look: SwitchesLook;
    readonly start?: TwoSwitches;
    readonly onChange: (next: TwoSwitches) => void;
  },
): () => void {
  let state: TwoSwitches = opts.start ?? { user: true, project: true };
  const root = el("div", "pfp-form-section");
  root.setAttribute(`data-${opts.look.prefix}-make`, "");

  const paint = () => {
    const note = el("p", "pfp-row-note", promptMessages[opts.look.note]);
    const switches = renderSwitchRows({
      look: opts.look,
      values: state,
      onTurn: (name, on) => {
        state = { ...state, [name]: on };
        opts.onChange(state);
        paint();
      },
    });
    redraw(root, note, switches);
  };

  opts.onChange(state);
  paint();
  replaceAll(container, root);
  return () => {};
}

// ---------------------------------------------------------------------------
// AGENTS.md files form (`agents-files-form.tsx`)
// ---------------------------------------------------------------------------

const AGENTS_SWITCHES = ["serverGlobal", "machineGlobal", "workingFolder"] as const;
const DEFAULT_AGENTS_SWITCHES: AgentsFilesSwitches = {
  serverGlobal: true,
  machineGlobal: true,
  workingFolder: true,
};

export function renderAgentsFilesMake(
  container: HTMLElement,
  opts: { readonly start?: AgentsFilesSwitches; readonly onChange: (next: AgentsFilesSwitches) => void },
): () => void {
  let state: AgentsFilesSwitches = opts.start ?? { ...DEFAULT_AGENTS_SWITCHES };
  const root = el("div", "pfp-form-section");
  root.setAttribute("data-agents-files-make", "");

  const paint = () => {
    const note = el("p", "pfp-row-note", promptMessages.agentsFilesNote);
    const list = el("div", "pfp-row-list");
    for (const key of AGENTS_SWITCHES) {
      list.append(
        renderSwitchRow({
          label: promptMessages[key],
          checked: state[key],
          dataAttr: "data-agents-files-switch",
          dataValue: key,
          onChange: (on) => {
            state = { ...state, [key]: on };
            opts.onChange(state);
            paint();
          },
        }),
      );
    }
    redraw(root, note, list);
  };

  opts.onChange(state);
  paint();
  replaceAll(container, root);
  return () => {};
}

export function renderAgentsFilesSettings(
  container: HTMLElement,
  opts: {
    readonly switches?: AgentsFilesSwitches;
    readonly context?: PromptContextData;
    readonly heading?: "session" | "new";
    readonly readOnly?: boolean;
    readonly locked?: boolean;
    readonly lockedSwitches?: Partial<Record<keyof AgentsFilesSwitches, boolean>>;
    readonly lockReason?: string;
    readonly location?: PlaceLocation;
    readonly onSave?: (next: AgentsFilesSwitches) => void | Promise<void>;
  },
): () => void {
  const switches = savedSwitches(opts.switches ?? { ...DEFAULT_AGENTS_SWITCHES }, opts.onSave, () => paint());
  const heading = opts.heading ?? "session";
  const location = opts.location ?? { kind: "at", machine: "local", folder: "." };

  const root = el("div", "pfp-form-section");
  root.setAttribute("data-agents-files-settings", "");

  const makeLine = (line: PlaceLine | "failed" | "none") => {
    const map = {
      reading: promptMessages.agentsFilesReading,
      failed: promptMessages.agentsFilesFailed,
      other: promptMessages.agentsFilesOther,
      none: promptMessages.agentsFilesNone,
      denied: promptMessages.agentsFilesDenied,
      nowhere: promptMessages.agentsFilesNowhere,
    };
    const p = el("p", "pfp-row-note", map[line]);
    p.setAttribute("data-agents-files-state", line);
    return p;
  };

  const paint = () => {
    const { state, error: errorMsg } = switches;
    const note = el("p", "pfp-row-note", promptMessages.agentsFilesNote);
    note.setAttribute("data-agents-files-note", "");
    const list = el("div", "pfp-row-list");
    for (const key of AGENTS_SWITCHES) {
      const rowLocked = Boolean(opts.locked || opts.lockedSwitches?.[key] || opts.context?.lockedSwitches?.[key]);
      list.append(
        renderSwitchRow({
          label: promptMessages[key],
          checked: state[key],
          disabled: opts.readOnly,
          locked: rowLocked,
          lockReason: opts.lockReason || opts.context?.lockReason,
          dataAttr: "data-agents-files-switch",
          dataValue: key,
          onChange:
            opts.readOnly || rowLocked
              ? undefined
              : (on) => {
                  switches.turn({ ...switches.state, [key]: on });
                },
        }),
      );
    }

    const parts: Node[] = [note, list];
    if (errorMsg) {
      const err = el("p", "pfp-error", errorMsg);
      err.setAttribute("role", "alert");
      parts.push(err);
    }

    const placeHost = el("div", "pfp-place-list");
    renderPlaceList(placeHost, {
      location,
      renderLine: makeLine,
      renderAt: (_loc, target) => {
        if (!opts.context) {
          replaceAll(target, makeLine("reading"));
          return;
        }
        const paths = opts.context.agentsFiles.filter((f) => state[f.source]).map((f) => f.path);
        if (paths.length === 0) {
          replaceAll(target, makeLine("none"));
          return;
        }
        const hd = el(
          "p",
          "pfp-row-note",
          heading === "session" ? promptMessages.agentsFilesSession : promptMessages.agentsFilesNew,
        );
        hd.setAttribute("data-agents-files-heading", "");
        const rows = el("div", "pfp-row-list");
        const txt = el("pre", "pfp-text-row", paths.join("\n"));
        txt.setAttribute("data-agents-files-files", "");
        rows.append(txt);
        replaceAll(target, hd, rows);
      },
    });
    parts.push(placeHost);
    redraw(root, ...parts);
  };

  paint();
  replaceAll(container, root);
  return () => {};
}

// ---------------------------------------------------------------------------
// Skills form (`skills-form.tsx`)
// ---------------------------------------------------------------------------

export function renderSkillsMake(
  container: HTMLElement,
  opts: { readonly start?: TwoSwitches; readonly onChange: (next: TwoSwitches) => void },
): () => void {
  return renderSwitchesMake(container, { look: SKILLS_LOOK, start: opts.start, onChange: opts.onChange });
}

export function renderSkillsSettings(
  container: HTMLElement,
  opts: {
    readonly switches?: TwoSwitches;
    readonly context?: PromptContextData;
    readonly heading?: "session" | "new";
    readonly readOnly?: boolean;
    readonly locked?: boolean;
    readonly lockedSwitches?: Partial<Record<keyof TwoSwitches, boolean>>;
    readonly lockReason?: string;
    readonly location?: PlaceLocation;
    readonly onSave?: (next: TwoSwitches) => void | Promise<void>;
  },
): () => void {
  const turned = savedSwitches<TwoSwitches>(opts.switches ?? { user: true, project: true }, opts.onSave, () => paint());
  const heading = opts.heading ?? "session";
  const location = opts.location ?? { kind: "at", machine: "local", folder: "." };

  const root = el("div", "pfp-form-section");
  root.setAttribute("data-skills-settings", "");

  const makeLine = (line: PlaceLine | "failed" | "none") => {
    const map = {
      reading: promptMessages.skillsReading,
      failed: promptMessages.skillsFailed,
      other: promptMessages.skillsOther,
      none: promptMessages.skillsNone,
      denied: promptMessages.skillsDenied,
      nowhere: promptMessages.skillsNowhere,
    };
    const p = el("p", "pfp-row-note", map[line]);
    p.setAttribute("data-skills-state", line);
    return p;
  };

  const paint = () => {
    const { state, error: errorMsg } = turned;
    const note = el("p", "pfp-row-note", promptMessages.skillsNote);
    note.setAttribute("data-skills-note", "");
    const switches = renderSwitchRows({
      look: SKILLS_LOOK,
      values: state,
      disabled: opts.readOnly,
      locked: opts.locked,
      lockedSwitches: {
        user: opts.lockedSwitches?.user ?? opts.context?.lockedSwitches?.user,
        project: opts.lockedSwitches?.project ?? opts.context?.lockedSwitches?.project,
      },
      lockReason: opts.lockReason || opts.context?.lockReason,
      onTurn: opts.readOnly
        ? undefined
        : (name, on) => {
            turned.turn({ ...turned.state, [name]: on });
          },
    });
    const parts: Node[] = [note, switches];
    if (errorMsg) {
      const err = el("p", "pfp-error", errorMsg);
      err.setAttribute("role", "alert");
      parts.push(err);
    }

    const placeHost = el("div", "pfp-place-list");
    renderPlaceList(placeHost, {
      location,
      renderLine: makeLine,
      renderAt: (_loc, target) => {
        if (!opts.context) {
          replaceAll(target, makeLine("reading"));
          return;
        }
        const { offered: activeSkills, taken } = offered(opts.context.skills, state);
        const skipped = [
          ...(opts.context.skippedSkills ?? [])
            .filter((f) => state[f.source])
            .map((f) => ({ path: f.path, why: promptMessages.noDescription })),
          ...taken.map((f) => ({ path: f.path, why: promptMessages.nameTaken(f.by) })),
          ...(state.project ? opts.context.untrusted?.skills ?? [] : []).map((path) => ({ path, why: promptMessages.notTrusted })),
        ];
        const out: Node[] = [];
        if (activeSkills.length === 0) {
          out.push(makeLine("none"));
        } else {
          const hd = el("p", "pfp-row-note", heading === "session" ? promptMessages.skillsSession : promptMessages.skillsNew);
          hd.setAttribute("data-skills-heading", "");
          out.push(hd);
          const list = el("div", "pfp-row-list");
          for (const skill of activeSkills) {
            const row = el("div", "pfp-text-row", `${skill.name}\n${skill.description}\n${skill.path}`);
            row.setAttribute("data-skills-skill", skill.name);
            list.append(row);
          }
          out.push(list);
        }
        if (skipped.length > 0) {
          const hd = el("p", "pfp-row-note", promptMessages.skillsSkipped);
          hd.setAttribute("data-skills-skipped-heading", "");
          out.push(hd);
          const list = el("div", "pfp-row-list");
          for (const s of skipped) {
            const row = el("div", "pfp-text-row pfp-muted", `${s.path}\n${s.why}`);
            row.setAttribute("data-skills-skipped", s.path);
            list.append(row);
          }
          out.push(list);
        }
        replaceAll(target, ...out);
      },
    });
    parts.push(placeHost);
    redraw(root, ...parts);
  };

  paint();
  replaceAll(container, root);
  return () => {};
}

// ---------------------------------------------------------------------------
// Prompt templates form (`templates-form.tsx`)
// ---------------------------------------------------------------------------

export function renderTemplatesMake(
  container: HTMLElement,
  opts: { readonly start?: TwoSwitches; readonly onChange: (next: TwoSwitches) => void },
): () => void {
  return renderSwitchesMake(container, { look: TEMPLATES_LOOK, start: opts.start, onChange: opts.onChange });
}

export function renderTemplatesSettings(
  container: HTMLElement,
  opts: {
    readonly switches?: TwoSwitches;
    readonly context?: PromptContextData;
    readonly heading?: "session" | "new";
    readonly readOnly?: boolean;
    readonly locked?: boolean;
    readonly lockedSwitches?: Partial<Record<keyof TwoSwitches, boolean>>;
    readonly lockReason?: string;
    readonly location?: PlaceLocation;
    readonly onSave?: (next: TwoSwitches) => void | Promise<void>;
    readonly onFillTemplate?: (templatePath: string, args: string) => Promise<{ text: string }>;
  },
): () => void {
  const turned = savedSwitches<TwoSwitches>(opts.switches ?? { user: true, project: true }, opts.onSave, () => paint());
  let fillPreview = "";
  /** The preview asked last: an earlier one's answer is dropped. */
  let fillAsked = 0;
  const heading = opts.heading ?? "session";
  const location = opts.location ?? { kind: "at", machine: "local", folder: "." };

  const root = el("div", "pfp-form-section");
  root.setAttribute("data-templates-settings", "");

  const makeLine = (line: PlaceLine | "failed" | "none") => {
    const map = {
      reading: promptMessages.templatesReading,
      failed: promptMessages.templatesFailed,
      other: promptMessages.templatesOther,
      none: promptMessages.templatesNone,
      denied: promptMessages.templatesDenied,
      nowhere: promptMessages.templatesNowhere,
    };
    const p = el("p", "pfp-row-note", map[line]);
    p.setAttribute("data-templates-state", line);
    return p;
  };

  const paint = () => {
    const { state, error: errorMsg } = turned;
    const note = el("p", "pfp-row-note", promptMessages.templatesNote);
    note.setAttribute("data-templates-note", "");
    const switches = renderSwitchRows({
      look: TEMPLATES_LOOK,
      values: state,
      disabled: opts.readOnly,
      locked: opts.locked,
      lockedSwitches: {
        user: opts.lockedSwitches?.user ?? opts.context?.lockedSwitches?.user,
        project: opts.lockedSwitches?.project ?? opts.context?.lockedSwitches?.project,
      },
      lockReason: opts.lockReason || opts.context?.lockReason,
      onTurn: opts.readOnly
        ? undefined
        : (name, on) => {
            turned.turn({ ...turned.state, [name]: on });
          },
    });
    const parts: Node[] = [note, switches];
    if (errorMsg) {
      const err = el("p", "pfp-error", errorMsg);
      err.setAttribute("role", "alert");
      parts.push(err);
    }

    const placeHost = el("div", "pfp-place-list");
    renderPlaceList(placeHost, {
      location,
      renderLine: makeLine,
      renderAt: (_loc, target) => {
        if (!opts.context) {
          replaceAll(target, makeLine("reading"));
          return;
        }
        const { offered: activeTemplates, taken } = offered(opts.context.templates, state);
        const out: Node[] = [];
        if (activeTemplates.length === 0) {
          out.push(makeLine("none"));
        } else {
          const hd = el(
            "p",
            "pfp-row-note",
            heading === "session" ? promptMessages.templatesSession : promptMessages.templatesNew,
          );
          hd.setAttribute("data-templates-heading", "");
          out.push(hd);
          const list = el("div", "pfp-row-list");
          for (const tmpl of activeTemplates) {
            const hint = tmpl.argumentHint ? promptMessages.argumentHint(tmpl.argumentHint) : "";
            const lines = [tmpl.name, tmpl.description, hint, tmpl.path].filter(Boolean);
            const row = el("div", "pfp-template-row");
            row.setAttribute("data-templates-template", tmpl.name);
            row.append(el("pre", "pfp-text-row", lines.join("\n")));
            if (opts.onFillTemplate) {
              const fillBtn = btn(`Preview /${tmpl.name}`, "pfp-btn pfp-btn-ghost", () => {
                const asked = ++fillAsked;
                opts.onFillTemplate!(tmpl.path, "").then(
                  (res) => {
                    if (asked !== fillAsked) return;
                    fillPreview = res.text || "";
                    paint();
                  },
                  (err) => {
                    if (asked === fillAsked) turned.fail(err);
                  },
                );
              });
              fillBtn.setAttribute("data-template-preview", tmpl.name);
              row.append(fillBtn);
            }
            list.append(row);
          }
          out.push(list);
        }
        const skipped = [
          ...taken.map((f) => ({ path: f.path, why: promptMessages.nameTaken(f.by) })),
          ...(state.project ? opts.context.untrusted?.templates ?? [] : []).map((path) => ({ path, why: promptMessages.notTrusted })),
        ];
        if (skipped.length > 0) {
          const hd = el("p", "pfp-row-note", promptMessages.templatesSkipped);
          hd.setAttribute("data-templates-skipped-heading", "");
          out.push(hd);
          const list = el("div", "pfp-row-list");
          for (const s of skipped) {
            const row = el("div", "pfp-text-row pfp-muted", `${s.path}\n${s.why}`);
            row.setAttribute("data-templates-skipped", s.path);
            list.append(row);
          }
          out.push(list);
        }
        if (fillPreview) {
          const pre = el("pre", "pfp-pre", fillPreview);
          pre.setAttribute("data-template-preview-text", "");
          out.push(pre);
        }
        replaceAll(target, ...out);
      },
    });
    parts.push(placeHost);
    redraw(root, ...parts);
  };

  paint();
  replaceAll(container, root);
  return () => {};
}

// ---------------------------------------------------------------------------
// Instructions settings (`instructions-settings.tsx`) — 800ms autosave + blur/close flush
// ---------------------------------------------------------------------------

const INSTRUCTIONS_SAVE_AFTER_MS = 800;

export function renderInstructionsSettings(
  container: HTMLElement,
  opts: {
    readonly text: string;
    readonly readOnly?: boolean;
    readonly locked?: boolean;
    readonly lockReason?: string;
    readonly debounceMs?: number;
    readonly onSave?: (text: string) => void | Promise<void>;
  },
): () => void {
  const debounceMs = opts.debounceMs ?? INSTRUCTIONS_SAVE_AFTER_MS;
  const isLocked = Boolean(opts.locked);
  const isReadOnly = Boolean(opts.readOnly || isLocked);
  let stored = opts.text;
  let draft = opts.text;
  let editorOpen = opts.text === "" && !isReadOnly;
  let saving = false;
  let saved = false;
  let errorMsg = "";
  let timer: ReturnType<typeof setTimeout> | undefined;

  const root = el("div", "pfp-form-section");
  root.setAttribute("data-instructions-settings", "");
  if (isLocked) {
    root.setAttribute("data-policy-locked", "true");
  }

  const flushSave = () => {
    if (timer !== undefined) {
      clearTimeout(timer);
      timer = undefined;
    }
    // One save at a time: what is typed during one is saved after it.
    if (isReadOnly || saving || draft === stored) return;
    const next = draft;
    saving = true;
    errorMsg = "";
    syncStatus();
    const done = () => {
      saving = false;
      syncStatus();
      if (draft !== next && timer === undefined) flushSave();
    };
    Promise.resolve(opts.onSave?.(next)).then(
      () => {
        stored = next;
        saved = true;
        if (summary) summary.textContent = stored === "" ? promptMessages.empty : stored;
        done();
      },
      (err) => {
        errorMsg = errorTextOf(err);
        done();
      },
    );
  };

  const statusSpan = el("span", "pfp-saving");
  const errEl = el("p", "pfp-error");
  errEl.setAttribute("role", "alert");
  const retryBtn = btn(promptMessages.retry, "pfp-btn pfp-btn-secondary", () => {
    activeArea?.focus?.();
    flushSave();
  });
  retryBtn.setAttribute("data-instructions-retry", "");
  let activeArea: HTMLTextAreaElement | null = null;
  let summary: HTMLElement | null = null;

  const syncStatus = () => {
    statusSpan.setAttribute("data-instructions-saving", saving ? "saving" : saved ? "saved" : "");
    statusSpan.textContent = saving ? promptMessages.saving : saved && !errorMsg ? promptMessages.saved : "";
    errEl.textContent = errorMsg;
    errEl.hidden = !errorMsg;
    retryBtn.hidden = !errorMsg;
  };

  const paint = () => {
    const summaryBtn = btn(stored === "" ? promptMessages.empty : stored, "pfp-choice-row pfp-instructions-summary", () => {
      editorOpen = !editorOpen;
      if (!editorOpen) flushSave();
      paint();
    });
    summaryBtn.setAttribute("data-instructions-text", "");
    summary = summaryBtn;

    const nodes: Node[] = [];
    if (isLocked) {
      const lockBadge = el("span", "pfp-lock-badge", opts.lockReason || promptMessages.policyLocked);
      lockBadge.setAttribute("data-lock-indicator", "");
      const head = el("div", "pfp-row-bar");
      head.append(summaryBtn, lockBadge);
      nodes.push(head);
    } else {
      nodes.push(summaryBtn);
    }

    activeArea = null;
    if (editorOpen) {
      const sheet = el("div", "pfp-instructions-sheet");
      if (isReadOnly) {
        const ro = el("p", "pfp-instructions-readonly", stored === "" ? promptMessages.empty : stored);
        sheet.append(ro);
        if (isLocked) {
          const note = el("span", "pfp-lock-badge", opts.lockReason || promptMessages.policyLocked);
          note.setAttribute("data-lock-indicator", "");
          sheet.append(note);
        }
      } else {
        const label = el("label", "pfp-field-label", promptMessages.text);
        label.append(" ", statusSpan);
        const area = el("textarea", "pfp-textarea");
        activeArea = area;
        area.value = draft;
        area.setAttribute("rows", "8");
        area.setAttribute("data-instructions-editor", "");
        area.addEventListener("input", () => {
          draft = area.value;
          saved = false;
          if (timer !== undefined) {
            clearTimeout(timer);
            timer = undefined;
          }
          // Cancel pending autosave when user reverts draft back to stored value.
          if (draft !== stored) {
            timer = setTimeout(flushSave, debounceMs);
          }
        });
        area.addEventListener("blur", flushSave);
        syncStatus();
        sheet.append(label, area, errEl, retryBtn);
      }
      nodes.push(sheet);
    }
    replaceAll(root, ...nodes);
  };

  paint();
  replaceAll(container, root);

  return () => {
    flushSave();
    if (timer !== undefined) clearTimeout(timer);
  };
}

// ---------------------------------------------------------------------------
// Skill `@` mention & Template `/` completion helpers
// ---------------------------------------------------------------------------

export function completeSkillMentions(
  query: string,
  context: PromptContextData | null | undefined,
  switches: TwoSwitches = { user: true, project: true },
): readonly MentionItem<SkillSubject>[] {
  if (!context) return [];
  return matchingSkills(context.skills, switches, query);
}

export function extractSlashTemplateTrigger(text: string, cursor: number): { readonly query: string; readonly start: number; readonly end: number } | null {
  const clamped = Math.max(0, Math.min(cursor, text.length));
  const before = text.slice(0, clamped);
  if (!before.startsWith("/")) return null;
  if (before.includes(" ") || before.includes("\n")) return null;
  return { query: before.slice(1), start: 0, end: clamped };
}

export function completeSlashTemplates(
  query: string,
  context: PromptContextData | null | undefined,
  switches: TwoSwitches = { user: true, project: true },
): readonly TemplateCompletionItem[] {
  if (!context) return [];
  return matchingTemplates(context.templates, switches, query);
}
