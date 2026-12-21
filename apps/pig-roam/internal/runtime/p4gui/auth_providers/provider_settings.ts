// Faithful pure-DOM port of upstream v1.10.0 apps/p4/plugins/providers/model-provider-settings.tsx
// plus owner-only provider defaults/slots/detected-env/secrets panels wired to verified server APIs:
// - GET/PUT /api/providers
// - GET     /api/providers/detected
// - GET     /api/models
// - GET/POST/DELETE /api/secrets

import type { AuthProvidersApi } from "./api_client.ts";
import { groupServerModels } from "./api_client.ts";
import { providerMessages } from "./messages.ts";
import { renderModelPicker } from "./model_picker.ts";
import { filteredModels } from "./search.ts";
import { renderSignInForm, type SignInFlow } from "./sign_in_form.ts";
import {
  btn,
  el,
  errorTextOf,
  isAuthRefusal,
  replaceAll,
  THINKING_LEVELS,
  type DetectedProviderEnv,
  type ModelChoice,
  type ModelInfo,
  type ProviderRows,
  type ProvidersConfigResponse,
  type SecretMeta,
  type ThinkingLevel,
} from "./types.ts";

/** Upstream threshold: show a search field in the models sheet when count >= 12. */
export const MODELS_SEARCH_FROM = 12;

export interface ProviderStatusInfo {
  readonly status: "signedIn" | "needsSignIn";
  readonly method: "oauth" | "apiKey";
  readonly providerName: string;
  readonly models: readonly ModelInfo[];
}

export type ProviderSourceInfo =
  | { readonly kind: "vault" }
  | { readonly kind: "env"; readonly variable: string; readonly followed: boolean };

export interface ModelProviderSettingsOptions {
  readonly flow: string;
  readonly info: ProviderStatusInfo;
  readonly source: ProviderSourceInfo;
  readonly readOnly?: boolean;
  readonly flows?: readonly SignInFlow[];
  readonly onSignInAgain?: (attemptId: string) => void | Promise<void>;
}

/** Renders the status line matching upstream `ModelProviderStatus`. */
export function createProviderStatusLine(
  info: ProviderStatusInfo,
  source: ProviderSourceInfo,
): HTMLParagraphElement {
  const how =
    source.kind === "env"
      ? source.followed
        ? providerMessages.fromVariable(source.variable)
        : providerMessages.fromVariableNotFollowed(source.variable)
      : info.method === "oauth"
        ? providerMessages.methodSubscription
        : providerMessages.methodApiKey;

  const text = info.status === "signedIn" ? providerMessages.signedInHow(how) : providerMessages.needsSignIn;
  const p = el("p", "gap-status-line");
  p.setAttribute("data-providers-source", source.kind);
  p.setAttribute("data-providers-status", info.status);
  if (source.kind === "env") {
    p.setAttribute("data-providers-followed", String(source.followed));
  }
  const dot = el("span", info.status === "signedIn" ? "gap-dot gap-dot-ok" : "gap-dot");
  if (info.status === "signedIn") dot.setAttribute("data-ok", "");
  p.append(dot, el("span", "", text));
  return p;
}

/** Renders the upstream ModelProviderSettings rows + Models sheet + Sign in again sheet. */
export function renderModelProviderSettings(
  container: HTMLElement,
  opts: ModelProviderSettingsOptions,
): () => void {
  let activeSheet: "none" | "models" | "sign-in-again" = "none";
  let modelQuery = "";
  let actionError = "";
  let signInDispose: (() => void) | null = null;
  let disposed = false;

  const closeSheet = () => {
    signInDispose?.();
    signInDispose = null;
    activeSheet = "none";
    paint();
  };

  const paintModelsSheet = (sheet: HTMLElement) => {
    const head = el("div", "gap-head");
    head.appendChild(el("h4", "gap-subtitle", providerMessages.models));
    head.appendChild(btn(providerMessages.close, "gap-btn gap-btn-quiet", closeSheet));
    sheet.appendChild(head);

    const listBox = el("div", "gap-models-sheet-list");
    const renderRows = () => {
      const shown = filteredModels(opts.info.models, opts.info.providerName, modelQuery);
      if (opts.info.models.length === 0) {
        replaceAll(listBox, el("p", "gap-muted", providerMessages.noModels));
        return;
      }
      if (shown.length === 0) {
        replaceAll(listBox, el("p", "gap-muted", providerMessages.noneFound));
        return;
      }
      const ul = el("ul", "gap-row-list");
      for (const m of shown) {
        const li = el("li", "gap-row");
        li.setAttribute("data-providers-model", m.model);
        li.appendChild(el("span", "gap-row-label", m.name));
        ul.appendChild(li);
      }
      replaceAll(listBox, ul);
    };

    if (opts.info.models.length >= MODELS_SEARCH_FROM) {
      const search = el("input", "gap-input");
      search.type = "search";
      search.placeholder = providerMessages.search;
      search.value = modelQuery;
      search.setAttribute("aria-label", providerMessages.search);
      search.setAttribute("data-providers-settings-search", "");
      search.addEventListener("input", () => {
        modelQuery = search.value;
        renderRows();
      });
      sheet.appendChild(search);
    }

    renderRows();
    sheet.appendChild(listBox);
  };

  const paint = () => {
    if (disposed) return;
    signInDispose?.();
    signInDispose = null;

    const root = el("div", "gap-section");
    root.setAttribute("data-providers-settings", "");
    root.appendChild(createProviderStatusLine(opts.info, opts.source));

    const ul = el("ul", "gap-row-list");

    const modelsLi = el("li", "gap-row");
    const modelsBtn = btn(
      `${providerMessages.models}: ${opts.info.models.length} ›`,
      "gap-row-btn",
      () => {
        modelQuery = "";
        activeSheet = "models";
        paint();
      },
    );
    modelsBtn.setAttribute("data-providers-models-open", "");
    modelsLi.appendChild(modelsBtn);
    ul.appendChild(modelsLi);

    if (!opts.readOnly && opts.onSignInAgain) {
      const againLi = el("li", "gap-row");
      const againBtn = btn(providerMessages.signInAgain, "gap-row-btn", () => {
        activeSheet = "sign-in-again";
        paint();
      });
      againBtn.setAttribute("data-providers-sign-in-again", "");
      againLi.appendChild(againBtn);
      ul.appendChild(againLi);
    }

    root.appendChild(ul);

    if (activeSheet === "models") {
      const sheet = el("div", "gap-sheet");
      sheet.setAttribute("data-providers-sheet", "models");
      paintModelsSheet(sheet);
      root.appendChild(sheet);
    } else if (activeSheet === "sign-in-again" && !opts.readOnly && opts.onSignInAgain) {
      const sheet = el("div", "gap-sheet");
      sheet.setAttribute("data-providers-sheet", "sign-in-again");
      const head = el("div", "gap-head");
      head.appendChild(el("h4", "gap-subtitle", providerMessages.signInAgain));
      head.appendChild(btn(providerMessages.close, "gap-btn gap-btn-quiet", closeSheet));
      const formHost = el("div", "gap-sheet-body");
      sheet.append(head, formHost);
      root.appendChild(sheet);
      const ctrl = renderSignInForm(formHost, {
        flow: opts.flow,
        name: opts.info.providerName,
        flows: opts.flows,
        onDone: (attemptId) => {
          void Promise.resolve(opts.onSignInAgain?.(attemptId))
            .then(() => closeSheet())
            .catch((err) => {
              actionError = errorTextOf(err, "Sign in again failed.");
              paint();
            });
        },
      });
      signInDispose = () => ctrl.dispose();
    }

    if (actionError) {
      root.appendChild(el("p", "gap-error", actionError));
    }

    replaceAll(container, root);
  };

  paint();
  return () => {
    disposed = true;
    signInDispose?.();
  };
}

/**
 * Live owner panel wiring /api/models, /api/providers, /api/providers/detected, and /api/secrets.
 * Fails closed on 401/403.
 */
export function renderProvidersSuitePanel(container: HTMLElement, api: AuthProvidersApi): () => void {
  let config: ProvidersConfigResponse | null = null;
  let detected: readonly DetectedProviderEnv[] = [];
  let modelRows: readonly ProviderRows[] = [];
  let secrets: readonly SecretMeta[] = [];
  let selectedChoice: ModelChoice | null = null;
  let loading = true;
  let authDenied = false;
  let errorMsg = "";
  let statusMsg = "";
  let secretKeyInput = "";
  let secretValInput = "";
  let secretError = "";
  let pickerDispose: (() => void) | null = null;
  let disposed = false;

  const clearSensitive = () => {
    config = null;
    detected = [];
    modelRows = [];
    secrets = [];
    selectedChoice = null;
    secretValInput = "";
  };

  const loadAll = async () => {
    loading = true;
    errorMsg = "";
    statusMsg = "";
    paint();
    try {
      const [cfg, det, modelsRes, secRes] = await Promise.all([
        api.getProvidersConfig(),
        api.fetchDetectedProviders(),
        api.fetchModels(),
        api.listSecrets(),
      ]);
      if (disposed) return;
      config = cfg;
      detected = det;
      modelRows = groupServerModels(modelsRes.models);
      secrets = secRes.secrets;
      authDenied = false;

      if (cfg.defaultModel) {
        const matched = modelsRes.models.find((m) => m.id === cfg.defaultModel || m.model === cfg.defaultModel);
        const thinking = (THINKING_LEVELS as readonly string[]).includes(cfg.defaultThinking)
          ? (cfg.defaultThinking as ThinkingLevel)
          : "medium";
        selectedChoice = {
          provider: matched?.provider || cfg.defaultModel.split("/")[0] || "default",
          model: matched?.model || cfg.defaultModel,
          thinking,
        };
      }
    } catch (err) {
      if (disposed) return;
      clearSensitive();
      authDenied = isAuthRefusal(err);
      errorMsg = errorTextOf(err, "Failed to load provider settings.");
    } finally {
      loading = false;
      paint();
    }
  };

  const saveDefaults = async () => {
    if (!config) return;
    errorMsg = "";
    statusMsg = "";
    try {
      const updated = await api.updateProvidersConfig({
        defaultModel: selectedChoice ? selectedChoice.model : config.defaultModel,
        defaultThinking: selectedChoice ? selectedChoice.thinking : config.defaultThinking,
        defaultHarness: config.defaultHarness,
        slots: config.slots,
      });
      if (disposed) return;
      config = updated;
      statusMsg = providerMessages.savedDefaults;
      paint();
    } catch (err) {
      if (disposed) return;
      if (isAuthRefusal(err)) {
        clearSensitive();
        authDenied = true;
      }
      errorMsg = errorTextOf(err, "Failed to save defaults.");
      paint();
    }
  };

  const saveSecret = async (key: string, value: string) => {
    const trimmedKey = key.trim();
    if (!trimmedKey || !value.trim()) {
      secretError = providerMessages.secretValidation;
      paint();
      return;
    }
    secretError = "";
    statusMsg = "";
    try {
      const res = await api.setSecret(trimmedKey, value);
      if (disposed) return;
      secretKeyInput = "";
      secretValInput = "";
      const nextList = secrets.filter((s) => s.key !== res.key);
      nextList.push({ key: res.key, maskedValue: res.maskedValue });
      secrets = nextList;
      statusMsg = providerMessages.secretSaved(res.key);
      paint();
    } catch (err) {
      if (disposed) return;
      if (isAuthRefusal(err)) {
        clearSensitive();
        authDenied = true;
      }
      secretError = errorTextOf(err, "Failed to save secret.");
      paint();
    }
  };

  const removeSecret = async (key: string) => {
    secretError = "";
    try {
      await api.deleteSecret(key);
      if (disposed) return;
      secrets = secrets.filter((s) => s.key !== key);
      paint();
    } catch (err) {
      if (disposed) return;
      if (isAuthRefusal(err)) {
        clearSensitive();
        authDenied = true;
      }
      secretError = errorTextOf(err, "Failed to delete secret.");
      paint();
    }
  };

  const paint = () => {
    if (disposed) return;
    pickerDispose?.();
    pickerDispose = null;

    const root = el("div", "gap-section");
    root.setAttribute("data-providers-suite", "");

    const head = el("div", "gap-head");
    head.appendChild(el("h3", "gap-title", providerMessages.plugin));
    const refreshBtn = btn("Refresh", "gap-btn gap-btn-quiet", () => void loadAll());
    refreshBtn.disabled = loading;
    head.appendChild(refreshBtn);
    root.appendChild(head);

    if (loading) {
      root.appendChild(el("p", "gap-muted", "Loading providers…"));
      replaceAll(container, root);
      return;
    }

    if (authDenied) {
      const denied = el("p", "gap-error", errorMsg);
      denied.setAttribute("data-providers-denied", "");
      root.appendChild(denied);
      replaceAll(container, root);
      return;
    }

    if (errorMsg) {
      root.appendChild(el("p", "gap-error", errorMsg));
    }
    if (statusMsg) {
      const ok = el("p", "gap-ok", statusMsg);
      ok.setAttribute("data-providers-status-msg", "");
      root.appendChild(ok);
    }

    // Model picker section
    const pickerCard = el("div", "gap-card");
    pickerCard.appendChild(el("h4", "gap-subtitle", providerMessages.defaultsTitle));
    const pickerHost = el("div", "gap-picker-host");
    pickerCard.appendChild(pickerHost);
    const saveDefaultsBtn = btn(providerMessages.saveDefaults, "gap-btn gap-btn-secondary", () => void saveDefaults());
    saveDefaultsBtn.setAttribute("data-providers-save-defaults", "");
    pickerCard.appendChild(saveDefaultsBtn);
    root.appendChild(pickerCard);

    // Detected environment variables (boolean presence only)
    if (detected.length > 0) {
      const detCard = el("div", "gap-card");
      detCard.appendChild(el("h4", "gap-subtitle", "Detected environment keys"));
      const ul = el("ul", "gap-row-list");
      for (const item of detected) {
        const li = el("li", "gap-row");
        li.setAttribute("data-detected-provider", item.provider);
        li.appendChild(el("span", "gap-row-label", item.envVar));
        li.appendChild(
          el("span", item.configured ? "gap-badge gap-badge-ok" : "gap-badge", item.configured ? "Set" : "Missing"),
        );
        ul.appendChild(li);
      }
      detCard.appendChild(ul);
      root.appendChild(detCard);
    }

    // Secrets vault (masked values only)
    const secCard = el("div", "gap-card");
    secCard.appendChild(el("h4", "gap-subtitle", providerMessages.secretsTitle));
    if (secrets.length > 0) {
      const ul = el("ul", "gap-row-list");
      for (const s of secrets) {
        const li = el("li", "gap-row");
        li.setAttribute("data-secret-key", s.key);
        const info = el("div", "gap-row-info");
        info.appendChild(el("span", "gap-row-label", s.key));
        info.appendChild(el("span", "gap-muted", s.maskedValue));
        const del = btn(providerMessages.deleteSecret, "gap-btn gap-btn-quiet", () => void removeSecret(s.key));
        li.append(info, del);
        ul.appendChild(li);
      }
      secCard.appendChild(ul);
    }

    const secForm = el("form", "gap-secret-form");
    const keyInput = el("input", "gap-input");
    keyInput.placeholder = providerMessages.secretKeyLabel;
    keyInput.value = secretKeyInput;
    keyInput.setAttribute("aria-label", providerMessages.secretKeyLabel);
    keyInput.setAttribute("data-secret-key-input", "");
    keyInput.addEventListener("input", () => {
      secretKeyInput = keyInput.value;
    });

    const valInput = el("input", "gap-input");
    valInput.type = "password";
    valInput.autocomplete = "off";
    valInput.placeholder = providerMessages.secretValueLabel;
    valInput.value = secretValInput;
    valInput.setAttribute("aria-label", providerMessages.secretValueLabel);
    valInput.setAttribute("data-secret-value-input", "");
    valInput.addEventListener("input", () => {
      secretValInput = valInput.value;
    });

    const submitSec = el("button", "gap-btn gap-btn-secondary", providerMessages.saveSecret);
    submitSec.type = "submit";
    submitSec.setAttribute("data-secret-save", "");

    secForm.addEventListener("submit", (ev) => {
      ev.preventDefault();
      void saveSecret(keyInput.value, valInput.value);
    });
    secForm.append(keyInput, valInput, submitSec);
    secCard.appendChild(secForm);

    if (secretError) {
      const sErr = el("p", "gap-error", secretError);
      sErr.setAttribute("data-secret-error", "");
      secCard.appendChild(sErr);
    }
    root.appendChild(secCard);

    replaceAll(container, root);

    const ctrl = renderModelPicker(pickerHost, {
      models: modelRows,
      value: selectedChoice,
      onChange: (next) => {
        selectedChoice = next;
        ctrl.update({ value: next });
      },
      onNone: () => {
        selectedChoice = null;
        ctrl.update({ value: null });
      },
    });
    pickerDispose = () => ctrl.dispose();
  };

  void loadAll();
  return () => {
    disposed = true;
    pickerDispose?.();
  };
}
