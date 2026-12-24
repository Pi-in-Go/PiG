// Port of apps/p4/plugins/chrome/language.tsx
// LanguagePicker supporting system | en | de + extra installed catalog locales,
// preserving unavailable saved tags, wired to GET/PUT /api/preferences and GET /api/i18n/de.

import { type LocaleChoice, type Translator, el, makeTranslator } from "./types.ts";

export interface PreferencesDoc {
  version?: number;
  theme?: "system" | "light" | "dark";
  density?: "comfortable" | "compact";
  locale?: string;
  updatedAt?: string;
}

export interface LanguageShellLike {
  getLocale?: () => string;
  setLocale?: (locale: LocaleChoice) => Promise<unknown>;
  apiFetch?: <T = unknown>(path: string, opts?: RequestInit) => Promise<T>;
}

export interface LanguagePickerOptions {
  shell?: LanguageShellLike;
  locales?: string[];
  initial?: string;
  namespace?: string;
  t?: Translator;
  onChange?: (locale: string, deCatalog?: Record<string, string>) => void;
}

export interface LanguagePickerHandle {
  element: HTMLElement;
  setValue(locale: string): void;
  getValue(): string;
  loadPreference(): Promise<string>;
}

const SUPPORTED_LOCALES = ["en", "de", "ja", "zh-Hans", "zh-Hant", "ko", "es", "fr"] as const;
const SERVER_LOCALES = new Set<string>(["system", ...SUPPORTED_LOCALES]);
const PREFERENCES_VERSION = 1;

const FALLBACK_LABELS: Record<string, string> = {
  en: "English",
  de: "Deutsch",
  ja: "日本語",
  "zh-Hans": "简体中文",
  "zh-Hant": "繁體中文",
  ko: "한국어",
  es: "Español",
  fr: "Français",
};

function displayLabelFor(locale: string): string {
  try {
    if (typeof Intl !== "undefined" && typeof Intl.DisplayNames === "function") {
      return new Intl.DisplayNames([locale], { type: "language" }).of(locale) ?? FALLBACK_LABELS[locale] ?? locale;
    }
  } catch {
    // Tags with extensions or unsupported locales fall back to the tag itself.
  }
  return FALLBACK_LABELS[locale] ?? locale;
}

function canonicalLocale(tag: string): string {
  try {
    if (typeof Intl !== "undefined" && typeof Intl.getCanonicalLocales === "function") {
      return Intl.getCanonicalLocales(tag)[0] ?? tag;
    }
  } catch {
    // Keep raw saved tag when Intl rejects it.
  }
  return tag;
}

function applyHtmlLang(locale: string) {
  if (typeof document !== "undefined" && document.documentElement) {
    document.documentElement.setAttribute("lang", locale === "system" ? "en" : locale);
  }
}

export function createLanguagePicker(opts: LanguagePickerOptions = {}): LanguagePickerHandle {
  const t = opts.t ?? makeTranslator("en");
  const namespace = opts.namespace ?? "p4.chrome";
  const offered = Array.from(new Set([...SUPPORTED_LOCALES, ...(opts.locales ?? [])])).filter(Boolean);
  const items: Array<{ value: string; label: string }> = [
    { value: "system", label: t("browserLanguage") },
    ...offered.map((code) => ({ value: code, label: displayLabelFor(code) })),
  ];

  let selected = opts.initial ?? opts.shell?.getLocale?.() ?? "system";
  if (!selected) selected = "system";

  function ensureOptionFor(tag: string): string {
    if (!tag || tag === "system") return "system";
    if (tag.toLowerCase() === "zh") return "zh-Hans";
    const canon = canonicalLocale(tag);
    if (canon === "zh") return "zh-Hans";
    if (items.some((item) => item.value === canon)) return canon;
    if (!items.some((item) => item.value === tag)) {
      const label = `${tag} (not available)`;
      items.push({ value: tag, label });
      select.appendChild(
        el("option", {
          text: label,
          attrs: { value: tag, "data-preference-option": tag },
        })
      );
    }
    return tag;
  }

  const wrap = el("label", { className: "pg-cs-field" });
  wrap.appendChild(el("span", { text: t("language") }));

  const select = el("select", {
    className: "pg-cs-select",
    attrs: {
      "aria-label": t("language"),
      "data-preference-choice": "language",
    },
  });
  for (const item of items) {
    const opt = el("option", {
      text: item.label,
      attrs: { value: item.value, "data-preference-option": item.value },
    });
    select.appendChild(opt);
  }
  selected = ensureOptionFor(selected);
  select.value = selected;
  for (const child of Array.from(select.children)) {
    if (child.getAttribute("value") === selected) child.setAttribute("selected", "selected");
  }

  const errLine = el("span", { className: "pg-cs-error-line pg-cs-hidden", attrs: { role: "alert" } });

  async function fetchLocaleCatalog(locale: string): Promise<Record<string, string> | undefined> {
    if (!opts.shell?.apiFetch || !SERVER_LOCALES.has(locale) || locale === "system" || locale === "en") return undefined;
    try {
      const res = await opts.shell.apiFetch<{ messages?: Record<string, string> }>(
        `/api/i18n/${encodeURIComponent(locale)}?namespace=${encodeURIComponent(namespace)}`
      );
      return res && typeof res === "object" && res.messages ? res.messages : undefined;
    } catch {
      // Offline or unauthenticated fallback uses embedded labels.
      return undefined;
    }
  }

  async function loadPreference(): Promise<string> {
    if (!opts.shell?.apiFetch) return selected;
    try {
      const doc = await opts.shell.apiFetch<PreferencesDoc>("/api/preferences");
      if (doc && typeof doc.locale === "string" && doc.locale.trim()) {
        const next = ensureOptionFor(doc.locale.trim());
        selected = next;
        select.value = next;
        applyHtmlLang(next);
        const catalog = await fetchLocaleCatalog(next);
        opts.onChange?.(next, catalog);
      }
    } catch {
      // Unauthenticated or offline keeps initial locale selection.
    }
    return selected;
  }

  select.addEventListener("change", async () => {
    const prev = selected;
    const next = select.value || "system";
    errLine.classList.add("pg-cs-hidden");
    errLine.textContent = "";
    select.disabled = true;
    try {
      // Persist to /api/preferences matching internal/server/prompt_sources_preferences.go.
      if (SERVER_LOCALES.has(next) && opts.shell?.apiFetch) {
        await opts.shell.apiFetch<PreferencesDoc>("/api/preferences", {
          method: "PUT",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ version: PREFERENCES_VERSION, locale: next }),
        });
      }
      if (SERVER_LOCALES.has(next) && opts.shell?.setLocale) {
        await opts.shell.setLocale(next as LocaleChoice);
      }
      selected = next;
      applyHtmlLang(next);
      const catalog = await fetchLocaleCatalog(next);
      opts.onChange?.(next, catalog);
    } catch (err) {
      // Roll back selection on persistence failure.
      selected = prev;
      select.value = prev;
      applyHtmlLang(prev);
      errLine.textContent = err instanceof Error ? err.message : "Failed to change language";
      errLine.classList.remove("pg-cs-hidden");
    } finally {
      select.disabled = false;
    }
  });

  wrap.appendChild(select);
  wrap.appendChild(errLine);

  return {
    element: wrap,
    setValue(next: string) {
      selected = ensureOptionFor(next || "system");
      select.value = selected;
    },
    getValue: () => selected,
    loadPreference,
  };
}
