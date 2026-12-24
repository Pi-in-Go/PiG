// Port of apps/p4/plugins/chrome/me-another-device.tsx
// One-time sign-in link view wired strictly to verified existing endpoints:
//   - GET /api/signin (and optional ?reveal=1 on loopback for owner link)
//   - POST /api/things/invites (creates single-use invite link /_p4/sign-in/invite/#<id>.<secret>)
//   - DELETE /api/things/invites/<id> (revokes when invite ID is returned)
// Fail-closed on 401/403 and strict URL validation via validateSignInUrl().

import { type Translator, el, makeTranslator, validateSignInUrl } from "./types.ts";

export interface SignInStatusResponse {
  principal?: string;
  authMode?: string;
  signedIn?: boolean;
  hasOwnerLink?: boolean;
  ownerLink?: string;
  chordActive?: boolean;
}

export interface InviteCreateResponse {
  ok?: boolean;
  url?: string;
  id?: string;
  note?: string;
}

export interface AnotherDeviceShellLike {
  fetchResponse?: (path: string, opts?: RequestInit) => Promise<{
    ok: boolean;
    status: number;
    json?: () => Promise<unknown>;
    text?: () => Promise<string>;
  }>;
  apiFetch?: <T = unknown>(path: string, opts?: RequestInit) => Promise<T>;
}

export interface AnotherDeviceOptions {
  shell?: AnotherDeviceShellLike;
  t?: Translator;
  baseOrigin?: string;
  defaultNote?: string;
  autoLoad?: boolean;
  onStatusChange?: (state: AnotherDeviceState) => void;
}

export type AnotherDeviceState =
  | { kind: "idle" }
  | { kind: "loading" }
  | { kind: "ready"; url: string; source: "invite" | "owner"; inviteId?: string }
  | { kind: "unauthorized"; status: 401 | 403; message: string }
  | { kind: "error"; message: string };

export interface AnotherDeviceHandle {
  element: HTMLElement;
  getState(): AnotherDeviceState;
  loadStatus(): Promise<void>;
  createInvite(note?: string): Promise<void>;
  revealOwnerLink(): Promise<void>;
  revoke(): Promise<void>;
  dispose(): void;
}

function extractHttpStatus(err: unknown): number | null {
  if (!err || typeof err !== "object") return null;
  const obj = err as { status?: unknown; statusCode?: unknown; message?: unknown };
  if (obj.status === 401 || obj.status === 403) return obj.status;
  if (obj.statusCode === 401 || obj.statusCode === 403) return obj.statusCode;
  if (typeof obj.message === "string") {
    if (/\b401\b/.test(obj.message) || /unauthorized/i.test(obj.message)) return 401;
    if (/\b403\b/.test(obj.message) || /forbidden/i.test(obj.message)) return 403;
  }
  return null;
}

async function requestJson<T>(
  shell: AnotherDeviceShellLike | undefined,
  path: string,
  opts?: RequestInit
): Promise<{ status: number; ok: boolean; data: T | null }> {
  if (!shell) return { status: 0, ok: false, data: null };
  if (typeof shell.fetchResponse === "function") {
    const res = await shell.fetchResponse(path, opts);
    if (!res.ok) return { status: res.status, ok: false, data: null };
    let data: T | null = null;
    if (typeof res.json === "function") {
      try {
        data = (await res.json()) as T;
      } catch {
        data = null;
      }
    }
    return { status: res.status, ok: true, data };
  }
  if (typeof shell.apiFetch === "function") {
    const data = await shell.apiFetch<T>(path, opts);
    return { status: 200, ok: true, data };
  }
  return { status: 0, ok: false, data: null };
}

function extractInviteIdFromUrl(url: string): string | undefined {
  const hashIdx = url.indexOf("#");
  if (hashIdx < 0) return undefined;
  const frag = url.slice(hashIdx + 1);
  const dotIdx = frag.indexOf(".");
  if (dotIdx <= 0) return undefined;
  const id = frag.slice(0, dotIdx).trim();
  return id && /^[a-zA-Z0-9_-]+$/.test(id) ? id : undefined;
}

export function createAnotherDeviceView(opts: AnotherDeviceOptions = {}): AnotherDeviceHandle {
  const t = opts.t ?? makeTranslator("en");
  let state: AnotherDeviceState = { kind: "idle" };
  let statusInfo: SignInStatusResponse | null = null;
  let copyMessage = "";
  let disposed = false;
  let revoking = "";

  const root = el("div", {
    className: "pg-cs-another-device",
    attrs: { "data-another-device": "" },
  });

  function setState(next: AnotherDeviceState) {
    state = next;
    root.setAttribute("data-another-device-state", next.kind);
    opts.onStatusChange?.(next);
    render();
  }

  function handleFailure(status: number, err?: unknown) {
    if (status === 401 || status === 403) {
      setState({
        kind: "unauthorized",
        status,
        message: t("authRequired"),
      });
      return;
    }
    const errStatus = extractHttpStatus(err);
    if (errStatus === 401 || errStatus === 403) {
      setState({
        kind: "unauthorized",
        status: errStatus,
        message: t("authRequired"),
      });
      return;
    }
    setState({
      kind: "error",
      message: err instanceof Error && err.message ? err.message : "Request failed.",
    });
  }

  async function loadStatus() {
    if (disposed || !opts.shell) return;
    try {
      const res = await requestJson<SignInStatusResponse>(opts.shell, "/api/signin");
      if (disposed) return;
      if (!res.ok) {
        handleFailure(res.status);
        return;
      }
      statusInfo = res.data;
      if (res.data && res.data.signedIn === false) {
        handleFailure(401);
        return;
      }
      render();
    } catch (err) {
      if (disposed) return;
      handleFailure(0, err);
    }
  }

  async function createInvite(note?: string) {
    if (disposed || !opts.shell) return;
    copyMessage = "";
    setState({ kind: "loading" });
    try {
      const res = await requestJson<InviteCreateResponse>(opts.shell, "/api/things/invites", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          role: "member",
          uses: "one",
          note: (note ?? opts.defaultNote ?? "Another device").trim().slice(0, 120),
          expires: 60 * 60 * 1000, // 1 hour one-time link
        }),
      });
      if (disposed) return;
      if (!res.ok) {
        handleFailure(res.status);
        return;
      }
      const rawUrl = res.data?.url ?? "";
      const safeUrl = validateSignInUrl(rawUrl, opts.baseOrigin);
      if (!safeUrl) {
        setState({ kind: "error", message: t("invalidLinkError") });
        return;
      }
      const inviteId = res.data?.id || extractInviteIdFromUrl(safeUrl);
      setState({ kind: "ready", url: safeUrl, source: "invite", inviteId });
    } catch (err) {
      if (disposed) return;
      handleFailure(0, err);
    }
  }

  async function revealOwnerLink() {
    if (disposed || !opts.shell) return;
    copyMessage = "";
    setState({ kind: "loading" });
    try {
      const res = await requestJson<SignInStatusResponse>(opts.shell, "/api/signin?reveal=1");
      if (disposed) return;
      if (!res.ok) {
        handleFailure(res.status);
        return;
      }
      const rawUrl = res.data?.ownerLink ?? "";
      const safeUrl = validateSignInUrl(rawUrl, opts.baseOrigin);
      if (!safeUrl) {
        setState({ kind: "error", message: t("invalidLinkError") });
        return;
      }
      setState({ kind: "ready", url: safeUrl, source: "owner" });
    } catch (err) {
      if (disposed) return;
      handleFailure(0, err);
    }
  }

  async function revoke() {
    if (disposed || !opts.shell || state.kind !== "ready" || state.source !== "invite" || !state.inviteId) return;
    const id = state.inviteId;
    if (revoking === id) return;
    revoking = id;
    // The answer is about this link: a newer one, or its creation, stays.
    const shown = () => !disposed && state.kind === "ready" && state.inviteId === id;
    try {
      const res = await requestJson<{ ok?: boolean }>(
        opts.shell,
        `/api/things/invites/${encodeURIComponent(id)}`,
        { method: "DELETE" }
      );
      if (!shown()) return;
      if (!res.ok) {
        handleFailure(res.status);
        return;
      }
      copyMessage = "";
      setState({ kind: "idle" });
    } catch (err) {
      if (shown()) handleFailure(0, err);
    } finally {
      if (revoking === id) revoking = "";
    }
  }

  async function copyUrl(url: string) {
    try {
      if (typeof navigator !== "undefined" && navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(url);
        copyMessage = t("copied");
      } else {
        copyMessage = t("copyFailed");
      }
    } catch {
      copyMessage = t("copyFailed");
    }
    render();
  }

  function render() {
    const nodes: HTMLElement[] = [];
    nodes.push(el("p", { className: "pg-cs-empty-desc", text: t("oneTimeLinkHint") }));

    const actions = el("div", { className: "pg-cs-prefs" });
    const isUnauthorized = state.kind === "unauthorized";
    const isLoading = state.kind === "loading";

    const createBtn = el("button", {
      className: "pg-cs-icon-btn pg-cs-btn-primary",
      text: isLoading ? t("creatingLink") : t("createOneTimeLink"),
      attrs: {
        type: "button",
        disabled: isLoading || isUnauthorized ? true : undefined,
        "data-another-device-create": "",
      },
    });
    createBtn.addEventListener("click", () => {
      void createInvite();
    });
    actions.appendChild(createBtn);

    if (statusInfo?.hasOwnerLink && !isUnauthorized) {
      const revealBtn = el("button", {
        className: "pg-cs-icon-btn",
        text: t("revealOwnerLink"),
        attrs: {
          type: "button",
          disabled: isLoading ? true : undefined,
          "data-another-device-reveal-owner": "",
        },
      });
      revealBtn.addEventListener("click", () => {
        void revealOwnerLink();
      });
      actions.appendChild(revealBtn);
    }
    nodes.push(actions);

    if (state.kind === "unauthorized") {
      nodes.push(
        el("p", {
          className: "pg-cs-error-line",
          text: state.message,
          attrs: {
            role: "alert",
            "data-another-device-auth-error": String(state.status),
          },
        })
      );
    } else if (state.kind === "error") {
      nodes.push(
        el("p", {
          className: "pg-cs-error-line",
          text: state.message,
          attrs: { role: "alert", "data-another-device-error": "" },
        })
      );
    } else if (state.kind === "ready") {
      const box = el("div", {
        className: "pg-cs-link-box",
        attrs: { "data-another-device-link-box": state.source },
      });
      const link = el("a", {
        className: "pg-cs-link-value",
        text: state.url,
        attrs: {
          href: state.url,
          rel: "noopener noreferrer",
          "data-another-device-url": "",
        },
      });
      box.appendChild(link);

      const linkActions = el("div", { className: "pg-cs-prefs" });
      const copyBtn = el("button", {
        className: "pg-cs-icon-btn",
        text: t("copyLink"),
        attrs: { type: "button", "data-another-device-copy": "" },
      });
      copyBtn.addEventListener("click", () => {
        void copyUrl(state.url);
      });
      linkActions.appendChild(copyBtn);

      if (state.source === "invite" && state.inviteId) {
        const revokeBtn = el("button", {
          className: "pg-cs-icon-btn pg-cs-btn-danger",
          text: t("revokeLink"),
          attrs: { type: "button", "data-another-device-revoke": "" },
        });
        revokeBtn.addEventListener("click", () => {
          void revoke();
        });
        linkActions.appendChild(revokeBtn);
      }

      box.appendChild(linkActions);
      if (copyMessage) {
        box.appendChild(
          el("div", {
            className: "pg-cs-plugins-status",
            text: copyMessage,
            attrs: { "aria-live": "polite", "data-another-device-copy-status": "" },
          })
        );
      }
      nodes.push(box);
    }

    root.replaceChildren(...nodes);
  }

  render();
  if (opts.autoLoad !== false && opts.shell) {
    void loadStatus();
  }

  return {
    element: root,
    getState: () => state,
    loadStatus,
    createInvite,
    revealOwnerLink,
    revoke,
    dispose() {
      disposed = true;
      state = { kind: "idle" };
      root.replaceChildren();
    },
  };
}
