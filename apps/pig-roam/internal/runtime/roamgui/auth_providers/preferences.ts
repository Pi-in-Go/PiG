// Faithful pure-DOM port of upstream v1.10.0 apps/p4/plugins/preferences/web.tsx.
// Serves a deduplicated registry of personal preference editors keyed by preference name,
// plus a live editor backed by verified endpoints:
// - GET /api/preferences/views
// - GET/PUT /api/preferences

import type { AuthProvidersApi } from "./api_client.ts";
import { preferencesMessages } from "./messages.ts";
import { actionRow, errorLine, pickRow, rowHeading, rowList, rowNote, toggleRow } from "./setup_rows.ts";
import {
  el,
  errorTextOf,
  isAuthRefusal,
  replaceAll,
  type NotificationPrefs,
  type PreferencesDoc,
  type PreferenceViewMeta,
} from "./types.ts";

export interface PreferenceViewContribution {
  readonly preference: { readonly name: string; readonly version: number };
  readonly viewId: string;
  readonly label?: string;
  readonly render?: (container: HTMLElement, doc: PreferencesDoc, onPatch: (patch: Partial<PreferencesDoc>) => void) => void;
}

export interface PreferenceViewsRegistry {
  register(entry: PreferenceViewContribution): () => void;
  compose(): readonly PreferenceViewContribution[];
}

/** Deduplicated registry keyed by `preference.name` (matching upstream `collectedByKey`). */
export function createPreferenceViewsRegistry(): PreferenceViewsRegistry {
  const byName = new Map<string, PreferenceViewContribution>();
  return {
    register(entry) {
      const key = entry.preference.name;
      if (!byName.has(key)) {
        byName.set(key, entry);
      }
      return () => {
        if (byName.get(key) === entry) byName.delete(key);
      };
    },
    compose() {
      return Array.from(byName.values());
    },
  };
}

/** Draws the view named `id` in `host`; `undefined` where the page has none. */
export type MountView = (id: string, host: HTMLElement) => (() => void) | undefined;

export function renderPreferencesPanel(
  container: HTMLElement,
  api: AuthProvidersApi,
  registry?: PreferenceViewsRegistry,
  mountView: MountView = () => undefined,
): () => void {
  const t = preferencesMessages;
  let doc: PreferencesDoc;
  let disposed = false;
  const disposers: Array<() => void> = [];
  const root = el("div", "gap-section gap-page");
  root.setAttribute("data-preferences-panel", "");
  replaceAll(container, root);

  const say = (cls: string, attr: string, text: string) => {
    const line = el("p", cls, text);
    line.setAttribute(attr, "");
    line.setAttribute("role", attr === "data-preferences-saved" ? "status" : "alert");
    return line;
  };

  // The rows stay as they are while a choice is saved: each shows what is stored once the answer is here.
  const syncs: Array<() => void> = [];
  const status = el("div");
  let writes = 0;
  const save = async (patch: Partial<PreferencesDoc>) => {
    const write = ++writes;
    replaceAll(status);
    try {
      const next = await api.updatePreferences({ version: doc.version, ...patch });
      if (disposed || write !== writes) return;
      doc = next;
      replaceAll(status, say("gap-visually-hidden", "data-preferences-saved", t.saved));
    } catch (err) {
      if (disposed) return;
      if (isAuthRefusal(err)) return deny(err);
      replaceAll(status, say("gap-error", "data-preferences-error", t.saveFailed));
    }
    for (const sync of syncs) sync();
  };

  const deny = (err: unknown) => {
    while (disposers.length) disposers.pop()?.();
    replaceAll(root, say("gap-error", "data-preferences-denied", errorTextOf(err, t.saveFailed)));
  };

  const pick = (label: string, attr: string, options: readonly string[], key: "theme" | "density" | "locale") => {
    const row = pickRow({
      label,
      value: doc[key],
      options: options.map((value) => ({ value, label: t.options[value] ?? value })),
      attrs: { [attr]: "" },
      onPick: (value) => void save({ [key]: value }),
    });
    const select = row.querySelector("select")!;
    syncs.push(() => {
      select.value = doc[key];
    });
    return row;
  };

  const toggle = (key: keyof NotificationPrefs, label: string) => {
    const row = toggleRow({
      label,
      checked: Boolean(doc.notifications?.[key]),
      look: "switch",
      attrs: { [`data-pref-notif-${key}`]: "" },
      onChange: (checked) => void save({ notifications: { ...doc.notifications, [key]: checked } }),
    });
    const box = row.querySelector("input")!;
    syncs.push(() => {
      box.checked = Boolean(doc.notifications?.[key]);
    });
    return row;
  };

  /** A preference another part of the page keeps: its control at the end of its row, or no row without it. */
  const part = (id: string, label: string, description?: string) => {
    const host = el("span", "gap-line-end");
    const dispose = mountView(id, host);
    if (!dispose) return null;
    disposers.push(dispose);
    const row = el("div", "gap-line");
    row.setAttribute("data-pref-view", id);
    const words = el("span", "gap-line-label");
    words.append(el("span", "", label));
    if (description) words.append(el("span", "gap-line-description", description));
    row.append(words, host);
    return row;
  };

  const group = (heading: string, ...rows: Array<HTMLElement | null>) =>
    rows.some(Boolean) ? [rowHeading(heading), rowList(...rows)] : [];

  const show = (views: readonly PreferenceViewMeta[]) => {
    const options = (name: string, otherwise: readonly string[]) => views.find((v) => v.name === name)?.options ?? otherwise;
    const custom = (registry?.compose() ?? []).filter((entry) => entry.render).map((entry) => {
      const slot = el("div", "gap-pref-custom");
      slot.setAttribute("data-pref-view", entry.viewId);
      const draw = () => {
        replaceAll(slot);
        entry.render!(slot, doc, (patch) => void save(patch));
      };
      draw();
      syncs.push(draw);
      return slot;
    });
    replaceAll(
      root,
      ...group(
        t.appearance,
        pick(t.theme, "data-pref-theme", options("theme", ["system", "light", "dark"]), "theme"),
        pick(t.density, "data-pref-density", options("density", ["comfortable", "compact"]), "density"),
        part("gui-chrome-shell.text-size", t.textSize),
      ),
      ...group(t.languageAndRegion, pick(t.locale, "data-pref-locale", options("locale", ["system", "en", "de"]), "locale")),
      ...group(t.transcript, part("gui-transcript-detail-picker", t.detail, t.detailHint)),
      ...group(
        t.notifications,
        toggle("desktop", t.desktop),
        toggle("sound", t.sound),
        toggle("onComplete", t.onComplete),
        toggle("onApproval", t.onApproval),
        toggle("onError", t.onError),
      ),
      ...custom,
      status,
    );
  };

  const load = async () => {
    replaceAll(root, rowNote(t.loading));
    try {
      const [loadedDoc, loadedViews] = await Promise.all([api.getPreferences(), api.getPreferencesViews()]);
      if (disposed) return;
      doc = loadedDoc;
      show(Array.isArray(loadedViews?.views) ? loadedViews.views : []);
    } catch (err) {
      if (disposed) return;
      if (isAuthRefusal(err)) return deny(err);
      replaceAll(root, errorLine(errorTextOf(err, t.saveFailed)), actionRow({ label: t.again, onChoose: () => void load() }));
    }
  };

  void load();
  return () => {
    disposed = true;
    while (disposers.length) disposers.pop()?.();
  };
}
