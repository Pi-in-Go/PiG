// @pig-roam/gui-ports-addr web facet entrypoint.
// Ports upstream ports/ + public-address/ into strict-CSP pure-DOM modules.
// Registers ONLY in inspector slot (orders 63-64), coding inspector tab, tool cards, and palette actions.

import { defineFacet, type FacetHost } from "@pig-roam/app/v1/web";
import { renderAddressPanel } from "./address_panel.ts";
import { createPortsAddrApi } from "./api_client.ts";
import { renderForwardsPanel } from "./forwards_panel.ts";
import { portsAddrMessages as msg } from "./messages.ts";
import { registerPortsToolCards } from "./tool_cards.ts";
import { btn, el, ensureStylesheet, PLUGIN_ID, replaceAll, type ShellLike } from "./types.ts";

function renderHub(container: HTMLElement, shell: ShellLike): () => void {
  const api = createPortsAddrApi(shell);
  const wrap = el("div", "gpa-hub");
  const tabs = el("div", "gpa-tabs");
  const body = el("div", "gpa-hub-body");

  let active: "forwards" | "address" = "forwards";
  let bodyDispose: (() => void) | null = null;

  const paint = () => {
    bodyDispose?.();
    bodyDispose = null;

    const makeTab = (id: typeof active, label: string) => {
      const b = btn(label, active === id ? "gpa-tab gpa-tab-active" : "gpa-tab", () => {
        active = id;
        paint();
      });
      b.setAttribute("data-gpa-tab", id);
      return b;
    };

    replaceAll(
      tabs,
      makeTab("forwards", msg.forwardsTab),
      makeTab("address", msg.addressTab),
    );

    if (active === "forwards") {
      bodyDispose = renderForwardsPanel(body, api);
    } else {
      bodyDispose = renderAddressPanel(body, api);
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
      order: 63,
      render(container, ctx) {
        return renderHub(container, (ctx?.shell ?? shell) as ShellLike);
      },
    }),
  );

  disposers.push(
    host.registerView({
      id: "gui-ports-forwards",
      slot: "inspector",
      title: msg.forwardsTitle,
      order: 63,
      render(container, ctx) {
        return renderForwardsPanel(container, createPortsAddrApi((ctx?.shell ?? shell) as ShellLike));
      },
    }),
  );

  disposers.push(
    host.registerView({
      id: "gui-public-address",
      slot: "inspector",
      title: msg.addressTitle,
      order: 64,
      render(container, ctx) {
        return renderAddressPanel(container, createPortsAddrApi((ctx?.shell ?? shell) as ShellLike));
      },
    }),
  );

  if (typeof host.registerToolCard === "function") {
    disposers.push(registerPortsToolCards(host));
  }

  if (typeof host.registerPaletteAction === "function") {
    disposers.push(
      host.registerPaletteAction({
        id: "gui-ports-addr-open",
        label: "Open Ports & Address",
        category: msg.hubLabel,
        keywords: "port forward loopback address health resources tailscale lan",
        run: () => {
          shell.setState?.({ activeInspectorTab: PLUGIN_ID });
        },
      }),
    );
  }

  host.onDispose(() => {
    while (disposers.length) disposers.pop()?.();
  });
});
