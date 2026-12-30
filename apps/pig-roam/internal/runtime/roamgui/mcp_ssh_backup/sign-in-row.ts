// Pure DOM port of apps/p4/plugins/mcp/sign-in-row.tsx.
// Renders the Sign in / Sign in again row for an HTTP/SSE MCP server requiring auth.
// Strict #30 CSP: zero inline style attributes, zero HTML string sinks.

import { mcpMessages } from "./messages.ts";
import { btn, el, errorMessageOf, replaceAll } from "./types.ts";

export type SignInAsk = "ask" | "again" | "none";

export interface SignInRowOptions {
  readonly name: string;
  readonly signIn: Exclude<SignInAsk, "none">;
  readonly target?: string;
  readonly disabled?: boolean;
  readonly onStart?: (method: string) => Promise<string | void> | string | void;
  readonly onFinish?: (attempt: string) => Promise<void> | void;
  readonly onSignOut?: () => Promise<void> | void;
}

/**
 * Renders an inline MCP sign-in action row with optional finish/error states.
 * Never embeds credentials or redirects to unsafe URLs.
 */
export function renderSignInRow(container: HTMLElement, opts: SignInRowOptions): () => void {
  let pending = false;
  let error = "";
  let attemptId: string | null = null;

  const root = el("div", "pmsb-list");
  root.setAttribute("data-mcp-sign-in", opts.signIn);
  if (opts.target) root.setAttribute("data-mcp-sign-in-target", opts.target);

  const row = el("div", "pmsb-list-item");
  const main = el("div", "pmsb-list-item-main");
  const actions = el("div", "pmsb-actions");
  const errEl = el("p", "pmsb-error", "");
  errEl.setAttribute("role", "alert");
  errEl.hidden = true;

  const label = opts.signIn === "ask" ? mcpMessages.signInAction : mcpMessages.signInAgainAction;

  const paint = () => {
    const labelText = attemptId ? `${label} (in progress)` : label;
    replaceAll(
      main,
      el("span", "pmsb-list-item-name", opts.name),
      el("span", "pmsb-muted", labelText),
    );

    const btns: Node[] = [];
    if (opts.onStart) {
      btns.push(
        btn(
          pending ? "Working…" : label,
          "pmsb-btn pmsb-btn-primary",
          async () => {
            if (pending) return;
            pending = true;
            error = "";
            paint();
            try {
              const method = typeof location !== "undefined" && location.protocol === "https:" ? "oauth" : "oauth";
              const res = await opts.onStart!(method);
              if (typeof res === "string" && res.trim()) {
                attemptId = res.trim();
                if (opts.onFinish) {
                  await opts.onFinish(attemptId);
                }
              }
            } catch (err) {
              error = errorMessageOf(err, "Sign-in failed.");
            } finally {
              pending = false;
              paint();
            }
          },
          { disabled: Boolean(opts.disabled || pending), attrs: { "data-mcp-sign-in-btn": opts.signIn } },
        ),
      );
    }
    if (opts.signIn === "again" && opts.onSignOut) {
      btns.push(
        btn(
          mcpMessages.signOut,
          "pmsb-btn",
          async () => {
            if (pending) return;
            pending = true;
            error = "";
            paint();
            try {
              await opts.onSignOut!();
              attemptId = null;
            } catch (err) {
              error = errorMessageOf(err, "Sign-out failed.");
            } finally {
              pending = false;
              paint();
            }
          },
          { disabled: Boolean(opts.disabled || pending), attrs: { "data-mcp-sign-out": "" } },
        ),
      );
    }
    replaceAll(actions, ...btns);

    errEl.hidden = !error;
    errEl.textContent = error;
  };

  row.append(main, actions);
  root.append(row, errEl);
  replaceAll(container, root);
  paint();

  return () => root.remove();
}
