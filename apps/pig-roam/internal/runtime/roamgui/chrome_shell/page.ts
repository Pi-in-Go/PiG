// Port of apps/p4/src/web/page.tsx
// Coordinates signed-out / browser-too-old / signed-in PageRoot shell and connection state.

import { createConnectionBadge } from "./chrome-menu.ts";
import { createSignedOutView } from "./signed-out.ts";
import { type ConnectionStatus, type Translator, el, makeTranslator } from "./types.ts";

export interface WebPageShellOptions {
  signedOut?: boolean;
  browserSupported?: boolean;
  connection?: ConnectionStatus;
  t?: Translator;
  onRenderRoot?: () => HTMLElement;
}

export interface WebPageShellHandle {
  element: HTMLElement;
  setConnection(next: ConnectionStatus): void;
  setSignedOut(signedOut: boolean): void;
  getMode(): "signed-in" | "signed-out" | "too-old";
}

export function createTooOldView(t: Translator): HTMLElement {
  const root = el("section", {
    className: "pg-cs-too-old",
    attrs: { "data-too-old": "", role: "alert" },
  });
  root.appendChild(el("h1", { className: "pg-cs-empty-title", text: t("tooOld") }));
  root.appendChild(el("p", { className: "pg-cs-empty-desc", text: t("updateBrowser") }));
  return root;
}

export async function probeSignedIn(
  fetchFn: typeof fetch,
  token: string
): Promise<boolean> {
  try {
    const res = await fetchFn("/_pig-roam/signed-in", {
      headers: { Authorization: `Bearer ${token}` },
    });
    return res.status !== 401;
  } catch {
    return true;
  }
}

export function createWebPageShell(opts: WebPageShellOptions = {}): WebPageShellHandle {
  const t = opts.t ?? makeTranslator("en");
  const supported = opts.browserSupported !== false;
  let signedOut = Boolean(opts.signedOut);
  let connection: ConnectionStatus = opts.connection ?? { kind: "connected" };

  const root = el("div", {
    className: "pg-cs-root",
    attrs: { "data-page-shell": "" },
  });

  function currentMode(): "signed-in" | "signed-out" | "too-old" {
    if (!supported) return "too-old";
    if (signedOut) return "signed-out";
    return "signed-in";
  }

  function render() {
    const mode = currentMode();
    root.setAttribute("data-page-mode", mode);
    if (mode === "too-old") {
      root.replaceChildren(createTooOldView(t));
      return;
    }
    if (mode === "signed-out") {
      root.replaceChildren(createSignedOutView({ t }));
      return;
    }
    const nodes: HTMLElement[] = [];
    const connBadge = createConnectionBadge(connection, t);
    if (connBadge) nodes.push(connBadge);
    if (opts.onRenderRoot) nodes.push(opts.onRenderRoot());
    root.replaceChildren(...nodes);
  }

  render();

  return {
    element: root,
    setConnection(next: ConnectionStatus) {
      connection = next;
      render();
    },
    setSignedOut(next: boolean) {
      signedOut = next;
      render();
    },
    getMode: currentMode,
  };
}
