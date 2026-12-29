// SPDX-License-Identifier: MIT
// Port of apps/p4/plugins/home/provider-choice.tsx (a provider's row or card) over apps/p4/plugins/auth/sign-in-press.tsx
// (its sign-in): pressed, a provider with one way to sign in starts it, and one with several opens them inside its row,
// one row's at most. While it waits, the row says so beside Cancel; under it stands only what needs the person there: a
// key asked, a device code, an end with Try again. The provider's page opens in a tab the press itself opened.

import { providerMark } from "./provider_mark.ts";
import { onboardingMessages } from "./messages.ts";
import { btn, el, errorTextOf, httpStatusOf, replaceAll, safeExternalUrl, type ShellLike } from "./types.ts";

export interface SignInMethod {
  readonly method: string;
  readonly label: string;
}

interface Notice {
  readonly type: string;
  readonly message?: string;
  readonly links?: readonly { readonly url: string; readonly label?: string }[];
  readonly url?: string;
  readonly userCode?: string;
  readonly verificationUri?: string;
}

interface Prompt {
  readonly prompt: string;
  readonly type: string;
  readonly message: string;
  readonly placeholder?: string;
  readonly options?: readonly { readonly option: string; readonly label: string; readonly description?: string }[];
}

interface Attempt {
  readonly attempt: string;
  readonly method: string;
  readonly status: "working" | "done" | "ended";
  readonly notices: readonly Notice[];
  readonly prompt: Prompt | null;
  readonly message?: string;
}

/** The rows that fold each other: the one whose ways are open. */
export interface OpenWays {
  fold?: () => void;
}

export interface SignInPressOptions {
  readonly id: string;
  readonly name: string;
  readonly methods: readonly SignInMethod[];
  /** Signed in already, though no model came of it. */
  readonly signedIn?: boolean;
  /** The provider's own sign-in is its page in a tab, not a code. */
  readonly opensTab: boolean;
  /** A featured provider's card: one line, which says how the sign-in stands in the name's place. */
  readonly card?: boolean;
  readonly shell: Pick<ShellLike, "apiFetch">;
  readonly ways: OpenWays;
  readonly icon: (name: "chevron" | "check") => Node;
  readonly onDone: () => void;
  /** Milliseconds between two reads of a sign-in under way. */
  readonly every?: number;
}

export interface SignInPress {
  readonly element: HTMLElement;
  /** Ends what is under way: a sign-in still waiting is cancelled. */
  dispose(): void;
}

const text = onboardingMessages.home;
/** The way a sign-in goes unless the person takes another: the provider's page in this browser. */
const DEFAULT_WAY = "browser";
const MAX_DELAY_MS = 15_000;

export function signInPress(opts: SignInPressOptions): SignInPress {
  const { id, name, methods, ways, icon } = opts;
  const root = el("div", "rh-provider");
  root.dataset.homeSignIn = id;
  const card = el("div", "rh-card");
  const steps = el("div", "rh-steps");
  root.append(card, steps);

  let state: "rest" | "choosing" | "waiting" | "done" = "rest";
  let attempt: Attempt | undefined;
  let error = "";
  let busy = false;
  let helping = false;
  let disposed = false;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let failures = 0;
  // A later start, cancel or answer makes what an earlier one still brings void.
  let turn = 0;
  let tab: Window | undefined;
  let tabRefused = false;
  /** The way the sign-in takes where its flow offers several, and the other ones it offered. */
  let way = DEFAULT_WAY;
  let others: NonNullable<Prompt["options"]> = [];
  let answered = "";
  // The field of the question asked now outlives a drawing, with what is typed in it.
  let field: { readonly prompt: string; readonly node: HTMLElement; readonly input: HTMLInputElement } | undefined;

  const call = async <T>(path: string, init?: RequestInit): Promise<T> => {
    if (!opts.shell.apiFetch) throw new Error("API client unavailable");
    return opts.shell.apiFetch<T>(path, init);
  };
  const headers = { "Content-Type": "application/json" };

  function dropTab(): void {
    tab?.close();
    tab = undefined;
  }

  /** Opens the provider's tab in the press itself: a popup blocker allows only that. */
  function openTab(method: string): void {
    dropTab();
    tabRefused = false;
    if (!opts.opensTab || method !== "oauth" || way !== DEFAULT_WAY) return;
    tab = window.open?.("about:blank", "_blank") ?? undefined;
    if (tab) tab.opener = null; // The provider's page gets no handle on this one.
    else tabRefused = true;
  }

  function start(method: string, by = DEFAULT_WAY): void {
    if (busy) return;
    // The press takes the focus where a browser's click gives a button none, or a script pressed it.
    if (!focusHere()) root.querySelector<HTMLElement>("[data-roam-action]")?.focus();
    const mine = ++turn;
    way = by;
    others = [];
    clearTimeout(timer);
    if (state === "waiting") attempt = undefined;
    busy = true;
    error = "";
    helping = false;
    openTab(method);
    draw();
    void call<Attempt>("/api/providers/oauth/start", { method: "POST", headers, body: JSON.stringify({ provider: id, method }) }).then(
      (next) => {
        if (disposed || mine !== turn) return void end(next.attempt);
        busy = false;
        show(next);
      },
      (err) => {
        if (disposed || mine !== turn) return;
        busy = false;
        dropTab();
        error = errorTextOf(err, text.signInFailed);
        if (state === "waiting") set("rest");
        else draw();
      },
    );
  }

  const end = (which: string) => call(`/api/providers/oauth/attempts/${encodeURIComponent(which)}`, { method: "DELETE" }).catch(() => undefined);

  function cancel(): void {
    turn++;
    clearTimeout(timer);
    dropTab();
    busy = false;
    if (attempt?.status === "working") void end(attempt.attempt);
    attempt = undefined;
    error = "";
    set("rest", true);
  }

  function answer(prompt: string, value: string): void {
    if (busy || !attempt) return;
    const mine = ++turn;
    clearTimeout(timer);
    busy = true;
    error = "";
    draw();
    void call<Attempt>(`/api/providers/oauth/attempts/${encodeURIComponent(attempt.attempt)}/answer`, { method: "POST", headers, body: JSON.stringify({ prompt, value }) }).then(
      (next) => {
        if (disposed || mine !== turn) return;
        busy = false;
        helping = false;
        show(next);
      },
      (err) => {
        if (disposed || mine !== turn) return;
        busy = false;
        error = errorTextOf(err, text.signInFailed);
        draw();
        poll();
      },
    );
  }

  function poll(): void {
    clearTimeout(timer);
    if (disposed || attempt?.status !== "working") return;
    const every = opts.every ?? 800;
    const mine = turn;
    const which = attempt.attempt;
    timer = setTimeout(() => {
      void call<Attempt>(`/api/providers/oauth/attempts/${encodeURIComponent(which)}`).then(
        (next) => {
          if (disposed || mine !== turn) return;
          failures = 0;
          show(next);
        },
        (err) => {
          if (disposed || mine !== turn) return;
          // The server forgets a sign-in some time after it ended. One failed read ends nothing: the person is still at
          // the provider's.
          if (httpStatusOf(err) === 404) return show({ ...attempt!, status: "ended", prompt: null, message: text.signInExpired });
          if (httpStatusOf(err) === 401 || httpStatusOf(err) === 403) {
            error = errorTextOf(err, text.signInFailed);
            return draw();
          }
          failures++;
          poll();
        },
      );
    }, Math.min(every * 2 ** Math.min(failures, 5), Math.max(every, MAX_DELAY_MS)));
  }

  function show(next: Attempt): void {
    const same = JSON.stringify(next) === JSON.stringify(attempt);
    attempt = next;
    const asked = next.status === "working" ? next.prompt : null;
    // Where the flow offers several ways, it goes on the way picked; the others wait under "Doesn't work?".
    if (asked?.type === "select" && asked.options?.some((each) => each.option === way) && answered !== asked.prompt) {
      answered = asked.prompt;
      others = asked.options.filter((each) => each.option !== way);
      attempt = { ...next, prompt: null };
      set("waiting");
      return answer(asked.prompt, way);
    }
    const address = safeExternalUrl(next.notices.find((notice) => notice.type === "auth_url")?.url);
    if (tab) {
      if (address) {
        if (tab.closed) tabRefused = true;
        else tab.location.href = address;
        tab = undefined;
      } else if (next.status !== "working" || asked || next.notices.some((notice) => notice.type === "device_code")) dropTab();
    }
    if (next.status === "working") {
      if (!same || state !== "waiting") set("waiting");
      return poll();
    }
    clearTimeout(timer);
    if (next.status === "done") {
      set("done");
      return opts.onDone();
    }
    set("rest");
  }

  /** Whether the focus is this row's: on it, or lost with what it was on. */
  function focusHere(): boolean {
    const active = document.activeElement;
    return !active || active === document.body || root.contains(active);
  }

  function set(next: typeof state, here = focusHere()): void {
    const before = state;
    const asked = field;
    if (before === "choosing" && next !== "choosing" && ways.fold === fold) ways.fold = undefined;
    state = next;
    draw();
    // A question asked meanwhile takes the focus too.
    if (!here || (before === next && (!field || field === asked))) return;
    const find = (selector: string) => root.querySelector<HTMLElement>(selector);
    if (next === "choosing") find("[data-home-method]")?.focus();
    else if (next === "waiting") (find("[data-home-prompt]") ?? find("[data-home-cancel]"))?.focus();
    else if (next === "rest") (find("[data-home-retry]") ?? find("[data-roam-action]"))?.focus();
  }

  /** Another row's ways open: the focus goes there. */
  const fold = () => {
    if (state === "choosing") set("rest", false);
  };

  function press(): void {
    if (busy) return;
    if (state === "choosing") return set("rest", true);
    if (methods.length === 1) return start(methods[0]!.method);
    ways.fold?.();
    ways.fold = fold;
    attempt = undefined;
    error = "";
    set("choosing", true);
  }

  root.addEventListener("keydown", (ev) => {
    if (ev.key !== "Escape" || state !== "choosing") return;
    ev.preventDefault();
    ev.stopPropagation();
    set("rest", true);
  });

  /** What the sign-in needs of the person on this page (upstream auth/attempt-needs.ts). */
  function needs() {
    const working = attempt?.status === "working" ? attempt : undefined;
    const browser = working?.notices.some((notice) => notice.type === "auth_url") ?? false;
    const pasted = browser && working?.prompt?.type === "code";
    // The provider sends the browser to an address of the machine PiG Roam runs on: from another one it can't load.
    const stranded = pasted && way === DEFAULT_WAY && !/^(localhost|127\.|\[::1\])/.test(window.location?.hostname ?? "localhost");
    const paste = pasted && way === DEFAULT_WAY && !stranded ? working!.prompt! : undefined;
    const asking = paste ? null : working?.prompt ?? null;
    return {
      asking,
      stranded,
      paste,
      asksHere: Boolean(asking || working?.notices.some((notice) => notice.type === "device_code")),
      help: browser && way === DEFAULT_WAY && Boolean(paste || others.length),
    };
  }

  function draw(): void {
    if (disposed) return;
    root.dataset.state = state;
    drawCard();
    drawSteps();
  }

  function drawCard(): void {
    const mark = el("span", "rh-mark");
    mark.setAttribute("aria-hidden", "true");
    mark.append(providerMark(id));
    const title = el("span", "rh-key", name);
    if (state === "waiting" || state === "done") {
      const row = el("div", "rh-row");
      row.dataset.roamProvider = id;
      row.setAttribute("role", "group");
      row.setAttribute("aria-label", name);
      const how = el("span", "rh-how");
      how.setAttribute("role", "status");
      if (state === "done") {
        how.dataset.done = "";
        how.append(icon("check"), text.signedIn);
        row.append(mark, ...(opts.card ? [how] : [title, how]));
      } else {
        const waits = !needs().asksHere;
        row.append(mark, ...(opts.card && waits ? [] : [title]));
        if (waits) {
          how.textContent = text.waitingSignIn;
          row.append(how);
        }
        const old = card.querySelector<HTMLElement>("[data-home-cancel]");
        // Kept while it waits: a drawing takes no focus off it.
        const stop = old ?? btn(text.cancel, "rh-quiet rh-cancel", cancel);
        stop.dataset.homeCancel = "";
        const focused = document.activeElement === stop;
        row.append(stop);
        replaceAll(card, row);
        if (focused) stop.focus();
        return;
      }
      replaceAll(card, row);
      return;
    }
    const open = state === "choosing";
    let row = card.querySelector<HTMLButtonElement>("[data-roam-action]");
    if (!row) {
      row = btn("", "rh-row", press);
      row.dataset.roamAction = id;
      row.append(mark, title);
      if (opts.signedIn) row.append(el("span", "rh-how", text.signedIn));
      row.append(icon("chevron"));
      const parts: HTMLElement[] = [row];
      if (methods.length > 1) {
        const box = el("div", "rh-fold");
        const list = el("div", "rh-ways");
        list.setAttribute("role", "group");
        list.setAttribute("aria-label", text.signInHow);
        for (const { method, label } of methods) {
          const pick = btn(label, "rh-way", () => start(method));
          pick.dataset.homeMethod = method;
          list.append(pick);
        }
        box.append(list);
        parts.push(box);
      }
      replaceAll(card, ...parts);
    }
    row.setAttribute("aria-busy", String(busy));
    if (methods.length > 1) row.setAttribute("aria-expanded", String(open));
    const box = card.querySelector<HTMLElement>(".rh-fold");
    if (box) {
      box.inert = !open;
      if (open) box.dataset.open = "";
      else delete box.dataset.open;
    }
  }

  function link(label: string, url: string | undefined): HTMLElement | undefined {
    const safe = safeExternalUrl(url);
    if (!safe) return undefined;
    const to = el("a", "rh-step-link", label);
    to.href = safe;
    to.target = "_blank";
    to.rel = "noopener noreferrer";
    const arrow = el("span", "", " ↗");
    arrow.setAttribute("aria-hidden", "true");
    to.append(arrow);
    return to;
  }

  function note(words: string, className = "rh-step-note"): HTMLElement {
    return el("p", className, words);
  }

  function question(prompt: Prompt, message: string): HTMLElement {
    if (field?.prompt === prompt.prompt) {
      const submit = field.node.querySelector<HTMLButtonElement>("[data-home-submit]")!;
      submit.disabled = busy || (prompt.type !== "text" && !field.input.value.trim());
      return field.node;
    }
    const secret = prompt.type === "secret";
    const form = el("form", "rh-question");
    const input = el("input", "rh-input");
    input.type = secret ? "password" : "text";
    input.autocomplete = "off";
    input.placeholder = prompt.placeholder ?? "";
    input.setAttribute("aria-label", message);
    input.dataset.homePrompt = prompt.type;
    const line = el("div", "rh-field");
    line.append(input);
    if (secret) {
      const reveal = btn(text.show, "rh-quiet", () => {
        input.type = input.type === "password" ? "text" : "password";
        reveal.textContent = input.type === "password" ? text.show : text.hide;
      });
      line.append(reveal);
    }
    const submit = el("button", "rh-submit", text.submit);
    submit.type = "submit";
    submit.dataset.homeSubmit = "";
    // A text may be blank (Copilot's enterprise address: none means github.com); a key or a code is not.
    const ready = () => prompt.type === "text" || input.value.trim() !== "";
    submit.disabled = !ready();
    input.addEventListener("input", () => { submit.disabled = busy || !ready(); });
    form.addEventListener("submit", (ev) => {
      ev.preventDefault();
      if (ready()) answer(prompt.prompt, input.value);
    });
    form.append(note(message), line, submit);
    field = { prompt: prompt.prompt, node: form, input };
    return form;
  }

  function drawSteps(): void {
    const focused = document.activeElement as HTMLElement | null;
    const shown: (HTMLElement | undefined)[] = [];
    const { asking, stranded, paste, asksHere, help } = needs();
    const ended = attempt?.status === "ended" && state === "rest" && !busy;
    if (attempt && (asksHere || ended)) {
      for (const notice of attempt.notices) {
        if (notice.type === "info" && notice.message !== asking?.message) {
          const line = note(notice.message ?? "");
          for (const each of notice.links ?? []) {
            const to = link(each.label || each.url, each.url);
            if (to) line.append(" ", to);
          }
          shown.push(line);
        } else if (notice.type === "device_code" && !ended) {
          const line = el("div", "rh-code");
          const code = el("code", "", notice.userCode);
          const copy = btn(text.copy, "rh-quiet", () => {
            void navigator.clipboard?.writeText(notice.userCode ?? "").then(() => { copy.textContent = text.copied; }, () => {});
          });
          line.append(code, copy);
          shown.push(line, link(text.openProvider(name), notice.verificationUri));
        }
      }
    }
    // The way to the provider's page where no tab could be opened for it, or it can't come back.
    if (attempt?.status === "working" && (tabRefused || stranded || way !== DEFAULT_WAY)) {
      shown.push(link(text.openProvider(name), attempt.notices.find((notice) => notice.type === "auth_url")?.url));
    }
    if (asking?.type === "select") {
      shown.push(note(asking.message));
      for (const each of asking.options ?? []) shown.push(btn(each.label, "rh-way", () => answer(asking.prompt, each.option)));
    } else if (asking) shown.push(question(asking, stranded ? text.pasteReturn : asking.message));
    if (help && attempt) {
      const { method } = attempt;
      if (!helping) {
        const unfold = btn(text.doesntWork, "rh-quiet rh-help", () => { helping = true; draw(); field?.input.focus(); });
        unfold.dataset.homeHelp = "";
        shown.push(unfold);
      } else {
        if (paste) shown.push(question(paste, text.pasteEndedOn));
        for (const each of others) {
          shown.push(btn(each.label, "rh-way", () => {
            const old = attempt;
            clearTimeout(timer);
            if (old) void end(old.attempt);
            start(method, each.option);
          }));
        }
      }
    }
    if (ended && attempt) {
      const { method } = attempt;
      shown.push(note(attempt.message || text.signInFailed, "rh-step-error"));
      const again = btn(text.tryAgain, "rh-way", () => start(method, way));
      again.dataset.homeRetry = "";
      shown.push(again);
    }
    if (error) shown.push(note(error, "rh-step-error"));
    for (const line of shown) if (line?.className === "rh-step-error") line.setAttribute("role", "alert");
    if (!asking && !(helping && paste)) field = undefined;
    replaceAll(steps, ...shown);
    if (focused && focused !== document.activeElement && steps.contains(focused)) focused.focus();
  }

  draw();
  return {
    element: root,
    dispose() {
      if (disposed) return;
      disposed = true;
      clearTimeout(timer);
      dropTab();
      if (ways.fold === fold) ways.fold = undefined;
      if (attempt?.status === "working") void end(attempt.attempt);
    },
  };
}
