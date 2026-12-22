// Pure DOM port of apps/p4/plugins/things/app-cannot-show.tsx, hosted-view.tsx, page-view.tsx, and settings-up.tsx.
import { type PathRow, type Target, type ViewId, type WorkspaceId, el } from "./types.ts";

export const SETTINGS = { kind: "settings" } as const;

export function NotAvailableView(message = "Not available"): HTMLElement {
  return el(
    "div",
    { className: "pt-empty", data: { "data-things-not-available": "" } },
    el("h2", { className: "pt-empty-title", text: message }),
    el("p", { className: "pt-note", text: "This view is not available for the current place." })
  );
}

export function NoView(): HTMLElement {
  return el(
    "div",
    { className: "pt-empty", data: { "data-things-no-view": "" } },
    el("h2", { className: "pt-empty-title", text: "Not available" }),
    el("p", { className: "pt-note", text: "No registered view applies to this target." })
  );
}

export interface AppTileOption {
  readonly id: ViewId;
  readonly title: string;
}

export interface AppCannotShowProps {
  readonly app: ViewId;
  readonly appTitle?: string;
  readonly target: Target;
  readonly pathRows: readonly PathRow[];
  readonly defaultUrl?: string;
  readonly loadingDefault?: boolean;
  readonly otherApps?: readonly AppTileOption[];
  readonly onOpenDefault?: (url: string) => void;
  readonly onOpenApp?: (appId: ViewId) => void;
}

export function AppCannotShowView({
  app,
  appTitle,
  pathRows,
  defaultUrl,
  loadingDefault = false,
  otherApps = [],
  onOpenDefault,
  onOpenApp,
}: AppCannotShowProps): HTMLElement | null {
  if (pathRows.length === 0) return null;
  const last = pathRows[pathRows.length - 1];
  const placeName = last.name || last.kind;
  const shownApp = appTitle || app;

  const root = el("div", { className: "pt-empty", data: { "data-things-app-cannot-show": app } });
  root.appendChild(el("h2", { className: "pt-empty-title", text: `${shownApp} can't show ${placeName}.` }));

  if (defaultUrl || loadingDefault) {
    const btn = el("button", {
      className: "pt-btn pt-btn-primary",
      type: "button",
      text: "Open with its default",
      disabled: loadingDefault,
      data: { "data-things-open-default": "" },
    });
    btn.addEventListener("click", () => {
      if (!loadingDefault && defaultUrl) onOpenDefault?.(defaultUrl);
    });
    root.appendChild(btn);
  }

  if (otherApps.length > 0) {
    root.appendChild(el("p", { className: "pt-note", text: "Or open it in:" }));
    const tiles = el("div", { className: "pt-tile-row" });
    for (const tile of otherApps) {
      const tbtn = el("button", {
        className: "pt-btn",
        type: "button",
        text: tile.title,
        data: { "data-things-app-tile": tile.id },
      });
      tbtn.addEventListener("click", () => onOpenApp?.(tile.id));
      tiles.appendChild(tbtn);
    }
    root.appendChild(tiles);
  }
  return root;
}

export interface HostedViewProps {
  readonly target: Target;
  readonly view: ViewId;
  readonly offeredViews: readonly ViewId[];
  readonly status?: "ready" | "loading" | "denied" | "none";
  readonly piece?: readonly string[];
  readonly renderView?: (target: Target, piece: readonly string[]) => Node;
}

export function HostedViewPart({
  target,
  view,
  offeredViews,
  status = "ready",
  piece = [],
  renderView,
}: HostedViewProps): HTMLElement | null {
  const frame = el("div", { className: "pt-hosted-view", data: { "data-things-hosted-view": view } });
  if (status === "loading") return null;
  if (status === "none") {
    frame.appendChild(NoView());
    return frame;
  }
  if (status === "denied" || !offeredViews.includes(view) || !renderView) {
    frame.appendChild(NotAvailableView("Not available"));
    return frame;
  }
  frame.appendChild(renderView(target, piece));
  return frame;
}

export type PageDecision =
  | { readonly kind: "loading" }
  | { readonly kind: "denied"; readonly refused?: boolean }
  | { readonly kind: "unknown" | "nothing" | "me" }
  | {
      readonly kind: "app";
      readonly appId: ViewId;
      readonly render: () => Node;
    }
  | {
      readonly kind: "target";
      readonly target: Target;
      readonly content:
        | { readonly kind: "view"; readonly render: () => Node }
        | { readonly kind: "settings"; readonly render: () => Node }
        | { readonly kind: "none" };
    };

export function PageViewPart(decision: PageDecision): HTMLElement | null {
  switch (decision.kind) {
    case "loading":
    case "me":
    case "unknown":
    case "nothing":
      return null;
    case "denied":
      return NotAvailableView("Not available");
    case "app":
      return el("div", { className: "pt-page-view", data: { "data-things-page-app": decision.appId } }, decision.render());
    case "target": {
      if (decision.content.kind === "none") return NoView();
      return el(
        "div",
        { className: "pt-page-view", data: { "data-things-page-kind": decision.content.kind } },
        decision.content.render()
      );
    }
  }
}

export interface SettingsUpProps {
  readonly to: WorkspaceId | null | undefined;
  readonly placeName: string;
  readonly present: boolean;
  readonly onOpenSettings: (workspace: WorkspaceId) => void;
}

export function SettingsUp({ to, placeName, present, onOpenSettings }: SettingsUpProps): HTMLElement | null {
  if (!to || !present) return null;
  const btn = el("button", {
    className: "pt-btn pt-btn-tertiary",
    type: "button",
    text: `‹ ${placeName} Settings`,
    data: { "data-things-settings-up": to },
  });
  btn.addEventListener("click", () => onOpenSettings(to));
  return btn;
}
