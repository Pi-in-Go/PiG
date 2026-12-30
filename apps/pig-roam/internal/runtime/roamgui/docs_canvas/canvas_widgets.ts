// Sandboxed Canvas & HTML Widget Frame component (pure DOM, strict CSP).
// Ports declarative widget concepts from upstream canvas/ and strict sandboxed frame isolation
// from upstream html-widgets/.
// Security invariants:
// - Declarative widget trees NEVER parse raw HTML or emit inline style attributes.
// - Widget iframes ALWAYS set sandbox="" (empty token list: no scripts, no same-origin)
//   and NEVER use srcdoc.

import type { DocsCanvasApi } from "./api_client.ts";
import { docsCanvasMessages } from "./messages.ts";
import {
  btn,
  el,
  errorTextOf,
  isAuthRefusal,
  replaceAll,
  safeFrameUrl,
} from "./types.ts";

export type WidgetTone = "neutral" | "ok" | "warn" | "danger";

export interface WidgetFormField {
  readonly name: string;
  readonly label: string;
  readonly type: "text" | "select" | "checkbox";
  readonly placeholder?: string;
  readonly options?: readonly string[];
  readonly value?: string | boolean;
}

export type WidgetNode =
  | { readonly type: "card"; readonly title: string; readonly subtitle?: string; readonly children: readonly WidgetNode[] }
  | { readonly type: "text"; readonly text: string }
  | { readonly type: "badge"; readonly text: string; readonly tone?: WidgetTone }
  | { readonly type: "code"; readonly text: string }
  | { readonly type: "divider" }
  | { readonly type: "metric"; readonly label: string; readonly value: string; readonly delta?: string; readonly tone?: WidgetTone }
  | { readonly type: "metrics"; readonly items: readonly Extract<WidgetNode, { type: "metric" }>[] }
  | { readonly type: "list"; readonly ordered?: boolean; readonly items: readonly string[] }
  | { readonly type: "table"; readonly columns: readonly string[]; readonly rows: readonly (readonly string[])[] }
  | { readonly type: "form"; readonly title: string; readonly submitLabel?: string; readonly fields: readonly WidgetFormField[] };

const MAX_WIDGET_DEPTH = 8;
const MAX_WIDGET_NODES = 200;
const MAX_TEXT_LEN = 4000;

function isRecord(v: unknown): v is Record<string, unknown> {
  return Boolean(v) && typeof v === "object" && !Array.isArray(v);
}

function asStr(v: unknown, maxLen = MAX_TEXT_LEN): string | undefined {
  if (typeof v !== "string") return undefined;
  return v.slice(0, maxLen);
}

function asTone(v: unknown): WidgetTone {
  if (v === "ok" || v === "warn" || v === "danger") return v;
  return "neutral";
}

/** Validates untrusted JSON against the strict declarative widget schema. */
export function validateWidgetTree(raw: unknown): WidgetNode | null {
  let count = 0;

  const visit = (node: unknown, depth: number): WidgetNode | null => {
    if (depth > MAX_WIDGET_DEPTH || ++count > MAX_WIDGET_NODES) return null;
    if (!isRecord(node) || typeof node.type !== "string") return null;

    switch (node.type) {
      case "text": {
        const text = asStr(node.text);
        return text === undefined ? null : { type: "text", text };
      }
      case "badge": {
        const text = asStr(node.text, 120);
        return text === undefined ? null : { type: "badge", text, tone: asTone(node.tone) };
      }
      case "code": {
        const text = asStr(node.text);
        return text === undefined ? null : { type: "code", text };
      }
      case "divider":
        return { type: "divider" };
      case "metric": {
        const label = asStr(node.label, 120);
        const value = asStr(node.value, 120);
        if (label === undefined || value === undefined) return null;
        const delta = node.delta === undefined ? undefined : asStr(node.delta, 120);
        return { type: "metric", label, value, delta, tone: asTone(node.tone) };
      }
      case "metrics": {
        if (!Array.isArray(node.items)) return null;
        const items: Extract<WidgetNode, { type: "metric" }>[] = [];
        for (const item of node.items) {
          const parsed = visit(item, depth + 1);
          if (!parsed || parsed.type !== "metric") return null;
          items.push(parsed);
        }
        return { type: "metrics", items };
      }
      case "list": {
        if (!Array.isArray(node.items)) return null;
        const items: string[] = [];
        for (const item of node.items) {
          const s = asStr(item, 500);
          if (s === undefined) return null;
          items.push(s);
        }
        return { type: "list", ordered: Boolean(node.ordered), items };
      }
      case "table": {
        if (!Array.isArray(node.columns) || !Array.isArray(node.rows)) return null;
        const columns: string[] = [];
        for (const col of node.columns) {
          const s = asStr(col, 200);
          if (s === undefined) return null;
          columns.push(s);
        }
        const rows: string[][] = [];
        for (const r of node.rows) {
          if (!Array.isArray(r)) return null;
          const cells: string[] = [];
          for (const c of r) {
            const s = asStr(c, 500);
            if (s === undefined) return null;
            cells.push(s);
          }
          rows.push(cells);
        }
        return { type: "table", columns, rows };
      }
      case "form": {
        const title = asStr(node.title, 200);
        if (title === undefined || !Array.isArray(node.fields)) return null;
        const fields: WidgetFormField[] = [];
        for (const f of node.fields) {
          if (!isRecord(f)) return null;
          const name = asStr(f.name, 80);
          const label = asStr(f.label, 120);
          if (!name || !label) return null;
          if (f.type !== "text" && f.type !== "select" && f.type !== "checkbox") return null;
          const options = Array.isArray(f.options)
            ? f.options.filter((o): o is string => typeof o === "string").map((o) => o.slice(0, 120))
            : undefined;
          const placeholder = f.placeholder === undefined ? undefined : asStr(f.placeholder, 200);
          const value = typeof f.value === "boolean" || typeof f.value === "string" ? f.value : undefined;
          fields.push({ name, label, type: f.type, placeholder, options, value });
        }
        const submitLabel = node.submitLabel === undefined ? undefined : asStr(node.submitLabel, 80);
        return { type: "form", title, submitLabel, fields };
      }
      case "card": {
        const title = asStr(node.title, 200);
        if (title === undefined || !Array.isArray(node.children)) return null;
        const subtitle = node.subtitle === undefined ? undefined : asStr(node.subtitle, 400);
        const children: WidgetNode[] = [];
        for (const ch of node.children) {
          const parsed = visit(ch, depth + 1);
          if (!parsed) return null;
          children.push(parsed);
        }
        return { type: "card", title, subtitle, children };
      }
      default:
        return null;
    }
  };

  return visit(raw, 0);
}

export const PRESET_WIDGETS: Readonly<Record<string, WidgetNode>> = {
  overview: {
    type: "card",
    title: "PiG Roam Canvas Overview",
    subtitle: "Declarative DOM widget tree rendered under strict CSP.",
    children: [
      { type: "badge", text: "Strict CSP", tone: "ok" },
      {
        type: "list",
        items: [
          "Pure DOM nodes without raw markup parsing",
          "Zero inline attribute injection",
          "Isolated frame with empty sandbox attribute",
        ],
      },
      { type: "divider" },
      {
        type: "table",
        columns: ["Surface", "Mode", "Isolation"],
        rows: [
          ["Docs Viewer", "Pure Markdown AST", "textContent only"],
          ["Declarative Widgets", "Validated JSON Tree", "Schema-checked DOM"],
          ["HTML Widget Frame", "Validated URL", "sandbox=\"\""],
        ],
      },
    ],
  },
  metrics: {
    type: "card",
    title: "Workspace Summary",
    subtitle: "Sample metric cards for declarative dashboards.",
    children: [
      {
        type: "metrics",
        items: [
          { type: "metric", label: "Markdown Docs", value: "12", delta: "+2 this week", tone: "ok" },
          { type: "metric", label: "Active Skills", value: "5", delta: "~/.pig-roam", tone: "neutral" },
          { type: "metric", label: "Blocked Links", value: "0", delta: "URL guard active", tone: "ok" },
        ],
      },
    ],
  },
  form: {
    type: "form",
    title: "Widget Feedback",
    submitLabel: "Save Draft",
    fields: [
      { name: "note", label: "Note", type: "text", placeholder: "Summarize what PiG Roam should inspect..." },
      { name: "priority", label: "Priority", type: "select", options: ["low", "normal", "high"], value: "normal" },
      { name: "pin", label: "Pin card to workspace", type: "checkbox", value: false },
    ],
  },
};

export interface WidgetRenderOptions {
  readonly onFormSubmit?: (title: string, values: Record<string, string | boolean>) => void;
}

/** Renders a validated declarative WidgetNode strictly using pure DOM APIs. */
export function renderWidgetNode(node: WidgetNode, opts: WidgetRenderOptions = {}): HTMLElement {
  switch (node.type) {
    case "text":
      return el("p", "gdoc-muted", node.text);
    case "badge": {
      const toneClass =
        node.tone === "ok"
          ? "gdoc-badge gdoc-badge-ok"
          : node.tone === "warn"
            ? "gdoc-badge gdoc-badge-warn"
            : node.tone === "danger"
              ? "gdoc-badge gdoc-badge-danger"
              : "gdoc-badge";
      return el("span", toneClass, node.text);
    }
    case "code":
      return el("pre", "gdoc-source-pre", node.text);
    case "divider":
      return el("hr", "gdoc-md-hr");
    case "metric": {
      const toneClass =
        node.tone === "ok"
          ? "gdoc-metric gdoc-metric-ok"
          : node.tone === "warn"
            ? "gdoc-metric gdoc-metric-warn"
            : node.tone === "danger"
              ? "gdoc-metric gdoc-metric-danger"
              : "gdoc-metric";
      const box = el("div", toneClass);
      box.appendChild(el("span", "gdoc-metric-label", node.label));
      box.appendChild(el("span", "gdoc-metric-value", node.value));
      if (node.delta) box.appendChild(el("span", "gdoc-metric-delta", node.delta));
      return box;
    }
    case "metrics": {
      const row = el("div", "gdoc-widget-metrics");
      for (const item of node.items) {
        row.appendChild(renderWidgetNode(item, opts));
      }
      return row;
    }
    case "list": {
      const list = el(node.ordered ? "ol" : "ul", "gdoc-md-list");
      for (const item of node.items) {
        list.appendChild(el("li", "", item));
      }
      return list;
    }
    case "table": {
      const wrap = el("div", "gdoc-table-wrap");
      const table = el("table", "gdoc-table");
      const thead = el("thead", "");
      const hRow = el("tr", "");
      for (const col of node.columns) {
        hRow.appendChild(el("th", "", col));
      }
      thead.appendChild(hRow);
      const tbody = el("tbody", "");
      for (const r of node.rows) {
        const tr = el("tr", "");
        for (const cell of r) {
          tr.appendChild(el("td", "", cell));
        }
        tbody.appendChild(tr);
      }
      table.append(thead, tbody);
      wrap.appendChild(table);
      return wrap;
    }
    case "form": {
      const form = el("form", "gdoc-widget-card gdoc-widget-form");
      form.appendChild(el("h4", "gdoc-title", node.title));
      const controls: Array<{ name: string; input: HTMLInputElement | HTMLSelectElement; type: WidgetFormField["type"] }> = [];
      for (const field of node.fields) {
        if (field.type === "checkbox") {
          const label = el("label", "gdoc-check-label");
          const input = el("input", "");
          input.type = "checkbox";
          input.name = field.name;
          input.checked = Boolean(field.value);
          label.append(input, el("span", "", field.label));
          form.appendChild(label);
          controls.push({ name: field.name, input, type: field.type });
        } else if (field.type === "select") {
          const label = el("label", "gdoc-field-label", field.label);
          const select = el("select", "gdoc-select");
          select.name = field.name;
          for (const optVal of field.options ?? []) {
            const option = el("option", "", optVal);
            option.value = optVal;
            if (field.value === optVal) option.selected = true;
            select.appendChild(option);
          }
          label.appendChild(select);
          form.appendChild(label);
          controls.push({ name: field.name, input: select, type: field.type });
        } else {
          const label = el("label", "gdoc-field-label", field.label);
          const input = el("input", "gdoc-input");
          input.type = "text";
          input.name = field.name;
          if (field.placeholder) input.placeholder = field.placeholder;
          if (typeof field.value === "string") input.value = field.value;
          label.appendChild(input);
          form.appendChild(label);
          controls.push({ name: field.name, input, type: field.type });
        }
      }
      const submitBtn = el("button", "gdoc-btn gdoc-btn-primary", node.submitLabel ?? "Submit");
      submitBtn.type = "submit";
      form.appendChild(submitBtn);
      form.addEventListener("submit", (ev) => {
        ev.preventDefault();
        const values: Record<string, string | boolean> = {};
        for (const c of controls) {
          values[c.name] = c.type === "checkbox" ? (c.input as HTMLInputElement).checked : c.input.value;
        }
        opts.onFormSubmit?.(node.title, values);
      });
      return form;
    }
    case "card": {
      const card = el("div", "gdoc-widget-card");
      card.appendChild(el("h4", "gdoc-title", node.title));
      if (node.subtitle) card.appendChild(el("p", "gdoc-muted", node.subtitle));
      for (const ch of node.children) {
        card.appendChild(renderWidgetNode(ch, opts));
      }
      return card;
    }
  }
}

/**
 * Creates a strictly sandboxed widget iframe.
 * Always enforces empty sandbox="" (no scripts, no same-origin, no forms, no popups)
 * and rejects any URL that fails safeFrameUrl. Never sets srcdoc.
 */
export function createSandboxedFrame(rawUrl: string, title = docsCanvasMessages.frameTitle): HTMLIFrameElement | null {
  const safeUrl = safeFrameUrl(rawUrl);
  if (!safeUrl) return null;
  const iframe = el("iframe", "gdoc-iframe");
  iframe.setAttribute("sandbox", "");
  iframe.setAttribute("referrerpolicy", "no-referrer");
  iframe.setAttribute("loading", "lazy");
  iframe.setAttribute("title", title);
  iframe.removeAttribute("srcdoc");
  iframe.src = safeUrl;
  return iframe;
}

export interface CanvasWidgetsOptions {
  readonly api?: DocsCanvasApi;
}

export function renderCanvasWidgets(container: HTMLElement, opts: CanvasWidgetsOptions = {}): () => void {
  let disposed = false;
  let authBlocked = false;
  let activeMode: "widgets" | "frame" = "widgets";
  let currentWidget: WidgetNode | null = PRESET_WIDGETS.overview!;
  let jsonText = JSON.stringify(currentWidget, null, 2);
  let formOutput = "";
  let frameUrl = "";
  let frameError = "";
  let widgetError = "";
  let authError = "";

  const root = el("div", "gdoc-panel");
  root.setAttribute("data-gdoc-panel", "canvas");

  const head = el("div", "gdoc-head");
  head.appendChild(el("h3", "gdoc-title", docsCanvasMessages.canvasTitle));
  head.appendChild(el("span", "gdoc-badge gdoc-badge-ok", docsCanvasMessages.sandboxBadge));

  const note = el("p", "gdoc-muted", docsCanvasMessages.canvasNote);

  const modeBar = el("div", "gdoc-toolbar");
  const widgetsTabBtn = btn(docsCanvasMessages.modeWidgets, "gdoc-btn gdoc-btn-active", () => {
    if (authBlocked) return;
    activeMode = "widgets";
    paint();
  });
  widgetsTabBtn.setAttribute("data-gdoc-canvas-mode", "widgets");
  const frameTabBtn = btn(docsCanvasMessages.modeFrame, "gdoc-btn", () => {
    if (authBlocked) return;
    activeMode = "frame";
    paint();
  });
  frameTabBtn.setAttribute("data-gdoc-canvas-mode", "frame");
  modeBar.append(widgetsTabBtn, frameTabBtn);

  const alertHost = el("div", "");
  const bodyHost = el("div", "gdoc-canvas-surface");
  root.append(head, note, modeBar, alertHost, bodyHost);
  replaceAll(container, root);

  const syncTopControls = () => {
    widgetsTabBtn.disabled = authBlocked;
    frameTabBtn.disabled = authBlocked;
    widgetsTabBtn.className = activeMode === "widgets" ? "gdoc-btn gdoc-btn-active" : "gdoc-btn";
    frameTabBtn.className = activeMode === "frame" ? "gdoc-btn gdoc-btn-active" : "gdoc-btn";
    const controls = bodyHost.querySelectorAll("button, input, textarea, select");
    for (const c of controls) {
      (c as HTMLButtonElement).disabled = authBlocked;
    }
  };

  const failClosed = (err: unknown) => {
    authBlocked = true;
    currentWidget = null;
    jsonText = "";
    formOutput = "";
    frameUrl = "";
    frameError = "";
    widgetError = "";
    authError = errorTextOf(err, docsCanvasMessages.authRequired);
    paint();
  };

  const paintAlert = () => {
    const msg = authError || (activeMode === "widgets" ? widgetError : frameError);
    if (!msg) {
      replaceAll(alertHost);
      return;
    }
    const alert = el("div", "gdoc-alert", msg);
    alert.setAttribute("role", "alert");
    replaceAll(alertHost, alert);
  };

  const applyPreset = (key: string) => {
    if (authBlocked) return;
    const preset = PRESET_WIDGETS[key];
    if (!preset) return;
    currentWidget = preset;
    jsonText = JSON.stringify(preset, null, 2);
    widgetError = "";
    formOutput = "";
    paint();
  };

  const paint = () => {
    paintAlert();
    if (authBlocked) {
      replaceAll(bodyHost);
      syncTopControls();
      return;
    }

    if (activeMode === "widgets") {
      const presetBar = el("div", "gdoc-actions");
      presetBar.append(
        btn(docsCanvasMessages.presetOverview, "gdoc-btn", () => applyPreset("overview")),
        btn(docsCanvasMessages.presetMetrics, "gdoc-btn", () => applyPreset("metrics")),
        btn(docsCanvasMessages.presetForm, "gdoc-btn", () => applyPreset("form")),
      );

      const preview = el("div", "gdoc-canvas-surface");
      if (currentWidget) {
        preview.appendChild(
          renderWidgetNode(currentWidget, {
            onFormSubmit: (_title, values) => {
              formOutput = JSON.stringify(values, null, 2);
              paint();
            },
          }),
        );
      }

      const formOutNodes: Node[] = [];
      if (formOutput) {
        formOutNodes.push(el("p", "gdoc-ok", docsCanvasMessages.widgetFormSubmitted));
        formOutNodes.push(el("pre", "gdoc-source-pre", formOutput));
      }

      const editorLabel = el("label", "gdoc-field-label", docsCanvasMessages.widgetJsonLabel);
      const textarea = el("textarea", "gdoc-textarea");
      textarea.value = jsonText;
      textarea.setAttribute("aria-label", docsCanvasMessages.widgetJsonLabel);
      textarea.addEventListener("input", () => {
        jsonText = textarea.value;
      });
      editorLabel.appendChild(textarea);

      const applyBtn = btn(docsCanvasMessages.applyWidgets, "gdoc-btn gdoc-btn-primary", () => {
        if (authBlocked) return;
        try {
          const parsed = JSON.parse(textarea.value);
          const validated = validateWidgetTree(parsed);
          if (!validated) {
            widgetError = docsCanvasMessages.widgetJsonError;
            paintAlert();
            return;
          }
          currentWidget = validated;
          jsonText = JSON.stringify(validated, null, 2);
          widgetError = "";
          formOutput = "";
          paint();
        } catch {
          widgetError = docsCanvasMessages.widgetJsonError;
          paintAlert();
        }
      });
      applyBtn.setAttribute("data-gdoc-action", "apply-widgets");

      replaceAll(bodyHost, presetBar, preview, ...formOutNodes, editorLabel, applyBtn);
    } else {
      const hint = el("p", "gdoc-muted", docsCanvasMessages.frameHint);
      const urlLabel = el("label", "gdoc-field-label", docsCanvasMessages.frameUrlLabel);
      const urlInput = el("input", "gdoc-input");
      urlInput.type = "text";
      urlInput.value = frameUrl;
      urlInput.placeholder = docsCanvasMessages.frameUrlPlaceholder;
      urlInput.setAttribute("aria-label", docsCanvasMessages.frameUrlLabel);
      urlLabel.appendChild(urlInput);

      const actions = el("div", "gdoc-actions");
      const loadBtn = btn(docsCanvasMessages.frameLoad, "gdoc-btn gdoc-btn-primary", () => {
        if (authBlocked) return;
        const candidate = urlInput.value.trim();
        const safe = safeFrameUrl(candidate);
        if (!safe) {
          frameUrl = "";
          frameError = docsCanvasMessages.frameInvalidUrl;
          paint();
          return;
        }
        frameUrl = safe;
        frameError = "";
        paint();
      });
      loadBtn.setAttribute("data-gdoc-action", "load-frame");

      const clearBtn = btn(docsCanvasMessages.frameClear, "gdoc-btn", () => {
        if (authBlocked) return;
        frameUrl = "";
        frameError = "";
        paint();
      });
      clearBtn.setAttribute("data-gdoc-action", "clear-frame");

      actions.append(loadBtn, clearBtn);

      const frameHost = el("div", "gdoc-frame-panel");
      if (frameUrl) {
        const iframe = createSandboxedFrame(frameUrl);
        if (iframe) {
          frameHost.appendChild(iframe);
        } else {
          frameError = docsCanvasMessages.frameInvalidUrl;
          frameUrl = "";
          paintAlert();
          frameHost.appendChild(el("p", "gdoc-muted", docsCanvasMessages.frameEmpty));
        }
      } else {
        frameHost.appendChild(el("p", "gdoc-muted", docsCanvasMessages.frameEmpty));
      }

      replaceAll(bodyHost, hint, urlLabel, actions, frameHost);
    }

    syncTopControls();
  };

  paint();

  // Probe auth lazily if API adapter is provided so a 401/403 workspace fails closed.
  if (opts.api) {
    void opts.api.listRecentWorkspaces().catch((err) => {
      if (disposed) return;
      if (isAuthRefusal(err)) failClosed(err);
    });
  }

  return () => {
    disposed = true;
  };
}
