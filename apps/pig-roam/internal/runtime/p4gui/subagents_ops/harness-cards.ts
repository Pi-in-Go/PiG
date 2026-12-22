// Port of upstream apps/p4/plugins/harness/{open-card,web}.tsx in strict-CSP pure TypeScript DOM.

import { fetchHarnessToolsMeta, fetchThings, locateThing } from "./api.ts";
import { HARNESS_MESSAGES } from "./messages.ts";
import {
  btn,
  clearEl,
  createFocusKeeper,
  el,
  type HarnessToolsMeta,
  isAuthDenied,
  replaceAll,
  type ShellLike,
  type ToolCallInput,
  type WorkspaceThingSummary,
} from "./types.ts";

export const HARNESS_OPEN_TOOL = "p4__things__workspace__open";
export const HARNESS_RENAME_TOOL = "p4__things__workspace__rename";
export const HARNESS_REMOVE_TOOL = "p4__things__workspace__remove";

function extractThingId(call: ToolCallInput): string | undefined {
  if (call.details && typeof call.details.thing === "string") return call.details.thing;
  if (call.args && typeof call.args === "object") {
    const t = (call.args as Record<string, unknown>).thing;
    if (typeof t === "string") return t;
  }
  if (typeof call.args === "string") {
    try {
      const parsed = JSON.parse(call.args) as Record<string, unknown>;
      if (typeof parsed.thing === "string") return parsed.thing;
    } catch {
      const m = /"thing"\s*:\s*"([^"\\]+)"/.exec(call.args);
      if (m) return m[1];
    }
  }
  return undefined;
}

function extractWorkspaceId(call: ToolCallInput): string | undefined {
  if (call.details && typeof call.details.workspace === "string") return call.details.workspace;
  if (call.args && typeof call.args === "object") {
    const ws = (call.args as Record<string, unknown>).workspace;
    if (typeof ws === "string") return ws;
  }
  return call.session;
}

function extractAsker(call: ToolCallInput): string | undefined {
  const to = call.details?.to;
  if (to && typeof to === "object" && typeof (to as Record<string, unknown>).name === "string") {
    return (to as Record<string, unknown>).name as string;
  }
  return call.turnAuthor;
}

export function renderHarnessOpenCard(
  container: HTMLElement,
  call: ToolCallInput,
  opts: {
    shell?: ShellLike;
    name?: string;
    letIn?: boolean;
    onOpenThing?: (target: { thing: string; workspace?: string }) => void;
  } = {},
): void {
  clearEl(container);
  const thing = extractThingId(call);
  const workspace = extractWorkspaceId(call);
  const asker = extractAsker(call);
  const shownText = asker ? HARNESS_MESSAGES.cardShownTo(asker) : HARNESS_MESSAGES.cardShown;
  const done = call.status === "done" || call.status === "ok" || call.status === "completed";

  const card = el("div", "pso-card pso-open-card", {
    "data-things-shown": opts.letIn === false || !thing ? undefined : thing,
    "data-things-shown-unavailable": opts.letIn === false ? "" : undefined,
    "data-tool-status": call.status,
  });

  if (!done) {
    const verb = el("span", "pso-card-verb");
    verb.textContent = HARNESS_MESSAGES.cardShowing;
    card.appendChild(verb);
    container.appendChild(card);
    return;
  }

  if (!thing || opts.letIn === false) {
    const title = el("strong", "pso-card-title");
    title.textContent = HARNESS_MESSAGES.cardShowedSomething;
    const desc = el("span", "pso-card-desc");
    desc.textContent = HARNESS_MESSAGES.notAvailable;
    card.append(title, desc);
    container.appendChild(card);
    return;
  }

  const paintAllowed = (displayName: string, targetWorkspace?: string) => {
    clearEl(card);
    const info = el("div", "pso-open-card-info");
    const openFn = () => opts.onOpenThing?.({ thing, workspace: targetWorkspace ?? workspace });
    const titleBtn = btn(displayName, "pso-link-btn pso-card-title", openFn, {
      "data-things-shown-title": thing,
    });
    const desc = el("span", "pso-card-desc");
    desc.textContent = shownText;
    info.append(titleBtn, desc);

    const openBtn = btn(HARNESS_MESSAGES.cardOpen, "pso-btn pso-btn-secondary", openFn, {
      "data-things-shown-open": "",
    });
    card.append(info, openBtn);
  };

  paintAllowed(opts.name || thing, workspace);
  container.appendChild(card);

  // When no explicit letIn/name override is provided and shell is available, verify via /api/things/locate.
  if (opts.letIn === undefined && !opts.name && opts.shell) {
    void locateThing(opts.shell, { workspace, thing })
      .then((res) => {
        const row = res.row;
        const allowed = row?.letIn ?? res.letIn ?? res.kind !== "denied";
        if (!allowed) {
          card.removeAttribute("data-things-shown");
          card.setAttribute("data-things-shown-unavailable", "");
          clearEl(card);
          const title = el("strong", "pso-card-title");
          title.textContent = HARNESS_MESSAGES.cardShowedSomething;
          const desc = el("span", "pso-card-desc");
          desc.textContent = HARNESS_MESSAGES.notAvailable;
          card.append(title, desc);
          return;
        }
        const resolvedName = row?.name || res.name || thing;
        const resolvedWs = row?.from || row?.workspace || res.workspace || workspace;
        paintAllowed(resolvedName, resolvedWs);
      })
      .catch(() => {
        // Keep initial card state if locate fails offline.
      });
  }
}

export type HarnessPanelHandle = {
  element: HTMLElement;
  refresh: () => Promise<void>;
  dispose: () => void;
};

export function createHarnessPanel(
  shell: ShellLike,
  onOpenThing?: (target: { thing: string; workspace?: string }) => void,
): HarnessPanelHandle {
  const root = el("section", "pso-panel pso-harness-panel", { "data-harness-panel": "" });
  const heading = el("h3", "pso-heading");
  heading.textContent = HARNESS_MESSAGES.toolsHeading;
  const metaHost = el("div", "pso-meta-line");
  const listHost = el("div", "pso-harness-things");
  const errorLine = el("div", "pso-error-line", { role: "alert" });
  root.append(heading, metaHost, listHost, errorLine);

  let meta: HarnessToolsMeta | null = null;
  let things: WorkspaceThingSummary[] = [];
  let errorMsg = "";
  let authDenied = false;
  let disposed = false;
  let refreshVersion = 0;
  const keepFocus = createFocusKeeper(root);

  const paint = () => {
    if (!disposed) keepFocus(draw);
  };

  const draw = () => {
    if (authDenied) {
      metaHost.textContent = "";
      replaceAll(listHost);
      errorLine.textContent = errorMsg || "Access denied.";
      return;
    }
    metaHost.textContent = meta
      ? `${meta.openTool} · ${meta.renameTool} · ${meta.removeTool} · allowed: ${meta.allowedToolNames.length}`
      : "";
    if (things.length === 0) {
      const empty = el("p", "pso-empty");
      empty.textContent = HARNESS_MESSAGES.noThings;
      replaceAll(listHost, empty);
    } else {
      const ul = el("ul", "pso-rows", { "data-harness-things": "" });
      for (const item of things) {
        const li = el("li", "pso-row", { "data-harness-thing": item.id });
        const name = el("span", "pso-row-name");
        name.textContent = item.name || item.id;
        const kind = el("span", "pso-row-meta");
        kind.textContent = item.kind || "";
        const openBtn = btn(
          HARNESS_MESSAGES.cardOpen,
          "pso-btn pso-btn-ghost",
          () => onOpenThing?.({ thing: item.id, workspace: item.workspace }),
          { "data-harness-open": item.id },
        );
        li.append(name, kind, openBtn);
        ul.appendChild(li);
      }
      replaceAll(listHost, ul);
    }
    errorLine.textContent = errorMsg;
  };

  const refresh = async () => {
    const version = ++refreshVersion;
    errorMsg = "";
    authDenied = false;
    const [metaRes, thingsRes] = await Promise.allSettled([
      fetchHarnessToolsMeta(shell),
      fetchThings(shell),
    ]);
    if (disposed || version !== refreshVersion) return;
    if (metaRes.status === "fulfilled") {
      meta = metaRes.value;
    } else if (isAuthDenied(metaRes.reason)) {
      authDenied = true;
      errorMsg = metaRes.reason instanceof Error ? metaRes.reason.message : String(metaRes.reason);
    }
    if (thingsRes.status === "fulfilled") {
      things = thingsRes.value.things || [];
    } else {
      things = [];
      if (isAuthDenied(thingsRes.reason)) authDenied = true;
      errorMsg = thingsRes.reason instanceof Error ? thingsRes.reason.message : String(thingsRes.reason);
    }
    if (authDenied) {
      meta = null;
      things = [];
    }
    paint();
  };

  paint();
  return {
    element: root,
    refresh,
    dispose() {
      disposed = true;
    },
  };
}
