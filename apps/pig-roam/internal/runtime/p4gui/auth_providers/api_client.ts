// Typed API adapter for @pig-roam/gui-auth-providers.
// Every route and request/response shape verified against internal/server/*.go:
// - GET  /api/me/sign-ins                (people_whomay_signin.go:127)
// - DELETE /api/me/sign-ins/<id>         (people_whomay_signin.go:171)
// - GET  /api/p4/auth/texts              (slice7_api.go:822)
// - GET  /api/p4/sign-in/summary         (slice8_api.go:628)
// - GET  /api/login-import/sources       (slice6_api.go:749)
// - GET  /api/shell-env/status           (slice6_api.go:793)
// - GET  /api/providers                  (server.go:1883)
// - PUT  /api/providers                  (server.go:1899)
// - GET  /api/providers/detected         (providers_detected.go:46)
// - GET  /api/providers/oauth/flows      (providers_oauth_api.go)
// - POST /api/providers/oauth/start      (providers_oauth_api.go)
// - GET/DELETE /api/providers/oauth/attempts/{id}
// - POST /api/providers/oauth/attempts/{id}/answer
// - GET  /api/providers/setup          (providers_setup_api.go)
// - POST /api/providers/setup/<change> (providers_setup_api.go)
// - GET  /api/p4/providers/offers        (slice8_api.go:380)
// - GET  /api/models                     (server.go:809)
// - GET/POST/DELETE /api/secrets         (server.go:1820)
// - GET/PUT /api/preferences             (prompt_sources_preferences.go:454)
// - GET  /api/preferences/views          (slice6_api.go:138)

import type { SignInAttempt } from "./sign_in_form.ts";
import type {
  AuthTextsResponse,
  DetectedProviderEnv,
  LoginImportSourcesResponse,
  MySignInsPage,
  OAuthFlowsResponse,
  OAuthProviderFlow,
  PreferencesDoc,
  PreferencesViewsResponse,
  ProviderChange,
  ProviderOffersResponse,
  ProviderRows,
  ProviderSetup,
  ProviderSetups,
  ProviderSlot,
  ProvidersConfigResponse,
  SecretMeta,
  ServerModelOption,
  ShellEnvStatusResponse,
  ShellLike,
  SignInSummaryResponse,
} from "./types.ts";

export interface AuthProvidersApi {
  listMySignIns(limit?: number, after?: string): Promise<MySignInsPage>;
  revokeMySignIn(id: string): Promise<{ ok: boolean; revoked: boolean }>;
  fetchAuthTexts(provider?: string, text?: string, kind?: "question" | "failure", pasted?: "code" | "url"): Promise<AuthTextsResponse>;
  fetchSignInSummary(): Promise<SignInSummaryResponse>;
  fetchLoginImportSources(): Promise<LoginImportSourcesResponse>;
  fetchShellEnvStatus(probe?: boolean): Promise<ShellEnvStatusResponse>;
  getProvidersConfig(): Promise<ProvidersConfigResponse>;
  updateProvidersConfig(patch: {
    defaultModel?: string;
    defaultHarness?: string;
    defaultThinking?: string;
    slots?: readonly ProviderSlot[];
  }): Promise<ProvidersConfigResponse>;
  fetchDetectedProviders(): Promise<readonly DetectedProviderEnv[]>;
  fetchOAuthFlows(): Promise<OAuthFlowsResponse>;
  startOAuthAttempt(provider: string, method: string): Promise<SignInAttempt>;
  getOAuthAttempt(attemptId: string): Promise<SignInAttempt>;
  answerOAuthPrompt(attemptId: string, promptId: string, value: string): Promise<SignInAttempt>;
  cancelOAuthAttempt(attemptId: string): Promise<{ ok: boolean; cancelled: boolean; attempt: string; status: string }>;
  fetchProviderSetups(): Promise<ProviderSetups>;
  changeProvider(change: ProviderChange, body: Readonly<Record<string, unknown>>): Promise<ProviderSetup | null>;
  /** The key and the headers that read a variable or run a command, as their texts. */
  fetchProviderValues(provider: string): Promise<{ readonly key?: string; readonly headers: Readonly<Record<string, string>> }>;
  fetchProviderOffers(query?: string, level?: string): Promise<ProviderOffersResponse>;
  fetchModels(): Promise<{ models: readonly ServerModelOption[]; count: number; defaultModel: string }>;
  listSecrets(): Promise<{ secrets: readonly SecretMeta[]; backend: string; count: number }>;
  setSecret(key: string, value: string): Promise<{ ok: boolean; key: string; maskedValue: string }>;
  deleteSecret(key: string): Promise<{ ok: boolean; key: string }>;
  getPreferences(): Promise<PreferencesDoc>;
  updatePreferences(patch: Partial<PreferencesDoc>): Promise<PreferencesDoc>;
  getPreferencesViews(): Promise<PreferencesViewsResponse>;
}

/** Converts flat /api/models rows into grouped ProviderRows for the model picker. */
export function groupServerModels(models: readonly ServerModelOption[]): ProviderRows[] {
  const byProvider = new Map<string, ServerModelOption[]>();
  for (const m of models) {
    const key = String(m.provider || "default").trim() || "default";
    let list = byProvider.get(key);
    if (!list) {
      list = [];
      byProvider.set(key, list);
    }
    list.push(m);
  }
  const rows: ProviderRows[] = [];
  for (const [provider, list] of byProvider.entries()) {
    const label = providerLabelOf(provider);
    rows.push({
      provider,
      name: label,
      providerName: label,
      models: list.map((m) => ({
        model: m.model || m.id,
        name: m.model || m.id,
        reasoning: Boolean(m.thinking),
        contextWindow: m.contextWindow,
        maxOut: m.maxOut,
        images: m.images,
      })),
    });
  }
  return rows;
}

const KNOWN_PROVIDER_LABELS: Readonly<Record<string, string>> = {
  anthropic: "Anthropic",
  openai: "OpenAI",
  "openai-codex": "OpenAI Codex",
  "github-copilot": "GitHub Copilot",
  "kimi-coding": "Kimi For Coding",
  meta: "Meta",
  gemini: "Gemini",
  google: "Google",
  openrouter: "OpenRouter",
  deepseek: "DeepSeek",
  xai: "xAI",
  groq: "Groq",
  mistral: "Mistral",
};

export function providerLabelOf(id: string): string {
  const lower = id.trim().toLowerCase();
  return KNOWN_PROVIDER_LABELS[lower] || id;
}

function jsonRequest(method: string, body?: unknown): RequestInit {
  const init: RequestInit = { method };
  if (body !== undefined) {
    init.headers = { "Content-Type": "application/json" };
    init.body = JSON.stringify(body);
  }
  return init;
}

export function createAuthProvidersApi(shell: ShellLike): AuthProvidersApi {
  const call = async <T>(path: string, opts?: RequestInit): Promise<T> => {
    if (!shell.apiFetch) {
      throw new Error("API client unavailable");
    }
    return shell.apiFetch<T>(path, opts);
  };

  return {
    listMySignIns(limit = 50, after = "") {
      const params = new URLSearchParams();
      params.set("limit", String(Math.max(1, Math.min(50, limit))));
      if (after) params.set("after", after);
      return call<MySignInsPage>(`/api/me/sign-ins?${params.toString()}`);
    },
    revokeMySignIn(id) {
      const safeId = encodeURIComponent(id.trim());
      return call<{ ok: boolean; revoked: boolean }>(`/api/me/sign-ins/${safeId}`, { method: "DELETE" });
    },
    fetchAuthTexts(provider = "OpenAI", text = "", kind, pasted) {
      const params = new URLSearchParams();
      if (provider) params.set("provider", provider);
      if (text) params.set("text", text);
      if (kind) params.set("kind", kind);
      if (pasted) params.set("pasted", pasted);
      return call<AuthTextsResponse>(`/api/p4/auth/texts?${params.toString()}`);
    },
    fetchSignInSummary() {
      return call<SignInSummaryResponse>("/api/p4/sign-in/summary");
    },
    fetchLoginImportSources() {
      return call<LoginImportSourcesResponse>("/api/login-import/sources");
    },
    fetchShellEnvStatus(probe = false) {
      return call<ShellEnvStatusResponse>(probe ? "/api/shell-env/status?probe=1" : "/api/shell-env/status");
    },
    getProvidersConfig() {
      return call<ProvidersConfigResponse>("/api/providers");
    },
    updateProvidersConfig(patch) {
      return call<ProvidersConfigResponse>("/api/providers", jsonRequest("PUT", patch));
    },
    async fetchDetectedProviders() {
      const res = await call<{ providers?: readonly DetectedProviderEnv[] }>("/api/providers/detected");
      return Array.isArray(res?.providers) ? res.providers : [];
    },
    async fetchOAuthFlows() {
      const res = await call<{ providers?: readonly OAuthProviderFlow[] }>("/api/providers/oauth/flows");
      return {
        providers: Array.isArray(res?.providers) ? res.providers : [],
      };
    },
    startOAuthAttempt(provider, method) {
      return call<SignInAttempt>("/api/providers/oauth/start", jsonRequest("POST", { provider, method }));
    },
    getOAuthAttempt(attemptId) {
      const safeId = encodeURIComponent(attemptId.trim());
      return call<SignInAttempt>(`/api/providers/oauth/attempts/${safeId}`);
    },
    answerOAuthPrompt(attemptId, promptId, value) {
      const safeId = encodeURIComponent(attemptId.trim());
      return call<SignInAttempt>(
        `/api/providers/oauth/attempts/${safeId}/answer`,
        jsonRequest("POST", { prompt: promptId, value }),
      );
    },
    cancelOAuthAttempt(attemptId) {
      const safeId = encodeURIComponent(attemptId.trim());
      return call<{ ok: boolean; cancelled: boolean; attempt: string; status: string }>(
        `/api/providers/oauth/attempts/${safeId}`,
        { method: "DELETE" },
      );
    },
    async fetchProviderSetups() {
      const res = await call<Partial<ProviderSetups>>("/api/providers/setup");
      return {
        providers: Array.isArray(res?.providers) ? res.providers : [],
        apis: Array.isArray(res?.apis) ? res.apis : [],
      };
    },
    async changeProvider(change, body) {
      const res = await call<{ provider?: ProviderSetup | null }>(`/api/providers/setup/${change}`, jsonRequest("POST", body));
      return res?.provider ?? null;
    },
    async fetchProviderValues(provider) {
      const res = await call<{ key?: string; headers?: Record<string, string> | null }>(
        "/api/providers/setup/values",
        jsonRequest("POST", { provider }),
      );
      return { key: res?.key || undefined, headers: res?.headers ?? {} };
    },
    fetchProviderOffers(query = "", level = "") {
      const params = new URLSearchParams();
      if (query) params.set("q", query);
      if (level) params.set("level", level);
      const qs = params.toString();
      return call<ProviderOffersResponse>(qs ? `/api/p4/providers/offers?${qs}` : "/api/p4/providers/offers");
    },
    async fetchModels() {
      const res = await call<{ models?: readonly ServerModelOption[]; count?: number; defaultModel?: string }>("/api/models");
      const models = Array.isArray(res?.models) ? res.models : [];
      return {
        models,
        count: typeof res?.count === "number" ? res.count : models.length,
        defaultModel: typeof res?.defaultModel === "string" ? res.defaultModel : "",
      };
    },
    async listSecrets() {
      const res = await call<{ secrets?: readonly SecretMeta[]; backend?: string; count?: number }>("/api/secrets");
      const secrets = Array.isArray(res?.secrets) ? res.secrets : [];
      return {
        secrets,
        backend: typeof res?.backend === "string" ? res.backend : "aes-256-gcm",
        count: typeof res?.count === "number" ? res.count : secrets.length,
      };
    },
    setSecret(key, value) {
      return call<{ ok: boolean; key: string; maskedValue: string }>(
        "/api/secrets",
        jsonRequest("POST", { key: key.trim(), value }),
      );
    },
    deleteSecret(key) {
      const params = new URLSearchParams({ key: key.trim() });
      return call<{ ok: boolean; key: string }>(`/api/secrets?${params.toString()}`, { method: "DELETE" });
    },
    getPreferences() {
      return call<PreferencesDoc>("/api/preferences");
    },
    updatePreferences(patch) {
      if (shell?.updatePreferences) return shell.updatePreferences(patch);
      return call<PreferencesDoc>("/api/preferences", jsonRequest("PUT", patch));
    },
    getPreferencesViews() {
      return call<PreferencesViewsResponse>("/api/preferences/views");
    },
  };
}
