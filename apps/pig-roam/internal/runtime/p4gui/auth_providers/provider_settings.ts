// Faithful pure-DOM port of upstream v1.10.0 apps/p4/plugins/providers/model-provider-settings.tsx
// plus owner-only provider defaults/slots/detected-env/secrets panels wired to verified server APIs:
// - GET/PUT /api/providers
// - GET     /api/providers/detected
// - GET     /api/models
// - GET/POST/DELETE /api/secrets

import type { AuthProvidersApi } from "./api_client.ts";
import { groupServerModels } from "./api_client.ts";
import { authMessages, providerMessages } from "./messages.ts";
import { renderModelPicker } from "./model_picker.ts";
import { filteredModels } from "./search.ts";
import {
  renderSignInForm,
  type SignInAttempt,
  type SignInFlow,
  type SignInFormController,
} from "./sign_in_form.ts";
import {
  btn,
  el,
  errorTextOf,
  focusIsFree,
  focusWithin,
  httpStatusOf,
  isAuthRefusal,
  refocus,
  replaceAll,
  THINKING_LEVELS,
  type DetectedProviderEnv,
  type ModelChoice,
  type ModelInfo,
  type OAuthProviderFlow,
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

const FEATURED_OAUTH_ORDER: readonly string[] = [
  "github-copilot",
  "anthropic",
  "openai",
  "openai-codex",
  "openrouter",
  "kimi-coding",
  "xai",
  "meta",
];

function sortOAuthFlows(list: readonly OAuthProviderFlow[]): OAuthProviderFlow[] {
  const rank = new Map<string, number>();
  FEATURED_OAUTH_ORDER.forEach((id, idx) => rank.set(id, idx));
  return [...list].sort((a, b) => {
    const ra = rank.get(a.id);
    const rb = rank.get(b.id);
    if (ra !== undefined && rb !== undefined) return ra - rb;
    if (ra !== undefined) return -1;
    if (rb !== undefined) return 1;
    return a.name.localeCompare(b.name);
  });
}

function attemptFingerprint(att: SignInAttempt): string {
  return [
    att.attempt,
    att.status,
    att.method,
    String(att.notices?.length ?? 0),
    att.prompt?.prompt ?? "",
    att.message ?? "",
  ].join("|");
}

// Controls a repaint of the suite replaces with an equal one.
const SUITE_FOCUS_ATTRS = [
  "data-providers-refresh",
  "data-oauth-filter",
  "data-providers-save-defaults",
  "data-providers-model-trigger",
  "data-secret-key-input",
  "data-secret-value-input",
  "data-secret-save",
];

const MAX_POLL_DELAY_MS = 15_000;

export interface ProvidersSuiteOptions {
  readonly pollIntervalMs?: number;
  readonly initialProvider?: string;
}

/**
 * Live owner panel wiring /api/models, /api/providers, /api/providers/detected, /api/secrets,
 * and /api/providers/oauth/* flows (including GitHub Copilot device code).
 * Fails closed on 401/403.
 */
export function renderProvidersSuitePanel(
  container: HTMLElement,
  api: AuthProvidersApi,
  opts?: ProvidersSuiteOptions,
): () => void {
  const pollIntervalMs = opts?.pollIntervalMs ?? 800;
  let config: ProvidersConfigResponse | null = null;
  let detected: readonly DetectedProviderEnv[] = [];
  let modelRows: readonly ProviderRows[] = [];
  let secrets: readonly SecretMeta[] = [];
  let oauthFlows: readonly OAuthProviderFlow[] = [];
  let oauthFilter = "";
  let oauthShowAll = false;
  let activeOAuth: { provider: OAuthProviderFlow; attempt: SignInAttempt } | null = null;
  let oauthError = "";
  let selectedChoice: ModelChoice | null = null;
  let loading = true;
  let authDenied = false;
  let errorMsg = "";
  let statusMsg = "";
  let secretKeyInput = "";
  let secretValInput = "";
  let secretError = "";
  let pickerDispose: (() => void) | null = null;
  let oauthSignInCtrl: SignInFormController | null = null;
  let pollTimer: ReturnType<typeof setTimeout> | null = null;
  let lastAttemptFingerprint = "";
  let handledDoneAttemptId = "";
  let focusedInitial = false;
  const wantedProvider = opts?.initialProvider?.trim().toLowerCase() ?? "";
  const matchesInitial = (p: OAuthProviderFlow): boolean =>
    Boolean(wantedProvider && (p.id.toLowerCase() === wantedProvider || p.name.toLowerCase() === wantedProvider));
  let oauthListHostRef: HTMLElement | null = null;
  // One element for the life of the panel: a repaint moves it, and the sign-in in it goes on.
  const oauthSheetHost = el("div", "");
  // Counts what makes earlier start responses stale: a later start, a close, a sign-out.
  let startSeq = 0;
  let pendingStart = "";
  // Counts what makes earlier poll responses stale: an answer.
  let pollSeq = 0;
  let pollFailures = 0;
  let focusLost: HTMLElement | null = null;
  let oauthErrorHostRef: HTMLElement | null = null;
  let disposed = false;

  const stopPolling = () => {
    if (pollTimer !== null) {
      clearTimeout(pollTimer);
      pollTimer = null;
    }
  };

  const disposeOAuthForm = () => {
    oauthSignInCtrl?.dispose();
    oauthSignInCtrl = null;
  };

  // Leaves the sign-in, shown or still starting. The form cancels the attempt it shows.
  const leaveOAuth = () => {
    startSeq++;
    pendingStart = "";
    stopPolling();
    disposeOAuthForm();
    activeOAuth = null;
    replaceAll(oauthSheetHost);
  };

  const closeOAuthSheet = () => {
    const provider = activeOAuth?.provider.id;
    const hadFocus = focusWithin(oauthSheetHost) !== null;
    leaveOAuth();
    if (hadFocus && provider) {
      (oauthListHostRef?.querySelector(`[data-oauth-start="${provider}"]`) as HTMLElement | null)?.focus();
    }
  };

  const clearSensitive = () => {
    leaveOAuth();
    oauthFlows = [];
    config = null;
    detected = [];
    modelRows = [];
    secrets = [];
    selectedChoice = null;
    secretValInput = "";
  };

  const failClosedAuth = (err: unknown, fallback: string) => {
    clearSensitive();
    authDenied = true;
    errorMsg = errorTextOf(err, fallback);
    paint();
  };

  const paintOAuthError = () => {
    if (!oauthErrorHostRef) return;
    if (oauthError) {
      const p = el("p", "gap-error", oauthError);
      p.setAttribute("data-oauth-error", "");
      replaceAll(oauthErrorHostRef, p);
    } else {
      replaceAll(oauthErrorHostRef);
    }
  };

  const paintOAuthList = () => {
    if (!oauthListHostRef) return;
    const sorted = sortOAuthFlows(oauthFlows);
    const q = oauthFilter.trim().toLowerCase();
    const featuredSet = new Set(FEATURED_OAUTH_ORDER);
    const filteredVisible = sorted.filter((p) => {
      if (q) {
        return (
          p.name.toLowerCase().includes(q) ||
          p.id.toLowerCase().includes(q) ||
          p.methods.some((m) => m.label.toLowerCase().includes(q))
        );
      }
      if (oauthShowAll) return true;
      return featuredSet.has(p.id) || p.signedIn || matchesInitial(p);
    });
    const visible = wantedProvider
      ? [...filteredVisible].sort((a, b) => Number(matchesInitial(b)) - Number(matchesInitial(a)))
      : filteredVisible;

    if (sorted.length === 0) {
      replaceAll(oauthListHostRef, el("p", "gap-muted", providerMessages.noProviders));
      return;
    }
    if (visible.length === 0) {
      replaceAll(oauthListHostRef, el("p", "gap-muted", providerMessages.noMatchingProviders));
      return;
    }

    const ul = el("ul", "gap-row-list");
    for (const p of visible) {
      const li = el("li", "gap-row gap-oauth-row");
      li.setAttribute("data-oauth-provider", p.id);
      li.setAttribute("data-oauth-status", p.signedIn ? "signedIn" : "none");
      li.setAttribute("data-oauth-source", p.source);
      if (matchesInitial(p)) {
        li.setAttribute("data-gap-oauth-focused", "true");
      }

      const info = el("div", "gap-row-info");
      info.appendChild(el("span", "gap-row-label", p.name));
      const badgeText = p.signedIn ? providerMessages.signedInSource(p.source) : providerMessages.notSignedIn;
      const badge = el("span", p.signedIn ? "gap-badge gap-badge-ok" : "gap-badge", badgeText);
      badge.setAttribute("data-oauth-badge", p.id);
      info.appendChild(badge);

      const actions = el("div", "gap-oauth-actions");
      for (const m of p.methods) {
        const b = btn(m.label, "gap-btn gap-btn-secondary", () => void startOAuth(p, m.method));
        b.setAttribute("data-oauth-start", p.id);
        b.setAttribute("data-oauth-method", m.method);
        actions.appendChild(b);
      }

      li.append(info, actions);
      ul.appendChild(li);
    }

    if (!q && sorted.length > visible.length) {
      const moreBtn = btn(
        providerMessages.showAllProviders(sorted.length),
        "gap-btn gap-btn-quiet",
        () => {
          oauthShowAll = true;
          paintOAuthList();
        },
      );
      moreBtn.setAttribute("data-oauth-show-all", "");
      replaceAll(oauthListHostRef, ul, moreBtn);
      return;
    }
    if (!q && oauthShowAll && sorted.length > FEATURED_OAUTH_ORDER.length) {
      const lessBtn = btn(providerMessages.showFeaturedProviders, "gap-btn gap-btn-quiet", () => {
        oauthShowAll = false;
        paintOAuthList();
      });
      lessBtn.setAttribute("data-oauth-show-featured", "");
      replaceAll(oauthListHostRef, ul, lessBtn);
      return;
    }

    replaceAll(oauthListHostRef, ul);
  };

  const schedulePoll = (attemptId: string) => {
    stopPolling();
    const delay = Math.min(pollIntervalMs * 2 ** Math.min(pollFailures, 10), Math.max(pollIntervalMs, MAX_POLL_DELAY_MS));
    pollTimer = setTimeout(() => {
      pollTimer = null;
      void pollAttempt(attemptId);
    }, delay);
  };

  const pollAttempt = async (attemptId: string) => {
    const seq = pollSeq;
    const stale = () => disposed || seq !== pollSeq || activeOAuth?.attempt.attempt !== attemptId;
    if (stale()) return;
    try {
      const next = await api.getOAuthAttempt(attemptId);
      if (stale()) return;
      pollFailures = 0;
      if (oauthError) {
        oauthError = "";
        paintOAuthError();
      }
      showAttempt(next);
    } catch (err) {
      if (disposed) return;
      if (isAuthRefusal(err)) {
        failClosedAuth(err, "Authentication required.");
        return;
      }
      if (stale()) return;
      if (httpStatusOf(err) === 404) {
        // The server forgets an attempt some time after it ends.
        oauthError = "";
        paintOAuthError();
        showAttempt({ ...activeOAuth!.attempt, status: "ended", prompt: null, message: authMessages.expired });
        return;
      }
      // One failed request does not end the sign-in, which goes on at the provider.
      pollFailures++;
      oauthError = errorTextOf(err, "Failed to refresh sign-in status.");
      paintOAuthError();
      schedulePoll(attemptId);
    }
  };

  const showAttempt = (next: SignInAttempt) => {
    activeOAuth = { ...activeOAuth!, attempt: next };
    if (next.status === "working") schedulePoll(next.attempt);
    else stopPolling();
    const fp = attemptFingerprint(next);
    if (fp === lastAttemptFingerprint) return;
    lastAttemptFingerprint = fp;
    oauthSignInCtrl?.update({ attempt: next });
  };

  const refreshAfterOAuthDone = async (provider: OAuthProviderFlow) => {
    stopPolling();
    try {
      const [flowsRes, secRes, modelsRes] = await Promise.all([
        api.fetchOAuthFlows(),
        api.listSecrets(),
        api.fetchModels(),
      ]);
      if (disposed) return;
      oauthFlows = flowsRes.providers;
      secrets = secRes.secrets;
      modelRows = groupServerModels(modelsRes.models);
      statusMsg = `${providerMessages.signedIn}: ${provider.name}`;
      paint();
    } catch (err) {
      if (disposed) return;
      if (isAuthRefusal(err)) {
        failClosedAuth(err, "Authentication required.");
        return;
      }
      oauthError = errorTextOf(err, "Failed to refresh providers after sign-in.");
      paintOAuthError();
    }
  };

  const mountOAuthSheet = () => {
    if (!activeOAuth) return;
    const attemptId = activeOAuth.attempt.attempt;
    const currentProvider = activeOAuth.provider;
    const sheet = el("div", "gap-sheet gap-oauth-sheet");
    sheet.setAttribute("data-oauth-active-sheet", currentProvider.id);

    const head = el("div", "gap-head");
    head.appendChild(el("h4", "gap-subtitle", currentProvider.name));
    const closeBtn = btn(providerMessages.close, "gap-btn gap-btn-quiet", closeOAuthSheet);
    closeBtn.setAttribute("data-oauth-sheet-close", "");
    head.appendChild(closeBtn);

    const formHost = el("div", "gap-sheet-body");
    sheet.append(head, formHost);
    const hadFocus = focusWithin(oauthSheetHost) !== null;
    replaceAll(oauthSheetHost, sheet);

    const flowDef: SignInFlow = {
      flow: currentProvider.id,
      methods: currentProvider.methods.map((m) => ({ method: m.method, label: m.label })),
    };

    lastAttemptFingerprint = attemptFingerprint(activeOAuth.attempt);
    const ctrl = renderSignInForm(formHost, {
      flow: currentProvider.id,
      name: currentProvider.name,
      flows: [flowDef],
      attempt: activeOAuth.attempt,
      onStart: async (_flow, method) => {
        await startOAuth(currentProvider, method);
      },
      onAnswer: async (promptId, value) => {
        const shown = () => !disposed && !pendingStart && activeOAuth?.attempt.attempt === attemptId;
        if (!shown()) return;
        // A poll in flight still holds the question that is answered now.
        pollSeq++;
        stopPolling();
        try {
          const next = await api.answerOAuthPrompt(attemptId, promptId, value);
          if (shown()) showAttempt(next);
        } catch (err) {
          if (disposed) return;
          if (isAuthRefusal(err)) {
            failClosedAuth(err, "Authentication required.");
            return;
          }
          if (!shown()) return;
          schedulePoll(attemptId);
          throw err;
        }
      },
      onCancel: async () => {
        const shown = () => !disposed && !pendingStart && activeOAuth?.attempt.attempt === attemptId;
        try {
          await api.cancelOAuthAttempt(attemptId);
          if (shown()) closeOAuthSheet();
        } catch (err) {
          if (disposed) return;
          if (isAuthRefusal(err)) {
            failClosedAuth(err, "Authentication required.");
            return;
          }
          if (httpStatusOf(err) === 404) {
            if (shown()) closeOAuthSheet();
            return;
          }
          throw err;
        }
      },
      onDone: (doneId) => {
        if (doneId && handledDoneAttemptId === doneId) return;
        handledDoneAttemptId = doneId;
        void refreshAfterOAuthDone(currentProvider);
      },
    });
    oauthSignInCtrl = ctrl;
    if (hadFocus) ((formHost.querySelector("[data-providers-prompt]") as HTMLElement | null) ?? closeBtn).focus();
  };

  const startOAuth = async (provider: OAuthProviderFlow, method: string) => {
    const key = `${provider.id}|${method}`;
    if (pendingStart === key) return;
    pendingStart = key;
    const seq = ++startSeq;
    pollSeq++;
    pollFailures = 0;
    stopPolling();
    disposeOAuthForm();
    handledDoneAttemptId = "";
    oauthError = "";
    paintOAuthError();
    try {
      const attempt = await api.startOAuthAttempt(provider.id, method);
      if (disposed || seq !== startSeq) {
        // The server runs every attempt it started until it is cancelled or expires.
        if (attempt.status === "working") void api.cancelOAuthAttempt(attempt.attempt).catch(() => undefined);
        return;
      }
      pendingStart = "";
      activeOAuth = { provider, attempt };
      mountOAuthSheet();
      if (attempt.status === "working") schedulePoll(attempt.attempt);
    } catch (err) {
      if (disposed) return;
      if (isAuthRefusal(err)) {
        failClosedAuth(err, "Authentication required.");
        return;
      }
      if (seq !== startSeq) return;
      closeOAuthSheet();
      oauthError = errorTextOf(err, "Failed to start sign-in.");
      paintOAuthError();
    }
  };

  const loadAll = async () => {
    loading = true;
    errorMsg = "";
    oauthError = "";
    statusMsg = "";
    paint();
    try {
      const [cfg, det, modelsRes, secRes, flowsRes] = await Promise.all([
        api.getProvidersConfig(),
        api.fetchDetectedProviders(),
        api.fetchModels(),
        api.listSecrets(),
        api.fetchOAuthFlows(),
      ]);
      if (disposed) return;
      config = cfg;
      detected = det;
      modelRows = groupServerModels(modelsRes.models);
      secrets = secRes.secrets;
      oauthFlows = flowsRes.providers;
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
      if (!disposed && !authDenied && !focusedInitial && wantedProvider) {
        focusedInitial = true;
        const focusedBtn = container.querySelector(
          "[data-gap-oauth-focused='true'] [data-oauth-start]",
        ) as HTMLButtonElement | null;
        if (focusedBtn && typeof focusedBtn.focus === "function") {
          focusedBtn.focus({ preventScroll: true });
        }
      }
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
    focusLost = focusWithin(container) ?? focusLost;
    oauthListHostRef = null;
    oauthErrorHostRef = null;

    const root = el("div", "gap-section");
    root.setAttribute("data-providers-suite", "");

    const head = el("div", "gap-head");
    head.appendChild(el("h3", "gap-title", providerMessages.plugin));
    const refreshBtn = btn("Refresh", "gap-btn gap-btn-quiet", () => void loadAll());
    refreshBtn.disabled = loading;
    refreshBtn.setAttribute("data-providers-refresh", "");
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

    // Add Provider / Sign In section (OAuth + API key live flows)
    const oauthCard = el("div", "gap-card");
    oauthCard.setAttribute("data-oauth-providers", "");
    const oauthHead = el("div", "gap-head");
    oauthHead.appendChild(el("h4", "gap-subtitle", providerMessages.addProviderSignIn));
    oauthCard.appendChild(oauthHead);

    const filterRow = el("div", "gap-oauth-toolbar");
    const filterInput = el("input", "gap-input");
    filterInput.type = "search";
    filterInput.placeholder = providerMessages.filterProviders;
    filterInput.value = oauthFilter;
    filterInput.setAttribute("aria-label", providerMessages.filterProviders);
    filterInput.setAttribute("data-oauth-filter", "");
    filterInput.addEventListener("input", () => {
      oauthFilter = filterInput.value;
      paintOAuthList();
    });
    filterRow.appendChild(filterInput);
    oauthCard.appendChild(filterRow);

    const oauthErrHost = el("div", "");
    oauthErrorHostRef = oauthErrHost;
    oauthCard.appendChild(oauthErrHost);

    oauthCard.appendChild(oauthSheetHost);

    const oauthListHost = el("div", "");
    oauthListHost.setAttribute("data-oauth-list", "");
    oauthListHostRef = oauthListHost;
    oauthCard.appendChild(oauthListHost);

    root.appendChild(oauthCard);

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

    paintOAuthError();
    paintOAuthList();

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

    const was = focusLost;
    focusLost = null;
    if (!was || !focusIsFree()) return;
    was.focus(); // Still mounted when it belongs to the sign-in.
    refocus(container, was, SUITE_FOCUS_ATTRS);
  };

  void loadAll();
  return () => {
    disposed = true;
    leaveOAuth();
    pickerDispose?.();
  };
}
