// Faithful pure-DOM port of upstream v1.10.0 apps/p4/plugins/preferences/web.tsx.
// Serves a deduplicated registry of personal preference editors keyed by preference name,
// plus a live editor backed by verified endpoints:
// - GET /api/preferences/views
// - GET/PUT /api/preferences

import type { AuthProvidersApi } from "./api_client.ts";
import { preferencesMessages } from "./messages.ts";
import {
  btn,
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

export function renderPreferencesPanel(
  container: HTMLElement,
  api: AuthProvidersApi,
  registry?: PreferenceViewsRegistry,
): () => void {
  let doc: PreferencesDoc | null = null;
  let views: readonly PreferenceViewMeta[] = [];
  let loading = true;
  let saving = false;
  let authDenied = false;
  let errorMsg = "";
  let savedMsg = "";
  let disposed = false;

  const load = async () => {
    loading = true;
    errorMsg = "";
    savedMsg = "";
    paint();
    try {
      const [loadedDoc, loadedViews] = await Promise.all([api.getPreferences(), api.getPreferencesViews()]);
      if (disposed) return;
      doc = loadedDoc;
      views = Array.isArray(loadedViews?.views) ? loadedViews.views : [];
      authDenied = false;
    } catch (err) {
      if (disposed) return;
      doc = null;
      views = [];
      authDenied = isAuthRefusal(err);
      errorMsg = errorTextOf(err, preferencesMessages.saveFailed);
    } finally {
      loading = false;
      paint();
    }
  };

  const applyPatch = async (patch: Partial<PreferencesDoc>) => {
    if (!doc) return;
    saving = true;
    errorMsg = "";
    savedMsg = "";
    paint();
    try {
      const next = await api.updatePreferences({ version: doc.version, ...patch });
      if (disposed) return;
      doc = next;
      savedMsg = preferencesMessages.saved;
    } catch (err) {
      if (disposed) return;
      if (isAuthRefusal(err)) {
        doc = null;
        views = [];
        authDenied = true;
      }
      errorMsg = isAuthRefusal(err) ? errorTextOf(err, preferencesMessages.saveFailed) : preferencesMessages.saveFailed;
    } finally {
      saving = false;
      paint();
    }
  };

  const paintSelectRow = (
    parent: HTMLElement,
    label: string,
    attr: string,
    options: readonly string[],
    current: string,
    onChange: (val: string) => void,
  ) => {
    const row = el("label", "gap-pref-row");
    row.appendChild(el("span", "gap-row-label", label));
    const select = el("select", "gap-select");
    select.setAttribute("aria-label", label);
    select.setAttribute(attr, "");
    select.disabled = saving;
    for (const opt of options) {
      const o = document.createElement("option");
      o.value = opt;
      o.textContent = opt;
      o.selected = opt === current;
      select.appendChild(o);
    }
    select.addEventListener("change", () => onChange(select.value));
    row.appendChild(select);
    parent.appendChild(row);
  };

  const paint = () => {
    if (disposed) return;
    const root = el("div", "gap-section");
    root.setAttribute("data-preferences-panel", "");

    const head = el("div", "gap-head");
    head.appendChild(el("h3", "gap-title", preferencesMessages.title));
    const refreshBtn = btn("Refresh", "gap-btn gap-btn-quiet", () => void load());
    refreshBtn.disabled = loading || saving;
    head.appendChild(refreshBtn);
    root.appendChild(head);

    if (loading) {
      root.appendChild(el("p", "gap-muted", preferencesMessages.loading));
      replaceAll(container, root);
      return;
    }

    if (authDenied) {
      const denied = el("p", "gap-error", errorMsg);
      denied.setAttribute("data-preferences-denied", "");
      root.appendChild(denied);
      replaceAll(container, root);
      return;
    }

    if (!doc) {
      root.appendChild(el("p", "gap-error", errorMsg || preferencesMessages.saveFailed));
      replaceAll(container, root);
      return;
    }

    const card = el("div", "gap-card");
    const themeOptions = views.find((v) => v.name === "theme")?.options ?? ["system", "light", "dark"];
    const densityOptions = views.find((v) => v.name === "density")?.options ?? ["comfortable", "compact"];
    const localeOptions = views.find((v) => v.name === "locale")?.options ?? ["en", "de", "system"];

    paintSelectRow(card, preferencesMessages.theme, "data-pref-theme", themeOptions, doc.theme, (theme) => {
      void applyPatch({ theme: theme as PreferencesDoc["theme"] });
    });
    paintSelectRow(card, preferencesMessages.density, "data-pref-density", densityOptions, doc.density, (density) => {
      void applyPatch({ density: density as PreferencesDoc["density"] });
    });
    paintSelectRow(card, preferencesMessages.locale, "data-pref-locale", localeOptions, doc.locale, (locale) => {
      void applyPatch({ locale: locale as PreferencesDoc["locale"] });
    });

    // Notifications toggles
    const notifTitle = el("h4", "gap-subtitle", preferencesMessages.notifications);
    card.appendChild(notifTitle);
    const notifKeys: Array<[keyof NotificationPrefs, string]> = [
      ["desktop", preferencesMessages.desktop],
      ["sound", preferencesMessages.sound],
      ["onComplete", preferencesMessages.onComplete],
      ["onApproval", preferencesMessages.onApproval],
      ["onError", preferencesMessages.onError],
    ];
    for (const [key, label] of notifKeys) {
      const row = el("label", "gap-check-label");
      const cb = document.createElement("input");
      cb.type = "checkbox";
      cb.checked = Boolean(doc.notifications?.[key]);
      cb.disabled = saving;
      cb.setAttribute(`data-pref-notif-${key}`, "");
      cb.addEventListener("change", () => {
        if (!doc) return;
        void applyPatch({
          notifications: {
            ...doc.notifications,
            [key]: cb.checked,
          },
        });
      });
      row.append(cb, el("span", "gap-row-label", label));
      card.appendChild(row);
    }

    // Custom registered preference views
    const custom = registry?.compose() ?? [];
    for (const entry of custom) {
      if (entry.render) {
        const slot = el("div", "gap-pref-custom");
        slot.setAttribute("data-pref-view", entry.viewId);
        entry.render(slot, doc, (patch) => void applyPatch(patch));
        card.appendChild(slot);
      }
    }

    root.appendChild(card);

    if (errorMsg) {
      const errEl = el("p", "gap-error", errorMsg);
      errEl.setAttribute("data-preferences-error", "");
      root.appendChild(errEl);
    }
    if (savedMsg) {
      const okEl = el("p", "gap-ok", savedMsg);
      okEl.setAttribute("data-preferences-saved", "");
      root.appendChild(okEl);
    }

    replaceAll(container, root);
  };

  void load();
  return () => {
    disposed = true;
  };
}
