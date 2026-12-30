// @pig-roam/gui-agent-to-agent web facet entrypoint.
// Strict-CSP pure-DOM modules.
// Registers ONLY in inspector slot (orders 75-76), coding inspector tab (order 75), and tool cards.

import { defineFacet, type FacetHost } from "@pig-roam/app/v1/web";
import { createAgentToAgentApi } from "./api_client.ts";
import { renderInboxPanel } from "./inbox_panel.ts";
import { a2aMessages as msg } from "./messages.ts";
import { renderMessagesPanel } from "./messages_panel.ts";
import { registerA2AToolCards } from "./tool_cards.ts";
import { btn, el, ensureStylesheet, PLUGIN_ID, replaceAll, type ShellLike } from "./types.ts";

function resolveActiveSessionId(shell: ShellLike): string | undefined {
  const state = shell.getState?.() ?? {};
  if (typeof state.activeDurableId === "string" && state.activeDurableId.trim()) {
    return state.activeDurableId.trim();
  }
  if (typeof state.activeSessionId === "string" && state.activeSessionId.trim()) {
    return state.activeSessionId.trim();
  }
  return undefined;
}

function renderHub(container: HTMLElement, shell: ShellLike): () => void {
  const api = createAgentToAgentApi(shell);
  const activeSessionId = resolveActiveSessionId(shell);

  const wrap = el("div", "ga2a-hub");
  const tabs = el("div", "ga2a-tabs");
  const body = el("div", "ga2a-hub-body");

  let active: "messages" | "inbox" = "messages";
  let bodyDispose: (() => void) | null = null;

  const paint = () => {
    bodyDispose?.();
    bodyDispose = null;

    const makeTab = (id: typeof active, label: string) => {
      const b = btn(label, active === id ? "ga2a-tab ga2a-tab-active" : "ga2a-tab", () => {
        active = id;
        paint();
      });
      b.setAttribute("data-ga2a-tab", id);
      return b;
    };

    replaceAll(tabs, makeTab("messages", msg.messagesTab), makeTab("inbox", msg.inboxTab));

    if (active === "messages") {
      bodyDispose = renderMessagesPanel(body, api, { activeSessionId });
    } else {
      bodyDispose = renderInboxPanel(body, api, { activeSessionId });
    }
  };

  wrap.append(tabs, body);
  replaceAll(container, wrap);
  paint();

  return () => {
    bodyDispose?.();
    bodyDispose = null;
  };
}

export default defineFacet((host: FacetHost) => {
  const shell = host.shell as ShellLike;
  ensureStylesheet(shell);

  const disposers: Array<() => void> = [];

  disposers.push(
    host.registerCodingInspectorTab({
      id: PLUGIN_ID,
      label: msg.hubLabel,
      order: 75,
      render(container, ctx) {
        return renderHub(container, (ctx?.shell ?? shell) as ShellLike);
      },
    }),
  );

  disposers.push(
    host.registerView({
      id: "gui-agent-to-agent.messages",
      slot: "inspector",
      title: msg.messagesTitle,
      order: 75,
      render(container, ctx) {
        const s = (ctx?.shell ?? shell) as ShellLike;
        return renderMessagesPanel(container, createAgentToAgentApi(s), {
          activeSessionId: resolveActiveSessionId(s),
        });
      },
    }),
  );

  disposers.push(
    host.registerView({
      id: "gui-agent-to-agent.inbox",
      slot: "inspector",
      title: msg.inboxTitle,
      order: 76,
      render(container, ctx) {
        const s = (ctx?.shell ?? shell) as ShellLike;
        return renderInboxPanel(container, createAgentToAgentApi(s), {
          activeSessionId: resolveActiveSessionId(s),
        });
      },
    }),
  );

  if (typeof host.registerToolCard === "function") {
    disposers.push(registerA2AToolCards(host));
  }

  host.onDispose(() => {
    while (disposers.length) disposers.pop()?.();
  });
});
