// Port of apps/p4/plugins/chrome/me-modal-route.tsx
// Modal account route with grouped navigation:
//   - You: Profile
//   - Your preferences: Preferences (theme, language, text size)
//   - Sign-ins and security: Sign in another device (/api/signin & /api/things/invites), Sign-ins (/api/me/sign-ins)
//   - Sign out (POST /_p4/sign-out)
// Fail-closed on 401/403. Zero inline styles, pure DOM.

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

export type MeSectionId = "profile" | "preferences" | "another-device" | "sign-ins";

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

  const panel = el("div", { className: "pg-cs-me-panel" });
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

  function cleanupSection() {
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

  head.appendChild(headTitle);
  head.appendChild(closeBtn);
  contentWrap.appendChild(head);
  contentWrap.appendChild(body);
  panel.appendChild(nav);
  panel.appendChild(contentWrap);
  backdrop.appendChild(panel);

  const sectionsMeta: Array<{
    group: string;
    items: Array<{ id: MeSectionId; label: string }>;
  }> = [
    { group: t("you"), items: [{ id: "profile", label: t("profile") }] },
    { group: t("yourPreferences"), items: [{ id: "preferences", label: t("preferences") }] },
    {
      group: t("signInsAndSecurity"),
      items: [
        { id: "another-device", label: t("anotherDevice") },
        { id: "sign-ins", label: t("signIns") },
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

  function renderNav() {
    const nodes: HTMLElement[] = [];

    // Identity header
    const idRow = el("div", { className: "pg-cs-me-identity" });
    const name = opts.me?.kind === "person" && opts.me.name ? opts.me.name : t("account");
    idRow.appendChild(createPersonInitial(name));
    idRow.appendChild(el("span", { className: "pg-cs-me-name", text: name }));
    nodes.push(idRow);

    for (const group of sectionsMeta) {
      nodes.push(el("div", { className: "pg-cs-sheet-label", text: group.group }));
      for (const item of group.items) {
        const isCurrent = item.id === activeSection;
        const btn = el("button", {
          className: "pg-cs-menu-item",
          text: item.label,
          attrs: {
            type: "button",
            "aria-current": isCurrent ? "page" : undefined,
            "data-me-nav": item.id,
          },
        });
        btn.addEventListener("click", () => setSection(item.id));
        nodes.push(btn);
      }
    }

    if (opts.onSignOut) {
      nodes.push(el("div", { className: "pg-cs-menu-sep" }));
      const signOutBtn = el("button", {
        className: "pg-cs-menu-item pg-cs-btn-danger",
        text: t("signOut"),
        attrs: {
          type: "button",
          disabled: signOutPending ? true : undefined,
          "data-me-sign-out": "",
        },
      });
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
      nodes.push(signOutBtn);
      if (signOutError) {
        nodes.push(
          el("p", {
            className: "pg-cs-error-line",
            text: signOutError,
            attrs: { role: "alert", "data-me-sign-out-error": "" },
          })
        );
      }
    }

    nav.replaceChildren(...nodes);
  }

  function renderProfile() {
    const wrap = el("div", { className: "pg-cs-sheet-group", attrs: { "data-me-profile": "" } });
    const list = el("div", { className: "pg-cs-row-list" });
    const nameRow = el("div", { className: "pg-cs-row" });
    nameRow.appendChild(el("span", { text: "Name" }));
    nameRow.appendChild(el("span", { text: opts.me?.kind === "person" ? opts.me.name : "Anonymous" }));
    list.appendChild(nameRow);

    const roleRow = el("div", { className: "pg-cs-row" });
    roleRow.appendChild(el("span", { text: "Role" }));
    roleRow.appendChild(el("span", { text: opts.me?.owner ? "Owner" : "Member" }));
    list.appendChild(roleRow);

    wrap.appendChild(list);
    body.replaceChildren(wrap);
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
    if (activeSection === "profile") renderProfile();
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

  return {
    element: backdrop,
    setSection,
    getSection: () => activeSection,
    close,
  };
}
