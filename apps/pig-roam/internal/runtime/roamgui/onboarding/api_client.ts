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

export interface HomePerson {
  readonly kind: string;
  readonly person?: string;
  readonly owner?: boolean;
  readonly name?: string;
}

type Inaccessible = { kind: "refused" | "unavailable"; status?: number };
type Visitor = { kind: "owner" | "guest"; me: HomePerson } | Inaccessible;

function inaccessible(error: unknown): Inaccessible {
  return isAuthRefusal(error)
    ? { kind: "refused", status: httpStatusOf(error) }
    : { kind: "unavailable" };
}

// MeInfo omits owner for non-owners. Do not probe an owner API to find out who is signed in.
export async function visitor(shell: Pick<ShellLike, "apiFetch">, signal: AbortSignal): Promise<Visitor> {
  if (!shell.apiFetch) return { kind: "unavailable" };
  try {
    const { me } = await shell.apiFetch<{ me?: HomePerson | null }>("/api/p4/chrome/state", { signal });
    if (!me) return { kind: "refused", status: 401 };
    return { kind: me.kind === "person" && me.owner ? "owner" : "guest", me };
  } catch (error) {
    return inaccessible(error);
  }
}

export interface HomeModel {
  readonly provider: string;
  readonly model: string;
  readonly thinking: string;
}

export interface HomeDefaults {
  readonly workspace: string;
  readonly thing: string;
  readonly canEdit: boolean;
  readonly defaults: { readonly model: HomeModel | null };
}

export interface HomeProviderName {
  readonly id: string;
  readonly name: string;
  /** The ways to sign in to it. */
  readonly signedIn?: boolean;
  readonly methods?: readonly { readonly method: string; readonly label: string }[];
}

interface GlobalThing {
  readonly name: string;
  readonly kind: string;
  readonly letIn: boolean;
  readonly hidden: boolean;
  /** An app's page, listed with the apps. */
  readonly app?: boolean;
}

export interface HomeData {
  readonly kind: "owner";
  readonly me: HomePerson;
  readonly config?: ProvidersConfigResponse;
  readonly models?: ModelsResponse;
  readonly defaults?: HomeDefaults;
  readonly names: readonly HomeProviderName[];
  readonly floor?: readonly GlobalThing[];
}

type HomeResult =
  | HomeData
  | { kind: "guest"; me: HomePerson; reach: "places" | "none" }
  | Inaccessible;

/** What Home shows: the person, the models new sessions reach, and the model they start with. */
export async function fetchHome(shell: Pick<ShellLike, "apiFetch">, signal: AbortSignal): Promise<HomeResult> {
  const get = async <T>(path: string): Promise<T> => {
    if (!shell.apiFetch) throw new Error("API client unavailable");
    return shell.apiFetch<T>(path, { signal });
  };
  const who = await visitor(shell, signal);
  if (signal.aborted) return { kind: "unavailable" };
  if (!("me" in who)) return who;
  const { me } = who;
  if (who.kind === "guest") {
    // Both a readable Global and an inert Global on the path to shared places open the apps.
    // Only a refused workspace read says nothing is shared; a failed request cannot tell us that.
    try {
      await get("/api/things/workspaces");
      return { kind: "guest", me, reach: "places" };
    } catch (error) {
      if (httpStatusOf(error) === 403) return { kind: "guest", me, reach: "none" };
      return inaccessible(error);
    }
  }
  const [providers, models, defaults, names] = await Promise.allSettled([
    get<ProvidersConfigResponse>("/api/providers"),
    get<ModelsResponse>("/api/models"),
    get<HomeDefaults>("/api/sessions/defaults"),
    get<{ providers?: readonly HomeProviderName[] }>("/api/providers/oauth/flows"),
  ]);
  // A refusal invalidates the entire snapshot, including fulfilled siblings.
  for (const result of [providers, models, defaults, names]) {
    if (result.status === "rejected" && isAuthRefusal(result.reason)) return inaccessible(result.reason);
  }
  let floor: readonly GlobalThing[] | undefined;
  if (!signal.aborted && models.status === "fulfilled" && !models.value.models?.length) {
    try {
      const { here } = await get<{ here: GlobalThing[] }>("/api/things/managed");
      floor = here.filter(row => row.letIn && !row.hidden && !row.app && !/^(pi|p4)\.providers\./.test(row.kind));
    } catch (error) {
      if (isAuthRefusal(error)) return inaccessible(error);
      // The provider choice still works without the map.
    }
  }
  return {
    kind: "owner",
    me,
    floor,
    config: providers.status === "fulfilled" ? providers.value : undefined,
    models: models.status === "fulfilled" ? models.value : undefined,
    defaults: defaults.status === "fulfilled" ? defaults.value : undefined,
    names: names.status === "fulfilled" ? names.value.providers ?? [] : [],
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
