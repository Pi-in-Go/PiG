// Pure TypeScript web facet entrypoint for @pig-roam/gui-things.
// Ports apps/p4/plugins/things/web.tsx into CSP-strict DOM components registered on the PiG Roam shell.
import { defineFacet, type FacetHost } from "@pig-roam/app/v1/web";
import { ensureStylesheet, mountThingsPanel } from "./panel.ts";

export * from "./types.ts";
export * from "./rows.ts";
export * from "./row-sheet.ts";
export * from "./title-row.ts";
export * from "./picker-shell.ts";
export * from "./privacy-share.ts";
export * from "./sheets-and-links.ts";
export * from "./people.ts";
export * from "./boundaries.ts";
export * from "./confirm-popover.ts";
export * from "./file-policy-lines.ts";
export * from "./qr-code.ts";
export * from "./panel.ts";

export default defineFacet((host: FacetHost) => {
  ensureStylesheet(host.shell);
  const disposers = [
    host.registerView({
      id: "p4-gui-things",
      slot: "inspector",
      title: "Things Views",
      order: 92,
      render(container, ctx) {
        const { person, onChanged } = ctx as { person?: string; onChanged?: () => void };
        return mountThingsPanel(container, ctx.shell, person ? { person, onChanged } : undefined);
      },
    }),
    host.registerCodingInspectorTab({
      id: "gui-things",
      label: "Things",
      order: 92,
      render(container, ctx) {
        return mountThingsPanel(container, ctx.shell);
      },
    }),
  ];
  host.onDispose(() => {
    for (const d of disposers) d();
  });
});
