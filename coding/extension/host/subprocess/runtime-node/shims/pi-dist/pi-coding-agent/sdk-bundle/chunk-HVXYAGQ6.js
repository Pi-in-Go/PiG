import {
  SETTINGS_DEFAULTS
} from "./chunk-M6RJ3OVS.js";
import {
  VisualLinePreview,
  getTextOutput,
  replaceTabs,
  startToolTimer,
  str,
  toolTimerText
} from "./chunk-OZJYEDQX.js";
import {
  CodeHighlighter,
  keyHint
} from "./chunk-PDYDLWAV.js";
import {
  getDocsPath
} from "./chunk-EGA45G2S.js";
import {
  __name
} from "./chunk-FIOAHQVQ.js";

// pi-dist/pi-coding-agent/extensions/codemode/tool.js
import { join } from "node:path";
import { describeToolOutput, toCodemodeIdentifier } from "../../pi-codemode/declarations.js";
import { CODEMODE_DESCRIPTION, codemodeSection } from "../../pi-codemode/discovery.js";
import { CODEMODE_SOURCE_GRAMMAR } from "../../pi-codemode/source.js";
import { Type } from "../../../typebox.mjs";

// pi-dist/pi-coding-agent/extensions/codemode/execute.lazy.js
var loadCodemodeExecutor = /* @__PURE__ */ __name(() => import("./chunk-43EAIU6J.js"), "loadCodemodeExecutor");

// pi-dist/pi-coding-agent/extensions/codemode/renderer.js
import { Container, Spacer, Text } from "../../../pi-tui.mjs";
var CODE_PREVIEW_LINES = 10;
var CALL_PREVIEW_COUNT = 8;
var OUTPUT_PREVIEW_LINES = 5;
var COLLAPSED_ARGS_CHARS = 80;
var SCRIPT_HEADER = /^Script (completed|failed)\nWall time [\d.]+ seconds\nOutput:\n$/;
function expandHint(theme, hidden, noun) {
  return `${theme.fg("muted", `... (${hidden} more ${noun},`)} ${keyHint("app.tools.expand", "to expand")}${theme.fg("muted", ")")}`;
}
__name(expandHint, "expandHint");
function formatDuration(ms) {
  if (ms === void 0)
    return "";
  return ms < 1e3 ? `${Math.round(ms)}ms` : `${(ms / 1e3).toFixed(1)}s`;
}
__name(formatDuration, "formatDuration");
function formatCost(cost) {
  return `$${cost >= 0.01 ? cost.toFixed(2) : cost.toPrecision(2)}`;
}
__name(formatCost, "formatCost");
function statusIcon(call, theme) {
  switch (call.status) {
    case "running":
      return theme.fg("warning", "\u2026");
    case "ok":
      return theme.fg("success", "\u2713");
    case "error":
      return theme.fg("error", "\u2717");
    case "cancelled":
      return theme.fg("muted", "\u2298");
  }
}
__name(statusIcon, "statusIcon");
function formatCall(call, theme, expanded) {
  const args = !expanded && call.args.length > COLLAPSED_ARGS_CHARS ? `${call.args.slice(0, COLLAPSED_ARGS_CHARS - 3)}...` : call.args;
  const duration = formatDuration(call.durationMs);
  let line = `${statusIcon(call, theme)} ${theme.fg("toolTitle", call.name)}`;
  if (args)
    line += ` ${theme.fg("muted", args)}`;
  if (duration)
    line += ` ${theme.fg("dim", duration)}`;
  if (call.cost)
    line += ` ${theme.fg("dim", formatCost(call.cost))}`;
  if (expanded && call.error)
    line += `
    ${theme.fg("error", call.error.split("\n").join("\n    "))}`;
  return line;
}
__name(formatCall, "formatCall");
var codemodeRenderers = {
  renderCall(args, theme, context) {
    startToolTimer(context);
    const code = str(args?.code);
    const title = theme.fg("toolTitle", theme.bold("codemode"));
    const component = context.lastComponent ?? new Container();
    component.clear();
    if (code === null) {
      component.addChild(new Text(`${title} ${theme.fg("error", "[invalid arg]")}`, 0, 0));
      return component;
    }
    component.addChild(new Text(title, 0, 0));
    if (code) {
      const state = context.state;
      state.scriptHighlighter ??= new CodeHighlighter();
      const highlighted = state.scriptHighlighter.highlight(replaceTabs(code.replace(/\r/g, "").trimEnd()), "javascript").join("\n");
      component.addChild(context.expanded ? new Text(highlighted, 0, 0) : new VisualLinePreview({
        text: highlighted,
        maxVisualLines: CODE_PREVIEW_LINES,
        keep: "start",
        formatHint: /* @__PURE__ */ __name((hidden) => expandHint(theme, hidden, "lines"), "formatHint")
      }));
    }
    return component;
  },
  renderResult(result, options, theme, context) {
    const timerText = toolTimerText(context, options.isPartial);
    const component = context.lastComponent ?? new Container();
    component.clear();
    const calls = result.details?.calls ?? [];
    if (calls.length > 0) {
      const shown = options.expanded ? calls : calls.slice(-CALL_PREVIEW_COUNT);
      const lines = shown.map((call) => formatCall(call, theme, options.expanded));
      if (shown.length < calls.length) {
        lines.unshift(`${theme.fg("muted", `... (${calls.length - shown.length} earlier calls,`)} ${keyHint("app.tools.expand", "to expand")}${theme.fg("muted", ")")}`);
      }
      const priced = calls.filter((call) => call.cost);
      if (priced.length > 1) {
        const total = priced.reduce((sum, call) => sum + (call.cost ?? 0), 0);
        lines.push(theme.fg("muted", `Model calls: ${formatCost(total)}`));
      }
      component.addChild(new Spacer(1));
      component.addChild(new Text(lines.join("\n"), 0, 0));
    }
    const [first, ...rest] = result.content;
    const hasHeader = first?.type === "text" && SCRIPT_HEADER.test(first.text);
    const output = options.isPartial ? "" : getTextOutput({ ...result, content: hasHeader ? rest : result.content }, context.showImages).trim();
    if (output) {
      const color = context.isError ? "error" : "toolOutput";
      const styled = replaceTabs(output).split("\n").map((line) => theme.fg(color, line)).join("\n");
      component.addChild(new Spacer(1));
      if (options.expanded) {
        component.addChild(new Text(styled, 0, 0));
      } else {
        component.addChild(new VisualLinePreview({
          text: styled,
          maxVisualLines: OUTPUT_PREVIEW_LINES,
          keep: "start",
          formatHint: /* @__PURE__ */ __name((hidden) => expandHint(theme, hidden, "lines"), "formatHint")
        }));
        const fullOutputPath = result.details?.fullOutputPath;
        if (fullOutputPath)
          component.addChild(new Text(theme.fg("muted", `Full output: ${fullOutputPath}`), 0, 0));
      }
    }
    if (timerText) {
      component.addChild(new Spacer(1));
      component.addChild(new Text(theme.fg("muted", timerText), 0, 0));
    }
    return component;
  }
};

// pi-dist/pi-coding-agent/extensions/codemode/tool.js
var CODEMODE_TOOL_NAME = "codemode";
var CODEMODE_STORE_ENTRY_TYPE = "codemode-store";
var TEXT_OUTPUT_SCHEMA = { type: "string" };
var codemodeSchema = Type.Object({
  code: Type.String({
    description: "Raw JavaScript source."
  })
});
var codemodeToolSystemPromptContribution = {
  snippet: "Run JavaScript that calls other tools",
  guidelines: [
    "Use codemode to batch independent tool calls (Promise.allSettled), chain them, or filter large output, instead of many separate calls."
  ]
};
var CODEMODE_DOCS_PATH = join(getDocsPath(), "codemode.md");
function describeScripts(models) {
  const reference = `When a script does not work as described: ${CODEMODE_DOCS_PATH}.`;
  return models ? `${CODEMODE_DESCRIPTION}
\`models\`: classifiers and image generation, described in the same file. ${reference}` : `${CODEMODE_DESCRIPTION}
${reference}`;
}
__name(describeScripts, "describeScripts");
function toCodemodeDeclaration(tool, guidelines = []) {
  const bullets = guidelines.flatMap((guideline) => guideline.trim() ? [`- ${guideline.trim()}`] : []);
  return {
    name: tool.name,
    description: bullets.length > 0 ? `${tool.description.trim()}

${bullets.join("\n")}` : tool.description,
    inputSchema: tool.parameters,
    outputSchema: tool.outputSchema ?? TEXT_OUTPUT_SCHEMA
  };
}
__name(toCodemodeDeclaration, "toCodemodeDeclaration");
function getCodemodeCallableTools(tools) {
  return tools.filter((tool) => tool.name !== CODEMODE_TOOL_NAME);
}
__name(getCodemodeCallableTools, "getCodemodeCallableTools");
function createCodemodeSection(tools, pending, active, mode, budget) {
  const hidden = /* @__PURE__ */ __name((tool) => mode === "only" && tool.exposure === "direct" && active.has(tool.name), "hidden");
  const listed = tools.filter((tool) => tool.exposure === "codemode" || tool.exposure === "deferred" || hidden(tool));
  const namespaces = new Map(listed.flatMap((tool) => tool.namespace ? [[tool.namespace.name, tool.namespace]] : []));
  for (const { namespace } of pending) {
    namespaces.set(namespace.name, { ...namespaces.get(namespace.name) ?? namespace, pending: true });
  }
  return codemodeSection({
    tools: listed.filter((tool) => tool.exposure !== "deferred").map((tool) => ({
      ...toCodemodeDeclaration(tool, tool.promptGuidelines),
      namespace: tool.namespace?.name
    })),
    namespaces: [...namespaces.values()]
  }, budget, new Set(listed.filter(hidden).map((tool) => tool.name)));
}
__name(createCodemodeSection, "createCodemodeSection");
function describeScriptCall(tool) {
  const output = describeToolOutput(tool.name, toCodemodeDeclaration(tool).outputSchema);
  if (output === void 0)
    return void 0;
  return `${tool.description.trim()}

Codemode: \`tools.${toCodemodeIdentifier(tool.name)}(args)\` resolves to ${output}.`;
}
__name(describeScriptCall, "describeScriptCall");
function prepareCodemodeLoadout(loadout, options) {
  const mode = options.getMode?.() ?? SETTINGS_DEFAULTS.codemode.mode;
  const callable = new Set(getCodemodeCallableTools(loadout.callable).map((tool) => tool.name));
  const declared = loadout.declared.filter((tool) => callable.has(tool.name));
  if (mode === "only") {
    const listed = options.getListedTools?.();
    return {
      hiddenDeclarations: declared.filter((tool) => loadout.getExposure(tool.name) === "direct" && (listed?.has(tool.name) ?? true)).map((tool) => tool.name)
    };
  }
  return {
    descriptions: Object.fromEntries(declared.flatMap((tool) => {
      const description = describeScriptCall(tool);
      return description === void 0 ? [] : [[tool.name, description]];
    }))
  };
}
__name(prepareCodemodeLoadout, "prepareCodemodeLoadout");
function directCallError(name, loadout) {
  if (loadout.declared.some((tool) => tool.name === name))
    return void 0;
  if (!loadout.callable.some((tool) => tool.name === name))
    return void 0;
  return `Tool ${name} is not available as a direct tool call: call it from a ${CODEMODE_TOOL_NAME} script, as \`await tools.${toCodemodeIdentifier(name)}(args)\``;
}
__name(directCallError, "directCallError");
function createCodemodeToolDefinition(options = {}) {
  return {
    name: CODEMODE_TOOL_NAME,
    label: CODEMODE_TOOL_NAME,
    description: describeScripts(options.models === true),
    promptSnippet: codemodeToolSystemPromptContribution.snippet,
    promptGuidelines: [...codemodeToolSystemPromptContribution.guidelines],
    parameters: codemodeSchema,
    // Scripts must not start other scripts.
    exposure: "model-only",
    prepareLoadout: /* @__PURE__ */ __name((loadout) => prepareCodemodeLoadout(loadout, options), "prepareLoadout"),
    directCallError,
    // A script waits for the tools it calls through pending namespaces itself, so nothing has to be registered
    // before it starts.
    reachesTools: /* @__PURE__ */ __name(() => [], "reachesTools"),
    // Capable models write the script as raw text instead of a JSON-escaped string.
    constrainedSampling: { type: "grammar", variants: { openai_lark: CODEMODE_SOURCE_GRAMMAR } },
    // The sandbox (worker, QuickJS wasm) loads on the first call, not at startup.
    execute: /* @__PURE__ */ __name(async (toolCallId, params, signal, onUpdate, ctx) => (await loadCodemodeExecutor()).executeCodemode(toolCallId, params, signal, onUpdate, ctx, options), "execute"),
    ...codemodeRenderers
  };
}
__name(createCodemodeToolDefinition, "createCodemodeToolDefinition");

export {
  CODEMODE_TOOL_NAME,
  CODEMODE_STORE_ENTRY_TYPE,
  CODEMODE_DOCS_PATH,
  toCodemodeDeclaration,
  getCodemodeCallableTools,
  createCodemodeSection,
  createCodemodeToolDefinition
};
