// Typed API adapter for @pig-roam/gui-ports-addr.
// Every route verified against internal/server/ports_forwards.go, server.go, and shell_api_batch.go:
// - GET    /api/ports/forwards[?probe=1]   (ports_forwards.go:157, AudienceOwner)
// - POST   /api/ports/forwards             (ports_forwards.go:180, AudienceOwner)
// - DELETE /api/ports/forwards/<id>        (ports_forwards.go:309, AudienceOwner)
// - GET    /api/health                     (server.go:622, AudiencePublic)
// - GET    /api/system/resources           (shell_api_batch.go:1168, AudienceOwner)

import {
  type CreatePortForwardRequest,
  type CreatePortForwardResponse,
  type DeletePortForwardResponse,
  type HealthResponse,
  type PortForwardsListResponse,
  type ShellLike,
  type SystemResourcesResponse,
  validateForwardId,
} from "./types.ts";

export interface PortsAddrApi {
  listForwards(probe?: boolean): Promise<PortForwardsListResponse>;
  createForward(req: CreatePortForwardRequest): Promise<CreatePortForwardResponse>;
  deleteForward(id: string): Promise<DeletePortForwardResponse>;
  getHealth(): Promise<HealthResponse>;
  getSystemResources(): Promise<SystemResourcesResponse>;
}

function jsonRequest(method: string, body?: unknown): RequestInit {
  const init: RequestInit = { method };
  if (body !== undefined) {
    init.headers = { "Content-Type": "application/json" };
    init.body = JSON.stringify(body);
  }
  return init;
}

export function createPortsAddrApi(shell: ShellLike): PortsAddrApi {
  const call = async <T>(path: string, opts?: RequestInit): Promise<T> => {
    if (!shell.apiFetch) {
      throw new Error("PiG Roam API client unavailable.");
    }
    return shell.apiFetch<T>(path, opts);
  };

  return {
    async listForwards(probe = false) {
      const path = probe ? "/api/ports/forwards?probe=1" : "/api/ports/forwards";
      const res = await call<Partial<PortForwardsListResponse>>(path);
      const forwards = Array.isArray(res?.forwards) ? res.forwards : [];
      return {
        forwards,
        count: typeof res?.count === "number" ? res.count : forwards.length,
      };
    },

    createForward(req) {
      return call<CreatePortForwardResponse>("/api/ports/forwards", jsonRequest("POST", req));
    },

    deleteForward(id) {
      const trimmed = id.trim();
      if (!validateForwardId(trimmed)) {
        return Promise.reject(new Error("Invalid port forward ID."));
      }
      return call<DeletePortForwardResponse>(`/api/ports/forwards/${encodeURIComponent(trimmed)}`, {
        method: "DELETE",
      });
    },

    getHealth() {
      return call<HealthResponse>("/api/health");
    },

    getSystemResources() {
      return call<SystemResourcesResponse>("/api/system/resources");
    },
  };
}
