// Web facet entrypoint for @pig-roam/gui-subagents-ops (ID: gui-subagents-ops).
// Ports upstream v1.10.0 plugins/{subagents,control,harness,environments,host-bridge}
// onto PiG Roam's CSP-strict pure-TypeScript plugin host.

import { defineFacet } from "@pig-roam/app/v1/web";
import {
  CONTROL_APPLY_TOOL,
  CONTROL_RESTART_TOOL,
  createControlPanel,
  renderControlToolCard,
} from "./control-cards.ts";
import { createEnvironmentsPanel } from "./environments-panel.ts";
import { createHarnessPanel, HARNESS_OPEN_TOOL, renderHarnessOpenCard } from "./harness-cards.ts";
import { createHostBridgePanel } from "./host-bridge-panel.ts";
import {
  CONTROL_MESSAGES,
  ENVIRONMENTS_MESSAGES,
  HOST_BRIDGE_MESSAGES,
  SUBAGENTS_MESSAGES,
} from "./messages.ts";
import { createSubagentsPanel, renderSubagentToolCard, SUBAGENT_TOOL } from "./subagents-bar.ts";
import {
  btn,
  clearEl,
  el,
  ensureStylesheet,
  PACKAGE_NAME,
  PLUGIN_ID,
  replaceAll,
  type ShellLike,
  type ToolCallInput,
} from "./types.ts";

export { PACKAGE_NAME, PLUGIN_ID };

type OpsTab = "subagents" | "control" | "environments" | "host-bridge";

export default defineFacet((host) => {
  const shell = host.shell as ShellLike;
  ensureStylesheet(shell);

  const disposers: Array<() => void> = [];
  let requestedTab: OpsTab = "subagents";
  /** Switches the tab of each workspace on screen. */
  const openWorkspaces = new Set<(tab: OpsTab) => void>();

  const openConversation = (conversationId: string) => {
    // Selecting names the conversation and marks it loading in one step; naming it first would show the messages
    // still on screen as its own.
    if (shell.selectDurableConversation) {
      shell.setState?.({ activeRoute: "coding" });
      void shell.selectDurableConversation(conversationId);
    } else {
      shell.setState?.({ activeDurableId: conversationId, activeRoute: "coding" });
    }
  };

  const openThing = (target: { thing: string; workspace?: string }) => {
    shell.setState?.({ activeRoute: "coding" });
    void target;
  };

  const mountWorkspace = (container: HTMLElement, initialTab: OpsTab = requestedTab): (() => void) => {
    clearEl(container);
    const wrap = el("div", "pso-workspace", { "data-subagents-ops-workspace": "" });
    const tabs = el("div", "pso-tabs", { role: "tablist" });
    const body = el("div", "pso-body");
    wrap.append(tabs, body);
    container.appendChild(wrap);

    let activeTab: OpsTab = initialTab;
    let bodyDispose: (() => void) | null = null;

    const showTab = (next: OpsTab) => {
      activeTab = next;
      requestedTab = next;
      paint();
    };

    const paint = () => {
      bodyDispose?.();
      bodyDispose = null;

      const tabSpec: Array<{ id: OpsTab; label: string }> = [
        { id: "subagents", label: SUBAGENTS_MESSAGES.plugin },
        { id: "control", label: `${CONTROL_MESSAGES.plugin} & Harness` },
        { id: "environments", label: ENVIRONMENTS_MESSAGES.plugin },
        { id: "host-bridge", label: HOST_BRIDGE_MESSAGES.plugin },
      ];
      replaceAll(
        tabs,
        ...tabSpec.map((item) =>
          btn(
            item.label,
            activeTab === item.id ? "pso-tab-btn pso-tab-active" : "pso-tab-btn",
            () => showTab(item.id),
            {
              role: "tab",
              "aria-selected": String(activeTab === item.id),
              "data-pso-tab": item.id,
            },
          ),
        ),
      );

      if (activeTab === "subagents") {
        const panel = createSubagentsPanel({
          shell,
          onFocusAgent: (ag) => openConversation(ag.conversation),
        });
        replaceAll(body, panel.element);
        void panel.refresh();
        bodyDispose = () => panel.dispose();
      } else if (activeTab === "control") {
        const ctrl = createControlPanel(shell);
        const harn = createHarnessPanel(shell, openThing);
        replaceAll(body, ctrl.element, harn.element);
        void ctrl.refresh();
        void harn.refresh();
        bodyDispose = () => {
          ctrl.dispose();
          harn.dispose();
        };
      } else if (activeTab === "environments") {
        const env = createEnvironmentsPanel(shell);
        replaceAll(body, env.element);
        void env.refresh();
        bodyDispose = () => env.dispose();
      } else {
        const hb = createHostBridgePanel(shell);
        replaceAll(body, hb.element);
        void hb.refresh();
        bodyDispose = () => hb.dispose();
      }
    };

    paint();
    openWorkspaces.add(showTab);
    return () => {
      openWorkspaces.delete(showTab);
      bodyDispose?.();
      bodyDispose = null;
    };
  };

  // Coding inspector tab (required id: "gui-subagents-ops").
  disposers.push(
    host.registerCodingInspectorTab({
      id: PLUGIN_ID,
      label: "Subagents & Ops",
      order: 68,
      render: (container) => mountWorkspace(container, requestedTab),
    }),
  );

  // Inspector views only (orders 68..71).
  disposers.push(
    host.registerView({
      id: `${PLUGIN_ID}.subagents`,
      slot: "inspector",
      title: SUBAGENTS_MESSAGES.plugin,
      order: 68,
      render: (container) => {
        clearEl(container);
        const panel = createSubagentsPanel({
          shell,
          onFocusAgent: (ag) => openConversation(ag.conversation),
        });
        container.appendChild(panel.element);
        void panel.refresh();
        return () => panel.dispose();
      },
    }),
  );

  disposers.push(
    host.registerView({
      id: `${PLUGIN_ID}.control`,
      slot: "inspector",
      title: `${CONTROL_MESSAGES.plugin} & Harness`,
      order: 69,
      render: (container) => {
        clearEl(container);
        const ctrl = createControlPanel(shell);
        const harn = createHarnessPanel(shell, openThing);
        container.append(ctrl.element, harn.element);
        void ctrl.refresh();
        void harn.refresh();
        return () => {
          ctrl.dispose();
          harn.dispose();
        };
      },
    }),
  );

  disposers.push(
    host.registerView({
      id: `${PLUGIN_ID}.environments`,
      slot: "inspector",
      title: ENVIRONMENTS_MESSAGES.plugin,
      order: 70,
      render: (container) => {
        clearEl(container);
        const env = createEnvironmentsPanel(shell);
        container.appendChild(env.element);
        void env.refresh();
        return () => env.dispose();
      },
    }),
  );

  disposers.push(
    host.registerView({
      id: `${PLUGIN_ID}.host-bridge`,
      slot: "inspector",
      title: HOST_BRIDGE_MESSAGES.plugin,
      order: 71,
      render: (container) => {
        clearEl(container);
        const hb = createHostBridgePanel(shell);
        container.appendChild(hb.element);
        void hb.refresh();
        return () => hb.dispose();
      },
    }),
  );

  // Non-colliding tool cards for subagent, control apply/restart, and harness open.
  if (typeof host.registerToolCard === "function") {
    disposers.push(
      host.registerToolCard({
        id: `${PLUGIN_ID}.card.subagent`,
        match: (name) => name === SUBAGENT_TOOL,
        order: 68,
        render: (container, tool) =>
          renderSubagentToolCard(container, tool as ToolCallInput, openConversation),
      }),
    );
    disposers.push(
      host.registerToolCard({
        id: `${PLUGIN_ID}.card.control-apply`,
        match: (name) => name === CONTROL_APPLY_TOOL,
        order: 69,
        render: (container, tool) =>
          renderControlToolCard(container, tool as ToolCallInput, "apply"),
      }),
    );
    disposers.push(
      host.registerToolCard({
        id: `${PLUGIN_ID}.card.control-restart`,
        match: (name) => name === CONTROL_RESTART_TOOL,
        order: 69,
        render: (container, tool) =>
          renderControlToolCard(container, tool as ToolCallInput, "restart"),
      }),
    );
    disposers.push(
      host.registerToolCard({
        id: `${PLUGIN_ID}.card.harness-open`,
        match: (name) => name === HARNESS_OPEN_TOOL,
        order: 70,
        render: (container, tool) =>
          renderHarnessOpenCard(container, tool as ToolCallInput, {
            shell,
            onOpenThing: openThing,
          }),
      }),
    );
  }

  // Command palette actions.
  const paletteEntries: Array<{ id: string; label: string; category: string; keywords: string; tab: OpsTab }> = [
    {
      id: `${PLUGIN_ID}.open-subagents`,
      label: "Open Subagents",
      category: "Subagents",
      keywords: "subagents agents runs stop archive",
      tab: "subagents",
    },
    {
      id: `${PLUGIN_ID}.open-control`,
      label: "Open Control & Apply",
      category: "Control",
      keywords: "control apply restart plugins harness",
      tab: "control",
    },
    {
      id: `${PLUGIN_ID}.open-environments`,
      label: "Open Machines",
      category: "Machines",
      keywords: "machines environments ssh hosts device",
      tab: "environments",
    },
    {
      id: `${PLUGIN_ID}.open-host-bridge`,
      label: "Open Host Bridge & Sessions",
      category: "Host Bridge",
      keywords: "host bridge spec sign-in revoke session",
      tab: "host-bridge",
    },
  ];
  for (const entry of paletteEntries) {
    disposers.push(
      host.registerPaletteAction({
        id: entry.id,
        label: entry.label,
        category: entry.category,
        keywords: entry.keywords,
        run: () => {
          requestedTab = entry.tab;
          shell.setState?.({ activeRoute: "coding" });
          for (const showTab of [...openWorkspaces]) showTab(entry.tab);
        },
      }),
    );
  }

  const cleanup = () => {
    while (disposers.length > 0) {
      disposers.pop()?.();
    }
  };
  if (typeof host.onDispose === "function") {
    host.onDispose(cleanup);
  }
  return cleanup;
});
