// Typed API adapter for @pig-roam/gui-onboarding.
// Every route and response shape verified against internal/server/*.go:
// - GET /api/providers           (server.go:1883, AudienceOwner)
// - GET /api/providers/detected  (providers_detected.go:46, AudienceOwner)
// - GET /api/models              (server.go:809, AudienceOwner)
// - GET /api/workspace/recent    (server.go:933, AudienceOwner)
// - GET /api/things              (server.go:1945, AudienceOwner)
// - GET /api/health              (server.go:622, AudiencePublic)
// - GET /api/coding/projects     (coding_projects.go, AudienceOwner)
// - GET /api/p4/chrome/state     (slice7_api.go, AudienceSignedIn)

import {
  errorTextOf,
  httpStatusOf,
  isAuthRefusal,
  type DetectedProvidersResponse,
  type EndpointResult,
  type HealthResponse,
  type ModelsResponse,
  type OnboardingSnapshot,
  type ProvidersConfigResponse,
  type ShellLike,
  type ThingsResponse,
  type WorkspaceRecentResponse,
} from "./types.ts";

export interface OnboardingApi {
  fetchProviders(): Promise<ProvidersConfigResponse>;
  fetchDetectedProviders(): Promise<DetectedProvidersResponse>;
  fetchModels(): Promise<ModelsResponse>;
  fetchWorkspaceRecent(): Promise<WorkspaceRecentResponse>;
  fetchThings(): Promise<ThingsResponse>;
  fetchHealth(): Promise<HealthResponse>;
  fetchSnapshot(): Promise<OnboardingSnapshot>;
}

function wrapSuccess<T>(data: T): EndpointResult<T> {
  return { ok: true, data, authRefused: false };
}

function wrapFailure<T>(err: unknown): EndpointResult<T> {
  return {
    ok: false,
    error: err,
    status: httpStatusOf(err),
    authRefused: isAuthRefusal(err),
  };
}

function fromSettled<T>(settled: PromiseSettledResult<T>): EndpointResult<T> {
  if (settled.status === "fulfilled") {
    return wrapSuccess(settled.value);
  }
  return wrapFailure<T>(settled.reason);
}

export interface HomeProject {
  id: string;
  name: string;
  folder: string;
}

export interface HomeThing {
  id: string;
  name: string;
  kind: string;
  route?: string;
}

interface HomeMetadata {
  homeApp?: string;
  homePath?: string;
  homeApi?: string;
}

type HomeResult =
  | { refused: true; status?: number }
  | {
      refused: false;
      chrome?: HomeMetadata;
      config?: ProvidersConfigResponse;
      projects?: readonly HomeProject[];
      things?: readonly HomeThing[];
    };

export async function fetchHome(shell: Pick<ShellLike, "apiFetch">, signal: AbortSignal): Promise<HomeResult> {
  const get = async <T>(path: string): Promise<T> => {
    if (!shell.apiFetch) throw new Error("API client unavailable");
    return shell.apiFetch<T>(path, { signal });
  };
  const metadata = async () => {
    const chrome = await get<HomeMetadata>("/api/p4/chrome/state");
    // The base server exposes Home through chrome only. Never follow arbitrary advertised URLs.
    if (chrome.homeApi !== "/api/p4/home") return chrome;
    const home = await get<HomeMetadata>("/api/p4/home");
    return { homeApp: home.homeApp ?? chrome.homeApp, homePath: home.homePath ?? chrome.homePath };
  };
  const [chrome, providers, projects, things] = await Promise.allSettled([
    metadata(),
    get<ProvidersConfigResponse>("/api/providers"),
    get<{ projects: HomeProject[] }>("/api/coding/projects"),
    get<{ things: HomeThing[] }>("/api/things"),
  ]);
  // An owner-only refusal invalidates the entire snapshot, including fulfilled siblings.
  for (const result of [chrome, providers, projects, things]) {
    if (result.status === "rejected" && isAuthRefusal(result.reason)) {
      return { refused: true, status: httpStatusOf(result.reason) };
    }
  }
  return {
    refused: false,
    chrome: chrome.status === "fulfilled" ? chrome.value : undefined,
    config: providers.status === "fulfilled" ? providers.value : undefined,
    projects: projects.status === "fulfilled" ? projects.value.projects : undefined,
    things: things.status === "fulfilled" ? things.value.things : undefined,
  };
}

export function createOnboardingApi(shell: ShellLike): OnboardingApi {
  const call = async <T>(path: string): Promise<T> => {
    if (!shell.apiFetch) {
      throw new Error("API client unavailable");
    }
    return shell.apiFetch<T>(path);
  };

  const fetchProviders = () => call<ProvidersConfigResponse>("/api/providers");
  const fetchDetectedProviders = () => call<DetectedProvidersResponse>("/api/providers/detected");
  const fetchModels = () => call<ModelsResponse>("/api/models");
  const fetchWorkspaceRecent = () => call<WorkspaceRecentResponse>("/api/workspace/recent");
  const fetchThings = () => call<ThingsResponse>("/api/things");
  const fetchHealth = () => call<HealthResponse>("/api/health");

  return {
    fetchProviders,
    fetchDetectedProviders,
    fetchModels,
    fetchWorkspaceRecent,
    fetchThings,
    fetchHealth,
    async fetchSnapshot(): Promise<OnboardingSnapshot> {
      const [providersR, detectedR, modelsR, workspaceR, thingsR, healthR] = await Promise.allSettled([
        fetchProviders(),
        fetchDetectedProviders(),
        fetchModels(),
        fetchWorkspaceRecent(),
        fetchThings(),
        fetchHealth(),
      ]);

      const raw = {
        providers: fromSettled(providersR),
        detected: fromSettled(detectedR),
        models: fromSettled(modelsR),
        workspace: fromSettled(workspaceR),
        things: fromSettled(thingsR),
        health: fromSettled(healthR),
      };

      const entries = Object.values(raw);
      const firstAuth = entries.find((entry) => entry.authRefused);
      if (firstAuth) {
        // Fail closed: strip all data when any endpoint refuses auth (401/403).
        const refused = <T>(entry: EndpointResult<T>): EndpointResult<T> =>
          entry.authRefused
            ? entry
            : { ok: false, status: firstAuth.status, authRefused: true };
        return {
          providers: refused(raw.providers),
          detected: refused(raw.detected),
          models: refused(raw.models),
          workspace: refused(raw.workspace),
          things: refused(raw.things),
          health: refused(raw.health),
          authRefused: true,
          authStatus: firstAuth.status ?? 401,
          authMessage: errorTextOf(
            firstAuth.error,
            "Authentication required: please sign in again to inspect your PiG Roam setup.",
          ),
        };
      }

      return {
        ...raw,
        authRefused: false,
      };
    },
  };
}
