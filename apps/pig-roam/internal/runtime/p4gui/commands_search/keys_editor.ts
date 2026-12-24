// Keybinding / Shortcuts Editor panel.
// Displays default + custom bindings, supports rebind key capture UI,
// live conflict detection across actions, persists in browser storage with GET /api/prefs auth check,
// reset single/all to defaults, and fail-closed 401/403 handling.

import type { CommandsSearchApi } from "./api_client.ts";
import {
  comboFromKeyboardEvent,
  DEFAULT_KEYBINDINGS,
  detectConflicts,
  keyCapTokens,
  resolveKeybindings,
  type KeybindingActionDef,
  type KeybindingStore,
} from "./keybindings.ts";
import { messages } from "./messages.ts";
import { btn, el, errorTextOf, isAuthRefusal, replaceAll, type ShellLike } from "./types.ts";

export interface KeysEditorOptions {
  api: CommandsSearchApi;
  shell: ShellLike;
  store: KeybindingStore;
  defs?: readonly KeybindingActionDef[];
}

function renderKeyCaps(combo: string): HTMLElement {
  const wrap = el("span", "gcs-keycaps");
  for (const tok of keyCapTokens(combo)) {
    wrap.appendChild(el("kbd", "gcs-kbd", tok));
  }
  return wrap;
}

export function renderKeysEditor(container: HTMLElement, opts: KeysEditorOptions): () => void {
  const { api, store, defs = DEFAULT_KEYBINDINGS } = opts;
  const root = el("div", "gcs-keys");
  root.setAttribute("role", "region");
  root.setAttribute("aria-label", messages.keysTitle);

  const head = el("div", "gcs-head");
  head.appendChild(el("h3", "gcs-title", messages.keysTitle));
  const headActions = el("div", "gcs-actions");
  const saveBtn = btn(messages.keysSave, "gcs-btn gcs-btn-primary", () => {
    void persistOverrides();
  });
  saveBtn.setAttribute("data-gcs-action", "save-keys");
  const resetAllBtn = btn(messages.keysResetAll, "gcs-btn gcs-btn-ghost", () => {
    if (denied || saving) return;
    draft = {};
    dirty = true;
    recordingId = null;
    notice = "";
    noticeKind = "info";
    paint();
  });
  resetAllBtn.setAttribute("data-gcs-action", "reset-all-keys");
  headActions.append(saveBtn, resetAllBtn);
  head.appendChild(headActions);

  const filterInput = el("input", "gcs-input");
  filterInput.type = "text";
  filterInput.placeholder = messages.keysFilterPlaceholder;
  filterInput.setAttribute("aria-label", messages.keysFilterPlaceholder);

  const statusSlot = el("div", "gcs-status-slot");
  const conflictSlot = el("div", "gcs-conflict-slot");
  const listWrap = el("div", "gcs-keys-list");
  const footer = el("p", "gcs-muted", messages.keysConfigHint);

  root.append(head, filterInput, statusSlot, conflictSlot, listWrap, footer);
  replaceAll(container, root);

  let disposed = false;
  let denied = store.isDenied();
  let loading = true;
  let saving = false;
  let recordingId: string | null = null;
  // The user changed a shortcut here: a load that ends later must not undo it.
  let dirty = false;
  let draft: Record<string, string> = store.getOverrides();
  let notice = "";
  let noticeKind: "info" | "error" | "ok" = "info";

  const focusIn = (attr: string, id: string) => {
    (listWrap.querySelector(`[${attr}="${id}"]`) as HTMLElement | null)?.focus?.();
  };

  const clearOnAuthRefusal = (err: unknown) => {
    denied = true;
    draft = {};
    recordingId = null;
    notice = errorTextOf(err, messages.keysDeniedBanner);
    noticeKind = "error";
    store.clearDenied();
  };

  const persistOverrides = async () => {
    if (denied || saving) return;
    saving = true;
    saveBtn.textContent = messages.keysSaving;
    paintControls();
    try {
      await store.save(api, draft);
      if (disposed) return;
      draft = store.getOverrides();
      notice = messages.keysSaved;
      noticeKind = "ok";
    } catch (err) {
      if (disposed) return;
      if (isAuthRefusal(err)) {
        clearOnAuthRefusal(err);
      } else {
        notice = errorTextOf(err, "Failed to save shortcuts.");
        noticeKind = "error";
      }
    } finally {
      saving = false;
      saveBtn.textContent = messages.keysSave;
      if (!disposed) paint();
    }
  };

  const paintControls = () => {
    const locked = denied || saving;
    saveBtn.disabled = locked;
    resetAllBtn.disabled = locked;
    filterInput.disabled = denied;
  };

  const paint = () => {
    paintControls();

    if (notice) {
      const box = el(
        "div",
        noticeKind === "error" ? "gcs-alert" : noticeKind === "ok" ? "gcs-ok" : "gcs-muted",
        notice,
      );
      if (noticeKind === "error") box.setAttribute("role", "alert");
      replaceAll(statusSlot, box);
    } else {
      replaceAll(statusSlot);
    }

    if (denied) {
      replaceAll(conflictSlot);
      replaceAll(listWrap, el("p", "gcs-muted", messages.keysDeniedBanner));
      return;
    }

    const resolved = resolveKeybindings(defs, draft);
    const conflicts = detectConflicts(resolved);
    if (conflicts.length > 0) {
      const banner = el("div", "gcs-alert gcs-conflict-banner", messages.keysConflictBanner(conflicts.length));
      banner.setAttribute("role", "alert");
      banner.setAttribute("data-gcs-conflict-count", String(conflicts.length));
      replaceAll(conflictSlot, banner);
    } else {
      replaceAll(conflictSlot);
    }

    const q = filterInput.value.trim().toLowerCase();
    const filtered = q
      ? resolved.filter(
          (r) =>
            r.label.toLowerCase().includes(q) ||
            r.group.toLowerCase().includes(q) ||
            r.key.toLowerCase().includes(q) ||
            r.id.toLowerCase().includes(q),
        )
      : resolved;

    if (filtered.length === 0) {
      replaceAll(listWrap, el("p", "gcs-muted", loading ? "Loading…" : messages.keysEmpty));
      return;
    }

    const nodes: HTMLElement[] = [];
    let lastGroup = "";
    for (const row of filtered) {
      if (row.group !== lastGroup) {
        lastGroup = row.group;
        nodes.push(el("div", "gcs-group-header", row.group));
      }

      const item = el("div", row.conflictsWith.length > 0 ? "gcs-key-row gcs-key-row-conflict" : "gcs-key-row");
      item.setAttribute("data-gcs-key-action", row.id);

      const info = el("div", "gcs-key-info");
      const titleLine = el("div", "gcs-key-title-line");
      titleLine.appendChild(el("span", "gcs-key-label", row.label));
      const sourceBadge = el(
        "span",
        row.source === "custom" ? "gcs-badge gcs-badge-custom" : "gcs-badge",
        row.source === "custom" ? messages.keysSourceCustom : messages.keysSourceDefault,
      );
      titleLine.appendChild(sourceBadge);
      info.appendChild(titleLine);

      if (row.conflictsWith.length > 0) {
        const cw = el("span", "gcs-conflict-text", messages.keysConflictLabel(row.conflictsWith));
        cw.setAttribute("data-gcs-conflict-for", row.id);
        info.appendChild(cw);
      }

      const right = el("div", "gcs-key-controls");
      const isRecording = recordingId === row.id;
      if (isRecording) {
        const capture = el("button", "gcs-btn gcs-capture", messages.keysRecording);
        capture.type = "button";
        capture.setAttribute("data-gcs-recording", row.id);
        capture.addEventListener("keydown", (ev) => {
          const kev = ev as KeyboardEvent;
          kev.preventDefault();
          kev.stopPropagation();
          if (kev.key === "Escape") {
            recordingId = null;
            notice = "";
            paint();
            focusIn("data-gcs-rebind", row.id);
            return;
          }
          // A combination starts with its modifiers, each a keydown of its own.
          if (["Control", "Shift", "Alt", "AltGraph", "Meta", "OS"].includes(kev.key)) return;
          const combo = comboFromKeyboardEvent(kev);
          if (!combo) {
            notice = messages.keysInvalidCombo;
            noticeKind = "error";
            paint();
            focusIn("data-gcs-recording", row.id);
            return;
          }
          dirty = true;
          if (combo === row.defaultKey) {
            delete draft[row.id];
          } else {
            draft[row.id] = combo;
          }
          recordingId = null;
          notice = "";
          paint();
          focusIn("data-gcs-rebind", row.id);
        });
        const cancelBtn = btn(messages.keysCancel, "gcs-btn gcs-btn-ghost", () => {
          recordingId = null;
          notice = "";
          paint();
          focusIn("data-gcs-rebind", row.id);
        });
        right.append(capture, cancelBtn);
      } else {
        right.appendChild(renderKeyCaps(row.key));
        const rebindBtn = btn(messages.keysRebind, "gcs-btn gcs-btn-ghost", () => {
          if (denied || saving) return;
          recordingId = row.id;
          notice = "";
          paint();
          focusIn("data-gcs-recording", row.id);
        });
        rebindBtn.disabled = denied || saving;
        rebindBtn.setAttribute("data-gcs-rebind", row.id);
        right.appendChild(rebindBtn);

        if (row.source === "custom") {
          const resetBtn = btn(messages.keysResetOne, "gcs-btn gcs-btn-ghost", () => {
            if (denied || saving) return;
            delete draft[row.id];
            dirty = true;
            notice = "";
            paint();
            focusIn("data-gcs-rebind", row.id);
          });
          resetBtn.disabled = denied || saving;
          resetBtn.setAttribute("data-gcs-reset", row.id);
          right.appendChild(resetBtn);
        }
      }

      item.append(info, right);
      nodes.push(item);
    }

    replaceAll(listWrap, ...nodes);
  };

  const onFilter = () => paint();
  filterInput.addEventListener("input", onFilter);

  const unsubStore = store.subscribe(() => {
    if (disposed) return;
    if (store.isDenied()) {
      denied = true;
      draft = {};
      recordingId = null;
    }
    paint();
  });

  paint();

  void store
    .load(api)
    .then(() => {
      if (disposed) return;
      loading = false;
      denied = false;
      if (!dirty) draft = store.getOverrides();
      notice = "";
      paint();
      if (recordingId) focusIn("data-gcs-recording", recordingId);
    })
    .catch((err) => {
      if (disposed) return;
      loading = false;
      if (isAuthRefusal(err)) {
        clearOnAuthRefusal(err);
      } else {
        notice = errorTextOf(err, "Unable to load shortcuts from PiG Roam server.");
        noticeKind = "error";
      }
      paint();
    });

  return () => {
    disposed = true;
    filterInput.removeEventListener("input", onFilter);
    unsubStore();
  };
}
