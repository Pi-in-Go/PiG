// Port of apps/p4/plugins/chrome/me-modal-route.tsx
// The person's own page, with grouped navigation:
//   - You: Profile (name, typed in place, role, groups)
//   - Your preferences: Preferences, Keyboard shortcuts
//   - Sign-ins and security: Sign in another device (/api/signin & /api/things/invites), Sign-ins (/api/me/sign-ins)
//   - Sign out (POST /_p4/sign-out)
// In the frame it is the content of its sheet (`embedded`), and a section that is a view of its own is that view. On a
// phone the list of sections comes first and a section takes its place, with Back.
// Fail-closed on 401/403. Zero inline styles, pure DOM.

import { icon } from "./controls.ts";
import { createLanguagePicker } from "./language.ts";
import { type AnotherDeviceShellLike, createAnotherDeviceView } from "./me-another-device.ts";
import { createPersonInitial } from "./person-initial.ts";
import { createTextSizeControls, type TextSizeHold } from "./text-size.ts";
import { createThemePicker } from "./theme.ts";
import {
  type LocaleChoice,
  type MeIdentity,
  type ThemeChoice,
  type Translator,
  el,
  makeTranslator,
} from "./types.ts";

export type MeSectionId = "profile" | "preferences" | "shortcuts" | "another-device" | "sign-ins";

/** The sections that are views of other plugins. */
const VIEWS: Partial<Record<MeSectionId, string>> = {
  preferences: "gui-auth-preferences",
  shortcuts: "gui-commands-keys",
  "sign-ins": "gui-auth-sign-ins",
};

export interface SignInRow {
  id: string;
  label?: string;
  device?: string;
  createdAt?: string | number;
  current?: boolean;
}

export interface SignInsPageResponse {
  ownSignIn?: string;
  rows?: SignInRow[];
  signIns?: SignInRow[];
  items?: SignInRow[];
}

export interface MeModalShellLike extends AnotherDeviceShellLike {
  getLocale?: () => string;
  setLocale?: (loc: LocaleChoice) => Promise<void> | void;
}

export interface MeModalRouteOptions {
  me?: MeIdentity;
  /** Without a backdrop and a close button of its own: the sheet it is in has both. */
  embedded?: boolean;
  /** Draws the view named `id` in `host`; `undefined` where there is no such view. */
  mountView?: (id: string, host: HTMLElement) => (() => void) | undefined;
  onHelp?: () => void;
  onRename?: (name: string) => void;
  initialSection?: MeSectionId;
  shell?: MeModalShellLike;
  theme?: ThemeChoice;
  locale?: string;
  textSizeHold?: TextSizeHold;
  t?: Translator;
  baseOrigin?: string;
  opener?: HTMLElement | null;
  onClose?: () => void;
  onSignOut?: () => Promise<void> | void;
  onLocaleChange?: (locale: string, catalog?: Record<string, string>) => void;
  onSectionChange?: (section: MeSectionId) => void;
}

export interface MeModalRouteHandle {
  element: HTMLElement;
  setSection(section: MeSectionId): void;
  getSection(): MeSectionId;
  close(): void;
}

function isAuthError(status: number, err?: unknown): 401 | 403 | null {
  if (status === 401 || status === 403) return status;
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

export function createMeModalRoute(opts: MeModalRouteOptions = {}): MeModalRouteHandle {
  const t = opts.t ?? makeTranslator("en");
  let activeSection: MeSectionId = opts.initialSection ?? "profile";
  let signOutError = "";
  let signOutPending = false;
  let closed = false;
  let me = opts.me;
  let groups: readonly string[] | undefined;
  let rename: ((name: string) => Promise<void>) | undefined;
  let disposeView: (() => void) | undefined;
  let activeAnotherDevice: ReturnType<typeof createAnotherDeviceView> | null = null;
  let activeTextControls: ReturnType<typeof createTextSizeControls> | null = null;

  const backdrop = el("div", {
    className: "pg-cs-sheet-backdrop pg-cs-me-backdrop",
    attrs: {
      role: "dialog",
      "aria-modal": "true",
      "aria-label": t("account"),
      "data-me-modal": "",
    },
  });

  // `data-me-open`: a section was asked for, so a phone shows it and not the list.
  const panel = el("div", { className: "pg-cs-me-panel", attrs: { "data-me-open": opts.initialSection ? "" : undefined } });
  const nav = el("nav", { className: "pg-cs-me-nav", attrs: { "aria-label": t("account") } });
  const contentWrap = el("div", { className: "pg-cs-me-main" });
  const head = el("div", { className: "pg-cs-sheet-head" });
  const headTitle = el("h2", { className: "pg-cs-sheet-title" });
  const closeBtn = el("button", {
    className: "pg-cs-icon-btn",
    text: "✕",
    attrs: { type: "button", "aria-label": t("close"), "data-me-modal-close": "" },
  });
  const body = el("div", { className: "pg-cs-me-body", attrs: { "data-me-section-body": activeSection } });

  const backBtn = el("button", { className: "pg-cs-icon-btn pg-cs-me-back", attrs: { type: "button", "aria-label": t("back", "Back"), "data-me-back": "" } });
  backBtn.append(icon("back"));
  backBtn.addEventListener("click", () => {
    panel.removeAttribute("data-me-open");
    nav.querySelector<HTMLElement>(`[data-me-nav="${activeSection}"]`)?.focus();
  });

  function cleanupSection() {
    disposeView?.();
    disposeView = undefined;
    activeAnotherDevice?.dispose();
    activeAnotherDevice = null;
    activeTextControls?.dispose();
    activeTextControls = null;
  }

  function close() {
    if (closed) return;
    closed = true;
    cleanupSection();
    backdrop.remove();
    opts.opener?.focus?.();
    opts.onClose?.();
  }

  closeBtn.addEventListener("click", close);
  backdrop.addEventListener("click", (ev) => {
    if (ev.target === backdrop) close();
  });
  backdrop.addEventListener("keydown", (ev) => {
    if ((ev as KeyboardEvent).key === "Escape") {
      ev.preventDefault();
      close();
    }
  });

  head.append(backBtn, headTitle);
  if (!opts.embedded) head.appendChild(closeBtn);
  contentWrap.appendChild(head);
  contentWrap.appendChild(body);
  panel.appendChild(nav);
  panel.appendChild(contentWrap);
  backdrop.appendChild(panel);

  type Section = { id: MeSectionId; label: string; glyph: Parameters<typeof icon>[0] };
  const sectionsMeta: Array<{ group: string; items: Section[] }> = [
    { group: t("you"), items: [{ id: "profile", label: t("profile"), glyph: "me" }] },
    {
      group: t("yourPreferences"),
      items: [
        { id: "preferences", label: t("preferences"), glyph: "settings" },
        ...(opts.mountView ? [{ id: "shortcuts", label: t("keyboardShortcuts", "Keyboard shortcuts"), glyph: "keyboard" } as const] : []),
      ],
    },
    {
      group: t("signInsAndSecurity"),
      items: [
        { id: "another-device", label: t("anotherDevice"), glyph: "link" },
        { id: "sign-ins", label: t("signIns"), glyph: "keys" },
      ],
    },
  ];

  function titleForSection(id: MeSectionId): string {
    for (const g of sectionsMeta) {
      for (const item of g.items) {
        if (item.id === id) return item.label;
      }
    }
    return t("account");
  }

  const identity = el("div", { className: "pg-cs-me-identity" });
  /** Drawn by itself: the name comes in while the rows below may be under a press, which a new row would lose. */
  function renderIdentity() {
    const name = me?.kind === "person" && me.name ? me.name : t("account");
    identity.replaceChildren(createPersonInitial(name), el("span", { className: "pg-cs-me-name", text: name }));
  }

  function renderNav() {
    renderIdentity();
    const nodes: HTMLElement[] = [identity];

    for (const group of sectionsMeta) {
      nodes.push(el("div", { className: "pg-cs-sheet-label", text: group.group }));
      for (const item of group.items) {
        const isCurrent = item.id === activeSection;
        const btn = el("button", {
          className: "pg-cs-menu-item",
          attrs: {
            type: "button",
            "aria-current": isCurrent ? "page" : undefined,
            "data-me-nav": item.id,
          },
        });
        btn.append(icon(item.glyph), el("span", { text: item.label }));
        btn.addEventListener("click", () => {
          panel.setAttribute("data-me-open", "");
          setSection(item.id);
          // On a phone the list is gone now, and its rows take no focus.
          const link = nav.querySelector<HTMLElement>(`[data-me-nav="${item.id}"]`);
          link?.focus();
          if (document.activeElement !== link) backBtn.focus();
        });
        nodes.push(btn);
      }
    }

    const foot = el("div", { className: "pg-cs-me-foot" });
    if (opts.onHelp) {
      const helpBtn = el("button", { className: "pg-cs-menu-item", attrs: { type: "button", "data-roam-action": "help" } });
      helpBtn.append(icon("help"), el("span", { text: t("helpAndTour", "Help and tour") }));
      helpBtn.addEventListener("click", opts.onHelp);
      foot.append(helpBtn);
    }
    if (opts.onSignOut) {
      const signOutBtn = el("button", {
        className: "pg-cs-menu-item",
        attrs: {
          type: "button",
          disabled: signOutPending ? true : undefined,
          "data-me-sign-out": "",
          "data-roam-action": "sign-out",
        },
      });
      signOutBtn.append(icon("sign-out"), el("span", { text: t("signOut") }));
      signOutBtn.addEventListener("click", async () => {
        if (signOutPending || !opts.onSignOut) return;
        signOutPending = true;
        signOutError = "";
        renderNav();
        try {
          await opts.onSignOut();
        } catch (err) {
          signOutError = err instanceof Error && err.message ? err.message : t("signOutFailed");
        } finally {
          signOutPending = false;
          if (!closed) renderNav();
        }
      });
      foot.append(signOutBtn);
      if (signOutError) {
        foot.append(
          el("p", {
            className: "pg-cs-error-line",
            text: signOutError,
            attrs: { role: "alert", "data-me-sign-out-error": "" },
          })
        );
      }
    }

    if (foot.children.length) nodes.push(foot);
    const focused = nav.contains(document.activeElement) ? (document.activeElement as HTMLElement).dataset.meNav : undefined;
    nav.replaceChildren(...nodes);
    if (focused) nav.querySelector<HTMLElement>(`[data-me-nav="${focused}"]`)?.focus({ preventScroll: true });
  }

  function valueRow(label: string, value: Node | string, attrs: Record<string, string>) {
    const row = el("div", { className: "pg-cs-me-row", attrs });
    row.append(el("span", { text: label }), typeof value === "string" ? el("span", { className: "pg-cs-me-value", text: value }) : value);
    return row;
  }

  /** The name in a field at its row's end, saved as it is left or on Enter; Escape takes an edit back. */
  function nameField(name: string, save: (name: string) => Promise<void>) {
    const input = el("input", { className: "pg-cs-me-name-field", attrs: { type: "text", "aria-label": t("name", "Name"), autocomplete: "off", maxlength: "200", "data-me-name-field": "" } });
    input.value = name;
    const refusal = el("p", { className: "pg-cs-error-line pg-cs-hidden", attrs: { role: "alert", "data-me-name-error": "" } });
    let refused: string | undefined;
    const settle = (text = "") => {
      refusal.textContent = text;
      refusal.classList.toggle("pg-cs-hidden", !text);
    };
    const edited = () => {
      if (input.value === name) input.removeAttribute("data-me-edited");
      else input.setAttribute("data-me-edited", "");
    };
    const leave = async () => {
      const next = input.value.trim();
      if (input.readOnly || next === refused) return;
      if (!next || next === name) {
        input.value = name;
        return edited();
      }
      input.readOnly = true;
      try {
        await save(next);
      } catch (err) {
        refused = next;
        settle(err instanceof Error ? err.message : "That didn't work. Try again.");
      } finally {
        input.readOnly = false;
      }
    };
    input.addEventListener("input", () => {
      refused = undefined;
      settle();
      edited();
    });
    input.addEventListener("blur", () => void leave());
    input.addEventListener("keydown", (ev) => {
      if (ev.key === "Enter" && !ev.isComposing) void leave();
      if (ev.key !== "Escape" || !input.hasAttribute("data-me-edited")) return;
      ev.preventDefault();
      ev.stopPropagation();
      if (input.readOnly) return;
      input.value = name;
      settle();
      edited();
    });
    return { input, refusal };
  }

  function renderProfile() {
    const wrap = el("div", { className: "pg-cs-me-rows", attrs: { "data-me-profile": "" } });
    const name = me?.kind === "person" ? me.name : "";
    const field = rename && name ? nameField(name, rename) : undefined;
    wrap.append(valueRow(t("name", "Name"), field?.input ?? name, { "data-me-name": "" }));
    if (field) wrap.append(field.refusal);
    wrap.append(valueRow(t("role", "Role"), me ? (me.owner ? t("owner", "Owner") : t("member", "Person")) : "", { "data-me-role": "" }));
    if (groups) wrap.append(valueRow(t("groups", "Groups"), groups.join(", ") || t("none", "None"), { "data-me-groups": "" }));
    body.replaceChildren(wrap);
  }

  /** Who this is: the name and role, then the groups and whether the name may be changed. */
  async function readMe() {
    const ask = opts.shell?.apiFetch;
    if (opts.me || !ask) return;
    const own = (await ask<{ me?: { person?: string; name?: string; owner?: boolean } }>("/api/me/sign-ins?limit=1"))?.me;
    if (closed || !own?.name) return;
    me = { kind: "person", name: own.name, owner: Boolean(own.owner) };
    const show = () => {
      renderIdentity();
      if (activeSection === "profile") renderProfile();
    };
    show();
    if (!own.person) return;
    const path = `/api/things/persons/${encodeURIComponent(own.person)}`;
    const about = await ask<{ groups?: Array<{ name?: string }> | null; canRename?: boolean }>(path);
    if (closed) return;
    groups = [...new Set((about?.groups ?? []).map((group) => group.name ?? "").filter(Boolean))];
    if (about?.canRename) {
      rename = async (name) => {
        await ask(path, { method: "PATCH", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ name }) });
        if (closed) return;
        me = { kind: "person", name, owner: Boolean(own.owner) };
        opts.onRename?.(name);
        show();
      };
    }
    show();
  }

  function renderPreferences() {
    const wrap = el("div", { className: "pg-cs-sheet-group", attrs: { "data-me-preferences": "" } });
    const row = el("div", { className: "pg-cs-prefs" });
    const themePicker = createThemePicker({
      shell: opts.shell as never,
      initial: opts.theme ?? "system",
      t,
    });
    const langPicker = createLanguagePicker({
      shell: opts.shell as never,
      initial: opts.locale ?? "en",
      t,
      onChange: opts.onLocaleChange,
    });
    row.appendChild(themePicker.element);
    row.appendChild(langPicker.element);
    if (opts.textSizeHold) {
      activeTextControls = createTextSizeControls(opts.textSizeHold, t);
      row.appendChild(activeTextControls.element);
    }
    wrap.appendChild(row);
    body.replaceChildren(wrap);
  }

  function renderAnotherDevice() {
    activeAnotherDevice = createAnotherDeviceView({
      shell: opts.shell,
      t,
      baseOrigin: opts.baseOrigin,
    });
    body.replaceChildren(activeAnotherDevice.element);
  }

  function renderSignIns() {
    const wrap = el("div", { className: "pg-cs-sheet-group", attrs: { "data-me-sign-ins": "" } });
    const list = el("div", { className: "pg-cs-row-list" });
    const statusLine = el("div", { className: "pg-cs-plugins-status", text: t("connecting") });
    wrap.appendChild(statusLine);
    body.replaceChildren(wrap);

    if (!opts.shell) {
      statusLine.textContent = t("noActiveSignIns");
      return;
    }

    const showSignInError = (auth: boolean, label: string, code?: number | string) => {
      list.replaceChildren();
      statusLine.className = "pg-cs-error-line";
      statusLine.setAttribute("role", "alert");
      if (auth) {
        statusLine.setAttribute("data-me-sign-ins-auth-error", String(code ?? "true"));
      }
      statusLine.textContent = label;
      wrap.replaceChildren(statusLine);
    };

    const load = async () => {
      try {
        let rows: SignInRow[] = [];
        let ownSignIn = "";
        if (typeof opts.shell?.fetchResponse === "function") {
          const res = await opts.shell.fetchResponse("/api/me/sign-ins");
          if (closed) return;
          if (!res.ok) {
            const auth = isAuthError(res.status);
            showSignInError(Boolean(auth), auth ? t("authRequired") : `Failed (${res.status})`, res.status);
            return;
          }
          const data = (res.json ? await res.json() : {}) as SignInsPageResponse;
          ownSignIn = typeof data?.ownSignIn === "string" ? data.ownSignIn : "";
          rows = data?.rows ?? data?.signIns ?? data?.items ?? [];
        } else if (typeof opts.shell?.apiFetch === "function") {
          const data = await opts.shell.apiFetch<SignInsPageResponse>("/api/me/sign-ins");
          if (closed) return;
          ownSignIn = typeof data?.ownSignIn === "string" ? data.ownSignIn : "";
          rows = data?.rows ?? data?.signIns ?? data?.items ?? [];
        }

        if (rows.length === 0) {
          statusLine.textContent = t("noActiveSignIns");
          return;
        }
        statusLine.remove();
        list.replaceChildren();
        for (const r of rows) {
          const isCurrent = Boolean(r.current || (ownSignIn && r.id === ownSignIn));
          const rowEl = el("div", { className: "pg-cs-row", attrs: { "data-me-sign-in-row": r.id } });
          const left = el("div", { className: "pg-cs-sheet-group" });
          left.appendChild(el("span", { text: r.label || r.device || r.id }));
          if (isCurrent) {
            left.appendChild(el("span", { className: "pg-cs-plugins-status", text: t("currentSignIn") }));
          }
          rowEl.appendChild(left);
          if (!isCurrent) {
            const revBtn = el("button", {
              className: "pg-cs-icon-btn pg-cs-btn-danger",
              text: t("revoke"),
              attrs: { type: "button", "data-me-sign-in-revoke": r.id },
            });
            revBtn.addEventListener("click", async () => {
              revBtn.disabled = true;
              try {
                if (typeof opts.shell?.fetchResponse === "function") {
                  const res = await opts.shell.fetchResponse(`/api/me/sign-ins/${encodeURIComponent(r.id)}`, {
                    method: "DELETE",
                  });
                  if (!res.ok) {
                    const auth = isAuthError(res.status);
                    if (auth) {
                      showSignInError(true, t("authRequired"), res.status);
                      return;
                    }
                    rowEl.appendChild(
                      el("span", {
                        className: "pg-cs-error-line",
                        text: `Failed (${res.status})`,
                        attrs: { role: "alert" },
                      })
                    );
                    revBtn.disabled = false;
                    return;
                  }
                } else if (typeof opts.shell?.apiFetch === "function") {
                  await opts.shell.apiFetch(`/api/me/sign-ins/${encodeURIComponent(r.id)}`, { method: "DELETE" });
                }
                rowEl.remove();
              } catch (err) {
                const auth = isAuthError(0, err);
                if (auth) {
                  showSignInError(true, t("authRequired"), typeof (err as { status?: unknown })?.status === "number" ? (err as { status: number }).status : "true");
                  return;
                }
                rowEl.appendChild(
                  el("span", {
                    className: "pg-cs-error-line",
                    text: err instanceof Error ? err.message : "Failed",
                    attrs: { role: "alert" },
                  })
                );
                revBtn.disabled = false;
              }
            });
            rowEl.appendChild(revBtn);
          }
          list.appendChild(rowEl);
        }
        wrap.appendChild(list);
      } catch (err) {
        if (closed) return;
        const auth = isAuthError(0, err);
        showSignInError(Boolean(auth), auth ? t("authRequired") : err instanceof Error ? err.message : "Request failed.");
      }
    };

    void load();
  }

  function renderSection() {
    cleanupSection();
    headTitle.textContent = titleForSection(activeSection);
    body.setAttribute("data-me-section-body", activeSection);
    const view = VIEWS[activeSection];
    if (view && opts.mountView) {
      const host = el("div");
      body.replaceChildren(host);
      disposeView = opts.mountView(view, host);
      if (!disposeView) body.replaceChildren(el("p", { className: "pg-cs-plugins-status", text: t("notAvailable", "Not available") }));
    } else if (activeSection === "profile") renderProfile();
    else if (activeSection === "preferences") renderPreferences();
    else if (activeSection === "another-device") renderAnotherDevice();
    else if (activeSection === "sign-ins") renderSignIns();
  }

  function setSection(section: MeSectionId) {
    activeSection = section;
    renderNav();
    renderSection();
    opts.onSectionChange?.(section);
  }

  renderNav();
  renderSection();
  // The person's name stays "Account" where it can't be read; the sections still work.
  void readMe().catch(() => {});

  return {
    element: opts.embedded ? panel : backdrop,
    setSection,
    getSection: () => activeSection,
    close,
  };
}
