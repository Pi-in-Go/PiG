// Faithful pure-DOM port of upstream v1.10.0 apps/p4/plugins/auth/sign-in-form.tsx
// plus signed-in session management over GET/DELETE /api/me/sign-ins.

import type { AuthProvidersApi } from "./api_client.ts";
import { authMessages } from "./messages.ts";
import { actionRow, confirmSheet, errorLine, ICONS, lineIcon, rowHeading, rowList, rowNote } from "./setup_rows.ts";
import {
  btn,
  el,
  errorTextOf,
  focusWithin,
  isAuthRefusal,
  refocus,
  replaceAll,
  safeExternalUrl,
  type MySignInItem,
} from "./types.ts";

export interface SignInMethod {
  readonly method: string;
  readonly label: string;
}

export interface SignInFlow {
  readonly flow: string;
  readonly methods: readonly SignInMethod[];
}

export type SignInNotice =
  | {
      readonly type: "info";
      readonly message: string;
      readonly links?: ReadonlyArray<{ readonly url: string; readonly label?: string }>;
    }
  | {
      readonly type: "auth_url";
      readonly url: string;
      readonly instructions?: string;
    }
  | {
      readonly type: "device_code";
      readonly userCode: string;
      readonly verificationUri: string;
    }
  | {
      readonly type: "progress";
      readonly message: string;
    };

export type SignInPrompt =
  | {
      readonly prompt: string;
      readonly type: "select";
      readonly message: string;
      readonly options: ReadonlyArray<{ readonly option: string; readonly label: string; readonly description?: string }>;
    }
  | {
      readonly prompt: string;
      readonly type: "text" | "secret" | "code" | "manual_code";
      readonly message: string;
      readonly placeholder?: string;
    };

export interface SignInAttempt {
  readonly attempt: string;
  readonly flow: string;
  readonly method: string;
  readonly thing?: string | null;
  readonly status: "working" | "done" | "ended";
  readonly notices: readonly SignInNotice[];
  readonly prompt: SignInPrompt | null;
  readonly message?: string;
}

export interface SignInFormOptions {
  readonly flow: string;
  readonly name: string;
  readonly flows?: readonly SignInFlow[];
  readonly attempt?: SignInAttempt | null;
  readonly forThing?: { readonly thing: string; readonly methods?: readonly string[] };
  readonly onStart?: (flow: string, method: string) => void | Promise<void>;
  readonly onAnswer?: (prompt: string, value: string) => void | Promise<void>;
  readonly onCancel?: (attemptId: string) => void | Promise<void>;
  readonly onDone?: (attemptId: string) => void;
  readonly onUndone?: () => void;
  readonly onCopy?: (value: string) => void | Promise<void>;
}

/** Whether `question` repeats `note` (same opening clause before punctuation, case-insensitive). */
export function repeats(note: string, question: string): boolean {
  const opening = (said: string) =>
    String(said ?? "")
      .toLowerCase()
      .split(/[.,:;!?]/)[0]
      ?.trim() ?? "";
  const first = opening(note);
  return first !== "" && first === opening(question);
}

function stepsOf(notice: SignInNotice): number {
  return notice.type === "auth_url" ? 1 : notice.type === "device_code" ? 2 : 0;
}

function makeStepLink(
  stepNumber: number,
  label: string,
  rawUrl: string,
  dataAttr: string,
): HTMLLIElement {
  const li = el("li", "gap-step-item");
  const safe = safeExternalUrl(rawUrl);
  if (!safe) {
    const blocked = el("div", "gap-step-blocked");
    blocked.setAttribute(dataAttr, "blocked");
    const num = el("span", "gap-step-number", String(stepNumber));
    const msg = el("span", "gap-error", `${label} — ${authMessages.unsafeLinkBlocked}`);
    blocked.append(num, msg);
    li.appendChild(blocked);
    return li;
  }
  const anchor = el("a", "gap-step-link");
  anchor.href = safe;
  anchor.target = "_blank";
  anchor.rel = "noopener noreferrer";
  anchor.setAttribute(dataAttr, "");
  const num = el("span", "gap-step-number", String(stepNumber));
  const textSpan = el("span", "gap-step-label", `${label} `);
  const arrow = el("span", "gap-step-out", "↗");
  arrow.setAttribute("aria-hidden", "true");
  textSpan.appendChild(arrow);
  anchor.append(num, textSpan);
  li.appendChild(anchor);
  return li;
}

function makeNoteRow(text: string): HTMLLIElement {
  const li = el("li", "gap-step-note");
  li.appendChild(el("span", "gap-muted", text));
  return li;
}

// The controls of the form that a render replaces with an equal one.
const FOCUS_ATTRS = [
  "data-providers-prompt",
  "data-providers-show",
  "data-providers-submit",
  "data-providers-option",
  "data-providers-method-item",
  "data-providers-copy",
  "data-providers-open",
  "data-providers-verify",
  "data-providers-retry",
  "data-providers-cancel",
];

export interface SignInFormController {
  update(patch: Partial<Pick<SignInFormOptions, "flows" | "attempt">>): void;
  dispose(): void;
}

/**
 * Renders the shared sign-in form (method picker, numbered notices, prompts, error/retry).
 * Leaving while an attempt is running calls `onCancel`.
 */
export function renderSignInForm(container: HTMLElement, opts: SignInFormOptions): SignInFormController {
  let flows = opts.flows;
  let attempt = opts.attempt;
  let selectedMethod: string | undefined;
  let actionError = "";
  let handedId: string | undefined;
  let disposed = false;
  const cancelledAttempts = new Set<string>();
  // The question being answered and the method being started: a second press does nothing.
  let answering: string | undefined;
  let starting: string | undefined;
  // The mounted field of the current question. It outlives a render, with what was typed in it.
  let promptRow: { readonly key: string; readonly li: HTMLLIElement; readonly step: HTMLElement; readonly input: HTMLElement } | null = null;

  const getMine = (): SignInAttempt | undefined => {
    if (!attempt) return undefined;
    const expectedThing = opts.forThing?.thing ?? null;
    const actualThing = attempt.thing ?? null;
    if (attempt.flow !== opts.flow || actualThing !== expectedThing) return undefined;
    return attempt;
  };

  const getMethods = (): readonly SignInMethod[] | undefined => {
    if (!flows) return undefined;
    const found = flows.find((f) => f.flow === opts.flow);
    if (!found) return undefined;
    if (opts.forThing?.methods) {
      return found.methods.filter((m) => opts.forThing!.methods!.includes(m.method));
    }
    return found.methods;
  };

  const notifyDone = () => {
    const mine = getMine();
    const methods = getMethods();
    const chosen = selectedMethod ?? mine?.method ?? methods?.[0]?.method;
    const finished = mine?.status === "done" && mine.method === chosen ? mine.attempt : undefined;
    if (handedId === finished) return;
    handedId = finished;
    if (finished === undefined) opts.onUndone?.();
    else opts.onDone?.(finished);
  };

  const runAction = async (fn: () => void | Promise<void>) => {
    actionError = "";
    try {
      await fn();
    } catch (err) {
      actionError = errorTextOf(err, authMessages.failed);
      if (!disposed) render();
    }
  };

  const startMethod = (methodId: string) => {
    if (starting === methodId) return;
    selectedMethod = methodId;
    if (opts.onStart) {
      starting = methodId;
      void runAction(() => opts.onStart!(opts.flow, methodId)).finally(() => {
        if (starting === methodId) starting = undefined;
      });
    }
    render();
  };

  const answer = (promptId: string, value: string) => {
    const key = `${getMine()?.attempt}|${promptId}`;
    if (!opts.onAnswer || answering === key) return;
    answering = key;
    void runAction(() => opts.onAnswer!(promptId, value)).finally(() => {
      if (answering === key) answering = undefined;
    });
  };

  const renderPromptRows = (list: HTMLUListElement, prompt: SignInPrompt, stepNum: number) => {
    if (prompt.type === "select") {
      list.appendChild(makeNoteRow(prompt.message));
      for (const opt of prompt.options) {
        const li = el("li", "gap-row");
        const rowBtn = btn(opt.label, "gap-row-btn", () => {
          answer(prompt.prompt, opt.option);
        });
        rowBtn.setAttribute("data-providers-option", opt.option);
        li.appendChild(rowBtn);
        if (opt.description) li.appendChild(el("span", "gap-muted", opt.description));
        list.appendChild(li);
      }
      return;
    }

    const key = JSON.stringify([getMine()?.attempt, prompt]);
    if (promptRow?.key === key) {
      promptRow.step.textContent = String(stepNum);
      list.appendChild(promptRow.li);
      return;
    }
    const isSecret = prompt.type === "secret";
    let revealed = false;

    const li = el("li", "gap-prompt-row");
    li.setAttribute("data-providers-question", prompt.type);

    const numSpan = el("span", "gap-step-number", String(stepNum));
    const form = el("form", "gap-prompt-form");
    const msg = el("label", "gap-prompt-message", prompt.message);
    const field = el("div", "gap-prompt-field");
    const input = el("input", "gap-input");
    input.type = isSecret ? "password" : "text";
    input.autocomplete = "off";
    if (prompt.placeholder) input.placeholder = prompt.placeholder;
    input.setAttribute("aria-label", prompt.message);
    input.setAttribute("data-providers-prompt", prompt.type);
    field.appendChild(input);

    if (isSecret) {
      const toggle = btn(authMessages.show, "gap-btn gap-btn-quiet", () => {
        revealed = !revealed;
        input.type = revealed ? "text" : "password";
        toggle.textContent = revealed ? authMessages.hide : authMessages.show;
      });
      toggle.setAttribute("data-providers-show", "");
      field.appendChild(toggle);
    }

    const inlineErr = el("div", "gap-error");
    inlineErr.hidden = true;
    inlineErr.setAttribute("data-providers-prompt-error", "");

    const submit = el("button", "gap-btn gap-btn-secondary", authMessages.submit);
    submit.type = "submit";
    submit.setAttribute("data-providers-submit", "");

    const syncDisabled = () => {
      submit.disabled = isSecret && input.value.length === 0;
    };
    syncDisabled();
    input.addEventListener("input", () => {
      inlineErr.hidden = true;
      inlineErr.textContent = "";
      syncDisabled();
    });

    form.addEventListener("submit", (ev) => {
      ev.preventDefault();
      if (isSecret && input.value.length === 0) {
        inlineErr.textContent = authMessages.secretRequired;
        inlineErr.hidden = false;
        return;
      }
      answer(prompt.prompt, input.value);
    });

    form.append(msg, field, inlineErr, submit);
    li.append(numSpan, form);
    list.appendChild(li);
    promptRow = { key, li, step: numSpan, input };
  };

  const render = () => {
    const methods = getMethods();
    if (!methods) {
      const msg = el("p", "gap-muted", flows === undefined ? authMessages.working : authMessages.noSignIn);
      msg.setAttribute("data-providers-sign-in-empty", "");
      replaceAll(container, msg);
      return;
    }

    const mine = getMine();
    const chosen = selectedMethod ?? mine?.method ?? methods[0]?.method;

    // Read before the kept field moves into the new form: a moved element loses the focus.
    const hadFocus = focusWithin(container);
    const root = el("div", "gap-sign-in-form");
    root.setAttribute("data-providers-sign-in", opts.flow);

    if (methods.length > 1 && chosen !== undefined) {
      const choiceList = el("ul", "gap-choice-list");
      for (const m of methods) {
        const li = el("li", "gap-choice-item");
        const active = m.method === chosen;
        const b = btn(active ? `✓ ${m.label}` : m.label, active ? "gap-choice-btn gap-choice-active" : "gap-choice-btn", () => {
          if (m.method !== chosen) startMethod(m.method);
        });
        b.setAttribute("data-providers-method-item", m.method);
        b.setAttribute("aria-pressed", String(active));
        li.appendChild(b);
        choiceList.appendChild(li);
      }
      root.appendChild(choiceList);
    }

    if (mine && mine.method === chosen) {
      const wrap = el("div", "gap-attempt");
      wrap.setAttribute("data-providers-attempt", mine.status);
      const list = el("ul", "gap-row-list");
      const asking = mine.status === "working" ? mine.prompt : null;
      let nextStep = 1;

      for (const notice of mine.notices) {
        const first = nextStep;
        nextStep += stepsOf(notice);
        if (notice.type === "info") {
          if (asking && repeats(notice.message, asking.message)) continue;
          const li = el("li", "gap-step-note");
          li.appendChild(el("span", "gap-muted", notice.message));
          if (notice.links) {
            for (const link of notice.links) {
              const safe = safeExternalUrl(link.url);
              if (safe) {
                const a = el("a", "gap-inline-link", link.label || safe);
                a.href = safe;
                a.target = "_blank";
                a.rel = "noopener noreferrer";
                li.append(" ", a);
              } else {
                li.append(" ", el("span", "gap-error", `[${authMessages.unsafeLinkBlocked}]`));
              }
            }
          }
          list.appendChild(li);
        } else if (notice.type === "auth_url") {
          list.appendChild(makeStepLink(first, authMessages.openProvider(opts.name), notice.url, "data-providers-open"));
          if (notice.instructions && !(asking && repeats(notice.instructions, asking.message))) {
            list.appendChild(makeNoteRow(notice.instructions));
          }
        } else if (notice.type === "device_code") {
          const codeLi = el("li", "gap-device-row");
          const num = el("span", "gap-step-number", String(first));
          const code = el("code", "gap-device-code", notice.userCode);
          code.setAttribute("data-providers-device-code", "");
          const copyBtn = btn(authMessages.copy, "gap-btn gap-btn-quiet", () => {
            if (opts.onCopy) {
              void opts.onCopy(notice.userCode);
            } else if (typeof navigator !== "undefined" && navigator.clipboard?.writeText) {
              void navigator.clipboard.writeText(notice.userCode).catch(() => undefined);
            }
            copyBtn.textContent = authMessages.copied;
          });
          copyBtn.setAttribute("aria-label", authMessages.copy);
          copyBtn.setAttribute("data-providers-copy", "");
          codeLi.append(num, code, copyBtn);
          list.appendChild(codeLi);
          list.appendChild(
            makeStepLink(first + 1, authMessages.openProvider(opts.name), notice.verificationUri, "data-providers-verify"),
          );
        } else if (notice.type === "progress") {
          list.appendChild(makeNoteRow(notice.message));
        }
      }

      if (asking) {
        renderPromptRows(list, asking, nextStep);
      }

      if (mine.status === "ended") {
        const errLi = el("li", "gap-step-note");
        errLi.appendChild(el("span", "gap-error", mine.message || authMessages.failed));
        list.appendChild(errLi);
        const retryLi = el("li", "gap-row");
        const retryBtn = btn(authMessages.tryAgain, "gap-btn gap-btn-secondary", () => startMethod(mine.method));
        retryBtn.setAttribute("data-providers-retry", "");
        retryLi.appendChild(retryBtn);
        list.appendChild(retryLi);
      }

      wrap.appendChild(list);

      const lastNotice = mine.notices[mine.notices.length - 1];
      if (mine.status === "working" && !asking && lastNotice?.type !== "progress") {
        wrap.appendChild(el("p", "gap-muted", authMessages.working));
      }
      if (mine.status === "working" && opts.onCancel) {
        const actions = el("div", "gap-actions");
        const cancelBtn = btn(authMessages.cancel, "gap-btn gap-btn-quiet", () => {
          cancelledAttempts.add(mine.attempt);
          void runAction(async () => {
            try {
              await opts.onCancel!(mine.attempt);
            } catch (err) {
              cancelledAttempts.delete(mine.attempt);
              throw err;
            }
          });
        });
        cancelBtn.setAttribute("data-providers-cancel", "");
        actions.appendChild(cancelBtn);
        wrap.appendChild(actions);
      }
      if (mine.status === "done") {
        const doneEl = el("p", "gap-ok", authMessages.done);
        doneEl.setAttribute("data-providers-done", "");
        wrap.appendChild(doneEl);
      }
      root.appendChild(wrap);
    }

    if (actionError) {
      const errEl = el("p", "gap-error", actionError);
      errEl.setAttribute("data-providers-action-error", "");
      root.appendChild(errEl);
    }

    replaceAll(container, root);
    if (hadFocus && !focusWithin(container)) {
      hadFocus.focus(); // Still mounted when it belongs to the kept field.
      if (focusWithin(container)) {
        // Kept.
      } else if (!refocus(container, hadFocus, FOCUS_ATTRS)) {
        // Its control is gone: go to the question asked now, or stay at the form.
        const input = container.querySelector("[data-providers-prompt]") as HTMLElement | null;
        root.tabIndex = -1;
        (input ?? root).focus();
      }
    }
    notifyDone();
  };

  render();

  return {
    update(patch) {
      if ("flows" in patch) flows = patch.flows;
      if ("attempt" in patch) attempt = patch.attempt;
      if (!disposed) render();
    },
    dispose() {
      disposed = true;
      const mine = getMine();
      if (mine?.status === "working" && opts.onCancel && !cancelledAttempts.has(mine.attempt)) {
        cancelledAttempts.add(mine.attempt);
        void Promise.resolve(opts.onCancel(mine.attempt)).catch(() => undefined);
      }
    },
  };
}

/**
 * Renders the caller's own sign-ins list over GET/DELETE /api/me/sign-ins.
 * Fails closed on 401/403 (clears rows immediately and renders auth denial notice).
 */
/** Every browser and device signed in as this person (upstream chrome/me-sign-ins.tsx). */
export function renderMySignInsPanel(container: HTMLElement, api: AuthProvidersApi): () => void {
  const t = authMessages;
  let rows: readonly MySignInItem[] = [];
  let ownSignIn = "";
  let loading = true;
  let errorMsg = "";
  let authDenied = false;
  let statusMsg = "";
  let next = "";
  let disposed = false;
  let asking: { close(): void } | undefined;
  const revoking = new Set<string>();

  const time = (at: number) => new Date(at).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
  const day = (at: number) => new Date(at).toLocaleDateString(undefined, { dateStyle: "medium" });
  const nameOf = (row: MySignInItem) => row.label || t.aBrowser;

  const signInRow = (row: MySignInItem, own: boolean): HTMLElement => {
    const li = el("div", "gap-line");
    li.setAttribute("data-sign-in-id", row.id);
    const info = el("span", "gap-line-label");
    const via = row.via || row.provider;
    const facts = [
      ...(own || !row.lastUsed ? [] : [t.lastUsed(time(row.lastUsed))]),
      ...(row.created ? [via ? t.signedInWith(day(row.created), via) : t.signedIn(day(row.created))] : []),
    ];
    info.append(el("span", "", nameOf(row)), el("span", "gap-line-description", facts.join(" · ")));
    li.append(info);
    // This browser signs out by the page's own Sign out.
    if (own) return li;
    const out = btn("", "gap-icon-btn", () => {
      asking = confirmSheet({
        title: t.signOutOfAsk(nameOf(row)),
        text: t.signOutOfWhat(time(row.lastUsed)),
        act: t.signOut,
        attrs: { "data-sign-in-revoke-confirm": row.id },
        run: async () => void revoke(row),
      });
    });
    out.append(lineIcon(ICONS.signOut));
    out.title = t.signOutOf(nameOf(row));
    out.setAttribute("aria-label", out.title);
    out.setAttribute("data-sign-in-revoke", row.id);
    out.disabled = revoking.has(row.id);
    li.append(out);
    return li;
  };

  const paint = () => {
    if (disposed) return;
    const root = el("div", "gap-section gap-page");
    root.setAttribute("data-auth-sign-ins", "");
    if (loading && !rows.length) {
      root.append(rowNote(t.working));
    } else if (authDenied) {
      const denied = errorLine(errorMsg || t.authDenied);
      denied.setAttribute("data-auth-denied", "");
      root.append(denied);
    } else {
      if (errorMsg) {
        const line = errorLine(errorMsg);
        line.setAttribute("data-auth-error", "");
        root.append(line);
      }
      const here = rows.find((row) => row.id === ownSignIn);
      const others = rows.filter((row) => row !== here);
      if (rows.length) root.append(rowNote(t.signInsHint));
      if (here) root.append(rowHeading(t.thisBrowser), rowList(signInRow(here, true)));
      if (rows.length || !errorMsg) {
        root.append(rowHeading(t.otherSignIns), others.length ? rowList(...others.map((row) => signInRow(row, false))) : rowNote(t.noSignIns));
      }
      if (next) root.append(actionRow({ label: t.loadMore, disabled: loading, onChoose: () => void load(), attrs: { "data-sign-ins-more": "" } }));
    }
    const status = el("p", "gap-visually-hidden", statusMsg);
    status.setAttribute("role", "status");
    root.append(status);
    replaceAll(container, root);
  };

  const load = async () => {
    loading = true;
    errorMsg = "";
    statusMsg = "";
    paint();
    try {
      const page = await api.listMySignIns(50, next || undefined);
      if (disposed) return;
      rows = [...rows, ...(Array.isArray(page?.rows) ? page.rows : [])];
      ownSignIn = page?.ownSignIn || ownSignIn;
      next = page?.moreAfter ? page.next || "" : "";
      authDenied = false;
    } catch (err) {
      if (disposed) return;
      authDenied = isAuthRefusal(err);
      if (authDenied) rows = [];
      errorMsg = errorTextOf(err, t.failed);
    } finally {
      loading = false;
      paint();
    }
  };

  const revoke = async (row: MySignInItem) => {
    const { id } = row;
    if (revoking.has(id)) return;
    revoking.add(id);
    errorMsg = "";
    statusMsg = "";
    paint();
    let after = id;
    try {
      await api.revokeMySignIn(id);
      if (disposed) return;
      statusMsg = t.signedOut(nameOf(row));
      const at = rows.findIndex((each) => each.id === id);
      rows = rows.filter((each) => each.id !== id);
      after = rows.slice(at).find((each) => each.id !== ownSignIn)?.id ?? "";
    } catch (err) {
      if (disposed) return;
      if (isAuthRefusal(err)) {
        rows = [];
        ownSignIn = "";
        authDenied = true;
      }
      errorMsg = errorTextOf(err, t.failed);
    } finally {
      revoking.delete(id);
      paint();
      // The row that had the focus may be gone: the next one takes it.
      if (!disposed) {
        const buttons = Array.from(container.querySelectorAll<HTMLElement>("[data-sign-in-revoke]"));
        buttons.find((each) => each.getAttribute("data-sign-in-revoke") === after)?.focus();
      }
    }
  };

  void load();
  return () => {
    disposed = true;
    asking?.close();
  };
}
