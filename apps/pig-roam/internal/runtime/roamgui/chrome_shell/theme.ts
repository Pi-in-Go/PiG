// Port of apps/p4/plugins/chrome/theme.tsx
// AppearanceHold + ThemePicker supporting system | light | dark.

import {
  type ThemeChoice,
  type Translator,
  THEME_KEY,
  el,
  makeTranslator,
  safeStorageGet,
  safeStorageSet,
} from "./types.ts";

export interface ThemeShellLike {
  getState?: () => { theme?: string };
  setState?: (patch: { theme: ThemeChoice | "light" | "dark" }) => void;
  updatePreferences?: (patch: { theme: ThemeChoice }) => Promise<unknown>;
}

const THEMES: readonly ThemeChoice[] = ["system", "light", "dark"];

export function applyColorScheme(theme: ThemeChoice): void {
  if (typeof document === "undefined" || !document.documentElement) return;
  const root = document.documentElement;
  if (theme === "system") {
    delete root.dataset.colorScheme;
    const prefersLight =
      typeof window !== "undefined" &&
      typeof window.matchMedia === "function" &&
      window.matchMedia("(prefers-color-scheme: light)").matches;
    root.setAttribute("data-theme", prefersLight ? "light" : "dark");
  } else {
    root.dataset.colorScheme = theme;
    root.setAttribute("data-theme", theme);
  }
}

export function readStoredTheme(): ThemeChoice {
  const saved = safeStorageGet(THEME_KEY);
  if (saved === "light" || saved === "dark" || saved === "system") return saved;
  return "system";
}

export function createAppearanceHold(initial?: ThemeChoice): {
  setTheme(next: ThemeChoice): void;
  getTheme(): ThemeChoice;
  dispose(): void;
} {
  let current: ThemeChoice = initial ?? readStoredTheme();
  applyColorScheme(current);
  return {
    setTheme(next: ThemeChoice) {
      current = next;
      safeStorageSet(THEME_KEY, next);
      applyColorScheme(next);
    },
    getTheme: () => current,
    dispose() {
      if (typeof document !== "undefined" && document.documentElement) {
        delete document.documentElement.dataset.colorScheme;
      }
    },
  };
}

export interface ThemePickerOptions {
  shell?: ThemeShellLike;
  initial?: ThemeChoice;
  t?: Translator;
  onChange?: (theme: ThemeChoice) => void;
}

export interface ThemePickerHandle {
  element: HTMLElement;
  setValue(theme: ThemeChoice): void;
  getValue(): ThemeChoice;
}

export function createThemePicker(opts: ThemePickerOptions = {}): ThemePickerHandle {
  const t = opts.t ?? makeTranslator("en");
  let current: ThemeChoice = opts.initial ?? readStoredTheme();
  applyColorScheme(current);

  const wrap = el("label", { className: "pg-cs-field" });
  wrap.appendChild(el("span", { text: t("theme") }));

  const select = el("select", {
    className: "pg-cs-select",
    attrs: {
      "aria-label": t("theme"),
      "data-preference-choice": "theme",
    },
  });
  for (const value of THEMES) {
    const opt = el("option", {
      text: t(value),
      attrs: { value, "data-preference-option": value },
    });
    if (value === current) opt.setAttribute("selected", "selected");
    select.appendChild(opt);
  }
  select.value = current;

  const errLine = el("span", { className: "pg-cs-error-line pg-cs-hidden", attrs: { role: "alert" } });

  select.addEventListener("change", async () => {
    const next = select.value as ThemeChoice;
    if (!THEMES.includes(next)) return;
    errLine.classList.add("pg-cs-hidden");
    select.disabled = true;
    try {
      current = next;
      safeStorageSet(THEME_KEY, next);
      applyColorScheme(next);
      opts.shell?.setState?.({ theme: next });
      if (opts.shell?.updatePreferences) {
        await opts.shell.updatePreferences({ theme: next });
      }
      opts.onChange?.(next);
    } catch (err) {
      errLine.textContent = err instanceof Error ? err.message : "Failed to save theme";
      errLine.classList.remove("pg-cs-hidden");
    } finally {
      select.disabled = false;
    }
  });

  wrap.appendChild(select);
  wrap.appendChild(errLine);

  return {
    element: wrap,
    setValue(next: ThemeChoice) {
      if (!THEMES.includes(next)) return;
      current = next;
      select.value = next;
      safeStorageSet(THEME_KEY, next);
      applyColorScheme(next);
    },
    getValue: () => current,
  };
}
