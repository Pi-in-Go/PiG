// Faithful pure-DOM port of upstream v1.10.0 apps/p4/plugins/providers/model-provider-settings.tsx
// plus owner-only provider defaults/slots/detected-env/secrets panels wired to verified server APIs:
// - GET/PUT /api/providers
// - GET     /api/providers/detected
// - GET     /api/models
// - GET/POST/DELETE /api/secrets

import type { AuthProvidersApi } from "./api_client.ts";
import { groupServerModels } from "./api_client.ts";
import { authMessages, providerMessages } from "./messages.ts";
import { renderImportLoginsCard } from "./login_import.ts";
import { renderModelPicker } from "./model_picker.ts";
import { renderCompatibleMake } from "./compatible_make.ts";
import { endpointMark, providerMark } from "./provider_mark.ts";
import { renderProviderPage, type ProviderPage } from "./provider_page.ts";
import { filteredModels, searchWords, startsOne } from "./search.ts";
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
  type ProviderSetup,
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

function line(d: string): SVGElement {
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("class", "gap-icon");
  svg.setAttribute("aria-hidden", "true");
  const path = document.createElementNS(ns, "path");
  path.setAttribute("d", d);
  svg.append(path);
  return svg;
}
const chevron = () => line("M9 6l6 6-6 6");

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
  "data-providers-query",
  "data-oauth-choose",
  "data-providers-back",
  "data-providers-save-defaults",
  "data-providers-model-trigger",
  "data-secret-key-input",
  "data-secret-value-input",
  "data-secret-save",
];

const MAX_POLL_DELAY_MS = 15_000;

/** The step that makes a compatible endpoint, beside the providers' own ids. */
export const COMPATIBLE = "compatible";

export interface ProvidersSuiteOptions {
  readonly pollIntervalMs?: number;
  readonly initialProvider?: string;
  /** Only `initialProvider`'s own page, without the list around it (a row of Settings opens it so). */
  readonly alone?: boolean;
  /** Only what can be added, not the providers already here. */
  readonly add?: boolean;
  /** What to start on `initialProvider`'s page. */
  readonly act?: "rename" | "delete";
  /** After a provider is made, changed or deleted. */
  readonly onChanged?: () => void;
  /** Shows what was made elsewhere, instead of here. */
  readonly onMade?: (made: ProviderSetup) => void;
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
  let setups: readonly ProviderSetup[] = [];
  let apis: readonly string[] = [];
  /** The open provider's page. */
  let page: ProviderPage | null = null;
  let act: ProvidersSuiteOptions["act"];
  /** The provider whose step is shown; "" shows the list. */
  let chosen = "";
  let providerQuery = "";
  let advancedOpen = false;
  let activeOAuth: { provider: OAuthProviderFlow; attempt: SignInAttempt } | null = null;
  let oauthError = "";
  let setupError = "";
  let selectedChoice: ModelChoice | null = null;
  let loading = true;
  let authDenied = false;
  let errorMsg = "";
  let statusMsg = "";
  let secretKeyInput = "";
  let secretValInput = "";
  let secretError = "";
  let pickerDispose: (() => void) | null = null;
  let importDispose: (() => void) | null = null;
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
    setups = [];
    page?.dispose();
    page = null;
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
    if (oauthError || setupError) {
      const p = el("p", "gap-error", oauthError || setupError);
      p.setAttribute("data-oauth-error", "");
      replaceAll(oauthErrorHostRef, p);
    } else {
      replaceAll(oauthErrorHostRef);
    }
  };

  const paintOAuthList = () => {
    if (!oauthListHostRef) return;
    const initial = oauthFlows.find(matchesInitial);
    // A built-in can give models through the CLI without a sign-in here. Keep its sign-in methods too.
    type Provider = { id: string; name: string; flow?: OAuthProviderFlow; setup?: ProviderSetup; models: readonly ModelInfo[] };
    const providers = new Map<string, Provider>();
    for (const row of modelRows) {
      providers.set(row.provider, { id: row.provider, name: row.providerName || row.name, models: row.models });
    }
    for (const flow of oauthFlows) {
      providers.set(flow.id, { id: flow.id, name: flow.name, flow, models: providers.get(flow.id)?.models ?? [] });
    }
    for (const setup of setups) {
      const known = providers.get(setup.id);
      providers.set(setup.id, { id: setup.id, name: setup.name, flow: known?.flow, setup, models: known?.models ?? [] });
    }
    if (apis.length) providers.set(COMPATIBLE, { id: COMPATIBLE, name: providerMessages.compatibleName, models: [] });
    if (chosen && !providers.has(chosen)) chosen = "";
    const here: Provider[] = [];
    const others: Provider[] = [];
    for (const row of Array.from(providers.values()).sort((a, b) => a.name.localeCompare(b.name))) {
      if (row.models.length || row.flow?.signedIn || row.setup) here.push(row);
      else if (initial && row.flow === initial) others.unshift(row);
      else others.push(row);
    }

    const rowOf = ({ id, name, flow, setup, models }: Provider) => {
      const own = setup !== undefined || id === COMPATIBLE;
      const li = el("li", "gap-provider");
      li.setAttribute("data-oauth-provider", id);
      li.setAttribute("data-oauth-status", id !== COMPATIBLE && (!flow || flow.signedIn) ? "signedIn" : "none");
      li.setAttribute("data-oauth-source", flow?.source ?? "models.json");
      if (flow && flow === initial) li.setAttribute("data-gap-oauth-focused", "true");
      const open = btn("", "gap-line gap-line-open", () => {
        chosen = id;
        fillStep();
        showRows();
        back.focus();
      });
      open.setAttribute("data-oauth-choose", id);
      open.append(id === COMPATIBLE || setup?.compatible ? endpointMark() : providerMark(id), el("span", "gap-line-label", name));
      const status = models.length ? providerMessages.modelsCount(models.length) : flow?.signedIn ? providerMessages.signedIn : "";
      const badge = el("span", "gap-line-value", status);
      badge.setAttribute("data-oauth-badge", id);
      open.append(badge, chevron());

      // The provider's own step: how to sign in, and what it gives.
      const step = el("div", "gap-step");
      const head = el("div", "gap-step-head");
      const back = btn("", "gap-btn gap-btn-quiet gap-step-back", () => {
        chosen = "";
        leaveOAuth();
        page?.dispose();
        page = null;
        // The list says what the provider's page changed.
        if (own) paintOAuthList();
        else showRows();
        (container.querySelector(`[data-oauth-choose="${id}"]`) as HTMLElement | null)?.focus();
      });
      back.append(line("M19 12H5M11 6l-6 6 6 6"));
      back.setAttribute("data-providers-back", "");
      back.setAttribute("aria-label", providerMessages.allProviders);
      const words = el("div", "gap-step-words");
      words.append(
        el("h3", "gap-title", name),
        el("p", "gap-muted", !flow ? providerMessages.fromModelsFile : flow.signedIn ? providerMessages.signedInSource(flow.source) : status || providerMessages.notSignedIn),
      );
      head.append(back, providerMark(id), words);
      if (!own) step.append(head);
      const ways = el("div", "gap-lines");
      for (const m of flow?.methods ?? []) {
        const b = btn("", "gap-line", () => void startOAuth(flow!, m.method));
        b.append(el("span", "gap-line-label", m.label), chevron());
        b.setAttribute("data-oauth-start", id);
        b.setAttribute("data-oauth-method", m.method);
        ways.append(b);
      }
      const fillStep = () => {
        if (!own) return;
        page?.dispose();
        page = null;
        if (id === COMPATIBLE) {
          const make = renderCompatibleMake(step, {
            api,
            apis,
            back,
            onMade: (made) => {
              if (opts?.onMade) {
                opts.onChanged?.();
                opts.onMade(made);
                return;
              }
              setups = [...setups, made];
              chosen = made.id;
              paintOAuthList();
              (container.querySelector("[data-providers-title]") as HTMLElement | null)?.focus();
              void refreshModels();
              opts?.onChanged?.();
            },
          });
          globalThis.queueMicrotask(() => make.focus());
          return;
        }
        page = renderProviderPage(step, {
          api,
          apis,
          setup: setups.find((each) => each.id === id) ?? setup!,
          ways: flow?.methods.length ? ways : undefined,
          back: opts?.alone ? undefined : back,
          onChanged: (next) => {
            setups = next ? setups.map((each) => (each.id === id ? next : each)) : setups.filter((each) => each.id !== id);
            if (!next) {
              page?.dispose();
              page = null;
              chosen = "";
              leaveOAuth();
              void refreshModels();
            }
            opts?.onChanged?.();
          },
        });
        const start = act;
        act = undefined;
        if (start) globalThis.queueMicrotask(() => page?.start(start));
      };
      if (!own && flow?.methods.length) step.append(ways);
      if (!own && models.length) {
        const list = el("ul", "gap-lines");
        list.setAttribute("data-providers-models-of", id);
        for (const model of models) {
          const item = el("li", "gap-line");
          item.append(el("span", "gap-line-label", model.name));
          list.append(item);
        }
        step.append(el("h4", "gap-subtitle", providerMessages.models), list);
      }
      li.append(open, step);
      if (chosen === id) fillStep();
      return { id, li, open, step, words: searchWords(name) };
    };
    const groups = [
      { title: providerMessages.inThisPig, entries: opts?.add ? here.filter((row) => row.id === chosen) : here },
      { title: providerMessages.addProvider, entries: others },
    ].filter(({ entries }) => entries.length).map(({ title, entries }) => {
      const heading = el("h4", "gap-subtitle", title);
      const list = el("ul", "gap-lines gap-provider-list");
      const rows = entries.map(rowOf);
      for (const row of rows) list.append(row.li);
      return { heading, list, rows };
    });

    if (!groups.length) {
      replaceAll(oauthListHostRef, el("p", "gap-muted", providerMessages.noProviders));
      return;
    }

    const query = el("input", "gap-input gap-provider-search");
    query.placeholder = providerMessages.providerSearch;
    query.setAttribute("aria-label", query.placeholder);
    query.setAttribute("data-providers-query", "");
    query.maxLength = 200;
    query.autocomplete = "off";
    query.value = providerQuery;
    const empty = el("p", "gap-muted gap-provider-empty", providerMessages.nothingToAdd);
    empty.setAttribute("role", "status");
    const more = container.querySelector<HTMLElement>("[data-providers-advanced]");

    // Keep the buttons mounted: focus belongs to the selected step and returns to its own filtered row.
    const showRows = () => {
      const typed = searchWords(providerQuery);
      query.hidden = Boolean(chosen);
      let found = false;
      for (const { heading, list, rows } of groups) {
        let any = false;
        for (const { id, li, open, step, words } of rows) {
          open.hidden = chosen === id;
          step.hidden = chosen !== id;
          li.hidden = chosen ? step.hidden : !typed.every(word => startsOne(word, words));
          if (!li.hidden) any = true;
        }
        heading.hidden = Boolean(chosen) || !any;
        list.hidden = !any;
        if (any) found = true;
      }
      empty.hidden = found;
      if (more) more.hidden = Boolean(chosen) || opts?.alone === true || typed.length > 0;
    };
    query.addEventListener("input", () => {
      providerQuery = query.value;
      showRows();
    });
    replaceAll(oauthListHostRef, query, empty, ...groups.flatMap(({ heading, list }) => [heading, list]));
    showRows();
  };

  /** How the providers are set up. A models.json that can't be read says so, and the rest of the panel stays. */
  const fetchSetups = async () => {
    try {
      const res = await api.fetchProviderSetups();
      setupError = "";
      return res;
    } catch (err) {
      if (isAuthRefusal(err)) throw err;
      setupError = errorTextOf(err, "The providers' settings can't be read.");
      return { providers: [], apis: [] };
    }
  };

  /** The lists again after a change on a provider's page, without the page itself. */
  const refreshModels = async () => {
    try {
      const [flowsRes, setupRes, modelsRes, secRes] = await Promise.all([
        api.fetchOAuthFlows(),
        fetchSetups(),
        api.fetchModels(),
        api.listSecrets(),
      ]);
      if (disposed) return;
      oauthFlows = flowsRes.providers;
      setups = setupRes.providers;
      modelRows = groupServerModels(modelsRes.models);
      secrets = secRes.secrets;
      if (!chosen) paint();
    } catch (err) {
      if (disposed) return;
      if (isAuthRefusal(err)) failClosedAuth(err, "Authentication required.");
      else {
        oauthError = errorTextOf(err, "Failed to refresh the providers.");
        paintOAuthError();
      }
    }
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
      const [flowsRes, secRes, modelsRes, setupRes] = await Promise.all([
        api.fetchOAuthFlows(),
        api.listSecrets(),
        api.fetchModels(),
        fetchSetups(),
      ]);
      if (disposed) return;
      oauthFlows = flowsRes.providers;
      setups = setupRes.providers;
      opts?.onChanged?.();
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
    const dialog = container.closest('[role="dialog"]');
    const openingFocus = document.activeElement;
    loading = true;
    errorMsg = "";
    oauthError = "";
    statusMsg = "";
    paint();
    try {
      const [cfg, det, modelsRes, secRes, flowsRes, setupRes] = await Promise.all([
        api.getProvidersConfig(),
        api.fetchDetectedProviders(),
        api.fetchModels(),
        api.listSecrets(),
        api.fetchOAuthFlows(),
        fetchSetups(),
      ]);
      if (disposed) return;
      config = cfg;
      detected = det;
      modelRows = groupServerModels(modelsRes.models);
      secrets = secRes.secrets;
      oauthFlows = flowsRes.providers;
      setups = setupRes.providers;
      apis = setupRes.apis;
      authDenied = false;
      if (!focusedInitial) {
        chosen = setups.find((each) => each.id.toLowerCase() === wantedProvider)?.id ??
          oauthFlows.find(matchesInitial)?.id ??
          (apis.length && wantedProvider === COMPATIBLE ? COMPATIBLE : chosen);
        act = opts?.act;
      }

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
      if (!disposed && !authDenied && !focusedInitial) {
        focusedInitial = true;
        if (wantedProvider) {
          container.querySelector<HTMLButtonElement>("[data-gap-oauth-focused='true'] [data-oauth-start]")?.focus({ preventScroll: true });
        } else if (dialog?.contains(openingFocus) && document.activeElement === openingFocus &&
          !globalThis.matchMedia?.("(width < 48rem), (pointer: coarse)").matches) {
          // Only a newly opened dialog asks for search focus, never the inspector or a phone keyboard.
          container.querySelector<HTMLInputElement>("[data-providers-query]")?.focus({ preventScroll: true });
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
    importDispose?.();
    importDispose = null;
    focusLost = focusWithin(container) ?? focusLost;
    oauthListHostRef = null;
    oauthErrorHostRef = null;

    const root = el("div", "gap-section");
    root.setAttribute("data-providers-suite", "");

    const head = el("div", "gap-head");
    const refreshBtn = btn("Refresh", "gap-btn gap-btn-quiet", () => void loadAll());
    refreshBtn.disabled = loading;
    refreshBtn.setAttribute("data-providers-refresh", "");
    head.appendChild(refreshBtn);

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

    const oauthErrHost = el("div", "");
    oauthErrorHostRef = oauthErrHost;
    oauthCard.appendChild(oauthErrHost);

    const oauthListHost = el("div", "");
    oauthListHost.setAttribute("data-oauth-list", "");
    oauthListHostRef = oauthListHost;
    oauthCard.appendChild(oauthListHost);
    oauthCard.appendChild(oauthSheetHost);

    root.appendChild(oauthCard);

    const advanced = el("details", "gap-advanced");
    advanced.setAttribute("data-providers-advanced", "");
    advanced.open = advancedOpen;
    advanced.addEventListener("toggle", () => {
      advancedOpen = advanced.open;
    });
    advanced.append(el("summary", "gap-line gap-line-action", providerMessages.advanced));
    root.appendChild(advanced);

    // Model picker section
    const pickerCard = el("div", "gap-card");
    pickerCard.appendChild(el("h4", "gap-subtitle", providerMessages.defaultsTitle));
    const pickerHost = el("div", "gap-picker-host");
    pickerCard.appendChild(pickerHost);
    const saveDefaultsBtn = btn(providerMessages.saveDefaults, "gap-btn gap-btn-secondary", () => void saveDefaults());
    saveDefaultsBtn.setAttribute("data-providers-save-defaults", "");
    pickerCard.appendChild(saveDefaultsBtn);
    advanced.appendChild(pickerCard);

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
      advanced.appendChild(detCard);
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
    advanced.appendChild(secCard);
    const importCard = el("div", "gap-card");
    advanced.appendChild(importCard);
    importDispose = renderImportLoginsCard(importCard, { api });
    advanced.appendChild(head);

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
    page?.dispose();
    pickerDispose?.();
    importDispose?.();
  };
}
