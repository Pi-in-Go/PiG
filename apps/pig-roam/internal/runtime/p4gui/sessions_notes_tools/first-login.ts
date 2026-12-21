// Port of apps/p4/plugins/sessions/first-login.tsx.
// Renders the first-login ask when no model provider reaches a new session:
// - while loading (`!complete`): hidden
// - once a provider is configured (`providers.length > 0`): only `importCard` (if provided)
// - no providers + `!canMakeProvider`: member notice
// - no providers + `canMakeProvider`: owner "Log in to a provider" card with Sign in button

import { btn, el, MSG } from "./types.ts";

export interface FirstLoginOptions {
  readonly complete: boolean;
  readonly providers: readonly unknown[] | undefined;
  readonly canMakeProvider: boolean;
  readonly onSignIn?: () => void;
  readonly importCard?: HTMLElement | null;
}

export function FirstLogin(opts: FirstLoginOptions): HTMLElement {
  const wrap = el("div", "snt-first-login-slot");

  if (!opts.complete || opts.providers === undefined) {
    wrap.hidden = true;
    return wrap;
  }

  if (opts.providers.length > 0) {
    if (opts.importCard) {
      wrap.appendChild(opts.importCard);
    } else {
      wrap.hidden = true;
    }
    return wrap;
  }

  if (!opts.canMakeProvider) {
    const empty = el("div", "snt-empty-state", undefined, {
      "data-sessions-first-login": "member",
    });
    empty.appendChild(el("p", "snt-muted", MSG.noModelMember));
    wrap.appendChild(empty);
    return wrap;
  }

  const area = el("section", "snt-first-login-area", undefined, {
    "data-sessions-first-login": "owner",
  });
  const intro = el("div", "snt-stack-sm");
  intro.append(
    el("h2", "snt-heading", MSG.loginTitle),
    el("p", "snt-muted", MSG.noModelYet),
  );

  const ways = el("div", "snt-first-login-ways");
  const signInCard = el("div", "snt-card", undefined, {
    "data-sessions-first-login-way": "sign-in",
  });
  signInCard.append(
    el("h3", "snt-subheading", MSG.waySignIn),
    el("p", "snt-muted", MSG.waySignInWhy),
    btn(MSG.signIn, "snt-btn snt-btn-primary", () => opts.onSignIn?.(), {
      "data-sessions-sign-in": "",
    }),
  );
  ways.appendChild(signInCard);
  if (opts.importCard) ways.appendChild(opts.importCard);

  area.append(intro, ways);
  wrap.appendChild(area);
  return wrap;
}
