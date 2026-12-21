// Typed API adapter for @pig-roam/gui-agent-to-agent.
// Routes served by internal/server/agent_to_agent_api.go (AudienceOwner):
// - GET  /api/agent-to-agent/list[?session=<id>]
// - POST /api/agent-to-agent/send
// - POST /api/agent-to-agent/answer
// - POST /api/agent-to-agent/stop
// - GET  /api/agent-to-agent/inbox?session=<id>
// - PUT  /api/agent-to-agent/inbox

import {
  type A2AAnswerRequest,
  type A2AAnswerResponse,
  type A2AInboxView,
  type A2AListResponse,
  type A2ASendRequest,
  type A2ASendResponse,
  type A2ASetInboxRequest,
  type A2AStopRequest,
  type A2AStopResponse,
  type ShellLike,
  validateSessionId,
} from "./types.ts";

export interface AgentToAgentApi {
  list(session?: string): Promise<A2AListResponse>;
  send(req: A2ASendRequest): Promise<A2ASendResponse>;
  answer(req: A2AAnswerRequest): Promise<A2AAnswerResponse>;
  stop(req: A2AStopRequest): Promise<A2AStopResponse>;
  getInbox(session: string): Promise<A2AInboxView>;
  setInbox(req: A2ASetInboxRequest): Promise<A2AInboxView>;
}

function jsonRequest(method: string, body: unknown): RequestInit {
  return {
    method,
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  };
}

export function createAgentToAgentApi(shell: ShellLike): AgentToAgentApi {
  const call = async <T>(path: string, opts?: RequestInit): Promise<T> => {
    if (!shell.apiFetch) {
      throw new Error("PiG Roam API client unavailable.");
    }
    return shell.apiFetch<T>(path, opts);
  };

  return {
    async list(session) {
      const trimmed = typeof session === "string" ? session.trim() : "";
      const path = trimmed
        ? `/api/agent-to-agent/list?session=${encodeURIComponent(trimmed)}`
        : "/api/agent-to-agent/list";
      const res = await call<Partial<A2AListResponse>>(path);
      return {
        sessions: Array.isArray(res?.sessions) ? res.sessions : [],
        messages: Array.isArray(res?.messages) ? res.messages : [],
        exchanges: Array.isArray(res?.exchanges) ? res.exchanges : [],
        inboxes: res?.inboxes && typeof res.inboxes === "object" ? res.inboxes : {},
      };
    },

    send(req) {
      return call<A2ASendResponse>("/api/agent-to-agent/send", jsonRequest("POST", req));
    },

    answer(req) {
      return call<A2AAnswerResponse>("/api/agent-to-agent/answer", jsonRequest("POST", req));
    },

    stop(req) {
      return call<A2AStopResponse>("/api/agent-to-agent/stop", jsonRequest("POST", req));
    },

    getInbox(session) {
      const check = validateSessionId(session);
      if (!check.ok) {
        return Promise.reject(new Error(check.error));
      }
      return call<A2AInboxView>(
        `/api/agent-to-agent/inbox?session=${encodeURIComponent(check.value)}`,
      );
    },

    setInbox(req) {
      return call<A2AInboxView>("/api/agent-to-agent/inbox", jsonRequest("PUT", req));
    },
  };
}
